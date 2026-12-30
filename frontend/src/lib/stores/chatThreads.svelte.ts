// Chat threads kept in SQLite: the threads of each project,
// the active one, its messages in pages, and the sub-agent tasks it started.
// Edzet stores every message of a thread turn itself; this store reads them
// back, follows chat:changed and chat:subagent, and shows a turn at once while
// its stored copy is on the way.
import { chat, Relation, onChatChanged, onChatSubagent, type ChatChanged, type EditableMessage, type Message, type MessagePage, type Subagent, type SubagentChanged, type Thread, type ThreadSettings } from '../api/chat'
import { errorMessage } from '../api/errors'
import { ai, type ChatRequest, type ChatAttachment, type ChatMessage } from '../api/ai'
import { hooks } from '../plugins/core.svelte'
import { providerById, providerLabel } from '../ai/providers'
import { DEFAULT_SKILL_MODE, defaultManualSkills, normalizeSkillMode, type SkillMode, type SkillSelection } from '../ai/skillsManager'
import { collectLegacyChats, legacyBatches, legacyHandled, pendingLegacyChats } from '../chat/legacyImport'
import { isLive, subagentStatus, upsertSubagent } from '../chat/subagentState'
import { assistant, type Activity } from './assistant.svelte'
import type { SkillInfo } from '../api/skills'
import { BROWSER_WORKSPACE_MODE } from '../modeOpen'
import { workspaceMode } from './mode.svelte'
import { skillsManager } from './skillsManager.svelte'
import { studio } from './workspace.svelte'

export interface ChatScope { projectId: string; documentId: string }

/** Scope shared by all unlinked (cross-folder / standalone) chat threads. */
export const UNLINKED_SCOPE: ChatScope = { projectId: '', documentId: '' }

/** One message as the chat shows it. */
export interface ChatEntry {
  id: string
  seq: number
  role: 'user' | 'assistant'
  text: string
  files?: { name: string; kind: string }[]
  /** Plugin context attached to a user message, by label. Known only in the session that sent it. */
  contexts?: string[]
  activity?: Activity[]
  /** Measured thinking seconds by activity index. */
  thoughts?: (number | null)[]
  error?: string
  harness?: string
  model?: string
  /** Epoch milliseconds. */
  at?: number
  runId?: string
  /** `wake` for the turn that continued a chat after its sub-agents finished. */
  origin?: string
  /** Shown from this session until Edzet's stored copy arrives. */
  local?: boolean
}

export interface ThreadMessages {
  /** Oldest first. */
  items: ChatEntry[]
  /** Pages to older messages; empty once the first message is loaded. */
  nextCursor: string
  loaded: boolean
  loading: boolean
  loadingOlder: boolean
  error: string
}

/** Settings of a chat: taken from its thread, or kept for the thread the first message creates. */
export interface ChatSettings {
  skillMode: SkillMode
  skills: SkillSelection
  subagentsEnabled: boolean
}

export interface ScopeState {
  /** Empty for a new chat that has no thread yet. */
  activeThreadId: string
  loaded: boolean
  loading: boolean
  error: string
  draft: Partial<ChatSettings>
}

const PAGE = 50
const activeKey = 'edzet.chat.active.v1'
const importedKey = 'edzet.chat.imported.v1'
const localPrefix = 'local:'

export function isChildThread(thread: Thread) {
  return thread.relation === Relation.RelationSubagent || !!thread.parentThreadId
}

export function isUnlinkedThread(thread: Pick<Thread, 'id' | 'projectId'> | undefined) {
  return !!thread && !thread.projectId && !isLocalThread(thread.id)
}

// Reuse the old folder key. A file is context for one turn, never part of chat identity.
export const scopeKey = (scope: ChatScope) => JSON.stringify([scope.projectId, ''])
/** A chat with no folder to store it in lives in memory only. */
export const isLocalThread = (threadId: string) => threadId.startsWith(localPrefix)

export interface DefaultSkillsOptions {
  documentKind?: string
  workspaceCoreMode?: string
  availableSkills?: Pick<SkillInfo, 'name' | 'enabled' | 'defaultFor'>[]
}

/** Resolves the effective document kind for a chat scope (document kind, or workspace mode for folder chats). */
export function resolveScopeKind(scope: ChatScope, options?: Pick<DefaultSkillsOptions, 'documentKind' | 'workspaceCoreMode'>): string {
  if (scope.documentId) {
    if (options?.documentKind !== undefined) return options.documentKind
    return studio.documents.find(doc => doc.id === scope.documentId)?.kind ?? ''
  }
  if (options?.workspaceCoreMode === undefined && workspaceMode.current === BROWSER_WORKSPACE_MODE) {
    return 'browser'
  }
  const core = options?.workspaceCoreMode ?? workspaceMode.core
  if (core === 'presentations' || core === 'slides') return 'presentation'
  if (core === 'spreadsheets' || core === 'sheets') return 'spreadsheet'
  if (core === 'designs' || core === 'design') return 'design'
  if (core === 'canvases' || core === 'canvas') return 'canvas'
  return ''
}

/** Preselects enabled skills whose `defaultFor` includes the scope's document kind. */
export function defaultSkillsForScope(scope: ChatScope, options?: DefaultSkillsOptions): SkillSelection {
  const kind = resolveScopeKind(scope, options)
  if (!kind) return defaultManualSkills()
  const skills = options?.availableSkills ?? skillsManager.available
  const matched = skills.filter(skill => skill.enabled && skill.defaultFor?.includes(kind)).map(skill => skill.name)
  return matched.length ? [...new Set(matched)] : defaultManualSkills()
}

const newDraft = (scope?: ChatScope): ChatSettings => ({
  skillMode: DEFAULT_SKILL_MODE,
  skills: scope ? defaultSkillsForScope(scope) : defaultManualSkills(),
  subagentsEnabled: true,
})
const emptyMessages = (): ThreadMessages => ({ items: [], nextCursor: '', loaded: false, loading: false, loadingOlder: false, error: '' })
const recency = (thread: Thread) => thread.lastMessageAt || thread.updatedAt || thread.createdAt || ''

function readJSON<T>(key: string, fallback: T): T {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(key) ?? 'null')
    return value && typeof value === 'object' ? value as T : fallback
  } catch { return fallback }
}

