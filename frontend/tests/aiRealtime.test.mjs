// Headless checks that AI writes reach the open item in realtime: overlapping
// reconciles never drop a newer version, and a finished write tool or run
// reloads the open item even when no workspace:changed arrives.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})

const backend = { saved: new Map(), reads: [], manual: false, run: null }
const document = (id, version) => ({
  id, version, title: id, body: 'v' + version, folderId: null, projectId: 'p', kind: 'presentation', styleId: null, direction: 'auto',
})
const save = (id, version) => backend.saved.set(id, document(id, version))
globalThis.__edzetCall = async (_service, name, ...args) => {
  if (name === 'GetDocument') {
    // The answer is what was saved when the read began, as with a real query.
    const result = structuredClone(backend.saved.get(args[0]))
    let release
    const gate = new Promise(resolve => { release = resolve })
    backend.reads.push({ id: args[0], release })
    if (!backend.manual) release()
    await gate
    return result
  }
  if (name === 'StartChat') return 'run-' + (++backend.runs)
  if (name === 'GetRun') {
    if (backend.getRunError) throw backend.getRunError
    return structuredClone(backend.run)
  }
  if (name === 'CancelRun') {
    if (backend.cancelRunError) throw backend.cancelRunError
    return undefined
  }
  return []
}
backend.runs = 0
const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: (...args) => globalThis.__edzetCall(...args), RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

let server, helpers, editor, assistant, studio
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-ai-realtime', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  helpers = await server.ssrLoadModule('/src/lib/ai/presence.ts')
  editor = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).editor
  assistant = (await server.ssrLoadModule('/src/lib/stores/assistant.svelte.ts')).assistant
  studio = (await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts')).studio
})
after(async () => { await server?.close() })

const tick = () => new Promise(resolve => setTimeout(resolve, 5))
beforeEach(async () => {
  backend.manual = false
  await editor.open(null)
  save('deck', 5)
  save('other', 1)
  await editor.open('deck')
  backend.reads.length = 0
})

/** Starts two overlapping reconciles, the first reading v6 and the second v7. */
async function overlap(listed) {
  backend.manual = true
  save('deck', 6)
  const first = editor.reconcile('deck', listed ? 6 : undefined, 'p')
  await tick()
  save('deck', 7)
  const second = editor.reconcile('deck', listed ? 7 : undefined, 'p')
  await tick()
  return [first, second]
}

for (const listed of [true, false]) {
  const how = listed ? 'listed versions' : 'no listed version'
  test(`v7 is kept when the v6 read finishes first (${how})`, async () => {
    const [first, second] = await overlap(listed)
    backend.reads[0].release()
    await first
    assert.equal(editor.draft.document.version, 6)
    backend.manual = false
    backend.reads[1].release()
    await second
    assert.equal(editor.draft.document.version, 7)
    assert.equal(editor.draft.document.body, 'v7')
    assert.equal(editor.conflict, false)
  })

  test(`v7 is kept when the v7 read finishes first (${how})`, async () => {
    const [first, second] = await overlap(listed)
    backend.reads[1].release()
    await second
    backend.manual = false
    backend.reads[0].release()
    await first
    assert.equal(editor.draft.document.version, 7)
  })
}

test('a reconcile in flight never touches a document opened or closed meanwhile', async () => {
  for (const next of ['other', null]) {
    await editor.open(null)
    save('deck', 5)
    await editor.open('deck')
    backend.reads.length = 0
    backend.manual = true
    save('deck', 6)
    const reconciling = editor.reconcile('deck', undefined, 'p')
    await tick()
    backend.manual = false
    await editor.open(next)
    backend.reads[0].release()
    await reconciling
    assert.equal(editor.draft?.document.id ?? null, next)
  }
})

test('a newer version never overwrites unsaved edits', async () => {
  editor.inlinePaused = true
  editor.editDocument({ body: 'local' })
  save('deck', 6)
  await editor.reconcile('deck', undefined, 'p')
  assert.equal(editor.conflict, true)
  assert.equal(editor.draft.document.body, 'local')
  editor.inlinePaused = false
  // Leave no conflict behind: it would stop the next test from reopening.
  editor.resolve(await editor.review(), false)
})

test('slide, document and range writes name the document they write', () => {
  for (const tool of ['edzet_set_slide', 'edzet_add_slide', 'edzet_update_document', 'edzet_write_range']) {
    const target = helpers.callTarget(tool, JSON.stringify({ id: 'deck', version: 5 }))
    assert.equal(target.mode, 'write', tool)
    assert.deepEqual(target.documents.map(item => item.id), ['deck'], tool)
  }
})

