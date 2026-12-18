// Resolve combo overrides against live source columns. The array order controls
// the default palette, while an explicit colour and axis belong to the field.
import type { ChartSeries } from '../../../bindings/edzet/internal/spreadsheets/models'
import { resolveScale, type ChartScale } from './chartScale'
import { xyChart, xyPlot } from './chartXY'
import { chartStacks, comboStacks, stackingFor } from './chartStacks'
import { chartPalette, pointColors, type ChartPoint } from './chartStyle'
import { axis, type ChartData, type ChartType } from './chart'

export type { ChartSeries }

export function patchSeries(series: ChartSeries[], column: string, patch: Partial<Omit<ChartSeries, 'column'>>) {
  const current = series.find(s => s.column === column)
  const next = { ...current, column, ...patch }
  if (!current) return [...series, next]
  return series.map(s => s.column === column ? next : s)
}

/** Fit on original category positions, retaining the spacing of gaps. Scale
 * before accumulating the centered products to avoid overflowing large values. */
export function linearTrend(values: (number | null)[]) {
  let scale = 0
  for (const value of values) if (value !== null) scale = Math.max(scale, Math.abs(value))
  if (!scale) scale = 1
  let count = 0, meanX = 0, meanY = 0, xx = 0, xy = 0, start = -1, end = -1
  values.forEach((value, i) => {
    if (value === null) return
    if (!count) start = i
    end = i
    const y = value / scale
    const dx = i - meanX
    count++
    meanX += dx / count
    meanY += (y - meanY) / count
    xx += dx * (i - meanX)
    xy += dx * (y - meanY)
  })
  if (count < 2 || !xx) return null
  const slope = xy / xx
  const first = (meanY + slope * (start - meanX)) * scale
  const last = (meanY + slope * (end - meanX)) * scale
  if (!Number.isFinite(first) || !Number.isFinite(last)) return null
  return { count, start, end, first, last }
}

export function chartLayers(data: ChartData, type: ChartType, overrides?: ChartSeries[] | null, stacking?: string, theme?: string, points?: ChartPoint[] | null, spec?: ChartScale | null) {
  const palette = chartPalette(theme)
  const { colors, suspended } = pointColors(data, points)
  const xy = xyChart(type) ? xyPlot(data, type, overrides, palette) : null
  const mode = stackingFor(type, stacking)
  const mixed = type === 'combo' && mode === 'stacked'
  const stacks = mixed ? comboStacks(data, overrides) : chartStacks(data, mode)
  if (type === 'combo' && stacking === 'percent') stacks.problem = 'Combo charts do not support percentage stacking.'
  const order = mixed ? ['area', 'column', 'line'] : ['column', 'area', 'line']
  const resolved = resolveScale(data, type, mode, spec)
  const bounds = { primary: [0, 0], secondary: [0, 0] }
  let columns = 0
  const layers = data.series.map((series, index) => {
    const stack = stacks.series[index]
    const style = type === 'combo' ? overrides?.find(o => o.column === series.column) : undefined
    const mark = type === 'combo' ? style?.mark || 'column' : type
    const secondary = style?.axis === 'secondary'
    const domain = secondary ? bounds.secondary : bounds.primary
    const color = style?.color && /^#[a-f\d]{6}$/i.test(style.color) ? style.color : palette[index % palette.length]
    const error = style?.error ?? 0
    let problem = error < 0 || !Number.isFinite(error) ? 'Enter a nonnegative, finite error amount.' : ''
    for (const v of stack.values) {
      if (v === null) continue
      domain[0] = Math.min(domain[0], v)
      domain[1] = Math.max(domain[1], v)
      if (!error || problem) continue
      if (!Number.isFinite(v - error) || !Number.isFinite(v + error)) {
        problem = 'Error bars exceed the numeric range. Reduce the error amount.'
        continue
      }
      domain[0] = Math.min(domain[0], v - error)
      domain[1] = Math.max(domain[1], v + error)
    }
    const fit = style?.trend ? linearTrend(series.values) : null
    if (fit) {
      domain[0] = Math.min(domain[0], fit.first, fit.last)
      domain[1] = Math.max(domain[1], fit.first, fit.last)
    } else if (style?.trend) {
      problem = 'A linear trend needs at least two numeric points and finite endpoints.'
    }
    let slot = -1
    if (mark === 'column' || mark === 'horizontal') {
      slot = mode === 'grouped' || mixed ? columns : 0
      columns = slot + 1
    }
    return { ...series, ...stack, mark, secondary, color, error, fit, problem, slot }
  })
  return {
    layers, columns, mixed, mode, xy, palette, colors, suspended, scale: resolved.scale, problem: xy?.problem || stacks.problem || resolved.problem,
    // Series order defines the legend, not paint order. Lines stay above bars.
    paint: type === 'combo' ? order.flatMap(mark => layers.filter(layer => layer.mark === mark)) : layers,
    invalid: !!xy?.problem || !!stacks.problem || !!resolved.problem || layers.some(layer => !!layer.problem),
    primary: axis(bounds.primary), secondary: axis(bounds.secondary),
    hasPrimary: layers.some(layer => !layer.secondary), hasSecondary: layers.some(layer => layer.secondary),
  }
}

export type ChartPlot = ReturnType<typeof chartLayers>
export type ChartLayer = ChartPlot['layers'][number]
