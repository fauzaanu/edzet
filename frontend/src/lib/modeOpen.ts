import type { ProjectCounts } from './api/workspace'

/**
 * Which item a workspace mode opens, and how an item's kind is named. Pure, so
 * the shell, the Files sidebar and the tests share one rule.
 */
export const CORE_MODES = ['documents', 'presentations', 'spreadsheets', 'canvases', 'designs'] as const
/** Docs, Slides, Sheets and Canvas: the modes Edzet owns. Files live only in these. */
export type CoreWorkspaceMode = (typeof CORE_MODES)[number]
/** A plugin's workspace tab or page: plugin:<plugin id>:<tab or page>:<id>. */
export type PluginWorkspaceMode = `plugin:${string}:${string}`
export type WorkspaceMode = CoreWorkspaceMode | PluginWorkspaceMode

/** The bundled Browser plugin's workspace mode (`plugin:browser:tab:browser`). */
export const BROWSER_WORKSPACE_MODE: PluginWorkspaceMode = 'plugin:browser:tab:browser'

export function isCoreMode(mode: unknown): mode is CoreWorkspaceMode {
  return (CORE_MODES as readonly unknown[]).includes(mode)
}

export function isPluginMode(mode: unknown): mode is PluginWorkspaceMode {
  return typeof mode === 'string' && /^plugin:[^:]+:.+$/.test(mode)
}

/** Whether a document kind represents an Edzet Browser research workspace (`kind: browser`). */
export function isBrowserKind(kind: string | undefined): boolean {
  return kind === 'browser'
}

/** The document kind each core mode owns; Documents takes every other core kind. */
const modeKinds: Readonly<Record<string, CoreWorkspaceMode>> = {
  presentation: 'presentations',
  spreadsheet: 'spreadsheets',
  canvas: 'canvases',
  design: 'designs',
}

/**
 * The core studio mode for a document kind (Docs, Slides or Sheets).
 * For workspace routing that also maps `kind: 'browser'` to the Browser
 * plugin space, use `modeForDocumentKind`.
 */
export function modeForKind(kind: string | undefined): CoreWorkspaceMode {
  return (kind && modeKinds[kind]) || 'documents'
}

/**
 * The workspace mode a document of this kind opens in: Slides, Sheets, the
 * bundled Browser space (`plugin:browser:tab:browser`) for `kind: 'browser'`,
 * and Docs for every other document kind.
 */
export function modeForDocumentKind(
  kind: string | undefined,
  browserMode: WorkspaceMode = BROWSER_WORKSPACE_MODE,
): WorkspaceMode {
  if (isBrowserKind(kind)) return browserMode
  return modeForKind(kind)
}

/** Whether a document of this kind belongs to a workspace mode. */
export function kindInMode(kind: string | undefined, mode: WorkspaceMode) {
  return modeForDocumentKind(kind) === mode
}

export type KindBadge = 'doc' | 'ppt' | 'sheet' | 'web' | 'canvas' | 'design'

/** The micro-badge a file row shows for its kind. */
export function kindBadge(kind: string | undefined): KindBadge {
  if (kind === 'presentation') return 'ppt'
  if (kind === 'spreadsheet') return 'sheet'
  if (kind === 'design') return 'design'
  if (kind === 'canvas') return 'canvas'
  if (isBrowserKind(kind)) return 'web'
  return 'doc'
}

/** The full word behind a badge, for tooltips and screen readers. */
export function kindName(kind: string | undefined) {
  if (kind === 'presentation') return 'Presentation'
  if (kind === 'spreadsheet') return 'Spreadsheet'
  if (kind === 'design') return 'Design'
  if (kind === 'canvas') return 'Canvas'
  if (isBrowserKind(kind)) return 'Browser'
  return 'Document'
}

/** The one primary action of a mode with nothing in it yet. Plugin tabs hold no items. */
export const newItemLabels: Readonly<Record<WorkspaceMode, string>> = {
  documents: 'New document', presentations: 'New presentation', spreadsheets: 'New spreadsheet', canvases: 'New canvas', designs: 'New design',
}

type Listed = { id: string; kind?: string; updatedAt?: string }

