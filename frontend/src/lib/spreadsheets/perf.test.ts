// Targeted correctness & performance tests for spreadsheet optimizations:
// SS-FE-02 (incremental Evaluator, O(1) clampRange, meta patches),
// SS-ENGINE-01 (indexed VLOOKUP/MATCH, binary approximate, sparse SUMIF/S/COUNTIF, minMax),
// SS-FE-03 (O(1)/O(log K) Axis, cellAtPoint, compiled conditionals).
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { performance } from 'node:perf_hooks'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer, type ViteDevServer } from 'vite'

const root = fileURLToPath(new URL('../../..', import.meta.url))

const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre' as const,
  resolveId(id: string) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id: string) {
    if (id === '\0edzet-runtime') {
      return `export class RuntimeError extends Error {}
export const Call = { ByName: async () => [], RuntimeError }
export class CancellablePromise extends Promise { cancel() {} }
export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
export const Browser = { OpenURL: async () => undefined }
export const Clipboard = { SetText: async () => true, Text: async () => '' }
export const isDesktopRuntime = () => false`
    }
  },
}

let server: ViteDevServer
let F: typeof import('./formula')
let W: typeof import('./workbook')
let L: typeof import('./layout')
let Fmt: typeof import('./format')
let C: typeof import('./controller.svelte')
let R: typeof import('./refs')

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../../../node_modules/.vite-spreadsheets-perf', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  F = (await server.ssrLoadModule('/src/lib/spreadsheets/formula.ts')) as unknown as typeof import('./formula')
  W = (await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')) as unknown as typeof import('./workbook')
  L = (await server.ssrLoadModule('/src/lib/spreadsheets/layout.ts')) as unknown as typeof import('./layout')
  Fmt = (await server.ssrLoadModule('/src/lib/spreadsheets/format.ts')) as unknown as typeof import('./format')
  C = (await server.ssrLoadModule('/src/lib/spreadsheets/controller.svelte.ts')) as unknown as typeof import('./controller.svelte')
  R = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')) as unknown as typeof import('./refs')
})

after(async () => { await server?.close() })

