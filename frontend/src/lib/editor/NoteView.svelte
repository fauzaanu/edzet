<script lang="ts">
  import { t } from '../i18n.svelte'
  import ThaanaEditor from './ThaanaEditor.svelte'
  import { editor } from '../stores/editor.svelte'

  let { label }: { label?: string } = $props()
</script>

{#if editor.draft}
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })} label={label ?? t('note')} />
{/if}
