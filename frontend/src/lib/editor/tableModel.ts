// The source of one pipe table, plain GFM or wrapped in :::table, as a grid.
import { patchAttrList } from './attrEdit'

export interface TableModel {
  /** The :::table attribute list, '' when empty, or null for a plain GFM table. */
  attrs: string | null
  rows: string[][]
  align: string[]
}

const delimiter = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/

function cells(line: string): string[] {
  const parts = line.trim().split(/(?<!\\)\|/)
  if (parts[0]?.trim() === '') parts.shift()
  if (parts.at(-1)?.trim() === '') parts.pop()
  return parts.map(part => part.trim())
}

/** null when the source is not a single pipe table (for example block cells). */
export function parseTable(source: string): TableModel | null {
  let lines = source.replace(/\n+$/, '').split('\n')
  let attrs: string | null = null
  const open = /^ {0,3}:{3,}[ \t]*table[ \t]*(\{.*\})?[ \t]*$/.exec(lines[0] ?? '')
  if (open) {
    if (!/^ {0,3}:{3,}[ \t]*$/.test(lines.at(-1) ?? '')) return null
    attrs = open[1] ?? ''
    lines = lines.slice(1, -1).filter(line => line.trim())
  }
  if (lines.length < 2 || !delimiter.test(lines[1]!) || lines.some(line => !line.includes('|'))) return null
  const header = cells(lines[0]!)
  const align = cells(lines[1]!)
  const rows = [header, ...lines.slice(2).map(cells)].map(row => header.map((_, i) => row[i] ?? ''))
  return { attrs, rows, align: header.map((_, i) => align[i] ?? '---') }
}

export function serializeTable(model: TableModel): string {
  const row = (values: string[]) => '| ' + values.join(' | ') + ' |'
  const [head, ...body] = model.rows
  const text = [row(head!), row(model.align), ...body.map(row)].join('\n')
  return model.attrs === null ? text : ':::table' + model.attrs + '\n' + text + '\n:::'
}

const copy = (model: TableModel): TableModel => ({ attrs: model.attrs, align: [...model.align], rows: model.rows.map(row => [...row]) })

export function setCell(model: TableModel, r: number, c: number, value: string): TableModel {
  const next = copy(model)
  next.rows[r]![c] = value.replace(/\n/g, '{br}').replace(/(?<!\\)\|/g, '\\|')
  return next
}

/** Merge marks only work inside :::table, so merging wraps a plain table. */
export function merge(model: TableModel, r: number, c: number, mark: '<' | '^'): TableModel {
  if ((mark === '<' && c === 0) || (mark === '^' && r === 0)) return model
  const next = copy(model)
  next.attrs ??= ''
  next.rows[r]![c] = mark
  return next
}

export const split = (model: TableModel, r: number, c: number) => setCell(model, r, c, '')

export function addRow(model: TableModel, after = model.rows.length - 1): TableModel {
  const next = copy(model)
  next.rows.splice(after + 1, 0, model.align.map(() => ''))
  return next
}

export function removeRow(model: TableModel, r: number): TableModel {
  if (r === 0 || model.rows.length <= 1) return model
  const next = copy(model)
  next.rows.splice(r, 1)
  return next
}

export function addColumn(model: TableModel, after: number): TableModel {
  const next = copy(model)
  next.align.splice(after + 1, 0, '---')
  for (const row of next.rows) row.splice(after + 1, 0, '')
  if (next.attrs) next.attrs = patchAttrList(next.attrs, { widths: null })
  return next
}

export function removeColumn(model: TableModel, c: number): TableModel {
  if (model.align.length <= 1) return model
  const next = copy(model)
  next.align.splice(c, 1)
  for (const row of next.rows) row.splice(c, 1)
  if (next.attrs) next.attrs = patchAttrList(next.attrs, { widths: null })
  return next
}

export function widths(model: TableModel): number[] {
  const found = /widths="([^"]*)"/.exec(model.attrs ?? '')?.[1]?.split(',').map(part => parseFloat(part))
  return found?.length === model.align.length && found.every(n => n > 0) ? found
    : model.align.map(() => Math.round(1000 / model.align.length) / 10)
}

export function setWidth(model: TableModel, c: number, percent: number): TableModel {
  if (!Number.isFinite(percent) || c < 0 || c >= model.align.length) return model
  const next = copy(model)
  const values = widths(model)
  values[c] = Math.min(95, Math.max(5, percent))
  next.attrs = patchAttrList(next.attrs ?? '', { widths: values.map(n => n + '%').join(',') })
  return next
}
