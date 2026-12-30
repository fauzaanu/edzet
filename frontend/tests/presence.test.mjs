// Headless checks for AI presence: which paragraphs a tool call reads or
// writes, how long its glow lasts, and when the document is locked.
// Run with: npm test
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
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

let server, helpers, presence, editor
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-presence', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin],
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

test('glows the written paragraph, keeps instant calls visible, and always unlocks', async t => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'] })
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
  t.mock.timers.tick(helpers.MIN_VISIBLE_MS + helpers.AFTERGLOW_MS + 80)
  const faded = presence.glow('doc')
  assert.equal(faded.page, null)
  assert.equal(faded.blocks.size, 0)

  // Scope and reads leave the document editable until a write begins.
  presence.start('scoped', 'chat', 'codex', { projectId: 'p', documentId: 'doc' })
  presence.start('inline', 'inline', 'codex', { projectId: 'p', documentId: 'doc' })
  assert.deepEqual(presence.locking('doc'), [])
  const read = { callId: 'read', toolName: 'edzet_get_document', arguments: args({ id: 'doc' }) }
  presence.observe('scoped', { ...read, status: 'Running' })
  assert.deepEqual(presence.locking('doc'), [])
  presence.observe('scoped', { ...read, status: 'Done' })
  const write = { toolName: 'edzet_edit_document_blocks', arguments: args({ id: 'doc', operations: [] }) }
  presence.observe('scoped', { ...write, callId: 'first', status: 'Running' })
  assert.deepEqual(presence.locking('doc').map(run => run.id), ['scoped'])
  presence.observe('scoped', { ...write, callId: 'first', status: 'Failed' })
  assert.deepEqual(presence.locking('doc'), [], 'a failed write releases the lock')
  presence.observe('scoped', { ...write, callId: 'retry', status: 'Running' })
  presence.observe('scoped', { ...write, callId: 'retry', status: 'Done' })
  assert.deepEqual(presence.locking('doc').map(run => run.id), ['scoped'], 'written documents stay locked')
  // A reload while it works glows the changed paragraph from the before and after text.
  presence.reloaded('doc', body, body + '\n\nAdded by AI.')
  assert.equal(presence.glow('doc').blocks.get('Added by AI.'), 'write')
  presence.end('scoped')
  presence.end('inline')
  assert.deepEqual(presence.locking('doc'), [])
})

test('created and scoped file cards stay lit until the run ends', () => {
  editor.draft = { document: { id: 'sales', projectId: 'p', title: 'Sales', body, version: 1, direction: 'auto' } }
  presence.start('live', 'chat', 'codex', { projectId: 'p', documentId: 'sales' })
  presence.observe('live', { callId: 'c1', toolName: 'edzet_create_spreadsheet', arguments: args({ projectId: 'p', title: 'Debt sources' }), status: 'Running' })
  presence.observe('live', { callId: 'c1', toolName: 'edzet_create_spreadsheet', arguments: '', status: 'Done' })
  presence.follow({ runId: 'live', callId: 'c1', toolName: 'edzet_create_spreadsheet', status: 'Running', scope: { projectId: 'p' } }, 'p')
  presence.follow({ runId: 'live', callId: 'c1', toolName: 'edzet_create_spreadsheet', status: 'Done', scope: { projectId: 'p', documentId: 'debt' } }, 'p')
  assert.equal(presence.request?.documentId, 'debt', 'the app follows the created item')
  presence.settle(presence.request.key)
  assert.ok(presence.runs.live.written.includes('debt'), 'the created item is recorded as written')
  // Auto-followed, and still thinking between tool calls: locked and lit.
  assert.deepEqual(presence.locking('sales'), [], 'writing another file leaves the scoped file editable')
  assert.deepEqual(presence.locking('debt').map(run => run.id), ['live'])
  assert.deepEqual([...presence.workingFiles('p').keys()], ['sales', 'debt'])
  assert.equal(presence.workingFiles('p').get('debt').id, 'live')
  assert.equal(presence.workingFiles('p').has('other'), false, 'another file in the folder stays unlit')
  assert.equal(presence.workingFiles('q').size, 0, 'another folder is not lit')
  presence.end('live')
  assert.deepEqual(presence.locking('debt'), [])
  assert.equal(presence.workingFiles('p').size, 0)
})

test('file indicators follow live work across editor switches and overlapping runs', () => {
  presence.start('ws', 'chat', 'claude', { projectId: 'p', documentId: '' })
  assert.equal(presence.workingFiles('p').size, 0, 'a project turn has no file until it writes')
  presence.start('slip', 'inline', 'codex', { projectId: 'p', documentId: 'doc' })
  assert.deepEqual(presence.locking('doc'), [], 'inline runs never lock')
  presence.start('parallel', 'chat', 'claude', { projectId: 'p', documentId: 'doc' })
  editor.draft = { document: { id: 'other', projectId: 'p', title: 'Other', body, version: 1, direction: 'auto' } }
  assert.equal(presence.workingFiles('p').has('other'), false)
  assert.equal(presence.workingFiles('p').get('doc').harness, 'codex')
  presence.end('slip')
  assert.equal(presence.workingFiles('p').get('doc').harness, 'claude')
  presence.end('parallel')
  presence.end('ws')
  assert.equal(presence.workingFiles('p').size, 0)
})

