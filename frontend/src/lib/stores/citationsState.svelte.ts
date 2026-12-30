import type { AuditFinding, AuditReport, AuditSeverity, OverlapMatch, OverlapReport } from '../api/citations'
import { parseCitations, type Reference } from '../citations'

export type PanelTab = 'references' | 'integrity'
export type SeverityFilter = 'all' | AuditSeverity | 'ignored'
export type Decision = 'resolved' | 'ignored'
export type Issue = AuditFinding & { match?: OverlapMatch }

interface Snapshot {
  auditReport?: AuditReport
  auditedVersion?: number
  auditedAt?: string
  overlapReport?: OverlapReport
  overlapVersion?: number
  overlapAt?: string
  dismissed: Record<string, { status: Decision; at: string }>
  tab: PanelTab
  filter: SeverityFilter
}

export function findingFingerprint(f: Issue) {
  const excerpt = f.excerpt?.normalize().trim().toLowerCase().replace(/\s+/gu, ' ')
  return JSON.stringify([f.code, f.citeKey, f.field, f.match?.sourceId, excerpt || f.line,
    f.code === 'duplicate_reference' ? f.message : undefined])
}

// Distinguish repetitions of the same text while remaining stable after unrelated line edits.
export function issueRows(issues: Issue[]) {
  const counts = new Map<string, number>()
  return issues.map(issue => {
    const base = findingFingerprint(issue)
    const n = counts.get(base) ?? 0
    counts.set(base, n + 1)
    return { issue, id: n ? base + '#' + n : base }
  })
}

export function filterRows(rows: ReturnType<typeof issueRows>, dismissed: Snapshot['dismissed'], filter: SeverityFilter) {
  return rows.filter(({ id, issue }) => filter === 'ignored'
    ? dismissed[id]?.status === 'ignored'
    : !dismissed[id] && issue.match?.status !== 'QUOTED_VERIFIED' && (filter === 'all' || issue.severity === filter))
}

export function auditStale(state: Snapshot, version: number) {
  return !!state.auditReport && state.auditedVersion !== version
}

// Re-anchor an old report only if its citation or excerpt still exists.
// A missing target is safer to report than inserting into an unrelated paragraph.
export function locateFinding(body: string, f: Pick<Issue, 'citeKey' | 'blockRef' | 'excerpt' | 'line'>): number | undefined {
  const text = body.replace(/\r\n?/g, '\n')
  if (f.citeKey && !f.blockRef) {
    const group = parseCitations(text).find(g => g.items.some(item => item.key === f.citeKey))
    return group && text.slice(0, group.start).split('\n').length
  }
  const excerpt = f.excerpt?.trim().replace(/…$/, '')
  if (!excerpt) return undefined
  const words = excerpt.split(/\s+/).slice(0, 24)
  const pattern = words.map(word => word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('\\s+(?:>\\s*)?')
  const found = text.matchAll(new RegExp(pattern, 'gu'))
  let nearest: number | undefined
  const original = f.line ?? 1
  for (const match of found) {
    const line = text.slice(0, match.index).split('\n').length
    if (!nearest || Math.abs(line - original) < Math.abs(nearest - original)) nearest = line
    if (line >= original) break
  }
  return nearest
}

export function verifiedReference(ref: Reference): Reference {
  return { ...ref, edzet: { ...ref.edzet, verifiedAt: new Date().toISOString() } }
}

const key = 'edzet.citations.audit.v1'
const limit = 30

function read(): Map<string, Snapshot> {
  try {
    const entries: [string, Snapshot][] = JSON.parse(localStorage.getItem(key) || '[]')
    return new Map(entries.slice(-limit).filter(([, s]) => s?.dismissed &&
      (!s.auditReport || Array.isArray(s.auditReport.findings)) &&
      (!s.overlapReport || Array.isArray(s.overlapReport.matches))))
  } catch {
    return new Map()
  }
}

export class CitationState {
  value = $state.raw<Snapshot>({ tab: 'references', filter: 'all', dismissed: {} })
  auditSequence = 0
  auditing = $state(false)
  checkingOverlap = $state(false)

  constructor(readonly documentId: string, initial?: Snapshot) {
    if (initial) this.value = initial
  }

  update(patch: Partial<Snapshot>) {
    this.value = { ...this.value, ...patch }
    if (!this.documentId) return
    touch(this)
    const entries = Array.from(cache, ([id, state]) => [id, state.value])
    // Quota pressure from large overlap reports should evict old reports first.
    while (entries.length) {
      try {
        localStorage.setItem(key, JSON.stringify(entries))
        return
      } catch {
        entries.shift()
      }
    }
  }

  restoreAll(ignoredOnly = false) {
    const dismissed = ignoredOnly
      ? Object.fromEntries(Object.entries(this.value.dismissed).filter(([, entry]) => entry.status === 'resolved'))
      : {}
    this.update({ dismissed, filter: 'all' })
  }

  decide(id: string, status?: Decision) {
    const dismissed = { ...this.value.dismissed }
    if (status) dismissed[id] = { status, at: new Date().toISOString() }
    else delete dismissed[id]
    this.update({ dismissed })
  }
}

const cache = new Map(Array.from(read(), ([id, value]) => [id, new CitationState(id, value)]))

function touch(state: CitationState) {
  cache.delete(state.documentId)
  cache.set(state.documentId, state)
  if (cache.size > limit) cache.delete(cache.keys().next().value!)
}

export function citationState(id: string, tab: PanelTab = 'references') {
  const state = cache.get(id) ?? new CitationState(id, { tab, filter: 'all', dismissed: {} })
  if (id) touch(state)
  return state
}
