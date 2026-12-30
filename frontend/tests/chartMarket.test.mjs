import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const cases = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/market_reference.json', import.meta.url), 'utf8'))
let server, marketPlot, chartData
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-market', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/chartMarket.ts')
  marketPlot = module.marketPlot
  chartData = (await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')).chartData
})
after(async () => { await server?.close() })

const options = { high: 'H', low: 'F', close: 'AA', open: 'Y', volume: 'C' }
function data(rows, categoryGaps = []) {
  const series = ['C', 'F', 'H', 'Y', 'AA'].map((column, i) => ({
    column, values: rows.map(row => row[i]), gaps: rows.map(row => row[i] == null ? 'blank' : undefined),
  }))
  return { firstRow: 36, categoryColumn: 'B', labels: rows.map((_, i) => 'Day ' + i), categoryGaps, series, problem: '' }
}

test('shared stock fixtures preserve role bindings and gaps in both panels', () => {
  assert.ok(cases.length >= 2)
  for (const { name, firstRow, category, labels, categoryGaps, columns, market, expected, included } of cases) {
    const result = marketPlot({ firstRow, categoryColumn: category, labels, categoryGaps, series: columns, problem: '' }, market)
    assert.deepEqual(result.profile, expected, name)
    assert.equal(!!result.problem, expected.count === 0)
    assert.deepEqual(result.rows.flatMap((row, i) => row ? [i] : []), included)
    for (const i of included) {
      for (const role of ['high', 'low', 'close', 'open', 'volume']) {
        assert.equal(result.rows[i][role], columns.find(c => c.column === market[role])?.values[i], role)
      }
    }
  }
})

test('missing or ambiguous assignments never infer roles by position', () => {
  const source = data([[9, 1, 5, 2, 4]])
  for (const spec of [null, {}, { ...options, open: '' }, { ...options, high: 'h' }, { ...options, low: 'X' },
    { ...options, close: 'Y' }, { ...options, high: 'B' }, { ...options, open: '', candles: true }]) {
    assert.ok(marketPlot(source, spec).problem)
  }
  assert.ok(marketPlot({ ...source, rowSeries: true }, options).problem)
  assert.ok(marketPlot(data(Array(513).fill([9, 1, 5, 2, 4])), options).problem)
  assert.equal(marketPlot(data(Array(512).fill([0, 1, 1, 1, 1])), options).profile.count, 512)
})

test('incomplete tuples still enforce prices and volume at physical references', () => {
  for (const [row, ref] of [
    [[null, 4, 3, 4, 2], 'H37'], [[null, 4, null, 3, 7], 'Y37'], [[0, null, 4, 5, 1], 'Y37'],
    [[0, 4, 8, null, 3], 'AA37'], [[null, null, 4, null, 5], 'AA37'], [[-1, null, 4, 3, 2], 'C37'],
    [[1, -Infinity, 4, 3, 2], 'F37'],
  ]) {
    const result = marketPlot(data([[9, 1, 5, 2, 4], row], ['', 'error']), options)
    assert.match(result.problem, new RegExp(ref))
    assert.deepEqual(result.rows, [])
  }
})

test('only complete quotes set the price domain and independent volume maximum', () => {
  const source = data([[1e20, -100, 80, 2, null], [0, -4, -1, -1, -1], [100, -1000, 70, 4, 3]], ['', '', 'formulaEmpty'])
  const result = marketPlot(source, { ...options, candles: true })
  assert.equal(result.problem, '')
  assert.deepEqual(result.profile, { count: 1, missing: 2, min: -4, max: -1, maxVolume: 0 })
  assert.deepEqual(result.rows, [null, { low: -4, high: -1, close: -1, open: -1, volume: 0 }, null])
  source.categoryGaps[1] = 'blank'
  const empty = marketPlot(source, options)
  assert.ok(empty.problem)
  assert.deepEqual(empty.profile, { count: 0, missing: 3, min: 0, max: 0, maxVolume: 0 })
})

test('physical disjoint labels and role fields survive headers, empty formulas and errors', () => {
  const columns = [1, 2, 5, 7, 24, 26]
  const chart = chartData({ start: { row: 33, col: 1 }, end: { row: 37, col: 26 }, columns }, (row, col) => {
    assert.ok(columns.includes(col))
    if (row === 33) return { kind: 'text', text: 'Title' }
    if (col === 1) {
      if (row === 35) return { kind: 'text', text: '' }
      if (row === 36) return { kind: 'error', error: '#N/A' }
      return { kind: 'text', text: 'Market' }
    }
    return { kind: 'number', num: [9, 1, 5, 2, 4][columns.indexOf(col)-1] }
  }, 'first', 'stock', false, (row, col) => row === 35 && col === 1, { market: options })
  assert.equal(chart.problem, '')
  assert.equal(chart.categoryColumn, 'B')
  assert.deepEqual(chart.categoryGaps, [undefined, 'formulaEmpty', 'error', undefined])
  assert.deepEqual(chart.market.rows.map(Boolean), [true, false, false, true])
  assert.equal(chart.firstRow, 35)
})
