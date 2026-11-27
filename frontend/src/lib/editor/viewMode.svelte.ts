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

export const writingView = {
  get mode() { return mode },
  set mode(value: ViewMode) {
    mode = value
    try { localStorage.setItem(storageKey, value) }
    catch { /* The view preference also works in memory. */ }
  },
}
