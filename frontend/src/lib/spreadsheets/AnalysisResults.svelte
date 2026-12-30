<script lang="ts">
  import { Button, Checkbox, Select } from '../ui'
  import { analysisLimit, groupLabel, metricLabel, numericFields, statusLabel, type AnalysisPage, type AnalysisResult } from './analysis'
  import { formatForecastTime, type ForecastPanelState } from './analysisForecast'
  import { visualDrillPage, visualGroupKey, visualGroupLabel, visualGroups, type VisualGroup, type VisualPanelState } from './analysisMatrix'
  import AnalysisMatrix from './AnalysisMatrix.svelte'
  import { lazy } from '../lazy.svelte'
  import { isSpecialistMethod } from './analysisSpecialist'

  const forecastView = lazy(() => import('./ForecastView.svelte'))
  const inferenceView = lazy(() => import('./InferenceView.svelte'))
  const specialistView = lazy(() => import('./SpecialistView.svelte'))
  import { columnIndex } from './refs'
  import type { SheetController } from './controller.svelte'

  let { result, page, ctl, onpage, onjump, visual, onvisualgroup, onvisualstop, onvisualretry, forecast, onforecaststop, onforecastretry }: {
    result: AnalysisResult; page: AnalysisPage; ctl: SheetController
    onpage: (page: AnalysisPage) => void; onjump: (row: number) => void
    visual?: VisualPanelState
    onvisualgroup?: (group: VisualGroup) => void
    onvisualstop?: () => void
    onvisualretry?: () => void
    forecast?: ForecastPanelState
    onforecaststop?: () => void
    onforecastretry?: () => void
  } = $props()
  const spec = $derived(result.spec)
  const summary = $derived(spec.method === 'summary')
  const regression = $derived(spec.method === 'regression')
  const model = $derived(spec.method === 'model')
  const isForecast = $derived(spec.method === 'forecast')
  const isHypothesis = $derived(spec.method === 'hypothesis')
  const isSpecialist = $derived(isSpecialistMethod(spec.method))
  $effect(() => {
    if (isForecast) void forecastView.load()
    else if (isHypothesis) void inferenceView.load()
    else if (isSpecialist) void specialistView.load()
  })
  const crosstab = $derived(spec.method === 'crosstab')
  const correlation = $derived(spec.method === 'correlation')
  const diagnostics = $derived(regression || model)
  const forecastRows = $derived(
    forecast?.rows ??
      (isForecast && result.offset === 0 && (result.results?.length ?? 0) === result.total
        ? result.results ?? undefined
        : undefined),
  )
  const availableGroups = $derived(visualGroups(result))
  const supportsVisual = $derived((summary || correlation) && availableGroups.length > 0)
  const activeGroupKey = $derived(
    visual && availableGroups.some(item => item.key === visual.groupKey)
      ? visual.groupKey
      : availableGroups[0]?.key ?? '',
  )
  const visualData = $derived(visual?.data ?? result.visual ?? undefined)
  const percentages = $derived(spec.showAs === 'percent' && result.results?.some(r => r.raw != null || r.denominator != null))
  const diagnosticFields = $derived([
    ['fitted', 'Fitted'], ['residual', 'Residual'], ['leverage', 'Leverage'],
    ['standardized', 'Standardized residual'], ['cookDistance', 'Cook’s distance'],
    ...(model ? [['scaleLocation', 'Scale–location'], ['qqNormal', 'Normal quantile'],
      ['meanLower95', 'Mean lower 95%'], ['meanUpper95', 'Mean upper 95%']] as const : []),
    ...(model && spec.model?.family === 'linear'
      ? [['predictionLower95', 'Prediction lower 95%'], ['predictionUpper95', 'Prediction upper 95%']] as const : []),
  ] as const)
  let full = $state(false)
  const profile = $derived(result.profile)
  const groups = $derived(crosstab ? [...(spec.groups ?? []), spec.values![0]] : spec.groups ?? [])
  const columns = $derived(crosstab ? [spec.values![1]] : spec.columns ?? [])
  const rows = $derived(result.results ?? [])
  const selected = $derived(page.resultIndex !== undefined ? rows[page.resultIndex - page.offset] : undefined)
  const source = $derived(result.sourceRows ?? [])
  const inputs = $derived([...new Set([
    ...(spec.values ?? []),
    ...(spec.multivariate?.groupFold ? [spec.multivariate.groupFold] : []),
    ...(spec.survival?.time ? [spec.survival.time] : []),
    ...(spec.survival?.event ? [spec.survival.event] : []),
    ...numericFields(spec),
  ])])
  const sourceFields = $derived([...new Set([
    ...(spec.groups ?? []),
    ...(spec.mixed?.group ? [spec.mixed.group] : []),
    ...(spec.columns ?? []),
    ...(spec.inference?.pairId ? [spec.inference.pairId] : []),
    ...(spec.multivariate?.groupFold ? [spec.multivariate.groupFold] : []),
    ...inputs,
  ])])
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
      <Button variant="ghost" size="sm" class="analysis-action" disabled={!offset} onclick={() => go(Math.max(0, offset - step))}>Previous</Button>
      <Button variant="ghost" size="sm" class="analysis-action" disabled={offset + count >= total} onclick={() => go(offset + count)}>Next</Button>
    {/if}
  </div>
{/snippet}

