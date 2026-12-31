<script module lang="ts">
  import type { BackgroundSpec, CutsSpec, TakeDetail } from './types'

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
  import { cameraCards, evaluateCamera } from './camera'
  import { Button, Slider } from '../ui'
  import { onDestroy } from 'svelte'
  import { Play, Pause, Volume2, VolumeX, MonitorPlay } from '@lucide/svelte'

  let { take, cuts, time = $bindable(0) }: { take: TakeDetail; cuts: CutsSpec; time: number } = $props()
  const canvas = $derived(cuts.canvas)
  const capture = $derived(take.meta.capture)
  const duration = $derived(take.meta.durationMediaMs)
  const portrait = $derived(canvas.aspectRatio === '9:16')
  const outW = $derived(({ '16:9': 1920, '9:16': 1080, '1:1': 1080, '4:3': 1440 })[canvas.aspectRatio])
  const outH = $derived(portrait ? 1920 : 1080)
  let width = $state(0), height = $state(0)
  const scale = $derived(Math.min(width / outW, height / outH))
  const cards = $derived(cameraCards(canvas, evaluateCamera(cuts.camera, time), capture.width || outW, capture.height || outH, outW, outH))
  const elevated = $derived(canvas.shadow === 'elevated')
  const shadow = $derived(canvas.shadow === 'none' ? 'none' :
    `0 ${scale * (elevated ? 14 : 6)}px ${scale * (elevated ? 56 : 24)}px rgb(0 0 0 / ${elevated ? .42 : .25})`)

  let video = $state<HTMLVideoElement>()
  let offline = $state(false), playing = $state(false), volume = $state(1)
  // Both cards sample one decoder and one audio clock. Redraw paused frames
  // after a seek, crop change, resize or the first decoded video frame.
  let decoded = $state(0)
  function renderCard(node: HTMLCanvasElement, index: number) {
    const context = node.getContext('2d')
    $effect(() => {
      const card = cards[index]
      const media = video
      void decoded
      if (!card || !context || !media || media.readyState < 2 || !scale) return
      const density = Math.min(1, scale * window.devicePixelRatio)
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
  function outputTime(position: number) {
    return cuts.segments.reduce((sum, s) => sum + (s.action === 'cut' ? 0 :
      Math.round(Math.max(0, Math.min(position, s.srcEndMs) - s.srcStartMs) / (s.action === 'speed' ? s.speed : 1))), 0)
  }
  const total = $derived(outputTime(duration))

  export function seek(ms: number) {
    time = Math.max(0, Math.min(duration, Math.round(ms)))
    if (video) video.currentTime = time / 1000
  }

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
    if (position !== mediaMs) seek(position)
    else time = position
    if (video.playbackRate !== rate) video.playbackRate = rate
    video.muted = !volume || rate > cuts.audio.muteAboveSpeed
    if (position >= duration) video.pause()
  }

  function animate() {
    sync()
    if (video && !video.paused) frame = requestAnimationFrame(animate)
  }
  export function pause() { video?.pause() }
  function stop() {
    cancelAnimationFrame(frame)
    playing = false
  }
  onDestroy(stop)

  async function toggle() {
    if (!video) return
    if (!video.paused) return video.pause()
    if (time >= duration || outputTime(time) >= total) seek(0)
    sync()
    try { await video.play() }
    catch (error) {
      if (!(error instanceof DOMException && error.name === 'AbortError')) offline = true
    }
  }
</script>

<div class="stage" bind:clientWidth={width} bind:clientHeight={height}>
  <div class="output" style:width={outW * scale + 'px'} style:height={outH * scale + 'px'} style:background={paint(canvas.background)}>
    {#if take.previewUrl && !offline}
      <!-- svelte-ignore a11y_media_has_caption (local user recording) -->
      <video bind:this={video} src={take.previewUrl} playsinline preload="auto" hidden
        onloadeddata={() => decoded++} onseeked={() => decoded++}
        bind:volume onplay={() => { playing = true; animate() }} onpause={stop}
        onended={() => { stop(); time = duration }} onerror={() => { stop(); offline = true }}></video>
    {/if}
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
      </div>
    {/each}
  </div>
</div>
<div class="transport">
  <Button variant="ghost" size="sm" title={playing ? 'Pause' : 'Play'} aria-label={playing ? 'Pause' : 'Play'} disabled={!video || !total} onclick={toggle}>
    {#if playing}<Pause size={15} fill="currentColor" />{:else}<Play size={15} fill="currentColor" />{/if}
  </Button>
  <span><b>{clock(outputTime(time))}</b> / {clock(total)}</span>
  <span>Raw {clock(duration)} → {clock(total)}</span>
  {#if skipped}<span class="badge">Skipping {skipped} cut{skipped === 1 ? '' : 's'}</span>{/if}
  {#if !take.previewUrl || offline}<span>Preview unavailable</span>{/if}
  {#if capture.desktopAudio || capture.microphone}
    <label>{#if volume}<Volume2 size={15} />{:else}<VolumeX size={15} />{/if}
      <Slider aria-label="Preview volume" min="0" max="1" step=".01" bind:value={volume} />
    </label>
  {/if}
</div>

<style>
  .stage, .output, .poster { display:grid; place-items:center; overflow:hidden }
  .stage { flex:1; min-height:120px; margin:20px 20px 0; contain:size }
  .output { position:relative; border-radius:var(--r-option) }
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
