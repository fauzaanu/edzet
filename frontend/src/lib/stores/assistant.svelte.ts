import { ai, onRunEvent, type ChatRequest, type Harness, type InlineRequest, type Model, type RunEvent } from '../api/ai'
import { errorMessage } from '../api/errors'
import { callTarget } from '../ai/presence'
import { imageProviders, onProvidersSynced, providerList, providerById, setProviderList, type AIChoice, type HarnessId } from '../ai/providers'
import { settleTools } from '../ai/toolActivity'
import { hooks } from '../plugins/core.svelte'
import { editor } from './editor.svelte'
import { presence } from './presence.svelte'
import { studio } from './workspace.svelte'

type CallStatus = 'Running' | 'Done' | 'Failed'
/**
 * `mcp` is a call to Edzet's own MCP server (or Codex's image tool). `tool` is
 * the provider's own tool or another MCP server: web search, fetch, commands,
 * file reads and edits. Only `mcp` calls touch document presence.
 */
export type Activity = { kind: 'thinking'; text: string } | {
  kind: 'mcp'; callId: string; toolName: string; arguments: string; status: CallStatus
} | {
  kind: 'tool'; callId: string; toolName: string; arguments: string; status: CallStatus
}
export const activeRun = (status: string) => status === 'queued' || status === 'running'

interface LiveRun {
  remote: boolean
  id: string
  status: string
  sequence: number
  text: string
  sessionId: string
  thinking: string
  activity: Activity[]
  error: string
  connectionError: string
  stopRequested: boolean
  settled: boolean
}

type Preference = {
  provider: HarnessId | ''
  models: Partial<Record<HarnessId, string>>
  imageProvider: HarnessId | ''
  imageModels: Partial<Record<HarnessId, string>>
}
const storageKey = 'edzet.ai-defaults.v1'

// Any harness id may be saved: a plugin provider's choice is kept while the
// plugin is off and applies again once it is back.
const harnessKey = (value: unknown): value is string =>
  typeof value === 'string' && /^[A-Za-z0-9._-]{1,120}$/.test(value)

function savedChoices(value: unknown): Record<string, string> {
  if (!value || typeof value !== 'object') return {}
  return Object.fromEntries(Object.entries(value as Record<string, unknown>)
    .filter((entry): entry is [string, string] => harnessKey(entry[0]) && typeof entry[1] === 'string'))
}

function readPreference(): Preference {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) ?? 'null')
    return {
      provider: harnessKey(saved?.provider) ? saved.provider : '',
      models: savedChoices(saved?.models),
      imageProvider: harnessKey(saved?.imageProvider) ? saved.imageProvider : '',
      imageModels: {
        // The single image model saved before image models were kept per provider.
        openrouter: typeof saved?.imageModel === 'string' ? saved.imageModel : '',
        ...savedChoices(saved?.imageModels),
      },
    }
  } catch {
    return { provider: '', models: {}, imageProvider: '', imageModels: {} }
  }
}

const TRUNCATED_RECONCILE_MS = 350
const WATCHDOG_INTERVAL_MS = 4000

class Assistant {
  preference = $state(readPreference())
  harnesses = $state.raw<Harness[] | null>(null)
  detectionError = $state('')
  models = $state<Partial<Record<HarnessId, Model[]>>>({})
  runs = $state<Record<string, LiveRun>>({})
  /** What each run was started for, repeated in its lifecycle hooks. */
  private runInfo = new Map<string, Record<string, unknown>>()
  private discardedInlineRuns = new Set<string>()
  /** Sub-agent runs: followed for their stream only, so they fire no plugin run hooks. */
  private quietRuns = new Set<string>()
  /** Runs that finished a write tool, and runs that generated an image. */
  private wroteRuns = new Set<string>()
  private imageRuns = new Set<string>()
  private syncs = new Map<string, Promise<void>>()
  /** Single-flight follow-up flags so bursts never chain N `.then()` reconciles. */
  private reconcileDirty = new Map<string, 'immediate' | 'throttled'>()
  private reconcileTimers = new Map<string, ReturnType<typeof setTimeout>>()
  private lastReconcileAt = new Map<string, number>()
  private lastEventAt = new Map<string, number>()
  /** O(1) lookup for live run activity entries by `kind:callId`. */
  private activityByCall = new Map<string, Map<string, Extract<Activity, { kind: 'mcp' | 'tool' }>>>()
  private modelRequests = new Map<HarnessId, Promise<void>>()

