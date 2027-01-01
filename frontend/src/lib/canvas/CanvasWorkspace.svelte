<script lang="ts">
  import { Button, FileInput, Input, Textarea } from '../ui'
  import {
    ArrowDown,
    ArrowDownToLine,
    ArrowUp,
    ArrowUpToLine,
    Bold,
    CheckCheck,
    Clock,
    Copy,
    Download,
    ExternalLink,
    Eye,
    Focus,
    Frame,
    Globe,
    Heading3,
    House,
    ImagePlus,
    Italic,
    Layers,
    LayoutGrid,
    Link2,
    List,
    ListChecks,
    Loader,
    Lock,
    LockOpen,
    Maximize2,
    Minus,
    Pencil,
    Plus,
    Ratio,
    RefreshCw,
    StickyNote,
    Trash,
    TriangleExclamationPoint,
    Type,
    X,
  } from '@lucide/svelte'
  import { onDestroy, onMount, tick, untrack } from 'svelte'
  import * as WorkspaceService from '../../../bindings/edzet/internal/desktop/workspaceservice'
  import Modal from '../components/Modal.svelte'
  import { isMac } from '../components/ContextMenu.svelte'
  import { Clipboard } from '../core/runtime'
  import { copyCanvasObjects, pasteCanvasObjects, readCanvasObjects } from './clipboard'
  import { captureCanvasSnapshot } from './exportSnapshot'
  import { onWorkspaceChanged } from '../api/workspace'
  import { writing } from '../api/writing'
  import { errorCode, errorMessage } from '../api/errors'
  import { focusUnlessInChat } from '../ai/chatFocus'
  import { BROWSER_COMMAND_EVENT } from '../browser/feature.svelte'
  import { encodeMediaPath, mediaKind as detectMediaKind } from '../media'
  import { browserStore } from '../stores/browser.svelte'
  import { contextMenu, type MenuEntry } from '../stores/contextMenu.svelte'
  import { editor } from '../stores/editor.svelte'
  import {
    CanvasLoadError,
    getCanvas,
    flushCanvas,
    saveCanvas,
    type DesktopCardPreview,
  } from './api'
  import CanvasCardOverlay, { type CardImageMetrics } from './CanvasCardOverlay.svelte'
  import CanvasExportModal from './CanvasExportModal.svelte'
  import CanvasInsertModal, { type InsertCardPayload, type InsertTab } from './CanvasInsertModal.svelte'
  import CanvasInspector from './CanvasInspector.svelte'
  import CanvasMediaViewer from './CanvasMediaViewer.svelte'
  import CanvasObjectList from './CanvasObjectList.svelte'
  import CanvasRichTextOverlay from './CanvasRichTextOverlay.svelte'
  import { toggleMarkdownTask } from './richText'
  import {
    canvasStatus,
    loadCanvasCamera,
    saveCanvasCamera,
  } from './canvasStatus.svelte'
  import { canvasRail } from './canvasRail.svelte'
  import {
    computeAutoFlowLayout,
    resolveCanvasLocks,
    computeBatchPlacement,
    type AutoFlowMode,
  } from './autoflow'
  import { createEmptyScene, generateObjectId, isSafeCardUrl } from './codec'
  import {
    attachConnectorEnd,
    buildObjectMap,
    clamp,
    clampCoord,
    clampDim,
    computeConnectorBounds,
    computeSceneBounds,
    connectorControlPoints,
    connectorIntersectsRect,
    detachConnectorsForDeleted,
    expandWithFrameMembers,
    fitBounds,
    fitCardToImageRatio,
    getObjectBounds,
    getObjectAnchors,
    getResizeHandles,
    getViewportWorldRect,
    hitTestObject,
    homeCamera,
    isPureImageMediaCard,
    isThaanaText,
    normalizeStrokePoints,
    recomputeAttachedConnectors,
    rectsIntersect,
    resizeCardWithImageRatio,
    resizeGroup,
    resizeObject,
    screenToWorld,
    strokeIntersectsSegment,
    worldToScreen,
    zoomCameraAt,
  } from './geometry'
  import { pointerSamples, pointerTransition, selectHit, type GestureState, type Selection } from './gestureMachine'
  import { CanvasHistory, type HistoryMark } from './history'
  import {
    renderCanvas,
    partitionCanvasLayers,
    paintIntermediateLayers,
    type ActiveConnectorPreview,
    type ActiveStrokePreview,
    type SnappedAnchorOverlay,
  } from './renderer'
  import { SpatialIndex } from './spatial'
  import {
    AUTO_INK,
    LIGHT_CANVAS_THEME,
    NOTE_PALETTE,
    SHAPE_PALETTE,
    resolveCanvasThemeFromElement,
    resolveNoteSwatch,
    resolveShapeSwatch,
    type ArrowHead,
    type BackgroundKind,
    type CameraState,
    type CanvasObject,
    type CanvasScene,
    type CanvasTheme,
    type CardObject,
    type CardTarget,
    type ConnectorEnd,
    type ConnectorObject,
    type ConnectorRouting,
    type ConnectorSide,
    type FrameObject,
    type HandleKind,
    type NoteColor,
    type NoteObject,
    type Point,
    type ReadOnlyReason,
    type Rect,
    type ShapeKind,
    type ShapeObject,
    type ShapePaletteKey,
    type StrokeObject,
    type TextObject,
    type ToolKind,
  } from './types'

  interface OpenLinkAction {
    cardKind: 'design' | 'presentation' | 'document' | 'spreadsheet'
    docId: string
    slideId?: string
    headingSlug?: string
    headingText?: string
    sheetName?: string
    rangeRef?: string
    chartId?: string
  }

  interface Props {
    documentId: string
    title?: string
    listedVersion?: number
    vaultPath?: string
    mediaVersion?: number
    readOnly?: boolean
    standalone?: boolean
    onstatuschange?: (status: { dirty: boolean; saving: boolean; error: string; conflict: boolean }) => void
    onhistory?: () => void
    onexport?: () => void
    onexported?: (file: { path: string; filename: string }) => void
    onopenlink?: (action: OpenLinkAction) => void
    onimported?: (docId: string) => void
  }

  let {
    documentId,
    title = '',
    listedVersion,
    vaultPath = '',
    mediaVersion = 0,
    readOnly = false,
    standalone = false,
    onstatuschange,
    onhistory,
    onexport,
    onexported,
    onopenlink,
    onimported,
  }: Props = $props()

  const LOD_ZOOM_THRESHOLD = 0.35

  // Scene & persistence state
  let scene = $state.raw<CanvasScene>(createEmptyScene())
  let sceneRevision = $state(0)
  let version = $state(0)
  let lastSavedVersion = $state(0)
  let projectId = $state('')
  let folderId = $state<string | null>(null)
  let boardTitle = $state('')
  let lifecycle = $state<'loading' | 'ready' | 'failed' | 'recovering'>('loading')
  let loadedDocId = $state('')
  const loaded = $derived(lifecycle === 'ready' && loadedDocId === documentId)
  let rawBody = $state('')
  let rawOpen = $state(false)
  let rawError = $state('')
  let loadError = $state('')
  let boardReadOnly = $state(false)
  let readOnlyReason = $state<ReadOnlyReason>('')

  let dirty = $state(false)
  let saving = $state(false)
  let saveError = $state('')
  let flushError = $state('')
  let flushFailureSeq = 0

  // A failure event can overtake the response to the RPC that caused it.
  function applyFlushStatus(message: string | undefined, requestedAt: number) {
    if (requestedAt === flushFailureSeq) flushError = message ?? ''
  }
  let conflict = $state(false)
  let editSeq = 0

  const history = new CanvasHistory(100)
  let canUndo = $state(false)
  let canRedo = $state(false)

  // Local camera & viewport state (never dirties the board)
  let camera = $state<CameraState>(homeCamera())
  let viewportWidth = $state(960)
  let viewportHeight = $state(640)
  let dpr = $state(1)

  // Theme state synced from .app computed CSS custom properties
  let isDark = $state(false)
  let canvasTheme = $state.raw<CanvasTheme>(LIGHT_CANVAS_THEME)

  // Interaction & tool state
  let activeTool = $state<ToolKind>('select')
  let spacePanning = $state(false)
  let penColor = $state<string>(AUTO_INK)
  let penWidth = $state(3.5)
  let noteColor = $state<NoteColor>('yellow')
  let shapeKind = $state<ShapeKind>('rounded')
  let shapePalette = $state<ShapePaletteKey>('blue')
  let connectorRouting = $state<ConnectorRouting>('curved')
  let connectorEndArrow = $state<ArrowHead>('arrow')

  let selectedIds = $state.raw<Set<string>>(new Set())
  let focusedId = $state<string | null>(null)
  let hoveredId = $state<string | null>(null)
  let hoveredConnectorId = $state<string | null>(null)
  let dropTargetId = $state<string | null>(null)
  let draggingIds = $state.raw<Set<string>>(new Set())
  let prefersReducedMotion = $state(false)
  let pageHidden = $state(false)

  // Inline text editing state
  let editingId = $state<string | null>(null)
  let editText = $state('')
  let creation: { mark: HistoryMark; prior: Selection } | null = null
  let multilineEditor = $state<HTMLTextAreaElement>()
  let singlelineEditor = $state<HTMLInputElement>()
  const editInputEl = $derived(multilineEditor ?? singlelineEditor)
  let inlineUploadInputEl = $state<HTMLInputElement>()
  let inlineUploadTargetId: string | null = null
  let editBeforeScene: CanvasScene | null = null

  // Measured natural heights for rich notes/text blocks (world CSS px, zoom-independent)
  const measuredHeights = new Map<string, number>()

  // Ambient connector animation loop state (kept non-reactive to avoid Svelte churn)
  let animationTimeMs: number | undefined = undefined
  let animRafId = 0
  let lastAnimDrawMs = 0

  // Panels & modals
  let showObjectList = $state(false)
  let showInspector = $state(false)
  let showInsertModal = $state(false)
  let insertModalMode = $state<'insert' | 'relink'>('insert')
  let insertModalInitialTab = $state<InsertTab>('document')
  let relinkCardId = $state<string | null>(null)
  let showExportModal = $state(false)
  let mediaViewerState = $state<{
    open: boolean
    mediaKind: 'image' | 'audio' | 'video'
    title: string
    filename: string
    mediaUrl: string
    posterUrl?: string
    sizeBytes?: number
  }>({
    open: false,
    mediaKind: 'image',
    title: '',
    filename: '',
    mediaUrl: '',
  })

  // Live card previews & natural image dimensions reported by CanvasCardOverlay
  let cardPreviews = $state.raw<Map<string, DesktopCardPreview>>(new Map())
  let cardImageMetrics = $state.raw<Map<string, CardImageMetrics>>(new Map())
  const pendingRatioSnapIds = new Set<string>()
  const pendingInitialImageFitIds = new Set<string>()
  const lodImageBySrc = new Map<string, HTMLImageElement | 'loading' | 'error'>()
  let lastLodCacheKey = ''
  let cardOverlayRef = $state<ReturnType<typeof CanvasCardOverlay> | null>(null)
  const panelTopOffset = 14

  // Live accessibility status message
  let liveAnnouncement = $state('')
  let announceTimer: ReturnType<typeof setTimeout> | undefined
  let workspaceError = $state('')
  let workspaceErrorTimer: ReturnType<typeof setTimeout> | undefined

  function showWorkspaceError(message: string) {
    workspaceError = message
    clearTimeout(workspaceErrorTimer)
    workspaceErrorTimer = setTimeout(() => {
      workspaceError = ''
    }, 8000)
  }

  function dismissWorkspaceError() {
    clearTimeout(workspaceErrorTimer)
    workspaceError = ''
  }

  // DOM refs
  let rootEl = $state<HTMLDivElement | null>(null)
  let stageEl = $state<HTMLDivElement | null>(null)
  let canvasEl = $state<HTMLCanvasElement | null>(null)
  let middleHost: HTMLDivElement
  let fgCanvasEl = $state<HTMLCanvasElement | null>(null)

  // Transient pointer gesture state (kept non-reactive for 60/120fps drawing)
  let marqueeRect = $state.raw<Rect | null>(null)
  let activeStroke: ActiveStrokePreview | null = null
  let activeConnector: ActiveConnectorPreview | null = null
  let snappedAnchor: SnappedAnchorOverlay | null = null
  let eraserTrail: Point[] | null = null

  let gesture: GestureState | null = null
  let captureOwner: Element | null = null
  let gestureActive = $state(false)
  let rafId = 0

  function beginGesture(next: GestureState, target: Element | null = stageEl) {
    cancelCameraAnimation()
    gesture = next
    captureOwner = target
    gestureActive = true
    try {
      target?.setPointerCapture(next.pointerId)
    } catch {
      // Window listeners still track the gesture if the host refuses capture.
    }
  }

  let cameraAnimRaf = 0
  let saveTimer: ReturnType<typeof setTimeout> | undefined
  let cameraTimer: ReturnType<typeof setTimeout> | undefined
  let pendingSave: Promise<boolean> | null = null
  let loadSeq = 0
  let destroyed = false

  // Ready promise for exported ready() method
  let readyResolve: (() => void) | null = null
  let readyPromise = new Promise<void>(resolve => { readyResolve = resolve })

  // Immutable snapshots share grid cells throughout an active drag.
  const spatialIndex = new SpatialIndex(256)

  const effectiveReadOnly = $derived(Boolean(!loaded || readOnly || boardReadOnly || conflict))
  const effectiveTool = $derived<ToolKind>(spacePanning ? 'hand' : activeTool)

  const objectMap = $derived.by(() => {
    void sceneRevision
    return buildObjectMap(scene.objects)
  })

  const locks = $derived(resolveCanvasLocks(scene.objects))

  function canMutate(id: string) {
    return !effectiveReadOnly && objectMap.has(id) && !locks.has(id)
  }

  const frames = $derived.by(() => {
    void sceneRevision
    return scene.objects.filter((o): o is FrameObject => o.type === 'frame')
  })

  const selectedObjects = $derived.by(() => {
    void sceneRevision
    if (selectedIds.size === 0) return []
    const out: CanvasObject[] = []
    for (const id of selectedIds) {
      const obj = objectMap.get(id)
      if (obj) out.push(obj)
    }
    return out
  })

  const selectedCard = $derived.by((): CardObject | null => {
    if (selectedObjects.length !== 1) return null
    const obj = selectedObjects[0]
    return obj.type === 'card' ? obj : null
  })

  function isImageCard(card: CardObject, preview?: DesktopCardPreview): boolean {
    if (card.cardKind === 'media') {
      return isPureImageMediaCard(card, preview?.media?.mediaKind)
    }
    if (card.cardKind === 'url' || card.cardKind === 'browser') {
      return Boolean(
        card.target?.snapshotAsset ||
        preview?.browser?.snapshotUrl ||
        preview?.url?.snapshotUrl,
      )
    }
    return false
  }

  function resolveLodCardImages(): Map<string, HTMLImageElement> | undefined {
    if (camera.zoom >= LOD_ZOOM_THRESHOLD || typeof Image === 'undefined') return undefined
    const cacheKey = `${vaultPath}:${mediaVersion}`
    if (lastLodCacheKey !== cacheKey) {
      lodImageBySrc.clear()
      lastLodCacheKey = cacheKey
    }
    const map = new Map<string, HTMLImageElement>()
    for (const obj of scene.objects) {
      if (obj.type !== 'card') continue
      const preview = cardPreviews.get(obj.id)
      if (!isPureImageMediaCard(obj, preview?.media?.mediaKind)) continue
      const base =
        preview?.media?.mediaUrl ||
        (obj.asset ? `/edzet-media/${encodeMediaPath(obj.asset)}` : '')
      if (!base) continue
      const src = mediaVersion > 0 ? `${base}${base.includes('?') ? '&' : '?'}v=${mediaVersion}` : base
      const cached = lodImageBySrc.get(src)
      if (cached instanceof HTMLImageElement) {
        if (cached.complete && cached.naturalWidth > 0) map.set(obj.id, cached)
        continue
      }
      if (cached === 'loading' || cached === 'error') continue
      lodImageBySrc.set(src, 'loading')
      const img = new Image()
      img.onload = () => {
        if (lastLodCacheKey !== cacheKey) return
        lodImageBySrc.set(src, img)
        scheduleRender()
      }
      img.onerror = () => {
        if (lastLodCacheKey !== cacheKey) return
        lodImageBySrc.set(src, 'error')
      }
      img.src = src
    }
    return map.size > 0 ? map : undefined
  }

  const selectedCardIsImage = $derived(
    selectedCard ? isImageCard(selectedCard, cardPreviews.get(selectedCard.id)) : false,
  )

  const animateConnectors = $derived(scene.meta?.extra?.animateConnectors !== false)

  const unlockedMovableCount = $derived.by(() => {
    void sceneRevision
    let count = 0
    for (let i = 0; i < scene.objects.length; i++) {
      const o = scene.objects[i]
      if (o.type !== 'connector' && !locks.has(o.id)) count++
    }
    return count
  })

  const canAutoFlow = $derived(!effectiveReadOnly && unlockedMovableCount >= 2)

  const autoFlowSelection = $derived.by(() => {
    if (selectedObjects.length < 2) return false
    let count = 0
    for (let i = 0; i < selectedObjects.length; i++) {
      const o = selectedObjects[i]
      if (o.type !== 'connector' && !locks.has(o.id)) count++
      if (count >= 2) return true
    }
    return false
  })

  // Strict back-to-front z-index map shared between CanvasCardOverlay and CanvasRichTextOverlay
  let objectZIndexMap = $state.raw(new Map<string, number>())

  // Viewport-culled visible objects when zoom >= LOD threshold
  const visibleViewportObjects = $derived.by((): CanvasObject[] => {
    void sceneRevision
    if (camera.zoom < LOD_ZOOM_THRESHOLD || viewportWidth <= 0 || viewportHeight <= 0) return []
    const pad = 48 / camera.zoom
    const rect: Rect = {
      x: camera.x - pad,
      y: camera.y - pad,
      width: viewportWidth / camera.zoom + pad * 2,
      height: viewportHeight / camera.zoom + pad * 2,
    }
    return spatialIndex.queryRect(rect)
  })

  // Visible cards for crisp DOM overlay when zoom >= LOD threshold
  const visibleCards = $derived.by((): CardObject[] => {
    return visibleViewportObjects.filter((o): o is CardObject => o.type === 'card')
  })

  // Visible rich sticky notes & text blocks rendered via CanvasRichTextOverlay
  const visibleRichObjects = $derived.by((): (NoteObject | TextObject)[] => {
    return visibleViewportObjects.filter(
      (o): o is NoteObject | TextObject => o.type === 'note' || o.type === 'text',
    )
  })

  const domOverlayIds = $derived.by(() => {
    const set = new Set<string>()
    for (const c of visibleCards) set.add(c.id)
    for (const r of visibleRichObjects) set.add(r.id)
    return set
  })

  const canvasLayers = $derived(domOverlayIds.size && fgCanvasEl
    ? partitionCanvasLayers(visibleViewportObjects, domOverlayIds) : null)

  const hasVisibleAnimatedConnector = $derived.by(() => {
    void sceneRevision
    if (
      !animateConnectors ||
      prefersReducedMotion ||
      pageHidden ||
      camera.zoom < LOD_ZOOM_THRESHOLD ||
      viewportWidth <= 0 ||
      viewportHeight <= 0
    ) {
      return false
    }
    for (let i = 0; i < visibleViewportObjects.length; i++) {
      const obj = visibleViewportObjects[i]
      if (obj.type === 'connector') {
        const endArrow = obj.endArrow ?? 'arrow'
        const startArrow = obj.startArrow ?? 'none'
        if (endArrow !== 'none' || startArrow !== 'none') return true
      }
    }
    return false
  })

  // Resize handle bounds for DOM grips (always visible above DOM cards)
  const resizableSelectionBounds = $derived.by((): Rect | null => {
    void sceneRevision
    if (effectiveReadOnly || effectiveTool !== 'select' || editingId) return null
    const resizable = selectedObjects.filter(o => o.type !== 'connector' && !locks.has(o.id))
    if (resizable.length === 0) return null
    return resizable.length === 1 ? resizable[0] : computeSceneBounds(resizable, objectMap)
  })

  const editingObject = $derived(editingId ? objectMap.get(editingId) ?? null : null)

  // Object showing 4 edge connector anchor handles (single selected or hovered connectable node)
  const connectorAnchorTarget = $derived.by((): CanvasObject | null => {
    void sceneRevision
    if (effectiveReadOnly || editingId) return null
    if (effectiveTool !== 'select' && effectiveTool !== 'connector') return null
    if (selectedObjects.length === 1) {
      const only = selectedObjects[0]
      if (only.type !== 'connector' && only.type !== 'stroke') return only
    }
    if (hoveredId) {
      const hov = objectMap.get(hoveredId)
      if (hov && hov.type !== 'connector' && hov.type !== 'stroke') return hov
    }
    return null
  })

  const connectorAnchorPoints = $derived.by((): Array<{ side: Exclude<ConnectorSide, 'auto'>; x: number; y: number }> => {
    const obj = connectorAnchorTarget
    if (!obj) return []
    const offset = 14 / Math.max(0.25, camera.zoom)
    return getObjectAnchors(obj).map(({ side, x, y, dir }) => ({
      side, x: x + dir.x * offset, y: y + dir.y * offset,
    }))
  })

  function announce(msg: string) {
    liveAnnouncement = ''
    clearTimeout(announceTimer)
    announceTimer = setTimeout(() => {
      liveAnnouncement = msg
    }, 10)
  }

  function syncUndoState() {
    canUndo = history.canUndo
    canRedo = history.canRedo
  }

  function reportStatus() {
    if (destroyed) return
    const error = saveError || flushError || loadError
    onstatuschange?.({ dirty, saving, error, conflict })
    if (standalone) return
    canvasStatus.report(
      documentId,
      {
        dirty,
        saving,
        error,
        conflict,
        canUndo,
        canRedo,
        readOnly: effectiveReadOnly,
      },
      () => { void flush() },
    )
  }

  let spatialIndexDirty = false

  function updateIndex() {
    spatialIndex.update(scene.objects)
    spatialIndexDirty = true
    sceneRevision++
  }

  function rebuildIndex() {
    spatialIndex.rebuild(scene.objects)
    objectZIndexMap = new Map(scene.objects.map((obj, i) => [obj.id, i + 1]))
    spatialIndexDirty = false
    sceneRevision++
    scheduleRender()
  }

  function scheduleRender() {
    if (destroyed || rafId) return
    rafId = requestAnimationFrame(() => {
      rafId = 0
      drawNow()
    })
  }

  function drawNow() {
    const el = canvasEl
    if (!el || viewportWidth <= 0 || viewportHeight <= 0) return
    const ctx = el.getContext('2d')
    if (!ctx) return
    const targetW = Math.max(1, Math.round(viewportWidth * dpr))
    const targetH = Math.max(1, Math.round(viewportHeight * dpr))
    if (el.width !== targetW || el.height !== targetH) {
      el.width = targetW
      el.height = targetH
    }

    const layers = canvasLayers
    // Only draw Canvas2D anchor dots during active connector tool/drag; in select mode
    // the DOM .connector-anchor-handle overlay renders outer grips without overlapping resize handles.
    const canvas2dAnchorId =
      effectiveTool === 'connector' || gesture?.kind === 'connector'
        ? (snappedAnchor?.objectId ?? hoveredId)
        : null
    const allowConnectorAnim = animateConnectors && !prefersReducedMotion
    const baseState = {
      camera,
      theme: canvasTheme,
      spatialIndex,
      selectedIds,
      hoveredId,
      hoveredConnectorId,
      focusedId,
      editingId,
      activeTool: effectiveTool,
      marqueeRect,
      activeStroke,
      activeConnector,
      eraserTrail,
      eraserRadius: 12 / Math.max(0.25, camera.zoom),
      cardPreviews,
      cardImages: resolveLodCardImages(),
      domOverlayIds,
      domOverlayCardIds: domOverlayIds,
      animateConnectors: allowConnectorAnim,
      animationTimeMs: allowConnectorAnim ? (animationTimeMs ?? performance.now()) : undefined,
      showConnectorAnchorsForId: canvas2dAnchorId,
      snappedAnchor,
      lodZoomThreshold: LOD_ZOOM_THRESHOLD,
    }

    renderCanvas(
      ctx,
      { width: viewportWidth, height: viewportHeight, dpr },
      scene,
      layers ? { ...baseState, layer: 'background', layerObjects: layers.background } : baseState,
    )

    if (middleHost) paintIntermediateLayers(middleHost, layers?.middle ?? [], objectZIndexMap,
      { width: viewportWidth, height: viewportHeight, dpr }, scene, baseState, spatialIndex.getObjectMap())

    if (fgCanvasEl) {
      if (fgCanvasEl.width !== targetW || fgCanvasEl.height !== targetH) {
        fgCanvasEl.width = targetW
        fgCanvasEl.height = targetH
      }
      const fgCtx = fgCanvasEl.getContext('2d')
      if (fgCtx) {
        if (layers) {
          renderCanvas(
            fgCtx,
            { width: viewportWidth, height: viewportHeight, dpr },
            scene,
            { ...baseState, layer: 'foreground', layerObjects: layers.foreground },
          )
        } else {
          fgCtx.setTransform(1, 0, 0, 1, 0, 0)
          fgCtx.clearRect(0, 0, targetW, targetH)
        }
      }
    }
  }

  function scheduleCameraPersist() {
    clearTimeout(cameraTimer)
    const docId = documentId
    const vp = vaultPath
    const cam = { ...camera }
    cameraTimer = setTimeout(() => {
      saveCanvasCamera(vp, docId, cam)
    }, 240)
  }

  function cancelCameraAnimation() {
    if (cameraAnimRaf) {
      cancelAnimationFrame(cameraAnimRaf)
      cameraAnimRaf = 0
    }
  }

  function applyCameraState(next: CameraState, persist = true) {
    camera = {
      x: Number.isFinite(next.x) ? next.x : 0,
      y: Number.isFinite(next.y) ? next.y : 0,
      zoom: clamp(Number.isFinite(next.zoom) ? next.zoom : 1, 1e-8, 5),
    }
    scheduleRender()
    if (persist) scheduleCameraPersist()
  }

  function setCamera(next: CameraState, persist = true) {
    if (gesture) return
    cancelCameraAnimation()
    applyCameraState(next, persist)
  }

  function animateCameraTo(target: CameraState, durationMs = 280) {
    if (gesture) return
    cancelCameraAnimation()
    const goal: CameraState = {
      x: Number.isFinite(target.x) ? target.x : 0,
      y: Number.isFinite(target.y) ? target.y : 0,
      zoom: clamp(Number.isFinite(target.zoom) ? target.zoom : 1, 1e-8, 5),
    }
    const start: CameraState = { ...camera }
    const smallDelta =
      Math.abs(goal.x - start.x) < 1 &&
      Math.abs(goal.y - start.y) < 1 &&
      Math.abs(goal.zoom - start.zoom) < 0.005
    if (prefersReducedMotion || durationMs <= 0 || smallDelta || typeof requestAnimationFrame !== 'function') {
      applyCameraState(goal, true)
      return
    }
    const t0 = performance.now()
    const step = (now: number) => {
      const raw = clamp((now - t0) / durationMs, 0, 1)
      const ease = 1 - (1 - raw) * (1 - raw) * (1 - raw)
      applyCameraState(
        {
          x: start.x + (goal.x - start.x) * ease,
          y: start.y + (goal.y - start.y) * ease,
          zoom: start.zoom + (goal.zoom - start.zoom) * ease,
        },
        raw >= 1,
      )
      // This callback is already in the paint frame. A second RAF would
      // leave the raster layer one camera position behind the DOM.
      if (rafId) cancelAnimationFrame(rafId)
      rafId = 0
      drawNow()
      if (raw < 1) {
        cameraAnimRaf = requestAnimationFrame(step)
      } else {
        cameraAnimRaf = 0
      }
    }
    cameraAnimRaf = requestAnimationFrame(step)
  }

  function readAppTheme() {
    const appEl = rootEl?.closest('.app') ?? document.querySelector('.app')
    let dark = false
    if (appEl) {
      const attrTheme = appEl.getAttribute('data-theme')
      const scheme = getComputedStyle(appEl).colorScheme
      if (attrTheme === 'dark' || (scheme.includes('dark') && !scheme.includes('light'))) {
        dark = true
      } else if (attrTheme === 'light') {
        dark = false
      } else if (scheme === 'light dark' || scheme === 'dark light') {
        dark = window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false
      }
    }
    isDark = dark
    canvasTheme = resolveCanvasThemeFromElement(appEl, dark)
    scheduleRender()
  }

  const AUTOSAVE_DEBOUNCE_MS = 150
  const FLUSH_RECHECK_MS = 650 // Allow for the desktop writer's 450ms debounce.
  let flushing = false

  // Preview scenes are replaced on every pointer sample. Replay asynchronous
  // changes against the accepted (or restored) scene, outside gesture history.
  const queuedMutations: Array<() => void> = []
  function afterInteraction(apply: () => void) {
    if (gesture || editingId) queuedMutations.push(apply)
    else apply()
  }

  function drainMutations() {
    if (gesture || editingId) return
    for (const apply of queuedMutations.splice(0)) apply()
  }

  function scheduleSave() {
    clearTimeout(saveTimer)
    if (effectiveReadOnly || editingId || gesture) return
    saveTimer = setTimeout(() => {
      if (editingId || gesture) return
      void saveDirtyScene()
    }, AUTOSAVE_DEBOUNCE_MS)
  }

  function commitScene(nextScene: CanvasScene, label: string, before = scene, mark?: HistoryMark) {
    if (effectiveReadOnly && !(flushing && loaded && !boardReadOnly && !conflict)) {
      if (before !== scene) {
        scene = before
        rebuildIndex()
      }
      return
    }
    const recorded = mark ? history.squashToMark(mark, nextScene, label) : history.push(before, nextScene, label)
    if (!recorded) {
      // A drag that returned to its origin still invalidated the index and
      // may have run out the timer for the preceding edit.
      if (spatialIndexDirty) rebuildIndex()
      if (dirty && !flushing) scheduleSave()
      return
    }
    syncUndoState()
    scene = nextScene
    editSeq++
    dirty = true
    saveError = ''
    rebuildIndex()
    reportStatus()
    if (!flushing) scheduleSave()
  }

  async function saveDirtyScene(retryFlush = false): Promise<boolean> {
    if (!loaded || conflict || editingId || gesture) return false
    if (pendingSave) return pendingSave
    if (boardReadOnly || (!dirty && !retryFlush)) return !dirty && !flushError
    const generation = loadSeq
    const targetDocId = documentId
    pendingSave = (async () => {
      saving = true
      saveError = ''
      reportStatus()
      try {
        const dirtyAtStart = dirty
        const forceDiskWrite = retryFlush
        if (retryFlush && !dirty) {
          const requestedAt = flushFailureSeq
          if (await flushCanvas(targetDocId)) {
            if (generation !== loadSeq || targetDocId !== documentId) return false
            applyFlushStatus('', requestedAt)
            retryFlush = false
          }
        }
        while (loaded && (dirty || retryFlush) && !conflict && targetDocId === documentId && !editingId && !gesture) {
          retryFlush = false
          const requestedAt = flushFailureSeq
          const seqAtStart = editSeq
          const snapshot = scene
          const saved = await saveCanvas(targetDocId, version, snapshot)
          if (generation !== loadSeq || targetDocId !== documentId) return false
          applyFlushStatus(saved.flushError, requestedAt)
          version = saved.version
          if (saved.version > lastSavedVersion) {
            lastSavedVersion = saved.version
          }
          editor.syncExternalVersion(targetDocId, saved.version)
          if (editSeq === seqAtStart) {
            dirty = false
          }
        }
        if (forceDiskWrite && dirtyAtStart && !dirty) {
          const requestedAt = flushFailureSeq
          if (await flushCanvas(targetDocId)) {
            if (generation !== loadSeq || targetDocId !== documentId) return false
            applyFlushStatus('', requestedAt)
          }
        }
        if (flushError && !dirty && !gesture && !editingId) {
          // SaveCanvas accepts in-memory edits. A previous flush error remains
          // sticky until the debounced disk write succeeds. Read status only.
          const requestedAt = flushFailureSeq
          await new Promise(resolve => setTimeout(resolve, FLUSH_RECHECK_MS))
          if (generation !== loadSeq || targetDocId !== documentId) return false
          const confirmed = await getCanvas(targetDocId)
          if (generation !== loadSeq || targetDocId !== documentId) return false
          if (confirmed.version >= version) applyFlushStatus(confirmed.flushError, requestedAt)
        }
        return !dirty && !flushError && !conflict && !gesture && !editingId
      } catch (cause) {
        if (generation !== loadSeq || targetDocId !== documentId) return false
        if (errorCode(cause) === 'conflict') {
          // Leave the editor and its IME/selection intact. Offer resolution
          // once the draft has been accepted or cancelled by the user.
          afterInteraction(() => {
            conflict = true
            saveError = 'Board changed elsewhere. Choose whether to load the newer version or keep your edits.'
            reportStatus()
          })
        } else {
          saveError = errorMessage(cause)
        }
        return false
      } finally {
        if (generation === loadSeq) {
          saving = false
          pendingSave = null
          if (dirty && !saveError && !conflict && !flushing) scheduleSave()
          reportStatus()
        }
      }
    })()
    return pendingSave
  }

  function settleEdits() {
    clearTimeout(saveTimer)
    flushing = true
    try {
      if (gesture) finishGesture()
      if (editingId) commitInlineEdit()
    } finally {
      flushing = false
    }
  }

  export async function flush(): Promise<boolean> {
    if (!loaded || conflict) return false
    const generation = loadSeq
    settleEdits()
    const ok = await saveDirtyScene(Boolean(flushError))
    return ok && generation === loadSeq && loaded && !dirty && !conflict && !gesture && !editingId
  }

  // Allow leaving a failed or still loading board when there is nothing to save.
  export async function beforeLeave(): Promise<boolean> {
    if (!loaded) return !dirty && !saving && !editingId && !gesture
    return flush()
  }

  async function showRaw() {
    const seq = loadSeq
    rawOpen = true
    rawError = ''
    if (rawBody) return
    try {
      const source = await writing.GetDocument(documentId)
      if (seq !== loadSeq || source.id !== documentId) return
      rawBody = source.body
      if (!rawBody) rawError = 'The file has no readable body.'
    } catch (cause) {
      if (seq === loadSeq) rawError = errorMessage(cause)
    }
  }

  async function loadBoard(id: string, preserveCamera = false, force = false): Promise<boolean> {
    if (preserveCamera && !force && (dirty || saving || pendingSave || editingId || gesture)) return false
    const seq = ++loadSeq
    queuedMutations.length = 0
    snapshotRequests.clear()
    clearTimeout(saveTimer)
    lifecycle = force ? 'recovering' : 'loading'
    rawOpen = false
    rawBody = ''
    if (!preserveCamera) {
      if (gesture) cancelGesture()
      editingId = null
      editBeforeScene = null
      creation = null
      if (scene.objects.length) {
        scene = createEmptyScene()
        rebuildIndex()
      }
      showInspector = false
      showExportModal = false
      showInsertModal = false
      conflict = false
      flushError = ''
      loadError = ''
      saveError = ''
      dirty = false
      saving = false
      pendingSave = null
      selectedIds = new Set()
      focusedId = null
      boardTitle = ''
      readOnlyReason = ''
      boardReadOnly = false
      history.clear()
      syncUndoState()
    }
    reportStatus()
    try {
      const requestedAt = flushFailureSeq
      const doc = await getCanvas(id)
      if (seq !== loadSeq || id !== documentId) return false
      if (doc.version < (listedVersion ?? 0) || (preserveCamera && doc.version < version)) {
        throw new Error('The latest board version is not available yet. Reload to try again.')
      }
      if (conflict && doc.readOnly) throw new Error('The newer board is read-only.')
      history.clear()
      syncUndoState()
      applyFlushStatus(doc.flushError, requestedAt)
      scene = doc.scene
      version = doc.version
      if (!preserveCamera || force || doc.version > lastSavedVersion) {
        lastSavedVersion = doc.version
      }
      projectId = doc.projectId
      folderId = doc.folderId
      boardTitle = doc.title
      boardReadOnly = doc.readOnly
      readOnlyReason = doc.readOnlyReason
      loadError = ''
      saveError = ''
      conflict = false
      dirty = false
      editor.syncExternalVersion(id, doc.version)
      rebuildIndex()

      if (preserveCamera) {
        selectedIds = new Set([...selectedIds].filter(sid => objectMap.has(sid)))
        if (focusedId && !objectMap.has(focusedId)) focusedId = null
      } else {
        const pendingRestore = canvasStatus.consumePendingRestore(id)
        if (pendingRestore) {
          setCamera(pendingRestore.camera, false)
          selectedIds = new Set(pendingRestore.selection.filter(sid => objectMap.has(sid)))
          focusedId = pendingRestore.focusedId && objectMap.has(pendingRestore.focusedId)
            ? pendingRestore.focusedId
            : null
          await tick()
          if (seq !== loadSeq || id !== documentId) return false
          focusUnlessInChat(rootEl, { preventScroll: true })
        } else {
          selectedIds = new Set()
          focusedId = null
          const cachedCam = loadCanvasCamera(vaultPath, id)
          if (cachedCam) {
            setCamera(cachedCam, false)
          } else {
            const bounds = computeSceneBounds(scene.objects)
            if (bounds && viewportWidth > 0 && viewportHeight > 0) {
              const homeRect = getViewportWorldRect(homeCamera(), viewportWidth, viewportHeight)
              if (rectsIntersect(bounds, homeRect)) {
                setCamera(homeCamera(), false)
              } else {
                setCamera(fitInView(bounds, 72), false)
              }
            } else {
              setCamera(homeCamera(), false)
            }
          }
        }
      }

      lifecycle = 'ready'
      const pendingFocusId = canvasStatus.consumePendingFocus(id)
      if (pendingFocusId && objectMap.has(pendingFocusId)) {
        focusObject(pendingFocusId)
      }
      reportStatus()
      scheduleRender()
      return true
    } catch (cause) {
      if (seq !== loadSeq || id !== documentId) return false
      lifecycle = 'failed'
      loadError = errorMessage(cause)
      if (cause instanceof CanvasLoadError) rawBody = cause.rawBody
      reportStatus()
      return false
    } finally {
      if (seq === loadSeq) {
        readyResolve?.()
        readyResolve = null
      }
    }
  }

  // Both hosts key the workspace by document ID. Invalidate outstanding RPCs
  // even if a host replaces the ID in place.
  $effect(() => {
    const id = documentId
    if (!id || id === loadedDocId) return
    if (loadedDocId) {
      readyResolve?.()
      readyPromise = new Promise<void>(resolve => { readyResolve = resolve })
    }
    loadedDocId = id
    untrack(() => {
      lastSavedVersion = 0
      cardImageMetrics = new Map()
      pendingRatioSnapIds.clear()
      pendingInitialImageFitIds.clear()
      measuredHeights.clear()
      void loadBoard(id, false)
    })
  })

  // Watch external listedVersion updates (AI/MCP/Remote/file watcher edits)
  $effect(() => {
    const lv = listedVersion
    const activeGesture = gestureActive
    if (!loaded || conflict || lv === undefined) return
    const knownVersion = Math.max(version, lastSavedVersion)
    if (lv <= knownVersion) return
    if (saving || pendingSave || editingId || activeGesture) return
    untrack(() => {
      if (!dirty) {
        void loadBoard(documentId, true)
      } else {
        conflict = true
        reportStatus()
      }
    })
  })

  // Re-render when reactive visual selection / theme / viewport changes
  $effect(() => {
    void selectedIds
    void focusedId
    void hoveredId
    void hoveredConnectorId
    void editingId
    void effectiveTool
    void marqueeRect
    void cardPreviews
    void viewportWidth
    void viewportHeight
    void dpr
    void canvasTheme
    void animateConnectors
    scheduleRender()
  })

  // Battery-friendly throttled RAF loop for subtle directional connector flow glow
  $effect(() => {
    if (!hasVisibleAnimatedConnector) {
      if (animRafId) {
        cancelAnimationFrame(animRafId)
        animRafId = 0
      }
      animationTimeMs = undefined
      scheduleRender()
      return
    }
    let active = true
    const tickAnim = (now: number) => {
      if (!active) return
      animRafId = requestAnimationFrame(tickAnim)
      if (cameraAnimRaf || rafId) return
      const minStep = gesture ? 0 : 33
      if (now - lastAnimDrawMs < minStep) return
      lastAnimDrawMs = now
      animationTimeMs = now
      drawNow()
    }
    animRafId = requestAnimationFrame(tickAnim)
    return () => {
      active = false
      if (animRafId) {
        cancelAnimationFrame(animRafId)
        animRafId = 0
      }
    }
  })

  // Close inspector if selected card changes away from a card
  $effect(() => {
    if (showInspector && !selectedCard) {
      showInspector = false
    }
    if (viewportWidth < 820 && showInspector && showObjectList) {
      showObjectList = false
    }
  })

  const railOwnerToken = Symbol('canvas-workspace-rail')

  // Sync live tool/selection state into the contextual left tool rail bridge
  $effect(() => {
    if (standalone) return
    canvasRail.sync(railOwnerToken, {
      activeTool: effectiveTool,
      readOnly: effectiveReadOnly,
      dark: isDark,
      canUndo,
      canRedo,
      background: scene.meta?.background ?? 'dots',
      showInspector,
      showObjectList,
      penColor,
      penWidth,
      noteColor,
      shapeKind,
      shapePalette,
      connectorRouting,
      connectorEndArrow,
      selectedObjects,
      frames,
      selectedCount: selectedObjects.length,
      hasTextSelection: selectedObjects.some(o => o.type === 'text' || o.type === 'note'),
      canFixImageRatio: selectedCardIsImage,
      imageRatioLocked: Boolean(selectedCard?.target?.lockAspectRatio),
      animateConnectors,
      canAutoFlow,
      autoFlowSelection,
      mediaVersion,
    })
  })

  // Attach flush callback to editor store & watch resize / theme
  onMount(() => {
    if (!standalone) {
      canvasRail.mount(railOwnerToken, {
      selectTool: (tool) => {
        activeTool = tool
        if (!editingId) rootEl?.focus({ preventScroll: true })
      },
      openInsert: () => openInsertModal('document'),
      undo,
      redo,
      setBackground: setBoardBackground,
      toggleInspector: () => {
        if (selectedCard) {
          showInspector = !showInspector
          if (showInspector && viewportWidth < 820) showObjectList = false
        }
      },
      toggleObjectList: () => {
        showObjectList = !showObjectList
        if (showObjectList && viewportWidth < 820) showInspector = false
      },
      openExport,
      setPenColor: handlePenColor,
      setPenWidth: handlePenWidth,
      setNoteColor: handleNoteColor,
      setShapeKind: handleShapeKind,
      setShapePalette: handleShapePalette,
      setConnectorRouting: handleConnectorRouting,
      setConnectorEndArrow: handleConnectorArrow,
      setTextStyle: handleTextStyle,
      toggleLock: toggleLockSelection,
      duplicate: duplicateSelection,
      reorder: reorderSelection,
      attachFrame: attachSelectionToFrame,
      groupFrame: groupSelectionIntoFrame,
      deleteSelection,
      inspectCard: () => {
        if (selectedCard) {
          showInspector = !showInspector
          if (showInspector && viewportWidth < 820) showObjectList = false
        }
      },
      openCard: () => {
        if (selectedCard) void activateCard(selectedCard)
      },
      toggleImageRatio: () => {
        if (selectedCard) toggleImageCardRatio(selectedCard)
      },
      toggleAnimateConnectors,
      autoFlow: runAutoFlow,
      insertImage: (assetPath, alt) => {
        const target = selectedObjects.length === 1 ? selectedObjects[0] : null
        if (target && (target.type === 'note' || target.type === 'text')) {
          insertImageIntoRichObject(target.id, assetPath, alt)
        }
      },
      uploadImage: async (file) => {
        const target = selectedObjects.length === 1 ? selectedObjects[0] : null
        if (target && (target.type === 'note' || target.type === 'text')) {
          await importImageFileForRichObject(target.id, file)
        }
      },
      })
    }
    const stopWorkspaceEvents = onWorkspaceChanged(change => {
      if (change.operation !== 'canvas_flush_error' || !change.documentIds?.includes(documentId)) return
      flushFailureSeq++
      flushError = ('error' in change && typeof change.error === 'string' && change.error) || 'Could not write the board to disk.'
      reportStatus()
    })
    const detachEditor = standalone ? () => {} : editor.attach(beforeLeave)
    readAppTheme()

    let resolution: MediaQueryList | undefined
    function watchResolution() {
      resolution?.removeEventListener('change', watchResolution)
      dpr = window.devicePixelRatio || 1
      resolution = window.matchMedia?.(`(resolution: ${dpr}dppx)`)
      resolution?.addEventListener('change', watchResolution)
      scheduleRender()
    }
    watchResolution()

    const ro = new ResizeObserver(entries => {
      for (const entry of entries) {
        const cr = entry.contentRect
        viewportWidth = Math.max(1, Math.round(cr.width))
        viewportHeight = Math.max(1, Math.round(cr.height))
        dpr = window.devicePixelRatio || 1
      }
      scheduleRender()
    })
    if (stageEl) ro.observe(stageEl)

    const appEl = rootEl?.closest('.app') ?? document.querySelector('.app')
    const mo = new MutationObserver(() => readAppTheme())
    if (appEl) mo.observe(appEl, { attributes: true, attributeFilter: ['style', 'class', 'data-theme'] })
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['style', 'class', 'data-theme'] })

    const mq = window.matchMedia?.('(prefers-color-scheme: dark)')
    const onSchemeChange = () => readAppTheme()
    mq?.addEventListener?.('change', onSchemeChange)

    const rmq = window.matchMedia?.('(prefers-reduced-motion: reduce)')
    prefersReducedMotion = Boolean(rmq?.matches)
    const onReducedMotionChange = (e: MediaQueryListEvent) => {
      prefersReducedMotion = e.matches
    }
    rmq?.addEventListener?.('change', onReducedMotionChange)

    const onWheelNative = (e: WheelEvent) => handleWheel(e)
    stageEl?.addEventListener('wheel', onWheelNative, { passive: false })

    const routePointer = (event: PointerEvent | 'blur') => {
      const current = gesture
      if (!current) return
      switch (pointerTransition(current, event)) {
        case 'finish': finishGesture(); break
        case 'release': if (event !== 'blur') finishGesture(event); break
        case 'cancel': cancelGesture(); break
        case 'update':
          if (event !== 'blur') updateGesture(current, event)
          break
      }
    }
    const onWindowBlur = () => {
      spacePanning = false
      routePointer('blur')
    }
    window.addEventListener('blur', onWindowBlur)
    const pointerEvents = ['pointerdown', 'pointermove', 'pointerup', 'pointercancel'] as const
    for (const name of pointerEvents) window.addEventListener(name, routePointer, true)

    pageHidden = document.hidden
    const onVisibilityChange = () => {
      pageHidden = document.hidden
      if (document.hidden) onWindowBlur()
      else spacePanning = false
    }
    document.addEventListener('visibilitychange', onVisibilityChange)

    return () => {
      stopWorkspaceEvents()
      detachEditor()
      resolution?.removeEventListener('change', watchResolution)
      ro.disconnect()
      mo.disconnect()
      mq?.removeEventListener?.('change', onSchemeChange)
      rmq?.removeEventListener?.('change', onReducedMotionChange)
      stageEl?.removeEventListener('wheel', onWheelNative)
      window.removeEventListener('blur', onWindowBlur)
      for (const name of pointerEvents) window.removeEventListener(name, routePointer, true)
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  })

  onDestroy(() => {
    // Hosts await beforeLeave for explicit moves. Also settle edits when an
    // enclosing stack is unmounted by an unrelated layout change.
    destroyed = true
    if (loaded && !conflict && (dirty || editingId || gesture)) {
      // Keep a pending save's generation valid through its final queued edit.
      void flush().finally(() => { ++loadSeq })
    } else {
      ++loadSeq
    }
    readyResolve?.()
    clearTimeout(saveTimer)
    clearTimeout(cameraTimer)
    clearTimeout(announceTimer)
    clearTimeout(workspaceErrorTimer)
    clearTimeout(copyTimer)
    if (rafId) cancelAnimationFrame(rafId)
    if (animRafId) cancelAnimationFrame(animRafId)
    cancelCameraAnimation()
    if (!standalone) {
      canvasRail.unmount(railOwnerToken)
      canvasStatus.clear(documentId)
    }
  })

  // ---------------------------------------------------------------------------
  // Exported Workspace Methods (Contract with Wave 2A-2 App.svelte)
  // ---------------------------------------------------------------------------

  export function ready(): Promise<void> {
    return readyPromise
  }

  export function hasObject(objectId: string): boolean {
    return loaded && objectMap.has(objectId)
  }

  export function focusObject(objectId: string): boolean {
    if (!loaded) return false
    const obj = objectMap.get(objectId)
    if (!obj) return false
    selectedIds = new Set([objectId])
    focusedId = objectId
    const b = getObjectBounds(obj, objectMap)
    if (viewportWidth > 0 && viewportHeight > 0) {
      setCamera(fitInView(b, 84, clamp(camera.zoom, 0.6, 1.5)))
    }
    announce(`Focused ${obj.type}`)
    scheduleRender()
    return true
  }

  export function openInsert(tab: InsertTab = 'document'): void {
    openInsertModal(tab)
  }

  export function fitAll(): void {
    fitAllObjects()
  }

  export function toggleObjectList(): void {
    showObjectList = !showObjectList
    if (showObjectList && viewportWidth < 820) showInspector = false
  }

  export function exportState(): import('./detachedExport').ExportBoard {
    return {
      id: documentId, version, ready: loaded && !conflict,
      selection: [...selectedIds], theme: isDark ? 'dark' : 'light',
    }
  }

  export function exportPanel() { return exportOptions }

  export function openExport(): void {
    spacePanning = false
    if (!loaded || conflict) return
    if (onexport) return onexport()
    void flush().then(ok => {
      if (ok) showExportModal = true
      else showWorkspaceError(saveError || flushError || 'Save the board before exporting.')
    }).catch(cause => showWorkspaceError(errorMessage(cause)))
  }

  export function undo(): void {
    if (effectiveReadOnly) return
    if (editingId) commitInlineEdit()
    const restored = history.undo(scene)
    if (!restored) return
    scene = restored
    editSeq++
    dirty = true
    saveError = ''
    syncUndoState()
    // Keep only still-existing IDs selected
    const valid = new Set(restored.objects.map(o => o.id))
    selectedIds = new Set([...selectedIds].filter(id => valid.has(id)))
    if (focusedId && !valid.has(focusedId)) focusedId = null
    rebuildIndex()
    reportStatus()
    scheduleSave()
    announce('Undid last change')
  }

  export function redo(): void {
    if (effectiveReadOnly) return
    if (editingId) commitInlineEdit()
    const restored = history.redo(scene)
    if (!restored) return
    scene = restored
    editSeq++
    dirty = true
    saveError = ''
    syncUndoState()
    const valid = new Set(restored.objects.map(o => o.id))
    selectedIds = new Set([...selectedIds].filter(id => valid.has(id)))
    if (focusedId && !valid.has(focusedId)) focusedId = null
    rebuildIndex()
    reportStatus()
    scheduleSave()
    announce('Redid change')
  }

  // ---------------------------------------------------------------------------
  // Conflict Resolution Actions
  // ---------------------------------------------------------------------------

  async function resolveLoadNewer() {
    if (lifecycle === 'recovering') return
    if (await loadBoard(documentId, true, true)) announce('Loaded newer version of board')
  }

  async function resolveKeepMine() {
    if (!conflict || lifecycle === 'recovering') return
    const id = documentId
    const seq = ++loadSeq
    lifecycle = 'recovering'
    saving = true
    reportStatus()
    try {
      const latest = await getCanvas(id)
      if (seq !== loadSeq || id !== documentId) return
      if (latest.readOnly) throw new Error('The newer board is read-only.')
      const requestedAt = flushFailureSeq
      const saved = await saveCanvas(id, latest.version, scene)
      if (seq !== loadSeq || id !== documentId) return
      applyFlushStatus(saved.flushError, requestedAt)
      version = lastSavedVersion = saved.version
      editor.syncExternalVersion(id, version)
      dirty = false
      conflict = false
      loadError = saveError = ''
      if (!flushError) announce('Saved your edits over newer version')
    } catch (cause) {
      if (seq !== loadSeq || id !== documentId) return
      saveError = errorMessage(cause)
      if (cause instanceof CanvasLoadError) {
        rawBody = cause.rawBody
        loadError = saveError
      }
    } finally {
      if (seq === loadSeq) {
        lifecycle = loadError ? 'failed' : 'ready'
        saving = false
        reportStatus()
      }
    }
  }

  // ---------------------------------------------------------------------------
  // Camera & Zoom Helpers
  // ---------------------------------------------------------------------------

  function fitViewport() {
    const stage = stageEl?.getBoundingClientRect()
    let left = 0, right = viewportWidth
    if (stage && stageEl) {
      for (const panel of stageEl.querySelectorAll('.object-list-panel, .inspector-panel')) {
        const rect = panel.getBoundingClientRect()
        if (rect.left - stage.left < stage.right - rect.right) left = Math.max(left, rect.right - stage.left)
        else right = Math.min(right, rect.left - stage.left)
      }
    }
    return { left, width: Math.max(1, right - left) }
  }

  function fitInView(bounds: Rect | null, padding: number, maxZoom = 1.5) {
    const { left, width } = fitViewport()
    const fit = fitBounds(bounds, width, viewportHeight, padding, 0, maxZoom)
    return { ...fit, x: fit.x - left / fit.zoom }
  }

  const boardBounds = $derived(computeSceneBounds(scene.objects, objectMap))

  function minimumZoom() {
    return Math.min(0.1, camera.zoom, fitInView(boardBounds, 72).zoom)
  }

  function zoomBy(factor: number, center?: Point) {
    const pt = center ?? { x: viewportWidth / 2, y: viewportHeight / 2 }
    setCamera(zoomCameraAt(camera, factor, pt, minimumZoom(), 5))
  }

  function resetZoom100() {
    const center = { x: viewportWidth / 2, y: viewportHeight / 2 }
    setCamera(zoomCameraAt(camera, 1 / camera.zoom, center, 0.1, 5))
  }

  function fitAllObjects() {
    setCamera(fitInView(boardBounds, 72))
    announce('Fit all objects in view')
  }

  function fitSelectedObjects() {
    if (selectedObjects.length === 0) return
    const bounds = computeSceneBounds(selectedObjects, objectMap)
    setCamera(fitInView(bounds, 84))
    announce('Fit selection in view')
  }

  function goHome() {
    setCamera(homeCamera())
    announce('Camera reset to home')
  }

  function isFloatingChromeTarget(target: EventTarget | null): boolean {
    if (!(target instanceof Element)) return false
    return Boolean(
      target.closest('.object-list-panel, .inspector-panel, .resize-handle, .connector-anchor-handle, .inline-editor, .inline-format-bar, .card-popover'),
    )
  }

  function isScrollableCardBodyTarget(target: EventTarget | null): boolean {
    if (!(target instanceof Element)) return false
    const scrollable = target.closest<HTMLElement>('.doc-body, .sheet-body, .web-text-pane, .card-popover')
    if (!scrollable) return false
    const canScrollY = scrollable.scrollHeight > scrollable.clientHeight + 1
    const canScrollX = scrollable.scrollWidth > scrollable.clientWidth + 1
    return canScrollY || canScrollX
  }

  function handleWheel(event: WheelEvent) {
    if (isFloatingChromeTarget(event.target)) return
    if (!event.ctrlKey && !event.metaKey && isScrollableCardBodyTarget(event.target)) {
      return
    }
    event.preventDefault()
    if (gesture) return
    const rect = stageEl?.getBoundingClientRect()
    if (!rect) return
    const pt: Point = { x: event.clientX - rect.left, y: event.clientY - rect.top }
    const mode = event.deltaMode
    const dx = event.deltaX * (mode === 1 ? 16 : mode === 2 ? rect.width : 1)
    const dy = event.deltaY * (mode === 1 ? 16 : mode === 2 ? rect.height : 1)
    if (event.ctrlKey || event.metaKey) {
      const factor = Math.exp(-dy * 0.008)
      setCamera(zoomCameraAt(camera, factor, pt, minimumZoom(), 5))
    } else {
      setCamera({
        x: camera.x + dx / camera.zoom,
        y: camera.y + dy / camera.zoom,
        zoom: camera.zoom,
      })
    }
  }

  // ---------------------------------------------------------------------------
  // Object Mutations
  // ---------------------------------------------------------------------------

  function replaceObjects(nextObjects: CanvasObject[], label: string) {
    commitScene({ ...scene, objects: nextObjects }, label)
  }

  function updateSelectedObjects(
    updater: (obj: CanvasObject) => CanvasObject,
    label: string,
    includeLocked = false,
  ) {
    if (effectiveReadOnly || selectedIds.size === 0) return
    let changed = false
    const touchedIds = new Set<string>()
    const mapped = scene.objects.map(obj => {
      if (!selectedIds.has(obj.id)) return obj
      if (locks.has(obj.id) && (!includeLocked || !obj.locked)) return obj
      const next = updater(obj)
      if (next !== obj) {
        changed = true
        touchedIds.add(obj.id)
      }
      return next
    })
    if (!changed) return
    const finalObjects = recomputeAttachedConnectors(mapped, touchedIds)
    replaceObjects(finalObjects, label)
  }

  function deleteSelection(ids = selectedIds) {
    if (effectiveReadOnly || ids.size === 0) return
    const deletable = new Set<string>()
    for (const id of ids) {
      const obj = objectMap.get(id)
      if (obj && !locks.has(obj.id)) deletable.add(id)
    }
    if (deletable.size === 0) return

    let nextObjects = detachConnectorsForDeleted(scene.objects, deletable)
    // Clear any links to removed frames on surviving (including locked) children.
    nextObjects = nextObjects.map(obj => {
      if (obj.frameId && deletable.has(obj.frameId)) obj = { ...obj, frameId: undefined }
      if (obj.parentId && deletable.has(obj.parentId)) obj = { ...obj, parentId: undefined }
      return obj
    })
    selectedIds = new Set([...selectedIds].filter(id => !deletable.has(id)))
    if (focusedId && deletable.has(focusedId)) focusedId = null
    if (editingId && deletable.has(editingId)) editingId = null
    replaceObjects(nextObjects, 'Delete objects')
    announce(`Deleted ${deletable.size} object${deletable.size === 1 ? '' : 's'}`)
  }

  function removeSpecificCard(card: CardObject) {
    if (!canMutate(card.id)) return
    const del = new Set([card.id])
    const nextObjects = detachConnectorsForDeleted(scene.objects, del)
    const nextSel = new Set(selectedIds)
    nextSel.delete(card.id)
    selectedIds = nextSel
    if (focusedId === card.id) focusedId = null
    replaceObjects(nextObjects, 'Remove card')
    announce('Removed linked card')
  }

  function duplicateSelection() {
    if (effectiveReadOnly || selectedIds.size === 0) return
    const sourceObjs = selectedObjects.filter(o => !locks.has(o.id))
    if (sourceObjs.length === 0) return
    const idMap = new Map<string, string>()
    for (const o of sourceObjs) {
      idMap.set(o.id, generateObjectId(o.type))
    }
    const clones: CanvasObject[] = sourceObjs.map(o => {
      const copy = structuredClone(o)
      copy.id = idMap.get(o.id)!
      copy.x = clampCoord(copy.x + 24)
      copy.y = clampCoord(copy.y + 24)
      if (copy.frameId && idMap.has(copy.frameId)) {
        copy.frameId = idMap.get(copy.frameId)
      }
      if (copy.type === 'connector') {
        copy.from = {
          ...copy.from,
          x: clampCoord(copy.from.x + 24),
          y: clampCoord(copy.from.y + 24),
          objectId: copy.from.objectId && idMap.has(copy.from.objectId)
            ? idMap.get(copy.from.objectId)
            : undefined,
        }
        copy.to = {
          ...copy.to,
          x: clampCoord(copy.to.x + 24),
          y: clampCoord(copy.to.y + 24),
          objectId: copy.to.objectId && idMap.has(copy.to.objectId)
            ? idMap.get(copy.to.objectId)
            : undefined,
        }
      }
      return copy
    })
    selectedIds = new Set(clones.map(c => c.id))
    focusedId = clones[clones.length - 1]?.id ?? null
    replaceObjects([...scene.objects, ...clones], 'Duplicate objects')
    announce(`Duplicated ${clones.length} object${clones.length === 1 ? '' : 's'}`)
  }

  function toggleLockSelection() {
    if (effectiveReadOnly || selectedIds.size === 0) return
    const eligible = selectedObjects.filter(o => !locks.has(o.id) || o.locked)
    if (!eligible.length) return
    const lockNext = !eligible.every(o => Boolean(o.locked))
    updateSelectedObjects(o => ({ ...o, locked: lockNext }), lockNext ? 'Lock objects' : 'Unlock objects', true)
    announce(lockNext ? 'Locked selection' : 'Unlocked selection')
  }

  function toggleLockObject(objectId: string) {
    if (effectiveReadOnly) return
    const target = objectMap.get(objectId)
    if (!target || (locks.has(objectId) && !target.locked)) return
    const nextLocked = !target.locked
    const next = scene.objects.map(o => (o.id === objectId ? { ...o, locked: nextLocked } : o))
    replaceObjects(next, nextLocked ? 'Lock object' : 'Unlock object')
  }

  function reorderSelection(action: 'front' | 'back' | 'forward' | 'backward') {
    if (effectiveReadOnly || selectedIds.size === 0) return
    const movable = new Set([...selectedIds].filter(id => !locks.has(id)))
    if (!movable.size) return
    const arr = [...scene.objects]
    if (action === 'front') {
      const rest = arr.filter(o => !movable.has(o.id))
      const picked = arr.filter(o => movable.has(o.id))
      replaceObjects([...rest, ...picked], 'Bring to front')
      return
    }
    if (action === 'back') {
      const picked = arr.filter(o => movable.has(o.id))
      const rest = arr.filter(o => !movable.has(o.id))
      replaceObjects([...picked, ...rest], 'Send to back')
      return
    }
    if (action === 'forward') {
      for (let i = arr.length - 2; i >= 0; i--) {
        if (movable.has(arr[i].id) && !movable.has(arr[i + 1].id)) {
          ;[arr[i], arr[i + 1]] = [arr[i + 1], arr[i]]
        }
      }
      replaceObjects(arr, 'Bring forward')
      return
    }
    for (let i = 1; i < arr.length; i++) {
      if (movable.has(arr[i].id) && !movable.has(arr[i - 1].id)) {
        ;[arr[i], arr[i - 1]] = [arr[i - 1], arr[i]]
      }
    }
    replaceObjects(arr, 'Send backward')
  }

  function attachSelectionToFrame(targetFrameId: string | null) {
    if (effectiveReadOnly || selectedIds.size === 0) return
    if (targetFrameId && !canMutate(targetFrameId)) return
    updateSelectedObjects(
      obj => (obj.type === 'frame' ? obj : { ...obj, frameId: targetFrameId || undefined }),
      targetFrameId ? 'Attach to frame' : 'Detach from frame',
    )
  }

  function movableSelection() {
    const expanded = expandWithFrameMembers(selectedIds, scene.objects)
    const movable = new Set<string>()
    for (const id of expanded) {
      const obj = objectMap.get(id)
      if (obj && !locks.has(obj.id)) movable.add(id)
    }
    return movable
  }

  function moveObjects(base: CanvasScene, movable: Set<string>, dx: number, dy: number): CanvasScene {
    const shifted = base.objects.map(obj => {
      if (!movable.has(obj.id)) return obj
      if (obj.type === 'connector') {
        const nextConn: ConnectorObject = {
          ...obj,
          x: clampCoord(obj.x + dx),
          y: clampCoord(obj.y + dy),
          from: obj.from.objectId ? obj.from : { ...obj.from, x: clampCoord(obj.from.x + dx), y: clampCoord(obj.from.y + dy) },
          to: obj.to.objectId ? obj.to : { ...obj.to, x: clampCoord(obj.to.x + dx), y: clampCoord(obj.to.y + dy) },
        }
        return nextConn
      }
      return { ...obj, x: clampCoord(obj.x + dx), y: clampCoord(obj.y + dy) }
    })
    return { ...base, objects: recomputeAttachedConnectors(shifted, movable) }
  }

  function nudgeSelection(dx: number, dy: number) {
    if (effectiveReadOnly || selectedIds.size === 0) return
    const movable = movableSelection()
    if (movable.size === 0) return
    commitScene(moveObjects(scene, movable, dx, dy), 'Move objects')
  }

  // ---------------------------------------------------------------------------
  // Rich Note / Text Auto-Expansion & Read-Mode Affordances
  // ---------------------------------------------------------------------------

  function reconcileMeasuredHeights(ids?: Iterable<string>) {
    if (!loaded) return
    if (gesture || editingId) {
      const pendingIds = ids && [...ids]
      afterInteraction(() => reconcileMeasuredHeights(pendingIds))
      return
    }
    const targetIds = ids ? new Set(ids) : null
    const expandedIds = new Set<string>()
    let anyExpanded = false

    const nextObjects = scene.objects.map(obj => {
      if (obj.type !== 'note' && obj.type !== 'text') return obj
      if (obj.id === editingId || locks.has(obj.id)) return obj
      if (targetIds && !targetIds.has(obj.id)) return obj
      const measured = measuredHeights.get(obj.id)
      if (!measured || measured <= obj.height + 1) return obj
      const nextH = clampDim(Math.ceil(measured))
      if (nextH <= obj.height) return obj
      anyExpanded = true
      expandedIds.add(obj.id)
      return { ...obj, height: nextH }
    })

    if (!anyExpanded) return
    const withConnectors = recomputeAttachedConnectors(nextObjects, expandedIds)
    // Silent geometry sync: never pollutes undo history or falsely dirties an untouched board
    scene = { ...scene, objects: withConnectors }
    rebuildIndex()
  }

  function handleRichHeights(batch: Map<string, number>) {
    for (const [id, h] of batch) {
      measuredHeights.set(id, h)
    }
    reconcileMeasuredHeights(batch.keys())
  }

  function handleToggleRichTask(obj: NoteObject | TextObject, taskIndex: number) {
    if (!canMutate(obj.id)) return
    const nextText = toggleMarkdownTask(obj.text, taskIndex)
    if (nextText === obj.text) return
    const nextObjects = scene.objects.map(o =>
      o.id === obj.id && (o.type === 'note' || o.type === 'text') ? { ...o, text: nextText } : o,
    )
    replaceObjects(nextObjects, 'Toggle checklist item')
  }

  function handleOpenRichImage(src: string, alt: string, _obj: NoteObject | TextObject) {
    if (!src) return
    spacePanning = false
    mediaViewerState = {
      open: true,
      mediaKind: 'image',
      title: alt || 'Image',
      filename: alt || 'Image',
      mediaUrl: src,
    }
  }

  function insertImageIntoRichObject(targetId: string, assetPath: string, alt: string) {
    if (!canMutate(targetId)) return
    const cleanAlt = (alt || 'image').replace(/[\[\]\r\n]/g, ' ').trim() || 'image'
    const snippet = `![${cleanAlt}](${encodeMediaPath(assetPath)})`

    if (editingId === targetId && editInputEl instanceof HTMLTextAreaElement) {
      const el = editInputEl
      const start = el.selectionStart ?? editText.length
      const end = el.selectionEnd ?? editText.length
      const before = editText.slice(0, start)
      const after = editText.slice(end)
      const lead = before.length > 0 && !before.endsWith('\n') ? '\n' : ''
      const trail = after.length > 0 && !after.startsWith('\n') ? '\n' : ''
      editText = `${before}${lead}${snippet}${trail}${after}`
      const nextPos = (before + lead + snippet + trail).length
      void tick().then(() => {
        if (editInputEl instanceof HTMLTextAreaElement) {
          editInputEl.focus({ preventScroll: true })
          editInputEl.setSelectionRange(nextPos, nextPos)
          syncInlineTextareaHeight()
        }
      })
      return
    }

    if (gesture || editingId) {
      afterInteraction(() => insertImageIntoRichObject(targetId, assetPath, alt))
      return
    }
    const target = objectMap.get(targetId)
    if (!target || (target.type !== 'note' && target.type !== 'text') || locks.has(target.id)) return
    const sep = target.text.trim().length > 0 ? '\n\n' : ''
    const nextText = `${target.text}${sep}${snippet}`
    const nextObjects = scene.objects.map(o =>
      o.id === targetId && (o.type === 'note' || o.type === 'text')
        ? { ...o, text: nextText }
        : o,
    )
    replaceObjects(nextObjects, 'Insert image')
    announce('Inserted image')
  }

  async function importImageFileForRichObject(targetId: string, file: File) {
    const generation = loadSeq
    if (!canMutate(targetId)) return
    try {
      const ext = file.name.includes('.')
        ? ''
        : file.type === 'image/jpeg'
          ? '.jpg'
          : file.type === 'image/webp'
            ? '.webp'
            : '.png'
      const name = (file.name || `image-${Date.now()}`) + ext
      const b64 = await readFileAsBase64(file)
      const assetPath = await WorkspaceService.ImportMediaBytes(name, b64)
      if (generation !== loadSeq || effectiveReadOnly) return
      const alt = name.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ').trim() || 'image'
      dismissWorkspaceError()
      insertImageIntoRichObject(targetId, assetPath, alt)
    } catch (cause) {
      showWorkspaceError(`Could not insert image: ${errorMessage(cause)}`)
    }
  }

  function applyInlineMarkdownFormat(kind: 'bold' | 'italic' | 'heading' | 'list' | 'checklist') {
    if (!(editInputEl instanceof HTMLTextAreaElement)) return
    const el = editInputEl
    const start = el.selectionStart ?? 0
    const end = el.selectionEnd ?? start
    const selected = editText.slice(start, end)

    if (kind === 'bold' || kind === 'italic') {
      const wrap = kind === 'bold' ? '**' : '*'
      const placeholder = kind === 'bold' ? 'bold text' : 'italic text'
      const inner = selected || placeholder
      editText = editText.slice(0, start) + wrap + inner + wrap + editText.slice(end)
      const selStart = start + wrap.length
      const selEnd = selStart + inner.length
      void tick().then(() => {
        if (editInputEl instanceof HTMLTextAreaElement) {
          editInputEl.focus({ preventScroll: true })
          editInputEl.setSelectionRange(selStart, selEnd)
          syncInlineTextareaHeight()
        }
      })
      return
    }

    const prefix = kind === 'heading' ? '### ' : kind === 'list' ? '- ' : '- [ ] '
    const lineStart = editText.lastIndexOf('\n', Math.max(0, start - 1)) + 1
    const lineEndIdx = editText.indexOf('\n', end)
    const lineEnd = lineEndIdx === -1 ? editText.length : lineEndIdx
    const block = editText.slice(lineStart, lineEnd)
    const updatedBlock = block
      .split('\n')
      .map(line => (line.startsWith(prefix) ? line.slice(prefix.length) : `${prefix}${line}`))
      .join('\n')
    editText = editText.slice(0, lineStart) + updatedBlock + editText.slice(lineEnd)
    const nextCursor = lineStart + updatedBlock.length
    void tick().then(() => {
      if (editInputEl instanceof HTMLTextAreaElement) {
        editInputEl.focus({ preventScroll: true })
        editInputEl.setSelectionRange(nextCursor, nextCursor)
        syncInlineTextareaHeight()
      }
    })
  }

  function syncInlineTextareaHeight() {
    if (!editingId || !(editInputEl instanceof HTMLTextAreaElement)) return
    const obj = objectMap.get(editingId)
    if (!obj || (obj.type !== 'note' && obj.type !== 'text')) return
    const el = editInputEl
    const prevHeight = el.style.height
    const prevMinHeight = el.style.minHeight
    el.style.minHeight = '0px'
    el.style.height = '0px'
    const scrollH = el.scrollHeight
    el.style.height = prevHeight
    el.style.minHeight = prevMinHeight
    const z = camera.zoom > 0 ? camera.zoom : 1
    const extraPad = obj.type === 'note' ? 34 : 8
    const neededWorldH = clampDim(Math.ceil(scrollH / z) + extraPad)
    if (neededWorldH > obj.height + 1) {
      const grown = scene.objects.map(o =>
        o.id === obj.id ? { ...o, height: neededWorldH } : o,
      )
      scene = {
        ...scene,
        objects: recomputeAttachedConnectors(grown, new Set([obj.id])),
      }
      updateIndex()
      scheduleRender()
    }
  }

  // ---------------------------------------------------------------------------
  // Inline Text Editing
  // ---------------------------------------------------------------------------

  function createInlineObject(obj: NoteObject | TextObject) {
    if (editingId) commitInlineEdit()
    if (effectiveReadOnly) return
    creation = { mark: history.mark(scene), prior: selection() }
    const draft = { ...scene, objects: [...scene.objects, obj] }
    // Provisional creation isn't dirty until the initial edit is accepted.
    history.push(scene, draft, 'Add ' + obj.type)
    scene = draft
    selectedIds = new Set([obj.id])
    focusedId = obj.id
    activeTool = 'select'
    rebuildIndex()
    beginInlineEdit(obj, true)
  }

  function beginInlineEdit(obj: CanvasObject, isNew = false) {
    if (editingId === obj.id) return
    if (!canMutate(obj.id)) return
    if (
      obj.type !== 'note' &&
      obj.type !== 'text' &&
      obj.type !== 'shape' &&
      obj.type !== 'frame' &&
      obj.type !== 'connector'
    ) {
      return
    }
    if (editingId && editingId !== obj.id) {
      commitInlineEdit()
    }
    clearTimeout(saveTimer)
    editBeforeScene = scene
    editingId = obj.id
    if (obj.type === 'note' || obj.type === 'text') editText = obj.text
    else if (obj.type === 'shape' || obj.type === 'connector') editText = obj.label ?? ''
    else if (obj.type === 'frame') editText = obj.title
    const targetId = obj.id
    void tick().then(() => {
      if (editingId !== targetId) return
      editInputEl?.focus({ preventScroll: true })
      if (!isNew && editInputEl && 'select' in editInputEl) {
        editInputEl.select()
      }
      syncInlineTextareaHeight()
    })
  }

  function commitInlineEdit() {
    if (!editingId) return
    const id = editingId
    const value = editText
    const before = editBeforeScene ?? scene
    const initial = creation
    const obj = objectMap.get(id)
    if (!obj || locks.has(id) || (initial && obj.type === 'text' && !value.trim())) {
      cancelInlineEdit()
      return
    }
    editingId = null
    creation = null
    editBeforeScene = null
    const objects = scene.objects.map(o => {
      if (o.id !== id) return o
      if (o.type === 'note' || o.type === 'text') return { ...o, text: value }
      if (o.type === 'shape' || o.type === 'connector') return (o.label ?? '') === value ? o : { ...o, label: value }
      if (o.type === 'frame') return { ...o, title: value }
      return o
    })
    const next = { ...scene, objects: recomputeAttachedConnectors(objects, new Set([id])) }
    commitScene(next, initial ? 'Add ' + obj.type : 'Edit text', before, initial?.mark)
    drainMutations()
    scheduleRender()
  }

  function cancelInlineEdit() {
    if (!editingId) return
    editingId = null
    if (creation) {
      scene = history.bailToMark(creation.mark)
      restoreSelection(creation.prior)
      syncUndoState()
    } else if (editBeforeScene) {
      scene = editBeforeScene
    }
    creation = null
    editBeforeScene = null
    rebuildIndex()
    drainMutations()
    if (dirty && !flushing) scheduleSave()
    rootEl?.focus({ preventScroll: true })
    scheduleRender()
  }

  // Write individual CSS properties so document colors and fonts remain property values.
  function positionEditor(node: HTMLInputElement | HTMLTextAreaElement) {
    const layout = inlineEditStyle
    if (!layout) return
    Object.assign(node.style, {
      left: `${layout.left}px`,
      top: `${layout.top}px`,
      width: `${layout.width}px`,
      [layout.multiline ? 'minHeight' : 'height']: `${layout.height}px`,
      fontSize: `${layout.fontSize}px`,
      fontWeight: layout.fontWeight,
      fontFamily: layout.fontFamily,
      color: layout.color,
      textAlign: layout.textAlign,
      background: layout.bg,
      transform: layout.rotation ? `rotate(${layout.rotation}deg)` : '',
      transformOrigin: 'center center',
    })
  }

  const inlineEditStyle = $derived.by(() => {
    const obj = editingObject
    if (!obj) return null
    const z = camera.zoom
    const rot = obj.rotation ?? 0
    if (obj.type === 'note') {
      const padX = 16
      const padY = 14
      const sw = resolveNoteSwatch(obj.style?.noteColor, isDark, obj.style?.fillColor, obj.style?.textColor)
      const pt = worldToScreen({ x: obj.x + padX, y: obj.y + padY }, camera)
      const fontSize = (obj.style?.fontSize ?? 15) * z
      return {
        multiline: true,
        left: pt.x,
        top: pt.y,
        width: Math.max(40, (obj.width - padX * 2) * z),
        height: Math.max(40, (obj.height - padY * 2) * z),
        fontSize,
        fontWeight: '400',
        fontFamily: canvasTheme.uiFont,
        color: sw.text,
        textAlign: (obj.style?.textAlign ?? 'start') as string,
        bg: 'transparent',
        rotation: rot,
      }
    }
    if (obj.type === 'text') {
      const pt = worldToScreen({ x: obj.x + 2, y: obj.y + 2 }, camera)
      const baseSize = obj.style?.fontSize ?? 18
      const fam = obj.style?.fontFamily ?? (baseSize >= 24 ? 'serif' : 'sans')
      const fontFamily =
        fam === 'serif' ? canvasTheme.writingFont : fam === 'mono' ? canvasTheme.monoFont : canvasTheme.uiFont
      return {
        multiline: true,
        left: pt.x,
        top: pt.y,
        width: Math.max(120, (obj.width - 4) * z),
        height: Math.max(36, (obj.height - 4) * z),
        fontSize: baseSize * z,
        fontWeight: baseSize >= 24 ? '700' : '400',
        fontFamily,
        color: obj.style?.textColor || canvasTheme.ink,
        textAlign: (obj.style?.textAlign ?? 'start') as string,
        bg: 'transparent',
        rotation: rot,
      }
    }
    if (obj.type === 'shape') {
      const padX = obj.shape === 'diamond' || obj.shape === 'triangle' ? Math.max(12, obj.width * 0.22) : 14
      const padTop = obj.shape === 'triangle' ? Math.max(12, obj.height * 0.34) : 10
      const pt = worldToScreen({ x: obj.x + padX, y: obj.y + padTop }, camera)
      return {
        multiline: true,
        left: pt.x,
        top: pt.y,
        width: Math.max(48, (obj.width - padX * 2) * z),
        height: Math.max(32, (obj.height - padTop - 10) * z),
        fontSize: (obj.style?.fontSize ?? 15) * z,
        fontWeight: '500',
        fontFamily: canvasTheme.uiFont,
        color: obj.style?.textColor || canvasTheme.ink,
        textAlign: 'center',
        bg: 'transparent',
        rotation: rot,
      }
    }
    if (obj.type === 'frame') {
      const pillH = Math.max(24, (obj.style?.fontSize ?? 13) + 10)
      const pt = worldToScreen({ x: obj.x, y: obj.y - pillH - 4 }, camera)
      return {
        multiline: false,
        left: pt.x,
        top: pt.y,
        width: Math.max(120, Math.min(260, obj.width * z)),
        height: Math.max(24, pillH * z),
        fontSize: Math.max(11, (obj.style?.fontSize ?? 13) * z),
        fontWeight: '600',
        fontFamily: canvasTheme.uiFont,
        color: obj.style?.textColor || canvasTheme.ink,
        textAlign: 'start',
        bg: 'var(--elevated)',
        rotation: 0,
      }
    }
    if (obj.type === 'connector') {
      const path = connectorControlPoints(obj, objectMap)
      const pt = worldToScreen(path.midpoint, camera)
      const w = 132
      const h = 28
      return {
        multiline: false,
        left: pt.x - w / 2,
        top: pt.y - h / 2,
        width: w,
        height: h,
        fontSize: Math.max(12, (obj.style?.fontSize ?? 13) * z),
        fontWeight: '500',
        fontFamily: canvasTheme.uiFont,
        color: obj.style?.textColor || canvasTheme.ink,
        textAlign: 'center',
        bg: 'var(--elevated)',
        rotation: 0,
      }
    }
    return null
  })

  // ---------------------------------------------------------------------------
  // Card Activation, Placement, Relinking & Drop
  // ---------------------------------------------------------------------------

  async function activateCard(card: CardObject, preview?: DesktopCardPreview) {
    const resolved = preview ?? cardPreviews.get(card.id)
    if (card.cardKind === 'media') {
      const mk =
        resolved?.media?.mediaKind ??
        (card.target?.mediaKind === 'audio' || card.target?.mediaKind === 'video'
          ? card.target.mediaKind
          : 'image')
      const blocked = resolved?.status === 'unavailable' || resolved?.status === 'missing_source'
      const baseUrl =
        resolved?.media?.mediaUrl ||
        (!blocked && card.asset ? `/edzet-media/${encodeMediaPath(card.asset)}` : '')
      const url = baseUrl && mediaVersion > 0
        ? `${baseUrl}${baseUrl.includes('?') ? '&' : '?'}v=${mediaVersion}`
        : baseUrl
      if (!url) return
      const rawPoster = resolved?.media?.posterUrl
      const posterUrl = rawPoster && mediaVersion > 0
        ? `${rawPoster}${rawPoster.includes('?') ? '&' : '?'}v=${mediaVersion}`
        : rawPoster
      spacePanning = false
      mediaViewerState = {
        open: true,
        mediaKind: mk,
        title: resolved?.title || card.title || resolved?.media?.filename || 'Media',
        filename: resolved?.media?.filename || card.title || card.asset || '',
        mediaUrl: url,
        posterUrl,
        sizeBytes: resolved?.media?.sizeBytes,
      }
      return
    }
    if (card.cardKind === 'url' || card.cardKind === 'browser') {
      openBrowserCard(card, resolved)
      return
    }
    if (!card.docId) return
    if (resolved?.status === 'missing_source') {
      openRelinkForCard(card)
      return
    }
    await openLinkedSource(card, true)
  }

  function openBrowserCard(card: CardObject, preview?: DesktopCardPreview) {
    const resolved = preview ?? cardPreviews.get(card.id)
    const rawUrl = (resolved?.browser?.url || resolved?.url?.url || card.url || '').trim()
    const url = isSafeCardUrl(rawUrl) ? rawUrl : ''
    const browserDocId = (
      (card.cardKind === 'browser' ? card.docId : '') ||
      card.target?.browserDocId ||
      resolved?.browser?.browserDocId ||
      resolved?.url?.browserDocId ||
      ''
    ).trim()
    const trailNodeId = (card.target?.trailNodeId || resolved?.browser?.trailNodeId || '').trim()
    const annotationId = (card.target?.annotationId || resolved?.browser?.annotationId || '').trim()
    if (!url && !browserDocId) {
      selectedIds = new Set([card.id])
      showInspector = true
      if (viewportWidth < 820) showObjectList = false
      return
    }
    window.dispatchEvent(new CustomEvent(BROWSER_COMMAND_EVENT, {
      detail: {
        action: 'open-link',
        ...(url ? { url } : {}),
        ...(browserDocId ? { browserDocId } : {}),
        ...(trailNodeId ? { trailNodeId } : {}),
        ...(annotationId ? { annotationId } : {}),
        openInSidePane: true,
      },
    }))
    announce('Opened link in Browser')
  }

  const snapshotRequests = new Map<string, number>()
  let snapshotRequestId = 0

  async function refreshCardSnapshot(card: CardObject, tabId: string) {
    const generation = loadSeq
    if (!canMutate(card.id)) return
    const requestId = ++snapshotRequestId
    snapshotRequests.set(card.id, requestId)
    const selector = card.target?.selector?.trim() || ''
    let assetPath = ''
    let capturedAt = new Date().toISOString()
    const shot = await browserStore.saveTabScreenshotToVault(tabId, {
      ...(selector ? { selector, padding: 8 } : {}),
      format: 'png',
    })
    if (shot?.assetPath) {
      assetPath = shot.assetPath
      if (shot.capturedAt) capturedAt = shot.capturedAt
    } else if (!selector) {
      assetPath = await browserStore.saveTabSnapshotToVault(tabId)
    }
    if (!assetPath || generation !== loadSeq) return
    afterInteraction(() => {
      if (snapshotRequests.get(card.id) !== requestId) return
      snapshotRequests.delete(card.id)
      const current = objectMap.get(card.id)
      if (!canMutate(card.id) || current?.type !== 'card' || current.url !== card.url ||
          current.docId !== card.docId || current.target?.selector !== card.target?.selector) return
      if (current.target?.lockAspectRatio) pendingRatioSnapIds.add(card.id)
      updateCardTarget(card.id, { ...current.target, snapshotAsset: assetPath, capturedAt })
      announce('Updated card snapshot')
    })
  }

  function handleCardImageMetrics(cardId: string, metrics: CardImageMetrics) {
    afterInteraction(() => applyCardImageMetrics(cardId, metrics))
  }

  function applyCardImageMetrics(cardId: string, metrics: CardImageMetrics) {
    const prev = cardImageMetrics.get(cardId)
    if (
      prev &&
      prev.naturalWidth === metrics.naturalWidth &&
      prev.naturalHeight === metrics.naturalHeight &&
      prev.chromeHeight === metrics.chromeHeight
    ) {
      return
    }
    const next = new Map(cardImageMetrics)
    next.set(cardId, metrics)
    cardImageMetrics = next

    if (pendingInitialImageFitIds.has(cardId) && !effectiveReadOnly) {
      pendingInitialImageFitIds.delete(cardId)
      const current = scene.objects.find(o => o.id === cardId && o.type === 'card') as CardObject | undefined
      if (current && !locks.has(current.id)) {
        const fitted = fitCardToImageRatio(
          current,
          metrics.naturalWidth,
          metrics.naturalHeight,
          metrics.chromeHeight,
          160,
          88,
        )
        if (fitted.width !== current.width || fitted.height !== current.height) {
          const nextObjects = scene.objects.map(o => (o.id === cardId ? fitted : o))
          scene = {
            ...scene,
            objects: recomputeAttachedConnectors(nextObjects, new Set([cardId])),
          }
          editSeq++
          dirty = true
          rebuildIndex()
          reportStatus()
          scheduleSave()
        }
      }
    }

    if (pendingRatioSnapIds.has(cardId) && !effectiveReadOnly) {
      pendingRatioSnapIds.delete(cardId)
      const current = scene.objects.find(o => o.id === cardId && o.type === 'card') as CardObject | undefined
      if (current && !locks.has(current.id) && current.target?.lockAspectRatio) {
        const fitted = fitCardToImageRatio(
          current,
          metrics.naturalWidth,
          metrics.naturalHeight,
          metrics.chromeHeight,
          160,
          88,
        )
        if (fitted.width !== current.width || fitted.height !== current.height) {
          const nextObjects = scene.objects.map(o => (o.id === cardId ? fitted : o))
          replaceObjects(recomputeAttachedConnectors(nextObjects, new Set([cardId])), 'Fix image ratio')
        }
      }
    }
  }

  function toggleImageCardRatio(card: CardObject) {
    if (!canMutate(card.id)) return
    const currentlyLocked = Boolean(card.target?.lockAspectRatio)
    if (currentlyLocked) {
      pendingRatioSnapIds.delete(card.id)
      const nextTarget: CardTarget = { ...(card.target ?? {}) }
      delete nextTarget.lockAspectRatio
      const nextObjects = scene.objects.map(o =>
        o.id === card.id && o.type === 'card' ? { ...o, target: nextTarget } : o,
      )
      replaceObjects(nextObjects, 'Unlock image ratio')
      announce('Unlocked image aspect ratio')
      return
    }

    const metrics = cardImageMetrics.get(card.id)
    const nextTarget: CardTarget = {
      ...(card.target ?? {}),
      lockAspectRatio: true,
    }
    if (!metrics || metrics.naturalWidth <= 0 || metrics.naturalHeight <= 0) {
      pendingRatioSnapIds.add(card.id)
    }
    const nextObjects = scene.objects.map(o => {
      if (o.id !== card.id || o.type !== 'card') return o
      const withTarget: CardObject = { ...o, target: nextTarget }
      if (metrics && metrics.naturalWidth > 0 && metrics.naturalHeight > 0) {
        return fitCardToImageRatio(
          withTarget,
          metrics.naturalWidth,
          metrics.naturalHeight,
          metrics.chromeHeight,
          160,
          88,
        )
      }
      return withTarget
    })
    replaceObjects(recomputeAttachedConnectors(nextObjects, new Set([card.id])), 'Fix image ratio')
    announce('Fixed card to image aspect ratio')
  }

  function updateCardFields(cardId: string, patch: Partial<CardObject>) {
    if (!canMutate(cardId)) return
    const nextObjects = scene.objects.map(o =>
      o.id === cardId && o.type === 'card' ? { ...o, ...patch } : o,
    )
    replaceObjects(nextObjects, 'Update card details')
  }

  async function openLinkedSource(card: CardObject, includeTarget: boolean) {
    if (!card.docId) return
    if (card.cardKind === 'browser') {
      openBrowserCard(card)
      return
    }
    const cardKind: OpenLinkAction['cardKind'] | null =
      card.cardKind === 'design' ? 'design' : card.cardKind === 'presentation'
        ? 'presentation'
        : card.cardKind === 'document'
          ? 'document'
          : card.cardKind === 'spreadsheet'
            ? 'spreadsheet'
            : null
    if (!cardKind) return
    if (!await flush()) return
    canvasStatus.setReturnToCanvas({
      canvasId: documentId,
      canvasTitle: boardTitle || title || 'Canvas',
      camera: { ...camera },
      selection: [...selectedIds],
      focusedId: card.id,
      sourceDocId: card.docId,
    })
    onopenlink?.({
      cardKind,
      docId: card.docId,
      ...(includeTarget && card.target?.slideId ? { slideId: card.target.slideId } : {}),
      ...(includeTarget && card.target?.headingSlug ? { headingSlug: card.target.headingSlug } : {}),
      ...(includeTarget && card.target?.headingText ? { headingText: card.target.headingText } : {}),
      ...(includeTarget && card.target?.sheetName ? { sheetName: card.target.sheetName } : {}),
      ...(includeTarget && card.target?.rangeRef ? { rangeRef: card.target.rangeRef } : {}),
      ...(includeTarget && card.target?.chartId ? { chartId: card.target.chartId } : {}),
    })
  }

  function defaultCardDimensions(cardKind: CardObject['cardKind'], target?: CardTarget): { width: number; height: number } {
    if (cardKind === 'design') return { width: 320, height: 354 }
    if (cardKind === 'presentation') return { width: 320, height: 224 }
    if (cardKind === 'spreadsheet') {
      if (target?.mode === 'chart' || target?.chartId) return { width: 360, height: 260 }
      return { width: 320, height: 204 }
    }
    if (cardKind === 'media') {
      if (target?.mediaKind === 'audio') return { width: 284, height: 96 }
      return { width: 280, height: 210 }
    }
    if (cardKind === 'url' || cardKind === 'browser') {
      if (target?.snapshotAsset) return { width: 320, height: 224 }
      if (target?.excerpt) return { width: 300, height: 156 }
      return { width: 284, height: 124 }
    }
    return { width: 300, height: 196 }
  }

  function placeCard(
    item: InsertCardPayload,
    worldCenter?: Point,
  ) {
    if (effectiveReadOnly) return
    if (insertModalMode === 'relink' && relinkCardId) {
      const targetId = relinkCardId
      relinkCardId = null
      if (!canMutate(targetId)) return
      const nextObjects = scene.objects.map(obj => {
        if (obj.id !== targetId || obj.type !== 'card') return obj
        return {
          ...obj,
          cardKind: item.cardKind,
          docId: item.docId,
          asset: item.asset,
          url: item.url,
          description: item.description,
          title: item.title,
          target: item.target,
        }
      })
      replaceObjects(nextObjects, 'Relink card')
      announce(`Relinked card to ${item.title}`)
      return
    }

    const center = worldCenter ?? screenToWorld({ x: viewportWidth / 2, y: viewportHeight / 2 }, camera)
    const dims = defaultCardDimensions(item.cardKind, item.target)
    const card: CardObject = {
      id: generateObjectId('card'),
      type: 'card',
      cardKind: item.cardKind,
      docId: item.docId,
      asset: item.asset,
      url: item.url,
      description: item.description,
      title: item.title,
      target: item.target,
      x: Math.round(center.x - dims.width / 2),
      y: Math.round(center.y - dims.height / 2),
      width: dims.width,
      height: dims.height,
    }
    selectedIds = new Set([card.id])
    focusedId = card.id
    activeTool = 'select'
    if (isPureImageMediaCard(card)) {
      pendingInitialImageFitIds.add(card.id)
    }
    replaceObjects([...scene.objects, card], 'Insert card')
    announce(`Placed ${item.title} on canvas`)
  }

  function placeCards(items: InsertCardPayload[], worldCenter?: Point) {
    if (effectiveReadOnly || items.length === 0) return
    if (items.length === 1) {
      placeCard(items[0], worldCenter)
      return
    }
    const center = worldCenter ?? screenToWorld({ x: viewportWidth / 2, y: viewportHeight / 2 }, camera)
    const itemDims = items.map(item => defaultCardDimensions(item.cardKind, item.target))
    const batch = computeBatchPlacement(itemDims, {
      viewportWidth: Math.max(320, viewportWidth),
      viewportHeight: Math.max(240, viewportHeight),
      gap: 28,
      centerAt: center,
    })

    const placed: CardObject[] = items.map((item, idx) => {
      const pos = batch.positions[idx]
      const d = itemDims[idx]
      return {
        id: generateObjectId('card'),
        type: 'card',
        cardKind: item.cardKind,
        docId: item.docId,
        asset: item.asset,
        url: item.url,
        description: item.description,
        title: item.title,
        target: item.target,
        x: clampCoord(pos.x),
        y: clampCoord(pos.y),
        width: d.width,
        height: d.height,
      }
    })
    selectedIds = new Set(placed.map(c => c.id))
    focusedId = placed[0]?.id ?? null
    activeTool = 'select'
    for (const c of placed) {
      if (isPureImageMediaCard(c)) pendingInitialImageFitIds.add(c.id)
    }
    replaceObjects([...scene.objects, ...placed], `Insert ${placed.length} cards`)
    announce(`Placed ${placed.length} cards on canvas`)
  }

  function openInsertModal(tab: InsertTab = 'document') {
    if (effectiveReadOnly) return
    spacePanning = false
    insertModalMode = 'insert'
    insertModalInitialTab = tab
    relinkCardId = null
    showInsertModal = true
  }

  function openRelinkForCard(card: CardObject) {
    if (!canMutate(card.id)) return
    spacePanning = false
    insertModalMode = 'relink'
    insertModalInitialTab =
      card.cardKind === 'design' ? 'design' : card.cardKind === 'presentation'
        ? 'presentation'
        : card.cardKind === 'spreadsheet'
          ? 'spreadsheet'
          : card.cardKind === 'media'
            ? 'media'
            : card.cardKind === 'browser' || card.cardKind === 'url'
              ? 'browser'
              : 'document'
    relinkCardId = card.id
    showInsertModal = true
  }

  function updateCardTarget(cardId: string, nextTarget: CardTarget) {
    if (!canMutate(cardId)) return
    const nextObjects = scene.objects.map(o =>
      o.id === cardId && o.type === 'card' ? { ...o, target: nextTarget } : o,
    )
    replaceObjects(nextObjects, 'Update card target')
  }

  async function readFileAsBase64(file: File): Promise<string> {
    const buf = new Uint8Array(await file.arrayBuffer())
    let binary = ''
    for (let i = 0; i < buf.length; i += 0x8000) {
      binary += String.fromCharCode(...buf.subarray(i, i + 0x8000))
    }
    return btoa(binary)
  }

  async function importAndPlaceMediaFiles(files: File[], worldPt: Point) {
    const generation = loadSeq
    if (effectiveReadOnly) return
    const supported = files.filter(f => detectMediaKind(f.name) !== null || f.type.startsWith('image/') || f.type.startsWith('audio/') || f.type.startsWith('video/'))
    if (supported.length === 0) return
    const items: InsertCardPayload[] = []
    const failures: string[] = []
    for (const file of supported) {
      try {
        const ext = file.name.includes('.') ? '' : file.type === 'image/jpeg' ? '.jpg' : file.type === 'image/webp' ? '.webp' : '.png'
        const name = (file.name || `pasted-${Date.now()}`) + ext
        const b64 = await readFileAsBase64(file)
        const assetPath = await WorkspaceService.ImportMediaBytes(name, b64)
        const mKind = detectMediaKind(name) ?? (file.type.startsWith('audio/') ? 'audio' : file.type.startsWith('video/') ? 'video' : 'image')
        items.push({
          cardKind: 'media',
          asset: assetPath,
          title: name,
          target: { mediaKind: mKind },
        })
      } catch (cause) {
        failures.push(`${file.name || 'media file'}: ${errorMessage(cause)}`)
      }
    }
    if (generation !== loadSeq || effectiveReadOnly) return
    if (failures.length === 1) {
      showWorkspaceError(`Could not import ${failures[0]}`)
    } else if (failures.length > 1) {
      showWorkspaceError(`Could not import ${failures.length} files (${failures[0]})`)
    } else if (items.length > 0) {
      dismissWorkspaceError()
    }
    afterInteraction(() => {
      if (items.length === 1) placeCard(items[0], worldPt)
      else if (items.length > 1) placeCards(items, worldPt)
    })
  }

  let copyNotice = $state('')
  let copying = $state(false)
  let copyTimer: ReturnType<typeof setTimeout> | undefined
  let previousPaste = ''
  let pasteCount = 0

  function notifyCopy(message: string) {
    copyNotice = message
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { copyNotice = '' }, 3200)
  }

  async function copyPNG() {
    if (!loaded || conflict || copying || destroyed) return
    const seq = loadSeq
    copying = true
    try {
      if (!await flush()) throw new Error(saveError || flushError || 'Save the board before copying.')
      const ids = new Set(selectedIds)
      const snapshot = await captureCanvasSnapshot({
        scene, canvasId: documentId, vaultPath, mediaVersion, cardPreviews,
        cardImages: resolveLodCardImages(), theme: isDark ? 'dark' : 'light',
        scope: ids.size ? 'selection' : 'all', selectedIds: ids, format: 'png',
      })
      if (destroyed || seq !== loadSeq || !loaded || conflict) return
      await Clipboard.SetImage(snapshot.dataUrl)
      notifyCopy(ids.size ? `Copied ${ids.size} object${ids.size === 1 ? '' : 's'} as PNG` : 'Copied board as PNG')
    } catch (cause) {
      if (showExportModal) notifyCopy(errorMessage(cause))
      else showWorkspaceError(errorMessage(cause))
    } finally {
      copying = false
    }
  }

  function copyPNGEntry(): MenuEntry {
    return { label: 'Copy as PNG', icon: Copy, shortcut: isMac ? '⇧⌘C' : 'Ctrl+Shift+C', disabled: !loaded || conflict || copying, run: copyPNG }
  }

  async function copyObjects(cut: boolean) {
    if (!loaded || !selectedIds.size || (cut && effectiveReadOnly)) return
    const seq = loadSeq
    const before = scene
    const selection = selectedIds
    const { text, objects } = copyCanvasObjects(scene, selection)
    if (!objects.length) return
    try {
      if (!await Clipboard.SetText(text)) throw new Error('Could not copy the selected objects.')
      if (destroyed || seq !== loadSeq) return
      previousPaste = ''
      // A delayed or refused clipboard write must never remove subsequent edits.
      if (cut && before === scene && selection === selectedIds && !gesture && !editingId && !effectiveReadOnly) {
        deleteSelection(new Set(objects.map(o => o.id)))
      }
    } catch (cause) {
      showWorkspaceError(errorMessage(cause))
    }
  }

  async function handlePaste(event: ClipboardEvent) {
    if (event.defaultPrevented || gesture || !rootEl?.contains(document.activeElement) ||
        rootEl.closest('[hidden], [inert], [aria-hidden="true"]') || !rootEl.getClientRects().length) return
    if (effectiveReadOnly || showInsertModal || showExportModal || mediaViewerState.open) return
    const items = event.clipboardData?.items
    if (!items) return

    // Allow pasting images directly into an actively edited sticky note or text block
    const editingTarget = editingId ? objectMap.get(editingId) : null
    if (
      editingTarget &&
      (editingTarget.type === 'note' || editingTarget.type === 'text') &&
      event.target === editInputEl
    ) {
      const imageFiles: File[] = []
      for (const item of items) {
        if (item.kind === 'file' && item.type.startsWith('image/')) {
          const file = item.getAsFile()
          if (file) imageFiles.push(file)
        }
      }
      if (imageFiles.length === 0) return
      event.preventDefault()
      for (const file of imageFiles) {
        await importImageFileForRichObject(editingTarget.id, file)
      }
      return
    }

    if (isEditableTarget(event.target)) return
    const text = event.clipboardData?.getData('text/plain') ?? ''
    const objects = readCanvasObjects(text)
    if (objects) {
      event.preventDefault()
      pasteCount = text === previousPaste ? pasteCount + 1 : 0
      previousPaste = text
      const copies = pasteCanvasObjects(objects, getViewportWorldRect(camera, viewportWidth, viewportHeight), pasteCount)
      selectedIds = new Set(copies.map(obj => obj.id))
      focusedId = copies.at(-1)?.id ?? null
      replaceObjects([...scene.objects, ...copies], 'Paste objects')
      announce(`Pasted ${copies.length} object${copies.length === 1 ? '' : 's'}`)
      return
    }
    const imageFiles: File[] = []
    for (const item of items) {
      if (item.kind === 'file' && item.type.startsWith('image/')) {
        const file = item.getAsFile()
        if (file) imageFiles.push(file)
      }
    }
    if (imageFiles.length === 0) return
    event.preventDefault()
    const center = screenToWorld({ x: viewportWidth / 2, y: viewportHeight / 2 }, camera)
    await importAndPlaceMediaFiles(imageFiles, center)
  }

  // Drag-and-drop from DocumentTree, Presentations, Spreadsheets, Browser Trail, URLs, and OS media files
  function handleDragOver(event: DragEvent) {
    if (effectiveReadOnly) return
    const types = event.dataTransfer?.types
    if (!types) return
    if (
      types.includes('application/x-edzet-document') ||
      types.includes('application/x-edzet-slide') ||
      types.includes('application/x-edzet-sheet') ||
      types.includes('application/x-edzet-browser-node') ||
      types.includes('text/uri-list') ||
      types.includes('Files')
    ) {
      event.preventDefault()
      event.dataTransfer!.dropEffect = 'copy'
      if (types.includes('Files')) {
        const rect = stageEl?.getBoundingClientRect()
        if (rect) {
          const worldPt = screenToWorld(
            { x: event.clientX - rect.left, y: event.clientY - rect.top },
            camera,
          )
          const hit = hitTestTopObject(worldPt)
          dropTargetId =
            hit && (hit.type === 'note' || hit.type === 'text') && !locks.has(hit.id) ? hit.id : null
        }
      } else if (dropTargetId !== null) {
        dropTargetId = null
      }
    }
  }

  function handleDragLeave(event: DragEvent) {
    if (!dropTargetId) return
    const related = event.relatedTarget as Node | null
    if (!related || !stageEl?.contains(related)) {
      dropTargetId = null
    }
  }

  function handleDrop(event: DragEvent) {
    dropTargetId = null
    if (effectiveReadOnly) return
    const dt = event.dataTransfer
    if (!dt) return
    const rect = stageEl?.getBoundingClientRect()
    const screenPt: Point = rect
      ? { x: event.clientX - rect.left, y: event.clientY - rect.top }
      : { x: viewportWidth / 2, y: viewportHeight / 2 }
    const worldPt = screenToWorld(screenPt, camera)

    // 1. Pinned slide drag from PresentationWorkspace
    const rawSlide = dt.getData('application/x-edzet-slide')
    if (rawSlide && rawSlide.startsWith('{')) {
      event.preventDefault()
      try {
        const payload = JSON.parse(rawSlide) as { docId?: string; slideId?: string; slideTitle?: string; title?: string }
        if (payload.docId && payload.slideId) {
          placeCard({
            cardKind: 'presentation',
            docId: payload.docId,
            title: payload.slideTitle || payload.title || 'Slide',
            target: { mode: 'slide', slideId: payload.slideId, slideTitle: payload.slideTitle || undefined },
          }, worldPt)
          return
        }
      } catch { /* fall through */ }
    }

    // 2. Sheet tab drag from Spreadsheet SheetTabs
    const rawSheet = dt.getData('application/x-edzet-sheet')
    if (rawSheet) {
      event.preventDefault()
      try {
        const payload = JSON.parse(rawSheet) as { docId?: string; sheetName?: string; title?: string }
        if (payload.docId && payload.sheetName) {
          placeCard({
            cardKind: 'spreadsheet',
            docId: payload.docId,
            title: payload.title || payload.sheetName,
            target: { mode: 'range', sheetName: payload.sheetName },
          }, worldPt)
          return
        }
      } catch { /* fall through */ }
    }

    // 3. Browser Trail node drag from BrowserSidebar
    const rawBrowserNode = dt.getData('application/x-edzet-browser-node')
    if (rawBrowserNode) {
      event.preventDefault()
      try {
        const payload = JSON.parse(rawBrowserNode) as { docId?: string; nodeId?: string; title?: string; url?: string; faviconUrl?: string }
        const safeUrl = isSafeCardUrl(payload.url) ? payload.url!.trim() : ''
        if (safeUrl || payload.docId) {
          placeCard({
            cardKind: payload.docId ? 'browser' : 'url',
            docId: payload.docId || undefined,
            url: safeUrl || undefined,
            title: payload.title || safeUrl || 'Browser page',
            target: {
              ...(payload.docId ? { browserDocId: payload.docId } : {}),
              ...(payload.nodeId ? { trailNodeId: payload.nodeId } : {}),
            },
          }, worldPt)
          return
        }
      } catch { /* fall through */ }
    }

    // 4. Vault document drag from DocumentTree
    const rawDoc = dt.getData('application/x-edzet-document')
    if (rawDoc) {
      event.preventDefault()
      try {
        const payload = JSON.parse(rawDoc) as { id?: string; kind?: string; title?: string }
        if (!payload.id || payload.id === documentId) return
        if (payload.kind === 'canvas') return
        const cardKind: InsertCardPayload['cardKind'] =
          payload.kind === 'design' ? 'design' : payload.kind === 'presentation'
            ? 'presentation'
            : payload.kind === 'spreadsheet'
              ? 'spreadsheet'
              : payload.kind === 'browser'
                ? 'browser'
                : 'document'
        placeCard(
          {
            cardKind,
            docId: payload.id,
            title: payload.title || 'Untitled',
            target:
              cardKind === 'presentation'
                ? { mode: 'cover' }
                : cardKind === 'document'
                  ? { mode: 'start' }
                  : cardKind === 'browser'
                    ? { browserDocId: payload.id }
                    : undefined,
          },
          worldPt,
        )
        return
      } catch { /* fall through */ }
    }

    // 5. OS media files dropped from disk (if dropped directly onto a note/text, embed inside it!)
    if (dt.files && dt.files.length > 0) {
      event.preventDefault()
      const droppedFiles = Array.from(dt.files)
      const hit = hitTestTopObject(worldPt)
      const imageFiles = droppedFiles.filter(
        f => f.type.startsWith('image/') || detectMediaKind(f.name) === 'image',
      )
      if (hit && (hit.type === 'note' || hit.type === 'text') && !locks.has(hit.id) && imageFiles.length > 0) {
        void (async () => {
          for (const f of imageFiles) {
            await importImageFileForRichObject(hit.id, f)
          }
        })()
        return
      }
      void importAndPlaceMediaFiles(droppedFiles, worldPt)
      return
    }

    // 6. Dropped URL (`text/uri-list` or URL text) — strictly inert, never fetched!
    const uriList = dt.getData('text/uri-list') || dt.getData('text/plain')
    if (uriList) {
      const firstUrl = uriList
        .split(/\r?\n/)
        .map(l => l.trim())
        .find(l => l && !l.startsWith('#') && /^https?:\/\//i.test(l))
      if (firstUrl) {
        event.preventDefault()
        let hostTitle = firstUrl
        try { hostTitle = new URL(firstUrl).host || firstUrl } catch { /* keep */ }
        placeCard({
          cardKind: 'url',
          url: firstUrl,
          title: hostTitle,
        }, worldPt)
      }
    }
  }

  // ---------------------------------------------------------------------------
  // Pointer Interaction Engine
  // ---------------------------------------------------------------------------

  function localScreenPoint(event: PointerEvent | MouseEvent): Point {
    const rect = stageEl?.getBoundingClientRect()
    if (!rect) return { x: 0, y: 0 }
    return { x: event.clientX - rect.left, y: event.clientY - rect.top }
  }

  function hitTestTopObject(worldPt: Point): CanvasObject | null {
    const tol = 8 / Math.max(0.25, camera.zoom)
    const candidates = spatialIndex.queryPoint(worldPt.x, worldPt.y, tol)
    for (let i = candidates.length - 1; i >= 0; i--) {
      if (hitTestObject(worldPt, candidates[i], objectMap, tol)) {
        return candidates[i]
      }
    }
    return null
  }

  function hitTestSelectionHandle(worldPt: Point): HandleKind | null {
    const bounds = resizableSelectionBounds
    if (!bounds) return null
    const handles = getResizeHandles(bounds)
    const hitR = 9 / Math.max(0.25, camera.zoom)
    const hitRSq = hitR * hitR
    for (const h of handles) {
      const dx = worldPt.x - h.x
      const dy = worldPt.y - h.y
      if (dx * dx + dy * dy <= hitRSq) return h.kind
    }
    return null
  }

  function startConnectorFromAnchor(
    obj: CanvasObject,
    side: Exclude<ConnectorSide, 'auto'>,
    event: PointerEvent,
  ) {
    if (gesture || event.button !== 0 || effectiveReadOnly) return
    event.preventDefault()
    event.stopPropagation()
    const edgePt = getObjectAnchors(obj).find(anchor => anchor.side === side)!
    const fromEnd: ConnectorEnd = {
      x: edgePt.x,
      y: edgePt.y,
      objectId: obj.id,
      side,
    }
    const worldPt = screenToWorld(localScreenPoint(event), camera)
    activeConnector = {
      from: edgePt,
      to: worldPt,
      routing: connectorRouting,
    }
    snappedAnchor = { objectId: obj.id, side, x: edgePt.x, y: edgePt.y }
    beginGesture({
      kind: 'connector',
      fromEnd,
      startWorld: edgePt,
      pointerId: event.pointerId,
    })
    scheduleRender()
  }

  function groupSelectionIntoFrame() {
    if (effectiveReadOnly) return
    const members = selectedObjects.filter(o => o.type !== 'frame' && !locks.has(o.id))
    if (members.length === 0) return
    const bounds = computeSceneBounds(members, objectMap)
    if (!bounds) return
    const padX = 36
    const padTop = 52
    const padBottom = 36
    const frame: FrameObject = {
      id: generateObjectId('frame'),
      type: 'frame',
      title: 'Frame',
      dir: 'auto',
      x: Math.round(bounds.x - padX),
      y: Math.round(bounds.y - padTop),
      width: Math.round(bounds.width + padX * 2),
      height: Math.round(bounds.height + padTop + padBottom),
    }
    const memberIds = new Set(members.map(m => m.id))
    const updated = scene.objects.map(o =>
      memberIds.has(o.id) ? { ...o, frameId: frame.id } : o,
    )
    selectedIds = new Set([frame.id])
    focusedId = frame.id
    replaceObjects([frame, ...updated], 'Group selection into frame')
    announce('Grouped selection into frame')
  }

  function setBoardBackground(bg: BackgroundKind) {
    if (effectiveReadOnly) return
    commitScene(
      {
        ...scene,
        meta: {
          ...scene.meta,
          background: bg,
        },
      },
      `Set background to ${bg}`,
    )
    announce(`Board background: ${bg}`)
  }

  function toggleAnimateConnectors() {
    if (effectiveReadOnly) return
    const next = !animateConnectors
    commitScene(
      {
        ...scene,
        meta: {
          ...scene.meta,
          extra: {
            ...(scene.meta.extra ?? {}),
            animateConnectors: next,
          },
        },
      },
      next ? 'Enable arrow animation' : 'Disable arrow animation',
    )
    announce(next ? 'Arrow animations enabled' : 'Arrow animations disabled')
  }

  function runAutoFlow(mode: AutoFlowMode = 'smart') {
    if (!canAutoFlow) return
    if (editingId) commitInlineEdit()
    const isSel = autoFlowSelection
    const result = computeAutoFlowLayout(scene.objects, {
      mode,
      viewportWidth: Math.max(320, viewportWidth),
      viewportHeight: Math.max(240, viewportHeight),
      selectedIds: isSel ? selectedIds : undefined,
    })
    if (result.changed) {
      replaceObjects(
        result.objects,
        isSel ? 'Auto-flow selection' : 'Auto-flow layout',
      )
    }
    if (result.bounds) {
      const targetCam = fitInView(result.bounds, isSel ? 84 : 72)
      animateCameraTo(targetCam, 280)
    }
    if (result.changed) {
      announce(
        isSel
          ? `Auto-flowed ${result.movedIds.length} selected objects`
          : `Auto-flowed ${result.movedIds.length} objects to fit view`,
      )
    } else {
      announce('Objects are already arranged')
    }
  }

  function selection(): Selection {
    return { ids: selectedIds, focus: focusedId }
  }

  function restoreSelection(next: Selection) {
    selectedIds = next.ids
    focusedId = next.focus
  }

  function selectPointerTarget(id: string, shift: boolean) {
    restoreSelection(selectHit(selection(), id, shift))
    return selectedIds.has(id)
  }

  function startMove(event: PointerEvent, worldPt: Point) {
    const movable = movableSelection()
    if (movable.size === 0) return
    event.preventDefault()
    // Preserve clicks and double-clicks on the original node.
    const target = event.currentTarget instanceof Element ? event.currentTarget : stageEl
    beginGesture({
      kind: 'move',
      startWorld: worldPt,
      beforeScene: scene,
      movingIds: movable,
      moved: false,
      pointerId: event.pointerId,
    }, target)
  }

  function handleRichObjectPointerDown(event: PointerEvent, obj: NoteObject | TextObject) {
    if (!loaded) return
    if (gesture) return
    if (event.button === 1 || effectiveTool === 'hand') {
      handleStagePointerDown(event)
      return
    }
    if (event.button !== 0) return
    if (effectiveTool !== 'select') return
    event.stopPropagation()
    rootEl?.focus({ preventScroll: true })
    if (editingId && editingId !== obj.id) commitInlineEdit()

    const screenPt = localScreenPoint(event)
    const worldPt = screenToWorld(screenPt, camera)

    if (!selectPointerTarget(obj.id, event.shiftKey)) return
    if (!canMutate(obj.id)) return

    startMove(event, worldPt)
  }

  function handleRichObjectContextMenu(event: MouseEvent, obj: NoteObject | TextObject) {
    spacePanning = false
    if (!selectedIds.has(obj.id)) {
      selectedIds = new Set([obj.id])
      focusedId = obj.id
    }
    contextMenu.open(event, buildObjectMenuEntries(obj))
  }

  function startResizeGesture(handle: HandleKind, event: PointerEvent) {
    if (gesture || event.button !== 0 || effectiveReadOnly) return
    event.preventDefault()
    event.stopPropagation()
    const worldPt = screenToWorld(localScreenPoint(event), camera)
    const targets = selectedObjects.filter(o => o.type !== 'connector' && !locks.has(o.id))
    if (targets.length === 0) return
    const bounds = resizableSelectionBounds
    if (!bounds) return
    beginGesture({
      kind: 'resize',
      handle,
      startWorld: worldPt,
      beforeScene: scene,
      targetIds: targets.map(o => o.id),
      bounds,
      pointerId: event.pointerId,
    })
  }

  // The transparent annotation surfaces intentionally pass pointer events
  // through. Intercept before a covered card control can consume the event.
  function routeOverlayEvent(event: MouseEvent) {
    if (effectiveTool !== 'select' || !(event.target instanceof Element) || isFloatingChromeTarget(event.target)) return
    const id = event.target.closest<HTMLElement>('.dom-overlay-stack [data-object-id]')?.dataset.objectId
    if (!id) return
    const hit = hitTestTopObject(screenToWorld(localScreenPoint(event), camera))
    if (!hit || domOverlayIds.has(hit.id) || (objectZIndexMap.get(hit.id) ?? 0) <= (objectZIndexMap.get(id) ?? 0)) return
    event.stopPropagation()
    event.preventDefault()
    if (event.type === 'pointerdown') handleStagePointerDown(event as PointerEvent)
    if (event.type === 'dblclick') handleStageDoubleClick(event)
    if (event.type === 'contextmenu') handleStageContextMenu(event)
  }

  function handleCardPointerDown(event: PointerEvent, card: CardObject) {
    if (!loaded) return
    if (gesture) return
    if (event.button === 1 || effectiveTool === 'hand') {
      handleStagePointerDown(event)
      return
    }
    if (event.button !== 0) return
    if (effectiveTool !== 'select') return
    event.stopPropagation()
    rootEl?.focus({ preventScroll: true })
    if (editingId) commitInlineEdit()

    const screenPt = localScreenPoint(event)
    const worldPt = screenToWorld(screenPt, camera)

    if (!selectPointerTarget(card.id, event.shiftKey)) return
    if (!canMutate(card.id)) return

    const targetEl = event.target instanceof Element
      ? event.target
      : event.target instanceof Node
        ? event.target.parentElement
        : null
    if (targetEl?.closest('[data-selectable]') && !targetEl.closest('.card-header')) {
      return
    }

    startMove(event, worldPt)
  }

  function handleStagePointerDown(event: PointerEvent) {
    if (!loaded) return
    if (gesture) return
    if (editingId && event.target === editInputEl) return
    if (isFloatingChromeTarget(event.target)) return
    if (editingId) commitInlineEdit()

    const willStartInlineCreate =
      !effectiveReadOnly &&
      event.button === 0 &&
      (effectiveTool === 'text' || effectiveTool === 'note')
    if (willStartInlineCreate) {
      // Prevent Chromium/Electron compatibility mousedown from shifting focus
      // back to rootEl right after tick() focuses the new inline editor.
      event.preventDefault()
    } else {
      rootEl?.focus({ preventScroll: true })
    }

    const screenPt = localScreenPoint(event)
    const worldPt = screenToWorld(screenPt, camera)

    // Middle mouse or Hand tool / Space-pan always pans
    if (event.button === 1 || (event.button === 0 && effectiveTool === 'hand')) {
      event.preventDefault()
      beginGesture({
        kind: 'pan',
        buttonMask: event.button === 1 ? 4 : 1,
        startScreen: screenPt,
        startCamera: { ...camera },
        pointerId: event.pointerId,
      })
      return
    }

    if (event.button !== 0) return

    if (effectiveTool === 'select') {
      const handle = hitTestSelectionHandle(worldPt)
      if (handle) {
        startResizeGesture(handle, event)
        return
      }
      const hit = hitTestTopObject(worldPt)
      if (hit) {
        if (!selectPointerTarget(hit.id, event.shiftKey)) return
        if (!effectiveReadOnly && !locks.has(hit.id) && hit.type !== 'connector') {
          startMove(event, worldPt)
        }
      } else {
        const prior = selection()
        if (!event.shiftKey) {
          selectedIds = new Set()
          focusedId = null
          showInspector = false
        }
        marqueeRect = { x: worldPt.x, y: worldPt.y, width: 0, height: 0 }
        beginGesture({
          kind: 'marquee',
          startWorld: worldPt,
          additive: event.shiftKey,
          prior,
          pointerId: event.pointerId,
        })
      }
      return
    }

    if (effectiveReadOnly) return

    if (effectiveTool === 'pen') {
      event.preventDefault()
      const pressure = event.pressure > 0 ? event.pressure : 0.5
      const pts: [number, number, number][] = [[worldPt.x, worldPt.y, pressure]]
      activeStroke = { points: pts, color: penColor, width: penWidth }
      beginGesture({ kind: 'pen', points: pts, pointerId: event.pointerId })
      scheduleRender()
      return
    }

    if (effectiveTool === 'eraser') {
      event.preventDefault()
      const prior = selection()
      const beforeScene = scene
      eraserTrail = [worldPt]
      const erased = eraseStrokesAlongSegment(worldPt, worldPt)
      beginGesture({
        kind: 'eraser',
        beforeScene,
        lastWorld: worldPt,
        erasedAny: erased,
        prior,
        pointerId: event.pointerId,
      })
      scheduleRender()
      return
    }

    if (effectiveTool === 'text') {
      const obj: TextObject = {
        id: generateObjectId('text'),
        type: 'text',
        x: Math.round(worldPt.x),
        y: Math.round(worldPt.y - 12),
        width: 240,
        height: 44,
        text: '',
        dir: 'auto',
        style: { fontSize: 18, fontFamily: 'sans' },
      }
      createInlineObject(obj)
      return
    }

    if (effectiveTool === 'note') {
      const w = 220
      const h = 168
      const obj: NoteObject = {
        id: generateObjectId('note'),
        type: 'note',
        x: Math.round(worldPt.x - w / 2),
        y: Math.round(worldPt.y - h / 2),
        width: w,
        height: h,
        text: '',
        dir: 'auto',
        style: { noteColor, fontSize: 15 },
      }
      createInlineObject(obj)
      return
    }

    if (effectiveTool === 'shape') {
      event.preventDefault()
      const sw = resolveShapeSwatch(shapePalette, isDark)
      const obj: ShapeObject = {
        id: generateObjectId('shape'),
        type: 'shape',
        shape: shapeKind,
        x: Math.round(worldPt.x),
        y: Math.round(worldPt.y),
        width: 1,
        height: 1,
        label: '',
        dir: 'auto',
        style: {
          fillColor: sw.fill,
          strokeColor: sw.border,
          textColor: sw.text,
          strokeWidth: 1.75,
        },
      }
      const prior = selection()
      const beforeScene = scene
      scene = { ...scene, objects: [...scene.objects, obj] }
      selectedIds = new Set([obj.id])
      focusedId = obj.id
      rebuildIndex()
      beginGesture({
        kind: 'shape',
        prior,
        startWorld: worldPt,
        beforeScene,
        objectId: obj.id,
        pointerId: event.pointerId,
      })
      return
    }

    if (effectiveTool === 'frame') {
      event.preventDefault()
      const obj: FrameObject = {
        id: generateObjectId('frame'),
        type: 'frame',
        title: 'Frame',
        dir: 'auto',
        x: Math.round(worldPt.x),
        y: Math.round(worldPt.y),
        width: 1,
        height: 1,
      }
      const prior = selection()
      const beforeScene = scene
      // Insert frames at the back so objects stay above them
      scene = { ...scene, objects: [obj, ...scene.objects] }
      selectedIds = new Set([obj.id])
      focusedId = obj.id
      rebuildIndex()
      beginGesture({
        kind: 'frame',
        prior,
        startWorld: worldPt,
        beforeScene,
        objectId: obj.id,
        pointerId: event.pointerId,
      })
      return
    }

    if (effectiveTool === 'connector') {
      event.preventDefault()
      const snapR = 24 / Math.max(0.25, camera.zoom)
      const fromEnd = attachConnectorEnd(worldPt, scene.objects, snapR)
      activeConnector = {
        from: { x: fromEnd.x, y: fromEnd.y },
        to: { x: worldPt.x, y: worldPt.y },
        routing: connectorRouting,
      }
      snappedAnchor = fromEnd.objectId && fromEnd.side && fromEnd.side !== 'auto'
        ? { objectId: fromEnd.objectId, side: fromEnd.side, x: fromEnd.x, y: fromEnd.y }
        : null
      beginGesture({
        kind: 'connector',
        fromEnd,
        startWorld: worldPt,
        pointerId: event.pointerId,
      })
      scheduleRender()
    }
  }

  function eraseStrokesAlongSegment(a: Point, b: Point): boolean {
    const radius = 12 / Math.max(0.25, camera.zoom)
    const minX = Math.min(a.x, b.x) - radius
    const minY = Math.min(a.y, b.y) - radius
    const candidates = spatialIndex.queryRect({
      x: minX,
      y: minY,
      width: Math.abs(b.x - a.x) + radius * 2,
      height: Math.abs(b.y - a.y) + radius * 2,
    })
    const toRemove = new Set<string>()
    for (const obj of candidates) {
      if (obj.type === 'stroke' && !locks.has(obj.id) && strokeIntersectsSegment(obj, a, b, radius)) {
        toRemove.add(obj.id)
      }
    }
    if (toRemove.size === 0) return false
    selectedIds = new Set([...selectedIds].filter(id => !toRemove.has(id)))
    if (focusedId && toRemove.has(focusedId)) focusedId = null
    scene = {
      ...scene,
      objects: scene.objects.filter(o => !toRemove.has(o.id)),
    }
    rebuildIndex()
    return true
  }

  type MoveGesture = Extract<GestureState, { kind: 'move' }>

  function updateMove(move: MoveGesture, worldPt: Point) {
    const dx = worldPt.x - move.startWorld.x
    const dy = worldPt.y - move.startWorld.y
    if (!move.moved) {
      if (Math.hypot(dx, dy) < 2 / camera.zoom) return
      draggingIds = new Set(move.movingIds)
      move.moved = true
    }
    scene = moveObjects(move.beforeScene, move.movingIds, dx, dy)
    updateIndex()
    scheduleRender()
  }

  function handleStageHover(event: PointerEvent) {
    if (gesture) return
    const worldPt = screenToWorld(localScreenPoint(event), camera)
    // Hover detection for connector anchor indicators & select-mode arrow illumination
    if (effectiveTool === 'connector') {
      const hit = hitTestTopObject(worldPt)
      const nextHover = hit && hit.type !== 'connector' && hit.type !== 'stroke' ? hit.id : null
      if (nextHover !== hoveredId) hoveredId = nextHover
      if (hoveredConnectorId !== null) hoveredConnectorId = null
      const snapR = 24 / Math.max(0.25, camera.zoom)
      const snap = attachConnectorEnd(worldPt, scene.objects, snapR)
      snappedAnchor = snap.objectId && snap.side && snap.side !== 'auto'
        ? { objectId: snap.objectId, side: snap.side, x: snap.x, y: snap.y }
        : null
      scheduleRender()
    } else if (effectiveTool === 'select') {
      if (hoveredId !== null) {
        hoveredId = null
        snappedAnchor = null
      }
      const hit = hitTestTopObject(worldPt)
      const nextConn = hit?.type === 'connector' ? hit.id : null
      if (nextConn !== hoveredConnectorId) {
        hoveredConnectorId = nextConn
        scheduleRender()
      }
    } else {
      if (hoveredId !== null) {
        hoveredId = null
        snappedAnchor = null
      }
      if (hoveredConnectorId !== null) {
        hoveredConnectorId = null
        scheduleRender()
      }
    }
  }

  function updateGesture(gesture: GestureState, event: PointerEvent) {
    if (!loaded) return
    if (gesture.kind === 'pen') {
      const rect = stageEl?.getBoundingClientRect()
      if (!rect) return
      for (const sample of pointerSamples(gesture, event)) {
        const pt = screenToWorld({ x: sample.clientX - rect.left, y: sample.clientY - rect.top }, camera)
        gesture.points.push([pt.x, pt.y, sample.pressure || 0.5])
      }
      activeStroke = { points: gesture.points, color: penColor, width: penWidth }
      scheduleRender()
      return
    }
    const screenPt = localScreenPoint(event)
    const worldPt = screenToWorld(screenPt, camera)
    if (gesture.kind === 'move') {
      updateMove(gesture, worldPt)
      return
    }

    if (gesture.kind === 'pan') {
      const dx = (screenPt.x - gesture.startScreen.x) / gesture.startCamera.zoom
      const dy = (screenPt.y - gesture.startScreen.y) / gesture.startCamera.zoom
      applyCameraState({
        x: gesture.startCamera.x - dx,
        y: gesture.startCamera.y - dy,
        zoom: gesture.startCamera.zoom,
      }, false)
      return
    }

    if (gesture.kind === 'marquee') {
      const x = Math.min(gesture.startWorld.x, worldPt.x)
      const y = Math.min(gesture.startWorld.y, worldPt.y)
      const w = Math.abs(worldPt.x - gesture.startWorld.x)
      const h = Math.abs(worldPt.y - gesture.startWorld.y)
      const box: Rect = { x, y, width: w, height: h }
      marqueeRect = box
      const hits = spatialIndex.queryRect(box)
      const next = new Set(gesture.additive ? gesture.prior.ids : [])
      for (const obj of hits) {
        if (obj.type === 'connector') {
          if (connectorIntersectsRect(obj, box, objectMap)) next.add(obj.id)
        } else {
          next.add(obj.id)
        }
      }
      selectedIds = next
      scheduleRender()
      return
    }

    if (gesture.kind === 'resize') {
      const { startWorld, handle, beforeScene, targetIds, bounds } = gesture
      const dx = worldPt.x - startWorld.x
      const dy = worldPt.y - startWorld.y
      const touched = new Set(targetIds)
      const minSize = (obj: CanvasObject) => ({
        width: obj.type === 'card' ? 160 : obj.type === 'note' ? 120 : 48,
        height: Math.max(obj.type === 'card' ? 88 : obj.type === 'note' ? 64 : 28,
          handle !== 'e' && handle !== 'w' ? measuredHeights.get(obj.id) ?? 0 : 0),
      })
      const resized = targetIds.length > 1
        ? resizeGroup(beforeScene.objects, touched, bounds, handle, dx, dy, event.shiftKey, minSize)
        : beforeScene.objects.map(obj => {
            if (!touched.has(obj.id)) return obj
            const { width, height } = minSize(obj)
            if (obj.type === 'card' && obj.target?.lockAspectRatio) {
              const metrics = cardImageMetrics.get(obj.id)
              if (metrics && metrics.naturalWidth > 0 && metrics.naturalHeight > 0) {
                return resizeCardWithImageRatio(obj, handle, dx, dy,
                  metrics.naturalWidth / metrics.naturalHeight, metrics.chromeHeight, width, height)
              }
              return resizeObject(obj, handle, dx, dy, true, width, height)
            }
            return resizeObject(obj, handle, dx, dy, event.shiftKey, width, height)
          })
      scene = { ...beforeScene, objects: recomputeAttachedConnectors(resized, touched) }
      updateIndex()
      scheduleRender()
      return
    }

    if (gesture.kind === 'eraser') {
      eraserTrail = eraserTrail ? [...eraserTrail.slice(-24), worldPt] : [worldPt]
      if (eraseStrokesAlongSegment(gesture.lastWorld, worldPt)) {
        gesture.erasedAny = true
      }
      gesture.lastWorld = worldPt
      scheduleRender()
      return
    }

    if (gesture.kind === 'shape' || gesture.kind === 'frame') {
      const x = clampCoord(Math.min(gesture.startWorld.x, worldPt.x))
      const y = clampCoord(Math.min(gesture.startWorld.y, worldPt.y))
      const width = clampDim(Math.max(1, Math.abs(worldPt.x - gesture.startWorld.x)))
      const height = clampDim(Math.max(1, Math.abs(worldPt.y - gesture.startWorld.y)))
      const targetId = gesture.objectId
      scene = {
        ...scene,
        objects: scene.objects.map(o =>
          o.id === targetId ? { ...o, x, y, width, height } : o,
        ),
      }
      updateIndex()
      scheduleRender()
      return
    }

    if (gesture.kind === 'connector') {
      const snapR = 24 / Math.max(0.25, camera.zoom)
      const exclude = gesture.fromEnd.objectId ? new Set([gesture.fromEnd.objectId]) : undefined
      const toEnd = attachConnectorEnd(worldPt, scene.objects, snapR, exclude)
      activeConnector = {
        from: { x: gesture.fromEnd.x, y: gesture.fromEnd.y },
        to: { x: toEnd.x, y: toEnd.y },
        routing: connectorRouting,
      }
      snappedAnchor = toEnd.objectId && toEnd.side && toEnd.side !== 'auto'
        ? { objectId: toEnd.objectId, side: toEnd.side, x: toEnd.x, y: toEnd.y }
        : null
      scheduleRender()
    }
  }

  function endGesture(current: GestureState) {
    gesture = null
    gestureActive = false
    const owner = captureOwner
    captureOwner = null
    if (owner?.hasPointerCapture?.(current.pointerId)) {
      try {
        owner.releasePointerCapture(current.pointerId)
      } catch {
        // Ignore if capture was already released by the browser.
      }
    }
  }

  function cancelGesture() {
    if (!gesture) return
    const current = gesture
    endGesture(current)
    if ('beforeScene' in current) {
      scene = current.beforeScene
      rebuildIndex()
    }
    if ('prior' in current) restoreSelection(current.prior)
    activeStroke = null
    activeConnector = null
    snappedAnchor = null
    marqueeRect = null
    eraserTrail = null
    if (draggingIds.size > 0) draggingIds = new Set()
    drainMutations()
    if (dirty && !flushing) scheduleSave()
    scheduleRender()
  }

  function finishGesture(release?: PointerEvent) {
    if (!gesture) return
    const current = gesture
    // A quick flick's last sample may only arrive with pointerup.
    const endpoint = release ? screenToWorld(localScreenPoint(release), camera) : null
    if (release && current.kind === 'resize' && endpoint &&
      (endpoint.x !== current.startWorld.x || endpoint.y !== current.startWorld.y || scene !== current.beforeScene)) {
      updateGesture(current, release)
    }
    endGesture(current)
    try {
      commitGesture(current, endpoint, release)
    } finally {
      drainMutations()
    }
  }

  function commitGesture(current: GestureState, endpoint: Point | null, release?: PointerEvent) {
    if (current.kind === 'move') {
      if (endpoint) updateMove(current, endpoint)
      if (current.moved) {
        draggingIds = new Set()
        commitScene(scene, 'Move objects', current.beforeScene)
      } else if (dirty && !flushing) {
        scheduleSave()
      }
      return
    }

    if (current.kind === 'pan') {
      scheduleCameraPersist()
      if (dirty && !flushing) scheduleSave()
      return
    }

    if (current.kind === 'marquee') {
      marqueeRect = null
      if (dirty && !flushing) scheduleSave()
      scheduleRender()
      return
    }

    if (current.kind === 'resize') {
      commitScene(scene, 'Resize objects', current.beforeScene)
      // Re-expand any note/text whose wrapped content became taller after horizontal resize
      queueMicrotask(() => reconcileMeasuredHeights(current.targetIds))
      return
    }

    if (current.kind === 'pen') {
      activeStroke = null
      const last = current.points[current.points.length - 1]
      if (endpoint && (endpoint.x !== last[0] || endpoint.y !== last[1])) {
        current.points.push([endpoint.x, endpoint.y, release?.pressure || last[2]])
      }
      const normalized = normalizeStrokePoints(current.points, 0.55)
      if (normalized.points.length > 0) {
        const stroke: StrokeObject = {
          id: generateObjectId('stroke'),
          type: 'stroke',
          x: normalized.x,
          y: normalized.y,
          width: normalized.width,
          height: normalized.height,
          points: normalized.points,
          style: {
            strokeColor: penColor,
            strokeWidth: penWidth,
          },
        }
        replaceObjects([...scene.objects, stroke], 'Draw stroke')
      } else {
        if (dirty && !flushing) scheduleSave()
        scheduleRender()
      }
      return
    }

    if (current.kind === 'eraser') {
      eraserTrail = null
      if (current.erasedAny) {
        const finalScene = scene
        scene = current.beforeScene
        commitScene(finalScene, 'Erase strokes')
        announce('Erased ink strokes')
      } else {
        if (dirty && !flushing) scheduleSave()
        scheduleRender()
      }
      return
    }

    if (current.kind === 'shape' || current.kind === 'frame') {
      const targetId = current.objectId
      const created = scene.objects.find(o => o.id === targetId)
      if (created) {
        const wasClick = created.width < 12 && created.height < 12
        let finalObj = created
        if (wasClick) {
          if (current.kind === 'frame') {
            finalObj = { ...created, width: 440, height: 300 }
          } else {
            const actualShape = created.type === 'shape' ? created.shape : shapeKind
            const isSym = actualShape === 'diamond' || actualShape === 'ellipse' || actualShape === 'triangle'
            finalObj = { ...created, width: isSym ? 148 : 184, height: isSym ? 132 : 76 }
          }
        }
        const finalScene: CanvasScene = {
          ...scene,
          objects: scene.objects.map(o => (o.id === targetId ? finalObj : o)),
        }
        scene = current.beforeScene
        commitScene(finalScene, current.kind === 'frame' ? 'Add frame' : 'Add shape')
        activeTool = 'select'
      }
      return
    }

    if (current.kind === 'connector') {
      const worldPt = endpoint ?? activeConnector?.to ?? current.startWorld
      const snapR = 24 / Math.max(0.25, camera.zoom)
      const exclude = current.fromEnd.objectId ? new Set([current.fromEnd.objectId]) : undefined
      const toEnd = attachConnectorEnd(worldPt, scene.objects, snapR, exclude)
      activeConnector = null
      snappedAnchor = null

      const dist = Math.hypot(toEnd.x - current.fromEnd.x, toEnd.y - current.fromEnd.y)
      if (dist >= 10) {
        const draftConn: ConnectorObject = {
          id: generateObjectId('conn'),
          type: 'connector',
          x: 0,
          y: 0,
          width: 0,
          height: 0,
          from: current.fromEnd,
          to: toEnd,
          routing: connectorRouting,
          startArrow: 'none',
          endArrow: connectorEndArrow,
          style: { strokeWidth: 1.85 },
        }
        const bbox = computeConnectorBounds(draftConn, objectMap)
        const conn: ConnectorObject = {
          ...draftConn,
          x: bbox.x,
          y: bbox.y,
          width: bbox.width,
          height: bbox.height,
        }
        selectedIds = new Set([conn.id])
        focusedId = conn.id
        replaceObjects([...scene.objects, conn], 'Add connector')
        activeTool = 'select'
      } else {
        if (dirty && !flushing) scheduleSave()
        scheduleRender()
      }
    }
  }

  function handleStageDoubleClick(event: MouseEvent) {
    if (isFloatingChromeTarget(event.target)) return
    if (effectiveTool !== 'select') return
    const worldPt = screenToWorld(localScreenPoint(event), camera)
    const hit = hitTestTopObject(worldPt)
    if (!hit) return
    if (hit.type === 'card') {
      void activateCard(hit)
      return
    }
    beginInlineEdit(hit, false)
  }

  // ---------------------------------------------------------------------------
  // Context Menu
  // ---------------------------------------------------------------------------

  function buildObjectMenuEntries(obj: CanvasObject): MenuEntry[] {
    const entries: MenuEntry[] = [copyPNGEntry(), 'divider']
    if (obj.type === 'card') {
      entries.push({
        label: 'Inspect card',
        icon: Eye,
        shortcut: 'I',
        run: () => {
          selectedIds = new Set([obj.id])
          showInspector = true
          if (viewportWidth < 820) showObjectList = false
        },
      })
      if (obj.cardKind !== 'url') {
        entries.push({
          label: obj.cardKind === 'media' ? 'Open media viewer' : 'Open linked source',
          icon: ExternalLink,
          shortcut: 'Enter',
          run: () => { void activateCard(obj) },
        })
      }
      if (!effectiveReadOnly && isImageCard(obj, cardPreviews.get(obj.id))) {
        entries.push({
          label: obj.target?.lockAspectRatio ? 'Unlock image ratio' : 'Fix image ratio',
          icon: Ratio,
          disabled: locks.has(obj.id),
          run: () => toggleImageCardRatio(obj),
        })
      }
      if (!effectiveReadOnly && obj.cardKind !== 'url') {
        entries.push({
          label: 'Relink card…',
          disabled: locks.has(obj.id),
          icon: Link2,
          run: () => openRelinkForCard(obj),
        })
      }
      entries.push('divider')
    } else if (
      !effectiveReadOnly &&
      !locks.has(obj.id) &&
      (obj.type === 'note' || obj.type === 'text' || obj.type === 'shape' || obj.type === 'frame' || obj.type === 'connector')
    ) {
      entries.push({
        label: 'Edit text',
        icon: Type,
        shortcut: 'Enter',
        run: () => beginInlineEdit(obj, false),
      })
      entries.push('divider')
    }

    if (!effectiveReadOnly) {
      entries.push(
        {
          label: 'Duplicate',
          icon: Copy,
          shortcut: '⌘D',
          disabled: locks.has(obj.id),
          run: duplicateSelection,
        },
        {
          label: obj.locked ? 'Unlock' : 'Lock',
          icon: obj.locked ? LockOpen : Lock,
          run: toggleLockSelection,
        },
        'divider',
        {
          label: 'Bring to front',
          icon: ArrowUpToLine,
          run: () => reorderSelection('front'),
        },
        {
          label: 'Bring forward',
          icon: ArrowUp,
          shortcut: ']',
          run: () => reorderSelection('forward'),
        },
        {
          label: 'Send backward',
          icon: ArrowDown,
          shortcut: '[',
          run: () => reorderSelection('backward'),
        },
        {
          label: 'Send to back',
          icon: ArrowDownToLine,
          run: () => reorderSelection('back'),
        },
      )
      if (obj.type !== 'frame') {
        entries.push('divider', {
          label: 'Group into frame',
          icon: Frame,
          disabled: locks.has(obj.id),
          run: groupSelectionIntoFrame,
        })
      }
      if (canAutoFlow) {
        entries.push({
          label: autoFlowSelection ? 'Auto-flow selection' : 'Auto-flow layout',
          icon: LayoutGrid,
          shortcut: '⌘⇧L',
          run: () => runAutoFlow('smart'),
        })
      }
      if (obj.frameId) {
        entries.push({
          label: 'Detach from frame',
          run: () => attachSelectionToFrame(null),
        })
      }
      entries.push('divider', {
        label: 'Delete',
        icon: Trash,
        danger: true,
        disabled: locks.has(obj.id),
        run: () => deleteSelection(),
      })
    }
    return entries
  }

  function handleStageContextMenu(event: MouseEvent) {
    if (isFloatingChromeTarget(event.target)) return
    spacePanning = false
    const worldPt = screenToWorld(localScreenPoint(event), camera)
    const hit = hitTestTopObject(worldPt)
    if (hit) {
      if (!selectedIds.has(hit.id)) {
        selectedIds = new Set([hit.id])
        focusedId = hit.id
      }
      contextMenu.open(event, buildObjectMenuEntries(hit))
      return
    }
    const emptyEntries: MenuEntry[] = [
      copyPNGEntry(), 'divider',
      ...(!effectiveReadOnly
        ? ([
            {
              label: 'Insert vault card…',
              icon: Plus,
              run: () => openInsertModal('document'),
            },
            {
              label: 'Add web / browser link…',
              icon: Globe,
              run: () => openInsertModal('browser'),
            },
            {
              label: 'Add sticky note',
              icon: StickyNote,
              run: () => {
                const note: NoteObject = {
                  id: generateObjectId('note'),
                  type: 'note',
                  x: Math.round(worldPt.x - 110),
                  y: Math.round(worldPt.y - 84),
                  width: 220,
                  height: 168,
                  text: '',
                  dir: 'auto',
                  style: { noteColor, fontSize: 15 },
                }
                createInlineObject(note)
              },
            },
            {
              label: 'Add text',
              icon: Type,
              run: () => {
                const txt: TextObject = {
                  id: generateObjectId('text'),
                  type: 'text',
                  x: Math.round(worldPt.x),
                  y: Math.round(worldPt.y - 12),
                  width: 240,
                  height: 44,
                  text: '',
                  dir: 'auto',
                  style: { fontSize: 18, fontFamily: 'sans' },
                }
                createInlineObject(txt)
              },
            },
            'divider',
            {
              label: autoFlowSelection ? 'Auto-flow selection' : 'Auto-flow layout',
              icon: LayoutGrid,
              shortcut: '⌘⇧L',
              disabled: !canAutoFlow,
              run: () => runAutoFlow('smart'),
            },
          ] as MenuEntry[])
        : []),
      {
        label: 'Fit all objects',
        icon: Maximize2,
        run: fitAllObjects,
      },
      {
        label: 'Reset camera (Home)',
        icon: House,
        shortcut: '0',
        run: goHome,
      },
    ]
    contextMenu.open(event, emptyEntries)
  }

  function handleCardContextMenu(event: MouseEvent, card: CardObject) {
    spacePanning = false
    if (!selectedIds.has(card.id)) {
      selectedIds = new Set([card.id])
      focusedId = card.id
    }
    contextMenu.open(event, buildObjectMenuEntries(card))
  }

  // ---------------------------------------------------------------------------
  // Keyboard Shortcuts & Accessible Navigation
  // ---------------------------------------------------------------------------

  function isEditableTarget(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) return false
    if (target.isContentEditable) return true
    const tag = target.tagName
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT'
  }

  function handleKeyDown(event: KeyboardEvent) {
    if (event.isComposing || event.keyCode === 229) return
    if (!loaded) return
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 's') {
      event.preventDefault()
      event.stopPropagation()
      void flush()
      return
    }
    if (isEditableTarget(event.target)) return
    if (gesture) {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        cancelGesture()
      }
      return
    }
    if (event.target instanceof Element && event.target.closest('#workspace-tool')) return
    if (showInsertModal || showExportModal || mediaViewerState.open) return

    const mod = event.metaKey || event.ctrlKey
    const key = event.key.toLowerCase()
    const onInteractiveControl =
      event.target instanceof Element &&
      Boolean(event.target.closest('button, a[href], summary, [role="menuitem"], [role="option"]'))

    const inCardControl = event.target instanceof Element && event.target.closest('.canvas-card') &&
      (onInteractiveControl || event.target.closest('.canvas-card [tabindex], .doc-body, .sheet-body, .web-text-pane, .card-popover'))
    if (inCardControl && event.key !== 'Escape') return
    if (onInteractiveControl && (event.code === 'Space' || event.key === 'Enter')) return

    if (event.code === 'Space' && !event.repeat) {
      event.preventDefault()
      spacePanning = true
      return
    }

    if (mod && !event.altKey && key === 'c' && event.shiftKey) {
      event.preventDefault()
      void copyPNG()
      return
    }
    if (mod && !event.altKey && !event.shiftKey && (key === 'c' || key === 'x') && selectedIds.size) {
      if (window.getSelection()?.isCollapsed === false) return
      event.preventDefault()
      void copyObjects(key === 'x')
      return
    }
    // Cmd/Ctrl+V uses the native paste event, including files and rich text.
    if (mod && key === 'z') {
      event.preventDefault()
      if (event.shiftKey) redo()
      else undo()
      return
    }
    if (mod && key === 'y') {
      event.preventDefault()
      redo()
      return
    }
    if (mod && !event.shiftKey && !event.altKey && key === 'd') {
      event.preventDefault()
      duplicateSelection()
      return
    }
    if (mod && event.shiftKey && !event.altKey && key === 'l') {
      event.preventDefault()
      runAutoFlow('smart')
      return
    }
    if (mod && key === 'a') {
      event.preventDefault()
      selectedIds = new Set(scene.objects.map(o => o.id))
      announce(`Selected all ${scene.objects.length} objects`)
      return
    }

    if (event.key === 'Delete' || event.key === 'Backspace') {
      if (selectedIds.size > 0 && !effectiveReadOnly) {
        event.preventDefault()
        deleteSelection()
      }
      return
    }

    if (event.key === 'Escape') {
      if (event.defaultPrevented) return
      if (editingId) {
        event.preventDefault()
        event.stopPropagation()
        cancelInlineEdit()
      } else if (showInspector) {
        event.preventDefault()
        event.stopPropagation()
        showInspector = false
      } else if (showObjectList) {
        event.preventDefault()
        event.stopPropagation()
        showObjectList = false
      } else if (activeTool !== 'select') {
        event.preventDefault()
        event.stopPropagation()
        activeTool = 'select'
        announce('Select tool')
      } else if (selectedIds.size > 0) {
        event.preventDefault()
        event.stopPropagation()
        selectedIds = new Set()
        focusedId = null
        announce('Selection cleared')
      }
      return
    }

    if (event.key === 'Tab') {
      if (scene.objects.length === 0) return
      event.preventDefault()
      const idx = focusedId ? scene.objects.findIndex(o => o.id === focusedId) : -1
      const nextIdx = event.shiftKey
        ? (idx <= 0 ? scene.objects.length - 1 : idx - 1)
        : (idx + 1) % scene.objects.length
      const nextObj = scene.objects[nextIdx]
      if (nextObj) {
        focusObject(nextObj.id)
      }
      return
    }

    if (event.key === 'Enter') {
      const target =
        (focusedId && selectedIds.has(focusedId) ? objectMap.get(focusedId) : null) ??
        (selectedObjects.length === 1 ? selectedObjects[0] : null)
      if (!target) return
      event.preventDefault()
      if (target.type === 'card') {
        void activateCard(target)
      } else {
        beginInlineEdit(target, false)
      }
      return
    }

    if (event.key === 'ArrowUp' || event.key === 'ArrowDown' || event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
      if (selectedIds.size > 0 && !effectiveReadOnly) {
        event.preventDefault()
        const step = event.shiftKey ? 20 : 4
        const dx = event.key === 'ArrowLeft' ? -step : event.key === 'ArrowRight' ? step : 0
        const dy = event.key === 'ArrowUp' ? -step : event.key === 'ArrowDown' ? step : 0
        nudgeSelection(dx, dy)
      }
      return
    }

    if (event.key === '[' || event.key === ']') {
      if (selectedIds.size > 0 && !effectiveReadOnly) {
        event.preventDefault()
        if (event.key === '[') reorderSelection(mod ? 'back' : 'backward')
        else reorderSelection(mod ? 'front' : 'forward')
      }
      return
    }

    if (mod || event.altKey) return

    // Single-key tool & panel shortcuts
    if (key === 'v') { activeTool = 'select'; announce('Select tool') }
    else if (key === 'h') { activeTool = 'hand'; announce('Hand pan tool') }
    else if (key === 'p' && !effectiveReadOnly) { activeTool = 'pen'; announce('Pen tool') }
    else if (key === 'e' && !effectiveReadOnly) { activeTool = 'eraser'; announce('Eraser tool') }
    else if (key === 't' && !effectiveReadOnly) { activeTool = 'text'; announce('Text tool') }
    else if (key === 'n' && !effectiveReadOnly) { activeTool = 'note'; announce('Sticky note tool') }
    else if (key === 's' && !effectiveReadOnly) { activeTool = 'shape'; announce('Shape tool') }
    else if (key === 'a' && !effectiveReadOnly) { activeTool = 'connector'; announce('Connector tool') }
    else if (key === 'f' && !effectiveReadOnly) { activeTool = 'frame'; announce('Frame tool') }
    else if (key === 'i') {
      if (selectedCard) {
        showInspector = !showInspector
        if (showInspector && viewportWidth < 820) showObjectList = false
      }
    } else if (key === 'o') {
      showObjectList = !showObjectList
      if (showObjectList && viewportWidth < 820) showInspector = false
    } else if (key === '0') {
      goHome()
    } else if (key === '1') {
      fitAllObjects()
    } else if (key === '2' && selectedIds.size > 0) {
      fitSelectedObjects()
    } else if (event.key === '+' || event.key === '=') {
      zoomBy(1.2)
    } else if (event.key === '-') {
      zoomBy(1 / 1.2)
    }
  }

  function handleKeyUp(event: KeyboardEvent) {
    if (event.code === 'Space' && spacePanning) {
      spacePanning = false
    }
  }

  // ---------------------------------------------------------------------------
  // Toolbar Property Handlers
  // ---------------------------------------------------------------------------

  function handlePenColor(hex: string) {
    if (selectedObjects.some(o => o.type === 'stroke')) {
      updateSelectedObjects(
        o => (o.type === 'stroke' ? { ...o, style: { ...o.style, strokeColor: hex } } : o),
        'Change stroke color',
      )
    } else {
      penColor = hex
    }
  }

  function handlePenWidth(w: number) {
    if (selectedObjects.some(o => o.type === 'stroke')) {
      updateSelectedObjects(
        o => (o.type === 'stroke' ? { ...o, style: { ...o.style, strokeWidth: w } } : o),
        'Change stroke width',
      )
    } else {
      penWidth = w
    }
  }

  function handleNoteColor(color: NoteColor) {
    if (selectedObjects.some(o => o.type === 'note')) {
      const swatch = isDark ? NOTE_PALETTE[color].dark : NOTE_PALETTE[color].light
      updateSelectedObjects(
        o =>
          o.type === 'note'
            ? {
                ...o,
                style: {
                  ...o.style,
                  noteColor: color,
                  fillColor: undefined,
                  textColor: swatch.text,
                },
              }
            : o,
        'Change note color',
      )
    } else {
      noteColor = color
    }
  }

  function handleShapeKind(kind: ShapeKind) {
    if (selectedObjects.some(o => o.type === 'shape')) {
      updateSelectedObjects(
        o => (o.type === 'shape' ? { ...o, shape: kind } : o),
        'Change shape kind',
      )
    } else {
      shapeKind = kind
    }
  }

  function handleShapePalette(palette: ShapePaletteKey) {
    if (selectedObjects.some(o => o.type === 'shape')) {
      const sw = isDark ? SHAPE_PALETTE[palette].dark : SHAPE_PALETTE[palette].light
      updateSelectedObjects(
        o =>
          o.type === 'shape'
            ? {
                ...o,
                style: {
                  ...o.style,
                  fillColor: sw.fill,
                  strokeColor: sw.border,
                  textColor: sw.text,
                },
              }
            : o,
        'Change shape color',
      )
    } else {
      shapePalette = palette
    }
  }

  function handleConnectorRouting(routing: ConnectorRouting) {
    if (selectedObjects.some(o => o.type === 'connector')) {
      updateSelectedObjects(
        o => (o.type === 'connector' ? { ...o, routing } : o),
        'Change connector routing',
      )
    } else {
      connectorRouting = routing
    }
  }

  function handleConnectorArrow(arrow: ArrowHead) {
    if (selectedObjects.some(o => o.type === 'connector')) {
      updateSelectedObjects(
        o => (o.type === 'connector' ? { ...o, endArrow: arrow } : o),
        'Change connector arrow',
      )
    } else {
      connectorEndArrow = arrow
    }
  }

  function handleTextStyle(patch: { fontSize?: number; fontFamily?: string }) {
    updateSelectedObjects(
      o => (o.type === 'text' ? { ...o, style: { ...o.style, ...patch } } : o),
      'Change text style',
    )
  }

  const cursorClass = $derived.by(() => {
    if (gesture?.kind === 'pan') return 'cursor-grabbing'
    if (effectiveTool === 'hand') return 'cursor-grab'
    if (effectiveTool === 'pen' || effectiveTool === 'eraser' || effectiveTool === 'shape' || effectiveTool === 'frame' || effectiveTool === 'connector') {
      return 'cursor-crosshair'
    }
    if (effectiveTool === 'text') return 'cursor-text'
    return ''
  })

  const zoomPercent = $derived(camera.zoom < 0.01 ? Number((camera.zoom * 100).toPrecision(2)) : Math.round(camera.zoom * 100))

  const HANDLE_CURSORS: Record<HandleKind, string> = {
    nw: 'nwse-resize',
    n: 'ns-resize',
    ne: 'nesw-resize',
    e: 'ew-resize',
    se: 'nwse-resize',
    s: 'ns-resize',
    sw: 'nesw-resize',
    w: 'ew-resize',
  }
