// Tier 3 dynamic array functions (15):
// FILTER, SORT, SORTBY, UNIQUE, SEQUENCE, TOCOL, TOROW, VSTACK, HSTACK,
// TAKE, DROP, CHOOSECOLS, CHOOSEROWS, TRANSPOSE, FREQUENCY.
// Mirrors internal/spreadsheets/functions_array.go.
import type { ArrayVal, Evaluator, Fn, FormulaRuntime, Node, Value } from './formula'

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'

export function buildArrayFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const {
    ERR, num, error, scalar, fail, arity, numberArg, toNumber, toBool,
    round15, numberResult, numberText, compareValues, typeRank,
    checkArrayBounds, arrayOperand,
  } = rt

  function evalArrayArg(e: Evaluator, sheet: number, n: Node, propagateScalarError: boolean): ArrayVal | Value {
    const op = e.eval(sheet, n)
    if (op.lambda) return error(ERR.value)
    if (propagateScalarError && !op.range && !op.array && op.value.kind === 'error') return op.value
    return e.operandToArray(op)
  }

  function sortCompareValues(a: Value, b: Value, desc: boolean): number {
    if (a.kind === 'empty' && b.kind === 'empty') return 0
    if (a.kind === 'empty') return 1
    if (b.kind === 'empty') return -1
    if (a.kind === 'error' || b.kind === 'error') {
      if (a.kind === 'error' && b.kind === 'error') return 0
      const c = typeRank(a) - typeRank(b)
      return desc ? -c : c
    }
    const c = compareValues(a, b)
    return desc ? -c : c
  }

  function valueDedupKey(v: Value): string {
    switch (v.kind) {
      case 'empty': return 'e:'
      case 'number': {
        const n = round15(v.num)
        return 'n:' + numberText(n === 0 ? 0 : n)
      }
      case 'text': return 't:' + v.text.toLowerCase()
      case 'bool': return v.bool ? 'b:1' : 'b:0'
      case 'error': return 'x:' + v.text
    }
  }

  function evalToColRow(e: Evaluator, sheet: number, args: Node[], toRow: boolean): ReturnType<Fn> {
    if (!arity(args, 1, 3)) return fail(ERR.value)
    const arr = evalArrayArg(e, sheet, args[0], false)
    if ('kind' in arr) return scalar(arr)
    let ignore = 0
    if (args.length >= 2 && !isEmptyNode(args[1])) {
      const n = numberArg(e, sheet, args[1])
      if (typeof n !== 'number') return scalar(n)
      ignore = Math.trunc(n)
      if (ignore < 0 || ignore > 3) return fail(ERR.value)
    }
    let scanByCol = false
    if (args.length >= 3 && !isEmptyNode(args[2])) {
      const v = e.scalarOf(sheet, args[2])
      if (v.kind === 'error') return scalar(v)
      const b = toBool(v)
      if (typeof b !== 'boolean') return scalar(b)
      scanByCol = b
    }
    const ignoreBlanks = ignore === 1 || ignore === 3
    const ignoreErrors = ignore === 2 || ignore === 3
    const out: Value[] = []
    const keep = (v: Value) => {
      if (ignoreBlanks && v.kind === 'empty') return
      if (ignoreErrors && v.kind === 'error') return
      out.push(v)
    }
    if (!scanByCol) {
      for (let r = 0; r < arr.rows; r++) {
        for (let c = 0; c < arr.cols; c++) keep(arr.cells[r * arr.cols + c])
      }
    } else {
      for (let c = 0; c < arr.cols; c++) {
        for (let r = 0; r < arr.rows; r++) keep(arr.cells[r * arr.cols + c])
      }
    }
    if (out.length === 0) return fail(ERR.calc)
    const boundErr = toRow ? checkArrayBounds(1, out.length) : checkArrayBounds(out.length, 1)
    if (boundErr) return scalar(boundErr)
    return toRow ? arrayOperand(1, out.length, out) : arrayOperand(out.length, 1, out)
  }

  function collectIndices(e: Evaluator, sheet: number, args: Node[], dim: number): number[] | Value {
    const indices: number[] = []
    for (const arg of args) {
      if (isEmptyNode(arg)) return error(ERR.value)
      const arr = evalArrayArg(e, sheet, arg, true)
      if ('kind' in arr) return arr
      for (const v of arr.cells) {
        if (v.kind === 'error') return v
        const nf = toNumber(v)
        if (typeof nf !== 'number') return nf
        const idx = Math.trunc(nf)
        if (idx === 0) return error(ERR.value)
        const zeroBased = idx > 0 ? idx - 1 : dim + idx
        if (zeroBased < 0 || zeroBased >= dim) return error(ERR.value)
        indices.push(zeroBased)
      }
    }
    if (indices.length === 0) return error(ERR.value)
    return indices
  }

  function collectNumericValues(e: Evaluator, sheet: number, n: Node): number[] | Value {
    const op = e.eval(sheet, n)
    if (op.lambda) return error(ERR.value)
    const out: number[] = []
    if (op.array) {
      for (const v of op.array.cells) {
        if (v.kind === 'error') return v
        if (v.kind === 'number') out.push(v.num)
      }
      return out
    }
    if (op.range) {
      let failure: Value | null = null
      e.each(op.ref, v => {
        if (v.kind === 'error') { failure = v; return false }
        if (v.kind === 'number') out.push(v.num)
      })
      return failure ?? out
    }
    if (op.value.kind === 'error') return op.value
    if (op.value.kind === 'number') out.push(op.value.num)
    return out
  }

  function compareNumbers(a: number, b: number): number {
    if (a === b) return 0
    const ra = round15(a)
    const rb = round15(b)
    return ra < rb ? -1 : ra > rb ? 1 : 0
  }

  return {
    FILTER: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) {
        if (args.length === 3 && !isEmptyNode(args[2])) return e.eval(sheet, args[2])
        return fail(ERR.calc)
      }
      const inc = evalArrayArg(e, sheet, args[1], true)
      if ('kind' in inc) return scalar(inc)

      if (inc.cols === 1 && inc.rows === arr.rows) {
        const keep: number[] = []
        for (let r = 0; r < arr.rows; r++) {
          const v = inc.cells[r]
          if (v.kind === 'error') return scalar(v)
          const b = toBool(v)
          if (typeof b !== 'boolean') return scalar(b)
          if (b) keep.push(r)
        }
        if (keep.length === 0) {
          if (args.length === 3 && !isEmptyNode(args[2])) return e.eval(sheet, args[2])
          return fail(ERR.calc)
        }
        const cells: Value[] = new Array(keep.length * arr.cols)
        for (let i = 0; i < keep.length; i++) {
          const r = keep[i]
          for (let c = 0; c < arr.cols; c++) cells[i * arr.cols + c] = arr.cells[r * arr.cols + c]
        }
        return arrayOperand(keep.length, arr.cols, cells)
      }

      if (inc.rows === 1 && inc.cols === arr.cols) {
        const keep: number[] = []
        for (let c = 0; c < arr.cols; c++) {
          const v = inc.cells[c]
          if (v.kind === 'error') return scalar(v)
          const b = toBool(v)
          if (typeof b !== 'boolean') return scalar(b)
          if (b) keep.push(c)
        }
        if (keep.length === 0) {
          if (args.length === 3 && !isEmptyNode(args[2])) return e.eval(sheet, args[2])
          return fail(ERR.calc)
        }
        const cells: Value[] = new Array(arr.rows * keep.length)
        for (let r = 0; r < arr.rows; r++) {
          for (let j = 0; j < keep.length; j++) cells[r * keep.length + j] = arr.cells[r * arr.cols + keep[j]]
        }
        return arrayOperand(arr.rows, keep.length, cells)
      }

      return fail(ERR.value)
    },

    SORT: (e, sheet, args) => {
      if (!arity(args, 1, 4)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      let sortIndex = 1
      if (args.length >= 2 && !isEmptyNode(args[1])) {
        const n = numberArg(e, sheet, args[1])
        if (typeof n !== 'number') return scalar(n)
        sortIndex = Math.trunc(n)
      }
      let sortOrder = 1
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const n = numberArg(e, sheet, args[2])
        if (typeof n !== 'number') return scalar(n)
        sortOrder = Math.trunc(n)
        if (sortOrder !== 1 && sortOrder !== -1) return fail(ERR.value)
      }
      let byCol = false
      if (args.length >= 4 && !isEmptyNode(args[3])) {
        const v = e.scalarOf(sheet, args[3])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        byCol = b
      }
      const desc = sortOrder === -1
      if (!byCol) {
        if (sortIndex < 1 || sortIndex > arr.cols) return fail(ERR.value)
        const col = sortIndex - 1
        const order = Array.from({ length: arr.rows }, (_, i) => i)
        order.sort((a, b) => sortCompareValues(arr.cells[a * arr.cols + col], arr.cells[b * arr.cols + col], desc))
        const cells: Value[] = new Array(arr.rows * arr.cols)
        for (let i = 0; i < arr.rows; i++) {
          const r = order[i]
          for (let c = 0; c < arr.cols; c++) cells[i * arr.cols + c] = arr.cells[r * arr.cols + c]
        }
        return arrayOperand(arr.rows, arr.cols, cells)
      }
      if (sortIndex < 1 || sortIndex > arr.rows) return fail(ERR.value)
      const row = sortIndex - 1
      const order = Array.from({ length: arr.cols }, (_, i) => i)
      order.sort((a, b) => sortCompareValues(arr.cells[row * arr.cols + a], arr.cells[row * arr.cols + b], desc))
      const cells: Value[] = new Array(arr.rows * arr.cols)
      for (let r = 0; r < arr.rows; r++) {
        for (let j = 0; j < arr.cols; j++) cells[r * arr.cols + j] = arr.cells[r * arr.cols + order[j]]
      }
      return arrayOperand(arr.rows, arr.cols, cells)
    },

    SORTBY: (e, sheet, args) => {
      if (args.length < 2) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const keys: { vals: Value[]; desc: boolean }[] = []
      let byCol = false
      for (let i = 1; i < args.length; i += 2) {
        const byArr = evalArrayArg(e, sheet, args[i], true)
        if ('kind' in byArr) return scalar(byArr)
        if (byArr.rows > 1 && byArr.cols > 1) return fail(ERR.value)
        if (i === 1) {
          if (byArr.cols === 1 && byArr.rows === arr.rows) byCol = false
          else if (byArr.rows === 1 && byArr.cols === arr.cols) byCol = true
          else return fail(ERR.value)
        } else {
          if (!byCol) {
            if (byArr.cols !== 1 || byArr.rows !== arr.rows) return fail(ERR.value)
          } else {
            if (byArr.rows !== 1 || byArr.cols !== arr.cols) return fail(ERR.value)
          }
        }
        let ord = 1
        if (i + 1 < args.length && !isEmptyNode(args[i + 1])) {
          const n = numberArg(e, sheet, args[i + 1])
          if (typeof n !== 'number') return scalar(n)
          ord = Math.trunc(n)
          if (ord !== 1 && ord !== -1) return fail(ERR.value)
        }
        keys.push({ vals: byArr.cells, desc: ord === -1 })
      }
      if (!byCol) {
        const order = Array.from({ length: arr.rows }, (_, i) => i)
        order.sort((a, b) => {
          for (const k of keys) {
            const c = sortCompareValues(k.vals[a], k.vals[b], k.desc)
            if (c !== 0) return c
          }
          return 0
        })
        const cells: Value[] = new Array(arr.rows * arr.cols)
        for (let i = 0; i < arr.rows; i++) {
          const r = order[i]
          for (let c = 0; c < arr.cols; c++) cells[i * arr.cols + c] = arr.cells[r * arr.cols + c]
        }
        return arrayOperand(arr.rows, arr.cols, cells)
      }
      const order = Array.from({ length: arr.cols }, (_, i) => i)
      order.sort((a, b) => {
        for (const k of keys) {
          const c = sortCompareValues(k.vals[a], k.vals[b], k.desc)
          if (c !== 0) return c
        }
        return 0
      })
      const cells: Value[] = new Array(arr.rows * arr.cols)
      for (let r = 0; r < arr.rows; r++) {
        for (let j = 0; j < arr.cols; j++) cells[r * arr.cols + j] = arr.cells[r * arr.cols + order[j]]
      }
      return arrayOperand(arr.rows, arr.cols, cells)
    },

    UNIQUE: (e, sheet, args) => {
      if (!arity(args, 1, 3)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      let byCol = false
      if (args.length >= 2 && !isEmptyNode(args[1])) {
        const v = e.scalarOf(sheet, args[1])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        byCol = b
      }
      let exactlyOnce = false
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const v = e.scalarOf(sheet, args[2])
        if (v.kind === 'error') return scalar(v)
        const b = toBool(v)
        if (typeof b !== 'boolean') return scalar(b)
        exactlyOnce = b
      }
      if (!byCol) {
        const keys: string[] = new Array(arr.rows)
        const counts = new Map<string, number>()
        for (let r = 0; r < arr.rows; r++) {
          let k = ''
          for (let c = 0; c < arr.cols; c++) {
            const ek = valueDedupKey(arr.cells[r * arr.cols + c])
            k += `${ek.length}:${ek}|`
          }
          keys[r] = k
          counts.set(k, (counts.get(k) ?? 0) + 1)
        }
        const seen = new Set<string>()
        const keep: number[] = []
        for (let r = 0; r < arr.rows; r++) {
          const k = keys[r]
          if (exactlyOnce) {
            if (counts.get(k) === 1) keep.push(r)
          } else if (!seen.has(k)) {
            seen.add(k)
            keep.push(r)
          }
        }
        if (keep.length === 0) return fail(ERR.calc)
        const cells: Value[] = new Array(keep.length * arr.cols)
        for (let i = 0; i < keep.length; i++) {
          const r = keep[i]
          for (let c = 0; c < arr.cols; c++) cells[i * arr.cols + c] = arr.cells[r * arr.cols + c]
        }
        return arrayOperand(keep.length, arr.cols, cells)
      }
      const keys: string[] = new Array(arr.cols)
      const counts = new Map<string, number>()
      for (let c = 0; c < arr.cols; c++) {
        let k = ''
        for (let r = 0; r < arr.rows; r++) {
          const ek = valueDedupKey(arr.cells[r * arr.cols + c])
          k += `${ek.length}:${ek}|`
        }
        keys[c] = k
        counts.set(k, (counts.get(k) ?? 0) + 1)
      }
      const seen = new Set<string>()
      const keep: number[] = []
      for (let c = 0; c < arr.cols; c++) {
        const k = keys[c]
        if (exactlyOnce) {
          if (counts.get(k) === 1) keep.push(c)
        } else if (!seen.has(k)) {
          seen.add(k)
          keep.push(c)
        }
      }
      if (keep.length === 0) return fail(ERR.calc)
      const cells: Value[] = new Array(arr.rows * keep.length)
      for (let r = 0; r < arr.rows; r++) {
        for (let j = 0; j < keep.length; j++) cells[r * keep.length + j] = arr.cells[r * arr.cols + keep[j]]
      }
      return arrayOperand(arr.rows, keep.length, cells)
    },

    SEQUENCE: (e, sheet, args) => {
      if (!arity(args, 1, 4)) return fail(ERR.value)
      const rowsF = numberArg(e, sheet, args[0])
      if (typeof rowsF !== 'number') return scalar(rowsF)
      let colsF = 1
      if (args.length >= 2 && !isEmptyNode(args[1])) {
        const n = numberArg(e, sheet, args[1])
        if (typeof n !== 'number') return scalar(n)
        colsF = n
      }
      let start = 1
      if (args.length >= 3 && !isEmptyNode(args[2])) {
        const n = numberArg(e, sheet, args[2])
        if (typeof n !== 'number') return scalar(n)
        start = n
      }
      let step = 1
      if (args.length >= 4 && !isEmptyNode(args[3])) {
        const n = numberArg(e, sheet, args[3])
        if (typeof n !== 'number') return scalar(n)
        step = n
      }
      if (!Number.isFinite(rowsF) || !Number.isFinite(colsF)) return fail(ERR.num)
      const rows = Math.trunc(rowsF)
      const cols = Math.trunc(colsF)
      if (rows <= 0 || cols <= 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(rows, cols)
      if (boundErr) return scalar(boundErr)
      const n = rows * cols
      const cells: Value[] = new Array(n)
      for (let i = 0; i < n; i++) cells[i] = numberResult(round15(start + i * step))
      return arrayOperand(rows, cols, cells)
    },

    TOCOL: (e, sheet, args) => evalToColRow(e, sheet, args, false),
    TOROW: (e, sheet, args) => evalToColRow(e, sheet, args, true),

    VSTACK: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const arrs: ArrayVal[] = []
      let totalRows = 0
      let maxCols = 0
      for (const arg of args) {
        if (isEmptyNode(arg)) return fail(ERR.value)
        const arr = evalArrayArg(e, sheet, arg, false)
        if ('kind' in arr) return scalar(arr)
        if (arr.rows === 0 || arr.cols === 0) continue
        arrs.push(arr)
        totalRows += arr.rows
        if (arr.cols > maxCols) maxCols = arr.cols
      }
      if (totalRows === 0 || maxCols === 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(totalRows, maxCols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(totalRows * maxCols)
      let rowOut = 0
      for (const a of arrs) {
        for (let r = 0; r < a.rows; r++) {
          for (let c = 0; c < maxCols; c++) {
            cells[rowOut * maxCols + c] = c < a.cols ? a.cells[r * a.cols + c] : error(ERR.na)
          }
          rowOut++
        }
      }
      return arrayOperand(totalRows, maxCols, cells)
    },

    HSTACK: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const arrs: ArrayVal[] = []
      let maxRows = 0
      let totalCols = 0
      for (const arg of args) {
        if (isEmptyNode(arg)) return fail(ERR.value)
        const arr = evalArrayArg(e, sheet, arg, false)
        if ('kind' in arr) return scalar(arr)
        if (arr.rows === 0 || arr.cols === 0) continue
        arrs.push(arr)
        if (arr.rows > maxRows) maxRows = arr.rows
        totalCols += arr.cols
      }
      if (maxRows === 0 || totalCols === 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(maxRows, totalCols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(maxRows * totalCols)
      let colOffset = 0
      for (const a of arrs) {
        for (let r = 0; r < maxRows; r++) {
          for (let c = 0; c < a.cols; c++) {
            cells[r * totalCols + colOffset + c] = r < a.rows ? a.cells[r * a.cols + c] : error(ERR.na)
          }
        }
        colOffset += a.cols
      }
      return arrayOperand(maxRows, totalCols, cells)
    },

    TAKE: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const hasRows = !isEmptyNode(args[1])
      const hasCols = args.length >= 3 && !isEmptyNode(args[2])
      if (!hasRows && !hasCols) return fail(ERR.value)
      let rStart = 0
      let rEnd = arr.rows
      if (hasRows) {
        const rf = numberArg(e, sheet, args[1])
        if (typeof rf !== 'number') return scalar(rf)
        const r = Math.trunc(rf)
        if (r === 0) return fail(ERR.calc)
        if (r > 0) rEnd = Math.min(r, arr.rows)
        else rStart = arr.rows - Math.min(-r, arr.rows)
      }
      let cStart = 0
      let cEnd = arr.cols
      if (hasCols) {
        const cf = numberArg(e, sheet, args[2])
        if (typeof cf !== 'number') return scalar(cf)
        const c = Math.trunc(cf)
        if (c === 0) return fail(ERR.calc)
        if (c > 0) cEnd = Math.min(c, arr.cols)
        else cStart = arr.cols - Math.min(-c, arr.cols)
      }
      const outRows = rEnd - rStart
      const outCols = cEnd - cStart
      if (outRows <= 0 || outCols <= 0) return fail(ERR.calc)
      const cells: Value[] = new Array(outRows * outCols)
      for (let r = 0; r < outRows; r++) {
        for (let c = 0; c < outCols; c++) cells[r * outCols + c] = arr.cells[(rStart + r) * arr.cols + (cStart + c)]
      }
      return arrayOperand(outRows, outCols, cells)
    },

    DROP: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const hasRows = !isEmptyNode(args[1])
      const hasCols = args.length >= 3 && !isEmptyNode(args[2])
      if (!hasRows && !hasCols) return fail(ERR.value)
      let rStart = 0
      let rEnd = arr.rows
      if (hasRows) {
        const rf = numberArg(e, sheet, args[1])
        if (typeof rf !== 'number') return scalar(rf)
        const r = Math.trunc(rf)
        if (r >= 0) rStart = r
        else rEnd = arr.rows + r
      }
      let cStart = 0
      let cEnd = arr.cols
      if (hasCols) {
        const cf = numberArg(e, sheet, args[2])
        if (typeof cf !== 'number') return scalar(cf)
        const c = Math.trunc(cf)
        if (c >= 0) cStart = c
        else cEnd = arr.cols + c
      }
      if (rStart >= rEnd || cStart >= cEnd) return fail(ERR.calc)
      const outRows = rEnd - rStart
      const outCols = cEnd - cStart
      const cells: Value[] = new Array(outRows * outCols)
      for (let r = 0; r < outRows; r++) {
        for (let c = 0; c < outCols; c++) cells[r * outCols + c] = arr.cells[(rStart + r) * arr.cols + (cStart + c)]
      }
      return arrayOperand(outRows, outCols, cells)
    },

    CHOOSECOLS: (e, sheet, args) => {
      if (args.length < 2) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const cols = collectIndices(e, sheet, args.slice(1), arr.cols)
      if (!Array.isArray(cols)) return scalar(cols)
      const boundErr = checkArrayBounds(arr.rows, cols.length)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(arr.rows * cols.length)
      for (let r = 0; r < arr.rows; r++) {
        for (let j = 0; j < cols.length; j++) cells[r * cols.length + j] = arr.cells[r * arr.cols + cols[j]]
      }
      return arrayOperand(arr.rows, cols.length, cells)
    },

    CHOOSEROWS: (e, sheet, args) => {
      if (args.length < 2) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], true)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const rows = collectIndices(e, sheet, args.slice(1), arr.rows)
      if (!Array.isArray(rows)) return scalar(rows)
      const boundErr = checkArrayBounds(rows.length, arr.cols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(rows.length * arr.cols)
      for (let i = 0; i < rows.length; i++) {
        const r = rows[i]
        for (let c = 0; c < arr.cols; c++) cells[i * arr.cols + c] = arr.cells[r * arr.cols + c]
      }
      return arrayOperand(rows.length, arr.cols, cells)
    },

    TRANSPOSE: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const arr = evalArrayArg(e, sheet, args[0], false)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(arr.cols, arr.rows)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(arr.rows * arr.cols)
      for (let r = 0; r < arr.rows; r++) {
        for (let c = 0; c < arr.cols; c++) cells[c * arr.rows + r] = arr.cells[r * arr.cols + c]
      }
      return arrayOperand(arr.cols, arr.rows, cells)
    },

    FREQUENCY: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const data = collectNumericValues(e, sheet, args[0])
      if (!Array.isArray(data)) return scalar(data)
      const bins = collectNumericValues(e, sheet, args[1])
      if (!Array.isArray(bins)) return scalar(bins)
      const m = bins.length
      const boundErr = checkArrayBounds(m + 1, 1)
      if (boundErr) return scalar(boundErr)
      const counts = new Array<number>(m + 1).fill(0)
      if (m === 0) {
        counts[0] = data.length
      } else {
        const sorted = bins.map((val, origIdx) => ({ val, origIdx }))
        sorted.sort((a, b) => compareNumbers(a.val, b.val))
        for (const d of data) {
          let lo = 0
          let hi = m
          while (lo < hi) {
            const mid = (lo + hi) >>> 1
            if (compareNumbers(sorted[mid].val, d) >= 0) hi = mid
            else lo = mid + 1
          }
          if (lo < m) counts[sorted[lo].origIdx]++
          else counts[m]++
        }
      }
      return arrayOperand(m + 1, 1, counts.map(c => num(c)))
    },
  }
}
