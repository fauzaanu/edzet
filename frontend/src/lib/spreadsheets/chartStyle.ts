import type { ChartPoint } from '../../../bindings/edzet/internal/spreadsheets/models'
import { CHART_COLORS, circular, type ChartData, type ChartType } from './chart'

export type { ChartPoint }
export function chartPalette(theme?: string) {
  switch (theme) {
    case 'ocean': return ['#006b83','#368852','#6f53a2','#a65829','#2053a6','#ae366d','#637413','#55616c']
    case 'ember': return ['#b8402a','#815098','#a36404','#287977','#a52a60','#426a99','#677026','#76574a']
    default: return CHART_COLORS
  }
}

export function pointFields(type: ChartType, data: ChartData, hasCategories: boolean) {
  if (!hasCategories) return []
  if (circular(type)) return data.series.slice(0, 1)
  return type === 'horizontal' || type === 'column' ? data.series : []
}

export function categoryCounts(labels: string[]) {
  const counts = new Map<string, number>()
  for (const label of labels) counts.set(label, (counts.get(label) ?? 0) + 1)
  return counts
}

export function pointColors(data: ChartData, points?: ChartPoint[] | null) {
  const colors = new Map<string, Map<string, string>>()
  let suspended = 0
  if (points?.length) {
    const counts = categoryCounts(data.labels)
    for (const { column, category, color } of points) {
      if (counts.get(category) !== 1 || !/^#[a-f\d]{6}$/i.test(color)) {
        suspended++
        continue
      }
      if (!colors.has(column)) colors.set(column, new Map())
      colors.get(column)!.set(category, color)
    }
  }
  return { colors, suspended }
}
