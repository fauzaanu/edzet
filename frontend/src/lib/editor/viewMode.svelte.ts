type ViewMode = 'edit' | 'preview' | 'split'

const storageKey = 'dives:writing-view'

function savedMode(): ViewMode {
  try {
    const mode = localStorage.getItem(storageKey)
    if (mode === 'preview' || mode === 'split') return mode
  } catch { /* The view preference also works in memory. */ }
  return 'edit'
}

let mode = $state<ViewMode>(savedMode())
const directionKey = 'dives:writing-direction'

function savedDirection(): 'ltr' | 'rtl' {
  try {
    if (localStorage.getItem(directionKey) === 'ltr') return 'ltr'
  } catch { /* The preference also works in memory. */ }
  return 'rtl'
}

let direction = $state(savedDirection())

export const writingView = {
  get direction() { return direction },
  toggleDirection() {
    direction = direction === 'rtl' ? 'ltr' : 'rtl'
    try { localStorage.setItem(directionKey, direction) }
    catch { /* The preference also works in memory. */ }
  },
  get mode() { return mode },
  set mode(value: ViewMode) {
    mode = value
    try { localStorage.setItem(storageKey, value) }
    catch { /* The view preference also works in memory. */ }
  },
}
