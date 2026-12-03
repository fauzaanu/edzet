<script lang="ts">
  import { Camera, Eye, RotateCcw } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { t, uiLanguage } from '../i18n.svelte'
  import { errorMessage } from '../api/errors'
  import type { Revision } from '../api/workspace'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { onpreview }: { onpreview?: (revision: Revision) => void } = $props()

  let label = $state('')
  let busy = $state(false)
  let error = $state('')
  let status = $state('')
  let loading = $state(true)
  let revisions = $derived([...editor.revisions].reverse())

  onMount(() => {
    void editor.listRevisions().catch(cause => { error = errorMessage(cause) }).finally(() => { loading = false })
  })

  async function run(operation: () => Promise<boolean>, success: 'snapshotSaved' | 'revisionRestored') {
    if (busy || editor.locked || studio.switching) return
    busy = true
    error = status = ''
    try {
      if (await operation()) status = t(success)
      else error = editor.error || t('resolveFirst')
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault()
    void run(async () => {
      if (!await editor.snapshot(label.trim())) return false
      label = ''
      return true
    }, 'snapshotSaved')
  }
</script>

<form class="snapshot-form" onsubmit={save}>
  <button class="ghost popover-row" type="submit" aria-disabled={busy || editor.locked}>
    <Camera size={16} strokeWidth={1.75} />{t('saveSnapshot')}
  </button>
  <input class="snapshot-name" lang="dv" dir="auto" aria-label={t('snapshotName')}
    placeholder={t('snapshotNameOptional')} bind:value={label} />
</form>
<hr class="popover-divider" />
{#if status}<p class="popover-note" role="status">{status}</p>{/if}
{#if error}<p class="popover-note error" role="alert">{error}</p>{/if}
{#if loading}
  <p class="popover-note" role="status">{t('loadingHistory')}</p>
{:else if !revisions.length && !error}
  <p class="popover-note">{t('noRevisions')}</p>
{:else}
  <ul class="revisions" aria-label={t('revisions')}>
    {#each revisions as item (item.id)}
      {@const name = item.label || t('version') + ' ' + item.version}
      {@const date = new Date(item.createdAt).toLocaleString(uiLanguage)}
      <li>
        <span class="revision-info"><bdi>{name}</bdi><small>{date}</small></span>
        <span class="revision-actions">
          {#if onpreview}
            <button type="button" class="ghost icon" disabled={busy}
              title="Preview snapshot" aria-label={'Preview · ' + name + ' · ' + date}
              onclick={() => onpreview(item)}>
              <Eye size={14} strokeWidth={1.75} />
            </button>
          {/if}
          <button type="button" class="ghost" aria-disabled={busy || editor.locked}
            title={t('restore')} aria-label={t('restore') + ' · ' + name + ' · ' + date}
            onclick={() => void run(() => editor.restore(item.id), 'revisionRestored')}>
            <RotateCcw size={14} strokeWidth={1.75} />{t('restore')}
          </button>
        </span>
      </li>
    {/each}
  </ul>
{/if}

<style>
  .snapshot-name { min-block-size: 28px; margin: 3px 5px; border: 1px solid var(--field-line); background: var(--paper); font-size: .875rem; }
  .snapshot-form { display: grid; }
  .revisions { display: grid; margin: 0; padding: 0; list-style: none; }
  .revisions li { display: flex; align-items: center; gap: 6px; padding: 4px 5px; }
  .revisions li + li { border-block-start: 1px solid var(--line); }
  .revision-info { min-inline-size: 0; display: grid; flex: 1; overflow-wrap: anywhere; }
  .revision-info small { color: var(--muted); }
  .revision-actions { display: flex; align-items: center; gap: 2px; flex: none; }
  .revisions button { padding-inline: 5px; font-size: .875rem; }
  .revisions button.icon { inline-size: 28px; padding: 0; }
</style>
