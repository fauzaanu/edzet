// The OpenRouter API through api.net: the model catalog, streamed chat
// completions with Edzet's tools, images and the key's credit. Everything
// shown to the user is bounded and has the key taken out.

export const DEFAULT_BASE_URL = 'https://openrouter.ai/api/v1'
export const DEFAULT_MODEL = 'openrouter/auto'
export const IMAGE_MODEL = 'google/gemini-nano-banana-3'
const IMAGE_PREFERENCES = [IMAGE_MODEL, 'google/gemini-3.1-flash-image', 'google/gemini-2.5-flash-image']

const EFFORTS = ['minimal', 'low', 'medium', 'high', 'xhigh']
const MAX_ROUNDS = 128
const MAX_TOOL_ARGS = 4 * 1024 * 1024
const MAX_LINE = 32 * 1024 * 1024
const MAX_ERROR = 300
const MAX_KEY = 4096
const DELTA = 32 * 1024
const CATALOG_TTL = 10 * 60 * 1000
const RETRY_TTL = 30 * 1000
// Edzet stops a run that goes quiet, so a request may stay open for as long
// as the network proxy allows.
const REQUEST_TIMEOUT = 30 * 60 * 1000

const NO_KEY = 'Add an OpenRouter API key in OpenRouter settings.'
const BAD_KEY = 'OpenRouter rejected the API key. Check it in OpenRouter settings.'
const NO_TOOLS = 'The selected OpenRouter model does not support tool calling, so it cannot read or edit your workspace. Choose a model that supports tools.'
const NO_TEXT = 'OpenRouter returned no complete text response.'
const NO_CONNECTION = 'Could not connect to OpenRouter'
const NO_IMAGE = 'OpenRouter returned no supported image within 16 MiB.'