function writeJSON(key: string, value: unknown) {
  try { localStorage.setItem(key, JSON.stringify(value)) } catch { /* Kept for this session only. */ }
}

/** Stored activity arrives as a JSON array (or its text) in the shape the chat shows. */
export function storedActivity(raw: unknown): Activity[] {
  let value = raw
  if (typeof raw === 'string') {
    try { value = JSON.parse(raw) } catch { return [] }
  }
  if (!Array.isArray(value)) return []
  return value.flatMap((item): Activity[] => {
    if (!item || typeof item !== 'object') return []
    if (item.kind === 'thinking') return typeof item.text === 'string' && item.text ? [{ kind: 'thinking', text: item.text }] : []
    if ((item.kind !== 'mcp' && item.kind !== 'tool') || typeof item.toolName !== 'string' || !item.toolName) return []
    return [{
      kind: item.kind, callId: typeof item.callId === 'string' ? item.callId : '', toolName: item.toolName,
      arguments: typeof item.arguments === 'string' ? item.arguments : '',
      // Nothing stored is still running.
      status: item.status === 'Failed' ? 'Failed' : 'Done',
    }]
  })
}

function storedThoughts(raw: unknown): (number | null)[] | undefined {
  let value = raw
  if (typeof raw === 'string') {
    try { value = JSON.parse(raw) } catch { return undefined }
  }
  if (!Array.isArray(value) || !value.length) return undefined
  return value.map(item => typeof item === 'number' && Number.isFinite(item) ? item : null)
}

/** A friendly name for a stored model id, falling back to the provider's name. */
export function modelLabel(harness: string | undefined, model: string | undefined): string {
  if (!harness) return model ?? ''
  const known = model ? assistant.models[harness]?.find(item => item.id === model)?.label : ''
  return known || model || providerLabel(harness) || harness
}

export interface QueuedMessage extends Pick<ChatRequest, 'scope' | 'skillNames' | 'skillMode' | 'subagentsEnabled'> {
  id: string
  text: string
  attachments: ChatAttachment[]
  contexts: { id: number; label: string; text: string }[]
  harness: string
  model: string
  effort: string
  createdAt: number
}

function history(messages: readonly ChatEntry[]): ChatMessage[] {
  const encoder = new TextEncoder()
  const recent: ChatMessage[] = []
  let bytes = 0
  for (const { role, text } of [...messages].reverse()) {
    if (!text.trim()) continue
    bytes += encoder.encode(text).length
    if (bytes > 1 << 20) break
    recent.push({ role, text })
  }
  return recent.reverse()
}

class ChatThreads {
  /** Every thread this session has seen, by id. */
  threads = $state<Record<string, Thread>>({})
  scopes = $state<Record<string, ScopeState>>({})
  messages = $state<Record<string, ThreadMessages>>({})
  /** Sub-agent tasks by the thread that started them, in start order. */
  subagents = $state<Record<string, Subagent[]>>({})
  /** Sub-agent task IDs currently being cancelled (optimistic + post-RPC settling). */
  cancellingSubagents = $state<Record<string, boolean>>({})
  /** The live run of a thread, by thread id. */
  runs = $state<Record<string, string>>({})
  /** Measured thinking seconds of this session's runs, by run id. */
  durations = $state<Record<string, (number | null)[]>>({})
  /** Whether the chat sidebar shows the thread or one of its sub-agent threads. */
  chatView = $state<'thread' | 'child'>('thread')
  inspectedChildId = $state('')
  inspectedTaskId = $state('')
  /** Whether the chat sidebar is viewing an unlinked (cross-folder) chat. */
  unlinkedActive = $state(false)
  /** Counts every stored change, so open lists know to read again. */
  revision = $state(0)

  private connections = 0
  private disconnect: (() => void) | undefined
  private scopeLoads = new Map<string, number>()
  private freshDrafts = new Set<string>()
  private imports = new Map<string, Promise<void>>()
  private finishing = new Set<string>()
  /** Single-flight `refreshLatest` promises per thread so `chat:changed` and `finishRun` never double-fetch. */
  private refreshing = new Map<string, Promise<void>>()
  private refreshQueued = new Set<string>()
  /** Threads whose sub-agent list has already been loaded in full. */
  private subagentsLoaded = new Set<string>()
  /** Cached parsed entries keyed by `threadId` -> (`message.id` -> raw signature + entry) to avoid re-parsing unchanged activity JSON. */
  private parsedEntries = new Map<string, Map<string, {
    seq: number; role: string; text: string; origin: string; activity: unknown; thoughts: unknown; error: string; status: string; entry: ChatEntry
  }>>()
  /** What a user message looked like when it was sent with plugin context, by run id. */
  private sent = new Map<string, { text: string; contexts: string[] }>()
  /** Bounded reconcile timers for sub-agent cancellations whose process takes longer than CancelSubagent's wait. */
  private cancelTimers = new Map<string, ReturnType<typeof setTimeout>>()

  /** Starts following chat:changed and chat:subagent. Returns the matching stop. */
  connect(onRemote?: (thread: Thread) => void) {
    if (this.connections++ === 0) {
      const changed = onChatChanged(event => void this.changed(event, onRemote))
      const subagent = onChatSubagent(event => this.taskChanged(event))
      this.disconnect = () => { changed(); subagent() }
    }
    return () => {
      if (--this.connections > 0) return
      this.disconnect?.()
      this.disconnect = undefined
      for (const timer of this.cancelTimers.values()) clearTimeout(timer)
      this.cancelTimers.clear()
    }
  }

  // Scopes and threads

  /** Threads of one scope the chat can switch to: no sub-agent threads, none archived, newest first. */
  threadsFor(scope: ChatScope): Thread[] {
    return Object.values(this.threads).filter(thread => thread.relation === Relation.RelationChat && !isChildThread(thread) && !thread.archivedAt
      && thread.projectId === scope.projectId && !isLocalThread(thread.id))
      .sort((a, b) => recency(b).localeCompare(recency(a)))
  }

  private scopeState(scope: ChatScope): ScopeState {
    const key = scopeKey(scope)
    // Assign first, then read through $state. Mutating the raw initializer
    // after an await leaves Chat stuck on its initial loading state.
    this.scopes[key] ??= { activeThreadId: '', loaded: false, loading: false, error: '', draft: {} }
    return this.scopes[key]
  }

