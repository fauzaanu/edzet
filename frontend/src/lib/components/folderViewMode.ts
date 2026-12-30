export type FolderViewMode = 'edzet' | 'assets' | 'all'

export const FOLDER_VIEW_MODES: readonly FolderViewMode[] = ['edzet', 'assets', 'all']
export const FOLDER_VIEW_MODES_KEY = 'edzet.folder.viewModes.v1'

export function isFolderViewMode(value: unknown): value is FolderViewMode {
  return value === 'edzet' || value === 'assets' || value === 'all'
}

export function loadFolderViewModes(storage?: Pick<Storage, 'getItem'>): Record<string, FolderViewMode> {
  try {
    const store = storage ?? (typeof localStorage !== 'undefined' ? localStorage : undefined)
    const raw = store?.getItem(FOLDER_VIEW_MODES_KEY)
    if (!raw) return {}
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
    const valid: Record<string, FolderViewMode> = {}
    for (const [folderPath, mode] of Object.entries(parsed as Record<string, unknown>)) {
      if (folderPath && isFolderViewMode(mode)) valid[folderPath] = mode
    }
    return valid
  } catch {
    return {}
  }
}

export function saveFolderViewModes(
  modes: Readonly<Record<string, FolderViewMode>>,
  storage?: Pick<Storage, 'setItem'>,
): void {
  try {
    const store = storage ?? (typeof localStorage !== 'undefined' ? localStorage : undefined)
    const clean: Record<string, FolderViewMode> = {}
    for (const [folderPath, mode] of Object.entries(modes)) {
      if (folderPath && isFolderViewMode(mode)) clean[folderPath] = mode
    }
    store?.setItem(FOLDER_VIEW_MODES_KEY, JSON.stringify(clean))
  } catch {
    /* Storage may be unavailable. */
  }
}

export function getFolderViewMode(
  modes: Readonly<Record<string, FolderViewMode>>,
  folderPath: string,
): FolderViewMode {
  if (!folderPath) return 'edzet'
  const saved = modes[folderPath]
  return isFolderViewMode(saved) ? saved : 'edzet'
}

export function setFolderViewMode(
  modes: Readonly<Record<string, FolderViewMode>>,
  folderPath: string,
  mode: FolderViewMode,
): Record<string, FolderViewMode> {
  if (!folderPath || !isFolderViewMode(mode)) return { ...modes }
  return { ...modes, [folderPath]: mode }
}

export function nextFolderViewMode(current: FolderViewMode, delta: 1 | -1): FolderViewMode {
  const index = FOLDER_VIEW_MODES.indexOf(current)
  const safeIndex = index < 0 ? 0 : index
  return FOLDER_VIEW_MODES[(safeIndex + delta + FOLDER_VIEW_MODES.length) % FOLDER_VIEW_MODES.length]
}

export function formatAssetSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B'
  if (bytes < 1024) return Math.round(bytes) + ' B'
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  const formatted = value >= 100 ? Math.round(value).toString() : value.toFixed(1).replace(/\.0$/, '')
  return `${formatted} ${units[unit]}`
}

export function assetExtBadge(ext: string, name = ''): string {
  let clean = (ext || '').trim().replace(/^\.+/, '')
  if (!clean && name) {
    const dot = name.lastIndexOf('.')
    if (dot > 0 && dot < name.length - 1) clean = name.slice(dot + 1).trim()
  }
  if (!clean) return 'FILE'
  const upper = clean.toUpperCase()
  if (upper === 'JPEG') return 'JPG'
  return upper.length > 5 ? upper.slice(0, 5) : upper
}

export function filterAssets<T extends { name: string; path: string; ext?: string }>(
  items: readonly T[],
  query: string,
): T[] {
  const needle = query.trim().toLocaleLowerCase()
  if (!needle) return [...items]
  return items.filter(item =>
    item.name.toLocaleLowerCase().includes(needle)
    || item.path.toLocaleLowerCase().includes(needle)
    || (item.ext ?? '').toLocaleLowerCase().includes(needle),
  )
}

export function externalFolderEntries<T extends { path: string; name: string; dir: string; openable: boolean }>(
  entries: readonly T[],
  knownPaths: ReadonlySet<string>,
  query = '',
): T[] {
  const needle = query.trim().toLocaleLowerCase()
  const result: T[] = []
  for (const entry of entries) {
    if (entry.openable) continue
    if (knownPaths.has(entry.path.toLocaleLowerCase())) continue
    if (needle && !entry.name.toLocaleLowerCase().includes(needle) && !entry.path.toLocaleLowerCase().includes(needle)) {
      continue
    }
    result.push(entry)
  }
  return result
}
