import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  loadAnalysisVisual,
  matrixColumn,
  matrixPair,
  mergeVisualPage,
  scatterPoints,
  visualDrillPage,
  visualGroupKey,
  visualGroupLabel,
  visualGroups,
} from '../src/lib/spreadsheets/analysisMatrix.ts'

function makeBase(overrides = {}) {
  const spec = {
    schema: 1,
    id: 'r1',
    method: 'correlation',
    range: 'A1:E20',
    headers: 'first',
    groups: ['A'],
    values: ['B', 'C'],
    weight: 'D',
    sourceVersion: 4,
    sourceHash: 'fp-1',
    ...(overrides.spec ?? {}),
  }
  return {
    id: 'doc-1',
    sheet: 'Sales',
    version: 4,
    previewHash: 'hash-abc',
    offset: 0,
    total: 45,
    profile: {
      fingerprint: 'fp-1',
      firstRow: 2,
      rows: 19,
      header: true,
      missing: null,
      excluded: null,
      ...(overrides.profile ?? {}),
    },
    results: [
      { group: ['North'], field: 'B', other: 'C', metric: 'pearson', estimate: 0.75, count: 6, missing: 1, status: 'ok' },
      { group: ['North'], field: 'B', other: 'C', metric: 'spearman', estimate: 0.7, count: 6, missing: 1, status: 'ok' },
      { group: ['މާލެ'], field: 'B', other: 'C', metric: 'pearson', estimate: -0.4, count: 5, missing: 0, status: 'ok' },
      { group: ['empty:'], field: 'B', other: 'C', metric: 'pearson', estimate: 0.1, count: 4, missing: 0, status: 'ok' },
    ],
    ...overrides,
    spec,
  }
}

test('frequency histograms exclude missing and zero weights and retain both endpoints', () => {
  const col = matrixColumn([null, -20, 0, 5, 10, 80], [0, 0, 2, 3, 4, null])
  assert.deepEqual(col.positions, [null, null, 0, 0.5, 1, null])
  assert.deepEqual(col.bins, [2, 0, 0, 0, 0, 3, 0, 0, 0, 4])
  assert.equal(col.count, 3)
  assert.equal(col.missing, 2)
  assert.equal(col.frequency, 9)
  assert.deepEqual([col.min, col.max], [0, 10])
})

test('scatter uses pairwise inclusion, all points, separate scales and no replication', () => {
  const x = matrixColumn([1, 2, null, 3, 2], [2, 10, 1, 1, 3])
  const y = matrixColumn([-1e308, 0, 0, null, 1e308])
  const points = []
  assert.equal(scatterPoints(x.positions, y.positions, (a, b) => points.push([a, b])), 3)
  assert.deepEqual(points, [[0, 0], [0.5, 0.5], [0.5, 1]])
  const dense = matrixColumn(Array.from({ length: 50000 }, (_, i) => i))
  assert.equal(scatterPoints(dense.positions, dense.positions), 50000)
})

test('constant and unavailable columns have no invented range', () => {
  const c = matrixColumn([3, 3, null])
  assert.deepEqual(c.positions, [0.5, 0.5, null])
  assert.deepEqual(c.bins, [2])
  const empty = matrixColumn([null, null])
  assert.deepEqual([empty.min, empty.max, empty.bins], [null, null, []])
})

test('symmetric pairs preserve original estimates, statuses, and absolute drill indices', () => {
  const pairs = [{ metric: 'pearson', estimate: 0 }, { metric: 'spearman', estimate: -0.3 },
    { metric: 'kendall', status: 'insufficient' }].map(row => ({ ...row, field: 'A', other: 'C' }))
  const data = { pairs, pairIndices: [999, 1000, 1001] }
  for (const [i, pair] of pairs.entries()) {
    assert.deepEqual(matrixPair(data, 'C', 'A', pair.metric), { pair, index: 999 + i })
    assert.deepEqual(matrixPair(data, 'A', 'C', pair.metric), { pair, index: 999 + i })
  }
  assert.equal(matrixPair(data, 'A', 'A', 'pearson').pair, undefined)
})

test('visualGroups extracts distinct visible groups with absolute indices and handles ungrouped results', () => {
  const grouped = makeBase({ offset: 20 })
  assert.deepEqual(visualGroups(grouped), [
    { key: visualGroupKey(['North']), label: 'North', group: ['North'], index: 20 },
    { key: visualGroupKey(['މާލެ']), label: 'މާލެ', group: ['މާލެ'], index: 22 },
    { key: visualGroupKey(['empty:']), label: '(Blank)', group: ['empty:'], index: 23 },
  ])

  const ungrouped = makeBase({ offset: 20, total: 35, spec: { method: 'summary', groups: [] } })
  assert.deepEqual(visualGroups(ungrouped), [
    { key: '', label: 'All rows', group: [], index: 0 },
  ])

  assert.deepEqual(visualGroups(makeBase({ total: 0, results: [] })), [])
  assert.deepEqual(visualGroups(makeBase({ spec: { method: 'regression' } })), [])
  assert.equal(visualGroupLabel(null, ['A']), 'All rows')
  assert.equal(visualGroupLabel(['North'], ['A', 'B']), 'North · Subtotal')
  assert.equal(visualGroupLabel(['(Other)'], ['A', 'B']), '(Other)')
})

