import { untrack } from 'svelte'
import {
  browserApi,
  BROWSER_ZOOM_STEP,
  clampBrowserZoom,
  DEFAULT_BROWSER_SETTINGS,
  DEFAULT_BROWSER_STATUS,
  type BrowserAppearance,
  type BrowserBridge,
  type BrowserEngineProgress,
  type BrowserEngineStatus,
  type BrowserFindResult,
  type BrowserProfile,
  type BrowserSettings,
  type BrowserTab,
  type BrowserViewportPreset,
  type BrowserViewportRect,
  type OpenTabOptions,
  type UninstallEngineOptions,
  type Unsubscribe,
} from '../api/browser'
import { errorMessage } from '../api/errors'

export type BrowserSurfaceMode = 'workspace' | 'side-pane' | 'hidden'

export const MIN_SIDE_PANE_WIDTH = 320
export const MAX_SIDE_PANE_WIDTH = 960
export const DEFAULT_SIDE_PANE_WIDTH = 460
const SIDE_PANE_WIDTH_KEY = 'edzet.browser.side-pane-width'

export const DEFAULT_BROWSER_PROFILES: readonly BrowserProfile[] = [
  { id: 'default', name: 'Default', kind: 'default' },
  { id: 'incognito', name: 'Incognito', kind: 'incognito' },
]

function clampSidePaneWidth(width: number): number {
  if (!Number.isFinite(width)) return DEFAULT_SIDE_PANE_WIDTH
  return Math.round(Math.min(MAX_SIDE_PANE_WIDTH, Math.max(MIN_SIDE_PANE_WIDTH, width)))
}

function loadSavedSidePaneWidth(): number {
  try {
    const raw = globalThis.localStorage?.getItem(SIDE_PANE_WIDTH_KEY)
    if (!raw) return DEFAULT_SIDE_PANE_WIDTH
    return clampSidePaneWidth(Number(raw))
  } catch {
    return DEFAULT_SIDE_PANE_WIDTH
  }
}

function saveSidePaneWidth(width: number): void {
  try {
    globalThis.localStorage?.setItem(SIDE_PANE_WIDTH_KEY, String(width))
  } catch {
    // Keep width for this session when storage is unavailable.
  }
}

function normalizeViewportRect(rect: BrowserViewportRect): BrowserViewportRect {
  return {
    x: Math.round(rect.x),
    y: Math.round(rect.y),
    width: Math.max(0, Math.round(rect.width)),
    height: Math.max(0, Math.round(rect.height)),
    dpr: rect.dpr > 0 ? rect.dpr : 1,
  }
}

function sameViewportRect(a: BrowserViewportRect | null, b: BrowserViewportRect | null): boolean {
  if (!a || !b) return false
  return a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height && a.dpr === b.dpr
}

export interface BrowserHostHooks {
  onOpenWorkspaceTab?: () => void
  onOpenSettings?: () => void
}

export class BrowserStore {
  private readonly api: BrowserBridge
  private hostHooks: BrowserHostHooks
  private listeners: Unsubscribe[] = []
  private started = false
  private lastVisibilitySent: boolean | null = null
  private lastSyncedBounds: BrowserViewportRect | null = null
  private pendingBounds: BrowserViewportRect | null = null
  private boundsSyncPromise: Promise<void> | null = null
  private viewportMountSeq = 0
  private viewportTokens = new Set<number>()
  private viewportMountCount = $state(0)

  status = $state.raw<BrowserEngineStatus>(DEFAULT_BROWSER_STATUS)
  progress = $state.raw<BrowserEngineProgress | null>(null)
  engineBusy = $state(false)
  verifyMessage = $state('')
  error = $state('')

  tabs = $state.raw<readonly BrowserTab[]>([])
  activeTabId = $state<string | null>(null)

  profiles = $state.raw<readonly BrowserProfile[]>(DEFAULT_BROWSER_PROFILES)
  settings = $state.raw<BrowserSettings>(DEFAULT_BROWSER_SETTINGS)

  surfaceMode = $state<BrowserSurfaceMode>('hidden')
  sidePaneOpen = $state(false)
  sidePaneWidth = $state(loadSavedSidePaneWidth())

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

