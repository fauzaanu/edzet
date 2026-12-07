// Loads enabled plugins as ES modules, hands each one its API, and removes
// everything a plugin registered when it is disabled, reloaded or removed.
import { exportCustom } from '../api/exports'
import { errorMessage } from '../api/errors'
import { onPluginsChanged, onPluginToolCall, pluginService, type PluginInfo, type PluginToolCall } from '../api/plugins'
import { DocumentKind, record, workspace } from '../api/workspace'
import { writing } from '../api/writing'
import { commands as builtinSlashCommands } from '../editor/SlashMenu.svelte'
import { editor } from '../stores/editor.svelte'
import { layout, type PluginPanelId } from '../stores/layout.svelte'
import { studio } from '../stores/workspace.svelte'
import { hooks, pluginDocument, setHookFailureSink, type PluginDocument } from './core.svelte'
import { editorBridge, type EditorSelection } from './editorBridge'
import type {
  AIToolDefinition, Dispose, ExportContent, ExportFormatDefinition, ExportOutput, FusedocsPluginAPI, MastheadButton, PanelDefinition,
  PanelHandle, PluginEditorAPI, PluginModule, SelectionAction, SlashCommand,
} from './types'

export type PluginState = 'loading' | 'active' | 'failed'
export interface PluginStatus { state: PluginState; error: string }

interface Owned { key: string; pluginId: string }
export interface SlashCommandEntry extends Owned { token: string; name: string; description: string; run: SlashCommand['run'] }
export interface MastheadButtonEntry extends Owned { label: string; title: string; onClick: MastheadButton['onClick'] }
export interface PanelEntry extends Owned { dockId: PluginPanelId; title: string; render: PanelDefinition['render'] }
export interface SelectionActionEntry extends Owned { label: string; title: string; run: SelectionAction['run'] }
export interface ExportFormatEntry extends Owned { label: string; ext: string; color: string; run: ExportFormatDefinition['run'] }
export interface AIToolEntry extends Owned {
  name: string; description: string; inputSchema: Record<string, unknown>; execute: AIToolDefinition['execute']
}
export interface PluginToast { id: number; pluginId: string; source: string; message: string; failed: boolean }

interface Instance {
  id: string
  revision: number
  active: boolean
  module: PluginModule | null
  disposers: Set<() => void>
}

const idPattern = /^[a-z0-9][a-z0-9_-]{0,47}$/
const slashPattern = /^[a-z0-9][a-z0-9-]{0,31}$/
const toolPattern = /^[a-z][a-z0-9_]{0,47}$/
const maxSchemaLength = 16 * 1024
const maxToolResultLength = 512 * 1024
// Shorter than the backend's 15 second wait, so the AI gets this clearer error.
const toolTimeout = 14_000
const maxExportBytes = 16 * 1024 * 1024
const activateTimeout = 10_000
const deactivateTimeout = 3_000

const message = (cause: unknown) => errorMessage(cause) || 'Unknown error'

function requireId(value: unknown, what: string) {
  if (typeof value !== 'string' || !idPattern.test(value)) {
    throw new TypeError(what + ' needs an id of lowercase letters, digits, hyphens or underscores.')
  }
  return value
}

function requireText(value: unknown, what: string, limit: number) {
  const text = typeof value === 'string' ? value.trim().replace(/\s+/g, ' ') : ''
  if (!text || text.length > limit) throw new TypeError(what + ' must be 1 to ' + limit + ' characters.')
  return text
}

/** Labels stay as short as the rest of the Fusedocs chrome. */
function requireLabel(value: unknown, what: string) {
  const label = requireText(value, what, 28)
  if (label.split(' ').length > 3) throw new TypeError(what + ' must be at most three words.')
  return label
}

function optionalText(value: unknown, limit: number) {
  return typeof value === 'string' ? value.trim().slice(0, limit) : ''
}

function requireFunction<T>(value: T, what: string) {
  if (typeof value !== 'function') throw new TypeError(what + ' must be a function.')
  return value
}

function withTimeout<T>(work: T | PromiseLike<T>, ms: number, what: string) {
  let timer: ReturnType<typeof setTimeout>
  return Promise.race([
    Promise.resolve(work),
    new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error(what + ' did not finish in time.')), ms) }),
  ]).finally(() => clearTimeout(timer))
}

