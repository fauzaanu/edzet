// Financial functions (Tier 2).
// Mirrors internal/spreadsheets/functions_financial.go.
import type { Evaluator, Fn, FormulaRuntime, Node, Value } from './formula'
import { parseDateTimeParts } from './formulaDatetime'

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'
const normalizeZero = (x: number) => (x === 0 ? 0 : x)
const roundHalf = (x: number) => Math.floor(x + 0.5)

const BRACKET_GRID = [
  -0.999999, -0.9999, -0.999, -0.99, -0.95, -0.9, -0.8, -0.7, -0.6, -0.5,
  -0.4, -0.3, -0.2, -0.1, -0.05, -0.01, 0.0, 0.01, 0.05, 0.1, 0.2, 0.3,
  0.5, 0.75, 1.0, 1.5, 2.0, 3.0, 5.0, 10.0, 20.0, 50.0, 100.0, 500.0, 1000.0,
]

function solveRoot1D(guess: number, scale: number, f: (r: number) => number, df: (r: number) => number): number | null {
  const s = scale < 1.0 ? 1.0 : scale
  const tolF = 1e-11 * s
  const looseF = 1e-7 * s

  // Newton-Raphson from guess.
  let r = guess
  for (let iter = 0; iter < 100; iter++) {
    if (r <= -1.0 || !Number.isFinite(r)) break
    const y = f(r)
    if (!Number.isFinite(y)) break
    if (Math.abs(y) <= tolF) return r
    const dy = df(r)
    if (dy === 0 || !Number.isFinite(dy)) break
    let next = r - y / dy
    if (next <= -1.0) next = 0.5 * (r - 1.0)
    if (Math.abs(next - r) <= 1e-12 * Math.max(1.0, Math.abs(next))) {
      const yn = f(next)
      if (Number.isFinite(yn) && Math.abs(yn) <= looseF) return next
      break
    }
    r = next
  }

  // Bracketed bisection fallback.
  let bestDist = Infinity
  let foundBracket = false
  let bestLo = 0
  let bestHi = 0
  let bestFLo = 0

  let prevX = BRACKET_GRID[0]
  let prevY = f(prevX)
  for (let i = 1; i < BRACKET_GRID.length; i++) {
    const curX = BRACKET_GRID[i]
    const curY = f(curX)
    if (Number.isFinite(curY) && Math.abs(curY) <= tolF) return curX
    if (Number.isFinite(prevY) && Number.isFinite(curY)) {
      if ((prevY < 0 && curY > 0) || (prevY > 0 && curY < 0)) {
        const mid = 0.5 * (prevX + curX)
        const dist = Math.abs(mid - guess)
        if (dist < bestDist) {
          bestDist = dist
          foundBracket = true
          bestLo = prevX
          bestHi = curX
          bestFLo = prevY
        }
      }
    }
    prevX = curX
    prevY = curY
  }
  if (!foundBracket) return null

  let lo = bestLo
  let hi = bestHi
  let fLo = bestFLo
  for (let iter = 0; iter < 100; iter++) {
    const mid = 0.5 * (lo + hi)
    const fMid = f(mid)
    if (!Number.isFinite(fMid)) return null
    if (Math.abs(fMid) <= tolF || hi - lo <= 1e-13 * Math.max(1.0, Math.abs(mid))) {
      return Math.abs(fMid) <= looseF ? mid : null
    }
    if ((fLo < 0 && fMid < 0) || (fLo > 0 && fMid > 0)) {
      lo = mid
      fLo = fMid
    } else {
      hi = mid
    }
  }
  const mid = 0.5 * (lo + hi)
  return Math.abs(f(mid)) <= looseF ? mid : null
}

function hasSignChange(vals: number[]): boolean {
  let hasPos = false
  let hasNeg = false
  for (let i = 0; i < vals.length; i++) {
    if (vals[i] > 0) hasPos = true
    else if (vals[i] < 0) hasNeg = true
  }
  return hasPos && hasNeg
}

