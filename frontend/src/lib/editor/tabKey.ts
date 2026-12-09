// What Tab and Shift+Tab do inside the active block (RFC 6.3). Pure: it
// returns an edit for the editor to apply, so native undo keeps working.

export interface TextChange {
  /** Replaced range in the block's text. */
  start: number
  end: number
  text: string
  /** Selection afterwards, relative to `start`. */
  from: number
  to: number
}

export type TabAction =
  /** IME composition, or nothing to do for the browser to handle. */
  | { kind: 'ignore' }
  /** The key is taken, with no change. */
  | { kind: 'none' }
  | { kind: 'edit'; change: TextChange }
  | { kind: 'select'; start: number; end: number }
  /** Step the block's `indent` attribute. */
  | { kind: 'indent'; step: 1 | -1 }

export interface TabInput {
  text: string
  start: number
  end: number
  shift: boolean
  composing: boolean
}

const listLine = /^(\s*)(?:[-+*]|\d{1,9}[.)])(?:\s|$)/
const fence = /^ {0,3}(`{3,}|~{3,})/
const delimiter = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/

const lineStart = (text: string, at: number) => text.lastIndexOf('\n', at - 1) + 1
const lineEnd = (text: string, at: number) => { const i = text.indexOf('\n', at); return i < 0 ? text.length : i }

/** Trimmed cell ranges of the pipe-table rows in a block, without the delimiter row. */
export function tableCells(text: string): { start: number; end: number }[][] {
  const rows: { start: number; end: number }[][] = []
  let offset = 0
  for (const line of text.split('\n')) {
    if (line.includes('|') && !delimiter.test(line)) {
      const pipes: number[] = []
      for (let i = 0; i < line.length; i++) {
        if (line[i] === '\\') i++
        else if (line[i] === '|') pipes.push(i)
      }
      const leading = line.slice(0, pipes[0]).trim() === ''
      const trailing = line.slice(pipes.at(-1)! + 1).trim() === ''
      const edges = [...(leading ? [] : [-1]), ...pipes, ...(trailing ? [] : [line.length])]
      rows.push(edges.slice(0, -1).map((edge, i) => {
        let start = edge + 1
        let end = edges[i + 1]!
        if (line[start] === ' ' && start < end) start++
        while (end > start && line[end - 1] === ' ') end--
        return { start: offset + start, end: offset + end }
      }))
    }
    offset += line.length + 1
  }
  return rows
}

const isTable = (text: string) => text.split('\n').some(line => line.includes('|') && line.includes('-') && delimiter.test(line))

function inCode(text: string, at: number) {
  let open = ''
  for (const line of text.slice(0, lineStart(text, at)).split('\n')) {
    const mark = fence.exec(line)?.[1]
    if (!mark) continue
    if (!open) open = mark
    else if (mark[0] === open[0] && mark.length >= open.length) open = ''
  }
  return !!open
}

function tableTab(text: string, at: number, shift: boolean): TabAction {
  const rows = tableCells(text)
  const cells = rows.flat()
  if (!cells.length) return { kind: 'none' }
  let index = cells.findIndex(cell => at <= cell.end)
  if (index < 0) index = cells.length - 1
  const next = index + (shift ? -1 : 1)
  if (next < 0) return { kind: 'none' }
  if (next < cells.length) return { kind: 'select', start: cells[next]!.start, end: cells[next]!.end }
  const columns = rows[0]!.length
  const lastCell = cells.at(-1)!
  let end = lineEnd(text, lastCell.end)
  const row = '\n|' + '  |'.repeat(columns)
  return { kind: 'edit', change: { start: end, end, text: row, from: 3, to: 3 } }
}

/** Nests or un-nests every list line the selection touches. */
function listTab(text: string, start: number, end: number, shift: boolean): TabAction {
  const from = lineStart(text, start)
  const to = lineEnd(text, end)
  const lines = text.slice(from, to).split('\n')
  let first = 0
  let total = 0
  const next = lines.map((line, i) => {
    const marker = /^\s*(\d{1,9}[.)]|[-+*])\s+/.exec(line)?.[1]
    const width = marker ? marker.length + 1 : 2
    const changed = shift ? line.replace(new RegExp('^(?: {1,' + width + '}|\\t)'), '') : ' '.repeat(width) + line
    if (i === 0) first = changed.length - line.length
    total += changed.length - line.length
    return changed
  })
  if (!total) return { kind: 'none' }
  const anchor = Math.max(0, start - from + first)
  return { kind: 'edit', change: { start: from, end: to, text: next.join('\n'), from: anchor, to: Math.max(anchor, end - from + total) } }
}

export function tabKey({ text, start, end, shift, composing }: TabInput): TabAction {
  if (composing) return { kind: 'ignore' }
  const at = lineStart(text, start)
  const line = text.slice(at, lineEnd(text, start))
  const code = fence.test(text) || inCode(text, start)
  if (!code && listLine.test(text) && (listLine.test(line) || /^\s+/.test(line))) return listTab(text, start, end, shift)
  if (!code && isTable(text)) return tableTab(text, start, shift)
  if (code) {
    if (!shift) return { kind: 'edit', change: { start, end, text: '\t', from: 1, to: 1 } }
    const lead = /^(\t| {1,4})/.exec(line)?.[0].length ?? 0
    if (!lead) return { kind: 'none' }
    const caret = Math.max(0, start - at - lead)
    return { kind: 'edit', change: { start: at, end: at + lead, text: '', from: caret, to: caret } }
  }
  if (text.slice(start, end).includes('\n')) return { kind: 'indent', step: shift ? -1 : 1 }
  if (!shift) return { kind: 'edit', change: { start, end, text: '\t', from: 1, to: 1 } }
  if (start > 0 && text[start - 1] === '\t') return { kind: 'edit', change: { start: start - 1, end: start, text: '', from: 0, to: 0 } }
  return start === at ? { kind: 'indent', step: -1 } : { kind: 'none' }
}
