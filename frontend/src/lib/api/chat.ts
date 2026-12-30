import { Call, Events } from '../core/runtime'
import * as rawChat from '../../../bindings/edzet/internal/desktop/chatservice'
import type {
  CreateThreadRequest as RawCreateThreadRequest,
  ListThreadsRequest as RawListThreadsRequest,
  Message, Subagent, Thread, ThreadPage,
} from '../../../bindings/edzet/internal/chat/models'

export interface EditableMessage {
  id?: string
  role: 'user' | 'assistant'
  text: string
}

export interface CreateThreadRequest extends RawCreateThreadRequest {
  unlinked?: boolean
}

export interface ListThreadsRequest extends RawListThreadsRequest {
  unlinked?: boolean
}

/** Stored chat threads, their messages and their sub-agent tasks. */
export const chat = {
  ...rawChat,
  CreateThread(request: CreateThreadRequest) {
    return rawChat.CreateThread(request as RawCreateThreadRequest)
  },
  ListThreads(request: ListThreadsRequest) {
    return rawChat.ListThreads(request as RawListThreadsRequest)
  },
  ReplaceHistory(threadID: string, messages: EditableMessage[]) {
    const fn = (rawChat as Record<string, unknown>).ReplaceHistory
    if (typeof fn === 'function') return fn(threadID, messages) as Promise<Message[]>
    return Call.ByName<Message[]>('ChatService', 'ReplaceHistory', threadID, messages)
  },
}

export { Relation } from '../../../bindings/edzet/internal/chat/models'
export type {
  AttachmentRef, DeleteResult, ImportResult, ImportedChat, LegacyConversation, LegacyMessage,
  Message, MessagePage, Subagent, Thread, ThreadPage, ThreadSettings,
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
