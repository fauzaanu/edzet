// Outbound networking, secrets, sign-in and external links of the plugin API:
// what reaches Go, under which session, and what never shows in a log or toast.
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

const root = new URL('../', import.meta.url).pathname
let h
let tokenOf
before(async () => {
  h = await startHarness('plugin-net-secrets')
  h.sources.online = { 'index.js': 'export function activate(api) { globalThis.__online = api }' }
  h.sources.offline = { 'index.js': 'export function activate(api) { globalThis.__offline = api }' }
  tokenOf = id => [...h.backend.sessions].find(([, plugin]) => plugin === id)[0]
})
after(() => h?.server.close())

const both = revision => [
  manifest('online', { revision, permissions: ['network', 'storage'],
    settingsSchema: [{ key: 'apiKey', label: 'API key', type: 'secret' }] }),
  manifest('offline', { revision, permissions: ['ui:chrome'] }),
]

/** Records every call to /edzet-plugin-io/ and answers with what the test queued. */
function netStub(answer) {
  const calls = []
  h.backend.netFetch = async (url, init) => {
    const call = { action: url.split('/edzet-plugin-io/net/')[1], session: init.headers['X-Edzet-Plugin-Session'],
      body: JSON.parse(init.body), signal: init.signal, init }
    calls.push(call)
    return answer(call)
  }
  return calls
}
const json = (body, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const frame = (kind, payload) => {
  const bytes = typeof payload === 'string' ? new TextEncoder().encode(payload) : payload
  const out = new Uint8Array(5 + bytes.length)
  out[0] = kind.charCodeAt(0)
  new DataView(out.buffer).setUint32(1, bytes.length)
  out.set(bytes, 5)
  return out
}
const streamOf = (parts, { close = true } = {}) => new ReadableStream({
  start(controller) {
    for (const part of parts) controller.enqueue(part)
    if (close) controller.close()
  } })
const streamResponse = (parts, options) => new Response(streamOf(parts, options), { headers: {
  'X-Edzet-Net-Status': '200', 'X-Edzet-Net-Url': 'https://api.example/final',
  'X-Edzet-Net-Headers': Buffer.from(JSON.stringify({ 'content-type': 'text/event-stream' })).toString('base64') } })

test('network and secret methods map to their permissions', async () => {
  const { METHOD_PERMISSIONS } = await h.load('/src/lib/plugins/permissions.ts')
  for (const method of ['net.request', 'net.stream', 'net.connectWebSocket', 'oauth.authorize']) {
    assert.equal(METHOD_PERMISSIONS[method], 'network', method)
  }
  for (const method of ['secrets.get', 'secrets.set', 'secrets.delete', 'secrets.has', 'secrets.keys']) {
    assert.equal(METHOD_PERMISSIONS[method], 'storage', method)
  }
})

test('a plugin without the network permission never reaches Go', async () => {
  await h.use(...both(1))
  const calls = netStub(() => json({}))
  const api = globalThis.__offline
  await assert.rejects(api.net.request({ url: 'https://api.example/' }), /needs the "network" permission/)
  await assert.rejects(api.net.stream({ url: 'https://api.example/' }), /needs the "network" permission/)
  await assert.rejects(api.net.connectWebSocket({ url: 'wss://api.example/' }), /needs the "network" permission/)
  await assert.rejects(api.oauth.authorize({ authUrl: 'https://auth.example/', clientId: 'c' }), /needs the "network" permission/)
  await assert.rejects(api.secrets.get('apiKey'), /needs the "storage" permission/)
  assert.equal(calls.length, 0)
  assert.ok(!h.backend.calls.some(([method]) => method === 'pluginhostservice.OAuthAuthorize'))
})

test('net.request sends the session token, encodes bodies and maps the response', async () => {
  await h.use(...both(2))
  const api = globalThis.__online
  const calls = netStub(call => call.body.responseType === 'bytes'
    ? json({ status: 200, statusText: 'OK', url: call.body.url, headers: {}, bodyBase64: Buffer.from([0, 255, 7]).toString('base64') })
    : json({ status: 201, statusText: 'Created', url: 'https://api.example/final', headers: { 'content-type': 'application/json' },
      bodyText: '{"id":7}' }))

  const response = await api.net.request({ url: 'https://api.example/items', method: 'POST', json: { name: 'ތާނަ' },
    headers: { Authorization: 'Bearer abc' }, responseType: 'json', timeoutMs: 5000, followRedirects: false })
  assert.deepEqual({ ...response }, { status: 201, statusText: 'Created', ok: true, url: 'https://api.example/final',
    headers: { 'content-type': 'application/json' }, text: '{"id":7}', json: { id: 7 } })
  const [sent] = calls
  assert.equal(sent.action, 'request')
  assert.equal(sent.session, tokenOf('online'))
  assert.notEqual(sent.session, 'online')
  assert.equal(Object.getPrototypeOf(sent.init), null)
  assert.equal(Object.getPrototypeOf(sent.init.headers), null)
  assert.deepEqual(sent.body, { requestId: sent.body.requestId, url: 'https://api.example/items', method: 'POST',
    timeoutMs: 5000, followRedirects: false, bodyText: '{"name":"ތާނަ"}',
    headers: { Authorization: 'Bearer abc', 'Content-Type': 'application/json' }, responseType: 'text' })
  assert.match(sent.body.requestId, /^online-/)

  const binary = await api.net.request({ url: 'https://api.example/blob', method: 'PUT', body: new Uint8Array([1, 2, 3]), responseType: 'bytes' })
  assert.deepEqual([...binary.bytes], [0, 255, 7])
  assert.equal(calls[1].body.bodyBase64, Buffer.from([1, 2, 3]).toString('base64'))

  await api.net.request({ url: 'https://api.example/upload', method: 'POST', multipart: [
    { name: 'title', value: 'Report' }, { name: 'file', data: new Uint8Array([9]), filename: 'a.bin', contentType: 'application/x-test' }] })
  assert.deepEqual(calls[2].body.multipart, [{ fieldName: 'title', textValue: 'Report' },
    { fieldName: 'file', filename: 'a.bin', contentType: 'application/x-test', dataBase64: Buffer.from([9]).toString('base64') }])

  await assert.rejects(api.net.request({ url: 'https://api.example/', body: 'a', json: {} }), /at most one of body, json and multipart/)
  await assert.rejects(api.net.request({}), TypeError)
  assert.equal(calls.length, 3)
})

test('a refusal from Go reaches the plugin with its reason', async () => {
  const api = globalThis.__online
  netStub(() => json({ error: 'this plugin is making requests too fast; try again shortly', code: 'rate_limited' }, 429))
  await assert.rejects(api.net.request({ url: 'https://api.example/' }), error =>
    error.name === 'PluginNetError' && error.code === 'rate_limited' && error.status === 429 && /too fast/.test(error.message))
})

test('net.stream yields bytes and Server-Sent Events, and a cut stream is an error', async () => {
  const api = globalThis.__online
  const sse = 'event: delta\ndata: one\n\ndata: two\ndata: lines\nid: 9\n\n: comment\n\ndata: three\r\n\r\n'
  const bytes = new TextEncoder().encode(sse)
  // Frames and events both split across chunk borders.
  const framed = [frame('d', bytes.slice(0, 11)), frame('d', bytes.slice(11)), frame('e', '{"ok":true}')]
  const joined = Buffer.concat(framed)
  const calls = netStub(() => streamResponse([joined.subarray(0, 7), joined.subarray(7, 30), joined.subarray(30)]))

  const stream = await api.net.stream({ url: 'https://api.example/sse', headers: { Accept: 'text/event-stream' } })
  assert.equal(stream.status, 200)
  assert.equal(stream.ok, true)
  assert.equal(stream.url, 'https://api.example/final')
  assert.equal(stream.headers['content-type'], 'text/event-stream')
  const events = []
  for await (const event of stream.events()) events.push(event)
  assert.deepEqual(events, [{ event: 'delta', data: 'one', id: '' }, { event: 'message', data: 'two\nlines', id: '9' },
    { event: 'message', data: 'three', id: '9' }])
  assert.equal(calls[0].action, 'stream')
  assert.equal(calls[0].session, tokenOf('online'))
  assert.throws(() => stream[Symbol.asyncIterator](), /read once/)

  const raw = await api.net.stream({ url: 'https://api.example/raw' })
  let text = ''
  for await (const chunk of raw) text += new TextDecoder().decode(chunk)
  assert.equal(text, sse)

  netStub(() => streamResponse([frame('d', 'partial'), frame('e', '{"error":"the stream is larger than this plugin may receive"}')]))
  const capped = await api.net.stream({ url: 'https://api.example/big' })
  await assert.rejects(async () => { for await (const _ of capped) { /* drain */ } }, /larger than this plugin may receive/)

  netStub(() => streamResponse([frame('d', 'partial')]))
  const cut = await api.net.stream({ url: 'https://api.example/cut' })
  await assert.rejects(async () => { for await (const _ of cut) { /* drain */ } }, /interrupted/)
})

/** A fetch that stays open until its signal aborts. */
const hanging = call => new Promise((_, reject) => {
  call.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
})

test('an AbortSignal cancels the request in the webview and in Go', async () => {
  const api = globalThis.__online
  const calls = netStub(call => call.action === 'cancel' ? json({ ok: true }) : hanging(call))
  const controller = new AbortController()
  const pending = api.net.request({ url: 'https://api.example/slow', signal: controller.signal })
  await h.flush()
  assert.equal(calls.length, 1)
  controller.abort()
  await assert.rejects(pending, error => error.name === 'AbortError')
  await h.flush()
  const cancel = calls.find(call => call.action === 'cancel')
  assert.deepEqual(cancel.body, { requestId: calls[0].body.requestId })
  assert.equal(cancel.session, tokenOf('online'))

  // A signal that is already aborted never sends the request.
  const before = calls.length
  await assert.rejects(api.net.request({ url: 'https://api.example/slow', signal: AbortSignal.abort() }), error => error.name === 'AbortError')
  assert.ok(calls.slice(before).every(call => call.action !== 'request'))
})

test('unloading a plugin aborts its requests and closes its sockets', async () => {
  await h.use(...both(3))
  const api = globalThis.__online
  const calls = netStub(call => {
    if (call.action === 'ws/open') {
      return new Response(streamOf([new TextEncoder().encode('{"type":"open","id":"sock-1","protocol":""}\n')], { close: false }))
    }
    return call.action === 'request' ? hanging(call) : json({ ok: true })
  })
  const pending = api.net.request({ url: 'https://api.example/slow' })
  pending.catch(() => undefined)
  const socket = await api.net.connectWebSocket({ url: 'wss://api.example/live' })
  const closes = []
  socket.onClose(event => closes.push(event))
  await h.flush()

  await h.use(manifest('offline', { revision: 3, permissions: ['ui:chrome'] }))
  await assert.rejects(pending, error => error.name === 'AbortError')
  assert.ok(calls.find(call => call.action === 'request').signal.aborted)
  assert.ok(calls.find(call => call.action === 'ws/open').signal.aborted)
  assert.equal(closes.length, 1)
  await assert.rejects(socket.send('late'), /closed/)
  await assert.rejects(api.net.request({ url: 'https://api.example/' }), /is not active/)
})

test('connectWebSocket relays frames both ways under the plugin session', async () => {
  await h.use(...both(4))
  const api = globalThis.__online
  let relay
  const calls = netStub(call => {
    if (call.action !== 'ws/open') return json({ ok: true })
    return new Response(new ReadableStream({ start(controller) { relay = controller } }))
  })
  const line = event => relay.enqueue(new TextEncoder().encode(JSON.stringify(event) + '\n'))
  const opening = api.net.connectWebSocket({ url: 'wss://api.example/live', protocols: ['chat'], headers: { Authorization: 'Bearer ws' } })
  await h.flush()
  line({ type: 'open', id: 'sock-9', protocol: 'chat' })
  // A frame that arrives before the plugin listens is kept for it.
  line({ type: 'message', text: 'early' })
  const socket = await opening
  await h.flush()
  assert.equal(socket.protocol, 'chat')
  assert.deepEqual(calls[0].body, { url: 'wss://api.example/live', protocols: ['chat'], headers: { Authorization: 'Bearer ws' } })
  assert.equal(calls[0].session, tokenOf('online'))

  const received = []
  const closes = []
  socket.onMessage(data => received.push(data))
  socket.onClose(event => closes.push(event))
  line({ type: 'message', text: 'ހެލޯ' })
  line({ type: 'message', binary: true, base64: Buffer.from([4, 5]).toString('base64') })
  await h.flush()
  assert.equal(received[0], 'early')
  assert.equal(received[1], 'ހެލޯ')
  assert.deepEqual([...received[2]], [4, 5])

  await socket.send('ping')
  await socket.send(new Uint8Array([1, 2]))
  assert.deepEqual(calls.filter(call => call.action === 'ws/send').map(call => call.body), [
    { id: 'sock-9', text: 'ping' }, { id: 'sock-9', binary: true, base64: Buffer.from([1, 2]).toString('base64') }])

  socket.close(4001, 'done')
  await h.flush()
  assert.deepEqual(calls.find(call => call.action === 'ws/close').body, { id: 'sock-9', code: 4001, reason: 'done' })
  line({ type: 'close', code: 4001, reason: 'done' })
  relay.close()
  await h.flush()
  assert.deepEqual(closes, [{ code: 4001, reason: 'done' }])
  await assert.rejects(socket.send('late'), /closed/)
})

test('secrets are the calling plugin\'s own and never show in logs or toasts', async () => {
  await h.use(manifest('online', { revision: 5, permissions: ['network', 'storage', 'ui:chrome'],
    settingsSchema: [{ key: 'apiKey', label: 'API key', type: 'secret' }] }))
  const api = globalThis.__online
  const secret = 'sk-live-1234567890'
  h.backend.secrets.other = { apiKey: 'another-plugins-secret' }

  await api.secrets.set('apiKey', secret)
  const sent = h.backend.hostCalls.filter(([method]) => method === 'pluginhostservice.SetSecret').at(-1)
  assert.deepEqual(sent.slice(1), [tokenOf('online'), 'apiKey', secret])
  assert.equal(await api.secrets.get('apiKey'), secret)
  assert.equal(await api.secrets.get('missing'), null)
  assert.equal(await api.secrets.has('apiKey'), true)
  assert.deepEqual(await api.secrets.keys(), ['apiKey'])
  assert.equal(h.backend.secrets.other.apiKey, 'another-plugins-secret')
  // A key cannot be shaped to name another plugin's secret.
  for (const crafted of ['other:apiKey', '../other/apiKey', '', 'a b', 7]) {
    await assert.rejects(api.secrets.get(crafted), TypeError)
  }
  await assert.rejects(api.secrets.set('apiKey', 42), TypeError)

  api.ui.notify('Saved key ' + secret + ' for you')
  assert.equal(h.plugins.toasts.at(-1).message, 'Saved key [REDACTED] for you')
  h.plugins.log('online', 'error', 'runtime', 'request with Bearer ' + secret + ' failed')
  assert.equal(h.plugins.logs.online.at(-1).message, 'request with Bearer [REDACTED] failed')
  assert.ok(!JSON.stringify(h.plugins.logs.online).includes(secret))
  assert.ok(!JSON.stringify(h.plugins.toasts).includes(secret))

  // A secret setting is redacted from the moment it is written.
  await api.settings.set('apiKey', 'sk-settings-0987654321')
  h.plugins.log('online', 'info', 'runtime', 'now using sk-settings-0987654321')
  assert.equal(h.plugins.logs.online.at(-1).message, 'now using [REDACTED]')

  await api.secrets.delete('apiKey')
  assert.equal(await api.secrets.get('apiKey'), null)
})

test('redactSecrets replaces whole values, longest first, and leaves short ones', async () => {
  const { redactSecrets, REDACTED } = await h.load('/src/lib/plugins/runtime.svelte.ts')
  const go = /Redacted = "([^"]+)"/.exec(readFileSync(root + '../internal/plugins/secrets.go', 'utf8'))[1]
  assert.equal(REDACTED, go)
  assert.equal(redactSecrets('a secret-one-long b secret-one c abc', ['secret-one', 'secret-one-long', 'abc']), 'a [REDACTED] b [REDACTED] c abc')
  assert.equal(redactSecrets('{"k":"pa\\"ss-word"}', ['pa"ss-word']), '{"k":"[REDACTED]"}')
  assert.equal(redactSecrets('', ['secret-one']), '')
})

