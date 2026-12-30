import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, I
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-analysis-inference', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  I = await server.ssrLoadModule('/src/lib/spreadsheets/analysisInference.ts')
})
after(async () => { await server?.close() })

test('all 8 hypothesis tests expose accurate metadata, defaults, and role contracts', () => {
  assert.equal(I.INFERENCE_TEST_LIST.length, 8)
  for (const id of ['welch_t', 'student_t', 'paired_t', 'mann_whitney', 'wilcoxon_signed', 'anova', 'chi_square', 'fisher_exact']) {
    assert.equal(I.isInferenceTest(id), true)
    const meta = I.getInferenceTestMeta(id)
    assert.equal(meta.id, id)
    const contract = I.inferenceRoleContract(id)
    assert.ok(contract.summary.length > 0)
  }

  assert.equal(I.getInferenceTestMeta('anova').supportsOneSided, false)
  assert.equal(I.getInferenceTestMeta('chi_square').supportsOneSided, false)
  assert.equal(I.getInferenceTestMeta('fisher_exact').supportsOneSided, true)
  assert.equal(I.getInferenceTestMeta('fisher_exact').supportsResampling, false)
  assert.equal(I.getInferenceTestMeta('paired_t').supportsPairId, true)
  assert.equal(I.getInferenceTestMeta('wilcoxon_signed').supportsPairId, true)
  assert.equal(I.getInferenceTestMeta('welch_t').supportsPairId, false)

  assert.equal(I.defaultInferenceAdjust('anova', 1, 1), 'holm')
  assert.equal(I.defaultInferenceAdjust('welch_t', 2, 1), 'holm')
  assert.equal(I.defaultInferenceAdjust('welch_t', 2, 0), 'none')

  // Normalization aligns with Go normalizeInference()
  const normAnova = I.normalizeInferenceOptions({ test: 'anova', alternative: 'less', pairId: 'A', resamples: 0, seed: 42 }, 1, 1)
  assert.deepEqual(normAnova, { test: 'anova', alternative: 'two.sided', adjust: 'holm', alpha: 0.05, postHoc: true })

  const normPaired = I.normalizeInferenceOptions({ test: 'paired_t', pairId: 'A', resamples: 500, seed: 7 }, 1, 1)
  assert.deepEqual(normPaired, { test: 'paired_t', alternative: 'two.sided', adjust: 'none', alpha: 0.05, pairId: 'A', resamples: 500, seed: 7 })
})

test('inference formatting handles extreme p-values, log(p), fractional df, and one-sided CIs', () => {
  assert.equal(I.formatPValue(2.172847266293351e-47), '2.17e-47')
  assert.equal(I.formatPValue(0), '< 1e-300')
  assert.equal(I.formatPValue(0.031426), '0.03143')
  assert.equal(I.formatLogP(-107.44546095894171), '-107.445')
  assert.equal(I.formatDF(18.4234), '18.42')
  assert.equal(I.formatDF(2, 42), '2, 42')
  assert.equal(I.formatCI(1.25, 3.5, 'two.sided'), '[1.25, 3.5]')
  assert.equal(I.formatCI(0.5, null, 'greater'), '[0.5, ∞)')
  assert.equal(I.formatCI(null, -0.25, 'less'), '(−∞, -0.25]')
})

test('forest plot builder handles Welch t-test, ANOVA contrasts, one-sided CIs, bootstrap fallback, and Fisher odds ratios', () => {
  const anovaRows = [
    {
      field: 'B', metric: 'anova', count: 30, missing: 0, status: 'ok',
      inference: { test: 'anova', alternative: 'two.sided', alpha: 0.05, effectName: 'etaSquared', effect: 0.42, statisticName: 'F', statistic: 10.2, pValue: 0.0005, adjustedP: 0.0005 },
    },
    {
      field: 'B', other: 'A - B', metric: 'anova_contrast', count: 20, missing: 0, status: 'ok',
      inference: { test: 'welch_t', alternative: 'two.sided', alpha: 0.05, effectName: 'meanDifference', effect: 4.2, se: 0.8, ciLower: 2.5, ciUpper: 5.9, statisticName: 't', statistic: 5.25, pValue: 0.0001, adjustedP: 0.0003 },
    },
    {
      field: 'B', other: 'A - C', metric: 'anova_contrast', count: 20, missing: 0, status: 'ok',
      inference: { test: 'welch_t', alternative: 'two.sided', alpha: 0.05, effectName: 'meanDifference', effect: -1.1, se: 0.9, ciLower: -3.0, ciUpper: 0.8, statisticName: 't', statistic: -1.22, pValue: 0.24, adjustedP: 0.48 },
    },
  ]
  const scene = I.buildForestPlotScene(anovaRows, 0.05)
  assert.ok(scene)
  // Omnibus row has no CI so only the 2 contrast rows appear on the forest plot
  assert.equal(scene.rows.length, 2)
  assert.equal(scene.nullValue, 0)
  assert.equal(scene.confidenceLabel, '95% CI')
  assert.ok(scene.nullX >= scene.plot.left && scene.nullX <= scene.plot.left + scene.plot.width)
  assert.equal(scene.rows[0].significant, true)
  assert.equal(scene.rows[1].significant, false)
  assert.ok(scene.rows[0].xLower < scene.rows[0].xEffect && scene.rows[0].xEffect < scene.rows[0].xUpper)

  // Bootstrap fallback for Mann-Whitney with resampling
  const mwRows = [
    {
      field: 'B', other: 'North vs South', metric: 'mann_whitney', count: 24, missing: 0, status: 'ok',
      inference: { test: 'mann_whitney', alternative: 'greater', alpha: 0.05, effectName: 'hodgesLehmannShift', effect: 3.0, statisticName: 'U', statistic: 110, pValue: 0.01, bootstrapLower: 0.8 },
    },
  ]
  const mwScene = I.buildForestPlotScene(mwRows, 0.05)
  assert.ok(mwScene)
  assert.equal(mwScene.rows[0].isBootstrap, true)
  assert.equal(mwScene.rows[0].oneSided, 'greater')
  assert.equal(mwScene.rows[0].xUpper, mwScene.plot.left + mwScene.plot.width)

  // Fisher exact odds ratio uses null = 1 and switches to log10 scale for wide positive ratios
  const fisherRows = [
    {
      field: 'A', other: 'B', metric: 'fisher_exact', count: 60, missing: 0, status: 'ok',
      inference: { test: 'fisher_exact', alternative: 'two.sided', alpha: 0.05, effectName: 'oddsRatio', effect: 18.5, statisticName: 'oddsRatio', statistic: 18.5, pValue: 1e-6 },
    },
  ]
  const fisherScene = I.buildForestPlotScene(fisherRows, 0.05)
  assert.ok(fisherScene)
  assert.equal(fisherScene.nullValue, 1)
  assert.equal(fisherScene.logScale, true)
  assert.ok(fisherScene.nullX >= fisherScene.plot.left && fisherScene.nullX <= fisherScene.plot.left + fisherScene.plot.width)
})
