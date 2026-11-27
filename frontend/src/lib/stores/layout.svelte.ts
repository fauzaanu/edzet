export const panelIds = ['files', 'outline', 'context', 'usage'] as const
export type PanelId = typeof panelIds[number]
export type DockSide = 'left' | 'right'
type Dock = { id: PanelId; side: DockSide; width: number; visible: boolean }
type Layout = Dock[]
type SavedLayout = { name: string; panels: Layout }
type LayoutState = { version: 1; active: Layout; saved: SavedLayout[]; startup: string | null }

export const panelLabels = { files: 'files', outline: 'outlinePanel', context: 'notesPanel', usage: 'aiUsage' } as const
export const minPanelWidth = 200
export const maxPanelWidth = 480
export const clampWidth = (width: number) => Math.round(Math.min(maxPanelWidth, Math.max(minPanelWidth, width)))

export const presetLabels = {
  studio: 'studioLayout', focus: 'focusLayout', editorial: 'editorialLayout',
  research: 'researchLayout', left: 'leftSidebarLayout',
} as const
export type Preset = keyof typeof presetLabels

function preset(name: Preset): Layout {
  return [
    { id: 'files', side: name === 'left' ? 'left' : 'right', width: 244, visible: name !== 'focus' },
    { id: 'outline', side: 'left', width: 224, visible: name === 'editorial' },
    { id: 'context', side: 'left', width: 244, visible: name === 'research' },
    { id: 'usage', side: 'right', width: 292, visible: false },
  ]
}

function readPanels(value: unknown): Layout | undefined {
  if (!Array.isArray(value)) return
  const panels: Layout = []
  for (const item of value) {
    if (!item || !panelIds.includes(item.id) || panels.some(panel => panel.id === item.id) ||
        (item.side !== 'left' && item.side !== 'right') || typeof item.visible !== 'boolean' ||
        !Number.isFinite(item.width)) return
    panels.push({ id: item.id, side: item.side, width: clampWidth(item.width), visible: item.visible })
  }
  const missing = preset('studio').filter(panel => !panels.some(saved => saved.id === panel.id))
  if (missing.some(panel => panel.id !== 'usage')) return
  return [...panels, ...missing]
}

const key = 'fusedocs.workspace-layout'
function load(): LayoutState {
  const defaults: LayoutState = { version: 1, active: preset('studio'), saved: [], startup: null }
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? 'null')
    if (stored?.version !== 1) return defaults
    const saved: SavedLayout[] = []
    if (Array.isArray(stored.saved)) {
      for (const entry of stored.saved) {
        const name = typeof entry?.name === 'string' && entry.name.trim().slice(0, 64)
        const panels = readPanels(entry?.panels)
        if (name && panels && !saved.some(item => item.name === name)) saved.push({ name, panels })
      }
    }
    const startup = saved.find(item => item.name === stored.startup)
    return { version: 1, active: startup?.panels ?? readPanels(stored.active) ?? defaults.active,
      saved, startup: startup?.name ?? null }
  } catch {
    return defaults
  }
}

class WorkspaceLayout {
  state = $state.raw(load())
  active = $derived(this.state.active)
  saved = $derived(this.state.saved)
  startup = $derived(this.state.startup)

  private update(changes: Partial<LayoutState>, persist = true) {
    this.state = { ...this.state, ...changes }
    if (persist) this.persist()
  }

  persist() {
    try { localStorage.setItem(key, JSON.stringify(this.state)) } catch { /* Layouts remain usable for this session. */ }
  }

  show(id: PanelId, visible: boolean) {
    this.update({ active: this.active.map(panel => panel.id === id ? { ...panel, visible } : panel) })
  }

  resize(id: PanelId, width: number, persist = true) {
    this.update({ active: this.active.map(panel => panel.id === id ? { ...panel, width: clampWidth(width) } : panel) }, persist)
  }

  dock(id: PanelId, side: DockSide, target?: PanelId, after = false) {
    const panel = this.active.find(panel => panel.id === id)
    if (!panel || target === id) return
    const next = this.active.filter(panel => panel.id !== id)
    const index = target ? next.findIndex(panel => panel.id === target && panel.side === side) : -1
    next.splice(index < 0 ? (side === 'left' ? 0 : next.length) : index + Number(after), 0, { ...panel, side })
    this.update({ active: next })
  }

  applyPreset(name: Preset) {
    this.update({ active: preset(name) })
  }

  applySaved(name: string) {
    const layout = this.saved.find(layout => layout.name === name)
    if (layout) this.update({ active: layout.panels })
  }

  save(name: string) {
    const label = name.trim().slice(0, 64)
    if (!label || this.saved.some(item => item.name === label)) return false
    this.update({ saved: [...this.saved, { name: label, panels: this.active }] })
    return true
  }

  setDefault(name: string) {
    if (this.saved.some(item => item.name === name)) this.update({ startup: this.startup === name ? null : name })
  }

  remove(name: string) {
    this.update({ saved: this.saved.filter(layout => layout.name !== name),
      startup: this.startup === name ? null : this.startup })
  }

  reset() {
    if (this.startup) this.applySaved(this.startup)
    else this.applyPreset('studio')
  }
}

export const layout = new WorkspaceLayout()
