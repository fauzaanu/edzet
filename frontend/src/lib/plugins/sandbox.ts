// Runs an `isolation: "sandbox"` plugin away from the app. The plugin code
// lives in an iframe with an opaque origin and no network, and reaches Edzet
// only through the messages below. The host forwards the listed API calls,
// checks their permission, and never sends anything but JSON and function ids.
//
// The transport is injectable, so the boundary is testable in Node.
import { hookPermission, METHOD_PERMISSIONS, permissionError, type PluginPermission } from './permissions'
import type { EdzetPluginAPI } from './types'

export interface SandboxTransport {
  post(message: unknown): void
  onMessage(listener: (message: unknown) => void): void
  terminate(): void
}

export interface SandboxOptions {
  api: EdzetPluginAPI
  source: string
  transport: SandboxTransport
  timeoutMs?: number
  onError?: (message: string) => void
}

/** What a sandboxed plugin can call. Everything that needs the app's DOM is absent. */
export const SANDBOX_METHODS: readonly string[] = [
  'hooks.addAction', 'hooks.addFilter', 'hooks.doAction', 'hooks.applyFilters',
  'document.getMeta', 'document.getAllMeta', 'document.setMeta', 'document.deleteMeta',
  'editor.getActiveDocument', 'editor.getContent', 'editor.getSelection', 'editor.getSelections', 'editor.getBlocks',
  'editor.getActiveBlock', 'editor.getStats', 'editor.setContent', 'editor.replaceSelection', 'editor.insertAtCursor',
  'editor.replaceRange', 'editor.openDocument', 'editor.scrollToOffset', 'editor.scrollToHeading', 'editor.setDecorations',
  'editor.clearDecorations', 'editor.registerInputRule',
  'commands.registerSlashCommand', 'commands.registerCommand',
  'ui.registerMastheadButton', 'ui.registerSelectionAction', 'ui.registerExportFormat', 'ui.registerContextMenuItem',
  'ui.confirm', 'ui.showQuickPick', 'ui.notify', 'ui.injectCSS',
  'ai.registerTool', 'ai.registerInlineAction', 'ai.registerChatCommand', 'ai.registerContextProvider',
  'ai.registerMessageAction',
  'io.registerImporter', 'io.registerPublisher',
  'storage.get', 'storage.set', 'storage.patch', 'storage.delete', 'storage.reset',
  'settings.get', 'settings.getAll', 'settings.set', 'settings.onChange',
  'workspace.listDocuments', 'workspace.getDocument', 'workspace.createDocument', 'workspace.updateDocument',
  'workspace.deleteDocument', 'workspace.duplicateDocument', 'workspace.moveDocument', 'workspace.listFolders',
  'workspace.createFolder', 'workspace.renameFolder', 'workspace.searchDocuments', 'workspace.listRevisions',
  'workspace.createRevision', 'workspace.listMedia', 'workspace.importMedia', 'workspace.mediaUrl', 'workspace.deleteMedia',
  'workspace.listStyles', 'workspace.listTemplates', 'workspace.applyTemplate', 'workspace.listDocumentKinds',
  'workspace.registerDocumentKind',
]
const allowedMethods = new Set(SANDBOX_METHODS)
/** Hooks that run while the app renders cannot wait for a message. */
const synchronousHooks = new Set(['markdown:beforeRender', 'markdown:afterRender'])

interface Pending { resolve(value: unknown): void; reject(cause: Error): void; timer: ReturnType<typeof setTimeout> }

const text = (cause: unknown) => cause instanceof Error ? cause.message : String(cause)

export class SandboxPluginHost {
  private readonly options: SandboxOptions
  private readonly pending = new Map<number, Pending>()
  private readonly disposers = new Map<number, () => void>()
  /** Functions the host passed into one callback, such as context.insert. */
  private readonly hostFunctions = new Map<number, (...args: unknown[]) => unknown>()
  private sequence = 0
  private closed = false
  private activation: Pending | null = null

  constructor(options: SandboxOptions) {
    this.options = options
    options.transport.onMessage(message => void this.receive(message))
  }

