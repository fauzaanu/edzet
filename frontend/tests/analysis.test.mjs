import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, A, W, parseRange
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-analysis', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  A = await server.ssrLoadModule('/src/lib/spreadsheets/analysis.ts')
  W = await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')
  parseRange = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')).parseRange
})
after(async () => { await server?.close() })

const pivot = { id: 'recipe', schema: 1, method: 'pivot', range: 'A1:F400', groups: ['A'], columns: ['B'],
  dateBins: { B: 'month' }, values: ['D'], measures: ['sum', 'count'], showAs: 'percent', sort: 'descending',
  top: 5, totals: true, calculations: [{ name: 'Gain', left: 'D', op: '-', right: 'E' }] }
const spec = { id: 'recipe', schema: 1, method: 'summary', range: 'B2:D400', groups: ['B'], values: ['C'],
  weight: 'D', quantile: 0.75, sourceVersion: 2, sourceHash: 'source' }

test('selected rectangle seeds a local recipe, method changes remove incompatible settings and stale date bins', () => {
  const draft = A.newRecipe(parseRange('BC10:BE120'))
  assert.deepEqual(draft.values, ['BE'])
  assert.equal(draft.range, 'BC10:BE120')
  const p = A.analysisSpec({ ...pivot, weight: 'E', quantile: 0.5, dateBins: { B: 'month', E: 'quarter' } })
  assert.deepEqual(p.dateBins, { B: 'month' })
  assert.equal(p.weight, undefined)
  assert.equal(A.analysisProblem(p), '')
  assert.deepEqual(A.numericFields(p), ['D', 'E'])
  const c = A.analysisSpec({ ...p, method: 'correlation', values: ['D', 'F'] })
  assert.equal(c.columns, undefined)
  assert.equal(c.measures, undefined)
  assert.equal(c.calculations, undefined)
  assert.equal(A.analysisProblem(c), '')
  assert.equal(A.recipeKey({ ...spec, range: '$b$2:$d$400' }), A.recipeKey({ ...spec, headers: 'auto', sourceHash: 'new' }))
  assert.notEqual(A.recipeKey(p), A.recipeKey({ ...p, dateBins: { B: 'year' } }))
  assert.notEqual(A.recipeKey(p), A.recipeKey({ ...p, measures: ['count', 'sum'] }))
  assert.notEqual(A.recipeKey(p), A.recipeKey({ ...p, calculations: [{ ...p.calculations[0], op: '+' }] }))
})

test('reject contradictory roles, malformed ranges, out-of-range references and incompatible pivot measures', () => {
  for (const [overrides, pattern] of [
    [{ range: 'A1:A5,C1:C5' }, /one range/], [{ values: [] }, /value field/],
    [{ range: 'A1:B50001' }, /100,000/], [{ range: 'A1:C8' }, /instead of D/],
    [{ values: ['B'] }, /one role/], [{ method: 'correlation' }, /two value/],
    [{ method: 'summary', quantile: -1 }, /quantile/], [{ measures: ['mean'] }, /sum or count/],
    [{ top: 1024 }, /1,023/], [{ groups: [] }, /row field/],
    [{ calculations: [{ name: '', left: 'D', op: '+', right: 'A' }] }, /Name each/],
  ]) assert.match(A.analysisProblem(A.analysisSpec({ ...pivot, ...overrides })), pattern)
  assert.equal(A.groupLabel(['text:މާލެ'], ['B', 'C']), 'text:މާލެ · Subtotal')
  assert.equal(A.groupLabel(['(Other)'], ['A', 'B']), '(Other)')
  assert.equal(A.groupLabel(null, ['A']), 'Grand total')
  assert.notEqual(A.groupLabel(['text:1'], ['A']), A.groupLabel(['number:1'], ['A']))
})

test('one undoable operation saves, updates or removes only the matching recipe and preserves other schema versions', () => {
  const future = { ...spec, id: 'future', schema: 2 }
  const sheet = { ...W.newSheet('Sales'), analyses: [future] }
  const wb = { active: 0, sheets: [sheet] }
  const change = (wb, ...args) => W.structural(wb, book => A.changeAnalysis(book.sheets[0], ...args))
  const a = change(wb, undefined, spec)
  assert.deepEqual(a.wb.sheets[0].analyses, [future, spec])
  assert.notEqual(a.wb.sheets[0].analyses[1].values, spec.values)
  assert.equal(change(a.wb, undefined, spec), null)
  assert.equal(change(a.wb, future), null)
  assert.equal(change(a.wb, { ...spec, weight: 'B' }), null)
  const b = change(a.wb, spec, pivot)
  assert.deepEqual(b.wb.sheets[0].analyses, [future, pivot])
  const c = change(b.wb, pivot)
  assert.deepEqual(c.wb.sheets[0].analyses, [future])
  const restored = W.applyPatch(c.wb, c.patch, false)
  assert.deepEqual(restored, b.wb)
  assert.deepEqual(W.applyPatch(restored, c.patch, true), c.wb)
})

