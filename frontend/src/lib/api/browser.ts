import { Events } from '../core/runtime'
import type { OverlayAnnotation } from '../../../bindings/edzet/internal/browser/annotations/models'
import type {
  Annotation as WireAnnotation,
  BrowserSettingsMeta as WireBrowserSettingsMeta,
  TrailNode as WireTrailNode,
} from '../../../bindings/edzet/internal/browser/trail/models'
import * as BrowserServiceBindings from '../../../bindings/edzet/internal/desktop/browserservice'
import type {
  BrowserAdBlockStatus as WireBrowserAdBlockStatus,
  BrowserDiagnosticEvent as WireBrowserDiagnosticEvent,
  BrowserFileDTO as WireBrowserFileDTO,
  BrowserSettings as WireBrowserSettings,
  BrowserTabDiagnostics as WireBrowserTabDiagnostics,
  DefaultBrowserStatus as WireDefaultBrowserStatus,
  SetDefaultBrowserResult as WireSetDefaultBrowserResult,
} from '../../../bindings/edzet/internal/desktop/models'
import {
  normalizeAnnotationColor,
  normalizeBrowserMeta,
  type AnchorRect,
  type AnnotationColor,
  type AnnotationStatus,
  type BrowserAnnotation,
  type BrowserAppearance,
  type BrowserSettingsMeta,
  type TrailNode,
} from '../browser/trail'

export type {
  AnchorRect,
  AnnotationColor,
  AnnotationStatus,
  BrowserAnnotation,
  BrowserAppearance,
  BrowserSettingsMeta,
  OverlayAnnotation,
  TrailNode,
}

export type BrowserEngineState = 'installed' | 'error'

export interface BrowserDiagnosticEvent {
  tabId?: string
  id: string
  kind: string
  severity: string
  summary: string
  codec?: string
  mimeType?: string
  mediaOrigin?: string
  mediaErrorCode?: number
  pipelineErrorType?: string
  unsupportedCodecs?: string[]
  failedMediaCount?: number
  playingMediaCount?: number
  occurredAt: string
}

export interface BrowserTabDiagnostics {
  tabId: string
  url: string
  issues: BrowserDiagnosticEvent[]
  hasDirtyForm: boolean
}

export type BrowserViewportPreset = 'desktop' | 'tablet' | 'mobile' | 'responsive'

export type BrowserSearchEngine = 'duckduckgo' | 'google' | 'bing' | 'kagi' | 'custom'

export interface BrowserDiskUsage {
  engineBytes: number
  profilesBytes: number
  totalBytes: number
}

export interface BrowserEngineStatus {
  state: BrowserEngineState
  installed: boolean
  version: string
  diskUsage: BrowserDiskUsage
  error?: string
}

export interface DefaultBrowserStatus {
  isDefault: boolean
  supported: boolean
  platform: string
}

export interface SetDefaultBrowserResult {
  isDefault: boolean
  openedSettings: boolean
}

export interface BrowserAdBlockStatus {
  enabled: boolean
  paused: boolean
  host?: string
  blockedCount: number
  allowlist: string[]
  ruleCount: number
}

export interface BrowserTab {
  projectId?: string
  documentId?: string
  id: string
  title: string
  url: string
  faviconUrl?: string
  active?: boolean
  parentTabId?: string
  loading: boolean
  canGoBack: boolean
  canGoForward: boolean
  zoomFactor: number
  muted: boolean
  audible: boolean
  appearance: BrowserAppearance
  viewportPreset: BrowserViewportPreset
  blockedCount?: number
  adBlockPaused?: boolean
  adBlockHost?: string
  crashed: boolean
  crashReason?: string
}

export interface BrowserTabList {
  revision?: number
  agentProjectId?: string
  agentDocumentId?: string
  agentBackground?: boolean
  tabs: BrowserTab[]
  activeTabId: string | null
}

export interface BrowserSettings {
  searchEngine: BrowserSearchEngine
  customSearchUrl?: string
  defaultZoom: number
  defaultAppearance: BrowserAppearance
  defaultViewportPreset: BrowserViewportPreset
  aiAccessEnabled: boolean
  adBlockEnabled: boolean
  adBlockAllowlist: string[]
  hideAnnotationPins: boolean
}

