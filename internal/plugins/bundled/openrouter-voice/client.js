// OpenRouter Voice API client built strictly on api.net, api.secrets, and global api.storage.
// Mirrors openrouter/client.js security invariants: global-only https:// baseUrl,
// followRedirects: false, ASCII attribution headers, validated & scrubbed API key.
import {
  SYSTEM_PROMPT,
  buildUserPrompt,
  cleanTranscript,
  extractKeyterms,
  normalizeLanguage,
} from './prompts.js'

export const DEFAULT_BASE_URL = 'https://openrouter.ai/api/v1'
export const DEFAULT_MODEL = 'google/gemini-3.8-flash'

const MAX_KEY = 4096
const MAX_ERROR = 300
const MAX_WAV_BYTES = 18 * 1024 * 1024
// Exact multiple of 3 bytes (3 * 10,922) so each chunk encodes with no internal padding
// and never risks call-stack overflow in WKWebView / JavaScriptCore.
const BASE64_CHUNK_BYTES = 32_766
const CATALOG_TTL = 10 * 60 * 1000
const RETRY_TTL = 30 * 1000
// Stay 5s below voiceBridge.ts's 120s transcribe timeout so OpenRouter timeouts surface cleanly.
const TRANSCRIBE_TIMEOUT = 115_000
const MODEL_ID_RE = /^[A-Za-z0-9._:/@+-]{1,200}$/

const NO_KEY = 'Add an OpenRouter API key in OpenRouter Voice settings.'
const BAD_KEY = 'OpenRouter rejected the API key. Check it in OpenRouter Voice settings.'
const NO_CONNECTION = 'Could not connect to OpenRouter.'
const AUDIO_TOO_LARGE = 'The recording is too large to send (limit 18 MiB).'

const PRIORITY_AUDIO_LLMS = [
  'google/gemini-3.8-flash',
  'google/gemini-4-hydrogen',
  'google/gemini-4-neon',
  'google/gemini-3.5-flash-lite',
  'google/gemini-3.5-flash',
  'google/gemini-3.1-flash-lite',
  'google/gemini-4-carbon',
  'google/gemini-4-argon',
  'google/gemini-3.1-pro-preview',
]

const PRIORITY_STT_MODELS = [
  'google/gemini-3.5-transcribe',
  'openai/gpt-transcribe',
  'openai/gpt-4o-transcribe',
  'openai/gpt-4o-mini-transcribe',
  'mistralai/voxtral-small-transcribe-3-0',
  'mistralai/voxtral-mini-transcribe-3-0',
  'elevenlabs/scribe-v2',
  'deepgram/nova-3',
  'openai/whisper-large-v3-turbo',
  'openai/whisper-large-v3',
]

const SECONDARY_AUDIO_LLMS = [
  'openai/gpt-audio-mini',
  'openai/gpt-audio',
  'openai/gpt-6.3-astra',
  'qwen/qwen3.8-omni-flash',
  'mistralai/voxtral-small-24b-2507',
]

const PRIORITY_AUDIO_INDEX = new Map(PRIORITY_AUDIO_LLMS.map((id, index) => [id, index]))
const PRIORITY_STT_INDEX = new Map(PRIORITY_STT_MODELS.map((id, index) => [id, index]))
const SECONDARY_AUDIO_INDEX = new Map(SECONDARY_AUDIO_LLMS.map((id, index) => [id, index]))

