import type { AnalysisResult } from '../../../bindings/edzet/internal/app/models'
import type { AnalysisRow, ForecastHorizon, ForecastMetrics, ForecastOptions } from '../../../bindings/edzet/internal/spreadsheets/models'
import { analysisLimit, recipeKey } from './analysis'

export type ForecastPageFetcher = (
  offset: number,
  limit: number,
) => Promise<AnalysisResult> & { cancel?: () => unknown }

export type ForecastPanelState = {
  rows?: AnalysisRow[]
  loading: boolean
  loaded: number
  total: number
  error: string
}

export type LoadForecastOptions = {
  limit?: number
  isCancelled?: () => boolean
  onOperation?: (operation: { cancel?: () => unknown } | undefined) => void
  onProgress?: (loaded: number, total: number) => void
}

export type ForecastVerdict = 'beats' | 'ties' | 'trails'

export type ForecastComparisonRow = {
  horizon: number
  time: string
  observed: number
  skipped: number
  model: ForecastMetrics
  naive: ForecastMetrics
  maeDelta: number
  rmseDelta: number
  verdict: ForecastVerdict
  verdictLabel: string
}

export type ForecastComparisonSummary = {
  rows: ForecastComparisonRow[]
  horizons: number
  beatsCount: number
  tiesCount: number
  trailsCount: number
  totalObserved: number
  totalSkipped: number
  meanModelMAE: number
  meanNaiveMAE: number
  meanModelRMSE: number
  meanNaiveRMSE: number
  meanModelCov80: number
  meanNaiveCov80: number
  meanModelCov95: number
  meanNaiveCov95: number
  overallVerdict: ForecastVerdict
  overallLabel: string
  isNaiveModel: boolean
}

export type ForecastHistoryPlotPoint = {
  index: number
  x: number
  y: number
  time: string
  label: string
  value: number
  imputed: boolean
}

export type ForecastFuturePlotPoint = {
  index: number
  horizon: number
  x: number
  yEstimate: number
  yNaive: number
  yLower80: number
  yUpper80: number
  yLower95: number
  yUpper95: number
  time: string
  label: string
  estimate: number
  naive: number
  lower80: number
  upper80: number
  lower95: number
  upper95: number
}

export type ForecastScene = {
  width: number
  height: number
  plot: { left: number; top: number; right: number; bottom: number; width: number; height: number }
  yMin: number
  yMax: number
  yTicks: { value: number; y: number; label: string }[]
  xTicks: { index: number; x: number; label: string }[]
  boundaryX: number
  historyPath: string
  connectorModelPath: string
  connectorNaivePath: string
  modelPath: string
  naivePath: string
  band80Path: string
  band95Path: string
  historyPoints: ForecastHistoryPlotPoint[]
  imputedPoints: ForecastHistoryPlotPoint[]
  futurePoints: ForecastFuturePlotPoint[]
  imputedCount: number
  historyShown: number
  historyTotal: number
  truncatedHistory: boolean
  collapsedBands: boolean
  singleHorizon: boolean
}

export type ResidualCorrelogramBar = {
  lag: number
  acf: number
  pacf: number
  acfExceeds: boolean
  pacfExceeds: boolean
}

export type ResidualCorrelogram = {
  available: boolean
  reason: string
  bound: number | null
  sampleSize: number
  lagCount: number
  lag0: { acf: number; pacf: number } | null
  bars: ResidualCorrelogramBar[]
}

export function defaultForecastOptions(): ForecastOptions {
  return {
    model: 'smoothing',
    grain: 'day',
    duplicates: 'reject',
    gaps: 'reject',
    horizon: 6,
    origins: 6,
    step: 1,
    lags: 6,
    alpha: 0.4,
    season: 4,
    p: 1,
    d: 0,
    q: 0,
  }
}

/**
 * Hydrate draft forecast controls without altering saved model parameters
 * (for example, omitted ARIMA p/d/q zeros stay 0 rather than defaulting to 1).
 */
