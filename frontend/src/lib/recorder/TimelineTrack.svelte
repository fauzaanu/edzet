<script lang="ts">
  import { Button, Select, Slider } from '../ui'
  import Disclosure from '../ui/Disclosure.svelte'
  import { Crop, Flag, Scissors, WandSparkles, RotateCcw, SlidersHorizontal } from '@lucide/svelte'
  import AutoTrimRules from './AutoTrimRules.svelte'
  import { presets, presetRules, segmentLabel, speeds, takeCategories, trimOptions, type TrimRules } from './trim'
  import { clock } from './PreviewStage.svelte'
  import type { AutoTrimCategoryId, AutoTrimOptions, CutSegment, DetectedCategory, Marker, TakeActivityAnalysis, TrimPreset } from './types'

  let { segments, markers, duration, time, seek, edit, trim, detected, scan, portrait, fit, available, applying, cropping, editCrop, outroMs }: {
    cropping:boolean; editCrop:()=>void; outroMs:number
    detected?: DetectedCategory[]; scan: () => Promise<TakeActivityAnalysis>
    portrait: boolean; fit: boolean; available: boolean; applying: boolean
    segments: CutSegment[]; markers: Marker[]; duration: number; time: number
    seek: (ms: number) => void; edit: (segments: CutSegment[]) => void; trim: (options: AutoTrimOptions) => void
  } = $props()

  const categories = $derived(takeCategories(detected, duration))
  let hoveredCategory = $state<AutoTrimCategoryId>()
  let preset = $state<TrimPreset>('balanced')
  let custom = $state<{ base: TrimPreset; rules: TrimRules }>()
  let customized = $state(false)
  let expanded = $state(false)
  const rules = $derived(customized && custom ? custom.rules : presetRules(preset, available))
  function apply() { trim(trimOptions(preset, rules, categories)) }
  function change(next: TrimRules) {
    custom = { base:preset, rules:next }
    customized = true
    apply()
  }
  function selectPreset(value: string) {
    if (value === 'custom') {
      custom ??= { base:preset, rules:presetRules(preset, available) }
      preset = custom.base
      customized = true
      expanded = true
    } else {
      preset = value as TrimPreset
      customized = false
    }
  }
  const endTime = $derived(duration + outroMs)
  const index = $derived.by(() => {
    const i = segments.findIndex(s => time >= s.srcStartMs && time < s.srcEndMs)
    if (i >= 0) return i
    return segments.length > 0 && !outroMs && time >= duration ? segments.length - 1 : -1
  })
  const selected = $derived(segments[index])
  const selectedLabel = $derived(selected ? segmentLabel(selected) : '')
  const splitMs = $derived(Math.round(time))
  const canSplit = $derived(selected && splitMs > selected.srcStartMs && splitMs < selected.srcEndMs)
  const actions = [1, 0, ...speeds]
  const action = (s: CutSegment) => s.action === 'cut' ? 0 : s.action === 'keep' ? 1 : s.speed
  const label = (speed: number) => speed === 1 ? 'Keep' : speed === 0 ? 'Cut' : speed + '×'
  const percent = (ms: number) => Math.max(0, Math.min(100, ms / Math.max(1, endTime) * 100)) + '%'

  function setAction(value: number) {
    if (!selected) return
    const next = segments.slice()
    next[index] = { ...selected, action: value === 0 ? 'cut' : value === 1 ? 'keep' : 'speed', speed: value || 1, reason: 'manual' }
    edit(next)
  }
  function split() {
    if (!canSplit) return
    const next = segments.slice()
    next.splice(index, 1, { ...selected, srcEndMs: splitMs }, { ...selected, id: crypto.randomUUID(), srcStartMs: splitMs })
    edit(next)
  }
  function shortcut(e: KeyboardEvent) {
    if (e.isComposing || e.defaultPrevented || e.repeat || e.metaKey || e.ctrlKey || e.altKey || e.key.toLowerCase() !== 's') return
    if (applying || document.querySelector('dialog[open]') || rail.closest('[inert]') || !(e.target instanceof Element)) return
    if (e.target !== document.body && !e.target.closest('.recorder-studio')) return
    if (e.target.closest('input:not([type=range]), .ui-select, [role=listbox], textarea, [contenteditable]')) return
    e.preventDefault()
    split()
  }

  const events = $derived.by(() => {
    const open = new Map<string, { marker: Marker; end: number }[]>()
    const rail: { marker: Marker; end: number }[] = []
    for (const marker of markers ?? []) {
      if (marker.type === 'cursor') continue
      const kind = marker.type.replace(/_(start|end)$/, '')
      const key = [kind, marker.runId, marker.tool].join('/')
      const entry = { marker, end: marker.tMs }
      if (['typing', 'ai_thinking', 'tool'].includes(kind)) {
        if (marker.type.endsWith('_end')) {
          const start = open.get(key)?.shift()
          if (start) start.end = marker.tMs
          continue
        }
        if (!open.has(key)) open.set(key, [])
        open.get(key)!.push(entry)
      } else if (!['click', 'view_switch', 'manual_marker'].includes(kind)) continue
      rail.push(entry)
    }
    return rail
  })

  let rail: HTMLDivElement
  function scrub(e: PointerEvent) {
    const rect = rail.getBoundingClientRect()
    seek((e.clientX - rect.left) / rect.width * endTime)
  }
