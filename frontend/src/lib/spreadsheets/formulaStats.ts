// Statistics, ranking, regression, and probability distribution functions (Tier 2).
// Mirrors internal/spreadsheets/functions_stats.go.
import type { Evaluator, Fn, FormulaRuntime, Node, Value } from './formula'

const isEmptyNode = (n: Node | undefined) => !n || n.type === 'empty'
const normalizeZero = (x: number) => (x === 0 ? 0 : x)

const INV_SQRT_2PI = 0.39894228040143267793994605993438
const LOG_SQRT_2PI = 0.91893853320467274178032973640562
const SQRT2 = Math.SQRT2
const INV_SQRT_PI = 0.56418958354775628694807945156077

// Cody's rational Chebyshev approximation for erfc(x) (full float64 precision).
function erfc(x: number): number {
  const y = Math.abs(x)
  let res: number

  if (y <= 0.46875) {
    const z = y * y
    const p =
      ((((1.85777706184603153e-01 * z + 3.16112374387056560e+00) * z + 1.13864154151050156e+02) * z +
        3.77485237685302021e+02) * z + 3.20937758913846947e+03)
    const q =
      ((((1.0 * z + 2.36012909523441209e+01) * z + 2.44024637934444173e+02) * z +
        1.28261652607737228e+03) * z + 2.84423683343917062e+03)
    const erfY = (y * p) / q
    return x < 0 ? 1 + erfY : 1 - erfY
  }

  if (y <= 4.0) {
    const p =
      ((((((((2.15311535474403846e-08 * y + 5.64188496988670089e-01) * y +
        8.88314979438837594e+00) * y + 6.61191906371416295e+01) * y +
        2.98635138197400131e+02) * y + 8.81952221241769090e+02) * y +
        1.71204761263407058e+03) * y + 2.05107837782607147e+03) * y + 1.23033935479799725e+03)
    const q =
      ((((((((1.0 * y + 1.57449261107098347e+01) * y +
        1.17693950891312499e+02) * y + 5.37181101862009858e+02) * y +
        1.62138957456669019e+03) * y + 3.29079923573345963e+03) * y +
        4.36261909014324716e+03) * y + 3.43936767414372164e+03) * y + 1.23033935480374942e+03)
    const ysq = Math.floor(y * 16) / 16
    const del = (y - ysq) * (y + ysq)
    res = Math.exp(-ysq * ysq) * Math.exp(-del) * (p / q)
  } else {
    if (y >= 26.543) {
      res = 0
    } else {
      const z = 1.0 / (y * y)
      const p =
        (((((1.63153871373020978e-02 * z + 3.05326634961232344e-01) * z +
          3.60344899949804439e-01) * z + 1.25781726111229246e-01) * z +
          1.60837851487422766e-02) * z + 6.58749161529837803e-04)
      const q =
        (((((1.0 * z + 2.56852019228982242e+00) * z +
          1.87295284992346047e+00) * z + 5.27905102951428412e-01) * z +
          6.05183413124413191e-02) * z + 2.33520497626869185e-03)
      const ysq = Math.floor(y * 16) / 16
      const del = (y - ysq) * (y + ysq)
      res = Math.exp(-ysq * ysq) * Math.exp(-del) * (INV_SQRT_PI - z * (p / q)) / y
    }
  }
  return x < 0 ? 2.0 - res : res
}

function stdNormPDF(z: number): number {
  return INV_SQRT_2PI * Math.exp(-0.5 * z * z)
}

function stdNormCDF(z: number): number {
  return 0.5 * erfc(-z / SQRT2)
}