test('SS-ENGINE-01: indexed VLOOKUP/MATCH exact, binary approximate, sparse SUMIF/S/COUNTIF, and large MAX/MIN', () => {
  // 1. 3,000-row lookup table queried by 3,000 VLOOKUPs (would be ~9M steps unindexed).
  const N = 3000
  const cells: Record<string, string> = {}
  for (let i = 1; i <= N; i++) {
    cells[`A${i}`] = `KEY_${i}`
    cells[`B${i}`] = String(i * 10)
    cells[`C${i}`] = `=VLOOKUP("key_${N - i + 1}", A1:B${N}, 2, FALSE)`
    cells[`D${i}`] = `=MATCH("key_${i}", A1:A${N}, 0)`
  }
  const ev = new F.Evaluator([{ name: 'Data', cells }])
  const t0 = performance.now()
  for (let i = 0; i < N; i++) {
    const v = ev.value(0, { row: i, col: 2 })
    assert.deepEqual(v, { kind: 'number', num: (N - i) * 10 })
    const m = ev.value(0, { row: i, col: 3 })
    assert.deepEqual(m, { kind: 'number', num: i + 1 })
  }
  const vlookupMs = performance.now() - t0
  console.log(`[bench] 3,000x VLOOKUP + 3,000x MATCH over 3,000 rows: ${vlookupMs.toFixed(1)}ms`)
  assert.ok(vlookupMs < 1500, `indexed VLOOKUP/MATCH took ${vlookupMs.toFixed(1)}ms`)

  // 2. Binary search approximate with interspersed empty/mismatched cells and duplicates.
  const approxCells: Record<string, string> = {
    A1: '10', A2: '', A3: '20', A4: '20', A5: 'text', A6: '40', A7: '50',
    B1: '=MATCH(20, A1:A7, 1)',
    B2: '=MATCH(25, A1:A7, 1)',
    B3: '=MATCH(5, A1:A7, 1)',
    B4: '=MATCH(55, A1:A7, 1)',
    C1: '100', C2: '80', C3: '', C4: '60', C5: '40',
    D1: '=MATCH(70, C1:C5, -1)',
    D2: '=MATCH(110, C1:C5, -1)',
    D3: '=MATCH(40, C1:C5, -1)',
  }
  const approxEv = new F.Evaluator([{ name: 'Approx', cells: approxCells }])
  assert.deepEqual(approxEv.value(0, { row: 0, col: 1 }), { kind: 'number', num: 4 })
  assert.deepEqual(approxEv.value(0, { row: 1, col: 1 }), { kind: 'number', num: 4 })
  assert.deepEqual(approxEv.value(0, { row: 2, col: 1 }), { kind: 'error', text: '#N/A' })
  assert.deepEqual(approxEv.value(0, { row: 3, col: 1 }), { kind: 'number', num: 7 })
  assert.deepEqual(approxEv.value(0, { row: 0, col: 3 }), { kind: 'number', num: 2 })
  assert.deepEqual(approxEv.value(0, { row: 1, col: 3 }), { kind: 'error', text: '#N/A' })
  assert.deepEqual(approxEv.value(0, { row: 2, col: 3 }), { kind: 'number', num: 5 })

  // 3. Sparse SUMIF/SUMIFS/COUNTIF over 50,000-row range with only 100 populated rows.
  const sparse: Record<string, string> = {}
  for (let i = 1; i <= 100; i++) {
    const row = i * 500
    sparse[`A${row}`] = i % 2 === 0 ? 'north' : 'south'
    sparse[`B${row}`] = String(i)
  }
  sparse.C1 = '=SUMIF(A1:A50000, "north", B1:B50000)'
  sparse.C2 = '=SUMIFS(B1:B50000, A1:A50000, "south", B1:B50000, ">50")'
  sparse.C3 = '=COUNTIF(A1:A50000, "")'
  sparse.C4 = '=COUNTIF(A1:A50000, "<>north")'
  const sparseEv = new F.Evaluator([{ name: 'Sparse', cells: sparse }])
  const t1 = performance.now()
  assert.deepEqual(sparseEv.value(0, { row: 0, col: 2 }), { kind: 'number', num: 2550 })
  assert.deepEqual(sparseEv.value(0, { row: 1, col: 2 }), { kind: 'number', num: 1875 })
  assert.deepEqual(sparseEv.value(0, { row: 2, col: 2 }), { kind: 'number', num: 49900 })
  assert.deepEqual(sparseEv.value(0, { row: 3, col: 2 }), { kind: 'number', num: 49950 })
  const sparseMs = performance.now() - t1
  console.log(`[bench] Sparse SUMIF/SUMIFS/COUNTIF over 50,000 rows: ${sparseMs.toFixed(2)}ms`)
  assert.ok(sparseMs < 100, `sparse SUMIF/COUNTIF took ${sparseMs.toFixed(2)}ms`)

  // 4. MAX/MIN on 150,000 numbers must not throw RangeError (stack overflow).
  const big: Record<string, string> = {}
  for (let i = 1; i <= 150_000; i++) big[`A${i}`] = String(i)
  big.B1 = '=MAX(A1:A150000)'
  big.B2 = '=MIN(A1:A150000)'
  const bigEv = new F.Evaluator([{ name: 'Big', cells: big }])
  const t2 = performance.now()
  assert.deepEqual(bigEv.value(0, { row: 0, col: 1 }), { kind: 'number', num: 150_000 })
  assert.deepEqual(bigEv.value(0, { row: 1, col: 1 }), { kind: 'number', num: 1 })
  console.log(`[bench] MAX + MIN over 150,000 numbers: ${(performance.now() - t2).toFixed(1)}ms`)
})

