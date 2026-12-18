// The spreadsheet formula engine. It mirrors internal/spreadsheets
// (formula.go, value.go, evaluate.go, functions.go) so the grid recalculates
// instantly and agrees with the values AI tools and exports see. Both engines
// run internal/spreadsheets/testdata/formulas.json.
import { sparklineKind, sparklineScale, type Sparkline } from './sparkline'
import {
  MAX_COLUMNS, MAX_ROWS, cellRef, columnIndex, columnName, normalizeRange, parseRef, quoteSheet,
  type Cell, type Range,
} from './refs'

export const ERR = {
  div0: '#DIV/0!', na: '#N/A', name: '#NAME?', ref: '#REF!', value: '#VALUE!', num: '#NUM!', cycle: '#CYCLE!', parse: '#ERROR!',
} as const
const errorValues: string[] = Object.values(ERR)

export function isErrorValue(text: string): boolean {
  return errorValues.includes(text.trim().toUpperCase())
}

export type Value =
  | { kind: 'empty' }
  | { kind: 'number'; num: number }
  | { kind: 'text'; text: string; sparkline?: Sparkline }
  | { kind: 'bool'; bool: boolean }
  | { kind: 'error'; text: string }

export const EMPTY: Value = { kind: 'empty' }
export const num = (n: number): Value => ({ kind: 'number', num: n })
export const text = (s: string): Value => ({ kind: 'text', text: s })
export const bool = (b: boolean): Value => ({ kind: 'bool', bool: b })
export const error = (e: string): Value => ({ kind: 'error', text: e })

function numberResult(n: number): Value {
  return Number.isFinite(n) ? num(n) : error(ERR.num)
}

/** Rounds to 15 significant digits, the precision spreadsheets show. */
export function round15(n: number): number {
  if (n === 0 || !Number.isFinite(n)) return n
  if (Math.trunc(n) === n && Math.abs(n) < 1e15) return n
  const rounded = Number(n.toPrecision(15))
  return Number.isFinite(rounded) ? rounded : n
}

/** A number as text: 15 significant digits, exponent form beyond 1e21 and below 1e-6. */
export function numberText(n: number): string {
  const value = round15(n)
  if (value === 0) return '0'
  return String(value)
}

/** How a value shows without a number format. */
export function valueText(v: Value): string {
  switch (v.kind) {
    case 'number': return numberText(v.num)
    case 'text': case 'error': return v.text
    case 'bool': return v.bool ? 'TRUE' : 'FALSE'
  }
  return ''
}

const numberInput = /^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?%?$/
const groupedInput = /^[+-]?\d{1,3}(,\d{3})+(\.\d*)?%?$/
const isoDate = /^(\d{4})-(\d{2})-(\d{2})$/
const DAY = 86400000
const EPOCH = Date.UTC(1899, 11, 30)

