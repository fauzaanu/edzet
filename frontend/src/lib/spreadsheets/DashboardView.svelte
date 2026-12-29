<script lang="ts">
  import {
    AlertTriangle,
    ArrowDown,
    ArrowUp,
    ArrowUpDown,
    BookmarkCheck,
    ExternalLink,
    Filter,
    Link2,
    Lock,
    RefreshCw,
    RotateCcw,
    SlidersHorizontal,
    X,
  } from '@lucide/svelte'
  import {
    clearSlicerControl,
    describeGaugeArc,
    detectCrossFilterCycle,
    formatAnalysisGroup,
    formatDashboardNumber,
    formatGauge,
    formatScorecard,
    parseAnalysisGroupFilterValue,
    polarPoint,
    setMeasureOverride,
    setNumericRange,
    setPanelSort,
    setTimelineRange,
    summarizeSelectionChips,
    toggleBrushKey,
    toggleSlicerValue,
    typedFilterKey,
    typedFilterLabel,
    type CrossFilterLink,
    type DashboardControl,
    type DashboardControlState,
    type DashboardEvaluation,
    type DashboardPanel,
    type DashboardPanelResult,
    type DashboardSpec,
    type SelectionState,
    type TableResult,
    type TypedFilterValue,
  } from './dashboard'

  let {
    spec,
    evaluation,
    selection,
    modified = false,
    canSaveDefaults,
    busy = false,
    readonly = false,
    error = '',
    onselect,
    onreset,
    onsavedefaults,
    ondrill,
  }: {
    spec: DashboardSpec
    evaluation: DashboardEvaluation | null
    selection: SelectionState
    modified?: boolean
    canSaveDefaults?: boolean
    busy?: boolean
    readonly?: boolean
    error?: string
    onselect: (next: SelectionState) => void
    onreset: () => void
    onsavedefaults?: () => void
    ondrill?: (ref: string, sourceSheet?: string) => void
  } = $props()

  const controls = $derived(spec.controls ?? [])
  const panels = $derived(spec.panels ?? [])
  const links = $derived(spec.links ?? [])
  const cycleCheck = $derived(detectCrossFilterCycle(links))
  const activeEvaluation = $derived(
    evaluation && evaluation.dashboardId === spec.id ? evaluation : null,
  )

  const controlStateMap = $derived.by(() => {
    const map = new Map<string, DashboardControlState>()
    for (const c of activeEvaluation?.controls ?? []) map.set(c.id, c)
    return map
  })

  const panelResultMap = $derived.by(() => {
    const map = new Map<string, DashboardPanelResult>()
    for (const p of activeEvaluation?.panels ?? []) map.set(p.panelId, p)
    return map
  })

  const sourceLinkMap = $derived.by(() => {
    const map = new Map<string, CrossFilterLink[]>()
    for (const link of links) {
      const list = map.get(link.sourcePanelId) ?? []
      list.push(link)
      map.set(link.sourcePanelId, list)
      if (link.direction === 'bidirectional') {
        for (const target of link.targetPanelIds ?? []) {
          const rev = map.get(target) ?? []
          rev.push(link)
          map.set(target, rev)
        }
      }
    }
    return map
  })

  const effectiveSelection = $derived(selection)
  const privateOverrideIds = $derived(new Set(activeEvaluation?.sessionPrivateControlIds ?? []))
  const usingDefaults = $derived(!modified && (activeEvaluation ? activeEvaluation.usingDefaults : true))
  const allowSaveDefaults = $derived(canSaveDefaults ?? !usingDefaults)
  const activeBrushChips = $derived(
    summarizeSelectionChips({ brushes: effectiveSelection.brushes }, controls),
  )

  function isSlicerSelected(controlId: string, val: TypedFilterValue): boolean {
    const list = effectiveSelection.slicers?.[controlId] ?? []
    const key = typedFilterKey(val)
    return list.some(item => typedFilterKey(item) === key)
  }

  function handleSlicerToggle(ctrl: DashboardControl, val: TypedFilterValue) {
    onselect(toggleSlicerValue(effectiveSelection, ctrl.id, val, Boolean(ctrl.multiSelect)))
  }

  function handleSlicerClear(ctrl: DashboardControl) {
    onselect(clearSlicerControl(effectiveSelection, ctrl.id))
  }

  function handleTimelineChange(ctrl: DashboardControl, which: 'start' | 'end', value: string) {
    const cur = effectiveSelection.timelines?.[ctrl.id]
    const startDate = which === 'start' ? value : (cur?.startDate ?? '')
    const endDate = which === 'end' ? value : (cur?.endDate ?? '')
    onselect(setTimelineRange(effectiveSelection, ctrl.id, startDate, endDate))
  }

  function handleRangeChange(ctrl: DashboardControl, which: 'min' | 'max', raw: string) {
    const cur = effectiveSelection.ranges?.[ctrl.id]
    const parsed = raw.trim() === '' ? null : Number(raw)
    const min = which === 'min' ? parsed : (cur?.min ?? null)
    const max = which === 'max' ? parsed : (cur?.max ?? null)
    onselect(setNumericRange(effectiveSelection, ctrl.id, min, max))
  }

  function handleMeasureChange(ctrl: DashboardControl, value: string) {
    onselect(setMeasureOverride(effectiveSelection, ctrl.id, value))
  }

  function handleTableSort(panel: DashboardPanel, table: TableResult, columnKey: string) {
    const currentField = table.sortField || panel.sortField || ''
    const currentDir = table.sortDir || panel.sortDir || 'asc'
    const sameCol = currentField.toLowerCase() === columnKey.toLowerCase()
    const nextDir = sameCol && currentDir === 'asc' ? 'desc' : 'asc'
    onselect(setPanelSort(effectiveSelection, panel.id, {
      field: columnKey,
      dir: nextDir,
      page: 0,
      pageSize: table.pageSize || panel.pageSize || 25,
    }))
  }

  function handleTablePage(panel: DashboardPanel, table: TableResult, page: number) {
    const clamped = Math.max(0, Math.min(Math.max(0, table.totalPages - 1), page))
    onselect(setPanelSort(effectiveSelection, panel.id, {
      field: table.sortField || panel.sortField || '',
      dir: table.sortDir || panel.sortDir || 'asc',
      page: clamped,
      pageSize: table.pageSize || panel.pageSize || 25,
    }))
  }

  function handlePanelBrush(panelId: string, field: string, value: TypedFilterValue) {
    onselect(toggleBrushKey(effectiveSelection, panelId, field, value))
  }

  function clearPanelBrush(panelId: string) {
    onselect(toggleBrushKey(effectiveSelection, panelId, '', null))
  }

  function isBrushed(panelId: string, val: TypedFilterValue): boolean {
    const brush = effectiveSelection.brushes?.[panelId]
    if (!brush?.values?.length) return false
    const key = typedFilterKey(val)
    return brush.values.some(v => typedFilterKey(v) === key)
  }

  function panelSpanClass(panel: DashboardPanel): string {
    const span = Math.max(1, Math.min(12, panel.colSpan || 6))
    if (span >= 10) return 'span-12'
    if (span >= 7) return 'span-8'
    if (span >= 5) return 'span-6'
    if (span >= 4) return 'span-4'
    return 'span-3'
  }

  function panelBrushOptions(
    panel: DashboardPanel,
    result?: DashboardPanelResult,
  ): { field: string; values: TypedFilterValue[] } | null {
    const panelLinks = sourceLinkMap.get(panel.id)
    if (!panelLinks?.length) return null
    const field = result?.brushField || panelLinks[0].field
    if (result?.brushValues?.length) {
      return { field, values: result.brushValues.slice(0, 8) }
    }
    // Fall back to matching control distinct values when panel-level options are absent
    const matchingCtrl = (activeEvaluation?.controls ?? []).find(
      c => c.kind === 'slicer' && c.field.toLowerCase() === field.toLowerCase() && (c.distinctValues?.length ?? 0) > 0,
    )
    if (matchingCtrl?.distinctValues?.length) {
      return { field, values: matchingCtrl.distinctValues.slice(0, 8) }
    }
    return { field, values: [] }
  }

  function tableBrushValueForRow(
    panel: DashboardPanel,
    table: TableResult,
    rowIndex: number,
  ): { field: string; value: TypedFilterValue } | null {
    const panelLinks = sourceLinkMap.get(panel.id)
    if (!panelLinks?.length || !table.columns?.length || !table.rows?.[rowIndex]) return null
    const field = panelLinks[0].field
    const colIdx = table.columns.findIndex(
      c => c.key.toLowerCase() === field.toLowerCase() || c.label.toLowerCase() === field.toLowerCase(),
    )
    if (colIdx < 0) return null
    const cell = table.rows[rowIndex].cells?.[colIdx]
    if (!cell) return null
    if (cell.kind === 'number' && typeof cell.num === 'number') {
      return { field, value: { kind: 'number', num: cell.num } }
    }
    if (cell.kind === 'boolean' && typeof cell.bool === 'boolean') {
      return { field, value: { kind: 'bool', bool: cell.bool } }
    }
    if (cell.kind === 'empty') {
      return { field, value: { kind: 'empty' } }
    }
    return { field, value: { kind: 'text', text: cell.display } }
  }