export function hydrateForecastOptions(saved?: ForecastOptions | null): ForecastOptions {
  if (!saved) return defaultForecastOptions()
  return {
    ...saved,
    season: saved.model === 'seasonalNaive' ? saved.season : (saved.season ?? 4),
    alpha: saved.model === 'smoothing' ? saved.alpha : (saved.alpha ?? 0.4),
    p: saved.model === 'arima' ? (saved.p ?? 0) : (saved.p ?? 1),
    d: saved.model === 'arima' ? (saved.d ?? 0) : (saved.d ?? 0),
    q: saved.model === 'arima' ? (saved.q ?? 0) : (saved.q ?? 0),
  }
}

function validMetrics(m?: ForecastMetrics | null): m is ForecastMetrics {
  return !!m &&
    Number.isFinite(m.mae) && m.mae >= 0 &&
    Number.isFinite(m.rmse) && m.rmse >= 0 &&
    Number.isFinite(m.coverage80) && m.coverage80 >= 0 && m.coverage80 <= 1 &&
    Number.isFinite(m.coverage95) && m.coverage95 >= 0 && m.coverage95 <= 1
}

/**
 * Validate and append one sequential forecast horizon page pinned strictly to
 * base.id, base.sheet, base.version, base.previewHash, recipeKey, and horizon order 1..total.
 */
export function mergeForecastPage(
  base: AnalysisResult,
  page: AnalysisResult,
  collected: readonly AnalysisRow[] = [],
): AnalysisRow[] {
  if (base.spec.method !== 'forecast' || !base.spec.forecast) {
    throw new Error('Forecast collection requires a forecast analysis.')
  }
  const total = base.spec.forecast.horizon
  if (!base.previewHash || page.previewHash !== base.previewHash || page.version !== base.version ||
    page.id !== base.id || page.sheet !== base.sheet ||
    page.spec.method !== 'forecast' || recipeKey(page.spec) !== recipeKey(base.spec)) {
    throw new Error('The forecast or source changed. Preview again.')
  }
  if (!Number.isSafeInteger(total) || total < 1 || base.total !== total || page.total !== total) {
    throw new Error('The forecast horizon count does not match this recipe. Preview again.')
  }
  if (page.offset !== collected.length) {
    throw new Error('The forecast page is out of order. Preview again.')
  }
  const rows = page.results
  if (!Array.isArray(rows) || rows.length === 0) {
    throw new Error('The forecast page returned no horizons. Preview again.')
  }
  if (collected.length + rows.length > total) {
    throw new Error('The forecast page exceeded the expected horizon count. Preview again.')
  }
  for (let i = 0; i < rows.length; i++) {
    const row = rows[i]
    const h = row?.forecast
    const expectedHorizon = collected.length + i + 1
    if (!h || h.horizon !== expectedHorizon || typeof h.time !== 'string' || !h.time ||
      row.estimate == null || !Number.isFinite(row.estimate) ||
      !Number.isFinite(h.naive) || !Number.isFinite(h.lower80) || !Number.isFinite(h.upper80) ||
      !Number.isFinite(h.lower95) || !Number.isFinite(h.upper95) ||
      !validMetrics(h.modelScore) || !validMetrics(h.naiveScore) ||
      !Number.isSafeInteger(row.count) || row.count < 1 ||
      !Number.isSafeInteger(row.missing) || row.missing < 0) {
      throw new Error('The forecast horizons are incomplete or out of order. Preview again.')
    }
    if (expectedHorizon === 1) {
      if (!Array.isArray(h.history) || h.history.length === 0 ||
        !Number.isSafeInteger(h.historyCount) || (h.historyCount ?? 0) < h.history.length ||
        h.history.some(p => !p || typeof p.time !== 'string' || !p.time || !Number.isFinite(p.value))) {
        throw new Error('The forecast history is incomplete. Preview again.')
      }
    }
  }
  return [...collected, ...rows]
}

/**
 * Sequentially collect all ordered forecast horizon pages (1..total) pinned to
 * the preview hash, document version, sheet, and offset. Never resolves partial
 * or stale horizons; returns undefined when cancelled.
 */
