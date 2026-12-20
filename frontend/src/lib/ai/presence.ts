// Pure helpers that turn live Edzet MCP tool activity into the paragraphs an
// AI run is reading or writing. The reactive layer lives in
// stores/presence.svelte.ts; these functions stay free of Svelte so tests can
// run them headlessly.

import { defaultLayout } from '../docmodel/layout'
import { parse } from '../docmodel/parse'
import type { Block } from '../docmodel/types'

export type PresenceMode = 'read' | 'write'

export type ItemKind = 'presentation' | 'spreadsheet' | 'canvas' | 'design' | 'document'

/** The slide, sheet, or canvas object a presentation, spreadsheet, or canvas tool works on. */
export interface ItemRef {
  /** A slide by its ID. */
  slideId?: string
  /** A 1-based slide number, or the 1-based position of an added slide. */
  number?: number
  /** A sheet by its name. */
  sheet?: string
  /** The zero-based tab position of an added sheet. */
  position?: number
  /** An A1 range, without its sheet prefix. */
  range?: string
  /** A spreadsheet chart by its ID. */
  chartId?: string
  /** A canvas object by its ID. */
  objectId?: string
  layerId?: string
  /** A canvas frame by its ID. */
  frameId?: string
  /** The call adds a slide or sheet: without a position it lands last. */
  added?: boolean
}

export interface CallTarget {
  mode: PresenceMode
  /** Documents the call names, with the new Markdown body when it sends one. */
  documents: { id: string; body?: string }[]
  /** A search_documents query, matched against the open document's blocks. */
  query?: string
  /**
   * The block ranges a block edit names, as [first, last] refs from
   * edzet_get_document_blocks. Resolve them with refBlocks.
   */
  refs?: [string, string][]
  blockIndex?: number
  /** The kind of item a presentation or spreadsheet tool works on. */
  kind?: Exclude<ItemKind, 'document'>
  /** The slide or sheet it touches; absent for whole-deck or whole-workbook calls. */
  item?: ItemRef
  /** A new item the call creates, with its title when the call names one. */
  created?: { kind: ItemKind; title?: string }
}

const writeTool = /^edzet_(update|edit|mask_layer|refine_mask_edge|design_edit_image_layer|resize_design|create|delete|restore|import|apply|duplicate|move|reorder|batch|toggle|enable|disable|reload|call_plugin|set_slide|add_slide|set_presentation_sections|write_range|add_sheet|rename_sheet|set_sheet_rtl|set_document_meta|convert_to_merge_fields|configure_merge|browser_clip_to_canvas)/
const presentationTool = /^edzet_(get_presentation|check_presentation|render_slide|get_slide|set_slide|set_slide_notes|add_slide|delete_slide|reorder_slides|update_presentation_theme|set_presentation_sections|export_presentation)$/
const spreadsheetTool = /^edzet_(list_sheets|read_range|write_range|add_sheet|rename_sheet|delete_sheet|set_sheet_rtl|export_spreadsheet|list_charts|get_chart|run_analysis|get_analysis|profile_range|preview_chart|apply_chart_changes|export_chart)$/
const canvasTool = /^edzet_(get_canvas|edit_canvas|browser_clip_to_canvas)$/
const createTools: Record<string, ItemKind> = {
  edzet_create_presentation: 'presentation',
  edzet_create_spreadsheet: 'spreadsheet',
  edzet_import_spreadsheet: 'spreadsheet',
  edzet_create_canvas: 'canvas',
  edzet_create_document: 'document',
  edzet_apply_template: 'document',
  edzet_import_document: 'document',
  edzet_duplicate_document: 'document',
}
/** Reads or writes: any tool that can change the workspace counts as a write. */
export function callMode(toolName: string): PresenceMode {
  return writeTool.test(toolName) ? 'write' : 'read'
}

type Json = Record<string, unknown>
const record = (value: unknown): Json | undefined =>
  value && typeof value === 'object' && !Array.isArray(value) ? value as Json : undefined
