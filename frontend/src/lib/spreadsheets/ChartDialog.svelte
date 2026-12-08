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
  .chart-dialog { display: grid; gap: 14px; }
  .fields { display: flex; flex-wrap: wrap; align-items: end; gap: 10px; }
  label { display: grid; gap: 4px; font-size: var(--fs-12); color: var(--muted); }
  .segmented { display: flex; gap: 2px; padding: 2px; border-radius: var(--r-control); background: var(--hover); }
  .segmented button[aria-checked="true"] { background: var(--paper); box-shadow: var(--raise-1); }
  .preview { padding: 12px; border: 1px solid var(--line); border-radius: var(--r-card); background: var(--paper); }
  .empty { margin: 0; color: var(--muted); }
  .actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
