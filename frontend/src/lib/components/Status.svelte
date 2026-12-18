<script lang="ts">
  import { untrack, type Snippet } from 'svelte'
  import { ChevronDown, ChevronUp, LoaderCircle, Mic, Square, TextCursorInput } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureStatus } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { presence } from '../stores/presence.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { plugins, type StatusItemEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { StudioMode } from '../plugins/editorBridge'
  import VoicePicker from '../voice/VoicePicker.svelte'
  import { formatElapsed, voice } from '../voice/voiceController.svelte'

  /** Docs shows the counts and the direction. Slides and Sheets show plugin items only, and nothing without any. */
  let { mode = 'documents', toolsOpen = false, ontoggletools, exportMenu, formatting, actions }: {
    mode?: StudioMode
    toolsOpen?: boolean
    ontoggletools?: () => void
    exportMenu?: Snippet
    formatting?: Snippet
    actions?: Snippet
  } = $props()
  const aiLocked = $derived(presence.locking(editor.draft?.document.id).length > 0)
  const locked = $derived(editor.locked || studio.switching || aiLocked)
  const docs = $derived(mode === 'documents')

  const number = new Intl.NumberFormat('en')
  const docId = $derived(editor.draft?.document.id ?? '')
  let text = $derived(editor.draft?.document.body ?? '')
  let title = $derived(editor.draft?.document.title ?? '')
  let currentDirection = $derived(normalizeDocumentDirection(editor.draft?.document.direction))
  const items = $derived(plugins.statusItems.filter(item => plugins.offeredIn(item, mode) && plugins.isVisible(item)))
  const leftItems = $derived(items.filter(item => item.align === 'left'))
  const rightItems = $derived(items.filter(item => item.align !== 'left'))
  // A plugin item that replaces the document-stats slot shows the counts itself, so they never appear twice.
  const pluginCounts = $derived(items.some(item => item.replacesCoreSlot === 'document-stats'))

  // Debounce stats & auto-direction while typing; update immediately on document switch or mount.
  let sampledText = $state(untrack(() => text))
  let sampledTitle = $state(untrack(() => title))
  let lastDocId = untrack(() => docId)
  $effect(() => {
    const id = docId
    const nextText = text
    const nextTitle = title
    if (!docs) return
    if (id !== lastDocId) {
      lastDocId = id
      sampledText = nextText
      sampledTitle = nextTitle
      return
    }
    if (nextText === sampledText && nextTitle === sampledTitle) return
    const timer = setTimeout(() => {
      sampledText = nextText
      sampledTitle = nextTitle
    }, 200)
    return () => clearTimeout(timer)
  })

  let resolvedDirection = $derived(
    currentDirection === 'auto'
      ? resolveDocumentDirection('auto', sampledText, sampledTitle)
      : currentDirection,
  )
  // Same counting rules as the Reading Stats plugin, computing only displayed metrics.
  let stats = $derived(docs && !pluginCounts ? measureStatus(sampledText) : { words: 0, characters: 0, readingMinutes: 0 })
  let countsTitle = $derived([
    number.format(stats.words) + ' ' + t(stats.words === 1 ? 'word' : 'words'),
    number.format(stats.characters) + ' ' + t(stats.characters === 1 ? 'character' : 'characters'),
    t('readingTimeTitle').replace('{n}', String(stats.readingMinutes)),
  ].join(' · '))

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
    if (locked || currentDirection === next) return
    editor.editDocument({ direction: next as ModelDirection })
    void editor.flush()
  }
</script>

