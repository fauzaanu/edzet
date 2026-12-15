// Pure-TypeScript bridge for Plugin 3.0 voice input providers: validates
// VoiceProviderDefinition registrations, encodes 16 kHz mono WAV buffers,
// coordinates batch/streaming provider calls with timeout & abort guards,
// and runs the voice:beforeInsert filter pipeline.
//
// Zero DOM or Svelte dependency so Node unit tests share this module directly.
import { sanitizeIconSvg } from './providerBridge'
import type { Hooks } from './hooks'
import type {
  VoiceAudioInput,
  VoiceLanguageOption,
  VoiceProviderDefinition,
  VoiceProviderModel,
  VoiceProviderStatus,
  VoiceStreamContext,
  VoiceStreamSession,
  VoiceTranscribeContext,
  VoiceTranscribeOptions,
  VoiceTranscribeResult,
  VoiceTranscriptSegment,
} from './types'

export const VOICE_SAMPLE_RATE = 16000 as const
export const maxVoiceProvidersPerPlugin = 4
/** status() and listModels() answer within this, or fail. */
export const voiceQueryTimeout = 10_000
/** Batch transcribe() and streaming finish() answer within this, or fail. */
export const voiceTranscribeTimeout = 120_000
/** prepare() (e.g. downloading a local model) is capped at 30 minutes. */
export const voicePrepareTimeout = 30 * 60_000

const voiceIdPattern = /^[a-z][a-z0-9-]{0,31}$/
const modelPattern = /^[A-Za-z0-9._:/@+-]{1,200}$/
const langCodePattern = /^[a-zA-Z]{2,3}(?:-[a-zA-Z0-9]{2,8})?$|^auto$/
const maxIconSvg = 32 * 1024
const maxModels = 500
const maxLanguages = 200
const maxTranscriptChars = 512 * 1024
const maxFailure = 2000

export interface RegisteredVoiceProvider {
  key: string
  pluginId: string
  id: string
  name: string
  description: string
  icon: string
  iconSvg: string
  monochrome: boolean
  settingsTab: string
  local: boolean
  defaultModel: string
  defaultLanguage: string
  languages: VoiceLanguageOption[]
  hasListModels: boolean
  hasPrepare: boolean
  hasTranscribe: boolean
  hasStartSession: boolean
  definition: VoiceProviderDefinition
}

export interface VoiceBeforeInsertPayload {
  text: string
  language: string
  providerKey: string
  pluginId: string
  providerId: string
  target: string
  cancel?: boolean
}

const cleanText = (value: unknown, limit: number) =>
  typeof value === 'string' ? value.trim().slice(0, limit) : ''

export function voiceErrorMessage(cause: unknown, fallback = 'The voice provider failed.'): string {
  const raw = cause instanceof Error ? cause.message : typeof cause === 'string' ? cause : ''
  return (raw.replace(/\s+/g, ' ').trim() || fallback).slice(0, maxFailure)
}

function normalizeLanguages(raw: unknown): VoiceLanguageOption[] {
  if (!Array.isArray(raw)) return []
  const seen = new Set<string>()
  const out: VoiceLanguageOption[] = []
  for (const item of raw.slice(0, maxLanguages)) {
    const entry = (item ?? {}) as Partial<VoiceLanguageOption>
    const code = typeof entry.code === 'string' ? entry.code.trim() : ''
    if (!langCodePattern.test(code) || seen.has(code)) continue
    seen.add(code)
    const label = cleanText(entry.label, 80) || code
    out.push({ code, label })
  }
  return out
}

/**
 * Validates a VoiceProviderDefinition and returns a normalized registration,
 * or throws a TypeError. Reuses sanitizeIconSvg from providerBridge.ts.
 */