const text = (value: unknown) => typeof value === 'string' && value.trim() ? value : undefined

function documentOf(value: Json | undefined, fallbackId?: string) {
  const id = text(value?.id) ?? text(value?.documentId) ?? fallbackId
  if (!id) return undefined
  const body = typeof value?.body === 'string' ? value.body : undefined
  return { id, ...(body !== undefined && { body }) }
}

/**
 * Describes one MCP call from its exact tool name and its redacted, formatted
 * arguments. Arguments over the display limit arrive as a notice, so the call
 * then names no document and the caller falls back to the whole page.
 */
export function callTarget(toolName: string, args: string): CallTarget {
  const mode = callMode(toolName)
  let parsed: Json | undefined
  try { parsed = record(JSON.parse(args || '{}')) } catch { parsed = undefined }
  const documents: CallTarget['documents'] = []
  const add = (item: { id: string; body?: string } | undefined) => {
    if (!item) return
    const known = documents.find(entry => entry.id === item.id)
    if (!known) documents.push(item)
    else if (item.body !== undefined) known.body = item.body
  }
  if (/^edzet_((create|get|edit|resize|lint|preview|export)_design|detect_mask_targets|mask_layer|refine_mask_edge|design_edit_image_layer)$/.test(toolName)) {
    if (parsed?.background) return { mode, documents }
    const op = Array.isArray(parsed?.operations) ? record(parsed.operations[0]) : undefined
    const layerId = text(parsed?.layerId) ?? text(op?.id) ?? text(record(op?.layer)?.id)
      ?? (Array.isArray(op?.ids) ? text(op.ids[0]) : undefined)
      ?? (Array.isArray(parsed?.layers) ? text(record(parsed.layers.at(-1))?.id) : undefined)
    const id = text(parsed?.documentId) ?? text(parsed?.id)
    if (id) documents.push({ id })
    return { mode, documents, kind: 'design', ...(layerId && { item: { layerId } }),
      ...(toolName === 'edzet_create_design' && { created: { kind: 'design' as const } }) }
  }
  const created = createTools[toolName]
  if (created) {
    const title = toolName.startsWith('edzet_import_') ? text(parsed?.filename)?.replace(/\.[^.]+$/, '') : text(parsed?.title)
    if (created === 'document' && toolName === 'edzet_duplicate_document') add(documentOf(parsed))
    return { mode, documents, created: { kind: created, ...(title && { title }) } }
  }
  if (presentationTool.test(toolName) || spreadsheetTool.test(toolName) || canvasTool.test(toolName)) {
    const kind = presentationTool.test(toolName) ? 'presentation' : spreadsheetTool.test(toolName) ? 'spreadsheet' : 'canvas'
    const id = text(parsed?.id) ?? text(parsed?.documentId)
    if (id) documents.push({ id })
    const item = kind === 'presentation' ? slideRef(toolName, parsed)
      : kind === 'spreadsheet' ? sheetRef(toolName, parsed)
      : canvasRef(parsed)
    return { mode, documents, kind, ...(item && { item }) }
  }
  if (parsed) {
    if (Array.isArray(parsed.commands)) {
      // edzet_batch: each command names its document in target or document.
      for (const command of parsed.commands.map(record)) {
        const target = record(command?.target)
        const document = record(command?.document)
        const id = text(target?.id) ?? text(document?.id) ?? text(record(command?.layoutPatch)?.id)
          ?? text(record(command?.snapshot)?.id) ?? text(record(command?.restore)?.id)
          ?? text(record(command?.documentMove)?.id)
        add(documentOf(document, id) ?? (id ? { id } : undefined))
      }
    } else if (/_document($|_design$|_report$)|_document_(layout|blocks)$|_snapshot$|_revision|^edzet_export_document$/.test(toolName)
      || text(parsed.documentId)) {
      add(documentOf(parsed))
    }
  }
  const query = toolName === 'edzet_search_documents' ? text(parsed?.query)?.trim() : undefined
  const refs = toolName === 'edzet_edit_document_blocks' ? operationRefs(parsed?.operations) : []
  const blockIndex = toolName === 'edzet_get_document_blocks' && Number.isInteger(parsed?.from) && Number(parsed?.from) >= 0 ? Number(parsed?.from) : undefined
  return { mode, documents, ...(blockIndex !== undefined && { blockIndex }), ...(query && { query }), ...(refs.length && { refs }) }
}

