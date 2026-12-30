import fs from 'fs';
import os from 'os';
import path from 'path';
import crypto from 'crypto';
import {
  BrowserWindow,
  Menu,
  Session,
  WebContents,
  WebContentsView,
  app,
  clipboard,
  session,
} from 'electron';
import { ShellBridge } from './shellBridge';
import {
  OriginPolicy,
  isLikelyOAuthUrl,
  sanitizeProfilePartition,
} from './urlPolicy';
import {
  AdBlockMatcher,
  AdBlockTelemetryBatcher,
  CompiledAdBlockSnapshot,
} from './adblock';
import {
  BrowserExtensionManager,
  buildChromeWebStoreBridgeScript,
  extractWebStoreExtensionId,
  isAllowedBrowserPartition,
  isChromeWebStoreUrl,
} from './browserExtensions';
import {
  buildAcceptLanguages,
  buildCleanBrowserUserAgent,
  buildMobileBrowserUserAgent,
  buildTabletBrowserUserAgent,
  sanitizeRequestHeadersForBrowserTab,
} from './userAgent';
import {
  Appearance,
  BrowserExtensionSummary,
  BrowserViewportPreset,
  CdpCommandError,
  FindResult,
  NavStatus,
  OpenTabParams,
  PopupRequest,
  TabEvent,
  TabStateResponse,
  TriggerBrowserExtensionResult,
  ViewportRect,
  ViewportSetting,
} from './types';

export type { BrowserViewportPreset } from './types';

export function normalizeBrowserViewportPreset(raw: unknown): BrowserViewportPreset {
  const normalized = typeof raw === 'string' ? raw.trim().toLowerCase() : '';
  if (normalized === 'tablet' || normalized === 'mobile') {
    return normalized;
  }
  return 'desktop';
}

interface ManagedTab {
  tabId: string;
  instanceToken: string;
  partition: string;
  view: WebContentsView;
  webContents: WebContents;
  url: string;
  title: string;
  faviconUrl: string;
  status: NavStatus;
  hadLoadError: boolean;
  zoom: number;
  muted: boolean;
  appearance: Appearance;
  viewport: ViewportSetting;
  bounds?: ViewportRect;
  visible: boolean;
  viewVisible: boolean;
  attachedToWindow: boolean;
  userFocusAuthorized: boolean;
  lastUserPointerDownAt: number;
  focusBounced: boolean;
  cdpInputInFlight: number;
  lastCdpInputEndedAt: number;
  pendingFocusVerify?: NodeJS.Immediate;
  deviceEmulationEnabled: boolean;
  mobileUserAgentApplied: boolean;
  defaultUserAgent?: string;
  cdpMessageListener?: (
    event: Electron.Event,
    method: string,
    params: unknown,
    sessionId: string,
  ) => void;
  cdpDetachListener?: (event: Electron.Event, reason: string) => void;
  lastFindQuery: string;
  pendingFind?: {
    requestId: number;
    resolve: (res: FindResult) => void;
    timer: NodeJS.Timeout;
  };
  cwsChannelPrefix: string;
  closed: boolean;
}

export interface BrowserTabManagerOptions {
  bridge: ShellBridge;
  getMainWindow: () => BrowserWindow | null;
  originPolicy: OriginPolicy;
  isHeadlessTest: boolean;
  extensionManager?: BrowserExtensionManager;
  /** Optional dependency injection hooks for headless unit tests. */
  createWebContentsView?: (options: Electron.WebContentsViewConstructorOptions) => WebContentsView;
  getSessionFromPartition?: (partition: string) => Session;
  now?: () => number;
}

const ADBLOCK_BATCH_FLUSH_INTERVAL_MS = 300;
const BEFORE_DOWNLOAD_TIMEOUT_MS = 4_000;
const FIND_IN_PAGE_TIMEOUT_MS = 1_500;
const CDP_SYNTHETIC_INPUT_COOLDOWN_MS = 80;

const USER_POINTER_FOCUS_EVENT_TYPES = new Set([
  'mouseDown',
  'pointerDown',
  'touchStart',
  'gestureTapDown',
  'gestureTap',
  'contextMenu',
]);

const HOST_USER_INTERACTION_EVENT_TYPES = new Set([
  'mouseDown',
  'pointerDown',
  'touchStart',
  'gestureTapDown',
  'gestureTap',
  'contextMenu',
  'keyDown',
  'rawKeyDown',
]);

export function isUserPointerFocusEventType(type: unknown): boolean {
  return typeof type === 'string' && USER_POINTER_FOCUS_EVENT_TYPES.has(type);
}

export function isHostUserInteractionEventType(type: unknown): boolean {
  return typeof type === 'string' && HOST_USER_INTERACTION_EVENT_TYPES.has(type);
}

export function isCdpSyntheticInputMethod(method: string): boolean {
  return method.startsWith('Input.');
}

export class BrowserTabManager {
  private readonly bridge: ShellBridge;
  private readonly getMainWindow: () => BrowserWindow | null;
  private readonly originPolicy: OriginPolicy;
  private readonly isHeadlessTest: boolean;
  private readonly extensionManager?: BrowserExtensionManager;
  private readonly createWebContentsView: (
    options: Electron.WebContentsViewConstructorOptions,
  ) => WebContentsView;
  private readonly getSessionFromPartition: (partition: string) => Session;
  private readonly now: () => number;
  private readonly cleanUserAgent: string;
  private readonly adBlockMatcher = new AdBlockMatcher();
  private readonly adBlockTelemetry: AdBlockTelemetryBatcher;

  private readonly tabs = new Map<string, ManagedTab>();
  private readonly tabsByWebContentsId = new Map<number, ManagedTab>();
  private readonly configuredSessions = new WeakSet<Session>();
  private readonly managedSessions = new Map<string, Session>();
  private readonly busyExtensionIds = new Set<string>();

  private profilesRoot = '';
  private detachWindowListeners: (() => void) | null = null;
  private hostWindowOverride: BrowserWindow | null = null;
  private attachedHostWindow: BrowserWindow | null = null;
  private topVisibleTabId: string | null = null;
  private restoringHostFocus = false;
  private authorizingTabFocus = false;
  private viewportPreset: BrowserViewportPreset = 'desktop';
  private lastBoundsHeight = 0;

  constructor(options: BrowserTabManagerOptions) {
    this.bridge = options.bridge;
    this.getMainWindow = options.getMainWindow;
    this.originPolicy = options.originPolicy;
    this.isHeadlessTest = options.isHeadlessTest;
    this.extensionManager = options.extensionManager;
    this.createWebContentsView =
      options.createWebContentsView ?? ((viewOpts) => new WebContentsView(viewOpts));
    this.getSessionFromPartition =
      options.getSessionFromPartition ?? ((partition) => session.fromPartition(partition));
    this.now = options.now ?? (() => Date.now());
    this.cleanUserAgent = buildCleanBrowserUserAgent(process.versions.chrome);
    this.adBlockTelemetry = new AdBlockTelemetryBatcher({
      flushIntervalMs: ADBLOCK_BATCH_FLUSH_INTERVAL_MS,
      onFlush: (counts) => this.bridge.notify('browser.adBlockBlockedBatch', { counts }),
    });
  }

  /** Registers every browser.* RPC method on the ShellBridge. */
  registerHandlers(): void {
    this.bridge.handle('browser.init', (params) => this.handleInit(params));
    this.bridge.handle('browser.shutdown', () => this.handleShutdown());
    this.bridge.handle('browser.openTab', (params) => this.handleOpenTab(params));
    this.bridge.handle('browser.closeTab', (params) => this.handleCloseTab(params));
    this.bridge.handle('browser.navigate', (params) => this.handleNavigate(params));
    this.bridge.handle('browser.reload', (params) => this.handleReload(params));
    this.bridge.handle('browser.stop', (params) => this.handleStop(params));
    this.bridge.handle('browser.goBack', (params) => this.handleGoBack(params));
    this.bridge.handle('browser.goForward', (params) => this.handleGoForward(params));
    this.bridge.handle('browser.setZoom', (params) => this.handleSetZoom(params));
    this.bridge.handle('browser.setMuted', (params) => this.handleSetMuted(params));
    this.bridge.handle('browser.setAppearance', (params) => this.handleSetAppearance(params));
    this.bridge.handle('browser.setViewport', (params) => this.handleSetViewport(params));
    this.bridge.handle('browser.setBounds', (params) => this.handleSetBounds(params));
    this.bridge.handle('browser.setVisible', (params) => this.handleSetVisible(params));
    this.bridge.handle('browser.findInPage', (params) => this.handleFindInPage(params));
    this.bridge.handle('browser.openDevTools', (params) => this.handleOpenDevTools(params));
    this.bridge.handle('browser.handleDialog', (params) => this.handleDialog(params));
    this.bridge.handle('browser.clearBrowsingData', (params) => this.handleClearBrowsingData(params));
    this.bridge.handle('browser.cdpAttach', (params) => this.handleCdpAttach(params));
    this.bridge.handle('browser.cdpDetach', (params) => this.handleCdpDetach(params));
    this.bridge.handle('browser.cdpSendCommand', (params) => this.handleCdpSendCommand(params));
    this.bridge.handle('browser.setAdBlockSnapshot', (params) => this.handleSetAdBlockSnapshot(params));
    this.bridge.handle('browser.listExtensions', () => this.handleListExtensions());
    this.bridge.handle('browser.triggerExtension', (params) => this.handleTriggerExtension(params));
    this.bridge.onNotification('browser.setAdBlockSnapshot', (params) => {
      this.handleSetAdBlockSnapshot(params);
    });
  }

  /**
   * Ensures the default Edzet Browser session (`persist:edzet-default`) is
   * initialized and attached to BrowserExtensionManager so enabled extensions
   * are loaded and have valid runtime IDs before triggering popups/options.
   */
  async ensureDefaultExtensionSession(): Promise<void> {
    if (!this.extensionManager) return;
    const partition = 'persist:edzet-default';
    const sess = this.managedSessions.get(partition) ?? this.getSessionFromPartition(partition);
    this.ensureSessionHooks(partition, sess);
    await this.extensionManager.attachSession(partition, sess);
  }

