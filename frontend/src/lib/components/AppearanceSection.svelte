<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { RotateCcw, Search } from '@lucide/svelte'
  import { appearance, loadAppearanceCatalog } from '../appearance/index.svelte'
  import { settings } from '../stores/settings.svelte'
  import AppearanceBasics from './AppearanceBasics.svelte'

  let { onscrolltop }: { onscrolltop: () => void } = $props()
  const prefix = $props.id()
  const batch = 50
  const general = 'General'
  const changed = 'Modified sizes'
  const controls = $derived(appearance.controls)
  type Control = typeof controls[number]
  const category = (control: Control) => control.group.split(' · ')[0]
  const categories = $derived([general, changed, ...new Set(controls.map(category))])
  const index = $derived(controls.map(c => (c.group + ' ' + c.label + ' ' + c.id).toLowerCase()))
  let section = $state(general)
  let group = $state('')
  let query = $state('')
  let limit = $state(batch)
  let confirming = $state(false)
  let target = $state('')
  let content: HTMLDivElement
  const search = $derived(query.trim().toLowerCase().split(/\s+/).filter(Boolean))
  const modified = $derived(appearance.modifiedControls)
  const available = $derived(controls.filter(c => category(c) === section))
  const groups = $derived([...new Set(available.map(c => c.group))].sort())
  const matches = $derived(search.length
    ? controls.filter((_, i) => search.every(term => index[i].includes(term)))
    : section === changed ? modified : group ? available.filter(c => c.group === group) : available)
  const visible = $derived(matches.slice(0, limit))
  const basics = $derived(!search.length ? section === general
    : search.every(word => 'theme color accent accentcolor interface font uifontfamily activeprojectcolor inactiveprojectcolor light dark system file browser files projects active inactive cards sidebar position left right dock comfortable width content column full studio plugins'.includes(word)))
  const writing = $derived(!search.length ? section === general
    : search.every(word => 'writing editor font size english dhivehi line height fontsize lineheight englishfontfamily dhivehifontfamily'.includes(word)))

  let sliderRaf = 0
  let pendingSlider: { id: string; value: number } | undefined

  function flushSlider(saveNow = false) {
    if (sliderRaf) {
      cancelAnimationFrame(sliderRaf)
      sliderRaf = 0
    }
    const next = pendingSlider
    pendingSlider = undefined
    if (next) appearance.set(next.id, next.value, saveNow ? undefined : { deferSave: true })
    else if (saveNow) appearance.flush()
  }

  function onSliderInput(id: string, value: number) {
    if (pendingSlider && pendingSlider.id !== id) flushSlider()
    pendingSlider = { id, value }
    if (!sliderRaf) {
      sliderRaf = requestAnimationFrame(() => flushSlider())
    }
  }

  function onSliderCommit(id: string, value: number) {
    if (sliderRaf) {
      cancelAnimationFrame(sliderRaf)
      sliderRaf = 0
    }
    pendingSlider = undefined
    appearance.set(id, value)
  }

  onMount(() => {
    void loadAppearanceCatalog()
  })

  onDestroy(() => {
    flushSlider(true)
  })

  function select(next: string, text = '', area = '') {
    group = area
    section = next
    query = text
    confirming = false
    target = ''
    limit = batch
    onscrolltop()
  }

  // Follow an agent's change without moving keyboard focus out of chat.
  export async function reveal(id: string) {
    await loadAppearanceCatalog()
    if (!content) return
    const control = controls.find(c => c.id === id)
    select(control ? category(control) : general, '', control?.group)
    if (control) limit = Math.max(batch, matches.indexOf(control) + 1)
    target = id
    await tick()
    content?.querySelector('[data-preference="' + CSS.escape(id) + '"]')?.scrollIntoView({ block: 'center' })
  }

  export function dismiss() {
    if (confirming) confirming = false
    else if (query) select(section)
    else return false
    return true
  }

  function commit(input: HTMLInputElement, control: Control) {
    if (input.value && input.validity.valid) appearance.set(control.id, input.valueAsNumber)
    input.value = String(appearance.value(control.id))
  }
</script>

