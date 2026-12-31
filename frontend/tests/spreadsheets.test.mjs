// Headless checks for the spreadsheet engine and grid logic: the shared
// formula fixture (also run by the Go engine), reference shifting, selection
// and keyboard movement, fill, undo/redo, number formats, sort and filter,
// conditional formatting and RTL layout. Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
const root = fileURLToPath(new URL('..', import.meta.url))
const fixture = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/formulas.json', import.meta.url), 'utf8'))

const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') {
      return `export class RuntimeError extends Error {}
export const Call = { ByName: async () => [], RuntimeError }
export class CancellablePromise extends Promise { cancel() {} }
export const Browser = { OpenURL: async () => undefined }
export const Clipboard = { SetText: async () => true, Text: async () => '' }
export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
export const isDesktopRuntime = () => false`
    }
  },
}

let server
let F
let FC
let W
let S
let Fmt
let L
let H
let C
let Ch
let Layers
let XY
let elapsed
let review
let scale
let chartSource, chartCellRef, observationID

before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-spreadsheets', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin],
  })
  F = await server.ssrLoadModule('/src/lib/spreadsheets/formula.ts')
  FC = await server.ssrLoadModule('/src/lib/spreadsheets/formulaCatalog.ts')
  W = await server.ssrLoadModule('/src/lib/spreadsheets/workbook.ts')
  S = await server.ssrLoadModule('/src/lib/spreadsheets/selection.ts')
  Fmt = await server.ssrLoadModule('/src/lib/spreadsheets/format.ts')
  L = await server.ssrLoadModule('/src/lib/spreadsheets/layout.ts')
  H = await server.ssrLoadModule('/src/lib/spreadsheets/history.ts')
  C = await server.ssrLoadModule('/src/lib/spreadsheets/controller.svelte.ts')
  Ch = await server.ssrLoadModule('/src/lib/spreadsheets/chart.ts')
  Layers = await server.ssrLoadModule('/src/lib/spreadsheets/chartLayers.ts')
  const source = await server.ssrLoadModule('/src/lib/spreadsheets/chartSource.ts')
  chartSource = source.chartSource
  chartCellRef = source.chartCellRef
  observationID = source.observationID
  scale = await server.ssrLoadModule('/src/lib/spreadsheets/chartScale.ts')
  review = await server.ssrLoadModule('/src/lib/spreadsheets/chartReview.svelte.ts')
  elapsed = await server.ssrLoadModule('/src/lib/spreadsheets/chartElapsed.ts')
  XY = await server.ssrLoadModule('/src/lib/spreadsheets/chartXY.ts')
})

after(async () => { await server?.close() })

function expected(value) {
  if (typeof value === 'number') return { kind: 'number', num: value }
  if (typeof value === 'boolean') return { kind: 'bool', bool: value }
  if (typeof value === 'string' && value.startsWith('#')) return { kind: 'error', text: value }
  return { kind: 'text', text: value }
}

function check(c, order) {
  const evaluator = new F.Evaluator(c.sheets, c.scriptCache ? { scriptCache: c.scriptCache } : undefined)
  const keys = Object.keys(c.expect)
  for (const key of order === 'reverse' ? [...keys].reverse() : keys) {
    const [sheetName, ref] = key.includes('!') ? key.split('!') : [c.sheets[0].name, key]
    const sheet = c.sheets.findIndex(s => s.name === sheetName)
    const m = /^([A-Z]+)(\d+)$/.exec(ref)
    let col = 0
    for (const ch of m[1]) col = col * 26 + ch.charCodeAt(0) - 64
    const got = evaluator.value(sheet, { row: Number(m[2]) - 1, col: col - 1 })
    const want = expected(c.expect[key])
    if (want.kind === 'number' && got.kind === 'number') {
      assert.ok(Math.abs(got.num - want.num) <= 1e-9 * Math.max(1, Math.abs(want.num)), `${c.name} ${key}: ${got.num} != ${want.num}`)
    } else {
      assert.deepEqual(got, want, `${c.name} ${key}`)
    }
  }
}

test('formula fixture shared with the Go engine', () => {
  for (const c of fixture) {
    check(c, 'forward')
    check(c, 'reverse')
  }
})

const cell = ref => {
  const m = /^([A-Z]+)(\d+)$/.exec(ref)
  let col = 0
  for (const ch of m[1]) col = col * 26 + ch.charCodeAt(0) - 64
  return { row: Number(m[2]) - 1, col: col - 1 }
}
const book = (cells, extra = {}) => W.normalizeWorkbook({ active: 0, sheets: [{ name: 'Sheet1', rtl: false, cells, freeze: { rows: 0, cols: 0 }, print: { fitWidth: true, repeatRows: 0 }, ...extra }] })

test('formula references shift, adjust and rename', () => {
  assert.equal(F.shiftFormula('=A1+$B$2+B$3+$C4', 2, 1), '=B3+$B$2+C$3+$C6')
  assert.equal(F.shiftFormula('=SUM(A1:A3)', 1, 0), '=SUM(A2:A4)')
  assert.equal(F.shiftFormula('=A1', -1, 0), '=#REF!')
  assert.equal(F.shiftFormula('="A1"&A1', 1, 0), '="A1"&A2')
  assert.equal(F.shiftFormula('=Data!B2*2', 1, 0), '=Data!B3*2')
  // Inserting two rows at row 3 (index 2) moves references at or below it.
  assert.equal(F.adjustFormula('=A2+A3+SUM(A1:A5)', 'Sheet1', 'Sheet1', 'row', 2, 2), '=A2+A5+SUM(A1:A7)')
  // Deleting the referenced row gives #REF!; other sheets' references stay.
  assert.equal(F.adjustFormula('=B4+Other!B4', 'Sheet1', 'Sheet1', 'row', 3, -1), '=#REF!+Other!B4')
  assert.equal(F.adjustFormula('=Sheet1!C1', 'Other', 'Sheet1', 'col', 0, 1), '=Sheet1!D1')
  assert.equal(F.renameSheetInFormula("=Sheet1!A1+'Sheet1'!B2", 'sheet1', 'ޝީޓް'), "='ޝީޓް'!A1+'ޝީޓް'!B2")
  assert.deepEqual(F.formulaReferences('=SUM(A1:B2)+C3').map(r => [r.range.start, r.range.end]),
    [[{ row: 0, col: 0 }, { row: 1, col: 1 }], [{ row: 2, col: 2 }, { row: 2, col: 2 }]])
})

test('selection and keyboard movement', () => {
  const filledCells = new Set(['A1', 'A2', 'A3', 'A7'])
  const ctx = rtl => ({ rtl, filled: c => filledCells.has(String.fromCharCode(65 + c.col) + (c.row + 1)), used: { rows: 7, cols: 3 } })
  const start = S.at(cell('A1'))
  const move = (sel, key, opts = {}, rtl = false) => S.moveSelection(sel, { key, shift: !!opts.shift, mod: !!opts.mod }, ctx(rtl))
  assert.deepEqual(move(start, 'ArrowDown').active, cell('A2'))
  assert.deepEqual(move(start, 'ArrowRight').active, cell('B1'))
  // In an RTL sheet column A is on the right, so ArrowLeft moves to B.
  assert.deepEqual(move(start, 'ArrowLeft', {}, true).active, cell('B1'))
  assert.deepEqual(move(start, 'ArrowRight', {}, true).active, cell('A1'))
  // Cmd+Down runs to the end of the block, then jumps to the next block.
  const end = move(start, 'ArrowDown', { mod: true })
  assert.deepEqual(end.active, cell('A3'))
  assert.deepEqual(move(end, 'ArrowDown', { mod: true }).active, cell('A7'))
  const extended = move(start, 'ArrowDown', { shift: true })
  assert.deepEqual(S.selectionRange(extended), { start: cell('A1'), end: cell('A2') })
  // Tab and Enter wrap inside a multi-cell selection.
  const block = { anchor: cell('A1'), active: cell('B2') }
  const inside = { anchor: cell('A1'), active: cell('A1') }
  const sel = { anchor: block.anchor, active: block.active }
  assert.deepEqual(move(sel, 'Tab').active, cell('A1'))
  assert.deepEqual(move({ anchor: cell('B2'), active: cell('A1') }, 'Enter').active, cell('A2'))
  assert.deepEqual(move(inside, 'Home').active, cell('A1'))
  assert.deepEqual(move(inside, 'End', { mod: true }).active, cell('C7'))
  const columns = S.selectColumns(S.at(cell('B3')))
  assert.ok(S.isWholeColumns(S.selectionRange(columns)))
  assert.equal(S.selectionRange(columns).start.col, 1)
  const rows = S.selectRows(S.at(cell('B3')))
  assert.ok(S.isWholeRows(S.selectionRange(rows)))
  assert.equal(S.selectionRange(rows).start.row, 2)
})

test('fill down, fill right and fill selection shift formulas', () => {
  const wb = book({ A1: '1', B1: '=A1*2', A2: '2', A3: '3' })
  const patch = W.fill(wb, 0, { start: cell('B1'), end: cell('B3') }, 'down')
  assert.equal(wb.sheets[0].cells.B2, '=A2*2')
  assert.equal(wb.sheets[0].cells.B3, '=A3*2')
  assert.equal(patch.cells.length, 2)
  W.fill(wb, 0, { start: cell('B1'), end: cell('D1') }, 'right')
  assert.equal(wb.sheets[0].cells.D1, '=C1*2')
  W.fillSelection(wb, 0, { start: cell('E1'), end: cell('E2') }, cell('E1'), '=A1+1')
  assert.equal(wb.sheets[0].cells.E2, '=A2+1')
})

test('undo and redo through the controller', () => {
  let saves = 0
  const ctl = new C.SheetController(() => { saves++ })
  ctl.load(book({ A1: '5' }))
  ctl.selection = S.at(cell('A2'))
  ctl.startEdit('=A1*3', 'enter')
  assert.equal(ctl.commitEdit(), true)
  assert.deepEqual(ctl.value(cell('A2')), { kind: 'number', num: 15 })
  ctl.selection = { anchor: cell('A1'), active: cell('A2') }
  ctl.toggle('bold')
  assert.equal(ctl.sheet.styles.A1.bold, true)
  ctl.insert('row', false)
  assert.equal(ctl.raw(cell('A4')), '=A3*3')
  ctl.undo()
  assert.equal(ctl.raw(cell('A2')), '=A1*3')
  ctl.undo()
  assert.equal(ctl.sheet.styles.A1, undefined)
  ctl.undo()
  assert.equal(ctl.raw(cell('A2')), '')
  assert.equal(ctl.canUndo, false)
  ctl.redo()
  ctl.redo()
  assert.equal(ctl.raw(cell('A2')), '=A1*3')
  assert.equal(ctl.sheet.styles.A1.bold, true)
  assert.ok(saves >= 8)
  // A locked grid (the AI is writing) refuses edits.
  ctl.locked = true
  ctl.setInput(cell('C1'), 'x')
  assert.equal(ctl.raw(cell('C1')), '')
  const history = new H.History(2)
  history.push({ kind: 'cells', sheet: 0, cells: [], styles: [] })
  history.push({ kind: 'cells', sheet: 0, cells: [], styles: [] })
  history.push({ kind: 'cells', sheet: 0, cells: [], styles: [] })
  assert.ok(history.undo() && history.undo() && !history.undo())
})

test('clipboard round trip keeps tabs, quotes and relative formulas', () => {
  const rows = W.parseTSV('a\t"b\tc"\n"say ""hi"""\t\n')
  assert.deepEqual(rows, [['a', 'b\tc'], ['say "hi"', '']])
  assert.equal(W.toTSV(rows), 'a\t"b\tc"\n"say ""hi"""\t')
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '2', B1: '=A1*10' }))
  ctl.selection = S.at(cell('B1'))
  const text = ctl.copy()
  assert.equal(text, '20')
  ctl.selection = S.at(cell('B3'))
  ctl.paste(W.parseTSV(text), text)
  assert.equal(ctl.raw(cell('B3')), '=A3*10')
  ctl.selection = S.at(cell('D1'))
  ctl.paste([['x', 'y']], 'x\ty')
  assert.equal(ctl.raw(cell('E1')), 'y')
})

test('number formats', () => {
  const n = v => ({ kind: 'number', num: v })
  assert.equal(Fmt.formatValue(n(1234.5), { format: 'number' }), '1,234.50')
  assert.equal(Fmt.formatValue(n(-1234.567), { format: 'number', decimals: 1 }), '-1,234.6')
  assert.equal(Fmt.formatValue(n(0.125), { format: 'percent', decimals: 1 }), '12.5%')
  assert.equal(Fmt.formatValue(n(1500), { format: 'currency' }), 'MVR 1,500.00')
  assert.equal(Fmt.formatValue(n(-3.5), { format: 'currency', currency: 'USD' }), '-$3.50')
  assert.equal(Fmt.formatValue(n(7), { format: 'currency', currency: '€', decimals: 0 }), '€ 7')
  assert.equal(Fmt.formatValue(n(45366), { format: 'date' }), '2024-03-15')
  assert.equal(Fmt.formatValue(n(0.1 + 0.2), {}), '0.3')
  assert.equal(Fmt.formatValue({ kind: 'text', text: 'ބަތް' }, { format: 'number' }), 'ބަތް')
  assert.equal(Fmt.defaultAlign(n(1)), 'end')
})