export function dateSerial(year: number, month: number, day: number): number | null {
  const time = Date.UTC(year, month - 1, day)
  const date = new Date(time)
  if (year < 1900 || date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return null
  return Math.round((time - EPOCH) / DAY)
}

export function serialDate(serial: number): string {
  return new Date(EPOCH + Math.floor(serial) * DAY).toISOString().slice(0, 10)
}

/** Typed numeric text: digits, grouping, exponent, percent, or an ISO date serial. */
export function parseNumber(input: string): number | null {
  const value = input.trim()
  if (!value) return null
  const date = isoDate.exec(value)
  if (date) return dateSerial(Number(date[1]), Number(date[2]), Number(date[3]))
  if (!numberInput.test(value) && !groupedInput.test(value)) return null
  const percent = value.endsWith('%')
  const n = Number(value.replace('%', '').replaceAll(',', ''))
  if (!Number.isFinite(n)) return null
  return percent ? round15(n / 100) : n
}

export const isFormula = (raw: string) => raw.length > 1 && raw[0] === '='

/** Reads raw cell input that is not a formula. */
export function parseInput(raw: string): Value {
  if (raw === '') return EMPTY
  if (raw.startsWith("'")) return text(raw.slice(1))
  const upper = raw.trim().toUpperCase()
  if (upper === 'TRUE') return bool(true)
  if (upper === 'FALSE') return bool(false)
  if (isErrorValue(raw)) return error(upper)
  const n = parseNumber(raw)
  return n === null ? text(raw) : num(n)
}

function toNumber(v: Value): number | Value {
  switch (v.kind) {
    case 'empty': return 0
    case 'number': return v.num
    case 'bool': return v.bool ? 1 : 0
    case 'text': {
      const n = parseNumber(v.text)
      return n === null ? error(ERR.value) : n
    }
  }
  return v
}

function toBool(v: Value): boolean | Value {
  switch (v.kind) {
    case 'empty': return false
    case 'number': return v.num !== 0
    case 'bool': return v.bool
    case 'text': {
      const upper = v.text.toUpperCase()
      if (upper === 'TRUE') return true
      if (upper === 'FALSE') return false
      return error(ERR.value)
    }
  }
  return v
}

const typeRank = (v: Value) => v.kind === 'number' ? 0 : v.kind === 'text' ? 1 : v.kind === 'bool' ? 2 : 3
const sign = (a: number, b: number) => a < b ? -1 : a > b ? 1 : 0

function emptyAs(other: Value): Value {
  return other.kind === 'text' ? text('') : other.kind === 'bool' ? bool(false) : num(0)
}

/** Orders two non-error scalars; text ignores case, empty takes the other's kind. */
export function compareValues(a: Value, b: Value): number {
  if (a.kind === 'empty') a = emptyAs(b)
  if (b.kind === 'empty') b = emptyAs(a)
  const ra = typeRank(a)
  const rb = typeRank(b)
  if (ra !== rb) return sign(ra, rb)
  if (a.kind === 'number' && b.kind === 'number') {
    if (a.num === b.num) return 0
    return sign(round15(a.num), round15(b.num))
  }
  if (a.kind === 'text' && b.kind === 'text') return compareText(a.text.toLowerCase(), b.text.toLowerCase())
  if (a.kind === 'bool' && b.kind === 'bool') return sign(Number(a.bool), Number(b.bool))
  return 0
}

/** Compares by code point, like Go's byte-wise comparison of UTF-8. */
function compareText(a: string, b: string): number {
  if (a === b) return 0
  let i = 0
  let j = 0
  while (i < a.length && j < b.length) {
    const ca = a.codePointAt(i)!
    const cb = b.codePointAt(j)!
    if (ca !== cb) return ca < cb ? -1 : 1
    i += ca > 0xffff ? 2 : 1
    j += cb > 0xffff ? 2 : 1
  }
  return i < a.length ? 1 : j < b.length ? -1 : 0
}

// ---------------------------------------------------------------- tokenizer

type TokenKind = 'number' | 'string' | 'error' | 'ident' | 'sheet' | 'op' | 'lparen' | 'rparen' | 'comma' | 'colon' | 'end'
export interface Token { kind: TokenKind; text: string; start: number; end: number }

const identStart = (c: string) => /[A-Za-z_$]/.test(c)
const identPart = (c: string) => /[A-Za-z0-9_.$]/.test(c)
const isDigit = (c: string | undefined) => c !== undefined && c >= '0' && c <= '9'

export function tokenize(src: string): Token[] {
  const tokens: Token[] = []
  const push = (kind: TokenKind, value: string, start: number, end: number) => tokens.push({ kind, text: value, start, end })
  let i = 0
  while (i < src.length) {
    const c = src[i]
    if (c === ' ' || c === '\t' || c === '\n' || c === '\r') { i++; continue }
    if (isDigit(c) || (c === '.' && isDigit(src[i + 1]))) {
      let j = i
      while (j < src.length && (isDigit(src[j]) || src[j] === '.')) j++
      if (src[j] === 'e' || src[j] === 'E') {
        let k = j + 1
        if (src[k] === '+' || src[k] === '-') k++
        if (isDigit(src[k])) {
          while (isDigit(src[k])) k++
          j = k
        }
      }
      push('number', src.slice(i, j), i, j)
      i = j
      continue
    }
    if (c === '"') {
      let value = ''
      let j = i + 1
      for (;;) {
        if (j >= src.length) throw new Error('unterminated text')
        if (src[j] === '"') {
          if (src[j + 1] === '"') { value += '"'; j += 2; continue }
          j++
          break
        }
        value += src[j++]
      }
      push('string', value, i, j)
      i = j
      continue
    }
    if (c === "'") {
      let name = ''
      let j = i + 1
      for (;;) {
        if (j >= src.length) throw new Error('unterminated sheet name')
        if (src[j] === "'") {
          if (src[j + 1] === "'") { name += "'"; j += 2; continue }
          j++
          break
        }
        name += src[j++]
      }
      if (src[j] !== '!') throw new Error('expected ! after sheet name')
      push('sheet', name, i, j + 1)
      i = j + 1
      continue
    }
    if (c === '#') {
      const match = errorValues.find(item => src.slice(i, i + item.length).toUpperCase() === item)
      if (!match) throw new Error('unknown error value')
      push('error', match, i, i + match.length)
      i += match.length
      continue
    }
    if (identStart(c)) {
      let j = i
      while (j < src.length && identPart(src[j])) j++
      if (src[j] === '!') {
        push('sheet', src.slice(i, j), i, j + 1)
        i = j + 1
        continue
      }
      push('ident', src.slice(i, j), i, j)
      i = j
      continue
    }
    if (c === '(') { push('lparen', c, i, i + 1); i++; continue }
    if (c === ')') { push('rparen', c, i, i + 1); i++; continue }
    if (c === ',' || c === ';') { push('comma', ',', i, i + 1); i++; continue }
    if (c === ':') { push('colon', c, i, i + 1); i++; continue }
    if (c === '<' || c === '>') {
      const next = src[i + 1]
      if (next === '=' || (c === '<' && next === '>')) { push('op', c + next, i, i + 2); i += 2 }
      else { push('op', c, i, i + 1); i++ }
      continue
    }
    if ('+-*/^&=%'.includes(c)) { push('op', c, i, i + 1); i++; continue }
    if (c.charCodeAt(0) >= 0x80) {
      // Thaana or other letters in an unquoted sheet name.
      let j = i
      while (j < src.length && (src.charCodeAt(j) >= 0x80 || identPart(src[j]))) j++
      if (src[j] === '!') {
        push('sheet', src.slice(i, j), i, j + 1)
        i = j + 1
        continue
      }
    }
    throw new Error('unexpected character ' + c)
  }
  push('end', '', src.length, src.length)
  return tokens
}

// ------------------------------------------------------------------- parser

export type Node =
  | { type: 'num'; value: number }
  | { type: 'text'; value: string }
  | { type: 'bool'; value: boolean }
  | { type: 'err'; value: string }
  | { type: 'empty' }
  | { type: 'ref'; sheet: string | null; cell: Cell }
  | { type: 'range'; sheet: string | null; range: Range; whole: boolean }
  | { type: 'unary'; op: string; x: Node }
  | { type: 'binary'; op: string; l: Node; r: Node }
  | { type: 'percent'; x: Node }
  | { type: 'call'; name: string; args: Node[] }

const isRowNumber = (value: string) => {
  const n = Number(value.replaceAll('$', ''))
  return Number.isInteger(n) && n >= 1 && n <= MAX_ROWS
}

// Recursion bounds for untrusted workbooks, as in the Go engine.
/** Formula cells that may be waiting on one another; past it a reference is #REF!. */
export const MAX_EVAL_DEPTH = 512
/** Syntax tree nodes being evaluated at once, such as one very long chain of operators. */
const MAX_NODE_DEPTH = 8192
/** Nested parentheses, calls and sign prefixes. */
export const MAX_PARSE_DEPTH = 128

class Parser {
  pos = 0
  private depth = 0
  constructor(private tokens: Token[]) {}

  /** Parses one level deeper. */
  private nest(parse: () => Node): Node {
    if (this.depth >= MAX_PARSE_DEPTH) throw new Error('the formula is nested too deeply')
    this.depth++
    const node = parse()
    this.depth--
    return node
  }

  peek() { return this.tokens[this.pos] }
  next() {
    const t = this.tokens[this.pos]
    if (t.kind !== 'end') this.pos++
    return t
  }

  private isOp(ops: string[]) {
    const t = this.peek()
    return t.kind === 'op' && ops.includes(t.text) ? t.text : null
  }

  private binary(next: () => Node, ops: string[]): Node {
    let left = next()
    for (let op = this.isOp(ops); op; op = this.isOp(ops)) {
      this.next()
      left = { type: 'binary', op, l: left, r: next() }
    }
    return left
  }

  comparison = (): Node => this.binary(this.concat, ['=', '<>', '<', '>', '<=', '>='])
  concat = (): Node => this.binary(this.additive, ['&'])
  additive = (): Node => this.binary(this.term, ['+', '-'])
  term = (): Node => this.binary(this.power, ['*', '/'])
  power = (): Node => this.binary(this.unary, ['^'])

  unary = (): Node => {
    const op = this.isOp(['+', '-'])
    if (op) {
      this.next()
      return { type: 'unary', op, x: this.nest(this.unary) }
    }
    let x = this.primary()
    while (this.isOp(['%'])) {
      this.next()
      x = { type: 'percent', x }
    }
    return x
  }

  private primary(): Node {
    const t = this.next()
    switch (t.kind) {
      case 'number':
        if (this.peek().kind === 'colon' && isRowNumber(t.text)) return this.rowRange(null, t.text)
        if (!Number.isFinite(Number(t.text))) throw new Error('invalid number')
        return { type: 'num', value: Number(t.text) }
      case 'string': return { type: 'text', value: t.text }
      case 'error': return { type: 'err', value: t.text }
      case 'lparen': {
        const inner = this.nest(this.comparison)
        if (this.next().kind !== 'rparen') throw new Error('expected )')
        return inner
      }
      case 'sheet': return this.reference(t.text)
      case 'ident': {
        if (this.peek().kind === 'lparen') {
          this.next()
          return this.call(t.text)
        }
        const upper = t.text.toUpperCase()
        if (upper === 'TRUE' || upper === 'FALSE') return { type: 'bool', value: upper === 'TRUE' }
        this.pos--
        return this.reference(null)
      }
    }
    throw new Error('unexpected ' + t.text)
  }

  private rowRange(sheet: string | null, first: string): Node {
    this.next()
    const second = this.next()
    if (second.kind !== 'number' || !isRowNumber(second.text)) throw new Error('invalid row range')
    const a = Number(first.replaceAll('$', ''))
    const b = Number(second.text.replaceAll('$', ''))
    return { type: 'range', sheet, whole: true, range: normalizeRange({ row: a - 1, col: 0 }, { row: b - 1, col: MAX_COLUMNS - 1 }) }
  }

  private reference(sheet: string | null): Node {
    const t = this.next()
    if (t.kind === 'number' && sheet !== null && this.peek().kind === 'colon' && isRowNumber(t.text)) return this.rowRange(sheet, t.text)
    if (t.kind !== 'ident') throw new Error('expected a reference')
    const start = parseRef(t.text)
    if (!start) {
      const column = columnIndex(t.text.replace(/^\$/, ''))
      if (column >= 0 && this.peek().kind === 'colon') {
        this.next()
        const end = this.next()
        const other = columnIndex(end.text.replace(/^\$/, ''))
        if (end.kind !== 'ident' || other < 0) throw new Error('invalid column range')
        return { type: 'range', sheet, whole: true, range: normalizeRange({ row: 0, col: column }, { row: MAX_ROWS - 1, col: other }) }
      }
      if (sheet !== null) throw new Error('invalid reference')
      return { type: 'err', value: ERR.name }
    }
    if (this.peek().kind !== 'colon') return { type: 'ref', sheet, cell: start.cell }
    this.next()
    const end = this.next()
    const stop = end.kind === 'ident' ? parseRef(end.text) : null
    if (!stop) throw new Error('invalid range')
    return { type: 'range', sheet, whole: false, range: normalizeRange(start.cell, stop.cell) }
  }

  private call(name: string): Node {
    const node: Node = { type: 'call', name: name.toUpperCase(), args: [] }
    if (this.peek().kind === 'rparen') {
      this.next()
      return node
    }
    for (;;) {
      const kind = this.peek().kind
      node.args.push(kind === 'comma' || kind === 'rparen' ? { type: 'empty' } : this.nest(this.comparison))
      const t = this.next()
      if (t.kind === 'comma') continue
      if (t.kind === 'rparen') return node
      throw new Error('expected , or ) in ' + node.name)
    }
  }
}

/** Parses formula text without its leading "=". Throws on a syntax error. */
export function parseFormula(src: string): Node {
  const parser = new Parser(tokenize(src))
  const root = parser.comparison()
  if (parser.peek().kind !== 'end') throw new Error('unexpected ' + parser.peek().text)
  return root
}

// ---------------------------------------------------------------- evaluator

/** What the evaluator needs from a workbook. */
export interface SheetSource { name: string; cells: Record<string, string | undefined> | null | undefined }

type Operand = { range: false; value: Value } | { range: true; ref: RangeRef }
interface RangeRef { sheet: number; r: Range; empty: boolean }
interface SheetIndex { cells: Cell[]; rows: number; cols: number }

const scalar = (value: Value): Operand => ({ range: false, value })
const fail = (code: string): Operand => scalar(error(code))
const SHEET_STRIDE = 2 ** 35
const key = (sheet: number, cell: Cell) => sheet * SHEET_STRIDE + cell.row * MAX_COLUMNS + cell.col
function decodeKey(id: number): { sheet: number; row: number; col: number } {
  const sheet = Math.floor(id / SHEET_STRIDE)
  const rem = id - sheet * SHEET_STRIDE
  const col = rem % MAX_COLUMNS
  const row = (rem - col) / MAX_COLUMNS
  return { sheet, row, col }
}
const refRows = (r: RangeRef) => r.empty ? 0 : r.r.end.row - r.r.start.row + 1
const refCols = (r: RangeRef) => r.empty ? 0 : r.r.end.col - r.r.start.col + 1
const contains = (r: Range, c: Cell) => c.row >= r.start.row && c.row <= r.end.row && c.col >= r.start.col && c.col <= r.end.col

function lowerBoundRow(cells: Cell[], row: number): number {
  let lo = 0
  let hi = cells.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (cells[mid].row < row) lo = mid + 1
    else hi = mid
  }
  return lo
}

