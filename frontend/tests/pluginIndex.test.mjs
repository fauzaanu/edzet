// The live vault change bus and the read-only vault index: which hooks fire
// for a workspace:changed event, what api.index, api.links, api.tags and
// api.tasks send to Go, and how search providers come and go.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { manifest, startHarness } from './pluginHarness.mjs'

const NEW_HOOKS = ['document:update', 'document:rename', 'document:move', 'document:metaChange', 'folder:change',
  'media:change', 'vault:change', 'mode:change']

let h
let tokenOf
before(async () => {
  h = await startHarness('plugin-index')
  for (const id of ['graph', 'writer', 'chrome']) {
    h.sources[id] = { 'index.js': 'export function activate(api) { globalThis.__' + id + ' = api }' }
  }
  tokenOf = id => [...h.backend.sessions].find(([, plugin]) => plugin === id)[0]
  // The index as Go would answer it.
  Object.assign(h.backend.handlers, {
    'pluginhostservice.QueryIndex': (_id, query) => query.ids?.length
      ? (query.ids[0] === 'd1' ? [{ id: 'd1', folderId: null, kind: 'note', title: 'ބަޖެޓް', version: 2, createdAt: 'c', updatedAt: 'u',
        meta: null, tags: null, links: null, headings: null, openTasks: 1, doneTasks: 0 }] : [])
      : [{ id: 'd2', folderId: 'f1', kind: 'note', title: 'Plan', version: 1, createdAt: 'c', updatedAt: 'u',
        meta: { kanban: { status: 'doing' } }, tags: ['work'], links: [{ target: 'ބަޖެޓް', line: 1, offset: 4, resolvedId: 'd1' }],
        headings: [], openTasks: 0, doneTasks: 0 }],
    'pluginhostservice.GetLinks': (_id, what) => ({
      outgoing: what === 'outgoing' ? [{ target: 'ބަޖެޓް', line: 1, offset: 4, resolvedId: 'd1' }] : [],
      backlinks: what === 'backlinks' ? [{ sourceId: 'd2', sourceTitle: 'Plan', link: { target: 'ބަޖެޓް', line: 1, offset: 4 } }] : [],
      unresolved: what === 'unresolved' ? [{ target: 'Later', sourceIds: null, count: 2 }] : [],
      graph: what === 'graph' ? { nodes: [{ id: 'd1', title: 'ބަޖެޓް', kind: 'note', folderId: null }], edges: null } : null,
    }),
    'pluginhostservice.GetTags': () => [{ tag: 'ދިވެހި', count: 3 }],
    'pluginhostservice.GetTasks': () => [{ documentId: 'd2', documentTitle: 'Plan', line: 3, offset: 20, checked: false, text: 'ask' }],
    'pluginhostservice.SearchDocuments': () => [{ id: 'd2', title: 'Plan' }],
    'workspaceservice.ListMedia': () => [{ path: 'assets/a.png', documentIds: [] }],
  })
})
after(() => h?.server.close())

const all = revision => [
  manifest('graph', { revision, permissions: ['workspace:read'] }),
  manifest('writer', { revision, permissions: ['editor:read', 'editor:write', 'storage'] }),
  manifest('chrome', { revision, permissions: ['ui:chrome', 'workspace:read', 'media:read'] }),
]
const hostCalls = () => h.backend.hostCalls.splice(0)

test('the new hooks are known, so registering one is not reported as a typo', async () => {
  const { KNOWN_HOOKS, setUnknownHookSink } = await h.load('/src/lib/plugins/hooks.ts')
  for (const name of NEW_HOOKS) assert.ok(KNOWN_HOOKS.has(name), name)
  await h.use(...all(1))
  const unknown = []
  setUnknownHookSink(info => unknown.push(info.hook))
  for (const name of NEW_HOOKS) globalThis.__writer.hooks.addAction(name, () => undefined)()
  globalThis.__writer.hooks.addAction('document:updated', () => undefined)()
  assert.deepEqual(unknown, ['document:updated'])
})

