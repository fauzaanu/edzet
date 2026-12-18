import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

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