test('rich document tools name their document, and layout writes name no block', () => {
  assert.equal(helpers.callMode('edzet_update_document_layout'), 'write')
  assert.equal(helpers.callMode('edzet_edit_document_blocks'), 'write')
  for (const name of ['edzet_get_document_blocks', 'edzet_get_document_report', 'edzet_get_document_syntax', 'edzet_list_fonts']) {
    assert.equal(helpers.callMode(name), 'read', name)
  }
  assert.deepEqual(helpers.callTarget('edzet_update_document_layout', args({ id: 'd1', version: 1, patch: { page: { size: 'A5' } } })),
    { mode: 'write', documents: [{ id: 'd1' }] })
  assert.deepEqual(helpers.callTarget('edzet_get_document_blocks', args({ id: 'd1', from: 4 })), { mode: 'read', blockIndex: 4, documents: [{ id: 'd1' }] })
  assert.deepEqual(helpers.callTarget('edzet_get_document_report', args({ id: 'd1' })), { mode: 'read', documents: [{ id: 'd1' }] })
  assert.deepEqual(helpers.callTarget('edzet_get_document_syntax', args({ topic: 'page' })), { mode: 'read', documents: [] })
  assert.deepEqual(helpers.callTarget('edzet_list_fonts', args({ script: 'thaana' })), { mode: 'read', documents: [] })
  assert.deepEqual(helpers.callTarget('edzet_batch', args({ commands: [
    { operation: 'update_document_layout', layoutPatch: { id: 'd3', version: 1, patch: {} } },
  ] })), { mode: 'write', documents: [{ id: 'd3' }] })
  assert.deepEqual(helpers.callTarget('edzet_edit_document_blocks', args({ id: 'd1', version: 2, operations: [
    { op: 'delete', ref: 'b3:9f3a01cc' }, { op: 'wrap', from: 'b5:0a1b2c3d', to: 'b7:4d5e6f70', container: 'columns' },
  ] })), { mode: 'write', documents: [{ id: 'd1' }], refs: [['b3:9f3a01cc', 'b3:9f3a01cc'], ['b5:0a1b2c3d', 'b7:4d5e6f70']] })
})

test('maps block refs to the paragraphs they cover', async () => {
  const { blockRef } = await server.ssrLoadModule('/src/lib/docmodel/parse.ts')
  const parts = ['# Title', 'ދިވެހި ބަސް', 'Third paragraph.', 'Last.']
  const text = parts.join('\n\n')
  const refs = parts.map((part, index) => blockRef(index + 1, part))
  assert.deepEqual(helpers.refBlocks(text, parts, [[refs[1], refs[1]]]), [parts[1]])
  assert.deepEqual(helpers.refBlocks(text, parts, [[refs[1], refs[2]]]), [parts[1], parts[2]])
  assert.deepEqual(helpers.refBlocks(text.replace(/\n/g, '\r\n'), parts, [[refs[3], refs[3]]]), [parts[3]])
  // An attribute line belongs to its block, however the page splits it.
  const styled = 'Intro.\n\n{align=center}\nCentred.'
  const ref = blockRef(2, '{align=center}\nCentred.')
  assert.deepEqual(helpers.refBlocks(styled, ['Intro.', '{align=center}\nCentred.'], [[ref, ref]]), ['{align=center}\nCentred.'])
  // A stale ref covers nothing, so the page glows instead.
  assert.deepEqual(helpers.refBlocks(text, parts, [['b2:00000000', 'b2:00000000']]), [])
  assert.deepEqual(helpers.refBlocks(text, parts, []), [])
})

test('block navigation distinguishes repeated text and includes nested blocks', async () => {
  const { blockRef } = await server.ssrLoadModule('/src/lib/docmodel/parse.ts')
  const body = 'Repeated.\n\nRepeated.'
  assert.equal(helpers.blockOffset(body, { refs: [[blockRef(2, 'Repeated.'), '']] }), 11)
  assert.equal(helpers.blockOffset(body, { index: 1 }), 11)
  const nested = '> Quoted paragraph.\n\nNext.'
  assert.equal(helpers.blockOffset(nested, { index: 2 }), nested.indexOf('Next.'))
})

