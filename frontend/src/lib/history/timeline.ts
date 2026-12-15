import type { RevisionSummary } from '../api/workspace'

export type HistoryFilter = 'all' | 'ai' | 'manual'

export type RevisionBadgeIcon =
  | 'bookmark'
  | 'clock'
  | 'sparkles'
  | 'plug'
  | 'file-edit'
  | 'arrow-up'
  | 'rotate-ccw'

export interface RevisionBadge {
  label: string
  tone: 'neutral' | 'quiet' | 'accent' | 'mcp' | 'warning'
  icon: RevisionBadgeIcon
}

export interface AITurnEntry {
  kind: 'ai_turn'
  id: string
  runId: string
  documentId: string
  before: RevisionSummary
  after?: RevisionSummary
  harness?: string
  model?: string
  summary?: string
  tools: string[]
  createdAt: string
  version: number
  revertRevisionId: string
  fromRevisionId: string
  toRevisionId: string
  subagentCount: number
}

export interface SingleRevisionEntry {
  kind: 'revision'
  id: string
  revision: RevisionSummary
  badge: RevisionBadge
  createdAt: string
  version: number
}

export type TimelineEntry = AITurnEntry | SingleRevisionEntry

export interface RunCheckpoint {
  runId: string
  documentId: string
  before: RevisionSummary
  after?: RevisionSummary
  harness?: string
  model?: string
  summary?: string
  tools: string[]
  subagentCount: number
}

function timestampOf(value: string | undefined): number {
  if (!value) return 0
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : 0
}

function compareNewestFirst(a: { createdAt: string; version: number }, b: { createdAt: string; version: number }): number {
  return timestampOf(b.createdAt) - timestampOf(a.createdAt) || b.version - a.version
}

function compareOldestFirst(a: { createdAt: string; version: number }, b: { createdAt: string; version: number }): number {
  return timestampOf(a.createdAt) - timestampOf(b.createdAt) || a.version - b.version
}

function isAIGroupable(rev: RevisionSummary): boolean {
  const kind = rev.kind as string | undefined
  const source = rev.source as string | undefined
  const isAI = kind === 'ai_before'
    || kind === 'ai_after'
    || source === 'ai'
  return isAI && Boolean(rev.parentRunId || rev.runId)
}

function mergeTools(revisions: readonly RevisionSummary[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const rev of revisions) {
    for (const tool of rev.tools ?? []) {
      const clean = tool.trim()
      if (clean && !seen.has(clean)) {
        seen.add(clean)
        out.push(clean)
      }
    }
  }
  return out
}

/** Human-readable label, tone, and Lucide icon key for a revision badge. */
export function revisionBadge(rev: Pick<RevisionSummary, 'kind' | 'source'>): RevisionBadge {
  const kind = rev.kind as string | undefined
  const source = rev.source as string | undefined

  switch (kind) {
    case 'manual':
      return { label: 'Saved', tone: 'neutral', icon: 'bookmark' }
    case 'auto_human':
      return { label: 'Autosave', tone: 'quiet', icon: 'clock' }
    case 'ai_before':
    case 'ai_after':
      return { label: 'AI', tone: 'accent', icon: 'sparkles' }
    case 'mcp_before':
      return { label: 'MCP', tone: 'mcp', icon: 'plug' }
    case 'external_before':
      return { label: 'External', tone: 'warning', icon: 'file-edit' }
    case 'upgrade':
      return { label: 'Upgrade', tone: 'neutral', icon: 'arrow-up' }
    case 'restore_before':
    case 'restore_after':
      return { label: 'Restore', tone: 'neutral', icon: 'rotate-ccw' }
  }

  switch (source) {
    case 'ai':
      return { label: 'AI', tone: 'accent', icon: 'sparkles' }
    case 'mcp':
      return { label: 'MCP', tone: 'mcp', icon: 'plug' }
    case 'restore':
      return { label: 'Restore', tone: 'neutral', icon: 'rotate-ccw' }
    case 'user':
    default:
      return { label: 'Saved', tone: 'neutral', icon: 'bookmark' }
  }
}

/** Compact tool summary for UI badges (e.g. `edit_document` or `3 tools`). */
export function formatToolsBadge(tools: readonly string[] | null | undefined): { label: string; tooltip: string } | null {
  const clean = (tools ?? []).map(name => name.trim()).filter(Boolean)
  if (!clean.length) return null
  const short = (name: string) => name.replace(/^edzet_/, '')
  const tooltip = clean.join(', ')
  if (clean.length === 1) return { label: short(clean[0]), tooltip }
  return { label: `${clean.length} tools`, tooltip }
}

/** Compact model display name (strips vendor/provider prefixes when long). */
export function compactModelName(model: string | undefined, harness?: string): string {
  const raw = model?.trim()
  if (raw) {
    const slash = raw.lastIndexOf('/')
    return slash >= 0 ? raw.slice(slash + 1) : raw
  }
  const h = harness?.trim()
  if (!h) return 'AI'
  return h[0].toUpperCase() + h.slice(1)
}

/**
 * Groups revision summaries into a clean newest-first timeline:
 * - Pairs `ai_before` + `ai_after` revisions sharing a `runId` (and folds child
 *   sub-agent revisions via `parentRunId` into the parent turn).
 * - Preserves standalone manual, autosave, MCP, external, upgrade, and restore entries.
 */
