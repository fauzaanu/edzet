// AI presence: which paragraphs of the open document an AI run is reading or
// writing right now, and which documents it holds locked against human edits.
// The assistant store feeds it run starts, MCP tool activity and run ends; the
// editor and the page render it as an emerald glow.
import { AFTERGLOW_MS, MIN_VISIBLE_MS, callTarget, changedBlocks, refBlocks, matchingBlocks, type ItemRef, type PresenceMode } from '../ai/presence'
import type { LiveAction } from '../ai/liveAction'
import { isOrchestrationTool } from '../ai/toolActivity'
import { markdownBlocks, markdownReferences, richContext } from '../markdown'
import { editor } from './editor.svelte'

export type { PresenceMode } from '../ai/presence'

export interface AgentTarget {
  key: string
  runId: string
  projectId: string
  threadId: string
  documentId: string
  browserDocumentId?: string
  tabId?: string
  title?: string
  kind?: string
  toolName: string
  mode: PresenceMode
  harness: string
  item?: ItemRef
  refs?: [string, string][]
  index?: number
  updatedAt: number
}

const followKey = 'edzet.chat.followAgent'
function readFollow() {
  try { return localStorage.getItem(followKey) !== 'false' } catch { return true }
}

export interface PresenceRun {
  threadId?: string
  parentThreadId?: string
  isSubagent?: boolean
  latestTarget?: AgentTarget
  pending?: Record<string, string[]>
  startedAt: number
  id: string
  kind: 'chat' | 'inline'
  harness: string
  scope: { projectId: string; documentId: string }
  /** Documents this run has written through Edzet tools. */
  written: string[]
  live: boolean
}

interface Pulse {
  key: string
  runId: string
  documentId: string
  mode: PresenceMode
  /** Block texts (see blockKey) the call works on; empty means the whole page. */
  blocks: string[]
  /** The slide or sheet a presentation or spreadsheet call touches. */
  item?: ItemRef
  started: number
  until: number
}

/** The slide or sheet the AI last used in an open item, for the view to follow. */
export interface Focus {
  manual?: boolean
  key: string
  runId: string
  item: ItemRef
}

export interface FollowRequest {
  key: string
  projectId: string
  documentId: string
  created: boolean
  design?: boolean
}

interface Action {
  runId?: string
  mode?: PresenceMode
  key: string
  projectId: string
  until: number
  documentId?: string
  focus?: Focus
}

export interface Glow {
  blocks: Map<string, PresenceMode>
  page: PresenceMode | null
}

const none: Glow = { blocks: new Map(), page: null }

function splitBlocks(body: string) {
  const text = body.replace(/\r\n?/g, '\n')
  // The open document's layout decides how its blocks split, as on the canvas.
  const rich = richContext(editor.draft?.document.layout, 'auto')
  return markdownBlocks(text, markdownReferences(text), rich).map(block => block.raw)
}

class Presence {
  runs = $state<Record<string, PresenceRun>>({})
  private pulses = $state<Pulse[]>([])
  private now = $state(Date.now())
  private timer: ReturnType<typeof setTimeout> | undefined
  request = $state<FollowRequest | null>(null)
  private actions = $state<Action[]>([])
  private latestTarget = ''

  followEnabled = $state(readFollow())

  setFollowEnabled(enabled: boolean) {
    this.followEnabled = enabled
    if (!enabled) {
      this.request = null
      if (!this.blockRequest?.manual) this.blockRequest = null
      this.latestTarget = ''
      for (const action of this.actions) if (!action.focus?.manual) action.focus = undefined
    }
    try { localStorage.setItem(followKey, String(enabled)) } catch { /* Session only. */ }
  }

  toggleFollow() { this.setFollowEnabled(!this.followEnabled) }

  activeRuns() {
    return Object.values(this.runs).filter(run => run.live && run.kind === 'chat').map(run => ({
      ...run, projectId: run.scope.projectId, threadId: run.threadId ?? '',
      documentId: run.latestTarget?.documentId || run.scope.documentId,
      updatedAt: run.latestTarget?.updatedAt ?? run.startedAt,
    })).sort((a, b) => b.updatedAt - a.updatedAt)
  }

  workingProjects() {
    const projects = new Map<string, number>()
    for (const { projectId } of this.activeRuns()) projects.set(projectId, (projects.get(projectId) ?? 0) + 1)
    return projects
  }

