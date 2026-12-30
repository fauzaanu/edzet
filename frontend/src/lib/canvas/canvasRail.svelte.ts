/**
 * Reactive bridge between the mounted CanvasWorkspace and the Contextual Left Tool Rail
 * (`Masthead.svelte`) + docked `CanvasOptionsPanel.svelte`.
 *
 * Replaces the old floating CanvasToolbar pill bar so canvas tools live cleanly
 * in the left vertical rail and tool/selection options live in a docked panel.
 */
import type { AutoFlowMode } from './autoflow'
import type {
  ArrowHead,
  BackgroundKind,
  CanvasObject,
  ConnectorRouting,
  FrameObject,
  NoteColor,
  ShapeKind,
  ShapePaletteKey,
  ToolKind,
} from './types'

export interface CanvasRailState {
  activeTool: ToolKind
  readOnly: boolean
  dark: boolean
  canUndo: boolean
  canRedo: boolean
  background: BackgroundKind
  showInspector: boolean
  showObjectList: boolean
  penColor: string
  penWidth: number
  noteColor: NoteColor
  shapeKind: ShapeKind
  shapePalette: ShapePaletteKey
  connectorRouting: ConnectorRouting
  connectorEndArrow: ArrowHead
  selectedObjects: readonly CanvasObject[]
  frames: readonly FrameObject[]
  selectedCount: number
  hasTextSelection: boolean
  canFixImageRatio: boolean
  imageRatioLocked: boolean
  animateConnectors: boolean
  canAutoFlow: boolean
  autoFlowSelection: boolean
  mediaVersion: number
}

export interface CanvasRailActions {
  selectTool: (tool: ToolKind) => void
  openInsert: () => void
  undo: () => void
  redo: () => void
  setBackground: (bg: BackgroundKind) => void
  toggleInspector: () => void
  toggleObjectList: () => void
  openExport: () => void
  setPenColor: (color: string) => void
  setPenWidth: (width: number) => void
  setNoteColor: (color: NoteColor) => void
  setShapeKind: (kind: ShapeKind) => void
  setShapePalette: (palette: ShapePaletteKey) => void
  setConnectorRouting: (routing: ConnectorRouting) => void
  setConnectorEndArrow: (arrow: ArrowHead) => void
  setTextStyle: (patch: { fontSize?: number; fontFamily?: string }) => void
  toggleLock: () => void
  duplicate: () => void
  reorder: (action: 'front' | 'back' | 'forward' | 'backward') => void
  attachFrame: (frameId: string | null) => void
  groupFrame: () => void
  deleteSelection: () => void
  inspectCard: () => void
  openCard: () => void
  toggleImageRatio: () => void
  toggleAnimateConnectors: () => void
  autoFlow: (mode: AutoFlowMode) => void
  insertImage: (assetPath: string, alt: string) => void
  uploadImage: (file: File) => void | Promise<void>
}

const BG_CYCLE: readonly BackgroundKind[] = ['dots', 'grid', 'plain']

class CanvasRailBridge {
  private ownerToken: symbol | null = null
  private actions: CanvasRailActions | null = null

  active = $state(false)
  activeTool = $state<ToolKind>('select')
  readOnly = $state(false)
  dark = $state(false)
  canUndo = $state(false)
  canRedo = $state(false)
  background = $state<BackgroundKind>('dots')
  showInspector = $state(false)
  showObjectList = $state(false)
  penColor = $state('#1b1d21')
  penWidth = $state(3.5)
  noteColor = $state<NoteColor>('yellow')
  shapeKind = $state<ShapeKind>('rounded')
  shapePalette = $state<ShapePaletteKey>('blue')
  connectorRouting = $state<ConnectorRouting>('curved')
  connectorEndArrow = $state<ArrowHead>('arrow')
  selectedObjects = $state.raw<readonly CanvasObject[]>([])
  frames = $state.raw<readonly FrameObject[]>([])
  selectedCount = $state(0)
  hasTextSelection = $state(false)
  canFixImageRatio = $state(false)
  imageRatioLocked = $state(false)
  animateConnectors = $state(true)
  canAutoFlow = $state(false)
  autoFlowSelection = $state(false)
  mediaVersion = $state(0)

  mount(token: symbol, actions: CanvasRailActions) {
    this.ownerToken = token
    this.actions = actions
    this.active = true
  }

