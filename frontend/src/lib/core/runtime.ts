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
    return makeCancellable<T>(signal => callGo(service, method, args, signal) as Promise<T>)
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

const listeners = new Map<string, Set<EventCallback>>()
const pendingEmits: Array<{ payload: string; resolve: (ok: boolean) => void }> = []

let conn: EventsConnection | null = null
let connecting = false
let ready = false
let connectionSeq = 0
let reconnectAttempt = 0
let reconnectTimer: ReturnType<typeof setTimeout> | undefined
let handshakeTimer: ReturnType<typeof setTimeout> | undefined

function canOpenSocket(): boolean {
  return typeof globalThis.WebSocket === 'function' && Boolean(globalThis.location?.origin)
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
  if (reconnectTimer !== undefined) {
    clearTimeout(reconnectTimer)
    reconnectTimer = undefined
  }
  clearHandshakeTimer()
  connecting = true
  ready = false
  const gen = ++connectionSeq
  let attemptClosed = false

  connectEvents({
    onMessage(raw: string) {
      if (attemptClosed || gen !== connectionSeq) return
      let msg: { type?: unknown; name?: unknown; data?: unknown; sender?: unknown }
      try {
        msg = JSON.parse(raw)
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
