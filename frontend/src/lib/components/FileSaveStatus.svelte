<script lang="ts">
  import { Check, CircleAlert, LoaderCircle, PencilLine } from '@lucide/svelte'
  import { t } from '../i18n.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { editor } from '../stores/editor.svelte'
  import { sheetStatus } from '../stores/sheetStatus.svelte'

  let { browser, sheet, onreview, fileId, savedAt, age, errorsOnly = false }: {
    fileId?: string
    savedAt?: string
    age?: string
    browser: boolean
    sheet: boolean
    onreview: () => void
    errorsOnly?: boolean
  } = $props()

  const browserId = $derived(fileId ?? browserStore.activeFile?.id ?? '')
  const currentBrowser = $derived(browserId === browserStore.activeFile?.id)
  const persisted = { conflict: false, error: '', saving: false, dirty: false }
  const save = $derived(browser ? {
    conflict: false, error: browserStore.fileErrors[browserId] ?? '',
    saving: (currentBrowser && browserStore.fileSaving) || !!browserStore.pendingVisits[browserId],
    dirty: currentBrowser && browserStore.saveDirty,
  } : sheet ? (!fileId || fileId === sheetStatus.documentId ? sheetStatus : persisted)
    : !fileId || fileId === editor.draft?.document.id ? editor : persisted)
  const failed = $derived(save.conflict || !!save.error)
  const label = $derived(failed ? t('notSaved') : save.saving ? t('saving') : save.dirty ? t('unsaved') : t('saved'))
  const problem = $derived(save.conflict ? (sheet ? 'This spreadsheet changed elsewhere. Choose a version in the grid.' : t('resolveConflict'))
    : save.error || t('saveError'))

  function resolveSave() {
    if (browser) void browserStore.saveActiveFileNow()
    else if (sheet) {
      if (!sheetStatus.conflict) sheetStatus.retry?.()
    } else if (editor.conflict) onreview()
    else void editor.flush()
  }
</script>

{#if failed && ((browser && !currentBrowser) || (sheet && save.conflict))}
  <span class="save-status error" title={problem}><CircleAlert size={13} />{label}</span>
{:else if failed}
  <button type="button" class="save-failed" title={problem} aria-label={label + ' · ' + problem}
    onclick={resolveSave}><CircleAlert size={13} strokeWidth={2} /><span class="save-text">{label}</span></button>
{:else if !errorsOnly}
  <span class="save-status" class:pending={save.saving || save.dirty} class:saving={save.saving} title={label} role={fileId ? undefined : 'status'}>
    {#if save.saving}
      <LoaderCircle size={13} strokeWidth={2} aria-hidden="true" />
    {:else if save.dirty}
      <PencilLine size={13} strokeWidth={1.75} aria-hidden="true" />
    {:else}
      <Check size={13} strokeWidth={2.25} aria-hidden="true" />
    {/if}
    <span class="save-text">{label}</span>
    {#if !save.dirty && !save.saving && savedAt && age}
      <time datetime={savedAt} title={new Date(savedAt).toLocaleString()}>{age}</time>
    {/if}
  </span>
{/if}
