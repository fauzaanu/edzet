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

/**
 * Stands in for Go's plugin sessions and PluginHostService. It adds the
 * session handlers, and `resolve` turns a host call (session token first)
 * into the core binding with the same effect, with the plugin id taken from
 * the session the way Go takes it. Tests can therefore stub one set of
 * handlers for both the Plugins view's calls and a plugin's own.
 */
export function hostBridge(handlers) {
  const sessions = new Map()
  let issued = 0
  handlers['pluginservice.IssuePluginSession'] ??= id => {
    const token = 'session-' + (++issued) + '-' + id
    sessions.set(token, id)
    return token
  }
  handlers['pluginservice.RevokePluginSession'] ??= token => void sessions.delete(token)
  handlers['pluginservice.GetSafeMode'] ??= () => ({ active: false, reason: '' })
  handlers['pluginservice.MarkBootHealthy'] ??= () => undefined
  const routes = {
    ...Object.fromEntries(['RegisterFileFormat', 'UnregisterFileFormat', 'CreateVaultFile', 'ReadVaultFile', 'SaveVaultFile',
      'MoveVaultFile', 'DeleteVaultFile'].map(name => [name, (id, ...rest) => ['pluginhostservice.' + name, id, ...rest]])),
    GetSettings: (id, scope) => !scope || scope === 'global' ? ['pluginservice.GetPluginSettings', id]
      : ['pluginservice.GetScopedPluginSettings', id, scope],
    SetSettings: (id, data) => ['pluginservice.SetPluginSettings', id, data],
    PatchSettings: (id, patch, scope) => ['pluginservice.PatchPluginSettings', id, patch, scope],
    ResetSettings: (id, scope) => ['pluginservice.ResetPluginSettings', id, scope],
    GetDocumentMeta: (id, documentId) => ['writingservice.GetDocumentMeta', documentId, id],
    SetDocumentMeta: (id, documentId, data) => ['writingservice.SetDocumentMeta', documentId, id, data],
    ImportDocument: (id, folderId, title, content, kind, meta) =>
      ['writingservice.ImportPluginDocument', folderId, title, content, kind, meta ? { [id]: meta } : null],
    ListDocumentKinds: () => ['pluginservice.ListDocumentKinds'],
    ListFolders: (_id, projectId) => ['workspaceservice.ListFolders', projectId, null],
    GetFolder: (_id, ...rest) => ['workspaceservice.GetFolder', ...rest],
    CreateFolder: (_id, ...rest) => ['workspaceservice.CreateFolder', ...rest],
    UpdateFolder: (_id, ...rest) => ['workspaceservice.UpdateFolder', ...rest],
    ListMedia: () => ['workspaceservice.ListMedia'],
    ImportMediaBytes: (_id, ...rest) => ['workspaceservice.ImportMediaBytes', ...rest],
    // A plugin's own delete never forces.
    DeleteMedia: (_id, path) => ['workspaceservice.DeleteMedia', path, false],
    ListTemplates: (_id, ...rest) => ['libraryservice.ListTemplates', ...rest],
    // Secrets, links and sign-in keep the plugin id that Go takes from the session.
    GetSecret: (id, key) => ['pluginhostservice.GetSecret', id, key],
    SetSecret: (id, key, value) => ['pluginhostservice.SetSecret', id, key, value],
    DeleteSecret: (id, key) => ['pluginhostservice.DeleteSecret', id, key],
    HasSecret: (id, key) => ['pluginhostservice.HasSecret', id, key],
    ListSecretKeys: id => ['pluginhostservice.ListSecretKeys', id],
    OpenExternal: (id, url) => ['pluginhostservice.OpenExternal', id, url],
    // Plugin data keeps the plugin id too: it picks the folder.
    ...Object.fromEntries(['DataStat', 'DataList', 'DataMkdir', 'DataRemove', 'DataRename', 'DataUsage',
      'DBQuery', 'DBExec', 'DBTransaction', 'DBMigrate', 'DBInfo', 'DBClose', 'RuntimeStatus', 'RunScript'].map(name =>
      [name, (id, ...rest) => ['pluginhostservice.' + name, id, ...rest]])),
    // The vault index and filtered search exist only on the plugin host.
    ...Object.fromEntries(['QueryIndex', 'GetLinks', 'GetTags', 'GetTasks', 'SearchDocuments'].map(name =>
      [name, (id, ...rest) => ['pluginhostservice.' + name, id, ...rest]])),
    OAuthAuthorize: (id, request) => ['pluginhostservice.OAuthAuthorize', id, request],
    ApplyTemplate: (_id, ...rest) => ['libraryservice.ApplyTemplate', ...rest],
  }
  return {
    sessions,
    /** The core call a binding call stands for, or the call itself. Throws for a token that is no session. */
    resolve(method, args) {
      if (!method?.startsWith('pluginhostservice.')) return [method, ...args]
      const [token, ...rest] = args
      const id = sessions.get(token)
      if (!id) throw new Error('plugin session is not valid')
      const name = method.slice('pluginhostservice.'.length)
      return routes[name] ? routes[name](id, ...rest) : ['writingservice.' + name, ...rest]
    },
  }
}

