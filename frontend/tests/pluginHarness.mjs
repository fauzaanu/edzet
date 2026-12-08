// A headless stand-in for the webview and the desktop backend, shared by the
// plugin tests. The real runtime, stores and generated bindings load through
// Vite's SSR loader. Nothing listens on a port and no window opens.
import { readdirSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { svelte } from '@sveltejs/vite-plugin-svelte'
import { createServer } from 'vite'

const root = fileURLToPath(new URL('..', import.meta.url))

export const ALL = ['editor:read', 'editor:write', 'workspace:read', 'workspace:write', 'media:read', 'media:write',
  'ai:tools', 'ai:hooks', 'ui:css', 'ui:chrome', 'storage', 'network']

export function manifest(id, overrides = {}) {
  return { id, name: id.toUpperCase(), version: '1.0.0', description: '', author: '', entry: 'index.js', styles: [],
    permissions: ALL, source: 'local', repo: '', ref: '', commit: '', path: '/plugins/' + id, enabled: true,
    installedAt: '', updatedAt: '', revision: 1, error: '', ...overrides }
}

class FakeElement {
  constructor(tag) { this.tagName = tag; this.dataset = {}; this.children = []; this.parent = null; this.textContent = '' }
  append(...nodes) { for (const node of nodes) { node.parent = this; this.children.push(node) } }
  remove() {
    if (this.parent) this.parent.children = this.parent.children.filter(child => child !== this)
    this.parent = null
  }
  getAttribute(name) { return name === 'data-plugin-id' ? this.dataset.pluginId ?? null : null }
}

export async function startHarness(name) {
  const head = new FakeElement('head')
  globalThis.document = { head, createElement: tag => new FakeElement(tag),
    querySelectorAll: selector => head.children.filter(node =>
      node.dataset[selector === '[data-theme-plugin]' ? 'themePlugin' : 'pluginId'] !== undefined) }
  const stored = new Map()
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem: key => stored.get(key) ?? null, setItem: (key, value) => void stored.set(key, String(value)),
    removeItem: key => void stored.delete(key) } })
  globalThis.CSS = { supports: () => true }
  globalThis.FileReader = class {
    readAsDataURL(blob) {
      void blob.arrayBuffer().then(buffer => {
        this.result = 'data:application/octet-stream;base64,' + Buffer.from(buffer).toString('base64')
        this.onload()
      })
    }
  }
  const startTimer = globalThis.setTimeout
  globalThis.setTimeout = (...args) => { const timer = startTimer(...args); timer.unref?.(); return timer }

  const methodNames = new Map()
  const bindings = root + 'bindings/edzet/internal/desktop/'
  for (const file of readdirSync(bindings)) {
    for (const [, method, id] of readFileSync(bindings + file, 'utf8').matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
      methodNames.set(Number(id), file.replace('.ts', '') + '.' + method)
    }
  }
  const backend = { registry: [], global: {}, vault: {}, files: {}, calls: [], handlers: {}, listeners: new Map(), documents: new Map() }
  const patch = (target, values) => {
    for (const [key, value] of Object.entries(values)) {
      if (value === null) delete target[key]
      else target[key] = value
    }
    return { ...target }
  }
  const store = (id, scope) => (backend[scope] [id] ??= {})
  Object.assign(backend.handlers, {
    'pluginservice.ListPlugins': () => structuredClone(backend.registry),
    'pluginservice.SyncPluginTools': () => undefined,
    'pluginservice.ResolvePluginToolCall': () => undefined,
    'pluginservice.GetPluginSettings': id => ({ ...store(id, 'global') }),
    'pluginservice.SetPluginSettings': (id, data) => (backend.global[id] = { ...data }),
    'pluginservice.GetScopedPluginSettings': (id, scope) => ({ ...store(id, scope) }),
    'pluginservice.PatchPluginSettings': (id, values, scope) => patch(store(id, scope), values),
    'pluginservice.ResetPluginSettings': (id, scope) => void delete backend[scope][id],
    'pluginservice.ReadPluginFile': (id, path) => backend.files[id][path],
    'pluginservice.ReloadPlugin': id => {
      for (const plugin of backend.registry) if (!id || plugin.id === id) plugin.revision++
      return {}
    },
    'pluginservice.ListDocumentKinds': () => backend.registry.filter(p => p.enabled).flatMap(p => p.documentKinds ?? []),
    'writingservice.GetDocument': id => structuredClone(backend.documents.get(id)),
  })
  globalThis.__edzetCall = (id, args) => {
    const method = methodNames.get(id)
    backend.calls.push([method, ...args])
    if (!backend.handlers[method]) return Promise.reject(new Error('unstubbed binding ' + method))
    return Promise.resolve().then(() => backend.handlers[method](...args))
  }
  globalThis.__edzetEvents = backend.listeners
  const wails = `
    export const Call = { ByID: (id, ...args) => globalThis.__edzetCall(id, args) }
    export const Create = new Proxy({}, { get: () => () => value => value })
    export class CancellablePromise extends Promise {}
    export const Browser = { OpenURL: async () => undefined }
    export const Events = { On(name, listener) { globalThis.__edzetEvents.set(name, listener); return () => {} } }
  `
  const sources = {}
  const server = await createServer({ root, configFile: false, logLevel: 'silent', appType: 'custom',
    cacheDir: root + 'node_modules/.vite-' + name,
    server: { middlewareMode: true, hmr: false, ws: false, watch: null }, optimizeDeps: { noDiscovery: true },
    ssr: { noExternal: ['@wailsio/runtime'] },
    plugins: [{ name: 'edzet-test-plugins', enforce: 'pre',
      resolveId(id) {
        if (id === '@wailsio/runtime') return '\0wails-runtime'
        if (id.startsWith('/edzet-plugins/')) return '\0' + id
      },
      load(id) {
        if (id === '\0wails-runtime') return wails
        if (!id.startsWith('\0/edzet-plugins/')) return
        const [, plugin, file] = /^\0\/edzet-plugins\/([^/]+)\/([^?]+)/.exec(id)
        return sources[plugin]?.[file]
      } }, svelte()] })
  const load = path => server.ssrLoadModule(path)
  const { plugins } = await load('/src/lib/plugins/runtime.svelte.ts')
  const { hooks } = await load('/src/lib/plugins/core.svelte.ts')
  const { editor } = await load('/src/lib/stores/editor.svelte.ts')
  const flush = async (turns = 8) => { for (let i = 0; i < turns; i++) await new Promise(resolve => setImmediate(resolve)) }
  const use = async (...entries) => { backend.registry = entries; await plugins.sync(); await flush() }
  return { backend, sources, head, server, load, plugins, hooks, editor, flush, use }
}

export function documentRecord(id, overrides = {}) {
  return { id, version: 1, createdAt: 'c', updatedAt: 'u', deletedAt: null, customTypeId: null, projectId: 'p', folderId: null,
    kind: 'note', title: 'Draft', body: '# Title\n\nHello world.', styleId: null, position: 0, ...overrides }
}
