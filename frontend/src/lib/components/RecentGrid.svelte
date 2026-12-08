<script lang="ts" generics="T extends { id: string; title: string; version: number; updatedAt: string; folderId?: string | null }">
  import type { Component, Snippet } from 'svelte'
  import { FileText, Trash2 } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { writing } from '../api/writing'
  import { edited, editedTitle } from '../edited'
  import { t } from '../i18n.svelte'
  import { contextMenu } from '../stores/contextMenu.svelte'
  import { studio } from '../stores/workspace.svelte'
  import Modal from './Modal.svelte'

  /**
   * The recent cards of a Home page: a framed preview, the title, then folder,
   * detail and when it was edited. Right-click offers Open and Delete; Delete
   * asks first. Documents, presentations and spreadsheets all use it.
   */
  let { items, columns, now, thumbnail, detail, icon = FileText, untitled = t('untitled'), empty = '', onopen }: {
    items: T[]
    /** Cards per row. */
    columns: number
    /** The current time, so "Edited 5 min ago" stays current. */
    now: number
    /** The framed preview; use a `PaperThumbnail` so every mode lifts the same way. */
    thumbnail: Snippet<[T]>
    /** A short fact shown before the time, such as "12 slides". */
    detail?: (item: T) => string
    /** Icon of the Open menu entry. */
    icon?: Component<{ size?: number; strokeWidth?: number }>
    untitled?: string
    /** Shown instead of the grid when there is nothing yet. */
    empty?: string
    onopen: (item: T) => void
  } = $props()

  const folderNames = $derived(new Map(studio.folders.map(folder => [folder.id, folder.name])))
  let deleting = $state<T | null>(null)
  let busy = $state(false)
  let deleteError = $state('')

  function cardMenu(event: MouseEvent, item: T) {
    contextMenu.open(event, [
      { label: 'Open', icon, disabled: studio.switching, run: () => onopen(item) },
      'divider',
      { label: t('delete'), icon: Trash2, danger: true, run: () => { deleteError = ''; deleting = item } },
    ])
  }

  async function confirmDelete() {
    const item = deleting
    if (!item || busy) return
    busy = true
    deleteError = ''
    try {
      await writing.DeleteDocument(item.id, item.version)
      await studio.refresh()
      deleting = null
    } catch (cause) {
      deleteError = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#if deleting}
  <Modal title={t('deleteItem')} onclose={() => { if (!busy) deleting = null }}>
    <p><bdi>{deleting.title || untitled}</bdi> · {t('confirmDelete')}</p>
    <div class="toolbar">
      <button disabled={busy} onclick={() => { deleting = null }}>{t('cancel')}</button>
      <button class="danger" disabled={busy} onclick={() => void confirmDelete()}><Trash2 size={15} strokeWidth={1.75} /> {t('delete')}</button>
    </div>
    {#if deleteError}<p role="alert" class="error">{deleteError}</p>{/if}
  </Modal>
{/if}

{#if items.length}
  <div class="recent-grid" style:--columns={columns}>
    {#each items as item (item.id)}
      {@const folder = item.folderId ? folderNames.get(item.folderId) : ''}
      {@const fact = detail?.(item) ?? ''}
      {@const when = edited(item.updatedAt, now)}
      <button type="button" class="doc-card" disabled={studio.switching} title={editedTitle(item.updatedAt)}
        onclick={() => onopen(item)} oncontextmenu={event => cardMenu(event, item)}>
        {@render thumbnail(item)}
        <span class="doc-text">
          <bdi class="doc-title" dir="auto">{item.title || untitled}</bdi>
          <span class="doc-meta">
            {#if folder}<bdi dir="auto">{folder}</bdi><span class="sep" aria-hidden="true">·</span>{/if}
            {#if fact}<span class="fact">{fact}</span><span class="sep" aria-hidden="true">·</span>{/if}
            {#if when}<time datetime={item.updatedAt}>{when}</time>{/if}
          </span>
        </span>
      </button>
    {/each}
  </div>
{:else if empty}
  <p class="empty">{empty}</p>
{/if}

<style>
  /* Recent work: real miniature pages, slides and sheets. */
  .recent-grid { display: grid; grid-template-columns: repeat(var(--columns, 3), minmax(0, 1fr)); gap: 24px 20px; }
  .doc-card {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    inline-size: 100%;
    gap: 12px;
    justify-items: stretch;
    align-content: start;
    min-block-size: 0;
    min-inline-size: 0;
    padding: 0;
    border: 0;
    border-radius: 0;
    background: transparent;
    white-space: normal;
    text-align: start;
    font-weight: 400;
  }
  .doc-card:hover:not(:disabled), .doc-card:active:not(:disabled) { background: transparent; }
  .doc-card:hover:not(:disabled) :global(.paper-thumbnail) { transform: translateY(-2px); box-shadow: var(--raise-popover); }
  .doc-card:focus-visible { outline: none; }
  .doc-card:focus-visible :global(.paper-thumbnail) { outline: 2px solid var(--focus-ring); outline-offset: 3px; }
  .doc-card:disabled { color: inherit; }
  .doc-card:disabled :global(.paper-thumbnail) { opacity: .7; }
  .doc-text { display: grid; gap: 2px; min-inline-size: 0; padding-inline: 2px; }
  .doc-title {
    display: block;
    overflow: hidden;
    color: var(--ink);
    font-size: 14px;
    font-weight: 600;
    line-height: 1.35;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .doc-meta {
    display: flex;
    align-items: baseline;
    gap: 5px;
    min-inline-size: 0;
    overflow: hidden;
    color: var(--quiet);
    font-size: var(--fs-12);
    line-height: 1.35;
    white-space: nowrap;
  }
  .doc-meta bdi { overflow: hidden; text-overflow: ellipsis; min-inline-size: 0; }
  .doc-meta .fact, .doc-meta time { flex: none; font-variant-numeric: tabular-nums; }
  .empty { margin: 0; color: var(--muted); font-size: var(--fs-13); line-height: 1.5; }
</style>