let sequence
const event = (toolName, status, args = { id: 'deck' }) => ({
  kind: 'mcp', sequence: ++sequence, callId: 'c' + Math.ceil(sequence / 2), toolName, status, arguments: JSON.stringify(args),
})

/** Starts a chat run whose snapshots are taken from backend.run. */
async function startRun() {
  sequence = 0
  backend.run = { status: 'running', text: '', sessionId: '', events: [] }
  const id = await assistant.startChat({ message: 'edit', harness: 'codex', model: '', scope: { projectId: 'p', documentId: 'deck' } })
  await tick()
  const seen = []
  return async (events, status = 'running') => {
    // GetRun returns every event of the run so far.
    seen.push(...events)
    backend.run = { status, text: '', sessionId: '', events: [...seen] }
    await assistant.reconcile(id)
    await tick()
  }
}

test('a finished write tool reloads the open item without any workspace:changed', async () => {
  const step = await startRun()
  save('deck', 6)
  await step([event('edzet_set_slide', 'Running')])
  assert.equal(editor.draft.document.version, 5, 'a running call changed nothing yet')
  await step([event('edzet_set_slide', 'Done')])
  assert.equal(editor.draft.document.version, 6)
  await step([], 'completed')
})

test('reads and writes elsewhere read nothing until the run ends', async () => {
  const step = await startRun()
  await step([event('edzet_get_slide', 'Done'), event('edzet_update_document', 'Done', { id: 'other' })])
  assert.equal(backend.reads.length, 0)
  // The run wrote something, so its end reloads the open item once.
  save('deck', 6)
  await step([], 'completed')
  assert.equal(backend.reads.length, 1)
  assert.equal(editor.draft.document.version, 6)
})

test('a run that only read reloads nothing when it ends', async () => {
  const step = await startRun()
  await step([event('edzet_get_slide', 'Done')], 'completed')
  assert.equal(backend.reads.length, 0)
})

test('a generated image bumps the media revision and reloads the open item at the end', async () => {
  const step = await startRun()
  const start = studio.mediaRevision
  await step([event('image_generation', 'Done', {})])
  assert.equal(studio.mediaRevision, start + 1)
  save('deck', 6)
  await step([], 'completed')
  assert.equal(studio.mediaRevision, start + 2)
  assert.equal(editor.draft.document.version, 6)
})

test('readRun settles on terminal status even when snapshot events are empty and on not_found errors', async () => {
  backend.getRunError = null
  backend.cancelRunError = null
  sequence = 0
  backend.run = { status: 'running', text: 'partial', sessionId: '', events: [{ kind: 'response', sequence: 5, text: 'partial' }] }
  const id1 = await assistant.startChat({ message: 'hi', harness: 'codex', model: '', scope: { projectId: 'p', documentId: 'deck' } })
  await tick()
  assert.equal(assistant.runs[id1].sequence, 5)
  // Backend returns terminal status with an empty events list: must still settle!
  backend.run = { status: 'done', text: 'final answer', sessionId: 's1', events: [] }
  await assistant.reconcile(id1)
  assert.equal(assistant.runs[id1].settled, true)
  assert.equal(assistant.runs[id1].status, 'done')
  assert.equal(assistant.runs[id1].text, 'final answer')

  // If GetRun fails with not_found (evicted run), the run settles instead of staying stuck forever.
  backend.run = { status: 'running', text: '', sessionId: '', events: [] }
  const id2 = await assistant.startChat({ message: 'hi', harness: 'codex', model: '', scope: { projectId: 'p', documentId: 'deck' } })
  await tick()
  const notFound = new Error('AI run not found')
  notFound.cause = { code: 'not_found', message: 'AI run not found' }
  backend.getRunError = notFound
  backend.cancelRunError = notFound
  await assistant.stop(id2)
  assert.equal(assistant.runs[id2].settled, true)
  assert.equal(assistant.runs[id2].status, 'cancelled')
  backend.getRunError = null
  backend.cancelRunError = null
})

test('pure create tools do not spuriously reload the currently open document', async () => {
  const step = await startRun()
  await step([event('edzet_create_document', 'Done', { title: 'Brand new note' })])
  assert.equal(backend.reads.length, 0)
  await step([], 'completed')
})
