import type { MarketOptions, MarketProfile } from '../../../bindings/edzet/internal/spreadsheets/models'
import type { ChartData } from './chart'
import { chartCellRef } from './chartSource'

export type { MarketOptions, MarketProfile }
const roles = ['open', 'high', 'low', 'close', 'volume'] as const
type Role = typeof roles[number]
type MarketRow = { high: number; low: number; close: number; open?: number; volume?: number }
export interface MarketPlot {
  problem: string
  profile: MarketProfile
  fields: { role: Role; series: ChartData['series'][number] }[]
  candles: boolean
  // Preserve source offsets. An incomplete tuple leaves a gap in both panels.
  rows: (MarketRow | null)[]
}

export function marketPlot(data: ChartData, options?: MarketOptions | null): MarketPlot {
  const profile: MarketProfile = { count: 0, missing: 0, min: 0, max: 0, maxVolume: 0 }
  const fields: MarketPlot['fields'] = []
  const rows: MarketPlot['rows'] = []
  const fail = (problem: string): MarketPlot => ({
    problem, profile: { count: 0, missing: 0, min: 0, max: 0, maxVolume: 0 }, fields: [], candles: false, rows: [],
  })
  if (data.problem) return fail(data.problem)
  if (data.rowSeries || data.series.length < 3 || data.series.length > 5) {
    return fail('Choose a label column and three to five value columns for stock prices and volume.')
  }
  if (data.labels.length > 512) return fail('Select at most 512 market observations, including gaps.')
  if (!options?.high || !options.low || !options.close) return fail('Assign the high, low and close columns.')
  if (options.candles && !options.open) return fail('Candlesticks require an open column.')
  for (const role of roles) {
    const column = options[role]
    if (!column) continue
    const series = data.series.find(field => field.column === column)
    if (!series) return fail('Choose a selected value column for ' + role + '.')
    if (fields.some(field => field.series === series)) return fail('Assign column ' + column + ' to only one market role.')
    fields.push({ role, series })
  }
  if (fields.length !== data.series.length) return fail('Assign every selected value column a market role.')

  for (let i = 0; i < data.labels.length; i++) {
    const ref = (role: Role) => chartCellRef(data, options[role]!, i)
    const row: Partial<MarketRow> = {}
    let missing = !!data.categoryGaps?.[i]
    for (const { role, series } of fields) {
      const value = series.values[i]
      if (value == null || series.gaps[i]) missing = true
      else if (!Number.isFinite(value)) return fail(ref(role) + ' must be finite.')
      else row[role] = value
    }
    // Validate every available bound, including on otherwise incomplete rows.
    const { high, low, close, volume } = row
    if (high != null && low != null && high < low) return fail(ref('high') + ' high is below ' + ref('low') + ' low.')
    for (const role of ['open', 'close'] as const) {
      const value = row[role]
      if (value == null) continue
      if (high != null && value > high) return fail(ref(role) + ' ' + role + ' exceeds ' + ref('high') + ' high.')
      if (low != null && value < low) return fail(ref(role) + ' ' + role + ' is below ' + ref('low') + ' low.')
    }
    if (volume != null && volume < 0) return fail(ref('volume') + ' volume cannot be negative.')
    if (missing || high == null || low == null || close == null) {
      rows.push(null)
      profile.missing++
      continue
    }
    rows.push({ ...row, high, low, close })
    profile.min = profile.count ? Math.min(profile.min, low) : low
    profile.max = profile.count ? Math.max(profile.max, high) : high
    profile.maxVolume = Math.max(profile.maxVolume, volume ?? 0)
    profile.count++
  }
  return {
    problem: profile.count ? '' : 'No complete price observations.',
    profile, fields, candles: !!options.candles, rows,
  }
}
