<script lang="ts">
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { measureDocument } from '../editor/stats'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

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

<footer class="studio-status">
  <span class="counts" title={countsTitle}>
    <span>{number.format(stats.words)} {t(stats.words === 1 ? 'word' : 'words')}</span>
    <span class="sep" aria-hidden="true">·</span>
    <span>{number.format(stats.characters)} {t('charsShort')}</span>
    {#if stats.readingMinutes}
      <span class="sep" aria-hidden="true">·</span>
      <span>{stats.readingMinutes} {t('minShort')}</span>
    {/if}
  </span>
  {#if editor.conflict || editor.error}
    <span class="status-alert">
      <span role="status" title={editor.conflict ? t('conflictNotice') : editor.error}>{editor.conflict ? t('conflictNotice') : editor.error}</span>
      {#if editor.conflict}<button class="danger" onclick={onreview} title={t('resolveConflict')}>{t('review')}</button>
      {:else if editor.error && editor.dirty}<button class="danger" onclick={() => void editor.flush()}>{t('retry')}</button>{/if}
    </span>
  {/if}
  <div class="status-meta">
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
