// The state of one open workbook in the grid: the workbook, selection,
// editing, filters and history. Components read it; every change goes
// through commit(), which records undo and schedules a save.
import {
  Evaluator,
  EMPTY,
  detectWorkbookScripts,
  isFormula,
  parseFormula,
  type ScriptLanguage,
  type ScriptResult,
  type Value,
  type WorkbookScriptDetection,
} from './formula'

export { detectWorkbookScripts }
export type { ScriptLanguage, WorkbookScriptDetection }
import { compileConditionals, formatValue, effectiveStyle, validateInput, validationFor } from './format'
import { History } from './history'
import { DEFAULT_COL_WIDTH, DEFAULT_ROW_HEIGHT, MAX_COL_WIDTH, MAX_ROW_HEIGHT, MIN_SIZE, columnKey, rowKey } from './layout'
import { MAX_COLUMNS, MAX_ROWS, cellRef, normalizeRange, parseCell, parseRange, rangeRef, type Cell, type Range } from './refs'
import type { PluginSheet, SheetsBridge } from '../plugins/editorBridge'
import { at, selectionRange, type Selection } from './selection'
import {
  addSheet, applyPatch, bounds, clampRange, copyRange, deleteSheet, fill, fillSelection, filteredRows, merge, moveSheet,
  normalizeWorkbook, paste, remapSheetFilters, renameSheet, setCells, sheetNameError, sheetsOf, shiftCells, sortRange, structural, updateMeta, updateStyles,
  type Clip, type ColumnFilter, type Patch, type Sheet, type SheetMetaKey, type Style, type Workbook,
} from './workbook'

export interface Editing { value: string; mode: 'enter' | 'edit'; cell: Cell; sheet: number }
export interface SheetFilter { range: Range; columns: ColumnFilter[] }

export class SheetController {
  wb = $state.raw<Workbook>({ active: 0, sheets: [] })
  /** Bumps on every change, so derived values recompute. */
  revision = $state(0)
  /** Bumps only when cell values/formulas or workbook structure change. */
  dataRevision = $state(0)
  /** Bumps when cell inputs or workbook structure change (not when scriptCache is merged). */
  scriptInputRevision = $state(0)
  /** Bumps when cell styles or workbook structure change. */
  styleRevision = $state(0)
  /** Bumps when row/col sizes, freeze, rtl, or workbook structure change. */
  layoutRevision = $state(0)
  /** Bumps when conditional formatting rules or workbook structure change. */
  conditionalRevision = $state(0)
  /** Tracks the active sheet index independently of cell edits. */
  activeSheet = $state(0)
  selection = $state<Selection>(at({ row: 0, col: 0 }))
  editing = $state<Editing | null>(null)
  notice = $state('')
  locked = $state(false)
  filters = $state<Record<number, SheetFilter | undefined>>({})
  private history = new History()
  private _evaluator = new Evaluator([])
  clip: Clip | null = null
  clipText = ''

  constructor(private onchange: () => void) {}

  load(wb: Workbook) {
    this.wb = normalizeWorkbook(structuredClone(wb))
    this.activeSheet = this.wb.active
    this._evaluator.setOptions({ date1904: !!this.wb.date1904, scriptCache: this.wb.scriptCache ?? undefined })
    this._evaluator.setSheets(sheetsOf(this.wb))
    this.history.clear()
    this.editing = null
    this.filters = {}
    const sheet = sheetsOf(this.wb)[this.activeSheet]
    if (!sheet) return
    this.selection = at({ row: Math.min(this.selection.active.row, MAX_ROWS - 1), col: Math.min(this.selection.active.col, MAX_COLUMNS - 1) })
    this.dataRevision++
    this.scriptInputRevision++
    this.styleRevision++
    this.layoutRevision++
    this.conditionalRevision++
    this.revision++
  }

  /** Replaces the workbook from storage while keeping the view, after a reload. */
  replace(wb: Workbook) {
    const prevSheets = sheetsOf(this.wb)
    const active = this.wb.active
    this.wb = normalizeWorkbook(structuredClone(wb))
    if (active < sheetsOf(this.wb).length) this.wb.active = active
    this.activeSheet = this.wb.active
    this.filters = remapSheetFilters(prevSheets, sheetsOf(this.wb), this.filters)
    this._evaluator.setOptions({ date1904: !!this.wb.date1904, scriptCache: this.wb.scriptCache ?? undefined })
    this._evaluator.setSheets(sheetsOf(this.wb))
    this.history.clear()
    this.editing = null
    this.dataRevision++
    this.scriptInputRevision++
    this.styleRevision++
    this.layoutRevision++
    this.conditionalRevision++
    this.revision++
  }

