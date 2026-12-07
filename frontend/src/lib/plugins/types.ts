// The API a plugin receives in activate(api). docs/PLUGINS.md documents it
// for plugin authors.
import type { HookCallback } from './hooks'
import type { PluginDocument } from './core.svelte'
import type { EditorSelection } from './editorBridge'

export type { EditorSelection, HookCallback, PluginDocument }

/** Removes whatever the call that returned it registered. */
export type Dispose = () => void
export type DockSide = 'left' | 'right'

export interface PluginEditorAPI {
  /** The body of the open document, or an empty string. */
  getContent(): string
  /** Replaces the body of the open document. Returns false if nothing is open or editing is paused. */
  setContent(text: string): boolean
  /** The selection in document offsets. start equals end for a caret. */
  getSelection(): EditorSelection | null
  replaceSelection(text: string): boolean
  /** Inserts at the caret, or appends a paragraph if the canvas has no caret. */
  insertAtCursor(text: string): boolean
  getActiveDocument(): PluginDocument | null
  openDocument(id: string): Promise<boolean>
}

export interface CommandContext {
  editor: PluginEditorAPI
  document: PluginDocument | null
  /** Inserts text where the command was typed. */
  insert(text: string): boolean
}

export interface SlashCommand {
  /** The token typed after the slash: lowercase letters, digits and hyphens. */
  id: string
  name: string
  description?: string
  run(context: CommandContext): unknown
}

export interface MastheadButton {
  id: string
  /** At most three words. */
  label: string
  title?: string
  onClick(): unknown
}

export interface PanelDefinition {
  id: string
  title: string
  defaultSide?: DockSide
  /** Whether the panel shows the first time it is registered. Defaults to true. */
  defaultVisible?: boolean
  /** Fills the panel. May return a cleanup function. */
  render(container: HTMLElement): void | (() => void)
}

export interface PanelHandle {
  show(): void
  hide(): void
  toggle(): void
  dispose(): void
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

export interface FusedocsPluginAPI {
  plugin: { id: string; name: string; version: string }
  hooks: {
    addAction(name: string, fn: HookCallback, priority?: number): Dispose
    addFilter(name: string, fn: HookCallback, priority?: number): Dispose
    doAction(name: string, ...args: unknown[]): Promise<void>
    applyFilters<T>(name: string, value: T, ...args: unknown[]): Promise<T>
  }
  editor: PluginEditorAPI
  commands: {
    registerSlashCommand(command: SlashCommand): Dispose
  }
  ui: {
    registerMastheadButton(button: MastheadButton): Dispose
    registerPanel(panel: PanelDefinition): PanelHandle
    registerSelectionAction(action: SelectionAction): Dispose
    registerExportFormat(format: ExportFormatDefinition): Dispose
    injectCSS(css: string): Dispose
    notify(message: string): void
  }
  ai: {
    /** Exposes a tool that AI chat and other MCP clients can call while the plugin is enabled. */
    registerTool(tool: AIToolDefinition): Dispose
  }
  storage: {
    get(): Promise<Record<string, unknown>>
    set(data: Record<string, unknown>): Promise<void>
  }
  workspace: {
    listDocuments(): Promise<PluginDocument[]>
    getDocument(id: string): Promise<PluginDocument>
    createDocument(input: { title: string; body?: string; folderId?: string | null }): Promise<PluginDocument>
    updateDocument(id: string, patch: { title?: string; body?: string }): Promise<PluginDocument>
    listFolders(): Promise<{ id: string; name: string; parentId: string | null }[]>
  }
}

/** What a plugin's entry module exports, either as named exports or as its default export. */
export interface PluginModule {
  activate(api: FusedocsPluginAPI): unknown
  deactivate?(): unknown
}
