/**
 * Which item a workspace mode opens, and how an item's kind is named. Pure, so
 * the shell, the Files sidebar and the tests share one rule.
 */
export const CORE_MODES = ['documents', 'presentations', 'spreadsheets'] as const
/** Docs, Slides and Sheets: the modes Edzet owns. Files live only in these. */
export type CoreWorkspaceMode = (typeof CORE_MODES)[number]
/** A plugin's workspace tab or page: plugin:<plugin id>:<tab or page>:<id>. It holds no files. */
export type PluginWorkspaceMode = `plugin:${string}:${string}`
export type WorkspaceMode = CoreWorkspaceMode | PluginWorkspaceMode

export function isCoreMode(mode: unknown): mode is CoreWorkspaceMode {
  return (CORE_MODES as readonly unknown[]).includes(mode)
}

export function isPluginMode(mode: unknown): mode is PluginWorkspaceMode {
  return typeof mode === 'string' && /^plugin:[^:]+:.+$/.test(mode)
}

/** The document kind each mode owns; Documents takes every other kind. */
const modeKinds: Readonly<Record<string, CoreWorkspaceMode>> = { presentation: 'presentations', spreadsheet: 'spreadsheets' }

/**
 * The mode a document of this kind opens in. Always Docs, Slides or Sheets:
 * a plugin's document kind is a Document subtype and opens in Docs.
 */
export function modeForKind(kind: string | undefined): CoreWorkspaceMode {
  return (kind && modeKinds[kind]) || 'documents'
}

/** Whether a document of this kind belongs to a mode. */
export function kindInMode(kind: string | undefined, mode: WorkspaceMode) {
  return modeForKind(kind) === mode
}

export type KindBadge = 'doc' | 'ppt' | 'sheet'

/** The micro-badge a file row shows for its kind. */
export function kindBadge(kind: string | undefined): KindBadge {
  return kind === 'presentation' ? 'ppt' : kind === 'spreadsheet' ? 'sheet' : 'doc'
}

/** The full word behind a badge, for tooltips and screen readers. */
export function kindName(kind: string | undefined) {
  return kind === 'presentation' ? 'Presentation' : kind === 'spreadsheet' ? 'Spreadsheet' : 'Document'
}

/** The one primary action of a mode with nothing in it yet. Plugin tabs hold no items. */
export const newItemLabels: Readonly<Record<WorkspaceMode, string>> = {
  documents: 'New document', presentations: 'New presentation', spreadsheets: 'New spreadsheet',
}

type Listed = { id: string; kind?: string; updatedAt?: string }

/**
 * The item a mode opens: the one last opened in it when it still exists,
 * otherwise the most recently updated item of that mode. Null when the mode
 * has nothing, which shows the blank canvas. Nothing is ever created here.
 * A plugin tab opens no item.
 */
export function pickForMode(documents: readonly Listed[], mode: WorkspaceMode, lastId?: string | null): string | null {
  if (!isCoreMode(mode)) return null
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
type Saved = Record<string, Partial<Record<WorkspaceMode, string>>>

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

/** Remembers the document opened in a mode of a vault. The most recent vaults are kept. */
export function rememberOpened(vault: string, mode: WorkspaceMode, id: string, storage: Store | undefined = browserStorage()) {
  if (!vault || !id) return
  const saved = load(storage)
  const entry = { ...saved[vault], [mode]: id }
  delete saved[vault]
  saved[vault] = entry
  const keys = Object.keys(saved)
  for (const key of keys.slice(0, Math.max(0, keys.length - maxVaults))) delete saved[key]
  try { storage?.setItem(storageKey, JSON.stringify(saved)) } catch { /* Kept for this session only. */ }
}
