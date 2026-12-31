// Loads enabled plugins as ES modules, hands each one its API, and removes
// everything a plugin registered when it is disabled, reloaded or removed.
import { pluginDeleteAnchor } from './deleteInvocation'
import type { DeleteAnchor } from '../components/deleteAnchor'
import { exportCustom, saveCustomExportBytes } from '../api/exports'
import { errorMessage } from '../api/errors'
import {
  base64ToBytes, bytesToBase64, getSafeMode, markBootHealthy, netCancel, netRequest, netSocketClose, netSocketOpen, netSocketSend,
  netStream, onPluginsChanged, onPluginToolCall, pluginHost, PluginNetError, pluginService, setSafeMode,
  type NetWireRequest, type PluginInfo, type PluginToolCall, type SafeModeStatus, type SettingField,
} from '../api/plugins'
import { fileEditors } from './fileEditors.svelte'
import { DocumentKind, library, record, RevisionSource, workspace, type Document } from '../api/workspace'
import { writing } from '../api/writing'
import { commands as builtinSlashCommands } from '../editor/commands'
import { remapRanges, type TextEdit } from '../editor/decorations'
import { measureDocument } from '../editor/stats'
import { encodeMediaPath } from '../media'
import { editor } from '../stores/editor.svelte'
import { layout, type PluginPanelId } from '../stores/layout.svelte'
import { modeForKind, workspaceMode, type PluginWorkspaceMode } from '../stores/mode.svelte'
import { settings as appSettings } from '../stores/settings.svelte'
import { studio } from '../stores/workspace.svelte'
import { hooks, pluginDocument, setHookFailureSink, type PluginDocument } from './core.svelte'
import {
  editorBridge, type EditorBlock, type EditorSelection, type PluginDeckDesignCatalog,
  type PluginDeckDesignPatch, type SlideInput, type SlidePatch, type StudioMode,
} from './editorBridge'
import { applyExportBefore, setUnknownHookSink } from './hooks'
import { keybindings } from './keybindings'
import { JobScheduler, type RunningJob } from './jobs'
import { hookPermission, METHOD_PERMISSIONS, permissionError, RUNTIME_PERMISSIONS, type PluginPermission } from './permissions'
import {
  maxProvidersPerPlugin, PROVIDER_CALL_EVENT, PROVIDER_CANCEL_EVENT, ProviderCalls, registeredProvider,
  type ProviderCallEvent, type RegisteredProvider,
} from './providerBridge'
import {
  maxVoiceProvidersPerPlugin, registeredVoiceProvider, type RegisteredVoiceProvider,
} from './voiceBridge'
import { registerCreditBalance } from './credits.svelte'
import { notifyProvidersSynced } from '../ai/providers'
import { Events } from '../core/runtime'
import { cleanStylesheet, sanitizePluginHTML, scopeStylesheet, targetsCoreChrome, validScope } from './sanitize'
import type {
  BlockDirection, BlockProcessor, FoldProvider, GutterProvider, HoverCardAction, HoverContext, HoverProvider, InlineWidget, InlineWidgetContext,
  Keymap, KeymapContext, Suggester, SuggesterContext, SuggesterMatch, SuggestionItem,
  AIProviderDefinition, AIToolDefinition, BlockRenderer, DataEntry, DataScope, DownloadToDataOptions, DownloadToDataResult, ChatCommandDefinition, ChatMessageInfo, ConfirmOptions, ContextMenuContext, ContextMenuItem,
  ContextMenuTarget, ContextProviderDefinition, CoreStatusSlot, Decoration, Dispose, DocumentKindDefinition, DocumentViewDefinition,
  DocumentViewHandle, ExportContent, ExportFormatDefinition, ExportOutput, EdzetPluginAPI, ImporterDefinition,
  InlineActionContext, InlineActionDefinition, InputRule, MastheadButton, MessageActionDefinition, ModalDefinition,
  NetRequestOptions, NetResponse, NetServerSentEvent, NetStreamHandle, NetStreamOptions, OAuthOptions, OAuthResult,
  PluginDBOptions, PluginDBStatement, PluginDBMigration, PluginScriptRequest,
  PluginWebSocket, IndicatorTone, PanelDefinition, PanelHandle, PanelUpdate, PluginCommand, PluginEditorAPI, PluginFileEditorRegistration, PluginModule, PublisherDefinition, QuickPickItem,
  CreditBalanceDefinition, QuickPickOptions, SelectionAction, SettingsScope, SidebarBadge, SlashCommand, StatusItemDefinition, StatusItemHandle,
  ActivityIndicatorAction, ActivityIndicatorDefinition, ActivityIndicatorHandle, ActivityIndicatorUpdate,
  IndexedDocument, IndexFilter, JobContext, JobRunContext, SearchDocumentsOptions, SearchProvider, SearchProviderMatch, VaultTask, VisibilityContext, When,
  SettingsTabContext, SettingsTabDefinition, VoiceProviderDefinition, VoiceState, WorkspacePageDefinition, WorkspacePageHandle, WorkspaceTabDefinition, WorkspaceTabHandle,
} from './types'

export type PluginState = 'loading' | 'active' | 'failed'
export interface PluginStatus { state: PluginState; error: string }

interface Owned { key: string; pluginId: string }
/** How long the command palette waits for one search provider. */
const searchProviderTimeoutMs = 4000
export interface SlashCommandEntry extends Owned { token: string; name: string; description: string; run: SlashCommand['run'] }
export interface MastheadButtonEntry extends Owned {
  label: string; title: string; icon: string; when?: When; modes?: StudioMode[]; active?: () => boolean
  popover?: MastheadButton['popover']; onClick: () => unknown
}
export interface PanelEntry extends Owned {
  dockId: PluginPanelId; title: string
  /** A Lucide icon name for the right sidebar rail: the panel's own, else the plugin's manifest icon. */
  icon: string
  tooltip?: string
  badgeText?: string
  tone?: IndicatorTone
  active?: boolean
  render: PanelDefinition['render']
}

class PanelRecord implements PanelEntry {
  readonly key: string
  readonly pluginId: string
  readonly dockId: PluginPanelId
  readonly render: PanelDefinition['render']
  title = $state('')
  icon = $state('')
  tooltip = $state('')
  badgeText = $state('')
  tone = $state<IndicatorTone>('default')
  active = $state(false)

  constructor(init: { key: string; pluginId: string; dockId: PluginPanelId; title: string; icon: string; render: PanelDefinition['render'] }) {
    this.key = init.key
    this.pluginId = init.pluginId
    this.dockId = init.dockId
    this.render = init.render
    this.title = init.title
    this.icon = init.icon
  }
}

export interface ActivityIndicatorActionEntry {
  id: string
  label: string
  title: string
  icon: string
  tone: IndicatorTone
  disabled: boolean
  onClick: () => unknown
}

export interface ActivityIndicatorEntry extends Owned {
  id: string
  label: string
  tooltip: string
  icon: string
  tone: IndicatorTone
  visible: boolean
  active: boolean
  onClick?: () => unknown
  actions: ActivityIndicatorActionEntry[]
}
export interface SelectionActionEntry extends Owned { label: string; title: string; run: SelectionAction['run'] }
export interface ExportFormatEntry extends Owned { label: string; ext: string; color: string; run: ExportFormatDefinition['run'] }
export interface AIToolEntry extends Owned {
  name: string; description: string; inputSchema: Record<string, unknown>; execute: AIToolDefinition['execute']
}
export interface SearchProviderEntry extends Owned { id: string; label: string; icon: string; query: SearchProvider['query'] }
/** One match of a search provider, ready for the command palette. */
export interface SearchResult {
  key: string; pluginId: string; label: string; icon: string; title: string; subtitle: string
  documentId: string; onSelect?: SearchProviderMatch['onSelect']
}
export interface CommandEntry extends Owned {
  id: string; name: string; description: string; category: string; shortcut: string; when?: When; run: PluginCommand['run']
}
export interface DocumentViewEntry extends Owned {
  label: string; icon: string; mode: 'replace' | 'split'; when?: When; modes?: StudioMode[]
  render: DocumentViewDefinition['render']; onUpdate?: DocumentViewDefinition['onUpdate']
}
export interface StatusItemEntry extends Owned {
  align: 'left' | 'right'; priority: number; text: string; tooltip: string; icon: string; when?: When; modes?: StudioMode[]
  onClick?: StatusItemDefinition['onClick']
  /** The part of Edzet's own status strip this item stands in for while it shows. */
  replacesCoreSlot?: CoreStatusSlot
}
export interface ContextMenuEntry extends Owned {
  target: ContextMenuTarget; label: string; icon: string; when?: ContextMenuItem['when']; run: ContextMenuItem['run']
}
export interface SidebarBadgeEntry extends Owned { forDocument?: SidebarBadge['forDocument']; forFolder?: SidebarBadge['forFolder'] }
/**
 * What renders one fence language. `renderStatic` returns HTML, for exported
 * files and for renderers without live DOM; `mount` draws live DOM.
 */