export async function loadForecastHorizons(
  base: AnalysisResult,
  fetchPage: ForecastPageFetcher,
  options: LoadForecastOptions = {},
): Promise<AnalysisRow[] | undefined> {
  if (base.spec.method !== 'forecast' || !base.spec.forecast) {
    throw new Error('Forecast collection requires a forecast analysis.')
  }
  const total = base.total
  const limit = options.limit ?? analysisLimit
  if (!Number.isSafeInteger(limit) || limit < 1) {
    throw new Error('Forecast page limit is invalid.')
  }
  let collected: AnalysisRow[] = []
  if (base.offset === 0) {
    collected = mergeForecastPage(base, base, [])
    options.onProgress?.(collected.length, total)
    if (collected.length >= total) {
      return options.isCancelled?.() ? undefined : collected
    }
  }
  while (collected.length < total) {
    if (options.isCancelled?.()) return undefined
    const op = fetchPage(collected.length, limit)
    options.onOperation?.(op)
    let page: AnalysisResult
    try {
      page = await op
    } finally {
      options.onOperation?.(undefined)
    }
    if (options.isCancelled?.()) return undefined
    collected = mergeForecastPage(base, page, collected)
    options.onProgress?.(collected.length, total)
  }
  return options.isCancelled?.() ? undefined : collected
}

export function formatForecastTime(iso: string, grain = 'day', compact = false): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(iso)
  if (!m) return iso
  const [, year, month, day, hour, minute] = m
  const monthNum = Number(month)
  switch (grain) {
    case 'year':
      return year
    case 'quarter':
      return `${year} Q${Math.floor((monthNum - 1) / 3) + 1}`
    case 'month':
      return `${year}-${month}`
    case 'hour':
      return compact ? `${month}-${day} ${hour}:${minute}` : `${year}-${month}-${day} ${hour}:${minute}`
    case 'week':
    case 'day':
    default:
      return compact ? `${month}-${day}` : `${year}-${month}-${day}`
  }
}

export function formatForecastValue(value: number, precision = 4): string {
  if (!Number.isFinite(value)) return '—'
  if (Object.is(value, -0) || value === 0) return '0'
  const abs = Math.abs(value)
  if (abs >= 1e6 || (abs > 0 && abs < 1e-4)) {
    return value.toExponential(Math.max(1, precision - 1))
  }
  return String(Number(value.toPrecision(precision)))
}

export function formatCoverage(fraction: number): string {
  if (!Number.isFinite(fraction)) return '—'
  const pct = fraction * 100
  const rounded = Math.round(pct * 10) / 10
  return (Number.isInteger(rounded) ? String(rounded) : rounded.toFixed(1)) + '%'
}

export function formatAxisTick(value: number): string {
  if (!Number.isFinite(value)) return '0'
  if (Math.abs(value) < 1e-12) return '0'
  const abs = Math.abs(value)
  if (abs >= 1e6 || abs < 1e-3) return value.toExponential(1)
  return String(Number(value.toPrecision(4)))
}

function niceScale(min: number, max: number, targetTicks = 5): { yMin: number; yMax: number; ticks: number[] } {
  let lo = min
  let hi = max
  if (!Number.isFinite(lo) || !Number.isFinite(hi)) {
    lo = 0
    hi = 1
  }
  if (lo === hi) {
    const pad = Math.max(Math.abs(lo) * 0.1, 1)
    lo -= pad
    hi += pad
  } else {
    const span = hi - lo
    const pad = span * 0.06
    lo -= pad
    hi += pad
  }
  const rawStep = (hi - lo) / Math.max(1, targetTicks - 1)
  const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)))
  const residual = rawStep / magnitude
  const niceFactor = residual <= 1 ? 1 : residual <= 2 ? 2 : residual <= 5 ? 5 : 10
  const step = niceFactor * magnitude
  const yMin = Math.floor(lo / step) * step
  const yMax = Math.ceil(hi / step) * step
  const ticks: number[] = []
  const count = Math.min(10, Math.max(2, Math.round((yMax - yMin) / step) + 1))
  for (let i = 0; i < count; i++) {
    const value = yMin + i * step
    ticks.push(Math.abs(value) < step * 1e-9 ? 0 : value)
  }
  return { yMin: ticks[0], yMax: ticks[ticks.length - 1], ticks }
}