</script>

{#snippet exportOptions(onclose: () => void, docked = true)}
  {#if !loaded || conflict}
    <p role="status">{lifecycle === 'loading' ? 'Loading board…' : 'Resolve the board error before exporting.'}</p>
  {:else}
    <CanvasExportModal
      {documentId}
      canvasId={documentId}
      title={boardTitle || title || 'Canvas'}
      {scene}
      {vaultPath}
      {cardPreviews}
      cardImages={resolveLodCardImages()}
      {mediaVersion}
      {selectedIds}
      theme={isDark ? 'dark' : 'light'}
      {onclose}
      prepare={flush}
      {onexported}
      oncopypng={copyPNG}
      {copying}
      copyNotice={docked ? '' : copyNotice}
      {docked}
    />
  {/if}
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<div
  bind:this={rootEl}
  class="canvas-workspace"
  data-lifecycle={lifecycle}
  dir="ltr"
  tabindex="0"
  role="application"
  aria-label={`Canvas board: ${boardTitle || title || 'Untitled canvas'}`}
  onkeydown={handleKeyDown}
  onpaste={handlePaste}
  onkeyup={handleKeyUp}
  onblur={() => { spacePanning = false }}
>
  <div class="sr-only" aria-live="polite" aria-atomic="true">{liveAnnouncement}</div>

  <!-- Kept outside the conditional inline editor so native file-picker blur does not unmount it -->
  <FileInput
    bind:ref={inlineUploadInputEl}
    accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml"
    hidden
    onchange={(e) => {
      const input = e.currentTarget
      const file = input.files?.[0]
      input.value = ''
      const targetId = editingId ?? inlineUploadTargetId
      inlineUploadTargetId = null
      if (file && targetId) {
        void importImageFileForRichObject(targetId, file)
      }
    }}
  />

  {#if workspaceError}
    <div class="workspace-banner danger" role="alert">
      <TriangleExclamationPoint size={16} strokeWidth={1.75} />
      <span>{workspaceError}</span>
      <Button variant="plain" class="banner-btn" aria-label="Dismiss error" onclick={dismissWorkspaceError}>
        <X size={13} strokeWidth={1.75} />
        <span>Dismiss</span>
      </Button>
    </div>
  {/if}

  {#if rawOpen}
    <Modal title="Raw board contents" onclose={() => { rawOpen = false }}>
      {#if rawError}<p role="alert">{rawError}</p>
      {:else if rawBody}
        <Textarea readonly label="Raw board contents" dir="ltr" rows={16} value={rawBody} />
      {:else}<p role="status">Reading file…</p>{/if}
    </Modal>
  {/if}

  {#if lifecycle === 'loading' || lifecycle === 'recovering'}
    <div class="workspace-banner" role="status">
      <Loader size={15} class="spin" /> {lifecycle === 'loading' ? 'Loading board…' : 'Checking board…'}
    </div>
  {:else if lifecycle === 'failed'}
    <div class="workspace-banner danger" role="alert">
      <TriangleExclamationPoint size={16} strokeWidth={1.75} />
      <span>Editing is paused to protect the file on disk. {loadError}</span>
      <div class="banner-actions">
        <Button size="sm" onclick={() => void showRaw()}>Raw</Button>
        {#if !conflict}
          <Button size="sm" onclick={() => void loadBoard(documentId, false, true)}>Reload</Button>
        {/if}
      </div>
    </div>
  {:else if readOnlyReason === 'newer_version'}
    <div class="workspace-banner warning" role="status">
      <Lock size={15} strokeWidth={1.75} />
      <span>
        This canvas uses a newer Edzet Canvas format and is open read-only. Pan, zoom, inspect, and export remain available.
      </span>
    </div>
  {/if}
  {#if conflict}
    <div class="workspace-banner warning" role="alert">
      <TriangleExclamationPoint size={16} strokeWidth={1.75} />
      <span>{saveError || 'This board changed elsewhere. Your edits are still here.'}</span>
      <div class="banner-actions">
        <Button variant="plain" class="banner-btn" disabled={lifecycle === 'recovering'} onclick={() => void resolveLoadNewer()}>
          Load newer version
        </Button>
        <Button variant="plain" class="banner-btn primary-tint" disabled={lifecycle === 'recovering'} onclick={() => void resolveKeepMine()}>
          Keep my edits
        </Button>
      </div>
    </div>
  {/if}

  <div
    bind:this={stageEl}
    inert={!loaded}
    class={`canvas-stage ${cursorClass}`}
    style:--canvas-panel-top={`${panelTopOffset}px`}
    role="region"
    aria-label="Infinite canvas viewport"
    onpointerdowncapture={routeOverlayEvent}
    onclickcapture={routeOverlayEvent}
    ondblclickcapture={routeOverlayEvent}
    oncontextmenucapture={routeOverlayEvent}
    onpointerdown={handleStagePointerDown}
    onpointermove={handleStageHover}
    onpointerleave={() => {
      if (hoveredConnectorId !== null) {
        hoveredConnectorId = null
        scheduleRender()
      }
    }}
    ondblclick={handleStageDoubleClick}
    oncontextmenu={handleStageContextMenu}
    ondragover={handleDragOver}
    ondragleave={handleDragLeave}
    ondrop={handleDrop}
  >
    <canvas bind:this={canvasEl} class="canvas-surface"></canvas>

    <!-- Shared DOM overlay stacking context so cards, sticky notes, and text blocks interleave in exact scene z-order -->
    <div class="dom-overlay-stack">
      <div bind:this={middleHost} class="canvas-intermediate" aria-hidden="true"></div>
      <CanvasCardOverlay
        bind:this={cardOverlayRef}
        canvasId={documentId}
        {vaultPath}
        {mediaVersion}
        cards={visibleCards}
        pixelRatio={dpr}
        {locks}
        zIndexMap={objectZIndexMap}
        {camera}
        {selectedIds}
        {focusedId}
        activeTool={effectiveTool}
        readOnly={effectiveReadOnly}
        oncardpointerdown={handleCardPointerDown}
        oncardcontextmenu={handleCardContextMenu}
        onactivate={(card, preview) => void activateCard(card, preview)}
        oninspect={(card) => {
          selectedIds = new Set([card.id])
          showInspector = true
          if (viewportWidth < 820) showObjectList = false
        }}
        onrelink={openRelinkForCard}
        onremove={removeSpecificCard}
        onopenparent={(card) => void openLinkedSource(card, false)}
        onupdatetarget={updateCardTarget}
        onopenbrowser={openBrowserCard}
        onrefreshsnapshot={refreshCardSnapshot}
        onpreviewschange={(map) => { cardPreviews = map }}
        onimagemetrics={handleCardImageMetrics}
      />

      <CanvasRichTextOverlay
        objects={visibleRichObjects}
        {locks}
        zIndexMap={objectZIndexMap}
        {camera}
        dark={isDark}
        theme={canvasTheme}
        {selectedIds}
        {focusedId}
        {editingId}
        {draggingIds}
        {dropTargetId}
        activeTool={effectiveTool}
        readOnly={effectiveReadOnly}
        {mediaVersion}
        onobjectpointerdown={handleRichObjectPointerDown}
        onobjectdblclick={(_e, obj) => beginInlineEdit(obj, false)}
        onobjectcontextmenu={handleRichObjectContextMenu}
        ontoggletask={handleToggleRichTask}
        onopenimage={handleOpenRichImage}
        onmeasureheights={handleRichHeights}
      />
    </div>

    <!-- Transparent foreground canvas for ink & annotations layered above DOM cards -->
    <canvas bind:this={fgCanvasEl} class="canvas-foreground" aria-hidden="true"></canvas>

    <!-- Top overlay for crisp resize handles & connector anchor grips above DOM cards -->
    {#if resizableSelectionBounds || (connectorAnchorTarget && connectorAnchorPoints.length > 0)}
      <div class="handle-overlay" aria-hidden="true">
        {#if resizableSelectionBounds}
          {@const handles = getResizeHandles(resizableSelectionBounds)}
          {#each handles as h (h.kind)}
            {@const pt = worldToScreen({ x: h.x, y: h.y }, camera)}
            <!-- ui-ignore logical -- the canvas transform returns a physical screen X coordinate -->
            <div
              class="resize-handle"
              role="presentation"
              style:left={`${pt.x}px`}
              style:top={`${pt.y}px`}
              style:cursor={HANDLE_CURSORS[h.kind]}
              onpointerdown={(e) => startResizeGesture(h.kind, e)}
            ></div>
          {/each}
        {/if}
        {#if connectorAnchorTarget}
          {@const anchorObj = connectorAnchorTarget}
          {#each connectorAnchorPoints as anchor (anchor.side)}
            {@const pt = worldToScreen({ x: anchor.x, y: anchor.y }, camera)}
            <!-- ui-ignore logical -- the canvas transform returns a physical screen X coordinate -->
            <div
              class="connector-anchor-handle"
              role="presentation"
              title="Drag to connect"
              style:left={`${pt.x}px`}
              style:top={`${pt.y}px`}
              onpointerdown={(e) => startConnectorFromAnchor(anchorObj, anchor.side, e)}
            ></div>
          {/each}
        {/if}
      </div>
    {/if}

    <!-- Inline text editor matched to world-to-screen transform -->
    {#if editingObject && inlineEditStyle}
      {#if inlineEditStyle.multiline}
        {#if editingObject.type === 'note' || editingObject.type === 'text'}
          {@const barTop = Math.max(panelTopOffset, inlineEditStyle.top - (editingObject.type === 'note' ? 52 : 40))}
          {@const barLeft = clamp(inlineEditStyle.left, 10, Math.max(10, viewportWidth - 220))}
          <!-- ui-ignore logical -- the canvas transform returns a physical screen X coordinate -->
          <div
            class="inline-format-bar"
            role="toolbar"
            tabindex="-1"
            aria-label="Formatting"
            style:left={`${barLeft}px`}
            style:top={`${barTop}px`}
            onpointerdown={(e) => { e.preventDefault(); e.stopPropagation() }}
          >
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Bold"
              title="Bold"
              onclick={() => applyInlineMarkdownFormat('bold')}
            >
              <Bold size={13} strokeWidth={2} />
            </Button>
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Italic"
              title="Italic"
              onclick={() => applyInlineMarkdownFormat('italic')}
            >
              <Italic size={13} strokeWidth={2} />
            </Button>
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Heading"
              title="Heading"
              onclick={() => applyInlineMarkdownFormat('heading')}
            >
              <Heading3 size={13} strokeWidth={2} />
            </Button>
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Bullet list"
              title="Bullet list"
              onclick={() => applyInlineMarkdownFormat('list')}
            >
              <List size={13} strokeWidth={2} />
            </Button>
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Checklist"
              title="Checklist"
              onclick={() => applyInlineMarkdownFormat('checklist')}
            >
              <ListChecks size={13} strokeWidth={2} />
            </Button>
            <span class="inline-fmt-sep" aria-hidden="true"></span>
            <Button
              variant="plain" class="inline-fmt-btn"
              aria-label="Insert image"
              title="Insert image"
              onclick={() => {
                inlineUploadTargetId = editingId
                inlineUploadInputEl?.click()
              }}
            >
              <ImagePlus size={13} strokeWidth={1.85} />
            </Button>
          </div>
        {/if}
        <Textarea
          bind:ref={multilineEditor}
          class="inline-editor multiline"
          data-object-type={editingObject.type}
          dir={'dir' in editingObject ? editingObject.dir ?? 'auto' : 'auto'}
          lang={isThaanaText(editText) ? 'dv' : undefined}
          {@attach positionEditor}
          bind:value={editText}
          oninput={syncInlineTextareaHeight}
          onpointerdown={(e) => e.stopPropagation()}
          onblur={commitInlineEdit}
          onkeydown={(e) => {
            if (e.isComposing || e.keyCode === 229) return
            if (e.key === 'Escape') {
              e.preventDefault()
              e.stopPropagation()
              cancelInlineEdit()
            } else if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
              e.preventDefault()
              e.stopPropagation()
              commitInlineEdit()
            }
          }}
        ></Textarea>
      {:else}
        <Input
          bind:ref={singlelineEditor}
          type="text"
          class="inline-editor singleline"
          dir={'dir' in editingObject ? editingObject.dir ?? 'auto' : 'auto'}
          lang={isThaanaText(editText) ? 'dv' : undefined}
          {@attach positionEditor}
          bind:value={editText}
          onpointerdown={(e) => e.stopPropagation()}
          onblur={commitInlineEdit}
          onkeydown={(e) => {
            if (e.isComposing || e.keyCode === 229) return
            if (e.key === 'Escape') {
              e.preventDefault()
              e.stopPropagation()
              cancelInlineEdit()
            } else if (e.key === 'Enter') {
              e.preventDefault()
              e.stopPropagation()
              commitInlineEdit()
            }
          }}
        />
      {/if}
    {/if}

    {#if showObjectList}
      <CanvasObjectList
        objects={scene.objects}
        {selectedIds}
        {focusedId}
        readOnly={effectiveReadOnly}
        onselect={(id, pan) => {
          if (pan) focusObject(id)
          else {
            selectedIds = new Set([id])
            focusedId = id
          }
        }}
        ontogglelock={toggleLockObject}
        onclose={() => { showObjectList = false }}
      />
    {/if}

    {#if showInspector && selectedCard}
      <CanvasInspector
        card={selectedCard}
        preview={cardPreviews.get(selectedCard.id)}
        readOnly={!canMutate(selectedCard.id)}
        {mediaVersion}
        imageMetrics={cardImageMetrics.get(selectedCard.id)}
        onupdatetarget={(target) => updateCardTarget(selectedCard.id, target)}
        onupdatecard={(patch) => updateCardFields(selectedCard.id, patch)}
        ontoggleimageratio={() => toggleImageCardRatio(selectedCard)}
        onopenlink={() => void openLinkedSource(selectedCard, true)}
        onopenbrowser={() => openBrowserCard(selectedCard, cardPreviews.get(selectedCard.id))}
        onrefreshsnapshot={(tabId) => refreshCardSnapshot(selectedCard, tabId)}
        onopenmedia={() => void activateCard(selectedCard, cardPreviews.get(selectedCard.id))}
        onrelink={() => openRelinkForCard(selectedCard)}
        onretry={() => cardOverlayRef?.retryCard(selectedCard)}
        onremove={() => {
          const card = selectedCard
          showInspector = false
          removeSpecificCard(card)
        }}
        onclose={() => { showInspector = false }}
      />
    {/if}
  </div>

  {#if copyNotice && !showExportModal}
    <div class="copy-notice" role="status"><CheckCheck size={15} />{copyNotice}</div>
  {/if}

  <!-- Bottom status strip matching mockup-whiteboard.png & mockup-desktop.png -->
  <footer class="status-strip" dir="ltr">
    <div class="status-left">
      <span class="save-indicator" role="status" title={saveError || flushError || undefined}>
        {#if conflict}
          <TriangleExclamationPoint size={14} strokeWidth={1.75} class="status-warn" />
          <span>Conflict</span>
        {:else if saveError || flushError}
          <TriangleExclamationPoint size={14} strokeWidth={1.75} class="status-danger" />
          <span>Save failed</span>
          <Button variant="plain" class="strip-inline-btn" disabled={saving} onclick={() => void flush()}>Retry Save</Button>
        {:else if effectiveReadOnly}
          <Lock size={13} strokeWidth={1.75} />
          <span>Read-only</span>
        {:else if saving}
          <Loader size={13} strokeWidth={1.75} class="spin" />
          <span>Saving…</span>
        {:else if dirty || editingId}
          <Pencil size={13} strokeWidth={1.75} />
          <span>Unsaved</span>
        {:else}
          <CheckCheck size={14} strokeWidth={1.75} />
          <span>Saved</span>
        {/if}
      </span>

      <span class="strip-sep" aria-hidden="true"></span>

      <span class="count-label">
        {#if selectedIds.size > 0}
          {selectedIds.size} selected ·
        {/if}
        {scene.objects.length} {scene.objects.length === 1 ? 'object' : 'objects'}
      </span>
    </div>

    <div class="status-right">
      <div class="zoom-controls">
        <Button
          variant="plain" class="strip-icon-btn"
          aria-label="Zoom out"
          title="Zoom out (-)"
          onclick={() => zoomBy(1 / 1.2)}
        >
          <Minus size={14} strokeWidth={1.75} />
        </Button>
        <Button
          variant="plain" class="strip-zoom-btn"
          aria-label={`Zoom level ${zoomPercent} percent, click to reset`}
          title="Reset zoom to 100%"
          onclick={resetZoom100}
        >
          {zoomPercent}%
        </Button>
        <Button
          variant="plain" class="strip-icon-btn"
          aria-label="Zoom in"
          title="Zoom in (+)"
          onclick={() => zoomBy(1.2)}
        >
          <Plus size={14} strokeWidth={1.75} />
        </Button>
      </div>

      <Button
        variant="plain" class="strip-icon-btn"
        disabled={selectedIds.size === 0}
        aria-label="Fit selection"
        title="Fit selection (2)"
        onclick={fitSelectedObjects}
      >
        <Focus size={14} strokeWidth={1.75} />
      </Button>
      <Button
        variant="plain" class="strip-icon-btn"
        aria-label="Fit all objects"
        title="Fit all (1)"
        onclick={fitAllObjects}
      >
        <Maximize2 size={14} strokeWidth={1.75} />
      </Button>
      <Button
        variant="plain" class="strip-icon-btn"
        aria-label="Home camera"
        title="Home (0)"
        onclick={goHome}
      >
        <House size={14} strokeWidth={1.75} />
      </Button>

      <span class="strip-sep" aria-hidden="true"></span>

      <Button
        variant="plain" class="strip-icon-btn"
        aria-pressed={showObjectList}
        aria-label="Toggle object list"
        title="Objects (O)"
        onclick={() => {
          showObjectList = !showObjectList
          if (showObjectList && viewportWidth < 820) showInspector = false
        }}
      >
        <Layers size={14} strokeWidth={1.75} />
      </Button>

      {#if onhistory}
        <Button
          variant="plain" class="strip-icon-btn"
          aria-label="Board history"
          title="Version history"
          onclick={onhistory}
        >
          <Clock size={14} strokeWidth={1.75} />
        </Button>
      {/if}

      <Button variant="plain" class="strip-text-btn" aria-label="Copy as PNG"
        title="Copy as PNG (Cmd/Ctrl+Shift+C)" disabled={!loaded || conflict || copying} onclick={copyPNG}>
        <Copy size={13} strokeWidth={1.75} />
        <span class="copy-label">Copy as PNG</span>
      </Button>
      <Button
        variant="plain" class="strip-text-btn"
        title="Export canvas (PDF, JPEG, PNG, SVG)"
        disabled={!loaded || conflict}
        onclick={openExport}
      >
        <Download size={13} strokeWidth={1.75} />
        <span>Export</span>
      </Button>
    </div>
  </footer>

  {#if showInsertModal}
    <CanvasInsertModal
      {projectId}
      {folderId}
      currentDocumentId={documentId}
      mode={insertModalMode}
      initialTab={insertModalInitialTab}
      onclose={() => { showInsertModal = false; relinkCardId = null }}
      oninsert={(item) => placeCard(item)}
      oninsertmany={(items) => placeCards(items)}
      onimported={(docId) => onimported?.(docId)}
    />
  {/if}

  {#if showExportModal}
    {@render exportOptions(() => { showExportModal = false }, false)}
  {/if}

  <CanvasMediaViewer
    open={mediaViewerState.open}
    mediaKind={mediaViewerState.mediaKind}
    title={mediaViewerState.title}
    filename={mediaViewerState.filename}
    mediaUrl={mediaViewerState.mediaUrl}
    posterUrl={mediaViewerState.posterUrl}
    sizeBytes={mediaViewerState.sizeBytes}
    onclose={() => { mediaViewerState = { ...mediaViewerState, open: false } }}
  />
</div>

<style>
  .canvas-workspace {
    /* Keep the scene, editor and floating controls in a single stacking order. */
    --z-canvas-handles: 4;
    --z-canvas-editor: 6;
    --z-canvas-format: 8;
    --z-canvas-status: 15;
    --z-canvas-list: 25;
    --z-canvas-inspector: 26;
    --z-canvas-tools: 28;
    --z-canvas-banner: 30;
    position: relative;
    container-type: inline-size;
    container-name: canvas-workspace;
    display: flex;
    flex-direction: column;
    inline-size: 100%;
    block-size: 100%;
    min-inline-size: 0;
    min-block-size: 0;
    background: var(--paper);
    overflow: hidden;
  }

  .sr-only {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .workspace-banner {
    flex: none;
    flex-wrap: wrap;
    overflow-wrap: anywhere;
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 16px;
    font-size: var(--fs-12);
    border-block-end: 1px solid var(--line);
    z-index: var(--z-canvas-banner);
  }

  .workspace-banner > span {
    flex: 1 1 16rem;
    min-inline-size: 0;
  }

  .workspace-banner.warning {
    background: var(--warning-tint);
    color: var(--ink);
  }

  .workspace-banner.warning :global(svg) {
    flex: none;
    color: var(--warning);
  }

  .workspace-banner.danger {
    background: var(--danger-tint);
    color: var(--danger);
  }

  .banner-actions {
    margin-inline-start: auto;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .canvas-workspace :global(.banner-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 26px;
    block-size: 26px;
    padding: 0 10px;
    border: 1px solid var(--bezel);
    border-radius: var(--r-chip);
    background: var(--elevated);
    color: var(--ink);
    font-size: var(--fs-12);
    font-weight: 500;
    white-space: nowrap;
  }

  .canvas-workspace :global(.banner-btn:hover) {
    background: var(--hover);
  }

  .canvas-workspace :global(.banner-btn.primary-tint) {
    background: var(--accent-solid);
    border-color: transparent;
    color: var(--on-accent);
  }

  .canvas-stage {
    position: relative;
    flex: 1 1 auto;
    min-inline-size: 0;
    min-block-size: 0;
    overflow: hidden;
    touch-action: none;
  }

  .canvas-stage.cursor-grab { cursor: grab; }
  .canvas-stage.cursor-grabbing { cursor: grabbing; }
  .canvas-stage.cursor-crosshair { cursor: crosshair; }
  .canvas-stage.cursor-text { cursor: text; }

  .canvas-surface {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    display: block;
    z-index: var(--z-sticky);
  }

  .dom-overlay-stack {
    position: absolute;
    inset: 0;
    overflow: hidden;
    pointer-events: none;
    z-index: var(--z-dock);
    isolation: isolate;
  }

  .canvas-foreground {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    display: block;
    pointer-events: none;
    z-index: var(--z-workspace);
  }

  .handle-overlay {
    position: absolute;
    inset: 0;
    pointer-events: none;
    z-index: var(--z-canvas-handles);
  }

  .resize-handle {
    position: absolute;
    inline-size: 9px;
    block-size: 9px;
    transform: translate(-50%, -50%);
    border-radius: var(--r-mark);
    background: var(--elevated);
    border: 1.5px solid var(--accent-solid);
    pointer-events: auto;
    box-shadow: var(--ui-thumb-shadow);
  }

  .connector-anchor-handle {
    position: absolute;
    inline-size: 11px;
    block-size: 11px;
    transform: translate(-50%, -50%);
    border-radius: var(--r-full);
    background: var(--elevated);
    border: 2px solid var(--accent-solid);
    pointer-events: auto;
    cursor: crosshair;
    box-shadow: var(--ui-thumb-shadow);
    transition: transform 0.1s ease, background-color 0.1s ease;
  }

  .connector-anchor-handle:hover {
    transform: translate(-50%, -50%) scale(1.25);
    background: var(--accent-solid);
  }

  .inline-format-bar {
    position: absolute;
    z-index: var(--z-canvas-format);
    display: inline-flex;
    align-items: center;
    gap: 2px;
    padding: 3px 5px;
    border-radius: var(--r-control);
    background: var(--elevated);
    box-shadow: var(--raise-popover);
    pointer-events: auto;
  }

  .canvas-workspace :global(.inline-fmt-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    inline-size: 26px;
    block-size: 26px;
    min-block-size: 26px;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--ink);
  }

  .canvas-workspace :global(.inline-fmt-btn:hover) {
    background: var(--hover);
  }

  .inline-fmt-sep {
    flex: none;
    inline-size: 1px;
    block-size: 16px;
    margin-inline: 2px;
    background: var(--line);
  }

  .canvas-workspace :global(.inline-editor) {
    position: absolute;
    z-index: var(--z-canvas-editor);
    min-block-size: 0;
    margin: 0;
    padding: 0;
    border: 0;
    border-radius: var(--r-chip);
    outline: none;
    box-shadow: none;
    resize: none;
    overflow: hidden;
    line-height: 1.48;
  }

  .canvas-workspace :global(.inline-editor[lang="dv"]) {
    line-height: 1.68;
  }

  .canvas-workspace :global(.inline-editor[data-object-type="shape"]) {
    overflow-y: auto;
  }

  .canvas-workspace :global(.inline-editor.multiline:is(:hover, :focus-visible)) {
    border: 0;
  }

  .canvas-workspace :global(.inline-editor.singleline) {
    padding: 2px 8px;
    border: 1.5px solid var(--accent-solid);
    box-shadow: var(--raise-1);
  }

  .canvas-workspace :global(.inline-editor.singleline:is(:hover, :focus-visible)) {
    border-color: var(--accent-solid);
  }

  .copy-notice {
    position: absolute;
    inset-inline-start: 12px;
    inset-block-end: 48px;
    z-index: var(--z-canvas-banner);
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 14px;
    font-size: var(--fs-13);
    background: var(--elevated);
    color: var(--ink);
    border-radius: var(--r-card);
    box-shadow: var(--raise-popover);
    pointer-events: none;
  }

  @container canvas-workspace (max-width: 720px) {
    .copy-label { display: none; }
  }

  .status-strip {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    block-size: 36px;
    padding: 0 14px;
    background: var(--chrome);
    border-block-start: 1px solid var(--line);
    font-size: var(--fs-12);
    color: var(--muted);
    overflow-x: auto;
    scrollbar-width: none;
    z-index: var(--z-canvas-status);
  }

  .status-strip::-webkit-scrollbar {
    display: none;
  }

  .status-left,
  .status-right,
  .zoom-controls {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .status-left {
    flex: none;
    min-inline-size: 0;
  }

  .status-right {
    flex: none;
  }

  @container canvas-workspace (max-width: 560px) {
    .status-strip {
      padding: 0 8px;
      gap: 6px;
    }

    .status-left .strip-sep,
    .status-left .count-label {
      display: none;
    }
  }

  .save-indicator {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    color: var(--muted);
    white-space: nowrap;
  }

  .save-indicator :global(.status-warn) { color: var(--warning); }
  .save-indicator :global(.status-danger) { color: var(--danger); }

  .count-label {
    color: var(--quiet);
    white-space: nowrap;
  }

  .strip-sep {
    flex: none;
    inline-size: 1px;
    block-size: 14px;
    background: var(--line);
    margin-inline: 2px;
  }

  .canvas-workspace :global(.strip-icon-btn),
  .canvas-workspace :global(.strip-zoom-btn),
  .canvas-workspace :global(.strip-text-btn),
  .canvas-workspace :global(.strip-inline-btn) {
    flex: none;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    min-block-size: 26px;
    block-size: 26px;
    border: 0;
    border-radius: var(--r-chip);
    background: transparent;
    color: var(--muted);
    font-size: var(--fs-12);
    white-space: nowrap;
  }

  .canvas-workspace :global(.strip-icon-btn) {
    inline-size: 26px;
    padding: 0;
  }

  .canvas-workspace :global(.strip-zoom-btn) {
    min-inline-size: 46px;
    padding: 0 6px;
    font-variant-numeric: tabular-nums;
    color: var(--ink);
  }

  .canvas-workspace :global(.strip-text-btn) {
    padding: 0 8px;
    color: var(--ink);
    font-weight: 500;
  }

  .canvas-workspace :global(.strip-inline-btn) {
    min-block-size: 22px;
    block-size: 22px;
    padding: 0 7px;
    background: var(--surface);
    color: var(--ink);
    font-size: var(--fs-11);
  }

  .canvas-workspace :global(.strip-icon-btn:hover:not(:disabled)),
  .canvas-workspace :global(.strip-zoom-btn:hover:not(:disabled)),
  .canvas-workspace :global(.strip-text-btn:hover:not(:disabled)),
  .canvas-workspace :global(.strip-inline-btn:hover:not(:disabled)) {
    background: var(--hover);
    color: var(--ink);
  }

  .canvas-workspace :global(.strip-icon-btn[aria-pressed="true"]) {
    background: var(--selection);
    color: var(--accent);
  }

  :global(.spin) {
    animation: canvas-spin 1s linear infinite;
  }

  @keyframes canvas-spin {
    to { transform: rotate(360deg); }
  }
</style>