function stdNormInv(p: number): number {
  if (p === 0.5) return 0
  const a1 = -3.969683028665376e+01
  const a2 = 2.209460984245205e+02
  const a3 = -2.759285104469687e+02
  const a4 = 1.383577518672690e+02
  const a5 = -3.066479806614716e+01
  const a6 = 2.506628277459239e+00

  const b1 = -5.447609879822406e+01
  const b2 = 1.615858368580409e+02
  const b3 = -1.556989798598866e+02
  const b4 = 6.680131188771972e+01
  const b5 = -1.328068155288572e+01

  const c1 = -7.784894002430293e-03
  const c2 = -3.223964580411365e-01
  const c3 = -2.400758277161838e+00
  const c4 = -2.549732539343734e+00
  const c5 = 4.374664141464968e+00
  const c6 = 2.938163982698783e+00

  const d1 = 7.784695709041462e-03
  const d2 = 3.224671290700398e-01
  const d3 = 2.445134137142996e+00
  const d4 = 3.754408661907416e+00

  const pLow = 0.02425
  const pHigh = 1.0 - pLow

  let x: number
  if (p < pLow) {
    const q = Math.sqrt(-2.0 * Math.log(p))
    x = (((((c1 * q + c2) * q + c3) * q + c4) * q + c5) * q + c6) / ((((d1 * q + d2) * q + d3) * q + d4) * q + 1.0)
  } else if (p <= pHigh) {
    const q = p - 0.5
    const r = q * q
    x = (((((a1 * r + a2) * r + a3) * r + a4) * r + a5) * r + a6) * q / (((((b1 * r + b2) * r + b3) * r + b4) * r + b5) * r + 1.0)
  } else {
    const q = Math.sqrt(-2.0 * Math.log(1.0 - p))
    x = -(((((c1 * q + c2) * q + c3) * q + c4) * q + c5) * q + c6) / ((((d1 * q + d2) * q + d3) * q + d4) * q + 1.0)
  }

  for (let i = 0; i < 2; i++) {
    const err = stdNormCDF(x) - p
    const pdf = stdNormPDF(x)
    if (pdf === 0) break
    const u = err / pdf
    x -= u / (1.0 + 0.5 * x * u)
  }
  return x
}

const LANCZOS_P = [
  0.99999999999980993,
  676.5203681218851,
  -1259.1392167224028,
  771.32342877765313,
  -176.61502916214059,
  12.507343278686905,
  -0.13857109526572012,
  9.9843695780195716e-6,
  1.5056327351493116e-7,
]

function logGamma(x: number): number {
  if (x < 0.5) {
    return Math.log(Math.PI / Math.sin(Math.PI * x)) - logGamma(1.0 - x)
  }
  const z = x - 1.0
  let sum = LANCZOS_P[0]
  for (let i = 1; i < LANCZOS_P.length; i++) {
    sum += LANCZOS_P[i] / (z + i)
  }
  const t = z + 7.5
  return LOG_SQRT_2PI + (z + 0.5) * Math.log(t) - t + Math.log(sum)
}

function logGammaHalfDiff(a: number): number {
  if (a > 50.0) {
    const inv = 1.0 / a
    const inv2 = inv * inv
    return 0.5 * Math.log(a) - 0.125 * inv + (1.0 / 192.0) * inv * inv2 - (1.0 / 640.0) * inv * inv2 * inv2
  }
  return logGamma(a + 0.5) - logGamma(a)
}

function betacf(x: number, a: number, b: number): number {
  const maxIter = 400
  const eps = 3e-15
  const fpmin = 1e-300
  const qab = a + b
  const qap = a + 1.0
  const qam = a - 1.0
  let c = 1.0
  let d = 1.0 - (qab * x) / qap
  if (Math.abs(d) < fpmin) d = fpmin
  d = 1.0 / d
  let h = d
  for (let m = 1; m <= maxIter; m++) {
    const m2 = 2.0 * m
    let aa = (m * (b - m) * x) / ((qam + m2) * (a + m2))
    d = 1.0 + aa * d
    if (Math.abs(d) < fpmin) d = fpmin
    c = 1.0 + aa / c
    if (Math.abs(c) < fpmin) c = fpmin
    d = 1.0 / d
    h *= d * c

    aa = (-(a + m) * (qab + m) * x) / ((a + m2) * (qap + m2))
    d = 1.0 + aa * d
    if (Math.abs(d) < fpmin) d = fpmin
    c = 1.0 + aa / c
    if (Math.abs(c) < fpmin) c = fpmin
    d = 1.0 / d
    const del = d * c
    h *= del
    if (Math.abs(del - 1.0) < eps) break
  }
  return h
}

function regularizedBeta(x: number, a: number, b: number): number {
  if (x <= 0) return 0
  if (x >= 1) return 1
  let logBeta: number
  if (b === 0.5) logBeta = logGamma(0.5) - logGammaHalfDiff(a)
  else if (a === 0.5) logBeta = logGamma(0.5) - logGammaHalfDiff(b)
  else logBeta = logGamma(a) + logGamma(b) - logGamma(a + b)
  const bt = Math.exp(a * Math.log(x) + b * Math.log1p(-x) - logBeta)
  if (x < (a + 1.0) / (a + b + 2.0)) {
    return (bt * betacf(x, a, b)) / a
  }
  return 1.0 - (bt * betacf(1.0 - x, b, a)) / b
}

