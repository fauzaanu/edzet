// The plugin's own files (api.data) and downloads into them: what reaches Go,
// under which session, and what is refused before it gets there.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

let h
let tokenOf
before(async () => {
  h = await startHarness('plugin-data')
  for (const id of ['whisper', 'backup', 'reader', 'online']) {
    h.sources[id] = { 'index.js': 'export function activate(api) { globalThis.__' + id + ' = api }' }
  }
  tokenOf = id => [...h.backend.sessions].find(([, plugin]) => plugin === id)[0]
})
after(() => h?.server.close())

const all = revision => [
  manifest('whisper', { revision, permissions: ['storage', 'network'] }),
  manifest('backup', { revision, permissions: ['storage', 'network'] }),
  manifest('reader', { revision, permissions: ['editor:read'] }),
  manifest('online', { revision, permissions: ['network'] }),
]
const pattern = size => {
  const out = new Uint8Array(size)
  for (let i = 0; i < size; i++) out[i] = (i * 31 + (i >> 11)) & 255
  return out
}
const lines = events => new Response(events.map(event => JSON.stringify(event) + '\n').join(''),
  { headers: { 'Content-Type': 'application/x-ndjson' } })
const json = (body, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

test('data methods need the storage permission, and a download needs network too', async () => {
  const { METHOD_PERMISSIONS } = await h.load('/src/lib/plugins/permissions.ts')
  const methods = ['readText', 'readBytes', 'writeText', 'writeBytes', 'readStream', 'writeStream', 'stat', 'list', 'mkdir',
    'delete', 'rename', 'usage']
  for (const method of methods) assert.equal(METHOD_PERMISSIONS['data.' + method], 'storage', method)
  assert.equal(METHOD_PERMISSIONS['net.downloadToData'], 'network')

  await h.use(...all(1))
  assert.deepEqual(Object.keys(globalThis.__whisper.data).sort(), [...methods].sort())
  h.backend.dataRequests.length = 0
  h.backend.netFetch = () => { throw new Error('reached Go') }
  const reader = globalThis.__reader
  for (const method of methods) {
    await assert.rejects(async () => reader.data[method]('a.txt', 'x'), /needs the "storage" permission/, method)
  }
  await assert.rejects(reader.net.downloadToData({ url: 'https://example.com/a', path: 'a.bin' }), /needs the "network" permission/)
  // Network alone is not enough to write a file.
  await assert.rejects(globalThis.__online.net.downloadToData({ url: 'https://example.com/a', path: 'a.bin' }),
    /needs the "storage" permission/)
  assert.equal(h.backend.dataRequests.length, 0)
  assert.ok(!h.backend.hostCalls.some(([method]) => method.startsWith('pluginhostservice.Data')))
})

test('paths that leave the plugin folder never reach Go', async () => {
  await h.use(...all(2))
  const api = globalThis.__whisper
  h.backend.dataRequests.length = 0
  h.backend.hostCalls.length = 0
  let downloads = 0
  h.backend.netFetch = () => { downloads++; return lines([{ type: 'done' }]) }
  const refused = ['../backup/keys.json', 'models/../../backup/keys.json', '..', '/etc/passwd', '/Users/me/.ssh/id_rsa',
    'a\\b', '..\\backup', 'C:\\Windows\\x', 'C:/Windows', 'a\u0000b', 'a//b', './a', 'a/.', 'a/', '', 42, null, undefined]
  for (const bad of refused) {
    const what = JSON.stringify(bad) ?? 'undefined'
    for (const scope of ['global', 'vault']) {
      await assert.rejects(api.data.readText(bad, { scope }), /data path/, 'readText ' + what)
      await assert.rejects(api.data.readBytes(bad, { scope }), /data path/, 'readBytes ' + what)
      await assert.rejects(api.data.writeText(bad, 'x', { scope }), /data path/, 'writeText ' + what)
      await assert.rejects(api.data.writeBytes(bad, new Uint8Array(1), { scope }), /data path/, 'writeBytes ' + what)
      await assert.rejects(api.data.readStream(bad, { scope }), /data path/, 'readStream ' + what)
      await assert.rejects(api.data.writeStream(bad, { scope }), /data path/, 'writeStream ' + what)
      await assert.rejects(api.data.stat(bad, { scope }), /data path/, 'stat ' + what)
      await assert.rejects(api.data.delete(bad, { scope, recursive: true }), /data path/, 'delete ' + what)
      await assert.rejects(api.data.mkdir(bad, { scope }), /data path/, 'mkdir ' + what)
      await assert.rejects(api.data.rename(bad, 'ok.txt', { scope }), /data path/, 'rename from ' + what)
      await assert.rejects(api.data.rename('ok.txt', bad, { scope }), /data path/, 'rename to ' + what)
      if (bad) await assert.rejects(api.data.list(bad, { scope }), /data path/, 'list ' + what)
    }
    await assert.rejects(api.net.downloadToData({ url: 'https://example.com/model', path: bad }), /data path/, 'download ' + what)
    await assert.rejects(api.net.request({ url: 'https://example.com/upload', method: 'POST',
      multipart: [{ name: 'file', dataPath: bad ?? null }] }), /data path/, 'multipart ' + what)
  }
  await assert.rejects(api.data.readText('a.txt', { scope: 'host' }), /data scope/)
  await assert.rejects(api.net.downloadToData({ url: 'https://example.com/model', path: 'a.bin', scope: '../vault' }), /data scope/)
  await assert.rejects(api.data.readBytes('a.txt', { offset: -1 }), /offset/)
  await assert.rejects(api.data.readBytes('a.txt', { length: 1.5 }), /length/)
  assert.equal(h.backend.dataRequests.length, 0)
  assert.equal(h.backend.hostCalls.length, 0)
  assert.equal(downloads, 0)
})

test('each plugin reads and writes only its own folder, by its own session', async () => {
  await h.use(...all(3))
  const whisper = globalThis.__whisper
  const backup = globalThis.__backup
  h.backend.data = { global: {}, vault: {} }
  h.backend.dataRequests.length = 0
  h.backend.hostCalls.length = 0

  const saved = await whisper.data.writeText('notes/ތާނަ file.txt', 'ދިވެހި text')
  assert.deepEqual(saved, { path: 'notes/ތާނަ file.txt', isDir: false, size: 17, modifiedAt: '2026-01-01T00:00:00Z' })
  await whisper.data.writeBytes('state.bin', new Uint8Array([1, 2, 3, 4, 5]), { scope: 'vault' })
  await whisper.data.writeBytes('blob.bin', new Blob([new Uint8Array([9, 8, 7])]))
  await whisper.data.writeBytes('buffer.bin', new Uint8Array([6, 5]).buffer)
  assert.equal(await whisper.data.readText('notes/ތާނަ file.txt'), 'ދިވެހި text')
  assert.deepEqual([...await whisper.data.readBytes('state.bin', { scope: 'vault' })], [1, 2, 3, 4, 5])
  assert.deepEqual([...await whisper.data.readBytes('state.bin', { scope: 'vault', offset: 1, length: 3 })], [2, 3, 4])
  assert.deepEqual([...await whisper.data.readBytes('state.bin', { scope: 'vault', offset: 3 })], [4, 5])
  assert.deepEqual([...await whisper.data.readBytes('state.bin', { scope: 'vault', offset: 99 })], [])
  assert.deepEqual([...await whisper.data.readBytes('state.bin', { scope: 'vault', length: 0 })], [])
  assert.deepEqual([...await whisper.data.readBytes('blob.bin')], [9, 8, 7])

  // The scopes are separate, and the default is "global".
  assert.equal(await whisper.data.stat('state.bin'), null)
  assert.deepEqual((await whisper.data.list()).map(entry => entry.path), ['blob.bin', 'buffer.bin'])
  assert.deepEqual((await whisper.data.list('', { recursive: true })).map(entry => entry.path),
    ['blob.bin', 'buffer.bin', 'notes/ތާނަ file.txt'])
  assert.deepEqual((await whisper.data.list('notes')).map(entry => entry.path), ['notes/ތާނަ file.txt'])
  assert.deepEqual(await whisper.data.usage(), { usedBytes: 22, quotaBytes: h.backend.dataQuota, fileCount: 3 })
  assert.deepEqual(await whisper.data.usage({ scope: 'vault' }), { usedBytes: 5, quotaBytes: h.backend.dataQuota, fileCount: 1 })

  // The other plugin's same paths are its own, empty folder.
  assert.equal(await backup.data.stat('blob.bin'), null)
  assert.deepEqual(await backup.data.list('', { recursive: true }), [])
  await assert.rejects(backup.data.readText('notes/ތާނަ file.txt'), error => error.code === 'not_found')
  await backup.data.delete('notes', { recursive: true })
  await backup.data.writeText('blob.bin', 'backup wrote this')
  assert.deepEqual([...await whisper.data.readBytes('blob.bin')], [9, 8, 7])
  assert.equal(await whisper.data.readText('notes/ތާނަ file.txt'), 'ދިވެހި text')

  await whisper.data.rename('buffer.bin', 'moved/buffer.bin')
  await whisper.data.mkdir('cache/tiles')
  await whisper.data.delete('blob.bin')
  assert.deepEqual((await whisper.data.list('', { recursive: true })).map(entry => entry.path),
    ['moved/buffer.bin', 'notes/ތާނަ file.txt'])

  // Every call carried the caller's session token and never a plugin id.
  const tokens = { [tokenOf('whisper')]: 'whisper', [tokenOf('backup')]: 'backup' }
  assert.ok(h.backend.dataRequests.length > 8)
  for (const request of h.backend.dataRequests) {
    assert.ok(tokens[request.token], 'a data request without a session token')
    assert.ok(!/whisper|backup/.test(request.url), 'a plugin id in a data URL: ' + request.url)
  }
  for (const [method, token, ...rest] of h.backend.hostCalls.filter(([name]) => name.startsWith('pluginhostservice.Data'))) {
    assert.ok(tokens[token], method + ' without a session token')
    assert.ok(!rest.includes('whisper') && !rest.includes('backup'), method + ' named a plugin')
  }
  // Path segments are escaped one by one, so a name cannot change the route.
  assert.ok(h.backend.dataRequests.some(request =>
    request.url.endsWith('/edzet-plugin-io/data/global/notes/' + encodeURIComponent('ތާނަ file.txt'))))
  await whisper.data.writeText('odd?name#1%2e%2e.txt'.replace('?', 'q'), 'kept')
  assert.equal(await whisper.data.readText('oddqname#1%2e%2e.txt'), 'kept')
})

test('large files move in pieces, past the old 16 MiB ceiling', async () => {
  await h.use(...all(4))
  const api = globalThis.__whisper
  h.backend.data = { global: {}, vault: {} }
  const content = pattern(18 * 1024 * 1024 + 4321)

  // A stream written in odd-sized pieces goes out as chunked upload requests.
  h.backend.dataRequests.length = 0
  const writer = (await api.data.writeStream('models/ggml-base.bin')).getWriter()
  const reused = new Uint8Array(700_000)
  for (let offset = 0; offset < content.length; offset += reused.length) {
    const part = content.subarray(offset, offset + reused.length)
    // The same buffer every time: the stream must copy what it is given.
    reused.set(part)
    await writer.write(part.length === reused.length ? reused : reused.slice(0, part.length))
  }
  assert.equal(await api.data.stat('models/ggml-base.bin'), null, 'the file is visible before the stream closed')
  await writer.close()
  const chunks = h.backend.dataRequests.filter(request => request.method === 'PUT')
  assert.ok(chunks.length >= 4, 'the upload went out in ' + chunks.length + ' requests')
  assert.ok(chunks.every(chunk => chunk.bytes <= 5 * 1024 * 1024), 'a chunk held too much in memory')
  assert.deepEqual(Buffer.compare(h.backend.data.global.whisper.get('models/ggml-base.bin'), content), 0)
  assert.equal((await api.data.stat('models/ggml-base.bin')).size, content.length)

  // Reading streams ranged pieces, one per pull.
  h.backend.dataRequests.length = 0
  const pieces = []
  const reader = (await api.data.readStream('models/ggml-base.bin')).getReader()
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    assert.ok(value.length <= 4 * 1024 * 1024)
    pieces.push(value)
  }
  assert.equal(Buffer.compare(Buffer.concat(pieces), content), 0)
  const ranges = h.backend.dataRequests.map(request => request.range)
  assert.equal(ranges.length, 5)
  assert.equal(ranges[0], 'bytes=0-4194303')
  assert.equal(ranges[4], 'bytes=16777216-' + (content.length - 1))

  // A window of the file, in small pieces, as a WASM runtime would read it.
  const window = []
  for await (const value of await api.data.readStream('models/ggml-base.bin', { offset: 1_000_000, length: 300_000, chunkSize: 100_000 })) {
    window.push(value)
  }
  assert.equal(window.length, 3)
  assert.equal(Buffer.compare(Buffer.concat(window), content.subarray(1_000_000, 1_300_000)), 0)
  // A reader that stops early asks for no more.
  h.backend.dataRequests.length = 0
  const early = (await api.data.readStream('models/ggml-base.bin')).getReader()
  await early.read()
  await early.cancel()
  assert.equal(h.backend.dataRequests.length, 1)
  await assert.rejects(api.data.readStream('models/missing.bin'), error => error.code === 'not_found')

  // An aborted stream leaves no file and ends its upload.
  const aborted = (await api.data.writeStream('models/partial.bin')).getWriter()
  await aborted.write(pattern(5 * 1024 * 1024))
  await aborted.abort()
  await h.flush()
  assert.equal(await api.data.stat('models/partial.bin'), null)
  assert.equal(h.backend.uploads.size, 0)

  // Unloading the plugin drops the uploads it left open.
  const open = (await api.data.writeStream('models/unfinished.bin')).getWriter()
  await open.write(pattern(5 * 1024 * 1024))
  assert.equal(h.backend.uploads.size, 1)
  await h.use(...all(5).filter(plugin => plugin.id !== 'whisper'))
  assert.ok(h.backend.dataRequests.some(request => request.method === 'DELETE' && request.url.includes('upload=')))
  await assert.rejects(api.data.readText('models/ggml-base.bin'), /no longer active|unloaded|disabled|not active/i)

  // The quota's refusal reaches the plugin with Go's own reason and code.
  await h.use(...all(6))
  h.backend.dataQuota = 1024
  await assert.rejects(globalThis.__backup.data.writeBytes('too-big.bin', pattern(2048)),
    error => error.code === 'quota_exceeded' && error.status === 413 && /storage is full/.test(error.message))
  h.backend.dataQuota = 64 * 1024 * 1024
})

