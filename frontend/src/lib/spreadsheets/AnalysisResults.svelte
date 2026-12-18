<script lang="ts">
  import { analysisLimit, groupLabel, metricLabel, numericFields, statusLabel, type AnalysisPage, type AnalysisResult } from './analysis'
  import { columnIndex } from './refs'
  import type { SheetController } from './controller.svelte'

  let { result, page, ctl, onpage, onjump }: {
    result: AnalysisResult; page: AnalysisPage; ctl: SheetController
    onpage: (page: AnalysisPage) => void; onjump: (row: number) => void
  } = $props()
  const spec = $derived(result.spec)
  const regression = $derived(spec.method === 'regression')
  const diagnosticFields = ['fitted', 'residual', 'leverage', 'standardized', 'cookDistance'] as const
  let full = $state(false)
  const profile = $derived(result.profile)
  const groups = $derived(spec.groups ?? [])
  const columns = $derived(spec.columns ?? [])
  const rows = $derived(result.results ?? [])
  const selected = $derived(page.resultIndex !== undefined ? rows[page.resultIndex - page.offset] : undefined)
  const source = $derived(result.sourceRows ?? [])
  const sourceFields = $derived([...new Set([...groups, ...columns, ...numericFields(spec)])])
  const reasons = { blank: 'Blank', text: 'Text', boolean: 'Boolean', error: 'Error', formulaEmpty: 'Empty formula' }
  function display(row: number, field: string) {
    return ctl.display({ row: row - 1, col: columnIndex(field) })
  }
</script>

