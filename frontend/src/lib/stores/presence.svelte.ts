// AI presence: which paragraphs of the open document an AI run is reading or
// writing right now, and which documents it holds locked against human edits.
// The assistant store feeds it run starts, MCP tool activity and run ends; the
// editor and the page render it as an emerald glow.
import { AFTERGLOW_MS, MIN_VISIBLE_MS, callTarget, changedBlocks, refBlocks, createdMatch, followsCall, matchingBlocks, type ItemKind, type ItemRef, type PresenceMode } from '../ai/presence'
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

/** The slide or sheet the AI last wrote in an open item, for the view to follow. */
export interface Focus {
  key: string
  runId: string
  item: ItemRef
}

/** A chat run created or changed an item other than the open one. */
export interface FollowRequest {
  key: string
  runId: string
  documentId: string
  /** Set for an item the run created, so the view can say so. */
  created?: ItemKind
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
  /** Per open item, the slide or sheet a live run last wrote. */
  focusing = $state<Record<string, Focus>>({})
  /** The latest item a live chat run created or changed elsewhere, until the app handles it. */
  request = $state<FollowRequest | null>(null)
  /** While the app follows a run to another item, chat stays on the run's own scope. */
  chatScope = $state<PresenceRun['scope'] | null>(null)
  private creating: { key: string; runId: string; created: { kind: ItemKind; title?: string } }[] = []
  /** run:document pairs already followed (or the run's own scope), so each is followed once. */
  private followed = new Set<string>()

  start(id: string, kind: PresenceRun['kind'], harness: string, scope: PresenceRun['scope']) {
    this.runs[id] = { startedAt: Date.now(), id, kind, harness, scope: { projectId: scope.projectId ?? '', documentId: scope.documentId ?? '' }, written: [], live: true }
    if (scope.documentId) this.followed.add(id + ':' + scope.documentId)
  }

  focus(documentId: string | undefined): Focus | undefined {
    return documentId ? this.focusing[documentId] : undefined
  }

  /** Slides or sheets glowing in an open item right now. */
  items(documentId: string | undefined): { mode: PresenceMode; item: ItemRef }[] {
    if (!documentId) return []
    const now = this.now
    return this.pulses.filter(pulse => pulse.documentId === documentId && pulse.item && pulse.until > now)
      .map(pulse => ({ mode: pulse.mode, item: pulse.item! }))
  }

  /**
   * New documents appeared in the sidebar: the one a live chat run's create
   * call made becomes a follow request.
   */
  listed(appeared: readonly { id: string; kind?: string; title: string }[]) {
    if (!appeared.length) return
    for (const pending of [...this.creating]) {
      if (!this.runs[pending.runId]?.live) continue
      const match = createdMatch(pending.created, appeared)
      if (!match) continue
      this.creating = this.creating.filter(item => item !== pending)
      this.followed.add(pending.runId + ':' + match.id)
      // The run made this item: it stays held (locked and glowing) until the run ends.
      const written = this.runs[pending.runId].written
      if (!written.includes(match.id)) written.push(match.id)
      this.request = { key: pending.key, runId: pending.runId, documentId: match.id, created: pending.created.kind }
      return
    }
  }

  /** The app handled (or dropped) a follow request. */
  settle(key: string) {
    if (this.request?.key === key) this.request = null
  }

  /** The run finished, failed, was cancelled or lost its connection: unlock and fade its glow. */
  end(id: string) {
    delete this.runs[id]
    this.creating = this.creating.filter(item => item.runId !== id)
    for (const [documentId, focus] of Object.entries(this.focusing)) if (focus.runId === id) delete this.focusing[documentId]
    for (const key of this.followed) if (key.startsWith(id + ':')) this.followed.delete(key)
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
    if (event.status === 'Failed') this.creating = this.creating.filter(item => item.key !== key)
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
    if (run.live && run.kind === 'chat' && event.status !== 'Failed') {
      if (target.created) this.creating.push({ key, runId: id, created: target.created })
      else if (target.mode === 'write' && followsCall(event.toolName)) {
        const elsewhere = target.documents.find(document => document.id !== open?.id && !this.followed.has(id + ':' + document.id))
        if (elsewhere) {
          this.followed.add(id + ':' + elsewhere.id)
          this.request = { key, runId: id, documentId: elsewhere.id }
        }
      }
    }
    if (!open || !run.live) return
    const named = target.documents.find(document => document.id === open.id)
    if (named && target.item && target.mode === 'write') this.focusing[open.id] = { key, runId: id, item: target.item }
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

  /**
   * Live runs the top bar shows: chat runs holding the open item, inline runs on
   * it, and chat runs working in the open folder (a workspace chat, or one whose
   * item the user left). Empty only once every such run has ended.
   */
  working(documentId: string | undefined, projectId: string | null | undefined): PresenceRun[] {
    return Object.values(this.runs).filter(run => run.live && (
      (!!documentId && (run.scope.documentId === documentId || run.written.includes(documentId)))
      || (run.kind === 'chat' && !!projectId && run.scope.projectId === projectId)))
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
    const next = Math.min(...this.pulses.map(pulse => pulse.until))
    if (Number.isFinite(next)) this.timer = setTimeout(() => this.schedule(), Math.max(16, next - this.now + 4))
  }
}

export const presence = new Presence()
