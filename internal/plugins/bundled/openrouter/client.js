// The OpenRouter API through api.net: the model catalog, streamed chat
// completions with Edzet's tools, images and the key's credit. Everything
// shown to the user is bounded and has the key taken out.

export const DEFAULT_BASE_URL = 'https://openrouter.ai/api/v1'
export const DEFAULT_MODEL = 'openrouter/auto'
export const IMAGE_MODEL = 'google/gemini-2.5-flash-image'

const EFFORTS = ['minimal', 'low', 'medium', 'high', 'xhigh']
const MAX_ROUNDS = 128
const MAX_TOOL_ARGS = 4 * 1024 * 1024
const MAX_LINE = 2 * 1024 * 1024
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
  { id: 'google/gemini-nano-banana-3', label: 'Google: Nano Banana 3', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
  { id: IMAGE_MODEL, label: 'Google: Nano Banana (Gemini 2.5 Flash Image)', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
  { id: 'google/gemini-3.1-flash-image', label: 'Google: Nano Banana 2 (Gemini 3.1 Flash Image)', image: true, supportsImageOutput: true, imageEdit: true, supportsImageConfig: true },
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

/** The lines of a streamed body, across chunk borders. */
async function* lines(chunks) {
  const decoder = new TextDecoder()
  let pending = ''
  for await (const chunk of chunks) {
    pending += decoder.decode(chunk, { stream: true })
    let pos = 0
    for (let end = pending.indexOf('\n', pos); end >= 0; end = pending.indexOf('\n', pos)) {
      const line = end > pos && pending.charCodeAt(end - 1) === 13
        ? pending.slice(pos, end - 1)
        : pending.slice(pos, end)
      yield line
      pos = end + 1
    }
    if (pos > 0) pending = pending.slice(pos)
    if (pending.length > MAX_LINE) throw new Error('OpenRouter returned an invalid stream.')
  }
  pending += decoder.decode()
  if (pending) yield pending.endsWith('\r') ? pending.slice(0, -1) : pending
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
  const turn = { text: '', refusal: '', stop: '', calls: [], reasoning: [] }
  const byIndex = new Map()
  let size = 0
  let finished = false
  try {
    for await (const line of lines(handle)) {
      if (!line) continue
      if (!line.startsWith('data:')) {
        // Includes the ": OPENROUTER PROCESSING" keep-alive comments.
        ctx.heartbeat()
        continue
      }
      const data = line.slice(5).trim()
      if (data === '[DONE]') { finished = true; break }
      let chunk
      try { chunk = JSON.parse(data) } catch { throw new Error('OpenRouter returned an invalid stream.') }
      if (chunk.error) throw new Error(explain('OpenRouter stopped with an error.', errorText(chunk.error), key))
      let shown = false
      for (const choice of chunk.choices ?? []) {
        if (choice.error || choice.finish_reason === 'error') {
          throw new Error(explain('OpenRouter stopped with an error.', errorText(choice.error), key))
        }
        const delta = choice.delta ?? {}
        let thinking = delta.reasoning || delta.reasoning_content || ''
        const fromDetails = !thinking
        for (const detail of delta.reasoning_details ?? []) {
          addDetail(turn.reasoning, detail)
          if (!fromDetails) continue
          if (detail?.type === 'reasoning.text') thinking += detail.text ?? ''
          else if (detail?.type === 'reasoning.summary') thinking += detail.summary ?? ''
        }
        if (thinking) { emit(ctx.emitThinking, thinking); shown = true }
        if (delta.content) {
          turn.text += delta.content
          emit(ctx.emitText, delta.content)
          shown = true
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
  if (!turn.refusal && !cut && !finished) throw new Error(NO_TEXT)
  turn.calls = cut ? [] : turn.calls.map((call, index) => ({ ...call, id: call.id || 'call_' + index + '_' + Date.now().toString(36) }))
  return turn
}

function finish(turn, key) {
  if (turn.refusal && !turn.text.trim()) throw new Error(explain('The model declined this request.', turn.refusal, key))
  if (turn.stop === 'content_filter') throw new Error("OpenRouter's provider stopped the reply with its content filter.")
  if (turn.stop === 'length') throw new Error('The model reached its output limit, so the reply is incomplete.')
  if (!turn.text.trim()) throw new Error(NO_TEXT)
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
    const [listed, images] = await Promise.all([entries('/models'), entries('/images/models').catch(() => [])])
    const models = []
    const imagesAPI = new Set()
    const seen = new Set()
    const add = (item, output, reasoning, tools) => {
      const id = item?.id
      if (typeof id !== 'string' || !/^[A-Za-z0-9._:/@+-]{1,200}$/.test(id) || seen.has(id)) return false
      const image = output.includes('image')
      if (!image && output.length && !output.includes('text')) return false
      seen.add(id)
      const model = { id, label: String(item.name || id).slice(0, 100) }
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
      return true
    }
    for (const item of listed) {
      const parameters = item?.supported_parameters
      add(item, modalities(item?.architecture?.output_modalities, item?.output_modalities), hasParam(parameters, 'reasoning'), hasParam(parameters, 'tools'))
    }
    // Models served only by the Images API are missing from /models.
    for (const item of images) {
      const output = modalities(item?.architecture?.output_modalities, item?.output_modalities)
      if (output.includes('image') && add(item, output, false, true)) imagesAPI.add(item.id)
    }
    if (!models.length) throw new Error(NO_CONNECTION)
    // A Default image run takes the first image model, so the preferred one leads.
    const preferred = models.findIndex(model => model.id === IMAGE_MODEL)
    const first = models.findIndex(model => model.image)
    if (preferred > first) models.splice(first, 0, ...models.splice(preferred, 1))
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
          : { models: FALLBACK_MODELS, imagesAPI: new Set(), until: Date.now() + RETRY_TTL }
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
    for (let round = 0; round < MAX_ROUNDS; round++) {
      const turn = await readTurn(await stream(payload, key, ctx.signal), ctx, key)
      ctx.signal.throwIfAborted()
      if (!turn.calls.length) return finish(turn, key)
      if (!payload.tools) throw new Error("OpenRouter: the model asked for a tool, but Edzet's tools are not available for this run.")
      const assistant = { role: 'assistant', content: turn.text, tool_calls: turn.calls }
      if (turn.reasoning.length) assistant.reasoning_details = turn.reasoning
      messages.push(assistant)
      const parts = []
      for (const call of turn.calls) {
        ctx.signal.throwIfAborted()
        const result = await callTool(ctx, call.function)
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
    throw new Error("OpenRouter: the model reached Edzet's limit of " + MAX_ROUNDS + ' tool rounds, so the reply is incomplete.')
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
    const viaImages = imagesAPI.has(request.model)
    const options = request.imageOptions ?? {}
    const count = Math.min(4, Math.max(1, Math.trunc(options.count) || 1))
    let payload
    if (viaImages) {
      const references = request.attachments.filter(file => file.kind === 'image')
        .map(file => ({ type: 'image_url', image_url: { url: dataUrl(file) } }))
      payload = { model: request.model, prompt: request.prompt, n: count, response_format: 'b64_json' }
      if (options.quality) payload.quality = options.quality
      if (options.background) payload.background = options.background
      if (options.aspectRatio) payload.aspect_ratio = options.aspectRatio
      if (options.imageSize) payload.size = options.imageSize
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
      if (options.seed != null) payload.seed = options.seed + images.length
      const response = await send(viaImages ? '/images' : '/chat/completions',
        { key, json: payload, signal, timeoutMs: REQUEST_TIMEOUT })
      if (response.status !== 200) throw statusError(response.status, response.text, key, false)
      let result
      try { result = JSON.parse(response.text) } catch { throw new Error('OpenRouter did not return a usable image response.') }
      const failed = result.error ?? result.choices?.find(choice => choice.error)?.error
      if (failed) throw new Error(explain('OpenRouter could not generate the image.', errorText(failed), key))
      const before = images.length
      function add(part) {
        const url = typeof part === 'string' ? part : part?.image_url?.url ?? part?.image_url ?? part?.url
        const encoded = part?.b64_json ?? part?.inline_data?.data
        const mime = part?.media_type ?? part?.mime_type ?? part?.inline_data?.mime_type ?? 'image/png'
        const image = imageResult(encoded ? 'data:' + mime + ';base64,' + encoded : url)
        if (image) images.push(image)
      }
      if (viaImages) {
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
    } while (!viaImages && images.length < count)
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