test('visualDrillPage maps absolute pairIndices to exact result page offsets', () => {
  assert.deepEqual(visualDrillPage(0, 20), { offset: 0, resultIndex: 0 })
  assert.deepEqual(visualDrillPage(19, 20), { offset: 0, resultIndex: 19 })
  assert.deepEqual(visualDrillPage(20, 20), { offset: 20, resultIndex: 20 })
  assert.deepEqual(visualDrillPage(37, 20), { offset: 20, resultIndex: 37 })
  assert.deepEqual(visualDrillPage(700, 20), { offset: 700, resultIndex: 700 })
  assert.deepEqual(visualDrillPage(719, 20), { offset: 700, resultIndex: 719 })
  assert.deepEqual(visualDrillPage(25, 10), { offset: 20, resultIndex: 25 })
  assert.throws(() => visualDrillPage(-1, 20), /invalid/i)
  assert.throws(() => visualDrillPage(1.5, 20), /invalid/i)
  assert.throws(() => visualDrillPage(0, 0), /limit/i)
})

test('mergeVisualPage concatenates multi-page vectors, weights, and sourceRows while retaining first-page pairs', () => {
  const base = makeBase()
  const pairs = [
    { field: 'B', other: 'C', metric: 'pearson', estimate: 0.75, count: 5, missing: 1, status: 'ok' },
    { field: 'B', other: 'C', metric: 'spearman', estimate: 0.7, count: 5, missing: 1, status: 'ok' },
  ]
  const pairIndices = [24, 25]

  const page0 = {
    ...base,
    visual: {
      group: ['North'],
      fields: ['B', 'C'],
      sourceRows: [2, 5, 6],
      values: [[10, null, 30], [1, 2, 3]],
      weights: [2, 1, 0],
      pairs,
      pairIndices,
      total: 5,
      offset: 0,
    },
  }
  const page1 = {
    ...base,
    visual: {
      group: ['North'],
      fields: ['B', 'C'],
      sourceRows: [9, 14],
      values: [[40, 50], [null, 5]],
      weights: [null, 4],
      total: 5,
      offset: 3,
    },
  }

  const after0 = mergeVisualPage(base, page0, undefined, ['North'])
  const merged = mergeVisualPage(base, page1, after0, ['North'])
  assert.deepEqual(merged, {
    group: ['North'],
    fields: ['B', 'C'],
    sourceRows: [2, 5, 6, 9, 14],
    values: [[10, null, 30, 40, 50], [1, 2, 3, null, 5]],
    weights: [2, 1, 0, null, 4],
    pairs,
    pairIndices,
    total: 5,
    offset: 0,
  })
  // Ensure mergeVisualPage did not mutate prior page arrays.
  assert.deepEqual(after0.sourceRows, [2, 5, 6])
  assert.deepEqual(after0.values, [[10, null, 30], [1, 2, 3]])
  assert.deepEqual(after0.weights, [2, 1, 0])
})