export function registeredVoiceProvider(
  pluginId: string,
  definition: VoiceProviderDefinition,
  sanitizeSvg: (svg: string) => string = svg => svg,
): RegisteredVoiceProvider {
  if (!definition || typeof definition !== 'object') {
    throw new TypeError('A voice provider must be an object.')
  }
  const id = definition.id
  if (typeof id !== 'string' || !voiceIdPattern.test(id)) {
    throw new TypeError(
      'A voice provider id must start with a lowercase letter and use lowercase letters, digits or hyphens, up to 32 characters.',
    )
  }
  const name = cleanText(definition.name, 40)
  if (!name) throw new TypeError('A voice provider needs a name.')
  if (typeof definition.status !== 'function') {
    throw new TypeError('A voice provider needs a status() function.')
  }
  for (const optional of ['listModels', 'prepare', 'transcribe', 'startSession'] as const) {
    if (definition[optional] !== undefined && typeof definition[optional] !== 'function') {
      throw new TypeError('A voice provider ' + optional + ' must be a function.')
    }
  }
  const hasTranscribe = typeof definition.transcribe === 'function'
  const hasStartSession = typeof definition.startSession === 'function'
  if (!hasTranscribe && !hasStartSession) {
    throw new TypeError('A voice provider must implement transcribe() and/or startSession().')
  }
  const defaultModel = typeof definition.defaultModel === 'string' ? definition.defaultModel.trim() : ''
  if (defaultModel && !modelPattern.test(defaultModel)) {
    throw new TypeError('A voice provider defaultModel must be a valid model identifier up to 200 characters.')
  }
  const defaultLanguage = typeof definition.defaultLanguage === 'string' ? definition.defaultLanguage.trim() : ''
  if (defaultLanguage && (defaultLanguage.length > 32 || !langCodePattern.test(defaultLanguage))) {
    throw new TypeError('A voice provider defaultLanguage must be "auto" or a valid language code up to 32 characters.')
  }
  const rawSvg = typeof definition.iconSvg === 'string' ? definition.iconSvg.trim() : ''
  if (rawSvg.length > maxIconSvg) {
    throw new TypeError('A voice provider iconSvg must be at most 32 KiB.')
  }
  const iconSvg = sanitizeIconSvg(rawSvg, sanitizeSvg, definition.monochrome === true)
  return {
    key: pluginId + ':voice:' + id,
    pluginId,
    id,
    name,
    description: cleanText(definition.description, 200),
    icon: cleanText(definition.icon, 40) || 'Mic',
    iconSvg,
    monochrome: definition.monochrome === true,
    settingsTab: cleanText(definition.settingsTab, 64),
    local: definition.local === true,
    defaultModel,
    defaultLanguage,
    languages: normalizeLanguages(definition.languages),
    hasListModels: typeof definition.listModels === 'function',
    hasPrepare: typeof definition.prepare === 'function',
    hasTranscribe,
    hasStartSession,
    definition,
  }
}

/**
 * Encodes mono 16 kHz Float32 PCM samples in [-1, 1] as a 16-bit signed
 * little-endian RIFF/WAVE buffer (44-byte header + 2 bytes per sample).
 */
export function encodeWav16kMono(pcm: Float32Array, sampleRate: number = VOICE_SAMPLE_RATE): Uint8Array {
  const numSamples = pcm.length
  const bytesPerSample = 2
  const dataBytes = numSamples * bytesPerSample
  const buffer = new ArrayBuffer(44 + dataBytes)
  const view = new DataView(buffer)

  const writeAscii = (offset: number, value: string) => {
    for (let i = 0; i < value.length; i++) view.setUint8(offset + i, value.charCodeAt(i))
  }

  writeAscii(0, 'RIFF')
  view.setUint32(4, 36 + dataBytes, true)
  writeAscii(8, 'WAVE')
  writeAscii(12, 'fmt ')
  view.setUint32(16, 16, true) // PCM subchunk size
  view.setUint16(20, 1, true) // PCM audio format
  view.setUint16(22, 1, true) // Mono
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * bytesPerSample, true) // ByteRate
  view.setUint16(32, bytesPerSample, true) // BlockAlign
  view.setUint16(34, 16, true) // BitsPerSample
  writeAscii(36, 'data')
  view.setUint32(40, dataBytes, true)

  let offset = 44
  for (let i = 0; i < numSamples; i++) {
    const raw = pcm[i]
    const clamped = Number.isFinite(raw) ? Math.max(-1, Math.min(1, raw)) : 0
    const int16 = clamped < 0 ? Math.round(clamped * 0x8000) : Math.round(clamped * 0x7fff)
    view.setInt16(offset, Math.max(-32768, Math.min(32767, int16)), true)
    offset += 2
  }
  return new Uint8Array(buffer)
}

