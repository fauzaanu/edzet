import type { Component } from 'svelte'
import { FileText, Presentation, Sheet, VectorSquare, PenTool } from '@lucide/svelte'

import {
  CORE_MODES, isCoreMode, isPluginMode, kindInMode, modeForKind,
  type CoreWorkspaceMode, type PluginWorkspaceMode, type WorkspaceMode,
} from '../modeOpen'
import { hooks } from '../plugins/core.svelte'

export { CORE_MODES, isCoreMode, isPluginMode, kindInMode, modeForKind }
export type { CoreWorkspaceMode, PluginWorkspaceMode, WorkspaceMode }

/** One of Edzet's own modes for file routing. Each module adds one entry here and its kind in modeOpen.ts. */
export interface ModeEntry {
  id: CoreWorkspaceMode
  /** The short tab label. */
  label: string
  /** The full name, for the tooltip and the accessible name. */
  name: string
  /** The document kind this mode creates and opens; documents take every other kind. */
  kind?: string
  icon: Component<{ size?: number; strokeWidth?: number }>
}

/** Built-in editor modes for routing files and creating new items. */
export const workspaceModes: readonly ModeEntry[] = Object.freeze([
  Object.freeze({ id: 'documents', label: 'Docs', name: 'Documents', icon: FileText } as ModeEntry),
  Object.freeze({ id: 'presentations', label: 'Slides', name: 'Presentations', kind: 'presentation', icon: Presentation } as ModeEntry),
  Object.freeze({ id: 'spreadsheets', label: 'Sheets', name: 'Spreadsheets', kind: 'spreadsheet', icon: Sheet } as ModeEntry),
  Object.freeze({ id: 'canvases', label: 'Canvas', name: 'Canvas', kind: 'canvas', icon: VectorSquare } as ModeEntry),
  Object.freeze({ id: 'designs', label: 'Design', name: 'Design', kind: 'design', icon: PenTool } as ModeEntry),
])

/** A workspace tab or page a plugin registered. The plugin runtime keeps its render function. */
export interface PluginTabEntry {
  id: PluginWorkspaceMode
  pluginId: string
  /** At most three words. */
  label: string
  /** The tooltip and accessible name. */
  title: string
  /** A Lucide icon name. */
  icon: string
  /** True for a tab in the workspace menu; false for a page, which has no slot and is not restored. */
  slot: boolean
  /** Open this tab at startup when the user has never picked a mode. */
  openOnLoad: boolean
}

const storageKey = 'edzet.workspace-mode'
/** How long after launch a tab that registers may still be restored, in milliseconds. */
const restoreWindow = 20_000

function stored(): string | null {
  try { return localStorage.getItem(storageKey) } catch { return null /* Storage is optional. */ }
}

const now = () => globalThis.performance?.now?.() ?? Date.now()

/** The workspace mode store. Exported so tests can start one from a given saved mode. */
export class WorkspaceModeStore {
  current = $state<WorkspaceMode>('documents')
  /** Every plugin tab and page, in the order registered. */
  pluginTabs = $state.raw<PluginTabEntry[]>([])
  /** The core mode last shown, which a closed page or a removed tab returns to. */
  private lastCore: CoreWorkspaceMode = 'documents'
  /** The plugin tab that was open when Edzet last closed, restored if it registers soon after launch. */
  private pending: PluginWorkspaceMode | null = null
  /** Whether a mode was ever chosen, in this run or an earlier one. */
  private chosen = false
  private readonly clock: () => number
  private readonly started: number

  /** `clock` returns milliseconds; tests pass their own to step past the restore window. */
  constructor(clock: () => number = now) {
    this.clock = clock
    this.started = clock()
    const saved = stored()
    this.chosen = saved !== null
    if (isCoreMode(saved)) this.current = this.lastCore = saved
    else if (isPluginMode(saved)) this.pending = saved
  }

  /** The core mode in view, or the one under the open plugin tab. */
  get core(): CoreWorkspaceMode { return isCoreMode(this.current) ? this.current : this.lastCore }

  get entry(): ModeEntry { return workspaceModes.find(mode => mode.id === this.core) ?? workspaceModes[0] }

  /** The plugin tab or page in view, or null in Docs, Slides and Sheets. */
  get pluginTab(): PluginTabEntry | null {
    const current = this.current
    return isPluginMode(current) ? this.pluginTabs.find(tab => tab.id === current) ?? null : null
  }

  /** The plugin tabs available in the workspace menu. */
  get tabs(): PluginTabEntry[] { return this.pluginTabs.filter(tab => tab.slot) }

  private known(mode: unknown): mode is WorkspaceMode {
    return isCoreMode(mode) || this.pluginTabs.some(tab => tab.id === mode)
  }

  /** Switches mode. Anything that is not a core mode or a registered plugin tab is ignored. */
  set(mode: WorkspaceMode) {
    if (!this.known(mode)) return
    // Any choice ends the wait for a tab to restore.
    this.pending = null
    this.chosen = true
    this.show(mode, true)
  }

  private show(mode: WorkspaceMode, remember: boolean) {
    const previous = this.current
    this.current = mode
    if (isCoreMode(mode)) this.lastCore = mode
    // A page has no tab to come back to, so it is never the remembered mode.
    if (remember && (isCoreMode(mode) || this.pluginTabs.some(tab => tab.id === mode && tab.slot))) {
      try { localStorage.setItem(storageKey, mode) } catch { /* Keep the mode for this session. */ }
    }
    if (previous !== mode) void hooks.doAction('mode:change', { mode, previous })
  }

  /**
   * Adds a plugin tab or page and returns the function that removes it. The
   * tab open at the last close is restored when it registers soon after
   * launch and nothing else was picked meanwhile.
   */
  registerTab(entry: PluginTabEntry): () => void {
    if (!isPluginMode(entry.id)) throw new TypeError('A plugin tab id must start with plugin:.')
    if (this.known(entry.id)) throw new Error(entry.id + ' is already registered.')
    this.pluginTabs = [...this.pluginTabs, entry]
    const early = this.clock() - this.started < restoreWindow
    if (this.pending === entry.id && entry.slot) {
      this.pending = null
      if (early) this.show(entry.id, false)
    } else if (entry.slot && entry.openOnLoad && !this.chosen && !this.pending && early && this.current === 'documents') {
      this.show(entry.id, false)
    }
    return () => this.unregisterTab(entry.id)
  }

  /** Removes a plugin tab. If it was in view, Docs takes its place at once. */
  unregisterTab(id: string) {
    if (!this.pluginTabs.some(tab => tab.id === id)) return
    const active = this.current === id
    this.pluginTabs = this.pluginTabs.filter(tab => tab.id !== id)
    if (active) this.show('documents', true)
  }

  /** Removes every tab and page of a plugin, for when it is disabled, reloaded or removed. */
  removePlugin(pluginId: string) {
    for (const tab of this.pluginTabs.filter(item => item.pluginId === pluginId)) this.unregisterTab(tab.id)
  }

  /** Leaves a page for the core mode that was under it. */
  closePage(id: string) {
    if (this.current === id) this.show(this.lastCore, false)
  }
}

export const workspaceMode = new WorkspaceModeStore()