  activeThread(scope: ChatScope): Thread | undefined {
    const id = this.scopes[scopeKey(scope)]?.activeThreadId
    return id ? this.threads[id] : undefined
  }

  settings(scope: ChatScope): ChatSettings {
    const thread = this.activeThread(scope)
    if (thread) {
      return { skillMode: normalizeSkillMode(thread.skillMode), skills: thread.skillNames ?? null, subagentsEnabled: thread.subagentsEnabled }
    }
    // Before the first send the editor may have opened a file, or skills may
    // have finished loading. Explicit choices always survive a file switch.
    return { ...newDraft(scope), ...this.scopes[scopeKey(scope)]?.draft }
  }

  /** Reads the threads of a scope (folder or unlinked) and picks the chat to show. Safe to call on every scope change. */
  async loadScope(scope: ChatScope) {
    const key = scopeKey(scope)
    const state = this.scopeState(scope)
    if (state.loaded || state.loading) {
      if (state.activeThreadId) void this.openThread(state.activeThreadId)
      return
    }
    const unlinked = !scope.projectId
    const token = (this.scopeLoads.get(key) ?? 0) + 1
    this.scopeLoads.set(key, token)
    state.loading = true
    state.error = ''
    try {
      if (!unlinked) await this.importLegacy(scope.projectId)
      const page = await chat.ListThreads({
        projectId: scope.projectId, documentId: '', unlinked, allDocuments: true, query: '',
        includeSubagents: false, includeArchived: false, cursor: '', limit: PAGE,
      })
      if (this.scopeLoads.get(key) !== token) return
      for (const thread of page.items ?? []) this.threads[thread.id] = thread
      const remembered = readJSON<Record<string, string>>(activeKey, {})[key]
      // The selected chat may be older than the first page of project history.
      if (remembered && !this.threads[remembered]) {
        try {
          const thread = await chat.GetThread(remembered)
          if (this.scopeLoads.get(key) !== token) return
          if (thread.projectId === scope.projectId) this.threads[thread.id] = thread
        } catch { /* Deleted or unavailable: pick the newest chat below. */ }
      }
      const restored = this.threads[remembered]
      if (!state.activeThreadId && !this.freshDrafts.has(key) && restored?.projectId === scope.projectId && !restored.archivedAt && isChildThread(restored)) {
        state.loaded = true
        this.setActive(restored)
        return
      }
      const listed = this.threadsFor(scope)
      // A chat started while the list was loading (or an explicit fresh draft) stays active.
      if (!state.activeThreadId && !this.freshDrafts.has(key)) {
        state.activeThreadId = (listed.find(thread => thread.id === remembered) ?? listed[0])?.id ?? ''
      }
      state.loaded = true
      if (state.activeThreadId) void this.openThread(state.activeThreadId)
    } catch (cause) {
      if (this.scopeLoads.get(key) === token) state.error = errorMessage(cause)
    } finally {
      if (this.scopeLoads.get(key) === token) state.loading = false
    }
  }

  private remember(scope: ChatScope, threadId: string) {
    const saved = readJSON<Record<string, string>>(activeKey, {})
    const key = scopeKey(scope)
    delete saved[key]
    if (threadId && !isLocalThread(threadId)) saved[key] = threadId
    // Keep the newest 200 projects.
    writeJSON(activeKey, Object.fromEntries(Object.entries(saved).slice(-200)))
  }

  /** Shows a thread in its own scope and loads what it needs. */
  setActive(thread: Thread) {
    const scope = { projectId: thread.projectId, documentId: thread.documentId }
    const state = this.scopeState(scope)
    this.freshDrafts.delete(scopeKey(scope))
    this.threads[thread.id] = thread
    this.closeInspector()
    if (isChildThread(thread)) {
      const parentId = thread.parentThreadId || this.taskForChild(thread.id)?.parentThreadId
      this.chatView = 'child'
      this.inspectedChildId = thread.id
      state.activeThreadId = parentId || thread.id
      this.remember(scope, parentId || '')
      if (parentId) return this.resolveParent(thread, parentId)
      return
    }
    state.activeThreadId = thread.id
    this.remember(scope, thread.id)
    void this.openThread(thread.id)
  }

  private async resolveParent(child: Thread, parentId: string) {
    const state = this.scopeState(child)
    try {
      const parent = this.threads[parentId] ?? await chat.GetThread(parentId)
      if (parent.projectId !== child.projectId || state.activeThreadId !== parentId) return
      this.threads[parentId] = parent
      void this.loadMessages(parentId)
      await this.loadSubagents(parentId)
      const task = this.inspected
      if (task?.childThreadId === child.id && isLive(task)) void this.followChild(task)
    } catch (cause) {
      if (state.activeThreadId === parentId) state.error = errorMessage(cause)
    }
  }

  /** Starts a new chat in a scope. Its thread is created with the first message or saved history edit. */
  newChat(scope: ChatScope) {
    const key = scopeKey(scope)
    const state = this.scopeState(scope)
    this.freshDrafts.add(key)
    // When leaving an active thread, carry its skills and sub-agent choices
    // forward. For a brand-new draft, preserve only explicit user overrides so
    // default skills are not prematurely frozen to [] before skills load.
    if (this.activeThread(scope)) {
      state.draft = { ...this.settings(scope) }
    }
    const previous = state.activeThreadId
    state.activeThreadId = ''
    if (previous && isLocalThread(previous)) {
      this.clearQueue(previous)
      delete this.threads[previous]
      delete this.messages[previous]
    }
    this.closeInspector()
    this.remember(scope, '')
  }

  /** Enters unlinked (cross-folder / standalone) mode with a fresh draft chat. */
  startUnlinkedChat() {
    this.unlinkedActive = true
    this.newChat(UNLINKED_SCOPE)
  }

  /** Returns from unlinked mode to the currently open folder's chat. */
  exitUnlinked() {
    this.unlinkedActive = false
  }

