// Correctness and performance tests for O(1) spill bounding-box skip and
// clipped spill-region merging in the TypeScript spreadsheet evaluator.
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
let R: typeof import('./refs')

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../../../node_modules/.vite-spreadsheets-spill', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  F = (await server.ssrLoadModule('/src/lib/spreadsheets/formula.ts')) as unknown as typeof import('./formula')
  R = (await server.ssrLoadModule('/src/lib/spreadsheets/refs.ts')) as unknown as typeof import('./refs')
})

after(async () => { await server?.close() })

function cell(ref: string) {
  const parsed = R.parseRef(ref)
  assert.ok(parsed, `invalid ref ${ref}`)
  return parsed.cell
}

function collectRangeCells(ev: InstanceType<typeof F.Evaluator>, sheet: number, ref: string) {
  const range = R.parseRange(ref)
  assert.ok(range, `invalid range ${ref}`)
  const cells: { row: number; col: number }[] = []
  const vals: unknown[] = []
  ev.eachCell({ sheet, r: range, empty: false }, (c, v) => {
    cells.push(c)
    vals.push(v)
  })
  return { cells, vals }
}

test('spill range lookups: disjoint, bbox hole, anchor-only, full row/col, out of bounds', () => {
  const cells: Record<string, string> = {
    A1: '=SEQUENCE(3, 2)',        // A1:B3 -> 1..6
    J100: '=SEQUENCE(5, 2, 100)', // J100:K104 -> 100..109
    E50: '7',
    F51: '8',
    M1: '11',
    N2: '22',
    A110: '33',
    D1: '=SEQUENCE(1, 5, 10)',    // D1:H1 -> 10..14
    D2: '5',
    D4: '6',
    // Query cells in rows 201..211 so full-row queries on rows 1/101/110 never overlap query cells
    P201: '=SUM(M1:N5)',
    P202: '=SUM(A108:B115)',
    P203: '=SUM(D40:G60)',
    P204: '=SUM(D1:D5)',
    P205: '=SUM(A1:A10)',
    P206: '=SUM(Z1:AA10)',
    P207: '=SUM(M:M)',
    P208: '=SUM(110:110)',
    P209: '=SUM(101:101)',
    P210: '=SUM(K:K)',
    P211: '=SUM(1:1)',
  }
  const ev = new F.Evaluator([{ name: 'Sheet1', cells }])
  // Force spills first so claims/regions are populated before disjoint queries.
  ev.value(0, cell('A1'))
  ev.value(0, cell('J100'))
  ev.value(0, cell('D1'))

  assert.deepEqual(ev.value(0, cell('P201')), { kind: 'number', num: 33 })
  assert.deepEqual(ev.value(0, cell('P202')), { kind: 'number', num: 33 })
  assert.deepEqual(ev.value(0, cell('P203')), { kind: 'number', num: 15 })
  assert.deepEqual(ev.value(0, cell('P204')), { kind: 'number', num: 21 })
  assert.deepEqual(ev.value(0, cell('P205')), { kind: 'number', num: 9 })
  assert.deepEqual(ev.value(0, cell('P206')), { kind: 'number', num: 0 })
  assert.deepEqual(ev.value(0, cell('P207')), { kind: 'number', num: 11 })
  assert.deepEqual(ev.value(0, cell('P208')), { kind: 'number', num: 33 })
  assert.deepEqual(ev.value(0, cell('P209')), { kind: 'number', num: 205 })
  assert.deepEqual(ev.value(0, cell('P210')), { kind: 'number', num: 525 })
  assert.deepEqual(ev.value(0, cell('P211')), { kind: 'number', num: 74 })
})

test('spill range lookups: partial overlap, full overlap, exact row-major ordering', () => {
  const cells: Record<string, string> = {
    B2: '=SEQUENCE(3, 3)', // B2:D4 -> 1..9
    A2: '100',
    E3: '200',
    D5: '300',
    G1: '=TEXTJOIN(",", TRUE, C3:E5)',
    G2: '=TEXTJOIN(",", TRUE, A1:C3)',
    G3: '=TEXTJOIN(",", TRUE, B3:D3)',
    G4: '=TEXTJOIN(",", TRUE, D2:D4)',
    G5: '=TEXTJOIN(",", TRUE, A1:E5)',
    G6: '=SUM(B2#)',
  }
  const ev = new F.Evaluator([{ name: 'Sheet1', cells }])
  assert.deepEqual(ev.value(0, cell('G1')), { kind: 'text', text: '5,6,200,8,9,300' })
  assert.deepEqual(ev.value(0, cell('G2')), { kind: 'text', text: '100,1,2,4,5' })
  assert.deepEqual(ev.value(0, cell('G3')), { kind: 'text', text: '4,5,6' })
  assert.deepEqual(ev.value(0, cell('G4')), { kind: 'text', text: '3,6,9' })
  assert.deepEqual(ev.value(0, cell('G5')), { kind: 'text', text: '100,1,2,3,4,5,6,200,7,8,9,300' })
  assert.deepEqual(ev.value(0, cell('G6')), { kind: 'number', num: 45 })
})

