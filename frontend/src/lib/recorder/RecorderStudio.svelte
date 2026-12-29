<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { Download, Mic, Monitor, ScreenShare, Trash2, PanelRightOpen, RefreshCw } from '@lucide/svelte'
  import PreviewStage, { paint, clock } from './PreviewStage.svelte'
  import TimelineTrack from './TimelineTrack.svelte'
  import { recorderStore as store } from './store.svelte'
  import { BACKGROUND_PRESETS, type CutsSpec, type CanvasSpec } from './types'

  // Shared lazy host-tab contract. Only Browser uses the docking callback.
  let { onopensidebar }: { onswitchtosidepane?: () => void; onopensidebar?: () => void } = $props()

  const take = $derived(store.activeTake)
  const ready = $derived(store.takes.filter(t => t.status === 'ready'))
  const job = $derived(store.exportJob)
  const phase = $derived(store.state.state)
  let preview = $state<PreviewStage>()
  let time = $state(0)
  let draft = $state<CutsSpec>()
  let confirmDelete = $state(false)
  let locked = $state(false)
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
      confirmDelete = false
      const unsaved = current && store.draftFor(current.meta.takeId)
      draft = current ? $state.snapshot(unsaved?.snapshot ?? current.cuts) : undefined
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
    void afterSave(async id => {
      const frames = await store.generateCamera(id, '9:16', 'auto-follow')
      if (frames && draft?.takeId === id) draft.camera = frames
    })
  }

  function framing(value: CanvasSpec['aspectRatio'], mode?: CanvasSpec['verticalFraming']) {
    if (!draft) return
    draft.canvas.aspectRatio = value
    draft.canvas.verticalFraming = mode ?? draft.canvas.verticalFraming ?? 'auto-follow'
    changed()
    if (value === '9:16' && draft.canvas.verticalFraming === 'auto-follow' && (draft.camera?.length ?? 0) <= 1) camera()
  }

  function trim(preset: string) {
    void afterSave(async id => {
      const cuts = await store.autoTrim(id, { preset, regenerateCamera: draft?.canvas.aspectRatio === '9:16' && draft.canvas.verticalFraming === 'auto-follow' })
      if (cuts && draft?.takeId === id) draft = $state.snapshot(cuts)
    })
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
  <button class:primary={empty} class="sm" onclick={onopensidebar}>
    <PanelRightOpen size={15}/>Open Recorder Sidebar
  </button>
{/snippet}

{#snippet slider(name: string, value: number, max: number, unit: string, update: (v: number) => void)}
  <label class="slider"><span>{name}</span><span>{Math.round(value)}{unit}</span>
    <input type="range" min="0" {max} value={Math.round(value)} aria-label={name}
      oninput={e => { update(e.currentTarget.valueAsNumber); changed() }}/>
  </label>
{/snippet}

<div class="recorder-studio" lang="en" dir="ltr">
  {#if store.error || failed}
    <div role="alert">{store.error || 'Could not save changes.'}
      {#if failed}<button class="sm" onclick={() => { changed(); void flush() }}>Retry save</button>{/if}
    </div>
  {/if}
  {#if store.state.warning}<div class="notice" role="status">{store.state.warning}</div>{/if}
  {#if phase === 'recording' || phase === 'paused'}
    <div class="notice" role="status">
      <span>{store.stopping ? 'Stopping recording…' : 'Recording in progress — use the Screen Recorder sidebar to stop.'}</span>
    </div>
  {:else if phase === 'finalizing' || store.starting || store.stopping}
    <div class="notice" role="status">{store.starting ? 'Starting…' : store.stopping ? 'Stopping…' : 'Saving recording…'}</div>
  {/if}
  {#if take && draft && draft.takeId === take.meta.takeId}
    {@const meta = take.meta}
    {@const canvas = draft.canvas}
    {@const bg = canvas.background}
    {@const audio = draft.audio}
    {@const gradient = bg.kind === 'gradient'}
    <header inert={locked}>
      <div class="picker">
        <select aria-label="Take" dir="auto" value={meta.takeId}
          onchange={e => { const id = e.currentTarget.value; e.currentTarget.value = meta.takeId; void afterSave(() => store.selectTake(id)) }}>
          {#each ready as item}
            <option value={item.takeId} dir="auto">{item.title} · {new Date(item.createdAt).toLocaleDateString()} · {clock(item.durationMediaMs)}</option>
          {/each}
        </select>
        <div class="meta">{meta.capture.width} × {meta.capture.height} · {meta.capture.fps} fps
          {#if meta.capture.desktopAudio}<span><Monitor size={12}/>Desktop</span>{/if}
          {#if meta.capture.microphone}<span><Mic size={12}/>Mic</span>{/if}
        </div>
      </div>
      {@render controls(false)}
      <button class="sm ghost danger" title="Delete Take" aria-label={confirmDelete ? 'Confirm delete' : 'Delete Take'}
        disabled={job?.status === 'running' && job.takeId === meta.takeId} onclick={remove} onblur={() => { confirmDelete = false }}>
        <Trash2 size={15}/>{#if confirmDelete}Delete?{/if}
      </button>
      <button class="sm primary" disabled={job?.status === 'running' || !draft.segments.some(s => s.action !== 'cut')}
        onclick={() => void afterSave(id => store.startExport({ takeId:id, aspectRatio:canvas.aspectRatio }))}>
        <Download size={14}/>Export MP4
      </button>
    </header>
    <div class="body">
      <div class="editor" inert={locked}>
        {#key meta.takeId}
          <PreviewStage bind:this={preview} {take} cuts={draft} bind:time />
          <TimelineTrack segments={draft.segments} markers={take.markers} duration={meta.durationMediaMs} {time}
            seek={ms => preview?.seek(ms)} edit={segments => { draft!.segments = segments; changed() }} {trim}/>
        {/key}
      </div>
      <aside aria-label="Recorder inspector">
        {#if job && job.status !== 'cancelled'}
          <section role="status">
            {#if job.status === 'running'}
              <strong>Exporting · {Math.round(job.progress * 100)}%</strong>
              <progress value={job.progress} max="1"></progress>
              <button class="sm" onclick={() => void store.cancelExport()}>Cancel</button>
            {:else if job.status === 'done' && job.outputPath}
              <strong dir="auto">{job.outputPath.split(/[\\/]/).pop()}</strong>
              <button class="sm" onclick={() => void store.revealFile(job.outputPath!)}>Reveal in Finder</button>
            {:else if job.status === 'failed'}{job.error || 'Export failed.'}{/if}
          </section>
        {/if}
        <div inert={locked}>
          <section>
            <strong>Frame &amp; Aspect</strong>
            <div class="choices">
              {#each ['16:9','9:16','1:1','4:3'] as ratio}
                <button aria-pressed={canvas.aspectRatio === ratio} onclick={() => framing(ratio as CanvasSpec['aspectRatio'])}>{ratio}</button>
              {/each}
            </div>
            {#if canvas.aspectRatio === '9:16'}
              <div class="choices" role="group" aria-label="Vertical framing">
                <button aria-pressed={canvas.verticalFraming === 'auto-follow'}
                  onclick={() => framing('9:16', 'auto-follow')}>Auto-Follow</button>
                <button aria-pressed={canvas.verticalFraming === 'fit'} onclick={() => framing('9:16', 'fit')}>Fit</button>
              </div>
              <button class="sm" disabled={canvas.verticalFraming === 'fit'} onclick={camera}><RefreshCw size={13}/>Regenerate Camera</button>
            {/if}
          </section>
          <section>
            <strong>Background</strong>
            <div class="swatches">
              {#each BACKGROUND_PRESETS as preset}
                <button aria-label={preset.name} title={preset.name} aria-pressed={bg.presetId === preset.id}
                  style:background={paint(preset)} onclick={() => {
                    canvas.background = { presetId:preset.id, kind:preset.kind, colors:[...preset.colors], angleDeg:preset.angleDeg }
                    changed()
                  }}></button>
              {/each}
            </div>
            <div class="colors">
              <select aria-label="Background type" value={bg.kind} onchange={e => custom(e.currentTarget.value === 'gradient')}>
                <option value="solid">Solid</option><option value="gradient">Gradient</option>
              </select>
              {#each gradient ? [0,1] : [0] as i}
                <input type="color" aria-label={'Color ' + (i + 1)} value={i ? bg.colors.at(-1) : bg.colors[0]}
                  oninput={e => custom(gradient, i, e.currentTarget.value)}/>
              {/each}
            </div>
            {#if gradient}
              {@render slider('Angle', bg.angleDeg ?? 135, 360, '°', v => { bg.angleDeg = v; bg.presetId = undefined })}
            {/if}
          </section>
          <section>
            <strong>Window Frame</strong>
            {@render slider('Padding', canvas.paddingPct * 100, 25, '%', v => canvas.paddingPct = v / 100)}
            {@render slider('Corner radius', canvas.cornerRadiusPx, 64, ' px', v => canvas.cornerRadiusPx = v)}
            <div class="choices" role="group" aria-label="Shadow">
              {#each ['none','subtle','elevated'] as shadow}
                <button aria-pressed={canvas.shadow === shadow} onclick={() => { canvas.shadow = shadow as CanvasSpec['shadow']; changed() }}>{shadow}</button>
              {/each}
            </div>
          </section>
          {#if meta.capture.desktopAudio || meta.capture.microphone}
            <section>
              <strong>Export Audio Mix</strong>
              <small>Applied on MP4 export</small>
              {#if meta.capture.desktopAudio}{@render slider('Desktop Audio', audio.desktopVolume * 100, 200, '%', v => audio.desktopVolume = v / 100)}{/if}
              {#if meta.capture.microphone}{@render slider('Microphone', audio.micVolume * 100, 200, '%', v => audio.micVolume = v / 100)}{/if}
              <label class="colors">Mute above
                <select value={audio.muteAboveSpeed} onchange={e => { audio.muteAboveSpeed = Number(e.currentTarget.value); changed() }}>
                  <option value={2}>2×</option><option value={4}>4×</option><option value={10}>Never</option>
                </select>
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
    <div class="empty">{#each ready as item}<button dir="auto" onclick={() => void store.selectTake(item.takeId)}>{item.title}</button>{/each}</div>
  {:else}
    <div class="empty">
      <ScreenShare size={32} strokeWidth={1.4}/>
      <h2>Record your workspace</h2>
      <p>Capture the Edzet window, then trim pauses, adjust the frame and export an MP4.</p>
      {#if store.capabilities?.supported === false}<p>{store.capabilities.reason}</p>
      {:else if store.permissions && !store.permissions.granted}
        {#if store.permissions.needsRelaunch}
          <p>{store.permissions.hint || 'Quit and reopen Edzet Electron for macOS Screen Recording permission to take effect.'}</p>
          <button class="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</button>
        {:else}
          <p>{store.permissions.hint || 'Allow Edzet Electron to record your screen in System Settings.'}</p>
          <div class="empty-actions">
            <button class="sm" disabled={store.busy} onclick={() => void store.requestPermissions({ screen: true })}>Allow Screen Recording</button>
            <button class="sm ghost" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</button>
          </div>
        {/if}
      {/if}
      {@render controls(true)}
    </div>
  {/if}
</div>

<style>
  .recorder-studio { flex:1; min-width:0; min-height:0; display:flex; flex-direction:column; background:var(--surface); container-type:inline-size; font-size:12px; overflow:auto }
  .notice { padding:8px 14px; background:var(--pill); color:var(--ink) }
  small { color:var(--muted); font-size:11px; margin-top:-8px }
  header, .colors, .meta, .meta span, .choices { display:flex; align-items:center; gap:6px }
  header { flex-wrap:wrap; padding:10px 14px; border-bottom:1px solid var(--line) }
  .picker { flex:1; min-width:160px; max-width:100% }
  select { min-width:0; font-size:12px; min-height:28px }
  .picker select { width:100%; max-width:390px; padding:0 20px 0 0; font-weight:600; font-size:13px; text-overflow:ellipsis }
  .meta { color:var(--muted); font-size:11px; flex-wrap:wrap }
  .meta span { background:var(--pill); padding:2px 5px; border-radius:4px; gap:4px }
  .body { display:flex; flex:1; min-height:0 }
  .editor { min-height:330px; flex:1; display:flex; flex-direction:column; min-width:0; background:var(--frame) }
  aside { width:clamp(220px,24cqw,275px); border-left:1px solid var(--line); overflow:auto }
  section { display:flex; flex-direction:column; gap:12px; padding:16px; border-bottom:1px solid var(--line) }
  strong { font-size:13px; overflow-wrap:anywhere }
  .choices { gap:2px; background:var(--pill); border-radius:var(--r-control); padding:2px }
  .choices button { flex:1; min-width:0; min-height:26px; padding:2px 4px; font-size:12px; background:transparent; text-transform:capitalize }
  .choices button[aria-pressed=true] { background:var(--surface); color:var(--accent); font-weight:600 }
  .swatches { display:grid; grid-template-columns:repeat(3,1fr); gap:7px }
  .swatches button { height:32px; border:1px solid var(--line); border-radius:6px }
  .swatches button:focus-visible { border:2px solid var(--accent) }
  .swatches button[aria-pressed=true] { border:2px solid var(--ink); box-shadow:inset 0 0 0 2px var(--surface) }
  .colors { justify-content:space-between }
  .colors select { flex:1 }
  input[type=color] { width:30px; height:28px; padding:0; border:0; background:transparent }
  .slider { display:flex; justify-content:space-between; align-items:center; flex-wrap:wrap; gap:5px; font-variant-numeric:tabular-nums }
  .slider span:last-of-type { color:var(--muted) }
  input[type=range], progress { width:100%; margin:0; accent-color:var(--accent-solid) }
  .empty { display:flex; align-items:center; text-align:center; flex-direction:column; gap:14px; margin:auto; padding:32px; max-width:400px }
  .empty-actions { display:flex; flex-wrap:wrap; justify-content:center; gap:8px }
  h2,p { margin:0 }
  p { color:var(--muted); line-height:1.6; font-size:14px }
  [role=alert] { display:flex; align-items:center; justify-content:space-between; gap:8px; flex-wrap:wrap; padding:8px 14px; color:light-dark(#9c2424, #ffadad) }
  @container (max-width:720px) {
    .body { flex-direction:column; flex:none }
    .editor { flex:none; height:clamp(450px,70vh,700px) }
    aside { width:100%; border:0; overflow:visible }
    aside > div { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr)); align-items:start }
    .picker { flex-basis:100% }
    header { padding:8px; gap:4px }
  }
</style>
