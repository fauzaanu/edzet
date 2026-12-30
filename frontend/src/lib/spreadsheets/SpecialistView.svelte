<script lang="ts">
  import { Button, Checkbox } from '../ui'
  import { Activity, AlertTriangle, GitBranch, Layers } from '@lucide/svelte'
  import { statusLabel, type AnalysisPage, type AnalysisResult } from './analysis'
  import {
    buildClassifyCurvesScene,
    buildClusterSummaryScene,
    buildCoxForestScene,
    buildDendrogramScene,
    buildKaplanMeierScene,
    buildMixedBLUPScene,
    buildPCABiplotScene,
    buildPCAScreeScene,
    clusterDistances,
    clusterLinkages,
    formatInterval,
    formatLogPVal,
    formatPct,
    formatPVal,
    formatStat,
    mixedEstimators,
    multivariateTasks,
    survivalTasks,
    survivalTies,
  } from './analysisSpecialist'
  import type { SheetController } from './controller.svelte'
  import { columnIndex } from './refs'

  let {
    result,
    page,
    ctl,
    onpage,
  }: {
    result: AnalysisResult
    page: AnalysisPage
    ctl: SheetController
    onpage: (page: AnalysisPage) => void
  } = $props()

  let full = $state(false)
  let selectedStratum = $state(0)

  const spec = $derived(result.spec)
  const rows = $derived(result.results ?? [])
  const profile = $derived(result.profile)
  const method = $derived(spec.method)

  const mv = $derived(rows[0]?.multivariate ?? null)
  const surv = $derived(rows[0]?.survival ?? null)
  const mx = $derived(rows[0]?.mixed ?? null)

  function colLabel(col: string): string {
    if (!col || col === '(Intercept)') return col
    if (!profile.header) return col
    const idx = columnIndex(col)
    if (idx < 0) return col
    const name = ctl.display({ row: profile.firstRow - 2, col: idx })
    return name ? `${col} · ${name.slice(0, 32)}` : col
  }

  function shortColLabel(col: string): string {
    if (!col || col === '(Intercept)') return col
    if (!profile.header) return col
    const idx = columnIndex(col)
    if (idx < 0) return col
    const name = ctl.display({ row: profile.firstRow - 2, col: idx })
    return name ? name.slice(0, 22) : col
  }

  function shorten(text: string, maxChars = 22): string {
    return text.length > maxChars ? text.slice(0, maxChars - 1) + '…' : text
  }

  function drillTo(rowIndex: number) {
    onpage({ offset: page.offset, resultIndex: page.offset + rowIndex })
  }

  const allWarnings = $derived.by(() => {
    const seen = new Set<string>()
    const out: string[] = []
    const sources = [
      ...(result.warnings ?? []),
      ...(mv?.warnings ?? []),
      ...(surv?.warnings ?? []),
      ...(mx?.warnings ?? []),
    ]
    for (const w of sources) {
      if (w && !seen.has(w)) {
        seen.add(w)
        out.push(w)
      }
    }
    return out
  })

  // PCA scenes
  const pcaScree = $derived(mv?.task === 'pca' ? buildPCAScreeScene(mv.pca) : null)
  const pcaFeatureLabels = $derived((mv?.featureNames ?? []).map(shortColLabel))
  const pcaBiplot = $derived(mv?.task === 'pca' ? buildPCABiplotScene(mv.pca, pcaFeatureLabels) : null)

  // Clustering scenes
  const clusterBars = $derived((mv?.task === 'kmeans' || mv?.task === 'hclust') ? buildClusterSummaryScene(mv.cluster) : null)
  const dendrogram = $derived(
    mv?.task === 'hclust' && mv.cluster?.dendrogram
      ? buildDendrogramScene(mv.cluster.dendrogram, mv.cluster.clusters?.length ?? 2, mv.observations)
      : null,
  )

  // Classify scenes
  const clsCurves = $derived(mv?.task === 'classify' ? buildClassifyCurvesScene(mv.classify) : null)

  // Survival scenes
  const kmScene = $derived(surv?.task === 'kaplan_meier' ? buildKaplanMeierScene(surv) : null)
  const coxForest = $derived(surv?.task === 'cox' ? buildCoxForestScene(surv.cox, surv.alpha || 0.05) : null)
  const activeStratumIdx = $derived(
    surv?.strata?.length ? Math.min(selectedStratum, surv.strata.length - 1) : 0,
  )
  const activeStratum = $derived(surv?.strata?.[activeStratumIdx] ?? null)

  // Mixed effects scene
  const blupScene = $derived(mx ? buildMixedBLUPScene(mx) : null)
  const ciPct = $derived.by(() => {
    const a = surv?.alpha ?? mx?.alpha ?? 0.05
    return Number(((1 - a) * 100).toPrecision(4))
  })
</script>

