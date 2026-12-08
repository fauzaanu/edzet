// Grid geometry: column widths and row heights with sparse custom sizes, and
// the windows of rows and columns to render. Offsets run along the sheet's
// inline direction, so an RTL sheet uses the same numbers from the right.
import { MAX_COLUMNS, MAX_ROWS, columnName, parseCell } from './refs'

export const DEFAULT_COL_WIDTH = 104
export const DEFAULT_ROW_HEIGHT = 26
export const HEADER_WIDTH = 52
export const HEADER_HEIGHT = 26
export const MIN_SIZE = 16
export const MAX_COL_WIDTH = 1200
export const MAX_ROW_HEIGHT = 600

/** One axis (rows or columns): sizes and offsets in pixels. */
export class Axis {
  private custom: [number, number][]

  constructor(sizes: Record<string, number | undefined> | null | undefined, readonly fallback: number, readonly count: number, rows: boolean) {
    this.custom = []
    for (const [key, size] of Object.entries(sizes ?? {})) {
      if (size === undefined || size === null || size < 0) continue
      const index = rows ? Number(key) - 1 : parseCell(key + '1')?.col ?? -1
      if (index >= 0 && index < count) this.custom.push([index, size])
    }
    this.custom.sort((a, b) => a[0] - b[0])
  }

  size(index: number): number {
    for (const [i, size] of this.custom) {
      if (i === index) return size
      if (i > index) break
    }
    return this.fallback
  }

  /** The start of an index from the axis origin. */
  offset(index: number): number {
    let offset = index * this.fallback
    for (const [i, size] of this.custom) {
      if (i >= index) break
      offset += size - this.fallback
    }
    return offset
  }

  /** The index at a pixel offset. */
  indexAt(offset: number): number {
    if (offset <= 0) return 0
    let start = 0
    let index = 0
    for (const [i, size] of this.custom) {
      const before = start + (i - index) * this.fallback
      if (offset < before) return Math.min(this.count - 1, index + Math.floor((offset - start) / this.fallback))
      if (offset < before + size) return i
      start = before + size
      index = i + 1
    }
    return Math.min(this.count - 1, index + Math.floor((offset - start) / this.fallback))
  }

  /** The indexes overlapping [from, from + length), plus overscan. */
  window(from: number, length: number, overscan = 2): { start: number; end: number } {
    const start = Math.max(0, this.indexAt(from) - overscan)
    const end = Math.min(this.count - 1, this.indexAt(from + length) + overscan)
    return { start, end }
  }
}

/** How far the grid extends: the used range plus room to grow, never past the sheet limits. */
export function gridExtent(used: { rows: number; cols: number }, active: { row: number; col: number }) {
  return {
    rows: Math.min(MAX_ROWS, Math.max(200, used.rows + 100, active.row + 50)),
    cols: Math.min(MAX_COLUMNS, Math.max(26, used.cols + 8, active.col + 8)),
  }
}

/** The key column sizes are stored under: letters. */
export const columnKey = (col: number) => columnName(col)
export const rowKey = (row: number) => String(row + 1)

/**
 * Places a pointer x (relative to the grid viewport's left edge) on the
 * inline axis: from the left for LTR sheets, from the right for RTL sheets.
 */
export function inlineOffset(clientX: number, left: number, width: number, rtl: boolean): number {
  return rtl ? left + width - clientX : clientX - left
}

/** The cell position (inline, block) of a cell in viewport pixels, given scroll and frozen panes. */
export function cellBox(cols: Axis, rows: Axis, cell: { row: number; col: number }, scroll: { x: number; y: number }, frozen: { rows: number; cols: number }) {
  const x = cols.offset(cell.col) - (cell.col >= frozen.cols ? scroll.x : 0)
  const y = rows.offset(cell.row) - (cell.row >= frozen.rows ? scroll.y : 0)
  return { inline: HEADER_WIDTH + x, block: HEADER_HEIGHT + y, width: cols.size(cell.col), height: rows.size(cell.row) }
}
