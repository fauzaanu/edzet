import { presence } from './presence.svelte'
import { untrack } from 'svelte'
import { appearance } from '../appearance/index.svelte'
import {
  MIN_SIDE_PANE_WIDTH, MAX_SIDE_PANE_WIDTH, DEFAULT_SIDE_PANE_WIDTH,
  MIN_COMMENTS_PANEL_WIDTH, MAX_COMMENTS_PANEL_WIDTH, DEFAULT_COMMENTS_PANEL_WIDTH,
} from '../appearance/layout'
import {
  browserApi,
  BROWSER_ZOOM_STEP,
  clampBrowserZoom,
  DEFAULT_ADBLOCK_STATUS,
  DEFAULT_BROWSER_SETTINGS,
  DEFAULT_BROWSER_STATUS,
  engineDisplayName,
  type BrowserAdBlockStatus,
  type BrowserAgentSwitchPolicy,
  type BrowserAnnotation,
  type BrowserAnnotationEvent,
  type BrowserAppearance,
  type BrowserBridge,
  type BrowserCreateFileRequest,
  type BrowserDiagnosticEvent,
  type BrowserEngineID,
  type BrowserEngineInfo,
  type BrowserEngineProgress,
  type BrowserEnginesStatus,
  type BrowserEngineStatus,
  type BrowserEngineSwitchRequest,
  type BrowserFileDTO,
  type BrowserFindResult,
  type BrowserSavedScreenshot,
  type BrowserScreenshotOptions,
  type BrowserSettings,
  type BrowserSwitchEngineOptions,
  type BrowserSwitchEngineResult,
  type BrowserTab,
  type BrowserViewportPreset,
  type BrowserViewportRect,
  type OpenTabOptions,
  type UninstallEngineOptions,
  type Unsubscribe,
} from '../api/browser'
import { errorCode, errorMessage } from '../api/errors'

function isBrowserVersionConflict(cause: unknown): boolean {
  if (errorCode(cause) === 'conflict') return true
  return /expected version \d+, found \d+|browser workspace changed/i.test(errorMessage(cause))
}
import {
  activateTrailNode,
  activeTrailNode as getActiveTrailNode,
  addAnnotation as addTrailAnnotation,
  addRootNode,
  annotationsForNode,
  appendBranchNode,
  buildTrailTree,
  convertAnnotationToPageNote,
  deleteAnnotation as deleteTrailAnnotation,
  displayDomain,
  findTrailNode,
  flattenTrailTree,
  healAnnotationSelector,
  navigateFromNode,
  normalizeBrowserDocument,
  removeTrailNode,
  setAnnotationStatuses,
  updateAnnotation as updateTrailAnnotation,
  updateTrailNodeMeta,
  type AnnotationStatus,
  type BrowserTrailDocument,
  type TrailNode,
  type TrailTreeItem,
} from '../browser/trail'

export type BrowserSurfaceMode = 'workspace' | 'side-pane' | 'hidden'
export type BrowserToolbarBar = 'adblock' | 'view' | 'engine' | null

export interface PendingDirtyConfirm {
  tabId: string
  targetEngine: BrowserEngineID
  remember: boolean
  reason?: string
  dirtyFieldCount: number
}

const OVERLAY_PREVIEW_TIMEOUT_MS = 120
const MAX_PREVIEW_CACHE_ENTRIES = 8

export {
  MIN_SIDE_PANE_WIDTH, MAX_SIDE_PANE_WIDTH, DEFAULT_SIDE_PANE_WIDTH,
  MIN_COMMENTS_PANEL_WIDTH, MAX_COMMENTS_PANEL_WIDTH, DEFAULT_COMMENTS_PANEL_WIDTH,
}

export const MIN_TRAIL_PANEL_WIDTH = 200
export const MAX_TRAIL_PANEL_WIDTH = 520
export const DEFAULT_TRAIL_PANEL_WIDTH = 280
const TRAIL_PANEL_WIDTH_KEY = 'edzet.browser.trail-width'

const FILE_SAVE_DEBOUNCE_MS = 350

function clampPanelWidth(width: number, min: number, max: number, fallback: number): number {
  if (!Number.isFinite(width)) return fallback
  return Math.round(Math.min(max, Math.max(min, width)))
}

function loadSavedPanelWidth(key: string, min: number, max: number, fallback: number): number {
  try {
    const raw = globalThis.localStorage?.getItem(key)
    if (!raw) return fallback
    return clampPanelWidth(Number(raw), min, max, fallback)
  } catch {
    return fallback
  }
}

function savePanelWidth(key: string, width: number): void {
  try {
    globalThis.localStorage?.setItem(key, String(width))
  } catch {
    // Keep width for this session when storage is unavailable.
  }
}

function clampSidePaneWidth(width: number): number {
  return clampPanelWidth(width, MIN_SIDE_PANE_WIDTH, MAX_SIDE_PANE_WIDTH, DEFAULT_SIDE_PANE_WIDTH)
}

function clampTrailPanelWidth(width: number): number {
  return clampPanelWidth(width, MIN_TRAIL_PANEL_WIDTH, MAX_TRAIL_PANEL_WIDTH, DEFAULT_TRAIL_PANEL_WIDTH)
}

function loadSavedTrailPanelWidth(): number {
  return loadSavedPanelWidth(TRAIL_PANEL_WIDTH_KEY, MIN_TRAIL_PANEL_WIDTH, MAX_TRAIL_PANEL_WIDTH, DEFAULT_TRAIL_PANEL_WIDTH)
}

function saveTrailPanelWidth(width: number): void {
  savePanelWidth(TRAIL_PANEL_WIDTH_KEY, width)
}

function clampCommentsPanelWidth(width: number): number {
  return clampPanelWidth(width, MIN_COMMENTS_PANEL_WIDTH, MAX_COMMENTS_PANEL_WIDTH, DEFAULT_COMMENTS_PANEL_WIDTH)
}

function normalizeViewportRect(rect: BrowserViewportRect): BrowserViewportRect {
  return {
    x: Math.round(rect.x),
    y: Math.round(rect.y),
    width: Math.max(0, Math.round(rect.width)),
    height: Math.max(0, Math.round(rect.height)),
    dpr: rect.dpr > 0 ? rect.dpr : 1,
    ...(rect.chrome?.length ? { chrome: rect.chrome } : {}),
  }
}

function sameViewportRect(a: BrowserViewportRect | null, b: BrowserViewportRect | null): boolean {
  if (!a || !b) return false
  return a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height && a.dpr === b.dpr &&
    JSON.stringify(a.chrome) === JSON.stringify(b.chrome)
}

function isBlankUrl(url?: string | null): boolean {
  const clean = (url ?? '').trim().toLowerCase()
  return !clean || clean === 'about:blank'
}

function isRecordableTrailUrl(url?: string | null): boolean {
  const clean = (url ?? '').trim()
  return /^https?:\/\//i.test(clean)
}

function normalizeUrlForCompare(raw?: string | null): string {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) return ''
  try {
    const parsed = new URL(trimmed)
    if (parsed.pathname === '/') {
      return `${parsed.protocol}//${parsed.host}${parsed.search}${parsed.hash}`
    }
    return parsed.href
  } catch {
    return trimmed
  }
}

function urlOrigin(raw?: string | null): string {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) return ''
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return ''
    return parsed.origin.toLowerCase()
  } catch {
    return ''
  }
}

interface CachedNodeFavicon {
  origin: string
  faviconUrl: string
}

interface TabNavMeta {
  url: string
  origin: string
  faviconUrl: string
  staleFaviconUrl: string
}

export interface PendingBrowserElementClip {
  tabId: string
  url: string
  title: string
  browserDocId?: string
  trailNodeId?: string
  faviconUrl?: string
  assetPath: string
  width: number
  height: number
  selector: string
  elementLabel: string
  capturedAt: string
}

export const CLIP_MODE_TOKEN = '__edzet_clip__'

export interface BrowserHostHooks {
  currentProject?: () => string
  onAgentPage?: (projectId: string) => boolean
  onOpenWorkspaceTab?: () => void
  onOpenSettings?: () => void
  onFilesChanged?: () => void | Promise<unknown>
}

export class BrowserStore {
  private readonly api: BrowserBridge
  private hostHooks: BrowserHostHooks
  private listeners: Unsubscribe[] = []
  private started = false
  private lastVisibilitySent: boolean | null = null
  private pendingVisibility: boolean | null = null
  private visibilitySyncPromise: Promise<void> | null = null
  private lastSyncedBounds: BrowserViewportRect | null = null
  private lastSyncedTabId: string | null = null
  private pendingBounds: BrowserViewportRect | null = null
  private boundsSyncPromise: Promise<void> | null = null
  private viewportMountSeq = 0
  private viewportTokens = new Set<number>()
  private viewportMountCount = $state(0)
  // Svelte effect cleanup can read the previous batch's reactive values
  // while a replacement overlay is mounting. Track ownership outside $state
  // and publish the resulting count for rendering.
  private overlayDepth = 0
  private overlayCaptureSeq = 0
  private tabPreviewCache = new Map<string, { url: string; image: string }>()

  private saveTimer: ReturnType<typeof setTimeout> | null = null
  saveDirty = $state(false)
  fileErrors = $state<Record<string, string>>({})
  pendingVisits = $state<Record<string, number>>({})
  private savePromise: Promise<void> | null = null
  private trailMutationSeq = 0
  private baseNodeIds = new Set<string>()
  private baseAnnotationIds = new Set<string>()
  private inactiveSave: Promise<void> | null = null
  private tabToNode = new Map<string, string>()
  private tabNavState = new Map<string, TabNavMeta>()
  private ignoredPreexistingTabs = new Set<string>()
  private programmaticNav: { fileId: string; tabId: string; fromUrl: string; url: string; nodeId: string } | null = null
  private pendingEngineSwitchTabId: string | null = null
  private pendingFocusAnnotationId: string | null = null
  private activeFileLoadSeq = 0

  status = $state.raw<BrowserEngineStatus>(DEFAULT_BROWSER_STATUS)
  progress = $state.raw<BrowserEngineProgress | null>(null)
  engineBusy = $state(false)
  verifyMessage = $state('')
  error = $state('')

  engines = $state.raw<readonly BrowserEngineInfo[]>([])
  platform = $state('')
  defaultEngine = $state<BrowserEngineID>('')
  agentEngineSwitchPolicy = $state<BrowserAgentSwitchPolicy>('automatic')
  siteEnginePreferences = $state.raw<Record<string, BrowserEngineID>>({})
  pendingDirtyConfirm = $state.raw<PendingDirtyConfirm | null>(null)
  pendingSwitchRequest = $state.raw<BrowserEngineSwitchRequest | null>(null)
  switchingTabId = $state<string | null>(null)
  engineSwitchError = $state<string | null>(null)
  diagnosticsByTab = $state.raw<Record<string, readonly BrowserDiagnosticEvent[]>>({})

  tabs = $state.raw<readonly BrowserTab[]>([])
  activeTabId = $state<string | null>(null)

  settings = $state.raw<BrowserSettings>(DEFAULT_BROWSER_SETTINGS)
  adBlockStatus = $state.raw<BrowserAdBlockStatus>({ ...DEFAULT_ADBLOCK_STATUS, allowlist: [] })

  activeFile = $state.raw<BrowserFileDTO | null>(null)
  agentProjectId = $state('')
  private preparing: Promise<BrowserFileDTO | null> | null = null
  private tabRevision = 0

  private pendingEvents: Array<() => void> | null = null
  fileLoading = $state(false)
  fileSaving = $state(false)

  pinModeActive = $state(false)
  repinAnnotationId = $state<string | null>(null)
  clippingElement = $state(false)
  pendingElementClip = $state.raw<PendingBrowserElementClip | null>(null)
  commentsPanelOpen = $state(false)

  get clipModeActive(): boolean {
    return this.pinModeActive && this.repinAnnotationId === CLIP_MODE_TOKEN
  }
  private wideTrailOpen = $state(true)
  private narrowTrailOpen = $state(false)
  narrowWorkspace = $state(false)

  get workspaceTrailOpen() {
    return this.narrowWorkspace ? this.narrowTrailOpen : this.wideTrailOpen
  }

  set workspaceTrailOpen(open: boolean) {
    if (this.narrowWorkspace) this.narrowTrailOpen = open
    else this.wideTrailOpen = open
  }
  sidePaneTrailOpen = $state(false)
  collapsedTrailNodeIds = $state.raw<ReadonlySet<string>>(new Set())
  private nodeFavicons = $state.raw<Record<string, CachedNodeFavicon>>({})
  private urlFavicons = $state.raw<Record<string, string>>({})
  activeToolbarBar = $state<BrowserToolbarBar>(null)
  private backdrop = $state.raw<{ tabId: string; url: string; image: string } | null>(null)

  get viewportBackdropUrl(): string {
    const tab = this.activeTab
    const frame = this.backdrop
    return frame && tab && frame.tabId === tab.id && frame.url === tab.url ? frame.image : ''
  }

  surfaceMode = $state<BrowserSurfaceMode>('hidden')
  sidePaneOpen = $state(false)
  get sidePaneWidth() { return appearance.value('browser-width') }
  trailPanelWidth = $state(loadSavedTrailPanelWidth())
  get commentsPanelWidth() { return appearance.value('notes-width') }

  findOpen = $state(false)
  findQuery = $state('')
  findMatchCase = $state(false)
  findMatches = $state(0)
  findActiveOrdinal = $state(0)

  overlayCount = $state(0)
  lastBounds = $state.raw<BrowserViewportRect | null>(null)
  boundsSyncTick = $state(0)

  constructor(api: BrowserBridge = browserApi, hostHooks: BrowserHostHooks = {}) {
    this.api = api
    this.hostHooks = hostHooks
  }

  setHostHooks(hooks: BrowserHostHooks): void {
    this.hostHooks = { ...this.hostHooks, ...hooks }
  }

  get chromiumInstalled(): boolean {
    return this.status.installed || this.status.state === 'installed'
  }

  get webkitAvailable(): boolean {
    return this.engines.some(e => e.id === 'webkit' && (e.installed || e.ready))
  }

  get hasAnyReadyEngine(): boolean {
    if (this.chromiumInstalled) return true
    return this.engines.some(e => e.installed || e.ready)
  }

  get multiEngine(): boolean {
    return this.engines.length > 1
  }

  get defaultEngineReady(): boolean {
    if (this.engines.length === 0) return this.chromiumInstalled
    const pref = this.defaultEngine || this.settings.defaultEngine
    const match = this.engines.find(e => e.id === pref) ?? this.engines.find(e => e.isDefault)
    if (match) return Boolean(match.installed || match.ready)
    return this.hasAnyReadyEngine
  }

  get installed(): boolean {
    if (this.engines.length > 1) {
      return this.defaultEngineReady || this.tabs.length > 0
    }
    return this.chromiumInstalled
  }

  get activeTabEngine(): BrowserEngineID {
    return (this.activeTab?.engine || this.defaultEngine || this.settings.defaultEngine || this.engines[0]?.id || '') as BrowserEngineID
  }

  engineInfo(id?: string | null): BrowserEngineInfo | undefined {
    const clean = (id ?? '').trim().toLowerCase()
    if (!clean) return undefined
    return this.engines.find(item => item.id.toLowerCase() === clean)
  }

  engineDisplayName(id?: string | null): string {
    return engineDisplayName(id, this.engines)
  }

  liveTabForNode(nodeId: string): BrowserTab | null {
    return this.findLiveTabForNode(nodeId)
  }

  get installing(): boolean {
    return (
      this.status.state === 'downloading' ||
      this.status.state === 'verifying' ||
      this.status.state === 'extracting' ||
      this.status.state === 'updating'
    )
  }

