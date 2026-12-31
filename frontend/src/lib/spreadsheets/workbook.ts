// Workbook editing operations. Each change returns a Patch that history.ts
// can undo and redo. The model mirrors internal/spreadsheets (model.go).
import type { Chart, Sheet, Style, Workbook } from '../../../bindings/edzet/internal/spreadsheets/models'
import { isGraphChart } from './chartGraph'
import { HIERARCHY_ROLE_FIELDS, isHierarchyChart } from './chartHierarchy'
import { isMapChart, MAP_ROLE_FIELDS } from './chartMap'
import { hasAreaPair } from './chartStacks'
import { chartSource } from './chartSource'
import { defaultXY, xyChart } from './chartXY'
import { adjustFormula, compareValues, isFormula, renameSheetInFormula, shiftFormula, type Evaluator, type Value } from './formula'
import { MAX_COLUMNS, MAX_ROWS, cellRef, columnName, normalizeRange, parseCell, parseRange, rangeRef, type Cell, type Range } from './refs'

export type { Chart, Sheet, Style, Workbook }

/** Apply in the controller's structural transaction. Never replace another chart or append a stale edit. */
export function saveChart(sheet: Sheet, chart: Chart, editing: boolean) {
  const charts = sheet.charts ??= []
  const index = charts.findIndex(item => item.id === chart.id)
  if (editing !== (index >= 0)) return false
  if (editing) charts[index] = chart
  else charts.push(chart)
  return true
}

export const MAX_SHEETS = 200
export const MAX_SHEET_NAME = 100
export const MAX_CELL_TEXT = 32767

export interface CellChange { ref: string; before: string; after: string }
export interface StyleChange { ref: string; before?: Style; after?: Style }
export type SheetMetaKey = 'cols' | 'rows' | 'freeze' | 'rtl' | 'print' | 'charts' | 'validation' | 'conditional'
export interface MetaChange { key: SheetMetaKey; before: unknown; after: unknown }

/** One undoable change: cell and style edits, sheet metadata edits, or a whole-workbook swap. */
export type Patch =
  | { kind: 'cells'; sheet: number; cells: CellChange[]; styles: StyleChange[] }
  | { kind: 'meta'; sheet: number; changes: MetaChange[] }
  | { kind: 'workbook'; before: Workbook; after: Workbook }

export function newSheet(name: string, rtl = false): Sheet {
  return { name, rtl, cells: {}, cols: {}, rows: {}, freeze: { rows: 0, cols: 0 }, styles: {}, validation: [], conditional: [], charts: [], print: { fitWidth: true, repeatRows: 0 } }
}

/** Fills missing maps so the grid can edit any workbook it receives. */
export function normalizeWorkbook(wb: Workbook): Workbook {
  const sheets = (wb.sheets ?? []).filter((s): s is Sheet => !!s)
  if (!sheets.length) sheets.push(newSheet('Sheet1'))
  for (const s of sheets) {
    s.cells ??= {}
    s.cols ??= {}
    s.rows ??= {}
    s.styles ??= {}
    s.validation ??= []
    s.conditional ??= []
    s.charts ??= []
    s.freeze ??= { rows: 0, cols: 0 }
    s.print ??= { fitWidth: true, repeatRows: 0 }
  }
  wb.sheets = sheets
  wb.active = Math.min(Math.max(0, wb.active || 0), sheets.length - 1)
  return wb
}

/** Workbooks live in raw (unproxied) state, so a structured clone copies them. */
export const cloneWorkbook = (wb: Workbook): Workbook => structuredClone(wb)

export function sheetsOf(wb: Workbook): Sheet[] {
  return (wb.sheets ?? []) as Sheet[]
}

export function nextSheetName(wb: Workbook): string {
  const names = new Set(sheetsOf(wb).map(s => s.name.toLowerCase()))
  for (let i = sheetsOf(wb).length + 1; ; i++) if (!names.has('sheet' + i)) return 'Sheet' + i
}

/** Checks a sheet name like ValidateSheetName in Go; returns a message or null. */
export function sheetNameError(wb: Workbook, name: string, except = -1): string | null {
  if (!name || name.trim() !== name) return 'Sheet name must not be empty or start or end with spaces'
  if ([...name].length > MAX_SHEET_NAME) return `Sheet name is longer than ${MAX_SHEET_NAME} characters`
  if (/[\r\n\t[\]*?/\\:]/.test(name)) return 'Sheet name cannot contain line breaks, tabs or any of [ ] * ? / \\ :'
  if (name.startsWith("'") || name.endsWith("'")) return 'Sheet name cannot start or end with an apostrophe'
  const lower = name.toLowerCase()
  if (sheetsOf(wb).some((s, i) => i !== except && s.name.toLowerCase() === lower)) return `A sheet named "${name}" already exists`
  return null
}

/** The used extent: rows and columns up to the last non-empty cell. */
export function bounds(sheet: Sheet): { rows: number; cols: number } {
  let rows = 0
  let cols = 0
  for (const [ref, raw] of Object.entries(sheet.cells ?? {})) {
    if (!raw) continue
    const cell = parseCell(ref)
    if (!cell) continue
    rows = Math.max(rows, cell.row + 1)
    cols = Math.max(cols, cell.col + 1)
  }
  return { rows, cols }
}

// ------------------------------------------------------------------ patches

function setRaw(sheet: Sheet, ref: string, raw: string) {
  const cells = (sheet.cells ??= {})
  if (raw) cells[ref] = raw
  else delete cells[ref]
}

function setStyle(sheet: Sheet, ref: string, style: Style | undefined) {
  const styles = (sheet.styles ??= {})
  if (style && !isEmptyStyle(style)) styles[ref] = style
  else delete styles[ref]
}

export function isEmptyStyle(style: Style | undefined): boolean {
  if (!style) return true
  if (style.wrap === false) return false
  return !Object.entries(style).some(([, value]) => value !== undefined && value !== null && value !== false && value !== '')
}

