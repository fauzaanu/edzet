import { Call, Events } from '@wailsio/runtime'

export type BrowserEngineState =
  | 'not_installed'
  | 'downloading'
  | 'verifying'
  | 'extracting'
  | 'installed'
  | 'updating'
  | 'error'

export type BrowserAppearance = 'system' | 'light' | 'dark'

export type BrowserViewportPreset = 'desktop' | 'tablet' | 'mobile' | 'responsive'

export type BrowserSearchEngine = 'duckduckgo' | 'google' | 'bing' | 'kagi' | 'custom'

export type BrowserProfileKind = 'default' | 'named' | 'incognito'

export type BrowserTabController = 'human' | 'ai'

export interface BrowserEngineProgress {
  stage: string
  downloadedBytes: number
  totalBytes: number
  percent: number
  message?: string
}

export interface BrowserDiskUsage {
  engineBytes: number
  profilesBytes: number
  totalBytes: number
  profileCount?: number
}

export interface BrowserEngineStatus {
  state: BrowserEngineState
  installed: boolean
  version: string
  latestVersion?: string
  updateAvailable?: boolean
  downloadSizeBytes: number
  sha256?: string
  installPath?: string
  diskUsage: BrowserDiskUsage
  progress?: BrowserEngineProgress | null
  error?: string
  verifiedAt?: string
}

export interface BrowserVerifyResult {
  ok: boolean
  checkedFiles: number
  message: string
  error?: string
}

export interface BrowserProfile {
  id: string
  name: string
  kind: BrowserProfileKind
  sizeBytes?: number
  createdAt?: string
}

export interface BrowserTab {
  id: string
  profileId: string
  title: string
  url: string
  faviconUrl?: string
  loading: boolean
  canGoBack: boolean
  canGoForward: boolean
  zoomFactor: number
  muted: boolean
  audible: boolean
  appearance: BrowserAppearance
  viewportPreset: BrowserViewportPreset
  controller: BrowserTabController
  /** True when an AI run created or claimed this tab, allowing Hand Back after Take Control. */
  agentOwned?: boolean
  agentLabel?: string
  crashed: boolean
  crashReason?: string
}

export interface BrowserTabList {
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
  defaultProfileId: string
}

export interface BrowserViewportRect {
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
  url?: string
  profileId?: string
  activate?: boolean
}

export interface UninstallEngineOptions {
  deleteProfiles?: boolean
}

export type Unsubscribe = () => void

export interface BrowserBridge {
  getStatus(): Promise<BrowserEngineStatus>
  installEngine(): Promise<BrowserEngineStatus>
  cancelInstall(): Promise<void>
  verifyEngine(): Promise<BrowserVerifyResult>
  updateEngine(): Promise<BrowserEngineStatus>
  uninstallEngine(options?: UninstallEngineOptions): Promise<BrowserEngineStatus>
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
  takeControl(tabId: string): Promise<BrowserTab>
  handBack(tabId: string): Promise<BrowserTab>
  listProfiles(): Promise<BrowserProfile[]>
  createProfile(name: string): Promise<BrowserProfile>
  deleteProfile(profileId: string): Promise<void>
  clearProfileData(profileId: string): Promise<void>
  getSettings(): Promise<BrowserSettings>
  updateSettings(patch: Partial<BrowserSettings>): Promise<BrowserSettings>
  onStatusChange(listener: (status: BrowserEngineStatus) => void): Unsubscribe
  onProgress(listener: (progress: BrowserEngineProgress) => void): Unsubscribe
  onTabsChange(listener: (list: BrowserTabList) => void): Unsubscribe
  onTabUpdate(listener: (tab: BrowserTab) => void): Unsubscribe
  onFindResult(listener: (result: BrowserFindResult) => void): Unsubscribe
  onProfilesChange(listener: (profiles: BrowserProfile[]) => void): Unsubscribe
  onSettingsChange(listener: (settings: BrowserSettings) => void): Unsubscribe
}

export const DEFAULT_ENGINE_DOWNLOAD_BYTES = 150 * 1024 * 1024
export const MIN_BROWSER_ZOOM = 0.25
export const MAX_BROWSER_ZOOM = 5
export const BROWSER_ZOOM_STEP = 0.1

export const DEFAULT_BROWSER_STATUS: BrowserEngineStatus = {
  state: 'not_installed',
  installed: false,
  version: '',
  downloadSizeBytes: DEFAULT_ENGINE_DOWNLOAD_BYTES,
  diskUsage: { engineBytes: 0, profilesBytes: 0, totalBytes: 0, profileCount: 1 },
  progress: null,
  error: '',
}