  private get timeout() { return this.options.timeoutMs ?? 10_000 }

  activate(): Promise<void> {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { this.activation = null; reject(new Error('The sandbox did not activate in time.')) }, this.timeout)
      this.activation = { resolve: () => resolve(), reject, timer }
      this.send({ type: 'init', source: this.options.source, plugin: this.options.api.plugin,
        methods: SANDBOX_METHODS })
    })
  }

  async deactivate() {
    if (this.closed) return
    await this.request({ type: 'deactivate' }, Math.min(this.timeout, 3000))
  }

  terminate() {
    if (this.closed) return
    this.closed = true
    const gone = new Error('The sandbox was closed.')
    for (const waiting of [...this.pending.values(), ...(this.activation ? [this.activation] : [])]) {
      clearTimeout(waiting.timer)
      waiting.reject(gone)
    }
    this.pending.clear()
    this.activation = null
    this.disposers.clear()
    this.hostFunctions.clear()
    this.options.transport.terminate()
  }

  private send(message: unknown) {
    if (!this.closed) this.options.transport.post(message)
  }

  private request(message: Record<string, unknown>, timeout = this.timeout) {
    if (this.closed) return Promise.reject(new Error('The sandbox was closed.'))
    const id = ++this.sequence
    return new Promise<unknown>((resolve, reject) => {
      const timer = setTimeout(() => { this.pending.delete(id); reject(new Error('The sandbox did not answer in time.')) }, timeout)
      this.pending.set(id, { resolve, reject, timer })
      this.send({ ...message, id })
    })
  }

  /** Turns host values into plain data; functions become ids the guest can call back. */
  private encode(value: unknown, created: number[], depth = 0): unknown {
    if (typeof value === 'function') {
      const id = ++this.sequence
      this.hostFunctions.set(id, value as (...args: unknown[]) => unknown)
      created.push(id)
      return { __host: id }
    }
    if (value === null || typeof value !== 'object') return value
    if (depth > 8) return null
    if (value instanceof Uint8Array || value instanceof ArrayBuffer) return value
    if (typeof AbortSignal !== 'undefined' && value instanceof AbortSignal) return null
    if (Array.isArray(value)) return value.map(item => this.encode(item, created, depth + 1))
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, this.encode(item, created, depth + 1)]))
  }

  /** Turns guest data into host values; guest function ids become async callbacks. */
  private decode(value: unknown, depth = 0): unknown {
    if (value === null || typeof value !== 'object' || value instanceof Uint8Array || value instanceof ArrayBuffer) return value
    if (depth > 8) return null
    if (Array.isArray(value)) return value.map(item => this.decode(item, depth + 1))
    const fn = (value as { __fn?: unknown }).__fn
    if (typeof fn === 'number') {
      return async (...args: unknown[]) => {
        const created: number[] = []
        try {
          return await this.request({ type: 'invoke', fn, args: this.encode(args, created) })
        } finally {
          for (const id of created) this.hostFunctions.delete(id)
        }
      }
    }
    return Object.fromEntries(Object.entries(value)
      .filter(([key]) => key !== '__proto__' && key !== 'constructor' && key !== 'prototype')
      .map(([key, item]) => [key, this.decode(item, depth + 1)]))
  }

  private async call(method: string, args: unknown[]): Promise<unknown> {
    if (!allowedMethods.has(method)) throw new Error(method + ' is not available to sandboxed plugins.')
    const { api } = this.options
    const [namespace, name] = method.split('.')
    const isHook = method === 'hooks.addAction' || method === 'hooks.addFilter'
    if (isHook && synchronousHooks.has(String(args[0]))) {
      throw new Error('The ' + String(args[0]) + ' hook runs while rendering and is not available to sandboxed plugins.')
    }
    const needed: PluginPermission | null | undefined = isHook ? hookPermission(String(args[0])) : METHOD_PERMISSIONS[method]
    // The API checks too; this keeps the boundary closed even for a lax API.
    if (needed && !api.plugin.permissions.includes(needed)) throw permissionError(api.plugin.id, needed, method)
    const target = (api as unknown as Record<string, Record<string, (...values: unknown[]) => unknown>>)[namespace]
    return await target[name](...args.map(item => this.decode(item)))
  }

  /** A returned disposer or handle stays here; the guest gets ids for it. */
  private result(value: unknown): unknown {
    const keep = (dispose: () => void) => { const id = ++this.sequence; this.disposers.set(id, dispose); return id }
    if (typeof value === 'function') return { __dispose: keep(value as () => void) }
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      const methods = Object.entries(value).filter(([, item]) => typeof item === 'function')
      if (methods.length) {
        return { __handle: Object.fromEntries(methods.map(([name, fn]) => [name, keep(fn as () => void)])) }
      }
    }
    return value === undefined ? null : JSON.parse(JSON.stringify(value))
  }

  private async receive(raw: unknown) {
    if (this.closed || !raw || typeof raw !== 'object') return
    const message = raw as Record<string, any>
    if (message.type === 'activated') {
      const waiting = this.activation
      if (!waiting) return
      this.activation = null
      clearTimeout(waiting.timer)
      if (message.ok) waiting.resolve(undefined)
      else waiting.reject(new Error(String(message.error)))
    } else if (message.type === 'invoked') {
      const waiting = this.pending.get(message.id)
      if (!waiting) return
      this.pending.delete(message.id)
      clearTimeout(waiting.timer)
      if (message.ok) waiting.resolve(message.value ?? undefined)
      else waiting.reject(new Error(String(message.error)))
    } else if (message.type === 'call' || message.type === 'callHost' || message.type === 'dispose') {
      try {
        let value: unknown = null
        if (message.type === 'dispose') {
          const dispose = this.disposers.get(message.ref) as ((...args: unknown[]) => void) | undefined
          dispose?.(...(Array.isArray(message.args) ? message.args as unknown[] : []))
        }
        else if (message.type === 'callHost') {
          const fn = this.hostFunctions.get(message.fn)
          if (!fn) throw new Error('That callback has expired.')
          value = this.result(await fn(...(this.decode(message.args ?? []) as unknown[])))
        } else value = this.result(await this.call(String(message.method), Array.isArray(message.args) ? message.args : []))
        this.send({ type: 'result', id: message.id, ok: true, value })
      } catch (cause) {
        this.options.onError?.(text(cause))
        this.send({ type: 'result', id: message.id, ok: false, error: text(cause) })
      }
    }
  }
}