/** The blocks each operation of edzet_edit_document_blocks names. */
function operationRefs(operations: unknown): [string, string][] {
  if (!Array.isArray(operations)) return []
  return operations.map(record).flatMap((operation): [string, string][] => {
    const first = text(operation?.ref) ?? text(operation?.from)
    return first ? [[first, text(operation?.to) ?? first]] : []
  })
}

// Match the order returned by get_document_blocks, including nested lists.
// Offsets distinguish repeated paragraphs with identical visible text.
function indexedBlocks(body: string) {
  const found = new Map<string, Block>()
  const walk = (blocks: Block[] | undefined) => {
    for (const block of blocks ?? []) {
      found.set(block.ref, block)
      walk(block.children)
    }
  }
  const document = parse(body, { ...defaultLayout(), dialect: 2 })
  walk(document.blocks)
  for (const note of Object.values(document.footnotes ?? {})) walk(note.blocks)
  return found
}

export function blockOffset(body: string, request: { refs?: [string, string][]; index?: number }) {
  const blocks = indexedBlocks(body)
  const ref = request.refs?.[0]?.[0]
  return (ref ? blocks.get(ref) : [...blocks.values()][request.index ?? 0])?.start
}

/**
 * The view blocks (as blockKey texts) that the named refs cover in a document
 * body. view is the body as the page splits it, in order. A ref is
 * "b<ordinal>:<hash>"; one that no longer matches, because the document
 * changed, covers nothing, so the caller falls back to the whole page.
 */
export function refBlocks(body: string, view: readonly string[], refs: readonly [string, string][]): string[] {
  if (!refs.length) return []
  const found = indexedBlocks(body)
  const unix = (value: string) => value.replace(/\r\n?/g, '\n')
  const source = unix(body)
  const ranges = refs.flatMap(([first, last]) => {
    const from = found.get(first)
    const to = found.get(last)
    return from && to ? [[unix(body.slice(0, from.start)).length, unix(body.slice(0, to.end)).length]] : []
  })
  const covered = new Set<string>()
  let offset = 0
  for (const raw of view) {
    const start = source.indexOf(raw, offset)
    if (start < 0) continue
    offset = start + raw.length
    const key = blockKey(raw)
    if (key && ranges.some(([from, to]) => start < to && offset > from)) covered.add(key)
  }
  return [...covered]
}

const positive = (value: unknown) => typeof value === 'number' && Number.isInteger(value) && value > 0 ? value : undefined

function slideRef(toolName: string, args: Json | undefined): ItemRef | undefined {
  if (toolName === 'edzet_add_slide') {
    const number = positive(args?.position)
    return { added: true, ...(number && { number }) }
  }
  if (!/_slide(_notes)?$/.test(toolName)) return undefined
  const slideId = text(args?.slideId)
  const number = positive(args?.number)
  if (!slideId && !number) return undefined
  return { ...(slideId && { slideId }), ...(!slideId && number && { number }) }
}

/** Splits a sheet prefix such as 'Sheet 2'!B:B or Data!A1 from an A1 range. */
export function splitRange(ref: string): { sheet?: string; range: string } {
  const value = ref.trim()
  const quoted = /^'((?:[^']|'')+)'!(.*)$/.exec(value)
  if (quoted) return { sheet: quoted[1].replace(/''/g, "'"), range: quoted[2] }
  const bang = value.lastIndexOf('!')
  if (bang > 0) return { sheet: value.slice(0, bang), range: value.slice(bang + 1) }
  return { range: value }
}

