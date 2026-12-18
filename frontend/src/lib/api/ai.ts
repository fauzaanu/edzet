import { Events } from '@wailsio/runtime'
import * as ai from '../../../bindings/edzet/internal/desktop/aiservice'
import type { Event } from '../../../bindings/edzet/internal/ai/models'

export { ai }
export type { Event as RunEvent, ChatAttachment, ChatMessage, CreditBalance, Harness, HarnessUsage, Model, QuotaWindow, Scope } from '../../../bindings/edzet/internal/ai/models'
/**
 * A `ChatRequest` with `threadId` runs one turn of a stored chat thread: Edzet
 * saves its messages and provider session, fills an empty `history` or
 * `sessionId` from the thread, and `subagentsEnabled` turns sub-agents on or
 * off for it (null keeps the thread's setting).
 */
export type { ChatRequest, InlineRequest, InlineSelection, InlineTarget } from '../../../bindings/edzet/internal/app/models'
export { onChatChanged, onChatSubagent, type ChatChanged, type ChatOperation, type SubagentChanged } from './chat'

/** The InlineRequest fields a plugin inline action fills in. */
export type CustomInlineFields = Pick<import('../../../bindings/edzet/internal/app/models').InlineRequest,
  'action' | 'customPrompt' | 'customSystemHint' | 'actionLabel'>

export function onRunEvent(listener: (event: Event) => void) {
  return Events.On('ai:run', event => listener(event.data))
}
