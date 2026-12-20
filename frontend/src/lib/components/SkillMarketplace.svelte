<script lang="ts">
  import { ArrowLeft, BookOpen, Download, ExternalLink, FolderGit2, Globe, Paperclip, Plus, RefreshCw, Search } from '@lucide/svelte'
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { skillsService, type Catalog, type Registry, type RemotePreview, type RemoteSkill } from '../api/skills'
  import { errorMessage } from '../api/errors'
  import { categories, filterCatalog, formatInstalls, topics } from '../ai/skillMarketplace'
  import SkillPreview from './SkillPreview.svelte'

  let { onscrolltop, oninstall }: { onscrolltop: () => void; oninstall: () => void } = $props()
  let registries = $state<Registry[]>([])
  let selected = $state('')
  let spec = $state('')
  let adding = $state(false)
  let choosing = $state(false)
  let query = $state('')
  let category = $state('All')
  let busy = $state('')
  let searching = $state(false)
  let error = $state('')
  let success = $state('')
  let catalog = $state<Catalog>()
  let preview = $state<RemotePreview>()
  let inspected = $state<RemoteSkill>()
  let overwrite = $state(false)
  let raw = $state(false)
  let companion = $state<{ path: string; text: string }>()
  let request = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  const registry = $derived(registries.find(item => item.id === selected))
  const directory = $derived(registry?.kind === 'directory')
  const essentials = $derived(registry?.kind === 'curated')
  const shown = $derived(filterCatalog(catalog?.skills ?? [], query, category))

  onMount(() => {
    void loadRegistries()
    return () => clearTimeout(timer)
  })

  export function dismiss() {
    if (busy) return true
    if (companion) companion = undefined
    else if (preview) back()
    else if (choosing) choosing = false
    else if (adding) adding = false
    else if (query) search('')
    else if (category !== 'All') category = 'All'
    else return false
    return true
  }

  async function run(label: string, action: () => Promise<void>) {
    error = success = ''
    busy = label
    try { await action() }
    catch (cause) { error = errorMessage(cause) }
    finally { busy = '' }
  }

  async function loadRegistries(action?: 'add' | 'remove') {
    await run('Loading sources…', async () => {
      let next = ''
      if (action === 'add') {
        next = (await skillsService.AddSkillRegistry(spec.trim(), '')).id
        spec = ''
        adding = false
      } else if (action === 'remove') await skillsService.RemoveSkillRegistry(selected)
      registries = await skillsService.ListSkillRegistries() ?? []
      browse(next || registries[0]?.id)
    })
  }

  function browse(id: string, refresh = false, delay = 0) {
    if (!id) return
    clearTimeout(timer)
    const current = ++request
    if (selected !== id) {
      query = ''
      category = 'All'
      selected = id
      adding = choosing = false
    }
    const term = directory ? query.trim() : ''
    catalog = undefined
    searching = true
    error = ''
    async function fetchCatalog() {
      try {
        const result = await skillsService.BrowseSkillRegistry(id, term, refresh)
        if (current === request) catalog = result
      } catch (cause) {
        if (current === request) error = errorMessage(cause)
      } finally {
        if (current === request) searching = false
      }
    }
    if (delay) timer = setTimeout(fetchCatalog, delay)
    else void fetchCatalog()
  }

  function search(value: string, delay = 0) {
    query = value
    if (directory) browse(selected, false, delay)
  }

  function inspect(card: RemoteSkill) {
    void run('Opening skill…', async () => {
      preview = await skillsService.PreviewRemoteSkill(card.repo, card.ref, card.path)
      inspected = card
      raw = overwrite = choosing = adding = false
      onscrolltop()
    })
  }

  function readFile(card: RemoteSkill, path: string) {
    void run('Opening companion…', async () => {
      const text = await skillsService.ReadRemoteSkillFile(card.repo, card.ref, card.path, path)
      companion = { path, text }
    })
  }

  function back() {
    preview = inspected = companion = undefined
    error = success = ''
    onscrolltop()
  }

  function install(card: RemoteSkill) {
    void run('Installing skill…', async () => {
      await skillsService.InstallRemoteSkill(card.repo, card.ref, card.path, card.installed || overwrite)
      card.installed = true
      card.updateAvailable = false
      if (inspected) {
        inspected.installed = true
        inspected.updateAvailable = false
      }
      success = 'Installed globally and ready in Chat.'
      oninstall()
    })
  }