  /**
   * Merges evaluated scriptCache results into the workbook and resets the
   * evaluator so script cells, 2D dynamic-array spills, and dependent formulas
   * update immediately without creating an undo step or re-triggering script
   * input invalidation.
   */
  applyScriptCache(
    cache: Record<string, ScriptResult | undefined> | null | undefined,
    options?: { replace?: boolean; markDirty?: boolean },
  ): boolean {
    const prev = this.wb.scriptCache ?? {}
    const next: Record<string, ScriptResult> = options?.replace ? {} : {}
    if (!options?.replace) {
      for (const [k, v] of Object.entries(prev)) {
        if (v) next[k] = structuredClone(v)
      }
    }
    if (cache) {
      for (const [k, v] of Object.entries(cache)) {
        if (v) next[k] = structuredClone(v)
      }
    }
    const prevKeys = Object.keys(prev).filter(k => !!prev[k]).sort()
    const nextKeys = Object.keys(next).sort()
    const changed =
      prevKeys.length !== nextKeys.length ||
      nextKeys.some((k, i) => k !== prevKeys[i] || JSON.stringify(prev[k]) !== JSON.stringify(next[k]))

    this.wb.scriptCache = nextKeys.length ? next : undefined
    this._evaluator.setOptions({ date1904: !!this.wb.date1904, scriptCache: this.wb.scriptCache ?? undefined })
    this._evaluator.reset()
    this.dataRevision++
    this.revision++
    if (changed && (options?.markDirty ?? true)) {
      this.onchange()
    }
    return changed
  }

  get sheets(): Sheet[] { this.revision; return sheetsOf(this.wb) }
  get sheetIndex(): number { return this.activeSheet }
  get sheet(): Sheet { return this.sheets[this.activeSheet] }
  get rtl(): boolean { this.layoutRevision; return !!sheetsOf(this.wb)[this.activeSheet]?.rtl }
  get range(): Range { return selectionRange(this.selection) }
  get canUndo() { this.revision; return this.history.canUndo }
  get canRedo() { this.revision; return this.history.canRedo }

  get evaluator(): Evaluator {
    this.dataRevision
    return this._evaluator
  }

  used = $derived.by(() => {
    this.dataRevision
    const sheetIdx = this.activeSheet
    const sheet = sheetsOf(this.wb)[sheetIdx]
    if (!sheet) return { rows: 0, cols: 0 }
    return this._evaluator.usedExtent(sheetIdx)
  })

  compiledConditionals = $derived.by(() => {
    this.conditionalRevision
    const sheet = sheetsOf(this.wb)[this.activeSheet]
    return compileConditionals(sheet?.conditional)
  })

  hiddenRows = $derived.by(() => {
    this.dataRevision
    this.styleRevision
    const filter = this.filters[this.activeSheet]
    if (!filter) return new Set<number>()
    return filteredRows(filter.range, filter.columns, cell => this.display(cell))
  })

  raw(cell: Cell, sheet = this.activeSheet): string {
    this.dataRevision
    return sheetsOf(this.wb)[sheet]?.cells?.[cellRef(cell)] ?? ''
  }

  value(cell: Cell, sheet = this.activeSheet): Value {
    this.dataRevision
    const s = sheetsOf(this.wb)[sheet]
    if (!s) return EMPTY
    if (!s.cells?.[cellRef(cell)] && !this._evaluator.hasSpillCandidates(sheet)) return EMPTY
    return this._evaluator.value(sheet, cell)
  }

  style(cell: Cell, precomputed?: Value): Style | undefined {
    this.styleRevision
    const sheet = sheetsOf(this.wb)[this.activeSheet]
    if (!sheet) return undefined
    const ref = cellRef(cell)
    const rules = this.compiledConditionals
    if (!rules.length) return sheet.styles?.[ref]
    return effectiveStyle(sheet, cell, ref, precomputed ?? this.value(cell), rules)
  }

