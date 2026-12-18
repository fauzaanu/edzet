<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { RotateCcw, Search, X } from '@lucide/svelte'
  import { appearance, loadAppearanceCatalog } from '../appearance/index.svelte'
  import { settings } from '../stores/settings.svelte'
  import { studioViewToggleId } from '../studioView'
  import AppearanceBasics from './AppearanceBasics.svelte'

  let { onclose }: { onclose: () => void } = $props()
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
  let heading: HTMLHeadingElement
  const search = $derived(query.trim().toLowerCase().split(/\s+/).filter(Boolean))
  const modified = $derived(appearance.modifiedControls)
  const available = $derived(controls.filter(c => category(c) === section))
  const groups = $derived([...new Set(available.map(c => c.group))].sort())
  const matches = $derived(search.length
    ? controls.filter((_, i) => search.every(term => index[i].includes(term)))
    : section === changed ? modified : group ? available.filter(c => c.group === group) : available)
  const visible = $derived(matches.slice(0, limit))
  const basics = $derived(!search.length ? section === general
    : search.every(word => 'theme color accent interface font light dark system file browser files projects active inactive cards sidebar position left right dock'.includes(word)))
  const writing = $derived(!search.length ? section === general
    : search.every(word => 'writing editor font size english dhivehi line height'.includes(word)))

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
    pendingSlider = { id, value }
    if (!sliderRaf) {
      sliderRaf = requestAnimationFrame(() => {
        sliderRaf = 0
        const next = pendingSlider
        pendingSlider = undefined
        if (next) appearance.set(next.id, next.value, { deferSave: true })
      })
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
    void settings.loadSystemFonts()
    if (!document.activeElement?.matches('input, textarea, [contenteditable]')) heading.focus({ preventScroll: true })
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
    content.scrollTop = 0
  }

  // Follow an agent's change without moving keyboard focus out of chat.
  export async function reveal(id: string) {
    await loadAppearanceCatalog()
    const control = controls.find(c => c.id === id)
    select(control ? category(control) : general, '', control?.group)
    if (control) limit = Math.max(batch, matches.indexOf(control) + 1)
    target = id
    await tick()
    content.querySelector('[data-preference="' + CSS.escape(id) + '"]')?.scrollIntoView({ block: 'center' })
  }

  function close() {
    onclose()
    queueMicrotask(() => document.getElementById(studioViewToggleId('appearance'))?.focus())
  }

  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
    event.preventDefault()
    if (confirming) confirming = false
    else if (query) select(section)
    else close()
  }

  function commit(input: HTMLInputElement, control: Control) {
    if (input.value && input.validity.valid) appearance.set(control.id, input.valueAsNumber)
    input.value = String(appearance.value(control.id))
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="appearance-view" aria-labelledby={prefix} onkeydown={keydown}>
  <header>
    <h1 id={prefix} tabindex="-1" bind:this={heading}>Appearance</h1>
    <button class="ghost icon" type="button" title="Close Appearance" aria-label="Close Appearance" onclick={close}><X size={17} /></button>
  </header>
  <div class="tools">
    <label class="search">
      <Search size={15} />
      <input type="search" placeholder="Search all controls" aria-label="Search all controls" value={query}
        oninput={event => select(section, event.currentTarget.value)} />
    </label>
    <select class="section-select" aria-label="Appearance section" value={search.length ? '' : section} onchange={event => select(event.currentTarget.value)}>
      {#if search.length}<option disabled value="">Search results</option>{/if}
      {#each categories as name}
        <option value={name}>{name}</option>
      {/each}
    </select>
  </div>
  <div class="body">
    <nav aria-label="Appearance sections">
      {#each categories as name}
        <button class="ghost" type="button" aria-pressed={!search.length && section === name} onclick={() => select(name)}>
          {name}{#if name === changed}<span>{modified.length}</span>{/if}
        </button>
      {/each}
    </nav>
    <div class="content" bind:this={content}>
      <div class="preferences">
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
            <h2>Modified sizes</h2>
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
          <h2>Interface</h2>
          <AppearanceBasics {target} />
        {/if}
        {#if writing}
          <h2>Writing canvas</h2>
          <AppearanceBasics writing {target} />
        {/if}
        {#if settings.error}<p class="error" role="alert">{settings.error}</p>{/if}
        {#if settings.fontsError && (writing || basics)}<p class="error" role="alert">{settings.fontsError}</p>{/if}
        {#each visible as control, i (control.id)}
          {@const value = appearance.value(control.id)}
          {@const label = control.group + ' · ' + control.label}
          {#if visible[i - 1]?.group !== control.group}<h2>{control.group}</h2>{/if}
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
    </div>
  </div>
</section>

<style>
  .appearance-view {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    flex: 1;
    container: appearance / inline-size;
    background: var(--chrome);
    color: var(--ink);
  }
  header, .summary, .tools { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  header { justify-content: space-between; padding: 16px 18px 8px; }
  h1 { font-size: 21px; font-weight: 600; letter-spacing: -.025em; margin: 0; outline: none; }
  .tools { padding: 0 18px 14px; border-block-end: 1px solid var(--line); }
  .search { position: relative; flex: 1 1 190px; min-inline-size: 0; color: var(--quiet); }
  .search :global(svg) { position: absolute; inset-inline-start: 10px; inset-block-start: 50%; transform: translateY(-50%); }
  .search input { inline-size: 100%; padding-inline-start: 32px; background: var(--paper); }
  .group-select { inline-size: 100%; background-color: var(--paper); }
  .section-select { display: none; flex: 1 1 145px; max-inline-size: 100%; }
  .body { display: flex; flex: 1; min-block-size: 0; }
  nav { flex: 0 0 174px; padding: 12px 8px; overflow: auto; border-inline-end: 1px solid var(--line); }
  nav button { justify-content: space-between; width: 100%; margin-block-end: 2px; white-space: normal; text-align: start; }
  nav button[aria-pressed="true"] { background: var(--selection); color: var(--accent); }
  nav span { font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .content { min-inline-size: 0; flex: 1; overflow: auto; padding: 18px 22px 40px; background: var(--frame); }
  .preferences { max-inline-size: 840px; margin-inline: auto; container: preferences / inline-size; }
  h2 { font-size: 14px; font-weight: 600; margin: 22px 0 8px; }
  h2:first-child { margin-block-start: 0; }
  .summary h2 { margin: 0 auto 0 0; }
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
  h2 + .control { border-start-start-radius: var(--r-card); border-start-end-radius: var(--r-card); }
  .control:not(:has(+ .control)) { border-end-start-radius: var(--r-card); border-end-end-radius: var(--r-card); }
  .control.focused { background: var(--selection); }
  .control label { font-size: var(--fs-13); font-weight: 500; overflow-wrap: anywhere; }
  input[type="range"] { width: 100%; margin: 0; padding: 0; }
  .number { display: flex; align-items: center; gap: 5px; color: var(--quiet); font-size: var(--fs-12); }
  input[type="number"] { width: 65px; padding-inline: 4px; text-align: center; font-variant-numeric: tabular-nums; color: var(--ink); }
  .more { margin-block-start: 14px; }
  @container appearance (max-width: 645px) {
    nav { display: none; }
    .section-select { display: block; }
    .content { padding: 12px 14px 40px; }
    header { padding: 10px 14px 6px; }
    .tools { padding: 0 14px 10px; }
  }
  @container preferences (max-width: 440px) {
    .control { grid-template-columns: minmax(0, 1fr) 88px 26px; gap: 6px; }
    .control label { grid-column: 1 / -1; }
  }
</style>
