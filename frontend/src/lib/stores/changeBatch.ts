// Pure helpers behind the workspace store's handling of workspace:changed:
// merging a burst of events into one, and deciding how much of the workspace
// a change needs reloaded. Kept free of Svelte and Wails so they run headless.

export interface WorkspaceChange {
  operation: string
  projectIds?: string[] | null
  documentIds?: string[] | null
  entityIds?: string[] | null
  versions?: Record<string, number | undefined> | null
}

/** A burst of workspace:changed events merged into one. */
export interface ChangeBatch {
  /** The operation when every event shared it, otherwise 'batch'. */
  operation: string
  operations: string[]
  projectIds: string[]
  documentIds: string[]
  entityIds: string[]
  /** The highest version reported for each entity. */
  versions: Record<string, number>
  /** When the last event of the burst arrived. */
  receivedAt: number
}

const union = (into: string[], more?: string[] | null) => {
  for (const id of more ?? []) if (!into.includes(id)) into.push(id)
}

/** Merges two version maps, keeping the highest version of each entity. */
export function mergeVersions(...maps: (WorkspaceChange['versions'] | undefined)[]): Record<string, number> {
  const merged: Record<string, number> = {}
  for (const map of maps) {
    for (const [id, version] of Object.entries(map ?? {})) {
      if (version !== undefined) merged[id] = Math.max(merged[id] ?? 0, version)
    }
  }
  return merged
}

export function mergeChanges(batch: ChangeBatch | null, change: WorkspaceChange, receivedAt: number): ChangeBatch {
  const merged: ChangeBatch = batch ?? { operation: change.operation, operations: [], projectIds: [], documentIds: [], entityIds: [], versions: {}, receivedAt }
  union(merged.operations, [change.operation])
  union(merged.projectIds, change.projectIds)
  union(merged.documentIds, change.documentIds)
  union(merged.entityIds, change.entityIds)
  merged.versions = mergeVersions(merged.versions, change.versions)
  merged.operation = merged.operations.length === 1 ? merged.operations[0] : 'batch'
  merged.receivedAt = Math.max(merged.receivedAt, receivedAt)
  return merged
}

export function mergeBatches(a: ChangeBatch | null, b: ChangeBatch): ChangeBatch {
  if (!a) {
    return {
      operation: b.operation,
      operations: [...b.operations],
      projectIds: [...b.projectIds],
      documentIds: [...b.documentIds],
      entityIds: [...b.entityIds],
      versions: mergeVersions(b.versions),
      receivedAt: b.receivedAt,
    }
  }
  union(a.operations, b.operations)
  union(a.projectIds, b.projectIds)
  union(a.documentIds, b.documentIds)
  union(a.entityIds, b.entityIds)
  a.versions = mergeVersions(a.versions, b.versions)
  a.operation = a.operations.length === 1 ? a.operations[0] : 'batch'
  a.receivedAt = Math.max(a.receivedAt, b.receivedAt)
  return a
}

/** What a refresh reloads. */
export interface RefreshScope {
  /** The open folder, the recent folders and the folder cards. */
  shell: boolean
  /** 'full' reloads every folder and document; 'documents' only the lists that hold the changed documents. */
  tree: 'full' | 'documents' | 'none'
  /** Templates and styles. */
  library: boolean
}

export const fullScope: RefreshScope = { shell: true, tree: 'full', library: true }

// These change the content, metadata, or history of documents that already exist,
// and nothing about where they are.
const documentOperations = new Set([
  'update_document', 'create_snapshot', 'restore_revision', 'apply_inline_action',
  'apply_template', 'ai_checkpoint', 'set_document_meta',
])
const libraryOperations = new Set(['create_template', 'update_template', 'delete_template', 'create_style', 'update_style', 'delete_style'])
// Media lives outside everything the workspace store holds.
const mediaOperations = new Set(['import_media', 'delete_media'])

/** How much one operation needs reloaded. An operation this does not know reloads everything. */
export function operationScope(operation: string, touchesDocuments: boolean): RefreshScope {
  if (documentOperations.has(operation)) return { shell: false, tree: 'documents', library: false }
  // Deleting a style clears it from the documents that used it.
  if (libraryOperations.has(operation)) return { shell: false, tree: touchesDocuments ? 'documents' : 'none', library: true }
  if (mediaOperations.has(operation)) return { shell: false, tree: 'none', library: false }
  return fullScope
}

const treeRank = { none: 0, documents: 1, full: 2 } as const

export function unionScope(a: RefreshScope, b: RefreshScope): RefreshScope {
  return { shell: a.shell || b.shell, tree: treeRank[a.tree] >= treeRank[b.tree] ? a.tree : b.tree, library: a.library || b.library }
}

export const isFullScope = (scope: RefreshScope) => scope.shell && scope.tree === 'full' && scope.library
export const isEmptyScope = (scope: RefreshScope) => !scope.shell && scope.tree === 'none' && !scope.library

export function batchScope(batch: Pick<ChangeBatch, 'operations' | 'documentIds'>): RefreshScope {
  return batch.operations.reduce<RefreshScope>(
    (scope, operation) => unionScope(scope, operationScope(operation, batch.documentIds.length > 0)),
    { shell: false, tree: 'none', library: false })
}

export interface BatchTimers {
  set: (run: () => void, delay: number) => unknown
  clear: (timer: unknown) => void
  now: () => number
}

/**
 * Collects workspace:changed events for a short window that opens with the
 * first one, then hands them over as one batch. A burst of AI tool calls, or
 * a mutation and the event it causes, becomes a single refresh.
 */
export function createChangeBatcher(flush: (batch: ChangeBatch) => void, delay = 60, timers: BatchTimers = {
  set: (run, wait) => setTimeout(run, wait),
  clear: timer => clearTimeout(timer as ReturnType<typeof setTimeout>),
  now: () => performance.now(),
}) {
  let pending: ChangeBatch | null = null
  let timer: unknown
  const take = () => {
    const batch = pending
    pending = null
    if (timer !== undefined) timers.clear(timer)
    timer = undefined
    return batch
  }
  return {
    push(change: WorkspaceChange) {
      const first = !pending
      pending = mergeChanges(pending, change, timers.now())
      if (first) timer = timers.set(() => {
        const batch = take()
        if (batch) flush(batch)
      }, delay)
    },
    /** Drops what is waiting, for teardown. */
    cancel: () => { take() },
  }
}

/** The folder a document list belongs to; null is the vault root. */
type FolderKey = string | null

/**
 * Replaces the document lists of the given folders inside the whole list and
 * keeps the sidebar order: root documents, then each folder's in folder order.
 */
export function replaceFolderDocuments<T extends { id: string; folderId?: string | null }>(
  documents: T[], folderIds: string[], fetched: Map<FolderKey, T[]>,
): T[] {
  const groups = new Map<FolderKey, T[]>()
  for (const item of documents) {
    const key = item.folderId ?? null
    if (fetched.has(key)) continue
    const group = groups.get(key)
    if (group) group.push(item)
    else groups.set(key, [item])
  }
  for (const [key, list] of fetched) groups.set(key, list)
  const order: FolderKey[] = [null, ...folderIds]
  const result = order.flatMap(key => groups.get(key) ?? [])
  for (const [key, list] of groups) if (!order.includes(key)) result.push(...list)
  return result
}
