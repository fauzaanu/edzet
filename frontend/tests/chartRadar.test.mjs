import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const cases = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/radar_reference.json', import.meta.url), 'utf8'))
let server, radarPlot, chartData
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-chart-radar', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  const module = await server.ssrLoadModule('/src/lib/spreadsheets/chartRadar.ts')
  radarPlot = module.radarPlot
  chartData = (await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')).chartData
})
after(async () => { await server?.close() })

const source = { categoryColumn: 'AA', firstRow: 9, ...cases[0] }

test('shared radar fixtures preserve clockwise ordering, zero ring and signed scale across layers', () => {
  for (const { name, labels, series, ticks } of cases) {
    const plot = radarPlot({ ...source, labels, series }, 'markers')
    assert.equal(plot.problem, '', name)
    assert.deepEqual(plot.spokes.map(s => s.label), labels)
    assert.equal(plot.spokes[0].y, -126)
    assert.ok(plot.spokes[1].x > 0)
    assert.deepEqual(plot.rings.map(r => r.value), ticks)
    for (const [i, layer] of plot.layers.entries()) {
      assert.deepEqual(layer.points.map(p => p?.radius ?? null), series[i].expectedRadii)
      assert.equal(layer.markers.length, series[i].values.filter(v => v != null).length)
      assert.equal(layer.fill, false)
    }
  }
})

test('only complete polygons close and fill, even when the seam is intact', () => {
  const plot = radarPlot({ ...source, series: [
    { values: [1, null, null, 2] }, { values: [null, 2, null, 4] }, { values: [1, 2, 3, 4] },
  ] }, 'filled')
  const [seam, isolated, complete] = plot.layers
  assert.deepEqual(plot.layers.map(l => l.fill), [false, false, true])
  assert.equal(seam.path.replace(/[^MLZ]/g, ''), 'ML')
  assert.equal(isolated.path.replace(/[^MLZ]/g, ''), 'MM')
  assert.equal(isolated.markers.length, 2)
  assert.ok(complete.path.endsWith('Z'))
  assert.ok(radarPlot(source).layers.every(l => !l.fill && !l.markers.length))
})

test('invalid styles, bindings and ranges fail without partial plots', () => {
  for (const override of [{ categoryColumn: '' }, { rowSeries: true }, { labels: ['A','B'] }, { labels: Array(65).fill('a') },
    { series: [] }, { series: Array(13).fill(source.series[0]) }, { series: [{ values: [1, 2, 3, Infinity] }] }]) {
    assert.ok(radarPlot({ ...source, ...override }).problem)
  }
  assert.ok(radarPlot(source, 'invalid').problem)
  const large = { labels: Array(64).fill('  '), series: Array(12).fill({
    values: Array.from({ length: 64 }, (_, i) => i % 2 ? Number.MAX_VALUE : -Number.MAX_VALUE),
  }) }
  const plot = radarPlot({ ...source, ...large })
  assert.equal(plot.problem, '')
  assert.equal(plot.spokes[63].label, 'AA72')
  assert.equal(plot.layers.length, 12)
  assert.doesNotMatch(plot.layers[0].path, /NaN|Infinity/)
})

test('header and omitted columns preserve source references and empty formula gaps', () => {
  const range = { start: { row: 5, col: 2 }, end: { row: 8, col: 26 }, columns: [2, 26] }
  const data = chartData(range, (row, col) => {
    if (row === 5) return { kind: 'text', text: col === 2 ? 'City' : 'Total' }
    if (col === 2) return { kind: 'empty' }
    assert.equal(col, 26)
    return row === 7 ? { kind: 'text', text: '' } : { kind: 'number', num: row }
  }, 'first', 'radar', false, () => true, { radar: 'filled' })
  assert.equal(data.problem, '')
  assert.deepEqual(data.radar.spokes.map(s => s.label), ['C7', 'C8', 'C9'])
  assert.equal(data.series[0].column, 'AA')
  assert.equal(data.series[0].gaps[1], 'formulaEmpty')
  assert.equal(data.radar.layers[0].fill, false)
  assert.equal(data.radar.layers[0].points[1], null)
})
