<script lang="ts">
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureDocument } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { plugins, type StatusItemEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'
  import type { StudioMode } from '../plugins/editorBridge'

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

{#if docs || items.length}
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
