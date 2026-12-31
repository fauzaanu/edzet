<script lang="ts">
  import { untrack } from 'svelte'
  import { Button, Input, Modal, SegmentedControl, Slider } from '../ui'
  import { CheckCircle, Download, Monitor, Timer } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { recorderStore as store } from './store.svelte'
  import { recorderRpc } from './rpc'
  import { clock } from './PreviewStage.svelte'
  import { defaultRate, exportDimensions, exportRequest, fileSize, formats, modes, savings, type Quality } from './export'
  import type { CanvasSpec, ExportEstimate, ExportFormat, ExportRequest, TakeMeta } from './types'

  let { meta, aspect, onclose, outroMs = 0 }: { meta: TakeMeta; outroMs?:number; aspect: CanvasSpec['aspectRatio']; onclose: () => void } = $props()
  const caps = $derived(store.capabilities)
  const ffmpeg = $derived(!!caps?.ffmpegAvailable)
  let format = $state<ExportFormat>('mp4')
  let codec = $state<'h264' | 'hevc'>('h264')
  let quality = $state<Quality>('standard')
  const nativeResolution = $derived(aspect === 'source' ? 'source' : 'original')
  let resolution = $state<NonNullable<ExportRequest['resolution']>>(untrack(() => nativeResolution))
  let fps = $state(untrack(() => defaultRate('mp4', 'standard', meta.capture.fps)))
  let crf = $state(23), target = $state(25)
  let estimate = $state<ExportEstimate>()
  let message = $state('')
  let estimating = $state(true)
  let starting = $state(false)
  let submitted = $state(untrack(() => store.exportJob?.takeId === meta.takeId && store.exportJob.status === 'running'))
  const job = $derived(submitted && store.exportJob?.takeId === meta.takeId ? store.exportJob : null)
  const running = $derived(job?.status === 'running')
  const done = $derived(job?.status === 'done')
  const animated = $derived(format === 'gif' || format === 'webp')
  const displayedCrf = $derived(quality === 'tiny' ? 30 : quality === 'high' ? 18 : quality === 'custom' ? crf : 23)
  const valid = $derived(quality !== 'target_size' || (Number.isFinite(target) && target >= .5))
  const request = $derived(exportRequest(meta.takeId, aspect, { format, codec, quality, resolution, fps, crf, target }))
  const resolutions = $derived(([nativeResolution, '1080p', '720p'] as const).map(id => {
    const { width, height } = exportDimensions(aspect, id, meta.capture.width, meta.capture.height)
    const label = id === 'source' ? 'Source' : id === 'original' ? 'Original' : id
    return { id, label, title: width + ' × ' + height + ' px' }
  }))
  const options = $derived(formats.map(item => ({
    ...item, disabled: item.id !== 'mp4' && (!ffmpeg || !!caps?.exportFormats && !caps.exportFormats.includes(item.id)),
  })))
  const qualities = $derived(modes.map(item => ({
    ...item, disabled: format === 'gif' || (item.id === 'target_size' && animated)
      || (!ffmpeg && item.id === 'custom'),
  })))
  const encoder = $derived(job?.encoder ?? estimate?.encoder ?? (ffmpeg ? 'ffmpeg' : 'videotoolbox'))
  const badge = $derived(encoder === 'ffmpeg' ? ['FFmpeg', caps?.ffmpegVersion].filter(Boolean).join(' ') : 'Apple VideoToolbox')
  const raw = $derived(job?.rawBytes || estimate?.rawBytes || meta.rawBytes)
  const stage = $derived(job?.stage === 'compositing' ? 'Compositing frames…'
    : encoder === 'ffmpeg' ? 'Compressing with FFmpeg…' : 'Encoding with VideoToolbox…')

  function configure(next: ExportFormat, mode: Quality) {
    format = next
    quality = next === 'gif' || (next === 'webp' && mode === 'target_size') ? 'standard' : mode
    fps = defaultRate(next, quality, meta.capture.fps)
  }

  $effect(() => {
    const req = request
    if (running || done) return
    estimating = true
    message = ''
    if (!valid) { estimating = false; estimate = undefined; message = 'Enter at least 0.5 MB.'; return }
    let active = true
    const timer = setTimeout(async () => {
      try {
        const result = await recorderRpc.EstimateExport(req)
        if (active) estimate = result
      } catch (error) {
        if (active) { estimate = undefined; message = errorMessage(error) }
      } finally {
        if (active) estimating = false
      }
    }, 120)
    return () => { active = false; clearTimeout(timer) }
  })

  async function start() {
    if (starting || running || estimating || !valid) return
    starting = true
    try {
      const result = await store.startExport(request)
      submitted = !!result && result.status !== 'cancelled'
    } finally { starting = false }
  }
  function smaller() {
    submitted = false
    codec = 'hevc'
    configure('mp4', 'tiny')
  }
