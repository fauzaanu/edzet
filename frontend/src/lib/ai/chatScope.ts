import type { Scope } from '../api/ai'
import { isBrowserKind } from '../modeOpen'

export type ChatScopeKind = 'browser' | 'presentation' | 'spreadsheet' | 'document' | 'vault'

export interface ScopedItem {
  id: string
  projectId?: string
  title: string
  kind?: string
}

export interface ResolveChatScopeInput {
  pinned?: Scope | null
  browserModeActive: boolean
  activeBrowserFile?: { id: string; projectId?: string; title: string } | null
  editorDocument?: ScopedItem | null
  documents: readonly ScopedItem[]
  projectId?: string | null
}

export interface ResolvedChatScope {
  scope: Scope
  document?: ScopedItem
  kind: ChatScopeKind
}

export interface ChatScopeCopy {
  prefix: string
  placeholder: string
  emptyTitle: string
  emptyHint: string
  historyHere: string
}

/** Classifies a document kind into its chat scope kind. */
export function chatScopeKind(kind: string | null | undefined): Exclude<ChatScopeKind, 'vault'> {
  if (isBrowserKind(kind ?? undefined)) return 'browser'
  if (kind === 'presentation') return 'presentation'
  if (kind === 'spreadsheet') return 'spreadsheet'
  return 'document'
}

/**
 * Resolves the active chat scope, scoped document metadata, and display kind.
 * When Browser mode is active, Chat binds to `activeBrowserFile` (or falls back
 * to the folder/vault scope in Browser's empty state) and never leaks a stale
 * Docs/Slides/Sheets file kept mounted under the Browser tab.
 */
export function resolveChatScope(input: ResolveChatScopeInput): ResolvedChatScope {
  const fallbackProject = input.projectId ?? ''

  if (input.pinned) {
    const scope: Scope = {
      projectId: input.pinned.projectId ?? '',
      documentId: input.pinned.documentId ?? '',
    }
    if (!scope.documentId) {
      return { scope, document: undefined, kind: 'vault' }
    }
    const listed = input.documents.find(item => item.id === scope.documentId)
    const document: ScopedItem = listed
      ?? (input.activeBrowserFile?.id === scope.documentId
        ? {
            id: input.activeBrowserFile.id,
            projectId: input.activeBrowserFile.projectId ?? scope.projectId,
            title: input.activeBrowserFile.title,
            kind: 'browser',
          }
        : input.editorDocument?.id === scope.documentId
          ? input.editorDocument
          : { id: scope.documentId, projectId: scope.projectId, title: '', kind: '' })
    return { scope, document, kind: chatScopeKind(document.kind) }
  }

  if (input.browserModeActive) {
    const file = input.activeBrowserFile
    if (file) {
      const projectId = file.projectId || fallbackProject
      return {
        scope: { projectId, documentId: file.id },
        document: { id: file.id, projectId, title: file.title, kind: 'browser' },
        kind: 'browser',
      }
    }
    return {
      scope: { projectId: fallbackProject, documentId: '' },
      document: undefined,
      kind: 'vault',
    }
  }

  if (input.editorDocument) {
    const projectId = input.editorDocument.projectId || fallbackProject
    return {
      scope: { projectId, documentId: input.editorDocument.id },
      document: input.editorDocument,
      kind: chatScopeKind(input.editorDocument.kind),
    }
  }

  return {
    scope: { projectId: fallbackProject, documentId: '' },
    document: undefined,
    kind: 'vault',
  }
}

const SCOPE_COPY: Readonly<Record<ChatScopeKind, ChatScopeCopy>> = Object.freeze({
  browser: Object.freeze({
    prefix: 'Browser',
    placeholder: 'Ask about this browser trail…',
    emptyTitle: 'Ask about this browser trail',
    emptyHint: 'Summarize pages, compare sources or review your notes.',
    historyHere: 'This browser',
  }),
  presentation: Object.freeze({
    prefix: 'Presentation',
    placeholder: 'Ask about this presentation…',
    emptyTitle: 'Ask about this presentation',
    emptyHint: 'Draft, rewrite, translate or review with AI.',
    historyHere: 'This presentation',
  }),
  spreadsheet: Object.freeze({
    prefix: 'Spreadsheet',
    placeholder: 'Ask about this spreadsheet…',
    emptyTitle: 'Ask about this spreadsheet',
    emptyHint: 'Analyze data, write formulas or review with AI.',
    historyHere: 'This spreadsheet',
  }),
  document: Object.freeze({
    prefix: 'Document',
    placeholder: 'Ask about this document…',
    emptyTitle: 'Ask about this document',
    emptyHint: 'Draft, rewrite, translate or review with AI.',
    historyHere: 'This document',
  }),
  vault: Object.freeze({
    prefix: 'Vault',
    placeholder: 'Ask about this vault…',
    emptyTitle: 'Ask about this vault',
    emptyHint: 'Draft, rewrite, translate or review with AI.',
    historyHere: 'Folder chats',
  }),
})

export function chatScopeCopy(kind: ChatScopeKind): ChatScopeCopy {
  return SCOPE_COPY[kind]
}

export function chatScopeTooltip(kind: ChatScopeKind, label: string): string {
  return `${SCOPE_COPY[kind].prefix}: ${label}`
}
