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
const NativeAbortController = typeof globalThis.AbortController === 'function' ? globalThis.AbortController : null
const stringify = JSON.stringify
const create = Object.create
const origin = globalThis.location?.origin ?? ''
const wsOrigin = origin ? origin.replace(/^http/i, 'ws') : ''

const bootstrapPath = '/edzet-internal/core-bootstrap'
const rpcCallPath = '/edzet-rpc/call'
const rpcEventsPath = '/edzet-rpc/events'
const capabilityHeader = 'X-Edzet-Core-Cap'
const windowHeader = 'X-Edzet-Window-Name'

// Chromium caps HTTP/1.1 connections per origin (http://127.0.0.1:<port>) at 6.
// Keep background polling, sidebar refreshes, telemetry, and streaming updates
// within 3 concurrent slots so interactive actions (CancelSubagent, CancelRun,
// StopRecording, GetDocument, OpenFolder, etc.) and media always have free
// connections without queuing behind agent bursts.
const MAX_BACKGROUND_INFLIGHT = 3
const BACKGROUND_RPC_TIMEOUT_MS = 30_000
const SLOW_BACKGROUND_RPC_TIMEOUT_MS = 90_000

const BACKGROUND_RPC_METHODS: Record<string, ReadonlySet<string>> = {
  AIService: new Set([
    'GetRun', 'GetUsage', 'RefreshUsage', 'ListModels', 'RefreshModels',
    'ListHarnesses', 'RefreshHarnesses', 'ListSchedules',
  ]),
  WorkspaceService: new Set([
    'GetOpenFolder', 'ListRecentFolders', 'ListFolderCards', 'ListFolders',
    'ListImportSources', 'ListMedia', 'CheckMCPConnection', 'GetMCPSetup', 'GetSettings',
  ]),
  WritingService: new Set([
    'ListProjectDocuments', 'ListDocuments', 'ListRevisionSummaries', 'ListRevisions',
    'ListRunRevisions', 'ListDocumentMeta', 'ListProjectDocumentMeta',
  ]),
  LibraryService: new Set(['ListTemplates']),
  ChatService: new Set(['ListThreads', 'GetThread', 'ListMessages', 'ListSubagents', 'GetSubagent']),
  BrowserService: new Set([
    'ListTabs', 'SyncBounds', 'SyncAnnotations', 'CaptureViewportPreview',
    'GetTabDiagnostics', 'GetStatus', 'GetAdBlockStatus', 'GetSettings', 'GetDefaultBrowserStatus',
  ]),
  RecorderService: new Set([
    'GetState', 'GetCapabilities', 'CheckPermissions', 'SyncClock', 'IngestMarkers', 'ListTakes',
  ]),
  RemoteService: new Set(['Status', 'CloudflaredStatus']),
  SkillsService: new Set(['ListSkills', 'ListSkillFiles', 'ListSkillRegistries']),
  PluginService: new Set([
    'ListPlugins', 'ListDocumentKinds', 'ProviderStream', 'ReportPluginToolProgress',
  ]),
  PluginHostService: new Set([
    'QueryIndex', 'GetLinks', 'GetTags', 'GetTasks', 'ListFolders', 'ListMedia',
    'ListRevisions', 'ListTemplates', 'ListDocumentKinds', 'SearchDocuments',
    'RuntimeStatus', 'DataList', 'DataStat', 'DataUsage',
  ]),
  UpdateService: new Set(['GetUpdateStatus', 'CheckForUpdates']),
}

const SLOW_BACKGROUND_METHODS = new Set([
  'RefreshUsage', 'RefreshModels', 'RefreshHarnesses', 'CheckForUpdates', 'CheckMCPConnection',
])

function isBackgroundRpc(service: string, method: string): boolean {
  return BACKGROUND_RPC_METHODS[service]?.has(method) ?? false
}

function makeAbortError(reason?: unknown): Error {
  if (reason instanceof Error) return reason
  const err = new Error(typeof reason === 'string' && reason ? reason : 'The operation was aborted.')
  err.name = 'AbortError'
  return err
}

interface BackgroundWaiter {
  grant: () => void
  cancel: () => void
}

let backgroundInFlight = 0
const backgroundQueue: BackgroundWaiter[] = []

function acquireBackgroundSlot(signal?: AbortSignal): Promise<void> {
  if (signal?.aborted) return Promise.reject(makeAbortError(signal.reason))
  if (backgroundInFlight < MAX_BACKGROUND_INFLIGHT) {
    backgroundInFlight++
    return Promise.resolve()
  }
  return new Promise<void>((resolve, reject) => {
    let settled = false
    const onAbort = () => {
      if (settled) return
      settled = true
      const idx = backgroundQueue.indexOf(waiter)
      if (idx >= 0) backgroundQueue.splice(idx, 1)
      reject(makeAbortError(signal?.reason))
    }
    const waiter: BackgroundWaiter = {
      grant() {
        if (settled) return
        settled = true
        signal?.removeEventListener('abort', onAbort)
        backgroundInFlight++
        resolve()
      },
      cancel: onAbort,
    }
    signal?.addEventListener('abort', onAbort, { once: true })
    backgroundQueue.push(waiter)
  })
}