test('sort keeps rows together and filter hides rows', () => {
  const wb = book({ A1: 'name', B1: 'score', A2: 'Ali', B2: '30', A3: 'ނާޒިމް', B3: '10', A4: 'Sara', B4: '', A5: 'Hawwa', B5: '20', C2: '=B2*2', C3: '=B3*2', C5: '=B5*2' })
  const evaluator = new F.Evaluator(wb.sheets)
  W.sortRange(wb, 0, { start: cell('A1'), end: cell('C5') }, 1, true, c => evaluator.value(0, c), true)
  const cells = wb.sheets[0].cells
  assert.deepEqual(['A2', 'A3', 'A4', 'A5'].map(r => cells[r]), ['ނާޒިމް', 'Hawwa', 'Ali', 'Sara'])
  assert.equal(cells.C2, '=B2*2')
  assert.equal(cells.C4, '=B4*2')
  assert.equal(cells.A1, 'name')
  const after = new F.Evaluator(wb.sheets)
  W.sortRange(wb, 0, { start: cell('A2'), end: cell('C5') }, 1, false, c => after.value(0, c))
  assert.deepEqual(['A2', 'A3', 'A4', 'A5'].map(r => wb.sheets[0].cells[r]), ['Ali', 'Hawwa', 'ނާޒިމް', 'Sara'])
  const display = c => wb.sheets[0].cells[String.fromCharCode(65 + c.col) + (c.row + 1)] ?? ''
  const range = { start: cell('A1'), end: cell('B5') }
  assert.deepEqual([...W.filteredRows(range, [{ col: 0, values: ['Ali', 'Sara'] }], display)].sort(), [2, 3])
  assert.deepEqual([...W.filteredRows(range, [{ col: 0, contains: 'aw' }], display)].sort(), [1, 3, 4])
  assert.deepEqual(W.columnValues(range, 0, display), ['Ali', 'Hawwa', 'Sara', 'ނާޒިމް'])
})

test('conditional formatting and validation', () => {
  const n = v => ({ kind: 'number', num: v })
  assert.equal(Fmt.conditionMatches({ op: 'gt', value: '10' }, n(11)), true)
  assert.equal(Fmt.conditionMatches({ op: 'gt', value: '10' }, n(10)), false)
  assert.equal(Fmt.conditionMatches({ op: 'lt', value: '10' }, { kind: 'text', text: '5' }), false)
  assert.equal(Fmt.conditionMatches({ op: 'between', value: '20', value2: '10' }, n(15)), true)
  assert.equal(Fmt.conditionMatches({ op: 'eq', value: 'yes' }, { kind: 'text', text: 'YES' }), true)
  assert.equal(Fmt.conditionMatches({ op: 'contains', value: 'ބަ' }, { kind: 'text', text: 'ބަތް' }), true)
  assert.equal(Fmt.conditionMatches({ op: 'gt', value: '1' }, { kind: 'empty' }), false)
  const sheet = book({ B2: '50' }, { styles: { B2: { bold: true } }, conditional: [{ range: 'B1:B9', op: 'gt', value: '40', style: { fill: '#ff0000' } }] }).sheets[0]
  assert.deepEqual(Fmt.effectiveStyle(sheet, cell('B2'), 'B2', n(50)), { bold: true, fill: '#ff0000' })
  assert.deepEqual(Fmt.effectiveStyle(sheet, cell('B2'), 'B2', n(5)), { bold: true })
  assert.equal(Fmt.validateInput({ range: 'A1', type: 'list', values: ['Yes', 'No'] }, 'yes'), null)
  assert.match(Fmt.validateInput({ range: 'A1', type: 'list', values: ['Yes', 'No'] }, 'Maybe'), /Choose one of/)
  assert.match(Fmt.validateInput({ range: 'A1', type: 'number', min: '1', max: '5' }, '9'), /at most 5/)
  assert.match(Fmt.validateInput({ range: 'A1', type: 'date', min: '2024-01-01' }, '2023-05-01'), /at least/)
  assert.equal(Fmt.validateInput({ range: 'A1', type: 'date' }, '2024-02-29'), null)
  assert.equal(Fmt.safeColor('red;background:url(x)'), false)
  const ctl = new C.SheetController(() => {})
  ctl.load(book({}, { validation: [{ range: 'A1:A5', type: 'number', min: '0' }] }))
  ctl.setInput(cell('A1'), '-1')
  assert.equal(ctl.raw(cell('A1')), '')
  assert.match(ctl.notice, /at least 0/)
})

test('wrapping defaults on and persists explicit toggles through range edits and undo', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: 'Product and service name', B1: 'Delivery window' }, { styles: { B1: { bold: true } } }))
  ctl.selection = { anchor: cell('A1'), active: cell('B1') }
  assert.equal(Fmt.wrapsText(ctl.style(cell('A1'))), true)
  assert.equal(Fmt.wrapsText(ctl.style(cell('B1'))), true)
  ctl.toggle('wrap')
  assert.deepEqual(ctl.style(cell('A1')), { wrap: false })
  assert.deepEqual(ctl.style(cell('B1')), { bold: true, wrap: false })
  assert.equal(Fmt.wrapsText(ctl.style(cell('A1'))), false)
  ctl.toggle('wrap')
  assert.equal(ctl.style(cell('B1')).wrap, true)
  ctl.undo()
  assert.equal(ctl.style(cell('A1')).wrap, false)
  ctl.undo()
  assert.equal(ctl.style(cell('A1')), undefined)
  ctl.redo()
  assert.equal(ctl.style(cell('A1')).wrap, false)
})

test('auto heights use the tallest wrapped cell and keep frozen panes and hit-testing aligned', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({}, { cols: { A: 94 }, rows: { 2: 33 } }))
  const cols = new L.Axis(ctl.sheet.cols, L.DEFAULT_COL_WIDTH, 26, false)
  assert.equal(cols.size(0), 94)
  assert.equal(cols.size(1), 152)
  const measured = new Map([['A1', 42.1], ['B1', 60.2], ['C1', 24], ['A2', 78], ['B3', 48], ['A4', 999]])
  const heights = L.autoRowHeights(measured)
  assert.deepEqual(heights, { 1: 61, 2: 78, 3: 48, 4: L.MAX_AUTO_ROW_HEIGHT })
  const rows = new L.Axis({ ...heights, ...ctl.sheet.rows }, L.DEFAULT_ROW_HEIGHT, 200, true)
  assert.equal(rows.size(1), 33)
  assert.equal(rows.size(4), L.DEFAULT_ROW_HEIGHT)
  const scroll = { x: 12, y: 28 }
  const frozen = { rows: 1, cols: 1 }
  const box = L.cellBox(cols, rows, cell('B3'), scroll, frozen)
  assert.deepEqual(box, { inline: L.HEADER_WIDTH + 94 - 12, block: L.HEADER_HEIGHT + 61 + 33 - 28, width: 152, height: 48 })
  const hit = y => L.cellAtPoint(cols, rows, box.inline + 24, y, scroll, frozen)
  assert.deepEqual(hit(L.HEADER_HEIGHT + 60), cell('B1'))
  assert.deepEqual(hit(box.block - 1), cell('B2'))
  assert.deepEqual(hit(box.block), cell('B3'))
  assert.deepEqual(hit(box.block + box.height - 1), cell('B3'))
  assert.deepEqual(hit(box.block + box.height), cell('B4'))
  assert.deepEqual(L.cellAtPoint(cols, rows, 10, box.block, scroll, frozen), { row: 2, col: -1 })
  measured.delete('B1')
  assert.equal(L.autoRowHeights(measured)[1], 43)
  ctl.resize('row', 0, L.DEFAULT_ROW_HEIGHT)
  assert.equal(ctl.sheet.rows[1], L.DEFAULT_ROW_HEIGHT)
  ctl.resize('row', 0)
  assert.equal(ctl.sheet.rows[1], undefined)
})

test('RTL layout mirrors offsets, borders and pointer positions', () => {
  const cols = new L.Axis({ B: 50 }, 100, 26, false)
  assert.equal(cols.offset(0), 0)
  assert.equal(cols.offset(2), 150)
  assert.equal(cols.indexAt(120), 1)
  assert.equal(cols.indexAt(151), 2)
  assert.deepEqual(cols.window(0, 160, 0), { start: 0, end: 2 })
  const rows = new L.Axis({ 3: 0 }, 26, 100, true)
  assert.equal(rows.size(2), 0)
  assert.equal(rows.offset(4), 78)
  // A pointer 30px from the right edge of an RTL grid is 30px along the inline axis.
  assert.equal(L.inlineOffset(970, 0, 1000, true), 30)
  assert.equal(L.inlineOffset(30, 0, 1000, false), 30)
  // Left and right borders follow the sheet direction.
  const css = Fmt.styleCss({ border: { left: 'thin', right: 'medium' } }, true)
  assert.match(css, /border-right:1px solid/)
  assert.match(css, /border-left:2px solid/)
  assert.deepEqual(Fmt.presetBorder('outer', 'thin', cell('B2'), { start: cell('B2'), end: cell('C3') }), { top: 'thin', left: 'thin' })
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '1' }))
  ctl.setRTL(true)
  assert.equal(ctl.rtl, true)
  ctl.undo()
  assert.equal(ctl.rtl, false)
})

test('rows, columns and sheets keep formulas and rules consistent', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '1', A2: '2', A3: '=SUM(A1:A2)', B1: '=A3' }, { conditional: [{ range: 'A2:A3', op: 'gt', value: '1', style: { bold: true } }] }))
  ctl.selection = S.at(cell('A1'))
  ctl.remove('row')
  assert.equal(ctl.raw(cell('A2')), '=SUM(#REF!:A1)')
  assert.equal(ctl.sheet.conditional[0].range, 'A1:A2')
  ctl.undo()
  ctl.selection = S.at(cell('A1'))
  ctl.insert('col', false)
  assert.equal(ctl.raw(cell('C1')), '=B3')
  ctl.addSheet()
  assert.equal(ctl.sheets.length, 2)
  ctl.selectSheet(1)
  ctl.setInput(cell('A1'), '=Sheet1!B3*2')
  assert.deepEqual(ctl.value(cell('A1')), { kind: 'number', num: 6 })
  assert.equal(ctl.renameSheet(0, 'Sheet2'), 'A sheet named "Sheet2" already exists')
  assert.equal(ctl.renameSheet(0, 'Data'), null)
  assert.equal(ctl.raw(cell('A1')), '=Data!B3*2')
  ctl.moveSheet(1, 0)
  assert.equal(ctl.sheets[0].name, 'Sheet2')
  ctl.deleteSheet(1)
  assert.deepEqual(ctl.value(cell('A1')), { kind: 'error', text: '#REF!' })
  ctl.undo()
  assert.deepEqual(ctl.value(cell('A1')), { kind: 'number', num: 6 })
})

test('find and replace, summaries and charts', () => {
  const wb = book({ A1: 'Male', A2: 'male', A3: '=A1&"x"', B1: '10', B2: '20', B3: '5' })
  wb.sheets.push(W.newSheet('Other'))
  wb.sheets[1].cells = { A1: 'male' }
  const display = (sheet, c) => new F.Evaluator(wb.sheets).value(sheet, c).text ?? ''
  assert.equal(W.findAll(wb, 'male', { matchCase: false, allSheets: false, sheet: 0 }, display).length, 3)
  assert.equal(W.findAll(wb, 'male', { matchCase: true, allSheets: true, sheet: 0 }, display).length, 2)
  const matches = W.findAll(wb, 'male', { matchCase: false, allSheets: true, sheet: 0 }, display)
  const patch = W.replaceAll(wb, 'male', 'F', { matchCase: false, allSheets: true, sheet: 0 }, matches)
  assert.equal(patch.kind, 'workbook')
  assert.deepEqual([wb.sheets[0].cells.A1, wb.sheets[0].cells.A2, wb.sheets[0].cells.A3, wb.sheets[1].cells.A1], ['F', 'F', '=A1&"x"', 'F'])
  const summary = W.summarize([{ kind: 'number', num: 2 }, { kind: 'text', text: 'x' }, { kind: 'number', num: 4 }, { kind: 'empty' }])
  assert.deepEqual(summary, { sum: 6, count: 3, numbers: 2, average: 3 })
  const groups = W.groupSummary({ start: cell('A1'), end: cell('B3') }, 0, 1,
    c => ['F', 'F', 'M'][c.row] ?? '', c => ({ kind: 'number', num: [10, 20, 5][c.row] }), false)
  assert.deepEqual(groups.map(g => [g.key, g.count, g.sum]), [['F', 2, 30], ['M', 1, 5]])
  const data = Ch.chartData({ start: cell('A1'), end: cell('B3') }, (row, col) =>
    [[{ kind: 'text', text: 'Month' }, { kind: 'text', text: 'Sales' }], [{ kind: 'text', text: 'Jan' }, { kind: 'number', num: 3 }], [{ kind: 'text', text: 'Feb' }, { kind: 'number', num: 1 }]][row][col])
  assert.deepEqual(data.labels, ['Jan', 'Feb'])
  assert.equal(data.series[0].name, 'Sales')
  assert.deepEqual(data.series[0].values, [3, 1])
  assert.equal(Ch.pieSlices(data, 50, 50, 40).length, 2)
  assert.deepEqual(Ch.axis([0, 7]).ticks.at(-1) >= 7, true)
})