export type BrowserSettingsPatch = Partial<BrowserSettings>

export interface BrowserViewportRect {
  chrome?: number[][]
  x: number
  y: number
  width: number
  height: number
  dpr: number
}

export interface BrowserFindOptions {
  forward?: boolean
  findNext?: boolean
  matchCase?: boolean
}

export interface BrowserFindResult {
  tabId?: string
  query: string
  activeMatchOrdinal: number
  matches: number
  finalUpdate: boolean
}

export interface OpenTabOptions {
  projectId?: string
  documentId?: string
  url?: string
  activate?: boolean
}

export type BrowserOpenTabOptions = OpenTabOptions

export interface BrowserScreenshotClip {
  x: number
  y: number
  width: number
  height: number
}

export interface BrowserScreenshotOptions {
  selector?: string
  ref?: string
  clip?: BrowserScreenshotClip | null
  fullPage?: boolean
  padding?: number
  scrollIntoView?: boolean | null
  format?: 'png' | 'jpeg'
  quality?: number
  includeAnnotations?: boolean
  filename?: string
}

export interface BrowserSavedScreenshot {
  assetPath: string
  width: number
  height: number
  url: string
  title: string
  selector?: string
  elementLabel?: string
  targetKind: string
  capturedAt: string
}

export type BrowserOverlayEventType =
  | 'ready'
  | 'create'
  | 'update'
  | 'delete'
  | 'repin'
  | 'heal'
  | 'anchor_status'
  | 'pin_mode_changed'
  | 'context_target'
  | 'select'
  | 'clip_element'

export interface BrowserOverlayEvent {
  type: BrowserOverlayEventType | string
  id?: string
  annotation?: OverlayAnnotation | null
  body?: string
  color?: string
  selector?: string
  elementLabel?: string
  exact?: string
  prefix?: string
  suffix?: string
  rect?: AnchorRect | null
  statuses?: Record<string, AnnotationStatus | string>
  active?: boolean
  repinId?: string
  x?: number
  y?: number
}

export interface BrowserAnnotationEvent {
  tabId: string
  event: BrowserOverlayEvent
}

export interface BrowserCreateFileRequest {
  projectId?: string
  folderId?: string | null
  title?: string
  initialUrl?: string
  pageTitle?: string
  meta?: Partial<BrowserSettingsMeta> | null
}

export interface BrowserFileDTO {
  id: string
  projectId: string
  folderId: string | null
  title: string
  version: number
  updatedAt: string
  meta: BrowserSettingsMeta
  nodes: TrailNode[]
  annotations: BrowserAnnotation[]
}

export interface BrowserFileSavePayload {
  version: number
  meta: BrowserSettingsMeta
  nodes: TrailNode[]
  annotations: BrowserAnnotation[]
}

export type Unsubscribe = () => void

