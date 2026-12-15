<script lang="ts">
  // Floating host dictation bar: shown only while dictating, when a transcript
  // recovery is waiting (e.g. target locked mid-transcription), or on error.
  // Strictly zero coloured dots: state uses Lucide icons, text labels, subtle
  // surface/border cues, and a 4-bar monochrome/accent CSS RMS audio meter.
  import { AudioLines, Check, Copy, LoaderCircle, Settings, Square, TriangleAlert, X } from '@lucide/svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import { plugins } from '../plugins/runtime.svelte'
  import { rmsToMeterLevels } from './audioCapture'
  import { formatElapsed, voice } from './voiceController.svelte'

  const shown = $derived(voice.phase !== 'idle' || !!voice.recovery || !!voice.error)
  const provider = $derived(voice.sessionProvider)
  const ProviderGlyph = $derived(resolvePluginIcon(provider?.icon, 'Mic'))
  const bars = $derived(rmsToMeterLevels(voice.level))
  const elapsed = $derived(formatElapsed(voice.elapsedMs))
  const pct = $derived(
    voice.progressFraction !== null ? ' ' + Math.round(voice.progressFraction * 100) + '%' : '',
  )
</script>

{#if shown}
  <aside
    class="voice-bar"
    class:listening={voice.phase === 'listening'}
    class:recovery={voice.phase === 'idle' && !!voice.recovery}
    class:bad={voice.phase === 'idle' && !voice.recovery && !!voice.error}
    lang="en"
    dir="ltr"
    aria-label="Voice dictation"
    aria-live="polite"
  >
    {#if voice.phase !== 'idle'}
      <div class="vb-row">
        <span class="vb-provider" title={provider?.name ?? 'Voice Input'}>
          {#if provider?.iconSvg}
            <span class="vb-svg" aria-hidden="true">{@html provider.iconSvg}</span>
          {:else}
            <ProviderGlyph size={14} strokeWidth={1.9} aria-hidden="true" />
          {/if}
          <span class="vb-name" dir="auto">{provider?.name ?? 'Voice'}</span>
        </span>

        {#if voice.phase === 'listening'}
          <span class="vb-meter" aria-hidden="true">
            {#each bars as height, i (i)}
              <span class="vb-meter-bar" style:--bar-scale={height.toFixed(3)}></span>
            {/each}
          </span>
          <span class="vb-state">Listening</span>
          <span class="vb-time">{elapsed}</span>
        {:else if voice.phase === 'preparing'}
          <LoaderCircle size={13} strokeWidth={2} class="vb-spin" aria-hidden="true" />
          <span class="vb-state" dir="auto">{(voice.progressMessage || 'Preparing…') + pct}</span>
        {:else}
          <LoaderCircle size={13} strokeWidth={2} class="vb-spin" aria-hidden="true" />
          <span class="vb-state" dir="auto">{(voice.progressMessage || 'Transcribing…') + pct}</span>
        {/if}

        <div class="vb-actions">
          {#if voice.phase === 'listening'}
            <button
              type="button"
              class="primary sm vb-stop"
              title="Stop and insert transcript"
              onpointerdown={e => e.preventDefault()}
              onclick={() => void voice.stop('user')}
            >
              <Square size={10} fill="currentColor" strokeWidth={2} aria-hidden="true" />Stop
            </button>
          {/if}
          <button
            type="button"
            class="ghost sm icon"
            title="Cancel dictation (Esc)"
            aria-label="Cancel dictation"
            onpointerdown={e => e.preventDefault()}
            onclick={() => voice.cancel('cancel')}
          >
            <X size={14} strokeWidth={1.85} aria-hidden="true" />
          </button>
        </div>
      </div>
      {#if voice.interimText}
        <p class="vb-interim" dir="auto">{voice.interimText}</p>
      {/if}
    {:else if voice.recovery}
      {@const rec = voice.recovery}
      <div class="vb-row">
        <span class="vb-provider">
          <AudioLines size={14} strokeWidth={1.9} aria-hidden="true" />
          <span class="vb-name">Transcript ready</span>
        </span>
        <span class="vb-reason" dir="auto" title={rec.reason}>{rec.reason}</span>
        <div class="vb-actions">
          <button
            type="button"
            class="ghost sm"
            title="Copy transcript to clipboard"
            onclick={() => void voice.copyRecovery()}
          >
            {#if voice.copiedRecovery}
              <Check size={13} strokeWidth={2} aria-hidden="true" />Copied
            {:else}
              <Copy size={13} strokeWidth={1.85} aria-hidden="true" />Copy
            {/if}
          </button>
          <button
            type="button"
            class="primary sm"
            title="Insert transcript into the active field"
            onpointerdown={e => e.preventDefault()}
            onclick={() => voice.retryInsertRecovery()}
          >
            Insert
          </button>
          <button
            type="button"
            class="ghost sm icon"
            title="Dismiss transcript"
            aria-label="Dismiss transcript"
            onclick={() => voice.dismissRecovery()}
          >
            <X size={14} strokeWidth={1.85} aria-hidden="true" />
          </button>
        </div>
      </div>
      <p class="vb-recovery-text" dir="auto">{rec.text}</p>
    {:else if voice.error}
      <div class="vb-row" role="alert">
        <TriangleAlert size={14} strokeWidth={1.9} class="vb-warn-icon" aria-hidden="true" />
        <span class="vb-error" dir="auto">{voice.error}</span>
        <div class="vb-actions">
          {#if provider?.settingsTab}
            <button
              type="button"
              class="ghost sm"
              title={'Configure ' + provider.name}
              onclick={() => {
                voice.dismissError()
                plugins.openPluginSettings(provider.pluginId, provider.settingsTab)
              }}
            >
              <Settings size={13} strokeWidth={1.85} aria-hidden="true" />Configure
            </button>
          {/if}
          <button
            type="button"
            class="ghost sm icon"
            title="Dismiss"
            aria-label="Dismiss voice error"
            onclick={() => voice.dismissError()}
          >
            <X size={14} strokeWidth={1.85} aria-hidden="true" />
          </button>
        </div>
      </div>
    {/if}
  </aside>
{/if}

<style>
  .voice-bar {
    position: absolute;
    z-index: 6;
    inset-block-end: 38px;
    inset-inline-start: 50%;
    transform: translateX(-50%);
    display: flex;
    flex-direction: column;
    gap: 6px;
    inline-size: max-content;
    min-inline-size: min(320px, calc(100% - 24px));
    max-inline-size: min(560px, calc(100% - 24px));
    padding: 6px 8px 6px 12px;
    border-radius: 10px;
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    color: var(--ink);
    font-size: var(--fs-13);
  }
  .voice-bar.listening {
    box-shadow: var(--raise-popover), inset 0 0 0 1px color-mix(in srgb, var(--accent-solid) 42%, var(--line));
  }
  .voice-bar.bad {
    background: color-mix(in srgb, var(--danger-tint) 65%, var(--elevated));
    box-shadow: var(--raise-popover), inset 0 0 0 1px color-mix(in srgb, var(--danger) 35%, var(--line));
  }
  .vb-row {
    display: flex;
    align-items: center;
    gap: 8px;
    min-inline-size: 0;
  }
  .vb-provider {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    color: var(--ink);
    font-weight: 600;
  }
  .vb-provider :global(svg) {
    flex: none;
    color: var(--accent);
  }
  .vb-svg {
    display: inline-grid;
    place-items: center;
    inline-size: 14px;
    block-size: 14px;
  }
  .vb-svg :global(svg) {
    inline-size: 100%;
    block-size: 100%;
  }
  .vb-name {
    max-inline-size: 140px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .vb-meter {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    block-size: 14px;
    flex: none;
  }
  .vb-meter-bar {
    display: block;
    inline-size: 2.5px;
    block-size: 14px;
    border-radius: 2px;
    background: var(--accent-solid);
    transform: scaleY(var(--bar-scale, 0.2));
    transform-origin: center;
    transition: transform 75ms linear;
  }
  .vb-state {
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .vb-time {
    flex: none;
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 550;
    font-variant-numeric: tabular-nums;
  }
  .vb-reason {
    flex: 1 1 0;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: var(--fs-12);
  }
  .vb-error {
    flex: 1 1 0;
    min-inline-size: 0;
    color: var(--danger);
    font-size: var(--fs-12);
    line-height: 1.4;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .vb-row :global(.vb-warn-icon) {
    flex: none;
    color: var(--danger);
  }
  .vb-actions {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: none;
    margin-inline-start: auto;
  }
  .vb-stop {
    padding-inline: 9px;
  }
  .vb-interim {
    margin: 0;
    padding: 4px 6px 2px 0;
    border-block-start: 1px solid var(--line);
    color: var(--muted);
    font-size: var(--fs-12);
    line-height: 1.45;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .vb-recovery-text {
    margin: 0;
    padding: 6px 8px;
    border-radius: 6px;
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-13);
    line-height: 1.45;
    max-block-size: 96px;
    overflow-y: auto;
    user-select: text;
    -webkit-user-select: text;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .vb-row :global(.vb-spin) {
    flex: none;
    color: var(--accent);
    animation: vb-rotate 900ms linear infinite;
  }
  @keyframes vb-rotate {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .vb-meter-bar {
      transform: scaleY(0.45);
      transition: none;
    }
    .vb-row :global(.vb-spin) {
      animation: none;
    }
  }
  @media print {
    .voice-bar { display: none !important; }
  }
</style>
