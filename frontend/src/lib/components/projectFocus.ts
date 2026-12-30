const key = 'edzet.project-focus'
const week = 7 * 86400000

type Project = { last: number; pinned: boolean; files: string[] }
export type Focus = Record<string, Project>

export function loadFocus(): Focus {
  try {
    const rows = JSON.parse(localStorage.getItem(key) ?? '{}')
    return Object.fromEntries(Object.entries(rows).filter(([, value]) => {
      const row = value as Project
      return row && Number.isFinite(row.last) && typeof row.pinned === 'boolean' &&
        Array.isArray(row.files) && row.files.every(id => typeof id === 'string')
    })) as Focus
  } catch { return {} }
}

export function saveFocus(focus: Focus) {
  try { localStorage.setItem(key, JSON.stringify(focus)) } catch { /* Session only. */ }
}

export function projects<T extends { path: string; active: boolean }>(cards: T[], focus: Focus, now: number) {
  const active: T[] = [], settled: T[] = []
  const last = (card: T) => focus[card.path]?.last ?? 0
  const pinned = (card: T) => !!focus[card.path]?.pinned
  for (const card of cards) {
    if (card.active || pinned(card) || (last(card) && now - last(card) < week)) active.push(card)
    else settled.push(card)
  }
  // Keep the open project above pins and preserve insertion order within each group.
  active.sort((a, b) => Number(b.active) - Number(a.active) || Number(pinned(b)) - Number(pinned(a)))
  settled.sort((a, b) => last(b) - last(a))
  return { active, settled }
}

export function elapsed(now: number, start: number) {
  const minutes = Math.floor((now - start) / 60000)
  if (!Number.isFinite(minutes)) return ''
  if (minutes < 1) return 'now'
  if (minutes < 60) return minutes + 'm'
  if (minutes < 1440) return Math.floor(minutes / 60) + 'h'
  return Math.floor(minutes / 1440) + 'd'
}

// Folder membership is metadata. Preserve workspace order within each group.
export function projectFiles<T extends { id: string }>(files: T[], pins: ReadonlySet<string>, running: ReadonlyMap<string, unknown>) {
  const pinned: T[] = [], working: T[] = [], remaining: T[] = []
  for (const file of files) {
    if (pins.has(file.id)) pinned.push(file)
    else if (running.has(file.id)) working.push(file)
    else remaining.push(file)
  }
  return { pinned, working, remaining }
}

// Vault folders are one level deep. Imports and plugin files can have a
// directory on disk before it has a corresponding workspace folder record.
export function projectBranches<F extends { id: string; name: string }, D extends { folderId: string | null },
  P extends { path: string; name: string }, I extends { folder: string }, E extends { dir: string }>(
  folders: F[], documents: D[], plugins: P[], imports: I[], external: E[],
) {
  const branch = (name: string, folder?: F) => ({
    name, folder, documents: [] as D[], plugins: [] as P[], imports: [] as I[], external: [] as E[],
  })
  const root = branch('')
  const byName = new Map(folders.map(folder => [folder.name, branch(folder.name, folder)]))
  const byId = new Map(folders.map(folder => [folder.id, byName.get(folder.name)!]))
  function directory(name: string) {
    if (!name) return root
    if (!byName.has(name)) byName.set(name, branch(name))
    return byName.get(name)!
  }
  for (const item of documents) (byId.get(item.folderId ?? '') ?? root).documents.push(item)
  for (const item of plugins) directory(item.path.slice(0, -item.name.length).replace(/\/$/, '')).plugins.push(item)
  for (const item of imports) directory(item.folder).imports.push(item)
  for (const item of external) directory(item.dir).external.push(item)
  return { root, folders: [...byName.values()] }
}

export function savedAge(now: number, timestamp: string) {
  const start = Date.parse(timestamp)
  if (!Number.isFinite(start) || start > now) return ''
  const seconds = Math.floor((now - start) / 1000)
  if (seconds < 60) return seconds ? seconds + 's' : 'now'
  return elapsed(now, start)
}

// Never synthesize a remote lookup from a page URL or expose signed URLs.
export function tabIcons(tabs: readonly { documentId?: string; projectId?: string; faviconUrl?: string }[], project: string, file: string) {
  const icons: string[] = []
  for (const tab of tabs) {
    if (tab.projectId !== project || tab.documentId !== file) continue
    const icon = tab.faviconUrl?.trim()
    if (!icon || icon.length > 131072) continue
    if (/^data:image\/(png|webp|gif|jpeg|x-icon);base64,[a-z0-9+/=]+$/i.test(icon)) icons.push(icon)
    else {
      try {
        const url = new URL(icon)
        if (url.protocol === 'https:' && !url.username && !url.password && !url.search && !url.hash) icons.push(url.href)
      } catch { /* Ignore malformed tab metadata. */ }
    }
    if (icons.length === 3) break
  }
  return icons
}

const folderTones = [
  ['#c6b6ff', '#46318c'], ['#a4e3d8', '#165c58'], ['#b2d7ff', '#285381'],
  ['#ffcba8', '#803f20'], ['#f6bedb', '#80305c'], ['#c7e7ac', '#345b24'],
] as const

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' })

export function projectBadge(path: string, name: string) {
  let hash = 2166136261
  for (const char of path) hash = Math.imul(hash ^ char.codePointAt(0)!, 16777619) >>> 0
  const [tone, label] = folderTones[hash % folderTones.length]
  // Keep vowel marks attached to Thaana letters and avoid splitting emoji.
  const words: string[] = name.match(/[\p{L}\p{N}][\p{L}\p{M}\p{N}]*/gu) ?? []
  const first = (word: string) => graphemes.segment(word).containing(0)?.segment ?? ''
  const initials = words.length > 1 ? first(words[0]) + first(words[1])
    : first(words[0] ?? name.trim())
  return { tone, label, initials: initials.toUpperCase() }
}

export function projectAge(now: number, last: number | undefined) {
  if (!last) return ''
  const age = elapsed(now, last)
  if (!age) return ''
  if (age === 'now') return 'Just now'
  const midnight = new Date(now)
  midnight.setHours(0, 0, 0, 0)
  if (last < +midnight && last >= midnight.setDate(midnight.getDate() - 1)) return 'Yesterday'
  return age + ' ago'
}
