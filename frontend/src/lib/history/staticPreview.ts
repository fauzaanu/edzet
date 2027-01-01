// Pure static snapshot preview builders for non-Docs kinds when SnapshotPreview
// renders an in-memory DocumentSnapshot (such as Conflict review) without a
// revision ID on the server.
import type { CanvasPreview, DesignPreview, SheetPreviewItem, WorkbookPreview } from '../api/workspace'
import { parseCanvasBody } from '../canvas/codec'
import type { CanvasObject } from '../canvas/types'
import { parseCell } from '../spreadsheets/refs'

const MAX_PREVIEW_SAMPLES = 12
const MAX_STATIC_ROWS = 80
const MAX_STATIC_COLS = 26

function canvasObjectSummary(obj: CanvasObject): string {
  const firstLine = (value: string | undefined) => {
    const line = (value ?? '').trim().split(/\r?\n/, 1)[0]?.trim() ?? ''
    return line.length > 80 ? line.slice(0, 79) + '…' : line
  }
  switch (obj.type) {
    case 'note':
    case 'text':
      return firstLine(obj.text)
    case 'shape':
    case 'connector':
      return firstLine(obj.label)
    case 'frame':
      return firstLine(obj.title)
    case 'card':
      return firstLine(obj.title || obj.description || obj.url)
    default:
      return ''
  }
}

/** Builds a bounded CanvasPreview from a raw canvas Markdown body. */
export function buildStaticCanvasPreview(body: string | undefined): CanvasPreview {
  const parsed = parseCanvasBody(body ?? '')
  const countsByType: Record<string, number> = {}
  const samples: string[] = []
  for (const obj of parsed.scene?.objects ?? []) {
    countsByType[obj.type] = (countsByType[obj.type] ?? 0) + 1
    if (samples.length < MAX_PREVIEW_SAMPLES) {
      const label = canvasObjectSummary(obj)
      if (label) samples.push(label)
    }
  }
  return {
    schemaVersion: parsed.scene?.version ?? 0,
    objectCount: parsed.scene?.objects.length ?? 0,
    countsByType,
    readOnly: parsed.readOnly || undefined,
    readOnlyReason: parsed.readOnlyReason || undefined,
    corrupt: parsed.corrupt || undefined,
    samples,
  }
}

const STORED_WORKBOOK_PREFIX = '<!-- edzet:workbook '
const WORKBOOK_ESCAPES: Record<string, string> = { n: '\n', t: '\t', r: '\r' }
const unescapeWorkbookValue = (value: string) =>
  value.includes('\\') ? value.replace(/\\(.)/g, (_, char: string) => WORKBOOK_ESCAPES[char] ?? char) : value