class FakeElement {
  constructor(tag) { this.tagName = tag; this.dataset = {}; this.children = []; this.parent = null; this.textContent = '' }
  append(...nodes) { for (const node of nodes) { node.parent = this; this.children.push(node) } }
  remove() {
    if (this.parent) this.parent.children = this.parent.children.filter(child => child !== this)
    this.parent = null
  }
  replaceChildren(...nodes) { for (const child of [...this.children]) child.remove(); this.append(...nodes) }
  focus() {}
  getAttribute(name) { return name === 'data-plugin-id' ? this.dataset.pluginId ?? null : null }
}

/** A detached element for a plugin to render into, as the page and settings hosts hand one over. */
export const container = (tag = 'div') => new FakeElement(tag)

/** `storage` seeds localStorage before any store loads, such as the workspace mode Edzet closed on. */
export async function startHarness(name, { storage = {} } = {}) {
  const head = new FakeElement('head')
  globalThis.document = { head, createElement: tag => new FakeElement(tag),
    querySelectorAll: selector => head.children.filter(node =>
      node.dataset[selector === '[data-theme-plugin]' ? 'themePlugin' : 'pluginId'] !== undefined) }
  const stored = new Map(Object.entries(storage))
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

  // Plugin network I/O goes through fetch to /edzet-plugin-io/. The runtime
  // takes fetch when it loads, so the stand-in is in place before that.
  const realFetch = globalThis.fetch
  globalThis.fetch = (url, init) => String(url).includes('/edzet-plugin-io/data/')
    ? Promise.resolve().then(() => backend.dataFetch(String(url), init))
    : String(url).includes('/edzet-plugin-io/')
      ? Promise.resolve().then(() => backend.netFetch(String(url), init)) : realFetch(url, init)

  const methodNames = new Map()
  const bindings = root + 'bindings/edzet/internal/desktop/'
  for (const file of readdirSync(bindings)) {
    for (const [, method, id] of readFileSync(bindings + file, 'utf8').matchAll(/export function (\w+)\([^]*?\$Call\.ByID\((\d+)/g)) {
      methodNames.set(Number(id), file.replace('.ts', '') + '.' + method)
    }
  }
  // calls records what reached the backend, with a plugin's host calls shown as the core call they stand for.
  // hostCalls records those host calls as sent: the method and the session token, never a plugin id.
  const backend = { registry: [], global: {}, vault: {}, files: {}, calls: [], hostCalls: [], handlers: {}, listeners: new Map(),
    documents: new Map(), secrets: {}, netFetch: () => { throw new Error('unstubbed plugin network call') },
    // Plugin data stands in for Go's DataStore: one Map of path to bytes per scope and plugin.
    data: { global: {}, vault: {} }, dataRequests: [], uploads: new Map(), dataQuota: 64 * 1024 * 1024 }
  const files = (scope, id) => {
    if (scope !== 'global' && scope !== 'vault') throw Object.assign(new Error('the data scope must be "vault" or "global"'), { status: 400, code: 'invalid_path' })
    return (backend.data[scope][id] ??= new Map())
  }
  const checkPath = path => {
    if (!path || path.startsWith('/') || /[\\\0]/.test(path) || path.split('/').some(part => !part || part === '.' || part === '..')) {
      throw Object.assign(new Error('the data path is not allowed'), { status: 400, code: 'invalid_path' })
    }
    return path
  }
  const entry = (path, bytes) => ({ path, isDir: false, size: bytes.length, modifiedAt: '2026-01-01T00:00:00Z' })
  const used = store => [...store.values()].reduce((sum, bytes) => sum + bytes.length, 0)
  const saveData = (scope, id, path, bytes) => {
    const target = files(scope, id)
    if (used(target) - (target.get(path)?.length ?? 0) + bytes.length > backend.dataQuota) {
      throw Object.assign(new Error("this plugin's storage is full"), { status: 413, code: 'quota_exceeded' })
    }
    target.set(path, bytes)
    return entry(path, bytes)
  }
  const reply = (body, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
  backend.dataFetch = async (url, init = {}) => {
    const parsed = new URL(url, 'http://edzet.test')
    const token = init.headers?.['X-Edzet-Plugin-Session']
    const id = backend.sessions.get(token)
    const request = { method: init.method ?? 'GET', url, token, id, range: init.headers?.Range }
    backend.dataRequests.push(request)
    try {
      if (!id) throw Object.assign(new Error('plugin session is not valid'), { status: 401, code: 'unauthorized' })
      if (!backend.registry.find(plugin => plugin.id === id)?.permissions.includes('storage')) {
        throw Object.assign(new Error('plugin ' + id + ' needs the "storage" permission'), { status: 403, code: 'forbidden' })
      }
      const [scope, ...rest] = decodeURIComponent(parsed.pathname.split('/edzet-plugin-io/data/')[1]).split('/')
      const path = checkPath(rest.join('/'))
      const target = files(scope, id)
      const upload = parsed.searchParams.get('upload')
      const body = init.body === undefined ? new Uint8Array(0)
        : new Uint8Array(await new Response(init.body).arrayBuffer())
      request.bytes = body.length
      if (upload && upload !== 'start') {
        const pending = backend.uploads.get(upload)
        if (!pending || pending.id !== id) throw Object.assign(new Error('the upload does not exist or has ended'), { status: 404, code: 'not_found' })
        if (request.method === 'PUT') {
          if (Number(parsed.searchParams.get('offset')) !== pending.bytes.length) {
            throw Object.assign(new Error('the upload chunk is out of order'), { status: 409, code: 'conflict' })
          }
          pending.bytes = Buffer.concat([pending.bytes, body])
          return reply({ received: pending.bytes.length })
        }
        backend.uploads.delete(upload)
        if (request.method === 'DELETE') return reply({ ok: true })
        return reply({ entry: saveData(pending.scope, id, pending.path, new Uint8Array(pending.bytes)), sha256: '' })
      }
      if (request.method === 'POST') {
        const uploadId = 'upload-' + (backend.uploads.size + 1) + '-' + id
        backend.uploads.set(uploadId, { id, scope, path, bytes: Buffer.alloc(0) })
        return reply({ uploadId })
      }
      if (request.method === 'PUT') return reply({ entry: saveData(scope, id, path, body), sha256: '' })
      if (request.method === 'DELETE') { target.delete(path); return reply({ ok: true }) }
      const bytes = target.get(path)
      if (!bytes) throw Object.assign(new Error('the file does not exist'), { status: 404, code: 'not_found' })
      const range = /^bytes=(\d+)-(\d*)$/.exec(request.range ?? '')
      if (!range) return new Response(bytes, { status: 200 })
      const start = Number(range[1])
      if (start >= bytes.length) throw Object.assign(new Error('range not satisfiable'), { status: 416, code: 'unavailable' })
      const end = range[2] === '' ? bytes.length : Math.min(bytes.length, Number(range[2]) + 1)
      return new Response(bytes.slice(start, end), { status: 206 })
    } catch (cause) {
      if (!cause.status) throw cause
      return reply({ error: cause.message, code: cause.code }, cause.status)
    }
  }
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
    'pluginservice.ReportPluginToolProgress': () => undefined,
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
    'pluginhostservice.GetSecret': (id, key) => backend.secrets[id]?.[key] ?? null,
    'pluginhostservice.SetSecret': (id, key, value) => {
      if (value) (backend.secrets[id] ??= {})[key] = value
      else delete backend.secrets[id]?.[key]
    },
    'pluginhostservice.DeleteSecret': (id, key) => void delete backend.secrets[id]?.[key],
    'pluginhostservice.HasSecret': (id, key) => key in (backend.secrets[id] ?? {}),
    'pluginhostservice.ListSecretKeys': id => Object.keys(backend.secrets[id] ?? {}).sort(),
    'pluginhostservice.DataStat': (id, scope, path) => {
      const bytes = files(scope, id).get(checkPath(path))
      return bytes ? entry(path, bytes) : null
    },
    'pluginhostservice.DataList': (id, scope, dir, recursive) => [...files(scope, id)]
      .filter(([path]) => !dir || path.startsWith(checkPath(dir) + '/'))
      .filter(([path]) => recursive || !path.slice(dir ? dir.length + 1 : 0).includes('/'))
      .map(([path, bytes]) => entry(path, bytes)).sort((a, b) => a.path < b.path ? -1 : 1),
    'pluginhostservice.DataMkdir': (id, scope, dir) => void (files(scope, id), checkPath(dir)),
    'pluginhostservice.DataRemove': (id, scope, path, recursive) => {
      const target = files(scope, id)
      checkPath(path)
      for (const name of [...target.keys()]) if (name === path || recursive && name.startsWith(path + '/')) target.delete(name)
    },
    'pluginhostservice.DataRename': (id, scope, from, to) => {
      const target = files(scope, id)
      if (target.has(checkPath(to))) throw new Error('something already exists at the new path')
      const bytes = target.get(checkPath(from))
      if (!bytes) throw new Error('the file does not exist')
      target.delete(from)
      target.set(to, bytes)
    },
    'pluginhostservice.DataUsage': (id, scope) => ({ usedBytes: used(files(scope, id)), quotaBytes: backend.dataQuota,
      fileCount: files(scope, id).size }),
  })
  const host = hostBridge(backend.handlers)
  backend.sessions = host.sessions
  globalThis.__edzetCall = (id, sent) => {
    const binding = methodNames.get(id)
    if (binding?.startsWith('pluginhostservice.')) backend.hostCalls.push([binding, ...sent])
    let method, args
    try {
      [method, ...args] = host.resolve(binding, sent)
    } catch (cause) {
      return Promise.reject(cause)
    }
    backend.calls.push([method, ...args])
    if (!backend.handlers[method]) return Promise.reject(new Error('unstubbed binding ' + method))
    return Promise.resolve().then(() => backend.handlers[method](...args))
  }
  globalThis.__edzetEvents = backend.listeners
  const wails = `
    export class RuntimeError extends Error {}
    export const Call = { ByID: (id, ...args) => globalThis.__edzetCall(id, args), RuntimeError }
    export const clientId = 'test-client'
    export function setTransport(transport) { globalThis.__edzetTransport = transport }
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
  const keepAlive = setInterval(() => {}, 60_000)
  const closeServer = server.close.bind(server)
  server.close = async () => { clearInterval(keepAlive); return closeServer() }
  const load = path => server.ssrLoadModule(path)
  const { plugins } = await load('/src/lib/plugins/runtime.svelte.ts')
  const { hooks } = await load('/src/lib/plugins/core.svelte.ts')
  const { editor } = await load('/src/lib/stores/editor.svelte.ts')
  const flush = async (turns = 8) => { for (let i = 0; i < turns; i++) await new Promise(resolve => setImmediate(resolve)) }
  const use = async (...entries) => { backend.registry = entries; await plugins.sync(); await flush() }
  return { backend, sources, head, server, load, plugins, hooks, editor, flush, use, stored }
}

export function documentRecord(id, overrides = {}) {
  return { id, version: 1, createdAt: 'c', updatedAt: 'u', deletedAt: null, customTypeId: null, projectId: 'p', folderId: null,
    kind: 'note', title: 'Draft', body: '# Title\n\nHello world.', styleId: null, position: 0, ...overrides }
}