test('deep formula chains and deeply nested formulas fail cleanly', () => {
  const cells = { A1: '1' }
  const last = 100_000
  for (let row = 2; row <= last; row++) cells['A' + row] = '=A' + (row - 1) + '+1'
  const sheets = [{ name: 'Deep', cells }]
  const at = (evaluator, row) => F.valueText(evaluator.value(0, { row: row - 1, col: 0 }))
  assert.equal(at(new F.Evaluator(sheets), last), '#REF!')
  assert.equal(at(new F.Evaluator(sheets), F.MAX_EVAL_DEPTH), String(F.MAX_EVAL_DEPTH))
  // Read from the top, every cell is one step from a cached one.
  const fresh = new F.Evaluator(sheets)
  for (let row = 1; row <= 2000; row++) assert.equal(at(fresh, row), String(row))

  const nested = (open, close, levels) => open.repeat(levels) + '1' + close.repeat(levels)
  for (const [open, close] of [['(', ')'], ['ABS(', ')'], ['-', '']]) {
    assert.doesNotThrow(() => F.parseFormula(nested(open, close, F.MAX_PARSE_DEPTH)))
    assert.throws(() => F.parseFormula(nested(open, close, F.MAX_PARSE_DEPTH + 1)), /nested too deeply/)
    assert.throws(() => F.parseFormula(nested(open, close, 100_000)), /nested too deeply/)
  }
  const evaluator = new F.Evaluator(sheets)
  const run = src => F.valueText(evaluator.formula(0, src))
  assert.equal(run(nested('(', ')', 10_000)), '#ERROR!')
  // Operator chains parse in a loop but evaluate recursively.
  assert.equal(F.valueText(new F.Evaluator([{ name: 'S', cells: { A1: '=1' + '+1'.repeat(100_000) } }]).value(0, { row: 0, col: 0 })), '#REF!')
  assert.equal(run('1' + '+1'.repeat(999)), '1000')
})

test('Home starters fill a new workbook with headings and working formulas', async () => {
  const starters = await server.ssrLoadModule('/src/lib/spreadsheets/starters.ts')
  assert.deepEqual(starters.SHEET_STARTERS.map(item => item.id), ['blank', 'rtl', 'budget', 'tracker'])
  for (const starter of starters.SHEET_STARTERS) assert.ok(starter.name.split(' ').length <= 3, starter.name)
  const [blank, rtl, budget, tracker] = starters.SHEET_STARTERS
  const empty = { active: 0, sheets: [W.newSheet('Sheet1')] }
  assert.equal(starters.applyStarter(empty, blank), false)
  assert.equal(starters.applyStarter(empty, rtl), false)
  assert.ok(rtl.rtl)
  assert.deepEqual(empty.sheets[0].cells, {})

  const wb = { active: 0, sheets: [W.newSheet('Budget')] }
  assert.equal(starters.applyStarter(wb, budget), true)
  const sheet = wb.sheets[0]
  assert.equal(sheet.cells.A1, 'Item')
  assert.equal(sheet.cells.B7, '=SUM(B2:B6)')
  assert.equal(sheet.cells.C5, undefined)
  assert.deepEqual(sheet.styles.A1, { bold: true })
  assert.deepEqual(sheet.styles.A7, { bold: true })
  assert.deepEqual(sheet.freeze, { rows: 1, cols: 0 })
  for (const value of Object.values(sheet.cells)) if (value.startsWith('=')) assert.doesNotThrow(() => F.parseFormula(value.slice(1)), value)

  const tasks = { active: 0, sheets: [W.newSheet('Tasks')] }
  assert.equal(starters.applyStarter(tasks, tracker), true)
  assert.equal(tasks.sheets[0].cells.C3, 'In progress')
})

test('a Home thumbnail reads the stored workbook text', async () => {
  const P = await server.ssrLoadModule('/src/lib/spreadsheets/preview.ts')
  const stored = '<!-- edzet:workbook {"active":1,"sheets":[{"name":"One"},{"name":"ދެވަނަ","rtl":true}]} -->\n'
    + '## One\n\nA1\tfirst\n\n## ދެވަނަ\n\nA1\tނަން\nB1\tAmount\nB2\t=SUM(1,2)\nA3\ta\\tb\\\\c\nZ99\tfar\nnot a cell\n'
  const preview = P.previewOf(stored, 3, 2)
  assert.equal(preview.rtl, true)
  assert.equal(preview.sheets, 2)
  assert.deepEqual(preview.rows, [['ނަން', 'Amount'], ['', '=SUM(1,2)'], ['a\tb\\c', '']])
  // A body without the header, and an unreadable one, still give a grid.
  assert.deepEqual(P.previewOf('## S\n\nB1\tx\n', 1, 2), { rtl: false, sheets: 1, rows: [['', 'x']] })
  assert.deepEqual(P.previewOf('<!-- edzet:workbook {broken -->\n', 1, 1), { rtl: false, sheets: 1, rows: [['']] })
  assert.deepEqual(P.previewOf('', 1, 1).rows, [['']])
  assert.deepEqual(P.gridOf({ A1: 'a', C2: 'c', bad: 'x' }, 2, 3), [['a', '', ''], ['', '', 'c']])
})

test('chart extraction keeps the last row, all series, RTL labels, gaps and genuine zero', () => {
  const cells = { A1: 'މާލެ', B1: 'bad', C1: '0', B2: '=1/0', C2: '=""', D2: 'TRUE', N202: '77', O203: '=1000*10' }
  const e = new F.Evaluator(book(cells).sheets)
  const data = Ch.chartData({ start: cell('A1'), end: cell('O203') }, (row, col) => e.value(0, { row, col }))
  assert.equal(data.labels.length, 203)
  assert.equal(data.labels[0], 'މާލެ')
  assert.equal(data.series.length, 14)
  assert.equal(data.series[12].values[201], 77)
  assert.equal(data.series[13].values[202], 10000)
  assert.deepEqual(data.series[0].values.slice(0, 3), [null, null, null])
  assert.deepEqual(data.series[1].values.slice(0, 2), [0, null])
  assert.deepEqual(data.excluded, { text: 1, error: 1, blank: 2835, formulaEmpty: 1, boolean: 1 })
  assert.equal(data.included, 3)
})

test('chart headers are overridable, negative pie weights are refused and excessive ranges are never scanned', () => {
  const r = { start: cell('D4'), end: cell('E5') }
  const value = row => row === 3 ? F.text('Title') : F.num(-1)
  assert.equal(Ch.chartData(r, value, 'none').labels.length, 2)
  const pie = Ch.chartData(r, value, 'first', 'pie')
  assert.match(pie.problem, /E5/)
  assert.deepEqual(Ch.pieSlices(pie, 20, 20, 10), [])
  assert.match(Ch.chartData({ start: cell('A1'), end: cell('XFD1048576') }, () => assert.fail()).problem, /smaller/)
})

test('editing and repairing a chart is undoable and preserves extensions across reopen', () => {
  const ctl = new C.SheetController(() => {})
  const chart = { id: 'c', type: 'column', schema: 2, range: 'A1:B3', extensions: { future: true } }
  ctl.load(book({ B2: '1' }, { charts: [chart] }))
  ctl.change(wb => W.saveChart(wb.sheets[0], { ...chart, type: 'line', title: 'Scale' }, true))
  ctl.undo()
  assert.deepEqual(ctl.sheet.charts, [chart])
  ctl.redo()
  ctl.change(wb => W.shiftCells(wb, 0, 'row', 0, -3))
  assert.equal(ctl.sheet.charts[0].range, '#REF!')
  ctl.undo()
  ctl.load(JSON.parse(JSON.stringify(ctl.wb)))
  assert.deepEqual(ctl.sheet.charts, [{ ...chart, type: 'line', title: 'Scale' }])
})

test('chart preview matches the shared Go mixed data fixture', () => {
  const { cells, expected, range } = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/chart_mixed.json', import.meta.url), 'utf8'))
  const [start, end] = range.split(':').map(cell)
  const e = new F.Evaluator(book(cells).sheets)
  const data = Ch.chartData({ start, end }, (row, col) => e.value(0, { row, col }), 'auto', 'column', true)
  const vals = data.series.flatMap(s => s.values).filter(v => v !== null)
  assert.deepEqual({
    header: data.header, rows: data.labels.length, series: data.series.length, included: data.included,
    excluded: data.excluded, min: Math.min(...vals), max: Math.max(...vals),
  }, expected)
  assert.match(data.legacyReview, /201 rows and 13 columns/)
  assert.match(data.legacyReview, /counted as zero/)
})

test('chart follow reveals the exact card on a different sheet without recording a change', () => {
  const wb = book({ A1: 'Start here' })
  const id = 'sales[1]"'
  wb.sheets.push({ ...W.newSheet('Totals'), charts: [{ id, range: 'A1:B3', type: 'column' }] })
  const ctl = new C.SheetController(() => assert.fail('following must not save the workbook'))
  ctl.load(wb)
  ctl.locked = true
  ctl.showSheet(1)
  const scrolled = []
  const panel = { querySelectorAll: selector => {
    assert.equal(selector, '[data-chart-id]')
    return ['sales', id].map(chartId => ({ dataset: { chartId }, scrollIntoView: () => scrolled.push(chartId) }))
  } }
  Ch.revealChart(panel, ctl.sheet.charts[0].id)
  Ch.revealChart(panel, 'not present')
  assert.deepEqual(scrolled, [id])
  assert.equal(ctl.canUndo, false)
})

test('pies disclose unused columns, preserve all slices and reject zero totals', () => {
  const range = { start: cell('A1'), end: cell('C12') }
  const pie = Ch.chartData(range, (row, col) => col === 0 ? F.text('Label ' + row) : F.num(col), 'none', 'pie')
  assert.equal(pie.total, 12)
  assert.deepEqual(pie.excluded, { unusedSeries: 12 })
  assert.equal(Ch.pieSlices(pie, 100, 100, 80).length, 12)
  const zero = Ch.chartData(range, () => F.num(0), 'none', 'pie')
  assert.match(zero.problem, /total zero/)
  assert.equal(Ch.chartType('bar'), 'column')
  assert.equal(Ch.chartType('unknown'), undefined)
  assert.deepEqual(Ch.axis([-Number.MAX_VALUE, Number.MAX_VALUE]).ticks, [-Number.MAX_VALUE, Number.MAX_VALUE])
})

test('pie legend indexes skip gaps, reserve zero colors and refuse excessive slices', () => {
  const values = [F.num(0), F.EMPTY, F.num(1), F.num(2)]
  const data = Ch.chartData({ start: cell('A1'), end: cell('A4') }, row => values[row], 'none', 'pie')
  const slices = Ch.pieSlices(data, 50, 50, 40)
  assert.deepEqual(slices.map(s => s.value), [0, 1, 2])
  assert.equal(slices[0].path, '')
  assert.equal(slices[1].start, -Math.PI / 2)
  const dense = Ch.chartData({ start: cell('A1'), end: cell('A1025') }, () => F.num(1), 'none', 'pie')
  assert.match(dense.problem, /1,024/)
  assert.deepEqual(Ch.pieSlices(dense, 50, 50, 40), [])
  const sum = Ch.chartData({ start: cell('A1'), end: cell('A3') }, row => F.num(row ? 1 : 1e16), 'none', 'pie')
  assert.equal(sum.total, 1e16 + 2)
})