/** Builds a frozen VoiceAudioInput with lazy WAV encoding. */
export function createVoiceAudioInput(pcm: Float32Array, durationMs?: number): VoiceAudioInput {
  let cachedWav: Uint8Array | null = null
  const computedMs =
    typeof durationMs === 'number' && Number.isFinite(durationMs) && durationMs >= 0
      ? Math.round(durationMs)
      : Math.round((pcm.length / VOICE_SAMPLE_RATE) * 1000)
  return Object.freeze({
    pcm,
    sampleRate: VOICE_SAMPLE_RATE,
    durationMs: computedMs,
    toWav() {
      if (!cachedWav) cachedWav = encodeWav16kMono(pcm, VOICE_SAMPLE_RATE)
      return cachedWav
    },
  })
}

function withSignalAndTimeout<T>(
  work: () => Promise<T> | T,
  timeoutMs: number,
  what: string,
  signal?: AbortSignal,
): Promise<T> {
  if (signal?.aborted) {
    return Promise.reject(signal.reason ?? new DOMException('The operation was aborted.', 'AbortError'))
  }
  return new Promise<T>((resolve, reject) => {
    let settled = false
    const finish = (fn: () => void) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal?.removeEventListener('abort', onAbort)
      fn()
    }
    const timer = setTimeout(() => {
      finish(() => reject(new Error(what + ' did not answer in time.')))
    }, timeoutMs)
    const onAbort = () => {
      finish(() => reject(signal?.reason ?? new DOMException('The operation was aborted.', 'AbortError')))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
    Promise.resolve()
      .then(work)
      .then(
        value => finish(() => resolve(value)),
        cause => finish(() => reject(cause)),
      )
  })
}

function normalizeStatus(value: unknown): VoiceProviderStatus {
  const raw = (value ?? {}) as Partial<VoiceProviderStatus>
  const status: VoiceProviderStatus = { ready: raw.ready === true }
  const msg = cleanText(raw.message, 160)
  if (msg) status.message = msg
  if (raw.needsSetup === true) status.needsSetup = true
  return status
}

function normalizeModels(value: unknown): VoiceProviderModel[] {
  if (!Array.isArray(value)) throw new Error('listModels() must return an array.')
  const seen = new Set<string>()
  const out: VoiceProviderModel[] = []
  for (const raw of value.slice(0, maxModels)) {
    const item = (raw ?? {}) as Partial<VoiceProviderModel>
    const id = typeof item.id === 'string' ? item.id.trim() : ''
    if (!modelPattern.test(id) || seen.has(id)) continue
    seen.add(id)
    const model: VoiceProviderModel = {
      id,
      label: cleanText(item.label, 100) || id,
    }
    const description = cleanText(item.description, 200)
    if (description) model.description = description
    const sizeLabel = cleanText(item.sizeLabel, 40)
    if (sizeLabel) model.sizeLabel = sizeLabel
    if (typeof item.installed === 'boolean') model.installed = item.installed
    if (Array.isArray(item.languages)) {
      const langs = item.languages
        .filter((code): code is string => typeof code === 'string' && langCodePattern.test(code.trim()))
        .map(code => code.trim())
      if (langs.length) model.languages = langs
    }
    out.push(model)
  }
  return out
}

function normalizeTranscribeResult(value: unknown): VoiceTranscribeResult {
  const raw = (value ?? {}) as Partial<VoiceTranscribeResult>
  const text = typeof raw.text === 'string' ? raw.text.slice(0, maxTranscriptChars) : ''
  const result: VoiceTranscribeResult = { text }
  const lang = typeof raw.language === 'string' ? raw.language.trim() : ''
  if (lang && langCodePattern.test(lang)) result.language = lang
  if (Array.isArray(raw.segments)) {
    const segments: VoiceTranscriptSegment[] = []
    for (const seg of raw.segments.slice(0, 2000)) {
      if (!seg || typeof seg !== 'object') continue
      const start = Number((seg as VoiceTranscriptSegment).start)
      const end = Number((seg as VoiceTranscriptSegment).end)
      const segText = typeof (seg as VoiceTranscriptSegment).text === 'string' ? (seg as VoiceTranscriptSegment).text : ''
      if (Number.isFinite(start) && Number.isFinite(end) && segText) {
        segments.push({ start, end, text: segText.slice(0, 4000) })
      }
    }
    if (segments.length) result.segments = segments
  }
  return result
}