test('each typed change fires its hook with a plain payload, then vault:change with all of them', async () => {
  const { Hooks, dispatchVaultDeltas } = await h.load('/src/lib/plugins/hooks.ts')
  const hooks = new Hooks()
  const seen = []
  for (const name of NEW_HOOKS) hooks.addAction(name, payload => { seen.push([name, payload]) })
  const changes = [
    { kind: 'doc_create', id: 'new', newTitle: 'New' },
    { kind: 'doc_update', id: 'd1', oldTitle: 'A', newTitle: 'A', oldFolderId: 'f1', newFolderId: 'f1' },
    { kind: 'doc_rename', id: 'd1', oldTitle: 'A', newTitle: 'ބީ' },
    { kind: 'doc_move', id: 'd1', oldTitle: 'A', newTitle: 'A', newFolderId: 'f1' },
    { kind: 'doc_meta', id: 'd1', newTitle: 'A', namespaces: ['kanban'] },
    { kind: 'folder_change', id: 'f1', oldTitle: 'Old', newTitle: 'New' },
    { kind: 'folder_change', id: 'f2', newTitle: 'Fresh' },
    { kind: 'folder_change', id: 'f3', oldTitle: 'Gone' },
    { kind: 'media_change', id: 'assets/a.png' },
    { kind: 'doc_delete', id: 'd9', oldTitle: 'Bye' },
    { kind: 'future_kind', id: 'x' },
  ]
  await Promise.all(dispatchVaultDeltas(hooks, { operation: 'batch', changes }))
  assert.deepEqual(seen.slice(0, -1), [
    ['document:update', { id: 'd1', title: 'A', folderId: 'f1' }],
    ['document:rename', { id: 'd1', oldTitle: 'A', newTitle: 'ބީ', oldFolderId: null, newFolderId: null }],
    ['document:move', { id: 'd1', oldTitle: 'A', newTitle: 'A', oldFolderId: null, newFolderId: 'f1' }],
    ['document:metaChange', { id: 'd1', title: 'A', folderId: null, namespaces: ['kanban'] }],
    ['folder:change', { id: 'f1', oldName: 'Old', newName: 'New', change: 'rename' }],
    ['folder:change', { id: 'f2', oldName: '', newName: 'Fresh', change: 'create' }],
    ['folder:change', { id: 'f3', oldName: 'Gone', newName: '', change: 'delete' }],
    ['media:change', { path: 'assets/a.png' }],
  ])
  const [name, payload] = seen.at(-1)
  assert.equal(name, 'vault:change')
  assert.equal(payload.operation, 'batch')
  assert.deepEqual(payload.changes.map(change => change.kind), changes.map(change => change.kind))
  assert.notEqual(payload.changes[0], changes[0], 'plugins get copies, not the event itself')

  // An event without typed changes fires nothing, and nothing is built for hooks no one listens to.
  seen.length = 0
  assert.deepEqual(dispatchVaultDeltas(hooks, { operation: 'update_settings' }), [])
  assert.deepEqual(dispatchVaultDeltas(hooks, { operation: 'x', changes: null }), [])
  assert.deepEqual(dispatchVaultDeltas(new Hooks(), { operation: 'x', changes }), [])
  assert.deepEqual(seen, [])
})