  get updateAvailable(): boolean {
    return Boolean(this.status.updateAvailable)
  }

  get activeTab(): BrowserTab | null {
    if (!this.tabs.length) return null
    if (this.activeTabId) {
      const found = this.tabs.find(tab => tab.id === this.activeTabId)
      if (found) return this.belongsToFile(found) ? found : null
    }
    return this.tabs.find(tab => this.belongsToFile(tab)) ?? null
  }

  private belongsToFile(tab: BrowserTab): boolean {
    return (!tab.documentId || tab.documentId === this.activeFile?.id) &&
      (!tab.projectId || tab.projectId === this.activeFile?.projectId)
  }

  get trailDocument(): BrowserTrailDocument | null {
    const file = this.activeFile
    if (!file) return null
    return {
      meta: file.meta,
      nodes: file.nodes,
      annotations: file.annotations,
    }
  }

  get trailTree(): TrailTreeItem[] {
    const doc = this.trailDocument
    return doc ? buildTrailTree(doc) : []
  }

  get trailPanelOpen(): boolean {
    return this.surfaceMode === 'side-pane' ? this.sidePaneTrailOpen : this.workspaceTrailOpen
  }

  set trailPanelOpen(open: boolean) {
    if (this.surfaceMode === 'side-pane') {
      this.sidePaneTrailOpen = open
    } else {
      this.workspaceTrailOpen = open
    }
  }

  get flatTrailItems(): TrailTreeItem[] {
    return flattenTrailTree(this.trailTree)
  }

  get visibleTrailItems(): TrailTreeItem[] {
    return flattenTrailTree(this.trailTree, this.collapsedTrailNodeIds)
  }

  isTrailNodeCollapsed(nodeId: string): boolean {
    return this.collapsedTrailNodeIds.has(nodeId)
  }

  toggleTrailNodeCollapsed(nodeId: string): void {
    const cleanId = nodeId.trim()
    if (!cleanId) return
    const next = new Set(this.collapsedTrailNodeIds)
    if (next.has(cleanId)) {
      next.delete(cleanId)
    } else {
      next.add(cleanId)
    }
    this.collapsedTrailNodeIds = next
  }

  setTrailNodeCollapsed(nodeId: string, collapsed: boolean): void {
    const cleanId = nodeId.trim()
    if (!cleanId) return
    const has = this.collapsedTrailNodeIds.has(cleanId)
    if (has === collapsed) return
    const next = new Set(this.collapsedTrailNodeIds)
    if (collapsed) next.add(cleanId)
    else next.delete(cleanId)
    this.collapsedTrailNodeIds = next
  }

  expandAncestorsOf(nodeId: string, nodes: readonly TrailNode[] = this.trailDocument?.nodes ?? []): void {
    const cleanId = nodeId.trim()
    if (!cleanId || this.collapsedTrailNodeIds.size === 0) return
    const byId = new Map(nodes.map(node => [node.id, node]))
    const seen = new Set<string>([cleanId])
    let cursor = byId.get(cleanId)
    let changed = false
    const next = new Set(this.collapsedTrailNodeIds)
    while (cursor && cursor.parentId) {
      const pid = cursor.parentId
      if (seen.has(pid)) break
      seen.add(pid)
      if (next.delete(pid)) changed = true
      cursor = byId.get(pid)
    }
    if (changed) {
      this.collapsedTrailNodeIds = next
    }
  }

  trailNodeFavicon(node: TrailNode): string {
    const direct = node.faviconUrl?.trim()
    if (direct) return direct
    const cleanUrl = node.url?.trim()
    const nodeOrigin = urlOrigin(cleanUrl)
    const fileId = this.activeFile?.id
    if (fileId) {
      const byNode = this.nodeFavicons[this.nodeFaviconKey(fileId, node.id)]
      if (byNode?.faviconUrl && (!nodeOrigin || byNode.origin === nodeOrigin)) {
        return byNode.faviconUrl
      }
    }
    if (cleanUrl && !isBlankUrl(cleanUrl)) {
      const normUrl = normalizeUrlForCompare(cleanUrl)
      const mappedTab = this.findLiveTabForNode(node.id)
      if (mappedTab && normalizeUrlForCompare(mappedTab.url) === normUrl && mappedTab.faviconUrl?.trim()) {
        return mappedTab.faviconUrl.trim()
      }
      const liveTab = this.tabs.find(
        t => normalizeUrlForCompare(t.url) === normUrl && t.faviconUrl?.trim(),
      )
      if (liveTab?.faviconUrl) return liveTab.faviconUrl.trim()
      const byUrl = this.urlFavicons[normUrl]
      if (byUrl) return byUrl
    }
    return ''
  }

  private nodeFaviconKey(fileId: string, nodeId: string): string {
    return `${fileId}:${nodeId}`
  }

  private deleteNodeFavicon(fileId: string, nodeId: string): void {
    const key = this.nodeFaviconKey(fileId, nodeId)
    if (!(key in this.nodeFavicons)) return
    const next = { ...this.nodeFavicons }
    delete next[key]
    this.nodeFavicons = next
  }

  private sanitizeIncomingTab(tab: BrowserTab): BrowserTab {
    const cleanUrl = (tab.url ?? '').trim()
    const origin = urlOrigin(cleanUrl)
    const rawFav = (tab.faviconUrl ?? '').trim()
    const prev = this.tabNavState.get(tab.id)

    let staleFav = prev?.staleFaviconUrl ?? ''
    if (prev) {
      if (prev.origin !== origin) {
        // Cross-origin or blank navigation: ignore any carried-over favicon from the previous origin
        // until the new origin emits a fresh favicon URL.
        if (rawFav && (rawFav === prev.faviconUrl || rawFav === prev.staleFaviconUrl)) {
          staleFav = rawFav
        } else {
          staleFav = ''
        }
      } else if (!rawFav || rawFav !== staleFav) {
        staleFav = ''
      }
    } else {
      staleFav = ''
    }

    const effectiveFav = rawFav && rawFav !== staleFav && Boolean(origin) ? rawFav : ''
    this.tabNavState.set(tab.id, {
      url: cleanUrl,
      origin,
      faviconUrl: effectiveFav || (prev && prev.origin === origin ? prev.faviconUrl : ''),
      staleFaviconUrl: staleFav,
    })

    if (effectiveFav === rawFav) return tab
    return { ...tab, faviconUrl: effectiveFav }
  }

  private rememberFavicon(url?: string, faviconUrl?: string, nodeId?: string): void {
    const cleanFav = (faviconUrl ?? '').trim()
    if (!cleanFav) return
    const cleanUrl = (url ?? '').trim()
    const origin = urlOrigin(cleanUrl)
    if (cleanUrl && !isBlankUrl(cleanUrl) && origin) {
      const normUrl = normalizeUrlForCompare(cleanUrl)
      if (this.urlFavicons[normUrl] !== cleanFav) {
        this.urlFavicons = { ...this.urlFavicons, [normUrl]: cleanFav }
      }
    }
    const fileId = this.activeFile?.id
    if (fileId && nodeId && origin) {
      const key = this.nodeFaviconKey(fileId, nodeId)
      const prev = this.nodeFavicons[key]
      if (!prev || prev.faviconUrl !== cleanFav || prev.origin !== origin) {
        this.nodeFavicons = { ...this.nodeFavicons, [key]: { origin, faviconUrl: cleanFav } }
      }
    }
  }

  private hydrateNodeFavicons(fileId: string, nodes: readonly TrailNode[]): TrailNode[] {
    return nodes.map(node => {
      const existing = node.faviconUrl?.trim()
      if (existing) {
        return node
      }
      const cleanUrl = node.url?.trim()
      const nodeOrigin = urlOrigin(cleanUrl)
      const byNode = this.nodeFavicons[this.nodeFaviconKey(fileId, node.id)]
      const nodeCached =
        byNode?.faviconUrl && (!nodeOrigin || byNode.origin === nodeOrigin) ? byNode.faviconUrl : ''
      const normUrl = cleanUrl && !isBlankUrl(cleanUrl) ? normalizeUrlForCompare(cleanUrl) : ''
      const cached =
        nodeCached ||
        (normUrl
          ? this.tabs.find(t => normalizeUrlForCompare(t.url) === normUrl && t.faviconUrl?.trim())?.faviconUrl?.trim() ||
            this.urlFavicons[normUrl]
          : '') ||
        ''
      return cached ? { ...node, faviconUrl: cached } : node
    })
  }

  get activeTrailNode(): TrailNode | null {
    const doc = this.trailDocument
    return doc ? getActiveTrailNode(doc) : null
  }

  get activeNodeAnnotations(): BrowserAnnotation[] {
    const doc = this.trailDocument
    const node = this.activeTrailNode
    if (!doc || !node) return []
    return annotationsForNode(doc, node.id)
  }

  get allAnnotations(): BrowserAnnotation[] {
    return this.activeFile?.annotations ?? []
  }

  get unanchoredCount(): number {
    return this.activeNodeAnnotations.filter(ann => Boolean(ann.unanchored)).length
  }

  get totalUnanchoredCount(): number {
    return this.allAnnotations.filter(ann => Boolean(ann.unanchored)).length
  }

  get pinsVisible(): boolean {
    return !this.settings.hideAnnotationPins
  }

  get activeFileTitle(): string {
    return this.activeFile?.title || this.activeTrailNode?.title || this.activeTab?.title || ''
  }

  get effectiveBlockedCount(): number {
    if (typeof this.activeTab?.blockedCount === 'number') {
      return Math.max(0, this.activeTab.blockedCount)
    }
    return Math.max(0, this.adBlockStatus.blockedCount)
  }

  get effectiveAdBlockPaused(): boolean {
    if (typeof this.activeTab?.adBlockPaused === 'boolean') {
      return this.activeTab.adBlockPaused
    }
    return Boolean(this.adBlockStatus.paused)
  }

  get effectiveAdBlockHost(): string {
    return this.activeTab?.adBlockHost || this.adBlockStatus.host || displayDomain(this.activeTab?.url ?? '')
  }

  get overlaySuppressed(): boolean {
    return this.overlayCount > 0
  }

  get viewportMounted(): boolean {
    return this.viewportMountCount > 0
  }

  get viewportVisible(): boolean {
    if (!this.activeFile || !this.activeTab || !this.hasAnyReadyEngine || !this.viewportMounted || this.overlaySuppressed) return false
    if (this.surfaceMode === 'hidden') return false
    if (this.activeTab?.crashed) return false
    return true
  }

  // A delayed hydration or tab list must not undo a newer native selection.
  // Same-revision agent calls still need to reveal an already selected page.
  private acceptTabRevision(revision?: number): boolean {
    if (revision === undefined) return true
    if (revision < this.tabRevision) return false
    this.tabRevision = revision
    return true
  }

  private receiveEvent(event: () => void): void {
    if (this.pendingEvents) this.pendingEvents.push(event)
    else event()
  }

  start(): Unsubscribe {
    if (this.started) return () => this.stop()
    this.started = true
    this.listeners = [
      this.api.onStatusChange(status => this.applyStatus(status)),
      this.api.onProgress(progress => this.applyProgress(progress)),
      this.api.onTabsChange(list => this.receiveEvent(() => {
        const project = list.agentProjectId
        if (project && list.agentDocumentId && (list.revision === undefined || list.revision >= this.tabRevision)) {
          const matches = list.tabs.filter(tab => tab.documentId === list.agentDocumentId && tab.projectId === project)
          const tab = matches.find(tab => tab.id === list.activeTabId) ?? matches.at(-1)
          if (tab) presence.recordBrowserTarget(project, list.agentDocumentId, tab.title, tab.id)
        }
        if (project && this.hostHooks.currentProject && this.hostHooks.currentProject() !== project) return
        if (!this.acceptTabRevision(list.revision)) return
        if (project) {
          const id = list.agentDocumentId
          if (!id || !list.tabs.some(t => t.documentId === id && t.projectId === project)) return
          if (!presence.followEnabled || (list.agentBackground && this.activeFile && this.activeFile.id !== id)) {
            this.applyTabs(list.tabs, presence.followEnabled ? list.activeTabId : this.activeTabId)
            if (!this.activeFile || this.activeFile.id === id) return
            for (const tab of this.tabs) {
              if (tab.documentId === id && tab.projectId === project) this.saveInactiveVisit(tab)
            }
            if (presence.followEnabled) void this.hostHooks.onFilesChanged?.()
            return
          }
          if (!list.agentBackground) {
            if (this.hostHooks.onAgentPage?.(project) === false) return
            this.agentProjectId = project
          }
          if (this.activeFile?.id !== id || this.activeFile.projectId !== project) {
            // Keep native events in order during the disk read, including
            // redirects on the same tab. Only replay against the bound file.
            this.pendingEvents = []
            void this.openBrowserFile(id, { followAgent: true, project }).then(file => {
              const events = this.pendingEvents ?? []
              this.pendingEvents = null
              if (file && file.id === this.activeFile?.id) this.applyTabs(list.tabs, presence.followEnabled ? list.activeTabId : this.activeTabId)
              for (const event of events) this.receiveEvent(event)
            })
            return
          }
        }
        this.applyTabs(list.tabs, list.activeTabId)
      })),
      this.api.onTabUpdate(tab => this.receiveEvent(() => this.upsertTab(tab))),
      this.api.onFindResult(result => {
        this.findEventSeq += 1
        this.applyFindResult(result)
      }),
      this.api.onSettingsChange(settings => this.applySettings(settings)),
      this.api.onAnnotationEvent(payload => {
        void this.handleAnnotationEvent(payload)
      }),
      ...(typeof this.api.onEnginesChange === 'function'
        ? [this.api.onEnginesChange(status => this.applyEnginesStatus(status))]
        : []),
      ...(typeof this.api.onDiagnostics === 'function'
        ? [this.api.onDiagnostics(event => this.handleDiagnosticEvent(event))]
        : []),
      ...(typeof this.api.onSwitchRequest === 'function'
        ? [this.api.onSwitchRequest(request => this.handleSwitchRequestEvent(request))]
        : []),
    ]
    void this.hydrate()
    return () => this.stop()
  }

  stop(): void {
    this.started = false
    this.activeFileLoadSeq++
    this.fileLoading = false
    this.pendingEvents = null
    void this.flushActiveFileSave()
    if (this.saveTimer !== null) {
      clearTimeout(this.saveTimer)
      this.saveTimer = null
    }
    for (const unsub of this.listeners.splice(0)) {
      try { unsub() } catch { /* Ignore cleanup failure. */ }
    }
  }

  async hydrate(): Promise<void> {
    await Promise.allSettled([
      this.refreshStatus(),
      this.refreshEngines(),
      this.refreshSettings(),
      this.refreshTabs(),
      this.refreshAdBlockStatus(),
    ])
  }

  private applySettings(next: BrowserSettings): void {
    const merged: BrowserSettings = {
      ...DEFAULT_BROWSER_SETTINGS,
      ...next,
      siteEnginePreferences: { ...(next.siteEnginePreferences ?? {}) },
    }
    this.settings = merged
    if (merged.defaultEngine) {
      this.defaultEngine = merged.defaultEngine
      if (this.engines.length > 0) {
        this.engines = this.engines.map(e => ({ ...e, isDefault: e.id === merged.defaultEngine }))
      }
    }
    if (merged.agentEngineSwitchPolicy) {
      this.agentEngineSwitchPolicy = merged.agentEngineSwitchPolicy
    }
    this.siteEnginePreferences = { ...(merged.siteEnginePreferences ?? {}) }
    void this.syncViewportVisibility()
  }