function assetURL(id: string, path: string, token: string) {
  return '/fusedocs-plugins/' + id + '/' + path.split('/').map(encodeURIComponent).join('/') + '?v=' + token
}

function activeDocument(): PluginDocument | null {
  const document = editor.draft?.document
  return document ? pluginDocument(document) : null
}

function canEdit() {
  return !!editor.draft && !editor.locked && !editor.inlinePaused && !editor.conflict && !studio.switching
}

function currentBridge() {
  const bridge = editorBridge.current
  return bridge && bridge.documentId === editor.draft?.document.id ? bridge : null
}

function setContent(text: string) {
  if (typeof text !== 'string' || !canEdit()) return false
  editor.editDocument({ body: text })
  return true
}

function replaceRange(start: number, end: number, text: string) {
  if (typeof text !== 'string' || !canEdit()) return false
  return currentBridge()?.replaceRange(start, end, text) ?? false
}

/** One implementation serves every plugin, since the editor is shared. */
const editorAPI: PluginEditorAPI = {
  // Offsets in the selection API count from this normalized text.
  getContent: () => (editor.draft?.document.body ?? '').replace(/\r\n?/g, '\n'),
  setContent,
  getSelection: () => currentBridge()?.getSelection() ?? null,
  replaceSelection(text) {
    const selection = editorAPI.getSelection()
    return !!selection && replaceRange(selection.start, selection.end, text)
  },
  insertAtCursor(text) {
    const selection = editorAPI.getSelection()
    if (selection) return replaceRange(selection.end, selection.end, text)
    const body = editorAPI.getContent()
    const gap = !body.trim() ? '' : body.endsWith('\n\n') ? '' : body.endsWith('\n') ? '\n' : '\n\n'
    return setContent(body + gap + text)
  },
  getActiveDocument: activeDocument,
  async openDocument(id) {
    if (typeof id !== 'string' || !id) return false
    await studio.selectDocument(id)
    return editor.draft?.document.id === id
  },
}

function exportBlob(content: ExportContent) {
  if (content instanceof Blob) return content
  if (typeof content === 'string') return new Blob([content], { type: 'text/plain;charset=utf-8' })
  if (content instanceof ArrayBuffer) return new Blob([content])
  if (content instanceof Uint8Array) return new Blob([new Uint8Array(content)])
  throw new TypeError('An export format must return a string, Uint8Array, ArrayBuffer or Blob.')
}

/** An export format may return its content with a suggested file name. */
function namedExport(output: ExportOutput): { content: ExportContent; filename?: string } | null {
  return typeof output === 'object' && output !== null && !(output instanceof Blob) &&
    !(output instanceof ArrayBuffer) && !(output instanceof Uint8Array) ? output : null
}

function blobBase64(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(',', 2)[1] ?? '')
    reader.onerror = () => reject(new Error('Could not read the export content.'))
    reader.readAsDataURL(blob)
  })
}

class PluginRuntime {
  /** The registry as the backend last reported it. */
  list = $state.raw<PluginInfo[]>([])
  status = $state<Record<string, PluginStatus>>({})
  listError = $state('')
  slashCommands = $state.raw<SlashCommandEntry[]>([])
  mastheadButtons = $state.raw<MastheadButtonEntry[]>([])
  panels = $state.raw<PanelEntry[]>([])
  selectionActions = $state.raw<SelectionActionEntry[]>([])
  exportFormats = $state.raw<ExportFormatEntry[]>([])
  /** Tools that plugins expose to AI chat through MCP. */
  aiTools = $state.raw<AIToolEntry[]>([])
  toasts = $state.raw<PluginToast[]>([])

  private readonly instances = new Map<string, Instance>()
  /** Plugins that failed to load, by the revision that failed. */
  private readonly failed = new Map<string, number>()
  private readonly reported = new Set<string>()
  private queue: Promise<void> = Promise.resolve()
  private nonce = 0
  private toastId = 0
  /** Whether the backend's tool catalog is behind aiTools. True at startup so a stale catalog is replaced. */
  private toolsDirty = true
  private toolPushScheduled = false

