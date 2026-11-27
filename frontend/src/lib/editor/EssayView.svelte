<script lang="ts">
  import { t } from '../i18n.svelte'
  import { DocumentKind } from '../api/workspace'
  import ThaanaEditor from './ThaanaEditor.svelte'
  import { editor } from '../stores/editor.svelte'
</script>

{#if editor.draft}
  <ThaanaEditor value={editor.draft.document.body} oninput={body => editor.editDocument({ body })}
    label={editor.draft.document.kind === DocumentKind.DocumentArticle ? t('article') : t('essay')} />
{/if}
