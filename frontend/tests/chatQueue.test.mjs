import assert from 'node:assert/strict'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

let server, store, assistant, ai
const sent = []
const item = text => ({
  id: text, text, attachments: [], contexts: [], scope: { projectId: 'p', documentId: 'doc' },
  harness: 'codex', model: 'model', effort: 'low', createdAt: Date.now(),
})

before(async () => {
  server = await createServer({
    root: fileURLToPath(new URL('..', import.meta.url)),
    configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    plugins: [svelte(), {
      name: 'queue-fixture',
      transform(_, id) {
        if (id.endsWith('/desktop/aiservice.ts')) return `
          export const SteerChat = request => fixture.steer(request)
          export const RunScheduleNow = id => fixture.schedule(id)
          export const fixture = {}
        `
      },
    }],
  })
  const load = path => server.ssrLoadModule(path)
  ;({ chatThreads: store } = await load('/src/lib/stores/chatThreads.svelte.ts'))
  ;({ assistant } = await load('/src/lib/stores/assistant.svelte.ts'))
  ;({ fixture: ai } = await load('/bindings/edzet/internal/desktop/aiservice.ts'))
  store.refreshLatest = async () => {}
  assistant.attach = id => { assistant.runs[id] = { settled: false } }
})

after(() => server?.close())

beforeEach(() => {
  sent.length = 0
  store.threads = { a: { id: 'a' }, b: { id: 'b' } }
  store.messages = {}
  store.runs = { a: 'first' }
  store.clearQueue('a')
  store.clearQueue('b')
  assistant.runs = {}
  assistant.startChat = async request => 'run-' + sent.push(request)
})

function finish(status, id = store.runs.a) {
  assistant.runs[id] = { settled: true, status, activity: [] }
  return store.finishRun('a', id)
}

test('edit, reorder and delete are isolated by thread and preserve context', () => {
  store.enqueue('a', item('one'))
  store.enqueue('a', { ...item('two'), contexts: [{ label: 'file', text: 'details' }] })
  store.enqueue('b', item('one'))
  store.moveQueued('a', 1, 0)
  store.updateQueued('a', 'two', 'revised')
  assert.deepEqual(store.queues.a.map(row => row.text), ['revised', 'one'])
  assert.equal(store.queues.a[0].contexts[0].text, 'details')
  store.removeQueued('a', 'one')
  assert.equal(store.queues.a.length, 1)
  store.clearQueue('a')
  assert.equal(store.queues.b[0].text, 'one')
})

test('clean completion sends one head per run, even on duplicate completion', async () => {
  store.enqueue('a', item('one'))
  store.enqueue('a', item('two'))
  await Promise.all([finish('done'), finish('done', 'first')])
  assert.deepEqual(sent.map(request => request.message), ['one'])
  assert.equal(sent[0].scope.documentId, 'doc')
  await finish('done')
  assert.deepEqual(sent.map(request => request.message), ['one', 'two'])
})

for (const status of ['failed', 'cancelled']) {
  test(status + ' holds the queue until explicit resume', async () => {
    store.enqueue('a', item('one'))
    await finish(status)
    assert.equal(store.queuePaused.a, true)
    assert.equal(sent.length, 0)
    await store.resumeQueue('a')
    assert.equal(sent.length, 1)
  })
}

test('a failed start restores the head and pauses', async () => {
  assistant.startChat = async () => { throw Error('offline') }
  store.enqueue('a', item('one'))
  store.enqueue('a', item('two'))
  await finish('done')
  assert.deepEqual(store.queues.a.map(row => row.text), ['one', 'two'])
  assert.equal(store.queuePaused.a, true)
})

test('intentional cancellation while steering neither pauses nor drains', async () => {
  store.enqueue('a', item('later'))
  store.enqueue('a', item('now'))
  ai.steer = async request => {
    assert.equal(request.message, 'now')
    await finish('cancelled')
    return 'replacement'
  }
  await store.steerQueued('a', 'now')
  assert.equal(store.runs.a, 'replacement')
  assert.ok(!store.queuePaused.a)
  assert.equal(sent.length, 0)
  await finish('done')
  assert.deepEqual(sent.map(request => request.message), ['later'])
})

test('send now refuses a busy chat and attaches the scheduled run when idle', async () => {
  ai.schedule = async id => 'scheduled-' + id
  await assert.rejects(store.runScheduleNow('a', 'task'), /finish/)
  await store.runScheduleNow('b', 'task')
  assert.equal(store.runs.b, 'scheduled-task')
  assert.ok(assistant.runs['scheduled-task'])
})

test('a turn ending during inline editing cannot send the old text', async () => {
  store.enqueue('a', item('old'))
  store.editingQueued.set('a', 'old')
  await finish('done')
  assert.equal(sent.length, 0)
  assert.equal(store.queuePaused.a, true)
  store.updateQueued('a', 'old', 'new')
  store.editingQueued.delete('a')
  await store.resumeQueue('a')
  assert.equal(sent[0].message, 'new')
})
