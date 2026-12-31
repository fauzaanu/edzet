import { winTitleBarHeight } from '../core/winChrome'
import { appearance } from '../appearance/index.svelte'
import { builtinDockWidthControl, builtinDockWidthId, fileWidthControl, fileWidthId, minPanelWidth, minToolWidth, maxPanelWidth, pluginWidthControl, pluginWidthId } from '../appearance/layout'
export { minPanelWidth, minToolWidth, maxPanelWidth }

export const panelIds = ['files', 'outline', 'dictionary', 'citations', 'usage', 'controls'] as const
export type BuiltinPanelId = typeof panelIds[number]
/** Plugin panels dock beside the built-in ones under a `plugin:` id. */
export type PluginPanelId = `plugin:${string}`
/** Any vault file (Document, Canvas, Spreadsheet, Presentation, Design) can dock under a `file:` id. */
export const FILE_PANEL_PREFIX = 'file:'
export type FilePanelId = `file:${string}`
export type PanelId = BuiltinPanelId | PluginPanelId | FilePanelId
// Tools share a transient slot when on the left, or dock individually in top/bottom/right/detached hosts.
export type WorkspaceTool = 'history' | 'export' | 'appearance' | 'canvas-options' | 'plugin-menu'
export const workspaceTools = ['history', 'export', 'appearance', 'canvas-options', 'plugin-menu'] as const
export const detachableBuiltinIds = [
  'files',
  'outline',
  'dictionary',
  'citations',
  'usage',
  'controls',
  'chat',
  'history',
  'export',
  'appearance',
  'canvas-options',
  'plugin-menu',
  'browser',
] as const
export type DetachableBuiltinPanelId = typeof detachableBuiltinIds[number]
export type DetachablePanelId = DetachableBuiltinPanelId | PluginPanelId | FilePanelId
export type EdgeHostPanelId = DetachablePanelId
export type DockSide = 'left' | 'right'
export type HorizontalHostZone = 'bottom' | 'top'
export type HostZone = DockSide | HorizontalHostZone
export type FilePanelTarget = HostZone | 'detached'
export type LeftExtraId = 'chat' | 'browser'
export type LeftSlotId = PanelId | 'tools' | LeftExtraId
export type CenterSplitOrientation = 'horizontal' | 'vertical'
export type StackPosition = 'top' | 'bottom'
export type Dock = Readonly<{ id: PanelId; side: DockSide; width: number; visible: boolean }>
export type LeftStackGroup = Readonly<{ items: readonly LeftSlotId[]; ratios: readonly number[] }>
export type LeftSlot =
  | { kind: 'panel'; panel: Dock }
  | { kind: 'tool'; tool: WorkspaceTool }
  | { kind: 'browser' }
  | { kind: 'chat' }
export type LeftColumn = Readonly<{
  key: string
  primaryId: PanelId | 'tools'
  width: number
  slotIds: readonly LeftSlotId[]
  slots: readonly LeftSlot[]
  ratios: readonly number[]
  hasFiles: boolean
  groupAnchor?: LeftSlotId
}>

/** What the right sidebar can show: Chat, Design Inspector, a right-docked panel, tool, or Browser. */
export type RightView = 'chat' | 'design' | PanelId | WorkspaceTool | 'browser'

export const MIN_SPLIT_RATIO = 0.2
export const MAX_SPLIT_RATIO = 0.8
export const DEFAULT_SPLIT_RATIO = 0.5
export const MAX_STACK_PANELS = 4
export const MIN_EDGE_HOST_HEIGHT = 180
export const MAX_EDGE_HOST_RATIO = 0.55
export const DEFAULT_BOTTOM_HOST_HEIGHT = 260
export const DEFAULT_TOP_HOST_HEIGHT = 220

export const panelLabels = {
  files: 'files',
  outline: 'outlinePanel',
  dictionary: 'dhivehiDictionary',
  citations: 'citationsPanel',
  usage: 'usageTitle',
  controls: 'controlsPanel',
} as const