  latestTargetForProject(projectId: string) {
    return this.activeRuns().find(run => run.projectId === projectId && run.latestTarget)?.latestTarget
  }

  latestTargetForRun(runId: string) { return this.runs[runId]?.latestTarget }

  recordBrowserTarget(projectId: string, documentId: string, title?: string, tabId?: string) {
    // Native tab events carry project and file IDs but no run ID.
    const candidates = this.activeRuns().filter(run => run.projectId === projectId)
    const run = candidates.find(run => run.latestTarget?.toolName.startsWith('edzet_browser_') && !run.latestTarget.browserDocumentId)
      ?? candidates.find(run => run.latestTarget?.browserDocumentId === documentId)
      ?? (candidates.length === 1 ? candidates[0] : undefined)
    if (!run) return
    const call = run.latestTarget?.toolName.startsWith('edzet_browser_') ? run.latestTarget : undefined
    this.runs[run.id].latestTarget = {
      key: call?.key ?? '', runId: run.id, projectId, threadId: run.threadId,
      documentId, browserDocumentId: documentId, tabId, title, kind: 'browser',
      toolName: call?.toolName ?? 'edzet_browser_open', mode: call?.mode ?? 'read',
      harness: run.harness, updatedAt: Date.now(),
    }
  }

  // Track dispatch independently of navigation. A late result may finish a
  // write but must never take the view back to an earlier call.
  follow(event: LiveAction, activeProjectId: string | null) {
    if (isOrchestrationTool(event.toolName)) return
    const { callId: key, toolName, runId = '' } = event
    const run = this.runs[runId]
    const projectId = event.scope.projectId ?? run?.scope.projectId ?? ''
    const navigate = this.followEnabled && !!activeProjectId && event.scope.projectId === activeProjectId
    const target = callTarget(toolName, event.arguments ?? '')
    const isBrowser = toolName.startsWith('edzet_browser_') && !toolName.includes('annotation')
    if (event.status === 'Running') {
      const id = target.documents.at(-1)?.id
      if (run) run.latestTarget = {
        key, runId, projectId, threadId: run.threadId ?? '', documentId: id ?? '',
        title: target.created?.title, kind: target.created?.kind ?? target.kind,
        toolName, mode: target.mode, harness: run.harness, item: target.item,
        refs: target.refs, index: target.blockIndex, updatedAt: Date.now(),
      }
      if (navigate || target.mode === 'write') {
        this.actions.push({ key, projectId, runId, mode: target.mode, until: Infinity, documentId: id,
          focus: navigate && target.item ? { key, runId, item: target.item } : undefined })
      }
      if (!navigate) return
      if (isBrowser) {
        if (event.toolName !== 'edzet_browser_status') {
          this.latestTarget = key
          this.request = null
        }
        return
      }
      if (target.created || toolName === 'edzet_get_revision' || toolName === 'edzet_batch' || toolName.includes('annotation')) this.latestTarget = key
      if (!id || toolName === 'edzet_get_revision') return
      this.latestTarget = key
      this.request = { key, projectId, documentId: id, created: false, design: toolName.endsWith('_document_design') }
      if (target.refs || target.blockIndex !== undefined) {
        this.blockRequest = { key, documentId: id, refs: target.refs, index: target.blockIndex }
      }
      return
    }

    const action = this.actions.find(action => action.key === key && action.runId === runId)
    const id = event.scope.documentId || action?.documentId || target.documents.at(-1)?.id
    if (event.status === 'Done') {
      const created = /^edzet_(create_|import_|duplicate_|apply_template)/.test(toolName)
      const mode = action?.mode ?? target.mode
      if (id && run && (mode === 'write' || created || toolName === 'edzet_browser_clip_to_canvas')
          && !run.written.includes(id)) run.written.push(id)
      if (run?.latestTarget?.key === key) {
        const latest = run.latestTarget
        latest.updatedAt = Date.now()
        if (id && (!latest.browserDocumentId || toolName === 'edzet_browser_clip_to_canvas')) {
          latest.documentId = id
          latest.browserDocumentId = undefined
        }
        if (target.item) latest.item = target.item
      }
      if (action && id && navigate && this.followEnabled && action.projectId === projectId) {
        action.documentId = id
        if (target.item && this.latestTarget === key) action.focus = { key, runId, item: target.item }
        if (event.scope.documentId && this.latestTarget === key) this.request = { key, projectId, documentId: id, created }
      }
    }
    if (event.status === 'Failed' && this.request?.key === key) this.request = null
    if (!action) return
    action.until = Date.now() + MIN_VISIBLE_MS
    this.schedule()
  }