  display(cell: Cell, sheet = this.activeSheet): string {
    this.dataRevision
    this.styleRevision
    const s = sheetsOf(this.wb)[sheet]
    if (!s) return ''
    const ref = cellRef(cell)
    if (!s.cells?.[ref] && !this._evaluator.hasSpillCandidates(sheet)) return ''
    const v = this._evaluator.value(sheet, cell)
    if (v.kind === 'empty') return ''
    return formatValue(v, s.styles?.[ref])
  }

  // ------------------------------------------------------------ changes

  private syncAfterPatch(patch: Patch, forward: boolean) {
    this.activeSheet = this.wb.active
    if (patch.kind === 'workbook') {
      const prevSheets = sheetsOf(forward ? patch.before : patch.after)
      const nextSheets = sheetsOf(this.wb)
      this.filters = remapSheetFilters(prevSheets, nextSheets, this.filters)
      this._evaluator.setOptions({ date1904: !!this.wb.date1904, scriptCache: this.wb.scriptCache ?? undefined })
      this._evaluator.setSheets(nextSheets)
      this.dataRevision++
      this.scriptInputRevision++
      this.styleRevision++
      this.layoutRevision++
      this.conditionalRevision++
      return
    }
    if (patch.kind === 'cells') {
      if (patch.cells.length > 0) {
        const changes: { cell: Cell; before: string; after: string }[] = []
        for (const c of patch.cells) {
          const cell = parseCell(c.ref)
          if (cell) changes.push({ cell, before: forward ? c.before : c.after, after: forward ? c.after : c.before })
        }
        this._evaluator.invalidateCells(patch.sheet, changes)
        this.dataRevision++
        this.scriptInputRevision++
      }
      if (patch.styles.length > 0) this.styleRevision++
      return
    }
    if (patch.kind === 'meta') {
      let layoutChanged = false
      let condChanged = false
      for (const c of patch.changes) {
        if (c.key === 'cols' || c.key === 'rows' || c.key === 'freeze' || c.key === 'rtl') layoutChanged = true
        if (c.key === 'conditional') condChanged = true
      }
      if (layoutChanged) this.layoutRevision++
      if (condChanged) this.conditionalRevision++
    }
  }

  commit(patch: Patch | null, wb?: Workbook) {
    if (!patch) return false
    if (wb) this.wb = wb
    this.syncAfterPatch(patch, true)
    this.history.push(patch)
    this.revision++
    this.onchange()
    return true
  }

  /** Runs a whole-workbook change (structure, rules, sheets) as one undo step. */
  change(fn: (wb: Workbook) => boolean | void) {
    if (this.locked) return false
    const result = structural(this.wb, fn)
    return result ? this.commit(result.patch, result.wb) : false
  }

  /** Updates a single sheet metadata field without cloning the entire workbook. */
  changeMeta<K extends SheetMetaKey>(key: K, update: (current: Sheet[K]) => Sheet[K], sheet = this.sheetIndex) {
    if (this.locked) return false
    return this.commit(updateMeta(this.wb, sheet, key, update))
  }

  undo() {
    if (this.locked) return
    const patch = this.history.undo()
    if (!patch) return
    this.wb = applyPatch(this.wb, patch, false)
    this.afterHistory(patch, false)
  }

  redo() {
    if (this.locked) return
    const patch = this.history.redo()
    if (!patch) return
    this.wb = applyPatch(this.wb, patch, true)
    this.afterHistory(patch, true)
  }

  private afterHistory(patch: Patch, forward: boolean) {
    if ((patch.kind === 'cells' || patch.kind === 'meta') && patch.sheet !== this.wb.active && patch.sheet < sheetsOf(this.wb).length) {
      this.wb.active = patch.sheet
    }
    this.wb.active = Math.min(this.wb.active, sheetsOf(this.wb).length - 1)
    this.syncAfterPatch(patch, forward)
    this.revision++
    this.onchange()
  }

  // ------------------------------------------------------------- editing

  startEdit(value: string | null, mode: 'enter' | 'edit' = 'edit') {
    if (this.locked) return
    const cell = this.selection.active
    this.editing = { value: value ?? this.raw(cell), mode, cell: { ...cell }, sheet: this.sheetIndex }
  }

  cancelEdit() {
    this.editing = null
  }

