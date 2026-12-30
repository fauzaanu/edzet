<script lang="ts">
  import { Button, Checkbox } from '../ui'
  import { AlertTriangle, FlaskConical } from '@lucide/svelte'
  import { analysisLimit, metricLabel, statusLabel, type AnalysisPage, type AnalysisResult } from './analysis'
  import {
    approximationLabel,
    buildForestPlotScene,
    cleanCategoryToken,
    effectLabel,
    formatCI,
    formatDF,
    formatInferenceNumber,
    formatLogP,
    formatPValue,
    getInferenceTestMeta,
    inferenceAdjustments,
    inferenceAlternatives,
    inferenceRowLabel,
    NON_CAUSAL_DISCLOSURE,
    statisticSymbol,
  } from './analysisInference'

  let {
    result,
    page,
    onpage,
  }: {
    result: AnalysisResult
    page: AnalysisPage
    onpage: (page: AnalysisPage) => void
  } = $props()

  let full = $state(false)
  let highlightedRow = $state<number | null>(null)

  const spec = $derived(result.spec)
  const opts = $derived(spec.inference!)
  const meta = $derived(getInferenceTestMeta(opts?.test))
  const rows = $derived(result.results ?? [])
  const alpha = $derived(opts?.alpha || 0.05)
  const ciPct = $derived(Number(((1 - alpha) * 100).toPrecision(4)))

  const forest = $derived(buildForestPlotScene(rows, alpha))

  const allWarnings = $derived.by(() => {
    const seen = new Set<string>()
    const out: string[] = []
    for (const w of result.warnings ?? []) {
      if (w && !seen.has(w)) {
        seen.add(w)
        out.push(w)
      }
    }
    for (const r of rows) {
      for (const w of r.inference?.warnings ?? []) {
        if (w && !seen.has(w)) {
          seen.add(w)
          out.push(w)
        }
      }
    }
    return out
  })

  const anovaRows = $derived(rows.filter(r => r.inference?.ssBetween != null))
  const chiRows = $derived(rows.filter(r => r.inference?.test === 'chi_square' && r.inference.minExpected != null))
  const resampledRows = $derived(rows.filter(r => (r.inference?.resamples ?? 0) > 0))

  const altText = $derived(
    inferenceAlternatives[(opts?.alternative || 'two.sided') as keyof typeof inferenceAlternatives] ?? opts?.alternative ?? 'Two-sided',
  )
  const adjustText = $derived(
    inferenceAdjustments[(opts?.adjust || 'none') as keyof typeof inferenceAdjustments] ?? opts?.adjust ?? 'None',
  )

  function shorten(text: string, maxChars = 24): string {
    return text.length > maxChars ? text.slice(0, maxChars - 1) + '…' : text
  }

  function drillTo(localIndex: number) {
    onpage({ offset: page.offset, resultIndex: page.offset + localIndex })
  }

  function toggleHighlight(localIndex: number) {
    highlightedRow = highlightedRow === localIndex ? null : localIndex
  }

  function handlePlotKey(event: KeyboardEvent, localIndex: number) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      toggleHighlight(localIndex)
    } else if (event.key === 'Escape') {
      highlightedRow = null
    }
  }
</script>