<div class="preferences" bind:this={content}>
  <div class="tools">
    <label class="search">
      <Search size={15} />
      <input type="search" placeholder="Search all controls" aria-label="Search all controls" value={query}
        oninput={event => select(section, event.currentTarget.value)} />
    </label>
    <select class="section-select" aria-label="Appearance category" value={search.length ? '' : section} onchange={event => select(event.currentTarget.value)}>
      {#if search.length}<option disabled value="">Search results</option>{/if}
      {#each categories as name}
        <option value={name}>{name}{name === changed ? ' (' + modified.length + ')' : ''}</option>
      {/each}
    </select>
  </div>
  {#if search.length}
    {#if matches.length || (!basics && !writing)}
      <p role="status">{matches.length} size {matches.length === 1 ? 'control' : 'controls'} found</p>
    {/if}
  {:else if groups.length > 1}
    <select class="group-select" aria-label="Filter by component" value={group} onchange={event => select(section, '', event.currentTarget.value)}>
      <option value="">All components</option>
      {#each groups as name}<option value={name}>{name.split(' · ').at(-1)}</option>{/each}
    </select>
  {:else if section === changed}
    <div class="summary">
      <h3>Modified sizes</h3>
      {#if modified.length}
        {#if confirming}
          <button type="button" class="ghost sm" onclick={() => { confirming = false }}>Cancel</button>
          <button type="button" class="danger sm" onclick={() => { appearance.reset(); confirming = false }}>Confirm reset</button>
        {:else}
          <button type="button" class="sm" onclick={() => { confirming = true }}><RotateCcw size={13} />Reset all sizes</button>
        {/if}
      {/if}
    </div>
    {#if !modified.length}<p>All sizes are at their defaults.</p>{/if}
  {/if}
  {#if basics}
    <h3>Interface</h3>
    <AppearanceBasics {target} />
  {/if}
  {#if writing}
    <h3>Writing canvas</h3>
    <AppearanceBasics writing {target} />
  {/if}
  {#if settings.fontsError && (writing || basics)}<p class="error" role="alert">{settings.fontsError}</p>{/if}
  {#each visible as control, i (control.id)}
    {@const value = appearance.value(control.id)}
    {@const label = control.group + ' · ' + control.label}
    {#if visible[i - 1]?.group !== control.group}<h3>{control.group}</h3>{/if}
    <div class="control" data-preference={control.id} class:focused={target === control.id}>
      <label for={prefix + control.id} title={control.id}>{control.label}</label>
      <input type="range" aria-label={label} min={control.min} max={control.max} step={control.step}
        {value} oninput={event => onSliderInput(control.id, event.currentTarget.valueAsNumber)}
        onchange={event => onSliderCommit(control.id, event.currentTarget.valueAsNumber)} />
      <div class="number">
        <input id={prefix + control.id} type="number" min={control.min} max={control.max} step={control.step}
          {value} onchange={event => commit(event.currentTarget, control)}
          onkeydown={event => { if (event.key === 'Enter') event.currentTarget.blur() }} />
        <span>{control.unit}</span>
      </div>
      <button type="button" class="ghost icon sm" aria-label={'Reset ' + label}
        title={'Reset to ' + control.defaultValue + control.unit} disabled={!appearance.modified(control.id)}
        onclick={() => appearance.reset(control.id)}><RotateCcw size={14} /></button>
    </div>
  {:else}
    {#if search.length && !basics && !writing}
      <button type="button" onclick={() => select(general)}>Clear search</button>
    {/if}
  {/each}
  {#if visible.length < matches.length}
    <button class="more" type="button" onclick={() => { limit += batch }}>Show more</button>
  {/if}
</div>

<style>
  .summary, .tools { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .tools { position: sticky; inset-block-start: 0; z-index: 1; padding-block: 6px 12px; background: var(--frame); }
  .search { position: relative; flex: 1 1 190px; min-inline-size: 0; color: var(--quiet); }
  .search :global(svg) { position: absolute; inset-inline-start: 10px; inset-block-start: 50%; transform: translateY(-50%); }
  .search input { inline-size: 100%; padding-inline-start: 32px; background: var(--paper); }
  .group-select { inline-size: 100%; background-color: var(--paper); }
  .section-select { flex: 0 1 190px; max-inline-size: 100%; background-color: var(--paper); }
  h3 { font-size: 14px; font-weight: 600; margin: 22px 0 8px; }
  .tools + h3 { margin-block-start: 4px; }
  .summary h3 { margin: 0 auto 0 0; }
  p { margin: 0 0 10px; color: var(--muted); font-size: var(--fs-13); }
  .summary + p { margin-top: 12px; }
  p.error { color: var(--danger); margin-block-start: 12px; }
  .control {
    display: grid;
    grid-template-columns: minmax(120px, 1fr) minmax(70px, .7fr) 88px 26px;
    align-items: center;
    background: var(--paper);
    padding: 9px 12px;
    gap: 9px;
    box-shadow: 0 0 0 1px var(--line);
  }
  h3 + .control { border-start-start-radius: var(--r-card); border-start-end-radius: var(--r-card); }
  .control:not(:has(+ .control)) { border-end-start-radius: var(--r-card); border-end-end-radius: var(--r-card); }
  .control.focused { background: var(--selection); }
  .control label { font-size: var(--fs-13); font-weight: 500; overflow-wrap: anywhere; }
  input[type="range"] { width: 100%; margin: 0; padding: 0; }
  .number { display: flex; align-items: center; gap: 5px; color: var(--quiet); font-size: var(--fs-12); }
  input[type="number"] { width: 65px; padding-inline: 4px; text-align: center; font-variant-numeric: tabular-nums; color: var(--ink); }
  .more { margin-block-start: 14px; }
  @container preferences (max-width: 400px) {
    .section-select { flex: 1 1 100%; }
  }
  @container preferences (max-width: 440px) {
    .control { grid-template-columns: minmax(0, 1fr) 88px 26px; gap: 6px; }
    .control label { grid-column: 1 / -1; }
  }
</style>