/** Applies a patch forwards (redo) or backwards (undo). Returns the workbook to use. */
export function applyPatch(wb: Workbook, patch: Patch, forward: boolean): Workbook {
  if (patch.kind === 'workbook') return structuredClone(forward ? patch.after : patch.before)
  const sheet = sheetsOf(wb)[patch.sheet]
  if (!sheet) return wb
  if (patch.kind === 'meta') {
    for (const change of patch.changes) {
      ;(sheet as unknown as Record<string, unknown>)[change.key] = structuredClone(forward ? change.after : change.before)
    }
    return wb
  }
  for (const change of patch.cells) setRaw(sheet, change.ref, forward ? change.after : change.before)
  for (const change of patch.styles) setStyle(sheet, change.ref, structuredClone(forward ? change.after : change.before))
  return wb
}

/** Updates a single sheet metadata field without cloning the whole workbook. */
export function updateMeta<K extends SheetMetaKey>(
  wb: Workbook,
  sheetIndex: number,
  key: K,
  update: (current: Sheet[K]) => Sheet[K],
): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  if (!sheet) return null
  const before = structuredClone(sheet[key])
  const after = update(structuredClone(sheet[key]))
  if (JSON.stringify(before) === JSON.stringify(after)) return null
  ;(sheet as unknown as Record<string, unknown>)[key] = structuredClone(after)
  return { kind: 'meta', sheet: sheetIndex, changes: [{ key, before, after }] }
}

/** Writes raw input to cells. Returns null when nothing changed. */
export function setCells(wb: Workbook, sheetIndex: number, entries: [string, string][]): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  const cells: CellChange[] = []
  for (const [ref, input] of entries) {
    const after = input.length > MAX_CELL_TEXT ? input.slice(0, MAX_CELL_TEXT) : input
    const before = sheet.cells?.[ref] ?? ''
    if (before === after) continue
    setRaw(sheet, ref, after)
    cells.push({ ref, before, after })
  }
  return cells.length ? { kind: 'cells', sheet: sheetIndex, cells, styles: [] } : null
}

/** Updates the style of every cell in the ranges. Returns null when nothing changed. */
export function updateStyles(wb: Workbook, sheetIndex: number, ranges: Range[], update: (style: Style, cell: Cell, range: Range) => Style): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  const styles: StyleChange[] = []
  const seen = new Set<string>()
  for (const range of ranges) {
    const r = clampRange(sheet, range)
    for (let row = r.start.row; row <= r.end.row; row++) {
      for (let col = r.start.col; col <= r.end.col; col++) {
        const ref = cellRef({ row, col })
        if (seen.has(ref)) continue
        seen.add(ref)
        const before = sheet.styles?.[ref]
        const after = update(structuredClone(before ?? {}), { row, col }, r)
        if (JSON.stringify(before ?? {}) === JSON.stringify(isEmptyStyle(after) ? {} : after)) continue
        setStyle(sheet, ref, after)
        styles.push({ ref, before: before && structuredClone(before), after: isEmptyStyle(after) ? undefined : structuredClone(after) })
      }
    }
  }
  return styles.length ? { kind: 'cells', sheet: sheetIndex, cells: [], styles } : null
}

/**
 * Limits a whole-row or whole-column selection to the used extent plus a
 * margin, so formatting an entire column does not write a million styles.
 */
export function clampRange(sheet: Sheet, range: Range, margin = 0, precomputed?: { rows: number; cols: number }): Range {
  const wholeRow = range.start.row === 0 && range.end.row === MAX_ROWS - 1
  const wholeCol = range.start.col === 0 && range.end.col === MAX_COLUMNS - 1
  if (!wholeRow && !wholeCol) return range
  const used = precomputed ?? bounds(sheet)
  const rows = Math.max(used.rows + margin, 1)
  const cols = Math.max(used.cols + margin, 1)
  const end = { ...range.end }
  if (wholeRow) end.row = Math.max(range.start.row, rows - 1)
  if (wholeCol) end.col = Math.max(range.start.col, cols - 1)
  return { start: range.start, end }
}

/** Runs a structural change as one workbook patch. */
export function structural(wb: Workbook, change: (wb: Workbook) => boolean | void): { wb: Workbook; patch: Patch } | null {
  const before = structuredClone(wb)
  const after = structuredClone(wb)
  if (change(after) === false) return null
  if (JSON.stringify(before) === JSON.stringify(after)) return null
  return { wb: after, patch: { kind: 'workbook', before, after: structuredClone(after) } }
}

// -------------------------------------------------------- fill and clipboard

/** Copies the first row of the range down (or first column right), shifting formulas. */
export function fill(wb: Workbook, sheetIndex: number, range: Range, direction: 'down' | 'right'): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  const r = clampRange(sheet, range)
  const entries: [string, string][] = []
  const styles: [string, Style | undefined][] = []
  if (direction === 'down') {
    for (let col = r.start.col; col <= r.end.col; col++) {
      const source = cellRef({ row: r.start.row, col })
      const raw = sheet.cells?.[source] ?? ''
      for (let row = r.start.row + 1; row <= r.end.row; row++) {
        entries.push([cellRef({ row, col }), shiftFormula(raw, row - r.start.row, 0)])
        styles.push([cellRef({ row, col }), sheet.styles?.[source]])
      }
    }
  } else {
    for (let row = r.start.row; row <= r.end.row; row++) {
      const source = cellRef({ row, col: r.start.col })
      const raw = sheet.cells?.[source] ?? ''
      for (let col = r.start.col + 1; col <= r.end.col; col++) {
        entries.push([cellRef({ row, col }), shiftFormula(raw, 0, col - r.start.col)])
        styles.push([cellRef({ row, col }), sheet.styles?.[source]])
      }
    }
  }
  return merge(sheetIndex, setCells(wb, sheetIndex, entries), copyStyles(wb, sheetIndex, styles))
}

/** Writes one input to every selected cell (Cmd+Enter), shifting a formula from the anchor. */
export function fillSelection(wb: Workbook, sheetIndex: number, range: Range, anchor: Cell, raw: string): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  const r = clampRange(sheet, range)
  const entries: [string, string][] = []
  for (let row = r.start.row; row <= r.end.row; row++) {
    for (let col = r.start.col; col <= r.end.col; col++) {
      entries.push([cellRef({ row, col }), shiftFormula(raw, row - anchor.row, col - anchor.col)])
    }
  }
  return setCells(wb, sheetIndex, entries)
}

