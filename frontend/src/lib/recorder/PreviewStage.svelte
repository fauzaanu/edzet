<script module lang="ts">
  import type { BackgroundSpec, CameraKeyframe, CutsSpec, TakeDetail } from './types'

  export function paint(bg: BackgroundSpec) {
    return bg.kind === 'solid' ? bg.colors[0] : `linear-gradient(${bg.angleDeg ?? 135}deg, ${bg.colors.join(',')})`
  }

  export function clock(ms: number) {
    const safe = Number.isFinite(ms) && ms > 0 ? ms : 0
    const seconds = Math.floor(safe / 1000)
    return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0')
  }

  // Like edzet_eval_camera, start easing at the destination keyframe's timestamp.
  function cameraTransform(frames: CameraKeyframe[], time: number, srcW: number, srcH: number, targetAR: number) {
    if (!frames?.length) return cropTransform(srcW, srcH, targetAR, 1, .5, .5)
    let i = 0
    let end = frames.length
    while (i + 1 < end) {
      const mid = Math.floor((i + end) / 2)
      if (frames[mid].srcTimeMs <= time) i = mid
      else end = mid
    }
    const current = frames[i], previous = frames[i - 1] ?? current
    const u = current.easeMs ? Math.max(0, Math.min(1, (time - current.srcTimeMs) / current.easeMs)) : 1
    const ease = u < .5 ? 4 * u ** 3 : 1 - 4 * (1 - u) ** 3
    const mix = (key: 'zoom' | 'cx' | 'cy') => previous[key] + ease * (current[key] - previous[key])
    const zoom = Math.max(1, Math.min(4, mix('zoom')))
    const cx = Math.max(0, Math.min(1, mix('cx')))
    const cy = Math.max(0, Math.min(1, mix('cy')))
    return cropTransform(srcW, srcH, targetAR, zoom, cx, cy)
  }

  function cropTransform(srcW: number, srcH: number, targetAR: number, zoom: number, cx: number, cy: number) {
    const cropW = Math.min(srcW, srcH * targetAR) / zoom
    const cropH = Math.min(srcH, srcW / targetAR) / zoom
    const x = Math.max(0, Math.min(srcW - cropW, cx * srcW - cropW / 2))
    const y = Math.max(0, Math.min(srcH - cropH, cy * srcH - cropH / 2))
    // The video starts stretched to the inner frame. Scale each axis back to the source crop.
    return `translate(${-100 * x / cropW}%, ${-100 * y / cropH}%) scale(${srcW / cropW}, ${srcH / cropH})`
  }
</script>

<script lang="ts">
  import { Button, Slider } from '../ui'
  import { onDestroy } from 'svelte'
  import { Play, Pause, Volume2, VolumeX, MonitorPlay } from '@lucide/svelte'

  let { take, cuts, time = $bindable(0) }: { take: TakeDetail; cuts: CutsSpec; time: number } = $props()
  const canvas = $derived(cuts.canvas)
  const capture = $derived(take.meta.capture)
  const duration = $derived(take.meta.durationMediaMs)
  const portrait = $derived(canvas.aspectRatio === '9:16')
  const follow = $derived(portrait && canvas.verticalFraming === 'auto-follow')
  const outW = $derived(({ '16:9': 1920, '9:16': 1080, '1:1': 1080, '4:3': 1440 })[canvas.aspectRatio])
  const outH = $derived(portrait ? 1920 : 1080)
  let width = $state(0), height = $state(0)
  const scale = $derived(Math.min(width / outW, height / outH))
  const availW = $derived(outW * (1 - 2 * canvas.paddingPct))
  const availH = $derived(outH * (1 - 2 * canvas.paddingPct))
  const srcW = $derived(Math.max(1, capture.width || outW))
  const srcH = $derived(Math.max(1, capture.height || outH))
  const fit = $derived(Math.min(availW / srcW, availH / srcH))
  const transform = $derived(follow
    ? cameraTransform(cuts.camera, time, srcW, srcH, availW / availH) : 'none')
  const elevated = $derived(canvas.shadow === 'elevated')
  const shadow = $derived(canvas.shadow === 'none' ? 'none' :
    `0 ${scale * (elevated ? 14 : 6)}px ${scale * (elevated ? 56 : 24)}px rgb(0 0 0 / ${elevated ? .42 : .25})`)

  let video = $state<HTMLVideoElement>()
  let offline = $state(false), playing = $state(false), volume = $state(1)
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
    <!-- ui-ignore radius -- Scaled recording corners must match the exported frame. -->
    <div class="capture" style:width={Math.round(follow ? availW : srcW * fit) * scale + 'px'}
      style:height={Math.round(follow ? availH : srcH * fit) * scale + 'px'}
      style:border-radius={canvas.cornerRadiusPx * scale + 'px'} style:box-shadow={shadow}>
      {#if take.previewUrl && !offline}
        <!-- svelte-ignore a11y_media_has_caption (local user recording) -->
        <video bind:this={video} src={take.previewUrl} playsinline preload="auto" style:transform
          bind:volume onplay={() => { playing = true; animate() }} onpause={stop}
          onended={() => { stop(); time = duration }} onerror={() => { stop(); offline = true }}></video>
      {:else}
        <div class="poster">
          <div><MonitorPlay size="3em" strokeWidth={1.3} /><strong dir="auto">{take.meta.title}</strong>
            <span>{capture.width} × {capture.height} · {capture.fps} fps</span></div>
        </div>
      {/if}
    </div>
  </div>
</div>
<div class="transport">
  <Button variant="ghost" size="sm" title={playing ? 'Pause' : 'Play'} aria-label={playing ? 'Pause' : 'Play'} disabled={!video || !total} onclick={toggle}>
    {#if playing}<Pause size={15} fill="currentColor" />{:else}<Play size={15} fill="currentColor" />{/if}
  </Button>
  <span><b>{clock(outputTime(time))}</b> / {clock(total)}</span>
  <span>Raw {clock(duration)}</span>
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
  .stage { flex:1; min-height:0; margin:20px 20px 0; contain:size }
  .output { border-radius:var(--r-option) }
  .capture { overflow:hidden; container-type:inline-size; background:var(--shade) }
  video { object-fit:fill; transform-origin:top left }
  video, .poster { display:block; width:100%; height:100% }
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