function fmtCoord(n: number): string {
  return Number.isFinite(n) ? (Math.round(n * 100) / 100).toString() : '0'
}

function linePath(points: readonly { x: number; y: number }[]): string {
  if (!points.length) return ''
  return points.map((p, i) => `${i === 0 ? 'M' : 'L'}${fmtCoord(p.x)},${fmtCoord(p.y)}`).join(' ')
}

function bandPath(
  points: readonly { x: number; yUpper: number; yLower: number }[],
): string {
  if (points.length < 2) return ''
  const top = points.map((p, i) => `${i === 0 ? 'M' : 'L'}${fmtCoord(p.x)},${fmtCoord(p.yUpper)}`).join(' ')
  const bottom = [...points].reverse().map(p => `L${fmtCoord(p.x)},${fmtCoord(p.yLower)}`).join(' ')
  return `${top} ${bottom} Z`
}

export function buildForecastScene(
  rows: readonly AnalysisRow[],
  grain = 'day',
  options: { width?: number; height?: number } = {},
): ForecastScene {
  if (!rows.length || !rows[0].forecast?.history?.length) {
    throw new Error('Forecast chart requires history and at least one horizon.')
  }
  const width = options.width ?? 680
  const height = options.height ?? 268
  const plot = {
    left: 58,
    right: 16,
    top: 16,
    bottom: 36,
    width: Math.max(120, width - 58 - 16),
    height: Math.max(90, height - 16 - 36),
  }
  const first = rows[0].forecast!
  const history = first.history!
  const historyShown = history.length
  const historyTotal = Math.max(historyShown, first.historyCount ?? historyShown)
  const totalPoints = historyShown + rows.length

  let rawMin = Infinity
  let rawMax = -Infinity
  for (const p of history) {
    rawMin = Math.min(rawMin, p.value)
    rawMax = Math.max(rawMax, p.value)
  }
  let collapsedBands = true
  for (const row of rows) {
    const h = row.forecast!
    const est = row.estimate ?? h.naive
    rawMin = Math.min(rawMin, est, h.naive, h.lower80, h.upper80, h.lower95, h.upper95)
    rawMax = Math.max(rawMax, est, h.naive, h.lower80, h.upper80, h.lower95, h.upper95)
    if (h.upper95 !== h.lower95 || h.upper80 !== h.lower80) {
      collapsedBands = false
    }
  }

  const { yMin, yMax, ticks: yValues } = niceScale(rawMin, rawMax, 5)
  const ySpan = yMax - yMin || 1
  const xFor = (i: number) => totalPoints <= 1
    ? plot.left + plot.width / 2
    : plot.left + (i / (totalPoints - 1)) * plot.width
  const yFor = (v: number) => plot.top + (1 - (v - yMin) / ySpan) * plot.height

  const firstYear = history[0].time.slice(0, 4)
  const lastYear = rows[rows.length - 1].forecast!.time.slice(0, 4)
  const compactAxis = firstYear === lastYear && (grain === 'day' || grain === 'week' || grain === 'hour')

  const historyPoints: ForecastHistoryPlotPoint[] = history.map((p, index) => ({
    index,
    x: xFor(index),
    y: yFor(p.value),
    time: p.time,
    label: formatForecastTime(p.time, grain, false),
    value: p.value,
    imputed: Boolean(p.imputed),
  }))
  const imputedPoints = historyPoints.filter(p => p.imputed)

  const futurePoints: ForecastFuturePlotPoint[] = rows.map((row, offset) => {
    const h = row.forecast!
    const estimate = row.estimate!
    const index = historyShown + offset
    return {
      index,
      horizon: h.horizon,
      x: xFor(index),
      yEstimate: yFor(estimate),
      yNaive: yFor(h.naive),
      yLower80: yFor(h.lower80),
      yUpper80: yFor(h.upper80),
      yLower95: yFor(h.lower95),
      yUpper95: yFor(h.upper95),
      time: h.time,
      label: formatForecastTime(h.time, grain, false),
      estimate,
      naive: h.naive,
      lower80: h.lower80,
      upper80: h.upper80,
      lower95: h.lower95,
      upper95: h.upper95,
    }
  })

  const lastHistory = historyPoints[historyPoints.length - 1]
  const firstFuture = futurePoints[0]
  const boundaryX = (lastHistory.x + firstFuture.x) / 2

  const historyPath = linePath(historyPoints)
  const modelPath = linePath(futurePoints.map(p => ({ x: p.x, y: p.yEstimate })))
  const naivePath = linePath(futurePoints.map(p => ({ x: p.x, y: p.yNaive })))
  const connectorModelPath = linePath([{ x: lastHistory.x, y: lastHistory.y }, { x: firstFuture.x, y: firstFuture.yEstimate }])
  const connectorNaivePath = linePath([{ x: lastHistory.x, y: lastHistory.y }, { x: firstFuture.x, y: firstFuture.yNaive }])
  const band80Path = bandPath(futurePoints.map(p => ({ x: p.x, yUpper: p.yUpper80, yLower: p.yLower80 })))
  const band95Path = bandPath(futurePoints.map(p => ({ x: p.x, yUpper: p.yUpper95, yLower: p.yLower95 })))

  const yTicks = yValues.map(value => ({
    value,
    y: yFor(value),
    label: formatAxisTick(value),
  }))

  // Select clean, non-overlapping X ticks covering start, forecast start, and end.
  const allTimes = [...history.map(p => p.time), ...rows.map(r => r.forecast!.time)]
  const maxTicks = Math.max(2, Math.floor(plot.width / 108))
  const candidateSet = new Set<number>([0, totalPoints - 1, historyShown])
  if (maxTicks > 3) {
    const step = (totalPoints - 1) / (maxTicks - 1)
    for (let k = 1; k < maxTicks - 1; k++) {
      candidateSet.add(Math.round(k * step))
    }
  }
  const sorted = Array.from(candidateSet).filter(i => i >= 0 && i < totalPoints).sort((a, b) => a - b)
  const minPx = 88
  const xTicks: { index: number; x: number; label: string }[] = []
  for (const index of sorted) {
    const x = xFor(index)
    const prev = xTicks[xTicks.length - 1]
    if (prev && x - prev.x < minPx) {
      if (index === totalPoints - 1) {
        xTicks[xTicks.length - 1] = { index, x, label: formatForecastTime(allTimes[index], grain, compactAxis) }
      }
      continue
    }
    xTicks.push({ index, x, label: formatForecastTime(allTimes[index], grain, compactAxis) })
  }

  return {
    width,
    height,
    plot,
    yMin,
    yMax,
    yTicks,
    xTicks,
    boundaryX,
    historyPath,
    connectorModelPath,
    connectorNaivePath,
    modelPath,
    naivePath,
    band80Path,
    band95Path,
    historyPoints,
    imputedPoints,
    futurePoints,
    imputedCount: imputedPoints.length,
    historyShown,
    historyTotal,
    truncatedHistory: historyTotal > historyShown,
    collapsedBands,
    singleHorizon: futurePoints.length === 1,
  }
}

