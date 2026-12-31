<script lang="ts">
  import { dhivehiFeature } from '../dhivehi/feature.svelte'
  import { Button, IconButton, Input, Select, Slider } from '../ui'
  import { onDestroy, tick } from 'svelte'
  import { RotateCcw, Search } from '@lucide/svelte'
  import { appearance, DEFAULT_ICON_VARIANT, type Control } from '../appearance/index.svelte'
  import { appearanceSearchText, primaryCssVar } from '../appearance/tokens'
  import { settings } from '../stores/settings.svelte'
  import AppearanceBasics from './AppearanceBasics.svelte'

  let { onscrolltop }: { onscrolltop: () => void } = $props()
  const prefix = $props.id()
  const all = 'All'
  const general = 'General'
  const changed = 'Modified'
  const controls = $derived(appearance.controls)
  const groupNames = $derived([...new Set(controls.map(control => control.group))])
  const categories = $derived([all, general, ...groupNames, changed])
  const index = $derived(controls.map(appearanceSearchText))
  let section = $state(all)
  let query = $state('')
  let confirming = $state(false)
  let target = $state('')
  let content: HTMLDivElement

  const search = $derived(query.trim().toLowerCase().split(/\s+/).filter(Boolean))
  const modified = $derived(appearance.modifiedControls)
  const iconModified = $derived(appearance.iconVariant !== DEFAULT_ICON_VARIANT)
  const modifiedCount = $derived(modified.length + Number(iconModified))
  const matches = $derived(search.length
    ? controls.filter((_, i) => search.every(term => index[i].includes(term)))
    : section === all ? controls
    : section === changed ? modified
    : section === general ? []
    : controls.filter(c => c.group === section))

  const grouped = $derived.by(() => {
    const groups: { name: string; items: Control[] }[] = []
    const byName = new Map<string, Control[]>()
    for (const control of matches) {
      let items = byName.get(control.group)
      if (!items) {
        items = []
        byName.set(control.group, items)
        groups.push({ name: control.group, items })
      }
      items.push(control)
    }
    return groups
  })

  const basics = $derived(!search.length ? (section === all || section === general)
    : search.every(word => 'theme icon icons iconvariant style duotone bold line linear color accent accentcolor interface font uifontfamily activeprojectcolor inactiveprojectcolor light dark system file browser files projects active inactive cards sidebar position left right dock comfortable width content column full studio plugins'.includes(word)))
  const writing = $derived(!search.length ? (section === all || section === general)
    : search.every(word => 'writing editor font size english line height fontsize lineheight englishfontfamily'.includes(word)
      || (dhivehiFeature.enabled && 'dhivehi dhivehifontfamily'.includes(word))))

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

  onDestroy(() => {
    flushSlider(true)
  })

  function select(next: string, text = '') {
    section = next
    query = text
    confirming = false
    target = ''
    onscrolltop()
  }

  // Follow an agent's change without moving keyboard focus out of chat.
  export async function reveal(id: string) {
    if (!content) return
    const control = controls.find(c => c.id === id)
    select(control ? control.group : general)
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

  function groupHeading(name: string): string {
    if (name === 'Interface') return 'Design tokens'
    if (name === 'Document') return 'Document layout'
    if (name === 'Layout') return 'Workspace layout'
    return name
  }
</script>

<div class="preferences" bind:this={content}>
  <div class="tools">
    <label class="search">
      <Search size={15} />
      <Input type="search" dir="ltr" placeholder="Search all controls" aria-label="Search all controls" value={query}
        oninput={event => select(section, event.currentTarget.value)} />
    </label>
    <Select class="section-select" aria-label="Appearance category" value={search.length ? '' : section} onchange={event => select(event.currentTarget.value)}>
      {#if search.length}<option disabled value="">Search results</option>{/if}
      {#each categories as name}
        <option value={name}>{name}{name === changed ? ' (' + modifiedCount + ')' : ''}</option>
      {/each}
    </Select>
    {#if section !== changed}
      {#if confirming && modifiedCount}
        <Button variant="ghost" size="sm" onclick={() => { confirming = false }}>Cancel</Button>
        <Button variant="danger" size="sm" onclick={() => { appearance.reset(); confirming = false }}>Confirm reset</Button>
      {:else}
        <Button size="sm" class="reset-all" disabled={!modifiedCount} onclick={() => { confirming = true }} title="Reset icon style, design tokens and widths">
          <RotateCcw size={13} />Reset ({modifiedCount})
        </Button>
      {/if}
    {/if}
  </div>
  {#if search.length}
    {#if matches.length || (!basics && !writing)}
      <p role="status">{matches.length} {matches.length === 1 ? 'control' : 'controls'} found</p>
    {/if}
  {:else if section === changed}
    <div class="summary">
      <h3>Modified controls</h3>
      {#if modifiedCount}
        {#if confirming}
          <Button variant="ghost" size="sm" onclick={() => { confirming = false }}>Cancel</Button>
          <Button variant="danger" size="sm" onclick={() => { appearance.reset(); confirming = false }}>Confirm reset</Button>
        {:else}
          <Button size="sm" onclick={() => { confirming = true }}><RotateCcw size={13} />Reset all</Button>
        {/if}
      {/if}
    </div>
    {#if iconModified}
      <AppearanceBasics iconOnly />
    {:else if !modifiedCount}
      <p>Icon style, design tokens and layout sizes are at their defaults.</p>
    {/if}
  {/if}
  {#if basics}
    <h3>Theme &amp; interface</h3>
    <AppearanceBasics {target} {onSliderInput} {onSliderCommit} />
  {/if}
  {#if writing}
    <h3>Writing canvas</h3>
    <AppearanceBasics writing {target} />
  {/if}
  {#if settings.fontsError && (writing || basics)}<p class="error" role="alert">{settings.fontsError}</p>{/if}
  {#each grouped as group (group.name)}
    <h3>{groupHeading(group.name)}</h3>
    <div class="control-group">
      {#each group.items as control (control.id)}
        {@const value = appearance.value(control.id)}
        {@const label = control.group + ' · ' + control.label}
        {@const tokenVar = primaryCssVar(control.id)}
        <div class="control" data-preference={control.id} class:focused={target === control.id}>
          <div class="control-meta">
            <label for={prefix + control.id} title={tokenVar}>{control.label}</label>
            <code class="token-var">{tokenVar}</code>
          </div>
          <Slider aria-label={label} min={control.min} max={control.max} step={control.step}
            {value} oninput={event => onSliderInput(control.id, event.currentTarget.valueAsNumber)}
            onchange={event => onSliderCommit(control.id, event.currentTarget.valueAsNumber)} />
          <div class="number">
            <Input id={prefix + control.id} type="number" min={control.min} max={control.max} step={control.step}
              {value} onchange={event => commit(event.currentTarget, control)}
              onkeydown={event => { if (event.key === 'Enter') event.currentTarget.blur() }} />
            <span class="unit">{control.unit}</span>
          </div>
          <IconButton size="sm" label={'Reset ' + label}
            title={'Reset to ' + control.defaultValue + control.unit} disabled={!appearance.modified(control.id)}
            onclick={() => appearance.reset(control.id)}><RotateCcw size={14} /></IconButton>
        </div>
      {/each}
    </div>
  {:else}
    {#if search.length && !basics && !writing}
      <Button onclick={() => select(all)}>Clear search</Button>
    {/if}
  {/each}
</div>

<style>
  .summary, .tools { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .tools { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); padding-block: 6px 12px; background: var(--frame); }
  .search { position: relative; flex: 1 1 190px; min-inline-size: 0; color: var(--quiet); }
  .search :global(svg) { position: absolute; inset-inline-start: 10px; inset-block-start: 50%; transform: translateY(-50%); }
  .search :global(input) { inline-size: 100%; padding-inline-start: calc(17px + 15px * var(--ui-icon-scale)); background: var(--paper); }
  .tools :global(.section-select) { flex: 0 1 170px; max-inline-size: 100%; background-color: var(--paper); }
  .tools :global(.reset-all) { font-variant-numeric: tabular-nums; background: var(--paper); box-shadow: var(--raise-1); color: var(--muted); }
  .tools :global(.reset-all:hover:not(:disabled)) { color: var(--ink); }
  h3 { font-size: var(--fs-13); font-weight: 600; color: var(--ink); margin: 22px 0 8px; }
  .tools + h3 { margin-block-start: 4px; }
  .summary { margin-block-end: var(--ui-row-gap); }
  .summary h3 { margin: 0; margin-inline-end: auto; }
  p { margin: 0 0 10px; color: var(--muted); font-size: var(--fs-13); }
  .summary + p { margin-top: 12px; }
  p.error { color: var(--danger); margin-block-start: 12px; }
  .control-group {
    gap: var(--ui-row-gap);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    border-radius: var(--r-card);
    background: var(--paper);
    box-shadow: var(--raise-1);
    overflow: hidden;
  }
  .control {
    display: grid;
    grid-template-columns: minmax(140px, 1fr) minmax(80px, .7fr) 92px 28px;
    align-items: center;
    padding: 10px 14px;
    gap: 10px;
  }
  .control + .control { border-block-start: 1px solid var(--line); }
  .control.focused { background: var(--selection); }
  .control-meta {
    display: grid;
    gap: 2px;
    min-inline-size: 0;
  }
  .control-meta label {
    color: var(--ink);
    font-size: var(--fs-13);
    font-weight: 500;
    overflow-wrap: anywhere;
  }
  .token-var {
    color: var(--quiet);
    font-size: var(--fs-11);
    line-height: 1.25;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .control :global(input[type="range"]) { width: 100%; margin: 0; padding: 0; }
  .number { display: flex; align-items: center; gap: 5px; color: var(--quiet); font-size: var(--fs-12); }
  .number :global(input[type="number"]) { width: 66px; padding-inline: 4px; text-align: center; font-variant-numeric: tabular-nums; color: var(--ink); }
  .unit { min-inline-size: 16px; }
  @container preferences (max-width: 520px) {
    .search { flex-basis: 100%; }
    .tools :global(.section-select) { flex: 1 1 0; }
    .tools :global(.section-select:has(~ .danger)) { flex-basis: 100%; }
  }
  @container preferences (max-width: 460px) {
    .control { grid-template-columns: minmax(0, 1fr) 92px 28px; gap: 6px; }
    .control-meta { grid-column: 1 / -1; }
  }
</style>
