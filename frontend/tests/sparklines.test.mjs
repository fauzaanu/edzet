import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createTsLoaderServer as createServer } from './tsLoader.mjs'
const fixture = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/sparklines.json', import.meta.url), 'utf8'))
let server, F, S, W
before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-sparklines', import.meta.url)),
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
  })
  F = await server.ssrLoadModule('/src/lib/spreadsheets/formula.ts')
  S = await server.ssrLoadModule('/src/lib/spreadsheets/sparkline.ts')
  W = await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')
})
after(async () => { await server?.close() })

test('SPARKLINE mirrors the Go summary and errors, including cycles and limits', () => {
  const e = new F.Evaluator([{ name: 'Data', cells: fixture.cells }])
  for (const [formula, expected] of fixture.cases) {
    const v = e.formula(0, formula)
    assert.equal(v.text, expected, formula)
    assert.equal(v.kind, expected.startsWith('#') ? 'error' : 'text')
    if (v.kind === 'text') {
      const geometry = S.sparklinePaths(v.sparkline)
      assert.doesNotMatch(JSON.stringify(geometry), /NaN|Infinity/, formula)
    }
  }
})

test('line breaks around gaps and keeps true zero and isolated points', () => {
  const e = new F.Evaluator([{ name: 'Data', cells: fixture.cells }])
  const { sparkline } = e.formula(0, 'SPARKLINE(A1:F1)')
  assert.deepEqual(sparkline.values, [-4, null, 0, null, 6, 3])
  const p = S.sparklinePaths(sparkline)
  assert.equal(p.line.match(/M/g).length, 3)
  assert.equal(p.line.match(/L/g).length, 1)
  assert.equal(p.points.match(/M/g).length, 4)
  const win = S.sparklinePaths(e.formula(0, 'SPARKLINE(A1:F1,"winloss")').sparkline)
  assert.equal(win.gains.match(/V2h/g).length, 2)
  assert.match(win.losses, /V20h/)
  assert.match(win.zero, /11h0/)
  const bar = S.sparklinePaths(e.formula(0, 'SPARKLINE(A1:F1,"bar")').sparkline)
  assert.match(bar.gains, /H118v/)
  assert.match(bar.losses, /H2v/)
})

test('fill-down shares absolute limits, undoes, redoes and recalculates after reopen', () => {
  const cells = { ...fixture.cells, I1: '=SPARKLINE(A1:F1,"column",$G$1,$H$1)' }
  const wb = W.normalizeWorkbook({ active: 0, sheets: [{ name: 'Data', rtl: true, cells }] })
  const patch = W.fill(wb, 0, { start: { row: 0, col: 8 }, end: { row: 2, col: 8 } }, 'down')
  assert.equal(cells.I3, '=SPARKLINE(A3:F3,"column",$G$1,$H$1)')
  W.applyPatch(wb, patch, false)
  assert.equal(cells.I2, undefined)
  W.applyPatch(wb, patch, true)
  const reopened = W.normalizeWorkbook(JSON.parse(JSON.stringify(wb)))
  const e = new F.Evaluator(reopened.sheets)
  for (let row = 0; row < 3; row++) {
    const { sparkline } = e.value(0, { row, col: 8 })
    assert.equal(sparkline.min, -10)
    assert.equal(sparkline.max, 20)
  }
  reopened.sheets[0].cells.A2 = '21'
  e.reset()
  assert.equal(e.value(0, { row: 1, col: 8 }).text, '#NUM!')
})
