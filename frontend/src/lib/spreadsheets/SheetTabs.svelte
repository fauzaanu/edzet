<script lang="ts">
  import { ArrowLeftRight, Ellipsis, Plus } from '@lucide/svelte'
  import { tick } from 'svelte'
  import { deleteAnchor, type DeleteAnchor } from '../components/deleteAnchor'
  import Modal from '../components/Modal.svelte'
  import Popover from '../components/Popover.svelte'
  import type { SheetController } from './controller.svelte'

  let { ctl, onselect, glow, documentId = '', documentTitle = '' }: {
    ctl: SheetController
    onselect: () => void
    glow?: Map<number, 'read' | 'write'>
    documentId?: string
    documentTitle?: string
  } = $props()

  let renaming = $state<number | null>(null)
  let draft = $state('')
  let problem = $state('')
  let dragFrom = $state<number | null>(null)
  let field = $state<HTMLInputElement>()
  let tabs = $state<HTMLDivElement>()
  let deleteFrom = $state.raw<DeleteAnchor>()
  let deleting = $state<number | null>(null)

  $effect(() => {
    const selector = renaming === null ? `[data-tab="${ctl.sheetIndex}"]` : '.rename'
    void tick().then(() => tabs?.querySelector(selector)?.scrollIntoView({ block: 'nearest', inline: 'nearest' }))
  })

  async function startRename(index: number) {
    if (ctl.locked) return
    renaming = index
    draft = ctl.sheets[index].name
    problem = ''
    await tick()
    field?.select()
  }

  function finishRename(save: boolean, fromBlur: boolean) {
    if (renaming === null) return
    if (save) {
      const error = ctl.renameSheet(renaming, draft)
      if (error) {
        ctl.notice = error
        if (fromBlur) {
          renaming = null
          problem = ''
        } else {
          problem = error
        }
        return
      }
    }
    renaming = null
    problem = ''
    if (!fromBlur) onselect()
  }

  function renameKeydown(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return
    if (event.key === 'Enter') {
      event.preventDefault()
      finishRename(true, false)
    } else if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      finishRename(false, false)
    }
  }

  function keydown(event: KeyboardEvent, index: number) {
    const count = ctl.sheets.length
    if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
      event.preventDefault()
      const step = (event.key === 'ArrowRight') !== ctl.rtl ? 1 : -1
      if (event.altKey && !ctl.locked) ctl.moveSheet(index, (index + step + count) % count)
      else ctl.selectSheet((index + step + count) % count)
      void tick().then(() => document.querySelector<HTMLElement>(`.sheet-tabs [data-tab="${ctl.sheetIndex}"]`)?.focus())
    } else if (event.key === 'F2') {
      event.preventDefault()
      void startRename(index)
    }
  }
</script>

