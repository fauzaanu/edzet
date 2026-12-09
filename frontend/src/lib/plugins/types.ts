// The API a plugin receives in activate(api). docs/PLUGINS.md documents it
// for plugin authors.
import type { HookCallback } from './hooks'
import type { PluginDocument } from './core.svelte'
import type { EditorBlock, EditorSelection } from './editorBridge'
import type { PluginPermission } from './permissions'

export { CANONICAL_PERMISSIONS, type PluginPermission } from './permissions'
export type { EditorBlock, EditorSelection, HookCallback, PluginDocument }

/** Removes whatever the call that returned it registered. */
export type Dispose = () => void
export type DockSide = 'left' | 'right'
export type SettingsScope = 'global' | 'vault'

/** What a `when` predicate receives to decide whether something shows. */
export interface VisibilityContext {
  document: PluginDocument | null
  kind: string
  selection: EditorSelection | null
}
export type When = (context: VisibilityContext) => boolean

export interface EditorStats {
  words: number
  characters: number
  charactersNoSpaces: number
  paragraphs: number
  sentences: number
  readingMinutes: number
}

export interface Decoration {
  start: number
  end: number
  className?: string
  message?: string
  severity?: 'info' | 'warning' | 'error'
  fixes?: { label: string; text: string }[]
}

export interface InputRule {
  id: string
  /** Matched against the text before the caret; anchor it with $. */
  match: RegExp
  /** Returns the replacement for the matched text, or null to leave it. */
  replace(match: RegExpMatchArray): string | null | undefined
}

export interface BlockRenderContext { document: PluginDocument | null; language: string }

export interface BlockRenderer {
  id: string
  /** The code fence language this renders, such as `mermaid`. */
  language: string
  /** Returns HTML. It is sanitized before it is shown or exported. */
  render(source: string, context: BlockRenderContext): string
}

export interface PluginEditorAPI {
  /** The body of the open document, or an empty string. */
  getContent(): string
  /** Replaces the body of the open document. Returns false if nothing is open or editing is paused. */
  setContent(text: string): boolean
  /** The selection in document offsets. start equals end for a caret. */
  getSelection(): EditorSelection | null
  getSelections(): EditorSelection[]
  getBlocks(): EditorBlock[]
  getActiveBlock(): EditorBlock | null
  getStats(text?: string): EditorStats
  replaceSelection(text: string): boolean
  /** Inserts at the caret, or appends a paragraph if the canvas has no caret. */
  insertAtCursor(text: string): boolean
  replaceRange(start: number, end: number, text: string): boolean
  getActiveDocument(): PluginDocument | null
  openDocument(id: string): Promise<boolean>
  scrollToOffset(offset: number): boolean
  scrollToHeading(heading: string): boolean
  /** Replaces one named group of marks on the open document. */
  setDecorations(group: string, decorations: Decoration[]): Dispose
  clearDecorations(group?: string): void
  registerInputRule(rule: InputRule): Dispose
  registerBlockRenderer(renderer: BlockRenderer): Dispose
}

/** Frontmatter under `meta.<plugin id>`. Defaults to the open document. */
export interface PluginDocumentAPI {
  getMeta<T = unknown>(key: string, options?: { documentId?: string }): Promise<T | undefined>
  getAllMeta(options?: { documentId?: string }): Promise<Record<string, unknown>>
  setMeta(key: string, value: unknown, options?: { documentId?: string }): Promise<Record<string, unknown>>
  deleteMeta(key: string, options?: { documentId?: string }): Promise<Record<string, unknown>>
}

export interface CommandContext {
  editor: PluginEditorAPI
  document: PluginDocument | null
  /** Inserts text where the command was typed. The user ran the command, so no permission is needed. */
  insert(text: string): boolean
}

export interface SlashCommand {
  /** The token typed after the slash: lowercase letters, digits and hyphens. */
  id: string
  name: string
  description?: string
  run(context: CommandContext): unknown
}

export interface PluginCommand {
  id: string
  name: string
  description?: string
  category?: string
  /** For example `Mod+Shift+P`. The user can change it. */
  shortcut?: string
  when?: When
  run(context: { editor: PluginEditorAPI; document: PluginDocument | null }): unknown
}

export interface PopoverItem { label: string; icon?: string; run(): unknown }