  /** Writes the edit. With all = true (Cmd+Enter) it fills the whole selection. Returns false when validation refused it. */
  commitEdit(all = false): boolean {
    const edit = this.editing
    if (!edit) return true
    const input = edit.value
    if (isFormula(input)) {
      try { parseFormula(input.slice(1)) } catch {
        // Keep a broken formula as typed; it shows #ERROR! like in other spreadsheets.
      }
    }
    const rule = validationFor(this.sheets[edit.sheet], edit.cell)
    const problem = validateInput(rule, input)
    if (problem) {
      this.notice = problem
      return false
    }
    this.notice = ''
    this.editing = null
    if (all) return this.commit(fillSelection(this.wb, edit.sheet, this.range, edit.cell, input)) || true
    this.commit(setCells(this.wb, edit.sheet, [[cellRef(edit.cell), input]]))
    return true
  }

  setInput(cell: Cell, input: string) {
    if (this.locked) return
    const problem = validateInput(validationFor(this.sheet, cell), input)
    if (problem) {
      this.notice = problem
      return
    }
    this.commit(setCells(this.wb, this.sheetIndex, [[cellRef(cell), input]]))
  }

  clear() {
    if (this.locked) return
    const r = clampRange(this.sheet, this.range, 0, this.used)
    const entries: [string, string][] = []
    for (const ref of Object.keys(this.sheet.cells ?? {})) {
      const cell = parseCell(ref)
      if (cell && cell.row >= r.start.row && cell.row <= r.end.row && cell.col >= r.start.col && cell.col <= r.end.col) entries.push([ref, ''])
    }
    this.commit(setCells(this.wb, this.sheetIndex, entries))
  }

  fill(direction: 'down' | 'right') {
    if (this.locked) return
    this.commit(fill(this.wb, this.sheetIndex, this.range, direction))
  }

  // ----------------------------------------------------------- clipboard

  copy(): string {
    this.clip = copyRange(this.sheet, this.range, cell => this.display(cell))
    this.clipText = this.clip.text.map(row => row.join('\t')).join('\n')
    return this.clipText
  }

  cut(): string {
    const text = this.copy()
    this.clear()
    return text
  }

  paste(rows: string[][], text: string) {
    if (this.locked) return
    const clip = this.clip && text.replace(/\r\n?/g, '\n').replace(/\n$/, '') === this.clipText ? this.clip : null
    const patch = paste(this.wb, this.sheetIndex, this.range, rows, clip)
    if (!this.commit(patch)) return
    const height = rows.length
    const width = Math.max(...rows.map(r => r.length))
    const start = this.range.start
    const end = this.range.end
    if (end.row - start.row + 1 < height || end.col - start.col + 1 < width) {
      this.selection = { anchor: start, active: { row: Math.min(MAX_ROWS - 1, start.row + height - 1), col: Math.min(MAX_COLUMNS - 1, start.col + width - 1) } }
    }
  }

  // ---------------------------------------------------------- formatting

  format(update: (style: Style, cell: Cell, range: Range) => Style) {
    if (this.locked) return
    this.commit(updateStyles(this.wb, this.sheetIndex, [this.range], update))
  }

  toggle(key: 'bold' | 'italic' | 'underline' | 'wrap') {
    const current = !!this.sheet.styles?.[cellRef(this.selection.active)]?.[key]
    this.format(style => ({ ...style, [key]: !current || undefined }))
  }

  // ------------------------------------------------------------ structure

  insert(axis: 'row' | 'col', after: boolean) {
    const r = this.range
    const at = axis === 'row' ? (after ? r.end.row + 1 : r.start.row) : (after ? r.end.col + 1 : r.start.col)
    const count = axis === 'row' ? r.end.row - r.start.row + 1 : r.end.col - r.start.col + 1
    if (count > 1000) {
      this.notice = 'Insert at most 1000 rows or columns at a time'
      return
    }
    const sheet = this.sheetIndex
    if (this.change(wb => shiftCells(wb, sheet, axis, at, count)) && !after) {
      this.selection = { anchor: { ...r.start }, active: { ...r.end } }
    }
  }

