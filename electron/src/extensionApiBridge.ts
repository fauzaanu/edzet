import fs from 'fs';
import path from 'path';
import {
  BrowserWindow,
  Notification,
  ServiceWorkerMain,
  Session,
  WebContents,
  ipcMain,
} from 'electron';
import {
  EXTENSION_API_IPC_CHANNEL,
  EXTENSION_EVENT_IPC_CHANNEL,
} from './extensionApiPreload';

export interface ChromeTabDescriptor {
  id: number;
  index: number;
  windowId: number;
  active: boolean;
  highlighted: boolean;
  selected: boolean;
  pinned: boolean;
  audible: boolean;
  discarded: boolean;
  autoDiscardable: boolean;
  incognito: boolean;
  url: string;
  title: string;
  favIconUrl?: string;
  status: 'loading' | 'complete';
  mutedInfo: { muted: boolean; reason: 'user' };
  width?: number;
  height?: number;
}

export interface ChromeWindowDescriptor {
  id: number;
  focused: boolean;
  top: number;
  left: number;
  width: number;
  height: number;
  incognito: boolean;
  type: 'normal' | 'popup';
  state: 'normal' | 'minimized' | 'maximized' | 'fullscreen';
  alwaysOnTop: boolean;
  tabs?: ChromeTabDescriptor[];
}

export interface ChromeContextMenuItem {
  id: string;
  extensionId: string;
  title: string;
  contexts: string[];
  parentId?: string;
  type?: string;
  enabled: boolean;
  visible: boolean;
  checked?: boolean;
  documentUrlPatterns?: string[];
  targetUrlPatterns?: string[];
}

export interface ChromeExtensionApiBridgeHost {
  listManagedTabs: () => ChromeTabDescriptor[];
  getHostWindowDescriptor: () => ChromeWindowDescriptor;
  createTab?: (url: string, active: boolean) => Promise<ChromeTabDescriptor | null>;
  updateTab?: (
    tabId: number,
    props: { url?: string; active?: boolean; muted?: boolean },
  ) => Promise<ChromeTabDescriptor | null>;
  removeTabs?: (tabIds: number[]) => Promise<void>;
  captureVisibleTab?: (options?: { format?: string; quality?: number }) => Promise<string>;
  openSidePanelOrPopup?: (extensionId: string, path?: string) => Promise<void>;
  getExtensionCommands?: (
    extensionRuntimeId: string,
  ) => Array<{ name: string; description: string; shortcut: string }>;
  isAllowedExtensionUrl: (rawUrl: string) => boolean;
  isManagedBrowserSession: (ses: Session | null | undefined) => boolean;
  isHeadlessTest?: boolean;
}

export interface ExtensionApiCallerContext {
  extensionId: string;
  senderWebContentsId?: number;
  sourceUrl?: string;
}

const PRELOAD_REGISTERED_SESSIONS = new WeakSet<Session>();
const REGISTERED_WORKERS = new WeakSet<ServiceWorkerMain>();

/**
 * Matches a Chrome extension match pattern (e.g. "https://*.example.com/*", "<all_urls>")
 * against a tab URL for `chrome.tabs.query({ url })`.
 */
export function matchesChromeUrlPattern(pattern: string, rawUrl: string): boolean {
  const pat = String(pattern ?? '').trim();
  const url = String(rawUrl ?? '').trim();
  if (!pat || !url) return false;
  if (pat === '<all_urls>') {
    return /^(https?|file|ftp|chrome-extension):\/\//i.test(url);
  }
  const match = pat.match(/^(\*|https?|file|ftp|chrome-extension):\/\/([^/]*)(\/.*)$/i);
  if (!match) {
    return pat === url;
  }
  const [, patScheme, patHost, patPath] = match;
  let parsed: URL;
  try {
    parsed = new URL(url);
  } catch {
    return false;
  }
  const urlScheme = parsed.protocol.replace(/:$/, '').toLowerCase();
  if (patScheme === '*') {
    if (urlScheme !== 'http' && urlScheme !== 'https') return false;
  } else if (patScheme.toLowerCase() !== urlScheme) {
    return false;
  }

  const urlHost = parsed.hostname.toLowerCase();
  const lowerPatHost = patHost.toLowerCase();
  if (lowerPatHost === '*') {
    // matches any host
  } else if (lowerPatHost.startsWith('*.')) {
    const suffix = lowerPatHost.slice(2);
    if (urlHost !== suffix && !urlHost.endsWith(`.${suffix}`)) {
      return false;
    }
  } else if (lowerPatHost !== urlHost) {
    return false;
  }

  const urlPath = `${parsed.pathname}${parsed.search}`;
  const escapedPath = patPath
    .replace(/[.+?^${}()|[\]\\]/g, '\\$&')
    .replace(/\*/g, '.*');
  return new RegExp(`^${escapedPath}$`).test(urlPath);
}