  /**
   * Asks Go's Browser Manager to open a verified `chrome-extension://` page
   * (popup or options) as a managed browser tab so both users and AI CDP tools
   * can view and interact with it.
   */
  async openExtensionTab(url: string): Promise<string> {
    const trimmed = String(url ?? '').trim();
    if (!this.originPolicy.isAllowedExtensionUrl(trimmed)) {
      throw new Error(`Extension URL is not permitted: ${trimmed}`);
    }
    if (!this.bridge.isConnected()) {
      return '';
    }
    const resp = await this.bridge.call<{ tabId?: string }>(
      'browser.openExtensionTab',
      { url: trimmed },
      10_000,
    );
    return typeof resp?.tabId === 'string' ? resp.tabId : '';
  }

  /**
   * Pushes the latest installed and in-flight extension IDs to every open
   * Chrome Web Store tab so "Add to Edzet" / "Remove from Edzet" buttons stay
   * synchronized in real time.
   */
  syncChromeWebStoreTabs(): void {
    if (!this.extensionManager) return;
    const installedIds = this.extensionManager.listExtensions().map((ext) => ext.id.toLowerCase());
    const busyIds = Array.from(this.busyExtensionIds);
    const payload = JSON.stringify({ installedIds, busyIds });
    const script = `if (typeof window.__edzetCwsSyncState === 'function') { window.__edzetCwsSyncState(${payload}); }`;

    for (const tab of this.tabs.values()) {
      if (tab.closed || tab.webContents.isDestroyed()) continue;
      const url = tab.webContents.getURL() || tab.url;
      if (!isChromeWebStoreUrl(url)) continue;
      if (typeof tab.webContents.executeJavaScript === 'function') {
        void tab.webContents.executeJavaScript(script, true).catch(() => {
          // ignore races during navigation or teardown
        });
      }
    }
  }

  private handleListExtensions(): { extensions: BrowserExtensionSummary[] } {
    return {
      extensions: this.extensionManager ? this.extensionManager.listExtensionSummaries() : [],
    };
  }

  private async handleTriggerExtension(rawParams: unknown): Promise<TriggerBrowserExtensionResult> {
    if (!this.extensionManager) {
      throw new Error('Browser extensions are not initialized');
    }
    const params = asRecord(rawParams);
    const id = String(params.id ?? params.extensionId ?? params.extension_id ?? '').trim();
    if (!id) {
      throw new Error('browser.triggerExtension requires extension id');
    }
    await this.ensureDefaultExtensionSession();
    return this.extensionManager.triggerExtension(id, {
      fromAi: true,
      openTabUrl: (url) => this.openExtensionTab(url),
    });
  }

  getViewportPreset(): BrowserViewportPreset {
    return this.viewportPreset;
  }

  setViewportPreset(preset: BrowserViewportPreset): BrowserViewportPreset {
    const normalized = normalizeBrowserViewportPreset(preset);
    this.viewportPreset = normalized;
    for (const tab of this.tabs.values()) {
      if (!tab.closed) {
        this.applyViewportPresetToTab(tab);
      }
    }
    return this.viewportPreset;
  }

  private captureDefaultUserAgent(tab: ManagedTab): string {
    if (tab.defaultUserAgent) {
      return tab.defaultUserAgent;
    }
    let current = '';
    try {
      if (typeof tab.webContents.getUserAgent === 'function') {
        current = String(tab.webContents.getUserAgent() ?? '').trim();
      }
    } catch {
      // ignore
    }
    tab.defaultUserAgent =
      current && !/electron|edzet/i.test(current) ? current : this.cleanUserAgent;
    return tab.defaultUserAgent;
  }

  private resolveTabBoundsHeight(tab: ManagedTab): number {
    if (tab.bounds) {
      const clamped = this.toClampedElectronRect(tab.bounds, this.getHostWindow());
      if (clamped.height > 0) {
        return clamped.height;
      }
      if (tab.bounds.height > 0) {
        return Math.round(tab.bounds.height);
      }
    }
    return this.lastBoundsHeight;
  }

  private applyViewportPresetToTab(tab: ManagedTab): void {
    if (tab.closed) return;
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed()) return;

    const defaultUA = this.captureDefaultUserAgent(tab);
    const preset = this.viewportPreset;

    if (preset === 'desktop') {
      try {
        if (typeof wc.disableDeviceEmulation === 'function') {
          wc.disableDeviceEmulation();
        }
      } catch {
        // ignore device emulation errors on closing or unsupported views
      }
      tab.deviceEmulationEnabled = false;
      try {
        if (typeof wc.setUserAgent === 'function') {
          wc.setUserAgent(defaultUA);
        }
      } catch {
        // ignore
      }
      tab.mobileUserAgentApplied = false;
      return;
    }

    const boundsHeight = this.resolveTabBoundsHeight(tab);
    const isMobile = preset === 'mobile';
    const width = isMobile ? 390 : 768;
    const height = isMobile ? Math.max(660, boundsHeight) : Math.max(720, boundsHeight);
    const presetUA = isMobile
      ? buildMobileBrowserUserAgent(process.versions.chrome)
      : buildTabletBrowserUserAgent(process.versions.chrome);

    try {
      if (typeof wc.setUserAgent === 'function') {
        wc.setUserAgent(presetUA);
      }
      tab.mobileUserAgentApplied = true;
    } catch {
      // ignore
    }

