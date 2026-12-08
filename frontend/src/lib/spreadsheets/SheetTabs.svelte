<script lang="ts">
  import { ArrowLeftRight, Plus } from '@lucide/svelte'
  import { tick } from 'svelte'
  import Modal from '../components/Modal.svelte'
  import Popover from '../components/Popover.svelte'
  import type { SheetController } from './controller.svelte'

  let { ctl, onselect, glow }: { ctl: SheetController; onselect: () => void; glow?: Map<number, 'read' | 'write'> } = $props()

  let renaming = $state<number | null>(null)
  let draft = $state('')
  let problem = $state('')
  let dragFrom = $state<number | null>(null)
  let field = $state<HTMLInputElement>()
  let deleting = $state<number | null>(null)

  async function startRename(index: number) {
    if (ctl.locked) return
    renaming = index
    draft = ctl.sheets[index].name
    problem = ''
    await tick()
    field?.select()
  }

  function finishRename(save: boolean) {
    if (renaming === null) return
    if (save) {
      const error = ctl.renameSheet(renaming, draft)
      if (error) {
        problem = error
        return
      }
    }
    renaming = null
    problem = ''
    onselect()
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

<div class="sheet-tabs" dir={ctl.rtl ? 'rtl' : 'ltr'}>
  <button type="button" class="icon ghost" title="Add sheet" aria-label="Add sheet" disabled={ctl.locked} onclick={() => { ctl.addSheet(); onselect() }}>
    <Plus size={15} strokeWidth={1.75} />
  </button>
  <div class="tabs" role="tablist" aria-label="Sheets">
    {#each ctl.sheets as sheet, index (index + '\u0000' + sheet.name)}
      {#if renaming === index}
        <input bind:this={field} class="rename" dir="auto" bind:value={draft} aria-label="Sheet name" aria-invalid={!!problem}
          title={problem || 'Enter to rename, Escape to cancel'}
          onkeydown={event => { if (event.key === 'Enter') { event.preventDefault(); finishRename(true) } else if (event.key === 'Escape') { event.preventDefault(); finishRename(false) } }}
          onblur={() => finishRename(true)} />
      {:else}
        <button type="button" class="tab" class:ai-glow={glow?.has(index)} data-ai={glow?.get(index)} role="tab" data-tab={index} aria-selected={index === ctl.sheetIndex} tabindex={index === ctl.sheetIndex ? 0 : -1}
          draggable={!ctl.locked} title="Double-click to rename; Alt+arrow keys to move"
          onclick={() => { ctl.selectSheet(index); onselect() }} ondblclick={() => void startRename(index)} onkeydown={event => keydown(event, index)}
          ondragstart={event => { dragFrom = index; event.dataTransfer?.setData('text/plain', sheet.name) }}
          ondragover={event => { if (dragFrom !== null) event.preventDefault() }}
          ondrop={event => { event.preventDefault(); if (dragFrom !== null) ctl.moveSheet(dragFrom, index); dragFrom = null }}
          ondragend={() => { dragFrom = null }}>
          <bdi>{sheet.name}</bdi>{#if sheet.rtl}<ArrowLeftRight size={11} strokeWidth={2} aria-label="right to left" />{/if}
        </button>
      {/if}
    {/each}
  </div>
  {#if problem}<p class="problem" role="alert">{problem}</p>{/if}
  <Popover label="Sheet actions" title="Sheet actions" triggerClass="ghost sheet-menu" width="14rem">
    {#snippet trigger()}<span>Sheet</span>{/snippet}
    {#snippet children(close)}
      {@const index = ctl.sheetIndex}
      <div class="menu">
        <button type="button" class="ghost" disabled={ctl.locked} onclick={() => { close(); void startRename(index) }}>Rename</button>
        <button type="button" class="ghost" disabled={ctl.locked || index === 0} onclick={() => { close(); ctl.moveSheet(index, index - 1) }}>Move earlier</button>
        <button type="button" class="ghost" disabled={ctl.locked || index === ctl.sheets.length - 1} onclick={() => { close(); ctl.moveSheet(index, index + 1) }}>Move later</button>
        <button type="button" class="ghost" disabled={ctl.locked} onclick={() => { close(); ctl.setRTL(!ctl.rtl) }}>{ctl.rtl ? 'Left to right' : 'Right to left'}</button>
        <button type="button" class="ghost danger" disabled={ctl.locked || ctl.sheets.length <= 1}
          onclick={() => { close(); deleting = index }}>Delete</button>
      </div>
    {/snippet}
  </Popover>
</div>

{#if deleting !== null}
  <Modal title="Delete sheet" onclose={() => { deleting = null }} footer={deleteFooter}>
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
    gap: 4px;
    padding: 2px 8px;
    border-block-start: 1px solid var(--line);
    background: var(--chrome);
    min-inline-size: 0;
  }
  .tabs { display: flex; gap: 2px; overflow-x: auto; min-inline-size: 0; flex: 1; scrollbar-width: thin; }
  .tab {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    flex: none;
    max-inline-size: 14rem;
    min-block-size: var(--h-compact);
    padding-inline: 12px;
    border-radius: var(--r-control);
    background: transparent;
    color: var(--muted);
    font-family: var(--writing-font, var(--ui-font));
    font-size: var(--fs-13);
  }
  /* AI presence on the touched tab: a soft emerald sweep for reads, a gradient rim for writes. */
  .tab.ai-glow { box-shadow: 0 0 0 1px rgb(16 185 129 / 45%), 0 0 14px rgb(16 185 129 / 30%); }
  .tab.ai-glow[data-ai='read'] { animation: tab-read 1.4s ease-in-out infinite alternate; }
  .tab.ai-glow[data-ai='write'] { box-shadow: 0 0 0 2px #10b981, 0 0 16px rgb(45 212 191 / 55%); }
  @keyframes tab-read { to { box-shadow: 0 0 0 1px rgb(16 185 129 / 60%), 0 0 20px rgb(16 185 129 / 42%); } }
  @media (prefers-reduced-motion: reduce) { .tab.ai-glow { animation: none; } }
  @media print { .tab.ai-glow { box-shadow: none; } }
  .tab bdi { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tab[aria-selected="true"] { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); font-weight: 600; }
  .rename { inline-size: 10rem; min-block-size: var(--h-compact); font-size: var(--fs-13); }
  .rename[aria-invalid="true"] { outline: 2px solid var(--danger); }
  .problem { margin: 0; color: var(--danger); font-size: var(--fs-12); }
  .sheet-tabs :global(.sheet-menu) { font-size: var(--fs-12); padding-inline: 8px; min-block-size: var(--h-compact); }
  .menu { display: flex; flex-direction: column; gap: 2px; padding: 6px; }
  .menu button { justify-content: flex-start; text-align: start; padding-inline: 10px; }
  @media print { .sheet-tabs { display: none; } }
</style>