export function groupRevisions(revisions: readonly RevisionSummary[]): TimelineEntry[] {
  const turnBuckets = new Map<string, RevisionSummary[]>()
  const entries: TimelineEntry[] = []

  for (const rev of revisions) {
    if (isAIGroupable(rev)) {
      const turnKey = rev.parentRunId || rev.runId || ''
      const list = turnBuckets.get(turnKey)
      if (list) list.push(rev)
      else turnBuckets.set(turnKey, [rev])
    } else {
      entries.push({
        kind: 'revision',
        id: rev.id,
        revision: rev,
        badge: revisionBadge(rev),
        createdAt: rev.createdAt,
        version: rev.version,
      })
    }
  }

  for (const [turnKey, group] of turnBuckets) {
    const ordered = [...group].sort(compareOldestFirst)
    const direct = ordered.filter(r => !r.parentRunId || r.runId === turnKey)
    const beforeCandidates = ordered.filter(r => (r.kind as string) === 'ai_before')
    const afterCandidates = ordered.filter(r => (r.kind as string) === 'ai_after')

    const before = beforeCandidates[0] ?? ordered[0]
    const latestAfter = afterCandidates.at(-1)
    const after = latestAfter && latestAfter.id !== before.id ? latestAfter : undefined

    const newest = after ?? ordered.at(-1) ?? before
    const subagentRunIds = new Set<string>()
    for (const r of ordered) {
      if (r.parentRunId === turnKey && r.runId && r.runId !== turnKey) {
        subagentRunIds.add(r.runId)
      }
    }

    const pickMeta = (getter: (r: RevisionSummary) => string | undefined): string | undefined => {
      for (const list of [direct, [after, before].filter((x): x is RevisionSummary => !!x), ordered]) {
        for (const r of list) {
          const val = getter(r)?.trim()
          if (val) return val
        }
      }
      return undefined
    }

    entries.push({
      kind: 'ai_turn',
      id: `turn:${turnKey}`,
      runId: turnKey,
      documentId: before.documentId,
      before,
      after,
      harness: pickMeta(r => r.harness),
      model: pickMeta(r => r.model),
      summary: pickMeta(r => r.summary) ?? pickMeta(r => r.label),
      tools: mergeTools(ordered),
      createdAt: newest.createdAt,
      version: newest.version,
      revertRevisionId: before.id,
      fromRevisionId: before.id,
      toRevisionId: after?.id ?? '',
      subagentCount: subagentRunIds.size,
    })
  }

  return entries.sort(compareNewestFirst)
}

/** Filters grouped timeline entries for the History popover filter tabs. */
export function filterTimeline(entries: readonly TimelineEntry[], filter: HistoryFilter): TimelineEntry[] {
  if (filter === 'all') return [...entries]
  if (filter === 'ai') {
    return entries.filter(entry => {
      if (entry.kind === 'ai_turn') return true
      const rev = entry.revision
      const kind = rev.kind as string
      const source = rev.source as string
      return source === 'ai'
        || source === 'mcp'
        || kind === 'ai_before'
        || kind === 'ai_after'
        || kind === 'mcp_before'
    })
  }
  // 'manual': user-triggered manual snapshots only
  return entries.filter(entry => {
    if (entry.kind !== 'revision') return false
    const rev = entry.revision
    const kind = rev.kind as string
    const source = rev.source as string
    return kind === 'manual'
      || (!kind && source === 'user')
  })
}

/**
 * Indexes `ListRunRevisions` results by parent assistant `runId` so `BottomChat`
 * can attach inline "View changes" / "Revert" chips to assistant messages that
 * modified the currently open document (including edits made by child sub-agents).
 */
export function indexRunCheckpoints(revisions: readonly RevisionSummary[]): Map<string, RunCheckpoint> {
  const buckets = new Map<string, RevisionSummary[]>()
  for (const rev of revisions) {
    const key = rev.parentRunId || rev.runId
    if (!key) continue
    const list = buckets.get(key)
    if (list) list.push(rev)
    else buckets.set(key, [rev])
  }

  const out = new Map<string, RunCheckpoint>()
  for (const [runId, group] of buckets) {
    const ordered = [...group].sort(compareOldestFirst)
    const before = ordered.find(r => (r.kind as string) === 'ai_before')
    if (!before) continue
    const afterCandidates = ordered.filter(r => (r.kind as string) === 'ai_after')
    const latestAfter = afterCandidates.at(-1)
    const after = latestAfter && latestAfter.id !== before.id ? latestAfter : undefined

    const direct = ordered.filter(r => !r.parentRunId || r.runId === runId)
    const subagentIds = new Set(ordered.filter(r => r.parentRunId === runId && r.runId && r.runId !== runId).map(r => r.runId!))
    const pick = (getter: (r: RevisionSummary) => string | undefined) => {
      for (const list of [direct, ordered]) {
        for (const r of list) {
          const val = getter(r)?.trim()
          if (val) return val
        }
      }
      return undefined
    }

    out.set(runId, {
      runId,
      documentId: before.documentId,
      before,
      after,
      harness: pick(r => r.harness),
      model: pick(r => r.model),
      summary: pick(r => r.summary) ?? pick(r => r.label),
      tools: mergeTools(ordered),
      subagentCount: subagentIds.size,
    })
  }
  return out
}
