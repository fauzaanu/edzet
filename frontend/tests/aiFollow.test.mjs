// Headless checks for AI presence on presentations and spreadsheets: which
// slide or sheet a tool call touches, the lock, and following a chat run.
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

let server, helpers, focus, presence, editor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-ai-follow', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [stubWailsPlugin, svelte()],
    optimizeDeps: { noDiscovery: true },
  })
  helpers = await server.ssrLoadModule('/src/lib/ai/presence.ts')
  focus = await server.ssrLoadModule('/src/lib/ai/itemFocus.ts')
  presence = (await server.ssrLoadModule('/src/lib/stores/presence.svelte.ts')).presence
  editor = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).editor
})
after(async () => { await server?.close() })

const args = value => JSON.stringify(value)

test('maps presentation tools to reads, writes, decks and slides', () => {
  for (const tool of ['edzet_list_presentations', 'edzet_get_presentation', 'edzet_get_slide']) {
    assert.equal(helpers.callMode(tool), 'read', tool)
  }
  for (const tool of ['edzet_create_presentation', 'edzet_set_slide', 'edzet_add_slide', 'edzet_delete_slide',
    'edzet_reorder_slides', 'edzet_set_slide_notes', 'edzet_update_presentation_theme']) {
    assert.equal(helpers.callMode(tool), 'write', tool)
  }
  assert.deepEqual(helpers.callTarget('edzet_get_presentation', args({ id: 'deck', detail: true })),
    { mode: 'read', documents: [{ id: 'deck' }], kind: 'presentation' })
  assert.deepEqual(helpers.callTarget('edzet_get_slide', args({ id: 'deck', number: 2 })),
    { mode: 'read', documents: [{ id: 'deck' }], kind: 'presentation', item: { number: 2 } })
  // A slide's body placeholder is slide text, never the document body.
  assert.deepEqual(helpers.callTarget('edzet_set_slide', args({ id: 'deck', version: 3, slideId: 's2', body: '- Point' })),
    { mode: 'write', documents: [{ id: 'deck' }], kind: 'presentation', item: { slideId: 's2' } })
  assert.deepEqual(helpers.callTarget('edzet_set_slide_notes', args({ id: 'deck', version: 3, number: 4, notes: 'x' })).item, { number: 4 })
  assert.deepEqual(helpers.callTarget('edzet_add_slide', args({ id: 'deck', version: 3, position: 2 })).item, { added: true, number: 2 })
  assert.deepEqual(helpers.callTarget('edzet_add_slide', args({ id: 'deck', version: 3 })).item, { added: true })
  assert.deepEqual(helpers.callTarget('edzet_delete_slide', args({ id: 'deck', version: 3, number: 1 })).item, { number: 1 })
  assert.equal(helpers.callTarget('edzet_update_presentation_theme', args({ id: 'deck', version: 3, theme: {} })).item, undefined)
  assert.equal(helpers.callTarget('edzet_reorder_slides', args({ id: 'deck', version: 3, slideIds: ['a'] })).item, undefined)
  assert.deepEqual(helpers.callTarget('edzet_create_presentation', args({ projectId: 'p', title: 'Atolls' })),
    { mode: 'write', documents: [], created: { kind: 'presentation', title: 'Atolls' } })
})

