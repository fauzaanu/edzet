import { Events } from '@wailsio/runtime'
import { PluginHostService, PluginService } from '../../../bindings/edzet/internal/desktop'
import type { SafeModeStatus } from '../../../bindings/edzet/internal/desktop/models'
import { SourceKind, type Plugin, type Tool } from '../../../bindings/edzet/internal/plugins/models'

export { PluginService as pluginService, SourceKind }
/**
 * What a plugin's API calls in Go. Every method takes the plugin instance's
 * session token first; Go reads the plugin's identity from it alone.
 */
export { PluginHostService as pluginHost }
export type { SafeModeStatus }
export type { Plugin as PluginInfo, Tool as PluginToolInfo }

/** What changed in the registry: an operation such as enable, create or reload, and the plugin it touched. */
export interface PluginsChange { operation?: string; pluginId?: string }

/** A request from an MCP client to run a tool that a plugin registered. */
export interface PluginToolCall { callId: string; pluginId: string; name: string; arguments?: Record<string, unknown> | null }

export function onPluginsChanged(listener: (change: PluginsChange) => void) {
  return Events.On('plugins:changed', event => listener((event?.data ?? {}) as PluginsChange))
}

export function onPluginToolCall(listener: (call: PluginToolCall) => void) {
  return Events.On('plugins:tool_call', event => listener(event.data as PluginToolCall))
}

export type {
  CommitSummary, DocumentKindSpec, HeadlessToolSpec, PluginDetail, PluginFile, SettingField, SettingOption, ThemeSpec, UpdatePreview,
} from '../../../bindings/edzet/internal/plugins/models'

export type SettingsScope = 'global' | 'vault'

export const setVaultPluginEnabled = (id: string, enabled: boolean | null) => PluginService.SetVaultPluginEnabled(id, enabled)
export const previewPluginUpdate = (id: string) => PluginService.PreviewPluginUpdate(id)
export const pinPluginRef = (id: string, ref: string) => PluginService.PinPluginRef(id, ref)
export const getScopedPluginSettings = async (id: string, scope: SettingsScope = 'global') =>
  ({ ...(await PluginService.GetScopedPluginSettings(id, scope)) }) as Record<string, unknown>
export const patchPluginSettings = async (id: string, patch: Record<string, unknown>, scope: SettingsScope = 'global') =>
  ({ ...(await PluginService.PatchPluginSettings(id, patch, scope)) }) as Record<string, unknown>
export const resetPluginSettings = (id: string, scope: SettingsScope = 'global') => PluginService.ResetPluginSettings(id, scope)
export const inspectPlugin = (id: string) => PluginService.InspectPlugin(id)
export const readPluginFile = (id: string, path: string) => PluginService.ReadPluginFile(id, path)
export const writePluginFile = (id: string, path: string, content: string) => PluginService.WritePluginFile(id, path, content)
/** An empty id reloads every plugin. */
export const reloadPlugin = (id: string) => PluginService.ReloadPlugin(id)
export const listDocumentKinds = async () => (await PluginService.ListDocumentKinds()) ?? []
/** Whether third-party plugins are paused, and why. */
export const getSafeMode = () => PluginService.GetSafeMode()
/** Pauses or resumes third-party plugins at once. */
export const setSafeMode = (on: boolean) => PluginService.SetSafeMode(on)
/** Tells the startup crash guard that this boot loaded its plugins and stayed up. */
export const markBootHealthy = () => PluginService.MarkBootHealthy()

// ---- Plugin network I/O, served by Go under /edzet-plugin-io/net/ ----
//
// Go authenticates each call by the plugin instance's session token and
// applies the "network" permission, rate limits and address rules there. The
// token rides in a header of a fetch taken before any plugin loads, so a
// plugin that replaces fetch later never sees another plugin's token.

const nativeFetch = globalThis.fetch.bind(globalThis)
const netOrigin = globalThis.location?.origin ?? ''
const netPath = '/edzet-plugin-io/net/'
const sessionHeader = 'X-Edzet-Plugin-Session'

