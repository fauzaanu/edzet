import type { Component } from 'svelte'
import { FileText, Presentation, Sheet } from '@lucide/svelte'

import { kindInMode, modeForKind, type WorkspaceMode } from '../modeOpen'
import { hooks } from '../plugins/core.svelte'

export { kindInMode, modeForKind, type WorkspaceMode }

/** The workspace modes in the masthead switcher. Each module adds one entry here and its kind in modeOpen.ts. */
export interface ModeEntry {
  id: WorkspaceMode
  /** The short tab label. */
  label: string
  /** The full name, for the tooltip and the accessible name. */
  name: string
  /** The document kind this mode creates and opens; documents take every other kind. */
  kind?: string
  icon: Component<{ size?: number; strokeWidth?: number }>
}

export const workspaceModes: ModeEntry[] = [
  { id: 'documents', label: 'Docs', name: 'Documents', icon: FileText },
  { id: 'presentations', label: 'Slides', name: 'Presentations', kind: 'presentation', icon: Presentation },
  { id: 'spreadsheets', label: 'Sheets', name: 'Spreadsheets', kind: 'spreadsheet', icon: Sheet },
]

const storageKey = 'edzet.workspace-mode'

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
    const previous = this.current
    this.current = mode
    try { localStorage.setItem(storageKey, mode) } catch { /* Keep the mode for this session. */ }
    if (previous !== mode) void hooks.doAction('mode:change', { mode, previous })
  }
}

export const workspaceMode = new Mode()