test('reject stale, misdirected, shortened and inconsistent result or drill pages before publishing them', () => {
  const result = { id: 'book', sheet: 'Sales', version: 2, previewHash: 'hash', spec, offset: 20, total: 21,
    profile: { fingerprint: 'source', firstRow: 3, rows: 398 }, results: [{ count: 202 }], sourceCount: 202, sourceRows: [305, 400] }
  const expected = { id: 'book', sheet: 'Sales', version: 2, offset: 20, resultIndex: 20, sourceOffset: 200, key: A.recipeKey(spec), hash: 'hash' }
  A.validatePage(result, expected)
  for (const other of [{ id: 'other' }, { version: 3 }, { sheet: 'other' }, { previewHash: 'changed' },
    { spec: { ...spec, sourceVersion: 1 } }, { spec: { ...spec, values: ['B'] } }, { spec: { ...spec, sourceHash: 'older' } },
    { offset: 0 }, { results: [] }, { total: 22 }, { sourceCount: 201 }, { sourceRows: [2, 5] }, { sourceRows: [3, 401] }]) {
    assert.throws(() => A.validatePage({ ...result, ...other }, expected))
  }
})

test('regression preserves ordered X/Y and grouping while excluding weights and pivot controls', () => {
  const fit = A.analysisSpec({ ...pivot, method: 'regression', values: ['D', 'F'], weight: 'B', quantile: 0.5 })
  assert.deepEqual(fit.values, ['D', 'F'])
  assert.deepEqual(fit.groups, ['A'])
  assert.equal(fit.weight, undefined)
  assert.equal(fit.columns, undefined)
  assert.equal(fit.quantile, undefined)
  assert.equal(A.analysisProblem(fit), '')
  assert.notEqual(A.recipeKey(fit), A.recipeKey({ ...fit, values: ['F', 'D'] }))
  for (const values of [[], ['D'], ['D', ''], ['D', 'F', 'E']]) {
    assert.match(A.analysisProblem({ ...fit, values }), /predictor X/)
  }
  assert.match(A.analysisProblem({ ...fit, values: ['D', 'D'] }), /one role/)
  assert.equal(A.statusLabel('rankDeficient'), 'Constant X')
  assert.equal(A.statusLabel('constantOutcome'), 'Constant Y')
  assert.equal(A.metricLabel('slopeLogP'), 'Slope ln(p)')
  assert.equal(A.metricLabel('adjustedRSquared'), 'Adjusted R²')
})

for (const method of ['regression', 'model']) test(method + ' diagnostics follow the exact physical rows even on the second source page and for unavailable fits', () => {
  const fit = { ...spec, method, model: method === 'model' ? { family: 'poisson' } : undefined, weight: undefined, quantile: undefined, values: ['C', 'D'] }
  const result = { id: 'book', sheet: 'Sales', version: 2, previewHash: 'hash', spec: fit, offset: 0, total: 1,
    profile: { fingerprint: 'source', firstRow: 3, rows: 398 }, results: [{ count: 202 }], sourceCount: 202, sourceRows: [305, 400] }
  const expected = { id: 'book', sheet: 'Sales', version: 2, offset: 0, resultIndex: 0, sourceOffset: 200, key: A.recipeKey(fit), hash: 'hash' }
  const diagnostics = result.sourceRows.map(row => ({ row, status: 'rankDeficient' }))
  A.validatePage({ ...result, diagnostics }, expected)
  for (const other of [undefined, [], diagnostics.slice(1), diagnostics.slice().reverse(), [...diagnostics, diagnostics[0]]]) {
    assert.throws(() => A.validatePage({ ...result, diagnostics: other }, expected), /diagnostics/)
  }
})

test('the 64 recipe limit blocks insertion while preserving update and delete', () => {
  const sheet = W.newSheet('Analysis')
  for (let i = 0; i < 64; i++) assert.ok(A.changeAnalysis(sheet, undefined, { ...spec, id: String(i) }))
  assert.equal(A.changeAnalysis(sheet, undefined, spec), false)
  assert.equal(sheet.analyses.length, 64)
  assert.ok(A.changeAnalysis(sheet, sheet.analyses[3], { ...pivot, id: '3' }))
  assert.ok(A.changeAnalysis(sheet, sheet.analyses[3]))
  assert.ok(A.changeAnalysis(sheet, undefined, spec))
  assert.equal(sheet.analyses.length, 64)
})

