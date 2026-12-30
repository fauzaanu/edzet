import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, S
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-analysis-specialist', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  S = await server.ssrLoadModule('/src/lib/spreadsheets/analysisSpecialist.ts')
})
after(async () => { await server?.close() })

test('hydration and normalization enforce task-specific defaults and strip incompatible options', () => {
  const mvDefault = S.hydrateMultivariateOptions()
  assert.equal(mvDefault.task, 'pca')
  assert.equal(mvDefault.center, true)
  assert.equal(mvDefault.scale, false)
  assert.equal(mvDefault.clusters, 3)
  assert.equal(mvDefault.restarts, 10)
  assert.equal(mvDefault.folds, 5)
  assert.equal(mvDefault.seed, 1)

  const pcaNorm = S.normalizeMultivariateOptions({
    task: 'pca', center: null, scale: true, clusters: 4, linkage: 'ward', folds: 5, groupFold: 'E',
  }, 4)
  assert.deepEqual(pcaNorm, { task: 'pca', center: true, scale: true, components: 4 })

  const kmNorm = S.normalizeMultivariateOptions({
    task: 'kmeans', center: false, scale: false, components: 2, linkage: 'complete', folds: 5,
  }, 3)
  assert.deepEqual(kmNorm, { task: 'kmeans', center: false, scale: false, clusters: 3, distance: 'euclidean', restarts: 10, seed: 1 })

  const hcNorm = S.normalizeMultivariateOptions({
    task: 'hclust', clusters: 4, distance: 'manhattan', linkage: 'average', restarts: 12, seed: 9,
  }, 3)
  assert.deepEqual(hcNorm, { task: 'hclust', center: true, scale: false, clusters: 4, distance: 'manhattan', linkage: 'average' })

  const clsNorm = S.normalizeMultivariateOptions({
    task: 'classify', folds: 0, seed: 0, groupFold: 'D', positiveLabel: 'Yes', clusters: 5,
  }, 4)
  assert.deepEqual(clsNorm, { task: 'classify', center: true, scale: false, folds: 5, seed: 1, groupFold: 'D', positiveLabel: 'Yes' })

  const survKM = S.normalizeSurvivalOptions({ task: 'kaplan_meier', time: 'A', event: 'B', ties: 'breslow', alpha: 0 })
  assert.deepEqual(survKM, { task: 'kaplan_meier', time: 'A', event: 'B', alpha: 0.05 })
  assert.equal(survKM.ties, undefined)

  const survCox = S.normalizeSurvivalOptions({ task: 'cox', time: 'A', event: 'B', timeOrigin: 'Enrollment' })
  assert.deepEqual(survCox, { task: 'cox', time: 'A', event: 'B', timeOrigin: 'Enrollment', ties: 'efron', alpha: 0.05 })

  const mxNorm = S.normalizeMixedOptions({ estimator: 'ml', alpha: 0 }, ['A'])
  assert.deepEqual(mxNorm, { estimator: 'ml', group: 'A', alpha: 0.05 })
})

