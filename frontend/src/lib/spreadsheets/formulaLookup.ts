// Modern and classic lookup & reference functions.
// Mirrors internal/spreadsheets/functions_lookup.go.
import type { Evaluator, Fn, FormulaRuntime, Node, RangeRef, Value } from './formula'
import {
  MAX_COLUMNS, MAX_ROWS, columnName, normalizeRange, parseCell, parseRange, quoteSheet, splitSheetRef,
  type Cell, type Range,
} from './refs'

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'

function parseR1C1Coord(s: string, pos: number, base: number, limit: number): { val: number; next: number } | null {
  if (pos < s.length && s[pos] === '[') {
    const end = s.indexOf(']', pos + 1)
    if (end <= pos + 1) return null
    const raw = s.slice(pos + 1, end)
    if (!/^[+-]?\d+$/.test(raw)) return null
    const val = base + Number(raw)
    if (val < 0 || val >= limit) return null
    return { val, next: end + 1 }
  }
  let j = pos
  while (j < s.length && s[j] >= '0' && s[j] <= '9') j++
  if (j === pos) {
    if (base < 0 || base >= limit) return null
    return { val: base, next: pos }
  }
  const abs = Number(s.slice(pos, j))
  if (!Number.isInteger(abs) || abs < 1 || abs > limit) return null
  return { val: abs - 1, next: j }
}

function parseR1C1Cell(s: string, base: Cell): Cell | null {
  const trimmed = s.trim()
  if (trimmed.length < 2 || (trimmed[0] !== 'R' && trimmed[0] !== 'r')) return null
  const r = parseR1C1Coord(trimmed, 1, base.row, MAX_ROWS)
  if (!r || r.next >= trimmed.length || (trimmed[r.next] !== 'C' && trimmed[r.next] !== 'c')) return null
  const c = parseR1C1Coord(trimmed, r.next + 1, base.col, MAX_COLUMNS)
  if (!c || c.next !== trimmed.length) return null
  return { row: r.val, col: c.val }
}

function parseR1C1Axis(s: string, prefix: 'R' | 'C', base: number, limit: number): number | null {
  const trimmed = s.trim()
  const lower = prefix.toLowerCase()
  if (!trimmed.length || (trimmed[0] !== prefix && trimmed[0] !== lower)) return null
  const res = parseR1C1Coord(trimmed, 1, base, limit)
  if (!res || res.next !== trimmed.length) return null
  return res.val
}

function parseR1C1Range(ref: string, base: Cell): { range: Range; whole: boolean } | null {
  const trimmed = ref.trim()
  const colon = trimmed.indexOf(':')
  if (colon < 0) {
    const c = parseR1C1Cell(trimmed, base)
    if (c) return { range: { start: c, end: c }, whole: false }
    const r = parseR1C1Axis(trimmed, 'R', base.row, MAX_ROWS)
    if (r !== null) return { range: { start: { row: r, col: 0 }, end: { row: r, col: MAX_COLUMNS - 1 } }, whole: true }
    const col = parseR1C1Axis(trimmed, 'C', base.col, MAX_COLUMNS)
    if (col !== null) return { range: { start: { row: 0, col }, end: { row: MAX_ROWS - 1, col } }, whole: true }
    return null
  }
  const left = trimmed.slice(0, colon)
  const right = trimmed.slice(colon + 1)
  if (right.includes(':')) return null
  const a = parseR1C1Cell(left, base)
  if (a) {
    const b = parseR1C1Cell(right, base)
    return b ? { range: normalizeRange(a, b), whole: false } : null
  }
  const ra = parseR1C1Axis(left, 'R', base.row, MAX_ROWS)
  if (ra !== null) {
    const rb = parseR1C1Axis(right, 'R', base.row, MAX_ROWS)
    return rb !== null ? { range: normalizeRange({ row: ra, col: 0 }, { row: rb, col: MAX_COLUMNS - 1 }), whole: true } : null
  }
  const ca = parseR1C1Axis(left, 'C', base.col, MAX_COLUMNS)
  if (ca !== null) {
    const cb = parseR1C1Axis(right, 'C', base.col, MAX_COLUMNS)
    return cb !== null ? { range: normalizeRange({ row: 0, col: ca }, { row: MAX_ROWS - 1, col: cb }), whole: true } : null
  }
  return null
}