test('maps spreadsheet tools to reads, writes, workbooks, sheets and ranges', () => {
  for (const tool of ['edzet_list_spreadsheets', 'edzet_list_sheets', 'edzet_read_range']) {
    assert.equal(helpers.callMode(tool), 'read', tool)
  }
  for (const tool of ['edzet_create_spreadsheet', 'edzet_write_range', 'edzet_add_sheet', 'edzet_rename_sheet',
    'edzet_delete_sheet', 'edzet_set_sheet_rtl']) {
    assert.equal(helpers.callMode(tool), 'write', tool)
  }
  assert.deepEqual(helpers.callTarget('edzet_read_range', args({ id: 'wb', range: "'Sheet 2'!B:B" })),
    { mode: 'read', documents: [{ id: 'wb' }], kind: 'spreadsheet', item: { sheet: 'Sheet 2', range: 'B:B' } })
  assert.deepEqual(helpers.callTarget('edzet_write_range', args({ id: 'wb', version: 2, sheet: 'Data', range: 'B2', values: [['1']] })).item,
    { sheet: 'Data', range: 'B2' })
  assert.deepEqual(helpers.callTarget('edzet_write_range', args({ id: 'wb', version: 2, range: 'Data!A1:C3' })).item,
    { sheet: 'Data', range: 'A1:C3' })
  assert.deepEqual(helpers.callTarget('edzet_add_sheet', args({ id: 'wb', version: 2, name: 'Totals', position: 0 })).item,
    { added: true, sheet: 'Totals', position: 0 })
  assert.deepEqual(helpers.callTarget('edzet_rename_sheet', args({ id: 'wb', version: 2, sheet: 'Old', name: 'New' })).item, { sheet: 'New' })
  assert.equal(helpers.callTarget('edzet_list_sheets', args({ id: 'wb' })).item, undefined)
  assert.deepEqual(helpers.callTarget('edzet_create_spreadsheet', args({ title: 'Budget' })).created, { kind: 'spreadsheet', title: 'Budget' })
  assert.deepEqual(helpers.callTarget('edzet_create_document', args({ title: 'Notes', kind: 'note' })).created, { kind: 'document', title: 'Notes' })
  assert.deepEqual(helpers.splitRange("'It''s'!A1"), { sheet: "It's", range: 'A1' })
})

test('resolves the slide and sheet to follow', () => {
  const slides = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]
  assert.equal(focus.slideIndex({ slideId: 'b' }, slides), 1)
  assert.equal(focus.slideIndex({ slideId: 'missing' }, slides), null)
  assert.equal(focus.slideIndex({ number: 3 }, slides), 2)
  assert.equal(focus.slideIndex({ number: 9 }, slides), 2, 'a deleted last slide falls back to the new last')
  assert.equal(focus.slideIndex({ added: true }, slides), 2, 'an appended slide is the last')
  assert.equal(focus.slideIndex({ added: true, number: 1 }, slides), 0)
  assert.equal(focus.slideIndex(undefined, slides), null)
  const names = ['Sheet1', 'Data', 'ހަރަދު']
  assert.equal(focus.sheetIndex({ sheet: 'data' }, names), 1)
  assert.equal(focus.sheetIndex({ sheet: 'ހަރަދު', range: 'A1' }, names), 2)
  assert.equal(focus.sheetIndex({ range: 'A1' }, names), null, 'no sheet named: the active sheet')
  assert.equal(focus.sheetIndex({ added: true }, names), 2)
  assert.equal(focus.sheetIndex({ added: true, position: 0 }, names), 0)
  assert.equal(focus.sheetIndex({ sheet: 'Gone' }, names), null)
})

test('opens a created or changed item only when nothing would be lost', () => {
  assert.equal(helpers.followAction({ targetId: 'x', openId: 'x', dirty: true, lockedOpen: false }), 'none')
  assert.equal(helpers.followAction({ targetId: 'x', dirty: false, lockedOpen: false }), 'open', 'start screen')
  assert.equal(helpers.followAction({ targetId: 'x', openId: 'y', dirty: false, lockedOpen: false }), 'open')
  assert.equal(helpers.followAction({ targetId: 'x', openId: 'y', dirty: true, lockedOpen: true }), 'open', 'the AI holds the open item')
  assert.equal(helpers.followAction({ targetId: 'x', openId: 'y', dirty: true, lockedOpen: false }), 'offer')
  const appeared = [
    { id: 'n1', kind: 'note', title: 'Atolls' },
    { id: 'p1', kind: 'presentation', title: 'Other' },
    { id: 'p2', kind: 'presentation', title: 'Atolls' },
  ]
  assert.equal(helpers.createdMatch({ kind: 'presentation', title: 'atolls' }, appeared)?.id, 'p2')
  assert.equal(helpers.createdMatch({ kind: 'presentation' }, appeared)?.id, 'p2')
  assert.equal(helpers.createdMatch({ kind: 'document', title: 'Atolls' }, appeared)?.id, 'n1')
  assert.equal(helpers.createdMatch({ kind: 'spreadsheet' }, appeared), undefined)
})