const FALLBACK_DEFS = [
  { id: 'google/gemini-3.8-flash', label: 'Gemini 3.8 Flash', kind: 'chat', supportsTemperature: true, supportsReasoning: true, reasoningMandatory: true, supportedEfforts: ['high', 'medium', 'low'] },
  { id: 'google/gemini-4-hydrogen', label: 'Gemini 4 Hydrogen', kind: 'chat', supportsTemperature: true, supportsReasoning: true, reasoningMandatory: true, supportedEfforts: ['high', 'medium', 'low'] },
  { id: 'google/gemini-4-neon', label: 'Gemini 4 Neon', kind: 'chat', supportsTemperature: true, supportsReasoning: true, reasoningMandatory: true, supportedEfforts: ['high', 'medium', 'low'] },
  { id: 'google/gemini-3.5-transcribe', label: 'Gemini 3.5 Transcribe', kind: 'stt', supportsKeyterms: true },
  { id: 'google/gemini-3.5-flash-lite', label: 'Gemini 3.5 Flash Lite', kind: 'chat', supportsTemperature: true, supportsReasoning: true, reasoningMandatory: false, supportedEfforts: ['high', 'medium', 'low', 'minimal'] },
  { id: 'google/gemini-3.1-flash-lite', label: 'Gemini 3.1 Flash Lite', kind: 'chat', supportsTemperature: true, supportsReasoning: true, reasoningMandatory: false, supportedEfforts: ['high', 'medium', 'low', 'minimal', 'none'] },
  { id: 'openai/gpt-transcribe', label: 'GPT Transcribe', kind: 'stt', supportsKeyterms: false },
  { id: 'openai/gpt-4o-transcribe', label: 'GPT-4o Transcribe', kind: 'stt', supportsKeyterms: false },
  { id: 'openai/gpt-audio-mini', label: 'GPT Audio Mini', kind: 'chat', supportsTemperature: true, supportsReasoning: false },
  { id: 'mistralai/voxtral-small-transcribe-3-0', label: 'Voxtral Small Transcribe 3.0', kind: 'stt', supportsKeyterms: true },
  { id: 'qwen/qwen3.8-omni-flash', label: 'Qwen 3.8 Omni Flash', kind: 'chat', supportsTemperature: true, supportsReasoning: false },
  { id: 'elevenlabs/scribe-v2', label: 'ElevenLabs Scribe v2', kind: 'stt', supportsKeyterms: true },
  { id: 'deepgram/nova-3', label: 'Deepgram Nova-3', kind: 'stt', supportsKeyterms: true },
  { id: 'openai/whisper-large-v3-turbo', label: 'Whisper Large v3 Turbo', kind: 'stt', supportsKeyterms: false },
]

/** Shown when the live catalog cannot be fetched. */
export const FALLBACK_MODELS = FALLBACK_DEFS.map(item => ({
  id: item.id,
  label: item.label,
  description: item.kind === 'stt' ? 'Speech-to-Text' : 'Audio LLM',
  sizeLabel: item.kind === 'stt' ? 'STT' : 'Audio LLM',
}))

const FALLBACK_META = new Map(FALLBACK_DEFS.map(item => [item.id, item]))
const FALLBACK_STT = new Set(FALLBACK_DEFS.filter(item => item.kind === 'stt').map(item => item.id))

export const validKey = key =>
  typeof key === 'string' && key.length > 0 && key.length <= MAX_KEY && /^[!-~]+$/.test(key)

/** Plain https:// URL with no credentials, query, or fragment. */
export function baseUrl(value) {
  const raw = typeof value === 'string' && value.trim() ? value.trim() : DEFAULT_BASE_URL
  let url
  try { url = new URL(raw) } catch { url = null }
  if (!url || url.protocol !== 'https:' || url.username || url.password || url.search || url.hash) {
    throw new Error('The OpenRouter base URL must be a plain https:// address.')
  }
  return url.href.replace(/\/+$/, '')
}

const header = (value, fallback) =>
  (typeof value === 'string' ? value.replace(/[^ -~]/g, '').trim().slice(0, 256) : '') || fallback

export function scrub(text, key) {
  let clean = String(text ?? '')
  if (key) clean = clean.split(key).join('[redacted]')
  return clean.replace(/\s+/g, ' ').trim().slice(0, MAX_ERROR)
}

function errorText(error) {
  if (typeof error === 'string') return error
  return typeof error?.message === 'string' ? error.message : ''
}

function explain(prefix, detail, key) {
  const message = scrub(detail, key)
  return message ? prefix.replace(/\.$/, '') + ': ' + message : prefix
}

