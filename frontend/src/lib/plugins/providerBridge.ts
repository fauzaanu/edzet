// The webview half of plugin AI providers: validates what a plugin registers
// and answers Go's provider calls (status, models, quota, run, image) with
// the plugin's own functions. Pure TypeScript with the backend injected, so
// the runtime and the Node tests share it.
//
// Go owns the run: its grant, its tools, its silence watchdog and its end.
// This side only streams the plugin's text in order, forwards tool calls into
// the run's grant and aborts the plugin's work when Go cancels or the plugin
// stops. A plugin never sees a call id, a token or the MCP address.
import type {
  AIProviderDefinition, AIProviderImageResult, AIProviderModel, AIProviderQuota, AIProviderRunContext,
  AIProviderRunRequest, AIProviderStatus,
} from './types'

export const PROVIDER_CALL_EVENT = 'plugins:provider_call'
export const PROVIDER_CANCEL_EVENT = 'plugins:provider_cancel'
export const maxProvidersPerPlugin = 4
/** status, models and quota answer within this, or fail. */
export const providerQueryTimeout = 15_000
const maxQueryJSON = 1024 * 1024
const maxImageJSON = 48 * 1024 * 1024
const maxModels = 2000
const maxDelta = 64 * 1024
/** Keep coalesced stream chunks well below Go's 1 MiB maxProviderDelta cap. */
const maxCoalescedDelta = 256 * 1024
const maxToolArgs = 4 * 1024 * 1024
const maxFailure = 2000
const maxIconSvg = 32 * 1024