/** Builds a bounded WorkbookPreview from a stored spreadsheet body. */
export function buildStaticWorkbookPreview(
  body: string | undefined,
  maxRows = MAX_STATIC_ROWS,
  maxCols = MAX_STATIC_COLS,
): WorkbookPreview {
  const rawBody = body ?? ''
  if (!rawBody.trim()) return { sheetCount: 0, sheets: [] }

  let meta: { sheets?: Array<{ name?: string; rtl?: boolean }> } = {}
  let text = rawBody
  if (rawBody.startsWith(STORED_WORKBOOK_PREFIX)) {
    const end = rawBody.indexOf('\n')
    const header = (end < 0 ? rawBody : rawBody.slice(0, end))
      .slice(STORED_WORKBOOK_PREFIX.length)
      .replace(/\r$/, '')
      .replace(/ -->$/, '')
    text = end < 0 ? '' : rawBody.slice(end + 1)
    try { meta = JSON.parse(header) ?? {} } catch { meta = {} }
  }

  const blocks: Array<{ name: string; cells: Array<{ row: number; col: number; value: string }> }> = []
  for (const rawLine of text.split('\n')) {
    const line = rawLine.replace(/\r$/, '')
    if (line.startsWith('## ')) {
      blocks.push({ name: line.slice(3).trim(), cells: [] })
      continue
    }
    const tab = line.indexOf('\t')
    if (tab < 1) continue
    const pos = parseCell(line.slice(0, tab))
    if (!pos) continue
    if (!blocks.length) blocks.push({ name: 'Sheet1', cells: [] })
    blocks[blocks.length - 1]!.cells.push({
      row: pos.row,
      col: pos.col,
      value: unescapeWorkbookValue(line.slice(tab + 1)),
    })
  }

  const listed = Array.isArray(meta.sheets) ? meta.sheets : []
  const count = Math.max(blocks.length, listed.length)
  if (count === 0) return { sheetCount: 0, sheets: [] }

  const sheets: SheetPreviewItem[] = []
  for (let i = 0; i < count; i++) {
    const block = blocks[i]
    const metaSheet = (block?.name ? listed.find(item => item?.name === block.name) : undefined) ?? listed[i]
    const name = block?.name || metaSheet?.name || `Sheet${i + 1}`
    let rowCount = 0
    let colCount = 0
    for (const cell of block?.cells ?? []) {
      if (cell.row + 1 > rowCount) rowCount = cell.row + 1
      if (cell.col + 1 > colCount) colCount = cell.col + 1
    }
    const cappedRows = Math.min(rowCount, maxRows)
    const cappedCols = Math.min(colCount, maxCols)
    const previewRows = Array.from({ length: cappedRows }, () => Array<string>(cappedCols).fill(''))
    for (const cell of block?.cells ?? []) {
      if (cell.row < cappedRows && cell.col < cappedCols) {
        previewRows[cell.row]![cell.col] = cell.value
      }
    }
    sheets.push({
      name,
      rtl: !!metaSheet?.rtl,
      rowCount,
      colCount,
      previewRows,
      truncated: rowCount > maxRows || colCount > maxCols,
    })
  }

  return { sheetCount: sheets.length, sheets }
}

const DESIGN_FENCE_RE = /```edzet-design[ \t]*\r?\n([\s\S]*?)\r?\n```/

/** Builds a bounded DesignPreview from a stored design Markdown body. */
export function buildStaticDesignPreview(body: string | undefined): DesignPreview {
  const rawBody = (body ?? '').trim()
  if (!rawBody) return { width: 0, height: 0, layerCount: 0, text: '', corrupt: false }
  const match = DESIGN_FENCE_RE.exec(rawBody)
  const jsonText = match ? match[1]!.trim() : rawBody
  try {
    const parsed = JSON.parse(jsonText) as {
      artboard?: { width?: number; height?: number; caption?: string; altText?: string }
      layers?: Array<{ kind?: string; content?: string }>
    }
    if (!parsed || typeof parsed !== 'object') {
      return { width: 0, height: 0, layerCount: 0, text: '', corrupt: true }
    }
    const layers = Array.isArray(parsed.layers) ? parsed.layers : []
    const textParts: string[] = []
    for (const layer of layers) {
      if (layer?.kind === 'text' && typeof layer.content === 'string' && layer.content.trim()) {
        textParts.push(layer.content.trim())
      }
    }
    if (typeof parsed.artboard?.caption === 'string' && parsed.artboard.caption.trim()) {
      textParts.push(parsed.artboard.caption.trim())
    }
    if (typeof parsed.artboard?.altText === 'string' && parsed.artboard.altText.trim()) {
      textParts.push(parsed.artboard.altText.trim())
    }
    const text = Array.from(textParts.join('\n')).slice(0, 600).join('')
    return {
      width: Number(parsed.artboard?.width) || 0,
      height: Number(parsed.artboard?.height) || 0,
      layerCount: layers.length,
      text,
      corrupt: false,
    }
  } catch {
    return { width: 0, height: 0, layerCount: 0, text: '', corrupt: true }
  }
}