<section class="inference-view" aria-label="Hypothesis test results" lang="en" dir="ltr">
  <header class="summary-head">
    <div class="summary-copy">
      <div class="summary-title">
        <FlaskConical size={15} strokeWidth={1.75} aria-hidden="true" />
        <strong>{meta.label}</strong>
        <span class="pill">{altText}</span>
        <span class="pill" dir="ltr">α = {alpha}</span>
        <span class="pill">Adjust: {adjustText}</span>
      </div>
      <p class="summary-meta">
        {#if rows[0]?.inference?.approximation}
          Method: {approximationLabel(rows[0].inference.approximation)}
        {/if}
        {#if rows[0]?.inference?.adjustFamily}
          · Family: <span dir="ltr">{rows[0].inference.adjustFamily}</span>
        {/if}
      </p>
    </div>
    <label class="precision-toggle">
      <Checkbox bind:checked={full} />
      Full precision
    </label>
  </header>

  {#if allWarnings.length > 0}
    <div class="warnings-box" role="status" aria-label="Statistical diagnostics and warnings">
      <div class="warnings-head">
        <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
        <strong>Diagnostics &amp; assumptions</strong>
      </div>
      <ul>
        {#each allWarnings as message, i (i)}
          <li data-selectable>{message}</li>
        {/each}
      </ul>
    </div>
  {/if}

  {#if forest}
    <div class="card">
      <div class="card-head">
        <h3>{forest.nullValue === 1 ? 'Odds ratio plot' : `Effect estimates & ${forest.confidenceLabel}`}</h3>
        <div class="legend" aria-label="Forest plot legend">
          <span class="legend-item">
            <svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4" class="dot-sig" /></svg>
            p &lt; α
          </span>
          <span class="legend-item">
            <svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4" class="dot-ns" /></svg>
            p ≥ α
          </span>
          <span class="legend-item">
            <svg width="16" height="12" aria-hidden="true"><line x1="8" y1="1" x2="8" y2="11" class="null-line" /></svg>
            Null ({forest.nullValue})
          </span>
        </div>
      </div>

      <div class="svg-wrap" dir="ltr">
        <svg
          viewBox={`0 0 ${forest.width} ${forest.height}`}
          role="img"
          aria-label={`Forest plot of ${forest.rows.length} effect estimates with ${forest.confidenceLabel} and null reference at ${forest.nullValue}`}
        >
          <!-- Vertical grid lines and X axis ticks -->
          {#each forest.ticks as tick, i (i)}
            <line
              x1={tick.x}
              y1={forest.plot.top}
              x2={tick.x}
              y2={forest.plot.top + forest.plot.height}
              class="grid-line"
            />
            <text
              x={tick.x}
              y={forest.plot.top + forest.plot.height + 15}
              text-anchor="middle"
              class="axis-tick"
            >{tick.label}</text>
          {/each}

          <!-- Null-effect vertical reference line (0 or odds ratio 1) -->
          <line
            x1={forest.nullX}
            y1={forest.plot.top - 6}
            x2={forest.nullX}
            y2={forest.plot.top + forest.plot.height + 2}
            class="null-line"
          />
          <text x={forest.nullX} y={forest.plot.top - 10} text-anchor="middle" class="null-label">
            Null = {forest.nullValue}
          </text>

          <!-- Baseline -->
          <line
            x1={forest.plot.left}
            y1={forest.plot.top + forest.plot.height}
            x2={forest.plot.left + forest.plot.width}
            y2={forest.plot.top + forest.plot.height}
            class="axis-base"
          />

          <!-- Forest rows -->
          {#each forest.rows as item (item.rowIndex)}
            {@const active = highlightedRow === item.rowIndex}
            <g
              class="forest-row"
              class:active
              role="button"
              tabindex="0"
              aria-label={`${item.label}: ${formatInferenceNumber(item.effect, full)}, CI ${formatCI(item.lower, item.upper, item.oneSided === 'none' ? 'two.sided' : item.oneSided, full)}`}
              aria-pressed={active}
              onclick={() => toggleHighlight(item.rowIndex)}
              onkeydown={e => handlePlotKey(e, item.rowIndex)}
            >
              {#if active}
                <rect
                  x="2"
                  y={item.y - 16}
                  width={forest.width - 4}
                  height="32"
                  rx="4"
                  class="row-highlight"
                />
              {/if}
              <text
                x={forest.plot.left - 10}
                y={item.y + 4}
                text-anchor="end"
                class="row-label"
                unicode-bidi="plaintext"
              >
                <tspan unicode-bidi="isolate">{shorten(item.label, 24)}</tspan>
                <title>{item.label}</title>
              </text>

              <!-- Horizontal CI whisker -->
              {#if item.xLower != null && item.xUpper != null}
                <line
                  x1={item.xLower}
                  y1={item.y}
                  x2={item.xUpper}
                  y2={item.y}
                  class={item.significant ? 'whisker sig' : 'whisker'}
                  stroke-dasharray={item.isBootstrap ? '4 2' : undefined}
                />
                {#if item.oneSided !== 'less'}
                  <line x1={item.xLower} y1={item.y - 5} x2={item.xLower} y2={item.y + 5} class={item.significant ? 'whisker sig' : 'whisker'} />
                {/if}
                {#if item.oneSided !== 'greater'}
                  <line x1={item.xUpper} y1={item.y - 5} x2={item.xUpper} y2={item.y + 5} class={item.significant ? 'whisker sig' : 'whisker'} />
                {/if}
              {/if}

              <!-- Effect estimate dot -->
              <circle
                cx={item.xEffect}
                cy={item.y}
                r={active ? 5.5 : 4.5}
                class={item.significant ? 'dot-sig' : 'dot-ns'}
              >
                <title>{item.label} · {effectLabel(item.effectName)}: {formatInferenceNumber(item.effect, true)} · CI {formatCI(item.lower, item.upper, item.oneSided === 'none' ? 'two.sided' : item.oneSided, true)}</title>
              </circle>
            </g>
          {/each}

          <!-- X-axis caption -->
          <text
            x={forest.plot.left + forest.plot.width / 2}
            y={forest.height - 6}
            text-anchor="middle"
            class="axis-caption"
          >{forest.effectAxisLabel}</text>
        </svg>
      </div>
    </div>
  {/if}

  <!-- Pagination header -->
  <div class="page">
    <span role="status">Results {rows.length ? page.offset + 1 : 0}–{page.offset + rows.length} of {result.total}</span>
    {#if result.total > analysisLimit}
      <Button variant="ghost" size="sm" disabled={!page.offset} onclick={() => onpage({ offset: Math.max(0, page.offset - analysisLimit) })}>Previous</Button>
      <Button variant="ghost" size="sm" disabled={page.offset + rows.length >= result.total} onclick={() => onpage({ offset: page.offset + rows.length })}>Next</Button>
    {/if}
  </div>

  <!-- Main inference results table -->
  <div class="scroll" data-selectable>
    <table aria-label="Hypothesis testing results">
      <thead>
        <tr>
          <th scope="col">Comparison</th>
          <th scope="col" class="num">Effect</th>
          <th scope="col" class="num">SE</th>
          <th scope="col" class="num">{ciPct}% CI</th>
          <th scope="col" class="num">Statistic</th>
          <th scope="col" class="num">df</th>
          <th scope="col" class="num">p-value</th>
          <th scope="col" class="num">ln(p)</th>
          <th scope="col" class="num">Adj. p</th>
          <th scope="col">Family</th>
          <th scope="col" class="num">Rows</th>
          <th scope="col">Status</th>
        </tr>
      </thead>
      <tbody>
        {#each rows as row, i (page.offset + i)}
          {@const inf = row.inference}
          {@const active = highlightedRow === i}
          {@const pEff = inf?.adjustedP ?? inf?.pValue}
          {@const sig = pEff != null && pEff < alpha}
          <tr class:active onclick={() => toggleHighlight(i)}>
            <th scope="row">
              <div class="comp-cell">
                <span class="comp-name"><bdi>{inferenceRowLabel(row)}</bdi></span>
                <span class="comp-sub">
                  {metricLabel(row.metric, 'hypothesis')}
                  {#if inf?.groupCounts?.length}
                    · <span dir="ltr">n = {inf.groupCounts.join(', ')}</span>
                  {/if}
                  {#if inf?.excludedPairs}
                    · <span dir="ltr">{inf.excludedPairs} excluded pairs</span>
                  {/if}
                  {#if inf?.zeroDiffs}
                    · <span dir="ltr">{inf.zeroDiffs} zero diffs</span>
                  {/if}
                  {#if inf?.tieCount}
                    · <span dir="ltr">{inf.tieCount} ties</span>
                  {/if}
                </span>
              </div>
            </th>
            <td dir="ltr" class="num">
              <span class="val">{formatInferenceNumber(inf?.effect, full)}</span>
              {#if inf?.effectName}<span class="sub">{effectLabel(inf.effectName)}</span>{/if}
            </td>
            <td dir="ltr" class="num">{formatInferenceNumber(inf?.se, full)}</td>
            <td dir="ltr" class="num">
              <span>{formatCI(inf?.ciLower, inf?.ciUpper, inf?.alternative, full)}</span>
              {#if inf?.bootstrapLower != null || inf?.bootstrapUpper != null}
                <span class="sub">Boot {formatCI(inf.bootstrapLower, inf.bootstrapUpper, inf.alternative, full)}</span>
              {/if}
            </td>
            <td dir="ltr" class="num">
              {#if inf?.statistic != null}
                <span class="stat-name">{statisticSymbol(inf.statisticName)} =</span> {formatInferenceNumber(inf.statistic, full)}
              {:else}
                —
              {/if}
            </td>
            <td dir="ltr" class="num">{formatDF(inf?.df1, inf?.df2, full)}</td>
            <td dir="ltr" class="num" class:sig>{formatPValue(inf?.pValue, full)}</td>
            <td dir="ltr" class="num">{formatLogP(inf?.logP, full)}</td>
            <td dir="ltr" class="num" class:sig>{formatPValue(inf?.adjustedP, full)}</td>
            <td dir="ltr" class="family-cell">
              {#if inf?.adjustFamily}
                <span>{inf.adjustFamily}</span>
                {#if inf.adjustMethod && inf.adjustMethod !== 'none'}
                  <span class="sub">{inferenceAdjustments[inf.adjustMethod as keyof typeof inferenceAdjustments] ?? inf.adjustMethod}</span>
                {/if}
              {:else}
                —
              {/if}
            </td>
            <td dir="ltr" class="num">
              {#if row.count > 0}
                <Button variant="ghost" size="sm" class="drill-btn"
                  aria-label={`Inspect ${row.count} contributing rows for ${inferenceRowLabel(row)}`}
                  onclick={e => { e.stopPropagation(); drillTo(i) }}
                >{row.count}</Button>
              {:else}
                0
              {/if}
            </td>
            <td class:warning={row.status !== 'ok'}>{statusLabel(row.status)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>

  {#if anovaRows.length > 0}
    <div class="card">
      <h3>ANOVA variance decomposition</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="ANOVA sums of squares">
          <thead>
            <tr>
              <th scope="col">Outcome</th>
              <th scope="col" class="num">SS Between</th>
              <th scope="col" class="num">SS Within</th>
              <th scope="col" class="num">MS Between</th>
              <th scope="col" class="num">MS Within</th>
              <th scope="col" class="num">η²</th>
            </tr>
          </thead>
          <tbody>
            {#each anovaRows as r, idx (idx)}
              <tr>
                <th scope="row"><bdi>{r.field}</bdi></th>
                <td dir="ltr" class="num">{formatInferenceNumber(r.inference?.ssBetween, full)}</td>
                <td dir="ltr" class="num">{formatInferenceNumber(r.inference?.ssWithin, full)}</td>
                <td dir="ltr" class="num">{formatInferenceNumber(r.inference?.msBetween, full)}</td>
                <td dir="ltr" class="num">{formatInferenceNumber(r.inference?.msWithin, full)}</td>
                <td dir="ltr" class="num">{formatInferenceNumber(r.inference?.etaSquared, full)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  {/if}

  {#if chiRows.length > 0}
    <div class="card">
      <h3>Contingency sparsity &amp; expected counts</h3>
      <div class="metrics-grid">
        {#each chiRows as r, idx (idx)}
          <div class="metric-item">
            <div class="metric-head">
              <strong dir="auto">{inferenceRowLabel(r)}</strong>
              <span class="pill" dir="ltr">Cramér’s V = {formatInferenceNumber(r.inference?.cramersV, full)}</span>
              <span class="pill" dir="ltr">Min expected = {formatInferenceNumber(r.inference?.minExpected, full)}</span>
              {#if (r.inference?.sparseCellsLT5 ?? 0) > 0}
                <span class="pill warn" dir="ltr">{r.inference!.sparseCellsLT5} cells &lt; 5</span>
              {/if}
              {#if (r.inference?.sparseCellsLT1 ?? 0) > 0}
                <span class="pill warn" dir="ltr">{r.inference!.sparseCellsLT1} cells &lt; 1</span>
              {/if}
            </div>
            {#if r.inference?.expected?.length}
              <div class="scroll compact" data-selectable>
                <table aria-label="Expected cell counts">
                  <thead>
                    <tr>
                      <th scope="col">Row</th>
                      {#each r.inference.expected[0] ?? [] as _, cIdx (cIdx)}
                        <th scope="col" class="num">Col {cIdx + 1}</th>
                      {/each}
                    </tr>
                  </thead>
                  <tbody>
                    {#each r.inference.expected as expRow, rIdx (rIdx)}
                      <tr>
                        <th scope="row"><bdi>{cleanCategoryToken(r.inference.groups?.[rIdx] ?? `Row ${rIdx + 1}`)}</bdi></th>
                        {#each expRow ?? [] as val, cIdx (cIdx)}
                          <td dir="ltr" class="num" class:warning={val < 5}>{formatInferenceNumber(val, full)}</td>
                        {/each}
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}
          </div>
        {/each}
      </div>
    </div>
  {/if}

  {#if resampledRows.length > 0}
    <div class="card">
      <h3>Seeded resampling diagnostics</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="Resampling results">
          <thead>
            <tr>
              <th scope="col">Comparison</th>
              <th scope="col" class="num">Resamples</th>
              <th scope="col" class="num">Seed</th>
              <th scope="col">RNG</th>
              <th scope="col" class="num">Perm. p</th>
              <th scope="col" class="num">MC SE</th>
              <th scope="col" class="num">Bootstrap CI</th>
            </tr>
          </thead>
          <tbody>
            {#each resampledRows as r, idx (idx)}
              {@const inf = r.inference!}
              <tr>
                <th scope="row"><bdi>{inferenceRowLabel(r)}</bdi></th>
                <td dir="ltr" class="num">{inf.resamples}</td>
                <td dir="ltr" class="num">{inf.seed ?? 0}</td>
                <td dir="ltr" class="mono">{inf.rng || 'pcg64'}</td>
                <td dir="ltr" class="num">{formatPValue(inf.resampleP, full)}</td>
                <td dir="ltr" class="num">{formatInferenceNumber(inf.monteCarloSE, full)}</td>
                <td dir="ltr" class="num">{formatCI(inf.bootstrapLower, inf.bootstrapUpper, inf.alternative, full)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  {/if}

  <p class="footnote">{NON_CAUSAL_DISCLOSURE}</p>
</section>

<style>
  .inference-view { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; min-inline-size: 0; font-size: var(--fs-12); }
  .summary-head { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: 8px 12px; }
  .summary-copy { display: grid; gap: 4px; min-inline-size: 0; }
  .summary-title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; color: var(--ink); font-size: var(--fs-13); }
  .summary-meta { margin: 0; color: var(--muted); font-size: var(--fs-12); }
  .precision-toggle { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-12); cursor: pointer; white-space: nowrap; }
  .precision-toggle :global(input) { inline-size: auto; min-block-size: 0; }
  .pill { display: inline-flex; align-items: center; padding: 2px 7px; border-radius: var(--r-chip); background: var(--surface); color: var(--muted); font-size: var(--fs-11); font-weight: 500; white-space: nowrap; }
  .pill.warn { background: var(--warning-tint); color: var(--warning); }

  .warnings-box { padding: 8px 10px; border-radius: var(--r-control); background: var(--warning-tint); border: 1px solid color-mix(in srgb, var(--warning) 28%, transparent); color: var(--ink); }
  .warnings-head { display: flex; align-items: center; gap: 6px; color: var(--warning); font-size: var(--fs-12); margin-block-end: 4px; }
  .warnings-box ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 3px; font-size: var(--fs-12); line-height: 1.45; }

  .card { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--surface); min-inline-size: 0; }
  .card h3 { margin: 0; font-size: var(--fs-13); color: var(--ink); }
  .card-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 12px; }
  .legend { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; color: var(--muted); font-size: var(--fs-11); }
  .legend-item { display: inline-flex; align-items: center; gap: 4px; white-space: nowrap; }

  .svg-wrap { border: 1px solid var(--line); border-radius: var(--r-chip); background: var(--paper); padding: 6px; overflow: hidden; }
  svg { display: block; inline-size: 100%; block-size: auto; }
  .grid-line { stroke: var(--line); stroke-width: 1; }
  .axis-base { stroke: var(--bezel); stroke-width: 1; }
  .null-line { stroke: var(--warning); stroke-width: 1.4; stroke-dasharray: 4 3; }
  .null-label { fill: var(--warning); font-size: var(--fs-10); font-weight: 600; font-family: var(--ui-font); }
  .axis-tick { fill: var(--muted); font-size: var(--fs-10); font-family: var(--ui-font); font-variant-numeric: tabular-nums; }
  .axis-caption { fill: var(--muted); font-size: var(--fs-11); font-weight: 500; font-family: var(--ui-font); }
  .row-label { fill: var(--ink); font-size: var(--fs-11); font-family: var(--ui-font); }
  .row-highlight { fill: var(--selection); }
  .forest-row { cursor: pointer; }
  .forest-row:focus-visible { outline: none; }
  .forest-row:focus-visible .row-label { fill: var(--accent); text-decoration: underline; }
  .whisker { stroke: var(--muted); stroke-width: 1.8; stroke-linecap: round; }
  .whisker.sig { stroke: var(--accent); }
  .dot-sig { fill: var(--accent-solid); stroke: var(--paper); stroke-width: 1.4; }
  .dot-ns { fill: var(--paper); stroke: var(--muted); stroke-width: 2; }

  .page { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-weight: 600; color: var(--muted); }
  .page span { margin-inline-end: auto; }

  .scroll { overflow: auto; max-block-size: 46vh; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--paper); }
  .scroll.compact { max-block-size: 26vh; }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); }
  th, td { padding: 6px 8px; text-align: start; border-block-end: 1px solid var(--line); vertical-align: top; }
  thead th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--chrome); color: var(--muted); font-weight: 600; white-space: nowrap; }
  th.num, td.num { text-align: end; white-space: nowrap; }
  tbody tr:hover { background: var(--hover); }
  tbody tr.active { background: var(--selection); }
  .comp-cell { display: grid; gap: 2px; min-inline-size: 10rem; }
  .comp-name { font-weight: 600; color: var(--ink); }
  .comp-sub, .sub { display: block; font-size: var(--fs-11); color: var(--muted); font-weight: 400; white-space: nowrap; }
  .stat-name { color: var(--muted); }
  .sig { color: var(--accent); font-weight: 600; }
  .family-cell { white-space: nowrap; color: var(--muted); }
  .mono { font-family: var(--mono-font); font-size: var(--fs-11); }
  .warning { color: var(--warning); font-weight: 500; }
  .inference-view :global(.drill-btn) { min-block-size: 22px; padding: 1px 6px; color: var(--accent); text-decoration: underline; text-underline-offset: 2px; }
  .inference-view :global(.drill-btn:focus-visible), .inference-view :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }

  .metrics-grid { display: grid; gap: 10px; }
  .metric-item { display: grid; gap: 6px; min-inline-size: 0; }
  .metric-head { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .footnote { margin: 0; color: var(--quiet); font-size: var(--fs-11); line-height: 1.45; }
</style>
