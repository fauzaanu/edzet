<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { CircleDot, Flag, Mic, Monitor, Pause, Play, Square, Video } from '@lucide/svelte'
  import { clock } from './PreviewStage.svelte'
  import { recorderStore as store } from './store.svelte'

  let { onopenstudio }: { onopenstudio: () => void } = $props()
  const capture = $derived(store.state)
  const paused = $derived(capture.state === 'paused')
  const prefs = $derived(store.preferences)
  const caps = $derived(store.capabilities)
  const recent = $derived(store.takes.filter(t => t.status === 'ready').slice(0, 6))

  let discardId = $state<string>()
  const discarding = $derived(!!discardId && discardId === capture.takeId)
  let cancelButton = $state<HTMLButtonElement>()
  let keepButton = $state<HTMLButtonElement>()

  async function confirmDiscard(show: boolean) {
    discardId = show ? capture.takeId : undefined
    await tick()
    if (show) keepButton?.focus()
    else cancelButton?.focus()
  }

  function refresh() {
    void store.syncState()
    if (store.state.state === 'idle') {
      void store.refreshPermissions()
    }
  }
  onMount(refresh)
</script>

<svelte:window onfocus={refresh} onkeydown={e => {
  if (discarding && e.key === 'Escape') {
    e.preventDefault()
    void confirmDiscard(false)
  }
}} />

