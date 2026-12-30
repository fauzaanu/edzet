import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
let server, D

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-dashboard', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  D = await server.ssrLoadModule('/src/lib/spreadsheets/dashboard.ts')
})

after(async () => {
  await server?.close()
})

test('selection merge, toggles, reset, and defaults immutability', () => {
  const defaults = Object.freeze({
    slicers: Object.freeze({
      region: [{ kind: 'text', text: 'Malé' }],
    }),
    timelines: Object.freeze({
      period: { startDate: '2026-01-01', endDate: '2026-06-30' },
    }),
    ranges: Object.freeze({
      amount: { min: 100, max: 5000 },
    }),
  })
  const defaultsSnapshot = JSON.stringify(defaults)

  // Unmodified merge equals defaults
  const base = D.mergeSelection(defaults, undefined)
  assert.equal(D.isSelectionModified(defaults, base), false)

  // Multi-select slicer toggle adds a second typed value without mutating inputs
  const withSecond = D.toggleSlicerValue(base, 'region', { kind: 'text', text: 'Addu' }, true)
  assert.equal(D.isSelectionModified(defaults, withSecond), true)
  assert.equal(withSecond.slicers.region.length, 2)
  assert.equal(JSON.stringify(defaults), defaultsSnapshot)

  // Single-select slicer replaces previous value and clicking same value clears it
  const single = D.toggleSlicerValue(withSecond, 'region', { kind: 'number', num: 42 }, false)
  assert.deepEqual(single.slicers.region, [{ kind: 'number', num: 42 }])
  const cleared = D.toggleSlicerValue(single, 'region', { kind: 'number', num: 42 }, false)
  assert.deepEqual(cleared.slicers.region, [])
  assert.equal(D.isSelectionModified(defaults, cleared), true)

  // Timeline and numeric range updates preserve immutability
  const withTimeline = D.setTimelineRange(base, 'period', '2026-02-01', '2026-05-31')
  assert.equal(withTimeline.timelines.period.startDate, '2026-02-01')
  assert.equal(withTimeline.timelines.period.endDate, '2026-05-31')
  assert.equal(D.isSelectionModified(defaults, withTimeline), true)

  const withRange = D.setNumericRange(withTimeline, 'amount', 250, 4000)
  assert.deepEqual(withRange.ranges.amount, { min: 250, max: 4000 })

  // Cross-filter brush toggles on and off cleanly
  const brushed = D.toggleBrushKey(withRange, 'chart-1', 'Region', { kind: 'text', text: 'Malé' }, 'atoll-male')
  assert.deepEqual(brushed.brushes['chart-1'].values, [{ kind: 'text', text: 'Malé' }])
  assert.deepEqual(brushed.brushes['chart-1'].entityIds, ['atoll-male'])
  const unbrushed = D.toggleBrushKey(brushed, 'chart-1', 'Region', { kind: 'text', text: 'Malé' }, 'atoll-male')
  assert.deepEqual(unbrushed.brushes['chart-1'].values, [])

  // Reset restores defaults without mutating saved defaults
  const resetReq = D.resetSelection()
  assert.equal(resetReq.reset, true)
  const restored = D.mergeSelection(defaults, resetReq)
  assert.equal(D.isSelectionModified(defaults, restored), false)
  assert.deepEqual(restored.slicers.region, [{ kind: 'text', text: 'Malé' }])

  const directReset = D.resetSelection(defaults)
  assert.equal(D.isSelectionModified(defaults, directReset), false)

  // Private controls are stripped when promoting session filters to defaults
  const sanitized = D.sanitizeSelectionForDefaults(
    {
      slicers: {
        region: [{ kind: 'text', text: 'Addu' }],
        private_slicer: [{ kind: 'bool', bool: true }],
      },
    },
    ['private_slicer'],
  )
  assert.deepEqual(sanitized.slicers, { region: [{ kind: 'text', text: 'Addu' }] })
  assert.equal(JSON.stringify(defaults), defaultsSnapshot)
})

