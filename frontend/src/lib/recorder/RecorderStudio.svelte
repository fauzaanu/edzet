<script lang="ts">
  import Disclosure from '../ui/Disclosure.svelte'
  import { Button, ColorInput, PanelFrame, SegmentedControl, Select, Slider } from '../ui'
  import { onDestroy, tick, untrack } from 'svelte'
  import { Download, Mic, Monitor, ScreenShare, Trash2, PanelRightOpen } from '@lucide/svelte'
  import PreviewStage, { paint, clock } from './PreviewStage.svelte'
  import ExportStudio from './ExportStudio.svelte'
  import EndCard from './EndCard.svelte'
  import { outroDuration } from './outro'
  import VerticalFraming from './VerticalFraming.svelte'
  import TimelineTrack from './TimelineTrack.svelte'
  import { recorderStore as store } from './store.svelte'
  import { BACKGROUND_PRESETS, type AutoTrimOptions, type CutSegment, type CutsSpec, type CanvasSpec, type Rect } from './types'

  // Shared lazy host-tab contract. Only Browser uses the docking callback.
  let { onopensidebar }: { onswitchtosidepane?: () => void; onopensidebar?: () => void } = $props()

  const take = $derived(store.activeTake)
  const ready = $derived(store.takes.filter(t => t.status === 'ready'))
  const job = $derived(store.exportJob)
  const phase = $derived(store.state.state)
  let preview = $state<PreviewStage>()
  let time = $state(0)
  let draft = $state<CutsSpec>()
  let cropping = $state(false)
  let showFocus = $state(false)
  const selected = $derived(draft?.segments.find(s => time >= s.srcStartMs && time < s.srcEndMs) ??
    (time === take?.meta.durationMediaMs && !outroDuration(draft?.canvas.outro) ? draft?.segments.at(-1) : undefined))
  function editCrop() { void preview?.editCrop() }
  function applyCrop(customCropRect?:Rect) {
    if (!draft || !selected) return
    edit(draft.segments.map(s => s === selected ? { ...s, customCropRect } : s))
  }
  let confirmDelete = $state(false)
  let locked = $state(false)
  let exporting = $state(false)
  let applying = $state(false)
  let queuedTrim: AutoTrimOptions | undefined
  let requested = $state('')
  let timer: ReturnType<typeof setTimeout>
  let pending: CutsSpec | undefined
  let saving = Promise.resolve(true)
  let failed = $state(false)

  $effect(() => {
    const first = ready[0]?.takeId
    if (!take && first && first !== requested) {
      requested = first
      untrack(() => void store.selectTake(first))
    }
    if (take) requested = ''
  })

  $effect(() => {
    const current = take
    untrack(() => {
      void flush()
      time = 0
      cropping = false
      exporting = false
      queuedTrim = undefined
      confirmDelete = false
      const unsaved = current && store.draftFor(current.meta.takeId)
      draft = current ? $state.snapshot(unsaved?.snapshot ?? current.cuts) : undefined
      // Go omits a cleared subtitle from an otherwise normalized saved spec.
      const outro = draft?.canvas.outro
      if (outro?.variant && outro.theme && outro.durationMs && outro.subtitle === undefined) outro.subtitle = ''
      failed = false
      trackSave(unsaved?.saved ?? Promise.resolve(true))
    })
  })
  $effect(() => {
    if (store.capabilities?.supported && !take && !ready.length && !store.permissions) {
      untrack(() => void store.refreshPermissions())
    }
  })

  // Keep an independent working copy so a slow SaveCuts response cannot undo a newer edit.
  function changed() {
    pending = draft
    clearTimeout(timer)
    timer = setTimeout(flush, 350)
  }

  function trackSave(request: Promise<boolean>) {
    saving = request
    void request.then(saved => {
      if (saving === request) failed = !saved
    })
  }

  function flush() {
    clearTimeout(timer)
    if (pending) {
      const snapshot = $state.snapshot(pending)
      pending = undefined
      trackSave(store.queueSave(snapshot))
    }
    return saving
  }
  onDestroy(() => { void flush() })

  async function afterSave(action: (id: string) => Promise<unknown>) {
    if (!take || locked) return
    const id = take.meta.takeId
    const focus = document.activeElement
    locked = true
    try {
      if (await flush() && take?.meta.takeId === id) await action(id)
    } finally {
      locked = false
      await tick()
      if (document.activeElement === document.body && focus instanceof HTMLElement && focus.isConnected) {
        focus.focus({ preventScroll: true })
      }
    }
  }

  function camera() {
    if (!draft) return
    const aspect = draft.canvas.aspectRatio
    const mode = draft?.canvas.verticalFraming ?? 'auto-follow'
    void afterSave(async id => {
      const frames = await store.generateCamera(id, aspect, mode)
      if (frames && draft?.takeId === id) draft.camera = frames
    })
  }

  function updateCanvas(patch: Partial<CanvasSpec>, rebuild = true) {
    if (!draft) return
    Object.assign(draft.canvas, patch)
    changed()
    if (rebuild && (draft.canvas.aspectRatio === '9:16' || patch.aspectRatio)) camera()
  }

  function framing(aspectRatio: CanvasSpec['aspectRatio']) {
    updateCanvas(aspectRatio === '9:16' ? { aspectRatio, verticalFraming:'pane-director' } : { aspectRatio })
  }

  function edit(segments: CutSegment[]) {
    if (!draft) return
    const previous = draft.segments
    const overrides = (s:CutSegment) => s.customCropRect || (draft?.canvas.aspectRatio === '9:16' && s.paneOverride)
    const rebuild = previous.some(overrides) || segments.some(overrides)
    draft.segments = segments
    changed()
    if (rebuild) {
      if (draft.canvas.verticalFraming === 'fit' && segments.some((s, i) => s.paneOverride && s.paneOverride !== previous[i]?.paneOverride)) {
        draft.canvas.verticalFraming = 'pane-director'
      }
      camera()
    }
  }

  // AutoTrim writes cuts on the server. Serialize calls, retaining the latest
  // settings while a potentially slow first static screen scan completes.
  function trim(options: AutoTrimOptions) {
    if (applying) { queuedTrim = options; return }
    void afterSave(async id => {
      applying = true
      try {
        let next: AutoTrimOptions | undefined = options
        while (next && draft?.takeId === id) {
          queuedTrim = undefined
          const cuts = await store.autoTrim(id, { ...next, regenerateCamera:draft.canvas.aspectRatio === '9:16' })
          if (cuts && draft?.takeId === id) draft = $state.snapshot(cuts)
          next = queuedTrim
        }
      } finally { applying = false }
    })
  }

  function openExport() {
    preview?.pause()
    void afterSave(async () => { exporting = true })
  }

  function custom(gradient: boolean, index?: number, value?: string) {
    if (!draft) return
    const bg = draft.canvas.background
    const colors = gradient ? [bg.colors[0], bg.colors.at(-1) ?? '#ffffff'] : [bg.colors[0]]
    if (index !== undefined && value) colors[index] = value
    draft.canvas.background = { kind: gradient ? 'gradient' : 'solid', colors, angleDeg: bg.angleDeg ?? 135 }
    changed()
  }

  $effect(() => {
    if (!confirmDelete) return
    const reset = setTimeout(() => { confirmDelete = false }, 5000)
    return () => clearTimeout(reset)
  })

  function remove() {
    if (!confirmDelete) { confirmDelete = true; return }
    confirmDelete = false
    void afterSave(id => store.deleteTake(id))
  }
