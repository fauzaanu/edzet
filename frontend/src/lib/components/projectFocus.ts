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
  // The workspace lists projects in the order they were added. A stable sort
  // lifts pins without moving a project every time it is opened.
  active.sort((a, b) => Number(pinned(b)) - Number(pinned(a)))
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
