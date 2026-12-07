// AI presence: which paragraphs of the open document an AI run is reading or
// writing right now, and which documents it holds locked against human edits.
// The assistant store feeds it run starts, MCP tool activity and run ends; the
// editor and the page render it as an emerald glow.
import { AFTERGLOW_MS, MIN_VISIBLE_MS, callTarget, changedBlocks, matchingBlocks, type PresenceMode } from '../ai/presence'
import { markdownBlocks, markdownReferences } from '../markdown'
import { editor } from './editor.svelte'

export type { PresenceMode } from '../ai/presence'

export interface PresenceRun {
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
  started: number
  until: number
}

export interface Glow {
  blocks: Map<string, PresenceMode>
  page: PresenceMode | null
}

const none: Glow = { blocks: new Map(), page: null }

function splitBlocks(body: string) {
  const text = body.replace(/\r\n?/g, '\n')
  return markdownBlocks(text, markdownReferences(text)).map(block => block.raw)
}

class Presence {
  runs = $state<Record<string, PresenceRun>>({})
  private pulses = $state<Pulse[]>([])
  private now = $state(Date.now())
  private timer: ReturnType<typeof setTimeout> | undefined

  start(id: string, kind: PresenceRun['kind'], harness: string, scope: PresenceRun['scope']) {
    this.runs[id] = { id, kind, harness, scope: { projectId: scope.projectId ?? '', documentId: scope.documentId ?? '' }, written: [], live: true }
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
    if (named) {
      blocks = named.body === undefined ? [] : changedBlocks(splitBlocks(open.body), splitBlocks(named.body))
    } else if (target.query) {
      blocks = matchingBlocks(splitBlocks(open.body), target.query)
      if (!blocks.length && run.scope.documentId !== open.id) return
    } else if (run.scope.documentId === open.id) {
      blocks = []
    } else {
      return
    }
    this.pulses.push({
      key, runId: id, documentId: open.id, mode: target.mode, blocks, started: now,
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