export interface BrowserBridge {
  getStatus(): Promise<BrowserEngineStatus>
  clearBrowsingData(): Promise<void>
  listTabs(): Promise<BrowserTabList>
  openTab(options?: OpenTabOptions): Promise<BrowserTab>
  closeTab(tabId: string): Promise<void>
  activateTab(tabId: string): Promise<void>
  navigate(tabId: string, input: string): Promise<BrowserTab>
  goBack(tabId: string): Promise<void>
  goForward(tabId: string): Promise<void>
  reload(tabId: string, ignoreCache?: boolean): Promise<void>
  stop(tabId: string): Promise<void>
  setZoom(tabId: string, zoomFactor: number): Promise<void>
  setMuted(tabId: string, muted: boolean): Promise<void>
  setAppearance(tabId: string, appearance: BrowserAppearance): Promise<void>
  setViewport(tabId: string, preset: BrowserViewportPreset): Promise<void>
  findInPage(tabId: string, query: string, options?: BrowserFindOptions): Promise<BrowserFindResult>
  stopFindInPage(tabId: string): Promise<void>
  syncBounds(rect: BrowserViewportRect): Promise<void>
  setViewportVisible(visible: boolean): Promise<void>
  captureViewportPreview?(tabId?: string): Promise<string>
  saveTabSnapshotToVault?(tabId?: string): Promise<string>
  saveTabScreenshotToVault?(tabId: string, options?: BrowserScreenshotOptions): Promise<BrowserSavedScreenshot>
  getAdBlockStatus(tabId?: string): Promise<BrowserAdBlockStatus>
  setAdBlockEnabled(enabled: boolean): Promise<BrowserAdBlockStatus>
  toggleAdBlockSite(hostOrUrl: string): Promise<BrowserAdBlockStatus>
  syncAnnotations(
    tabId: string,
    annotations: BrowserAnnotation[],
    visible: boolean,
    activeNodeId: string,
  ): Promise<void>
  startPinMode(tabId: string, repinAnnotationId?: string): Promise<void>
  cancelPinMode(tabId: string): Promise<void>
  focusAnnotation(tabId: string, annotationId: string): Promise<void>
  setPinsVisible(tabId: string, visible: boolean): Promise<void>
  ensureBrowserDocument(projectId: string, documentId: string): Promise<BrowserFileDTO>
  createBrowserFile(req: BrowserCreateFileRequest): Promise<BrowserFileDTO>
  getBrowserFile(docId: string): Promise<BrowserFileDTO>
  saveBrowserFile(docId: string, payload: BrowserFileSavePayload): Promise<BrowserFileDTO>
  extractBrowserNode(docId: string, nodeId: string, title?: string): Promise<BrowserFileDTO>
  getSettings(): Promise<BrowserSettings>
  updateSettings(patch: BrowserSettingsPatch): Promise<BrowserSettings>
  getDefaultBrowserStatus?(): Promise<DefaultBrowserStatus>
  setAsDefaultBrowser?(): Promise<SetDefaultBrowserResult>
  getTabDiagnostics(tabId?: string): Promise<BrowserTabDiagnostics>
  onStatusChange(listener: (status: BrowserEngineStatus) => void): Unsubscribe
  onTabsChange(listener: (list: BrowserTabList) => void): Unsubscribe
  onTabUpdate(listener: (tab: BrowserTab) => void): Unsubscribe
  onFindResult(listener: (result: BrowserFindResult) => void): Unsubscribe
  onSettingsChange(listener: (settings: BrowserSettings) => void): Unsubscribe
  onAnnotationEvent(listener: (payload: BrowserAnnotationEvent) => void): Unsubscribe
  onDiagnostics(listener: (event: BrowserDiagnosticEvent) => void): Unsubscribe
  onFocusWorkspace?(listener: (payload?: unknown) => void): Unsubscribe
}

export const MIN_BROWSER_ZOOM = 0.25
export const MAX_BROWSER_ZOOM = 5
export const BROWSER_ZOOM_STEP = 0.1

export const DEFAULT_BROWSER_STATUS: BrowserEngineStatus = {
  state: 'installed',
  installed: true,
  version: '',
  diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0 },
  error: '',
}

export const DEFAULT_BROWSER_SETTINGS: BrowserSettings = {
  searchEngine: 'google',
  customSearchUrl: '',
  defaultZoom: 1,
  defaultAppearance: 'system',
  defaultViewportPreset: 'responsive',
  aiAccessEnabled: true,
  adBlockEnabled: true,
  adBlockAllowlist: [],
  hideAnnotationPins: false,
}

export const DEFAULT_ADBLOCK_STATUS: BrowserAdBlockStatus = {
  enabled: true,
  paused: false,
  host: '',
  blockedCount: 0,
  allowlist: [],
  ruleCount: 0,
}

export const DEFAULT_OS_BROWSER_STATUS: DefaultBrowserStatus = {
  isDefault: false,
  supported: false,
  platform: '',
}

export function clampBrowserZoom(zoom: number): number {
  if (!Number.isFinite(zoom)) return 1
  const clamped = Math.min(MAX_BROWSER_ZOOM, Math.max(MIN_BROWSER_ZOOM, zoom))
  return Math.round(clamped * 100) / 100
}

export function formatBrowserBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return (value >= 100 || unit === 0 ? Math.round(value) : value.toFixed(1)) + ' ' + units[unit]
}