</script>

<svelte:window onkeydown={shortcut} />
<div class="timeline" dir="ltr" inert={cropping}>
  <Disclosure open={expanded}>
    <AutoTrimRules {categories} {scan} {available} {rules} {change} {apply} highlight={id => hoveredCategory = id}/>
  </Disclosure>
  <div class="tools">
    <Button size="sm" disabled={applying} onclick={apply}><WandSparkles size={14}/>Auto-Trim</Button>
    <Select size="sm" label="Trim preset" value={customized ? 'custom' : preset} onchange={e => selectPreset(e.currentTarget.value)}>
      {#each presets as name}<option value={name}>{name[0].toUpperCase() + name.slice(1)}</option>{/each}
      <option value="custom">Custom</option>
    </Select>
    <Button variant="ghost" size="sm" class="rules" aria-expanded={expanded} onclick={() => expanded = !expanded}>
      <SlidersHorizontal size={14}/>Rules
    </Button>
    <Button variant="ghost" size="sm" title="Reset cuts" aria-label="Reset Cuts" disabled={applying}
      onclick={() => edit([{ id:'s1', srcStartMs:0, srcEndMs:duration, action:'keep', speed:1 }])}>
      <RotateCcw size={14}/>
    </Button>
    <Button variant="ghost" size="sm" title="Split at playhead (S)" disabled={applying || !canSplit} onclick={split}><Scissors size={14}/>Split</Button>
    <Select size="sm" label="Segment action" disabled={applying || !selected} value={selected ? action(selected) : 1}
      onchange={e => setAction(Number(e.currentTarget.value))}>
      {#each actions as speed}<option value={speed}>{label(speed)}</option>{/each}
    </Select>
    <label>Frame
      <Select size="sm" label="Frame" title={!portrait ? 'Pane framing is available in 9:16.' : fit ? 'Choosing a pane switches Fit to Smart Pane.' : undefined}
        disabled={!portrait || applying || !selected || selected.action === 'cut' || !!selected.customCropRect}
        value={portrait ? selected?.paneOverride ?? '' : ''} onchange={e => {
          const paneOverride = e.currentTarget.value as CutSegment['paneOverride']
          edit(segments.map((s, i) => i === index ? { ...s, paneOverride } : s))
        }}>
        <option value="">Auto</option><option value="chat">Chat</option><option value="workspace">Workspace</option>
        <option value="extension">Extension</option><option value="projects">Projects</option>
        <option value="split-stack">Split Stack</option><option value="full">Full</option>
      </Select>
    </label>
    <Button size="sm" class="crop-button" disabled={applying || !selected || selected.action === 'cut'} onclick={editCrop}>
      <Crop size={14}/>{selected?.customCropRect ? 'Edit crop' : 'Custom crop'}
    </Button>
    <span role="status" title={selectedLabel}>{applying ? 'Trimming…' : selectedLabel === 'keep' ? '' : selectedLabel}</span>
  </div>
  <div class="rail" bind:this={rail} role="group" tabindex="-1" aria-label="Recording timeline"
    onpointerdown={e => {
      if (e.button !== 0 || (e.target instanceof Element && e.target.closest('.markers button'))) return
      rail.focus({ preventScroll:true })
      rail.setPointerCapture(e.pointerId)
      scrub(e)
    }}
    onpointermove={e => { if (rail.hasPointerCapture(e.pointerId)) scrub(e) }}>
    <div class="ruler">
      {#each [0,1,2,3,4] as n}<span>{clock(endTime * n / 4)}</span>{/each}
    </div>
    <div class="markers">
      {#each events as {marker, end}}
        {@const title = [marker.label, marker.type.replaceAll('_', ' '), marker.tool, marker.zone,
          clock(marker.tMs) + (end > marker.tMs ? ' – ' + clock(end) : '')].filter(Boolean).join(' · ')}
        <Button variant="plain" class={marker.type} style="inset-inline-start: {percent(marker.tMs)}; width: {percent(end - marker.tMs)}"
          {title} aria-label={title} onclick={() => seek(marker.tMs)}>
          {#if marker.type === 'manual_marker'}<Flag size={12} fill="currentColor"/>{/if}
        </Button>
      {/each}
    </div>
    {#if outroMs}
      <span class="outro-label">Outro · {(outroMs/1000).toFixed(1)}s</span>
    {/if}
    <div class="clips">
      {#if outroMs}
        <Button variant="plain" class="outro" aria-label="Seek to outro" aria-current={time >= duration}
          style="inset-inline-start:{percent(duration)}; width:{percent(outroMs)}" onclick={e => { if (!e.detail) seek(duration) }}/>
      {/if}
      {#each segments as segment, i}
        {@const name = segmentLabel(segment)}
        <Button variant="plain" class={[segment.action, { current: index === i, highlighted: expanded && hoveredCategory && segment.reason === hoveredCategory }]} aria-current={index === i ? 'true' : undefined}
          style="inset-inline-start: {percent(segment.srcStartMs)}; width: {percent(segment.srcEndMs - segment.srcStartMs)}"
          title={name + ' · ' + clock(segment.srcStartMs) + ' – ' + clock(segment.srcEndMs)}
          aria-label={name + ' segment ' + (i + 1)}
          onclick={e => { if (!e.detail) seek(segment.srcStartMs) }}>
          {#if name !== 'keep'}<span>{name}</span>{/if}
        </Button>
      {/each}
    </div>
    <div class="head" style:inset-inline-start={percent(time)}></div>
  </div>
  <Slider aria-label="Playhead" aria-valuetext={clock(time) + ' of ' + clock(endTime)}
    onkeydown={e => {
      const direction = ['ArrowRight', 'ArrowUp'].includes(e.key) ? 1 : ['ArrowLeft', 'ArrowDown'].includes(e.key) ? -1 : 0
      if (!direction || e.isComposing) return
      e.preventDefault()
      seek(time + direction * (e.shiftKey ? 5000 : 1000))
    }} min="0" max={endTime} value={time} oninput={e => seek(e.currentTarget.valueAsNumber)}/>
</div>

<style>
  .outro-label { position:absolute; inset-inline-end:0; inset-block-start:19px; z-index:var(--z-sticky); border-radius:var(--r-full); color:var(--accent); background:color-mix(in srgb,var(--accent-solid) 12%,var(--surface)); padding:2px 6px; font-size:var(--fs-11); pointer-events:none }
  .clips :global(button.outro) { background:var(--selection) }
  .tools :global(.crop-button) { inline-size:110px }
  .timeline { flex:none; border-top:1px solid var(--line); padding:12px 16px; background:var(--surface); container-type:inline-size }
  .tools, .ruler { display:flex; align-items:center }
  .tools { gap:5px; flex-wrap:wrap; margin-bottom:14px }
  .tools :global(.ui-select) { min-block-size:28px; font-size:var(--fs-12) }
  .tools :global(.rules[aria-expanded=true]) { color:var(--accent); background:radial-gradient(ellipse closest-side,var(--rail-active-bg),transparent) }
  .tools label { display:flex; align-items:center; gap:5px; color:var(--muted) }
  .tools span { font-size:var(--fs-11); color:var(--muted); inline-size:116px; white-space:nowrap; text-overflow:ellipsis; overflow:hidden }
  .tools :global(.ui-button) { padding-inline:7px }
  .rail { position:relative; touch-action:none; cursor:crosshair }
  .ruler { justify-content:space-between; font-size:var(--fs-11); font-variant-numeric:tabular-nums; color:var(--muted) }
  .markers, .clips { position:relative }
  .markers { height:26px }
  .markers :global(button:focus-visible) { z-index:var(--z-sticky); background:var(--ink); color:var(--surface) }
  .markers :global(button) { padding:0; min-height:0; border:0; position:absolute; top:6px; height:4px; min-width:3px; border-radius:var(--r-mark); background:var(--accent) }
  .markers :global(.ai_thinking_start) { top:12px; background:var(--ai-teal) }
  .markers :global(.tool_start) { top:18px; background:var(--warning) }
  .markers :global(.click) { top:11px; min-width:5px; height:5px; border-radius:var(--r-circle); background:var(--muted) }
  .markers :global(.view_switch) { height:15px; min-width:2px; background:var(--ink) }
  .markers :global(.manual_marker) { background:none; color:var(--accent); height:14px; min-width:12px; margin-inline-start:-2px }
  .clips { height:40px }
  .clips :global(button) { display:inline-flex; align-items:center; justify-content:center; position:absolute; padding:0; min-width:0; height:100%; border:1px solid var(--surface); border-radius:var(--r-option);
    background:color-mix(in srgb,var(--accent) 22%,var(--surface)); cursor:crosshair; container-type:inline-size }
  .clips :global(.speed) { background:color-mix(in srgb,var(--ai-teal) 38%,var(--surface)) }
  .clips :global(.cut) { background:repeating-linear-gradient(120deg,var(--pill) 0 4px,var(--line) 4px 6px); color:var(--muted) }
  .clips :global(.current) { border-color:var(--accent) }
  .clips :global(button.highlighted) { background:color-mix(in srgb,var(--accent-solid) 44%,var(--surface)); border-color:var(--accent); color:var(--ink) }
  .clips :global(button.highlighted span) { background:var(--accent-solid); color:var(--on-accent) }
  .clips span { max-inline-size:100%; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; background:var(--surface); padding:2px 5px; border-radius:var(--r-option); font-size:var(--fs-11) }
  @container (max-width:34px) { .clips span { display:none } }
  .head { position:absolute; top:18px; bottom:-4px; width:2px; margin-inline-start:-1px; background:var(--ink); pointer-events:none }
  .head::before { content:''; position:absolute; inset-inline-start:-4px; width:10px; height:10px; background:inherit; clip-path:polygon(0 0,100% 0,100% 60%,50% 100%,0 60%) }
  .timeline :global(input[type=range]) { display:block; width:100%; margin:8px 0 0 }
</style>
