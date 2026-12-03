// Headless checks for the plugin runtime: loading, the plugin API, error
// isolation and complete teardown. The real runtime, stores and generated
// bindings are loaded through Vite's SSR module loader. Nothing listens on a
// port and no window opens. Run with: npm test
import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))

// ---- A minimal DOM: enough for style tags, stylesheet links and panels. ----
class FakeElement {
  constructor(tag) { this.tagName = tag; this.dataset = {}; this.children = []; this.parent = null; this.textContent = '' }
  append(...nodes) { for (const node of nodes) { node.parent = this; this.children.push(node) } }
  remove() {
    if (!this.parent) return
    this.parent.children = this.parent.children.filter(child => child !== this)
    this.parent = null
  }
  replaceChildren() { for (const child of [...this.children]) child.remove() }
  getAttribute(name) { return name === 'data-plugin-id' ? this.dataset.pluginId ?? null : null }
}
const head = new FakeElement('head')
globalThis.document = {
  head,
  createElement: tag => new FakeElement(tag),
  querySelectorAll: () => head.children.filter(node => node.dataset.pluginId !== undefined),
}
const stored = new Map()
Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
  getItem: key => stored.get(key) ?? null,
  setItem: (key, value) => void stored.set(key, String(value)),
  removeItem: key => void stored.delete(key),
} })
globalThis.CSS = { supports: (_property, value) => value !== 'not-a-color' }
globalThis.FileReader = class {
  readAsDataURL(blob) {
    void blob.arrayBuffer().then(buffer => {
      this.result = 'data:application/octet-stream;base64,' + Buffer.from(buffer).toString('base64')
      this.onload()
    })
  }
}
// Timers the runtime starts (toasts, autosave) must not keep the test process alive.
const startTimer = globalThis.setTimeout
globalThis.setTimeout = (...args) => { const timer = startTimer(...args); timer.unref?.(); return timer }

// ---- The desktop backend: generated bindings call these by method name. ----
const methodNames = new Map()
const bindings = root + 'bindings/fusedocs/internal/desktop/'
for (const file of readdirSync(bindings)) {
  const source = readFileSync(bindings + file, 'utf8')
  for (const [, name, id] of source.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
    methodNames.set(Number(id), file.replace('.ts', '') + '.' + name)
  }
}
const backend = { registry: [], settings: {}, documents: new Map(), updates: [], saved: [], listeners: new Map() }
const handlers = {
  'pluginservice.ListPlugins': () => structuredClone(backend.registry),
  'pluginservice.GetPluginSettings': id => structuredClone(backend.settings[id] ?? {}),
  'pluginservice.SetPluginSettings': (id, data) => (backend.settings[id] = structuredClone(data)),
  'writingservice.GetDocument': id => structuredClone(backend.documents.get(id)),
  'writingservice.UpdateDocument': (document, version) => {
    backend.updates.push({ document: structuredClone(document), version })
    const next = { ...document, version: version + 1 }
    backend.documents.set(next.id, next)
    return structuredClone(next)
  },
  'exportservice.SaveCustomExport': (filename, data) => {
    backend.saved.push({ filename, text: Buffer.from(data, 'base64').toString('utf8') })
    return { cancelled: false, path: '/exports/' + filename, filename }
  },
}
globalThis.__fusedocsCall = (id, args) => {
  const name = methodNames.get(id)
  if (!handlers[name]) return Promise.reject(new Error('unstubbed binding ' + name))
  return Promise.resolve().then(() => handlers[name](...args))
}
globalThis.__fusedocsEvents = backend.listeners
const wailsRuntime = `
  export const Call = { ByID: (id, ...args) => globalThis.__fusedocsCall(id, args) }
  export const Create = new Proxy({}, { get: () => () => value => value })
  export class CancellablePromise extends Promise {}
  export const Browser = { OpenURL: async () => undefined }
  export const Events = { On(name, listener) {
    globalThis.__fusedocsEvents.set(name, listener)
    return () => globalThis.__fusedocsEvents.delete(name)
  } }
`

// ---- Plugin packages, served where the desktop app serves /fusedocs-plugins/. ----
const sources = {}
const imported = []
globalThis.__log = []
const servePlugins = {
  name: 'fusedocs-test-plugins',
  enforce: 'pre',
  resolveId(id) {
    if (id === '@wailsio/runtime') return '\0wails-runtime'
    if (id.startsWith('/fusedocs-plugins/')) return '\0' + id
  },
  load(id) {
    if (id === '\0wails-runtime') return wailsRuntime
    if (!id.startsWith('\0/fusedocs-plugins/')) return
    const [, pluginId, file] = /^\0\/fusedocs-plugins\/([^/]+)\/([^?]+)/.exec(id)
    imported.push(id.slice(1))
    if (sources[pluginId]?.[file] === undefined) throw new Error('404 ' + file)
    return sources[pluginId][file]
  },
}

