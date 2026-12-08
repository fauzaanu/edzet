<script lang="ts">
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureDocument } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { plugins, type StatusItemEntry } from '../plugins/runtime.svelte'
  import { resolvePluginIcon } from '../plugins/icons'

  let { onreview }: { onreview: () => void } = $props()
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

  const items = $derived(plugins.statusItems.filter(item => plugins.isVisible(item)))
  const leftItems = $derived(items.filter(item => item.align === 'left'))
  const rightItems = $derived(items.filter(item => item.align !== 'left'))
  // Reading Stats shows the counts itself while it is on, so they never appear twice.
  const pluginCounts = $derived(items.some(item => item.pluginId === 'reading-stats'))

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
    <span class="status-item" title={item.tooltip || undefined}>
      {#if Icon}<Icon size={12} strokeWidth={1.75} aria-hidden="true" />{/if}<span dir="auto">{item.text}</span>
    </span>
  {/if}
{/snippet}

<footer class="studio-status">
  {#if !pluginCounts}
  <span class="counts" title={countsTitle}>
    <span>{number.format(stats.words)} {t(stats.words === 1 ? 'word' : 'words')}</span>
    <span class="sep" aria-hidden="true">·</span>
    <span>{number.format(stats.characters)} {t('charsShort')}</span>
    {#if stats.readingMinutes}
      <span class="sep" aria-hidden="true">·</span>
      <span>{stats.readingMinutes} {t('minShort')}</span>
    {/if}
  </span>
  {/if}
  {#if leftItems.length}
    <span class="status-slot left">{#each leftItems as item (item.key)}{@render statusItem(item)}{/each}</span>
  {/if}
  {#if editor.conflict || editor.error}
    <span class="status-alert">
      <span role="status" title={editor.conflict ? t('conflictNotice') : editor.error}>{editor.conflict ? t('conflictNotice') : editor.error}</span>
      {#if editor.conflict}<button class="danger" onclick={onreview} title={t('resolveConflict')}>{t('review')}</button>
      {:else if editor.error && editor.dirty}<button class="danger" onclick={() => void editor.flush()}>{t('retry')}</button>{/if}
    </span>
  {/if}
  <div class="status-meta">
    {#if rightItems.length}
      <span class="status-slot right">{#each rightItems as item (item.key)}{@render statusItem(item)}{/each}</span>
    {/if}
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
  </div>
</footer>