  private applyEnginesStatus(status: BrowserEnginesStatus): void {
    this.platform = status.platform ?? this.platform
    this.engines = Array.isArray(status.engines) ? [...status.engines] : []
    if (status.defaultEngine) {
      this.defaultEngine = status.defaultEngine
    } else {
      const def = this.engines.find(e => e.isDefault)
      if (def) this.defaultEngine = def.id
    }
    if (status.agentSwitchPolicy) {
      this.agentEngineSwitchPolicy = status.agentSwitchPolicy
    }
    const prefs = { ...(status.sitePreferences ?? {}) }
    this.siteEnginePreferences = prefs
    this.settings = {
      ...this.settings,
      ...(this.defaultEngine ? { defaultEngine: this.defaultEngine } : {}),
      agentEngineSwitchPolicy: this.agentEngineSwitchPolicy,
      siteEnginePreferences: prefs,
    }
    void this.syncViewportVisibility()
  }

  private handleDiagnosticEvent(event: BrowserDiagnosticEvent): void {
    const tabId = (event.tabId ?? '').trim()
    if (!tabId) return
    const existing = this.diagnosticsByTab[tabId] ?? []
    const next = [...existing.filter(item => item.id !== event.id), event].slice(-20)
    this.diagnosticsByTab = { ...this.diagnosticsByTab, [tabId]: next }
  }

  private handleSwitchRequestEvent(request: BrowserEngineSwitchRequest): void {
    if (!request?.requestId) return
    this.pendingSwitchRequest = request
    this.requestBoundsSync()
  }

  private syncChromiumEngineEntry(): void {
    if (this.engines.length === 0 || this.status.systemManaged) return
    const ready = this.chromiumInstalled
    this.engines = this.engines.map(item =>
      item.id === 'chromium'
        ? {
            ...item,
            installed: ready,
            ready,
            state: this.status.state,
            ...(this.status.version ? { version: this.status.version } : {}),
          }
        : item,
    )
  }

  private applyStatus(status: BrowserEngineStatus): void {
    this.status = {
      ...DEFAULT_BROWSER_STATUS,
      ...status,
      diskUsage: { ...DEFAULT_BROWSER_STATUS.diskUsage, ...(status.diskUsage ?? {}) },
    }
    if (status.progress !== undefined) {
      this.progress = status.progress ?? null
    } else if (status.state === 'installed' || status.state === 'not_installed') {
      this.progress = null
    }
    if (status.error) {
      this.error = status.error
    } else if (status.state !== 'error') {
      this.error = ''
    }
    this.syncChromiumEngineEntry()
    void this.syncViewportVisibility()
  }

  private applyProgress(progress: BrowserEngineProgress): void {
    this.progress = progress
    const stage = progress.stage
    if (
      stage === 'downloading' ||
      stage === 'verifying' ||
      stage === 'extracting' ||
      stage === 'updating'
    ) {
      this.status = { ...this.status, state: stage, progress }
    } else if (stage === 'installed') {
      this.status = { ...this.status, state: 'installed', installed: true, progress: null, error: '' }
      this.progress = null
    } else if (stage === 'not_installed') {
      this.status = { ...this.status, state: 'not_installed', installed: false, progress: null }
      this.progress = null
    } else if (stage === 'error') {
      this.status = { ...this.status, state: 'error', error: progress.message || this.status.error }
      if (progress.message) this.error = progress.message
    }
    this.syncChromiumEngineEntry()
  }

  private isTabActive(tab: BrowserTab): boolean {
    if (this.activeTabId) return tab.id === this.activeTabId
    return Boolean(tab.active)
  }

  private findLiveTabForNode(nodeId: string): BrowserTab | null {
    const cleanId = nodeId.trim()
    if (!cleanId) return null
    for (const [tabId, mappedNodeId] of this.tabToNode.entries()) {
      if (mappedNodeId !== cleanId) continue
      const live = this.tabs.find(t => t.id === tabId)
      if (live && this.belongsToFile(live)) return live
    }
    return null
  }

  private isNodeMappedToOtherTab(nodeId: string, tabId: string): boolean {
    for (const [otherTabId, mappedNodeId] of this.tabToNode.entries()) {
      if (mappedNodeId === nodeId && otherTabId !== tabId && this.tabs.some(t => t.id === otherTabId && this.belongsToFile(t))) {
        return true
      }
    }
    return false
  }

  private applyTabs(tabs: readonly BrowserTab[], activeTabId: string | null): void {
    const previousId = this.activeTabId
    const prevEngines = new Map(this.tabs.map(t => [t.id, t.engine ?? '']))
    const sanitizedTabs = tabs.map(tab => this.sanitizeIncomingTab(tab))
    const engineSwitchedIds = new Set<string>()
    for (const tab of sanitizedTabs) {
      const prevEng = prevEngines.get(tab.id)
      if (prevEng && tab.engine && prevEng !== tab.engine) {
        engineSwitchedIds.add(tab.id)
        this.tabPreviewCache.delete(tab.id)
        this.pendingEngineSwitchTabId = tab.id
      }
    }
    this.tabs = sanitizedTabs
    const liveIds = new Set(sanitizedTabs.map(t => t.id))
    for (const tabId of [...this.tabToNode.keys()]) {
      if (!liveIds.has(tabId)) this.tabToNode.delete(tabId)
    }
    for (const tabId of [...this.tabNavState.keys()]) {
      if (!liveIds.has(tabId)) this.tabNavState.delete(tabId)
    }
    for (const tabId of [...this.ignoredPreexistingTabs]) {
      if (!liveIds.has(tabId)) this.ignoredPreexistingTabs.delete(tabId)
    }
    if (this.pendingDirtyConfirm && !liveIds.has(this.pendingDirtyConfirm.tabId)) {
      this.pendingDirtyConfirm = null
    }
    if (this.pendingSwitchRequest && !liveIds.has(this.pendingSwitchRequest.tabId)) {
      this.pendingSwitchRequest = null
    }
    if (this.pendingEngineSwitchTabId && !liveIds.has(this.pendingEngineSwitchTabId)) {
      this.pendingEngineSwitchTabId = null
    }
    if (this.switchingTabId && !liveIds.has(this.switchingTabId)) {
      this.switchingTabId = null
    }
    if (Object.keys(this.diagnosticsByTab).some(id => !liveIds.has(id))) {
      const kept: Record<string, readonly BrowserDiagnosticEvent[]> = {}
      for (const [id, list] of Object.entries(this.diagnosticsByTab)) {
        if (liveIds.has(id)) kept[id] = list
      }
      this.diagnosticsByTab = kept
    }
    for (const tab of sanitizedTabs) {
      if (tab.faviconUrl) {
        this.rememberFavicon(tab.url, tab.faviconUrl)
      }
    }
    if (activeTabId && sanitizedTabs.some(tab => tab.id === activeTabId)) {
      this.activeTabId = activeTabId
    } else if (this.activeTabId && sanitizedTabs.some(tab => tab.id === this.activeTabId)) {
      // Preserve current active tab if still present.
    } else {
      this.activeTabId = sanitizedTabs[0]?.id ?? null
    }
    if (!sanitizedTabs.length) {
      this.findOpen = false
      this.findQuery = ''
      this.findMatches = 0
      this.findActiveOrdinal = 0
      this.pinModeActive = false
      this.repinAnnotationId = null
    } else if (this.trailDocument) {
      const active = this.activeTab
      if (active && isRecordableTrailUrl(active.url)) {
        this.ignoredPreexistingTabs.delete(active.id)
        this.reconcileTrailWithTab(active)
        // A native tab switch can reuse an already-loaded page without any
        // navigation event. Select its exact node, even for duplicate URLs.
        const nodeId = this.tabToNode.get(active.id)
        if (active.id !== previousId && nodeId && nodeId !== this.activeTrailNode?.id) {
          const doc = this.trailDocument
          if (doc && findTrailNode(doc, nodeId)) {
            this.applyTrailDocument(activateTrailNode(doc, nodeId), { scheduleSave: true })
            void this.syncActiveAnnotations(active.id)
          }
        } else if (engineSwitchedIds.has(active.id)) {
          void this.syncActiveAnnotations(active.id)
          void this.refreshAdBlockStatus(active.id)
        }
      }
      for (const tab of this.tabs) {
        if (tab.id === active?.id) continue
        if (this.ignoredPreexistingTabs.has(tab.id)) continue
        if (isRecordableTrailUrl(tab.url)) {
          this.reconcileTrailWithTab(tab)
        }
      }
    }
    void this.syncViewportVisibility()
  }

  private upsertTab(rawTab: BrowserTab): void {
    const tab = this.sanitizeIncomingTab(rawTab)
    const index = this.tabs.findIndex(item => item.id === tab.id)
    let urlChanged = false
    let engineChanged = false
    if (index === -1) {
      this.tabs = [...this.tabs, tab]
      if (!this.activeTabId && tab.active !== false) this.activeTabId = tab.id
    } else {
      const prev = this.tabs[index]
      if (prev && prev.url !== tab.url) {
        urlChanged = true
        this.tabPreviewCache.delete(tab.id)
      }
      if (prev && prev.engine && tab.engine && prev.engine !== tab.engine) {
        engineChanged = true
        this.tabPreviewCache.delete(tab.id)
        this.pendingEngineSwitchTabId = tab.id
      }
      const next = [...this.tabs]
      next[index] = tab
      this.tabs = next
    }

    if (tab.faviconUrl) {
      this.rememberFavicon(tab.url, tab.faviconUrl)
    }

    if (!this.belongsToFile(tab)) {
      if (urlChanged || this.tabToNode.has(tab.id)) this.saveInactiveVisit(tab)
      return
    }
    if (tab.id === this.activeTab?.id) {
      if (
        typeof tab.blockedCount === 'number' ||
        typeof tab.adBlockPaused === 'boolean' ||
        tab.adBlockHost !== undefined
      ) {
        this.adBlockStatus = {
          ...this.adBlockStatus,
          ...(typeof tab.blockedCount === 'number' ? { blockedCount: Math.max(0, tab.blockedCount) } : {}),
          ...(typeof tab.adBlockPaused === 'boolean' ? { paused: tab.adBlockPaused } : {}),
          ...(tab.adBlockHost !== undefined ? { host: tab.adBlockHost } : {}),
        }
      }
      this.ignoredPreexistingTabs.delete(tab.id)
      this.reconcileTrailWithTab(tab)
      if (engineChanged) {
        void this.syncActiveAnnotations(tab.id)
        void this.refreshAdBlockStatus(tab.id)
      }
    } else {
      if (urlChanged) {
        this.ignoredPreexistingTabs.delete(tab.id)
      }
      if (!this.ignoredPreexistingTabs.has(tab.id)) {
        this.reconcileTrailWithTab(tab)
      }
    }
    void this.syncViewportVisibility()
  }

  // A redirect can finish after another agent has taken the foreground.
  // Serialize these saves with file switches without selecting the other file.
  private saveInactiveVisit(tab: BrowserTab): void {
    const { documentId, projectId, url } = tab
    if (!documentId || !projectId || projectId !== this.activeFile?.projectId || !isRecordableTrailUrl(url)) return
    const save = async () => {
      for (let attempt = 0; attempt < 2; attempt++) {
        const file = await this.api.getBrowserFile(documentId)
        if (file.id !== documentId || file.projectId !== projectId || this.activeFile?.projectId !== projectId ||
            (this.hostHooks.currentProject && this.hostHooks.currentProject() !== projectId)) return
        if (this.belongsToFile(tab)) {
          this.reconcileTrailWithTab(tab)
          return
        }
        const mapped = findTrailNode(file, this.tabToNode.get(tab.id) ?? '')
        const title = tab.title?.trim()
        let next: BrowserTrailDocument
        let nodeId: string
        if (mapped && normalizeUrlForCompare(mapped.url) === normalizeUrlForCompare(url)) {
          if (!title || mapped.title === title) return
          next = updateTrailNodeMeta(file, mapped.id, { title })
          nodeId = mapped.id
        } else {
          const branch = appendBranchNode(file, mapped?.id || file.meta.activeNode, url, title || displayDomain(url),
            { activate: !file.meta.activeNode || mapped?.id === file.meta.activeNode })
          next = branch.doc
          nodeId = branch.node.id
        }
        try {
          await this.api.saveBrowserFile(documentId, { version: file.version, ...next })
          delete this.fileErrors[documentId]
          if (this.tabs.some(t => t.id === tab.id)) this.tabToNode.set(tab.id, nodeId)
          return
        } catch (cause) {
          if (attempt === 0 && isBrowserVersionConflict(cause)) continue
          throw cause
        }
      }
    }
    this.pendingVisits[documentId] = (this.pendingVisits[documentId] ?? 0) + 1
    const pending = (this.inactiveSave ?? Promise.resolve()).then(save).catch(cause => {
      this.fileErrors[documentId] = this.error = errorMessage(cause)
    }).finally(() => {
      if (!--this.pendingVisits[documentId]) delete this.pendingVisits[documentId]
      if (this.inactiveSave === pending) this.inactiveSave = null
    })
    this.inactiveSave = pending
  }