test('document:update reaches a plugin for a closed document edited through MCP or on disk', async () => {
  await h.use(...all(2))
  const { studio } = await h.load('/src/lib/stores/workspace.svelte.ts')
  // The sidebar refresh is not under test: every list it asks for is empty.
  const folder = { path: '/vault', name: 'vault', workspace: { id: 'p', name: 'vault' } }
  const lists = ['workspaceservice.ListRecentFolders', 'workspaceservice.ListFolderCards', 'workspaceservice.ListFolders',
    'writingservice.ListProjectDocuments', 'writingservice.ListDocuments', 'libraryservice.ListTemplates',
    'workspaceservice.ListSettings', 'workspaceservice.GetSettings']
  for (const name of lists) h.backend.handlers[name] ??= () => []
  h.backend.handlers['workspaceservice.GetOpenFolder'] ??= () => folder
  const quiet = () => undefined
  process.on('unhandledRejection', quiet)
  const disconnect = studio.connect()
  await h.flush()
  assert.ok(!h.editor.draft, 'no document is open')

  const seen = []
  const writer = globalThis.__writer
  for (const name of NEW_HOOKS) writer.hooks.addAction(name, payload => { seen.push([name, payload]) })
  const emit = h.backend.listeners.get('workspace:changed')
  assert.equal(typeof emit, 'function', 'the workspace store listens for workspace:changed')

  // An MCP write to a document that is neither open nor known to the sidebar yet.
  emit({ data: { operation: 'update_document', projectIds: ['p'], documentIds: ['closed'], entityIds: ['closed'], versions: { closed: 7 },
    changes: [{ kind: 'doc_update', id: 'closed', oldTitle: 'ރިޕޯޓް', newTitle: 'ރިޕޯޓް' }] } })
  // The background disk scan found an external edit and a metadata change.
  emit({ data: { operation: 'refresh_vault', projectIds: ['p'], documentIds: ['disk'], entityIds: ['disk'], versions: {},
    changes: [{ kind: 'doc_update', id: 'disk', newTitle: 'Disk', newFolderId: 'f1' },
      { kind: 'doc_meta', id: 'disk', newTitle: 'Disk', newFolderId: 'f1', namespaces: ['kanban'] }] } })
  await h.flush()
  assert.deepEqual(seen.filter(([name]) => name === 'document:update').map(([, payload]) => payload), [
    { id: 'closed', title: 'ރިޕޯޓް', folderId: null }, { id: 'disk', title: 'Disk', folderId: 'f1' }])
  assert.deepEqual(seen.filter(([name]) => name === 'document:metaChange').map(([, payload]) => payload.namespaces), [['kanban']])
  assert.deepEqual(seen.filter(([name]) => name === 'vault:change').map(([, payload]) => payload.operation),
    ['update_document', 'refresh_vault'])

  // Every other typed change arrives the same way.
  seen.length = 0
  emit({ data: { operation: 'batch', projectIds: ['p'], documentIds: [], entityIds: [], versions: {}, changes: [
    { kind: 'doc_rename', id: 'closed', oldTitle: 'a', newTitle: 'b' }, { kind: 'doc_move', id: 'closed', newFolderId: 'f1' },
    { kind: 'folder_change', id: 'f1', newTitle: 'Drafts' }, { kind: 'media_change', id: 'assets/a.png' }] } })
  await h.flush()
  assert.deepEqual(seen.map(([name]) => name), ['document:rename', 'document:move', 'folder:change', 'media:change', 'vault:change'])

  // mode:change fires on a real switch only.
  seen.length = 0
  const { workspaceMode } = await h.load('/src/lib/stores/mode.svelte.ts')
  workspaceMode.set('documents')
  workspaceMode.set('spreadsheets')
  workspaceMode.set('spreadsheets')
  workspaceMode.set('nonsense')
  await h.flush()
  assert.deepEqual(seen, [['mode:change', { mode: 'spreadsheets', previous: 'documents' }]])
  workspaceMode.set('documents')

  // A disabled plugin hears nothing more.
  await h.use(...all(2).map(plugin => plugin.id === 'writer' ? { ...plugin, enabled: false } : plugin))
  seen.length = 0
  emit({ data: { operation: 'update_document', projectIds: ['p'], documentIds: ['closed'], entityIds: [], versions: {},
    changes: [{ kind: 'doc_update', id: 'closed' }] } })
  await h.flush()
  assert.deepEqual(seen, [])
  assert.equal(h.hooks.countForPlugin('writer'), 0)
  disconnect()
  await h.flush()
  process.off('unhandledRejection', quiet)
})