function isWholeA1Range(rest: string): boolean {
  const trimmed = rest.trim()
  const colon = trimmed.indexOf(':')
  if (colon < 0) return false
  return parseCell(trimmed.slice(0, colon)) === null
}

export function buildLookupFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, num, text, error, scalar, fail, isValue, arity, numberArg, textArg, toBool, compareValues, typeRank, refRows, refCols, approximate, wildcard, checkArrayBounds, arrayOperand } = rt

  function literalLookupEqual(target: Value, v: Value): boolean {
    if (target.kind === 'empty') return v.kind === 'empty'
    if (v.kind === 'empty' || v.kind === 'error' || typeRank(target) !== typeRank(v)) return false
    return compareValues(target, v) === 0
  }

  function binarySearchXMatch(count: number, at: (i: number) => Value, target: Value, matchMode: number, searchMode: number): number {
    if (count <= 0 || target.kind === 'empty' || target.kind === 'error') return -1
    const descending = searchMode === -2
    if (matchMode === -1 && !descending) return approximate(count, at, target, false)
    if (matchMode === 1 && descending) return approximate(count, at, target, true)
    const targetRank = typeRank(target)
    const comparable = (v: Value) => v.kind !== 'empty' && v.kind !== 'error' && typeRank(v) === targetRank
    let lo = 0
    let hi = count
    let found = -1
    while (lo < hi) {
      const mid = lo + Math.floor((hi - lo) / 2)
      let probe = mid
      let v = at(probe)
      if (!comparable(v)) {
        probe = -1
        for (let step = 1; mid + step < hi || mid - step >= lo; step++) {
          const r = mid + step
          if (r < hi) {
            const rv = at(r)
            if (comparable(rv)) { probe = r; v = rv; break }
          }
          const l = mid - step
          if (l >= lo) {
            const lv = at(l)
            if (comparable(lv)) { probe = l; v = lv; break }
          }
        }
        if (probe < 0) break
      }
      const ord = compareValues(v, target)
      if (matchMode === 0) {
        if (ord === 0) return probe
        const dir = descending ? -ord : ord
        if (dir < 0) lo = probe < mid ? mid + 1 : probe + 1
        else hi = probe > mid ? mid : probe
        continue
      }
      const qualifies = (matchMode === 1 && ord >= 0) || (matchMode === -1 && ord <= 0)
      if (qualifies) {
        if (found < 0 || probe < found) found = probe
        hi = probe > mid ? mid : probe
      } else {
        lo = probe < mid ? mid + 1 : probe + 1
      }
    }
    return found
  }

  function xmatchSearch(e: Evaluator, vec: RangeRef, vertical: boolean, target: Value, matchMode: number, searchMode: number): number {
    if (vec.empty) return -1
    let count = vertical ? refRows(vec) : refCols(vec)
    if (count <= 0) return -1
    const at = (i: number) => vertical ? e.at(vec, i, 0) : e.at(vec, 0, i)

    if (searchMode === 2 || searchMode === -2) {
      if (vertical) {
        vec = e.sparseRows(vec)
        count = refRows(vec)
      }
      return binarySearchXMatch(count, at, target, matchMode, searchMode)
    }

    if (target.kind === 'empty') {
      if (matchMode !== 0 && matchMode !== 2) return -1
      if (searchMode === 1) {
        for (let i = 0; i < count; i++) if (at(i).kind === 'empty') return i
      } else {
        for (let i = count - 1; i >= 0; i--) if (at(i).kind === 'empty') return i
      }
      return -1
    }

    if (matchMode === 0 && searchMode === 1 && (target.kind !== 'text' || !/[*?~]/.test(target.text))) {
      return e.exactLookup(vec, vertical, target)
    }

    const positions = e.vectorPositions(vec, vertical)
    if (!positions.length) return -1
    const start = searchMode === -1 ? positions.length - 1 : 0
    const stop = searchMode === -1 ? -1 : positions.length
    const step = searchMode === -1 ? -1 : 1

    if (matchMode === 0) {
      for (let i = start; i !== stop; i += step) {
        const pos = positions[i]
        if (literalLookupEqual(target, at(pos))) return pos
      }
      return -1
    }
    if (matchMode === 2) {
      if (target.kind === 'text') {
        const re = wildcard(target.text)
        for (let i = start; i !== stop; i += step) {
          const pos = positions[i]
          const v = at(pos)
          if (v.kind === 'text' && re.test(v.text)) return pos
        }
        return -1
      }
      for (let i = start; i !== stop; i += step) {
        const pos = positions[i]
        if (literalLookupEqual(target, at(pos))) return pos
      }
      return -1
    }

    const targetRank = typeRank(target)
    let bestIdx = -1
    let bestVal: Value | null = null
    for (let i = start; i !== stop; i += step) {
      const pos = positions[i]
      const v = at(pos)
      if (v.kind === 'empty' || v.kind === 'error' || typeRank(v) !== targetRank) continue
      const ord = compareValues(v, target)
      if (ord === 0) return pos
      if (matchMode === -1 && ord < 0) {
        if (bestIdx < 0 || compareValues(v, bestVal!) > 0) { bestIdx = pos; bestVal = v }
      } else if (matchMode === 1 && ord > 0) {
        if (bestIdx < 0 || compareValues(v, bestVal!) < 0) { bestIdx = pos; bestVal = v }
      }
    }
    return bestIdx
  }

  function parseXMatchModes(e: Evaluator, sheet: number, matchNode: Node | undefined, searchNode: Node | undefined): { matchMode: number; searchMode: number } | Value {
    let matchMode = 0
    if (!isEmptyNode(matchNode)) {
      const m = numberArg(e, sheet, matchNode!)
      if (typeof m !== 'number') return m
      matchMode = Math.trunc(m)
      if (matchMode !== 0 && matchMode !== -1 && matchMode !== 1 && matchMode !== 2) return error(ERR.value)
    }
    let searchMode = 1
    if (!isEmptyNode(searchNode)) {
      const s = numberArg(e, sheet, searchNode!)
      if (typeof s !== 'number') return s
      searchMode = Math.trunc(s)
      if (searchMode !== 1 && searchMode !== -1 && searchMode !== 2 && searchMode !== -2) return error(ERR.value)
    }
    if (matchMode === 2 && (searchMode === 2 || searchMode === -2)) return error(ERR.value)
    return { matchMode, searchMode }
  }

  function xmatchSearchArray(vals: Value[], target: Value, matchMode: number, searchMode: number): number {
    const count = vals.length
    if (count <= 0) return -1
    const at = (i: number) => vals[i]
    if (searchMode === 2 || searchMode === -2) {
      return binarySearchXMatch(count, at, target, matchMode, searchMode)
    }
    const start = searchMode === -1 ? count - 1 : 0
    const stop = searchMode === -1 ? -1 : count
    const step = searchMode === -1 ? -1 : 1
    if (matchMode === 0) {
      for (let i = start; i !== stop; i += step) {
        if (literalLookupEqual(target, vals[i])) return i
      }
      return -1
    }
    if (matchMode === 2) {
      if (target.kind === 'text') {
        const re = wildcard(target.text)
        for (let i = start; i !== stop; i += step) {
          const v = vals[i]
          if (v.kind === 'text' && re.test(v.text)) return i
        }
        return -1
      }
      for (let i = start; i !== stop; i += step) {
        if (literalLookupEqual(target, vals[i])) return i
      }
      return -1
    }
    const targetRank = typeRank(target)
    let bestIdx = -1
    let bestVal: Value | null = null
    for (let i = start; i !== stop; i += step) {
      const v = vals[i]
      if (v.kind === 'empty' || v.kind === 'error' || typeRank(v) !== targetRank) continue
      const ord = compareValues(v, target)
      if (ord === 0) return i
      if (matchMode === -1 && ord < 0) {
        if (bestIdx < 0 || compareValues(v, bestVal!) > 0) { bestIdx = i; bestVal = v }
      } else if (matchMode === 1 && ord > 0) {
        if (bestIdx < 0 || compareValues(v, bestVal!) < 0) { bestIdx = i; bestVal = v }
      }
    }
    return bestIdx
  }

  return {
    XLOOKUP: (e, sheet, args) => {
      if (!arity(args, 3, 6)) return fail(ERR.value)
      const target = e.scalarOf(sheet, args[0])
      if (target.kind === 'error') return scalar(target)
      const lookupOp = e.eval(sheet, args[1])
      if (lookupOp.lambda) return fail(ERR.value)
      if (!lookupOp.range && !lookupOp.array) return lookupOp.value.kind === 'error' ? lookupOp : fail(ERR.value)
      const returnOp = e.eval(sheet, args[2])
      if (returnOp.lambda) return fail(ERR.value)
      if (!returnOp.range && !returnOp.array) return returnOp.value.kind === 'error' ? returnOp : fail(ERR.value)

      const lRows = lookupOp.range ? refRows(lookupOp.ref) : lookupOp.array.rows
      const lCols = lookupOp.range ? refCols(lookupOp.ref) : lookupOp.array.cols
      const rRows = returnOp.range ? refRows(returnOp.ref) : returnOp.array.rows
      const rCols = returnOp.range ? refCols(returnOp.ref) : returnOp.array.cols

      if (lRows > 1 && lCols > 1) return fail(ERR.value)

      let vertical = lCols === 1
      if (lRows === 1 && lCols === 1) {
        if (rRows === 1) vertical = true
        else if (rCols === 1) vertical = false
        else return fail(ERR.value)
      } else if (vertical) {
        if (rRows !== lRows) return fail(ERR.value)
      } else {
        if (rCols !== lCols) return fail(ERR.value)
      }

      const modes = parseXMatchModes(e, sheet, args[4], args[5])
      if ('kind' in modes) return scalar(modes)

      const found = lookupOp.range
        ? xmatchSearch(e, lookupOp.ref, vertical, target, modes.matchMode, modes.searchMode)
        : xmatchSearchArray(lookupOp.array.cells, target, modes.matchMode, modes.searchMode)
      if (found < 0) {
        if (args.length >= 4 && !isEmptyNode(args[3])) return e.eval(sheet, args[3])
        return fail(ERR.na)
      }

      if (vertical) {
        if (returnOp.range) {
          if (rCols === 1) {
            const c = { row: returnOp.ref.r.start.row + found, col: returnOp.ref.r.start.col }
            const ref: RangeRef = { sheet: returnOp.ref.sheet, empty: false, r: { start: c, end: c } }
            e.trackRangeDep(ref)
            return { range: true, ref }
          }
          const boundErr = checkArrayBounds(1, rCols)
          if (boundErr) return scalar(boundErr)
          const cells: Value[] = new Array(rCols)
          for (let c = 0; c < rCols; c++) cells[c] = e.at(returnOp.ref, found, c)
          return arrayOperand(1, rCols, cells)
        }
        if (rCols === 1) return scalar(returnOp.array.cells[found])
        return arrayOperand(1, rCols, returnOp.array.cells.slice(found * rCols, (found + 1) * rCols))
      }

      if (returnOp.range) {
        if (rRows === 1) {
          const c = { row: returnOp.ref.r.start.row, col: returnOp.ref.r.start.col + found }
          const ref: RangeRef = { sheet: returnOp.ref.sheet, empty: false, r: { start: c, end: c } }
          e.trackRangeDep(ref)
          return { range: true, ref }
        }
        const boundErr = checkArrayBounds(rRows, 1)
        if (boundErr) return scalar(boundErr)
        const cells: Value[] = new Array(rRows)
        for (let r = 0; r < rRows; r++) cells[r] = e.at(returnOp.ref, r, found)
        return arrayOperand(rRows, 1, cells)
      }
      if (rRows === 1) return scalar(returnOp.array.cells[found])
      const cells: Value[] = new Array(rRows)
      for (let r = 0; r < rRows; r++) cells[r] = returnOp.array.cells[r * rCols + found]
      return arrayOperand(rRows, 1, cells)
    },

    XMATCH: (e, sheet, args) => {
      if (!arity(args, 2, 4)) return fail(ERR.value)
      const target = e.scalarOf(sheet, args[0])
      if (target.kind === 'error') return scalar(target)
      const lookupOp = e.eval(sheet, args[1])
      if (lookupOp.lambda) return fail(ERR.value)
      if (!lookupOp.range && !lookupOp.array) return lookupOp.value.kind === 'error' ? lookupOp : fail(ERR.value)
      const modes = parseXMatchModes(e, sheet, args[2], args[3])
      if ('kind' in modes) return scalar(modes)
      let found: number
      if (lookupOp.range) {
        if (refRows(lookupOp.ref) > 1 && refCols(lookupOp.ref) > 1) return fail(ERR.value)
        found = xmatchSearch(e, lookupOp.ref, refCols(lookupOp.ref) === 1, target, modes.matchMode, modes.searchMode)
      } else {
        if (lookupOp.array.rows > 1 && lookupOp.array.cols > 1) return fail(ERR.value)
        found = xmatchSearchArray(lookupOp.array.cells, target, modes.matchMode, modes.searchMode)
      }
      return found < 0 ? fail(ERR.na) : scalar(num(found + 1))
    },

    HLOOKUP: (e, sheet, args) => {
      if (!arity(args, 3, 4)) return fail(ERR.value)
      const target = e.scalarOf(sheet, args[0])
      if (target.kind === 'error') return scalar(target)
      const table = e.rangeArg(sheet, args[1])
      if (isValue(table)) return scalar(table)
      const rowNum = numberArg(e, sheet, args[2])
      if (typeof rowNum !== 'number') return scalar(rowNum)
      let sorted = true
      if (args.length === 4 && !isEmptyNode(args[3])) {
        const flag = e.scalarOf(sheet, args[3])
        if (flag.kind === 'error') return scalar(flag)
        const truth = toBool(flag)
        if (typeof truth !== 'boolean') return scalar(truth)
        sorted = truth
      }
      const row = Math.floor(rowNum)
      if (row < 1) return fail(ERR.value)
      if (row > refRows(table)) return fail(ERR.ref)
      const firstRow: RangeRef = {
        sheet: table.sheet,
        empty: table.empty,
        r: { start: table.r.start, end: { row: table.r.start.row, col: table.r.end.col } },
      }
      const col = sorted
        ? approximate(refCols(table), i => e.at(table, 0, i), target, false)
        : e.exactLookup(firstRow, false, target)
      return col < 0 ? fail(ERR.na) : scalar(e.at(table, row - 1, col))
    },

    LOOKUP: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const target = e.scalarOf(sheet, args[0])
      if (target.kind === 'error') return scalar(target)
      let lookupArr = e.rangeArg(sheet, args[1])
      if (isValue(lookupArr)) return scalar(lookupArr)

      if (args.length === 3) {
        const resultArr = e.rangeArg(sheet, args[2])
        if (isValue(resultArr)) return scalar(resultArr)
        if (refRows(lookupArr) > 1 && refCols(lookupArr) > 1) return fail(ERR.value)
        if (refRows(resultArr) > 1 && refCols(resultArr) > 1) return fail(ERR.value)
        const verticalL = refRows(lookupArr) >= refCols(lookupArr)
        if (verticalL) lookupArr = e.sparseRows(lookupArr)
        const vecL = lookupArr
        const countL = verticalL ? refRows(vecL) : refCols(vecL)
        const pos = approximate(countL, i => verticalL ? e.at(vecL, i, 0) : e.at(vecL, 0, i), target, false)
        if (pos < 0) return fail(ERR.na)
        const verticalR = refRows(resultArr) >= refCols(resultArr)
        if (verticalR) {
          if (pos >= refRows(resultArr)) return fail(ERR.na)
          return scalar(e.at(resultArr, pos, 0))
        }
        if (pos >= refCols(resultArr)) return fail(ERR.na)
        return scalar(e.at(resultArr, 0, pos))
      }

      if (refCols(lookupArr) > refRows(lookupArr)) {
        const arr = lookupArr
        const pos = approximate(refCols(arr), i => e.at(arr, 0, i), target, false)
        return pos < 0 ? fail(ERR.na) : scalar(e.at(arr, refRows(arr) - 1, pos))
      }
      lookupArr = e.sparseRows(lookupArr)
      const arr = lookupArr
      const pos = approximate(refRows(arr), i => e.at(arr, i, 0), target, false)
      return pos < 0 ? fail(ERR.na) : scalar(e.at(arr, pos, refCols(arr) - 1))
    },

    CHOOSE: (e, sheet, args) => {
      if (!arity(args, 2, -1)) return fail(ERR.value)
      const idxF = numberArg(e, sheet, args[0])
      if (typeof idxF !== 'number') return scalar(idxF)
      const idx = Math.trunc(idxF)
      if (idx < 1 || idx >= args.length) return fail(ERR.value)
      return e.eval(sheet, args[idx])
    },

    ROW: (e, sheet, args) => {
      if (!arity(args, 0, 1)) return fail(ERR.value)
      if (args.length === 0 || isEmptyNode(args[0])) return scalar(num(e.evalCell().row + 1))
      const rng = e.rangeArg(sheet, args[0])
      return isValue(rng) ? scalar(rng) : scalar(num(rng.r.start.row + 1))
    },

    COLUMN: (e, sheet, args) => {
      if (!arity(args, 0, 1)) return fail(ERR.value)
      if (args.length === 0 || isEmptyNode(args[0])) return scalar(num(e.evalCell().col + 1))
      const rng = e.rangeArg(sheet, args[0])
      return isValue(rng) ? scalar(rng) : scalar(num(rng.r.start.col + 1))
    },

    ROWS: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const op = e.eval(sheet, args[0])
      if (op.array) return scalar(num(op.array.rows))
      if (op.range) return scalar(num(refRows(op.ref)))
      if (!op.lambda && op.value.kind === 'error') return op
      return fail(ERR.value)
    },

    COLUMNS: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const op = e.eval(sheet, args[0])
      if (op.array) return scalar(num(op.array.cols))
      if (op.range) return scalar(num(refCols(op.ref)))
      if (!op.lambda && op.value.kind === 'error') return op
      return fail(ERR.value)
    },

    OFFSET: (e, sheet, args) => {
      if (!arity(args, 3, 5)) return fail(ERR.value)
      const base = e.rangeArg(sheet, args[0])
      if (isValue(base)) return scalar(base)
      const dRowF = numberArg(e, sheet, args[1])
      if (typeof dRowF !== 'number') return scalar(dRowF)
      const dColF = numberArg(e, sheet, args[2])
      if (typeof dColF !== 'number') return scalar(dColF)
      let height = refRows(base)
      if (args.length >= 4 && !isEmptyNode(args[3])) {
        const hF = numberArg(e, sheet, args[3])
        if (typeof hF !== 'number') return scalar(hF)
        height = Math.trunc(hF)
      }
      let width = refCols(base)
      if (args.length >= 5 && !isEmptyNode(args[4])) {
        const wF = numberArg(e, sheet, args[4])
        if (typeof wF !== 'number') return scalar(wF)
        width = Math.trunc(wF)
      }
      if (height <= 0 || width <= 0) return fail(ERR.ref)
      const startRow = base.r.start.row + Math.trunc(dRowF)
      const startCol = base.r.start.col + Math.trunc(dColF)
      const endRow = startRow + height - 1
      const endCol = startCol + width - 1
      if (startRow < 0 || startCol < 0 || endRow >= MAX_ROWS || endCol >= MAX_COLUMNS) return fail(ERR.ref)
      const ref: RangeRef = {
        sheet: base.sheet,
        empty: false,
        r: { start: { row: startRow, col: startCol }, end: { row: endRow, col: endCol } },
      }
      e.trackRangeDep(ref)
      return { range: true, ref }
    },

    INDIRECT: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const rawText = textArg(e, sheet, args[0])
      if (typeof rawText !== 'string') return scalar(rawText)
      let a1 = true
      if (args.length === 2 && !isEmptyNode(args[1])) {
        const flag = e.scalarOf(sheet, args[1])
        if (flag.kind === 'error') return scalar(flag)
        const truth = toBool(flag)
        if (typeof truth !== 'boolean') return scalar(truth)
        a1 = truth
      }
      const refText = rawText.trim()
      if (!refText) return fail(ERR.ref)
      const split = splitSheetRef(refText)
      if (!split) return fail(ERR.ref)
      const hasSheet = refText.includes('!')
      if (hasSheet && !split.sheet) return fail(ERR.ref)
      const target = e.sheetIndex(sheet, hasSheet ? split.sheet : null)
      if (target < 0) return fail(ERR.ref)

      let rng: Range
      let whole = false
      if (a1) {
        const parsed = parseRange(split.rest)
        if (!parsed) return fail(ERR.ref)
        rng = parsed
        whole = isWholeA1Range(split.rest)
      } else {
        const parsed = parseR1C1Range(split.rest, e.evalCell())
        if (!parsed) return fail(ERR.ref)
        rng = parsed.range
        whole = parsed.whole
      }

      if (whole) {
        const index = e.index(target)
        const clipped: Range = {
          start: { ...rng.start },
          end: { row: Math.min(rng.end.row, index.rows - 1), col: Math.min(rng.end.col, index.cols - 1) },
        }
        if (clipped.end.row < clipped.start.row || clipped.end.col < clipped.start.col) {
          const ref: RangeRef = { sheet: target, r: rng, empty: true }
          e.trackRangeDep({ sheet: target, r: rng, empty: false })
          return { range: true, ref }
        }
        rng = clipped
      }
      const ref: RangeRef = { sheet: target, r: rng, empty: false }
      e.trackRangeDep(ref)
      return { range: true, ref }
    },

    ADDRESS: (e, sheet, args) => {
      if (!arity(args, 2, 5)) return fail(ERR.value)
      const rowF = numberArg(e, sheet, args[0])
      if (typeof rowF !== 'number') return scalar(rowF)
      const colF = numberArg(e, sheet, args[1])
      if (typeof colF !== 'number') return scalar(colF)
      const rowNum = Math.trunc(rowF)
      const colNum = Math.trunc(colF)
      if (rowNum < 1 || rowNum > MAX_ROWS || colNum < 1 || colNum > MAX_COLUMNS) return fail(ERR.value)

      let absNum = 1
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const aF = numberArg(e, sheet, args[2])
        if (typeof aF !== 'number') return scalar(aF)
        absNum = Math.trunc(aF)
        if (absNum < 1 || absNum > 4) return fail(ERR.value)
      }

      let a1 = true
      if (args.length >= 4 && !isEmptyNode(args[3])) {
        const flag = e.scalarOf(sheet, args[3])
        if (flag.kind === 'error') return scalar(flag)
        const truth = toBool(flag)
        if (typeof truth !== 'boolean') return scalar(truth)
        a1 = truth
      }

      let sheetPrefix = ''
      if (args.length >= 5 && !isEmptyNode(args[4])) {
        const st = textArg(e, sheet, args[4])
        if (typeof st !== 'string') return scalar(st)
        if (st) sheetPrefix = quoteSheet(st) + '!'
      }

      const absRow = absNum === 1 || absNum === 2
      const absCol = absNum === 1 || absNum === 3
      let body: string
      if (a1) {
        const colStr = (absCol ? '$' : '') + columnName(colNum - 1)
        const rowStr = (absRow ? '$' : '') + rowNum
        body = colStr + rowStr
      } else {
        const rowPart = absRow ? `R${rowNum}` : `R[${rowNum}]`
        const colPart = absCol ? `C${colNum}` : `C[${colNum}]`
        body = rowPart + colPart
      }
      return scalar(text(sheetPrefix + body))
    },
  }
}