test('combo changes just the rate mark and retains overrides through structural edits, refresh and reopen', () => {
  const ctl = new C.SheetController(() => {})
  const chart = {
    id: 'monthly', schema: 2, type: 'combo', range: 'A1:C4', primaryTitle: 'Sales (MVR)', secondaryTitle: 'Rate (fraction)',
    series: [{ column: 'B', color: '#102030' }, { column: 'C', axis: 'secondary', color: '#b5475c', error: 0.02, trend: true }],
  }
  const cells = { A1: 'Month', B1: 'Sales', C1: 'Rate', A2: 'Jan', B2: '30000', C2: '10%', A3: 'Feb', B3: '70000', C3: '20%', A4: 'Mar', B4: '50000', C4: '30%' }
  ctl.load(book(cells, { charts: [chart] }))
  const read = () => ctl.sheet.charts[0]
  const view = () => {
    const [start, end] = read().range.split(':').map(cell)
    const data = Ch.liveChart(ctl, { start, end }, 'first', 'combo')
    return Layers.chartLayers(data, 'combo', read().series)
  }
  const before = view()
  assert.deepEqual(before.layers.map(s => s.mark), ['column', 'column'])
  assert.equal(before.primary.max, 80000)
  assert.ok(before.secondary.max >= 0.32 && before.secondary.max < 1)
  const updated = Layers.patchSeries(chart.series, 'C', { mark: 'line' })
  ctl.change(wb => W.saveChart(wb.sheets[0], { ...chart, series: updated }, true))
  assert.deepEqual(read().series, [chart.series[0], { ...chart.series[1], mark: 'line' }])
  assert.deepEqual(view().primary, before.primary)
  assert.deepEqual(view().secondary, before.secondary)
  ctl.undo()
  assert.deepEqual(read(), chart)
  ctl.redo()
  assert.equal(view().layers[1].mark, 'line')
  ctl.change(wb => W.shiftCells(wb, 0, 'row', 2, 1))
  assert.equal(read().range, 'A1:C5')
  assert.deepEqual(read().series, updated)
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 2, 1))
  assert.equal(read().range, 'A1:D5')
  assert.equal(read().series[1].column, 'D')
  ctl.change(wb => { wb.sheets[0].cells.D5 = '80%' })
  ctl.load(JSON.parse(JSON.stringify(ctl.wb)))
  const after = view()
  assert.equal(after.layers[2].mark, 'line')
  assert.equal(after.layers[2].color, '#b5475c')
  assert.equal(after.layers[2].fit.count, 3)
  assert.ok(after.secondary.max >= 0.82)
  assert.deepEqual(after.primary, before.primary)
  assert.equal(read().secondaryTitle, chart.secondaryTitle)
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 3, -1))
  assert.deepEqual(read().series, [chart.series[0]])
})

test('combo trends keep the original ordinal spacing, handle extreme scales and refuse insufficient points', () => {
  const fit = Layers.linearTrend([null, 2, null, 6, 8, null])
  assert.deepEqual(fit, { count: 3, start: 1, end: 4, first: 2, last: 8 })
  assert.equal(Layers.linearTrend([null, 2]), null)
  assert.equal(Layers.linearTrend([null, null]), null)
  assert.equal(Layers.linearTrend([0, 0]).last, 0)
  assert.equal(Layers.linearTrend([1e300, 2e300, 3e300]).last, 3e300)
  const data = Ch.chartData({ start: cell('A1'), end: cell('A3') }, row => F.num(2 * row + 2), 'none', 'combo')
  const result = Layers.chartLayers(data, 'combo', [{ column: 'A', mark: 'area', error: 3 }])
  assert.equal(result.layers[0].mark, 'area')
  assert.ok(result.primary.min <= -1 && result.primary.max >= 9)
  assert.equal(result.hasSecondary, false)
})

test('office charts normalize each side independently and preserve the original values, errors and zeros', () => {
  // Same categories as TestSignedChartStacks in the Go exporter.
  const ctl = new C.SheetController(() => {})
  ctl.load(book({
    A1: 'Month', B1: 'Total', C1: 'ޚަރަދު', D1: 'Refunds',
    A2: 'Jan', B2: '2', C2: '6', D2: '-1',
    A3: 'Feb', B3: '4', C3: '-3', D3: '-1',
    A4: 'މާލެ', B4: '0', C4: '0', D4: '0',
    A5: 'Apr', B5: '3', C5: '=1/0', D5: '2',
    A6: 'May', B6: '1', C6: '3', D6: '2',
  }))
  for (const type of ['column', 'horizontal', 'line', 'area', 'step']) {
    assert.equal(Ch.chartType(type), type)
    const data = Ch.liveChart(ctl, { start: cell('A1'), end: cell('D6') }, 'auto', type)
    const original = structuredClone(data)
    const grouped = Layers.chartLayers(data, type)
    const stacked = Layers.chartLayers(data, type, null, 'stacked')
    const percent = Layers.chartLayers(data, type, null, 'percent')
    assert.deepEqual(grouped.layers[1].values, [6, -3, 0, null, 3])
    assert.deepEqual(stacked.layers[1].values, [8, -3, 0, null, 4])
    assert.deepEqual(stacked.layers[2].values, [-1, -4, 0, 5, 6])
    assert.deepEqual(percent.layers[1].values.slice(0, 4), [100, -75, 0, null])
    assert.deepEqual(percent.layers[2].values, [-100, -100, 0, 100, 100])
    assert.equal(percent.layers[1].base[0], 25)
    assert.equal(percent.layers[1].shares[0], 75)
    assert.equal(percent.layers[2].base[1], -75)
    assert.equal(percent.layers[2].shares[1], -25)
    assert.equal(percent.layers[2].base[3], 60)
    assert.deepEqual(data, original)
    assert.equal(data.excluded.error, 1)
    assert.equal(percent.primary.min, -100)
    assert.equal(percent.primary.max, 100)
    if (type === 'column' || type === 'horizontal') {
      assert.equal(grouped.columns, 3)
      assert.equal(percent.columns, 1)
      assert.equal(stacked.layers[1].slot, 0)
    }
    const huge = Ch.chartData({ start: cell('B2'), end: cell('D2') }, () => F.num(1e308), 'none', type)
    for (const mode of ['stacked', 'percent']) {
      const overflow = Layers.chartLayers(huge, type, null, mode)
      assert.ok(overflow.invalid)
      assert.match(overflow.problem, /D2/)
    }
  }
})

test('doughnut uses a complete inner arc, skips gaps and refuses negative or zero totals', () => {
  const range = { start: cell('A1'), end: cell('C3') }
  const data = Ch.chartData(range, (row, col) => col === 1 ? [F.num(7), F.EMPTY, F.num(0)][row] : F.num(12), 'none', 'doughnut')
  assert.equal(data.total, 7)
  assert.deepEqual(data.excluded, { blank: 1, unusedSeries: 3 })
  const slices = Ch.pieSlices(data, 100, 100, 90, 50)
  assert.equal(slices.length, 2)
  assert.match(slices[0].path, /a 50 50/)
  assert.equal(slices[1].path, '')
  const negative = Ch.chartData(range, () => F.num(-1), 'none', 'doughnut')
  assert.match(negative.problem, /doughnut weight at B1/)
  assert.match(Ch.chartData(range, () => F.num(0), 'none', 'doughnut').problem, /total zero/)
})

test('XY charts retain independent X positions, break paths at gaps and scale bubble area from complete rows', () => {
  const cells = {
    A1: 'X', B1: 'އަދަދު', C1: 'Size', D1: 'Time', E1: 'Rate',
    A2: '1', B2: '12', C2: '1', D2: '3', E2: '6',
    A3: '2', B3: '5', C3: '4', D3: '11', E3: '10',
    A4: '3', B4: '=1/0', C4: '25', D4: '13', E4: '5',
    A5: '10', B5: '7', C5: '2', D5: '7', E5: '13',
  }
  const ctl = new C.SheetController(() => {})
  ctl.load(book(cells))
  const data = Ch.liveChart(ctl, { start: cell('A1'), end: cell('E5') }, 'auto', 'scatter')
  assert.equal(data.header, true)
  assert.equal(XY.xyPlot(data, 'scatter').layers.length, 4)
  assert.match(XY.xyPlot(data, 'bubble').problem, /assign/)
  const bindings = [{ column: 'B', xColumn: 'A' }, { column: 'E', xColumn: 'D', color: '#974758' }]
  for (const mark of ['points', 'straight', 'smooth']) {
    for (const hideMarkers of [false, true]) {
      const xy = XY.xyPlot(data, 'scatter', bindings.map(s => ({ ...s, mark, hideMarkers })))
      if (mark === 'points' && hideMarkers) {
        assert.match(xy.problem, /markers/)
        continue
      }
      assert.equal(xy.problem, '')
      assert.equal(xy.included, 7)
      assert.deepEqual(xy.excluded, { error: 1 })
      assert.deepEqual(xy.layers[1].x.values, [3, 11, 13, 7])
      const path = XY.xyPath(xy.layers[0], x => x, y => y, 0)
      assert.equal(path.line, { points: '', straight: 'M1,12L2,5M10,7', smooth: 'M1,12C1.5,12 1.5,5 2,5M10,7' }[mark])
      assert.equal(path.markers.split('M').length - 1, hideMarkers ? 1 : 3)
    }
  }
  const sizes = [{ column: 'B', xColumn: 'A', sizeColumn: 'C' }]
  const bubble = XY.xyPlot(data, 'bubble', sizes)
  assert.equal(bubble.maxSize, 4)
  assert.equal(XY.bubbleRadius(4, 4), 2 * XY.bubbleRadius(1, 4))
  assert.equal(XY.bubbleRadius(0, 0), 0)
  assert.equal(bubble.layers[0].gaps[2], 'B4 · error')
  assert.match(bubble.summary, /Unbound columns D, E/)
  data.series[2].values[2] = -1
  assert.match(XY.xyPlot(data, 'bubble', sizes).problem, /C4/)
  assert.match(XY.xyPlot(data, 'scatter', [{ column: 'B', xColumn: 'B' }]).problem, /distinct/)
})

test('XY structural edits shift all bound roles and expose deleted dependencies for repair', () => {
  const chart = { id: 'sizes', type: 'bubble', range: 'A1:C5' }
  const wb = book({}, { charts: [chart] })
  W.shiftCells(wb, 0, 'col', 1, 1)
  assert.deepEqual(wb.sheets[0].charts[0].series, [{ xColumn: 'A', column: 'C', sizeColumn: 'D' }])
  W.shiftCells(wb, 0, 'col', 0, 1)
  assert.deepEqual(wb.sheets[0].charts[0].series, [{ xColumn: 'B', column: 'D', sizeColumn: 'E' }])
  W.shiftCells(wb, 0, 'col', 4, -1)
  assert.equal(wb.sheets[0].charts[0].range, '#REF!')
})

test('disjoint chart bindings read only selected columns and retain original cell identities', () => {
  for (const invalid of ['A1:A3,C1:C4', 'B1:B3,A1:A3', 'A1:B3,B1:D3', 'A1:A3,', 'A1:A3,Data!C1:C3', 'A1:A3,C1:ZZ3']) {
    assert.ok(chartSource(invalid).problem, invalid)
  }
  assert.match(chartSource('A1:A3,C1:C3', true).problem, /rectangle/)
  const { range, ref } = chartSource('$a1:a3, C1:C3, d1:d3, XFD1:XFD3')
  assert.equal(ref, 'A1:A3,C1:D3,XFD1:XFD3')
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: 'Month', A2: 'May', A3: 'June', B2: '99999', C1: 'Total', C2: '8', C3: '2',
    D1: 'Rate', D2: '=""', D3: '0.5', XFD1: 'Cost', XFD2: '=1/0', XFD3: '150' }))
  const data = Ch.liveChart(ctl, range, 'auto', 'combo')
  assert.deepEqual(data.labels, ['May', 'June'])
  assert.deepEqual(data.series.map(s => s.column), ['C', 'D', 'XFD'])
  assert.deepEqual(data.series.map(s => s.values), [[8, 2], [null, 0.5], [null, 150]])
  assert.deepEqual(data.excluded, { formulaEmpty: 1, error: 1 })
  const pie = Ch.liveChart(ctl, range, 'auto', 'pie')
  assert.equal(pie.total, 10)
  assert.deepEqual(pie.excluded, { unusedSeries: 4 })
  const huge = chartSource('A1:A50001,XFD1:XFD50001').range
  assert.match(Ch.chartData(huge, () => assert.fail('read before validation')).problem, /100,000/)
})

test('disjoint chart edits move each span and style, undo a deleted dependency and survive reopen', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({}, { charts: [{ id: 'totals', type: 'combo', range: 'A1:A3,C1:D3', series: [{ column: 'D', mark: 'line' }] }] }))
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 1, 1))
  assert.equal(ctl.sheet.charts[0].range, 'A1:A3,D1:E3')
  assert.equal(ctl.sheet.charts[0].series[0].column, 'E')
  ctl.change(wb => W.shiftCells(wb, 0, 'row', 2, 1))
  assert.equal(ctl.sheet.charts[0].range, 'A1:A4,D1:E4')
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 0, -1))
  assert.equal(ctl.sheet.charts[0].range, '#REF!')
  ctl.undo()
  const copy = book({}, { charts: JSON.parse(JSON.stringify(ctl.sheet.charts)) })
  assert.equal(copy.sheets[0].charts[0].range, 'A1:A4,D1:E4')
  W.shiftCells(copy, 0, 'col', 1, -2)
  assert.equal(copy.sheets[0].charts[0].range, 'A1:C4')
  assert.deepEqual(copy.sheets[0].charts[0].series, [{ column: 'C', mark: 'line' }])
})

