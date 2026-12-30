// The spreadsheet formula engine. It mirrors internal/spreadsheets
// (formula.go, value.go, evaluate.go, functions.go) so the grid recalculates
// instantly and agrees with the values AI tools and exports see. Both engines
// run internal/spreadsheets/testdata/formulas.json.
import { sparklineKind, sparklineScale, type Sparkline } from './sparkline'
import {
  MAX_COLUMNS, MAX_ROWS, cellRef, columnIndex, columnName, normalizeRange, parseRef, quoteSheet,
  type Cell, type Range,
} from './refs'
import { buildCriteriaFunctions } from './formulaCriteria'
import { buildLookupFunctions } from './formulaLookup'
import { buildLogicFunctions } from './formulaLogic'
import { buildDatetimeFunctions } from './formulaDatetime'
import { buildTextFunctions } from './formulaText'
import { buildMathFunctions } from './formulaMath'
import { buildStatsFunctions } from './formulaStats'
import { buildFinancialFunctions } from './formulaFinancial'
import { buildArrayFunctions } from './formulaArray'
import { buildLambdaFunctions } from './formulaLambda'
import {
  buildScriptFunctions,
  detectFormulaScripts,
  detectWorkbookScripts,
  type ScriptLanguage,
  type ScriptResult,
  type ScriptRunner,
  type WorkbookScriptDetection,
} from './formulaScript'

export { detectFormulaScripts, detectWorkbookScripts }
export type {
  ScriptArg,
  ScriptLanguage,
  ScriptRequest,
  ScriptResult,
  ScriptRunner,
  ScriptValue,
  WorkbookScriptDetection,
} from './formulaScript'

export const ERR = {
  div0: '#DIV/0!',
  na: '#N/A',
  name: '#NAME?',
  ref: '#REF!',
  value: '#VALUE!',
  num: '#NUM!',
  null: '#NULL!',
  spill: '#SPILL!',
  calc: '#CALC!',
  blocked: '#BLOCKED!',
  cycle: '#CYCLE!',
  parse: '#ERROR!',
} as const
const errorValues: string[] = Object.values(ERR)

export function isErrorValue(text: string): boolean {
  return errorValues.includes(text.trim().toUpperCase())
}