/**
 * The code that runs inside the sandbox. It is self contained: it is turned
 * into a string for the iframe, and tests run it against a fake port.
 */
export function sandboxGuest(
  port: { post(message: any): void; onMessage(listener: (message: any) => void): void },
  load: (source: string) => Promise<any>,
) {
  const pending = new Map<number, { resolve(value: any): void; reject(cause: Error): void }>()
  const functions = new Map<number, (...args: any[]) => unknown>()
  let sequence = 0
  let module: any = null
  const reason = (cause: any) => String(cause && cause.message ? cause.message : cause)

  const encode = (value: any, depth = 0): any => {
    if (typeof value === 'function') { const id = ++sequence; functions.set(id, value); return { __fn: id } }
    if (value === null || typeof value !== 'object' || value instanceof Uint8Array || value instanceof ArrayBuffer) return value
    if (value instanceof RegExp) return value
    if (depth > 8) return null
    if (Array.isArray(value)) return value.map(item => encode(item, depth + 1))
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, encode(item, depth + 1)]))
  }
  const send = (message: any) => new Promise<any>((resolve, reject) => {
    const id = ++sequence
    pending.set(id, { resolve, reject })
    port.post({ ...message, id })
  })
  const decode = (value: any): any => {
    if (value === null || typeof value !== 'object' || value instanceof Uint8Array || value instanceof ArrayBuffer) return value
    if (Array.isArray(value)) return value.map(decode)
    if (typeof value.__host === 'number') return (...args: any[]) => send({ type: 'callHost', fn: value.__host, args: encode(args) })
    if (typeof value.__dispose === 'number') return () => send({ type: 'dispose', ref: value.__dispose })
    if (value.__handle) {
      return Object.fromEntries(Object.entries(value.__handle).map(([name, ref]) =>
        [name, (...args: any[]) => send({ type: 'dispose', ref, args })]))
    }
    return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, decode(item)]))
  }

  port.onMessage(async message => {
    if (message.type === 'result') {
      const waiting = pending.get(message.id)
      if (!waiting) return
      pending.delete(message.id)
      if (message.ok) waiting.resolve(decode(message.value))
      else waiting.reject(new Error(message.error))
    } else if (message.type === 'init') {
      try {
        const api: any = { plugin: message.plugin }
        for (const method of message.methods) {
          const [namespace, name] = method.split('.')
          api[namespace] = api[namespace] || {}
          api[namespace][name] = (...args: any[]) => send({ type: 'call', method, args: encode(args) })
        }
        const loaded = await load(message.source)
        module = typeof loaded.activate === 'function' ? loaded : loaded.default
        if (!module || typeof module.activate !== 'function') throw new Error('The entry must export an activate(api) function.')
        await module.activate(api)
        port.post({ type: 'activated', ok: true })
      } catch (cause) {
        port.post({ type: 'activated', ok: false, error: reason(cause) })
      }
    } else if (message.type === 'invoke' || message.type === 'deactivate') {
      try {
        let value: any
        if (message.type === 'deactivate') await module?.deactivate?.()
        else {
          const fn = functions.get(message.fn)
          if (!fn) throw new Error('Unknown callback.')
          value = await fn(...decode(message.args))
        }
        port.post({ type: 'invoked', id: message.id, ok: true, value })
      } catch (cause) {
        port.post({ type: 'invoked', id: message.id, ok: false, error: reason(cause) })
      }
    }
  })
}