test('elapsed charts share tied coordinates, use calendar intervals and retain isolated line markers', () => {
  const ctl = new C.SheetController(() => {})
  const cells = { B1: 'Day', D1: 'Sales', B2: '2024-02-28', B3: '2024-02-29', B4: '45351',
    B5: '45351.5', B6: '2024-03-09', D2: '1', D4: '3', D5: '4' }
  const range = chartSource('B1:B6,D1:D6').range
  const display = { spacing: 'elapsed', hideMarkers: true }
  ctl.load(book(cells))
  for (const type of ['line', 'step', 'area']) {
    const data = Ch.liveChart(ctl, range, 'auto', type, false, display)
    assert.equal(data.problem, '')
    assert.deepEqual(data.elapsed, [45350, 45351, 45351, 45351.5, 45360])
    assert.equal(data.labels[3], '2024-02-29 (45351.5)')
    assert.deepEqual(data.elapsed.map((_, i) => elapsed.dateX(data.elapsed, i, 0, 100)), [0, 10, 10, 15, 100])
    assert.deepEqual(elapsed.dateTicks(data.elapsed, 0, 300), [0, 4])
    assert.equal(!!data.hideMarkers, type === 'line')
    for (const mode of ['grouped', 'stacked', 'percent']) {
      const { values } = Layers.chartLayers(data, type, [], mode).layers[0]
      assert.ok(elapsed.markerVisible(values, 0, data.hideMarkers))
      assert.equal(elapsed.markerVisible(values, 2, data.hideMarkers), type !== 'line')
      assert.equal(elapsed.markerVisible(values, 3, data.hideMarkers), type !== 'line')
    }
  }
  assert.equal(elapsed.dateX([61, 61], 1, 10, 20), 15)
  assert.deepEqual(elapsed.dateTicks([61, 61], 0, 300), [0])
  assert.equal(Ch.liveChart(ctl, range, 'auto', 'line').elapsed, undefined)
})

test('elapsed dates enforce Edzet bounds, reject decreasing dates without sorting, and keep cell references', () => {
  const ctl = new C.SheetController(() => {})
  const render = (value, range = 'C3:D4') => {
    ctl.load(book({ C3: '62', C4: value, D3: '4', D4: '2' }))
    return Ch.liveChart(ctl, chartSource(range).range, 'none', 'line', false, { spacing: 'elapsed' })
  }
  for (const input of ['60', '2958466', '=1/0', '2024-02-30', 'text', '']) assert.match(render(input).problem, /C4 needs a date/)
  assert.match(render('61').problem, /C4 is earlier/)
  assert.equal(render('2958465').labels[1], '9999-12-31')
  assert.match(render('62', 'C3:C4').problem, /date column/)
  assert.equal(render('62').problem, '')
})

test('inspector rejects stale summaries, changed page values, shifted rows and inconsistent gaps', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: 'Month', A2: 'May', A3: 'June', C1: 'Total', C2: '8', C3: '=1/0' }))
  const data = Ch.liveChart(ctl, chartSource('A1:A3,C1:C3').range, 'auto', 'column')
  const plot = Layers.chartLayers(data, 'column')
  const profile = { header: true, rows: 2, series: 1, included: 1, excluded: { error: 1 } }
  review.checkProfile(profile, data, plot)
  for (const patch of [{ header: false }, { rows: 4 }, { included: 0 }, { excluded: { blank: 1 } }]) {
    assert.throws(() => review.checkProfile({ ...profile, ...patch }, data, plot), /differs/)
  }
  const column = { column: 'C', values: [8, null], gaps: ['', 'error'] }
  const page = { offset: 0, firstRow: 2, labels: ['May', 'June'], columns: [column] }
  const rows = review.reviewRows(page, data, plot)
  assert.equal(rows[0].values.get('C'), 8)
  assert.equal(rows[1].values.size, 0)
  assert.throws(() => review.reviewRows({ ...page, firstRow: 3 }, data, plot), /differs/)
  assert.throws(() => review.reviewRows({ ...page, labels: ['June', 'May'] }, data, plot), /row 2/)
  for (const patch of [{ values: [0, null] }, { gaps: ['', 'blank'] }, { column: 'B' }]) {
    assert.throws(() => review.reviewRows({ ...page, columns: [{ ...column, ...patch }] }, data, plot), /differs/)
  }
})

test('inspector validates XY roles and sizes without replacing incomplete observations with zeros', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '5', B1: '7', C1: '0', B2: '6', C2: '4' }))
  const data = Ch.liveChart(ctl, chartSource('A1:C2').range, 'none', 'bubble')
  const plot = Layers.chartLayers(data, 'bubble')
  review.checkProfile({ header: false, rows: 2, series: 1, included: 1, excluded: { blank: 1 } }, data, plot)
  const column = { column: 'B', xColumn: 'A', sizeColumn: 'C', x: [5, null], values: [7, null], size: [0, null], gaps: ['', 'blank'] }
  const page = { offset: 0, firstRow: 1, labels: ['', ''], columns: [column] }
  const rows = review.reviewRows(page, data, plot)
  assert.equal(rows[0].values.get('C'), 0)
  assert.equal(rows[1].values.size, 0)
  assert.equal(data.series[1].values[1], 6)
  column.x[0] = 0
  assert.throws(() => review.reviewRows(page, data, plot), /A1/)
})

test('pie pages carry one weight column even when the profile reports extra bound fields', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: 'Jan', B1: '25', C1: '11', A2: 'Feb', B2: '50', C2: '15' }))
  const data = Ch.liveChart(ctl, chartSource('A1:C2').range, 'none', 'pie')
  const plot = Layers.chartLayers(data, 'pie')
  review.checkProfile({ header: false, rows: 2, series: 2, included: 2, denominator: 75, excluded: { unusedSeries: 2 } }, data, plot)
  const rows = review.reviewRows({ offset: 0, firstRow: 1, labels: ['Jan', 'Feb'],
    columns: [{ column: 'B', values: [25, 50], gaps: ['', ''] }] }, data, plot)
  assert.equal(rows[0].values.get('B'), 25)
  assert.equal(rows[0].values.has('C'), false)
})

test('chart palettes preserve unique category keys and explicit series colors', () => {
  const data = {
    labels: ['Jan', 'މާލެ', 'Mar'],
    series: [{ name: 'Sales', column: 'B', values: [1, 4, 2], gaps: [] }],
  }
  const points = [{ column: 'B', category: 'މާލެ', color: '#ac2578' }]
  for (const [theme, inherited] of [['classic', '#2f6fb0'], ['ocean', '#006b83'], ['ember', '#b8402a']]) {
    const plot = Layers.chartLayers(data, 'column', [], 'grouped', theme, points)
    assert.equal(plot.layers[0].color, inherited)
    assert.equal(plot.colors.get('B').get('މާލެ'), '#ac2578')
    assert.equal(plot.suspended, 0)
    const combo = Layers.chartLayers(data, 'combo', [{ column: 'B', color: '#ac2578' }], '', theme)
    assert.equal(combo.layers[0].color, '#ac2578')
  }
  for (const labels of [['Jan', 'Mar'], ['މާލެ', 'މާލެ']]) {
    const plot = Layers.chartLayers({ ...data, labels }, 'pie', [], '', 'ember', points)
    assert.equal(plot.suspended, 1)
    assert.equal(plot.colors.size, 0)
  }
})

test('numeric axes retain exact endpoints and crossing, format ticks and reject hidden observations', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ D5: 'Day', F5: 'Revenue', F6: '1', F7: '2', F8: '3' }))
  const data = Ch.liveChart(ctl, chartSource('D5:D8,F5:F8').range, 'first', 'line')
  const spec = { min: 1, max: 6, crossing: 2, grid: 'off', format: 'currency', decimals: 1 }
  const plot = Layers.chartLayers(data, 'line', [], 'grouped', '', [], spec)
  assert.deepEqual(plot.scale.ticks, [1, 2, 3, 4, 5, 6])
  assert.equal(plot.scale.labels[1], 'MVR 2.0')
  assert.equal(plot.scale.grid, false)
  assert.equal(scale.scalePosition(plot.scale, plot.scale.crossing), 0.2)
  assert.throws(() => review.checkProfile({ scale: { ...plot.scale, crossing: 3 } }, data, plot), /value axis/)
  const resolve = (overrides, type = 'line', mode = 'grouped') => scale.resolveScale(data, type, mode, overrides)
  for (const [format, first] of Object.entries({ number: '1.00', percent: '100.00%', scientific: '1.00e+00', currency: 'MVR 1.00', '': '1' })) {
    assert.equal(resolve({ min: 1, max: 6, format }).scale.labels[0], first)
  }
  const tied = resolve({ min: 0.25, max: 5.25, format: 'scientific', decimals: 1 })
  assert.deepEqual(tied.scale.labels, ['2.5e-01', '1.2e+00', '2.2e+00', '3.2e+00', '4.2e+00', '5.2e+00'])
  assert.match(resolve({ max: 1.5 }).problem, /F7/)
  assert.match(resolve({ min: 2 }).problem, /F6/)
  assert.match(resolve({ crossing: 5 }).problem, /crossing/)
  assert.match(resolve({ min: 1 }, 'horizontal').problem, /zero baseline/)
  assert.match(resolve({ crossing: 1 }, 'area').problem, /zero baseline/)
  assert.match(resolve({ grid: 'off' }, 'column', 'stacked').problem, /unstacked/)
  assert.match(resolve({ format: 'number', max: 1e20 }).problem, /too long/)
  assert.match(resolve({ format: 'percent', max: Number.MAX_VALUE }).problem, /numeric range/)
  assert.match(resolve({ format: 'currency', min: 0.001, logBase: 10 }).problem, /rounds to zero/)
  for (const bad of [{ logBase: 1 }, { min: Infinity }, { format: 'invalid' }, { grid: 'invalid' }, { decimals: 1.5 }, { decimals: 7 }]) assert.ok(resolve(bad).problem)
  assert.equal(scale.appliedScale(spec, 'step'), undefined)
  assert.equal(scale.appliedScale({ min: undefined }, 'line'), undefined)
  assert.deepEqual(scale.appliedScale({ logBase: 2, crossing: 1, grid: 'off' }, 'column'), { grid: 'off' })
})

test('logarithmic scales reject nonpositive values and preserve precise relative distances at floating point limits', () => {
  const source = chartSource('D6:D9,F6:F9').range
  const resolve = (values, logBase) => {
    const data = Ch.chartData(source, (r, c) => c === 5 && values[r - 5] != null ? F.num(values[r - 5]) : F.EMPTY, 'none', 'line')
    return scale.resolveScale(data, 'line', 'grouped', { logBase })
  }
  const axis = resolve([1, null, 100, 1000], 10).scale
  assert.deepEqual(axis.ticks, [1, 10, 100, 1000])
  assert.equal(axis.crossing, 1)
  assert.ok(Math.abs(scale.scalePosition(axis, 10) - 1 / 3) < 1e-14)
  assert.match(resolve([1, null, null, 0], 10).problem, /F9.*positive/)
  for (const [lo, hi, base] of [[0, 0, 0], [0, Number.MIN_VALUE, 0], [-Number.MAX_VALUE, Number.MAX_VALUE, 0],
    [Number.MIN_VALUE, Number.MAX_VALUE, 2], [Number.MAX_VALUE, Number.MAX_VALUE, 10], [Number.MIN_VALUE, Number.MIN_VALUE, 10]]) {
    const { scale: axis, problem } = resolve([lo, hi], base)
    assert.ok(axis, problem)
    assert.equal(scale.scalePosition(axis, axis.min), 0)
    assert.equal(scale.scalePosition(axis, axis.max), 1)
    assert.ok(axis.ticks.length >= 2 && axis.ticks.length <= 10)
    assert.ok(axis.ticks.every((t, i) => Number.isFinite(t) && (!i || t > axis.ticks[i - 1])))
  }
})