test('the index, links, tags and tasks need workspace:read and reach Go under the session', async () => {
  const { METHOD_PERMISSIONS } = await h.load('/src/lib/plugins/permissions.ts')
  const reads = ['index.query', 'index.getDocument', 'index.listFolders', 'links.getOutgoing', 'links.getBacklinks',
    'links.getUnresolved', 'links.getGraph', 'tags.list', 'tags.documentsByTag', 'tasks.list']
  for (const method of reads) assert.equal(METHOD_PERMISSIONS[method], 'workspace:read', method)
  assert.equal(METHOD_PERMISSIONS['index.listMedia'], 'media:read')
  assert.equal(METHOD_PERMISSIONS['search.registerProvider'], 'ui:chrome')

  await h.use(...all(3))
  const graph = globalThis.__graph
  const writer = globalThis.__writer
  hostCalls()

  // Without the permission nothing leaves the webview.
  for (const method of reads) {
    const [namespace, name] = method.split('.')
    await assert.rejects(async () => writer[namespace][name]('d1'), /needs the "workspace:read" permission/, method)
  }
  await assert.rejects(async () => graph.index.listMedia(), /needs the "media:read" permission/)
  assert.throws(() => graph.search.registerProvider({ id: 'x', label: 'X', query: () => [] }), /needs the "ui:chrome" permission/)
  assert.deepEqual(hostCalls(), [])

  const token = tokenOf('graph')
  const docs = await graph.index.query({ kind: 'note', folderId: null, tag: 'work', meta: { 'kanban.status': ['todo', 'doing'] },
    hasTask: 'open', sortBy: 'title', limit: 5.9 })
  assert.equal(docs[0].links[0].resolvedId, 'd1')
  assert.deepEqual(hostCalls(), [['pluginhostservice.QueryIndex', token, { ids: [], kinds: ['note'], folderId: null, root: true,
    tag: 'work', meta: { 'kanban.status': ['todo', 'doing'] }, hasTask: 'open', sortBy: 'title', limit: 5 }]])

  await graph.index.query({ kind: ['note', 'article'], folderId: 'f1' })
  const [[, , folderQuery]] = hostCalls()
  assert.deepEqual([folderQuery.kinds, folderQuery.folderId, folderQuery.root], [['note', 'article'], 'f1', false])
  await graph.index.query()
  assert.deepEqual(hostCalls()[0][2], { ids: [], kinds: [], folderId: null, root: false, tag: '', meta: {}, hasTask: '', sortBy: '', limit: 0 })

  // Missing lists come back as arrays, and an unknown document as null.
  assert.deepEqual(await graph.index.getDocument('d1'), { id: 'd1', folderId: null, kind: 'note', title: 'ބަޖެޓް', version: 2,
    createdAt: 'c', updatedAt: 'u', meta: {}, tags: [], links: [], headings: [], openTasks: 1, doneTasks: 0 })
  assert.equal(await graph.index.getDocument('nope'), null)
  assert.deepEqual(hostCalls().map(call => call[2].ids), [['d1'], ['nope']])

  assert.equal((await graph.links.getOutgoing('d2'))[0].resolvedId, 'd1')
  assert.equal((await graph.links.getBacklinks('d1'))[0].sourceId, 'd2')
  assert.deepEqual(await graph.links.getUnresolved(), [{ target: 'Later', sourceIds: [], count: 2 }])
  assert.deepEqual(await graph.links.getGraph(), { nodes: [{ id: 'd1', title: 'ބަޖެޓް', kind: 'note', folderId: null }], edges: [] })
  assert.deepEqual(hostCalls(), [['pluginhostservice.GetLinks', token, 'outgoing', 'd2'], ['pluginhostservice.GetLinks', token, 'backlinks', 'd1'],
    ['pluginhostservice.GetLinks', token, 'unresolved', ''], ['pluginhostservice.GetLinks', token, 'graph', '']])

  assert.deepEqual(await graph.tags.list(), [{ tag: 'ދިވެހި', count: 3 }])
  await graph.tags.documentsByTag('#ދިވެހި')
  await assert.rejects(async () => graph.tags.documentsByTag(''), /A tag/)
  const tagCalls = hostCalls()
  assert.deepEqual(tagCalls.map(call => call[0]), ['pluginhostservice.GetTags', 'pluginhostservice.QueryIndex'])
  assert.equal(tagCalls[1][2].tag, '#ދިވެހި')

  assert.deepEqual(await graph.tasks.list({ documentId: 'd2', completed: false }),
    [{ documentId: 'd2', documentTitle: 'Plan', folderId: null, line: 3, offset: 20, checked: false, text: 'ask' }])
  await graph.tasks.list({ folderId: null })
  await graph.tasks.list()
  assert.deepEqual(hostCalls().map(call => call[2]), [
    { documentId: 'd2', folderId: null, root: false, completed: false },
    { documentId: '', folderId: null, root: true, completed: null },
    { documentId: '', folderId: null, root: false, completed: null }])

  // Search takes the same kind and metadata filters.
  await graph.workspace.searchDocuments('ask', { kind: 'note', meta: { 'kanban.status': 'doing' }, limit: 5 })
  await graph.workspace.searchDocuments('ask')
  assert.deepEqual(hostCalls(), [
    ['pluginhostservice.SearchDocuments', token, 'ask', { folderId: null, kinds: ['note'], meta: { 'kanban.status': 'doing' }, limit: 5 }],
    ['pluginhostservice.SearchDocuments', token, 'ask', { folderId: null, kinds: [], meta: {}, limit: 50 }]])

  // index.listMedia is the media list, under media:read.
  assert.deepEqual(await globalThis.__chrome.index.listMedia(), [{ path: 'assets/a.png', documentIds: [] }])
})