export function buildResidualCorrelogram(
  first?: ForecastHorizon | null,
  warnings?: readonly string[] | null,
): ResidualCorrelogram {
  const acf = first?.residualACF
  const pacf = first?.residualPACF
  const sampleSize = first?.historyCount ?? first?.history?.length ?? 0
  const valid = Array.isArray(acf) && Array.isArray(pacf) &&
    acf.length >= 2 && acf.length === pacf.length &&
    acf.every(v => typeof v === 'number' && Number.isFinite(v)) &&
    pacf.every(v => typeof v === 'number' && Number.isFinite(v))

  if (!valid) {
    const warningReason = (warnings ?? []).find(w =>
      /correlation|pacf|acf|constant series|singular/i.test(w),
    )
    return {
      available: false,
      reason: warningReason || 'Residual ACF and PACF are undefined for this fit (for example, constant residuals or singular partial autocorrelation). Undefined values are omitted and never replaced with zeros.',
      bound: null,
      sampleSize,
      lagCount: 0,
      lag0: null,
      bars: [],
    }
  }

  const bound = sampleSize > 0 ? Math.min(1, 1.96 / Math.sqrt(sampleSize)) : null
  const bars: ResidualCorrelogramBar[] = []
  for (let lag = 1; lag < acf.length; lag++) {
    bars.push({
      lag,
      acf: acf[lag],
      pacf: pacf[lag],
      acfExceeds: bound != null && Math.abs(acf[lag]) > bound,
      pacfExceeds: bound != null && Math.abs(pacf[lag]) > bound,
    })
  }
  return {
    available: true,
    reason: '',
    bound,
    sampleSize,
    lagCount: bars.length,
    lag0: { acf: acf[0], pacf: pacf[0] },
    bars,
  }
}