test('combo area stacks split by axis and sign without changing columns, lines, gaps or source values', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({
    A1: 'Month', B1: 'Online', C1: 'At store', D1: 'Returns', E1: 'Base', F1: 'Fees', G1: 'Rate', H1: 'Tax',
    A2: 'Jan', B2: '10', C2: '20', D2: '-4', E2: '100', F2: '300', G2: '60', H2: '9',
    A3: 'Feb', B3: '-20', C3: '-30', D3: '6', E3: '-20', F3: '30', G3: '30', H3: '4',
    A4: 'Mar', B4: '5', C4: '=1/0', D4: '2', E4: '15', F4: '-90', G4: '20', H4: '2',
    A5: 'Apr', B5: '5', C5: '0', D5: '3', E5: '0', F5: '0', G5: '10', H5: '8',
  }))
  const data = Ch.liveChart(ctl, chartSource('A1:H5').range, 'auto', 'combo')
  const styles = [
    { column: 'C', mark: 'area' }, { column: 'B', mark: 'area' },
    { column: 'E', mark: 'area', axis: 'secondary' }, { column: 'F', mark: 'area', axis: 'secondary' },
    { column: 'G', mark: 'line', axis: 'secondary', error: 3, trend: true }, { column: 'D', mark: 'column', error: 1 },
  ]
  const plot = Layers.chartLayers(data, 'combo', styles, 'stacked')
  assert.ok(plot.mixed && !plot.invalid)
  assert.equal(plot.columns, 2)
  assert.deepEqual(plot.paint.map(l => l.column), ['B', 'C', 'E', 'F', 'D', 'H', 'G'])
  assert.deepEqual([...plot.layers[1].base], [10, -20, 0, 5])
  assert.deepEqual(plot.layers[1].values, [30, -50, null, 5])
  assert.deepEqual(data.series[1].values, [20, -30, null, 0])
  assert.deepEqual(plot.layers[4].values, [400, 30, -90, 0])
  assert.equal(plot.layers[2].slot, 0)
  assert.equal(plot.layers[6].slot, 1)
  assert.equal(plot.layers[5].fit.count, 4)
  assert.equal(plot.layers[5].error, 3)
  assert.equal(plot.layers[5].base, null)
  assert.ok(plot.primary.min <= -50 && plot.secondary.max >= 400)
  const columns = data.series.map((s, k) => ({
    column: s.column, values: s.values, gaps: s.gaps, base: s.values.map((v, i) => v == null ? null : plot.layers[k].base?.[i] ?? 0),
    end: plot.layers[k].values.slice(),
  }))
  const page = { firstRow: 2, labels: data.labels, offset: 0, columns }
  assert.equal(review.reviewRows(page, data, plot)[0].values.get('C'), 20)
  columns[1].end[0] = 20
  assert.throws(() => review.reviewRows(page, data, plot), /C2/)
  for (const patch of [{ trend: true }, { error: 2 }]) {
    assert.match(Layers.chartLayers(data, 'combo', Layers.patchSeries(styles, 'B', patch), 'stacked').problem, /area series B/)
  }
  assert.match(Layers.chartLayers(data, 'combo', styles, 'percent').problem, /percentage/)
  const split = [styles[0], styles[2]]
  assert.match(Layers.chartLayers(data, 'combo', split, 'stacked').problem, /same axis/)
  data.series[0].values[0] = data.series[1].values[0] = Number.MAX_VALUE
  assert.match(Layers.chartLayers(data, 'combo', styles, 'stacked').problem, /C2/)
})

test('deleting a required area exposes a repairable stacked chart and undo restores the pair', () => {
  const ctl = new C.SheetController(() => {})
  const series = [{ column: 'B', mark: 'area' }, { column: 'C', mark: 'area' }]
  const chart = { id: 'mixed', type: 'combo', range: 'A1:D5', stacking: 'stacked', series }
  ctl.load(book({}, { charts: [chart] }))
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 2, -1))
  assert.deepEqual(ctl.sheet.charts[0], { ...chart, range: '#REF!' })
  ctl.undo()
  assert.deepEqual(ctl.sheet.charts[0], chart)
  ctl.change(wb => W.shiftCells(wb, 0, 'col', 3, -1))
  assert.deepEqual(ctl.sheet.charts[0], { ...chart, range: 'A1:C5' })
})

test('chart source tabs resolve all roles and dirty precedents without changing the owning tab', () => {
  const ctl = new C.SheetController(() => {})
  const sourceSheet = "Sales, O'Brien މާލެ"
  const chart = { id: 'external', range: 'A1:A4,C1:C4', type: 'line', sourceSheet }
  const wb = book({ A1: 'Owner', C2: '1500' }, { charts: [chart] })
  wb.sheets.push({ ...W.newSheet(sourceSheet, true), cells: {
    A1: 'Month', C1: 'Sales', B2: '900', A2: 'Jan', A3: 'Feb', A4: 'Mar', C2: '=Rates!A1*2', C3: '=""', C4: '0',
  } }, { ...W.newSheet('Rates'), cells: { A1: '5' } })
  ctl.load(wb)
  const read = (name = sourceSheet) => Ch.liveChart(ctl, chartSource(chart.range).range, 'auto', 'line', false, { sourceSheet: name })
  const data = read(sourceSheet.toUpperCase())
  assert.equal(data.sourceSheet, sourceSheet)
  assert.deepEqual(data.labels, ['Jan', 'Feb', 'Mar'])
  assert.deepEqual(data.series[0].values, [10, null, 0])
  assert.deepEqual(data.excluded, { formulaEmpty: 1 })
  assert.equal(ctl.sheetIndex, 0)
  assert.equal(read('deleted'), null)
  assert.equal(read('').series[0].values[1], 1500)
  const plot = Layers.chartLayers(data, 'line')
  assert.throws(() => review.checkProfile({ sourceSheet: 'Rates' }, data, plot), /source sheet/)
  ctl.selectSheet(2)
  ctl.setInput(cell('A1'), '42')
  ctl.selectSheet(0)
  assert.equal(read().series[0].values[0], 84)
  ctl.undo()
  ctl.selectSheet(0)
  assert.equal(read().series[0].values[0], 10)
  ctl.change(wb => W.saveChart(wb.sheets[0], { ...chart, sourceSheet: undefined }, true))
  assert.equal(ctl.sheet.charts[0].sourceSheet, undefined)
  ctl.undo()
  assert.equal(ctl.sheet.charts[0].sourceSheet, sourceSheet)
  const copy = JSON.parse(JSON.stringify(ctl.wb))
  ctl.load(copy)
  assert.equal(read(ctl.sheet.charts[0].sourceSheet).series[0].values[0], 10)
  assert.equal(ctl.sheets[1].charts.length, 0)
})

test('row series transpose only bindings and preserve physical addresses, gaps, formula precedents and drill-through', () => {
  const ctl = new C.SheetController(() => {})
  const sourceSheet = 'Data މާލެ'
  const owner = { ...W.newSheet('Summary'), cells: { A1: '7' } }
  const source = { ...W.newSheet(sourceSheet, true), cells: {
    C7: 'Month', D7: 'Jan', E7: 'Feb', F7: 'މާލެ', G7: 'Apr', H7: 'May',
    C8: 'ޚަރަދު', D8: '2', E8: '=1/0', F8: '0', G8: '=D8*3', H8: '=Summary!A1+G8',
    C9: 'Sales', D9: '5', E9: '4', G9: '=""', H9: '9',
  } }
  ctl.load({ active: 0, sheets: [owner, source] })
  const orientation = 'rows'
  const read = (type, headers = 'auto', range = 'C7:H9', spacing) =>
    Ch.liveChart(ctl, chartSource(range).range, headers, type, false, { sourceSheet, orientation, spacing })
  const data = read('line')
  assert.deepEqual(data.labels, ['Jan', 'Feb', 'މާލެ', 'Apr', 'May'])
  assert.deepEqual(data.series.map(field => field.column), ['8', '9'])
  assert.deepEqual(data.series[0].values, [2, null, 0, 6, 13])
  assert.deepEqual(data.excluded, { error: 1, blank: 1, formulaEmpty: 1 })
  assert.match(Ch.chartSummary(data, 'line'), /5 columns.*First column as headers/)
  assert.equal(observationID(data, 0), 'D')
  assert.equal(chartCellRef(data, '8', 4), 'H8')
  assert.equal(chartCellRef({ firstRow: 9 }, 'E', 3), 'E12')
  assert.equal(chartCellRef({ firstRow: 16384, rowSeries: true }, '1048576', 0), 'XFD1048576')
  const page = { offset: 1, firstRow: 5, orientation, labels: data.labels.slice(1, 4),
    columns: data.series.map(f => ({ column: f.column, values: f.values.slice(1, 4), gaps: f.gaps.slice(1, 4) })) }
  const plot = Layers.chartLayers(data, 'line')
  assert.equal(review.reviewRows(page, data, plot)[1].values.get('8'), 0)
  assert.throws(() => review.reviewRows({ ...page, orientation: undefined }, data, plot), /orientation/)
  page.columns[0].values[1] = 7
  assert.throws(() => review.reviewRows(page, data, plot), /F8/)
  assert.match(scale.resolveScale(data, 'line', 'grouped', { logBase: 10 }).problem, /F8/)
  assert.match(scale.resolveScale(data, 'line', 'grouped', { max: 10 }).problem, /H8/)
  assert.match(read('line', 'auto', 'C7:H9', 'elapsed').problem, /D7/)
  assert.deepEqual(read('column', 'first', 'C8:H8').labels, ['1', '2', '3', '4', '5'])
  assert.equal(read('area', 'none').labels[0], 'Month')
  for (const type of ['pie', 'doughnut']) {
    assert.equal(read(type).total, 21)
    assert.equal(read(type).excluded.unusedSeries, 5)
  }
  ctl.setInput(cell('A1'), '20')
  assert.equal(read('column').series[0].values[4], 26)
  ctl.change(wb => { wb.sheets[1].cells.D8 = '-1' })
  assert.match(read('pie').problem, /D8/)
  ctl.change(wb => { wb.sheets[1].cells.D8 = wb.sheets[1].cells.D9 = '1e308' })
  assert.match(Layers.chartLayers(read('area'), 'area', null, 'stacked').problem, /D9/)
})

test('row series reject disjoint ranges, unsupported types and oversized physical height before reading', () => {
  assert.match(chartSource('A1:A2,C1:C2', false, true).problem, /one rectangle/)
  const read = (range, type) => Ch.chartData(chartSource(range).range, () => assert.fail('unexpected read'),
    'auto', type, false, undefined, { orientation: 'rows' })
  assert.match(read('A1:B258', 'column').problem, /256 value rows/)
  for (const type of ['combo', 'scatter', 'bubble']) assert.match(read('A1:B2', type).problem, /supported chart/)
  const wide = Ch.chartData(chartSource('A2:XFD3').range, () => F.num(1), 'none', 'line', false, undefined, { orientation: 'rows' })
  assert.equal(wide.included, 16384)
  assert.equal(chartCellRef(wide, '3', 16383), 'XFD3')
})

test('automatic growth follows contiguous raw inputs on the selected tab and retains the saved seed', () => {
  const ctl = new C.SheetController(() => {})
  const chart = { id: 'a', type: 'line', sourceSheet: 'Data', range: 'A1:A2,C1:C2', extend: true }
  const wb = book({ C5: 'Owner value' }, { charts: [chart] })
  wb.sheets.push({ ...W.newSheet('Data', true), cells: {
    A1: 'City', C1: 'Total', A2: 'North', C2: '4', C3: '=""', A4: 'East', C4: '=C2*3',
    B5: 'Unselected', A6: 'Other', C6: '90000',
  } })
  ctl.load(wb)
  const seed = chartSource(chart.range).range
  const read = (extend = true) => Ch.liveChart(ctl, seed, 'auto', 'line', false, { ...chart, extend })
  const data = read()
  assert.equal(data.seedRange, chart.range)
  assert.equal(data.effectiveRange, 'A1:A4,C1:C4')
  assert.deepEqual(data.series[0].values, [4, null, 12])
  assert.deepEqual(data.excluded, { formulaEmpty: 1 })
  assert.equal(chartCellRef(data, 'C', 2), 'C4')
  assert.equal(read(false).effectiveRange, undefined)
  assert.deepEqual(read(false).series[0].values, [4])
  const plot = Layers.chartLayers(data, 'line')
  assert.throws(() => review.checkProfile({ seedRange: chart.range, range: chart.range }, data, plot), /automatic range/)
  assert.throws(() => review.checkProfile({ range: data.effectiveRange }, data, plot), /automatic range/)
  ctl.selectSheet(1)
  ctl.setInput(cell('A5'), 'New')
  ctl.selectSheet(0)
  assert.equal(read().effectiveRange, 'A1:A6,C1:C6')
  assert.deepEqual(read().series[0].values, [4, null, 12, null, 90000])
  assert.equal(ctl.sheet.charts[0].range, chart.range)
  ctl.undo()
  ctl.selectSheet(0)
  assert.equal(read().effectiveRange, data.effectiveRange)
  ctl.change(w => { delete w.sheets[1].cells.C3 })
  assert.equal(read().effectiveRange, chart.range)
  assert.deepEqual(read().series[0].values, [4])
})