  private detection?: Promise<void>
  defaultProvider = $derived(
    (this.preference.provider && this.available(this.preference.provider) ? this.preference.provider : undefined)
    ?? providerList.find(item => this.available(item.id))?.id
  )

  defaultImageProvider = $derived(
    (this.preference.imageProvider && this.imageAvailable(this.preference.imageProvider) ? this.preference.imageProvider : undefined)
    ?? imageProviders.find(item => this.imageAvailable(item.id))?.id
  )

  imageAvailable(id: HarnessId) {
    return this.harnesses?.some(item => item.id === id && item.image) ?? false
  }

  available(id: HarnessId) {
    return this.harnesses?.some(item => item.id === id && item.available) ?? false
  }

  setProvider(provider: HarnessId | '') {
    this.preference.provider = provider
    this.savePreference()
  }

  setModel(id: HarnessId, model: string) {
    this.preference.models[id] = model
    this.savePreference()
  }

  private savePreference() {
    try { localStorage.setItem(storageKey, JSON.stringify(this.preference)) }
    catch { /* The preference remains available in memory. */ }
  }

  connect() {
    const unsubscribe = onRunEvent(event => {
      const run = this.runs[event.runId]
      if (!run || run.settled || event.sequence <= run.sequence) return
      this.lastEventAt.set(run.id, Date.now())
      if (event.sequence === run.sequence + 1) this.consume(run, event)
      const immediate = event.sequence > run.sequence || !activeRun(run.status)
      if (immediate || event.truncated) {
        // Sequence gaps and terminal states reconcile right away (coalesced via
        // single-flight dirty flag); truncated streaming deltas throttle to ~3 Hz.
        this.scheduleReconcile(run.id, immediate)
      }
    })
    // Recover a missed final event when a run has been quiet for 4 seconds.
    const timer = setInterval(() => {
      const now = Date.now()
      for (const run of Object.values(this.runs)) {
        if (run.settled) continue
        const last = this.lastEventAt.get(run.id) ?? 0
        if (now - last >= WATCHDOG_INTERVAL_MS) void this.reconcile(run.id)
      }
    }, WATCHDOG_INTERVAL_MS)
    return () => {
      unsubscribe()
      clearInterval(timer)
      for (const pending of this.reconcileTimers.values()) clearTimeout(pending)
      this.reconcileTimers.clear()
      this.reconcileDirty.clear()
    }
  }

  constructor() {
    // A plugin provider that registers, changes or goes away shows up at once.
    onProvidersSynced(() => void this.refreshHarnesses())
  }

  private pendingRefresh = false

  /** Lists the harnesses again, after any detection already running. */
  refreshHarnesses() {
    if (this.detection) {
      this.pendingRefresh = true
      return this.detection.then(() => {
        if (!this.pendingRefresh) return
        this.pendingRefresh = false
        return this.detect()
      })
    }
    return this.detect()
  }

  detect() {
    if (this.detection) return this.detection
    this.detectionError = ''
    this.detection = Promise.resolve().then(() => ai.ListHarnesses()).then(list => {
      this.harnesses = list ?? []
      setProviderList(this.harnesses)
      // Models of a provider whose list may have changed are asked for again.
      for (const harness of this.harnesses) if (harness.source === 'plugin') delete this.models[harness.id]
    }).catch(error => {
      this.detectionError = errorMessage(error)
    }).finally(() => { this.detection = undefined })
    return this.detection
  }

  discover(id: HarnessId, refresh = false) {
    if (this.models[id] && !refresh) return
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
    return this.preference.models[id] ?? ''
  }

  modelChoices(id: HarnessId) {
    const models = (this.models[id] ?? []).filter(model => !model.imageOnly)
    const saved = this.selectedModel(id)
    return saved && !models.some(model => model.id === saved) ? [...models, { id: saved, label: saved }] : models
  }

