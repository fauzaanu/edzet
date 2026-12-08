<script lang="ts">
  import { ChevronLeft, ChevronRight, X } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { SheetController } from './controller.svelte'
  import { cellRef } from './refs'
  import { findAll, replaceAll, type Match } from './workbook'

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

  onMount(() => field?.focus())

  function go(step: number) {
    if (!matches.length) return
    index = (index + step + matches.length) % matches.length
    show(matches[index])
  }

  function show(match: Match) {
    if (match.sheet !== ctl.sheetIndex) ctl.selectSheet(match.sheet)
    ctl.selection = { anchor: { ...match.cell }, active: { ...match.cell } }
  }

  function replaceOne() {
    const match = matches[index]
    if (!match || ctl.locked) return
    const changed = ctl.commit(replaceAll(ctl.wb, query, replacement, options, [match]))
    message = changed ? 'Replaced ' + cellRef(match.cell) : 'Formulas are not replaced'
  }

  function replaceEvery() {
    if (!matches.length || ctl.locked) return
    const count = matches.length
    const changed = ctl.commit(replaceAll(ctl.wb, query, replacement, options, matches))
    message = changed ? `Replaced in ${count - matches.length} of ${count} cells` : 'Nothing replaced; formulas are left as they are'
  }
</script>

<div class="find-bar" role="search" aria-label="Find and replace">
  <input bind:this={field} type="search" dir="auto" placeholder="Find" aria-label="Find" bind:value={query}
    oninput={() => { index = 0; message = '' }}
    onkeydown={event => { if (event.key === 'Enter') { event.preventDefault(); go(event.shiftKey ? -1 : 1) } else if (event.key === 'Escape') { event.preventDefault(); onclose() } }} />
  <span class="count" role="status">{query ? (matches.length ? `${Math.min(index + 1, matches.length)} of ${matches.length}` : 'No matches') : ''}</span>
  <button type="button" class="icon ghost" aria-label="Previous match" title="Previous (⇧Enter)" disabled={!matches.length} onclick={() => go(-1)}><ChevronLeft size={15} /></button>
  <button type="button" class="icon ghost" aria-label="Next match" title="Next (Enter)" disabled={!matches.length} onclick={() => go(1)}><ChevronRight size={15} /></button>
  <input type="text" dir="auto" placeholder="Replace with" aria-label="Replace with" bind:value={replacement}
    onkeydown={event => { if (event.key === 'Escape') { event.preventDefault(); onclose() } }} />
  <button type="button" class="ghost" disabled={!matches.length || ctl.locked} onclick={replaceOne}>Replace</button>
  <button type="button" class="ghost" disabled={!matches.length || ctl.locked} onclick={replaceEvery}>Replace all</button>
  <label><input type="checkbox" bind:checked={matchCase} /> Match case</label>
  <label><input type="checkbox" bind:checked={allSheets} /> All sheets</label>
  {#if message}<span class="message" role="status">{message}</span>{/if}
  <button type="button" class="icon ghost close" aria-label="Close find" title="Close (Escape)" onclick={onclose}><X size={15} /></button>
</div>

<style>
  .find-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 4px 8px;
    border-block-end: 1px solid var(--line);
    background: var(--chrome);
    font-size: var(--fs-13);
  }
  .find-bar input[type="search"], .find-bar input[type="text"] { inline-size: 11rem; min-block-size: var(--h-compact); }
  .find-bar button { min-block-size: var(--h-compact); }
  .find-bar label { display: inline-flex; align-items: center; gap: 4px; color: var(--muted); }
  .count, .message { color: var(--muted); font-size: var(--fs-12); min-inline-size: 4rem; }
  .close { margin-inline-start: auto; }
  @media print { .find-bar { display: none; } }
</style>
