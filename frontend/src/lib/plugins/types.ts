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
/** Edzet's own modes: Docs, Slides, Sheets and Canvas. */
export type StudioMode = 'documents' | 'presentations' | 'spreadsheets' | 'canvases' | 'designs'

/** What a `when` predicate receives to decide whether something shows. */
export interface VisibilityContext {
  document: PluginDocument | null
  kind: string
  selection: EditorSelection | null
  /** Docs, Slides or Sheets: the mode of the open item, or the mode in view when nothing is open. */
  mode: StudioMode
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

export type BlockDirection = 'rtl' | 'ltr' | 'auto'

/** What a live block receives beside its source and its container. */
export interface BlockProcessorContext {
  /** The open document, or "" where the block is not in one (a chat reply, a preview). */
  documentId: string
  /** Where the fenced block sits in the document body. Both are 0 outside a document. */
  blockStart: number
  blockEnd: number
  direction: BlockDirection
  /** Aborts when the block is unmounted, its source changes or the plugin stops. */
  signal: AbortSignal
  /**
   * Replaces the source inside the fence. It does nothing while editing is
   * paused (an AI run holds the document, a conflict is open), outside a
   * document, or without the "editor:write" permission.
   */
  updateSource(nextSource: string): void
}

/**
 * Draws a fenced code block of one language as live DOM, such as a chart or
 * a diagram, in the editor and wherever Markdown is shown.
 */
export interface BlockProcessor {
  /**
   * Fills the container. May return a cleanup function, or a promise of one.
   * Edzet calls it when the block goes away, its source changes or the plugin stops.
   */
  render(source: string, container: HTMLElement, context: BlockProcessorContext): void | Dispose | Promise<void | Dispose>
  /**
   * HTML for exported files (HTML and PDF), where nothing is live. It is
   * sanitized. Without it the block exports as an ordinary code block.
   */
  renderStatic?(source: string, context: { documentId: string; direction: BlockDirection }): string
}

/** Where a suggester works: the text before the caret in the block being typed. */
export interface SuggesterContext {
  documentId: string
  /** The caret, in document offsets. */
  offset: number
  /** The text of the block being typed, up to the caret. */
  before: string
  /** Where that block starts, in document offsets. */
  blockStart: number
}

/** The text a suggester acts on, in document offsets. */
export interface SuggesterMatch { start: number; end: number; query: string }

export interface SuggestionItem {
  id?: string
  label: string
  detail?: string
  /** A Lucide icon name. */
  icon?: string
  /** Typed in place of the trigger and query. Defaults to the label. */
  insertText?: string
}

export interface SuggesterSelectContext extends SuggesterContext {
  match: SuggesterMatch
  /** Replaces the trigger and the query typed after it. */
  replace(text: string): boolean
}

/**
 * A list of suggestions that opens under the caret while the writer types,
 * such as documents after `[[`, people after `@` or emoji after `:`. It never
 * opens while an input method is composing or while editing is paused.
 */
export interface Suggester {
  id: string
  /**
   * What opens the list: a string such as `[[` or `@`, with the text typed
   * after it as the query, or a RegExp matched against the text before the
   * caret (anchor it with $; its first group, or the whole match, is the query).
   */
  trigger: string | RegExp
  /** Narrows or changes the match. Return null to stay closed. */
  onTrigger?(context: SuggesterContext & { match: SuggesterMatch }): SuggesterMatch | null | undefined
  getSuggestions(query: string, context: SuggesterContext): SuggestionItem[] | Promise<SuggestionItem[]>
  /** Runs when an item is picked. Without it, the item's text replaces the trigger and query. */
  onSelect?(item: SuggestionItem, context: SuggesterSelectContext): unknown
}

export interface HoverContext {
  documentId: string
  /** The document offset under the pointer, as near as the rendered text allows. */
  offset: number
  /** The word under the pointer, or "". */
  word: string
  /** The address of the link under the pointer, if any. */
  linkTarget?: string
  coords: { x: number; y: number }
}

/** An interactive action button shown at the bottom of a hover card. */
export interface HoverCardAction {
  label: string
  kind?: 'primary' | 'secondary'
  run: () => void | Promise<void>
}

/** What a hover shows. HTML is sanitized. Give html, or a title and text. */
export interface HoverCard { title?: string; text?: string; html?: string; actions?: HoverCardAction[] }

/** Shows a card when the pointer rests on rendered text for a moment. */
export interface HoverProvider {
  id: string
  provideHover(context: HoverContext): HoverCard | null | undefined | Promise<HoverCard | null | undefined>
}

export interface GutterMarker {
  /** A document offset inside the block the marker belongs to. */
  offset: number
  /** A Lucide icon name. */
  icon?: string
  /** Up to four characters, shown when there is no icon. */
  text?: string
  title?: string
  onClick?(): unknown
}

/** Small marks in the page margin, one row per block. They never print or export. */
export interface GutterProvider {
  id: string
  provideMarkers(context: { documentId: string; blocks: EditorBlock[] }): GutterMarker[]
}

/** A stretch of blocks that folds under the block `start` is in. Offsets are document offsets. */
export interface FoldRange { start: number; end: number; label?: string }

/** Lets the writer fold stretches of the page, such as a heading's section. Folding hides text on screen only. */
export interface FoldProvider {
  id: string
  provideFoldRanges(context: { documentId: string; blocks: EditorBlock[] }): FoldRange[]
}

export interface InlineWidgetContext {
  documentId: string
  /** Where the block holding the widget sits in the document body. */
  blockStart: number
  blockEnd: number
  /** Aborts when the block is edited or unmounted, or the plugin stops. */
  signal: AbortSignal
}

/**
 * Replaces matching text in rendered blocks with a live inline element, such
 * as a badge or inline math. The Markdown itself is not changed, and the
 * block being typed always shows its plain text.
 */
export interface InlineWidget {
  id: string
  /** Matched against the rendered text of a block, outside code. */
  match: RegExp
  /** Fills the inline container. May return a cleanup function. */
  render(match: { text: string; groups: string[] }, container: HTMLElement, context: InlineWidgetContext): void | Dispose
}

export interface KeymapContext {
  documentId: string
  selection: EditorSelection | null
  block: EditorBlock | null
}

/**
 * A key handler for the block being typed. It is not called while an input
 * method is composing, while editing is paused, or for Edzet's own chords
 * (Mod+\, Mod+S, Mod+K, Mod+P). Return true to take the key.
 */
export interface Keymap {
  id: string
  /** Higher runs first. */
  priority?: number
  handleKeydown(event: KeyboardEvent, context: KeymapContext): boolean
}

/** A standalone vault file format declared in edzet-plugin.json. */
export interface FileFormatSpec {
  id: string
  label: string
  /** One to eight suffixes, normalized by Edzet, including the leading dot. */
  extensions: string[]
  /** Defaults to the first extension. */
  defaultExtension?: string
  /** Defaults to UTF-8 text. */
  binary?: boolean
  icon?: string
  description?: string
}

export interface PluginFileSaveResult {
  revision: string
  size: number
  modTime: string
}

/** Scoped to this mount. Reads return copies of the loaded revision. Writes
 * are atomic and reject stale revisions, even when expectedRevision is omitted.
 * A rejected write leaves the previous revision and the draft intact. */
export interface PluginFileHandle {
  /** Slash-separated, relative to the open vault. */
  readonly path: string
  readonly name: string
  readonly extension: string
  readonly formatId: string
  readonly binary: boolean
  readonly revision: string
  readBytes(): Promise<Uint8Array>
  readText(): Promise<string>
  writeBytes(bytes: Uint8Array, expectedRevision?: string): Promise<PluginFileSaveResult>
  writeText(text: string, expectedRevision?: string): Promise<PluginFileSaveResult>
}

export interface PluginFileEditorContext {
  readonly file: PluginFileHandle
  readonly signal: AbortSignal
  /** Call on every edit, including edits made during a pending save. */
  setDirty(dirty: boolean): void
  /** Runs the same save as Cmd/Ctrl+S. False keeps the editor open for recovery. */
  requestSave(): Promise<boolean>
  /** A different revision was observed on disk. The draft stays put until reload. */
  onExternalChange(cb: (revision: string) => void): Dispose
}

export interface PluginFileEditorInstance {
  /** Preferred. Edzet writes these exact bytes and can recover a copy on unload. */
  serialize?(): Promise<string | Uint8Array> | string | Uint8Array
  /** Alternative to serialize. Await a file.write* call before returning. */
  save?(): Promise<void> | void
  /** Called on explicit reload. Without it the host remounts the editor. */
  reload?(bytes: Uint8Array, revision: string): Promise<void> | void
  dispose?(): void
}

export interface PluginFileEditorRegistration {
  /** Called before creation. The default is an empty file. */
  createInitialContent?(ctx: { path: string; name: string; extension: string; formatId: string; binary: boolean }):
    Promise<string | Uint8Array> | string | Uint8Array
  /** Own the central canvas, including input and scrolling, until signal aborts. */
  mount(container: HTMLElement, ctx: PluginFileEditorContext):
    Promise<PluginFileEditorInstance | void> | PluginFileEditorInstance | void
}

export interface PluginEditorAPI {
  /** Bind one declared fileFormats id. Requires ui:chrome and workspace:read.
   * Creation and saving also require workspace:write. The first editor to claim
   * a suffix keeps it. Conflicts appear in Plugins Studio. Dispose to unregister. */
  registerFileFormatEditor(formatId: string, handler: PluginFileEditorRegistration): Dispose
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
  /** @deprecated Use registerBlockProcessor with renderStatic. */
  registerBlockRenderer(renderer: BlockRenderer): Dispose
  /** Draws fenced code blocks of one language as live DOM. Needs "ui:chrome". */
  registerBlockProcessor(language: string, processor: BlockProcessor | BlockProcessor['render']): Dispose
  /** Needs "editor:write". */
  registerSuggester(suggester: Suggester): Dispose
  /** Needs "ui:chrome". */
  registerHoverProvider(provider: HoverProvider): Dispose
  /** Needs "ui:chrome". */
  registerGutterProvider(provider: GutterProvider): Dispose
  /** Needs "ui:chrome". */
  registerFoldProvider(provider: FoldProvider): Dispose
  /** Needs "ui:chrome". */
  registerInlineWidget(widget: InlineWidget): Dispose
  /** Needs "editor:write". */
  registerKeymap(keymap: Keymap): Dispose
}

/** One element of a slide: a text box, an image, a table and so on. */
export interface PluginSlideElement {
  id: string
  type: string
  /** The layout placeholder it fills, such as `title` or `body`. */
  placeholder?: string
  /** Markdown, for text elements. */
  text?: string
}

export interface PluginSlide {
  id: string
  index: number
  layout: string
  /** Slide surface variant, such as `dark` or `accent`. */
  variant?: string
  /** Section id this slide belongs to. */
  section?: string
  /** Declarative slot values for Design System v2 layouts. */
  slots?: Record<string, unknown>
  /** The first line of the title placeholder, or of the first text box. */
  title: string
  notes: string
  hidden: boolean
  elements: PluginSlideElement[]
}

export interface SlideInput {
  /** Layout archetype id (legacy or Design System v2). Defaults to title-content. */
  layout?: string
  /** Slide surface variant, such as `dark` or `accent`. */
  variant?: string
  /** Section id this slide belongs to. */
  section?: string
  /** Declarative slot values for Design System v2 layouts. */
  slots?: Record<string, unknown>
  title?: string
  /** Markdown for the body placeholder. */
  body?: string
  notes?: string
}

export interface SlidePatch {
  layout?: string
  variant?: string
  section?: string
  slots?: Record<string, unknown>
  title?: string
  body?: string
  notes?: string
  hidden?: boolean
  /** Text for other placeholders, or for elements by id. */
  text?: Record<string, string>
}

export interface PluginDeckSection {
  id: string
  title: string
  variant?: string
}

export interface PluginDeckThemeRoles {
  surface?: string
  onSurface?: string
  surfaceAlt?: string
  primary?: string
  secondary?: string
  emphasis?: string
  muted?: string
  chart?: string[]
}

export interface PluginDeckThemeVariant {
  surface?: string
  onSurface?: string
  surfaceAlt?: string
  primary?: string
  secondary?: string
  emphasis?: string
  muted?: string
}

export interface PluginDeckThemeScriptPair {
  latin?: string
  thaana?: string
}

export interface PluginDeckThemeLineHeight {
  latin?: number
  thaana?: number
}

export interface PluginDeckThemeType {
  heading?: PluginDeckThemeScriptPair
  body?: PluginDeckThemeScriptPair
  scale?: number | Record<string, number>
  lineHeight?: PluginDeckThemeLineHeight
}

export interface PluginDeckThemeMotif {
  radius?: number
  shadow?: string
  imageFrame?: string
  card?: string
  background?: string | Record<string, unknown>
}

export interface PluginDeckTheme {
  name?: string
  source?: string
  background?: string
  text?: string
  accent?: string
  accent2?: string
  headingFont?: string
  bodyFont?: string
  colors?: Record<string, string>
  roles?: PluginDeckThemeRoles
  variants?: Record<string, PluginDeckThemeVariant>
  type?: PluginDeckThemeType
  motif?: PluginDeckThemeMotif
}

export interface PluginDeckDesign {
  design?: number
  size?: string
  theme: PluginDeckTheme
  sections?: PluginDeckSection[]
  layouts?: Record<string, Record<string, unknown>>
}

export interface PluginDeckDesignPatch {
  /** Catalog theme id to apply (such as `plugin:slide-design:atoll-slate` or `core:edzet`). */
  themeId?: string
  /** Theme fields to merge into the open deck's theme. */
  theme?: Partial<PluginDeckTheme>
  sections?: PluginDeckSection[]
  layouts?: Record<string, Record<string, unknown>>
}

export interface PluginDeckThemePack {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  background: string
  text: string
  accent: string
  accent2?: string
  colors?: Record<string, string>
  roles?: PluginDeckThemeRoles
  variants?: Record<string, PluginDeckThemeVariant>
  type?: PluginDeckThemeType
  motif?: PluginDeckThemeMotif
}

export interface PluginDeckLayoutSlot {
  name: string
  kind: string
  icon?: string
  aspect?: string
  optional?: boolean
}

export interface PluginDeckLayoutRegion {
  slot: string
  start: number
  top: number
  width: number
  height: number
  align?: string
}

export interface PluginDeckLayoutPack {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  slots: PluginDeckLayoutSlot[]
  regions: PluginDeckLayoutRegion[]
}

export interface PluginDeckStarterItem {
  icon?: string
  title: string
  body?: string
}

export interface PluginDeckStarterSlide {
  layout: string
  variant?: string
  title?: string
  subtitle?: string
  stat?: string
  body?: string
  items?: PluginDeckStarterItem[]
  notes?: string
}

export interface PluginDeckStarterPack {
  id: string
  source: string
  sourceLabel: string
  name: string
  description?: string
  theme?: string
  size?: string
  slides: PluginDeckStarterSlide[]
}

export interface PluginDeckDesignCatalog {
  themes: PluginDeckThemePack[]
  layouts: PluginDeckLayoutPack[]
  starters: PluginDeckStarterPack[]
  warnings?: string[]
}

/** Optional `decks` manifest section declaring JSON-only slide design packs. */
export interface PluginDeckPacksManifest {
  themes?: string[]
  layouts?: string[]
  starters?: string[]
}

export interface PluginSheet {
  index: number
  name: string
  /** The size of the used area. */
  rows: number
  cols: number
  /** Whether the sheet runs right to left. */
  rtl: boolean
}

export interface WorkbookSummary { active: number; sheets: PluginSheet[] }

export interface SheetSelection {
  sheet: number
  /** For example "A1:C4", or "B2" for one cell. */
  range: string
  /** The cell the cursor is on, such as "B2". */
  active: string
}

/**
 * The open presentation. Reading needs "editor:read" and changing needs
 * "editor:write". Changes go through the deck's own undo history and
 * autosave, and are refused while an AI run or a conflict holds the deck.
 * The slide:change hook fires when another slide is shown.
 */
export interface PluginSlidesAPI {
  /** Null when no presentation is open. */
  getActiveSlide(): PluginSlide | null
  getSlides(): PluginSlide[]
  /** Adds a slide after the one in view, or at `position`. Returns it, or null when the deck cannot be edited. */
  insertSlide(slide?: SlideInput, position?: number): PluginSlide | null
  /** Changes a slide, by its index or id. */
  updateSlide(slide: number | string, patch: SlidePatch): boolean
  /** Reads the open presentation's theme, sections, layouts and design version, or null when none is open. Needs "editor:read". */
  getDesign(): Promise<PluginDeckDesign | null>
  /** Applies a catalog theme id, theme merge patch, sections or custom layouts to the open presentation. Needs "editor:write". */
  setDesign(patch: PluginDeckDesignPatch): Promise<void>
  /** Lists the merged read-only catalog of core, plugin, user and vault deck themes, layouts and starters. */
  listDesigns(search?: string): Promise<PluginDeckDesignCatalog>
}

/**
 * The open spreadsheet. Reading needs "editor:read" and changing needs
 * "editor:write". Changes are one undo step and are refused while an AI run
 * or a conflict holds the workbook. The sheet:change hook fires when another
 * sheet is shown, and selection:change when the selected cells change.
 */
export interface PluginSheetsAPI {
  /** Null when no spreadsheet is open. */
  getWorkbookSummary(): WorkbookSummary | null
  getActiveSheet(): PluginSheet | null
  getSelectionRange(): SheetSelection | null
  /** The cells of a range such as "A1:C10", as shown or as typed ("raw", with formulas). At most 20000 cells. */
  readRange(range: string, options?: { sheet?: number | string; values?: 'display' | 'raw' }): string[][]
  /** Writes rows of values from a top-left cell such as "B2". A string starting with = is a formula. */
  setCellValues(start: string, rows: (string | number | boolean | null)[][], options?: { sheet?: number | string }): boolean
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
  /** The modes the button shows in. Defaults to all of Docs, Slides and Sheets. */
  modes?: StudioMode[]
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
  /**
   * A Lucide icon name for the panel's button on the right sidebar rail.
   * Defaults to the plugin's manifest icon.
   */
  icon?: string
  /**
   * Whether the panel shows the first time it is registered. Defaults to true.
   * A right-side panel shares the one right sidebar with Chat: it always has a
   * button on the rail, and registering never takes the sidebar from Chat.
   */
  defaultVisible?: boolean
  /** Fills the panel. May return a cleanup function, or a promise of one. */
  render(container: HTMLElement): void | (() => void) | Promise<void | (() => void)>
}

export type IndicatorTone = 'default' | 'accent' | 'danger'

export interface PanelUpdate {
  title?: string
  tooltip?: string
  icon?: string
  /** Optional short live indicator text appended to tooltip/aria-label (e.g. "Recording 04:57"). */
  badgeText?: string
  /** Visual tone for the panel's rail/toolbar icon. */
  tone?: IndicatorTone
  /** Subtle pulse animation on the icon (respects prefers-reduced-motion). */
  active?: boolean
}

export interface PanelHandle {
  show(): void
  hide(): void
  toggle(): void
  update(patch: PanelUpdate): void
  dispose(): void
}

export interface DocumentViewDefinition {
  id: string
  /** At most three words. */
  label: string
  icon?: string
  /** `replace` takes the canvas; `split` sits beside it. Defaults to replace. */
  mode?: 'replace' | 'split'
  /** The modes the view is offered in, for the item open there. Defaults to Docs only. */
  modes?: StudioMode[]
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

/** A part of Edzet's own status strip that a plugin's status item can stand in for. */
export type CoreStatusSlot = 'document-stats'

export type CreditReport = Pick<AIProviderQuota, 'balance' | 'permissionsUnavailable' | 'unavailable'>

export interface CreditBalanceDefinition {
  id: string
  label: string
  /** Called on registration and when the writer refreshes Usage. */
  read(): CreditReport | Promise<CreditReport>
}

export interface StatusItemDefinition {
  id: string
  align?: 'left' | 'right'
  /** Higher shows first. */
  priority?: number
  text: string
  tooltip?: string
  icon?: string
  /** The modes the item shows in. Defaults to Docs only. */
  modes?: StudioMode[]
  when?: When
  onClick?(): unknown
  /**
   * Stands in for a part of Edzet's own status strip while the item shows.
   * `document-stats` replaces the word and reading-time counts, so they never
   * show twice. Edzet's counts come back when the item hides or the plugin stops.
   */
  replacesCoreSlot?: CoreStatusSlot
}

export interface StatusItemHandle {
  update(patch: Partial<Pick<StatusItemDefinition, 'text' | 'tooltip' | 'icon'>>): void
  dispose(): void
}

export interface ActivityIndicatorAction {
  id: string
  /** Compact button label shown inside the top workspace pill (up to 24 chars). */
  label: string
  /** Tooltip and accessible label when different from label. */
  title?: string
  /** A Lucide icon name. */
  icon?: string
  tone?: IndicatorTone
  disabled?: boolean
  onClick(): unknown
}

export interface ActivityIndicatorDefinition {
  id: string
  /** Live status label shown in the top workspace bar (up to 60 chars, e.g. "Recording 04:57"). */
  label: string
  /** Optional tooltip (up to 160 chars). */
  tooltip?: string
  /** A Lucide icon name. */
  icon?: string
  tone?: IndicatorTone
  /** Defaults to true. Set false to register once and show only while active. */
  visible?: boolean
  /** Subtle pulse animation on the icon (respects prefers-reduced-motion). */
  active?: boolean
  /** Optional click handler on the main label/icon button. */
  onClick?(): unknown
  /** Up to 3 compact inline action buttons rendered inside the pill. */
  actions?: ActivityIndicatorAction[]
}

export type ActivityIndicatorUpdate = Partial<Omit<ActivityIndicatorDefinition, 'id'>>

export interface ActivityIndicatorHandle {
  update(patch: ActivityIndicatorUpdate): void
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

/** A model an AI provider offers. */
export interface AIProviderModel {
  /** Sent back as request.model: letters, digits and . _ : / @ + -, up to 200 characters. */
  id: string
  label: string
  description?: string
  /** The reasoning efforts the model really accepts. Omitted: no Thinking Level row. */
  efforts?: AIEffort[]
  /** Usable by the inline Image action. */
  image?: boolean
  imageOnly?: boolean
  supportsImageOutput?: boolean
  /** Both image input and image output are supported. */
  imageEdit?: boolean
  supportsImageConfig?: boolean
  /** false: the model cannot call Edzet's tools, so chat refuses it and inline runs send no tools. */
  tools?: boolean
}
export type AIEffort = 'minimal' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'

/** Whether the provider is ready. message (up to 200 characters) shows under the provider. */
export interface AIProviderStatus { configured: boolean; message?: string }
export interface AIProviderQuota {
  /** For example "API". */
  plan?: string
  windows?: { label: string; percentLeft: number; resetsAt?: string }[]
  /** Remaining amount in major currency units (ISO 4217) or a display unit such as "credits". */
  balance?: { amount: number; currency: string; unit?: never } | { amount: number; unit: string; currency?: never }
  /** The current credentials lack permission to read the balance. */
  permissionsUnavailable?: boolean
  /** Why there is no usage data, shown as "Unavailable — <reason>". */
  unavailable?: string
}

/** An Edzet tool the run may call through ctx.callTool. */
export interface AIProviderTool { name: string; description: string; inputSchema: Record<string, unknown> }
export interface AIProviderAttachment {
  name: string
  mime: string
  kind: 'image' | 'text'
  /** Base64, images only. */
  data?: string
  text?: string
}

export interface AIImageOptions {
  aspectRatio?: string
  imageSize?: '1K' | '2K' | '4K' | '8K'
  quality?: 'low' | 'medium' | 'high' | 'auto'
  background?: 'transparent' | 'opaque' | 'auto'
  /** 1 to 4, subject to model support. */
  count?: number
  seed?: number
  editMode?: 'edit' | 'inpaint' | 'relight' | 'remove_bg' | 'extract_layer' | 'style_transfer' | 'upscale' | 'decompose'
}

/** One chat, inline or image run the writer started with this provider. */
export interface AIProviderRunRequest {
  /** Opaque, for logging only. */
  runId: string
  mode: 'chat' | 'inline' | 'image'
  /** The model to use; Default is already resolved to the provider's defaultModel. */
  model: string
  /** Absent when the model has no levels. */
  effort?: AIEffort
  /** Built by Edzet: identity, folder, working directory, project id, open document, workspace rules and skills. */
  system: string
  /** The writer's turn (inline: the action prompt with its source text). */
  prompt: string
  /** Earlier messages of the chat, oldest first. */
  history: { role: 'user' | 'assistant'; text: string }[]
  attachments: AIProviderAttachment[]
  imageOptions?: AIImageOptions
  /** Exactly the tools the run may call. Read-only for inline runs. */
  tools: AIProviderTool[]
  /** True for inline runs: write tools are refused. */
  readOnly: boolean
  /** Configured max tool-calling rounds for this run (defaults to 128). */
  maxToolRounds?: number
}

/** What a run receives beside its request. */
export interface AIProviderRunContext {
  /** Aborts on Stop, silence, the plugin being turned off and app quit. */
  signal: AbortSignal
  emitText(delta: string): void
  emitThinking(delta: string): void
  /** Calls an Edzet tool. Images such as screenshots are PNG or JPEG data URLs. */
  callTool(name: string, args: Record<string, unknown>): Promise<{ ok: boolean; text: string; images?: string[] }>
  /** Keeps the silence watchdog alive during a long upstream wait. */
  heartbeat(): void
}

export interface AIProviderImageResult {
  mime: 'image/png' | 'image/jpeg' | 'image/webp'
  /** Base64. */
  data: string
  /** All variants including the first image returned in mime/data. */
  images?: Array<{ mime: 'image/png' | 'image/jpeg' | 'image/webp'; data: string }>
  text?: string
}

/**
 * An AI provider Edzet chat, inline actions and image generation can run.
 * Needs the "ai:provider" permission, and "network" to reach a remote service.
 * Up to 4 per plugin.
 */
export interface AIProviderDefinition {
  /** A lowercase letter, then lowercase letters, digits or hyphens, up to 32 characters. */
  id: string
  /** Up to 40 characters. */
  name: string
  /** Up to 200 characters. */
  description?: string
  /** A Lucide icon name. */
  icon?: string
  /** A brand mark. Scripts, foreign objects, links and style URLs are removed. */
  iconSvg?: string
  /** iconSvg follows the text colour. */
  monochrome?: boolean
  /** The id of a tab from ui.registerSettingsTab, opened by Setup. */
  settingsTab?: string
  defaultModel: string
  status(): Promise<AIProviderStatus>
  /** Up to 2000 models. */
  listModels(): Promise<AIProviderModel[]>
  quota?(): Promise<AIProviderQuota>
  /** Resolve when done; throw an Error to fail the run with its message. */
  run(request: AIProviderRunRequest, ctx: AIProviderRunContext): Promise<void>
  generateImage?(request: AIProviderRunRequest, ctx: AIProviderRunContext): Promise<AIProviderImageResult>
}

export interface VoiceProviderModel {
  /** Model identifier sent back in options.model (up to 200 chars). */
  id: string
  label: string
  description?: string
  /** Optional storage/download hint for local models (e.g. "~58 MB"). */
  sizeLabel?: string
  /** Whether a local model is already downloaded (omit for remote models). */
  installed?: boolean
  /** ISO-639-1 language codes supported, or omit if arbitrary/multilingual. */
  languages?: string[]
}

export interface VoiceProviderStatus {
  /** True when the provider can transcribe right now. */
  ready: boolean
  /** Concise status line (up to 160 chars), e.g. "Model download needed (~58 MB)" or "Add an API key". */
  message?: string
  /** True when setup (download or credentials) is needed before first dictation. */
  needsSetup?: boolean
}

export interface VoiceAudioInput {
  /** Mono 16 kHz PCM samples in [-1, 1], resampled by Edzet. */
  pcm: Float32Array
  /** Always 16000. */
  sampleRate: 16000
  /** Captured duration in milliseconds. */
  durationMs: number
  /** Lazily encodes the 16 kHz mono PCM as a 16-bit PCM RIFF/WAV buffer. */
  toWav(): Uint8Array
}

export interface VoiceTranscribeOptions {
  /** Resolved model id (user choice or provider.defaultModel). */
  model?: string
  /** ISO-639-1 language code (e.g. "en", "dv", "ar") or "auto". */
  language?: string
  /** Optional short context hint (up to 240 chars) when enabled by user. */
  prompt?: string
}

export interface VoiceTranscribeContext {
  /** Aborts on cancel, timeout, plugin disable/reload, or app close. */
  signal: AbortSignal
  /** Reports progress during decoding or upload (fraction 0..1). */
  progress?(message: string, fraction?: number): void
  /** Optional interim transcript updates during multi-chunk batch decoding. */
  emitInterim?(text: string): void
}

export interface VoiceTranscriptSegment {
  start: number
  end: number
  text: string
}

export interface VoiceTranscribeResult {
  text: string
  language?: string
  segments?: VoiceTranscriptSegment[]
}

export interface VoiceStreamContext extends VoiceTranscribeContext {
  /** Updates the live tentative preview without inserting yet. */
  emitInterim(text: string): void
  /** Commits a finalized utterance immediately during an active session. */
  emitFinal(text: string): void
}

export interface VoiceStreamSession {
  /** Called with ~160–250 ms chunks of 16 kHz mono Float32 PCM while listening. */
  pushAudio(chunk: Float32Array): void | Promise<void>
  /**
   * Called when the user stops recording; flushes remaining audio and resolves final text.
   * Return only un-emitted trailing text, or `""` when all text was already emitted via `ctx.emitFinal()`.
   */
  finish(): Promise<VoiceTranscribeResult>
  /** Called on cancel or teardown; must close sockets/workers immediately. */
  abort?(): void
}

export interface VoiceLanguageOption {
  /** "auto" or an ISO-639-1 code such as "en", "dv", "ar". */
  code: string
  label: string
}

/**
 * A speech-to-text provider for Edzet Voice Input.
 * Needs "voice:provider" (plus "network" for remote APIs/downloads, "storage" for keys/models).
 * Up to 4 providers per plugin.
 */
export interface VoiceProviderDefinition {
  /** Lowercase letters, digits or hyphens, up to 32 chars. */
  id: string
  /** Display name, up to 40 chars. */
  name: string
  /** Short description, up to 200 chars. */
  description?: string
  /** Lucide icon name (defaults to "Mic"). */
  icon?: string
  /** Static brand SVG (sanitized identically to AIProviderDefinition.iconSvg). */
  iconSvg?: string
  monochrome?: boolean
  /** Tab id from ui.registerSettingsTab, opened by Configure in the voice picker. */
  settingsTab?: string
  /** True for offline/on-device models (shown as "Offline" text tag). */
  local?: boolean
  defaultModel?: string
  defaultLanguage?: string
  languages?: VoiceLanguageOption[]
  /** Checks readiness (10s timeout). */
  status(): Promise<VoiceProviderStatus> | VoiceProviderStatus
  listModels?(): Promise<VoiceProviderModel[]> | VoiceProviderModel[]
  /**
   * Optional setup hook invoked when the user starts dictation while status().ready is false
   * or the selected model is not yet installed (e.g. confirming and downloading a local model).
   * Return true to proceed with recording.
   */
  prepare?(ctx: { signal: AbortSignal; model?: string; progress(message: string, fraction?: number): void }): Promise<boolean>
  /** Batch transcription. Providers must implement transcribe() and/or startSession(). */
  transcribe?(audio: VoiceAudioInput, options: VoiceTranscribeOptions, ctx: VoiceTranscribeContext): Promise<VoiceTranscribeResult>
  /**
   * Real-time streaming session. Preferred when implemented; otherwise `transcribe()` is used.
   * `finish().text` should return only un-emitted trailing text or `""` if all utterances were sent via `ctx.emitFinal()`.
   */
  startSession?(options: VoiceTranscribeOptions, ctx: VoiceStreamContext): Promise<VoiceStreamSession>
}

export interface VoiceState {
  active: boolean
  phase: 'idle' | 'preparing' | 'listening' | 'transcribing'
  providerKey: string | null
}

export interface PluginVoiceAPI {
  /** Registers a voice input provider. Needs "voice:provider". */
  registerProvider(provider: VoiceProviderDefinition): Dispose
  /** Read-only current dictation state. */
  getState(): VoiceState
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

export interface PluginDBOptions {
  /** Defaults to global. Vault scope needs an open vault. */
  scope?: 'global' | 'vault'
  /** Defaults to main. Use up to 32 lowercase letters, digits, underscores or hyphens. */
  name?: string
  /** Defaults to 5000, capped at 30000. */
  timeoutMs?: number
  /** Defaults to 10000, also the maximum. */
  maxRows?: number
}

export interface PluginDBStatement { sql: string; params?: unknown[] }
export interface PluginDBMigration { version: number; name?: string; sql: string | string[] }
export interface PluginDBQueryResult<T = Record<string, unknown>> { columns: string[]; rows: T[]; truncated: boolean }
export interface PluginDBExecResult { rowsAffected: number; lastInsertRowId: number }
export interface PluginDBTransactionResult { results: PluginDBExecResult[] }
export interface PluginDBMigrateResult { applied: number[]; schemaVersion: number }
export interface PluginDBInfo {
  name: string
  scope: 'global' | 'vault'
  sizeBytes: number
  tables: string[]
  schemaVersion: number
}

/** Isolated SQLite storage. Use a single statement and bind values with ? placeholders. */
export interface PluginDBAPI {
  query<T = Record<string, unknown>>(sql: string, params?: unknown[], opts?: PluginDBOptions): Promise<PluginDBQueryResult<T>>
  exec(sql: string, params?: unknown[], opts?: PluginDBOptions): Promise<PluginDBExecResult>
  transaction(statements: PluginDBStatement[], opts?: PluginDBOptions): Promise<PluginDBTransactionResult>
  /** Supply positive, increasing versions. Already applied versions are skipped. */
  migrate(migrations: PluginDBMigration[], opts?: PluginDBOptions): Promise<PluginDBMigrateResult>
  info(opts?: PluginDBOptions): Promise<PluginDBInfo>
  close(opts?: PluginDBOptions): Promise<void>
}

export type PluginScriptLanguage = 'go' | 'python' | 'r'
export interface PluginRuntimeInfo {
  ready: boolean
  installed: boolean
  builtin: boolean
  /** Installed library IDs, including user-approved PyPI and CRAN packages. */
  libraries: string[]
}
export type PluginRuntimeStatus = Record<PluginScriptLanguage, PluginRuntimeInfo>

/** Supply exactly one of code or a package-relative file. Input and args must be JSON values. */
export interface PluginScriptRequest {
  code?: string
  file?: string
  input?: unknown
  args?: unknown[]
  timeoutMs?: number
}

export interface PluginScriptResult {
  ok: boolean
  lang: PluginScriptLanguage
  value?: unknown
  matrix?: unknown[][]
  stdout?: string
  error?: string
  runtimeMs: number
}

export interface PluginRuntimeAPI {
  /** Available with any one of the three runtime permissions. */
  status(): Promise<PluginRuntimeStatus>
  runGo(req: PluginScriptRequest): Promise<PluginScriptResult>
  runPython(req: PluginScriptRequest): Promise<PluginScriptResult>
  runR(req: PluginScriptRequest): Promise<PluginScriptResult>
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
  /** The open presentation. */
  slides: PluginSlidesAPI
  /** The open spreadsheet. */
  sheets: PluginSheetsAPI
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
    /** Show a standalone credit balance in the sidebar without registering an AI provider. */
    registerCreditBalance(source: CreditBalanceDefinition): Dispose
    registerStatusItem(item: StatusItemDefinition): StatusItemHandle
    /** Adds a live activity pill to the top workspace bar beside working agents. */
    registerActivityIndicator(indicator: ActivityIndicatorDefinition): ActivityIndicatorHandle
    registerContextMenuItem(item: ContextMenuItem): Dispose
    registerSidebarBadge(badge: SidebarBadge): Dispose
    openModal(modal: ModalDefinition): { close(): void }
    confirm(options: ConfirmOptions): Promise<boolean>
    showQuickPick(items: QuickPickItem[], options?: QuickPickOptions): Promise<QuickPickItem | null>
    /**
     * Adds a stylesheet until the plugin stops. With a scope the rules apply
     * only inside it: `true` for whatever the plugin itself renders (its
     * panels, views, pages and live blocks), or a selector of your own.
     */
    injectCSS(css: string, options?: { scope?: boolean | string }): Dispose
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
    /** Adds an AI provider to the model picker. Needs the "ai:provider" permission. */
    registerProvider(provider: AIProviderDefinition): Dispose
  }
  /** Voice dictation providers and read-only dictation state. */
  voice: PluginVoiceAPI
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
  /** The plugin's own databases. Needs "database". */
  db: PluginDBAPI
  /** Each language requires runtime:go, runtime:python or runtime:r respectively. */
  runtime: PluginRuntimeAPI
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
