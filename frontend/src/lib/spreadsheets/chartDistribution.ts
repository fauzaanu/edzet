// Mirror internal/spreadsheets/distribution_engine.go and distribution_bins.go.
// References are observation indexes, independent of sheet or header offsets.
import type { DistributionBin, DistributionBox, DistributionOptions, DistributionProfile } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartData, ChartType } from './chart'
import { chartCellLimit } from './chartSource'

export type { DistributionBin, DistributionBox, DistributionOptions, DistributionProfile }
export interface DistributionPlot {
  profile: DistributionProfile
  problem: string
  refs: number[][]
  outliers: number[][]
}

type Point = { value: number; index: number }
type Bucket = { bin: DistributionBin; refs: number[] }

function validate(data: ChartData, type: ChartType, o: DistributionOptions) {
  if (data.rowSeries) return 'Choose columns for distribution charts.'
  const n = data.series.length
  if (n === 0 || (type !== 'box' && n !== 1)) return 'Select one numeric field for the distribution.'
  if (data.series.some(s => s.values.length !== data.labels.length || s.gaps.length !== data.labels.length)) {
    return 'Distribution fields must align with the same observations.'
  }
  if (n > 32) return 'Box charts support up to 32 fields.'
  if (n * data.labels.length > chartCellLimit) return 'Select a smaller range with at most 100,000 cells.'
  const bins = o.bins ?? 0, width = o.width ?? 0, edges = o.edges ?? []
  if (type === 'box') {
    if (bins !== 0 || width !== 0 || edges.length || o.underflow != null || o.overflow != null || o.binning) {
      return 'Box charts cannot use histogram bins.'
    }
    if (o.quartiles && !['inclusive', 'exclusive'].includes(o.quartiles)) return 'Choose inclusive or exclusive box quartiles.'
    return ''
  }
  if (o.quartiles || o.hideOutliers || o.showMean || o.meanLine) return 'Quartiles, outliers and mean settings require a box chart.'
  if (o.binning && !['frequency', 'width'].includes(o.binning)) return 'Choose width or frequency binning.'
  if (!Number.isFinite(width) || width < 0) return 'Choose a positive finite bin width or zero for automatic width.'
  if (!Number.isInteger(bins) || bins < 0 || bins > 100 || edges.length >= 100) return 'Choose at most 100 bins or 99 cut points.'
  if (edges.length && (bins || width || o.underflow != null || o.overflow != null || o.binning === 'frequency')) {
    return 'Explicit cut points cannot combine with other bin rules.'
  }
  if (width && (bins || o.binning === 'frequency')) return 'Fixed width cannot combine with a bin count or frequency binning.'
  if (edges.some((x, i) => !Number.isFinite(x) || (i > 0 && x <= edges[i - 1]))) return 'Cut points must be finite and strictly increasing.'
  if ([o.underflow, o.overflow].some(x => x != null && !Number.isFinite(x))) return 'Cutoffs must be finite.'
  if (o.underflow != null && o.overflow != null && o.underflow >= o.overflow) return 'Underflow must be smaller than overflow.'
  return ''
}

function median(points: Point[], start: number, n: number) {
  const middle = start + Math.floor(n / 2)
  if (n % 2) return points[middle].value
  const a = points[middle - 1].value, b = points[middle].value
  return Number.isFinite(a + b) ? (a + b) / 2 : a / 2 + b / 2
}

function summarize(column: string, rows: number, points: Point[], convention: string) {
  const n = points.length
  const box: DistributionBox = {
    column, count: n, missing: rows - n, min: 0, max: 0, low: 0, high: 0,
    q1: 0, median: 0, q3: 0, mean: 0, outliers: 0,
  }
  const outliers: number[] = []
  if (!n) return { box, outliers }
  points.sort((a, b) => a.value - b.value)
  box.min = box.high = points[0].value
  box.max = box.low = points[n - 1].value
  box.median = median(points, 0, n)
  const half = convention === 'inclusive' || n === 1 ? Math.ceil(n / 2) : Math.floor(n / 2)
  box.q1 = median(points, 0, half)
  box.q3 = median(points, n - half, half)
  // Exact binary scaling keeps both IQR fences and the compensated sum
  // finite even for a full range of observations near Number.MAX_VALUE.
  let scale = 1
  const largest = Math.max(Math.abs(box.min), Math.abs(box.max))
  while (largest / scale >= 2 ** 1000) scale *= 2
  const lo = box.q1 / scale, hi = box.q3 / scale
  const fence = (hi - lo) * 1.5
  let sum = 0, correction = 0
  for (const { value, index } of points) {
    const x = value / scale
    const next = sum + x
    correction += Math.abs(sum) >= Math.abs(x) ? (sum - next) + x : (x - next) + sum
    sum = next
    if (x < lo - fence || x > hi + fence) outliers.push(index)
    else {
      box.low = Math.min(box.low, value)
      box.high = Math.max(box.high, value)
    }
  }
  box.mean = (sum + correction) / n * scale
  box.outliers = outliers.length
  return { box, outliers }
}

