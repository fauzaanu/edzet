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
      <select bind:value={by}>{#each columns as col (col)}<option value={col}>{header ? heading(col) : 'Column ' + columnName(col)}</option>{/each}</select>
    </label>
    <label>Total of
      <select bind:value={of}>{#each columns as col (col)}<option value={col}>{header ? heading(col) : 'Column ' + columnName(col)}</option>{/each}</select>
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
  .summary { display: grid; gap: 12px; }
  .fields { display: flex; flex-wrap: wrap; gap: 10px; align-items: end; }
  label { display: grid; gap: 4px; font-size: var(--fs-12); color: var(--muted); }
  label.check { display: flex; align-items: center; gap: 6px; }
  .table-wrap { max-block-size: 50vh; overflow: auto; }
  table { inline-size: 100%; border-collapse: collapse; font-size: var(--fs-13); }
  th, td { padding: 4px 8px; border-block-end: 1px solid var(--line); text-align: start; }
  td { text-align: end; font-variant-numeric: tabular-nums; }
  thead th { color: var(--muted); font-weight: 600; position: sticky; top: 0; background: var(--elevated); }
</style>