  /** Loads enabled plugins, follows registry changes, and fires app:ready. */
  start() {
    // A filter can fail while Svelte renders, where state must not change.
    setHookFailureSink(failure => queueMicrotask(() => {
      const label = failure.kind + ' ' + failure.hook
      const key = failure.owner + ' ' + label
      if (!this.reported.has(key)) {
        this.reported.add(key)
        console.error('[plugin ' + failure.owner + '] ' + label + ' failed', failure.error)
      }
      this.note(failure.owner, label + ': ' + message(failure.error))
    }))
    const disconnectChanges = onPluginsChanged(change => {
      // A reload without a plugin id asks for every enabled plugin to load afresh.
      if (change.operation === 'reload' && !change.pluginId) return void this.reloadAll()
      void this.sync().then(() => {
        // A plugin written over MCP starts running at once, so say that it arrived.
        if (change.operation === 'create' && change.pluginId && this.list.some(plugin => plugin.id === change.pluginId)) {
          this.toast(change.pluginId, 'New plugin added. Review it in Plugins.')
        }
      })
    })
    const disconnectCalls = onPluginToolCall(call => void this.runToolCall(call))
    const disconnect = () => { disconnectChanges(); disconnectCalls() }
    void this.sync().then(async () => {
      await hooks.doAction('app:ready', { plugins: [...this.instances.keys()] })
      // Replay what opened while the plugins were still loading.
      const folder = studio.folder
      if (folder) await hooks.doAction('vault:open', { path: folder.path, name: folder.name, projectId: folder.workspace.id })
      const document = activeDocument()
      if (document) await hooks.doAction('document:open', document)
    })
    return disconnect
  }

  /** Brings the loaded plugins in line with the registry. */
  sync() {
    return this.enqueue(async () => {
      const wanted = await this.refresh()
      if (!wanted) return
      for (const instance of [...this.instances.values()]) {
        if (wanted.get(instance.id)?.revision !== instance.revision) await this.unload(instance.id)
      }
      for (const plugin of wanted.values()) {
        if (!this.instances.has(plugin.id) && this.failed.get(plugin.id) !== plugin.revision) await this.load(plugin)
      }
      await this.pushTools()
    })
  }

  /** Reloads every enabled plugin from the files on disk. */
  reloadAll() {
    return this.enqueue(async () => {
      const wanted = await this.refresh()
      if (!wanted) return
      for (const id of [...this.instances.keys()]) await this.unload(id)
      this.failed.clear()
      for (const plugin of wanted.values()) await this.load(plugin)
      await this.pushTools()
    })
  }

  /** Sends the tool catalog to the backend, which serves it to MCP clients. */
  private async pushTools() {
    if (!this.toolsDirty) return
    this.toolsDirty = false
    try {
      await pluginService.SyncPluginTools(this.aiTools.map(({ pluginId, name, description, inputSchema }) =>
        ({ pluginId, name, description, inputSchema })))
    } catch (cause) {
      this.toolsDirty = true
      console.error('[plugins] could not share plugin tools with AI chat', cause)
    }
  }

  /** Marks the catalog as changed and sends it once the current load or unload has finished. */
  private toolsChanged() {
    this.toolsDirty = true
    if (this.toolPushScheduled) return
    this.toolPushScheduled = true
    queueMicrotask(() => {
      this.toolPushScheduled = false
      void this.enqueue(() => this.pushTools())
    })
  }

  /** Runs a plugin tool for an MCP client and reports its JSON result or its error. */
  private async runToolCall(call: PluginToolCall) {
    if (typeof call?.callId !== 'string' || !call.callId) return
    const entry = this.aiTools.find(tool => tool.pluginId === call.pluginId && tool.name === call.name)
    let result = ''
    let failure = ''
    try {
      if (!entry) throw new Error('This tool is not registered. Its plugin may be disabled or reloading.')
      const args = call.arguments !== null && typeof call.arguments === 'object' && !Array.isArray(call.arguments) ? call.arguments : {}
      const value: unknown = await withTimeout(entry.execute({ ...args }), toolTimeout, entry.name)
      result = JSON.stringify(value === undefined ? null : value) ?? 'null'
      if (result.length > maxToolResultLength) throw new Error('The result exceeds 512 KiB.')
    } catch (cause) {
      result = ''
      failure = message(cause)
      if (entry) {
        console.error('[plugin ' + entry.pluginId + '] tool ' + entry.name + ' failed', cause)
        this.note(entry.pluginId, entry.name + ': ' + failure)
      }
    }
    try {
      await pluginService.ResolvePluginToolCall(call.callId, result, failure)
    } catch (cause) {
      // The caller stopped waiting, for example after its own timeout.
      console.error('[plugins] could not answer tool call ' + call.name, cause)
    }
  }

