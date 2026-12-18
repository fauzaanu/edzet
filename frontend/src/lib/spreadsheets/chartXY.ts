import type { ChartSeries } from '../../../bindings/edzet/internal/spreadsheets/models'
import { CHART_COLORS, axis, reasons, type ChartData } from './chart'

export type XYType = 'scatter' | 'bubble'

export function xyChart(type: string): type is XYType {
  return type === 'scatter' || type === 'bubble'
}

export function defaultXY(columns: string[], type: XYType): ChartSeries[] {
  if (type === 'bubble') return columns.length === 3 ? [{ xColumn: columns[0], column: columns[1], sizeColumn: columns[2] }] : []
  return columns.slice(1).map(column => ({ column, xColumn: columns[0] }))
}

type XYField = ChartData['series'][number]
interface XYLayer {
  x: XYField
  y: XYField
  size?: XYField
  style: ChartSeries
  color: string
  // One entry per source row. Null marks an included observation.
  gaps: (string | null)[]
}

export function xyPlot(data: ChartData, type: XYType, overrides?: ChartSeries[] | null, palette = CHART_COLORS) {
  const fields = new Map(data.series.map(field => [field.column, field]))
  const bindings = overrides?.length ? overrides : defaultXY([...fields.keys()], type)
  const layers: XYLayer[] = []
  const mapped = new Set<string>()
  const unused = new Set(fields.keys())
  let maxSize = 0, included = 0, zeroSize = 0
  let minX = 0, maxX = 0, minY = 0, maxY = 0
  const excluded: ChartData['excluded'] = {}
  let problem = ''
  if (fields.size < (type === 'bubble' ? 3 : 2)) {
    problem = type === 'bubble' ? 'Select separate X, Y and size columns.' : 'Select separate X and Y columns.'
  } else if (!bindings.length) {
    problem = 'Choose a Y series and assign its X and size columns.'
  }
  for (const style of bindings) {
    const x = fields.get(style.xColumn ?? '')
    const y = fields.get(style.column)
    const size = fields.get(style.sizeColumn ?? '')
    if (!x || !y || x === y || mapped.has(y.column)) {
      problem = 'Choose distinct X and Y columns in the range. Use each Y series once.'
      break
    }
    if (type === 'bubble' && (!size || size === x || size === y)) {
      problem = 'Choose a size column distinct from X and Y.'
      break
    }
    if (style.hideMarkers && (type === 'bubble' || !style.mark || style.mark === 'points')) {
      problem = 'Points and bubbles require visible markers.'
      break
    }
    mapped.add(y.column)
    const inputs = size ? [x, y, size] : [x, y]
    for (const field of inputs) unused.delete(field.column)
    const gaps: (string | null)[] = []
    for (let i = 0; i < data.labels.length; i++) {
      const weight = size?.values[i]
      if (size && weight != null && weight < 0 && !problem) {
        problem = 'Negative bubble size at ' + size.column + (data.firstRow + i) + '. Choose nonnegative sizes.'
      }
      const missing = inputs.find(field => field.gaps[i])
      if (missing) {
        const why = missing.gaps[i]!
        excluded[why] = (excluded[why] ?? 0) + 1
        gaps.push(missing.column + (data.firstRow + i) + ' · ' + reasons[why])
        continue
      }
      gaps.push(null)
      included++
      minX = Math.min(minX, x.values[i]!)
      maxX = Math.max(maxX, x.values[i]!)
      minY = Math.min(minY, y.values[i]!)
      maxY = Math.max(maxY, y.values[i]!)
      if (weight === 0) zeroSize++
      maxSize = Math.max(maxSize, weight ?? 0)
    }
    const color = style.color && /^#[a-f\d]{6}$/i.test(style.color) ? style.color : palette[layers.length % palette.length]
    layers.push({ x, y, size, style, color, gaps })
  }
  if (!problem && !included) problem = 'No complete numeric observations. Check each required column.'
  const counts = Object.entries(excluded).map(([why, n]) => n + ' ' + reasons[why as keyof typeof reasons])
  const summary = [
    included + ' of ' + data.labels.length * layers.length + ' observations included',
    data.header ? 'First row as headers' : 'No headers',
    ...(counts.length ? ['Excluded ' + counts.join(', ')] : []),
    ...(unused.size ? ['Unbound columns ' + [...unused].join(', ')] : []),
    ...(type === 'bubble' ? ['Circle area represents size'] : []),
    ...(zeroSize ? [zeroSize + ' zero-size bubbles have no visible area'] : []),
  ].join(' · ')
  return { layers, problem, summary, excluded, included, maxSize, zeroSize, xAxis: axis([minX, maxX]), yAxis: axis([minY, maxY]) }
}

export type XYPlot = ReturnType<typeof xyPlot>

export function bubbleRadius(size: number, maximum: number) {
  return maximum > 0 ? 12 * Math.sqrt(size / maximum) : 0
}

/** Emit one path per layer, preserving order even if X doubles back. */
export function xyPath(layer: XYLayer, x: (v: number) => number, y: (v: number) => number, maximum: number) {
  const line: string[] = [], markers: string[] = []
  const connected = layer.style.mark === 'straight' || layer.style.mark === 'smooth'
  let previousX = 0, previousY = 0
  layer.gaps.forEach((gap, i) => {
    if (gap !== null) return
    const px = x(layer.x.values[i]!), py = y(layer.y.values[i]!)
    const radius = layer.size ? bubbleRadius(layer.size.values[i]!, maximum) : 3
    const isolated = layer.gaps[i - 1] !== null && layer.gaps[i + 1] !== null
    if ((!layer.style.hideMarkers || isolated) && radius > 0) {
      markers.push(`M${px - radius},${py}a${radius},${radius} 0 1 0 ${2 * radius},0a${radius},${radius} 0 1 0 ${-2 * radius},0Z`)
    }
    if (!connected) return
    if (i === 0 || layer.gaps[i - 1] !== null) line.push(`M${px},${py}`)
    else if (layer.style.mark === 'smooth') {
      const mid = (previousX + px) / 2
      line.push(`C${mid},${previousY} ${mid},${py} ${px},${py}`)
    } else line.push(`L${px},${py}`)
    previousX = px
    previousY = py
  })
  return { line: line.join(''), markers: markers.join('') }
}
