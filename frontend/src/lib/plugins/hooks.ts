// A WordPress-style actions and filters engine.
//
// Actions notify callbacks that something happened. Filters pass a value
// through callbacks that may return a changed value. Callbacks run in
// ascending priority, and callbacks with the same priority run in the order
// they were added. A callback that throws is reported and skipped, so one
// faulty plugin cannot stop the others or Edzet.
//
// This module has no DOM or Svelte dependency so it can be tested in Node.

export type HookCallback = (...args: any[]) => unknown
export type HookKind = 'action' | 'filter'

export interface HookFailure {
  /** The plugin id that registered the callback, or 'core'. */
  owner: string
  hook: string
  kind: HookKind
  error: unknown
}

export interface HooksOptions {
  onError?: (failure: HookFailure) => void
  /** Called after a callback is added or removed, with the affected hook names. */
  onChange?: (changed?: readonly string[]) => void
}

/** The hooks Edzet itself fires. Other names stay usable between plugins. */
export const KNOWN_HOOKS: ReadonlySet<string> = new Set([
  'app:ready', 'vault:open', 'vault:close', 'document:beforeOpen', 'document:open', 'document:change', 'document:close',
  'document:create', 'document:delete', 'document:beforeSave', 'document:afterSave', 'selection:change', 'editor:paste',
  'editor:drop', 'markdown:beforeRender', 'markdown:afterRender', 'html:css', 'html:head', 'export:before', 'export:after',
  'media:beforeImport', 'media:afterImport', 'theme:change', 'ai:prompt', 'ai:response', 'ai:reviewWarnings', 'ai:runStart', 'ai:toolCall',
  'ai:chatResponse', 'ai:runEnd',
  // Fired from the typed changes of workspace:changed, for any document of the open vault, open or not.
  'document:update', 'document:rename', 'document:move', 'document:metaChange', 'folder:change', 'media:change',
  'vault:change', 'mode:change',
  // Fired by the Slides and Sheets bridges for the open presentation or spreadsheet.
  'slide:change', 'sheet:change',
  // Fired by Edzet's host voice dictation controller.
  'voice:start', 'voice:stop', 'voice:beforeInsert', 'voice:transcript',
])

/** One typed change of the open vault, as Go reports it in workspace:changed. */
export interface VaultDelta {
  /**
   * doc_create, doc_update, doc_delete, doc_rename, doc_move, doc_meta,
   * folder_change, media_change, vault_open or vault_close.
   */
  kind: string
  /** The document or folder id, the media path, or the project id for vault_open and vault_close. */
  id: string
  /** Folder ids are '' for the vault root. */
  oldFolderId?: string
  newFolderId?: string
  /** Document titles, or folder names for folder_change. */
  oldTitle?: string
  newTitle?: string
  /** The meta.<namespace> maps a doc_meta change touched. */
  namespaces?: string[] | null
}

const deltaHooks: Record<string, string | undefined> = {
  doc_update: 'document:update', doc_rename: 'document:rename', doc_move: 'document:move', doc_meta: 'document:metaChange',
  folder_change: 'folder:change', media_change: 'media:change',
}

/**
 * Fires the change hooks for one workspace:changed event: one hook per typed
 * change, then vault:change with all of them. Documents need not be open:
 * an edit by AI, MCP or another app on disk is announced the same way.
 * document:create, document:delete, vault:open and vault:close stay with the
 * workspace store, which fires them with the full document or vault.
 */
export function dispatchVaultDeltas(hooks: Hooks, event: { operation?: string; changes?: readonly VaultDelta[] | null }): Promise<void>[] {
  const changes = (event.changes ?? []).filter(change => change && typeof change.kind === 'string')
  if (!changes.length) return []
  const fired: Promise<void>[] = []
  for (const change of changes) {
    const name = deltaHooks[change.kind]
    if (!name || !hooks.hasAction(name)) continue
    const folders = { oldFolderId: change.oldFolderId || null, newFolderId: change.newFolderId || null }
    const titles = { oldTitle: change.oldTitle ?? '', newTitle: change.newTitle ?? '' }
    const payload = change.kind === 'media_change' ? { path: change.id }
      : change.kind === 'folder_change' ? { id: change.id, oldName: titles.oldTitle, newName: titles.newTitle,
        change: !titles.oldTitle ? 'create' : !titles.newTitle ? 'delete' : 'rename' }
      : change.kind === 'doc_meta' ? { id: change.id, title: titles.newTitle, folderId: folders.newFolderId, namespaces: [...(change.namespaces ?? [])] }
      : change.kind === 'doc_update' ? { id: change.id, title: titles.newTitle, folderId: folders.newFolderId }
      : { id: change.id, ...titles, ...folders }
    fired.push(hooks.doAction(name, payload))
  }
  if (hooks.hasAction('vault:change')) {
    fired.push(hooks.doAction('vault:change', { operation: event.operation ?? '', changes: changes.map(change => ({ ...change })) }))
  }
  return fired
}

