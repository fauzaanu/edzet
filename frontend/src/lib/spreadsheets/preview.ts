// A small, read-only look at a stored workbook for Home thumbnails. It reads
// the same text format as internal/spreadsheets (format.go) without loading
// the grid or the formula engine.
import { parseCell } from './refs'

export interface SheetPreview {
  /** Column A on the right. */
  rtl: boolean
  /** How many sheets the workbook holds. */
  sheets: number
  /** The top-left cells of the active sheet, row by row. */
  rows: string[][]
}

const storedPrefix = '<!-- edzet:workbook '
const escapes: Record<string, string> = { n: '\n', t: '\t', r: '\r' }
const unescape = (value: string) => value.includes('\\') ? value.replace(/\\(.)/g, (_, char: string) => escapes[char] ?? char) : value

/** The top-left `rows` by `cols` cells of a sheet's cell map. */
export function gridOf(cells: Record<string, string | undefined> | null | undefined, rows = 7, cols = 4): string[][] {
  const grid = Array.from({ length: rows }, () => Array<string>(cols).fill(''))
  for (const [ref, value] of Object.entries(cells ?? {})) {
    const cell = parseCell(ref)
    if (cell && value && cell.row < rows && cell.col < cols) grid[cell.row][cell.col] = value
  }
  return grid
}

/** Reads the active sheet of a stored workbook body. Never throws: an unreadable body gives an empty grid. */
export function previewOf(body: string, rows = 7, cols = 4): SheetPreview {
  let meta: { active?: number; sheets?: { name?: string; rtl?: boolean }[] } = {}
  let text = body
  if (body.startsWith(storedPrefix)) {
    const end = body.indexOf('\n')
    const header = (end < 0 ? body : body.slice(0, end)).slice(storedPrefix.length).replace(/\r$/, '').replace(/ -->$/, '')
    text = end < 0 ? '' : body.slice(end + 1)
    try { meta = JSON.parse(header) ?? {} } catch { meta = {} }
  }
  const blocks: { name: string; cells: Record<string, string> }[] = []
  for (const raw of text.split('\n')) {
    const line = raw.replace(/\r$/, '')
    if (line.startsWith('## ')) { blocks.push({ name: line.slice(3).trim(), cells: {} }); continue }
    const tab = line.indexOf('\t')
    if (tab < 1 || !parseCell(line.slice(0, tab))) continue
    if (!blocks.length) blocks.push({ name: '', cells: {} })
    blocks[blocks.length - 1].cells[line.slice(0, tab)] = unescape(line.slice(tab + 1))
  }
  const listed = Array.isArray(meta.sheets) ? meta.sheets : []
  const active = Math.min(Math.max(0, Number(meta.active) || 0), Math.max(0, blocks.length - 1))
  const block = blocks[active]
  const sheet = listed.find(item => block?.name && item?.name === block.name) ?? listed[active]
  return { rtl: !!sheet?.rtl, sheets: Math.max(1, blocks.length, listed.length), rows: gridOf(block?.cells, rows, cols) }
}