  /** The thread a message goes to, creating it from the scope's draft settings when there is none. */
  async ensureThread(scope: ChatScope, run: { harness: string; model: string; effort: string }): Promise<Thread> {
    const key = scopeKey(scope)
    const state = this.scopeState(scope)
    const active = state.activeThreadId ? this.threads[state.activeThreadId] : undefined
    if (active) return active
    const draft = this.settings(scope)
    const unlinked = !scope.projectId
    const thread = await chat.CreateThread({
      projectId: scope.projectId, documentId: '', unlinked, title: '', skillMode: draft.skillMode,
      skillNames: draft.skills, subagentsEnabled: draft.subagentsEnabled, ...run,
    })
    this.freshDrafts.delete(key)
    this.threads[thread.id] = thread
    this.messages[thread.id] = { ...emptyMessages(), loaded: true }
    this.subagents[thread.id] ??= []
    // A phone turn may have selected another conversation during CreateThread.
    if (state.activeThreadId) return thread
    state.activeThreadId = thread.id
    this.remember(scope, thread.id)
    return thread
  }

  /** Replaces a thread's conversation history with human-authored turns and resets provider sessions. */
  async replaceHistory(threadId: string, messages: EditableMessage[]): Promise<Message[]> {
    const stored = await chat.ReplaceHistory(threadId, messages) ?? []
    this.parsedEntries.delete(threadId)
    this.messages[threadId] = {
      items: stored.map(message => this.entry(message, threadId)),
      nextCursor: '',
      loaded: true,
      loading: false,
      loadingOlder: false,
      error: '',
    }
    try {
      const updated = await chat.GetThread(threadId)
      this.threads[threadId] = updated
    } catch { /* chat:changed will sync metadata if GetThread is unavailable. */ }
    this.revision++
    return stored
  }

  /** Changes the skills or sub-agent setting of a scope's chat, or of the chat it has not started yet. */
  async updateSettings(scope: ChatScope, patch: Partial<ChatSettings>) {
    const state = this.scopeState(scope)
    const thread = this.activeThread(scope)
    if (!thread) {
      state.draft = { ...state.draft, ...patch }
      return
    }
    // Shown at once; the stored thread follows, or the earlier value returns.
    const before = { skillMode: thread.skillMode, skillNames: thread.skillNames, subagentsEnabled: thread.subagentsEnabled }
    if (patch.skillMode !== undefined) thread.skillMode = patch.skillMode
    if (patch.skills !== undefined) thread.skillNames = patch.skills
    if (patch.subagentsEnabled !== undefined) thread.subagentsEnabled = patch.subagentsEnabled
    if (isLocalThread(thread.id)) return
    const settings: ThreadSettings = {
      ...(patch.skillMode !== undefined && { skillMode: patch.skillMode }),
      ...(patch.skills !== undefined && { setSkillNames: true, skillNames: patch.skills }),
      ...(patch.subagentsEnabled !== undefined && { subagentsEnabled: patch.subagentsEnabled }),
    }
    try {
      this.threads[thread.id] = await chat.UpdateSettings(thread.id, settings)
    } catch (cause) {
      const current = this.threads[thread.id]
      if (current) Object.assign(current, before)
      throw cause
    }
  }

  async rename(threadId: string, title: string) {
    const thread = await chat.RenameThread(threadId, title)
    this.threads[thread.id] = thread
    return thread
  }

  async archive(threadId: string, archived: boolean) {
    const thread = await chat.ArchiveThread(threadId, archived)
    this.threads[thread.id] = thread
    if (archived) this.leave(thread.id)
    return thread
  }

  async remove(threadId: string) {
    const result = await chat.DeleteThread(threadId)
    this.forget(threadId)
    return result
  }

  /** Scopes showing a thread that is gone or archived move to their next chat. */
  private leave(threadId: string) {
    const thread = this.threads[threadId]
    for (const [key, state] of Object.entries(this.scopes)) {
      if (state.activeThreadId !== threadId) continue
      let scope: ChatScope
      try {
        const [projectId, documentId] = JSON.parse(key) as [string, string]
        scope = { projectId, documentId }
      } catch { continue }
      const next = this.threadsFor(scope).find(item => item.id !== threadId)
      state.draft = thread ? { skillMode: normalizeSkillMode(thread.skillMode), skills: thread.skillNames ?? null, subagentsEnabled: thread.subagentsEnabled } : state.draft
      state.activeThreadId = next?.id ?? ''
      this.remember(scope, state.activeThreadId)
      if (next) void this.openThread(next.id)
      this.closeInspector()
    }
  }

  private forget(threadId: string) {
    this.clearQueue(threadId)
    this.leave(threadId)
    const inspected = this.inspected
    if (inspected && (inspected.parentThreadId === threadId || inspected.childThreadId === threadId)) this.closeInspector()
    for (const task of this.subagents[threadId] ?? []) {
      this.clearCancelPoll(task.taskId)
      delete this.cancellingSubagents[task.taskId]
      delete this.threads[task.childThreadId]
      delete this.messages[task.childThreadId]
      this.parsedEntries.delete(task.childThreadId)
      this.subagentsLoaded.delete(task.childThreadId)
    }
    delete this.threads[threadId]
    delete this.messages[threadId]
    delete this.subagents[threadId]
    this.parsedEntries.delete(threadId)
    this.subagentsLoaded.delete(threadId)
    this.refreshQueued.delete(threadId)
  }

  // Messages

  private entry(message: Message, threadId?: string): ChatEntry {
    const cache = threadId ? this.parsedEntries.get(threadId) : undefined
    const cached = cache?.get(message.id)
    const rawError = message.error ?? ''
    const rawStatus = message.status ?? ''
    const rawOrigin = message.origin ?? ''
    if (cached && cached.seq === message.seq && cached.role === message.role && cached.text === message.text
      && cached.origin === rawOrigin
      && cached.activity === message.activity && cached.thoughts === message.thoughts
      && cached.error === rawError && cached.status === rawStatus) {
      return cached.entry
    }
    const role = message.role === 'user' ? 'user' : 'assistant'
    const at = Date.parse(message.createdAt)
    const sent = role === 'user' && message.runId ? this.sent.get(message.runId) : undefined
    const activity = role === 'assistant' ? storedActivity(message.activity) : []
    const thoughts = storedThoughts(message.thoughts)
    const error = rawError || (rawStatus === 'cancelled' ? 'Stopped' : '')
    const result: ChatEntry = {
      id: message.id, seq: message.seq, role, text: sent ? sent.text : message.text,
      ...(sent && { contexts: sent.contexts }),
      ...(message.attachments?.length && { files: message.attachments.map(({ name, kind }) => ({ name, kind })) }),
      ...(activity.length && { activity }),
      ...(thoughts && { thoughts }),
      ...(error && { error }),
      ...(message.harness && { harness: message.harness }),
      ...(message.model && { model: message.model }),
      ...(Number.isFinite(at) && { at }),
      ...(message.runId && { runId: message.runId }),
      ...(rawOrigin && { origin: rawOrigin }),
    }
    if (threadId) {
      let threadCache = cache
      if (!threadCache) this.parsedEntries.set(threadId, threadCache = new Map())
      threadCache.set(message.id, {
        seq: message.seq, role: message.role, text: message.text, origin: rawOrigin, activity: message.activity,
        thoughts: message.thoughts, error: rawError, status: rawStatus, entry: result,
      })
    }
    return result
  }