  blockRequest = $state<{ key: string; documentId: string; refs?: [string, string][]; index?: number; manual?: boolean } | null>(null)

  revealBlocks(target: AgentTarget) {
    const key = 'blocks:' + Date.now()
    const { projectId, documentId, refs, index } = target
    this.actions.push({ key, projectId, until: Date.now() + MIN_VISIBLE_MS })
    this.blockRequest = { key, documentId, refs, index, manual: true }
    this.schedule()
  }

  start(id: string, kind: PresenceRun['kind'], harness: string, scope: PresenceRun['scope'],
    thread: Pick<PresenceRun, 'threadId' | 'parentThreadId' | 'isSubagent'> = {}) {
    this.runs[id] = { ...thread, startedAt: Date.now(), id, kind, harness, scope: { projectId: scope.projectId ?? '', documentId: scope.documentId ?? '' }, written: [], live: true }
  }

  focus(documentId: string | undefined): Focus | undefined {
    if (!documentId) return
    return this.actions.filter(action => action.documentId === documentId).at(-1)?.focus
  }

  /** Directs an open presentation, spreadsheet, or canvas view to reveal a specific target without AI glow. */
  revealItem(projectId: string, documentId: string, item: ItemRef) {
    if (!projectId || !documentId) return
    const key = 'reveal:' + documentId + ':' + Date.now() + ':' + Math.random().toString(36).slice(2, 6)
    this.actions.push({
      key,
      projectId,
      documentId,
      until: Date.now() + MIN_VISIBLE_MS,
      focus: { key, runId: '', item, manual: true },
    })
    this.schedule()
  }

  /** Slides or sheets glowing in an open item right now. */
  items(documentId: string | undefined): { mode: PresenceMode; item: ItemRef }[] {
    if (!documentId) return []
    const now = this.now
    return this.pulses.filter(pulse => pulse.documentId === documentId && pulse.item && pulse.until > now)
      .map(pulse => ({ mode: pulse.mode, item: pulse.item! }))
  }

  /** The app handled (or dropped) a follow request. */
  settle(key: string) {
    if (this.request?.key === key) this.request = null
  }

  /** The run finished, failed, was cancelled or lost its connection: unlock and fade its glow. */
  end(id: string) {
    delete this.runs[id]
    if (this.actions.some(action => action.runId === id && action.until === Infinity)) {
      this.actions = this.actions.filter(action => action.runId !== id || action.until !== Infinity)
    }
    const now = Date.now()
    let updatedPulses = false
    for (const pulse of this.pulses) {
      if (pulse.runId === id && pulse.until === Infinity) {
        pulse.until = Math.max(pulse.started + MIN_VISIBLE_MS, now + AFTERGLOW_MS)
        updatedPulses = true
      }
    }
    if (updatedPulses || this.pulses.length || this.actions.length) this.schedule()
  }

  /** Records one Edzet MCP call event (Running, then Done or Failed). */
  observe(id: string, event: { callId: string; toolName: string; arguments: string; status: 'Running' | 'Done' | 'Failed' }) {
    const run = this.runs[id]
    if (!run) return
    // Sub-agent and chat-thread tools work on chats: no glow, no held document, nothing to follow.
    if (isOrchestrationTool(event.toolName)) return
    const key = id + ':' + event.callId
    const now = Date.now()
    const target = callTarget(event.toolName, event.arguments)
    if (event.status === 'Running' && target.mode === 'write') {
      run.pending ??= {}
      run.pending[key] = target.documents.map(doc => doc.id)
    } else if (event.status !== 'Running') {
      const ids = run.pending?.[key] ?? (target.mode === 'write' ? target.documents.map(doc => doc.id) : [])
      if (event.status === 'Done') for (const doc of ids) if (!run.written.includes(doc)) run.written.push(doc)
      if (run.pending) delete run.pending[key]
    }
    const existing = this.pulses.find(pulse => pulse.key === key)
    if (existing) {
      if (event.status !== 'Running') existing.until = Math.max(existing.started + MIN_VISIBLE_MS, now + AFTERGLOW_MS)
      this.schedule()
      return
    }
    const open = editor.draft?.document
    if (!open || !run.live) return
    const named = target.documents.find(document => document.id === open.id)
    let blocks: string[]
    if (named && target.kind) {
      // A slide or sheet call glows its item and the canvas, never Markdown blocks.
      blocks = []
    } else if (named) {
      blocks = target.refs ? refBlocks(open.body, splitBlocks(open.body), target.refs)
        : named.body === undefined ? [] : changedBlocks(splitBlocks(open.body), splitBlocks(named.body))
    } else if (target.query) {
      blocks = matchingBlocks(splitBlocks(open.body), target.query)
      if (!blocks.length && run.scope.documentId !== open.id) return
    } else if (!target.documents.length && !target.created && run.scope.documentId === open.id) {
      blocks = []
    } else {
      return
    }
    this.pulses.push({
      key, runId: id, documentId: open.id, mode: target.mode, blocks, ...(named && target.item && { item: target.item }), started: now,
      until: event.status === 'Running' ? Infinity : now + MIN_VISIBLE_MS,
    })
    this.schedule()
  }