test('downloadToData streams to disk in Go and reports progress', async () => {
  await h.use(...all(7))
  const api = globalThis.__whisper
  const calls = []
  let answer = () => lines([
    { type: 'progress', total: 1000 }, { type: 'progress', received: 400, total: 1000 },
    { type: 'done', received: 1000, total: 1000, status: 200, url: 'https://cdn.example/final.bin', path: 'models/base.bin',
      size: 1000, sha256: 'ab'.repeat(32) }])
  h.backend.netFetch = async (url, init) => {
    calls.push({ url, session: init.headers['X-Edzet-Plugin-Session'], body: JSON.parse(init.body), signal: init.signal })
    return answer(calls.at(-1))
  }
  const progress = []
  const result = await api.net.downloadToData({ url: 'https://example.com/model.bin', path: 'models/base.bin',
    expectedSha256: 'ab'.repeat(32), headers: { Authorization: 'Bearer hf' }, timeoutMs: 60_000,
    onProgress: event => progress.push(event) })
  assert.deepEqual(result, { path: 'models/base.bin', scope: 'global', size: 1000, sha256: 'ab'.repeat(32), status: 200,
    url: 'https://cdn.example/final.bin' })
  assert.deepEqual(progress, [{ received: 0, total: 1000 }, { received: 400, total: 1000 }])
  assert.equal(calls.length, 1)
  assert.ok(calls[0].url.endsWith('/edzet-plugin-io/net/download'))
  assert.equal(calls[0].session, tokenOf('whisper'))
  const { requestId, ...sent } = calls[0].body
  assert.ok(requestId)
  assert.deepEqual(sent, { url: 'https://example.com/model.bin', headers: { Authorization: 'Bearer hf' }, timeoutMs: 60_000,
    scope: 'global', path: 'models/base.bin', expectedSha256: 'ab'.repeat(32) })
  // The bytes never came through the webview.
  assert.equal(h.backend.data.global.whisper?.get('models/base.bin'), undefined)

  // A checksum mismatch, a quota refusal and an HTTP error reach the plugin as errors with codes.
  answer = () => lines([{ type: 'progress', total: 10 }, { type: 'error', code: 'checksum_mismatch',
    message: 'the file does not match its SHA-256 checksum' }])
  await assert.rejects(api.net.downloadToData({ url: 'https://example.com/model.bin', path: 'models/base.bin', scope: 'vault',
    expectedSha256: 'cd'.repeat(32) }), error => error.code === 'checksum_mismatch' && /SHA-256/.test(error.message))
  assert.equal(calls.at(-1).body.scope, 'vault')
  answer = () => json({ error: 'the download is larger than this plugin\'s storage', code: 'quota_exceeded' }, 413)
  await assert.rejects(api.net.downloadToData({ url: 'https://example.com/model.bin', path: 'models/base.bin' }),
    error => error.code === 'quota_exceeded' && error.status === 413)
  answer = () => json({ error: 'the download answered HTTP 404', code: 'http_status' }, 502)
  await assert.rejects(api.net.downloadToData({ url: 'https://example.com/missing.bin', path: 'models/base.bin' }),
    error => error.code === 'http_status')
  // A stream that ends without a result is a failure, never a silent success.
  answer = () => lines([{ type: 'progress', received: 5, total: 10 }])
  await assert.rejects(api.net.downloadToData({ url: 'https://example.com/model.bin', path: 'models/base.bin' }), /interrupted/)
  // A throwing progress listener does not fail the download.
  answer = () => lines([{ type: 'progress', total: 1 }, { type: 'done', path: 'a.bin', size: 1, sha256: 'x', status: 200, url: 'u' }])
  assert.equal((await api.net.downloadToData({ url: 'https://example.com/a', path: 'a.bin',
    onProgress: () => { throw new Error('listener bug') } })).size, 1)

  // An abort ends the request and tells Go to stop the download.
  const controller = new AbortController()
  const cancelled = []
  h.backend.netFetch = async (url, init) => {
    if (url.endsWith('/net/cancel')) { cancelled.push(JSON.parse(init.body).requestId); return json({ ok: true }) }
    calls.push({ url, body: JSON.parse(init.body) })
    return new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))))
  }
  const pending = api.net.downloadToData({ url: 'https://example.com/big.bin', path: 'big.bin', signal: controller.signal })
  await h.flush()
  controller.abort()
  await assert.rejects(pending, error => error.name === 'AbortError')
  await h.flush()
  assert.deepEqual(cancelled, [calls.at(-1).body.requestId])
})

