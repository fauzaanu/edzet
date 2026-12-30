// Unit tests for Edzet's native HTTP/WebSocket RPC & Event runtime
// (frontend/src/lib/core/capability.ts and frontend/src/lib/core/runtime.ts),
// plus workspace store coalescing and remote navigation guards.
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createFastViteServer as createServer } from './viteTestHelper.mjs'
import {
  batchScope, isEmptyScope, isFullScope, mergeBatches, mergeChanges, operationScope,
} from '../src/lib/stores/changeBatch.ts'

const root = fileURLToPath(new URL('..', import.meta.url))

function createMockWebSocketClass() {
  const sockets = []
  class MockWebSocket {
    static CONNECTING = 0
    static OPEN = 1
    static CLOSING = 2
    static CLOSED = 3

    constructor(url) {
      this.url = url
      this.readyState = MockWebSocket.CONNECTING
      this.sent = []
      this.listeners = new Map()
      sockets.push(this)
    }

    addEventListener(type, fn, opts) {
      let set = this.listeners.get(type)
      if (!set) {
        set = new Set()
        this.listeners.set(type, set)
      }
      const wrapped = opts?.once
        ? event => { set.delete(wrapped); fn(event) }
        : fn
      set.add(wrapped)
    }

    emit(type, event = {}) {
      for (const fn of [...(this.listeners.get(type) ?? [])]) fn(event)
    }

    open() {
      this.readyState = MockWebSocket.OPEN
      this.emit('open')
    }

    receive(obj) {
      this.emit('message', { data: typeof obj === 'string' ? obj : JSON.stringify(obj) })
    }

    send(data) {
      this.sent.push(data)
    }

    close() {
      if (this.readyState === MockWebSocket.CLOSED) return
      this.readyState = MockWebSocket.CLOSED
      this.emit('close')
    }
  }
  return { MockWebSocket, sockets }
}