const defaults: readonly Dock[] = [
  { id: 'files', side: 'left', width: 244, visible: true },
  // Keep the launcher under the pointer when it opens Usage. Respect saved dock order.
  { id: 'controls', side: 'left', width: 268, visible: false },
  { id: 'usage', side: 'left', width: 280, visible: false },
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

const FILE_PANEL_RE = /^file:[A-Za-z0-9._:/-]{1,200}$/
const MAX_PERSISTED_FILE_PANELS = 12

export function isFilePanelId(id: unknown): id is FilePanelId {
  if (typeof id !== 'string' || !FILE_PANEL_RE.test(id)) return false
  const docId = id.slice(FILE_PANEL_PREFIX.length)
  return Boolean(docId) && !docId.includes('..') && !docId.startsWith('/') && !docId.endsWith('/')
}

export function filePanelId(docId: string): FilePanelId {
  const id = `${FILE_PANEL_PREFIX}${docId}`
  if (!isFilePanelId(id)) {
    throw new Error(`Invalid file panel document ID: ${String(docId ?? '')}`)
  }
  return id
}

export function filePanelDocId(id: string): string {
  return isFilePanelId(id) ? id.slice(FILE_PANEL_PREFIX.length) : ''
}

export function isWorkspaceTool(id: unknown): id is WorkspaceTool {
  return id === 'history' || id === 'export' || id === 'appearance' || id === 'canvas-options' || id === 'plugin-menu'
}

export function isBuiltinPanel(id: unknown): id is BuiltinPanelId {
  return id === 'files' || id === 'outline' || id === 'dictionary' || id === 'citations' || id === 'usage' || id === 'controls'
}

export function isPanelId(id: unknown): id is PanelId {
  return isBuiltinPanel(id) || isPluginPanel(id) || isFilePanelId(id)
}

export function isDetachablePanelId(id: unknown): id is DetachablePanelId {
  return isPanelId(id) || isWorkspaceTool(id) || id === 'chat' || id === 'browser'
}

export const isEdgeHostPanelId = isDetachablePanelId

function isLeftExtraId(id: unknown): id is LeftExtraId {
  return id === 'chat' || id === 'browser'
}

function isLeftSlotId(id: unknown): id is LeftSlotId {
  return id === 'tools' || isLeftExtraId(id) || isPanelId(id)
}

export function clampEdgeHostHeight(
  height: number,
  viewportHeight = typeof window !== 'undefined' && window.innerHeight > 0 ? window.innerHeight - winTitleBarHeight : 1000,
  fallback = DEFAULT_BOTTOM_HOST_HEIGHT,
): number {
  const safeViewport = Number.isFinite(viewportHeight) && viewportHeight > 0 ? viewportHeight : 1000
  const maxHeight = Math.max(MIN_EDGE_HOST_HEIGHT, Math.round(safeViewport * MAX_EDGE_HOST_RATIO))
  if (!Number.isFinite(height)) return Math.min(maxHeight, Math.max(MIN_EDGE_HOST_HEIGHT, fallback))
  return Math.round(Math.min(maxHeight, Math.max(MIN_EDGE_HOST_HEIGHT, height)))
}

function widthId(id: PanelId | 'tools') {
  if (isPluginPanel(id)) return pluginWidthId(id)
  if (isFilePanelId(id)) return fileWidthId(id)
  if (id === 'outline' || id === 'dictionary' || id === 'citations' || id === 'usage' || id === 'controls') return builtinDockWidthId(id)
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
  leftExtras: readonly LeftExtraId[]
  centerSplitOrientation: CenterSplitOrientation
  centerSplitRatio: number
  centerSplitSwapped: boolean
  rightStack: readonly RightView[]
  rightRatios: readonly number[]
  bottomPanels: readonly EdgeHostPanelId[]
  bottomRatios: readonly number[]
  bottomHeight: number
  topPanels: readonly EdgeHostPanelId[]
  topRatios: readonly number[]
  topHeight: number
}

function parseEdgeHostPanels(
  raw: unknown,
  claimed: Set<EdgeHostPanelId>,
): { panels: readonly EdgeHostPanelId[]; ratios: readonly number[] } {
  const rawPanels = (raw && typeof raw === 'object' && Array.isArray((raw as { panels?: unknown }).panels))
    ? (raw as { panels: unknown[] }).panels
    : []
  const panels: EdgeHostPanelId[] = []
  for (const entry of rawPanels) {
    if (panels.length >= MAX_STACK_PANELS) break
    if (!isEdgeHostPanelId(entry) || claimed.has(entry)) continue
    claimed.add(entry)
    panels.push(entry)
  }
  const rawRatios = (raw && typeof raw === 'object') ? (raw as { ratios?: unknown }).ratios : undefined
  const ratios = panels.length === 0 ? [] : normalizeRatios(rawRatios, panels.length)
  return { panels, ratios }
}

export function parseStoredLayout(raw: string | null): ParsedLayout {
  const parked = new Map<PluginPanelId, Dock>()
  const fallback: ParsedLayout = {
    active: defaults,
    parked,
    leftGroups: [],
    leftExtras: [],
    centerSplitOrientation: 'horizontal',
    centerSplitRatio: DEFAULT_SPLIT_RATIO,
    centerSplitSwapped: false,
    rightStack: ['chat'],
    rightRatios: [1],
    bottomPanels: [],
    bottomRatios: [],
    bottomHeight: DEFAULT_BOTTOM_HOST_HEIGHT,
    topPanels: [],
    topRatios: [],
    topHeight: DEFAULT_TOP_HOST_HEIGHT,
  }
  try {
    const stored = JSON.parse(raw ?? 'null')
    if ((stored?.version !== 1 && stored?.version !== 2 && stored?.version !== 3) || !Array.isArray(stored.active)) {
      return fallback
    }

    const panels: Dock[] = []
    const fileDocks = new Map<FilePanelId, Dock>()
    for (const item of stored.active) {
      const builtin = isBuiltinPanel(item?.id)
      const plugin = !builtin && isPluginPanel(item?.id)
      const file = !builtin && !plugin && isFilePanelId(item?.id)
      if (!builtin && !plugin && !file) continue
      if ((item.side !== 'left' && item.side !== 'right') || typeof item.visible !== 'boolean' ||
          !Number.isFinite(item.width) || panels.some(panel => panel.id === item.id) || fileDocks.has(item.id)) continue
      const dock: Dock = { id: item.id, side: item.side, width: clampWidth(item.width), visible: item.visible }
      // A plugin panel waits here until its plugin registers it again.
      if (builtin) panels.push(dock)
      else if (file) {
        if (fileDocks.size < MAX_PERSISTED_FILE_PANELS) fileDocks.set(item.id, dock)
      } else if (parked.size < 64) parked.set(item.id, dock)
    }
    const baseActive = [...panels, ...defaults.filter(panel => !panels.some(saved => saved.id === panel.id))]

    if (stored.version === 1) {
      return { ...fallback, active: baseActive, parked }
    }

    const claimedEdge = new Set<EdgeHostPanelId>()
    const bottomHost = stored.version === 3
      ? parseEdgeHostPanels(stored.bottomHost, claimedEdge)
      : { panels: [] as readonly EdgeHostPanelId[], ratios: [] as readonly number[] }
    const topHost = stored.version === 3
      ? parseEdgeHostPanels(stored.topHost, claimedEdge)
      : { panels: [] as readonly EdgeHostPanelId[], ratios: [] as readonly number[] }
    const bottomHeight = stored.version === 3
      ? clampEdgeHostHeight(Number(stored.bottomHost?.height), undefined, DEFAULT_BOTTOM_HOST_HEIGHT)
      : DEFAULT_BOTTOM_HOST_HEIGHT
    const topHeight = stored.version === 3
      ? clampEdgeHostHeight(Number(stored.topHost?.height), undefined, DEFAULT_TOP_HOST_HEIGHT)
      : DEFAULT_TOP_HOST_HEIGHT

    const leftExtras: LeftExtraId[] = []
    if (stored.version === 3 && Array.isArray(stored.leftExtras)) {
      for (const entry of stored.leftExtras) {
        if (!isLeftExtraId(entry) || claimedEdge.has(entry) || leftExtras.includes(entry)) continue
        leftExtras.push(entry)
      }
    }

    // Ensure every file panel referenced in top/bottom edge hosts or active visible docks is tracked cleanly.
    const resolvedFileDocks = new Map<FilePanelId, Dock>()
    for (const [id, dock] of fileDocks) {
      if (dock.visible || claimedEdge.has(id)) resolvedFileDocks.set(id, dock)
    }
    for (const id of [...bottomHost.panels, ...topHost.panels]) {
      if (isFilePanelId(id) && !resolvedFileDocks.has(id) && resolvedFileDocks.size < MAX_PERSISTED_FILE_PANELS) {
        resolvedFileDocks.set(id, { id, side: 'right', width: 360, visible: true })
      }
    }

    const rightStack: RightView[] = []
    if (Array.isArray(stored.rightStack)) {
      for (const entry of stored.rightStack) {
        if (rightStack.length >= MAX_STACK_PANELS || rightStack.includes(entry)) continue
        if (isEdgeHostPanelId(entry) && claimedEdge.has(entry)) continue
        if (isLeftExtraId(entry) && leftExtras.includes(entry)) continue
        if (entry === 'chat') {
          rightStack.push('chat')
        } else if (stored.version === 3 && (isWorkspaceTool(entry) || entry === 'browser')) {
          rightStack.push(entry)
        } else if (stored.version === 3 && isFilePanelId(entry)) {
          if (!resolvedFileDocks.has(entry) && resolvedFileDocks.size < MAX_PERSISTED_FILE_PANELS) {
            resolvedFileDocks.set(entry, { id: entry, side: 'right', width: 360, visible: true })
          }
          const fileDock = resolvedFileDocks.get(entry)
          if (fileDock && fileDock.side === 'right') {
            resolvedFileDocks.set(entry, { ...fileDock, visible: true })
            rightStack.push(entry)
          }
        } else if (isBuiltinPanel(entry)) {
          const panel = baseActive.find(item => item.id === entry && item.side === 'right')
          if (panel && (panel.visible || entry === 'files')) rightStack.push(entry)
        }
      }
    }
    if (!rightStack.length && !claimedEdge.has('chat') && !leftExtras.includes('chat')) {
      rightStack.push('chat')
    }
    const rightRatios = rightStack.length ? normalizeRatios(stored.rightRatios, rightStack.length) : []

    const active = [...baseActive, ...resolvedFileDocks.values()]

    const leftIds = new Set<LeftSlotId>(['tools'])
    for (const id of leftExtras) leftIds.add(id)
    for (const panel of active) {
      if (panel.side === 'left' && !claimedEdge.has(panel.id)) leftIds.add(panel.id)
    }
    for (const panel of parked.values()) {
      if (panel.side === 'left' && !claimedEdge.has(panel.id)) leftIds.add(panel.id)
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

    return {
      active,
      parked,
      leftGroups,
      leftExtras,
      centerSplitOrientation,
      centerSplitRatio,
      centerSplitSwapped,
      rightStack,
      rightRatios,
      bottomPanels: bottomHost.panels,
      bottomRatios: bottomHost.ratios,
      bottomHeight,
      topPanels: topHost.panels,
      topRatios: topHost.ratios,
      topHeight,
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
  private leftTool = $state<WorkspaceTool | null>(null)
  private leftCollapsed = $state(false)
  // Keep the host of a file, Chat or Browser intact when switching rail views.
  private hiddenLeft = $state.raw<readonly (FilePanelId | LeftExtraId)[]>([])

  get tool() { return this.leftCollapsed ? null : this.leftTool }
  set tool(value: WorkspaceTool | null) {
    if (value) this.leftCollapsed = false
    this.leftTool = value
  }

  private _leftGroups = $state.raw<readonly LeftStackGroup[]>([])
  private leftRatioDrag = $state.raw<{ anchor: LeftSlotId; ratios: readonly number[] } | undefined>(undefined)
  private _leftExtras = $state.raw<readonly LeftExtraId[]>([])

  centerSplitOrientation = $state<CenterSplitOrientation>('horizontal')
  centerSplitSwapped = $state(false)
  private _centerSplitRatio = $state(DEFAULT_SPLIT_RATIO)
  private centerRatioDrag = $state<number | undefined>(undefined)

  private _rightStack = $state.raw<readonly RightView[]>(['chat'])
  private _rightRatios = $state.raw<readonly number[]>([1])
  private rightRatioDrag = $state.raw<readonly number[] | undefined>(undefined)

  private _bottomPanels = $state.raw<readonly EdgeHostPanelId[]>([])
  private _bottomRatios = $state.raw<readonly number[]>([])
  private _bottomHeight = $state(DEFAULT_BOTTOM_HOST_HEIGHT)
  private bottomRatioDrag = $state.raw<readonly number[] | undefined>(undefined)
  private bottomHeightDrag = $state<number | undefined>(undefined)

  private _topPanels = $state.raw<readonly EdgeHostPanelId[]>([])
  private _topRatios = $state.raw<readonly number[]>([])
  private _topHeight = $state(DEFAULT_TOP_HOST_HEIGHT)
  private topRatioDrag = $state.raw<readonly number[] | undefined>(undefined)
  private topHeightDrag = $state<number | undefined>(undefined)

  private _detachedPanels = $state.raw<readonly DetachablePanelId[]>([])
  private readonly detachedReturnZone = new Map<DetachablePanelId, HostZone>()

  get toolWidth() {
    if (!this.tool) return 0
    return this.drag?.id === 'tools' ? this.drag.width : appearance.value('tools-width')
  }

  get leftGroups(): readonly LeftStackGroup[] {
    return this._leftGroups
  }

  get leftExtras(): readonly LeftExtraId[] {
    return this._leftExtras
  }

  get bottomPanels(): readonly EdgeHostPanelId[] {
    return this._bottomPanels
  }

  get bottomRatios(): readonly number[] {
    return this.bottomRatioDrag ?? this._bottomRatios
  }

  get bottomHeight(): number {
    return this.bottomHeightDrag ?? this._bottomHeight
  }

  get topPanels(): readonly EdgeHostPanelId[] {
    return this._topPanels
  }

  get topRatios(): readonly number[] {
    return this.topRatioDrag ?? this._topRatios
  }

  get topHeight(): number {
    return this.topHeightDrag ?? this._topHeight
  }

  get detachedPanels(): readonly DetachablePanelId[] {
    return this._detachedPanels
  }

  edgePanels(edge: HorizontalHostZone): readonly EdgeHostPanelId[] {
    return edge === 'bottom' ? this._bottomPanels : this._topPanels
  }

  edgeRatios(edge: HorizontalHostZone): readonly number[] {
    return edge === 'bottom' ? this.bottomRatios : this.topRatios
  }

  edgeHeight(edge: HorizontalHostZone): number {
    return edge === 'bottom' ? this.bottomHeight : this.topHeight
  }

  edgeZoneOf(id: EdgeHostPanelId): HorizontalHostZone | null {
    if (this._bottomPanels.includes(id)) return 'bottom'
    if (this._topPanels.includes(id)) return 'top'
    return null
  }

  isDetached(id: DetachablePanelId): boolean {
    return this._detachedPanels.includes(id)
  }

  /** Reports where a panel is currently hosted: left, right, bottom, top, detached, or null if closed/transient. */
  panelZone(id: EdgeHostPanelId): HostZone | 'detached' | null {
    if (this._detachedPanels.includes(id)) return 'detached'
    const edge = this.edgeZoneOf(id)
    if (edge) return edge
    if (isWorkspaceTool(id)) {
      if (this._rightStack.includes(id)) return 'right'
      if (this.tool === id) return 'left'
      return null
    }
    if (id === 'chat') {
      if (this._leftExtras.includes('chat')) return 'left'
      return 'right'
    }
    if (id === 'browser') {
      if (this._leftExtras.includes('browser')) return 'left'
      if (this._rightStack.includes('browser')) return 'right'
      return null
    }
    const dock = this.panels.find(panel => panel.id === id)
    return dock?.side ?? null
  }

  leftSlotVisible(id: LeftSlotId): boolean {
    if (id === 'tools') return this.tool !== null
    if (isLeftExtraId(id)) return !this.leftCollapsed && this._leftExtras.includes(id) && !this.hiddenLeft.includes(id)
    return this.panelZone(id) === 'left' && this.visible(id)
  }

  get toolStacked(): boolean {
    return !!this.tool && this.isLeftStacked('tools')
  }

  get browserLeftStacked(): boolean {
    return this.leftSlotVisible('browser') && this.isLeftStacked('browser')
  }

  // Collapsing the whole dock leaves the placement, order and split ratios untouched.
  setLeftOpen(open: boolean) {
    if (!open) {
      this.leftCollapsed = true
      return
    }
    this.leftCollapsed = false
    if (this.leftSlots().length) return
    const fallback = this.panels.find(panel => this.panelZone(panel.id) === 'left')
    if (this.panelZone('files') === 'left') this.open('files')
    else if (fallback) this.open(fallback.id)
  }

  /** Preferred width calculations must ignore the temporary compact Files override. */
  leftRequested(panel: Dock) {
    return panel.visible && !this.leftCollapsed && !(isFilePanelId(panel.id) && this.hiddenLeft.includes(panel.id))
  }

  private revealLeft(id: LeftSlotId) {
    this.leftCollapsed = false
    if (isLeftExtraId(id) || isFilePanelId(id)) this.hiddenLeft = this.hiddenLeft.filter(item => item !== id)
  }

  /** A plain click selects one view. Shift toggles one row in the current column. */
  selectLeft(id: PanelId | LeftExtraId, stack = false, visible: readonly LeftSlotId[] = this.leftSlots()) {
    if (this.panelZone(id) !== 'left') return
    const others = visible.filter(item => item !== id)
    if (visible.includes(id) && !others.length) {
      this.leftCollapsed = true
      return
    }
    if (stack && others.length) {
      if (visible.includes(id)) {
        if (isLeftExtraId(id) || isFilePanelId(id)) this.hiddenLeft = [...this.hiddenLeft, id]
        else this.close(id)
      } else {
        this.stackLeft(id, others[others.length - 1])
      }
      return
    }
    this.leftCollapsed = false
    this.tool = null
    this.hiddenLeft = [...this._leftExtras, ...this.panels.map(panel => panel.id).filter(isFilePanelId)]
      .filter(item => item !== id)
    this.panels = this.panels.map(panel =>
      this.panelZone(panel.id) === 'left' && !isFilePanelId(panel.id)
        ? { ...panel, visible: panel.id === id } : panel)
    if (this.compactFiles) this.revealedFiles = id === 'files'
    this.persist()
  }

  private leftSlots(): LeftSlotId[] {
    return [...this.panels.map(panel => panel.id), ...this._leftExtras, 'tools' as const]
      .filter(item => this.leftSlotVisible(item))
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
    this._leftExtras = stored.leftExtras
    this.centerSplitOrientation = stored.centerSplitOrientation
    this.centerSplitSwapped = stored.centerSplitSwapped
    this._centerSplitRatio = stored.centerSplitRatio
    this._rightStack = stored.rightStack
    this._rightRatios = stored.rightRatios
    this._bottomPanels = stored.bottomPanels
    this._bottomRatios = stored.bottomRatios
    this._bottomHeight = stored.bottomHeight
    this._topPanels = stored.topPanels
    this._topRatios = stored.topRatios
    this._topHeight = stored.topHeight
    for (const panel of stored.active) {
      if (panel.side === 'left') {
        if (panel.id === 'outline' || panel.id === 'dictionary' || panel.id === 'citations' || panel.id === 'usage' || panel.id === 'controls') {
          appearance.register(builtinDockWidthControl(panel.id))
        } else if (isFilePanelId(panel.id)) {
          appearance.register(fileWidthControl(panel.id))
        }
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
    if (this.bottomRatioDrag !== undefined) {
      this._bottomRatios = this.bottomRatioDrag
      this.bottomRatioDrag = undefined
    }
    if (this.bottomHeightDrag !== undefined) {
      this._bottomHeight = this.bottomHeightDrag
      this.bottomHeightDrag = undefined
    }
    if (this.topRatioDrag !== undefined) {
      this._topRatios = this.topRatioDrag
      this.topRatioDrag = undefined
    }
    if (this.topHeightDrag !== undefined) {
      this._topHeight = this.topHeightDrag
      this.topHeightDrag = undefined
    }
    try {
      const persistedRightStack = this._rightStack.filter(view => view !== 'design')
      const chatElsewhere = this.edgeZoneOf('chat') !== null || this._leftExtras.includes('chat') || this.isDetached('chat')
      const rightStack: readonly RightView[] = persistedRightStack.length
        ? persistedRightStack
        : (chatElsewhere ? [] : ['chat'])
      const rightRatios = persistedRightStack.length === this._rightStack.length
        ? this._rightRatios
        : (rightStack.length ? equalRatios(rightStack.length) : [])
      localStorage.setItem(key, JSON.stringify({
        version: 3,
        active: [...this.active, ...this.parked.values()],
        leftGroups: this._leftGroups,
        leftExtras: this._leftExtras,
        centerSplit: {
          orientation: this.centerSplitOrientation,
          ratio: this._centerSplitRatio,
          swapped: this.centerSplitSwapped,
        },
        rightStack,
        rightRatios,
        bottomHost: {
          panels: this._bottomPanels,
          ratios: this._bottomRatios,
          height: this._bottomHeight,
        },
        topHost: {
          panels: this._topPanels,
          ratios: this._topRatios,
          height: this._topHeight,
        },
      }))
    } catch {
      // Panel changes remain usable for this session.
    }
  }

  /** A right-docked panel shares the right sidebar with Chat (unless moved to top/bottom edge host). */
  isRight(id: PanelId) {
    if (this.edgeZoneOf(id) !== null) return false
    return this.panels.some(panel => panel.id === id && panel.side === 'right')
  }

  /** Whether a right sidebar view (Chat, Design, or a right-docked panel) is currently visible. */
  isRightVisible(view: RightView) {
    if (isDetachablePanelId(view) && this.isDetached(view)) return false
    return this.rightOpen && this._rightStack.includes(view)
  }

  /** All currently open `file:<docId>` panel IDs across left, right, top, bottom, and detached hosts. */
  get dockedFileIds(): readonly FilePanelId[] {
    const ids = new Set<FilePanelId>()
    for (const panel of this.panels) {
      if (isFilePanelId(panel.id) && (panel.visible || this._rightStack.includes(panel.id))) {
        ids.add(panel.id)
      }
    }
    for (const view of this._rightStack) {
      if (isFilePanelId(view)) ids.add(view)
    }
    for (const id of this._bottomPanels) {
      if (isFilePanelId(id)) ids.add(id)
    }
    for (const id of this._topPanels) {
      if (isFilePanelId(id)) ids.add(id)
    }
    for (const id of this._detachedPanels) {
      if (isFilePanelId(id)) ids.add(id)
    }
    return [...ids]
  }

  isFileDocked(docId: string): boolean {
    try {
      return this.dockedFileIds.includes(filePanelId(docId))
    } catch {
      return false
    }
  }

  private ensureFileDock(id: FilePanelId, side: DockSide): Dock {
    const existing = this.panels.find(panel => panel.id === id)
    if (existing) {
      if (!existing.visible) {
        this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: true } : panel)
      }
      return existing
    }
    const control = fileWidthControl(id)
    const dock: Dock = { id, side, width: control.defaultValue, visible: true }
    if (side === 'left') appearance.register(control)
    this.panels = [...this.panels, dock]
    return dock
  }

  private dropFileDock(id: FilePanelId) {
    const existing = this.panels.find(panel => panel.id === id)
    if (existing) {
      if (existing.side === 'left') appearance.unregister(fileWidthId(id))
      this.panels = this.panels.filter(panel => panel.id !== id)
    }
    if (this.drag?.id === id) this.drag = undefined
    this.pruneLeftGroups(id)
  }

  /** Docks, stacks, or detaches any vault file (`file:<docId>`) onto any of the 4 panel edges or a detached window. */
  dockFileToPanel(
    docId: string,
    target: FilePanelTarget,
    opts?: { stack?: boolean },
  ): FilePanelId {
    const id = filePanelId(docId)
    if (target === 'detached') {
      this.detachPanel(id)
      return id
    }
    if (target === 'top' || target === 'bottom') {
      this.ensureFileDock(id, 'right')
      this.dockToEdge(id, target)
      return id
    }
    if (target === 'left') {
      this.ensureFileDock(id, 'left')
      this.dockPanel(id, 'left')
      if (opts?.stack && this.visible('files') && !this.isRight('files') && this.edgeZoneOf('files') === null) {
        this.stackLeft(id, 'files', 'bottom')
      }
      return id
    }
    // target === 'right'
    this.ensureFileDock(id, 'right')
    if (opts?.stack) {
      this.stackRight(id, 'top', 'chat')
    } else {
      this.dockPanel(id, 'right')
    }
    return id
  }

  /** Closes a docked/detached `file:<docId>` panel from whichever host contains it. */
  closeFilePanel(docIdOrPanelId: string) {
    let id: FilePanelId
    try {
      id = isFilePanelId(docIdOrPanelId) ? docIdOrPanelId : filePanelId(docIdOrPanelId)
    } catch {
      return
    }
    this.removeFromEdgeWithoutHiding(id)
    if (this._rightStack.includes(id)) {
      this.removeFromRightStack(id, this._rightStack.length <= 1)
    }
    if (this._detachedPanels.includes(id)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
      this.detachedReturnZone.delete(id)
    }
    this.dropFileDock(id)
    this.persist()
  }

  /** Removes any stale `file:<docId>` panels whose documents no longer exist in the active vault. */
  pruneFilePanels(validDocIds: ReadonlySet<string>): readonly FilePanelId[] {
    const stale = this.dockedFileIds.filter(id => !validDocIds.has(filePanelDocId(id)))
    for (const id of stale) {
      this.closeFilePanel(id)
    }
    return stale
  }

  /** Right-side panels with an icon on the rail: every plugin panel, open file panels, Outline/Usage/Controls while open, Dictionary when enabled, and Citations when a document is open. */
  get railPanels() {
    return this.panels.filter(
      panel =>
        panel.side === 'right' &&
        this.edgeZoneOf(panel.id) === null &&
        (!isFilePanelId(panel.id) || panel.visible || this.isDetached(panel.id)) &&
        (panel.id !== 'outline' || panel.visible || this.isDetached(panel.id)) &&
        (panel.id !== 'usage' || panel.visible || this.isDetached(panel.id)) &&
        (panel.id !== 'controls' || panel.visible || this.isDetached(panel.id)) &&
        (panel.id !== 'dictionary' || this.dictionaryRail || panel.visible || this.isDetached(panel.id)) &&
        (panel.id !== 'citations' || this.citationsRail || panel.visible || this.isDetached(panel.id)),
    )
  }

  /** A right-side panel is visible while it is part of the open right sidebar stack, or docked in a top/bottom edge host. */
  visible(id: PanelId) {
    if (this.isDetached(id)) return false
    if (this.edgeZoneOf(id) !== null) return true
    if (this.isRight(id)) return this.rightOpen && this._rightStack.includes(id)
    if (this.leftCollapsed || (isFilePanelId(id) && this.hiddenLeft.includes(id))) return false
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
    const chatElsewhere = this.edgeZoneOf('chat') !== null || this._leftExtras.includes('chat') || this.isDetached('chat')
    this._rightStack = chatElsewhere ? [] : ['chat']
    this._rightRatios = chatElsewhere ? [] : [1]
    this.rightRatioDrag = undefined
    if (closeIfEmpty || chatElsewhere) this.rightOpen = false
  }

  /** Rail behaviour: an inactive view opens and switches; clicking the sole active view collapses the sidebar. */
  selectRight(view: RightView) {
    if (isDetachablePanelId(view) && this.isDetached(view)) return
    if (isFilePanelId(view)) {
      this.ensureFileDock(view, 'right')
      if (!this.isRight(view)) this.dock(view, 'right')
    } else if (isPanelId(view) && !this.isRight(view)) return
    if ((view === 'chat' || view === 'browser') && (this.edgeZoneOf(view) !== null || this._leftExtras.includes(view))) {
      this.removeFromEdgeWithoutHiding(view)
      this._leftExtras = this._leftExtras.filter(item => item !== view)
      this.pruneLeftGroups(view)
    }
    if (this.rightOpen && this._rightStack.length === 1 && this._rightStack[0] === view) {
      this.rightOpen = false
      return
    }
    if (view === 'outline' || view === 'dictionary' || view === 'citations' || view === 'usage' || view === 'controls' || isFilePanelId(view)) {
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
    if (isDetachablePanelId(view) && this.isDetached(view)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== view)
      this.detachedReturnZone.delete(view)
    }
    if (isFilePanelId(view)) {
      this.ensureFileDock(view, 'right')
      if (!this.isRight(view)) this.dock(view, 'right')
    } else if (isPanelId(view)) {
      if (!this.isRight(view)) this.dock(view, 'right')
    } else if (view !== 'design') {
      this.removeFromEdgeWithoutHiding(view)
      if (isLeftExtraId(view)) {
        this._leftExtras = this._leftExtras.filter(item => item !== view)
        this.pruneLeftGroups(view)
      }
      if (isWorkspaceTool(view) && this.leftTool === view) this.tool = null
    }
    if (view === 'outline' || view === 'dictionary' || view === 'citations' || view === 'usage' || view === 'controls') {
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
    if (isDetachablePanelId(view) && this.isDetached(view)) return
    if (isPanelId(view) && !this.isRight(view)) return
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
    if (isFilePanelId(view)) {
      this.dropFileDock(view)
    } else if (view === 'outline' || view === 'dictionary' || view === 'citations' || view === 'usage' || view === 'controls') {
      this.panels = this.panels.map(panel => panel.id === view ? { ...panel, visible: false } : panel)
    }
    this.persist()
  }

  /** Expands one right sidebar view to fill the full height, unstacking any siblings. */
  soloRightView(view: RightView) {
    if (isDetachablePanelId(view) && this.isDetached(view)) return
    if (isPanelId(view) && !this.isRight(view)) return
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
    return group.items.filter(item => this.leftSlotVisible(item)).length >= 2
  }

  /** Group all visible left hosts, including columns containing only Chat and Browser. */
  leftColumns(visibleLeftPanels: readonly Dock[], extras: readonly LeftExtraId[] = this._leftExtras): readonly LeftColumn[] {
    const slots = new Map<LeftSlotId, LeftSlot>()
    for (const panel of visibleLeftPanels) slots.set(panel.id, { kind: 'panel', panel })
    for (const id of extras) if (this.leftSlotVisible(id)) slots.set(id, { kind: id })
    // An unstacked tool has its own dedicated host beside the canvas.
    if (this.tool && this.toolStacked) slots.set('tools', { kind: 'tool', tool: this.tool })
    const columns: LeftColumn[] = []
    for (const id of slots.keys()) {
      const group = this.leftGroupOf(id)
      const anchor = group?.items[0]
      const weights = anchor && this.leftRatioDrag?.anchor === anchor ? this.leftRatioDrag.ratios : group?.ratios
      const items = group?.items ?? [id]
      const active = items.filter(item => slots.has(item))
      const entries = active.map(item => slots.get(item)!)
      for (const item of active) slots.delete(item)
      const primary = entries.find(slot => slot.kind === 'panel')?.panel
      columns.push({
        key: anchor ?? id,
        primaryId: primary?.id ?? 'tools',
        width: primary?.width ?? (active.includes('tools') ? this.toolWidth : 360),
        slotIds: active,
        slots: entries,
        ratios: normalizeRatios(active.map(item => weights?.[items.indexOf(item)] ?? 1), active.length),
        hasFiles: active.includes('files'),
        groupAnchor: anchor,
      })
    }
    return columns
  }

  /** Stack a panel, Chat, Browser, or a workspace tool above or below another left slot. */
  stackLeft(id: LeftSlotId, target: LeftSlotId, position: StackPosition = 'bottom') {
    if (id === target || (target !== 'tools' && this.panelZone(target) !== 'left')) return
    this.revealLeft(id)
    if (id !== 'tools') {
      if (this.panelZone(id) !== 'left') this.dockPanel(id, 'left')
      else if (isPanelId(id) && !this.visible(id)) this.show(id, true)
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

  // --- Bottom & Top Horizontal Panel Hosts ---

  private removeFromEdgeWithoutHiding(id: EdgeHostPanelId): boolean {
    let changed = false
    if (this._bottomPanels.includes(id)) {
      const remaining = this._bottomPanels.filter(item => item !== id)
      this._bottomPanels = remaining
      this._bottomRatios = remaining.length ? equalRatios(remaining.length) : []
      this.bottomRatioDrag = undefined
      changed = true
    }
    if (this._topPanels.includes(id)) {
      const remaining = this._topPanels.filter(item => item !== id)
      this._topPanels = remaining
      this._topRatios = remaining.length ? equalRatios(remaining.length) : []
      this.topRatioDrag = undefined
      changed = true
    }
    return changed
  }

  /** Docks any dockable panel into the Bottom or Top horizontal panel host. */
  dockToEdge(id: EdgeHostPanelId, edge: HorizontalHostZone, index?: number) {
    if (!isEdgeHostPanelId(id)) return
    if (this._detachedPanels.includes(id)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
      this.detachedReturnZone.delete(id)
    }
    this.removeFromEdgeWithoutHiding(id)
    if (isPanelId(id)) {
      if (isFilePanelId(id)) this.ensureFileDock(id, 'right')
      this.pruneLeftGroups(id)
      this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: true } : panel)
    } else if (isWorkspaceTool(id)) {
      if (this.leftTool === id) this.tool = null
    } else if (isLeftExtraId(id)) {
      this._leftExtras = this._leftExtras.filter(item => item !== id)
      this.pruneLeftGroups(id)
    }

    const current = edge === 'bottom' ? [...this._bottomPanels] : [...this._topPanels]
    while (current.length >= MAX_STACK_PANELS) {
      current.pop()
    }
    const insertAt = index === undefined
      ? current.length
      : Math.max(0, Math.min(current.length, Math.round(index)))
    current.splice(insertAt, 0, id)

    if (edge === 'bottom') {
      this._bottomPanels = current
      this._bottomRatios = equalRatios(current.length)
      this.bottomRatioDrag = undefined
    } else {
      this._topPanels = current
      this._topRatios = equalRatios(current.length)
      this.topRatioDrag = undefined
    }
    this.removeFromRightStack(id, false)
    this.persist()
  }

  /** Closes and removes a panel from the Bottom or Top horizontal panel host. */
  removeFromEdge(id: EdgeHostPanelId, edge?: HorizontalHostZone) {
    const actualEdge = edge ?? this.edgeZoneOf(id)
    if (!actualEdge) return
    const list = actualEdge === 'bottom' ? this._bottomPanels : this._topPanels
    if (!list.includes(id)) return
    const remaining = list.filter(item => item !== id)
    if (actualEdge === 'bottom') {
      this._bottomPanels = remaining
      this._bottomRatios = remaining.length ? equalRatios(remaining.length) : []
      this.bottomRatioDrag = undefined
    } else {
      this._topPanels = remaining
      this._topRatios = remaining.length ? equalRatios(remaining.length) : []
      this.topRatioDrag = undefined
    }
    if (isFilePanelId(id)) {
      this.dropFileDock(id)
    } else if (isPanelId(id)) {
      this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: false } : panel)
    }
    if (id === 'chat' && this._rightStack.length === 0) {
      this._rightStack = ['chat']
      this._rightRatios = [1]
      this.rightOpen = false
    }
    this.persist()
  }

  /** Reorders a panel left (-1) or right (+1) inside a Bottom or Top horizontal panel host. */
  moveInEdge(edge: HorizontalHostZone, id: EdgeHostPanelId, delta: -1 | 1) {
    const panels = edge === 'bottom' ? this._bottomPanels : this._topPanels
    const ratios = edge === 'bottom' ? this.bottomRatios : this.topRatios
    const index = panels.indexOf(id)
    const target = index + delta
    if (index < 0 || target < 0 || target >= panels.length) return
    const nextPanels = [...panels]
    const nextRatios = [...ratios]
    ;[nextPanels[index], nextPanels[target]] = [nextPanels[target], nextPanels[index]]
    ;[nextRatios[index], nextRatios[target]] = [nextRatios[target], nextRatios[index]]
    if (edge === 'bottom') {
      this._bottomPanels = nextPanels
      this._bottomRatios = nextRatios
      this.bottomRatioDrag = undefined
    } else {
      this._topPanels = nextPanels
      this._topRatios = nextRatios
      this.topRatioDrag = undefined
    }
    this.persist()
  }

  /** Adjusts the horizontal width ratio between two adjacent panels in the Bottom or Top host. */
  setEdgeSplitRatio(edge: HorizontalHostZone, dividerIndex: number, targetFirstShare: number, persist = true) {
    const current = edge === 'bottom' ? this.bottomRatios : this.topRatios
    if (current.length < 2) return
    const next = adjustAdjacentRatios(current, dividerIndex, targetFirstShare)
    if (edge === 'bottom') {
      if (!persist) {
        this.bottomRatioDrag = next
        return
      }
      this._bottomRatios = next
      this.bottomRatioDrag = undefined
    } else {
      if (!persist) {
        this.topRatioDrag = next
        return
      }
      this._topRatios = next
      this.topRatioDrag = undefined
    }
    this.persist()
  }

  /** Resets horizontal widths inside the Bottom or Top panel host to equal shares. */
  resetEdgeSplitRatios(edge: HorizontalHostZone) {
    const panels = edge === 'bottom' ? this._bottomPanels : this._topPanels
    if (panels.length <= 1) return
    if (edge === 'bottom') {
      this._bottomRatios = equalRatios(panels.length)
      this.bottomRatioDrag = undefined
    } else {
      this._topRatios = equalRatios(panels.length)
      this.topRatioDrag = undefined
    }
    this.persist()
  }

  /** Resizes the Bottom or Top panel host height (clamped to 180px..55% of viewport). */
  setEdgeHeight(edge: HorizontalHostZone, height: number, viewportHeight?: number, persist = true) {
    const fallback = edge === 'bottom' ? DEFAULT_BOTTOM_HOST_HEIGHT : DEFAULT_TOP_HOST_HEIGHT
    const clamped = clampEdgeHostHeight(height, viewportHeight, fallback)
    if (edge === 'bottom') {
      if (!persist) {
        this.bottomHeightDrag = clamped
        return
      }
      this._bottomHeight = clamped
      this.bottomHeightDrag = undefined
    } else {
      if (!persist) {
        this.topHeightDrag = clamped
        return
      }
      this._topHeight = clamped
      this.topHeightDrag = undefined
    }
    this.persist()
  }

  /** Resets the Bottom or Top panel host height to its default. */
  resetEdgeHeight(edge: HorizontalHostZone) {
    this.setEdgeHeight(
      edge,
      edge === 'bottom' ? DEFAULT_BOTTOM_HOST_HEIGHT : DEFAULT_TOP_HOST_HEIGHT,
      undefined,
      true,
    )
  }

  /** Removes Chat or Browser from the extra left dock host. */
  removeLeftExtra(id: LeftExtraId) {
    if (!this._leftExtras.includes(id)) return
    this._leftExtras = this._leftExtras.filter(item => item !== id)
    this.pruneLeftGroups(id)
    if (id === 'chat' && this._rightStack.length === 0) {
      this._rightStack = ['chat']
      this._rightRatios = [1]
      this.rightOpen = false
    }
    this.persist()
  }

  /** Removes Browser from whichever panel host (left, right, top, bottom) currently contains it. */
  closeBrowserPanel() {
    const edge = this.edgeZoneOf('browser')
    if (edge) this.removeFromEdge('browser', edge)
    if (this._leftExtras.includes('browser')) this.removeLeftExtra('browser')
    if (this._rightStack.includes('browser')) this.closeRightView('browser')
  }

  /** Unified 4-edge docking entry point for ANY dockable panel (left, right, bottom, top). */
  dockPanel(id: EdgeHostPanelId, zone: HostZone) {
    if (!isEdgeHostPanelId(id)) return
    if (zone === 'bottom' || zone === 'top') {
      this.dockToEdge(id, zone)
      return
    }
    if (this._detachedPanels.includes(id)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
      this.detachedReturnZone.delete(id)
    }
    if (zone === 'left') {
      this.removeFromEdgeWithoutHiding(id)
      if (isPanelId(id)) {
        if (isFilePanelId(id)) this.ensureFileDock(id, 'left')
        this.dock(id, 'left')
        this.show(id, true)
        return
      }
      if (isWorkspaceTool(id)) {
        if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
        this.tool = id
        this.persist()
        return
      }
      if (isLeftExtraId(id)) {
        this.revealLeft(id)
        this.pruneLeftGroups(id)
        // Claim the new host before the right stack considers its fallback to Chat.
        if (!this._leftExtras.includes(id)) this._leftExtras = [...this._leftExtras, id]
        this.removeFromRightStack(id, false)
        this.persist()
        return
      }
      return
    }
    // zone === 'right'
    this.removeFromEdgeWithoutHiding(id)
    if (isPanelId(id)) {
      if (isFilePanelId(id)) this.ensureFileDock(id, 'right')
      this.dock(id, 'right')
      this.selectRight(id)
      return
    }
    if (isWorkspaceTool(id) && this.leftTool === id) {
      this.tool = null
    }
    if (isLeftExtraId(id)) {
      this._leftExtras = this._leftExtras.filter(item => item !== id)
      this.pruneLeftGroups(id)
    }
    this.selectRight(id)
    this.persist()
  }

  // --- Detached Multi-Monitor OS Windows ---

  /** Marks a panel as popped out into its own native Electron window and removes it from main-window docks. */
  detachPanel(id: DetachablePanelId) {
    if (!isDetachablePanelId(id)) return
    if (isFilePanelId(id) && !this.panels.some(panel => panel.id === id)) {
      this.ensureFileDock(id, 'right')
    }
    if (!this._detachedPanels.includes(id)) {
      const currentZone = this.panelZone(id)
      const fallbackZone: HostZone =
        currentZone && currentZone !== 'detached'
          ? currentZone
          : id === 'files' || id === 'usage' || id === 'controls' || isWorkspaceTool(id)
            ? 'left'
            : id === 'browser'
              ? 'bottom'
              : 'right'
      this.detachedReturnZone.set(id, fallbackZone)
      this._detachedPanels = [...this._detachedPanels, id]
    }
    this.removeFromEdgeWithoutHiding(id)
    if (isPanelId(id)) {
      this.pruneLeftGroups(id)
      if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
    } else if (isWorkspaceTool(id)) {
      if (this.leftTool === id) this.tool = null
      if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
    } else if (isLeftExtraId(id)) {
      this._leftExtras = this._leftExtras.filter(item => item !== id)
      this.pruneLeftGroups(id)
      if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
    }
    this.persist()
  }

  /** Restores a detached panel cleanly back into its previous (or requested) main-window host zone. */
  dockBack(id: DetachablePanelId, targetZone?: HostZone) {
    if (!isDetachablePanelId(id)) return
    const wasDetached = this._detachedPanels.includes(id)
    const remembered = this.detachedReturnZone.get(id)
    this.detachedReturnZone.delete(id)
    if (wasDetached) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
    }
    const zone: HostZone = targetZone ?? remembered ?? (
      id === 'files' || id === 'usage' || id === 'controls' || isWorkspaceTool(id)
        ? 'left'
        : id === 'browser'
          ? 'bottom'
          : 'right'
    )
    this.dockPanel(id, zone)
  }

  /** Reconciles detached panel IDs with Electron main's authoritative open-window list. */
  syncDetachedPanels(ids: readonly DetachablePanelId[]) {
    const valid = [...new Set(ids.filter(isDetachablePanelId))]
    const prev = this._detachedPanels
    // Panels that were detached and disappeared from Electron's list dock back cleanly.
    const removed = prev.filter(id => !valid.includes(id))
    for (const id of valid) {
      if (!prev.includes(id)) {
        this.detachPanel(id)
      }
    }
    for (const id of removed) {
      this.dockBack(id)
    }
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
    this.removeFromEdgeWithoutHiding(id)
    if (this._detachedPanels.includes(id)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
      this.detachedReturnZone.delete(id)
    }
    // The sidebar falls back to Chat (or remaining stacked views) instead of showing an empty view.
    if (this._rightStack.includes(id)) this.removeFromRightStack(id, false)
  }

  show(id: PanelId, visible: boolean) {
    if (isFilePanelId(id) && !visible) {
      this.closeFilePanel(id)
      return
    }
    if (this.edgeZoneOf(id) !== null) {
      if (!visible) this.removeFromEdge(id)
      return
    }
    if (this.isRight(id)) {
      if (visible) {
        if (!this.visible(id)) this.selectRight(id)
        return
      }
      if (this._rightStack.includes(id)) {
        this.closeRightView(id)
        return
      }
      // Closing Outline, Dictionary, Citations, Usage, or Controls also updates its visible flag; plugin panels stay on the rail while their plugin runs.
      if (id === 'outline' || id === 'dictionary' || id === 'citations' || id === 'usage' || id === 'controls') {
        this.panels = this.panels.map(panel => panel.id === id ? { ...panel, visible: false } : panel)
      }
      this.persist()
      return
    }
    if (visible) {
      if (this.leftCollapsed) {
        this.selectLeft(id)
        return
      }
      this.revealLeft(id)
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

  dock(id: PanelId, side: HostZone, target?: PanelId, after = false) {
    if (side === 'bottom' || side === 'top') {
      this.dockToEdge(id, side)
      return
    }
    if (isFilePanelId(id) && !this.panels.some(panel => panel.id === id)) {
      this.ensureFileDock(id, side)
    }
    const panel = this.panels.find(panel => panel.id === id)
    if (!panel || target === id) return
    this.removeFromEdgeWithoutHiding(id)
    if (this._detachedPanels.includes(id)) {
      this._detachedPanels = this._detachedPanels.filter(item => item !== id)
      this.detachedReturnZone.delete(id)
    }
    const next = this.panels.filter(panel => panel.id !== id)
    const index = target ? next.findIndex(panel => panel.id === target && panel.side === side) : -1
    next.splice(index < 0 ? (side === 'left' ? 0 : next.length) : index + Number(after), 0, { ...panel, side })
    if (this.drag?.id === id) this.drag = undefined
    if (panel.side !== side && side === 'left') {
      if (isPluginPanel(id)) appearance.register(pluginWidthControl(id))
      else if (isFilePanelId(id)) appearance.register(fileWidthControl(id))
      else if (id === 'outline' || id === 'dictionary' || id === 'citations' || id === 'usage' || id === 'controls') appearance.register(builtinDockWidthControl(id))
    }
    this.panels = next
    if (panel.side !== side && side === 'right') {
      if (isPluginPanel(id)) appearance.unregister(pluginWidthId(id))
      else if (isFilePanelId(id)) appearance.unregister(fileWidthId(id))
      else if (id === 'outline' || id === 'dictionary' || id === 'citations' || id === 'usage' || id === 'controls') appearance.unregister(widthId(id))
    }
    // Moving into a column or onto the other side removes any stale left stack membership.
    this.pruneLeftGroups(id)
    if (side === 'left' && this._rightStack.includes(id)) {
      this.removeFromRightStack(id, false)
    }
    this.persist()
  }

  move(id: PanelId, side: HostZone) {
    this.dock(id, side)
  }
}

export const layout = new WorkspaceLayout()