test('a multipart part can name a data file instead of carrying its bytes', async () => {
  await h.use(...all(8))
  const api = globalThis.__backup
  const calls = []
  h.backend.netFetch = async (url, init) => {
    calls.push(JSON.parse(init.body))
    return json({ status: 200, statusText: 'OK', url: 'https://www.googleapis.com/upload', headers: {}, bodyText: '{"id":"1"}' })
  }
  const response = await api.net.request({ url: 'https://www.googleapis.com/upload', method: 'POST', responseType: 'json', multipart: [
    { name: 'metadata', value: '{"name":"vault.zip"}', contentType: 'application/json' },
    { name: 'file', dataPath: 'backups/vault.zip', contentType: 'application/zip' },
    { name: 'other', dataPath: 'state/index.bin', dataScope: 'vault', filename: 'index.bin' },
  ] })
  assert.deepEqual(response.json, { id: '1' })
  assert.deepEqual(calls[0].multipart, [
    { fieldName: 'metadata', contentType: 'application/json', textValue: '{"name":"vault.zip"}' },
    { fieldName: 'file', contentType: 'application/zip', dataPath: 'backups/vault.zip', dataScope: 'global' },
    { fieldName: 'other', filename: 'index.bin', dataPath: 'state/index.bin', dataScope: 'vault' },
  ])
  // No file bytes were read into the webview for the upload.
  assert.ok(!JSON.stringify(calls[0]).includes('dataBase64'))
  await assert.rejects(api.net.request({ url: 'https://example.com/', method: 'POST',
    multipart: [{ name: 'file', dataPath: 'a.bin', dataScope: 'host' }] }), /data scope/)
})