test('model recipes retain ordered predictors and references across serialization, with independent offset and no weights or groups', () => {
  const model = { family: 'linear', factors: { B: 'މާލެ', C: 'North' }, offset: 'F', interactions: [{ left: 'B', right: 'D' }] }
  const fit = A.analysisSpec({ ...pivot, method: 'model', values: ['A', 'B', 'C', 'D'], model, weight: 'E' })
  assert.equal(A.analysisProblem(fit), '')
  assert.deepEqual(A.numericFields(fit), ['A', 'D', 'F'])
  assert.deepEqual(fit.groups, [])
  assert.equal(fit.weight, undefined)
  assert.equal(A.analysisSpec({ ...fit, method: 'summary' }).model, undefined)
  assert.equal(A.recipeKey(fit), A.recipeKey({ ...fit, model: { ...model, factors: { C: 'North', B: 'މާލެ' } } }))
  for (const edit of [{ family: 'poisson' }, { family: 'binomial' }, { offset: 'E' }, { factors: { B: 'Other' } }, { interactions: [] }]) {
    const changed = { ...fit, model: { ...model, ...edit } }
    assert.equal(A.analysisProblem(changed), '')
    assert.notEqual(A.recipeKey(changed), A.recipeKey(fit))
  }
  assert.equal(A.supported({ ...fit, model: { family: 'unknown' } }), false)
  for (const [edit, message] of [
    [{ factors: { C: ' ' } }, /reference label/], [{ factors: { C: 'މ'.repeat(65) } }, /reference label/],
    [{ factors: { A: 'North' } }, /predictors/], [{ offset: 'A' }, /one role/], [{ offset: 'G' }, /instead of G/],
    [{ interactions: [{ left: 'A', right: 'B' }] }, /interactions/],
    [{ interactions: [...model.interactions, { left: 'D', right: 'B' }] }, /interactions/],
  ]) assert.match(A.analysisProblem({ ...fit, model: { ...model, ...edit } }), message)
  assert.equal(A.metricLabel('pearson', 'model'), 'Pearson sum of squares')
  assert.equal(A.metricLabel('pearson', 'correlation'), 'Pearson r')
})

test('crosstabs use two categories, separate groups and frequency weights, correlations use numeric values', () => {
  const tab = A.analysisSpec({ ...pivot, method: 'crosstab', values: ['B', 'C'], weight: 'D' })
  assert.deepEqual(A.numericFields(tab), ['D'])
  assert.deepEqual(tab.groups, ['A'])
  assert.equal(tab.weightMeaning, 'frequency')
  assert.equal(A.analysisProblem(tab), '')
  assert.match(A.analysisProblem({ ...tab, weight: 'A' }), /one role/)
  for (const values of [[], ['B'], ['B', 'C', 'E']]) assert.match(A.analysisProblem({ ...tab, values }), /category/)
  const pair = A.analysisSpec({ ...tab, method: 'correlation' })
  assert.deepEqual(A.numericFields(pair), ['B', 'C', 'D'])
  assert.notEqual(A.recipeKey(pair), A.recipeKey({ ...pair, weight: '' }))
  assert.equal(A.supported({ ...pair, weightMeaning: 'survey' }), false)
  assert.equal(A.recipeKey(spec), A.recipeKey({ ...spec, weightMeaning: 'frequency', quantileMethod: 'type7', whiskerRule: '1.5iqr' }))
  const week = { ...pivot, dateBins: { B: 'week' } }
  assert.notEqual(A.recipeKey(week), A.recipeKey({ ...week, dateBins: { B: 'day' } }))
})