test('native runtime: capability bootstrap, HTTP RPC, error mapping, cancellation, WebSocket events, and Electron fallbacks', async t => {
  const token = 'a'.repeat(64)
  const requests = []
  let nextResponse = null
  const { MockWebSocket, sockets } = createMockWebSocketClass()

  const origFetch = globalThis.fetch
  const origWebSocket = globalThis.WebSocket
  const origLocation = globalThis.location
  const origWindow = globalThis.window

  const jsonResp = (body, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

  globalThis.location = { origin: 'http://127.0.0.1:43210', hash: '' }
  globalThis.WebSocket = MockWebSocket
  globalThis.fetch = async (url, init) => {
    requests.push({ url, init })
    if (String(url).endsWith('/edzet-internal/core-bootstrap')) {
      return jsonResp({ token })
    }
    if (typeof nextResponse === 'function') {
      const handler = nextResponse
      nextResponse = null
      return handler(url, init)
    }
    return jsonResp({ result: 'ok' })
  }

  const server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-core-runtime', import.meta.url)),
    root,
    useSvelte: false,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })

  try {
    const cap = await server.ssrLoadModule('/src/lib/core/capability.ts')
    const rt = await server.ssrLoadModule('/src/lib/core/runtime.ts')

    await cap.coreReady
    assert.equal(cap.hasCoreSession(), true)
    assert.equal(rt.isDesktopRuntime(), true)
    assert.equal(requests.length, 1)
    assert.equal(requests[0].url, 'http://127.0.0.1:43210/edzet-internal/core-bootstrap')
    assert.equal(Object.getPrototypeOf(requests[0].init), null)

    // 1. Call.ByName sends authenticated JSON RPC with prototype-free headers.
    const answer = await rt.Call.ByName('WorkspaceService', 'GetOpenFolder', 'arg1', 42)
    assert.deepEqual(answer, { result: 'ok' })
    assert.equal(requests.length, 2)
    const rpc = requests[1]
    assert.equal(rpc.url, 'http://127.0.0.1:43210/edzet-rpc/call')
    assert.equal(rpc.init.method, 'POST')
    assert.equal(Object.getPrototypeOf(rpc.init), null)
    assert.equal(Object.getPrototypeOf(rpc.init.headers), null)
    assert.equal(rpc.init.headers['Content-Type'], 'application/json')
    assert.equal(rpc.init.headers['X-Edzet-Core-Cap'], token)
    assert.equal(rpc.init.headers['X-Edzet-Window-Name'], 'main')
    assert.deepEqual(JSON.parse(rpc.init.body), {
      service: 'WorkspaceService',
      method: 'GetOpenFolder',
      args: ['arg1', 42],
    })

    // 2. Error mapping preserves RuntimeError, ReferenceError, TypeError, Error, and cause.
    for (const [kind, Ctor] of [
      ['RuntimeError', rt.Call.RuntimeError],
      ['ReferenceError', ReferenceError],
      ['TypeError', TypeError],
      ['Error', Error],
    ]) {
      nextResponse = () => jsonResp({ kind, message: 'boom-' + kind, cause: { code: kind } }, 500)
      await assert.rejects(
        rt.Call.ByName('AIService', 'Fail'),
        err => err instanceof Ctor && err.message === 'boom-' + kind && err.cause?.code === kind,
      )
    }

    // 3. CancellablePromise.cancel() aborts the fetch signal.
    let capturedSignal = null
    nextResponse = (_url, init) => new Promise((_resolve, reject) => {
      capturedSignal = init.signal
      init.signal.addEventListener('abort', () => reject(new Error('aborted')))
    })
    const pendingCall = rt.Call.ByName('SpreadsheetService', 'SlowOp')
    await new Promise(r => setTimeout(r, 5))
    pendingCall.cancel()
    assert.equal(capturedSignal?.aborted, true)
    await assert.rejects(pendingCall, /aborted/)

    // 4. Events: lazy WebSocket connection, auth frame (never in URL), buffering until ready, On/Once/Off.
    assert.equal(sockets.length, 0, 'WebSocket is lazy-connected on first On/Emit')
    const received = []
    const offA = rt.Events.On('workspace:changed', ev => received.push(['on', ev]))
    const onceEvents = []
    rt.Events.Once('workspace:changed', ev => onceEvents.push(ev))

    // Emit before ready: must be buffered.
    const emitPromise = rt.Events.Emit('remote:opened', { requestId: 'r1', opened: true })
    await new Promise(r => setTimeout(r, 5))
    assert.equal(sockets.length, 1)
    const ws = sockets[0]
    assert.equal(ws.url, 'ws://127.0.0.1:43210/edzet-rpc/events')
    assert.ok(!ws.url.includes(token), 'capability token must NEVER appear in WebSocket URL')

    // Opening sends auth frame ONLY (buffered emit waits for {"type":"ready"}).
    ws.open()
    assert.equal(ws.sent.length, 1)
    assert.deepEqual(JSON.parse(ws.sent[0]), { type: 'auth', token, windowName: 'main' })

    // Receiving {"type":"ready"} flushes buffered emit.
    ws.receive({ type: 'ready' })
    assert.equal(await emitPromise, true)
    assert.equal(ws.sent.length, 2)
    assert.deepEqual(JSON.parse(ws.sent[1]), {
      type: 'emit',
      name: 'remote:opened',
      data: { requestId: 'r1', opened: true },
    })

    // Inbound events match Wails v3 shape ({ name, data, sender: '' }) and Once fires only once.
    ws.receive({ type: 'event', name: 'workspace:changed', data: { projectIds: ['p1'] } })
    ws.receive({ type: 'event', name: 'workspace:changed', data: { projectIds: ['p2'] } })
    assert.equal(received.length, 2)
    assert.deepEqual(received[0][1], { name: 'workspace:changed', data: { projectIds: ['p1'] }, sender: '' })
    assert.equal(Boolean(received[0][1].sender), false)
    assert.equal(onceEvents.length, 1)
    assert.deepEqual(onceEvents[0].data, { projectIds: ['p1'] })

    offA()
    ws.receive({ type: 'event', name: 'workspace:changed', data: { projectIds: ['p3'] } })
    assert.equal(received.length, 2)

    // Events.Off removes all listeners for that event.
    const offEvents = []
    rt.Events.On('custom:ev', ev => offEvents.push(ev))
    rt.Events.Off('custom:ev')
    ws.receive({ type: 'event', name: 'custom:ev', data: 123 })
    assert.equal(offEvents.length, 0)

    // 5. Reconnect with backoff when socket closes while listeners exist.
    const afterReconnect = []
    const offRe = rt.Events.On('ping:ev', ev => afterReconnect.push(ev))
    t.mock.timers.enable({ apis: ['setTimeout', 'Date'] })
    ws.close()
    t.mock.timers.tick(320)
    for (let i = 0; i < 6; i++) await Promise.resolve()
    t.mock.timers.reset()
    assert.equal(sockets.length, 2, 'auto-reconnects after close')
    sockets[1].open()
    assert.deepEqual(JSON.parse(sockets[1].sent[0]), { type: 'auth', token, windowName: 'main' })
    sockets[1].receive({ type: 'ready' })
    sockets[1].receive({ type: 'event', name: 'ping:ev', data: 'pong' })
    assert.equal(afterReconnect.length, 1)
    assert.equal(afterReconnect[0].data, 'pong')
    offRe()
    sockets[1].close()

    // 6. Clipboard and Browser prefer window.__edzetElectron and fall back cleanly.
    const electronCalls = []
    globalThis.window = {
      __edzetElectron: {
        clipboardWriteText: async text => { electronCalls.push(['write', text]) },
        clipboardReadText: async () => { electronCalls.push(['read']); return 'from-electron' },
        openExternal: async url => { electronCalls.push(['open', url]) },
      },
      open: (url, target, features) => electronCalls.push(['window.open', url, target, features]),
    }
    assert.equal(await rt.Clipboard.SetText('hello'), true)
    assert.equal(await rt.Clipboard.Text(), 'from-electron')
    await rt.Browser.OpenURL('https://edzet.com')
    assert.deepEqual(electronCalls, [
      ['write', 'hello'],
      ['read'],
      ['open', 'https://edzet.com'],
    ])

    // Without __edzetElectron, Browser.OpenURL falls back to window.open.
    electronCalls.length = 0
    delete globalThis.window.__edzetElectron
    await rt.Browser.OpenURL('https://edzet.com/docs')
    assert.deepEqual(electronCalls, [['window.open', 'https://edzet.com/docs', '_blank', 'noopener']])
  } finally {
    await server.close()
    globalThis.fetch = origFetch
    globalThis.WebSocket = origWebSocket
    globalThis.location = origLocation
    globalThis.window = origWindow
  }
})

