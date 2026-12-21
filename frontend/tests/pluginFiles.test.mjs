import assert from 'node:assert/strict'
import { after, before, beforeEach, test } from 'node:test'
import { container, documentRecord, manifest, startHarness } from './pluginHarness.mjs'

let h, editors, disk, draft, api, disposed, serialize, mount, owner
const spec = { id: 'tasks', label: 'Tasks', extensions: ['.todo', '.canvas.json'], defaultExtension: '.todo' }
const info = (id, overrides = {}) => manifest(id, { fileFormats: [spec], ...overrides })
const file = { path: 'Work.todo', relativePath: 'Work.todo', name: 'Work.todo', extension: '.todo',
  formatId: 'tasks', pluginId: 'tasks', revision: '1', size: 4, modTime: 'today' }
const encode = data => Buffer.from(data).toString('base64')

before(async () => {
  h = await startHarness('plugin-files')
  editors = (await h.load('/src/lib/plugins/fileEditors.svelte.ts')).fileEditors
  h.backend.documents.set('doc', documentRecord('doc'))
  Object.assign(h.backend.handlers, {
    'pluginservice.SyncProviders': () => {},
    'workspaceservice.SetPluginFileOpen': () => {},
    'pluginhostservice.RegisterFileFormat': () => {},
    'pluginhostservice.UnregisterFileFormat': () => {},
    'pluginhostservice.ReadVaultFile': () => structuredClone(disk),
    'pluginhostservice.CreateVaultFile': (id, format, name, base64) => ({ ...file, name, base64 }),
    'pluginhostservice.SaveVaultFile': (id, format, name, base64, expected) => {
      assert.deepEqual([id, format, name], ['tasks', 'tasks', file.name])
      if (expected !== disk.file.revision) throw new Error('Disk changed', { cause: { code: 'conflict' } })
      disk = { file: { ...file, revision: String(+expected + 1) }, base64 }
      return disk.file
    },
  })
  for (const id of ['tasks', 'other', 'denied']) h.sources[id] = { 'index.js': `
    export function activate(api) {
      globalThis.__fileTest[api.plugin.id] = api
      api.editor.registerFileFormatEditor('tasks', {
        createInitialContent: ctx => ctx.name,
        mount: (node, ctx) => globalThis.__fileTest.mount(node, ctx)
      })
    }` }
})
after(async () => { editors?.close(); await h?.server.close() })

beforeEach(async () => {
  editors.close()
  await h.editor.open(null)
  await h.use()
  disk = { file: { ...file }, base64: encode('A\r\nB') }
  draft = ''
  disposed = 0
  serialize = () => draft
  mount = async (node, ctx) => {
    api = ctx
    draft = await ctx.file.readText()
    node.textContent = draft
    return {
      serialize: () => serialize(),
      reload: bytes => { draft = new TextDecoder().decode(bytes) },
      dispose: () => { disposed++ },
    }
  }
  globalThis.__fileTest = { mount: (node, ctx) => mount(node, ctx) }
  await h.use(info('tasks'))
  owner = editors.entries[0]
  assert.ok(owner)
})

async function open() {
  const node = container()
  editors.select(file)
  const active = editors.active
  await active.mount(node)
  return { active, node }
}

test('registrations require declared formats and grants, and the earlier owner keeps a conflicting suffix', async () => {
  assert.throws(() => globalThis.__fileTest.tasks.editor.registerFileFormatEditor('nope', {}), /Declare/)
  await h.use(info('tasks'), info('other'), info('denied', { permissions: ['ui:chrome'] }))
  assert.deepEqual(editors.entries, [owner])
  assert.match(h.plugins.status.other.error, /\.todo.*tasks.*Disable/)
  assert.match(h.plugins.status.denied.error, /workspace:read/)
  assert.equal((await owner.create('New.todo')).base64, encode('New.todo'))
  await h.use()
  assert.equal(editors.entries.length, 0)
})

test('open, exact byte reads, serialization, save, and switching to a core document dispose the canvas', async () => {
  const { node, active } = await open()
  assert.equal(node.textContent, 'A\r\nB')
  assert.equal(api.file.path, file.path)
  const copy = await api.file.readBytes()
  copy.fill(0)
  assert.equal(await api.file.readText(), 'A\r\nB')
  draft = 'ދިވެހި\r\n'
  api.setDirty(true)
  assert.equal(await api.requestSave(), true)
  assert.equal(disk.base64, encode(draft))
  assert.equal(active.dirty, false)
  assert.equal(api.file.revision, '2')
  assert.equal(await h.editor.open('doc'), true)
  assert.equal(disposed, 1)
  assert.ok(api.signal.aborted)
  await assert.rejects(api.file.writeText('stale'))
  assert.equal(editors.active, null)
})

