<script lang="ts">
  import ThaanaEditor from './ThaanaEditor.svelte'
  import { editor } from '../stores/editor.svelte'
</script>

{#if editor.draft}
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label="Note" />
{/if}