</script>

<div class="dashboard-view" lang="en" dir="ltr">
  {#if cycleCheck.hasCycle}
    <div class="banner danger" role="alert">
      <AlertTriangle size={15} strokeWidth={1.75} aria-hidden="true" />
      <span>{cycleCheck.message}</span>
    </div>
  {/if}

  {#if error}
    <div class="banner warning" role="alert">
      <AlertTriangle size={15} strokeWidth={1.75} aria-hidden="true" />
      <span dir="auto">{error}</span>
    </div>
  {/if}

  <!-- Session vs Defaults status bar -->
  <header class="status-bar" aria-label="Filter state">
    <div class="status-summary">
      <span class="state-badge" class:modified={!usingDefaults}>
        <SlidersHorizontal size={13} strokeWidth={1.75} aria-hidden="true" />
        {usingDefaults ? 'Saved defaults' : 'Session filters'}
      </span>
      {#if privateOverrideIds.size > 0}
        <span class="state-badge private" title="Private controls stay in this session and never overwrite saved defaults">
          <Lock size={12} strokeWidth={1.75} aria-hidden="true" />
          Private ({privateOverrideIds.size})
        </span>
      {/if}
      {#if busy}
        <span class="busy-note" role="status">
          <RefreshCw size={12} strokeWidth={1.75} aria-hidden="true" />
          Updating…
        </span>
      {:else if activeEvaluation}
        <span class="meta-note" title="Filtering never edits cells or formulas on the sheet">
          Read-only view · <bdi>{activeEvaluation.sheet}</bdi>
        </span>
      {/if}
    </div>

    <div class="status-actions">
      <button
        type="button"
        class="ghost sm"
        disabled={usingDefaults || busy}
        title="Restore saved dashboard default filters"
        onclick={onreset}
      >
        <RotateCcw size={13} strokeWidth={1.75} aria-hidden="true" />
        Reset defaults
      </button>
      {#if onsavedefaults && !readonly}
        <button
          type="button"
          class="sm"
          class:primary={allowSaveDefaults}
          disabled={!allowSaveDefaults || busy || cycleCheck.hasCycle}
          title="Save current non-private session filters as dashboard defaults"
          onclick={onsavedefaults}
        >
          <BookmarkCheck size={13} strokeWidth={1.75} aria-hidden="true" />
          Make defaults
        </button>
      {/if}
    </div>
  </header>

  <!-- Typed controls bar -->
  {#if controls.length > 0}
    <section class="controls-bar" aria-label="Dashboard controls">
      {#each controls as ctrl (ctrl.id)}
        {@const cState = controlStateMap.get(ctrl.id)}
        <div class="control-group" class:private-control={ctrl.private}>
          <div class="control-head">
            <span class="control-label" dir="auto"><bdi>{ctrl.label || ctrl.field}</bdi></span>
            {#if ctrl.private}
              <span class="mini-tag" title="Private to your session">Session</span>
            {/if}
            {#if ctrl.kind === 'slicer' && (effectiveSelection.slicers?.[ctrl.id]?.length ?? 0) > 0}
              <button
                type="button"
                class="ghost clear-btn"
                title="Clear slicer filter"
                onclick={() => handleSlicerClear(ctrl)}
              >
                All
              </button>
            {/if}
          </div>

          {#if ctrl.kind === 'slicer'}
            {@const options = cState?.distinctValues ?? []}
            <div class="slicer-chips" role="group" aria-label={ctrl.label || ctrl.field}>
              {#if options.length === 0}
                <span class="empty-hint">No distinct values</span>
              {:else}
                {#each options as opt (typedFilterKey(opt))}
                  {@const pressed = isSlicerSelected(ctrl.id, opt)}
                  <button
                    type="button"
                    class="chip-btn"
                    aria-pressed={pressed}
                    title={ctrl.multiSelect ? 'Toggle filter value' : 'Select single value'}
                    onclick={() => handleSlicerToggle(ctrl, opt)}
                  >
                    <bdi dir="auto">{typedFilterLabel(opt)}</bdi>
                  </button>
                {/each}
              {/if}
            </div>
          {:else if ctrl.kind === 'timeline'}
            {@const tl = effectiveSelection.timelines?.[ctrl.id]}
            <div class="range-inputs">
              <label class="field-pair">
                <span>From</span>
                <input
                  type="date"
                  dir="ltr"
                  aria-label={`${ctrl.label || ctrl.field} start date`}
                  min={cState?.minDate || undefined}
                  max={cState?.maxDate || undefined}
                  value={tl?.startDate ?? ''}
                  onchange={e => handleTimelineChange(ctrl, 'start', e.currentTarget.value)}
                />
              </label>
              <label class="field-pair">
                <span>To</span>
                <input
                  type="date"
                  dir="ltr"
                  aria-label={`${ctrl.label || ctrl.field} end date`}
                  min={cState?.minDate || undefined}
                  max={cState?.maxDate || undefined}
                  value={tl?.endDate ?? ''}
                  onchange={e => handleTimelineChange(ctrl, 'end', e.currentTarget.value)}
                />
              </label>
            </div>
          {:else if ctrl.kind === 'range'}
            {@const rng = effectiveSelection.ranges?.[ctrl.id]}
            <div class="range-inputs">
              <label class="field-pair">
                <span>Min</span>
                <input
                  type="number"
                  dir="ltr"
                  step="any"
                  aria-label={`${ctrl.label || ctrl.field} minimum`}
                  placeholder={cState?.minValue != null ? String(cState.minValue) : ''}
                  value={rng?.min ?? ''}
                  onchange={e => handleRangeChange(ctrl, 'min', e.currentTarget.value)}
                />
              </label>
              <label class="field-pair">
                <span>Max</span>
                <input
                  type="number"
                  dir="ltr"
                  step="any"
                  aria-label={`${ctrl.label || ctrl.field} maximum`}
                  placeholder={cState?.maxValue != null ? String(cState.maxValue) : ''}
                  value={rng?.max ?? ''}
                  onchange={e => handleRangeChange(ctrl, 'max', e.currentTarget.value)}
                />
              </label>
            </div>
          {:else if ctrl.kind === 'measure'}
            <input
              type="text"
              dir="auto"
              aria-label={ctrl.label || ctrl.field}
              placeholder={ctrl.field}
              value={effectiveSelection.measures?.[ctrl.id] ?? ''}
              onchange={e => handleMeasureChange(ctrl, e.currentTarget.value)}
            />
          {/if}
        </div>
      {/each}
    </section>
  {/if}

  <!-- Active cross-filter brush strip -->
  {#if activeBrushChips.length > 0}
    <div class="brush-strip" role="status" aria-label="Active cross-filter brushes">
      <Link2 size={13} strokeWidth={1.75} aria-hidden="true" />
      <span class="brush-label">Cross-filter:</span>
      {#each activeBrushChips as chip (chip.id)}
        <span class="brush-pill">
          <bdi dir="auto">{chip.label}: {chip.value}</bdi>
          <button
            type="button"
            class="icon ghost brush-clear"
            aria-label={`Clear cross-filter from ${chip.label}`}
            title="Clear cross-filter"
            onclick={() => clearPanelBrush(chip.id)}
          >
            <X size={11} strokeWidth={2} />
          </button>
        </span>
      {/each}
    </div>
  {/if}

  <!-- Responsive panel grid (wrapped in a scroll container per WebKit CSS rules) -->
  <div class="panels-scroll">
    <div class="panels-grid">
      {#each panels as panel (panel.id)}
        {@const result = panelResultMap.get(panel.id)}
        {@const hasCrossLinks = (sourceLinkMap.get(panel.id)?.length ?? 0) > 0}
        <article class={`panel-card ${panelSpanClass(panel)}`} data-panel-id={panel.id} data-panel-kind={panel.kind}>
          <header class="panel-head">
            <div class="panel-title-wrap">
              <h3 dir="auto"><bdi>{result?.title || panel.title || panel.id}</bdi></h3>
              <span class="panel-meta">
                {#if result}
                  {#if result.filtersApplied}
                    <span class="pill-inline" title="Active filters applied to this panel">
                      <Filter size={11} strokeWidth={1.75} aria-hidden="true" />
                      <span dir="ltr">{result.matchedRows}/{result.totalRows}</span>
                    </span>
                  {:else}
                    <span dir="ltr">{result.totalRows} rows</span>
                  {/if}
                {/if}
                {#if hasCrossLinks}
                  <span class="pill-inline link-pill" title="Selecting values in this panel cross-filters linked panels">
                    <Link2 size={11} strokeWidth={1.75} aria-hidden="true" />
                    Linked
                  </span>
                {/if}
              </span>
            </div>

            <!-- Refit disclosure badge for chart & analysis panels -->
            {#if result && (panel.kind === 'analysis' || panel.kind === 'chart') && result.filtersApplied}
              {#if result.refitApplied}
                <span class="badge refit" title="Model recalculated on filtered rows">Refit applied</span>
              {:else if panel.kind === 'analysis' && result.analysis?.method !== 'pivot'}
                <span class="badge norefit" title="Full-population fit kept; displayed rows filtered">Filtered view (no refit)</span>
              {:else}
                <span class="badge filtered" title="Evaluated on filtered rows">Filtered view</span>
              {/if}
            {/if}
          </header>

          {#if !result}
            <p class="panel-empty">Evaluating panel…</p>
          {:else if panel.kind === 'scorecard'}
            {@const sc = formatScorecard(result.scorecard)}
            <div class="scorecard-body" data-status={sc.status}>
              <div class="kpi-row">
                <span class="kpi-value" class:missing-val={sc.status === 'missing'} dir="ltr">{sc.valueText}</span>
                {#if sc.warningBadge}
                  <span class="badge warning-badge" role="status">
                    <AlertTriangle size={12} strokeWidth={1.75} aria-hidden="true" />
                    {sc.warningBadge}
                  </span>
                {/if}
              </div>

              <div class="kpi-sub">
                <span>{result.scorecard?.aggregate ?? panel.aggregate ?? 'sum'} · <bdi dir="auto">{result.scorecard?.valueField ?? panel.valueField}</bdi></span>
                {#if sc.baselineText !== null}
                  <span dir="ltr">Baseline {sc.baselineText}</span>
                {/if}
              </div>

              {#if sc.deltaText !== null || sc.percentText !== null}
                <div class="delta-row" data-direction={sc.direction}>
                  {#if sc.deltaText !== null}
                    <span class="delta-val" dir="ltr">Delta {sc.deltaText}</span>
                  {/if}
                  {#if sc.percentText !== null}
                    <span class="delta-pct" dir="ltr">{sc.percentText}</span>
                  {:else if sc.zeroBaseline}
                    <span class="delta-na">% n/a (zero baseline)</span>
                  {/if}
                </div>
              {/if}

              {#if sc.warningMessage && !(result.warnings?.length)}
                <p class="panel-warning">{sc.warningMessage}</p>
              {/if}
            </div>
          {:else if panel.kind === 'gauge'}
            {@const g = formatGauge(result.gauge, panel.thresholds)}
            {@const cx = 110}
            {@const cy = 98}
            {@const r = 74}
            {@const needleTip = g.clampedRatio !== null ? polarPoint(cx, cy, r - 10, g.clampedRatio) : null}
            <div class="gauge-body" data-status={g.status}>
              <svg
                class="gauge-svg"
                viewBox="0 0 220 124"
                role="img"
                aria-label={`${result.title || panel.id}: ${g.valueText}, range ${g.minText} to ${g.maxText}, status ${g.statusLabel}`}
              >
                <!-- Base semicircle track -->
                <path
                  d={describeGaugeArc(cx, cy, r, 0, 1)}
                  fill="none"
                  class="gauge-track"
                  class:gauge-track-missing={g.status === 'missing'}
                  stroke-width="14"
                  stroke-linecap={g.status === 'missing' ? 'butt' : 'round'}
                />

                <!-- Threshold tick marks -->
                {#each g.thresholds as th, i (`${th.value}:${th.label}:${i}`)}
                  {@const pOuter = polarPoint(cx, cy, r + 9, th.ratio)}
                  {@const pInner = polarPoint(cx, cy, r - 9, th.ratio)}
                  <line
                    x1={pInner.x}
                    y1={pInner.y}
                    x2={pOuter.x}
                    y2={pOuter.y}
                    class="gauge-threshold-tick"
                    stroke={th.color || 'currentColor'}
                    stroke-width="2"
                  />
                {/each}

                <!-- Active value arc & capped needle (omitted when missing!) -->
                {#if g.clampedRatio !== null && g.clampedRatio > 0}
                  <path
                    d={describeGaugeArc(cx, cy, r, 0, g.clampedRatio)}
                    fill="none"
                    class={`gauge-fill tone-${g.tone}`}
                    stroke-width="14"
                    stroke-linecap="round"
                  />
                {/if}

                {#if g.targetRatio !== null}
                  {@const tOut = polarPoint(cx, cy, r + 11, g.targetRatio)}
                  {@const tIn = polarPoint(cx, cy, r - 11, g.targetRatio)}
                  <line x1={tIn.x} y1={tIn.y} x2={tOut.x} y2={tOut.y} class="gauge-target" stroke-width="2.5" />
                {/if}

                {#if needleTip}
                  <line
                    x1={cx}
                    y1={cy}
                    x2={needleTip.x}
                    y2={needleTip.y}
                    class={`gauge-needle tone-${g.tone}`}
                    stroke-width="3"
                    stroke-linecap="round"
                  />
                  <circle cx={cx} cy={cy} r="5" class={`gauge-hub tone-${g.tone}`} />
                {/if}

                <!-- Value & min/max scale labels -->
                <text x={cx} y={cy - 18} text-anchor="middle" class="gauge-val-text" direction="ltr">
                  {g.valueText}
                </text>
                <text x="26" y={cy + 18} text-anchor="middle" class="gauge-bound-text" direction="ltr">
                  {g.minText}
                </text>
                <text x="194" y={cy + 18} text-anchor="middle" class="gauge-bound-text" direction="ltr">
                  {g.maxText}
                </text>
              </svg>

              <div class="gauge-footer">
                <span class={`badge tone-badge-${g.tone}`}>
                  {#if g.status === 'over_limit' || g.status === 'under_limit'}
                    <AlertTriangle size={12} strokeWidth={1.75} aria-hidden="true" />
                  {/if}
                  {g.statusLabel}
                </span>
                {#if g.targetText !== null}
                  <span class="meta-note" dir="ltr">Target {g.targetText}</span>
                {/if}
              </div>

              {#if g.warningMessage && !(result.warnings?.length)}
                <p class="panel-warning">{g.warningMessage}</p>
              {/if}
            </div>
          {:else if panel.kind === 'table' && result.table}
            {@const tbl = result.table}
            {@const cols = tbl.columns ?? []}
            {@const rows = tbl.rows ?? []}
            <div class="table-body">
              <div class="table-scroll">
                <table class="dash-table">
                  <thead>
                    <tr>
                      {#each cols as col (col.key)}
                        {@const isSorted = (tbl.sortField || '').toLowerCase() === col.key.toLowerCase() || (tbl.sortField || '').toLowerCase() === col.label.toLowerCase()}
                        {@const sortDir = isSorted ? (tbl.sortDir === 'desc' ? 'descending' : 'ascending') : 'none'}
                        <th aria-sort={sortDir} class:num-col={col.type === 'number'}>
                          <button
                            type="button"
                            class="ghost sort-btn"
                            title={`Sort by ${col.label}`}
                            onclick={() => handleTableSort(panel, tbl, col.key)}
                          >
                            <bdi dir="auto">{col.label}</bdi>
                            {#if sortDir === 'ascending'}
                              <ArrowUp size={12} strokeWidth={2} aria-hidden="true" />
                            {:else if sortDir === 'descending'}
                              <ArrowDown size={12} strokeWidth={2} aria-hidden="true" />
                            {:else}
                              <ArrowUpDown size={12} strokeWidth={1.75} aria-hidden="true" />
                            {/if}
                          </button>
                        </th>
                      {/each}
                      <th class="ref-col">Ref</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#if rows.length === 0}
                      <tr>
                        <td colspan={cols.length + 1} class="empty-row">No rows match the active filters.</td>
                      </tr>
                    {:else}
                      {#each rows as row, rowIndex (row.sourceRow)}
                        {@const brushHit = tableBrushValueForRow(panel, tbl, rowIndex)}
                        {@const brushed = brushHit ? isBrushed(panel.id, brushHit.value) : false}
                        <tr class:brushed-row={brushed}>
                          {#each row.cells ?? [] as cell, ci (ci)}
                            <td class:num-col={cell.kind === 'number'}>
                              {#if brushHit && ci === 0}
                                <button
                                  type="button"
                                  class="ghost cell-brush-btn"
                                  aria-pressed={brushed}
                                  title={`Cross-filter linked panels by ${brushHit.field}`}
                                  onclick={() => handlePanelBrush(panel.id, brushHit.field, brushHit.value)}
                                >
                                  <bdi dir={cell.kind === 'number' ? 'ltr' : 'auto'}>{cell.display || '—'}</bdi>
                                </button>
                              {:else}
                                <bdi dir={cell.kind === 'number' ? 'ltr' : 'auto'}>{cell.display || '—'}</bdi>
                              {/if}
                            </td>
                          {/each}
                          <td class="ref-col">
                            {#if ondrill}
                              {@const firstColKey = cols[0]?.key || 'A'}
                              {@const refStr = `${firstColKey}${row.sourceRow}`}
                              <button
                                type="button"
                                class="ghost ref-btn"
                                title={`Jump to ${refStr} on sheet`}
                                onclick={() => ondrill(refStr, panel.sourceSheet)}
                              >
                                <span dir="ltr">{refStr}</span>
                                <ExternalLink size={11} strokeWidth={1.75} aria-hidden="true" />
                              </button>
                            {:else}
                              <span class="ref-static" dir="ltr">R{row.sourceRow}</span>
                            {/if}
                          </td>
                        </tr>
                      {/each}
                    {/if}
                  </tbody>
                </table>
              </div>

              <footer class="table-pager">
                <span class="meta-note" dir="ltr">
                  {tbl.totalRows} rows · Page {tbl.totalPages > 0 ? tbl.page + 1 : 0}/{tbl.totalPages}
                </span>
                {#if tbl.totalPages > 1}
                  <div class="pager-btns">
                    <button
                      type="button"
                      class="ghost sm"
                      disabled={tbl.page <= 0 || busy}
                      onclick={() => handleTablePage(panel, tbl, tbl.page - 1)}
                    >
                      Previous
                    </button>
                    <button
                      type="button"
                      class="ghost sm"
                      disabled={tbl.page + 1 >= tbl.totalPages || busy}
                      onclick={() => handleTablePage(panel, tbl, tbl.page + 1)}
                    >
                      Next
                    </button>
                  </div>
                {/if}
              </footer>
            </div>
          {:else if panel.kind === 'chart' && result.chart}
            {@const ch = result.chart}
            {@const brushOpts = panelBrushOptions(panel, result)}
            <div class="chart-body">
              <p class="chart-summary" dir="auto"><bdi>{ch.summary}</bdi></p>
              <div class="stat-chips" dir="ltr">
                <span class="stat-chip">Range {ch.range}</span>
                <span class="stat-chip">Rows {ch.rows}</span>
                <span class="stat-chip">Series {ch.series}</span>
                {#if ch.min != null && ch.max != null}
                  <span class="stat-chip">Extent {formatDashboardNumber(ch.min)} – {formatDashboardNumber(ch.max)}</span>
                {/if}
              </div>

              {#if ch.fields?.length}
                <div class="mini-bars" aria-label="Chart fields summary">
                  {#each ch.fields.slice(0, 5) as f (f.column)}
                    {@const share = Math.max(8, Math.min(100, Math.round((f.distinct / Math.max(1, ch.rows)) * 100)))}
                    <div class="mini-bar-row">
                      <span class="mini-bar-label" dir="ltr">{f.column} · {f.role}</span>
                      <div class="mini-bar-track">
                        <div class="mini-bar-fill" style:inline-size={`${share}%`}></div>
                      </div>
                      <span class="mini-bar-val" dir="ltr">{f.distinct}</span>
                    </div>
                  {/each}
                </div>
              {/if}

              {#if brushOpts && brushOpts.values.length > 0}
                <div class="panel-brush-bar" role="group" aria-label={`Cross-filter from ${result.title || panel.id}`}>
                  <span class="brush-hint">Brush <bdi dir="auto">{brushOpts.field}</bdi>:</span>
                  {#each brushOpts.values as opt (typedFilterKey(opt))}
                    <button
                      type="button"
                      class="chip-btn sm-chip"
                      aria-pressed={isBrushed(panel.id, opt)}
                      onclick={() => handlePanelBrush(panel.id, brushOpts.field, opt)}
                    >
                      <bdi dir="auto">{typedFilterLabel(opt)}</bdi>
                    </button>
                  {/each}
                </div>
              {/if}
            </div>
          {:else if panel.kind === 'analysis' && result.analysis}
            {@const an = result.analysis}
            {@const anRows = an.results ?? []}
            <div class="analysis-body">
              <div class="stat-chips" dir="ltr">
                <span class="stat-chip">Method {an.method}</span>
                <span class="stat-chip">Results {an.total}</span>
                {#if an.profile?.rows != null}
                  <span class="stat-chip">Rows {an.profile.rows}</span>
                {/if}
              </div>

              {#if anRows.length > 0}
                <div class="table-scroll">
                  <table class="dash-table compact-table">
                    <thead>
                      <tr>
                        <th>Group</th>
                        <th>Metric</th>
                        <th class="num-col">Estimate</th>
                        <th class="num-col">Count</th>
                      </tr>
                    </thead>
                    <tbody>
                      {#each anRows.slice(0, 8) as row, ri (ri)}
                        {@const groupText = formatAnalysisGroup(row.group, row.field)}
                        {@const panelLinks = sourceLinkMap.get(panel.id)}
                        {@const rowFilterVal = parseAnalysisGroupFilterValue(row.group?.[0])}
                        {@const canBrushRow = Boolean(panelLinks?.length && rowFilterVal)}
                        {@const rowBrushed = canBrushRow && rowFilterVal ? isBrushed(panel.id, rowFilterVal) : false}
                        <tr class:brushed-row={rowBrushed}>
                          <td>
                            {#if canBrushRow && panelLinks && rowFilterVal}
                              <button
                                type="button"
                                class="ghost cell-brush-btn"
                                aria-pressed={rowBrushed}
                                title={`Cross-filter linked panels by ${panelLinks[0].field}`}
                                onclick={() => handlePanelBrush(panel.id, panelLinks[0].field, rowFilterVal)}
                              >
                                <bdi dir="auto">{groupText}</bdi>
                              </button>
                            {:else}
                              <bdi dir="auto">{groupText}</bdi>
                            {/if}
                          </td>
                          <td dir="ltr">{row.metric || row.field}</td>
                          <td class="num-col" dir="ltr">{formatDashboardNumber(row.estimate, 3)}</td>
                          <td class="num-col" dir="ltr">{row.count}</td>
                        </tr>
                      {/each}
                    </tbody>
                  </table>
                </div>
              {:else}
                <p class="panel-empty">No analysis results for active filters.</p>
              {/if}
            </div>
          {:else}
            <p class="panel-empty">Panel data unavailable.</p>
          {/if}

          {#if result?.warnings?.length}
            <div class="warnings-list">
              {#each result.warnings as w, wi (wi)}
                <p class="panel-warning">
                  <AlertTriangle size={12} strokeWidth={1.75} aria-hidden="true" />
                  <span dir="auto">{w}</span>
                </p>
              {/each}
            </div>
          {/if}
        </article>
      {/each}
    </div>
  </div>
</div>

<style>
  .dashboard-view {
    display: flex;
    flex-direction: column;
    gap: 12px;
    min-block-size: 0;
    min-inline-size: 0;
    flex: 1 1 auto;
    container-type: inline-size;
    container-name: dashboard;
  }

  .banner {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: var(--r-control);
    font-size: var(--fs-12);
    line-height: 1.4;
  }
  .banner.danger {
    background: var(--danger-tint);
    color: var(--danger);
    border: 1px solid color-mix(in srgb, var(--danger) 30%, transparent);
  }
  .banner.warning {
    background: var(--warning-tint);
    color: var(--warning);
    border: 1px solid color-mix(in srgb, var(--warning) 30%, transparent);
  }

  .status-bar {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 8px 12px;
    border-radius: var(--r-card);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .status-summary,
  .status-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    min-inline-size: 0;
  }
  .state-badge {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 3px 8px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
    font-size: var(--fs-12);
    font-weight: 600;
  }
  .state-badge.modified {
    background: var(--selection);
    color: var(--accent);
  }
  .state-badge.private {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .busy-note,
  .meta-note {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--muted);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }

  .controls-bar {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    padding: 10px 12px;
    border-radius: var(--r-card);
    background: var(--paper);
    border: 1px solid var(--line);
  }
  .control-group {
    flex: 1 1 180px;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border-radius: var(--r-control);
    background: var(--chrome);
    border: 1px solid var(--line);
  }
  .control-group.private-control {
    border-style: dashed;
  }
  .control-head {
    display: flex;
    align-items: center;
    gap: 6px;
    min-inline-size: 0;
  }
  .control-label {
    font-size: var(--fs-12);
    font-weight: 600;
    color: var(--ink);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mini-tag {
    padding: 1px 6px;
    border-radius: var(--r-chip);
    background: var(--warning-tint);
    color: var(--warning);
    font-size: var(--fs-11);
    font-weight: 600;
  }
  .clear-btn {
    margin-inline-start: auto;
    min-block-size: 20px;
    padding: 0 6px;
    font-size: var(--fs-11);
    color: var(--accent);
  }
  .slicer-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }
  .chip-btn {
    min-block-size: 26px;
    padding: 2px 9px;
    border-radius: var(--r-chip);
    border: 1px solid var(--bezel);
    background: var(--paper);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: normal;
    text-align: start;
  }
  .chip-btn:hover:not(:disabled) {
    background: var(--hover);
  }
  .chip-btn[aria-pressed='true'] {
    background: var(--selection);
    border-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }
  .chip-btn.sm-chip {
    min-block-size: 22px;
    padding: 1px 7px;
    font-size: var(--fs-11);
  }

  .range-inputs {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .field-pair {
    flex: 1 1 110px;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .field-pair input {
    min-block-size: 28px;
    padding: 3px 8px;
    border-color: var(--bezel);
    background: var(--paper);
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
  .field-pair input:focus-visible {
    border-color: var(--accent);
    background: var(--paper);
  }
  .empty-hint {
    font-size: var(--fs-12);
    color: var(--quiet);
  }

  .brush-strip {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-radius: var(--r-control);
    background: var(--selection);
    color: var(--accent);
    font-size: var(--fs-12);
  }
  .brush-label {
    font-weight: 600;
  }
  .brush-pill {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 6px 2px 8px;
    border-radius: var(--r-chip);
    background: var(--paper);
    color: var(--ink);
    border: 1px solid var(--bezel);
    font-size: var(--fs-12);
  }
  .brush-clear {
    inline-size: 18px;
    min-block-size: 18px;
    padding: 0;
  }

  /* Dedicated scroll wrapper around display: grid per WebKit rules in docs/UI.md */
  .panels-scroll {
    flex: 1 1 auto;
    min-block-size: 0;
    overflow-y: auto;
    padding-block-end: 4px;
  }
  .panels-grid {
    display: grid;
    grid-template-columns: repeat(12, minmax(0, 1fr));
    gap: 12px;
    align-content: start;
    grid-auto-rows: max-content;
  }

  .panel-card {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px 14px;
    border-radius: var(--r-card);
    background: var(--paper);
    border: 1px solid var(--line);
    box-shadow: var(--raise-1);
    min-inline-size: 0;
  }
  .span-3 { grid-column: span 3; }
  .span-4 { grid-column: span 4; }
  .span-6 { grid-column: span 6; }
  .span-8 { grid-column: span 8; }
  .span-12 { grid-column: span 12; }

  @container dashboard (max-width: 820px) {
    .span-3,
    .span-4 { grid-column: span 6; }
    .span-8 { grid-column: span 12; }
  }
  @container dashboard (max-width: 580px) {
    .span-3,
    .span-4,
    .span-6,
    .span-8,
    .span-12 { grid-column: span 12; }
  }

  .panel-head {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: 6px;
  }
  .panel-title-wrap {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-inline-size: 0;
    flex: 1 1 auto;
  }
  .panel-head h3 {
    margin: 0;
    font-size: var(--fs-13);
    font-weight: 600;
    color: var(--ink);
    overflow-wrap: anywhere;
  }
  .panel-meta {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    font-size: var(--fs-11);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .pill-inline {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    padding: 1px 5px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--muted);
  }
  .pill-inline.link-pill {
    background: var(--selection);
    color: var(--accent);
  }

  .badge {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 7px;
    border-radius: var(--r-chip);
    font-size: var(--fs-11);
    font-weight: 600;
    white-space: nowrap;
  }
  .badge.refit {
    background: var(--success-tint);
    color: var(--success);
  }
  .badge.norefit {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .badge.filtered {
    background: var(--selection);
    color: var(--accent);
  }
  .badge.warning-badge {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .tone-badge-ok {
    background: var(--success-tint);
    color: var(--success);
  }
  .tone-badge-warning {
    background: var(--warning-tint);
    color: var(--warning);
  }
  .tone-badge-danger {
    background: var(--danger-tint);
    color: var(--danger);
  }
  .tone-badge-muted {
    background: var(--surface);
    color: var(--muted);
  }

  /* Scorecard */
  .scorecard-body {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .kpi-row {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 8px;
  }
  .kpi-value {
    font-size: var(--fs-28);
    font-weight: 700;
    line-height: 1.15;
    letter-spacing: -0.02em;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }
  .kpi-value.missing-val {
    font-size: var(--fs-17);
    color: var(--quiet);
  }
  .kpi-sub {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 6px;
    font-size: var(--fs-12);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .delta-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-12);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .delta-row[data-direction='up'] .delta-pct { color: var(--success); }
  .delta-row[data-direction='down'] .delta-pct { color: var(--danger); }
  .delta-val { color: var(--ink); }
  .delta-na {
    color: var(--warning);
    font-weight: 500;
  }

  /* Gauge */
  .gauge-body {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
  }
  .gauge-svg {
    inline-size: 100%;
    max-inline-size: 220px;
    block-size: auto;
    overflow: visible;
  }
  .gauge-track {
    stroke: var(--surface);
  }
  .gauge-track-missing {
    stroke: var(--field-line);
    stroke-dasharray: 8 6;
  }
  .gauge-fill.tone-ok { stroke: var(--accent-solid); }
  .gauge-fill.tone-warning { stroke: var(--warning); }
  .gauge-fill.tone-danger { stroke: var(--danger); }
  .gauge-needle.tone-ok { stroke: var(--ink); }
  .gauge-needle.tone-warning { stroke: var(--warning); }
  .gauge-needle.tone-danger { stroke: var(--danger); }
  .gauge-hub.tone-ok { fill: var(--ink); }
  .gauge-hub.tone-warning { fill: var(--warning); }
  .gauge-hub.tone-danger { fill: var(--danger); }
  .gauge-threshold-tick { opacity: 0.7; }
  .gauge-target { stroke: var(--ink); stroke-dasharray: 2 2; }
  .gauge-val-text {
    fill: var(--ink);
    font-size: 18px;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
  }
  .gauge-bound-text {
    fill: var(--muted);
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  .gauge-footer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: center;
    gap: 8px;
  }

  /* Table */
  .table-body {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-inline-size: 0;
  }
  .table-scroll {
    overflow-x: auto;
    border: 1px solid var(--line);
    border-radius: var(--r-control);
  }
  .dash-table {
    inline-size: 100%;
    border-collapse: collapse;
    font-size: var(--fs-12);
    font-variant-numeric: tabular-nums;
  }
  .dash-table th,
  .dash-table td {
    padding: 6px 8px;
    text-align: start;
    border-block-end: 1px solid var(--line);
    white-space: nowrap;
  }
  .dash-table tbody tr:last-child td {
    border-block-end: 0;
  }
  .dash-table th {
    background: var(--chrome);
    color: var(--muted);
    font-weight: 600;
  }
  .dash-table .num-col {
    text-align: end;
  }
  .dash-table .ref-col {
    text-align: end;
    inline-size: 1%;
  }
  .dash-table tr.brushed-row {
    background: var(--selection);
  }
  .sort-btn {
    min-block-size: 22px;
    padding: 0 4px;
    font-size: var(--fs-12);
    font-weight: 600;
    color: inherit;
    justify-content: flex-start;
  }
  .cell-brush-btn {
    min-block-size: 22px;
    padding: 0 5px;
    font-size: var(--fs-12);
    font-weight: 500;
    justify-content: flex-start;
  }
  .cell-brush-btn[aria-pressed='true'] {
    background: var(--selection);
    color: var(--accent);
    font-weight: 600;
  }
  .ref-btn {
    min-block-size: 22px;
    padding: 0 6px;
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--accent);
  }
  .ref-static {
    font-family: var(--mono-font);
    font-size: var(--fs-11);
    color: var(--muted);
  }
  .empty-row {
    text-align: center !important;
    color: var(--muted);
    padding: 14px 8px !important;
  }
  .table-pager {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .pager-btns {
    display: flex;
    gap: 4px;
  }

  /* Chart & Analysis */
  .chart-body,
  .analysis-body {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-inline-size: 0;
  }
  .chart-summary {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
    line-height: 1.45;
  }
  .stat-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
  .stat-chip {
    padding: 2px 7px;
    border-radius: var(--r-chip);
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-11);
    font-variant-numeric: tabular-nums;
  }
  .mini-bars {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .mini-bar-row {
    display: grid;
    grid-template-columns: minmax(60px, 90px) minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    font-size: var(--fs-11);
  }
  .mini-bar-label {
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .mini-bar-track {
    block-size: 7px;
    border-radius: 999px;
    background: var(--surface);
    overflow: hidden;
  }
  .mini-bar-fill {
    block-size: 100%;
    border-radius: 999px;
    background: var(--accent-solid);
  }
  .mini-bar-val {
    color: var(--ink);
    font-variant-numeric: tabular-nums;
  }

  .panel-brush-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 5px;
    padding-block-start: 6px;
    border-block-start: 1px solid var(--line);
  }
  .brush-hint {
    font-size: var(--fs-11);
    color: var(--muted);
  }

  .warnings-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .panel-warning {
    margin: 0;
    display: flex;
    align-items: flex-start;
    gap: 5px;
    font-size: var(--fs-11);
    color: var(--warning);
    line-height: 1.4;
  }
  .panel-empty {
    margin: 0;
    font-size: var(--fs-12);
    color: var(--muted);
  }

  /* Focus styles: never ring shadows or outlines — surface tint / underline only */
  button:focus-visible {
    text-decoration: underline;
  }
</style>
