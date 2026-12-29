// The core capability: what lets Edzet's own frontend, and nothing else in
// the webview, call the bound Go services and subscribe to desktop events.
//
// Plugins run in this same webview. Without a gate any of them could POST to
// /edzet-rpc/call or open /edzet-rpc/events and invoke every Go method,
// including the ones that start AI CLIs with a shell. Go therefore hands one
// capability to this module, once per native window, and refuses every RPC
// or event connection that does not carry it.
//
// This file must stay the first import of main.ts, so it runs before any
// plugin code is fetched. The capability lives in this module's closure only:
// never on window or globalThis, in localStorage, in the DOM or in app state,
// and never in anything passed to a plugin.

// Taken before any plugin can replace them.
const nativeFetch = typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : null
const NativeWebSocket = typeof globalThis.WebSocket === 'function' ? globalThis.WebSocket : null
const stringify = JSON.stringify
const create = Object.create
const origin = globalThis.location?.origin ?? ''
const wsOrigin = origin ? origin.replace(/^http/i, 'ws') : ''

const bootstrapPath = '/edzet-internal/core-bootstrap'
const rpcCallPath = '/edzet-rpc/call'
const rpcEventsPath = '/edzet-rpc/events'
const capabilityHeader = 'X-Edzet-Core-Cap'
const windowHeader = 'X-Edzet-Window-Name'

/**
 * Error thrown when a bound Go RPC method returns a runtime error payload.
 */
export class RuntimeError extends Error {
  constructor(message?: string) {
    super(message)
    this.name = 'RuntimeError'
  }
}

/**
 * An object without a prototype. fetch() looks options up through the
 * prototype chain, so a getter that a plugin put on Object.prototype would
 * otherwise be handed the request, and with it the capability.
 */
function bare<T extends Record<string, unknown>>(values: T): T {
  const target = create(null) as Record<string, unknown>
  for (const key in values) target[key] = values[key]
  return target as T
}

let coreToken = ''

async function redeem() {
  if (!nativeFetch) throw new Error('Edzet could not start its secure session.')
  const response = await nativeFetch(
    origin + bootstrapPath,
    bare({ method: 'POST', credentials: 'same-origin', cache: 'no-store' }) as RequestInit,
  )
  if (!response.ok) throw new Error('Edzet could not start its secure session (' + response.status + ').')
  const body: unknown = await response.json()
  const token = (body as { token?: unknown } | null)?.token
  if (typeof token !== 'string' || token.length !== 64) throw new Error('Edzet could not start its secure session.')
  coreToken = token
}

/** A presentation's audience window shows slides only and calls nothing in Go. */
const audience = globalThis.location?.hash === '#edzet-audience'

/**
 * Resolves once this window holds the capability. Plugins must not start
 * before it does: by then the window's one redemption is spent, so no plugin
 * can ever redeem it.
 */
export const coreReady: Promise<void> = audience ? Promise.resolve() : redeem()
// The caller decides what a failure means; an unobserved one must not be reported twice.
coreReady.catch(() => undefined)

/** Reports whether this window has redeemed a live core capability token. */
export function hasCoreSession(): boolean {
  return coreToken.length === 64
}

async function failure(response: Response) {
  if (!response.headers.get('Content-Type')?.includes('application/json')) return new Error(await response.text())
  const body = await response.json() as { kind?: string; message?: string; cause?: unknown }
  const error = body.kind === 'ReferenceError' ? new ReferenceError(body.message)
    : body.kind === 'TypeError' ? new TypeError(body.message)
      : body.kind === 'RuntimeError' ? new RuntimeError(body.message)
        : new Error(body.message)
  ;(error as Error & { cause?: unknown }).cause = body.cause
  return error
}

/**
 * Invokes a bound Go service method over Edzet's authenticated HTTP RPC endpoint.
 * Used only by core/runtime.ts; never exposed on window or to plugins.
 */
export async function callGo(
  service: string,
  method: string,
  args: unknown[],
  signal?: AbortSignal,
): Promise<unknown> {
  await coreReady
  if (!coreToken || !nativeFetch) throw new Error('This window cannot reach Edzet.')
  const headers: Record<string, string> = bare({
    'Content-Type': 'application/json',
    [capabilityHeader]: coreToken,
    [windowHeader]: 'main',
  })
  const init: Record<string, unknown> = bare({
    method: 'POST',
    headers,
    body: stringify({ service, method, args }),
  })
  if (signal) init.signal = signal
  const response = await nativeFetch(origin + rpcCallPath, init as RequestInit)
  if (!response.ok) throw await failure(response)
  if (response.status === 204) return undefined
  if (response.headers.get('Content-Type')?.includes('application/json')) return response.json()
  const text = await response.text()
  return text === '' ? undefined : text
}

export interface EventsConnection {
  send(payload: string): void
  close(): void
}

export interface EventsHandlers {
  onMessage(raw: string): void
  onClose(): void
  onError?(): void
}

/**
 * Opens an authenticated WebSocket to Go's event bus.
 * The capability token is sent in the first auth frame after `open` — never in
 * the URL — and never leaves this module's closure.
 */
export async function connectEvents(handlers: EventsHandlers): Promise<EventsConnection> {
  await coreReady
  if (!coreToken || !NativeWebSocket || !wsOrigin) {
    throw new Error('This window cannot reach Edzet.')
  }
  const ws = new NativeWebSocket(wsOrigin + rpcEventsPath)
  let closed = false
  ws.addEventListener('open', () => {
    if (closed) return
    try {
      ws.send(stringify({ type: 'auth', token: coreToken, windowName: 'main' }))
    } catch {
      try { ws.close() } catch { /* ignore */ }
    }
  }, { once: true })
  ws.addEventListener('message', event => {
    if (closed) return
    if (typeof event.data === 'string') handlers.onMessage(event.data)
  })
  ws.addEventListener('error', () => {
    if (closed) return
    handlers.onError?.()
  })
  ws.addEventListener('close', () => {
    if (closed) return
    closed = true
    handlers.onClose()
  })
  return {
    send(payload: string) {
      if (!closed && ws.readyState === NativeWebSocket.OPEN) {
        ws.send(payload)
      }
    },
    close() {
      if (closed) return
      closed = true
      try { ws.close() } catch { /* ignore */ }
    },
  }
}
