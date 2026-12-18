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

export interface PresenceRun {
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

  // Only the desktop dispatch stream drives navigation. Chat history, run
  // recovery and a late completion must never take the view back in time.
  follow(event: LiveAction, projectId: string | null) {
    if (!projectId || (event.scope.projectId && event.scope.projectId !== projectId)) {
      if (event.status !== 'Running') this.actions = this.actions.filter(action => action.key !== event.callId)
      return
    }
    const key = event.callId
    const run = event.runId ? this.runs[event.runId] : undefined
    const isBrowser = event.toolName.startsWith('edzet_browser_') && !event.toolName.includes('annotation')
    if (event.status === 'Running') {
      const target = callTarget(event.toolName, event.arguments ?? '')
      const id = target.documents.at(-1)?.id
      this.actions.push({ key, projectId, until: Infinity,
        documentId: id, focus: target.item && { key, runId: event.runId ?? '', item: target.item } })
      if (isBrowser) {
        // The browser activation event owns the actual tab and native view.
        if (event.toolName !== 'edzet_browser_status' && event.toolName !== 'edzet_browser_engines') {
          this.latestTarget = key
          this.request = null
        }
        return
      }
      if (isOrchestrationTool(event.toolName)) return
      if (target.created || event.toolName === 'edzet_get_revision' || event.toolName === 'edzet_batch' || event.toolName.includes('annotation')) this.latestTarget = key
      if (!id || event.toolName === 'edzet_get_revision') return
      this.latestTarget = key
      this.request = { key, projectId, documentId: id, created: false, design: event.toolName.endsWith('_document_design') }
      if (target.mode === 'write' && run && !run.written.includes(id)) run.written.push(id)
      if (target.refs || target.blockIndex !== undefined) {
        this.blockRequest = { key, documentId: id, refs: target.refs, index: target.blockIndex }
      }
    } else {
      const action = this.actions.find(action => action.key === key)
      if (!action) return
      action.until = Date.now() + MIN_VISIBLE_MS
      const id = event.scope.documentId
      if (id && event.status === 'Done' && action.projectId === projectId) {
        action.documentId = id
        if (event.arguments) {
          const doneTarget = callTarget(event.toolName, event.arguments)
          if (doneTarget.item) {
            action.focus = { key, runId: event.runId ?? '', item: doneTarget.item }
          }
        }
        const created = /^edzet_(create_|import_|duplicate_|apply_template)/.test(event.toolName)
        if ((created || event.toolName === 'edzet_browser_clip_to_canvas') && run && !run.written.includes(id)) run.written.push(id)
        if (this.latestTarget === key) this.request = { key, projectId, documentId: id, created }
      }
      if (event.status === 'Failed' && this.request?.key === key) this.request = null
      this.schedule()
    }
  }

  blockRequest = $state<{ key: string; documentId: string; refs?: [string, string][]; index?: number } | null>(null)

  start(id: string, kind: PresenceRun['kind'], harness: string, scope: PresenceRun['scope']) {
    this.runs[id] = { startedAt: Date.now(), id, kind, harness, scope: { projectId: scope.projectId ?? '', documentId: scope.documentId ?? '' }, written: [], live: true }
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
      focus: { key, runId: '', item },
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
    const now = Date.now()
    for (const pulse of this.pulses) {
      if (pulse.runId === id && pulse.until === Infinity) pulse.until = Math.max(pulse.started + MIN_VISIBLE_MS, now + AFTERGLOW_MS)
    }
    this.schedule()
  }

  /** Records one Edzet MCP call event (Running, then Done or Failed). */
  observe(id: string, event: { callId: string; toolName: string; arguments: string; status: 'Running' | 'Done' | 'Failed' }) {
    const run = this.runs[id]
    if (!run) return
    // Sub-agent and chat-thread tools work on chats: no glow, no held document, nothing to follow.
    if (isOrchestrationTool(event.toolName)) return
    const key = id + ':' + event.callId
    const now = Date.now()
    const existing = this.pulses.find(pulse => pulse.key === key)
    if (existing) {
      if (event.status !== 'Running') existing.until = Math.max(existing.started + MIN_VISIBLE_MS, now + AFTERGLOW_MS)
      this.schedule()
      return
    }
    const target = callTarget(event.toolName, event.arguments)
    if (target.mode === 'write') {
      for (const document of target.documents) if (!run.written.includes(document.id)) run.written.push(document.id)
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
    } else if (run.scope.documentId === open.id) {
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
    const run = Object.values(this.runs).find(item => item.live && item.kind === 'chat'
      && (item.scope.documentId === documentId || item.written.includes(documentId)))
    if (!run || before === after) return
    const now = Date.now()
    this.pulses.push({
      key: run.id + ':reload:' + now, runId: run.id, documentId, mode: 'write',
      blocks: changedBlocks(splitBlocks(before), splitBlocks(after)), started: now, until: now + MIN_VISIBLE_MS + AFTERGLOW_MS,
    })
    this.schedule()
  }

  /** Chat runs holding a document read-only: scoped to it, or writing it. */
  locking(documentId: string | undefined): PresenceRun[] {
    if (!documentId) return []
    return Object.values(this.runs).filter(run => run.live && run.kind === 'chat'
      && (run.scope.documentId === documentId || run.written.includes(documentId)))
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
    this.now = Date.now()
    this.pulses = this.pulses.filter(pulse => pulse.until > this.now)
    this.actions = this.actions.filter(action => action.until > this.now)
    if (this.blockRequest && !this.actions.some(action => action.key === this.blockRequest?.key)) this.blockRequest = null
    const next = Math.min(...this.pulses.map(pulse => pulse.until), ...this.actions.map(action => action.until))
    if (Number.isFinite(next)) this.timer = setTimeout(() => this.schedule(), Math.max(16, next - this.now + 4))
  }
}

export const presence = new Presence()
