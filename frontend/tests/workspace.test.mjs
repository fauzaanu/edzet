// Headless checks for how the workspace store reacts to workspace:changed:
// bursts merge into one refresh, a refresh reloads only what an operation can
// have touched, and switching documents reloads nothing. The store runs
// against a fake backend that counts every call.
// Run with: npm test
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { after, before, beforeEach, mock, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
import {
  batchScope, createChangeBatcher, fullScope, isFullScope, mergeChanges, mergeVersions, operationScope, replaceFolderDocuments, unionScope,
} from '../src/lib/stores/changeBatch.ts'

const root = fileURLToPath(new URL('..', import.meta.url))
const read = path => readFileSync(new URL(path, import.meta.url), 'utf8')

// ---- pure helpers ----

test('a burst of events merges ids, operations and the highest versions', () => {
  let batch = mergeChanges(null, { operation: 'update_document', projectIds: ['p'], documentIds: ['a'], entityIds: ['a'], versions: { a: 3 } }, 10)
  assert.equal(batch.operation, 'update_document')
  batch = mergeChanges(batch, { operation: 'update_document', projectIds: ['p'], documentIds: ['a', 'b'], entityIds: ['a', 'b'], versions: { a: 2, b: 7 } }, 25)
  batch = mergeChanges(batch, { operation: 'create_snapshot', projectIds: null, documentIds: ['b'], entityIds: ['r1'], versions: null }, 20)
  assert.deepEqual(batch, {
    operation: 'batch', operations: ['update_document', 'create_snapshot'], projectIds: ['p'], documentIds: ['a', 'b'],
    entityIds: ['a', 'b', 'r1'], versions: { a: 3, b: 7 }, receivedAt: 25,
  })
})

test('events inside one window flush once, and the next event opens a new window', () => {
  const flushed = []
  const scheduled = []
  let now = 0
  const batcher = createChangeBatcher(batch => flushed.push(batch), 60, {
    set: (run, delay) => { scheduled.push({ run, delay }); return scheduled.length },
    clear: timer => { scheduled[timer - 1].cleared = true },
    now: () => now,
  })
  for (const id of ['a', 'b', 'c']) {
    now += 5
    batcher.push({ operation: 'update_document', documentIds: [id], entityIds: [id], versions: { [id]: 1 } })
  }
  assert.equal(scheduled.length, 1, 'one timer for the whole burst')
  assert.equal(scheduled[0].delay, 60)
  assert.equal(flushed.length, 0)
  scheduled[0].run()
  assert.equal(flushed.length, 1)
  assert.deepEqual(flushed[0].documentIds, ['a', 'b', 'c'])
  assert.equal(flushed[0].receivedAt, 15)
  batcher.push({ operation: 'create_folder', entityIds: ['f'] })
  assert.equal(scheduled.length, 2)
  batcher.cancel()
  assert.equal(scheduled[1].cleared, true)
  scheduled[1].run()
  assert.equal(flushed.length, 1, 'a cancelled window flushes nothing')
})

test('an operation reloads only what it can have touched', () => {
  for (const operation of ['update_document', 'create_snapshot', 'restore_revision', 'apply_inline_action', 'apply_template']) {
    assert.deepEqual(operationScope(operation, true), { shell: false, tree: 'documents', library: false }, operation)
  }
  for (const operation of ['create_template', 'update_template', 'delete_template', 'create_style', 'update_style']) {
    assert.deepEqual(operationScope(operation, false), { shell: false, tree: 'none', library: true }, operation)
  }
  assert.deepEqual(operationScope('delete_style', true), { shell: false, tree: 'documents', library: true })
  assert.deepEqual(operationScope('import_media', false), { shell: false, tree: 'none', library: false })
  for (const operation of ['create_document', 'delete_document', 'move_document', 'duplicate_document', 'reorder_documents',
    'create_folder', 'update_folder', 'move_folder', 'delete_folder', 'open_folder', 'refresh_vault', 'import_document', 'batch',
    'remove_folder_card', 'update_project', 'update_settings', 'an_operation_added_later']) {
    assert.ok(isFullScope(operationScope(operation, true)), operation + ' reloads everything')
  }
  assert.deepEqual(batchScope({ operations: ['update_document', 'update_style'], documentIds: ['a'] }), { shell: false, tree: 'documents', library: true })
  assert.ok(isFullScope(batchScope({ operations: ['update_document', 'create_document'], documentIds: ['a'] })))
  assert.deepEqual(unionScope({ shell: false, tree: 'documents', library: false }, { shell: true, tree: 'none', library: false }),
    { shell: true, tree: 'documents', library: false })
  assert.ok(isFullScope(fullScope))
})

test('reloaded folder lists replace their part of the tree in sidebar order', () => {
  const doc = (id, folderId = null) => ({ id, folderId })
  const documents = [doc('r1'), doc('r2'), doc('a1', 'A'), doc('a2', 'A'), doc('b1', 'B')]
  const next = replaceFolderDocuments(documents, ['A', 'B'], new Map([['A', [doc('a2', 'A'), doc('a3', 'A')]]]))
  assert.deepEqual(next.map(item => item.id), ['r1', 'r2', 'a2', 'a3', 'b1'])
  const root = replaceFolderDocuments(documents, ['B', 'A'], new Map([[null, [doc('r9')]]]))
  assert.deepEqual(root.map(item => item.id), ['r9', 'b1', 'a1', 'a2'])
})

test('merged version maps keep the highest version of each entity', () => {
  assert.deepEqual(mergeVersions({ a: 6, b: 1 }, undefined, { a: 4, b: 2, c: undefined }, null), { a: 6, b: 2 })
})

// ---- the store against a fake backend ----

const backend = { calls: [], documents: [], folders: [], listeners: [] }
const reply = {
  GetOpenFolder: () => ({ path: '/vault', name: 'vault', workspace: { id: 'p', name: 'vault', version: 1 } }),
  ListRecentFolders: () => ['/vault'],
  ListFolderCards: () => [{ path: '/vault', name: 'vault', active: true, documents: backend.documents.length, missing: false }],
  ListFolders: () => backend.folders,
  ListImportSources: () => backend.sources ?? [],
  ImportProjectFile: (project, key) => {
    assert.equal(project, 'p')
    assert.equal(key, 'revision1')
    backend.documents.push(document('imported', null))
    return 'imported'
  },
  GetSettings: () => [],
  ListDocuments: (_project, folder) => backend.documents.filter(item => (item.folderId ?? null) === folder),
  ListProjectDocuments: () => backend.documents,
  GetDocument: id => structuredClone(backend.documents.find(item => item.id === id)),
  UpdateDocument: doc => {
    const saved = { ...doc, version: doc.version + 1 }
    backend.documents = backend.documents.map(item => item.id === saved.id ? saved : item)
    return structuredClone(saved)
  },
  ListRevisionSummaries: () => [],
  ListTemplates: () => [],
}
// A held call answers only once released, so a test can overlap refreshes.
const held = new Map()
const hold = name => {
  let release
  held.set(name, new Promise(resolve => { release = resolve }))
  return () => { held.delete(name); release() }
}
globalThis.__edzetCall = async (_service, name, ...args) => {
  backend.calls.push(name ?? 'unknown')
  await held.get(name)
  return name && reply[name] ? reply[name](...args) : []
}
const remoteListeners = new Map()
globalThis.__edzetListen = (name, listener) => {
  if (name === 'workspace:changed') {
    backend.listeners.push(listener)
    return () => {
      const idx = backend.listeners.indexOf(listener)
      if (idx >= 0) backend.listeners.splice(idx, 1)
    }
  }
  remoteListeners.set(name, listener)
  return () => remoteListeners.delete(name)
}
globalThis.__edzetEmit = async (name, data) => remoteListeners.get(name)?.({ data })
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
      export const Call = { ByName: (...args) => globalThis.__edzetCall(...args), RuntimeError }
      export class CancellablePromise extends Promise { cancel() {} }
      export const Browser = { OpenURL: async () => undefined }
      export const Clipboard = { SetText: async () => true, Text: async () => '' }
      export const Events = { On: globalThis.__edzetListen, Once: globalThis.__edzetListen, Off: () => undefined, Emit: globalThis.__edzetEmit }
      export const isDesktopRuntime = () => false`
  },
}

const document = (id, folderId, version = 1, title = id) => ({
  id, version, title, body: 'Body of ' + id, folderId, projectId: 'p', kind: 'note', styleId: null, direction: 'auto',
  position: 0, createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z', deletedAt: null,
})
const emit = change => { for (const listener of backend.listeners) listener({ data: { projectIds: ['p'], documentIds: [], entityIds: [], versions: {}, ...change } }) }
let mockTimersActive = false
const settle = async (ms = 150) => {
  if (mockTimersActive) {
    mock.timers.tick(ms)
    for (let i = 0; i < 12; i++) await Promise.resolve()
    return
  }
  await new Promise(resolve => setTimeout(resolve, ms))
}
const count = name => backend.calls.filter(call => call === name).length

let server, studio, editor, workspaceMode
before(async () => {
  server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-workspace', import.meta.url)),
    root, configFile: false, appType: 'custom', logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin],
    optimizeDeps: { noDiscovery: true },
  })
  studio = (await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts')).studio
  editor = (await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')).editor
  workspaceMode = (await server.ssrLoadModule('/src/lib/stores/mode.svelte.ts')).workspaceMode
  backend.folders = ['A', 'B', 'C'].map((id, position) => ({ id, name: id, projectId: 'p', parentId: null, position, version: 1 }))
  backend.documents = [document('r1', null), document('a1', 'A'), document('a2', 'A'), document('b1', 'B'), document('c1', 'C')]
  mock.timers.enable({ apis: ['setTimeout', 'Date'] })
  mockTimersActive = true
  studio.connect()
  await settle()
})
after(async () => {
  if (mockTimersActive) {
    mock.timers.reset()
    mockTimersActive = false
  }
  await server?.close()
})
beforeEach(() => { backend.calls.length = 0 })

test('the tree loads in two calls however many folders the vault has', async () => {
  await studio.refresh()
  assert.equal(count('ListFolders'), 1)
  assert.equal(count('ListProjectDocuments'), 1)
  assert.equal(count('ListDocuments'), 0, 'no call per folder')
  assert.deepEqual(studio.documents.map(item => item.id), ['r1', 'a1', 'a2', 'b1', 'c1'])
  assert.equal(studio.folders.length, 3)
})

test('sidebar imports hide only the imported revision while its Edzet copy exists', async () => {
  backend.sources = [{ key: 'revision1', name: 'notes.docx', folder: '', folderId: '' }]
  try {
    await studio.refresh()
    assert.equal(studio.importSources.length, 1)
    assert.equal(await studio.importProjectFile(studio.importSources[0]), 'imported')
    assert.equal(count('ImportProjectFile'), 1)
    assert.equal(studio.importNoticeId, 'imported')
    assert.deepEqual(studio.importSources, [])
    await studio.refresh()
    assert.deepEqual(studio.importSources, [])
    backend.documents = backend.documents.filter(doc => doc.id !== 'imported')
    await studio.refresh()
    assert.equal(studio.importSources.length, 1)
  } finally {
    backend.sources = []
    await studio.refresh()
  }
})

test('switching documents reloads nothing but the document itself', async () => {
  await studio.selectDocument('a1')
  assert.deepEqual(backend.calls, ['GetDocument'])
  assert.equal(editor.draft.document.id, 'a1')
  await studio.selectDocument('b1')
  await settle()
  assert.deepEqual(backend.calls, ['GetDocument', 'GetDocument'])
  for (const never of ['ListTemplates', 'ListRecentFolders', 'ListFolderCards', 'ListFolders', 'ListProjectDocuments']) {
    assert.equal(count(never), 0, never)
  }
  await studio.selectDocument('a1')
})

test('a burst of document updates becomes one refresh of one folder list', async () => {
  backend.documents = backend.documents.map(item => item.id === 'a2' ? document('a2', 'A', 4, 'Renamed outside') : item)
  for (let version = 2; version <= 4; version++) {
    emit({ operation: 'update_document', documentIds: ['a2'], entityIds: ['a2'], versions: { a2: version } })
  }
  await settle()
  assert.deepEqual(backend.calls, ['ListDocuments'], 'one call for the folder that holds the document')
  assert.equal(studio.documents.find(item => item.id === 'a2').title, 'Renamed outside')
  assert.deepEqual(studio.documents.map(item => item.id), ['r1', 'a1', 'a2', 'b1', 'c1'])
})

test('a change to the open document still reconciles it, and flags a conflict over unsaved edits', async () => {
  // Another writer saves the open document: the editor takes the new text.
  backend.documents = backend.documents.map(item => item.id === 'a1' ? { ...document('a1', 'A', 5), body: 'ދިވެހި remote text' } : item)
  emit({ operation: 'update_document', documentIds: ['a1'], entityIds: ['a1'], versions: { a1: 5 } })
  await settle()
  assert.equal(editor.draft.document.body, 'ދިވެހި remote text')
  assert.equal(editor.conflict, false)
  assert.equal(count('ListDocuments'), 1)
  assert.equal(count('GetDocument'), 1)
  // With unsaved local edits the remote change is a conflict, never an overwrite.
  editor.inlinePaused = true
  editor.editDocument({ body: 'local unsaved edit' })
  backend.documents = backend.documents.map(item => item.id === 'a1' ? { ...document('a1', 'A', 6), body: 'second remote text' } : item)
  emit({ operation: 'update_document', documentIds: ['a1'], entityIds: ['a1'], versions: { a1: 6 } })
  await settle()
  assert.equal(editor.conflict, true)
  assert.equal(editor.draft.document.body, 'local unsaved edit')
  editor.inlinePaused = false
  editor.resolve(await editor.review(), false)
  assert.equal(editor.conflict, false)
})

test('library and media changes leave the tree and the shell alone', async () => {
  emit({ operation: 'update_style', entityIds: ['s1'] })
  await settle()
  assert.deepEqual([...backend.calls].sort(), ['ListTemplates'])
  backend.calls.length = 0
  emit({ operation: 'import_media' })
  await settle()
  assert.deepEqual(backend.calls, [])
})

test('a structural change reloads everything once', async () => {
  backend.documents = [...backend.documents, document('b2', 'B')]
  emit({ operation: 'create_document', documentIds: ['b2'], entityIds: ['b2'], versions: { b2: 1 } })
  emit({ operation: 'update_document', documentIds: ['b2'], entityIds: ['b2'], versions: { b2: 2 } })
  await settle()
  for (const once of ['GetOpenFolder', 'ListRecentFolders', 'ListFolderCards', 'ListFolders', 'ListProjectDocuments', 'ListTemplates']) {
    assert.equal(count(once), 1, once)
  }
  assert.deepEqual(studio.documents.map(item => item.id).sort(), ['a1', 'a2', 'b1', 'b2', 'c1', 'r1'])
  // A document the sidebar does not know yet reloads the whole tree.
  backend.calls.length = 0
  backend.documents = [...backend.documents, document('c2', 'C')]
  emit({ operation: 'update_document', documentIds: ['c2'], entityIds: ['c2'], versions: { c2: 1 } })
  await settle()
  assert.equal(count('ListProjectDocuments'), 1)
  assert.ok(studio.documents.some(item => item.id === 'c2'))
})

test('a mutation followed by its own refresh does not reload twice', async () => {
  // The event arrives first, as it does when a call returns, then the caller refreshes.
  emit({ operation: 'create_folder', entityIds: ['D'] })
  await studio.refresh()
  await settle()
  for (const once of ['GetOpenFolder', 'ListFolders', 'ListProjectDocuments', 'ListTemplates']) {
    assert.equal(count(once), 1, once)
  }
  // An event that arrives after the refresh started may announce something newer.
  backend.calls.length = 0
  const refreshing = studio.refresh()
  await settle(5)
  emit({ operation: 'create_folder', entityIds: ['E'] })
  await refreshing
  await settle()
  assert.equal(count('ListProjectDocuments'), 2)
})

const remoteSave = (id, version, body) => {
  backend.documents = backend.documents.map(item => item.id === id ? { ...item, version, body } : item)
}

test('the open document reloads without waiting for the sidebar lists', async () => {
  await studio.selectDocument('a1')
  const version = editor.draft.document.version + 1
  remoteSave('a1', version, 'before the lists')
  const release = hold('ListDocuments')
  emit({ operation: 'update_document', documentIds: ['a1'], entityIds: ['a1'], versions: { a1: version } })
  await settle()
  assert.equal(editor.draft.document.body, 'before the lists')
  release()
  await settle()
})

test('a superseded refresh hands its documents and versions to the one replacing it', async () => {
  await studio.selectDocument('a1')
  await editor.listRevisions()
  backend.calls.length = 0
  const version = editor.draft.document.version + 1
  remoteSave('a1', version, 'superseded but kept')
  const release = hold('ListDocuments')
  const first = studio.refresh({ documentIds: ['a1'], versions: { a1: version } }, operationScope('update_document', true))
  const second = studio.refresh({ documentIds: [], versions: {} }, operationScope('import_media', false))
  release()
  assert.equal(await first, false)
  assert.equal(await second, true)
  assert.equal(editor.draft.document.body, 'superseded but kept')
  assert.equal(count('ListDocuments'), 2, 'the replacement reloads the same folder')
  assert.equal(count('ListRevisionSummaries'), 1)
})

test('events covered by a full refresh still reload a newer open document', async () => {
  await studio.selectDocument('a1')
  backend.calls.length = 0
  // The full refresh is still reading when the save lands and its event flushes.
  const release = hold('ListProjectDocuments')
  emit({ operation: 'update_document', documentIds: ['a1'], entityIds: ['a1'], versions: {} })
  const refreshing = studio.refresh()
  const version = editor.draft.document.version + 1
  remoteSave('a1', version, 'newer than the refresh')
  emit({ operation: 'update_document', documentIds: ['a1'], entityIds: ['a1'], versions: { a1: version } })
  await settle()
  assert.equal(editor.draft.document.body, 'newer than the refresh')
  release()
  await refreshing
  await settle()
})

test('a refresh records its start before it reads anything', () => {
  const store = read('../src/lib/stores/workspace.svelte.ts')
  const refresh = store.slice(store.indexOf('\n  refresh('), store.indexOf('private async load('))
  assert.ok(refresh.indexOf('performance.now()') < refresh.indexOf('this.load('))
})

test('media changes bump the media revision, other changes do not', async () => {
  const start = studio.mediaRevision
  emit({ operation: 'import_media' })
  await settle()
  assert.equal(studio.mediaRevision, start + 1)
  emit({ operation: 'delete_media' })
  await settle()
  assert.equal(studio.mediaRevision, start + 2)
  emit({ operation: 'update_style', entityIds: ['s1'] })
  await settle()
  assert.equal(studio.mediaRevision, start + 2)
  studio.bumpMediaRevision()
  assert.equal(studio.mediaRevision, start + 3)
})

test('the callers that mutate still refresh, and selectDocument no longer does', () => {
  const store = read('../src/lib/stores/workspace.svelte.ts')
  const select = store.slice(store.indexOf('async selectDocument'))
  assert.ok(!/this\.refresh\(/.test(select.slice(0, select.indexOf('\n  }\n'))), 'selectDocument must not reload the workspace')
  assert.match(store, /createChangeBatcher\(/)
  assert.ok(!/onWorkspaceChanged\(change => \{\s*void this\.refresh/.test(store), 'events are batched, not refreshed one by one')
  const api = read('../src/lib/api/workspace.ts')
  assert.ok(!/folders \?\? \[\]\)\.map\(folder => writing\.ListDocuments/.test(api), 'no ListDocuments call per folder')
})

test('selecting the already-loaded DOC, PPT, or SHEET after switching to Browser mode always exits Browser mode', async () => {
  const prevDocs = [...backend.documents]
  const unregister = workspaceMode.registerTab({
    id: 'plugin:browser:tab:browser',
    pluginId: 'browser',
    label: 'Browser',
    title: 'Browser',
    icon: 'Globe',
    slot: true,
    openOnLoad: false,
  })
  const pptDoc = { ...document('p1', 'A', 1, 'Deck'), kind: 'presentation' }
  const sheetDoc = { ...document('s1', 'A', 1, 'Budget'), kind: 'spreadsheet' }
  backend.documents = [...backend.documents, pptDoc, sheetDoc]
  try {
    // 1. DOC -> Browser mode -> clicking the SAME DOC switches back to 'documents'.
    await studio.selectDocument('a1')
    assert.equal(editor.draft?.document.id, 'a1')
    assert.equal(workspaceMode.current, 'documents')
    workspaceMode.set('plugin:browser:tab:browser')
    assert.equal(workspaceMode.current, 'plugin:browser:tab:browser')
    await studio.selectDocument('a1')
    assert.equal(workspaceMode.current, 'documents', 're-selecting already-open DOC must leave Browser mode')
    assert.equal(editor.draft?.document.id, 'a1')

    // 2. PPT -> Browser mode -> clicking the SAME PPT switches back to 'presentations'.
    await studio.selectDocument('p1')
    assert.equal(editor.draft?.document.id, 'p1')
    assert.equal(workspaceMode.current, 'presentations')
    workspaceMode.set('plugin:browser:tab:browser')
    await studio.selectDocument('p1')
    assert.equal(workspaceMode.current, 'presentations', 're-selecting already-open PPT must leave Browser mode')

    // 3. SHEET -> Browser mode -> clicking the SAME SHEET switches back to 'spreadsheets'.
    await studio.selectDocument('s1')
    assert.equal(editor.draft?.document.id, 's1')
    assert.equal(workspaceMode.current, 'spreadsheets')
    workspaceMode.set('plugin:browser:tab:browser')
    await studio.selectDocument('s1')
    assert.equal(workspaceMode.current, 'spreadsheets', 're-selecting already-open SHEET must leave Browser mode')

    // 4. Browser mode -> clicking a DIFFERENT DOC in another folder switches to 'documents'.
    workspaceMode.set('plugin:browser:tab:browser')
    await studio.selectDocument('b1')
    assert.equal(workspaceMode.current, 'documents')
    assert.equal(editor.draft?.document.id, 'b1')
  } finally {
    unregister()
    backend.documents = prevDocs
    workspaceMode.set('documents')
  }
})

test('remote navigation waits for a visible target and respects the local workspace and save guards', async t => {
  const { listenRemoteNavigation } = await server.ssrLoadModule('/src/lib/remoteNavigation.ts')
  const browserTargets = []
  let visible = false, blocked = false, reveal = true
  const disconnect = listenRemoteNavigation({
    browser: async id => { browserTargets.push(id); return visible },
    blocked: () => blocked,
    reveal: async () => { visible = reveal; return true },
    visible: () => visible,
  })
  t.after(() => {
    disconnect()
    remoteListeners.delete('remote:opened')
    editor.conflict = editor.inlinePaused = false
  })
  const replies = []
  remoteListeners.set('remote:opened', ({ data }) => replies.push(data))
  async function request(overrides = {}) {
    const data = { requestId: 'one', projectId: 'p', documentId: 'b1', expiresAt: Date.now() + 3000, ...overrides }
    const before = replies.length
    await globalThis.__edzetEmit('remote:open', data)
    return replies[before]
  }
  await studio.selectDocument('a1')
  backend.calls.length = 0
  const originalDocuments = studio.documents
  studio.documents = [...originalDocuments, { ...originalDocuments[0], id: 'research', projectId: 'p', kind: 'browser' }]
  try {
    assert.equal((await request({ documentId: 'research' })).opened, false)
    visible = true
    assert.equal((await request({ documentId: 'research' })).opened, true)
    blocked = true
    assert.equal((await request({ documentId: 'research' })).opened, false)
    assert.deepEqual(browserTargets, ['research', 'research'])
    assert.equal(editor.draft.document.id, 'a1')
  } finally {
    studio.documents = originalDocuments
    visible = blocked = false
  }
  for (const invalid of [{ projectId: 'elsewhere' }, { documentId: 'missing' }, { expiresAt: 1 }]) {
    assert.equal((await request(invalid)).opened, false)
    assert.equal((await request({ ...invalid, prepareChat: true })).opened, false)
  }
  for (const field of ['inlinePaused', 'conflict', 'locked']) {
    editor[field] = true
    assert.equal((await request({ prepareChat: true })).opened, false)
    assert.equal((await request()).opened, false)
    editor[field] = false
  }
  blocked = true
  assert.equal((await request()).opened, false)
  blocked = false
  const detach = editor.attach(async () => false)
  assert.equal((await request({ prepareChat: true })).opened, false, 'a failed save stops the phone turn')
  assert.equal((await request()).opened, false, 'a failed grid or slide save stops navigation')
  detach()
  assert.deepEqual(backend.calls, [])
  assert.equal(editor.draft.document.id, 'a1')
  assert.equal(visible, false)
  editor.editDocument({ body: 'A local edit' })
  assert.equal((await request({ prepareChat: true })).opened, true)
  assert.equal(editor.draft.document.id, 'a1', 'preparation must not change context')
  assert.deepEqual(backend.calls, ['UpdateDocument'])
  assert.equal((await request({ prepareChat: true, documentId: '' })).opened, true)
  assert.deepEqual(await request(), { requestId: 'one', projectId: 'p', documentId: 'b1', opened: true })
  assert.equal(editor.draft.document.id, 'b1')
  assert.deepEqual(backend.calls, ['UpdateDocument', 'GetDocument'])
  assert.equal(reply.GetDocument('a1').body, 'A local edit')
  assert.equal(visible, true)
  reveal = false
  assert.equal((await request()).opened, false, 'a hidden draft is not a visible open')
})

test('an expired grant or a changed target during the read cannot replace the draft', async t => {
  const { listenRemoteNavigation } = await server.ssrLoadModule('/src/lib/remoteNavigation.ts')
  const replies = []
  remoteListeners.set('remote:opened', ({ data }) => replies.push(data))
  const disconnect = listenRemoteNavigation({ blocked: () => false, reveal: async () => true, visible: () => true })
  const original = reply.GetDocument
  t.after(() => { reply.GetDocument = original; disconnect(); remoteListeners.delete('remote:opened') })
  await studio.selectDocument('a1')
  const data = { requestId: 'two', projectId: 'p', documentId: 'b1', expiresAt: Date.now() + 3000 }
  const release = hold('GetDocument')
  const pending = globalThis.__edzetEmit('remote:open', data)
  await settle(0)
  assert.equal(studio.switching, true)
  await globalThis.__edzetEmit('remote:cancel', 'two')
  release()
  await pending
  assert.deepEqual(replies, [])
  assert.equal(editor.draft.document.id, 'a1')
  const folder = studio.folder
  const resume = hold('GetDocument')
  const switching = globalThis.__edzetEmit('remote:open', data)
  await settle(0)
  studio.folder = { ...folder, workspace: { id: 'elsewhere' } }
  resume()
  await switching
  studio.folder = folder
  assert.equal(replies.at(-1).opened, false)
  assert.equal(editor.draft.document.id, 'a1')
  for (const change of [{ projectId: 'another' }, { id: 'elsewhere' }, { kind: 'browser' }]) {
    reply.GetDocument = id => ({ ...original(id), ...change })
    await globalThis.__edzetEmit('remote:open', data)
    assert.equal(replies.at(-1).opened, false)
    assert.equal(editor.draft.document.id, 'a1')
  }
})

test('phone pairing starts only on request, never rotates an active grant and clears the code on stop', async t => {
  const { phone } = await server.ssrLoadModule('/src/lib/stores/phone.svelte.ts')
  const off = { state: 'off', project: '', relay: false, expiresAt: 0, error: '', qr: '' }
  let status = { ...off, state: 'paired', project: 'vault', relay: true }
  const starts = []
  reply.Start = relay => {
    starts.push(relay)
    status = { ...off, state: 'waiting', project: 'vault', expiresAt: Date.now() + 120000, qr: 'data:image/png;base64,mock' }
    return status
  }
  reply.Status = () => status
  reply.Stop = () => (status = off)
  const stopWatching = phone.watch()
  t.after(stopWatching)
  await settle(0)
  assert.deepEqual(backend.calls, ['Status'])
  for (const state of ['paired', 'disconnected', 'connected']) {
    status = { ...status, state }
    await phone.refresh()
    assert.equal(phone.active, true)
    assert.equal(phone.paired, true)
    assert.equal(phone.pairing, false)
    assert.equal(phone.usingRelay, true)
    phone.connect()
    assert.deepEqual(starts, [], 'restored grant reconnects without generating a new code')
  }
  status = { ...off, state: 'disconnected', error: 'Could not restore the saved phone.' }
  await phone.refresh()
  assert.equal(phone.label, 'Phone unavailable')
  assert.equal(phone.paired, true, 'an unreadable grant can still be revoked')
  phone.connect()
  assert.deepEqual(starts, [])
  phone.stop()
  await settle(0)
  assert.equal(phone.paired, false)
  backend.calls.length = 0
  let image
  const hide = phone.show(value => { image = value })
  t.after(() => { hide(); phone.stop() })
  await settle(0)
  assert.deepEqual(backend.calls, ['Status'])
  phone.connect()
  phone.connect()
  await settle(0)
  assert.equal(phone.state, 'waiting')
  assert.equal(image, status.qr)
  phone.connect()
  assert.deepEqual(starts, [''])
  status = { ...off, state: 'connected', project: 'vault' }
  await phone.refresh()
  assert.equal(image, '')
  phone.connect()
  assert.deepEqual(starts, [''])
  phone.stop()
  await settle(0)
  assert.equal(phone.state, 'off')
  phone.connect('wss://relay.example.com')
  await settle(0)
  assert.deepEqual(starts, ['', 'wss://relay.example.com'])
  const release = hold('Status')
  const poll = phone.refresh()
  phone.stop()
  await settle(0)
  assert.equal(image, '')
  status = { ...off, state: 'waiting', expiresAt: Date.now() + 5000, qr: 'data:image/png;base64,mock' }
  release()
  await poll
  assert.equal(phone.state, 'off', 'late status cannot show a stopped invitation')
  assert.equal(image, '')

  // Cloudflare options, starting state, and IPC error isolation from restoreError.
  const startedOpts = []
  reply.StartWithOptions = opts => {
    startedOpts.push(opts)
    status = { ...off, state: 'starting', mode: opts.mode, relay: true, project: 'vault', localPort: 18787, ephemeral: opts.mode === 'cloudflare_quick' }
    return status
  }
  reply.CloudflaredStatus = () => ({ available: true, version: 'cloudflared 2025.4.0', installHint: 'brew install cloudflared' })
  await phone.checkCloudflared()
  assert.equal(phone.cloudflared.available, true)
  assert.equal(phone.cloudflared.version, 'cloudflared 2025.4.0')

  phone.connectWithOptions({ mode: 'cloudflare_quick' })
  await settle(0)
  assert.equal(phone.state, 'starting')
  assert.equal(phone.active, true)
  assert.equal(phone.ephemeral, true)
  assert.equal(phone.label, 'Starting tunnel')
  assert.deepEqual(startedOpts, [{ mode: 'cloudflare_quick' }])

  // A transient IPC failure while disconnected must NOT impersonate a keychain restore error.
  status = { ...off, state: 'disconnected', mode: 'cloudflare_named', relay: true, project: 'vault', endpoint: 'wss://edzet.example.com', error: '' }
  await phone.refresh()
  assert.equal(phone.restoreError, false)
  const origStatus = reply.Status
  reply.Status = () => { throw new Error('transient ipc drop') }
  await phone.refresh()
  assert.equal(phone.restoreError, false, 'transient IPC error must not flip restoreError')
  assert.ok(phone.ipcError.length > 0)
  reply.Status = origStatus
  phone.stop()
  await settle(0)
})

test('removing the active project clears the editor and never opens an inactive card', async t => {
  const original = { ...reply }
  const { browserStore } = await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')
  t.after(async () => {
    delete reply.RemoveFolderCard
    Object.assign(reply, original)
    await studio.refresh()
  })
  const inactive = { path: '/older', name: 'older', active: false, missing: false }
  reply.ListFolderCards = () => [...original.ListFolderCards(), inactive]
  reply.RemoveFolderCard = path => {
    assert.equal(path, '/vault')
    reply.GetOpenFolder = () => ({ path: '', workspace: { id: '' } })
    reply.ListFolderCards = () => [inactive]
  }
  await studio.refresh()
  await editor.open('r1')
  backend.calls.length = 0
  browserStore.activeFile = { id: 'web', projectId: 'p' }
  browserStore.fileErrors.web = 'Save failed'
  await studio.removeCard('/vault')
  assert.equal(count('RemoveFolderCard'), 0)
  assert.equal(studio.error, 'Save failed')
  assert.equal(studio.switching, false)
  delete browserStore.fileErrors.web
  await studio.removeCard('/vault')
  assert.equal(browserStore.activeFile, null)
  assert.equal(count('RemoveFolderCard'), 1)
  assert.equal(count('OpenFolder'), 0)
  assert.equal(count('ListProjectDocuments'), 0)
  assert.equal(studio.folder, undefined)
  assert.equal(editor.draft, null)
  assert.deepEqual(studio.documents, [])
  assert.deepEqual(studio.cards.map(card => card.path), ['/older'])
  reply.ListFolderCards = () => []
  await studio.refresh()
  assert.deepEqual(studio.cards, [])
  assert.equal(studio.error, '')
})

test('picker opens the imported document in its own editor from a different mode', async () => {
  await studio.refresh()
  try {
    for (const [kind, mode] of [['presentation', 'presentations'], ['spreadsheet', 'spreadsheets'], ['note', 'documents']]) {
      const doc = { ...document('picked-' + kind, null), kind }
      reply.ImportDocument = () => {
        backend.documents.push(doc)
        return doc
      }
      assert.equal(await studio.importDocuments(), true, studio.importError)
      assert.equal(editor.draft.document.id, doc.id)
      assert.equal(workspaceMode.current, mode)
    }
  } finally {
    await editor.open(null)
    backend.documents = backend.documents.filter(doc => !doc.id.startsWith('picked-'))
    await studio.refresh()
  }
})

test('dropped Office files use the backend editor kind and preserve the destination', async () => {
  await studio.refresh()
  const original = globalThis.FileReader
  globalThis.FileReader = class {
    readAsDataURL() {
      this.result = 'data:application/octet-stream;base64,YQ=='
      this.onload()
    }
  }
  try {
    for (const ext of ['odp', 'ods', 'ppt', 'xls']) {
      const kind = ['odp', 'ppt'].includes(ext) ? 'presentation' : 'spreadsheet'
      const doc = { ...document('drop-' + ext, 'A'), kind }
      reply.ImportDocumentBytes = (folder, name, data) => {
        assert.deepEqual([folder, name, data], ['A', 'file.' + ext, 'YQ=='])
        backend.documents.push(doc)
        return doc
      }
      assert.equal(await studio.importDocuments([{ name: 'file.' + ext, size: 1 }], 'A'), true, studio.importError)
      assert.equal(studio.importNoticeId, doc.id)
      assert.equal(editor.draft.document.id, doc.id)
      assert.equal(workspaceMode.current, kind + 's')
    }
  } finally {
    if (original) globalThis.FileReader = original
    else delete globalThis.FileReader
    delete reply.ImportDocumentBytes
    await editor.open(null)
    backend.documents = backend.documents.filter(doc => !doc.id.startsWith('drop-'))
    await studio.refresh()
  }
})

test('remote project switch flushes edits, follows the new project, and refreshes phone status on open_folder', async t => {
  const { listenRemoteNavigation } = await server.ssrLoadModule('/src/lib/remoteNavigation.ts')
  const { phone } = await server.ssrLoadModule('/src/lib/stores/phone.svelte.ts')
  const { browserStore } = await server.ssrLoadModule('/src/lib/stores/browser.svelte.ts')
  const original = { ...reply }
  const originalDocs = [...backend.documents]
  const replies = []
  const stopPrep = globalThis.__edzetListen('remote:switchPrepared', ev => { replies.push({ name: 'remote:switchPrepared', data: ev.data }) })
  const stopDone = globalThis.__edzetListen('remote:projectSwitchDone', ev => { replies.push({ name: 'remote:projectSwitchDone', data: ev.data }) })
  let blocked = false
  let revealed = false
  const stopNav = listenRemoteNavigation({
    flushBrowser: async () => {},
    browser: async () => false,
    blocked: () => blocked,
    reveal: async () => { revealed = true; return true },
    visible: () => true,
  })
  let phoneStatus = { state: 'connected', mode: 'local', project: 'Vault A', relay: false, expiresAt: 0, error: '', qr: '' }
  reply.Status = () => phoneStatus
  const stopPhone = phone.watch()
  t.after(async () => {
    stopNav()
    stopPhone()
    stopPrep()
    stopDone()
    Object.assign(reply, original)
    backend.documents = originalDocs
    browserStore.clearActiveFile()
    await editor.open(null)
    await studio.refresh()
  })

  await studio.refresh()
  await studio.selectDocument('a1')
  await settle(0)
  assert.equal(phone.project, 'Vault A')

  // 1. Blocked desktop vetoes remote:prepareSwitch.
  blocked = true
  await globalThis.__edzetEmit('remote:prepareSwitch', { requestId: 'prep-1', expiresAt: Date.now() + 5000 })
  assert.deepEqual(replies.at(-1), { name: 'remote:switchPrepared', data: { requestId: 'prep-1', ready: false } })
  blocked = false

  // 2. Unsaved edits flush before remote:prepareSwitch succeeds.
  editor.editDocument({ body: 'Saved before project switch' })
  backend.calls.length = 0
  await globalThis.__edzetEmit('remote:prepareSwitch', { requestId: 'prep-2', expiresAt: Date.now() + 5000 })
  assert.deepEqual(replies.at(-1), { name: 'remote:switchPrepared', data: { requestId: 'prep-2', ready: true } })
  assert.equal(count('UpdateDocument'), 1)

  // 3. remote:projectSwitched clears stale editor/browser state and opens the new project's document.
  const secondDoc = { id: 'p2-doc', projectId: 'p2', folderId: null, kind: 'note', title: 'Second Vault Doc', body: 'Hello p2', version: 1, updatedAt: '2026-01-02T00:00:00Z' }
  reply.GetOpenFolder = () => ({ path: '/vault-2', name: 'vault-2', workspace: { id: 'p2', name: 'Vault B' } })
  reply.ListFolders = () => []
  reply.ListProjectDocuments = () => [secondDoc]
  reply.GetDocument = id => id === 'p2-doc' ? secondDoc : original.GetDocument(id)
  browserStore.activeFile = { id: 'old-web', projectId: 'p' }
  revealed = false
  await globalThis.__edzetEmit('remote:projectSwitched', { requestId: 'follow-1', projectId: 'p2', expiresAt: Date.now() + 5000 })
  assert.deepEqual(replies.at(-1), { name: 'remote:projectSwitchDone', data: { requestId: 'follow-1', projectId: 'p2' } })
  assert.equal(studio.projectId, 'p2')
  assert.equal(browserStore.activeFile, null)
  assert.equal(editor.draft?.document.id, 'p2-doc')
  assert.equal(revealed, true)

  // 4. open_folder workspace event immediately refreshes active phone status.
  phoneStatus = { ...phoneStatus, project: 'Vault B' }
  backend.calls.length = 0
  emit({ operation: 'open_folder', projectIds: ['p2'] })
  await settle(0)
  assert.equal(count('Status'), 1)
  assert.equal(phone.project, 'Vault B')
})

test('editor.conflict blocks navigation only when there are unsaved local edits', async t => {
  t.after(async () => {
    editor.conflict = false
    editor.inlinePaused = false
    await editor.open(null)
  })
  await studio.selectDocument('a1')
  assert.equal(editor.draft?.document.id, 'a1')
  assert.equal(editor.dirty, false)

  // Clean conflict (no unsaved local edits) must not trap file navigation.
  editor.conflict = true
  assert.equal(await editor.flush(), true)
  assert.equal(await editor.open('b1'), true)
  assert.equal(editor.draft?.document.id, 'b1')
  assert.equal(editor.conflict, false)

  // Dirty conflict must continue blocking navigation to protect unsaved local edits.
  editor.editDocument({ body: 'Unsaved local edit' })
  editor.conflict = true
  assert.equal(editor.dirty, true)
  assert.equal(await editor.flush(), false)
  assert.equal(await editor.open('a1'), false)
  assert.equal(editor.draft?.document.id, 'b1')
  assert.equal(editor.conflict, true)
})
