// The Whisper voice-input plugin, end to end through the real plugin runtime:
// a model download inside api.jobs.run, straight to the plugin's own data, a
// streamed read of the model, the transcript inserted at the cursor, and a
// clean teardown. Go's side of the same flow (rate limit, SHA-256, os.Root,
// Range reads, revocation) is internal/plugins/whisper_e2e_test.go.
// No window opens and nothing leaves the process. Run with: npm test
import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import { after, before, test } from 'node:test'
import { documentRecord, manifest, startHarness } from './pluginHarness.mjs'

const MODEL = 'models/ggml-tiny.bin'
const model = Buffer.from(Uint8Array.from({ length: 300_000 }, (_, index) => (index * 31 + (index >> 11)) & 255))
const modelSha = createHash('sha256').update(model).digest('hex')
const lines = events => new Response(events.map(event => JSON.stringify(event) + '\n').join(''),
  { headers: { 'Content-Type': 'application/x-ndjson' } })

let h
let downloads
before(async () => {
  h = await startHarness('whisper-e2e')
  h.backend.documents.set('d1', documentRecord('d1', { title: 'ނޯޓު', body: 'ފުރަތަމަ ޕެރެގްރާފް.' }))
  h.sources['whisper-voice'] = { 'index.js': `
    const MODEL = '${MODEL}'
    export function activate(api) {
      const log = globalThis.__whisper = { api, progress: [], jobProgress: [] }
      // The mic button. Its files never show in the Files sidebar: they live in api.data.
      log.status = api.ui.registerStatusItem({ id: 'mic', text: 'Dictate', icon: 'Mic', onClick: () => log.dictate() })
      log.ensureModel = (url = 'https://models.example/ggml-tiny.bin') => api.jobs.run(async ({ signal, progress }) => {
        if (await api.data.stat(MODEL)) return 'cached'
        const saved = await api.net.downloadToData({ url, path: MODEL, expectedSha256: '${modelSha}', signal,
          onProgress(step) { log.progress.push(step); progress('Downloading the model', step.total ? step.received / step.total : undefined) } })
        return saved.sha256
      }, { label: 'Download model' })
      // Stands in for the WASM runtime: it reads the model in pieces and "hears" its size.
      log.dictate = async () => {
        let bytes = 0
        let pieces = 0
        for await (const piece of await api.data.readStream(MODEL, { chunkSize: 65536 })) { bytes += piece.length; pieces++ }
        log.pieces = pieces
        return api.editor.insertAtCursor('ދިވެހި ' + bytes)
      }
    }
    export function deactivate() { globalThis.__whisper.deactivated = true }` }
  h.sources.snoop = { 'index.js': 'export function activate(api) { globalThis.__snoop = api }' }

  // Go's download endpoint: it checks the session, writes the file into that plugin's folder and reports progress.
  downloads = []
  h.backend.netFetch = async (url, init) => {
    if (url.endsWith('/net/cancel')) return new Response('{"ok":true}')
    const id = h.backend.sessions.get(init.headers['X-Edzet-Plugin-Session'])
    const body = JSON.parse(init.body)
    downloads.push({ url, id, body })
    if (body.url.endsWith('/stall.bin')) {
      return new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError'))))
    }
    const files = h.backend.data[body.scope][id] ??= new Map()
    files.set(body.path, model)
    return lines([{ type: 'progress', total: model.length }, { type: 'progress', received: 150_000, total: model.length },
      { type: 'done', received: model.length, total: model.length, status: 200, url: body.url, path: body.path,
        size: model.length, sha256: modelSha }])
  }
})
after(() => h?.server.close())

const whisper = (revision = 1) => manifest('whisper-voice', { revision, permissions: ['editor:write', 'ui:chrome', 'network', 'storage'] })
const snoop = (revision = 1) => manifest('snoop', { revision, permissions: ['storage', 'network'] })
const body = () => h.editor.draft.document.body