/** A request Go refused or could not finish, with Go's reason code. */
export class PluginNetError extends Error {
  constructor(message: string, readonly code: string, readonly status: number) {
    super(message)
    this.name = 'PluginNetError'
  }
}

export interface NetWireRequest {
  requestId?: string
  url: string
  method?: string
  headers?: Record<string, string>
  bodyBase64?: string
  bodyText?: string
  multipart?: { fieldName: string; filename?: string; contentType?: string; textValue?: string; dataBase64?: string }[]
  timeoutMs?: number
  followRedirects?: boolean
  responseType?: 'text' | 'bytes'
}

export interface NetWireResponse {
  status: number
  statusText: string
  url: string
  headers: Record<string, string>
  bodyText?: string
  bodyBase64?: string
}

export interface NetWireSocketEvent {
  type: 'open' | 'message' | 'close' | 'error'
  id?: string
  protocol?: string
  text?: string
  base64?: string
  binary?: boolean
  code?: number
  reason?: string
  message?: string
}

function aborted() {
  return new DOMException('The request was aborted.', 'AbortError')
}

async function netPost(session: string, action: string, body: unknown, signal?: AbortSignal) {
  // Objects without a prototype: a getter on Object.prototype must not see the token.
  const headers = Object.assign(Object.create(null), { 'Content-Type': 'application/json', [sessionHeader]: session })
  const init = Object.assign(Object.create(null), { method: 'POST', headers, body: JSON.stringify(body), cache: 'no-store', signal })
  if (signal?.aborted) throw aborted()
  let response: Response
  try {
    response = await nativeFetch(netOrigin + netPath + action, init as RequestInit)
  } catch (cause) {
    if (signal?.aborted) throw aborted()
    throw new PluginNetError('Edzet could not send the request.', 'network', 0)
  }
  if (response.ok) return response
  let text = 'The request failed.'
  let code = 'network'
  try {
    const failure = await response.json() as { error?: unknown; code?: unknown }
    if (typeof failure?.error === 'string') text = failure.error
    if (typeof failure?.code === 'string') code = failure.code
  } catch { /* Not a JSON error. */ }
  if (code === 'aborted') throw aborted()
  throw new PluginNetError(text, code, response.status)
}

export function bytesToBase64(bytes: Uint8Array) {
  let binary = ''
  for (let start = 0; start < bytes.length; start += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(start, start + 0x8000))
  }
  return btoa(binary)
}

export function base64ToBytes(encoded: string) {
  const binary = atob(encoded)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index)
  return bytes
}

export async function netRequest(session: string, request: NetWireRequest, signal?: AbortSignal) {
  const response = await netPost(session, 'request', request, signal)
  try {
    return await response.json() as NetWireResponse
  } catch (cause) {
    if (signal?.aborted) throw aborted()
    throw new PluginNetError('Edzet could not read the response.', 'network', 0)
  }
}

/** Stops a running request or stream in Go. A failure here changes nothing. */
export function netCancel(session: string, requestId: string) {
  void netPost(session, 'cancel', { requestId }).catch(() => undefined)
}

/**
 * Reads Go's framed stream: a type byte ('d' data, 'e' end), a 4-byte length
 * and the payload. A stream that ends without its end frame was cut, and
 * that is an error, never a short success.
 */