function manifest(id, overrides = {}) {
  return { id, name: id.toUpperCase(), version: '1.0.0', description: '', author: '', entry: 'index.js', styles: [],
    permissions: [], source: 'local', repo: '', ref: '', commit: '', path: '/plugins/' + id, enabled: true,
    installedAt: '', updatedAt: '', revision: 1, error: '', ...overrides }
}

const alpha = `
  globalThis.__log.push('alpha:evaluate')
  export async function activate(api) {
    globalThis.__alpha = api
    globalThis.__log.push('alpha:activate:' + api.plugin.id + '@' + api.plugin.version)
    api.hooks.addAction('app:ready', info => globalThis.__log.push('alpha:ready:' + info.plugins.join(',')))
    api.hooks.addAction('document:open', document => globalThis.__log.push('alpha:open:' + document.title))
    api.hooks.addAction('document:afterSave', document => globalThis.__log.push('alpha:saved:v' + document.version))
    api.hooks.addAction('export:after', () => {}, 5)
    api.hooks.addFilter('document:beforeSave', ({ title, body }) => ({ title, body: body + '\\n<!-- alpha -->' }))
    api.hooks.addFilter('ai:prompt', async prompt => prompt + ' [alpha]', 20)
    api.hooks.addFilter('markdown:afterRender', html => html + '<alpha>')
    api.commands.registerSlashCommand({ id: 'word-count', name: 'Word Count', description: 'Count words',
      run: context => context.insert('[' + context.document.title + ']') })
    api.ui.registerMastheadButton({ id: 'stats', label: 'Stats', title: 'Show stats', onClick: () => globalThis.__log.push('alpha:click') })
    const panel = api.ui.registerPanel({ id: 'stats', title: 'Stats', defaultSide: 'left',
      render(container) { container.textContent = 'stats'; return () => globalThis.__log.push('alpha:panel-cleanup') } })
    globalThis.__alphaPanel = panel
    api.ui.registerSelectionAction({ id: 'upper', label: 'Uppercase', run: (selection, context) => context.replace(selection.text.toUpperCase()) })
    api.ui.registerExportFormat({ id: 'text', label: 'Plain Text', ext: 'txt', color: 'teal',
      run: document => ({ content: document.title + '|' + document.body, filename: 'named.md' }) })
    api.ui.injectCSS('.alpha { color: red }')
    api.ui.notify('Alpha ready')
    const stored = await api.storage.get()
    await api.storage.set({ runs: (stored.runs ?? 0) + 1 })
  }
  export async function deactivate() {
    // The API still works here so a plugin can persist its state.
    const stored = await globalThis.__alpha.storage.get()
    await globalThis.__alpha.storage.set({ ...stored, stopped: true })
    globalThis.__log.push('alpha:deactivate')
  }
`

let server, plugins, hooks, layout, editor, editorBridge
const flush = async (turns = 6) => { for (let i = 0; i < turns; i++) await new Promise(resolve => setImmediate(resolve)) }
const changed = async () => { backend.listeners.get('plugins:changed')?.({}); await plugins.sync() }
const counts = () => ({
  commands: plugins.slashCommands.length, buttons: plugins.mastheadButtons.length, panels: plugins.panels.length,
  selection: plugins.selectionActions.length, exports: plugins.exportFormats.length,
})
const none = { commands: 0, buttons: 0, panels: 0, selection: 0, exports: 0 }
const pluginDocks = () => layout.active.filter(dock => dock.id.startsWith('plugin:')).map(dock => dock.id)
const take = () => globalThis.__log.splice(0)

before(async () => {
  server = await createServer({ root, configFile: false, logLevel: 'silent', appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true },
    // Without this the real desktop runtime is loaded from node_modules instead of the stub below.
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [servePlugins, svelte()] })
  ;({ plugins } = await server.ssrLoadModule('/src/lib/plugins/runtime.svelte.ts'))
  ;({ hooks } = await server.ssrLoadModule('/src/lib/plugins/core.svelte.ts'))
  ;({ layout } = await server.ssrLoadModule('/src/lib/stores/layout.svelte.ts'))
  ;({ editor } = await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts'))
  ;({ editorBridge } = await server.ssrLoadModule('/src/lib/plugins/editorBridge.ts'))
})
after(() => server?.close())

