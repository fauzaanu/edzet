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
export type LeftSlotId = PanelId | 'tools'
export type CenterSplitOrientation = 'horizontal' | 'vertical'
export type StackPosition = 'top' | 'bottom'
export type Dock = Readonly<{ id: PanelId; side: DockSide; width: number; visible: boolean }>
export type LeftStackGroup = Readonly<{ items: readonly LeftSlotId[]; ratios: readonly number[] }>
export type LeftSlot =
  | { kind: 'panel'; panel: Dock }
  | { kind: 'tool'; tool: WorkspaceTool }
export type LeftColumn = Readonly<{
  key: string
  primaryId: PanelId | 'tools'
  width: number
  slots: readonly LeftSlot[]
  ratios: readonly number[]
  hasFiles: boolean
  groupAnchor?: LeftSlotId
}>

/** What the right sidebar can show: Chat, Design Inspector, or a right-docked panel. */
export type RightView = 'chat' | 'design' | PanelId

export const MIN_SPLIT_RATIO = 0.2
export const MAX_SPLIT_RATIO = 0.8
export const DEFAULT_SPLIT_RATIO = 0.5
export const MAX_STACK_PANELS = 4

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

function isBuiltinPanel(id: unknown): id is BuiltinPanelId {
  return id === 'files' || id === 'outline' || id === 'dictionary' || id === 'citations'
}

function isPanelId(id: unknown): id is PanelId {
  return isBuiltinPanel(id) || isPluginPanel(id)
}

function isLeftSlotId(id: unknown): id is LeftSlotId {
  return id === 'tools' || isPanelId(id)
}

function widthId(id: PanelId | 'tools') {
  if (isPluginPanel(id)) return pluginWidthId(id)
  if (id === 'outline' || id === 'dictionary' || id === 'citations') return builtinDockWidthId(id)
  return id + '-width'
}

function clampWidth(width: number) {
  return Math.round(Math.min(maxPanelWidth, Math.max(minPanelWidth, width)))
}

function lastIndexExcluding<T>(items: readonly T[], exclude: T | undefined): number {
  for (let i = items.length - 1; i >= 0; i--) {
    if (items[i] !== exclude) return i
  }
  return items.length - 1
}

export function clampSplitRatio(ratio: number, min = MIN_SPLIT_RATIO, max = MAX_SPLIT_RATIO): number {
  if (!Number.isFinite(ratio)) return DEFAULT_SPLIT_RATIO
  return Math.round(Math.min(max, Math.max(min, ratio)) * 10000) / 10000
}

export function equalRatios(count: number): readonly number[] {
  if (count <= 1) return [1]
  if (count === 2) return [0.5, 0.5]
  const share = Math.round((1 / count) * 10000) / 10000
  const result = Array.from({ length: count }, () => share)
  const remainder = Math.round((1 - share * (count - 1)) * 10000) / 10000
  result[count - 1] = remainder
  return result
}

export function normalizeRatios(raw: unknown, count: number): readonly number[] {
  if (count <= 1) return [1]
  if (!Array.isArray(raw) || raw.length !== count) return equalRatios(count)
  const nums = raw.map(value => Number(value))
  if (nums.some(value => !Number.isFinite(value) || value <= 0)) return equalRatios(count)
  const total = nums.reduce((sum, value) => sum + value, 0)
  if (total <= 0) return equalRatios(count)
  const minItem = count === 2 ? MIN_SPLIT_RATIO : 0.15
  const maxItem = count === 2 ? MAX_SPLIT_RATIO : Math.max(minItem, 1 - minItem * (count - 1))
  const clamped = nums.map(value => Math.min(maxItem, Math.max(minItem, value / total)))
  const clampedSum = clamped.reduce((sum, value) => sum + value, 0)
  const normalized = clamped.map(value => Math.round((value / clampedSum) * 10000) / 10000)
  const headSum = normalized.slice(0, -1).reduce((sum, value) => sum + value, 0)
  normalized[count - 1] = Math.round(Math.max(minItem, 1 - headSum) * 10000) / 10000
  return normalized
}