test('HTTP/1.1 priority lanes: background polling caps at 3 in-flight while interactive RPCs bypass immediately', async () => {
  const token = 'b'.repeat(64)
  const { MockWebSocket } = createMockWebSocketClass()
  const origFetch = globalThis.fetch
  const origWebSocket = globalThis.WebSocket
  const origLocation = globalThis.location

  const jsonResp = (body, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

  const activeBackground = []
  let maxConcurrentBackground = 0
  const startedMethods = []

  globalThis.location = { origin: 'http://127.0.0.1:43211', hash: '' }
  globalThis.WebSocket = MockWebSocket
  globalThis.fetch = async (url, init) => {
    if (String(url).endsWith('/edzet-internal/core-bootstrap')) {
      return jsonResp({ token })
    }
    const { service, method } = JSON.parse(init.body)
    startedMethods.push(`${service}.${method}`)

    // Interactive/control RPCs resolve immediately.
    if (
      (service === 'ChatService' && method === 'CancelSubagent') ||
      (service === 'RecorderService' && method === 'StopRecording') ||
      (service === 'WritingService' && method === 'GetDocument')
    ) {
      return jsonResp({ ok: true, method })
    }

    // Background RPCs stay held until manually released.
    return new Promise((resolve, reject) => {
      const entry = {
        key: `${service}.${method}`,
        resolve: () => {
          const idx = activeBackground.indexOf(entry)
          if (idx >= 0) activeBackground.splice(idx, 1)
          resolve(jsonResp({ ok: true, method }))
        },
      }
      activeBackground.push(entry)
      maxConcurrentBackground = Math.max(maxConcurrentBackground, activeBackground.length)
      init.signal?.addEventListener('abort', () => {
        const idx = activeBackground.indexOf(entry)
        if (idx >= 0) activeBackground.splice(idx, 1)
        reject(new Error('aborted'))
      }, { once: true })
    })
  }

  const server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-core-runtime-lanes', import.meta.url)),
    root,
    useSvelte: false,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })

  try {
    const cap = await server.ssrLoadModule('/src/lib/core/capability.ts')
    const rt = await server.ssrLoadModule('/src/lib/core/runtime.ts')
    await cap.coreReady

    // Fire 6 simultaneous background RPCs (would saturate Chromium's 6 HTTP/1.1 slots without capping).
    const bgCalls = [
      rt.Call.ByName('AIService', 'GetRun', 'r1'),
      rt.Call.ByName('WorkspaceService', 'ListFolders', 'p1', null),
      rt.Call.ByName('WritingService', 'ListProjectDocuments', 'p1'),
      rt.Call.ByName('ChatService', 'ListMessages', 't1', '', 50),
      rt.Call.ByName('BrowserService', 'SyncBounds', {}),
      rt.Call.ByName('RecorderService', 'IngestMarkers', 'take1', []),
    ]
    await new Promise(r => setTimeout(r, 15))

    assert.equal(activeBackground.length, 3, 'at most 3 background RPCs may occupy HTTP/1.1 sockets')
    assert.equal(maxConcurrentBackground, 3)

    // Cancel a queued (not yet fetched) background RPC: it must reject immediately and never hit fetch.
    bgCalls[4].cancel()
    await assert.rejects(bgCalls[4], /aborted/i)

    // While all 3 background slots remain blocked, urgent interactive clicks must execute immediately!
    const [cancelRes, stopRecRes, openDocRes] = await Promise.all([
      rt.Call.ByName('ChatService', 'CancelSubagent', 'task-1'),
      rt.Call.ByName('RecorderService', 'StopRecording'),
      rt.Call.ByName('WritingService', 'GetDocument', 'doc-1'),
    ])
    assert.deepEqual(cancelRes, { ok: true, method: 'CancelSubagent' })
    assert.deepEqual(stopRecRes, { ok: true, method: 'StopRecording' })
    assert.deepEqual(openDocRes, { ok: true, method: 'GetDocument' })
    assert.equal(activeBackground.length, 3, 'background RPCs are still held while interactive calls succeeded')

    // Drain held background calls and ensure the queued ones complete cleanly.
    while (activeBackground.length > 0) {
      activeBackground[0].resolve()
      await new Promise(r => setTimeout(r, 5))
    }
    const bgResults = await Promise.all([bgCalls[0], bgCalls[1], bgCalls[2], bgCalls[3], bgCalls[5]])
    assert.equal(bgResults.length, 5)
    assert.equal(maxConcurrentBackground, 3, 'background concurrency never exceeded 3')
    assert.ok(!startedMethods.includes('BrowserService.SyncBounds'), 'cancelled queued RPC never hit fetch')
  } finally {
    await server.close()
    globalThis.fetch = origFetch
    globalThis.WebSocket = origWebSocket
    globalThis.location = origLocation
  }
})

