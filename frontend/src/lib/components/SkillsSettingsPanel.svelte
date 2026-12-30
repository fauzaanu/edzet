<script lang="ts">
  import { Button, Input, Select, Switch } from '../ui'
  import { tick, untrack } from 'svelte'
  import { Compass, Library, Paperclip, Plus, RefreshCw, Search } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { onSkillsChanged, skillsService, skillSourceLabel, type SkillDetail, type SkillInfo } from '../api/skills'
  import { filterSkills } from '../ai/skillWriter'
  import { studio } from '../stores/workspace.svelte'
  import SkillWriter from './SkillWriter.svelte'
  import SkillMarketplace from './SkillMarketplace.svelte'

  let { active, onscrolltop }: { active: boolean; onscrolltop: () => void } = $props()
  const sources = { '': 'All', user: 'User (Global)', vault: 'Vault', plugin: 'Plugin', bundled: 'Bundled' }
  let source = $state('')
  let status = $state('')
  let query = $state('')
  let items = $state<SkillInfo[]>([])
  let detail = $state<SkillDetail | null>()
  let writer = $state<ReturnType<typeof SkillWriter>>()
  let marketplace = $state<ReturnType<typeof SkillMarketplace>>()
  let discover = $state(false)
  let busy = $state(false)
  let loading = $state(false)
  let error = $state('')
  let request = 0
  const shown = $derived(filterSkills(items, query, source, status))
  const enabled = $derived(items.filter(item => item.enabled).length)

  $effect(() => {
    if (!active) return
    void studio.folder?.path
    untrack(() => void load())
    return onSkillsChanged(() => void load())
  })

  async function load(reload = false) {
    const id = ++request
    loading = true
    error = ''
    try {
      const result = await (reload ? skillsService.ReloadSkills() : skillsService.ListSkills())
      if (request === id) items = result ?? []
    } catch (cause) {
      if (request === id) error = errorMessage(cause)
    } finally {
      if (request === id) loading = false
    }
  }

  async function toggle(skill: SkillInfo) {
    busy = true
    error = ''
    try {
      const updated = await skillsService.ToggleSkill(skill.name, !skill.enabled)
      items = items.map(item => item.name === skill.name ? updated : item)
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function select(value: SkillDetail | null | undefined) {
    detail = value
    error = ''
    discover = false
    onscrolltop()
  }

  async function open(name: string) {
    busy = true
    try {
      select(await skillsService.GetSkill(name))
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  export async function reveal(name?: string) {
    discover = !name
    if (name) await open(name)
    await tick()
    onscrolltop()
  }

  export function dismiss() {
    if (discover) return marketplace?.dismiss() ?? false
    if (writer) return writer.dismiss()
    if (!query) return false
    query = ''
    return true
  }
</script>

<div class="skills-studio" hidden={!active} lang="en" dir="ltr">
  <div class="bar">
    <div class="tabs" role="group" aria-label="Skills">
      <Button aria-pressed={!discover} onclick={() => { discover = false; onscrolltop() }}><Library size={15} />Installed Skills</Button>
      <Button aria-pressed={discover} title="Discover Skills" onclick={() => void reveal()}><Compass size={15} />Discover</Button>
    </div>
    <div class="actions" class:reserved={discover || detail !== undefined}>
      <Button variant="ghost" size="sm" disabled={busy || loading} onclick={() => void load(true)}><RefreshCw size={14} />Reload</Button>
      <Button variant="primary" size="sm" disabled={busy} onclick={() => select(null)}><Plus size={15} />New Skill</Button>
    </div>
  </div>

  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if discover}
    <SkillMarketplace bind:this={marketplace} {onscrolltop} oninstall={() => void load()} />
  {/if}
  {#if detail !== undefined}
    <!-- Keep the draft mounted across section changes and visits to Discover. -->
    <div hidden={discover}>
      {#key detail?.skill.name}
        <SkillWriter bind:this={writer} initial={detail} {items} onback={() => select(undefined)}
          onchanged={next => { select(next); void load() }} />
      {/key}
    </div>
  {:else if !discover}
    <div class="intro">
      <h2>Skills <span>{enabled} of {items.length} enabled</span></h2>
      <p>User skills live in Edzet’s global app data and work across all projects without a plugin.</p>
    </div>
    <div class="controls">
      <label class="search">
        <Search size={15} />
        <Input type="search" aria-label="Search installed skills" placeholder="Search skills, owners or document kinds" dir="auto" bind:value={query} />
      </label>
      <Select aria-label="Skill status" bind:value={status}>
        <option value="">All statuses</option><option value="enabled">Enabled</option><option value="disabled">Disabled</option>
      </Select>
    </div>
    <div class="filters" role="group" aria-label="Filter by source">
      {#each Object.entries(sources) as [id, label]}
        <Button size="sm" aria-pressed={source === id} onclick={() => { source = id }}>{label}</Button>
      {/each}
    </div>
    {#if !shown.length}
      <p role="status">{loading ? 'Loading skills…' : 'No matching skills.'}</p>
    {:else}
      <ul class="ui-row-stack" aria-label="Agent Skills">
        {#each shown as skill (skill.name)}
          <li>
            <Button variant="plain" class="skill-open" disabled={busy} aria-label={(skill.editable ? 'Edit ' : 'View ') + skill.name} onclick={() => void open(skill.name)}>
              <span class="title">
                <strong dir="auto">{skill.name}</strong>
                <span class="pill" class:accent={skill.editable} dir="auto">{skillSourceLabel(skill)}</span>
                <span class="files"><Paperclip size={12} />{skill.companionFiles} {skill.companionFiles === 1 ? 'file' : 'files'}</span>
              </span>
              <span class="description" dir="auto">{skill.description}</span>
              {#if skill.defaultFor?.length}
                <span class="defaults">Default for {#each skill.defaultFor as kind}<span class="pill" dir="auto">{kind}</span>{/each}</span>
              {/if}
            </Button>
            <Switch bind:checked={() => skill.enabled, () => void toggle(skill)} disabled={busy}
              label={(skill.enabled ? 'Disable ' : 'Enable ') + skill.name} />
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<style>
  .skills-studio { min-inline-size: 0; font-size: var(--fs-13); line-height: 1.5; overflow-wrap: anywhere; }
  .bar, .actions, .tabs, .controls, .filters, .search, .title, .files, .defaults, h2 { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .bar { justify-content: space-between; margin-block-end: 20px; }
  .tabs { gap: 2px; padding: 3px; background: var(--paper); border-radius: var(--r-card); box-shadow: var(--raise-1); }
  .tabs :global(button) { padding-inline: 12px; }
  .tabs :global(button:not([aria-pressed="true"])), .filters :global(button:not([aria-pressed="true"])) { background: transparent; color: var(--muted); }
  .tabs :global(button:hover), .filters :global(button:hover) { background: var(--hover); }
  .reserved { visibility: hidden; }
  .intro { margin-block-end: 16px; }
  h2 { font-size: var(--fs-22); letter-spacing: -.025em; gap: 12px; }
  h2 span, p, .files, .defaults { color: var(--muted); font-weight: 400; font-size: var(--fs-13); letter-spacing: normal; }
  .search, .controls :global(select) { background-color: var(--paper); box-shadow: var(--raise-1); }
  .search { flex: 1 1 14rem; flex-wrap: nowrap; gap: 0; padding-inline-start: 12px; color: var(--muted); border-radius: var(--r-control); }
  .controls :global(input[type="search"]) { flex: 1; background: transparent; }
  .filters { margin-block: 12px; gap: 4px; }
  .filters :global(button) { border-radius: var(--r-full); padding-inline: 11px; }
  ul { list-style: none; padding: 0 16px; margin: 0; border-radius: var(--r-card); background: var(--paper); box-shadow: var(--raise-1); }
  li { flex: none; display: flex; align-items: center; gap: 12px; padding-block: 4px; }
  li + li { border-block-start: 1px solid var(--line); }
  li :global(.skill-open) { display: block; flex: 1; min-inline-size: 0; background: transparent; text-align: start; white-space: normal; margin-inline-start: -8px; padding: 10px 8px; font-weight: 400; }
  li :global(.skill-open:hover:not(:disabled)) { background: var(--hover); }
  strong { font-size: var(--fs-14); font-weight: 600; }
  .pill { white-space: normal; block-size: auto; min-block-size: 20px; line-height: 1.4; }
  .files, .defaults { gap: 4px; font-size: var(--fs-12); }
  .description { margin-block-start: 4px; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; color: var(--muted); font-size: var(--fs-13); line-height: 1.55; }
  .defaults { margin-block-start: 7px; }
</style>