export interface MastheadButton {
  id: string
  /** At most three words. */
  label: string
  title?: string
  /** A Lucide icon name. */
  icon?: string
  when?: When
  /** Whether the button shows as pressed. */
  active?: () => boolean
  /** A dropdown of actions shown instead of running onClick. */
  popover?: PopoverItem[] | (() => PopoverItem[])
  onClick?(): unknown
}

export interface PanelDefinition {
  id: string
  title: string
  defaultSide?: DockSide
  /** Whether the panel shows the first time it is registered. Defaults to true. */
  defaultVisible?: boolean
  /** Fills the panel. May return a cleanup function, or a promise of one. */
  render(container: HTMLElement): void | (() => void) | Promise<void | (() => void)>
}

export interface PanelHandle {
  show(): void
  hide(): void
  toggle(): void
  dispose(): void
}

export interface DocumentViewDefinition {
  id: string
  /** At most three words. */
  label: string
  icon?: string
  /** `replace` takes the canvas; `split` sits beside it. Defaults to replace. */
  mode?: 'replace' | 'split'
  when?: When
  render(container: HTMLElement, document: PluginDocument): void | (() => void) | Promise<void | (() => void)>
  onUpdate?(document: PluginDocument): unknown
}

export interface DocumentViewHandle { open(): void; close(): void; dispose(): void }

/** What a workspace tab or page receives beside its container. */
export interface WorkspacePageContext {
  /** The name of the open folder, or "" when none is open. */
  vaultName: string
  /** Aborts when the page is left, or the plugin is disabled, reloaded or removed. */
  signal: AbortSignal
}

/**
 * A tab in the top bar, after Docs, Slides and Sheets. Its page fills the
 * workspace and needs no open document. Edzet's own tabs, the Files sidebar
 * and the rest of the top bar stay as they are, and the sidebar keeps listing
 * documents, presentations and spreadsheets only: keep a tab's own files in
 * api.data.
 */
export interface WorkspaceTabDefinition {
  id: string
  /** At most three words. */
  label: string
  /** The tooltip. Defaults to the label. */
  title?: string
  /** A Lucide icon name. */
  icon?: string
  /** Opens this tab at startup, but only while the user has never picked a tab. */
  openOnLoad?: boolean
  /** Fills the page. May return a cleanup function, or a promise of one. */
  render(container: HTMLElement, context: WorkspacePageContext): void | Dispose | Promise<void | Dispose>
}

export interface WorkspaceTabHandle { activate(): void; dispose(): void }

/** A full page like a workspace tab, without a tab in the top bar. Open it from a command or a button. */
export type WorkspacePageDefinition = Omit<WorkspaceTabDefinition, 'openOnLoad' | 'label'> & {
  /** Shown in the middle of the top bar while the page is open. */
  title: string
}

export interface WorkspacePageHandle { open(): void; close(): void; dispose(): void }

/** What a settings page receives: the plugin's own settings and secrets. */
export interface SettingsTabContext {
  getSettings(): Promise<Record<string, unknown>>
  setSetting(key: string, value: unknown, scope?: SettingsScope): Promise<void>
  getSecret(key: string): Promise<string | null>
  setSecret(key: string, value: string): Promise<void>
  deleteSecret(key: string): Promise<void>
  /** Aborts when the page closes, or the plugin is disabled, reloaded or removed. */
  signal: AbortSignal
}

/**
 * A settings page the plugin draws itself, shown with its settings in
 * Plugins and in Settings. Reading and saving through the context needs the
 * "storage" permission.
 */
export interface SettingsTabDefinition {
  id: string
  title: string
  /** A Lucide icon name. */
  icon?: string
  render(container: HTMLElement, context: SettingsTabContext): void | Dispose | Promise<void | Dispose>
}

export interface SelectionContext {
  editor: PluginEditorAPI
  document: PluginDocument | null
  /** Replaces the selected text. */
  replace(text: string): boolean
}

export interface SelectionAction {
  id: string
  /** At most three words. */
  label: string
  title?: string
  run(selection: EditorSelection, context: SelectionContext): unknown
}

export type ExportContent = string | Uint8Array | ArrayBuffer | Blob
export type ExportOutput = ExportContent | { content: ExportContent; filename?: string } | null | undefined | void

export interface ExportFormatDefinition {
  id: string
  /** At most three words. */
  label: string
  /** The file extension, with or without a leading dot. */
  ext: string
  /** A CSS color for the format badge. */
  color?: string
  /** Returns the file content. Return nothing to cancel the export. */
  run(document: PluginDocument): ExportOutput | Promise<ExportOutput>
}