  /** Puts the newest stored page over what is loaded, keeping older pages and unsent local turns. */
  private merge(threadId: string, page: MessagePage, replace = false) {
    this.messages[threadId] ??= emptyMessages()
    const state = this.messages[threadId]
    const fresh = (page.items ?? []).map(message => this.entry(message, threadId)).reverse()
    if (replace) {
      state.items = fresh
      state.nextCursor = page.nextCursor ?? ''
      state.loaded = true
      return
    }
    // A slower initial read must not replace a newer terminal reply.
    const lastSeq = fresh.at(-1)?.seq ?? 0
    if (state.items.some(entry => !entry.local && entry.seq > lastSeq)) return
    const firstSeq = fresh[0]?.seq ?? Infinity
    const older = state.items.filter(entry => !entry.local && entry.seq < firstSeq)
    const stored = new Set(fresh.filter(entry => entry.runId).map(entry => entry.role + ':' + entry.runId))
    const local = state.items.filter(entry => entry.local && !(entry.runId && stored.has(entry.role + ':' + entry.runId)))
    const nextItems = [...older, ...fresh, ...local]
    const unchanged = nextItems.length === state.items.length
      && nextItems.every((item, idx) => item === state.items[idx])
    if (!unchanged) state.items = nextItems
    if (!older.length) state.nextCursor = page.nextCursor ?? ''
    state.loaded = true
  }

  /** Refresh tasks on first entry, even if a background event already populated part of the list. */
  async openThread(threadId: string) {
    if (!threadId || isLocalThread(threadId)) return
    const thread = this.threads[threadId] ?? await chat.GetThread(threadId).catch(() => undefined)
    if (thread && isChildThread(thread)) return this.setActive(thread)
    if (!this.subagentsLoaded.has(threadId) || !this.subagents[threadId] || !this.messages[threadId]?.loaded) {
      void this.loadSubagents(threadId)
    }
    await this.loadMessages(threadId)
  }

  /** Reading an inspector transcript must never change the selected conversation. */
  async loadMessages(threadId: string) {
    if (!threadId || isLocalThread(threadId)) return
    this.messages[threadId] ??= emptyMessages()
    const state = this.messages[threadId]
    if (state.loaded || state.loading) return
    state.loading = true
    state.error = ''
    try {
      this.merge(threadId, await chat.ListMessages(threadId, '', PAGE))
    } catch (cause) {
      state.error = errorMessage(cause)
    } finally {
      state.loading = false
    }
  }

  /** Reads the newest page again after Edzet stored a message, coalescing overlapping calls. */
  async refreshLatest(threadId: string, queueIfBusy = false, replace = false) {
    const state = this.messages[threadId]
    if (!state || isLocalThread(threadId)) return
    const inFlight = this.refreshing.get(threadId)
    if (inFlight) {
      if (queueIfBusy) this.refreshQueued.add(threadId)
      return inFlight
    }
    const run = (async () => {
      try {
        this.merge(threadId, await chat.ListMessages(threadId, '', PAGE), replace)
        state.error = ''
        const activeRunId = this.runs[threadId]
        if (activeRunId && state.items.some(entry => !entry.local && entry.role === 'assistant' && entry.runId === activeRunId)) {
          void assistant.reconcile(activeRunId)
        }
      } catch (cause) {
        state.error = errorMessage(cause)
      } finally {
        this.refreshing.delete(threadId)
        if (this.refreshQueued.delete(threadId) && this.messages[threadId]) {
          void this.refreshLatest(threadId, false, replace)
        }
      }
    })()
    this.refreshing.set(threadId, run)
    return run
  }

  /** Prepends the page before the oldest loaded message. Resolves true when messages were added. */
  async loadOlder(threadId: string) {
    const state = this.messages[threadId]
    if (!state?.loaded || !state.nextCursor || state.loadingOlder || isLocalThread(threadId)) return false
    state.loadingOlder = true
    try {
      const page = await chat.ListMessages(threadId, state.nextCursor, PAGE)
      const known = new Set(state.items.map(entry => entry.id))
      const older = (page.items ?? []).map(message => this.entry(message, threadId)).reverse().filter(entry => !known.has(entry.id))
      state.items = [...older, ...state.items]
      state.nextCursor = page.nextCursor ?? ''
      state.error = ''
      return older.length > 0
    } catch (cause) {
      state.error = errorMessage(cause)
      return false
    } finally {
      state.loadingOlder = false
    }
  }

  // Queued drafts retain their original document and settings across navigation.
  queues = $state<Record<string, QueuedMessage[]>>({})
  editingQueued = new Map<string, string>()
  queuePaused = $state<Record<string, boolean>>({})
  queueError = $state<Record<string, string>>({})
  starting = $state<Record<string, boolean>>({})
  private localSessions = new Map<string, string>()

  enqueue(id: string, item: QueuedMessage) {
    this.queues[id] ??= []
    this.queues[id].push(item)
  }

  updateQueued(id: string, itemId: string, text: string) {
    const item = this.queues[id]?.find(entry => entry.id === itemId)
    if (item && (text.trim() || item.attachments.length || item.contexts.length)) item.text = text.trim()
  }

  moveQueued(id: string, from: number, to: number) {
    const items = this.queues[id]
    if (items?.[from] && items[to]) items.splice(to, 0, items.splice(from, 1)[0])
  }

