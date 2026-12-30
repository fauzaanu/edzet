<script lang="ts">
  import { Button, Checkbox } from '../ui'
  import { analysisLimit, forecastDuplicates, forecastGaps, forecastGrains, forecastModels, type AnalysisResult } from './analysis'
  import {
    buildForecastComparison,
    buildForecastScene,
    buildResidualCorrelogram,
    formatCoverage,
    formatForecastTime,
    formatForecastValue,
    type ForecastComparisonRow,
  } from './analysisForecast'
  import type { AnalysisRow } from '../../../bindings/edzet/internal/spreadsheets/models'
  import type { SheetController } from './controller.svelte'
  import { columnIndex } from './refs'

  let { result, rows, ctl, onselect }: {
    result: AnalysisResult
    rows: AnalysisRow[]
    ctl: SheetController
    onselect: (page: { offset: number; resultIndex: number }) => void
  } = $props()

  let full = $state(false)
  const spec = $derived(result.spec)
  const forecast = $derived(spec.forecast!)
  const grain = $derived(forecast?.grain ?? 'day')
  const timeField = $derived(spec.values?.[0] ?? '')
  const outcomeField = $derived(spec.values?.[1] ?? '')
  const profile = $derived(result.profile)

  function headerOf(field: string) {
    if (!profile.header || !field) return ''
    return ctl.display({ row: profile.firstRow - 2, col: columnIndex(field) })
  }

  const timeHeader = $derived(headerOf(timeField))
  const outcomeHeader = $derived(headerOf(outcomeField))

  const modelSummary = $derived.by(() => {
    if (!forecast) return ''
    const base = forecastModels[forecast.model as keyof typeof forecastModels] ?? forecast.model
    if (forecast.model === 'smoothing') return `${base} (α = ${forecast.alpha})`
    if (forecast.model === 'seasonalNaive') return `${base} (season = ${forecast.season})`
    if (forecast.model === 'arima') return `${base}(${forecast.p ?? 0}, ${forecast.d ?? 0}, ${forecast.q ?? 0})`
    return base
  })

  const grainLabel = $derived(forecastGrains[grain as keyof typeof forecastGrains] ?? grain)
  const dupLabel = $derived(forecastDuplicates[forecast?.duplicates as keyof typeof forecastDuplicates] ?? forecast?.duplicates ?? '')
  const gapLabel = $derived(forecastGaps[forecast?.gaps as keyof typeof forecastGaps] ?? forecast?.gaps ?? '')

  const scene = $derived(buildForecastScene(rows, grain))
  const boundaryNearRight = $derived(scene.boundaryX > scene.plot.left + scene.plot.width - 56)
  const correlogram = $derived(buildResidualCorrelogram(rows[0]?.forecast, result.warnings))
  const comparison = $derived(buildForecastComparison(rows, forecast?.model))

  function fmt(v: number) {
    return full ? String(v) : formatForecastValue(v, 5)
  }

  function drillTo(index: number) {
    onselect({ offset: Math.floor(index / analysisLimit) * analysisLimit, resultIndex: index })
  }

  function statusClass(verdict: ForecastComparisonRow['verdict']) {
    if (verdict === 'beats') return 'pill success'
    if (verdict === 'trails') return 'pill warning'
    return 'pill'
  }

  function statusShort(verdict: ForecastComparisonRow['verdict']) {
    if (verdict === 'beats') return 'Beats naïve'
    if (verdict === 'trails') return 'Trails naïve'
    return 'Ties naïve'
  }

  function corrBarX(index: number, count: number) {
    const plotLeft = 36
    const plotWidth = 270
    if (count <= 1) return plotLeft + plotWidth / 2
    const step = plotWidth / count
    return plotLeft + step * (index + 0.5)
  }

  function corrY(value: number) {
    const plotTop = 14
    const plotHeight = 96
    const clamped = Math.max(-1, Math.min(1, value))
    return plotTop + ((1 - clamped) / 2) * plotHeight
  }

  function corrTickStep(count: number) {
    if (count <= 10) return 1
    if (count <= 20) return 2
    if (count <= 40) return 5
    if (count <= 80) return 10
    return Math.ceil(count / 8)
  }