function statusError(status, body, key, { isStt = false, language = 'auto' } = {}) {
  let detail = ''
  try { detail = errorText(JSON.parse(body)?.error) } catch { /* Not JSON. */ }
  if (status === 401) return new Error(BAD_KEY)
  if (status === 400 && isStt && language !== 'auto' && /lang/i.test(detail)) {
    const base = explain('This speech-to-text model does not support the selected language.', detail, key)
    return new Error(base + ' Try Gemini 3.8 Flash or switch Language to Auto-detect.')
  }
  const failure = {
    402: 'OpenRouter credits are required for this request.',
    403: 'OpenRouter blocked this request.',
    408: 'OpenRouter timed out.',
    413: 'The audio recording exceeded OpenRouter size limits.',
    429: 'OpenRouter rate limit reached.',
    502: 'The selected OpenRouter voice model is unavailable right now.',
    503: 'The selected OpenRouter voice model is unavailable right now.',
  }[status] ?? 'OpenRouter could not transcribe the audio. Check the selected model and try again.'
  return new Error(explain(failure, detail, key))
}

/** Encodes bytes to standard base64 in 3-byte-aligned 32,766-byte chunks (safe in WKWebView). */
export function encodeBase64(bytes) {
  const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes)
  if (!view.byteLength) return ''
  const parts = []
  for (let offset = 0; offset < view.byteLength; offset += BASE64_CHUNK_BYTES) {
    const end = Math.min(offset + BASE64_CHUNK_BYTES, view.byteLength)
    let binary = ''
    for (let i = offset; i < end; i++) binary += String.fromCharCode(view[i])
    parts.push(btoa(binary))
  }
  return parts.join('')
}

/** Picks the lowest valid reasoning effort for a reasoning-capable model, or null if non-reasoning. */
export function lowestReasoning(meta) {
  if (!meta?.supportsReasoning) return null
  const efforts = meta.supportedEfforts
  if (Array.isArray(efforts) && efforts.length) {
    const order = meta.reasoningMandatory === true
      ? ['minimal', 'low', 'medium', 'high', 'xhigh']
      : ['none', 'minimal', 'low', 'medium', 'high', 'xhigh']
    for (const effort of order) {
      if (efforts.includes(effort)) return { effort, exclude: true }
    }
    const fallback = meta.reasoningMandatory === true
      ? efforts.find(effort => effort !== 'none')
      : efforts[0]
    return { effort: fallback || 'low', exclude: true }
  }
  return { effort: meta.reasoningMandatory === false ? 'none' : 'low', exclude: true }
}

function shortLabel(name, id) {
  const raw = typeof name === 'string' && name.trim() ? name.trim() : id
  const colon = raw.indexOf(': ')
  const trimmed = colon > 0 && colon < 28 ? raw.slice(colon + 2).trim() : raw
  return (trimmed || raw).slice(0, 100)
}

function isExcludedModelId(id) {
  if (typeof id !== 'string' || !MODEL_ID_RE.test(id)) return true
  if (id.startsWith('~')) return true
  if (id.endsWith(':batch') || id.includes(':batch:')) return true
  if (id === 'openrouter/auto' || id.startsWith('openrouter/auto:') || id === 'typesafe/jev-router') return true
  return false
}

function hasKeytermsSupport(item) {
  if (Array.isArray(item?.supported_parameters) && item.supported_parameters.includes('keyterms')) return true
  const outputs = item?.output_modalities ?? item?.architecture?.output_modalities
  if (Array.isArray(outputs)) {
    for (const out of outputs) {
      const params = out?.supported_parameters
      if (Array.isArray(params) && params.includes('keyterms')) return true
      if (
        params &&
        typeof params === 'object' &&
        Object.prototype.hasOwnProperty.call(params, 'keyterms') &&
        params.keyterms !== false
      ) {
        return true
      }
    }
  }
  return false
}

function rankTuple(item) {
  const id = item.id
  const created = Number.isFinite(item.created) ? item.created : 0
  if (item.kind === 'chat') {
    if (PRIORITY_AUDIO_INDEX.has(id)) return [0, PRIORITY_AUDIO_INDEX.get(id), 0, id]
    if (id.startsWith('google/gemini-')) return [1, 0, -created, id]
    if (SECONDARY_AUDIO_INDEX.has(id)) return [4, SECONDARY_AUDIO_INDEX.get(id), 0, id]
    return [5, 0, -created, id]
  }
  if (PRIORITY_STT_INDEX.has(id)) return [2, PRIORITY_STT_INDEX.get(id), 0, id]
  return [3, 0, -created, id]
}

function compareRanked(a, b) {
  const ra = rankTuple(a)
  const rb = rankTuple(b)
  for (let i = 0; i < 3; i++) {
    if (ra[i] !== rb[i]) return ra[i] - rb[i]
  }
  return ra[3] < rb[3] ? -1 : ra[3] > rb[3] ? 1 : 0
}