</script>

<Modal title="Export Studio" {onclose} closable={!starting && !running}>
  {#snippet actions()}
    <span class="encoder">{badge}{encoder === 'ffmpeg' && !animated ? quality === 'target_size' ? ' · 2-pass' : ' · CRF' : ''}</span>
  {/snippet}
  <div class="export">
    {#if running || done}
      <div class="summary" role="status">
        {#if running && job}
          <div class="line"><strong>{stage}</strong><b>{Math.round(job.progress * 100)}%</b></div>
          <progress aria-label="Export progress" value={job.progress} max="1"></progress>
        {:else if job}
          <strong><CheckCircle size={18}/>Export complete</strong>
          <bdi data-selectable>{job.outputPath?.split(/[\\/]/).pop()}</bdi>
          {#if job.outputBytes != null}
            <div class="line"><b>{fileSize(job.outputBytes)}</b><em>{savings(raw, job.outputBytes)}</em></div>
            <span>{job.outputBytes.toLocaleString()} bytes · Raw {fileSize(raw)}</span>
          {/if}
        {/if}
      </div>
    {:else}
      <div class="summary" role="status" aria-busy={estimating && !message}>
        <div class="line">
          <strong>{starting ? 'Choosing save location…' : 'Estimated size'}</strong>
          {#if estimate && raw}<span>Raw {fileSize(raw)} → <em>{savings(raw, estimate.estimatedBytes)}</em></span>{/if}
        </div>
        {#if estimate}
          <div class="size"><b>~{fileSize(estimate.estimatedBytes)}</b>
            <span>{fileSize(estimate.estimatedMinBytes)} – {fileSize(estimate.estimatedMaxBytes)}</span>
          </div>
          <div class="stats">
            <span><Monitor size={14}/>{estimate.outWidth}×{estimate.outHeight} · {estimate.fps} fps</span>
            <span><Timer size={14}/>{clock(estimate.durationMs)} {outroMs ? 'incl. '+(outroMs/1000).toFixed(1)+'s outro' : 'trimmed'}</span>
            <span>{(estimate.videoKbps + estimate.audioKbps).toLocaleString()} kbps</span>
          </div>
        {:else}
          <span>{message || 'Calculating…'}</span>
        {/if}
      </div>
      <div class="field">Format
        <SegmentedControl label="Format" {options} value={format} onchange={v => configure(v, quality)}/>
      </div>
      <div class="field">Codec
        {#if format === 'mp4'}
          <SegmentedControl label="Codec" value={codec} options={[{ id:'h264', label:'H.264 · Compatible' }, { id:'hevc', label:'HEVC · Smaller' }]}
            onchange={v => codec = v}/>
        {:else}
          <span>{format === 'webm' ? 'VP9 · Web video' : format === 'gif' ? 'GIF · Adaptive palette, no audio' : 'WebP · Animation, no audio'}</span>
        {/if}
      </div>
      <div class="field">Resolution
        <SegmentedControl label="Resolution" value={resolution} onchange={v => resolution = v}
          options={resolutions}/>
      </div>
      <div class="field">Frame rate
        <SegmentedControl label="Frame rate" options={['60','30','24','15'].map(id => ({ id, label:id + ' fps', disabled:animated && id === '60' }))}
          value={String(fps)} onchange={v => fps = Number(v)}/>
      </div>
      <div class="quality">
        <strong>Compression</strong>
        <SegmentedControl label="Compression" value={quality} options={qualities} onchange={v => configure(format, v)}/>
        <div class="adjust" class:muted={quality !== 'custom'}>
          <span class="value">CRF {encoder === 'videotoolbox' || quality === 'target_size' || format === 'gif' ? '–' : displayedCrf}</span>
          Crisper <Slider label="Custom CRF" min="14" max="36" value={displayedCrf} disabled={quality !== 'custom'}
            oninput={e => crf = e.currentTarget.valueAsNumber}/> Smaller
        </div>
        <div class="adjust" class:muted={quality !== 'target_size'}>
          {#each [8,25,50] as mb}
            <Button size="sm" disabled={quality !== 'target_size'} aria-pressed={quality === 'target_size' && target === mb}
              title={mb === 8 ? 'Discord' : mb === 25 ? 'Slack' : '50 MB'} onclick={() => target = mb}>{mb} MB</Button>
          {/each}
          <label><Input type="number" label="Target MB" min=".5" step=".5" value={Number.isFinite(target) ? target : undefined} disabled={quality !== 'target_size'}
            oninput={e => target = e.currentTarget.valueAsNumber}/> MB</label>
        </div>
        <small>{!ffmpeg ? 'Install FFmpeg to enable WebM, GIF, WebP and custom CRF.'
          : format === 'gif' ? 'Adjust frame rate and resolution to reduce GIF size.'
          : format === 'webp' ? 'Target sizes are available for video only.'
          : options.some(o => o.disabled) ? 'Disabled formats need additional FFmpeg encoders.'
          : quality === 'target_size' ? '8 MB for Discord · 25 MB for Slack. Actual file sizes may vary.'
          : quality === 'tiny' ? 'Prioritize small files for sharing.'
          : quality === 'high' ? 'Preserve fine detail for editing and presentation.'
          : quality === 'custom' ? 'Lower values retain finer detail and produce larger files.'
          : 'Sharp text and smooth motion for everyday sharing.'}</small>
      </div>
    {/if}
    {#if job?.status === 'failed' || store.error}
      <span role="alert">{job?.error || store.error || 'Export failed.'}</span>
    {/if}
  </div>
  {#snippet footer()}
    {#if running}
      <Button onclick={() => void store.cancelExport()}>Cancel</Button>
    {:else if done}
      {#if job?.outputPath}<Button variant="ghost" class="footer-start" onclick={() => void store.revealFile(job!.outputPath!)}>Reveal in Finder</Button>{/if}
      <Button onclick={smaller}>Export Smaller</Button>
      <Button variant="primary" onclick={onclose}>Done</Button>
    {:else}
      <Button disabled={starting} onclick={onclose}>Cancel</Button>
      <Button variant="primary" class="export-action" disabled={starting || estimating || !valid} onclick={start}><Download size={15}/>Export {formats.find(o => o.id === format)?.label}</Button>
    {/if}
  {/snippet}
</Modal>

<style>
  .export, .summary, .quality { display:flex; flex-direction:column; gap:calc(8px + var(--ui-row-gap)); min-inline-size:0 }
  :global(.dialog-footer .export-action) { min-inline-size:130px }
  .summary[aria-busy=true] { opacity:.7 }
  .export { font-size:var(--fs-13); container-type:inline-size }
  .encoder, em, .value { font-size:var(--fs-12); font-style:normal; padding:4px 9px; border-radius:var(--r-full); background:var(--pill); color:var(--muted) }
  .summary { border-radius:var(--r-control); background:radial-gradient(ellipse at 100% 0%,color-mix(in srgb,var(--ai-halo) 12%,transparent),transparent 74%),var(--frame);
    padding:15px 18px; min-block-size:120px; justify-content:center; font-variant-numeric:tabular-nums; color:var(--muted); overflow-wrap:anywhere }
  .line, .size, .stats, .stats span, strong, .adjust, label { display:flex; align-items:center; gap:8px }
  .line, .stats { justify-content:space-between; flex-wrap:wrap; row-gap:var(--ui-row-gap) }
  .line span, .stats, .adjust, small { font-size:var(--fs-12) }
  strong, b { color:var(--ink) }
  b { font-size:var(--fs-28); letter-spacing:-.035em; line-height:1.1 }
  em, .adjust :global(button[aria-pressed=true]) { color:var(--accent); background:var(--selection); font-weight:600 }
  .field { display:grid; grid-template-columns:104px 1fr; align-items:center; min-block-size:calc(var(--ui-choice-height) + var(--space-tight)); gap:var(--ui-row-gap) }
  .export :global(.ui-choices) { inline-size:100%; row-gap:var(--ui-row-gap) }
  .export :global(.ui-choices button) { padding-inline:6px; font-size:var(--fs-12); flex:1 0 auto }
  .quality { padding-block-start:6px }
  .adjust :global(input[type=range]) { flex:1; min-inline-size:0 }
  .adjust label { margin-inline-start:auto }
  .adjust :global(input[type=number]) { inline-size:84px; font-size:var(--fs-13) }
  .adjust :global(button) { min-inline-size:65px; border-radius:var(--r-full); font-weight:600 }
  .muted, small, .field span { color:var(--muted) }
  .value { min-inline-size:64px; text-align:center }
  small { min-block-size:1.5em }
  progress { inline-size:100%; accent-color:var(--accent-solid) }
  [role=alert] { color:var(--danger) }
  @container (max-width:460px) {
    .field { grid-template-columns:1fr }
    .adjust { gap:4px; flex-wrap:wrap; row-gap:var(--ui-row-gap) }
    .adjust :global(button) { min-inline-size:0; padding-inline:5px }
    .adjust :global(input[type=number]) { inline-size:64px }
    .summary { padding:10px; min-block-size:156px }
    .size { flex-wrap:wrap }
    small { min-block-size:3em }
  }
  @media (max-width:440px) {
    .encoder { font-size:var(--fs-10); padding-inline:5px }
  }
</style>
