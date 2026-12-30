<script lang="ts">
  import { Button, Select, Slider } from '../ui'
  import { Flag, Scissors, WandSparkles, RotateCcw } from '@lucide/svelte'
  import { clock } from './PreviewStage.svelte'
  import type { CutSegment, Marker } from './types'

  let { segments, markers, duration, time, seek, edit, trim }: {
    segments: CutSegment[]; markers: Marker[]; duration: number; time: number
    seek: (ms: number) => void; edit: (segments: CutSegment[]) => void; trim: (preset: string) => void
  } = $props()

  let preset = $state('balanced')
  const index = $derived.by(() => {
    const i = segments.findIndex(s => time >= s.srcStartMs && time < s.srcEndMs)
    if (i >= 0) return i
    return segments.length > 0 && time >= duration ? segments.length - 1 : -1
  })
  const selected = $derived(segments[index])
  const splitMs = $derived(Math.round(time))
  const canSplit = $derived(selected && splitMs > selected.srcStartMs && splitMs < selected.srcEndMs)
  const actions = [1, 0, 2, 4, 6, 8, 10]
  const action = (s: CutSegment) => s.action === 'cut' ? 0 : s.action === 'keep' ? 1 : s.speed
  const label = (speed: number) => speed === 1 ? 'Keep' : speed === 0 ? 'Cut' : speed + '×'
  const percent = (ms: number) => Math.max(0, Math.min(100, ms / Math.max(1, duration) * 100)) + '%'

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
    if (rail.closest('[inert]') || !(e.target instanceof Element)) return
    if (e.target !== document.body && !e.target.closest('.recorder-studio')) return
    if (e.target.closest('input:not([type=range]), select, textarea, [contenteditable]')) return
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
    seek((e.clientX - rect.left) / rect.width * duration)
  }
</script>

<svelte:window onkeydown={shortcut} />
<div class="timeline" dir="ltr">
  <div class="tools">
    <Button size="sm" onclick={() => trim(preset)}><WandSparkles size={14}/>Auto-Trim</Button>
    <Select aria-label="Trim preset" bind:value={preset}>
      <option value="balanced">Balanced</option><option value="tight">Tight</option><option value="gentle">Gentle</option>
    </Select>
    <Button variant="ghost" size="sm" onclick={() => edit([{ id:'s1', srcStartMs:0, srcEndMs:duration, action:'keep', speed:1 }])}>
      <RotateCcw size={13}/>Reset Cuts
    </Button>
    <Button variant="ghost" size="sm" title="Split at playhead (S)" disabled={!canSplit} onclick={split}><Scissors size={14}/>Split</Button>
    <Select aria-label="Segment action" disabled={!selected} value={selected ? action(selected) : 1}
      onchange={e => setAction(Number(e.currentTarget.value))}>
      {#each actions as speed}<option value={speed}>{label(speed)}</option>{/each}
    </Select>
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
      {#each [0,1,2,3,4] as n}<span>{clock(duration * n / 4)}</span>{/each}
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
    <div class="clips">
      {#each segments as segment, i}
        {@const name = label(action(segment))}
        <Button variant="plain" class={[segment.action, { current: index === i }]} aria-current={index === i ? 'true' : undefined}
          style="inset-inline-start: {percent(segment.srcStartMs)}; width: {percent(segment.srcEndMs - segment.srcStartMs)}"
          title={name + ' · ' + clock(segment.srcStartMs) + ' – ' + clock(segment.srcEndMs)}
          aria-label={name + ' segment ' + (i + 1)}
          onclick={e => { if (!e.detail) seek(segment.srcStartMs) }}>
          {#if segment.action !== 'keep'}<span>{name}</span>{/if}
        </Button>
      {/each}
    </div>
    <div class="head" style:inset-inline-start={percent(time)}></div>
  </div>
  <Slider aria-label="Playhead" aria-valuetext={clock(time) + ' of ' + clock(duration)}
    onkeydown={e => {
      const direction = ['ArrowRight', 'ArrowUp'].includes(e.key) ? 1 : ['ArrowLeft', 'ArrowDown'].includes(e.key) ? -1 : 0
      if (!direction || e.isComposing) return
      e.preventDefault()
      seek(time + direction * (e.shiftKey ? 5000 : 1000))
    }} min="0" max={duration} value={time} oninput={e => seek(e.currentTarget.valueAsNumber)}/>
</div>

<style>
  .timeline { border-top:1px solid var(--line); padding:12px 16px; background:var(--surface); container-type:inline-size }
  .tools, .ruler { display:flex; align-items:center }
  .tools { gap:5px; flex-wrap:wrap; margin-bottom:14px }
  .tools :global(select) { min-height:28px; font-size:var(--fs-12); padding:2px 5px }
  .tools :global(button) { padding-inline:7px }
  .tools :global(select:last-child) { margin-inline-start:auto }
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
  .clips span { background:var(--surface); padding:2px 5px; border-radius:var(--r-option); font-size:var(--fs-11) }
  @container (max-width:34px) { .clips span { display:none } }
  .head { position:absolute; top:18px; bottom:-4px; width:2px; margin-inline-start:-1px; background:var(--ink); pointer-events:none }
  .head::before { content:''; position:absolute; inset-inline-start:-4px; width:10px; height:10px; background:inherit; clip-path:polygon(0 0,100% 0,100% 60%,50% 100%,0 60%) }
  .timeline :global(input) { display:block; width:100%; margin:8px 0 0 }
</style>