test('detectCrossFilterCycle mirrors Go feedback-loop cycle detection', () => {
  // Empty and DAG (fan-out + diamond) are valid
  assert.equal(D.detectCrossFilterCycle([]).hasCycle, false)
  assert.equal(
    D.detectCrossFilterCycle([
      { id: 'l1', sourcePanelId: 'p1', targetPanelIds: ['p2', 'p3'], field: 'Region', direction: 'oneWay' },
      { id: 'l2', sourcePanelId: 'p2', targetPanelIds: ['p4'], field: 'Region', direction: 'oneWay' },
      { id: 'l3', sourcePanelId: 'p3', targetPanelIds: ['p4'], field: 'Region', direction: 'oneWay' },
    ]).hasCycle,
    false,
  )

  // Single bidirectional link and acyclic bidirectional chain are valid
  assert.equal(
    D.detectCrossFilterCycle([
      { id: 'b1', sourcePanelId: 'p1', targetPanelIds: ['p2'], field: 'Region', direction: 'bidirectional' },
      { id: 'b2', sourcePanelId: 'p2', targetPanelIds: ['p3'], field: 'Region', direction: 'bidirectional' },
    ]).hasCycle,
    false,
  )

  // Self-loop rejected immediately
  const selfLoop = D.detectCrossFilterCycle([
    { id: 'self', sourcePanelId: 'p1', targetPanelIds: ['p1'], field: 'Region', direction: 'oneWay' },
  ])
  assert.equal(selfLoop.hasCycle, true)
  assert.deepEqual(selfLoop.cyclePath, ['p1', 'p1'])
  assert.match(selfLoop.message, /p1 -> p1/)

  // Opposing one-way pair rejected
  const opposing = D.detectCrossFilterCycle([
    { id: 'a', sourcePanelId: 'p1', targetPanelIds: ['p2'], field: 'Region', direction: 'oneWay' },
    { id: 'b', sourcePanelId: 'p2', targetPanelIds: ['p1'], field: 'Region', direction: 'oneWay' },
  ])
  assert.equal(opposing.hasCycle, true)
  assert.deepEqual(opposing.cyclePath, ['p1', 'p2', 'p1'])

  // Duplicate/re-triggering bidirectional + one-way rejected
  const biDup = D.detectCrossFilterCycle([
    { id: 'a', sourcePanelId: 'p1', targetPanelIds: ['p2'], field: 'Region', direction: 'bidirectional' },
    { id: 'b', sourcePanelId: 'p2', targetPanelIds: ['p1'], field: 'Region', direction: 'oneWay' },
  ])
  assert.equal(biDup.hasCycle, true)

  // Multi-hop cycle A -> B -> C -> A rejected with exact cycle path
  const tri = D.detectCrossFilterCycle([
    { id: 'l1', sourcePanelId: 'A', targetPanelIds: ['B'], field: 'Region', direction: 'oneWay' },
    { id: 'l2', sourcePanelId: 'B', targetPanelIds: ['C'], field: 'Region', direction: 'oneWay' },
    { id: 'l3', sourcePanelId: 'C', targetPanelIds: ['A'], field: 'Region', direction: 'oneWay' },
  ])
  assert.equal(tri.hasCycle, true)
  assert.deepEqual(tri.cyclePath, ['A', 'B', 'C', 'A'])
  assert.match(tri.message, /A -> B -> C -> A/)

  // Bidirectional triangle rejected
  const biTri = D.detectCrossFilterCycle([
    { id: 'l1', sourcePanelId: 'A', targetPanelIds: ['B'], field: 'Region', direction: 'bidirectional' },
    { id: 'l2', sourcePanelId: 'B', targetPanelIds: ['C'], field: 'Region', direction: 'bidirectional' },
    { id: 'l3', sourcePanelId: 'C', targetPanelIds: ['A'], field: 'Region', direction: 'bidirectional' },
  ])
  assert.equal(biTri.hasCycle, true)
})

test('gauge distinguishes over_limit, under_limit, ok, and missing without fabricating NaN/Inf', () => {
  const thresholds = [
    { label: 'Low', value: 0, color: '#d07a2c' },
    { label: 'Target', value: 75, color: '#188038' },
  ]

  // Over limit: capped needle + explicit status
  const over = D.formatGauge(
    {
      valueField: 'Utilization',
      aggregate: 'avg',
      value: 124.5,
      min: 0,
      max: 100,
      target: 85,
      normalized: 1.245,
      clampedRatio: 1,
      status: 'over_limit',
      count: 4,
      missing: 0,
    },
    thresholds,
  )
  assert.equal(over.status, 'over_limit')
  assert.equal(over.statusLabel, 'Over limit')
  assert.equal(over.tone, 'danger')
  assert.equal(over.clampedRatio, 1)
  assert.equal(over.needleAngleDeg, 90)
  assert.match(over.warningMessage, /exceeds limit/i)

  // Missing: empty dial (no needle, no clampedRatio), distinct from over_limit
  const miss = D.formatGauge(
    {
      valueField: 'Utilization',
      aggregate: 'avg',
      value: null,
      min: 0,
      max: 100,
      status: 'missing',
      count: 0,
      missing: 3,
    },
    thresholds,
  )
  assert.equal(miss.status, 'missing')
  assert.equal(miss.statusLabel, 'Missing')
  assert.equal(miss.valueText, 'Missing')
  assert.equal(miss.clampedRatio, null)
  assert.equal(miss.needleAngleDeg, null)

  // Under limit: needle capped at 0
  const under = D.formatGauge({
    valueField: 'Margin',
    aggregate: 'avg',
    value: -12,
    min: 0,
    max: 100,
    status: 'under_limit',
    count: 2,
    missing: 0,
  })
  assert.equal(under.status, 'under_limit')
  assert.equal(under.clampedRatio, 0)
  assert.equal(under.needleAngleDeg, -90)

  // Non-finite values are treated safely as missing
  const nonFinite = D.formatGauge({
    valueField: 'Rate',
    aggregate: 'avg',
    value: Number.NaN,
    min: 0,
    max: 100,
    status: 'ok',
    count: 0,
    missing: 1,
  })
  assert.equal(nonFinite.status, 'missing')
  assert.equal(nonFinite.clampedRatio, null)
  assert.doesNotMatch(nonFinite.valueText, /NaN|Inf/i)
})