function lowerBoundCell(cells: Cell[], cell: Cell): number {
  let lo = 0
  let hi = cells.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    const cur = cells[mid]
    if (cur.row < cell.row || (cur.row === cell.row && cur.col < cell.col)) lo = mid + 1
    else hi = mid
  }
  return lo
}

function scalarLookupKey(v: Value): string | null {
  switch (v.kind) {
    case 'number': {
      const r = round15(v.num)
      return 'n:' + (r === 0 ? 0 : r)
    }
    case 'text': return 't:' + v.text.toLowerCase()
    case 'bool': return v.bool ? 'b:1' : 'b:0'
  }
  return null
}

interface RangeDep { sheet: number; range: Range; owner: number; sig: string }

interface ExactLookupIndex {
  entries: Map<string, number>
  positions: number[]
  posIdx: number
}

/**
 * Computes cell values on demand and caches them. Cells in a dependency
 * cycle evaluate to #CYCLE!, whichever cell is computed first.
 */
export class Evaluator {
  private values = new Map<number, Value>()
  private parsed = new Map<string, Node | Error>()
  private active = new Map<number, number>()
  private stack: number[] = []
  private cycle = new Set<number>()
  private indexes: (SheetIndex | undefined)[] = []
  private sheetByName = new Map<string, number>()
  private exactLookups = new Map<string, ExactLookupIndex>()
  private lookupHits = new Map<string, number>()
  private directDeps = new Map<number, Set<number>>()
  private ownerDirectDeps = new Map<number, Set<number>>()
  private rangeDepsBySheet = new Map<number, Set<RangeDep>>()
  private ownerRangeDeps = new Map<number, Map<string, RangeDep>>()
  private suppressCallerDepDepth = -1
  private depth = 0

  constructor(private sheets: SheetSource[]) {
    this.rebuildSheetMap()
  }

  private rebuildSheetMap() {
    this.sheetByName.clear()
    for (let i = 0; i < this.sheets.length; i++) {
      const lower = this.sheets[i].name.toLowerCase()
      if (!this.sheetByName.has(lower)) this.sheetByName.set(lower, i)
    }
  }

  /** Switches backing sheets while preserving the parsed formula AST cache. */
  setSheets(sheets: SheetSource[]) {
    this.sheets = sheets
    this.rebuildSheetMap()
    this.reset()
  }

  /** Forgets cached values, after cells changed, keeping parsed formula ASTs. */
  reset() {
    this.values.clear()
    this.cycle.clear()
    this.indexes = []
    this.exactLookups.clear()
    this.lookupHits.clear()
    this.directDeps.clear()
    this.ownerDirectDeps.clear()
    this.rangeDepsBySheet.clear()
    this.ownerRangeDeps.clear()
  }

  private addDirectDep(target: number, owner: number) {
    let deps = this.directDeps.get(target)
    if (!deps) {
      deps = new Set()
      this.directDeps.set(target, deps)
    }
    deps.add(owner)
    let owned = this.ownerDirectDeps.get(owner)
    if (!owned) {
      owned = new Set()
      this.ownerDirectDeps.set(owner, owned)
    }
    owned.add(target)
  }

  private addRangeDep(sheet: number, range: Range, owner: number) {
    const sig = `${sheet}:${range.start.row}:${range.start.col}:${range.end.row}:${range.end.col}`
    let owned = this.ownerRangeDeps.get(owner)
    if (owned?.has(sig)) return
    if (!owned) {
      owned = new Map()
      this.ownerRangeDeps.set(owner, owned)
    }
    const dep: RangeDep = { sheet, range, owner, sig }
    owned.set(sig, dep)
    let bySheet = this.rangeDepsBySheet.get(sheet)
    if (!bySheet) {
      bySheet = new Set()
      this.rangeDepsBySheet.set(sheet, bySheet)
    }
    bySheet.add(dep)
  }

  private removeOwnerDeps(owner: number) {
    const ownedDirect = this.ownerDirectDeps.get(owner)
    if (ownedDirect) {
      for (const target of ownedDirect) {
        const set = this.directDeps.get(target)
        if (set) {
          set.delete(owner)
          if (set.size === 0) this.directDeps.delete(target)
        }
      }
      this.ownerDirectDeps.delete(owner)
    }
    const ownedRanges = this.ownerRangeDeps.get(owner)
    if (ownedRanges) {
      for (const dep of ownedRanges.values()) {
        const bySheet = this.rangeDepsBySheet.get(dep.sheet)
        if (bySheet) {
          bySheet.delete(dep)
          if (bySheet.size === 0) this.rangeDepsBySheet.delete(dep.sheet)
        }
      }
      this.ownerRangeDeps.delete(owner)
    }
  }

