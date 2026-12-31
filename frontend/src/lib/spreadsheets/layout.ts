// Grid geometry: column widths and row heights with sparse custom sizes, and
// the windows of rows and columns to render. Offsets run along the sheet's
// inline direction, so an RTL sheet uses the same numbers from the right.
import { MAX_COLUMNS, MAX_ROWS, columnName, parseCell } from './refs'

export const DEFAULT_COL_WIDTH = 152
export const DEFAULT_ROW_HEIGHT = 26
export const MAX_AUTO_ROW_HEIGHT = 130 // Seven lines plus padding at the default text size.
export const HEADER_WIDTH = 52
export const HEADER_HEIGHT = 26
export const MIN_SIZE = 16
export const MAX_COL_WIDTH = 1200
export const MAX_ROW_HEIGHT = 600

/** Keep only expanded rows. Saved sizes and filtered rows take precedence in the grid. */
export function autoRowHeights(measured: ReadonlyMap<string, number>) {
  const heights: Record<string, number> = {}
  for (const [ref, height] of measured) {
    const cell = parseCell(ref)
    if (!cell || height <= DEFAULT_ROW_HEIGHT) continue
    const key = rowKey(cell.row)
    heights[key] = Math.max(heights[key] ?? 0, Math.min(MAX_AUTO_ROW_HEIGHT, Math.ceil(height)))
  }
  return heights
}

/** One axis (rows or columns): sizes and offsets in pixels. */
export class Axis {
  private custom: [number, number][]
  private sizeMap: Map<number, number>
  private prefixDelta: number[]
  private customStart: number[]
  private customEnd: number[]

  constructor(sizes: Record<string, number | undefined> | null | undefined, readonly fallback: number, readonly count: number, rows: boolean) {
    this.custom = []
    this.sizeMap = new Map()
    for (const [key, size] of Object.entries(sizes ?? {})) {
      if (size === undefined || size === null || size < 0) continue
      const index = rows ? Number(key) - 1 : parseCell(key + '1')?.col ?? -1
      if (index >= 0 && index < count) {
        this.sizeMap.set(index, size)
      }
    }
    for (const [index, size] of this.sizeMap) this.custom.push([index, size])
    this.custom.sort((a, b) => a[0] - b[0])
    const len = this.custom.length
    this.prefixDelta = new Array(len + 1)
    this.customStart = new Array(len)
    this.customEnd = new Array(len)
    this.prefixDelta[0] = 0
    for (let k = 0; k < len; k++) {
      const [index, size] = this.custom[k]
      const start = index * fallback + this.prefixDelta[k]
      this.customStart[k] = start
      this.customEnd[k] = start + size
      this.prefixDelta[k + 1] = this.prefixDelta[k] + (size - fallback)
    }
  }

  size(index: number): number {
    return this.sizeMap.get(index) ?? this.fallback
  }

  /** The start of an index from the axis origin. */
  offset(index: number): number {
    let lo = 0
    let hi = this.custom.length
    while (lo < hi) {
      const mid = (lo + hi) >>> 1
      if (this.custom[mid][0] < index) lo = mid + 1
      else hi = mid
    }
    return index * this.fallback + this.prefixDelta[lo]
  }

  /** The index at a pixel offset. */
  indexAt(offset: number): number {
    if (offset <= 0) return 0
    const len = this.custom.length
    let lo = 0
    let hi = len
    while (lo < hi) {
      const mid = (lo + hi) >>> 1
      if (this.customEnd[mid] <= offset) lo = mid + 1
      else hi = mid
    }
    if (lo < len && offset >= this.customStart[lo]) return this.custom[lo][0]
    const prevStart = lo > 0 ? this.customEnd[lo - 1] : 0
    const prevIndex = lo > 0 ? this.custom[lo - 1][0] + 1 : 0
    return Math.min(this.count - 1, prevIndex + Math.floor((offset - prevStart) / this.fallback))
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

/**
 * Resolves a viewport-relative (inline, block) pointer position to a cell or header
 * coordinate (-1 for headers) mathematically using Axis.indexAt, without forcing layout.
 */
export function cellAtPoint(
  cols: Axis,
  rows: Axis,
  inline: number,
  block: number,
  scroll: { x: number; y: number },
  frozen: { rows: number; cols: number },
  frozenWidth = cols.offset(frozen.cols),
  frozenHeight = rows.offset(frozen.rows),
): { row: number; col: number } {
  let col: number
  if (inline < HEADER_WIDTH) col = -1
  else if (frozen.cols > 0 && inline < HEADER_WIDTH + frozenWidth) col = Math.min(frozen.cols - 1, cols.indexAt(inline - HEADER_WIDTH))
  else col = Math.max(frozen.cols, cols.indexAt(inline - HEADER_WIDTH + scroll.x))

  let row: number
  if (block < HEADER_HEIGHT) row = -1
  else if (frozen.rows > 0 && block < HEADER_HEIGHT + frozenHeight) row = Math.min(frozen.rows - 1, rows.indexAt(block - HEADER_HEIGHT))
  else row = Math.max(frozen.rows, rows.indexAt(block - HEADER_HEIGHT + scroll.y))

  return { row, col }
}