test('SS-FE-02: incremental Evaluator invalidation, cycle handling, O(1) clampRange, and meta patches', () => {
  const cells: Record<string, string> = { A1: '10', B1: '=A1*2', C1: '=SUM(A1:A5)', D1: '=E1', E1: '=D1' }
  for (let i = 2; i <= 5000; i++) {
    cells[`F${i}`] = String(i)
    cells[`G${i}`] = `=F${i}+1`
  }
  const wb = W.normalizeWorkbook({ active: 0, sheets: [{ ...W.newSheet('Sheet1'), cells }] })
  const ctl = new C.SheetController(() => {})
  ctl.load(wb)

  // Warm cache
  assert.deepEqual(ctl.value({ row: 0, col: 1 }), { kind: 'number', num: 20 })
  assert.deepEqual(ctl.value({ row: 0, col: 2 }), { kind: 'number', num: 10 })
  assert.deepEqual(ctl.value({ row: 0, col: 3 }), { kind: 'error', text: '#CYCLE!' })
  assert.deepEqual(ctl.value({ row: 0, col: 4 }), { kind: 'error', text: '#CYCLE!' })
  assert.deepEqual(ctl.value({ row: 4999, col: 6 }), { kind: 'number', num: 5001 })

  const evRef = ctl.evaluator
  const dataRevBefore = ctl.dataRevision

  // Pure style & resize edits must NOT reset Evaluator or bump dataRevision.
  ctl.toggle('bold')
  ctl.resize('col', 0, 180)
  ctl.freeze(1, 1)
  assert.equal(ctl.evaluator, evRef)
  assert.equal(ctl.dataRevision, dataRevBefore)
  assert.equal(ctl.sheet.cols?.A, 180)
  ctl.undo()
  ctl.undo()
  assert.equal(ctl.sheet.cols?.A, undefined)
  assert.equal(ctl.sheet.freeze?.rows, 0)

  // Editing A1 invalidates B1 (direct dep) and C1 (range dep), and keeps Evaluator instance.
  const t0 = performance.now()
  ctl.setInput({ row: 0, col: 0 }, '25')
  assert.equal(ctl.evaluator, evRef)
  assert.deepEqual(ctl.value({ row: 0, col: 1 }), { kind: 'number', num: 50 })
  assert.deepEqual(ctl.value({ row: 0, col: 2 }), { kind: 'number', num: 25 })
  assert.deepEqual(ctl.value({ row: 4999, col: 6 }), { kind: 'number', num: 5001 })
  // Typing into previously empty A3 inside SUM(A1:A5) must invalidate C1!
  ctl.setInput({ row: 2, col: 0 }, '15')
  assert.deepEqual(ctl.value({ row: 0, col: 2 }), { kind: 'number', num: 40 })
  // Breaking cycle D1 <-> E1 must clear #CYCLE! on both cells!
  ctl.setInput({ row: 0, col: 3 }, '7')
  assert.deepEqual(ctl.value({ row: 0, col: 3 }), { kind: 'number', num: 7 })
  assert.deepEqual(ctl.value({ row: 0, col: 4 }), { kind: 'number', num: 7 })
  // Undo restores cycle cleanly.
  ctl.undo()
  assert.deepEqual(ctl.value({ row: 0, col: 3 }), { kind: 'error', text: '#CYCLE!' })
  assert.deepEqual(ctl.value({ row: 0, col: 4 }), { kind: 'error', text: '#CYCLE!' })
  console.log(`[bench] Incremental edits + cycle break/undo on 10k-cell sheet: ${(performance.now() - t0).toFixed(2)}ms`)

  // O(1) clampRange on non-whole-row/col selections does not scan 10k cells.
  const single = { start: { row: 2, col: 3 }, end: { row: 2, col: 3 } }
  const t1 = performance.now()
  for (let i = 0; i < 10_000; i++) {
    assert.equal(W.clampRange(ctl.sheet, single), single)
  }
  const clampMs = performance.now() - t1
  console.log(`[bench] 10,000x clampRange on 10k-cell sheet: ${clampMs.toFixed(2)}ms`)
  assert.ok(clampMs < 50, `clampRange took ${clampMs.toFixed(2)}ms`)

  // Meta resize benchmark: 100 resizes on a 10k-cell sheet should be near-instant (<30ms).
  const t2 = performance.now()
  for (let i = 0; i < 100; i++) ctl.resize('col', 0, 120 + (i % 50))
  const resizeMs = performance.now() - t2
  console.log(`[bench] 100x column resize on 10k-cell sheet: ${resizeMs.toFixed(2)}ms`)
  assert.ok(resizeMs < 100, `100 resizes took ${resizeMs.toFixed(2)}ms`)
})