export function adjustAdjacentRatios(
  ratios: readonly number[],
  dividerIndex: number,
  targetFirstShare: number,
): readonly number[] {
  if (dividerIndex < 0 || dividerIndex >= ratios.length - 1) return ratios
  const current = normalizeRatios(ratios, ratios.length)
  const pairSum = current[dividerIndex] + current[dividerIndex + 1]
  const baseMin = current.length === 2 ? MIN_SPLIT_RATIO : 0.15
  const minItem = Math.min(baseMin, pairSum * 0.25)
  const nextFirst = clampSplitRatio(targetFirstShare, minItem, pairSum - minItem)
  const nextSecond = Math.round((pairSum - nextFirst) * 10000) / 10000
  const result = [...current]
  result[dividerIndex] = nextFirst
  result[dividerIndex + 1] = nextSecond
  return result
}

export type ParsedLayout = {
  active: readonly Dock[]
  parked: Map<PluginPanelId, Dock>
  leftGroups: readonly LeftStackGroup[]
  centerSplitOrientation: CenterSplitOrientation
  centerSplitRatio: number
  centerSplitSwapped: boolean
  rightStack: readonly RightView[]
  rightRatios: readonly number[]
}

export function parseStoredLayout(raw: string | null): ParsedLayout {
  const parked = new Map<PluginPanelId, Dock>()
  const fallback: ParsedLayout = {
    active: defaults,
    parked,
    leftGroups: [],
    centerSplitOrientation: 'horizontal',
    centerSplitRatio: DEFAULT_SPLIT_RATIO,
    centerSplitSwapped: false,
    rightStack: ['chat'],
    rightRatios: [1],
  }
  try {
    const stored = JSON.parse(raw ?? 'null')
    if ((stored?.version !== 1 && stored?.version !== 2) || !Array.isArray(stored.active)) {
      return fallback
    }

    const panels: Dock[] = []
    for (const item of stored.active) {
      const builtin = isBuiltinPanel(item?.id)
      if (!builtin && !isPluginPanel(item?.id)) continue
      if ((item.side !== 'left' && item.side !== 'right') || typeof item.visible !== 'boolean' ||
          !Number.isFinite(item.width) || panels.some(panel => panel.id === item.id)) continue
      const dock: Dock = { id: item.id, side: item.side, width: clampWidth(item.width), visible: item.visible }
      // A plugin panel waits here until its plugin registers it again.
      if (builtin) panels.push(dock)
      else if (parked.size < 64) parked.set(item.id, dock)
    }
    const active = [...panels, ...defaults.filter(panel => !panels.some(saved => saved.id === panel.id))]

    if (stored.version === 1) {
      return { ...fallback, active, parked }
    }

    const leftIds = new Set<LeftSlotId>(['tools'])
    for (const panel of active) {
      if (panel.side === 'left') leftIds.add(panel.id)
    }
    for (const panel of parked.values()) {
      if (panel.side === 'left') leftIds.add(panel.id)
    }

    const seenLeft = new Set<LeftSlotId>()
    const leftGroups: LeftStackGroup[] = []
    if (Array.isArray(stored.leftGroups)) {
      for (const rawGroup of stored.leftGroups) {
        if (!Array.isArray(rawGroup?.items)) continue
        const items: LeftSlotId[] = []
        for (const item of rawGroup.items) {
          if (!isLeftSlotId(item) || !leftIds.has(item) || seenLeft.has(item)) continue
          seenLeft.add(item)
          items.push(item)
          if (items.length >= MAX_STACK_PANELS) break
        }
        if (items.length >= 2) {
          leftGroups.push({ items, ratios: normalizeRatios(rawGroup.ratios, items.length) })
        } else {
          for (const item of items) seenLeft.delete(item)
        }
      }
    }

    const centerSplitOrientation: CenterSplitOrientation =
      stored.centerSplit?.orientation === 'vertical' ? 'vertical' : 'horizontal'
    const centerSplitRatio = clampSplitRatio(Number(stored.centerSplit?.ratio))
    const centerSplitSwapped = Boolean(stored.centerSplit?.swapped)

    const rightStack: RightView[] = []
    if (Array.isArray(stored.rightStack)) {
      for (const entry of stored.rightStack) {
        if (rightStack.length >= MAX_STACK_PANELS || rightStack.includes(entry)) continue
        if (entry === 'chat') {
          rightStack.push('chat')
        } else if (isBuiltinPanel(entry)) {
          const panel = active.find(item => item.id === entry && item.side === 'right')
          if (panel && (panel.visible || entry === 'files')) rightStack.push(entry)
        }
      }
    }
    if (!rightStack.length) rightStack.push('chat')
    const rightRatios = normalizeRatios(stored.rightRatios, rightStack.length)

    return {
      active,
      parked,
      leftGroups,
      centerSplitOrientation,
      centerSplitRatio,
      centerSplitSwapped,
      rightStack,
      rightRatios,
    }
  } catch {
    return fallback
  }
}