export interface UnknownHook { owner: string; hook: string; kind: HookKind }

let unknownSink: (info: UnknownHook) => void = info => {
  console.warn('[plugin ' + info.owner + '] ' + info.kind + ' "' + info.hook + '" is not a hook Edzet fires.')
}

/** Receives plugin registrations on names Edzet does not fire, usually typos. */
export function setUnknownHookSink(sink: (info: UnknownHook) => void) {
  unknownSink = sink
}

export const defaultPriority = 10
export const coreOwner = 'core'

interface Entry {
  owner: string
  fn: HookCallback
  priority: number
  order: number
  active: boolean
}

function isThenable(value: unknown): value is PromiseLike<unknown> {
  return typeof value === 'object' && value !== null && typeof (value as { then?: unknown }).then === 'function'
}

export class Hooks {
  private readonly actions = new Map<string, Entry[]>()
  private readonly filters = new Map<string, Entry[]>()
  private readonly options: HooksOptions
  private sequence = 0

  constructor(options: HooksOptions = {}) {
    this.options = options
  }

  /** Registers an action callback and returns a function that removes it. */
  addAction(name: string, fn: HookCallback, priority = defaultPriority, owner = coreOwner): () => void {
    return this.add(this.actions, name, fn, priority, owner)
  }

  /** Registers a filter callback and returns a function that removes it. */
  addFilter(name: string, fn: HookCallback, priority = defaultPriority, owner = coreOwner): () => void {
    return this.add(this.filters, name, fn, priority, owner)
  }

  removeAction(name: string, fn: HookCallback): boolean {
    return this.remove(this.actions, name, entry => entry.fn === fn) > 0
  }

  removeFilter(name: string, fn: HookCallback): boolean {
    return this.remove(this.filters, name, entry => entry.fn === fn) > 0
  }

  hasAction(name: string): boolean {
    return (this.actions.get(name)?.length ?? 0) > 0
  }

  hasFilter(name: string): boolean {
    return (this.filters.get(name)?.length ?? 0) > 0
  }

  /**
   * Runs every callback of an action in priority order. Synchronous callbacks
   * all run before this method returns. A callback that returns a promise is
   * awaited before the next one starts.
   */
  async doAction(name: string, ...args: unknown[]): Promise<void> {
    for (const entry of this.snapshot(this.actions, name)) {
      if (!entry.active) continue
      try {
        const result = entry.fn(...args)
        if (isThenable(result)) await result
      } catch (error) {
        this.report(entry, name, 'action', error)
      }
    }
  }

  /**
   * Passes a value through every callback of a filter in priority order and
   * resolves to the final value. Callbacks may be async. A callback that
   * throws, rejects or returns undefined leaves the value as it was.
   */
  async applyFilters<T>(name: string, value: T, ...args: unknown[]): Promise<T> {
    let current = value
    for (const entry of this.snapshot(this.filters, name)) {
      if (!entry.active) continue
      try {
        let result = entry.fn(current, ...args)
        if (isThenable(result)) result = await result
        if (result !== undefined) current = result as T
      } catch (error) {
        this.report(entry, name, 'filter', error)
      }
    }
    return current
  }

  /**
   * The synchronous filter pipeline, for code that renders. A callback that
   * returns a promise is reported and skipped.
   */
  applyFiltersSync<T>(name: string, value: T, ...args: unknown[]): T {
    let current = value
    for (const entry of this.snapshot(this.filters, name)) {
      if (!entry.active) continue
      try {
        const result = entry.fn(current, ...args)
        if (isThenable(result)) {
          // Observe the promise so a rejection is not left unhandled.
          Promise.resolve(result).catch(() => undefined)
          throw new Error('The ' + name + ' filter runs synchronously and cannot return a promise.')
        }
        if (result !== undefined) current = result as T
      } catch (error) {
        this.report(entry, name, 'filter', error)
      }
    }
    return current
  }

