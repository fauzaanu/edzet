// The formula stores only its reference and options. Keep this small drawing
// descriptor on the evaluated value, outside the workbook and undo history.
export interface Sparkline {
  kind: 'line' | 'column' | 'winloss' | 'bar'
  values: (number | null)[]
  min: number
  max: number
}

export function sparklineKind(name: string): Sparkline['kind'] | undefined {
  const kind = name.trim().toLowerCase()
  if (kind === 'win/loss') return 'winloss'
  if (kind === 'line' || kind === 'column' || kind === 'bar' || kind === 'winloss') return kind
}

/** Columns include zero. A signed stacked bar needs the extent of both stacks.
 * Shared limits that would erase observations fail in both evaluators. */
export function sparklineScale(kind: Sparkline['kind'], values: (number | null)[], limits?: [number, number]) {
  let min = 0
  let max = 0
  let count = 0
  for (const v of values) {
    if (v === null) continue
    count++
    if (kind === 'bar') {
      if (v < 0) min += v
      else max += v
    } else if (kind === 'winloss') {
      min = -1
      max = 1
    } else {
      if (kind === 'line' && count === 1) min = max = v
      min = Math.min(min, v)
      max = Math.max(max, v)
    }
  }
  if (!count) return
  if (limits) {
    const [a, b] = limits
    if (a >= b || a > min || b < max || (kind === 'winloss' && (a !== -1 || b !== 1))) return
    min = a
    max = b
  } else if (min === max) {
    min = Math.min(0, min)
    max = Math.max(0, max)
    if (min === max) max = 1
  }
  if (Number.isFinite(min) && Number.isFinite(max)) return { min, max, count }
}

// Fixed viewBox units. Normalize before subtraction to handle opposite signs
// near the largest finite value. No blank or error contributes a mark.
export function sparklinePaths({ kind, values, min, max }: Sparkline) {
  const unit = Math.max(Math.abs(min), Math.abs(max))
  const ratio = (v: number) => (v / unit - min / unit) / (max / unit - min / unit)
  const y = (v: number) => 20 - 18 * ratio(v)
  const x = (v: number) => 2 + 116 * ratio(v)
  const paths = { axis: '', line: '', points: '', gains: '', losses: '', zero: '' }
  if (kind === 'bar') paths.axis = `M${x(0)} 1v20`
  else if (min <= 0 && max >= 0) paths.axis = `M1 ${y(0)}h118`
  let positive = 0
  let negative = 0
  const band = 116 / values.length
  for (const [i, v] of values.entries()) {
    if (v === null) continue
    const center = 2 + band * (i + 0.5)
    if (kind === 'line') {
      const start = values[i - 1] == null
      paths.line += `${start ? 'M' : 'L'}${center} ${y(v)}`
      if (start || values[i + 1] == null) paths.points += `M${center} ${y(v)}h0`
    } else if (kind === 'bar') {
      const from = v < 0 ? negative : positive
      if (v < 0) negative += v
      else positive += v
      if (v !== 0) paths[v < 0 ? 'losses' : 'gains'] += `M${x(from)} 4H${x(from + v)}v14H${x(from)}Z`
    } else if (v === 0) {
      paths.zero += `M${center} ${y(0)}h0`
    } else {
      const end = y(kind === 'winloss' ? Math.sign(v) : v)
      paths[v < 0 ? 'losses' : 'gains'] += `M${center - band * 0.36} ${y(0)}V${end}h${band * 0.72}V${y(0)}Z`
    }
  }
  return paths
}