export const DEFAULT_BROWSER_SETTINGS: BrowserSettings = {
  searchEngine: 'duckduckgo',
  customSearchUrl: '',
  defaultZoom: 1,
  defaultAppearance: 'system',
  defaultViewportPreset: 'desktop',
  aiAccessEnabled: false,
  defaultProfileId: 'default',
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

const SERVICE_PREFIX = 'edzet/internal/desktop.BrowserService.'

function callService<T>(method: string, ...args: unknown[]): Promise<T> {
  return Call.ByName(SERVICE_PREFIX + method, ...args) as Promise<T>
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
 * Dynamic Wails runtime adapter for BrowserService. Wave 2 can either keep this
 * name-bound bridge or swap in the generated `BrowserService` bindings via
 * `setBrowserBridge(...)`.
 */
export function createWailsBrowserBridge(): BrowserBridge {
  return {
    getStatus: () => callService<BrowserEngineStatus>('GetStatus'),
    installEngine: () => callService<BrowserEngineStatus>('InstallEngine'),
    cancelInstall: () => callService<void>('CancelInstall'),
    verifyEngine: () => callService<BrowserVerifyResult>('VerifyEngine'),
    updateEngine: () => callService<BrowserEngineStatus>('UpdateEngine'),
    uninstallEngine: (options = {}) =>
      callService<BrowserEngineStatus>('UninstallEngine', Boolean(options.deleteProfiles)),
    listTabs: () => callService<BrowserTabList>('ListTabs'),
    openTab: (options = {}) => callService<BrowserTab>('OpenTab', options),
    closeTab: tabId => callService<void>('CloseTab', tabId),
    activateTab: tabId => callService<void>('ActivateTab', tabId),
    navigate: (tabId, input) => callService<BrowserTab>('Navigate', tabId, input),
    goBack: tabId => callService<void>('GoBack', tabId),
    goForward: tabId => callService<void>('GoForward', tabId),
    reload: (tabId, ignoreCache = false) => callService<void>('Reload', tabId, ignoreCache),
    stop: tabId => callService<void>('Stop', tabId),
    setZoom: (tabId, zoomFactor) => callService<void>('SetZoom', tabId, clampBrowserZoom(zoomFactor)),
    setMuted: (tabId, muted) => callService<void>('SetMuted', tabId, muted),
    setAppearance: (tabId, appearance) => callService<void>('SetAppearance', tabId, appearance),
    setViewport: (tabId, preset) => callService<void>('SetViewport', tabId, preset),
    findInPage: (tabId, query, options = {}) =>
      callService<BrowserFindResult>('FindInPage', tabId, query, options),
    stopFindInPage: tabId => callService<void>('StopFindInPage', tabId),
    syncBounds: rect => callService<void>('SyncBounds', rect),
    setViewportVisible: visible => callService<void>('SetViewportVisible', visible),
    takeControl: tabId => callService<BrowserTab>('TakeControl', tabId),
    handBack: tabId => callService<BrowserTab>('HandBack', tabId),
    listProfiles: () => callService<BrowserProfile[]>('ListProfiles'),
    createProfile: name => callService<BrowserProfile>('CreateProfile', name),
    deleteProfile: profileId => callService<void>('DeleteProfile', profileId),
    clearProfileData: profileId => callService<void>('ClearProfileData', profileId),
    getSettings: () => callService<BrowserSettings>('GetSettings'),
    updateSettings: patch => callService<BrowserSettings>('UpdateSettings', patch),
    onStatusChange: listener => listenEvent<BrowserEngineStatus>('browser:status', listener),
    onProgress: listener => listenEvent<BrowserEngineProgress>('browser:progress', listener),
    onTabsChange: listener => listenEvent<BrowserTabList>('browser:tabs', listener),
    onTabUpdate: listener => listenEvent<BrowserTab>('browser:tab_updated', listener),
    onFindResult: listener => listenEvent<BrowserFindResult>('browser:find_result', listener),
    onProfilesChange: listener => listenEvent<BrowserProfile[]>('browser:profiles', listener),
    onSettingsChange: listener => listenEvent<BrowserSettings>('browser:settings', listener),
  }
}

let activeBridge: BrowserBridge = createWailsBrowserBridge()

export function getBrowserBridge(): BrowserBridge {
  return activeBridge
}

export function setBrowserBridge(bridge: BrowserBridge): void {
  activeBridge = bridge
}

export function resetBrowserBridge(): void {
  activeBridge = createWailsBrowserBridge()
}

export const browserApi: BrowserBridge = {
  getStatus: () => activeBridge.getStatus(),
  installEngine: () => activeBridge.installEngine(),
  cancelInstall: () => activeBridge.cancelInstall(),
  verifyEngine: () => activeBridge.verifyEngine(),
  updateEngine: () => activeBridge.updateEngine(),
  uninstallEngine: options => activeBridge.uninstallEngine(options),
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
  takeControl: tabId => activeBridge.takeControl(tabId),
  handBack: tabId => activeBridge.handBack(tabId),
  listProfiles: () => activeBridge.listProfiles(),
  createProfile: name => activeBridge.createProfile(name),
  deleteProfile: profileId => activeBridge.deleteProfile(profileId),
  clearProfileData: profileId => activeBridge.clearProfileData(profileId),
  getSettings: () => activeBridge.getSettings(),
  updateSettings: patch => activeBridge.updateSettings(patch),
  onStatusChange: listener => activeBridge.onStatusChange(listener),
  onProgress: listener => activeBridge.onProgress(listener),
  onTabsChange: listener => activeBridge.onTabsChange(listener),
  onTabUpdate: listener => activeBridge.onTabUpdate(listener),
  onFindResult: listener => activeBridge.onFindResult(listener),
  onProfilesChange: listener => activeBridge.onProfilesChange(listener),
  onSettingsChange: listener => activeBridge.onSettingsChange(listener),
}
