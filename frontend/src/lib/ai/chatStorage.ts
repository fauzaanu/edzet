import type { Scope } from '../api/ai'

export const harnesses = [
  { id: 'codex', label: 'Codex', executable: 'codex' },
  { id: 'claude', label: 'Claude Code', executable: 'claude' },
  { id: 'antigravity', label: 'Antigravity', executable: 'agy' },
] as const

export type HarnessId = typeof harnesses[number]['id']
export type Message = { role: 'user' | 'assistant'; text: string; runId?: string }
export type Conversation = { messages: Message[]; sessions: Partial<Record<HarnessId, string>> }
export type ChatData = { version: 1; scopes: Record<string, Conversation>; models: Partial<Record<HarnessId, string>> }

const key = 'dives.chat.v1'
const limit = 50
const sessionPattern = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$/
const modelPattern = /^(?:[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}(?:\[1m\])?)?$/

export const scopeKey = ({ projectId, documentId }: Scope) => projectId + ':' + documentId
export const emptyConversation = (): Conversation => ({ messages: [], sessions: {} })
export const recentMessages = (messages: Message[]) => messages.slice(-limit)

function object(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === 'object' ? value as Record<string, unknown> : {}
}

function choices(value: unknown, pattern: RegExp) {
  const fields = object(value)
  const clean: Partial<Record<HarnessId, string>> = {}
  for (const { id } of harnesses) {
    const choice = fields[id]
    if (typeof choice === 'string' && pattern.test(choice)) clean[id] = choice
  }
  return clean
}

export function readChat(): ChatData {
  const data: ChatData = { version: 1, scopes: {}, models: {} }
  try {
    const saved = object(JSON.parse(localStorage.getItem(key) ?? 'null'))
    if (saved.version !== 1) return data
    data.models = choices(saved.models, modelPattern)
    for (const [id, value] of Object.entries(object(saved.scopes))) {
      if (!/^[\w-]+:[\w-]*$/.test(id)) continue
      const record = object(value)
      const messages: Message[] = []
      if (Array.isArray(record.messages)) {
        for (const item of record.messages.slice(-limit)) {
          const { role, text } = object(item)
          if ((role === 'assistant' || role === 'user') && typeof text === 'string') messages.push({ role, text })
        }
      }
      data.scopes[id] = { messages, sessions: choices(record.sessions, sessionPattern) }
    }
  } catch {
    // Keep the conversation usable when storage is disabled or unreadable.
  }
  return data
}

export function writeChat(data: ChatData) {
  try {
    localStorage.setItem(key, JSON.stringify(data))
  } catch {
    // The in-memory conversation remains available when storage is full or disabled.
  }
}