</script>

{#snippet controls(empty: boolean)}
  <Button variant={empty ? 'primary' : 'secondary'} size="sm" title="Open Recorder Sidebar" aria-label="Open Recorder Sidebar" onclick={onopensidebar}>
    <PanelRightOpen size={15}/><span class="sidebar-label">Open Recorder Sidebar</span>
  </Button>
{/snippet}

{#snippet slider(name: string, value: number, max: number, unit: string, update: (v: number) => void)}
  <label class="slider"><span>{name}</span><span>{Math.round(value)}{unit}</span>
    <Slider min="0" {max} value={Math.round(value)} aria-label={name}
      oninput={e => { update(e.currentTarget.valueAsNumber); changed() }}/>
  </label>
{/snippet}

<div class="recorder-studio" lang="en" dir="ltr">
  {#if !exporting && (store.error || failed)}
    <div role="alert">{store.error || 'Could not save changes.'}
      {#if failed}<Button size="sm" onclick={() => { changed(); void flush() }}>Retry save</Button>{/if}
    </div>
  {/if}
  {#if store.state.warning}<div class="notice" role="status">{store.state.warning}</div>{/if}
  {#if phase === 'finalizing' || store.starting || store.stopping}
    <div class="notice" role="status">{store.starting ? 'Starting…' : store.stopping ? 'Stopping…' : 'Saving recording…'}</div>
  {/if}
  {#if take && draft && draft.takeId === take.meta.takeId}
    {@const meta = take.meta}
    {@const canvas = draft.canvas}
    {@const bg = canvas.background}
    {@const audio = draft.audio}
    {@const gradient = bg.kind === 'gradient'}
    <PanelFrame/>
    <header class="ui-header" inert={locked || cropping}>
      <div class="picker">
        <Select aria-label="Take" dir="auto" value={meta.takeId}
          onchange={e => { const id = e.currentTarget.value; e.currentTarget.value = meta.takeId; void afterSave(() => store.selectTake(id)) }}>
          {#each ready as item}
            <option value={item.takeId} dir="auto">{item.title} · {new Date(item.createdAt).toLocaleDateString()} · {clock(item.durationMediaMs)}</option>
          {/each}
        </Select>
        <div class="meta">{meta.capture.width} × {meta.capture.height} · {meta.capture.fps} fps
          {#if meta.capture.desktopAudio}<span><Monitor size={12}/>Desktop</span>{/if}
          {#if meta.capture.microphone}<span><Mic size={12}/>Mic</span>{/if}
        </div>
      </div>
      {@render controls(false)}
      <Button variant="danger" size="sm" title="Delete Take" aria-label={confirmDelete ? 'Confirm delete' : 'Delete Take'}
        disabled={job?.status === 'running' && job.takeId === meta.takeId} onclick={remove} onblur={() => { confirmDelete = false }}>
        <Trash2 size={15}/>{#if confirmDelete}Delete?{/if}
      </Button>
      <Button variant="primary" size="sm" disabled={(job?.status === 'running' && job.takeId !== meta.takeId) || !draft.segments.some(s => s.action !== 'cut')}
        onclick={openExport}>
        <Download size={14}/>Export…
      </Button>
    </header>
    {#if exporting}
      <ExportStudio {meta} aspect={canvas.aspectRatio} outroMs={outroDuration(canvas.outro)} onclose={() => exporting = false}/>
    {/if}
    <div class="body">
      <div class="editor" inert={locked && !applying}>
        {#key meta.takeId}
          <PreviewStage bind:this={preview} {take} cuts={draft} bind:time {selected} {showFocus} bind:cropping oncrop={applyCrop}/>
          <TimelineTrack outroMs={outroDuration(canvas.outro)} {cropping} {editCrop} segments={draft.segments} markers={take.markers} duration={meta.durationMediaMs} {time}
            detected={take.categories} scan={() => store.analyzeTakeActivity(meta.takeId)}
            portrait={canvas.aspectRatio === '9:16'} available={!!store.capabilities?.ffmpegAvailable}
            fit={canvas.verticalFraming === 'fit'} seek={ms => preview?.seek(ms)} {applying} {edit} {trim}/>
        {/key}
      </div>
      <aside aria-label="Recorder inspector">
        {#if !exporting && job && job.takeId === meta.takeId && job.status !== 'cancelled'}
          <section role="status">
            {#if job.status === 'running'}
              <strong>Exporting · {Math.round(job.progress * 100)}%</strong>
              <progress value={job.progress} max="1"></progress>
              <Button size="sm" onclick={() => void store.cancelExport()}>Cancel</Button>
            {:else if job.status === 'done' && job.outputPath}
              <strong dir="auto">{job.outputPath.split(/[\\/]/).pop()}</strong>
              <Button size="sm" onclick={() => void store.revealFile(job.outputPath!)}>Reveal in Finder</Button>
            {:else if job.status === 'failed'}{job.error || 'Export failed.'}{/if}
          </section>
        {/if}
        <div inert={locked || cropping}>
          <section>
            <strong>Frame &amp; Aspect</strong>
            <SegmentedControl label="Aspect ratio" value={canvas.aspectRatio} onchange={framing}
              options={[
                { id:'16:9', label:'16:9' }, { id:'9:16', label:'9:16' }, { id:'1:1', label:'1:1' },
                { id:'4:3', label:'4:3' }, { id:'source', label:'Source', title:'Match the recorded window' },
              ]}/>
            <VerticalFraming {canvas} frames={draft.camera} {time} {selected} {editCrop} bind:showFocus update={updateCanvas} regenerate={camera}/>
          </section>
          <section>
            <EndCard {canvas} update={outro => updateCanvas({ outro },false)} preview={() => preview?.previewOutro()}/>
          </section>
          <section>
            <strong>Background</strong>
            <div class="swatches">
              {#each BACKGROUND_PRESETS as preset}
                <Button variant="plain" aria-label={preset.name} title={preset.name} aria-pressed={bg.presetId === preset.id}
                  style="background: {paint(preset)}" onclick={() => {
                    canvas.background = { presetId:preset.id, kind:preset.kind, colors:[...preset.colors], angleDeg:preset.angleDeg }
                    changed()
                  }}></Button>
              {/each}
            </div>
            <div class="colors">
              <Select aria-label="Background type" value={bg.kind} onchange={e => custom(e.currentTarget.value === 'gradient')}>
                <option value="solid">Solid</option><option value="gradient">Gradient</option>
              </Select>
              {#each [0,1] as i}
                <ColorInput disabled={i === 1 && !gradient} aria-label={'Color ' + (i + 1)} value={i ? bg.colors.at(-1) : bg.colors[0]}
                  oninput={e => custom(gradient, i, e.currentTarget.value)}/>
              {/each}
            </div>
            <Disclosure open={gradient} gap="12px">
              {@render slider('Angle', bg.angleDeg ?? 135, 360, '°', v => { bg.angleDeg = v; bg.presetId = undefined })}
            </Disclosure>
          </section>
          <section>
            <strong>Window Frame</strong>
            {@render slider('Padding', canvas.paddingPct * 100, 25, '%', v => canvas.paddingPct = v / 100)}
            {@render slider('Corner radius', canvas.cornerRadiusPx, 64, ' px', v => canvas.cornerRadiusPx = v)}
            <div class="choices" role="group" aria-label="Shadow">
              {#each ['none','subtle','elevated'] as shadow}
                <Button aria-pressed={canvas.shadow === shadow} onclick={() => { canvas.shadow = shadow as CanvasSpec['shadow']; changed() }}>{shadow}</Button>
              {/each}
            </div>
          </section>
          {#if meta.capture.desktopAudio || meta.capture.microphone}
            <section>
              <strong>Export Audio Mix</strong>
              <small>Applied to video exports</small>
              {#if meta.capture.desktopAudio}{@render slider('Desktop Audio', audio.desktopVolume * 100, 200, '%', v => audio.desktopVolume = v / 100)}{/if}
              {#if meta.capture.microphone}{@render slider('Microphone', audio.micVolume * 100, 200, '%', v => audio.micVolume = v / 100)}{/if}
              <label class="colors">Mute above
                <Select value={audio.muteAboveSpeed} onchange={e => { audio.muteAboveSpeed = Number(e.currentTarget.value); changed() }}>
                  <option value={2}>2×</option><option value={4}>4×</option><option value={10}>Never</option>
                </Select>
              </label>
            </section>
          {/if}
        </div>
      </aside>
    </div>
  {:else if phase !== 'idle' || store.starting}
    <div class="empty">
      <ScreenShare size={32} strokeWidth={1.4}/>
      {@render controls(true)}
    </div>
  {:else if store.busy || take}
    <div class="empty" role="status">Loading recording…</div>
  {:else if ready.length}
    <div class="empty">{#each ready as item}<Button dir="auto" onclick={() => void store.selectTake(item.takeId)}>{item.title}</Button>{/each}</div>
  {:else}
    <div class="empty">
      <ScreenShare size={32} strokeWidth={1.4}/>
      <h2>Record your workspace</h2>
      <p>Capture the Edzet window, then trim pauses, adjust the frame and export a video or animation.</p>
      {#if store.capabilities?.supported === false}<p>{store.capabilities.reason}</p>
      {:else if store.permissions && !store.permissions.granted}
        {#if store.permissions.needsRelaunch}
          <p>{store.permissions.hint || 'Quit and reopen Edzet for macOS Screen Recording permission to take effect.'}</p>
          <Button size="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</Button>
        {:else}
          <p>{store.permissions.hint || 'Allow Edzet to record your screen in System Settings.'}</p>
          <div class="empty-actions">
            <Button size="sm" disabled={store.busy} onclick={() => void store.requestPermissions({ screen: true })}>Allow Screen Recording</Button>
            <Button variant="ghost" size="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</Button>
          </div>
        {/if}
      {/if}
      {@render controls(true)}
    </div>
  {/if}
</div>

<style>
  .recorder-studio { position:relative; flex:1; min-width:0; min-height:0; display:flex; flex-direction:column; background:var(--surface); container-type:inline-size; font-size:var(--fs-12); overflow:auto }
  .notice { padding:8px 14px; background:var(--pill); color:var(--ink) }
  small { color:var(--muted); font-size:var(--fs-11); margin-top:-8px }
  header, .colors, .meta, .meta span, .choices { display:flex; align-items:center; gap:6px }
  header { flex:none; flex-wrap:nowrap; min-block-size:var(--h-workspace-header); padding:5px 14px; border-bottom:1px solid var(--line) }
  .picker { display:flex; align-items:center; gap:10px; flex:1; min-width:160px; max-width:100% }
  .picker :global(.ui-select) { min-width:0; min-height:var(--h-compact); flex:1; max-width:390px; padding-block:0; font-weight:600; font-size:var(--fs-13); text-overflow:ellipsis }
  .meta { flex:none; color:var(--muted); font-size:var(--fs-11); flex-wrap:wrap }
  .meta span { background:var(--pill); padding:2px 5px; border-radius:var(--r-paper); gap:4px }
  .body { display:flex; flex:1; min-height:0 }
  .editor { overflow:auto; min-height:330px; flex:1; display:flex; flex-direction:column; min-width:0; background:var(--frame) }
  aside { width:clamp(245px,24cqw,275px); border-inline-start:1px solid var(--line); overflow:auto }
  section { display:flex; flex-direction:column; gap:12px; padding:16px; border-bottom:1px solid var(--line) }
  strong { font-size:var(--fs-13); overflow-wrap:anywhere }
  section :global(.ui-choices) { inline-size:100%; flex-wrap:nowrap }
  section :global(.ui-choices button) { padding-inline:4px; font-size:var(--fs-12) }
  section :global(.ui-choices[aria-label="Aspect ratio"]) { gap:2px }
  section :global(.ui-choices[aria-label="Aspect ratio"] button) { padding-inline:2px; white-space:nowrap }
  .choices { gap:2px; background:var(--pill); border-radius:var(--r-control); padding:2px }
  .choices :global(button) { flex:1; min-width:0; min-height:26px; padding:2px 4px; font-size:var(--fs-12); background:transparent; text-transform:capitalize }
  .choices :global(button[aria-pressed=true]) { background:var(--surface); color:var(--accent); }
  .swatches { display:grid; grid-template-columns:repeat(3,1fr); gap:7px }
  .swatches :global(button) { height:32px; border:2px solid var(--line); border-radius:var(--r-chip) }
  .swatches :global(button:focus-visible) { border-color:var(--accent) }
  .swatches :global(button[aria-pressed=true]) { border-color:var(--ink); --ui-swatch-shadow:inset 0 0 0 2px var(--surface); box-shadow:var(--ui-swatch-shadow) }
  .colors { justify-content:space-between }
  .colors :global(.ui-select) { flex:1; min-width:0; font-size:var(--fs-12); min-height:var(--h-compact) }
  .recorder-studio :global(input[type=color]) { width:30px; height:28px; padding:0; border:0; background:transparent }
  .slider { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:5px; font-variant-numeric:tabular-nums }
  .slider span:last-of-type { color:var(--muted) }
  .slider :global(input[type=range]), progress { width:100%; margin:0; accent-color:var(--accent-solid) }
  .empty { display:flex; align-items:center; text-align:center; flex-direction:column; gap:14px; margin:auto; padding:32px; max-width:400px }
  .empty-actions { display:flex; flex-wrap:wrap; justify-content:center; gap:8px }
  h2,p { margin:0 }
  p { color:var(--muted); line-height:1.6; font-size:var(--fs-14) }
  [role=alert] { display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap; padding:8px 14px; color:var(--danger) }
  @container (max-width:850px) {
    .meta { display:none }
  }
  @container (max-width:720px) {
    .body { flex-direction:column; flex:none }
    .editor { flex:none; height:clamp(450px,70vh,700px) }
    aside { width:100%; border:0; overflow:visible }
    aside > div { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr)); align-items:start }
    .picker { min-inline-size:0 }
    header .sidebar-label { display:none }
    header { padding:5px 8px; gap:4px }
  }
</style>