test('openExternal passes only web links to Go', async () => {
  const api = globalThis.__online
  const opened = []
  h.backend.handlers['pluginhostservice.OpenExternal'] = (id, url) => void opened.push([id, url])
  for (const unsafe of ['file:///etc/passwd', 'javascript:alert(1)', 'data:text/html,x', 'edzet://oauth/x', 'example.com', '', null]) {
    await assert.rejects(api.ui.openExternal(unsafe), TypeError)
  }
  await api.ui.openExternal(' https://example.com/docs ')
  assert.deepEqual(opened, [['online', 'https://example.com/docs']])
})

test('oauth.authorize runs in Go and its codes and tokens are redacted afterwards', async () => {
  const api = globalThis.__online
  const requests = []
  h.backend.handlers['pluginhostservice.OAuthAuthorize'] = (id, request) => {
    requests.push([id, request])
    return request.tokenUrl
      ? { state: 's1', redirectUri: 'http://127.0.0.1:5000/oauth/callback', token: { access_token: 'access-token-abcdef', expires_in: 3600 } }
      : { state: 's2', redirectUri: 'edzet://oauth/online', code: 'auth-code-123456', codeVerifier: 'verifier-123456789' }
  }
  const withToken = await api.oauth.authorize({ authUrl: 'https://auth.example/a', tokenUrl: 'https://auth.example/t', clientId: 'client-1',
    scopes: ['drive.file'], extraParams: { access_type: 'offline' } })
  assert.deepEqual(withToken, { state: 's1', redirectUri: 'http://127.0.0.1:5000/oauth/callback',
    token: { access_token: 'access-token-abcdef', expires_in: 3600 } })
  assert.deepEqual(requests[0], ['online', { authUrl: 'https://auth.example/a', clientId: 'client-1', tokenUrl: 'https://auth.example/t',
    scopes: ['drive.file'], extraParams: { access_type: 'offline' } }])

  const withCode = await api.oauth.authorize({ authUrl: 'https://auth.example/a', clientId: 'client-1', redirect: 'edzet' })
  assert.equal(withCode.code, 'auth-code-123456')
  assert.equal(requests[1][1].redirect, 'edzet')

  h.plugins.log('online', 'info', 'runtime', 'got access-token-abcdef and auth-code-123456 with verifier-123456789')
  assert.equal(h.plugins.logs.online.at(-1).message, 'got [REDACTED] and [REDACTED] with [REDACTED]')
  await assert.rejects(api.oauth.authorize({ clientId: 'c' }), TypeError)
})