function normalizeOptions(options: VoiceTranscribeOptions): VoiceTranscribeOptions {
  const out: VoiceTranscribeOptions = {}
  const model = typeof options.model === 'string' ? options.model.trim() : ''
  if (model && modelPattern.test(model)) out.model = model
  const language = typeof options.language === 'string' ? options.language.trim() : ''
  if (language && langCodePattern.test(language)) out.language = language
  const prompt = cleanText(options.prompt, 240)
  if (prompt) out.prompt = prompt
  return Object.freeze(out)
}

export async function queryVoiceStatus(
  provider: RegisteredVoiceProvider,
  signal?: AbortSignal,
  timeoutMs = voiceQueryTimeout,
): Promise<VoiceProviderStatus> {
  const raw = await withSignalAndTimeout(() => provider.definition.status(), timeoutMs, 'status()', signal)
  return normalizeStatus(raw)
}

export async function queryVoiceModels(
  provider: RegisteredVoiceProvider,
  signal?: AbortSignal,
  timeoutMs = voiceQueryTimeout,
): Promise<VoiceProviderModel[]> {
  const listModels = provider.definition.listModels
  if (typeof listModels !== 'function') return []
  const raw = await withSignalAndTimeout(() => listModels.call(provider.definition), timeoutMs, 'listModels()', signal)
  return normalizeModels(raw)
}

export async function prepareVoiceProvider(
  provider: RegisteredVoiceProvider,
  ctx: { signal: AbortSignal; model?: string; progress(message: string, fraction?: number): void },
  timeoutMs = voicePrepareTimeout,
): Promise<boolean> {
  const prepare = provider.definition.prepare
  if (typeof prepare !== 'function') return false
  const rawModel = typeof ctx.model === 'string' ? ctx.model.trim() : ''
  const model = rawModel && modelPattern.test(rawModel) ? rawModel : undefined
  const safeCtx = Object.freeze({
    signal: ctx.signal,
    ...(model ? { model } : {}),
    progress(message: string, fraction?: number) {
      if (ctx.signal.aborted) return
      const clean = typeof message === 'string' ? message.slice(0, 200) : ''
      const clamped = typeof fraction === 'number' && Number.isFinite(fraction) ? Math.max(0, Math.min(1, fraction)) : undefined
      ctx.progress(clean, clamped)
    },
  })
  const ok = await withSignalAndTimeout(() => prepare.call(provider.definition, safeCtx), timeoutMs, 'prepare()', ctx.signal)
  return ok === true
}

export async function transcribeWithProvider(
  provider: RegisteredVoiceProvider,
  audio: VoiceAudioInput,
  options: VoiceTranscribeOptions,
  ctx: VoiceTranscribeContext,
  timeoutMs = voiceTranscribeTimeout,
): Promise<VoiceTranscribeResult> {
  const transcribe = provider.definition.transcribe
  if (typeof transcribe !== 'function') {
    throw new Error(provider.name + ' does not support batch transcription.')
  }
  const safeCtx: VoiceTranscribeContext = Object.freeze({
    signal: ctx.signal,
    progress(message: string, fraction?: number) {
      if (ctx.signal.aborted) return
      const clean = typeof message === 'string' ? message.slice(0, 200) : ''
      const clamped = typeof fraction === 'number' && Number.isFinite(fraction) ? Math.max(0, Math.min(1, fraction)) : undefined
      ctx.progress?.(clean, clamped)
    },
    emitInterim(text: string) {
      if (ctx.signal.aborted || typeof text !== 'string') return
      ctx.emitInterim?.(text.slice(0, 4000))
    },
  })
  const raw = await withSignalAndTimeout(
    () => transcribe.call(provider.definition, audio, normalizeOptions(options), safeCtx),
    timeoutMs,
    'transcribe()',
    ctx.signal,
  )
  return normalizeTranscribeResult(raw)
}