function fromWireMeta(raw?: WireBrowserSettingsMeta | Partial<BrowserSettingsMeta> | null): BrowserSettingsMeta {
  const wire = raw as (WireBrowserSettingsMeta & Partial<BrowserSettingsMeta>) | null | undefined
  return normalizeBrowserMeta({
    activeNode: wire?.activeNode ?? wire?.active_node ?? '',
    zoom: wire?.zoom,
    appearance: wire?.appearance as BrowserAppearance | undefined,
    viewport: wire?.viewport,
  })
}

function toWireMeta(meta?: Partial<BrowserSettingsMeta> | null): WireBrowserSettingsMeta {
  const normalized = normalizeBrowserMeta(meta)
  return {
    active_node: normalized.activeNode || '',
    zoom: normalized.zoom,
    appearance: normalized.appearance,
    viewport: normalized.viewport,
  }
}

function fromWireNodes(nodes?: WireTrailNode[] | null): TrailNode[] {
  return (nodes ?? []).map(node => ({
    id: node.id,
    parentId: node.parentId ?? '',
    title: node.title ?? '',
    url: node.url ?? '',
    active: Boolean(node.active),
  }))
}

function toWireNodes(nodes: readonly TrailNode[]): WireTrailNode[] {
  return nodes.map(node => ({
    id: node.id,
    parentId: node.parentId || '',
    title: node.title,
    url: node.url,
    active: Boolean(node.active),
  }))
}

function fromWireAnnotations(annotations?: WireAnnotation[] | null): BrowserAnnotation[] {
  return (annotations ?? []).map(ann => ({
    id: ann.id,
    node: ann.node,
    ...(ann.selector ? { selector: ann.selector } : {}),
    ...(ann.exact ? { exact: ann.exact } : {}),
    ...(ann.elementLabel ? { elementLabel: ann.elementLabel } : {}),
    ...(ann.prefix ? { prefix: ann.prefix } : {}),
    ...(ann.suffix ? { suffix: ann.suffix } : {}),
    ...(ann.rect ? { rect: { x: ann.rect.x, y: ann.rect.y } } : {}),
    color: normalizeAnnotationColor(ann.color),
    ...(ann.pageLevel ? { pageLevel: true } : {}),
    ...(ann.unanchored ? { unanchored: true } : {}),
    ...(ann.quote ? { quote: ann.quote } : {}),
    body: ann.body ?? '',
  }))
}

function toWireAnnotations(annotations: readonly BrowserAnnotation[]): WireAnnotation[] {
  return annotations.map(ann => ({
    id: ann.id,
    node: ann.node,
    ...(ann.selector ? { selector: ann.selector } : {}),
    ...(ann.exact ? { exact: ann.exact } : {}),
    ...(ann.elementLabel ? { elementLabel: ann.elementLabel } : {}),
    ...(ann.prefix ? { prefix: ann.prefix } : {}),
    ...(ann.suffix ? { suffix: ann.suffix } : {}),
    ...(ann.rect ? { rect: { x: ann.rect.x, y: ann.rect.y } } : {}),
    color: normalizeAnnotationColor(ann.color),
    pageLevel: Boolean(ann.pageLevel),
    unanchored: Boolean(ann.unanchored),
    ...(ann.quote ? { quote: ann.quote } : {}),
    body: ann.body ?? '',
  }))
}

export function toOverlayAnnotations(annotations: readonly BrowserAnnotation[]): OverlayAnnotation[] {
  return annotations.map(ann => ({
    id: ann.id,
    node: ann.node,
    ...(ann.selector ? { selector: ann.selector } : {}),
    ...(ann.exact ? { exact: ann.exact } : {}),
    ...(ann.elementLabel ? { elementLabel: ann.elementLabel } : {}),
    ...(ann.prefix ? { prefix: ann.prefix } : {}),
    ...(ann.suffix ? { suffix: ann.suffix } : {}),
    ...(ann.rect ? { rect: { x: ann.rect.x, y: ann.rect.y } } : {}),
    color: normalizeAnnotationColor(ann.color),
    pageLevel: Boolean(ann.pageLevel),
    unanchored: Boolean(ann.unanchored),
    ...(ann.quote ? { quote: ann.quote } : {}),
    body: ann.body ?? '',
  }))
}

