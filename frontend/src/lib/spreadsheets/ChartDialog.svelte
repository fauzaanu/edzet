<script lang="ts">
  import { Button, Checkbox, ColorInput, Input, Select } from '../ui'
  import { tick, untrack } from 'svelte'
  import DistributionFields, { distributionDraft, prepareDistribution } from './DistributionFields.svelte'
  import GraphFields, { graphDraft } from './GraphFields.svelte'
  import { isGraphChart, normalizeGraphOptions, type GraphOptions } from './chartGraph'
  import MapFields, { mapDraft } from './MapFields.svelte'
  import { isMapChart, normalizeMapOptions, type MapOptions } from './chartMap'
  import type { MapCameraPatch } from './MapView.svelte'
  import HierarchyFields, { hierarchyDraft } from './HierarchyFields.svelte'
  import { isHierarchyChart, normalizeHierarchyOptions, type HierarchyOptions } from './chartHierarchy'
  import MarketFields, { marketDraft } from './MarketFields.svelte'
  import StageFields from './StageFields.svelte'
  import XYFields from './XYFields.svelte'
  import { xyChart } from './chartXY'
  import ChartView from './ChartView.svelte'
  import { chartLayers, patchSeries, type ChartSeries } from './chartLayers'
  import { stackable, stackingFor } from './chartStacks'
  import { CHART_SCHEMA } from './chartRegistry'
  import ChartScaleFields from './ChartScaleFields.svelte'
  import { appliedScale, supportsScale, type ChartScale } from './chartScale'
  import ChartStyleFields from './ChartStyleFields.svelte'
  import { chartPalette, pointFields, type ChartPoint } from './chartStyle'
  import { CHART_TYPES, chartSheetIndex, chartType, liveChart } from './chart'
  import type { SheetController } from './controller.svelte'
  import { supportsElapsed } from './chartElapsed'
  import { ChartReview } from './chartReview.svelte'
  import { chartSource } from './chartSource'
  import { columnName, rangeCols, rangeRef } from './refs'
  import { clampRange, MAX_CELL_TEXT, saveChart, sheetsOf, type Chart, type Workbook } from './workbook'

  let { ctl, chart, documentId, version, baseline, conflict, ondone }: {
    ctl: SheetController; chart?: Chart; documentId: string; version: number; baseline?: Workbook
    conflict: boolean; ondone: (saved?: boolean) => void
  } = $props()

  // Snapshot the target. A remote reload or sheet switch must not redirect an open editor.
  const initial = untrack(() => chart)
  const sheet = untrack(() => ctl.sheet)
  const index = untrack(() => ctl.sheetIndex)
  const originalRange = initial?.range ?? untrack(() => rangeRef(clampRange(sheet, ctl.range)))
  let type = $state(chartType(initial?.type ?? '') ?? 'column')
  let picker = $state(false)
  let query = $state('')
  let trigger: HTMLElement
  const selectedType = $derived(CHART_TYPES.find(item => item.value === type))
  const choices = $derived(CHART_TYPES.filter(item =>
    [
      item.label, item.value, item.family, item.variant,
      item.value === 'stock' ? 'candles candlestick volume' : '',
      item.family === 'graph' ? 'nodes edges links flow' : '',
      item.family === 'map' ? 'geo choropleth projection marker arc coordinates geojson offline' : '',
      item.family === 'hierarchy' ? 'treemap sunburst tree parent path drill' : '',
    ].join(' ').toLowerCase().includes(query.trim().toLowerCase())))
  let stacking = $state(untrack(() => stackingFor(type, initial?.type === 'combo' ? undefined : initial?.stacking)))
  let stackAreas = $state(initial?.type === 'combo' && initial.stacking === 'stacked')
  const mode = $derived(type === 'combo' ? (stackAreas ? 'stacked' : 'grouped') : stacking)
  let spacing = $state(initial?.spacing || 'category')
  let axis = $state<ChartScale>({ ...initial?.scale })
  const scale = $derived(appliedScale(axis, type, stacking))
  let theme = $state(initial?.theme ?? '')
  let points = $state<ChartPoint[]>(initial?.points?.slice() ?? [])
  let radarStyle = $state(initial?.radar || 'plain')
  const radar = $derived(type === 'radar' ? radarStyle : undefined)
  let marketForm = $state.raw(marketDraft(initial?.market))
  const market = $derived(type === 'stock' ? marketForm : undefined)
  let graphForm = $state.raw<GraphOptions>(untrack(() => isGraphChart(type) ? graphDraft(type, initial?.graph) : {}))
  const graph = $derived(isGraphChart(type) ? normalizeGraphOptions(type, graphForm) : undefined)
  let mapForm = $state.raw<MapOptions>(untrack(() => isMapChart(type) ? mapDraft(type, initial?.map) : {}))
  const map = $derived(isMapChart(type) ? normalizeMapOptions(type, mapForm) : undefined)
  let hierarchyForm = $state.raw<HierarchyOptions>(untrack(() => isHierarchyChart(type) ? hierarchyDraft(initial?.hierarchy) : {}))
  const hierarchy = $derived(isHierarchyChart(type) ? normalizeHierarchyOptions(hierarchyForm) : undefined)
  let subtotalCells = $state.raw<string[]>(initial?.subtotals?.slice() ?? [])
  const stages = $derived(type === 'waterfall' || type === 'funnel')
  const subtotals = $derived(type === 'waterfall' && subtotalCells.length ? subtotalCells : undefined)
  let distributionForm = $state(distributionDraft(initial?.distribution))
  let showMarkers = $state(!initial?.hideMarkers)
  const originalSource = untrack(() => {
    const tab = chartSheetIndex(ctl, initial?.sourceSheet)
    if (tab === null) return initial?.sourceSheet ?? ''
    return tab === index ? '' : ctl.sheets[tab].name
  })
  let sourceSheet = $state(originalSource)
  const missingSource = $derived(chartSheetIndex(ctl, sourceSheet) === null)
  let target = $state(originalRange)
  let title = $state(initial?.title ?? '')
  let description = $state(initial?.description ?? '')
  let extend = $state(!!initial?.extend)
  let direction = $state(initial?.orientation === 'rows' ? 'rows' : 'columns')
  const rowSeries = $derived(!!selectedType?.options.rowSeries && direction === 'rows')
  const orientation = $derived(rowSeries ? 'rows' : undefined)
  let headers = $state(initial?.headers || 'auto')
  let primaryTitle = $state(initial?.primaryTitle ?? '')
  let secondaryTitle = $state(initial?.secondaryTitle ?? '')
  const originalSeries = (kind: string) => initial?.type === kind ? initial.series ?? [] : []
  let overrides = $state.raw<ChartSeries[]>(originalSeries('combo'))
  let scatter = $state.raw<ChartSeries[]>(originalSeries('scatter'))
  let bubble = $state.raw<ChartSeries[]>(originalSeries('bubble'))
  let selectedColumn = $state('')
  const stale = $derived(ctl.sheet !== sheet)
  const source = $derived(chartSource(target, xyChart(type), rowSeries))
  const range = $derived(source.range)
  const sourceHint = $derived.by(() => {
    if (type === 'radar') return 'Select 3–64 spoke labels in the first column and up to 12 value columns. Missing points leave gaps.'
    if (type === 'stock') return 'Select labels first, then 3–5 price and volume columns in any order. Include up to 512 observations.'
    if (type === 'network') return 'Select source and target columns with an optional weight column. Skip columns with A1:B20,E1:E20.'
    if (type === 'sankey') return 'Select source, target and nonnegative weight columns for directed flows.'
    if (type === 'alluvial') return 'Select 2–64 ordered stage columns and a nonnegative weight column.'
    if (type === 'chord') return 'Select source, target and nonnegative weight columns for circular relationships.'
    if (type === 'geomap') return 'Select a region key column with optional value, category and label columns. Skip columns with A1:B20,E1:E20.'
    if (type === 'markermap') return 'Select latitude and longitude columns (or a region key column) with optional value, size and label columns.'
    if (type === 'arcmap') return 'Select From/To region keys or From/To Lat & Lon columns with optional weight and label columns.'
    if (isHierarchyChart(type)) return 'Select Node ID, optional Parent ID (or path separator), nonnegative Value, and optional Label columns.'
    if (stages) return 'Use one value column with optional labels to its left. Choose up to 128 stages.'
    if (type === 'box') return 'One box per column. Skip columns with A1:A10,C1:D10.'
    if (type === 'histogram' || type === 'pareto') return 'Use one numeric column, such as B1:B20.'
    if (rowSeries) return 'Use one rectangle. The first row supplies labels when the range has multiple rows.'
    return xyChart(type) ? 'Use one rectangle for all series.' : 'Skip columns with A1:A10,C1:D10. Keep the same rows.'
  })
  const prepared = $derived(prepareDistribution(type, distributionForm, range ? range.columns?.length ?? rangeCols(range) : 0))
  const distribution = $derived(prepared.options)
  const data = $derived(range && !stale && !prepared.problem ? liveChart(ctl, range, headers, type, initial?.legacy, { radar, market, graph, map, hierarchy, subtotals, distribution, extend, orientation, sourceSheet, spacing, hideMarkers: !showMarkers }) : null)

  const selected = $derived(data?.series.find(s => s.column === selectedColumn) ?? data?.series[0])
  const active = $derived(overrides.find(s => s.column === selected?.column))
  const stackedArea = $derived(type === 'combo' && stackAreas && active?.mark === 'area')
  const series = $derived.by(() => {
    if (type === 'scatter') return scatter
    if (type === 'bubble') return bubble
    if (type === 'combo') return overrides.filter(s => data?.series.some(field => field.column === s.column))
  })
  const fields = $derived(data && !rowSeries ? pointFields(type, data, !!range && range.start.col !== range.end.col) : [])
  const applied = $derived(points.filter(point => fields.some(field => field.column === point.column)))
  const palette = $derived(chartPalette(theme))
  const plot = $derived(data ? chartLayers(data, type, series, mode, theme, applied, scale) : null)
  const defaultColor = $derived(palette[(selected && data ? data.series.indexOf(selected) : 0) % palette.length])

  function patch(change: Partial<ChartSeries>) {
    if (selected) overrides = patchSeries(overrides, selected.column, change)
  }

  const id = initial?.id ?? crypto.randomUUID()
  const spec = $derived.by((): Chart | undefined => {
    if ((rowSeries && points.length) || !source.range || !data || data.problem || plot?.invalid || stale || conflict) return
    return {
      ...initial, id, schema: CHART_SCHEMA, type, headers, orientation, extend: extend || undefined,
      radar, market, graph, map, hierarchy, subtotals, distribution, scale, theme: theme || undefined, points: applied.length ? applied : undefined,
      spacing: supportsElapsed(type) ? spacing : undefined,
      hideMarkers: type === 'line' && !showMarkers ? true : undefined,
      stacking: (stackable(type) || type === 'combo') && mode !== 'grouped' ? mode : undefined,
      series: series?.length ? series : undefined,
      primaryTitle: type === 'combo' || xyChart(type) ? primaryTitle.trim() || undefined : undefined,
      secondaryTitle: type === 'combo' || xyChart(type) ? secondaryTitle.trim() || undefined : undefined,
      sourceSheet: data.sourceSheet, range: source.ref, title: title.trim() || undefined, description: description.trim() || undefined, legacy: undefined,
    }
  })
  let refresh = $state(0)
  const review = $derived.by(() => {
    void refresh
    if (!spec || !plot || !data) return
    const changes = baseline ? { saved: baseline, current: ctl.wb } : {}
    return new ChartReview({ id: documentId, version, sheet: sheet.name, spec, ...changes }, data, plot)
  })
  $effect(() => review?.start())
  const disabled = $derived(ctl.locked || !review?.profile || review.busy || !!review.problem)

  function apply(event: SubmitEvent) {
    event.preventDefault()
    const next = $state.snapshot(spec)
    if (!next || disabled) return
    ctl.change(wb => saveChart(sheetsOf(wb)[index], next, !!initial))
    ondone(true)
  }

  function reset() {
    type = chartType(initial?.type ?? '') ?? 'column'
    picker = false
    query = ''
    stacking = stackingFor(type, initial?.type === 'combo' ? undefined : initial?.stacking)
    stackAreas = initial?.type === 'combo' && initial.stacking === 'stacked'
    spacing = initial?.spacing || 'category'
    axis = { ...initial?.scale }
    radarStyle = initial?.radar || 'plain'
    marketForm = marketDraft(initial?.market)
    graphForm = isGraphChart(type) ? graphDraft(type, initial?.graph) : {}
    mapForm = isMapChart(type) ? mapDraft(type, initial?.map) : {}
    hierarchyForm = isHierarchyChart(type) ? hierarchyDraft(initial?.hierarchy) : {}
    subtotalCells = initial?.subtotals?.slice() ?? []
    distributionForm = distributionDraft(initial?.distribution)
    theme = initial?.theme ?? ''
    points = initial?.points?.slice() ?? []
    showMarkers = !initial?.hideMarkers
    sourceSheet = originalSource
    target = originalRange
    title = initial?.title ?? ''
    description = initial?.description ?? ''
    extend = !!initial?.extend
    direction = initial?.orientation === 'rows' ? 'rows' : 'columns'
    headers = initial?.headers || 'auto'
    primaryTitle = initial?.primaryTitle ?? ''
    secondaryTitle = initial?.secondaryTitle ?? ''
    selectedColumn = ''
    overrides = originalSeries('combo')
    scatter = originalSeries('scatter')
    bubble = originalSeries('bubble')
  }

  function updateMapCamera(patch: MapCameraPatch) {
    const next = { ...mapForm }
    if (patch.zoom !== undefined) {
      if (patch.zoom === 0) delete next.zoom
      else next.zoom = patch.zoom
    }
    if (patch.centerLon !== undefined) {
      if (patch.centerLon === 0) delete next.centerLon
      else next.centerLon = patch.centerLon
    }
    if (patch.centerLat !== undefined) {
      if (patch.centerLat === 0) delete next.centerLat
      else next.centerLat = patch.centerLat
    }
    mapForm = next
  }

  function resetMapCamera() {
    const next = { ...mapForm }
    delete next.zoom
    delete next.centerLon
    delete next.centerLat
    mapForm = next
  }

  function updateHierarchyRoot(rootId: string) {
    const next = { ...hierarchyForm }
    if (rootId) next.rootId = rootId
    else delete next.rootId
    hierarchyForm = next
  }
