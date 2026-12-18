export function supportsElapsed(type: string) {
  return type === 'line' || type === 'area' || type === 'step'
}

/** Scale by elapsed days. Equal dates stay in source order at the same X. */
export function dateX(dates: number[], i: number, left: number, right: number) {
  const span = dates[dates.length - 1] - dates[0]
  return span ? left + (right - left) * ((dates[i] - dates[0]) / span) : (left + right) / 2
}

export function dateTicks(dates: number[], left: number, right: number) {
  const ticks: number[] = []
  let last = -Infinity
  for (let i = 0; i < dates.length; i++) {
    const x = dateX(dates, i, left, right)
    if (x - last < 82) continue
    ticks.push(i)
    last = x
  }
  return ticks
}

export function markerVisible(values: (number | null)[], i: number, hidden?: boolean) {
  return !hidden || (values[i - 1] == null && values[i + 1] == null)
}