</script>

<section class="forecast-view" aria-label="Forecast analysis" lang="en" dir="ltr">
  <header class="summary-head">
    <div class="summary-copy">
      <div class="summary-title">
        <strong>{modelSummary}</strong>
        <span class="pill">{grainLabel} · UTC</span>
        <span class="pill" dir="ltr">{rows.length} {rows.length === 1 ? 'horizon' : 'horizons'}</span>
      </div>
      <p class="summary-meta">
        Outcome <span dir="ltr">{outcomeField}</span>{#if outcomeHeader}{' '}(<bdi>{outcomeHeader}</bdi>){/if}
        · Time <span dir="ltr">{timeField}</span>{#if timeHeader}{' '}(<bdi>{timeHeader}</bdi>){/if}
        · <span dir="ltr">{forecast.origins} {forecast.origins === 1 ? 'origin' : 'origins'}</span>, step <span dir="ltr">{forecast.step}</span>
        · Duplicates: {dupLabel} · Gaps: {gapLabel}
      </p>
    </div>
    <Button variant="ghost" size="sm" onclick={() => drillTo(0)}>Inspect source rows</Button>
  </header>

  <div class="card">
    <div class="card-head">
      <h3>Forecast fan chart</h3>
      <div class="legend" aria-label="Chart legend">
        <span class="legend-item">
          <svg width="18" height="10" aria-hidden="true"><line x1="1" y1="5" x2="17" y2="5" class="sw-history" /></svg>
          History
        </span>
        {#if scene.imputedCount > 0}
          <span class="legend-item">
            <svg width="12" height="12" aria-hidden="true"><polygon points="6,1.5 10.5,6 6,10.5 1.5,6" class="sw-imputed" /></svg>
            Carried ({scene.imputedCount})
          </span>
        {/if}
        <span class="legend-item">
          <svg width="18" height="10" aria-hidden="true"><line x1="1" y1="5" x2="17" y2="5" class="sw-model" /></svg>
          Forecast
        </span>
        <span class="legend-item">
          <svg width="16" height="10" aria-hidden="true"><rect x="1" y="1" width="14" height="8" rx="1.5" class="sw-band80" /></svg>
          80% band
        </span>
        <span class="legend-item">
          <svg width="16" height="10" aria-hidden="true"><rect x="1" y="1" width="14" height="8" rx="1.5" class="sw-band95" /></svg>
          95% band
        </span>
        <span class="legend-item">
          <svg width="18" height="10" aria-hidden="true"><line x1="1" y1="5" x2="17" y2="5" class="sw-naive" /></svg>
          Naïve baseline
        </span>
      </div>
    </div>

    <div class="svg-wrap" dir="ltr">
      <svg
        viewBox={`0 0 ${scene.width} ${scene.height}`}
        role="img"
        aria-label={`Forecast fan chart for ${outcomeField} with ${scene.historyShown} history periods and ${scene.futurePoints.length} forecast horizons`}
      >
        <!-- Horizontal grid lines and Y axis ticks -->
        {#each scene.yTicks as tick}
          <line x1={scene.plot.left} y1={tick.y} x2={scene.plot.left + scene.plot.width} y2={tick.y} class="grid-line" />
          <text x={scene.plot.left - 8} y={tick.y + 3.5} text-anchor="end" class="axis-label">{tick.label}</text>
        {/each}

        <!-- Baseline axes -->
        <line
          x1={scene.plot.left}
          y1={scene.plot.top + scene.plot.height}
          x2={scene.plot.left + scene.plot.width}
          y2={scene.plot.top + scene.plot.height}
          class="axis-rule"
        />

        <!-- Forecast horizon boundary -->
        <line
          x1={scene.boundaryX}
          y1={scene.plot.top}
          x2={scene.boundaryX}
          y2={scene.plot.top + scene.plot.height}
          class="boundary-line"
        />
        <text
          x={boundaryNearRight ? scene.boundaryX - 6 : scene.boundaryX + 6}
          y={scene.plot.top + 10}
          text-anchor={boundaryNearRight ? 'end' : 'start'}
          class="boundary-label"
        >Forecast</text>

        <!-- Prediction bands: 95% outer, 80% inner -->
        {#if scene.singleHorizon}
          {@const pt = scene.futurePoints[0]}
          <line x1={pt.x} y1={pt.yUpper95} x2={pt.x} y2={pt.yLower95} class="single-band95" />
          <line x1={pt.x - 5} y1={pt.yUpper95} x2={pt.x + 5} y2={pt.yUpper95} class="single-cap95" />
          <line x1={pt.x - 5} y1={pt.yLower95} x2={pt.x + 5} y2={pt.yLower95} class="single-cap95" />
          <line x1={pt.x} y1={pt.yUpper80} x2={pt.x} y2={pt.yLower80} class="single-band80" />
        {:else}
          <path d={scene.band95Path} class="band95" />
          <path d={scene.band80Path} class="band80" />
        {/if}

        <!-- Subtle connector from last observed period to H1 -->
        <path d={scene.connectorNaivePath} class="connector-naive" />
        <path d={scene.connectorModelPath} class="connector-model" />

        <!-- History curve -->
        <path d={scene.historyPath} class="history-line" />

        <!-- Carried / imputed history markers -->
        {#each scene.imputedPoints as pt}
          <polygon
            points={`${pt.x},${pt.y - 4.5} ${pt.x + 4.5},${pt.y} ${pt.x},${pt.y + 4.5} ${pt.x - 4.5},${pt.y}`}
            class="imputed-mark"
          >
            <title>Carried gap · {pt.label}: {formatForecastValue(pt.value, 5)}</title>
          </polygon>
        {/each}

        <!-- Naïve baseline line -->
        {#if !scene.singleHorizon}
          <path d={scene.naivePath} class="naive-line" />
        {/if}
        {#if scene.singleHorizon}
          {@const pt = scene.futurePoints[0]}
          <rect x={pt.x - 3.5} y={pt.yNaive - 3.5} width="7" height="7" class="naive-point">
            <title>H{pt.horizon} naïve · {pt.label}: {formatForecastValue(pt.naive, 5)}</title>
          </rect>
        {/if}

        <!-- Model forecast line -->
        {#if !scene.singleHorizon}
          <path d={scene.modelPath} class="model-line" />
        {/if}

        <!-- Forecast point markers -->
        {#each scene.futurePoints as pt}
          {#if scene.futurePoints.length <= 24 || pt.horizon === 1 || pt.horizon === scene.futurePoints.length}
            <circle cx={pt.x} cy={pt.yEstimate} r={scene.futurePoints.length <= 16 ? 3 : 2.2} class="model-point">
              <title>H{pt.horizon} · {pt.label} · Est {formatForecastValue(pt.estimate, 5)} · 80% [{formatForecastValue(pt.lower80, 5)}, {formatForecastValue(pt.upper80, 5)}] · 95% [{formatForecastValue(pt.lower95, 5)}, {formatForecastValue(pt.upper95, 5)}] · Naïve {formatForecastValue(pt.naive, 5)}</title>
            </circle>
          {/if}
        {/each}

        <!-- X axis ticks -->
        {#each scene.xTicks as tick, idx}
          {@const anchor = idx === 0 && tick.x < scene.plot.left + 44 ? 'start' : idx === scene.xTicks.length - 1 && tick.x > scene.plot.left + scene.plot.width - 44 ? 'end' : 'middle'}
          <line
            x1={tick.x}
            y1={scene.plot.top + scene.plot.height}
            x2={tick.x}
            y2={scene.plot.top + scene.plot.height + 4}
            class="axis-rule"
          />
          <text x={tick.x} y={scene.plot.top + scene.plot.height + 18} text-anchor={anchor} class="axis-label">{tick.label}</text>
        {/each}
      </svg>
    </div>

    {#if scene.truncatedHistory}
      <p class="disclosure" role="status" data-selectable>
        Showing last <span dir="ltr">{scene.historyShown}</span> of <span dir="ltr">{scene.historyTotal}</span> periods; final fit uses all <span dir="ltr">{scene.historyTotal}</span> periods.
      </p>
    {/if}
    {#if scene.collapsedBands}
      <p class="disclosure" role="status" data-selectable>
        Estimated innovation scale is zero. Prediction bands collapse onto the forecast line and do not imply certainty.
      </p>
    {/if}
    {#if scene.imputedCount > 0}
      <p class="disclosure" data-selectable>
        <span dir="ltr">{scene.imputedCount}</span> carried {scene.imputedCount === 1 ? 'period is' : 'periods are'} marked with diamonds on the history curve. Carried targets are excluded from held-out validation.
      </p>
    {/if}
  </div>

  <div class="card">
    <div class="card-head">
      <h3>Residual diagnostics (ACF &amp; PACF)</h3>
      {#if correlogram.available && correlogram.bound != null}
        <span class="meta-note" dir="ltr">Reference ±{correlogram.bound.toFixed(2)} (±1.96/√{correlogram.sampleSize})</span>
      {/if}
    </div>
    {#if correlogram.available}
      {@const step = corrTickStep(correlogram.lagCount)}
      <div class="corr-grid" dir="ltr">
        {#each [['acf', 'Residual ACF'], ['pacf', 'Residual PACF']] as [kind, title]}
          <div class="corr-panel">
            <div class="corr-title">{title}</div>
            <svg viewBox="0 0 320 132" role="img" aria-label={`${title} across lags 1 to ${correlogram.lagCount}`}>
              {#each [1, 0.5, 0, -0.5, -1] as level}
                <line x1="36" y1={corrY(level)} x2="306" y2={corrY(level)} class={level === 0 ? 'axis-rule' : 'grid-line'} />
                {#if level === 1 || level === 0 || level === -1}
                  <text x="30" y={corrY(level) + 3.5} text-anchor="end" class="axis-label">{level > 0 ? '+1' : String(level)}</text>
                {/if}
              {/each}
              {#if correlogram.bound != null}
                <line x1="36" y1={corrY(correlogram.bound)} x2="306" y2={corrY(correlogram.bound)} class="corr-bound" />
                <line x1="36" y1={corrY(-correlogram.bound)} x2="306" y2={corrY(-correlogram.bound)} class="corr-bound" />
              {/if}
              {#each correlogram.bars as bar, i}
                {@const value = kind === 'acf' ? bar.acf : bar.pacf}
                {@const exceeds = kind === 'acf' ? bar.acfExceeds : bar.pacfExceeds}
                {@const cx = corrBarX(i, correlogram.lagCount)}
                {@const zeroY = corrY(0)}
                {@const valY = corrY(value)}
                {@const barWidth = Math.max(2, Math.min(12, 220 / correlogram.lagCount - 2))}
                <rect
                  x={cx - barWidth / 2}
                  y={Math.min(zeroY, valY)}
                  width={barWidth}
                  height={Math.max(1, Math.abs(valY - zeroY))}
                  rx="1"
                  class={exceeds ? 'corr-bar exceeds' : 'corr-bar'}
                >
                  <title>Lag {bar.lag} · {title}: {value.toFixed(4)}</title>
                </rect>
                {#if bar.lag === 1 || bar.lag === correlogram.lagCount || bar.lag % step === 0}
                  <text x={cx} y="124" text-anchor="middle" class="axis-label">{bar.lag}</text>
                {/if}
              {/each}
            </svg>
          </div>
        {/each}
      </div>
      <p class="disclosure" data-selectable>
        Lag 0 is 1.00 (identity) and omitted from the bars; bars show lags <span dir="ltr">1–{correlogram.lagCount}</span>.
      </p>
    {:else}
      <div class="unavailable" role="status" data-selectable>
        <strong>Residual ACF / PACF unavailable</strong>
        <p>{correlogram.reason}</p>
      </div>
    {/if}
  </div>

  <div class="card">
    <div class="card-head">
      <h3>Held-out validation vs naïve baseline</h3>
      <span class={statusClass(comparison.overallVerdict)}>
        {comparison.isNaiveModel ? 'Naïve baseline' : comparison.overallLabel}
      </span>
    </div>
    <p class="disclosure" data-selectable>
      {#if comparison.isNaiveModel}
        Model is the last-value naïve baseline; all <span dir="ltr">{comparison.horizons}</span> {comparison.horizons === 1 ? 'horizon ties' : 'horizons tie'} naïve.
      {:else}
        <span dir="ltr">{comparison.beatsCount}</span> of <span dir="ltr">{comparison.horizons}</span> {comparison.horizons === 1 ? 'horizon beats' : 'horizons beat'} naïve MAE · <span dir="ltr">{comparison.tiesCount}</span> tied · <span dir="ltr">{comparison.trailsCount}</span> trailed.
      {/if}
      Observed targets: <span dir="ltr">{comparison.totalObserved}</span>{#if comparison.totalSkipped > 0} · Skipped carried: <span dir="ltr">{comparison.totalSkipped}</span>{/if}.
    </p>
    <div class="kpi-strip" dir="ltr">
      <div class="kpi">
        <span class="kpi-label">Mean MAE</span>
        <span class="kpi-val">{fmt(comparison.meanModelMAE)}</span>
        <span class="kpi-sub">Naïve {fmt(comparison.meanNaiveMAE)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Mean RMSE</span>
        <span class="kpi-val">{fmt(comparison.meanModelRMSE)}</span>
        <span class="kpi-sub">Naïve {fmt(comparison.meanNaiveRMSE)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Mean 80% cov</span>
        <span class="kpi-val">{formatCoverage(comparison.meanModelCov80)}</span>
        <span class="kpi-sub">Naïve {formatCoverage(comparison.meanNaiveCov80)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Mean 95% cov</span>
        <span class="kpi-val">{formatCoverage(comparison.meanModelCov95)}</span>
        <span class="kpi-sub">Naïve {formatCoverage(comparison.meanNaiveCov95)}</span>
      </div>
    </div>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (WebKit needs focus on the scroll region for keyboard navigation.) -->
    <div class="scroll" role="region" aria-label="Held-out comparison by horizon" tabindex="0">
      <table data-selectable aria-label="Held-out validation scores by horizon">
        <thead>
          <tr>
            <th scope="col">H</th>
            <th scope="col">vs Naïve</th>
            <th scope="col">Model MAE</th>
            <th scope="col">Naïve MAE</th>
            <th scope="col">Model RMSE</th>
            <th scope="col">Naïve RMSE</th>
            <th scope="col" title="Model / Naïve 80% empirical coverage">80% cov</th>
            <th scope="col" title="Model / Naïve 95% empirical coverage">95% cov</th>
            <th scope="col" title="Observed held-out validation targets">Obs</th>
            <th scope="col" title="Skipped carried validation targets">Skip</th>
          </tr>
        </thead>
        <tbody>
          {#each comparison.rows as row}
            <tr>
              <th scope="row" dir="ltr">H{row.horizon}</th>
              <td class="status-cell"><span class={statusClass(row.verdict)}>{statusShort(row.verdict)}</span></td>
              <td dir="ltr">{fmt(row.model.mae)}</td>
              <td dir="ltr">{fmt(row.naive.mae)}</td>
              <td dir="ltr">{fmt(row.model.rmse)}</td>
              <td dir="ltr">{fmt(row.naive.rmse)}</td>
              <td dir="ltr">{formatCoverage(row.model.coverage80)} / {formatCoverage(row.naive.coverage80)}</td>
              <td dir="ltr">{formatCoverage(row.model.coverage95)} / {formatCoverage(row.naive.coverage95)}</td>
              <td dir="ltr">{row.observed}</td>
              <td dir="ltr">{row.skipped}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-head">
      <h3>Forecast values &amp; prediction bands</h3>
      <label class="precision"><Checkbox bind:checked={full} /> Full precision</label>
    </div>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (WebKit needs focus on the scroll region for keyboard navigation.) -->
    <div class="scroll" role="region" aria-label="Forecast table" tabindex="0">
      <table data-selectable aria-label="Forecast horizons and intervals">
        <thead>
          <tr>
            <th scope="col">H</th>
            <th scope="col">UTC period</th>
            <th scope="col">Estimate</th>
            <th scope="col">Lower 80%</th>
            <th scope="col">Upper 80%</th>
            <th scope="col">Lower 95%</th>
            <th scope="col">Upper 95%</th>
            <th scope="col">Naïve</th>
            <th scope="col">Source</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as row, i}
            {@const h = row.forecast!}
            <tr>
              <th scope="row" dir="ltr">H{h.horizon}</th>
              <td class="time-cell" dir="ltr">{formatForecastTime(h.time, grain, false)}</td>
              <td dir="ltr">{fmt(row.estimate!)}</td>
              <td dir="ltr">{fmt(h.lower80)}</td>
              <td dir="ltr">{fmt(h.upper80)}</td>
              <td dir="ltr">{fmt(h.lower95)}</td>
              <td dir="ltr">{fmt(h.upper95)}</td>
              <td dir="ltr">{fmt(h.naive)}</td>
              <td>
                <Button variant="ghost" size="sm"
                  aria-label={`Horizon ${h.horizon} · Inspect contributing source rows`}
                  onclick={() => drillTo(i)}
                >Inspect</Button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</section>

<style>
  .forecast-view {
    /* ui-ignore color -- Keep the naive baseline distinct from imputed points and the fitted series. */
    --naive-series: light-dark(#b45309, #f59e0b);
    display: grid; gap: 12px; min-inline-size: 0; font-size: var(--fs-12);
  }
  .summary-head { display: flex; align-items: start; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
  .summary-copy { display: grid; gap: 4px; min-inline-size: 0; flex: 1 1 220px; }
  .summary-title { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; font-size: var(--fs-13); color: var(--ink); }
  .summary-meta, .disclosure, .meta-note { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }
  .card { display: grid; gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--chrome); min-inline-size: 0; }
  .card-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
  h3 { margin: 0; font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .legend { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; font-size: var(--fs-11); color: var(--muted); }
  .legend-item { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }
  .svg-wrap { inline-size: 100%; min-inline-size: 0; border-radius: var(--r-chip); background: var(--paper); border: 1px solid var(--line); padding: 6px; }
  svg { display: block; inline-size: 100%; block-size: auto; font-variant-numeric: tabular-nums; }
  .grid-line { stroke: var(--line); stroke-width: 1; }
  .axis-rule { stroke: var(--field-line); stroke-width: 1; }
  .axis-label { fill: var(--muted); font-size: var(--fs-10); font-family: var(--ui-font); }
  .boundary-line { stroke: var(--field-line); stroke-width: 1; stroke-dasharray: 3 3; }
  .boundary-label { fill: var(--muted); font-size: var(--fs-10); font-weight: 500; font-family: var(--ui-font); }
  .band95, .sw-band95 { fill: color-mix(in srgb, var(--accent-solid) 15%, transparent); }
  .band80, .sw-band80 { fill: color-mix(in srgb, var(--accent-solid) 28%, transparent); }
  .single-band95 { stroke: color-mix(in srgb, var(--accent-solid) 32%, transparent); stroke-width: 8; stroke-linecap: butt; }
  .single-cap95 { stroke: color-mix(in srgb, var(--accent-solid) 60%, transparent); stroke-width: 1.5; }
  .single-band80 { stroke: color-mix(in srgb, var(--accent-solid) 55%, transparent); stroke-width: 12; stroke-linecap: butt; }
  .history-line, .sw-history { fill: none; stroke: var(--ink); stroke-width: 1.75; stroke-linejoin: round; stroke-linecap: round; }
  .model-line, .sw-model { fill: none; stroke: var(--accent-solid); stroke-width: 2.2; stroke-linejoin: round; stroke-linecap: round; }
  .connector-model { fill: none; stroke: var(--accent-solid); stroke-width: 1.3; stroke-dasharray: 2 3; opacity: 0.55; }
  .naive-line, .sw-naive { fill: none; stroke: var(--naive-series); stroke-width: 1.65; stroke-dasharray: 5 4; stroke-linejoin: round; }
  .connector-naive { fill: none; stroke: var(--naive-series); stroke-width: 1.1; stroke-dasharray: 2 3; opacity: 0.45; }
  .model-point { fill: var(--accent-solid); stroke: var(--paper); stroke-width: 1; }
  .naive-point { fill: var(--naive-series); stroke: var(--paper); stroke-width: 1; }
  .imputed-mark, .sw-imputed { fill: var(--paper); stroke: var(--warning); stroke-width: 1.75; }

  .corr-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 8px; min-inline-size: 0; }
  .corr-panel { display: grid; gap: 4px; padding: 8px; border: 1px solid var(--line); border-radius: var(--r-chip); background: var(--paper); min-inline-size: 0; }
  .corr-title { font-size: var(--fs-11); font-weight: 600; color: var(--muted); }
  .corr-bound { stroke: var(--warning); stroke-width: 1; stroke-dasharray: 3 3; opacity: 0.85; }
  .corr-bar { fill: color-mix(in srgb, var(--accent-solid) 62%, var(--muted)); }
  .corr-bar.exceeds { fill: var(--warning); }
  .unavailable { padding: 10px 12px; border-radius: var(--r-chip); background: var(--surface); border: 1px solid var(--line); display: grid; gap: 4px; }
  .unavailable strong { font-size: var(--fs-12); color: var(--ink); }
  .unavailable p { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }

  .kpi-strip { display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 6px; min-inline-size: 0; }
  .kpi { display: grid; gap: 2px; padding: 7px 9px; border-radius: var(--r-chip); background: var(--paper); border: 1px solid var(--line); font-variant-numeric: tabular-nums; }
  .kpi-label { font-size: var(--fs-11); color: var(--muted); }
  .kpi-val { font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .kpi-sub { font-size: var(--fs-11); color: var(--muted); }

  .precision { display: inline-flex; align-items: center; gap: 5px; font-size: var(--fs-12); color: var(--muted); font-weight: 400; margin: 0; }
  .scroll { overflow: auto; max-block-size: 36vh; border: 1px solid var(--line); border-radius: var(--r-chip); background: var(--paper); }
  .scroll:focus-visible { border-color: var(--accent); }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); white-space: nowrap; }
  th, td { text-align: end; padding: 5px 6px; }
  th:first-child, td:first-child { text-align: start; }
  td.status-cell, td.time-cell { text-align: start; }
  thead th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--chrome); font-weight: 600; color: var(--ink); }
  tbody tr + tr > * { border-block-start: 1px solid var(--line); }
  tbody tr:hover, tbody tr:focus-within { background: var(--hover); }
  .forecast-view :global(button) { cursor: pointer; color: var(--accent); }
  .forecast-view :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
</style>