test('automatic growth respects orientation, XY roles, physical limits and the cell budget', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '1', B1: '2', C1: '1', A2: '3', B2: '4', C2: '8', E1: '42', A50001: 'End',
    XFD1048576: '6', XFC1048576: '5', XFD1048575: '7' }))
  const read = (range, type, orientation) =>
    Ch.liveChart(ctl, chartSource(range).range, 'none', type, false, { extend: true, orientation })
  for (const type of ['scatter', 'bubble', 'combo']) {
    const data = read('A1:C1', type)
    assert.equal(data.effectiveRange, 'A1:C2')
    assert.deepEqual(data.series.at(-1).values, [1, 8])
  }
  const data = read('A1:B2', 'doughnut', 'rows')
  assert.equal(data.effectiveRange, 'A1:C2')
  assert.equal(data.total, 15)
  assert.equal(chartCellRef(data, '2', 2), 'C2')
  assert.equal(read('XFC1048576', 'area', 'rows').effectiveRange, 'XFC1048576:XFD1048576')
  assert.equal(read('XFD1048575', 'line').effectiveRange, 'XFD1048575:XFD1048576')
  const over = read('A1:B50000', 'column')
  assert.match(over.problem, /Automatic growth exceeds 100,000/)
  assert.equal(over.series.length, 0)
  assert.equal(over.effectiveRange, undefined)
})

test('distribution review rejects mismatched group counts, cut points and quartiles', () => {
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: 'Amount', A2: '1', A3: '3', A4: '4' }))
  for (const type of ['histogram', 'pareto', 'box']) {
    const data = Ch.liveChart(ctl, chartSource('A1:A4').range, 'auto', type, false,
      { distribution: type === 'box' ? { quartiles: 'exclusive' } : { edges: [2] } })
    const plot = Layers.chartLayers(data, type)
    const profile = { header: true, rows: 3, series: 1, included: 3, excluded: {}, distribution: structuredClone(data.distribution.profile) }
    review.checkProfile(profile, data, plot)
    assert.throws(() => review.checkProfile({ ...profile, distribution: undefined }, data, plot), /differs/)
    if (type === 'box') profile.distribution.boxes[0].median = 100
    else profile.distribution.bins[0].count++
    assert.throws(() => review.checkProfile(profile, data, plot), /differs/)
  }
})

test('Wave 1 evaluator options, 1900/1904 dates, standalone ROW/COLUMN and hidden-row SUBTOTAL', () => {
  // 1900 date system with Excel leap-year bug.
  const dateCases = [
    ['1900-01-01', 1],
    ['1900-01-31', 31],
    ['1900-02-01', 32],
    ['1900-02-28', 59],
    ['1900-02-29', 60],
    ['1900-03-01', 61],
    ['1904-01-01', 1462],
    ['2024-02-29', 45351],
    ['9999-12-31', 2958465],
  ]
  for (const [iso, serial] of dateCases) {
    assert.equal(F.parseNumber(iso), serial, iso)
    assert.equal(F.serialDate(serial), iso, String(serial))
  }
  assert.equal(F.parseNumber('1899-12-31'), null)
  assert.equal(F.dateSerialForSystem(1904, 1, 1, true), 0)
  assert.equal(F.serialDateForSystem(0, true), '1904-01-01')
  assert.equal(F.dateSerialForSystem(2024, 3, 15, true), 43904)
  assert.equal(F.serialDateForSystem(43904, true), '2024-03-15')
  assert.equal(F.dateSerialForSystem(1903, 12, 31, true), null)

  // EvalOptions injection and default now caching.
  const fixed = new Date('2026-05-10T14:30:00.000Z')
  const ev = new F.Evaluator([{ name: 'Sheet1', cells: {} }], {
    now: () => fixed,
    rand: () => 0.42,
    date1904: true,
  })
  assert.equal(ev.now().getTime(), fixed.getTime())
  assert.equal(ev.rand(), 0.42)
  assert.equal(ev.date1904, true)
  assert.deepEqual(ev.formula(0, 'ROW()'), F.num(1))
  assert.deepEqual(ev.formula(0, 'COLUMN()'), F.num(1))

  const defEv = new F.Evaluator([{ name: 'Sheet1', cells: {} }])
  assert.equal(defEv.now(), defEv.now())

  // Hidden rows in SUBTOTAL 101-111 vs 1-11.
  const hiddenSheets = [{
    name: 'Sheet1',
    cells: {
      A1: '10',
      A2: '20',
      A3: '30',
      A4: '=1/0',
      B1: '=SUBTOTAL(9, A1:A3)',
      B2: '=SUBTOTAL(109, A1:A3)',
      B3: '=SUBTOTAL(109, A1:A4)',
      B4: '=SUBTOTAL(101, A1:A3)',
    },
    rows: { '2': 0, '4': 0 },
  }]
  const subEv = new F.Evaluator(hiddenSheets)
  assert.deepEqual(subEv.value(0, cell('B1')), F.num(60))
  assert.deepEqual(subEv.value(0, cell('B2')), F.num(40))
  assert.deepEqual(subEv.value(0, cell('B3')), F.num(40))
  assert.deepEqual(subEv.value(0, cell('B4')), F.num(20))

  // Incremental invalidation through OFFSET and INDIRECT range deps.
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '1', A2: '2', B1: '=SUM(OFFSET(A1, 0, 0, 3, 1))', B2: '=SUM(INDIRECT("A1:A3"))' }))
  assert.deepEqual(ctl.value(cell('B1')), F.num(3))
  assert.deepEqual(ctl.value(cell('B2')), F.num(3))
  ctl.setInput(cell('A3'), '7')
  assert.deepEqual(ctl.value(cell('B1')), F.num(10))
  assert.deepEqual(ctl.value(cell('B2')), F.num(10))
})

test('Wave 2 volatile functions (TODAY, NOW, RAND, RANDBETWEEN), date1904 and function registry parity', () => {
  const fixed = new Date(2026, 4, 10, 14, 30, 0, 0)
  const seq = [0.0, 0.5, 0.9999]
  let idx = 0
  const ev = new F.Evaluator([{ name: 'Sheet1', cells: {} }], {
    now: () => fixed,
    rand: () => seq[idx++ % seq.length],
  })
  const wantToday = F.dateSerialForSystem(2026, 5, 10, false)
  assert.deepEqual(ev.formula(0, 'TODAY()'), F.num(wantToday))
  const gotNow = ev.formula(0, 'NOW()')
  assert.equal(gotNow.kind, 'number')
  assert.ok(Math.abs(gotNow.num - (wantToday + 14.5 / 24)) < 1e-12)
  assert.deepEqual(ev.formula(0, 'RAND()'), F.num(0.0))
  assert.deepEqual(ev.formula(0, 'RANDBETWEEN(1, 6)'), F.num(4))
  assert.deepEqual(ev.formula(0, 'RANDBETWEEN(1, 6)'), F.num(6))
  assert.deepEqual(ev.formula(0, 'RANDBETWEEN(10, 5)'), F.error(F.ERR.num))
  assert.deepEqual(ev.formula(0, 'RANDBETWEEN(1.2, 5.8)'), F.num(2))

  // 1904 date system checks
  const ev1904 = new F.Evaluator([{ name: 'Sheet1', cells: {} }], {
    now: () => fixed,
    date1904: true,
  })
  const want1904 = F.dateSerialForSystem(2026, 5, 10, true)
  assert.deepEqual(ev1904.formula(0, 'TODAY()'), F.num(want1904))
  assert.deepEqual(ev1904.formula(0, 'DATE(1904, 1, 1)'), F.num(0))
  assert.deepEqual(ev1904.formula(0, 'YEAR(0)'), F.num(1904))
  assert.deepEqual(ev1904.formula(0, 'TEXT(DATE(2024, 3, 15), "yyyy-mm-dd")'), F.text('2024-03-15'))

  // Function count parity (217 + 4 = 221)
  assert.equal(F.functionNames.length, 221)
})

test('Wave 4 dynamic arrays, bounds, spills and controller display reactivity', () => {
  const ev = new F.Evaluator([{
    name: 'Sheet1',
    cells: {
      A1: '=SEQUENCE(2, 3)',
      A1048575: '=SEQUENCE(5)',
      XFC1: '=SEQUENCE(1, 5)',
      E1: '=SEQUENCE(100000, 100000)',
      E2: '=SEQUENCE(500, 500)',
      E3: '=MAKEARRAY(1000, 1000, LAMBDA(r, c, r+c))',
      E4: '=LET(f, LAMBDA(x, f(x+1)), f(1))',
    },
  }])
  assert.deepEqual(ev.value(0, cell('E1')), F.error(F.ERR.num))
  assert.deepEqual(ev.value(0, cell('E2')), F.error(F.ERR.num))
  assert.deepEqual(ev.value(0, cell('E3')), F.error(F.ERR.num))
  assert.deepEqual(ev.value(0, cell('E4')), F.error(F.ERR.num))
  assert.deepEqual(ev.value(0, cell('A1048575')), F.error(F.ERR.spill))
  assert.deepEqual(ev.value(0, cell('XFC1')), F.error(F.ERR.spill))

  const evaluated = ev.evaluateSheet(0)
  assert.deepEqual(evaluated.A1, F.num(1))
  assert.deepEqual(evaluated.B1, F.num(2))
  assert.deepEqual(evaluated.C1, F.num(3))
  assert.deepEqual(evaluated.A2, F.num(4))
  assert.deepEqual(evaluated.B2, F.num(5))
  assert.deepEqual(evaluated.C2, F.num(6))

  // Controller displays spilled cells and updates live when obstructed/cleared.
  const ctl = new C.SheetController(() => {})
  ctl.load(book({ A1: '=SEQUENCE(3, 2)', D1: '=SUM(A1#)' }))
  assert.equal(ctl.display(cell('A1')), '1')
  assert.equal(ctl.display(cell('B1')), '2')
  assert.equal(ctl.display(cell('A2')), '3')
  assert.equal(ctl.display(cell('B3')), '6')
  assert.equal(ctl.display(cell('D1')), '21')
  assert.ok(ctl.used.rows >= 3 && ctl.used.cols >= 4)

  // Obstructing a spilled cell produces #SPILL! and propagates through A1#.
  ctl.setInput(cell('B2'), 'block')
  assert.deepEqual(ctl.value(cell('A1')), F.error(F.ERR.spill))
  assert.equal(ctl.display(cell('B2')), 'block')
  assert.equal(ctl.display(cell('B3')), '')
  assert.deepEqual(ctl.value(cell('D1')), F.error(F.ERR.spill))

  // Undo clears the obstruction and restores the spill.
  ctl.undo()
  assert.equal(ctl.display(cell('A1')), '1')
  assert.equal(ctl.display(cell('B2')), '4')
  assert.equal(ctl.display(cell('D1')), '21')
})

test('formulaCatalog covers 100% of registered functions with valid metadata', () => {
  const allowedCategories = new Set([
    'Aggregation', 'Lookup', 'Logical', 'Date & Time', 'Text',
    'Math', 'Statistics', 'Financial', 'Dynamic Array', 'Lambda', 'Sparkline', 'Script',
  ])
  const catalogNames = FC.FORMULA_CATALOG.map(e => e.name)
  const uniqueNames = new Set(catalogNames)
  assert.equal(uniqueNames.size, catalogNames.length, 'duplicate function entries in formulaCatalog')

  const registered = new Set(F.functionNames)
  const missing = F.functionNames.filter(name => !uniqueNames.has(name))
  const unknown = catalogNames.filter(name => !registered.has(name))
  assert.deepEqual(missing, [], `missing from formulaCatalog: ${missing.join(', ')}`)
  assert.deepEqual(unknown, [], `unknown in formulaCatalog: ${unknown.join(', ')}`)
  assert.equal(FC.FORMULA_CATALOG.length, 221)

  for (const entry of FC.FORMULA_CATALOG) {
    assert.equal(entry.name, entry.name.toUpperCase(), `${entry.name} must be uppercase`)
    assert.ok(allowedCategories.has(entry.category), `invalid category for ${entry.name}: ${entry.category}`)
    assert.ok(Array.isArray(entry.params), `params must be array for ${entry.name}`)
    assert.ok(entry.summary.trim().length > 8, `summary too short for ${entry.name}`)
    for (const param of entry.params) {
      assert.ok(param.name.trim().length > 0, `empty param name in ${entry.name}`)
    }
  }
})