export function buildFinancialFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const {
    ERR, num, error, scalar, fail, arity, numberArg, numbers,
    refRows, refCols, roundTo, numberResult,
  } = rt

  function optionalNumberArg(e: Evaluator, sheet: number, args: Node[], idx: number, def: number): number | Value {
    if (idx >= args.length || isEmptyNode(args[idx])) return def
    return numberArg(e, sheet, args[idx])
  }

  function calcPMT(rate: number, nper: number, pv: number, fv: number, typ: number): number | string {
    if (nper === 0) return ERR.num
    if (rate === 0) return -(pv + fv) / nper
    const pvif = Math.pow(1.0 + rate, nper)
    if (!Number.isFinite(pvif)) return ERR.num
    const denom = (1.0 + rate * typ) * (pvif - 1.0)
    if (denom === 0) return ERR.num
    return (-rate * (pv * pvif + fv)) / denom
  }

  function calcFV(rate: number, nper: number, pmt: number, pv: number, typ: number): number | string {
    if (rate === 0) return -(pv + pmt * nper)
    const pvif = Math.pow(1.0 + rate, nper)
    if (!Number.isFinite(pvif)) return ERR.num
    return -(pv * pvif + (pmt * (1.0 + rate * typ) * (pvif - 1.0)) / rate)
  }

  function calcPV(rate: number, nper: number, pmt: number, fv: number, typ: number): number | string {
    if (rate === 0) return -(fv + pmt * nper)
    const pvif = Math.pow(1.0 + rate, nper)
    if (!Number.isFinite(pvif) || pvif === 0) return ERR.num
    return -(fv + (pmt * (1.0 + rate * typ) * (pvif - 1.0)) / rate) / pvif
  }

  function calcIPMT(rate: number, per: number, nper: number, pv: number, fv: number, typ: number): number | string {
    if (per < 1 || per > nper || nper <= 0) return ERR.num
    if (rate === 0) return 0
    if (typ !== 0 && per === 1) return 0
    const pmt = calcPMT(rate, nper, pv, fv, typ)
    if (typeof pmt === 'string') return pmt
    const bal = calcFV(rate, per - 1.0, pmt, pv, typ)
    if (typeof bal === 'string') return bal
    if (typ !== 0) {
      if (1.0 + rate === 0) return ERR.div0
      return (bal * rate) / (1.0 + rate)
    }
    return bal * rate
  }

  function collectCashFlowDates(
    e: Evaluator,
    sheet: number,
    valNode: Node,
    dateNode: Node,
  ): { vals: number[]; dates: number[] } | Value {
    const opV = e.eval(sheet, valNode)
    const opD = e.eval(sheet, dateNode)
    if (opV.lambda || opD.lambda) return error(ERR.value)
    if (!opV.range && !opV.array && opV.value.kind === 'error') return opV.value
    if (!opD.range && !opD.array && opD.value.kind === 'error') return opD.value
    const rowsV = opV.range ? refRows(opV.ref) : opV.array ? opV.array.rows : 1
    const colsV = opV.range ? refCols(opV.ref) : opV.array ? opV.array.cols : 1
    const rowsD = opD.range ? refRows(opD.ref) : opD.array ? opD.array.rows : 1
    const colsD = opD.range ? refCols(opD.ref) : opD.array ? opD.array.cols : 1
    const lenV = rowsV * colsV
    const lenD = rowsD * colsD
    if (lenV !== lenD || lenV === 0) return error(ERR.num)

    const vals: number[] = []
    const dates: number[] = []
    for (let i = 0; i < lenV; i++) {
      const vv = opV.range ? e.at(opV.ref, Math.floor(i / colsV), i % colsV) : opV.array ? opV.array.cells[i] : opV.value
      const dv = opD.range ? e.at(opD.ref, Math.floor(i / colsD), i % colsD) : opD.array ? opD.array.cells[i] : opD.value
      if (vv.kind === 'error') return vv
      if (dv.kind === 'error') return dv

      let cf: number
      if (vv.kind === 'number') cf = vv.num
      else if (vv.kind === 'empty') cf = 0
      else return error(ERR.value)

      let ds: number
      if (dv.kind === 'number') {
        ds = Math.trunc(dv.num)
      } else if (dv.kind === 'text') {
        const parsed = parseDateTimeParts(dv.text, e.date1904)
        if (!parsed.hasDate && !parsed.hasTime) return error(ERR.value)
        ds = Math.trunc(parsed.dateSerial + parsed.timeFrac)
      } else {
        return error(ERR.value)
      }
      if (ds < 0) return error(ERR.num)
      vals.push(cf)
      dates.push(ds)
    }
    const d0 = dates[0]
    for (let i = 0; i < dates.length; i++) {
      if (dates[i] < d0) return error(ERR.num)
    }
    return { vals, dates }
  }

  return {
    PMT: (e, sheet, args) => {
      if (!arity(args, 3, 5)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const nper = numberArg(e, sheet, args[1])
      if (typeof nper !== 'number') return scalar(nper)
      const pv = numberArg(e, sheet, args[2])
      if (typeof pv !== 'number') return scalar(pv)
      const fv = optionalNumberArg(e, sheet, args, 3, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const res = calcPMT(rate, nper, pv, fv, typF !== 0 ? 1 : 0)
      return typeof res === 'string' ? fail(res) : scalar(numberResult(normalizeZero(res)))
    },

    IPMT: (e, sheet, args) => {
      if (!arity(args, 4, 6)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const per = numberArg(e, sheet, args[1])
      if (typeof per !== 'number') return scalar(per)
      const nper = numberArg(e, sheet, args[2])
      if (typeof nper !== 'number') return scalar(nper)
      const pv = numberArg(e, sheet, args[3])
      if (typeof pv !== 'number') return scalar(pv)
      const fv = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 5, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const res = calcIPMT(rate, per, nper, pv, fv, typF !== 0 ? 1 : 0)
      return typeof res === 'string' ? fail(res) : scalar(numberResult(normalizeZero(res)))
    },

    PPMT: (e, sheet, args) => {
      if (!arity(args, 4, 6)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const per = numberArg(e, sheet, args[1])
      if (typeof per !== 'number') return scalar(per)
      const nper = numberArg(e, sheet, args[2])
      if (typeof nper !== 'number') return scalar(nper)
      const pv = numberArg(e, sheet, args[3])
      if (typeof pv !== 'number') return scalar(pv)
      const fv = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 5, 0)
      if (typeof typF !== 'number') return scalar(typF)
      if (per < 1 || per > nper || nper <= 0) return fail(ERR.num)
      const typ = typF !== 0 ? 1 : 0
      const pmt = calcPMT(rate, nper, pv, fv, typ)
      if (typeof pmt === 'string') return fail(pmt)
      const ipmt = calcIPMT(rate, per, nper, pv, fv, typ)
      if (typeof ipmt === 'string') return fail(ipmt)
      return scalar(numberResult(normalizeZero(pmt - ipmt)))
    },

    PV: (e, sheet, args) => {
      if (!arity(args, 3, 5)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const nper = numberArg(e, sheet, args[1])
      if (typeof nper !== 'number') return scalar(nper)
      const pmt = numberArg(e, sheet, args[2])
      if (typeof pmt !== 'number') return scalar(pmt)
      const fv = optionalNumberArg(e, sheet, args, 3, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const res = calcPV(rate, nper, pmt, fv, typF !== 0 ? 1 : 0)
      return typeof res === 'string' ? fail(res) : scalar(numberResult(normalizeZero(res)))
    },

    FV: (e, sheet, args) => {
      if (!arity(args, 3, 5)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const nper = numberArg(e, sheet, args[1])
      if (typeof nper !== 'number') return scalar(nper)
      const pmt = numberArg(e, sheet, args[2])
      if (typeof pmt !== 'number') return scalar(pmt)
      const pv = optionalNumberArg(e, sheet, args, 3, 0)
      if (typeof pv !== 'number') return scalar(pv)
      const typF = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const res = calcFV(rate, nper, pmt, pv, typF !== 0 ? 1 : 0)
      return typeof res === 'string' ? fail(res) : scalar(numberResult(normalizeZero(res)))
    },

    NPER: (e, sheet, args) => {
      if (!arity(args, 3, 5)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      const pmt = numberArg(e, sheet, args[1])
      if (typeof pmt !== 'number') return scalar(pmt)
      const pv = numberArg(e, sheet, args[2])
      if (typeof pv !== 'number') return scalar(pv)
      const fv = optionalNumberArg(e, sheet, args, 3, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const typ = typF !== 0 ? 1 : 0
      if (rate === 0) {
        if (pmt === 0) return fail(ERR.div0)
        return scalar(numberResult(normalizeZero(-(pv + fv) / pmt)))
      }
      if (rate <= -1) return fail(ERR.num)
      const z = (pmt * (1.0 + rate * typ)) / rate
      const den = pv + z
      if (den === 0) return fail(ERR.num)
      const ratio = (z - fv) / den
      if (ratio <= 0 || !Number.isFinite(ratio)) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(Math.log(ratio) / Math.log1p(rate))))
    },

    RATE: (e, sheet, args) => {
      if (!arity(args, 3, 6)) return fail(ERR.value)
      const nper = numberArg(e, sheet, args[0])
      if (typeof nper !== 'number') return scalar(nper)
      const pmt = numberArg(e, sheet, args[1])
      if (typeof pmt !== 'number') return scalar(pmt)
      const pv = numberArg(e, sheet, args[2])
      if (typeof pv !== 'number') return scalar(pv)
      const fv = optionalNumberArg(e, sheet, args, 3, 0)
      if (typeof fv !== 'number') return scalar(fv)
      const typF = optionalNumberArg(e, sheet, args, 4, 0)
      if (typeof typF !== 'number') return scalar(typF)
      const guess = optionalNumberArg(e, sheet, args, 5, 0.1)
      if (typeof guess !== 'number') return scalar(guess)
      if (nper <= 0) return fail(ERR.num)
      const typ = typF !== 0 ? 1 : 0
      const scale = Math.abs(pv) + Math.abs(fv) + Math.abs(pmt) * nper

      const f = (r: number) => {
        if (Math.abs(r) < 1e-12) return pv + pmt * nper + fv
        const t = Math.pow(1.0 + r, nper)
        return pv * t + (pmt * (1.0 + r * typ) * (t - 1.0)) / r + fv
      }
      const df = (r: number) => {
        if (Math.abs(r) < 1e-12) return pv * nper + (pmt * nper * (nper - 1.0 + 2.0 * typ)) / 2.0
        const t = Math.pow(1.0 + r, nper)
        const dt = nper * Math.pow(1.0 + r, nper - 1.0)
        const ann =
          (pmt * typ * (t - 1.0) + pmt * (1.0 + r * typ) * dt) / r -
          (pmt * (1.0 + r * typ) * (t - 1.0)) / (r * r)
        return pv * dt + ann
      }

      let r = solveRoot1D(guess, scale, f, df)
      if (r === null) return fail(ERR.num)
      if (Math.abs(r) < 1e-13 && Math.abs(pv + pmt * nper + fv) <= 1e-11 * Math.max(1.0, scale)) {
        r = 0
      }
      return scalar(numberResult(normalizeZero(r)))
    },

    NPV: (e, sheet, args) => {
      if (!arity(args, 2, -1)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      if (rate === -1.0) return fail(ERR.div0)
      const vals = numbers(e, sheet, args.slice(1))
      if (!Array.isArray(vals)) return scalar(vals)
      let sum = 0
      for (let i = 0; i < vals.length; i++) {
        sum += vals[i] / Math.pow(1.0 + rate, i + 1)
      }
      return scalar(numberResult(normalizeZero(sum)))
    },

    XNPV: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const rate = numberArg(e, sheet, args[0])
      if (typeof rate !== 'number') return scalar(rate)
      if (rate <= -1.0) return fail(ERR.num)
      const data = collectCashFlowDates(e, sheet, args[1], args[2])
      if ('kind' in data) return scalar(data)
      const { vals, dates } = data
      const d0 = dates[0]
      let sum = 0
      for (let i = 0; i < vals.length; i++) {
        sum += vals[i] / Math.pow(1.0 + rate, (dates[i] - d0) / 365.0)
      }
      return scalar(numberResult(normalizeZero(sum)))
    },

    IRR: (e, sheet, args) => {
      if (!arity(args, 1, 2)) return fail(ERR.value)
      const vals = numbers(e, sheet, args.slice(0, 1))
      if (!Array.isArray(vals)) return scalar(vals)
      const guess = optionalNumberArg(e, sheet, args, 1, 0.1)
      if (typeof guess !== 'number') return scalar(guess)
      if (vals.length < 2 || !hasSignChange(vals)) return fail(ERR.num)
      let scale = 0
      for (let i = 0; i < vals.length; i++) scale += Math.abs(vals[i])
      const f = (r: number) => {
        let sum = 0
        const base = 1.0 + r
        for (let i = 0; i < vals.length; i++) sum += vals[i] / Math.pow(base, i)
        return sum
      }
      const df = (r: number) => {
        let sum = 0
        const base = 1.0 + r
        for (let i = 1; i < vals.length; i++) sum -= (i * vals[i]) / Math.pow(base, i + 1)
        return sum
      }
      const r = solveRoot1D(guess, scale, f, df)
      return r === null ? fail(ERR.num) : scalar(numberResult(normalizeZero(r)))
    },

    XIRR: (e, sheet, args) => {
      if (!arity(args, 2, 3)) return fail(ERR.value)
      const data = collectCashFlowDates(e, sheet, args[0], args[1])
      if ('kind' in data) return scalar(data)
      const guess = optionalNumberArg(e, sheet, args, 2, 0.1)
      if (typeof guess !== 'number') return scalar(guess)
      const { vals, dates } = data
      if (vals.length < 2 || !hasSignChange(vals)) return fail(ERR.num)
      const d0 = dates[0]
      const years = dates.map(d => (d - d0) / 365.0)
      let scale = 0
      for (let i = 0; i < vals.length; i++) scale += Math.abs(vals[i])
      const f = (r: number) => {
        let sum = 0
        const base = 1.0 + r
        for (let i = 0; i < vals.length; i++) sum += vals[i] / Math.pow(base, years[i])
        return sum
      }
      const df = (r: number) => {
        let sum = 0
        const base = 1.0 + r
        for (let i = 0; i < vals.length; i++) {
          if (years[i] !== 0) sum -= (years[i] * vals[i]) / Math.pow(base, years[i] + 1.0)
        }
        return sum
      }
      const r = solveRoot1D(guess, scale, f, df)
      return r === null ? fail(ERR.num) : scalar(numberResult(normalizeZero(r)))
    },

    MIRR: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const vals = numbers(e, sheet, args.slice(0, 1))
      if (!Array.isArray(vals)) return scalar(vals)
      const financeRate = numberArg(e, sheet, args[1])
      if (typeof financeRate !== 'number') return scalar(financeRate)
      const reinvestRate = numberArg(e, sheet, args[2])
      if (typeof reinvestRate !== 'number') return scalar(reinvestRate)
      if (vals.length < 2 || !hasSignChange(vals)) return fail(ERR.div0)
      if (financeRate === -1.0 || reinvestRate === -1.0) return fail(ERR.div0)
      const n = vals.length
      let npvPos = 0
      let npvNeg = 0
      for (let i = 0; i < n; i++) {
        const cf = vals[i]
        if (cf > 0) npvPos += cf / Math.pow(1.0 + reinvestRate, i + 1)
        else if (cf < 0) npvNeg += cf / Math.pow(1.0 + financeRate, i + 1)
      }
      const denom = npvNeg * (1.0 + financeRate)
      if (denom === 0) return fail(ERR.div0)
      const ratio = (-npvPos * Math.pow(1.0 + reinvestRate, n)) / denom
      if (ratio < 0 || !Number.isFinite(ratio)) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(Math.pow(ratio, 1.0 / (n - 1)) - 1.0)))
    },

    SLN: (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const cost = numberArg(e, sheet, args[0])
      if (typeof cost !== 'number') return scalar(cost)
      const salvage = numberArg(e, sheet, args[1])
      if (typeof salvage !== 'number') return scalar(salvage)
      const life = numberArg(e, sheet, args[2])
      if (typeof life !== 'number') return scalar(life)
      if (life === 0) return fail(ERR.div0)
      return scalar(numberResult(normalizeZero((cost - salvage) / life)))
    },

    DB: (e, sheet, args) => {
      if (!arity(args, 4, 5)) return fail(ERR.value)
      const cost = numberArg(e, sheet, args[0])
      if (typeof cost !== 'number') return scalar(cost)
      const salvage = numberArg(e, sheet, args[1])
      if (typeof salvage !== 'number') return scalar(salvage)
      const life = numberArg(e, sheet, args[2])
      if (typeof life !== 'number') return scalar(life)
      const period = numberArg(e, sheet, args[3])
      if (typeof period !== 'number') return scalar(period)
      const monthF = optionalNumberArg(e, sheet, args, 4, 12)
      if (typeof monthF !== 'number') return scalar(monthF)
      const month = Math.trunc(monthF)
      if (cost < 0 || salvage < 0 || life <= 0 || period < 1 || month < 1 || month > 12) return fail(ERR.num)
      const maxPeriod = month < 12 ? life + 1.0 : life
      if (period > maxPeriod) return fail(ERR.num)
      if (cost === 0) return scalar(num(0))
      const rate = roundTo(1.0 - Math.pow(salvage / cost, 1.0 / life), 3, roundHalf)
      const p = Math.trunc(period)
      let total = 0
      let dep = 0
      for (let i = 1; i <= p; i++) {
        if (i === 1) dep = (cost * rate * month) / 12.0
        else if (i > life) dep = ((cost - total) * rate * (12.0 - month)) / 12.0
        else dep = (cost - total) * rate
        total += dep
      }
      return scalar(numberResult(normalizeZero(dep)))
    },

    DDB: (e, sheet, args) => {
      if (!arity(args, 4, 5)) return fail(ERR.value)
      const cost = numberArg(e, sheet, args[0])
      if (typeof cost !== 'number') return scalar(cost)
      const salvage = numberArg(e, sheet, args[1])
      if (typeof salvage !== 'number') return scalar(salvage)
      const life = numberArg(e, sheet, args[2])
      if (typeof life !== 'number') return scalar(life)
      const period = numberArg(e, sheet, args[3])
      if (typeof period !== 'number') return scalar(period)
      const factor = optionalNumberArg(e, sheet, args, 4, 2)
      if (typeof factor !== 'number') return scalar(factor)
      if (cost < 0 || salvage < 0 || life <= 0 || period <= 0 || factor <= 0 || period > life) return fail(ERR.num)
      if (cost <= salvage) return scalar(num(0))
      const rate = factor / life
      if (rate >= 1.0) {
        return period <= 1.0 ? scalar(numberResult(normalizeZero(cost - salvage))) : scalar(num(0))
      }
      let oldVal: number
      let newVal: number
      if (period < 1.0) {
        oldVal = cost
        newVal = cost * Math.pow(1.0 - rate, period)
      } else {
        oldVal = cost * Math.pow(1.0 - rate, period - 1.0)
        newVal = cost * Math.pow(1.0 - rate, period)
      }
      if (oldVal < salvage) oldVal = salvage
      if (newVal < salvage) newVal = salvage
      const dep = Math.max(0, oldVal - newVal)
      return scalar(numberResult(normalizeZero(dep)))
    },

    EFFECT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const nominal = numberArg(e, sheet, args[0])
      if (typeof nominal !== 'number') return scalar(nominal)
      const npery = numberArg(e, sheet, args[1])
      if (typeof npery !== 'number') return scalar(npery)
      if (nominal <= 0 || npery < 1) return fail(ERR.num)
      const n = Math.trunc(npery)
      return scalar(numberResult(normalizeZero(Math.pow(1.0 + nominal / n, n) - 1.0)))
    },

    NOMINAL: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const effect = numberArg(e, sheet, args[0])
      if (typeof effect !== 'number') return scalar(effect)
      const npery = numberArg(e, sheet, args[1])
      if (typeof npery !== 'number') return scalar(npery)
      if (effect <= 0 || npery < 1) return fail(ERR.num)
      const n = Math.trunc(npery)
      return scalar(numberResult(normalizeZero(n * (Math.pow(1.0 + effect, 1.0 / n) - 1.0))))
    },
  }
}
