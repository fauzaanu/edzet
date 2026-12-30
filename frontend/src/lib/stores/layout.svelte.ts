import { appearance } from '../appearance/index.svelte'
import { builtinDockWidthControl, builtinDockWidthId, minPanelWidth, minToolWidth, maxPanelWidth, pluginWidthControl, pluginWidthId } from '../appearance/layout'
export { minPanelWidth, minToolWidth, maxPanelWidth }

export const panelIds = ['files', 'outline', 'dictionary', 'citations'] as const
export type BuiltinPanelId = typeof panelIds[number]
/** Plugin panels dock beside the built-in ones under a `plugin:` id. */
export type PluginPanelId = `plugin:${string}`
export type PanelId = BuiltinPanelId | PluginPanelId
// Tools share a transient slot. Never restore another file's tool at launch.
export type WorkspaceTool = 'history' | 'export' | 'appearance'
export type DockSide = 'left' | 'right'
type Dock = Readonly<{ id: PanelId; side: DockSide; width: number; visible: boolean }>

export const panelLabels = { files: 'files', outline: 'outlinePanel', dictionary: 'dhivehiDictionary', citations: 'citationsPanel' } as const

const defaults: readonly Dock[] = [
  { id: 'files', side: 'left', width: 244, visible: true },
  { id: 'outline', side: 'right', width: 224, visible: false },
  { id: 'dictionary', side: 'right', width: 296, visible: false },
  { id: 'citations', side: 'right', width: 340, visible: false },
]
const key = 'edzet.workspace-layout'
const comfortableKey = 'edzet.comfortable-width'

function savedComfortable() {
  try { return localStorage.getItem(comfortableKey) === '1' } catch { return false }
}

export const isPluginPanel = (id: unknown): id is PluginPanelId => typeof id === 'string' && /^plugin:[a-z0-9_:-]{1,160}$/.test(id)

function widthId(id: PanelId | 'tools') {
  if (isPluginPanel(id)) return pluginWidthId(id)
  if (id === 'outline' || id === 'dictionary' || id === 'citations') return builtinDockWidthId(id)
  return id + '-width'
}

function clampWidth(width: number) {
  return Math.round(Math.min(maxPanelWidth, Math.max(minPanelWidth, width)))
}

function load(): { active: readonly Dock[]; parked: Map<PluginPanelId, Dock> } {
  const parked = new Map<PluginPanelId, Dock>()
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (stored?.version !== 1 || !Array.isArray(stored.active)) return { active: defaults, parked }

    const panels: Dock[] = []
    for (const item of stored.active) {
      const builtin = item?.id === 'files' || item?.id === 'outline' || item?.id === 'dictionary' || item?.id === 'citations'
      if (!builtin && !isPluginPanel(item?.id)) continue
      if ((item.side !== 'left' && item.side !== 'right') || typeof item.visible !== 'boolean' ||
          !Number.isFinite(item.width) || panels.some(panel => panel.id === item.id)) continue
      const dock: Dock = { id: item.id, side: item.side, width: clampWidth(item.width), visible: item.visible }
      // A plugin panel waits here until its plugin registers it again.
      if (builtin) panels.push(dock)
      else if (parked.size < 64) parked.set(item.id, dock)
    }
    return { active: [...panels, ...defaults.filter(panel => !panels.some(saved => saved.id === panel.id))], parked }
  } catch {
    return { active: defaults, parked }
  }
}

/** What the one right sidebar shows: Chat or a right-docked panel. */
export type RightView = 'chat' | 'design' | PanelId

class WorkspaceLayout {
  private readonly parked: Map<PluginPanelId, Dock>
  private panels = $state.raw<readonly Dock[]>([])
  private drag = $state.raw<{ id: PanelId | 'tools'; width: number }>()
  tool = $state<WorkspaceTool | null>(null)

  get toolWidth() {
    if (!this.tool) return 0
    return this.drag?.id === 'tools' ? this.drag.width : appearance.value('tools-width')
  }

  selectTool(tool: WorkspaceTool | null) {
    this.tool = this.tool === tool ? null : tool
    if (this.drag?.id === 'tools') this.drag = undefined
  }

