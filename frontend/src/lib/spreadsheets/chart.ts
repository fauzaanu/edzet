// Chart data and SVG geometry. A chart reads a range: the first column holds
// category labels and each further column is a series; a first row of text
// names the series.
import { valueText, type Value } from './formula'
import type { Range } from './refs'

export type ChartType = 'bar' | 'line' | 'pie'

export const CHART_TYPES: { value: ChartType; label: string }[] = [
  { value: 'bar', label: 'Bar' },
  { value: 'line', label: 'Line' },
  { value: 'pie', label: 'Pie' },
]

export interface ChartData { labels: string[]; series: { name: string; values: number[] }[] }

export const MAX_CHART_POINTS = 200

export function chartData(range: Range, value: (row: number, col: number) => Value): ChartData {
  const rows = Math.min(range.end.row - range.start.row + 1, MAX_CHART_POINTS + 1)
  const cols = Math.min(range.end.col - range.start.col + 1, 13)
  const cell = (r: number, c: number) => value(range.start.row + r, range.start.col + c)
  const single = cols === 1
  const header = rows > 1 && Array.from({ length: cols }, (_, c) => cell(0, c)).some((v, c) => (c > 0 || single) && v.kind === 'text')
  const first = header ? 1 : 0
  const labels: string[] = []
  for (let r = first; r < rows; r++) labels.push(single ? String(r - first + 1) : valueText(cell(r, 0)))
  const series: ChartData['series'] = []
  for (let c = single ? 0 : 1; c < cols; c++) {
    const values: number[] = []
    for (let r = first; r < rows; r++) {
      const v = cell(r, c)
      values.push(v.kind === 'number' ? v.num : 0)
    }
    series.push({ name: header ? valueText(cell(0, c)) : 'Series ' + (series.length + 1), values })
  }
  return { labels, series }
}

/** Round axis bounds and ticks covering the values. */
export function axis(values: number[], ticks = 5): { min: number; max: number; step: number; ticks: number[] } {
  let min = Math.min(0, ...values)
  let max = Math.max(0, ...values)
  if (min === max) max = min + 1
  const raw = (max - min) / ticks
  const magnitude = Math.pow(10, Math.floor(Math.log10(raw)))
  const step = [1, 2, 2.5, 5, 10].map(m => m * magnitude).find(s => s >= raw) ?? raw
  min = Math.floor(min / step) * step
  max = Math.ceil(max / step) * step
  const list: number[] = []
  for (let t = min; t <= max + step / 2; t += step) list.push(Number(t.toPrecision(12)))
  return { min, max, step, ticks: list }
}

export interface Slice { label: string; value: number; start: number; end: number; path: string }

/** Pie slices of the first series (negative values are left out). */
export function pieSlices(data: ChartData, cx: number, cy: number, radius: number): Slice[] {
  const values = (data.series[0]?.values ?? []).map(v => Math.max(0, v))
  const total = values.reduce((a, b) => a + b, 0)
  if (!total) return []
  const slices: Slice[] = []
  let angle = -Math.PI / 2
  values.forEach((value, i) => {
    if (!value) return
    const sweep = (value / total) * Math.PI * 2
    const end = angle + sweep
    const point = (a: number) => `${(cx + radius * Math.cos(a)).toFixed(2)} ${(cy + radius * Math.sin(a)).toFixed(2)}`
    const path = sweep >= Math.PI * 2 - 1e-9
      ? `M ${cx - radius} ${cy} a ${radius} ${radius} 0 1 0 ${radius * 2} 0 a ${radius} ${radius} 0 1 0 ${-radius * 2} 0`
      : `M ${cx} ${cy} L ${point(angle)} A ${radius} ${radius} 0 ${sweep > Math.PI ? 1 : 0} 1 ${point(end)} Z`
    slices.push({ label: data.labels[i] ?? '', value, start: angle, end, path })
    angle = end
  })
  return slices
}

/** Categorical colours for series and slices; they read on light and dark paper. */
export const CHART_COLORS = ['#2f6fb0', '#d07a2c', '#3f8f5a', '#b5475c', '#7a5bb5', '#2e8c8c', '#9a7b2f', '#5a6b7d']