test('chart calls follow the sheet and chart during dispatch without changing the chat target', () => {
  const scope = { projectId: 'p', documentId: 'note' }
  presence.start('charts', 'chat', 'codex', scope)
  for (const [name, fields] of Object.entries({
    run_analysis: { range: 'A1:O203' }, get_analysis: { range: 'B1:C6' }, list_charts: {}, get_chart: { chartId: 'sales' }, profile_range: { range: 'A1:O203' },
    preview_chart: { range: 'A1:O203', chartId: 'sales' },
    apply_chart_changes: { chartId: 'sales' }, export_chart: { chartId: 'sales' },
  })) {
    const event = { runId: 'charts', callId: name, toolName: 'edzet_' + name, scope,
      arguments: args({ id: 'book', sheet: 'ބަޖެޓް', ...fields }), status: 'Running' }
    presence.follow(event, 'p')
    assert.equal(presence.request.documentId, 'book')
    assert.deepEqual(presence.focus('book').item, { sheet: 'ބަޖެޓް', ...fields })
    assert.equal(presence.runs.charts.scope.documentId, 'note')
    assert.equal(helpers.callMode(event.toolName), name === 'apply_chart_changes' ? 'write' : 'read')
    presence.settle(name)
    presence.follow({ ...event, status: 'Done', scope: { projectId: 'p' } }, 'p')
  }
  assert.deepEqual(helpers.callTarget('edzet_apply_chart_changes', args({ id: 'book',
    changes: [{ chartId: 'sales', range: 'Data!B2:D9' }] })).item,
  { sheet: 'Data', chartId: 'sales', range: 'B2:D9' })
  assert.deepEqual(helpers.callTarget('edzet_apply_chart_changes', args({ id: 'book',
    changes: [{ chartId: 'monthly', range: "'Sales, Q2'!B2:B9, D2:E9" }] })).item,
  { sheet: 'Sales, Q2', chartId: 'monthly', range: 'B2:B9' })
  for (const [name, fields] of [['run_analysis', { spec: { range: 'A1:B7' } }], ['preview_chart', { analyses: [{ spec: { range: 'A1:B7' } }] }]]) {
    assert.deepEqual(helpers.callTarget('edzet_' + name, args({ id: 'book', sheet: 'Data', ...fields })).item,
      { sheet: 'Data', range: 'A1:B7' })
  }
  presence.end('charts')
})

test('chart follow targets the owner without highlighting a different sheet’s coordinates', () => {
  for (const [name, props] of [
    ['edzet_apply_chart_changes', { changes: [{ chartId: 'totals', sourceSheet: 'Data', range: 'B2:B9,D2:E9' }] }],
    ['edzet_preview_chart', { chartId: 'totals', sourceSheet: 'Data', range: 'B2:E9' }],
  ]) {
    assert.deepEqual(helpers.callTarget(name, args({ id: 'book', sheet: 'Dashboard', ...props })).item,
      { sheet: 'Dashboard', chartId: 'totals' })
  }
  assert.deepEqual(helpers.callTarget('edzet_preview_chart', args({ id: 'book', sheet: 'Dashboard', chartId: 'local',
    sourceSheet: 'dashboard', range: 'C2:C9,F2:G9' })).item, { sheet: 'Dashboard', chartId: 'local', range: 'C2:C9' })
})

test('design operations follow the file and layer from another view and ignore background work', () => {
  const scope = { projectId: 'project', documentId: '' }
  const call = (name, payload, status='Running', documentId='') =>
    presence.follow({ callId:'test-'+name, toolName:'edzet_'+name, scope:{...scope,documentId}, status, arguments:args(payload) },scope.projectId)
  call('get_canvas', {id:'board'})
  assert.equal(presence.request.documentId, 'board')
  call('get_design', {documentId:'art',layerId:'headline'})
  assert.equal(presence.request.documentId, 'art')
  assert.equal(presence.focus('art').item.layerId, 'headline')
  call('edit_design', {documentId:'art',operations:[{op:'add_layer',layer:{id:'photo'}}]})
  assert.equal(presence.focus('art').item.layerId,'photo')
  call('create_design', {layers:[{id:'first'}]})
  call('create_design', {layerId:'first'},'Done','new-art')
  assert.equal(presence.request.documentId,'new-art')
  assert.equal(presence.focus('new-art').item.layerId,'first')
  call('design_edit_image_layer', {documentId:'art',layerId:'photo'})
  assert.equal(presence.request.documentId,'art')
  assert.equal(presence.focus('art').item.layerId,'photo')
  assert.equal(helpers.callMode('edzet_resize_design'),'write')
  assert.equal(helpers.callTarget('edzet_preview_design',args({background:true,documentId:'hidden'})).documents.length,0)
  for (const name of ['get_canvas','get_design','edit_design','design_edit_image_layer']) call(name,{},'Done')
})

test('mask tools follow the image layer and respect background calls', () => {
  for (const [tool, mode] of [['detect_mask_targets', 'read'], ['mask_layer', 'write'], ['refine_mask_edge', 'write'], ['design_edit_image_layer', 'write']]) {
    const target = { documentId: 'art', layerId: 'photo' }
    assert.deepEqual(helpers.callTarget('edzet_' + tool, args(target)),
      { mode, documents: [{ id: 'art' }], kind: 'design', item: { layerId: 'photo' } })
    assert.deepEqual(helpers.callTarget('edzet_' + tool, args({ ...target, background: true })), { mode, documents: [] })
  }
})
