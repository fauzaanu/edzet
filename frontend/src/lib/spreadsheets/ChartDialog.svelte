<script lang="ts">
  import { untrack } from 'svelte'
  import ChartView from './ChartView.svelte'
  import { CHART_SCHEMA } from './chartRegistry'
  import { CHART_TYPES, chartType, liveChart } from './chart'
  import type { SheetController } from './controller.svelte'
  import { parseRange, rangeRef } from './refs'
  import { clampRange, MAX_CELL_TEXT, saveChart, sheetsOf, type Chart } from './workbook'

  let { ctl, chart, ondone }: { ctl: SheetController; chart?: Chart; ondone: (saved?: boolean) => void } = $props()

  // Snapshot the target. A remote reload or sheet switch must not redirect an open editor.
  const initial = untrack(() => chart)
  const sheet = untrack(() => ctl.sheet)
  const index = untrack(() => ctl.sheetIndex)
  const originalRange = initial?.range ?? untrack(() => rangeRef(clampRange(sheet, ctl.range)))
  let type = $state(chartType(initial?.type ?? '') ?? 'column')
  let target = $state(originalRange)
  let title = $state(initial?.title ?? '')
  let description = $state(initial?.description ?? '')
  let headers = $state(initial?.headers || 'auto')
  const stale = $derived(ctl.sheet !== sheet)
  const range = $derived(parseRange(target))
  const data = $derived(range && !stale ? liveChart(ctl, range, headers, type, initial?.legacy) : null)

  function apply(event: SubmitEvent) {
    event.preventDefault()
    if (!range || !data || data.problem || stale || ctl.locked) return
    const next: Chart = {
      ...initial, id: initial?.id ?? crypto.randomUUID(), schema: CHART_SCHEMA, type, headers,
      range: rangeRef(range), title: title.trim() || undefined, description: description.trim() || undefined, legacy: undefined,
    }
    ctl.change(wb => saveChart(sheetsOf(wb)[index], next, !!initial))
    ondone(true)
  }

  function reset() {
    type = chartType(initial?.type ?? '') ?? 'column'
    target = originalRange
    title = initial?.title ?? ''
    description = initial?.description ?? ''
    headers = initial?.headers || 'auto'
  }
</script>

<form class="chart-dialog" onsubmit={apply}>
  <div class="fields">
    <div class="segmented" role="group" aria-label="Chart type">
      {#each CHART_TYPES as item (item.value)}
        <button type="button" class="ghost" aria-pressed={type === item.value} onclick={() => { type = item.value }}>{item.label}</button>
      {/each}
    </div>
    <label>Range <input dir="ltr" bind:value={target} /></label>
    <label>Headers
      <select bind:value={headers}>
        <option value="auto">Detect automatically</option>
        <option value="first">Use first row</option>
        <option value="none">No headers</option>
      </select>
    </label>
    <label>Title <input dir="auto" bind:value={title} maxlength={MAX_CELL_TEXT} placeholder="Optional" /></label>
    <label>Alt text <input dir="auto" bind:value={description} maxlength={MAX_CELL_TEXT} placeholder="Describe the chart" /></label>
  </div>
  {#if data}
    <div class="preview"><ChartView {data} {type} {title} {description} filtered={!!ctl.hiddenRows.size} /></div>
  {:else}
    <p class="empty" role="alert">{stale ? 'The sheet changed. Reopen the chart to continue.' : 'Enter a valid range such as A1:B10. The first column provides the labels.'}</p>
  {/if}
  <div class="actions">
    <button type="button" class="ghost" onclick={reset}>Reset</button>
    <button type="button" onclick={() => ondone()}>Cancel</button>
    <button type="submit" class="primary" disabled={ctl.locked || !data || !!data.problem}>{initial ? 'Save changes' : 'Insert chart'}</button>
  </div>
</form>

<style>
  :global(dialog.wide[open]):has(.chart-dialog) { block-size: fit-content; }
  .chart-dialog { display: grid; grid-template-columns: minmax(13rem, 1fr) minmax(0, 2fr); gap: 16px; font-variant-numeric: tabular-nums; }
  .fields { display: grid; align-content: start; gap: 14px; }
  label { display: grid; min-inline-size: 0; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  label input, label select { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); font-variant-numeric: tabular-nums; }
  .segmented { display: flex; gap: 2px; padding: 3px; border-radius: var(--r-control); background: var(--surface); }
  .segmented button { flex: 1; min-block-size: 26px; padding: 0 6px; border-radius: 5px; color: var(--muted); }
  .segmented button[aria-pressed="true"] { background: var(--paper); color: var(--ink); box-shadow: var(--raise-1); }
  .preview, .empty { min-inline-size: 0; padding: 14px; border: 1px solid var(--line); border-radius: var(--r-card); background: var(--paper); overflow-wrap: anywhere; }
  .empty { display: grid; align-content: center; margin: 0; color: var(--muted); text-align: center; font-size: var(--fs-13); }
  button:focus-visible { text-decoration: underline; }
  .actions { grid-column: 1 / -1; display: flex; justify-content: flex-end; gap: 8px; padding-block-start: 14px; border-block-start: 1px solid var(--line); }
  @media (max-width: 660px) { .chart-dialog { grid-template-columns: minmax(0, 1fr); } }
</style>
