// Keep stage identities and running arithmetic in sync with stages.go.
import type { Stage } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartData, ChartType } from './chart'
import { chartCellRef } from './chartSource'

export type { Stage }

export function stagePlot(data: ChartData, type: ChartType, subtotals?: string[] | null): { problem: string; stages: Stage[] } {
  const fail = (problem: string) => ({ problem, stages: [] })
  if (data.problem) return fail(data.problem)
  if (type !== 'waterfall' && type !== 'funnel') return fail('Choose a waterfall or funnel chart.')
  if (data.rowSeries || data.series.length !== 1) return fail('Choose one value column and an optional category column.')
  const { column, values, gaps } = data.series[0]
  if (values.length > 128) return fail('Select at most 128 stages, including gaps.')
  if (subtotals?.length && type !== 'waterfall') return fail('Subtotals require a waterfall chart.')
  if ((subtotals?.length ?? 0) > values.length) return fail('Choose at most one subtotal per stage.')
  const refs = values.map((_, i) => chartCellRef(data, column, i))
  const totals = new Set<string>()
  for (const ref of subtotals ?? []) {
    if (!refs.includes(ref)) return fail('Subtotal ' + ref + ' must name a value cell in the selected observations.')
    if (totals.has(ref)) return fail(ref + ' is a duplicate subtotal.')
    totals.add(ref)
  }

  const stages: Stage[] = []
  let started = false
  let sum = 0, correction = 0
  for (const [i, value] of values.entries()) {
    const ref = refs[i]
    const base = sum + correction
    const gap = gaps[i]
    if (gap) {
      if (totals.has(ref)) return fail(ref + ' must be numeric for a subtotal.')
      stages.push({ ref, kind: 'gap', base, end: base, gap })
    } else if (value == null || !Number.isFinite(value)) {
      return fail(ref + ' must have a finite stage value.')
    } else if (type === 'funnel') {
      if (value < 0) return fail(ref + ' must be nonnegative for a funnel.')
      stages.push({ ref, value, kind: 'stage', base: 0, end: value })
    } else if (totals.has(ref)) {
      if (!started) return fail(ref + ' needs a starting value before a subtotal.')
      if (Math.abs(value - base) > 1e-12 * Math.max(Math.abs(value), Math.abs(base))) {
        return fail(ref + ' subtotal ' + value + ' does not match the running total ' + base + '.')
      }
      stages.push({ ref, value, kind: 'subtotal', base: 0, end: base })
    } else {
      // Neumaier compensation preserves small changes across large offsets.
      const next = sum + value
      correction += Math.abs(sum) >= Math.abs(value) ? (sum - next) + value : (value - next) + sum
      sum = next
      const end = sum + correction
      if (!Number.isFinite(end)) return fail(ref + ' would overflow the waterfall running total.')
      const kind = !started ? 'start' : value > 0 ? 'gain' : value < 0 ? 'loss' : 'zero'
      stages.push({ ref, value, kind, base, end })
      started = true
    }
  }
  return { stages, problem: '' }
}