export function extractExtensionIdFromUrl(rawUrl: string): string {
  try {
    const parsed = new URL(String(rawUrl ?? '').trim());
    if (parsed.protocol.toLowerCase() !== 'chrome-extension:') {
      return '';
    }
    return parsed.hostname.toLowerCase();
  } catch {
    return '';
  }
}

/**
 * Main-process handler for Chrome Extension APIs that Electron 45 omits or
 * only partially implements (`chrome.webNavigation`, `chrome.windows`,
 * `chrome.contextMenus`, `chrome.commands`, `chrome.sidePanel`,
 * `chrome.notifications`, and accurate `chrome.tabs` backed by Edzet's
 * managed browser tabs).
 */
export class ChromeExtensionApiBridge {
  private readonly host: ChromeExtensionApiBridgeHost;
  private readonly preloadPath: string;
  private readonly activeWorkers = new Set<ServiceWorkerMain>();
  private readonly activeExtensionWebContents = new Set<WebContents>();
  private readonly contextMenusByExt = new Map<string, Map<string, ChromeContextMenuItem>>();
  private readonly sidePanelOptionsByExt = new Map<string, Record<string, unknown>>();
  private readonly sidePanelBehaviorByExt = new Map<string, Record<string, unknown>>();
  private readonly activeNotificationsByExt = new Map<string, Map<string, Notification | null>>();
  private ipcMainRegistered = false;

  constructor(host: ChromeExtensionApiBridgeHost, preloadPathOverride?: string) {
    this.host = host;
    this.preloadPath = preloadPathOverride ?? path.join(__dirname, 'extensionApiPreload.js');
  }

  /**
   * Registers the global `ipcMain.handle('edzet:ext-api', ...)` listener once.
   * Strictly rejects callers outside verified `chrome-extension://` frames on
   * managed `persist:edzet-*` browser sessions.
   */
  registerMainIpc(): void {
    if (this.ipcMainRegistered || typeof ipcMain?.handle !== 'function') {
      return;
    }
    this.ipcMainRegistered = true;
    try {
      ipcMain.removeHandler(EXTENSION_API_IPC_CHANNEL);
    } catch {
      // ignore if not registered yet
    }

    ipcMain.handle(EXTENSION_API_IPC_CHANNEL, (event, rawMethod: unknown, rawParams: unknown) => {
      const senderWc = event.sender;
      const frameUrl = event.senderFrame?.url || senderWc?.getURL?.() || '';
      if (!this.host.isManagedBrowserSession(senderWc?.session)) {
        throw new Error('Unauthorized extension API caller: non-browser session');
      }
      if (!this.host.isAllowedExtensionUrl(frameUrl)) {
        throw new Error('Unauthorized extension API caller: non-extension frame');
      }
      const extensionId = extractExtensionIdFromUrl(frameUrl);
      if (!extensionId) {
        throw new Error('Unauthorized extension API caller: invalid extension origin');
      }
      this.trackExtensionWebContents(senderWc);
      return this.handleCall(
        String(rawMethod ?? ''),
        rawParams,
        {
          extensionId,
          senderWebContentsId: senderWc?.id,
          sourceUrl: frameUrl,
        },
      );
    });
  }