  removeQueued(id: string, itemId: string) {
    const items = this.queues[id]
    const index = items?.findIndex(entry => entry.id === itemId)
    if (index >= 0) items.splice(index, 1)
    if (!items?.length) this.clearQueue(id)
  }

  clearQueue(id: string) {
    this.editingQueued.delete(id)
    delete this.queues[id]
    delete this.queuePaused[id]
    delete this.queueError[id]
  }

  popNextQueued(id: string) {
    if (this.runs[id] || this.starting[id] || this.queuePaused[id]) return
    // Never send the old draft out from under an open inline editor.
    if (this.editingQueued.has(id) && this.editingQueued.get(id) === this.queues[id]?.[0]?.id) {
      this.queuePaused[id] = true
      return
    }
    const item = this.queues[id]?.shift()
    if (!this.queues[id]?.length) this.clearQueue(id)
    return item
  }

  resumeQueue(id: string) {
    if (this.runs[id] || this.starting[id]) return
    delete this.queuePaused[id]
    return this.drain(id)
  }

  private async drain(id: string) {
    const item = this.popNextQueued(id)
    if (!item) return
    try {
      await this.sendMessage(id, item)
    } catch (cause) {
      if (!this.threads[id]) return
      this.queues[id] ??= []
      this.queues[id].unshift(item)
      this.queuePaused[id] = true
      this.queueError[id] = errorMessage(cause)
    }
  }

  async steerQueued(id: string, itemId: string) {
    const item = this.queues[id]?.find(entry => entry.id === itemId)
    if (!item || !this.runs[id] || this.starting[id]) return
    try {
      await this.sendMessage(id, item, true)
      this.removeQueued(id, itemId)
    } catch (cause) {
      this.queueError[id] = errorMessage(cause)
    }
  }

  private async steerChat(request: ChatRequest) {
    const { harness, model, scope, threadId } = request
    if (request.message && hooks.hasFilter('ai:prompt')) {
      const filtered = await hooks.applyFilters('ai:prompt', request.message,
        { kind: 'chat', action: 'chat', harness, model, documentId: scope.documentId })
      if (typeof filtered === 'string' && filtered.trim()) request.message = filtered
    }
    const id = await ai.SteerChat(request)
    assistant.attach(id, { origin: 'wake', harness, model, scope, threadId: threadId ?? '' })
    return id
  }

  async sendMessage(threadId: string, item: QueuedMessage, steer = false) {
    const thread = this.threads[threadId]
    const previous = this.runs[threadId]
    if (!thread || this.starting[threadId] || (previous && !steer)) throw new Error('Chat is unavailable or busy.')
    this.starting[threadId] = true
    delete this.queueError[threadId]
    try {
      const { text, contexts, attachments, scope, harness, model, effort, skillNames, skillMode, subagentsEnabled } = item
      const message = contexts.length
        ? contexts.map(chip => 'Context from ' + chip.label + ':\n' + chip.text).join('\n\n') + (text ? '\n\n' + text : '')
        : text
      const local = isLocalThread(threadId)
      // Local chats have no backend thread key for SteerChat to interrupt.
      if (local && previous) {
        await assistant.stop(previous)
        if (assistant.runs[previous] && !assistant.runs[previous].settled) throw new Error('Wait for Chat to stop and try again.')
      }
      const request: ChatRequest = {
        scope, harness, model, effort, message, attachments, skillMode, skillNames,
        ...(local
          ? { sessionId: this.localSessions.get(threadId + ':' + harness) ?? '',
              history: providerById(harness)?.history ? history(this.messages[threadId]?.items ?? []) : [] }
          : { sessionId: '', history: [], threadId, subagentsEnabled }),
      }
      const id = previous && !local ? await this.steerChat(request) : await assistant.startChat(request)
      this.beginRun(thread, id, {
        text, sentText: message, files: attachments.map(({ name, kind }) => ({ name, kind })),
        contexts: contexts.map(chip => chip.label), harness, model,
      })
      if (previous) void this.finishRun(threadId, previous)
    } catch (cause) {
      if (this.queues[threadId]?.length) this.queuePaused[threadId] = true
      throw cause
    } finally {
      delete this.starting[threadId]
    }
  }

  async runScheduleNow(threadId: string, scheduleId: string) {
    const thread = this.threads[threadId]
    if (!thread || this.runs[threadId] || this.starting[threadId]) throw new Error('Wait for this chat to finish or stop it first.')
    this.starting[threadId] = true
    try {
      const schedule = thread.schedule
      const id = await ai.RunScheduleNow(scheduleId)
      assistant.attach(id, {
        origin: 'wake', harness: schedule?.harness || thread.harness, model: schedule?.model || thread.model, threadId,
        scope: { projectId: thread.projectId, documentId: schedule?.documentId ?? thread.documentId },
      })
      this.runs[threadId] = id
      void this.refreshLatest(threadId, true)
    } finally {
      delete this.starting[threadId]
    }
  }

  // Runs

  /** A turn started: the user's message shows at once and the run streams in its thread. */
  beginRun(thread: Thread, runId: string, message: {
    text: string; sentText: string; files: { name: string; kind: string }[]; contexts: string[]; harness: string; model: string
  }) {
    this.messages[thread.id] ??= { ...emptyMessages(), loaded: true }
    const state = this.messages[thread.id]
    if (message.contexts.length) this.sent.set(runId, { text: message.text, contexts: message.contexts })
    state.items = [...state.items, {
      id: 'local:user:' + runId, seq: Number.MAX_SAFE_INTEGER, role: 'user', text: message.text, runId, at: Date.now(), local: true,
      ...(message.files.length && { files: message.files }),
      ...(message.contexts.length && { contexts: message.contexts }),
    }]
    const known = this.threads[thread.id]
    if (known) {
      known.harness = message.harness
      known.model = message.model
      if (!known.title) known.title = message.sentText.replace(/\s+/g, ' ').trim().slice(0, 80)
    }
    this.runs[thread.id] = runId
  }

  measure(runId: string, index: number, seconds: number) {
    const thoughts = [...(this.durations[runId] ?? [])]
    thoughts[index] = seconds
    this.durations[runId] = Array.from(thoughts, value => value ?? null)
  }