/**
 * The item a mode opens: the one last opened in it when it still exists,
 * otherwise the most recently updated item of that mode. Null when the mode
 * has nothing, which shows the blank canvas. Nothing is ever created here.
 * Arbitrary plugin tabs open no item; the bundled Browser mode opens `kind: 'browser'` files.
 */
export function pickForMode(documents: readonly Listed[], mode: WorkspaceMode, lastId?: string | null): string | null {
  if (!isCoreMode(mode) && mode !== BROWSER_WORKSPACE_MODE) return null
  const own = documents.filter(item => kindInMode(item.kind, mode))
  if (lastId && own.some(item => item.id === lastId)) return lastId
  let newest: Listed | undefined
  let stamp = -Infinity
  for (const item of own) {
    const time = Date.parse(item.updatedAt ?? '') || 0
    if (time > stamp) { newest = item; stamp = time }
  }
  return newest?.id ?? null
}

const storageKey = 'edzet.last-opened'
const maxVaults = 40
type Store = Pick<Storage, 'getItem' | 'setItem'>
type Saved = Record<string, Partial<Record<WorkspaceMode, string>> & { last?: string }>

function load(storage: Store | undefined): Saved {
  try {
    const value: unknown = JSON.parse(storage?.getItem(storageKey) ?? 'null')
    return value && typeof value === 'object' && !Array.isArray(value) ? value as Saved : {}
  } catch {
    return {}
  }
}

const browserStorage = (): Store | undefined => {
  try { return globalThis.localStorage } catch { return undefined }
}

/** The document last opened in a mode of a vault, by the vault's folder path. */
export function lastOpened(vault: string, mode: WorkspaceMode, storage: Store | undefined = browserStorage()): string | null {
  const id = load(storage)[vault]?.[mode]
  return typeof id === 'string' && id ? id : null
}

/** Pick from this project only, even if the previous project was in another editor. */
export function projectFile(vault: string, documents: readonly Listed[], browser: boolean, storage: Store | undefined = browserStorage()) {
  const last = load(storage)[vault]?.last
  let newest: Listed | undefined
  for (const file of documents) {
    if (!browser && isBrowserKind(file.kind)) continue
    if (file.id === last) return file
    if (!newest || (Date.parse(file.updatedAt ?? '') || 0) > (Date.parse(newest.updatedAt ?? '') || 0)) newest = file
  }
  return newest
}

/** Remembers the document opened in a mode of a vault. The most recent vaults are kept. */
export function rememberOpened(vault: string, mode: WorkspaceMode, id: string, storage: Store | undefined = browserStorage()) {
  if (!vault || !id) return
  const saved = load(storage)
  const entry = { ...saved[vault], [mode]: id, last: id }
  delete saved[vault]
  saved[vault] = entry
  const keys = Object.keys(saved)
  for (const key of keys.slice(0, Math.max(0, keys.length - maxVaults))) delete saved[key]
  try { storage?.setItem(storageKey, JSON.stringify(saved)) } catch { /* Kept for this session only. */ }
}

type Summary = Partial<ProjectCounts> & { files?: number }

/** The open tree has live kinds, even while the index is refreshing. */
export function liveFileCounts(items: readonly { kind?: string }[]) {
  const result = { documents: 0, presentations: 0, spreadsheets: 0, browsers: 0, canvases: 0, designs: 0 }
  const types = { doc: 'documents', ppt: 'presentations', sheet: 'spreadsheets', web: 'browsers', canvas: 'canvases', design: 'designs' } as const
  for (const item of items) result[types[kindBadge(item.kind)]]++
  return result
}

/** A closed folder may have changed on disk since it was last indexed. */
export function projectSummary(total: number, indexed?: ProjectCounts, live?: ReturnType<typeof liveFileCounts>): Summary {
  if (live) return { ...live, chats: indexed?.chats }
  if (indexed && indexed.documents + indexed.presentations + indexed.spreadsheets + indexed.browsers + (indexed.canvases ?? 0) + (indexed.designs ?? 0) === total) return indexed
  return { files: total, chats: indexed?.chats }
}