    try {
      if (typeof wc.enableDeviceEmulation === 'function') {
        wc.enableDeviceEmulation({
          screenPosition: 'mobile',
          screenSize: { width, height },
          viewSize: { width, height },
          viewPosition: { x: 0, y: 0 },
          deviceScaleFactor: 0,
          scale: 1,
        });
        tab.deviceEmulationEnabled = true;
      }
    } catch {
      // ignore
    }
  }

  private getHostWindow(): BrowserWindow | null {
    if (this.hostWindowOverride && !this.hostWindowOverride.isDestroyed()) {
      return this.hostWindowOverride;
    }
    return this.getMainWindow();
  }

  /**
   * Reparents all live browser WebContentsViews onto a different BrowserWindow
   * (e.g., when detaching the Browser panel to a secondary monitor window or
   * docking it back to the main window) without reloading or losing page state.
   */
  reparentToWindow(nextWin: BrowserWindow | null): void {
    const prevWin = this.attachedHostWindow ?? this.getHostWindow();
    const targetWin = nextWin && !nextWin.isDestroyed() ? nextWin : this.getMainWindow();
    this.hostWindowOverride =
      nextWin && !nextWin.isDestroyed() && nextWin !== this.getMainWindow() ? nextWin : null;

    if (prevWin === targetWin) {
      if (targetWin && !targetWin.isDestroyed()) {
        this.attachMainWindow(targetWin);
      }
      return;
    }

    this.detachMainWindow();
    this.topVisibleTabId = null;

    for (const tab of this.tabs.values()) {
      if (tab.closed) continue;
      this.revokeTabFocusAuthorization(tab);
      this.clearPendingFocusVerify(tab);
      tab.view.setVisible(false);
      tab.viewVisible = false;
      if (tab.attachedToWindow && prevWin && !prevWin.isDestroyed()) {
        try {
          prevWin.contentView.removeChildView(tab.view);
        } catch {
          // ignore if already removed during window close
        }
        tab.attachedToWindow = false;
      }
      if (targetWin && !targetWin.isDestroyed()) {
        try {
          const targetHostWasFocused = this.isHostWebContentsFocused(targetWin);
          targetWin.contentView.addChildView(tab.view);
          tab.attachedToWindow = true;
          tab.view.setBounds({ x: 0, y: 0, width: 0, height: 0 });
          if (!this.isHeadlessTest) {
            this.restoreHostFocusIfStolen(tab, targetWin, targetHostWasFocused);
          }
        } catch {
          tab.attachedToWindow = false;
        }
      }
    }

    if (targetWin && !targetWin.isDestroyed()) {
      this.attachMainWindow(targetWin);
    }
  }

  /**
   * Attaches window geometry and host focus listeners so visible WebContentsViews
   * never overflow the active host window frame or silently retain stolen focus.
   */
  attachMainWindow(win: BrowserWindow): void {
    this.detachMainWindow();
    if (!win || win.isDestroyed()) return;
    this.attachedHostWindow = win;

    const clampVisibleTabs = () => {
      if (win.isDestroyed()) return;
      for (const tab of this.tabs.values()) {
        if (tab.closed || !tab.visible || !tab.bounds) continue;
        const clamped = this.toClampedElectronRect(tab.bounds, win);
        if (clamped.width <= 0 || clamped.height <= 0) {
          this.revokeTabFocusAuthorization(tab);
          this.clearPendingFocusVerify(tab);
          const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
          tab.view.setVisible(false);
          tab.viewVisible = false;
          if (this.topVisibleTabId === tab.tabId) {
            this.topVisibleTabId = null;
          }
          this.restoreMainWindowFocusIfNeeded(win, wasFocused);
        } else {
          tab.view.setBounds(clamped);
          if (clamped.height > 0) {
            this.lastBoundsHeight = clamped.height;
          }
          if (this.viewportPreset !== 'desktop') {
            this.applyViewportPresetToTab(tab);
          }
        }
      }
    };

    const onHostWindowFocus = () => {
      if (win.isDestroyed() || this.isHeadlessTest) return;
      for (const tab of this.tabs.values()) {
        if (tab.closed || tab.webContents.isDestroyed()) continue;
        if (tab.webContents.isFocused() && !this.shouldAllowTabFocus(tab)) {
          this.bounceUnauthorizedTabFocus(tab);
          return;
        }
      }
    };

    const onHostWebContentsFocus = () => {
      if (this.restoringHostFocus || this.authorizingTabFocus) return;
      for (const tab of this.tabs.values()) {
        if (
          tab.userFocusAuthorized &&
          !tab.closed &&
          !tab.webContents.isDestroyed() &&
          tab.webContents.isFocused()
        ) {
          continue;
        }
        this.revokeTabFocusAuthorization(tab);
      }
    };

    const onHostBeforeMouseEvent = (_event: Electron.Event, mouse: Electron.MouseInputEvent) => {
      if (isHostUserInteractionEventType(mouse?.type)) {
        this.clearAllTabFocusAuthorizations();
      }
    };

    const onHostInputEvent = (_event: Electron.Event, inputEvent: Electron.InputEvent) => {
      if (isHostUserInteractionEventType(inputEvent?.type)) {
        this.clearAllTabFocusAuthorizations();
      }
    };

    const onHostBeforeInputEvent = (_event: Electron.Event, input: Electron.Input) => {
      if (isHostUserInteractionEventType(input?.type)) {
        this.clearAllTabFocusAuthorizations();
      }
    };

    const events = [
      'resize',
      'resized',
      'maximize',
      'unmaximize',
      'enter-full-screen',
      'leave-full-screen',
    ] as const;

    for (const ev of events) {
      win.on(ev as 'resize', clampVisibleTabs);
    }
    win.on('focus', onHostWindowFocus);

    const hostWc = win.webContents;
    if (hostWc && typeof hostWc.on === 'function') {
      hostWc.on('focus', onHostWebContentsFocus);
      hostWc.on('before-mouse-event', onHostBeforeMouseEvent);
      hostWc.on('input-event', onHostInputEvent);
      hostWc.on('before-input-event', onHostBeforeInputEvent);
    }

    const onClosed = () => {
      this.detachMainWindow();
    };
    win.once('closed', onClosed);

    this.detachWindowListeners = () => {
      if (!win.isDestroyed()) {
        for (const ev of events) {
          win.off(ev as 'resize', clampVisibleTabs);
        }
        win.off('focus', onHostWindowFocus);
        win.off('closed', onClosed);
        if (hostWc && !hostWc.isDestroyed?.() && typeof hostWc.off === 'function') {
          hostWc.off('focus', onHostWebContentsFocus);
          hostWc.off('before-mouse-event', onHostBeforeMouseEvent);
          hostWc.off('input-event', onHostInputEvent);
          hostWc.off('before-input-event', onHostBeforeInputEvent);
        }
      }
    };
  }

  private detachMainWindow(): void {
    this.attachedHostWindow = null;
    if (this.detachWindowListeners) {
      try {
        this.detachWindowListeners();
      } catch {
        // ignore
      }
      this.detachWindowListeners = null;
    }
  }

  /** Tears down all active WebContentsView tabs (e.g. on app quit). */
  shutdownAll(): void {
    this.detachMainWindow();
    this.adBlockTelemetry.flush(true);
    const ids = Array.from(this.tabs.keys());
    for (const tabId of ids) {
      this.destroyTab(tabId, false);
    }
    this.adBlockTelemetry.flush(true);
  }

  private async handleInit(rawParams: unknown): Promise<{
    chromiumVersion: string;
  }> {
    const params = asRecord(rawParams);
    if (typeof params.profilesRoot === 'string' && params.profilesRoot.trim()) {
      this.profilesRoot = params.profilesRoot.trim();
    }
    if (Array.isArray(params.blockedLoopbackUrls)) {
      for (const item of params.blockedLoopbackUrls) {
        if (typeof item === 'string' && item.trim()) {
          this.originPolicy.blockOriginUrl(item);
        }
      }
    }
    if (params.adBlockSnapshot && typeof params.adBlockSnapshot === 'object') {
      this.adBlockMatcher.applySnapshot(params.adBlockSnapshot as CompiledAdBlockSnapshot);
    }

    return {
      chromiumVersion: process.versions.chrome ?? '',
    };
  }

  private handleSetAdBlockSnapshot(rawParams: unknown): {
    ok: boolean;
    applied: boolean;
    version: number;
  } {
    const applied = this.adBlockMatcher.applySnapshot(
      rawParams as CompiledAdBlockSnapshot,
    );
    return {
      ok: true,
      applied,
      version: this.adBlockMatcher.getVersion(),
    };
  }

  private handleShutdown(): { ok: boolean } {
    this.shutdownAll();
    return { ok: true };
  }

  private async handleOpenTab(rawParams: unknown): Promise<TabStateResponse> {
    const params = asRecord(rawParams) as unknown as OpenTabParams;
    const tabId = String(params.tabId ?? '').trim();
    if (!tabId) {
      throw new Error('browser.openTab requires tabId');
    }

    const hostWindow = this.getHostWindow();
    if (!hostWindow || hostWindow.isDestroyed()) {
      throw new Error('Main window is not available');
    }

    // Replace any pre-existing tab with the same ID cleanly.
    if (this.tabs.has(tabId)) {
      this.destroyTab(tabId, false);
    }

    const initialUrl = typeof params.url === 'string' ? params.url.trim() : '';
    if (initialUrl && this.originPolicy.isBlockedRequest(initialUrl, true)) {
      throw new Error(`Navigation blocked by URL policy: ${initialUrl}`);
    }

    const partition = `persist:edzet-${sanitizeProfilePartition(params.profileDir)}`;
    const tabSession = this.getSessionFromPartition(partition);
    this.ensureSessionHooks(partition, tabSession);
    if (this.extensionManager && isAllowedBrowserPartition(partition)) {
      await this.extensionManager.attachSession(partition, tabSession);
    }

    const view = this.createWebContentsView({
      webPreferences: buildBrowserTabWebPreferences(partition),
    });
    const wc = view.webContents;

    const zoom = clampZoom(typeof params.zoom === 'number' && params.zoom > 0 ? params.zoom : 1);
    const appearance: Appearance = normalizeAppearance(params.appearance);
    const viewport: ViewportSetting = params.viewport ? { ...params.viewport } : {};
    const bounds = sanitizeBounds(params.bounds);
    const visible = Boolean(params.visible);
    const wantsMobileUA = this.wantsDeviceEmulation(viewport) && Boolean(viewport.mobile);

    // Apply a clean standard Chromium User-Agent before any navigation begins
    // so Electron/Edzet tokens never leak on the initial request.
    let initialDefaultUA = this.cleanUserAgent;
    try {
      if (typeof wc.getUserAgent === 'function') {
        const existingUA = String(wc.getUserAgent() ?? '').trim();
        if (existingUA && !/electron|edzet/i.test(existingUA)) {
          initialDefaultUA = existingUA;
        }
      }
    } catch {
      // ignore
    }
    wc.setUserAgent(
      wantsMobileUA
        ? buildMobileBrowserUserAgent(process.versions.chrome)
        : initialDefaultUA,
    );

    const tab: ManagedTab = {
      tabId,
      instanceToken: typeof params.instanceToken === 'string' ? params.instanceToken : '',
      partition,
      view,
      webContents: wc,
      url: initialUrl || 'about:blank',
      title: '',
      faviconUrl: '',
      status: initialUrl ? 'loading' : 'idle',
      hadLoadError: false,
      zoom,
      muted: false,
      appearance,
      viewport,
      bounds,
      visible,
      viewVisible: false,
      attachedToWindow: false,
      userFocusAuthorized: false,
      lastUserPointerDownAt: 0,
      focusBounced: false,
      cdpInputInFlight: 0,
      lastCdpInputEndedAt: 0,
      deviceEmulationEnabled: false,
      mobileUserAgentApplied: wantsMobileUA,
      defaultUserAgent: initialDefaultUA,
      lastFindQuery: '',
      cwsChannelPrefix: `__EDZET_CWS_ACTION__:${crypto.randomBytes(12).toString('hex')}:`,
      closed: false,
    };

    this.tabs.set(tabId, tab);
    this.tabsByWebContentsId.set(wc.id, tab);

    this.wireTabEvents(tab);

    // Always hide BEFORE attaching to contentView so background or no-follow
    // agent tabs never flash visibly or steal clicks/focus over the Studio UI.
    const hostWasFocused = this.isHostWebContentsFocused(hostWindow);
    view.setVisible(false);
    hostWindow.contentView.addChildView(view);
    tab.attachedToWindow = true;
    if (bounds) {
      const clampedBounds = this.toClampedElectronRect(bounds, hostWindow);
      view.setBounds(clampedBounds);
      if (clampedBounds.height > 0) {
        this.lastBoundsHeight = clampedBounds.height;
      } else if (bounds.height > 0) {
        this.lastBoundsHeight = Math.round(bounds.height);
      }
    } else {
      view.setBounds({ x: 0, y: 0, width: 0, height: 0 });
    }
    this.applyTabVisibility(tab, hostWasFocused);
    if (!tab.visible && !this.isHeadlessTest) {
      this.restoreHostFocusIfStolen(tab, hostWindow, hostWasFocused);
    }

    if (zoom !== 1) {
      wc.setZoomFactor(zoom);
    }

    if (this.viewportPreset !== 'desktop') {
      this.applyViewportPresetToTab(tab);
    }

    if (initialUrl) {
      void wc.loadURL(initialUrl).catch((err: unknown) => {
        if (tab.closed) return;
        const msg = err instanceof Error ? err.message : String(err);
        // Ignore ERR_ABORTED (-3) caused by redirects or subsequent navigation.
        if (msg.includes('ERR_ABORTED') || msg.includes('(-3)')) {
          return;
        }
        tab.hadLoadError = true;
        tab.status = 'error';
        this.emitTabEvent(tab, {
          kind: 'error',
          url: tab.url,
          status: 'error',
          error: msg,
        });
      });
    } else {
      void wc.loadURL('about:blank').catch(() => {
        // ignore initial blank load errors
      });
    }

    if (this.wantsDeviceEmulation(viewport)) {
      wc.once('dom-ready', () => {
        if (!tab.closed && this.wantsDeviceEmulation(tab.viewport)) {
          this.applyViewport(tab, tab.viewport);
        }
      });
    }

    return this.buildTabState(tab);
  }

  private handleCloseTab(rawParams: unknown): { ok: boolean } {
    const tabId = requireTabId(rawParams);
    this.destroyTab(tabId, true);
    return { ok: true };
  }

  private async handleNavigate(rawParams: unknown): Promise<{ ok: boolean }> {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const url = String(params.url ?? '').trim();
    if (!url) {
      throw new Error('browser.navigate requires url');
    }
    if (this.originPolicy.isBlockedRequest(url, true)) {
      throw new Error(`Navigation blocked by URL policy: ${url}`);
    }
    tab.hadLoadError = false;
    tab.url = url;
    tab.status = 'loading';
    void tab.webContents.loadURL(url).catch((err: unknown) => {
      if (tab.closed) return;
      const msg = err instanceof Error ? err.message : String(err);
      if (msg.includes('ERR_ABORTED') || msg.includes('(-3)')) {
        return;
      }
      tab.hadLoadError = true;
      tab.status = 'error';
      this.emitTabEvent(tab, {
        kind: 'error',
        url,
        status: 'error',
        error: msg,
      });
    });
    return { ok: true };
  }

  private handleReload(rawParams: unknown): { ok: boolean } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    tab.hadLoadError = false;
    if (params.ignoreCache) {
      tab.webContents.reloadIgnoringCache();
    } else {
      tab.webContents.reload();
    }
    return { ok: true };
  }

  private handleStop(rawParams: unknown): { ok: boolean } {
    const tab = this.requireTab(requireTabId(rawParams));
    tab.webContents.stop();
    return { ok: true };
  }

  private handleGoBack(rawParams: unknown): { ok: boolean } {
    const tab = this.requireTab(requireTabId(rawParams));
    if (canGoBack(tab.webContents)) {
      tab.webContents.navigationHistory.goBack();
    }
    return { ok: true };
  }

  private handleGoForward(rawParams: unknown): { ok: boolean } {
    const tab = this.requireTab(requireTabId(rawParams));
    if (canGoForward(tab.webContents)) {
      tab.webContents.navigationHistory.goForward();
    }
    return { ok: true };
  }

  private handleSetZoom(rawParams: unknown): { ok: boolean; zoom: number } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const zoom = clampZoom(Number(params.zoom));
    tab.zoom = zoom;
    tab.webContents.setZoomFactor(zoom);
    return { ok: true, zoom };
  }

  private handleSetMuted(rawParams: unknown): { ok: boolean; muted: boolean } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const muted = Boolean(params.muted);
    tab.muted = muted;
    tab.webContents.setAudioMuted(muted);
    return { ok: true, muted };
  }

  private async handleSetAppearance(rawParams: unknown): Promise<{ ok: boolean }> {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const appearance = normalizeAppearance(params.appearance);
    tab.appearance = appearance;

    // Go's CDPBridge applies Emulation.setEmulatedMedia on its persistent CDP
    // session. If wc.debugger is already attached locally, mirror it there too.
    if (!tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached()) {
      const value = appearance === 'dark' ? 'dark' : appearance === 'light' ? 'light' : '';
      try {
        await tab.webContents.debugger.sendCommand('Emulation.setEmulatedMedia', {
          features: [{ name: 'prefers-color-scheme', value }],
        });
      } catch {
        // Non-fatal: CDPBridge handles persistent emulation.
      }
    }
    return { ok: true };
  }

  private handleSetViewport(rawParams: unknown): { ok: boolean } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const viewport = (params.viewport && typeof params.viewport === 'object'
      ? params.viewport
      : params) as ViewportSetting;
    this.applyViewport(tab, viewport);
    return { ok: true };
  }

  private handleSetBounds(rawParams: unknown): { ok: boolean } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const rawBounds =
      params.bounds && typeof params.bounds === 'object'
        ? (params.bounds as ViewportRect)
        : (params as unknown as ViewportRect);
    const bounds = sanitizeBounds(rawBounds);
    if (!bounds) {
      throw new Error('browser.setBounds requires valid x, y, width, height');
    }
    tab.bounds = bounds;
    const hostWindow = this.getHostWindow();
    const rect = this.toClampedElectronRect(bounds, hostWindow);
    if (rect.height > 0) {
      this.lastBoundsHeight = rect.height;
    } else if (bounds.height > 0) {
      this.lastBoundsHeight = Math.round(bounds.height);
    }
    if (tab.visible) {
      if (rect.width <= 0 || rect.height <= 0) {
        this.revokeTabFocusAuthorization(tab);
        this.clearPendingFocusVerify(tab);
        const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
        tab.view.setVisible(false);
        tab.viewVisible = false;
        if (this.topVisibleTabId === tab.tabId) {
          this.topVisibleTabId = null;
        }
        tab.view.setBounds(rect);
        this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
      } else {
        this.showTabView(tab, rect, hostWindow);
      }
    } else {
      // Keep non-empty bounds applied on hidden tabs so background CDP layout
      // and screenshots have accurate viewport dimensions without showing the view.
      tab.view.setVisible(false);
      tab.viewVisible = false;
      if (rect.width > 0 && rect.height > 0) {
        tab.view.setBounds(rect);
      }
    }
    if (this.viewportPreset !== 'desktop') {
      this.applyViewportPresetToTab(tab);
    }
    return { ok: true };
  }

  private handleSetVisible(rawParams: unknown): { ok: boolean } {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const visible = Boolean(params.visible);
    tab.visible = visible;
    this.applyTabVisibility(tab);
    return { ok: true };
  }

  private hideOtherTabs(exceptTabId: string): void {
    for (const other of this.tabs.values()) {
      if (other.tabId === exceptTabId || other.closed) continue;
      this.revokeTabFocusAuthorization(other);
      this.clearPendingFocusVerify(other);
      if (other.visible) {
        other.visible = false;
      }
      other.view.setVisible(false);
      other.viewVisible = false;
      if (this.topVisibleTabId === other.tabId) {
        this.topVisibleTabId = null;
      }
    }
  }

  private isHostWebContentsFocused(hostWindow: BrowserWindow | null): boolean {
    if (!hostWindow || hostWindow.isDestroyed() || !hostWindow.isFocused()) {
      return false;
    }
    try {
      return Boolean(hostWindow.webContents && !hostWindow.webContents.isDestroyed?.() && hostWindow.webContents.isFocused?.());
    } catch {
      return false;
    }
  }

  private shouldAllowTabFocus(tab: ManagedTab): boolean {
    return !tab.closed && tab.visible && tab.userFocusAuthorized;
  }

  private isCdpInputActive(tab: ManagedTab): boolean {
    if (tab.cdpInputInFlight > 0) {
      return true;
    }
    if (tab.lastCdpInputEndedAt > 0) {
      const elapsed = this.now() - tab.lastCdpInputEndedAt;
      if (elapsed >= 0 && elapsed <= CDP_SYNTHETIC_INPUT_COOLDOWN_MS) {
        return true;
      }
    }
    return false;
  }

  private revokeTabFocusAuthorization(tab: ManagedTab): void {
    tab.userFocusAuthorized = false;
    tab.lastUserPointerDownAt = 0;
    tab.focusBounced = false;
  }

  private clearAllTabFocusAuthorizations(): void {
    for (const tab of this.tabs.values()) {
      this.revokeTabFocusAuthorization(tab);
    }
  }

  private clearPendingFocusVerify(tab: ManagedTab): void {
    if (tab.pendingFocusVerify) {
      clearImmediate(tab.pendingFocusVerify);
      tab.pendingFocusVerify = undefined;
    }
  }

  private authorizeTabFocus(tab: ManagedTab): void {
    for (const other of this.tabs.values()) {
      if (other !== tab) {
        this.revokeTabFocusAuthorization(other);
      }
    }
    this.clearPendingFocusVerify(tab);
    const wasBounced = tab.focusBounced;
    tab.focusBounced = false;
    tab.userFocusAuthorized = true;
    tab.lastUserPointerDownAt = this.now();

    // On macOS, AppKit can emit `focus` (becomeFirstResponder) just before
    // `before-mouse-event` (`mouseDown`) on the first click inside a WebContentsView.
    // If our focus guard just bounced focus back to hostWindow, restore focus to
    // the clicked browser tab immediately so click + typing work on the first click.
    if (
      !this.isHeadlessTest &&
      !tab.closed &&
      !tab.webContents.isDestroyed() &&
      (wasBounced || !tab.webContents.isFocused())
    ) {
      const hostWindow = this.getHostWindow();
      if (hostWindow && !hostWindow.isDestroyed() && hostWindow.isFocused()) {
        this.authorizingTabFocus = true;
        try {
          tab.webContents.focus();
        } catch {
          // ignore
        } finally {
          this.authorizingTabFocus = false;
        }
      }
    }
  }

  private bounceUnauthorizedTabFocus(tab: ManagedTab): void {
    if (tab.closed || this.isHeadlessTest) return;
    tab.focusBounced = true;
    const hostWindow = this.getHostWindow();
    this.restoreMainWindowFocusIfNeeded(hostWindow, true);

    // Re-check once on the next turn in case macOS AppKit ignored a re-entrant
    // makeFirstResponder: call while finishing the child view's becomeFirstResponder.
    if (!tab.pendingFocusVerify) {
      tab.pendingFocusVerify = setImmediate(() => {
        tab.pendingFocusVerify = undefined;
        if (tab.closed || this.isHeadlessTest || this.shouldAllowTabFocus(tab)) {
          return;
        }
        if (!tab.webContents.isDestroyed() && tab.webContents.isFocused()) {
          this.restoreMainWindowFocusIfNeeded(this.getHostWindow(), true);
        }
      });
    }
  }

  private restoreHostFocusIfStolen(
    tab: ManagedTab,
    hostWindow: BrowserWindow | null,
    hostWasFocused: boolean,
  ): void {
    if (tab.closed || this.isHeadlessTest || this.shouldAllowTabFocus(tab)) {
      return;
    }
    if (!hostWindow || hostWindow.isDestroyed() || !hostWindow.isFocused()) {
      return;
    }
    const tabStoleFocus = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
    const hostLostFocus = hostWasFocused && !this.isHostWebContentsFocused(hostWindow);
    if (tabStoleFocus || hostLostFocus) {
      this.bounceUnauthorizedTabFocus(tab);
    }
  }

  private restoreMainWindowFocusIfNeeded(mainWindow: BrowserWindow | null, tabWasFocused: boolean): void {
    if (
      !tabWasFocused ||
      this.isHeadlessTest ||
      !mainWindow ||
      mainWindow.isDestroyed() ||
      !mainWindow.isFocused()
    ) {
      return;
    }
    if (this.restoringHostFocus) {
      return;
    }
    this.restoringHostFocus = true;
    try {
      mainWindow.webContents.focus();
    } catch {
      // ignore focus restoration failures
    } finally {
      this.restoringHostFocus = false;
    }
  }

  private showTabView(
    tab: ManagedTab,
    rect: Electron.Rectangle,
    hostWindow: BrowserWindow | null,
    hostWasFocusedOverride?: boolean,
  ): void {
    const hostWasFocused = hostWasFocusedOverride ?? this.isHostWebContentsFocused(hostWindow);
    // Never leave multiple WebContentsViews visible at once.
    this.hideOtherTabs(tab.tabId);

    const needsPromote = !tab.attachedToWindow || this.topVisibleTabId !== tab.tabId;
    if (needsPromote && hostWindow && !hostWindow.isDestroyed()) {
      // Re-adding an already attached view brings it to the top of contentView z-order.
      hostWindow.contentView.addChildView(tab.view);
      tab.attachedToWindow = true;
    }
    tab.view.setBounds(rect);
    if (!tab.viewVisible || needsPromote) {
      tab.view.setVisible(true);
      tab.viewVisible = true;
      this.topVisibleTabId = tab.tabId;
    }
    this.restoreHostFocusIfStolen(tab, hostWindow, hostWasFocused);
  }

  private applyTabVisibility(tab: ManagedTab, hostWasFocusedOverride?: boolean): void {
    const hostWindow = this.getHostWindow();
    if (!tab.visible) {
      this.revokeTabFocusAuthorization(tab);
      this.clearPendingFocusVerify(tab);
      const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
      tab.view.setVisible(false);
      tab.viewVisible = false;
      if (this.topVisibleTabId === tab.tabId) {
        this.topVisibleTabId = null;
      }
      this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
      return;
    }

    const rect = tab.bounds ? this.toClampedElectronRect(tab.bounds, hostWindow) : null;
    if (!rect || rect.width <= 0 || rect.height <= 0) {
      // Keep native view hidden until non-empty bounds are received so a zero-sized
      // or unpositioned WebContentsView never flashes over the UI.
      this.hideOtherTabs(tab.tabId);
      tab.view.setVisible(false);
      tab.viewVisible = false;
      if (this.topVisibleTabId === tab.tabId) {
        this.topVisibleTabId = null;
      }
      return;
    }

    this.showTabView(tab, rect, hostWindow, hostWasFocusedOverride);
  }

  private toClampedElectronRect(bounds: ViewportRect, mainWindow: BrowserWindow | null): Electron.Rectangle {
    const base = toElectronRect(bounds);
    if (!mainWindow || mainWindow.isDestroyed()) {
      return base;
    }
    try {
      const [contentWidth, contentHeight] = mainWindow.getContentSize();
      return clampBoundsToContentSize(base, contentWidth, contentHeight);
    } catch {
      return base;
    }
  }

  private handleFindInPage(rawParams: unknown): Promise<FindResult> {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const query = typeof params.query === 'string' ? params.query : '';
    const forward = params.forward === undefined ? true : Boolean(params.forward);
    const matchCase = Boolean(params.matchCase);

    if (!query) {
      this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });
      tab.lastFindQuery = '';
      tab.webContents.stopFindInPage('clearSelection');
      return Promise.resolve({ count: 0, activeMatch: 0, final: true });
    }

    const findNext =
      params.findNext !== undefined ? Boolean(params.findNext) : tab.lastFindQuery === query;
    tab.lastFindQuery = query;

    this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });

    return new Promise<FindResult>((resolve) => {
      const requestId = tab.webContents.findInPage(query, {
        forward,
        findNext,
        matchCase,
      });

      const timer = setTimeout(() => {
        if (tab.pendingFind?.requestId === requestId) {
          tab.pendingFind = undefined;
          resolve({ count: 0, activeMatch: 0, final: true });
        }
      }, FIND_IN_PAGE_TIMEOUT_MS);

      tab.pendingFind = { requestId, resolve, timer };
    });
  }

  private handleOpenDevTools(rawParams: unknown): { ok: boolean } {
    const tab = this.requireTab(requireTabId(rawParams));
    if (!this.isHeadlessTest) {
      tab.webContents.openDevTools({ mode: 'detach' });
    }
    return { ok: true };
  }

  private async handleDialog(rawParams: unknown): Promise<{ ok: boolean }> {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const accept = Boolean(params.accept);
    const promptText = typeof params.promptText === 'string' ? params.promptText : undefined;

    const dbg = tab.webContents.debugger;
    const wasAttached = dbg.isAttached();
    try {
      if (!wasAttached) {
        dbg.attach('1.3');
      }
      await dbg.sendCommand('Page.handleJavaScriptDialog', {
        accept,
        ...(promptText !== undefined ? { promptText } : {}),
      });
    } catch {
      // No open JavaScript dialog or handled concurrently via external CDP.
    } finally {
      if (!wasAttached && !tab.webContents.isDestroyed() && dbg.isAttached()) {
        try {
          dbg.detach();
        } catch {
          // ignore
        }
      }
    }
    return { ok: true };
  }

  private async handleClearBrowsingData(rawParams: unknown): Promise<{ ok: boolean }> {
    const params = asRecord(rawParams);
    const profileDir = typeof params.profileDir === 'string' ? params.profileDir.trim() : '';

    const targets: Session[] = [];
    if (profileDir) {
      const partition = `persist:edzet-${sanitizeProfilePartition(profileDir)}`;
      targets.push(session.fromPartition(partition));
    } else if (this.managedSessions.size > 0) {
      targets.push(...this.managedSessions.values());
    } else {
      targets.push(session.fromPartition('persist:edzet-default'));
    }

    await Promise.all(
      targets.map(async (sess) => {
        await sess.clearStorageData();
        await sess.clearCache();
      }),
    );
    return { ok: true };
  }

  private handleCdpAttach(rawParams: unknown): { ok: boolean; tabId: string } {
    const tab = this.requireTab(requireTabId(rawParams));
    this.attachTabDebugger(tab);
    return { ok: true, tabId: tab.tabId };
  }

  private handleCdpDetach(rawParams: unknown): { ok: boolean } {
    const tabId = requireTabId(rawParams);
    const tab = this.tabs.get(tabId);
    if (tab) {
      this.detachTabDebugger(tab);
    }
    return { ok: true };
  }

  private async handleCdpSendCommand(rawParams: unknown): Promise<unknown> {
    const params = asRecord(rawParams);
    const tab = this.requireTab(requireTabId(params));
    const method = String(params.method ?? '').trim();
    if (!method) {
      throw new Error('browser.cdpSendCommand requires method');
    }

    this.attachTabDebugger(tab);

    const cmdParams =
      params.params && typeof params.params === 'object' && !Array.isArray(params.params)
        ? params.params
        : undefined;
    const sessionId =
      typeof params.sessionId === 'string' && params.sessionId.trim()
        ? params.sessionId.trim()
        : undefined;

    const isSyntheticInput = isCdpSyntheticInputMethod(method);
    if (isSyntheticInput) {
      tab.cdpInputInFlight += 1;
    }
    try {
      const dbg = tab.webContents.debugger;
      const result = sessionId
        ? await dbg.sendCommand(method, cmdParams, sessionId)
        : await dbg.sendCommand(method, cmdParams);
      return result === undefined ? {} : result;
    } catch (err) {
      return { cdpError: normalizeCdpCommandError(err) };
    } finally {
      if (isSyntheticInput) {
        tab.cdpInputInFlight = Math.max(0, tab.cdpInputInFlight - 1);
        tab.lastCdpInputEndedAt = this.now();
      }
      if (
        !tab.closed &&
        !this.isHeadlessTest &&
        !this.shouldAllowTabFocus(tab) &&
        !tab.webContents.isDestroyed() &&
        tab.webContents.isFocused()
      ) {
        this.bounceUnauthorizedTabFocus(tab);
      }
    }
  }

  private attachTabDebugger(tab: ManagedTab): void {
    const mainWin = this.getMainWindow();
    if (mainWin && !mainWin.isDestroyed() && tab.webContents.id === mainWin.webContents.id) {
      throw new Error('Refusing to attach CDP debugger to mainWindow');
    }
    const hostWin = this.hostWindowOverride;
    if (hostWin && !hostWin.isDestroyed() && tab.webContents.id === hostWin.webContents.id) {
      throw new Error('Refusing to attach CDP debugger to detached Edzet window');
    }
    if (tab.closed || tab.webContents.isDestroyed()) {
      throw new Error(`Browser tab is closed: ${tab.tabId}`);
    }

    const dbg = tab.webContents.debugger;
    if (!dbg.isAttached()) {
      dbg.attach('1.3');
    }

    if (!tab.cdpMessageListener) {
      const onMessage = (
        _ev: Electron.Event,
        method: string,
        params: unknown,
        sessionId: string,
      ) => {
        if (tab.closed) return;
        this.bridge.notify('browser.cdpEvent', {
          tabId: tab.tabId,
          method,
          ...(params !== undefined ? { params } : {}),
          ...(sessionId ? { sessionId } : {}),
        });
      };
      tab.cdpMessageListener = onMessage;
      dbg.on('message', onMessage);
    }

    if (!tab.cdpDetachListener) {
      const onDetach = (_ev: Electron.Event, reason: string) => {
        this.removeTabDebuggerListeners(tab);
        if (tab.closed) return;
        this.bridge.notify('browser.cdpDetached', {
          tabId: tab.tabId,
          reason: String(reason ?? ''),
        });
      };
      tab.cdpDetachListener = onDetach;
      dbg.on('detach', onDetach);
    }
  }

  private removeTabDebuggerListeners(tab: ManagedTab): void {
    const wc = tab.webContents;
    const messageListener = tab.cdpMessageListener;
    const detachListener = tab.cdpDetachListener;
    tab.cdpMessageListener = undefined;
    tab.cdpDetachListener = undefined;
    if (wc.isDestroyed()) {
      return;
    }
    const dbg = wc.debugger;
    if (messageListener) {
      try {
        dbg.off('message', messageListener);
      } catch {
        // ignore listener cleanup errors during teardown
      }
    }
    if (detachListener) {
      try {
        dbg.off('detach', detachListener);
      } catch {
        // ignore listener cleanup errors during teardown
      }
    }
  }

  private detachTabDebugger(tab: ManagedTab): void {
    this.removeTabDebuggerListeners(tab);
    if (!tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached()) {
      try {
        tab.webContents.debugger.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
  }

  private wireTabEvents(tab: ManagedTab): void {
    const wc = tab.webContents;

    wc.on('did-start-loading', () => {
      if (tab.closed) return;
      tab.hadLoadError = false;
      tab.status = 'loading';
      this.emitTabEvent(tab, {
        kind: 'status',
        status: 'loading',
        url: wc.getURL() || tab.url,
      });
    });

    wc.on('did-stop-loading', () => {
      if (tab.closed) return;
      tab.url = wc.getURL() || tab.url;
      tab.status = tab.hadLoadError ? 'error' : 'loaded';
      this.emitTabEvent(tab, {
        kind: 'status',
        status: tab.status,
        url: tab.url,
      });
    });

    wc.on('did-navigate', (_event, url) => {
      if (tab.closed) return;
      tab.url = url;
      this.adBlockTelemetry.resetTab(tab.tabId);
      this.emitTabEvent(tab, {
        kind: 'navigated',
        url,
      });
    });

    wc.on('did-navigate-in-page', (_event, url, isMainFrame) => {
      if (tab.closed || !isMainFrame) return;
      tab.url = url;
      this.adBlockTelemetry.resetTab(tab.tabId);
      this.emitTabEvent(tab, {
        kind: 'navigated',
        url,
      });
      this.maybeInjectChromeWebStoreBridge(tab, url);
    });

    wc.on('page-title-updated', (_event, title) => {
      if (tab.closed) return;
      tab.title = title;
      this.emitTabEvent(tab, {
        kind: 'title',
        title,
      });
    });

    wc.on('page-favicon-updated', (_event, favicons) => {
      if (tab.closed || !favicons || favicons.length === 0) return;
      tab.faviconUrl = favicons[0] ?? '';
      if (tab.faviconUrl) {
        this.emitTabEvent(tab, {
          kind: 'favicon',
          faviconUrl: tab.faviconUrl,
        });
      }
    });

    wc.on('did-fail-load', (_event, errorCode, errorDescription, validatedURL, isMainFrame) => {
      if (tab.closed || !isMainFrame || errorCode === -3) {
        return;
      }
      tab.hadLoadError = true;
      tab.status = 'error';
      if (validatedURL) {
        tab.url = validatedURL;
      }
      this.emitTabEvent(tab, {
        kind: 'error',
        url: validatedURL || tab.url,
        status: 'error',
        error: `${errorDescription} (${errorCode})`,
      });
    });

    wc.on('found-in-page', (_event, result) => {
      if (tab.closed) return;
      const find: FindResult = {
        count: result.matches,
        activeMatch: result.activeMatchOrdinal,
        final: result.finalUpdate,
      };
      this.emitTabEvent(tab, {
        kind: 'find',
        find,
      });
      if (tab.pendingFind && tab.pendingFind.requestId === result.requestId && result.finalUpdate) {
        const pending = tab.pendingFind;
        tab.pendingFind = undefined;
        clearTimeout(pending.timer);
        pending.resolve(find);
      }
    });

    wc.on('will-navigate', (event, url) => {
      if (this.originPolicy.isBlockedRequest(url, true)) {
        event.preventDefault();
        this.emitTabEvent(tab, {
          kind: 'error',
          url,
          status: 'error',
          error: `Navigation blocked by URL policy: ${url}`,
        });
      }
    });

    wc.on('will-redirect', (event, url, _isInPlace, isMainFrame) => {
      if (this.originPolicy.isBlockedRequest(url, isMainFrame)) {
        event.preventDefault();
      }
    });

    wc.setWindowOpenHandler((details) => {
      if (!tab.closed && details.url && !this.originPolicy.isBlockedRequest(details.url, true)) {
        const popup: PopupRequest = {
          parentTabId: tab.tabId,
          engine: 'chromium',
          instanceToken: tab.instanceToken || undefined,
          url: details.url,
          background: details.disposition === 'background-tab',
          isOAuth: isLikelyOAuthUrl(details.url),
          preserveOpener: false,
        };
        this.bridge.notify('browser.popupRequested', popup);
      }
      return { action: 'deny' };
    });

    wc.on('context-menu', (_event, params) => {
      if (tab.closed || this.isHeadlessTest) return;
      const hostWindow = this.getHostWindow();
      if (!hostWindow || hostWindow.isDestroyed()) return;

      const template: Electron.MenuItemConstructorOptions[] = [
        {
          label: 'Back',
          enabled: canGoBack(wc),
          click: () => {
            if (!wc.isDestroyed() && canGoBack(wc)) {
              wc.navigationHistory.goBack();
            }
          },
        },
        {
          label: 'Forward',
          enabled: canGoForward(wc),
          click: () => {
            if (!wc.isDestroyed() && canGoForward(wc)) {
              wc.navigationHistory.goForward();
            }
          },
        },
        {
          label: 'Reload',
          click: () => {
            if (!wc.isDestroyed()) {
              wc.reload();
            }
          },
        },
        { type: 'separator' },
        {
          label: 'Add Note at Point',
          click: () => {
            this.bridge.notify('browser.contextMenuAddNote', {
              tabId: tab.tabId,
              x: Math.round(params.x),
              y: Math.round(params.y),
            });
          },
        },
      ];

      if (params.linkURL) {
        template.push({
          label: 'Copy Link',
          click: () => {
            clipboard.writeText(params.linkURL);
          },
        });
      }
      if (params.selectionText) {
        template.push({
          label: 'Copy',
          click: () => {
            clipboard.writeText(params.selectionText);
          },
        });
      }

      template.push(
        { type: 'separator' },
        {
          label: 'Inspect Element',
          click: () => {
            if (!wc.isDestroyed()) {
              wc.openDevTools({ mode: 'detach' });
              wc.inspectElement(params.x, params.y);
            }
          },
        },
      );

      const menu = Menu.buildFromTemplate(template);
      menu.popup({ window: hostWindow });
    });

    const handleTabPointerInteraction = (eventType: unknown) => {
      if (tab.closed || !tab.visible) return;
      if (!isUserPointerFocusEventType(eventType)) return;
      if (this.isCdpInputActive(tab)) return;
      this.authorizeTabFocus(tab);
    };

    wc.on('before-mouse-event', (_event, mouse) => {
      handleTabPointerInteraction(mouse?.type);
    });

    wc.on('input-event', (_event, inputEvent) => {
      handleTabPointerInteraction(inputEvent?.type);
    });

    wc.on('before-input-event', (_event, input) => {
      handleTabPointerInteraction(input?.type);
    });

    const guardSilentLoadFocus = () => {
      if (tab.closed || this.isHeadlessTest || this.shouldAllowTabFocus(tab)) return;
      if (!wc.isDestroyed() && wc.isFocused()) {
        this.bounceUnauthorizedTabFocus(tab);
      }
    };

    wc.on('dom-ready', guardSilentLoadFocus);
    wc.on('did-finish-load', () => {
      guardSilentLoadFocus();
      this.maybeInjectChromeWebStoreBridge(tab);
    });

    wc.on('console-message', (detailsOrEvent: unknown, _level?: unknown, legacyMessage?: unknown) => {
      if (tab.closed || !this.extensionManager) return;
      const msg =
        typeof (detailsOrEvent as { message?: unknown })?.message === 'string'
          ? (detailsOrEvent as { message: string }).message
          : typeof legacyMessage === 'string'
            ? legacyMessage
            : '';
      if (!msg.startsWith(tab.cwsChannelPrefix)) {
        return;
      }
      void this.handleChromeWebStoreBridgeMessage(
        tab,
        msg.slice(tab.cwsChannelPrefix.length),
      );
    });

    wc.on('focus', () => {
      if (tab.closed || this.isHeadlessTest) return;
      if (this.shouldAllowTabFocus(tab)) {
        tab.focusBounced = false;
        this.clearPendingFocusVerify(tab);
        return;
      }
      // Prevent both hidden/background tabs AND visible tabs without explicit
      // user pointer intent (e.g. AI browsing in follow mode, addChildView,
      // setVisible, loadURL, <input autofocus>, page JS .focus(), or CDP input)
      // from stealing keyboard focus away from the host Studio UI (Chat/Editor).
      this.bounceUnauthorizedTabFocus(tab);
    });

    wc.on('blur', () => {
      if (tab.closed) return;
      this.clearPendingFocusVerify(tab);
      if (this.restoringHostFocus || this.authorizingTabFocus) return;
      const hostWindow = this.getHostWindow();
      // If focus moved to another view inside the same active host window
      // (e.g. user clicked back into Chat, Editor, or URL bar), revoke focus
      // authorization immediately. Keep it across OS app switches where the
      // whole window deactivated.
      if (hostWindow && !hostWindow.isDestroyed() && hostWindow.isFocused()) {
        this.revokeTabFocusAuthorization(tab);
      }
    });

    wc.once('destroyed', () => {
      this.clearPendingFocusVerify(tab);
      this.revokeTabFocusAuthorization(tab);
      if (this.topVisibleTabId === tab.tabId) {
        this.topVisibleTabId = null;
      }
      this.removeTabDebuggerListeners(tab);
      this.tabsByWebContentsId.delete(wc.id);
      const current = this.tabs.get(tab.tabId);
      if (current === tab) {
        this.tabs.delete(tab.tabId);
      }
      if (!tab.closed) {
        tab.closed = true;
        this.adBlockTelemetry.flushTab(tab.tabId);
        this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });
        this.emitTabEvent(tab, { kind: 'closed' });
      }
    });
  }

  /**
   * Injects the idempotent Chrome Web Store "Add to Edzet" button bridge
   * strictly on genuine Chrome Web Store tabs.
   */
  private maybeInjectChromeWebStoreBridge(tab: ManagedTab, urlOverride?: string): void {
    if (!this.extensionManager || tab.closed || tab.webContents.isDestroyed()) return;
    const currentUrl = urlOverride || tab.webContents.getURL() || tab.url;
    if (!isChromeWebStoreUrl(currentUrl)) return;
    if (typeof tab.webContents.executeJavaScript !== 'function') return;

    const installedIds = this.extensionManager.listExtensions().map((ext) => ext.id.toLowerCase());
    const busyIds = Array.from(this.busyExtensionIds);
    const script = buildChromeWebStoreBridgeScript({
      installedIds,
      busyIds,
      channelPrefix: tab.cwsChannelPrefix,
    });

    void tab.webContents.executeJavaScript(script, true).catch(() => {
      // ignore injection races during fast navigations
    });
  }

  /**
   * Validates and executes an install/remove action emitted from an injected
   * Chrome Web Store button bridge. Strictly verifies the tab is currently on
   * Chrome Web Store and that the requested 32-char extension ID matches the
   * active tab's URL.
   */
  private async handleChromeWebStoreBridgeMessage(
    tab: ManagedTab,
    rawPayload: string,
  ): Promise<void> {
    if (!this.extensionManager || tab.closed || tab.webContents.isDestroyed()) {
      return;
    }

    const currentUrl = tab.webContents.getURL();
    if (!isChromeWebStoreUrl(currentUrl)) {
      return;
    }

    let parsed: { action?: unknown; id?: unknown };
    try {
      parsed = JSON.parse(rawPayload) as { action?: unknown; id?: unknown };
    } catch {
      return;
    }

    const action = parsed?.action;
    const id = typeof parsed?.id === 'string' ? parsed.id.trim().toLowerCase() : '';
    if ((action !== 'install' && action !== 'remove') || !/^[a-p]{32}$/.test(id)) {
      return;
    }

    // Only allow installing/removing the exact extension currently open in this tab.
    const urlId = extractWebStoreExtensionId(currentUrl);
    if (!urlId || urlId !== id) {
      return;
    }

    if (this.busyExtensionIds.has(id)) {
      return;
    }

    this.busyExtensionIds.add(id);
    this.syncChromeWebStoreTabs();

    try {
      if (action === 'install') {
        await this.extensionManager.installFromWebStore(id);
      } else {
        await this.extensionManager.removeExtension(id);
      }
    } catch (err) {
      console.error(
        `[edzet] Chrome Web Store ${action} failed for ${id}:`,
        err instanceof Error ? err.message : String(err),
      );
    } finally {
      this.busyExtensionIds.delete(id);
      this.syncChromeWebStoreTabs();
    }
  }

  /**
   * Installs session-wide webRequest & will-download hooks once per partition
   * session and routes each event to the owning ManagedTab via webContentsId.
   */
  private ensureSessionHooks(partition: string, sess: Session): void {
    this.managedSessions.set(partition, sess);
    if (this.extensionManager && isAllowedBrowserPartition(partition)) {
      void this.extensionManager.attachSession(partition, sess);
    }
    if (this.configuredSessions.has(sess)) {
      return;
    }
    this.configuredSessions.add(sess);

    sess.setUserAgent(this.cleanUserAgent, buildAcceptLanguages(safeAppLocale()));

    sess.webRequest.onBeforeSendHeaders((details, callback) => {
      const requestHeaders = details.requestHeaders;
      if (
        requestHeaders &&
        sanitizeRequestHeadersForBrowserTab(
          requestHeaders,
          this.cleanUserAgent,
          process.versions.chrome,
        )
      ) {
        callback({ requestHeaders });
        return;
      }
      callback({});
    });

    sess.webRequest.onBeforeRequest((details, callback) => {
      const wcId = details.webContentsId;
      const tab = wcId !== undefined ? this.tabsByWebContentsId.get(wcId) : undefined;
      if (!tab || tab.closed) {
        callback({ cancel: false });
        return;
      }

      const isMainFrame = details.resourceType === 'mainFrame';
      if (this.originPolicy.isBlockedRequest(details.url, isMainFrame)) {
        callback({ cancel: true });
        return;
      }

      // Main-frame navigations never get ad-blocked; disabled matcher exits in O(1).
      if (isMainFrame || !this.adBlockMatcher.isEnabled()) {
        callback({ cancel: false });
        return;
      }

      const pageUrl = !tab.webContents.isDestroyed() ? tab.webContents.getURL() || tab.url : tab.url;
      const blocked = this.adBlockMatcher.shouldBlock(
        details.url,
        pageUrl,
        details.resourceType,
      );
      if (blocked) {
        this.adBlockTelemetry.record(tab.tabId, 1);
      }
      callback({ cancel: blocked });
    });

    sess.on('will-download', (_event, item, webContents) => {
      const tab = this.tabsByWebContentsId.get(webContents.id);
      if (!tab || tab.closed) {
        item.cancel();
        return;
      }

      const downloadUrl = item.getURL();
      const urlChain = item.getURLChain();
      const originalUrl = urlChain.length > 0 ? urlChain[0] : downloadUrl;
      const suggestedName = item.getFilename();
      const mimeType = item.getMimeType();

      // Enforce URLPolicy synchronously before touching disk or calling Go.
      if (
        this.originPolicy.isBlockedRequest(downloadUrl, true) ||
        (originalUrl && this.originPolicy.isBlockedRequest(originalUrl, true))
      ) {
        item.cancel();
        return;
      }

      // Electron requires setSavePath() synchronously inside will-download to
      // suppress the native OS save dialog. Stage to a private temp file and
      // pause until Go's browser.beforeDownload confirms the vault destination.
      const stagingDir = this.profilesRoot
        ? path.join(this.profilesRoot, '.downloads-staging')
        : path.join(os.tmpdir(), 'edzet-downloads');
      try {
        fs.mkdirSync(stagingDir, { recursive: true });
      } catch {
        item.cancel();
        return;
      }
      const stagingPath = path.join(
        stagingDir,
        `dl-${Date.now()}-${crypto.randomBytes(6).toString('hex')}`,
      );
      item.setSavePath(stagingPath);
      item.pause();

      let finalDestPath = '';
      let allowed = false;
      let finished = false;

      const cleanupStaging = () => {
        try {
          if (fs.existsSync(stagingPath)) {
            fs.unlinkSync(stagingPath);
          }
        } catch {
          // ignore cleanup failure
        }
      };

      const donePromise = new Promise<{ state: string; receivedBytes: number }>((resolve) => {
        item.once('done', (_doneEvent, state) => {
          finished = true;
          resolve({ state, receivedBytes: item.getReceivedBytes() });
        });
      });

      void (async () => {
        try {
          const resp = await this.bridge.call<{ destPath?: string; allow?: boolean }>(
            'browser.beforeDownload',
            {
              tabId: tab.tabId,
              url: downloadUrl,
              originalUrl,
              suggestedName,
              mimeType,
            },
            BEFORE_DOWNLOAD_TIMEOUT_MS,
          );
          finalDestPath = typeof resp?.destPath === 'string' ? resp.destPath.trim() : '';
          allowed = Boolean(resp?.allow) && finalDestPath.length > 0;
        } catch {
          allowed = false;
        }

        if (!allowed) {
          if (!finished) {
            try {
              item.cancel();
            } catch {
              // ignore
            }
          }
          cleanupStaging();
          return;
        }

        if (!finished) {
          try {
            item.resume();
          } catch {
            // ignore if already completed/canceled
          }
        }

        const { state, receivedBytes } = await donePromise;
        const normalizedState = mapDownloadState(state);

        if (normalizedState === 'complete') {
          try {
            fs.mkdirSync(path.dirname(finalDestPath), { recursive: true });
            moveFileSync(stagingPath, finalDestPath);
          } catch {
            cleanupStaging();
            this.bridge.notify('browser.downloadUpdated', {
              tabId: tab.tabId,
              fullPath: finalDestPath,
              state: 'interrupted',
              receivedBytes,
            });
            return;
          }
        } else {
          cleanupStaging();
        }

        this.bridge.notify('browser.downloadUpdated', {
          tabId: tab.tabId,
          fullPath: finalDestPath,
          state: normalizedState,
          receivedBytes,
        });
      })();
    });
  }

  private wantsDeviceEmulation(viewport: ViewportSetting): boolean {
    const width = Number(viewport.width ?? 0);
    const height = Number(viewport.height ?? 0);
    const preset = String(viewport.preset ?? '').trim().toLowerCase();
    return width > 0 && height > 0 && preset !== 'responsive' && preset !== 'default';
  }

  private applyViewport(tab: ManagedTab, viewport: ViewportSetting): void {
    tab.viewport = { ...viewport };
    const wc = tab.webContents;
    if (wc.isDestroyed()) return;

    if (this.wantsDeviceEmulation(viewport)) {
      const width = Math.round(Number(viewport.width));
      const height = Math.round(Number(viewport.height));
      if (viewport.mobile) {
        wc.setUserAgent(buildMobileBrowserUserAgent(process.versions.chrome));
        tab.mobileUserAgentApplied = true;
      } else if (tab.mobileUserAgentApplied) {
        wc.setUserAgent(this.cleanUserAgent);
        tab.mobileUserAgentApplied = false;
      }
      wc.enableDeviceEmulation({
        screenPosition: viewport.mobile ? 'mobile' : 'desktop',
        screenSize: { width, height },
        viewPosition: { x: 0, y: 0 },
        deviceScaleFactor:
          typeof viewport.deviceScaleFactor === 'number' && viewport.deviceScaleFactor > 0
            ? viewport.deviceScaleFactor
            : 0,
        viewSize: { width, height },
        scale: 1,
      });
      tab.deviceEmulationEnabled = true;
    } else {
      if (tab.deviceEmulationEnabled) {
        wc.disableDeviceEmulation();
        tab.deviceEmulationEnabled = false;
      }
      if (tab.mobileUserAgentApplied) {
        wc.setUserAgent(this.cleanUserAgent);
        tab.mobileUserAgentApplied = false;
      }
    }
  }

  private destroyTab(tabId: string, emitClosed: boolean): void {
    const tab = this.tabs.get(tabId);
    if (!tab) return;

    tab.closed = true;
    this.clearPendingFocusVerify(tab);
    this.revokeTabFocusAuthorization(tab);
    this.detachTabDebugger(tab);
    this.adBlockTelemetry.flushTab(tabId);
    this.tabs.delete(tabId);
    this.tabsByWebContentsId.delete(tab.webContents.id);
    this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });

    const hostWindow = this.attachedHostWindow ?? this.getHostWindow();
    const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
    tab.view.setVisible(false);
    tab.viewVisible = false;
    if (this.topVisibleTabId === tab.tabId) {
      this.topVisibleTabId = null;
    }
    if (tab.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      try {
        hostWindow.contentView.removeChildView(tab.view);
      } catch {
        // ignore if already removed
      }
      tab.attachedToWindow = false;
    }

    if (!tab.webContents.isDestroyed()) {
      try {
        tab.webContents.close({ waitForBeforeUnload: false });
      } catch {
        // ignore
      }
    }
    this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);

    if (emitClosed) {
      this.emitTabEvent(tab, { kind: 'closed' });
    }
  }

  private clearPendingFind(tab: ManagedTab, fallback: FindResult): void {
    if (!tab.pendingFind) return;
    const pending = tab.pendingFind;
    tab.pendingFind = undefined;
    clearTimeout(pending.timer);
    pending.resolve(fallback);
  }

  private requireTab(tabId: string): ManagedTab {
    const tab = this.tabs.get(tabId);
    if (!tab || tab.closed || tab.webContents.isDestroyed()) {
      throw new Error(`Browser tab not found: ${tabId}`);
    }
    return tab;
  }

  private emitTabEvent(
    tab: ManagedTab,
    partial: Omit<TabEvent, 'tabId' | 'engine' | 'instanceToken' | 'canGoBack' | 'canGoForward'>,
  ): void {
    const alive = !tab.webContents.isDestroyed();
    const event: TabEvent = {
      ...partial,
      tabId: tab.tabId,
      engine: 'chromium',
      ...(tab.instanceToken ? { instanceToken: tab.instanceToken } : {}),
      ...(alive
        ? {
            canGoBack: canGoBack(tab.webContents),
            canGoForward: canGoForward(tab.webContents),
          }
        : {}),
    };
    this.bridge.notify('browser.tabEvent', event);
  }

  private buildTabState(tab: ManagedTab): TabStateResponse {
    const alive = !tab.webContents.isDestroyed();
    return {
      id: tab.tabId,
      tabId: tab.tabId,
      url: alive ? tab.webContents.getURL() || tab.url : tab.url,
      title: alive ? tab.webContents.getTitle() || tab.title : tab.title,
      ...(tab.faviconUrl ? { faviconUrl: tab.faviconUrl } : {}),
      status: tab.status,
      canGoBack: alive ? canGoBack(tab.webContents) : false,
      canGoForward: alive ? canGoForward(tab.webContents) : false,
      zoom: tab.zoom,
      muted: tab.muted,
      appearance: tab.appearance,
      viewport: tab.viewport,
      ...(tab.bounds ? { bounds: tab.bounds } : {}),
      visible: tab.visible,
      engine: 'chromium',
    };
  }
}