/** Builds a normalized, ranked voice model catalog from OpenRouter's two model endpoints. */
export function buildVoiceCatalog(chatEntries = [], sttEntries = []) {
  const seen = new Set()
  const collected = []
  const meta = new Map()
  const transcriptionsAPI = new Set()

  for (const item of Array.isArray(chatEntries) ? chatEntries : []) {
    const id = item?.id
    if (isExcludedModelId(id) || seen.has(id)) continue
    const input = item?.architecture?.input_modalities ?? []
    const output = item?.architecture?.output_modalities ?? []
    if (!Array.isArray(input) || !input.includes('audio')) continue
    if (!Array.isArray(output) || !output.includes('text')) continue
    seen.add(id)
    const params = Array.isArray(item?.supported_parameters) ? item.supported_parameters : null
    const reasoningObj = item?.reasoning && typeof item.reasoning === 'object' ? item.reasoning : null
    const supportedEfforts = Array.isArray(reasoningObj?.supported_efforts) ? [...reasoningObj.supported_efforts] : null
    const supportsReasoning =
      Boolean(params?.includes('reasoning')) ||
      Boolean(supportedEfforts?.length) ||
      reasoningObj?.mandatory === true
    const reasoningMandatory = typeof reasoningObj?.mandatory === 'boolean' ? reasoningObj.mandatory : null
    const supportsTemperature = params && params.length ? params.includes('temperature') : true
    const entryMeta = {
      kind: 'chat',
      supportsTemperature,
      supportsReasoning,
      supportedEfforts,
      reasoningMandatory,
    }
    meta.set(id, entryMeta)
    const isFree = id.endsWith(':free')
    collected.push({
      id,
      kind: 'chat',
      created: Number(item?.created) || 0,
      model: {
        id,
        label: shortLabel(item?.name, id),
        description: 'Audio LLM',
        sizeLabel: isFree ? 'Audio LLM · Free' : 'Audio LLM',
      },
    })
  }

  for (const item of Array.isArray(sttEntries) ? sttEntries : []) {
    const id = item?.id
    if (isExcludedModelId(id) || seen.has(id)) continue
    seen.add(id)
    transcriptionsAPI.add(id)
    meta.set(id, {
      kind: 'stt',
      supportsKeyterms: hasKeytermsSupport(item),
    })
    collected.push({
      id,
      kind: 'stt',
      created: Number(item?.created) || 0,
      model: {
        id,
        label: shortLabel(item?.name, id),
        description: 'Speech-to-Text',
        sizeLabel: 'STT',
      },
    })
  }

  collected.sort(compareRanked)
  return {
    models: collected.map(entry => entry.model),
    meta,
    transcriptionsAPI,
  }
}

function extractChatContent(message) {
  const content = message?.content
  if (typeof content === 'string') return content
  if (Array.isArray(content)) {
    let out = ''
    for (const part of content) {
      if (typeof part === 'string') out += part
      else if (part && typeof part === 'object' && part.type === 'text' && typeof part.text === 'string') {
        out += part.text
      }
    }
    return out
  }
  return ''
}

