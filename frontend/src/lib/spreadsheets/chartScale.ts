import { chartCellRef } from './chartSource'
import type { ChartScale, ResolvedChartScale } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartData } from './chart'
import { formatValue } from './format'
import { num } from './formula'

export type { ChartScale }
type Domain = Pick<ResolvedChartScale, 'min' | 'max' | 'logBase'>
type ScaleResult = { scale?: ResolvedChartScale; problem?: string }

export function supportsScale(type: string, stacking?: string) {
  return (!stacking || stacking === 'grouped') && ['line', 'area', 'horizontal', 'column'].includes(type)
}

export function appliedScale(scale: ChartScale, type: string, stacking?: string) {
  if (!supportsScale(type, stacking)) return
  const next = { ...scale }
  if (type !== 'line') {
    delete next.logBase
    delete next.crossing
  }
  if (Object.values(next).some(value => value != null)) return next
}

/** Normalize locally for close endpoints and halve opposite extremes before subtraction. */
export function scalePosition({ min, max, logBase }: Domain, value: number) {
  if (logBase) {
    const relative = (n: number) => n - min <= min ? Math.log1p((n - min) / min) : Math.log(n) - Math.log(min)
    return relative(value) / relative(max)
  }
  if (!Number.isFinite(max - min)) return (value / 2 - min / 2) / (max / 2 - min / 2)
  return (value - min) / (max - min)
}

function boundedTicks(domain: Domain) {
  const { min, max, logBase } = domain
  const ticks = [min]
  if (logBase) {
    const base = Math.log(logBase)
    let last = 0
    for (let n = Math.floor(Math.log(min) / base); n <= Math.ceil(Math.log(max) / base); n++) {
      const value = logBase ** n
      if (!(min < value && value < max)) continue
      const pos = scalePosition(domain, value)
      if (pos - last >= 0.12 && pos <= 0.88) {
        ticks.push(value)
        last = pos
      }
    }
  } else {
    for (let i = 1; i < 5; i++) {
      const f = i / 5
      const value = Number.isFinite(max - min) ? min + f * (max - min) : (1 - f) * min + f * max
      if (value > ticks[ticks.length - 1] && value < max) ticks.push(value)
    }
  }
  return [...ticks, max]
}

function autoTicks(min: number, max: number) {
  const raw = (max - min) / 5
  const unit = 10 ** Math.floor(Math.log10(raw))
  for (const factor of [1, 2, 2.5, 5, 10]) {
    const step = unit * factor
    if (!step || step < raw || !Number.isFinite(step)) continue
    const first = Math.floor(min / step), last = Math.ceil(max / step)
    if (!Number.isFinite((last - first) * step)) break
    return Array.from({ length: last - first + 1 }, (_, i) => (first + i) * step)
  }
  return [min, max]
}

function tickLabel(value: number, scale: ChartScale) {
  const format = scale.format || (scale.decimals != null ? 'number' : '')
  const decimals = scale.decimals ?? 2
  if (!format || format === 'scientific') {
    // Go's scientific and general formats round exact ties to even. JS
    // toExponential rounds them away from zero. Inspect extra digits to
    // distinguish a true midpoint from a nearby binary approximation.
    const places = format ? decimals : 5
    const full = Math.abs(value).toExponential(36).split('e')[0].replace('.', '')
    const evenTie = /[02468]/.test(full[places]) && /^50+$/.test(full.slice(places + 1))
    let [digits, exponent] = value.toExponential(places).split('e')
    if (evenTie) digits = (value < 0 ? '-' : '') + full[0] + (places ? '.' + full.slice(1, places + 1) : '')
    const power = Number(exponent)
    if (!format && power >= -4 && power < 6) return String(Number(digits + 'e' + exponent))
    return (format ? digits : Number(digits)) + 'e' + (power < 0 ? '-' : '+') + String(Math.abs(power)).padStart(2, '0')
  }
  return formatValue(num(value), { format, decimals })
}