test('switching files or owners keeps the native close guard armed and saves the old editor first', async () => {
  const { studio } = await h.load('/src/lib/stores/workspace.svelte.ts')
  const guards = []
  const key = 'workspaceservice.SetPluginFileOpen'
  const previous = h.backend.handlers[key]
  h.backend.handlers[key] = open => { guards.push(open) }
  studio.folder = { workspace: { id: editors.project } }
  try {
    await studio.selectPluginFile(file)
    await editors.active.mount(container())
    draft = 'before switch'
    api.setDirty(true)
    const next = { ...file, path: 'Next.todo', name: 'Next.todo' }
    await studio.selectPluginFile(next)
    assert.equal(disk.base64, encode(draft))
    assert.equal(disposed, 1)
    assert.equal(editors.active.file.path, next.path)
    await studio.selectPluginFile({ ...next, pluginId: 'other' })
    assert.equal(editors.active.file.pluginId, 'other')
    assert.deepEqual(guards, [true])
    editors.close()
    await h.flush()
    assert.deepEqual(guards, [true, false])
  } finally {
    studio.folder = undefined
    h.backend.handlers[key] = previous
  }
})

test('save errors and conflicts preserve the draft, notify the editor and block navigation until resolved', async () => {
  const { active } = await open()
  draft = 'mine'
  api.setDirty(true)
  serialize = () => { throw new Error('invalid draft') }
  assert.equal(await h.editor.open('doc'), false)
  assert.match(active.error, /invalid draft/)
  assert.equal(disposed, 0)
  serialize = () => draft
  disk.file.revision = '2'
  disk.base64 = encode('other')
  let changed
  api.onExternalChange(value => { changed = value })
  active.externalChange('2')
  assert.equal(changed, '2')
  assert.equal(await h.editor.flush(), false)
  assert.ok(active.conflict && active.dirty)
  assert.equal(draft, 'mine')
  assert.equal(disk.base64, encode('other'))
  assert.equal(await active.save(true), true)
  assert.equal(disk.base64, encode('mine'))
  draft = 'local'
  api.setDirty(true)
  await active.reload()
  assert.equal(draft, 'mine')
  assert.equal(active.dirty, false)
})

test('a later edit during serialization keeps navigation blocked', async () => {
  const { active } = await open()
  api.setDirty(true)
  serialize = async () => { api.setDirty(true); return 'first' }
  assert.equal(await h.editor.flush(), false)
  assert.ok(active.dirty)
  assert.equal(disposed, 0)
})

test('disabling a dirty editor preserves recovery bytes and only a new session may retry', async () => {
  const { active } = await open()
  draft = 'unsaved'
  api.setDirty(true)
  await h.use()
  assert.ok(active.unavailable && active.dirty)
  assert.equal(disposed, 1)
  assert.equal(await h.editor.flush(), false)
  assert.equal(disk.base64, encode('A\r\nB'))
  await h.use(info('tasks'))
  assert.equal(await active.save(), true)
  assert.equal(disk.base64, encode('unsaved'))
})

test('missing and crashed handlers leave a safe metadata fallback and never save', async () => {
  mount = () => { throw new Error('bad file') }
  const { active } = await open()
  assert.ok(active.unavailable)
  assert.match(active.error, /bad file/)
  await h.use()
  const missing = await open()
  assert.ok(missing.active.unavailable)
  assert.equal(missing.active.file.path, file.path)
  assert.equal(missing.active.file.size, file.size)
  assert.equal(disk.base64, encode('A\r\nB'))
})

test('save-only binary editor writes exact bytes and late mounts are disposed after switching', async () => {
  mount = (node, ctx) => {
    api = ctx
    return { save: async () => { await ctx.file.writeBytes(Uint8Array.of(0, 255, 0)) } }
  }
  const { active } = await open()
  api.setDirty(true)
  assert.equal(await active.save(), true)
  assert.equal(disk.base64, 'AP8A')
  let resolve
  mount = () => new Promise(done => { resolve = done })
  const late = open()
  await h.flush()
  editors.close()
  resolve({ dispose: () => disposed++ })
  await late
  assert.equal(disposed, 1)
})

test('disabled and failed editor fallback renders file metadata and a Plugins Studio action', async () => {
  const { render } = await h.load('svelte/server')
  const Host = (await h.load('/src/lib/components/PluginFileEditorHost.svelte')).default
  await h.use(info('tasks', { enabled: false }))
  const { active } = await open()
  const { body } = render(Host, { props: { session: active, onplugins() {} } })
  assert.match(body, /Open Plugins/)
  assert.match(body, /is unavailable/)
  assert.match(body, /Work.todo/)
  assert.match(body, /4.*bytes/)
})

