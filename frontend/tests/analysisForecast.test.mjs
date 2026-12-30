import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, A, F
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-analysis-forecast', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  A = await server.ssrLoadModule('/src/lib/spreadsheets/analysis.ts')
  F = await server.ssrLoadModule('/src/lib/spreadsheets/analysisForecast.ts')
})
after(async () => { await server?.close() })

function makeSpec(overrides = {}) {
  return {
    schema: 1,
    id: 'fc-test',
    method: 'forecast',
    range: 'A1:B200',
    headers: 'first',
    values: ['A', 'B'],
    engine: 'edzet-stats/1',
    sourceVersion: 5,
    sourceHash: 'fp-123',
    forecast: {
      model: 'smoothing',
      grain: 'day',
      duplicates: 'reject',
      gaps: 'reject',
      horizon: 45,
      origins: 8,
      step: 1,
      lags: 6,
      alpha: 0.4,
      ...(overrides.forecast ?? {}),
    },
    ...overrides,
    ...(overrides.forecast ? {
      forecast: {
        model: 'smoothing',
        grain: 'day',
        duplicates: 'reject',
        gaps: 'reject',
        horizon: 45,
        origins: 8,
        step: 1,
        lags: 6,
        alpha: 0.4,
        ...overrides.forecast,
      },
    } : {}),
  }
}

function makeHistory(count, imputedIndices = []) {
  const imputedSet = new Set(imputedIndices)
  const start = Date.UTC(2024, 0, 1)
  return Array.from({ length: count }, (_, i) => ({
    time: new Date(start + i * 86_400_000).toISOString().replace('.000Z', 'Z'),
    value: 100 + i * 0.5 + (i % 4),
    imputed: imputedSet.has(i),
  }))
}

function makeHorizonRow(horizon, {
  history = null,
  historyCount = 0,
  acf = null,
  pacf = null,
  modelMae = 2.0,
  naiveMae = 3.0,
  collapsed = false,
  estimate = 120 + horizon,
  naive = 119,
  count = 7,
  missing = 1,
} = {}) {
  const start = Date.UTC(2024, 5, 1)
  const time = new Date(start + (horizon - 1) * 86_400_000).toISOString().replace('.000Z', 'Z')
  const spread80 = collapsed ? 0 : 2 + horizon * 0.25
  const spread95 = collapsed ? 0 : 3.5 + horizon * 0.4
  return {
    field: 'B',
    other: 'A',
    metric: 'forecast',
    estimate,
    status: 'ok',
    count,
    missing,
    forecast: {
      horizon,
      time,
      naive,
      lower80: estimate - spread80,
      upper80: estimate + spread80,
      lower95: estimate - spread95,
      upper95: estimate + spread95,
      modelScore: { mae: modelMae, rmse: modelMae * 1.2, coverage80: 0.85, coverage95: 0.95 },
      naiveScore: { mae: naiveMae, rmse: naiveMae * 1.25, coverage80: 0.75, coverage95: 0.9 },
      ...(horizon === 1 && history ? { historyCount: historyCount || history.length, history } : {}),
      ...(horizon === 1 && acf ? { residualACF: acf } : {}),
      ...(horizon === 1 && pacf ? { residualPACF: pacf } : {}),
    },
  }
}

function makeResultPage(spec, allRows, offset, limit = 20, extra = {}) {
  return {
    id: 'doc-1',
    sheet: 'Sales',
    version: 5,
    previewHash: 'hash-abc',
    spec,
    profile: { fingerprint: 'fp-123', firstRow: 2, rows: 199, header: true },
    results: allRows.slice(offset, offset + limit),
    total: allRows.length,
    offset,
    warnings: [],
    ...extra,
  }
}