test('PCA scree and biplot SVG builders compute bounded bars, cumulative curve, points, and arrows', () => {
  const pca = {
    totalVariance: 10,
    featureMeans: [1, 2, 3],
    featureStdDevs: [1, 1, 1],
    components: [
      { name: 'PC1', eigenvalue: 6, stdDev: Math.sqrt(6), varianceRatio: 0.6, cumulativeVariance: 0.6, loadings: [0.8, 0.5, -0.3], scoreMin: -3, scoreMax: 3 },
      { name: 'PC2', eigenvalue: 3, stdDev: Math.sqrt(3), varianceRatio: 0.3, cumulativeVariance: 0.9, loadings: [-0.4, 0.7, 0.6], scoreMin: -2, scoreMax: 2 },
      { name: 'PC3', eigenvalue: 1, stdDev: 1, varianceRatio: 0.1, cumulativeVariance: 1.0, loadings: [0.4, -0.5, 0.7], scoreMin: -1, scoreMax: 1 },
    ],
    biplotTotal: 3,
    biplot: [
      { row: 2, pc1: -2.0, pc2: 1.0 },
      { row: 3, pc1: 0.5, pc2: -1.5 },
      { row: 4, pc1: 2.5, pc2: 0.8 },
    ],
  }
  const scree = S.buildPCAScreeScene(pca)
  assert.ok(scree)
  assert.equal(scree.bars.length, 3)
  assert.ok(scree.bars[0].barY < scree.bars[1].barY)
  assert.ok(scree.bars[2].cumY <= scree.bars[0].cumY)
  assert.ok(scree.cumPath.startsWith('M'))
  assert.equal(scree.yTicks.length, 5)

  const biplot = S.buildPCABiplotScene(pca, ['Height', 'Weight', 'Age'])
  assert.ok(biplot)
  assert.equal(biplot.hasPC2, true)
  assert.equal(biplot.points.length, 3)
  assert.equal(biplot.arrows.length, 3)
  assert.equal(biplot.arrows[0].feature, 'Height')
  assert.match(biplot.pc1Label, /60\.0%/)
  assert.match(biplot.pc2Label, /30\.0%/)

  // 1-component PCA falls back to 1D biplot cleanly
  const onePC = S.buildPCABiplotScene({ ...pca, components: [pca.components[0]] }, ['Height', 'Weight', 'Age'])
  assert.ok(onePC)
  assert.equal(onePC.hasPC2, false)
  assert.equal(onePC.points[0].y, onePC.zeroY)
})

test('clustering summary and dendrogram SVG builders handle tree mode (n <= 48) and merge-height mode (n > 48)', () => {
  const cluster = {
    clusters: [
      { cluster: 1, size: 12, withinSS: 4.5, meanSilhouette: 0.72, centroid: [0, 0], centroidRaw: [10, 20] },
      { cluster: 2, size: 8, withinSS: 6.0, meanSilhouette: 0.65, centroid: [2, 2], centroidRaw: [30, 40] },
    ],
    totalSS: 50,
    totalWithinSS: 10.5,
    betweenSS: 39.5,
    silhouette: 0.69,
  }
  const summary = S.buildClusterSummaryScene(cluster)
  assert.ok(summary)
  assert.equal(summary.rows.length, 2)
  assert.ok(summary.rows[0].sizeBarWidth > summary.rows[1].sizeBarWidth)
  assert.ok(summary.rows[1].wcssBarWidth > summary.rows[0].wcssBarWidth)

  const smallMerges = [
    { step: 1, left: 0, right: 1, clusterId: 4, height: 0.5, size: 2 },
    { step: 2, left: 2, right: 3, clusterId: 5, height: 0.8, size: 2 },
    { step: 3, left: 4, right: 5, clusterId: 6, height: 4.2, size: 4 },
  ]
  const tree = S.buildDendrogramScene(smallMerges, 2, 4)
  assert.ok(tree)
  assert.equal(tree.mode, 'tree')
  assert.equal(tree.segments.length, 9) // 3 segments per merge
  assert.ok(tree.cutHeight > 0.8 && tree.cutHeight < 4.2)
  assert.ok(tree.cutY != null)

  // Large n (> 48) switches to top-32 merge-height schedule
  const largeMerges = Array.from({ length: 59 }, (_, i) => ({
    step: i + 1, left: i, right: i + 1, clusterId: 60 + i, height: (i + 1) * 0.25, size: i + 2,
  }))
  const heights = S.buildDendrogramScene(largeMerges, 3, 60)
  assert.ok(heights)
  assert.equal(heights.mode, 'heights')
  assert.equal(heights.heights.length, 32)
  assert.ok(heights.heightPath.startsWith('M'))
})