/** Shown when the live catalog cannot be fetched. */
export const FALLBACK_MODELS = [
  { id: DEFAULT_MODEL, label: 'OpenRouter Auto' },
  { id: 'google/gemini-3.8-flash', label: 'Gemini 3.8 Flash' },
  { id: 'anthropic/claude-sonnet-5.5', label: 'Claude Sonnet 5.5' },
  { id: IMAGE_MODEL, label: 'Google: Nano Banana 3', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
  { id: 'google/gemini-3.1-flash-image', label: 'Google: Nano Banana 2 (Gemini 3.1 Flash Image)', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
  { id: 'google/gemini-2.5-flash-image', label: 'Google: Nano Banana (Gemini 2.5 Flash Image)', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
  { id: 'openai/gpt-5-image', label: 'GPT-5 Image', image: true, supportsImageOutput: true, imageEdit: true },
]

export const validKey = key => typeof key === 'string' && key.length > 0 && key.length <= MAX_KEY && /^[!-~]+$/.test(key)

/** The base URL to use, or an error. Only https, so the key is never sent in the clear. */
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

function scrub(text, key) {
  let clean = String(text ?? '')
  if (key) clean = clean.split(key).join('[redacted]')
  return clean.replace(/\s+/g, ' ').trim().slice(0, MAX_ERROR)
}

/** The words of an OpenRouter error object. */
function errorText(error) {
  if (typeof error === 'string') return error
  return typeof error?.message === 'string' ? error.message : ''
}

function explain(prefix, detail, key) {
  const message = scrub(detail, key)
  return message ? prefix.replace(/\.$/, '') + ': ' + message : prefix
}

function statusError(status, body, key, tools) {
  let detail = ''
  try { detail = errorText(JSON.parse(body)?.error) } catch { /* Not JSON. */ }
  if (tools && (status === 400 || status === 404) && /tool/i.test(detail)) return new Error(explain(NO_TOOLS, detail, key))
  if (status === 401) return new Error(BAD_KEY)
  const failure = {
    402: 'OpenRouter credits are required for this request.',
    403: 'OpenRouter blocked this request.',
    408: 'OpenRouter timed out.',
    429: 'OpenRouter rate limit reached.',
    502: 'The selected OpenRouter model is unavailable right now.',
    503: 'The selected OpenRouter model is unavailable right now.',
  }[status] ?? 'OpenRouter could not complete the request. Check the selected model and try again.'
  return new Error(explain(failure, detail, key))
}

/** Bound complete and fragmented lines in bytes. Scan each chunk only once,
 * even for multi-megabyte Gemini signatures and inline images. */
async function* lines(chunks) {
  const decoder = new TextDecoder()
  let pending = '', bytes = 0
  for await (const chunk of chunks) {
    let start = 0
    for (let i = 0; i <= chunk.length; i++) {
      const partial = i === chunk.length
      if (!partial && chunk[i] !== 10 && chunk[i] !== 13) continue
      bytes += i - start
      if (bytes > MAX_LINE) throw new Error('OpenRouter stream line exceeded 32 MiB.')
      pending += decoder.decode(chunk.subarray(start, i), { stream: partial })
      if (partial) break
      if (pending) yield pending
      pending = ''
      bytes = 0
      start = i + 1
    }
  }
  pending += decoder.decode()
  if (pending) yield pending
}

async function body(handle) {
  const decoder = new TextDecoder()
  let text = ''
  try {
    for await (const chunk of handle) {
      text += decoder.decode(chunk, { stream: true })
      if (text.length > 64 * 1024) break
    }
  } catch { /* The status already says what failed. */ }
  return text
}

function emit(send, text) {
  for (let at = 0; at < text.length; at += DELTA) send(text.slice(at, at + DELTA))
}

/** Joins the streamed fragments of one reasoning detail, to send them back with the tool calls. */
function addDetail(details, detail) {
  if (!detail || typeof detail !== 'object') return
  const last = details.at(-1)
  if (last && last.type === detail.type && last.index === detail.index && last.id === detail.id) {
    let merged = false
    for (const field of ['text', 'summary']) {
      if (typeof detail[field] !== 'string') continue
      last[field] = (typeof last[field] === 'string' ? last[field] : '') + detail[field]
      merged = true
    }
    if (merged) {
      for (const [name, value] of Object.entries(detail)) {
        if (name !== 'text' && name !== 'summary' && value !== null) last[name] = value
      }
      return
    }
  }
  details.push({ ...detail })
}

/** Reads one streamed completion: emits its text and thinking, and returns the rest. */
async function readTurn(handle, ctx, key) {
  const turn = { text: '', refusal: '', stop: '', calls: [], reasoning: [], hasImages: false }
  const byIndex = new Map()
  let size = 0
  let finished = false
  try {
    for await (const raw of lines(handle)) {
      const line = raw.trimStart() // Includes a UTF-8 BOM.
      if (!line.startsWith('data:')) {
        // SSE comments, event, id, retry and other metadata.
        ctx.heartbeat()
        continue
      }
      const data = line.slice(5).trim()
      if (!data) { ctx.heartbeat(); continue }
      if (data === '[DONE]') { finished = true; break }
      let chunk
      try { chunk = JSON.parse(data) } catch (cause) {
        // Engine messages can quote arbitrary private input. Only report a
        // numeric position when available, never the raw message or line.
        const offset = /at position (\d{1,8})\b/.exec(cause.message)?.[1]
        throw new Error('OpenRouter stream contained invalid JSON' + (offset ? ' at position ' + offset : '') +
          ' (' + data.length + ' characters).')
      }
      if (!chunk || typeof chunk !== 'object' || (chunk.choices != null && !Array.isArray(chunk.choices))) {
        throw new Error('OpenRouter returned an unexpected stream event.')
      }
      if (chunk.error) throw new Error(explain('OpenRouter stopped with an error.', errorText(chunk.error), key))
      let shown = false
      for (const choice of chunk.choices ?? []) {
        if (choice.error || choice.finish_reason === 'error') {
          throw new Error(explain('OpenRouter stopped with an error.', errorText(choice.error), key))
        }
        const delta = choice.delta ?? choice.message ?? {}
        let thinking = delta.reasoning || delta.reasoning_content || ''
        const fromDetails = !thinking
        for (const detail of delta.reasoning_details ?? []) {
          addDetail(turn.reasoning, detail)
          if (!fromDetails) continue
          if (detail?.type === 'reasoning.text') thinking += detail.text ?? ''
          else if (detail?.type === 'reasoning.summary') thinking += detail.summary ?? ''
        }
        if (thinking) { emit(ctx.emitThinking, thinking); shown = true }
        if (delta.images?.length || choice.message?.images?.length) turn.hasImages = true
        for (const part of Array.isArray(delta.content) ? delta.content : [delta.content]) {
          const text = typeof part === 'string' ? part : typeof part?.text === 'string' ? part.text : ''
          if (part?.image_url || part?.inline_data || part?.inlineData || text.startsWith('data:image/')) {
            turn.hasImages = true
          } else if (text) {
            turn.text += text
            emit(ctx.emitText, text)
            shown = true
          }
        }
        for (const part of delta.tool_calls ?? []) {
          let call = byIndex.get(part.index ?? 0)
          if (!call) {
            call = { id: '', type: 'function', function: { name: '', arguments: '' } }
            byIndex.set(part.index ?? 0, call)
            turn.calls.push(call)
          }
          if (part.id) call.id = part.id
          if (part.type) call.type = part.type
          // Gemini can bind a signature to a tool call rather than a
          // reasoning detail. Echo it only to the model on the next round.
          const signature = part.extra_content?.google?.thought_signature
          if (typeof signature === 'string') call.extra_content = { google: { thought_signature: signature } }
          call.function.name += part.function?.name ?? ''
          call.function.arguments += part.function?.arguments ?? ''
          size += (part.function?.name?.length ?? 0) + (part.function?.arguments?.length ?? 0)
          if (size > MAX_TOOL_ARGS) throw new Error("OpenRouter: the model's tool call exceeded 4 MiB.")
        }
        turn.refusal += delta.refusal || choice.message?.refusal || ''
        if (choice.finish_reason) { finished = true; turn.stop = choice.finish_reason }
      }
      if (!shown) ctx.heartbeat()
    }
  } catch (cause) {
    if (ctx.signal.aborted || cause?.name !== 'PluginNetError') throw cause
    // A cut connection is a failure unless the reply had already finished.
  }
  const cut = turn.stop === 'content_filter' || turn.stop === 'length'
  // Never execute a possibly truncated tool call after a disconnect.
  if (!finished && turn.calls.length) throw new Error('OpenRouter disconnected during a tool call. Please retry.')
  if (!turn.refusal && !finished && !turn.hasImages) throw new Error('OpenRouter disconnected before completing the reply.')
  turn.calls = cut ? [] : turn.calls.map((call, index) => ({ ...call, id: call.id || 'call_' + index + '_' + Date.now().toString(36) }))
  return turn
}

function finish(turn, key, ctx, toolStatus) {
  if (turn.refusal && !turn.text.trim()) throw new Error(explain('The model declined this request.', turn.refusal, key))
  if (turn.stop === 'content_filter') throw new Error("OpenRouter's provider stopped the reply with its content filter.")
  if (turn.stop === 'length') throw new Error('The model reached its output limit, so the reply is incomplete.')
  if (turn.text.trim()) return
  // Chat has no image output channel and requires a final reply after tools.
  // Do not print base64 or claim an inline image was applied to the document.
  if (turn.hasImages) ctx.emitText('The model returned an inline image. Chat cannot apply it as a layer. Use Split Layers on the selected image in Design.')
  else if (toolStatus) ctx.emitText(toolStatus)
  else throw new Error(NO_TEXT)
}

const dataUrl = file => 'data:' + file.mime + ';base64,' + file.data

function userContent(request) {
  if (!request.attachments.length) return request.prompt
  const parts = [{ type: 'text', text: request.prompt }]
  for (const file of request.attachments) {
    if (file.kind === 'image') {
      parts.push({ type: 'text', text: (request.imageOptions?.editMode ? 'Image role: ' : 'Attached image: ') + file.name }, { type: 'image_url', image_url: { url: dataUrl(file) } })
    } else {
      parts.push({ type: 'text', text: 'Attached document (source material): ' + file.name + '\n\n' + file.text })
    }
  }
  return parts
}

/** A PNG, JPEG or WebP data URL as `{ mime, data }`, or null. */
function imageResult(url) {
  const match = /^data:(image\/(?:png|jpeg|webp));base64,([A-Za-z0-9+/]+={0,2})$/.exec(url ?? '')
  return match ? { mime: match[1], data: match[2] } : null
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

  /** Read from this computer's settings only: a folder you open can never redirect your key. */
  async function config() {
    if (cachedConfig && Date.now() < cachedConfig.until) return cachedConfig.value
    if (configInFlight) return configInFlight
    const started = configGen
    const pending = (async () => {
      const saved = await api.storage.get({ scope: 'global' })
      const value = {
        base: baseUrl(saved.baseUrl),
        headers: { 'HTTP-Referer': header(saved.siteUrl, 'https://edzet.com'), 'X-Title': header(saved.appTitle, 'Edzet') },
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
        url: base + path, method, json, signal, timeoutMs, followRedirects: false,
        headers: key ? { ...headers, Authorization: 'Bearer ' + key } : headers,
      })
    } catch (cause) {
      if (signal?.aborted) throw cause
      throw new Error(NO_CONNECTION)
    }
  }

  async function stream(payload, key, signal) {
    const { base, headers } = await config()
    let handle
    try {
      handle = await api.net.stream({
        url: base + '/chat/completions', method: 'POST', json: payload, signal, timeoutMs: REQUEST_TIMEOUT,
        followRedirects: false, headers: { ...headers, Authorization: 'Bearer ' + key },
      })
    } catch (cause) {
      if (signal.aborted) throw cause
      throw new Error(NO_CONNECTION)
    }
    if (handle.status !== 200) throw statusError(handle.status, await body(handle), key, !!payload.tools)
    return handle
  }

  // The public catalogs need no key.
  async function entries(path) {
    const response = await send(path, { timeoutMs: 12_000 })
    if (response.status !== 200) throw new Error(NO_CONNECTION)
    const data = JSON.parse(response.text).data
    return Array.isArray(data) ? data : []
  }

  // OpenRouter's /models returns supported_parameters as a string[], whereas
  // /images/models returns it as a parameter-schema object.
  const hasParam = (params, name) =>
    Array.isArray(params) ? params.includes(name) : Boolean(params && typeof params === 'object' && Object.prototype.hasOwnProperty.call(params, name))

  const modalities = (primary, fallback) => Array.isArray(primary) ? primary : Array.isArray(fallback) ? fallback : []

  async function fetchCatalog() {
    const [listed, images] = await Promise.all([entries('/models').catch(() => []), entries('/images/models').catch(() => [])])
    const models = []
    const imagesAPI = new Map()
    const seen = new Map()
    const add = (item, output, reasoning, tools) => {
      const id = item?.id
      if (typeof id !== 'string' || !/^[A-Za-z0-9._:/@+-]{1,200}$/.test(id) || seen.has(id)) return
      const image = output.includes('image')
      if (!image && output.length && !output.includes('text')) return
      const model = { id, label: String(item.name || id).slice(0, 100) }
      seen.set(id, model)
      // The Auto router picks a text model, so it is never offered for images.
      if (image && id !== DEFAULT_MODEL) {
        model.image = model.supportsImageOutput = true
        const input = modalities(item.architecture?.input_modalities, item.input_modalities)
        model.imageEdit = input.includes('image')
        model.supportsImageConfig = /^google\/gemini-.*(?:image|nano-banana)/.test(id)
          || hasParam(item.supported_parameters, 'image_config')
          || hasParam(item.supported_parameters, 'aspect_ratio')
          || hasParam(item.supported_parameters, 'resolution')
        if (!output.includes('text')) model.imageOnly = true
      }
      if (reasoning) model.efforts = [...EFFORTS]
      if (!tools && id !== DEFAULT_MODEL) model.tools = false
      models.push(model)
    }
    for (const item of listed) {
      const parameters = item?.supported_parameters
      add(item, modalities(item?.architecture?.output_modalities, item?.output_modalities), hasParam(parameters, 'reasoning'), hasParam(parameters, 'tools'))
    }
    // The same ID can support both chat tools and native image generation.
    // Keep the chat entry and merge the Images API's independent capabilities.
    for (const item of images) {
      const output = modalities(item?.architecture?.output_modalities, item?.output_modalities)
      if (!item || item.id === DEFAULT_MODEL) continue
      add(item, output.length ? output : ['image'], false, true)
      const model = seen.get(item.id)
      if (!model) continue
      const params = item.supported_parameters
      const supports = name => !params || hasParam(params, name)
      const maxN = params?.n?.max ?? params?.n?.maximum
      imagesAPI.set(item.id, {
        maxN: Number.isInteger(maxN) && maxN > 0 ? maxN : supports('n') ? 4 : 1,
        hasResolution: hasParam(params, 'resolution'), hasSize: supports('size'),
        hasAspect: supports('aspect_ratio'), hasBackground: supports('background'),
        hasQuality: supports('quality'), hasSeed: supports('seed'),
      })
      model.image = model.supportsImageOutput = true
      model.imageEdit ||= hasParam(params, 'input_references') ||
        modalities(item.architecture?.input_modalities, item.input_modalities).includes('image')
      model.supportsImageConfig ||= ['aspect_ratio', 'resolution', 'size'].some(name => hasParam(params, name))
    }
    if (!models.length) throw new Error(NO_CONNECTION)
    // A Default image run takes the first image model, so the preferred one leads.
    const preferred = IMAGE_PREFERENCES.map(id => seen.get(id)).find(model => model?.image)
    const first = models.findIndex(model => model.image)
    if (preferred && models[first] !== preferred) models.splice(first, 0, ...models.splice(models.indexOf(preferred), 1))
    return { models, imagesAPI }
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
          : { models: FALLBACK_MODELS, imagesAPI: new Map(), until: Date.now() + RETRY_TTL }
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

  async function run(request, ctx) {
    const key = await secret()
    const messages = []
    if (request.system) messages.push({ role: 'system', content: request.system })
    for (const message of request.history) messages.push({ role: message.role, content: message.text })
    messages.push({ role: 'user', content: userContent(request) })
    const payload = { model: request.model, messages, stream: true, modalities: ['text'] }
    if (request.effort) payload.reasoning = { effort: request.effort === 'max' ? 'xhigh' : request.effort }
    if (request.tools.length) {
      payload.tools = request.tools.map(tool => ({ type: 'function',
        function: { name: tool.name, description: tool.description, parameters: tool.inputSchema } }))
    }
    const maxRounds = Number.isInteger(request.maxToolRounds) && request.maxToolRounds >= 1 && request.maxToolRounds <= 500
      ? request.maxToolRounds
      : MAX_ROUNDS
    let toolStatus = ''
    for (let round = 0; round < maxRounds; round++) {
      const turn = await readTurn(await stream(payload, key, ctx.signal), ctx, key)
      ctx.signal.throwIfAborted()
      if (!turn.calls.length) return finish(turn, key, ctx, toolStatus)
      if (!payload.tools) throw new Error("OpenRouter: the model asked for a tool, but Edzet's tools are not available for this run.")
      const assistant = { role: 'assistant', content: turn.text, tool_calls: turn.calls }
      if (turn.reasoning.length) assistant.reasoning_details = turn.reasoning
      messages.push(assistant)
      const parts = []
      toolStatus = 'The tools finished. The model returned no summary.'
      for (const call of turn.calls) {
        ctx.signal.throwIfAborted()
        const result = await callTool(ctx, call.function)
        if (!result.ok) toolStatus = 'A tool reported an error. Check the tool activity for details.'
        messages.push({ role: 'tool', tool_call_id: call.id, content: result.text })
        if (!result.ok || !Array.isArray(result.images)) continue
        for (const url of result.images) {
          if (typeof url !== 'string' || !imageResult(url)) continue
          parts.push({ type: 'text', text: 'Tool output image from ' + call.function.name },
            { type: 'image_url', image_url: { url } })
        }
      }
      // Keep the assistant's tool calls and all matching replies together.
      // Vision models receive the images in the same format as attachments.
      if (parts.length) messages.push({ role: 'user', content: parts })
    }
    throw new Error("OpenRouter: the model reached Edzet's limit of " + maxRounds + ' tool rounds, so the reply is incomplete.')
  }

  /** One tool call. Mistakes go back to the model so it can correct itself. */
  async function callTool(ctx, { name, arguments: raw }) {
    let args
    try { args = JSON.parse(raw.trim() || '{}') } catch { args = null }
    if (!args || typeof args !== 'object' || Array.isArray(args)) return { ok: false, text: 'Error: tool arguments must be one JSON object.' }
    if (!/^[A-Za-z0-9_.:-]{1,128}$/.test(name)) return { ok: false, text: 'Error: unknown tool.' }
    return ctx.callTool(name, args)
  }

  async function generateImage(request, ctx) {
    const key = await secret()
    const { models, imagesAPI } = await loadCatalog()
    const signal = ctx.signal
    const native = imagesAPI.get(request.model)
    const options = request.imageOptions ?? {}
    const count = Math.min(4, Math.max(1, Math.trunc(options.count) || 1))
    let payload
    if (native) {
      const references = request.attachments.filter(file => file.kind === 'image')
        .map(file => ({ type: 'image_url', image_url: { url: dataUrl(file) } }))
      payload = { model: request.model, prompt: request.prompt, response_format: 'b64_json' }
      if (options.quality && native.hasQuality) payload.quality = options.quality
      if (options.background && native.hasBackground) payload.background = options.background
      if (options.aspectRatio && native.hasAspect) payload.aspect_ratio = options.aspectRatio
      if (options.imageSize && native.hasResolution) payload.resolution = options.imageSize
      else if (options.imageSize && native.hasSize) payload.size = options.imageSize
      if (references.length) payload.input_references = references
    } else {
      const imageOnly = models.find(model => model.id === request.model)?.imageOnly
      payload = { model: request.model, messages: [{ role: 'user', content: userContent(request) }], stream: false,
        modalities: imageOnly ? ['image'] : ['image', 'text'] }
      if (options.aspectRatio || options.imageSize) {
        payload.image_config = {}
        if (options.aspectRatio) payload.image_config.aspect_ratio = options.aspectRatio
        if (options.imageSize) payload.image_config.image_size = options.imageSize
      }
    }
    const images = [], notes = []
    // Chat image models commonly return one choice per call. Only request
    // additional choices when the user explicitly asked for variations.
    do {
      signal?.throwIfAborted()
      if (native) payload.n = Math.min(count - images.length, native.maxN)
      if (options.seed != null && (!native || native.hasSeed)) payload.seed = options.seed + images.length
      const response = await send(native ? '/images' : '/chat/completions',
        { key, json: { ...payload }, signal, timeoutMs: REQUEST_TIMEOUT })
      if (response.status !== 200) throw statusError(response.status, response.text, key, false)
      let result
      try { result = JSON.parse(response.text) } catch { throw new Error('OpenRouter did not return a usable image response.') }
      const failed = result.error ?? result.choices?.find(choice => choice.error)?.error
      if (failed) throw new Error(explain('OpenRouter could not generate the image.', errorText(failed), key))
      const before = images.length
      function add(part) {
        const link = part?.image_url ?? part?.imageUrl
        const url = typeof part === 'string' ? part : link?.url ?? link ?? part?.url
        const inline = part?.inline_data ?? part?.inlineData
        const encoded = part?.b64_json ?? inline?.data
        const mime = part?.media_type ?? part?.mime_type ?? inline?.mime_type ?? inline?.mimeType ?? 'image/png'
        const image = imageResult(encoded ? 'data:' + mime + ';base64,' + encoded : url)
        if (image) images.push(image)
      }
      if (native) {
        for (const item of result.data ?? []) add(item)
      } else for (const { message } of result.choices ?? []) {
        for (const item of message?.images ?? []) add(item)
        const content = message?.content
        for (const part of Array.isArray(content) ? content : [content]) {
          const note = typeof part === 'string' ? part : part?.text
          if (note?.startsWith('data:image/')) add(note)
          else if (note) notes.push(note)
          else add(part)
        }
      }
      if (images.length === before) throw new Error(NO_IMAGE)
    } while (images.length < count)
    return { ...images[0], images, ...(notes.length && { text: notes.join('\n') }) }
  }

  /** The key's own limits from GET /key. */
  async function keyInfo(key) {
    const response = await send('/key', { key, timeoutMs: 8000 })
    if (response.status !== 200) throw statusError(response.status, response.text, key, false)
    try { return JSON.parse(response.text).data ?? {} } catch { throw new Error(NO_CONNECTION) }
  }

  async function credits(key) {
    const response = await send('/credits', { key, timeoutMs: 8000 })
    if (response.status === 401 || response.status === 403) return { permissionsUnavailable: true }
    if (response.status !== 200) throw statusError(response.status, response.text, key, false)
    let data
    try { data = JSON.parse(response.text)?.data } catch { /* Invalid response. */ }
    if (!Number.isFinite(data?.total_credits) || !Number.isFinite(data?.total_usage)) {
      throw new Error('OpenRouter returned no valid credit balance.')
    }
    return { balance: { amount: data.total_credits - data.total_usage, currency: 'USD' } }
  }

  // Validate the inference key separately. A successful /key says nothing
  // about whether this credential can read the shared account balance.
  async function testKey() {
    const key = await secret()
    await keyInfo(key)
    const account = await credits(key).catch(() => null)
    if (!account) return 'The key works. The account balance could not be checked. Try again later.'
    if (account.permissionsUnavailable) {
      return 'The key works, but it cannot read the account balance. For an organization, use an API key created by an organization admin.'
    }
    return 'The key works and can read the account balance.'
  }

  async function quota() {
    const key = await secret()
    // The key's spending cap is independent of the account's remaining credits.
    const [account, info] = await Promise.all([
      credits(key).catch(error => ({ unavailable: error.message })),
      keyInfo(key).catch(() => null),
    ])
    const result = { plan: 'API', ...account }
    if (Number.isFinite(info?.limit) && info.limit > 0) {
      const left = Number.isFinite(info.limit_remaining) ? info.limit_remaining
        : Number.isFinite(info.usage) ? info.limit - info.usage : null
      if (left !== null) {
        const remaining = left.toLocaleString('en-US', { style: 'currency', currency: 'USD' })
        result.windows = [{ label: 'Key limit · ' + remaining + ' remaining', percentLeft: Math.max(0, Math.min(100, 100 * left / info.limit)) }]
      }
    }
    return result
  }

  return {
    run,
    generateImage,
    quota,
    testKey,
    listModels: async () => (await loadCatalog()).models,
    /** Forgets the catalog and cached config, so the next call asks again. */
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
