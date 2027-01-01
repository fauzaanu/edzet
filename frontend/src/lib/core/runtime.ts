// Edzet's native HTTP/WebSocket RPC & Event runtime.
// Drop-in replacement for the desktop bindings, events, clipboard, and external
// browser helpers previously supplied by Wails.
import {
  RuntimeError,
  callGo,
  connectEvents,
  hasCoreSession,
  type EventsConnection,
} from './capability'

export { RuntimeError }

const stringify = JSON.stringify
const parseJson = JSON.parse
const utf8Encoder = typeof TextEncoder === 'function' ? new TextEncoder() : null

// Small RPC payloads (<= 64 KiB UTF-8) multiplex over the already-authenticated
// /edzet-rpc/events WebSocket when it is open and ready. Larger payloads (base64
// media uploads, exports, etc.) automatically use HTTP POST /edzet-rpc/call.
const WS_RPC_MAX_BYTES = 64 * 1024

function makeAbortError(reason?: unknown): Error {
  if (reason instanceof Error) return reason
  const err = new Error(typeof reason === 'string' && reason ? reason : 'The operation was aborted.')
  err.name = 'AbortError'
  return err
}

function exceedsUtf8ByteLimit(text: string, limit: number): boolean {
  if (text.length > limit) return true
  // Maximum UTF-8 expansion per UTF-16 code unit is 3 bytes (BMP 3-byte chars;
  // surrogate pairs are 2 code units -> 4 bytes = 2 bytes/unit).
  if (text.length * 3 <= limit) return false
  if (utf8Encoder) return utf8Encoder.encode(text).byteLength > limit
  return text.length * 3 > limit
}

interface WsRpcErrorPayload {
  kind?: unknown
  message?: unknown
  cause?: unknown
}

function mapRpcError(payload: WsRpcErrorPayload): Error {
  const message = typeof payload?.message === 'string' ? payload.message : 'RPC call failed'
  const error = payload?.kind === 'ReferenceError' ? new ReferenceError(message)
    : payload?.kind === 'TypeError' ? new TypeError(message)
      : payload?.kind === 'RuntimeError' ? new RuntimeError(message)
        : new Error(message)
  ;(error as Error & { cause?: unknown }).cause = payload?.cause
  return error
}

/**
 * A Promise that exposes a `.cancel()` method to abort the underlying Go RPC
 * request when supported.
 */
export class CancellablePromise<T = unknown> extends Promise<T> {
  readonly #onCancel?: () => void
  #cancelled = false

  constructor(
    executor: (resolve: (value: T | PromiseLike<T>) => void, reject: (reason?: unknown) => void) => void,
    onCancel?: () => void,
  ) {
    super(executor)
    this.#onCancel = onCancel
  }

  static override get [Symbol.species]() {
    return Promise
  }