test('classification curves builder produces ROC, PR, and calibration SVG geometry', () => {
  const cls = {
    outcomeField: 'A', positiveLabel: 'Yes', negativeLabel: 'No', folds: 5, prevalence: 0.4,
    confusion: { threshold: 0.5, tp: 18, fp: 3, tn: 27, fn: 2, accuracy: 0.9, precision: 0.857, recall: 0.9, specificity: 0.9, f1: 0.878 },
    rocAUC: 0.94, averagePrecision: 0.91, brierScore: 0.08, logLoss: 0.25,
    roc: [{ threshold: 1, fpr: 0, tpr: 0 }, { threshold: 0.6, fpr: 0.1, tpr: 0.85 }, { threshold: 0, fpr: 1, tpr: 1 }],
    pr: [{ threshold: 0.9, recall: 0.1, precision: 1.0 }, { threshold: 0.5, recall: 0.9, precision: 0.86 }, { threshold: 0, recall: 1, precision: 0.4 }],
    calibration: [
      { binLower: 0, binUpper: 0.1, count: 15, meanPredicted: 0.05, observedRate: 0.06 },
      { binLower: 0.4, binUpper: 0.5, count: 0, meanPredicted: 0, observedRate: 0 },
      { binLower: 0.8, binUpper: 0.9, count: 18, meanPredicted: 0.86, observedRate: 0.89 },
    ],
    foldResults: [],
  }
  const bundle = S.buildClassifyCurvesScene(cls)
  assert.ok(bundle.roc && bundle.pr && bundle.calibration)
  assert.ok(bundle.roc.linePath.startsWith('M'))
  assert.ok(bundle.roc.areaPath.endsWith('Z'))
  assert.ok(bundle.roc.baselinePath.includes('L'))
  assert.ok(bundle.pr.baselinePath.includes('L'))
  assert.equal(bundle.calibration.points.length, 2) // empty bin filtered out
  assert.ok(bundle.calibration.points[1].r >= bundle.calibration.points[0].r)
})

test('Kaplan-Meier builder creates right-continuous step curves, log-log bands, censor ticks, and RTL labels', () => {
  const surv = {
    task: 'kaplan_meier', timeField: 'A', eventField: 'B', timeOrigin: 'Day 0', alpha: 0.05,
    observations: 10, events: 5, censored: 5,
    strata: [
      {
        stratum: 'ފަރުވާ',
        observations: 5, events: 2, censored: 3, median: 12, medianLower: 6, medianUpper: null,
        riskTableTotal: 3,
        riskTable: [
          { time: 4, atRisk: 5, events: 1, censored: 0, survival: 0.8, se: 0.18, ciLower: 0.2, ciUpper: 0.97 },
          { time: 8, atRisk: 4, events: 0, censored: 1, survival: 0.8, se: 0.18, ciLower: 0.2, ciUpper: 0.97 },
          { time: 12, atRisk: 3, events: 1, censored: 2, survival: 0.533, se: 0.25, ciLower: 0.07, ciUpper: 0.86 },
        ],
        censorMarks: [{ time: 8, count: 1, survival: 0.8 }, { time: 12, count: 2, survival: 0.533 }],
      },
      {
        stratum: 'ކޮންޓްރޯލް',
        observations: 5, events: 3, censored: 2, median: 6, medianLower: 2, medianUpper: 10,
        riskTableTotal: 2,
        riskTable: [
          { time: 3, atRisk: 5, events: 2, censored: 0, survival: 0.6, se: 0.22, ciLower: 0.13, ciUpper: 0.88 },
          { time: 6, atRisk: 3, events: 1, censored: 2, survival: 0.4, se: 0.22, ciLower: 0.05, ciUpper: 0.75 },
        ],
        censorMarks: [{ time: 6, count: 2, survival: 0.4 }],
      },
    ],
  }
  const scene = S.buildKaplanMeierScene(surv)
  assert.ok(scene)
  assert.equal(scene.curves.length, 2)
  assert.equal(scene.curves[0].stratum, 'ފަރުވާ')
  assert.equal(scene.curves[1].stratum, 'ކޮންޓްރޯލް')
  assert.ok(scene.curves[0].stepPath.startsWith('M'))
  assert.ok(scene.curves[0].bandPath.endsWith('Z'))
  assert.equal(scene.curves[0].censors.length, 2)
  assert.ok(scene.curves[0].medianX != null && scene.curves[1].medianX != null)
  assert.ok(scene.curves[0].medianX > scene.curves[1].medianX)
})