test('getFormulaContext and applyAutocomplete handle formula editing edge cases', () => {
  // Non-formula and bare '=' produce no assist context.
  assert.deepEqual(FC.getFormulaContext('hello', 5), { autocomplete: null, signature: null })
  assert.deepEqual(FC.getFormulaContext('=', 1), { autocomplete: null, signature: null })

  // Basic prefix autocomplete (case-insensitive).
  const xl = FC.getFormulaContext('=xl', 3)
  assert.equal(xl.signature, null)
  assert.ok(xl.autocomplete)
  assert.equal(xl.autocomplete.prefix, 'xl')
  assert.equal(xl.autocomplete.tokenStart, 1)
  assert.equal(xl.autocomplete.tokenEnd, 3)
  assert.deepEqual(xl.autocomplete.matches.map(m => m.name), ['XLOOKUP'])

  // Prefix matches precede substring matches, and cell-ref shapes like G10 don't match LOG10.
  const look = FC.getFormulaContext('=LOOKUP', 7)
  assert.equal(look.autocomplete.matches[0].name, 'LOOKUP')
  assert.ok(look.autocomplete.matches.some(m => m.name === 'XLOOKUP'))
  assert.equal(FC.getFormulaContext('=G10', 4).autocomplete, null)
  assert.equal(FC.getFormulaContext('=A1', 3).autocomplete, null)
  assert.equal(FC.getFormulaContext('=Sheet1!SUM', 11).autocomplete, null)
  assert.equal(FC.getFormulaContext('=$A', 3).autocomplete, null)

  // _xlfn. tolerance in both autocomplete and signature lookup.
  const xlfnAuto = FC.getFormulaContext('=_xlfn.fil', 10)
  assert.ok(xlfnAuto.autocomplete)
  assert.equal(xlfnAuto.autocomplete.matches[0].name, 'FILTER')
  const xlfnSig = FC.getFormulaContext('=_xlfn._xlws.FILTER(A1:B10, ', 28)
  assert.ok(xlfnSig.signature)
  assert.equal(xlfnSig.signature.entry.name, 'FILTER')
  assert.equal(xlfnSig.signature.activeParamIndex, 1)

  // Nested calls, quoted commas, escaped quotes, semicolons, and array literals.
  const nested = FC.getFormulaContext('=IF(AND(A1>0, B1="a,b ""c"", d"), SUM({1,2;3,4}, C1; ', 53)
  assert.equal(nested.autocomplete, null)
  assert.ok(nested.signature)
  assert.equal(nested.signature.entry.name, 'SUM')
  assert.equal(nested.signature.activeParamIndex, 2)

  // Inside string literal: no autocomplete, but enclosing signature stays active.
  const inStr = FC.getFormulaContext('=SPARKLINE(A1:F1, "col', 22)
  assert.equal(inStr.autocomplete, null)
  assert.ok(inStr.signature)
  assert.equal(inStr.signature.entry.name, 'SPARKLINE')
  assert.equal(inStr.signature.activeParamIndex, 1)

  // Outer signature resumes after nested call closes.
  const afterNested = FC.getFormulaContext('=XLOOKUP(TRIM(A2), B1:B10, ', 27)
  assert.ok(afterNested.signature)
  assert.equal(afterNested.signature.entry.name, 'XLOOKUP')
  assert.equal(afterNested.signature.activeParamIndex, 2)

  // Both signature and autocomplete active when typing nested function name.
  const both = FC.getFormulaContext('=XLOOKUP(A2, B1:B10, fil', 24)
  assert.ok(both.signature)
  assert.equal(both.signature.entry.name, 'XLOOKUP')
  assert.equal(both.signature.activeParamIndex, 2)
  assert.ok(both.autocomplete)
  assert.equal(both.autocomplete.matches[0].name, 'FILTER')

  // Grouping parentheses inside a function call keep the enclosing signature.
  const grouped = FC.getFormulaContext('=IF((A1+B1), ', 13)
  assert.ok(grouped.signature)
  assert.equal(grouped.signature.entry.name, 'IF')
  assert.equal(grouped.signature.activeParamIndex, 1)

  // applyAutocomplete inserts FNNAME( and preserves trailing text.
  assert.deepEqual(FC.applyAutocomplete('=xl', 3, 'XLOOKUP'), {
    value: '=XLOOKUP(',
    cursor: 9,
  })
  assert.deepEqual(FC.applyAutocomplete('=1+su+A1', 5, 'SUM'), {
    value: '=1+SUM(+A1',
    cursor: 7,
  })
  // Mid-formula edit of an existing function name reuses the existing '('.
  assert.deepEqual(FC.applyAutocomplete('=SU(A1:A5)', 3, 'SUMIFS'), {
    value: '=SUMIFS(A1:A5)',
    cursor: 8,
  })
  assert.deepEqual(FC.applyAutocomplete('=AVRG(A1:A5)', 3, 'AVERAGE'), {
    value: '=AVERAGE(A1:A5)',
    cursor: 9,
  })
})

test('Wave 6 script formulas: Go/TS fingerprint parity, cached spill and live invalidation', () => {
  const wantFP = 'v1:2436891d070f8059b00e8867a17710131ac4532b657fba58720363948d381fd5'
  let seenFP = ''
  const cache = {}
  const ev = new F.Evaluator([{ name: 'Sheet1', cells: { A1: '9', B1: '=GO("math.Sqrt(arg1) + 1", A1)' } }], {
    scriptCache: cache,
    scriptRunner: req => {
      seenFP = req.fingerprint
      return { lang: req.lang, value: { kind: 'number', num: 4 } }
    },
  })
  assert.deepEqual(ev.value(0, cell('B1')), F.num(4))
  assert.equal(seenFP, wantFP)
  assert.ok(cache[wantFP], 'runner must populate scriptCache under deterministic fingerprint')

  // Controller replays cached scalar & 2D spill from wb.scriptCache without running code.
  const ctl = new C.SheetController(() => {})
  const wb = book({
    A1: '9',
    B1: '=GO("math.Sqrt(arg1) + 1", A1)',
    D1: '=PY("matrix")',
    F1: '=SUM(D1#)',
  })
  wb.scriptCache = {
    [wantFP]: { fingerprint: wantFP, lang: 'go', value: { kind: 'number', num: 4 } },
    'Sheet1!D1': {
      lang: 'python',
      matrix: [
        [{ kind: 'number', num: 2 }, { kind: 'number', num: 3 }],
        [{ kind: 'number', num: 4 }, { kind: 'number', num: 5 }],
      ],
    },
  }
  ctl.load(wb)
  assert.deepEqual(ctl.value(cell('B1')), F.num(4))
  assert.deepEqual(ctl.value(cell('D1')), F.num(2))
  assert.deepEqual(ctl.value(cell('E2')), F.num(5))
  assert.deepEqual(ctl.value(cell('F1')), F.num(14))

  // Editing an upstream dependency invalidates the fingerprint -> #BLOCKED! (never stale).
  ctl.setInput(cell('A1'), '16')
  assert.deepEqual(ctl.value(cell('B1')), F.error(F.ERR.blocked))
})

test('Wave 7 detectWorkbookScripts ignores literals and detects GO, PYTHON/PY, R across sheets', () => {
  const plain = book({
    A1: 'GO("1+1")',
    A2: '="PYTHON(1)"',
    A3: '=SUM(1, 2)',
    A4: '=CONCAT("R(", 1, ")")',
  })
  assert.deepEqual(C.detectWorkbookScripts(plain), { hasScripts: false, languages: [] })
  assert.deepEqual(F.detectFormulaScripts('="GO(1)"'), [])
  assert.deepEqual(F.detectFormulaScripts(''), [])

  // Multi-sheet detection with lowercase, alias (=PY), _xlfn. prefix, and nested calls.
  const multi = W.normalizeWorkbook({
    active: 0,
    sheets: [
      {
        name: 'Summary',
        rtl: false,
        cells: {
          A1: '=SUM(py("sum(args[0])", Data!A1:A3))',
          B1: '=_xlfn.R("mean(args[[1]])", Data!A1:A3)',
        },
        freeze: { rows: 0, cols: 0 },
        print: { fitWidth: true, repeatRows: 0 },
      },
      {
        name: 'Data',
        rtl: false,
        cells: {
          A1: '10',
          C1: '=go("return arg1 * 2", A1)',
        },
        freeze: { rows: 0, cols: 0 },
        print: { fitWidth: true, repeatRows: 0 },
      },
    ],
  })
  assert.deepEqual(C.detectWorkbookScripts(multi), {
    hasScripts: true,
    languages: ['go', 'python', 'r'],
  })

  // Unterminated string literal while typing still detects the script function safely.
  assert.deepEqual(F.detectFormulaScripts('=GO("stats.Sum(args[0])'), ['go'])
  assert.deepEqual(F.detectFormulaScripts('=PYTHON("len(args[0])'), ['python'])
})

test('Wave 7 SheetController.applyScriptCache updates spills reactively without looping scriptInputRevision', () => {
  let saves = 0
  const ctl = new C.SheetController(() => { saves++ })
  const wb = book({
    A1: '9',
    B1: '=GO("math.Sqrt(arg1) + 1", A1)',
    D1: '=GO("table", A1)',
    F1: '=SUM(D1#)',
  })
  ctl.load(wb)
  const initialInputRev = ctl.scriptInputRevision
  const initialDataRev = ctl.dataRevision

  // Untrusted / uncached cells show #BLOCKED!.
  assert.deepEqual(ctl.value(cell('B1')), F.error(F.ERR.blocked))
  assert.deepEqual(ctl.value(cell('D1')), F.error(F.ERR.blocked))

  // Compute fingerprints matching the two script cells.
  const fpB1 = 'v1:2436891d070f8059b00e8867a17710131ac4532b657fba58720363948d381fd5'
  const probeCache = {}
  const probe = new F.Evaluator(wb.sheets, {
    scriptCache: probeCache,
    scriptRunner: req => ({
      fingerprint: req.fingerprint,
      lang: req.lang,
      matrix: [
        [{ kind: 'number', num: 3 }, { kind: 'number', num: 7 }],
        [{ kind: 'number', num: 10 }, { kind: 'number', num: 20 }],
      ],
    }),
  })
  probe.value(0, cell('D1'))
  const fpD1 = Object.keys(probeCache)[0]
  assert.ok(fpD1 && fpD1.startsWith('v1:'))

  // Merge evaluated scriptCache into controller: updates scalar, 2D spill, and downstream SUM(D1#).
  const changed = ctl.applyScriptCache({
    [fpB1]: { fingerprint: fpB1, lang: 'go', value: { kind: 'number', num: 4 } },
    [fpD1]: probeCache[fpD1],
  })
  assert.equal(changed, true)
  assert.equal(saves, 1, 'applying changed scriptCache schedules persistence')
  assert.equal(ctl.scriptInputRevision, initialInputRev, 'applyScriptCache must NOT bump scriptInputRevision')
  assert.ok(ctl.dataRevision > initialDataRev, 'applyScriptCache must bump dataRevision')
  assert.deepEqual(ctl.value(cell('B1')), F.num(4))
  assert.deepEqual(ctl.value(cell('D1')), F.num(3))
  assert.deepEqual(ctl.value(cell('E2')), F.num(20))
  assert.deepEqual(ctl.value(cell('F1')), F.num(40))

  // Re-applying identical scriptCache is a clean no-op for dirty tracking.
  const changedAgain = ctl.applyScriptCache({
    [fpB1]: { fingerprint: fpB1, lang: 'go', value: { kind: 'number', num: 4 } },
    [fpD1]: probeCache[fpD1],
  })
  assert.equal(changedAgain, false)
  assert.equal(saves, 1, 'identical scriptCache must not trigger spurious saves')

  // Editing an upstream cell DOES bump scriptInputRevision so reactive re-evaluation fires.
  ctl.setInput(cell('A1'), '25')
  assert.equal(ctl.scriptInputRevision, initialInputRev + 1)
  assert.deepEqual(ctl.value(cell('B1')), F.error(F.ERR.blocked))
})

test('custom library specs match the managed runtime validator', async () => {
  const { validateCustomLibrarySpec } = await server.ssrLoadModule('/src/lib/spreadsheets/customLibrary.ts')
  const cases = JSON.parse(readFileSync(new URL('../../internal/spreadsheets/testdata/custom_libraries.json', import.meta.url), 'utf8'))
  for (const [lang, { valid, invalid }] of Object.entries(cases)) {
    for (const raw of [...valid, 'a'.repeat(64)]) {
      assert.deepEqual(validateCustomLibrarySpec(lang, raw), { spec: raw.trim() })
    }
    for (const raw of [...invalid, 'a'.repeat(65)]) {
      assert.ok(validateCustomLibrarySpec(lang, raw).error, lang + ' accepted ' + raw)
    }
  }
  const spec = 'a==' + '1'.repeat(125)
  assert.equal(validateCustomLibrarySpec('python', spec).spec, spec)
  assert.ok(validateCustomLibrarySpec('python', spec + '1').error)
  for (const lang of ['go', 'unknown']) assert.ok(validateCustomLibrarySpec(lang, 'pkg').error)
})
