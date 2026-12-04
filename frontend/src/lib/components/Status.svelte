<script lang="ts">
  import { t } from '../i18n.svelte'
  import { DocumentDirection as ModelDirection } from '../api/workspace'
  import { normalizeDocumentDirection, resolveDocumentDirection, type DocumentDirection } from '../editor/direction'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { onreview }: { onreview: () => void } = $props()
  const words = new Intl.Segmenter('dv', { granularity: 'word' })
  const graphemes = new Intl.Segmenter('dv', { granularity: 'grapheme' })
  let text = $derived(editor.draft?.document.body ?? '')
  let title = $derived(editor.draft?.document.title ?? '')
  let currentDirection = $derived(normalizeDocumentDirection(editor.draft?.document.direction))
  let resolvedDirection = $derived(resolveDocumentDirection(currentDirection, text, title))
  let wordCount = $derived([...words.segment(text)].filter(word => word.isWordLike).length)
  let characterCount = $derived([...graphemes.segment(text)].length)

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
  {#if editor.conflict || editor.error}
    <span role="status">{editor.conflict ? t('conflictNotice') : editor.error}</span>
  {/if}
  {#if editor.conflict}<button onclick={onreview} title={t('resolveConflict')}>{t('review')}</button>
  {:else if editor.error && editor.dirty}<button onclick={() => void editor.flush()}>{t('retry')}</button>{/if}
  <div class="status-meta">
    <span class="counts">
      {wordCount} {t(wordCount === 1 ? 'word' : 'words')} · {characterCount} {t(characterCount === 1 ? 'character' : 'characters')}
    </span>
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