test('an enabled plugin loads, activates and registers through the API', async () => {
  sources.alpha = { 'index.js': alpha, 'theme.css': '' }
  backend.registry = [manifest('alpha', { styles: ['theme.css'], version: '2.3.0' })]
  plugins.start()
  await plugins.sync()
  await flush()

  assert.deepEqual(plugins.status.alpha, { state: 'active', error: '' })
  assert.deepEqual(take(), ['alpha:evaluate', 'alpha:activate:alpha@2.3.0', 'alpha:ready:alpha'])
  assert.match(imported[0], /^\/fusedocs-plugins\/alpha\/index\.js\?v=1-/)
  assert.deepEqual(counts(), { commands: 1, buttons: 1, panels: 1, selection: 1, exports: 1 })
  assert.equal(hooks.countForPlugin('alpha'), 7)
  assert.deepEqual(head.children.map(node => [node.tagName, node.dataset.pluginId]), [['link', 'alpha'], ['style', 'alpha']])
  assert.match(head.children[0].href, /^\/fusedocs-plugins\/alpha\/theme\.css\?v=1-/)
  assert.equal(head.children[1].textContent, '.alpha { color: red }')
  assert.deepEqual(pluginDocks(), ['plugin:alpha:stats'])
  assert.deepEqual(layout.active.find(dock => dock.id === 'plugin:alpha:stats'), { id: 'plugin:alpha:stats', side: 'left', width: 264, visible: true })
  assert.deepEqual(plugins.toasts.map(toast => [toast.source, toast.message, toast.failed]), [['ALPHA', 'Alpha ready', false]])
  assert.deepEqual(backend.settings.alpha, { runs: 1 })
  assert.equal(plugins.exportFormats[0].ext, '.txt')
  assert.equal(plugins.slashCommands[0].token, 'word-count')
  assert.equal(await hooks.applyFilters('ai:prompt', 'Write'), 'Write [alpha]')
})

test('the editor API, slash commands, selection actions and save hooks reach the document', async () => {
  const api = globalThis.__alpha
  assert.equal(api.editor.getActiveDocument(), null)
  assert.equal(api.editor.getContent(), '')
  assert.equal(api.editor.setContent('nothing open'), false)

  backend.documents.set('doc-1', { id: 'doc-1', version: 4, createdAt: 'c', updatedAt: 'u', deletedAt: null, customTypeId: null,
    projectId: 'p', folderId: null, kind: 'note', title: 'Draft', body: 'hello world', styleId: null, position: 0 })
  assert.equal(await editor.open('doc-1'), true)
  await flush()
  assert.deepEqual(take(), ['alpha:open:Draft'])
  assert.deepEqual(api.editor.getActiveDocument(), { id: 'doc-1', projectId: 'p', folderId: null, kind: 'note', title: 'Draft',
    body: 'hello world', version: 4, createdAt: 'c', updatedAt: 'u' })
  assert.equal(api.editor.getContent(), 'hello world')

  // Without a canvas there is no selection, and inserting appends a paragraph.
  assert.equal(api.editor.getSelection(), null)
  assert.equal(api.editor.replaceSelection('x'), false)
  assert.equal(api.editor.insertAtCursor('appended'), true)
  assert.equal(editor.draft.document.body, 'hello world\n\nappended')
  assert.equal(api.editor.setContent('hello there'), true)

  // The canvas bridge supplies the selection and applies edits.
  const edits = []
  const detach = editorBridge.attach({
    documentId: 'doc-1',
    getSelection: () => ({ start: 0, end: 5, text: 'hello' }),
    replaceRange: (start, end, text) => { edits.push([start, end, text]); return true },
  })
  assert.deepEqual(api.editor.getSelection(), { start: 0, end: 5, text: 'hello' })
  assert.equal(api.editor.replaceSelection('HELLO'), true)
  assert.equal(api.editor.insertAtCursor('!'), true)
  plugins.runSlashCommand(plugins.slashCommands[0])
  plugins.runSelectionAction(plugins.selectionActions[0], { start: 6, end: 11, text: 'world' })
  assert.deepEqual(edits, [[0, 5, 'HELLO'], [5, 5, '!'], [5, 5, '[Draft]'], [6, 11, 'WORLD']])
  detach()
  // A bridge for another document is ignored.
  editorBridge.attach({ documentId: 'other', getSelection: () => ({ start: 0, end: 1, text: 'h' }), replaceRange: () => true })()
  assert.equal(api.editor.getSelection(), null)

  plugins.runMastheadButton(plugins.mastheadButtons[0])
  assert.deepEqual(take(), ['alpha:click'])

  // document:beforeSave transforms what is stored, then document:afterSave fires.
  assert.equal(await editor.flush(), true)
  await flush()
  assert.equal(backend.updates.length, 1)
  assert.equal(backend.updates[0].document.body, 'hello there\n<!-- alpha -->')
  assert.equal(backend.updates[0].version, 4)
  assert.equal(editor.draft.document.body, 'hello there\n<!-- alpha -->')
  assert.equal(editor.dirty, false)
  assert.deepEqual(take(), ['alpha:saved:v5'])

  // A plugin export format saves through the native dialog with its own extension.
  const file = await plugins.runExportFormat(plugins.exportFormats[0])
  assert.deepEqual(file, { path: '/exports/named.txt', filename: 'named.txt' })
  assert.deepEqual(backend.saved, [{ filename: 'named.txt', text: 'Draft|hello there\n<!-- alpha -->' }])

  globalThis.__alphaPanel.hide()
  assert.equal(layout.visible('plugin:alpha:stats'), false)
  globalThis.__alphaPanel.toggle()
  assert.equal(layout.visible('plugin:alpha:stats'), true)
  const container = new FakeElement('div')
  const cleanup = plugins.renderPanel(plugins.panels[0], container)
  assert.equal(container.textContent, 'stats')
  cleanup()
  assert.deepEqual(take(), ['alpha:panel-cleanup'])
})

