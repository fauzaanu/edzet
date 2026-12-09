// Headless checks for AI presence: which paragraphs a tool call reads or
// writes, how long its glow lasts, and when the document is locked.
// Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))
Object.defineProperty(globalThis, 'localStorage', {
  configurable: true,
  value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
})
const stubWailsPlugin = {
  name: 'stub-wails-runtime',
  enforce: 'pre',
  resolveId(id) { if (id === '@wailsio/runtime') return '\0wails-runtime' },
  load(id) {
    if (id === '\0wails-runtime') return `
      export const Call = { ByID: async () => [] }
      export const Create = new Proxy({}, { get: () => () => value => value })
      export class CancellablePromise extends Promise {}
      export const Browser = { OpenURL: async () => undefined }
      export const Events = { On: () => () => undefined }`
  },
}

let server, helpers, presence, editor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-presence', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [stubWailsPlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  helpers = await server.ssrLoadModule('/src/lib/ai/presence.ts')
  presence = (await server.ssrLoadModule('/src/lib/stores/presence.svelte.ts')).presence
  editor = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).editor
})
after(async () => { await server?.close() })

const args = value => JSON.stringify(value, null, 2)
const body = 'First paragraph.\n\nSecond paragraph.\n\nThird paragraph.'

test('classifies tool calls as reads or writes and names their documents', () => {
  assert.equal(helpers.callMode('edzet_get_document'), 'read')
  assert.equal(helpers.callMode('edzet_search_documents'), 'read')
  assert.equal(helpers.callMode('edzet_update_document'), 'write')
  assert.equal(helpers.callMode('edzet_batch'), 'write')
  assert.deepEqual(helpers.callTarget('edzet_get_document', args({ id: 'd1' })), { mode: 'read', documents: [{ id: 'd1' }] })
  assert.deepEqual(helpers.callTarget('edzet_update_document', args({ id: 'd1', version: 3, body: 'New' })),
    { mode: 'write', documents: [{ id: 'd1', body: 'New' }] })
  assert.deepEqual(helpers.callTarget('edzet_batch', args({ commands: [
    { operation: 'update_document', target: { id: 'd1', version: 2 }, document: { body: 'B' } },
    { operation: 'create_snapshot', snapshot: { id: 'd2', version: 1, label: 'x' } },
  ] })), { mode: 'write', documents: [{ id: 'd1', body: 'B' }, { id: 'd2' }] })
  assert.deepEqual(helpers.callTarget('edzet_search_documents', args({ query: 'second' })),
    { mode: 'read', documents: [], query: 'second' })
  // Arguments over the display limit name nothing, so the page glows instead.
  assert.deepEqual(helpers.callTarget('edzet_update_document', '{"notice":"Arguments exceeded the display limit"}'),
    { mode: 'write', documents: [] })
  assert.deepEqual(helpers.callTarget('edzet_list_documents', 'not json'), { mode: 'read', documents: [] })
})

test('finds the changed and matching paragraphs', () => {
  assert.deepEqual(helpers.changedBlocks(['A', 'B', 'C'], ['A', 'B2', 'C']), ['B', 'B2'])
  assert.deepEqual(helpers.changedBlocks(['A', 'B'], ['A', 'B', 'D']), ['D'])
  assert.deepEqual(helpers.changedBlocks(['A\n', 'B'], ['A', 'B']), [])
  assert.deepEqual(helpers.matchingBlocks(['Hello world', 'ދިވެހި ބަސް', 'Other'], 'WORLD hello'), ['Hello world'])
  assert.deepEqual(helpers.matchingBlocks(['A'], '   '), [])
})