test('hydrateForecastOptions preserves saved ARIMA zeros and fills UI defaults only for inactive parameters', () => {
  const fresh = F.hydrateForecastOptions(null)
  assert.equal(fresh.model, 'smoothing')
  assert.equal(fresh.alpha, 0.4)
  assert.equal(fresh.grain, 'day')

  const savedArima = { model: 'arima', grain: 'month', duplicates: 'mean', gaps: 'carry', horizon: 12, origins: 4, step: 1, lags: 6, d: 1 }
  const hydrated = F.hydrateForecastOptions(savedArima)
  assert.equal(hydrated.p, 0)
  assert.equal(hydrated.d, 1)
  assert.equal(hydrated.q, 0)
  // Does not break recipeKey parity with the saved recipe.
  const specSaved = makeSpec({ forecast: savedArima })
  const specHydrated = makeSpec({ forecast: hydrated })
  assert.equal(A.recipeKey(specSaved), A.recipeKey(specHydrated))
})

test('loadForecastHorizons collects 45 horizons sequentially across 3 pages and reports ordered progress', async () => {
  const spec = makeSpec({ forecast: { horizon: 45 } })
  const history = makeHistory(30)
  const allRows = Array.from({ length: 45 }, (_, i) => makeHorizonRow(i + 1, { history: i === 0 ? history : null }))
  const page0 = makeResultPage(spec, allRows, 0, 20)
  const calls = []
  const progress = []

  const collected = await F.loadForecastHorizons(
    page0,
    (offset, limit) => {
      calls.push({ offset, limit })
      return Promise.resolve(makeResultPage(spec, allRows, offset, limit))
    },
    {
      limit: 20,
      onProgress: (loaded, total) => progress.push([loaded, total]),
    },
  )

  assert.equal(collected.length, 45)
  assert.deepEqual(calls, [{ offset: 20, limit: 20 }, { offset: 40, limit: 20 }])
  assert.deepEqual(progress, [[20, 45], [40, 45], [45, 45]])
  assert.deepEqual(collected.map(r => r.forecast.horizon), Array.from({ length: 45 }, (_, i) => i + 1))

  // Single-page forecast does not make extra fetches.
  const smallSpec = makeSpec({ forecast: { horizon: 6 } })
  const smallRows = Array.from({ length: 6 }, (_, i) => makeHorizonRow(i + 1, { history: i === 0 ? history : null }))
  let extraCalls = 0
  const small = await F.loadForecastHorizons(
    makeResultPage(smallSpec, smallRows, 0, 20),
    () => { extraCalls++; return Promise.resolve(makeResultPage(smallSpec, smallRows, 0, 20)) },
  )
  assert.equal(extraCalls, 0)
  assert.equal(small.length, 6)

  // Starting from base.offset > 0 re-fetches starting at offset 0 so H1 history is preserved.
  const page1Base = makeResultPage(spec, allRows, 20, 20)
  const reCalls = []
  const reCollected = await F.loadForecastHorizons(
    page1Base,
    (offset, limit) => {
      reCalls.push(offset)
      return Promise.resolve(makeResultPage(spec, allRows, offset, limit))
    },
    { limit: 20 },
  )
  assert.deepEqual(reCalls, [0, 20, 40])
  assert.equal(reCollected.length, 45)
  assert.equal(reCollected[0].forecast.history.length, 30)
})

test('loadForecastHorizons rejects stale hash, version, spec, offset, or out-of-order horizons and never publishes partial results', async () => {
  const spec = makeSpec({ forecast: { horizon: 25 } })
  const history = makeHistory(20)
  const allRows = Array.from({ length: 25 }, (_, i) => makeHorizonRow(i + 1, { history: i === 0 ? history : null }))
  const page0 = makeResultPage(spec, allRows, 0, 20)

  const corruptPages = [
    makeResultPage(spec, allRows, 20, 20, { previewHash: 'stale-hash' }),
    makeResultPage(spec, allRows, 20, 20, { version: 6 }),
    makeResultPage(spec, allRows, 20, 20, { sheet: 'Other' }),
    makeResultPage(spec, allRows, 20, 20, { id: 'doc-2' }),
    makeResultPage(spec, allRows, 20, 20, { spec: makeSpec({ forecast: { horizon: 25, alpha: 0.7 } }) }),
    makeResultPage(spec, allRows, 20, 20, { offset: 19 }),
    makeResultPage(spec, allRows, 20, 20, { total: 24 }),
    makeResultPage(spec, allRows, 20, 20, { results: [] }),
    {
      ...makeResultPage(spec, allRows, 20, 20),
      results: [allRows[20], { ...allRows[21], forecast: { ...allRows[21].forecast, horizon: 99 } }, ...allRows.slice(22)],
    },
  ]

  for (const bad of corruptPages) {
    await assert.rejects(
      () => F.loadForecastHorizons(page0, () => Promise.resolve(bad), { limit: 20 }),
      /Preview again/,
    )
  }

  // Missing history on horizon 1 is rejected.
  const noHistoryRows = allRows.map((r, i) => i === 0 ? { ...r, forecast: { ...r.forecast, history: [] } } : r)
  assert.throws(() => F.mergeForecastPage(page0, makeResultPage(spec, noHistoryRows, 0, 20), []), /history is incomplete/)
})

