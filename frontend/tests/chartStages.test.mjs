import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const cases = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/stages_reference.json', import.meta.url), 'utf8'))
let server, stagePlot
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-stages', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/chartStages.ts')
  stagePlot = module.stagePlot
})
after(async () => { await server?.close() })

function data(values, gaps = values.map(v => v == null ? 'blank' : undefined), column = 'AA', firstRow = 9) {
  return { firstRow, series: [{ column, values, gaps }], problem: '' }
}

test('matches the shared physical stage and running total fixtures', () => {
  assert.ok(cases.length >= 3)
  for (const { name, type, firstRow, column, values, gaps, subtotals, expected } of cases) {
    const result = stagePlot(data(values, gaps, column, firstRow), type, subtotals)
    assert.deepEqual(result, { problem: '', stages: expected }, name)
  }
})

test('subtotals respect exact physical references and tolerance without adding twice', () => {
  const source = data([null, 0.1, 0.2, 0.3, -0.1])
  const result = stagePlot(source, 'waterfall', ['AA12'])
  assert.equal(result.problem, '')
  assert.equal(result.stages[3].base, 0)
  assert.equal(result.stages[3].end, result.stages[2].end)
  assert.equal(result.stages[4].end, 0.2)
  for (const refs of [['AA12', 'AA12'], ['AA9'], ['AA10'], ['AA11'], ['aa12'], ['AA012'], ['B12'], ['AA14']]) {
    const result = stagePlot(source, 'waterfall', refs)
    assert.ok(result.problem, refs.join())
    assert.deepEqual(result.stages, [])
  }
  assert.match(stagePlot(data([1, 1 + 2e-12]), 'waterfall', ['AA10']).problem, /running total/)
  assert.equal(stagePlot(data([1, 1 + 5e-13]), 'waterfall', ['AA10']).problem, '')
})

test('retains cancellation residuals and refuses invalid or overflowing values', () => {
  const result = stagePlot(data([1e30, 1, -1e30, 1]), 'waterfall', ['AA12'])
  assert.equal(result.stages[3].end, 1)
  assert.match(stagePlot(data([Number.MAX_VALUE, Number.MAX_VALUE]), 'waterfall').problem, /AA10/)
  for (const type of ['waterfall', 'funnel']) {
    for (const value of [NaN, Infinity, -Infinity]) assert.match(stagePlot(data([value]), type).problem, /AA9/)
    const source = data(Array(128).fill(null))
    source.series[0].values[0] = 1
    source.series[0].gaps[0] = undefined
    assert.equal(stagePlot(source, type).stages.length, 128)
    assert.match(stagePlot(data(Array(129).fill(null)), type).problem, /128/)
    assert.ok(stagePlot({ ...source, rowSeries: true }, type).problem)
    assert.ok(stagePlot({ ...source, series: [...source.series, ...source.series] }, type).problem)
  }
  assert.match(stagePlot(data([5, -3]), 'funnel').problem, /AA10/)
  assert.match(stagePlot(data([0, 0]), 'funnel', ['AA10']).problem, /waterfall/)
})