  imageModelChoices(harness: HarnessId) {
    // A provider that lists image models offers only those; the CLIs offer their chat models.
    const listed = this.models[harness] ?? []
    const models = listed.some(model => model.image) ? listed.filter(model => model.image) : this.modelChoices(harness)
    const saved = this.selectedImageModel(harness)
    return saved && !models.some(model => model.id === saved) ? [...models, { id: saved, label: saved }] : models
  }

  selectedImageModel(harness: HarnessId) {
    return this.preference.imageModels[harness] ?? ''
  }

  rememberChoice({ harness, model }: AIChoice) {
    this.preference.provider = harness
    this.preference.models[harness] = model
    this.savePreference()
  }

  /** Lets plugins rewrite or extend a prompt before it reaches the provider. */
  private async filterPrompt(prompt: string, context: Record<string, unknown>) {
    if (!prompt || !hooks.hasFilter('ai:prompt')) return prompt
    const filtered: unknown = await hooks.applyFilters('ai:prompt', prompt, context)
    return typeof filtered === 'string' && filtered.trim() ? filtered : prompt
  }

  async startChat(request: ChatRequest) {
    const message = await this.filterPrompt(request.message, { kind: 'chat', action: 'chat',
      harness: request.harness, model: request.model, documentId: request.scope.documentId })
    const id = await ai.StartChat({ ...request, message })
    presence.start(id, 'chat', request.harness, request.scope)
    this.track(id, { kind: 'chat', action: 'chat', harness: request.harness, model: request.model,
      documentId: request.scope.documentId, ...(request.threadId && { threadId: request.threadId }) })
    return id
  }

  /**
   * Follows a run Edzet started itself, so it streams like one started here:
   * phone turns, continuations and sub-agents hold and glow the documents they
   * work on like any chat run. A run already followed is left as it is.
   */
  attach(id: string, info: {
    origin: 'wake' | 'subagent' | 'remote'; parentThreadId?: string; harness: string; model: string; threadId: string
    scope: { projectId: string; documentId: string }
  }) {
    if (!id || this.runs[id]) return
    presence.start(id, 'chat', info.harness, info.scope, {
      threadId: info.threadId, parentThreadId: info.parentThreadId, isSubagent: info.origin === 'subagent',
    })
    if (info.origin === 'subagent') this.quietRuns.add(id)
    this.track(id, { kind: 'chat', action: 'chat', harness: info.harness, model: info.model,
      documentId: info.scope.documentId, threadId: info.threadId, origin: info.origin })
  }

  /** Forgets a run once it has ended, without stopping it. */
  release(id: string) {
    const run = this.runs[id]
    if (!run) return
    if (run.settled) delete this.runs[id]
    else this.discardedInlineRuns.add(id)
  }

