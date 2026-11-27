<script lang="ts">
  import { t } from '../i18n.svelte'
  import { editor } from '../stores/editor.svelte'
  let { onreview }: { onreview: () => void } = $props()
  const words = new Intl.Segmenter('dv', { granularity: 'word' })
  const graphemes = new Intl.Segmenter('dv', { granularity: 'grapheme' })
  let text = $derived(editor.section?.body ?? editor.draft?.document.body ?? '')
  let wordCount = $derived([...words.segment(text)].filter(word => word.isWordLike).length)
  let characterCount = $derived([...graphemes.segment(text)].length)
</script>

<footer class="studio-status">
  {#if editor.conflict || editor.error}
    <span role="status">{editor.conflict ? t('conflictNotice') : editor.error}</span>
  {/if}
  {#if editor.conflict}<button onclick={onreview} title={t('resolveConflict')}>{t('review')}</button>
  {:else if editor.error && editor.dirty}<button onclick={() => void editor.flush()}>{t('retry')}</button>{/if}
  <span class="counts">
    {wordCount} {t(wordCount === 1 ? 'word' : 'words')} · {characterCount} {t(characterCount === 1 ? 'character' : 'characters')}
  </span>
</footer>
