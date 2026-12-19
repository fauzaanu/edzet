import type { Scope } from '../api/ai'
import { isBrowserKind } from '../modeOpen'

export type ChatScopeKind = 'browser' | 'presentation' | 'spreadsheet' | 'canvas' | 'design' | 'document' | 'vault'

export interface ScopedItem {
  id: string
  projectId?: string
  title: string
  kind?: string
}

export interface ResolveChatScopeInput {
  browserModeActive: boolean
  activeBrowserFile?: { id: string; projectId?: string; title: string } | null
  editorDocument?: ScopedItem | null
  projectId?: string | null
}

export interface ResolvedChatScope {
  scope: Scope
  kind: ChatScopeKind
}

/** Classifies a document kind into its chat scope kind. */
export function chatScopeKind(kind: string | null | undefined): Exclude<ChatScopeKind, 'vault'> {
  if (isBrowserKind(kind ?? undefined)) return 'browser'
  if (kind === 'presentation') return 'presentation'
  if (kind === 'spreadsheet') return 'spreadsheet'
  if (kind === 'design') return 'design'
  if (kind === 'canvas') return 'canvas'
  return 'document'
}

/**
 * Resolve a single turn's file without changing its project. A browser tab can
 * cover a mounted editor, and either file may linger while projects switch.
 */
export function resolveChatScope(input: ResolveChatScopeInput): ResolvedChatScope {
  const projectId = input.projectId ?? ''
  const file = input.browserModeActive ? input.activeBrowserFile : input.editorDocument
  if (!file || !projectId || (file.projectId && file.projectId !== projectId)) {
    return { scope: { projectId, documentId: '' }, kind: 'vault' }
  }
  return {
    scope: { projectId, documentId: file.id },
    kind: input.browserModeActive ? 'browser' : chatScopeKind(input.editorDocument?.kind),
  }
}
