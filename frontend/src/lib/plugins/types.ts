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
  /** Runs the tool. Return a JSON value, or throw to report a failure to the AI. */
  execute(args: Record<string, unknown>): unknown
}

export interface InlineActionContext {
  text: string
  selection: EditorSelection | null
  document: PluginDocument | null
  instruction: string
  register: string
  signal?: AbortSignal
}

export interface InlineActionDefinition {
  id: string
  label: string
  hint?: string
  icon?: string
  scope?: 'selection' | 'line' | 'both'
  supportsRegister?: boolean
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

export interface DocumentKindDefinition {
  id: string
  label: string
  icon?: string
  defaultTemplate?: string
  frontmatterDefaults?: Record<string, unknown>
  preferredView?: string
}

export interface PluginFolder { id: string; name: string; parentId: string | null }
export interface PluginMedia { path: string; [key: string]: unknown }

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
  /** Values typed by the manifest's settingsSchema, with its defaults filled in. */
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
    searchDocuments(query: string, options?: { folderId?: string | null; limit?: number }): Promise<unknown[]>
    listRevisions(documentId: string): Promise<unknown[]>
    createRevision(documentId: string, label: string): Promise<unknown>
    listMedia(): Promise<PluginMedia[]>
    importMedia(filename: string, data: Uint8Array | ArrayBuffer | Blob): Promise<string>
    mediaUrl(path: string): string
    deleteMedia(path: string, options?: { force?: boolean }): Promise<void>
    listStyles(): Promise<unknown[]>
    listTemplates(): Promise<unknown[]>
    applyTemplate(templateId: string, options?: { folderId?: string | null; title?: string }): Promise<PluginDocument>
    listDocumentKinds(): Promise<DocumentKindDefinition[]>
    registerDocumentKind(kind: DocumentKindDefinition): Dispose
  }
}

/** Every permission a plugin may declare. */
export type PluginPermissions = PluginPermission[]

/** What a plugin's entry module exports, either as named exports or as its default export. */
export interface PluginModule {
  activate(api: EdzetPluginAPI): unknown
  deactivate?(): unknown
}