test('forecast recipes normalize model-specific options, validate bounds, round-trip undoably, and accept full-fit drill source counts', () => {
  const baseForecast = {
    id: 'fc-1', schema: 1, method: 'forecast', range: 'A1:B261', headers: 'first',
    values: ['A', 'B'],
    forecast: {
      model: 'smoothing', grain: 'day', duplicates: 'reject', gaps: 'reject',
      horizon: 6, origins: 6, step: 2, lags: 6, alpha: 0.4, season: 7, p: 1, d: 1, q: 1,
    },
    sourceVersion: 3, sourceHash: 'fp-fc',
  }
  const normalized = A.analysisSpec({ ...baseForecast, groups: ['C'], weight: 'D', columns: ['E'], model: { family: 'linear' } })
  assert.deepEqual(normalized.groups, [])
  assert.equal(normalized.weight, undefined)
  assert.equal(normalized.columns, undefined)
  assert.equal(normalized.model, undefined)
  assert.deepEqual(normalized.values, ['A', 'B'])
  assert.equal(normalized.forecast.alpha, 0.4)
  assert.equal(normalized.forecast.season, undefined)
  assert.equal(normalized.forecast.p, undefined)
  assert.equal(A.supported(normalized), true)
  assert.equal(A.analysisProblem(normalized), '')
  assert.deepEqual(A.numericFields(normalized), ['A', 'B'])
  assert.equal(A.metricLabel('forecast'), 'Forecast')

  // All 4 models normalize and validate cleanly.
  const naive = A.analysisSpec({ ...baseForecast, forecast: { ...baseForecast.forecast, model: 'naive' } })
  assert.equal(naive.forecast.alpha, undefined)
  assert.equal(A.analysisProblem(naive), '')

  const seasonal = A.analysisSpec({ ...baseForecast, forecast: { ...baseForecast.forecast, model: 'seasonalNaive', season: 7 } })
  assert.equal(seasonal.forecast.season, 7)
  assert.equal(seasonal.forecast.alpha, undefined)
  assert.equal(A.analysisProblem(seasonal), '')

  const arima = A.analysisSpec({ ...baseForecast, forecast: { ...baseForecast.forecast, model: 'arima', p: 0, d: 1, q: 0 } })
  assert.equal(A.analysisProblem(arima), '')
  // Omitted zero ARIMA orders from Go JSON round-trip to the exact same recipeKey.
  const arimaOmitted = { ...arima, forecast: { model: 'arima', grain: 'day', duplicates: 'reject', gaps: 'reject', horizon: 6, origins: 6, step: 2, lags: 6, d: 1 } }
  assert.equal(A.recipeKey(arima), A.recipeKey(arimaOmitted))
  assert.notEqual(A.recipeKey(arima), A.recipeKey({ ...arima, forecast: { ...arima.forecast, q: 1 } }))
  assert.notEqual(A.recipeKey(normalized), A.recipeKey({ ...normalized, values: ['B', 'A'] }))

  // Unsupported forecast options are rejected by supported().
  assert.equal(A.supported({ ...normalized, forecast: undefined }), false)
  assert.equal(A.supported({ ...normalized, forecast: { ...normalized.forecast, model: 'prophet' } }), false)
  assert.equal(A.supported({ ...normalized, forecast: { ...normalized.forecast, grain: 'minute' } }), false)
  assert.equal(A.supported({ ...normalized, forecast: { ...normalized.forecast, duplicates: 'last' } }), false)
  assert.equal(A.supported({ ...normalized, forecast: { ...normalized.forecast, gaps: 'linear' } }), false)

  // Validation bounds match internal/spreadsheets/analysis_forecast.go.
  for (const [overrides, pattern] of [
    [{ values: ['A'] }, /time field and one outcome/],
    [{ values: ['A', 'A'] }, /one role/],
    [{ values: ['A', 'C'] }, /instead of C/],
    [{ forecast: { ...normalized.forecast, model: 'auto' } }, /forecast model/],
    [{ forecast: { ...normalized.forecast, grain: 'decade' } }, /calendar grain/],
    [{ forecast: { ...normalized.forecast, duplicates: 'first' } }, /duplicate policy/],
    [{ forecast: { ...normalized.forecast, gaps: 'zero' } }, /gap policy/],
    [{ forecast: { ...normalized.forecast, horizon: 0 } }, /1–365/],
    [{ forecast: { ...normalized.forecast, horizon: 366 } }, /1–365/],
    [{ forecast: { ...normalized.forecast, origins: 0 } }, /1–512/],
    [{ forecast: { ...normalized.forecast, origins: 513 } }, /1–512/],
    [{ forecast: { ...normalized.forecast, step: 0 } }, /step/],
    [{ forecast: { ...normalized.forecast, lags: 0 } }, /1–256/],
    [{ forecast: { ...normalized.forecast, lags: 257 } }, /1–256/],
    [{ forecast: { ...normalized.forecast, origins: 500, horizon: 101 } }, /50,000/],
    [{ forecast: { ...normalized.forecast, origins: 100, step: 1100, horizon: 10 } }, /100,000/],
    [{ forecast: { ...seasonal.forecast, season: 1 } }, /season length/],
    [{ forecast: { ...normalized.forecast, alpha: 0 } }, /alpha/],
    [{ forecast: { ...normalized.forecast, alpha: 1.1 } }, /alpha/],
    [{ forecast: { ...normalized.forecast, alpha: Number.NaN } }, /alpha/],
    [{ forecast: { ...arima.forecast, p: 2 } }, /ARIMA orders/],
    [{ forecast: { ...arima.forecast, d: -1 } }, /ARIMA orders/],
    [{ forecast: { ...arima.forecast, q: 3 } }, /ARIMA orders/],
  ]) {
    assert.match(A.analysisProblem({ ...normalized, ...overrides }), pattern)
  }

  // Save, update, delete, undo/redo lifecycle via changeAnalysis.
  const sheet = W.newSheet('Series')
  const wb = { active: 0, sheets: [sheet] }
  const saved = W.structural(wb, book => A.changeAnalysis(book.sheets[0], undefined, normalized))
  assert.deepEqual(saved.wb.sheets[0].analyses, [normalized])
  const updated = W.structural(saved.wb, book => A.changeAnalysis(book.sheets[0], normalized, arima))
  assert.deepEqual(updated.wb.sheets[0].analyses, [arima])
  const undone = W.applyPatch(updated.wb, updated.patch, false)
  assert.deepEqual(undone.sheets[0].analyses, [normalized])

  // validatePage accepts forecast drill-through where sourceCount (259 full-fit rows) != row.count (5 validation targets).
  const metrics = { mae: 1.2, rmse: 1.5, coverage80: 0.8, coverage95: 1 }
  const makeRow = (h) => ({
    field: 'B', other: 'A', metric: 'forecast', estimate: 10 + h, status: 'ok', count: 5, missing: 1,
    forecast: {
      horizon: h, time: `2024-09-2${h}T00:00:00Z`, naive: 10, lower80: 9, upper80: 11 + h, lower95: 8, upper95: 12 + h,
      modelScore: metrics, naiveScore: metrics,
      ...(h === 1 ? { historyCount: 260, history: [{ time: '2024-09-20T00:00:00Z', value: 10, imputed: false }] } : {}),
    },
  })
  const rows = [1, 2, 3, 4, 5, 6].map(makeRow)
  const serverSpec = { ...normalized, sourceVersion: 3, sourceHash: 'fp-fc' }
  const pageResult = {
    id: 'book', sheet: 'Series', version: 3, previewHash: 'fc-hash', spec: serverSpec,
    offset: 0, total: 6,
    profile: { fingerprint: 'fp-fc', firstRow: 2, rows: 260 },
    results: rows,
    sourceCount: 259,
    sourceRows: Array.from({ length: 59 }, (_, i) => 202 + i),
  }
  const expected = { id: 'book', sheet: 'Series', version: 3, offset: 0, resultIndex: 0, sourceOffset: 200, key: A.recipeKey(normalized), hash: 'fc-hash' }
  A.validatePage(pageResult, expected)
  assert.throws(() => A.validatePage({ ...pageResult, sourceCount: 0, sourceRows: [] }, { ...expected, sourceOffset: 0 }), /source rows/)
  assert.throws(() => A.validatePage({ ...pageResult, sourceCount: 261, sourceRows: Array.from({ length: 61 }, (_, i) => 202 + i) }, expected), /source rows/)
  assert.throws(() => A.validatePage({ ...pageResult, results: rows.slice().reverse() }, { ...expected, resultIndex: undefined, sourceOffset: undefined }), /out of order/)
})

