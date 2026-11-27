<script lang="ts">
  import { t } from '../i18n.svelte'
  import { onMount } from 'svelte'
  import { errorMessage } from '../api/errors'
  import { studio } from '../stores/workspace.svelte'
  import type { Draft } from '../api/writing'
  import SnapshotPreview from '../components/SnapshotPreview.svelte'
  import { editor } from '../stores/editor.svelte'

  let { ondone }: { ondone: () => void } = $props()
  let remote = $state.raw<Draft | null>(null)
  let loading = $state(true)
  let missing = $state(false)
  let error = $state('')
  let confirm = $state(false)
  let local = $derived(editor.draft)
  const preview = ({ document, ...details }: Draft) => ({ ...document, ...details })

  async function review() {
    loading = true
    missing = false
    error = ''
    try {
      remote = await editor.review()
      missing = !remote
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      loading = false
    }
  }

  onMount(() => { void review() })

  function resolve(keep: boolean) {
    try {
      editor.resolve(remote, keep)
      ondone()
      void studio.refresh()
    } catch (cause) {
      error = errorMessage(cause)
    }
  }
</script>

{#if loading}<p role="status">{t('loadingSaved')}</p>{/if}
{#if remote || missing}
  {#if missing}<p>{t('missingSaved')}</p>
  {:else}<p>{t('conflictInstructions')}</p>{/if}
  <div class="two-columns conflict-preview">
    {#if local}<section><h3>{t('yourDraft')}</h3><SnapshotPreview snapshot={preview(local)} /></section>{/if}
    {#if remote}<section><h3>{t('savedVersion')} {remote.document.version}</h3><SnapshotPreview snapshot={preview(remote)} /></section>{/if}
  </div>
  <div class="toolbar">
    {#if remote}<button class="primary" onclick={() => resolve(true)}>{t('keepChanges')}</button>{/if}
    {#if confirm}
      <span>{t('discardPrompt')}</span>
      <button class="danger" onclick={() => resolve(false)}>{t('discardDraft')}</button>
    {:else}
      <button onclick={() => { confirm = true }}>{missing ? t('closeDraft') : t('reload')}</button>
    {/if}
  </div>
{:else if !loading}<button onclick={() => void review()}>{t('retry')}</button>{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