  private reconcileTrailWithTab(tab: BrowserTab): void {
    if (!this.belongsToFile(tab)) return
    const fileId = this.activeFile?.id ?? ''
    const doc = this.trailDocument
    if (!doc) return

    const isActive = this.isTabActive(tab)
    const cleanUrl = (tab.url ?? '').trim()
    const cleanTitle = (tab.title ?? '').trim()
    const cleanFavicon = (tab.faviconUrl ?? '').trim()
    const current = getActiveTrailNode(doc)

    // Guard programmatic navigation (openBrowserFile / switchTrailNode / addNewTrailBranch)
    // so switching nodes or loading the active node never creates duplicate branches.
    if (this.programmaticNav && this.programmaticNav.tabId === tab.id) {
      const prog = this.programmaticNav
      const targetNode = prog.fileId === fileId ? findTrailNode(doc, prog.nodeId) : null
      if (!targetNode) {
        // Stale programmatic navigation from another file or removed node: clear guard and reconcile normally.
        this.programmaticNav = null
      } else {
        this.tabToNode.set(tab.id, targetNode.id)
        const normClean = normalizeUrlForCompare(cleanUrl)
        const normFrom = normalizeUrlForCompare(prog.fromUrl)
        const normProg = normalizeUrlForCompare(prog.url)
        const stillOnPreviousPage =
          Boolean(normFrom) && normFrom !== normProg && normClean === normFrom

        if (stillOnPreviousPage) {
          // Late title/favicon/status event from the outgoing page before Chromium commits
          // navigation to prog.url: never stamp the outgoing page's metadata onto targetNode.
          return
        }

        const patch: { url?: string; title?: string; faviconUrl?: string } = {}
        if (
          !isBlankUrl(cleanUrl) &&
          !tab.loading &&
          normClean !== normalizeUrlForCompare(targetNode.url)
        ) {
          patch.url = cleanUrl
        }
        const titleIsRawUrl =
          Boolean(cleanTitle) &&
          (cleanTitle === cleanUrl || normalizeUrlForCompare(cleanTitle) === normClean)
        if (
          cleanTitle &&
          cleanTitle !== 'about:blank' &&
          cleanTitle !== targetNode.title &&
          !(tab.loading && titleIsRawUrl && targetNode.title)
        ) {
          patch.title = cleanTitle
        }
        const effectiveUrl = patch.url || cleanUrl || targetNode.url
        if (cleanFavicon && urlOrigin(effectiveUrl) && cleanFavicon !== targetNode.faviconUrl) {
          this.rememberFavicon(effectiveUrl, cleanFavicon, targetNode.id)
          patch.faviconUrl = cleanFavicon
        } else if (patch.url && urlOrigin(patch.url) !== urlOrigin(targetNode.url)) {
          this.deleteNodeFavicon(fileId, targetNode.id)
        }
        if (patch.url || patch.title || patch.faviconUrl) {
          const updated = updateTrailNodeMeta(doc, targetNode.id, patch)
          this.applyTrailDocument(updated, { scheduleSave: Boolean(patch.url || patch.title) })
        }
        // Once the requested URL appears the next navigation is a separate
        // visit, even if this load never sent a final completion event.
        if (normClean === normProg || (!tab.loading && (!isBlankUrl(cleanUrl) || isBlankUrl(prog.url)))) {
          this.programmaticNav = null
        }
        return
      }
    }

    if (!isRecordableTrailUrl(cleanUrl)) return

    // If this tab is already mapped to a Trail node, update it in place on same URL
    // or branch under it when its URL changes (preserving activeNode for inactive tabs).
    const mappedNodeId = this.tabToNode.get(tab.id)
    const mappedNode = mappedNodeId ? findTrailNode(doc, mappedNodeId) : null
    if (mappedNode) {
      if (this.pendingEngineSwitchTabId === tab.id) {
        const patch: { url?: string; title?: string; faviconUrl?: string } = {}
        if (cleanUrl && normalizeUrlForCompare(mappedNode.url) !== normalizeUrlForCompare(cleanUrl)) {
          patch.url = cleanUrl
        }
        if (cleanTitle && cleanTitle !== mappedNode.title) {
          patch.title = cleanTitle
        }
        if (cleanFavicon && cleanFavicon !== mappedNode.faviconUrl) {
          this.rememberFavicon(cleanUrl, cleanFavicon, mappedNode.id)
          patch.faviconUrl = cleanFavicon
        }
        if (patch.url || patch.title || patch.faviconUrl) {
          const updated = updateTrailNodeMeta(doc, mappedNode.id, patch)
          this.applyTrailDocument(updated, { scheduleSave: Boolean(patch.url || patch.title) })
        }
        if (!tab.loading) {
          this.pendingEngineSwitchTabId = null
        }
        return
      }

      if (isBlankUrl(mappedNode.url)) {
        if (cleanFavicon) {
          this.rememberFavicon(cleanUrl, cleanFavicon, mappedNode.id)
        }
        const updated = updateTrailNodeMeta(doc, mappedNode.id, {
          url: cleanUrl,
          title: cleanTitle || displayDomain(cleanUrl),
          ...(cleanFavicon ? { faviconUrl: cleanFavicon } : {}),
        })
        this.applyTrailDocument(updated, { scheduleSave: true })
        return
      }

      if (normalizeUrlForCompare(mappedNode.url) === normalizeUrlForCompare(cleanUrl)) {
        const patch: { title?: string; faviconUrl?: string } = {}
        if (cleanTitle && cleanTitle !== mappedNode.title) {
          patch.title = cleanTitle
        }
        if (cleanFavicon && cleanFavicon !== mappedNode.faviconUrl) {
          this.rememberFavicon(cleanUrl, cleanFavicon, mappedNode.id)
          patch.faviconUrl = cleanFavicon
        }
        if (patch.title || patch.faviconUrl) {
          const updated = updateTrailNodeMeta(doc, mappedNode.id, patch)
          this.applyTrailDocument(updated, { scheduleSave: Boolean(patch.title) })
        }
        return
      }

      // Native Back can arrive before Chromium updates canGoForward.
      // Reuse an ancestor instead of growing A → B → A → B loops.
      if (isActive && mappedNode.parentId) {
        const byId = new Map(doc.nodes.map(node => [node.id, node]))
        let ancestor = byId.get(mappedNode.parentId)
        while (ancestor) {
          if (normalizeUrlForCompare(ancestor.url) === normalizeUrlForCompare(cleanUrl)) {
            this.tabToNode.set(tab.id, ancestor.id)
            this.applyTrailDocument(activateTrailNode(doc, ancestor.id), { scheduleSave: true })
            void this.syncActiveAnnotations(tab.id)
            return
          }
          byId.delete(ancestor.id)
          ancestor = byId.get(ancestor.parentId)
        }
      }

      if (isActive) {
        let { doc: nextDoc, node: created } = navigateFromNode(
          doc,
          mappedNode.id,
          cleanUrl,
          cleanTitle || displayDomain(cleanUrl),
        )
        if (cleanFavicon) {
          this.rememberFavicon(cleanUrl, cleanFavicon, created.id)
          nextDoc = updateTrailNodeMeta(nextDoc, created.id, { faviconUrl: cleanFavicon })
        }
        this.tabToNode.set(tab.id, created.id)
        this.applyTrailDocument(nextDoc, { scheduleSave: true })
        void this.syncActiveAnnotations(tab.id)
      } else {
        const { doc: nextDoc, node: created } = appendBranchNode(
          doc,
          mappedNode.id,
          cleanUrl,
          cleanTitle || displayDomain(cleanUrl),
          { activate: false, faviconUrl: cleanFavicon || undefined },
        )
        if (cleanFavicon) {
          this.rememberFavicon(cleanUrl, cleanFavicon, created.id)
        }
        this.tabToNode.set(tab.id, created.id)
        this.applyTrailDocument(nextDoc, { scheduleSave: true })
      }
      return
    }

    // Tab is not yet in tabToNode. Avoid duplicating the initial active node when
    // loading an existing file or navigating from an initial blank placeholder node.
    if (isActive && current && !this.isNodeMappedToOtherTab(current.id, tab.id)) {
      if (isBlankUrl(current.url)) {
        this.tabToNode.set(tab.id, current.id)
        if (cleanFavicon) {
          this.rememberFavicon(cleanUrl, cleanFavicon, current.id)
        }
        const updated = updateTrailNodeMeta(doc, current.id, {
          url: cleanUrl,
          title: cleanTitle || displayDomain(cleanUrl),
          ...(cleanFavicon ? { faviconUrl: cleanFavicon } : {}),
        })
        this.applyTrailDocument(updated, { scheduleSave: true })
        return
      }
      if (normalizeUrlForCompare(current.url) === normalizeUrlForCompare(cleanUrl)) {
        this.tabToNode.set(tab.id, current.id)
        const patch: { title?: string; faviconUrl?: string } = {}
        if (cleanTitle && cleanTitle !== current.title) {
          patch.title = cleanTitle
        }
        if (cleanFavicon && cleanFavicon !== current.faviconUrl) {
          this.rememberFavicon(cleanUrl, cleanFavicon, current.id)
          patch.faviconUrl = cleanFavicon
        }
        if (patch.title || patch.faviconUrl) {
          const updated = updateTrailNodeMeta(doc, current.id, patch)
          this.applyTrailDocument(updated, { scheduleSave: Boolean(patch.title) })
        }
        return
      }
    }

    // Record a new Trail node parented under the opening tab's node (if known),
    // or the current active Trail node (or root when the Trail is empty).
    const parentFromTab = tab.parentTabId && this.tabs.some(t => t.id === tab.parentTabId && this.belongsToFile(t)) ? this.tabToNode.get(tab.parentTabId) : undefined
    const resolvedParentId =
      (parentFromTab && findTrailNode(doc, parentFromTab) ? parentFromTab : '') ||
      current?.id ||
      ''

    const { doc: nextDoc, node: created } = appendBranchNode(
      doc,
      resolvedParentId,
      cleanUrl,
      cleanTitle || displayDomain(cleanUrl),
      { activate: isActive, faviconUrl: cleanFavicon || undefined },
    )
    if (cleanFavicon) {
      this.rememberFavicon(cleanUrl, cleanFavicon, created.id)
    }
    this.tabToNode.set(tab.id, created.id)
    this.applyTrailDocument(nextDoc, { scheduleSave: true })
    if (isActive) {
      void this.syncActiveAnnotations(tab.id)
    }
  }

  private applyTrailDocument(
    nextDoc: BrowserTrailDocument,
    options: { scheduleSave?: boolean; saveNow?: boolean } = {},
  ): void {
    const file = this.activeFile
    if (!file) return
    this.trailMutationSeq += 1
    const prevActiveId = file.meta.activeNode
    const normalized = normalizeBrowserDocument(nextDoc)
    for (const node of normalized.nodes) {
      if (node.faviconUrl) {
        this.rememberFavicon(node.url, node.faviconUrl, node.id)
      }
    }
    const hydratedNodes = this.hydrateNodeFavicons(file.id, normalized.nodes)
    this.activeFile = {
      ...file,
      meta: normalized.meta,
      nodes: hydratedNodes,
      annotations: normalized.annotations,
    }
    const nextActiveId = normalized.meta.activeNode
    if (nextActiveId && nextActiveId !== prevActiveId) {
      this.expandAncestorsOf(nextActiveId, hydratedNodes)
    }
    if (options.saveNow) {
      void this.saveActiveFileNow()
    } else if (options.scheduleSave) {
      this.scheduleSaveActiveFile()
    }
  }

  private scheduleSaveActiveFile(): void {
    if (!this.activeFile) return
    this.saveDirty = true
    if (this.saveTimer !== null) clearTimeout(this.saveTimer)
    this.saveTimer = setTimeout(() => {
      this.saveTimer = null
      void this.flushActiveFileSave()
    }, FILE_SAVE_DEBOUNCE_MS)
  }

  async saveActiveFileNow(): Promise<void> {
    if (!this.activeFile) return
    this.saveDirty = true
    await this.flushActiveFileSave()
  }

  async flushActiveFileSave(): Promise<void> {
    while (this.inactiveSave) await this.inactiveSave
    while (this.savePromise || (this.saveDirty && this.activeFile)) {
      if (this.saveTimer !== null) {
        clearTimeout(this.saveTimer)
        this.saveTimer = null
      }
      if (!this.savePromise && this.saveDirty && this.activeFile) {
        this.savePromise = this.drainFileSave()
      }
      if (this.savePromise) {
        await this.savePromise
      } else {
        break
      }
    }
  }

  private recordSyncedBase(file: Pick<BrowserFileDTO, 'nodes' | 'annotations'>): void {
    this.baseNodeIds = new Set(file.nodes.map(node => node.id))
    this.baseAnnotationIds = new Set(file.annotations.map(ann => ann.id))
  }

  private mergeBrowserConflict(latest: BrowserFileDTO, local: BrowserFileDTO): BrowserTrailDocument {
    const localNodeIds = new Set(local.nodes.map(node => node.id))
    const mergedNodes = [...local.nodes]
    for (const remoteNode of latest.nodes) {
      if (!localNodeIds.has(remoteNode.id) && !this.baseNodeIds.has(remoteNode.id)) {
        mergedNodes.push(remoteNode)
      }
    }
    const localAnnIds = new Set(local.annotations.map(ann => ann.id))
    const mergedAnnotations = [...local.annotations]
    for (const remoteAnn of latest.annotations) {
      if (!localAnnIds.has(remoteAnn.id) && !this.baseAnnotationIds.has(remoteAnn.id)) {
        mergedAnnotations.push(remoteAnn)
      }
    }
    return normalizeBrowserDocument({
      meta: local.meta,
      nodes: mergedNodes,
      annotations: mergedAnnotations,
    })
  }

  private async drainFileSave(): Promise<void> {
    this.fileSaving = true
    try {
      while (this.saveDirty && this.activeFile) {
        if (this.saveTimer !== null) {
          clearTimeout(this.saveTimer)
          this.saveTimer = null
        }
        const current = this.activeFile
        let mutationSeq = this.trailMutationSeq
        this.saveDirty = false
        try {
          let saved: BrowserFileDTO
          let mergedConflict = false
          try {
            saved = await this.api.saveBrowserFile(current.id, {
              version: current.version,
              meta: current.meta,
              nodes: current.nodes,
              annotations: current.annotations,
            })
          } catch (cause) {
            if (!isBrowserVersionConflict(cause)) throw cause
            const latest = await this.api.getBrowserFile(current.id)
            if (this.activeFile?.id !== current.id) return
            mutationSeq = this.trailMutationSeq
            this.saveDirty = false
            const merged = this.mergeBrowserConflict(latest, this.activeFile)
            saved = await this.api.saveBrowserFile(current.id, {
              version: latest.version,
              meta: merged.meta,
              nodes: merged.nodes,
              annotations: merged.annotations,
            })
            mergedConflict = true
          }
          delete this.fileErrors[current.id]
          if (this.activeFile?.id === current.id) {
            if (!this.saveDirty && this.trailMutationSeq === mutationSeq) {
              this.activeFile = {
                ...saved,
                title: mergedConflict ? (saved.title || this.activeFile.title) : (this.activeFile.title || saved.title),
                nodes: this.hydrateNodeFavicons(saved.id, saved.nodes),
              }
              this.recordSyncedBase(this.activeFile)
            } else {
              // Never overwrite newer in-memory nodes/annotations with an older save response,
              // but do fold in any externally added items merged during conflict recovery.
              const mergedLive = mergedConflict
                ? this.mergeBrowserConflict(saved, this.activeFile)
                : null
              this.activeFile = {
                ...this.activeFile,
                title: mergedConflict ? (saved.title || this.activeFile.title) : this.activeFile.title,
                folderId: saved.folderId,
                version: saved.version,
                updatedAt: saved.updatedAt,
                ...(mergedLive ? {
                  nodes: this.hydrateNodeFavicons(saved.id, mergedLive.nodes),
                  annotations: mergedLive.annotations,
                } : {}),
              }
              this.recordSyncedBase(saved)
            }
          }
        } catch (cause) {
          this.fileErrors[current.id] = this.error = errorMessage(cause)
          return
        }
      }
    } finally {
      this.fileSaving = false
      this.savePromise = null
      if (this.saveDirty && this.activeFile) {
        this.savePromise = this.drainFileSave()
      }
    }
  }

  private findEventSeq = 0

  private applyFindResult(result: BrowserFindResult): void {
    if (result.tabId && result.tabId !== this.activeTab?.id) return
    if (!this.findQuery) return
    if (result.query && result.query !== this.findQuery) return
    this.findMatches = Math.max(0, result.matches)
    this.findActiveOrdinal = Math.max(0, result.activeMatchOrdinal)
  }

  // ---- File-over-App (`kind: browser`) & Trail ----

  syncActiveFileTitle(title: string): void {
    const file = this.activeFile
    if (!file || !title || file.title === title) return
    this.activeFile = { ...file, title }
  }

  syncActiveFileMeta(patch: { id?: string; title?: string; version?: number; folderId?: string | null; updatedAt?: string }): void {
    const file = this.activeFile
    if (!file || (patch.id && patch.id !== file.id)) return
    const nextVersion = typeof patch.version === 'number' && patch.version > file.version ? patch.version : file.version
    const nextTitle = patch.title ? patch.title : file.title
    const nextFolderId = patch.folderId !== undefined ? patch.folderId : file.folderId
    const nextUpdatedAt = patch.updatedAt ? patch.updatedAt : file.updatedAt
    if (
      nextVersion === file.version &&
      nextTitle === file.title &&
      nextFolderId === file.folderId &&
      nextUpdatedAt === file.updatedAt
    ) {
      return
    }
    this.activeFile = {
      ...file,
      title: nextTitle,
      version: nextVersion,
      folderId: nextFolderId,
      updatedAt: nextUpdatedAt,
    }
  }