  /**
   * Incrementally invalidates only the edited cells and their transitive
   * dependents, preserving unaffected cached values and parsed formula ASTs.
   */
  invalidateCells(sheet: number, changes: { cell: Cell; before: string; after: string }[]) {
    if (!changes.length) return
    const index = this.indexes[sheet]
    if (index) {
      let recomputeBounds = false
      for (const { cell, before, after } of changes) {
        const had = !!before
        const has = !!after
        if (!had && has) {
          const pos = lowerBoundCell(index.cells, cell)
          const existing = index.cells[pos]
          if (!existing || existing.row !== cell.row || existing.col !== cell.col) {
            index.cells.splice(pos, 0, cell)
          }
          if (cell.row + 1 > index.rows) index.rows = cell.row + 1
          if (cell.col + 1 > index.cols) index.cols = cell.col + 1
        } else if (had && !has) {
          const pos = lowerBoundCell(index.cells, cell)
          const existing = index.cells[pos]
          if (existing && existing.row === cell.row && existing.col === cell.col) {
            index.cells.splice(pos, 1)
          }
          if (cell.row + 1 === index.rows || cell.col + 1 === index.cols) recomputeBounds = true
        }
      }
      if (recomputeBounds) {
        index.rows = index.cells.length ? index.cells[index.cells.length - 1].row + 1 : 0
        let cols = 0
        for (let i = 0; i < index.cells.length; i++) {
          const c = index.cells[i].col + 1
          if (c > cols) cols = c
        }
        index.cols = cols
      }
    }

    this.exactLookups.clear()
    this.lookupHits.clear()

    const visited = new Set<number>()
    const queue: number[] = []
    const enqueue = (id: number) => {
      if (visited.has(id)) return
      visited.add(id)
      queue.push(id)
    }
    for (const { cell } of changes) enqueue(key(sheet, cell))
    if (this.cycle.size > 0) {
      for (const member of this.cycle) enqueue(member)
      this.cycle.clear()
    }

    for (let head = 0; head < queue.length; head++) {
      const id = queue[head]
      this.values.delete(id)
      this.removeOwnerDeps(id)
      const direct = this.directDeps.get(id)
      if (direct) {
        for (const owner of direct) enqueue(owner)
        this.directDeps.delete(id)
      }
      const pos = decodeKey(id)
      const bySheet = this.rangeDepsBySheet.get(pos.sheet)
      if (bySheet) {
        for (const dep of bySheet) {
          if (contains(dep.range, pos)) enqueue(dep.owner)
        }
      }
    }
  }

  raw(sheet: number, cell: Cell): string {
    return this.sheets[sheet]?.cells?.[cellRef(cell)] ?? ''
  }

  value(sheet: number, cell: Cell): Value {
    const id = key(sheet, cell)
    const caller = this.stack.length > 0 && this.stack.length !== this.suppressCallerDepDepth ? this.stack[this.stack.length - 1] : -1
    if (caller >= 0 && caller !== id) this.addDirectDep(id, caller)
    const cached = this.values.get(id)
    if (cached) return cached
    const position = this.active.get(id)
    if (position !== undefined) {
      for (const member of this.stack.slice(position)) this.cycle.add(member)
      return error(ERR.cycle)
    }
    const raw = this.raw(sheet, cell)
    if (!raw) return EMPTY
    if (!isFormula(raw)) {
      const value = parseInput(raw)
      this.values.set(id, value)
      return value
    }
    // Not cached: asked for directly, this cell may well evaluate.
    if (this.stack.length >= MAX_EVAL_DEPTH) return error(ERR.ref)
    this.active.set(id, this.stack.length)
    this.stack.push(id)
    let value: Value
    try {
      value = this.formula(sheet, raw.slice(1))
    } catch (cause) {
      // A webview with a small call stack can run out before the bounds do.
      if (!(cause instanceof RangeError) || this.stack.length > 1) throw cause
      value = error(ERR.ref)
      this.depth = 0
      this.stack.length = 1
      this.active.clear()
      this.active.set(id, 0)
    }
    this.stack.pop()
    this.active.delete(id)
    if (this.cycle.has(id)) value = error(ERR.cycle)
    this.values.set(id, value)
    return value
  }

  /** Evaluates formula text (without "=") from a sheet. */
  formula(sheet: number, src: string): Value {
    let root = this.parsed.get(src)
    if (!root) {
      try { root = parseFormula(src) } catch (cause) { root = cause instanceof Error ? cause : new Error(String(cause)) }
      this.parsed.set(src, root)
    }
    if (root instanceof Error) return error(ERR.parse)
    const value = this.scalarOf(sheet, root)
    // A formula that reads an empty cell shows zero.
    return value.kind === 'empty' ? num(0) : value
  }

  index(sheet: number): SheetIndex {
    let index = this.indexes[sheet]
    if (!index) {
      index = { cells: [], rows: 0, cols: 0 }
      for (const [ref, raw] of Object.entries(this.sheets[sheet]?.cells ?? {})) {
        if (!raw) continue
        const parsed = parseRef(ref)
        if (!parsed) continue
        index.cells.push(parsed.cell)
        index.rows = Math.max(index.rows, parsed.cell.row + 1)
        index.cols = Math.max(index.cols, parsed.cell.col + 1)
      }
      index.cells.sort((a, b) => a.row - b.row || a.col - b.col)
      this.indexes[sheet] = index
    }
    return index
  }

  at(r: RangeRef, row: number, col: number): Value {
    return this.value(r.sheet, { row: r.r.start.row + row, col: r.r.start.col + col })
  }

  private rangeScalar(r: RangeRef): Value {
    return refRows(r) === 1 && refCols(r) === 1 ? this.at(r, 0, 0) : error(ERR.value)
  }

  /** Visits the non-empty cells of a range in row order. */
  each(r: RangeRef, fn: (v: Value) => boolean | void) {
    if (r.empty) return
    const area = (r.r.end.row - r.r.start.row + 1) * (r.r.end.col - r.r.start.col + 1)
    if (area <= 32) {
      for (let row = r.r.start.row; row <= r.r.end.row; row++) {
        for (let col = r.r.start.col; col <= r.r.end.col; col++) {
          const cell = { row, col }
          if (!this.raw(r.sheet, cell)) continue
          if (fn(this.value(r.sheet, cell)) === false) return
        }
      }
      return
    }
    const cells = this.index(r.sheet).cells
    const startCol = r.r.start.col
    const endCol = r.r.end.col
    const endRow = r.r.end.row
    for (let i = lowerBoundRow(cells, r.r.start.row); i < cells.length; i++) {
      const cell = cells[i]
      if (cell.row > endRow) break
      if (cell.col >= startCol && cell.col <= endCol) {
        if (fn(this.value(r.sheet, cell)) === false) return
      }
    }
  }

  /** Indexed exact lookup for a single row or column vector (VLOOKUP exact / MATCH 0). */
  exactLookup(range: RangeRef, vertical: boolean, target: Value): number {
    const count = vertical ? refRows(range) : refCols(range)
    if (count <= 0) return -1
    if (target.kind === 'text' && /[*?~]/.test(target.text)) {
      const re = wildcard(target.text)
      for (let i = 0; i < count; i++) {
        const v = vertical ? this.at(range, i, 0) : this.at(range, 0, i)
        if (v.kind === 'text' && re.test(v.text)) return i
      }
      return -1
    }
    const targetKey = scalarLookupKey(target)
    if (targetKey === null) return -1

    // Avoid caching a shared lookup map when any active evaluation frame lies inside the vector.
    let activeInside = false
    const vecEndRow = vertical ? range.r.end.row : range.r.start.row
    const vecEndCol = vertical ? range.r.start.col : range.r.end.col
    for (let s = 0; s < this.stack.length; s++) {
      const pos = decodeKey(this.stack[s])
      if (pos.sheet === range.sheet && pos.row >= range.r.start.row && pos.row <= vecEndRow && pos.col >= range.r.start.col && pos.col <= vecEndCol) {
        activeInside = true
        break
      }
    }

    if (!activeInside) {
      const lookupKey = `${range.sheet}:${range.r.start.row}:${range.r.start.col}:${vecEndRow}:${vecEndCol}:${vertical ? 'v' : 'h'}`
      let idx = this.exactLookups.get(lookupKey)
      if (!idx) {
        const hits = (this.lookupHits.get(lookupKey) ?? 0) + 1
        this.lookupHits.set(lookupKey, hits)
        if (count > 32 || hits >= 2) {
          const cells = this.index(range.sheet).cells
          const positions: number[] = []
          if (vertical) {
            const col = range.r.start.col
            const startRow = range.r.start.row
            const endRow = range.r.end.row
            for (let i = lowerBoundRow(cells, startRow); i < cells.length; i++) {
              const cell = cells[i]
              if (cell.row > endRow) break
              if (cell.col === col) positions.push(cell.row - startRow)
            }
          } else {
            const row = range.r.start.row
            const startCol = range.r.start.col
            const endCol = range.r.end.col
            for (let i = lowerBoundRow(cells, row); i < cells.length; i++) {
              const cell = cells[i]
              if (cell.row > row) break
              if (cell.col >= startCol && cell.col <= endCol) positions.push(cell.col - startCol)
            }
          }
          idx = { entries: new Map<string, number>(), positions, posIdx: 0 }
          this.exactLookups.set(lookupKey, idx)
        }
      }
      if (idx) {
        const cached = idx.entries.get(targetKey)
        if (cached !== undefined) return cached
        const prevSuppress = this.suppressCallerDepDepth
        this.suppressCallerDepDepth = this.stack.length
        try {
          while (idx.posIdx < idx.positions.length) {
            const pos = idx.positions[idx.posIdx++]
            const cell = vertical
              ? { row: range.r.start.row + pos, col: range.r.start.col }
              : { row: range.r.start.row, col: range.r.start.col + pos }
            const k = scalarLookupKey(this.value(range.sheet, cell))
            if (k !== null) {
              if (!idx.entries.has(k)) idx.entries.set(k, pos)
              if (k === targetKey) return pos
            }
          }
        } finally {
          this.suppressCallerDepDepth = prevSuppress
        }
        return -1
      }
    }

    for (let i = 0; i < count; i++) {
      const v = vertical ? this.at(range, i, 0) : this.at(range, 0, i)
      if (lookupEqual(target, v)) return i
    }
    return -1
  }