export interface BlockRendererEntry extends Owned {
  language: string
  renderStatic?: (source: string, context: { documentId: string; direction: BlockDirection }) => string
  mount?: BlockProcessor['render']
}
export interface SuggesterEntry extends Owned {
  trigger: string | RegExp; onTrigger?: Suggester['onTrigger']; getSuggestions: Suggester['getSuggestions']
  onSelect?: Suggester['onSelect']
}
export interface HoverProviderEntry extends Owned { provideHover: HoverProvider['provideHover'] }
export interface GutterProviderEntry extends Owned { provideMarkers: GutterProvider['provideMarkers'] }
export interface FoldProviderEntry extends Owned { provideFoldRanges: FoldProvider['provideFoldRanges'] }
export interface InlineWidgetEntry extends Owned { match: RegExp; render: InlineWidget['render'] }
export interface KeymapEntry extends Owned { priority: number; handleKeydown: Keymap['handleKeydown'] }
/** A margin mark of a gutter provider, placed on its block. */
export interface PlacedGutterMarker {
  key: string; pluginId: string; blockStart: number; icon: string; text: string; title: string; onClick?: () => unknown
}
/** A fold range of a fold provider, snapped to the blocks it covers. */
export interface PlacedFold { key: string; pluginId: string; headStart: number; end: number; label: string }
/** A hover card ready to show: its HTML is already sanitized. */
export interface PlacedHoverCard {
  pluginId: string
  title: string
  text: string
  html: string
  actions?: HoverCardAction[]
}
/** What a live block is mounted with. */
export interface BlockMountParams {
  language: string
  source: string
  documentId?: string
  blockStart?: number
  blockEnd?: number
  direction?: BlockDirection
  /** Writes a new fence source into the document. Absent where the block is not in an editable document. */
  updateSource?: (next: string) => void
}
/** The most cells one sheets.readRange or sheets.setCellValues call covers. */
export const maxSheetCells = 20000
/** Chords that belong to Edzet: plugin keymaps never see them. */
export function reservedChord(event: { key: string; metaKey?: boolean; ctrlKey?: boolean; altKey?: boolean }) {
  if (!(event.metaKey || event.ctrlKey) || event.altKey) return false
  return ['\\', 's', 'k', 'p'].includes(String(event.key).toLowerCase())
}
const placeholderEscapes: Record<string, string> = { '&': '&amp;', '"': '&quot;', '<': '&lt;', '>': '&gt;' }
/** The placeholder a live block is mounted into once the Markdown around it is in the page. */
export function liveBlockPlaceholder(language: string, source: string) {
  return '<div class="plugin-block-live" data-block-language="' + language.replace(/[^a-z0-9_+#.-]/g, '') +
    '" data-block-source="' + source.replace(/[&"<>]/g, char => placeholderEscapes[char]) + '"></div>'
}
export interface InputRuleEntry extends Owned { match: RegExp; replace: InputRule['replace'] }
export interface DecorationEntry extends Owned { group: string; documentId: string; decorations: Decoration[] }
export interface InlineActionEntry extends Owned {
  id: string; label: string; hint: string; icon: string; scope: 'selection' | 'line' | 'both'
  prompt: string; systemHint: string; run?: InlineActionDefinition['run']; onApply?: InlineActionDefinition['onApply']; when?: When
}
export interface ChatCommandEntry extends Owned { token: string; name: string; description: string; run: ChatCommandDefinition['run'] }
export interface ContextProviderEntry extends Owned { label: string; description: string; provide: ContextProviderDefinition['provide'] }
export interface MessageActionEntry extends Owned {
  label: string; icon: string; when?: MessageActionDefinition['when']; run: MessageActionDefinition['run']
}
export interface ImporterEntry extends Owned { label: string; extensions: string[]; import: ImporterDefinition['import'] }
export interface PublisherEntry extends Owned { label: string; icon: string; publish: PublisherDefinition['publish'] }
export interface DocumentKindEntry extends Owned { spec: DocumentKindDefinition }
/** A Document subtype and the plugin it belongs to, whether declared in a manifest or registered. */
export interface DocumentKindInfo { pluginId: string; spec: DocumentKindDefinition }
/** A workspace tab (slot) or page (no slot). Its key is the workspace mode it shows in. */
export interface WorkspaceTabEntry extends Owned {
  mode: PluginWorkspaceMode; id: string; label: string; title: string; icon: string; slot: boolean
  render: WorkspaceTabDefinition['render']
}
export interface SettingsTabEntry extends Owned { id: string; title: string; icon: string; render: SettingsTabDefinition['render'] }

export interface SettingsGroup { title: string; fields: SettingField[] }
export interface SettingsSection { title: string; groups: SettingsGroup[] }

const present = (value: unknown) => value !== undefined && value !== null

/**
 * Whether a settings field shows for these values. A field with a `when`
 * shows while the field it names has the wanted value, and only while that
 * field shows too.
 */
export function settingVisible(field: SettingField, values: Record<string, unknown>, schema: readonly SettingField[] = [],
  depth = 0): boolean {
  const when = field.when
  if (!when?.key) return true
  const value = values[when.key]
  const holds = present(when.truthy) ? !!value === when.truthy
    : present(when.equals) ? value === when.equals
    : present(when.notEquals) ? value !== when.notEquals : true
  if (!holds) return false
  const controller = schema.find(item => item.key === when.key)
  // A chain of conditions is followed a few steps; a loop simply ends it.
  return !controller || depth > 8 || settingVisible(controller, values, schema, depth + 1)
}

/**
 * A settings schema as sections of groups, keeping the declared order and
 * leaving out the fields whose `when` hides them. Fields without a section
 * or a group come under an empty title.
 */
export function settingsLayout(schema: readonly SettingField[] | null | undefined, values: Record<string, unknown>): SettingsSection[] {
  const sections: SettingsSection[] = []
  for (const field of schema ?? []) {
    if (!settingVisible(field, values, schema ?? [])) continue
    const title = field.section ?? ''
    let section = sections.find(item => item.title === title)
    if (!section) sections.push(section = { title, groups: [] })
    const name = field.group ?? ''
    let group = section.groups.find(item => item.title === name)
    if (!group) section.groups.push(group = { title: name, fields: [] })
    group.fields.push(field)
  }
  return sections
}

/** Frontmatter keys Edzet owns, which a kind's frontmatterDefaults never set. */
const reservedFrontmatter = new Set(['edzet', 'fuse', 'dives', 'id', 'title', 'kind', 'direction', 'version', 'created', 'updated',
  'createdat', 'updatedat', 'meta', 'html_css', 'htmlcss', 'style_id', 'styleid', 'position', 'folder', 'project'])
const builtinKinds = new Set<string>([...Object.values(DocumentKind), 'presentation', 'spreadsheet', 'canvas'])

/** What a kind's frontmatterDefaults add to a new document: its meta map and an optional direction. */
export function kindFrontmatter(defaults: Record<string, unknown> | null | undefined) {
  const meta: Record<string, unknown> = {}
  let direction: 'rtl' | 'ltr' | 'auto' | undefined
  for (const [key, value] of Object.entries(defaults ?? {})) {
    if (key === 'direction' && (value === 'rtl' || value === 'ltr' || value === 'auto')) direction = value
    if (reservedFrontmatter.has(key.toLowerCase()) || value === undefined || value === null) continue
    meta[key] = value
  }
  return { meta, direction }
}

interface TemplateLike { id: string; name: string; content: unknown }

/** The body of the template a kind names: by id, as one of the plugin's own templates, or by name. */
export function kindTemplateBody(templates: readonly TemplateLike[], pluginId: string, name: string | undefined): string {
  if (!name) return ''
  const found = templates.find(item => item.id === name) ?? templates.find(item => item.id === 'plugin:' + pluginId + ':' + name) ??
    templates.find(item => item.name === name)
  let content: unknown = found?.content
  if (typeof content === 'string') {
    try { content = JSON.parse(content) } catch { return '' }
  }
  const body = (content as { body?: unknown } | null | undefined)?.body
  return typeof body === 'string' ? body : ''
}

export interface ActiveModal {
  pluginId: string; title: string; size: 'small' | 'medium' | 'large'; render: ModalDefinition['render']; close: () => void
}
export interface ActiveConfirm {
  anchor?: DeleteAnchor
  pluginId: string; title: string; message: string; confirmLabel: string; danger: boolean; resolve: (ok: boolean) => void
}
export interface ActiveQuickPick {
  pluginId: string; title: string; placeholder: string; items: QuickPickItem[]; resolve: (item: QuickPickItem | null) => void
}
export interface ActivePublish {
  key: string; pluginId: string; label: string; status: 'running' | 'done' | 'failed' | 'cancelled'
  message: string; fraction: number | null; url: string; cancel: () => void
}

export type PluginLogLevel = 'info' | 'warn' | 'error'
export interface PluginLogEntry { time: number; level: PluginLogLevel; source: string; message: string }
export interface ToolTestResult { ok: boolean; output: string; error: string; durationMs: number }
/** A cleanup for a render that finishes later; `ready` rejects if the render fails. */
export type RenderCleanup = (() => void) & { ready?: Promise<void> }

export interface PluginToast { id: number; pluginId: string; source: string; message: string; failed: boolean }

interface Instance {
  id: string
  revision: number
  active: boolean
  deactivating: boolean
  settingsListeners: Set<(values: Record<string, unknown>) => void>
  module: PluginModule | null
  disposers: Set<() => void>
  /** The plugin's schedules and long jobs. Cleanup disposes it, which stops them all. */
  jobs: JobScheduler | null
  /**
   * The instance's session token. Go reads the plugin's identity from it on
   * every call the plugin's API makes. It never reaches the plugin, a log or
   * the DOM.
   */
  session: string
}

/** The same ids the backend accepts (internal/plugins/manifest.go). */
export const idPattern = /^[a-z0-9][a-z0-9_-]{0,63}$/
/** After the plugins loaded, how long the app must stay up to count as a healthy boot. */
const healthyBootDelay = 10_000
const slashPattern = /^[a-z0-9][a-z0-9-]{0,31}$/
const toolPattern = /^[a-z][a-z0-9_]{0,47}$/
const maxSchemaLength = 16 * 1024
const maxToolResultLength = 512 * 1024
// Shorter than the backend's 15 second wait, so the AI gets this clearer error.
// A tool call may stay silent this long. It is a little under Go's 15 s
// inactivity timeout, so the plugin's own error reaches the caller first.
const toolTimeout = 14_000
// Heartbeats extend a call up to this, a little under Go's 5 minutes.
const toolMaxDuration = 295_000
// Go hears at most one heartbeat per this many milliseconds.
const toolProgressGap = 250
const maxProgressMessage = 500
const maxExportBytes = 16 * 1024 * 1024
const activateTimeout = 10_000
const deactivateTimeout = 3_000
const maxLogEntries = 100
const maxMediaBytes = 16 * 1024 * 1024
const themeStorageKey = 'edzet:active-theme'

// ---- Plugin data, served by Go under /edzet-plugin-io/ ----
//
// File contents stream over HTTP, so a large model never has to fit in one
// message. Go names the plugin by the session token alone. The token rides in
// a header of a fetch taken before any plugin loads.
const nativeFetch = globalThis.fetch.bind(globalThis)
const ioOrigin = (globalThis.location?.origin ?? '') + '/edzet-plugin-io/'
const dataChunkBytes = 4 * 1024 * 1024
const minDataChunkBytes = 64 * 1024
const maxDataChunkBytes = 16 * 1024 * 1024

function dataScope(scope: unknown): DataScope {
  if (scope === undefined || scope === null) return 'global'
  if (scope !== 'global' && scope !== 'vault') throw new TypeError('A data scope is "global" or "vault".')
  return scope
}

/**
 * The same rules Go enforces, checked first because a webview would
 * otherwise resolve ".." inside the request URL before Go sees it.
 */
function dataPath(path: unknown, allowTop = false) {
  if (allowTop && (path === undefined || path === null || path === '')) return ''
  if (typeof path !== 'string' || !path || path.length > 1024 || path.startsWith('/') || /[\\:*?"<>|\u0000-\u001f\u007f]/.test(path) ||
    path.split('/').some(part => part === '' || part === '.' || part === '..')) {
    throw new TypeError('A data path is relative, such as "models/base.bin": no "..", no absolute paths and no backslashes.')
  }
  return path
}

function dataUrl(scope: DataScope, path: string, query = '') {
  return ioOrigin + 'data/' + scope + '/' + path.split('/').map(encodeURIComponent).join('/') + query
}

function wholeNumber(value: unknown, what: string) {
  if (value === undefined) return undefined
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new TypeError(what + ' is a whole number, 0 or more.')
  return value
}

function dataBytes(data: unknown): Uint8Array {
  if (data instanceof Uint8Array) return data
  if (data instanceof ArrayBuffer) return new Uint8Array(data)
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength)
  throw new TypeError('File data is a Uint8Array, ArrayBuffer or Blob.')
}

/** One call to /edzet-plugin-io/. Throws Go's own reason when it refuses. */
async function ioFetch(session: string, method: string, url: string,
  options: { body?: BodyInit; headers?: Record<string, string>; signal?: AbortSignal } = {}) {
  // Objects without a prototype: a getter on Object.prototype must not see the token.
  const headers = Object.assign(Object.create(null), options.headers, { 'X-Edzet-Plugin-Session': session })
  const init = Object.assign(Object.create(null), { method, headers, cache: 'no-store', signal: options.signal },
    options.body !== undefined && { body: options.body })
  const aborted = () => new DOMException('The request was aborted.', 'AbortError')
  if (options.signal?.aborted) throw aborted()
  let response: Response
  try {
    response = await nativeFetch(url, init as RequestInit)
  } catch {
    if (options.signal?.aborted) throw aborted()
    throw new PluginNetError('Edzet could not reach the plugin data.', 'unavailable', 0)
  }
  if (response.ok) return response
  let text = 'The request failed.'
  let code = 'unavailable'
  try {
    const failure = await response.json() as { error?: unknown; code?: unknown }
    if (typeof failure?.error === 'string') text = failure.error
    if (typeof failure?.code === 'string') code = failure.code
  } catch { /* Not a JSON error. */ }
  if (code === 'aborted') throw aborted()
  throw new PluginNetError(text, code, response.status)
}

/** The JSON lines of a streamed answer, one at a time. */
async function* jsonLines(response: Response): AsyncGenerator<Record<string, unknown>, void, void> {
  const decoder = new TextDecoder()
  let pending = ''
  const take = function* (final: boolean) {
    const lines = pending.split('\n')
    pending = final ? '' : lines.pop() ?? ''
    for (const line of lines) if (line.trim()) yield JSON.parse(line) as Record<string, unknown>
  }
  if (!response.body) {
    pending = await response.text()
    yield* take(true)
    return
  }
  const reader = response.body.getReader()
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      pending += decoder.decode(value, { stream: true })
      yield* take(false)
    }
    pending += decoder.decode()
    yield* take(true)
  } finally {
    reader.releaseLock()
  }
}
const noTheme = 'none'

const message = (cause: unknown) => errorMessage(cause) || 'Unknown error'

/** What a stored secret is shown as, the same word Go uses. */
export const REDACTED = '[REDACTED]'
const minRedactLength = 6
const secretKeyPattern = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/

/** Replaces every known secret value in a text, longest first. Values under 6 characters are left alone. */
export function redactSecrets(text: string, values: Iterable<string>) {
  if (!text) return text
  let result = text
  for (const value of [...values].sort((a, b) => b.length - a.length)) {
    if (value.length < minRedactLength) continue
    result = result.split(value).join(REDACTED)
    // The same value as it reads inside a JSON string.
    const escaped = JSON.stringify(value).slice(1, -1)
    if (escaped !== value) result = result.split(escaped).join(REDACTED)
  }
  return result
}

/** Parses a text/event-stream body into events, across chunk borders. */
export async function* parseServerSentEvents(chunks: AsyncIterable<Uint8Array>): AsyncGenerator<NetServerSentEvent, void, void> {
  const decoder = new TextDecoder()
  let pending = ''
  let event = ''
  let data: string[] = []
  let id = ''
  const lines = function* (final: boolean) {
    let pos = 0
    const len = pending.length
    let i = 0
    while (i < len) {
      const ch = pending.charCodeAt(i)
      if (ch === 10) {
        yield pending.slice(pos, i)
        i++
        pos = i
      } else if (ch === 13) {
        // A lone \r at the end of a chunk may be half of \r\n.
        if (!final && i === len - 1) break
        yield pending.slice(pos, i)
        i += (i + 1 < len && pending.charCodeAt(i + 1) === 10) ? 2 : 1
        pos = i
      } else {
        i++
      }
    }
    if (pos > 0) pending = pending.slice(pos)
    if (final && pending) {
      const line = pending
      pending = ''
      yield line
    }
  }
  const take = function* (final: boolean): Generator<NetServerSentEvent> {
    for (const line of lines(final)) {
      if (line === '') {
        if (data.length) yield { event: event || 'message', data: data.join('\n'), id }
        event = ''
        data = []
        continue
      }
      if (line.startsWith(':')) continue
      const colon = line.indexOf(':')
      const field = colon < 0 ? line : line.slice(0, colon)
      const value = colon < 0 ? '' : line.slice(colon + 1).replace(/^ /, '')
      if (field === 'event') event = value
      else if (field === 'data') data.push(value)
      else if (field === 'id' && !value.includes('\0')) id = value
    }
  }
  for await (const chunk of chunks) {
    pending += decoder.decode(chunk, { stream: true })
    yield* take(false)
  }
  pending += decoder.decode()
  yield* take(true)
  if (data.length) yield { event: event || 'message', data: data.join('\n'), id }
}

function requireId(value: unknown, what: string) {
  if (typeof value !== 'string' || !idPattern.test(value)) {
    throw new TypeError(what + ' needs an id of lowercase letters, digits, hyphens or underscores.')
  }
  return value
}

/** A kind filter as the list Go takes. */
function kindList(kind: unknown): string[] {
  return (Array.isArray(kind) ? kind : kind == null ? [] : [kind]).filter(item => typeof item === 'string' && item) as string[]
}

/** Metadata predicates as plain JSON, or an empty map. */
function metaFilter(meta: unknown): Record<string, any> {
  if (!meta || typeof meta !== 'object' || Array.isArray(meta)) return {}
  return JSON.parse(JSON.stringify(meta)) as Record<string, any>
}

function requireText(value: unknown, what: string, limit: number) {
  const text = typeof value === 'string' ? value.trim().replace(/\s+/g, ' ') : ''
  if (!text || text.length > limit) throw new TypeError(what + ' must be 1 to ' + limit + ' characters.')
  return text
}

/** Labels stay as short as the rest of the Edzet chrome. */
function requireLabel(value: unknown, what: string) {
  const label = requireText(value, what, 28)
  if (label.split(' ').length > 3) throw new TypeError(what + ' must be at most three words.')
  return label
}

function optionalText(value: unknown, limit: number) {
  return typeof value === 'string' ? value.trim().slice(0, limit) : ''
}

function isRegExp(value: unknown): value is RegExp {
  return value instanceof RegExp || Object.prototype.toString.call(value) === '[object RegExp]'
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
  return '/edzet-plugins/' + id + '/' + path.split('/').map(encodeURIComponent).join('/') + '?v=' + token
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

/** Offsets in the selection API count from this normalized text. */
const content = () => (editor.draft?.document.body ?? '').replace(/\r\n?/g, '\n')
const selection = () => currentBridge()?.getSelection() ?? null

function insertAtCursor(text: string) {
  const at = selection()
  if (at) return replaceRange(at.end, at.end, text)
  const body = content()
  const gap = !body.trim() ? '' : body.endsWith('\n\n') ? '' : body.endsWith('\n') ? '\n' : '\n\n'
  return setContent(body + gap + text)
}

/** Blocks separated by blank lines, for when no canvas is attached. */
function plainBlocks(body: string): EditorBlock[] {
  const blocks: EditorBlock[] = []
  for (const match of body.matchAll(/(?:[^\n]*\S[^\n]*(?:\n|$))+/g)) {
    const text = match[0].replace(/\n$/, '')
    const type = /^ {0,3}#{1,6} /.test(text) ? 'heading' : /^ {0,3}(```|~~~)/.test(text) ? 'code'
      : /^ {0,3}>/.test(text) ? 'quote' : /^ {0,3}([-+*]|\d+[.)]) /.test(text) ? 'list' : 'paragraph'
    blocks.push({ index: blocks.length, type, start: match.index, end: match.index + text.length, text })
  }
  return blocks
}

const folderOf = ({ id, name, parentId }: { id: string; name: string; parentId: string | null }) => ({ id, name, parentId })

function requireProject() {
  const projectId = studio.projectId
  if (!projectId) throw new Error('No folder is open.')
  return projectId
}

function mediaURL(path: string) {
  return '/edzet-media/' + encodeMediaPath(path.replace(/^\/+/, ''))
}

/** Docs, Slides or Sheets: the mode of the open item, or the mode in view when nothing is open. */
function studioMode(): StudioMode {
  const kind = editor.draft?.document.kind
  return kind ? modeForKind(kind) : workspaceMode.core
}

function visibility(): VisibilityContext {
  const document = activeDocument()
  return { document, kind: document?.kind ?? '', selection: selection(), mode: studioMode() }
}

/** The deck or workbook of the open document, or null. */
function slidesBridge() {
  const bridge = editorBridge.slides
  return bridge && bridge.documentId === editor.draft?.document.id ? bridge : null
}
function sheetsBridge() {
  const bridge = editorBridge.sheets
  return bridge && bridge.documentId === editor.draft?.document.id ? bridge : null
}

/** The modes a `modes` option names, or undefined for the default. */
function modeList(value: unknown): StudioMode[] | undefined {
  if (value === undefined) return undefined
  const all: StudioMode[] = ['documents', 'presentations', 'spreadsheets', 'canvases', 'designs']
  if (!Array.isArray(value) || !value.length || value.some(mode => !all.includes(mode))) {
    throw new TypeError('modes must list documents, presentations, spreadsheets, canvases or designs.')
  }
  return all.filter(mode => value.includes(mode))
}

/** The core status slot a status item replaces, or undefined when it names none. */
function coreSlot(value: unknown): CoreStatusSlot | undefined {
  if (value === undefined) return undefined
  if (value !== 'document-stats') throw new TypeError('replacesCoreSlot must be "document-stats".')
  return value
}

function indicatorTone(value: unknown, fallback: IndicatorTone = 'default'): IndicatorTone {
  if (value === undefined) return fallback
  if (value === 'default' || value === 'accent' || value === 'danger') return value
  throw new TypeError('Indicator tone must be "default", "accent" or "danger".')
}

function parseIndicatorActions(actions: unknown): ActivityIndicatorActionEntry[] {
  if (actions === undefined) return []
  if (!Array.isArray(actions)) throw new TypeError('Activity indicator actions must be an array.')
  if (actions.length > 3) throw new TypeError('An activity indicator may have at most 3 actions.')
  const seen = new Set<string>()
  return actions.map((action: ActivityIndicatorAction) => {
    const actionId = requireId(action?.id, 'An activity indicator action')
    if (seen.has(actionId)) throw new TypeError('Duplicate activity indicator action id: ' + actionId + '.')
    seen.add(actionId)
    return {
      id: actionId,
      label: requireText(action?.label, 'An activity indicator action label', 24),
      title: optionalText(action?.title, 120),
      icon: optionalText(action?.icon, 40),
      tone: indicatorTone(action?.tone, 'default'),
      disabled: Boolean(action?.disabled),
      onClick: requireFunction(action?.onClick, 'onClick'),
    }
  })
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
  /** A request to show one plugin's settings (and one of its tabs), for Setup's deep link. */
  settingsRequest = $state.raw<{ pluginId: string; tab: string; at: number } | null>(null)

  /** Opens Settings on a plugin's page, and on its `tab` when it registered one with that id. */
  openPluginSettings(pluginId: string, tab = '') {
    if (typeof pluginId !== 'string' || !pluginId) return
    this.settingsRequest = { pluginId, tab: typeof tab === 'string' ? tab : '', at: Date.now() }
  }

  /** AI providers the loaded plugins registered, in registration order. */
  aiProviders = $state.raw<RegisteredProvider[]>([])
  /** Voice input providers the loaded plugins registered, in registration order. */
  voiceProviders = $state.raw<RegisteredVoiceProvider[]>([])
  private voiceHost: {
    getState: () => VoiceState
    abortPlugin: (pluginId: string, reason?: string) => void
    abortProvider: (providerKey: string, reason?: string) => void
  } = {
    getState: () => ({ active: false, phase: 'idle', providerKey: null }),
    abortPlugin: () => {},
    abortProvider: () => {},
  }

  /** Connects the host voice dictation controller without creating circular imports. */
  attachVoiceHost(host: {
    getState: () => VoiceState
    abortPlugin: (pluginId: string, reason?: string) => void
    abortProvider?: (providerKey: string, reason?: string) => void
  }) {
    this.voiceHost = {
      getState: host.getState,
      abortPlugin: host.abortPlugin,
      abortProvider: host.abortProvider ?? (() => {}),
    }
  }
  toasts = $state.raw<PluginToast[]>([])
  commands = $state.raw<CommandEntry[]>([])
  documentViews = $state.raw<DocumentViewEntry[]>([])
  statusItems = $state.raw<StatusItemEntry[]>([])
  activityIndicators = $state.raw<ActivityIndicatorEntry[]>([])
  contextMenuItems = $state.raw<ContextMenuEntry[]>([])
  sidebarBadges = $state.raw<SidebarBadgeEntry[]>([])
  blockRenderers = $state.raw<BlockRendererEntry[]>([])
  suggesters = $state.raw<SuggesterEntry[]>([])
  hoverProviders = $state.raw<HoverProviderEntry[]>([])
  gutterProviders = $state.raw<GutterProviderEntry[]>([])
  foldProviders = $state.raw<FoldProviderEntry[]>([])
  inlineWidgets = $state.raw<InlineWidgetEntry[]>([])
  keymaps = $state.raw<KeymapEntry[]>([])
  inputRules = $state.raw<InputRuleEntry[]>([])
  decorations = $state.raw<DecorationEntry[]>([])
  inlineActions = $state.raw<InlineActionEntry[]>([])
  chatCommands = $state.raw<ChatCommandEntry[]>([])
  contextProviders = $state.raw<ContextProviderEntry[]>([])
  messageActions = $state.raw<MessageActionEntry[]>([])
  importers = $state.raw<ImporterEntry[]>([])
  publishers = $state.raw<PublisherEntry[]>([])
  documentKinds = $state.raw<DocumentKindEntry[]>([])
  workspaceTabs = $state.raw<WorkspaceTabEntry[]>([])
  settingsTabs = $state.raw<SettingsTabEntry[]>([])
  /** Providers that add matches to the command palette. */
  searchProviders = $state.raw<SearchProviderEntry[]>([])
  activeDocumentViewId = $state<string | null>(null)
  activeThemeId = $state<string | null>(null)
  activeModal = $state.raw<ActiveModal | null>(null)
  activeConfirm = $state.raw<ActiveConfirm | null>(null)
  activeQuickPick = $state.raw<ActiveQuickPick | null>(null)
  activePublish = $state.raw<ActivePublish | null>(null)
  logs = $state.raw<Record<string, PluginLogEntry[]>>({})
  activationMs = $state.raw<Record<string, number>>({})
  keybindingRevision = $state(0)
  /** Whether Safe Mode is pausing every plugin that is not built in, and why. */
  safeMode = $state.raw<SafeModeStatus>({ active: false, reason: '' })
  private appearance = ''
  private reloadingAll = 0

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
  /** Whether Go's provider list is behind aiProviders. */
  private providersDirty = true
  private providerPushScheduled = false
  private readonly providerCalls = new ProviderCalls({
    stream: (callId, kind, text) => pluginService.ProviderStream(callId, kind, text),
    callTool: (callId, name, argsJSON) => pluginService.ProviderCallTool(callId, name, argsJSON),
    resolve: (callId, resultJSON, failure) => pluginService.ResolveProviderCall(callId, resultJSON, failure),
  })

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
    setUnknownHookSink(({ owner, hook }) => {
      console.warn('[plugin ' + owner + '] "' + hook + '" is not a hook Edzet fires.')
      this.log(owner, 'warn', 'hooks', '"' + hook + '" is not a hook Edzet fires. Only other plugins can fire it.')
    })
    const unsubscribeKeys = keybindings.subscribe(() => queueMicrotask(() => { this.keybindingRevision++ }))
    const stopWatching = $effect.root(() => {
      $effect(() => {
        const appearance = appSettings.appearance.theme
        queueMicrotask(() => this.noteAppearance(appearance))
      })
    })
    const disconnectChanges = onPluginsChanged(change => {
      // A reload without a plugin id asks for every enabled plugin to load afresh.
      if (change.operation === 'reload' && !change.pluginId) return this.reloadingAll ? undefined : void this.reloadAll()
      if (change.operation === 'safe_mode') void this.refreshSafeMode()
      void this.sync(change.operation === 'vault').then(() => {
        if (!change.pluginId || !this.list.some(plugin => plugin.id === change.pluginId)) return
        // A plugin written or changed over MCP waits for the user, so say that it did.
        if (change.operation === 'create') this.toast(change.pluginId, 'New plugin added. Review it in Plugins.')
        if (change.operation === 'pending_review') this.toast(change.pluginId, 'Changed by AI and paused. Review it in Plugins.')
      })
    })
    const disconnectCalls = onPluginToolCall(call => void this.runToolCall(call))
    const disconnectProviderCalls = Events.On(PROVIDER_CALL_EVENT, event => void this.runProviderCall(event?.data as ProviderCallEvent))
    const disconnectProviderCancels = Events.On(PROVIDER_CANCEL_EVENT, event =>
      this.providerCalls.cancel((event?.data as { callId?: unknown } | undefined)?.callId))
    let healthy: ReturnType<typeof setTimeout> | undefined
    const disconnect = () => {
      clearTimeout(healthy); disconnectChanges(); disconnectCalls(); disconnectProviderCalls(); disconnectProviderCancels()
      unsubscribeKeys(); stopWatching()
    }
    void this.refreshSafeMode()
    void this.sync().then(async () => {
      // A boot that gets this far and stays up resets the startup crash guard.
      if (!this.listError) healthy = setTimeout(() => void markBootHealthy().catch(() => undefined), healthyBootDelay)
      await hooks.doAction('app:ready', { plugins: [...this.instances.keys()] })
      // Replay what opened while the plugins were still loading.
      const folder = studio.folder
      if (folder) await hooks.doAction('vault:open', { path: folder.path, name: folder.name, projectId: folder.workspace.id })
      const document = activeDocument()
      if (document) await hooks.doAction('document:open', document)
    })
    return disconnect
  }

  private async refreshSafeMode() {
    try {
      const status = await getSafeMode()
      this.safeMode = { active: !!status?.active, reason: status?.reason ?? '' }
    } catch { /* Safe Mode stays as last known. */ }
  }

  /** Resumes the paused plugins without a restart. */
  async exitSafeMode() {
    const status = await setSafeMode(false)
    this.safeMode = { active: !!status?.active, reason: status?.reason ?? '' }
    await this.sync()
  }

  /** Brings the loaded plugins in line with the registry. */
  sync(vaultChanged = false) {
    return this.enqueue(async () => {
      const wanted = await this.refresh()
      if (!wanted) return
      for (const instance of [...this.instances.values()]) {
        const plugin = wanted.get(instance.id)
        if (plugin?.revision !== instance.revision || (vaultChanged && (plugin.fileFormats?.length || plugin.vaultScope === 'vault'))) {
          await this.unload(instance.id, false)
        }
      }
      const toLoad: PluginInfo[] = []
      for (const plugin of wanted.values()) {
        if (!this.instances.has(plugin.id) && this.failed.get(plugin.id) !== plugin.revision) toLoad.push(plugin)
      }
      await this.loadMany(toLoad)
      this.refreshTheme()
      await this.pushTools()
      await this.pushProviders()
    })
  }

  /** Reloads every enabled plugin from the files on disk. */
  reloadAll() {
    return this.enqueue(async () => {
      const wanted = await this.refresh()
      if (!wanted) return
      for (const id of [...this.instances.keys()]) await this.unload(id, false)
      this.failed.clear()
      await this.loadMany([...wanted.values()])
      this.refreshTheme()
      await this.pushTools()
      await this.pushProviders()
    })
  }

  /** Reloads one plugin, or all of them, in the backend and then in the webview. */
  async fullReload(id?: string) {
    if (!id) {
      this.reloadingAll++
      try {
        await pluginService.ReloadPlugin('')
        await this.reloadAll()
      } finally {
        this.reloadingAll--
      }
      return
    }
    const before = this.instances.get(id)
    await pluginService.ReloadPlugin(id)
    await this.enqueue(async () => {
      const wanted = await this.refresh()
      if (!wanted) return
      this.failed.delete(id)
      const plugin = wanted.get(id)
      // The change event may already have replaced the instance.
      if (before && this.instances.get(id) === before) await this.unload(id, false)
      if (plugin && !this.instances.has(id)) await this.load(plugin)
      this.refreshTheme()
      await this.pushTools()
      await this.pushProviders()
    })
  }

  /** Keeps provider lists in deterministic manifest order even when plugins load concurrently. */
  private byManifestOrder<T extends { pluginId: string }>(items: T[]): T[] {
    if (items.length <= 1) return items
    const order = new Map(this.list.map((plugin, index) => [plugin.id, index]))
    return [...items].sort((a, b) => (order.get(a.pluginId) ?? Number.MAX_SAFE_INTEGER) - (order.get(b.pluginId) ?? Number.MAX_SAFE_INTEGER))
  }

  /** Loads plugins in dependency waves with bounded concurrency. */
  private async loadMany(batch: PluginInfo[], concurrency = 6) {
    if (!batch.length) return
    const pending = new Map(batch.map(plugin => [plugin.id, plugin]))
    while (pending.size) {
      const wave: PluginInfo[] = []
      for (const plugin of pending.values()) {
        const deps = plugin.dependencies ?? []
        if (deps.every(dep => !pending.has(dep))) wave.push(plugin)
      }
      const current = wave.length ? wave : [...pending.values()]
      for (const plugin of current) pending.delete(plugin.id)
      let cursor = 0
      const workers = Array.from({ length: Math.min(concurrency, current.length) }, async () => {
        while (cursor < current.length) {
          const plugin = current[cursor++]
          await this.load(plugin)
        }
      })
      await Promise.allSettled(workers)
    }
  }

  /** Pure declarative packs need no Go session, JS module fetch, or API wrapper. */
  private isDeclarativePack(plugin: PluginInfo): boolean {
    if (!plugin.entry?.trim()) return true
    return plugin.source === 'bundled'
      && !(plugin.permissions?.length)
      && !(plugin.styles?.length)
      && !plugin.theme
  }

  /** Sends the tool catalog to the backend, which serves it to MCP clients. */
  private async pushTools() {
    if (!this.toolsDirty) return
    this.toolsDirty = false
    const tools = this.aiTools.map(({ pluginId, name, description, inputSchema }) => ({ pluginId, name, description, inputSchema }))
    try {
      await pluginService.SyncPluginTools(tools)
    } catch (cause) {
      const text = cause instanceof Error ? cause.message : String(cause)
      // Go rejected some tools but kept the valid ones: syncing again changes nothing.
      // Anything else is a transient failure that the next push retries.
      if (!/plugin tools rejected/i.test(text)) this.toolsDirty = true
      console.error('[plugins] could not share plugin tools with AI chat', cause)
      const owners = new Set(tools.map(tool => tool.pluginId))
      for (const pluginId of owners) this.note(pluginId, 'Sharing tools with AI chat failed: ' + text)
    }
  }

  /**
   * Sends the full provider list to Go. Never a partial list: a provider left
   * out is one Go drops, failing its runs. Then the harnesses are
   * listed again so the picker, Setup and quota follow at once.
   */
  private async pushProviders() {
    if (!this.providersDirty) return
    this.providersDirty = false
    try {
      await pluginService.SyncProviders(this.aiProviders.map(provider => ({ ...provider.sync })))
    } catch (cause) {
      this.providersDirty = true
      console.error('[plugins] could not share AI providers', cause)
      return
    }
    notifyProvidersSynced()
  }

  /** Marks the provider list as changed and sends it once the current load or unload has finished. */
  private providersChanged() {
    this.providersDirty = true
    if (this.providerPushScheduled) return
    this.providerPushScheduled = true
    queueMicrotask(() => {
      this.providerPushScheduled = false
      void this.enqueue(() => this.pushProviders())
    })
  }

  /** Answers one of Go's provider calls with the plugin's own functions. */
  private runProviderCall(call: ProviderCallEvent) {
    if (!call || typeof call.callId !== 'string') return Promise.resolve()
    const provider = this.aiProviders.find(item => item.pluginId === call.pluginId && item.id === call.providerId)
    return this.providerCalls.handle(call, provider)
  }

  /** Provider calls in flight, for one plugin or all. */
  providerCallCount(pluginId?: string) {
    return this.providerCalls.active(pluginId)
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

  /**
   * Runs a tool with an inactivity timeout: a silent call ends after
   * toolTimeout, and every ctx.progress starts that wait again, up to
   * toolMaxDuration. ctx.signal aborts when the call is given up on or the
   * plugin stops. report receives the heartbeats, rate limited.
   */
  private runTool(entry: AIToolEntry, args: Record<string, unknown>, report?: (text: string, fraction: number) => void) {
    const instance = this.instances.get(entry.pluginId)
    const controller = new AbortController()
    const untrack = instance
      ? this.track(instance, () => controller.abort(new Error('The plugin was unloaded while ' + entry.name + ' was running.')))
      : null
    return new Promise<unknown>((resolve, reject) => {
      let done = false
      let idle: ReturnType<typeof setTimeout> | undefined
      let reported = 0
      const giveUp = (text: string) => controller.abort(new Error(text))
      const limit = setTimeout(() => giveUp(entry.name + ' ran longer than ' + Math.round(toolMaxDuration / 60_000) + ' minutes.'), toolMaxDuration)
      const arm = () => {
        clearTimeout(idle)
        idle = setTimeout(() => giveUp(entry.name + ' did not finish in time.'), toolTimeout)
      }
      const settle = (finish: () => void) => {
        if (done) return
        done = true
        clearTimeout(idle)
        clearTimeout(limit)
        if (untrack) instance?.disposers.delete(untrack)
        finish()
        // Ends whatever the tool left listening on its signal.
        if (!controller.signal.aborted) controller.abort(new Error(entry.name + ' has ended.'))
      }
      controller.signal.addEventListener('abort', () => settle(() => reject(controller.signal.reason)), { once: true })
      const progress = (text: string, fraction?: number) => {
        if (done) return
        arm()
        const now = Date.now()
        if (!report || now - reported < toolProgressGap) return
        reported = now
        report(typeof text === 'string' ? text.slice(0, maxProgressMessage) : '',
          typeof fraction === 'number' && Number.isFinite(fraction) ? Math.min(1, Math.max(0, fraction)) : -1)
      }
      arm()
      Promise.resolve().then(() => entry.execute({ ...args }, { progress, signal: controller.signal }))
        .then(value => settle(() => resolve(value)), cause => settle(() => reject(cause)))
    })
  }

  /** The long jobs a plugin has in flight, for the Plugins dialog. */
  runningJobs(pluginId: string): RunningJob[] {
    return this.instances.get(pluginId)?.jobs?.list() ?? []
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
      const value: unknown = await this.runTool(entry, args, (text, fraction) => {
        // A heartbeat for a call that Go gave up on is refused; the tool's own timeout follows.
        void Promise.resolve().then(() => pluginService.ReportPluginToolProgress(call.callId, text, fraction)).catch(() => undefined)
      })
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
    const instance: Instance = { id: plugin.id, revision: plugin.revision, active: true, deactivating: false,
      settingsListeners: new Set(), module: null, disposers: new Set(), jobs: null, session: '' }
    this.instances.set(plugin.id, instance)
    this.failed.delete(plugin.id)
    this.status[plugin.id] = { state: 'loading', error: '' }
    const started = performance.now()
    try {
      const styled = !!plugin.permissions?.includes('ui:css')
      if (!styled && (plugin.styles?.length || plugin.theme)) {
        this.log(plugin.id, 'warn', 'styles', 'Styles and theme tokens need the "ui:css" permission and were skipped.')
      }
      for (const style of styled ? plugin.styles ?? [] : []) {
        const link = document.createElement('link')
        link.rel = 'stylesheet'
        link.href = assetURL(plugin.id, style, token)
        link.dataset.pluginId = plugin.id
        this.themeNode(plugin, link)
        document.head.append(link)
        this.track(instance, () => link.remove())
      }
      if (styled && plugin.kind === 'theme' && plugin.theme) this.addThemeTokens(instance, plugin)
      if (this.isDeclarativePack(plugin)) {
        this.activated(plugin.id, started)
        return
      }
      // The session comes first: Go knows the plugin only by it.
      instance.session = await pluginService.IssuePluginSession(plugin.id)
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
      this.activated(plugin.id, started)
    } catch (cause) {
      console.error('[plugin ' + plugin.id + '] failed to load', cause)
      this.log(plugin.id, 'error', 'load', message(cause))
      this.instances.delete(plugin.id)
      this.cleanup(instance)
      this.failed.set(plugin.id, plugin.revision)
      this.status[plugin.id] = { state: 'failed', error: message(cause) }
    }
  }

  private activated(id: string, started: number) {
    const ms = Math.round((performance.now() - started) * 10) / 10
    this.activationMs = { ...this.activationMs, [id]: ms }
    this.status[id] = { state: 'active', error: '' }
    this.log(id, 'info', 'load', 'Activated in ' + ms + ' ms.')
  }

  private async unload(id: string, refreshTheme = true) {
    const instance = this.instances.get(id)
    if (!instance) return
    if (fileEditors.active?.owner?.pluginId === id) await fileEditors.active.suspend()
    this.instances.delete(id)
    // Storage and settings stay usable inside deactivate() so a plugin can save its state.
    instance.deactivating = true
    if (typeof instance.module?.deactivate === 'function') {
      try {
        await withTimeout(instance.module.deactivate(), deactivateTimeout, 'deactivate()')
      } catch (cause) {
        console.error('[plugin ' + id + '] deactivate failed', cause)
        this.log(id, 'error', 'deactivate', message(cause))
      }
    }
    this.cleanup(instance)
    delete this.status[id]
    if (refreshTheme) this.refreshTheme()
  }

  /** Removes every trace of a plugin, including what its own disposers missed. */
  private cleanup(instance: Instance) {
    const id = instance.id
    instance.active = false
    if (instance.session) {
      // Go also revokes it when the plugin is disabled, reloaded or removed.
      const session = instance.session
      instance.session = ''
      void Promise.resolve().then(() => pluginService.RevokePluginSession(session)).catch(() => undefined)
    }
    for (const dispose of [...instance.disposers]) {
      try { dispose() } catch (cause) { console.error('[plugin ' + id + '] cleanup failed', cause) }
    }
    instance.disposers.clear()
    // Every interval and timer is cleared and every job signal aborted, even
    // if a disposer above threw.
    instance.jobs?.dispose()
    instance.jobs = null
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
    this.commands = others(this.commands)
    this.documentViews = others(this.documentViews)
    this.statusItems = others(this.statusItems)
    this.activityIndicators = others(this.activityIndicators)
    this.contextMenuItems = others(this.contextMenuItems)
    this.sidebarBadges = others(this.sidebarBadges)
    this.blockRenderers = others(this.blockRenderers)
    this.suggesters = others(this.suggesters)
    this.hoverProviders = others(this.hoverProviders)
    this.gutterProviders = others(this.gutterProviders)
    this.foldProviders = others(this.foldProviders)
    this.inlineWidgets = others(this.inlineWidgets)
    this.keymaps = others(this.keymaps)
    this.inputRules = others(this.inputRules)
    this.decorations = others(this.decorations)
    this.inlineActions = others(this.inlineActions)
    this.chatCommands = others(this.chatCommands)
    this.contextProviders = others(this.contextProviders)
    this.messageActions = others(this.messageActions)
    this.importers = others(this.importers)
    this.publishers = others(this.publishers)
    this.documentKinds = others(this.documentKinds)
    this.workspaceTabs = others(this.workspaceTabs)
    this.settingsTabs = others(this.settingsTabs)
    // A tab in view gives way to Docs here, even if the plugin's own disposer failed.
    workspaceMode.removePlugin(id)
    this.searchProviders = others(this.searchProviders)
    instance.settingsListeners.clear()
    if (this.activeDocumentViewId?.startsWith(id + ':')) this.activeDocumentViewId = null
    if (this.activeModal?.pluginId === id) this.activeModal.close()
    if (this.activeConfirm?.pluginId === id) this.activeConfirm.resolve(false)
    if (this.activeQuickPick?.pluginId === id) this.activeQuickPick.resolve(null)
    if (this.activePublish?.pluginId === id) {
      this.activePublish.cancel()
      this.activePublish = null
    }
    if (this.aiTools.some(tool => tool.pluginId === id)) {
      this.aiTools = this.aiTools.filter(tool => tool.pluginId !== id)
      this.toolsChanged()
    }
    // A run of a plugin that stops ends here; Go fails it with its own message.
    this.providerCalls.abortPlugin(id)
    if (this.aiProviders.some(provider => provider.pluginId === id)) {
      this.aiProviders = this.aiProviders.filter(provider => provider.pluginId !== id)
      this.providersChanged()
    }
    // Any active dictation session using a plugin that stops aborts and releases the mic immediately.
    this.voiceHost.abortPlugin(id, 'The plugin was turned off.')
    this.voiceProviders = others(this.voiceProviders)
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
  private note(pluginId: string, raw: string) {
    const text = this.scrub(pluginId, raw)
    this.log(pluginId, 'error', 'runtime', text)
    const status = this.status[pluginId]
    if (status && status.error !== text) status.error = text
  }

  /** Runs plugin code that a user action triggered and reports a failure to the user. */
  private invoke(pluginId: string, label: string, run: () => unknown): Promise<void> | undefined {
    const fail = (cause: unknown) => {
      console.error('[plugin ' + pluginId + '] ' + label + ' failed', cause)
      const text = label + ': ' + message(cause)
      this.note(pluginId, text)
      this.toast(pluginId, text, true)
    }
    try {
      const result = run()
      if (result instanceof Promise) return result.then(() => undefined, fail)
    } catch (cause) {
      fail(cause)
    }
    return undefined
  }

  /**
   * The secret values each plugin has read or written in this run. They are
   * taken out of everything Edzet shows for the plugin: logs, toasts, errors.
   */
  private readonly secretValues = new Map<string, Set<string>>()

  private knowSecret(pluginId: string, value: unknown) {
    if (typeof value !== 'string' || value.length < minRedactLength) return
    let known = this.secretValues.get(pluginId)
    if (!known) this.secretValues.set(pluginId, known = new Set())
    known.add(value)
  }

  private scrub(pluginId: string, text: string) {
    const known = this.secretValues.get(pluginId)
    return known?.size ? redactSecrets(text, known) : text
  }

  private toast(pluginId: string, raw: string, failed = false) {
    const text = this.scrub(pluginId, raw)
    const id = ++this.toastId
    const source = this.list.find(plugin => plugin.id === pluginId)?.name ?? pluginId
    this.toasts = [...this.toasts.slice(-3), { id, pluginId, source, message: text.slice(0, 400), failed }]
    setTimeout(() => this.dismissToast(id), failed ? 9000 : 5000)
  }

  dismissToast(id: number) {
    if (this.toasts.some(toast => toast.id === id)) this.toasts = this.toasts.filter(toast => toast.id !== id)
  }

  log(pluginId: string, level: PluginLogLevel, source: string, text: string) {
    const entry: PluginLogEntry = { time: Date.now(), level, source, message: this.scrub(pluginId, text).slice(0, 1000) }
    const write = () => {
      this.logs = { ...this.logs, [pluginId]: [...(this.logs[pluginId] ?? []).slice(1 - maxLogEntries), entry] }
    }
    // State cannot change while Svelte renders, where filters can fail.
    try { write() } catch { queueMicrotask(write) }
  }

  inspect(pluginId: string) {
    const plugin = this.list.find(item => item.id === pluginId)
    const own = <T extends Owned>(entries: T[]) => entries.filter(entry => entry.pluginId === pluginId)
    return {
      pluginId,
      state: this.status[pluginId]?.state ?? null,
      error: this.status[pluginId]?.error ?? plugin?.error ?? '',
      permissions: [...(plugin?.permissions ?? [])],
      warnings: [...(plugin?.warnings ?? [])],
      activationMs: this.activationMs[pluginId] ?? null,
      logs: [...(this.logs[pluginId] ?? [])],
      hooks: hooks.listForPlugin(pluginId),
      commands: own(this.commands), slashCommands: own(this.slashCommands), mastheadButtons: own(this.mastheadButtons),
      searchProviders: own(this.searchProviders),
      panels: own(this.panels), documentViews: own(this.documentViews), selectionActions: own(this.selectionActions),
      exportFormats: own(this.exportFormats), tools: own(this.aiTools), statusItems: own(this.statusItems),
      activityIndicators: own(this.activityIndicators),
      inlineActions: own(this.inlineActions), chatCommands: own(this.chatCommands),
      contextProviders: own(this.contextProviders), messageActions: own(this.messageActions),
      contextMenuItems: own(this.contextMenuItems), sidebarBadges: own(this.sidebarBadges),
      blockRenderers: own(this.blockRenderers), inputRules: own(this.inputRules), importers: own(this.importers),
      suggesters: own(this.suggesters), hoverProviders: own(this.hoverProviders), gutterProviders: own(this.gutterProviders),
      foldProviders: own(this.foldProviders), inlineWidgets: own(this.inlineWidgets), keymaps: own(this.keymaps),
      publishers: own(this.publishers), documentKinds: own(this.documentKinds),
      workspaceTabs: own(this.workspaceTabs), settingsTabs: own(this.settingsTabs),
      voiceProviders: own(this.voiceProviders),
    }
  }

  /** Whether an entry's `when` allows it now. A predicate that throws hides it. */
  isVisible(entry: { pluginId: string; when?: When; modes?: StudioMode[] }, context: VisibilityContext = visibility()) {
    if (entry.modes && !entry.modes.includes(context.mode)) return false
    if (!entry.when) return true
    try {
      return !!entry.when(context)
    } catch (cause) {
      this.log(entry.pluginId, 'error', 'when', message(cause))
      return false
    }
  }

  /**
   * Whether a document view or a status item belongs in a mode. One that
   * names no modes belongs to Docs, as before Slides and Sheets had any.
   */
  offeredIn(entry: { modes?: StudioMode[] }, mode: StudioMode) {
    return entry.modes ? entry.modes.includes(mode) : mode === 'documents'
  }

  isActive(entry: MastheadButtonEntry) {
    try { return !!entry.active?.() } catch { return false }
  }

  popoverItems(entry: MastheadButtonEntry) {
    try {
      return (typeof entry.popover === 'function' ? entry.popover() : entry.popover) ?? []
    } catch (cause) {
      this.log(entry.pluginId, 'error', entry.label, message(cause))
      return []
    }
  }

  runPopoverItem(entry: MastheadButtonEntry, item: { label: string; run(): unknown }) {
    this.invoke(entry.pluginId, item.label, () => item.run())
  }

  runMastheadButton(entry: MastheadButtonEntry) {
    this.invoke(entry.pluginId, entry.label, () => entry.onClick())
  }

  /**
   * Asks every search provider for matches. A provider that throws, answers
   * late or returns something else is reported and yields nothing, so one
   * cannot hold back the others.
   */
  async searchWithProviders(text: string, options: { limit?: number; signal: AbortSignal }): Promise<SearchResult[]> {
    const limit = Math.max(1, Math.min(50, Math.floor(options.limit ?? 8)))
    const { signal } = options
    const asked = this.searchProviders.filter(entry => this.instances.get(entry.pluginId)?.active)
    const answers = await Promise.all(asked.map(async entry => {
      try {
        const found = await Promise.race([
          Promise.resolve().then(() => entry.query(text, { limit, signal })),
          new Promise<null>(resolve => {
            const timer = setTimeout(() => resolve(null), searchProviderTimeoutMs)
            signal.addEventListener('abort', () => { clearTimeout(timer); resolve(null) }, { once: true })
          }),
        ])
        if (signal.aborted || !Array.isArray(found)) return []
        const results: SearchResult[] = []
        for (const [index, match] of found.slice(0, limit).entries()) {
          if (!match || typeof match.title !== 'string' || !match.title.trim()) continue
          results.push({
            key: entry.key + ':' + (typeof match.id === 'string' && match.id ? match.id : String(index)), pluginId: entry.pluginId,
            label: entry.label, icon: entry.icon, title: match.title.slice(0, 200),
            subtitle: typeof match.subtitle === 'string' ? match.subtitle.slice(0, 200) : '',
            documentId: typeof match.documentId === 'string' ? match.documentId : '',
            onSelect: typeof match.onSelect === 'function' ? match.onSelect : undefined,
          })
        }
        // A provider that repeats an id keeps its first match.
        return results.filter((result, index) => results.findIndex(other => other.key === result.key) === index)
      } catch (cause) {
        if (!signal.aborted) {
          console.error('[plugin ' + entry.pluginId + '] search provider ' + entry.id + ' failed', cause)
          this.note(entry.pluginId, 'Search ' + entry.label + ': ' + message(cause))
        }
        return []
      }
    }))
    return signal.aborted ? [] : answers.flat()
  }

  /** Runs a picked search match: its own handler, or opening its document. */
  pickSearchResult(result: SearchResult) {
    if (!this.instances.get(result.pluginId)?.active) return false
    if (result.onSelect) this.invoke(result.pluginId, result.label, () => result.onSelect!())
    else if (result.documentId) void studio.selectDocument(result.documentId)
    else return false
    return true
  }

  runCommand(key: string) {
    const entry = this.commands.find(command => command.key === key)
    const instance = entry && this.instances.get(entry.pluginId)
    if (!entry || !instance) return false
    this.invoke(entry.pluginId, entry.name, () => entry.run({ editor: this.editorFor(entry.pluginId), document: activeDocument() }))
    return true
  }

  /** Runs the command a keyboard event is bound to. True when it consumed the event. */
  handleKeyboardEvent(event: Parameters<typeof keybindings.matchKeyboardEvent>[0]) {
    const key = keybindings.matchKeyboardEvent(event)
    const entry = this.commands.find(command => command.key === key)
    if (!entry || !this.isVisible(entry)) return false
    return this.runCommand(entry.key)
  }

  runStatusItem(entry: StatusItemEntry) {
    if (entry.onClick) this.invoke(entry.pluginId, entry.text, () => entry.onClick!())
  }

  runActivityIndicator(entry: ActivityIndicatorEntry) {
    if (entry.onClick && this.instances.get(entry.pluginId)?.active) {
      this.invoke(entry.pluginId, entry.label, () => entry.onClick!())
    }
  }

  runActivityIndicatorAction(entry: ActivityIndicatorEntry, action: ActivityIndicatorActionEntry) {
    if (!action.disabled && this.instances.get(entry.pluginId)?.active) {
      this.invoke(entry.pluginId, action.label, () => action.onClick())
    }
  }

  contextMenuFor(target: ContextMenuTarget, context: Partial<ContextMenuContext> = {}) {
    const full: ContextMenuContext = { target, document: activeDocument(), folder: null, selection: selection(), ...context }
    return this.contextMenuItems.filter(item => {
      if (item.target !== target) return false
      try { return !item.when || !!item.when(full) } catch { return false }
    })
  }

  runContextMenuItem(entry: ContextMenuEntry, context: Partial<ContextMenuContext> = {}) {
    this.invoke(entry.pluginId, entry.label, () =>
      entry.run({ target: entry.target, document: activeDocument(), folder: null, selection: selection(), ...context }))
  }

  badgesFor(kind: 'document' | 'folder', target: PluginDocument | { id: string; name: string }) {
    return this.sidebarBadges.flatMap(entry => {
      try {
        const badge = kind === 'document' ? entry.forDocument?.(target as PluginDocument) : entry.forFolder?.(target as { id: string; name: string })
        return badge ? [{ key: entry.key, pluginId: entry.pluginId, ...badge }] : []
      } catch {
        return []
      }
    })
  }

  /**
   * What a code fence a plugin renders shows as: sanitized HTML, or with
   * `live` the placeholder its live DOM is mounted into. Null leaves the
   * fence an ordinary code block, as an export does for a block that is only live.
   */
  renderBlock(language: string, source: string, options: { live?: boolean; direction?: BlockDirection } = {}): string | null {
    const entry = this.blockRenderers.find(item => item.language === language.trim().toLowerCase())
    if (!entry) return null
    if (options.live && entry.mount) return liveBlockPlaceholder(entry.language, source)
    if (!entry.renderStatic) return null
    try {
      const html = entry.renderStatic(source, { documentId: editor.draft?.document.id ?? '', direction: options.direction ?? 'auto' })
      return typeof html === 'string' ? sanitizePluginHTML(html) : null
    } catch (cause) {
      console.error('[plugin ' + entry.pluginId + '] block renderer failed', cause)
      this.log(entry.pluginId, 'error', 'block ' + entry.language, message(cause))
      return null
    }
  }

  /**
   * Mounts a plugin's live block into its container, as a Svelte action
   * does: `update` remounts it when its source or place changes and `destroy`
   * unmounts it. The plugin's cleanup always runs, once: on unmount, on a
   * source change, and when the plugin is disabled, reloaded or removed.
   */
  mountBlockProcessor(container: HTMLElement, initial: BlockMountParams) {
    let params = initial
    let unmount: (() => void) | null = null
    const mount = () => {
      const entry = this.blockRenderers.find(item => item.language === params.language.trim().toLowerCase())
      const instance = entry && this.instances.get(entry.pluginId)
      if (!entry?.mount || !instance?.active) return
      const { pluginId } = entry
      const current = { get documentId() { return params.documentId }, get blockStart() { return params.blockStart },
        get blockEnd() { return params.blockEnd }, get updateSource() { return params.updateSource },
        source: params.source, direction: params.direction }
      const controller = new AbortController()
      let cleanup: RenderCleanup | undefined
      let done = false
      const end = () => {
        if (done) return
        done = true
        controller.abort()
        try { cleanup?.() } catch (cause) { this.log(pluginId, 'error', 'block ' + entry.language, message(cause)) }
        container.replaceChildren()
        delete container.dataset.pluginId
      }
      const untrack = this.track(instance, end)
      unmount = untrack
      container.dataset.pluginId = pluginId
      const granted = this.list.find(plugin => plugin.id === pluginId)?.permissions ?? []
      // The place is read when asked for: a block moves as the text before it is edited.
      const context = {
        get documentId() { return current.documentId ?? '' },
        get blockStart() { return current.blockStart ?? 0 },
        get blockEnd() { return current.blockEnd ?? 0 },
        direction: current.direction ?? 'auto', signal: controller.signal,
        updateSource: (next: string) => {
          if (done || typeof next !== 'string' || !current.updateSource || !instance.active) return
          if (!granted.includes('editor:write')) {
            this.log(pluginId, 'error', 'permission', permissionError(pluginId, 'editor:write', 'updateSource').message)
            return
          }
          if (!canEdit() || editor.draft?.document.id !== current.documentId) return
          current.updateSource(next)
        },
      }
      try {
        cleanup = this.render(pluginId, 'block ' + entry.language, () => entry.mount!(current.source, container, context))
      } catch {
        // render() has logged it. The block stays empty.
      }
      if (done) {
        // The plugin stopped itself while it was rendering.
        try { cleanup?.() } catch { /* Already unloading. */ }
      }
    }
    mount()
    return {
      update: (next: BlockMountParams) => {
        const same = next.language === params.language && next.source === params.source && next.documentId === params.documentId
        params = next
        if (same && unmount) return
        unmount?.()
        unmount = null
        mount()
      },
      destroy: () => { unmount?.(); unmount = null },
    }
  }

  /** Whether editing is paused: an AI run holds the document, a conflict is open, or the vault is switching. */
  get editingPaused() { return !canEdit() }

  /**
   * The suggester whose trigger the text before the caret matches. Nothing
   * matches while an input method is composing or editing is paused.
   */
  matchSuggester(context: SuggesterContext, state: { isComposing?: boolean } = {}): { entry: SuggesterEntry; match: SuggesterMatch } | null {
    if (state.isComposing || !this.suggesters.length || !canEdit()) return null
    const { before, blockStart } = context
    for (const entry of this.suggesters) {
      try {
        let match: SuggesterMatch | null = null
        if (typeof entry.trigger === 'string') {
          const line = before.slice(before.lastIndexOf('\n') + 1)
          const at = line.lastIndexOf(entry.trigger)
          if (at < 0) continue
          const query = line.slice(at + entry.trigger.length)
          // A closed link or a long stretch of prose is no longer a query.
          if (query.length > 64 || /^\s/.test(query) || query.includes(']]')) continue
          const start = blockStart + before.length - line.length + at
          match = { start, end: context.offset, query }
        } else {
          entry.trigger.lastIndex = 0
          const found = entry.trigger.exec(before)
          if (!found || found.index + found[0].length !== before.length) continue
          match = { start: blockStart + found.index, end: context.offset, query: found[1] ?? found[0] }
        }
        if (entry.onTrigger) {
          const narrowed = entry.onTrigger({ ...context, match })
          if (!narrowed) continue
          if (!Number.isInteger(narrowed.start) || narrowed.start < blockStart || narrowed.start > context.offset) continue
          match = { start: narrowed.start, end: context.offset, query: String(narrowed.query ?? '') }
        }
        return { entry, match }
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'suggester', message(cause))
      }
    }
    return null
  }

  /** A suggester's items for a query: at most 50, with their text trimmed. A failure gives none. */
  async suggestions(entry: SuggesterEntry, query: string, context: SuggesterContext): Promise<SuggestionItem[]> {
    if (!this.instances.get(entry.pluginId)?.active) return []
    try {
      const items = await withTimeout(entry.getSuggestions(query, context), 4000, 'The suggester')
      if (!Array.isArray(items)) return []
      return items.filter(item => item && typeof item.label === 'string' && item.label.trim()).slice(0, 50).map(item => ({
        ...item, label: item.label.slice(0, 120), detail: optionalText(item.detail, 160), icon: optionalText(item.icon, 40),
      }))
    } catch (cause) {
      this.log(entry.pluginId, 'error', 'suggester', message(cause))
      return []
    }
  }

  /**
   * Applies a picked suggestion: the suggester's onSelect, or the item's text
   * in place of the trigger and query. Nothing happens while editing is paused.
   */
  selectSuggestion(entry: SuggesterEntry, item: SuggestionItem, context: SuggesterContext, match: SuggesterMatch,
    replace: (text: string) => boolean, state: { isComposing?: boolean } = {}) {
    if (state.isComposing || !canEdit() || !this.instances.get(entry.pluginId)?.active) return false
    const guarded = (text: string) => typeof text === 'string' && canEdit() && replace(text)
    if (!entry.onSelect) return guarded(typeof item.insertText === 'string' ? item.insertText : item.label)
    this.invoke(entry.pluginId, 'suggester', () => entry.onSelect!(item, { ...context, match, replace: guarded }))
    return true
  }

  /**
   * Offers a key press in the block being typed to plugin keymaps, highest
   * priority first. True when one took it. No keymap is called while an input
   * method is composing, while editing is paused, or for Edzet's own chords.
   */
  runKeymaps(event: KeyboardEvent, context: KeymapContext, state: { isComposing?: boolean } = {}) {
    if (!this.keymaps.length || event.isComposing || state.isComposing || !canEdit() || reservedChord(event)) return false
    for (const entry of this.keymaps) {
      if (!this.instances.get(entry.pluginId)?.active) continue
      try {
        if (entry.handleKeydown(event, context) === true) return true
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'keymap', message(cause))
      }
    }
    return false
  }

  /** The first hover card a provider gives for a place in the page, with its HTML sanitized. */
  async provideHover(context: HoverContext): Promise<PlacedHoverCard | null> {
    for (const entry of this.hoverProviders) {
      if (!this.instances.get(entry.pluginId)?.active) continue
      try {
        const card = await withTimeout(entry.provideHover(context), 3000, 'The hover provider')
        if (!card || typeof card !== 'object') continue
        const actions = Array.isArray(card.actions)
          ? card.actions
              .filter(a => a && typeof a.label === 'string' && typeof a.run === 'function')
              .slice(0, 6)
              .map(a => ({ label: optionalText(a.label, 32), kind: a.kind === 'primary' ? 'primary' as const : 'secondary' as const, run: a.run }))
              .filter(a => a.label)
          : undefined
        const placed: PlacedHoverCard = {
          pluginId: entry.pluginId,
          title: optionalText(card.title, 120),
          text: optionalText(card.text, 2000),
          html: typeof card.html === 'string' ? sanitizePluginHTML(card.html.slice(0, 20000)) : '',
          ...(actions?.length ? { actions } : {}),
        }
        if (placed.title || placed.text || placed.html || placed.actions?.length) return placed
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'hover', message(cause))
      }
    }
    return null
  }

  private findBlockAt(blocks: readonly EditorBlock[], offset: number): EditorBlock | undefined {
    let lo = 0
    let hi = blocks.length - 1
    while (lo <= hi) {
      const mid = (lo + hi) >>> 1
      const item = blocks[mid]
      if (offset < item.start) hi = mid - 1
      else if (offset > item.end) lo = mid + 1
      else return item
    }
    return undefined
  }

  /** Every provider's margin marks, each on the block its offset is in. At most 4 per block and provider. */
  gutterMarkers(documentId: string, blocks: EditorBlock[]): PlacedGutterMarker[] {
    const placed: PlacedGutterMarker[] = []
    for (const entry of this.gutterProviders) {
      try {
        const markers = entry.provideMarkers({ documentId, blocks })
        if (!Array.isArray(markers)) continue
        const perBlock = new Map<number, number>()
        markers.slice(0, 2000).forEach((marker, index) => {
          if (!marker || !Number.isInteger(marker.offset)) return
          const block = this.findBlockAt(blocks, marker.offset)
          if (!block) return
          const count = perBlock.get(block.start) ?? 0
          if (count >= 4) return
          perBlock.set(block.start, count + 1)
          const onClick = typeof marker.onClick === 'function' ? marker.onClick : undefined
          placed.push({ key: entry.key + ':' + index, pluginId: entry.pluginId, blockStart: block.start,
            icon: optionalText(marker.icon, 40), text: [...optionalText(marker.text, 16)].slice(0, 4).join(''),
            title: optionalText(marker.title, 200),
            onClick: onClick && (() => this.invoke(entry.pluginId, 'gutter', () => onClick())) })
        })
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'gutter', message(cause))
      }
    }
    return placed
  }

  /** Every provider's fold ranges that cover a block and at least one block after it. */
  foldRanges(documentId: string, blocks: EditorBlock[]): PlacedFold[] {
    const placed: PlacedFold[] = []
    const heads = new Set<number>()
    for (const entry of this.foldProviders) {
      try {
        const ranges = entry.provideFoldRanges({ documentId, blocks })
        if (!Array.isArray(ranges)) continue
        for (const range of ranges.slice(0, 2000)) {
          if (!range || !Number.isInteger(range.start) || !Number.isInteger(range.end) || range.end <= range.start) continue
          const head = this.findBlockAt(blocks, range.start)
          if (!head || heads.has(head.start)) continue
          // Binary search for the first block starting after head.start.
          let lo = 0
          let hi = blocks.length
          while (lo < hi) {
            const mid = (lo + hi) >>> 1
            if (blocks[mid].start <= head.start) lo = mid + 1
            else hi = mid
          }
          // One fold per block: the first provider to claim it keeps it.
          if (lo >= blocks.length || blocks[lo].end > range.end) continue
          heads.add(head.start)
          placed.push({ key: entry.key + ':' + head.start, pluginId: entry.pluginId, headStart: head.start, end: range.end,
            label: optionalText(range.label, 60) })
        }
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'fold', message(cause))
      }
    }
    return placed
  }

  /**
   * Fills an inline widget's container. The returned function runs the
   * widget's cleanup, once, and the plugin stopping runs it too.
   */
  renderInlineWidget(entry: InlineWidgetEntry, match: { text: string; groups: string[] }, container: HTMLElement,
    context: Omit<InlineWidgetContext, 'signal'>): () => void {
    const instance = this.instances.get(entry.pluginId)
    if (!instance?.active) return () => undefined
    const controller = new AbortController()
    let cleanup: unknown
    let done = false
    const end = this.track(instance, () => {
      if (done) return
      done = true
      controller.abort()
      try { if (typeof cleanup === 'function') cleanup() } catch (cause) { this.log(entry.pluginId, 'error', 'widget', message(cause)) }
    })
    container.dataset.pluginId = entry.pluginId
    try {
      cleanup = entry.render(match, container, {
        get documentId() { return context.documentId },
        get blockStart() { return context.blockStart },
        get blockEnd() { return context.blockEnd },
        signal: controller.signal,
      })
    } catch (cause) {
      this.log(entry.pluginId, 'error', 'widget', message(cause))
    }
    return end
  }

  /** Takes away the decorations on exactly one range, as a quick fix does for the words it replaced. */
  removeDecorations(documentId: string, start: number, end: number) {
    const hit = (item: Decoration) => item.start === start && item.end === end
    if (!this.decorations.some(entry => entry.documentId === documentId && entry.decorations.some(hit))) return
    this.decorations = this.decorations.map(entry => entry.documentId !== documentId ? entry
      : { ...entry, decorations: entry.decorations.filter(item => !hit(item)) })
  }

  /** Moves the decorations of a document across one edit, until their plugins recompute them. */
  remapDecorations(documentId: string, edit: TextEdit | null) {
    if (!edit || !this.decorations.some(entry => entry.documentId === documentId)) return
    let changed = false
    const next = this.decorations.map(entry => {
      if (entry.documentId !== documentId) return entry
      const moved = remapRanges(entry.decorations, edit)
      if (moved === entry.decorations) return entry
      changed = true
      return { ...entry, decorations: moved }
    })
    if (changed) this.decorations = next
  }

  /** The replacement the first matching input rule makes to the text before the caret. */
  matchInputRule(before: string): { entry: InputRuleEntry; start: number; text: string } | null {
    for (const entry of this.inputRules) {
      try {
        entry.match.lastIndex = 0
        const match = entry.match.exec(before)
        if (!match || match.index + match[0].length !== before.length) continue
        const text = entry.replace(match)
        if (typeof text === 'string') return { entry, start: match.index, text }
      } catch (cause) {
        this.log(entry.pluginId, 'error', 'input rule', message(cause))
      }
    }
    return null
  }

  /** The InlineRequest fields for a plugin action that sends a prompt to an AI. */
  inlineRequestFields(entry: InlineActionEntry) {
    return { action: 'plugin:' + entry.pluginId + ':' + entry.id, customPrompt: entry.prompt,
      customSystemHint: entry.systemHint, actionLabel: entry.label }
  }

  async runInlineAction(entry: InlineActionEntry, context: InlineActionContext) {
    try {
      return (await entry.run?.(context)) ?? null
    } catch (cause) {
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
  }

  applyInlineAction(entry: InlineActionEntry, result: string, context: InlineActionContext) {
    if (entry.onApply) this.invoke(entry.pluginId, entry.label, () => entry.onApply!(result, context))
  }

  async runChatCommand(entry: ChatCommandEntry, args: string) {
    try {
      return (await entry.run(args, { document: activeDocument() })) || null
    } catch (cause) {
      this.note(entry.pluginId, '/' + entry.token + ': ' + message(cause))
      throw cause
    }
  }

  async provideContext(entry: ContextProviderEntry, query = '') {
    try {
      return String(await withTimeout(entry.provide({ document: activeDocument(), query }), toolTimeout, entry.label) ?? '')
        .slice(0, maxToolResultLength)
    } catch (cause) {
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
  }

  runMessageAction(entry: MessageActionEntry, info: ChatMessageInfo) {
    this.invoke(entry.pluginId, entry.label, () => entry.run({ ...info }))
  }

  /** Converts a file with a plugin importer and saves it as a new document. */
  async runImporter(entry: ImporterEntry, file: { name: string; data: Uint8Array }, folderId = '') {
    try {
      const result = await entry.import({ name: file.name, data: file.data, text: new TextDecoder().decode(file.data) })
      if (!result || typeof result.body !== 'string') throw new TypeError('An importer must return { body }.')
      const session = this.instances.get(entry.pluginId)?.session
      if (!session) throw new Error('Plugin ' + entry.pluginId + ' is not active.')
      // Go files the metadata under the importing plugin's own namespace.
      return await pluginHost.ImportDocument(session, folderId, result.title || file.name.replace(/\.[^.]*$/, ''), result.body,
        result.kind ?? 'note', result.meta ?? null)
    } catch (cause) {
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
  }

  async runPublisher(entry: PublisherEntry) {
    const document = activeDocument()
    if (!document || this.activePublish?.status === 'running') return null
    const controller = new AbortController()
    let state: ActivePublish = { key: entry.key, pluginId: entry.pluginId, label: entry.label, status: 'running',
      message: '', fraction: null, url: '', cancel: () => { controller.abort(); update({ status: 'cancelled' }) } }
    const update = (patch: Partial<ActivePublish>) => {
      if (this.activePublish !== state) return
      state = { ...state, ...patch }
      this.activePublish = state
    }
    this.activePublish = state
    // $state.raw keeps the object itself, so identity tells whether it is still current.
    try {
      const result = await entry.publish(document, { signal: controller.signal,
        progress: (text, fraction) => update({ message: String(text).slice(0, 200),
          fraction: typeof fraction === 'number' ? Math.min(1, Math.max(0, fraction)) : null }) })
      if (controller.signal.aborted) return null
      const url = typeof result?.url === 'string' && /^https?:/i.test(result.url) ? result.url : ''
      update({ status: 'done', url, message: result?.message ?? '', fraction: 1 })
      return result ?? {}
    } catch (cause) {
      if (controller.signal.aborted) return null
      update({ status: 'failed', message: message(cause) })
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
  }

  dismissPublish() {
    if (this.activePublish?.status !== 'running') this.activePublish = null
  }

  openDocumentView(key: string | null) {
    this.activeDocumentViewId = key && this.documentViews.some(view => view.key === key) ? key : null
  }

  /** Closes the active plugin workspace tab/page (e.g. Recorder) and returns to the underlying core mode. */
  closeTab(key?: string): boolean {
    const active = workspaceMode.pluginTab
    if (!active) return false
    if (key && active.id !== key) return false
    workspaceMode.set(workspaceMode.core)
    return true
  }

  // ---- Workspace tabs, pages and settings pages. ----

  /**
   * Fills a plugin page and returns the function that empties it again. The
   * plugin's cleanup runs, its signal aborts and the container is emptied
   * when that function is called, or at once when the plugin stops.
   */
  private mountPage(pluginId: string, label: string, container: HTMLElement,
    run: (signal: AbortSignal) => unknown, onError?: (cause: unknown) => void): RenderCleanup {
    const instance = this.instances.get(pluginId)
    if (!instance?.active) return () => undefined
    const abort = new AbortController()
    let cleanup: RenderCleanup | undefined
    try {
      cleanup = this.render(pluginId, label, () => run(abort.signal))
      cleanup?.ready?.catch(cause => onError?.(cause))
    } catch (cause) {
      onError?.(cause)
    }
    const unmount: RenderCleanup = this.track(instance, () => {
      abort.abort()
      try {
        cleanup?.()
      } catch (cause) {
        console.error('[plugin ' + pluginId + '] ' + label + ' cleanup failed', cause)
        this.log(pluginId, 'error', label, message(cause))
      }
      container.replaceChildren()
    })
    if (cleanup?.ready) unmount.ready = cleanup.ready
    return unmount
  }

  /** Mounts a workspace tab or page. It needs no open document. */
  mountWorkspacePage(entry: WorkspaceTabEntry, container: HTMLElement, onError?: (cause: unknown) => void) {
    return this.mountPage(entry.pluginId, (entry.slot ? 'tab ' : 'page ') + entry.label, container,
      signal => entry.render(container, { vaultName: studio.folder?.name ?? '', signal }), onError)
  }

  /** Mounts a plugin's own settings page, which reads and saves through the plugin's own permissions. */
  mountSettingsTab(entry: SettingsTabEntry, container: HTMLElement, onError?: (cause: unknown) => void) {
    const api = this.apis.get(entry.pluginId)
    if (!api) return () => undefined
    return this.mountPage(entry.pluginId, 'settings ' + entry.title, container, signal => {
      const context: SettingsTabContext = {
        getSettings: () => api.settings.getAll(),
        setSetting: (key, value, scope) => api.settings.set(key, value, scope ? { scope } : undefined),
        getSecret: key => api.secrets.get(key),
        setSecret: (key, value) => api.secrets.set(key, value),
        deleteSecret: key => api.secrets.delete(key),
        signal,
      }
      return entry.render(container, context)
    }, onError)
  }

  // ---- Document subtypes. ----

  /**
   * Every Document subtype of the enabled plugins: registered at runtime, then
   * declared in a manifest. A subtype is still a Markdown document in Docs, so
   * ids of Edzet's own kinds, presentations and spreadsheets are left out.
   */
  get documentKindList(): DocumentKindInfo[] {
    const seen = new Set<string>()
    const result: DocumentKindInfo[] = []
    const add = (info: DocumentKindInfo) => {
      const id = info.spec.id
      if (seen.has(id) || builtinKinds.has(id) || modeForKind(id) !== 'documents') return
      seen.add(id)
      result.push(info)
    }
    for (const entry of this.documentKinds) add({ pluginId: entry.pluginId, spec: entry.spec })
    for (const plugin of this.list) {
      if (!plugin.enabled || plugin.error) continue
      for (const spec of plugin.documentKinds ?? []) add({ pluginId: plugin.id, spec: { ...spec } as DocumentKindDefinition })
    }
    return result
  }

  documentKindFor(kind: string | undefined): DocumentKindInfo | null {
    return kind ? this.documentKindList.find(info => info.spec.id === kind) ?? null : null
  }

  /** The document view a kind asks to open with, while it is registered. */
  preferredViewFor(kind: string | undefined): DocumentViewEntry | null {
    const info = this.documentKindFor(kind)
    const wanted = info?.spec.preferredView
    if (!info || !wanted) return null
    return this.documentViews.find(view => view.key === info.pluginId + ':view:' + wanted) ??
      this.documentViews.find(view => view.key === wanted) ?? null
  }

  /**
   * Creates a document of a plugin's kind from the Files sidebar: an ordinary
   * Markdown document that starts from the kind's default template and
   * carries its frontmatter defaults under meta.<plugin id>.
   */
  async createDocumentOfKind(kindId: string, input: { projectId: string; folderId: string | null; title: string; position: number }): Promise<Document> {
    const info = this.documentKindFor(kindId)
    if (!info) throw new Error('The document kind ' + kindId + ' is not available.')
    let body = ''
    if (info.spec.defaultTemplate) {
      try {
        body = kindTemplateBody((await library.ListTemplates(input.projectId)) ?? [], info.pluginId, info.spec.defaultTemplate)
      } catch (cause) {
        this.log(info.pluginId, 'warn', 'kind ' + kindId, 'The default template could not be read: ' + message(cause))
      }
    }
    const { meta, direction } = kindFrontmatter(info.spec.frontmatterDefaults)
    let created = await writing.CreateDocument({ ...record(), projectId: input.projectId, folderId: input.folderId, title: input.title,
      body, position: input.position, kind: kindId as DocumentKind, customTypeId: null, styleId: null,
      ...(direction && { direction: direction as Document['direction'] }) })
    if (Object.keys(meta).length) {
      await writing.SetDocumentMeta(created.id, info.pluginId, meta)
      created = await writing.GetDocument(created.id)
    }
    return created
  }

  async testTool(pluginId: string, toolName: string, args: Record<string, unknown> = {}): Promise<ToolTestResult> {
    const started = performance.now()
    const done = (ok: boolean, output: string, error: string) =>
      ({ ok, output, error, durationMs: Math.round(performance.now() - started) })
    const entry = this.aiTools.find(tool => tool.pluginId === pluginId && tool.name === toolName)
    if (!entry) return done(false, '', 'This tool is not registered.')
    try {
      const value: unknown = await this.runTool(entry, args)
      const output = JSON.stringify(value === undefined ? null : value, null, 2) ?? 'null'
      if (output.length > maxToolResultLength) throw new Error('The result exceeds 512 KiB.')
      return done(true, output, '')
    } catch (cause) {
      this.note(pluginId, entry.name + ': ' + message(cause))
      return done(false, '', message(cause))
    }
  }

  // ---- Themes: only the selected theme pack styles the app. ----

  /** The enabled theme plugins to choose between. */
  themes() {
    return this.list.filter(plugin => plugin.kind === 'theme' && plugin.enabled && !plugin.error)
  }

  /** Selects a theme pack, or none with null. */
  setActiveTheme(id: string | null) {
    try { localStorage.setItem(themeStorageKey, id ?? noTheme) } catch { /* The choice lasts this session. */ }
    this.refreshTheme(id ?? noTheme)
  }

  /** Called when the light, dark or system appearance changes. */
  noteAppearance(appearance: string) {
    if (appearance === this.appearance) return
    const first = !this.appearance
    this.appearance = appearance
    if (!first) this.fireThemeChange()
  }

  private fireThemeChange() {
    void hooks.doAction('theme:change', { themeId: this.activeThemeId, appearance: this.appearance })
  }

  private refreshTheme(choice?: string) {
    let saved = choice ?? ''
    if (!saved) {
      try { saved = localStorage.getItem(themeStorageKey) ?? '' } catch { /* Use the default. */ }
    }
    const themes = this.themes()
    const next = saved === noTheme ? null : (themes.find(plugin => plugin.id === saved) ?? themes[0])?.id ?? null
    for (const node of document.querySelectorAll('[data-theme-plugin]')) {
      const element = node as HTMLStyleElement
      element.media = element.dataset.themePlugin === next ? '' : 'not all'
    }
    if (next === this.activeThemeId) return
    this.activeThemeId = next
    this.fireThemeChange()
  }

  /** Marks a stylesheet of a theme pack so it applies only while selected. */
  private themeNode(plugin: PluginInfo, node: HTMLStyleElement | HTMLLinkElement) {
    if (plugin.kind !== 'theme') return
    node.dataset.themePlugin = plugin.id
    node.media = this.activeThemeId === plugin.id ? '' : 'not all'
  }

  private addThemeTokens(instance: Instance, plugin: PluginInfo) {
    const theme = plugin.theme!
    const declarations = (tokens: Record<string, string | undefined> | null | undefined) => Object.entries(tokens ?? {})
      .filter(([name, value]) => /^--[a-zA-Z0-9_-]+$/.test(name) && typeof value === 'string' && !/[;{}<>]|@import|expression/i.test(value))
      .map(([name, value]) => name + ': ' + value + ';').join(' ')
    const fonts = Object.fromEntries(Object.entries(theme.fonts ?? {})
      .map(([name, value]) => [name.startsWith('--') ? name : '--' + name + '-font', value]))
    const base = declarations({ ...theme.tokens, ...fonts })
    const light = declarations(theme.lightTokens)
    const dark = declarations(theme.darkTokens)
    const css = [
      base && ':root, .app { ' + base + ' }',
      light && '.app[data-theme="light"] { ' + light + ' }\n@media (prefers-color-scheme: light) { .app[data-theme="system"] { ' + light + ' } }',
      dark && '.app[data-theme="dark"] { ' + dark + ' }\n@media (prefers-color-scheme: dark) { .app[data-theme="system"] { ' + dark + ' } }',
    ].filter(Boolean).join('\n')
    if (!css) return
    const style = document.createElement('style')
    style.dataset.pluginId = plugin.id
    style.textContent = css
    this.themeNode(plugin, style)
    document.head.append(style)
    this.track(instance, () => style.remove())
  }

  // ---- Settings, shared by the plugin API and the Plugins view. ----

  /**
   * Schema defaults, then global values, then this vault's. The Plugins view
   * reads any plugin's settings; a plugin reads its own through its session.
   */
  async getSettings(pluginId: string, session?: string): Promise<Record<string, unknown>> {
    const schema = this.list.find(plugin => plugin.id === pluginId)?.settingsSchema ?? []
    const defaults = Object.fromEntries(schema.filter(field => field.default !== undefined && field.default !== null)
      .map(field => [field.key, field.default]))
    const read = (scope: SettingsScope) => session ? pluginHost.GetSettings(session, scope)
      : scope === 'global' ? pluginService.GetPluginSettings(pluginId) : pluginService.GetScopedPluginSettings(pluginId, scope)
    const [global, vault] = studio.folder
      ? await Promise.all([read('global'), read('vault').catch(() => null)])
      : [await read('global'), null]
    return { ...defaults, ...global, ...vault }
  }

  /** Merges a patch into one scope; a null value goes back to the default. */
  async updateSettings(pluginId: string, patch: Record<string, unknown>, scope: SettingsScope = 'global', session?: string) {
    const schema = this.list.find(plugin => plugin.id === pluginId)?.settingsSchema ?? []
    for (const [key, value] of Object.entries(patch)) {
      const field = schema.find(item => item.key === key)
      if (!field || value === null) continue
      const expected = field.type === 'boolean' || field.type === 'number' ? field.type : 'string'
      const options = field.type === 'select' ? field.options ?? [] : null
      if (typeof value !== expected || (options && !options.some(option => option.value === value)) ||
          (typeof value === 'number' && (value < (field.min ?? -Infinity) || value > (field.max ?? Infinity)))) {
        throw new TypeError('The value for setting "' + key + '" is not valid.')
      }
    }
    if (session) await pluginHost.PatchSettings(session, patch, scope)
    else await pluginService.PatchPluginSettings(pluginId, patch, scope)
    await this.settingsChanged(pluginId)
  }

  async resetSettings(pluginId: string, scope: SettingsScope = 'global', session?: string) {
    if (session) await pluginHost.ResetSettings(session, scope)
    else await pluginService.ResetPluginSettings(pluginId, scope)
    await this.settingsChanged(pluginId)
  }

  private async settingsChanged(pluginId: string) {
    const listeners = this.instances.get(pluginId)?.settingsListeners
    if (!listeners?.size) return
    const values = await this.getSettings(pluginId)
    for (const listener of [...listeners]) this.invoke(pluginId, 'settings.onChange', () => listener({ ...values }))
  }

  runSlashCommand(entry: SlashCommandEntry) {
    this.invoke(entry.pluginId, '/' + entry.token, () => entry.run({
      editor: this.editorFor(entry.pluginId), document: activeDocument(), insert: this.userInsert(entry.pluginId, insertAtCursor),
    }))
  }

  runSelectionAction(entry: SelectionActionEntry, selection: EditorSelection) {
    this.invoke(entry.pluginId, entry.label, () => entry.run({ ...selection }, {
      editor: this.editorFor(entry.pluginId), document: activeDocument(),
      replace: this.userInsert(entry.pluginId, (text: string) => replaceRange(selection.start, selection.end, text)),
    }))
  }

  private editorFor(pluginId: string): PluginEditorAPI {
    const api = this.apis.get(pluginId)
    if (!api) throw new Error('Plugin ' + pluginId + ' is not active.')
    return api.editor
  }

  /** An edit the user asked for by running something: it needs liveness, not a permission. */
  private userInsert(pluginId: string, write: (text: string) => boolean) {
    const instance = this.instances.get(pluginId)
    return (text: string) => {
      if (!instance?.active) throw new Error('Plugin ' + pluginId + ' is not active.')
      return write(text)
    }
  }

  /** Calls a panel's render function and reports a failure on the plugin. */
  renderPanel(entry: PanelEntry, container: HTMLElement): RenderCleanup | undefined {
    return this.render(entry.pluginId, 'panel ' + entry.title, () => entry.render(container))
  }

  renderDocumentView(entry: DocumentViewEntry, container: HTMLElement, document: PluginDocument): RenderCleanup | undefined {
    return this.render(entry.pluginId, 'view ' + entry.label, () => entry.render(container, document))
  }

  updateDocumentView(entry: DocumentViewEntry, document: PluginDocument): Promise<void> | undefined {
    if (entry.onUpdate) return this.invoke(entry.pluginId, entry.label, () => entry.onUpdate!(document))
    return undefined
  }

  private render(pluginId: string, label: string, run: () => unknown): RenderCleanup | undefined {
    const fail = (cause: unknown) => {
      console.error('[plugin ' + pluginId + '] ' + label + ' failed', cause)
      this.note(pluginId, label + ': ' + message(cause))
    }
    let result: unknown
    try {
      result = run()
    } catch (cause) {
      fail(cause)
      throw cause
    }
    if (typeof result === 'function') return result as RenderCleanup
    if (!result || typeof (result as PromiseLike<unknown>).then !== 'function') return undefined
    let disposed = false
    let inner: (() => void) | undefined
    const cleanup: RenderCleanup = () => { disposed = true; inner?.(); inner = undefined }
    cleanup.ready = Promise.resolve(result).then(value => {
      if (typeof value !== 'function') return
      if (disposed) value()
      else inner = value as () => void
    }, cause => { fail(cause); throw cause })
    // A caller that ignores `ready` must not leave an unhandled rejection.
    cleanup.ready.catch(() => undefined)
    return cleanup
  }

  /**
   * Runs a plugin export format on the saved document and saves the result
   * through the native save dialog. Resolves to null if nothing was saved.
   * The caller fires export:after.
   */
  async runExportFormat(entry: ExportFormatEntry, document = activeDocument()) {
    if (!document) return null
    let output: ExportOutput
    try {
      // export:before is a filter, as it is for the built-in formats: it may
      // change the title or the content this format receives, or cancel.
      const initial = { documentId: document.id, format: entry.key, ext: entry.ext, title: document.title, content: document.body }
      const prepared = await applyExportBefore(hooks, initial)
      if (!prepared) return null
      if (typeof prepared.title === 'string') document = { ...document, title: prepared.title }
      if (typeof prepared.content === 'string') document = { ...document, body: prepared.content }
      output = await entry.run(document)
    } catch (cause) {
      this.note(entry.pluginId, entry.label + ': ' + message(cause))
      throw cause
    }
    if (output === null || output === undefined) return null
    const named = namedExport(output)
    const raw = named ? named.content : output as ExportContent
    const blob = exportBlob(raw)
    if (blob.size > maxExportBytes) throw new Error('The export exceeds 16 MiB.')
    const name = (typeof named?.filename === 'string' ? named.filename.replace(/\.[^./\\]*$/, '') : '') ||
      document.title || 'Untitled'
    if (typeof raw !== 'string') {
      const path = await saveCustomExportBytes(name, entry.ext, await blobBase64(blob))
      return path ? { path, filename: path.split(/[/\\]/).pop() ?? name + entry.ext } : null
    }
    const result = await exportCustom(name + entry.ext, await blobBase64(blob))
    return result.cancelled || !result.path ? null : { path: result.path, filename: result.filename }
  }

  private register<T extends Owned>(instance: Instance, read: () => T[], write: (next: T[]) => void, entry: T) {
    if (read().some(item => item.key === entry.key)) throw new Error(entry.key + ' is already registered.')
    write(this.byManifestOrder([...read(), entry]))
    return this.track(instance, () => write(read().filter(item => item !== entry)))
  }

  private readonly apis = new Map<string, EdzetPluginAPI>()

  /**
   * Puts the liveness check and the permission check in front of every method,
   * so none can be forgotten.
   */
  private guard<T extends Record<string, Record<string, unknown>>>(plugin: PluginInfo, instance: Instance, api: T): T {
    const id = plugin.id
    const granted = new Set(plugin.permissions ?? [])
    for (const [namespace, methods] of Object.entries(api)) {
      const savesState = namespace === 'storage' || namespace === 'settings'
      for (const [name, raw] of Object.entries(methods)) {
        const method = namespace + '.' + name
        const call = raw as (...args: unknown[]) => unknown
        const check = (args: unknown[]) => {
          if (!instance.active || (instance.deactivating && !savesState)) throw new Error('Plugin ' + id + ' is not active.')
          const needed = method === 'hooks.addAction' || method === 'hooks.addFilter'
            ? hookPermission(args[0] as string) : METHOD_PERMISSIONS[method]
          if (method === 'runtime.status' && !RUNTIME_PERMISSIONS.some(p => granted.has(p))) {
            throw new Error('Plugin ' + id + ' needs a runtime permission to use api.runtime.status.')
          }
          if (needed) this.requirePermission(id, granted, needed, method)
        }
        methods[name] = call.constructor.name === 'AsyncFunction'
          ? async (...args: unknown[]) => { check(args); return call(...args) }
          : (...args: unknown[]) => { check(args); return call(...args) }
      }
    }
    return api
  }

  private requirePermission(pluginId: string, granted: Set<string>, permission: PluginPermission, method: string) {
    if (granted.has(permission)) return
    const error = permissionError(pluginId, permission, 'api.' + method)
    this.log(pluginId, 'error', 'permission', error.message)
    throw error
  }

  private createAPI(plugin: PluginInfo, instance: Instance): EdzetPluginAPI {
    const id = plugin.id
    // Every call into Go below carries this and no plugin id: Go takes the
    // identity from the session, so a plugin cannot act as another one.
    const token = instance.session
    /** For writes that happen after an await, when the plugin may be gone. */
    const live = () => {
      if (!instance.active) throw new Error('Plugin ' + id + ' is not active.')
    }
    const key = (kind: string, name: string) => id + ':' + kind + ':' + name
    const add = <T extends Owned>(read: () => T[], write: (next: T[]) => void, entry: T) => this.register(instance, read, write, entry)
    const optional = <T>(value: T | undefined, what: string) => value === undefined ? undefined : requireFunction(value, what)
    /** A fence language no other plugin renders yet. */
    const blockLanguage = (value: unknown) => {
      const language = requireText(value, 'A block language', 32).toLowerCase()
      if (!/^[a-z0-9_+#.-]+$/.test(language)) throw new TypeError('A block language is letters, digits and + # . _ - only.')
      if (this.blockRenderers.some(item => item.language === language)) throw new Error(language + ' blocks already have a renderer.')
      return language
    }
    const tabMode = (localId: string, slot: boolean): PluginWorkspaceMode => `plugin:${id}:${slot ? 'tab' : 'page'}:${localId}`
    /** Registers a workspace tab (slot) or page with the runtime and the top bar. */
    const addPage = (def: WorkspaceTabDefinition | WorkspacePageDefinition, label: string, slot: boolean) => {
      const localId = requireId(def?.id, slot ? 'A workspace tab' : 'A page')
      const mode = tabMode(localId, slot)
      const entry: WorkspaceTabEntry = { key: mode, pluginId: id, mode, id: localId, label, slot,
        title: optionalText(def.title, 120) || label, icon: optionalText(def.icon, 40), render: requireFunction(def.render, 'render') }
      const remove = this.register(instance, () => this.workspaceTabs, next => { this.workspaceTabs = next }, entry)
      let unregister: () => void
      try {
        unregister = workspaceMode.registerTab({ id: mode, pluginId: id, label, title: entry.title, icon: entry.icon, slot,
          openOnLoad: slot && (def as WorkspaceTabDefinition).openOnLoad === true })
      } catch (cause) {
        remove()
        throw cause
      }
      return { entry, dispose: this.track(instance, () => { unregister(); remove() }) }
    }
    instance.jobs?.dispose()
    const scheduler = instance.jobs = new JobScheduler({
      warn: text => {
        console.warn('[plugin ' + id + '] ' + text)
        this.log(id, 'warn', 'jobs', text)
      },
      onError: (cause, what) => {
        console.error('[plugin ' + id + '] job ' + what + ' failed', cause)
        this.note(id, what + ': ' + message(cause))
      },
    })

    const metaTarget = (options?: { documentId?: string }) => {
      const documentId = options?.documentId || editor.draft?.document.id
      if (!documentId) throw new Error('No document is open. Pass documentId.')
      return documentId
    }
    const writeMeta = async (patch: Record<string, unknown>, options?: { documentId?: string }) => {
      const documentId = metaTarget(options)
      // Saving first keeps the metadata write from conflicting with pending edits.
      if (editor.draft?.document.id === documentId && !await editor.flush()) {
        throw new Error(editor.error || 'The document could not be saved.')
      }
      live()
      return { ...(await pluginHost.SetDocumentMeta(token, documentId, patch)) } as Record<string, unknown>
    }
    const requireKey = (value: unknown) => requireText(value, 'A metadata key', 120)

    /** The saved version of a document, with pending editor changes written first. */
    const queryIndex = async (filter?: IndexFilter, ids?: string[]): Promise<IndexedDocument[]> => {
      const found = await pluginHost.QueryIndex(token, {
        ids: ids ?? [], kinds: kindList(filter?.kind), folderId: filter?.folderId || null, root: filter?.folderId === null,
        tag: typeof filter?.tag === 'string' ? filter.tag : '', meta: metaFilter(filter?.meta),
        hasTask: filter?.hasTask ?? '', sortBy: filter?.sortBy ?? '', limit: Math.max(0, Math.floor(filter?.limit ?? 0)),
      })
      return (found ?? []).map(item => ({ ...item, folderId: item.folderId ?? null, meta: item.meta ?? {}, tags: item.tags ?? [],
        links: item.links ?? [], headings: item.headings ?? [] })) as IndexedDocument[]
    }
    const current = async (documentId: string) => {
      if (editor.draft?.document.id === documentId && !await editor.flush()) {
        throw new Error(editor.error || 'The document could not be saved.')
      }
      const found = await pluginHost.GetDocument(token, documentId)
      live()
      return found
    }
    const position = (folderId: string | null) =>
      Math.max(-1, ...studio.documents.filter(item => item.folderId === folderId).map(item => item.position)) + 1

    const storageData = (data: unknown): Record<string, unknown> => {
      if (data === null || typeof data !== 'object' || Array.isArray(data)) {
        throw new TypeError('Plugin storage holds one JSON object.')
      }
      return data as Record<string, unknown>
    }
    const readStore = async (scope: SettingsScope = 'global'): Promise<Record<string, unknown>> =>
      ({ ...(await pluginHost.GetSettings(token, scope)) })
    const ownMeta = async (options?: { documentId?: string }) =>
      ({ ...(await pluginHost.GetDocumentMeta(token, metaTarget(options))) }) as Record<string, unknown>
    /** Asks the user before media that documents still use is deleted. */
    const confirmDelete = (path: string, uses: number, anchor?: DeleteAnchor) => {
      this.activeConfirm?.resolve(false)
      return new Promise<boolean>(resolve => {
        const entry: ActiveConfirm = { pluginId: id, title: 'Delete media in use',
          message: plugin.name + ' wants to delete ' + path + ', which ' + uses + (uses === 1 ? ' document uses.' : ' documents use.'),
          confirmLabel: 'Delete', danger: true, anchor,
          resolve: ok => { if (this.activeConfirm === entry) this.activeConfirm = null; resolve(ok === true) } }
        this.activeConfirm = entry
      })
    }

    const secretKey = (name: unknown) => {
      if (typeof name !== 'string' || !secretKeyPattern.test(name)) {
        throw new TypeError('A secret key is 1 to 64 letters, digits, dots, dashes or underscores.')
      }
      return name
    }
    const plainHeaders = (headers: unknown): Record<string, string> | undefined => {
      if (headers === undefined || headers === null) return undefined
      if (typeof headers !== 'object' || Array.isArray(headers)) throw new TypeError('Headers are an object of strings.')
      return Object.fromEntries(Object.entries(headers as Record<string, unknown>).map(([name, value]) => [name, String(value)]))
    }
    /**
     * One outbound call: an id Go can cancel it by, and an abort that follows
     * the caller's signal and the plugin's unload.
     */
    const outbound = (signal?: AbortSignal) => {
      const controller = new AbortController()
      const requestId = id + '-' + (++this.nonce).toString(36) + '-' + Math.random().toString(36).slice(2, 10)
      const listeners = new Set<() => void>()
      let finished = false
      const abort = () => {
        if (finished || controller.signal.aborted) return
        controller.abort()
        // Go stops the upstream request even where the webview does not report the abort.
        if (instance.session) netCancel(token, requestId)
        for (const listener of [...listeners]) listener()
      }
      const untrack = this.track(instance, abort)
      const done = () => {
        if (finished) return
        finished = true
        signal?.removeEventListener('abort', abort)
        instance.disposers.delete(untrack)
      }
      if (signal?.aborted) abort()
      else signal?.addEventListener('abort', abort, { once: true })
      return { requestId, signal: controller.signal, abort, done, onAbort: (listener: () => void) => { listeners.add(listener) } }
    }
    const wireRequest = async (options: NetRequestOptions | NetStreamOptions, requestId: string): Promise<NetWireRequest> => {
      const wire: NetWireRequest = { requestId, url: requireText(options?.url, 'A URL', 8192) }
      if (options.method !== undefined) wire.method = String(options.method)
      const headers = plainHeaders(options.headers) ?? {}
      if (typeof options.timeoutMs === 'number' && options.timeoutMs > 0) wire.timeoutMs = Math.round(options.timeoutMs)
      if (options.followRedirects === false) wire.followRedirects = false
      if ([options.body, options.json, options.multipart].filter(part => part !== undefined).length > 1) {
        throw new TypeError('Give at most one of body, json and multipart.')
      }
      if (options.multipart !== undefined) {
        if (!Array.isArray(options.multipart)) throw new TypeError('multipart is a list of parts.')
        wire.multipart = await Promise.all(options.multipart.map(async part => ({
          fieldName: requireText(part?.name, 'A multipart field name', 200),
          ...(part.filename !== undefined && { filename: String(part.filename) }),
          ...(part.contentType !== undefined && { contentType: String(part.contentType) }),
          ...(part.dataPath !== undefined ? { dataPath: dataPath(part.dataPath), dataScope: dataScope(part.dataScope) }
            : part.data !== undefined ? { dataBase64: await blobBase64(exportBlob(part.data)) } : { textValue: String(part.value ?? '') }),
        })))
      } else if (options.json !== undefined) {
        wire.bodyText = JSON.stringify(options.json)
        if (!Object.keys(headers).some(name => name.toLowerCase() === 'content-type')) headers['Content-Type'] = 'application/json'
      } else if (typeof options.body === 'string') {
        wire.bodyText = options.body
      } else if (options.body !== undefined && options.body !== null) {
        wire.bodyBase64 = await blobBase64(exportBlob(options.body))
      }
      if (Object.keys(headers).length) wire.headers = headers
      return wire
    }
    /** One data call, ended when the plugin is unloaded. `read` runs while the call can still be ended. */
    const dataCall = async <T>(method: string, url: string, options: { body?: BodyInit; headers?: Record<string, string> },
      read: (response: Response) => T | Promise<T>): Promise<T> => {
      const controller = new AbortController()
      const untrack = this.track(instance, () => controller.abort())
      try {
        return await read(await ioFetch(token, method, url, { ...options, signal: controller.signal }))
      } finally {
        instance.disposers.delete(untrack)
      }
    }
    const readRange = async (scope: DataScope, path: string, offset?: number, length?: number) => {
      if (length === 0) return new Uint8Array(0)
      const ranged = offset !== undefined || length !== undefined
      const start = offset ?? 0
      const headers = ranged ? { Range: 'bytes=' + start + '-' + (length === undefined ? '' : start + length - 1) } : undefined
      try {
        return await dataCall('GET', dataUrl(scope, path), { headers }, async response => new Uint8Array(await response.arrayBuffer()))
      } catch (cause) {
        // Reading past the end of a file gives no bytes, as with any file.
        if (cause instanceof PluginNetError && cause.status === 416) return new Uint8Array(0)
        throw cause
      }
    }
    const writeWhole = (scope: DataScope, path: string, body: Uint8Array | Blob) =>
      dataCall('PUT', dataUrl(scope, path), { body: body as BodyInit, headers: { 'Content-Type': 'application/octet-stream' } },
        async response => ({ ...((await response.json()) as { entry: DataEntry }).entry }))
    const entryOf = (entry: DataEntry): DataEntry => ({ path: entry.path, isDir: entry.isDir, size: entry.size, modifiedAt: entry.modifiedAt })

    const api = {
      hooks: {
        addAction: (name: string, fn: (...args: any[]) => unknown, priority?: number) => hooks.addAction(name, fn, priority, id),
        addFilter: (name: string, fn: (...args: any[]) => unknown, priority?: number) => {
          // An unselected theme pack must not restyle publications either.
          const run = plugin.kind === 'theme' && name === 'html:css' && typeof fn === 'function'
            ? (value: unknown, ...args: unknown[]) => this.activeThemeId === id ? fn(value, ...args) : value : fn
          return hooks.addFilter(name, run, priority, id)
        },
        doAction: async (name: string, ...args: unknown[]) => hooks.doAction(name, ...args),
        applyFilters: async (name: string, value: unknown, ...args: unknown[]) => hooks.applyFilters(name, value, ...args),
        applyFiltersSync: (name: string, value: unknown, ...args: unknown[]) => hooks.applyFiltersSync(name, value, ...args),
      },
      document: {
        getMeta: async (name: string, options?: { documentId?: string }) => (await ownMeta(options))[requireKey(name)],
        getAllMeta: async (options?: { documentId?: string }) => ownMeta(options),
        setMeta: async (name: string, value: unknown, options?: { documentId?: string }) =>
          writeMeta({ [requireKey(name)]: value ?? null }, options),
        deleteMeta: async (name: string, options?: { documentId?: string }) => writeMeta({ [requireKey(name)]: null }, options),
      },
      editor: {
        registerFileFormatEditor: (formatId: string, handler: PluginFileEditorRegistration) => {
          this.requirePermission(id, new Set(plugin.permissions ?? []), 'workspace:read', 'editor.registerFileFormatEditor')
          return this.track(instance, fileEditors.register(plugin, token, formatId, handler, error => this.note(id, error)))
        },
        getContent: () => content(),
        setContent: (text: string) => setContent(text),
        getSelection: () => selection(),
        getSelections: () => {
          const bridge = currentBridge()
          const one = selection()
          return bridge?.getSelections?.() ?? (one ? [one] : [])
        },
        getBlocks: () => currentBridge()?.getBlocks?.() ?? plainBlocks(content()),
        getActiveBlock: () => {
          const active = currentBridge()?.getActiveBlock?.()
          if (active !== undefined) return active
          const at = selection()
          return at ? plainBlocks(content()).find(block => at.start >= block.start && at.start <= block.end) ?? null : null
        },
        getStats: (text?: string) => measureDocument(typeof text === 'string' ? text : content()),
        replaceSelection: (text: string) => {
          const at = selection()
          return !!at && replaceRange(at.start, at.end, text)
        },
        insertAtCursor: (text: string) => insertAtCursor(text),
        replaceRange: (start: number, end: number, text: string) => {
          if (!Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end < start || end > content().length) return false
          return replaceRange(start, end, text)
        },
        getActiveDocument: () => activeDocument(),
        openDocument: async (documentId: string) => {
          if (typeof documentId !== 'string' || !documentId) return false
          await studio.selectDocument(documentId)
          return editor.draft?.document.id === documentId
        },
        scrollToOffset: (offset: number) => currentBridge()?.scrollToOffset?.(offset) ?? false,
        scrollToHeading: (heading: string) => currentBridge()?.scrollToHeading?.(heading) ?? false,
        setDecorations: (group: string, decorations: Decoration[]) => {
          const name = requireId(group, 'A decoration group')
          const documentId = editor.draft?.document.id
          if (!documentId || !Array.isArray(decorations)) return () => undefined
          const entry: DecorationEntry = { key: key('decoration', name), pluginId: id, group: name, documentId,
            decorations: decorations.slice(0, 2000)
              .filter(item => Number.isInteger(item?.start) && Number.isInteger(item?.end) && item.start >= 0 && item.end >= item.start)
              .map(item => ({ ...item, className: item.className?.replace(/[^\w -]/g, ''), message: item.message?.slice(0, 400) })) }
          this.decorations = [...this.decorations.filter(item => item.key !== entry.key), entry]
          return this.track(instance, () => { this.decorations = this.decorations.filter(item => item !== entry) })
        },
        clearDecorations: (group?: string) => {
          this.decorations = this.decorations.filter(item => item.pluginId !== id || (group !== undefined && item.group !== group))
        },
        registerInputRule: (rule: InputRule) => {
          if (!(rule?.match instanceof RegExp) && Object.prototype.toString.call(rule?.match) !== '[object RegExp]') {
            throw new TypeError('An input rule needs a RegExp match.')
          }
          return add(() => this.inputRules, next => { this.inputRules = next }, { key: key('input', requireId(rule.id, 'An input rule')),
            pluginId: id, match: rule.match, replace: requireFunction(rule.replace, 'replace') })
        },
        // Kept for plugins written before block processors: a processor with static HTML only.
        registerBlockRenderer: (renderer: BlockRenderer) => {
          const render = requireFunction(renderer?.render, 'render')
          const language = blockLanguage(renderer?.language)
          return add(() => this.blockRenderers, next => { this.blockRenderers = next }, {
            key: key('block', requireId(renderer.id, 'A block renderer')), pluginId: id, language,
            renderStatic: source => render(source, { document: activeDocument(), language }) })
        },
        registerBlockProcessor: (name: string, processor: BlockProcessor | BlockProcessor['render']) => {
          const language = blockLanguage(name)
          const handler = typeof processor === 'function' ? { render: processor } : processor
          const mount = requireFunction(handler?.render, 'render')
          const renderStatic = optional(handler.renderStatic, 'renderStatic')
          return add(() => this.blockRenderers, next => { this.blockRenderers = next }, {
            key: key('block', language.replace(/[^a-z0-9_-]/g, '-')), pluginId: id, language,
            mount: (source, container, context) => mount.call(handler, source, container, context),
            renderStatic: renderStatic && ((source, context) => renderStatic.call(handler, source, context)) })
        },
        registerSuggester: (suggester: Suggester) => {
          const trigger = suggester?.trigger
          if (!(typeof trigger === 'string' && trigger && trigger.length <= 8 && !/\s/.test(trigger)) && !isRegExp(trigger)) {
            throw new TypeError('A suggester needs a trigger: a short string without spaces, or a RegExp.')
          }
          return add(() => this.suggesters, next => { this.suggesters = next }, {
            key: key('suggest', requireId(suggester.id, 'A suggester')), pluginId: id, trigger,
            onTrigger: optional(suggester.onTrigger, 'onTrigger')?.bind(suggester),
            getSuggestions: requireFunction(suggester.getSuggestions, 'getSuggestions').bind(suggester),
            onSelect: optional(suggester.onSelect, 'onSelect')?.bind(suggester) })
        },
        registerHoverProvider: (provider: HoverProvider) =>
          add(() => this.hoverProviders, next => { this.hoverProviders = next }, {
            key: key('hover', requireId(provider?.id, 'A hover provider')), pluginId: id,
            provideHover: requireFunction(provider.provideHover, 'provideHover').bind(provider) }),
        registerGutterProvider: (provider: GutterProvider) =>
          add(() => this.gutterProviders, next => { this.gutterProviders = next }, {
            key: key('gutter', requireId(provider?.id, 'A gutter provider')), pluginId: id,
            provideMarkers: requireFunction(provider.provideMarkers, 'provideMarkers').bind(provider) }),
        registerFoldProvider: (provider: FoldProvider) =>
          add(() => this.foldProviders, next => { this.foldProviders = next }, {
            key: key('fold', requireId(provider?.id, 'A fold provider')), pluginId: id,
            provideFoldRanges: requireFunction(provider.provideFoldRanges, 'provideFoldRanges').bind(provider) }),
        registerInlineWidget: (widget: InlineWidget) => {
          if (!isRegExp(widget?.match)) throw new TypeError('An inline widget needs a RegExp match.')
          return add(() => this.inlineWidgets, next => { this.inlineWidgets = next }, {
            key: key('widget', requireId(widget.id, 'An inline widget')), pluginId: id,
            // Every match in a block is wanted, whatever flags the plugin gave.
            match: new RegExp(widget.match.source, [...new Set(widget.match.flags.replace(/[gy]/g, '') + 'g')].join('')),
            render: requireFunction(widget.render, 'render').bind(widget) })
        },
        registerKeymap: (keymap: Keymap) => {
          const entry: KeymapEntry = { key: key('keymap', requireId(keymap?.id, 'A keymap')), pluginId: id,
            priority: Number(keymap.priority) || 0, handleKeydown: requireFunction(keymap.handleKeydown, 'handleKeydown').bind(keymap) }
          if (this.keymaps.some(other => other.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          this.keymaps = [...this.keymaps, entry].sort((a, b) => b.priority - a.priority)
          return this.track(instance, () => { this.keymaps = this.keymaps.filter(other => other !== entry) })
        },
      },
      slides: {
        getActiveSlide: () => slidesBridge()?.getActiveSlide() ?? null,
        getSlides: () => slidesBridge()?.getSlides() ?? [],
        insertSlide: (slide?: SlideInput, position?: number) => {
          if (!canEdit()) return null
          const input = slide && typeof slide === 'object' ? slide : {}
          return slidesBridge()?.insertSlide(input, Number.isInteger(position) ? position : undefined) ?? null
        },
        updateSlide: (slide: number | string, patch: SlidePatch) => {
          if (!canEdit() || !patch || typeof patch !== 'object') return false
          if (typeof slide !== 'string' && !Number.isInteger(slide)) return false
          return slidesBridge()?.updateSlide(slide, patch) ?? false
        },
        getDesign: async () => {
          this.requirePermission(id, new Set(plugin.permissions ?? []), 'editor:read', 'slides.getDesign')
          return (await slidesBridge()?.getDesign?.()) ?? null
        },
        setDesign: async (patch: PluginDeckDesignPatch) => {
          this.requirePermission(id, new Set(plugin.permissions ?? []), 'editor:write', 'slides.setDesign')
          if (!patch || typeof patch !== 'object') throw new TypeError('setDesign requires a design patch object.')
          if (!canEdit()) throw new Error('The active presentation cannot be edited right now.')
          const bridge = slidesBridge()
          if (!bridge?.setDesign) throw new Error('No presentation is currently open.')
          await bridge.setDesign(patch)
        },
        listDesigns: async (search?: string): Promise<PluginDeckDesignCatalog> => {
          const query = typeof search === 'string' ? search.trim() : undefined
          const catalog = await slidesBridge()?.listDesigns?.(query)
          return catalog ?? { themes: [], layouts: [], starters: [] }
        },
      },
      sheets: {
        getWorkbookSummary: () => sheetsBridge()?.getWorkbookSummary() ?? null,
        getActiveSheet: () => sheetsBridge()?.getActiveSheet() ?? null,
        getSelectionRange: () => sheetsBridge()?.getSelectionRange() ?? null,
        readRange: (range: string, options?: { sheet?: number | string; values?: 'display' | 'raw' }) =>
          typeof range === 'string' ? sheetsBridge()?.readRange(range, options) ?? [] : [],
        setCellValues: (start: string, rows: (string | number | boolean | null)[][], options?: { sheet?: number | string }) => {
          if (!canEdit() || typeof start !== 'string' || !Array.isArray(rows) || !rows.every(Array.isArray)) return false
          if (rows.reduce((count, row) => count + row.length, 0) > maxSheetCells) return false
          return sheetsBridge()?.setCellValues(start, rows, options) ?? false
        },
      },
      commands: {
        registerSlashCommand: (command: SlashCommand) => {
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
        registerCommand: (command: PluginCommand) => {
          const commandId = requireId(command?.id, 'A command')
          const entry: CommandEntry = { key: key('cmd', commandId), pluginId: id, id: commandId,
            name: requireText(command.name, 'A command name', 60), description: optionalText(command.description, 160),
            category: optionalText(command.category, 40) || plugin.name, shortcut: optionalText(command.shortcut, 40),
            when: optional(command.when, 'when'), run: requireFunction(command.run, 'run') }
          const remove = add(() => this.commands, next => { this.commands = next }, entry)
          const unbind = keybindings.register(entry.key, entry.shortcut)
          return this.track(instance, () => { unbind(); remove() })
        },
      },
      ui: {
        registerMastheadButton: (button: MastheadButton) => {
          const popover = Array.isArray(button?.popover) || typeof button?.popover === 'function' ? button.popover : undefined
          return add(() => this.mastheadButtons, next => { this.mastheadButtons = next }, {
            key: key('button', requireId(button?.id, 'A masthead button')), pluginId: id,
            label: requireLabel(button.label, 'A masthead button label'), title: optionalText(button.title, 120),
            icon: optionalText(button.icon, 40), when: optional(button.when, 'when'), modes: modeList(button.modes),
            active: optional(button.active, 'active'),
            popover, onClick: popover && !button.onClick ? () => undefined : requireFunction(button.onClick!, 'onClick') })
        },
        registerPanel: (panel: PanelDefinition) => {
          const dockId: PluginPanelId = `plugin:${id}:${requireId(panel?.id, 'A panel')}`
          const defaultIcon = optionalText(panel.icon, 40) || optionalText(this.list.find(plugin => plugin.id === id)?.icon, 40)
          const entry = new PanelRecord({
            key: dockId,
            pluginId: id,
            dockId,
            title: requireText(panel.title, 'A panel title', 40),
            icon: defaultIcon,
            render: requireFunction(panel.render, 'render'),
          })
          const remove = this.register(instance, () => this.panels, next => { this.panels = next }, entry)
          layout.register(dockId, panel.defaultSide === 'left' ? 'left' : 'right', panel.defaultVisible !== false)
          const dispose = this.track(instance, () => { layout.unregister(dockId); remove() })
          const docked = () => instance.active && this.panels.includes(entry)
          const handle: PanelHandle = {
            show: () => { if (docked()) layout.show(dockId, true) },
            hide: () => { if (docked()) layout.show(dockId, false) },
            toggle: () => { if (docked()) layout.toggle(dockId) },
            update: (patch: PanelUpdate) => {
              if (!docked() || !patch || typeof patch !== 'object') return
              const nextTitle = patch.title !== undefined ? requireText(patch.title, 'A panel title', 40) : entry.title
              const nextTooltip = patch.tooltip !== undefined ? optionalText(patch.tooltip, 160) : entry.tooltip
              const nextIcon = patch.icon !== undefined ? (optionalText(patch.icon, 40) || defaultIcon) : entry.icon
              const nextBadgeText = patch.badgeText !== undefined ? optionalText(patch.badgeText, 40) : entry.badgeText
              const nextTone = patch.tone !== undefined ? indicatorTone(patch.tone) : entry.tone
              const nextActive = patch.active !== undefined ? Boolean(patch.active) : entry.active
              entry.title = nextTitle
              entry.tooltip = nextTooltip
              entry.icon = nextIcon
              entry.badgeText = nextBadgeText
              entry.tone = nextTone
              entry.active = nextActive
            },
            dispose,
          }
          return handle
        },
        registerDocumentView: (view: DocumentViewDefinition): DocumentViewHandle => {
          const entry: DocumentViewEntry = { key: key('view', requireId(view?.id, 'A document view')), pluginId: id,
            label: requireLabel(view.label, 'A document view label'), icon: optionalText(view.icon, 40),
            mode: view.mode === 'split' ? 'split' : 'replace', when: optional(view.when, 'when'),
            modes: modeList(view.modes),
            render: requireFunction(view.render, 'render'), onUpdate: optional(view.onUpdate, 'onUpdate') }
          const remove = add(() => this.documentViews, next => { this.documentViews = next }, entry)
          const close = () => { if (this.activeDocumentViewId === entry.key) this.activeDocumentViewId = null }
          return {
            open: () => { if (instance.active) this.openDocumentView(entry.key) },
            close,
            dispose: () => { close(); remove() },
          }
        },
        registerWorkspaceTab: (tab: WorkspaceTabDefinition): WorkspaceTabHandle => {
          const { entry, dispose } = addPage(tab, requireLabel(tab?.label, 'A workspace tab label'), true)
          return { activate: () => { if (instance.active && this.workspaceTabs.includes(entry)) workspaceMode.set(entry.mode) }, dispose }
        },
        registerPage: (page: WorkspacePageDefinition): WorkspacePageHandle => {
          const { entry, dispose } = addPage(page, requireText(page?.title, 'A page title', 60), false)
          return {
            open: () => { if (instance.active && this.workspaceTabs.includes(entry)) workspaceMode.set(entry.mode) },
            close: () => workspaceMode.closePage(entry.mode),
            dispose,
          }
        },
        activateTab: (tabId: string) => {
          const mode = tabMode(requireId(tabId, 'A workspace tab'), true)
          if (!this.workspaceTabs.some(entry => entry.key === mode)) throw new Error('The workspace tab ' + tabId + ' is not registered.')
          workspaceMode.set(mode)
        },
        registerSettingsTab: (tab: SettingsTabDefinition) => add(() => this.settingsTabs, next => { this.settingsTabs = next }, {
          key: key('settings', requireId(tab?.id, 'A settings tab')), pluginId: id, id: tab.id,
          title: requireText(tab.title, 'A settings tab title', 40), icon: optionalText(tab.icon, 40),
          render: requireFunction(tab.render, 'render') }),
        registerSelectionAction: (action: SelectionAction) => {
          const entry: SelectionActionEntry = { key: key('selection', requireId(action?.id, 'A selection action')), pluginId: id,
            label: requireLabel(action.label, 'A selection action label'), title: optionalText(action.title, 120),
            run: requireFunction(action.run, 'run') }
          return this.register(instance, () => this.selectionActions, next => { this.selectionActions = next }, entry)
        },
        registerExportFormat: (format: ExportFormatDefinition) => {
          const ext = typeof format?.ext === 'string' ? format.ext.trim().toLowerCase().replace(/^\.?/, '.') : ''
          if (!/^\.[a-z0-9]{1,10}$/.test(ext)) throw new TypeError('An export format needs a short alphanumeric extension.')
          const color = typeof format.color === 'string' && CSS.supports('color', format.color) ? format.color : ''
          const entry: ExportFormatEntry = { key: key('export', requireId(format.id, 'An export format')), pluginId: id,
            label: requireLabel(format.label, 'An export format label'), ext, color, run: requireFunction(format.run, 'run') }
          return this.register(instance, () => this.exportFormats, next => { this.exportFormats = next }, entry)
        },
        registerCreditBalance: (source: CreditBalanceDefinition) => {
          const harness = key('credit', requireId(source?.id, 'A credit balance'))
          const label = requireText(source.label, 'A credit balance label', 40)
          const read = requireFunction(source.read, 'read').bind(source)
          return this.track(instance, registerCreditBalance(harness, label, read))
        },
        registerStatusItem: (item: StatusItemDefinition): StatusItemHandle => {
          let entry: StatusItemEntry = { key: key('status', requireId(item?.id, 'A status item')), pluginId: id,
            align: item.align === 'left' ? 'left' : 'right', priority: Number(item.priority) || 0,
            text: optionalText(item.text, 80), tooltip: optionalText(item.tooltip, 200), icon: optionalText(item.icon, 40),
            when: optional(item.when, 'when'), modes: modeList(item.modes),
            onClick: optional(item.onClick, 'onClick'), replacesCoreSlot: coreSlot(item.replacesCoreSlot) }
          if (this.statusItems.some(other => other.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          const ordered = (items: StatusItemEntry[]) => items.sort((a, b) => b.priority - a.priority)
          this.statusItems = ordered([...this.statusItems, entry])
          const dispose = this.track(instance, () => { this.statusItems = this.statusItems.filter(other => other.key !== entry.key) })
          return {
            update: patch => {
              if (!instance.active || !this.statusItems.includes(entry)) return
              const text = patch.text !== undefined ? optionalText(patch.text, 80) : entry.text
              const tooltip = patch.tooltip !== undefined ? optionalText(patch.tooltip, 200) : entry.tooltip
              const icon = patch.icon !== undefined ? optionalText(patch.icon, 40) : entry.icon
              if (text === entry.text && tooltip === entry.tooltip && icon === entry.icon) return
              const next = { ...entry, text, tooltip, icon }
              this.statusItems = this.statusItems.map(other => other === entry ? next : other)
              entry = next
            },
            dispose,
          }
        },
        registerActivityIndicator: (indicator: ActivityIndicatorDefinition): ActivityIndicatorHandle => {
          const indicatorId = requireId(indicator?.id, 'An activity indicator')
          let entry: ActivityIndicatorEntry = {
            key: key('activity', indicatorId),
            pluginId: id,
            id: indicatorId,
            label: requireText(indicator.label, 'An activity indicator label', 60),
            tooltip: optionalText(indicator.tooltip, 160),
            icon: optionalText(indicator.icon, 40),
            tone: indicatorTone(indicator.tone, 'default'),
            visible: indicator.visible !== false,
            active: Boolean(indicator.active),
            onClick: optional(indicator.onClick, 'onClick'),
            actions: parseIndicatorActions(indicator.actions),
          }
          if (this.activityIndicators.some(other => other.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          this.activityIndicators = this.byManifestOrder([...this.activityIndicators, entry])
          const dispose = this.track(instance, () => {
            this.activityIndicators = this.activityIndicators.filter(other => other.key !== entry.key)
          })
          return {
            update: (patch: ActivityIndicatorUpdate) => {
              if (!instance.active || !this.activityIndicators.includes(entry) || !patch || typeof patch !== 'object') return
              const label = patch.label !== undefined ? requireText(patch.label, 'An activity indicator label', 60) : entry.label
              const tooltip = patch.tooltip !== undefined ? optionalText(patch.tooltip, 160) : entry.tooltip
              const icon = patch.icon !== undefined ? optionalText(patch.icon, 40) : entry.icon
              const tone = patch.tone !== undefined ? indicatorTone(patch.tone) : entry.tone
              const visible = patch.visible !== undefined ? Boolean(patch.visible) : entry.visible
              const active = patch.active !== undefined ? Boolean(patch.active) : entry.active
              const onClick = 'onClick' in patch ? (patch.onClick === undefined ? undefined : requireFunction(patch.onClick, 'onClick')) : entry.onClick
              const actions = patch.actions !== undefined ? parseIndicatorActions(patch.actions) : entry.actions
              const next: ActivityIndicatorEntry = { ...entry, label, tooltip, icon, tone, visible, active, onClick, actions }
              this.activityIndicators = this.activityIndicators.map(other => other === entry ? next : other)
              entry = next
            },
            dispose,
          }
        },
        registerContextMenuItem: (item: ContextMenuItem) => {
          if (!['canvas', 'document', 'folder', 'more'].includes(item?.target)) {
            throw new TypeError('A context menu target must be canvas, document, folder or more.')
          }
          return add(() => this.contextMenuItems, next => { this.contextMenuItems = next }, {
            key: key('menu', requireId(item.id, 'A context menu item')), pluginId: id, target: item.target,
            label: requireText(item.label, 'A context menu label', 40), icon: optionalText(item.icon, 40),
            when: optional(item.when, 'when'), run: requireFunction(item.run, 'run') })
        },
        registerSidebarBadge: (badge: SidebarBadge) => add(() => this.sidebarBadges, next => { this.sidebarBadges = next }, {
          key: key('badge', requireId(badge?.id, 'A sidebar badge')), pluginId: id,
          forDocument: optional(badge.forDocument, 'forDocument'), forFolder: optional(badge.forFolder, 'forFolder') }),
        openModal: (modal: ModalDefinition) => {
          this.activeModal?.close()
          let dispose: Dispose = () => undefined
          const entry: ActiveModal = { pluginId: id, title: requireText(modal?.title, 'A dialog title', 80),
            size: modal.size ?? 'medium', render: requireFunction(modal.render, 'render'), close: () => dispose() }
          this.activeModal = entry
          dispose = this.track(instance, () => { if (this.activeModal === entry) this.activeModal = null })
          return { close: entry.close }
        },
        confirm: async (options: ConfirmOptions) => {
          const title = requireText(options?.title, 'A dialog title', 80)
          this.activeConfirm?.resolve(false)
          return new Promise<boolean>(resolve => {
            const entry: ActiveConfirm = { pluginId: id, title,
              anchor: options.danger ? pluginDeleteAnchor(id) : undefined,
              message: optionalText(options.message, 600),
              confirmLabel: optionalText(options.confirmLabel, 28) || 'Confirm', danger: !!options.danger,
              resolve: ok => { if (this.activeConfirm === entry) this.activeConfirm = null; resolve(ok === true) } }
            this.activeConfirm = entry
          })
        },
        showQuickPick: async (items: QuickPickItem[], options?: QuickPickOptions) => {
          if (!Array.isArray(items)) throw new TypeError('showQuickPick needs an array of items.')
          this.activeQuickPick?.resolve(null)
          return new Promise<QuickPickItem | null>(resolve => {
            const entry: ActiveQuickPick = { pluginId: id, title: optionalText(options?.title, 80),
              placeholder: optionalText(options?.placeholder, 80), items: items.slice(0, 500),
              resolve: item => { if (this.activeQuickPick === entry) this.activeQuickPick = null; resolve(item) } }
            this.activeQuickPick = entry
          })
        },
        injectCSS: (css: string, options?: { scope?: boolean | string }) => {
          if (typeof css !== 'string') throw new TypeError('injectCSS needs a string of CSS.')
          const scope = options?.scope
          if (scope !== undefined && typeof scope !== 'boolean' && !validScope(scope)) {
            throw new TypeError('An injectCSS scope must be true or one selector without braces.')
          }
          // The same cleaning as a style element in plugin HTML: no @import, script URLs or expressions.
          let safe = cleanStylesheet(css)
          if (safe !== css) {
            this.log(id, 'warn', 'styles', safe.trim() ? 'injectCSS removed CSS that is not allowed.'
              : 'injectCSS dropped a stylesheet that is not allowed (@import, script URLs or expressions).')
          }
          if (targetsCoreChrome(safe) || (typeof scope === 'string' && targetsCoreChrome(scope))) {
            this.log(id, 'warn', 'styles', 'injectCSS dropped a stylesheet that restyles Edzet\'s own chrome.')
            safe = ''
          } else if (scope) {
            // Scoped to what the plugin itself renders, or to the selector it gave.
            const scoped = scopeStylesheet(safe, scope === true ? '[data-plugin-id="' + id + '"]' : scope)
            if (!scoped && safe.trim()) this.log(id, 'warn', 'styles', 'injectCSS dropped a scoped stylesheet with unbalanced braces.')
            safe = scoped
          }
          const style = document.createElement('style')
          style.dataset.pluginId = id
          style.textContent = safe
          this.themeNode(plugin, style)
          document.head.append(style)
          return this.track(instance, () => style.remove())
        },
        notify: (text: string) => {
          const note = typeof text === 'string' ? text.trim() : ''
          if (note) this.toast(id, note)
        },
        openExternal: async (url: string) => {
          if (typeof url !== 'string' || !/^https?:\/\//i.test(url.trim())) {
            throw new TypeError('Only http: and https: links can be opened.')
          }
          await pluginHost.OpenExternal(token, url.trim())
        },
      },
      ai: {
        registerTool: (tool: AIToolDefinition) => {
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
        registerProvider: (definition: AIProviderDefinition) => {
          const entry = registeredProvider(id, definition, sanitizePluginHTML)
          if (this.aiProviders.some(item => item.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          if (this.aiProviders.filter(item => item.pluginId === id).length >= maxProvidersPerPlugin) {
            throw new Error('A plugin can register at most ' + maxProvidersPerPlugin + ' AI providers.')
          }
          this.aiProviders = this.byManifestOrder([...this.aiProviders, entry])
          this.providersChanged()
          return this.track(instance, () => {
            this.aiProviders = this.aiProviders.filter(item => item !== entry)
            this.providersChanged()
          })
        },
        registerInlineAction: (action: InlineActionDefinition) => {
          const actionId = requireId(action?.id, 'An inline action')
          const prompt = optionalText(action.prompt, 4000)
          if (!prompt && typeof action.run !== 'function') throw new TypeError('An inline action needs a prompt or a run function.')
          return add(() => this.inlineActions, next => { this.inlineActions = next }, {
            key: key('inline', actionId), pluginId: id, id: actionId, label: requireLabel(action.label, 'An inline action label'),
            hint: optionalText(action.hint, 120), icon: optionalText(action.icon, 40),
            scope: action.scope === 'line' || action.scope === 'both' ? action.scope : 'selection',
            prompt, systemHint: optionalText(action.systemHint, 2000),
            run: optional(action.run, 'run'), onApply: optional(action.onApply, 'onApply'), when: optional(action.when, 'when') })
        },
        registerChatCommand: (command: ChatCommandDefinition) => {
          const token = command?.id
          if (typeof token !== 'string' || !slashPattern.test(token)) {
            throw new TypeError('A chat command id must be lowercase letters, digits or hyphens.')
          }
          if (this.chatCommands.some(item => item.token === token)) throw new Error('The chat command /' + token + ' already exists.')
          return add(() => this.chatCommands, next => { this.chatCommands = next }, { key: key('chat', token), pluginId: id, token,
            name: requireText(command.name, 'A chat command name', 40), description: optionalText(command.description, 160),
            run: requireFunction(command.run, 'run') })
        },
        registerContextProvider: (provider: ContextProviderDefinition) =>
          add(() => this.contextProviders, next => { this.contextProviders = next }, {
            key: key('context', requireId(provider?.id, 'A context provider')), pluginId: id,
            label: requireText(provider.label, 'A context provider label', 40), description: optionalText(provider.description, 160),
            provide: requireFunction(provider.provide, 'provide') }),
        registerMessageAction: (action: MessageActionDefinition) =>
          add(() => this.messageActions, next => { this.messageActions = next }, {
            key: key('message', requireId(action?.id, 'A message action')), pluginId: id,
            label: requireLabel(action.label, 'A message action label'), icon: optionalText(action.icon, 40),
            when: optional(action.when, 'when'), run: requireFunction(action.run, 'run') }),
      },
      voice: {
        registerProvider: (definition: VoiceProviderDefinition) => {
          const entry = registeredVoiceProvider(id, definition, sanitizePluginHTML)
          if (this.voiceProviders.some(item => item.key === entry.key)) throw new Error(entry.key + ' is already registered.')
          if (this.voiceProviders.filter(item => item.pluginId === id).length >= maxVoiceProvidersPerPlugin) {
            throw new Error('A plugin can register at most ' + maxVoiceProvidersPerPlugin + ' voice providers.')
          }
          this.voiceProviders = this.byManifestOrder([...this.voiceProviders, entry])
          return this.track(instance, () => {
            this.voiceHost.abortProvider(
              entry.key,
              instance.active ? 'The voice provider was unregistered.' : 'The plugin was turned off.',
            )
            this.voiceProviders = this.voiceProviders.filter(item => item !== entry)
          })
        },
        getState: (): VoiceState => {
          const current = this.voiceHost.getState()
          return { active: !!current.active, phase: current.phase, providerKey: current.providerKey ?? null }
        },
      },
      io: {
        registerImporter: (importer: ImporterDefinition) => {
          const extensions = (Array.isArray(importer?.extensions) ? importer.extensions : [])
            .map(ext => String(ext).trim().toLowerCase().replace(/^\.?/, '.')).filter(ext => /^\.[a-z0-9]{1,10}$/.test(ext))
          if (!extensions.length) throw new TypeError('An importer needs at least one file extension.')
          return add(() => this.importers, next => { this.importers = next }, {
            key: key('import', requireId(importer.id, 'An importer')), pluginId: id,
            label: requireLabel(importer.label, 'An importer label'), extensions, import: requireFunction(importer.import, 'import') })
        },
        registerPublisher: (publisher: PublisherDefinition) =>
          add(() => this.publishers, next => { this.publishers = next }, {
            key: key('publish', requireId(publisher?.id, 'A publisher')), pluginId: id,
            label: requireLabel(publisher.label, 'A publisher label'), icon: optionalText(publisher.icon, 40),
            publish: requireFunction(publisher.publish, 'publish') }),
      },
      storage: {
        get: async (options?: { scope?: SettingsScope }) => readStore(options?.scope),
        set: async (data: Record<string, unknown>, options?: { scope?: SettingsScope }) => {
          const next = storageData(data)
          const scope = options?.scope ?? 'global'
          if (scope === 'global') await pluginHost.SetSettings(token, next)
          else {
            const removed = Object.keys(await readStore(scope)).filter(name => !(name in next))
            await pluginHost.PatchSettings(token, { ...next, ...Object.fromEntries(removed.map(name => [name, null])) }, scope)
          }
          await this.settingsChanged(id)
        },
        patch: async (patch: Record<string, unknown>, options?: { scope?: SettingsScope }) => {
          const next = await pluginHost.PatchSettings(token, storageData(patch), options?.scope ?? 'global')
          await this.settingsChanged(id)
          return { ...next } as Record<string, unknown>
        },
        delete: async (name: string, options?: { scope?: SettingsScope }) => {
          await pluginHost.PatchSettings(token, { [name]: null }, options?.scope ?? 'global')
          await this.settingsChanged(id)
        },
        reset: async (options?: { scope?: SettingsScope }) => this.resetSettings(id, options?.scope, token),
      },
      settings: {
        get: async (name: string) => (await this.getSettings(id, token))[name],
        getAll: async () => this.getSettings(id, token),
        set: async (name: string, value: unknown, options?: { scope?: SettingsScope }) => {
          if (plugin.settingsSchema?.some(field => field.key === name && field.type === 'secret')) this.knowSecret(id, value)
          return this.updateSettings(id, { [name]: value ?? null }, options?.scope, token)
        },
        onChange: (listener: (values: Record<string, unknown>) => void) => {
          instance.settingsListeners.add(requireFunction(listener, 'onChange'))
          return this.track(instance, () => { instance.settingsListeners.delete(listener) })
        },
      },
      db: {
        query: async (sql: string, params: unknown[] = [], opts: PluginDBOptions = {}) => pluginHost.DBQuery(token, { sql, params }, opts),
        exec: async (sql: string, params: unknown[] = [], opts: PluginDBOptions = {}) => pluginHost.DBExec(token, { sql, params }, opts),
        transaction: async (statements: PluginDBStatement[], opts: PluginDBOptions = {}) => pluginHost.DBTransaction(token, statements, opts),
        migrate: async (migrations: PluginDBMigration[], opts: PluginDBOptions = {}) => pluginHost.DBMigrate(token, migrations, opts),
        info: async (opts: PluginDBOptions = {}) => pluginHost.DBInfo(token, opts),
        close: async (opts: PluginDBOptions = {}) => pluginHost.DBClose(token, opts),
      },
      runtime: {
        status: async () => pluginHost.RuntimeStatus(token),
        runGo: async (req: PluginScriptRequest) => pluginHost.RunScript(token, 'go', req),
        runPython: async (req: PluginScriptRequest) => pluginHost.RunScript(token, 'python', req),
        runR: async (req: PluginScriptRequest) => pluginHost.RunScript(token, 'r', req),
      },
      data: {
        readText: async (path: string, options?: { scope?: DataScope }) =>
          new TextDecoder().decode(await readRange(dataScope(options?.scope), dataPath(path))),
        readBytes: async (path: string, options?: { scope?: DataScope; offset?: number; length?: number }) =>
          readRange(dataScope(options?.scope), dataPath(path), wholeNumber(options?.offset, 'offset'), wholeNumber(options?.length, 'length')),
        writeText: async (path: string, content: string, options?: { scope?: DataScope }) => {
          if (typeof content !== 'string') throw new TypeError('writeText takes a string.')
          return writeWhole(dataScope(options?.scope), dataPath(path), new TextEncoder().encode(content))
        },
        writeBytes: async (path: string, data: Uint8Array | ArrayBuffer | Blob, options?: { scope?: DataScope }) =>
          writeWhole(dataScope(options?.scope), dataPath(path), data instanceof Blob ? data : dataBytes(data)),
        readStream: async (path: string, options?: { scope?: DataScope; offset?: number; length?: number; chunkSize?: number }) => {
          const scope = dataScope(options?.scope)
          const name = dataPath(path)
          const entry = await pluginHost.DataStat(token, scope, name)
          if (!entry || entry.isDir) throw new PluginNetError('the file does not exist', 'not_found', 404)
          let position = Math.min(wholeNumber(options?.offset, 'offset') ?? 0, entry.size)
          const length = wholeNumber(options?.length, 'length')
          const end = length === undefined ? entry.size : Math.min(entry.size, position + length)
          const step = Math.min(maxDataChunkBytes, Math.max(minDataChunkBytes, wholeNumber(options?.chunkSize, 'chunkSize') ?? dataChunkBytes))
          return new ReadableStream<Uint8Array>({
            // One piece per pull, so a slow reader holds one piece in memory.
            pull: async controller => {
              if (position >= end) return controller.close()
              const chunk = await readRange(scope, name, position, Math.min(step, end - position))
              if (!chunk.length) return controller.close()
              position += chunk.length
              controller.enqueue(chunk)
            },
          }, { highWaterMark: 0 })
        },
        writeStream: async (path: string, options?: { scope?: DataScope; expectedSha256?: string }) => {
          const scope = dataScope(options?.scope)
          const target = dataUrl(scope, dataPath(path))
          const checksum = options?.expectedSha256 === undefined ? '' : requireText(options.expectedSha256, 'expectedSha256', 64)
          const uploadId = await dataCall('POST', target + '?upload=start', {},
            async response => String(((await response.json()) as { uploadId: string }).uploadId))
          const upload = '?upload=' + encodeURIComponent(uploadId)
          let sent = 0
          let waiting: Uint8Array[] = []
          let waitingBytes = 0
          let ended = false
          // A webview cannot stream one request body, so the pieces go out as they fill.
          const flush = async () => {
            if (!waitingBytes) return
            const body = new Uint8Array(waitingBytes)
            let at = 0
            for (const part of waiting) { body.set(part, at); at += part.length }
            waiting = []
            waitingBytes = 0
            await dataCall('PUT', target + upload + '&offset=' + sent, { body: body as BodyInit,
              headers: { 'Content-Type': 'application/octet-stream' } }, () => undefined)
            sent += body.length
          }
          const drop = () => {
            if (ended) return
            ended = true
            waiting = []
            void ioFetch(token, 'DELETE', target + upload).catch(() => undefined)
          }
          const untrack = this.track(instance, drop)
          const finish = () => { ended = true; instance.disposers.delete(untrack) }
          return new WritableStream<Uint8Array | ArrayBuffer>({
            write: async chunk => {
              // A copy, since the writer may reuse its buffer.
              const bytes = dataBytes(chunk).slice()
              waiting.push(bytes)
              waitingBytes += bytes.length
              try {
                if (waitingBytes >= dataChunkBytes) await flush()
              } catch (cause) {
                finish()
                throw cause
              }
            },
            close: async () => {
              try {
                await flush()
                await dataCall('POST', target + upload + (checksum && '&sha256=' + encodeURIComponent(checksum)), {}, () => undefined)
              } catch (cause) {
                drop()
                throw cause
              } finally {
                finish()
              }
            },
            abort: () => { drop(); finish() },
          })
        },
        stat: async (path: string, options?: { scope?: DataScope }) => {
          const entry = await pluginHost.DataStat(token, dataScope(options?.scope), dataPath(path))
          return entry ? entryOf(entry) : null
        },
        list: async (dir?: string, options?: { scope?: DataScope; recursive?: boolean }) =>
          ((await pluginHost.DataList(token, dataScope(options?.scope), dataPath(dir, true), options?.recursive === true)) ?? []).map(entryOf),
        mkdir: async (dir: string, options?: { scope?: DataScope }) =>
          pluginHost.DataMkdir(token, dataScope(options?.scope), dataPath(dir)),
        delete: async (path: string, options?: { scope?: DataScope; recursive?: boolean }) =>
          pluginHost.DataRemove(token, dataScope(options?.scope), dataPath(path), options?.recursive === true),
        rename: async (from: string, to: string, options?: { scope?: DataScope }) =>
          pluginHost.DataRename(token, dataScope(options?.scope), dataPath(from), dataPath(to)),
        usage: async (options?: { scope?: DataScope }) => {
          const usage = await pluginHost.DataUsage(token, dataScope(options?.scope))
          return { usedBytes: usage.usedBytes, quotaBytes: usage.quotaBytes, fileCount: usage.fileCount }
        },
      },
      net: {
        downloadToData: async (options: DownloadToDataOptions): Promise<DownloadToDataResult> => {
          if (!plugin.permissions?.includes('storage')) throw permissionError(id, 'storage', 'net.downloadToData')
          const scope = dataScope(options?.scope)
          const path = dataPath(options?.path)
          const onProgress = options.onProgress === undefined ? undefined : requireFunction(options.onProgress, 'onProgress')
          const call = outbound(options.signal)
          try {
            const wire = { ...(await wireRequest({ url: options.url, method: options.method, headers: options.headers,
              timeoutMs: options.timeoutMs, followRedirects: options.followRedirects }, call.requestId)), scope, path,
            ...(options.expectedSha256 !== undefined && { expectedSha256: requireText(options.expectedSha256, 'expectedSha256', 64) }) }
            const response = await ioFetch(token, 'POST', ioOrigin + 'net/download',
              { body: JSON.stringify(wire), headers: { 'Content-Type': 'application/json' }, signal: call.signal })
            for await (const event of jsonLines(response)) {
              if (event.type === 'progress' && onProgress) {
                try {
                  onProgress({ received: Number(event.received) || 0, total: Number(event.total) || 0 })
                } catch (cause) {
                  this.note(id, 'Download progress: ' + message(cause))
                }
              } else if (event.type === 'done') {
                return { path: String(event.path ?? path), scope, size: Number(event.size) || 0, sha256: String(event.sha256 ?? ''),
                  status: Number(event.status) || 0, url: String(event.url ?? options.url) }
              } else if (event.type === 'error') {
                if (event.code === 'aborted') throw new DOMException('The request was aborted.', 'AbortError')
                throw new PluginNetError(String(event.message ?? 'The download failed.'), String(event.code ?? 'network'), 0)
              }
            }
            if (call.signal.aborted) throw new DOMException('The request was aborted.', 'AbortError')
            throw new PluginNetError('The download was interrupted.', 'network', 0)
          } finally {
            call.done()
          }
        },
        request: async (options: NetRequestOptions): Promise<NetResponse> => {
          const call = outbound(options?.signal)
          try {
            const wire = await wireRequest(options, call.requestId)
            wire.responseType = options.responseType === 'bytes' ? 'bytes' : 'text'
            const answer = await netRequest(token, wire, call.signal)
            const response: NetResponse = { status: answer.status, statusText: answer.statusText,
              ok: answer.status >= 200 && answer.status < 300, url: answer.url, headers: { ...answer.headers },
              text: answer.bodyText ?? '' }
            if (options.responseType === 'bytes') response.bytes = base64ToBytes(answer.bodyBase64 ?? '')
            if (options.responseType === 'json' && response.text.trim()) {
              try { response.json = JSON.parse(response.text) } catch { throw new Error('The response is not valid JSON.') }
            }
            return response
          } finally {
            call.done()
          }
        },
        stream: async (options: NetStreamOptions): Promise<NetStreamHandle> => {
          const call = outbound(options?.signal)
          try {
            const opened = await netStream(token, await wireRequest(options, call.requestId), call.signal)
            const chunks = async function* () {
              try { yield* opened.chunks } finally { call.done() }
            }
            let taken = false
            const iterate = () => {
              if (taken) throw new Error('A stream can be read once.')
              taken = true
              return chunks()
            }
            return { status: opened.status, ok: opened.status >= 200 && opened.status < 300, url: opened.url,
              headers: opened.headers, abort: () => call.abort(), [Symbol.asyncIterator]: () => iterate(),
              events: () => parseServerSentEvents(iterate()) }
          } catch (cause) {
            call.done()
            throw cause
          }
        },
        connectWebSocket: async (options: { url: string; protocols?: string[]; headers?: Record<string, string>; signal?: AbortSignal }):
          Promise<PluginWebSocket> => {
          const call = outbound(options?.signal)
          let socketId = ''
          let closed = false
          const onMessage = new Set<(data: string | Uint8Array) => void>()
          const onClose = new Set<(event: { code: number; reason: string; error?: string }) => void>()
          // Frames that arrive before the plugin listens are kept, up to a point.
          let early: (string | Uint8Array)[] = []
          const safely = (run: () => void) => {
            try { run() } catch (cause) { this.note(id, 'WebSocket listener: ' + message(cause)) }
          }
          const finish = (event: { code: number; reason: string; error?: string }) => {
            if (closed) return
            closed = true
            call.done()
            for (const listener of [...onClose]) safely(() => listener(event))
            onMessage.clear()
            onClose.clear()
          }
          call.onAbort(() => {
            if (socketId) netSocketClose(token, socketId, 1000, '')
            finish({ code: 1000, reason: '' })
          })
          let opened: Awaited<ReturnType<typeof netSocketOpen>>
          try {
            opened = await netSocketOpen(token, { url: requireText(options?.url, 'A WebSocket URL', 8192),
              protocols: Array.isArray(options.protocols) ? options.protocols.map(String) : undefined,
              headers: plainHeaders(options.headers) }, call.signal)
          } catch (cause) {
            call.done()
            throw cause
          }
          socketId = opened.id
          void (async () => {
            try {
              for await (const event of opened.events) {
                if (event.type === 'message') {
                  const data = event.binary ? base64ToBytes(event.base64 ?? '') : event.text ?? ''
                  if (onMessage.size) for (const listener of [...onMessage]) safely(() => listener(data))
                  else if (early.length < 256) early.push(data)
                } else if (event.type === 'close') {
                  finish({ code: event.code ?? 1005, reason: event.reason ?? '' })
                } else if (event.type === 'error') {
                  finish({ code: 1006, reason: '', error: event.message || 'The WebSocket connection was lost.' })
                }
              }
              finish({ code: 1006, reason: '' })
            } catch (cause) {
              finish({ code: 1006, reason: '', error: call.signal.aborted ? undefined : message(cause) })
            }
          })()
          return {
            protocol: opened.protocol,
            send: async (data: string | Uint8Array | ArrayBuffer) => {
              if (closed) throw new Error('The WebSocket is closed.')
              if (typeof data === 'string') return netSocketSend(token, { id: socketId, text: data })
              const bytes = data instanceof ArrayBuffer ? new Uint8Array(data) : data
              if (!(bytes instanceof Uint8Array)) throw new TypeError('A WebSocket frame is a string, Uint8Array or ArrayBuffer.')
              return netSocketSend(token, { id: socketId, binary: true, base64: bytesToBase64(bytes) })
            },
            close: (code?: number, reason?: string) => {
              if (!closed) netSocketClose(token, socketId, code, reason)
            },
            onMessage: (listener: (data: string | Uint8Array) => void) => {
              onMessage.add(requireFunction(listener, 'onMessage'))
              const waiting = early
              early = []
              for (const data of waiting) safely(() => listener(data))
              return () => { onMessage.delete(listener) }
            },
            onClose: (listener: (event: { code: number; reason: string; error?: string }) => void) => {
              onClose.add(requireFunction(listener, 'onClose'))
              return () => { onClose.delete(listener) }
            },
          }
        },
      },
      secrets: {
        get: async (name: string) => {
          const value = await pluginHost.GetSecret(token, secretKey(name))
          this.knowSecret(id, value)
          return value ?? null
        },
        set: async (name: string, value: string) => {
          if (typeof value !== 'string') throw new TypeError('A secret is a string.')
          // Known before it is stored, so not even a failed write can show it.
          this.knowSecret(id, value)
          await pluginHost.SetSecret(token, secretKey(name), value)
        },
        delete: async (name: string) => pluginHost.DeleteSecret(token, secretKey(name)),
        has: async (name: string) => pluginHost.HasSecret(token, secretKey(name)),
        keys: async () => [...((await pluginHost.ListSecretKeys(token)) ?? [])],
      },
      oauth: {
        authorize: async (options: OAuthOptions): Promise<OAuthResult> => {
          const extra = plainHeaders(options?.extraParams)
          const result = await pluginHost.OAuthAuthorize(token, {
            authUrl: requireText(options?.authUrl, 'authUrl', 2048), clientId: requireText(options.clientId, 'clientId', 512),
            ...(options.tokenUrl && { tokenUrl: String(options.tokenUrl) }),
            ...(Array.isArray(options.scopes) && { scopes: options.scopes.map(String) }),
            ...(options.redirect && { redirect: String(options.redirect) }),
            ...(extra && { extraParams: extra }),
          })
          // Codes and tokens are secrets from here on.
          this.knowSecret(id, result.code)
          this.knowSecret(id, result.codeVerifier)
          for (const value of Object.values(result.token ?? {})) this.knowSecret(id, value)
          return { state: result.state, redirectUri: result.redirectUri,
            ...(result.code && { code: result.code, codeVerifier: result.codeVerifier }),
            ...(result.token && { token: { ...result.token } as Record<string, unknown> }) }
        },
      },
      workspace: {
        listDocuments: async () => studio.documents.map(pluginDocument),
        getDocument: async (documentId: string) => {
          const doc = await pluginHost.GetDocument(token, documentId)
          if (!doc) throw new Error('Document not found: ' + documentId)
          return pluginDocument(doc)
        },
        createDocument: async (input: { title: string; body?: string; folderId?: string | null; kind?: string }) => {
          const projectId = requireProject()
          const folderId = typeof input?.folderId === 'string' && input.folderId ? input.folderId : null
          const title = requireText(input?.title, 'A document title', 300)
          let body = typeof input.body === 'string' ? input.body : ''
          // A document of a plugin's kind starts from that kind's defaults.
          const kind = this.documentKindFor(input.kind)
          const defaults = kindFrontmatter(kind?.spec.frontmatterDefaults)
          if (kind?.spec.defaultTemplate && !body) {
            try {
              body = kindTemplateBody((await pluginHost.ListTemplates(token, projectId)) ?? [], kind.pluginId, kind.spec.defaultTemplate)
            } catch { /* The document starts empty. */ }
            live()
          }
          const created = await pluginHost.CreateDocument(token, { ...record(), projectId, folderId, title, body,
            position: position(folderId), kind: (input.kind || DocumentKind.DocumentNote) as DocumentKind,
            customTypeId: null, styleId: null,
            ...(defaults.direction && { direction: defaults.direction as Document['direction'] }) })
          // Go keeps a plugin to its own meta namespace, so another plugin's kind gets its template only.
          if (kind?.pluginId === id && Object.keys(defaults.meta).length) {
            await pluginHost.SetDocumentMeta(token, created.id, defaults.meta)
          }
          return pluginDocument(created)
        },
        updateDocument: async (documentId: string, patch: { title?: string; body?: string }) => {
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
          const found = await pluginHost.GetDocument(token, documentId)
          live()
          return pluginDocument(await pluginHost.UpdateDocument(token, { ...found, ...changes }, found.version))
        },
        deleteDocument: async (documentId: string) => {
          if (editor.draft?.document.id === documentId && (editor.locked || editor.inlinePaused)) {
            throw new Error('The open document cannot be deleted right now.')
          }
          const found = await current(documentId)
          if (editor.draft?.document.id === documentId) await editor.open(null)
          await pluginHost.DeleteDocument(token, documentId, found.version)
        },
        duplicateDocument: async (documentId: string) => {
          await current(documentId)
          return pluginDocument(await pluginHost.DuplicateDocument(token, documentId))
        },
        moveDocument: async (documentId: string, folderId: string | null) => {
          const found = await current(documentId)
          return pluginDocument(await pluginHost.MoveDocument(token, { id: documentId, version: found.version,
            projectId: found.projectId, folderId: folderId || null, position: position(folderId || null) }))
        },
        listFolders: async () => {
          const projectId = studio.projectId
          const folders = projectId ? await pluginHost.ListFolders(token, projectId) : []
          return (folders ?? []).map(folderOf)
        },
        createFolder: async (name: string) => folderOf(await pluginHost.CreateFolder(token, { ...record(), projectId: requireProject(),
          parentId: null, name: requireText(name, 'A folder name', 120),
          position: Math.max(-1, ...studio.folders.map(item => item.position)) + 1 })),
        renameFolder: async (folderId: string, name: string) => {
          const found = await pluginHost.GetFolder(token, folderId)
          live()
          return folderOf(await pluginHost.UpdateFolder(token, { ...found, name: requireText(name, 'A folder name', 120) }, found.version))
        },
        searchDocuments: async (query: string, options?: SearchDocumentsOptions) =>
          (await pluginHost.SearchDocuments(token, String(query ?? ''), { folderId: options?.folderId || null,
            kinds: kindList(options?.kind), meta: metaFilter(options?.meta), limit: options?.limit ?? 50 })) ?? [],
        listRevisions: async (documentId: string) => (await pluginHost.ListRevisions(token, documentId)) ?? [],
        createRevision: async (documentId: string, label: string) => {
          const found = await current(documentId)
          return pluginHost.CreateSnapshot(token, { id: documentId, version: found.version,
            label: requireText(label, 'A revision label', 120), source: RevisionSource.RevisionUser })
        },
        listMedia: async () => ((await pluginHost.ListMedia(token)) ?? []) as unknown as { path: string }[],
        importMedia: async (filename: string, data: Uint8Array | ArrayBuffer | Blob) => {
          const blob = exportBlob(data)
          if (blob.size > maxMediaBytes) throw new Error('The file exceeds 16 MiB.')
          const name = requireText(filename, 'A file name', 200)
          if (hooks.hasAction('media:beforeImport')) await hooks.doAction('media:beforeImport', { filename: name, size: blob.size })
          const encoded = await blobBase64(blob)
          live()
          const path = await pluginHost.ImportMediaBytes(token, name, encoded)
          void hooks.doAction('media:afterImport', { filename: name, path })
          return path
        },
        mediaUrl: (path: string) => mediaURL(String(path)),
        deleteMedia: async (path: string, options?: { force?: boolean }) => {
          const target = String(path)
          // A plugin's own call never forces: Go refuses media that a document still uses.
          if (options?.force !== true) return pluginHost.DeleteMedia(token, target)
          const anchor = pluginDeleteAnchor(id)
          const uses = ((await pluginHost.ListMedia(token)) ?? []).find(item => item.path === target)?.documentIds?.length ?? 0
          live()
          if (!uses) return pluginHost.DeleteMedia(token, target)
          // "force" is a request, not a right. Only the user can delete media in use.
          if (!await confirmDelete(target, uses, anchor)) throw new Error('The file is still used and was kept.')
          live()
          return workspace.DeleteMedia(target, true)
        },
        listTemplates: async () => (await pluginHost.ListTemplates(token, studio.projectId)) ?? [],
        applyTemplate: async (templateId: string, options?: { folderId?: string | null; title?: string }) => {
          const folderId = options?.folderId || null
          return pluginDocument(await pluginHost.ApplyTemplate(token, { templateId, projectId: requireProject(), folderId,
            title: options?.title ?? null, position: position(folderId) }))
        },
        listDocumentKinds: async () => {
          const declared = ((await pluginHost.ListDocumentKinds(token)) ?? []) as DocumentKindDefinition[]
          const registered = this.documentKinds.map(entry => entry.spec)
          return [...declared.filter(kind => !registered.some(other => other.id === kind.id)), ...registered]
        },
        registerDocumentKind: (kind: DocumentKindDefinition) => {
          const kindId = typeof kind?.id === 'string' && /^[a-z][a-z0-9_-]{0,47}$/.test(kind.id) ? kind.id : ''
          if (!kindId) throw new TypeError('A document kind id must be a lowercase slug.')
          if (this.documentKinds.some(item => item.spec.id === kindId)) throw new Error('The document kind ' + kindId + ' already exists.')
          return add(() => this.documentKinds, next => { this.documentKinds = next }, {
            key: key('kind', kindId), pluginId: id, spec: { ...kind, id: kindId, label: requireText(kind.label, 'A document kind label', 80) } })
        },
      },
      // The read-only vault index. Go answers from memory, for the open vault only.
      index: {
        query: (filter?: IndexFilter) => queryIndex(filter),
        getDocument: async (documentId: string) => (await queryIndex(undefined, [String(documentId)]))[0] ?? null,
        listFolders: async () => {
          const projectId = studio.projectId
          return ((projectId ? await pluginHost.ListFolders(token, projectId) : []) ?? []).map(folderOf)
        },
        listMedia: async () => ((await pluginHost.ListMedia(token)) ?? []) as unknown as { path: string }[],
      },
      links: {
        getOutgoing: async (documentId: string) => (await pluginHost.GetLinks(token, 'outgoing', String(documentId))).outgoing ?? [],
        getBacklinks: async (documentId: string) => (await pluginHost.GetLinks(token, 'backlinks', String(documentId))).backlinks ?? [],
        getUnresolved: async () => ((await pluginHost.GetLinks(token, 'unresolved', '')).unresolved ?? [])
          .map(item => ({ ...item, sourceIds: item.sourceIds ?? [] })),
        getGraph: async () => {
          const graph = (await pluginHost.GetLinks(token, 'graph', '')).graph
          return { nodes: graph?.nodes ?? [], edges: graph?.edges ?? [] }
        },
      },
      tags: {
        list: async () => (await pluginHost.GetTags(token)) ?? [],
        documentsByTag: (tag: string) => queryIndex({ tag: requireText(tag, 'A tag', 200) }),
      },
      tasks: {
        list: async (filter?: { documentId?: string; folderId?: string | null; completed?: boolean }) =>
          ((await pluginHost.GetTasks(token, {
            documentId: filter?.documentId ? String(filter.documentId) : '',
            folderId: filter?.folderId || null, root: filter?.folderId === null,
            completed: typeof filter?.completed === 'boolean' ? filter.completed : null,
          })) ?? []).map(task => ({ ...task, folderId: task.folderId || null })) as VaultTask[],
      },
      // Tracked background work. Cleanup disposes the scheduler, so no timer
      // or job outlives the plugin.
      jobs: {
        every: (intervalMs: number, fn: (ctx: JobContext) => void | Promise<void>, options?: { id?: string; immediate?: boolean }) =>
          scheduler.every(intervalMs, fn, options),
        once: (at: number | Date, fn: (ctx: JobContext) => void | Promise<void>, options?: { id?: string }) =>
          scheduler.once(at, fn, options),
        run: async <T>(task: (ctx: JobRunContext) => T | Promise<T>, options?: { label?: string; signal?: AbortSignal; maxDurationMs?: number }) =>
          scheduler.run(task, options),
      },
      search: {
        registerProvider: (provider: SearchProvider) => {
          const providerId = requireText(provider?.id, 'A search provider id', 80)
          if (typeof provider.query !== 'function') throw new TypeError('A search provider needs a query function.')
          return add(() => this.searchProviders, next => { this.searchProviders = next }, {
            key: key('search', providerId), pluginId: id, id: providerId,
            label: requireText(provider.label, 'A search provider label', 60),
            icon: typeof provider.icon === 'string' ? provider.icon : '', query: provider.query.bind(provider) })
        },
      },
    }
    const guarded = {
      plugin: { id, name: plugin.name, version: plugin.version, permissions: [...(plugin.permissions ?? [])] },
      ...this.guard(plugin, instance, api as unknown as Record<string, Record<string, unknown>>),
    } as unknown as EdzetPluginAPI
    this.apis.set(id, guarded)
    this.track(instance, () => { if (this.apis.get(id) === guarded) this.apis.delete(id) })
    return guarded
  }
}

export const plugins = new PluginRuntime()