test('locks, glows and follows the open deck, and follows new items during chat only', () => {
  editor.draft = { document: { id: 'deck', projectId: 'p', kind: 'presentation', title: 'D', body: '', version: 1, direction: 'auto' } }
  presence.start('run', 'chat', 'claude', { projectId: 'p', documentId: '' })
  assert.deepEqual(presence.locking('deck'), [])

  presence.observe('run', { callId: 'c1', toolName: 'edzet_get_slide', arguments: args({ id: 'deck', number: 2 }), status: 'Running' })
  assert.equal(presence.glow('deck').page, 'read')
  assert.deepEqual(presence.items('deck'), [{ mode: 'read', item: { number: 2 } }])
  assert.equal(presence.focus('deck'), undefined, 'reads never move the view')
  assert.deepEqual(presence.locking('deck'), [])

  presence.observe('run', { callId: 'c2', toolName: 'edzet_add_slide', arguments: args({ id: 'deck', version: 1 }), status: 'Running' })
  assert.deepEqual(presence.locking('deck').map(run => run.id), ['run'], 'a write locks the deck')
  assert.deepEqual(presence.focus('deck')?.item, { added: true })
  assert.equal(presence.request, null, 'the open deck needs no follow')

  // A write to another deck asks the app to follow it, once.
  presence.observe('run', { callId: 'c3', toolName: 'edzet_set_slide', arguments: args({ id: 'other', version: 1, number: 1 }), status: 'Running' })
  assert.equal(presence.request?.documentId, 'other')
  presence.settle(presence.request.key)
  presence.observe('run', { callId: 'c4', toolName: 'edzet_set_slide', arguments: args({ id: 'other', version: 2, number: 2 }), status: 'Running' })
  assert.equal(presence.request, null)

  // A created deck is followed once it appears in the sidebar.
  presence.observe('run', { callId: 'c5', toolName: 'edzet_create_presentation', arguments: args({ projectId: 'p', title: 'Atolls' }), status: 'Running' })
  presence.listed([{ id: 'note', kind: 'note', title: 'Atolls' }])
  assert.equal(presence.request, null, 'a note is not the created deck')
  presence.listed([{ id: 'new', kind: 'presentation', title: 'Atolls' }])
  assert.deepEqual({ ...presence.request, key: undefined }, { key: undefined, runId: 'run', documentId: 'new', created: 'presentation' })
  presence.settle(presence.request.key)

  // Ending the run unlocks, stops following and drops pending creates.
  presence.observe('run', { callId: 'c6', toolName: 'edzet_create_spreadsheet', arguments: args({ title: 'Budget' }), status: 'Running' })
  presence.end('run')
  assert.deepEqual(presence.locking('deck'), [])
  assert.equal(presence.focus('deck'), undefined)
  presence.listed([{ id: 'wb', kind: 'spreadsheet', title: 'Budget' }])
  assert.equal(presence.request, null, 'nothing follows after the run ends')

  // Inline runs never follow or lock.
  presence.start('inline', 'inline', 'codex', { projectId: 'p', documentId: 'deck' })
  presence.observe('inline', { callId: 'i1', toolName: 'edzet_set_slide', arguments: args({ id: 'other2', version: 1 }), status: 'Running' })
  assert.equal(presence.request, null)
  presence.end('inline')
})

test('follows the sheet an AI run writes in the open spreadsheet', () => {
  editor.draft = { document: { id: 'wb', projectId: 'p', kind: 'spreadsheet', title: 'W', body: '', version: 1, direction: 'auto' } }
  presence.start('sheet-run', 'chat', 'codex', { projectId: 'p', documentId: 'wb' })
  assert.deepEqual(presence.locking('wb').map(run => run.id), ['sheet-run'], 'a scoped chat locks from its start')
  presence.observe('sheet-run', { callId: 'w1', toolName: 'edzet_write_range', arguments: args({ id: 'wb', version: 1, range: 'Data!B2:C3', values: [] }), status: 'Running' })
  assert.deepEqual(presence.focus('wb')?.item, { sheet: 'Data', range: 'B2:C3' })
  assert.deepEqual(presence.items('wb'), [{ mode: 'write', item: { sheet: 'Data', range: 'B2:C3' } }])
  assert.equal(presence.glow('wb').page, 'write')
  presence.end('sheet-run')
  assert.deepEqual(presence.locking('wb'), [])
  editor.draft = null
})