test('loadForecastHorizons stops cleanly on cancellation without returning partial horizons', async () => {
  const spec = makeSpec({ forecast: { horizon: 45 } })
  const history = makeHistory(20)
  const allRows = Array.from({ length: 45 }, (_, i) => makeHorizonRow(i + 1, { history: i === 0 ? history : null }))
  const page0 = makeResultPage(spec, allRows, 0, 20)

  let cancelled = false
  let opCancelled = false
  let activeOp
  const promise = F.loadForecastHorizons(
    page0,
    (offset, limit) => {
      let resolve
      const p = new Promise(r => { resolve = r })
      p.cancel = () => { opCancelled = true; resolve(makeResultPage(spec, allRows, offset, limit)) }
      return p
    },
    {
      limit: 20,
      isCancelled: () => cancelled,
      onOperation: op => { activeOp = op },
    },
  )

  await new Promise(r => setTimeout(r, 5))
  assert.ok(activeOp)
  cancelled = true
  activeOp.cancel()
  const result = await promise
  assert.equal(opCancelled, true)
  assert.equal(result, undefined)
})

test('buildForecastScene handles imputed markers, truncated last-128 history, collapsed bands, and single horizon', () => {
  const history = makeHistory(128, [10, 42, 125])
  const rows = Array.from({ length: 6 }, (_, i) => makeHorizonRow(i + 1, {
    history: i === 0 ? history : null,
    historyCount: 260,
  }))
  const scene = F.buildForecastScene(rows, 'day')
  assert.equal(scene.historyShown, 128)
  assert.equal(scene.historyTotal, 260)
  assert.equal(scene.truncatedHistory, true)
  assert.equal(scene.imputedCount, 3)
  assert.deepEqual(scene.imputedPoints.map(p => p.index), [10, 42, 125])
  assert.equal(scene.collapsedBands, false)
  assert.equal(scene.singleHorizon, false)
  assert.ok(scene.band95Path.startsWith('M') && scene.band95Path.endsWith('Z'))
  assert.ok(scene.band80Path.startsWith('M') && scene.band80Path.endsWith('Z'))
  assert.ok(scene.historyPath.startsWith('M'))
  assert.ok(scene.modelPath.startsWith('M'))
  assert.ok(scene.naivePath.startsWith('M'))
  assert.ok(scene.yTicks.length >= 2)
  assert.ok(scene.xTicks.length >= 2)

  // Flat series with zero-variance collapsed bands must produce finite coordinates and collapsedBands=true.
  const flatHistory = makeHistory(12).map(p => ({ ...p, value: 42 }))
  const flatRows = [1, 2, 3].map(h => makeHorizonRow(h, {
    history: h === 1 ? flatHistory : null,
    estimate: 42,
    naive: 42,
    collapsed: true,
  }))
  const flatScene = F.buildForecastScene(flatRows, 'day')
  assert.equal(flatScene.collapsedBands, true)
  assert.ok(flatScene.yMin < 42 && flatScene.yMax > 42)
  assert.ok(flatScene.futurePoints.every(p => Number.isFinite(p.x) && Number.isFinite(p.yEstimate) && p.yLower95 === p.yUpper95))

  // Single horizon H=1 produces valid scene with empty polygon paths (rendered as vertical bars).
  const singleScene = F.buildForecastScene([makeHorizonRow(1, { history: makeHistory(10) })], 'month')
  assert.equal(singleScene.singleHorizon, true)
  assert.equal(singleScene.band95Path, '')
  assert.equal(singleScene.band80Path, '')
  assert.equal(singleScene.futurePoints.length, 1)
  assert.ok(Number.isFinite(singleScene.futurePoints[0].yUpper95))
})

