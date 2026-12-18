import type { ChartData } from './chart'
import { columnName, parseRange, rangeCols, rangeRef, type Range } from './refs'

export type ChartRange = Range & { columns?: number[] }
type Source = { range: ChartRange; ref: string; problem?: never } | { problem: string; range?: never; ref?: never }

/** Preserve source identities without evaluating cells between selected spans. */
export function chartSource(text: string, xy = false, rowSeries = false): Source {
  const parts = text.split(',', 258)
  if (rowSeries && parts.length > 1) return { problem: 'Use one rectangle for row series or switch to columns.' }
  if (xy && parts.length > 1) return { problem: 'Use one rectangle for X and Y, then choose columns in the series settings.' }
  const spans: Range[] = []
  const columns: number[] = []
  for (const part of parts) {
    const span = parseRange(part)
    if (!span) return { problem: 'Enter a range such as A1:B10, without the sheet name.' }
    if (parts.length === 1) return { range: span, ref: rangeRef(span) }
    const prev = spans.at(-1)
    if (prev) {
      if (span.start.row !== prev.start.row || span.end.row !== prev.end.row) return { problem: 'Use the same first and last rows for every range.' }
      if (span.start.col <= prev.end.col) return { problem: 'Select each column once, in ascending order.' }
    }
    if (columns.length + rangeCols(span) > 257) return { problem: 'Select at most 257 columns across all ranges.' }
    for (let c = span.start.col; c <= span.end.col; c++) columns.push(c)
    if (prev && span.start.col === prev.end.col + 1) prev.end = span.end
    else spans.push(span)
  }
  return { range: { start: spans[0].start, end: spans.at(-1)!.end, columns }, ref: spans.map(rangeRef).join(',') }
}

/** firstRow is the first physical observation coordinate, one-based on either axis. */
export function observationID(data: ChartData, i: number) {
  return data.rowSeries ? columnName(data.firstRow + i - 1) : String(data.firstRow + i)
}

export function chartCellRef(data: ChartData, field: string, i: number) {
  return data.rowSeries ? observationID(data, i) + field : field + observationID(data, i)
}