  remove(axis: 'row' | 'col') {
    const r = clampRange(this.sheet, this.range, 0, this.used)
    const at = axis === 'row' ? r.start.row : r.start.col
    const count = axis === 'row' ? r.end.row - r.start.row + 1 : r.end.col - r.start.col + 1
    const sheet = this.sheetIndex
    this.change(wb => shiftCells(wb, sheet, axis, at, -count))
    this.selection = { anchor: { ...r.start }, active: { ...r.start } }
  }

  resize(axis: 'row' | 'col', index: number, size: number) {
    const limit = axis === 'row' ? MAX_ROW_HEIGHT : MAX_COL_WIDTH
    const value = Math.round(Math.min(limit, Math.max(MIN_SIZE, size)))
    const fallback = axis === 'row' ? DEFAULT_ROW_HEIGHT : DEFAULT_COL_WIDTH
    const key = axis === 'row' ? rowKey(index) : columnKey(index)
    this.changeMeta(axis === 'row' ? 'rows' : 'cols', current => {
      const sizes = { ...(current ?? {}) }
      if (value === fallback) delete sizes[key]
      else sizes[key] = value
      return sizes
    })
  }

  freeze(rows: number, cols: number) {
    this.changeMeta('freeze', () => ({ rows: Math.max(0, Math.min(rows, 100)), cols: Math.max(0, Math.min(cols, 50)) }))
  }

  sort(ascending: boolean) {
    const filter = this.filters[this.sheetIndex]
    let range = clampRange(this.sheet, this.range, 0, this.used)
    let header = false
    // A single cell sorts the data block it sits in: the used rows, keeping the first row as a header when a filter is on.
    if (range.start.row === range.end.row && range.start.col === range.end.col) {
      range = filter?.range ?? { start: { row: 0, col: 0 }, end: { row: Math.max(0, this.used.rows - 1), col: Math.max(0, this.used.cols - 1) } }
      header = !!filter || this.looksLikeHeader(range)
    }
    const column = this.selection.active.col
    const sheet = this.sheetIndex
    const evaluator = this.evaluator
    this.change(wb => sortRange(wb, sheet, range, column, ascending, cell => evaluator.value(sheet, cell), header))
  }

  private looksLikeHeader(range: Range): boolean {
    let text = 0
    let numbers = 0
    for (let col = range.start.col; col <= range.end.col; col++) {
      const top = this.value({ row: range.start.row, col })
      const below = this.value({ row: range.start.row + 1, col })
      if (top.kind === 'text') text++
      if (below.kind === 'number') numbers++
    }
    return text > 0 && numbers > 0
  }

  toggleFilter() {
    const index = this.sheetIndex
    if (this.filters[index]) {
      this.filters = { ...this.filters, [index]: undefined }
      return
    }
    let range = clampRange(this.sheet, this.range, 0, this.used)
    if (range.start.row === range.end.row) {
      range = { start: { row: range.start.row, col: 0 }, end: { row: Math.max(range.start.row + 1, this.used.rows - 1), col: Math.max(0, this.used.cols - 1) } }
    }
    this.filters = { ...this.filters, [index]: { range: normalizeRange(range.start, range.end), columns: [] } }
  }

  setColumnFilter(column: ColumnFilter | null, col: number) {
    const index = this.sheetIndex
    const filter = this.filters[index]
    if (!filter) return
    const columns = filter.columns.filter(c => c.col !== col)
    if (column) columns.push(column)
    this.filters = { ...this.filters, [index]: { ...filter, columns } }
  }

  // --------------------------------------------------------------- sheets

  selectSheet(index: number) {
    // While locked (an AI run holds the workbook), switching tabs saves nothing.
    if (this.locked) return this.showSheet(index)
    if (index === this.wb.active || index < 0 || index >= this.sheets.length) return
    if (this.editing && !this.commitEdit()) return
    this.wb.active = index
    this.activeSheet = index
    this.selection = at({ row: 0, col: 0 })
    this.revision++
    // The active sheet is saved with the workbook, but switching is not an undo step.
    this.onchange()
  }

  /**
   * Shows a sheet, and optionally selects a range on it, without saving the
   * switch: used to follow an AI run's writes while it holds the workbook.
   */
  showSheet(index: number, range?: Range) {
    if (index < 0 || index >= this.sheets.length) return
    if (index !== this.wb.active) {
      this.editing = null
      this.wb.active = index
      this.activeSheet = index
      this.selection = at({ row: 0, col: 0 })
      this.revision++
    }
    if (range) this.selection = { anchor: { ...range.start }, active: { ...range.end } }
  }