<section class="specialist-view" aria-label="Specialist statistical results" lang="en" dir="ltr">
  <!-- Header -->
  <header class="summary-head">
    <div class="summary-copy">
      <div class="summary-title">
        {#if method === 'multivariate'}
          <Layers size={15} strokeWidth={1.75} aria-hidden="true" />
          <strong>{mv ? (multivariateTasks[mv.task as keyof typeof multivariateTasks] ?? mv.task) : 'Multivariate & ML'}</strong>
          {#if mv}
            <span class="pill" dir="ltr">n = {mv.observations.toLocaleString('en-US')}</span>
            <span class="pill" dir="ltr">p = {mv.features}</span>
            <span class="pill">{mv.center ? 'Centered' : 'Uncentered'}{mv.scale ? ' · Scaled' : ''}</span>
            {#if mv.distance}
              <span class="pill">{clusterDistances[mv.distance as keyof typeof clusterDistances] ?? mv.distance}</span>
            {/if}
            {#if mv.linkage}
              <span class="pill">{clusterLinkages[mv.linkage as keyof typeof clusterLinkages] ?? mv.linkage}</span>
            {/if}
          {/if}
        {:else if method === 'survival'}
          <Activity size={15} strokeWidth={1.75} aria-hidden="true" />
          <strong>{surv ? (survivalTasks[surv.task as keyof typeof survivalTasks] ?? surv.task) : 'Survival analysis'}</strong>
          {#if surv}
            <span class="pill" dir="ltr">n = {surv.observations.toLocaleString('en-US')}</span>
            <span class="pill" dir="ltr">{surv.events} events · {surv.censored} censored</span>
            {#if surv.ties}
              <span class="pill">Ties: {survivalTies[surv.ties as keyof typeof survivalTies] ?? surv.ties}</span>
            {/if}
            <span class="pill" dir="ltr">α = {surv.alpha}</span>
          {/if}
        {:else}
          <GitBranch size={15} strokeWidth={1.75} aria-hidden="true" />
          <strong>Linear Mixed Effects (Random Intercept)</strong>
          {#if mx}
            <span class="pill">{mixedEstimators[mx.estimator as keyof typeof mixedEstimators] ?? mx.estimator.toUpperCase()}</span>
            <span class="pill" dir="ltr">n = {mx.observations.toLocaleString('en-US')}</span>
            <span class="pill" dir="ltr">{mx.groups} groups</span>
            <span class="pill" dir="ltr">α = {mx.alpha}</span>
          {/if}
        {/if}
      </div>
      {#if surv}
        <p class="summary-meta" data-selectable>
          Time <bdi>{colLabel(surv.timeField)}</bdi> · Event <bdi>{colLabel(surv.eventField)}</bdi> · Origin: <bdi>{surv.timeOrigin}</bdi>
        </p>
      {:else if mx}
        <p class="summary-meta" data-selectable>
          Outcome <bdi>{colLabel(mx.outcomeField)}</bdi> · Random intercept <bdi>(1 | {colLabel(mx.groupField)})</bdi>
        </p>
      {:else if mv?.classify}
        <p class="summary-meta" data-selectable>
          Outcome <bdi>{colLabel(mv.classify.outcomeField)}</bdi> · Positive class: <bdi>{mv.classify.positiveLabel}</bdi> (vs <bdi>{mv.classify.negativeLabel}</bdi>)
          · {#if mv.classify.groupFold}Grouped {mv.classify.folds}-fold CV by <bdi>{colLabel(mv.classify.groupFold)}</bdi> ({mv.classify.groupCount} groups){:else}Stratified {mv.classify.folds}-fold CV{/if}
        </p>
      {/if}
    </div>
    <div class="head-actions">
      <label class="precision-toggle">
        <Checkbox bind:checked={full} />
        Full precision
      </label>
    </div>
  </header>

  <!-- Explicit Singular Fit Warning Banner (Mixed Effects) -->
  {#if mx?.isSingular}
    <div class="alert-banner" role="alert" aria-label="Singular fit warning" data-selectable>
      <div class="alert-head">
        <AlertTriangle size={15} strokeWidth={1.85} aria-hidden="true" />
        <strong>Singular fit (isSingular)</strong>
      </div>
      <p>
        Estimated group random-intercept variance is on the boundary of zero
        (<span dir="ltr">θ = σ_group / σ_residual = {formatStat(mx.theta, full)} ≤ {mx.singularTolerance}</span>,
        <span dir="ltr">σ_group = {formatStat(mx.sigmaGroup, full)}</span>, <span dir="ltr">ICC = {formatStat(mx.icc, full)}</span>).
        Group-level BLUPs collapse toward zero and fixed-effect degrees of freedom fall back to residual df (<span dir="ltr">{mx.residualDF}</span>).
      </p>
    </div>
  {/if}

  <!-- Explicit Proportional Hazards Violation Banner (Cox PH) -->
  {#if surv?.cox?.schoenfeld?.violated}
    {@const violatedTerms = (surv.cox.schoenfeld.terms ?? []).filter(t => t.violated).map(t => shortColLabel(t.term))}
    <div class="alert-banner" role="alert" aria-label="Proportional hazards warning" data-selectable>
      <div class="alert-head">
        <AlertTriangle size={15} strokeWidth={1.85} aria-hidden="true" />
        <strong>Proportional hazards assumption warning (p &lt; 0.05)</strong>
      </div>
      <p>
        Schoenfeld rank-time test indicates non-proportional hazards
        {#if violatedTerms.length}
          for <bdi>{violatedTerms.join(', ')}</bdi>
        {/if}
        (global <span dir="ltr">χ² = {formatStat(surv.cox.schoenfeld.globalChiSquare, full)}</span>,
        <span dir="ltr">df = {surv.cox.schoenfeld.globalDF}</span>,
        <span dir="ltr">p = {formatPVal(surv.cox.schoenfeld.globalPValue, full)}</span>).
        Hazard ratios represent time-averaged effects over follow-up.
      </p>
    </div>
  {/if}

  <!-- General Statistical Warnings -->
  {#if allWarnings.length > 0}
    <div class="warnings-box" role="status" aria-label="Statistical notes and diagnostics">
      <div class="warnings-head">
        <AlertTriangle size={14} strokeWidth={1.75} aria-hidden="true" />
        <strong>Diagnostics &amp; notes</strong>
      </div>
      <ul>
        {#each allWarnings as message, i (i)}
          <li data-selectable>{message}</li>
        {/each}
      </ul>
    </div>
  {/if}

  <!-- ==================== 1A. PCA ==================== -->
  {#if mv?.task === 'pca' && mv.pca}
    {@const pca = mv.pca}
    <div class="kpi-strip" dir="ltr">
      <div class="kpi">
        <span class="kpi-label">Total variance</span>
        <span class="kpi-val">{formatStat(pca.totalVariance, full)}</span>
        <span class="kpi-sub">{mv.scale ? 'Correlation PCA' : 'Covariance PCA'}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">PC1 share</span>
        <span class="kpi-val">{formatPct(pca.components?.[0]?.varianceRatio, full)}</span>
        <span class="kpi-sub">λ₁ = {formatStat(pca.components?.[0]?.eigenvalue, full)}</span>
      </div>
      {#if (pca.components?.length ?? 0) >= 2}
        <div class="kpi">
          <span class="kpi-label">PC1 + PC2 cum.</span>
          <span class="kpi-val">{formatPct(pca.components?.[1]?.cumulativeVariance, full)}</span>
          <span class="kpi-sub">λ₂ = {formatStat(pca.components?.[1]?.eigenvalue, full)}</span>
        </div>
      {/if}
      <div class="kpi">
        <span class="kpi-label">Components</span>
        <span class="kpi-val">{pca.components?.length ?? 0} / {mv.features}</span>
        <span class="kpi-sub">{pca.tiedEigenvalues ? 'Tied eigenvalues' : 'Distinct spectrum'}</span>
      </div>
    </div>

    <div class="two-col">
      {#if pcaScree}
        <div class="card">
          <div class="card-head">
            <h3>Scree &amp; cumulative variance</h3>
            <div class="legend">
              <span class="legend-item">
                <svg width="12" height="10" aria-hidden="true"><rect x="1" y="1" width="10" height="8" rx="1.5" class="scree-bar" /></svg>
                Variance %
              </span>
              <span class="legend-item">
                <svg width="16" height="10" aria-hidden="true"><line x1="1" y1="5" x2="15" y2="5" class="cum-line" /></svg>
                Cumulative
              </span>
            </div>
          </div>
          <div class="svg-wrap" dir="ltr">
            <svg viewBox={`0 0 ${pcaScree.width} ${pcaScree.height}`} role="img" aria-label="PCA scree plot and cumulative explained variance">
              {#each pcaScree.yTicks as t (t.value)}
                <line x1={pcaScree.plot.left} y1={t.y} x2={pcaScree.plot.left + pcaScree.plot.width} y2={t.y} class="grid-line" />
                <text x={pcaScree.plot.left - 7} y={t.y + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
              {/each}
              <line x1={pcaScree.plot.left} y1={pcaScree.ref80Y} x2={pcaScree.plot.left + pcaScree.plot.width} y2={pcaScree.ref80Y} class="ref-line" />
              <text x={pcaScree.plot.left + pcaScree.plot.width - 2} y={pcaScree.ref80Y - 4} text-anchor="end" class="ref-label">80%</text>
              {#each pcaScree.bars as b (b.name)}
                <rect x={b.barX} y={b.barY} width={b.barWidth} height={b.barHeight} rx="2" class="scree-bar">
                  <title>{b.name}: {formatPct(b.varianceRatio, true)} (λ = {formatStat(b.eigenvalue, true)}, cum {formatPct(b.cumulativeVariance, true)})</title>
                </rect>
                {#if b.showLabel}
                  <text x={b.x} y={pcaScree.plot.top + pcaScree.plot.height + 15} text-anchor="middle" class="axis-tick">{b.name}</text>
                {/if}
              {/each}
              <path d={pcaScree.cumPath} class="cum-line" />
              {#each pcaScree.bars as b (b.name)}
                <circle cx={b.x} cy={b.cumY} r="3.2" class="cum-dot">
                  <title>{b.name} cumulative: {formatPct(b.cumulativeVariance, true)}</title>
                </circle>
              {/each}
              <line
                x1={pcaScree.plot.left}
                y1={pcaScree.plot.top + pcaScree.plot.height}
                x2={pcaScree.plot.left + pcaScree.plot.width}
                y2={pcaScree.plot.top + pcaScree.plot.height}
                class="axis-base"
              />
            </svg>
          </div>
        </div>
      {/if}

      {#if pcaBiplot}
        <div class="card">
          <div class="card-head">
            <h3>{pcaBiplot.hasPC2 ? 'PC1 × PC2 biplot' : 'PC1 score distribution'}</h3>
            {#if pca.biplotSampled}
              <span class="pill" dir="ltr">{pca.biplot?.length} of {pca.biplotTotal} pts</span>
            {/if}
          </div>
          <div class="svg-wrap" dir="ltr">
            <svg viewBox={`0 0 ${pcaBiplot.width} ${pcaBiplot.height}`} role="img" aria-label="PCA biplot with observation scores and feature loading arrows">
              <defs>
                <marker id="pca-arrow" viewBox="0 0 8 8" refX="6.5" refY="4" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                  <path d="M 0 1 L 7 4 L 0 7 z" class="arrow-head" />
                </marker>
              </defs>
              {#each pcaBiplot.xTicks as t, i (i)}
                <line x1={t.x} y1={pcaBiplot.plot.top} x2={t.x} y2={pcaBiplot.plot.top + pcaBiplot.plot.height} class="grid-line" />
                <text x={t.x} y={pcaBiplot.plot.top + pcaBiplot.plot.height + 14} text-anchor="middle" class="axis-tick">{t.label}</text>
              {/each}
              {#each pcaBiplot.yTicks as t, i (i)}
                <line x1={pcaBiplot.plot.left} y1={t.y} x2={pcaBiplot.plot.left + pcaBiplot.plot.width} y2={t.y} class="grid-line" />
                <text x={pcaBiplot.plot.left - 7} y={t.y + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
              {/each}
              <line x1={pcaBiplot.zeroX} y1={pcaBiplot.plot.top} x2={pcaBiplot.zeroX} y2={pcaBiplot.plot.top + pcaBiplot.plot.height} class="axis-zero" />
              <line x1={pcaBiplot.plot.left} y1={pcaBiplot.zeroY} x2={pcaBiplot.plot.left + pcaBiplot.plot.width} y2={pcaBiplot.zeroY} class="axis-zero" />
              {#each pcaBiplot.points as pt (pt.row)}
                <circle cx={pt.x} cy={pt.y} r="3" class="biplot-pt">
                  <title>Row {pt.row}: PC1 = {formatStat(pt.pc1, true)}{pcaBiplot.hasPC2 ? `, PC2 = ${formatStat(pt.pc2, true)}` : ''}</title>
                </circle>
              {/each}
              {#each pcaBiplot.arrows as a (a.feature)}
                <line x1={pcaBiplot.zeroX} y1={pcaBiplot.zeroY} x2={a.x2} y2={a.y2} class="loading-arrow" marker-end="url(#pca-arrow)">
                  <title>{a.feature}: PC1 loading {formatStat(a.load1, true)}, PC2 loading {formatStat(a.load2, true)}</title>
                </line>
                <text x={a.labelX} y={a.labelY} text-anchor={a.anchor} class="loading-label" unicode-bidi="plaintext">
                  <tspan unicode-bidi="isolate">{shorten(a.feature, 16)}</tspan>
                </text>
              {/each}
              <text x={pcaBiplot.plot.left + pcaBiplot.plot.width / 2} y={pcaBiplot.height - 6} text-anchor="middle" class="axis-caption">{pcaBiplot.pc1Label}</text>
              {#if pcaBiplot.hasPC2}
                <text
                  x="13"
                  y={pcaBiplot.plot.top + pcaBiplot.plot.height / 2}
                  text-anchor="middle"
                  transform={`rotate(-90 13 ${pcaBiplot.plot.top + pcaBiplot.plot.height / 2})`}
                  class="axis-caption"
                >{pcaBiplot.pc2Label}</text>
              {/if}
            </svg>
          </div>
        </div>
      {/if}
    </div>

    <div class="card">
      <div class="card-head">
        <h3>Variance explained</h3>
        {#if rows.length > 0}
          <Button variant="ghost" size="sm" onclick={() => drillTo(0)}>Inspect source rows</Button>
        {/if}
      </div>
      <div class="scroll compact" data-selectable>
        <table aria-label="PCA variance explained">
          <thead>
            <tr>
              <th scope="col">Component</th>
              <th scope="col" class="num">Eigenvalue</th>
              <th scope="col" class="num">Std Dev</th>
              <th scope="col" class="num">Variance %</th>
              <th scope="col" class="num">Cumulative %</th>
              <th scope="col" class="num">Score range</th>
            </tr>
          </thead>
          <tbody>
            {#each pca.components ?? [] as comp (comp.name)}
              <tr>
                <th scope="row" dir="ltr">{comp.name}</th>
                <td dir="ltr" class="num">{formatStat(comp.eigenvalue, full)}</td>
                <td dir="ltr" class="num">{formatStat(comp.stdDev, full)}</td>
                <td dir="ltr" class="num">{formatPct(comp.varianceRatio, full)}</td>
                <td dir="ltr" class="num">{formatPct(comp.cumulativeVariance, full)}</td>
                <td dir="ltr" class="num">{formatInterval(comp.scoreMin, comp.scoreMax, full)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    <div class="card">
      <h3>Feature loadings</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="PCA feature loadings">
          <thead>
            <tr>
              <th scope="col">Feature</th>
              <th scope="col" class="num">Mean</th>
              <th scope="col" class="num">SD</th>
              {#each pca.components ?? [] as comp (comp.name)}
                <th scope="col" class="num" dir="ltr">{comp.name}</th>
              {/each}
            </tr>
          </thead>
          <tbody>
            {#each mv.featureNames ?? [] as feat, fi (feat)}
              <tr>
                <th scope="row"><bdi>{colLabel(feat)}</bdi></th>
                <td dir="ltr" class="num">{formatStat(pca.featureMeans?.[fi], full)}</td>
                <td dir="ltr" class="num">{formatStat(pca.featureStdDevs?.[fi], full)}</td>
                {#each pca.components ?? [] as comp (comp.name)}
                  {@const lv = comp.loadings?.[fi]}
                  <td dir="ltr" class="num" class:accent-num={lv != null && Math.abs(lv) >= 0.45}>{formatStat(lv, full)}</td>
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

  <!-- ==================== 1B & 1C. K-MEANS / HCLUST ==================== -->
  {:else if (mv?.task === 'kmeans' || mv?.task === 'hclust') && mv.cluster}
    {@const cl = mv.cluster}
    {@const varExplained = cl.totalSS > 0 ? cl.betweenSS / cl.totalSS : 0}
    <div class="kpi-strip" dir="ltr">
      <div class="kpi">
        <span class="kpi-label">Clusters</span>
        <span class="kpi-val">{cl.clusters?.length ?? 0}</span>
        <span class="kpi-sub">{mv.task === 'kmeans' ? `Best restart #${cl.bestRestart ?? 1} · ${cl.iterations ?? 0} iters` : `${clusterLinkages[(mv.linkage || 'average') as keyof typeof clusterLinkages] ?? mv.linkage}`}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Silhouette</span>
        <span class="kpi-val">{formatStat(cl.silhouette, full)}</span>
        <span class="kpi-sub">{cl.silhouetteSampled ? `Sampled (${cl.silhouetteSampleSize})` : 'Exact'}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Between / Total SS</span>
        <span class="kpi-val">{formatPct(varExplained, full)}</span>
        <span class="kpi-sub">BSS {formatStat(cl.betweenSS, full)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Total WCSS</span>
        <span class="kpi-val">{formatStat(cl.totalWithinSS, full)}</span>
        <span class="kpi-sub">TSS {formatStat(cl.totalSS, full)}</span>
      </div>
    </div>

    <div class:two-col={!!dendrogram}>
      {#if clusterBars}
        <div class="card">
          <div class="card-head">
            <h3>Cluster sizes &amp; within-cluster SS</h3>
            <div class="legend">
              <span class="legend-item">
                <svg width="12" height="8" aria-hidden="true"><rect x="0" y="1" width="12" height="6" rx="1.5" class="size-bar" /></svg>
                Size
              </span>
              <span class="legend-item">
                <svg width="12" height="8" aria-hidden="true"><rect x="0" y="1" width="12" height="6" rx="1.5" class="wcss-bar" /></svg>
                WCSS
              </span>
            </div>
          </div>
          <div class="svg-wrap" dir="ltr">
            <svg viewBox={`0 0 ${clusterBars.width} ${clusterBars.height}`} role="img" aria-label="Cluster size and within-cluster sum of squares">
              {#each clusterBars.rows as r (r.cluster)}
                <text x={clusterBars.plot.left - 8} y={r.y + 3} text-anchor="end" class="row-label">{r.label}</text>
                <rect x={clusterBars.plot.left} y={r.y - 9} width={r.sizeBarWidth} height="7" rx="2" class="size-bar">
                  <title>{r.label}: {r.size} observations ({formatPct(r.share)})</title>
                </rect>
                <rect x={clusterBars.plot.left} y={r.y + 1} width={r.wcssBarWidth} height="7" rx="2" class="wcss-bar">
                  <title>{r.label}: WCSS {formatStat(r.withinSS, true)} ({formatPct(r.wcssShare)})</title>
                </rect>
                <text x={clusterBars.plot.left + clusterBars.plot.width + 8} y={r.y + 3} text-anchor="start" class="axis-tick">
                  n={r.size}{r.silhouette != null ? ` · s=${r.silhouette.toFixed(2)}` : ''}
                </text>
              {/each}
            </svg>
          </div>
        </div>
      {/if}

      {#if dendrogram}
        <div class="card">
          <div class="card-head">
            <h3>{dendrogram.mode === 'tree' ? 'Agglomerative dendrogram' : 'Merge-height schedule (top 32)'}</h3>
            {#if dendrogram.cutHeight != null}
              <span class="pill" dir="ltr">Cut h = {formatStat(dendrogram.cutHeight, full)}</span>
            {/if}
          </div>
          <div class="svg-wrap" dir="ltr">
            <svg viewBox={`0 0 ${dendrogram.width} ${dendrogram.height}`} role="img" aria-label="Hierarchical clustering dendrogram and cut threshold">
              {#each dendrogram.yTicks as t, i (i)}
                <line x1={dendrogram.plot.left} y1={t.y} x2={dendrogram.plot.left + dendrogram.plot.width} y2={t.y} class="grid-line" />
                <text x={dendrogram.plot.left - 7} y={t.y + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
              {/each}
              {#if dendrogram.mode === 'tree'}
                {#each dendrogram.segments as seg, i (i)}
                  <line
                    x1={seg.x1}
                    y1={seg.y1}
                    x2={seg.x2}
                    y2={seg.y2}
                    class={seg.colorIndex >= 0 ? `dendro-branch strata-${seg.colorIndex % 8}` : 'dendro-trunk'}
                  />
                {/each}
              {:else}
                <path d={dendrogram.heightPath} class="cum-line" />
                {#each dendrogram.heights as pt (pt.step)}
                  <circle cx={pt.x} cy={pt.y} r="3" class={pt.aboveCut ? 'dot-warn' : 'cum-dot'}>
                    <title>Step {pt.step}: merge height {formatStat(pt.height, true)}</title>
                  </circle>
                {/each}
              {/if}
              {#if dendrogram.cutY != null}
                <line x1={dendrogram.plot.left} y1={dendrogram.cutY} x2={dendrogram.plot.left + dendrogram.plot.width} y2={dendrogram.cutY} class="null-line" />
                <text x={dendrogram.plot.left + dendrogram.plot.width - 2} y={dendrogram.cutY - 4} text-anchor="end" class="null-label">
                  k = {cl.clusters?.length} cut
                </text>
              {/if}
              <line
                x1={dendrogram.plot.left}
                y1={dendrogram.plot.top + dendrogram.plot.height}
                x2={dendrogram.plot.left + dendrogram.plot.width}
                y2={dendrogram.plot.top + dendrogram.plot.height}
                class="axis-base"
              />
              <text x={dendrogram.plot.left + dendrogram.plot.width / 2} y={dendrogram.height - 6} text-anchor="middle" class="axis-caption">
                {dendrogram.mode === 'tree' ? `${dendrogram.leafCount} observations` : `Final ${dendrogram.heights.length} merges of ${dendrogram.leafCount} observations`}
              </text>
            </svg>
          </div>
        </div>
      {/if}
    </div>

    <div class="card">
      <h3>Cluster profiles &amp; centroids (original units)</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="Cluster summary table">
          <thead>
            <tr>
              <th scope="col">Cluster</th>
              <th scope="col" class="num">Size</th>
              <th scope="col" class="num">Within SS</th>
              <th scope="col" class="num">Silhouette</th>
              {#each mv.featureNames ?? [] as feat (feat)}
                <th scope="col" class="num"><bdi>{shortColLabel(feat)}</bdi></th>
              {/each}
              <th scope="col" class="num">Rows</th>
            </tr>
          </thead>
          <tbody>
            {#each cl.clusters ?? [] as c, i (c.cluster)}
              <tr>
                <th scope="row" dir="ltr">Cluster {c.cluster}</th>
                <td dir="ltr" class="num">{c.size}</td>
                <td dir="ltr" class="num">{formatStat(c.withinSS, full)}</td>
                <td dir="ltr" class="num">{formatStat(c.meanSilhouette, full)}</td>
                {#each mv.featureNames ?? [] as _, fi (fi)}
                  <td dir="ltr" class="num">{formatStat(c.centroidRaw?.[fi] ?? c.centroid?.[fi], full)}</td>
                {/each}
                <td dir="ltr" class="num">
                  {#if c.size > 0 && rows[i]}
                    <Button variant="ghost" size="sm" class="drill-btn" aria-label={`Inspect ${c.size} rows in cluster ${c.cluster}`} onclick={() => drillTo(i)}>{c.size}</Button>
                  {:else}
                    0
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

  <!-- ==================== 1D. BINARY CLASSIFICATION ==================== -->
  {:else if mv?.task === 'classify' && mv.classify}
    {@const cls = mv.classify}
    {@const cm = cls.confusion}
    <div class="kpi-strip" dir="ltr">
      <div class="kpi">
        <span class="kpi-label">ROC AUC</span>
        <span class="kpi-val">{formatStat(cls.rocAUC, full)}</span>
        <span class="kpi-sub">Held-out OOF</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Avg Precision (AP)</span>
        <span class="kpi-val">{formatStat(cls.averagePrecision, full)}</span>
        <span class="kpi-sub">Prev {formatPct(cls.prevalence, full)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Accuracy / F1</span>
        <span class="kpi-val">{formatPct(cm.accuracy, full)} / {formatStat(cm.f1, full)}</span>
        <span class="kpi-sub">Threshold {cm.threshold}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Brier / Log-Loss</span>
        <span class="kpi-val">{formatStat(cls.brierScore, full)} / {formatStat(cls.logLoss, full)}</span>
        <span class="kpi-sub">Calibration error</span>
      </div>
    </div>

    {#if clsCurves && (clsCurves.roc || clsCurves.pr || clsCurves.calibration)}
      <div class="three-col">
        {#if clsCurves.roc}
          {@const roc = clsCurves.roc}
          <div class="card">
            <div class="card-head">
              <h3>ROC curve</h3>
              <span class="pill" dir="ltr">AUC {formatStat(cls.rocAUC, full, 3)}</span>
            </div>
            <div class="svg-wrap" dir="ltr">
              <svg viewBox={`0 0 ${roc.width} ${roc.height}`} role="img" aria-label={`ROC curve with AUC ${formatStat(cls.rocAUC)}`}>
                {#each roc.ticks as t, i (i)}
                  <line x1={t.pos} y1={roc.plot.top} x2={t.pos} y2={roc.plot.top + roc.plot.height} class="grid-line" />
                  <text x={t.pos} y={roc.plot.top + roc.plot.height + 14} text-anchor="middle" class="axis-tick">{t.label}</text>
                {/each}
                {#each roc.yTicks as t, i (i)}
                  <line x1={roc.plot.left} y1={t.pos} x2={roc.plot.left + roc.plot.width} y2={t.pos} class="grid-line" />
                  <text x={roc.plot.left - 6} y={t.pos + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
                {/each}
                <path d={roc.areaPath} class="curve-area" />
                <path d={roc.baselinePath} class="ref-line" />
                <path d={roc.linePath} class="curve-line" />
                <text x={roc.plot.left + roc.plot.width / 2} y={roc.height - 5} text-anchor="middle" class="axis-caption">False Positive Rate</text>
                <text x="11" y={roc.plot.top + roc.plot.height / 2} text-anchor="middle" transform={`rotate(-90 11 ${roc.plot.top + roc.plot.height / 2})`} class="axis-caption">True Positive Rate</text>
              </svg>
            </div>
          </div>
        {/if}

        {#if clsCurves.pr}
          {@const pr = clsCurves.pr}
          <div class="card">
            <div class="card-head">
              <h3>Precision–Recall</h3>
              <span class="pill" dir="ltr">AP {formatStat(cls.averagePrecision, full, 3)}</span>
            </div>
            <div class="svg-wrap" dir="ltr">
              <svg viewBox={`0 0 ${pr.width} ${pr.height}`} role="img" aria-label={`Precision-Recall curve with Average Precision ${formatStat(cls.averagePrecision)}`}>
                {#each pr.ticks as t, i (i)}
                  <line x1={t.pos} y1={pr.plot.top} x2={t.pos} y2={pr.plot.top + pr.plot.height} class="grid-line" />
                  <text x={t.pos} y={pr.plot.top + pr.plot.height + 14} text-anchor="middle" class="axis-tick">{t.label}</text>
                {/each}
                {#each pr.yTicks as t, i (i)}
                  <line x1={pr.plot.left} y1={t.pos} x2={pr.plot.left + pr.plot.width} y2={t.pos} class="grid-line" />
                  <text x={pr.plot.left - 6} y={t.pos + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
                {/each}
                <path d={pr.areaPath} class="curve-area alt" />
                <path d={pr.baselinePath} class="ref-line" />
                <path d={pr.linePath} class="curve-line alt" />
                <text x={pr.plot.left + pr.plot.width / 2} y={pr.height - 5} text-anchor="middle" class="axis-caption">Recall</text>
                <text x="11" y={pr.plot.top + pr.plot.height / 2} text-anchor="middle" transform={`rotate(-90 11 ${pr.plot.top + pr.plot.height / 2})`} class="axis-caption">Precision</text>
              </svg>
            </div>
          </div>
        {/if}

        {#if clsCurves.calibration}
          {@const cal = clsCurves.calibration}
          <div class="card">
            <div class="card-head">
              <h3>Calibration</h3>
              <span class="pill" dir="ltr">Brier {formatStat(cls.brierScore, full, 3)}</span>
            </div>
            <div class="svg-wrap" dir="ltr">
              <svg viewBox={`0 0 ${cal.width} ${cal.height}`} role="img" aria-label="Calibration reliability curve across 10 probability bins">
                {#each cal.ticks as t, i (i)}
                  <line x1={t.pos} y1={cal.plot.top} x2={t.pos} y2={cal.plot.top + cal.plot.height} class="grid-line" />
                  <text x={t.pos} y={cal.plot.top + cal.plot.height + 14} text-anchor="middle" class="axis-tick">{t.label}</text>
                {/each}
                {#each cal.yTicks as t, i (i)}
                  <line x1={cal.plot.left} y1={t.pos} x2={cal.plot.left + cal.plot.width} y2={t.pos} class="grid-line" />
                  <text x={cal.plot.left - 6} y={t.pos + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
                {/each}
                <path d={cal.diagPath} class="ref-line" />
                <path d={cal.linePath} class="curve-line" />
                {#each cal.points as pt, i (i)}
                  <circle cx={pt.x} cy={pt.y} r={pt.r} class="cum-dot">
                    <title>Bin {pt.binLabel} (n={pt.count}): predicted {formatPct(pt.meanPredicted, true)}, observed {formatPct(pt.observedRate, true)}</title>
                  </circle>
                {/each}
                <text x={cal.plot.left + cal.plot.width / 2} y={cal.height - 5} text-anchor="middle" class="axis-caption">Mean predicted prob.</text>
                <text x="11" y={cal.plot.top + cal.plot.height / 2} text-anchor="middle" transform={`rotate(-90 11 ${cal.plot.top + cal.plot.height / 2})`} class="axis-caption">Observed rate</text>
              </svg>
            </div>
          </div>
        {/if}
      </div>
    {/if}

    <div class="card">
      <div class="card-head">
        <h3>Confusion matrix (threshold {cm.threshold})</h3>
        {#if rows[0]}
          <Button variant="ghost" size="sm" onclick={() => drillTo(0)}>Inspect all rows</Button>
        {/if}
      </div>
      <div class="cm-grid" data-selectable>
        <div class="cm-corner">Actual \ Pred</div>
        <div class="cm-head">Pred <bdi>{cls.positiveLabel}</bdi></div>
        <div class="cm-head">Pred <bdi>{cls.negativeLabel}</bdi></div>
        <div class="cm-head">Actual <bdi>{cls.positiveLabel}</bdi></div>
        <div class="cm-cell good" dir="ltr"><strong>{cm.tp}</strong><span>TP</span></div>
        <div class="cm-cell bad" dir="ltr"><strong>{cm.fn}</strong><span>FN</span></div>
        <div class="cm-head">Actual <bdi>{cls.negativeLabel}</bdi></div>
        <div class="cm-cell bad" dir="ltr"><strong>{cm.fp}</strong><span>FP</span></div>
        <div class="cm-cell good" dir="ltr"><strong>{cm.tn}</strong><span>TN</span></div>
      </div>
      <div class="cm-metrics" dir="ltr">
        <span>Precision <strong>{formatPct(cm.precision, full)}</strong></span>
        <span>Recall <strong>{formatPct(cm.recall, full)}</strong></span>
        <span>Specificity <strong>{formatPct(cm.specificity, full)}</strong></span>
        <span>F1 <strong>{formatStat(cm.f1, full)}</strong></span>
      </div>
    </div>

    <div class="card">
      <h3>Cross-validation folds</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="Cross-validation fold metrics">
          <thead>
            <tr>
              <th scope="col">Fold</th>
              <th scope="col" class="num">Train</th>
              <th scope="col" class="num">Test</th>
              {#if cls.groupFold}<th scope="col" class="num">Groups</th>{/if}
              <th scope="col" class="num">Accuracy</th>
              <th scope="col" class="num">ROC AUC</th>
              <th scope="col" class="num">Brier</th>
              <th scope="col" class="num">Log-Loss</th>
              <th scope="col" class="num">Rows</th>
            </tr>
          </thead>
          <tbody>
            {#each cls.foldResults ?? [] as fm, fi (fm.fold)}
              {@const foldRowIdx = 7 + fi}
              <tr>
                <th scope="row" dir="ltr" class="nowrap">Fold {fm.fold}</th>
                <td dir="ltr" class="num">{fm.trainCount}</td>
                <td dir="ltr" class="num">{fm.testCount}</td>
                {#if cls.groupFold}<td dir="ltr" class="num">{fm.groupCount ?? 0}</td>{/if}
                <td dir="ltr" class="num">{formatPct(fm.accuracy, full)}</td>
                <td dir="ltr" class="num">{formatStat(fm.rocAUC, full)}</td>
                <td dir="ltr" class="num">{formatStat(fm.brierScore, full)}</td>
                <td dir="ltr" class="num">{formatStat(fm.logLoss, full)}</td>
                <td dir="ltr" class="num">
                  {#if rows[foldRowIdx] && fm.testCount > 0}
                    <Button variant="ghost" size="sm" class="drill-btn" aria-label={`Inspect ${fm.testCount} held-out rows in fold ${fm.fold}`} onclick={() => drillTo(foldRowIdx)}>{fm.testCount}</Button>
                  {:else}
                    {fm.testCount}
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

  <!-- ==================== 2A. KAPLAN-MEIER ==================== -->
  {:else if surv?.task === 'kaplan_meier' && kmScene}
    <div class="card">
      <div class="card-head">
        <h3>Kaplan–Meier survival curves ({ciPct}% log-log bands)</h3>
        <div class="legend" aria-label="Strata legend">
          {#each kmScene.curves as c (c.stratum)}
            <span class="legend-item">
              <svg width="16" height="10" aria-hidden="true">
                <line x1="1" y1="5" x2="15" y2="5" class={`km-line strata-${c.colorIndex}`} />
              </svg>
              <bdi>{c.stratum}</bdi>
              <span class="legend-sub" dir="ltr">(n={c.observations})</span>
            </span>
          {/each}
          <span class="legend-item">
            <svg width="12" height="12" aria-hidden="true">
              <line x1="6" y1="2" x2="6" y2="10" class="censor-legend" />
              <line x1="3" y1="6" x2="9" y2="6" class="censor-legend" />
            </svg>
            Censored
          </span>
        </div>
      </div>

      <div class="svg-wrap" dir="ltr">
        <svg viewBox={`0 0 ${kmScene.width} ${kmScene.height}`} role="img" aria-label={`Kaplan-Meier survival curves for ${kmScene.curves.length} strata`}>
          {#each kmScene.yTicks as t, i (i)}
            <line x1={kmScene.plot.left} y1={t.y} x2={kmScene.plot.left + kmScene.plot.width} y2={t.y} class="grid-line" />
            <text x={kmScene.plot.left - 7} y={t.y + 3.5} text-anchor="end" class="axis-tick">{t.label}</text>
          {/each}
          {#each kmScene.xTicks as t, i (i)}
            <line x1={t.x} y1={kmScene.plot.top} x2={t.x} y2={kmScene.plot.top + kmScene.plot.height} class="grid-line" />
            <text x={t.x} y={kmScene.plot.top + kmScene.plot.height + 15} text-anchor="middle" class="axis-tick">{t.label}</text>
          {/each}

          <!-- Median survival 0.50 reference line -->
          <line x1={kmScene.plot.left} y1={kmScene.medianY} x2={kmScene.plot.left + kmScene.plot.width} y2={kmScene.medianY} class="ref-line" />
          <text x={kmScene.plot.left + kmScene.plot.width - 2} y={kmScene.medianY - 4} text-anchor="end" class="ref-label">Median (0.50)</text>

          <!-- Shaded 95% log-log confidence bands -->
          {#each kmScene.curves as c (c.stratum)}
            {#if c.bandPath}
              <path d={c.bandPath} class={`km-band strata-${c.colorIndex}`} />
            {/if}
          {/each}

          <!-- Step curves & median drop guides -->
          {#each kmScene.curves as c (c.stratum)}
            {#if c.medianX != null}
              <line x1={c.medianX} y1={kmScene.medianY} x2={c.medianX} y2={kmScene.plot.top + kmScene.plot.height} class={`km-median-drop strata-${c.colorIndex}`} />
            {/if}
            <path d={c.stepPath} class={`km-line strata-${c.colorIndex}`} />
            {#each c.censors as cm, ci (ci)}
              <g class={`km-censor strata-${c.colorIndex}`}>
                <line x1={cm.x} y1={cm.y - 4.5} x2={cm.x} y2={cm.y + 4.5} />
                <line x1={cm.x - 3} y1={cm.y} x2={cm.x + 3} y2={cm.y} />
                <title>{c.stratum} · Censored at t = {formatStat(cm.time, true)} (n={cm.count}, S={formatStat(cm.survival, true)})</title>
              </g>
            {/each}
          {/each}

          <line
            x1={kmScene.plot.left}
            y1={kmScene.plot.top + kmScene.plot.height}
            x2={kmScene.plot.left + kmScene.plot.width}
            y2={kmScene.plot.top + kmScene.plot.height}
            class="axis-base"
          />
          <text x={kmScene.plot.left + kmScene.plot.width / 2} y={kmScene.height - 6} text-anchor="middle" class="axis-caption">
            Time ({shortColLabel(surv.timeField)})
          </text>
          <text x="13" y={kmScene.plot.top + kmScene.plot.height / 2} text-anchor="middle" transform={`rotate(-90 13 ${kmScene.plot.top + kmScene.plot.height / 2})`} class="axis-caption">
            Survival probability S(t)
          </text>
        </svg>
      </div>
    </div>

    <!-- Log-Rank Test Card -->
    {#if surv.logRank}
      {@const lr = surv.logRank}
      <div class="card">
        <div class="card-head">
          <h3>Mantel–Haenszel log-rank test</h3>
          <span class={lr.pValue < surv.alpha ? 'pill accent' : 'pill'} dir="ltr">
            χ² = {formatStat(lr.chiSquare, full)} · df = {lr.df} · p = {formatPVal(lr.pValue, full)} · ln(p) = {formatLogPVal(lr.logP, full)}
          </span>
        </div>
        <div class="scroll compact" data-selectable>
          <table aria-label="Log-rank observed and expected events">
            <thead>
              <tr>
                <th scope="col">Stratum</th>
                <th scope="col" class="num">Observed events</th>
                <th scope="col" class="num">Expected events</th>
                <th scope="col" class="num">O − E</th>
              </tr>
            </thead>
            <tbody>
              {#each surv.strata ?? [] as st (st.stratum)}
                {@const obs = lr.observed?.[st.stratum] ?? st.events}
                {@const exp = lr.expected?.[st.stratum] ?? 0}
                <tr>
                  <th scope="row"><bdi>{st.stratum}</bdi></th>
                  <td dir="ltr" class="num">{formatStat(obs, full)}</td>
                  <td dir="ltr" class="num">{formatStat(exp, full)}</td>
                  <td dir="ltr" class="num">{formatStat(obs - exp, full)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}

    <!-- Strata Summary Table -->
    <div class="card">
      <h3>Strata median survival</h3>
      <div class="scroll compact" data-selectable>
        <table aria-label="Kaplan-Meier strata summary">
          <thead>
            <tr>
              <th scope="col">Stratum</th>
              <th scope="col" class="num">Obs</th>
              <th scope="col" class="num">Events</th>
              <th scope="col" class="num">Censored</th>
              <th scope="col" class="num">Median</th>
              <th scope="col" class="num">{ciPct}% CI</th>
              <th scope="col" class="num">Rows</th>
            </tr>
          </thead>
          <tbody>
            {#each surv.strata ?? [] as st, i (st.stratum)}
              <tr>
                <th scope="row"><bdi>{st.stratum}</bdi></th>
                <td dir="ltr" class="num">{st.observations}</td>
                <td dir="ltr" class="num">{st.events}</td>
                <td dir="ltr" class="num">{st.censored}</td>
                <td dir="ltr" class="num">{st.median != null ? formatStat(st.median, full) : statusLabel('notReached')}</td>
                <td dir="ltr" class="num">{st.median != null ? formatInterval(st.medianLower, st.medianUpper, full) : '—'}</td>
                <td dir="ltr" class="num">
                  {#if rows[i] && st.observations > 0}
                    <Button variant="ghost" size="sm" class="drill-btn" aria-label={`Inspect ${st.observations} rows for stratum ${st.stratum}`} onclick={() => drillTo(i)}>{st.observations}</Button>
                  {:else}
                    {st.observations}
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    <!-- Risk Table -->
    {#if activeStratum}
      <div class="card">
        <div class="card-head">
          <h3>Risk table</h3>
          {#if (surv.strata?.length ?? 0) > 1}
            <div class="stratum-tabs" role="tablist" aria-label="Risk table stratum">
              {#each surv.strata ?? [] as st, idx (st.stratum)}
                <Button
                  role="tab" variant="ghost" size="sm" class="tab-btn"
                  aria-selected={activeStratumIdx === idx}
                  onclick={() => { selectedStratum = idx }}
                ><bdi>{st.stratum}</bdi></Button>
              {/each}
            </div>
          {/if}
        </div>
        {#if activeStratum.riskTableSampled}
          <p class="disclosure">Showing {activeStratum.riskTable?.length ?? 0} of {activeStratum.riskTableTotal} distinct time points.</p>
        {/if}
        <div class="scroll compact" data-selectable>
          <table aria-label="Survival risk table">
            <thead>
              <tr>
                <th scope="col" class="num">Time</th>
                <th scope="col" class="num">At risk</th>
                <th scope="col" class="num">Events</th>
                <th scope="col" class="num">Censored</th>
                <th scope="col" class="num">S(t)</th>
                <th scope="col" class="num">SE</th>
                <th scope="col" class="num">{ciPct}% CI</th>
              </tr>
            </thead>
            <tbody>
              {#each activeStratum.riskTable ?? [] as r, idx (idx)}
                <tr>
                  <td dir="ltr" class="num">{formatStat(r.time, full)}</td>
                  <td dir="ltr" class="num">{r.atRisk}</td>
                  <td dir="ltr" class="num">{r.events}</td>
                  <td dir="ltr" class="num">{r.censored}</td>
                  <td dir="ltr" class="num">{formatStat(r.survival, full)}</td>
                  <td dir="ltr" class="num">{formatStat(r.se, full)}</td>
                  <td dir="ltr" class="num">{formatInterval(r.ciLower, r.ciUpper, full)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}

  <!-- ==================== 2B. COX PROPORTIONAL HAZARDS ==================== -->
  {:else if surv?.task === 'cox' && surv.cox}
    {@const cox = surv.cox}
    <div class="kpi-strip" dir="ltr">
      <div class="kpi">
        <span class="kpi-label">Harrell’s C</span>
        <span class="kpi-val">{formatStat(cox.concordance, full)}</span>
        <span class="kpi-sub">Concordance index</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">LR test</span>
        <span class="kpi-val">χ² = {formatStat(cox.lrStat, full)}</span>
        <span class="kpi-sub">df = {cox.lrDF} · p = {formatPVal(cox.lrPValue, full)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Partial log-lik</span>
        <span class="kpi-val">{formatStat(cox.logLik, full)}</span>
        <span class="kpi-sub">Null {formatStat(cox.nullLogLik, full)}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Schoenfeld PH</span>
        <span class="kpi-val" class:warn-text={!!cox.schoenfeld?.violated}>
          {cox.schoenfeld ? (cox.schoenfeld.violated ? 'Violated' : 'OK') : 'Skipped'}
        </span>
        <span class="kpi-sub">{cox.schoenfeld ? `Global p = ${formatPVal(cox.schoenfeld.globalPValue, full)}` : 'Fewer than 3 events'}</span>
      </div>
    </div>

    {#if coxForest}
      <div class="card">
        <div class="card-head">
          <h3>Hazard Ratio forest plot ({coxForest.confidenceLabel})</h3>
          <div class="legend">
            <span class="legend-item">
              <svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4" class="dot-sig" /></svg>
              p &lt; α
            </span>
            <span class="legend-item">
              <svg width="12" height="12" aria-hidden="true"><circle cx="6" cy="6" r="4" class="dot-ns" /></svg>
              p ≥ α
            </span>
            <span class="legend-item">
              <svg width="14" height="12" aria-hidden="true"><line x1="7" y1="1" x2="7" y2="11" class="null-line" /></svg>
              HR = 1
            </span>
          </div>
        </div>
        <div class="svg-wrap" dir="ltr">
          <svg viewBox={`0 0 ${coxForest.width} ${coxForest.height}`} role="img" aria-label="Cox proportional hazards ratio forest plot">
            {#each coxForest.ticks as t, i (i)}
              <line x1={t.x} y1={coxForest.plot.top} x2={t.x} y2={coxForest.plot.top + coxForest.plot.height} class="grid-line" />
              <text x={t.x} y={coxForest.plot.top + coxForest.plot.height + 15} text-anchor="middle" class="axis-tick">{t.label}</text>
            {/each}
            <line x1={coxForest.nullX} y1={coxForest.plot.top - 5} x2={coxForest.nullX} y2={coxForest.plot.top + coxForest.plot.height + 2} class="null-line" />
            <text x={coxForest.nullX} y={coxForest.plot.top - 9} text-anchor="middle" class="null-label">HR = 1</text>
            <line
              x1={coxForest.plot.left}
              y1={coxForest.plot.top + coxForest.plot.height}
              x2={coxForest.plot.left + coxForest.plot.width}
              y2={coxForest.plot.top + coxForest.plot.height}
              class="axis-base"
            />
            {#each coxForest.rows as r (r.term)}
              <text x={coxForest.plot.left - 10} y={r.y + 4} text-anchor="end" class="row-label" unicode-bidi="plaintext">
                <tspan unicode-bidi="isolate">{shorten(shortColLabel(r.term), 20)}</tspan>
                <title>{colLabel(r.term)}</title>
              </text>
              <line x1={r.xLower} y1={r.y} x2={r.xUpper} y2={r.y} class={r.significant ? 'whisker sig' : 'whisker'} />
              <line x1={r.xLower} y1={r.y - 5} x2={r.xLower} y2={r.y + 5} class={r.significant ? 'whisker sig' : 'whisker'} />
              <line x1={r.xUpper} y1={r.y - 5} x2={r.xUpper} y2={r.y + 5} class={r.significant ? 'whisker sig' : 'whisker'} />
              <circle cx={r.xHR} cy={r.y} r="4.5" class={r.significant ? 'dot-sig' : 'dot-ns'}>
                <title>{colLabel(r.term)}: HR = {formatStat(r.hazardRatio, true)}, {coxForest.confidenceLabel} [{formatStat(r.hrLower, true)}, {formatStat(r.hrUpper, true)}], p = {formatPVal(r.pValue, true)}</title>
              </circle>
              <text x={coxForest.plot.left + coxForest.plot.width + 10} y={r.y + 4} text-anchor="start" class="axis-tick">{r.summaryText}</text>
            {/each}
            <text x={coxForest.plot.left + coxForest.plot.width / 2} y={coxForest.height - 6} text-anchor="middle" class="axis-caption">
              Hazard Ratio (log scale)
            </text>
          </svg>
        </div>
      </div>
    {/if}

    <div class="card">
      <div class="card-head">
        <h3>Covariate estimates</h3>
        {#if rows[0]}
          <Button variant="ghost" size="sm" onclick={() => drillTo(0)}>Inspect source rows</Button>
        {/if}
      </div>
      <div class="scroll compact" data-selectable>
        <table aria-label="Cox proportional hazards estimates">
          <thead>
            <tr>
              <th scope="col">Covariate</th>
              <th scope="col" class="num">Coef (β)</th>
              <th scope="col" class="num">HR</th>
              <th scope="col" class="num">SE</th>
              <th scope="col" class="num">Wald z</th>
              <th scope="col" class="num">p-value</th>
              <th scope="col" class="num">ln(p)</th>
              <th scope="col" class="num">{ciPct}% HR CI</th>
            </tr>
          </thead>
          <tbody>
            {#each cox.terms ?? [] as t (t.term)}
              <tr>
                <th scope="row"><bdi>{colLabel(t.term)}</bdi></th>
                <td dir="ltr" class="num">{formatStat(t.coef, full)}</td>
                <td dir="ltr" class="num">{formatStat(t.hazardRatio, full)}</td>
                <td dir="ltr" class="num">{formatStat(t.se, full)}</td>
                <td dir="ltr" class="num">{formatStat(t.waldZ, full)}</td>
                <td dir="ltr" class="num" class:accent-num={t.pValue < surv.alpha}>{formatPVal(t.pValue, full)}</td>
                <td dir="ltr" class="num">{formatLogPVal(t.logP, full)}</td>
                <td dir="ltr" class="num">{formatInterval(t.hrLower, t.hrUpper, full)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    {#if cox.schoenfeld}
      {@const sch = cox.schoenfeld}
      <div class="card">
        <div class="card-head">
          <h3>Schoenfeld proportional-hazards diagnostic</h3>
          <span class="pill">Transform: {sch.transform}</span>
        </div>
        <div class="scroll compact" data-selectable>
          <table aria-label="Schoenfeld proportional hazards test">
            <thead>
              <tr>
                <th scope="col">Term</th>
                <th scope="col" class="num">ρ</th>
                <th scope="col" class="num">χ²</th>
                <th scope="col" class="num">df</th>
                <th scope="col" class="num">p-value</th>
                <th scope="col" class="num">ln(p)</th>
                <th scope="col">PH check</th>
              </tr>
            </thead>
            <tbody>
              {#each sch.terms ?? [] as st (st.term)}
                <tr class:warn-row={!!st.violated}>
                  <th scope="row"><bdi>{colLabel(st.term)}</bdi></th>
                  <td dir="ltr" class="num">{formatStat(st.rho, full)}</td>
                  <td dir="ltr" class="num">{formatStat(st.chiSquare, full)}</td>
                  <td dir="ltr" class="num">{st.df}</td>
                  <td dir="ltr" class="num" class:warn-text={!!st.violated}>{formatPVal(st.pValue, full)}</td>
                  <td dir="ltr" class="num">{formatLogPVal(st.logP, full)}</td>
                  <td>
                    {#if st.violated}
                      <span class="pill warn">PH violation (p &lt; 0.05)</span>
                    {:else}
                      <span class="pill">OK</span>
                    {/if}
                  </td>
                </tr>
              {/each}
              <tr class="summary-row" class:warn-row={sch.globalPValue < 0.05}>
                <th scope="row">Global</th>
                <td dir="ltr" class="num">—</td>
                <td dir="ltr" class="num">{formatStat(sch.globalChiSquare, full)}</td>
                <td dir="ltr" class="num">{sch.globalDF}</td>
                <td dir="ltr" class="num" class:warn-text={sch.globalPValue < 0.05}>{formatPVal(sch.globalPValue, full)}</td>
                <td dir="ltr" class="num">{formatLogPVal(sch.globalLogP, full)}</td>
                <td>
                  {#if sch.globalPValue < 0.05}
                    <span class="pill warn">Global violation</span>
                  {:else}
                    <span class="pill">OK</span>
                  {/if}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    {/if}

  <!-- ==================== 3. LINEAR MIXED EFFECTS (LMM) ==================== -->
  {:else if mx}
    <div class="kpi-strip" dir="ltr">
      <div class="kpi" class:kpi-warn={mx.isSingular}>
        <span class="kpi-label">Group SD (σ_group)</span>
        <span class="kpi-val">{formatStat(mx.sigmaGroup, full)}</span>
        <span class="kpi-sub">θ = {formatStat(mx.theta, full)}{mx.isSingular ? ' · Singular' : ''}</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">Residual SD (σ_resid)</span>
        <span class="kpi-val">{formatStat(mx.sigmaResidual, full)}</span>
        <span class="kpi-sub">Residual df = {mx.residualDF}</span>
      </div>
      <div class="kpi" class:kpi-warn={mx.isSingular}>
        <span class="kpi-label">ICC</span>
        <span class="kpi-val">{formatStat(mx.icc, full)}</span>
        <span class="kpi-sub">{formatPct(mx.icc, full)} between-group</span>
      </div>
      <div class="kpi">
        <span class="kpi-label">AIC / BIC</span>
        <span class="kpi-val">{formatStat(mx.aic, full)} / {formatStat(mx.bic, full)}</span>
        <span class="kpi-sub">logLik {formatStat(mx.logLik, full)}</span>
      </div>
    </div>

    <div class="card">
      <div class="card-head">
        <h3>Fixed effects ({ciPct}% CI)</h3>
        {#if rows[0]}
          <Button variant="ghost" size="sm" onclick={() => drillTo(0)}>Inspect source rows</Button>
        {/if}
      </div>
      <div class="scroll compact" data-selectable>
        <table aria-label="Mixed effects fixed-effect estimates">
          <thead>
            <tr>
              <th scope="col">Term</th>
              <th scope="col" class="num">Estimate</th>
              <th scope="col" class="num">SE</th>
              <th scope="col" class="num">t-value</th>
              <th scope="col" class="num">df</th>
              <th scope="col" class="num">p-value</th>
              <th scope="col" class="num">ln(p)</th>
              <th scope="col" class="num">{ciPct}% CI</th>
            </tr>
          </thead>
          <tbody>
            {#each mx.fixedEffects ?? [] as fe (fe.term)}
              <tr>
                <th scope="row"><bdi>{fe.term === '(Intercept)' ? '(Intercept)' : colLabel(fe.term)}</bdi></th>
                <td dir="ltr" class="num">{formatStat(fe.estimate, full)}</td>
                <td dir="ltr" class="num">{formatStat(fe.se, full)}</td>
                <td dir="ltr" class="num">{formatStat(fe.tValue, full)}</td>
                <td dir="ltr" class="num">{formatStat(fe.df, full)}</td>
                <td dir="ltr" class="num" class:accent-num={fe.pValue < mx.alpha}>{formatPVal(fe.pValue, full)}</td>
                <td dir="ltr" class="num">{formatLogPVal(fe.logP, full)}</td>
                <td dir="ltr" class="num">{formatInterval(fe.ciLower, fe.ciUpper, full)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    {#if blupScene}
      <div class="card">
        <div class="card-head">
          <h3>Random-intercept BLUPs ({blupScene.confidenceLabel})</h3>
          <span class="pill" dir="ltr">
            {blupScene.truncatedPlot ? `Extreme ${blupScene.shownGroups} of ${blupScene.totalGroups} groups` : `${blupScene.shownGroups} groups`}
          </span>
        </div>
        <div class="svg-wrap" dir="ltr">
          <svg viewBox={`0 0 ${blupScene.width} ${blupScene.height}`} role="img" aria-label="Caterpillar plot of group random intercept BLUPs">
            {#each blupScene.ticks as t, i (i)}
              <line x1={t.x} y1={blupScene.plot.top} x2={t.x} y2={blupScene.plot.top + blupScene.plot.height} class="grid-line" />
              <text x={t.x} y={blupScene.plot.top + blupScene.plot.height + 14} text-anchor="middle" class="axis-tick">{t.label}</text>
            {/each}
            <line x1={blupScene.zeroX} y1={blupScene.plot.top - 4} x2={blupScene.zeroX} y2={blupScene.plot.top + blupScene.plot.height + 2} class="null-line" />
            <text x={blupScene.zeroX} y={blupScene.plot.top - 8} text-anchor="middle" class="null-label">0</text>
            <line
              x1={blupScene.plot.left}
              y1={blupScene.plot.top + blupScene.plot.height}
              x2={blupScene.plot.left + blupScene.plot.width}
              y2={blupScene.plot.top + blupScene.plot.height}
              class="axis-base"
            />
            {#each blupScene.rows as r (r.group)}
              <text x={blupScene.plot.left - 10} y={r.y + 3.5} text-anchor="end" class="row-label" unicode-bidi="plaintext">
                <tspan unicode-bidi="isolate">{shorten(r.group, 20)}</tspan>
                <title>{r.group}</title>
              </text>
              <line x1={r.xLower} y1={r.y} x2={r.xUpper} y2={r.y} class={r.excludesZero ? 'whisker sig' : 'whisker'} />
              <line x1={r.xLower} y1={r.y - 4} x2={r.xLower} y2={r.y + 4} class={r.excludesZero ? 'whisker sig' : 'whisker'} />
              <line x1={r.xUpper} y1={r.y - 4} x2={r.xUpper} y2={r.y + 4} class={r.excludesZero ? 'whisker sig' : 'whisker'} />
              <circle cx={r.xEst} cy={r.y} r="3.8" class={r.excludesZero ? 'dot-sig' : 'dot-ns'}>
                <title>{r.group} (n={r.count}): û = {formatStat(r.intercept, true)}, SE = {formatStat(r.conditionalSE, true)}, {blupScene.confidenceLabel} [{formatStat(r.ciLower, true)}, {formatStat(r.ciUpper, true)}]</title>
              </circle>
              <text x={blupScene.plot.left + blupScene.plot.width + 8} y={r.y + 3.5} text-anchor="start" class="axis-tick">
                {formatStat(r.intercept, false, 3)} (n={r.count})
              </text>
            {/each}
            <text x={blupScene.plot.left + blupScene.plot.width / 2} y={blupScene.height - 6} text-anchor="middle" class="axis-caption">
              Random intercept BLUP (û_i)
            </text>
          </svg>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h3>Per-group BLUP table</h3>
          {#if mx.randomEffectsTruncated}
            <span class="pill" dir="ltr">First {mx.randomEffects?.length} of {mx.randomEffectsTotal} groups</span>
          {/if}
        </div>
        <div class="scroll compact" data-selectable>
          <table aria-label="Per-group random intercept BLUPs">
            <thead>
              <tr>
                <th scope="col">Group</th>
                <th scope="col" class="num">n</th>
                <th scope="col" class="num">Intercept (û)</th>
                <th scope="col" class="num">Cond. SE</th>
                <th scope="col" class="num">{ciPct}% CI</th>
              </tr>
            </thead>
            <tbody>
              {#each mx.randomEffects ?? [] as re (re.group)}
                <tr>
                  <th scope="row"><bdi>{re.group}</bdi></th>
                  <td dir="ltr" class="num">{re.count}</td>
                  <td dir="ltr" class="num">{formatStat(re.intercept, full)}</td>
                  <td dir="ltr" class="num">{formatStat(re.conditionalSE, full)}</td>
                  <td dir="ltr" class="num">{formatInterval(re.ciLower, re.ciUpper, full)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}
  {/if}
</section>

<style>
  .specialist-view {
    /* ui-ignore color -- Secondary bars and cumulative series contrast with the primary series */
    --plot-comparison: light-dark(#b45309, #f59e0b);
    /* ui-ignore color -- Biplot loading vectors contrast with observation points */
    --plot-loading: light-dark(#c2410c, #fb923c);
    /* ui-ignore color -- Text contrast for biplot loading labels */
    --plot-loading-text: light-dark(#9a3412, #fdba74);
    /* ui-ignore color -- Alternate curve and area share one series hue */
    --plot-alt: light-dark(#0f766e, #2dd4bf);
    display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; min-inline-size: 0; font-size: var(--fs-12);
  }
  .summary-head { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: 8px 12px; }
  .summary-copy { display: grid; gap: 4px; min-inline-size: 0; flex: 1 1 220px; }
  .summary-title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; color: var(--ink); font-size: var(--fs-13); }
  .summary-meta, .disclosure { margin: 0; color: var(--muted); font-size: var(--fs-12); line-height: 1.45; }
  .head-actions { display: flex; align-items: center; gap: 8px; }
  .precision-toggle { display: inline-flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-12); cursor: pointer; white-space: nowrap; }
  .precision-toggle :global(input) { inline-size: auto; min-block-size: 0; }

  .pill { display: inline-flex; align-items: center; padding: 2px 7px; border-radius: var(--r-chip); background: var(--surface); color: var(--muted); font-size: var(--fs-11); font-weight: 500; white-space: nowrap; }
  .pill.accent { background: var(--selection); color: var(--accent); font-weight: 600; }
  .pill.warn { background: var(--warning-tint); color: var(--warning); font-weight: 600; }

  .alert-banner { padding: 10px 12px; border-radius: var(--r-control); background: var(--warning-tint); border: 1px solid color-mix(in srgb, var(--warning) 48%, transparent); color: var(--ink); display: grid; gap: 4px; }
  .alert-head { display: flex; align-items: center; gap: 6px; color: var(--warning); font-size: var(--fs-13); }
  .alert-banner p { margin: 0; font-size: var(--fs-12); line-height: 1.5; color: var(--ink); }

  .warnings-box { padding: 8px 10px; border-radius: var(--r-control); background: var(--surface); border: 1px solid var(--line); color: var(--ink); }
  .warnings-head { display: flex; align-items: center; gap: 6px; color: var(--warning); font-size: var(--fs-12); margin-block-end: 4px; }
  .warnings-box ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 3px; font-size: var(--fs-12); line-height: 1.45; color: var(--muted); }

  .kpi-strip { display: grid; grid-template-columns: repeat(auto-fit, minmax(128px, 1fr)); gap: 6px; min-inline-size: 0; }
  .kpi { display: grid; gap: 2px; padding: 8px 10px; border-radius: var(--r-control); background: var(--surface); border: 1px solid var(--line); font-variant-numeric: tabular-nums; min-inline-size: 0; }
  .kpi-warn { background: var(--warning-tint); border-color: color-mix(in srgb, var(--warning) 42%, transparent); }
  .kpi-label { font-size: var(--fs-11); color: var(--muted); }
  .kpi-val { font-size: var(--fs-13); font-weight: 600; color: var(--ink); overflow-wrap: anywhere; }
  .kpi-sub { font-size: var(--fs-11); color: var(--muted); overflow-wrap: anywhere; }

  .two-col { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 10px; min-inline-size: 0; }
  .three-col { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 10px; min-inline-size: 0; }

  .card { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; padding: 10px 12px; border: 1px solid var(--line); border-radius: var(--r-control); background: var(--chrome); min-inline-size: 0; align-content: start; }
  .card h3 { margin: 0; font-size: var(--fs-13); font-weight: 600; color: var(--ink); }
  .card-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 10px; }
  .legend { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 12px; color: var(--muted); font-size: var(--fs-11); }
  .legend-item { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; flex: none; }
  .legend-item svg { display: block; flex: none; }
  .legend-sub { color: var(--quiet); }

  .svg-wrap { border: 1px solid var(--line); border-radius: var(--r-chip); background: var(--paper); padding: 6px; overflow: hidden; min-inline-size: 0; }
  .svg-wrap > svg { display: block; inline-size: 100%; block-size: auto; font-variant-numeric: tabular-nums; }
  .grid-line { stroke: var(--line); stroke-width: 1; }
  .axis-base { stroke: var(--field-line); stroke-width: 1; }
  .axis-zero { stroke: var(--field-line); stroke-width: 1; stroke-dasharray: 3 3; }
  .axis-tick { fill: var(--muted); font-size: var(--fs-10); font-family: var(--ui-font); font-variant-numeric: tabular-nums; }
  .axis-caption { fill: var(--muted); font-size: var(--fs-badge); font-weight: 500; font-family: var(--ui-font); }
  .row-label { fill: var(--ink); font-size: var(--fs-11); font-family: var(--ui-font); }
  .ref-line { stroke: var(--field-line); stroke-width: 1.1; stroke-dasharray: 4 3; }
  .ref-label { fill: var(--muted); font-size: calc(var(--fs-10) - .5px); font-weight: 500; font-family: var(--ui-font); }
  .null-line { stroke: var(--warning); stroke-width: 1.4; stroke-dasharray: 4 3; }
  .null-label { fill: var(--warning); font-size: var(--fs-10); font-weight: 600; font-family: var(--ui-font); }

  .scree-bar { fill: color-mix(in srgb, var(--accent-solid) 68%, transparent); }
  .cum-line { fill: none; stroke: var(--plot-comparison); stroke-width: 2; stroke-linejoin: round; stroke-linecap: round; }
  .cum-dot { fill: var(--plot-comparison); stroke: var(--paper); stroke-width: 1.2; }
  .dot-warn { fill: var(--warning); stroke: var(--paper); stroke-width: 1.2; }

  .biplot-pt { fill: color-mix(in srgb, var(--accent-solid) 65%, transparent); stroke: var(--paper); stroke-width: 0.7; }
  .loading-arrow { stroke: var(--plot-loading); stroke-width: 1.7; stroke-linecap: round; }
  .arrow-head { fill: var(--plot-loading); }
  .loading-label { fill: var(--plot-loading-text); font-size: var(--fs-10); font-weight: 600; font-family: var(--ui-font); }

  .size-bar { fill: var(--accent-solid); }
  .wcss-bar { fill: color-mix(in srgb, var(--plot-comparison) 78%, transparent); }
  .dendro-trunk { stroke: var(--muted); stroke-width: 1.4; fill: none; }
  .dendro-branch { stroke-width: 1.7; fill: none; }

  .curve-line { fill: none; stroke: var(--accent-solid); stroke-width: 2.1; stroke-linejoin: round; stroke-linecap: round; }
  .curve-line.alt { stroke: var(--plot-alt); }
  .curve-area { fill: color-mix(in srgb, var(--accent-solid) 14%, transparent); }
  .curve-area.alt { fill: color-mix(in srgb, var(--plot-alt) 15%, transparent); }

  /* Colorblind-safe Okabe-Ito-inspired strata palette */
  .strata-0 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#0072b2, #56b4e9);
  }
  .strata-1 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#d55e00, #fb923c);
  }
  .strata-2 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#009e73, #34d399);
  }
  .strata-3 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#cc79a7, #f472b6);
  }
  .strata-4 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#8b5cf6, #c4b5fd);
  }
  .strata-5 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#b45309, #facc15);
  }
  .strata-6 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#0284c7, #38bdf8);
  }
  .strata-7 {
    /* ui-ignore color -- Distinct stratum hue shared by curves, bands and dendrogram branches */
    --sc: light-dark(#dc2626, #f87171);
  }

  .dendro-branch.strata-0, .dendro-branch.strata-1, .dendro-branch.strata-2, .dendro-branch.strata-3,
  .dendro-branch.strata-4, .dendro-branch.strata-5, .dendro-branch.strata-6, .dendro-branch.strata-7 { stroke: var(--sc); }

  .km-line { fill: none; stroke: var(--sc); stroke-width: 2.1; stroke-linejoin: miter; }
  .km-band { fill: color-mix(in srgb, var(--sc) 14%, transparent); stroke: none; }
  .km-median-drop { stroke: var(--sc); stroke-width: 1; stroke-dasharray: 2 3; opacity: 0.7; }
  .km-censor line { stroke: var(--sc); stroke-width: 1.5; stroke-linecap: round; }
  .censor-legend { stroke: var(--ink); stroke-width: 1.5; stroke-linecap: round; }

  .whisker { stroke: var(--muted); stroke-width: 1.8; stroke-linecap: round; }
  .whisker.sig { stroke: var(--accent); }
  .dot-sig { fill: var(--accent-solid); stroke: var(--paper); stroke-width: 1.3; }
  .dot-ns { fill: var(--paper); stroke: var(--muted); stroke-width: 1.9; }

  /* Confusion matrix */
  .cm-grid { display: grid; grid-template-columns: minmax(0, 1.1fr) repeat(2, minmax(0, 1fr)); gap: 4px; align-items: stretch; }
  .cm-corner, .cm-head { padding: 6px 8px; border-radius: var(--r-chip); background: var(--surface); color: var(--muted); font-size: var(--fs-11); font-weight: 600; display: flex; flex-wrap: wrap; align-items: center; gap: 4px; overflow-wrap: break-word; }
  .nowrap { white-space: nowrap; }
  .cm-cell { padding: 10px 8px; border-radius: var(--r-chip); display: grid; place-items: center; gap: 2px; border: 1px solid var(--line); font-variant-numeric: tabular-nums; }
  .cm-cell strong { font-size: var(--fs-15); color: var(--ink); }
  .cm-cell span { font-size: var(--fs-11); color: var(--muted); font-weight: 500; }
  .cm-cell.good { background: var(--success-tint); border-color: color-mix(in srgb, var(--success) 30%, transparent); }
  .cm-cell.bad { background: var(--warning-tint); border-color: color-mix(in srgb, var(--warning) 30%, transparent); }
  .cm-metrics { display: flex; flex-wrap: wrap; gap: 8px 14px; font-size: var(--fs-11); color: var(--muted); font-variant-numeric: tabular-nums; }
  .cm-metrics strong { color: var(--ink); }

  /* Stratum tabs */
  .stratum-tabs { display: flex; flex-wrap: wrap; gap: 4px; }
  .specialist-view :global(.tab-btn) { min-block-size: 24px; padding: 2px 8px; font-size: var(--fs-11); border-radius: var(--r-chip); color: var(--muted); }
  .specialist-view :global(.tab-btn[aria-selected='true']) { background: var(--selection); color: var(--accent); font-weight: 600; }

  /* Tables & WebKit-safe scroll wrapper */
  .scroll { overflow: auto; max-block-size: 38vh; border: 1px solid var(--line); border-radius: var(--r-chip); background: var(--paper); }
  .scroll.compact { max-block-size: 28vh; }
  table { inline-size: 100%; border-spacing: 0; font-variant-numeric: tabular-nums; font-size: var(--fs-12); }
  th, td { padding: 6px 8px; text-align: start; border-block-end: 1px solid var(--line); vertical-align: middle; }
  thead th { position: sticky; inset-block-start: 0; z-index: var(--z-sticky); background: var(--chrome); color: var(--muted); font-weight: 600; white-space: nowrap; }
  th.num, td.num { text-align: end; white-space: nowrap; }
  tbody tr:hover { background: var(--hover); }
  tr.warn-row { background: var(--warning-tint); }
  tr.summary-row th, tr.summary-row td { font-weight: 600; border-block-start: 1px solid var(--bezel); }
  .accent-num { color: var(--accent); font-weight: 600; }
  .warn-text { color: var(--warning); font-weight: 600; }
  .specialist-view :global(.drill-btn) { min-block-size: 22px; padding: 1px 6px; color: var(--accent); text-decoration: underline; text-underline-offset: 2px; }
  .specialist-view :global(button:focus-visible) { background: var(--selection); color: var(--accent); text-decoration: underline; }
</style>