  async startInline(request: InlineRequest) {
    const instruction = await this.filterPrompt(request.instruction, { kind: 'inline', action: request.action,
      harness: request.harness, model: request.model, documentId: request.target.documentId })
    const id = await ai.StartInlineAction({ ...request, instruction })
    presence.start(id, 'inline', request.harness, { projectId: request.scope.projectId, documentId: request.target.documentId })
    this.track(id, { kind: 'inline', action: request.action, harness: request.harness, model: request.model,
      documentId: request.target.documentId })
    if (request.action === 'imagine') {
      const provider = imageProviders.find(item => item.id === request.harness)
      if (provider) {
        this.preference.imageProvider = provider.id
        this.preference.imageModels[provider.id] = request.model
        this.savePreference()
      }
      return id
    }
    const provider = providerById(request.harness)
    if (provider) this.rememberChoice({ harness: provider.id, model: request.model })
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

  private track(id: string, info: Record<string, unknown>) {
    this.runInfo.set(id, info)
    if (!this.quietRuns.has(id)) void hooks.doAction('ai:runStart', { runId: id, ...info })
    this.runs[id] = {
      id, remote: info.origin === 'remote', sequence: 0, status: 'queued', text: '', sessionId: '', thinking: '', activity: [],
      error: '', connectionError: '', stopRequested: false, settled: false,
    }
    void this.reconcile(id)
  }

  async stop(id: string) {
    const run = this.runs[id]
    if (!run || run.settled || run.stopRequested) return
    run.stopRequested = true
    // Keep the edit lock until cancellation is acknowledged by the runner.
    try {
      await ai.CancelRun(id)
      await this.reconcile(id)
    } catch (error) {
      run.error = errorMessage(error)
      run.stopRequested = false
    }
  }

  private scheduleReconcile(id: string, immediate: boolean) {
    const run = this.runs[id]
    if (!run || run.settled) return
    if (this.syncs.has(id)) {
      const prev = this.reconcileDirty.get(id)
      if (immediate || !prev) this.reconcileDirty.set(id, immediate ? 'immediate' : 'throttled')
      return
    }
    if (immediate) {
      const existing = this.reconcileTimers.get(id)
      if (existing !== undefined) {
        clearTimeout(existing)
        this.reconcileTimers.delete(id)
      }
      void this.reconcile(id)
      return
    }
    if (this.reconcileTimers.has(id)) return
    const elapsed = Date.now() - (this.lastReconcileAt.get(id) ?? 0)
    if (elapsed >= TRUNCATED_RECONCILE_MS) {
      void this.reconcile(id)
      return
    }
    const timer = setTimeout(() => {
      this.reconcileTimers.delete(id)
      const current = this.runs[id]
      if (current && !current.settled) void this.reconcile(id)
    }, TRUNCATED_RECONCILE_MS - elapsed)
    this.reconcileTimers.set(id, timer)
  }

  reconcile(id: string) {
    const pending = this.syncs.get(id)
    if (pending) return pending
    const existing = this.reconcileTimers.get(id)
    if (existing !== undefined) {
      clearTimeout(existing)
      this.reconcileTimers.delete(id)
    }
    this.lastReconcileAt.set(id, Date.now())
    const request = this.readRun(id).finally(() => {
      this.syncs.delete(id)
      this.lastReconcileAt.set(id, Date.now())
      const dirty = this.reconcileDirty.get(id)
      this.reconcileDirty.delete(id)
      const run = this.runs[id]
      if (dirty && run && !run.settled) {
        this.scheduleReconcile(id, dirty === 'immediate' || !activeRun(run.status))
      }
    })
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
      run.sessionId = snapshot.sessionId
      run.status = snapshot.status
      run.connectionError = ''
      if (!activeRun(snapshot.status)) this.finish(run)
    } catch (error) {
      run.connectionError = errorMessage(error)
      // A lost connection must never leave the document locked.
      presence.end(id)
    }
  }