function load(): ParsedLayout {
  try {
    return parseStoredLayout(localStorage.getItem(key))
  } catch {
    return parseStoredLayout(null)
  }
}

class WorkspaceLayout {
  private readonly parked: Map<PluginPanelId, Dock>
  private panels = $state.raw<readonly Dock[]>([])
  private drag = $state.raw<{ id: PanelId | 'tools'; width: number }>()
  tool = $state<WorkspaceTool | null>(null)

  private _leftGroups = $state.raw<readonly LeftStackGroup[]>([])
  private leftRatioDrag = $state.raw<{ anchor: LeftSlotId; ratios: readonly number[] } | undefined>(undefined)

  centerSplitOrientation = $state<CenterSplitOrientation>('horizontal')
  centerSplitSwapped = $state(false)
  private _centerSplitRatio = $state(DEFAULT_SPLIT_RATIO)
  private centerRatioDrag = $state<number | undefined>(undefined)

  private _rightStack = $state.raw<readonly RightView[]>(['chat'])
  private _rightRatios = $state.raw<readonly number[]>([1])
  private rightRatioDrag = $state.raw<readonly number[] | undefined>(undefined)

  get toolWidth() {
    if (!this.tool) return 0
    return this.drag?.id === 'tools' ? this.drag.width : appearance.value('tools-width')
  }

  get leftGroups(): readonly LeftStackGroup[] {
    return this._leftGroups
  }

  /** True when the active workspace tool is stacked inside a visible left column instead of occupying its own column. */
  get toolStacked(): boolean {
    if (!this.tool) return false
    const group = this._leftGroups.find(item => item.items.includes('tools'))
    if (!group) return false
    return group.items.some(id => id !== 'tools' && this.visible(id))
  }

  get centerSplitRatio(): number {
    return this.centerRatioDrag ?? this._centerSplitRatio
  }

  get rightStack(): readonly RightView[] {
    return this._rightStack
  }

  get rightRatios(): readonly number[] {
    return this.rightRatioDrag ?? this._rightRatios
  }

  get isRightStacked(): boolean {
    return this._rightStack.length > 1
  }

  /** Primary active view in the right sidebar (first slot in rightStack). */
  get rightActive(): RightView {
    return this._rightStack[0] ?? 'chat'
  }