function copyStyles(wb: Workbook, sheetIndex: number, entries: [string, Style | undefined][]): Patch | null {
  const sheet = sheetsOf(wb)[sheetIndex]
  const styles: StyleChange[] = []
  for (const [ref, style] of entries) {
    const before = sheet.styles?.[ref]
    if (JSON.stringify(before ?? {}) === JSON.stringify(style ?? {})) continue
    setStyle(sheet, ref, structuredClone(style))
    styles.push({ ref, before: before && structuredClone(before), after: style && structuredClone(style) })
  }
  return styles.length ? { kind: 'cells', sheet: sheetIndex, cells: [], styles } : null
}

/** Joins cell patches of one sheet. */
export function merge(sheet: number, ...patches: (Patch | null)[]): Patch | null {
  const cells: CellChange[] = []
  const styles: StyleChange[] = []
  for (const p of patches) {
    if (!p || p.kind !== 'cells') continue
    cells.push(...p.cells)
    styles.push(...p.styles)
  }
  return cells.length || styles.length ? { kind: 'cells', sheet, cells, styles } : null
}

/** What a copy holds: raw input, display text and styles of a rectangle. */
export interface Clip { origin: Cell; raw: string[][]; text: string[][]; styles: (Style | undefined)[][] }

export function copyRange(sheet: Sheet, range: Range, display: (cell: Cell) => string): Clip {
  const r = clampRange(sheet, range)
  const clip: Clip = { origin: r.start, raw: [], text: [], styles: [] }
  for (let row = r.start.row; row <= r.end.row; row++) {
    const raw: string[] = []
    const text: string[] = []
    const styles: (Style | undefined)[] = []
    for (let col = r.start.col; col <= r.end.col; col++) {
      const ref = cellRef({ row, col })
      raw.push(sheet.cells?.[ref] ?? '')
      text.push(display({ row, col }))
      styles.push(sheet.styles?.[ref])
    }
    clip.raw.push(raw)
    clip.text.push(text)
    clip.styles.push(styles)
  }
  return clip
}

/**
 * Pastes rows at a cell. With a clip from this app, formulas shift by the
 * move and styles come along; plain rows are pasted as typed input. A paste
 * smaller than a selection repeats to fill it when it divides evenly.
 */
export function paste(wb: Workbook, sheetIndex: number, target: Range, rows: string[][], clip?: Clip | null): Patch | null {
  if (!rows.length) return null
  const height = rows.length
  const width = Math.max(...rows.map(r => r.length))
  const targetRows = target.end.row - target.start.row + 1
  const targetCols = target.end.col - target.start.col + 1
  const repeatRows = targetRows % height === 0 && targetRows <= MAX_ROWS ? targetRows / height : 1
  const repeatCols = targetCols % width === 0 ? targetCols / width : 1
  const entries: [string, string][] = []
  const styles: [string, Style | undefined][] = []
  for (let ry = 0; ry < repeatRows; ry++) {
    for (let rx = 0; rx < repeatCols; rx++) {
      for (let y = 0; y < height; y++) {
        for (let x = 0; x < width; x++) {
          const row = target.start.row + ry * height + y
          const col = target.start.col + rx * width + x
          if (row >= MAX_ROWS || col >= MAX_COLUMNS) continue
          let raw = rows[y][x] ?? ''
          if (clip) raw = shiftFormula(clip.raw[y]?.[x] ?? raw, row - (clip.origin.row + y), col - (clip.origin.col + x))
          entries.push([cellRef({ row, col }), raw])
          if (clip) styles.push([cellRef({ row, col }), clip.styles[y]?.[x]])
        }
      }
    }
  }
  return merge(sheetIndex, setCells(wb, sheetIndex, entries), copyStyles(wb, sheetIndex, styles))
}

/** Reads tab-separated text with quoted fields, as spreadsheets put on the clipboard. */
export function parseTSV(text: string): string[][] {
  const source = text.replace(/\r\n?/g, '\n').replace(/\n$/, '')
  if (!source) return [['']]
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let i = 0
  let quoted = false
  while (i < source.length) {
    const c = source[i]
    if (quoted) {
      if (c === '"') {
        if (source[i + 1] === '"') { field += '"'; i += 2; continue }
        quoted = false
        i++
        continue
      }
      field += c
      i++
      continue
    }
    if (c === '"' && field === '') { quoted = true; i++; continue }
    if (c === '\t') { row.push(field); field = ''; i++; continue }
    if (c === '\n') { row.push(field); rows.push(row); row = []; field = ''; i++; continue }
    field += c
    i++
  }
  row.push(field)
  rows.push(row)
  return rows
}

