<script lang="ts">
  import { untrack } from 'svelte'
  import ChartView from './ChartView.svelte'
  import { CHART_TYPES, chartData, type ChartType } from './chart'
  import type { SheetController } from './controller.svelte'
  import { parseRange, rangeRef } from './refs'
  import { clampRange, sheetsOf } from './workbook'

  let { ctl, ondone }: { ctl: SheetController; ondone: () => void } = $props()

  let type = $state<ChartType>('bar')
  // The dialog starts from the selection when it opened.
  let target = $state(untrack(() => rangeRef(clampRange(ctl.sheet, ctl.range))))
  let title = $state('')
  let problem = $state('')
  const range = $derived(parseRange(target))
  const data = $derived(range ? chartData(clampRange(ctl.sheet, range), (row, col) => ctl.value({ row, col })) : null)

  function add(event: SubmitEvent) {
    event.preventDefault()
    if (!range || !data?.series.length) {
      problem = 'Choose a range with labels in the first column and numbers beside them'
      return
    }
    const sheet = ctl.sheetIndex
    const chart = { id: crypto.randomUUID().slice(0, 8), type, range: rangeRef(range), title: title.trim() || undefined }
    ctl.change(wb => {
      const s = sheetsOf(wb)[sheet]
      s.charts = [...(s.charts ?? []), chart]
    })
    ondone()
  }
</script>

<form class="chart-dialog" onsubmit={add}>
  <div class="fields">
    <div class="segmented" role="radiogroup" aria-label="Chart type">
      {#each CHART_TYPES as item (item.value)}
        <button type="button" class="ghost" role="radio" aria-checked={type === item.value} onclick={() => { type = item.value }}>{item.label}</button>
      {/each}
    </div>
    <label>Range <input dir="ltr" bind:value={target} /></label>
    <label>Title <input dir="auto" bind:value={title} placeholder="Optional" /></label>
  </div>
  {#if data?.series.length}
    <div class="preview"><ChartView {data} {type} title={title} /></div>
  {:else}
    <p class="empty">Select labels in the first column and numbers in the next columns.</p>
  {/if}
  {#if problem}<p class="error" role="alert">{problem}</p>{/if}
  <div class="actions">
    <button type="button" onclick={ondone}>Cancel</button>
    <button type="submit" class="primary" disabled={ctl.locked}>Insert chart</button>
  </div>
</form>

<style>
  :global(dialog.wide[open]):has(.chart-dialog) { block-size: fit-content; }
  .chart-dialog { display: grid; grid-template-columns: minmax(13rem, 1fr) minmax(0, 2fr); gap: 16px; font-variant-numeric: tabular-nums; }
  .fields { display: grid; align-content: start; gap: 14px; }
  label { display: grid; min-inline-size: 0; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  label input { inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); font-variant-numeric: tabular-nums; }
  label input:focus { border-color: var(--focus-ring); }
  .segmented { display: flex; gap: 2px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .segmented button { flex: 1; min-block-size: 26px; padding: 0 6px; border-radius: 5px; color: var(--muted); }
  .segmented button[aria-checked="true"] { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .preview, .empty { min-inline-size: 0; padding: 14px; border: 1px solid var(--line); border-radius: var(--r-card); background: var(--paper); overflow-wrap: anywhere; }
  .empty { display: grid; align-content: center; margin: 0; color: var(--muted); text-align: center; font-size: var(--fs-13); }
  .error { grid-column: 1 / -1; margin: 0; }
  .actions { grid-column: 1 / -1; display: flex; justify-content: flex-end; gap: 8px; padding-block-start: 14px; border-block-start: 1px solid var(--line); }
  @media (max-width: 660px) { .chart-dialog { grid-template-columns: minmax(0, 1fr); } }
</style>