  addSheet() {
    let index = -1
    if (this.change(wb => { index = addSheet(wb, undefined, this.rtl) })) {
      this.selection = at({ row: 0, col: 0 })
      return index
    }
    return -1
  }

  renameSheet(index: number, name: string): string | null {
    const trimmed = name.trim()
    if (trimmed === this.sheets[index]?.name) return null
    const problem = sheetNameError(this.wb, trimmed, index)
    if (problem) return problem
    this.change(wb => renameSheet(wb, index, trimmed))
    return null
  }

  deleteSheet(index: number) {
    if (this.sheets.length <= 1) return
    this.change(wb => deleteSheet(wb, index))
    this.selection = at({ row: 0, col: 0 })
  }

  moveSheet(from: number, to: number) {
    this.change(wb => moveSheet(wb, from, to))
  }

  setRTL(rtl: boolean) {
    this.changeMeta('rtl', () => rtl)
  }

  merge(...patches: (Patch | null)[]) {
    return merge(this.sheetIndex, ...patches)
  }

  /**
   * What plugins read and change of the open workbook. A write is one undo
   * step, saved like any other edit, and refused while the workbook is
   * locked (an AI run holds it, a conflict is open, it is still loading).
   */
  bridge(documentId: () => string, maxCells = 20000): SheetsBridge {
    const ctl = this
    const describe = (sheet: Sheet, index: number): PluginSheet => {
      const used = bounds(sheet)
      return { index, name: sheet.name, rows: used.rows, cols: used.cols, rtl: !!sheet.rtl }
    }
    /** A sheet by index or name; the sheet in view without one. */
    const pick = (ref: number | string | undefined) => {
      if (ref === undefined) return ctl.sheetIndex
      if (typeof ref === 'number') return Number.isInteger(ref) && ref >= 0 && ref < ctl.sheets.length ? ref : -1
      return ctl.sheets.findIndex(sheet => sheet.name.toLowerCase() === String(ref).toLowerCase())
    }
    return {
      get documentId() { return documentId() },
      getWorkbookSummary: () => ({ active: ctl.sheetIndex, sheets: ctl.sheets.map(describe) }),
      getActiveSheet: () => ctl.sheet ? describe(ctl.sheet, ctl.sheetIndex) : null,
      getSelectionRange: () => ctl.sheet
        ? { sheet: ctl.sheetIndex, range: rangeRef(ctl.range), active: cellRef(ctl.selection.active) } : null,
      readRange(ref, options) {
        const sheet = pick(options?.sheet)
        const range = typeof ref === 'string' ? parseRange(ref) : null
        if (sheet < 0 || !range) return []
        // Whole rows and columns stop at the used area.
        const area = clampRange(ctl.sheets[sheet], range)
        const rows: string[][] = []
        const columns = area.end.col - area.start.col + 1
        if (columns <= 0 || area.end.row < area.start.row) return []
        for (let row = area.start.row; row <= area.end.row && (rows.length + 1) * columns <= maxCells; row++) {
          const line: string[] = []
          for (let col = area.start.col; col <= area.end.col; col++) {
            line.push(options?.values === 'raw' ? ctl.raw({ row, col }, sheet) : ctl.display({ row, col }, sheet))
          }
          rows.push(line)
        }
        return rows
      },
      setCellValues(start, rows, options) {
        const sheet = pick(options?.sheet)
        const origin = typeof start === 'string' ? parseCell(start.trim()) : null
        if (ctl.locked || sheet < 0 || !origin || !Array.isArray(rows)) return false
        const entries: [string, string][] = []
        for (const [r, line] of rows.entries()) {
          if (!Array.isArray(line)) return false
          for (const [c, value] of line.entries()) {
            const cell = { row: origin.row + r, col: origin.col + c }
            if (cell.row >= MAX_ROWS || cell.col >= MAX_COLUMNS || entries.length >= maxCells) return false
            const input = value === null || value === undefined ? '' : typeof value === 'boolean' ? (value ? 'TRUE' : 'FALSE') : String(value)
            entries.push([cellRef(cell), input])
          }
        }
        if (!entries.length) return false
        ctl.commit(setCells(ctl.wb, sheet, entries))
        return true
      },
    }
  }
}