  private async refresh() {
    try {
      this.list = (await pluginService.ListPlugins()) ?? []
      this.listError = ''
    } catch (cause) {
      this.listError = message(cause)
      return null
    }
    for (const id of Object.keys(this.status)) {
      if (!this.list.some(plugin => plugin.id === id && plugin.enabled)) delete this.status[id]
    }
    for (const id of [...this.failed.keys()]) {
      if (!this.list.some(plugin => plugin.id === id)) this.failed.delete(id)
    }
    return new Map(this.list.filter(plugin => plugin.enabled && !plugin.error).map(plugin => [plugin.id, plugin]))
  }

  private enqueue(task: () => Promise<void>) {
    const run = this.queue.then(task)
    this.queue = run.catch(cause => { console.error('[plugins] sync failed', cause) })
    return this.queue
  }

  private async load(plugin: PluginInfo) {
    const token = plugin.revision + '-' + (++this.nonce).toString(36)
    const instance: Instance = { id: plugin.id, revision: plugin.revision, active: true, module: null, disposers: new Set() }
    this.instances.set(plugin.id, instance)
    this.failed.delete(plugin.id)
    this.status[plugin.id] = { state: 'loading', error: '' }
    try {
      for (const style of plugin.styles ?? []) {
        const link = document.createElement('link')
        link.rel = 'stylesheet'
        link.href = assetURL(plugin.id, style, token)
        link.dataset.pluginId = plugin.id
        document.head.append(link)
        this.track(instance, () => link.remove())
      }
      let loaded: Record<string, unknown>
      try {
        loaded = await import(/* @vite-ignore */ assetURL(plugin.id, plugin.entry, token))
      } catch (cause) {
        throw new Error('Could not load ' + plugin.entry + ': ' + message(cause))
      }
      const candidate = (typeof loaded.activate === 'function' ? loaded : loaded.default) as PluginModule | undefined
      if (!candidate || typeof candidate.activate !== 'function') {
        throw new Error(plugin.entry + ' must export an activate(api) function.')
      }
      instance.module = candidate
      await withTimeout(candidate.activate(this.createAPI(plugin, instance)), activateTimeout, 'activate()')
      this.status[plugin.id] = { state: 'active', error: '' }
    } catch (cause) {
      console.error('[plugin ' + plugin.id + '] failed to load', cause)
      this.instances.delete(plugin.id)
      this.cleanup(instance)
      this.failed.set(plugin.id, plugin.revision)
      this.status[plugin.id] = { state: 'failed', error: message(cause) }
    }
  }

  private async unload(id: string) {
    const instance = this.instances.get(id)
    if (!instance) return
    this.instances.delete(id)
    // The API stays usable inside deactivate() so a plugin can save its state.
    if (typeof instance.module?.deactivate === 'function') {
      try {
        await withTimeout(instance.module.deactivate(), deactivateTimeout, 'deactivate()')
      } catch (cause) {
        console.error('[plugin ' + id + '] deactivate failed', cause)
      }
    }
    this.cleanup(instance)
    delete this.status[id]
  }

  /** Removes every trace of a plugin, including what its own disposers missed. */
  private cleanup(instance: Instance) {
    const id = instance.id
    instance.active = false
    for (const dispose of [...instance.disposers]) {
      try { dispose() } catch (cause) { console.error('[plugin ' + id + '] cleanup failed', cause) }
    }
    instance.disposers.clear()
    hooks.removeAllForPlugin(id)
    for (const node of document.querySelectorAll('[data-plugin-id]')) {
      if (node.getAttribute('data-plugin-id') === id) node.remove()
    }
    for (const panel of this.panels) if (panel.pluginId === id) layout.unregister(panel.dockId)
    const others = <T extends Owned>(entries: T[]) => entries.some(entry => entry.pluginId === id)
      ? entries.filter(entry => entry.pluginId !== id) : entries
    this.slashCommands = others(this.slashCommands)
    this.mastheadButtons = others(this.mastheadButtons)
    this.panels = others(this.panels)
    this.selectionActions = others(this.selectionActions)
    this.exportFormats = others(this.exportFormats)
    if (this.aiTools.some(tool => tool.pluginId === id)) {
      this.aiTools = this.aiTools.filter(tool => tool.pluginId !== id)
      this.toolsChanged()
    }
    this.toasts = this.toasts.filter(toast => toast.pluginId !== id)
    for (const key of [...this.reported]) if (key.startsWith(id + ' ')) this.reported.delete(key)
  }