test('mergeVisualPage rejects stale hash/version, wrong identity, bad offsets, empty stall, and shape mismatches', () => {
  const base = makeBase()
  const validVisual = {
    group: ['North'],
    fields: ['B', 'C'],
    sourceRows: [2, 4, 7],
    values: [[1, 2, 3], [4, 5, null]],
    weights: [1, 2, 1],
    pairs: [{ field: 'B', other: 'C', metric: 'pearson', estimate: 0.9, count: 2, missing: 1, status: 'ok' }],
    pairIndices: [0],
    total: 5,
    offset: 0,
  }
  const page0 = { ...base, visual: validVisual }
  const first = mergeVisualPage(base, page0, undefined, ['North'])

  const badPage0Cases = [
    [{ previewHash: 'stale-hash' }, /changed/i],
    [{ version: 5 }, /changed/i],
    [{ id: 'other-doc' }, /changed/i],
    [{ sheet: 'Other' }, /changed/i],
    [{ visual: null }, /out of order/i],
    [{ visual: { ...validVisual, offset: 3 } }, /out of order/i],
    [{ visual: { ...validVisual, sourceRows: [], values: [[], []], weights: [] } }, /no source rows/i],
    [{ visual: { ...validVisual, total: 0 } }, /total/i],
    [{ visual: { ...validVisual, total: 99 } }, /total/i],
    [{ visual: { ...validVisual, group: ['މާލެ'] } }, /different group/i],
    [{ visual: { ...validVisual, group: [] } }, /group/i],
    [{ visual: { ...validVisual, fields: ['B'] } }, /fields/i],
    [{ visual: { ...validVisual, sourceRows: [1, 4, 7] } }, /out of range/i],
    [{ visual: { ...validVisual, sourceRows: [2, 4, 21] } }, /out of range/i],
    [{ visual: { ...validVisual, sourceRows: [2, 7, 7] } }, /out of order/i],
    [{ visual: { ...validVisual, sourceRows: [2, 7, 6] } }, /out of order/i],
    [{ visual: { ...validVisual, values: [[1, 2, 3]] } }, /values/i],
    [{ visual: { ...validVisual, values: [[1, 2], [4, 5, null]] } }, /vectors/i],
    [{ visual: { ...validVisual, values: [[1, Number.NaN, 3], [4, 5, null]] } }, /vectors/i],
    [{ visual: { ...validVisual, weights: undefined } }, /weights/i],
    [{ visual: { ...validVisual, weights: [1, 2] } }, /weights/i],
    [{ visual: { ...validVisual, pairIndices: [0, 1] } }, /pair indices/i],
    [{ visual: { ...validVisual, pairIndices: [45] } }, /pair indices/i],
  ]
  for (const [override, pattern] of badPage0Cases) {
    assert.throws(() => mergeVisualPage(base, { ...page0, ...override }, undefined, ['North']), pattern)
  }

  // Second-page invariant violations (cross-page monotonicity, total drift, group drift, overshoot).
  const validPage1Visual = {
    group: ['North'],
    fields: ['B', 'C'],
    sourceRows: [8, 10],
    values: [[4, 5], [6, 7]],
    weights: [1, 1],
    total: 5,
    offset: 3,
  }
  for (const [override, pattern] of [
    [{ offset: 0 }, /out of order/i],
    [{ offset: 4 }, /out of order/i],
    [{ sourceRows: [7, 10] }, /out of order/i],
    [{ sourceRows: [8, 10, 12], values: [[4, 5, 6], [6, 7, 8]], weights: [1, 1, 1] }, /exceeded/i],
    [{ total: 6 }, /total changed/i],
    [{ group: ['މާލެ'] }, /different group/i],
  ]) {
    assert.throws(
      () => mergeVisualPage(base, { ...base, visual: { ...validPage1Visual, ...override } }, first, ['North']),
      pattern,
    )
  }

  // Unexpected weights when spec has no weight column.
  const unweightedBase = makeBase({ spec: { weight: undefined } })
  assert.throws(
    () => mergeVisualPage(unweightedBase, { ...unweightedBase, visual: validVisual }, undefined, ['North']),
    /unexpected chart weights/i,
  )
})

test('loadAnalysisVisual pages sequentially pinned to previewHash/version and supports mid-flight cancellation', async () => {
  const base = makeBase({ spec: { method: 'summary', groups: [], weight: undefined }, total: 10 })
  const calls = []
  const progress = []
  const pages = [
    {
      ...base,
      visual: { fields: ['B', 'C'], sourceRows: [2, 3], values: [[1, 2], [10, 20]], total: 5, offset: 0 },
    },
    {
      ...base,
      visual: { fields: ['B', 'C'], sourceRows: [4, 5], values: [[3, 4], [30, 40]], total: 5, offset: 2 },
    },
    {
      ...base,
      visual: { fields: ['B', 'C'], sourceRows: [6], values: [[5], [50]], total: 5, offset: 4 },
    },
  ]

  const merged = await loadAnalysisVisual(
    base,
    0,
    req => {
      calls.push(req)
      const next = pages.find(p => p.visual.offset === req.offset)
      return Object.assign(Promise.resolve(next), { cancel() {} })
    },
    { onProgress: (loaded, total) => progress.push([loaded, total]) },
  )

  assert.equal(calls.length, 3)
  assert.deepEqual(calls.map(c => c.offset), [0, 2, 4])
  for (const call of calls) {
    assert.equal(call.id, base.id)
    assert.equal(call.sheet, base.sheet)
    assert.equal(call.version, base.version)
    assert.equal(call.previewHash, base.previewHash)
    assert.equal(call.index, 0)
  }
  assert.deepEqual(progress, [[2, 5], [4, 5], [5, 5]])
  assert.deepEqual(merged.sourceRows, [2, 3, 4, 5, 6])
  assert.deepEqual(merged.values, [[1, 2, 3, 4, 5], [10, 20, 30, 40, 50]])

  // Cancellation stops before page 2 is fetched.
  let cancelled = false
  let fetchCount = 0
  const aborted = await loadAnalysisVisual(
    base,
    0,
    req => {
      fetchCount++
      const next = pages.find(p => p.visual.offset === req.offset)
      return Object.assign(Promise.resolve(next), { cancel() {} })
    },
    {
      isCancelled: () => cancelled,
      onProgress: () => { cancelled = true },
    },
  )
  assert.equal(aborted, undefined)
  assert.equal(fetchCount, 1)

  await assert.rejects(() => loadAnalysisVisual(base, 99, async () => pages[0]), /outside/i)
  await assert.rejects(() => loadAnalysisVisual(makeBase({ spec: { method: 'pivot' } }), 0, async () => pages[0]), /summary or correlation/i)
})