<div class="sheet-tabs" dir="ltr">
  <Popover label="Sheet actions" title="Sheet actions" triggerClass="icon ghost sheet-menu" width="14rem">
    {#snippet trigger()}<Ellipsis size={15} strokeWidth={2} />{/snippet}
    {#snippet children(close)}
      {@const index = ctl.sheetIndex}
      <div class="menu">
        <button type="button" class="popover-row" disabled={ctl.locked} onclick={() => { close(); void startRename(index) }}>Rename</button>
        <button type="button" class="popover-row" disabled={ctl.locked || index === 0} onclick={() => { close(); ctl.moveSheet(index, index - 1) }}>Move earlier</button>
        <button type="button" class="popover-row" disabled={ctl.locked || index === ctl.sheets.length - 1} onclick={() => { close(); ctl.moveSheet(index, index + 1) }}>Move later</button>
        <button type="button" class="popover-row" disabled={ctl.locked} onclick={() => { close(); ctl.setRTL(!ctl.rtl) }}>{ctl.rtl ? 'Left to right' : 'Right to left'}</button>
        <button type="button" class="popover-row danger" disabled={ctl.locked || ctl.sheets.length <= 1}
          onclick={event => { deleteFrom = deleteAnchor(event, event.currentTarget, null); close(); deleting = index }}>Delete</button>
      </div>
    {/snippet}
  </Popover>
  <div bind:this={tabs} class="tabs" dir={ctl.rtl ? 'rtl' : 'ltr'} role="tablist" aria-label="Sheets">
    {#each ctl.sheets as sheet, index (index + '\u0000' + sheet.name)}
      {#if renaming === index}
        <input bind:this={field} class="rename" dir="auto" bind:value={draft} aria-label="Sheet name" aria-invalid={!!problem}
          title={problem || 'Enter to rename, Escape to cancel'}
          onkeydown={renameKeydown}
          onblur={() => finishRename(true, true)} />
      {:else}
        <button type="button" class="tab" class:ai-glow={glow?.has(index)} data-ai={glow?.get(index)} role="tab" data-tab={index} aria-selected={index === ctl.sheetIndex} tabindex={index === ctl.sheetIndex ? 0 : -1}
          draggable={!ctl.locked} title="Double-click to rename; Alt+arrow keys to move"
          onclick={() => { ctl.selectSheet(index); onselect() }} ondblclick={() => void startRename(index)} onkeydown={event => keydown(event, index)}
          ondragstart={event => {
            dragFrom = index
            event.dataTransfer?.setData('text/plain', sheet.name)
            if (documentId) {
              event.dataTransfer?.setData('application/x-edzet-sheet', JSON.stringify({
                docId: documentId,
                sheetName: sheet.name,
                title: documentTitle || sheet.name,
              }))
            }
          }}
          ondragover={event => { if (dragFrom !== null) event.preventDefault() }}
          ondrop={event => { event.preventDefault(); if (dragFrom !== null) ctl.moveSheet(dragFrom, index); dragFrom = null }}
          ondragend={() => { dragFrom = null }}>
          <bdi>{sheet.name}</bdi>{#if sheet.rtl}<ArrowLeftRight size={11} strokeWidth={2} aria-label="right to left" />{/if}
        </button>
      {/if}
    {/each}
  </div>
  <button type="button" class="icon ghost" title="Add sheet" aria-label="Add sheet" disabled={ctl.locked} onclick={() => { ctl.addSheet(); onselect() }}>
    <Plus size={14} strokeWidth={1.75} />
  </button>
</div>

{#if deleting !== null}
  <Modal title="Delete sheet" {deleteFrom} onclose={() => { deleting = null }} footer={deleteFooter}>
    <p>Delete <bdi>{ctl.sheets[deleting]?.name}</bdi> and all its cells? Formulas that refer to it will show #REF!. Undo brings it back.</p>
  </Modal>
{/if}

{#snippet deleteFooter()}
  <button type="button" onclick={() => { deleting = null }}>Cancel</button>
  <button type="button" class="danger solid" onclick={() => { if (deleting !== null) ctl.deleteSheet(deleting); deleting = null; onselect() }}>Delete</button>
{/snippet}

<style>
  .sheet-tabs {
    display: flex;
    align-items: center;
    flex: 0 1 auto;
    gap: 2px;
    padding-inline: 5px;
    min-inline-size: min(9rem, 42%);
    color: var(--muted);
    font-size: var(--fs-12);
  }
  /* Quiet controls sized for the 28px status strip, like Status.svelte's. */
  .sheet-tabs > :global(button) { flex: none; min-block-size: 22px; padding: 0 8px; border-radius: var(--r-chip); color: var(--muted); font-size: var(--fs-12); }
  .sheet-tabs > :global(button.icon) { inline-size: 22px; padding: 0; }
  .sheet-tabs > :global(button:not(:disabled):hover) { background: var(--pill); color: var(--ink); }
  .sheet-tabs > :global(button[aria-expanded="true"]) { background: var(--tree-active); color: var(--ink); }
  .sheet-tabs > :global(button:disabled) { color: var(--quiet); }
  .tabs { display: flex; align-items: center; gap: 2px; padding: 2px; overflow-x: auto; min-inline-size: 0; scrollbar-width: none; }
  .tabs::-webkit-scrollbar { display: none; }
  .tab {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: none;
    max-inline-size: min(14rem, 100%);
    block-size: 23px;
    min-block-size: 0;
    border: 0;
    border-block-end: 2px solid transparent;
    padding: 0 10px;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-family: var(--writing-font, var(--ui-font));
    font-size: var(--fs-13);
  }
  .tab[aria-selected="true"] { background: var(--paper); border-block-end-color: var(--accent-solid); color: var(--ink); box-shadow: var(--raise-1); font-weight: 600; }
  .tab :global(svg) { color: var(--muted); }
  /* Keep the label steady while the grid signals activity. */
  .tab.ai-glow { transition: none; box-shadow: 0 0 0 1px color-mix(in srgb, var(--ai-halo) 45%, transparent), 0 0 14px color-mix(in srgb, var(--ai-halo) 30%, transparent); }
  .tab.ai-glow[data-ai='write'] { box-shadow: 0 0 0 2px var(--ai-green), 0 0 16px color-mix(in srgb, var(--ai-teal) 55%, transparent); }
  @media print { .tab.ai-glow { box-shadow: none; } }
  .tab bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tab:hover:not([aria-selected="true"]) { background: var(--pill); color: var(--ink); }
  .rename { flex: none; inline-size: min(10rem, 100%); min-block-size: 22px; padding-block: 0; border-radius: var(--r-chip); font-size: var(--fs-13); }
  .rename[aria-invalid="true"] { background: var(--danger-tint); color: var(--danger); }
  .menu { display: flex; flex-direction: column; }
  @media print { .sheet-tabs { display: none; } }
</style>