{#snippet statusItem(item: StatusItemEntry)}
  {@const Icon = item.icon ? resolvePluginIcon(item.icon) : null}
  {#if item.onClick}
    <button type="button" class="status-item" aria-label={item.text} title={item.tooltip || item.text} onclick={() => plugins.runStatusItem(item)}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </button>
  {:else}
    <span class="status-item" class:plugin-stats={item.replacesCoreSlot === 'document-stats'} title={item.tooltip || item.text}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </span>
  {/if}
{/snippet}

{#if docs || items.length || hasVoice}
{#if docs && toolsOpen}
  <div id="document-tools" role="group" aria-label="Document tools">
    {#if editor.view === 'editing' && !aiLocked}{@render formatting?.()}{/if}
    <div class="document-actions">{@render actions?.()}</div>
  </div>
{/if}
<footer class="studio-status" class:docs>
  {#if docs && ontoggletools}
    <select class="document-view" aria-label="Document view" title="Document view" value={aiLocked ? 'reading' : editor.view}
      onchange={event => { editor.view = event.currentTarget.value as typeof editor.view }}
      disabled={aiLocked || studio.switching || editor.inlinePaused}>
      <option value="reading">Reading</option>
      <option value="editing">Editing</option>
      <option value="source">Source</option>
    </select>
    <button type="button" class="tools-toggle ghost" aria-label="Document tools" aria-expanded={toolsOpen}
      aria-controls={toolsOpen ? 'document-tools' : undefined} title={toolsOpen ? 'Hide document tools' : 'Show document tools'}
      onpointerdown={event => event.preventDefault()} onclick={ontoggletools}>
      <TextCursorInput size={14} strokeWidth={1.75} /><span class="full-label">Document tools</span><span class="short-label">Tools</span>
      {#if toolsOpen}<ChevronDown size={12} />{:else}<ChevronUp size={12} />{/if}
    </button>
  {/if}
  {#if docs}{@render exportMenu?.()}{/if}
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
          title={voiceTitle} aria-label={voiceTitle}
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
          aria-label={description} title={description} disabled={locked || editor.pagesView}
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
  .document-view {
    flex: none; min-inline-size: 96px; min-block-size: 24px; padding-block: 2px; padding-inline: 8px 26px;
    font: inherit; font-weight: 500; color: var(--ink); background-color: var(--pill);
    border: 1px solid var(--line); border-radius: var(--r-control);
  }
  @container status (max-width: 465px) {
    .studio-status.docs .direction-pill { display: none; }
  }
  /* Reserve both document actions. Extra plugin controls scroll between them. */
  .studio-status.docs :is(.counts, .status-slot.left) { flex: 1 1 0; }
  .studio-status.docs .status-slot.right { flex: none; }
  .studio-status.docs .status-meta {
    overflow-x: auto;
    scrollbar-width: none;
  }

  .studio-status :global(button.export-trigger) {
    flex: none;
    gap: 4px;
    min-block-size: 23px;
    padding: 0 8px;
    border-radius: var(--r-chip);
    color: var(--ink);
    background: var(--pill);
    box-shadow: inset 0 0 0 1px var(--field-line);
    font-size: var(--fs-12);
    font-weight: 600;
  }
  .studio-status :global(button.export-trigger:is(:hover:enabled, [aria-expanded="true"])) {
    background: var(--pressed);
  }
  .tools-toggle {
    flex: none;
    gap: 5px;
    color: var(--muted);
    min-block-size: 22px;
    padding: 0 6px;
    margin-inline-start: -6px;
    font-size: var(--fs-12);
    border-radius: var(--r-chip);
  }
  .tools-toggle .short-label { display: none; }
  .tools-toggle[aria-expanded="true"] { color: var(--accent); background: var(--selection); }
  #document-tools {
    display: flex;
    flex: none;
    align-items: center;
    flex-wrap: wrap;
    gap: 3px 8px;
    padding: 5px 9px;
    background: var(--chrome);
    border-block-start: 1px solid var(--line);
    container: tools / inline-size;
  }
  #document-tools :global(.document-formats), .document-actions {
    display: flex;
    align-items: center;
    gap: 1px;
    flex-wrap: wrap;
  }
  .document-actions { margin-inline-start: auto; }
  #document-tools :global(.document-formats > button), .document-actions :global(> button) {
    min-block-size: 27px;
    min-inline-size: 27px;
    padding: 0 5px;
    color: var(--muted);
    border-radius: var(--r-chip);
    font-size: var(--fs-12);
  }
  #document-tools :global(.document-formats > button), .document-actions :global(> button.icon) { inline-size: 27px; }
  #document-tools :global(.document-formats > button:nth-child(7)),
  #document-tools :global(.document-formats > button:last-child),
  .document-actions :global(> button:nth-child(3)),
  .document-actions :global(> button:nth-child(5)) { margin-inline-start: 6px; }
  #document-tools :global(button[aria-pressed="true"]) { color: var(--accent); background: var(--selection); }
  #document-tools :global(button:hover:enabled) { color: var(--ink); }
  @container tools (max-width: 620px) {
    .document-actions { margin-inline: auto; }
    #document-tools :global(.document-formats) { justify-content: center; flex: 1 0 100%; }
  }
  @container tools (max-width: 380px) {
    #document-tools :global(.document-formats > button) { inline-size: 24px; min-inline-size: 24px; padding: 0; }
  }
  @container tools (max-width: 336px) {
    #document-tools :global(.document-formats) { display: grid; grid-template-columns: repeat(7, 27px); }
    #document-tools :global(.document-formats > button:nth-child(7)),
    #document-tools :global(.document-formats > button:last-child) { margin-inline-start: 0; }
  }
  @container status (max-width: 840px) {
    .tools-toggle ~ .counts .reading-time { display: none; }
  }
  @container status (max-width: 730px) {
    .tools-toggle ~ .counts .characters { display: none; }
  }
  @container status (max-width: 620px) {
    .tools-toggle .full-label { display: none; }
    .tools-toggle .short-label { display: inline; }
    .tools-toggle :global(svg:first-child) { display: none; }
  }
  @container status (max-width: 500px) {
    .tools-toggle ~ .counts,
    .studio-status.docs .plugin-stats,
    .studio-status.docs .status-slot:has(> .plugin-stats:only-child),
    .studio-status.docs button.status-item:has(:global(svg)) span,
    .docs .status-meta .voice-trigger span { display: none; }
  }
  @container status (max-width: 380px) {
    .tools-toggle .short-label { display: none; }
    .tools-toggle :global(svg:first-child) { display: block; }
  }
  @container status (max-width: 350px) {
    .studio-status :global(button.export-trigger svg) { display: none; }
    .studio-status :global(button.export-trigger) { padding-inline: 5px; }
    .direction-pill .direction-option { min-inline-size: 28px; padding-inline: 3px; }
    .tools-toggle { gap: 1px; padding-inline: 2px; }
    .tools-toggle :global(svg:last-child) { display: none; }
    .docs .voice-trigger { padding-inline: 3px; }
    .studio-status.docs .status-meta { gap: 2px; }
    .studio-status.docs button.status-item { padding-inline: 2px; }
  }
  @media print {
    #document-tools, .tools-toggle, .studio-status :global(.export-trigger) { display: none; }
  }

  .voice-split {
    display: inline-flex;
    flex: none;
    align-items: center;
    border-radius: var(--r-chip);
    background: transparent;
  }
  .voice-split.active {
    background: var(--selection);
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
