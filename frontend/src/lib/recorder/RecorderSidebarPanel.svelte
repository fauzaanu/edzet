<script lang="ts">
  import { Button, SegmentedControl, Switch } from '../ui'
  import { onMount, tick } from 'svelte'
  import { CircleDot, EyeOff, Flag, Mic, Monitor, Pause, Play, Square, Video } from '@lucide/svelte'
  import { clock } from './PreviewStage.svelte'
  import { recorderStore as store } from './store.svelte'

  let { onopenstudio, preferencesOnly = false }: {
    onopenstudio?: () => void
    preferencesOnly?: boolean
  } = $props()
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
  // App initializes the recorder when it is enabled from this settings page.
  // Let that initial request finish under its own session.
  onMount(() => { if (!preferencesOnly) refresh() })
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
    <Button size="sm" onclick={() => store.syncState()}>Retry</Button>
  {/if}
  {#if preferencesOnly && capture.state !== 'idle'}
    <p role="status">Recording preferences are available when the recorder is idle.</p>
  {:else if capture.state === 'recording' || paused}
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
    <Button variant="danger solid" size="lg" disabled={store.controlling}
      onclick={async () => { if (await store.stopRecording()) onopenstudio?.() }}>
      <Square size={13} fill="currentColor"/>{store.stopping ? 'Stopping…' : 'Stop Recording'}
    </Button>
    <div class="actions">
      <Button disabled={store.controlling} onclick={() => paused ? store.resumeRecording() : store.pauseRecording()}>
        {#if paused}<Play size={14}/>Resume{:else}<Pause size={14}/>Pause{/if}
      </Button>
      <Button disabled={store.controlling} onclick={() => store.dropManualMarker()}><Flag size={14}/>Drop Marker</Button>
    </div>
    {#if discarding}
      <div class="permission" role="group" aria-label="Discard recording?">
        <strong>Discard recording?</strong>
        <div class="actions">
          <Button variant="danger" size="sm" disabled={store.controlling} onclick={() => { discardId = undefined; void store.cancelRecording() }}>Confirm</Button>
          <Button size="sm" bind:ref={keepButton} onclick={() => confirmDiscard(false)}>Keep</Button>
        </div>
      </div>
    {:else}
      <Button variant="ghost" size="sm" bind:ref={cancelButton} title="Discard this recording" disabled={store.controlling} onclick={() => confirmDiscard(true)}>Cancel</Button>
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
          <strong>Quit and reopen Edzet</strong>
          <p>{store.permissions.hint || 'Quit and reopen Edzet for macOS Screen Recording permission to take effect.'}</p>
          <Button size="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</Button>
        {:else}
          <p>{store.permissions.hint || 'Allow Edzet to record your screen in System Settings.'}</p>
          <div class="permission-actions">
            <Button size="sm" disabled={store.busy} onclick={() => void store.requestPermissions({ screen: true })}>Allow Screen Recording</Button>
            <Button variant="ghost" size="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('screen')}>Open System Settings</Button>
          </div>
        {/if}
      </div>
    {/if}
    <div class="row toggle-row">
      <span><Monitor size={15}/>Desktop / App Audio</span>
      <Switch title="Record desktop or Edzet audio" label="Desktop / App Audio"
        checked={prefs.desktopAudio && caps.supportsDesktopAudio} disabled={!caps.supportsDesktopAudio}
        onchange={desktopAudio => store.setPreferences({ desktopAudio })} />
    </div>
    {#if caps.supportsDesktopAudio}
      <SegmentedControl label="Audio source" disabled={!prefs.desktopAudio} value={prefs.desktopAudioScope}
        options={[
          { id: 'edzet', label: 'Edzet', title: 'Record Edzet audio only' },
          { id: 'all', label: 'All Desktop', title: 'Record all desktop audio' },
        ]}
        onchange={desktopAudioScope => store.setPreferences({ desktopAudioScope })} />
    {/if}
    <div class="row toggle-row">
      <span><Mic size={15}/>Microphone</span>
      <Switch title="Record microphone audio" label="Microphone"
        checked={prefs.microphone && caps.supportsMicrophone} disabled={!caps.supportsMicrophone}
        onchange={microphone => store.setPreferences({ microphone })} />
    </div>
    {#if prefs.microphone && store.permissions?.microphone === 'denied'}
      <div class="permission" role="status">
        <p>Microphone access is denied. Enable Edzet in System Settings → Privacy &amp; Security → Microphone, or turn Microphone off to record without it.</p>
        <Button size="sm" disabled={store.busy} onclick={() => void store.openPermissionsSettings('microphone')}>Open Microphone Settings</Button>
      </div>
    {/if}
    {#if prefs.microphone && store.voiceMicActive}
      <p class="notice" role="status">Voice dictation is using the microphone. Finish dictation or turn Microphone off before recording.</p>
    {/if}
    <div class="row">
      Frame Rate
      <SegmentedControl label="Frame rate" value={String(prefs.fps)}
        options={[60, 30].map(fps => ({ id: String(fps), label: fps + ' fps', title: fps + ' frames per second' }))}
        onchange={fps => store.setPreferences({ fps: fps === '60' ? 60 : 30 })} />
    </div>
    <div class="row toggle-row">
      <span><EyeOff size={15}/>Hide recording bar</span>
      <Switch label="Hide recording bar" title="Stop from the menu bar or press Cmd+Shift+R."
        checked={prefs.hideFloatingHud} disabled={store.starting}
        onchange={hideFloatingHud => store.setPreferences({ hideFloatingHud })} />
    </div>
    {#if !preferencesOnly}
      <Button variant="primary" size="lg" disabled={store.controlling} onclick={() => store.startRecording()}>
        <Video size={16}/>{store.starting ? 'Starting…' : 'Start Recording'} <kbd>⌘⇧R</kbd>
      </Button>
    {/if}
  {/if}

  {#if !preferencesOnly}
    <section class="ui-row-stack" aria-label="Recordings">
      <div class="row">
        <strong>Recordings</strong>
        <Button variant="ghost" size="sm" onclick={onopenstudio}>Open Studio</Button>
      </div>
      {#each recent as take (take.takeId)}
        <Button variant="ghost" class="take" onclick={async () => { if (await store.selectTake(take.takeId)) onopenstudio?.() }}>
          <bdi>{take.title || 'Untitled recording'}</bdi>
          <small>{clock(take.durationMediaMs)} · {take.width} × {take.height}</small>
        </Button>
      {:else}
        <p>No recordings yet.</p>
      {/each}
    </section>
  {/if}
</div>

<style>
  .recorder { padding: 10px 8px; font-size: var(--fs-13); display: flex; flex-direction: column; gap: 12px; min-width: 0; }
  .recorder > :global(*) { flex: none; }
  .recorder > :global(button.lg) { width: 100%; min-width: 0; padding-inline: 10px; }
  .row, span, .actions, .badges { display: flex; align-items: center; gap: 6px; }
  .row { justify-content: space-between; flex-wrap: wrap; min-width: 0; }
  .row.toggle-row { flex-wrap: nowrap; gap: 8px; }
  .row.toggle-row > span { min-width: 0; flex: 1; }
  .row.toggle-row > :global(button.switch) { flex: none; }
  .actions { flex-wrap: wrap; }
  .actions :global(button) { flex: 1; min-width: 0; font-size: var(--fs-12); padding-inline: 6px; }
  .permission, .status { background: var(--pill); border-radius: var(--r-control); padding: 12px; }
  .permission strong { display: block; margin-bottom: 4px; color: var(--ink); font-size: var(--fs-12); }
  .permission :global(button) { margin-top: 8px; width: 100%; white-space: normal; }
  .permission-actions { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
  .permission-actions :global(button) { margin-top: 0; }
  .recorder > :global(.ui-choices) { inline-size: 100%; }
  .recorder :global(.ui-choices > button) { flex: 1 0 auto; white-space: nowrap; font-size: var(--fs-12); padding-inline: 6px; }
  kbd { font: inherit; font-size: var(--fs-11); opacity: .85; }
  .status, p.notice { color: var(--ink); }
  .status strong { display: flex; align-items: center; gap: 6px; }
  p.notice { background: var(--pill); padding: 10px; border-radius: var(--r-control); }
  time { font-size: var(--fs-20); font-weight: 600; font-variant-numeric: tabular-nums; }
  .badges { margin-top: 8px; flex-wrap: wrap; }
  .badges span { padding: 3px 6px; background: var(--surface); border-radius: var(--r-option); font-size: var(--fs-12); }
  section { border-top: 1px solid var(--line); padding-top: 10px; min-width: 0; }
  section .row { margin-bottom: 6px; }
  section .row :global(button) { color: var(--accent); }
  .recorder :global(.take) { width: 100%; min-width: 0; max-width: 100%; flex-direction: column; align-items: stretch; text-align: start; gap: 3px; padding: 8px; font-size: inherit; }
  bdi { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  p, small { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; overflow-wrap: anywhere; }
  .permission :global(button.danger), p[role="alert"] { color: var(--danger); }
</style>
