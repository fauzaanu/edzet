<script module lang="ts">
  import type { BackgroundSpec, CutsSpec, TakeDetail, Rect, CutSegment } from './types'

  export function paint(bg: BackgroundSpec) {
    return bg.kind === 'solid' ? bg.colors[0] : `linear-gradient(${bg.angleDeg ?? 135}deg, ${bg.colors.join(',')})`
  }

  export function clock(ms: number) {
    const safe = Number.isFinite(ms) && ms > 0 ? ms : 0
    const seconds = Math.floor(safe / 1000)
    return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0')
  }

</script>

<script lang="ts">
  import { cameraCards, evaluateCamera, previewDimensions } from './camera'
  import CropBox from './CropBox.svelte'
  import OutroPreview from './OutroPreview.svelte'
  import { fitCrop } from './crop'
  import { outroDuration, outputTime } from './outro'
  import { Button, SegmentedControl, Slider } from '../ui'
  import { onDestroy, tick } from 'svelte'
  import { Play, Pause, Volume2, VolumeX, MonitorPlay } from '@lucide/svelte'

  let { take, cuts, time = $bindable(0), showFocus, selected, cropping = $bindable(false), oncrop }: {
    take: TakeDetail; cuts: CutsSpec; time: number; showFocus:boolean; selected?:CutSegment
    cropping:boolean; oncrop:(rect?:Rect)=>void
  } = $props()
  const canvas = $derived(cuts.canvas)
  const capture = $derived(take.meta.capture)
  const duration = $derived(take.meta.durationMediaMs)
  const portrait = $derived(canvas.aspectRatio === '9:16')
  const { width: outW, height: outH } = $derived(previewDimensions(canvas.aspectRatio, capture.width, capture.height))
  const frameless = $derived(canvas.aspectRatio === 'source' && canvas.paddingPct === 0 &&
    canvas.cornerRadiusPx === 0 && canvas.shadow === 'none')
  let width = $state(0), height = $state(0)
  const scale = $derived(Math.min(width / outW, height / outH))
  const outroMs = $derived(outroDuration(canvas.outro))
  const end = $derived(duration + outroMs)
  const last = $derived(cuts.segments.filter(s => s.action !== 'cut').at(-1))
  const lastFrame = $derived(Math.max(last?.srcStartMs ?? 0, (last?.srcEndMs ?? duration) - 1))
  const inOutro = $derived(outroMs > 0 && time >= duration)
  // Keep the decoded content and camera stationary beneath the dissolve.
  const sourceTime = $derived(inOutro ? lastFrame : time)
  const camera = $derived(evaluateCamera(cuts.camera, sourceTime))
  const hasSize = $derived(capture.width > 0 && capture.height > 0)
  const srcW = $derived(hasSize ? capture.width : outW), srcH = $derived(hasSize ? capture.height : outH)
  const cropScale = $derived(Math.min(width/srcW,height/srcH))
  const ratio = $derived(outW/outH * srcH/srcW)
  let playing = $state(false)
  let match = $state(false)
  let crop = $state<Rect>([0,0,1,1])
  const custom = $derived((inOutro ? last : selected)?.customCropRect)
  // Show the edited box immediately when paused. During playback use the
  // generated transition when present, including on older takes after save.
  const cards = $derived(cameraCards(canvas, camera, srcW, srcH, outW, outH,
    playing && camera.pane === 'custom' && camera.cropRect ? undefined : custom))
  const focus = $derived(showFocus && !custom && !inOutro && portrait && canvas.verticalFraming === 'pane-director' &&
    canvas.smartHtmlFocus !== false ? camera.focusRect : undefined)

  export async function editCrop() {
    if (!selected || selected.action === 'cut' || cropping) return
    pause()
    const initial = custom ?? cards[0].source
    match = !!custom && Math.abs(custom[2]/custom[3] - ratio) < .001
    crop = fitCrop(!custom && initial[2] === 1 && initial[3] === 1 ? [.1,.1,.8,.8] : initial)
    cropping = true
    await tick()
    stage.querySelector<HTMLButtonElement>('.crop .move')?.focus({ preventScroll:true })
  }
  let stage:HTMLDivElement
  function lock(value:string) {
    match = value === 'match'
    if (match) {
      const [x,y,w,h] = crop
      const [, ,nw,nh] = fitCrop(crop,ratio)
      crop = fitCrop([x+(w-nw)/2,y+(h-nh)/2,nw,nh])
    }
  }
  function finish(rect?:Rect) {
    cropping = false
    oncrop(rect)
  }
  const elevated = $derived(canvas.shadow === 'elevated')
  const shadow = $derived(canvas.shadow === 'none' ? 'none' :
    `0 ${scale * (elevated ? 14 : 6)}px ${scale * (elevated ? 56 : 24)}px rgb(0 0 0 / ${elevated ? .42 : .25})`)

  let video = $state<HTMLVideoElement>()
  let offline = $state(false), volume = $state(1)
  // Both cards sample one decoder and one audio clock. Redraw paused frames
  // after a seek, crop change, resize or the first decoded video frame.
  let decoded = $state(0)
  function renderCard(node: HTMLCanvasElement, index: number) {
    const context = node.getContext('2d')
    $effect(() => {
      const card = cropping ? { source:[0,0,1,1], width:srcW, height:srcH } : cards[index]
      const media = video
      void decoded
      if (!card || !context || !media || media.readyState < 2 || !scale) return
      const density = Math.min(1, (cropping ? cropScale : scale) * window.devicePixelRatio)
      const w = Math.max(1, Math.round(card.width * density)), h = Math.max(1, Math.round(card.height * density))
      if (node.width !== w) node.width = w
      if (node.height !== h) node.height = h
      const [x, y, sw, sh] = card.source
      context.drawImage(media, x * media.videoWidth, y * media.videoHeight,
        sw * media.videoWidth, sh * media.videoHeight, 0, 0, w, h)
    })
  }
  let frame = 0
  const skipped = $derived(cuts.segments.filter(s => s.action === 'cut').length)
  const contentMs = $derived(outputTime(cuts.segments, duration, duration, 0))
  const total = $derived(contentMs + outroMs)
  const elapsed = $derived(inOutro ? contentMs + time - duration : outputTime(cuts.segments,duration,time,outroMs))
  let started = 0
  function animateOutro(now:number) {
    time = Math.min(end, duration + Math.max(0, now-started))
    if (time < end) frame = requestAnimationFrame(animateOutro)
    else pause()
  }
  function startOutro(offset = 0) {
    pause()
    if (!outroMs) { time = duration; return }
    time = duration + offset
    if (video) video.currentTime = lastFrame / 1000
    started = performance.now() - offset
    playing = true
    frame = requestAnimationFrame(animateOutro)
  }
  export function previewOutro() { startOutro() }
  export function seek(ms: number) {
    const next = Math.max(0, Math.min(end, Math.round(ms)))
    if (playing && next >= duration && outroMs) return startOutro(next - duration)
    const resume = playing && inOutro
    if (resume) pause()
    time = next
    if (video) video.currentTime = (inOutro ? lastFrame : time) / 1000
    if (resume) void toggle()
  }
  $effect(() => {
    if (time > end || (!outroMs && time >= duration && playing)) {
      pause()
      time = end
    }
  })
  function sync() {
    if (!video) return
    const mediaMs = video.currentTime * 1000
    let position = mediaMs
    let rate = 1
    for (const s of cuts.segments) {
      if (position < s.srcStartMs) break
      if (position >= s.srcEndMs) continue
      if (s.action === 'cut') position = s.srcEndMs
      else {
        if (s.action === 'speed') rate = Math.min(10, Math.max(1, s.speed))
        break
      }
    }
    if (position >= duration || video.ended) return startOutro()
    if (position !== mediaMs) seek(position)
    else time = position
    if (video.playbackRate !== rate) video.playbackRate = rate
    video.muted = !volume || rate > cuts.audio.muteAboveSpeed
  }
  function animate() {
    if (!playing || inOutro) return
    sync()
    if (playing && !inOutro) frame = requestAnimationFrame(animate)
  }
  export function pause() {
    video?.pause()
    cancelAnimationFrame(frame)
    playing = false
  }
  onDestroy(pause)

  async function toggle() {
    if (playing) return pause()
    if (time >= end) seek(0)
    if (inOutro) return startOutro(time-duration)
    if (!video) return startOutro()
    playing = true
    sync()
    if (!playing || inOutro) return
    try {
      await video.play()
      animate()
    } catch (error) {
      if (!(error instanceof DOMException && error.name === 'AbortError')) { pause(); offline = true }
    }
  }