</script>

<form class="chart-dialog" onsubmit={apply}>
  <div class="fields" class:combo={type === 'combo' || xyChart(type)}>
    <details class="picker" bind:open={picker}>
      <summary bind:this={trigger}>Chart type · {selectedType?.label}</summary>
      <Input type="search" aria-label="Search chart types" placeholder="Search chart types" bind:value={query}
        onkeydown={event => { if (event.key === 'Enter') event.preventDefault() }} />
      <div class="choices" role="group" aria-label="Chart type">
        {#each choices as item (item.value)}
          <Button variant="ghost" aria-pressed={type === item.value} onclick={() => {
            const prevType = type
            type = item.value
            if (isGraphChart(item.value)) {
              const cols = range
                ? (range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i))
                    .map(c => ({ column: columnName(c), name: '' }))
                : []
              graphForm = graphDraft(item.value, isGraphChart(prevType) ? graphForm : initial?.graph, cols)
            } else if (isMapChart(item.value)) {
              const cols = range
                ? (range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i))
                    .map(c => ({ column: columnName(c), name: '' }))
                : []
              mapForm = mapDraft(item.value, isMapChart(prevType) ? mapForm : initial?.map, cols)
            } else if (isHierarchyChart(item.value)) {
              const cols = range
                ? (range.columns ?? Array.from({ length: rangeCols(range) }, (_, i) => range.start.col + i))
                    .map(c => ({ column: columnName(c), name: '' }))
                : []
              hierarchyForm = hierarchyDraft(isHierarchyChart(prevType) ? hierarchyForm : initial?.hierarchy, cols)
            }
            picker = false
            query = ''
            void tick().then(() => trigger?.focus())
          }}>{item.label}</Button>
        {:else}
          <span role="status">No matching charts</span>
        {/each}
      </div>
    </details>
    {#if stackable(type)}
      <label>Stacking
        <Select aria-label="Stacking" bind:value={stacking}>
          <option value="grouped">{type === 'column' || type === 'horizontal' ? 'Grouped' : 'Unstacked'}</option>
          <option value="stacked">Stacked</option>
          <option value="percent">100% stacked</option>
        </Select>
      </label>
    {/if}
    {#if supportsScale(type, stacking)}
      <ChartScaleFields bind:scale={axis} line={type === 'line'} />
    {/if}
    {#if supportsElapsed(type)}
      <label>Horizontal spacing
        <Select aria-label="Horizontal spacing" bind:value={spacing}>
          <option value="category">Equal spacing</option>
          <option value="elapsed">Elapsed time</option>
        </Select>
      </label>
    {/if}
    {#if type === 'line'}
      <div class="options"><label><Checkbox bind:checked={showMarkers} /> Show line markers</label></div>
    {/if}
    {#if ctl.sheets.length > 1 || missingSource}
      <label>Source sheet
        <Select aria-label="Source sheet" bind:value={sourceSheet}>
          <option value="">This sheet · {sheet.name}</option>
          {#if missingSource}<option value={sourceSheet} disabled>Missing · {sourceSheet}</option>{/if}
          {#each ctl.sheets as tab, i (tab.name)}
            {#if i !== index}<option value={tab.name} dir="auto">{tab.name}</option>{/if}
          {/each}
        </Select>
      </label>
    {/if}
    {#if selectedType?.options.rowSeries}
      <label>Series in
        <Select aria-label="Series in" bind:value={direction}>
          <option value="columns">Columns</option>
          <option value="rows">Rows</option>
        </Select>
      </label>
    {/if}
    <div class="source">
      <label>Range <Input dir="ltr" bind:value={target} aria-describedby="source-hint" /></label>
      <span id="source-hint">{sourceHint}</span>
    </div>
    <div class="source">
      <div class="options"><label><Checkbox bind:checked={extend} aria-describedby={extend ? 'growth-hint' : undefined} /> Extend automatically</label></div>
      {#if extend}
        <span id="growth-hint">Include new {rowSeries ? 'columns' : 'rows'} until the first empty one in the selected range. Formulas count even when they display nothing.</span>
      {/if}
    </div>
    <label>Headers
      <Select aria-label="Headers" bind:value={headers}>
        <option value="auto">Detect automatically</option>
        <option value="first">{rowSeries ? 'Use first column' : 'Use first row'}</option>
        <option value="none">No headers</option>
      </Select>
    </label>
    {#if selectedType?.family === 'distribution'}
      <DistributionFields {type} bind:draft={distributionForm} />
    {:else if stages}
      <StageFields {type} {data} bind:subtotals={subtotalCells} />
    {:else if type === 'radar'}
      <label>Radar style
        <Select aria-label="Radar style" bind:value={radarStyle}>
          <option value="plain">Lines</option>
          <option value="markers">Lines and markers</option>
          <option value="filled">Filled</option>
        </Select>
      </label>
      {#if radarStyle === 'filled' && data?.series.some(s => s.gaps.some(Boolean))}
        <p>Only complete series have a fill.</p>
      {/if}
    {:else if type === 'stock'}
      <MarketFields {data} bind:draft={marketForm} />
    {:else if isGraphChart(type)}
      <GraphFields
        {type}
        columns={data?.graph?.columns ?? []}
        sheets={ctl.sheets.map(s => s.name)}
        sourceSheetName={data?.sheetName ?? (sourceSheet || sheet.name)}
        bind:draft={graphForm}
      />
    {:else if isMapChart(type)}
      <MapFields
        {type}
        columns={data?.map?.columns ?? []}
        summary={review?.profile?.map ?? data?.map?.scene?.summary ?? null}
        bind:draft={mapForm}
      />
    {:else if isHierarchyChart(type)}
      <HierarchyFields
        columns={data?.hierarchy?.columns ?? []}
        allNodes={data?.hierarchy?.allNodes ?? []}
        bind:draft={hierarchyForm}
      />
    {/if}
    <label>Title <Input dir="auto" bind:value={title} maxlength={MAX_CELL_TEXT} placeholder="Optional" /></label>
    {#if data}
      <ChartStyleFields {data} {fields} bind:points bind:theme round={type === 'pie' || type === 'doughnut'} />
      {#if rowSeries && points.length}
        <p class="problem" role="alert">Reset point colors under Colors before using row series, or switch back to columns.</p>
      {:else if applied.length < points.length}
        <p class="problem">Saving this binding will remove colors for points outside it.</p>
      {/if}
    {/if}
    <label>Alt text <Input dir="auto" bind:value={description} maxlength={MAX_CELL_TEXT} placeholder="Describe the chart" /></label>
    {#if xyChart(type)}
      <div class="pair">
        <label>Y axis title <Input dir="auto" bind:value={primaryTitle} maxlength={MAX_CELL_TEXT} /></label>
        <label>X axis title <Input dir="auto" bind:value={secondaryTitle} maxlength={MAX_CELL_TEXT} /></label>
      </div>
      {#if data}
        {#key type}
          <XYFields {data} {palette} {type} {series} change={next => { if (type === 'bubble') bubble = next; else scatter = next }} />
        {/key}
      {/if}
    {:else if type === 'combo'}
      <div class="options"><label><Checkbox bind:checked={stackAreas} /> Stack area series</label></div>
      <div class="pair">
        <label>Left axis title <Input dir="auto" bind:value={primaryTitle} maxlength={MAX_CELL_TEXT} /></label>
        <label>Right axis title <Input dir="auto" bind:value={secondaryTitle} maxlength={MAX_CELL_TEXT} /></label>
      </div>
      {#if data && selected}
        <label class="series">Series
          <Select aria-label="Series" value={selected.column} onchange={event => { selectedColumn = event.currentTarget.value }}>
            {#each data.series as field (field.column)}
              <option value={field.column}>{field.column} · {field.name}</option>
            {/each}
          </Select>
        </label>
        <div class="pair">
          <label>Mark
            <Select aria-label="Mark" value={active?.mark || 'column'} onchange={event => patch({ mark: event.currentTarget.value })}>
              <option value="column">Column</option>
              <option value="line">Line</option>
              <option value="area">Area</option>
            </Select>
          </label>
          <label>Axis
            <Select aria-label="Axis" value={active?.axis || 'primary'} onchange={event => patch({ axis: event.currentTarget.value })}>
              <option value="primary">Left</option>
              <option value="secondary">Right</option>
            </Select>
          </label>
        </div>
        <div class="pair">
          <label>Color
            <ColorInput value={active?.color || defaultColor} oninput={event => patch({ color: event.currentTarget.value })} />
          </label>
          <label>Constant error ±
            <Input type="number" min="0" step="any" placeholder="None" disabled={stackedArea && !active?.error} value={active?.error || ''}
              oninput={event => patch({ error: event.currentTarget.valueAsNumber || undefined })} />
          </label>
        </div>
        <div class="options">
          <label><Checkbox disabled={stackedArea && !active?.trend} checked={!!active?.trend} onchange={event => patch({ trend: event.currentTarget.checked })} /> Linear trend</label>
          <Button variant="ghost" size="sm" disabled={!active} onclick={() => { overrides = overrides.filter(s => s.column !== selected?.column) }}>Reset series</Button>
        </div>
      {/if}
    {/if}
  </div>
  {#if data && plot}
    <div class="preview">
      <ChartView
        {data}
        {type}
        {title}
        {description}
        {plot}
        {review}
        {theme}
        {primaryTitle}
        {secondaryTitle}
        onmapcamera={isMapChart(type) ? updateMapCamera : undefined}
        onmapresetcamera={isMapChart(type) ? resetMapCamera : undefined}
        onhierarchyroot={isHierarchyChart(type) ? updateHierarchyRoot : undefined}
      />
      {#if conflict}
        <p class="problem" role="alert">The workbook changed elsewhere. Resolve the conflict before editing charts.</p>
      {:else if review?.problem}
        <p class="problem" role="alert">{review.problem}</p>
        <Button variant="ghost" size="sm" onclick={() => refresh++}>Refresh preview</Button>
      {:else if review?.busy && !review?.graphLoading && !review?.mapLoading && !review?.hierarchyLoading}
        <p class="checking" role="status">Checking chart data…</p>
      {/if}
    </div>
  {:else}
    <p class="empty" role="alert">{stale ? 'The sheet changed. Reopen the chart to continue.' : missingSource ? 'Source sheet unavailable. Choose another sheet to reconnect this chart.' : source.problem || prepared.problem}</p>
  {/if}
  <div class="actions">
    <Button variant="ghost" onclick={reset}>Reset</Button>
    <Button onclick={() => ondone()}>Cancel</Button>
    <Button variant="primary" type="submit" {disabled}>{initial ? 'Save changes' : 'Insert chart'}</Button>
  </div>
</form>

<style>
  :global(dialog.wide[open]):has(.chart-dialog) { block-size: fit-content; }
  .chart-dialog { display: grid; grid-template-columns: minmax(15rem, 1fr) minmax(0, 2fr); gap: 16px; font-variant-numeric: tabular-nums; }
  .fields { display: grid; align-content: start; gap: 14px; }
  label { display: grid; min-inline-size: 0; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 500; }
  label :global(input), label :global(select) { min-inline-size: 0; inline-size: 100%; min-block-size: var(--h-control); border-color: var(--bezel); font-variant-numeric: tabular-nums; }
  .source { display: grid; gap: 4px; color: var(--muted); font-size: var(--fs-12); min-inline-size: 0; }
  .combo { gap: 9px; }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .series { padding-block-start: 9px; border-block-start: 1px solid var(--line); }
  .options, .options label { display: flex; align-items: center; justify-content: space-between; gap: 5px; }
  .options :global(input) { inline-size: auto; min-block-size: 0; }
  .chart-dialog :global(input[type="color"]) { cursor: pointer; padding: 3px; }
  .picker { min-inline-size: 0; color: var(--muted); font-size: var(--fs-12); }
  .picker summary { color: var(--ink); font-weight: 600; cursor: pointer; padding: 8px 10px; border-radius: var(--r-control); background: var(--surface); }
  .picker summary:focus-visible { text-decoration: underline; }
  .picker :global(input) { margin-block: 6px; inline-size: 100%; }
  .choices { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 2px; }
  .choices :global(button) { justify-content: start; min-block-size: 28px; padding: 4px 8px; font-size: var(--fs-12); white-space: normal; text-align: start; }
  .choices :global(button[aria-pressed="true"]) { background: var(--surface); color: var(--accent); font-weight: 600; }
  .choices span { grid-column: 1 / -1; padding: 4px 8px; }
  .preview, .empty { min-inline-size: 0; padding: 14px; border: 1px solid var(--line); border-radius: var(--r-card); background: var(--paper); overflow-wrap: anywhere; }
  .checking, .problem { margin: 8px 0 0; color: var(--muted); font-size: var(--fs-12); }
  .problem { color: var(--warning); }
  .empty { display: grid; align-content: center; margin: 0; color: var(--muted); text-align: center; font-size: var(--fs-13); }
  .chart-dialog :global(button:focus-visible) { text-decoration: underline; }
  .actions { grid-column: 1 / -1; display: flex; justify-content: flex-end; gap: 8px; padding-block-start: 14px; border-block-start: 1px solid var(--line); }
  @media (max-width: 720px) { .chart-dialog { grid-template-columns: minmax(0, 1fr); } }
</style>