  /**
   * Attaches the Chrome Extension API preload script (both `service-worker` and
   * `frame` contexts, strictly scoped to `chrome-extension://*`) and wires
   * per-service-worker IPC handlers onto an isolated `persist:edzet-*` Session.
   */
  attachSession(ses: Session): void {
    this.registerMainIpc();
    if (!ses || PRELOAD_REGISTERED_SESSIONS.has(ses)) {
      return;
    }
    PRELOAD_REGISTERED_SESSIONS.add(ses);

    if (typeof ses.registerPreloadScript === 'function' && fs.existsSync(this.preloadPath)) {
      const existing = typeof ses.getPreloadScripts === 'function' ? ses.getPreloadScripts() : [];
      const hasSwPreload = existing.some(
        (p) => p.type === 'service-worker' && p.filePath === this.preloadPath,
      );
      const hasFramePreload = existing.some(
        (p) => p.type === 'frame' && p.filePath === this.preloadPath,
      );

      if (!hasSwPreload) {
        try {
          ses.registerPreloadScript({
            id: 'edzet-ext-api-sw',
            type: 'service-worker',
            filePath: this.preloadPath,
            includeGlobs: ['chrome-extension://*'],
          });
        } catch (err) {
          console.error(
            '[edzet] Failed to register extension service-worker preload:',
            err instanceof Error ? err.message : String(err),
          );
        }
      }

      if (!hasFramePreload) {
        try {
          ses.registerPreloadScript({
            id: 'edzet-ext-api-frame',
            type: 'frame',
            filePath: this.preloadPath,
            includeGlobs: ['chrome-extension://*'],
          });
        } catch (err) {
          console.error(
            '[edzet] Failed to register extension frame preload:',
            err instanceof Error ? err.message : String(err),
          );
        }
      }
    }

    const swManager = ses.serviceWorkers;
    if (swManager && typeof swManager.on === 'function') {
      const wireWorkerByVersionId = (versionId: number) => {
        if (typeof swManager.getWorkerFromVersionID !== 'function') return;
        const worker = swManager.getWorkerFromVersionID(versionId);
        if (!worker) return;
        this.attachServiceWorker(worker);
      };

      swManager.on('running-status-changed', (details) => {
        if (details.runningStatus === 'starting' || details.runningStatus === 'running') {
          wireWorkerByVersionId(details.versionId);
        } else if (details.runningStatus === 'stopped') {
          for (const w of Array.from(this.activeWorkers)) {
            if (w.versionId === details.versionId) {
              this.activeWorkers.delete(w);
            }
          }
        }
      });

      // Wire any already-running extension workers on this session.
      if (typeof swManager.getAllRunning === 'function') {
        try {
          const running = swManager.getAllRunning();
          for (const key of Object.keys(running)) {
            wireWorkerByVersionId(Number(key));
          }
        } catch {
          // ignore
        }
      }
    }
  }

  trackExtensionWebContents(wc: WebContents | null | undefined): void {
    if (!wc || wc.isDestroyed() || this.activeExtensionWebContents.has(wc)) {
      return;
    }
    this.activeExtensionWebContents.add(wc);
    wc.once('destroyed', () => {
      this.activeExtensionWebContents.delete(wc);
    });
  }

  private attachServiceWorker(worker: ServiceWorkerMain): void {
    const scope = String(worker.scope ?? '');
    if (!scope.startsWith('chrome-extension://')) {
      return;
    }
    this.activeWorkers.add(worker);
    if (REGISTERED_WORKERS.has(worker)) {
      return;
    }
    REGISTERED_WORKERS.add(worker);

    const extensionId = extractExtensionIdFromUrl(scope);
    if (!extensionId || !worker.ipc || typeof worker.ipc.handle !== 'function') {
      return;
    }

    worker.ipc.handle(EXTENSION_API_IPC_CHANNEL, (_event, rawMethod: unknown, rawParams: unknown) =>
      this.handleCall(String(rawMethod ?? ''), rawParams, {
        extensionId,
        sourceUrl: worker.scriptURL || scope,
      }),
    );
  }