  /**
   * A thread's run ended (or a newer one replaced it): read its stored reply,
   * keep what streamed when none was stored, and let the run go.
   */
  async finishRun(threadId: string, runId: string) {
    if (this.finishing.has(runId)) return
    this.finishing.add(runId)
    let drain = false
    try {
      const inFlight = this.refreshing.get(threadId)
      if (inFlight) await inFlight
      const hasStoredReply = () => !!this.messages[threadId]?.items.some(
        entry => !entry.local && entry.runId === runId && entry.role === 'assistant',
      )
      if (!hasStoredReply()) await this.refreshLatest(threadId)
      const state = this.messages[threadId]
      const live = assistant.runs[runId]
      if (state?.loaded && live?.settled && !state.items.some(entry => entry.runId === runId && entry.role === 'assistant')) {
        const error = live.error || (live.status === 'cancelled' ? 'Stopped' : '')
        if (live.text || error || live.activity.length) {
          const thread = this.threads[threadId]
          state.items = [...state.items, {
            id: 'local:assistant:' + runId, seq: Number.MAX_SAFE_INTEGER, role: 'assistant', text: live.text, runId, at: Date.now(), local: true,
            activity: $state.snapshot(live.activity) as Activity[],
            ...(error && { error }),
            ...(thread?.harness && { harness: thread.harness }),
            ...(thread?.model && { model: thread.model }),
          }]
        }
      }
    } finally {
      if (this.runs[threadId] === runId) {
        const result = assistant.runs[runId]
        delete this.runs[threadId]
        if (result?.sessionId && isLocalThread(threadId)) {
          this.localSessions.set(threadId + ':' + (this.threads[threadId]?.harness ?? ''), result.sessionId)
        }
        // Steering owns the transition until its replacement is registered.
        if (!this.starting[threadId] && this.queues[threadId]?.length) {
          if (result?.settled && result.status === 'done' && !result.stopRequested) drain = true
          else this.queuePaused[threadId] = true
        }
      }
      assistant.release(runId)
      this.finishing.delete(runId)
    }
    if (drain) await this.drain(threadId)
  }

  // Sub-agents

  async loadSubagents(parentThreadId: string) {
    if (!parentThreadId || isLocalThread(parentThreadId)) return
    try {
      const listed = await chat.ListSubagents(parentThreadId) ?? []
      let tasks = this.subagents[parentThreadId] ?? []
      for (const task of listed) tasks = upsertSubagent(tasks, task)
      this.subagents[parentThreadId] = tasks
      this.subagentsLoaded.add(parentThreadId)
    } catch {
      this.subagents[parentThreadId] ??= []
    }
  }

  subagent(taskId: string): Subagent | undefined {
    if (!taskId) return undefined
    for (const tasks of Object.values(this.subagents)) {
      const task = tasks.find(item => item.taskId === taskId)
      if (task) return task
    }
    return undefined
  }

  private taskForChild(childId: string) {
    for (const tasks of Object.values(this.subagents)) {
      const task = tasks.find(item => item.childThreadId === childId)
      if (task) return task
    }
  }

  get inspected(): Subagent | undefined {
    if (this.chatView !== 'child') return
    if (this.inspectedChildId) {
      return this.taskForChild(this.inspectedChildId)
    }
    return this.subagent(this.inspectedTaskId)
  }

  /** Opens a sub-agent's thread in the chat sidebar. */
  inspect(taskId: string) {
    const task = this.subagent(taskId)
    if (!task) return
    this.inspectedChildId = ''
    this.inspectedTaskId = taskId
    this.chatView = 'child'
    if (task.childThreadId) void this.loadMessages(task.childThreadId)
    if (isLive(task)) void this.followChild(task)
  }

  closeInspector() {
    this.chatView = 'thread'
    this.inspectedChildId = ''
    this.inspectedTaskId = ''
  }

  /** Whether cancellation has been requested for a live sub-agent task. */
  isCancellingSubagent(task: Pick<Subagent, 'taskId' | 'status' | 'cancelledBy'>): boolean {
    return isLive(task) && (Boolean(this.cancellingSubagents[task.taskId]) || Boolean(task.cancelledBy))
  }

  private clearCancelPoll(taskId: string) {
    const timer = this.cancelTimers.get(taskId)
    if (timer !== undefined) {
      clearTimeout(timer)
      this.cancelTimers.delete(taskId)
    }
  }

  private pollCancelledSubagent(taskId: string, remaining = 15) {
    this.clearCancelPoll(taskId)
    if (remaining <= 0) {
      delete this.cancellingSubagents[taskId]
      return
    }
    const timer = setTimeout(() => {
      this.cancelTimers.delete(taskId)
      const known = this.subagent(taskId)
      if (known && !isLive(known)) {
        delete this.cancellingSubagents[taskId]
        return
      }
      void chat.GetSubagent(taskId).then(fresh => {
        if (fresh?.taskId) this.taskChanged(fresh)
        if (!fresh || !isLive(fresh)) {
          delete this.cancellingSubagents[taskId]
          return
        }
        this.pollCancelledSubagent(taskId, remaining - 1)
      }).catch(() => {
        this.pollCancelledSubagent(taskId, remaining - 1)
      })
    }, 1200)
    ;(timer as { unref?: () => void })?.unref?.()
    this.cancelTimers.set(taskId, timer)
  }