function fromWireFileDTO(raw: WireBrowserFileDTO): BrowserFileDTO {
  return {
    id: raw.id,
    projectId: raw.projectId,
    folderId: raw.folderId ?? null,
    title: raw.title ?? '',
    version: raw.version,
    updatedAt: raw.updatedAt ?? '',
    meta: fromWireMeta(raw.meta),
    nodes: fromWireNodes(raw.nodes),
    annotations: fromWireAnnotations(raw.annotations),
  }
}

function fromWireSettings(raw?: WireBrowserSettings | null): BrowserSettings {
  return {
    ...DEFAULT_BROWSER_SETTINGS,
    ...(raw ? {
      searchEngine: (raw.searchEngine || DEFAULT_BROWSER_SETTINGS.searchEngine) as BrowserSearchEngine,
      customSearchUrl: raw.customSearchUrl ?? '',
      defaultZoom: raw.defaultZoom > 0 ? raw.defaultZoom : DEFAULT_BROWSER_SETTINGS.defaultZoom,
      defaultAppearance: (raw.defaultAppearance || DEFAULT_BROWSER_SETTINGS.defaultAppearance) as BrowserAppearance,
      defaultViewportPreset: (raw.defaultViewportPreset || DEFAULT_BROWSER_SETTINGS.defaultViewportPreset) as BrowserViewportPreset,
      aiAccessEnabled: Boolean(raw.aiAccessEnabled),
      adBlockEnabled: raw.adBlockEnabled ?? true,
      adBlockAllowlist: Array.isArray(raw.adBlockAllowlist) ? [...raw.adBlockAllowlist] : [],
      hideAnnotationPins: Boolean(raw.hideAnnotationPins),
    } : {}),
  }
}

function fromWireDiagnosticEvent(raw: WireBrowserDiagnosticEvent): BrowserDiagnosticEvent {
  return {
    ...(raw.tabId ? { tabId: raw.tabId } : {}),
    id: raw.id ?? '',
    kind: raw.kind ?? '',
    severity: raw.severity ?? 'warning',
    summary: raw.summary ?? '',
    ...(raw.codec ? { codec: raw.codec } : {}),
    ...(raw.mimeType ? { mimeType: raw.mimeType } : {}),
    ...(raw.mediaOrigin ? { mediaOrigin: raw.mediaOrigin } : {}),
    ...(raw.mediaErrorCode !== undefined ? { mediaErrorCode: raw.mediaErrorCode } : {}),
    ...(raw.pipelineErrorType ? { pipelineErrorType: raw.pipelineErrorType } : {}),
    ...(Array.isArray(raw.unsupportedCodecs) ? { unsupportedCodecs: [...raw.unsupportedCodecs] } : {}),
    ...(raw.failedMediaCount !== undefined ? { failedMediaCount: raw.failedMediaCount } : {}),
    ...(raw.playingMediaCount !== undefined ? { playingMediaCount: raw.playingMediaCount } : {}),
    occurredAt: raw.occurredAt ?? '',
  }
}

function fromWireTabDiagnostics(raw?: WireBrowserTabDiagnostics | null): BrowserTabDiagnostics {
  return {
    tabId: raw?.tabId ?? '',
    url: raw?.url ?? '',
    issues: Array.isArray(raw?.issues) ? raw.issues.map(fromWireDiagnosticEvent) : [],
    hasDirtyForm: Boolean(raw?.hasDirtyForm),
  }
}

function fromWireAdBlockStatus(raw?: WireBrowserAdBlockStatus | null): BrowserAdBlockStatus {
  if (!raw) return { ...DEFAULT_ADBLOCK_STATUS, allowlist: [] }
  return {
    enabled: Boolean(raw.enabled),
    paused: Boolean(raw.paused),
    host: raw.host ?? '',
    blockedCount: Math.max(0, raw.blockedCount ?? 0),
    allowlist: Array.isArray(raw.allowlist) ? [...raw.allowlist] : [],
    ruleCount: Math.max(0, raw.ruleCount ?? 0),
  }
}