test('glows the written paragraph, keeps instant calls visible, and always unlocks', async () => {
  editor.draft = { document: { id: 'doc', projectId: 'p', title: 'T', body, version: 1, direction: 'auto' } }
  presence.start('run', 'chat', 'claude', { projectId: 'p', documentId: '' })
  assert.deepEqual(presence.locking('doc'), [], 'a workspace chat holds no document before it writes')

  // A read of the open document names no paragraph: the page glows.
  presence.observe('run', { callId: 'c1', toolName: 'edzet_get_document', arguments: args({ id: 'doc' }), status: 'Running' })
  assert.equal(presence.glow('doc').page, 'read')
  presence.observe('run', { callId: 'c1', toolName: 'edzet_get_document', arguments: '', status: 'Done' })
  assert.equal(presence.glow('doc').page, 'read', 'an instant call still shows')

  // A write with a new body glows exactly the paragraph it replaces, and locks.
  const next = body.replace('Second paragraph.', 'A better second paragraph.')
  presence.observe('run', { callId: 'c2', toolName: 'edzet_update_document', arguments: args({ id: 'doc', version: 1, body: next }), status: 'Running' })
  const glow = presence.glow('doc')
  assert.equal(glow.blocks.get('Second paragraph.'), 'write')
  assert.equal(glow.blocks.get('A better second paragraph.'), 'write')
  assert.equal(glow.blocks.has('First paragraph.'), false)
  assert.deepEqual(presence.locking('doc').map(run => run.id), ['run'])

  // Search reads glow the matching paragraphs.
  presence.observe('run', { callId: 'c3', toolName: 'edzet_search_documents', arguments: args({ query: 'third' }), status: 'Done' })
  assert.equal(presence.glow('doc').blocks.get('Third paragraph.'), 'read')

  // Ending the run (done, error, cancel or disconnect) unlocks at once and the glow fades.
  presence.end('run')
  assert.deepEqual(presence.locking('doc'), [])
  await new Promise(resolve => setTimeout(resolve, helpers.MIN_VISIBLE_MS + helpers.AFTERGLOW_MS + 80))
  const faded = presence.glow('doc')
  assert.equal(faded.page, null)
  assert.equal(faded.blocks.size, 0)

  // A document-scoped chat locks from its start; an inline run never does.
  presence.start('scoped', 'chat', 'codex', { projectId: 'p', documentId: 'doc' })
  presence.start('inline', 'inline', 'codex', { projectId: 'p', documentId: 'doc' })
  assert.deepEqual(presence.locking('doc').map(run => run.id), ['scoped'])
  // A reload while it works glows the changed paragraph from the before and after text.
  presence.reloaded('doc', body, body + '\n\nAdded by AI.')
  assert.equal(presence.glow('doc').blocks.get('Added by AI.'), 'write')
  presence.end('scoped')
  presence.end('inline')
  assert.deepEqual(presence.locking('doc'), [])
})

test('an item a chat run creates stays locked and the top bar stays lit until the run ends', () => {
  editor.draft = { document: { id: 'sales', projectId: 'p', title: 'Sales', body, version: 1, direction: 'auto' } }
  presence.start('live', 'chat', 'codex', { projectId: 'p', documentId: 'sales' })
  presence.observe('live', { callId: 'c1', toolName: 'edzet_create_spreadsheet', arguments: args({ projectId: 'p', title: 'Debt sources' }), status: 'Running' })
  presence.observe('live', { callId: 'c1', toolName: 'edzet_create_spreadsheet', arguments: '', status: 'Done' })
  presence.listed([{ id: 'debt', kind: 'spreadsheet', title: 'Debt sources' }])
  assert.equal(presence.request?.documentId, 'debt', 'the app follows the created item')
  presence.settle(presence.request.key)
  assert.ok(presence.runs.live.written.includes('debt'), 'the created item is recorded as written')
  // Auto-followed, and still thinking between tool calls: locked and lit.
  assert.deepEqual(presence.locking('debt').map(run => run.id), ['live'])
  assert.deepEqual(presence.working('debt', 'p').map(run => run.id), ['live'])
  assert.deepEqual(presence.working(undefined, 'p').map(run => run.id), ['live'], 'a blank canvas in the folder stays lit')
  assert.deepEqual(presence.working('other', 'p').map(run => run.id), ['live'], 'another item in the folder stays lit')
  assert.deepEqual(presence.working('other', 'q'), [], 'another folder is not lit')
  presence.end('live')
  assert.deepEqual(presence.locking('debt'), [])
  assert.deepEqual(presence.working('debt', 'p'), [])
})

test('workspace and inline runs light the top bar for their whole run', () => {
  presence.start('ws', 'chat', 'claude', { projectId: 'p', documentId: '' })
  assert.deepEqual(presence.working(undefined, 'p').map(run => run.id), ['ws'])
  presence.end('ws')
  assert.deepEqual(presence.working(undefined, 'p'), [])
  presence.start('slip', 'inline', 'codex', { projectId: 'p', documentId: 'doc' })
  assert.deepEqual(presence.locking('doc'), [], 'inline runs never lock')
  assert.deepEqual(presence.working('doc', 'p').map(run => run.id), ['slip'])
  assert.deepEqual(presence.working('other', 'p'), [], 'an inline run lights only its own item')
  presence.end('slip')
  assert.deepEqual(presence.working('doc', 'p'), [])
})