<div class="recorder" data-plugin-panel="recorder" lang="en" dir="ltr">
  {#if store.error}<p role="alert">{store.error}</p>{/if}
  {#if capture.warning}<p class="notice" role="status">{capture.warning}</p>{/if}
  {#if !store.stateReady && store.stateError}
    <p role="alert">Could not check recording status. {store.stateError}</p>
    <button class="sm" onclick={() => store.syncState()}>Retry</button>
  {/if}
  {#if capture.state === 'recording' || paused}
    <div class="status">
      <div class="row">
        <strong role="status">{#if paused}<Pause size={15}/>{:else}<CircleDot size={15}/>{/if}{paused ? 'Paused' : 'Recording'}</strong>
        <time>{clock(store.elapsedDisplayMs).padStart(5, '0')}</time>
      </div>
      {#if capture.desktopAudio || capture.microphone}
        <div class="badges">
          {#if capture.desktopAudio}<span><Monitor size={13}/>Desktop</span>{/if}
          {#if capture.microphone}<span><Mic size={13}/>Mic</span>{/if}
        </div>
      {/if}
    </div>
    <button class="danger solid lg" disabled={store.controlling}
      onclick={async () => { if (await store.stopRecording()) onopenstudio() }}>
      <Square size={13} fill="currentColor"/>{store.stopping ? 'Stopping…' : 'Stop Recording'}
    </button>
    <div class="actions">
      <button disabled={store.controlling} onclick={() => paused ? store.resumeRecording() : store.pauseRecording()}>
        {#if paused}<Play size={14}/>Resume{:else}<Pause size={14}/>Pause{/if}
      </button>
      <button disabled={store.controlling} onclick={() => store.dropManualMarker()}><Flag size={14}/>Drop Marker</button>
    </div>
    {#if discarding}
      <div class="permission" role="group" aria-label="Discard recording?">
        <strong>Discard recording?</strong>
        <div class="actions">
          <button class="sm danger" disabled={store.controlling} onclick={() => { discardId = undefined; void store.cancelRecording() }}>Confirm</button>
          <button class="sm" bind:this={keepButton} onclick={() => confirmDiscard(false)}>Keep</button>
        </div>
      </div>
    {:else}
      <button class="ghost sm" bind:this={cancelButton} title="Discard this recording" disabled={store.controlling} onclick={() => confirmDiscard(true)}>Cancel</button>
    {/if}
  {:else if capture.state === 'finalizing'}
    <div class="status">
      <div class="row">
        <strong role="status">Saving recording…</strong>
      </div>
    </div>
  {:else if !caps || !store.stateReady}
    {#if !store.stateError}<p role="status">Checking recording support…</p>{/if}
  {:else if !caps.supported}
    <p>{caps.reason || 'Screen recording is unavailable on this device.'}</p>
  {:else}
    {#if store.permissions && !store.permissions.granted}
      <div class="permission" role="status">
        {#if store.permissions.needsRelaunch}
          <strong>Quit and reopen Edzet Electron</strong>
          <p>{store.permissions.hint || 'Quit and reopen Edzet Electron for macOS Screen Recording permission to take effect.'}</p>
          <button class="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</button>
        {:else}
          <p>{store.permissions.hint || 'Allow Edzet Electron to record your screen in System Settings.'}</p>
          <div class="permission-actions">
            <button class="sm" disabled={store.busy} onclick={() => void store.requestPermissions({ screen: true })}>Allow Screen Recording</button>
            <button class="sm ghost" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</button>
          </div>
        {/if}
      </div>
    {/if}
    <div class="row toggle-row">
      <span><Monitor size={15}/>Desktop / App Audio</span>
      <button class="switch" role="switch" title="Record desktop or Edzet audio" aria-label="Desktop / App Audio"
        aria-checked={prefs.desktopAudio && caps.supportsDesktopAudio} disabled={!caps.supportsDesktopAudio}
        onclick={() => store.setPreferences({ desktopAudio: !prefs.desktopAudio })}></button>
    </div>
    {#if prefs.desktopAudio && caps.supportsDesktopAudio}
      <div class="segments" role="group" aria-label="Audio source">
        {#each ['edzet', 'all'] as scope}
          <button class="sm ghost" title={scope === 'edzet' ? 'Record Edzet audio only' : 'Record all desktop audio'} aria-pressed={prefs.desktopAudioScope === scope}
            onclick={() => store.setPreferences({ desktopAudioScope: scope === 'edzet' ? 'edzet' : 'all' })}>
            {scope === 'edzet' ? 'Edzet' : 'All Desktop'}
          </button>
        {/each}
      </div>
    {/if}
    <div class="row toggle-row">
      <span><Mic size={15}/>Microphone</span>
      <button class="switch" role="switch" title="Record microphone audio" aria-label="Microphone"
        aria-checked={prefs.microphone && caps.supportsMicrophone} disabled={!caps.supportsMicrophone}
        onclick={() => store.setPreferences({ microphone: !prefs.microphone })}></button>
    </div>
    {#if prefs.microphone && store.permissions?.microphone === 'denied'}
      <div class="permission" role="status">
        <p>Microphone access is denied. Enable Edzet Electron in System Settings → Privacy &amp; Security → Microphone, or turn Microphone off to record without it.</p>
        <button class="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('microphone')}>Open Microphone Settings</button>
      </div>
    {/if}
    {#if prefs.microphone && store.voiceMicActive}
      <p class="notice" role="status">Voice dictation is using the microphone. Finish dictation or turn Microphone off before recording.</p>
    {/if}
    <div class="row">
      Frame Rate
      <div class="segments" role="group" aria-label="Frame rate">
        {#each [60, 30] as fps}
          <button class="sm ghost" title={fps + ' frames per second'} aria-pressed={prefs.fps === fps}
            onclick={() => store.setPreferences({ fps: fps === 60 ? 60 : 30 })}>{fps} fps</button>
        {/each}
      </div>
    </div>
    <button class="primary lg" disabled={store.controlling} onclick={() => store.startRecording()}>
      <Video size={16}/>{store.starting ? 'Starting…' : 'Start Recording'} <kbd>⌘⇧R</kbd>
    </button>
  {/if}

  <section aria-label="Recordings">
    <div class="row">
      <strong>Recordings</strong>
      <button class="sm ghost" onclick={onopenstudio}>Open Studio</button>
    </div>
    {#each recent as take (take.takeId)}
      <button class="take ghost" onclick={async () => { if (await store.selectTake(take.takeId)) onopenstudio() }}>
        <bdi>{take.title || 'Untitled recording'}</bdi>
        <small>{clock(take.durationMediaMs)} · {take.width} × {take.height}</small>
      </button>
    {:else}
      <p>No recordings yet.</p>
    {/each}
  </section>
</div>

<style>
  .recorder { padding: 10px 8px; font-size: var(--fs-13); display: flex; flex-direction: column; gap: 12px; min-width: 0; }
  .recorder > * { flex: none; }
  .recorder > button.lg { width: 100%; min-width: 0; padding-inline: 10px; }
  .row, span, .actions, .badges { display: flex; align-items: center; gap: 6px; }
  .row { justify-content: space-between; flex-wrap: wrap; min-width: 0; }
  .row.toggle-row { flex-wrap: nowrap; gap: 8px; }
  .row.toggle-row > span { min-width: 0; flex: 1; }
  .row.toggle-row > button.switch { flex: none; }
  .actions { flex-wrap: wrap; }
  .actions button, .segments button { flex: 1; min-width: 0; font-size: var(--fs-12); padding-inline: 6px; }
  .permission, .segments, .status { background: var(--pill); border-radius: var(--r-control); }
  .permission, .status { padding: 12px; }
  .permission strong { display: block; margin-bottom: 4px; color: var(--ink); font-size: var(--fs-12); }
  .permission button { margin-top: 8px; width: 100%; white-space: normal; }
  .permission-actions { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
  .permission-actions button { margin-top: 0; }
  .segments { display: flex; padding: 2px; gap: 2px; }
  .segments button { color: var(--muted); }
  .segments button[aria-pressed="true"] { color: var(--ink); background: var(--elevated); box-shadow: 0 1px 3px #0002; }
  kbd { font: inherit; font-size: var(--fs-11); opacity: .85; }
  .status, p.notice { color: var(--ink); }
  .status strong { display: flex; align-items: center; gap: 6px; }
  p.notice { background: var(--pill); padding: 10px; border-radius: var(--r-control); }
  time { font-size: 20px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .badges { margin-top: 8px; flex-wrap: wrap; }
  .badges span { padding: 3px 6px; background: var(--surface); border-radius: 5px; font-size: var(--fs-12); }
  section { border-top: 1px solid var(--line); padding-top: 10px; min-width: 0; }
  section .row { margin-bottom: 6px; }
  section .row button { color: var(--accent); }
  .take { width: 100%; min-width: 0; max-width: 100%; flex-direction: column; align-items: stretch; text-align: start; gap: 3px; padding: 8px; font-size: inherit; }
  bdi { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  p, small { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; overflow-wrap: anywhere; }
  .permission button.danger, p[role="alert"] { color: light-dark(#9c2424, #ffadad); }
</style>
