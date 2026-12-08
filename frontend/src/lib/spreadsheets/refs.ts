// A1 references. Mirrors internal/spreadsheets/refs.go.

export const MAX_COLUMNS = 16384
export const MAX_ROWS = 1048576

/** A zero-based cell position. */
export interface Cell { row: number; col: number }

/** An inclusive rectangle of cells. */
export interface Range { start: Cell; end: Cell }

export function columnName(col: number): string {
  if (col < 0) return ''
  let name = ''
  for (let c = col; c >= 0; c = Math.floor(c / 26) - 1) name = String.fromCharCode(65 + (c % 26)) + name
  return name
}

/** Column letters to a zero-based index, or -1. */
export function columnIndex(letters: string): number {
  if (!letters || letters.length > 3) return -1
  let index = 0
  for (const ch of letters.toUpperCase()) {
    const code = ch.charCodeAt(0)
    if (code < 65 || code > 90) return -1
    index = index * 26 + code - 64
  }
  return index > MAX_COLUMNS ? -1 : index - 1
}

export const cellRef = (cell: Cell) => columnName(cell.col) + (cell.row + 1)

export interface ParsedRef { cell: Cell; absCol: boolean; absRow: boolean }

const refPattern = /^(\$?)([A-Za-z]{1,3})(\$?)([1-9][0-9]{0,6})$/

/** Reads an A1 reference with optional $ markers, or null. */
export function parseRef(ref: string): ParsedRef | null {
  const match = refPattern.exec(ref)
  if (!match) return null
  const col = columnIndex(match[2])
  const row = Number(match[4])
  if (col < 0 || row > MAX_ROWS) return null
  return { cell: { row: row - 1, col }, absCol: match[1] === '$', absRow: match[3] === '$' }
}

export function parseCell(ref: string): Cell | null {
  return parseRef(ref)?.cell ?? null
}

export function normalizeRange(a: Cell, b: Cell): Range {
  return {
    start: { row: Math.min(a.row, b.row), col: Math.min(a.col, b.col) },
    end: { row: Math.max(a.row, b.row), col: Math.max(a.col, b.col) },
  }
}

/** Reads "A1", "A1:C10", "A:C" or "2:5" (whole columns and rows span the sheet). */
export function parseRange(ref: string): Range | null {
  const text = ref.trim()
  const [left, right, extra] = text.split(':')
  if (extra !== undefined) return null
  if (right === undefined) {
    const cell = parseCell(left)
    return cell ? { start: cell, end: cell } : null
  }
  const a = parseCell(left)
  if (a) {
    const b = parseCell(right)
    return b ? normalizeRange(a, b) : null
  }
  const ca = columnIndex(left.replaceAll('$', ''))
  const cb = columnIndex(right.replaceAll('$', ''))
  if (ca >= 0 && cb >= 0) return normalizeRange({ row: 0, col: ca }, { row: MAX_ROWS - 1, col: cb })
  const ra = Number(left.replaceAll('$', ''))
  const rb = Number(right.replaceAll('$', ''))
  if (Number.isInteger(ra) && Number.isInteger(rb) && ra >= 1 && rb >= 1 && ra <= MAX_ROWS && rb <= MAX_ROWS) {
    return normalizeRange({ row: ra - 1, col: 0 }, { row: rb - 1, col: MAX_COLUMNS - 1 })
  }
  return null
}

export function rangeRef(range: Range): string {
  const a = cellRef(range.start)
  const b = cellRef(range.end)
  return a === b ? a : a + ':' + b
}

export const rangeRows = (r: Range) => r.end.row - r.start.row + 1
export const rangeCols = (r: Range) => r.end.col - r.start.col + 1

export function rangeContains(r: Range, c: Cell): boolean {
  return c.row >= r.start.row && c.row <= r.end.row && c.col >= r.start.col && c.col <= r.end.col
}

/** Separates "Sheet2!A1" or "'My Sheet'!A1:B2" into a sheet name and the reference. */
export function splitSheetRef(ref: string): { sheet: string; rest: string } | null {
  const text = ref.trim()
  if (text.startsWith("'")) {
    let name = ''
    for (let i = 1; i < text.length; i++) {
      if (text[i] === "'") {
        if (text[i + 1] === "'") { name += "'"; i++; continue }
        if (text[i + 1] === '!') return { sheet: name, rest: text.slice(i + 2) }
        return null
      }
      name += text[i]
    }
    return null
  }
  const bang = text.lastIndexOf('!')
  return bang >= 0 ? { sheet: text.slice(0, bang), rest: text.slice(bang + 1) } : { sheet: '', rest: text }
}

/** Writes a sheet name for a formula reference, quoting when needed. */
export function quoteSheet(name: string): string {
  const plain = /^[A-Za-z_][A-Za-z0-9_]*$/.test(name) && columnIndex(name.replace(/[0-9]+$/, '')) < 0
  return plain ? name : "'" + name.replaceAll("'", "''") + "'"
}