  /** Removes every action and filter one plugin registered. Returns the count. */
  removeAllForPlugin(owner: string): number {
    let removed = 0
    const changed = new Set<string>()
    for (const table of [this.actions, this.filters]) {
      for (const name of [...table.keys()]) {
        const count = this.remove(table, name, entry => entry.owner === owner, false)
        if (count > 0) {
          removed += count
          changed.add(name)
        }
      }
    }
    if (removed) this.options.onChange?.([...changed])
    return removed
  }

  /** The number of callbacks a plugin has registered. */
  countForPlugin(owner: string): number {
    let count = 0
    for (const table of [this.actions, this.filters]) {
      for (const entries of table.values()) count += entries.filter(entry => entry.owner === owner).length
    }
    return count
  }

  /** The callbacks one plugin has registered, for the Plugin Inspector. */
  listForPlugin(owner: string): { name: string; kind: HookKind; priority: number }[] {
    const found: { name: string; kind: HookKind; priority: number }[] = []
    for (const [table, kind] of [[this.actions, 'action'], [this.filters, 'filter']] as const) {
      for (const [name, entries] of table) {
        for (const entry of entries) if (entry.owner === owner) found.push({ name, kind, priority: entry.priority })
      }
    }
    return found
  }

  private add(table: Map<string, Entry[]>, name: string, fn: HookCallback, priority: number, owner: string) {
    if (typeof name !== 'string' || !name.trim()) throw new TypeError('A hook name is required.')
    if (typeof fn !== 'function') throw new TypeError('The callback for ' + name + ' must be a function.')
    if (typeof priority !== 'number' || !Number.isFinite(priority)) {
      throw new TypeError('The priority for ' + name + ' must be a finite number.')
    }
    const entry: Entry = { owner, fn, priority, order: this.sequence++, active: true }
    const entries = table.get(name) ?? []
    // Insert after every callback of the same or a lower priority.
    let index = entries.length
    while (index > 0 && entries[index - 1].priority > priority) index--
    table.set(name, [...entries.slice(0, index), entry, ...entries.slice(index)])
    this.options.onChange?.([name])
    if (owner !== coreOwner && !KNOWN_HOOKS.has(name)) {
      unknownSink({ owner, hook: name, kind: table === this.actions ? 'action' : 'filter' })
    }
    return () => { this.remove(table, name, candidate => candidate === entry) }
  }

  private remove(table: Map<string, Entry[]>, name: string, match: (entry: Entry) => boolean, notify = true): number {
    const entries = table.get(name)
    if (!entries) return 0
    const kept = entries.filter(entry => {
      if (!match(entry)) return true
      // A dispatch that is already running skips callbacks removed meanwhile.
      entry.active = false
      return false
    })
    const removed = entries.length - kept.length
    if (!removed) return 0
    if (kept.length) table.set(name, kept)
    else table.delete(name)
    if (notify) this.options.onChange?.([name])
    return removed
  }

  private snapshot(table: Map<string, Entry[]>, name: string): readonly Entry[] {
    return table.get(name) ?? []
  }

  private report(entry: Entry, hook: string, kind: HookKind, error: unknown) {
    try {
      this.options.onError?.({ owner: entry.owner, hook, kind, error })
    } catch {
      // An error handler must not break the dispatch either.
    }
  }
}

/**
 * Runs export:before for one export. It is a filter: a callback may return
 * the payload changed, or false, null or { cancel: true } to stop the export.
 * Callbacks added with addAction are told too, as they were before
 * export:before became a filter; they cannot change or stop anything.
 * Resolves to null when the export was cancelled.
 */
export async function applyExportBefore<T extends object>(hooks: Hooks, initial: T): Promise<(T & { cancel?: boolean }) | null> {
  const filtered = await hooks.applyFilters<(T & { cancel?: boolean }) | false | null>('export:before', { ...initial })
  if (!filtered || typeof filtered !== 'object' || filtered.cancel) return null
  if (hooks.hasAction('export:before')) await hooks.doAction('export:before', { ...filtered })
  return filtered
}
