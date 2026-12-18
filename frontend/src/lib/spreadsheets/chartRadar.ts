import type { ChartData } from './chart'
import { chartCellRef } from './chartSource'

interface Point { x: number; y: number; radius: number }
export interface RadarPlot {
  problem: string
  spokes: (Point & { label: string })[]
  rings: { value: number; path: string }[]
  layers: { path: string; fill: boolean; markers: Point[]; points: (Point | null)[] }[]
}

export function radarPlot(data: ChartData, style = 'plain'): RadarPlot {
  const { labels, series, categoryColumn } = data
  const count = labels.length
  const invalid = (problem: string): RadarPlot => ({ problem, spokes: [], rings: [], layers: [] })
  if (data.problem) return invalid(data.problem)
  if (!categoryColumn || data.rowSeries || count < 3 || count > 64 || !series.length || series.length > 12)
    return invalid('Choose 3–64 rows with a label column followed by 1–12 value columns.')
  if (style && !['plain', 'markers', 'filled'].includes(style)) return invalid('Choose a supported radar style.')
  const values = series.flatMap(s => s.values.filter((v): v is number => v != null))
  if (!values.length || !values.every(Number.isFinite) || series.some(s => s.values.length !== count))
    return invalid('Check the radar range and numeric values.')

  const signed = Math.min(...values) < 0
  const max = Math.max(...values.map(Math.abs)) || 1
  const point = (i: number, fraction: number): Point => {
    const angle = 2 * Math.PI * i / count
    const radius = 18 + 108 * fraction
    return { x: radius * Math.sin(angle), y: -radius * Math.cos(angle), radius }
  }
  const spokes = labels.map((label, i) => ({
    ...point(i, 1), label: label.trim() ? label : chartCellRef(data, categoryColumn, i),
  }))
  const xy = (p: Point) => p.x + ',' + p.y
  const rings = [0, .25, .5, .75, 1].map(t => ({
    value: max * (signed ? 2 * t - 1 : t),
    path: 'M' + spokes.map((_, i) => xy(point(i, t))).join('L') + 'Z',
  }))
  const layers = series.map(({ values }) => {
    const points = values.map((v, i) => v == null ? null : point(i, signed ? (1 + v / max) / 2 : v / max))
    const complete = !points.includes(null)
    const markers: Point[] = []
    let path = ''
    // Begin just after a gap so adjacent values across the seam stay connected.
    const start = points.indexOf(null) + 1
    for (let j = 0; j < count; j++) {
      const i = (start + j) % count
      const p = points[i]
      if (!p) continue
      const previous = points[(i + count - 1) % count]
      const next = points[(i + 1) % count]
      if (style === 'markers' || (!previous && !next)) markers.push(p)
      path += (j && previous ? 'L' : 'M') + xy(p)
    }
    return { points, markers, path: complete ? path + 'Z' : path, fill: complete && style === 'filled' }
  })
  return { problem: '', spokes, rings, layers }
}