  sheetIndex(current: number, name: string | null): number {
    if (name === null) return current
    return this.sheetByName.get(name.toLowerCase()) ?? -1
  }

  eval(sheet: number, n: Node): Operand {
    if (this.depth >= MAX_NODE_DEPTH) return fail(ERR.ref)
    this.depth++
    try {
      return this.node(sheet, n)
    } finally {
      this.depth--
    }
  }

  private node(sheet: number, n: Node): Operand {
    switch (n.type) {
      case 'num': return scalar(num(n.value))
      case 'text': return scalar(text(n.value))
      case 'bool': return scalar(bool(n.value))
      case 'err': return scalar(error(n.value))
      case 'empty': return scalar(EMPTY)
      case 'ref': {
        const target = this.sheetIndex(sheet, n.sheet)
        if (target < 0) return fail(ERR.ref)
        return { range: true, ref: { sheet: target, r: { start: n.cell, end: n.cell }, empty: false } }
      }
      case 'range': {
        const target = this.sheetIndex(sheet, n.sheet)
        if (target < 0) return fail(ERR.ref)
        if (this.stack.length > 0 && this.stack.length !== this.suppressCallerDepDepth) {
          this.addRangeDep(target, n.range, this.stack[this.stack.length - 1])
        }
        const r = { start: { ...n.range.start }, end: { ...n.range.end } }
        if (n.whole) {
          const index = this.index(target)
          r.end.row = Math.min(r.end.row, index.rows - 1)
          r.end.col = Math.min(r.end.col, index.cols - 1)
          if (r.end.row < r.start.row || r.end.col < r.start.col) {
            return { range: true, ref: { sheet: target, r: n.range, empty: true } }
          }
        }
        return { range: true, ref: { sheet: target, r, empty: false } }
      }
      case 'unary': {
        const v = this.scalarOf(sheet, n.x)
        if (v.kind === 'error') return scalar(v)
        const x = toNumber(v)
        if (typeof x !== 'number') return scalar(x)
        return scalar(num(n.op === '-' ? -x : x))
      }
      case 'percent': {
        const v = this.scalarOf(sheet, n.x)
        if (v.kind === 'error') return scalar(v)
        const x = toNumber(v)
        if (typeof x !== 'number') return scalar(x)
        return scalar(num(round15(x / 100)))
      }
      case 'binary': return scalar(this.binary(sheet, n.op, n.l, n.r))
      case 'call': {
        const fn = functions[n.name]
        return fn ? fn(this, sheet, n.args) : fail(ERR.name)
      }
    }
  }

  scalarOf(sheet: number, n: Node): Value {
    const result = this.eval(sheet, n)
    return result.range ? this.rangeScalar(result.ref) : result.value
  }

  private binary(sheet: number, op: string, l: Node, r: Node): Value {
    const a = this.scalarOf(sheet, l)
    const b = this.scalarOf(sheet, r)
    if (a.kind === 'error') return a
    if (b.kind === 'error') return b
    if (op === '&') return text(valueText(a) + valueText(b))
    if (['=', '<>', '<', '>', '<=', '>='].includes(op)) {
      const c = compareValues(a, b)
      switch (op) {
        case '=': return bool(c === 0)
        case '<>': return bool(c !== 0)
        case '<': return bool(c < 0)
        case '>': return bool(c > 0)
        case '<=': return bool(c <= 0)
        default: return bool(c >= 0)
      }
    }
    const x = toNumber(a)
    if (typeof x !== 'number') return x
    const y = toNumber(b)
    if (typeof y !== 'number') return y
    switch (op) {
      case '+': return numberResult(x + y)
      case '-': return numberResult(x - y)
      case '*': return numberResult(x * y)
      case '/': return y === 0 ? error(ERR.div0) : numberResult(x / y)
      case '^': return x === 0 && y < 0 ? error(ERR.div0) : numberResult(Math.pow(x, y))
    }
    return error(ERR.value)
  }

  rangeArg(sheet: number, n: Node): RangeRef | Value {
    const value = this.eval(sheet, n)
    if (!value.range) return value.value.kind === 'error' ? value.value : error(ERR.value)
    return value.ref
  }

  sparseRows(r: RangeRef): RangeRef {
    if (r.empty) return r
    const index = this.index(r.sheet)
    if (r.r.end.row >= index.rows) {
      return { ...r, r: { start: r.r.start, end: { row: Math.max(r.r.start.row, index.rows - 1), col: r.r.end.col } } }
    }
    return r
  }
}

// ---------------------------------------------------------------- functions

type Fn = (e: Evaluator, sheet: number, args: Node[]) => Operand
const isValue = (x: RangeRef | Value): x is Value => 'kind' in x
const arity = (args: Node[], least: number, most: number) => args.length >= least && (most < 0 || args.length <= most)

function numbers(e: Evaluator, sheet: number, args: Node[]): number[] | Value {
  const result: number[] = []
  for (const arg of args) {
    const value = e.eval(sheet, arg)
    if (value.range) {
      let failure: Value | null = null
      e.each(value.ref, v => {
        if (v.kind === 'number') result.push(v.num)
        else if (v.kind === 'error') { failure = v; return false }
      })
      if (failure) return failure
      continue
    }
    const v = value.value
    if (v.kind === 'error') return v
    if (v.kind === 'empty') continue
    const n = toNumber(v)
    if (typeof n !== 'number') return n
    result.push(n)
  }
  return result
}

const total = (values: number[]) => values.reduce((sum, n) => sum + n, 0)

function numberArg(e: Evaluator, sheet: number, n: Node): number | Value {
  const v = e.scalarOf(sheet, n)
  return v.kind === 'error' ? v : toNumber(v)
}

function textArg(e: Evaluator, sheet: number, n: Node): string | Value {
  const v = e.scalarOf(sheet, n)
  return v.kind === 'error' ? v : valueText(v)
}

interface Criteria { op: string; number?: number; boolean?: boolean; text: string; pattern?: RegExp }

function parseCriteria(v: Value): Criteria {
  if (v.kind === 'number') return { op: '=', number: v.num, text: '' }
  if (v.kind === 'bool') return { op: '=', boolean: v.bool, text: '' }
  if (v.kind === 'empty') return { op: '=', text: '' }
  let body = v.text
  let op = '='
  for (const prefix of ['>=', '<=', '<>', '>', '<', '=']) {
    if (body.startsWith(prefix)) {
      op = prefix
      body = body.slice(prefix.length)
      break
    }
  }
  const c: Criteria = { op, text: body }
  const n = parseNumber(body)
  if (n !== null) return { ...c, number: n }
  const upper = body.toUpperCase()
  if (upper === 'TRUE' || upper === 'FALSE') return { ...c, boolean: upper === 'TRUE' }
  if ((op === '=' || op === '<>') && /[*?]/.test(body)) c.pattern = wildcard(body)
  return c
}

