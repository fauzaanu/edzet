export const panelIds = ['files', 'outline'] as const
export type PanelId = typeof panelIds[number]
export type DockSide = 'left' | 'right'
type Dock = Readonly<{ id: PanelId; side: DockSide; width: number; visible: boolean }>

export const panelLabels = { files: 'files', outline: 'outlinePanel' } as const
export const minPanelWidth = 200
export const maxPanelWidth = 480

const defaults: readonly Dock[] = [
  { id: 'files', side: 'right', width: 244, visible: true },
  { id: 'outline', side: 'left', width: 224, visible: false },
]
const key = 'fusedocs.workspace-layout'

function clampWidth(width: number) {
  return Math.round(Math.min(maxPanelWidth, Math.max(minPanelWidth, width)))
}

function load(): readonly Dock[] {
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (stored?.version !== 1 || !Array.isArray(stored.active)) return defaults

    const panels: Dock[] = []
    for (const item of stored.active) {
      if (item?.id !== 'files' && item?.id !== 'outline') continue
      if ((item.side !== 'left' && item.side !== 'right') || typeof item.visible !== 'boolean' ||
          !Number.isFinite(item.width) || panels.some(panel => panel.id === item.id)) continue
      panels.push({ id: item.id, side: item.side, width: clampWidth(item.width), visible: item.visible })
    }
    return [...panels, ...defaults.filter(panel => !panels.some(saved => saved.id === panel.id))]
  } catch {
    return defaults
  }
}

class WorkspaceLayout {
  private panels = $state.raw(load())

  get active() {
    return this.panels
  }

  persist() {
    try {
      localStorage.setItem(key, JSON.stringify({ version: 1, active: this.panels }))
    } catch {
      // Panel changes remain usable for this session.
    }
  }

  show(id: PanelId, visible: boolean) {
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
    this.show(id, !this.panels.some(panel => panel.id === id && panel.visible))
  }

  resize(id: PanelId, width: number, persist = true) {
    if (!Number.isFinite(width)) return
    this.panels = this.panels.map(panel => panel.id === id ? { ...panel, width: clampWidth(width) } : panel)
    if (persist) this.persist()
  }

  dock(id: PanelId, side: DockSide, target?: PanelId, after = false) {
    const panel = this.panels.find(panel => panel.id === id)
    if (!panel || target === id) return
    const next = this.panels.filter(panel => panel.id !== id)
    const index = target ? next.findIndex(panel => panel.id === target && panel.side === side) : -1
    next.splice(index < 0 ? (side === 'left' ? 0 : next.length) : index + Number(after), 0, { ...panel, side })
    this.panels = next
    this.persist()
  }

  move(id: PanelId, side: DockSide) {
    this.dock(id, side)
  }
}

export const layout = new WorkspaceLayout()