test('Cox forest plot uses log-HR symmetry around HR = 1 and flags significant terms', () => {
  const cox = {
    terms: [
      { term: 'C', coef: Math.log(2), hazardRatio: 2, se: 0.2, waldZ: 3.4, pValue: 0.0006, logP: -7.4, hrLower: 1.35, hrUpper: 2.96 },
      { term: 'D', coef: Math.log(0.5), hazardRatio: 0.5, se: 0.4, waldZ: -1.7, pValue: 0.08, logP: -2.5, hrLower: 0.23, hrUpper: 1.09 },
    ],
    logLik: -40, nullLogLik: -50, lrStat: 20, lrDF: 2, lrPValue: 0.00004, lrLogP: -10, concordance: 0.78, iterations: 5,
  }
  const forest = S.buildCoxForestScene(cox, 0.05)
  assert.ok(forest)
  assert.equal(forest.rows.length, 2)
  assert.equal(forest.rows[0].significant, true)
  assert.equal(forest.rows[1].significant, false)
  // HR=2 and HR=0.5 should sit symmetrically on opposite sides of nullX (HR=1)
  const distHi = forest.rows[0].xHR - forest.nullX
  const distLo = forest.nullX - forest.rows[1].xHR
  assert.ok(Math.abs(distHi - distLo) < 0.5)
})

test('Mixed BLUP caterpillar plot sorts intercepts ascending, caps >24 groups, and handles singular fits', () => {
  const normal = {
    estimator: 'reml', outcomeField: 'B', groupField: 'A', alpha: 0.05,
    observations: 40, groups: 3, residualDF: 38, theta: 0.8, sigmaGroup: 1.6, sigmaResidual: 2.0,
    icc: 0.39, isSingular: false, singularTolerance: 1e-5, logLik: -80, criterion: 160, aic: 166, bic: 171,
    fixedEffects: [], randomEffectsTotal: 3,
    randomEffects: [
      { group: 'Site C', count: 14, intercept: 1.8, conditionalSE: 0.4, ciLower: 1.0, ciUpper: 2.6 },
      { group: 'Site A', count: 12, intercept: -1.5, conditionalSE: 0.4, ciLower: -2.3, ciUpper: -0.7 },
      { group: 'Site B', count: 14, intercept: -0.1, conditionalSE: 0.4, ciLower: -0.9, ciUpper: 0.7 },
    ],
  }
  const scene = S.buildMixedBLUPScene(normal)
  assert.ok(scene)
  assert.deepEqual(scene.rows.map(r => r.group), ['Site A', 'Site B', 'Site C'])
  assert.equal(scene.rows[0].excludesZero, true)
  assert.equal(scene.rows[1].excludesZero, false)
  assert.equal(scene.rows[2].excludesZero, true)
  assert.equal(scene.truncatedPlot, false)

  // Singular fit (all zero BLUPs & SE) still produces finite centered plot
  const singular = {
    ...normal,
    theta: 0, sigmaGroup: 0, icc: 0, isSingular: true,
    randomEffects: normal.randomEffects.map(r => ({ ...r, intercept: 0, conditionalSE: 0, ciLower: 0, ciUpper: 0 })),
  }
  const singScene = S.buildMixedBLUPScene(singular)
  assert.ok(singScene)
  assert.equal(singScene.isSingular, true)
  assert.ok(Number.isFinite(singScene.zeroX))
  assert.equal(singScene.rows[0].xEst, singScene.zeroX)

  // More than 24 groups caps the caterpillar SVG to 24 extremes
  const many = {
    ...normal,
    groups: 30,
    randomEffectsTotal: 30,
    randomEffects: Array.from({ length: 30 }, (_, i) => ({
      group: `G${i + 1}`, count: 5, intercept: i - 15, conditionalSE: 0.5, ciLower: i - 16, ciUpper: i - 14,
    })),
  }
  const manyScene = S.buildMixedBLUPScene(many)
  assert.equal(manyScene.truncatedPlot, true)
  assert.equal(manyScene.shownGroups, 24)
})