export function normalizeCdpCommandError(err: unknown): CdpCommandError {
  const rawMessage = err instanceof Error ? err.message : String(err ?? 'CDP command failed');
  const trimmed = rawMessage.trim();
  if (trimmed.startsWith('{')) {
    try {
      const parsed = JSON.parse(trimmed) as { code?: unknown; message?: unknown; data?: unknown };
      if (parsed && typeof parsed === 'object' && (typeof parsed.code === 'number' || typeof parsed.message === 'string')) {
        return {
          code: typeof parsed.code === 'number' && Number.isFinite(parsed.code) ? parsed.code : -32000,
          message: typeof parsed.message === 'string' && parsed.message ? parsed.message : trimmed,
          ...(typeof parsed.data === 'string' && parsed.data ? { data: parsed.data } : {}),
        };
      }
    } catch {
      // fall through to structured default
    }
  }
  const maybeCode = (err as { code?: unknown } | null)?.code;
  const code = typeof maybeCode === 'number' && Number.isFinite(maybeCode) ? maybeCode : -32000;
  return {
    code,
    message: trimmed || 'CDP command failed',
  };
}

function safeAppLocale(): string {
  try {
    return typeof app?.getLocale === 'function' ? app.getLocale() : '';
  } catch {
    return '';
  }
}

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return {};
}