  cancel(): void {
    if (this.#cancelled) return
    this.#cancelled = true
    try {
      this.#onCancel?.()
    } catch {
      // Ignore cancel hook failures.
    }
  }
}

function makeCancellable<T>(fn: (signal?: AbortSignal) => Promise<T>): CancellablePromise<T> {
  const controller = typeof AbortController === 'function' ? new AbortController() : undefined
  return new CancellablePromise<T>((resolve, reject) => {
    fn(controller?.signal).then(resolve, reject)
  }, () => controller?.abort())
}

export const Call = {
  RuntimeError,
  ByName<T = any>(service: string, method: string, ...args: unknown[]): CancellablePromise<T> {
    return makeCancellable<T>(signal => callRpc(service, method, args, signal) as Promise<T>)
  },
}

// ---------------------------------------------------------------------------
// Events (persistent authenticated WebSocket)
// ---------------------------------------------------------------------------

export interface EdzetEvent<T = any> {
  name: string
  data: T
  sender?: string
}

export type EventCallback<T = any> = (event: EdzetEvent<T>) => void

const MAX_PENDING_EMITS = 512
const BASE_RECONNECT_MS = 250
const MAX_RECONNECT_MS = 5000
const HANDSHAKE_TIMEOUT_MS = 10_000

interface PendingWsRpc {
  resolve: (value: unknown) => void
  reject: (reason?: unknown) => void
  cleanup: () => void
}

const listeners = new Map<string, Set<EventCallback>>()
const pendingEmits: Array<{ payload: string; resolve: (ok: boolean) => void }> = []
const pendingRpcs = new Map<string, PendingWsRpc>()

let conn: EventsConnection | null = null
let connecting = false
let ready = false
let connectionSeq = 0
let rpcSeq = 0
let reconnectAttempt = 0
let reconnectTimer: ReturnType<typeof setTimeout> | undefined
let handshakeTimer: ReturnType<typeof setTimeout> | undefined

function rejectPendingRpcs(reason: Error) {
  if (pendingRpcs.size === 0) return
  const entries = [...pendingRpcs.values()]
  pendingRpcs.clear()
  for (const entry of entries) {
    entry.cleanup()
    entry.reject(reason)
  }
}

function callRpc(
  service: string,
  method: string,
  args: unknown[],
  signal?: AbortSignal,
): Promise<unknown> {
  if (signal?.aborted) {
    return Promise.reject(makeAbortError(signal.reason))
  }
  if (!ready || !conn) {
    return callGo(service, method, args, signal)
  }

  const id = 'r' + (++rpcSeq)
  let payload: string
  try {
    payload = stringify({
      type: 'rpc_req',
      id,
      method: `${service}.${method}`,
      args,
    })
  } catch {
    return callGo(service, method, args, signal)
  }

  if (exceedsUtf8ByteLimit(payload, WS_RPC_MAX_BYTES)) {
    return callGo(service, method, args, signal)
  }

  const activeConn = conn
  return new Promise<unknown>((resolve, reject) => {
    let onAbort: (() => void) | undefined
    const cleanup = () => {
      if (signal && onAbort) {
        signal.removeEventListener('abort', onAbort)
        onAbort = undefined
      }
    }

    pendingRpcs.set(id, { resolve, reject, cleanup })

    let sent: boolean | void = false
    try {
      sent = activeConn.send(payload)
    } catch {
      sent = false
    }

    if (sent === false) {
      // Frame never left the client: remove pending entry, tear down dead socket,
      // and safely fall back to HTTP POST /edzet-rpc/call.
      pendingRpcs.delete(id)
      cleanup()
      dropDeadConnection()
      scheduleReconnect()
      callGo(service, method, args, signal).then(resolve, reject)
      return
    }

    if (signal) {
      onAbort = () => {
        if (!pendingRpcs.delete(id)) return
        cleanup()
        if (ready && conn === activeConn) {
          try {
            activeConn.send(stringify({ type: 'rpc_cancel', id }))
          } catch {
            // Best-effort cancellation frame.
          }
        }
        reject(makeAbortError(signal.reason))
      }
      if (signal.aborted) {
        onAbort()
      } else {
        signal.addEventListener('abort', onAbort, { once: true })
      }
    }
  })
}

function canOpenSocket(): boolean {
  return typeof globalThis.WebSocket === 'function' && Boolean(globalThis.location?.origin)
}

function clearReconnectTimer() {
  if (reconnectTimer !== undefined) {
    clearTimeout(reconnectTimer)
    reconnectTimer = undefined
  }
}

function clearHandshakeTimer() {
  if (handshakeTimer !== undefined) {
    clearTimeout(handshakeTimer)
    handshakeTimer = undefined
  }
}

function dropDeadConnection() {
  clearHandshakeTimer()
  const stale = conn
  conn = null
  ready = false
  connecting = false
  rejectPendingRpcs(new Error('WebSocket RPC connection closed before response.'))
  if (stale) {
    try {
      stale.close()
    } catch {
      // Ignore close failures on already-dead sockets.
    }
  }
}

function flushPending(ok: boolean) {
  if (!pendingEmits.length) return
  if (ok && !conn) {
    // Ready arrived before connectEvents() resolved; let the .then() handler flush.
    return
  }
  const queued = pendingEmits.splice(0, pendingEmits.length)
  for (let i = 0; i < queued.length; i++) {
    const item = queued[i]
    if (ok && conn) {
      let sent: boolean | void = false
      try {
        sent = conn.send(item.payload)
      } catch {
        sent = false
      }
      if (sent !== false) {
        item.resolve(true)
        continue
      }
      // Socket died mid-flush: keep remaining items for reconnect instead of reporting success.
      const remaining = queued.slice(i)
      const keep = Math.max(0, MAX_PENDING_EMITS - pendingEmits.length)
      const toRequeue = remaining.slice(0, keep)
      for (const dropped of remaining.slice(keep)) dropped.resolve(false)
      pendingEmits.unshift(...toRequeue)
      dropDeadConnection()
      scheduleReconnect()
      return
    }
    item.resolve(false)
  }
}

function dispatch(event: EdzetEvent) {
  const set = listeners.get(event.name)
  if (!set || set.size === 0) return
  for (const callback of [...set]) {
    if (!set.has(callback)) continue
    try {
      callback(event)
    } catch (error) {
      console.error('[edzet-events] listener error for', event.name, error)
    }
  }
}

function hasDemand(): boolean {
  return listeners.size > 0 || pendingEmits.length > 0
}

function scheduleReconnect() {
  if (reconnectTimer !== undefined || !hasDemand() || !canOpenSocket() || !hasCoreSession()) return
  const delay = Math.min(BASE_RECONNECT_MS * 2 ** reconnectAttempt, MAX_RECONNECT_MS)
  reconnectAttempt++
  reconnectTimer = setTimeout(() => {
    reconnectTimer = undefined
    connectNow()
  }, delay)
  ;(reconnectTimer as { unref?: () => void })?.unref?.()
}

function ensureConnected() {
  if (conn || connecting || !canOpenSocket()) return
  // Respect active exponential backoff after a real disconnect/error instead of
  // hammering the server on every listener registration.
  if (reconnectTimer !== undefined && reconnectAttempt > 0) return
  connectNow()
}

function connectNow() {
  if (conn || connecting || !canOpenSocket()) return
  clearReconnectTimer()
  clearHandshakeTimer()
  connecting = true
  ready = false
  const gen = ++connectionSeq
  let attemptClosed = false

  connectEvents({
    onMessage(raw: string) {
      if (attemptClosed || gen !== connectionSeq) return
      let msg: {
        type?: unknown
        name?: unknown
        data?: unknown
        sender?: unknown
        id?: unknown
        result?: unknown
        error?: unknown
      }
      try {
        msg = parseJson(raw)
      } catch {
        return
      }
      if (msg?.type === 'ready') {
        clearHandshakeTimer()
        ready = true
        reconnectAttempt = 0
        flushPending(true)
        return
      }
      if (msg?.type === 'rpc_res' && typeof msg.id === 'string') {
        const pending = pendingRpcs.get(msg.id)
        if (!pending) return
        pendingRpcs.delete(msg.id)
        pending.cleanup()
        if (msg.error && typeof msg.error === 'object') {
          pending.reject(mapRpcError(msg.error as WsRpcErrorPayload))
        } else {
          pending.resolve(msg.result)
        }
        return
      }
      if (msg?.type === 'event' && typeof msg.name === 'string') {
        dispatch({
          name: msg.name,
          data: msg.data,
          sender: typeof msg.sender === 'string' ? msg.sender : '',
        })
      }
    },
    onClose() {
      if (attemptClosed) return
      attemptClosed = true
      if (gen !== connectionSeq) return
      clearHandshakeTimer()
      conn = null
      ready = false
      connecting = false
      rejectPendingRpcs(new Error('WebSocket RPC connection closed before response.'))
      scheduleReconnect()
    },
    onError() {
      // Close handler manages teardown and backoff reconnection.
    },
  }).then(connection => {
    if (attemptClosed || gen !== connectionSeq) {
      try {
        connection.close()
      } catch {
        // Ignore close failure on superseded connection.
      }
      return
    }
    connecting = false
    conn = connection
    if (ready) {
      flushPending(true)
    } else {
      handshakeTimer = setTimeout(() => {
        handshakeTimer = undefined
        if (gen !== connectionSeq || attemptClosed || ready) return
        attemptClosed = true
        dropDeadConnection()
        scheduleReconnect()
      }, HANDSHAKE_TIMEOUT_MS)
      ;(handshakeTimer as { unref?: () => void })?.unref?.()
    }
  }).catch(() => {
    if (gen !== connectionSeq) return
    attemptClosed = true
    clearHandshakeTimer()
    connecting = false
    ready = false
    if (!hasCoreSession()) {
      flushPending(false)
      return
    }
    scheduleReconnect()
  })
}

export const Events = {
  On<T = any>(name: string, callback: EventCallback<T>): () => void {
    let set = listeners.get(name)
    if (!set) {
      set = new Set()
      listeners.set(name, set)
    }
    const fn = callback as EventCallback
    set.add(fn)
    ensureConnected()
    return () => {
      const current = listeners.get(name)
      if (!current) return
      current.delete(fn)
      if (current.size === 0) listeners.delete(name)
      if (!hasDemand()) clearReconnectTimer()
    }
  },

  Once<T = any>(name: string, callback: EventCallback<T>): () => void {
    const wrapped: EventCallback<T> = event => {
      unsubscribe()
      callback(event)
    }
    const unsubscribe = Events.On(name, wrapped)
    return unsubscribe
  },

  Off(name: string, ...additionalNames: string[]): void {
    listeners.delete(name)
    for (const extra of additionalNames) {
      listeners.delete(extra)
    }
    if (!hasDemand()) clearReconnectTimer()
  },

  Emit(name: string, data?: unknown): Promise<boolean> {
    const payload = JSON.stringify(data === undefined ? { type: 'emit', name } : { type: 'emit', name, data })
    if (ready && conn) {
      let sent: boolean | void = false
      try {
        sent = conn.send(payload)
      } catch {
        sent = false
      }
      if (sent !== false) return Promise.resolve(true)
      // Socket is no longer open; tear it down and queue for reconnect.
      dropDeadConnection()
    }
    if (!canOpenSocket()) {
      return Promise.resolve(false)
    }
    return new Promise<boolean>(resolve => {
      if (pendingEmits.length >= MAX_PENDING_EMITS) {
        const dropped = pendingEmits.shift()
        dropped?.resolve(false)
      }
      pendingEmits.push({ payload, resolve })
      ensureConnected()
    })
  },
}

// ---------------------------------------------------------------------------
// Electron preload bridge & native desktop helpers
// ---------------------------------------------------------------------------

interface EdzetElectronBridge {
  writeClipboardImage?: (dataUrl: string) => Promise<{ ok: boolean; error?: string }>
  clipboardWriteText?: (text: string) => Promise<boolean | void> | boolean | void
  clipboardReadText?: () => Promise<string> | string
  openExternal?: (url: string) => Promise<void> | void
}

function getElectronBridge(): EdzetElectronBridge | undefined {
  if (typeof window === 'undefined') return undefined
  return (window as unknown as { __edzetElectron?: EdzetElectronBridge }).__edzetElectron
}

/** Reports whether the frontend is running inside Edzet's desktop runtime. */
export function isDesktopRuntime(): boolean {
  return Boolean(getElectronBridge()) || hasCoreSession()
}

export const Clipboard = {
  async SetImage(dataUrl: string): Promise<void> {
    const electron = getElectronBridge()
    if (electron?.writeClipboardImage) {
      const result = await electron.writeClipboardImage(dataUrl)
      if (!result.ok) throw new Error(result.error || 'Could not copy the image.')
      return
    }
    if (!navigator.clipboard?.write || typeof ClipboardItem === 'undefined') {
      throw new Error('Image clipboard is unavailable.')
    }
    // The desktop CSP permits data: images but disallows fetch(data:).
    const raw = atob(dataUrl.slice(dataUrl.indexOf(',') + 1))
    const bytes = new Uint8Array(raw.length)
    for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
    const blob = new Blob([bytes], { type: 'image/png' })
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
  },


  async SetText(text: string): Promise<boolean> {
    const electron = getElectronBridge()
    if (typeof electron?.clipboardWriteText === 'function') {
      const result = await electron.clipboardWriteText(text)
      return result === undefined ? true : Boolean(result)
    }
    if (typeof navigator !== 'undefined' && typeof navigator.clipboard?.writeText === 'function') {
      await navigator.clipboard.writeText(text)
      return true
    }
    throw new Error('Clipboard is unavailable.')
  },

  async Text(): Promise<string> {
    const electron = getElectronBridge()
    if (typeof electron?.clipboardReadText === 'function') {
      return String((await electron.clipboardReadText()) ?? '')
    }
    if (typeof navigator !== 'undefined' && typeof navigator.clipboard?.readText === 'function') {
      return navigator.clipboard.readText()
    }
    throw new Error('Clipboard is unavailable.')
  },
}

export const Browser = {
  async OpenURL(url: string): Promise<void> {
    const electron = getElectronBridge()
    if (typeof electron?.openExternal === 'function') {
      await electron.openExternal(url)
      return
    }
    if (typeof window !== 'undefined' && typeof window.open === 'function') {
      window.open(url, '_blank', 'noopener')
    }
  },
}