  /**
   * Broadcasts a Chrome Extension event (e.g. `webNavigation.onCommitted`,
   * `windows.onFocusChanged`, `contextMenus.onClicked`) to all running
   * extension service workers and tracked extension pages.
   */
  broadcastEvent(eventName: string, args: unknown[], targetExtensionId?: string): void {
    const normalizedTarget = targetExtensionId ? targetExtensionId.toLowerCase() : '';
    for (const worker of Array.from(this.activeWorkers)) {
      try {
        if (normalizedTarget && extractExtensionIdFromUrl(worker.scope) !== normalizedTarget) {
          continue;
        }
        worker.send(EXTENSION_EVENT_IPC_CHANNEL, eventName, args);
      } catch {
        this.activeWorkers.delete(worker);
      }
    }

    for (const wc of Array.from(this.activeExtensionWebContents)) {
      if (wc.isDestroyed()) {
        this.activeExtensionWebContents.delete(wc);
        continue;
      }
      try {
        const url = wc.getURL();
        if (!url.startsWith('chrome-extension://')) continue;
        if (normalizedTarget && extractExtensionIdFromUrl(url) !== normalizedTarget) {
          continue;
        }
        wc.send(EXTENSION_EVENT_IPC_CHANNEL, eventName, args);
      } catch {
        // ignore races during teardown
      }
    }
  }

  getContextMenuItems(extensionId?: string): ChromeContextMenuItem[] {
    if (extensionId) {
      const map = this.contextMenusByExt.get(extensionId.toLowerCase());
      return map ? Array.from(map.values()).map((item) => ({ ...item })) : [];
    }
    const all: ChromeContextMenuItem[] = [];
    for (const map of this.contextMenusByExt.values()) {
      for (const item of map.values()) {
        all.push({ ...item });
      }
    }
    return all;
  }

  clearExtensionState(extensionId: string): void {
    const key = String(extensionId ?? '').trim().toLowerCase();
    if (!key) return;
    this.contextMenusByExt.delete(key);
    this.sidePanelOptionsByExt.delete(key);
    this.sidePanelBehaviorByExt.delete(key);
    const notifs = this.activeNotificationsByExt.get(key);
    if (notifs) {
      for (const n of notifs.values()) {
        try {
          n?.close();
        } catch {
          // ignore
        }
      }
      this.activeNotificationsByExt.delete(key);
    }
  }

  shutdown(): void {
    this.activeWorkers.clear();
    this.activeExtensionWebContents.clear();
    this.contextMenusByExt.clear();
    this.sidePanelOptionsByExt.clear();
    this.sidePanelBehaviorByExt.clear();
    for (const notifs of this.activeNotificationsByExt.values()) {
      for (const n of notifs.values()) {
        try {
          n?.close();
        } catch {
          // ignore
        }
      }
    }
    this.activeNotificationsByExt.clear();
  }

