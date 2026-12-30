// Unit tests for multiplexed WebSocket RPC calls in frontend/src/lib/core/runtime.ts:
// WS routing when ready, HTTP fallback when closed / oversized / send fails,
// concurrent out-of-order responses, interleaved events, error mapping,
// rpc_cancel on .cancel(), and safe mid-flight disconnect rejection (no blind retries).
import assert from 'node:assert/strict'
import { test } from 'node:test'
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

test('WS RPC multiplexing: routes small RPCs over open WS, handles out-of-order responses, errors, cancel, large-payload HTTP fallback, and safe disconnect rejection', async () => {
  const token = 'c'.repeat(64)
  const httpRequests = []
  const { MockWebSocket, sockets } = createMockWebSocketClass()

  const origFetch = globalThis.fetch
  const origWebSocket = globalThis.WebSocket
  const origLocation = globalThis.location

  const jsonResp = (body, status = 200) =>
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

  globalThis.location = { origin: 'http://127.0.0.1:43220', hash: '' }
  globalThis.WebSocket = MockWebSocket
  globalThis.fetch = async (url, init) => {
    httpRequests.push({ url: String(url), init })
    if (String(url).endsWith('/edzet-internal/core-bootstrap')) {
      return jsonResp({ token })
    }
    const parsed = JSON.parse(init.body)
    return jsonResp({ via: 'http', service: parsed.service, method: parsed.method, argLen: parsed.args.length })
  }

  const server = await createServer({
    cacheDir: fileURLToPath(new URL('../node_modules/.vite-ws-rpc-test', import.meta.url)),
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
    assert.equal(httpRequests.length, 1, 'only bootstrap ran so far')

    // 1. Before WS is open, RPCs automatically fall back to HTTP POST /edzet-rpc/call.
    const preWs = await rt.Call.ByName('WritingService', 'GetDocument', 'doc-0')
    assert.equal(preWs.via, 'http')
    assert.equal(httpRequests.length, 2)

    // Open and authenticate /edzet-rpc/events WebSocket.
    const receivedEvents = []
    const off = rt.Events.On('workspace:changed', ev => receivedEvents.push(ev))
    await new Promise(r => setTimeout(r, 5))
    assert.equal(sockets.length, 1)
    const ws = sockets[0]
    ws.open()
    assert.equal(ws.sent.length, 1, 'auth frame sent')

    // While WS is open but BEFORE {"type":"ready"}, RPC still uses HTTP fallback.
    const preReady = await rt.Call.ByName('WritingService', 'GetDocument', 'doc-pre-ready')
    assert.equal(preReady.via, 'http')
    assert.equal(httpRequests.length, 3)

    // Mark WS ready.
    ws.receive({ type: 'ready' })
    const httpCountAtReady = httpRequests.length

    // 2. Concurrent small RPCs route over WS with unique IDs and resolve out of order
    // while interleaved events still dispatch cleanly.
    const p1 = rt.Call.ByName('WritingService', 'GetDocument', 'doc-1')
    const p2 = rt.Call.ByName('WorkspaceService', 'GetOpenFolder')
    const p3 = rt.Call.ByName('UpdateService', 'CancelUpdateDownload')

    assert.equal(httpRequests.length, httpCountAtReady, 'small RPCs over ready WS must not invoke fetch')
    const req1 = JSON.parse(ws.sent[1])
    const req2 = JSON.parse(ws.sent[2])
    const req3 = JSON.parse(ws.sent[3])
    assert.equal(req1.type, 'rpc_req')
    assert.equal(req1.method, 'WritingService.GetDocument')
    assert.deepEqual(req1.args, ['doc-1'])
    assert.equal(req2.method, 'WorkspaceService.GetOpenFolder')
    assert.equal(req3.method, 'UpdateService.CancelUpdateDownload')
    assert.equal(new Set([req1.id, req2.id, req3.id]).size, 3, 'correlation IDs are unique')

    // Interleave an event frame between out-of-order RPC responses.
    ws.receive({ type: 'rpc_res', id: req2.id, result: { path: '/vault' } })
    ws.receive({ type: 'event', name: 'workspace:changed', data: { operation: 'save' } })
    ws.receive({ type: 'rpc_res', id: req3.id, result: null })
    ws.receive({ type: 'rpc_res', id: req1.id, result: { id: 'doc-1', title: 'Hello' } })

    assert.deepEqual(await p2, { path: '/vault' })
    assert.equal(await p3, null)
    assert.deepEqual(await p1, { id: 'doc-1', title: 'Hello' })
    assert.equal(receivedEvents.length, 1)
    assert.deepEqual(receivedEvents[0].data, { operation: 'save' })

    // 3. WS RPC error mapping preserves RuntimeError, ReferenceError, TypeError, Error, and cause.
    for (const [kind, Ctor] of [
      ['RuntimeError', rt.Call.RuntimeError],
      ['ReferenceError', ReferenceError],
      ['TypeError', TypeError],
      ['Error', Error],
    ]) {
      const errCall = rt.Call.ByName('AIService', 'Fail')
      const req = JSON.parse(ws.sent[ws.sent.length - 1])
      ws.receive({ type: 'rpc_res', id: req.id, error: { kind, message: 'ws-' + kind, cause: { code: kind } } })
      await assert.rejects(
        errCall,
        err => err instanceof Ctor && err.message === 'ws-' + kind && err.cause?.code === kind,
      )
    }

    // 4. .cancel() on an in-flight WS RPC sends rpc_cancel and rejects with AbortError.
    const cancelCall = rt.Call.ByName('SpreadsheetService', 'SlowOp', 1)
    const cancelReq = JSON.parse(ws.sent[ws.sent.length - 1])
    cancelCall.cancel()
    await assert.rejects(cancelCall, err => err.name === 'AbortError' && /aborted/i.test(err.message))
    const cancelFrame = JSON.parse(ws.sent[ws.sent.length - 1])
    assert.deepEqual(cancelFrame, { type: 'rpc_cancel', id: cancelReq.id })
    // Late rpc_res for cancelled ID is safely ignored.
    ws.receive({ type: 'rpc_res', id: cancelReq.id, result: 'late' })

    // 5. Large payload (> 64 KiB ASCII OR > 64 KiB UTF-8 Dhivehi Thaana) bypasses WS and uses HTTP POST.
    const wsSentBeforeLarge = ws.sent.length
    const largeAscii = await rt.Call.ByName('WorkspaceService', 'ImportMedia', 'x'.repeat(70 * 1024))
    assert.equal(largeAscii.via, 'http')
    assert.equal(ws.sent.length, wsSentBeforeLarge, 'large ASCII payload must go over HTTP, not WS')

    // 35,840 Thaana characters (U+078B = 2 UTF-8 bytes each) = 71,680 UTF-8 bytes (> 64 KiB)
    // even though string.length (< 36,000) is well below 65,536!
    const largeThaana = await rt.Call.ByName('WritingService', 'UpdateDocument', 'ދ'.repeat(35 * 1024))
    assert.equal(largeThaana.via, 'http')
    assert.equal(ws.sent.length, wsSentBeforeLarge, 'large multibyte UTF-8 payload must go over HTTP, not WS')

    // 6. Mid-flight WS disconnect rejects in-flight RPC cleanly WITHOUT retrying over HTTP.
    const httpCountBeforeClose = httpRequests.length
    const inFlightMutating = rt.Call.ByName('WritingService', 'DeleteDocument', 'doc-1', 1)
    assert.equal(ws.sent.length, wsSentBeforeClose(wsSentBeforeLarge))
    ws.close()
    await assert.rejects(inFlightMutating, /WebSocket RPC connection closed/i)
    assert.equal(httpRequests.length, httpCountBeforeClose, 'in-flight WS RPC must NEVER blindly retry over HTTP after disconnect')

    // 7. Subsequent calls after WS disconnect automatically fall back to HTTP until reconnect.
    const afterClose = await rt.Call.ByName('WritingService', 'GetDocument', 'doc-after-close')
    assert.equal(afterClose.via, 'http')
    assert.equal(httpRequests.length, httpCountBeforeClose + 1)

    // 8. After reconnect + ready, small RPCs resume multiplexing over WS;
    // if socket silently dies before send() puts anything on wire, it falls back to HTTP safely.
    await new Promise(r => setTimeout(r, 320))
    assert.equal(sockets.length, 2, 'WS reconnected')
    const ws2 = sockets[1]
    ws2.open()
    ws2.receive({ type: 'ready' })

    const wsResumed = rt.Call.ByName('WorkspaceService', 'GetOpenFolder')
    const resumedReq = JSON.parse(ws2.sent[ws2.sent.length - 1])
    assert.equal(resumedReq.type, 'rpc_req')
    ws2.receive({ type: 'rpc_res', id: resumedReq.id, result: { path: '/reconnected' } })
    assert.deepEqual(await wsResumed, { path: '/reconnected' })

    // Simulate dead socket before send: send() returns false -> safe HTTP fallback!
    const httpCountBeforeDeadSend = httpRequests.length
    ws2.readyState = MockWebSocket.CLOSING
    const deadFallback = await rt.Call.ByName('WritingService', 'GetDocument', 'doc-dead-send')
    assert.equal(deadFallback.via, 'http')
    assert.equal(httpRequests.length, httpCountBeforeDeadSend + 1)

    off()
    ws2.close()
  } finally {
    await server.close()
    globalThis.fetch = origFetch
    globalThis.WebSocket = origWebSocket
    globalThis.location = origLocation
  }
})

function wsSentBeforeClose(prev) {
  return prev + 1
}