</script>

<div class="market">
  {#if preview}
    {@const card = preview.card}
    {@const conflict = !card.installed && card.installedSource === 'user'}
    <div class="row">
      <button class="ghost sm" disabled={!!busy} onclick={back}><ArrowLeft size={15} />Discover</button>
      {#if card.installed}<span class="pill accent">{card.updateAvailable ? 'Update available' : 'Installed'}</span>{/if}
      <button class="primary end" disabled={!!busy || (conflict && !overwrite)} onclick={() => install(card)}>
        <Download size={15} />{card.installed ? card.updateAvailable ? 'Update skill' : 'Reinstall' : 'Install Global Skill'}
      </button>
    </div>
    <div class="about">
      <h2 dir="auto">{card.title || card.name}</h2>
      <p dir="auto">{card.description}</p>
      <div class="row meta">
        {#if preview.repoUrl}
          <button class="sm ghost repo" onclick={() => preview && void Browser.OpenURL(preview.repoUrl).catch(cause => { error = errorMessage(cause) })}>
            {card.repo}<ExternalLink size={13} />
          </button>
          <span dir="auto">{card.ref} · {card.path}</span>
        {:else}
          <span class="repo"><BookOpen size={14} />Work Essentials</span>
          <span>{card.category}</span>
          <span>{card.name}</span>
        {/if}
        <span dir="auto">{card.license || 'License unspecified'}</span>
      </div>
      {#if preview.repoUrl}<p class="muted">Review these instructions before enabling them across projects. Edzet imports only the skill and its companion files.</p>{/if}
      {#if conflict}
        <label class="conflict"><input type="checkbox" bind:checked={overwrite} />Replace the existing global user skill and its companion files</label>
      {:else if card.installed}
        <p class="muted">Installing again replaces any local edits and companion files.</p>
      {:else if card.installedSource}
        <p class="muted">This copy will take precedence over the {card.installedSource} skill of the same name.</p>
      {/if}
    </div>
    {#if success}<p role="status" class="notice">{success}</p>{/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if busy}<p role="status">{busy}</p>{/if}
    <div class="row">
      <button class="sm" aria-pressed={!companion && !raw} onclick={() => { companion = undefined; raw = false }}>Preview</button>
      <button class="sm" aria-pressed={!companion && raw} onclick={() => { companion = undefined; raw = true }}>Raw SKILL.md</button>
      {#if companion}<span class="muted" dir="auto">{companion.path}</span>{/if}
    </div>
    <div class="inspection" class:with-files={card.companionFiles > 0}>
      <SkillPreview text={companion?.text ?? (raw ? preview.detail.raw : preview.detail.body)} raw={!!companion || raw} />
      {#if card.companionFiles}
        <aside>
          <h3>Companion files ({card.companionFiles})</h3>
          {#each preview.detail.files ?? [] as file}
            <button class="ghost sm" dir="auto" aria-pressed={companion?.path === file.path} disabled={!!busy || file.size > 262144}
              title={file.size > 262144 ? 'Too large for text preview' : 'Preview text file'} onclick={() => readFile(card, file.path)}>{file.path}</button>
          {/each}
        </aside>
      {/if}
    </div>
  {:else}
    <h2>Discover Skills</h2>
    <div class="row sources" role="group" aria-label="Skill source">
      {#each registries.filter(item => item.kind !== 'github') as item (item.id)}
        <button class="ghost" title={item.label} aria-pressed={selected === item.id && !choosing} disabled={!!busy}
          onclick={() => { choosing = adding = false; browse(item.id) }}>
          {#if item.kind === 'curated'}<BookOpen size={15} />Work Essentials{:else}<Globe size={15} />Search skills.sh{/if}
        </button>
      {/each}
      <button class="ghost" aria-expanded={choosing} aria-pressed={choosing || registry?.kind === 'github'} disabled={!!busy}
        onclick={() => { choosing = !choosing; adding = false }}><FolderGit2 size={15} />GitHub repos</button>
      <button class="sm end" aria-pressed={adding} disabled={!!busy} onclick={() => { adding = !adding; choosing = false }}><Plus size={14} />Add GitHub Repo</button>
    </div>
    {#if choosing}
      <div class="repos" role="group" aria-label="Knowledge-work GitHub repositories">
        {#each registries.filter(item => item.kind === 'github') as item (item.id)}
          <button class="ghost" aria-pressed={selected === item.id} disabled={!!busy} onclick={() => { choosing = false; browse(item.id) }}>
            <strong>{item.label}</strong>
            <span class="muted">{item.curated ? item.repo : item.ref + (item.subpath ? '/' + item.subpath : '')}</span>
          </button>
        {/each}
      </div>
    {/if}
    {#if adding}
      <form class="row" onsubmit={event => { event.preventDefault(); void loadRegistries('add') }}>
        <input aria-label="Public GitHub repository" bind:value={spec} placeholder="owner/repo, owner/repo@ref or GitHub URL" spellcheck="false" disabled={!!busy} />
        <button class="primary sm" disabled={!spec.trim() || !!busy}>Add and browse</button>
      </form>
    {/if}
    {#if registry?.kind === 'github'}
      <div class="row">
        <strong>{registry.label}</strong>
        <span class="muted">{registry.curated ? registry.repo : registry.ref + (registry.subpath ? '/' + registry.subpath : '')}</span>
        {#if !registry.curated}<button class="ghost sm end" disabled={!!busy} onclick={() => void loadRegistries('remove')}>Remove repo</button>{/if}
      </div>
    {/if}
    <div class="row">
      <label><Search size={15} /><input aria-label="Search marketplace" type="search" disabled={!!busy} value={query}
        oninput={event => search(event.currentTarget.value, 300)}
        placeholder={directory ? 'Search all public skills on skills.sh' : essentials ? 'Search Work Essentials' : 'Search this repository'} dir="auto" /></label>
      {#if !essentials || error}
        <button class="sm" disabled={!!busy || searching} onclick={() => selected ? browse(selected, true) : void loadRegistries()}><RefreshCw size={14} />Refresh</button>
      {/if}
    </div>
    {#if essentials || directory}
      <div class="row chips" role="group" aria-label={directory ? 'Popular searches' : 'Filter by category'}>
        {#each directory ? topics : categories as item}
          <button class="sm" disabled={!!busy} aria-pressed={directory ? (query.trim() || topics[0]).toLowerCase() === item.toLowerCase() : category === item}
            onclick={() => { if (directory) search(item); else category = item }}>{item}</button>
        {/each}
      </div>
    {/if}
    {#if busy || searching}<p role="status">{busy || (directory ? 'Searching skills.sh…' : essentials ? 'Loading skills…' : 'Finding skills on GitHub…')}</p>{/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if catalog}
      {#if catalog.cacheNotice || catalog.fromCache}
        <p class="notice" role="status">{catalog.cacheNotice || 'Showing cached results. Refresh to check for updates.'}</p>
      {/if}
      <div class="cards">
        {#each shown as card (card.repo + '/' + card.path)}
          <button class="card" disabled={!!busy} onclick={() => inspect(card)}>
            <span class="card-content">
              {#if card.category}<span class="category">{card.category}</span>{/if}
              <span class="row">
                <strong dir="auto">{card.title || card.name}</strong>
                {#if card.installed}<span class="pill accent">{card.updateAvailable ? 'Update available' : 'Installed'}</span>{/if}
              </span>
              {#if card.description}<span class="description" dir="auto">{card.description}</span>{/if}
              {#if !essentials}
                <span class="row meta">
                  <span class="repo"><FolderGit2 size={13} />{card.repo}</span>
                  {#if directory}
                    <span class="files"><Download size={12} />{formatInstalls(card.installs)}</span>
                  {:else}
                    <span dir="auto">{card.license || 'License unspecified'}</span>
                    <span class="files"><Paperclip size={12} />{card.companionFiles} {card.companionFiles === 1 ? 'file' : 'files'}</span>
                  {/if}
                </span>
              {/if}
            </span>
          </button>
        {:else}
          <p class="muted">No matching skills. Try another search{essentials ? ' or category' : ''}.</p>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .market { display: flex; flex-direction: column; gap: 14px; }
  .market > * { flex: none; }
  h2 { font-size: 22px; letter-spacing: -.025em; }
  h3 { font-size: 14px; }
  .row, .repo, .files { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .sources, .chips { gap: 5px; }
  .sources button { padding-inline: 10px; }
  .chips button { border-radius: 20px; font-size: var(--fs-12); }
  .chips button:not([aria-pressed="true"]):not(:hover) { background: var(--pill); }
  .end { margin-inline-start: auto; }
  .muted, .description, .meta { color: var(--muted); }
  .notice, .conflict { padding: 9px 12px; border-radius: var(--r-control); background: var(--selection); color: var(--ink); }
  .conflict { flex: none; display: flex; align-items: center; gap: 8px; background: var(--warning-tint); }
  form input, label { flex: 1 1 15rem; min-inline-size: 0; }
  form input, label:not(.conflict) { border-radius: var(--r-control); background-color: var(--paper); box-shadow: var(--raise-1); }
  label:not(.conflict) { display: flex; align-items: center; padding-inline-start: 12px; color: var(--muted); }
  label input[type="search"] { flex: 1; min-inline-size: 0; background: transparent; color: var(--ink); }
  label input[type="search"]:focus-visible { border-color: transparent; }
  label:not(.conflict):focus-within { color: var(--accent); background: color-mix(in srgb, var(--paper) 94%, var(--accent)); }
  .cards, .inspection { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 260px), 1fr)); align-content: start; grid-auto-rows: max-content; gap: 14px; }
  .card, .about, aside, .repos { min-inline-size: 0; padding: 16px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .repos { padding: 6px; }
  .repos button, aside button { inline-size: 100%; justify-content: space-between; flex-wrap: wrap; white-space: normal; text-align: start; padding-block: 8px; }
  .repos .muted { font-size: var(--fs-12); }
  .card { display: block; white-space: normal; text-align: start; font-weight: 400; }
  .card:hover:not(:disabled) { background: color-mix(in srgb, var(--paper) 94%, var(--accent)); }
  .card-content, .about { display: flex; flex-direction: column; gap: 8px; }
  .card-content { block-size: 100%; }
  .card-content strong { font-size: 15px; font-weight: 600; line-height: 1.4; }
  .category { color: var(--accent); font-size: var(--fs-12); font-weight: 500; }
  .description { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 4; line-clamp: 4; overflow: hidden; line-height: 1.55; font-size: var(--fs-13); }
  .meta { font-size: var(--fs-12); margin-block-start: auto; gap: 6px 12px; line-height: 1.5; }
  .repo, .files { gap: 4px; }
  .repo { color: var(--accent); font-weight: 500; padding: 0; white-space: normal; }
  .inspection { grid-template-columns: minmax(0, 1fr); align-items: start; }
  .inspection.with-files { grid-template-columns: minmax(0, 1fr) minmax(180px, 28%); }
  aside button { font-size: var(--fs-12); margin-block-start: 6px; }
  @container preferences (max-width: 610px) {
    .inspection.with-files { grid-template-columns: minmax(0, 1fr); }
    aside { order: -1; }
    .sources .end { margin-inline-start: 0; }
  }
</style>