  /**
   * Core RPC dispatcher (also directly callable in unit tests).
   */
  async handleCall(
    method: string,
    rawParams: unknown,
    caller: ExtensionApiCallerContext,
  ): Promise<unknown> {
    const params = asRecord(rawParams);
    const extId = caller.extensionId.toLowerCase();

    switch (method) {
      case 'tabs.query':
        return this.queryTabs(params);

      case 'tabs.get': {
        const tabId = Number(params.tabId);
        if (!Number.isFinite(tabId)) return undefined;
        return this.host.listManagedTabs().find((t) => t.id === tabId);
      }

      case 'tabs.getCurrent': {
        if (caller.senderWebContentsId === undefined) return undefined;
        return this.host.listManagedTabs().find((t) => t.id === caller.senderWebContentsId);
      }

      case 'tabs.create': {
        const rawUrl = typeof params.url === 'string' ? params.url.trim() : '';
        const resolvedUrl = resolveExtensionRelativeUrl(rawUrl, extId);
        const active = params.active === undefined ? true : Boolean(params.active);
        if (this.host.createTab) {
          const created = await this.host.createTab(resolvedUrl, active);
          if (created) return created;
        }
        const win = this.host.getHostWindowDescriptor();
        return {
          id: -1,
          index: this.host.listManagedTabs().length,
          windowId: win.id,
          active,
          highlighted: active,
          selected: active,
          pinned: false,
          audible: false,
          discarded: false,
          autoDiscardable: true,
          incognito: false,
          url: resolvedUrl,
          title: '',
          status: 'loading',
          mutedInfo: { muted: false, reason: 'user' },
        };
      }

      case 'tabs.update': {
        const updateProps = asRecord(params.updateProperties);
        let tabId = Number(params.tabId);
        if (!Number.isFinite(tabId)) {
          const activeTab = this.host.listManagedTabs().find((t) => t.active);
          tabId = activeTab?.id ?? -1;
        }
        if (tabId <= 0) return undefined;
        const url =
          typeof updateProps.url === 'string'
            ? resolveExtensionRelativeUrl(updateProps.url.trim(), extId)
            : undefined;
        const active =
          updateProps.active !== undefined ? Boolean(updateProps.active) : undefined;
        const muted =
          updateProps.muted !== undefined ? Boolean(updateProps.muted) : undefined;
        if (this.host.updateTab) {
          return this.host.updateTab(tabId, { url, active, muted });
        }
        return this.host.listManagedTabs().find((t) => t.id === tabId);
      }

      case 'tabs.remove': {
        const rawIds = Array.isArray(params.tabIds) ? params.tabIds : [params.tabIds];
        const tabIds = rawIds.map((v) => Number(v)).filter((n) => Number.isFinite(n) && n > 0);
        if (tabIds.length > 0 && this.host.removeTabs) {
          await this.host.removeTabs(tabIds);
        }
        return undefined;
      }

      case 'tabs.captureVisibleTab': {
        if (this.host.captureVisibleTab) {
          const opts = asRecord(params.options);
          return this.host.captureVisibleTab({
            format: typeof opts.format === 'string' ? opts.format : undefined,
            quality: typeof opts.quality === 'number' ? opts.quality : undefined,
          });
        }
        return '';
      }

      case 'windows.get':
      case 'windows.getCurrent':
      case 'windows.getLastFocused': {
        const queryOpts = asRecord(params.queryOptions);
        const win = this.buildWindowWithTabs(Boolean(queryOpts.populate));
        return win;
      }

      case 'windows.getAll': {
        const queryOpts = asRecord(params.queryOptions);
        return [this.buildWindowWithTabs(Boolean(queryOpts.populate))];
      }

      case 'windows.create': {
        const rawUrl = Array.isArray(params.url)
          ? String(params.url[0] ?? '')
          : typeof params.url === 'string'
            ? params.url
            : '';
        if (rawUrl.trim() && this.host.createTab) {
          const resolved = resolveExtensionRelativeUrl(rawUrl.trim(), extId);
          await this.host.createTab(resolved, params.focused !== false);
        }
        return this.buildWindowWithTabs(true);
      }

      case 'windows.update':
        return this.buildWindowWithTabs(false);

      case 'windows.remove':
        return undefined;

      case 'webNavigation.getFrame': {
        const tabId = Number(params.tabId);
        const frameId = Number(params.frameId ?? 0);
        const tab = this.host.listManagedTabs().find((t) => t.id === tabId);
        if (!tab || frameId !== 0) return null;
        return {
          documentId: `doc-${tab.id}`,
          documentLifecycle: 'active',
          errorOccurred: false,
          frameType: 'outermost_frame',
          parentFrameId: -1,
          url: tab.url,
        };
      }

      case 'webNavigation.getAllFrames': {
        const tabId = Number(params.tabId);
        const tab = this.host.listManagedTabs().find((t) => t.id === tabId);
        if (!tab) return [];
        return [
          {
            documentId: `doc-${tab.id}`,
            documentLifecycle: 'active',
            errorOccurred: false,
            frameId: 0,
            frameType: 'outermost_frame',
            parentFrameId: -1,
            processId: 0,
            url: tab.url,
          },
        ];
      }

      case 'contextMenus.create': {
        const id = String(params.id ?? '').trim() || `cm-${Date.now()}`;
        let map = this.contextMenusByExt.get(extId);
        if (!map) {
          map = new Map();
          this.contextMenusByExt.set(extId, map);
        }
        const contexts = Array.isArray(params.contexts)
          ? params.contexts.map((c) => String(c))
          : ['page'];
        map.set(id, {
          id,
          extensionId: extId,
          title: typeof params.title === 'string' ? params.title : '',
          contexts,
          ...(params.parentId !== undefined ? { parentId: String(params.parentId) } : {}),
          ...(typeof params.type === 'string' ? { type: params.type } : {}),
          enabled: params.enabled !== false,
          visible: params.visible !== false,
          ...(typeof params.checked === 'boolean' ? { checked: params.checked } : {}),
          ...(Array.isArray(params.documentUrlPatterns)
            ? { documentUrlPatterns: params.documentUrlPatterns.map(String) }
            : {}),
          ...(Array.isArray(params.targetUrlPatterns)
            ? { targetUrlPatterns: params.targetUrlPatterns.map(String) }
            : {}),
        });
        return id;
      }

      case 'contextMenus.update': {
        const id = String(params.id ?? '').trim();
        const props = asRecord(params.updateProperties);
        const existing = this.contextMenusByExt.get(extId)?.get(id);
        if (existing) {
          if (typeof props.title === 'string') existing.title = props.title;
          if (Array.isArray(props.contexts)) existing.contexts = props.contexts.map(String);
          if (typeof props.enabled === 'boolean') existing.enabled = props.enabled;
          if (typeof props.visible === 'boolean') existing.visible = props.visible;
          if (typeof props.checked === 'boolean') existing.checked = props.checked;
        }
        return undefined;
      }

      case 'contextMenus.remove': {
        const id = String(params.id ?? '').trim();
        this.contextMenusByExt.get(extId)?.delete(id);
        return undefined;
      }

      case 'contextMenus.removeAll': {
        this.contextMenusByExt.delete(extId);
        return undefined;
      }

      case 'commands.getAll': {
        return this.host.getExtensionCommands ? this.host.getExtensionCommands(extId) : [];
      }

      case 'sidePanel.open': {
        if (this.host.openSidePanelOrPopup) {
          const saved = this.sidePanelOptionsByExt.get(extId);
          const panelPath = typeof saved?.path === 'string' ? saved.path : undefined;
          await this.host.openSidePanelOrPopup(extId, panelPath);
        }
        return undefined;
      }

      case 'sidePanel.setOptions': {
        const prev = this.sidePanelOptionsByExt.get(extId) ?? {};
        this.sidePanelOptionsByExt.set(extId, { ...prev, ...params });
        return undefined;
      }

      case 'sidePanel.getOptions': {
        return this.sidePanelOptionsByExt.get(extId) ?? { enabled: false };
      }

      case 'sidePanel.setPanelBehavior': {
        const prev = this.sidePanelBehaviorByExt.get(extId) ?? {};
        this.sidePanelBehaviorByExt.set(extId, { ...prev, ...params });
        return undefined;
      }

      case 'sidePanel.getPanelBehavior': {
        return (
          this.sidePanelBehaviorByExt.get(extId) ?? {
            openPanelOnActionClick: false,
          }
        );
      }

      case 'notifications.create': {
        const notifId = String(params.notificationId ?? '').trim() || `notif-${Date.now()}`;
        const opts = asRecord(params.options);
        let map = this.activeNotificationsByExt.get(extId);
        if (!map) {
          map = new Map();
          this.activeNotificationsByExt.set(extId, map);
        }
        let nativeNotif: Notification | null = null;
        if (!this.host.isHeadlessTest && typeof Notification?.isSupported === 'function' && Notification.isSupported()) {
          try {
            nativeNotif = new Notification({
              title: typeof opts.title === 'string' ? opts.title : 'Edzet Extension',
              body: typeof opts.message === 'string' ? opts.message : '',
              silent: Boolean(opts.silent),
            });
            nativeNotif.on('click', () => {
              this.broadcastEvent('notifications.onClicked', [notifId], extId);
            });
            nativeNotif.on('close', () => {
              this.broadcastEvent('notifications.onClosed', [notifId, true], extId);
              map?.delete(notifId);
            });
            nativeNotif.show();
          } catch {
            nativeNotif = null;
          }
        }
        map.set(notifId, nativeNotif);
        return notifId;
      }

      case 'notifications.update': {
        const notifId = String(params.notificationId ?? '').trim();
        return Boolean(this.activeNotificationsByExt.get(extId)?.has(notifId));
      }

      case 'notifications.clear': {
        const notifId = String(params.notificationId ?? '').trim();
        const map = this.activeNotificationsByExt.get(extId);
        if (!map || !map.has(notifId)) return false;
        const n = map.get(notifId);
        map.delete(notifId);
        try {
          n?.close();
        } catch {
          // ignore
        }
        return true;
      }

      case 'notifications.getAll': {
        const map = this.activeNotificationsByExt.get(extId);
        const out: Record<string, boolean> = {};
        if (map) {
          for (const key of map.keys()) {
            out[key] = true;
          }
        }
        return out;
      }

      default:
        return undefined;
    }
  }

