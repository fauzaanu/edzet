import type { Component } from 'svelte'
import { FileText, Presentation, Sheet } from '@lucide/svelte'

/**
 * The workspace modes in the masthead switcher. Each module adds one entry.
 */
export type WorkspaceMode = 'documents' | 'presentations' | 'spreadsheets'

export interface ModeEntry {
  id: WorkspaceMode
  label: string
  /** The document kind this mode creates and opens; documents take every other kind. */
  kind?: string
  icon: Component<{ size?: number; strokeWidth?: number }>
}

export const workspaceModes: ModeEntry[] = [
  { id: 'documents', label: 'Documents', icon: FileText },
  { id: 'presentations', label: 'Presentations', kind: 'presentation', icon: Presentation },
  { id: 'spreadsheets', label: 'Spreadsheets', kind: 'spreadsheet', icon: Sheet },
]

const storageKey = 'edzet.workspace-mode'

/** The mode a document of this kind opens in. */
export function modeForKind(kind: string | undefined): WorkspaceMode {
  return workspaceModes.find(mode => mode.kind && mode.kind === kind)?.id ?? 'documents'
}

/** Whether a document of this kind belongs to a mode. */
export function kindInMode(kind: string | undefined, mode: WorkspaceMode) {
  return modeForKind(kind) === mode
}

function stored(): WorkspaceMode {
  try {
    const value = localStorage.getItem(storageKey)
    if (workspaceModes.some(mode => mode.id === value)) return value as WorkspaceMode
  } catch { /* Storage is optional. */ }
  return 'documents'
}

class Mode {
  current = $state<WorkspaceMode>(stored())

  get entry() { return workspaceModes.find(mode => mode.id === this.current) ?? workspaceModes[0] }

  set(mode: WorkspaceMode) {
    if (!workspaceModes.some(item => item.id === mode)) return
    this.current = mode
    try { localStorage.setItem(storageKey, mode) } catch { /* Keep the mode for this session. */ }
  }
}

export const workspaceMode = new Mode()
