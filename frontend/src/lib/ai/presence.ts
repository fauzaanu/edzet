// Pure helpers that turn live Edzet MCP tool activity into the paragraphs an
// AI run is reading or writing. The reactive layer lives in
// stores/presence.svelte.ts; these functions stay free of Svelte so tests can
// run them headlessly.

export type PresenceMode = 'read' | 'write'

export interface CallTarget {
  mode: PresenceMode
  /** Documents the call names, with the new Markdown body when it sends one. */
  documents: { id: string; body?: string }[]
  /** A search_documents query, matched against the open document's blocks. */
  query?: string
}

const writeTool = /^edzet_(update|create|delete|restore|import|apply|duplicate|move|reorder|batch|toggle|enable|disable|reload|call_plugin)/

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
  if (parsed) {
    if (Array.isArray(parsed.commands)) {
      // edzet_batch: each command names its document in target or document.
      for (const command of parsed.commands.map(record)) {
        const target = record(command?.target)
        const document = record(command?.document)
        const id = text(target?.id) ?? text(document?.id)
          ?? text(record(command?.snapshot)?.id) ?? text(record(command?.restore)?.id)
          ?? text(record(command?.documentMove)?.id)
        add(documentOf(document, id) ?? (id ? { id } : undefined))
      }
    } else if (/_document($|_design$)|_snapshot$|_revision|^edzet_export_document$/.test(toolName)
      || text(parsed.documentId)) {
      add(documentOf(parsed))
    }
  }
  const query = toolName === 'edzet_search_documents' ? text(parsed?.query)?.trim() : undefined
  return { mode, documents, ...(query && { query }) }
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
