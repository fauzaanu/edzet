import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const cases = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/distribution_reference.json', import.meta.url), 'utf8'))
let server, distributionPlot
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-distribution', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/chartDistribution.ts')
  distributionPlot = module.distributionPlot
})
after(async () => { await server?.close() })

function data(...columns) {
  const series = columns.map((values, i) => ({
    column: String.fromCharCode(65 + i), name: 'Series ' + i, values,
    gaps: values.map(v => v == null ? 'blank' : undefined),
  }))
  return { firstRow: 8, labels: columns[0].map((_, i) => String(i + 1)), series, problem: '' }
}

test('independent Go and browser fixtures agree on exact right-closed bins, Pareto ordering and source IDs', () => {
  assert.ok(cases.histograms.length >= 12)
  for (const { values, options, pareto, counts, indices } of cases.histograms) {
    const result = distributionPlot(data(values), pareto ? 'pareto' : 'histogram', options)
    assert.equal(result.problem, '')
    assert.deepEqual(result.refs, indices)
    assert.deepEqual(result.profile.bins.map(b => b.count), counts)
    let cumulative = 0
    for (const bin of result.profile.bins) {
      cumulative += bin.count
      assert.equal(bin.share, bin.count / values.length)
      assert.equal(bin.cumulative, cumulative / values.length)
    }
    assert.equal(cumulative, values.length)
  }
})

test('box hinges, median, compensated mean, whiskers and outliers match shared references', () => {
  assert.ok(cases.boxes.length >= 14)
  for (const { values, quartiles, expected, indices } of cases.boxes) {
    const input = data(values)
    const before = structuredClone(input)
    const result = distributionPlot(input, 'box', { quartiles, hideOutliers: true, showMean: true, meanLine: true })
    assert.equal(result.problem, '')
    assert.deepEqual(result.profile.boxes, [expected])
    assert.deepEqual(result.refs, [values.map((_, i) => i)])
    assert.deepEqual(result.outliers, [indices])
    assert.deepEqual(input, before)
  }
})

test('bins separate cutoffs, gaps and tied values with zero-based references into labels', () => {
  const input = data([null, -1, 0, 0, 3, 6, 8, null, 1])
  const result = distributionPlot(input, 'histogram', { bins: 2, underflow: 0, overflow: 6 })
  assert.deepEqual(result.refs, [[1, 2, 3], [4, 8], [5], [6]])
  assert.deepEqual(result.profile.bins.map(b => b.label), ['≤ 0', '(0, 3]', '(3, 6]', '> 6'])
  assert.equal(result.profile.bins[0].share, 3 / 7)
  assert.equal(result.profile.bins.at(-1).cumulative, 1)
  const tied = distributionPlot(data([8, 1, 1, 1, 8, 8]), 'pareto', { binning: 'frequency', bins: 5 })
  assert.deepEqual(tied.refs, [[1, 2, 3], [0, 4, 5]])
  assert.equal(tied.profile.binning, 'frequency')
  assert.deepEqual(tied.profile.bins.map(b => b.label), ['1', '(1, 8]'])
  const allUnder = distributionPlot(data([-2, -3]), 'histogram', { underflow: 0 })
  assert.deepEqual(allUnder.refs, [[0, 1]])
  const allOver = distributionPlot(data([1, 2]), 'histogram', { overflow: 0 })
  assert.deepEqual(allOver.refs, [[0, 1]])
})

test('box references retain source order independently of outlier order, hidden marks and missing fields', () => {
  const values = [100, 4, 4, null, 4, 4, 4, 4, -30]
  const input = data(values, values.map(() => null), values.map((_, i) => i === 3 ? 7 : null))
  input.series[0].column = 'AA'
  const result = distributionPlot(input, 'box')
  const [ordinary, empty, singleton] = result.profile.boxes
  assert.equal(result.profile.quartiles, 'inclusive')
  assert.equal(ordinary.column, 'AA')
  assert.equal(ordinary.count, 8)
  assert.equal(ordinary.missing, 1)
  assert.deepEqual(result.refs, [[0, 1, 2, 4, 5, 6, 7, 8], [], [3]])
  assert.deepEqual(result.outliers, [[8, 0], [], []])
  assert.equal(empty.count, 0)
  assert.equal(empty.missing, 9)
  assert.equal(singleton.low, 7)
  assert.equal(singleton.high, 7)
})