test('WebSocket events: listener error isolation, unsubscribe safety, dead-socket emit recovery, and no duplicate listeners on reconnect', async t => {
  const token = 'd'.repeat(64)
  const { MockWebSocket, sockets } = createMockWebSocketClass()
  const origFetch = globalThis.fetch
  const origWebSocket = globalThis.WebSocket
  const origLocation = globalThis.location
  const origConsoleError = console.error

  const jsonResp = (body, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

  globalThis.location = { origin: 'http://127.0.0.1:43212', hash: '' }
  globalThis.WebSocket = MockWebSocket
  globalThis.fetch = async url => {
    if (String(url).endsWith('/edzet-internal/core-bootstrap')) return jsonResp({ token })
    return jsonResp({ ok: true })
  }
  console.error = () => {}

  const server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-core-runtime-ws', import.meta.url)),
    root,
    useSvelte: false,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
  })

  try {
    const cap = await server.ssrLoadModule('/src/lib/core/capability.ts')
    const rt = await server.ssrLoadModule('/src/lib/core/runtime.ts')
    await cap.coreReady

    const log = []
    let off3 = () => {}
    const off1 = rt.Events.On('burst:ev', () => {
      log.push('l1-throws')
      throw new Error('listener boom')
    })
    const off2 = rt.Events.On('burst:ev', ev => {
      log.push('l2:' + ev.data)
      off3()
    })
    off3 = rt.Events.On('burst:ev', ev => {
      log.push('l3:' + ev.data)
    })

    await new Promise(r => setTimeout(r, 10))
    const ws1 = sockets[0]
    ws1.open()
    ws1.receive({ type: 'ready' })

    // Listener 1 throws; listener 2 still receives the event and unsubscribes listener 3 before it fires.
    ws1.receive({ type: 'event', name: 'burst:ev', data: 'first' })
    assert.deepEqual(log, ['l1-throws', 'l2:first'])

    // Simulate a socket that silently drops to CLOSING without firing close yet:
    // Events.Emit must NOT silently return true; it must detect send()===false, queue, reconnect, and deliver!
    t.mock.timers.enable({ apis: ['setTimeout', 'Date'] })
    ws1.readyState = MockWebSocket.CLOSING
    const recoveredEmit = rt.Events.Emit('remote:opened', { requestId: 'rec-1', opened: true })
    t.mock.timers.tick(320)
    for (let i = 0; i < 6; i++) await Promise.resolve()
    t.mock.timers.reset()
    assert.equal(sockets.length, 2, 'dead socket triggers reconnect')
    const ws2 = sockets[1]
    ws2.open()
    ws2.receive({ type: 'ready' })
    assert.equal(await recoveredEmit, true)
    assert.deepEqual(JSON.parse(ws2.sent[1]), {
      type: 'emit',
      name: 'remote:opened',
      data: { requestId: 'rec-1', opened: true },
    })

    // Reconnect must not duplicate listeners.
    log.length = 0
    ws2.receive({ type: 'event', name: 'burst:ev', data: 'after-reconnect' })
    assert.deepEqual(log, ['l1-throws', 'l2:after-reconnect'])

    off1()
    off2()
    ws2.close()
  } finally {
    console.error = origConsoleError
    await server.close()
    globalThis.fetch = origFetch
    globalThis.WebSocket = origWebSocket
    globalThis.location = origLocation
  }
})

