// Tabbed toolbars (Sheets, Slides): which tab the arrow keys move to and the
// last tab each toolbar showed. The chrome is always left to right.

export type ToolbarTab = { id: string; label: string; title?: string }

/** The tab a key moves to in a horizontal tab strip, or null for keys the strip ignores. */
export function tabStep(ids: readonly string[], current: string, key: string): string | null {
  if (!ids.length) return null
  const index = Math.max(0, ids.indexOf(current))
  switch (key) {
    case 'ArrowRight': return ids[(index + 1) % ids.length]
    case 'ArrowLeft': return ids[(index - 1 + ids.length) % ids.length]
    case 'Home': return ids[0]
    case 'End': return ids[ids.length - 1]
    default: return null
  }
}

const prefix = 'edzet.toolbar-tab.'

/** The tab a toolbar last showed, if it still exists; otherwise the first tab. */
export function loadTab(key: string, ids: readonly string[]): string {
  let saved: string | null = null
  try { saved = localStorage.getItem(prefix + key) } catch { saved = null }
  return saved && ids.includes(saved) ? saved : ids[0] ?? ''
}

/** Remembers the tab a toolbar shows; storage failures are ignored. */
export function saveTab(key: string, id: string): void {
  try { localStorage.setItem(prefix + key, id) } catch { /* private window or blocked storage */ }
}

/** Fade edges for a horizontally scrolling strip: which ends still hide controls. */
export function scrollEdges(scrollLeft: number, clientWidth: number, scrollWidth: number): { start: boolean; end: boolean } {
  const left = Math.abs(scrollLeft)
  return { start: left > 1, end: left + clientWidth < scrollWidth - 1 }
}
