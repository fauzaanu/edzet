<script lang="ts">
  import { untrack } from 'svelte'
  import type { SheetController } from './controller.svelte'
  import { numberText } from './formula'
  import { columnName } from './refs'
  import { clampRange, groupSummary } from './workbook'

  let { ctl }: { ctl: SheetController } = $props()

  // The summary covers the selection when it opened, or the used range for a single cell.
  const range = untrack(() => {
    const initial = clampRange(ctl.sheet, ctl.range)
    return initial.start.row === initial.end.row
      ? { start: { row: 0, col: 0 }, end: { row: Math.max(0, ctl.used.rows - 1), col: Math.max(0, ctl.used.cols - 1) } }
      : initial
  })
  const columns = Array.from({ length: Math.min(50, range.end.col - range.start.col + 1) }, (_, i) => range.start.col + i)
  const heading = (col: number) => ctl.display({ row: range.start.row, col }) || 'Column ' + columnName(col)
  let by = $state(columns[0])
  let of = $state(columns[Math.min(1, columns.length - 1)])
  let header = $state(true)
  const groups = $derived(groupSummary(range, by, of, cell => ctl.display(cell), cell => ctl.value(cell), header))
  const round = (n: number) => numberText(Math.round(n * 1e6) / 1e6)
</script>

<div class="summary">
  <div class="fields">
    <label>Group by
      <select bind:value={by}>{#each columns as col (col)}<option dir="auto" value={col}>{header ? heading(col) : 'Column ' + columnName(col)}</option>{/each}</select>
    </label>
    <label>Total of
      <select bind:value={of}>{#each columns as col (col)}<option dir="auto" value={col}>{header ? heading(col) : 'Column ' + columnName(col)}</option>{/each}</select>
    </label>
    <label class="check"><input type="checkbox" bind:checked={header} /> First row is a header</label>
  </div>
  <div class="table-wrap">
    <table>
      <thead><tr><th scope="col">Group</th><th scope="col">Count</th><th scope="col">Sum</th><th scope="col">Average</th></tr></thead>
      <tbody>
        {#each groups as group (group.key)}
          <tr><th scope="row" dir="auto">{group.key || '(Blank)'}</th><td dir="ltr">{group.count}</td><td dir="ltr">{round(group.sum)}</td><td dir="ltr">{group.average === null ? '' : round(group.average)}</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .summary { display: grid; gap: 14px; min-inline-size: 0; }
  .fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; }
  label { display: grid; min-inline-size: 0; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  label select { inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); font-variant-numeric: tabular-nums; }
  label select:focus { border-color: var(--focus-ring); }
  label.check { grid-column: 1 / -1; display: flex; align-items: center; gap: 5px; }
  .table-wrap { max-block-size: 50vh; overflow: auto; border: 1px solid var(--bezel); border-radius: var(--r-control); background: var(--paper); }
  table { inline-size: 100%; border-spacing: 0; font-size: var(--fs-13); font-variant-numeric: tabular-nums; user-select: text; }
  th, td { padding: 7px 12px; text-align: end; font-weight: 400; }
  th:first-child { text-align: start; overflow-wrap: anywhere; }
  tbody tr + tr > * { border-block-start: 1px solid var(--line); }
  tbody tr:hover { background: var(--hover); }
  thead th { position: sticky; top: 0; background: var(--chrome); color: var(--muted); font-size: var(--fs-12); font-weight: 600; border-block-end: 1px solid var(--bezel); }
</style>