test('search providers feed the command palette and leave with their plugin', async () => {
  await h.use(...all(4))
  const chrome = globalThis.__chrome
  const picked = []
  const asked = []
  const dispose = chrome.search.registerProvider({ id: 'docs', label: 'Vault', query: async (text, opts) => {
    asked.push([text, opts.limit, opts.signal instanceof AbortSignal])
    return [
      { id: 'a', title: 'ބަޖެޓް', subtitle: 'Budget', documentId: 'd1' },
      { id: 'a', title: 'Same id again' },
      { title: '   ' }, null, { title: 7 },
      { title: 'Run me', onSelect: () => { picked.push('ran') } },
      ...Array.from({ length: 20 }, (_, index) => ({ id: 'more' + index, title: 'More ' + index })),
    ]
  } })
  chrome.search.registerProvider({ id: 'broken', label: 'Broken', query: () => { throw new Error('provider failed') } })
  chrome.search.registerProvider({ id: 'shape', label: 'Shape', query: () => 'not a list' })
  assert.throws(() => chrome.search.registerProvider({ id: 'docs', label: 'Again', query: () => [] }), /already registered/)
  assert.throws(() => chrome.search.registerProvider({ id: 'none', label: 'None' }), /query function/)
  assert.throws(() => chrome.search.registerProvider({ id: '', label: 'None', query: () => [] }), /search provider id/)
  assert.deepEqual(h.plugins.searchProviders.map(entry => entry.key), ['chrome:search:docs', 'chrome:search:broken', 'chrome:search:shape'])
  assert.equal(h.plugins.inspect('chrome').searchProviders.length, 3)

  const failures = []
  const error = console.error
  console.error = (...args) => { failures.push(args.join(' ')) }
  let results, wide
  try {
    results = await h.plugins.searchWithProviders('ބަ', { limit: 4, signal: new AbortController().signal })
    wide = await h.plugins.searchWithProviders('x', { limit: 50, signal: new AbortController().signal })
  } finally {
    console.error = error
  }
  // One faulty provider is reported and the others still answer, within the limit.
  assert.deepEqual(asked, [['ބަ', 4, true], ['x', 50, true]])
  assert.deepEqual(results.map(result => [result.key, result.title, result.subtitle, result.label, result.documentId]), [
    ['chrome:search:docs:a', 'ބަޖެޓް', 'Budget', 'Vault', 'd1']])
  assert.ok(failures.some(line => line.includes('search provider broken failed')), failures.join('\n'))

  const run = wide.find(result => result.title === 'Run me')
  assert.equal(wide.filter(result => result.key === 'chrome:search:docs:a').length, 1)
  assert.equal(h.plugins.pickSearchResult(run), true)
  await h.flush()
  assert.deepEqual(picked, ['ran'])
  assert.equal(h.plugins.pickSearchResult({ ...run, onSelect: undefined, documentId: '' }), false)

  // An aborted query yields nothing, even when the provider answers.
  const controller = new AbortController()
  const pending = h.plugins.searchWithProviders('y', { signal: controller.signal })
  controller.abort()
  assert.deepEqual(await pending, [])

  // A disposer removes one provider; disabling the plugin removes the rest.
  dispose()
  assert.deepEqual(h.plugins.searchProviders.map(entry => entry.id), ['broken', 'shape'])
  await h.use(...all(4).map(plugin => plugin.id === 'chrome' ? { ...plugin, enabled: false } : plugin))
  assert.deepEqual(h.plugins.searchProviders, [])
  assert.deepEqual(await h.plugins.searchWithProviders('z', { signal: new AbortController().signal }), [])
  assert.equal(h.plugins.pickSearchResult(run), false, 'a match of an unloaded plugin does nothing')
})
