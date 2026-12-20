<script lang="ts">
  import { ArrowLeft, Download, ExternalLink, FolderGit2, Paperclip, Plus, RefreshCw, Search } from '@lucide/svelte'
  import { Browser } from '@wailsio/runtime'
  import { onMount } from 'svelte'
  import { skillsService, type Catalog, type Registry, type RemotePreview, type RemoteSkill } from '../api/skills'
  import { errorMessage } from '../api/errors'
  import SkillPreview from './SkillPreview.svelte'

  let { onscrolltop, oninstall }: { onscrolltop: () => void; oninstall: () => void } = $props()
  let registries = $state<Registry[]>([])
  let selected = $state('')
  let spec = $state('')
  let adding = $state(false)
  let query = $state('')
  let busy = $state('')
  let error = $state('')
  let success = $state('')
  let catalog = $state<Catalog>()
  let preview = $state<RemotePreview>()
  let overwrite = $state(false)
  let raw = $state(false)
  const registry = $derived(registries.find(item => item.id === selected))
  const shown = $derived((catalog?.skills ?? []).filter(skill =>
    [skill.name, skill.description, skill.path, skill.license].some(value => value.toLowerCase().includes(query.trim().toLowerCase()))))

  onMount(() => { void loadRegistries() })

  export function dismiss() {
    if (busy) return true
    if (preview) back()
    else if (adding) adding = false
    else if (query) query = ''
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
    await run('Loading repositories…', async () => {
      let next = ''
      if (action === 'add') {
        next = (await skillsService.AddSkillRegistry(spec.trim(), '')).id
        adding = false
        spec = ''
      } else if (action === 'remove') await skillsService.RemoveSkillRegistry(selected)
      registries = await skillsService.ListSkillRegistries() ?? []
      await browse(next || registries[0]?.id)
    })
  }

  async function browse(id: string, refresh = false) {
    if (!id) return
    if (selected !== id) {
      query = ''
      catalog = undefined
      selected = id
    }
    await run('Finding skills on GitHub…', async () => {
      catalog = await skillsService.BrowseSkillRegistry(id, '', refresh)
    })
  }

  function inspect(card: RemoteSkill) {
    void run('Opening skill…', async () => {
      preview = await skillsService.PreviewRemoteSkill(card.repo, card.ref, card.path)
      raw = overwrite = false
      onscrolltop()
    })
  }

  function back() {
    preview = undefined
    error = success = ''
    onscrolltop()
  }

  function install(card: RemoteSkill) {
    void run('Installing skill…', async () => {
      await skillsService.InstallRemoteSkill(card.repo, card.ref, card.path, card.installed || overwrite)
      card.installed = true
      card.updateAvailable = false
      if (catalog?.skills) catalog.skills = catalog.skills.map(item => item.path === card.path ? card : item)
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
      <h2 dir="auto">{card.name}</h2>
      <p dir="auto">{card.description}</p>
      <div class="row meta">
        <button class="sm ghost repo" onclick={() => preview && void Browser.OpenURL(preview.repoUrl).catch(cause => { error = errorMessage(cause) })}>
          {card.repo}<ExternalLink size={13} />
        </button>
        <span dir="auto">{card.ref} · {card.path}</span>
        <span dir="auto">{card.license || 'License unspecified'}</span>
      </div>
      <p class="muted">Review these instructions before enabling them across projects. Edzet imports only the skill and its companion files.</p>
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
      <button class="sm" aria-pressed={!raw} onclick={() => { raw = false }}>Preview</button>
      <button class="sm" aria-pressed={raw} onclick={() => { raw = true }}>Raw SKILL.md</button>
    </div>
    <div class="inspection">
      <SkillPreview text={raw ? preview.detail.raw : preview.detail.body} {raw} />
      <aside>
        <h3>Companion files ({card.companionFiles})</h3>
        {#each preview.detail.files ?? [] as file}
          <p dir="auto" data-selectable>{file.path}</p>
        {:else}
          <p>None</p>
        {/each}
      </aside>
    </div>
  {:else}
    <div>
      <h2>Discover Skills</h2>
      <p class="muted">Browse public GitHub repositories and inspect instructions before installing.</p>
    </div>
    <div class="row">
      <select aria-label="Skill registry" value={selected} disabled={!!busy} onchange={event => void browse(event.currentTarget.value)}>
        {#each registries as item (item.id)}
          <option value={item.id}>{item.label}{item.curated ? ' · ' + item.repo : ' @ ' + item.ref + (item.subpath ? '/' + item.subpath : '')}</option>
        {/each}
      </select>
      {#if registry && !registry.curated}
        <button class="ghost sm" disabled={!!busy} onclick={() => void loadRegistries('remove')}>Remove repo</button>
      {/if}
      <button class="sm" aria-pressed={adding} disabled={!!busy} onclick={() => { adding = !adding }}><Plus size={14} />Add GitHub Repo</button>
    </div>
    {#if adding}
      <form class="row" onsubmit={event => { event.preventDefault(); void loadRegistries('add') }}>
        <input aria-label="Public GitHub repository" bind:value={spec} placeholder="owner/repo, owner/repo@ref or GitHub URL" spellcheck="false" disabled={!!busy} />
        <button class="primary sm" disabled={!spec.trim() || !!busy}>Add and browse</button>
      </form>
    {/if}
    <div class="row">
      <label><Search size={15} /><input aria-label="Search marketplace" type="search" placeholder="Search this repository" dir="auto" bind:value={query} /></label>
      <button class="sm" disabled={!!busy} onclick={() => selected ? void browse(selected, true) : void loadRegistries()}><RefreshCw size={14} />Refresh</button>
    </div>
    {#if busy}<p role="status">{busy}</p>{/if}
    {#if error}<p role="alert" class="error">{error}</p>{/if}
    {#if catalog}
      {#if catalog.cacheNotice || catalog.fromCache}
        <p class="notice" role="status">{catalog.cacheNotice || 'Showing cached results. Refresh to check for updates.'}</p>
      {/if}
      <div class="cards">
        {#each shown as card (card.path)}
          <button class="card" disabled={!!busy} onclick={() => inspect(card)}>
            <span class="card-content">
              <span class="row">
                <strong dir="auto">{card.name}</strong>
                {#if card.installed}<span class="pill accent">{card.updateAvailable ? 'Update available' : 'Installed'}</span>{/if}
              </span>
              <span class="description" dir="auto">{card.description}</span>
              <span class="row meta">
                <span class="repo"><FolderGit2 size={13} />{card.repo}</span>
                <span dir="auto">{card.license || 'License unspecified'}</span>
                <span class="files"><Paperclip size={12} />{card.companionFiles} {card.companionFiles === 1 ? 'file' : 'files'}</span>
              </span>
            </span>
          </button>
        {:else}
          <p class="muted">No matching skills in this repository.</p>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .market { display: flex; flex-direction: column; gap: 14px; }
  h2 { font-size: 22px; letter-spacing: -.025em; }
  h3 { font-size: 14px; }
  .row, .repo, .files { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .end { margin-inline-start: auto; }
  .muted, .description, .meta, aside p { color: var(--muted); }
  .notice, .conflict { padding: 9px 12px; border-radius: var(--r-control); background: var(--selection); color: var(--ink); }
  .conflict { flex: none; display: flex; align-items: center; background: var(--warning-tint); }
  select, form input, label { flex: 1 1 15rem; }
  select, form input, label:not(.conflict) { border-radius: var(--r-control); background-color: var(--paper); box-shadow: var(--raise-1); }
  label:not(.conflict) { display: flex; align-items: center; padding-inline-start: 12px; gap: 0; }
  label input[type="search"] { flex: 1; background: transparent; }
  .cards, .inspection { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 275px), 1fr)); align-content: start; grid-auto-rows: max-content; gap: 14px; }
  .card, .about, aside { min-inline-size: 0; padding: 16px; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  .card { display: block; white-space: normal; text-align: start; font-weight: 400; }
  .card:hover:not(:disabled) { background: color-mix(in srgb, var(--paper) 94%, var(--accent)); }
  .card-content, .about { display: flex; flex-direction: column; gap: 9px; }
  .card-content { block-size: 100%; }
  .card-content strong { font-size: 15px; font-weight: 600; }
  .description { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 4; line-clamp: 4; overflow: hidden; line-height: 1.55; font-size: var(--fs-13); }
  .meta { font-size: var(--fs-12); margin-block-start: auto; gap: 6px 12px; line-height: 1.5; }
  .repo, .files { gap: 4px; }
  .repo { color: var(--accent); font-weight: 500; padding: 0; white-space: normal; }
  .inspection { grid-template-columns: minmax(0, 1fr) minmax(170px, 26%); align-items: start; }
  aside p { font-size: var(--fs-12); padding-block-start: 8px; }
  @container preferences (max-width: 610px) {
    .inspection { grid-template-columns: minmax(0, 1fr); }
    aside { order: -1; }
  }
</style>