  /** Whether the one full-height right sidebar is open. */
  rightRequested = $state(true)
  // Temporary browser layout choices never change the saved dock configuration.
  private compactRight = $state(false)
  private compactFiles = $state(false)
  private revealedRight = $state(false)
  private revealedFiles = $state(false)

  get rightOpen() {
    return this.compactRight ? this.revealedRight : this.rightRequested
  }

  set rightOpen(open: boolean) {
    if (this.compactRight) this.revealedRight = open
    else this.rightRequested = open
  }

  setCompactPanels(files: boolean, right: boolean, preserveRight = false) {
    const wasRightOpen = this.rightOpen
    this.compactFiles = files
    this.compactRight = right
    if (!files) this.revealedFiles = false
    if (!right) this.revealedRight = false
    else if (preserveRight && wasRightOpen) this.revealedRight = true
  }

  /** What the right sidebar shows. Right-docked panels replace Chat there instead of sitting beside it. */
  rightActive = $state<RightView>('chat')
  /** Full-page views fill the window by default; comfortable centres them in a narrower column. */
  comfortable = $state(savedComfortable())
  private dictionaryRail = $state(false)
  private citationsRail = $state(false)

  enableDictionaryRail() {
    this.dictionaryRail = true
  }

  setCitationsRail(enabled: boolean) {
    this.citationsRail = enabled
    if (!enabled && this.rightActive === 'citations') {
      this.rightActive = 'chat'
    }
  }

  constructor() {
    const stored = load()
    this.parked = stored.parked
    this.panels = stored.active
    for (const panel of stored.active) {
      if (panel.side === 'left' && (panel.id === 'outline' || panel.id === 'dictionary' || panel.id === 'citations')) {
        appearance.register(builtinDockWidthControl(panel.id))
      }
    }
  }

  setComfortable(value: boolean) {
    this.comfortable = value
    try { localStorage.setItem(comfortableKey, this.comfortable ? '1' : '0') } catch { /* Kept for this session. */ }
  }

  toggleComfortable() {
    this.setComfortable(!this.comfortable)
  }

  get active() {
    // Right-docked panels share the Chat sidebar. Only left docks size independently.
    const preferred = (panel: Dock) => {
      if (panel.side === 'right') return panel.width
      return this.drag?.id === panel.id ? this.drag.width : appearance.value(widthId(panel.id))
    }
    if (this.panels.every(panel => panel.width === preferred(panel))) return this.panels
    return this.panels.map(panel => ({ ...panel, width: preferred(panel) }))
  }

  persist() {
    // Pointer movement previews the width. Save it once on release.
    if (this.drag) {
      appearance.set(widthId(this.drag.id), this.drag.width)
      this.drag = undefined
    }
    try {
      localStorage.setItem(key, JSON.stringify({ version: 1, active: [...this.active, ...this.parked.values()] }))
    } catch {
      // Panel changes remain usable for this session.
    }
  }

  /** A right-docked panel shares the right sidebar with Chat. */
  isRight(id: PanelId) {
    return this.panels.some(panel => panel.id === id && panel.side === 'right')
  }

  /** Right-side panels with an icon on the rail: every plugin panel, Outline while open, Dictionary when enabled, and Citations when a document is open. */
  get railPanels() {
    return this.panels.filter(
      panel =>
        panel.side === 'right' &&
        (panel.id !== 'outline' || panel.visible) &&
        (panel.id !== 'dictionary' || this.dictionaryRail || panel.visible) &&
        (panel.id !== 'citations' || this.citationsRail || panel.visible),
    )
  }

  /** A right-side panel is visible only while it is the open right sidebar view. */
  visible(id: PanelId) {
    if (this.isRight(id)) return this.rightOpen && this.rightActive === id
    if (id === 'files' && this.compactFiles) return this.revealedFiles
    return this.panels.some(panel => panel.id === id && panel.visible)
  }

  /** Rail behaviour: an inactive view opens and switches; the active one collapses the sidebar. */
  selectRight(view: RightView) {
    if (view !== 'chat' && view !== 'design' && !this.isRight(view)) return
    if (this.rightOpen && this.rightActive === view) { this.rightOpen = false; return }
    if (view === 'outline' || view === 'dictionary' || view === 'citations') {
      this.panels = this.panels.map(panel => panel.id === view ? { ...panel, visible: true } : panel)
    }
    this.rightActive = view
    this.rightOpen = true
    if (view !== 'chat') this.persist()
  }