function fromWireDefaultBrowserStatus(raw?: WireDefaultBrowserStatus | null): DefaultBrowserStatus {
  if (!raw) return { ...DEFAULT_OS_BROWSER_STATUS }
  return {
    isDefault: Boolean(raw.isDefault),
    supported: Boolean(raw.supported),
    platform: raw.platform ?? '',
  }
}

function fromWireSetDefaultBrowserResult(raw?: WireSetDefaultBrowserResult | null): SetDefaultBrowserResult {
  if (!raw) return { isDefault: false, openedSettings: false }
  return {
    isDefault: Boolean(raw.isDefault),
    openedSettings: Boolean(raw.openedSettings),
  }
}

function listenEvent<T>(name: string, listener: (payload: T) => void): Unsubscribe {
  try {
    return Events.On(name, event => {
      if (event && 'data' in event) listener(event.data as T)
    })
  } catch {
    return () => {}
  }
}

/**
 * Typed RPC adapter backed by the `BrowserService` bindings.
 * Tests can swap in a fake bridge via `setBrowserBridge(...)`.
 */
export function createBrowserBridge(): BrowserBridge {
  return {
    getStatus: () => BrowserServiceBindings.GetStatus() as Promise<BrowserEngineStatus>,
    clearBrowsingData: () => BrowserServiceBindings.ClearBrowsingData(),
    listTabs: () =>
      BrowserServiceBindings.ListTabs().then(list => ({
        revision: list.revision,
        tabs: (list.tabs ?? []) as BrowserTab[],
        activeTabId: list.activeTabId ?? null,
      })),
    openTab: (options = {}) => BrowserServiceBindings.OpenTab(options) as Promise<BrowserTab>,
    closeTab: tabId => BrowserServiceBindings.CloseTab(tabId),
    activateTab: tabId => BrowserServiceBindings.ActivateTab(tabId),
    navigate: (tabId, input) => BrowserServiceBindings.Navigate(tabId, input) as Promise<BrowserTab>,
    goBack: tabId => BrowserServiceBindings.GoBack(tabId),
    goForward: tabId => BrowserServiceBindings.GoForward(tabId),
    reload: (tabId, ignoreCache = false) => BrowserServiceBindings.Reload(tabId, ignoreCache),
    stop: tabId => BrowserServiceBindings.Stop(tabId),
    setZoom: (tabId, zoomFactor) => BrowserServiceBindings.SetZoom(tabId, clampBrowserZoom(zoomFactor)),
    setMuted: (tabId, muted) => BrowserServiceBindings.SetMuted(tabId, muted),
    setAppearance: (tabId, appearance) => BrowserServiceBindings.SetAppearance(tabId, appearance),
    setViewport: (tabId, preset) => BrowserServiceBindings.SetViewport(tabId, preset),
    findInPage: (tabId, query, options = {}) =>
      BrowserServiceBindings.FindInPage(tabId, query, options),
    stopFindInPage: tabId => BrowserServiceBindings.StopFindInPage(tabId),
    syncBounds: rect => BrowserServiceBindings.SyncBounds(rect),
    setViewportVisible: visible => BrowserServiceBindings.SetViewportVisible(visible),
    captureViewportPreview: (tabId = '') => BrowserServiceBindings.CaptureViewportPreview(tabId),
    saveTabSnapshotToVault: (tabId = '') => BrowserServiceBindings.SaveTabSnapshotToVault(tabId),
    saveTabScreenshotToVault: (tabId = '', options = {}) =>
      BrowserServiceBindings.SaveTabScreenshotToVault(tabId, {
        selector: options.selector,
        ref: options.ref,
        clip: options.clip ?? null,
        fullPage: options.fullPage,
        padding: options.padding,
        scrollIntoView: options.scrollIntoView ?? null,
        format: options.format,
        quality: options.quality,
        includeAnnotations: options.includeAnnotations,
        filename: options.filename,
      }),
    getAdBlockStatus: (tabId = '') =>
      BrowserServiceBindings.GetAdBlockStatus(tabId).then(fromWireAdBlockStatus),
    setAdBlockEnabled: enabled =>
      BrowserServiceBindings.SetAdBlockEnabled(enabled).then(fromWireAdBlockStatus),
    toggleAdBlockSite: hostOrUrl =>
      BrowserServiceBindings.ToggleAdBlockSite(hostOrUrl).then(fromWireAdBlockStatus),
    syncAnnotations: (tabId, annotations, visible, activeNodeId) =>
      BrowserServiceBindings.SyncAnnotations(tabId, toOverlayAnnotations(annotations), visible, activeNodeId),
    startPinMode: (tabId, repinAnnotationId = '') =>
      BrowserServiceBindings.StartPinMode(tabId, repinAnnotationId),
    cancelPinMode: tabId => BrowserServiceBindings.CancelPinMode(tabId),
    focusAnnotation: (tabId, annotationId) =>
      BrowserServiceBindings.FocusAnnotation(tabId, annotationId),
    setPinsVisible: (tabId, visible) => BrowserServiceBindings.SetPinsVisible(tabId, visible),
    ensureBrowserDocument: (project, id) => BrowserServiceBindings.EnsureBrowserDocument(project, id).then(fromWireFileDTO),
    createBrowserFile: req =>
      BrowserServiceBindings.CreateBrowserFile({
        projectId: req.projectId,
        folderId: req.folderId,
        title: req.title,
        initialUrl: req.initialUrl,
        pageTitle: req.pageTitle,
        meta: req.meta ? toWireMeta(req.meta) : null,
      }).then(fromWireFileDTO),
    getBrowserFile: docId =>
      BrowserServiceBindings.GetBrowserFile(docId).then(fromWireFileDTO),
    saveBrowserFile: (docId, payload) =>
      BrowserServiceBindings.SaveBrowserFile(docId, {
        version: payload.version,
        meta: toWireMeta(payload.meta),
        nodes: toWireNodes(payload.nodes),
        annotations: toWireAnnotations(payload.annotations),
      }).then(fromWireFileDTO),
    extractBrowserNode: (docId, nodeId, title = '') =>
      BrowserServiceBindings.ExtractBrowserNode(docId, nodeId, title).then(fromWireFileDTO),
    getSettings: () => BrowserServiceBindings.GetSettings().then(fromWireSettings),
    updateSettings: patch => BrowserServiceBindings.UpdateSettings(patch).then(fromWireSettings),
    getDefaultBrowserStatus: () =>
      BrowserServiceBindings.GetDefaultBrowserStatus().then(fromWireDefaultBrowserStatus),
    setAsDefaultBrowser: () =>
      BrowserServiceBindings.SetAsDefaultBrowser().then(fromWireSetDefaultBrowserResult),
    getTabDiagnostics: (tabId = '') =>
      BrowserServiceBindings.GetTabDiagnostics(tabId).then(fromWireTabDiagnostics),
    onStatusChange: listener => listenEvent<BrowserEngineStatus>('browser:status', listener),
    onTabsChange: listener => listenEvent<BrowserTabList>('browser:tabs', listener),
    onTabUpdate: listener => listenEvent<BrowserTab>('browser:tab_updated', listener),
    onFindResult: listener => listenEvent<BrowserFindResult>('browser:find_result', listener),
    onSettingsChange: listener =>
      listenEvent<WireBrowserSettings>('browser:settings', raw => listener(fromWireSettings(raw))),
    onAnnotationEvent: listener => listenEvent<BrowserAnnotationEvent>('browser:annotation', listener),
    onDiagnostics: listener =>
      listenEvent<WireBrowserDiagnosticEvent>('browser:diagnostics', raw => listener(fromWireDiagnosticEvent(raw))),
    onFocusWorkspace: listener => listenEvent<unknown>('browser:focus_workspace', listener),
  }
}

