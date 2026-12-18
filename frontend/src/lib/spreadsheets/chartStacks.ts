import type { ChartData, ChartType } from './chart'

export function stackable(type: ChartType) {
  return ['column', 'horizontal', 'line', 'area', 'step'].includes(type)
}

export type Stacking = 'grouped' | 'stacked' | 'percent'

export function stackingFor(type: ChartType, mode?: string): Stacking {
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
        return { series, problem: 'Stack total exceeds the numeric range at ' + data.series[s].column + (data.firstRow + i) + '. Rescale the values.' }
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
