<script lang="ts">
  import { untrack } from 'svelte'
  import { Check, ExternalLink, Loader, Plus, VectorSquare, X } from '@lucide/svelte'
  import { errorMessage } from '../api/errors'
  import { DocumentKind } from '../api/workspace'
  import { browserFeature } from '../browser/feature.svelte'
  import Modal from '../components/Modal.svelte'
  import { browserStore } from '../stores/browser.svelte'
  import { studio } from '../stores/workspace.svelte'
  import { sendToCanvas } from './sendToCanvas.svelte'

  interface Props {
    onopencanvas: (canvasId: string, objectId?: string) => void
  }

  let { onopencanvas }: Props = $props()

  let selectedCanvasId = $state('')
  let createNew = $state(false)
  let newBoardTitle = $state('')
  let busy = $state(false)
  let error = $state('')

  const canvases = $derived(
    studio.documents
      .filter(d => d.kind === DocumentKind.DocumentCanvas)
      .sort((a, b) => (b.updatedAt || '').localeCompare(a.updatedAt || '')),
  )

  $effect(() => {
    if (!sendToCanvas.toast || !browserFeature.enabled) return
    return untrack(() => browserStore.pushOverlay())
  })

  $effect(() => {
    if (!sendToCanvas.openModal) return
    error = ''
    busy = false
    const def = sendToCanvas.defaultCanvasId()
    if (def) {
      selectedCanvasId = def
      createNew = false
    } else {
      selectedCanvasId = ''
      createNew = true
    }
    newBoardTitle = sendToCanvas.pendingFrameTitle
      ? `${sendToCanvas.pendingFrameTitle} Board`
      : 'Canvas Board'
  })

  async function confirmSend() {
    if (busy) return
    busy = true
    error = ''
    try {
      if (createNew || !selectedCanvasId) {
        await sendToCanvas.createAndSend(newBoardTitle)
      } else {
        await sendToCanvas.sendToExisting(selectedCanvasId)
      }
    } catch (cause) {
      error = errorMessage(cause)
    } finally {
      busy = false
    }
  }
</script>

{#if sendToCanvas.openModal}
  <Modal
    title="Add to Canvas"
    onclose={() => sendToCanvas.close()}
  >
    <div class="send-body" dir="ltr">
      <p class="send-summary">
        {#if sendToCanvas.pendingItems.length === 1}
          Place <strong>{sendToCanvas.pendingItems[0].title}</strong> onto a canvas board.
        {:else}
          Place <strong>{sendToCanvas.pendingItems.length} items</strong>
          {#if sendToCanvas.pendingFrameTitle}
            grouped in frame <strong>{sendToCanvas.pendingFrameTitle}</strong>
          {/if}
          onto a canvas board.
        {/if}
      </p>

      {#if canvases.length > 0}
        <div class="board-list" role="radiogroup" aria-label="Target canvas board">
          {#each canvases as board (board.id)}
            <button
              type="button"
              role="radio"
              class="board-row"
              aria-checked={!createNew && selectedCanvasId === board.id}
              onclick={() => { createNew = false; selectedCanvasId = board.id }}
            >
              <VectorSquare size={15} strokeWidth={1.75} />
              <span class="board-name" dir="auto">{board.title || 'Untitled canvas'}</span>
              {#if !createNew && selectedCanvasId === board.id}
                <Check size={14} strokeWidth={2} />
              {/if}
            </button>
          {/each}
          <button
            type="button"
            role="radio"
            class="board-row create-row"
            aria-checked={createNew}
            onclick={() => { createNew = true }}
          >
            <Plus size={15} strokeWidth={1.85} />
            <span class="board-name">New canvas board…</span>
          </button>
        </div>
      {/if}

      {#if createNew || canvases.length === 0}
        <label class="new-board-field">
          <span>New board title</span>
          <input
            type="text"
            dir="auto"
            bind:value={newBoardTitle}
            placeholder="Untitled canvas"
            onkeydown={(e) => { if (e.key === 'Enter') void confirmSend() }}
          />
        </label>
      {/if}

      {#if error}
        <p class="send-error" role="alert">{error}</p>
      {/if}
    </div>

    {#snippet footer()}
      <button type="button" class="secondary" onclick={() => sendToCanvas.close()} disabled={busy}>Cancel</button>
      <button type="button" class="primary" onclick={() => void confirmSend()} disabled={busy}>
        {#if busy}
          <Loader size={14} strokeWidth={1.75} class="spin" />
          <span>Adding…</span>
        {:else}
          <span>Add to Canvas</span>
        {/if}
      </button>
    {/snippet}
  </Modal>
{/if}

{#if sendToCanvas.toast}
  {@const t = sendToCanvas.toast}
  <div class="canvas-toast" role="status" aria-live="polite" dir="ltr">
    <Check size={14} strokeWidth={2} />
    <span class="toast-msg">
      Added {t.count === 1 ? 'card' : `${t.count} cards`} to <strong dir="auto">{t.canvasTitle}</strong>
    </span>
    <button
      type="button"
      class="toast-open-btn"
      onclick={() => {
        const cid = t.canvasId
        const oid = t.firstObjectId
        sendToCanvas.dismissToast()
        onopencanvas(cid, oid)
      }}
    >
      <ExternalLink size={12} strokeWidth={1.85} />
      <span>Open canvas</span>
    </button>
    <button
      type="button"
      class="toast-close-btn"
      aria-label="Dismiss"
      onclick={() => sendToCanvas.dismissToast()}
    >
      <X size={13} strokeWidth={1.75} />
    </button>
  </div>
{/if}

<style>
  .send-body {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .send-summary {
    margin: 0;
    font-size: var(--fs-13);
    color: var(--muted);
    line-height: 1.45;
  }

  .send-summary strong {
    color: var(--ink);
  }

  .board-list {
    display: flex;
    flex-direction: column;
    gap: 3px;
    max-block-size: 210px;
    overflow-y: auto;
    padding: 4px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--surface);
  }

  .board-row {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 8px;
    inline-size: 100%;
    min-block-size: 32px;
    padding: 5px 10px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
    font-size: var(--fs-13);
    text-align: start;
    white-space: nowrap;
  }

  .board-row:hover {
    background: var(--hover);
  }

  .board-row[aria-checked="true"] {
    background: var(--selection);
    color: var(--accent);
    font-weight: 500;
  }

  .board-name {
    flex: 1 1 auto;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .new-board-field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  .new-board-field input {
    inline-size: 100%;
    padding: 6px 10px;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
    background: var(--paper);
    color: var(--ink);
  }

  .send-error {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--danger);
  }

  .canvas-toast {
    position: fixed;
    inset-block-end: 42px;
    inset-inline-end: 18px;
    z-index: 60;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 7px 10px 7px 12px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-card);
    background: var(--elevated);
    color: var(--ink);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-12);
  }

  .toast-msg {
    max-inline-size: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .toast-open-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    min-block-size: 24px;
    block-size: 24px;
    padding: 0 8px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--accent);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }

  .toast-open-btn:hover {
    background: var(--selection);
  }

  .toast-close-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 22px;
    block-size: 22px;
    min-block-size: 22px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
  }

  .toast-close-btn:hover {
    background: var(--hover);
    color: var(--ink);
  }
</style>