export interface StatusItemDefinition {
  id: string
  align?: 'left' | 'right'
  /** Higher shows first. */
  priority?: number
  text: string
  tooltip?: string
  icon?: string
  when?: When
  onClick?(): unknown
}

export interface StatusItemHandle {
  update(patch: Partial<Pick<StatusItemDefinition, 'text' | 'tooltip' | 'icon'>>): void
  dispose(): void
}

export type ContextMenuTarget = 'canvas' | 'document' | 'folder' | 'more'

export interface ContextMenuContext {
  target: ContextMenuTarget
  document: PluginDocument | null
  folder: { id: string; name: string } | null
  selection: EditorSelection | null
}

export interface ContextMenuItem {
  id: string
  target: ContextMenuTarget
  label: string
  icon?: string
  when?: (context: ContextMenuContext) => boolean
  run(context: ContextMenuContext): unknown
}

export interface Badge { text?: string; icon?: string; title?: string }

export interface SidebarBadge {
  id: string
  forDocument?(document: PluginDocument): Badge | null | undefined
  forFolder?(folder: { id: string; name: string }): Badge | null | undefined
}

export interface ModalDefinition {
  title: string
  size?: 'small' | 'medium' | 'large'
  render(container: HTMLElement, close: () => void): void | (() => void)
}

export interface ConfirmOptions { title: string; message?: string; confirmLabel?: string; danger?: boolean }
export interface QuickPickItem { id: string; label: string; description?: string; icon?: string }
export interface QuickPickOptions { title?: string; placeholder?: string }

export interface AIToolDefinition {
  /** The name AI chat calls: a lowercase letter, then lowercase letters, digits or underscores. */
  name: string
  /** Tells the AI what the tool does and when to use it. Up to 500 characters. */
  description: string
  /** The JSON Schema of the arguments object. Defaults to an object with no properties. */
  inputSchema?: Record<string, unknown>
  /**
   * Runs the tool. Return a JSON value, or throw to report a failure to the AI.
   * A call that stays silent for about 15 seconds is given up on; call
   * ctx.progress while working to run longer, up to 5 minutes.
   */
  execute(args: Record<string, unknown>, ctx: AIToolContext): unknown
}

/** What a running AI tool receives beside its arguments. */
export interface AIToolContext {
  /** Keeps a long call alive and tells the AI client how far it is. fraction is 0 to 1. */
  progress(message: string, fraction?: number): void
  /** Aborts when the call is given up on or the plugin stops. */
  signal: AbortSignal
}

export interface InlineActionContext {
  text: string
  selection: EditorSelection | null
  document: PluginDocument | null
  instruction: string
  signal?: AbortSignal
}

export interface InlineActionDefinition {
  id: string
  label: string
  hint?: string
  icon?: string
  scope?: 'selection' | 'line' | 'both'
  /** Sent to the chosen AI with the text. Give this or `run`. */
  prompt?: string
  systemHint?: string
  /** Produces the result without Edzet calling an AI. */
  run?(context: InlineActionContext): string | null | undefined | Promise<string | null | undefined>
  /** Runs after the user applied a reviewed result. */
  onApply?(result: string, context: InlineActionContext): unknown
  when?: When
}

export interface ChatCommandDefinition {
  /** The token typed after the slash in chat. */
  id: string
  name: string
  description?: string
  /** Returns the message to send, or nothing to send none. */
  run(args: string, context: { document: PluginDocument | null }): string | void | null | Promise<string | void | null>
}

export interface ContextProviderDefinition {
  id: string
  label: string
  description?: string
  provide(context: { document: PluginDocument | null; query: string }): string | Promise<string>
}

export interface ChatMessageInfo { role: string; text: string }

export interface MessageActionDefinition {
  id: string
  label: string
  icon?: string
  when?: (message: ChatMessageInfo) => boolean
  run(message: ChatMessageInfo): unknown
}

export interface ImportFile { name: string; data: Uint8Array; text: string }
export interface ImportResult { title?: string; body: string; kind?: string; meta?: Record<string, unknown> }

export interface ImporterDefinition {
  id: string
  label: string
  extensions: string[]
  import(file: ImportFile): ImportResult | Promise<ImportResult>
}

export interface PublishContext {
  signal: AbortSignal
  progress(message: string, fraction?: number): void
}