test('SS-FE-03: Axis O(1) size / O(log K) offset & indexAt, cellAtPoint, and compiled conditionals', () => {
  // 10,000 rows with 8,000 hidden rows + custom heights.
  const sizes: Record<string, number> = {}
  for (let r = 0; r < 10_000; r++) {
    if (r % 5 !== 0) sizes[String(r + 1)] = 0
    else if (r % 10 === 0) sizes[String(r + 1)] = 40
  }
  const axis = new L.Axis(sizes, 26, 10_000, true)

  // Verify exactness against reference linear computation on sample indices & pixel offsets.
  assert.equal(axis.size(0), 40)
  assert.equal(axis.size(1), 0)
  assert.equal(axis.size(5), 26)
  assert.equal(axis.offset(0), 0)
  assert.equal(axis.offset(1), 40)
  assert.equal(axis.offset(5), 40)
  assert.equal(axis.offset(6), 66)
  assert.equal(axis.offset(10), 66)
  assert.equal(axis.indexAt(0), 0)
  assert.equal(axis.indexAt(39), 0)
  assert.equal(axis.indexAt(40), 5)
  assert.equal(axis.indexAt(65), 5)
  assert.equal(axis.indexAt(66), 10)

  const t0 = performance.now()
  let acc = 0
  for (let i = 0; i < 5000; i++) {
    const r = (i * 2) % 10_000
    acc += axis.offset(r) + axis.size(r) + axis.indexAt(i * 13)
  }
  const axisMs = performance.now() - t0
  assert.ok(acc > 0)
  console.log(`[bench] 15,000x Axis size/offset/indexAt with 8,000 hidden rows: ${axisMs.toFixed(2)}ms`)
  assert.ok(axisMs < 50, `Axis operations took ${axisMs.toFixed(2)}ms`)

  // cellAtPoint handles headers, frozen panes, scroll, and RTL inlineOffset cleanly.
  const cols = new L.Axis({ A: 100, B: 120 }, L.DEFAULT_COL_WIDTH, 50, false)
  const rows = new L.Axis({}, 26, 200, true)
  const frozen = { rows: 1, cols: 1 }
  const scroll = { x: 200, y: 130 } // scrolled ~2 cols, 5 rows
  // Corner header
  assert.deepEqual(L.cellAtPoint(cols, rows, 10, 10, scroll, frozen), { row: -1, col: -1 })
  // Frozen col A, row 0 (corner pane)
  assert.deepEqual(L.cellAtPoint(cols, rows, L.HEADER_WIDTH + 50, L.HEADER_HEIGHT + 10, scroll, frozen), { row: 0, col: 0 })
  // Scrolled main pane (just past frozen col A and frozen row 0)
  const mainPt = L.cellAtPoint(cols, rows, L.HEADER_WIDTH + 100 + 5, L.HEADER_HEIGHT + 26 + 5, scroll, frozen)
  assert.equal(mainPt.row, 6) // offset 26 + 130 + 5 = 161 -> row 6 (156..182)
  assert.equal(mainPt.col, 2) // offset 100 + 200 + 5 = 305 -> A(0..100), B(100..220), C(220..372) -> col 2

  // Compiled conditionals match effectiveStyle and run fast.
  const sheet = W.newSheet('Cond')
  sheet.conditional = [
    { range: 'A1:Z1000', op: 'gt', value: '50', style: { fill: '#fde68a', bold: true } },
    { range: 'A1:Z1000', op: 'between', value: '10', value2: '50', style: { color: '#0f766e' } },
    { range: 'A1:Z1000', op: 'contains', value: 'urgent', style: { fill: '#fecaca' } },
  ]
  const compiled = Fmt.compileConditionals(sheet.conditional)
  const t1 = performance.now()
  for (let r = 0; r < 1000; r++) {
    const s = Fmt.effectiveStyle(sheet, { row: r, col: 0 }, R.cellRef({ row: r, col: 0 }), { kind: 'number', num: r % 100 }, compiled)
    if (r % 100 > 50) assert.equal(s?.bold, true)
  }
  const condMs = performance.now() - t1
  console.log(`[bench] 1,000x compiled conditional style lookups: ${condMs.toFixed(2)}ms`)
  assert.ok(condMs < 50, `compiled conditional lookups took ${condMs.toFixed(2)}ms`)
})