  private track(instance: Instance, dispose: () => void): Dispose {
    let done = false
    const once = () => {
      if (done) return
      done = true
      instance.disposers.delete(once)
      dispose()
    }
    instance.disposers.add(once)
    return once
  }

  /** Records the latest runtime error of a loaded plugin for the Plugins dialog. */
  private note(pluginId: string, text: string) {
    const status = this.status[pluginId]
    if (status && status.error !== text) status.error = text
  }

  /** Runs plugin code that a user action triggered and reports a failure to the user. */
  private invoke(pluginId: string, label: string, run: () => unknown) {
    const fail = (cause: unknown) => {
      console.error('[plugin ' + pluginId + '] ' + label + ' failed', cause)
      const text = label + ': ' + message(cause)
      this.note(pluginId, text)
      this.toast(pluginId, text, true)
    }
    try {
      const result = run()
      if (result instanceof Promise) result.catch(fail)
    } catch (cause) {
      fail(cause)
    }
  }

  private toast(pluginId: string, text: string, failed = false) {
    const id = ++this.toastId
    const source = this.list.find(plugin => plugin.id === pluginId)?.name ?? pluginId
    this.toasts = [...this.toasts.slice(-3), { id, pluginId, source, message: text.slice(0, 400), failed }]
    setTimeout(() => this.dismissToast(id), failed ? 9000 : 5000)
  }

  dismissToast(id: number) {
    if (this.toasts.some(toast => toast.id === id)) this.toasts = this.toasts.filter(toast => toast.id !== id)
  }

  runMastheadButton(entry: MastheadButtonEntry) {
    this.invoke(entry.pluginId, entry.label, () => entry.onClick())
  }

  runSlashCommand(entry: SlashCommandEntry) {
    this.invoke(entry.pluginId, '/' + entry.token, () => entry.run({
      editor: editorAPI, document: activeDocument(), insert: text => editorAPI.insertAtCursor(text),
    }))
  }

  runSelectionAction(entry: SelectionActionEntry, selection: EditorSelection) {
    this.invoke(entry.pluginId, entry.label, () => entry.run({ ...selection }, {
      editor: editorAPI, document: activeDocument(),
      replace: text => replaceRange(selection.start, selection.end, text),
    }))
  }

  /** Calls a panel's render function and reports a failure on the plugin. */
  renderPanel(entry: PanelEntry, container: HTMLElement): (() => void) | undefined {
    try {
      const cleanup = entry.render(container)
      return typeof cleanup === 'function' ? cleanup : undefined
    } catch (cause) {
      console.error('[plugin ' + entry.pluginId + '] panel ' + entry.title + ' failed', cause)
      this.note(entry.pluginId, entry.title + ': ' + message(cause))
      throw cause
    }
  }

