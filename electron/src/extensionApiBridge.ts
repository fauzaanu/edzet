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

export const TAB_GROUP_ID_NONE = -1;

export type ChromeTabGroupColor =
  | 'grey'
  | 'blue'
  | 'red'
  | 'yellow'
  | 'green'
  | 'pink'
  | 'purple'
  | 'cyan'
  | 'orange';

const VALID_TAB_GROUP_COLORS = new Set<string>([
  'grey',
  'blue',
  'red',
  'yellow',
  'green',
  'pink',
  'purple',
  'cyan',
  'orange',
]);

export interface ChromeTabGroupDescriptor {
  id: number;
  collapsed: boolean;
  color: ChromeTabGroupColor;
  title?: string;
  windowId: number;
  shared?: boolean;
}

export interface ChromeCookieDescriptor {
  name: string;
  value: string;
  domain: string;
  hostOnly: boolean;
  path: string;
  secure: boolean;
  httpOnly: boolean;
  sameSite: 'no_restriction' | 'lax' | 'strict' | 'unspecified';
  session: boolean;
  expirationDate?: number;
  storeId: string;
}

export interface ChromeSidePanelOptions {
  tabId?: number;
  path?: string;
  enabled?: boolean;
}

export interface ChromeTabDescriptor {
  id: number;
  index: number;
  windowId: number;
  groupId?: number;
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

export interface CompiledPatternHostMatcher {
  readonly kind: 'pattern';
  readonly scheme: string;
  readonly hostKind: 'any' | 'exact' | 'subdomain';
  readonly host: string;
  readonly dotSuffix: string;
  readonly pathKind: 'any' | 'exact' | 'prefix' | 'regex';
  readonly pathValue: string;
  readonly pathRegex?: RegExp;
}

export interface CompiledLiteralHostMatcher {
  readonly kind: 'literal';
  readonly literal: string;
}

export type CompiledHostMatcher = CompiledPatternHostMatcher | CompiledLiteralHostMatcher;

export interface CompiledHostPermissions {
  // True when <all_urls> or *://*/* grants unrestricted HTTP/HTTPS access (O(1) cookie fast path).
  readonly hasAllUrls: boolean;
  // True specifically when <all_urls> is present (also matches file/ftp/chrome-extension URLs).
  readonly hasLiteralAllUrls: boolean;
  readonly matchers: readonly CompiledHostMatcher[];
}

export interface ExtensionPermissionsSnapshotLike {
  readonly permissions: readonly string[];
  readonly hostPermissions: readonly string[];
  readonly permissionSet?: ReadonlySet<string>;
  readonly compiledHostMatcher?: CompiledHostPermissions;
}

export interface ChromeExtensionApiBridgeHost {
  listManagedTabs: () => ChromeTabDescriptor[];
  getHostWindowDescriptor: () => ChromeWindowDescriptor;
  createTab?: (url: string, active: boolean) => Promise<ChromeTabDescriptor | null>;
  updateTab?: (
    tabId: number,
    props: { url?: string; active?: boolean; muted?: boolean },
  ) => Promise<ChromeTabDescriptor | null>;
  reloadTab?: (tabId: number, bypassCache: boolean) => Promise<void>;
  removeTabs?: (tabIds: number[]) => Promise<void>;
  captureVisibleTab?: (options?: { format?: string; quality?: number }) => Promise<string>;
  openSidePanelOrPopup?: (extensionId: string, path?: string) => Promise<void>;
  getExtensionCommands?: (
    extensionRuntimeId: string,
  ) => ReadonlyArray<{ name: string; description: string; shortcut: string }>;
  getExtensionPermissions?: (
    extensionRuntimeId: string,
  ) => ExtensionPermissionsSnapshotLike;
  getExtensionSidePanelDefaultPath?: (extensionRuntimeId: string) => string | undefined;
  getSessionForExtension?: (extensionRuntimeId: string) => Session | null;
  isAllowedExtensionUrl: (rawUrl: string) => boolean;
  isManagedBrowserSession: (ses: Session | null | undefined) => boolean;
  isHeadlessTest?: boolean;
}

export interface ExtensionApiCallerContext {
  extensionId: string;
  senderWebContentsId?: number;
  sourceUrl?: string;
  session?: Session;
}

const PRELOAD_REGISTERED_SESSIONS = new WeakSet<Session>();
const REGISTERED_WORKERS = new WeakSet<ServiceWorkerMain>();
const MATCH_PATTERN_RE = /^(\*|https?|file|ftp|chrome-extension):\/\/([^/]*)(\/.*)$/i;
const ALL_URLS_SCHEME_RE = /^(https?|file|ftp|chrome-extension):\/\//i;
const HTTP_HTTPS_SCHEME_RE = /^https?:\/\//i;

const EMPTY_COMPILED_HOST_PERMISSIONS: CompiledHostPermissions = Object.freeze({
  hasAllUrls: false,
  hasLiteralAllUrls: false,
  matchers: Object.freeze([]),
});

/**
 * Pre-compiles Chrome MV3 `host_permissions` match patterns once so hot-path
 * cookie and URL permission checks run with zero per-cookie `new URL()` or
 * `new RegExp()` allocations.
 */
export function compileHostPermissions(
  hostPermissions: readonly string[],
): CompiledHostPermissions {
  if (!Array.isArray(hostPermissions) || hostPermissions.length === 0) {
    return EMPTY_COMPILED_HOST_PERMISSIONS;
  }

  let hasAllUrls = false;
  let hasLiteralAllUrls = false;
  const matchers: CompiledHostMatcher[] = [];

  for (let i = 0; i < hostPermissions.length; i++) {
    const pat = String(hostPermissions[i] ?? '').trim();
    if (!pat) continue;
    if (pat === '<all_urls>') {
      hasAllUrls = true;
      hasLiteralAllUrls = true;
      continue;
    }

    const match = MATCH_PATTERN_RE.exec(pat);
    if (!match) {
      matchers.push(Object.freeze({ kind: 'literal' as const, literal: pat }));
      continue;
    }

    const scheme = match[1].toLowerCase();
    const rawHost = match[2].toLowerCase();
    const rawPath = match[3];

    let hostKind: 'any' | 'exact' | 'subdomain';
    let host = '';
    let dotSuffix = '';
    if (rawHost === '*') {
      hostKind = 'any';
    } else if (rawHost.startsWith('*.')) {
      const suffix = rawHost.slice(2);
      if (!suffix) {
        // Invalid wildcard host "*." without a domain suffix.
        continue;
      }
      hostKind = 'subdomain';
      host = suffix;
      dotSuffix = `.${suffix}`;
    } else {
      hostKind = 'exact';
      host = rawHost;
    }

    let pathKind: 'any' | 'exact' | 'prefix' | 'regex';
    let pathValue = '';
    let pathRegex: RegExp | undefined;
    const firstStar = rawPath.indexOf('*');
    if (rawPath === '/*') {
      pathKind = 'any';
    } else if (firstStar === -1) {
      pathKind = 'exact';
      pathValue = rawPath;
    } else if (firstStar === rawPath.length - 1) {
      pathKind = 'prefix';
      pathValue = rawPath.slice(0, -1);
    } else {
      pathKind = 'regex';
      const escapedPath = rawPath
        .replace(/[.+?^${}()|[\]\\]/g, '\\$&')
        .replace(/\*/g, '.*');
      pathRegex = new RegExp(`^${escapedPath}$`);
    }

    if (scheme === '*' && hostKind === 'any' && pathKind === 'any') {
      hasAllUrls = true;
    }

    matchers.push(
      Object.freeze({
        kind: 'pattern' as const,
        scheme,
        hostKind,
        host,
        dotSuffix,
        pathKind,
        pathValue,
        ...(pathRegex ? { pathRegex } : {}),
      }),
    );
  }

  return Object.freeze({
    hasAllUrls,
    hasLiteralAllUrls,
    matchers: Object.freeze(matchers),
  });
}

function matchesCompiledPath(m: CompiledPatternHostMatcher, candidatePath: string): boolean {
  switch (m.pathKind) {
    case 'any':
      return candidatePath.charCodeAt(0) === 47; // '/'
    case 'prefix':
      return candidatePath.startsWith(m.pathValue);
    case 'exact':
      return candidatePath === m.pathValue;
    case 'regex':
      return m.pathRegex ? m.pathRegex.test(candidatePath) : false;
  }
}

function normalizeCookieDomain(domain: string): string {
  const trimmed = String(domain ?? '').trim().toLowerCase();
  return trimmed.charCodeAt(0) === 46 ? trimmed.slice(1) : trimmed; // strip leading '.'
}

/**
 * Matches a cookie `{ domain, path, secure }` directly against pre-compiled
 * host permissions with zero `new URL()` and zero `new RegExp()` allocations.
 *
 * Chrome MV3 cookie security semantics:
 * - `secure: true` cookies are only accessible via `https://`, `*://`, or `<all_urls>`.
 * - `secure: false` cookies are accessible via `http://`, `https://`, `*://`, or `<all_urls>`.
 * - Leading-dot cookie domains (`.facebook.com`) match `facebook.com` and `*.facebook.com`.
 */
export function cookieMatchesCompiledHostPermissions(
  domain: string,
  cookiePath: string,
  secure: boolean,
  compiled: CompiledHostPermissions,
): boolean {
  if (!compiled) return false;
  const cleanHost = normalizeCookieDomain(domain);
  if (!cleanHost) return false;

  if (compiled.hasAllUrls) {
    return true;
  }

  const matchers = compiled.matchers;
  if (matchers.length === 0) {
    return false;
  }

  const normalizedPath = cookiePath && cookiePath.charCodeAt(0) === 47 ? cookiePath : '/';

  for (let i = 0; i < matchers.length; i++) {
    const m = matchers[i];
    if (m.kind !== 'pattern') continue;

    if (secure) {
      if (m.scheme !== 'https' && m.scheme !== '*') continue;
    } else {
      if (m.scheme !== 'http' && m.scheme !== 'https' && m.scheme !== '*') continue;
    }

    if (m.hostKind === 'exact') {
      if (cleanHost !== m.host) continue;
    } else if (m.hostKind === 'subdomain') {
      if (cleanHost !== m.host && !cleanHost.endsWith(m.dotSuffix)) continue;
    }

    if (matchesCompiledPath(m, normalizedPath)) {
      return true;
    }
  }

  return false;
}

/**
 * Matches an explicit URL (e.g. for `cookies.get`/`set`/`remove`) against
 * pre-compiled host permissions.
 */
export function urlMatchesCompiledHostPermissions(
  rawUrl: string,
  compiled: CompiledHostPermissions,
): boolean {
  const url = String(rawUrl ?? '').trim();
  if (!url || !compiled) return false;
  if (compiled.hasLiteralAllUrls) {
    return ALL_URLS_SCHEME_RE.test(url);
  }
  if (compiled.hasAllUrls && HTTP_HTTPS_SCHEME_RE.test(url)) {
    return true;
  }
  const matchers = compiled.matchers;
  if (matchers.length === 0) {
    return false;
  }

  let parsedAttempted = false;
  let parsedOk = false;
  let urlScheme = '';
  let urlHost = '';
  let urlPath = '';

  for (let i = 0; i < matchers.length; i++) {
    const m = matchers[i];
    if (m.kind === 'literal') {
      if (m.literal === url) return true;
      continue;
    }
    if (!parsedAttempted) {
      parsedAttempted = true;
      try {
        const parsed = new URL(url);
        urlScheme = parsed.protocol.slice(0, -1).toLowerCase();
        urlHost = parsed.hostname.toLowerCase();
        urlPath = `${parsed.pathname}${parsed.search}`;
        parsedOk = true;
      } catch {
        parsedOk = false;
      }
    }
    if (!parsedOk) continue;

    if (m.scheme === '*') {
      if (urlScheme !== 'http' && urlScheme !== 'https') continue;
    } else if (m.scheme !== urlScheme) {
      continue;
    }

    if (m.hostKind === 'exact') {
      if (urlHost !== m.host) continue;
    } else if (m.hostKind === 'subdomain') {
      if (urlHost !== m.host && !urlHost.endsWith(m.dotSuffix)) continue;
    }

    if (matchesCompiledPath(m, urlPath)) {
      return true;
    }
  }

  return false;
}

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

const CHROME_EXT_SCHEME_PREFIX = 'chrome-extension://';
const CHROME_EXT_HOST_RE = /^[a-z0-9.-]+$/;

export function extractExtensionIdFromUrl(rawUrl: string): string {
  const trimmed = String(rawUrl ?? '').trim();
  if (trimmed.length <= CHROME_EXT_SCHEME_PREFIX.length) {
    return '';
  }
  if (trimmed.slice(0, CHROME_EXT_SCHEME_PREFIX.length).toLowerCase() !== CHROME_EXT_SCHEME_PREFIX) {
    return '';
  }
  let end = trimmed.length;
  for (let i = CHROME_EXT_SCHEME_PREFIX.length; i < trimmed.length; i++) {
    const ch = trimmed.charCodeAt(i);
    if (ch === 47 || ch === 63 || ch === 35 || ch === 58) {
      end = i;
      break;
    }
  }
  const host = trimmed.slice(CHROME_EXT_SCHEME_PREFIX.length, end).toLowerCase();
  return host && CHROME_EXT_HOST_RE.test(host) ? host : '';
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
  private readonly sidePanelDefaultOptionsByExt = new Map<string, ChromeSidePanelOptions>();
  private readonly sidePanelTabOptionsByExt = new Map<string, Map<number, ChromeSidePanelOptions>>();
  private readonly sidePanelBehaviorByExt = new Map<string, { openPanelOnActionClick: boolean }>();
  private readonly activeNotificationsByExt = new Map<string, Map<string, Notification | null>>();
  private readonly sessionStorageByExt = new Map<string, Map<string, unknown>>();
  private readonly tabGroups = new Map<number, ChromeTabGroupDescriptor>();
  private readonly tabIdToGroupId = new Map<number, number>();
  private readonly compiledHostPermissionsCache = new WeakMap<
    readonly string[],
    CompiledHostPermissions
  >();
  private readonly cookieSessionCleanup: Array<() => void> = [];
  private nextTabGroupId = 1;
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
          session: senderWc?.session,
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
        this.attachServiceWorker(worker, ses);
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

    // Forward session cookie changes strictly to extensions on managed sessions
    // that have declared "cookies" + matching host_permissions.
    if (ses.cookies && typeof ses.cookies.on === 'function') {
      const onCookieChanged = (
        _event: Electron.Event,
        cookie: Electron.Cookie,
        cause: string,
        removed: boolean,
      ) => {
        if (!this.host.isManagedBrowserSession(ses)) return;
        const candidateExtIds = this.collectActiveExtensionIds();
        if (candidateExtIds.size === 0) return;
        const rawDomain = String(cookie.domain ?? '');
        const rawPath = String(cookie.path ?? '/');
        const isSecure = Boolean(cookie.secure);
        let changeInfo: { removed: boolean; cookie: ChromeCookieDescriptor; cause: string } | null =
          null;
        for (const extId of candidateExtIds) {
          if (this.canExtensionAccessCookie(extId, rawDomain, rawPath, isSecure)) {
            if (!changeInfo) {
              changeInfo = {
                removed: Boolean(removed),
                cookie: toChromeCookieDescriptor(cookie),
                cause: mapElectronCookieCause(cause),
              };
            }
            this.broadcastEvent('cookies.onChanged', [changeInfo], extId);
          }
        }
      };
      ses.cookies.on('changed', onCookieChanged);
      this.cookieSessionCleanup.push(() => {
        try {
          ses.cookies.off('changed', onCookieChanged);
        } catch {
          // ignore teardown errors
        }
      });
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

  private attachServiceWorker(worker: ServiceWorkerMain, ses?: Session): void {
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
        ...(ses ? { session: ses } : {}),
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

  getEffectiveSidePanelOptions(
    extensionId: string,
    tabId?: number,
  ): { path?: string; enabled: boolean; tabId?: number } {
    const key = String(extensionId ?? '').trim().toLowerCase();
    const manifestDefault = this.host.getExtensionSidePanelDefaultPath?.(key);
    const globalOpts = this.sidePanelDefaultOptionsByExt.get(key);
    const tabOpts =
      typeof tabId === 'number' && Number.isFinite(tabId)
        ? this.sidePanelTabOptionsByExt.get(key)?.get(tabId)
        : undefined;

    const mergedPath =
      (typeof tabOpts?.path === 'string' && tabOpts.path.trim() ? tabOpts.path.trim() : undefined) ??
      (typeof globalOpts?.path === 'string' && globalOpts.path.trim()
        ? globalOpts.path.trim()
        : undefined) ??
      manifestDefault;

    let enabled: boolean;
    if (typeof tabOpts?.enabled === 'boolean') {
      enabled = tabOpts.enabled;
    } else if (typeof globalOpts?.enabled === 'boolean') {
      enabled = globalOpts.enabled;
    } else {
      enabled = Boolean(mergedPath);
    }

    return {
      ...(typeof tabId === 'number' && Number.isFinite(tabId) ? { tabId } : {}),
      ...(mergedPath ? { path: mergedPath } : {}),
      enabled,
    };
  }

  getSidePanelBehavior(extensionId: string): { openPanelOnActionClick: boolean } {
    const key = String(extensionId ?? '').trim().toLowerCase();
    return {
      openPanelOnActionClick: Boolean(
        this.sidePanelBehaviorByExt.get(key)?.openPanelOnActionClick,
      ),
    };
  }

  getTabGroupId(tabId: number): number {
    return this.tabIdToGroupId.get(tabId) ?? TAB_GROUP_ID_NONE;
  }

  handleTabRemoved(tabId: number, isWindowClosing = false): void {
    if (!Number.isFinite(tabId) || tabId <= 0) return;

    // Clean up per-tab sidePanel overrides.
    for (const tabMap of this.sidePanelTabOptionsByExt.values()) {
      tabMap.delete(tabId);
    }

    // Remove from virtual tab group and discard empty groups (Chrome semantics).
    const prevGroupId = this.tabIdToGroupId.get(tabId);
    if (prevGroupId !== undefined) {
      this.tabIdToGroupId.delete(tabId);
      this.pruneEmptyTabGroup(prevGroupId);
    }

    const hostWin = this.host.getHostWindowDescriptor();
    this.broadcastEvent('tabs.onRemoved', [
      tabId,
      { windowId: hostWin.id, isWindowClosing: Boolean(isWindowClosing) },
    ]);
  }

  handleTabsReparented(newWindowId: number, tabIds: number[]): void {
    if (!Number.isFinite(newWindowId) || newWindowId <= 0) return;
    const touchedGroups = new Set<number>();
    tabIds.forEach((tabId, index) => {
      const groupId = this.tabIdToGroupId.get(tabId);
      if (groupId !== undefined) {
        touchedGroups.add(groupId);
      }
      this.broadcastEvent('tabs.onAttached', [
        tabId,
        { newWindowId, newPosition: index },
      ]);
    });
    for (const groupId of touchedGroups) {
      const group = this.tabGroups.get(groupId);
      if (group && group.windowId !== newWindowId) {
        group.windowId = newWindowId;
        this.broadcastEvent('tabGroups.onUpdated', [{ ...group }]);
      }
    }
  }

  clearExtensionState(extensionId: string): void {
    const key = String(extensionId ?? '').trim().toLowerCase();
    if (!key) return;
    this.contextMenusByExt.delete(key);
    this.sidePanelDefaultOptionsByExt.delete(key);
    this.sidePanelTabOptionsByExt.delete(key);
    this.sidePanelBehaviorByExt.delete(key);
    this.sessionStorageByExt.delete(key);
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
    for (const dispose of this.cookieSessionCleanup.splice(0)) {
      try {
        dispose();
      } catch {
        // ignore
      }
    }
    this.activeWorkers.clear();
    this.activeExtensionWebContents.clear();
    this.contextMenusByExt.clear();
    this.sidePanelDefaultOptionsByExt.clear();
    this.sidePanelTabOptionsByExt.clear();
    this.sidePanelBehaviorByExt.clear();
    this.sessionStorageByExt.clear();
    this.tabGroups.clear();
    this.tabIdToGroupId.clear();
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
        const found = this.host.listManagedTabs().find((t) => t.id === tabId);
        return found ? this.enrichTabWithGroupId(found) : undefined;
      }

      case 'tabs.getCurrent': {
        if (caller.senderWebContentsId === undefined) return undefined;
        const found = this.host.listManagedTabs().find((t) => t.id === caller.senderWebContentsId);
        return found ? this.enrichTabWithGroupId(found) : undefined;
      }

      case 'tabs.create': {
        const rawUrl = typeof params.url === 'string' ? params.url.trim() : '';
        const resolvedUrl = resolveExtensionRelativeUrl(rawUrl, extId);
        const active = params.active === undefined ? true : Boolean(params.active);
        if (this.host.createTab) {
          const created = await this.host.createTab(resolvedUrl, active);
          if (created) return this.enrichTabWithGroupId(created);
        }
        const win = this.host.getHostWindowDescriptor();
        return {
          id: -1,
          index: this.host.listManagedTabs().length,
          windowId: win.id,
          groupId: TAB_GROUP_ID_NONE,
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
          const updated = await this.host.updateTab(tabId, { url, active, muted });
          return updated ? this.enrichTabWithGroupId(updated) : undefined;
        }
        const found = this.host.listManagedTabs().find((t) => t.id === tabId);
        return found ? this.enrichTabWithGroupId(found) : undefined;
      }

      case 'tabs.reload': {
        const reloadProps = asRecord(params.reloadProperties);
        let tabId = Number(params.tabId);
        if (!Number.isFinite(tabId)) {
          const activeTab = this.host.listManagedTabs().find((t) => t.active);
          tabId = activeTab?.id ?? -1;
        }
        if (tabId > 0 && this.host.reloadTab) {
          await this.host.reloadTab(tabId, Boolean(reloadProps.bypassCache));
        }
        return undefined;
      }

      case 'tabs.remove': {
        const rawIds = Array.isArray(params.tabIds) ? params.tabIds : [params.tabIds];
        const tabIds = rawIds.map((v) => Number(v)).filter((n) => Number.isFinite(n) && n > 0);
        if (tabIds.length > 0 && this.host.removeTabs) {
          await this.host.removeTabs(tabIds);
        }
        return undefined;
      }

      case 'tabs.group':
        return this.handleTabsGroup(params);

      case 'tabs.ungroup':
        return this.handleTabsUngroup(params);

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

      case 'tabGroups.get': {
        const groupId = Number(params.groupId);
        const group = Number.isFinite(groupId) ? this.tabGroups.get(groupId) : undefined;
        if (!group) {
          throw new Error(`No group with id: ${String(params.groupId)}.`);
        }
        return { ...group };
      }

      case 'tabGroups.query':
        return this.queryTabGroups(params);

      case 'tabGroups.update': {
        const groupId = Number(params.groupId);
        const group = Number.isFinite(groupId) ? this.tabGroups.get(groupId) : undefined;
        if (!group) {
          throw new Error(`No group with id: ${String(params.groupId)}.`);
        }
        const props = asRecord(params.updateProperties);
        if (typeof props.collapsed === 'boolean') {
          group.collapsed = props.collapsed;
        }
        if (typeof props.title === 'string') {
          group.title = props.title;
        }
        if (typeof props.color === 'string' && VALID_TAB_GROUP_COLORS.has(props.color)) {
          group.color = props.color as ChromeTabGroupColor;
        }
        const snapshot = { ...group };
        this.broadcastEvent('tabGroups.onUpdated', [snapshot]);
        return snapshot;
      }

      case 'tabGroups.move': {
        const groupId = Number(params.groupId);
        const group = Number.isFinite(groupId) ? this.tabGroups.get(groupId) : undefined;
        if (!group) {
          throw new Error(`No group with id: ${String(params.groupId)}.`);
        }
        const props = asRecord(params.moveProperties);
        if (typeof props.windowId === 'number' && Number.isFinite(props.windowId) && props.windowId > 0) {
          group.windowId = props.windowId;
        }
        const snapshot = { ...group };
        this.broadcastEvent('tabGroups.onMoved', [snapshot]);
        this.broadcastEvent('tabGroups.onUpdated', [snapshot]);
        return snapshot;
      }

      case 'cookies.get':
        return this.handleCookiesGet(extId, params, caller);

      case 'cookies.getAll':
        return this.handleCookiesGetAll(extId, params, caller);

      case 'cookies.set':
        return this.handleCookiesSet(extId, params, caller);

      case 'cookies.remove':
        return this.handleCookiesRemove(extId, params, caller);

      case 'cookies.getAllCookieStores':
        return this.handleCookiesGetAllStores(extId);

      case 'storage.session.get':
        return this.handleSessionStorageGet(extId, params.keys);

      case 'storage.session.set':
        return this.handleSessionStorageSet(extId, asRecord(params.items));

      case 'storage.session.remove':
        return this.handleSessionStorageRemove(extId, params.keys);

      case 'storage.session.clear':
        return this.handleSessionStorageClear(extId);

      case 'storage.session.getKeys': {
        const store = this.sessionStorageByExt.get(extId);
        return store ? Array.from(store.keys()) : [];
      }

      case 'storage.session.getBytesInUse':
        return this.handleSessionStorageGetBytesInUse(extId, params.keys);

      case 'storage.session.setAccessLevel':
        return undefined;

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
        const rawUrls: string[] = Array.isArray(params.url)
          ? params.url.map((u) => String(u ?? '').trim()).filter(Boolean)
          : typeof params.url === 'string' && params.url.trim()
            ? [params.url.trim()]
            : [];
        const focused = params.focused !== false;
        const createdTabs: ChromeTabDescriptor[] = [];
        if (this.host.createTab) {
          for (let i = 0; i < rawUrls.length; i++) {
            const resolved = resolveExtensionRelativeUrl(rawUrls[i], extId);
            const created = await this.host.createTab(resolved, focused && i === 0);
            if (created) {
              createdTabs.push(this.enrichTabWithGroupId(created));
            }
          }
        }
        const win = this.buildWindowWithTabs(true);
        const winType = params.type === 'popup' ? 'popup' : win.type;
        return {
          ...win,
          type: winType,
          focused,
          tabs: createdTabs.length > 0 ? createdTabs : win.tabs,
        };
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
        const tabId =
          typeof params.tabId === 'number' && Number.isFinite(params.tabId)
            ? params.tabId
            : undefined;
        const effective = this.getEffectiveSidePanelOptions(extId, tabId);
        if (!effective.enabled) {
          throw new Error('Side panel is disabled for this target.');
        }
        if (this.host.openSidePanelOrPopup) {
          await this.host.openSidePanelOrPopup(extId, effective.path);
        }
        return undefined;
      }

      case 'sidePanel.setOptions': {
        const tabId =
          typeof params.tabId === 'number' && Number.isFinite(params.tabId)
            ? params.tabId
            : undefined;
        const patch: ChromeSidePanelOptions = {};
        if (typeof params.path === 'string') {
          patch.path = params.path.trim();
        }
        if (typeof params.enabled === 'boolean') {
          patch.enabled = params.enabled;
        }
        if (tabId !== undefined) {
          let tabMap = this.sidePanelTabOptionsByExt.get(extId);
          if (!tabMap) {
            tabMap = new Map();
            this.sidePanelTabOptionsByExt.set(extId, tabMap);
          }
          const prev = tabMap.get(tabId) ?? {};
          tabMap.set(tabId, { ...prev, ...patch, tabId });
        } else {
          const prev = this.sidePanelDefaultOptionsByExt.get(extId) ?? {};
          this.sidePanelDefaultOptionsByExt.set(extId, { ...prev, ...patch });
        }
        return undefined;
      }

      case 'sidePanel.getOptions': {
        const tabId =
          typeof params.tabId === 'number' && Number.isFinite(params.tabId)
            ? params.tabId
            : undefined;
        return this.getEffectiveSidePanelOptions(extId, tabId);
      }

      case 'sidePanel.setPanelBehavior': {
        const prev = this.sidePanelBehaviorByExt.get(extId) ?? {
          openPanelOnActionClick: false,
        };
        const nextOpen =
          typeof params.openPanelOnActionClick === 'boolean'
            ? params.openPanelOnActionClick
            : prev.openPanelOnActionClick;
        this.sidePanelBehaviorByExt.set(extId, { openPanelOnActionClick: nextOpen });
        return undefined;
      }

      case 'sidePanel.getPanelBehavior': {
        return this.getSidePanelBehavior(extId);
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

  private enrichTabWithGroupId(tab: ChromeTabDescriptor): ChromeTabDescriptor {
    return {
      ...tab,
      groupId: this.tabIdToGroupId.get(tab.id) ?? TAB_GROUP_ID_NONE,
    };
  }

  private buildWindowWithTabs(populate: boolean): ChromeWindowDescriptor {
    const win = this.host.getHostWindowDescriptor();
    if (populate) {
      return {
        ...win,
        tabs: this.host.listManagedTabs().map((t) => this.enrichTabWithGroupId(t)),
      };
    }
    return { ...win };
  }

  private queryTabs(queryInfo: Record<string, unknown>): ChromeTabDescriptor[] {
    const tabs = this.host.listManagedTabs().map((t) => this.enrichTabWithGroupId(t));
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
      if (typeof queryInfo.groupId === 'number' && tab.groupId !== queryInfo.groupId) {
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

  private handleTabsGroup(params: Record<string, unknown>): number {
    const rawIds = Array.isArray(params.tabIds) ? params.tabIds : [params.tabIds];
    const tabIds = Array.from(
      new Set(rawIds.map((v) => Number(v)).filter((n) => Number.isFinite(n) && n > 0)),
    );
    if (tabIds.length === 0) {
      throw new Error('tabs.group requires at least one valid tabId.');
    }

    const managedTabs = this.host.listManagedTabs();
    const tabsById = new Map(managedTabs.map((t) => [t.id, t]));
    const hostWin = this.host.getHostWindowDescriptor();

    const requestedGroupId =
      typeof params.groupId === 'number' && Number.isFinite(params.groupId)
        ? params.groupId
        : undefined;

    let targetGroup: ChromeTabGroupDescriptor;
    let isNewGroup = false;

    if (requestedGroupId !== undefined) {
      const existing = this.tabGroups.get(requestedGroupId);
      if (!existing) {
        throw new Error(`No group with id: ${requestedGroupId}.`);
      }
      for (const tabId of tabIds) {
        const tab = tabsById.get(tabId);
        if (tab && tab.windowId !== existing.windowId) {
          throw new Error('Tabs cannot be added to a group in a different window.');
        }
      }
      targetGroup = existing;
    } else {
      const createProps = asRecord(params.createProperties);
      const firstTab = tabsById.get(tabIds[0]);
      const windowId =
        typeof createProps.windowId === 'number' &&
        Number.isFinite(createProps.windowId) &&
        createProps.windowId > 0
          ? createProps.windowId
          : firstTab?.windowId ?? hostWin.id;
      targetGroup = {
        id: this.nextTabGroupId++,
        collapsed: false,
        color: 'grey',
        title: '',
        windowId,
      };
      this.tabGroups.set(targetGroup.id, targetGroup);
      isNewGroup = true;
    }

    const emptiedCandidates = new Set<number>();
    for (const tabId of tabIds) {
      const prevGroupId = this.tabIdToGroupId.get(tabId);
      if (prevGroupId !== undefined && prevGroupId !== targetGroup.id) {
        emptiedCandidates.add(prevGroupId);
      }
      this.tabIdToGroupId.set(tabId, targetGroup.id);
    }

    for (const oldGroupId of emptiedCandidates) {
      this.pruneEmptyTabGroup(oldGroupId);
    }

    if (isNewGroup) {
      this.broadcastEvent('tabGroups.onCreated', [{ ...targetGroup }]);
    } else {
      this.broadcastEvent('tabGroups.onUpdated', [{ ...targetGroup }]);
    }

    for (const tabId of tabIds) {
      const tab = tabsById.get(tabId);
      if (tab) {
        const enriched = this.enrichTabWithGroupId(tab);
        this.broadcastEvent('tabs.onUpdated', [tabId, { groupId: targetGroup.id }, enriched]);
      }
    }

    return targetGroup.id;
  }

  private handleTabsUngroup(params: Record<string, unknown>): undefined {
    const rawIds = Array.isArray(params.tabIds) ? params.tabIds : [params.tabIds];
    const tabIds = Array.from(
      new Set(rawIds.map((v) => Number(v)).filter((n) => Number.isFinite(n) && n > 0)),
    );
    const managedTabs = this.host.listManagedTabs();
    const tabsById = new Map(managedTabs.map((t) => [t.id, t]));
    const emptiedCandidates = new Set<number>();

    for (const tabId of tabIds) {
      const prevGroupId = this.tabIdToGroupId.get(tabId);
      if (prevGroupId !== undefined) {
        this.tabIdToGroupId.delete(tabId);
        emptiedCandidates.add(prevGroupId);
        const tab = tabsById.get(tabId);
        if (tab) {
          this.broadcastEvent('tabs.onUpdated', [
            tabId,
            { groupId: TAB_GROUP_ID_NONE },
            this.enrichTabWithGroupId(tab),
          ]);
        }
      }
    }

    for (const oldGroupId of emptiedCandidates) {
      this.pruneEmptyTabGroup(oldGroupId);
    }

    return undefined;
  }

  private pruneEmptyTabGroup(groupId: number): void {
    const group = this.tabGroups.get(groupId);
    if (!group) return;
    for (const assignedGroupId of this.tabIdToGroupId.values()) {
      if (assignedGroupId === groupId) {
        return;
      }
    }
    this.tabGroups.delete(groupId);
    this.broadcastEvent('tabGroups.onRemoved', [{ ...group }]);
  }

  private queryTabGroups(queryInfo: Record<string, unknown>): ChromeTabGroupDescriptor[] {
    const hostWin = this.host.getHostWindowDescriptor();
    const out: ChromeTabGroupDescriptor[] = [];
    for (const group of this.tabGroups.values()) {
      if (typeof queryInfo.collapsed === 'boolean' && group.collapsed !== queryInfo.collapsed) {
        continue;
      }
      if (typeof queryInfo.color === 'string' && group.color !== queryInfo.color) {
        continue;
      }
      if (typeof queryInfo.title === 'string' && (group.title ?? '') !== queryInfo.title) {
        continue;
      }
      if (typeof queryInfo.shared === 'boolean' && Boolean(group.shared) !== queryInfo.shared) {
        continue;
      }
      if (typeof queryInfo.windowId === 'number') {
        const targetWinId = queryInfo.windowId === -2 ? hostWin.id : queryInfo.windowId;
        if (group.windowId !== targetWinId) continue;
      }
      out.push({ ...group });
    }
    return out;
  }

  // -------------------------------------------------------------------------
  // chrome.cookies (strictly scoped to caller's isolated persist:edzet-* session)
  // -------------------------------------------------------------------------

  private resolveCompiledHostPermissions(
    perms: ExtensionPermissionsSnapshotLike,
  ): CompiledHostPermissions {
    if (perms.compiledHostMatcher) {
      return perms.compiledHostMatcher;
    }
    const hostPerms = perms.hostPermissions;
    if (!Array.isArray(hostPerms) || hostPerms.length === 0) {
      return EMPTY_COMPILED_HOST_PERMISSIONS;
    }
    const cached = this.compiledHostPermissionsCache.get(hostPerms);
    if (cached) {
      return cached;
    }
    const compiled = compileHostPermissions(hostPerms);
    this.compiledHostPermissionsCache.set(hostPerms, compiled);
    return compiled;
  }

  private requireCookiesSession(
    extId: string,
    caller: ExtensionApiCallerContext,
  ): { ses: Session; compiledHostPermissions: CompiledHostPermissions } {
    const perms = this.host.getExtensionPermissions?.(extId);
    if (!hasCookiesPermission(perms)) {
      throw new Error('Extension does not have the "cookies" permission.');
    }
    const ses = caller.session ?? this.host.getSessionForExtension?.(extId) ?? null;
    if (!ses || !this.host.isManagedBrowserSession(ses)) {
      throw new Error('Cookies API is only available on isolated Edzet browser sessions.');
    }
    return {
      ses,
      compiledHostPermissions: this.resolveCompiledHostPermissions(perms!),
    };
  }

  private canExtensionAccessCookie(
    extId: string,
    domain: string,
    cookiePath: string,
    secure = false,
  ): boolean {
    const perms = this.host.getExtensionPermissions?.(extId);
    if (!hasCookiesPermission(perms)) {
      return false;
    }
    return cookieMatchesCompiledHostPermissions(
      domain,
      cookiePath,
      secure,
      this.resolveCompiledHostPermissions(perms!),
    );
  }

  private collectActiveExtensionIds(): Set<string> {
    const ids = new Set<string>();
    for (const worker of this.activeWorkers) {
      const id = extractExtensionIdFromUrl(worker.scope);
      if (id) ids.add(id);
    }
    for (const wc of this.activeExtensionWebContents) {
      if (wc.isDestroyed()) continue;
      try {
        const id = extractExtensionIdFromUrl(wc.getURL());
        if (id) ids.add(id);
      } catch {
        // ignore
      }
    }
    return ids;
  }

  private async handleCookiesGet(
    extId: string,
    params: Record<string, unknown>,
    caller: ExtensionApiCallerContext,
  ): Promise<ChromeCookieDescriptor | null> {
    const { ses, compiledHostPermissions } = this.requireCookiesSession(extId, caller);
    const url = typeof params.url === 'string' ? params.url.trim() : '';
    const name = typeof params.name === 'string' ? params.name : '';
    if (!url || !name) {
      throw new Error('cookies.get requires url and name.');
    }
    if (!urlMatchesCompiledHostPermissions(url, compiledHostPermissions)) {
      throw new Error(`No host permissions for cookies at URL: ${url}`);
    }
    if (typeof params.storeId === 'string' && params.storeId && params.storeId !== '0') {
      return null;
    }
    const found = await ses.cookies.get({ url, name });
    if (!Array.isArray(found) || found.length === 0) {
      return null;
    }
    return toChromeCookieDescriptor(found[0]);
  }

  private async handleCookiesGetAll(
    extId: string,
    params: Record<string, unknown>,
    caller: ExtensionApiCallerContext,
  ): Promise<ChromeCookieDescriptor[]> {
    const { ses, compiledHostPermissions } = this.requireCookiesSession(extId, caller);
    if (typeof params.storeId === 'string' && params.storeId && params.storeId !== '0') {
      return [];
    }
    const url = typeof params.url === 'string' ? params.url.trim() : '';
    if (url && !urlMatchesCompiledHostPermissions(url, compiledHostPermissions)) {
      return [];
    }

    const filter: Electron.CookiesGetFilter = {};
    if (url) filter.url = url;
    if (typeof params.name === 'string') filter.name = params.name;
    if (typeof params.path === 'string') filter.path = params.path;
    if (typeof params.secure === 'boolean') filter.secure = params.secure;
    if (typeof params.session === 'boolean') filter.session = params.session;
    // Perform Chrome-spec domain matching ourselves below so `domain: "facebook.com"`
    // reliably matches `facebook.com`, `.facebook.com`, and subdomains like `www.facebook.com`.

    const rawCookies = await ses.cookies.get(filter);
    const domainFilter =
      typeof params.domain === 'string' ? normalizeCookieDomain(params.domain) : '';
    const dotDomainFilter = domainFilter ? `.${domainFilter}` : '';

    const out: ChromeCookieDescriptor[] = [];
    for (let i = 0; i < rawCookies.length; i++) {
      const c = rawCookies[i];
      const rawDomain = String(c.domain ?? '');
      if (domainFilter) {
        const cleanCookie = normalizeCookieDomain(rawDomain);
        if (
          !cleanCookie ||
          (cleanCookie !== domainFilter && !cleanCookie.endsWith(dotDomainFilter))
        ) {
          continue;
        }
      }
      const rawPath = String(c.path ?? '/');
      const isSecure = Boolean(c.secure);
      if (
        !cookieMatchesCompiledHostPermissions(
          rawDomain,
          rawPath,
          isSecure,
          compiledHostPermissions,
        )
      ) {
        continue;
      }
      out.push(toChromeCookieDescriptor(c));
    }
    return out;
  }

  private async handleCookiesSet(
    extId: string,
    params: Record<string, unknown>,
    caller: ExtensionApiCallerContext,
  ): Promise<ChromeCookieDescriptor | null> {
    const { ses, compiledHostPermissions } = this.requireCookiesSession(extId, caller);
    const url = typeof params.url === 'string' ? params.url.trim() : '';
    if (!url) {
      throw new Error('cookies.set requires url.');
    }
    if (!urlMatchesCompiledHostPermissions(url, compiledHostPermissions)) {
      throw new Error(`No host permissions for cookies at URL: ${url}`);
    }
    const name = typeof params.name === 'string' ? params.name : '';
    const details: Electron.CookiesSetDetails = {
      url,
      ...(name ? { name } : {}),
      ...(typeof params.value === 'string' ? { value: params.value } : {}),
      ...(typeof params.domain === 'string' ? { domain: params.domain } : {}),
      ...(typeof params.path === 'string' ? { path: params.path } : {}),
      ...(typeof params.secure === 'boolean' ? { secure: params.secure } : {}),
      ...(typeof params.httpOnly === 'boolean' ? { httpOnly: params.httpOnly } : {}),
      ...(typeof params.expirationDate === 'number'
        ? { expirationDate: params.expirationDate }
        : {}),
      ...(typeof params.sameSite === 'string'
        ? { sameSite: mapChromeSameSiteToElectron(params.sameSite) }
        : {}),
    };
    await ses.cookies.set(details);
    const found = await ses.cookies.get({ url, ...(name ? { name } : {}) });
    return Array.isArray(found) && found.length > 0 ? toChromeCookieDescriptor(found[0]) : null;
  }

  private async handleCookiesRemove(
    extId: string,
    params: Record<string, unknown>,
    caller: ExtensionApiCallerContext,
  ): Promise<{ url: string; name: string; storeId: string } | null> {
    const { ses, compiledHostPermissions } = this.requireCookiesSession(extId, caller);
    const url = typeof params.url === 'string' ? params.url.trim() : '';
    const name = typeof params.name === 'string' ? params.name : '';
    if (!url || !name) {
      throw new Error('cookies.remove requires url and name.');
    }
    if (!urlMatchesCompiledHostPermissions(url, compiledHostPermissions)) {
      throw new Error(`No host permissions for cookies at URL: ${url}`);
    }
    if (typeof params.storeId === 'string' && params.storeId && params.storeId !== '0') {
      return null;
    }
    await ses.cookies.remove(url, name);
    return {
      url,
      name,
      storeId: typeof params.storeId === 'string' && params.storeId ? params.storeId : '0',
    };
  }

  private handleCookiesGetAllStores(
    extId: string,
  ): Array<{ id: string; tabIds: number[] }> {
    const perms = this.host.getExtensionPermissions?.(extId);
    if (!hasCookiesPermission(perms)) {
      throw new Error('Extension does not have the "cookies" permission.');
    }
    return [
      {
        id: '0',
        tabIds: this.host.listManagedTabs().map((t) => t.id),
      },
    ];
  }

  // -------------------------------------------------------------------------
  // chrome.storage.session (in-memory per-extension fallback)
  // -------------------------------------------------------------------------

  private getOrCreateSessionStore(extId: string): Map<string, unknown> {
    let store = this.sessionStorageByExt.get(extId);
    if (!store) {
      store = new Map();
      this.sessionStorageByExt.set(extId, store);
    }
    return store;
  }

  private handleSessionStorageGet(
    extId: string,
    keys: unknown,
  ): Record<string, unknown> {
    const store = this.sessionStorageByExt.get(extId);
    const out: Record<string, unknown> = {};
    if (keys === null || keys === undefined) {
      if (store) {
        for (const [k, v] of store.entries()) {
          out[k] = cloneStorageValue(v);
        }
      }
      return out;
    }
    if (typeof keys === 'string') {
      if (store && store.has(keys)) {
        out[keys] = cloneStorageValue(store.get(keys));
      }
      return out;
    }
    if (Array.isArray(keys)) {
      for (const rawKey of keys) {
        const k = String(rawKey);
        if (store && store.has(k)) {
          out[k] = cloneStorageValue(store.get(k));
        }
      }
      return out;
    }
    if (typeof keys === 'object') {
      const defaults = keys as Record<string, unknown>;
      for (const [k, defaultVal] of Object.entries(defaults)) {
        if (store && store.has(k)) {
          out[k] = cloneStorageValue(store.get(k));
        } else {
          out[k] = cloneStorageValue(defaultVal);
        }
      }
    }
    return out;
  }

  private handleSessionStorageSet(
    extId: string,
    items: Record<string, unknown>,
  ): undefined {
    const store = this.getOrCreateSessionStore(extId);
    const changes: Record<string, { oldValue?: unknown; newValue?: unknown }> = {};
    let changed = false;
    for (const [k, rawVal] of Object.entries(items)) {
      if (rawVal === undefined) continue;
      const nextVal = cloneStorageValue(rawVal);
      const hadPrev = store.has(k);
      const prevVal = hadPrev ? store.get(k) : undefined;
      store.set(k, nextVal);
      changes[k] = {
        ...(hadPrev ? { oldValue: cloneStorageValue(prevVal) } : {}),
        newValue: cloneStorageValue(nextVal),
      };
      changed = true;
    }
    if (changed) {
      this.broadcastEvent('storage.session.onChanged', [changes], extId);
      this.broadcastEvent('storage.onChanged', [changes, 'session'], extId);
    }
    return undefined;
  }

  private handleSessionStorageRemove(extId: string, rawKeys: unknown): undefined {
    const store = this.sessionStorageByExt.get(extId);
    if (!store) return undefined;
    const keys =
      typeof rawKeys === 'string'
        ? [rawKeys]
        : Array.isArray(rawKeys)
          ? rawKeys.map(String)
          : [];
    const changes: Record<string, { oldValue?: unknown }> = {};
    let changed = false;
    for (const k of keys) {
      if (store.has(k)) {
        changes[k] = { oldValue: cloneStorageValue(store.get(k)) };
        store.delete(k);
        changed = true;
      }
    }
    if (changed) {
      this.broadcastEvent('storage.session.onChanged', [changes], extId);
      this.broadcastEvent('storage.onChanged', [changes, 'session'], extId);
    }
    return undefined;
  }

  private handleSessionStorageClear(extId: string): undefined {
    const store = this.sessionStorageByExt.get(extId);
    if (!store || store.size === 0) return undefined;
    const changes: Record<string, { oldValue?: unknown }> = {};
    for (const [k, v] of store.entries()) {
      changes[k] = { oldValue: cloneStorageValue(v) };
    }
    store.clear();
    this.broadcastEvent('storage.session.onChanged', [changes], extId);
    this.broadcastEvent('storage.onChanged', [changes, 'session'], extId);
    return undefined;
  }

  private handleSessionStorageGetBytesInUse(extId: string, keys: unknown): number {
    const selected = this.handleSessionStorageGet(extId, keys);
    let bytes = 0;
    for (const [k, v] of Object.entries(selected)) {
      bytes += Buffer.byteLength(k, 'utf8') + Buffer.byteLength(JSON.stringify(v) ?? '', 'utf8');
    }
    return bytes;
  }
}

function hasCookiesPermission(perms: ExtensionPermissionsSnapshotLike | undefined): boolean {
  if (!perms) return false;
  if (perms.permissionSet) {
    return perms.permissionSet.has('cookies');
  }
  return Array.isArray(perms.permissions) && perms.permissions.includes('cookies');
}

export function chromeCookieDomainMatches(cookieDomain: string, filterDomain: string): boolean {
  const cleanCookie = normalizeCookieDomain(cookieDomain);
  const cleanFilter = normalizeCookieDomain(filterDomain);
  if (!cleanCookie || !cleanFilter) return false;
  return cleanCookie === cleanFilter || cleanCookie.endsWith(`.${cleanFilter}`);
}

function toChromeCookieDescriptor(cookie: Electron.Cookie): ChromeCookieDescriptor {
  return {
    name: String(cookie.name ?? ''),
    value: String(cookie.value ?? ''),
    domain: String(cookie.domain ?? ''),
    hostOnly: Boolean(cookie.hostOnly),
    path: String(cookie.path ?? '/'),
    secure: Boolean(cookie.secure),
    httpOnly: Boolean(cookie.httpOnly),
    sameSite: mapElectronSameSiteToChrome(cookie.sameSite),
    session: Boolean(cookie.session),
    ...(typeof cookie.expirationDate === 'number' && Number.isFinite(cookie.expirationDate)
      ? { expirationDate: cookie.expirationDate }
      : {}),
    storeId: '0',
  };
}

function mapElectronSameSiteToChrome(
  sameSite: string | undefined,
): ChromeCookieDescriptor['sameSite'] {
  switch (sameSite) {
    case 'no_restriction':
    case 'lax':
    case 'strict':
      return sameSite;
    default:
      return 'unspecified';
  }
}

function mapChromeSameSiteToElectron(
  sameSite: string,
): 'unspecified' | 'no_restriction' | 'lax' | 'strict' {
  switch (sameSite) {
    case 'no_restriction':
    case 'lax':
    case 'strict':
      return sameSite;
    default:
      return 'unspecified';
  }
}

function mapElectronCookieCause(cause: string): string {
  switch (cause) {
    case 'explicit':
    case 'overwrite':
    case 'expired':
    case 'evicted':
    case 'expired-overwrite':
      return cause === 'expired-overwrite' ? 'expired_overwrite' : cause;
    default:
      return 'explicit';
  }
}

function cloneStorageValue<T>(value: T): T {
  if (value === null || value === undefined || typeof value !== 'object') {
    return value;
  }
  try {
    return JSON.parse(JSON.stringify(value)) as T;
  } catch {
    return value;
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