{#if (!isHypothesis && !isSpecialist) || selected}
  {#each result.warnings ?? [] as warning}<p class="warning" role="status" data-selectable>{warning}</p>{/each}
{/if}
{#if selected}
  <Button variant="ghost" size="sm" class="analysis-action" onclick={() => onpage({ offset: page.offset })}>Back to results</Button>
  <p data-selectable>
    {#if isForecast && selected.forecast}
      Forecast · <span dir="ltr">H{selected.forecast.horizon}</span> (<span dir="ltr">{formatForecastTime(selected.forecast.time, spec.forecast?.grain)}</span>) · Full-fit contributing rows
    {:else}
      {metricLabel(selected.metric, spec.method)} · <bdi>{selected.field}</bdi>{selected.other ? (diagnostics ? ' → ' : ' × ') + selected.other : ''}
      {#if groups.length} · <bdi>{groupLabel(selected.group, groups)}</bdi>{/if}
      {#if columns.length} · <bdi>{groupLabel(selected.column, columns)}</bdi>{/if}
    {/if}
  </p>
  <p>{isForecast ? 'All non-empty worksheet rows contributing to the final fit (including duplicates aggregated into a period). ' : ''}Choose a row to close the preview and select its source. Unsaved recipe edits will be discarded.</p>
  {#if diagnostics}
    <p>{model && spec.model?.family !== 'linear' ? 'Standardized residuals use Pearson residuals and influence uses the final linearization.' : 'Standardized residuals are internally studentized.'} Cook’s distance measures influence. A dash means the diagnostic is unavailable.</p>
    {#if model}<p>Scale–location is the square root of the absolute standardized residual. Normal quantiles follow residual rank. Intervals are pointwise.</p>{/if}
    <label><Checkbox bind:checked={full} /> Full precision</label>
  {/if}
  {@render pager(page.sourceOffset ?? 0, source.length, result.sourceCount ?? 0, true)}
  <div class="scroll">
    <table class:regression={diagnostics} data-selectable aria-label="Contributing source rows">
      <thead><tr>
        <th scope="col">Row</th>
        {#each sourceFields as field}<th scope="col">{field}{#if profile.header} · <bdi>{display(profile.firstRow - 1, field)}</bdi>{/if}</th>{/each}
        {#if diagnostics}
          {#each diagnosticFields as [, title]}<th scope="col">{title}</th>{/each}
          <th scope="col">Status</th>
        {/if}
      </tr></thead>
      <tbody>
        {#each source as row, i}
          {@const diagnostic = result.diagnostics?.[i]}
          <tr>
            <th scope="row"><Button variant="ghost" size="sm" class="analysis-action" onclick={() => onjump(row)}>{ctl.hiddenRows.has(row - 1) ? 'Clear filter · ' : ''}{row}</Button></th>
            {#each sourceFields as field}<td title={field + row}><bdi>{display(row, field)}</bdi></td>{/each}
            {#if diagnostics && diagnostic}
              {#each diagnosticFields as [field]}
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
    <p>Missing or invalid inputs by field, before combining fields or applying weights. Includes filtered rows.</p>
    <div class="scroll">
      <table data-selectable aria-label="Missing values by field">
        <thead><tr><th scope="col">Field</th><th scope="col">Missing</th>{#each Object.values(reasons) as reason}<th scope="col">{reason}</th>{/each}</tr></thead>
        <tbody>{#each inputs as field}
          <tr><th scope="row">{field}{#if profile.header} · <bdi>{display(profile.firstRow - 1, field)}</bdi>{/if}</th><td>{profile.missing?.[field] ?? 0}</td>
            {#each Object.keys(reasons) as reason}<td>{profile.excluded?.[field]?.[reason] ?? 0}</td>{/each}
          </tr>
        {/each}</tbody>
      </table>
    </div>
    <p data-selectable>{spec.engine} · Version {result.version} · Source fingerprint {profile.fingerprint}</p>
  </details>
  {#if isForecast}
    {#if forecast?.loading}
      <div class="visual-status" role="status">
        <span>Loading forecast horizons{forecast.total > 0 ? ` · ${forecast.loaded} of ${forecast.total}` : ''}…</span>
        {#if onforecaststop}<Button variant="ghost" size="sm" class="analysis-action" onclick={onforecaststop}>Stop</Button>{/if}
      </div>
    {:else if forecast?.error}
      <div class="visual-status" role="alert">
        <span class="warning">{forecast.error}</span>
        {#if onforecastretry}<Button variant="ghost" size="sm" class="analysis-action" onclick={onforecastretry}>Retry</Button>{/if}
      </div>
    {:else if forecastRows?.length}
      {#if forecastView.component}
        {@const ForecastView = forecastView.component}
        <ForecastView {result} rows={forecastRows} {ctl} onselect={onpage} />
      {:else}
        <p role="status">Loading forecast view…</p>
      {/if}
    {/if}
  {:else if isHypothesis}
    {#if inferenceView.component}
      {@const InferenceView = inferenceView.component}
      <InferenceView {result} {page} {onpage} />
    {:else}
      <p role="status">Loading inference view…</p>
    {/if}
  {:else if isSpecialist}
    {#if specialistView.component}
      {@const SpecialistView = specialistView.component}
      <SpecialistView {result} {page} {ctl} {onpage} />
    {:else}
      <p role="status">Loading specialist view…</p>
    {/if}
  {:else}
  {#if supportsVisual}
    {#if groups.length && availableGroups.length > 1}
      <div class="visual-bar">
        <label><span>Chart group</span>
          <Select aria-label="Chart group" value={activeGroupKey} onchange={e => {
            const chosen = availableGroups.find(item => item.key === e.currentTarget.value)
            if (chosen) onvisualgroup?.(chosen)
          }}>
            {#each availableGroups as item}
              <option value={item.key}>{item.label}</option>
            {/each}
          </Select>
        </label>
      </div>
    {/if}
    {#if visual?.loading}
      <div class="visual-status" role="status">
        <span>Loading charts{visual.total > 0 ? ` · ${visual.loaded} of ${visual.total} rows` : ''}…</span>
        {#if onvisualstop}<Button variant="ghost" size="sm" class="analysis-action" onclick={onvisualstop}>Stop</Button>{/if}
      </div>
    {:else if visual?.error}
      <div class="visual-status" role="alert">
        <span class="warning">{visual.error}</span>
        {#if onvisualretry}<Button variant="ghost" size="sm" class="analysis-action" onclick={onvisualretry}>Retry</Button>{/if}
      </div>
    {:else if visualData}
      <AnalysisMatrix result={{ ...result, visual: visualData }} onselect={index => onpage(visualDrillPage(index, analysisLimit))} />
    {/if}
  {/if}
  {#if spec.showAs === 'running'}<p>Running totals follow displayed rows in each column. Subtotals and grand totals use the original aggregates.</p>{/if}
  {#if model}
    <p>Outcome {spec.values?.[0]} · Select an included count for fitted values, intervals and influence diagnostics.</p>
  {:else if regression}
    <p>Model · Y ({spec.values?.[1]}) = intercept + slope × X ({spec.values?.[0]}). Select an included count for fitted values, residuals and influence diagnostics.</p>
  {:else}
    <p>Select an included count to inspect its contributing rows.</p>
  {/if}
  {@render pager(page.offset, rows.length, result.total, false)}
  <div class="scroll">
    <table class:grouped={crosstab || spec.method === "pivot"} data-selectable aria-label="Analysis results">
      <thead><tr>
        {#if groups.length}<th scope="col">Rows · {groups.join(', ')}</th>{/if}
        {#if columns.length}<th scope="col">Columns · {columns.join(', ')}</th>{/if}
        <th scope="col">{model ? 'Term → outcome' : regression ? 'X → Y' : 'Field'}</th><th scope="col">Measure</th><th scope="col">{spec.showAs === 'percent' ? '% of total' : 'Estimate'}</th>
        {#if percentages}<th scope="col">Raw</th><th scope="col">Denominator</th>{/if}
        {#if correlation}<th scope="col">Frequency</th>{/if}
        <th scope="col">Included</th><th scope="col">Missing</th><th scope="col">Status</th>
      </tr></thead>
      <tbody>
        {#each rows as row, i}
          <tr>
            {#if groups.length}
              <td>
                {#if supportsVisual && onvisualgroup}
                  {@const rowGroup = row.group ?? []}
                  {@const rowGroupKey = visualGroupKey(rowGroup)}
                  {@const active = activeGroupKey === rowGroupKey}
                  <Button variant="ghost" size="sm" class="group-pick analysis-action" aria-pressed={active}
                    title={active ? 'Showing charts for this group' : 'Show charts for this group'}
                    onclick={() => onvisualgroup({ key: rowGroupKey, label: visualGroupLabel(rowGroup, groups), group: [...rowGroup], index: page.offset + i })}>
                    <bdi>{groupLabel(row.group, groups)}</bdi>
                  </Button>
                {:else}
                  <bdi>{groupLabel(row.group, groups)}</bdi>
                {/if}
              </td>
            {/if}
            {#if columns.length}<td><bdi>{groupLabel(row.column, columns)}</bdi></td>{/if}
            <th scope="row" class:pair={regression || correlation || crosstab} class:term={model}><bdi>{row.field}</bdi>{row.other ? (diagnostics ? ' → ' : ' × ') + row.other : ''}</th>
            <td>{metricLabel(row.metric, spec.method)}{row.metric === 'percentile' ? ' · ' + spec.quantile : ''}</td>
            <td>{row.estimate ?? '—'}</td>
            {#if percentages}<td>{row.raw ?? '—'}</td><td>{row.denominator ?? '—'}</td>{/if}
            {#if correlation}<td>{row.frequency ?? 0}</td>{/if}
            <td>{#if row.count}
              <Button variant="ghost" size="sm" class="analysis-action" aria-label={'Result ' + (page.offset + i + 1) + ' · Inspect ' + row.count + ' included rows'}
                onclick={() => onpage({ offset: page.offset, resultIndex: page.offset + i })}>{row.count}</Button>
            {:else}0{/if}</td>
            <td>{row.missing}</td><td class:warning={row.status !== 'ok' || row.constantX || row.constantY}>
              {#if row.constantX || row.constantY}
                {#if row.status !== 'ok' && row.status !== 'constant'}{statusLabel(row.status)} · {/if}
                Constant {[row.constantX && row.field, row.constantY && row.other].filter(Boolean).join(', ')}
              {:else}{statusLabel(row.status)}{/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {/if}
{/if}

<style>
  label { display: flex; align-items: center; gap: 6px; font-size: var(--fs-12); margin-block-end: 8px; }
  p, .page, summary { margin: 0 0 8px; font-size: var(--fs-12); line-height: 1.5; }
  p { color: var(--muted); }
  summary, :global(button.analysis-action) { cursor: pointer; color: var(--accent); }
  :global(button.analysis-action:focus-visible), summary:focus-visible { text-decoration: underline; background: var(--hover); }
  .visual-bar { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; margin-block-end: 8px; font-size: var(--fs-12); color: var(--muted); }
  .visual-bar label { margin: 0; gap: 6px; }
  .visual-bar :global(select) { min-block-size: var(--h-compact); padding-block: 2px; padding-inline: 8px 26px; font-size: var(--fs-12); border-color: var(--bezel); max-inline-size: min(260px, 100%); }
  .visual-status { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; padding: 8px 10px; margin-block-end: 12px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); font-size: var(--fs-12); color: var(--muted); }
  .visual-status span { margin-inline-end: auto; overflow-wrap: anywhere; }
  .scroll :global(.group-pick) { justify-content: start; text-align: start; min-block-size: 24px; padding: 2px 6px; font-size: inherit; font-weight: 400; color: var(--ink); white-space: normal; }
  .scroll :global(.group-pick bdi) { min-inline-size: 11ch; }
  .scroll :global(.group-pick[aria-pressed='true']) { background: var(--selection); color: var(--accent); font-weight: 600; }
  .scroll :global(.group-pick:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
  .page { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-weight: 600; }
  .page span { margin-inline-end: auto; }
  .scroll { overflow: auto; max-block-size: 48vh; border: 1px solid var(--line); border-radius: var(--r-control); }
  details .scroll { margin-block-end: 6px; max-block-size: 20vh; }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); overflow-wrap: normal; }
  th, td { text-align: end; padding: 5px 7px; }
  th:first-child, td:first-child { text-align: start; }
  bdi { display: inline-block; min-inline-size: min(4ch, 100%); max-inline-size: 22ch; overflow-wrap: anywhere; }
  thead th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--chrome); font-weight: 600; }
  tbody tr + tr > * { border-block-start: 1px solid var(--line); }
  tbody tr:hover, tbody tr:focus-within { background: var(--hover); }
  th.pair, .regression td { white-space: nowrap; }
  th.pair bdi, th.term bdi { min-inline-size: 0; }
  th.term { min-inline-size: 13ch; }
  .grouped td bdi { min-inline-size: 11ch; }
  .regression thead bdi { min-inline-size: 6ch; }
  .regression th:first-child { position: sticky; inset-inline-start: 0; background: var(--paper); }
  .regression thead th:first-child { z-index: var(--z-dock); background: var(--chrome); }
  .warning { color: var(--warning); }
</style>
