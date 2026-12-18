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
import { hostBridge } from './pluginHarness.mjs'

const root = fileURLToPath(new URL('..', import.meta.url))

// ---- A minimal DOM: enough for style tags, stylesheet links and panels. ----
class FakeElement {
  constructor(tag) {
    this.tagName = tag; this.dataset = {}; this.children = []; this.parent = null; this.textContent = ''
    const classes = new Set()
    this.classList = { contains: name => classes.has(name), toggle: (name, on) => void (on ? classes.add(name) : classes.delete(name)) }
  }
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
  querySelectorAll: selector => head.children.filter(node =>
    node.dataset[selector === '[data-theme-plugin]' ? 'themePlugin' : 'pluginId'] !== undefined),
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
const bindings = root + 'bindings/edzet/internal/desktop/'
for (const file of readdirSync(bindings)) {
  const source = readFileSync(bindings + file, 'utf8')
  for (const [, name, id] of source.matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
    methodNames.set(Number(id), file.replace('.ts', '') + '.' + name)
  }
}
const backend = { registry: [], settings: {}, documents: new Map(), updates: [], saved: [], listeners: new Map(),
  toolSyncs: [], toolAnswers: [] }
const handlers = {
  'pluginservice.ListPlugins': () => structuredClone(backend.registry),
  'pluginservice.GetPluginSettings': id => structuredClone(backend.settings[id] ?? {}),
  'pluginservice.SetPluginSettings': (id, data) => (backend.settings[id] = structuredClone(data)),
  'pluginservice.SyncPluginTools': tools => void backend.toolSyncs.push(structuredClone(tools)),
  'pluginservice.ResolvePluginToolCall': (callId, result, failure) => void backend.toolAnswers.push({ callId, result, failure }),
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
// A plugin's own calls arrive with its session token and are answered by the handlers above.
const host = hostBridge(handlers)
globalThis.__edzetCall = (id, sent) => {
  let name, args
  try {
    [name, ...args] = host.resolve(methodNames.get(id), sent)
  } catch (cause) {
    return Promise.reject(cause)
  }
  if (!handlers[name]) return Promise.reject(new Error('unstubbed binding ' + name))
  return Promise.resolve().then(() => handlers[name](...args))
}
globalThis.__edzetEvents = backend.listeners
const wailsRuntime = `
  export const Call = { ByID: (id, ...args) => globalThis.__edzetCall(id, args) }
  export const Create = new Proxy({}, { get: () => () => value => value })
  export class CancellablePromise extends Promise {}
  export const Browser = { OpenURL: async () => undefined }
  export const Events = { On(name, listener) {
    globalThis.__edzetEvents.set(name, listener)
    return () => globalThis.__edzetEvents.delete(name)
  } }
`

// ---- Plugin packages, served where the desktop app serves /edzet-plugins/. ----
const sources = {}
const imported = []
globalThis.__log = []
const servePlugins = {
  name: 'edzet-test-plugins',
  enforce: 'pre',
  resolveId(id) {
    if (id === '@wailsio/runtime') return '\0wails-runtime'
    if (id.startsWith('/edzet-plugins/')) return '\0' + id
  },
  load(id) {
    if (id === '\0wails-runtime') return wailsRuntime
    if (!id.startsWith('\0/edzet-plugins/')) return
    const [, pluginId, file] = /^\0\/edzet-plugins\/([^/]+)\/([^?]+)/.exec(id)
    imported.push(id.slice(1))
    if (sources[pluginId]?.[file] === undefined) throw new Error('404 ' + file)
    return sources[pluginId][file]
  },
}

function manifest(id, overrides = {}) {
  return { id, name: id.toUpperCase(), version: '1.0.0', description: '', author: '', entry: 'index.js', styles: [],
    permissions: ['editor:read', 'editor:write', 'workspace:read', 'workspace:write', 'media:read', 'media:write',
      'ai:tools', 'ai:hooks', 'ui:css', 'ui:chrome', 'storage'], source: 'local', repo: '', ref: '', commit: '', path: '/plugins/' + id, enabled: true,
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
  server = await createServer({ cacheDir: fileURLToPath(new URL('../node_modules/.vite-runtime', import.meta.url)), root, configFile: false, logLevel: 'silent', appType: 'custom',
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
  assert.match(imported[0], /^\/edzet-plugins\/alpha\/index\.js\?v=1-/)
  assert.deepEqual(counts(), { commands: 1, buttons: 1, panels: 1, selection: 1, exports: 1 })
  assert.equal(hooks.countForPlugin('alpha'), 7)
  assert.deepEqual(head.children.map(node => [node.tagName, node.dataset.pluginId]), [['link', 'alpha'], ['style', 'alpha']])
  assert.match(head.children[0].href, /^\/edzet-plugins\/alpha\/theme\.css\?v=1-/)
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

test('AI tools sync to the backend, answer tool calls and leave with their plugin', async () => {
  // The first sync replaced whatever catalog an earlier webview session left behind.
  assert.deepEqual(backend.toolSyncs[0], [])
  const callTool = async (callId, name, args, pluginId = 'toolbox') => {
    backend.listeners.get('plugins:tool_call')({ data: { callId, pluginId, name, arguments: args } })
    await flush()
    return backend.toolAnswers.find(answer => answer.callId === callId)
  }
  sources.toolbox = { 'index.js': `
    export function activate(api) {
      globalThis.__toolbox = api
      globalThis.__toolErrors = []
      const attempt = tool => { try { api.ai.registerTool(tool) } catch (cause) { globalThis.__toolErrors.push(cause.message) } }
      api.ai.registerTool({ name: 'count_words', description: '  Count the words   in a text. ',
        inputSchema: { type: 'object', properties: { text: { type: 'string' } }, required: ['text'] },
        execute: async args => ({ words: String(args.text ?? '').split(/\\s+/).filter(Boolean).length, plugin: api.plugin.id }) })
      api.ai.registerTool({ name: 'explode', description: 'Always fails', execute() { throw new Error('boom') } })
      api.ai.registerTool({ name: 'nothing', description: 'Returns nothing', execute() {} })
      globalThis.__dropTemporary = api.ai.registerTool({ name: 'temporary', description: 'Removed by its plugin', execute: () => 1 })
      attempt({ name: 'Bad-Name', description: 'x', execute() {} })
      attempt({ name: 'count_words', description: 'Registered twice', execute() {} })
      attempt({ name: 'no_description', execute() {} })
      attempt({ name: 'no_handler', description: 'x' })
      attempt({ name: 'bad_schema', description: 'x', inputSchema: [], execute() {} })
    }
  ` }
  backend.registry = [manifest('toolbox')]
  await changed()
  await flush()

  assert.deepEqual(plugins.status.toolbox, { state: 'active', error: '' })
  assert.deepEqual(plugins.aiTools.map(tool => tool.name), ['count_words', 'explode', 'nothing', 'temporary'])
  assert.equal(globalThis.__toolErrors.length, 5)
  assert.match(globalThis.__toolErrors[0], /lowercase letter/)
  assert.match(globalThis.__toolErrors[1], /already registered/)
  assert.match(globalThis.__toolErrors[4], /JSON Schema object/)
  assert.deepEqual(backend.toolSyncs.at(-1), [
    { pluginId: 'toolbox', name: 'count_words', description: 'Count the words in a text.',
      inputSchema: { type: 'object', properties: { text: { type: 'string' } }, required: ['text'] } },
    { pluginId: 'toolbox', name: 'explode', description: 'Always fails', inputSchema: { type: 'object', properties: {} } },
    { pluginId: 'toolbox', name: 'nothing', description: 'Returns nothing', inputSchema: { type: 'object', properties: {} } },
    { pluginId: 'toolbox', name: 'temporary', description: 'Removed by its plugin', inputSchema: { type: 'object', properties: {} } },
  ])

  // A call from an MCP client runs execute(args) and answers with its JSON result.
  assert.deepEqual(await callTool('call-1', 'count_words', { text: 'one two  three' }),
    { callId: 'call-1', result: '{"words":3,"plugin":"toolbox"}', failure: '' })
  assert.deepEqual(await callTool('call-2', 'count_words', null), { callId: 'call-2', result: '{"words":0,"plugin":"toolbox"}', failure: '' })
  assert.deepEqual(await callTool('call-3', 'nothing', {}), { callId: 'call-3', result: 'null', failure: '' })
  // A failing tool reports its error to the caller and on the plugin, and nothing else breaks.
  assert.deepEqual(await callTool('call-4', 'explode', {}), { callId: 'call-4', result: '', failure: 'boom' })
  assert.deepEqual(plugins.status.toolbox, { state: 'active', error: 'explode: boom' })
  assert.match((await callTool('call-5', 'missing', {})).failure, /not registered/)
  assert.match((await callTool('call-6', 'count_words', {}, 'alpha')).failure, /not registered/)

  // A tool's own disposer removes it and updates the backend catalog.
  const syncs = backend.toolSyncs.length
  globalThis.__dropTemporary()
  globalThis.__dropTemporary()
  await flush()
  assert.deepEqual(plugins.aiTools.map(tool => tool.name), ['count_words', 'explode', 'nothing'])
  assert.equal(backend.toolSyncs.length, syncs + 1)
  assert.deepEqual(backend.toolSyncs.at(-1).map(tool => tool.name), ['count_words', 'explode', 'nothing'])

  // A reload request without a plugin id, as edzet_reload_plugins sends, loads every plugin afresh.
  const loads = () => imported.filter(url => url.includes('/toolbox/index.js')).length
  const before = loads()
  backend.listeners.get('plugins:changed')({ data: { operation: 'reload', pluginId: '' } })
  await plugins.sync()
  await flush()
  assert.equal(loads(), before + 1)
  assert.deepEqual(plugins.aiTools.map(tool => tool.name), ['count_words', 'explode', 'nothing', 'temporary'])
  assert.equal(backend.toolSyncs.at(-1).length, 4)

  // Disabling the plugin unregisters its tools everywhere.
  backend.registry = [manifest('toolbox', { enabled: false, revision: 2 })]
  await changed()
  await flush()
  assert.deepEqual(plugins.aiTools, [])
  assert.deepEqual(backend.toolSyncs.at(-1), [])
  assert.match((await callTool('call-7', 'count_words', { text: 'late' })).failure, /not registered/)
  assert.throws(() => globalThis.__toolbox.ai.registerTool({ name: 'late', description: 'x', execute() {} }), /not active/)
})

test('a plugin created over MCP loads live and announces itself', async () => {
  sources.fresh = { 'index.js': `export function activate(api) { api.ai.registerTool({ name: 'ping', description: 'Replies pong', execute: () => 'pong' }) }` }
  backend.registry = [manifest('fresh', { source: 'custom', name: 'Fresh Idea' })]
  backend.listeners.get('plugins:changed')({ data: { operation: 'create', pluginId: 'fresh' } })
  await plugins.sync()
  await flush()
  assert.deepEqual(plugins.status.fresh, { state: 'active', error: '' })
  assert.deepEqual(plugins.toasts.map(toast => [toast.source, toast.failed]), [['Fresh Idea', false]])
  assert.match(plugins.toasts[0].message, /New plugin added/)
  assert.deepEqual(backend.toolSyncs.at(-1).map(tool => tool.pluginId + '/' + tool.name), ['fresh/ping'])

  backend.registry = []
  await changed()
  await flush()
  assert.deepEqual(plugins.aiTools, [])
  assert.deepEqual(backend.toolSyncs.at(-1), [])
})

test('a rejected tool sync is shown on the plugin and not retried forever', async () => {
  sources.noisy = { 'index.js': `export function activate(api) { api.ai.registerTool({ name: 'ping', description: 'Replies pong', execute: () => 'pong' }) }` }
  const original = handlers['pluginservice.SyncPluginTools']
  let attempts = 0
  handlers['pluginservice.SyncPluginTools'] = () => { attempts++; throw new Error('plugin tools rejected, the other 0 registered: noisy/ping: nope') }
  const quiet = console.error
  console.error = () => undefined
  try {
    backend.registry = [manifest('noisy')]
    backend.listeners.get('plugins:changed')({ data: { operation: 'create', pluginId: 'noisy' } })
    await plugins.sync()
    await flush()
    assert.ok(attempts >= 1)
    assert.ok(plugins.logs.noisy.some(entry => entry.level === 'error' && /Sharing tools with AI chat failed.*rejected/.test(entry.message)))
    assert.match(plugins.status.noisy.error, /Sharing tools with AI chat failed/)
    const seen = attempts
    await plugins.sync()
    await flush()
    assert.equal(attempts, seen, 'a validation rejection is not retried until the tools change')
  } finally {
    console.error = quiet
    handlers['pluginservice.SyncPluginTools'] = original
    backend.registry = []
    await changed()
    await flush()
  }
})

test('the built-in starter plugins work against the real plugin API', async () => {
  const bundled = new URL('../../internal/plugins/bundled/', import.meta.url)
  const ids = ['callouts', 'editorial-theme', 'html-design', 'reading-stats', 'toc-generator']
  backend.registry = ids.map(id => {
    const declared = JSON.parse(readFileSync(new URL(id + '/edzet-plugin.json', bundled), 'utf8'))
    assert.equal(declared.id, id)
    sources[id] = { [declared.entry]: readFileSync(new URL(id + '/' + declared.entry, bundled), 'utf8') }
    for (const style of declared.styles ?? []) sources[id][style] = readFileSync(new URL(id + '/' + style, bundled), 'utf8')
    return manifest(id, { name: declared.name, version: declared.version, styles: declared.styles ?? [], source: 'bundled', path: '',
      permissions: declared.permissions, kind: declared.kind, theme: declared.theme })
  })
  await changed()
  await flush()
  for (const id of ids) assert.deepEqual(plugins.status[id], { state: 'active', error: '' }, id)
  assert.deepEqual(plugins.slashCommands.map(command => command.token).sort(), ['callout', 'reading-time', 'stats', 'tip', 'toc', 'warning'])
  assert.deepEqual(plugins.aiTools.map(tool => tool.pluginId + '/' + tool.name).sort(), ['reading-stats/reading_stats', 'toc-generator/generate_toc'])
  assert.deepEqual(backend.toolSyncs.at(-1).map(tool => tool.name).sort(), ['generate_toc', 'reading_stats'])
  assert.deepEqual(plugins.panels.map(panel => panel.dockId), ['plugin:reading-stats:stats'])
  const callTool = async (callId, pluginId, name, args) => {
    backend.listeners.get('plugins:tool_call')({ data: { callId, pluginId, name, arguments: args } })
    await flush()
    const answer = backend.toolAnswers.find(item => item.callId === callId)
    return answer.failure ? answer : JSON.parse(answer.result)
  }

  // Callouts: a marked blockquote becomes a card and a plain one is left alone.
  const render = html => hooks.applyFiltersSync('markdown:afterRender', html, { direction: 'auto', document: true })
  assert.equal(render('<blockquote dir="auto">\n<p dir="auto">[!WARNING]<br>Back up first.</p>\n</blockquote>\n'),
    '<blockquote dir="auto" class="fd-callout fd-callout-warning"><p class="fd-callout-title" dir="ltr">Warning</p>' +
    '<p dir="auto">Back up first.</p>\n</blockquote>\n')
  assert.equal(render('<blockquote>\n<p>[!tip]\nUse /toc.</p>\n</blockquote>'),
    '<blockquote class="fd-callout fd-callout-tip"><p class="fd-callout-title" dir="ltr">Tip</p><p>Use /toc.</p>\n</blockquote>')
  assert.equal(render('<blockquote>\n<p>[!NOTE]</p>\n<p>Later paragraph.</p>\n</blockquote>'),
    '<blockquote class="fd-callout fd-callout-note"><p class="fd-callout-title" dir="ltr">Note</p>\n<p>Later paragraph.</p>\n</blockquote>')
  const plain = '<blockquote>\n<p>An ordinary quote [!NOTE] inside.</p>\n</blockquote>'
  assert.equal(render(plain), plain)
  assert.ok(head.children.some(node => node.tagName === 'style' && node.dataset.pluginId === 'callouts' && node.textContent.includes('.fd-callout')))

  // Editorial Theme: its publication CSS goes under the saved design and passes the CSS sanitizer's rules.
  const css = await hooks.applyFilters('html:css', 'h1 { color: red }', { documentId: 'doc-toc', purpose: 'preview' })
  assert.match(css, /Editorial Theme/)
  assert.ok(css.endsWith('h1 { color: red }'))
  assert.doesNotMatch(css, /[<\\]|url\(|@import/)
  assert.ok(head.children.some(node => node.tagName === 'link' && /\/editorial-theme\/styles\.css/.test(node.href)))

  // Reading stats and the table of contents work on the open document.
  assert.equal(await editor.open(null), true)
  assert.match((await callTool('b-0', 'toc-generator', 'generate_toc', {})).failure, /No document is open/)
  backend.documents.set('doc-toc', { id: 'doc-toc', version: 1, createdAt: 'c', updatedAt: 'u', deletedAt: null, customTypeId: null,
    projectId: 'p', folderId: null, kind: 'note', title: 'Guide', styleId: null, position: 0,
    body: '# Guide\n\nIntro words here.\n\n## Setup\n\n```\n# not a heading\n```\n\n### Install **now**\n\n## Usage\n' })
  assert.equal(await editor.open('doc-toc'), true)
  await flush()

  const panel = plugins.panels[0]
  const container = new FakeElement('div')
  const cleanupPanel = plugins.renderPanel(panel, container)
  const [time, grid] = container.children[0].children
  assert.equal(time.textContent, '1 min read')
  assert.deepEqual(grid.children.map(cell => cell.children.map(node => node.textContent)),
    [['11', 'Words'], ['56', 'Characters'], ['6', 'Paragraphs'], ['6', 'Sentences']])

  const stats = await callTool('b-1', 'reading-stats', 'reading_stats', {})
  assert.deepEqual({ id: stats.documentId, title: stats.title, words: stats.words, minutes: stats.readingMinutes },
    { id: 'doc-toc', title: 'Guide', words: 11, minutes: 1 })
  // Counting is Edzet's (api.editor.getStats), and works on any document by id as well as the open one.
  assert.equal(stats.wordsPerMinute, 200)
  backend.documents.set('doc-other', { id: 'doc-other', version: 1, createdAt: 'c', updatedAt: 'u', deletedAt: null, customTypeId: null,
    projectId: 'p', folderId: null, kind: 'note', title: 'Other', styleId: null, position: 1,
    body: 'One two three four five.' })
  const otherStats = await callTool('b-2', 'reading-stats', 'reading_stats', { documentId: 'doc-other' })
  assert.deepEqual({ id: otherStats.documentId, title: otherStats.title, words: otherStats.words, minutes: otherStats.readingMinutes },
    { id: 'doc-other', title: 'Other', words: 5, minutes: 1 })
  assert.match((await callTool('b-2b', 'reading-stats', 'reading_stats', { documentId: 'doc-missing' })).failure, /Document not found/)

  // Its status bar item shows the same count and opens the panel.
  const readingStatus = plugins.statusItems.find(item => item.key === 'reading-stats:status:status')
  assert.ok(readingStatus)
  assert.equal(readingStatus.align, 'left')
  assert.equal(plugins.isVisible(readingStatus), true)
  assert.equal(readingStatus.text, '11 words · 1 min read')

  // HTML Design registers the HTML view and the Design inline action through the generic API.
  const htmlView = plugins.documentViews.find(view => view.key === 'html-design:view:html')
  assert.deepEqual({ label: htmlView.label, icon: htmlView.icon, mode: htmlView.mode }, { label: 'HTML', icon: 'Palette', mode: 'replace' })
  assert.equal(plugins.isVisible(htmlView), true)
  const designAction = plugins.inlineActions.find(entry => entry.key === 'html-design:inline:design')
  assert.deepEqual({ label: designAction.label, scope: designAction.scope }, { label: 'Design', scope: 'both' })
  assert.equal(await plugins.runInlineAction(designAction, { text: '', selection: null, document: null, instruction: '' }), null)
  assert.equal(plugins.activeDocumentViewId, 'html-design:view:html')
  plugins.openDocumentView(null)

  const toc = '## Contents\n\n- Setup\n  - Install now\n- Usage\n'
  const listed = await callTool('b-3', 'toc-generator', 'generate_toc', {})
  assert.equal(listed.markdown, toc)
  assert.equal(listed.inserted, false)
  assert.deepEqual(listed.headings, [{ level: 2, text: 'Setup' }, { level: 3, text: 'Install now' }, { level: 2, text: 'Usage' }])
  assert.equal((await callTool('b-4', 'toc-generator', 'generate_toc', { maxDepth: 2 })).markdown, '## Contents\n\n- Setup\n- Usage\n')
  assert.equal((await callTool('b-5', 'toc-generator', 'generate_toc', { insert: true })).inserted, true)
  const placed = editor.draft.document.body
  assert.ok(placed.startsWith('# Guide\n\n' + toc + '\nIntro words here.\n\n## Setup'), placed)
  // Generating again refreshes the section in place instead of adding a second one.
  assert.equal((await callTool('b-6', 'toc-generator', 'generate_toc', { insert: true, title: 'Contents' })).inserted, true)
  assert.equal(editor.draft.document.body, placed)

  // Slash commands insert at the caret, which is the end of the text without a canvas.
  plugins.runSlashCommand(plugins.slashCommands.find(command => command.token === 'warning'))
  assert.ok(editor.draft.document.body.endsWith('\n\n> [!WARNING]\n> '))
  plugins.runSlashCommand(plugins.slashCommands.find(command => command.token === 'stats'))
  assert.match(plugins.toasts.at(-1).message, /^\d+ words · 1 min read$/)

  // The panel follows edits (debounced 150ms on document:change) and clears immediately when the document closes.
  editor.editDocument({ body: '' })
  await new Promise(resolve => startTimer(resolve, 200))
  await flush()
  assert.equal(time.textContent, 'Start writing')
  assert.equal(await editor.open(null), true)
  await flush()
  assert.equal(time.textContent, 'Open a document to see stats')
  assert.equal(container.children[0].classList.contains('reading-stats-empty'), true)
  // The empty state is one calm line, not a grid of placeholder values.
  assert.equal(container.children[0].children[1].hidden, true)
  cleanupPanel()

  backend.registry = []
  await changed()
  await flush()
  assert.deepEqual(counts(), none)
  assert.deepEqual(plugins.aiTools, [])
  assert.deepEqual(head.children, [])
  for (const id of ids) assert.equal(hooks.countForPlugin(id), 0)
})

test('HTML Design shows only while its built-in plugin is enabled and keeps the saved design', async () => {
  const { htmlDesign, designEnabledIn, exportCSS, designPDFFormat } = await server.ssrLoadModule('/src/lib/htmlDesign/feature.svelte.ts')
  const bundled = new URL('../../internal/plugins/bundled/', import.meta.url)
  const register = (id, enabled) => {
    const declared = JSON.parse(readFileSync(new URL(id + '/edzet-plugin.json', bundled), 'utf8'))
    sources[id] = { [declared.entry]: readFileSync(new URL(id + '/' + declared.entry, bundled), 'utf8') }
    for (const style of declared.styles ?? []) sources[id][style] = readFileSync(new URL(id + '/' + style, bundled), 'utf8')
    return manifest(id, { name: declared.name, styles: declared.styles ?? [], source: 'bundled', path: '', enabled,
      permissions: declared.permissions, kind: declared.kind, theme: declared.theme })
  }
  assert.equal(designEnabledIn([]), false)
  assert.equal(designEnabledIn([{ id: 'html-design', enabled: true, error: 'broken manifest' }]), false)
  assert.equal(designPDFFormat.id, 'html_pdf')
  const document = { id: 'doc-design', htmlCss: 'main { color: teal; }' }

  // Enabled: the saved design is the base, and plugins extend it.
  backend.registry = [register('html-design', true), register('editorial-theme', true)]
  await changed()
  await flush()
  assert.deepEqual(plugins.status['html-design'], { state: 'active', error: '' })
  assert.equal(htmlDesign.enabled, true)
  const designed = await exportCSS('html', document)
  assert.match(designed, /Editorial Theme/)
  assert.ok(designed.endsWith('main { color: teal; }'))
  assert.equal(await exportCSS('markdown', document), null)

  // Disabled: no HTML Design, and exports never fall back to the saved design.
  backend.registry = [register('html-design', false), register('editorial-theme', true)]
  await changed()
  await flush()
  assert.equal(htmlDesign.enabled, false)
  assert.equal(plugins.status['html-design'], undefined)
  // editorial-theme's html:css never leaks into plain HTML exports.
  assert.equal(await exportCSS('html', document), '')
  assert.equal(await exportCSS('html_pdf', document), '')
  assert.equal(plugins.documentViews.some(view => view.pluginId === 'html-design'), false)
  assert.equal(plugins.inlineActions.some(entry => entry.pluginId === 'html-design'), false)
  backend.registry = [register('html-design', false)]
  await changed()
  assert.equal(await exportCSS('html', document), '')

  // Enabled again: the untouched saved design is back.
  backend.registry = [register('html-design', true)]
  await changed()
  await flush()
  assert.equal(htmlDesign.enabled, true)
  assert.equal(document.htmlCss, 'main { color: teal; }')
  assert.equal(htmlDesign.view?.key, 'html-design:view:html')
  htmlDesign.view && plugins.openDocumentView(htmlDesign.view.key)
  assert.equal(htmlDesign.open, true)

  backend.registry = []
  await changed()
  await flush()
  assert.equal(htmlDesign.enabled, false)
  // Unloading removes the view, closes it and drops the inline action.
  assert.equal(htmlDesign.view, undefined)
  assert.equal(htmlDesign.open, false)
  assert.equal(plugins.activeDocumentViewId, null)
  assert.equal(plugins.inlineActions.some(entry => entry.pluginId === 'html-design'), false)
})