test('the webview policy lets plugins reach the web but not load remote code or frames', () => {
  const html = readFileSync(root + 'index.html', 'utf8')
  const policy = /http-equiv="Content-Security-Policy" content="([^"]+)"/.exec(html)[1]
  const directive = name => policy.split(';').map(part => part.trim().split(/\s+/)).find(([head]) => head === name).slice(1)
  assert.ok(directive('connect-src').includes('https:') && directive('connect-src').includes('wss:'))
  assert.ok(directive('script-src').includes("'wasm-unsafe-eval'"))
  assert.ok(!directive('script-src').includes("'unsafe-eval'") && !directive('script-src').includes('https:'))
  assert.deepEqual(directive('frame-src'), ["'self'", 'blob:', 'data:'])
  assert.deepEqual(directive('object-src'), ["'none'"])
  assert.doesNotMatch(html, /sandbox/i)
})

test('the trust warning says what a plugin can do and what Edzet blocks', () => {
  const modal = readFileSync(root + 'src/lib/components/PluginTrustModal.svelte', 'utf8')
  for (const can of [/outbound web requests/, /vault you have open/, /own private plugin folder/]) assert.match(modal, can)
  for (const blocked of [/outside the open vault/, /Terminal commands and other programs/, /AI Chat or your AI CLIs/,
    /accept incoming connections/]) assert.match(modal, blocked)
  assert.match(modal, /Trust & Enable/)
  assert.match(modal, />Cancel</)

  const view = readFileSync(root + 'src/lib/components/PluginsView.svelte', 'utf8')
  assert.doesNotMatch(view, /isolation === 'sandbox'/)
  // Install, Add Folder and both enable paths go through the warning.
  assert.match(view, /action: 'install'[^]*InstallPluginFromGitHub/)
  assert.match(view, /action: 'add'[^]*AddLocalPlugin/)
  assert.equal(view.match(/enableWithConsent\(plugin,/g).length, 3)
  assert.match(view, /field\.type === 'secret'/)
  assert.match(view, /type=\{shown \? 'text' : 'password'\}/)
})
