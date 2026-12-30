<script lang="ts">
  import { Button, IconButton } from '../ui'
  import { AudioLines, Check, Copy, Settings, Square, TriangleAlert, X } from '@lucide/svelte'
  import { plugins } from '../plugins/runtime.svelte'
  import { rmsToMeterLevels } from './audioCapture'
  import { formatElapsed, voice } from './voiceController.svelte'
  import VoiceProviderIcon from './VoiceProviderIcon.svelte'

  let { oninsert }: { oninsert: () => void } = $props()
  const provider = $derived(voice.sessionProvider)
  const listening = $derived(voice.phase === 'listening')
  const phase = $derived(listening ? 'Listening' : voice.phase === 'preparing' ? 'Preparing' : 'Transcribing')
  const detail = $derived([provider?.name, voice.sessionModel].filter(Boolean).join(' · '))
  const percent = $derived(voice.progressFraction === null ? undefined : Math.round(voice.progressFraction * 100))
  const bars = $derived(rmsToMeterLevels(voice.level))
</script>

{#if voice.active || voice.recovery || voice.error}
  <aside class="voice-bar" lang="en" dir="ltr" aria-label="Voice dictation">
    {#if voice.active}
      <div class="row session">
        <span class="emblem"><VoiceProviderIcon {provider} size={17} /></span>
        <div class="heading">
          <div class="phase" role="status">
            <strong>{phase}</strong>
            {#if voice.phase === 'transcribing'}
              <span class="time">{formatElapsed(voice.elapsedMs)} clip</span>
            {/if}
          </div>
          <span class="detail" title={detail} dir="auto">{detail}</span>
        </div>
        {#if listening}
          <div class="wave" aria-hidden="true">
            {#each [...bars, ...bars.slice().reverse(), ...bars] as height, i (i)}
              <span style:--level={height} style:--delay={Math.abs(6 - i) * 18 + 'ms'}></span>
            {/each}
          </div>
          <strong class="time">{formatElapsed(voice.elapsedMs)}</strong>
        {:else}
          <Button variant="ghost" size="sm" title="Cancel dictation (Esc)" onclick={() => voice.cancel()}>Cancel</Button>
        {/if}
      </div>
      {#if !listening}
        <div class="row progress-label">
          <span dir="auto">{voice.progressMessage || 'Working…'}</span>
          {#if percent !== undefined}<strong class="time">{percent}%</strong>{/if}
        </div>
        <div class="track" role="progressbar" aria-label={phase} aria-valuenow={percent}>
          <span class:sweep={percent === undefined} style:width={percent === undefined ? undefined : percent + '%'}></span>
        </div>
      {/if}
      {#if voice.interimText}
        <p class="vb-interim" dir="auto" data-selectable>{voice.interimText}</p>
      {/if}
      {#if listening}
        <div class="row actions">
          <Button variant="ghost" size="sm" title="Cancel dictation (Esc)" onclick={() => voice.cancel()}>Cancel</Button>
          <Button variant="primary" size="sm" onpointerdown={event => event.preventDefault()} onclick={() => void voice.stop()}>
            <Square size={10} fill="currentColor" aria-hidden="true" />Stop &amp; transcribe
          </Button>
        </div>
      {/if}
    {:else if voice.recovery}
      <div class="row">
        <AudioLines size={16} aria-hidden="true" />
        <strong role="status">Transcript ready</strong>
        <IconButton size="sm" class="dismiss" title="Dismiss transcript" label="Dismiss transcript"
          onclick={() => voice.dismissRecovery()}><X size={15} /></IconButton>
      </div>
      <p class="reason" dir="auto">{voice.recovery.reason}</p>
      <p class="vb-recovery-text" dir="auto" data-selectable>{voice.recovery.text}</p>
      <div class="row actions">
        <Button variant="ghost" size="sm" onclick={() => void voice.copyRecovery()}>
          {#if voice.copiedRecovery}<Check size={14} />Copied{:else}<Copy size={14} />Copy{/if}
        </Button>
        <Button variant="primary" size="sm" title="Insert into this chat"
          onpointerdown={event => event.preventDefault()} onclick={oninsert}>Insert</Button>
      </div>
    {:else}
      <div class="row">
        <TriangleAlert size={16} class="warning" aria-hidden="true" />
        <strong>Dictation failed</strong>
        <IconButton size="sm" class="dismiss" title="Dismiss" label="Dismiss voice error"
          onclick={() => voice.dismissError()}><X size={15} /></IconButton>
      </div>
      <p class="reason" role="alert" dir="auto" data-selectable>{voice.error}</p>
      {#if provider?.settingsTab}
        <div class="row actions">
          <Button size="sm" title={'Configure ' + provider.name}
            onclick={() => {
              voice.dismissError()
              plugins.openPluginSettings(provider.pluginId, provider.settingsTab)
            }}><Settings size={14} />Configure</Button>
        </div>
      {/if}
    {/if}
  </aside>
{/if}

<style>
  .voice-bar {
    flex: none;
    min-inline-size: 0;
    max-block-size: min(32vh, 260px);
    overflow-y: auto;
    overscroll-behavior: contain;
    margin-inline-start: -4px;
    padding: 10px 11px;
    border: 1px solid var(--line);
    border-radius: calc(var(--r-card) - 5px);
    background: linear-gradient(120deg, color-mix(in srgb, var(--selection) 32%, var(--surface)), var(--surface));
    box-shadow: var(--sheen);
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.4;
  }
  .row, .phase, .wave { display: flex; align-items: center; gap: 8px; }
  .emblem {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 32px;
    block-size: 32px;
    border-radius: var(--r-title);
    color: var(--accent);
    background: var(--elevated);
    box-shadow: var(--raise-1);
  }
  .heading { flex: 1; min-inline-size: 0; }
  strong { font-weight: 620; }
  .detail, .progress-label, .reason, .phase .time { color: var(--muted); font-size: var(--fs-12); }
  .detail { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .time { flex: none; font-variant-numeric: tabular-nums; }
  /* Give model and provider their own line before the timer or actions crowd them out. */
  @container (max-inline-size: 340px) {
    .session { flex-wrap: wrap; row-gap: 5px; }
    .session .emblem { inline-size: 26px; block-size: 26px; border-radius: var(--r-small); }
    .heading { display: contents; }
    .phase { flex: 1; flex-wrap: wrap; row-gap: 0; }
    .detail { order: 1; flex: 0 0 100%; min-inline-size: 0; }
  }
  .wave { gap: 2px; color: var(--accent); }
  .wave span {
    inline-size: 2.5px;
    block-size: 23px;
    border-radius: var(--r-mark);
    background: currentColor;
    transform: scaleY(var(--level));
    transition: transform 90ms linear var(--delay);
  }
  .progress-label { margin-block: 10px 5px; justify-content: space-between; overflow-wrap: anywhere; }
  .progress-label strong { color: var(--accent); }
  .track { block-size: 4px; overflow: hidden; border-radius: var(--r-paper); background: var(--line); }
  .track span {
    display: block;
    block-size: 100%;
    border-radius: inherit;
    background: var(--accent-solid);
    transition: width 220ms var(--ease);
  }
  .track .sweep {
    inline-size: 44%;
    background: linear-gradient(90deg, transparent, var(--accent-solid), transparent);
    animation: sweep 1.65s ease-in-out infinite alternate;
  }
  @keyframes sweep { from { transform: translateX(-25%); } to { transform: translateX(155%); } }
  p { margin: 0; overflow-wrap: anywhere; }
  .vb-interim, .vb-recovery-text {
    max-block-size: 5.4em;
    overflow-y: auto;
    margin-block-start: 9px;
    white-space: pre-wrap;
    line-height: 1.6;
  }
  .vb-interim:dir(rtl), .vb-recovery-text:dir(rtl) { font-family: var(--writing-font); }
  .vb-recovery-text { background: var(--elevated); padding: 6px 8px; border-radius: var(--r-chip); }
  .actions { justify-content: flex-end; margin-block-start: 9px; gap: 4px; }
  .row :global(button.sm) { flex: none; font-size: var(--fs-12); padding-inline: 8px; }
  .row :global(button.ghost) { color: var(--muted); }
  .row :global(button.dismiss) { margin-block: -4px; margin-inline: auto -5px; padding: 0; }
  .actions :global(button.sm:not(.ghost, .primary)) { background: var(--elevated); border-color: var(--line); }
  .row :global(.warning) { color: var(--danger); }
  @media (prefers-reduced-motion: reduce) {
    .wave span, .track span { transition: none; }
    .track .sweep { animation: none; inline-size: 100%; }
  }
  @media print { .voice-bar { display: none; } }
</style>