/** Mirrors ChartScale.Resolve. Inspect source values before calculating ticks. */
export function resolveScale(data: ChartData, type: string, stacking: string, spec?: ChartScale | null): ScaleResult {
  if (!spec || !data.included) return {}
  if (!supportsScale(type, stacking)) return { problem: 'Use an unstacked line, area, column or bar chart for custom axes.' }
  const { logBase, decimals } = spec
  if (spec.format && !['number', 'currency', 'percent', 'scientific'].includes(spec.format)) return { problem: 'Choose a supported tick format.' }
  if (spec.grid && !['auto', 'on', 'off'].includes(spec.grid)) return { problem: 'Choose a supported grid setting.' }
  if (logBase != null && logBase !== 0 && (type !== 'line' || !(logBase >= 2 && logBase <= 1000))) return { problem: 'Use a line chart with a log base between 2 and 1,000.' }
  if (decimals != null && (!Number.isInteger(decimals) || decimals < 0 || decimals > 6)) return { problem: 'Use 0 to 6 decimal places.' }
  for (const v of [spec.min, spec.max, spec.crossing]) {
    if (v == null) continue
    if (!Number.isFinite(v)) return { problem: 'Use finite limits and crossing values.' }
    if (logBase && v <= 0) return { problem: 'Logarithmic limits and crossing must be positive.' }
  }
  if (spec.min != null && spec.max != null && spec.min >= spec.max) return { problem: 'Minimum must be less than maximum.' }
  if (type !== 'line' && ((spec.min ?? 0) > 0 || (spec.max ?? 0) < 0 || spec.crossing)) return { problem: 'Bars, columns and areas need a zero baseline.' }
  let min = logBase ? Infinity : 0
  let max = logBase ? -Infinity : 0
  for (const field of data.series) {
    for (let i = 0; i < field.values.length; i++) {
      const value = field.values[i]
      if (value == null) continue
      if (logBase && value <= 0) return { problem: chartCellRef(data, field.column, i) + ' must be positive for a logarithmic axis.' }
      if (value < (spec.min ?? -Infinity) || value > (spec.max ?? Infinity)) return { problem: 'These bounds would hide the value at ' + chartCellRef(data, field.column, i) + '.' }
      min = Math.min(min, value)
      max = Math.max(max, value)
    }
  }
  min = spec.min ?? min
  max = spec.max ?? max
  if (min === max) {
    if (logBase) {
      if (spec.max == null && Number.isFinite(max * logBase)) max *= logBase
      else if (spec.min == null) min /= logBase
    } else if (spec.max == null) max += Math.max(1, Math.abs(max) * 0.1)
    else if (spec.min == null) min -= Math.max(1, Math.abs(min) * 0.1)
  }
  if (!(min < max) || !Number.isFinite(min) || !Number.isFinite(max) || (logBase && min <= 0)) return { problem: 'Adjust the limits to give the axis a finite span.' }
  const auto = !logBase && spec.min == null && spec.max == null
  const ticks = auto ? autoTicks(min, max) : boundedTicks({ min, max, logBase })
  min = Math.min(min, ticks[0])
  max = Math.max(max, ticks[ticks.length - 1])
  const crossing = spec.crossing ?? Math.max(min, Math.min(0, max))
  if (crossing < min || crossing > max) return { problem: 'Keep the crossing inside the axis bounds.' }
  const labels: string[] = []
  for (const tick of ticks) {
    if (spec.format === 'percent' && !Number.isFinite(tick * 100)) return { problem: 'Percent conversion exceeds the numeric range. Use scientific notation.' }
    const label = tickLabel(tick, spec)
    if (tick !== 0 && label === tickLabel(0, spec)) return { problem: 'A nonzero tick rounds to zero. Increase decimals or use scientific notation.' }
    if (label === labels.at(-1)) return { problem: 'Tick labels repeat. Increase decimals or change the format.' }
    if (label.length > 16 || (Math.abs(tick) >= 1e16 && ['percent', 'currency', 'number'].includes(spec.format ?? ''))) return { problem: 'Tick labels are too long. Reduce decimals or use scientific notation.' }
    labels.push(label)
  }
  return { scale: { min, max, logBase, crossing, ticks, labels, grid: spec.grid !== 'off' } }
}