export async function* readNetFrames(body: ReadableStream<Uint8Array>, signal?: AbortSignal): AsyncGenerator<Uint8Array, void, void> {
  const reader = body.getReader()
  let buf: Uint8Array = new Uint8Array(0)
  let offset = 0
  let len = 0
  let owned = false
  try {
    for (;;) {
      while (len - offset >= 5) {
        const size = ((buf[offset + 1] << 24) | (buf[offset + 2] << 16) | (buf[offset + 3] << 8) | buf[offset + 4]) >>> 0
        if (len - offset < 5 + size) break
        const kind = buf[offset]
        const start = offset + 5
        const end = start + size
        // Owned growable buffers may be compacted/overwritten on subsequent reads, so slice them;
        // unowned stream chunks are never mutated in place, so subarray is zero-copy.
        const payload = owned ? buf.slice(start, end) : buf.subarray(start, end)
        offset = end
        if (kind === 0x64) {
          if (payload.length) yield payload
          continue
        }
        const meta = JSON.parse(new TextDecoder().decode(payload)) as { ok?: boolean; error?: string }
        if (meta.error) throw new PluginNetError(meta.error, 'stream', 0)
        return
      }
      let chunk: ReadableStreamReadResult<Uint8Array>
      try {
        chunk = await reader.read()
      } catch (cause) {
        if (signal?.aborted) throw aborted()
        throw new PluginNetError('The stream was interrupted.', 'stream', 0)
      }
      if (chunk.done) {
        if (signal?.aborted) throw aborted()
        throw new PluginNetError('The stream was interrupted.', 'stream', 0)
      }
      const incoming = chunk.value
      const avail = len - offset
      if (avail === 0) {
        buf = incoming
        offset = 0
        len = incoming.length
        owned = false
      } else if (owned && len + incoming.length <= buf.length) {
        buf.set(incoming, len)
        len += incoming.length
      } else if (owned && avail + incoming.length <= buf.length) {
        buf.copyWithin(0, offset, len)
        buf.set(incoming, avail)
        offset = 0
        len = avail + incoming.length
      } else {
        const needed = avail + incoming.length
        const next = new Uint8Array(Math.max(buf.length * 2, needed, 4096))
        next.set(buf.subarray(offset, len), 0)
        next.set(incoming, avail)
        buf = next
        offset = 0
        len = needed
        owned = true
      }
    }
  } finally {
    void reader.cancel().catch(() => undefined)
  }
}

export async function netStream(session: string, request: NetWireRequest, signal?: AbortSignal) {
  const response = await netPost(session, 'stream', request, signal)
  let headers: Record<string, string> = {}
  try {
    headers = JSON.parse(new TextDecoder().decode(base64ToBytes(response.headers.get('X-Edzet-Net-Headers') ?? '')))
  } catch { /* No upstream headers. */ }
  if (!response.body) throw new PluginNetError('Edzet could not read the stream.', 'network', 0)
  return { status: Number(response.headers.get('X-Edzet-Net-Status')) || 0, url: response.headers.get('X-Edzet-Net-Url') ?? request.url,
    headers, chunks: readNetFrames(response.body, signal) }
}

async function* readSocketEvents(body: ReadableStream<Uint8Array>): AsyncGenerator<NetWireSocketEvent, void, void> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let pending = ''
  try {
    for (;;) {
      const chunk = await reader.read()
      if (chunk.done) return
      pending += decoder.decode(chunk.value, { stream: true })
      let pos = 0
      for (let end = pending.indexOf('\n', pos); end >= 0; end = pending.indexOf('\n', pos)) {
        const line = pending.slice(pos, end).trim()
        pos = end + 1
        if (line) yield JSON.parse(line) as NetWireSocketEvent
      }
      if (pos > 0) pending = pending.slice(pos)
    }
  } finally {
    void reader.cancel().catch(() => undefined)
  }
}

/** Opens a relayed WebSocket. Resolves once the server accepted the handshake. */
export async function netSocketOpen(session: string, request: { url: string; protocols?: string[]; headers?: Record<string, string> },
  signal?: AbortSignal) {
  const response = await netPost(session, 'ws/open', request, signal)
  if (!response.body) throw new PluginNetError('Edzet could not open the WebSocket.', 'network', 0)
  const events = readSocketEvents(response.body)
  const first = await events.next()
  if (first.done || first.value.type !== 'open' || !first.value.id) {
    throw new PluginNetError('Edzet could not open the WebSocket.', 'network', 0)
  }
  return { id: first.value.id, protocol: first.value.protocol ?? '', events }
}

export const netSocketSend = (session: string, message: { id: string; text?: string; base64?: string; binary?: boolean }) =>
  netPost(session, 'ws/send', message).then(() => undefined)

export function netSocketClose(session: string, id: string, code?: number, reason?: string) {
  void netPost(session, 'ws/close', { id, code, reason }).catch(() => undefined)
}

/** Reads a secret setting for the reveal button in the Plugins view. */
export const revealPluginSecret = (id: string, key: string) => PluginService.RevealPluginSecret(id, key)