test('hypothesis testing recipes normalize, validate all 8 tests, preserve recipeKey, and support long paired drill-through', () => {
  const baseWelch = {
    id: 'hyp-1', schema: 1, method: 'hypothesis', range: 'A1:D40', headers: 'first',
    groups: ['A'], values: ['B'],
    inference: { test: 'welch_t', alternative: 'two.sided', adjust: 'none', alpha: 0.05, resamples: 0, seed: 0 },
    sourceVersion: 4, sourceHash: 'fp-hyp',
  }
  const normalized = A.analysisSpec({ ...baseWelch, weight: 'D', columns: ['C'], model: { family: 'linear' } })
  assert.equal(normalized.weight, undefined)
  assert.equal(normalized.columns, undefined)
  assert.equal(normalized.model, undefined)
  assert.equal(A.supported(normalized), true)
  assert.equal(A.analysisProblem(normalized), '')
  assert.deepEqual(A.numericFields(normalized), ['B'])
  assert.equal(A.metricLabel('anova_contrast', 'hypothesis'), 'ANOVA contrast (Welch)')
  assert.equal(A.statusLabel('insufficient'), 'Insufficient data')

  // Wide Welch, Long Paired, Wide ANOVA, Chi-square, Fisher exact
  const wideWelch = A.analysisSpec({ ...baseWelch, groups: [], values: ['B', 'C'] })
  assert.equal(A.analysisProblem(wideWelch), '')

  const longPaired = A.analysisSpec({
    ...baseWelch, groups: ['B'], values: ['C'],
    inference: { test: 'paired_t', alternative: 'greater', adjust: 'none', alpha: 0.05, pairId: 'A', resamples: 500, seed: 42 },
  })
  assert.equal(A.analysisProblem(longPaired), '')
  assert.equal(longPaired.inference.pairId, 'A')
  assert.equal(longPaired.inference.resamples, 500)
  assert.equal(longPaired.inference.seed, 42)

  const anova = A.analysisSpec({
    ...baseWelch, groups: ['A'], values: ['B'],
    inference: { test: 'anova', alternative: 'two.sided', adjust: 'holm', alpha: 0.05 },
  })
  assert.equal(A.analysisProblem(anova), '')
  // Omitted postHoc from Go JSON round-trips to same recipeKey as postHoc: true
  assert.equal(A.recipeKey(anova), A.recipeKey({ ...anova, inference: { ...anova.inference, postHoc: true } }))
  assert.notEqual(A.recipeKey(anova), A.recipeKey({ ...anova, inference: { ...anova.inference, postHoc: false } }))

  const chiSq = A.analysisSpec({
    ...baseWelch, groups: ['C'], values: ['A', 'B'],
    inference: { test: 'chi_square', alternative: 'two.sided', adjust: 'bh', alpha: 0.05 },
  })
  assert.equal(A.analysisProblem(chiSq), '')
  assert.deepEqual(A.numericFields(chiSq), [])

  const fisher = A.analysisSpec({
    ...baseWelch, groups: [], values: ['A', 'B'],
    inference: { test: 'fisher_exact', alternative: 'two.sided', adjust: 'none', alpha: 0.05 },
  })
  assert.equal(A.analysisProblem(fisher), '')
  assert.deepEqual(A.numericFields(fisher), [])

  // Unsupported hypothesis options rejected by supported()
  assert.equal(A.supported({ ...normalized, inference: undefined }), false)
  assert.equal(A.supported({ ...normalized, inference: { test: 'kruskal' } }), false)
  assert.equal(A.supported({ ...normalized, inference: { test: 'welch_t', alternative: 'both' } }), false)
  assert.equal(A.supported({ ...normalized, inference: { test: 'welch_t', adjust: 'bonferroni' } }), false)

  // Validation matches internal/spreadsheets/analysis_inference.go
  for (const [overrides, pattern] of [
    [{ weight: 'D' }, /frequency weights/],
    [{ inference: { test: 'anova', alternative: 'less', alpha: 0.05, adjust: 'holm' } }, /two-sided/],
    [{ inference: { test: 'chi_square', alternative: 'greater', alpha: 0.05, adjust: 'none' }, values: ['A', 'B'], groups: [] }, /two-sided/],
    [{ inference: { test: 'welch_t', alpha: 1, adjust: 'none' } }, /strictly between 0 and 1/],
    [{ inference: { test: 'welch_t', alpha: 0, adjust: 'none' } }, /strictly between 0 and 1/],
    [{ inference: { test: 'welch_t', pairId: 'C', alpha: 0.05, adjust: 'none' } }, /Pair ID is only supported/],
    [{ inference: { test: 'welch_t', postHoc: true, alpha: 0.05, adjust: 'none' } }, /Post-hoc/],
    [{ inference: { test: 'welch_t', resamples: 50, alpha: 0.05, adjust: 'none' } }, /100 and 10000/],
    [{ inference: { test: 'welch_t', resamples: 0, seed: 7, alpha: 0.05, adjust: 'none' } }, /resamples/],
    [{ groups: [], values: ['B'] }, /2 value columns/],
    [{ groups: ['B'], values: ['C'], inference: { test: 'paired_t', alpha: 0.05, adjust: 'none' } }, /Pair ID/],
    [{ groups: ['B'], values: ['C'], inference: { test: 'paired_t', pairId: 'B', alpha: 0.05, adjust: 'none' } }, /one role/],
    [{ groups: ['B'], values: ['C'], inference: { test: 'paired_t', pairId: 'E', alpha: 0.05, adjust: 'none' } }, /instead of E/],
    [{ groups: [], values: ['A'], inference: { test: 'fisher_exact', alpha: 0.05, adjust: 'none' } }, /2 categorical/],
  ]) {
    assert.match(A.analysisProblem({ ...normalized, ...overrides }), pattern)
  }

  // validatePage accepts long paired drill-through where sourceCount === 2 * row.count
  const serverPaired = { ...longPaired, sourceVersion: 4, sourceHash: 'fp-hyp' }
  const pairedResult = {
    id: 'book', sheet: 'Data', version: 4, previewHash: 'hyp-hash', spec: serverPaired,
    offset: 0, total: 1,
    profile: { fingerprint: 'fp-hyp', firstRow: 2, rows: 39 },
    results: [{
      field: 'C', other: 'Pre - Post', metric: 'paired_t', count: 5, missing: 0, status: 'ok',
      inference: { test: 'paired_t', alternative: 'greater', alpha: 0.05, effectName: 'meanPairedDifference', effect: 2.1, se: 0.5, ciLower: 1.0, statisticName: 't', statistic: 4.2, df1: 4, pValue: 0.007, logP: -4.96, adjustedP: 0.007 },
    }],
    sourceCount: 10,
    sourceRows: [2, 3, 4, 5, 6, 7, 8, 9, 10, 11],
  }
  const expectedPaired = { id: 'book', sheet: 'Data', version: 4, offset: 0, resultIndex: 0, sourceOffset: 0, key: A.recipeKey(longPaired), hash: 'hyp-hash' }
  A.validatePage(pairedResult, expectedPaired)
  assert.throws(() => A.validatePage({ ...pairedResult, sourceCount: 5, sourceRows: [2, 3, 4, 5, 6] }, expectedPaired), /source rows/)
  assert.throws(() => A.validatePage({
    ...pairedResult,
    results: [{ ...pairedResult.results[0], inference: { ...pairedResult.results[0].inference, pValue: Number.NaN } }],
  }, { ...expectedPaired, resultIndex: undefined, sourceOffset: undefined }), /nonfinite/)

  // Undoable save/update/delete lifecycle
  const sheet = W.newSheet('Exp')
  const wb = { active: 0, sheets: [sheet] }
  const saved = W.structural(wb, book => A.changeAnalysis(book.sheets[0], undefined, normalized))
  assert.deepEqual(saved.wb.sheets[0].analyses, [normalized])
  const updated = W.structural(saved.wb, book => A.changeAnalysis(book.sheets[0], normalized, anova))
  assert.deepEqual(updated.wb.sheets[0].analyses, [anova])
  const undone = W.applyPatch(updated.wb, updated.patch, false)
  assert.deepEqual(undone.sheets[0].analyses, [normalized])
})