export interface PublisherDefinition {
  id: string
  label: string
  icon?: string
  publish(document: PluginDocument, context: PublishContext):
    { url?: string; message?: string } | void | Promise<{ url?: string; message?: string } | void>
}

/**
 * A Document subtype. Its documents are ordinary .edzet Markdown documents:
 * they live in Docs and show as `doc` in the Files sidebar.
 */
export interface DocumentKindDefinition {
  id: string
  label: string
  icon?: string
  /**
   * The template a new document of this kind starts from: the name of one of
   * the plugin's templates/<name>.md files, or the id or name of a template.
   */
  defaultTemplate?: string
  /**
   * Saved under meta.<plugin id> of a new document of this kind. A `direction`
   * of "rtl", "ltr" or "auto" sets the document's direction instead.
   */
  frontmatterDefaults?: Record<string, unknown>
  /** The id of a document view of the same plugin, opened whenever a document of this kind opens. */
  preferredView?: string
}

/** One field of a multipart/form-data body: a text value, or a file. */
export interface NetMultipartPart {
  name: string
  value?: string
  data?: Uint8Array | ArrayBuffer | Blob
  /**
   * A file of the plugin's own data (api.data), sent straight from disk, so a
   * large backup never passes through memory. Also needs the "storage" permission.
   */
  dataPath?: string
  /** "global" by default. */
  dataScope?: DataScope
  filename?: string
  contentType?: string
}

/**
 * Where a plugin's own files live. "global" is this computer
 * (<app data>/plugins-data/<plugin id>/), for models, caches and indexes.
 * "vault" travels with the open vault (<vault>/.edzet/plugins/<plugin id>/).
 */
export type DataScope = 'vault' | 'global'

export interface DataEntry {
  /** Relative to the plugin's folder, with forward slashes. */
  path: string
  isDir: boolean
  size: number
  modifiedAt: string
}

export interface DataUsage {
  usedBytes: number
  quotaBytes: number
  /** Files and folders. */
  fileCount: number
}

/**
 * The plugin's own files, in a folder no other plugin can reach. Paths are
 * relative, such as "models/base.bin": no "..", no absolute paths, no
 * backslashes. Writes are atomic and count against the plugin's disk quota
 * (4 GiB global, 512 MiB per vault). Without a scope, "global" is used.
 * Files that are not images, video or audio belong here, never in the
 * vault's assets folder.
 */
export interface PluginDataAPI {
  readText(path: string, options?: { scope?: DataScope }): Promise<string>
  /** The whole file, or `length` bytes from `offset`. Use readStream for large files. */
  readBytes(path: string, options?: { scope?: DataScope; offset?: number; length?: number }): Promise<Uint8Array>
  writeText(path: string, content: string, options?: { scope?: DataScope }): Promise<DataEntry>
  writeBytes(path: string, data: Uint8Array | ArrayBuffer | Blob, options?: { scope?: DataScope }): Promise<DataEntry>
  /** Reads a file of any size in pieces (4 MiB by default), without holding it in memory. */
  readStream(path: string, options?: { scope?: DataScope; offset?: number; length?: number; chunkSize?: number }):
    Promise<ReadableStream<Uint8Array>>
  /**
   * Writes a file of any size in pieces. The file appears when the stream is
   * closed, and nothing is left if it is aborted or the plugin is unloaded.
   */
  writeStream(path: string, options?: { scope?: DataScope; expectedSha256?: string }): Promise<WritableStream<Uint8Array | ArrayBuffer>>
  /** Null when there is nothing at the path. */
  stat(path: string, options?: { scope?: DataScope }): Promise<DataEntry | null>
  /** The entries of a folder, or of the plugin's whole folder without `dir`. */
  list(dir?: string, options?: { scope?: DataScope; recursive?: boolean }): Promise<DataEntry[]>
  mkdir(dir: string, options?: { scope?: DataScope }): Promise<void>
  /** Deletes a file or an empty folder, or with `recursive` a folder and everything in it. */
  delete(path: string, options?: { scope?: DataScope; recursive?: boolean }): Promise<void>
  /** Moves a file or folder. It never replaces what is already there. */
  rename(from: string, to: string, options?: { scope?: DataScope }): Promise<void>
  usage(options?: { scope?: DataScope }): Promise<DataUsage>
}