  async reconcileActiveFile(listedVersion?: number, projectId?: string): Promise<void> {
    while (this.activeFile && (!projectId || this.activeFile.projectId === projectId)) {
      if (this.savePromise) await this.savePromise
      const current = this.activeFile
      if (!current || (projectId && current.projectId !== projectId)) return
      if (listedVersion !== undefined && listedVersion <= current.version) return
      if (this.saveDirty) {
        await this.flushActiveFileSave()
        return
      }
      let remote: BrowserFileDTO
      try {
        remote = await this.api.getBrowserFile(current.id)
      } catch {
        return
      }
      if (this.activeFile?.id !== current.id || this.savePromise) continue
      if (remote.version <= this.activeFile.version) return
      if (this.saveDirty) {
        await this.flushActiveFileSave()
        return
      }
      const normalized = normalizeBrowserDocument({
        meta: remote.meta,
        nodes: remote.nodes,
        annotations: remote.annotations,
      })
      const dto: BrowserFileDTO = {
        ...remote,
        meta: normalized.meta,
        nodes: this.hydrateNodeFavicons(remote.id, normalized.nodes),
        annotations: normalized.annotations,
      }
      this.activeFile = dto
      this.recordSyncedBase(dto)
      delete this.fileErrors[dto.id]
      if (this.activeTab) {
        void this.syncActiveAnnotations(this.activeTab.id)
      }
      return
    }
  }

  clearActiveFile(): void {
    this.agentProjectId = ''
    this.activeFileLoadSeq++
    this.fileLoading = false
    if (this.saveTimer !== null) {
      clearTimeout(this.saveTimer)
      this.saveTimer = null
    }
    this.saveDirty = false
    this.baseNodeIds = new Set()
    this.baseAnnotationIds = new Set()
    this.activeFile = null
    this.tabToNode.clear()
    this.ignoredPreexistingTabs.clear()
    this.collapsedTrailNodeIds = new Set()
    this.pinModeActive = false
    this.repinAnnotationId = null
    this.programmaticNav = null
    this.pendingFocusAnnotationId = null
    void this.syncViewportVisibility()
  }

  ensureFile(): Promise<BrowserFileDTO | null> {
    if (this.activeFile) {
      const project = this.hostHooks.currentProject?.() ?? this.activeFile.projectId
      return Promise.resolve(project === this.activeFile.projectId ? this.activeFile : null)
    }
    if (!this.preparing) {
      this.preparing = this.openBrowserFile('', { implicit: true }).finally(() => { this.preparing = null })
    }
    return this.preparing
  }

  async openBrowserFile(docId: string, {
    followAgent = false,
    implicit = false,
    project = this.hostHooks.currentProject?.() ?? '',
  } = {}): Promise<BrowserFileDTO | null> {
    const cleanId = docId.trim()
    if ((!cleanId && !implicit) || (this.hostHooks.currentProject && !project)) return null
    const seq = ++this.activeFileLoadSeq
    if (this.activeFile) {
      await this.flushActiveFileSave()
    }
    const prevSameFile = this.activeFile?.id === cleanId ? this.activeFile : null
    this.fileLoading = true
    this.error = ''
    try {
      const loaded = await this.api.ensureBrowserDocument(project, cleanId)
      if (!loaded.id || !loaded.projectId || (project && loaded.projectId !== project) || (cleanId && loaded.id !== cleanId)) {
        throw new Error('Browser file does not belong to this project')
      }
      if (followAgent && !presence.followEnabled) return null
      if (implicit || followAgent) await this.hostHooks.onFilesChanged?.()
      if (this.hostHooks.currentProject && this.hostHooks.currentProject() !== loaded.projectId) return null
      if (seq !== this.activeFileLoadSeq) return null
      if (
        prevSameFile &&
        this.activeFile?.id === cleanId &&
        loaded.version === prevSameFile.version &&
        (!this.hasAnyReadyEngine || Boolean(this.activeTab) || !this.activeTrailNode?.url?.trim())
      ) {
        await this.syncViewportVisibility()
        this.requestBoundsSync()
        return this.activeFile
      }
      const normalized = normalizeBrowserDocument({
        meta: loaded.meta,
        nodes: loaded.nodes,
        annotations: loaded.annotations,
      })
      const dto: BrowserFileDTO = {
        ...loaded,
        meta: normalized.meta,
        nodes: this.hydrateNodeFavicons(loaded.id, normalized.nodes),
        annotations: normalized.annotations,
      }
      this.activeFile = dto
      this.recordSyncedBase(dto)
      delete this.fileErrors[dto.id]
      // Native tab IDs stay bound to a file for their entire lifetime.
      for (const tab of this.tabs) {
        if (!tab.documentId) this.tabToNode.delete(tab.id)
      }
      this.ignoredPreexistingTabs = new Set(
        this.tabs.filter(t => t.id !== this.activeTab?.id && t.documentId !== dto.id).map(t => t.id),
      )
      this.collapsedTrailNodeIds = new Set()
      this.pinModeActive = false
      this.repinAnnotationId = null
      this.programmaticNav = null
      this.pendingFocusAnnotationId = null

      const activeNode = getActiveTrailNode(normalized)
      // Restoring the saved URL would navigate the agent away mid-operation.
      if (this.hasAnyReadyEngine && !followAgent) {
        const targetUrl = activeNode?.url?.trim() || ''
        let tab = this.activeTab
        const restored = activeNode && this.findLiveTabForNode(activeNode.id)
        if (restored && restored.id !== tab?.id) {
          await this.activateTab(restored.id)
          tab = this.activeTab
        }
        if (targetUrl) {
          if (!tab) {
            this.programmaticNav = { fileId: dto.id, tabId: '', fromUrl: '', url: targetUrl, nodeId: activeNode?.id ?? '' }
            tab = await this.openTab({ url: targetUrl, activate: true })
            if (tab && activeNode && this.programmaticNav) {
              this.programmaticNav = { fileId: dto.id, tabId: tab.id, fromUrl: '', url: targetUrl, nodeId: activeNode.id }
            }
          } else if (normalizeUrlForCompare(tab.url) !== normalizeUrlForCompare(targetUrl)) {
            this.programmaticNav = {
              fileId: dto.id,
              tabId: tab.id,
              fromUrl: (tab.url ?? '').trim(),
              url: targetUrl,
              nodeId: activeNode?.id ?? '',
            }
            try {
              const updated = await this.api.navigate(tab.id, targetUrl)
              this.upsertTab(updated)
              tab = updated
            } catch (cause) {
              this.programmaticNav = null
              this.error = errorMessage(cause)
            }
          }
          if (tab && activeNode) {
            this.tabToNode.set(tab.id, activeNode.id)
          }
        } else if (tab && isRecordableTrailUrl(tab.url)) {
          // Opening an empty browser file while a live real URL is already loaded in the active tab:
          // seed the root trail node immediately so Trail never shows 0 for a visible page.
          this.reconcileTrailWithTab(tab)
        }
        if (tab) {
          await this.applyFileMetaToTab(tab, dto.meta)
          await this.syncActiveAnnotations(tab.id)
          await this.refreshAdBlockStatus(tab.id)
        }
      }
      await this.syncViewportVisibility()
      this.requestBoundsSync()
      return dto
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    } finally {
      if (seq === this.activeFileLoadSeq) this.fileLoading = false
    }
  }

  async createBrowserFile(req: BrowserCreateFileRequest = {}): Promise<BrowserFileDTO | null> {
    if (this.activeFile) {
      await this.flushActiveFileSave()
    }
    this.error = ''
    const seq = ++this.activeFileLoadSeq
    this.fileLoading = true
    try {
      const created = await this.api.createBrowserFile(req)
      if (this.hostHooks.currentProject && this.hostHooks.currentProject() !== created.projectId) return null
      await this.hostHooks.onFilesChanged?.()
      if (seq !== this.activeFileLoadSeq || (this.hostHooks.currentProject && this.hostHooks.currentProject() !== created.projectId)) return null
      const normalized = normalizeBrowserDocument({
        meta: created.meta,
        nodes: created.nodes,
        annotations: created.annotations,
      })
      const dto: BrowserFileDTO = {
        ...created,
        meta: normalized.meta,
        nodes: this.hydrateNodeFavicons(created.id, normalized.nodes),
        annotations: normalized.annotations,
      }
      this.activeFile = dto
      this.recordSyncedBase(dto)
      delete this.fileErrors[dto.id]
      // Native tab IDs stay bound to a file for their entire lifetime.
      for (const tab of this.tabs) {
        if (!tab.documentId) this.tabToNode.delete(tab.id)
      }
      this.ignoredPreexistingTabs = new Set(
        this.tabs.filter(t => t.id !== this.activeTab?.id && t.documentId !== dto.id).map(t => t.id),
      )
      this.collapsedTrailNodeIds = new Set()
      this.pinModeActive = false
      this.repinAnnotationId = null
      this.programmaticNav = null
      this.pendingFocusAnnotationId = null

      const activeNode = getActiveTrailNode(normalized)
      const initialUrl = activeNode?.url?.trim() || req.initialUrl?.trim() || ''
      if (this.hasAnyReadyEngine) {
        if (initialUrl) {
          const tab = await this.navigateTabProgrammatically(initialUrl, activeNode?.id ?? '')
          if (tab && activeNode) {
            this.tabToNode.set(tab.id, activeNode.id)
          }
        } else if (!this.activeTab) {
          await this.openTab({ url: 'about:blank', activate: true })
        } else if (!activeNode && isRecordableTrailUrl(this.activeTab.url)) {
          // A newly created browser file without initialUrl while a live page is already visible:
          // capture that page as the root trail node so Trail immediately reflects what is open.
          this.reconcileTrailWithTab(this.activeTab)
        }
        if (this.activeTab) {
          await this.applyFileMetaToTab(this.activeTab, dto.meta)
          await this.syncActiveAnnotations(this.activeTab.id)
          await this.refreshAdBlockStatus(this.activeTab.id)
        }
      }
      await this.syncViewportVisibility()
      return dto
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    } finally {
      if (seq === this.activeFileLoadSeq) this.fileLoading = false
    }
  }

  private async applyFileMetaToTab(tab: BrowserTab, meta: BrowserFileDTO['meta']): Promise<void> {
    const tasks: Promise<unknown>[] = []
    const zoom = clampBrowserZoom(meta.zoom)
    if (Math.abs((tab.zoomFactor || 1) - zoom) > 0.005) {
      tasks.push(this.api.setZoom(tab.id, zoom).catch(() => undefined))
    }
    if (meta.appearance && tab.appearance !== meta.appearance) {
      tasks.push(this.api.setAppearance(tab.id, meta.appearance).catch(() => undefined))
    }
    const preset = (meta.viewport || 'responsive') as BrowserViewportPreset
    if (tab.viewportPreset !== preset) {
      tasks.push(this.api.setViewport(tab.id, preset).catch(() => undefined))
    }
    if (tasks.length) {
      this.upsertTab({ ...tab, zoomFactor: zoom, appearance: meta.appearance, viewportPreset: preset })
      await Promise.allSettled(tasks)
    }
  }

  private async navigateTabProgrammatically(url: string, nodeId: string): Promise<BrowserTab | null> {
    if (!this.hasAnyReadyEngine) return null
    const fileId = this.activeFile?.id ?? ''
    let tab = this.activeTab
    if (!tab) {
      this.programmaticNav = { fileId, tabId: '', fromUrl: '', url, nodeId }
      tab = await this.openTab({ url: url || 'about:blank', activate: true })
      if (tab && this.programmaticNav) {
        this.programmaticNav = { fileId, tabId: tab.id, fromUrl: '', url, nodeId }
      }
      return tab
    }
    if (!url) return tab
    if (tab.url === url) {
      this.programmaticNav = null
      return tab
    }
    this.programmaticNav = { fileId, tabId: tab.id, fromUrl: (tab.url ?? '').trim(), url, nodeId }
    try {
      const updated = await this.api.navigate(tab.id, url)
      this.upsertTab(updated)
      return updated
    } catch (cause) {
      this.programmaticNav = null
      this.error = errorMessage(cause)
      return tab
    }
  }

  async switchTrailNode(nodeId: string): Promise<void> {
    const doc = this.trailDocument
    if (!doc) return
    const target = doc.nodes.find(n => n.id === nodeId)
    if (!target) return
    this.expandAncestorsOf(nodeId, doc.nodes)
    const nextDoc = activateTrailNode(doc, nodeId)
    this.applyTrailDocument(nextDoc, { saveNow: true })
    if (this.hasAnyReadyEngine) {
      const mappedTab = this.findLiveTabForNode(target.id)
      if (
        mappedTab &&
        (isBlankUrl(target.url) || normalizeUrlForCompare(mappedTab.url) === normalizeUrlForCompare(target.url))
      ) {
        this.programmaticNav = null
        if (this.activeTabId !== mappedTab.id) {
          await this.activateTab(mappedTab.id)
        }
        await this.syncActiveAnnotations(mappedTab.id)
        await this.refreshAdBlockStatus(mappedTab.id)
        return
      }
      const tab = await this.navigateTabProgrammatically(target.url, target.id)
      if (tab) {
        this.tabToNode.set(tab.id, target.id)
        await this.syncActiveAnnotations(tab.id)
        await this.refreshAdBlockStatus(tab.id)
      }
    }
  }

  async addNewTrailBranch(url = ''): Promise<TrailNode | null> {
    const cleanUrl = url.trim()
    if (!this.activeFile && !await this.ensureFile()) return null
    const doc = this.trailDocument
    if (!doc) return null
    const { doc: nextDoc, node } = addRootNode(
      doc,
      cleanUrl || 'about:blank',
      cleanUrl ? displayDomain(cleanUrl) : 'New Tab',
    )
    this.applyTrailDocument(nextDoc, { saveNow: true })
    if (this.hasAnyReadyEngine) {
      const tab = await this.navigateTabProgrammatically(cleanUrl || 'about:blank', node.id)
      if (tab) {
        this.tabToNode.set(tab.id, node.id)
        await this.syncActiveAnnotations(tab.id)
        await this.refreshAdBlockStatus(tab.id)
      }
    }
    return node
  }

  async closeTrailNode(nodeId: string): Promise<void> {
    const doc = this.trailDocument
    if (!doc) return
    const fileId = this.activeFile?.id
    if (fileId) {
      this.deleteNodeFavicon(fileId, nodeId)
    }
    const prevActiveId = this.activeTrailNode?.id ?? ''
    for (const [tabId, mappedId] of [...this.tabToNode.entries()]) {
      if (mappedId === nodeId && this.tabs.some(t => t.id === tabId && this.belongsToFile(t))) this.tabToNode.delete(tabId)
    }
    if (this.collapsedTrailNodeIds.has(nodeId)) {
      const nextCollapsed = new Set(this.collapsedTrailNodeIds)
      nextCollapsed.delete(nodeId)
      this.collapsedTrailNodeIds = nextCollapsed
    }
    const nextDoc = removeTrailNode(doc, nodeId)
    this.applyTrailDocument(nextDoc, { saveNow: true })
    const nextActive = getActiveTrailNode(nextDoc)
    if (nextActive) {
      if (nextActive.id !== prevActiveId && this.hasAnyReadyEngine) {
        const mappedTab = this.findLiveTabForNode(nextActive.id)
        if (
          mappedTab &&
          (isBlankUrl(nextActive.url) || normalizeUrlForCompare(mappedTab.url) === normalizeUrlForCompare(nextActive.url))
        ) {
          this.programmaticNav = null
          if (this.activeTabId !== mappedTab.id) {
            await this.activateTab(mappedTab.id)
          }
          await this.syncActiveAnnotations(mappedTab.id)
          await this.refreshAdBlockStatus(mappedTab.id)
        } else {
          const tab = await this.navigateTabProgrammatically(nextActive.url, nextActive.id)
          if (tab) {
            this.tabToNode.set(tab.id, nextActive.id)
            await this.syncActiveAnnotations(tab.id)
            await this.refreshAdBlockStatus(tab.id)
          }
        }
      }
    } else if (this.activeTab) {
      await this.closeTab(this.activeTab.id)
    }
  }