  async cancelSubagent(taskId: string) {
    if (!taskId || this.cancellingSubagents[taskId]) return
    const known = this.subagent(taskId)
    const prevCancelledBy = known?.cancelledBy
    this.cancellingSubagents[taskId] = true
    if (known && isLive(known)) {
      this.subagents[known.parentThreadId] = upsertSubagent(
        this.subagents[known.parentThreadId] ?? [],
        { ...known, cancelledBy: known.cancelledBy || 'user' },
      )
      const liveChild = known.childRunId ? assistant.runs[known.childRunId] : undefined
      if (liveChild && !liveChild.settled) liveChild.stopRequested = true
    }
    try {
      const updated = await chat.CancelSubagent(taskId)
      if (updated?.taskId) {
        const next = isLive(updated) && !updated.cancelledBy ? { ...updated, cancelledBy: 'user' } : updated
        this.taskChanged(next)
        if (isLive(next)) {
          if (next.childRunId) void ai.CancelRun(next.childRunId).catch(() => undefined)
          this.pollCancelledSubagent(taskId)
        } else {
          this.clearCancelPoll(taskId)
          delete this.cancellingSubagents[taskId]
        }
      } else {
        this.clearCancelPoll(taskId)
        delete this.cancellingSubagents[taskId]
      }
    } catch (cause) {
      // Reconcile DB state in case the sub-agent already finished or its run ended before cancel landed.
      const fresh = await chat.GetSubagent(taskId).catch(() => undefined)
      if (fresh?.taskId && !isLive(fresh)) {
        this.taskChanged(fresh)
        this.clearCancelPoll(taskId)
        delete this.cancellingSubagents[taskId]
        return
      }
      const fallbackRunId = fresh?.childRunId || known?.childRunId
      if (fallbackRunId) {
        await ai.CancelRun(fallbackRunId).catch(() => undefined)
        const afterFallback = await chat.GetSubagent(taskId).catch(() => undefined)
        if (afterFallback?.taskId && !isLive(afterFallback)) {
          this.taskChanged(afterFallback)
          this.clearCancelPoll(taskId)
          delete this.cancellingSubagents[taskId]
          return
        }
      }
      this.clearCancelPoll(taskId)
      delete this.cancellingSubagents[taskId]
      const current = this.subagent(taskId)
      if (current && isLive(current) && !prevCancelledBy && (!fresh || !fresh.cancelledBy)) {
        this.subagents[current.parentThreadId] = (this.subagents[current.parentThreadId] ?? [])
          .map(item => item.taskId === taskId ? { ...item, cancelledBy: '' } : item)
      }
      throw cause
    }
  }

  /** Cancels every live sub-agent task of a parent thread in parallel. */
  async cancelAllSubagents(parentThreadId: string) {
    const live = (this.subagents[parentThreadId] ?? []).filter(task => isLive(task) && !this.cancellingSubagents[task.taskId])
    if (!live.length) return
    const results = await Promise.allSettled(live.map(task => this.cancelSubagent(task.taskId)))
    const rejected = results.find((res): res is PromiseRejectedResult => res.status === 'rejected')
    if (rejected) throw rejected.reason
  }

  /** Streams a live sub-agent's run, on the scope of the chat that started it. */
  private async followChild(task: Subagent) {
    if (!task.childRunId || assistant.runs[task.childRunId]) return
    try {
      const parent = this.threads[task.parentThreadId] ?? await chat.GetThread(task.parentThreadId)
      // The task may have ended while its chat was read.
      const current = this.subagent(task.taskId) ?? task
      if (!isLive(current)) return
      assistant.attach(task.childRunId, {
        origin: 'subagent', parentThreadId: task.parentThreadId, harness: task.harness, model: task.model, threadId: task.childThreadId,
        scope: { projectId: parent.projectId, documentId: parent.documentId },
      })
    } catch { /* The stored thread still shows the result. */ }
  }

  private taskChanged(task: Subagent | SubagentChanged) {
    if (!task?.taskId || !task.parentThreadId) return
    this.subagents[task.parentThreadId] = upsertSubagent(this.subagents[task.parentThreadId] ?? [], task)
    const current = this.subagent(task.taskId) ?? task
    if (isLive(current)) {
      void this.followChild(current)
      return
    }
    this.clearCancelPoll(current.taskId)
    delete this.cancellingSubagents[current.taskId]
    if (current.childThreadId) void this.refreshLatest(current.childThreadId)
    if (current.childRunId) {
      assistant.settleExternally(current.childRunId, subagentStatus(current), current.error)
      assistant.release(current.childRunId)
    }
  }

  // Events

  private latestRemote = ''

  private async changed(event: ChatChanged, onRemote?: (thread: Thread) => void) {
    if (event?.operation === 'remote' && event.runId) this.latestRemote = event.runId
    if (!event?.threadId) return
    this.revision++
    if (event.operation === 'deleted') {
      this.forget(event.threadId)
      return
    }
    let thread: Thread
    try {
      thread = await chat.GetThread(event.threadId)
    } catch {
      return
    }
    const known = this.threads[thread.id]
    const archivedNow = !!thread.archivedAt && !known?.archivedAt
    this.threads[thread.id] = thread
    if (archivedNow) this.leave(thread.id)
    if (event.operation === 'messages') {
      void this.refreshLatest(thread.id, true, !event.runId)
    } else if ((event.operation === 'wake' || event.operation === 'remote') && event.runId
      && thread.relation === Relation.RelationChat && thread.projectId === event.projectId && !thread.archivedAt) {
      // Attach even when Chat was collapsed. GetRun recovers events emitted before this notification.
      const previous = this.runs[thread.id]
      if (previous && previous !== event.runId) void this.finishRun(thread.id, previous)
      assistant.attach(event.runId, {
        origin: event.operation, harness: thread.harness, model: thread.model, threadId: thread.id,
        scope: { projectId: thread.projectId, documentId: event.documentId },
      })
      this.runs[thread.id] = event.runId
      if (event.operation === 'remote' && event.runId === this.latestRemote) {
        onRemote?.(thread)
      } else void this.loadSubagents(thread.id)
    }
  }

  // Chats saved in localStorage by earlier versions

  /** Imports a project's localStorage chats once. The storage keys are left in place. */
  importLegacy(projectId: string) {
    if (!projectId) return Promise.resolve()
    const running = this.imports.get(projectId)
    if (running) return running
    const request = this.runImport(projectId).catch(() => {
      // Tried again the next time the folder's chat opens.
      this.imports.delete(projectId)
    })
    this.imports.set(projectId, request)
    return request
  }

  private async runImport(projectId: string) {
    let storage: Storage
    try { storage = localStorage } catch { return }
    const saved = readJSON<string[]>(importedKey, [])
    const handled = new Set(Array.isArray(saved) ? saved.filter(key => typeof key === 'string') : [])
    const pending = pendingLegacyChats(collectLegacyChats(storage), projectId, handled)
    for (const batch of legacyBatches(pending)) {
      const result = await chat.ImportLegacyChats(batch)
      for (const item of result.items ?? []) if (legacyHandled(item.outcome)) handled.add(item.sourceKey)
      writeJSON(importedKey, [...handled])
    }
  }
}

export const chatThreads = new ChatThreads()