function requireTabId(rawParams: unknown): string {
  const params = asRecord(rawParams);
  const tabId = String(params.tabId ?? params.id ?? '').trim();
  if (!tabId) {
    throw new Error('tabId is required');
  }
  return tabId;
}

function clampZoom(zoom: number): number {
  if (!Number.isFinite(zoom) || zoom <= 0) {
    return 1;
  }
  return Math.min(5, Math.max(0.25, zoom));
}

function normalizeAppearance(raw: unknown): Appearance {
  if (raw === 'light' || raw === 'dark' || raw === 'system') {
    return raw;
  }
  return 'system';
}

export function buildBrowserTabWebPreferences(partition: string): Electron.WebPreferences {
  return {
    partition,
    contextIsolation: true,
    nodeIntegration: false,
    sandbox: true,
    plugins: true,
  };
}

export function sanitizeBounds(raw: ViewportRect | undefined): ViewportRect | undefined {
  if (!raw || typeof raw !== 'object') {
    return undefined;
  }
  const rawX = Number(raw.x);
  const rawY = Number(raw.y);
  const rawWidth = Number(raw.width);
  const rawHeight = Number(raw.height);
  if (![rawX, rawY, rawWidth, rawHeight].every(Number.isFinite)) {
    return undefined;
  }
  // Snap fractional DOMRect edges inward (with a 0.05px tolerance for float noise)
  // so the native WebContentsView never bleeds 1px over adjacent borders or sidebars.
  const x = Math.max(0, Math.ceil(rawX - 0.05));
  const y = Math.max(0, Math.ceil(rawY - 0.05));
  const right = Math.max(x, Math.floor(rawX + Math.max(0, rawWidth) + 0.05));
  const bottom = Math.max(y, Math.floor(rawY + Math.max(0, rawHeight) + 0.05));
  return {
    x,
    y,
    width: Math.max(0, right - x),
    height: Math.max(0, bottom - y),
    ...(typeof raw.deviceScaleFactor === 'number' && Number.isFinite(raw.deviceScaleFactor)
      ? { deviceScaleFactor: raw.deviceScaleFactor }
      : {}),
  };
}

