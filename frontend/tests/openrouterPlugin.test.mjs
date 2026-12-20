// The bundled OpenRouter plugin (internal/plugins/bundled/openrouter), driven
// through the real plugin runtime and provider bridge against a mock
// OpenAI-compatible server on this computer. Go's network proxy, secrets and
// run are stood in for. Nothing leaves the machine and no window opens.
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { createServer } from 'node:http'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { container, manifest, startHarness } from './pluginHarness.mjs'

const ID = 'openrouter'
const folder = new URL('../../internal/plugins/bundled/openrouter/', import.meta.url)
const declared = JSON.parse(readFileSync(new URL('edzet-plugin.json', folder), 'utf8'))
const KEY = 'sk-or-v1-edzet-test-only'
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jLNsAAAAASUVORK5CYII='

let h, server, origin, client
const requests = []
let respond
const streams = [], toolCalls = [], resolved = [], syncs = []
let aborted = 0

const json = (res, status, value) => { res.writeHead(status, { 'content-type': 'application/json' }); res.end(JSON.stringify(value)) }
const sse = (res, ...chunks) => {
  res.writeHead(200, { 'content-type': 'text/event-stream' })
  res.write(': OPENROUTER PROCESSING\n\n')
  for (const chunk of chunks) res.write('data: ' + JSON.stringify(chunk) + '\n\n')
  res.end('data: [DONE]\n\n')
}
const delta = (value, finish) => ({ choices: [{ delta: value, ...(finish && { finish_reason: finish }) }] })

function catalog(req, res) {
  if (req.url === '/api/v1/models') {
    json(res, 200, { data: [
      { id: 'openrouter/auto', name: 'OpenRouter Auto', architecture: { output_modalities: ['text', 'image'] } },
      { id: 'test/tools', name: 'Tools', supported_parameters: ['tools', 'reasoning'], architecture: { output_modalities: ['text'] } },
      { id: 'test/picture', name: 'Picture', architecture: { output_modalities: ['image', 'text'] } },
      { id: 'google/gemini-nano-banana-3', name: 'Google: Nano Banana 3', supported_parameters: ['tools'], architecture: { input_modalities: ['image', 'text'], output_modalities: ['image', 'text'] } },
      { id: 'google/gemini-2.5-flash-image', name: 'Flash Image', architecture: { input_modalities: ['image','text'], output_modalities: ['image', 'text'] } },
      { id: 'test/tools', name: 'Duplicate' },
      { id: 'test/audio', architecture: { output_modalities: ['audio'] } },
    ] })
    return true
  }
  if (req.url === '/api/v1/images/models') {
    json(res, 200, { data: [{
      id: 'google/gemini-nano-banana-3',
      architecture: { input_modalities: ['image','text'], output_modalities: ['image','text'] },
      supported_parameters: {
        resolution: { type: 'enum', values: ['1K','2K','4K','8K'] },
        aspect_ratio: { type: 'enum', values: ['1:1','4:5','16:9'] },
        background: { type: 'enum', values: ['auto','opaque','transparent'] },
        n: { type: 'range', min: 1, max: 1 },
        input_references: { type: 'range', min: 0, max: 14 },
      },
    }, {
      id: 'test/flux',
      name: 'Flux',
      architecture: { input_modalities: ['image','text'], output_modalities: ['image'] },
      supported_parameters: {
        size: { type: 'enum', values: ['1K', '2K', '4K'] },
        n: { type: 'range', min: 1, max: 4 },
        quality: {}, background: {}, seed: {}, input_references: {},
        aspect_ratio: { type: 'enum', values: ['1:1', '16:9'] },
      },
    }] })
    return true
  }
  return false
}

