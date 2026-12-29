<script lang="ts">
  import { ScreenShare } from '@lucide/svelte'
  import Popover from '../components/Popover.svelte'
  import { recorderStore as store } from './store.svelte'

  let { onopenstudio, docked, onerror }: { onopenstudio: () => void; docked: boolean; onerror: (message: string) => void } = $props()
  const prefs = $derived(store.preferences)
  const caps = $derived(store.capabilities)
  const permission = $derived(store.permissions)
  let opened = $state(false)

  async function start() {
    const take = await store.startRecording({
      desktopAudio: prefs.desktopAudio && !!caps?.supportsDesktopAudio,
      microphone: prefs.microphone && !!caps?.supportsMicrophone,
    })
    if (!take && store.error) onerror(store.error)
  }

  async function check() {
    opened = true
    if (!store.capabilities) await store.refreshCapabilities()
    if (store.capabilities?.supported) await store.refreshPermissions()
  }
</script>

<svelte:window onfocus={() => { if (opened && caps?.supported) void store.refreshPermissions() }} />

<Popover label="Record" title="Record Edzet" triggerClass="icon ghost" width="19rem"
  onopen={check} onclose={() => { opened = false }}>
  {#snippet trigger()}
    <ScreenShare size={16} strokeWidth={1.75} />{#if docked}<span class="action-label">Record</span>{/if}
  {/snippet}
  {#snippet children(close)}
    <div class="record" lang="en" dir="ltr">
      <div class="row">
        <strong>Screen Recorder</strong>
        <button type="button" class="sm ghost" onclick={() => { close(); onopenstudio() }}>Open Studio</button>
      </div>
      {#if store.error}<p role="alert">{store.error}</p>{/if}
      {#if !caps}
        {#if !store.error}<p>Checking recording support…</p>{/if}
      {:else if !caps.supported}
        <p>{caps.reason || 'Screen recording requires macOS 15 or later.'}</p>
      {:else}
        {#if permission && !permission.granted}
          <div class="permission" role="status">
            <strong>Allow Screen Recording for Edzet</strong>
            {#if permission.isAdHocSigned}
              <p>{permission.hint || 'This build is ad-hoc signed. You may need to grant access again after an update.'}</p>
            {/if}
            <button type="button" class="sm" onclick={() => void store.openPermissionsSettings()}>Open System Settings</button>
          </div>
        {/if}
        <div class="row">
          Desktop / App Audio
          <button type="button" class="switch" role="switch" aria-label="Desktop / App Audio"
            aria-checked={prefs.desktopAudio && caps.supportsDesktopAudio} disabled={!caps.supportsDesktopAudio}
            onclick={() => store.setPreferences({ desktopAudio: !prefs.desktopAudio })}></button>
        </div>
        {#if prefs.desktopAudio && caps.supportsDesktopAudio}
          <div class="segments scope" role="group" aria-label="Audio source">
            {#each ['edzet', 'all'] as scope}
              <button type="button" class="sm ghost" aria-pressed={prefs.desktopAudioScope === scope}
                onclick={() => store.setPreferences({ desktopAudioScope: scope === 'edzet' ? 'edzet' : 'all' })}>
                {scope === 'edzet' ? 'Edzet' : 'All Desktop'}
              </button>
            {/each}
          </div>
        {/if}
        <div class="row">
          Microphone
          <button type="button" class="switch" role="switch" aria-label="Microphone"
            aria-checked={prefs.microphone && caps.supportsMicrophone} disabled={!caps.supportsMicrophone}
            onclick={() => store.setPreferences({ microphone: !prefs.microphone })}></button>
        </div>
        <div class="row">
          Frame Rate
          <div class="segments" role="group" aria-label="Frame Rate">
            {#each [60, 30] as fps}
              <button type="button" class="sm ghost" aria-pressed={prefs.fps === fps}
                onclick={() => store.setPreferences({ fps: fps === 60 ? 60 : 30 })}>{fps} fps</button>
            {/each}
          </div>
        </div>
        <button type="button" class="primary" disabled={!permission?.granted || store.busy}
          onclick={start}>Start Recording <kbd>⌘⇧R</kbd></button>
        <p>Controls hide from capture — use the menu bar icon or Cmd+Shift+R to stop.</p>
      {/if}
    </div>
  {/snippet}
</Popover>

<style>
  .record { display: flex; flex-direction: column; gap: 10px; padding: 8px 10px 10px; font-size: var(--fs-13); }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-block-size: 24px; }
  .row:first-child { border-block-end: 1px solid var(--line); padding-block-end: 8px; }
  .row:first-child button { color: var(--accent); margin-inline-end: -6px; }
  .permission { display: flex; flex-direction: column; align-items: start; gap: 7px; padding: 10px; }
  .segments, .permission { border-radius: var(--r-control); background: var(--pill); }
  .segments { display: flex; padding: 2px; gap: 2px; }
  .segments button { flex: 1; color: var(--muted); font-size: var(--fs-12); }
  .segments button[aria-pressed="true"] { color: var(--ink); background: var(--elevated); box-shadow: 0 1px 3px #0002; }
  .scope { margin-block-start: -4px; }
  .primary { margin-block-start: 4px; gap: 10px; }
  kbd { font: inherit; opacity: .85; }
  p { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; overflow-wrap: anywhere; }
  p[role="alert"] { color: var(--danger); }
</style>
