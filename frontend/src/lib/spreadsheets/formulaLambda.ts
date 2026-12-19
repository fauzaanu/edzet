// Tier 3 functional and local-binding functions (9):
// LET, LAMBDA, MAP, REDUCE, SCAN, BYROW, BYCOL, MAKEARRAY, ISOMITTED.
// Mirrors internal/spreadsheets/functions_lambda.go.
import type { ArrayVal, Evaluator, Fn, FormulaRuntime, LambdaVal, LexicalEnv, Node, Operand, Value } from './formula'

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'

function validBindingName(n: Node): string | null {
  if (n.type !== 'ident' || !n.name || n.name.includes('$')) return null
  return n.name.toUpperCase()
}

export function buildLambdaFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const {
    ERR, EMPTY, num, bool, error, scalar, fail, arity, numberArg,
    checkArrayBounds, arrayOperand, broadcastIdx,
  } = rt

  function evalLambdaArg(e: Evaluator, sheet: number, n: Node, expectedParams: number): LambdaVal | Value {
    const op = e.eval(sheet, n)
    if (!op.lambda) {
      if (!op.range && !op.array && op.value.kind === 'error') return op.value
      return error(ERR.value)
    }
    if (expectedParams >= 0 && op.lambda.params.length !== expectedParams) return error(ERR.value)
    return op.lambda
  }

  function evalArray(e: Evaluator, sheet: number, n: Node): ArrayVal | Value {
    const op = e.eval(sheet, n)
    if (op.lambda) return error(ERR.value)
    return e.operandToArray(op)
  }

  return {
    LET: (e, sheet, args) => {
      if (args.length < 3 || args.length % 2 === 0) return fail(ERR.value)
      const env: LexicalEnv = { parent: e.getEnv(), bindings: new Map() }
      const prevEnv = e.getEnv()
      e.setEnv(env)
      try {
        for (let i = 0; i < args.length - 1; i += 2) {
          const name = validBindingName(args[i])
          if (!name || isEmptyNode(args[i + 1])) return fail(ERR.value)
          const val = e.eval(sheet, args[i + 1])
          env.bindings.set(name, { op: val, omitted: false })
        }
        const body = args[args.length - 1]
        if (isEmptyNode(body)) return fail(ERR.value)
        return e.eval(sheet, body)
      } finally {
        e.setEnv(prevEnv)
      }
    },

    LAMBDA: (e, sheet, args) => {
      if (args.length < 1) return fail(ERR.value)
      const body = args[args.length - 1]
      if (isEmptyNode(body)) return fail(ERR.value)
      const params: string[] = []
      const seen = new Set<string>()
      for (let i = 0; i < args.length - 1; i++) {
        const name = validBindingName(args[i])
        if (!name || seen.has(name)) return fail(ERR.value)
        seen.add(name)
        params.push(name)
      }
      return {
        range: false,
        lambda: { params, body, sheet, env: e.getEnv() },
      }
    },

    ISOMITTED: (e, _sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const arg = args[0]
      if (arg.type === 'ident') {
        const b = e.lookupEnv(arg.name)
        if (!b) return fail(ERR.name)
        return scalar(bool(b.omitted))
      }
      if (isEmptyNode(arg)) return scalar(bool(true))
      return scalar(bool(false))
    },

    MAP: (e, sheet, args) => {
      if (args.length < 2) return fail(ERR.value)
      const k = args.length - 1
      const fn = evalLambdaArg(e, sheet, args[k], k)
      if ('kind' in fn) return scalar(fn)
      const arrs: ArrayVal[] = new Array(k)
      let outRows = 0
      let outCols = 0
      for (let i = 0; i < k; i++) {
        const arr = evalArray(e, sheet, args[i])
        if ('kind' in arr) return scalar(arr)
        if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
        arrs[i] = arr
        if (arr.rows > outRows) outRows = arr.rows
        if (arr.cols > outCols) outCols = arr.cols
      }
      const boundErr = checkArrayBounds(outRows, outCols)
      if (boundErr) return scalar(boundErr)
      const cells: Value[] = new Array(outRows * outCols)
      const callArgs: Operand[] = new Array(k)
      for (let r = 0; r < outRows; r++) {
        for (let c = 0; c < outCols; c++) {
          let oob = false
          for (let i = 0; i < k; i++) {
            const a = arrs[i]
            const ar = broadcastIdx(r, a.rows)
            const ac = broadcastIdx(c, a.cols)
            if (ar < 0 || ac < 0) { oob = true; break }
            callArgs[i] = scalar(a.cells[ar * a.cols + ac])
          }
          if (oob) {
            cells[r * outCols + c] = error(ERR.na)
            continue
          }
          const res = e.invokeLambdaOps(fn, callArgs)
          cells[r * outCols + c] = e.operandToScalarCell(res)
        }
      }
      return arrayOperand(outRows, outCols, cells)
    },

    REDUCE: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      let acc: Operand
      let arrNode: Node
      let lamNode: Node
      if (args.length === 3) {
        acc = isEmptyNode(args[0]) ? scalar(EMPTY) : e.eval(sheet, args[0])
        arrNode = args[1]
        lamNode = args[2]
      } else {
        acc = scalar(EMPTY)
        arrNode = args[0]
        lamNode = args[1]
      }
      const fn = evalLambdaArg(e, sheet, lamNode, 2)
      if ('kind' in fn) return scalar(fn)
      const arr = evalArray(e, sheet, arrNode)
      if ('kind' in arr) return scalar(arr)
      for (const v of arr.cells) {
        acc = e.invokeLambdaOps(fn, [acc, scalar(v)])
      }
      return acc
    },

    SCAN: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      let acc: Operand
      let arrNode: Node
      let lamNode: Node
      if (args.length === 3) {
        acc = isEmptyNode(args[0]) ? scalar(EMPTY) : e.eval(sheet, args[0])
        arrNode = args[1]
        lamNode = args[2]
      } else {
        acc = scalar(EMPTY)
        arrNode = args[0]
        lamNode = args[1]
      }
      const fn = evalLambdaArg(e, sheet, lamNode, 2)
      if ('kind' in fn) return scalar(fn)
      const arr = evalArray(e, sheet, arrNode)
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const boundErr = checkArrayBounds(arr.rows, arr.cols)
      if (boundErr) return scalar(boundErr)
      const out: Value[] = new Array(arr.cells.length)
      for (let i = 0; i < arr.cells.length; i++) {
        const res = e.invokeLambdaOps(fn, [acc, scalar(arr.cells[i])])
        const val = e.operandToScalarCell(res)
        out[i] = val
        acc = scalar(val)
      }
      return arrayOperand(arr.rows, arr.cols, out)
    },

    BYROW: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const arr = evalArray(e, sheet, args[0])
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const fn = evalLambdaArg(e, sheet, args[1], 1)
      if ('kind' in fn) return scalar(fn)
      const out: Value[] = new Array(arr.rows)
      for (let r = 0; r < arr.rows; r++) {
        const rowSlice = arr.cells.slice(r * arr.cols, (r + 1) * arr.cols)
        const res = e.invokeLambdaOps(fn, [arrayOperand(1, arr.cols, rowSlice)])
        out[r] = e.operandToScalarCell(res)
      }
      return arrayOperand(arr.rows, 1, out)
    },

    BYCOL: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const arr = evalArray(e, sheet, args[0])
      if ('kind' in arr) return scalar(arr)
      if (arr.rows === 0 || arr.cols === 0) return fail(ERR.calc)
      const fn = evalLambdaArg(e, sheet, args[1], 1)
      if ('kind' in fn) return scalar(fn)
      const out: Value[] = new Array(arr.cols)
      for (let c = 0; c < arr.cols; c++) {
        const colSlice: Value[] = new Array(arr.rows)
        for (let r = 0; r < arr.rows; r++) colSlice[r] = arr.cells[r * arr.cols + c]
        const res = e.invokeLambdaOps(fn, [arrayOperand(arr.rows, 1, colSlice)])
        out[c] = e.operandToScalarCell(res)
      }
      return arrayOperand(1, arr.cols, out)
    },

    MAKEARRAY: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const rowsF = numberArg(e, sheet, args[0])
      if (typeof rowsF !== 'number') return scalar(rowsF)
      const colsF = numberArg(e, sheet, args[1])
      if (typeof colsF !== 'number') return scalar(colsF)
      if (!Number.isFinite(rowsF) || !Number.isFinite(colsF)) return fail(ERR.num)
      const rows = Math.trunc(rowsF)
      const cols = Math.trunc(colsF)
      if (rows <= 0 || cols <= 0) return fail(ERR.value)
      const boundErr = checkArrayBounds(rows, cols)
      if (boundErr) return scalar(boundErr)
      const fn = evalLambdaArg(e, sheet, args[2], 2)
      if ('kind' in fn) return scalar(fn)
      const out: Value[] = new Array(rows * cols)
      for (let r = 0; r < rows; r++) {
        for (let c = 0; c < cols; c++) {
          const res = e.invokeLambdaOps(fn, [scalar(num(r + 1)), scalar(num(c + 1))])
          out[r * cols + c] = e.operandToScalarCell(res)
        }
      }
      return arrayOperand(rows, cols, out)
    },
  }
}
