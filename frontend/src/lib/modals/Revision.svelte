<script lang="ts">
  import { i18n, t } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import { onMount } from 'svelte'
  import type { Revision } from '../api/workspace'
  import SnapshotPreview from '../components/SnapshotPreview.svelte'
  import { editor } from '../stores/editor.svelte'

  let selected = $state<Revision | null>(null)
  let label = $state('')
  let confirm = $state(false)
  let busy = $state(false)
  let error = $state('')
  let loading = $state(true)

  onMount(() => { void editor.listRevisions().catch(cause => { error = errorMessage(cause) }).finally(() => { loading = false }) })

  async function run(operation: () => Promise<void>) {
    busy = true
    error = ''
    try {
      await operation()
      if (editor.error || editor.conflict) error = editor.error || t('resolveFirst')
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

<form class="toolbar snapshot-form" onsubmit={event => {
  event.preventDefault()
  void run(async () => {
    await editor.snapshot(label.trim())
    if (!editor.error && !editor.conflict) label = ''
  })
}}>
  <label>{t('snapshotName')} <input lang="dv" dir="auto" required bind:value={label} /></label>
  <button class="primary" disabled={busy || !label.trim()}>{t('snapshot')}</button>
</form>
{#if loading}<p role="status">{t('loadingHistory')}</p>
{:else if !editor.revisions.length}<p>{t('noRevisions')}</p>
{:else}
  <div class="library-layout">
    <nav class="library-list" aria-label={t('revisions')}>
      {#each editor.revisions as item (item.id)}
        <button aria-pressed={selected?.id === item.id} disabled={busy} onclick={() => { selected = item; confirm = false }}>
          <bdi>{item.label || t('version') + " " + item.version}</bdi>
          <small>{new Date(item.createdAt).toLocaleString(i18n.language)}</small>
        </button>
      {/each}
    </nav>
    {#if selected}
      {@const revision = selected}
      <div>
        <SnapshotPreview snapshot={revision.snapshot} />
        {#if confirm}
          <p>{t('confirmRestore')}</p>
          <div class="toolbar">
            <button disabled={busy} onclick={() => { confirm = false }}>{t('cancel')}</button>
            <button class="primary" disabled={busy} onclick={() => void run(async () => {
              if (await editor.restore(revision.id)) confirm = false
            })}>{t('restore')}</button>
          </div>
        {:else}
          <button disabled={busy} onclick={() => { confirm = true }}>{t('restore')}</button>
        {/if}
      </div>
    {/if}
  </div>
{/if}
{#if error}<p role="alert" class="error">{error}</p>{/if}
