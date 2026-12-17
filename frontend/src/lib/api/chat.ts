import { Events } from '@wailsio/runtime'
import * as chat from '../../../bindings/edzet/internal/desktop/chatservice'
import type { Subagent } from '../../../bindings/edzet/internal/chat/models'

/** Stored chat threads, their messages and their sub-agent tasks. */
export { chat }
export { Relation } from '../../../bindings/edzet/internal/chat/models'
export type {
  AttachmentRef, CreateThreadRequest, DeleteResult, ImportResult, ImportedChat, LegacyConversation, LegacyMessage,
  ListThreadsRequest, Message, MessagePage, Subagent, Thread, ThreadPage, ThreadSettings,
} from '../../../bindings/edzet/internal/chat/models'

export type ChatOperation = 'created' | 'updated' | 'deleted' | 'messages' | 'wake' | 'remote'

/** The `chat:changed` payload. `runId` names the run of a `messages`, `remote` or `wake` change. */
export interface ChatChanged {
  threadId: string
  projectId: string
  documentId: string
  relation: string
  operation: ChatOperation
  runId?: string
  updatedAt: string
}

/** The `chat:subagent` payload, sent on every task transition. */
export type SubagentChanged = Subagent & { updatedAt: string }

export function onChatChanged(listener: (event: ChatChanged) => void) {
  return Events.On('chat:changed', event => { if (event?.data && !event.sender) listener(event.data as ChatChanged) })
}

export function onChatSubagent(listener: (event: SubagentChanged) => void) {
  return Events.On('chat:subagent', event => { if (event?.data) listener(event.data as SubagentChanged) })
}