  private consume(run: LiveRun, event: RunEvent) {
    run.sequence = event.sequence
    if (event.kind === 'status') {
      run.status = event.status ?? run.status
      if (event.status === 'failed') run.error = event.text ?? 'AI run failed.'
      if (event.status && !activeRun(event.status)) presence.end(run.id)
    } else if (event.kind === 'session') {
      run.sessionId = event.sessionId ?? run.sessionId
    } else if (event.kind === 'response') {
      const text = event.text ?? ''
      if (!event.truncated || !run.text.startsWith(text)) run.text = text
    } else if (event.kind === 'thinking' && event.text?.trim() && event.text.trim() !== 'Process step') {
      const previous = run.activity.at(-1)
      const extendsThinking = event.text.startsWith(run.thinking)
      const segment = extendsThinking ? event.text.slice(run.thinking.length) : event.text
      run.thinking = event.text
      if (previous?.kind === 'thinking') previous.text = extendsThinking ? previous.text + segment : segment
      else if (segment.trim()) run.activity.push({ kind: 'thinking', text: segment.trimStart() })
    } else if (event.kind === 'mcp' && event.callId
      && (event.toolName?.startsWith('edzet_') || event.toolName === 'image_generation')
      && (event.status === 'Running' || event.status === 'Done' || event.status === 'Failed')) {
      let index = this.activityByCall.get(run.id)
      if (!index) this.activityByCall.set(run.id, index = new Map())
      const lookupKey = 'mcp:' + event.callId
      const previous = index.get(lookupKey)
      if (hooks.hasAction('ai:toolCall') && !this.quietRuns.has(run.id)) {
        void hooks.doAction('ai:toolCall', { runId: run.id, ...this.runInfo.get(run.id), callId: event.callId,
          toolName: event.toolName, arguments: event.arguments ?? '', status: event.status })
      }
      // Codex's own image tool touches no document, so nothing glows for it.
      if (event.toolName !== 'image_generation') {
        presence.observe(run.id, { callId: event.callId, toolName: event.toolName, arguments: event.arguments ?? '', status: event.status })
      }
      if (event.status === 'Done') this.written(run.id, event.toolName, event.arguments ?? '')
      if (previous?.kind === 'mcp') {
        previous.status = event.status
        // An image reports its saved path only when it finishes.
        if (event.arguments) previous.arguments = event.arguments
      } else {
        const entry: Extract<Activity, { kind: 'mcp' }> = {
          kind: 'mcp', callId: event.callId, toolName: event.toolName,
          arguments: event.arguments ?? '', status: event.status,
        }
        run.activity.push(entry)
        index.set(lookupKey, run.activity[run.activity.length - 1] as Extract<Activity, { kind: 'mcp' }>)
      }
    } else if (event.kind === 'tool' && event.callId && event.toolName
      && (event.status === 'Running' || event.status === 'Done' || event.status === 'Failed')) {
      // Native tools never glow, lock or reload a document: Edzet's server
      // reports every change they make to the workspace.
      let index = this.activityByCall.get(run.id)
      if (!index) this.activityByCall.set(run.id, index = new Map())
      const lookupKey = 'tool:' + event.callId
      const previous = index.get(lookupKey)
      if (previous?.kind === 'tool') {
        if (previous.status === 'Running' || event.status !== 'Running') previous.status = event.status
        if (event.arguments) previous.arguments = event.arguments
      } else {
        const entry: Extract<Activity, { kind: 'tool' }> = {
          kind: 'tool', callId: event.callId, toolName: event.toolName,
          arguments: event.arguments ?? '', status: event.status,
        }
        run.activity.push(entry)
        index.set(lookupKey, run.activity[run.activity.length - 1] as Extract<Activity, { kind: 'tool' }>)
      }
    }
  }

  // The vault watcher stays silent about the app's own writes, so a delayed or
  // missed workspace:changed would leave the open views stale: reload them here too.
  private written(runId: string, toolName: string, args: string) {
    if (toolName === 'image_generation') {
      this.imageRuns.add(runId)
      studio.bumpMediaRevision()
      return
    }
    const target = callTarget(toolName, args)
    if (target.mode !== 'write') return
    this.wroteRuns.add(runId)
    const open = editor.draft?.document.id
    if (!target.documents.length || target.documents.some(document => document.id === open)) this.reloadOpen()
  }

  private reloadOpen() {
    const open = editor.draft?.document
    // Best effort: workspace:changed reports a failing read.
    if (open) void editor.reconcile(open.id, undefined, open.projectId).catch(() => undefined)
  }

  private finish(run: LiveRun) {
    // No native call keeps spinning once its run is over.
    settleTools(run.activity, run.status === 'done' || run.status === 'completed')
    run.settled = true
    const pendingTimer = this.reconcileTimers.get(run.id)
    if (pendingTimer !== undefined) {
      clearTimeout(pendingTimer)
      this.reconcileTimers.delete(run.id)
    }
    this.reconcileDirty.delete(run.id)
    this.lastReconcileAt.delete(run.id)
    this.lastEventAt.delete(run.id)
    this.activityByCall.delete(run.id)
    presence.end(run.id)
    const wrote = this.wroteRuns.delete(run.id)
    const generated = this.imageRuns.delete(run.id)
    if (wrote || generated) this.reloadOpen()
    if (generated) studio.bumpMediaRevision()
    const info = this.runInfo.get(run.id)
    this.runInfo.delete(run.id)
    const ended = { runId: run.id, ...info, status: run.status, error: run.error }
    if (!this.quietRuns.delete(run.id)) {
      if (info?.kind === 'chat' && run.text && !run.error && run.status !== 'failed' && run.status !== 'cancelled') {
        void hooks.doAction('ai:chatResponse', { ...ended, text: run.text, sessionId: run.sessionId })
      }
      void hooks.doAction('ai:runEnd', ended)
    }
    if (this.discardedInlineRuns.delete(run.id)) delete this.runs[run.id]
  }
}

export const assistant = new Assistant()
