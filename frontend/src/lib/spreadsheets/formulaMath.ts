// Math and rounding functions (Tier 1c).
// Mirrors internal/spreadsheets/functions_math.go.
import type { Fn, FormulaRuntime, Node } from './formula'

const MAX_SAFE_INT = 9007199254740992 // 2^53
const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'
const normalizeZero = (x: number) => (x === 0 ? 0 : x)

function gcdInt(a: number, b: number): number {
  while (b !== 0) {
    const t = a % b
    a = b
    b = t
  }
  return a
}

export function buildMathFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const { ERR, num, scalar, fail, arity, numberArg, numbers, round15, roundTo, numberResult } = rt

  return {
    INT: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult(normalizeZero(Math.floor(x)))) : scalar(x)
    },

    TRUNC: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      let digits = 0
      if (args.length === 2 && !isEmptyNode(args[1])) {
        const d = numberArg(e, sheet, args[1])
        if (typeof d !== 'number') return scalar(d)
        digits = d
      }
      return scalar(numberResult(normalizeZero(roundTo(x, Math.trunc(digits), Math.floor))))
    },

    MOD: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const n = numberArg(e, sheet, args[0])
      if (typeof n !== 'number') return scalar(n)
      const d = numberArg(e, sheet, args[1])
      if (typeof d !== 'number') return scalar(d)
      if (d === 0) return fail(ERR.div0)
      const q = Math.floor(round15(n / d))
      return scalar(numberResult(normalizeZero(round15(n - d * q))))
    },

    POWER: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const p = numberArg(e, sheet, args[1])
      if (typeof p !== 'number') return scalar(p)
      if (x === 0 && p < 0) return fail(ERR.div0)
      return scalar(numberResult(Math.pow(x, p)))
    },

    SQRT: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      return x < 0 ? fail(ERR.num) : scalar(numberResult(Math.sqrt(x)))
    },

    SIGN: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      return scalar(num(x > 0 ? 1 : x < 0 ? -1 : 0))
    },

    CEILING: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const s = numberArg(e, sheet, args[1])
      if (typeof s !== 'number') return scalar(s)
      if (s === 0 || x === 0) return scalar(num(0))
      if (x > 0 && s < 0) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(round15(Math.ceil(round15(x / s)) * s))))
    },

    FLOOR: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const s = numberArg(e, sheet, args[1])
      if (typeof s !== 'number') return scalar(s)
      if (s === 0) return fail(ERR.div0)
      if (x === 0) return scalar(num(0))
      if (x > 0 && s < 0) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(round15(Math.floor(round15(x / s)) * s))))
    },

    MROUND: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const m = numberArg(e, sheet, args[1])
      if (typeof m !== 'number') return scalar(m)
      if (m === 0 || x === 0) return scalar(num(0))
      if ((x > 0 && m < 0) || (x < 0 && m > 0)) return fail(ERR.num)
      const q = Math.floor(round15(x / m) + 0.5)
      return scalar(numberResult(normalizeZero(round15(q * m))))
    },

    PI: (_e, _sheet, args) => {
      if (!arity(args, 0, 0)) return fail(ERR.value)
      return scalar(num(Math.PI))
    },

    EXP: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult(Math.exp(x))) : scalar(x)
    },

    LN: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      return x <= 0 ? fail(ERR.num) : scalar(numberResult(Math.log(x)))
    },

    LOG: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      let base = 10
      if (args.length === 2 && !isEmptyNode(args[1])) {
        const b = numberArg(e, sheet, args[1])
        if (typeof b !== 'number') return scalar(b)
        base = b
      }
      if (x <= 0 || base <= 0 || base === 1) return fail(ERR.num)
      return scalar(numberResult(base === 10 ? Math.log10(x) : Math.log(x) / Math.log(base)))
    },

    LOG10: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      return x <= 0 ? fail(ERR.num) : scalar(numberResult(Math.log10(x)))
    },

    RAND: (e, _sheet, args) => {
      if (!arity(args, 0, 0)) return fail(ERR.value)
      return scalar(num(e.rand()))
    },

    RANDBETWEEN: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const bottom = numberArg(e, sheet, args[0])
      if (typeof bottom !== 'number') return scalar(bottom)
      const top = numberArg(e, sheet, args[1])
      if (typeof top !== 'number') return scalar(top)
      const lo = Math.ceil(bottom)
      const hi = Math.floor(top)
      if (bottom > top || lo > hi) return fail(ERR.num)
      let r = e.rand()
      if (r < 0) r = 0
      if (r >= 1) r = 1 - Number.EPSILON
      return scalar(numberResult(lo + Math.floor(r * (hi - lo + 1))))
    },

    PRODUCT: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const values = numbers(e, sheet, args)
      if (!Array.isArray(values)) return scalar(values)
      if (values.length === 0) return scalar(num(0))
      let prod = 1
      for (const v of values) prod *= v
      return scalar(numberResult(normalizeZero(round15(prod))))
    },

    QUOTIENT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const numerator = numberArg(e, sheet, args[0])
      if (typeof numerator !== 'number') return scalar(numerator)
      const denominator = numberArg(e, sheet, args[1])
      if (typeof denominator !== 'number') return scalar(denominator)
      if (denominator === 0) return fail(ERR.div0)
      return scalar(numberResult(normalizeZero(Math.trunc(round15(numerator / denominator)))))
    },

    GCD: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const values = numbers(e, sheet, args)
      if (!Array.isArray(values)) return scalar(values)
      let res = 0
      let seen = false
      for (const n of values) {
        if (!Number.isFinite(n) || n < 0 || n >= MAX_SAFE_INT) return fail(ERR.num)
        const v = Math.trunc(n)
        res = seen ? gcdInt(res, v) : v
        seen = true
      }
      return scalar(num(res))
    },

    LCM: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const values = numbers(e, sheet, args)
      if (!Array.isArray(values)) return scalar(values)
      let res = 0
      let seen = false
      let hasZero = false
      for (const n of values) {
        if (!Number.isFinite(n) || n < 0 || n >= MAX_SAFE_INT) return fail(ERR.num)
        const v = Math.trunc(n)
        if (v === 0) { hasZero = true; seen = true; res = 0; continue }
        if (hasZero) continue
        if (!seen) { res = v; seen = true; continue }
        const g = gcdInt(res, v)
        const next = (res / g) * v
        if (!Number.isFinite(next) || next >= MAX_SAFE_INT) return fail(ERR.num)
        res = next
      }
      return scalar(num(res))
    },

    FACT: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      if (!Number.isFinite(x) || x < 0) return fail(ERR.num)
      const n = Math.trunc(x)
      if (n > 170) return fail(ERR.num)
      let res = 1
      for (let i = 2; i <= n; i++) res *= i
      return scalar(numberResult(res))
    },

    COMBIN: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const nf = numberArg(e, sheet, args[0])
      if (typeof nf !== 'number') return scalar(nf)
      const kf = numberArg(e, sheet, args[1])
      if (typeof kf !== 'number') return scalar(kf)
      if (!Number.isFinite(nf) || !Number.isFinite(kf) || nf < 0 || kf < 0) return fail(ERR.num)
      const n = Math.trunc(nf)
      let k = Math.trunc(kf)
      if (k > n) return fail(ERR.num)
      if (k === 0 || k === n) return scalar(num(1))
      if (k > n - k) k = n - k
      let res = 1
      for (let i = 1; i <= k; i++) {
        res = (res * (n - k + i)) / i
        if (!Number.isFinite(res)) return fail(ERR.num)
      }
      if (res < 1e15) res = Math.round(res)
      return scalar(numberResult(res))
    },

    PERMUT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const nf = numberArg(e, sheet, args[0])
      if (typeof nf !== 'number') return scalar(nf)
      const kf = numberArg(e, sheet, args[1])
      if (typeof kf !== 'number') return scalar(kf)
      if (!Number.isFinite(nf) || !Number.isFinite(kf) || nf < 0 || kf < 0) return fail(ERR.num)
      const n = Math.trunc(nf)
      const k = Math.trunc(kf)
      if (k > n) return fail(ERR.num)
      if (k === 0) return scalar(num(1))
      let res = 1
      for (let i = 0; i < k; i++) {
        res *= n - i
        if (!Number.isFinite(res)) return fail(ERR.num)
      }
      return scalar(numberResult(res))
    },

    SIN: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult(Math.sin(x))) : scalar(x)
    },

    COS: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult(Math.cos(x))) : scalar(x)
    },

    TAN: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult(Math.tan(x))) : scalar(x)
    },

    RADIANS: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult((x * Math.PI) / 180)) : scalar(x)
    },

    DEGREES: (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      return typeof x === 'number' ? scalar(numberResult((x * 180) / Math.PI)) : scalar(x)
    },
  }
}