test('disabling a plugin calls deactivate and strips everything it registered', async () => {
  layout.dock('plugin:alpha:stats', 'right')
  backend.registry = [manifest('alpha', { styles: ['theme.css'], enabled: false, revision: 2 })]
  await changed()

  assert.deepEqual(take(), ['alpha:deactivate'])
  assert.deepEqual(backend.settings.alpha, { runs: 1, stopped: true })
  assert.deepEqual(counts(), none)
  assert.equal(hooks.countForPlugin('alpha'), 0)
  for (const name of ['app:ready', 'document:open', 'document:afterSave', 'export:after']) assert.equal(hooks.hasAction(name), false, name)
  for (const name of ['document:beforeSave', 'ai:prompt', 'markdown:afterRender']) assert.equal(hooks.hasFilter(name), false, name)
  assert.deepEqual(head.children, [])
  assert.deepEqual(pluginDocks(), [])
  assert.deepEqual(plugins.toasts, [])
  assert.equal(plugins.status.alpha, undefined)
  assert.equal(await hooks.applyFilters('ai:prompt', 'Write'), 'Write')

  // A plugin that kept its API cannot register anything after deactivation.
  const api = globalThis.__alpha
  assert.throws(() => api.ui.notify('late'), /not active/)
  assert.throws(() => api.hooks.addAction('app:ready', () => {}), /not active/)
  assert.throws(() => api.ui.registerMastheadButton({ id: 'late', label: 'Late', onClick() {} }), /not active/)
  assert.throws(() => api.ui.injectCSS('.late {}'), /not active/)
  globalThis.__alphaPanel.show()
  assert.deepEqual(counts(), none)
  assert.deepEqual(pluginDocks(), [])
  assert.deepEqual(head.children, [])
})

test('enabling again and Reload All import the entry afresh without duplicates', async () => {
  backend.registry = [manifest('alpha', { styles: ['theme.css'], revision: 3 })]
  await changed()
  assert.deepEqual(take(), ['alpha:evaluate', 'alpha:activate:alpha@1.0.0'])
  assert.deepEqual(counts(), { commands: 1, buttons: 1, panels: 1, selection: 1, exports: 1 })
  // The panel returns to the side the user last docked it on.
  assert.equal(layout.active.find(dock => dock.id === 'plugin:alpha:stats').side, 'right')
  assert.deepEqual(backend.settings.alpha, { runs: 2 })

  // An unchanged registry does not reload anything.
  await changed()
  assert.deepEqual(take(), [])

  await plugins.reloadAll()
  assert.deepEqual(take(), ['alpha:deactivate', 'alpha:evaluate', 'alpha:activate:alpha@1.0.0'])
  assert.deepEqual(counts(), { commands: 1, buttons: 1, panels: 1, selection: 1, exports: 1 })
  assert.equal(hooks.countForPlugin('alpha'), 7)
  assert.equal(head.children.length, 2)
  assert.deepEqual(pluginDocks(), ['plugin:alpha:stats'])
  const entries = imported.filter(url => url.includes('/alpha/index.js'))
  assert.equal(new Set(entries).size, 3, 'every load uses a new cache-busting token')
})

