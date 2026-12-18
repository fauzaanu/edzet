import { chartType, type ChartData, type ChartType } from '../spreadsheets/chart'
import { chartLayers, type ChartPlot } from '../spreadsheets/chartLayers'
import { columnName } from '../spreadsheets/refs'

export interface CanvasChartPreviewInput {
  type: string
  labels: string[]
  series: { name: string; values: number[] }[]
  sheetName?: string
}

export function canvasChartPreview(ch: CanvasChartPreviewInput): {
  type: ChartType
  data: ChartData
  plot: ChartPlot
} {
  const type = chartType(ch.type) ?? 'column'
  let included = 0
  let total = 0
  const series: ChartData['series'] = ch.series.map((s, idx) => {
    const values: (number | null)[] = []
    const gaps: ChartData['series'][number]['gaps'] = []
    for (const v of s.values) {
      if (Number.isFinite(v)) {
        values.push(v)
        gaps.push(undefined)
        included++
        if (idx === 0 && v > 0) total += v
      } else {
        values.push(null)
        gaps.push('blank')
      }
    }
    return {
      name: s.name,
      column: columnName(idx + 1),
      values,
      gaps,
    }
  })
  const data: ChartData = {
    sheetName: ch.sheetName,
    labels: ch.labels,
    series,
    header: true,
    firstRow: 1,
    included,
    excluded: {},
    problem: included ? '' : 'No numeric values.',
    total,
    legacyReview: '',
  }
  return { type, data, plot: chartLayers(data, type) }
}