  /**
   * Runs a plugin export format on the saved document and saves the result
   * through the native save dialog. Resolves to null if nothing was saved.
   */
  async runExportFormat(entry: ExportFormatEntry) {
    const document = activeDocument()
    if (!document) return null
    let output: ExportOutput
    try {
      output = await entry.run(document)
    } catch (cause) {
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
    if (output === null || output === undefined) return null
    const named = namedExport(output)
    const blob = exportBlob(named ? named.content : output as ExportContent)
    if (blob.size > maxExportBytes) throw new Error('The export exceeds 16 MiB.')
    const name = (typeof named?.filename === 'string' ? named.filename.replace(/\.[^./\\]*$/, '') : '') ||
      document.title || 'Untitled'
    const result = await exportCustom(name + entry.ext, await blobBase64(blob))
    return result.cancelled || !result.path ? null : { path: result.path, filename: result.filename }
  }

  private register<T extends Owned>(instance: Instance, read: () => T[], write: (next: T[]) => void, entry: T) {
    if (read().some(item => item.key === entry.key)) throw new Error(entry.key + ' is already registered.')
    write([...read(), entry])
    return this.track(instance, () => write(read().filter(item => item !== entry)))
  }

  private createAPI(plugin: PluginInfo, instance: Instance): FusedocsPluginAPI {
    const id = plugin.id
    const live = () => {
      if (!instance.active) throw new Error('Plugin ' + id + ' is not active.')
    }
    const key = (kind: string, name: string) => id + ':' + kind + ':' + name

    return {
      plugin: { id, name: plugin.name, version: plugin.version },
      hooks: {
        addAction: (name, fn, priority) => { live(); return hooks.addAction(name, fn, priority, id) },
        addFilter: (name, fn, priority) => { live(); return hooks.addFilter(name, fn, priority, id) },
        doAction: (name, ...args) => hooks.doAction(name, ...args),
        applyFilters: (name, value, ...args) => hooks.applyFilters(name, value, ...args),
      },
      editor: editorAPI,
      commands: {
        registerSlashCommand: command => {
          live()
          const token = command?.id
          if (typeof token !== 'string' || !slashPattern.test(token)) {
            throw new TypeError('A slash command id must be lowercase letters, digits or hyphens.')
          }
          if (builtinSlashCommands.some(item => item.token === token) ||
              this.slashCommands.some(item => item.token === token)) {
            throw new Error('The slash command /' + token + ' already exists.')
          }
          const entry: SlashCommandEntry = { key: key('command', token), pluginId: id, token,
            name: requireText(command.name, 'A slash command name', 40),
            description: optionalText(command.description, 160), run: requireFunction(command.run, 'run') }
          return this.register(instance, () => this.slashCommands, next => { this.slashCommands = next }, entry)
        },
      },
      ui: {
        registerMastheadButton: button => {
          live()
          const entry: MastheadButtonEntry = { key: key('button', requireId(button?.id, 'A masthead button')), pluginId: id,
            label: requireLabel(button.label, 'A masthead button label'), title: optionalText(button.title, 120),
            onClick: requireFunction(button.onClick, 'onClick') }
          return this.register(instance, () => this.mastheadButtons, next => { this.mastheadButtons = next }, entry)
        },
        registerPanel: panel => {
          live()
          const dockId: PluginPanelId = `plugin:${id}:${requireId(panel?.id, 'A panel')}`
          const entry: PanelEntry = { key: dockId, pluginId: id, dockId, title: requireText(panel.title, 'A panel title', 40),
            render: requireFunction(panel.render, 'render') }
          const remove = this.register(instance, () => this.panels, next => { this.panels = next }, entry)
          layout.register(dockId, panel.defaultSide === 'left' ? 'left' : 'right', panel.defaultVisible !== false)
          const dispose = this.track(instance, () => { layout.unregister(dockId); remove() })
          const docked = () => instance.active && this.panels.includes(entry)
          const handle: PanelHandle = {
            show: () => { if (docked()) layout.show(dockId, true) },
            hide: () => { if (docked()) layout.show(dockId, false) },
            toggle: () => { if (docked()) layout.toggle(dockId) },
            dispose,
          }
          return handle
        },
        registerSelectionAction: action => {
          live()
          const entry: SelectionActionEntry = { key: key('selection', requireId(action?.id, 'A selection action')), pluginId: id,
            label: requireLabel(action.label, 'A selection action label'), title: optionalText(action.title, 120),
            run: requireFunction(action.run, 'run') }
          return this.register(instance, () => this.selectionActions, next => { this.selectionActions = next }, entry)
        },
        registerExportFormat: format => {
          live()
          const ext = typeof format?.ext === 'string' ? format.ext.trim().toLowerCase().replace(/^\.?/, '.') : ''
          if (!/^\.[a-z0-9]{1,10}$/.test(ext)) throw new TypeError('An export format needs a short alphanumeric extension.')
          const color = typeof format.color === 'string' && CSS.supports('color', format.color) ? format.color : ''
          const entry: ExportFormatEntry = { key: key('export', requireId(format.id, 'An export format')), pluginId: id,
            label: requireLabel(format.label, 'An export format label'), ext, color, run: requireFunction(format.run, 'run') }
          return this.register(instance, () => this.exportFormats, next => { this.exportFormats = next }, entry)
        },
        injectCSS: css => {
          live()
          if (typeof css !== 'string') throw new TypeError('injectCSS needs a string of CSS.')
          const style = document.createElement('style')
          style.dataset.pluginId = id
          style.textContent = css
          document.head.append(style)
          return this.track(instance, () => style.remove())
        },
        notify: text => {
          live()
          const note = typeof text === 'string' ? text.trim() : ''
          if (note) this.toast(id, note)
        },
      },
      ai: {
        registerTool: tool => {
          live()
          const name = tool?.name
          if (typeof name !== 'string' || !toolPattern.test(name)) {
            throw new TypeError('An AI tool name must start with a lowercase letter and use lowercase letters, digits or underscores.')
          }
          const schema = tool.inputSchema ?? { type: 'object', properties: {} }
          let inputSchema: Record<string, unknown>
          try {
            if (schema === null || typeof schema !== 'object' || Array.isArray(schema)) throw new TypeError('not an object')
            const encoded = JSON.stringify(schema)
            if (encoded.length > maxSchemaLength) throw new RangeError('too large')
            inputSchema = JSON.parse(encoded)
          } catch {
            throw new TypeError('An AI tool inputSchema must be a JSON Schema object up to 16 KiB.')
          }
          const entry: AIToolEntry = { key: key('tool', name), pluginId: id, name,
            description: requireText(tool.description, 'An AI tool description', 500), inputSchema,
            execute: requireFunction(tool.execute, 'execute') }
          if (this.aiTools.some(item => item.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          this.aiTools = [...this.aiTools, entry]
          this.toolsChanged()
          return this.track(instance, () => {
            this.aiTools = this.aiTools.filter(item => item !== entry)
            this.toolsChanged()
          })
        },
      },
      storage: {
        get: async () => ({ ...(await pluginService.GetPluginSettings(id)) }),
        set: async data => {
          if (data === null || typeof data !== 'object' || Array.isArray(data)) {
            throw new TypeError('Plugin storage holds one JSON object.')
          }
          await pluginService.SetPluginSettings(id, data)
        },
      },
      workspace: {
        listDocuments: async () => studio.documents.map(pluginDocument),
        getDocument: async documentId => pluginDocument(await writing.GetDocument(documentId)),
        createDocument: async input => {
          live()
          const projectId = studio.projectId
          if (!projectId) throw new Error('No folder is open.')
          const folderId = typeof input?.folderId === 'string' && input.folderId ? input.folderId : null
          const siblings = studio.documents.filter(item => item.folderId === folderId)
          const created = await writing.CreateDocument({ ...record(), projectId, folderId,
            title: requireText(input?.title, 'A document title', 300), body: typeof input.body === 'string' ? input.body : '',
            position: Math.max(-1, ...siblings.map(item => item.position)) + 1,
            kind: DocumentKind.DocumentNote, customTypeId: null, styleId: null })
          return pluginDocument(created)
        },
        updateDocument: async (documentId, patch) => {
          live()
          const changes = {
            ...(typeof patch?.title === 'string' && { title: patch.title }),
            ...(typeof patch?.body === 'string' && { body: patch.body }),
          }
          if (editor.draft?.document.id === documentId) {
            // Edit the open document through the editor so the canvas and autosave stay in step.
            if (!canEdit()) throw new Error('The open document cannot be edited right now.')
            editor.editDocument(changes)
            if (!await editor.flush() || !editor.draft) throw new Error(editor.error || 'The document could not be saved.')
            return pluginDocument(editor.draft.document)
          }
          const current = await writing.GetDocument(documentId)
          return pluginDocument(await writing.UpdateDocument({ ...current, ...changes }, current.version))
        },
        listFolders: async () => {
          const projectId = studio.projectId
          const folders = projectId ? await workspace.ListFolders(projectId, null) : []
          return (folders ?? []).map(({ id: folderId, name, parentId }) => ({ id: folderId, name, parentId }))
        },
      },
    }
  }
}

export const plugins = new PluginRuntime()