  async extractTrailNode(nodeId: string, title = ''): Promise<BrowserFileDTO | null> {
    const file = this.activeFile
    if (!file) return null
    await this.flushActiveFileSave()
    try {
      const extracted = await this.api.extractBrowserNode(file.id, nodeId, title)
      this.hostHooks.onFilesChanged?.()
      return extracted
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    }
  }

  // ---- Annotations & Pin Mode ----

  async syncActiveAnnotations(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId || !this.hasAnyReadyEngine) return
    const node = this.activeTrailNode
    const anns = node ? this.activeNodeAnnotations : []
    try {
      await this.api.syncAnnotations(tabId, anns, this.pinsVisible, node?.id ?? '')
    } catch {
      // Page may still be loading; overlay will request sync on `ready`.
    }
  }

  async startPinMode(repinAnnotationId = ''): Promise<void> {
    const tabId = this.activeTab?.id
    if (!tabId || !this.hasAnyReadyEngine) return
    if (repinAnnotationId && this.activeFile) {
      const targetAnn = this.activeFile.annotations.find(a => a.id === repinAnnotationId)
      if (targetAnn && targetAnn.node && targetAnn.node !== this.activeTrailNode?.id) {
        await this.switchTrailNode(targetAnn.node)
      }
    }
    const currentTabId = this.activeTab?.id ?? tabId
    this.pinModeActive = true
    this.repinAnnotationId = repinAnnotationId || null
    try {
      await this.api.startPinMode(currentTabId, repinAnnotationId)
    } catch (cause) {
      this.pinModeActive = false
      this.repinAnnotationId = null
      this.error = errorMessage(cause)
    }
  }

  async startClipElementMode(): Promise<void> {
    if (this.clipModeActive) {
      await this.cancelPinMode()
      return
    }
    await this.startPinMode(CLIP_MODE_TOKEN)
  }

  consumePendingElementClip(): PendingBrowserElementClip | null {
    const clip = this.pendingElementClip
    if (clip) this.pendingElementClip = null
    return clip
  }

  async cancelPinMode(): Promise<void> {
    const tabId = this.activeTab?.id
    this.pinModeActive = false
    this.repinAnnotationId = null
    if (!tabId || !this.hasAnyReadyEngine) return
    try {
      await this.api.cancelPinMode(tabId)
    } catch {
      // Ignore if tab closed or overlay inactive.
    }
  }

  async focusAnnotation(annotationId: string): Promise<void> {
    const file = this.activeFile
    if (!file) return
    const ann = file.annotations.find(item => item.id === annotationId)
    if (!ann) return
    const activeNodeId = this.activeTrailNode?.id ?? ''
    if (ann.node && ann.node !== activeNodeId) {
      this.pendingFocusAnnotationId = annotationId
      await this.switchTrailNode(ann.node)
      return
    }
    const tabId = this.activeTab?.id
    if (!tabId || !this.hasAnyReadyEngine) return
    try {
      await this.api.focusAnnotation(tabId, annotationId)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async keepAsPageNote(annotationId: string): Promise<void> {
    const doc = this.trailDocument
    if (!doc) return
    const nextDoc = convertAnnotationToPageNote(doc, annotationId)
    this.applyTrailDocument(nextDoc, { saveNow: true })
    await this.syncActiveAnnotations()
  }

  async deleteAnnotation(annotationId: string): Promise<void> {
    const doc = this.trailDocument
    if (!doc) return
    const nextDoc = deleteTrailAnnotation(doc, annotationId)
    this.applyTrailDocument(nextDoc, { saveNow: true })
    await this.syncActiveAnnotations()
  }

  async toggleHidePins(): Promise<void> {
    const nextHidden = !this.settings.hideAnnotationPins
    await this.updateSettings({ hideAnnotationPins: nextHidden })
    const tabId = this.activeTab?.id
    if (tabId && this.hasAnyReadyEngine) {
      try {
        await this.api.setPinsVisible(tabId, !nextHidden)
      } catch (cause) {
        this.error = errorMessage(cause)
      }
    }
  }

  private async handleAnnotationEvent(payload: BrowserAnnotationEvent): Promise<void> {
    if (!payload || !payload.event) return
    const { tabId, event } = payload
    if (tabId && this.activeTab?.id && tabId !== this.activeTab.id) return

    switch (event.type) {
      case 'ready': {
        await this.syncActiveAnnotations(tabId || this.activeTab?.id)
        const pendingId = this.pendingFocusAnnotationId
        if (pendingId) {
          this.pendingFocusAnnotationId = null
          const targetTab = tabId || this.activeTab?.id
          if (targetTab) {
            try { await this.api.focusAnnotation(targetTab, pendingId) } catch { /* Ignore. */ }
          }
        }
        return
      }

      case 'pin_mode_changed': {
        this.pinModeActive = Boolean(event.active)
        this.repinAnnotationId = event.active ? (event.repinId || null) : null
        return
      }

      case 'create': {
        if (!this.activeFile || !event.annotation) return
        let doc = this.trailDocument
        if (!doc) return
        let node = getActiveTrailNode(doc)
        if (!node && this.activeTab?.url) {
          const added = addRootNode(doc, this.activeTab.url, this.activeTab.title || displayDomain(this.activeTab.url))
          doc = added.doc
          node = added.node
        }
        if (!node) return
        const ann = event.annotation
        const { doc: nextDoc } = addTrailAnnotation(doc, {
          id: ann.id || undefined,
          node: node.id,
          selector: ann.selector,
          exact: ann.exact,
          elementLabel: ann.elementLabel,
          prefix: ann.prefix,
          suffix: ann.suffix,
          rect: ann.rect ?? undefined,
          color: ann.color,
          pageLevel: Boolean(ann.pageLevel),
          unanchored: Boolean(ann.unanchored),
          quote: ann.quote,
          body: ann.body ?? '',
        })
        this.pinModeActive = false
        this.repinAnnotationId = null
        this.applyTrailDocument(nextDoc, { saveNow: true })
        await this.syncActiveAnnotations(tabId || this.activeTab?.id)
        return
      }

      case 'update': {
        const doc = this.trailDocument
        if (!doc || !event.id) return
        const nextDoc = updateTrailAnnotation(doc, event.id, {
          ...(event.body !== undefined ? { body: event.body } : {}),
          ...(event.color !== undefined ? { color: event.color } : {}),
        })
        this.applyTrailDocument(nextDoc, { saveNow: true })
        await this.syncActiveAnnotations(tabId || this.activeTab?.id)
        return
      }

      case 'delete': {
        const doc = this.trailDocument
        if (!doc || !event.id) return
        const nextDoc = deleteTrailAnnotation(doc, event.id)
        this.applyTrailDocument(nextDoc, { saveNow: true })
        await this.syncActiveAnnotations(tabId || this.activeTab?.id)
        return
      }

      case 'heal': {
        const doc = this.trailDocument
        if (!doc || !event.id) return
        const nextDoc = healAnnotationSelector(doc, event.id, event.selector ?? '', event.rect ?? undefined)
        this.applyTrailDocument(nextDoc, { scheduleSave: true })
        return
      }

      case 'repin': {
        const doc = this.trailDocument
        if (!doc || !event.id) return
        const nextDoc = updateTrailAnnotation(doc, event.id, {
          selector: event.selector ?? '',
          exact: event.exact ?? '',
          elementLabel: event.elementLabel ?? '',
          prefix: event.prefix ?? '',
          suffix: event.suffix ?? '',
          rect: event.rect ?? null,
          unanchored: false,
          pageLevel: false,
        })
        this.pinModeActive = false
        this.repinAnnotationId = null
        this.applyTrailDocument(nextDoc, { saveNow: true })
        await this.syncActiveAnnotations(tabId || this.activeTab?.id)
        return
      }

      case 'clip_element': {
        this.pinModeActive = false
        this.repinAnnotationId = null
        const targetTabId = tabId || this.activeTab?.id || ''
        const selector = (event.selector ?? '').trim()
        if (!targetTabId || !selector) return
        this.clippingElement = true
        try {
          const shot = await this.saveTabScreenshotToVault(targetTabId, {
            selector,
            padding: 8,
            scrollIntoView: false,
            format: 'png',
          })
          if (!shot || !shot.assetPath) return
          const tab = this.tabs.find(t => t.id === targetTabId) ?? this.activeTab
          const url = (shot.url || tab?.url || this.activeTrailNode?.url || '').trim()
          const label = (shot.elementLabel || event.elementLabel || '').trim()
          const title = label || shot.title || tab?.title || this.activeTrailNode?.title || url || 'Element clip'
          this.pendingElementClip = {
            tabId: targetTabId,
            url,
            title,
            browserDocId: this.activeFile?.id || tab?.documentId || undefined,
            trailNodeId: this.activeTrailNode?.id || undefined,
            faviconUrl: tab?.faviconUrl || undefined,
            assetPath: shot.assetPath,
            width: shot.width,
            height: shot.height,
            selector: shot.selector || selector,
            elementLabel: label,
            capturedAt: shot.capturedAt || new Date().toISOString(),
          }
        } catch (cause) {
          this.error = errorMessage(cause)
        } finally {
          this.clippingElement = false
        }
        return
      }

      case 'anchor_status': {
        const doc = this.trailDocument
        if (!doc || !event.statuses) return
        const statuses: Record<string, AnnotationStatus> = {}
        for (const [id, raw] of Object.entries(event.statuses)) {
          if (raw === 'anchored' || raw === 'unanchored' || raw === 'page_level') {
            statuses[id] = raw
          }
        }
        // Update unanchored flags in memory without deleting notes/quotes.
        const nextDoc = setAnnotationStatuses(doc, statuses)
        this.applyTrailDocument(nextDoc)
        return
      }
    }
  }

  // ---- Ad Blocker ----

  async refreshAdBlockStatus(tabId = this.activeTab?.id ?? ''): Promise<BrowserAdBlockStatus> {
    try {
      const next = await this.api.getAdBlockStatus(tabId)
      this.adBlockStatus = next
      return next
    } catch {
      return this.adBlockStatus
    }
  }

  async setAdBlockEnabled(enabled: boolean): Promise<void> {
    this.adBlockStatus = { ...this.adBlockStatus, enabled }
    this.settings = { ...this.settings, adBlockEnabled: enabled }
    try {
      const next = await this.api.setAdBlockEnabled(enabled)
      this.adBlockStatus = next
      this.settings = {
        ...this.settings,
        adBlockEnabled: next.enabled,
        adBlockAllowlist: [...next.allowlist],
      }
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async toggleAdBlockSite(hostOrUrl?: string): Promise<void> {
    const target = (hostOrUrl ?? this.activeTab?.url ?? this.effectiveAdBlockHost).trim()
    if (!target) return
    try {
      const next = await this.api.toggleAdBlockSite(target)
      this.adBlockStatus = next
      this.settings = {
        ...this.settings,
        adBlockEnabled: next.enabled,
        adBlockAllowlist: [...next.allowlist],
      }
      if (this.activeTab && (!hostOrUrl || displayDomain(this.activeTab.url) === displayDomain(target))) {
        this.upsertTab({
          ...this.activeTab,
          adBlockPaused: next.paused,
          adBlockHost: next.host || this.activeTab.adBlockHost,
        })
      }
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- Multi-engine adaptive browser ----

  async refreshEngines(): Promise<readonly BrowserEngineInfo[]> {
    if (typeof this.api.listEngines !== 'function') return this.engines
    try {
      const next = await this.api.listEngines()
      this.applyEnginesStatus(next)
      return this.engines
    } catch {
      return this.engines
    }
  }

  async switchTabEngine(
    tabId: string,
    targetEngine: BrowserEngineID,
    options: BrowserSwitchEngineOptions = {},
  ): Promise<BrowserSwitchEngineResult | null> {
    if (!tabId || !targetEngine || typeof this.api.switchTabEngine !== 'function') return null
    this.switchingTabId = tabId
    this.engineSwitchError = null
    this.pendingDirtyConfirm = null
    this.pendingEngineSwitchTabId = tabId
    try {
      const result = await this.api.switchTabEngine(tabId, targetEngine, options)
      if (result.needsConfirmation) {
        this.pendingEngineSwitchTabId = null
        this.pendingDirtyConfirm = {
          tabId,
          targetEngine,
          remember: Boolean(options.remember),
          reason: options.reason,
          dirtyFieldCount: result.dirtyFieldCount ?? 0,
        }
        this.activeToolbarBar = 'engine'
        this.requestBoundsSync()
        return result
      }
      if (result.tab?.id) {
        this.upsertTab(result.tab)
      }
      if (result.switched) {
        this.pendingDirtyConfirm = null
        if (this.pendingSwitchRequest?.tabId === tabId) {
          this.pendingSwitchRequest = null
        }
        await this.syncActiveAnnotations(tabId)
        void this.refreshAdBlockStatus(tabId)
        void this.refreshEngines()
        this.requestBoundsSync()
      } else {
        this.pendingEngineSwitchTabId = null
      }
      return result
    } catch (cause) {
      this.pendingEngineSwitchTabId = null
      this.engineSwitchError = errorMessage(cause)
      this.activeToolbarBar = 'engine'
      this.requestBoundsSync()
      return null
    } finally {
      if (this.switchingTabId === tabId) {
        this.switchingTabId = null
      }
    }
  }

  async confirmDirtySwitch(): Promise<BrowserSwitchEngineResult | null> {
    const pending = this.pendingDirtyConfirm
    if (!pending) return null
    this.pendingDirtyConfirm = null
    return this.switchTabEngine(pending.tabId, pending.targetEngine, {
      force: true,
      remember: pending.remember,
      reason: pending.reason,
    })
  }

  cancelDirtySwitch(): void {
    if (!this.pendingDirtyConfirm && !this.engineSwitchError) return
    this.pendingDirtyConfirm = null
    this.engineSwitchError = null
    this.requestBoundsSync()
  }

  async dismissSuggestion(tabId = this.activeTab?.id, remember = false): Promise<void> {
    if (!tabId || typeof this.api.dismissCompatibilitySuggestion !== 'function') return
    try {
      await this.api.dismissCompatibilitySuggestion(tabId, remember)
      const index = this.tabs.findIndex(t => t.id === tabId)
      if (index !== -1 && this.tabs[index]?.compatibilitySuggestion) {
        const next = [...this.tabs]
        next[index] = { ...next[index], compatibilitySuggestion: null }
        this.tabs = next
      }
      if (remember) {
        void this.refreshEngines()
        void this.refreshSettings()
      }
      this.requestBoundsSync()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async setSiteEnginePreference(host: string, engine: BrowserEngineID | ''): Promise<void> {
    const cleanHost = host.trim().toLowerCase()
    if (!cleanHost || typeof this.api.setSiteEnginePreference !== 'function') return
    try {
      await this.api.setSiteEnginePreference(cleanHost, engine)
      const nextPrefs = { ...this.siteEnginePreferences }
      if (!engine) delete nextPrefs[cleanHost]
      else nextPrefs[cleanHost] = engine
      this.siteEnginePreferences = nextPrefs
      this.settings = { ...this.settings, siteEnginePreferences: nextPrefs }
      void this.refreshEngines()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async clearSiteEnginePreferences(): Promise<void> {
    if (typeof this.api.clearSiteEnginePreferences !== 'function') return
    try {
      await this.api.clearSiteEnginePreferences()
      this.siteEnginePreferences = {}
      this.settings = { ...this.settings, siteEnginePreferences: {} }
      void this.refreshEngines()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async respondEngineSwitchRequest(requestId: string, allow: boolean, remember = false): Promise<void> {
    if (!requestId || typeof this.api.respondEngineSwitchRequest !== 'function') return
    try {
      await this.api.respondEngineSwitchRequest(requestId, allow, remember)
      if (this.pendingSwitchRequest?.requestId === requestId) {
        this.pendingSwitchRequest = null
      }
      if (remember) {
        void this.refreshEngines()
        void this.refreshSettings()
      }
      this.requestBoundsSync()
    } catch (cause) {
      this.engineSwitchError = errorMessage(cause)
    }
  }

  async useWebKitNow(): Promise<void> {
    if (!this.webkitAvailable) return
    this.error = ''
    await this.updateSettings({ defaultEngine: 'webkit' })
    this.defaultEngine = 'webkit'
    this.engines = this.engines.map(e => ({ ...e, isDefault: e.id === 'webkit' }))
    await this.refreshEngines()
    const file = this.activeFile ?? await this.ensureFile()
    if (file && !this.activeTab) {
      const targetUrl = this.activeTrailNode?.url?.trim() || 'about:blank'
      await this.openTab({ url: targetUrl, engine: 'webkit', activate: true })
    }
    await this.syncViewportVisibility()
    this.requestBoundsSync()
  }

  // ---- Engine lifecycle ----

  async refreshStatus(): Promise<BrowserEngineStatus> {
    try {
      const status = await this.api.getStatus()
      this.applyStatus(status)
      return this.status
    } catch (cause) {
      this.error = errorMessage(cause)
      return this.status
    }
  }

  async installEngine(): Promise<BrowserEngineStatus> {
    if (this.engineBusy || this.installing) return this.status
    this.engineBusy = true
    this.error = ''
    this.verifyMessage = ''
    try {
      const next = await this.api.installEngine()
      this.applyStatus(next)
      if (next.installed) {
        await this.refreshEngines()
        await this.refreshTabs()
      }
      return this.status
    } catch (cause) {
      const message = errorMessage(cause)
      this.error = message
      this.status = { ...this.status, state: 'error', error: message }
      return this.status
    } finally {
      this.engineBusy = false
    }
  }

  async cancelInstall(): Promise<void> {
    try {
      await this.api.cancelInstall()
      this.progress = null
      if (!this.chromiumInstalled) {
        this.status = { ...this.status, state: 'not_installed', progress: null, error: '' }
      }
      this.error = ''
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async verifyEngine(): Promise<void> {
    if (this.engineBusy) return
    this.engineBusy = true
    this.error = ''
    this.verifyMessage = ''
    try {
      const result = await this.api.verifyEngine()
      this.verifyMessage = result.message || (result.ok ? 'Browser engine integrity verified.' : 'Verification failed.')
      if (!result.ok && result.error) this.error = result.error
      await this.refreshStatus()
    } catch (cause) {
      this.error = errorMessage(cause)
    } finally {
      this.engineBusy = false
    }
  }

  async updateEngine(): Promise<BrowserEngineStatus> {
    if (this.engineBusy || this.installing) return this.status
    this.engineBusy = true
    this.error = ''
    this.verifyMessage = ''
    try {
      const next = await this.api.updateEngine()
      this.applyStatus(next)
      return this.status
    } catch (cause) {
      const message = errorMessage(cause)
      this.error = message
      this.status = { ...this.status, state: 'error', error: message }
      return this.status
    } finally {
      this.engineBusy = false
    }
  }

  async uninstallEngine(options: UninstallEngineOptions = {}): Promise<BrowserEngineStatus> {
    if (this.engineBusy) return this.status
    this.engineBusy = true
    this.error = ''
    this.verifyMessage = ''
    try {
      const deleteSessionData = Boolean(options.deleteSessionData)
      if (!this.webkitAvailable || this.defaultEngine === 'chromium') {
        await this.syncViewportVisibility(false)
      }
      const next = await this.api.uninstallEngine({ deleteSessionData })
      if (this.webkitAvailable) {
        const remaining = this.tabs.filter(t => t.engine && t.engine !== 'chromium')
        this.applyTabs(remaining, remaining.some(t => t.id === this.activeTabId) ? this.activeTabId : (remaining[0]?.id ?? null))
      } else {
        this.tabs = []
        this.activeTabId = null
        this.tabToNode.clear()
        this.tabNavState.clear()
        this.ignoredPreexistingTabs.clear()
        this.tabPreviewCache.clear()
        this.backdrop = null
        this.findOpen = false
        this.findQuery = ''
        this.findMatches = 0
        this.findActiveOrdinal = 0
        this.pinModeActive = false
        this.repinAnnotationId = null
      }
      this.applyStatus({
        ...next,
        installed: false,
        state: 'not_installed',
        progress: null,
        diskUsage: {
          ...next.diskUsage,
          engineBytes: 0,
          profilesBytes: deleteSessionData ? 0 : next.diskUsage?.profilesBytes ?? this.status.diskUsage.profilesBytes,
          totalBytes: deleteSessionData ? 0 : next.diskUsage?.profilesBytes ?? this.status.diskUsage.profilesBytes,
        },
      })
      void this.refreshEngines()
      return this.status
    } catch (cause) {
      this.error = errorMessage(cause)
      return this.status
    } finally {
      this.engineBusy = false
    }
  }

  async clearBrowsingData(): Promise<boolean> {
    this.error = ''
    try {
      await this.api.clearBrowsingData()
      this.nodeFavicons = {}
      this.urlFavicons = {}
      this.tabPreviewCache.clear()
      this.backdrop = null
      this.overlayCaptureSeq++
      await this.refreshStatus()
      return true
    } catch (cause) {
      this.error = errorMessage(cause)
      return false
    }
  }

  // ---- Tabs & navigation ----

  async refreshTabs(): Promise<void> {
    try {
      const result = await this.api.listTabs()
      this.receiveEvent(() => {
        if (this.acceptTabRevision(result.revision)) this.applyTabs(result.tabs ?? [], result.activeTabId ?? null)
      })
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async openTab(options: OpenTabOptions = {}): Promise<BrowserTab | null> {
    try {
      const file = await this.ensureFile()
      if (!file || file.id !== this.activeFile?.id) return null
      const activate = options.activate ?? true
      const tab = await this.api.openTab({ ...options, activate, projectId: file.projectId, documentId: file.id })
      if (activate) {
        this.activeTabId = tab.id
      }
      if (this.programmaticNav && !this.programmaticNav.tabId) {
        this.programmaticNav = { ...this.programmaticNav, tabId: tab.id }
      }
      this.upsertTab({ ...tab, active: tab.active ?? activate })
      await this.syncViewportVisibility()
      if (activate && this.lastBounds && this.hasAnyReadyEngine && this.viewportMounted) {
        await this.syncBounds(this.lastBounds)
      }
      return tab
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    }
  }

  async closeTab(tabId: string): Promise<void> {
    try {
      await this.api.closeTab(tabId)
      this.tabPreviewCache.delete(tabId)
      this.tabNavState.delete(tabId)
      const index = this.tabs.findIndex(tab => tab.id === tabId)
      if (index === -1) {
        await this.syncViewportVisibility()
        return
      }
      const remaining = this.tabs.filter(tab => tab.id !== tabId)
      const nextActive =
        this.activeTabId === tabId
          ? (remaining[Math.min(index, remaining.length - 1)]?.id ?? null)
          : this.activeTabId
      this.applyTabs(remaining, nextActive)
      await this.syncViewportVisibility()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async activateTab(tabId: string): Promise<void> {
    if (!this.tabs.some(tab => tab.id === tabId)) return
    try {
      await this.api.activateTab(tabId)
      this.activeTabId = tabId
      if (this.findOpen && this.findQuery) {
        await this.runFind(this.findQuery, { forward: true, findNext: false })
      }
      await this.syncViewportVisibility()
      if (this.lastBounds && this.hasAnyReadyEngine && this.viewportMounted) {
        await this.syncBounds(this.lastBounds)
      }
      this.requestBoundsSync()
      void this.refreshAdBlockStatus(tabId)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async navigate(input: string, tabId = this.activeTab?.id): Promise<void> {
    const trimmed = input.trim()
    if (!trimmed) return
    this.programmaticNav = null
    if (!await this.ensureFile()) return
    const targetId = tabId ?? this.activeTab?.id
    if (targetId && !this.tabs.some(t => t.id === targetId && this.belongsToFile(t))) return
    if (!targetId) {
      const opened = await this.openTab({ url: trimmed, activate: true })
      if (!opened) return
      return
    }
    try {
      const updated = await this.api.navigate(targetId, trimmed)
      this.upsertTab(updated)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async goBack(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try { await this.api.goBack(tabId) } catch (cause) { this.error = errorMessage(cause) }
  }

  async goForward(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try { await this.api.goForward(tabId) } catch (cause) { this.error = errorMessage(cause) }
  }

  async reload(ignoreCache = false, tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try {
      const existing = this.tabs.find(tab => tab.id === tabId)
      if (existing?.crashed) {
        this.upsertTab({ ...existing, crashed: false, crashReason: '', loading: true })
      }
      await this.api.reload(tabId, ignoreCache)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async stopLoading(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try { await this.api.stop(tabId) } catch (cause) { this.error = errorMessage(cause) }
  }

  async setZoom(zoomFactor: number, tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    const nextZoom = clampBrowserZoom(zoomFactor)
    const tab = this.tabs.find(item => item.id === tabId)
    if (tab) this.upsertTab({ ...tab, zoomFactor: nextZoom })
    if (this.activeFile && tabId === this.activeTab?.id) {
      this.trailMutationSeq += 1
      this.activeFile = { ...this.activeFile, meta: { ...this.activeFile.meta, zoom: nextZoom } }
      this.scheduleSaveActiveFile()
    }
    try {
      await this.api.setZoom(tabId, nextZoom)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  zoomIn(tabId = this.activeTab?.id): Promise<void> {
    const current = this.tabs.find(item => item.id === tabId)?.zoomFactor ?? 1
    return this.setZoom(current + BROWSER_ZOOM_STEP, tabId)
  }

  zoomOut(tabId = this.activeTab?.id): Promise<void> {
    const current = this.tabs.find(item => item.id === tabId)?.zoomFactor ?? 1
    return this.setZoom(current - BROWSER_ZOOM_STEP, tabId)
  }

  resetZoom(tabId = this.activeTab?.id): Promise<void> {
    return this.setZoom(this.settings.defaultZoom || 1, tabId)
  }

  async setMuted(muted: boolean, tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    const tab = this.tabs.find(item => item.id === tabId)
    if (tab) this.upsertTab({ ...tab, muted })
    try {
      await this.api.setMuted(tabId, muted)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  toggleMute(tabId = this.activeTab?.id): Promise<void> {
    const tab = this.tabs.find(item => item.id === tabId)
    if (!tab) return Promise.resolve()
    return this.setMuted(!tab.muted, tabId)
  }

  async setAppearance(appearance: BrowserAppearance, tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    const tab = this.tabs.find(item => item.id === tabId)
    if (tab) this.upsertTab({ ...tab, appearance })
    if (this.activeFile && tabId === this.activeTab?.id) {
      this.trailMutationSeq += 1
      this.activeFile = { ...this.activeFile, meta: { ...this.activeFile.meta, appearance } }
      this.scheduleSaveActiveFile()
    }
    try {
      await this.api.setAppearance(tabId, appearance)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async setViewport(preset: BrowserViewportPreset, tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    const tab = this.tabs.find(item => item.id === tabId)
    if (tab) this.upsertTab({ ...tab, viewportPreset: preset })
    if (this.activeFile && tabId === this.activeTab?.id) {
      this.trailMutationSeq += 1
      this.activeFile = { ...this.activeFile, meta: { ...this.activeFile.meta, viewport: preset } }
      this.scheduleSaveActiveFile()
    }
    try {
      await this.api.setViewport(tabId, preset)
      this.requestBoundsSync()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- Find in page ----

  openFind(): void {
    this.findOpen = true
    if (this.findQuery && this.activeTab) {
      void this.runFind(this.findQuery, { forward: true, findNext: false })
    }
  }

  async closeFind(): Promise<void> {
    this.findOpen = false
    this.findMatches = 0
    this.findActiveOrdinal = 0
    const tabId = this.activeTab?.id
    if (tabId) {
      try { await this.api.stopFindInPage(tabId) } catch { /* Ignore when tab already closed. */ }
    }
  }

  async setFindQuery(query: string): Promise<void> {
    const changed = this.findQuery !== query
    this.findQuery = query
    const tabId = this.activeTab?.id
    if (!tabId) return
    if (!query) {
      this.findMatches = 0
      this.findActiveOrdinal = 0
      try { await this.api.stopFindInPage(tabId) } catch { /* Ignore. */ }
      return
    }
    if (changed) {
      this.findMatches = 0
      this.findActiveOrdinal = 0
    }
    await this.runFind(query, { forward: true, findNext: false })
  }

  findNext(): Promise<void> {
    if (!this.findQuery) return Promise.resolve()
    return this.runFind(this.findQuery, { forward: true, findNext: true })
  }

  findPrevious(): Promise<void> {
    if (!this.findQuery) return Promise.resolve()
    return this.runFind(this.findQuery, { forward: false, findNext: true })
  }

  async toggleFindMatchCase(): Promise<void> {
    this.findMatchCase = !this.findMatchCase
    if (this.findQuery) {
      await this.runFind(this.findQuery, { forward: true, findNext: false })
    }
  }

  private async runFind(query: string, options: { forward: boolean; findNext: boolean }): Promise<void> {
    const tabId = this.activeTab?.id
    if (!tabId) return
    const seqBefore = this.findEventSeq
    try {
      const result = await this.api.findInPage(tabId, query, {
        forward: options.forward,
        findNext: options.findNext,
        matchCase: this.findMatchCase,
      })
      // Avoid clobbering a fresher async OnFindResult with a non-final initial return.
      if (!result.finalUpdate && this.findEventSeq !== seqBefore) return
      this.applyFindResult(result)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- Settings ----

  async refreshSettings(): Promise<void> {
    try {
      const next = await this.api.getSettings()
      this.applySettings(next)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async updateSettings(patch: Partial<BrowserSettings>): Promise<void> {
    const previous = this.settings
    const optimistic = { ...this.settings, ...patch }
    this.applySettings(optimistic)
    try {
      const saved = await this.api.updateSettings(patch)
      this.applySettings(saved)
    } catch (cause) {
      this.applySettings(previous)
      this.error = errorMessage(cause)
    }
  }

  // ---- Surface mode & side pane ----

  setSurfaceMode(mode: BrowserSurfaceMode): void {
    this.surfaceMode = mode
    if (mode === 'hidden') this.agentProjectId = ''
    if (mode === 'side-pane') this.sidePaneOpen = true
    if (mode === 'workspace') this.sidePaneOpen = false
    void this.syncViewportVisibility()
  }

  openSidePane(): void {
    this.sidePaneOpen = true
    this.surfaceMode = 'side-pane'
    void this.syncViewportVisibility()
  }

  closeSidePane(): void {
    this.sidePaneOpen = false
    if (this.surfaceMode === 'side-pane') {
      this.surfaceMode = 'hidden'
    }
    void this.syncViewportVisibility()
  }

  toggleSidePane(): void {
    if (this.sidePaneOpen) this.closeSidePane()
    else this.openSidePane()
  }

  setSidePaneWidth(width: number): void {
    appearance.set('browser-width', clampSidePaneWidth(width))
  }

  setTrailPanelWidth(width: number): void {
    const next = clampTrailPanelWidth(width)
    this.trailPanelWidth = next
    saveTrailPanelWidth(next)
  }

  resetTrailPanelWidth(): void {
    this.setTrailPanelWidth(DEFAULT_TRAIL_PANEL_WIDTH)
  }

  setCommentsPanelWidth(width: number): void {
    appearance.set('notes-width', clampCommentsPanelWidth(width))
  }

  resetCommentsPanelWidth(): void {
    appearance.reset('notes-width')
  }

  popToWorkspaceTab(): void {
    this.sidePaneOpen = false
    this.surfaceMode = 'workspace'
    this.hostHooks.onOpenWorkspaceTab?.()
    void this.syncViewportVisibility()
  }

  openSettings(): void {
    this.hostHooks.onOpenSettings?.()
  }

  // ---- Inline docked panels & toolbar option bars (never pause CEF) ----

  toggleCommentsPanel(): void {
    const next = !this.commentsPanelOpen
    this.commentsPanelOpen = next
    if (next && this.surfaceMode === 'side-pane') {
      this.sidePaneTrailOpen = false
    }
    this.requestBoundsSync()
  }

  closeCommentsPanel(): void {
    if (!this.commentsPanelOpen) return
    this.commentsPanelOpen = false
    this.requestBoundsSync()
  }

  toggleTrailPanel(surface?: 'workspace' | 'side-pane'): void {
    const target = surface ?? (this.surfaceMode === 'side-pane' ? 'side-pane' : 'workspace')
    if (target === 'side-pane') {
      const next = !this.sidePaneTrailOpen
      this.sidePaneTrailOpen = next
      if (next) {
        this.commentsPanelOpen = false
      }
    } else {
      this.workspaceTrailOpen = !this.workspaceTrailOpen
    }
    this.requestBoundsSync()
  }

  closeTrailPanel(surface?: 'workspace' | 'side-pane'): void {
    const target = surface ?? (this.surfaceMode === 'side-pane' ? 'side-pane' : 'workspace')
    if (target === 'side-pane') {
      if (!this.sidePaneTrailOpen) return
      this.sidePaneTrailOpen = false
    } else {
      if (!this.workspaceTrailOpen) return
      this.workspaceTrailOpen = false
    }
    this.requestBoundsSync()
  }

  toggleToolbarBar(bar: NonNullable<BrowserToolbarBar>): void {
    const next: BrowserToolbarBar = this.activeToolbarBar === bar ? null : bar
    this.activeToolbarBar = next
    if (next === 'adblock') {
      void this.refreshAdBlockStatus()
    } else if (next === 'engine') {
      this.engineSwitchError = null
      void this.refreshEngines()
    } else if (next === null) {
      this.pendingDirtyConfirm = null
      this.engineSwitchError = null
    }
    this.requestBoundsSync()
  }

  closeToolbarBar(): void {
    if (this.activeToolbarBar === null) return
    this.activeToolbarBar = null
    this.pendingDirtyConfirm = null
    this.engineSwitchError = null
    this.requestBoundsSync()
  }

  // ---- Native viewport bounds & overlay suppression ----

  /**
   * Increments the active Edzet overlay counter and hides the native Chromium
   * subview while any global modal, popover, or command palette is open over it.
   * Returns an idempotent disposer that calls `popOverlay()`.
   */
  pushOverlay(): Unsubscribe {
    return untrack(() => {
      this.overlayCount = ++this.overlayDepth
      if (this.overlayDepth === 1) {
        const tab = this.activeTab
        const cached = tab && this.tabPreviewCache.get(tab.id)
        this.backdrop = tab && cached?.url === tab.url ? { tabId: tab.id, ...cached } : null
        const canCapture =
          this.hasAnyReadyEngine &&
          this.viewportMounted &&
          this.surfaceMode !== 'hidden' &&
          Boolean(tab && !tab.crashed) &&
          typeof this.api.captureViewportPreview === 'function'
        if (canCapture && tab) {
          const seq = ++this.overlayCaptureSeq
          void this.captureOverlayPreview(tab.id, tab.url, seq)
        }
        // Chromium is a native sibling above the webview. Never wait for
        // a screenshot before removing it from the dialog's hit area.
        void this.syncViewportVisibility(false)
      }
      let released = false
      return () => {
        if (released) return
        released = true
        this.popOverlay()
      }
    })
  }

  popOverlay(): void {
    untrack(() => {
      if (this.overlayDepth <= 0) return
      this.overlayCount = --this.overlayDepth
      if (this.overlayDepth === 0) {
        const seq = ++this.overlayCaptureSeq
        // A menu can unmount in the same Svelte flush that opens a dialog.
        queueMicrotask(() => {
          if (seq === this.overlayCaptureSeq && !this.overlaySuppressed) void this.syncViewportVisibility()
        })
      }
    })
  }

  private async captureOverlayPreview(tabId: string, url: string, seq: number): Promise<void> {
    let timer: ReturnType<typeof setTimeout> | null = null
    try {
      const preview = await Promise.race<string>([
        this.api.captureViewportPreview!(tabId).catch(() => ''),
        new Promise<string>(resolve => {
          timer = setTimeout(() => resolve(''), OVERLAY_PREVIEW_TIMEOUT_MS)
        }),
      ])
      const tab = this.activeTab
      if (seq === this.overlayCaptureSeq && this.overlaySuppressed && tab?.id === tabId && tab.url === url && preview) {
        this.cacheTabPreview(tabId, url, preview)
        this.backdrop = { tabId, url, image: preview }
      }
    } catch {
      // Keep the cached backdrop when capture is unavailable.
    } finally {
      if (timer !== null) {
        clearTimeout(timer)
      }
    }
  }

  /**
   * Captures a live browser tab viewport preview and saves it into the active
   * vault's assets/ directory for Canvas browser/web cards. Returns '' when
   * unavailable (e.g. engine not running or offline).
   */
  async saveTabSnapshotToVault(tabId?: string): Promise<string> {
    if (typeof this.api.saveTabSnapshotToVault !== 'function') return ''
    try {
      const resolvedId = (tabId ?? this.activeTab?.id ?? '').trim()
      return (await this.api.saveTabSnapshotToVault(resolvedId)) || ''
    } catch {
      return ''
    }
  }

  /**
   * Captures a viewport, full-page, element, or region screenshot of tabId
   * via BrowserService.SaveTabScreenshotToVault and persists it in vault assets/.
   */
  async saveTabScreenshotToVault(
    tabId?: string,
    options: BrowserScreenshotOptions = {},
  ): Promise<BrowserSavedScreenshot | null> {
    if (typeof this.api.saveTabScreenshotToVault !== 'function') return null
    try {
      const resolvedId = (tabId ?? this.activeTab?.id ?? '').trim()
      const res = await this.api.saveTabScreenshotToVault(resolvedId, options)
      return res?.assetPath ? res : null
    } catch {
      return null
    }
  }

  private cacheTabPreview(tabId: string, url: string, dataUrl: string): void {
    if (!tabId || !dataUrl) return
    if (this.tabPreviewCache.has(tabId)) {
      this.tabPreviewCache.delete(tabId)
    }
    this.tabPreviewCache.set(tabId, { url, image: dataUrl })
    while (this.tabPreviewCache.size > MAX_PREVIEW_CACHE_ENTRIES) {
      const oldest = this.tabPreviewCache.keys().next().value
      if (oldest === undefined) break
      this.tabPreviewCache.delete(oldest)
    }
  }

  requestBoundsSync(): void {
    this.boundsSyncTick += 1
  }

  /**
   * Registers an active `BrowserViewport` mount and returns an idempotent
   * detach disposer tied to its unique mount token so an outgoing viewport
   * unmounting after an incoming viewport mounts never hides the active view.
   */
  attachViewport(rect?: BrowserViewportRect): Unsubscribe {
    return untrack(() => {
      const token = ++this.viewportMountSeq
      this.viewportTokens.add(token)
      this.viewportMountCount = this.viewportTokens.size
      if (rect) {
        const normalized = normalizeViewportRect(rect)
        this.lastBounds = normalized
        if (this.hasAnyReadyEngine) {
          void this.syncBounds(normalized, { force: true })
        }
      }
      void this.syncViewportVisibility()
      return () => {
        untrack(() => {
          if (!this.viewportTokens.delete(token)) return
          this.viewportMountCount = this.viewportTokens.size
          if (this.viewportMountCount === 0) {
            void this.syncViewportVisibility(false)
          }
        })
      }
    })
  }

  async syncBounds(rect: BrowserViewportRect, options: { force?: boolean } = {}): Promise<void> {
    const normalized = normalizeViewportRect(rect)
    const force = Boolean(options.force)
    if (
      !force && !this.boundsSyncPromise &&
      this.lastSyncedTabId === this.activeTabId &&
      sameViewportRect(this.lastSyncedBounds, normalized)
    ) {
      return
    }
    this.lastBounds = normalized
    if (!this.hasAnyReadyEngine || !this.viewportMounted) return
    if (force) this.lastSyncedBounds = null
    this.pendingBounds = normalized
    if (!this.boundsSyncPromise) {
      this.boundsSyncPromise = this.drainBoundsSync()
    }
    await this.boundsSyncPromise
  }

  private async drainBoundsSync(): Promise<void> {
    try {
      while (this.pendingBounds) {
        if (!this.hasAnyReadyEngine || !this.viewportMounted) {
          this.pendingBounds = null
          return
        }
        const next = this.pendingBounds
        this.pendingBounds = null
        const tabId = this.activeTabId
        // A drag can return to the in-flight rectangle before IPC completes.
        if (tabId === this.lastSyncedTabId && sameViewportRect(this.lastSyncedBounds, next)) continue
        try {
          await this.api.syncBounds(next)
          this.lastSyncedTabId = tabId
          this.lastSyncedBounds = next
        } catch {
          // Clear synced cache so the next resize or retry re-applies cleanly.
          this.lastSyncedBounds = null
        }
      }
    } finally {
      this.boundsSyncPromise = null
      if (this.pendingBounds && this.hasAnyReadyEngine && this.viewportMounted) {
        this.boundsSyncPromise = this.drainBoundsSync()
      }
    }
  }

  private async syncViewportVisibility(force?: boolean): Promise<void> {
    const want = force !== undefined ? force : this.viewportVisible
    if (
      this.lastVisibilitySent === want &&
      this.pendingVisibility === null &&
      !this.visibilitySyncPromise
    ) {
      if (want) {
        this.backdrop = null
      }
      return
    }
    this.pendingVisibility = want
    if (!this.visibilitySyncPromise) {
      this.visibilitySyncPromise = this.drainVisibilitySync()
    }
    await this.visibilitySyncPromise
  }

  private async drainVisibilitySync(): Promise<void> {
    try {
      while (this.pendingVisibility !== null) {
        const want = this.pendingVisibility
        this.pendingVisibility = null
        if (this.lastVisibilitySent === want) {
          if (want) {
            this.backdrop = null
          }
          continue
        }
        try {
          await this.api.setViewportVisible(want)
          this.lastVisibilitySent = want
          if (want && this.pendingVisibility === null) {
            // BrowserService restores its saved bounds before showing the tab.
            // Measure again for layout changes while the overlay was open.
            this.requestBoundsSync()
            this.backdrop = null
          }
        } catch {
          // Reset cache so the next state change retries cleanly.
          this.lastVisibilitySent = null
        }
      }
    } finally {
      this.visibilitySyncPromise = null
      if (this.pendingVisibility !== null) {
        this.visibilitySyncPromise = this.drainVisibilitySync()
      }
    }
  }

  // ---- Keyboard shortcuts ----

  handleKeydown(event: KeyboardEvent, options: { focusAddressBar?: () => void } = {}): boolean {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || this.overlaySuppressed) return false
    const mod = event.metaKey || event.ctrlKey
    const key = event.key.toLowerCase()

    if (event.key === 'Escape') {
      if (this.pinModeActive) {
        event.preventDefault()
        void this.cancelPinMode()
        return true
      }
      if (this.findOpen) {
        event.preventDefault()
        void this.closeFind()
        return true
      }
      if (this.pendingDirtyConfirm) {
        event.preventDefault()
        this.cancelDirtySwitch()
        return true
      }
      if (this.activeToolbarBar !== null) {
        event.preventDefault()
        this.closeToolbarBar()
        return true
      }
      if (this.activeTab?.loading) {
        event.preventDefault()
        void this.stopLoading()
        return true
      }
      return false
    }

    if (mod && !event.altKey) {
      if (key === 'l' && options.focusAddressBar) {
        event.preventDefault()
        options.focusAddressBar()
        return true
      }
      if (key === 't' && !event.shiftKey) {
        event.preventDefault()
        void this.addNewTrailBranch()
        return true
      }
      if (key === 'w' && !event.shiftKey) {
        if (this.activeFile && this.activeTrailNode) {
          event.preventDefault()
          void this.closeTrailNode(this.activeTrailNode.id)
          return true
        }
        if (this.activeTab) {
          event.preventDefault()
          void this.closeTab(this.activeTab.id)
          return true
        }
      }
      if (key === 'r' && this.activeTab) {
        event.preventDefault()
        void this.reload(event.shiftKey)
        return true
      }
      if (key === 'f' && !event.shiftKey && this.activeTab) {
        event.preventDefault()
        this.openFind()
        return true
      }
      if ((key === '=' || key === '+') && this.activeTab) {
        event.preventDefault()
        void this.zoomIn()
        return true
      }
      if (key === '-' && this.activeTab) {
        event.preventDefault()
        void this.zoomOut()
        return true
      }
      if (key === '0' && this.activeTab) {
        event.preventDefault()
        void this.resetZoom()
        return true
      }
      if (key === '[' && this.activeTab?.canGoBack) {
        event.preventDefault()
        void this.goBack()
        return true
      }
      if (key === ']' && this.activeTab?.canGoForward) {
        event.preventDefault()
        void this.goForward()
        return true
      }
    }

    if (event.altKey && !mod) {
      if (event.key === 'ArrowLeft' && this.activeTab?.canGoBack) {
        event.preventDefault()
        void this.goBack()
        return true
      }
      if (event.key === 'ArrowRight' && this.activeTab?.canGoForward) {
        event.preventDefault()
        void this.goForward()
        return true
      }
    }

    return false
  }

  // ---- Teardown on plugin disable ----

  async teardownForPluginDisable(): Promise<void> {
    this.stop()
    this.sidePaneOpen = false
    this.surfaceMode = 'hidden'
    this.viewportTokens.clear()
    this.viewportMountCount = 0
    this.findOpen = false
    this.findQuery = ''
    this.findMatches = 0
    this.findActiveOrdinal = 0
    this.pinModeActive = false
    this.repinAnnotationId = null
    this.commentsPanelOpen = false
    this.wideTrailOpen = true
    this.narrowTrailOpen = false
    this.sidePaneTrailOpen = false
    this.collapsedTrailNodeIds = new Set()
    this.nodeFavicons = {}
    this.urlFavicons = {}
    this.activeToolbarBar = null
    this.backdrop = null
    this.tabPreviewCache.clear()
    this.tabToNode.clear()
    this.tabNavState.clear()
    this.ignoredPreexistingTabs.clear()
    this.overlayCaptureSeq += 1
    this.activeFile = null
    this.programmaticNav = null
    this.pendingEngineSwitchTabId = null
    this.pendingFocusAnnotationId = null
    this.pendingDirtyConfirm = null
    this.pendingSwitchRequest = null
    this.switchingTabId = null
    this.engineSwitchError = null
    this.diagnosticsByTab = {}
    this.error = ''
    this.verifyMessage = ''
    this.lastBounds = null
    this.lastSyncedBounds = null
    this.pendingBounds = null
    this.pendingVisibility = null
    this.lastVisibilitySent = null
    try {
      await this.api.setViewportVisible(false)
    } catch {
      // Backend may already have torn down the browser view.
    }
  }
}

export const browserStore = new BrowserStore()