  /** Opens Chat in the right sidebar, or closes the sidebar while Chat already shows there. */
  toggleChat() {
    this.selectRight('chat')
  }

  /** Docks a plugin panel, restoring the side, width and visibility it had last time. */
  register(id: PluginPanelId, side: DockSide = 'right', visible = true) {
    if (this.panels.some(panel => panel.id === id)) return
    const saved = this.parked.get(id)
    this.parked.delete(id)
    const control = pluginWidthControl(id)
    const dock = saved ?? { id, side, width: control.defaultValue, visible }
    if (dock.side === 'left') appearance.register(control)
    this.panels = [...this.panels, dock]
  }

  /** Removes a plugin panel from the workspace and keeps its placement for next time. */
  unregister(id: PluginPanelId) {
    const dock = this.panels.find(panel => panel.id === id)
    if (!dock) return
    this.parked.set(id, dock)
    this.panels = this.panels.filter(panel => panel.id !== id)
    if (this.drag?.id === id) this.drag = undefined
    if (dock.side === 'left') appearance.unregister(pluginWidthId(id))
    // The sidebar falls back to Chat instead of showing an empty view.
    if (this.rightActive === id) this.rightActive = 'chat'
  }

  show(id: PanelId, visible: boolean) {
    if (this.isRight(id)) {
      if (visible) {
        if (!(this.rightOpen && this.rightActive === id)) this.selectRight(id)
        return
      }
      if (this.rightActive === id) { this.rightActive = 'chat'; this.rightOpen = false }
      // Closing Outline, Dictionary, or Citations also updates its visible flag; plugin panels stay on the rail while their plugin runs.
      if (id === 'outline' || id === 'dictionary' || id === 'citations') this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: false } : panel)
      this.persist()
      return
    }
    if (id === 'files' && this.compactFiles) {
      this.revealedFiles = visible
      return
    }
    this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible } : panel)
    this.persist()
  }

  open(id: PanelId) {
    this.show(id, true)
  }

  close(id: PanelId) {
    this.show(id, false)
  }

  toggle(id: PanelId) {
    this.show(id, !this.visible(id))
  }

  resize(id: PanelId | 'tools', width: number, persist = true) {
    if (!Number.isFinite(width) || (id !== 'tools' && !this.panels.some(panel => panel.id === id && panel.side === 'left'))) return
    const clamped = clampWidth(id === 'tools' ? Math.max(minToolWidth, width) : width)
    if (!persist) {
      const current = this.drag?.id === id ? this.drag.width : appearance.value(widthId(id))
      if (clamped === current) return
    }
    this.drag = { id, width: clamped }
    if (persist) this.persist()
  }

  dock(id: PanelId, side: DockSide, target?: PanelId, after = false) {
    const panel = this.panels.find(panel => panel.id === id)
    if (!panel || target === id) return
    const next = this.panels.filter(panel => panel.id !== id)
    const index = target ? next.findIndex(panel => panel.id === target && panel.side === side) : -1
    next.splice(index < 0 ? (side === 'left' ? 0 : next.length) : index + Number(after), 0, { ...panel, side })
    if (this.drag?.id === id) this.drag = undefined
    if (panel.side !== side && side === 'left') {
      if (isPluginPanel(id)) appearance.register(pluginWidthControl(id))
      else if (id === 'outline' || id === 'dictionary' || id === 'citations') appearance.register(builtinDockWidthControl(id))
    }
    this.panels = next
    if (panel.side !== side && side === 'right') {
      if (isPluginPanel(id)) appearance.unregister(pluginWidthId(id))
      else if (id === 'outline' || id === 'dictionary' || id === 'citations') appearance.unregister(widthId(id))
    }
    if (side === 'left' && this.rightActive === id) this.rightActive = 'chat'
    this.persist()
  }

  move(id: PanelId, side: DockSide) {
    this.dock(id, side)
  }
}

export const layout = new WorkspaceLayout()
