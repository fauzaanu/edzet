<script lang="ts">
  import { LoaderCircle, Mic, Square } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureDocument } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { plugins, type StatusItemEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { StudioMode } from '../plugins/editorBridge'
  import VoicePicker from '../voice/VoicePicker.svelte'
  import { formatElapsed, voice } from '../voice/voiceController.svelte'

  /** Docs shows the counts and the direction. Slides and Sheets show plugin items only, and nothing without any. */
  let { mode = 'documents' }: { mode?: StudioMode } = $props()
  const docs = $derived(mode === 'documents')

  const number = new Intl.NumberFormat('en')
  let text = $derived(editor.draft?.document.body ?? '')
  let title = $derived(editor.draft?.document.title ?? '')
  let currentDirection = $derived(normalizeDocumentDirection(editor.draft?.document.direction))
  let resolvedDirection = $derived(resolveDocumentDirection(currentDirection, text, title))
  // Same counting as the Reading Stats plugin, so both always agree.
  let stats = $derived(measureDocument(text))
  let countsTitle = $derived([
    number.format(stats.words) + ' ' + t(stats.words === 1 ? 'word' : 'words'),
    number.format(stats.characters) + ' ' + t(stats.characters === 1 ? 'character' : 'characters'),
    t('readingTimeTitle').replace('{n}', String(stats.readingMinutes)),
  ].join(' · '))

  const items = $derived(plugins.statusItems.filter(item => plugins.offeredIn(item, mode) && plugins.isVisible(item)))
  const leftItems = $derived(items.filter(item => item.align === 'left'))
  const rightItems = $derived(items.filter(item => item.align !== 'left'))
  // A plugin item that replaces the document-stats slot shows the counts itself, so they never appear twice.
  const pluginCounts = $derived(items.some(item => item.replacesCoreSlot === 'document-stats'))

  const options: readonly { id: DocumentDirection; labelKey: 'directionAuto' | 'directionRTL' | 'directionLTR' }[] = [
    { id: 'auto', labelKey: 'directionAuto' },
    { id: 'rtl', labelKey: 'directionRTL' },
    { id: 'ltr', labelKey: 'directionLTR' },
  ]

  function optionTitle(id: DocumentDirection): string {
    if (id === 'auto') return t('directionAutoTitle').replace('{dir}', resolvedDirection.toUpperCase())
    return t(id === 'rtl' ? 'directionRTLTitle' : 'directionLTRTitle')
  }

  const hasVoice = $derived(plugins.voiceProviders.length > 0)
  const voiceElapsed = $derived(formatElapsed(voice.elapsedMs))
  const voiceTitle = $derived.by(() => {
    const name = voice.sessionProvider?.name ?? 'Voice Input'
    if (voice.phase === 'listening') return 'Stop dictation (' + name + ')'
    if (voice.phase === 'preparing') return 'Preparing ' + name + ' (click to cancel)'
    if (voice.phase === 'transcribing') return 'Transcribing with ' + name + ' (click to cancel)'
    return 'Dictate with ' + name + ' (⌘⇧M / Ctrl+Shift+M)'
  })

  function setDirection(next: DocumentDirection) {
    if (editor.locked || studio.switching || currentDirection === next) return
    editor.editDocument({ direction: next as ModelDirection })
    void editor.flush()
  }
</script>

{#snippet statusItem(item: StatusItemEntry)}
  {@const Icon = item.icon ? resolvePluginIcon(item.icon) : null}
  {#if item.onClick}
    <button type="button" class="status-item" title={item.tooltip || item.text} onclick={() => plugins.runStatusItem(item)}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </button>
  {:else}
    <span class="status-item" title={item.tooltip || item.text}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </span>
  {/if}
{/snippet}

{#if docs || items.length || hasVoice}
<footer class="studio-status">
  {#if docs && !pluginCounts}
  <span class="counts" title={countsTitle}>
    <span>{number.format(stats.words)} {t(stats.words === 1 ? 'word' : 'words')}</span>
    <span class="sep characters" aria-hidden="true"></span>
    <span class="characters">{number.format(stats.characters)} {t('charsShort')}</span>
    {#if stats.readingMinutes}
      <span class="sep reading-time" aria-hidden="true"></span>
      <span class="reading-time">{stats.readingMinutes} {t('minShort')}</span>
    {/if}
  </span>
  {/if}
  {#if leftItems.length}
    <span class="status-slot left">{#each leftItems as item (item.key)}{@render statusItem(item)}{/each}</span>
  {/if}
  <div class="status-meta">
    {#if rightItems.length}
      <span class="status-slot right">{#each rightItems as item (item.key)}{@render statusItem(item)}{/each}</span>
    {/if}
    {#if hasVoice}
      <div class="voice-split" class:active={voice.active} lang="en" dir="ltr">
        <button
          type="button"
          class="voice-trigger"
          aria-pressed={voice.phase === 'listening'}
          title={voiceTitle}
          onpointerdown={e => e.preventDefault()}
          onclick={() => void voice.toggle()}
        >
          {#if voice.phase === 'listening'}
            <Square size={10} fill="currentColor" strokeWidth={2} aria-hidden="true" />
            <span>{voiceElapsed}</span>
          {:else if voice.phase === 'preparing'}
            <LoaderCircle size={12} strokeWidth={2} class="voice-spin" aria-hidden="true" />
            <span>Preparing</span>
          {:else if voice.phase === 'transcribing'}
            <LoaderCircle size={12} strokeWidth={2} class="voice-spin" aria-hidden="true" />
            <span>Transcribing</span>
          {:else}
            <Mic size={12} strokeWidth={1.9} aria-hidden="true" />
            <span>Dictate</span>
          {/if}
        </button>
        <VoicePicker />
      </div>
    {/if}
    {#if docs}
    <div class="direction-pill" role="group" aria-label={t('documentDirection')} title={t('documentDirection')}>
      {#each options as option (option.id)}
        {@const description = optionTitle(option.id)}
        <button type="button" class="direction-option" aria-pressed={currentDirection === option.id}
          aria-label={description} title={description} disabled={editor.locked || studio.switching}
          onclick={() => setDirection(option.id)}>
          {t(option.labelKey)}
        </button>
      {/each}
    </div>
    {/if}
  </div>
</footer>
{/if}

<style>
  .voice-split {
    display: inline-flex;
    flex: none;
    align-items: center;
    border-radius: var(--r-chip);
    background: transparent;
  }
  .voice-split.active {
    background: var(--selection);
    box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent-solid) 35%, transparent);
  }
  .voice-trigger {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    min-block-size: 22px;
    block-size: 22px;
    padding: 0 7px;
    border: 0;
    border-radius: var(--r-chip) 0 0 var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 500;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
  }
  .voice-trigger:hover {
    background: var(--hover);
    color: var(--ink);
  }
  .voice-trigger[aria-pressed='true'] {
    background: transparent;
    color: var(--accent);
    font-weight: 600;
  }
  .voice-trigger :global(.voice-spin) {
    animation: status-voice-spin 900ms linear infinite;
  }
  @keyframes status-voice-spin {
    to { transform: rotate(360deg); }
  }
  @media (prefers-reduced-motion: reduce) {
    .voice-trigger :global(.voice-spin) { animation: none; }
  }
  @media print {
    .voice-split { display: none !important; }
  }
</style>