function sheetRef(toolName: string, args: Json | undefined): ItemRef | undefined {
  if (toolName === 'edzet_add_sheet') {
    const name = text(args?.name) ?? text(args?.sheet)
    const position = typeof args?.position === 'number' && Number.isInteger(args.position) && args.position >= 0 ? args.position : undefined
    return { added: true, ...(name && { sheet: name }), ...(position !== undefined && { position }) }
  }
  // A renamed sheet is found by its new name once the workbook reloads.
  if (toolName === 'edzet_rename_sheet') {
    const sheet = text(args?.name) ?? text(args?.sheet)
    return sheet ? { sheet } : undefined
  }
  // Desktop follow events carry bounded coordinates. The chat activity
  // stream can also carry the original batch of changes.
  const change = Array.isArray(args?.changes) ? record(args.changes[0]) : undefined
  const chartId = text(args?.chartId) ?? text(change?.chartId)
  const analysis = Array.isArray(args?.analyses) ? record(args.analyses[0]) : undefined
  const source = text(args?.range) ?? text(change?.range) ?? text(record(args?.spec ?? analysis?.spec)?.range)
  const split = source ? splitRange(source) : undefined
  const sheet = text(args?.sheet) ?? split?.sheet
  // The grid selects one rectangle. Never highlight intervening, unbound columns.
  const sourceSheet = text(args?.sourceSheet) ?? text(change?.sourceSheet)
  const external = sourceSheet && sourceSheet.toLowerCase() !== sheet?.toLowerCase()
  const range = external ? undefined : split?.range.split(',', 1)[0].trim() || undefined
  if (!sheet && !range && !chartId) return undefined
  return { ...(sheet && { sheet }), ...(range && { range }), ...(chartId && { chartId }) }
}

function canvasRef(args: Json | undefined): ItemRef | undefined {
  const objectId = text(args?.objectId)
  const frameId = text(args?.frameId)
  if (!objectId && !frameId) return undefined
  return { ...(objectId && { objectId }), ...(frameId && { frameId }) }
}

/** The kind of a listed document as the follow logic sees it. */
export function itemKind(kind: string | undefined): ItemKind {
  return kind === 'presentation' || kind === 'spreadsheet' || kind === 'canvas' || kind === 'design' ? kind : 'document'
}

/** Compares blocks by their visible text, ignoring surrounding whitespace. */
export function blockKey(raw: string): string {
  return raw.replace(/\r\n?/g, '\n').trim()
}

/**
 * The blocks a write changes: those only in the old body (being replaced)
 * and those only in the new one (just written), so the glow lands on the
 * paragraph before and after the document reloads.
 */
export function changedBlocks(before: readonly string[], after: readonly string[]): string[] {
  const count = (list: readonly string[]) => {
    const map = new Map<string, number>()
    for (const item of list) {
      const key = blockKey(item)
      if (key) map.set(key, (map.get(key) ?? 0) + 1)
    }
    return map
  }
  const old = count(before)
  const next = count(after)
  const changed = new Set<string>()
  for (const [key, n] of old) if ((next.get(key) ?? 0) < n) changed.add(key)
  for (const [key, n] of next) if ((old.get(key) ?? 0) < n) changed.add(key)
  return [...changed]
}

/** Blocks whose text contains every word of a search query, ignoring case. */
export function matchingBlocks(blocks: readonly string[], query: string): string[] {
  const terms = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (!terms.length) return []
  return blocks.map(blockKey).filter(key => {
    const haystack = key.toLowerCase()
    return key && terms.every(term => haystack.includes(term))
  })
}

/** How long a call's glow stays visible, so even an instant call is seen. */
export const MIN_VISIBLE_MS = 1400
/** How long a finished call keeps glowing after its Done or Failed event. */
export const AFTERGLOW_MS = 900