/** Writes rows as tab-separated text, quoting fields that hold tabs, newlines or quotes. */
export function toTSV(rows: string[][]): string {
  return rows.map(row => row.map(field => /[\t\n\r"]/.test(field) ? '"' + field.replaceAll('"', '""') + '"' : field).join('\t')).join('\n')
}

// --------------------------------------------- insert and delete rows/cols

// A blank source follows its owner. An explicit source follows that named
// tab even when a chart is copied to another tab or tabs are reordered.
function updateSourceCharts(sheets: Sheet[], source: Sheet, update: (chart: Chart) => Chart) {
  const name = source.name.toLowerCase()
  for (const owner of sheets) {
    if (!owner.charts?.length) continue
    owner.charts = owner.charts.map(chart => {
      const matches = chart.sourceSheet ? chart.sourceSheet.toLowerCase() === name : owner === source
      return matches ? update(chart) : chart
    })
  }
}

/**
 * Inserts (count > 0) or deletes (count < 0) rows or columns at `at` of a
 * sheet, moving cells, styles, sizes, rules and charts, and updating every
 * formula in the workbook that refers to the sheet.
 */
export function shiftCells(wb: Workbook, sheetIndex: number, axis: 'row' | 'col', at: number, count: number) {
  const sheets = sheetsOf(wb)
  const sheet = sheets[sheetIndex]
  const move = (cell: Cell): Cell | null => {
    const position = axis === 'row' ? cell.row : cell.col
    if (position < at) return cell
    if (count < 0 && position < at - count) return null
    const next = position + count
    if (next >= (axis === 'row' ? MAX_ROWS : MAX_COLUMNS)) return null
    return axis === 'row' ? { row: next, col: cell.col } : { row: cell.row, col: next }
  }
  const remap = <T>(map: Record<string, T | undefined> | null | undefined) => {
    const out: Record<string, T> = {}
    for (const [ref, value] of Object.entries(map ?? {})) {
      const cell = parseCell(ref)
      if (!cell || value === undefined) continue
      const moved = move(cell)
      if (moved) out[cellRef(moved)] = value
    }
    return out
  }
  sheet.cells = remap(sheet.cells)
  sheet.styles = remap(sheet.styles)
  const sizes = axis === 'row' ? sheet.rows : sheet.cols
  const shifted: Record<string, number> = {}
  for (const [key, size] of Object.entries(sizes ?? {})) {
    const index = axis === 'row' ? Number(key) - 1 : columnIndexOf(key)
    if (index < 0 || size === undefined) continue
    const moved = move(axis === 'row' ? { row: index, col: 0 } : { row: 0, col: index })
    if (!moved) continue
    shifted[axis === 'row' ? String(moved.row + 1) : cellRef({ row: 0, col: moved.col }).replace(/\d+$/, '')] = size
  }
  if (axis === 'row') sheet.rows = shifted
  else sheet.cols = shifted
  for (const s of sheets) {
    for (const [ref, raw] of Object.entries(s.cells ?? {})) {
      if (raw && isFormula(raw)) s.cells![ref] = adjustFormula(raw, s.name, sheet.name, axis, at, count)
    }
  }
  const adjust = (text: string) => adjustRange(text, axis, at, count)
  if (sheet.analyses) sheet.analyses = sheet.analyses.map(spec => {
    const before = parseRange(spec.range)
    const range = adjust(spec.range)
    if (!before || !range) return { ...spec, range: '#REF!' }
    if (axis === 'row') {
      const headers = spec.headers === 'first' && !move(before.start) ? 'none' : spec.headers
      return { ...spec, range, headers }
    }
    let removed = false
    const shift = (name: string) => {
      const moved = move({ row: 0, col: columnIndexOf(name) })
      if (moved) return columnName(moved.col)
      removed = true
      return name
    }
    const next = {
      ...spec, range,
      groups: spec.groups?.map(shift), columns: spec.columns?.map(shift),
      model: spec.model && {
        ...spec.model,
        factors: spec.model.factors && Object.fromEntries(Object.entries(spec.model.factors).map(([key, ref]) => [shift(key), ref])),
        interactions: spec.model.interactions?.map(pair => ({ left: shift(pair.left), right: shift(pair.right) })),
        offset: spec.model.offset && shift(spec.model.offset),
      },
      inference: spec.inference && {
        ...spec.inference,
        pairId: spec.inference.pairId ? shift(spec.inference.pairId) : spec.inference.pairId,
      },
      multivariate: spec.multivariate && {
        ...spec.multivariate,
        groupFold: spec.multivariate.groupFold ? shift(spec.multivariate.groupFold) : spec.multivariate.groupFold,
      },
      survival: spec.survival && {
        ...spec.survival,
        time: spec.survival.time ? shift(spec.survival.time) : spec.survival.time,
        event: spec.survival.event ? shift(spec.survival.event) : spec.survival.event,
      },
      mixed: spec.mixed && {
        ...spec.mixed,
        group: spec.mixed.group ? shift(spec.mixed.group) : spec.mixed.group,
      },
      values: spec.values?.map(shift) ?? null, weight: spec.weight && shift(spec.weight),
      dateBins: spec.dateBins && Object.fromEntries(Object.entries(spec.dateBins).map(([key, bin]) => [shift(key), bin])),
      calculations: spec.calculations?.map(c => ({ ...c, left: shift(c.left), right: shift(c.right) })),
    }
    return removed ? { ...spec, range: '#REF!' } : next
  })
  sheet.validation = (sheet.validation ?? []).flatMap(v => { const range = adjust(v.range); return range ? [{ ...v, range }] : [] })
  sheet.conditional = (sheet.conditional ?? []).flatMap(c => { const range = adjust(c.range); return range ? [{ ...c, range }] : [] })
  updateSourceCharts(sheets, sheet, chart => {
    const ring = chart.type === 'pie' || chart.type === 'doughnut'
    if (chart.orientation === 'rows') {
      const before = parseRange(chart.range)
      const range = adjust(chart.range)
      const after = range && parseRange(range)
      if (!before || !range || !after) return { ...chart, range: '#REF!' }
      if (axis === 'col') {
        // Removing a fixed heading must not consume the first observation.
        if (chart.headers === 'first' && !move(before.start)) return { ...chart, range, headers: 'none' }
      } else if (before.start.row !== before.end.row) {
        // Losing labels or every value would promote a different row. Rings
        // also depend on the first weight row and cannot skip inserted rows.
        if (!move(before.start) || after.start.row === after.end.row) return { ...chart, range: '#REF!' }
        const weight = before.start.row + 1
        if (ring && (!move({ row: weight, col: before.start.col }) || (count > 0 && at === weight))) {
          return { ...chart, range: '#REF!' }
        }
      }
      return { ...chart, range }
    }
    if (isGraphChart(chart.type) && chart.graph) {
      if (chart.range === '#REF!') return chart
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      const spans = chart.range.split(',')
      const parts = spans.map(adjust)
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const range = chartSource(parts.join(',')).ref
      if (!range) return { ...chart, range: '#REF!' }
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      if (axis !== 'col') return { ...chart, range, headers }
      const graph = { ...chart.graph }
      const shiftCol = (name?: string) => {
        if (!name) return { value: undefined as string | undefined, lost: false }
        const moved = move({ row: before.start.row, col: columnIndexOf(name) })
        return moved ? { value: columnName(moved.col), lost: false } : { value: name, lost: true }
      }
      if (chart.type === 'alluvial') {
        const stages: string[] = []
        for (const col of graph.stages ?? []) {
          const shifted = shiftCol(col)
          if (shifted.lost || !shifted.value) return { ...chart, range: '#REF!' }
          stages.push(shifted.value)
        }
        const weight = shiftCol(graph.weight)
        if (weight.lost) return { ...chart, range: '#REF!' }
        graph.stages = stages
        if (weight.value) graph.weight = weight.value
      } else {
        const src = shiftCol(graph.source)
        const dst = shiftCol(graph.target)
        const weight = shiftCol(graph.weight)
        if (src.lost || dst.lost || weight.lost) return { ...chart, range: '#REF!' }
        if (src.value) graph.source = src.value
        if (dst.value) graph.target = dst.value
        if (weight.value) graph.weight = weight.value
      }
      return { ...chart, range, headers, graph }
    }
    if (isMapChart(chart.type) && chart.map) {
      if (chart.range === '#REF!') return chart
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      const spans = chart.range.split(',')
      const parts = spans.map(adjust)
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const range = chartSource(parts.join(',')).ref
      if (!range) return { ...chart, range: '#REF!' }
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      if (axis !== 'col') return { ...chart, range, headers }
      const map = { ...chart.map }
      for (const role of MAP_ROLE_FIELDS) {
        const name = map[role]
        if (!name) continue
        const moved = move({ row: before.start.row, col: columnIndexOf(name) })
        if (!moved) return { ...chart, range: '#REF!' }
        map[role] = columnName(moved.col)
      }
      return { ...chart, range, headers, map }
    }
    if (isHierarchyChart(chart.type) && chart.hierarchy) {
      if (chart.range === '#REF!') return chart
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      const spans = chart.range.split(',')
      const parts = spans.map(adjust)
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const range = chartSource(parts.join(',')).ref
      if (!range) return { ...chart, range: '#REF!' }
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      if (axis !== 'col') return { ...chart, range, headers }
      const hierarchy = { ...chart.hierarchy }
      for (const role of HIERARCHY_ROLE_FIELDS) {
        const name = hierarchy[role]
        if (!name) continue
        const moved = move({ row: before.start.row, col: columnIndexOf(name) })
        if (!moved) return { ...chart, range: '#REF!' }
        hierarchy[role] = columnName(moved.col)
      }
      return { ...chart, range, headers, hierarchy }
    }
    if (chart.type === 'radar') {
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      const fields = before.columns ?? Array.from({ length: before.end.col - before.start.col + 1 }, (_, i) => before.start.col + i)
      const parts = fields.map(col => adjust(rangeRef({ start: { ...before.start, col }, end: { ...before.end, col } })))
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      return { ...chart, headers, range: chartSource(parts.join(',')).ref ?? '#REF!' }
    }
    if (chart.type === 'stock' && chart.market) {
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      const market = { ...chart.market }
      const fields = [before.start.col]
      for (const role of ['open', 'high', 'low', 'close', 'volume'] as const) {
        const name = market[role]
        if (!name) continue
        const col = columnIndexOf(name)
        const moved = move({ row: before.start.row, col })
        if (axis === 'col' && !moved) return { ...chart, range: '#REF!' }
        if (moved) market[role] = columnName(moved.col)
        fields.push(col)
      }
      const parts = fields.sort((a,b) => a-b).map(col =>
        adjust(rangeRef({ start: { ...before.start, col }, end: { ...before.end, col } })))
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      return { ...chart, headers, market, range: chartSource(parts.join(',')).ref ?? '#REF!' }
    }
    if (chart.type === 'waterfall' || chart.type === 'funnel') {
      const before = chartSource(chart.range).range
      if (!before) return { ...chart, range: '#REF!' }
      // Keep label and value fields separate when inserting between them.
      const parts = [...new Set([before.start.col, before.end.col])].map(col =>
        adjust(rangeRef({ start: { ...before.start, col }, end: { ...before.end, col } })))
      if (parts.includes(null)) return { ...chart, range: '#REF!' }
      const range = chartSource(parts.join(',')).ref
      if (!range) return { ...chart, range: '#REF!' }
      const subtotals = chart.subtotals?.flatMap(ref => {
        const cell = parseCell(ref)
        const shifted = cell && move(cell)
        return shifted ? [cellRef(shifted)] : []
      })
      const headers = axis === 'row' && chart.headers === 'first' && !move(before.start) ? 'none' : chart.headers
      return { ...chart, range, subtotals, headers }
    }
    // Losing a span could silently promote another series to labels.
    const spans = chart.range.split(',')
    const protectedFields = chart.points?.length || ring || chart.spacing === 'elapsed' || chart.stacking === 'stacked' || chart.stacking === 'percent'
    if (axis === 'col' && protectedFields) {
      const first = parseRange(spans[0])
      // A surviving value must never become a replacement category key.
      if (!first || !move(first.start)) return { ...chart, range: '#REF!' }
      if (ring) {
        // Rings always read the first selected value. Exclude new columns
        // inserted between the labels and the original slice weights.
        const weight = first.start.col < first.end.col ? first.start.col + 1 : parseRange(spans[1] ?? '')?.start.col
        if (weight !== undefined && !move({ row: 0, col: weight })) return { ...chart, range: '#REF!' }
        if (count > 0 && at === first.start.col + 1 && at <= first.end.col) {
          spans.splice(0, 1,
            rangeRef({ start: first.start, end: { ...first.end, col: first.start.col } }),
            rangeRef({ start: { ...first.start, col: at }, end: first.end }))
        }
      }
    }
    const parts = spans.map(adjust)
    if (parts.includes(null)) return { ...chart, range: '#REF!' }
    const source = chartSource(parts.join(','), xyChart(chart.type))
    const range = source.ref ?? '#REF!'
    if (axis !== 'col' || range === '#REF!' || range === chart.range) return { ...chart, range }
    if (xyChart(chart.type)) {
      const before = parseRange(chart.range)
      if (!before || before.end.col - before.start.col > 256) return { ...chart, range: '#REF!' }
      const fields = Array.from({ length: before.end.col - before.start.col + 1 }, (_, i) => columnName(before.start.col + i))
      const bindings = chart.series?.length ? chart.series : defaultXY(fields, chart.type)
      const shift = (name?: string) => {
        if (!name) return undefined
        const moved = move({ row: 0, col: columnIndexOf(name) })
        return moved ? columnName(moved.col) : undefined
      }
      const series = []
      for (const layer of bindings) {
        const column = shift(layer.column)
        const xColumn = shift(layer.xColumn)
        const sizeColumn = shift(layer.sizeColumn)
        if (!column || !xColumn || (layer.sizeColumn && !sizeColumn)) return { ...chart, range: '#REF!' }
        series.push({ ...layer, column, xColumn, sizeColumn })
      }
      return { ...chart, range, series }
    }
    // Row edits leave the category keys intact. Missing or duplicate labels
    // suspend their colors until they become unique again.
    if (protectedFields && source.range?.start.col === source.range?.end.col) {
      const before = parseRange(chart.range)
      if (!before || before.start.col !== before.end.col) return { ...chart, range: '#REF!' }
    }
    const next = { ...chart, range }
    const shiftStyle = <T extends { column: string }>(style: T): T[] => {
      const moved = move({ row: 0, col: columnIndexOf(style.column) })
      if (!moved || !source.range) return []
      // Deleting the label column can promote a former value column to labels.
      if (source.range.start.col !== source.range.end.col && moved.col === source.range.start.col) return []
      return [{ ...style, column: columnName(moved.col) }]
    }
    if (chart.series?.length) next.series = chart.series.flatMap(shiftStyle)
    if (chart.type === 'combo' && chart.stacking === 'stacked' && !hasAreaPair(next.series)) {
      // Preserve the full spec for repair. Saving an invalid partial stack
      // would prevent unrelated workbook edits from being persisted.
      return { ...chart, range: '#REF!' }
    }
    if (chart.points?.length) next.points = chart.points.flatMap(shiftStyle)
    return next
  })
  const sheetLower = sheet.name.toLowerCase()
  for (const owner of sheets) {
    if (!owner.charts?.length) continue
    owner.charts = owner.charts.map(chart => {
      if (!isGraphChart(chart.type) || !chart.graph?.nodeRange || chart.range === '#REF!') return chart
      const nodeSheetName = (chart.graph.nodeSheet || chart.sourceSheet || owner.name).toLowerCase()
      if (nodeSheetName !== sheetLower) return chart
      const nr = parseRange(chart.graph.nodeRange)
      const nextNodeRange = adjust(chart.graph.nodeRange)
      if (!nr || !nextNodeRange) return { ...chart, range: '#REF!' }
      const graph = { ...chart.graph, nodeRange: nextNodeRange }
      if (axis === 'col') {
        const idCol = graph.nodeId ? columnIndexOf(graph.nodeId) : nr.start.col
        const movedId = move({ row: nr.start.row, col: idCol })
        if (!movedId) return { ...chart, range: '#REF!' }
        if (graph.nodeId) graph.nodeId = columnName(movedId.col)
        if (graph.nodeLabel) {
          const movedLabel = move({ row: nr.start.row, col: columnIndexOf(graph.nodeLabel) })
          if (!movedLabel) return { ...chart, range: '#REF!' }
          graph.nodeLabel = columnName(movedLabel.col)
        }
      }
      return { ...chart, graph }
    })
  }
  const frozen = axis === 'row' ? sheet.freeze.rows : sheet.freeze.cols
  if (frozen > at) {
    const next = count > 0 ? frozen + count : Math.max(at, frozen + count)
    if (axis === 'row') sheet.freeze.rows = next
    else sheet.freeze.cols = next
  }
}

function columnIndexOf(letters: string): number {
  const cell = parseCell(letters + '1')
  return cell ? cell.col : -1
}

/** Moves an A1 range string for an insert or delete; null when it was deleted. */
export function adjustRange(text: string, axis: 'row' | 'col', at: number, count: number): string | null {
  const range = parseRange(text)
  if (!range) return text
  const whole = axis === 'row' ? range.start.row === 0 && range.end.row === MAX_ROWS - 1 : range.start.col === 0 && range.end.col === MAX_COLUMNS - 1
  if (whole) return text
  const start = axis === 'row' ? range.start.row : range.start.col
  const end = axis === 'row' ? range.end.row : range.end.col
  let a = start
  let b = end
  if (count > 0) {
    if (start >= at) a += count
    if (end >= at) b += count
  } else {
    const last = at - count - 1
    if (start >= at && end <= last) return null
    if (start > last) a += count
    else if (start >= at) a = at
    if (end > last) b += count
    else if (end >= at) b = at - 1
  }
  const next: Range = axis === 'row'
    ? { start: { row: a, col: range.start.col }, end: { row: b, col: range.end.col } }
    : { start: { row: range.start.row, col: a }, end: { row: range.end.row, col: b } }
  return rangeRef(normalizeRange(next.start, next.end))
}

// ------------------------------------------------------------------- sheets

export function addSheet(wb: Workbook, name = nextSheetName(wb), rtl = false): number {
  const sheets = sheetsOf(wb)
  sheets.push(newSheet(name, rtl))
  wb.active = sheets.length - 1
  return wb.active
}

export function renameSheet(wb: Workbook, index: number, name: string) {
  const sheets = sheetsOf(wb)
  const from = sheets[index].name
  const fromLower = from.toLowerCase()
  updateSourceCharts(sheets, sheets[index], chart => chart.sourceSheet ? { ...chart, sourceSheet: name } : chart)
  for (const owner of sheets) {
    if (!owner.charts?.length) continue
    owner.charts = owner.charts.map(chart =>
      chart.graph?.nodeSheet && chart.graph.nodeSheet.toLowerCase() === fromLower
        ? { ...chart, graph: { ...chart.graph, nodeSheet: name } }
        : chart,
    )
  }
  sheets[index].name = name
  for (const s of sheets) {
    for (const [ref, raw] of Object.entries(s.cells ?? {})) {
      if (raw && isFormula(raw)) s.cells![ref] = renameSheetInFormula(raw, from, name)
    }
  }
}

export function deleteSheet(wb: Workbook, index: number) {
  const sheets = sheetsOf(wb)
  if (sheets.length <= 1 || !sheets[index]) return false
  const [removed] = sheets.splice(index, 1)
  // Preserve styles for repair but sever the binding permanently. Reusing
  // the deleted name must not reconnect the chart to unrelated data.
  updateSourceCharts(sheets, removed, chart => {
    const broken = { ...chart, range: '#REF!' }
    delete broken.sourceSheet
    return broken
  })
  const removedLower = removed.name.toLowerCase()
  for (const owner of sheets) {
    if (!owner.charts?.length) continue
    owner.charts = owner.charts.map(chart => {
      if (chart.graph?.nodeSheet?.toLowerCase() !== removedLower) return chart
      const graph = { ...chart.graph }
      delete graph.nodeSheet
      return { ...chart, range: '#REF!', graph }
    })
  }
  if (wb.active >= sheets.length || wb.active > index) wb.active = Math.max(0, wb.active - 1)
}

export function moveSheet(wb: Workbook, from: number, to: number) {
  const sheets = sheetsOf(wb)
  if (from === to || to < 0 || to >= sheets.length) return false
  const active = sheets[wb.active]
  const [sheet] = sheets.splice(from, 1)
  sheets.splice(to, 0, sheet)
  wb.active = sheets.indexOf(active)
}

// ---------------------------------------------------------- sort and filter

/**
 * Sorts the rows of a range by one column, keeping each row's cells and
 * styles together. Formulas move with their row, shifted like a cut and paste.
 * Empty values sort last in both directions.
 */
export function sortRange(wb: Workbook, sheetIndex: number, range: Range, column: number, ascending: boolean, values: (cell: Cell) => Value, header = false) {
  const sheet = sheetsOf(wb)[sheetIndex]
  const r = clampRange(sheet, range)
  const first = r.start.row + (header ? 1 : 0)
  const rows: { index: number; key: Value }[] = []
  for (let row = first; row <= r.end.row; row++) rows.push({ index: row, key: values({ row, col: column }) })
  rows.sort((a, b) => {
    const ea = a.key.kind === 'empty'
    const eb = b.key.kind === 'empty'
    if (ea || eb) return ea === eb ? a.index - b.index : ea ? 1 : -1
    if (a.key.kind === 'error' || b.key.kind === 'error') {
      return a.key.kind === b.key.kind ? a.index - b.index : a.key.kind === 'error' ? 1 : -1
    }
    const order = compareValues(a.key, b.key)
    return (ascending ? order : -order) || a.index - b.index
  })
  const cells = { ...(sheet.cells ?? {}) }
  const styles = { ...(sheet.styles ?? {}) }
  rows.forEach((source, offset) => {
    const row = first + offset
    for (let col = r.start.col; col <= r.end.col; col++) {
      const from = cellRef({ row: source.index, col })
      const to = cellRef({ row, col })
      const raw = sheet.cells?.[from] ?? ''
      if (raw) cells[to] = shiftFormula(raw, row - source.index, 0)
      else delete cells[to]
      const style = sheet.styles?.[from]
      if (style) styles[to] = style
      else delete styles[to]
    }
  })
  sheet.cells = cells
  sheet.styles = styles
  // Subtotals follow their source records. A partial sort may move a
  // subtotal outside its binding, which needs repair before rendering.
  const destinations = new Map(rows.map(({ index }, i) => [index, first + i]))
  updateSourceCharts(sheetsOf(wb), sheet, chart => {
    if (!chart.subtotals?.length || chart.range === '#REF!') return chart
    const range = chartSource(chart.range).range
    if (!range) return chart
    let lost = false
    const subtotals = chart.subtotals.map(ref => {
      const cell = parseCell(ref)
      if (!cell || cell.col < r.start.col || cell.col > r.end.col) return ref
      const row = destinations.get(cell.row)
      if (row == null) return ref
      if (row < range.start.row || (!chart.extend && row > range.end.row)) lost = true
      return cellRef({ row, col: cell.col })
    })
    return { ...chart, subtotals, range: lost ? '#REF!' : chart.range }
  })
}

/** A column filter: the display texts to show, or a text to contain. */
export interface ColumnFilter { col: number; values?: string[]; contains?: string }

/**
 * Remaps index-keyed sheet filters across structural workbook changes
 * (sheet deletion, reordering, addition, reload, undo/redo, and in-place rename).
 */
export function remapSheetFilters<T>(
  prevSheets: readonly Sheet[],
  nextSheets: readonly Sheet[],
  prevFilters: Record<number, T | undefined>,
): Record<number, T | undefined> {
  if (!Object.values(prevFilters).some(v => v !== undefined)) return {}
  const next: Record<number, T | undefined> = {}
  const prevByName = new Map<string, { index: number; filter: T | undefined }>()
  const prevNames = new Set<string>()
  prevSheets.forEach((sheet, i) => {
    const key = sheet.name.toLowerCase()
    prevNames.add(key)
    prevByName.set(key, { index: i, filter: prevFilters[i] })
  })
  const nextNames = new Set(nextSheets.map(sheet => sheet.name.toLowerCase()))
  nextSheets.forEach((sheet, j) => {
    const key = sheet.name.toLowerCase()
    const match = prevByName.get(key)
    if (match) {
      if (match.filter !== undefined) next[j] = match.filter
      return
    }
    if (
      prevSheets.length === nextSheets.length &&
      prevFilters[j] !== undefined &&
      !nextNames.has(prevSheets[j].name.toLowerCase()) &&
      !prevNames.has(key)
    ) {
      next[j] = prevFilters[j]
    }
  })
  return next
}

/** The rows of a range hidden by filters (the header row always shows). */
export function filteredRows(range: Range, filters: ColumnFilter[], display: (cell: Cell) => string): Set<number> {
  const hidden = new Set<number>()
  if (!filters.length) return hidden
  const prepared = filters.map(f => ({
    col: f.col,
    values: f.values ? new Set(f.values) : null,
    contains: f.contains ? f.contains.toLowerCase() : null,
  }))
  for (let row = range.start.row + 1; row <= range.end.row; row++) {
    for (let i = 0; i < prepared.length; i++) {
      const f = prepared[i]
      const text = display({ row, col: f.col })
      if (f.values && !f.values.has(text)) { hidden.add(row); break }
      if (f.contains && !text.toLowerCase().includes(f.contains)) { hidden.add(row); break }
    }
  }
  return hidden
}

/** The distinct display texts of a column, for a filter list. */
export function columnValues(range: Range, col: number, display: (cell: Cell) => string, limit = 500): string[] {
  const seen = new Set<string>()
  for (let row = range.start.row + 1; row <= range.end.row && seen.size < limit; row++) seen.add(display({ row, col }))
  return [...seen].sort((a, b) => a.localeCompare(b))
}

// ------------------------------------------------------------ find/replace

export interface FindOptions { matchCase: boolean; wholeCell?: boolean; allSheets: boolean; sheet: number; formulas?: boolean }
export interface Match { sheet: number; cell: Cell }

const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

function matcher(query: string, options: FindOptions): RegExp {
  const body = escapeRegExp(query)
  return new RegExp(options.wholeCell ? '^' + body + '$' : body, options.matchCase ? 'gu' : 'giu')
}

/** Finds cells whose display text (or raw input) contains the query, in row order. */
export function findAll(wb: Workbook, query: string, options: FindOptions, display: (sheet: number, cell: Cell) => string): Match[] {
  if (!query) return []
  const pattern = matcher(query, options)
  const matches: Match[] = []
  sheetsOf(wb).forEach((sheet, index) => {
    if (!options.allSheets && index !== options.sheet) return
    const cells = Object.keys(sheet.cells ?? {}).map(parseCell).filter((c): c is Cell => !!c)
    cells.sort((a, b) => a.row - b.row || a.col - b.col)
    for (const cell of cells) {
      const raw = sheet.cells?.[cellRef(cell)] ?? ''
      const text = options.formulas || !isFormula(raw) ? raw : display(index, cell)
      pattern.lastIndex = 0
      if (pattern.test(text)) matches.push({ sheet: index, cell })
    }
  })
  return matches
}

/** Replaces the query in the raw input of matched cells. Formulas are skipped unless asked. */
export function replaceAll(wb: Workbook, query: string, replacement: string, options: FindOptions, matches: Match[]): Patch | null {
  const pattern = matcher(query, options)
  const bySheet = new Map<number, [string, string][]>()
  for (const m of matches) {
    const sheet = sheetsOf(wb)[m.sheet]
    const ref = cellRef(m.cell)
    const raw = sheet.cells?.[ref] ?? ''
    if (isFormula(raw) && !options.formulas) continue
    const next = raw.replace(pattern, () => replacement)
    if (next !== raw) {
      let list = bySheet.get(m.sheet)
      if (!list) {
        list = []
        bySheet.set(m.sheet, list)
      }
      list.push([ref, next])
    }
  }
  if (bySheet.size === 1) {
    const [[sheet, entries]] = [...bySheet]
    return setCells(wb, sheet, entries)
  }
  if (!bySheet.size) return null
  const before = structuredClone(wb)
  for (const [sheet, entries] of bySheet) setCells(wb, sheet, entries)
  return { kind: 'workbook', before, after: structuredClone(wb) }
}

/** Counts how many cells were modified by a cells or workbook patch (e.g. from replaceAll). */
export function patchChangedCellCount(patch: Patch | null): number {
  if (!patch) return 0
  if (patch.kind === 'cells') return patch.cells.length
  if (patch.kind === 'workbook') {
    let count = 0
    const beforeSheets = sheetsOf(patch.before)
    const afterSheets = sheetsOf(patch.after)
    const len = Math.max(beforeSheets.length, afterSheets.length)
    for (let i = 0; i < len; i++) {
      const beforeCells = beforeSheets[i]?.cells ?? {}
      const afterCells = afterSheets[i]?.cells ?? {}
      const refs = new Set([...Object.keys(beforeCells), ...Object.keys(afterCells)])
      for (const ref of refs) {
        if ((beforeCells[ref] ?? '') !== (afterCells[ref] ?? '')) count++
      }
    }
    return count
  }
  return 0
}

// ----------------------------------------------------------------- summary

export interface Summary { sum: number; count: number; numbers: number; average: number | null }

/** SUM, AVERAGE and COUNT of the selected values for the status bar. */
export function summarize(values: Iterable<Value>): Summary {
  let sum = 0
  let numbers = 0
  let count = 0
  for (const v of values) {
    if (v.kind === 'empty') continue
    count++
    if (v.kind === 'number') { sum += v.num; numbers++ }
  }
  return { sum, count, numbers, average: numbers ? sum / numbers : null }
}

export interface Group { key: string; count: number; sum: number; average: number | null }

/** Groups rows by one column and totals another, for the summary dialog. */
export function groupSummary(range: Range, by: number, of: number, display: (cell: Cell) => string, value: (cell: Cell) => Value, header = true): Group[] {
  const groups = new Map<string, { count: number; sum: number; numbers: number }>()
  for (let row = range.start.row + (header ? 1 : 0); row <= range.end.row; row++) {
    const key = display({ row, col: by })
    const v = value({ row, col: of })
    const group = groups.get(key) ?? { count: 0, sum: 0, numbers: 0 }
    group.count++
    if (v.kind === 'number') { group.sum += v.num; group.numbers++ }
    groups.set(key, group)
  }
  return [...groups].map(([key, g]) => ({ key, count: g.count, sum: g.sum, average: g.numbers ? g.sum / g.numbers : null }))
    .sort((a, b) => a.key.localeCompare(b.key))
}

/** Evaluated values of the cells of a range that hold something. */
export function* rangeValues(sheet: Sheet, sheetIndex: number, range: Range, evaluator: Evaluator): Generator<Value> {
  const r = clampRange(sheet, range)
  const area = (r.end.row - r.start.row + 1) * (r.end.col - r.start.col + 1)
  if (area > 50000) {
    for (const ref of Object.keys(sheet.cells ?? {})) {
      const cell = parseCell(ref)
      if (cell && cell.row >= r.start.row && cell.row <= r.end.row && cell.col >= r.start.col && cell.col <= r.end.col) yield evaluator.value(sheetIndex, cell)
    }
    return
  }
  for (let row = r.start.row; row <= r.end.row; row++) {
    for (let col = r.start.col; col <= r.end.col; col++) {
      if (sheet.cells?.[cellRef({ row, col })]) yield evaluator.value(sheetIndex, { row, col })
    }
  }
}