</script>

<div class="stage" bind:this={stage} bind:clientWidth={width} bind:clientHeight={height}>
  <div class="output" class:frameless style:width={(cropping ? srcW * cropScale : outW * scale) + 'px'} style:height={(cropping ? srcH * cropScale : outH * scale) + 'px'} style:background={paint(canvas.background)}>
    {#if take.previewUrl && !offline}
      <!-- svelte-ignore a11y_media_has_caption (local user recording) -->
      <video bind:this={video} src={take.previewUrl} playsinline preload="auto" hidden
        onloadeddata={() => decoded++} onseeked={() => decoded++}
        bind:volume onerror={() => { if (!inOutro) pause(); offline = true }}></video>
    {/if}
    {#if cropping}
      {#if take.previewUrl && !offline}<canvas use:renderCard={0}></canvas>
      {:else}<div class="poster">Preview unavailable</div>{/if}
      <CropBox bind:rect={crop} ratio={match ? ratio : 0} width={srcW} height={srcH}
        cancel={() => cropping = false} apply={() => finish(crop)}/>
    {:else}
      {#each cards as card, i}
        <!-- ui-ignore radius -- Scaled recording corners must match the exported frame. -->
        <div class="capture" style:inset-inline-start={card.x * scale + 'px'} style:inset-block-start={card.y * scale + 'px'}
          style:width={card.width * scale + 'px'} style:height={card.height * scale + 'px'}
          style:border-radius={canvas.cornerRadiusPx * scale + 'px'} style:box-shadow={shadow}>
          {#if take.previewUrl && !offline}
            <canvas use:renderCard={i}></canvas>
          {:else}
            <div class="poster">
              <div><MonitorPlay size="3em" strokeWidth={1.3} /><strong dir="auto">{take.meta.title}</strong>
                <span>{capture.width} × {capture.height} · {capture.fps} fps</span></div>
            </div>
          {/if}
          {#if focus && i === 0}
            {@const [x,y,w,h] = card.source}
            <div class="focus" class:above={(focus[1]-y)/h*card.height*scale > 26} style:inset-inline-start={(focus[0]-x)/w*100+'%'} style:inset-block-start={(focus[1]-y)/h*100+'%'}
              style:inline-size={focus[2]/w*100+'%'} style:block-size={focus[3]/h*100+'%'}>
              <span>{camera.focusKind === 'dialog' ? 'Modal' : camera.focusKind || 'Focus'}</span>
            </div>
          {/if}
        </div>
      {/each}
      {#if inOutro && canvas.outro}
        <OutroPreview spec={canvas.outro} background={canvas.background} elapsed={time-duration}/>
      {/if}
    {/if}
  </div>
</div>
<div class="transport">
  {#if cropping}
    <SegmentedControl label="Lock aspect" value={match ? 'match' : 'free'}
      options={[{ id:'match', label:'Match frame', disabled:ratio < .12 || ratio > 1/.12 }, { id:'free', label:'Free' }]} onchange={lock}/>
    <span class="size">{Math.round(crop[2]*srcW)} × {Math.round(crop[3]*srcH)} px · {crop[2].toFixed(2)} × {crop[3].toFixed(2)}</span>
    <Button size="sm" variant="ghost" onclick={() => finish()}>Reset to Auto</Button>
    <Button size="sm" variant="ghost" onclick={() => cropping = false}>Cancel</Button>
    <Button size="sm" variant="primary" onclick={() => finish(crop)}>Apply</Button>
  {:else}
    <Button variant="ghost" size="sm" title={playing ? 'Pause' : 'Play'} aria-label={playing ? 'Pause' : 'Play'} disabled={(!video && !outroMs) || !total} onclick={toggle}>
      {#if playing}<Pause size={15} fill="currentColor" />{:else}<Play size={15} fill="currentColor" />{/if}
    </Button>
    <span><b>{clock(elapsed)}</b> / {clock(total)}</span>
    <span>Raw {clock(duration)} → {clock(total)}</span>
    {#if skipped}<span class="badge">Skipping {skipped} cut{skipped === 1 ? '' : 's'}</span>{/if}
    {#if !take.previewUrl || offline}<span>Preview unavailable</span>{/if}
    {#if capture.desktopAudio || capture.microphone}
      <label>{#if volume}<Volume2 size={15} />{:else}<VolumeX size={15} />{/if}
        <Slider aria-label="Preview volume" min="0" max="1" step=".01" bind:value={volume} />
      </label>
    {/if}
  {/if}
</div>

<style>
  .size { min-inline-size:185px; text-align:center }
  .focus { position:absolute; border:1px dashed var(--accent-solid); background:color-mix(in srgb,var(--accent-solid) 5%,transparent); border-radius:var(--r-option); pointer-events:none }
  .focus span { position:absolute; inset:4px auto auto 4px; padding:2px 6px; border-radius:var(--r-full); color:var(--on-accent); background:var(--accent-solid); font-size:var(--fs-11); text-transform:capitalize }
  .focus.above span { inset-block-start:-24px }
  .stage, .output, .poster { display:grid; place-items:center; overflow:hidden }
  .stage { flex:1; min-height:120px; margin:20px 20px 0; contain:size }
  .output { position:relative; border-radius:var(--r-option) }
  .output.frameless { border-radius:0 }
  .capture { position:absolute; overflow:hidden; container-type:inline-size; background:var(--shade) }
  canvas, .poster { display:block; width:100%; height:100% }
  .poster { display:grid; color:var(--ink); background:linear-gradient(120deg,var(--paper),var(--active-project)); font:2.2cqw system-ui }
  .poster div { display:grid; justify-items:center; gap:.7em; max-width:80%; min-width:0 }
  .poster strong { font:500 calc(var(--fs-normal) * 2) Georgia,serif; max-width:100%; white-space:nowrap; overflow:hidden; text-overflow:ellipsis }
  .transport, label { display:flex; align-items:center; gap:10px }
  .transport { padding:10px 16px; flex-wrap:wrap; font-size:var(--fs-12); font-variant-numeric:tabular-nums; color:var(--muted) }
  b { color:var(--ink) }
  .badge { background:var(--pill); border-radius:var(--r-option); padding:3px 6px }
  label { margin-inline-start:auto }
  .transport :global(input) { width:68px }
</style>