  sync(token: symbol, state: CanvasRailState) {
    if (this.ownerToken !== token) return
    this.activeTool = state.activeTool
    this.readOnly = state.readOnly
    this.dark = state.dark
    this.canUndo = state.canUndo
    this.canRedo = state.canRedo
    this.background = state.background
    this.showInspector = state.showInspector
    this.showObjectList = state.showObjectList
    this.penColor = state.penColor
    this.penWidth = state.penWidth
    this.noteColor = state.noteColor
    this.shapeKind = state.shapeKind
    this.shapePalette = state.shapePalette
    this.connectorRouting = state.connectorRouting
    this.connectorEndArrow = state.connectorEndArrow
    this.selectedObjects = state.selectedObjects
    this.frames = state.frames
    this.selectedCount = state.selectedCount
    this.hasTextSelection = state.hasTextSelection
    this.canFixImageRatio = state.canFixImageRatio
    this.imageRatioLocked = state.imageRatioLocked
    this.animateConnectors = state.animateConnectors
    this.canAutoFlow = state.canAutoFlow
    this.autoFlowSelection = state.autoFlowSelection
    this.mediaVersion = state.mediaVersion
  }

  unmount(token: symbol) {
    if (this.ownerToken !== token) return
    this.ownerToken = null
    this.actions = null
    this.active = false
    this.activeTool = 'select'
    this.readOnly = false
    this.canUndo = false
    this.canRedo = false
    this.background = 'dots'
    this.showInspector = false
    this.showObjectList = false
    this.selectedObjects = []
    this.frames = []
    this.selectedCount = 0
    this.hasTextSelection = false
    this.canFixImageRatio = false
    this.imageRatioLocked = false
    this.canAutoFlow = false
    this.autoFlowSelection = false
  }

  selectTool(tool: ToolKind) { this.actions?.selectTool(tool) }
  openInsert() { this.actions?.openInsert() }
  undo() { this.actions?.undo() }
  redo() { this.actions?.redo() }
  setBackground(bg: BackgroundKind) { this.actions?.setBackground(bg) }
  cycleBackground() {
    if (this.readOnly || !this.actions) return
    const idx = BG_CYCLE.indexOf(this.background)
    this.actions.setBackground(BG_CYCLE[(idx + 1) % BG_CYCLE.length])
  }
  toggleInspector() { this.actions?.toggleInspector() }
  toggleObjectList() { this.actions?.toggleObjectList() }
  openExport() { this.actions?.openExport() }
  setPenColor(color: string) { this.actions?.setPenColor(color) }
  setPenWidth(width: number) { this.actions?.setPenWidth(width) }
  setNoteColor(color: NoteColor) { this.actions?.setNoteColor(color) }
  setShapeKind(kind: ShapeKind) { this.actions?.setShapeKind(kind) }
  setShapePalette(palette: ShapePaletteKey) { this.actions?.setShapePalette(palette) }
  setConnectorRouting(routing: ConnectorRouting) { this.actions?.setConnectorRouting(routing) }
  setConnectorEndArrow(arrow: ArrowHead) { this.actions?.setConnectorEndArrow(arrow) }
  setTextStyle(patch: { fontSize?: number; fontFamily?: string }) { this.actions?.setTextStyle(patch) }
  toggleLock() { this.actions?.toggleLock() }
  duplicate() { this.actions?.duplicate() }
  reorder(action: 'front' | 'back' | 'forward' | 'backward') { this.actions?.reorder(action) }
  attachFrame(frameId: string | null) { this.actions?.attachFrame(frameId) }
  groupFrame() { this.actions?.groupFrame() }
  deleteSelection() { this.actions?.deleteSelection() }
  inspectCard() { this.actions?.inspectCard() }
  openCard() { this.actions?.openCard() }
  toggleImageRatio() { this.actions?.toggleImageRatio() }
  toggleAnimateConnectors() { this.actions?.toggleAnimateConnectors() }
  autoFlow(mode: AutoFlowMode) { this.actions?.autoFlow(mode) }
  insertImage(assetPath: string, alt: string) { this.actions?.insertImage(assetPath, alt) }
  uploadImage(file: File) { return this.actions?.uploadImage(file) }
}

export const canvasRail = new CanvasRailBridge()
