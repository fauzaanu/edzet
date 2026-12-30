<script lang="ts">
  import { Button } from '../ui'
  // The blank workspace canvas of a mode with nothing in it yet: one line and
  // one primary action, inside the same shell as an open item. Nothing is
  // created until the writer asks.
  import { FileText, Folder, FolderOpen, LayoutTemplate, Plus, Presentation, Sheet, VectorSquare, PenTool } from '@lucide/svelte'
  import { createItem, type ItemType } from '../api/createItem'
  import { errorMessage } from '../api/errors'
  import { t } from '../i18n.svelte'
  import { newItemLabels, type CoreWorkspaceMode } from '../modeOpen'
  import { editor } from '../stores/editor.svelte'
  import { studio } from '../stores/workspace.svelte'

  let { mode, oncreated, ontemplates }: { mode: CoreWorkspaceMode; oncreated?: () => void; ontemplates?: () => void } = $props()

  const types: Record<CoreWorkspaceMode, ItemType> = { documents: 'document', presentations: 'presentation', spreadsheets: 'spreadsheet', canvases: 'canvas', designs: 'design' }
  const icons = { documents: FileText, presentations: Presentation, spreadsheets: Sheet, canvases: VectorSquare, designs: PenTool }
  const Icon = $derived(studio.project ? icons[mode] : Folder)
  const notes: Record<CoreWorkspaceMode, string> = {
    documents: 'No documents in this folder yet.',
    presentations: 'No presentations in this folder yet.',
    spreadsheets: 'No spreadsheets in this folder yet.',
    designs: 'No designs in this folder yet.',
    canvases: 'No canvases in this folder yet.',
  }
  let busy = $state(false)
  let error = $state('')

  async function create() {
    const projectId = studio.projectId
    if (!projectId || busy || studio.switching) return
    busy = true
    error = ''
    try {
      if (!await editor.flush()) {
        error = editor.error || t('resolveFirst')
        return
      }
      const created = await createItem(types[mode], projectId, null,
        studio.documents.filter(item => item.folderId === null), t('untitled'))
      await studio.refresh()
      if (studio.projectId !== projectId) return
      await studio.selectDocument(created.id)
      if (editor.draft?.document.id === created.id) oncreated?.()
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#snippet createButton()}
  <Button variant="primary" size="lg" disabled={busy || studio.switching} onclick={() => void create()}>
    <Plus size={16} strokeWidth={1.9} aria-hidden="true" />{newItemLabels[mode]}
  </Button>
{/snippet}

<section class="empty-canvas" aria-label={studio.project ? notes[mode] : 'No folder open'} data-import-zone={mode === 'documents' ? '' : undefined}>
  <span class="empty-icon" aria-hidden="true"><Icon size={24} strokeWidth={1.5} /></span>
  {#if studio.project}
    <p class="empty-note">{notes[mode]}</p>
    {#if mode === 'documents' && ontemplates}
      <div class="empty-actions">
        {@render createButton()}
        <Button size="lg" disabled={busy || studio.switching} onclick={ontemplates}>
          <LayoutTemplate size={15} strokeWidth={1.75} aria-hidden="true" />From template
        </Button>
      </div>
    {:else}
      {@render createButton()}
    {/if}
  {:else}
    <p class="empty-note">No folder open.</p>
    <Button variant="primary" size="lg" disabled={studio.switching} onclick={() => void studio.openFolder()}>
      <FolderOpen size={16} strokeWidth={1.75} aria-hidden="true" />Open folder
    </Button>
  {/if}
  {#if error}<p class="error" role="alert" dir="auto">{error}</p>{/if}
</section>

<style>
  .empty-canvas {
    flex: 1;
    display: grid;
    place-content: center;
    justify-items: center;
    gap: 14px;
    min-block-size: min-content;
    padding: 24px;
    text-align: center;
  }
  .empty-icon {
    display: grid;
    place-items: center;
    inline-size: 48px;
    block-size: 48px;
    border-radius: var(--r-card);
    background: var(--chrome);
    color: var(--muted);
    box-shadow: var(--raise-1);
  }
  .empty-note { margin: 0; color: var(--ink); font-size: var(--fs-15); font-weight: 500; }
  .empty-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }
  .empty-canvas :global(.primary), .empty-canvas :global(.secondary) { gap: 6px; font-size: var(--fs-13); font-weight: 600; }
  .empty-canvas :global(.secondary) { background: var(--chrome); box-shadow: var(--raise-1); }
  .empty-canvas :global(.secondary:hover:not(:disabled)) { background: var(--hover); }
  .empty-canvas :global(.secondary:active:not(:disabled)) { background: var(--pressed); }
  .error { max-inline-size: 28rem; font-size: var(--fs-13); overflow-wrap: anywhere; }
</style>
