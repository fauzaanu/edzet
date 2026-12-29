<script lang="ts">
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
<div class="timeline">
  <div class="tools">
    <button class="sm" onclick={() => trim(preset)}><WandSparkles size={14}/>Auto-Trim</button>
    <select aria-label="Trim preset" bind:value={preset}>
      <option value="balanced">Balanced</option><option value="tight">Tight</option><option value="gentle">Gentle</option>
    </select>
    <button class="sm ghost" onclick={() => edit([{ id:'s1', srcStartMs:0, srcEndMs:duration, action:'keep', speed:1 }])}>
      <RotateCcw size={13}/>Reset Cuts
    </button>
    <button class="sm ghost" title="Split at playhead (S)" disabled={!canSplit} onclick={split}><Scissors size={14}/>Split</button>
    <select aria-label="Segment action" disabled={!selected} value={selected ? action(selected) : 1}
      onchange={e => setAction(Number(e.currentTarget.value))}>
      {#each actions as speed}<option value={speed}>{label(speed)}</option>{/each}
    </select>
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
        <button class={marker.type} style:left={percent(marker.tMs)} style:width={percent(end - marker.tMs)}
          {title} aria-label={title} onclick={() => seek(marker.tMs)}>
          {#if marker.type === 'manual_marker'}<Flag size={12} fill="currentColor"/>{/if}
        </button>
      {/each}
    </div>
    <div class="clips">
      {#each segments as segment, i}
        {@const name = label(action(segment))}
        <button class={segment.action} class:current={index === i} aria-current={index === i ? 'true' : undefined}
          style:left={percent(segment.srcStartMs)} style:width={percent(segment.srcEndMs - segment.srcStartMs)}
          title={name + ' · ' + clock(segment.srcStartMs) + ' – ' + clock(segment.srcEndMs)}
          aria-label={name + ' segment ' + (i + 1)}
          onclick={e => { if (!e.detail) seek(segment.srcStartMs) }}>
          {#if segment.action !== 'keep'}<span>{name}</span>{/if}
        </button>
      {/each}
    </div>
    <div class="head" style:left={percent(time)}></div>
  </div>
  <input type="range" aria-label="Playhead" aria-valuetext={clock(time) + ' of ' + clock(duration)}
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
  .tools select { min-height:28px; font-size:12px; padding:2px 5px }
  .tools button { padding-inline:7px }
  .tools select:last-child { margin-left:auto }
  .rail { position:relative; touch-action:none; cursor:crosshair }
  .ruler { justify-content:space-between; font-size:11px; font-variant-numeric:tabular-nums; color:var(--muted) }
  .markers, .clips { position:relative }
  .markers { height:26px }
  .markers button:focus-visible { z-index:1; background:var(--ink); color:var(--surface) }
  .markers button { padding:0; min-height:0; border:0; position:absolute; top:6px; height:4px; min-width:3px; border-radius:2px; background:var(--accent) }
  .markers .ai_thinking_start { top:12px; background:#9581ce }
  .markers .tool_start { top:18px; background:#c58a43 }
  .markers .click { top:11px; min-width:5px; height:5px; border-radius:50%; background:var(--muted) }
  .markers .view_switch { height:15px; min-width:2px; background:var(--ink) }
  .markers .manual_marker { background:none; color:var(--accent); height:14px; min-width:12px; margin-left:-2px }
  .clips { height:40px }
  .clips button { position:absolute; padding:0; min-width:0; height:100%; border:1px solid var(--surface); border-radius:5px;
    background:color-mix(in srgb,var(--accent) 22%,var(--surface)); cursor:crosshair; container-type:inline-size }
  .clips .speed { background:color-mix(in srgb,#9180cf 38%,var(--surface)) }
  .clips .cut { background:repeating-linear-gradient(120deg,var(--pill) 0 4px,var(--line) 4px 6px); color:var(--muted) }
  .clips .current { border-color:var(--accent) }
  .clips span { background:var(--surface); padding:2px 5px; border-radius:5px; font-size:11px }
  @container (max-width:34px) { .clips span { display:none } }
  .head { position:absolute; top:18px; bottom:-4px; width:2px; margin-left:-1px; background:var(--ink); pointer-events:none }
  .head::before { content:''; position:absolute; left:-4px; width:10px; height:10px; background:inherit; clip-path:polygon(0 0,100% 0,100% 60%,50% 100%,0 60%) }
  input { display:block; width:100%; margin:8px 0 0 }
</style>