export interface DownloadToDataOptions {
  url: string
  /** Where the file goes in the plugin's data, such as "models/base.bin". */
  path: string
  /** "global" by default. */
  scope?: DataScope
  /** The download fails, and leaves nothing, unless the file has this SHA-256 checksum (hex). */
  expectedSha256?: string
  /** GET by default. */
  method?: string
  headers?: Record<string, string>
  /** The whole download must finish within this many milliseconds. Without it, only a stalled download ends. */
  timeoutMs?: number
  followRedirects?: boolean
  /** `total` is 0 when the server did not announce a size. */
  onProgress?(progress: { received: number; total: number }): void
  signal?: AbortSignal
}

export interface DownloadToDataResult {
  path: string
  scope: DataScope
  size: number
  sha256: string
  status: number
  /** The final URL, after redirects. */
  url: string
}

export interface NetRequestOptions {
  url: string
  /** GET by default. */
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD' | 'OPTIONS' | (string & {})
  headers?: Record<string, string>
  /** The request body. Give at most one of body, json and multipart. */
  body?: string | Uint8Array | ArrayBuffer | Blob
  /** Sent as JSON, with Content-Type: application/json unless you set one. */
  json?: unknown
  multipart?: NetMultipartPart[]
  /** The whole request must finish within this many milliseconds. */
  timeoutMs?: number
  /** True by default. */
  followRedirects?: boolean
  /** "text" by default. "json" also parses the text; "bytes" returns a Uint8Array. */
  responseType?: 'text' | 'json' | 'bytes'
  signal?: AbortSignal
}

export interface NetResponse<T = unknown> {
  status: number
  statusText: string
  /** True for a 2xx status. */
  ok: boolean
  /** The final URL, after redirects. */
  url: string
  /** Header names are lower case. */
  headers: Record<string, string>
  /** The body as text. Empty for responseType "bytes". */
  text: string
  /** The parsed body for responseType "json". */
  json?: T
  /** The body for responseType "bytes". */
  bytes?: Uint8Array
}

export type NetStreamOptions = Omit<NetRequestOptions, 'responseType'>

/** One event of a text/event-stream response. */
export interface NetServerSentEvent { event: string; data: string; id: string }

/** A response whose body arrives in pieces: iterate it for bytes, or its events() for Server-Sent Events. */
export interface NetStreamHandle extends AsyncIterable<Uint8Array> {
  status: number
  ok: boolean
  url: string
  headers: Record<string, string>
  events(): AsyncIterable<NetServerSentEvent>
  abort(): void
}

export interface PluginWebSocket {
  /** The subprotocol the server chose, or "". */
  protocol: string
  send(data: string | Uint8Array | ArrayBuffer): Promise<void>
  close(code?: number, reason?: string): void
  /** Text frames arrive as strings, binary frames as Uint8Array. */
  onMessage(listener: (data: string | Uint8Array) => void): Dispose
  onClose(listener: (event: { code: number; reason: string; error?: string }) => void): Dispose
}

export interface PluginNetAPI {
  /** One outbound request, free of the webview's CORS rules. The response is buffered, up to 32 MiB. */
  request<T = unknown>(options: NetRequestOptions): Promise<NetResponse<T>>
  /** One outbound request whose response streams, for Server-Sent Events and large bodies. */
  stream(options: NetStreamOptions): Promise<NetStreamHandle>
  /** An outbound WebSocket that, unlike the browser's, can send request headers. */
  connectWebSocket(options: { url: string; protocols?: string[]; headers?: Record<string, string>; signal?: AbortSignal }): Promise<PluginWebSocket>
  /**
   * Downloads a file straight to the plugin's data on disk, of any size the
   * quota allows, without passing through memory. Also needs the "storage" permission.
   */
  downloadToData(options: DownloadToDataOptions): Promise<DownloadToDataResult>
}

/**
 * The plugin's own secrets, kept in the operating system's secure storage
 * (Keychain, Credential Manager, the desktop keyring). No other plugin can
 * read them, and Edzet strips their values from logs, toasts and AI tool results.
 */
export interface PluginSecretsAPI {
  get(key: string): Promise<string | null>
  /** An empty value deletes the secret. */
  set(key: string, value: string): Promise<void>
  delete(key: string): Promise<void>
  has(key: string): Promise<boolean>
  keys(): Promise<string[]>
}