function studentTPDF(x: number, df: number): number {
  const logCoeff = logGammaHalfDiff(0.5 * df) - 0.5 * Math.log(df * Math.PI)
  return Math.exp(logCoeff - 0.5 * (df + 1.0) * Math.log1p((x * x) / df))
}

function studentTCDF(x: number, df: number): number {
  if (x === 0) return 0.5
  if (df === 1) return 0.5 + Math.atan(x) / Math.PI
  if (df === 2) return 0.5 + x / (2.0 * Math.sqrt(2.0 + x * x))
  const u = df / (df + x * x)
  const a = 0.5 * df
  const b = 0.5
  let pTwoTail: number
  if (u < (a + 1.0) / (a + b + 2.0)) {
    pTwoTail = regularizedBeta(u, a, b)
  } else {
    const oneMinusU = (x * x) / (df + x * x)
    pTwoTail = 1.0 - regularizedBeta(oneMinusU, b, a)
  }
  return x > 0 ? 1.0 - 0.5 * pTwoTail : 0.5 * pTwoTail
}

function studentTInv(p: number, df: number): number {
  if (p === 0.5) return 0
  if (df === 1) return Math.tan(Math.PI * (p - 0.5))
  if (df === 2) return (2.0 * p - 1.0) / Math.sqrt(2.0 * p * (1.0 - p))
  if (p < 0.5) return -studentTInv(1.0 - p, df)

  const z = stdNormInv(p)
  const z2 = z * z
  const g1 = ((z2 + 1.0) * z) / 4.0
  const g2 = (((5.0 * z2 + 16.0) * z2 + 3.0) * z) / 96.0
  const g3 = ((((3.0 * z2 + 19.0) * z2 + 17.0) * z2 - 15.0) * z) / 384.0
  const g4 = (((((79.0 * z2 + 776.0) * z2 + 1482.0) * z2 - 1920.0) * z2 - 945.0) * z) / 92160.0
  const invDF = 1.0 / df
  let t = z + invDF * (g1 + invDF * (g2 + invDF * (g3 + invDF * g4)))
  if (t <= 0 || !Number.isFinite(t)) t = z

  let lo = 0.0
  let hi = Math.max(t * 2.0, 2.0)
  while (studentTCDF(hi, df) < p) {
    lo = hi
    hi *= 2.0
    if (hi > 1e150) break
  }
  if (t <= lo || t >= hi) t = 0.5 * (lo + hi)

  for (let iter = 0; iter < 60; iter++) {
    const f = studentTCDF(t, df) - p
    if (f < 0) lo = t
    else hi = t
    if (Math.abs(f) <= 1e-15) break
    const pdf = studentTPDF(t, df)
    let next: number
    if (pdf > 0) {
      const u = f / pdf
      const r = (-(df + 1.0) * t) / (df + t * t)
      const denom = 1.0 - 0.5 * u * r
      next = denom > 0 ? t - u / denom : t - u
    } else {
      next = 0.5 * (lo + hi)
    }
    if (next <= lo || next >= hi || Number.isNaN(next)) next = 0.5 * (lo + hi)
    if (Math.abs(next - t) <= 1e-14 * Math.max(1.0, Math.abs(next))) {
      t = next
      break
    }
    t = next
  }
  return t
}