test('specialist methods (multivariate, survival, mixed) normalize, validate, preserve recipeKey, and validate pages', () => {
  // 1. Multivariate: PCA, K-Means, HClust, Classify
  const pca = A.analysisSpec({
    id: 'mv-pca', schema: 1, method: 'multivariate', range: 'A1:E50', headers: 'first',
    groups: ['E'], weight: 'D', values: ['A', 'B', 'C'],
    multivariate: { task: 'pca', scale: true, clusters: 4, folds: 5 },
    sourceVersion: 5, sourceHash: 'fp-mv',
  })
  assert.deepEqual(pca.groups, [])
  assert.equal(pca.weight, undefined)
  assert.deepEqual(pca.multivariate, { task: 'pca', center: true, scale: true, components: 3 })
  assert.equal(A.supported(pca), true)
  assert.equal(A.analysisProblem(pca), '')
  assert.deepEqual(A.numericFields(pca), ['A', 'B', 'C'])
  assert.equal(A.recipeKey(pca), A.recipeKey({ ...pca, multivariate: { task: 'pca', scale: true } }))

  const cls = A.analysisSpec({
    id: 'mv-cls', schema: 1, method: 'multivariate', range: 'A1:E50', headers: 'first',
    values: ['A', 'B', 'C'],
    multivariate: { task: 'classify', folds: 5, seed: 7, groupFold: 'D', positiveLabel: 'Yes' },
  })
  assert.equal(A.analysisProblem(cls), '')
  assert.deepEqual(A.numericFields(cls), ['B', 'C']) // outcome A excluded from numericFields
  assert.match(A.analysisProblem({ ...cls, multivariate: { ...cls.multivariate, groupFold: 'B' } }), /one role/)
  assert.match(A.analysisProblem({ ...cls, multivariate: { ...cls.multivariate, groupFold: 'F' } }), /instead of F/)

  const hcBad = A.analysisSpec({
    id: 'mv-hc', schema: 1, method: 'multivariate', range: 'A1:D30', values: ['A', 'B'],
    multivariate: { task: 'hclust', clusters: 3, distance: 'manhattan', linkage: 'ward' },
  })
  assert.match(A.analysisProblem(hcBad), /Ward\.D2 linkage requires Euclidean/)
  assert.equal(A.supported({ ...pca, multivariate: { task: 'tsne' } }), false)

  // 2. Survival: Kaplan-Meier & Cox PH
  const km = A.analysisSpec({
    id: 'surv-km', schema: 1, method: 'survival', range: 'A1:D40', headers: 'first',
    groups: ['C'], values: [],
    survival: { task: 'kaplan_meier', time: 'A', event: 'B', timeOrigin: 'Enrollment', alpha: 0.05 },
    sourceVersion: 6, sourceHash: 'fp-km',
  })
  assert.equal(A.supported(km), true)
  assert.equal(A.analysisProblem(km), '')
  assert.deepEqual(A.numericFields(km), ['A', 'B'])
  // Null vs empty values slice from Go JSON yields identical recipeKey
  assert.equal(A.recipeKey(km), A.recipeKey({ ...km, values: null }))
  assert.match(A.analysisProblem({ ...km, survival: { ...km.survival, event: 'A' } }), /distinct/)
  assert.match(A.analysisProblem({ ...km, groups: ['A'] }), /one role/)

  const cox = A.analysisSpec({
    id: 'surv-cox', schema: 1, method: 'survival', range: 'A1:E40', headers: 'first',
    values: ['C', 'D'],
    survival: { task: 'cox', time: 'A', event: 'B', ties: 'efron', alpha: 0.05 },
  })
  assert.equal(A.analysisProblem(cox), '')
  assert.deepEqual(A.numericFields(cox), ['C', 'D', 'A', 'B'])
  assert.match(A.analysisProblem({ ...cox, values: ['A', 'C'] }), /distinct from the time and event/)
  assert.equal(A.supported({ ...cox, survival: { ...cox.survival, ties: 'exact' } }), false)

  // 3. Mixed Effects (LMM)
  const mixed = A.analysisSpec({
    id: 'mx-1', schema: 1, method: 'mixed', range: 'A1:D60', headers: 'first',
    groups: ['A'], values: ['B', 'C'],
    mixed: { estimator: 'reml', alpha: 0.05 },
    sourceVersion: 7, sourceHash: 'fp-mx',
  })
  assert.equal(A.supported(mixed), true)
  assert.equal(A.analysisProblem(mixed), '')
  assert.equal(mixed.mixed.group, 'A')
  assert.deepEqual(A.numericFields(mixed), ['B', 'C'])
  assert.equal(A.recipeKey(mixed), A.recipeKey({ ...mixed, groups: [], mixed: { estimator: 'reml', group: 'A', alpha: 0.05 } }))
  assert.match(A.analysisProblem({ ...mixed, groups: [], mixed: { estimator: 'reml', alpha: 0.05 } }), /clustering group/)
  assert.equal(A.supported({ ...mixed, mixed: { estimator: 'bayesian' } }), false)

  // validatePage accepts mixed sigmaGroup drill where row.count = groups (4) while sourceCount = observations (12)
  const serverMixed = { ...mixed, sourceVersion: 7, sourceHash: 'fp-mx' }
  const mxPayload = {
    estimator: 'reml', outcomeField: 'B', groupField: 'A', alpha: 0.05,
    observations: 12, groups: 4, residualDF: 10, theta: 0.5, sigmaGroup: 1.0, sigmaResidual: 2.0,
    icc: 0.2, isSingular: false, singularTolerance: 1e-5, logLik: -20, criterion: 40, aic: 48, bic: 50,
    fixedEffects: [{ term: '(Intercept)', estimate: 1, se: 0.5, tValue: 2, df: 10, pValue: 0.07, logP: -2.6, ciLower: -0.1, ciUpper: 2.1 }],
    randomEffectsTotal: 4, randomEffects: [],
  }
  const mxResult = {
    id: 'book', sheet: 'Data', version: 7, previewHash: 'mx-hash', spec: serverMixed,
    offset: 0, total: 2,
    profile: { fingerprint: 'fp-mx', firstRow: 2, rows: 59 },
    results: [
      { field: '(Intercept)', other: 'B', metric: 'fixedEffect', estimate: 1, count: 12, missing: 0, status: 'ok', mixed: mxPayload },
      { field: 'A', other: 'B', metric: 'sigmaGroup', estimate: 1, count: 4, missing: 0, status: 'ok' },
    ],
    sourceCount: 12,
    sourceRows: [2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13],
  }
  const expMx = { id: 'book', sheet: 'Data', version: 7, offset: 0, resultIndex: 1, sourceOffset: 0, key: A.recipeKey(mixed), hash: 'mx-hash' }
  A.validatePage(mxResult, expMx)
  assert.throws(() => A.validatePage({ ...mxResult, results: [{ ...mxResult.results[0], mixed: null }, mxResult.results[1]] }, { ...expMx, resultIndex: undefined, sourceOffset: undefined }), /mixed effects/)

  // Undoable save/update/delete lifecycle
  const sheet = W.newSheet('Specialist')
  const wb = { active: 0, sheets: [sheet] }
  const kmSameId = { ...km, id: pca.id }
  const mixedSameId = { ...mixed, id: pca.id }
  const s1 = W.structural(wb, book => A.changeAnalysis(book.sheets[0], undefined, pca))
  const s2 = W.structural(s1.wb, book => A.changeAnalysis(book.sheets[0], pca, kmSameId))
  const s3 = W.structural(s2.wb, book => A.changeAnalysis(book.sheets[0], kmSameId, mixedSameId))
  assert.deepEqual(s3.wb.sheets[0].analyses, [mixedSameId])
  const u1 = W.applyPatch(s3.wb, s3.patch, false)
  assert.deepEqual(u1.sheets[0].analyses, [kmSameId])
  assert.equal(A.statusLabel('notReached'), 'Not reached')
  assert.equal(A.statusLabel('singular'), 'Singular fit')
})