export interface OAuthOptions {
  /** The provider's authorization endpoint. It must be https. */
  authUrl: string
  clientId: string
  scopes?: string[]
  /**
   * Where the provider sends the user back. "loopback" (the default) uses
   * http://127.0.0.1:<port>/oauth/callback on a port Edzet picks and closes
   * after one answer; "edzet" uses edzet://oauth/<pluginId>.
   */
  redirect?: 'loopback' | 'edzet'
  /** If set, Edzet exchanges the code here and returns the provider's token response. */
  tokenUrl?: string
  /** Extra query parameters for the authorization URL. */
  extraParams?: Record<string, string>
}

export interface OAuthResult {
  state: string
  redirectUri: string
  /** Without tokenUrl: exchange this yourself with codeVerifier and redirectUri. */
  code?: string
  codeVerifier?: string
  /** With tokenUrl: the provider's token response. */
  token?: Record<string, unknown>
}

export interface PluginOAuthAPI {
  /**
   * Opens the provider's sign-in page in the system browser (OAuth 2.0 with
   * PKCE S256) and resolves when the user comes back, within five minutes.
   */
  authorize(options: OAuthOptions): Promise<OAuthResult>
}

export interface PluginFolder { id: string; name: string; parentId: string | null }
export interface PluginMedia { path: string; [key: string]: unknown }

/** A [[target#heading|alias]] link in a document body. */
export interface WikiLink {
  target: string
  heading?: string
  alias?: string
  /** True for ![[target]]. */
  embed?: boolean
  /** 1-based line of the body. */
  line: number
  /** Offset of the opening brackets in the body, as JavaScript strings index. */
  offset: number
  /** The linked document, absent while no document has that title. */
  resolvedId?: string
}

export interface DocumentHeading { level: number; text: string; slug: string; line: number; offset: number }

/** What the vault index knows about a document. It never carries the body. */
export interface IndexedDocument {
  id: string
  folderId: string | null
  kind: string
  title: string
  direction?: string
  version: number
  createdAt: string
  updatedAt: string
  /** Every meta.<namespace> map of the document's frontmatter. */
  meta: Record<string, Record<string, unknown>>
  /** Lowercased, without the leading #. */
  tags: string[]
  links: WikiLink[]
  headings: DocumentHeading[]
  openTasks: number
  doneTasks: number
}

export interface Backlink { sourceId: string; sourceTitle: string; link: WikiLink }
export interface UnresolvedLink { target: string; sourceIds: string[]; count: number }
export interface GraphNode { id: string; title: string; kind: string; folderId: string | null }
/** count is the number of links from source to target. */
export interface GraphEdge { source: string; target: string; count: number }

/** A Markdown task list item. offset is the position of its checkbox bracket. */
export interface VaultTask {
  documentId: string
  documentTitle: string
  folderId: string | null
  line: number
  offset: number
  checked: boolean
  text: string
}

export interface IndexFilter {
  kind?: string | string[]
  /** null lists documents in no folder. */
  folderId?: string | null
  tag?: string
  /**
   * "namespace.key" to the value it must equal, for example { "kanban.status": "doing" }.
   * An array asks for any one of its values, null for the key to be absent, and a
   * list in the document matches when it contains the value.
   */
  meta?: Record<string, unknown>
  hasTask?: 'open' | 'done' | 'any'
  /** Newest first for the dates. The default is updatedAt. */
  sortBy?: 'updatedAt' | 'createdAt' | 'title'
  limit?: number
}

/**
 * The read-only index of the open vault, kept current as documents change in
 * Edzet, through AI and MCP, and on disk. Needs "workspace:read".
 */
export interface PluginIndexAPI {
  query(filter?: IndexFilter): Promise<IndexedDocument[]>
  getDocument(id: string): Promise<IndexedDocument | null>
  listFolders(): Promise<PluginFolder[]>
  /** Needs "media:read". */
  listMedia(): Promise<PluginMedia[]>
}

export interface PluginLinksAPI {
  getOutgoing(documentId: string): Promise<WikiLink[]>
  getBacklinks(documentId: string): Promise<Backlink[]>
  getUnresolved(): Promise<UnresolvedLink[]>
  getGraph(): Promise<{ nodes: GraphNode[]; edges: GraphEdge[] }>
}

export interface PluginTagsAPI {
  list(): Promise<{ tag: string; count: number }[]>
  documentsByTag(tag: string): Promise<IndexedDocument[]>
}

export interface PluginTasksAPI {
  list(filter?: { documentId?: string; folderId?: string | null; completed?: boolean }): Promise<VaultTask[]>
}