function verdictOf(modelMae: number, naiveMae: number): { verdict: ForecastVerdict; label: string } {
  if (modelMae < naiveMae) return { verdict: 'beats', label: 'Beats naïve' }
  if (modelMae === naiveMae) return { verdict: 'ties', label: 'Ties naïve' }
  return { verdict: 'trails', label: 'Trails naïve' }
}

export function buildForecastComparison(
  rows: readonly AnalysisRow[],
  model = '',
): ForecastComparisonSummary {
  const comparisonRows: ForecastComparisonRow[] = []
  let beatsCount = 0
  let tiesCount = 0
  let trailsCount = 0
  let totalObserved = 0
  let totalSkipped = 0
  let sumModelMAE = 0
  let sumNaiveMAE = 0
  let sumModelRMSE = 0
  let sumNaiveRMSE = 0
  let sumModelCov80 = 0
  let sumNaiveCov80 = 0
  let sumModelCov95 = 0
  let sumNaiveCov95 = 0

  for (const row of rows) {
    const h = row.forecast
    if (!h) continue
    const { verdict, label } = verdictOf(h.modelScore.mae, h.naiveScore.mae)
    if (verdict === 'beats') beatsCount++
    else if (verdict === 'ties') tiesCount++
    else trailsCount++
    totalObserved += row.count
    totalSkipped += row.missing
    sumModelMAE += h.modelScore.mae
    sumNaiveMAE += h.naiveScore.mae
    sumModelRMSE += h.modelScore.rmse
    sumNaiveRMSE += h.naiveScore.rmse
    sumModelCov80 += h.modelScore.coverage80
    sumNaiveCov80 += h.naiveScore.coverage80
    sumModelCov95 += h.modelScore.coverage95
    sumNaiveCov95 += h.naiveScore.coverage95

    comparisonRows.push({
      horizon: h.horizon,
      time: h.time,
      observed: row.count,
      skipped: row.missing,
      model: h.modelScore,
      naive: h.naiveScore,
      maeDelta: h.modelScore.mae - h.naiveScore.mae,
      rmseDelta: h.modelScore.rmse - h.naiveScore.rmse,
      verdict,
      verdictLabel: label,
    })
  }

  const n = comparisonRows.length || 1
  const meanModelMAE = sumModelMAE / n
  const meanNaiveMAE = sumNaiveMAE / n
  const overall = verdictOf(meanModelMAE, meanNaiveMAE)

  return {
    rows: comparisonRows,
    horizons: comparisonRows.length,
    beatsCount,
    tiesCount,
    trailsCount,
    totalObserved,
    totalSkipped,
    meanModelMAE,
    meanNaiveMAE,
    meanModelRMSE: sumModelRMSE / n,
    meanNaiveRMSE: sumNaiveRMSE / n,
    meanModelCov80: sumModelCov80 / n,
    meanNaiveCov80: sumNaiveCov80 / n,
    meanModelCov95: sumModelCov95 / n,
    meanNaiveCov95: sumNaiveCov95 / n,
    overallVerdict: overall.verdict,
    overallLabel: overall.label,
    isNaiveModel: model === 'naive',
  }
}