  get installed(): boolean {
    return this.status.installed || this.status.state === 'installed'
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
      if (found) return found
    }
    return this.tabs[0] ?? null
  }

  get activeProfile(): BrowserProfile {
    const id = this.activeTab?.profileId || this.settings.defaultProfileId || 'default'
    return this.profiles.find(profile => profile.id === id) ?? this.profiles[0] ?? DEFAULT_BROWSER_PROFILES[0]
  }

  get overlaySuppressed(): boolean {
    return this.overlayCount > 0
  }

  get viewportMounted(): boolean {
    return this.viewportMountCount > 0
  }

  get viewportVisible(): boolean {
    if (!this.installed || !this.viewportMounted || this.overlaySuppressed) return false
    if (this.surfaceMode === 'hidden') return false
    if (this.activeTab?.crashed) return false
    return true
  }

  get aiDrivingActiveTab(): boolean {
    return this.activeTab?.controller === 'ai'
  }

  get canHandBackActiveTab(): boolean {
    const tab = this.activeTab
    return Boolean(tab && tab.agentOwned && tab.controller === 'human')
  }

  start(): Unsubscribe {
    if (this.started) return () => this.stop()
    this.started = true
    this.listeners = [
      this.api.onStatusChange(status => this.applyStatus(status)),
      this.api.onProgress(progress => this.applyProgress(progress)),
      this.api.onTabsChange(list => this.applyTabs(list.tabs, list.activeTabId)),
      this.api.onTabUpdate(tab => this.upsertTab(tab)),
      this.api.onFindResult(result => this.applyFindResult(result)),
      this.api.onProfilesChange(profiles => this.applyProfiles(profiles)),
      this.api.onSettingsChange(settings => {
        this.settings = { ...DEFAULT_BROWSER_SETTINGS, ...settings }
      }),
    ]
    void this.hydrate()
    return () => this.stop()
  }

  stop(): void {
    this.started = false
    for (const unsub of this.listeners.splice(0)) {
      try { unsub() } catch { /* Ignore cleanup failure. */ }
    }
  }

  async hydrate(): Promise<void> {
    await Promise.allSettled([
      this.refreshStatus(),
      this.refreshProfiles(),
      this.refreshSettings(),
      this.refreshTabs(),
    ])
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
  }

  private applyTabs(tabs: readonly BrowserTab[], activeTabId: string | null): void {
    this.tabs = [...tabs]
    if (activeTabId && tabs.some(tab => tab.id === activeTabId)) {
      this.activeTabId = activeTabId
    } else if (this.activeTabId && tabs.some(tab => tab.id === this.activeTabId)) {
      // Preserve current active tab if still present.
    } else {
      this.activeTabId = tabs[0]?.id ?? null
    }
    if (!tabs.length) {
      this.findOpen = false
      this.findQuery = ''
      this.findMatches = 0
      this.findActiveOrdinal = 0
    }
    void this.syncViewportVisibility()
  }

  private upsertTab(tab: BrowserTab): void {
    const index = this.tabs.findIndex(item => item.id === tab.id)
    if (index === -1) {
      this.tabs = [...this.tabs, tab]
      if (!this.activeTabId) this.activeTabId = tab.id
    } else {
      const next = [...this.tabs]
      next[index] = tab
      this.tabs = next
    }
    void this.syncViewportVisibility()
  }

  private applyFindResult(result: BrowserFindResult): void {
    if (result.tabId && result.tabId !== this.activeTab?.id) return
    if (result.query !== this.findQuery && this.findQuery) return
    this.findMatches = Math.max(0, result.matches)
    this.findActiveOrdinal = Math.max(0, result.activeMatchOrdinal)
  }

  private applyProfiles(profiles: readonly BrowserProfile[]): void {
    this.profiles = profiles.length ? [...profiles] : [...DEFAULT_BROWSER_PROFILES]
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
      if (!this.installed) {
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
      const deleteProfiles = Boolean(options.deleteProfiles)
      await this.syncViewportVisibility(false)
      const next = await this.api.uninstallEngine({ deleteProfiles })
      this.tabs = []
      this.activeTabId = null
      this.findOpen = false
      this.findQuery = ''
      this.findMatches = 0
      this.findActiveOrdinal = 0
      this.applyStatus({
        ...next,
        installed: false,
        state: 'not_installed',
        progress: null,
        diskUsage: {
          ...next.diskUsage,
          engineBytes: 0,
          profilesBytes: deleteProfiles ? 0 : next.diskUsage?.profilesBytes ?? this.status.diskUsage.profilesBytes,
          totalBytes: deleteProfiles ? 0 : next.diskUsage?.profilesBytes ?? this.status.diskUsage.profilesBytes,
        },
      })
      if (deleteProfiles) {
        this.profiles = [...DEFAULT_BROWSER_PROFILES]
      } else {
        await this.refreshProfiles()
      }
      return this.status
    } catch (cause) {
      this.error = errorMessage(cause)
      return this.status
    } finally {
      this.engineBusy = false
    }
  }

  // ---- Tabs & navigation ----

  async refreshTabs(): Promise<void> {
    try {
      const result = await this.api.listTabs()
      this.applyTabs(result.tabs ?? [], result.activeTabId ?? null)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async openTab(options: OpenTabOptions = {}): Promise<BrowserTab | null> {
    try {
      const profileId = options.profileId ?? this.activeTab?.profileId ?? this.settings.defaultProfileId ?? 'default'
      const tab = await this.api.openTab({ ...options, profileId, activate: options.activate ?? true })
      this.upsertTab(tab)
      if (options.activate !== false) {
        this.activeTabId = tab.id
      }
      await this.syncViewportVisibility()
      if (options.activate !== false && this.lastBounds && this.installed && this.viewportMounted) {
        await this.syncBounds(this.lastBounds, { force: true })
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
      if (this.lastBounds && this.installed && this.viewportMounted) {
        await this.syncBounds(this.lastBounds, { force: true })
      }
      this.requestBoundsSync()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async navigate(input: string, tabId = this.activeTab?.id): Promise<void> {
    const trimmed = input.trim()
    if (!trimmed) return
    let targetId = tabId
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
    try {
      await this.api.setViewport(tabId, preset)
      this.requestBoundsSync()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- AI Take Control / Hand Back ----

  async takeControl(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try {
      const updated = await this.api.takeControl(tabId)
      this.upsertTab({ ...updated, controller: 'human', agentOwned: updated.agentOwned ?? true })
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async handBack(tabId = this.activeTab?.id): Promise<void> {
    if (!tabId) return
    try {
      const updated = await this.api.handBack(tabId)
      this.upsertTab({ ...updated, controller: 'ai', agentOwned: true })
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
    this.findQuery = query
    const tabId = this.activeTab?.id
    if (!tabId) return
    if (!query) {
      this.findMatches = 0
      this.findActiveOrdinal = 0
      try { await this.api.stopFindInPage(tabId) } catch { /* Ignore. */ }
      return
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
    try {
      const result = await this.api.findInPage(tabId, query, {
        forward: options.forward,
        findNext: options.findNext,
        matchCase: this.findMatchCase,
      })
      this.applyFindResult(result)
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- Profiles & settings ----

  async refreshProfiles(): Promise<void> {
    try {
      const list = await this.api.listProfiles()
      this.applyProfiles(list ?? [])
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async createProfile(name: string): Promise<BrowserProfile | null> {
    const clean = name.trim()
    if (!clean) return null
    try {
      const created = await this.api.createProfile(clean)
      this.profiles = [...this.profiles.filter(p => p.id !== created.id), created]
      return created
    } catch (cause) {
      this.error = errorMessage(cause)
      return null
    }
  }

  async deleteProfile(profileId: string): Promise<void> {
    if (profileId === 'default' || profileId === 'incognito') return
    try {
      await this.api.deleteProfile(profileId)
      this.profiles = this.profiles.filter(profile => profile.id !== profileId)
      await this.refreshStatus()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async clearProfileData(profileId: string): Promise<void> {
    try {
      await this.api.clearProfileData(profileId)
      this.profiles = this.profiles.map(profile =>
        profile.id === profileId ? { ...profile, sizeBytes: 0 } : profile,
      )
      await this.refreshStatus()
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async refreshSettings(): Promise<void> {
    try {
      const next = await this.api.getSettings()
      this.settings = { ...DEFAULT_BROWSER_SETTINGS, ...next }
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  async updateSettings(patch: Partial<BrowserSettings>): Promise<void> {
    const optimistic = { ...this.settings, ...patch }
    this.settings = optimistic
    try {
      const saved = await this.api.updateSettings(patch)
      this.settings = { ...DEFAULT_BROWSER_SETTINGS, ...saved }
    } catch (cause) {
      this.error = errorMessage(cause)
    }
  }

  // ---- Surface mode & side pane ----

  setSurfaceMode(mode: BrowserSurfaceMode): void {
    this.surfaceMode = mode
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
    const next = clampSidePaneWidth(width)
    this.sidePaneWidth = next
    saveSidePaneWidth(next)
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

  // ---- Native viewport bounds & overlay suppression ----

  /**
   * Increments the active Edzet overlay counter and hides the native Chromium
   * subview while any modal, popover, or command palette is open over it.
   * Returns an idempotent disposer that calls `popOverlay()`.
   */
  pushOverlay(): Unsubscribe {
    return untrack(() => {
      const wasSuppressed = this.overlayCount > 0
      this.overlayCount += 1
      if (!wasSuppressed) {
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
      if (this.overlayCount <= 0) return
      this.overlayCount -= 1
      if (this.overlayCount === 0) {
        void this.syncViewportVisibility()
      }
    })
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
        if (this.installed) {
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
      !force &&
      sameViewportRect(this.lastBounds, normalized) &&
      sameViewportRect(this.lastSyncedBounds, normalized) &&
      !this.pendingBounds
    ) {
      return
    }
    this.lastBounds = normalized
    if (!this.installed || !this.viewportMounted) return
    this.pendingBounds = normalized
    if (!this.boundsSyncPromise) {
      this.boundsSyncPromise = this.drainBoundsSync()
    }
    await this.boundsSyncPromise
  }

  private async drainBoundsSync(): Promise<void> {
    try {
      while (this.pendingBounds) {
        if (!this.installed || !this.viewportMounted) {
          this.pendingBounds = null
          return
        }
        const next = this.pendingBounds
        this.pendingBounds = null
        try {
          await this.api.syncBounds(next)
          this.lastSyncedBounds = next
        } catch {
          // Clear synced cache so the next resize or retry re-applies cleanly.
          this.lastSyncedBounds = null
        }
      }
    } finally {
      this.boundsSyncPromise = null
      if (this.pendingBounds && this.installed && this.viewportMounted) {
        this.boundsSyncPromise = this.drainBoundsSync()
      }
    }
  }

  private async syncViewportVisibility(force?: boolean): Promise<void> {
    const want = force !== undefined ? force : this.viewportVisible
    if (this.lastVisibilitySent === want) return
    this.lastVisibilitySent = want
    try {
      await this.api.setViewportVisible(want)
      if (want && this.lastBounds && this.installed) {
        await this.syncBounds(this.lastBounds, { force: true })
      }
    } catch {
      // Reset cache so the next state change retries.
      this.lastVisibilitySent = null
    }
  }

  // ---- Keyboard shortcuts ----

  handleKeydown(event: KeyboardEvent, options: { focusAddressBar?: () => void } = {}): boolean {
    if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || this.overlaySuppressed) return false
    const mod = event.metaKey || event.ctrlKey
    const key = event.key.toLowerCase()

    if (event.key === 'Escape') {
      if (this.findOpen) {
        event.preventDefault()
        void this.closeFind()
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
        void this.openTab()
        return true
      }
      if (key === 'w' && !event.shiftKey && this.activeTab) {
        event.preventDefault()
        void this.closeTab(this.activeTab.id)
        return true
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
    this.error = ''
    this.verifyMessage = ''
    this.lastBounds = null
    this.lastSyncedBounds = null
    this.pendingBounds = null
    this.lastVisibilitySent = null
    try {
      await this.api.setViewportVisible(false)
    } catch {
      // Backend may already have torn down the browser view.
    }
  }
}

export const browserStore = new BrowserStore()