const providerIdPattern = /^[a-z][a-z0-9-]{0,31}$/
const modelPattern = /^[A-Za-z0-9._:/@+-]{1,200}$/
const efforts = new Set(['minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
const imageMimes = new Set(['image/png', 'image/jpeg', 'image/webp'])

export type ProviderOp = 'status' | 'models' | 'quota' | 'run' | 'image'
const ops = new Set<string>(['status', 'models', 'quota', 'run', 'image'])

export interface ProviderCallEvent {
  callId: string
  pluginId: string
  providerId: string
  op: string
  request?: unknown
}

/** What Go is told about a registered provider (`plugins.Provider`). */
export interface ProviderSyncEntry {
  pluginId: string
  id: string
  harnessId: string
  name: string
  description: string
  icon: string
  iconSvg: string
  settingsTab: string
  defaultModel: string
  monochrome: boolean
  image: boolean
  quota: boolean
}

export interface RegisteredProvider {
  key: string
  pluginId: string
  id: string
  sync: ProviderSyncEntry
  definition: AIProviderDefinition
}

export interface ProviderBackend {
  stream(callId: string, kind: 'text' | 'thinking' | 'heartbeat', text: string): Promise<void>
  callTool(callId: string, name: string, argsJSON: string): Promise<{ ok: boolean; text: string; images?: string[] | null }>
  resolve(callId: string, resultJSON: string, failure: string): Promise<void>
}

const text = (value: unknown, limit: number) => typeof value === 'string' ? value.trim().slice(0, limit) : ''
const message = (cause: unknown) => {
  const raw = cause instanceof Error ? cause.message : typeof cause === 'string' ? cause : ''
  return (raw.replace(/\s+/g, ' ').trim() || 'The provider failed.').slice(0, maxFailure)
}

/** Validates a provider definition and returns its registration, or throws a TypeError. */
export function registeredProvider(pluginId: string, definition: AIProviderDefinition,
  sanitizeSvg: (svg: string) => string = svg => svg): RegisteredProvider {
  if (!definition || typeof definition !== 'object') throw new TypeError('An AI provider must be an object.')
  const id = definition.id
  if (typeof id !== 'string' || !providerIdPattern.test(id)) {
    throw new TypeError('An AI provider id must start with a lowercase letter and use lowercase letters, digits or hyphens, up to 32 characters.')
  }
  const name = text(definition.name, 40)
  if (!name) throw new TypeError('An AI provider needs a name.')
  const defaultModel = typeof definition.defaultModel === 'string' ? definition.defaultModel.trim() : ''
  if (!modelPattern.test(defaultModel)) throw new TypeError('An AI provider needs a defaultModel id.')
  for (const required of ['status', 'listModels', 'run'] as const) {
    if (typeof definition[required] !== 'function') throw new TypeError('An AI provider needs a ' + required + ' function.')
  }
  for (const optional of ['quota', 'generateImage'] as const) {
    if (definition[optional] !== undefined && typeof definition[optional] !== 'function') {
      throw new TypeError('An AI provider ' + optional + ' must be a function.')
    }
  }
  const rawSvg = typeof definition.iconSvg === 'string' ? definition.iconSvg.trim() : ''
  if (rawSvg.length > maxIconSvg) throw new TypeError('An AI provider iconSvg must be at most 32 KiB.')
  const iconSvg = sanitizeIconSvg(rawSvg, sanitizeSvg, definition.monochrome === true)
  return {
    key: pluginId + ':provider:' + id, pluginId, id, definition,
    sync: {
      pluginId, id, harnessId: '', name, defaultModel,
      description: text(definition.description, 200),
      icon: text(definition.icon, 40),
      iconSvg,
      settingsTab: text(definition.settingsTab, 64),
      monochrome: definition.monochrome === true,
      image: typeof definition.generateImage === 'function',
      quota: typeof definition.quota === 'function',
    },
  }
}

function boundedJSON(value: unknown, limit: number, what: string): string {
  const encoded = JSON.stringify(value)
  if (encoded === undefined) return 'null'
  if (encoded.length > limit) throw new Error(what + ' is too large.')
  return encoded
}

function statusValue(value: unknown): AIProviderStatus {
  const status = (value ?? {}) as Partial<AIProviderStatus>
  const note = text(status.message, 200)
  return note ? { configured: status.configured === true, message: note } : { configured: status.configured === true }
}

function modelsValue(value: unknown): AIProviderModel[] {
  if (!Array.isArray(value)) throw new Error('listModels() must return an array.')
  const models: AIProviderModel[] = []
  const seen = new Set<string>()
  for (const raw of value.slice(0, maxModels)) {
    const item = (raw ?? {}) as Partial<AIProviderModel>
    const id = typeof item.id === 'string' ? item.id.trim() : ''
    if (!modelPattern.test(id) || seen.has(id)) continue
    seen.add(id)
    const model: AIProviderModel = { id, label: text(item.label, 100) || id }
    const description = text(item.description, 200)
    if (description) model.description = description
    if (Array.isArray(item.efforts)) model.efforts = item.efforts.filter(effort => efforts.has(effort))
    if (item.image === true || item.supportsImageOutput === true) model.image = true
    if (item.supportsImageOutput === true) model.supportsImageOutput = true
    if (model.image && item.imageEdit === true) model.imageEdit = true
    if (model.image && item.supportsImageConfig === true) model.supportsImageConfig = true
    if (item.imageOnly === true) model.imageOnly = true
    if (item.tools === false) model.tools = false
    models.push(model)
  }
  return models
}

export function quotaValue(value: unknown): AIProviderQuota {
  const quota = (value ?? {}) as Partial<AIProviderQuota>
  const result: AIProviderQuota = {}
  const plan = text(quota.plan, 40)
  if (plan) result.plan = plan
  const unavailable = text(quota.unavailable, 200)
  if (unavailable) result.unavailable = unavailable
  const { amount, currency, unit } = quota.balance ?? {}
  if (typeof amount === 'number' && Number.isFinite(amount)) {
    if (typeof currency === 'string' && /^[a-z]{3}$/i.test(currency)) {
      result.balance = { amount, currency: currency.toUpperCase() }
    } else if (typeof unit === 'string') {
      const label = Array.from(unit.trim().replace(/\s+/g, ' ')).slice(0, 32).join('')
      if (label) result.balance = { amount, unit: label }
    }
  }
  if (!result.balance && quota.permissionsUnavailable === true) {
    result.permissionsUnavailable = true
  }
  if (Array.isArray(quota.windows)) {
    result.windows = quota.windows.slice(0, 16).flatMap(raw => {
      const label = text(raw?.label, 40)
      const left = Number(raw?.percentLeft)
      if (!label || !Number.isFinite(left)) return []
      const window: { label: string; percentLeft: number; resetsAt?: string } = { label, percentLeft: Math.max(0, Math.min(100, left)) }
      const resetsAt = text(raw?.resetsAt, 64)
      if (resetsAt) window.resetsAt = resetsAt
      return [window]
    })
  }
  return result
}

function imagePart(value: unknown): Pick<AIProviderImageResult, 'mime' | 'data'> {
  const image = (value ?? {}) as Partial<AIProviderImageResult>
  if (typeof image.mime !== 'string' || !imageMimes.has(image.mime)) throw new Error('generateImage() must return a PNG, JPEG or WebP image.')
  if (typeof image.data !== 'string' || !image.data) throw new Error('generateImage() returned no image data.')
  return { mime: image.mime, data: image.data.replace(/^data:[^,]*,/, '') }
}

function imageValue(value: unknown): AIProviderImageResult {
  const image = (value ?? {}) as Partial<AIProviderImageResult>
  const result: AIProviderImageResult = imagePart(image)
  if (Array.isArray(image.images) && image.images.length) result.images = image.images.slice(0, 4).map(imagePart)
  const note = text(image.text, 4000)
  if (note) result.text = note
  return result
}

/**
 * Structurally clones plain JSON-compatible objects/arrays and freezes them
 * without JSON.stringify/parse — immutable primitives (such as 16 MiB base64
 * image attachments) are shared by reference with zero copying.
 */
function cloneAndFreeze(value: unknown, seen = new WeakSet<object>()): unknown {
  if (value === null || value === undefined) return value
  const kind = typeof value
  if (kind === 'string' || kind === 'boolean') return value
  if (kind === 'number') return Number.isFinite(value as number) ? value : null
  if (kind !== 'object') return undefined
  const obj = value as object
  if (seen.has(obj)) return null
  seen.add(obj)
  if (Array.isArray(obj)) {
    const copy = new Array<unknown>(obj.length)
    for (let i = 0; i < obj.length; i++) {
      const item = cloneAndFreeze(obj[i], seen)
      copy[i] = item === undefined ? null : item
    }
    return Object.freeze(copy)
  }
  const out: Record<string, unknown> = {}
  for (const key of Object.keys(obj)) {
    const item = cloneAndFreeze((obj as Record<string, unknown>)[key], seen)
    if (item !== undefined) out[key] = item
  }
  return Object.freeze(out)
}

/** A plain, frozen copy of Go's request, so a plugin cannot change what later code reads. */
function requestValue(raw: unknown): AIProviderRunRequest {
  const source = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, unknown> : {}
  const copy: Record<string, unknown> = {}
  const seen = new WeakSet<object>([source])
  for (const key of Object.keys(source)) {
    const item = cloneAndFreeze(source[key], seen)
    if (item !== undefined) copy[key] = item
  }
  if (copy.history === undefined || copy.history === null) copy.history = Object.freeze([])
  if (copy.attachments === undefined || copy.attachments === null) copy.attachments = Object.freeze([])
  if (copy.tools === undefined || copy.tools === null) copy.tools = Object.freeze([])
  copy.readOnly = copy.readOnly === true
  return Object.freeze(copy) as unknown as AIProviderRunRequest
}

type Chunk = { kind: 'text' | 'thinking' | 'heartbeat'; text: string }

interface ActiveCall {
  callId: string
  pluginId: string
  controller: AbortController
  /** Deltas waiting for the next frame, in emit order. */
  pending: Chunk[]
  /** Every ProviderStream call, awaited one after another. */
  queue: Promise<void>
  flushScheduled: boolean
  settled: boolean
  cancelled: boolean
}

/**
 * Batches deltas on the next animation frame while visible, paired with a
 * 50 ms setTimeout watchdog (and a direct 16 ms timeout while hidden) so
 * macOS WKWebView background/occluded rAF throttling never stalls Go's
 * silence watchdog.
 */
export const defaultSchedule = (flush: () => void) => {
  const doc = (globalThis as { document?: { visibilityState?: string; hidden?: boolean } }).document
  const hidden = doc?.hidden === true || doc?.visibilityState === 'hidden'
  const frame = (globalThis as { requestAnimationFrame?: (fn: () => void) => number }).requestAnimationFrame
  const cancelFrame = (globalThis as { cancelAnimationFrame?: (id: number) => void }).cancelAnimationFrame
  if (hidden || typeof frame !== 'function') {
    setTimeout(flush, 16)
    return
  }
  let done = false
  let rafId: number | undefined
  const timer = setTimeout(() => {
    if (done) return
    done = true
    if (rafId !== undefined && typeof cancelFrame === 'function') cancelFrame(rafId)
    flush()
  }, 50)
  rafId = frame(() => {
    if (done) return
    done = true
    clearTimeout(timer)
    flush()
  })
}

/** Answers Go's provider calls for the plugins loaded in this webview. */
export class ProviderCalls {
  private readonly calls = new Map<string, ActiveCall>()

  constructor(private readonly backend: ProviderBackend, private readonly schedule: (flush: () => void) => void = defaultSchedule) {}

  /** Calls in flight, for one plugin or all. */
  active(pluginId?: string): number {
    let count = 0
    for (const call of this.calls.values()) if (!pluginId || call.pluginId === pluginId) count++
    return count
  }

  /** Go gave up on a call: Stop, silence, the plugin turned off, or app quit. */
  cancel(callId: unknown): void {
    if (typeof callId !== 'string') return
    const call = this.calls.get(callId)
    if (!call) return
    call.cancelled = true
    call.pending = []
    if (!call.controller.signal.aborted) call.controller.abort(new Error('The run was stopped.'))
  }

  /** Aborts every call of a plugin that is stopping. */
  abortPlugin(pluginId: string, reason = 'The plugin was turned off.'): void {
    for (const call of this.calls.values()) {
      if (call.pluginId !== pluginId) continue
      if (!call.controller.signal.aborted) call.controller.abort(new Error(reason))
    }
  }

  /** Runs one call and answers Go. `provider` is undefined when it is not registered here. */
  async handle(event: ProviderCallEvent, provider: RegisteredProvider | undefined): Promise<void> {
    if (!event || typeof event.callId !== 'string' || !event.callId || this.calls.has(event.callId)) return
    const call: ActiveCall = {
      callId: event.callId, pluginId: typeof event.pluginId === 'string' ? event.pluginId : '',
      controller: new AbortController(), pending: [], queue: Promise.resolve(),
      flushScheduled: false, settled: false, cancelled: false,
    }
    this.calls.set(call.callId, call)
    let result = ''
    let failure = ''
    try {
      if (!provider || provider.pluginId !== event.pluginId || provider.id !== event.providerId) {
        throw new Error('This AI provider is not registered. Its plugin may be disabled or reloading.')
      }
      if (!ops.has(event.op)) throw new Error('Unknown provider call "' + String(event.op).slice(0, 20) + '".')
      result = await this.perform(call, provider, event.op as ProviderOp, event.request)
    } catch (cause) {
      result = ''
      failure = message(call.cancelled ? call.controller.signal.reason ?? cause : cause)
    }
    call.settled = true
    try {
      await this.flush(call)
    } finally {
      if (!call.controller.signal.aborted) call.controller.abort(new Error('The run has ended.'))
      this.calls.delete(call.callId)
    }
    // Go already ended a cancelled call; answering it would only be refused.
    if (call.cancelled) return
    try {
      await this.backend.resolve(call.callId, result, failure)
    } catch {
      // Go stopped waiting, for example after its own timeout or a cancel.
    }
  }

  private async perform(call: ActiveCall, provider: RegisteredProvider, op: ProviderOp, rawRequest: unknown): Promise<string> {
    const definition = provider.definition
    const signal = call.controller.signal
    const bounded = <T>(work: () => Promise<T> | T, what: string) => new Promise<T>((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(what + ' did not answer in time.')), providerQueryTimeout)
      const abort = () => { clearTimeout(timer); reject(signal.reason) }
      signal.addEventListener('abort', abort, { once: true })
      Promise.resolve().then(work).then(resolve, reject).finally(() => {
        clearTimeout(timer)
        signal.removeEventListener('abort', abort)
      })
    })
    switch (op) {
      case 'status':
        return boundedJSON(statusValue(await bounded(() => definition.status(), 'status()')), maxQueryJSON, 'The status')
      case 'models':
        return boundedJSON(modelsValue(await bounded(() => definition.listModels(), 'listModels()')), maxQueryJSON, 'The model list')
      case 'quota': {
        const quota = definition.quota
        if (typeof quota !== 'function') throw new Error(provider.sync.name + ' reports no quota.')
        return boundedJSON(quotaValue(await bounded(() => quota.call(definition), 'quota()')), maxQueryJSON, 'The quota')
      }
      case 'run': {
        await this.until(signal, definition.run(requestValue(rawRequest), this.context(call)))
        return ''
      }
      case 'image': {
        const generate = definition.generateImage
        if (typeof generate !== 'function') throw new Error(provider.sync.name + ' cannot generate images.')
        const image = await this.until(signal, generate.call(definition, requestValue(rawRequest), this.context(call)))
        return boundedJSON(imageValue(image), maxImageJSON, 'The image')
      }
    }
  }

  /** Settles with the plugin's promise, or rejects as soon as the call is aborted. */
  private until<T>(signal: AbortSignal, work: Promise<T>): Promise<T> {
    if (signal.aborted) return Promise.reject(signal.reason)
    return new Promise<T>((resolve, reject) => {
      const abort = () => reject(signal.reason)
      signal.addEventListener('abort', abort, { once: true })
      Promise.resolve(work).then(resolve, reject).finally(() => signal.removeEventListener('abort', abort))
    })
  }

  private context(call: ActiveCall): AIProviderRunContext {
    const open = () => !call.settled && !call.cancelled && !call.controller.signal.aborted
    const emit = (kind: Chunk['kind'], delta: unknown) => {
      if (!open()) return
      const piece = kind === 'heartbeat' ? '' : typeof delta === 'string' ? delta.slice(0, maxDelta) : ''
      if (kind !== 'heartbeat' && !piece) return
      const last = call.pending.at(-1)
      if (last && last.kind === kind && (kind === 'heartbeat' || last.text.length + piece.length <= maxCoalescedDelta)) {
        if (kind !== 'heartbeat') last.text += piece
      } else call.pending.push({ kind, text: piece })
      if (call.flushScheduled) return
      call.flushScheduled = true
      this.schedule(() => {
        call.flushScheduled = false
        void this.flush(call)
      })
    }
    return Object.freeze({
      signal: call.controller.signal,
      emitText: (delta: string) => emit('text', delta),
      emitThinking: (delta: string) => emit('thinking', delta),
      heartbeat: () => emit('heartbeat', ''),
      callTool: async (name: string, args: Record<string, unknown>) => {
        if (!open()) throw new Error('This run has ended.')
        if (typeof name !== 'string' || !/^[A-Za-z0-9_.:-]{1,128}$/.test(name)) throw new TypeError('A tool name is required.')
        const input = args === undefined ? {} : args
        if (input === null || typeof input !== 'object' || Array.isArray(input)) throw new TypeError('Tool arguments must be an object.')
        const encoded = JSON.stringify(input)
        if (encoded.length > maxToolArgs) throw new RangeError('Tool arguments exceed 4 MiB.')
        // What the plugin streamed before the call reaches Go first.
        await this.flush(call)
        if (!open()) throw new Error('This run has ended.')
        const answer = await this.until(call.controller.signal, this.backend.callTool(call.callId, name, encoded))
        const images = answer?.images?.filter(url => /^data:image\/(png|jpeg);base64,/.test(url))
        return {
          ok: answer?.ok === true, text: typeof answer?.text === 'string' ? answer.text : '',
          ...(images?.length ? { images } : {}),
        }
      },
    })
  }

  /** Sends the waiting deltas in order and waits for every stream call so far. */
  private flush(call: ActiveCall): Promise<void> {
    const chunks = call.pending
    call.pending = []
    for (const chunk of chunks) {
      call.queue = call.queue.then(() => {
        if (call.cancelled) return
        return this.backend.stream(call.callId, chunk.kind, chunk.text)
      }).catch(() => undefined)
    }
    return call.queue
  }
}

/**
 * A provider's brand mark as static SVG: the plugin HTML sanitizer, then no
 * links, no `use`, no style rules or attributes (no `url()` fetches), and
 * with `monochrome` every paint follows the text colour.
 */
export function sanitizeIconSvg(raw: unknown, sanitize: (html: string) => string, monochrome = false): string {
  if (typeof raw !== 'string') return ''
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > maxIconSvg || !/^<svg[\s>]/i.test(trimmed)) return ''
  let svg = sanitize(trimmed)
    .replace(/<style\b[\s\S]*?<\/style>/gi, '')
    .replace(/<\/?use\b[^>]*>/gi, '')
    .replace(/\s(?:xlink:)?(?:href|style)\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+)/gi, '')
    .replace(/url\s*\([^)]*\)/gi, 'none')
    .trim()
  if (!/^<svg[\s>]/i.test(svg)) return ''
  if (monochrome) {
    svg = svg.replace(/\s(fill|stroke)\s*=\s*"(?!none")[^"]*"/gi, ' $1="currentColor"')
    if (!/^<svg[^>]*\sfill=/i.test(svg)) svg = svg.replace(/^<svg/i, '<svg fill="currentColor"')
  }
  return svg
}