function releaseBackgroundSlot(): void {
  backgroundInFlight = Math.max(0, backgroundInFlight - 1)
  while (backgroundInFlight < MAX_BACKGROUND_INFLIGHT && backgroundQueue.length > 0) {
    const next = backgroundQueue.shift()
    next?.grant()
  }
}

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
let headerInjectedSession = false

function isElectronHost(): boolean {
  const bridge = (globalThis as { __edzetElectron?: unknown }).__edzetElectron
  return typeof bridge === 'object' && bridge !== null
}

async function redeem() {
  // In Electron mode, the main process receives the capability over the private
  // stdout handshake pipe and injects X-Edzet-Core-Cap via onBeforeSendHeaders
  // on every same-origin mainWindow fetch and WebSocket upgrade (while HTTP
  // /edzet-internal/core-bootstrap is disabled with 403).
  if (isElectronHost()) {
    headerInjectedSession = true
    return
  }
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

/** Audience and transparent browser-bubbles overlay windows call nothing in Go. */
const audience = globalThis.location?.hash === '#edzet-audience'
const bubblesOverlay = (() => {
  try {
    return new URLSearchParams(globalThis.location?.search ?? '').get('browserBubblesOverlay') === '1'
  } catch {
    return false
  }
})()

/**
 * Resolves once this window holds the capability (or is backed by Electron main's
 * header-injected session). Plugins must not start before it does.
 */
export const coreReady: Promise<void> = audience || bubblesOverlay ? Promise.resolve() : redeem()
// The caller decides what a failure means; an unobserved one must not be reported twice.
coreReady.catch(() => undefined)

/** Reports whether this window has an authenticated core capability session. */
export function hasCoreSession(): boolean {
  return headerInjectedSession || coreToken.length === 64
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
  if (signal?.aborted) throw makeAbortError(signal.reason)
  await coreReady
  if (signal?.aborted) throw makeAbortError(signal.reason)
  if ((!coreToken && !headerInjectedSession) || !nativeFetch) throw new Error('This window cannot reach Edzet.')

  const background = isBackgroundRpc(service, method)
  if (background) await acquireBackgroundSlot(signal)

  let timeoutTimer: ReturnType<typeof setTimeout> | undefined
  let onCallerAbort: (() => void) | undefined
  try {
    let requestSignal: AbortSignal | undefined = signal
    if (background && NativeAbortController) {
      const controller = new NativeAbortController()
      requestSignal = controller.signal
      if (signal) {
        if (signal.aborted) {
          controller.abort(signal.reason)
        } else {
          onCallerAbort = () => controller.abort(signal.reason)
          signal.addEventListener('abort', onCallerAbort, { once: true })
        }
      }
      const timeoutMs = SLOW_BACKGROUND_METHODS.has(method)
        ? SLOW_BACKGROUND_RPC_TIMEOUT_MS
        : BACKGROUND_RPC_TIMEOUT_MS
      timeoutTimer = setTimeout(() => {
        timeoutTimer = undefined
        controller.abort(new Error(`RPC timed out: ${service}.${method}`))
      }, timeoutMs)
      ;(timeoutTimer as { unref?: () => void })?.unref?.()
    }

    const headers: Record<string, string> = coreToken
      ? bare({
          'Content-Type': 'application/json',
          [capabilityHeader]: coreToken,
          [windowHeader]: 'main',
        })
      : bare({
          'Content-Type': 'application/json',
          [windowHeader]: 'main',
        })
    const init: Record<string, unknown> = bare({
      method: 'POST',
      headers,
      body: stringify({ service, method, args }),
    })
    if (requestSignal) init.signal = requestSignal
    const response = await nativeFetch(origin + rpcCallPath, init as RequestInit)
    if (!response.ok) throw await failure(response)
    if (response.status === 204) return undefined
    if (response.headers.get('Content-Type')?.includes('application/json')) return await response.json()
    const text = await response.text()
    return text === '' ? undefined : text
  } finally {
    if (timeoutTimer !== undefined) clearTimeout(timeoutTimer)
    if (signal && onCallerAbort) signal.removeEventListener('abort', onCallerAbort)
    if (background) releaseBackgroundSlot()
  }
}

export interface EventsConnection {
  send(payload: string): boolean | void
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
  if ((!coreToken && !headerInjectedSession) || !NativeWebSocket || !wsOrigin) {
    throw new Error('This window cannot reach Edzet.')
  }
  const ws = new NativeWebSocket(wsOrigin + rpcEventsPath)
  let closed = false
  if (coreToken) {
    ws.addEventListener('open', () => {
      if (closed) return
      try {
        ws.send(stringify({ type: 'auth', token: coreToken, windowName: 'main' }))
      } catch {
        try { ws.close() } catch { /* ignore */ }
      }
    }, { once: true })
  }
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
    send(payload: string): boolean {
      if (closed || ws.readyState !== NativeWebSocket.OPEN) return false
      try {
        ws.send(payload)
        return true
      } catch {
        return false
      }
    },
    close() {
      if (closed) return
      closed = true
      try { ws.close() } catch { /* ignore */ }
    },
  }
}