  set rightActive(view: RightView) {
    this._rightStack = [view]
    this._rightRatios = [1]
    this.rightRatioDrag = undefined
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

  /** Full-page views fill the window by default; comfortable centres them in a narrower column. */
  comfortable = $state(savedComfortable())
  private dictionaryRail = $state(false)
  private citationsRail = $state(false)

  enableDictionaryRail() {
    this.dictionaryRail = true
  }

  setCitationsRail(enabled: boolean) {
    this.citationsRail = enabled
    if (!enabled && this._rightStack.includes('citations')) {
      this.removeFromRightStack('citations', false)
    }
  }

  constructor() {
    const stored = load()
    this.parked = stored.parked
    this.panels = stored.active
    this._leftGroups = stored.leftGroups
    this.centerSplitOrientation = stored.centerSplitOrientation
    this.centerSplitSwapped = stored.centerSplitSwapped
    this._centerSplitRatio = stored.centerSplitRatio
    this._rightStack = stored.rightStack
    this._rightRatios = stored.rightRatios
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
    // Pointer movement previews the width or ratio. Save once on release.
    if (this.drag) {
      appearance.set(widthId(this.drag.id), this.drag.width)
      this.drag = undefined
    }
    if (this.centerRatioDrag !== undefined) {
      this._centerSplitRatio = this.centerRatioDrag
      this.centerRatioDrag = undefined
    }
    if (this.rightRatioDrag !== undefined) {
      this._rightRatios = this.rightRatioDrag
      this.rightRatioDrag = undefined
    }
    if (this.leftRatioDrag !== undefined) {
      const { anchor, ratios } = this.leftRatioDrag
      this._leftGroups = this._leftGroups.map(group =>
        group.items[0] === anchor ? { ...group, ratios } : group,
      )
      this.leftRatioDrag = undefined
    }
    try {
      const persistedRightStack = this._rightStack.filter(view => view !== 'design')
      const rightStack: readonly RightView[] = persistedRightStack.length ? persistedRightStack : ['chat']
      const rightRatios = persistedRightStack.length === this._rightStack.length
        ? this._rightRatios
        : equalRatios(rightStack.length)
      localStorage.setItem(key, JSON.stringify({
        version: 2,
        active: [...this.active, ...this.parked.values()],
        leftGroups: this._leftGroups,
        centerSplit: {
          orientation: this.centerSplitOrientation,
          ratio: this._centerSplitRatio,
          swapped: this.centerSplitSwapped,
        },
        rightStack,
        rightRatios,
      }))
    } catch {
      // Panel changes remain usable for this session.
    }
  }

  /** A right-docked panel shares the right sidebar with Chat. */
  isRight(id: PanelId) {
    return this.panels.some(panel => panel.id === id && panel.side === 'right')
  }

  /** Whether a right sidebar view (Chat, Design, or a right-docked panel) is currently visible. */
  isRightVisible(view: RightView) {
    return this.rightOpen && this._rightStack.includes(view)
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

  /** A right-side panel is visible while it is part of the open right sidebar stack. */
  visible(id: PanelId) {
    if (this.isRight(id)) return this.rightOpen && this._rightStack.includes(id)
    if (id === 'files' && this.compactFiles) return this.revealedFiles
    return this.panels.some(panel => panel.id === id && panel.visible)
  }

  private removeFromRightStack(view: RightView, closeIfEmpty: boolean) {
    if (!this._rightStack.includes(view)) return
    const remaining = this._rightStack.filter(item => item !== view)
    if (remaining.length > 0) {
      this._rightStack = remaining
      this._rightRatios = equalRatios(remaining.length)
      this.rightRatioDrag = undefined
      return
    }
    this._rightStack = ['chat']
    this._rightRatios = [1]
    this.rightRatioDrag = undefined
    if (closeIfEmpty) this.rightOpen = false
  }

  /** Rail behaviour: an inactive view opens and switches; clicking the sole active view collapses the sidebar. */
  selectRight(view: RightView) {
    if (view !== 'chat' && view !== 'design' && !this.isRight(view)) return
    if (this.rightOpen && this._rightStack.length === 1 && this._rightStack[0] === view) {
      this.rightOpen = false
      return
    }
    if (view === 'outline' || view === 'dictionary' || view === 'citations') {
      this.panels = this.panels.map(panel => panel.id === view ? { ...panel, visible: true } : panel)
    }
    this._rightStack = [view]
    this._rightRatios = [1]
    this.rightRatioDrag = undefined
    this.rightOpen = true
    if (view !== 'chat') this.persist()
  }

  /** Stacks a view vertically in the right sidebar alongside the currently open right view(s). */
  stackRight(view: RightView, position?: StackPosition, anchor?: RightView) {
    if (view !== 'chat' && view !== 'design' && !this.isRight(view)) {
      this.dock(view, 'right')
    }
    if (view === 'outline' || view === 'dictionary' || view === 'citations') {
      this.panels = this.panels.map(panel => panel.id === view ? { ...panel, visible: true } : panel)
    }
    if (!this.rightOpen) {
      this._rightStack = [view]
      this._rightRatios = [1]
      this.rightRatioDrag = undefined
      this.rightOpen = true
      this.persist()
      return
    }
    const base = this._rightStack.filter(item => item !== view)
    while (base.length >= MAX_STACK_PANELS) {
      const dropIdx = lastIndexExcluding(base, anchor)
      base.splice(dropIdx, 1)
    }
    let insertAt: number
    if (anchor && base.includes(anchor)) {
      insertAt = base.indexOf(anchor) + (position === 'bottom' ? 1 : 0)
    } else if (position === 'top') {
      insertAt = 0
    } else if (position === 'bottom') {
      insertAt = base.length
    } else if (view === 'chat') {
      insertAt = base.length
    } else if (base.includes('chat')) {
      insertAt = base.indexOf('chat')
    } else {
      insertAt = base.length
    }
    base.splice(insertAt, 0, view)
    this._rightStack = base
    this._rightRatios = equalRatios(base.length)
    this.rightRatioDrag = undefined
    this.rightOpen = true
    this.persist()
  }

  /** Shift+Click rail behaviour: adds the view to the right stack, or removes it if already stacked. */
  toggleRightStack(view: RightView, position?: StackPosition) {
    if (view !== 'chat' && view !== 'design' && !this.isRight(view)) return
    if (this.rightOpen && this._rightStack.includes(view)) {
      if (this._rightStack.length > 1) this.closeRightView(view)
      else this.rightOpen = false
      return
    }
    this.stackRight(view, position)
  }

  /** Closes one view in the right sidebar. If other panels are stacked, they expand to fill 100% height. */
  closeRightView(view: RightView) {
    if (!this._rightStack.includes(view)) return
    if (this._rightStack.length > 1) {
      this.removeFromRightStack(view, false)
    } else if (view === 'chat') {
      this.rightOpen = false
    } else {
      this.removeFromRightStack(view, true)
    }
    if (view === 'outline' || view === 'dictionary' || view === 'citations') {
      this.panels = this.panels.map(panel => panel.id === view ? { ...panel, visible: false } : panel)
    }
    this.persist()
  }

  /** Expands one right sidebar view to fill the full height, unstacking any siblings. */
  soloRightView(view: RightView) {
    if (view !== 'chat' && view !== 'design' && !this.isRight(view)) return
    this._rightStack = [view]
    this._rightRatios = [1]
    this.rightRatioDrag = undefined
    this.rightOpen = true
    this.persist()
  }

  /** Reorders a stacked view up (-1) or down (+1) inside the right sidebar. */
  moveRightView(view: RightView, delta: -1 | 1) {
    const index = this._rightStack.indexOf(view)
    const target = index + delta
    if (index < 0 || target < 0 || target >= this._rightStack.length) return
    const nextStack = [...this._rightStack]
    const nextRatios = [...this.rightRatios]
    ;[nextStack[index], nextStack[target]] = [nextStack[target], nextStack[index]]
    ;[nextRatios[index], nextRatios[target]] = [nextRatios[target], nextRatios[index]]
    this._rightStack = nextStack
    this._rightRatios = nextRatios
    this.rightRatioDrag = undefined
    this.persist()
  }

  /** Adjusts the vertical split ratio between rightStack[dividerIndex] and rightStack[dividerIndex + 1]. */
  setRightSplitRatio(dividerIndex: number, targetFirstShare: number, persist = true) {
    const next = adjustAdjacentRatios(this.rightRatios, dividerIndex, targetFirstShare)
    if (!persist) {
      this.rightRatioDrag = next
      return
    }
    this._rightRatios = next
    this.rightRatioDrag = undefined
    this.persist()
  }

  /** Resets all right sidebar vertical splits to equal heights. */
  resetRightSplitRatios() {
    if (this._rightStack.length <= 1) return
    this._rightRatios = equalRatios(this._rightStack.length)
    this.rightRatioDrag = undefined
    this.persist()
  }

  /** Opens Chat in the right sidebar, or closes the sidebar while Chat already shows there. */
  toggleChat() {
    this.selectRight('chat')
  }

  // --- Center workspace split (Document <-> Browser) ---

  setCenterSplitOrientation(orientation: CenterSplitOrientation) {
    if (this.centerSplitOrientation === orientation) return
    this.centerSplitOrientation = orientation
    this.persist()
  }

  toggleCenterSplitOrientation() {
    this.setCenterSplitOrientation(this.centerSplitOrientation === 'horizontal' ? 'vertical' : 'horizontal')
  }

  swapCenterSplit() {
    this.centerSplitSwapped = !this.centerSplitSwapped
    this.persist()
  }

  setCenterSplitRatio(ratio: number, persist = true) {
    const clamped = clampSplitRatio(ratio)
    if (!persist) {
      this.centerRatioDrag = clamped
      return
    }
    this._centerSplitRatio = clamped
    this.centerRatioDrag = undefined
    this.persist()
  }

  resetCenterSplitRatio() {
    this.setCenterSplitRatio(DEFAULT_SPLIT_RATIO, true)
  }

  // --- Left column vertical stacking ---

  private pruneLeftGroups(id: LeftSlotId) {
    let changed = false
    const next: LeftStackGroup[] = []
    for (const group of this._leftGroups) {
      if (!group.items.includes(id)) {
        next.push(group)
        continue
      }
      changed = true
      const items = group.items.filter(item => item !== id)
      if (items.length >= 2) {
        next.push({ items, ratios: equalRatios(items.length) })
      }
    }
    if (changed) {
      this._leftGroups = next
      this.leftRatioDrag = undefined
    }
  }

  leftGroupOf(id: LeftSlotId): LeftStackGroup | undefined {
    return this._leftGroups.find(group => group.items.includes(id))
  }

  /** Whether a left slot currently shares a vertical column with at least one other visible slot. */
  isLeftStacked(id: LeftSlotId): boolean {
    const group = this.leftGroupOf(id)
    if (!group) return false
    const activeCount = group.items.filter(item =>
      item === 'tools' ? this.tool !== null : this.visible(item),
    ).length
    return activeCount >= 2
  }

  /** Groups visible left panels (and stacked workspace tool, if any) into 2D columns. */
  leftColumns(visibleLeftPanels: readonly Dock[]): readonly LeftColumn[] {
    const byId = new Map<PanelId, Dock>(visibleLeftPanels.map(panel => [panel.id, panel]))
    const consumed = new Set<LeftSlotId>()
    const columns: LeftColumn[] = []

    for (const panel of visibleLeftPanels) {
      if (consumed.has(panel.id)) continue
      const group = this.leftGroupOf(panel.id)
      if (group) {
        const activeEntries: { id: LeftSlotId; slot: LeftSlot; weight: number }[] = []
        const groupRatios = this.leftRatioDrag?.anchor === group.items[0] ? this.leftRatioDrag.ratios : group.ratios
        group.items.forEach((slotId, idx) => {
          if (slotId === 'tools') {
            if (this.tool) {
              activeEntries.push({ id: 'tools', slot: { kind: 'tool', tool: this.tool }, weight: groupRatios[idx] ?? 1 })
              consumed.add('tools')
            }
          } else {
            const match = byId.get(slotId)
            if (match) {
              activeEntries.push({ id: slotId, slot: { kind: 'panel', panel: match }, weight: groupRatios[idx] ?? 1 })
              consumed.add(slotId)
            }
          }
        })
        if (activeEntries.length === 0) continue
        const firstPanel = activeEntries.find(entry => entry.slot.kind === 'panel')?.slot
        const primaryPanel = firstPanel?.kind === 'panel' ? firstPanel.panel : panel
        const ratios = activeEntries.length === 1
          ? [1]
          : normalizeRatios(activeEntries.map(entry => entry.weight), activeEntries.length)
        columns.push({
          key: group.items[0],
          primaryId: primaryPanel.id,
          width: primaryPanel.width,
          slots: activeEntries.map(entry => entry.slot),
          ratios,
          hasFiles: activeEntries.some(entry => entry.id === 'files'),
          groupAnchor: group.items[0],
        })
      } else {
        consumed.add(panel.id)
        columns.push({
          key: panel.id,
          primaryId: panel.id,
          width: panel.width,
          slots: [{ kind: 'panel', panel }],
          ratios: [1],
          hasFiles: panel.id === 'files',
        })
      }
    }
    return columns
  }

  /** Stacks a panel or workspace tool vertically above or below a target panel in a left column. */
  stackLeft(id: LeftSlotId, target: LeftSlotId, position: StackPosition = 'bottom') {
    if (id === target) return
    if (target !== 'tools' && this.isRight(target)) return
    if (id !== 'tools') {
      if (this.isRight(id)) {
        this.dock(id, 'left')
      }
      if (!this.visible(id)) {
        this.show(id, true)
      }
    }
    this.pruneLeftGroups(id)
    const targetGroupIndex = this._leftGroups.findIndex(group => group.items.includes(target))
    if (targetGroupIndex >= 0) {
      const existing = this._leftGroups[targetGroupIndex]
      const items = [...existing.items]
      while (items.length >= MAX_STACK_PANELS) {
        const dropIdx = lastIndexExcluding(items, target)
        items.splice(dropIdx, 1)
      }
      const insertAt = items.indexOf(target) + (position === 'bottom' ? 1 : 0)
      items.splice(insertAt, 0, id)
      const next = [...this._leftGroups]
      next[targetGroupIndex] = { items, ratios: equalRatios(items.length) }
      this._leftGroups = next
    } else {
      const items: readonly LeftSlotId[] = position === 'top' ? [id, target] : [target, id]
      this._leftGroups = [...this._leftGroups, { items, ratios: equalRatios(items.length) }]
    }
    this.leftRatioDrag = undefined
    this.persist()
  }

  /** Removes a panel or workspace tool from its vertical left stack so it becomes its own column. */
  unstackLeft(id: LeftSlotId) {
    this.pruneLeftGroups(id)
    this.persist()
  }

  /** Reorders a left slot up (-1) or down (+1) within its vertical left stack. */
  moveLeftInStack(id: LeftSlotId, delta: -1 | 1) {
    const groupIndex = this._leftGroups.findIndex(group => group.items.includes(id))
    if (groupIndex < 0) return
    const group = this._leftGroups[groupIndex]
    const index = group.items.indexOf(id)
    const target = index + delta
    if (target < 0 || target >= group.items.length) return
    const items = [...group.items]
    const ratios = [...group.ratios]
    ;[items[index], items[target]] = [items[target], items[index]]
    ;[ratios[index], ratios[target]] = [ratios[target], ratios[index]]
    const next = [...this._leftGroups]
    next[groupIndex] = { items, ratios }
    this._leftGroups = next
    this.leftRatioDrag = undefined
    this.persist()
  }

  /** Adjusts the vertical split ratio between two adjacent visible slots in a left column. */
  setLeftSplitRatio(
    anchor: LeftSlotId,
    activeSlotIds: readonly LeftSlotId[],
    dividerIndex: number,
    targetFirstShare: number,
    persist = true,
  ) {
    const group = this._leftGroups.find(item => item.items[0] === anchor) ?? this.leftGroupOf(activeSlotIds[0])
    if (!group || dividerIndex < 0 || dividerIndex >= activeSlotIds.length - 1) return
    const currentGroupRatios = this.leftRatioDrag?.anchor === group.items[0] ? this.leftRatioDrag.ratios : group.ratios
    const activeWeights = activeSlotIds.map(id => {
      const idx = group.items.indexOf(id)
      return idx >= 0 ? (currentGroupRatios[idx] ?? 1) : 1
    })
    const activeNormalized = normalizeRatios(activeWeights, activeWeights.length)
    const adjustedActive = adjustAdjacentRatios(activeNormalized, dividerIndex, targetFirstShare)
    const activeTotalInGroup = activeSlotIds.reduce((sum, id) => {
      const idx = group.items.indexOf(id)
      return sum + (idx >= 0 ? (currentGroupRatios[idx] ?? 0) : 0)
    }, 0) || 1
    const nextGroupRatios = [...currentGroupRatios]
    activeSlotIds.forEach((id, activeIdx) => {
      const groupIdx = group.items.indexOf(id)
      if (groupIdx >= 0) nextGroupRatios[groupIdx] = adjustedActive[activeIdx] * activeTotalInGroup
    })
    const finalRatios = normalizeRatios(nextGroupRatios, group.items.length)
    if (!persist) {
      this.leftRatioDrag = { anchor: group.items[0], ratios: finalRatios }
      return
    }
    this._leftGroups = this._leftGroups.map(item =>
      item.items[0] === group.items[0] ? { ...item, ratios: finalRatios } : item,
    )
    this.leftRatioDrag = undefined
    this.persist()
  }

  /** Resets vertical split ratios in a left column to equal shares. */
  resetLeftSplitRatio(anchor: LeftSlotId) {
    const group = this._leftGroups.find(item => item.items[0] === anchor)
    if (!group) return
    this._leftGroups = this._leftGroups.map(item =>
      item.items[0] === anchor ? { ...item, ratios: equalRatios(item.items.length) } : item,
    )
    this.leftRatioDrag = undefined
    this.persist()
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
    this.pruneLeftGroups(id)
    // The sidebar falls back to Chat (or remaining stacked views) instead of showing an empty view.
    if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
  }

  show(id: PanelId, visible: boolean) {
    if (this.isRight(id)) {
      if (visible) {
        if (!this.visible(id)) this.selectRight(id)
        return
      }
      if (this._rightStack.includes(id)) {
        this.closeRightView(id)
        return
      }
      // Closing Outline, Dictionary, or Citations also updates its visible flag; plugin panels stay on the rail while their plugin runs.
      if (id === 'outline' || id === 'dictionary' || id === 'citations') {
        this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: false } : panel)
      }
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
    // Moving into a column or onto the other side removes any stale left stack membership.
    this.pruneLeftGroups(id)
    if (side === 'left' && this._rightStack.includes(id)) {
      this.removeFromRightStack(id, false)
    }
    this.persist()
  }

  move(id: PanelId, side: DockSide) {
    this.dock(id, side)
  }
}

export const layout = new WorkspaceLayout()
