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
const stubRuntimePlugin = {
  name: 'stub-edzet-runtime',
  enforce: 'pre',
  resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
  load(id) {
    if (id === '\0edzet-runtime') return `
      export class RuntimeError extends Error {}
      export const Call = { ByName: async () => [], RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: () => () => undefined, Once: () => () => undefined, Off: () => undefined, Emit: async () => false }
      export const isDesktopRuntime = () => false`
  },
}

let server, helpers, focus, presence, editor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-ai-follow', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin, svelte()],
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

function live(callId, toolName, data = {}, status = 'Running', doc = '', project = 'p') {
  presence.follow({ callId, toolName, arguments: args(data), runId: 'run', status, scope: { projectId: project, documentId: doc } }, 'p')
}

test('live navigation includes reads, repeated files, the starting file and new result IDs', () => {
  editor.draft = { document: { id: 'deck', projectId: 'p', kind: 'presentation', title: 'D', body: '', version: 1 } }
  presence.start('run', 'chat', 'codex', { projectId: 'p', documentId: 'deck' })
  live('first', 'edzet_read_range', { id: 'wb', range: 'Income!B5:C9' })
  assert.equal(presence.request.documentId, 'wb')
  assert.deepEqual(presence.focus('wb').item, { sheet: 'Income', range: 'B5:C9' })
  assert.deepEqual(presence.locking('wb'), [], 'a read does not lock another file')
  presence.settle('first')
  live('second', 'edzet_get_slide', { id: 'deck', number: 2 })
  assert.equal(presence.request.documentId, 'deck', 'the open editor can be covered by a browser')
  assert.deepEqual(presence.focus('deck').item, { number: 2 })
  live('third', 'edzet_write_range', { id: 'wb', range: 'Bills!A5' })
  assert.equal(presence.request.documentId, 'wb')
  assert.deepEqual(presence.focus('wb').item, { sheet: 'Bills', range: 'A5' })
  assert.equal(presence.locking('wb').length, 1)
  presence.settle('third')
  live('fourth', 'edzet_get_document_blocks', { id: 'd', from: 18 })
  assert.equal(presence.blockRequest.index, 18)
  live('fifth', 'edzet_edit_document_blocks', { id: 'd', operations: [{ ref: 'b3:abc' }] })
  assert.deepEqual(presence.blockRequest.refs, [['b3:abc', 'b3:abc']])
  presence.settle('fifth')
  live('c1', 'edzet_create_presentation')
  live('c2', 'edzet_create_document')
  live('c2', 'edzet_create_document', {}, 'Done', 'new-doc')
  live('c1', 'edzet_create_presentation', {}, 'Done', 'older-deck')
  assert.equal(presence.request.documentId, 'new-doc', 'late create completion does not replace newer navigation')
  assert.ok(presence.runs.run.written.includes('older-deck'))
  presence.settle('c2')
  presence.end('run')
  assert.deepEqual(presence.locking('wb'), [])
})

test('targetless calls, other projects and chat history leave the current file in place', () => {
  presence.start('run', 'chat', 'claude', { projectId: 'p', documentId: 'a' })
  presence.observe('run', { callId: 'history', toolName: 'edzet_update_document', arguments: args({ id: 'other' }), status: 'Done' })
  assert.equal(presence.request, null)
  live('x', 'edzet_search_tools', { query: 'private' })
  assert.equal(presence.request, null)
  live('y', 'edzet_get_document', { id: 'other' }, 'Running', '', 'other')
  assert.equal(presence.request, null)
  live('z', 'edzet_delegate_task')
  live('z', 'edzet_delegate_task', {}, 'Done')
  assert.equal(presence.request, null)
  live('b', 'edzet_browser_evaluate')
  assert.equal(presence.request, null, 'native browser dispatch owns the tab')
  presence.end('run')
})

test('follows the sheet an AI run writes in the open spreadsheet', () => {
  editor.draft = { document: { id: 'wb', projectId: 'p', kind: 'spreadsheet', title: 'W', body: '', version: 1, direction: 'auto' } }
  presence.start('sheet-run', 'chat', 'codex', { projectId: 'p', documentId: 'wb' })
  assert.deepEqual(presence.locking('wb'), [], 'scope alone does not lock the spreadsheet')
  presence.observe('sheet-run', { callId: 'w1', toolName: 'edzet_write_range', arguments: args({ id: 'wb', version: 1, range: 'Data!B2:C3', values: [] }), status: 'Running' })
  assert.deepEqual(presence.locking('wb').map(run => run.id), ['sheet-run'], 'an in-flight write locks the sheet')
  presence.follow({ callId: 'w1', toolName: 'edzet_write_range', runId: 'sheet-run', status: 'Running',
    arguments: args({ id: 'wb', range: 'Data!B2:C3' }), scope: { projectId: 'p' } }, 'p')
  assert.deepEqual(presence.focus('wb')?.item, { sheet: 'Data', range: 'B2:C3' })
  assert.deepEqual(presence.items('wb'), [{ mode: 'write', item: { sheet: 'Data', range: 'B2:C3' } }])
  assert.equal(presence.glow('wb').page, 'write')
  presence.end('sheet-run')
  assert.deepEqual(presence.locking('wb'), [])
  editor.draft = null
})

test('no-follow mode blocks automatic document, block, and item navigation while preserving write locks and manual focus', () => {
  presence.start('run', 'chat', 'codex', { projectId: 'p', documentId: 'doc-a' })
  presence.setFollowEnabled(false)
  try {
    live('nf-read', 'edzet_get_document_blocks', { id: 'doc-b', from: 12 })
    assert.equal(presence.request, null, 'reads never request navigation in no-follow mode')
    assert.equal(presence.blockRequest, null, 'reads never scroll blocks in no-follow mode')
    assert.equal(presence.latestTargetForRun('run')?.documentId, 'doc-b', 'latestTarget still tracks for WorkingAgentIndicator')
    live('nf-read', 'edzet_get_document_blocks', { id: 'doc-b', from: 12 }, 'Done', 'doc-b')
    assert.equal(presence.request, null)

    live('nf-write', 'edzet_write_range', { id: 'wb', range: 'Sheet1!A1:B2' })
    assert.equal(presence.request, null, 'writes never request navigation in no-follow mode')
    assert.equal(presence.focus('wb'), undefined, 'writes never emit automatic item focus in no-follow mode')
    assert.equal(presence.locking('wb').length, 1, 'writes still lock the target document')
    live('nf-write', 'edzet_write_range', { id: 'wb', range: 'Sheet1!A1:B2' }, 'Done', 'wb')
    assert.equal(presence.request, null)
    assert.ok(presence.runs.run.written.includes('wb'))

    // Disabling follow clears pending automatic requests but preserves explicit manual focus.
    presence.setFollowEnabled(true)
    live('auto-nav', 'edzet_get_slide', { id: 'deck', number: 2 })
    assert.equal(presence.request?.documentId, 'deck')
    assert.equal(presence.focus('deck')?.item.number, 2)
    presence.revealBlocks({ key: 'k', runId: 'run', projectId: 'p', threadId: '', documentId: 'doc-a', toolName: 'edzet_get_document_blocks', mode: 'read', harness: 'codex', index: 5, updatedAt: Date.now() })
    assert.equal(presence.blockRequest?.manual, true)
    presence.setFollowEnabled(false)
    assert.equal(presence.request, null)
    assert.equal(presence.focus('deck'), undefined)
    assert.equal(presence.blockRequest?.manual, true, 'manual reveal is preserved when turning off follow')
  } finally {
    presence.end('run')
    presence.setFollowEnabled(true)
  }
})