function regularizedGammaP(a: number, x: number): number {
  if (x <= 0) return 0
  if (a > 50000.0) {
    const lam = x / a
    const mu = lam - 1.0
    let eta: number
    let c0: number
    if (Math.abs(mu) < 1e-5) {
      eta = mu * (1.0 - mu / 3.0 + (7.0 * mu * mu) / 36.0 - (73.0 * mu * mu * mu) / 540.0 + (1331.0 * mu * mu * mu * mu) / 12960.0)
      c0 = 1.0 / 3.0 - mu / 12.0 + (23.0 * mu * mu) / 540.0 - (353.0 * mu * mu * mu) / 12960.0
    } else {
      const w = Math.max(0, 2.0 * (mu - Math.log(lam)))
      eta = mu < 0 ? -Math.sqrt(w) : Math.sqrt(w)
      c0 = 1.0 / eta - 1.0 / mu
    }
    const res = stdNormCDF(eta * Math.sqrt(a)) + (Math.exp(-0.5 * a * eta * eta) / Math.sqrt(2.0 * Math.PI * a)) * c0
    return Math.min(1, Math.max(0, res))
  }

  const maxIter = 20000
  const eps = 3e-15
  const fpmin = 1e-300
  const gln = logGamma(a)
  if (x < a + 1.0) {
    let ap = a
    let sum = 1.0 / a
    let del = sum
    for (let n = 1; n <= maxIter; n++) {
      ap += 1.0
      del *= x / ap
      sum += del
      if (Math.abs(del) < Math.abs(sum) * eps) break
    }
    return Math.min(1, sum * Math.exp(-x + a * Math.log(x) - gln))
  }
  let b = x + 1.0 - a
  let c = 1.0 / fpmin
  let d = 1.0 / b
  let h = d
  for (let i = 1; i <= maxIter; i++) {
    const an = -i * (i - a)
    b += 2.0
    d = an * d + b
    if (Math.abs(d) < fpmin) d = fpmin
    c = b + an / c
    if (Math.abs(c) < fpmin) c = fpmin
    d = 1.0 / d
    const del = d * c
    h *= del
    if (Math.abs(del - 1.0) < eps) break
  }
  const q = Math.exp(-x + a * Math.log(x) - gln) * h
  return Math.min(1, Math.max(0, 1.0 - q))
}

function calcPercentileInc(sorted: number[], k: number): number | null {
  const n = sorted.length
  if (n === 0 || Number.isNaN(k) || k < 0 || k > 1) return null
  if (n === 1) return sorted[0]
  const pos = k * (n - 1)
  const lo = Math.floor(pos)
  const hi = Math.ceil(pos)
  if (lo === hi) return sorted[lo]
  return sorted[lo] + (pos - lo) * (sorted[hi] - sorted[lo])
}

function calcPercentileExc(sorted: number[], k: number): number | null {
  const n = sorted.length
  if (n === 0 || Number.isNaN(k) || k <= 0 || k >= 1) return null
  const loBound = 1.0 / (n + 1)
  const hiBound = n / (n + 1)
  if (k < loBound || k > hiBound) return null
  let idx = k * (n + 1) - 1.0
  if (idx < 0) idx = 0
  if (idx > n - 1) idx = n - 1
  const lo = Math.floor(idx)
  const hi = Math.ceil(idx)
  if (lo === hi) return sorted[lo]
  return sorted[lo] + (idx - lo) * (sorted[hi] - sorted[lo])
}

function lowerBoundNum(arr: number[], x: number): number {
  let lo = 0
  let hi = arr.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (arr[mid] < x) lo = mid + 1
    else hi = mid
  }
  return lo
}

interface PairedStats {
  n: number
  meanX: number
  meanY: number
  sxx: number
  syy: number
  sxy: number
}

