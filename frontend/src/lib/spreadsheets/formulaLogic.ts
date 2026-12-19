// Logical and error-handling functions.
// Mirrors internal/spreadsheets/functions_logic.go.
import type { Fn, FormulaRuntime, Value } from './formula'

export function buildLogicFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, num, bool, scalar, fail, arity, toBool, compareValues, arrayOperand } = rt

  return {
    IFS: (e, sheet, args) => {
      if (args.length < 2 || args.length % 2 !== 0) return fail(ERR.value)
      for (let i = 0; i < args.length; i += 2) {
        const cond = e.scalarOf(sheet, args[i])
        if (cond.kind === 'error') return scalar(cond)
        const truth = toBool(cond)
        if (typeof truth !== 'boolean') return scalar(truth)
        if (truth) return e.eval(sheet, args[i + 1])
      }
      return fail(ERR.na)
    },

    SWITCH: (e, sheet, args) => {
      if (args.length < 3) return fail(ERR.value)
      const expr = e.scalarOf(sheet, args[0])
      if (expr.kind === 'error') return scalar(expr)
      const hasDefault = args.length % 2 === 0
      const limit = hasDefault ? args.length - 1 : args.length
      for (let i = 1; i < limit; i += 2) {
        const cand = e.scalarOf(sheet, args[i])
        if (cand.kind === 'error') return scalar(cand)
        if (compareValues(expr, cand) === 0) return e.eval(sheet, args[i + 1])
      }
      return hasDefault ? e.eval(sheet, args[args.length - 1]) : fail(ERR.na)
    },

    XOR: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      let seen = false
      let trueCount = 0
      let failure: Value | null = null
      const take = (v: Value, fromRange: boolean) => {
        if (v.kind === 'error') { failure = v; return false }
        if (v.kind === 'empty' || (v.kind === 'text' && fromRange)) return true
        const truth = toBool(v)
        if (typeof truth !== 'boolean') { failure = truth; return false }
        seen = true
        if (truth) trueCount++
        return true
      }
      for (const arg of args) {
        const value = e.eval(sheet, arg)
        if (value.lambda) return fail(ERR.value)
        if (value.array) {
          for (const v of value.array.cells) if (!take(v, true)) break
        } else if (value.range) e.each(value.ref, v => take(v, true))
        else take(value.value, false)
        if (failure) return scalar(failure)
      }
      return seen ? scalar(bool(trueCount % 2 === 1)) : fail(ERR.value)
    },

    IFNA: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const op = e.eval(sheet, args[0])
      if (op.array) {
        if (!op.array.cells.some(v => v.kind === 'error' && v.text === ERR.na)) return op
        const fb = e.scalarOf(sheet, args[1])
        return arrayOperand(op.array.rows, op.array.cols, op.array.cells.map(v => v.kind === 'error' && v.text === ERR.na ? fb : v))
      }
      const v = e.extractScalar(op)
      return v.kind === 'error' && v.text === ERR.na ? e.eval(sheet, args[1]) : op
    },

    ISBLANK: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      return scalar(bool(e.scalarOf(sheet, args[0]).kind === 'empty'))
    },

    ISNUMBER: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      return scalar(bool(e.scalarOf(sheet, args[0]).kind === 'number'))
    },

    ISTEXT: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      return scalar(bool(e.scalarOf(sheet, args[0]).kind === 'text'))
    },

    ISLOGICAL: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      return scalar(bool(e.scalarOf(sheet, args[0]).kind === 'bool'))
    },

    ISERROR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      return scalar(bool(e.scalarOf(sheet, args[0]).kind === 'error'))
    },

    ISNA: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      return scalar(bool(v.kind === 'error' && v.text === ERR.na))
    },

    ISERR: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      return scalar(bool(v.kind === 'error' && v.text !== ERR.na))
    },

    'ERROR.TYPE': (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const v = e.scalarOf(sheet, args[0])
      if (v.kind !== 'error') return fail(ERR.na)
      switch (v.text) {
        case ERR.null: return scalar(num(1))
        case ERR.div0: return scalar(num(2))
        case ERR.value: return scalar(num(3))
        case ERR.ref: return scalar(num(4))
        case ERR.name: return scalar(num(5))
        case ERR.num: return scalar(num(6))
        case ERR.na: return scalar(num(7))
        case ERR.spill: return scalar(num(9))
        case ERR.blocked: return scalar(num(13))
        case ERR.calc: return scalar(num(14))
      }
      return fail(ERR.na)
    },

    NA: (_e, _sheet, args) => {
      if (!arity(args, 0, 0)) return fail(ERR.value)
      return fail(ERR.na)
    },
  }
}