// Go's network proxy: the plugin's request goes to the mock server in place of openrouter.ai.
const frame = (kind, payload) => {
  const body = Buffer.from(payload)
  const header = Buffer.alloc(5)
  header.write(kind)
  header.writeUInt32BE(body.length, 1)
  return Buffer.concat([header, body])
}
async function netFetch(url, init) {
  if (url.endsWith('/net/cancel')) return new Response('{"ok":true}')
  const wire = JSON.parse(init.body)
  assert.equal(wire.followRedirects, false)
  assert.match(wire.url, /^https:\/\//, 'the key only ever goes over https')
  const target = new URL(wire.url)
  const upstream = await fetch(origin + target.pathname, { method: wire.method, headers: wire.headers, body: wire.bodyText,
    signal: init.signal })
  if (url.endsWith('/net/request')) {
    return Response.json({ status: upstream.status, statusText: '', url: wire.url, headers: {}, bodyText: await upstream.text() })
  }
  const reader = upstream.body.getReader()
  const body = new ReadableStream({
    async pull(controller) {
      const { done, value } = await reader.read()
      if (done) { controller.enqueue(frame('e', '{"ok":true}')); controller.close() } else controller.enqueue(frame('d', value))
    },
    cancel: () => reader.cancel().catch(() => {}),
  })
  init.signal?.addEventListener('abort', () => void reader.cancel().catch(() => {}))
  return new Response(body, { headers: { 'X-Edzet-Net-Status': String(upstream.status), 'X-Edzet-Net-Url': wire.url, 'X-Edzet-Net-Headers': '' } })
}

const turn = () => new Promise(resolve => setImmediate(resolve))
const until = async (condition, what) => {
  const end = Date.now() + 5000
  while (Date.now() < end) {
    if (await condition()) return
    await turn()
  }
  assert.fail(what + ' never happened')
}
const emit = (name, data) => h.backend.listeners.get(name)?.({ data })
const plugin = () => manifest(ID, { name: declared.name, version: declared.version, styles: declared.styles, source: 'bundled', path: '',
  permissions: declared.permissions, settingsSchema: declared.settingsSchema })

let calls = 0
function start(op, request) {
  const callId = 'call-' + (++calls)
  emit('plugins:provider_call', { callId, pluginId: ID, providerId: ID, op, request })
  return callId
}
async function call(op, request) {
  const callId = start(op, request)
  await until(() => resolved.some(item => item[0] === callId), op)
  const [, result, failure] = resolved.find(item => item[0] === callId)
  const text = kind => streams.filter(item => item[0] === callId && item[1] === kind).map(item => item[2]).join('')
  return { callId, result: result ? JSON.parse(result) : undefined, failure, text: text('text'), thinking: text('thinking') }
}
const runRequest = overrides => ({ runId: 'r', mode: 'chat', model: 'test/tools', system: 'Edzet rules', prompt: 'Read it.',
  history: [], attachments: [], tools: [], readOnly: false, ...overrides })
const documentTool = { name: 'edzet_get_document', description: 'Read a document.', inputSchema: { type: 'object' } }

before(async () => {
  server = createServer((req, res) => {
    let raw = ''
    req.on('data', chunk => { raw += chunk })
    req.on('end', () => {
      const entry = { method: req.method, url: req.url, headers: req.headers, body: raw ? JSON.parse(raw) : undefined }
      requests.push(entry)
      if (!catalog(req, res)) respond(entry, res)
    })
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  origin = 'http://127.0.0.1:' + server.address().port

  h = await startHarness('openrouter')
  const Base = container().constructor
  class Element extends Base {
    constructor(tag) { super(tag); Object.assign(this, { listeners: {}, attributes: {}, className: '', hidden: false, value: '' }) }
    addEventListener(type, listener) { (this.listeners[type] ??= []).push(listener) }
    setAttribute(name, value) { this.attributes[name] = String(value) }
    fire(type) { for (const listener of this.listeners[type] ?? []) listener({ target: this }) }
  }
  globalThis.document.createElement = tag => new Element(tag)
  h.sources[ID] = Object.fromEntries(readdirSync(folder).filter(name => /\.(js|css)$/.test(name)).map(name =>
    [name, readFileSync(new URL(name, folder), 'utf8').replace(/from '\.\//g, "from '/edzet-plugins/" + ID + '/')]))
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': list => void syncs.push(structuredClone(list ?? [])),
    'pluginservice.ProviderStream': (callId, kind, text) => void streams.push([callId, kind, text]),
    'pluginservice.ProviderCallTool': (callId, name, argsJSON) => {
      toolCalls.push([callId, name, JSON.parse(argsJSON)])
      return { ok: true, text: '{"title":"Notes"}' }
    },
    'pluginservice.ResolveProviderCall': (callId, result, failure) => void resolved.push([callId, result, failure]),
    'aiservice.ListHarnesses': () => [],
  })
  h.backend.netFetch = netFetch
  h.backend.secrets[ID] = { apiKey: KEY }
  h.plugins.start()
  await h.use(plugin())
  await until(() => syncs.at(-1)?.length === 1, 'the provider sync')
  client = await import(new URL('client.js', folder).href)
})
after(async () => {
  server?.closeAllConnections()
  server?.close()
  await h?.server.close()
})

test('the manifest, mark and registration match the contract', () => {
  assert.equal(h.plugins.status[ID].state, 'active', h.plugins.status[ID].error)
  assert.deepEqual(declared.permissions, ['ai:provider', 'network', 'storage', 'ui:chrome', 'ui:css'])
  assert.deepEqual(declared.settingsSchema.map(field => [field.key, field.type]),
    [['apiKey', 'secret'], ['baseUrl', 'string'], ['siteUrl', 'string'], ['appTitle', 'string']])
  assert.equal(declared.settingsSchema[1].default, client.DEFAULT_BASE_URL)
  const [entry] = syncs.at(-1)
  assert.deepEqual([entry.pluginId, entry.id, entry.name, entry.defaultModel, entry.settingsTab, entry.image, entry.quota, entry.monochrome],
    [ID, ID, 'OpenRouter', 'openrouter/auto', 'openrouter-settings', true, true, true])
  const index = readFileSync(new URL('index.js', folder), 'utf8')
  assert.ok(index.includes(readFileSync(new URL('openrouter.svg', folder), 'utf8').trim()), 'index.js and openrouter.svg draw the same mark')
  assert.throws(() => client.baseUrl('http://example.com/api'), /https/)
  assert.equal(client.baseUrl(''), client.DEFAULT_BASE_URL)
})

test('status and the catalog: efforts, tools, images and the preferred image model first', async () => {
  assert.deepEqual((await call('status')).result, { configured: true })
  const models = (await call('models')).result
  assert.deepEqual(models.map(model => model.id),
    ['openrouter/auto', 'test/tools', 'google/gemini-nano-banana-3', 'test/picture', 'google/gemini-2.5-flash-image', 'test/flux'])
  assert.equal(models[2].tools, undefined, 'merging the image catalog preserves chat tools')
  assert.deepEqual(models[1].efforts, ['minimal', 'low', 'medium', 'high', 'xhigh'])
  assert.equal(models.find(model => model.image).id, client.IMAGE_MODEL)
  assert.equal(models[0].image, undefined)
  assert.equal(models[0].tools, undefined, 'the Auto router is always tried with tools')
  assert.equal(models[3].tools, false)
  assert.equal(models[4].image, true)
  assert.equal(models[4].imageEdit, true)
  assert.equal(models[4].supportsImageConfig, true)
  assert.equal(models[5].imageOnly, true)
  assert.equal(models[5].imageEdit, true)
  assert.equal(models[5].supportsImageConfig, true)
  assert.equal(models[2].supportsImageConfig, true)
  assert.equal(models[2].imageEdit, true)
  assert.equal(models[3].imageEdit, undefined)
  // The public catalogs are asked without the key, and the answer is cached.
  const asked = requests.filter(item => item.url.endsWith('models'))
  assert.ok(asked.every(item => !item.headers.authorization))
  await call('models')
  assert.equal(requests.filter(item => item.url.endsWith('models')).length, asked.length)
})

test('Gemini image defaults fall back in order and honor native endpoint capabilities', async () => {
  const ids = ['google/gemini-2.5-flash-image', 'google/gemini-3-pro-image',
    'google/gemini-nano-banana-2.1', 'google/gemini-3.1-flash-image']
  const calls = []
  const c = client.createClient({
    storage: { get: () => ({}) }, secrets: { get: () => KEY },
    net: { request: ({ url, json }) => {
      if (url.endsWith('/models')) {
        const data = ids.map(id => ({id, architecture: {input_modalities:['image'], output_modalities:['image','text']},
          supported_parameters: {n:{max:1}, input_references:{}, ...(id === ids[0] ? {} : {resolution:{}})} }))
        return {status:200, text:JSON.stringify({data})}
      }
      assert.ok(url.endsWith('/images'))
      calls.push(json)
      return {status:200, text:JSON.stringify({data:[{b64_json:PNG}]})}
    } },
  })
  assert.equal((await c.listModels())[0].id, ids[3])
  for (const model of ids) {
    await c.generateImage({ model, prompt:'Isolate', attachments:[],
      imageOptions:{background:'transparent', imageSize:'2K'} }, {signal:new AbortController().signal})
    const sent = calls.at(-1)
    assert.equal(sent.background, undefined)
    assert.equal(sent.resolution, model === ids[0] ? undefined : '2K')
    assert.equal(sent.size, undefined)
  }
  ids.pop()
  ids.reverse()
  c.forget()
  assert.equal((await c.listModels())[0].id, 'google/gemini-2.5-flash-image')
})

test('a run streams text and reasoning through two rounds of tool calls', async () => {
  const bodies = []
  respond = (entry, res) => {
    assert.equal(entry.url, '/api/v1/chat/completions')
    assert.equal(entry.headers.authorization, 'Bearer ' + KEY)
    assert.equal(entry.headers['http-referer'], 'https://edzet.com')
    assert.equal(entry.headers['x-title'], 'Edzet')
    bodies.push(entry.body)
    if (bodies.length === 1) {
      sse(res,
        delta({ reasoning_details: [{ type: 'reasoning.text', text: 'Find ', index: 0 }] }),
        delta({ reasoning_details: [{ type: 'reasoning.text', text: 'it. ', index: 0, signature: 'sig' }] }),
        delta({ content: 'Let me look.' }),
        delta({ tool_calls: [{ index: 0, id: 'call_a', type: 'function', function: { name: 'edzet_get_document', arguments: '{"id":' } }] }),
        delta({ tool_calls: [{ index: 0, function: { arguments: '"d1"}' } }] }, 'tool_calls'))
    } else if (bodies.length === 2) {
      sse(res, delta({ tool_calls: [{ index: 0, id: 'call_b', function: { name: 'edzet_get_document', arguments: 'not json' } }] }, 'tool_calls'))
    } else sse(res, delta({ reasoning: 'Done.' }), delta({ content: 'ދިވެހި reply' }, 'stop'))
  }
  const run = await call('run', runRequest({ effort: 'max', tools: [documentTool], history: [{ role: 'user', text: 'Hi' }],
    attachments: [{ name: 'a.png', mime: 'image/png', kind: 'image', data: PNG }, { name: 'n.html', mime: 'text/markdown', kind: 'text', text: '# Note' }] }))
  assert.equal(run.failure, '')
  assert.equal(run.text, 'Let me look.ދިވެހި reply')
  assert.equal(run.thinking, 'Find it. Done.')
  assert.ok(streams.some(item => item[0] === run.callId && item[1] === 'heartbeat'), 'keep-alive comments keep the run alive')
  assert.deepEqual(toolCalls.filter(item => item[0] === run.callId).map(item => item.slice(1)), [['edzet_get_document', { id: 'd1' }]])

  const [first, second, third] = bodies
  assert.deepEqual([first.model, first.stream, first.modalities, first.reasoning], ['test/tools', true, ['text'], { effort: 'xhigh' }])
  assert.deepEqual(first.tools, [{ type: 'function', function: { name: 'edzet_get_document', description: 'Read a document.', parameters: { type: 'object' } } }])
  assert.deepEqual(first.messages.map(message => message.role), ['system', 'user', 'user'])
  const parts = first.messages[2].content
  assert.deepEqual(parts.map(part => part.type), ['text', 'text', 'image_url', 'text'])
  assert.equal(parts[2].image_url.url, 'data:image/png;base64,' + PNG)
  assert.match(parts[3].text, /^Attached document \(source material\): n\.html\n\n# Note$/)
  const [assistant, tool] = second.messages.slice(-2)
  assert.deepEqual([assistant.role, assistant.content, assistant.tool_calls[0].id], ['assistant', 'Let me look.', 'call_a'])
  assert.deepEqual(assistant.reasoning_details, [{ type: 'reasoning.text', text: 'Find it. ', index: 0, signature: 'sig' }])
  assert.deepEqual(tool, { role: 'tool', tool_call_id: 'call_a', content: '{"title":"Notes"}' })
  assert.match(third.messages.at(-1).content, /one JSON object/)
})

test('Nano Banana streams large reasoning signatures, irregular framing and empty keepalives', async () => {
  const signature = 'x'.repeat(3 * 1024 * 1024)
  let rounds = 0
  respond = (entry, res) => {
    if (++rounds === 2) {
      assert.equal(entry.body.messages.at(-2).reasoning_details[0].signature.length, signature.length)
      assert.equal(entry.body.messages.at(-2).tool_calls[0].extra_content.google.thought_signature, 'signed-call')
      return sse(res, delta({ content: 'Done' }, 'stop'))
    }
    res.writeHead(200, { 'content-type': 'text/event-stream' })
    res.write('\uFEFF  : processing\r\nevent: message\nid: 2\nretry: 10\rdata:  \r\n\n')
    res.write('  \uFEFFdata: ' + JSON.stringify(delta({ reasoning_details: [{ type:'reasoning.text', text:'Thinking', signature }] })) + '\r\n')
    res.end('data: ' + JSON.stringify(delta({tool_calls:[{index:0,function:{name:'edzet_get_document',arguments:'{}'},
      extra_content:{google:{thought_signature:'signed-call'}}}]}, 'tool_calls')))
  }
  const run = await call('run', runRequest({ model: client.IMAGE_MODEL, tools: [documentTool] }))
  assert.equal(run.failure, '')
  assert.equal(run.thinking, 'Thinking')
  assert.equal(run.text, 'Done')
  assert.ok(streams.some(item => item[0] === run.callId && item[1] === 'heartbeat'))
})

test('image-only and tool-only replies give Chat a final status without printing image data', async () => {
  respond = (_, res) => sse(res, delta({ images: [{ image_url: { url: 'data:image/png;base64,' + PNG } }] }, 'stop'))
  const image = await call('run', runRequest({ model: client.IMAGE_MODEL }))
  assert.equal(image.failure, '')
  assert.match(image.text, /inline image/)
  assert.ok(!image.text.includes(PNG))
  let rounds = 0
  respond = (_, res) => ++rounds === 1
    ? sse(res, delta({ tool_calls: [{ index: 0, function: { name: documentTool.name, arguments: '{}' } }] }, 'tool_calls'))
    : sse(res)
  const tools = await call('run', runRequest({ tools: [documentTool] }))
  assert.equal(tools.failure, '')
  assert.match(tools.text, /tools finished/)
})

test('stream diagnostics distinguish oversized lines from malformed JSON without echoing payloads', async () => {
  respond = (_, res) => res.end('data: ' + KEY + ' private material\n')
  const bad = await call('run', runRequest())
  assert.match(bad.failure, /invalid JSON.*characters/)
  assert.ok(bad.failure.length < 150 && !bad.failure.includes(KEY) && !bad.failure.includes('private'))
  const c = client.createClient({
    storage: { get: () => ({}) }, secrets: { get: () => KEY },
    net: { stream: () => ({ status: 200, async *[Symbol.asyncIterator]() {
      const bytes = new Uint8Array(32 * 1024 * 1024 + 2)
      bytes[bytes.length - 1] = 10
      yield bytes
    } }) },
  })
  await assert.rejects(c.run(runRequest(), { signal: new AbortController().signal }), /line exceeded 32 MiB/)
})

test('failures are explained without the key', async () => {
  const fail = async (answer, overrides) => {
    respond = (_, res) => answer(res)
    return (await call('run', runRequest(overrides))).failure
  }
  assert.equal(await fail(res => json(res, 401, { error: { message: 'Invalid ' + KEY } })),
    'OpenRouter rejected the API key. Check it in OpenRouter settings.')
  assert.equal(await fail(res => json(res, 402, { error: { message: 'Add credits' } })), 'OpenRouter credits are required for this request: Add credits')
  assert.equal(await fail(res => json(res, 403, { error: { message: 'Flagged' } })), 'OpenRouter blocked this request: Flagged')
  assert.equal(await fail(res => json(res, 429, {})), 'OpenRouter rate limit reached.')
  assert.match(await fail(res => json(res, 404, { error: { message: 'No endpoints support tool use' } }), { tools: [documentTool] }),
    /does not support tool calling.*No endpoints support tool use/)
  assert.equal(await fail(res => sse(res, { error: { message: 'Bearer ' + KEY + ' expired' } })),
    'OpenRouter stopped with an error: Bearer [redacted] expired')
  assert.equal(await fail(res => sse(res, { choices: [{ delta: {}, finish_reason: 'error' }] })), 'OpenRouter stopped with an error.')
  assert.equal(await fail(res => sse(res, delta({ refusal: 'No.' }, 'content_filter'))), 'The model declined this request: No.')
  assert.equal(await fail(res => sse(res, delta({ content: 'Part' }, 'content_filter'))), "OpenRouter's provider stopped the reply with its content filter.")
  assert.equal(await fail(res => sse(res, delta({ content: 'Part' }, 'length'))), 'The model reached its output limit, so the reply is incomplete.')
  assert.equal(await fail(res => sse(res)), 'OpenRouter returned no complete text response.')
  assert.equal(await fail(res => sse(res, delta({ tool_calls: [{ index: 0, function: { name: 'edzet_get_document' } }] }, 'tool_calls'))),
    "OpenRouter: the model asked for a tool, but Edzet's tools are not available for this run.")
})

test('Stop aborts the request upstream', async () => {
  respond = (_, res) => {
    res.writeHead(200, { 'content-type': 'text/event-stream' })
    res.write('data: ' + JSON.stringify(delta({ content: 'Start' })) + '\n\n')
    res.on('close', () => { aborted++ })
  }
  const callId = start('run', runRequest())
  await until(() => streams.some(item => item[0] === callId && item[2] === 'Start'), 'the first delta')
  emit('plugins:provider_cancel', { callId })
  await until(() => aborted === 1, 'the upstream abort')
  assert.ok(!resolved.some(item => item[0] === callId), 'a cancelled call is not answered')
})

test('images come from chat completions or the Images API', async () => {
  const bodies = []
  respond = (entry, res) => {
    bodies.push([entry.url, entry.body])
    if (entry.url === '/api/v1/images') json(res, 200, { data: [{ b64_json: PNG, media_type: 'image/png' }] })
    else json(res, 200, { choices: [{ message: { images: [{ image_url: { url: 'data:image/png;base64,' + PNG } }] } }] })
  }
  const image = model => call('image', runRequest({ mode: 'image', model, system: '', prompt: 'A lagoon' }))
  const chatModel = 'google/gemini-2.5-flash-image'
  assert.deepEqual((await image(chatModel)).result, { mime: 'image/png', data: PNG, images: [{ mime: 'image/png', data: PNG }] })
  assert.deepEqual((await image('test/flux')).result, { mime: 'image/png', data: PNG, images: [{ mime: 'image/png', data: PNG }] })
  assert.deepEqual(bodies, [
    ['/api/v1/chat/completions', { model: chatModel, messages: [{ role: 'user', content: 'A lagoon' }], stream: false, modalities: ['image', 'text'] }],
    ['/api/v1/images', { model: 'test/flux', prompt: 'A lagoon', n: 1, response_format: 'b64_json' }],
  ])
  respond = (_, res) => json(res, 200, { choices: [{ message: { images: [{ image_url: { url: 'https://example.invalid/a.png' } }] } }] })
  assert.equal((await image(chatModel)).failure, 'OpenRouter returned no supported image within 16 MiB.')
})

test('dual-listed Nano Banana sends native transparency, exact parameters and one request per variant', async () => {
  const calls = []
  const data = 'A'.repeat(3 * 1024 * 1024)
  respond = (entry, res) => {
    calls.push(entry)
    json(res, 200, { data: [{ b64_json: data, media_type: 'image/png' }] })
  }
  const attachments = ['Target layer', 'Layer mask', 'Artboard style reference']
    .map(name => ({ name, mime:'image/png', kind:'image', data:PNG }))
  for (const background of ['transparent', 'opaque']) {
    const count = background === 'transparent' ? 2 : 1
    const image = await call('image', runRequest({ mode:'image', model: client.IMAGE_MODEL, attachments,
      imageOptions: { editMode:'decompose', imageSize:'8K', aspectRatio:'4:5', background, count, quality:'high', seed:42 } }))
    assert.equal(image.failure, '')
    assert.equal(image.result.images.length, count)
    assert.ok(image.result.images.every(img => img.data === data))
    assert.equal(calls.length, count)
    for (const entry of calls.splice(0)) {
      assert.equal(entry.url, '/api/v1/images')
      assert.deepEqual(entry.body, { model:'google/gemini-nano-banana-3', prompt:'Read it.', n:1,
        response_format:'b64_json', background, resolution:'8K', aspect_ratio:'4:5',
        input_references: attachments.map(() => ({type:'image_url', image_url:{url:'data:image/png;base64,' + PNG}})) })
    }
  }
})

test('layer edits preserve image roles, model options and all variants through the plugin bridge', async () => {
  const attachments = ['Target layer.png', 'Layer mask.png', 'Artboard style reference.png']
    .map(name => ({ name, mime:'image/png', kind:'image', data:PNG }))
  const url = 'data:image/png;base64,' + PNG
  const image = { type:'image_url', image_url:{ url } }
  const options = { aspectRatio:'4:5', imageSize:'2K', count:2, seed:0, quality:'high', background:'transparent', editMode:'inpaint' }
  const bodies = []
  respond = (entry, res) => {
    bodies.push(entry.body)
    if (entry.url.endsWith('/images')) json(res, 200, { data:[{b64_json:PNG}, {b64_json:PNG}] })
    else json(res, 200, {choices:[{message:{images:[image], content:'First'}},
      {message:{content:[image,{type:'text',text:'Second'}]}}]})
  }
  const invoke = model => call('image', runRequest({mode:'image', model, attachments, imageOptions:options}))
  const chat = await invoke('google/gemini-2.5-flash-image')
  assert.equal(chat.failure,'')
  assert.equal(chat.result.images.length,2)
  assert.equal(chat.result.data, PNG)
  assert.equal(chat.result.text, 'First\nSecond')
  assert.equal(bodies[0].seed,0)
  assert.deepEqual(bodies[0].image_config,{aspect_ratio:'4:5',image_size:'2K'})
  const parts = bodies[0].messages[0].content
  assert.deepEqual(parts.filter(p=>p.type==='image_url'),[image,image,image])
  for (const [i,a] of attachments.entries()) assert.ok(parts[2*i+1].text.includes(a.name))
  const native = await invoke('test/flux')
  assert.equal(native.result.images.length,2)
  assert.deepEqual(bodies[1],{model:'test/flux',prompt:'Read it.',n:2,quality:'high',background:'transparent',
    seed:0,size:'2K',aspect_ratio:'4:5',response_format:'b64_json',input_references:[image,image,image]})
})

test('quota distinguishes the account balance from the API key spending cap', async () => {
  const paths = []
  respond = (entry, res) => {
    assert.deepEqual([entry.method, entry.headers.authorization], ['GET', 'Bearer ' + KEY])
    paths.push(entry.url)
    json(res, 200, { data: entry.url === '/api/v1/key'
      ? { limit: 20, limit_remaining: 5 }
      : { total_credits: 100.5, total_usage: 25.75 } })
  }
  assert.deepEqual((await call('quota')).result, {
    plan: 'API', balance: { amount: 74.75, currency: 'USD' }, windows: [{ label: 'Key limit · $5.00 remaining', percentLeft: 25 }],
  })
  assert.deepEqual(paths.sort(), ['/api/v1/credits', '/api/v1/key'])
})

test('quota preserves zero and negative balances even when key info fails', async () => {
  for (const amount of [0, -0.125]) {
    respond = (entry, res) => entry.url === '/api/v1/key'
      ? json(res, 500, {})
      : json(res, 200, { data: { total_credits: 10, total_usage: 10 - amount } })
    assert.deepEqual((await call('quota')).result, { plan: 'API', balance: { amount, currency: 'USD' } })
  }
})

test('quota signals missing permissions without exposing response bodies or losing key limits', async () => {
  for (const code of [401, 403]) {
    respond = (entry, res) => entry.url === '/api/v1/key'
      ? json(res, 200, { data: { limit: 20, usage: 5 } })
      : json(res, code, { error: { message: KEY } })
    assert.deepEqual((await call('quota')).result, {
      plan: 'API', permissionsUnavailable: true, windows: [{ label: 'Key limit · $15.00 remaining', percentLeft: 75 }],
    })
  }
})

test('malformed credits and server errors do not masquerade as zero or denied access', async () => {
  for (const status of [200, 500]) {
    respond = (_, res) => json(res, status, { data: { total_credits: 30, total_usage: null }, error: { message: KEY } })
    const { result } = await call('quota')
    assert.deepEqual(Object.keys(result).sort(), ['plan', 'unavailable'])
    assert.ok(result.unavailable && !result.unavailable.includes(KEY))
  }
})

test('the settings page saves, tests and clears the key without ever showing it', async () => {
  const tab = h.plugins.settingsTabs.find(item => item.pluginId === ID)
  assert.deepEqual([tab.id, tab.title], ['openrouter-settings', 'OpenRouter'])
  const root = container()
  const unmount = h.plugins.mountSettingsTab(tab, root)
  const all = node => [node, ...node.children.flatMap(all)]
  const find = test => all(root).find(test)
  const button = label => find(node => node.tagName === 'button' && node.textContent === label)
  const input = find(node => node.type === 'password')
  const state = () => find(node => node.className === 'openrouter-state').textContent
  const status = () => find(node => node.className === 'openrouter-status').textContent
  await until(() => state() === 'Key saved', 'the saved state')
  assert.equal(input.value, '')
  assert.ok(!all(root).some(node => String(node.value ?? '').includes(KEY) || String(node.textContent).includes(KEY)))

  for (const [code, expected] of [[200, /can read the account balance/], [403, /organization admin/], [500, /could not be checked/]]) {
    respond = (entry, res) => entry.url === '/api/v1/key'
      ? json(res, 200, { data: { workspace_id: 'demo', limit: null } })
      : json(res, code, code === 200 ? { data: { total_credits: 25, total_usage: 0 } } : { error: { message: KEY } })
    button('Test').fire('click')
    await until(() => expected.test(status()), 'balance access test ' + code)
    assert.ok(!status().includes(KEY))
  }
  respond = (_, res) => json(res, 401, { error: { message: KEY } })
  button('Test').fire('click')
  await until(() => status().includes('rejected the API key'), 'invalid key')
  assert.ok(!status().includes(KEY))
  button('Refresh models').fire('click')
  await until(() => status() === '6 models listed.', 'the refresh')

  const base = find(node => node.name === 'baseUrl')
  base.value = 'http://example.com'
  base.fire('change')
  await until(() => /https/.test(status()), 'the https rule')
  assert.equal(h.backend.global[ID]?.baseUrl, undefined)

  button('Clear').fire('click')
  await until(() => state() === 'No key saved', 'the cleared state')
  assert.equal(h.backend.secrets[ID].apiKey, undefined)
  assert.deepEqual((await call('status')).result, { configured: false, message: 'Add an API key' })
  assert.match((await call('run', runRequest())).failure, /Add an OpenRouter API key/)
  input.value = ' ' + KEY + ' '
  button('Save').fire('click')
  await until(() => state() === 'Key saved', 'the new key')
  assert.equal(h.backend.secrets[ID].apiKey, KEY)
  assert.equal(input.value, '')
  unmount()
})

test('turning it off takes everything away', async () => {
  await h.use()
  assert.equal(h.plugins.aiProviders.length, 0)
  assert.equal(h.plugins.settingsTabs.length, 0)
  await until(() => syncs.at(-1).length === 0, 'the empty sync')
  assert.ok(!h.head.children.some(node => node.dataset.pluginId === ID))
})

test('nothing in the core runtime names OpenRouter', () => {
  const root = fileURLToPath(new URL('../../', import.meta.url))
  const files = [...['internal/ai', 'frontend/src/lib/ai'].flatMap(dir =>
    readdirSync(root + dir, { recursive: true }).map(name => dir + '/' + name)), 'frontend/src/lib/components/ModelPicker.svelte']
  for (const file of files.filter(name => /\.(go|ts|svelte)$/.test(name) && !name.endsWith('_test.go'))) {
    const code = readFileSync(root + file, 'utf8').replace(/\/\*[\s\S]*?\*\/|<!--[\s\S]*?-->|^\s*\/\/.*$/gm, '')
    assert.doesNotMatch(code, /openrouter/i, file)
  }
})