test('save copy after disable uses recovery bytes and cancel leaves the draft available', async () => {
  const { active } = await open()
  draft = 'keep me'
  api.setDirty(true)
  await h.use()
  let cancel = true
  h.backend.handlers['exportservice.SaveCustomExport'] = (name, contents) => {
    assert.equal(name, 'Work copy.todo')
    assert.equal(contents, encode('keep me'))
    return { cancelled: cancel, path: cancel ? '' : name }
  }
  assert.equal(await active.saveCopy(), false)
  assert.ok(active.dirty)
  cancel = false
  assert.equal(await active.saveCopy(), true)
  assert.equal(active.dirty, false)
  assert.equal(disk.base64, encode('A\r\nB'))
})

test('a failed serializer on unload retains the original editor until recovery succeeds', async () => {
  const { active } = await open()
  draft = 'still in memory'
  api.setDirty(true)
  serialize = () => { throw new Error('cannot encode') }
  await h.use()
  assert.ok(active.dirty && api.signal.aborted)
  assert.equal(disposed, 0)
  assert.equal(await h.editor.open('doc'), false)
  serialize = () => draft
  await h.use(info('tasks'))
  assert.equal(await h.editor.open('doc'), true)
  assert.equal(disposed, 1)
  assert.equal(disk.base64, encode('still in memory'))
})

test('live-updating editors (games) save cleanly during continuous frame ticks and allow switching away', async () => {
  const { active } = await open()
  const key = 'pluginhostservice.SaveVaultFile'
  const baseSave = h.backend.handlers[key]
  let frame = 0
  let writes = 0
  draft = 'frame-0'
  api.setDirty(true)
  h.backend.handlers[key] = async (id, format, name, base64, expected) => {
    writes++
    // Simulate a 60fps animation frame mutating state while SaveVaultFile IPC is in flight.
    await Promise.resolve()
    frame++
    draft = `frame-${frame}`
    api.setDirty(true)
    return baseSave(id, format, name, base64, expected)
  }
  try {
    assert.equal(await api.requestSave(), true)
    assert.equal(writes, 2)
    assert.equal(disk.base64, encode('frame-1'))
    assert.equal(active.dirty, false)
    assert.equal(active.savedNotice, true)

    // Next frame marks dirty again while savedNotice is active.
    api.setDirty(true)
    assert.equal(active.dirty, true)
    assert.equal(active.savedNotice, true)

    // Switching away to another document or browser flushes cleanly instead of trapping the user.
    assert.equal(await h.editor.open('doc'), true)
    assert.equal(disposed, 1)
    assert.equal(editors.active, null)

    // Host renders clear save confirmation when a live editor re-dirties right after saving.
    const { active: live } = await open()
    draft = 'frame-next'
    api.setDirty(true)
    assert.equal(await api.requestSave(), true)
    api.setDirty(true)
    const { render } = await h.load('svelte/server')
    const Host = (await h.load('/src/lib/components/PluginFileEditorHost.svelte')).default
    const { body } = render(Host, { props: { session: live, onplugins() {} } })
    assert.match(body, /Saved · Unsaved changes/)
  } finally {
    h.backend.handlers[key] = baseSave
  }
})

test('a single edit arriving during disk write is retried once and persisted cleanly', async () => {
  const { active } = await open()
  const key = 'pluginhostservice.SaveVaultFile'
  const baseSave = h.backend.handlers[key]
  let injected = false
  draft = 'first'
  api.setDirty(true)
  h.backend.handlers[key] = async (id, format, name, base64, expected) => {
    await Promise.resolve()
    if (!injected) {
      injected = true
      draft = 'second'
      api.setDirty(true)
    }
    return baseSave(id, format, name, base64, expected)
  }
  try {
    assert.equal(await active.save(), true)
    assert.equal(disk.base64, encode('second'))
    assert.equal(active.dirty, false)
  } finally {
    h.backend.handlers[key] = baseSave
  }
})

test('a stale ListPluginFiles poll started before save cannot trigger a false disk conflict', async () => {
  const prevProject = editors.project
  editors.project = 'proj-poll'
  const { active } = await open()
  const listKey = 'workspaceservice.ListPluginFiles'
  const previousList = h.backend.handlers[listKey]
  let resolveList
  h.backend.handlers[listKey] = () => new Promise(resolve => { resolveList = resolve })
  try {
    const staleRefresh = editors.refresh()
    draft = 'saved-locally'
    api.setDirty(true)
    assert.equal(await active.save(), true)
    assert.equal(active.file.revision, '2')
    // Resolve the pre-save poll with the old revision '1'.
    resolveList([{ ...file, revision: '1' }])
    await staleRefresh
    assert.equal(active.conflict, false)
    assert.equal(active.error, '')
    assert.equal(active.file.revision, '2')
  } finally {
    editors.project = prevProject
    h.backend.handlers[listKey] = previousList
  }
})