  private buildWindowWithTabs(populate: boolean): ChromeWindowDescriptor {
    const win = this.host.getHostWindowDescriptor();
    if (populate) {
      return {
        ...win,
        tabs: this.host.listManagedTabs(),
      };
    }
    return { ...win };
  }

  private queryTabs(queryInfo: Record<string, unknown>): ChromeTabDescriptor[] {
    const tabs = this.host.listManagedTabs();
    const hostWin = this.host.getHostWindowDescriptor();

    return tabs.filter((tab) => {
      if (typeof queryInfo.active === 'boolean' && tab.active !== queryInfo.active) {
        return false;
      }
      if (typeof queryInfo.highlighted === 'boolean' && tab.highlighted !== queryInfo.highlighted) {
        return false;
      }
      if (typeof queryInfo.pinned === 'boolean' && tab.pinned !== queryInfo.pinned) {
        return false;
      }
      if (typeof queryInfo.audible === 'boolean' && tab.audible !== queryInfo.audible) {
        return false;
      }
      if (typeof queryInfo.muted === 'boolean' && tab.mutedInfo.muted !== queryInfo.muted) {
        return false;
      }
      if (typeof queryInfo.status === 'string' && tab.status !== queryInfo.status) {
        return false;
      }
      if (typeof queryInfo.index === 'number' && tab.index !== queryInfo.index) {
        return false;
      }
      if (typeof queryInfo.windowId === 'number') {
        const targetWinId = queryInfo.windowId === -2 ? hostWin.id : queryInfo.windowId;
        if (tab.windowId !== targetWinId) return false;
      }
      if (queryInfo.currentWindow === true && tab.windowId !== hostWin.id) {
        return false;
      }
      if (queryInfo.lastFocusedWindow === true && tab.windowId !== hostWin.id) {
        return false;
      }
      if (typeof queryInfo.title === 'string' && queryInfo.title) {
        if (!tab.title.includes(queryInfo.title)) return false;
      }
      if (queryInfo.url !== undefined) {
        const patterns = Array.isArray(queryInfo.url)
          ? queryInfo.url.map(String)
          : [String(queryInfo.url)];
        if (!patterns.some((pat) => matchesChromeUrlPattern(pat, tab.url))) {
          return false;
        }
      }
      return true;
    });
  }
}

