<script lang="ts">
  import { t } from '../i18n.svelte'
  import type { DocumentSnapshot } from '../api/workspace'
  let { snapshot }: { snapshot: Pick<DocumentSnapshot, 'title' | 'body'> } = $props()
</script>

<div class="snapshot">
  <h3 dir="auto">{snapshot.title || t('untitled')}</h3>
  <p class="text-preview" dir="auto">{snapshot.body}</p>
</div>