test('a faulty plugin reports its error and leaves nothing behind', async () => {
  sources['broken-activate'] = { 'index.js': `
    export function activate(api) {
      api.hooks.addFilter('ai:prompt', prompt => prompt + ' [broken]')
      api.ui.registerMastheadButton({ id: 'b', label: 'Broken', onClick() {} })
      api.ui.injectCSS('.broken {}')
      throw new Error('activate exploded')
    }` }
  sources['broken-syntax'] = { 'index.js': 'export function activate( {' }
  sources['no-activate'] = { 'index.js': 'export const nothing = true' }
  sources['long-label'] = { 'index.js': `export default { activate(api) {
    api.ui.registerMastheadButton({ id: 'x', label: 'One Two Three Four', onClick() {} }) } }` }
  sources['taken-command'] = { 'index.js': `export function activate(api) {
    api.commands.registerSlashCommand({ id: 'h1', name: 'Heading', run() {} }) }` }
  sources['duplicate-command'] = { 'index.js': `export function activate(api) {
    api.commands.registerSlashCommand({ id: 'word-count', name: 'Again', run() {} }) }` }
  sources['default-export'] = { 'index.js': `export default {
    activate(api) { api.ui.registerMastheadButton({ id: 'ok', label: 'Fine', onClick() { throw new Error('click exploded') } }) } }` }
  const ids = ['broken-activate', 'broken-syntax', 'no-activate', 'long-label', 'taken-command', 'duplicate-command', 'missing-entry', 'default-export']
  backend.registry = [manifest('alpha', { styles: ['theme.css'], revision: 3 }), ...ids.map(id => manifest(id))]
  await changed()

  const failure = id => { assert.equal(plugins.status[id].state, 'failed', id); return plugins.status[id].error }
  assert.match(failure('broken-activate'), /activate exploded/)
  assert.match(failure('broken-syntax'), /Could not load index\.js/)
  assert.match(failure('no-activate'), /must export an activate\(api\) function/)
  assert.match(failure('long-label'), /at most three words/)
  assert.match(failure('taken-command'), /\/h1 already exists/)
  assert.match(failure('duplicate-command'), /\/word-count already exists/)
  assert.match(failure('missing-entry'), /Could not load index\.js/)
  assert.deepEqual(plugins.status['default-export'], { state: 'active', error: '' })

  // The failures did not disturb the healthy plugins or leave partial registrations.
  assert.deepEqual(plugins.status.alpha, { state: 'active', error: '' })
  assert.deepEqual(plugins.mastheadButtons.map(button => button.key), ['alpha:button:stats', 'default-export:button:ok'])
  assert.equal(hooks.countForPlugin('broken-activate'), 0)
  assert.equal(head.children.filter(node => node.dataset.pluginId === 'broken-activate').length, 0)
  assert.equal(await hooks.applyFilters('ai:prompt', 'Write'), 'Write [alpha]')

  // A failed plugin is not retried until it changes.
  const loads = imported.length
  await changed()
  assert.equal(imported.length, loads)
  sources['broken-activate'] = { 'index.js': 'export function activate() {}' }
  backend.registry = backend.registry.map(plugin => plugin.id === 'broken-activate' ? { ...plugin, revision: 2 } : plugin)
  await changed()
  assert.deepEqual(plugins.status['broken-activate'], { state: 'active', error: '' })

  // An error in a click handler is caught, shown as a toast and recorded on the plugin.
  plugins.runMastheadButton(plugins.mastheadButtons[1])
  assert.equal(plugins.status['default-export'].state, 'active')
  assert.match(plugins.status['default-export'].error, /Fine: click exploded/)
  assert.deepEqual(plugins.toasts.at(-1).failed, true)

  // A hook that throws is reported on its plugin while the pipeline continues.
  globalThis.__alpha.hooks.addFilter('markdown:beforeRender', () => { throw new Error('filter exploded') })
  assert.equal(hooks.applyFiltersSync('markdown:beforeRender', '# Title'), '# Title')
  assert.equal(hooks.applyFiltersSync('markdown:afterRender', '<h1>'), '<h1><alpha>')
  await flush()
  assert.match(plugins.status.alpha.error, /filter markdown:beforeRender: filter exploded/)
  assert.equal(plugins.status.alpha.state, 'active')
})

test('removing plugins from the registry unloads them all', async () => {
  take()
  backend.registry = []
  await changed()
  assert.deepEqual(take(), ['alpha:deactivate'])
  assert.deepEqual(counts(), none)
  assert.deepEqual(head.children, [])
  assert.deepEqual(pluginDocks(), [])
  assert.deepEqual(plugins.toasts, [])
  assert.deepEqual(Object.keys(plugins.status), [])
  assert.deepEqual(plugins.list, [])
  for (const id of ['alpha', 'default-export', 'broken-activate']) assert.equal(hooks.countForPlugin(id), 0)
})
