<script lang="ts">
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
    <span role="status">{editor.conflict ? 'ރައްކާކުރެވިފައިވާ ލިޔުން ބަދަލުވެއްޖެ. ޑްރާފްޓް ރައްކާތެރިކުރެވިފައި.' : editor.error}</span>
  {/if}
  {#if editor.conflict}<button onclick={onreview} title="ރައްކާކުރެވިފައިވާ ލިޔުން މުރާޖަޢާކޮށް ތަފާތު ހައްލުކުރޭ">މުރާޖަޢާ</button>
  {:else if editor.error && editor.dirty}<button onclick={() => void editor.flush()}>އަލުން</button>{/if}
  <span class="counts">
    {wordCount} ލަފުޒު · {characterCount} އަކުރު
  </span>
</footer>