const wildcardCache = new Map<string, RegExp>()

/** * matches any text, ? one character, ~ escapes; ignoring case. */
export function wildcard(pattern: string): RegExp {
  const cached = wildcardCache.get(pattern)
  if (cached) return cached
  let source = '^'
  const chars = [...pattern]
  for (let i = 0; i < chars.length; i++) {
    const ch = chars[i]
    if (ch === '~' && i + 1 < chars.length) source += escapeRegExp(chars[++i])
    else if (ch === '*') source += '.*'
    else if (ch === '?') source += '.'
    else source += escapeRegExp(ch)
  }
  const re = new RegExp(source + '$', 'isu')
  if (wildcardCache.size >= 512) wildcardCache.clear()
  wildcardCache.set(pattern, re)
  return re
}

const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\/-]/g, '\\$&')

function matches(c: Criteria, v: Value): boolean {
  if (v.kind === 'error') return false
  const result = (order: number, comparable: boolean) => {
    if (!comparable) return c.op === '<>'
    switch (c.op) {
      case '=': return order === 0
      case '<>': return order !== 0
      case '<': return order < 0
      case '>': return order > 0
      case '<=': return order <= 0
      default: return order >= 0
    }
  }
  if (c.number !== undefined) {
    return v.kind === 'number' ? result(sign(round15(v.num), round15(c.number)), true) : result(0, false)
  }
  if (c.boolean !== undefined) {
    return v.kind === 'bool' ? result(sign(Number(v.bool), Number(c.boolean)), true) : result(0, false)
  }
  if (c.text === '') {
    const empty = v.kind === 'empty' || (v.kind === 'text' && v.text === '')
    return c.op === '=' ? empty : c.op === '<>' ? !empty : false
  }
  if (c.pattern) {
    if (v.kind !== 'text') return c.op === '<>'
    return c.pattern.test(v.text) === (c.op === '=')
  }
  if (v.kind !== 'text') return result(0, false)
  return result(compareText(v.text.toLowerCase(), c.text.toLowerCase()), true)
}

function conditionalSum(e: Evaluator, sum: RangeRef, tests: RangeRef[], conditions: Criteria[]): Value {
  if (sum.empty) return num(0)
  let result = 0
  const cells = e.index(sum.sheet).cells
  const startRow = sum.r.start.row
  const endRow = sum.r.end.row
  const startCol = sum.r.start.col
  const endCol = sum.r.end.col
  for (let idx = lowerBoundRow(cells, startRow); idx < cells.length; idx++) {
    const cell = cells[idx]
    if (cell.row > endRow) break
    if (cell.col < startCol || cell.col > endCol) continue
    const row = cell.row - startRow
    const col = cell.col - startCol
    let matched = true
    for (let i = 0; i < tests.length; i++) {
      if (row >= refRows(tests[i]) || col >= refCols(tests[i]) || !matches(conditions[i], e.at(tests[i], row, col))) {
        matched = false
        break
      }
    }
    if (!matched) continue
    const v = e.value(sum.sheet, cell)
    if (v.kind === 'error') return v
    if (v.kind === 'number') result += v.num
  }
  return numberResult(round15(result))
}

const roundHalf = (x: number) => Math.floor(x + 0.5)

function roundTo(x: number, digits: number, mode: (n: number) => number): number {
  if (digits > 15) digits = 15
  if (digits < -15) return 0
  let s = 1
  if (x < 0) { s = -1; x = -x }
  const factor = Math.pow(10, Math.abs(digits))
  return digits >= 0 ? s * mode(round15(x * factor)) / factor : s * mode(round15(x / factor)) * factor
}

function lookupEqual(target: Value, v: Value): boolean {
  if (target.kind === 'text' && /[*?~]/.test(target.text)) return v.kind === 'text' && wildcard(target.text).test(v.text)
  if (v.kind === 'empty' || v.kind === 'error' || typeRank(target) !== typeRank(v)) return false
  return compareValues(target, v) === 0
}

function approximate(count: number, at: (i: number) => Value, target: Value, descending: boolean): number {
  if (count <= 0 || target.kind === 'empty' || target.kind === 'error') return -1
  const targetRank = typeRank(target)
  const comparableAt = (i: number): Value | null => {
    const v = at(i)
    return v.kind === 'empty' || v.kind === 'error' || typeRank(v) !== targetRank ? null : v
  }
  let lo = 0
  let hi = count - 1
  let found = -1
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1
    let probe = mid
    let v = comparableAt(probe)
    if (!v) {
      let l = mid - 1
      while (l >= lo) {
        v = comparableAt(l)
        if (v) { probe = l; break }
        l--
      }
      if (!v) {
        lo = mid + 1
        continue
      }
    }
    let order = compareValues(v, target)
    if (descending) order = -order
    if (order <= 0) {
      if (probe > found) found = probe
      lo = mid + 1
    } else {
      hi = probe - 1
    }
  }
  return found
}

function minMax(largest: boolean): Fn {
  return (e, sheet, args) => {
    const values = numbers(e, sheet, args)
    if (!Array.isArray(values)) return scalar(values)
    if (!values.length) return scalar(num(0))
    let best = values[0]
    if (largest) {
      for (let i = 1; i < values.length; i++) if (values[i] > best) best = values[i]
    } else {
      for (let i = 1; i < values.length; i++) if (values[i] < best) best = values[i]
    }
    return scalar(num(best))
  }
}

function logical(all: boolean): Fn {
  return (e, sheet, args) => {
    if (!arity(args, 1, -1)) return fail(ERR.value)
    let seen = false
    let result = all
    let failure: Value | null = null
    const take = (v: Value, fromRange: boolean) => {
      if (v.kind === 'error') { failure = v; return false }
      if (v.kind === 'empty' || (v.kind === 'text' && fromRange)) return true
      const truth = toBool(v)
      if (typeof truth !== 'boolean') { failure = truth; return false }
      seen = true
      result = all ? result && truth : result || truth
      return true
    }
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.range) e.each(value.ref, v => take(v, true))
      else take(value.value, false)
      if (failure) return scalar(failure)
    }
    return seen ? scalar(bool(result)) : fail(ERR.value)
  }
}

function round(mode: (n: number) => number): Fn {
  return (e, sheet, args) => {
    if (!arity(args, 1, 2)) return fail(ERR.value)
    const x = numberArg(e, sheet, args[0])
    if (typeof x !== 'number') return scalar(x)
    let digits = 0
    if (args.length === 2) {
      const d = numberArg(e, sheet, args[1])
      if (typeof d !== 'number') return scalar(d)
      digits = d
    }
    return scalar(numberResult(roundTo(x, Math.trunc(digits), mode)))
  }
}

function side(left: boolean): Fn {
  return (e, sheet, args) => {
    if (!arity(args, 1, 2)) return fail(ERR.value)
    const value = textArg(e, sheet, args[0])
    if (typeof value !== 'string') return scalar(value)
    let count = 1
    if (args.length === 2) {
      const n = numberArg(e, sheet, args[1])
      if (typeof n !== 'number') return scalar(n)
      count = n
    }
    if (count < 0) return fail(ERR.value)
    const chars = [...value]
    const n = Math.min(Math.floor(count), chars.length)
    return scalar(text(left ? chars.slice(0, n).join('') : chars.slice(chars.length - n).join('')))
  }
}