export async function startVoiceStreamSession(
  provider: RegisteredVoiceProvider,
  options: VoiceTranscribeOptions,
  ctx: VoiceStreamContext,
  timeoutMs = voiceQueryTimeout,
  finishTimeoutMs = voiceTranscribeTimeout,
): Promise<VoiceStreamSession> {
  const startSession = provider.definition.startSession
  if (typeof startSession !== 'function') {
    throw new Error(provider.name + ' does not support streaming sessions.')
  }
  const safeCtx: VoiceStreamContext = Object.freeze({
    signal: ctx.signal,
    progress(message: string, fraction?: number) {
      if (ctx.signal.aborted) return
      const clean = typeof message === 'string' ? message.slice(0, 200) : ''
      const clamped = typeof fraction === 'number' && Number.isFinite(fraction) ? Math.max(0, Math.min(1, fraction)) : undefined
      ctx.progress?.(clean, clamped)
    },
    emitInterim(text: string) {
      if (ctx.signal.aborted || typeof text !== 'string') return
      ctx.emitInterim(text.slice(0, 4000))
    },
    emitFinal(text: string) {
      if (ctx.signal.aborted || typeof text !== 'string') return
      ctx.emitFinal(text.slice(0, maxTranscriptChars))
    },
  })
  const session = await withSignalAndTimeout(
    () => startSession.call(provider.definition, normalizeOptions(options), safeCtx),
    timeoutMs,
    'startSession()',
    ctx.signal,
  )
  if (!session || typeof session.pushAudio !== 'function' || typeof session.finish !== 'function') {
    throw new Error(provider.name + ' startSession() must return an object with pushAudio() and finish().')
  }
  let finishing = false
  let finished = false
  let aborted = false
  const abortUnderlying = () => {
    if (aborted) return
    aborted = true
    try {
      session.abort?.()
    } catch {
      // Ignore abort errors during teardown.
    }
  }
  return {
    pushAudio(chunk: Float32Array) {
      if (finishing || finished || aborted || ctx.signal.aborted) return
      return session.pushAudio(chunk)
    },
    async finish() {
      if (aborted || finished || finishing) return { text: '' }
      finishing = true
      try {
        const raw = await withSignalAndTimeout(
          () => (aborted || ctx.signal.aborted ? { text: '' } : session.finish()),
          finishTimeoutMs,
          'finish()',
          ctx.signal,
        )
        if (aborted || ctx.signal.aborted) {
          abortUnderlying()
          return { text: '' }
        }
        finished = true
        return normalizeTranscribeResult(raw)
      } catch (cause) {
        abortUnderlying()
        throw cause
      } finally {
        finishing = false
      }
    },
    abort() {
      if (aborted || finished) return
      abortUnderlying()
    },
  }
}

/**
 * Runs the `voice:beforeInsert` filter pipeline. Plugins may modify `text`
 * (by returning `{ ...payload, text }`, or returning a string), or suppress
 * insertion by returning `false`, `null`, or `{ cancel: true }`.
 */
export async function applyVoiceBeforeInsert(
  hooks: Pick<Hooks, 'applyFilters'>,
  initial: Omit<VoiceBeforeInsertPayload, 'cancel'>,
): Promise<VoiceBeforeInsertPayload | null> {
  const filtered = await hooks.applyFilters<VoiceBeforeInsertPayload | string | false | null>(
    'voice:beforeInsert',
    { ...initial },
  )
  if (filtered === false || filtered === null) return null
  if (typeof filtered === 'string') {
    return { ...initial, text: filtered.slice(0, maxTranscriptChars) }
  }
  if (typeof filtered !== 'object') return null
  if (filtered.cancel) return null
  const text = typeof filtered.text === 'string' ? filtered.text.slice(0, maxTranscriptChars) : initial.text
  return { ...initial, ...filtered, text }
}