export function createClient(api) {
  let catalog = null
  let catalogInFlight = null
  let catalogInFlightGen = -1
  let generation = 0
  let cachedConfig = null
  let configInFlight = null
  let configGen = 0
  const CONFIG_TTL = 30_000

  /** Global settings only: a vault can never redirect the API key or audio. */
  async function config() {
    if (cachedConfig && Date.now() < cachedConfig.until) return cachedConfig.value
    if (configInFlight) return configInFlight
    const started = configGen
    const pending = (async () => {
      const saved = (await api.storage.get({ scope: 'global' })) ?? {}
      const value = {
        base: baseUrl(saved.baseUrl),
        defaultModel: typeof saved.defaultModel === 'string' && MODEL_ID_RE.test(saved.defaultModel.trim())
          ? saved.defaultModel.trim()
          : DEFAULT_MODEL,
        defaultLanguage: normalizeLanguage(saved.defaultLanguage),
        headers: {
          'HTTP-Referer': header(saved.siteUrl, 'https://edzet.com'),
          'X-Title': header(saved.appTitle, 'Edzet'),
        },
      }
      if (started === configGen) cachedConfig = { value, until: Date.now() + CONFIG_TTL }
      return value
    })()
    configInFlight = pending
    try {
      return await pending
    } finally {
      if (configInFlight === pending) configInFlight = null
    }
  }

  async function secret() {
    const key = ((await api.secrets.get('apiKey')) ?? '').trim()
    if (!validKey(key)) throw new Error(NO_KEY)
    return key
  }

  async function send(path, { key, json, signal, timeoutMs = 15_000, method = json ? 'POST' : 'GET' } = {}) {
    const { base, headers } = await config()
    try {
      return await api.net.request({
        url: base + path,
        method,
        json,
        signal,
        timeoutMs,
        followRedirects: false,
        headers: key ? { ...headers, Authorization: 'Bearer ' + key } : headers,
      })
    } catch (cause) {
      if (signal?.aborted) throw cause
      throw new Error(NO_CONNECTION)
    }
  }

  async function entries(path) {
    const response = await send(path, { timeoutMs: 6000 })
    if (response.status !== 200) throw new Error(NO_CONNECTION)
    const parsed = JSON.parse(response.text)
    return Array.isArray(parsed?.data) ? parsed.data : []
  }

  async function fetchCatalog() {
    const [chatEntries, sttEntries] = await Promise.all([
      entries('/models'),
      entries('/audio/transcriptions/models').catch(() => []),
    ])
    const built = buildVoiceCatalog(chatEntries, sttEntries)
    if (!built.models.length) throw new Error(NO_CONNECTION)
    return built
  }

  async function loadCatalog() {
    if (catalog && Date.now() < catalog.until) return catalog
    if (catalogInFlight && catalogInFlightGen === generation) return catalogInFlight
    const started = generation
    const pending = (async () => {
      let next
      try {
        next = { ...(await fetchCatalog()), until: Date.now() + CATALOG_TTL }
      } catch {
        next = catalog
          ? { ...catalog, until: Date.now() + RETRY_TTL }
          : { models: FALLBACK_MODELS, meta: FALLBACK_META, transcriptionsAPI: FALLBACK_STT, until: Date.now() + RETRY_TTL }
      }
      if (started === generation) catalog = next
      return next
    })()
    catalogInFlight = pending
    catalogInFlightGen = started
    try {
      return await pending
    } finally {
      if (catalogInFlight === pending) catalogInFlight = null
    }
  }

  async function transcribe(audio, options, ctx) {
    const signal = ctx?.signal
    if (signal?.aborted) throw signal.reason ?? new DOMException('Dictation cancelled.', 'AbortError')

    const key = await secret()
    const cfg = await config()
    const requestedModel = typeof options?.model === 'string' && options.model.trim()
      ? options.model.trim()
      : cfg.defaultModel
    const language = normalizeLanguage(options?.language || cfg.defaultLanguage)

    const wav = audio?.toWav?.()
    if (!(wav instanceof Uint8Array) || wav.byteLength <= 44) return { text: '' }
    if (wav.byteLength > MAX_WAV_BYTES) throw new Error(AUDIO_TOO_LARGE)

    // Avoid blocking the first transcription on a 1–6s cold /models fetch when
    // metadata for the requested model is already known in FALLBACK_META.
    let modelMeta = null
    let isStt = false
    if (catalog && Date.now() < catalog.until) {
      modelMeta = catalog.meta.get(requestedModel) ?? FALLBACK_META.get(requestedModel)
      isStt = catalog.transcriptionsAPI.has(requestedModel) || modelMeta?.kind === 'stt'
    } else if (FALLBACK_META.has(requestedModel)) {
      modelMeta = FALLBACK_META.get(requestedModel)
      isStt = FALLBACK_STT.has(requestedModel) || modelMeta?.kind === 'stt'
    } else {
      const loaded = await loadCatalog()
      if (signal?.aborted) throw signal.reason ?? new DOMException('Dictation cancelled.', 'AbortError')
      modelMeta = loaded.meta.get(requestedModel) ?? FALLBACK_META.get(requestedModel)
      isStt = loaded.transcriptionsAPI.has(requestedModel) || modelMeta?.kind === 'stt'
    }
    const base64Wav = encodeBase64(wav)

    ctx?.progress?.('Transcribing with OpenRouter…')

    if (isStt) {
      const payload = {
        model: requestedModel,
        input_audio: { data: base64Wav, format: 'wav' },
        response_format: 'json',
      }
      if (language !== 'auto') payload.language = language
      if (modelMeta?.supportsKeyterms) {
        const keyterms = extractKeyterms(options?.prompt)
        if (keyterms.length) payload.keyterms = keyterms
      }
      const response = await send('/audio/transcriptions', {
        key,
        json: payload,
        signal,
        timeoutMs: TRANSCRIBE_TIMEOUT,
      })
      if (signal?.aborted) throw signal.reason ?? new DOMException('Dictation cancelled.', 'AbortError')
      if (response.status !== 200) {
        throw statusError(response.status, response.text, key, { isStt: true, language })
      }
      let result
      try { result = JSON.parse(response.text) } catch {
        throw new Error('OpenRouter returned an invalid transcription response.')
      }
      if (result?.error) {
        throw new Error(explain('OpenRouter could not transcribe the audio.', errorText(result.error), key))
      }
      const text = cleanTranscript(typeof result?.text === 'string' ? result.text : '')
      const out = { text }
      if (typeof result?.language === 'string' && result.language.trim()) out.language = result.language.trim()
      else if (language !== 'auto') out.language = language
      if (Array.isArray(result?.segments) && result.segments.length) out.segments = result.segments
      return out
    }

    const payload = {
      model: requestedModel,
      stream: false,
      modalities: ['text'],
      max_tokens: 8192,
      messages: [
        { role: 'system', content: SYSTEM_PROMPT },
        {
          role: 'user',
          content: [
            { type: 'text', text: buildUserPrompt({ language, prompt: options?.prompt }) },
            { type: 'input_audio', input_audio: { data: base64Wav, format: 'wav' } },
          ],
        },
      ],
    }
    if (!modelMeta || modelMeta.supportsTemperature !== false) payload.temperature = 0
    const reasoning = lowestReasoning(modelMeta)
    if (reasoning) payload.reasoning = reasoning

    const response = await send('/chat/completions', {
      key,
      json: payload,
      signal,
      timeoutMs: TRANSCRIBE_TIMEOUT,
    })
    if (signal?.aborted) throw signal.reason ?? new DOMException('Dictation cancelled.', 'AbortError')
    if (response.status !== 200) {
      throw statusError(response.status, response.text, key, { isStt: false, language })
    }
    let result
    try { result = JSON.parse(response.text) } catch {
      throw new Error('OpenRouter returned an invalid transcription response.')
    }
    const failed = result?.error ?? result?.choices?.find(choice => choice?.error)?.error
    if (failed) {
      throw new Error(explain('OpenRouter could not transcribe the audio.', errorText(failed), key))
    }
    const choice = result?.choices?.[0]
    const rawText = extractChatContent(choice?.message)
    if (!rawText.trim()) {
      if (choice?.message?.refusal) {
        throw new Error(explain('The model declined to transcribe this audio.', choice.message.refusal, key))
      }
      if (choice?.finish_reason === 'content_filter') {
        throw new Error("OpenRouter's provider stopped transcription with its content filter.")
      }
      if (choice?.finish_reason === 'error') {
        throw new Error('OpenRouter stopped transcription with an error.')
      }
    }
    const text = cleanTranscript(rawText)
    return language !== 'auto' ? { text, language } : { text }
  }

  /** Lightweight authenticated check via GET /key for the Settings Test button. */
  async function testConnection() {
    const key = await secret()
    const response = await send('/key', { key })
    if (response.status !== 200) throw statusError(response.status, response.text, key)
    try { return JSON.parse(response.text)?.data ?? {} } catch { throw new Error(NO_CONNECTION) }
  }

  return {
    config,
    transcribe,
    testConnection,
    keyInfo: testConnection,
    listModels: async () => (await loadCatalog()).models,
    forgetConfig() {
      configGen++
      cachedConfig = null
      configInFlight = null
    },
    forget() {
      generation++
      catalog = null
      catalogInFlight = null
      configGen++
      cachedConfig = null
      configInFlight = null
    },
  }
}