const functions: Record<string, Fn> = {
  SPARKLINE: (e, sheet, args) => {
    if (!arity(args, 1, 4) || args.length === 3) return fail(ERR.value)
    const range = e.rangeArg(sheet, args[0])
    if (isValue(range)) return scalar(range)
    const rows = refRows(range)
    const cols = refCols(range)
    if (rows > 1 && cols > 1) return fail(ERR.value)
    const length = Math.max(rows, cols)
    if (length > 256) return fail(ERR.num)
    const name = args.length > 1 ? textArg(e, sheet, args[1]) : 'line'
    if (typeof name !== 'string') return scalar(name)
    const kind = sparklineKind(name)
    if (!kind) return fail(ERR.value)
    const values = Array.from({ length }, (_, i) => {
      const v = e.at(range, Math.floor(i / cols), i % cols)
      return v.kind === 'number' ? v.num : null
    })
    if (values.every(v => v === null)) return fail(ERR.na)
    let limits: [number, number] | undefined
    if (args.length === 4) {
      const a = numberArg(e, sheet, args[2])
      if (typeof a !== 'number') return scalar(a)
      const b = numberArg(e, sheet, args[3])
      if (typeof b !== 'number') return scalar(b)
      limits = [a, b]
    }
    const scale = sparklineScale(kind, values, limits)
    if (!scale) return fail(ERR.num)
    const { min, max, count } = scale
    const summary = `${kind} · values ${count}/${length} · gaps ${length - count} · scale ${numberText(min)} to ${numberText(max)}`
    return scalar({ kind: 'text', text: summary, sparkline: { kind, values, min, max } })
  },
  SUM: (e, sheet, args) => {
    const values = numbers(e, sheet, args)
    return Array.isArray(values) ? scalar(numberResult(round15(total(values)))) : scalar(values)
  },
  AVERAGE: (e, sheet, args) => {
    if (!arity(args, 1, -1)) return fail(ERR.value)
    const values = numbers(e, sheet, args)
    if (!Array.isArray(values)) return scalar(values)
    return values.length ? scalar(numberResult(round15(total(values) / values.length))) : fail(ERR.div0)
  },
  MIN: minMax(false),
  MAX: minMax(true),
  COUNT: (e, sheet, args) => {
    let count = 0
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.range) {
        e.each(value.ref, v => { if (v.kind === 'number') count++ })
        continue
      }
      const v = value.value
      if (v.kind === 'number' || v.kind === 'bool' || (v.kind === 'text' && parseNumber(v.text) !== null)) count++
    }
    return scalar(num(count))
  },
  COUNTA: (e, sheet, args) => {
    let count = 0
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.range) e.each(value.ref, v => { if (v.kind !== 'empty') count++ })
      else if (value.value.kind !== 'empty') count++
    }
    return scalar(num(count))
  },
  IF: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const condition = e.scalarOf(sheet, args[0])
    if (condition.kind === 'error') return scalar(condition)
    const truth = toBool(condition)
    if (typeof truth !== 'boolean') return scalar(truth)
    if (truth) return scalar(e.scalarOf(sheet, args[1]))
    return args.length < 3 ? scalar(bool(false)) : scalar(e.scalarOf(sheet, args[2]))
  },
  AND: logical(true),
  OR: logical(false),
  NOT: (e, sheet, args) => {
    if (!arity(args, 1, 1)) return fail(ERR.value)
    const v = e.scalarOf(sheet, args[0])
    if (v.kind === 'error') return scalar(v)
    const truth = toBool(v)
    return typeof truth === 'boolean' ? scalar(bool(!truth)) : scalar(truth)
  },
  COUNTIF: (e, sheet, args) => {
    if (!arity(args, 2, 2)) return fail(ERR.value)
    const range = e.rangeArg(sheet, args[0])
    if (isValue(range)) return scalar(range)
    const test = e.scalarOf(sheet, args[1])
    if (test.kind === 'error') return scalar(test)
    const c = parseCriteria(test)
    if (matches(c, EMPTY)) {
      const totalCells = refRows(range) * refCols(range)
      let populated = 0
      let matchedPopulated = 0
      e.each(range, v => {
        populated++
        if (matches(c, v)) matchedPopulated++
      })
      return scalar(num(totalCells - populated + matchedPopulated))
    }
    let count = 0
    e.each(range, v => { if (matches(c, v)) count++ })
    return scalar(num(count))
  },
  SUMIF: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    let test = e.rangeArg(sheet, args[0])
    if (isValue(test)) return scalar(test)
    const condition = e.scalarOf(sheet, args[1])
    if (condition.kind === 'error') return scalar(condition)
    let sum: RangeRef = test
    if (args.length === 3) {
      const given = e.rangeArg(sheet, args[2])
      if (isValue(given)) return scalar(given)
      sum = { sheet: given.sheet, empty: test.empty,
        r: { start: given.r.start, end: { row: given.r.start.row + refRows(test) - 1, col: given.r.start.col + refCols(test) - 1 } } }
    }
    test = e.sparseRows(test)
    sum = e.sparseRows(sum)
    return scalar(conditionalSum(e, sum, [test], [parseCriteria(condition)]))
  },
  SUMIFS: (e, sheet, args) => {
    if (args.length < 3 || args.length % 2 === 0) return fail(ERR.value)
    const sum = e.rangeArg(sheet, args[0])
    if (isValue(sum)) return scalar(sum)
    const tests: RangeRef[] = []
    const conditions: Criteria[] = []
    for (let i = 1; i < args.length; i += 2) {
      const test = e.rangeArg(sheet, args[i])
      if (isValue(test)) return scalar(test)
      if (refRows(test) !== refRows(sum) || refCols(test) !== refCols(sum)) return fail(ERR.value)
      const condition = e.scalarOf(sheet, args[i + 1])
      if (condition.kind === 'error') return scalar(condition)
      tests.push(e.sparseRows(test))
      conditions.push(parseCriteria(condition))
    }
    return scalar(conditionalSum(e, e.sparseRows(sum), tests, conditions))
  },
  ROUND: round(roundHalf),
  ROUNDUP: round(Math.ceil),
  ROUNDDOWN: round(Math.floor),
  ABS: (e, sheet, args) => {
    if (!arity(args, 1, 1)) return fail(ERR.value)
    const x = numberArg(e, sheet, args[0])
    return typeof x === 'number' ? scalar(num(Math.abs(x))) : scalar(x)
  },
  IFERROR: (e, sheet, args) => {
    if (!arity(args, 2, 2)) return fail(ERR.value)
    const v = e.scalarOf(sheet, args[0])
    return v.kind === 'error' ? scalar(e.scalarOf(sheet, args[1])) : scalar(v)
  },
  CONCAT: (e, sheet, args) => {
    let out = ''
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.range) {
        let failure: Value | null = null
        e.each(value.ref, v => {
          if (v.kind === 'error') { failure = v; return false }
          out += valueText(v)
        })
        if (failure) return scalar(failure)
        continue
      }
      if (value.value.kind === 'error') return value
      out += valueText(value.value)
    }
    return [...out].length > 32767 ? fail(ERR.value) : scalar(text(out))
  },
  LEN: (e, sheet, args) => {
    if (!arity(args, 1, 1)) return fail(ERR.value)
    const value = textArg(e, sheet, args[0])
    return typeof value === 'string' ? scalar(num([...value].length)) : scalar(value)
  },
  TRIM: (e, sheet, args) => {
    if (!arity(args, 1, 1)) return fail(ERR.value)
    const value = textArg(e, sheet, args[0])
    return typeof value === 'string' ? scalar(text(value.split(' ').filter(Boolean).join(' '))) : scalar(value)
  },
  LEFT: side(true),
  RIGHT: side(false),
  MID: (e, sheet, args) => {
    if (!arity(args, 3, 3)) return fail(ERR.value)
    const value = textArg(e, sheet, args[0])
    if (typeof value !== 'string') return scalar(value)
    const start = numberArg(e, sheet, args[1])
    if (typeof start !== 'number') return scalar(start)
    const count = numberArg(e, sheet, args[2])
    if (typeof count !== 'number') return scalar(count)
    if (start < 1 || count < 0) return fail(ERR.value)
    const chars = [...value]
    const from = Math.floor(start) - 1
    if (from >= chars.length) return scalar(text(''))
    return scalar(text(chars.slice(from, Math.min(chars.length, from + Math.floor(count))).join('')))
  },
  VLOOKUP: (e, sheet, args) => {
    if (!arity(args, 3, 4)) return fail(ERR.value)
    const target = e.scalarOf(sheet, args[0])
    if (target.kind === 'error') return scalar(target)
    let table = e.rangeArg(sheet, args[1])
    if (isValue(table)) return scalar(table)
    const column = numberArg(e, sheet, args[2])
    if (typeof column !== 'number') return scalar(column)
    let sorted = true
    if (args.length === 4) {
      const flag = e.scalarOf(sheet, args[3])
      if (flag.kind === 'error') return scalar(flag)
      const truth = toBool(flag)
      if (typeof truth !== 'boolean') return scalar(truth)
      sorted = truth
    }
    const col = Math.floor(column)
    if (col < 1) return fail(ERR.value)
    if (col > refCols(table)) return fail(ERR.ref)
    table = e.sparseRows(table)
    const range = table
    const at = (i: number) => e.at(range, i, 0)
    const row = sorted ? approximate(refRows(table), at, target, false) : e.exactLookup(table, true, target)
    return row < 0 ? fail(ERR.na) : scalar(e.at(table, row, col - 1))
  },
  INDEX: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const table = e.rangeArg(sheet, args[0])
    if (isValue(table)) return scalar(table)
    const row = numberArg(e, sheet, args[1])
    if (typeof row !== 'number') return scalar(row)
    let col = 0
    if (args.length === 3) {
      const c = numberArg(e, sheet, args[2])
      if (typeof c !== 'number') return scalar(c)
      col = c
    }
    let r = Math.floor(row)
    let c = Math.floor(col)
    if (args.length === 2 && refRows(table) === 1 && refCols(table) > 1) { c = r; r = 1 }
    if (c === 0 && refCols(table) === 1) c = 1
    if (r === 0 && refRows(table) === 1) r = 1
    if (r < 1 || c < 1 || r > refRows(table) || c > refCols(table)) return fail(ERR.ref)
    return scalar(e.at(table, r - 1, c - 1))
  },
  MATCH: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const target = e.scalarOf(sheet, args[0])
    if (target.kind === 'error') return scalar(target)
    let list = e.rangeArg(sheet, args[1])
    if (isValue(list)) return scalar(list)
    let mode = 1
    if (args.length === 3) {
      const m = numberArg(e, sheet, args[2])
      if (typeof m !== 'number') return scalar(m)
      mode = m
    }
    if (refRows(list) > 1 && refCols(list) > 1) return fail(ERR.na)
    const vertical = refCols(list) === 1
    if (vertical) list = e.sparseRows(list)
    const range = list
    const count = vertical ? refRows(range) : refCols(range)
    const at = (i: number) => vertical ? e.at(range, i, 0) : e.at(range, 0, i)
    const found = mode === 0 ? e.exactLookup(range, vertical, target) : approximate(count, at, target, mode < 0)
    return found < 0 ? fail(ERR.na) : scalar(num(found + 1))
  },
}