test('workspace changeBatch: ai_checkpoint and set_document_meta stay narrow and mergeBatches avoids escalating to fullScope', () => {
  assert.deepEqual(operationScope('ai_checkpoint', true), { shell: false, tree: 'documents', library: false })
  assert.deepEqual(operationScope('set_document_meta', true), { shell: false, tree: 'documents', library: false })
  assert.equal(isEmptyScope(operationScope('import_media', false)), true)
  assert.equal(isEmptyScope(operationScope('update_document', true)), false)

  // Merging two already-batched document updates must keep narrow operations (never escalate to 'batch' -> fullScope).
  let b1 = mergeChanges(null, { operation: 'update_document', projectIds: ['p'], documentIds: ['d1'], versions: { d1: 2 } }, 10)
  b1 = mergeChanges(b1, { operation: 'ai_checkpoint', projectIds: ['p'], documentIds: ['d1'], versions: { d1: 2 } }, 20)
  assert.equal(b1.operation, 'batch')
  let b2 = mergeChanges(null, { operation: 'set_document_meta', projectIds: ['p'], documentIds: ['d2'], versions: { d2: 3 } }, 30)
  const merged = mergeBatches(b1, b2)
  assert.deepEqual(merged.operations, ['update_document', 'ai_checkpoint', 'set_document_meta'])
  assert.equal(isFullScope(batchScope(merged)), false)
  assert.deepEqual(batchScope(merged), { shell: false, tree: 'documents', library: false })
})