test('the model downloads once, inside a job, into the plugin\'s own data', async () => {
  await h.use(whisper(), snoop())
  assert.deepEqual(h.plugins.status['whisper-voice'], { state: 'active', error: '' })
  const log = globalThis.__whisper
  assert.equal(await log.ensureModel(), modelSha)
  assert.equal(downloads.length, 1)
  assert.ok(downloads[0].url.endsWith('/edzet-plugin-io/net/download'))
  assert.equal(downloads[0].id, 'whisper-voice', 'the session names the plugin, not the request')
  const { requestId, ...sent } = downloads[0].body
  assert.ok(requestId)
  assert.deepEqual(sent, { url: 'https://models.example/ggml-tiny.bin', scope: 'global', path: MODEL, expectedSha256: modelSha })
  assert.deepEqual(log.progress, [{ received: 0, total: model.length }, { received: 150_000, total: model.length }])
  assert.deepEqual(await log.api.data.stat(MODEL).then(entry => entry && entry.size), model.length)
  // A second run finds the file and makes no request.
  assert.equal(await log.ensureModel(), 'cached')
  assert.equal(downloads.length, 1)
})

test('no other plugin, and no path, reaches the model', async () => {
  const other = globalThis.__snoop
  assert.equal(await other.data.stat(MODEL), null)
  assert.deepEqual(await other.data.list('', { recursive: true }), [])
  await assert.rejects(other.data.readStream(MODEL), error => error.code === 'not_found')
  const requests = h.backend.dataRequests.length
  for (const bad of ['../whisper-voice/' + MODEL, '/etc/hosts', '..\\whisper-voice\\x.bin', 'models/../../escape.bin']) {
    await assert.rejects(other.data.readBytes(bad), /data path/, 'read ' + bad)
    await assert.rejects(other.net.downloadToData({ url: 'https://models.example/ggml-tiny.bin', path: bad }), /data path/, 'download ' + bad)
  }
  assert.equal(h.backend.dataRequests.length, requests, 'a refused path never reaches Go')
  assert.equal(downloads.length, 1)
})

test('the model streams in pieces and the transcript lands at the cursor', async () => {
  const log = globalThis.__whisper
  assert.equal(await h.editor.open('d1'), true)
  h.backend.dataRequests.length = 0
  assert.equal(await log.dictate(), true)
  assert.equal(log.pieces, Math.ceil(model.length / 65536))
  const ranges = h.backend.dataRequests.map(request => request.range).filter(Boolean)
  assert.equal(ranges[0], 'bytes=0-65535')
  assert.equal(ranges.at(-1), 'bytes=262144-' + (model.length - 1))
  assert.equal(body(), 'ފުރަތަމަ ޕެރެގްރާފް.\n\nދިވެހި ' + model.length)

  // While an AI run holds the document, the plugin writes nothing.
  const kept = body()
  h.editor.locked = true
  assert.equal(await log.dictate(), false)
  assert.equal(body(), kept)
  h.editor.locked = false

  // The status item is the plugin's only chrome.
  assert.deepEqual(h.plugins.statusItems.filter(item => item.pluginId === 'whisper-voice').map(item => item.text), ['Dictate'])
})

test('disabling the plugin ends its job, its session and its chrome', async () => {
  const log = globalThis.__whisper
  await log.api.data.delete(MODEL)
  const pending = log.ensureModel('https://models.example/stall.bin')
  const settled = pending.then(() => 'done', error => error)
  await h.flush()
  assert.equal(downloads.at(-1).body.url, 'https://models.example/stall.bin')
  assert.ok([...h.backend.sessions.values()].includes('whisper-voice'))

  await h.use(snoop())
  const outcome = await settled
  assert.ok(outcome instanceof Error, 'the download job ended with the plugin')
  assert.equal(log.deactivated, true)
  assert.equal(h.plugins.status['whisper-voice'], undefined)
  assert.equal(h.plugins.statusItems.some(item => item.pluginId === 'whisper-voice'), false)
  assert.equal([...h.backend.sessions.values()].includes('whisper-voice'), false, 'the session was revoked')
  // The API object the plugin kept is dead.
  await assert.rejects(log.api.data.readText(MODEL), /no longer active|unloaded|disabled|not active/i)
  await assert.rejects(log.api.net.downloadToData({ url: 'https://models.example/ggml-tiny.bin', path: MODEL }),
    /no longer active|unloaded|disabled|not active/i)
  assert.throws(() => log.api.editor.insertAtCursor('late'), /no longer active|unloaded|disabled|not active/i)
  await assert.rejects(log.api.jobs.run(() => 'late'), /no longer active|unloaded|disabled|not active/i)
  // The other plugin is untouched.
  assert.deepEqual(h.plugins.status.snoop, { state: 'active', error: '' })
  assert.equal(await globalThis.__snoop.data.stat(MODEL), null)
})