/** The supported function names, for the formula bar's hints. */
export const functionNames = Object.keys(functions).sort()

// ------------------------------------------------------- reference rewriting

/** A cell reference in formula text, with its source span. */
interface RefSpan { start: number; end: number; sheet: string | null; text: string }

/**
 * Lists the cell and range-end references of a formula with their spans.
 * Function names, booleans and sheet prefixes are left out; whole column and
 * row ranges are skipped.
 */
function refSpans(src: string): RefSpan[] {
  let tokens: Token[]
  try { tokens = tokenize(src) } catch { return [] }
  const spans: RefSpan[] = []
  let sheet: string | null = null
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i]
    if (t.kind === 'sheet') { sheet = t.text; continue }
    if (t.kind === 'ident' && tokens[i + 1]?.kind !== 'lparen' && parseRef(t.text)) {
      spans.push({ start: t.start, end: t.end, sheet, text: t.text })
      // The second half of a range belongs to the same sheet.
      if (tokens[i + 1]?.kind === 'colon') continue
    }
    if (t.kind !== 'colon') sheet = null
  }
  return spans
}

function rewrite(raw: string, fn: (span: RefSpan) => string): string {
  if (!isFormula(raw)) return raw
  const src = raw.slice(1)
  const spans = refSpans(src)
  if (!spans.length) return raw
  let out = ''
  let last = 0
  for (const span of spans) {
    out += src.slice(last, span.start) + fn(span)
    last = span.end
  }
  return '=' + out + src.slice(last)
}

function formatRef(cell: Cell, absCol: boolean, absRow: boolean): string {
  if (cell.row < 0 || cell.col < 0 || cell.row >= MAX_ROWS || cell.col >= MAX_COLUMNS) return ERR.ref
  return (absCol ? '$' : '') + columnName(cell.col) + (absRow ? '$' : '') + (cell.row + 1)
}

/** Moves the relative references of a formula, as copying it by (rows, cols) does. */
export function shiftFormula(raw: string, rows: number, cols: number): string {
  if (!rows && !cols) return raw
  return rewrite(raw, span => {
    const ref = parseRef(span.text)
    if (!ref) return span.text
    return formatRef({ row: ref.cell.row + (ref.absRow ? 0 : rows), col: ref.cell.col + (ref.absCol ? 0 : cols) }, ref.absCol, ref.absRow)
  })
}

/**
 * Updates references after rows or columns were inserted (count > 0) or
 * deleted (count < 0) at index `at` of sheet `target`. References into
 * deleted cells become #REF!. `own` is the sheet the formula lives on.
 */
export function adjustFormula(raw: string, own: string, target: string, axis: 'row' | 'col', at: number, count: number): string {
  const lower = target.toLowerCase()
  return rewrite(raw, span => {
    if ((span.sheet ?? own).toLowerCase() !== lower) return span.text
    const ref = parseRef(span.text)
    if (!ref) return span.text
    const cell = { ...ref.cell }
    const position = axis === 'row' ? cell.row : cell.col
    if (count > 0 && position >= at) {
      if (axis === 'row') cell.row += count
      else cell.col += count
    } else if (count < 0 && position >= at) {
      if (position < at - count) return ERR.ref
      if (axis === 'row') cell.row += count
      else cell.col += count
    }
    return formatRef(cell, ref.absCol, ref.absRow)
  })
}

/** Rewrites references to a renamed sheet. Mirrors RenameSheetInFormula. */
export function renameSheetInFormula(raw: string, from: string, to: string): string {
  if (!isFormula(raw)) return raw
  let tokens: Token[]
  try { tokens = tokenize(raw.slice(1)) } catch { return raw }
  const src = raw.slice(1)
  let out = ''
  let last = 0
  for (const t of tokens) {
    if (t.kind === 'sheet' && t.text.toLowerCase() === from.toLowerCase()) {
      out += src.slice(last, t.start) + quoteSheet(to) + '!'
      last = t.end
    }
  }
  return last ? '=' + out + src.slice(last) : raw
}

/** The references a formula reads, for highlighting and dependency checks. */
export function formulaReferences(raw: string): { sheet: string | null; range: Range }[] {
  if (!isFormula(raw)) return []
  let tokens: Token[]
  try { tokens = tokenize(raw.slice(1)) } catch { return [] }
  const result: { sheet: string | null; range: Range }[] = []
  let sheet: string | null = null
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i]
    if (t.kind === 'sheet') { sheet = t.text; continue }
    if (t.kind === 'ident' && tokens[i + 1]?.kind !== 'lparen') {
      const a = parseRef(t.text)
      if (a) {
        if (tokens[i + 1]?.kind === 'colon' && tokens[i + 2]?.kind === 'ident') {
          const b = parseRef(tokens[i + 2].text)
          if (b) {
            result.push({ sheet, range: normalizeRange(a.cell, b.cell) })
            i += 2
            sheet = null
            continue
          }
        }
        result.push({ sheet, range: { start: a.cell, end: a.cell } })
      }
    }
    sheet = null
  }
  return result
}
