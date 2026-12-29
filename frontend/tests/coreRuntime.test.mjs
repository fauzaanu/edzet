// Unit tests for Edzet's native HTTP/WebSocket RPC & Event runtime
// (frontend/src/lib/core/capability.ts and frontend/src/lib/core/runtime.ts).
import assert from 'node:assert/strict'
import { after, before, test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { createServer } from 'vite'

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

test('native runtime: capability bootstrap, HTTP RPC, error mapping, cancellation, WebSocket events, and Electron fallbacks', async () => {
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
    ws.close()
    await new Promise(r => setTimeout(r, 320))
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
