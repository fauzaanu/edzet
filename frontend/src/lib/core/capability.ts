// The core capability: what lets Edzet's own frontend, and nothing else in
// the webview, call the bound Go services.
//
// Plugins run in this same webview. Without a gate any of them could POST to
// /wails/runtime and call every Go method, including the ones that start AI
// CLIs with a shell. Go therefore hands one capability to this module, once
// per native window, and refuses every runtime call that does not carry it.
//
// This file must stay the first import of main.ts, so it runs before any
// plugin code is fetched. The capability lives in this module's closure only:
// never on window or globalThis, in localStorage, in the DOM or in app state,
// and never in anything passed to a plugin.
import { Call, clientId, setTransport } from '@wailsio/runtime'

// Taken before any plugin can replace them.
const nativeFetch = globalThis.fetch.bind(globalThis)
const stringify = JSON.stringify
const create = Object.create
const Encoder = globalThis.TextEncoder
const origin = globalThis.location?.origin ?? ''

const bootstrapPath = '/edzet-internal/core-bootstrap'
const capabilityHeader = 'X-Edzet-Core-Cap'
// The same limit the Wails runtime uses, under WebView2's request body limit.
const chunkThreshold = 512 * 1024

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
  const response = await nativeFetch(origin + bootstrapPath, bare({ method: 'POST', credentials: 'same-origin', cache: 'no-store' }) as RequestInit)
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

function post(headers: Record<string, string>, body: BodyInit) {
  return nativeFetch(origin + '/wails/runtime', bare({ method: 'POST', headers, body }) as RequestInit)
}

/** Sends a large body in pieces, as the Wails runtime does. Only the last answer carries the result. */
async function postChunked(headers: Record<string, string>, bytes: Uint8Array<ArrayBuffer>) {
  const total = Math.ceil(bytes.length / chunkThreshold)
  const chunkId = clientId + '-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2)
  const part = (index: number) => post(bare({ ...headers, 'x-wails-chunk-id': chunkId, 'x-wails-chunk-index': String(index),
    'x-wails-chunk-total': String(total) }), bytes.subarray(index * chunkThreshold, (index + 1) * chunkThreshold))
  for (let index = 0; index < total - 1; index++) {
    const response = await part(index)
    if (!response.ok) throw new Error(await response.text())
  }
  return part(total - 1)
}

async function failure(response: Response) {
  if (!response.headers.get('Content-Type')?.includes('application/json')) return new Error(await response.text())
  const body = await response.json() as { kind?: string; message?: string; cause?: unknown }
  const error = body.kind === 'ReferenceError' ? new ReferenceError(body.message)
    : body.kind === 'TypeError' ? new TypeError(body.message)
      : body.kind === 'RuntimeError' ? new Call.RuntimeError(body.message)
        : new Error(body.message)
  ;(error as Error & { cause?: unknown }).cause = body.cause
  return error
}

// Every Wails call of the bundle goes through here and carries the capability.
setTransport({
  async call(objectID: number, method: number, windowName: string, args: unknown) {
    await coreReady
    if (!coreToken) throw new Error('This window cannot reach Edzet.')
    const request: { object: number; method: number; args?: unknown } = { object: objectID, method }
    if (args !== null && args !== undefined) request.args = args
    const headers: Record<string, string> = bare({ 'x-wails-client-id': clientId, 'Content-Type': 'application/json',
      [capabilityHeader]: coreToken })
    if (windowName) headers['x-wails-window-name'] = windowName
    const text = stringify(request)
    // A UTF-16 code unit expands to at most 3 UTF-8 bytes (surrogate pairs: 2 units -> 4 bytes).
    const bytes = text.length * 3 > chunkThreshold ? new Encoder().encode(text) : null
    const response = bytes && bytes.length > chunkThreshold ? await postChunked(headers, bytes) : await post(headers, text)
    if (!response.ok) throw await failure(response)
    return response.headers.get('Content-Type')?.includes('application/json') ? response.json() : response.text()
  },
})
