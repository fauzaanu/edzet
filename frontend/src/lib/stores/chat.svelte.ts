import { ai, onRunEvent, type Harness, type InlineRequest, type Model, type RunEvent, type Scope } from '../api/ai'
import { errorMessage } from '../api/errors'
import { emptyConversation, readChat, recentMessages, scopeKey, writeChat, type HarnessId, type Message } from '../ai/chatStorage'

export type Activity = { kind: 'thinking'; text: string } | {
  kind: 'mcp'; callId: string; toolName: string; arguments: string; status: 'Running' | 'Done' | 'Failed'
}
export const activeRun = (status: string) => status === 'queued' || status === 'running'

interface LiveRun {
  id: string
  status: string
  sequence: number
  text: string
  thinking: string
  activity: Activity[]
  error: string
  connectionError: string
  stopRequested: boolean
  settled: boolean
}

interface LiveChat {
  pending: boolean
  runId: string
  error: string
}

class Chat {
  data = $state(readChat())
  harness = $state<HarnessId>('codex')
  harnesses = $state<Harness[] | null>(null)
  detectionError = $state('')
  models = $state<Partial<Record<HarnessId, Model[]>>>({})
  drafts = $state<Record<string, string>>({})
  runs = $state<Record<string, LiveRun>>({})
  chats = $state<Record<string, LiveChat>>({})
  private chatOrigins = new Map<string, { key: string; harness: HarnessId }>()
  private discardedInlineRuns = new Set<string>()
  private syncs = new Map<string, Promise<void>>()
  private modelRequests = new Map<HarnessId, Promise<void>>()

  connect() {
    const unsubscribe = onRunEvent(event => {
      const run = this.runs[event.runId]
      if (!run || event.sequence <= run.sequence) return
      if (event.sequence === run.sequence + 1) this.consume(run, event)
      if (event.sequence > run.sequence || !activeRun(run.status)) void this.reconcile(run.id)
    })
    // Recover a missed final event even if the CLI produces no further events.
    const timer = setInterval(() => {
      for (const run of Object.values(this.runs)) {
        if (!run.settled) void this.reconcile(run.id)
      }
    }, 4000)
    return () => { unsubscribe(); clearInterval(timer) }
  }

  async detect() {
    this.detectionError = ''
    try {
      const list = await ai.ListHarnesses() ?? []
      if (this.harnesses === null && !list.some(item => item.id === this.harness && item.available)) {
        const first = list.find(item => item.available)
        if (first) this.harness = first.id as HarnessId
      }
      this.harnesses = list
    } catch (error) {
      this.detectionError = errorMessage(error)
    }
  }

  discover(id: HarnessId) {
    if (this.models[id]) return
    const pending = this.modelRequests.get(id)
    if (pending) return pending
    const request = (async () => {
      try {
        this.models[id] = (await ai.ListModels(id) ?? []).filter(model => model.id !== '')
      } catch {
        this.models[id] = []
      } finally {
        this.modelRequests.delete(id)
      }
    })()
    this.modelRequests.set(id, request)
    return request
  }

  selectedModel(id: HarnessId) {
    const stored = this.data.models[id]
    return this.models[id]?.some(item => item.id === stored) ? stored ?? '' : ''
  }

  setModel(id: HarnessId, model: string) {
    this.data.models[id] = model
    writeChat(this.data)
  }

  reset(key: string) {
    if (this.chats[key]?.pending) return
    for (const message of this.data.scopes[key]?.messages ?? []) {
      if (message.runId) delete this.runs[message.runId]
    }
    const previous = this.chats[key]?.runId
    if (previous) delete this.runs[previous]
    this.data.scopes[key] = emptyConversation()
    this.drafts[key] = ''
    delete this.chats[key]
    writeChat(this.data)
  }

  async send(scope: Scope) {
    const key = scopeKey(scope)
    const message = this.drafts[key]
    if (!message?.trim() || this.chats[key]?.pending) return
    const harness = this.harness
    const previous = this.chats[key]?.runId
    if (previous && !this.runs[previous]?.text) delete this.runs[previous]
    this.chats[key] = { pending: true, runId: '', error: '' }
    const turn = this.chats[key]
    try {
      const id = await ai.StartChat({
        scope, harness, message, model: this.selectedModel(harness),
        sessionId: this.data.scopes[key]?.sessions[harness] ?? '',
      })
      this.data.scopes[key] ??= emptyConversation()
      this.appendMessage(key, { role: 'user', text: message })
      if (this.drafts[key] === message) this.drafts[key] = ''
      writeChat(this.data)
      turn.runId = id
      this.chatOrigins.set(id, { key, harness })
      this.track(id)
    } catch (error) {
      turn.error = errorMessage(error)
      turn.pending = false
    }
  }