{#snippet pager(offset: number, count: number, total: number, drill: boolean)}
  {@const step = drill ? 200 : analysisLimit}
  {@const go = (n: number) => onpage(drill ? { ...page, sourceOffset: n } : { offset: n })}
  <div class="page">
    <span role="status">{drill ? 'Source rows' : 'Results'} {count ? offset + 1 : 0}–{offset + count} of {total}</span>
    {#if total > step}
      <button type="button" class="ghost sm" disabled={!offset} onclick={() => go(Math.max(0, offset - step))}>Previous</button>
      <button type="button" class="ghost sm" disabled={offset + count >= total} onclick={() => go(offset + count)}>Next</button>
    {/if}
  </div>
{/snippet}

{#if selected}
  <button class="ghost sm" type="button" onclick={() => onpage({ offset: page.offset })}>Back to results</button>
  <p data-selectable>{metricLabel(selected.metric)} · {selected.field}{selected.other ? (regression ? ' → ' : ' × ') + selected.other : ''}
    {#if groups.length} · <bdi>{groupLabel(selected.group, groups)}</bdi>{/if}
    {#if columns.length} · <bdi>{groupLabel(selected.column, columns)}</bdi>{/if}
  </p>
  <p>Choose a row to close the preview and select its source. Unsaved recipe edits will be discarded.</p>
  {#if regression}
    <p>Standardized residuals are internally studentized. Cook’s distance measures influence. A dash means the diagnostic is unavailable.</p>
    <label><input type="checkbox" bind:checked={full} /> Full precision</label>
  {/if}
  {@render pager(page.sourceOffset ?? 0, source.length, result.sourceCount ?? 0, true)}
  <div class="scroll">
    <table class:regression data-selectable aria-label="Contributing source rows">
      <thead><tr>
        <th scope="col">Row</th>
        {#each sourceFields as field}<th scope="col">{field}{#if profile.header} · <bdi>{display(profile.firstRow - 1, field)}</bdi>{/if}</th>{/each}
        {#if regression}
          <th scope="col">Fitted</th><th scope="col">Residual</th><th scope="col">Leverage</th>
          <th scope="col">Standardized residual</th><th scope="col">Cook’s distance</th><th scope="col">Status</th>
        {/if}
      </tr></thead>
      <tbody>
        {#each source as row, i}
          {@const diagnostic = result.diagnostics?.[i]}
          <tr>
            <th scope="row"><button type="button" class="ghost sm" onclick={() => onjump(row)}>{ctl.hiddenRows.has(row - 1) ? 'Clear filter · ' : ''}{row}</button></th>
            {#each sourceFields as field}<td title={field + row}><bdi>{display(row, field)}</bdi></td>{/each}
            {#if regression && diagnostic}
              {#each diagnosticFields as field}
                {@const value = diagnostic[field]}
                <td title={value == null ? undefined : String(value)}>{value == null ? '—' : full ? value : Number(value.toPrecision(6))}</td>
              {/each}
              <td class:warning={diagnostic.status !== 'ok'}>{statusLabel(diagnostic.status)}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{:else}
  <p data-selectable><bdi>{result.sheet}</bdi> · {spec.range} · {profile.rows} {profile.rows === 1 ? 'row' : 'rows'} · {profile.header ? 'First row as headers' : 'No header'}</p>
  {#if result.sourceChanged}<p role="status">Source data changed since this recipe was saved. Results use the latest data.</p>{/if}
  <details>
    <summary>Missing values and source</summary>
    <p>Non-numeric inputs by field, before combining fields or applying weights. Includes filtered rows.</p>
    <div class="scroll">
      <table data-selectable aria-label="Missing values by field">
        <thead><tr><th scope="col">Field</th><th scope="col">Missing</th>{#each Object.values(reasons) as reason}<th scope="col">{reason}</th>{/each}</tr></thead>
        <tbody>{#each numericFields(spec) as field}
          <tr><th scope="row">{field}{#if profile.header} · <bdi>{display(profile.firstRow - 1, field)}</bdi>{/if}</th><td>{profile.missing?.[field] ?? 0}</td>
            {#each Object.keys(reasons) as reason}<td>{profile.excluded?.[field]?.[reason] ?? 0}</td>{/each}
          </tr>
        {/each}</tbody>
      </table>
    </div>
    <p data-selectable>{spec.engine} · Version {result.version} · Source fingerprint {profile.fingerprint}</p>
  </details>
  {#if spec.showAs === 'running'}<p>Running totals follow displayed rows in each column. Subtotals and grand totals use the original aggregates.</p>{/if}
  {#if regression}
    <p>Model · Y ({spec.values?.[1]}) = intercept + slope × X ({spec.values?.[0]}). Select an included count for fitted values, residuals and influence diagnostics.</p>
  {:else}
    <p>Select an included count to inspect its contributing rows.</p>
  {/if}
  {@render pager(page.offset, rows.length, result.total, false)}
  <div class="scroll">
    <table data-selectable aria-label="Analysis results">
      <thead><tr>
        {#if groups.length}<th scope="col">Rows · {groups.join(', ')}</th>{/if}
        {#if columns.length}<th scope="col">Columns · {columns.join(', ')}</th>{/if}
        <th scope="col">{regression ? 'X → Y' : 'Field'}</th><th scope="col">Measure</th><th scope="col">{spec.showAs === 'percent' ? '% of total' : 'Estimate'}</th>
        <th scope="col">Included</th><th scope="col">Missing</th><th scope="col">Status</th>
      </tr></thead>
      <tbody>
        {#each rows as row, i}
          <tr>
            {#if groups.length}<td><bdi>{groupLabel(row.group, groups)}</bdi></td>{/if}
            {#if columns.length}<td><bdi>{groupLabel(row.column, columns)}</bdi></td>{/if}
            <th scope="row" class:pair={regression}><bdi>{row.field}</bdi>{row.other ? (regression ? ' → ' : ' × ') + row.other : ''}</th>
            <td>{metricLabel(row.metric)}{row.metric === 'percentile' ? ' · ' + spec.quantile : ''}</td>
            <td>{row.estimate ?? '—'}</td>
            <td>{#if row.count}
              <button type="button" class="ghost sm" aria-label={'Result ' + (page.offset + i + 1) + ' · Inspect ' + row.count + ' included rows'}
                onclick={() => onpage({ offset: page.offset, resultIndex: page.offset + i })}>{row.count}</button>
            {:else}0{/if}</td>
            <td>{row.missing}</td><td class:warning={row.status !== 'ok'}>{statusLabel(row.status)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  label { display: flex; align-items: center; gap: 6px; font-size: var(--fs-12); margin-block-end: 8px; }
  p, .page, summary { margin: 0 0 8px; font-size: var(--fs-12); line-height: 1.5; }
  p { color: var(--muted); }
  summary, button { cursor: pointer; color: var(--accent); }
  button:focus-visible, summary:focus-visible { text-decoration: underline; background: var(--hover); }
  .page { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-weight: 600; }
  .page span { margin-inline-end: auto; }
  .scroll { overflow: auto; max-block-size: 48vh; border: 1px solid var(--line); border-radius: var(--r-control); }
  details .scroll { margin-block-end: 6px; max-block-size: 20vh; }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); overflow-wrap: normal; }
  th, td { text-align: end; padding: 5px 7px; }
  th:first-child, td:first-child { text-align: start; }
  bdi { display: inline-block; min-inline-size: min(4ch, 100%); max-inline-size: 22ch; overflow-wrap: anywhere; }
  thead th { position: sticky; inset-block-start: 0; z-index: 1; background: var(--chrome); font-weight: 600; }
  tbody tr + tr > * { border-block-start: 1px solid var(--line); }
  tbody tr:hover, tbody tr:focus-within { background: var(--hover); }
  th.pair, .regression td { white-space: nowrap; }
  th.pair bdi { min-inline-size: 0; }
  .regression thead bdi { min-inline-size: 6ch; }
  .regression th:first-child { position: sticky; inset-inline-start: 0; background: var(--paper); }
  .regression thead th:first-child { z-index: 2; background: var(--chrome); }
  .warning { color: var(--warning); }
</style>
