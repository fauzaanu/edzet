<script lang="ts">
  import { Button, Checkbox, IconButton, Input } from '../ui'
  import { ChevronLeft, ChevronRight, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import type { SheetController } from './controller.svelte'
  import { cellRef } from './refs'
  import { findAll, patchChangedCellCount, replaceAll, type Match } from './workbook'

  let { ctl, onclose }: { ctl: SheetController; onclose: () => void } = $props()

  let query = $state('')
  let replacement = $state('')
  let matchCase = $state(false)
  let allSheets = $state(false)
  let index = $state(0)
  let field = $state<HTMLInputElement>()
  let message = $state('')

  const options = $derived({ matchCase, allSheets, sheet: ctl.sheetIndex })
  const matches = $derived.by((): Match[] => {
    void ctl.revision
    return findAll(ctl.wb, query, options, (sheet, cell) => ctl.display(cell, sheet))
  })
  const activeIndex = $derived(matches.length ? Math.max(0, Math.min(index, matches.length - 1)) : 0)

  $effect(() => {
    if (matches.length === 0) {
      if (index !== 0) index = 0
    } else if (index >= matches.length) {
      index = matches.length - 1
    }
  })

  onMount(() => { focusUnlessInChat(field) })

  function go(step: number) {
    if (!matches.length) return
    index = (activeIndex + step + matches.length) % matches.length
    show(matches[index])
  }

  function show(match: Match) {
    if (match.sheet !== ctl.sheetIndex) ctl.selectSheet(match.sheet)
    ctl.selection = { anchor: { ...match.cell }, active: { ...match.cell } }
  }

  function replaceOne() {
    if (!matches.length || ctl.locked) return
    const targetIdx = activeIndex
    const match = matches[targetIdx]
    if (!match) return
    const changed = ctl.commit(replaceAll(ctl.wb, query, replacement, options, [match]))
    if (changed) {
      if (matches.length > 0) {
        index = Math.min(targetIdx, matches.length - 1)
        show(matches[index])
      } else {
        index = 0
      }
    }
    message = changed ? 'Replaced ' + cellRef(match.cell) : 'Formulas are not replaced'
  }

  function replaceEvery() {
    if (!matches.length || ctl.locked) return
    const count = matches.length
    const patch = replaceAll(ctl.wb, query, replacement, options, matches)
    const replaced = patchChangedCellCount(patch)
    const changed = ctl.commit(patch)
    message = changed ? `Replaced in ${replaced} of ${count} cells` : 'Nothing replaced; formulas are left as they are'
  }
</script>

<div class="find-bar" role="search" aria-label="Find and replace">
  <div class="find-row">
    <Input bind:ref={field} type="search" dir="auto" placeholder="Find" aria-label="Find" bind:value={query}
      oninput={() => { index = 0; message = '' }}
      onkeydown={event => { if (event.isComposing) return; if (event.key === 'Enter') { event.preventDefault(); go(event.shiftKey ? -1 : 1) } else if (event.key === 'Escape') { event.preventDefault(); onclose() } }} />
    <span class="count" role="status">{query ? (matches.length ? `${Math.min(index + 1, matches.length)} of ${matches.length}` : 'No matches') : ''}</span>
    <IconButton label="Previous match" title="Previous (⇧Enter)" disabled={!matches.length} onclick={() => go(-1)}><ChevronLeft size={15} /></IconButton>
    <IconButton label="Next match" title="Next (Enter)" disabled={!matches.length} onclick={() => go(1)}><ChevronRight size={15} /></IconButton>
    <IconButton class="close" label="Close find" title="Close (Escape)" onclick={onclose}><X size={15} /></IconButton>
  </div>
  <div class="find-row">
    <Input type="text" dir="auto" placeholder="Replace with" aria-label="Replace with" bind:value={replacement}
      onkeydown={event => { if (!event.isComposing && event.key === 'Escape') { event.preventDefault(); onclose() } }} />
    <Button variant="ghost" disabled={!matches.length || ctl.locked} onclick={replaceOne}>Replace</Button>
    <Button variant="ghost" disabled={!matches.length || ctl.locked} onclick={replaceEvery}>Replace all</Button>
  </div>
  <div class="options">
    <label><Checkbox bind:checked={matchCase} /> Match case</label>
    <label><Checkbox bind:checked={allSheets} /> All sheets</label>
  </div>
  {#if message}<span class="message" role="status">{message}</span>{/if}
</div>

<style>
  .find-bar {
    position: absolute;
    z-index: var(--z-chat);
    inset-block-end: 12px;
    inset-inline-end: 12px;
    inline-size: min(27rem, 100% - 24px);
    display: grid;
    gap: 6px;
    padding: 10px;
    border-radius: var(--r-card);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    font-size: var(--fs-13);
  }
  .find-row, .options { display: flex; align-items: center; gap: 3px; min-inline-size: 0; }
  .find-row :global(input) { flex: 1; inline-size: 0; min-block-size: var(--h-compact); padding: 4px 8px; border-color: var(--bezel); border-radius: var(--r-small); }
  .find-row :global(input:focus) { background: var(--paper); }
  .find-bar :global(button) { flex: none; min-block-size: var(--h-compact); padding: 0 7px; border-radius: var(--r-small); }
  .find-bar :global(button.icon) { inline-size: var(--h-compact); padding: 0; }
  .find-bar :global(.close) { margin-inline-start: 3px; }
  .options { gap: 14px; padding-block-start: 6px; border-block-start: 1px solid var(--line); }
  .find-bar label { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); font-size: var(--fs-12); }
  .count, .message { color: var(--muted); font-size: var(--fs-12); font-variant-numeric: tabular-nums; }
  .count { padding-inline: 5px; white-space: nowrap; }
  @media print { .find-bar { display: none; } }
</style>