test('scorecard formats zero-baseline warning without fabricating Inf or NaN', () => {
  const zeroBase = D.formatScorecard({
    valueField: 'Revenue',
    baselineField: 'Prior',
    aggregate: 'sum',
    value: 4200,
    baseline: 0,
    delta: 4200,
    percentDelta: null,
    zeroBaseline: true,
    count: 6,
    missing: 0,
    status: 'ok',
  })
  assert.equal(zeroBase.status, 'ok')
  assert.equal(zeroBase.zeroBaseline, true)
  assert.equal(zeroBase.percentText, null)
  assert.equal(zeroBase.warningBadge, 'Zero baseline')
  assert.equal(zeroBase.deltaText, '+4,200')
  assert.doesNotMatch(JSON.stringify(zeroBase), /Infinity|NaN/)

  // Even if caller passes non-finite percentDelta with baseline 0, formatter guards it
  const guardNonFinite = D.formatScorecard({
    valueField: 'Revenue',
    aggregate: 'sum',
    value: 100,
    baseline: 0,
    delta: 100,
    percentDelta: Number.POSITIVE_INFINITY,
    zeroBaseline: true,
    count: 1,
    missing: 0,
    status: 'ok',
  })
  assert.equal(guardNonFinite.percentText, null)

  // Normal scorecard
  const ok = D.formatScorecard({
    valueField: 'Revenue',
    baselineField: 'Target',
    aggregate: 'sum',
    value: 12500,
    baseline: 10000,
    delta: 2500,
    percentDelta: 25,
    zeroBaseline: false,
    count: 10,
    missing: 0,
    status: 'ok',
  })
  assert.equal(ok.valueText, '12,500')
  assert.equal(ok.deltaText, '+2,500')
  assert.equal(ok.percentText, '+25%')
  assert.equal(ok.warningBadge, null)
  assert.equal(ok.direction, 'up')

  // Missing scorecard
  const miss = D.formatScorecard({
    valueField: 'Revenue',
    aggregate: 'sum',
    value: null,
    count: 0,
    missing: 5,
    status: 'missing',
  })
  assert.equal(miss.status, 'missing')
  assert.equal(miss.valueText, 'Missing')
  assert.equal(miss.warningBadge, 'Missing')
})

test('story playback helpers handle seek, back, bounds, reduced-motion, and camera summary', () => {
  assert.equal(D.storyStepIndex(-3, 4), 0)
  assert.equal(D.storyStepIndex(2, 4), 2)
  assert.equal(D.storyStepIndex(99, 4), 3)
  assert.equal(D.storyStepIndex(1, 0), 0)

  assert.equal(D.nextStoryStep(0, 3), 1)
  assert.equal(D.nextStoryStep(2, 3), 2)
  assert.equal(D.prevStoryStep(2, 3), 1)
  assert.equal(D.prevStoryStep(0, 3), 0)

  // Reduced motion disables auto-play timers
  assert.equal(D.canAutoPlay(false, false), true)
  assert.equal(D.canAutoPlay(true, false), false)
  assert.equal(D.canAutoPlay(false, true), false)
  assert.equal(D.canAutoPlay(true, true), false)

  assert.equal(D.storyStepDurationMs({ id: 's1', durationMs: 2500 }), 2500)
  assert.equal(D.storyStepDurationMs({ id: 's2', durationMs: 0 }, 4000), 4000)

  const camText = D.describeMapCamera({ projection: 'mercator', centerLon: 73.5093, centerLat: 4.1755, zoom: 7.5 })
  assert.match(camText, /mercator/)
  assert.match(camText, /4\.1755/)
  assert.match(camText, /73\.5093/)
  assert.match(camText, /z7\.5/)

  const chips = D.summarizeSelectionChips(
    {
      slicers: { region: [{ kind: 'text', text: 'މާލެ' }] },
      timelines: { period: { startDate: '2026-01-01', endDate: '2026-03-31' } },
    },
    [
      { id: 'region', kind: 'slicer', label: 'Atoll', field: 'Region' },
      { id: 'period', kind: 'timeline', label: 'Quarter', field: 'Date' },
    ],
  )
  assert.equal(chips.length, 2)
  assert.equal(chips[0].label, 'Atoll')
  assert.equal(chips[0].value, 'މާލެ')
  assert.equal(chips[1].label, 'Quarter')

  assert.equal(D.formatAnalysisGroup(['text:މާލެ', 'number:2026']), 'މާލެ / 2026')
  assert.equal(D.formatAnalysisGroup(['empty:']), '(Blank)')
  assert.equal(D.formatAnalysisGroup([], 'Revenue'), 'Revenue')
})