test('spill range lookups: multiple adjacent and staggered spills interleaved with base cells', () => {
  const cells: Record<string, string> = {
    B1: '=SEQUENCE(3, 2, 1)',
    D1: '=SEQUENCE(3, 2, 10)',
    G1: '=SEQUENCE(2, 1, 50)',
    B4: '=SEQUENCE(2, 2, 20)',
    E4: '=SEQUENCE(2, 2, 30)',
    A2: '901',
    F2: '902',
    D4: '903',
    H5: '904',
    J1: '=TEXTJOIN(",", TRUE, A1:H5)',
    J2: '=TEXTJOIN(",", TRUE, C2:F4)',
  }
  const ev = new F.Evaluator([{ name: 'Sheet1', cells }])
  const wantAll =
    '1,2,10,11,50,' +
    '901,3,4,12,13,902,51,' +
    '5,6,14,15,' +
    '20,21,903,30,31,' +
    '22,23,32,33,904'
  assert.deepEqual(ev.value(0, cell('J1')), { kind: 'text', text: wantAll })
  assert.deepEqual(ev.value(0, cell('J2')), { kind: 'text', text: '4,12,13,902,6,14,15,21,903,30,31' })

  const visited = collectRangeCells(ev, 0, 'A1:H5')
  assert.equal(visited.cells.length, 26)
  for (let i = 1; i < visited.cells.length; i++) {
    const prev = visited.cells[i - 1]
    const cur = visited.cells[i]
    assert.ok(
      prev.row < cur.row || (prev.row === cur.row && prev.col < cur.col),
      `cells out of order at ${i}: ${JSON.stringify(prev)} -> ${JSON.stringify(cur)}`,
    )
  }
})

test('spill range lookups: blocked spill, empty spill values, sparse sheets, early exit, and invalidation', () => {
  const cells: Record<string, string> = {
    A1: '=SEQUENCE(3, 1)',
    A2: 'block',
    C1: '10',
    C3: '30',
    E1: '=TRANSPOSE(C1:C3)',
    E3: '=MAP(SEQUENCE(1, 3), LAMBDA(x, IF(x=2, "", x)))',
    I1: '=COUNTA(E1:G1)',
    I2: '=SUM(E1:G1)',
    I3: '=COUNTA(E3:G3)',
    I4: '=COUNT(E3:G3)',
    I5: '=COUNTIF(E3:G3, "")',
    I6: '=TEXTJOIN("|", FALSE, E3:G3)',
  }
  const ev = new F.Evaluator([{ name: 'Sheet1', cells }])
  assert.deepEqual(ev.value(0, cell('A1')), { kind: 'error', text: '#SPILL!' })
  assert.deepEqual(ev.value(0, cell('A2')), { kind: 'text', text: 'block' })
  assert.deepEqual(ev.value(0, cell('A3')), { kind: 'empty' })
  assert.deepEqual(ev.value(0, cell('I1')), { kind: 'number', num: 3 })
  assert.deepEqual(ev.value(0, cell('I2')), { kind: 'number', num: 40 })
  assert.deepEqual(ev.value(0, cell('I3')), { kind: 'number', num: 3 })
  assert.deepEqual(ev.value(0, cell('I4')), { kind: 'number', num: 2 })
  assert.deepEqual(ev.value(0, cell('I5')), { kind: 'number', num: 1 })
  assert.deepEqual(ev.value(0, cell('I6')), { kind: 'text', text: '1||3' })

  // Clearing the obstruction in A2 must unblock A1's spill after invalidateCells.
  cells.A2 = ''
  ev.invalidateCells(0, [{ cell: cell('A2'), before: 'block', after: '' }])
  assert.deepEqual(ev.value(0, cell('A1')), { kind: 'number', num: 1 })
  assert.deepEqual(ev.value(0, cell('A2')), { kind: 'number', num: 2 })
  assert.deepEqual(ev.value(0, cell('A3')), { kind: 'number', num: 3 })

  // Sparse sheet & early exit.
  const sparse: Record<string, string> = {
    A1: '10',
    A25000: '=SEQUENCE(5, 1, 1)',
    A50000: '20',
    B1: '=SUM(A1:A50000)',
  }
  const sparseEv = new F.Evaluator([{ name: 'Sparse', cells: sparse }])
  assert.deepEqual(sparseEv.value(0, cell('B1')), { kind: 'number', num: 45 })
  assert.equal(collectRangeCells(sparseEv, 0, 'A1:A50000').cells.length, 7)

  const range = R.parseRange('A1:A50000')!
  let visited = 0
  sparseEv.eachCell({ sheet: 0, r: range, empty: false }, () => {
    visited++
    return visited < 3
  })
  assert.equal(visited, 3)

  // Cross-sheet spill invalidation (Sheet2 spills based on Sheet1!A1).
  const s1: Record<string, string> = { A1: '3' }
  const s2: Record<string, string> = { B1: '=SEQUENCE(Sheet1!A1, 1)', C1: '=SUM(B1:B10)' }
  const crossEv = new F.Evaluator([
    { name: 'Sheet1', cells: s1 },
    { name: 'Sheet2', cells: s2 },
  ])
  assert.deepEqual(crossEv.value(1, cell('C1')), { kind: 'number', num: 6 })
  s1.A1 = '5'
  crossEv.invalidateCells(0, [{ cell: cell('A1'), before: '3', after: '5' }])
  assert.deepEqual(crossEv.value(1, cell('C1')), { kind: 'number', num: 15 })
})