export function clampBoundsToContentSize(
  bounds: Electron.Rectangle,
  contentWidth: number,
  contentHeight: number,
): Electron.Rectangle {
  const maxW = Number.isFinite(contentWidth) && contentWidth > 0 ? Math.floor(contentWidth) : 0;
  const maxH = Number.isFinite(contentHeight) && contentHeight > 0 ? Math.floor(contentHeight) : 0;
  const x = Math.max(0, Math.round(bounds.x));
  const y = Math.max(0, Math.round(bounds.y));
  const rawW = Math.max(0, Math.round(bounds.width));
  const rawH = Math.max(0, Math.round(bounds.height));
  if (maxW <= 0 || maxH <= 0) {
    return { x, y, width: rawW, height: rawH };
  }
  const clampedX = Math.min(x, maxW);
  const clampedY = Math.min(y, maxH);
  const width = Math.max(0, Math.min(rawW, maxW - clampedX));
  const height = Math.max(0, Math.min(rawH, maxH - clampedY));
  return { x: clampedX, y: clampedY, width, height };
}

function toElectronRect(bounds: ViewportRect): Electron.Rectangle {
  return {
    x: Math.max(0, Math.round(bounds.x)),
    y: Math.max(0, Math.round(bounds.y)),
    width: Math.max(0, Math.round(bounds.width)),
    height: Math.max(0, Math.round(bounds.height)),
  };
}

function canGoBack(wc: WebContents): boolean {
  if (wc.isDestroyed()) return false;
  return wc.navigationHistory.canGoBack();
}

function canGoForward(wc: WebContents): boolean {
  if (wc.isDestroyed()) return false;
  return wc.navigationHistory.canGoForward();
}

function mapDownloadState(electronState: string): string {
  switch (electronState) {
    case 'completed':
      return 'complete';
    case 'cancelled':
      return 'canceled';
    case 'interrupted':
      return 'interrupted';
    default:
      return electronState || 'interrupted';
  }
}

function moveFileSync(src: string, dest: string): void {
  try {
    fs.renameSync(src, dest);
  } catch (err) {
    const code = (err as NodeJS.ErrnoException)?.code;
    if (code === 'EXDEV') {
      fs.copyFileSync(src, dest);
      fs.unlinkSync(src);
      return;
    }
    throw err;
  }
}