export interface SearchProviderMatch {
  /** Stable within the provider. Defaults to the match's position. */
  id?: string
  title: string
  subtitle?: string
  /** Opens this document when the match is picked, unless onSelect is given. */
  documentId?: string
  onSelect?(): void | Promise<void>
}

export interface SearchProvider {
  id: string
  /** Shown beside each of the provider's matches. */
  label: string
  icon?: string
  /** signal aborts when the query changes or the palette closes. */
  query(text: string, opts: { limit: number; signal: AbortSignal }): SearchProviderMatch[] | Promise<SearchProviderMatch[]>
}

export interface PluginSearchAPI {
  /** Adds matches to the command palette. Needs "ui:chrome". */
  registerProvider(provider: SearchProvider): Dispose
}

/** What a scheduled function receives. signal aborts when the schedule or the plugin stops. */
export interface JobContext { signal: AbortSignal }

/** What a jobs.run task receives. */
export interface JobRunContext {
  /** Aborts when the plugin stops, the caller's signal aborts or the job runs out of time. */
  signal: AbortSignal
  /** Reports how far the job is. fraction is 0 to 1; leave it out when unknown. */
  progress(message: string, fraction?: number): void
}

/**
 * Background work that Edzet tracks and stops for the plugin. Disabling,
 * reloading or uninstalling the plugin clears every schedule and aborts every
 * signal at once. Use it in place of setInterval and setTimeout.
 */
export interface PluginJobsAPI {
  /**
   * Calls fn every intervalMs. Intervals under 5000 ms are raised to 5000 ms.
   * A plugin holds at most 8 schedules, and a run that is still going makes
   * the next one skip.
   */
  every(intervalMs: number, fn: (ctx: JobContext) => void | Promise<void>, opts?: { id?: string; immediate?: boolean }): Dispose
  /** Calls fn once, after a delay in milliseconds or at a Date, up to about 24 days ahead. */
  once(at: number | Date, fn: (ctx: JobContext) => void | Promise<void>, opts?: { id?: string }): Dispose
  /**
   * Runs one long task, such as a transcription or a sync, and resolves with
   * its result. At most 3 run at a time, each for up to 30 minutes.
   */
  run<T>(task: (ctx: JobRunContext) => T | Promise<T>, opts?: { label?: string; signal?: AbortSignal; maxDurationMs?: number }): Promise<T>
}

export interface SearchDocumentsOptions {
  folderId?: string | null
  kind?: string | string[]
  /** Metadata predicates, as in IndexFilter.meta. */
  meta?: Record<string, unknown>
  limit?: number
}