export const SANDBOX_CSP = "default-src 'none'; script-src 'unsafe-inline' blob:; connect-src 'none'; base-uri 'none'; form-action 'none'"

/** The document of the sandbox iframe. */
export function sandboxDocument() {
  // Native message handlers some webviews expose to every frame are hidden first.
  const script = `
    for (const name of ['webkit', 'chrome', '_wails', 'wails', 'go']) {
      try { Object.defineProperty(window, name, { value: undefined, configurable: false }) } catch {}
    }
    const __name = target => target
    const guest = ${sandboxGuest.toString()}
    addEventListener('message', event => {
      const channel = event.ports[0]
      if (!channel || event.source !== parent) return
      guest({ post: message => channel.postMessage(message),
        onMessage: listener => { channel.onmessage = e => listener(e.data) } },
        source => import(URL.createObjectURL(new Blob([source], { type: 'text/javascript' }))))
    }, { once: true })`
  return '<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="' + SANDBOX_CSP +
    '"><script>' + script.replace(/<\/script/gi, '<\\/script') + '</script>'
}

/** The webview transport: a hidden iframe with scripts only, talking over a MessageChannel. */
export function iframeTransport(host: Document = document): SandboxTransport {
  const frame = host.createElement('iframe')
  frame.setAttribute('sandbox', 'allow-scripts')
  frame.setAttribute('aria-hidden', 'true')
  frame.hidden = true
  frame.srcdoc = sandboxDocument()
  const channel = new MessageChannel()
  let listener: (message: unknown) => void = () => undefined
  channel.port1.onmessage = event => listener(event.data)
  let queued: unknown[] | null = []
  frame.addEventListener('load', () => {
    if (!queued) return
    frame.contentWindow?.postMessage('edzet-sandbox', '*', [channel.port2])
    for (const message of queued) channel.port1.postMessage(message)
    queued = null
  }, { once: true })
  host.body.append(frame)
  return {
    post: message => { if (queued) queued.push(message); else channel.port1.postMessage(message) },
    onMessage: next => { listener = next },
    terminate: () => { channel.port1.close(); frame.remove() },
  }
}