test('buildResidualCorrelogram preserves defined lags and never replaces missing correlogram with zeros', () => {
  const defined = F.buildResidualCorrelogram({
    historyCount: 100,
    residualACF: [1, 0.35, -0.12, 0.08],
    residualPACF: [1, 0.35, -0.25, 0.04],
  }, [])
  assert.equal(defined.available, true)
  assert.equal(defined.lagCount, 3)
  assert.deepEqual(defined.lag0, { acf: 1, pacf: 1 })
  assert.ok(Math.abs(defined.bound - 0.196) < 1e-9)
  assert.equal(defined.bars[0].lag, 1)
  assert.equal(defined.bars[0].acfExceeds, true)
  assert.equal(defined.bars[1].acfExceeds, false)
  assert.equal(defined.bars[1].pacfExceeds, true)

  const missing = F.buildResidualCorrelogram(
    { historyCount: 24, residualACF: null, residualPACF: null },
    ['correlation undefined for constant series'],
  )
  assert.equal(missing.available, false)
  assert.deepEqual(missing.bars, [])
  assert.match(missing.reason, /constant series/)

  const partial = F.buildResidualCorrelogram({ historyCount: 24, residualACF: [1], residualPACF: [1] }, [])
  assert.equal(partial.available, false)
  assert.deepEqual(partial.bars, [])
})

test('buildForecastComparison visibly reports beats, ties, and trails without hiding losses or ties', () => {
  const rows = [
    makeHorizonRow(1, { modelMae: 1.5, naiveMae: 2.5, count: 6, missing: 0 }),
    makeHorizonRow(2, { modelMae: 2.0, naiveMae: 2.0, count: 5, missing: 1 }),
    makeHorizonRow(3, { modelMae: 4.5, naiveMae: 3.0, count: 5, missing: 1 }),
  ]
  const summary = F.buildForecastComparison(rows, 'smoothing')
  assert.equal(summary.horizons, 3)
  assert.equal(summary.beatsCount, 1)
  assert.equal(summary.tiesCount, 1)
  assert.equal(summary.trailsCount, 1)
  assert.equal(summary.totalObserved, 16)
  assert.equal(summary.totalSkipped, 2)
  assert.deepEqual(summary.rows.map(r => r.verdict), ['beats', 'ties', 'trails'])
  assert.deepEqual(summary.rows.map(r => r.verdictLabel), ['Beats naïve', 'Ties naïve', 'Trails naïve'])
  // Mean model MAE = 8/3 = 2.6667 > mean naive MAE = 7.5/3 = 2.5 -> trails overall!
  assert.equal(summary.overallVerdict, 'trails')
  assert.equal(summary.overallLabel, 'Trails naïve')

  // Formatting helpers across all calendar grains.
  assert.equal(F.formatForecastTime('2024-07-01T00:00:00Z', 'year'), '2024')
  assert.equal(F.formatForecastTime('2024-07-01T00:00:00Z', 'quarter'), '2024 Q3')
  assert.equal(F.formatForecastTime('2024-07-01T00:00:00Z', 'month'), '2024-07')
  assert.equal(F.formatForecastTime('2024-07-01T00:00:00Z', 'week'), '2024-07-01')
  assert.equal(F.formatForecastTime('2024-07-01T00:00:00Z', 'day'), '2024-07-01')
  assert.equal(F.formatForecastTime('2024-07-01T14:00:00Z', 'hour'), '2024-07-01 14:00')
  assert.equal(F.formatCoverage(0.83333), '83.3%')
  assert.equal(F.formatCoverage(1), '100%')
  assert.equal(F.formatForecastValue(-0), '0')
})