  /**
   * The open document reloaded with outside text while an AI run works on it:
   * glow the blocks the AI changed, from the before and after text.
   */
  reloaded(documentId: string, before: string, after: string) {
    const run = this.locking(documentId)[0]
    if (!run || before === after) return
    const now = Date.now()
    this.pulses.push({
      key: run.id + ':reload:' + now, runId: run.id, documentId, mode: 'write',
      blocks: changedBlocks(splitBlocks(before), splitBlocks(after)), started: now, until: now + MIN_VISIBLE_MS + AFTERGLOW_MS,
    })
    this.schedule()
  }

  /** Chat runs holding a document read-only: in-flight or successful writes only. */
  locking(documentId: string | undefined): PresenceRun[] {
    if (!documentId) return []
    return Object.values(this.runs).filter(run => run.live && run.kind === 'chat'
      && (run.written.includes(documentId)
        || Object.values(run.pending ?? {}).some(ids => ids.includes(documentId))
        || this.actions.some(action => action.runId === run.id && action.until === Infinity
          && action.mode === 'write' && action.documentId === documentId)))
  }

  /** File cards follow the scope captured at send time and each file the run
   * writes. Switching the open editor never transfers a live run to another file. */
  workingFiles(projectId: string | null | undefined) {
    const files = new Map<string, PresenceRun>()
    for (const run of Object.values(this.runs)) {
      if (!run.live || (run.scope.projectId && run.scope.projectId !== projectId)) continue
      for (const id of [run.scope.documentId, ...run.written]) {
        if (id && run.startedAt < (files.get(id)?.startedAt ?? Infinity)) files.set(id, run)
      }
    }
    return files
  }

  glow(documentId: string | undefined): Glow {
    if (!documentId) return none
    const now = this.now
    const blocks = new Map<string, PresenceMode>()
    let page: PresenceMode | null = null
    for (const pulse of this.pulses) {
      if (pulse.documentId !== documentId || pulse.until <= now) continue
      if (!pulse.blocks.length) {
        if (page !== 'write') page = pulse.mode
        continue
      }
      for (const key of pulse.blocks) if (blocks.get(key) !== 'write') blocks.set(key, pulse.mode)
    }
    return { blocks, page }
  }

  /** Prunes faded pulses and wakes again at the next fade. */
  private schedule() {
    clearTimeout(this.timer)
    const now = Date.now()
    const expiredPulses = this.pulses.some(pulse => pulse.until <= now)
    if (expiredPulses) this.pulses = this.pulses.filter(pulse => pulse.until > now)
    if (expiredPulses || this.pulses.length) this.now = now
    const staleAction = (action: Action) =>
      action.until <= now || (action.until === Infinity && Boolean(action.runId) && !this.runs[action.runId!])
    if (this.actions.some(staleAction)) {
      this.actions = this.actions.filter(action => !staleAction(action))
    }
    if (this.blockRequest && !this.actions.some(action => action.key === this.blockRequest?.key)) this.blockRequest = null
    let next = Infinity
    for (const pulse of this.pulses) if (pulse.until < next) next = pulse.until
    for (const action of this.actions) if (action.until < next) next = action.until
    if (Number.isFinite(next)) this.timer = setTimeout(() => this.schedule(), Math.max(16, next - now + 4))
  }
}

export const presence = new Presence()
