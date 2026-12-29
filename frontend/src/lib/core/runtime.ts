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

const listeners = new Map<string, Set<EventCallback>>()
const pendingEmits: Array<{ payload: string; resolve: (ok: boolean) => void }> = []

let conn: EventsConnection | null = null
let connecting = false
let ready = false
let reconnectAttempt = 0
let reconnectTimer: ReturnType<typeof setTimeout> | undefined

function canOpenSocket(): boolean {
  return typeof globalThis.WebSocket === 'function' && Boolean(globalThis.location?.origin)
}

function flushPending(ok: boolean) {
  if (!pendingEmits.length) return
  const queued = pendingEmits.splice(0, pendingEmits.length)
  for (const item of queued) {
    if (ok && conn) {
      try {
        conn.send(item.payload)
        item.resolve(true)
      } catch {
        item.resolve(false)
      }
    } else {
      item.resolve(false)
    }
  }
}

function dispatch(event: EdzetEvent) {
  const set = listeners.get(event.name)
  if (!set || set.size === 0) return
  for (const callback of [...set]) {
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
    ensureConnected()
  }, delay)
  ;(reconnectTimer as { unref?: () => void })?.unref?.()
}

function ensureConnected() {
  if (conn || connecting || !canOpenSocket()) return
  if (reconnectTimer !== undefined) {
    clearTimeout(reconnectTimer)
    reconnectTimer = undefined
  }
  connecting = true
  connectEvents({
    onMessage(raw: string) {
      let msg: { type?: unknown; name?: unknown; data?: unknown; sender?: unknown }
      try {
        msg = JSON.parse(raw)
      } catch {
        return
      }
      if (msg?.type === 'ready') {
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
      conn = null
      ready = false
      connecting = false
      scheduleReconnect()
    },
    onError() {
      // Close handler manages teardown and backoff reconnection.
    },
  }).then(connection => {
    connecting = false
    conn = connection
    if (ready) flushPending(true)
  }).catch(() => {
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
      try {
        conn.send(payload)
        return Promise.resolve(true)
      } catch {
        // Fall through to queue + reconnect.
      }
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
