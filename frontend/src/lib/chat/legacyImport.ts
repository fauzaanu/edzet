// Pure helpers that turn the chats earlier versions kept in localStorage
// (`edzet.chat.v1.*`) into the payload of ChatService.ImportLegacyChats.
// Nothing here deletes or rewrites a localStorage key. The module imports
// nothing at run time, so tests load it headlessly.

import type { AttachmentRef, LegacyConversation, LegacyMessage } from '../../../bindings/edzet/internal/chat/models'

export const LEGACY_CHAT_PREFIX = 'edzet.chat.v1.'
/** ChatService.ImportLegacyChats takes at most this many transcripts per call. */
export const LEGACY_IMPORT_BATCH = 50
/** Earlier versions kept at most this many messages per chat. */
const LEGACY_MESSAGE_LIMIT = 50

type Json = Record<string, unknown>
const record = (value: unknown): Json | undefined =>
  value && typeof value === 'object' && !Array.isArray(value) ? value as Json : undefined
const harnessKey = (value: string) => /^[A-Za-z0-9._-]{1,120}$/.test(value)

/** The `[projectId, documentId]` scope a legacy storage key names, or null for any other key. */
export function legacyScope(sourceKey: string): { projectId: string; documentId: string } | null {
  if (!sourceKey.startsWith(LEGACY_CHAT_PREFIX)) return null
  try {
    const parsed: unknown = JSON.parse(sourceKey.slice(LEGACY_CHAT_PREFIX.length))
    if (!Array.isArray(parsed) || typeof parsed[0] !== 'string' || !parsed[0]) return null
    return { projectId: parsed[0], documentId: typeof parsed[1] === 'string' ? parsed[1] : '' }
  } catch {
    return null
  }
}

function attachments(value: unknown): AttachmentRef[] {
  if (!Array.isArray(value)) return []
  return value.flatMap(item => {
    const file = record(item)
    if (typeof file?.name !== 'string' || !file.name) return []
    const size = typeof file.size === 'number' && Number.isFinite(file.size) && file.size > 0 ? Math.floor(file.size) : 0
    return [{ name: file.name, kind: typeof file.kind === 'string' ? file.kind : '', size }]
  })
}

function message(value: unknown): LegacyMessage | null {
  const saved = record(value)
  if (!saved || (saved.role !== 'user' && saved.role !== 'assistant')) return null
  const next: LegacyMessage = { role: saved.role, text: typeof saved.text === 'string' ? saved.text : '' }
  if (typeof saved.harness === 'string' && saved.harness) next.harness = saved.harness
  if (typeof saved.model === 'string' && saved.model) next.model = saved.model
  if (typeof saved.error === 'string' && saved.error) next.error = saved.error
  // Epoch milliseconds, as they were saved.
  if (typeof saved.at === 'number' && Number.isFinite(saved.at) && saved.at > 0) next.at = Math.floor(saved.at)
  const files = attachments(saved.files)
  if (files.length) next.files = files
  if (Array.isArray(saved.activity) && saved.activity.length) next.activity = saved.activity
  if (Array.isArray(saved.thoughts) && saved.thoughts.length) next.thoughts = saved.thoughts
  return next
}

/**
 * One localStorage entry as a LegacyConversation, or null when the key or its
 * value is not a saved chat. The rules of the earlier loader are kept:
 *  - an Antigravity session survives only when it was saved over ACP;
 *  - a saved skills list keeps its strings, anything else means every skill;
 *  - any skills mode other than `auto` is `manual`.
 */
export function legacyConversation(sourceKey: string, raw: string | null): LegacyConversation | null {
  const scope = legacyScope(sourceKey)
  if (!scope || !raw) return null
  let saved: Json | undefined
  try { saved = record(JSON.parse(raw)) } catch { return null }
  if (!saved) return null
  const messages = (Array.isArray(saved.messages) ? saved.messages : []).slice(-LEGACY_MESSAGE_LIMIT)
    .map(message).filter((item): item is LegacyMessage => item !== null)
  const antigravityProtocol = typeof saved.antigravityProtocol === 'string' ? saved.antigravityProtocol : ''
  const sessions: Record<string, string> = {}
  for (const [harness, session] of Object.entries(record(saved.sessions) ?? {})) {
    if (!harnessKey(harness) || typeof session !== 'string' || !session) continue
    if (harness === 'antigravity' && antigravityProtocol !== 'acp') continue
    sessions[harness] = session
  }
  return {
    sourceKey, ...scope, messages, sessions, antigravityProtocol,
    skills: Array.isArray(saved.skills) ? saved.skills.filter((name): name is string => typeof name === 'string') : null,
    skillMode: saved.skillMode === 'auto' ? 'auto' : 'manual',
  }
}

/** Every saved chat in a storage area, in key order. Reads only. */
export function collectLegacyChats(storage: Pick<Storage, 'length' | 'key' | 'getItem'>): LegacyConversation[] {
  const keys: string[] = []
  for (let index = 0; index < storage.length; index++) {
    const key = storage.key(index)
    if (key?.startsWith(LEGACY_CHAT_PREFIX)) keys.push(key)
  }
  return keys.sort().flatMap(key => {
    let raw: string | null = null
    try { raw = storage.getItem(key) } catch { /* Skip an unreadable entry. */ }
    return legacyConversation(key, raw) ?? []
  })
}

/** The chats of one project still to import: not handled before and holding at least one message. */
export function pendingLegacyChats(
  chats: readonly LegacyConversation[], projectId: string, handled: ReadonlySet<string>,
): LegacyConversation[] {
  return chats.filter(item => item.projectId === projectId && !handled.has(item.sourceKey) && !!item.messages?.length)
}

/** Splits a list into the batches one import call accepts. */
export function legacyBatches<T>(items: readonly T[], size = LEGACY_IMPORT_BATCH): T[][] {
  const batches: T[][] = []
  for (let start = 0; start < items.length; start += Math.max(1, size)) batches.push(items.slice(start, start + Math.max(1, size)))
  return batches
}

/** Outcomes after which a storage key never needs importing again. */
export function legacyHandled(outcome: string): boolean {
  return outcome === 'imported' || outcome === 'already_imported' || outcome === 'empty'
}