  async startInline(request: InlineRequest) {
    const id = await ai.StartInlineAction(request)
    this.track(id)
    return id
  }

  discardInline(id: string) {
    const run = this.runs[id]
    if (!run) return
    if (run.settled) delete this.runs[id]
    else {
      this.discardedInlineRuns.add(id)
      if (activeRun(run.status)) void this.stop(id)
    }
  }

  private track(id: string) {
    this.runs[id] = {
      id, sequence: 0, status: 'queued', text: '', thinking: '', activity: [],
      error: '', connectionError: '', stopRequested: false, settled: false,
    }
    void this.reconcile(id)
  }

  async stop(id: string) {
    const run = this.runs[id]
    if (!run || run.settled || run.stopRequested) return
    run.stopRequested = true
    try {
      await ai.CancelRun(id)
      await this.reconcile(id)
    } catch (error) {
      run.error = errorMessage(error)
      run.stopRequested = false
    }
  }

  reconcile(id: string) {
    const pending = this.syncs.get(id)
    if (pending) return pending
    const request = this.readRun(id).finally(() => this.syncs.delete(id))
    this.syncs.set(id, request)
    return request
  }

  private async readRun(id: string) {
    const run = this.runs[id]
    if (!run || run.settled) return
    try {
      const snapshot = await ai.GetRun(id)
      const events = snapshot.events ?? []
      if ((events.at(-1)?.sequence ?? 0) < run.sequence) return
      for (const event of events) if (event.sequence > run.sequence) this.consume(run, event)
      // Streaming snapshots can be truncated by the backend. GetRun returns the full reply.
      run.text = snapshot.text
      run.status = snapshot.status
      run.connectionError = ''
      this.saveSession(id, snapshot.sessionId)
      if (!activeRun(snapshot.status)) this.finish(run)
    } catch (error) {
      run.connectionError = errorMessage(error)
    }
  }

  private consume(run: LiveRun, event: RunEvent) {
    run.sequence = event.sequence
    if (event.kind === 'status') {
      run.status = event.status ?? run.status
      if (event.status === 'failed') run.error = event.text ?? 'AI run failed.'
    } else if (event.kind === 'response') {
      run.text = event.text ?? ''
    } else if (event.kind === 'session') {
      this.saveSession(run.id, event.sessionId)
    } else if (event.kind === 'thinking' && event.text?.trim() && event.text.trim() !== 'Process step') {
      const previous = run.activity.at(-1)
      const extendsThinking = event.text.startsWith(run.thinking)
      const segment = extendsThinking ? event.text.slice(run.thinking.length) : event.text
      run.thinking = event.text
      if (previous?.kind === 'thinking') previous.text = extendsThinking ? previous.text + segment : segment
      else if (segment.trim()) run.activity.push({ kind: 'thinking', text: segment.trimStart() })
    } else if (event.kind === 'mcp' && event.callId && event.toolName?.startsWith('dives_')
      && (event.status === 'Running' || event.status === 'Done' || event.status === 'Failed')) {
      const previous = run.activity.find(item => item.kind === 'mcp' && item.callId === event.callId)
      if (previous?.kind === 'mcp') previous.status = event.status
      else run.activity.push({
        kind: 'mcp', callId: event.callId, toolName: event.toolName,
        arguments: event.arguments ?? '', status: event.status,
      })
    }
  }

  private saveSession(id: string, session?: string) {
    const origin = this.chatOrigins.get(id)
    if (!origin || !session) return
    const sessions = this.data.scopes[origin.key].sessions
    if (sessions[origin.harness] !== session) {
      sessions[origin.harness] = session
      writeChat(this.data)
    }
  }

  private appendMessage(key: string, message: Message) {
    const conversation = this.data.scopes[key]
    const previous = conversation.messages
    conversation.messages = recentMessages([...previous, message])
    if (previous.length === conversation.messages.length && previous[0].runId) {
      delete this.runs[previous[0].runId]
    }
  }

  private finish(run: LiveRun) {
    run.settled = true
    if (this.discardedInlineRuns.delete(run.id)) delete this.runs[run.id]
    const origin = this.chatOrigins.get(run.id)
    if (!origin) return
    if (run.text) {
      this.appendMessage(origin.key, { role: 'assistant', text: run.text, runId: run.id })
      writeChat(this.data)
    }
    const turn = this.chats[origin.key]
    turn.pending = false
    this.chatOrigins.delete(run.id)
  }
}

export const chat = new Chat()
