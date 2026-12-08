// Selection and keyboard movement. A selection is an anchor cell, the active
// cell, and the rectangle between them. In an RTL sheet column A sits on the
// right, so the arrow keys move in the visual direction.
import { MAX_COLUMNS, MAX_ROWS, normalizeRange, type Cell, type Range } from './refs'

export interface Selection { anchor: Cell; active: Cell }

export const selectionRange = (s: Selection): Range => normalizeRange(s.anchor, s.active)
export const at = (cell: Cell): Selection => ({ anchor: { ...cell }, active: { ...cell } })

const clamp = (cell: Cell): Cell => ({
  row: Math.min(MAX_ROWS - 1, Math.max(0, cell.row)),
  col: Math.min(MAX_COLUMNS - 1, Math.max(0, cell.col)),
})

export interface MoveContext {
  rtl: boolean
  /** Reports whether a cell holds input, for Ctrl/Cmd+arrow jumps. */
  filled: (cell: Cell) => boolean
  /** The used extent, for Ctrl/Cmd+End and jumps past the data. */
  used: { rows: number; cols: number }
  /** Rows hidden by a filter are skipped when moving up and down. */
  hidden?: (row: number) => boolean
}

export interface KeyInput { key: string; shift: boolean; mod: boolean }

/** Moves one step or jumps to the edge of a data block, like spreadsheets do. */
function step(cell: Cell, dr: number, dc: number, jump: boolean, ctx: MoveContext): Cell {
  if (!jump) {
    let next = clamp({ row: cell.row + dr, col: cell.col + dc })
    while (dr && ctx.hidden?.(next.row) && next.row > 0 && next.row < MAX_ROWS - 1) next = { row: next.row + dr, col: next.col }
    return next
  }
  const limit = dr ? MAX_ROWS - 1 : MAX_COLUMNS - 1
  const edge = dr ? ctx.used.rows - 1 : ctx.used.cols - 1
  const position = (c: Cell) => dr ? c.row : c.col
  const move = (c: Cell): Cell => ({ row: c.row + dr, col: c.col + dc })
  const forward = dr + dc > 0
  const end = (p: number): Cell => dr ? { row: p, col: cell.col } : { row: cell.row, col: p }
  let next = move(cell)
  if (position(next) < 0 || position(next) > limit) return cell
  if (ctx.filled(cell) && ctx.filled(next)) {
    // Run to the last filled cell of this block.
    while (position(move(next)) >= 0 && position(move(next)) <= limit && ctx.filled(move(next))) next = move(next)
    return next
  }
  // Skip blanks to the next filled cell, or go to the sheet edge.
  for (;;) {
    if (ctx.filled(next)) return next
    if (forward ? position(next) >= edge : position(next) <= 0) return end(forward ? limit : 0)
    next = move(next)
  }
}

/**
 * Applies a navigation key to a selection. Returns null for keys it does not
 * handle. Tab and Enter move inside a multi-cell selection and wrap.
 */
export function moveSelection(s: Selection, input: KeyInput, ctx: MoveContext): Selection | null {
  const { key, shift, mod } = input
  const range = selectionRange(s)
  const multi = range.start.row !== range.end.row || range.start.col !== range.end.col
  const extend = (cell: Cell): Selection => shift ? { anchor: s.anchor, active: cell } : at(cell)
  const left = ctx.rtl ? 1 : -1
  switch (key) {
    case 'ArrowUp': return extend(step(s.active, -1, 0, mod, ctx))
    case 'ArrowDown': return extend(step(s.active, 1, 0, mod, ctx))
    case 'ArrowLeft': return extend(step(s.active, 0, left, mod, ctx))
    case 'ArrowRight': return extend(step(s.active, 0, -left, mod, ctx))
    case 'Home': return extend(mod ? { row: 0, col: 0 } : { row: s.active.row, col: 0 })
    case 'End': return extend(mod
      ? { row: Math.max(0, ctx.used.rows - 1), col: Math.max(0, ctx.used.cols - 1) }
      : { row: s.active.row, col: Math.max(0, lastInRow(s.active.row, ctx)) })
    case 'PageUp': return extend(clamp({ row: s.active.row - 20, col: s.active.col }))
    case 'PageDown': return extend(clamp({ row: s.active.row + 20, col: s.active.col }))
    case 'Tab': case 'Enter': {
      const across = key === 'Tab'
      const back = shift
      if (!multi) {
        const next = across ? { row: s.active.row, col: s.active.col + (back ? -1 : 1) } : { row: s.active.row + (back ? -1 : 1), col: s.active.col }
        return at(clamp(next))
      }
      return { anchor: s.anchor, active: cycle(s.active, range, across, back) }
    }
  }
  return null
}

function lastInRow(row: number, ctx: MoveContext): number {
  for (let col = ctx.used.cols - 1; col >= 0; col--) if (ctx.filled({ row, col })) return col
  return 0
}

/** The next cell inside a selection, row by row (Tab) or column by column (Enter), wrapping. */
function cycle(cell: Cell, r: Range, across: boolean, back: boolean): Cell {
  const width = r.end.col - r.start.col + 1
  const height = r.end.row - r.start.row + 1
  const total = width * height
  const index = across
    ? (cell.row - r.start.row) * width + (cell.col - r.start.col)
    : (cell.col - r.start.col) * height + (cell.row - r.start.row)
  const next = (index + (back ? -1 : 1) + total) % total
  return across
    ? { row: r.start.row + Math.floor(next / width), col: r.start.col + (next % width) }
    : { row: r.start.row + (next % height), col: r.start.col + Math.floor(next / height) }
}

/** Ctrl/Cmd+Space: the whole columns of the selection. */
export function selectColumns(s: Selection): Selection {
  const r = selectionRange(s)
  return { anchor: { row: 0, col: s.anchor.col === r.start.col ? r.start.col : r.end.col }, active: { row: MAX_ROWS - 1, col: s.active.col } }
}

/** Shift+Space: the whole rows of the selection. */
export function selectRows(s: Selection): Selection {
  return { anchor: { row: s.anchor.row, col: 0 }, active: { row: s.active.row, col: MAX_COLUMNS - 1 } }
}

export const selectAll = (): Selection => ({ anchor: { row: 0, col: 0 }, active: { row: MAX_ROWS - 1, col: MAX_COLUMNS - 1 } })

export const isWholeColumns = (r: Range) => r.start.row === 0 && r.end.row === MAX_ROWS - 1
export const isWholeRows = (r: Range) => r.start.col === 0 && r.end.col === MAX_COLUMNS - 1

/**
 * Converts a pointer x offset (from the grid's left edge, past the row
 * header) to a column in a sheet laid out left to right or right to left.
 */
export function columnAt(x: number, widths: (col: number) => number, totalWidth: number, rtl: boolean): number {
  let offset = rtl ? totalWidth - x : x
  for (let col = 0; col < MAX_COLUMNS; col++) {
    const width = widths(col)
    if (offset < width) return col
    offset -= width
  }
  return MAX_COLUMNS - 1
}
