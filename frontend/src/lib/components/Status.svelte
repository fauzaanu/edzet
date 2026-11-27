<script lang="ts">
  import { editor } from '../stores/editor.svelte'
  import { settings } from '../stores/settings.svelte'
  let { onreview }: { onreview: () => void } = $props()
  const words = new Intl.Segmenter('dv', { granularity: 'word' })
  const graphemes = new Intl.Segmenter('dv', { granularity: 'grapheme' })
  let text = $derived(editor.section?.body ?? editor.draft?.document.body ?? '')
  let wordCount = $derived([...words.segment(text)].filter(word => word.isWordLike).length)
  let characterCount = $derived([...graphemes.segment(text)].length)
</script>

<footer class="studio-status">
  <span role="status">
    {#if editor.conflict}Saved document changed. Draft retained.
    {:else if editor.error}{editor.error}
    {:else if editor.saving}Saving…
    {:else if editor.dirty}Unsaved
    {:else}Saved{/if}
  </span>
  {#if editor.conflict}<button onclick={onreview} title="Review saved version and resolve conflict">Review</button>
  {:else if editor.error && editor.dirty}<button onclick={() => void editor.flush()}>Retry</button>{/if}
  <span class="counts">
    {wordCount} {wordCount === 1 ? 'word' : 'words'} · {characterCount} {characterCount === 1 ? 'character' : 'characters'}
  </span>
  {#if settings.preferences.phoneticTyping}<span lang="dv" title="Latin-to-Thaana typing is on">ތާނަ</span>{/if}
</footer>