let activeBridge: BrowserBridge = createBrowserBridge()

export function getBrowserBridge(): BrowserBridge {
  return activeBridge
}

export function setBrowserBridge(bridge: BrowserBridge): void {
  activeBridge = bridge
}

export function resetBrowserBridge(): void {
  activeBridge = createBrowserBridge()
}

export const browserApi: BrowserBridge = {
  getStatus: () => activeBridge.getStatus(),
  clearBrowsingData: () => activeBridge.clearBrowsingData(),
  listTabs: () => activeBridge.listTabs(),
  openTab: options => activeBridge.openTab(options),
  closeTab: tabId => activeBridge.closeTab(tabId),
  activateTab: tabId => activeBridge.activateTab(tabId),
  navigate: (tabId, input) => activeBridge.navigate(tabId, input),
  goBack: tabId => activeBridge.goBack(tabId),
  goForward: tabId => activeBridge.goForward(tabId),
  reload: (tabId, ignoreCache) => activeBridge.reload(tabId, ignoreCache),
  stop: tabId => activeBridge.stop(tabId),
  setZoom: (tabId, zoomFactor) => activeBridge.setZoom(tabId, zoomFactor),
  setMuted: (tabId, muted) => activeBridge.setMuted(tabId, muted),
  setAppearance: (tabId, appearance) => activeBridge.setAppearance(tabId, appearance),
  setViewport: (tabId, preset) => activeBridge.setViewport(tabId, preset),
  findInPage: (tabId, query, options) => activeBridge.findInPage(tabId, query, options),
  stopFindInPage: tabId => activeBridge.stopFindInPage(tabId),
  syncBounds: rect => activeBridge.syncBounds(rect),
  setViewportVisible: visible => activeBridge.setViewportVisible(visible),
  captureViewportPreview: tabId => activeBridge.captureViewportPreview?.(tabId) ?? Promise.resolve(''),
  saveTabSnapshotToVault: tabId => activeBridge.saveTabSnapshotToVault?.(tabId) ?? Promise.resolve(''),
  saveTabScreenshotToVault: (tabId, options) =>
    activeBridge.saveTabScreenshotToVault
      ? activeBridge.saveTabScreenshotToVault(tabId, options)
      : Promise.reject(new Error('saveTabScreenshotToVault is unavailable')),
  getAdBlockStatus: tabId => activeBridge.getAdBlockStatus(tabId),
  setAdBlockEnabled: enabled => activeBridge.setAdBlockEnabled(enabled),
  toggleAdBlockSite: hostOrUrl => activeBridge.toggleAdBlockSite(hostOrUrl),
  syncAnnotations: (tabId, annotations, visible, activeNodeId) =>
    activeBridge.syncAnnotations(tabId, annotations, visible, activeNodeId),
  startPinMode: (tabId, repinAnnotationId) => activeBridge.startPinMode(tabId, repinAnnotationId),
  cancelPinMode: tabId => activeBridge.cancelPinMode(tabId),
  focusAnnotation: (tabId, annotationId) => activeBridge.focusAnnotation(tabId, annotationId),
  setPinsVisible: (tabId, visible) => activeBridge.setPinsVisible(tabId, visible),
  ensureBrowserDocument: (project, id) => activeBridge.ensureBrowserDocument(project, id),
  createBrowserFile: req => activeBridge.createBrowserFile(req),
  getBrowserFile: docId => activeBridge.getBrowserFile(docId),
  saveBrowserFile: (docId, payload) => activeBridge.saveBrowserFile(docId, payload),
  extractBrowserNode: (docId, nodeId, title) => activeBridge.extractBrowserNode(docId, nodeId, title),
  getSettings: () => activeBridge.getSettings(),
  updateSettings: patch => activeBridge.updateSettings(patch),
  getDefaultBrowserStatus: () =>
    activeBridge.getDefaultBrowserStatus?.() ?? Promise.resolve({ ...DEFAULT_OS_BROWSER_STATUS }),
  setAsDefaultBrowser: () =>
    activeBridge.setAsDefaultBrowser?.() ?? Promise.resolve({ isDefault: false, openedSettings: false }),
  getTabDiagnostics: tabId => activeBridge.getTabDiagnostics(tabId),
  onStatusChange: listener => activeBridge.onStatusChange(listener),
  onTabsChange: listener => activeBridge.onTabsChange(listener),
  onTabUpdate: listener => activeBridge.onTabUpdate(listener),
  onFindResult: listener => activeBridge.onFindResult(listener),
  onSettingsChange: listener => activeBridge.onSettingsChange(listener),
  onAnnotationEvent: listener => activeBridge.onAnnotationEvent(listener),
  onDiagnostics: listener => activeBridge.onDiagnostics(listener),
  onFocusWorkspace: listener => activeBridge.onFocusWorkspace?.(listener) ?? (() => {}),
}