// Match strconv.FormatFloat(v, 'g', -1, 64), including exponent padding.
function boundary(v: number) {
  if (Object.is(v, -0)) return '-0'
  if (!v || (Math.abs(v) >= 1e-4 && Math.abs(v) < 1e6)) return String(v)
  return v.toExponential().replace(/e([+-])(\d)$/, (_, sign, digit) => 'e' + sign + '0' + digit)
}

function histogram(plot: DistributionPlot, points: Point[], o: DistributionOptions, pareto: boolean) {
  const buckets: Bucket[] = []
  const add = (lower?: number, upper?: number, closed = false) => {
    const label = lower == null ? '≤ ' + boundary(upper!)
      : upper == null ? '> ' + boundary(lower)
      : lower === upper ? boundary(lower)
      : (closed ? '[' : '(') + boundary(lower) + ', ' + boundary(upper) + ']'
    const bin: DistributionBin = { label, count: 0, share: 0, cumulative: 0 }
    if (lower != null) bin.lower = lower
    if (upper != null) bin.upper = upper
    buckets.push({ bin, refs: [] })
  }
  if (o.edges?.length) {
    let last: number | undefined
    for (const x of o.edges) {
      add(last, x)
      last = x
    }
    add(last)
  } else {
    let lo = Infinity, hi = -Infinity, n = 0
    const values: number[] = []
    for (const { value } of points) {
      if ((o.underflow != null && value <= o.underflow) || (o.overflow != null && value > o.overflow)) continue
      lo = Math.min(lo, value)
      hi = Math.max(hi, value)
      n++
      if (o.binning === 'frequency') values.push(value)
    }
    if (o.underflow != null) {
      lo = o.underflow
      add(undefined, lo)
    }
    if (o.overflow != null) hi = o.overflow
    if (lo <= hi) {
      const count = o.bins || 1 + Math.ceil(Math.log2(Math.max(1, n)))
      let first = o.underflow == null, last = lo
      const cut = (x: number) => {
        add(last, x, first)
        last = x
        first = false
      }
      if (lo < hi && o.width) {
        for (let i = 1; ; i++) {
          if (i > 100) return 'Histogram exceeds 100 bins. Increase the width.'
          let x = i * o.width + lo
          if (!Number.isFinite(x)) x = (i / 2 * o.width + lo / 2) * 2
          if (x >= hi) break
          if (x <= last) return 'Histogram width is too small at this magnitude.'
          cut(x)
        }
      } else if (lo < hi && o.binning === 'frequency') {
        values.sort((a, b) => a - b)
        for (let i = 1; i < count && n; i++) {
          const x = values[Math.ceil(i * n / count) - 1]
          if (x < hi && (x > last || (first && x === last))) cut(x)
        }
      } else if (lo < hi) {
        for (let i = 1; i < count; i++) {
          const t = i / count
          const x = Number.isFinite(hi - lo) ? (hi - lo) * t + lo : lo * (1 - t) + hi * t
          if (x > last && x < hi) cut(x)
        }
      }
      cut(hi)
    }
    if (o.overflow != null) add(hi)
  }
  // Right-closed intervals. Equal cut values belong to the earlier bin.
  for (const { index, value } of points) {
    let low = 0, high = buckets.length - 1
    while (low < high) {
      const mid = (low + high) >>> 1
      if (value <= buckets[mid].bin.upper!) high = mid
      else low = mid + 1
    }
    buckets[low].refs.push(index)
  }
  if (pareto) buckets.sort((a, b) => b.refs.length - a.refs.length)
  let cumulative = 0
  plot.profile.bins = buckets.map(({ bin, refs }) => {
    plot.refs.push(refs)
    cumulative += refs.length
    return { ...bin, count: refs.length, share: refs.length / points.length, cumulative: cumulative / points.length }
  })
  return ''
}

export function distributionPlot(data: ChartData, type: ChartType, options?: DistributionOptions | null): DistributionPlot {
  const plot: DistributionPlot = { profile: {}, problem: '', refs: [], outliers: [] }
  if (type !== 'histogram' && type !== 'pareto' && type !== 'box') {
    if (options) plot.problem = 'Distribution settings require a histogram, Pareto or box chart.'
    return plot
  }
  const o = options ?? {}
  plot.problem = data.problem || validate(data, type, o)
  if (plot.problem) return plot
  if (type === 'box') {
    plot.profile.quartiles = o.quartiles || 'inclusive'
    plot.profile.boxes = []
  } else plot.profile.binning = o.edges?.length ? 'edges' : o.binning || 'width'
  for (const series of data.series) {
    const points: Point[] = []
    for (let i = 0; i < series.values.length; i++) {
      const value = series.values[i]
      if (value == null || series.gaps[i]) continue
      if (!Number.isFinite(value)) return { profile: {}, refs: [], outliers: [], problem: 'Distribution inputs must be finite.' }
      points.push({ value, index: i })
    }
    if (type === 'box') {
      plot.refs.push(points.map(p => p.index))
      const { box, outliers } = summarize(series.column, series.values.length, points, plot.profile.quartiles!)
      plot.profile.boxes!.push(box)
      plot.outliers.push(outliers)
    } else if (points.length) {
      plot.problem = histogram(plot, points, o, type === 'pareto')
    }
  }
  return plot
}