export function describeElectronWindow(win: BrowserWindow | null): ChromeWindowDescriptor {
  if (!win || win.isDestroyed()) {
    return {
      id: 1,
      focused: false,
      top: 0,
      left: 0,
      width: 1280,
      height: 800,
      incognito: false,
      type: 'normal',
      state: 'normal',
      alwaysOnTop: false,
    };
  }
  let bounds = { x: 0, y: 0, width: 1280, height: 800 };
  try {
    if (typeof win.getBounds === 'function') {
      bounds = win.getBounds();
    } else if (typeof win.getContentSize === 'function') {
      const [width, height] = win.getContentSize();
      bounds = { x: 0, y: 0, width, height };
    }
  } catch {
    // use defaults
  }
  let state: ChromeWindowDescriptor['state'] = 'normal';
  try {
    if (typeof win.isFullScreen === 'function' && win.isFullScreen()) state = 'fullscreen';
    else if (typeof win.isMaximized === 'function' && win.isMaximized()) state = 'maximized';
    else if (typeof win.isMinimized === 'function' && win.isMinimized()) state = 'minimized';
  } catch {
    state = 'normal';
  }
  return {
    id: typeof win.id === 'number' && win.id > 0 ? win.id : 1,
    focused: typeof win.isFocused === 'function' ? win.isFocused() : true,
    top: bounds.y,
    left: bounds.x,
    width: bounds.width,
    height: bounds.height,
    incognito: false,
    type: 'normal',
    state,
    alwaysOnTop: typeof win.isAlwaysOnTop === 'function' ? win.isAlwaysOnTop() : false,
  };
}

function resolveExtensionRelativeUrl(rawUrl: string, extensionId: string): string {
  if (!rawUrl) return 'about:blank';
  if (/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(rawUrl)) {
    return rawUrl;
  }
  const cleaned = rawUrl.replace(/^\/+/, '');
  return `chrome-extension://${extensionId}/${cleaned}`;
}

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return {};
}