test('workspace store under heavy agent activity: coalesces bursts, aborts superseded refreshes, preserves open doc, and queues rapid selectDocument', async t => {
  const calls = []
  const cancelledCalls = []
  const held = new Map()
  const hold = name => {
    let release
    held.set(name, new Promise(resolve => { release = resolve }))
    return () => { held.delete(name); release() }
  }
  const makeDoc = (id, folderId, version = 1, title = id) => ({
    id, version, title, body: 'Body of ' + id, folderId, projectId: 'p', kind: 'note', styleId: null, direction: 'auto',
    position: 0, createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z', deletedAt: null,
  })
  let docs = [makeDoc('a1', 'A'), makeDoc('a2', 'A'), makeDoc('b1', 'B'), makeDoc('c1', 'C')]
  const folders = ['A', 'B', 'C'].map((id, position) => ({ id, name: id, projectId: 'p', parentId: null, position, version: 1 }))
  const listeners = new Map()

  const reply = {
    GetOpenFolder: () => ({ path: '/vault', name: 'vault', workspace: { id: 'p', name: 'vault', version: 1 } }),
    ListRecentFolders: () => ['/vault'],
    ListFolderCards: () => [{ path: '/vault', name: 'vault', active: true, documents: docs.length, missing: false }],
    ListFolders: () => folders,
    ListImportSources: () => [],
    GetSettings: () => [],
    ListDocuments: (_project, folder) => docs.filter(item => (item.folderId ?? null) === folder),
    ListProjectDocuments: () => docs,
    GetDocument: id => structuredClone(docs.find(item => item.id === id)),
    ListRevisionSummaries: () => [],
    ListTemplates: () => [],
  }

  class StubCancellablePromise extends Promise {
    constructor(executor, onCancel) {
      super(executor)
      this._onCancel = onCancel
    }
    static get [Symbol.species]() { return Promise }
    cancel() { this._onCancel?.() }
  }

  const origCall = globalThis.__edzetCall
  const origListen = globalThis.__edzetListen
  const origEmit = globalThis.__edzetEmit
  const origStorage = globalThis.localStorage

  globalThis.__edzetCall = (_service, name, ...args) => {
    calls.push(name)
    let cancelled = false
    return new StubCancellablePromise((resolve, reject) => {
      Promise.resolve(held.get(name)).then(() => {
        if (cancelled) return reject(new Error('aborted'))
        resolve(reply[name] ? reply[name](...args) : [])
      }, reject)
    }, () => {
      cancelled = true
      cancelledCalls.push(name)
    })
  }
  globalThis.__edzetListen = (name, fn) => {
    let set = listeners.get(name)
    if (!set) listeners.set(name, set = new Set())
    set.add(fn)
    return () => set.delete(fn)
  }
  globalThis.__edzetEmit = async (name, data) => {
    for (const fn of [...(listeners.get(name) ?? [])]) await fn({ data })
  }
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: () => null, setItem: () => undefined, removeItem: () => undefined },
  })

  const stubRuntimePlugin = {
    name: 'stub-edzet-runtime-ws-stress',
    enforce: 'pre',
    resolveId(id) { if (/(?:^|\/)core\/runtime(?:\.[jt]s)?$/.test(id)) return '\0edzet-runtime' },
    load(id) {
      if (id === '\0edzet-runtime') return `
        export class RuntimeError extends Error {}
        export class CancellablePromise extends Promise {
          constructor(executor, onCancel) { super(executor); this._onCancel = onCancel }
          static get [Symbol.species]() { return Promise }
          cancel() { this._onCancel?.() }
        }
        export const Call = { ByName: (...args) => globalThis.__edzetCall(...args), RuntimeError }
        export const Browser = { OpenURL: async () => undefined }
        export const Clipboard = { SetText: async () => true, Text: async () => '' }
        export const Events = { On: globalThis.__edzetListen, Once: globalThis.__edzetListen, Off: () => undefined, Emit: globalThis.__edzetEmit }
        export const isDesktopRuntime = () => false`
    },
  }

  const server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-core-runtime-workspace', import.meta.url)),
    root,
    configFile: false,
    appType: 'custom',
    logLevel: 'silent',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    plugins: [stubRuntimePlugin],
    optimizeDeps: { noDiscovery: true },
  })

  try {
    const { studio } = await server.ssrLoadModule('/src/lib/stores/workspace.svelte.ts')
    const { editor } = await server.ssrLoadModule('/src/lib/stores/editor.svelte.ts')
    const { listenRemoteNavigation } = await server.ssrLoadModule('/src/lib/remoteNavigation.ts')

    t.mock.timers.enable({ apis: ['setTimeout', 'Date'] })
    const advance = async ms => {
      t.mock.timers.tick(ms)
      for (let i = 0; i < 12; i++) await Promise.resolve()
    }

    const disconnect = studio.connect()
    await advance(120)
    await studio.selectDocument('a1')
    assert.equal(editor.draft?.document.id, 'a1')

    // 1. Overlapping workspace:changed bursts on a DIFFERENT document coalesce into a single trailing refresh
    // instead of cancelling/restarting, and never reload or clobber the user's open document 'a1'.
    calls.length = 0
    cancelledCalls.length = 0
    const releaseLists = hold('ListDocuments')
    docs = docs.map(d => d.id === 'a2' ? { ...d, version: 2, title: 'Agent v2' } : d)
    await globalThis.__edzetEmit('workspace:changed', {
      operation: 'update_document', projectIds: ['p'], documentIds: ['a2'], entityIds: ['a2'], versions: { a2: 2 },
    })
    await advance(90)
    assert.equal(calls.filter(c => c === 'ListDocuments').length, 1, 'first refresh is in flight')

    // While first refresh is in flight, emit two more bursts + media event.
    docs = docs.map(d => d.id === 'a2' ? { ...d, version: 3, title: 'Agent v3' } : d)
    await globalThis.__edzetEmit('workspace:changed', {
      operation: 'ai_checkpoint', projectIds: ['p'], documentIds: ['a2'], entityIds: ['a2'], versions: { a2: 3 },
    })
    await advance(90)
    await globalThis.__edzetEmit('workspace:changed', {
      operation: 'import_media', projectIds: ['p'], documentIds: [], entityIds: [], versions: {},
    })
    await advance(90)
    assert.equal(calls.filter(c => c === 'ListDocuments').length, 1, 'follow-up bursts wait and coalesce instead of aborting in-flight refresh')
    assert.equal(calls.filter(c => c === 'GetOpenFolder').length, 0, 'ai_checkpoint must not trigger full shell reload')

    releaseLists()
    await advance(100)
    assert.equal(calls.filter(c => c === 'ListDocuments').length, 2, 'single trailing coalesced refresh ran after first finished')
    assert.equal(calls.filter(c => c === 'GetDocument').length, 0, 'untouched open document a1 was never needlessly reloaded')
    assert.equal(editor.draft?.document.id, 'a1', 'user open document remained preserved')
    assert.equal(studio.documents.find(d => d.id === 'a2')?.title, 'Agent v3')

    // 2. Explicit studio.refresh() aborts superseded refresh handles immediately.
    cancelledCalls.length = 0
    const releaseTree = hold('ListProjectDocuments')
    const r1 = studio.refresh()
    await advance(10)
    const r2 = studio.refresh()
    assert.ok(cancelledCalls.includes('ListProjectDocuments'), 'superseded refresh cancels its in-flight RPC handles')
    releaseTree()
    assert.equal(await r1, false)
    assert.equal(await r2, true)

    // 3. Rapid user selectDocument clicks queue the latest target instead of silently dropping it.
    const releaseDoc = hold('GetDocument')
    const firstClick = studio.selectDocument('b1')
    await advance(10)
    assert.equal(studio.switching, true)
    const secondClick = studio.selectDocument('c1')
    releaseDoc()
    await Promise.all([firstClick, secondClick])
    t.mock.timers.reset()
    assert.equal(studio.switching, false)
    assert.equal(editor.draft?.document.id, 'c1', 'latest user navigation click landed cleanly')

    // 4. Expired remote:projectSwitched must not clobber local editor or fire refreshes.
    calls.length = 0
    let finishPairingCalls = 0
    const stopRemote = listenRemoteNavigation({
      finishPairing: async () => { finishPairingCalls++ },
      browser: async () => false,
      blocked: () => false,
      reveal: async () => true,
      visible: () => true,
    })
    await globalThis.__edzetEmit('remote:projectSwitched', {
      requestId: 'expired-switch',
      projectId: 'other-project',
      expiresAt: Date.now() - 1000,
    })
    assert.equal(editor.draft?.document.id, 'c1', 'expired remote switch leaves open document untouched')
    assert.equal(calls.length, 0, 'expired remote switch fires zero RPCs')
    assert.equal(finishPairingCalls, 0)

    stopRemote()
    disconnect()
  } finally {
    await server.close()
    globalThis.__edzetCall = origCall
    globalThis.__edzetListen = origListen
    globalThis.__edzetEmit = origEmit
    if (origStorage !== undefined) {
      Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: origStorage })
    }
  }
})
