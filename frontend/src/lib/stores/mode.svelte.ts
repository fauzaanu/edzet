// The studio mode chosen in the masthead. More modes (Presentations) join the
// same type; each owns the document kinds it opens.
import { editor } from './editor.svelte'

export type StudioMode = 'documents' | 'presentations' | 'spreadsheets'

const storageKey = 'edzet.studio-mode'

/** The mode a document kind belongs to. */
export function modeForKind(kind: string | undefined): StudioMode {
  if (kind === 'spreadsheet') return 'spreadsheets'
  if (kind === 'presentation') return 'presentations'
  return 'documents'
}

function stored(): StudioMode {
  try {
    const value = localStorage.getItem(storageKey)
    if (value === 'spreadsheets' || value === 'documents' || value === 'presentations') return value
  } catch { /* Start in documents. */ }
  return 'documents'
}

class Mode {
  current = $state<StudioMode>(stored())

  set(value: StudioMode) {
    if (this.current === value) return
    this.current = value
    try { localStorage.setItem(storageKey, value) } catch { /* Session only. */ }
  }

  /** Follows the kind of the document that opened. */
  follow(kind: string | undefined) {
    this.set(modeForKind(kind))
  }

  /**
   * Switches mode from the masthead. A document of another kind closes
   * (after saving), so the mode's home shows. Returns false when it stays.
   */
  async choose(value: StudioMode, close: () => Promise<void>) {
    const open = editor.draft?.document.kind as string | undefined
    this.set(value)
    if (editor.draft && modeForKind(open) !== value) await close()
  }
}

export const mode = new Mode()