export function buildStatsFunctions(rt: FormulaRuntime): Record<string, Fn> {
  const {
    ERR, num, error, scalar, fail, isValue, arity, numberArg, numbers, toBool,
    refRows, refCols, round15, roundTo, numberResult,
  } = rt

  function boolArg(e: Evaluator, sheet: number, n: Node): boolean | Value {
    const v = e.scalarOf(sheet, n)
    return v.kind === 'error' ? v : toBool(v)
  }

  function compareNum15(a: number, b: number): number {
    if (a === b) return 0
    const m = Math.max(Math.abs(a), Math.abs(b))
    if (Math.abs(a - b) > 1e-12 * m) return a < b ? -1 : 1
    const ra = round15(a)
    const rb = round15(b)
    return ra < rb ? -1 : ra > rb ? 1 : 0
  }

  function collectPairedStats(e: Evaluator, sheet: number, argY: Node, argX: Node): PairedStats | Value {
    const opY = e.eval(sheet, argY)
    const opX = e.eval(sheet, argX)
    if (opY.lambda || opX.lambda) return error(ERR.value)
    if (!opY.range && !opY.array && opY.value.kind === 'error') return opY.value
    if (!opX.range && !opX.array && opX.value.kind === 'error') return opX.value
    let rowsY = opY.range ? refRows(opY.ref) : opY.array ? opY.array.rows : 1
    const colsY = opY.range ? refCols(opY.ref) : opY.array ? opY.array.cols : 1
    const rowsX = opX.range ? refRows(opX.ref) : opX.array ? opX.array.rows : 1
    const colsX = opX.range ? refCols(opX.ref) : opX.array ? opX.array.cols : 1
    let lenY = rowsY * colsY
    const lenX = rowsX * colsX
    if (lenY !== lenX) return error(ERR.na)

    if (opY.range && opX.range && rowsY === rowsX && colsY === colsX && rowsY > 1000) {
      const extY = e.usedExtent(opY.ref.sheet)
      const extX = e.usedExtent(opX.ref.sheet)
      const maxR = Math.max(0, extY.rows - opY.ref.r.start.row, extX.rows - opX.ref.r.start.row)
      if (maxR < rowsY) {
        rowsY = maxR
        lenY = rowsY * colsY
      }
    }

    const xs: number[] = []
    const ys: number[] = []
    for (let i = 0; i < lenY; i++) {
      const vy = opY.range ? e.at(opY.ref, Math.floor(i / colsY), i % colsY) : opY.array ? opY.array.cells[i] : opY.value
      const vx = opX.range ? e.at(opX.ref, Math.floor(i / colsX), i % colsX) : opX.array ? opX.array.cells[i] : opX.value
      if (vy.kind === 'error') return vy
      if (vx.kind === 'error') return vx
      if (vy.kind === 'number' && vx.kind === 'number') {
        ys.push(vy.num)
        xs.push(vx.num)
      }
    }

    const n = xs.length
    if (n === 0) return { n: 0, meanX: 0, meanY: 0, sxx: 0, syy: 0, sxy: 0 }
    let sumX = 0
    let sumY = 0
    for (let i = 0; i < n; i++) {
      sumX += xs[i]
      sumY += ys[i]
    }
    const meanX = sumX / n
    const meanY = sumY / n
    let sxx = 0
    let syy = 0
    let sxy = 0
    for (let i = 0; i < n; i++) {
      const dx = xs[i] - meanX
      const dy = ys[i] - meanY
      sxx += dx * dx
      syy += dy * dy
      sxy += dx * dy
    }
    return { n, meanX, meanY, sxx, syy, sxy }
  }

  const modeSngl: Fn = (e, sheet, args) => {
    if (!arity(args, 1, -1)) return fail(ERR.value)
    const vals = numbers(e, sheet, args)
    if (!Array.isArray(vals)) return scalar(vals)
    if (vals.length === 0) return fail(ERR.na)
    const counts = new Map<number, { count: number; first: number }>()
    for (let i = 0; i < vals.length; i++) {
      const v = normalizeZero(vals[i])
      const ent = counts.get(v)
      if (ent) ent.count++
      else counts.set(v, { count: 1, first: i })
    }
    let bestCount = 1
    let bestFirst = vals.length
    let bestVal = 0
    for (const [v, ent] of counts) {
      if (ent.count > bestCount || (ent.count === bestCount && ent.count >= 2 && ent.first < bestFirst)) {
        bestCount = ent.count
        bestFirst = ent.first
        bestVal = v
      }
    }
    if (bestCount < 2) return fail(ERR.na)
    return scalar(numberResult(bestVal))
  }

  const varianceFn = (sample: boolean, takeSqrt: boolean): Fn => (e, sheet, args) => {
    if (!arity(args, 1, -1)) return fail(ERR.value)
    const vals = numbers(e, sheet, args)
    if (!Array.isArray(vals)) return scalar(vals)
    const n = vals.length
    if (sample ? n < 2 : n < 1) return fail(ERR.div0)
    let mean = 0
    let m2 = 0
    for (let i = 0; i < n; i++) {
      const x = vals[i]
      const delta = x - mean
      mean += delta / (i + 1)
      const delta2 = x - mean
      m2 += delta * delta2
    }
    if (m2 < 0) m2 = 0
    let res = m2 / (sample ? n - 1 : n)
    if (takeSqrt) res = Math.sqrt(res)
    return scalar(numberResult(normalizeZero(res)))
  }

  const percentileFn = (exclusive: boolean): Fn => (e, sheet, args) => {
    if (!arity(args, 2, 2)) return fail(ERR.value)
    const vals = numbers(e, sheet, args.slice(0, 1))
    if (!Array.isArray(vals)) return scalar(vals)
    const k = numberArg(e, sheet, args[1])
    if (typeof k !== 'number') return scalar(k)
    if (vals.length === 0) return fail(ERR.num)
    vals.sort((a, b) => a - b)
    const res = exclusive ? calcPercentileExc(vals, k) : calcPercentileInc(vals, k)
    return res === null ? fail(ERR.num) : scalar(numberResult(normalizeZero(res)))
  }

  const quartileFn = (exclusive: boolean): Fn => (e, sheet, args) => {
    if (!arity(args, 2, 2)) return fail(ERR.value)
    const vals = numbers(e, sheet, args.slice(0, 1))
    if (!Array.isArray(vals)) return scalar(vals)
    const q = numberArg(e, sheet, args[1])
    if (typeof q !== 'number') return scalar(q)
    if (vals.length === 0 || Number.isNaN(q)) return fail(ERR.num)
    vals.sort((a, b) => a - b)
    let res: number | null
    if (exclusive) {
      if (q < 1 || q >= 4) return fail(ERR.num)
      res = calcPercentileExc(vals, Math.trunc(q) / 4.0)
    } else {
      if (q < 0 || q > 4) return fail(ERR.num)
      res = calcPercentileInc(vals, Math.trunc(q) / 4.0)
    }
    return res === null ? fail(ERR.num) : scalar(numberResult(normalizeZero(res)))
  }

  const percentRankInc: Fn = (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const vals = numbers(e, sheet, args.slice(0, 1))
    if (!Array.isArray(vals)) return scalar(vals)
    const x = numberArg(e, sheet, args[1])
    if (typeof x !== 'number') return scalar(x)
    let sig = 3
    if (args.length === 3 && !isEmptyNode(args[2])) {
      const s = numberArg(e, sheet, args[2])
      if (typeof s !== 'number') return scalar(s)
      sig = s
    }
    if (vals.length === 0 || Number.isNaN(sig) || sig < 1) return fail(ERR.num)
    const sigInt = Math.trunc(sig)
    vals.sort((a, b) => a - b)
    const n = vals.length
    if (x < vals[0] || x > vals[n - 1]) return fail(ERR.na)
    let rank: number
    if (n === 1) {
      rank = 1.0
    } else {
      const idx = lowerBoundNum(vals, x)
      if (idx < n && vals[idx] === x) {
        rank = idx / (n - 1)
      } else {
        const lo = idx - 1
        const hi = idx
        const frac = (x - vals[lo]) / (vals[hi] - vals[lo])
        rank = (lo + frac) / (n - 1)
      }
    }
    return scalar(numberResult(normalizeZero(roundTo(rank, sigInt, Math.floor))))
  }

  const rankFn = (avg: boolean): Fn => (e, sheet, args) => {
    if (!arity(args, 2, 3)) return fail(ERR.value)
    const x = numberArg(e, sheet, args[0])
    if (typeof x !== 'number') return scalar(x)
    const rng = e.rangeArg(sheet, args[1])
    if (isValue(rng)) return scalar(rng)
    let order = 0
    if (args.length === 3 && !isEmptyNode(args[2])) {
      const o = numberArg(e, sheet, args[2])
      if (typeof o !== 'number') return scalar(o)
      order = o
    }
    const ascending = order !== 0
    let better = 0
    let equal = 0
    let rangeErr: Value | null = null
    e.each(rng, v => {
      if (v.kind === 'error') { rangeErr = v; return false }
      if (v.kind === 'number') {
        const c = compareNum15(v.num, x)
        if (c === 0) equal++
        else if ((ascending && c < 0) || (!ascending && c > 0)) better++
      }
    })
    if (rangeErr) return scalar(rangeErr)
    if (equal === 0) return fail(ERR.na)
    return scalar(numberResult(avg ? better + 1 + (equal - 1) / 2.0 : better + 1))
  }

  const largeSmallFn = (large: boolean): Fn => (e, sheet, args) => {
    if (!arity(args, 2, 2)) return fail(ERR.value)
    const vals = numbers(e, sheet, args.slice(0, 1))
    if (!Array.isArray(vals)) return scalar(vals)
    const kf = numberArg(e, sheet, args[1])
    if (typeof kf !== 'number') return scalar(kf)
    const n = vals.length
    if (n === 0 || Number.isNaN(kf) || kf < 1 || kf > n) return fail(ERR.num)
    const k = Math.trunc(kf)
    if (k < 1 || k > n) return fail(ERR.num)
    vals.sort((a, b) => a - b)
    return scalar(numberResult(normalizeZero(large ? vals[n - k] : vals[k - 1])))
  }

  const forecastLinear: Fn = (e, sheet, args) => {
    if (!arity(args, 3, 3)) return fail(ERR.value)
    const x = numberArg(e, sheet, args[0])
    if (typeof x !== 'number') return scalar(x)
    const ps = collectPairedStats(e, sheet, args[1], args[2])
    if ('kind' in ps) return scalar(ps)
    if (ps.n < 2 || ps.sxx === 0) return fail(ERR.div0)
    const slope = ps.sxy / ps.sxx
    return scalar(numberResult(normalizeZero(ps.meanY + slope * (x - ps.meanX))))
  }

  const stdevS = varianceFn(true, true)
  const stdevP = varianceFn(false, true)
  const varS = varianceFn(true, false)
  const varP = varianceFn(false, false)
  const percentileInc = percentileFn(false)
  const percentileExc = percentileFn(true)
  const quartileInc = quartileFn(false)
  const quartileExc = quartileFn(true)
  const rankEq = rankFn(false)

  return {
    MEDIAN: (e, sheet, args) => {
      if (!arity(args, 1, -1)) return fail(ERR.value)
      const vals = numbers(e, sheet, args)
      if (!Array.isArray(vals)) return scalar(vals)
      if (vals.length === 0) return fail(ERR.num)
      vals.sort((a, b) => a - b)
      const n = vals.length
      if (n % 2 === 1) return scalar(numberResult(normalizeZero(vals[n >>> 1])))
      return scalar(numberResult(normalizeZero(round15((vals[n / 2 - 1] + vals[n / 2]) / 2.0))))
    },
    'MODE.SNGL': modeSngl,
    MODE: modeSngl,
    'STDEV.S': stdevS,
    STDEV: stdevS,
    'STDEV.P': stdevP,
    STDEVP: stdevP,
    'VAR.S': varS,
    VAR: varS,
    'VAR.P': varP,
    VARP: varP,
    'PERCENTILE.INC': percentileInc,
    PERCENTILE: percentileInc,
    'PERCENTILE.EXC': percentileExc,
    'QUARTILE.INC': quartileInc,
    QUARTILE: quartileInc,
    'QUARTILE.EXC': quartileExc,
    'PERCENTRANK.INC': percentRankInc,
    PERCENTRANK: percentRankInc,
    'RANK.EQ': rankEq,
    RANK: rankEq,
    'RANK.AVG': rankFn(true),
    LARGE: largeSmallFn(true),
    SMALL: largeSmallFn(false),

    CORREL: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ps = collectPairedStats(e, sheet, args[0], args[1])
      if ('kind' in ps) return scalar(ps)
      if (ps.n < 2 || ps.sxx === 0 || ps.syy === 0) return fail(ERR.div0)
      let r = ps.sxy / Math.sqrt(ps.sxx * ps.syy)
      if (r > 1) r = 1
      else if (r < -1) r = -1
      return scalar(numberResult(normalizeZero(r)))
    },

    RSQ: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ps = collectPairedStats(e, sheet, args[0], args[1])
      if ('kind' in ps) return scalar(ps)
      if (ps.n < 2 || ps.sxx === 0 || ps.syy === 0) return fail(ERR.div0)
      const r = ps.sxy / Math.sqrt(ps.sxx * ps.syy)
      return scalar(numberResult(normalizeZero(Math.min(1, r * r))))
    },

    SLOPE: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ps = collectPairedStats(e, sheet, args[0], args[1])
      if ('kind' in ps) return scalar(ps)
      if (ps.n < 2 || ps.sxx === 0) return fail(ERR.div0)
      return scalar(numberResult(normalizeZero(ps.sxy / ps.sxx)))
    },

    INTERCEPT: (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const ps = collectPairedStats(e, sheet, args[0], args[1])
      if ('kind' in ps) return scalar(ps)
      if (ps.n < 2 || ps.sxx === 0) return fail(ERR.div0)
      const slope = ps.sxy / ps.sxx
      return scalar(numberResult(normalizeZero(ps.meanY - slope * ps.meanX)))
    },

    'FORECAST.LINEAR': forecastLinear,
    FORECAST: forecastLinear,

    'NORM.DIST': (e, sheet, args) => {
      if (!arity(args, 4, 4)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const mean = numberArg(e, sheet, args[1])
      if (typeof mean !== 'number') return scalar(mean)
      const sd = numberArg(e, sheet, args[2])
      if (typeof sd !== 'number') return scalar(sd)
      const cum = boolArg(e, sheet, args[3])
      if (typeof cum !== 'boolean') return scalar(cum)
      if (sd <= 0) return fail(ERR.num)
      const z = (x - mean) / sd
      return scalar(numberResult(cum ? stdNormCDF(z) : stdNormPDF(z) / sd))
    },

    'NORM.INV': (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const p = numberArg(e, sheet, args[0])
      if (typeof p !== 'number') return scalar(p)
      const mean = numberArg(e, sheet, args[1])
      if (typeof mean !== 'number') return scalar(mean)
      const sd = numberArg(e, sheet, args[2])
      if (typeof sd !== 'number') return scalar(sd)
      if (p <= 0 || p >= 1 || sd <= 0) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(mean + sd * stdNormInv(p))))
    },

    'NORM.S.DIST': (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const z = numberArg(e, sheet, args[0])
      if (typeof z !== 'number') return scalar(z)
      const cum = boolArg(e, sheet, args[1])
      if (typeof cum !== 'boolean') return scalar(cum)
      return scalar(numberResult(cum ? stdNormCDF(z) : stdNormPDF(z)))
    },

    'NORM.S.INV': (e, sheet, args) => {
      if (!arity(args, 1, 1)) return fail(ERR.value)
      const p = numberArg(e, sheet, args[0])
      if (typeof p !== 'number') return scalar(p)
      if (p <= 0 || p >= 1) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(stdNormInv(p))))
    },

    'T.DIST': (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const dfF = numberArg(e, sheet, args[1])
      if (typeof dfF !== 'number') return scalar(dfF)
      const cum = boolArg(e, sheet, args[2])
      if (typeof cum !== 'boolean') return scalar(cum)
      const df = Math.trunc(dfF)
      if (df < 1 || !Number.isFinite(df)) return fail(ERR.num)
      return scalar(numberResult(cum ? studentTCDF(x, df) : studentTPDF(x, df)))
    },

    'T.INV': (e, sheet, args) => {
      if (!arity(args, 2, 2)) return fail(ERR.value)
      const p = numberArg(e, sheet, args[0])
      if (typeof p !== 'number') return scalar(p)
      const dfF = numberArg(e, sheet, args[1])
      if (typeof dfF !== 'number') return scalar(dfF)
      const df = Math.trunc(dfF)
      if (p <= 0 || p >= 1 || df < 1 || !Number.isFinite(df)) return fail(ERR.num)
      return scalar(numberResult(normalizeZero(studentTInv(p, df))))
    },

    'CHISQ.DIST': (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const x = numberArg(e, sheet, args[0])
      if (typeof x !== 'number') return scalar(x)
      const dfF = numberArg(e, sheet, args[1])
      if (typeof dfF !== 'number') return scalar(dfF)
      const cum = boolArg(e, sheet, args[2])
      if (typeof cum !== 'boolean') return scalar(cum)
      const df = Math.trunc(dfF)
      if (x < 0 || df < 1 || df > 1e10 || Number.isNaN(x) || Number.isNaN(df)) return fail(ERR.num)
      if (cum) {
        if (x === 0) return scalar(num(0))
        return scalar(numberResult(regularizedGammaP(0.5 * df, 0.5 * x)))
      }
      if (x === 0) {
        if (df === 1) return fail(ERR.num)
        if (df === 2) return scalar(num(0.5))
        return scalar(num(0))
      }
      const k = 0.5 * df
      const logPDF = (k - 1.0) * Math.log(x) - 0.5 * x - k * Math.LN2 - logGamma(k)
      return scalar(numberResult(Math.exp(logPDF)))
    },

    'CONFIDENCE.NORM': (e, sheet, args) => {
      if (!arity(args, 3, 3)) return fail(ERR.value)
      const alpha = numberArg(e, sheet, args[0])
      if (typeof alpha !== 'number') return scalar(alpha)
      const sd = numberArg(e, sheet, args[1])
      if (typeof sd !== 'number') return scalar(sd)
      const size = numberArg(e, sheet, args[2])
      if (typeof size !== 'number') return scalar(size)
      if (alpha <= 0 || alpha >= 1 || sd <= 0 || size < 1) return fail(ERR.num)
      const n = Math.trunc(size)
      const z = stdNormInv(1.0 - alpha / 2.0)
      return scalar(numberResult((z * sd) / Math.sqrt(n)))
    },
  }
}