export interface EdzetPluginAPI {
  plugin: { id: string; name: string; version: string; permissions: string[] }
  hooks: {
    addAction(name: string, fn: HookCallback, priority?: number): Dispose
    addFilter(name: string, fn: HookCallback, priority?: number): Dispose
    doAction(name: string, ...args: unknown[]): Promise<void>
    applyFilters<T>(name: string, value: T, ...args: unknown[]): Promise<T>
    applyFiltersSync<T>(name: string, value: T, ...args: unknown[]): T
  }
  document: PluginDocumentAPI
  editor: PluginEditorAPI
  commands: {
    registerSlashCommand(command: SlashCommand): Dispose
    registerCommand(command: PluginCommand): Dispose
  }
  ui: {
    registerMastheadButton(button: MastheadButton): Dispose
    registerPanel(panel: PanelDefinition): PanelHandle
    registerDocumentView(view: DocumentViewDefinition): DocumentViewHandle
    /** Adds a tab to the top bar, after Docs, Slides and Sheets. */
    registerWorkspaceTab(tab: WorkspaceTabDefinition): WorkspaceTabHandle
    /** Adds a full page without a tab in the top bar. */
    registerPage(page: WorkspacePageDefinition): WorkspacePageHandle
    /** Opens one of the plugin's own workspace tabs by its id. */
    activateTab(tabId: string): void
    /** Adds a settings page the plugin draws itself. */
    registerSettingsTab(tab: SettingsTabDefinition): Dispose
    registerSelectionAction(action: SelectionAction): Dispose
    registerExportFormat(format: ExportFormatDefinition): Dispose
    registerStatusItem(item: StatusItemDefinition): StatusItemHandle
    registerContextMenuItem(item: ContextMenuItem): Dispose
    registerSidebarBadge(badge: SidebarBadge): Dispose
    openModal(modal: ModalDefinition): { close(): void }
    confirm(options: ConfirmOptions): Promise<boolean>
    showQuickPick(items: QuickPickItem[], options?: QuickPickOptions): Promise<QuickPickItem | null>
    injectCSS(css: string): Dispose
    notify(message: string): void
    /** Opens an http: or https: link in the system browser. No other scheme is accepted. */
    openExternal(url: string): Promise<void>
  }
  ai: {
    /** Exposes a tool that AI chat and other MCP clients can call while the plugin is enabled. */
    registerTool(tool: AIToolDefinition): Dispose
    registerInlineAction(action: InlineActionDefinition): Dispose
    registerChatCommand(command: ChatCommandDefinition): Dispose
    registerContextProvider(provider: ContextProviderDefinition): Dispose
    registerMessageAction(action: MessageActionDefinition): Dispose
  }
  io: {
    registerImporter(importer: ImporterDefinition): Dispose
    registerPublisher(publisher: PublisherDefinition): Dispose
  }
  storage: {
    get(options?: { scope?: SettingsScope }): Promise<Record<string, unknown>>
    set(data: Record<string, unknown>, options?: { scope?: SettingsScope }): Promise<void>
    patch(patch: Record<string, unknown>, options?: { scope?: SettingsScope }): Promise<Record<string, unknown>>
    delete(key: string, options?: { scope?: SettingsScope }): Promise<void>
    reset(options?: { scope?: SettingsScope }): Promise<void>
  }
  /** Outbound web requests. Needs the "network" permission. */
  net: PluginNetAPI
  /** The plugin's own files. Needs the "storage" permission. */
  data: PluginDataAPI
  /** Needs the "storage" permission. */
  secrets: PluginSecretsAPI
  /** Needs the "network" permission. */
  oauth: PluginOAuthAPI
  /**
   * Values typed by the manifest's settingsSchema, with its defaults filled in.
   * A field of type "secret" reads as { __secretSet: true } once saved: read
   * its value with api.secrets.get(key).
   */
  settings: {
    get<T = unknown>(key: string): Promise<T | undefined>
    getAll(): Promise<Record<string, unknown>>
    set(key: string, value: unknown, options?: { scope?: SettingsScope }): Promise<void>
    onChange(listener: (values: Record<string, unknown>) => void): Dispose
  }
  workspace: {
    listDocuments(): Promise<PluginDocument[]>
    getDocument(id: string): Promise<PluginDocument>
    createDocument(input: { title: string; body?: string; folderId?: string | null; kind?: string }): Promise<PluginDocument>
    updateDocument(id: string, patch: { title?: string; body?: string }): Promise<PluginDocument>
    deleteDocument(id: string): Promise<void>
    duplicateDocument(id: string): Promise<PluginDocument>
    moveDocument(id: string, folderId: string | null): Promise<PluginDocument>
    listFolders(): Promise<PluginFolder[]>
    createFolder(name: string): Promise<PluginFolder>
    renameFolder(id: string, name: string): Promise<PluginFolder>
    /** With a kind or meta filter the query may be empty, listing what passes the filter. */
    searchDocuments(query: string, options?: SearchDocumentsOptions): Promise<unknown[]>
    listRevisions(documentId: string): Promise<unknown[]>
    createRevision(documentId: string, label: string): Promise<unknown>
    listMedia(): Promise<PluginMedia[]>
    importMedia(filename: string, data: Uint8Array | ArrayBuffer | Blob): Promise<string>
    mediaUrl(path: string): string
    deleteMedia(path: string, options?: { force?: boolean }): Promise<void>
    listTemplates(): Promise<unknown[]>
    applyTemplate(templateId: string, options?: { folderId?: string | null; title?: string }): Promise<PluginDocument>
    listDocumentKinds(): Promise<DocumentKindDefinition[]>
    registerDocumentKind(kind: DocumentKindDefinition): Dispose
  }
  index: PluginIndexAPI
  links: PluginLinksAPI
  tags: PluginTagsAPI
  tasks: PluginTasksAPI
  search: PluginSearchAPI
  jobs: PluginJobsAPI
}

/** Every permission a plugin may declare. */
export type PluginPermissions = PluginPermission[]

/** What a plugin's entry module exports, either as named exports or as its default export. */
export interface PluginModule {
  activate(api: EdzetPluginAPI): unknown
  deactivate?(): unknown
}
