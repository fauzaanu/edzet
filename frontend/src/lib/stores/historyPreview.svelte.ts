import type { RevisionSummary } from '../api/workspace'

export interface HistoryPreviewTurn {
  runId?: string
  harness?: string
  model?: string
  summary?: string
  tools?: string[]
  createdAt?: string
  subagentCount?: number
}

export interface HistoryPreviewTarget {
  documentId: string
  fromRevisionId: string
  /** Empty string compares `fromRevisionId` against the current live document. */
  toRevisionId: string
  initialTab: 'preview' | 'changes'
  title: string
  revision?: RevisionSummary
  turn?: HistoryPreviewTurn
}

class HistoryPreviewStore {
  target = $state.raw<HistoryPreviewTarget | null>(null)

  openRevision(revision: RevisionSummary, initialTab: 'preview' | 'changes' = 'preview') {
    this.target = {
      documentId: revision.documentId,
      fromRevisionId: revision.id,
      toRevisionId: '',
      initialTab,
      title: revision.label || `Version ${revision.version}`,
      revision,
    }
  }

  openTurn(params: {
    documentId: string
    fromRevisionId: string
    toRevisionId?: string
    runId?: string
    harness?: string
    model?: string
    summary?: string
    tools?: string[]
    createdAt?: string
    subagentCount?: number
  }, initialTab: 'preview' | 'changes' = 'changes') {
    const cleanSummary = params.summary?.trim()
    this.target = {
      documentId: params.documentId,
      fromRevisionId: params.fromRevisionId,
      toRevisionId: params.toRevisionId ?? '',
      initialTab,
      title: cleanSummary ? cleanSummary.slice(0, 80) : 'AI changes',
      turn: {
        runId: params.runId,
        harness: params.harness,
        model: params.model,
        summary: cleanSummary,
        tools: params.tools ?? [],
        createdAt: params.createdAt,
        subagentCount: params.subagentCount,
      },
    }
  }

  close() {
    this.target = null
  }
}

export const historyPreview = new HistoryPreviewStore()