test('spill range lookups: performance benchmark (disjoint, partial overlap, many regions)', () => {
  // 1. Disjoint: 10,000-cell spill + 2,000 disjoint SUM formulas.
  const disjointCells: Record<string, string> = { Z1: '=SEQUENCE(10000, 1)' }
  for (let i = 1; i <= 2010; i++) {
    disjointCells[`A${i}`] = String(i)
    disjointCells[`B${i}`] = String(i * 2)
  }
  for (let i = 1; i <= 2000; i++) {
    disjointCells[`D${i}`] = `=SUM(A${i}:B${i + 9})`
  }
  const ev1 = new F.Evaluator([{ name: 'Disjoint', cells: disjointCells }])
  const t0 = performance.now()
  assert.deepEqual(ev1.value(0, { row: 0, col: 25 }), { kind: 'number', num: 1 })
  for (let r = 0; r < 2000; r++) {
    const v = ev1.value(0, { row: r, col: 3 })
    assert.equal(v.kind, 'number')
  }
  const disjointMs = performance.now() - t0
  console.log(`[bench] TS 2,000x disjoint SUM with 10,000-cell spill: ${disjointMs.toFixed(1)}ms`)
  assert.ok(disjointMs < 500, `disjoint spill queries took ${disjointMs.toFixed(1)}ms`)

  // 2. Partial overlap: 10,000-cell spill + 2,000 overlapping 10-row SUM formulas.
  const overlapCells: Record<string, string> = { Z1: '=SEQUENCE(10000, 1)' }
  for (let i = 1; i <= 2000; i++) {
    overlapCells[`D${i}`] = `=SUM(Z${i}:Z${i + 9})`
  }
  const ev2 = new F.Evaluator([{ name: 'Overlap', cells: overlapCells }])
  const t1 = performance.now()
  assert.deepEqual(ev2.value(0, { row: 0, col: 25 }), { kind: 'number', num: 1 })
  for (let r = 0; r < 2000; r++) {
    const v = ev2.value(0, { row: r, col: 3 })
    assert.equal(v.kind, 'number')
    const start = r + 1
    assert.equal(v.num, (10 * (start + start + 9)) / 2)
  }
  const overlapMs = performance.now() - t1
  console.log(`[bench] TS 2,000x partial-overlap SUM(10 rows) into 10,000-cell spill: ${overlapMs.toFixed(1)}ms`)
  assert.ok(overlapMs < 500, `partial-overlap spill queries took ${overlapMs.toFixed(1)}ms`)

  // 3. Many regions disjoint: 200 spill regions (20,000 spilled cells) + 2,000 disjoint SUMs.
  const manyCells: Record<string, string> = {}
  for (let k = 0; k < 200; k++) {
    manyCells[`M${k * 50 + 1}`] = '=SEQUENCE(50, 2)'
  }
  for (let i = 1; i <= 2010; i++) {
    manyCells[`A${i}`] = String(i)
    manyCells[`B${i}`] = String(i * 2)
  }
  for (let i = 1; i <= 2000; i++) {
    manyCells[`D${i}`] = `=SUM(A${i}:B${i + 9})`
  }
  const ev3 = new F.Evaluator([{ name: 'Many', cells: manyCells }])
  const t2 = performance.now()
  for (let k = 0; k < 200; k++) {
    ev3.value(0, { row: k * 50, col: 12 })
  }
  for (let r = 0; r < 2000; r++) {
    const v = ev3.value(0, { row: r, col: 3 })
    assert.equal(v.kind, 'number')
  }
  const manyMs = performance.now() - t2
  console.log(`[bench] TS 2,000x disjoint SUM with 200 spill regions (20k cells): ${manyMs.toFixed(1)}ms`)
  assert.ok(manyMs < 750, `many-regions disjoint spill queries took ${manyMs.toFixed(1)}ms`)
})