/** Canonicalizes a formula function name to uppercase and strips Excel's _xlfn. prefixes. */
export function normalizeFunctionName(name: string): string {
  const upper = name.toUpperCase()
  if (upper.startsWith('_XLFN._XLWS.')) return upper.slice('_XLFN._XLWS.'.length)
  if (upper.startsWith('_XLFN.XLWS.')) return upper.slice('_XLFN.XLWS.'.length)
  if (upper.startsWith('_XLFN.')) return upper.slice('_XLFN.'.length)
  return upper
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
const EPOCH_1900_JAN1_REF = Date.UTC(1899, 11, 31)
const EPOCH_1904 = Date.UTC(1904, 0, 1)

export function dateSerial(year: number, month: number, day: number): number | null {
  return dateSerialForSystem(year, month, day, false)
}

export function dateSerialForSystem(year: number, month: number, day: number, date1904: boolean): number | null {
  if (date1904) {
    const time = Date.UTC(year, month - 1, day)
    const date = new Date(time)
    if (year < 1904 || date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return null
    return Math.round((time - EPOCH_1904) / DAY)
  }
  if (year === 1900 && month === 2 && day === 29) return 60
  const time = Date.UTC(year, month - 1, day)
  const date = new Date(time)
  if (year < 1900 || date.getUTCFullYear() !== year || date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) return null
  let serial = Math.round((time - EPOCH) / DAY)
  if (serial < 61) serial -= 1
  return serial
}

export function serialDate(serial: number): string {
  return serialDateForSystem(serial, false)
}

export function serialDateForSystem(serial: number, date1904: boolean): string {
  const n = Math.floor(serial)
  if (date1904) return new Date(EPOCH_1904 + n * DAY).toISOString().slice(0, 10)
  if (n === 60) return '1900-02-29'
  if (n >= 1 && n < 60) return new Date(EPOCH_1900_JAN1_REF + n * DAY).toISOString().slice(0, 10)
  return new Date(EPOCH + n * DAY).toISOString().slice(0, 10)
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

type TokenKind = 'number' | 'string' | 'error' | 'ident' | 'sheet' | 'op' | 'lparen' | 'rparen' | 'lbrace' | 'rbrace' | 'comma' | 'semicolon' | 'colon' | 'hash' | 'end'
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
      if (match) {
        push('error', match, i, i + match.length)
        i += match.length
      } else {
        push('hash', '#', i, i + 1)
        i++
      }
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
    if (c === '{') { push('lbrace', c, i, i + 1); i++; continue }
    if (c === '}') { push('rbrace', c, i, i + 1); i++; continue }
    if (c === ',') { push('comma', ',', i, i + 1); i++; continue }
    if (c === ';') { push('semicolon', ';', i, i + 1); i++; continue }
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
  | { type: 'ident'; name: string }
  | { type: 'ref'; sheet: string | null; cell: Cell }
  | { type: 'spillRef'; sheet: string | null; cell: Cell }
  | { type: 'range'; sheet: string | null; range: Range; whole: boolean }
  | { type: 'array'; rows: number; cols: number; items: Node[] }
  | { type: 'unary'; op: string; x: Node }
  | { type: 'binary'; op: string; l: Node; r: Node }
  | { type: 'percent'; x: Node }
  | { type: 'call'; name: string; args: Node[] }
  | { type: 'invoke'; callee: Node; args: Node[] }

const isRowNumber = (value: string) => {
  const n = Number(value.replaceAll('$', ''))
  return Number.isInteger(n) && n >= 1 && n <= MAX_ROWS
}

// Recursion and dynamic array bounds for untrusted workbooks, as in the Go engine.
/** Formula cells that may be waiting on one another; past it a reference is #REF!. */
export const MAX_EVAL_DEPTH = 512
/** Syntax tree nodes being evaluated at once, such as one very long chain of operators. */
const MAX_NODE_DEPTH = 8192
/** Nested parentheses, calls and sign prefixes. */
export const MAX_PARSE_DEPTH = 128
/** Maximum cells in a materialized or broadcasted dynamic array. */
export const MAX_ARRAY_CELLS = 100000
/** Maximum rows or columns in a dynamic array. */
export const MAX_ARRAY_DIM = 10000
/** Maximum recursive LAMBDA invocation depth. */
export const MAX_LAMBDA_DEPTH = 128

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
    for (;;) {
      if (this.peek().kind === 'lparen') {
        this.next()
        x = { type: 'invoke', callee: x, args: this.parseArgList('callable') }
        continue
      }
      if (this.isOp(['%'])) {
        this.next()
        x = { type: 'percent', x }
        continue
      }
      return x
    }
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
      case 'lbrace': return this.arrayLiteral()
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

  private arrayLiteral(): Node {
    if (this.peek().kind === 'rbrace') throw new Error('empty array literal')
    const items: Node[] = []
    let rows = 0
    let cols = -1
    for (;;) {
      let rowLen = 0
      for (;;) {
        items.push(this.nest(this.comparison))
        rowLen++
        if (items.length > MAX_ARRAY_CELLS) throw new Error('array literal exceeds maximum cell count')
        if (this.peek().kind === 'comma') {
          this.next()
          continue
        }
        break
      }
      if (cols < 0) cols = rowLen
      else if (rowLen !== cols) throw new Error('inconsistent row length in array literal')
      rows++
      const t = this.next()
      if (t.kind === 'semicolon') continue
      if (t.kind === 'rbrace') return { type: 'array', rows, cols, items }
      throw new Error('expected , ; or } in array literal')
    }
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
      return { type: 'ident', name: t.text }
    }
    if (this.peek().kind !== 'colon') {
      if (this.peek().kind === 'hash') {
        this.next()
        return { type: 'spillRef', sheet, cell: start.cell }
      }
      return { type: 'ref', sheet, cell: start.cell }
    }
    this.next()
    const end = this.next()
    const stop = end.kind === 'ident' ? parseRef(end.text) : null
    if (!stop) throw new Error('invalid range')
    return { type: 'range', sheet, whole: false, range: normalizeRange(start.cell, stop.cell) }
  }

  private call(name: string): Node {
    return { type: 'call', name: normalizeFunctionName(name), args: this.parseArgList(name) }
  }

  private parseArgList(name: string): Node[] {
    const args: Node[] = []
    if (this.peek().kind === 'rparen') {
      this.next()
      return args
    }
    for (;;) {
      const kind = this.peek().kind
      args.push(kind === 'comma' || kind === 'semicolon' || kind === 'rparen' ? { type: 'empty' } : this.nest(this.comparison))
      const t = this.next()
      if (t.kind === 'comma' || t.kind === 'semicolon') continue
      if (t.kind === 'rparen') return args
      throw new Error('expected , or ) in ' + name)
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
export interface SheetSource {
  name: string
  cells: Record<string, string | undefined> | null | undefined
  rows?: Record<string, number | undefined> | null
}

/** Optional runtime hooks for deterministic evaluation, testing, diffs, and exports. */
export interface EvalOptions {
  now?: () => Date
  rand?: () => number
  date1904?: boolean
  scriptCache?: Record<string, ScriptResult | undefined> | null
  scriptRunner?: ScriptRunner
}

export interface ArrayVal {
  rows: number
  cols: number
  cells: Value[] // row-major, length === rows * cols
}

export interface LambdaVal {
  params: string[]
  body: Node
  sheet: number
  env: LexicalEnv | null
}

export interface LexicalBinding {
  op: Operand
  omitted: boolean
}

export interface LexicalEnv {
  parent: LexicalEnv | null
  bindings: Map<string, LexicalBinding>
}

export type Operand =
  | { range: false; value: Value; array?: undefined; lambda?: undefined; omitted?: boolean }
  | { range: true; ref: RangeRef; value?: undefined; array?: undefined; lambda?: undefined; omitted?: boolean }
  | { range: false; array: ArrayVal; value?: undefined; lambda?: undefined; omitted?: boolean }
  | { range: false; lambda: LambdaVal; value?: undefined; array?: undefined; omitted?: boolean }

export interface RangeRef { sheet: number; r: Range; empty: boolean; spill?: boolean }
interface SheetIndex {
  cells: Cell[]
  formulas: Cell[]
  spillCandidatesReady: boolean
  spillCandidates: Cell[]
  rows: number
  cols: number
}
interface SpillRegion { anchor: Cell; rng: Range; arr: ArrayVal }
interface ClippedSpill { r0: number; r1: number; c0: number; c1: number; anchor: Cell }
interface SheetSpills {
  claims: Map<number, Value>
  owners: Map<number, Cell>
  regions: Map<number, SpillRegion>
  regionList: SpillRegion[]
  spillErrs: Set<number>
  minRow: number
  minCol: number
  maxRow: number
  maxCol: number
  allEnsured: boolean
}

function collectSpillHits(
  sp: SheetSpills | undefined,
  startRow: number,
  endRow: number,
  startCol: number,
  endCol: number,
): ClippedSpill[] | null {
  if (
    !sp ||
    sp.regionList.length === 0 ||
    endRow < sp.minRow ||
    startRow >= sp.maxRow ||
    endCol < sp.minCol ||
    startCol >= sp.maxCol
  ) {
    return null
  }
  let hits: ClippedSpill[] | null = null
  const list = sp.regionList
  for (let i = 0; i < list.length; i++) {
    const reg = list[i]
    const r0 = startRow > reg.rng.start.row ? startRow : reg.rng.start.row
    const r1 = endRow < reg.rng.end.row ? endRow : reg.rng.end.row
    if (r0 > r1) continue
    const c0 = startCol > reg.rng.start.col ? startCol : reg.rng.start.col
    const c1 = endCol < reg.rng.end.col ? endCol : reg.rng.end.col
    if (c0 > c1) continue
    if (r0 === r1 && c0 === c1 && r0 === reg.anchor.row && c0 === reg.anchor.col) continue
    if (!hits) hits = []
    hits.push({ r0, r1, c0, c1, anchor: reg.anchor })
  }
  return hits
}

function spillOverlapCount(
  sp: SheetSpills | undefined,
  startRow: number,
  endRow: number,
  startCol: number,
  endCol: number,
): number {
  if (
    !sp ||
    sp.regionList.length === 0 ||
    endRow < sp.minRow ||
    startRow >= sp.maxRow ||
    endCol < sp.minCol ||
    startCol >= sp.maxCol
  ) {
    return 0
  }
  let count = 0
  const list = sp.regionList
  for (let i = 0; i < list.length; i++) {
    const reg = list[i]
    const r0 = startRow > reg.rng.start.row ? startRow : reg.rng.start.row
    const r1 = endRow < reg.rng.end.row ? endRow : reg.rng.end.row
    if (r0 > r1) continue
    const c0 = startCol > reg.rng.start.col ? startCol : reg.rng.start.col
    const c1 = endCol < reg.rng.end.col ? endCol : reg.rng.end.col
    if (c0 > c1) continue
    let area = (r1 - r0 + 1) * (c1 - c0 + 1)
    if (reg.anchor.row >= r0 && reg.anchor.row <= r1 && reg.anchor.col >= c0 && reg.anchor.col <= c1) {
      area--
    }
    count += area
  }
  return count
}

const scalar = (value: Value): Operand => ({ range: false, value })
const fail = (code: string): Operand => scalar(error(code))
export function checkArrayBounds(rows: number, cols: number): Value | null {
  if (rows < 0 || cols < 0) return error(ERR.calc)
  if (rows > MAX_ARRAY_DIM || cols > MAX_ARRAY_DIM || rows * cols > MAX_ARRAY_CELLS) return error(ERR.num)
  return null
}
export function arrayOperand(rows: number, cols: number, cells: Value[]): Operand {
  return { range: false, array: { rows, cols, cells } }
}
export function broadcastIdx(idx: number, dim: number): number {
  if (dim === 1) return 0
  return idx < dim ? idx : -1
}

const posKey = (cell: Cell) => cell.row * MAX_COLUMNS + cell.col
function decodePosKey(pos: number): Cell {
  const col = pos % MAX_COLUMNS
  const row = (pos - col) / MAX_COLUMNS
  return { row, col }
}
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

const SPILL_FUNCS = new Set([
  'FILTER', 'SORT', 'SORTBY', 'UNIQUE', 'SEQUENCE', 'TOCOL', 'TOROW',
  'VSTACK', 'HSTACK', 'TAKE', 'DROP', 'CHOOSECOLS', 'CHOOSEROWS',
  'TRANSPOSE', 'FREQUENCY', 'SPLIT', 'TEXTSPLIT', 'XLOOKUP',
  'LET', 'LAMBDA', 'MAP', 'REDUCE', 'SCAN', 'BYROW', 'BYCOL', 'MAKEARRAY',
  'GO', 'PYTHON', 'PY', 'R',
])

const PASSTHROUGH_FUNCS = new Set(['IF', 'IFERROR', 'IFNA', 'IFS', 'SWITCH', 'CHOOSE'])

function isArrayExprNode(n: Node): boolean {
  return n.type === 'range' || maySpillNode(n)
}

function maySpillNode(n: Node): boolean {
  switch (n.type) {
    case 'array':
    case 'spillRef':
    case 'invoke':
    case 'ident':
      return true
    case 'unary':
    case 'percent':
      return isArrayExprNode(n.x)
    case 'binary':
      return isArrayExprNode(n.l) || isArrayExprNode(n.r)
    case 'call':
      if (SPILL_FUNCS.has(n.name)) return true
      if (PASSTHROUGH_FUNCS.has(n.name)) return n.args.some(maySpillNode)
      return !functions[n.name]
  }
  return false
}

function finalizeCellValue(v: Value): Value {
  return v.kind === 'empty' ? num(0) : v
}

function isMultiElement(op: Operand): boolean {
  if (op.array) return true
  if (op.range) return op.ref.empty || refRows(op.ref) > 1 || refCols(op.ref) > 1
  return false
}

function evalUnaryScalar(op: string, v: Value): Value {
  if (v.kind === 'error') return v
  const x = toNumber(v)
  if (typeof x !== 'number') return x
  return num(op === '-' ? -x : x)
}

function evalPercentScalar(v: Value): Value {
  if (v.kind === 'error') return v
  const x = toNumber(v)
  if (typeof x !== 'number') return x
  return num(round15(x / 100))
}

function evalBinaryScalar(op: string, a: Value, b: Value): Value {
  if (a.kind === 'error') return a
  if (b.kind === 'error') return b
  if (op === '&') return text(valueText(a) + valueText(b))
  if (op === '=' || op === '<>' || op === '<' || op === '>' || op === '<=' || op === '>=') {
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
  private spills: (SheetSpills | undefined)[] = []
  private sheetByName = new Map<string, number>()
  private exactLookups = new Map<string, ExactLookupIndex>()
  private lookupHits = new Map<string, number>()
  private directDeps = new Map<number, Set<number>>()
  private ownerDirectDeps = new Map<number, Set<number>>()
  private rangeDepsBySheet = new Map<number, Set<RangeDep>>()
  private ownerRangeDeps = new Map<number, Map<string, RangeDep>>()
  private suppressCallerDepDepth = -1
  private depth = 0
  private lambdaDepth = 0
  private env: LexicalEnv | null = null
  private currentCell: Cell | null = null
  private currentSheet = 0
  private nowFn?: () => Date
  private nowCached: Date | null = null
  private randFn?: () => number
  private _date1904 = false
  private _scriptCache?: Record<string, ScriptResult | undefined>
  private _scriptRunner?: ScriptRunner

  constructor(private sheets: SheetSource[], opts?: EvalOptions) {
    this.rebuildSheetMap()
    if (opts) this.setOptions(opts)
  }

  get date1904(): boolean {
    return this._date1904
  }

  setOptions(opts?: EvalOptions) {
    this.nowFn = opts?.now
    this.randFn = opts?.rand
    this._date1904 = !!opts?.date1904
    this._scriptCache = opts?.scriptCache ?? undefined
    this._scriptRunner = opts?.scriptRunner
    this.nowCached = null
  }

  getScriptCache(): Record<string, ScriptResult | undefined> | undefined {
    return this._scriptCache
  }

  getScriptRunner(): ScriptRunner | undefined {
    return this._scriptRunner
  }

  hasEvalCell(): boolean {
    return this.currentCell !== null
  }

  sheetName(sheet: number): string {
    return this.sheets[sheet]?.name ?? ''
  }

  evalCell(): Cell {
    return this.currentCell ?? { row: 0, col: 0 }
  }

  now(): Date {
    if (this.nowFn) return this.nowFn()
    if (!this.nowCached) this.nowCached = new Date()
    return this.nowCached
  }

  rand(): number {
    return this.randFn ? this.randFn() : Math.random()
  }

  isRowHidden(sheet: number, row: number): boolean {
    const rows = this.sheets[sheet]?.rows
    return !!rows && rows[String(row + 1)] === 0
  }

  trackRangeDep(ref: RangeRef) {
    if (this.stack.length > 0 && this.stack.length !== this.suppressCallerDepDepth) {
      this.addRangeDep(ref.sheet, ref.r, this.stack[this.stack.length - 1])
    }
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
    this.spills = []
    this.exactLookups.clear()
    this.lookupHits.clear()
    this.directDeps.clear()
    this.ownerDirectDeps.clear()
    this.rangeDepsBySheet.clear()
    this.ownerRangeDeps.clear()
    this.nowCached = null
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
    const prevSpills = this.spills[sheet]
    const spillAnchorsToInvalidate: Cell[] = []
    const spillTargetsToInvalidate: Cell[] = []
    if (prevSpills) {
      if (prevSpills.regions.size > 0 || prevSpills.spillErrs.size > 0) {
        for (const reg of prevSpills.regions.values()) spillAnchorsToInvalidate.push(reg.anchor)
        for (const pos of prevSpills.spillErrs) spillAnchorsToInvalidate.push(decodePosKey(pos))
        for (const pos of prevSpills.claims.keys()) spillTargetsToInvalidate.push(decodePosKey(pos))
        this.spills[sheet] = undefined
      } else {
        prevSpills.allEnsured = false
      }
    }
    const index = this.indexes[sheet]
    if (index) {
      let recomputeBounds = false
      let formulaListDirty = false
      for (const { cell, before, after } of changes) {
        const had = !!before
        const has = !!after
        if (isFormula(before) || isFormula(after)) formulaListDirty = true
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
      if (formulaListDirty) {
        index.formulas = index.cells.filter(c => isFormula(this.raw(sheet, c)))
        index.spillCandidatesReady = false
        index.spillCandidates = []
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
    for (const anchor of spillAnchorsToInvalidate) enqueue(key(sheet, anchor))
    for (const target of spillTargetsToInvalidate) enqueue(key(sheet, target))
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
      const targetSp = this.spills[pos.sheet]
      if (targetSp) {
        if (targetSp.regions.size > 0 || targetSp.spillErrs.size > 0) {
          this.spills[pos.sheet] = undefined
          for (const reg of targetSp.regions.values()) enqueue(key(pos.sheet, reg.anchor))
          for (const spPos of targetSp.spillErrs) enqueue(key(pos.sheet, decodePosKey(spPos)))
          for (const spPos of targetSp.claims.keys()) enqueue(key(pos.sheet, decodePosKey(spPos)))
        } else {
          targetSp.allEnsured = false
        }
      }
      const bySheet = this.rangeDepsBySheet.get(pos.sheet)
      if (bySheet) {
        for (const dep of bySheet) {
          if (contains(dep.range, pos)) enqueue(dep.owner)
        }
      }
    }
  }

  private getSpills(sheet: number): SheetSpills {
    let sp = this.spills[sheet]
    if (!sp) {
      sp = {
        claims: new Map(),
        owners: new Map(),
        regions: new Map(),
        regionList: [],
        spillErrs: new Set(),
        minRow: 0,
        minCol: 0,
        maxRow: 0,
        maxCol: 0,
        allEnsured: false,
      }
      this.spills[sheet] = sp
    }
    return sp
  }

  private parseFormulaCached(src: string): Node | Error {
    let root = this.parsed.get(src)
    if (!root) {
      try { root = parseFormula(src) } catch (cause) { root = cause instanceof Error ? cause : new Error(String(cause)) }
      this.parsed.set(src, root)
    }
    return root
  }

  getEnv(): LexicalEnv | null { return this.env }
  setEnv(env: LexicalEnv | null) { this.env = env }

  lookupEnv(name: string): LexicalBinding | null {
    if (!this.env) return null
    const upper = name.toUpperCase()
    for (let cur: LexicalEnv | null = this.env; cur; cur = cur.parent) {
      const b = cur.bindings.get(upper)
      if (b) return b
    }
    return null
  }

  invokeLambda(callSheet: number, fn: LambdaVal, argNodes: Node[]): Operand {
    if (this.lambdaDepth >= MAX_LAMBDA_DEPTH) return fail(ERR.num)
    if (argNodes.length > fn.params.length) return fail(ERR.value)
    const callEnv: LexicalEnv = { parent: fn.env, bindings: new Map() }
    for (let i = 0; i < fn.params.length; i++) {
      const param = fn.params[i]
      if (i >= argNodes.length || argNodes[i].type === 'empty') {
        callEnv.bindings.set(param, { op: { range: false, value: EMPTY, omitted: true }, omitted: true })
      } else {
        const val = this.eval(callSheet, argNodes[i])
        callEnv.bindings.set(param, { op: { ...val, omitted: false } as Operand, omitted: false })
      }
    }
    this.lambdaDepth++
    const prevEnv = this.env
    this.env = callEnv
    try {
      return this.eval(fn.sheet, fn.body)
    } finally {
      this.env = prevEnv
      this.lambdaDepth--
    }
  }

  invokeLambdaOps(fn: LambdaVal, argOps: Operand[]): Operand {
    if (this.lambdaDepth >= MAX_LAMBDA_DEPTH) return fail(ERR.num)
    if (argOps.length > fn.params.length) return fail(ERR.value)
    const callEnv: LexicalEnv = { parent: fn.env, bindings: new Map() }
    for (let i = 0; i < fn.params.length; i++) {
      const param = fn.params[i]
      if (i >= argOps.length) {
        callEnv.bindings.set(param, { op: { range: false, value: EMPTY, omitted: true }, omitted: true })
      } else {
        const op = argOps[i]
        callEnv.bindings.set(param, { op, omitted: !!op.omitted })
      }
    }
    this.lambdaDepth++
    const prevEnv = this.env
    this.env = callEnv
    try {
      return this.eval(fn.sheet, fn.body)
    } finally {
      this.env = prevEnv
      this.lambdaDepth--
    }
  }

  spillCandidates(sheet: number): Cell[] {
    const idx = this.index(sheet)
    if (idx.spillCandidatesReady) return idx.spillCandidates
    idx.spillCandidatesReady = true
    if (idx.formulas.length === 0) return idx.spillCandidates
    for (const cell of idx.formulas) {
      const raw = this.raw(sheet, cell)
      if (!isFormula(raw)) continue
      const root = this.parseFormulaCached(raw.slice(1))
      if (!(root instanceof Error) && maySpillNode(root)) {
        idx.spillCandidates.push(cell)
      }
    }
    return idx.spillCandidates
  }

  hasSpillCandidates(sheet: number): boolean {
    if (sheet < 0 || sheet >= this.sheets.length) return false
    return this.spillCandidates(sheet).length > 0
  }

  ensureSpillsUpTo(sheet: number, maxRow: number, maxCol: number) {
    if (this.spills[sheet]?.allEnsured) return
    const cands = this.spillCandidates(sheet)
    if (cands.length === 0) return
    const prevSuppress = this.suppressCallerDepDepth
    this.suppressCallerDepDepth = this.stack.length
    let allDone = true
    try {
      for (const cand of cands) {
        if (cand.row > maxRow) {
          allDone = false
          break
        }
        if (cand.col > maxCol) {
          allDone = false
          continue
        }
        const id = key(sheet, cand)
        if (this.values.has(id)) continue
        if (this.active.has(id)) {
          allDone = false
          continue
        }
        this.value(sheet, cand)
        if (!this.values.has(id)) allDone = false
      }
    } finally {
      this.suppressCallerDepDepth = prevSuppress
    }
    if (allDone) {
      this.getSpills(sheet).allEnsured = true
    }
  }

  usedExtent(sheet: number): { rows: number; cols: number } {
    const idx = this.index(sheet)
    if (this.spillCandidates(sheet).length > 0) {
      this.ensureSpillsUpTo(sheet, MAX_ROWS - 1, MAX_COLUMNS - 1)
    }
    const sp = this.spills[sheet]
    return {
      rows: Math.max(idx.rows, sp?.maxRow ?? 0),
      cols: Math.max(idx.cols, sp?.maxCol ?? 0),
    }
  }

  evaluateSheet(sheet: number): Record<string, Value> {
    const result: Record<string, Value> = {}
    for (const cell of this.index(sheet).cells) {
      result[cellRef(cell)] = this.value(sheet, cell)
    }
    const sp = this.spills[sheet]
    if (sp) {
      for (const [pos, v] of sp.claims) {
        result[cellRef(decodePosKey(pos))] = v
      }
    }
    return result
  }

  private commitSpill(sheet: number, anchor: Cell, arr: ArrayVal): Value {
    const sp = this.getSpills(sheet)
    const anchorPos = posKey(anchor)
    if (arr.rows <= 0 || arr.cols <= 0) return error(ERR.calc)
    if (anchor.row + arr.rows > MAX_ROWS || anchor.col + arr.cols > MAX_COLUMNS) {
      sp.spillErrs.add(anchorPos)
      return error(ERR.spill)
    }
    const endRow = anchor.row + arr.rows - 1
    const endCol = anchor.col + arr.cols - 1

    // Evaluate earlier spill candidates in deterministic row-major order that
    // could claim a cell inside this footprint.
    const cands = this.spillCandidates(sheet)
    const prevSuppress = this.suppressCallerDepDepth
    this.suppressCallerDepDepth = this.stack.length
    try {
      for (const cand of cands) {
        if (cand.row > anchor.row || (cand.row === anchor.row && cand.col >= anchor.col)) break
        if (cand.row > endRow || cand.col > endCol) continue
        const id = key(sheet, cand)
        if (this.values.has(id) || this.active.has(id)) continue
        this.value(sheet, cand)
      }
    } finally {
      this.suppressCallerDepDepth = prevSuppress
    }

    for (let dr = 0; dr < arr.rows; dr++) {
      for (let dc = 0; dc < arr.cols; dc++) {
        if (dr === 0 && dc === 0) continue
        const target = { row: anchor.row + dr, col: anchor.col + dc }
        if (this.raw(sheet, target)) {
          sp.spillErrs.add(anchorPos)
          return error(ERR.spill)
        }
        if (sp.owners.has(posKey(target))) {
          sp.spillErrs.add(anchorPos)
          return error(ERR.spill)
        }
      }
    }

    const rng: Range = { start: anchor, end: { row: endRow, col: endCol } }
    const existing = sp.regions.get(anchorPos)
    if (existing) {
      existing.anchor = anchor
      existing.rng = rng
      existing.arr = arr
      let minR = sp.regionList[0].rng.start.row
      let minC = sp.regionList[0].rng.start.col
      let maxR = sp.regionList[0].rng.end.row + 1
      let maxC = sp.regionList[0].rng.end.col + 1
      for (let i = 1; i < sp.regionList.length; i++) {
        const reg = sp.regionList[i]
        if (reg.rng.start.row < minR) minR = reg.rng.start.row
        if (reg.rng.start.col < minC) minC = reg.rng.start.col
        if (reg.rng.end.row + 1 > maxR) maxR = reg.rng.end.row + 1
        if (reg.rng.end.col + 1 > maxC) maxC = reg.rng.end.col + 1
      }
      sp.minRow = minR
      sp.minCol = minC
      sp.maxRow = maxR
      sp.maxCol = maxC
    } else {
      const reg: SpillRegion = { anchor, rng, arr }
      sp.regions.set(anchorPos, reg)
      if (sp.regionList.length === 0) {
        sp.minRow = anchor.row
        sp.minCol = anchor.col
      } else {
        if (anchor.row < sp.minRow) sp.minRow = anchor.row
        if (anchor.col < sp.minCol) sp.minCol = anchor.col
      }
      sp.regionList.push(reg)
      if (endRow + 1 > sp.maxRow) sp.maxRow = endRow + 1
      if (endCol + 1 > sp.maxCol) sp.maxCol = endCol + 1
    }
    for (let dr = 0; dr < arr.rows; dr++) {
      for (let dc = 0; dc < arr.cols; dc++) {
        if (dr === 0 && dc === 0) continue
        const target = { row: anchor.row + dr, col: anchor.col + dc }
        const p = posKey(target)
        const v = finalizeCellValue(arr.cells[dr * arr.cols + dc])
        sp.claims.set(p, v)
        sp.owners.set(p, anchor)
        this.values.set(key(sheet, target), v)
      }
    }
    return finalizeCellValue(arr.cells[0])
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
    if (!raw) {
      const sp = this.spills[sheet]
      const p = posKey(cell)
      const claimed = sp?.claims.get(p)
      if (claimed) return claimed
      if (this.spillCandidates(sheet).length > 0) {
        this.ensureSpillsUpTo(sheet, cell.row, cell.col)
        const after = this.spills[sheet]?.claims.get(p)
        if (after) return after
      }
      return EMPTY
    }
    if (!isFormula(raw)) {
      const value = parseInput(raw)
      this.values.set(id, value)
      return value
    }
    // Not cached: asked for directly, this cell may well evaluate.
    if (this.stack.length >= MAX_EVAL_DEPTH) return error(ERR.ref)
    this.active.set(id, this.stack.length)
    this.stack.push(id)
    const prevCell = this.currentCell
    const prevSheet = this.currentSheet
    const prevEnv = this.env
    this.currentCell = cell
    this.currentSheet = sheet
    this.env = null
    let value: Value
    try {
      value = this.formulaForCell(sheet, cell, raw.slice(1))
    } catch (cause) {
      // A webview with a small call stack can run out before the bounds do.
      if (!(cause instanceof RangeError) || this.stack.length > 1) throw cause
      value = error(ERR.ref)
      this.depth = 0
      this.lambdaDepth = 0
      this.stack.length = 1
      this.active.clear()
      this.active.set(id, 0)
    } finally {
      this.env = prevEnv
      this.currentCell = prevCell
      this.currentSheet = prevSheet
    }
    this.stack.pop()
    this.active.delete(id)
    if (this.cycle.has(id)) value = error(ERR.cycle)
    this.values.set(id, value)
    return value
  }

  private formulaForCell(sheet: number, cell: Cell, src: string): Value {
    const root = this.parseFormulaCached(src)
    if (root instanceof Error) return error(ERR.parse)
    const op = this.eval(sheet, root)
    const id = key(sheet, cell)
    if (this.cycle.has(id)) return error(ERR.cycle)
    if (op.lambda) return error(ERR.calc)
    if (op.array) {
      if (op.array.rows === 0 || op.array.cols === 0) return error(ERR.calc)
      if (op.array.rows === 1 && op.array.cols === 1) return finalizeCellValue(op.array.cells[0])
      return this.commitSpill(sheet, cell, op.array)
    }
    if (op.range) {
      if (op.ref.spill && (refRows(op.ref) > 1 || refCols(op.ref) > 1)) {
        const arr = this.rangeToArray(op.ref)
        if ('kind' in arr) return arr
        return this.commitSpill(sheet, cell, arr)
      }
      return finalizeCellValue(this.rangeScalar(op.ref))
    }
    return finalizeCellValue(op.value)
  }

  /** Evaluates formula text (without "=") from a sheet. */
  formula(sheet: number, src: string): Value {
    const root = this.parseFormulaCached(src)
    if (root instanceof Error) return error(ERR.parse)
    const op = this.eval(sheet, root)
    if (op.lambda) return error(ERR.calc)
    if (op.array) {
      if (op.array.cells.length === 0) return error(ERR.calc)
      return finalizeCellValue(op.array.cells[0])
    }
    if (op.range) return finalizeCellValue(this.rangeScalar(op.ref))
    return finalizeCellValue(op.value)
  }

  index(sheet: number): SheetIndex {
    let index = this.indexes[sheet]
    if (!index) {
      index = { cells: [], formulas: [], spillCandidatesReady: false, spillCandidates: [], rows: 0, cols: 0 }
      const rawMap = this.sheets[sheet]?.cells ?? {}
      for (const [ref, raw] of Object.entries(rawMap)) {
        if (!raw) continue
        const parsed = parseRef(ref)
        if (!parsed) continue
        index.cells.push(parsed.cell)
        index.rows = Math.max(index.rows, parsed.cell.row + 1)
        index.cols = Math.max(index.cols, parsed.cell.col + 1)
      }
      index.cells.sort((a, b) => a.row - b.row || a.col - b.col)
      for (const c of index.cells) {
        if (isFormula(this.raw(sheet, c))) index.formulas.push(c)
      }
      this.indexes[sheet] = index
    }
    return index
  }

  rangeToArray(r: RangeRef): ArrayVal | Value {
    if (r.empty) return { rows: 0, cols: 0, cells: [] }
    const rows = refRows(r)
    const cols = refCols(r)
    const boundErr = checkArrayBounds(rows, cols)
    if (boundErr) return boundErr
    const cells: Value[] = new Array(rows * cols).fill(EMPTY)
    this.eachCell(r, (cell, v) => {
      const dr = cell.row - r.r.start.row
      const dc = cell.col - r.r.start.col
      cells[dr * cols + dc] = v
    })
    return { rows, cols, cells }
  }

  operandToArray(op: Operand): ArrayVal | Value {
    if (op.lambda) return error(ERR.value)
    if (op.array) return op.array
    if (op.range) return this.rangeToArray(op.ref)
    return { rows: 1, cols: 1, cells: [op.value] }
  }

  operandToScalarCell(op: Operand): Value {
    if (op.lambda) return error(ERR.calc)
    if (op.array) return op.array.rows === 1 && op.array.cols === 1 ? op.array.cells[0] : error(ERR.calc)
    if (op.range) return refRows(op.ref) === 1 && refCols(op.ref) === 1 ? this.at(op.ref, 0, 0) : error(ERR.calc)
    return op.value
  }

  extractScalar(op: Operand): Value {
    if (op.lambda) return error(ERR.calc)
    if (op.array) return op.array.rows === 1 && op.array.cols === 1 ? op.array.cells[0] : error(ERR.value)
    if (op.range) return this.rangeScalar(op.ref)
    return op.value
  }

  at(r: RangeRef, row: number, col: number): Value {
    return this.value(r.sheet, { row: r.r.start.row + row, col: r.r.start.col + col })
  }

  private rangeScalar(r: RangeRef): Value {
    return refRows(r) === 1 && refCols(r) === 1 ? this.at(r, 0, 0) : error(ERR.value)
  }

  /** Visits the non-empty cells of a range in row order with cell coordinates. */
  eachCell(r: RangeRef, fn: (cell: Cell, v: Value) => boolean | void) {
    if (r.empty) return
    if (r.r.start.row === r.r.end.row && r.r.start.col === r.r.end.col) {
      const cell = r.r.start
      if (this.raw(r.sheet, cell)) {
        fn(cell, this.value(r.sheet, cell))
        return
      }
      if (this.spillCandidates(r.sheet).length > 0) {
        const v = this.value(r.sheet, cell)
        if (v.kind !== 'empty') fn(cell, v)
      }
      return
    }
    if (this.spillCandidates(r.sheet).length > 0) {
      this.ensureSpillsUpTo(r.sheet, r.r.end.row, r.r.end.col)
    }
    const sp = this.spills[r.sheet]
    const startRow = r.r.start.row
    const startCol = r.r.start.col
    if (sp && sp.regionList.length > 0) {
      const idx = this.index(r.sheet)
      const endRow = Math.min(r.r.end.row, Math.max(idx.rows, sp.maxRow) - 1)
      const endCol = Math.min(r.r.end.col, Math.max(idx.cols, sp.maxCol) - 1)
      if (endRow < startRow || endCol < startCol) return
      const hits = collectSpillHits(sp, startRow, endRow, startCol, endCol)
      if (hits) {
        this.eachCellWithSpills(r.sheet, idx, startRow, endRow, startCol, endCol, hits, fn)
        return
      }
    }
    const idx = this.index(r.sheet)
    const endRow = Math.min(r.r.end.row, idx.rows - 1)
    const endCol = Math.min(r.r.end.col, idx.cols - 1)
    if (endRow < startRow || endCol < startCol) return
    const area = (endRow - startRow + 1) * (endCol - startCol + 1)
    if (area <= 32) {
      for (let row = startRow; row <= endRow; row++) {
        for (let col = startCol; col <= endCol; col++) {
          const cell = { row, col }
          if (!this.raw(r.sheet, cell)) continue
          if (fn(cell, this.value(r.sheet, cell)) === false) return
        }
      }
      return
    }
    const cells = idx.cells
    for (let i = lowerBoundRow(cells, startRow); i < cells.length; i++) {
      const cell = cells[i]
      if (cell.row > endRow) break
      if (cell.col >= startCol && cell.col <= endCol) {
        if (fn(cell, this.value(r.sheet, cell)) === false) return
      }
    }
  }

  private eachCellWithSpills(
    sheet: number,
    idx: SheetIndex,
    startRow: number,
    endRow: number,
    startCol: number,
    endCol: number,
    hits: ClippedSpill[],
    fn: (cell: Cell, v: Value) => boolean | void,
  ) {
    const cells = idx.cells
    let bi = lowerBoundRow(cells, startRow)
    const nextBase = (): Cell | null => {
      while (bi < cells.length) {
        const c = cells[bi]
        if (c.row > endRow) return null
        if (c.col >= startCol && c.col <= endCol) return c
        bi++
      }
      return null
    }

    // Fast path for a single intersecting spill region.
    if (hits.length === 1) {
      const h = hits[0]
      let sr = h.r0
      let sc = h.c0
      let hasSpill = true
      if (sr === h.anchor.row && sc === h.anchor.col) {
        if (sc < h.c1) sc++
        else if (sr < h.r1) { sr++; sc = h.c0 }
        else hasSpill = false
      }
      const advanceSpill = () => {
        while (true) {
          if (sc < h.c1) sc++
          else if (sr < h.r1) { sr++; sc = h.c0 }
          else { hasSpill = false; return }
          if (sr !== h.anchor.row || sc !== h.anchor.col) return
        }
      }
      while (true) {
        const bc = nextBase()
        if (!bc && !hasSpill) return
        if (!hasSpill || (bc && (bc.row < sr || (bc.row === sr && bc.col < sc)))) {
          bi++
          if (fn(bc!, this.value(sheet, bc!)) === false) return
          continue
        }
        if (bc && bc.row === sr && bc.col === sc) bi++
        const cell: Cell = { row: sr, col: sc }
        advanceSpill()
        if (fn(cell, this.value(sheet, cell)) === false) return
      }
    }

    // General path for multiple intersecting spill regions: row sweep-line.
    hits.sort((a, b) => a.r0 - b.r0 || a.c0 - b.c0)
    const active: ClippedSpill[] = [] // maintained sorted by c0 ascending
    let nextHit = 0
    let curRow = startRow

    while (true) {
      let n = 0
      for (let i = 0; i < active.length; i++) {
        if (active[i].r1 >= curRow) active[n++] = active[i]
      }
      active.length = n

      let bc = nextBase()
      let row: number
      if (active.length > 0) {
        row = curRow
      } else if (bc && nextHit < hits.length) {
        row = bc.row < hits[nextHit].r0 ? bc.row : hits[nextHit].r0
      } else if (bc) {
        row = bc.row
      } else if (nextHit < hits.length) {
        row = hits[nextHit].r0
      } else {
        return
      }

      while (nextHit < hits.length && hits[nextHit].r0 <= row) {
        const h = hits[nextHit++]
        if (h.r1 < row) continue
        let pos = active.length
        active.push(h)
        while (pos > 0 && active[pos - 1].c0 > h.c0) {
          active[pos] = active[pos - 1]
          pos--
        }
        active[pos] = h
      }

      let lastCol = -1
      let ai = 0
      let sc = 0
      let hasSpillCol = false
      const nextSpillCol = () => {
        while (ai < active.length) {
          const h = active[ai]
          if (!hasSpillCol) {
            sc = h.c0
            if (sc <= lastCol) sc = lastCol + 1
            hasSpillCol = true
          } else {
            sc++
          }
          if (row === h.anchor.row && sc === h.anchor.col) sc++
          if (sc <= h.c1) return
          ai++
          hasSpillCol = false
        }
        hasSpillCol = false
      }
      nextSpillCol()

      while (true) {
        bc = nextBase()
        const baseOnRow = bc !== null && bc.row === row
        if (!baseOnRow && !hasSpillCol) break
        if (!hasSpillCol || (baseOnRow && bc!.col < sc)) {
          bi++
          if (bc!.col > lastCol) {
            lastCol = bc!.col
            if (fn(bc!, this.value(sheet, bc!)) === false) return
          }
          continue
        }
        if (baseOnRow && bc!.col === sc) bi++
        const col = sc
        lastCol = col
        nextSpillCol()
        const cell: Cell = { row, col }
        if (fn(cell, this.value(sheet, cell)) === false) return
      }

      curRow = row + 1
    }
  }

  /** Visits populated cells in row order with raw input BEFORE evaluating them. */
  eachPopulatedCell(r: RangeRef, fn: (cell: Cell, raw: string) => boolean | void) {
    if (r.empty) return
    const area = (r.r.end.row - r.r.start.row + 1) * (r.r.end.col - r.r.start.col + 1)
    if (area <= 32) {
      for (let row = r.r.start.row; row <= r.r.end.row; row++) {
        for (let col = r.r.start.col; col <= r.r.end.col; col++) {
          const cell = { row, col }
          const raw = this.raw(r.sheet, cell)
          if (!raw) continue
          if (fn(cell, raw) === false) return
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
        const raw = this.raw(r.sheet, cell)
        if (!raw) continue
        if (fn(cell, raw) === false) return
      }
    }
  }

  /** Visits the non-empty cells of a range in row order. */
  each(r: RangeRef, fn: (v: Value) => boolean | void) {
    this.eachCell(r, (_cell, v) => fn(v))
  }

  /** Estimates populated cell count in a range without evaluating formulas. */
  rangeEstimate(r: RangeRef): number {
    if (r.empty) return 0
    if (this.spillCandidates(r.sheet).length > 0) {
      this.ensureSpillsUpTo(r.sheet, r.r.end.row, r.r.end.col)
    }
    const idx = this.index(r.sheet)
    const sp = this.spills[r.sheet]
    const endRow = Math.min(r.r.end.row, Math.max(idx.rows, sp?.maxRow ?? 0) - 1)
    const endCol = Math.min(r.r.end.col, Math.max(idx.cols, sp?.maxCol ?? 0) - 1)
    if (endRow < r.r.start.row || endCol < r.r.start.col) return 0
    const lo = lowerBoundRow(idx.cells, r.r.start.row)
    const hi = lowerBoundRow(idx.cells, endRow + 1)
    const span = (hi - lo) + spillOverlapCount(sp, r.r.start.row, endRow, r.r.start.col, endCol)
    const area = (endRow - r.r.start.row + 1) * (endCol - r.r.start.col + 1)
    return Math.min(area, span)
  }

  /** Populated 0-based offsets of a 1D vector in ascending order. */
  vectorPositions(range: RangeRef, vertical: boolean): number[] {
    if (range.empty) return []
    if (this.spillCandidates(range.sheet).length > 0) {
      this.ensureSpillsUpTo(range.sheet, range.r.end.row, range.r.end.col)
    }
    const sp = this.spills[range.sheet]
    if (sp && sp.regionList.length > 0) {
      const endRow = vertical ? range.r.end.row : range.r.start.row
      const endCol = vertical ? range.r.start.col : range.r.end.col
      if (collectSpillHits(sp, range.r.start.row, endRow, range.r.start.col, endCol)) {
        const positions: number[] = []
        this.eachCell(range, cell => {
          positions.push(vertical ? cell.row - range.r.start.row : cell.col - range.r.start.col)
        })
        return positions
      }
    }
    const idx = this.index(range.sheet)
    const cells = idx.cells
    const positions: number[] = []
    if (vertical) {
      const col = range.r.start.col
      const startRow = range.r.start.row
      const endRow = Math.min(range.r.end.row, idx.rows - 1)
      if (endRow < startRow) return []
      for (let i = lowerBoundRow(cells, startRow); i < cells.length; i++) {
        const cell = cells[i]
        if (cell.row > endRow) break
        if (cell.col === col) positions.push(cell.row - startRow)
      }
      return positions
    }
    const row = range.r.start.row
    const startCol = range.r.start.col
    const endCol = Math.min(range.r.end.col, idx.cols - 1)
    if (endCol < startCol) return []
    for (let i = lowerBoundRow(cells, row); i < cells.length; i++) {
      const cell = cells[i]
      if (cell.row > row) break
      if (cell.col >= startCol && cell.col <= endCol) positions.push(cell.col - startCol)
    }
    return positions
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
      case 'ident': {
        const b = this.lookupEnv(n.name)
        if (b) return { ...b.op, omitted: b.omitted } as Operand
        return fail(ERR.name)
      }
      case 'ref': {
        const target = this.sheetIndex(sheet, n.sheet)
        if (target < 0) return fail(ERR.ref)
        return { range: true, ref: { sheet: target, r: { start: n.cell, end: n.cell }, empty: false } }
      }
      case 'spillRef': {
        const target = this.sheetIndex(sheet, n.sheet)
        if (target < 0) return fail(ERR.ref)
        if (!this.raw(target, n.cell)) return fail(ERR.ref)
        const anchorVal = this.value(target, n.cell)
        if (anchorVal.kind === 'error' && (anchorVal.text === ERR.spill || anchorVal.text === ERR.cycle)) {
          return scalar(anchorVal)
        }
        const sp = this.spills[target]
        const reg = sp?.regions.get(posKey(n.cell))
        const rng = reg ? reg.rng : { start: n.cell, end: n.cell }
        if (this.stack.length > 0 && this.stack.length !== this.suppressCallerDepDepth) {
          this.addRangeDep(target, rng, this.stack[this.stack.length - 1])
        }
        return { range: true, ref: { sheet: target, r: rng, empty: false, spill: true } }
      }
      case 'range': {
        const target = this.sheetIndex(sheet, n.sheet)
        if (target < 0) return fail(ERR.ref)
        if (this.stack.length > 0 && this.stack.length !== this.suppressCallerDepDepth) {
          this.addRangeDep(target, n.range, this.stack[this.stack.length - 1])
        }
        const r = { start: { ...n.range.start }, end: { ...n.range.end } }
        if (n.whole) {
          if (this.spillCandidates(target).length > 0) {
            this.ensureSpillsUpTo(target, r.end.row, r.end.col)
          }
          const index = this.index(target)
          const sp = this.spills[target]
          const maxR = Math.max(index.rows, sp?.maxRow ?? 0)
          const maxC = Math.max(index.cols, sp?.maxCol ?? 0)
          r.end.row = Math.min(r.end.row, maxR - 1)
          r.end.col = Math.min(r.end.col, maxC - 1)
          if (r.end.row < r.start.row || r.end.col < r.start.col) {
            return { range: true, ref: { sheet: target, r: n.range, empty: true } }
          }
        }
        return { range: true, ref: { sheet: target, r, empty: false } }
      }
      case 'array': {
        const boundErr = checkArrayBounds(n.rows, n.cols)
        if (boundErr) return scalar(boundErr)
        const cells: Value[] = new Array(n.items.length)
        for (let i = 0; i < n.items.length; i++) {
          const op = this.eval(sheet, n.items[i])
          if (op.lambda) return fail(ERR.calc)
          if (op.array) {
            if (op.array.rows === 1 && op.array.cols === 1) cells[i] = op.array.cells[0]
            else return fail(ERR.value)
          } else if (op.range) {
            cells[i] = this.rangeScalar(op.ref)
          } else {
            cells[i] = op.value
          }
        }
        return arrayOperand(n.rows, n.cols, cells)
      }
      case 'unary': {
        const op = this.eval(sheet, n.x)
        if (op.lambda) return fail(ERR.value)
        if (isMultiElement(op)) {
          const arr = this.operandToArray(op)
          if ('kind' in arr) return scalar(arr)
          if (arr.rows === 0 || arr.cols === 0) return fail(ERR.value)
          return arrayOperand(arr.rows, arr.cols, arr.cells.map(v => evalUnaryScalar(n.op, v)))
        }
        return scalar(evalUnaryScalar(n.op, this.extractScalar(op)))
      }
      case 'percent': {
        const op = this.eval(sheet, n.x)
        if (op.lambda) return fail(ERR.value)
        if (isMultiElement(op)) {
          const arr = this.operandToArray(op)
          if ('kind' in arr) return scalar(arr)
          if (arr.rows === 0 || arr.cols === 0) return fail(ERR.value)
          return arrayOperand(arr.rows, arr.cols, arr.cells.map(v => evalPercentScalar(v)))
        }
        return scalar(evalPercentScalar(this.extractScalar(op)))
      }
      case 'binary': return this.evalBinary(sheet, n.op, n.l, n.r)
      case 'call': {
        const b = this.lookupEnv(n.name)
        if (b && b.op.lambda) return this.invokeLambda(sheet, b.op.lambda, n.args)
        const fn = functions[normalizeFunctionName(n.name)]
        if (fn) return fn(this, sheet, n.args)
        if (b) {
          if (!b.op.range && !b.op.array && !b.op.lambda && b.op.value.kind === 'error') return b.op
          return fail(ERR.value)
        }
        return fail(ERR.name)
      }
      case 'invoke': {
        const callee = this.eval(sheet, n.callee)
        if (callee.lambda) return this.invokeLambda(sheet, callee.lambda, n.args)
        if (!callee.range && !callee.array && callee.value.kind === 'error') return callee
        return fail(ERR.value)
      }
    }
  }

  scalarOf(sheet: number, n: Node): Value {
    return this.extractScalar(this.eval(sheet, n))
  }

  private evalBinary(sheet: number, op: string, l: Node, r: Node): Operand {
    const left = this.eval(sheet, l)
    const right = this.eval(sheet, r)
    if (left.lambda || right.lambda) return fail(ERR.value)
    if (!isMultiElement(left) && !isMultiElement(right)) {
      return scalar(evalBinaryScalar(op, this.extractScalar(left), this.extractScalar(right)))
    }
    const la = this.operandToArray(left)
    if ('kind' in la) return scalar(la)
    const ra = this.operandToArray(right)
    if ('kind' in ra) return scalar(ra)
    if (la.rows === 0 || la.cols === 0 || ra.rows === 0 || ra.cols === 0) return fail(ERR.value)
    const outRows = Math.max(la.rows, ra.rows)
    const outCols = Math.max(la.cols, ra.cols)
    const boundErr = checkArrayBounds(outRows, outCols)
    if (boundErr) return scalar(boundErr)
    const cells: Value[] = new Array(outRows * outCols)
    for (let row = 0; row < outRows; row++) {
      const lr = broadcastIdx(row, la.rows)
      const rr = broadcastIdx(row, ra.rows)
      for (let col = 0; col < outCols; col++) {
        const lc = broadcastIdx(col, la.cols)
        const rc = broadcastIdx(col, ra.cols)
        if (lr < 0 || lc < 0 || rr < 0 || rc < 0) {
          cells[row * outCols + col] = error(ERR.na)
          continue
        }
        cells[row * outCols + col] = evalBinaryScalar(op, la.cells[lr * la.cols + lc], ra.cells[rr * ra.cols + rc])
      }
    }
    return arrayOperand(outRows, outCols, cells)
  }

  rangeArg(sheet: number, n: Node): RangeRef | Value {
    const value = this.eval(sheet, n)
    if (!value.range) {
      if (!value.array && !value.lambda && value.value.kind === 'error') return value.value
      return error(ERR.value)
    }
    return value.ref
  }

  sparseRows(r: RangeRef): RangeRef {
    if (r.empty) return r
    if (this.spillCandidates(r.sheet).length > 0) {
      this.ensureSpillsUpTo(r.sheet, r.r.end.row, r.r.end.col)
    }
    const index = this.index(r.sheet)
    const maxR = Math.max(index.rows, this.spills[r.sheet]?.maxRow ?? 0)
    if (r.r.end.row >= maxR) {
      return { ...r, r: { start: r.r.start, end: { row: Math.max(r.r.start.row, maxR - 1), col: r.r.end.col } } }
    }
    return r
  }
}

// ---------------------------------------------------------------- functions

export type Fn = (e: Evaluator, sheet: number, args: Node[]) => Operand
export interface Criteria { op: string; number?: number; boolean?: boolean; text: string; pattern?: RegExp }

export interface FormulaRuntime {
  ERR: typeof ERR
  EMPTY: Value
  num: typeof num
  text: typeof text
  bool: typeof bool
  error: typeof error
  scalar: typeof scalar
  fail: typeof fail
  isValue: typeof isValue
  arity: typeof arity
  numberArg: typeof numberArg
  textArg: typeof textArg
  numbers: typeof numbers
  toNumber: typeof toNumber
  toBool: typeof toBool
  parseCriteria: typeof parseCriteria
  matches: typeof matches
  refRows: typeof refRows
  refCols: typeof refCols
  round15: typeof round15
  roundTo: typeof roundTo
  numberResult: typeof numberResult
  valueText: typeof valueText
  numberText: typeof numberText
  parseNumber: typeof parseNumber
  compareValues: typeof compareValues
  typeRank: typeof typeRank
  approximate: typeof approximate
  wildcard: typeof wildcard
  tokenize: typeof tokenize
  normalizeFunctionName: typeof normalizeFunctionName
  checkArrayBounds: typeof checkArrayBounds
  arrayOperand: typeof arrayOperand
  broadcastIdx: typeof broadcastIdx
}

const isValue = (x: RangeRef | Value): x is Value => 'kind' in x
const arity = (args: Node[], least: number, most: number) => args.length >= least && (most < 0 || args.length <= most)

function numbers(e: Evaluator, sheet: number, args: Node[]): number[] | Value {
  const result: number[] = []
  for (const arg of args) {
    const value = e.eval(sheet, arg)
    if (value.lambda) return error(ERR.value)
    if (value.array) {
      for (const v of value.array.cells) {
        if (v.kind === 'number') result.push(v.num)
        else if (v.kind === 'error') return v
      }
      continue
    }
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
  let failure: Value | null = null
  const startRow = sum.r.start.row
  const startCol = sum.r.start.col
  e.eachCell(sum, (cell, v) => {
    const row = cell.row - startRow
    const col = cell.col - startCol
    for (let i = 0; i < tests.length; i++) {
      if (row >= refRows(tests[i]) || col >= refCols(tests[i]) || !matches(conditions[i], e.at(tests[i], row, col))) {
        return
      }
    }
    if (v.kind === 'error') { failure = v; return false }
    if (v.kind === 'number') result += v.num
  })
  if (failure) return failure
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
      if (value.lambda) return fail(ERR.value)
      if (value.array) {
        for (const v of value.array.cells) {
          if (!take(v, true)) break
        }
      } else if (value.range) e.each(value.ref, v => take(v, true))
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
      if (value.array) {
        for (const v of value.array.cells) if (v.kind === 'number') count++
        continue
      }
      if (value.range) {
        e.each(value.ref, v => { if (v.kind === 'number') count++ })
        continue
      }
      if (value.lambda) continue
      const v = value.value
      if (v.kind === 'number' || v.kind === 'bool' || (v.kind === 'text' && parseNumber(v.text) !== null)) count++
    }
    return scalar(num(count))
  },
  COUNTA: (e, sheet, args) => {
    let count = 0
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.array) {
        for (const v of value.array.cells) if (v.kind !== 'empty') count++
      } else if (value.range) e.each(value.ref, v => { if (v.kind !== 'empty') count++ })
      else if (value.lambda || value.value.kind !== 'empty') count++
    }
    return scalar(num(count))
  },
  IF: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const condition = e.scalarOf(sheet, args[0])
    if (condition.kind === 'error') return scalar(condition)
    const truth = toBool(condition)
    if (typeof truth !== 'boolean') return scalar(truth)
    if (truth) return e.eval(sheet, args[1])
    return args.length < 3 ? scalar(bool(false)) : e.eval(sheet, args[2])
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
    const op = e.eval(sheet, args[0])
    if (op.array) {
      if (!op.array.cells.some(v => v.kind === 'error')) return op
      const fb = e.scalarOf(sheet, args[1])
      return arrayOperand(op.array.rows, op.array.cols, op.array.cells.map(v => v.kind === 'error' ? fb : v))
    }
    const v = e.extractScalar(op)
    return v.kind === 'error' ? e.eval(sheet, args[1]) : op
  },
  CONCAT: (e, sheet, args) => {
    let out = ''
    for (const arg of args) {
      const value = e.eval(sheet, arg)
      if (value.lambda) return fail(ERR.value)
      if (value.array) {
        for (const v of value.array.cells) {
          if (v.kind === 'error') return scalar(v)
          out += valueText(v)
        }
        continue
      }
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
    const src = e.eval(sheet, args[0])
    if (src.lambda) return fail(ERR.value)
    if (!src.range && !src.array && src.value.kind === 'error') return src
    const row = numberArg(e, sheet, args[1])
    if (typeof row !== 'number') return scalar(row)
    let col = 0
    if (args.length === 3 && args[2].type !== 'empty') {
      const c = numberArg(e, sheet, args[2])
      if (typeof c !== 'number') return scalar(c)
      col = c
    }
    const rows = src.range ? refRows(src.ref) : src.array ? src.array.rows : 1
    const cols = src.range ? refCols(src.ref) : src.array ? src.array.cols : 1
    let r = Math.floor(row)
    let c = Math.floor(col)
    if (args.length === 2 && rows === 1 && cols > 1) { c = r; r = 1 }
    if (c === 0 && cols === 1) c = 1
    if (r === 0 && rows === 1) r = 1
    if (r === 0 && c >= 1 && c <= cols) {
      if (src.range) {
        const colRange: RangeRef = {
          sheet: src.ref.sheet,
          empty: src.ref.empty,
          r: {
            start: { row: src.ref.r.start.row, col: src.ref.r.start.col + c - 1 },
            end: { row: src.ref.r.end.row, col: src.ref.r.start.col + c - 1 },
          },
        }
        const arr = e.rangeToArray(colRange)
        return 'kind' in arr ? scalar(arr) : { range: false, array: arr }
      }
      if (src.array) {
        const cells: Value[] = new Array(rows)
        for (let i = 0; i < rows; i++) cells[i] = src.array.cells[i * cols + (c - 1)]
        return arrayOperand(rows, 1, cells)
      }
    }
    if (c === 0 && r >= 1 && r <= rows) {
      if (src.range) {
        const rowRange: RangeRef = {
          sheet: src.ref.sheet,
          empty: src.ref.empty,
          r: {
            start: { row: src.ref.r.start.row + r - 1, col: src.ref.r.start.col },
            end: { row: src.ref.r.start.row + r - 1, col: src.ref.r.end.col },
          },
        }
        const arr = e.rangeToArray(rowRange)
        return 'kind' in arr ? scalar(arr) : { range: false, array: arr }
      }
      if (src.array) {
        return arrayOperand(1, cols, src.array.cells.slice((r - 1) * cols, r * cols))
      }
    }
    if (r < 1 || c < 1 || r > rows || c > cols) return fail(ERR.ref)
    if (src.range) return scalar(e.at(src.ref, r - 1, c - 1))
    if (src.array) return scalar(src.array.cells[(r - 1) * cols + (c - 1)])
    return scalar(src.value)
  },
  MATCH: (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const target = e.scalarOf(sheet, args[0])
    if (target.kind === 'error') return scalar(target)
    const listOp = e.eval(sheet, args[1])
    if (listOp.lambda) return fail(ERR.value)
    if (!listOp.range && !listOp.array) {
      return listOp.value.kind === 'error' ? listOp : fail(ERR.value)
    }
    let mode = 1
    if (args.length === 3) {
      const m = numberArg(e, sheet, args[2])
      if (typeof m !== 'number') return scalar(m)
      mode = m
    }
    if (listOp.array) {
      const arr = listOp.array
      if (arr.rows > 1 && arr.cols > 1) return fail(ERR.na)
      let found = -1
      if (mode === 0) {
        for (let i = 0; i < arr.cells.length; i++) {
          if (lookupEqual(target, arr.cells[i])) { found = i; break }
        }
      } else {
        found = approximate(arr.cells.length, i => arr.cells[i], target, mode < 0)
      }
      return found < 0 ? fail(ERR.na) : scalar(num(found + 1))
    }
    let list = listOp.ref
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

const formulaRuntime: FormulaRuntime = {
  ERR, EMPTY, num, text, bool, error, scalar, fail, isValue, arity,
  numberArg, textArg, numbers, toNumber, toBool, parseCriteria, matches,
  refRows, refCols, round15, roundTo, numberResult, valueText, numberText,
  parseNumber, compareValues, typeRank,
  approximate, wildcard, tokenize, normalizeFunctionName,
  checkArrayBounds, arrayOperand, broadcastIdx,
}

Object.assign(
  functions,
  buildCriteriaFunctions(formulaRuntime),
  buildLookupFunctions(formulaRuntime),
  buildLogicFunctions(formulaRuntime),
  buildDatetimeFunctions(formulaRuntime),
  buildTextFunctions(formulaRuntime),
  buildMathFunctions(formulaRuntime),
  buildStatsFunctions(formulaRuntime),
  buildFinancialFunctions(formulaRuntime),
  buildArrayFunctions(formulaRuntime),
  buildLambdaFunctions(formulaRuntime),
  buildScriptFunctions(formulaRuntime),
)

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
