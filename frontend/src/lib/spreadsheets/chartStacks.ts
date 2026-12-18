import { chartCellRef } from './chartSource'
import type { ChartSeries } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartData, ChartType } from './chart'

export function stackable(type: ChartType) {
  return ['column', 'horizontal', 'line', 'area', 'step'].includes(type)
}

export type Stacking = 'grouped' | 'stacked' | 'percent'

export function stackingFor(type: ChartType, mode?: string): Stacking {
  if (type === 'combo') return mode === 'stacked' ? mode : 'grouped'
  return stackable(type) && (mode === 'stacked' || mode === 'percent') ? mode : 'grouped'
}

/** Accumulate each side of zero independently. Keep the original values for
 * inspection and preserve nulls so the renderer can break lines and bands. */
export function chartStacks(data: ChartData, mode: Stacking) {
  const series = data.series.map(field => ({
    values: mode === 'grouped' ? field.values : field.values.slice(),
    base: mode === 'grouped' ? null : new Float64Array(field.values.length),
    shares: mode === 'percent' ? new Float64Array(field.values.length) : null,
  }))
  if (mode === 'grouped') return { series, problem: '' }
  for (let i = 0; i < data.labels.length; i++) {
    let positive = 0, negative = 0
    for (let s = 0; s < series.length; s++) {
      const value = data.series[s].values[i]
      if (value === null) continue
      const field = series[s]
      const base = value < 0 ? negative : positive
      const end = base + value
      if (!Number.isFinite(end)) {
        return { series, problem: 'Stack total exceeds the numeric range at ' + chartCellRef(data, data.series[s].column, i) + '. Rescale the values.' }
      }
      field.base![i] = base
      field.values[i] = end
      if (value < 0) negative = end
      else positive = end
    }
    if (mode !== 'percent') continue
    for (let s = 0; s < series.length; s++) {
      const value = data.series[s].values[i]
      if (value === null) continue
      const field = series[s]
      const total = value < 0 ? -negative : positive
      // Divide first to keep large finite totals representable. A zero-only
      // side has no shares, and all its observed values remain exactly zero.
      if (total) {
        field.shares![i] = value / total * 100
        field.base![i] = field.base![i] / total * 100
        field.values[i] = field.values[i]! / total * 100
      }
    }
  }
  return { series, problem: '' }
}

export function hasAreaPair(styles?: ChartSeries[] | null) {
  const axes = new Set<string>()
  for (const style of styles ?? []) {
    if (style.mark !== 'area') continue
    const axis = style.axis || 'primary'
    if (axes.has(axis)) return true
    axes.add(axis)
  }
  return false
}

/** Combo columns and lines stay in raw coordinates. Preserve source order
 * within each axis so changing one override does not reorder the bands. */
export function comboStacks(data: ChartData, styles?: ChartSeries[] | null) {
  const result = chartStacks(data, 'grouped')
  const byColumn = new Map(styles?.map(style => [style.column, style]))
  const primary: number[] = [], secondary: number[] = []
  for (const [i, field] of data.series.entries()) {
    const style = byColumn.get(field.column)
    if (style?.mark !== 'area') continue
    if (style.trend || style.error) {
      const overlay = style.trend && style.error ? 'the trend and error bars' : style.trend ? 'the trend' : 'error bars'
      result.problem = 'Remove ' + overlay + ' from area series ' + field.column + ' or turn off area stacking.'
      return result
    }
    const group = style.axis === 'secondary' ? secondary : primary
    group.push(i)
  }
  if (Math.max(primary.length, secondary.length) < 2) {
    result.problem = 'Choose at least two area series on the same axis to stack them.'
    return result
  }
  for (const group of [primary, secondary]) {
    if (!group.length) continue
    const stack = chartStacks({ ...data, series: group.map(i => data.series[i]) }, 'stacked')
    if (stack.problem) return { ...result, problem: stack.problem }
    group.forEach((i, index) => { result.series[i] = stack.series[index] })
  }
  return result
}