test('floating point boundaries use binary64 rounding, compact Go labels and finite extreme arithmetic', () => {
  const labels = distributionPlot(data([0, 1]), 'histogram', { edges: [1e-5, 1e-4, 1e6] })
  assert.deepEqual(labels.profile.bins.map(b => b.label), ['≤ 1e-05', '(1e-05, 0.0001]', '(0.0001, 1e+06]', '> 1e+06'])
  const cut = 3 * 0.1 - 0.3
  const decimal = distributionPlot(data([-0.3, 0, cut, 1e-16, 0.2]), 'histogram', { width: 0.1 })
  assert.equal(decimal.profile.bins[2].upper, cut)
  assert.deepEqual(decimal.refs[2], [1, 2])
  const max = Number.MAX_VALUE
  for (const options of [{ width: max }, { bins: 2 }]) {
    const result = distributionPlot(data([-max, 0, max]), 'histogram', options)
    assert.equal(result.problem, '')
    assert.deepEqual(result.refs, [[0, 1], [2]])
    assert.equal(result.profile.bins[0].upper, 0)
  }
  const boxes = distributionPlot(data([max, max, max], [-max, 0, max], [1e16, 1, -1e16]), 'box').profile.boxes
  assert.deepEqual(boxes.map(b => b.mean), [max, 0, 1 / 3])
  assert.equal(boxes[0].q1, max)
  assert.equal(boxes[1].outliers, 0)
})

test('unsupported settings, nonfinite observations and excessive work surface a useful problem', () => {
  for (const options of [
    { width: NaN }, { width: -1 }, { bins: 101 }, { bins: 2.5 }, { bins: 2, width: 1 },
    { edges: [3, 2] }, { edges: [3, 3] }, { edges: [1, Infinity] }, { edges: [5], underflow: 0 },
    { edges: [1], bins: 2 }, { edges: Array.from({ length: 100 }, (_, i) => i) },
    { underflow: 0, overflow: 0 }, { overflow: Infinity }, { width: 0.001 },
    { binning: 'frequency', width: 1 }, { binning: 'log' }, { quartiles: 'inclusive' }, { showMean: true },
  ]) assert.ok(distributionPlot(data([0, 1]), 'histogram', options).problem, JSON.stringify(options))
  assert.match(distributionPlot(data([1e16, 1e16 + 4]), 'histogram', { width: 1 }).problem, /too small/)
  assert.match(distributionPlot(data([1], [2]), 'pareto').problem, /one numeric/)
  assert.match(distributionPlot(data(...Array.from({ length: 33 }, () => [7])), 'box').problem, /32/)
  assert.match(distributionPlot(data([4]), 'box', { bins: 2 }).problem, /histogram/)
  assert.match(distributionPlot(data([4]), 'box', { quartiles: 'type7' }).problem, /quartiles/)
  assert.match(distributionPlot(data([NaN]), 'box').problem, /finite/)
  assert.match(distributionPlot(data([Infinity]), 'histogram').problem, /finite/)
  assert.equal(distributionPlot({ ...data([4]), problem: 'stale source' }, 'box').problem, 'stale source')
})

test('grid extraction keeps every disjoint box field and physical references after a header and gaps', async () => {
  const { chartData } = await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')
  const { chartCellRef, chartSource } = await server.ssrLoadModule('/src/lib/spreadsheets/chartSource.ts')
  const source = chartSource('D7:D10,F7:F10').range
  const value = (row, col) => {
    assert.ok(col === 3 || col === 5)
    if (row === 6) return { kind: 'text', text: col === 3 ? 'ޚަރަދު' : 'Sales' }
    if (row === 8 && col === 3) return { kind: 'error', text: '#N/A' }
    return { kind: 'number', num: row + col }
  }
  const boxes = chartData(source, value, 'auto', 'box')
  assert.equal(boxes.problem, '')
  assert.deepEqual(boxes.distribution.profile.boxes.map(b => b.column), ['D', 'F'])
  assert.deepEqual(boxes.distribution.refs.map((refs, i) => refs.map(index => chartCellRef(boxes, boxes.series[i].column, index))),
    [['D8', 'D10'], ['F8', 'F9', 'F10']])
  assert.match(chartData(source, value, 'auto', 'histogram').problem, /one numeric/)
  const histogram = chartData(chartSource('D7:D10').range, value, 'auto', 'histogram', false, undefined, { distribution: { edges: [11] } })
  assert.deepEqual(histogram.distribution.refs, [[0], [2]])
})

test('large distributions respect the source limit without spreading an unbounded value array', () => {
  const points = Array.from({ length: 100000 }, (_, i) => i % 10)
  const result = distributionPlot(data(points), 'pareto', { binning: 'frequency', bins: 10 })
  assert.equal(result.problem, '')
  assert.deepEqual(result.refs.map(r => r.length), Array(10).fill(10000))
  assert.equal(result.refs.at(-1).at(-1), 99999)
  assert.match(distributionPlot(data(points, points), 'box').problem, /100,000/)
})
