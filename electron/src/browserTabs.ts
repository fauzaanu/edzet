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
  clipboard,
  session,
} from 'electron';
import { ShellBridge } from './shellBridge';
import {
  OriginPolicy,
  isLikelyOAuthUrl,
  isSensitiveAuthUrl,
  sanitizeProfilePartition,
} from './urlPolicy';
import {
  BrowserExtensionManager,
  buildChromeWebStoreBridgeScript,
  extractWebStoreExtensionId,
  isAllowedBrowserPartition,
  isChromeWebStoreUrl,
} from './browserExtensions';
import {
  ChromeExtensionApiBridge,
  ChromeTabDescriptor,
  describeElectronWindow,
} from './extensionApiBridge';
import {
  buildCleanBrowserUserAgent,
  buildMobileBrowserUserAgent,
  buildNativeElectronUserAgentFallback,
  buildTabletBrowserUserAgent,
  sanitizeRequestHeadersForBrowserTab,
} from './userAgent';
import {
  AiExtensionPopupState,
  Appearance,
  BrowserBubblesOverlayAction,
  BrowserBubblesOverlayState,
  BrowserExtensionSummary,
  BrowserViewportPreset,
  CdpCommandError,
  ExtensionPopupState,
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

export const EXTENSION_POPUP_TAB_ID_PREFIX = 'ext-popup-';

export function buildExtensionPopupTabId(extensionId: string): string {
  return `${EXTENSION_POPUP_TAB_ID_PREFIX}${String(extensionId ?? '').trim()}`;
}

export function isExtensionPopupTabId(tabId: string): boolean {
  return (
    typeof tabId === 'string' &&
    tabId.startsWith(EXTENSION_POPUP_TAB_ID_PREFIX) &&
    tabId.length > EXTENSION_POPUP_TAB_ID_PREFIX.length
  );
}

export function normalizeBrowserViewportPreset(raw: unknown): BrowserViewportPreset {
  const normalized = typeof raw === 'string' ? raw.trim().toLowerCase() : '';
  if (normalized === 'tablet' || normalized === 'mobile') {
    return normalized;
  }
  return 'desktop';
}

interface AppliedDeviceEmulationParams {
  screenPosition: 'desktop' | 'mobile';
  width: number;
  height: number;
  deviceScaleFactor: number;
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
  lastAppliedBounds?: Electron.Rectangle;
  visible: boolean;
  viewVisible: boolean;
  attachedToWindow: boolean;
  userFocusAuthorized: boolean;
  lastUserPointerDownAt: number;
  focusBounced: boolean;
  cdpInputInFlight: number;
  lastCdpInputEndedAt: number;
  cdpTemporaryFocus: boolean;
  cdpFocusLeaseTimer?: NodeJS.Timeout;
  cdpFocusEmulationActive: boolean;
  pendingFocusVerify?: NodeJS.Immediate;
  deviceEmulationEnabled: boolean;
  pendingDeviceEmulationSync: boolean;
  lastAppliedEmulation?: AppliedDeviceEmulationParams;
  pendingEmulationTimer?: NodeJS.Timeout;
  mobileUserAgentApplied: boolean;
  lastAppliedUserAgent?: string;
  cdpMessageListener?: (
    event: Electron.Event,
    method: string,
    params: unknown,
    sessionId: string,
  ) => void;
  cdpDetachListener?: (event: Electron.Event, reason: string) => void;
  cdpNewDocumentScriptIds: Set<string>;
  cdpBindingNames: Set<string>;
  lastFindQuery: string;
  pendingFind?: {
    requestId: number;
    resolve: (res: FindResult) => void;
    timer: NodeJS.Timeout;
  };
  cwsChannelPrefix: string;
  recordingTelemetryChannelPrefix: string;
  recordingTelemetryInjected: boolean;
  closed: boolean;
}

interface ManagedExtensionPopup {
  tabId: string;
  extensionId: string;
  name: string;
  title: string;
  iconDataUrl?: string;
  url: string;
  partition: string;
  view: WebContentsView;
  webContents: WebContents;
  bounds?: ViewportRect;
  lastAppliedBounds?: Electron.Rectangle;
  viewVisible: boolean;
  attachedToWindow: boolean;
  fallbackEmulationActive: boolean;
  cdpFocusEmulationActive: boolean;
  loaded: boolean;
  cdpMessageListener?: (
    event: Electron.Event,
    method: string,
    params: unknown,
    sessionId: string,
  ) => void;
  cdpDetachListener?: (event: Electron.Event, reason: string) => void;
  cdpNewDocumentScriptIds: Set<string>;
  cdpBindingNames: Set<string>;
  closed: boolean;
}

interface ManagedBubblesOverlay {
  view: WebContentsView;
  webContents: WebContents;
  url: string;
  bounds?: ViewportRect;
  lastAppliedBounds?: Electron.Rectangle;
  visible: boolean;
  viewVisible: boolean;
  attachedToWindow: boolean;
  ready: boolean;
  closed: boolean;
}

export interface BrowserTabManagerOptions {
  bridge: ShellBridge;
  getMainWindow: () => BrowserWindow | null;
  getAppUrl?: () => string;
  preloadPath?: string;
  originPolicy: OriginPolicy;
  isHeadlessTest: boolean;
  /** Unmodified native Electron UA captured before setting app.userAgentFallback. */
  nativeElectronUserAgent?: string;
  extensionManager?: BrowserExtensionManager;
  onExtensionPopupChanged?: (state: ExtensionPopupState) => void;
  onBubblesOverlayAction?: (action: BrowserBubblesOverlayAction) => void;
  /** Optional dependency injection hooks for headless unit tests. */
  createWebContentsView?: (options: Electron.WebContentsViewConstructorOptions) => WebContentsView;
  getSessionFromPartition?: (partition: string) => Session;
  moveDownloadFile?: (src: string, dest: string) => Promise<void>;
  now?: () => number;
  cdpFocusLeaseIdleMs?: number;
  resizeEmulationDebounceMs?: number;
}

const BEFORE_DOWNLOAD_TIMEOUT_MS = 4_000;
const FIND_IN_PAGE_TIMEOUT_MS = 1_500;
const CDP_SYNTHETIC_INPUT_COOLDOWN_MS = 80;
const CDP_FOCUS_LEASE_IDLE_MS = 250;
const RESIZE_EMULATION_DEBOUNCE_MS = 50;
const EXTENSION_POPUP_LOAD_WAIT_MS = 1_500;
const DEFAULT_EXTENSION_POPUP_FALLBACK_BOUNDS: Electron.Rectangle = {
  x: 0,
  y: 0,
  width: 380,
  height: 600,
};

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

const VALID_RECORDING_FOCUS_KINDS = new Set(['composer', 'form', 'dialog', 'media', 'card', 'page']);

/**
 * Builds the tiny, idempotent, read-only script injected strictly while
 * recording is active on non-auth http(s) webpage tabs (ZERO wc.debugger).
 * Reads ONLY bounding rectangles, tag/role names, and visual box styles —
 * never input values, text content, or credentials.
 */
export function buildRecordingFocusTelemetryScript(channelPrefix: string): string {
  const prefixJson = JSON.stringify(channelPrefix);
  return `(function(){
  var PREFIX = ${prefixJson};
  if (window.__edzetRecFocusPrefix === PREFIX && typeof window.__edzetRecFocusCleanup === 'function') {
    return;
  }
  if (typeof window.__edzetRecFocusCleanup === 'function') {
    try { window.__edzetRecFocusCleanup(); } catch (_) {}
  }
  var lastInputAt = 0;
  var inputTimer = null;
  var pendingInputTarget = null;
  var lastEmitKey = '';
  var lastEmitAt = 0;

  function emit(payload) {
    try {
      var now = Date.now();
      var key = payload.kind + '|' + payload.focusKind + '|' + (payload.containerRect ? payload.containerRect.map(function(n){return Math.round(n/6);}).join(',') : '');
      if (key === lastEmitKey && (now - lastEmitAt) < 250) return;
      lastEmitKey = key;
      lastEmitAt = now;
      console.debug(PREFIX + JSON.stringify(payload));
    } catch (_) {}
  }

  function isVisibleRect(r, vw, vh) {
    if (!r || r.width <= 0 || r.height <= 0) return false;
    if (r.right <= 0 || r.bottom <= 0 || r.left >= vw || r.top >= vh) return false;
    return true;
  }

  function isContainerSized(r, vw, vh) {
    if (!isVisibleRect(r, vw, vh)) return false;
    var minW = Math.min(260, vw * 0.55);
    return r.width >= minW && r.width <= vw * 0.94 && r.height >= 44 && r.height <= vh * 0.85;
  }

  function isEditableEl(el) {
    if (!el || el.nodeType !== 1) return false;
    var tag = (el.tagName || '').toLowerCase();
    if (tag === 'textarea') return true;
    if (tag === 'input') {
      var t = String(el.getAttribute('type') || 'text').toLowerCase();
      return t !== 'hidden' && t !== 'checkbox' && t !== 'radio' && t !== 'button' && t !== 'submit' && t !== 'reset' && t !== 'file';
    }
    var ce = el.getAttribute('contenteditable');
    return ce === '' || ce === 'true' || ce === 'plaintext-only' || el.isContentEditable === true;
  }

  function hasVisualCardChrome(el) {
    try {
      var cs = window.getComputedStyle(el);
      if (!cs) return false;
      if (cs.boxShadow && cs.boxShadow !== 'none') return true;
      var bw = parseFloat(cs.borderTopWidth || '0') + parseFloat(cs.borderBottomWidth || '0') + parseFloat(cs.borderLeftWidth || '0') + parseFloat(cs.borderRightWidth || '0');
      var bc = cs.borderTopColor || cs.borderColor || '';
      if (bw >= 1 && bc && bc !== 'transparent' && bc !== 'rgba(0, 0, 0, 0)') return true;
      var bg = cs.backgroundColor || '';
      var br = parseFloat(cs.borderRadius || '0');
      if (bg && bg !== 'transparent' && bg !== 'rgba(0, 0, 0, 0)') {
        var parentBg = el.parentElement ? (window.getComputedStyle(el.parentElement).backgroundColor || '') : '';
        if (bg !== parentBg || br >= 6) return true;
      }
    } catch (_) {}
    return false;
  }

  function classifyNode(node, targetEl, r) {
    var tag = (node.tagName || '').toLowerCase();
    var role = String(node.getAttribute('role') || '').toLowerCase();
    if (tag === 'dialog' || role === 'dialog' || role === 'alertdialog' || node.getAttribute('aria-modal') === 'true') {
      return { focusKind: 'dialog', label: role || tag };
    }
    if (tag === 'video' || tag === 'audio' || tag === 'canvas' || tag === 'figure') {
      return { focusKind: 'media', label: tag };
    }
    try {
      var mediaEl = node.querySelector && node.querySelector('video, canvas');
      if (mediaEl) {
        var mr = mediaEl.getBoundingClientRect();
        if (mr.width * mr.height >= r.width * r.height * 0.40) {
          return { focusKind: 'media', label: (mediaEl.tagName || 'media').toLowerCase() };
        }
      }
    } catch (_) {}
    var editable = isEditableEl(targetEl);
    var hasActionBtn = false;
    try {
      hasActionBtn = !!(node.querySelector && node.querySelector('button, [role="button"], input[type="submit"]'));
    } catch (_) {}
    if (editable && hasActionBtn && r.height <= 420) {
      return { focusKind: 'composer', label: role || tag };
    }
    if (tag === 'form' || role === 'search' || editable) {
      return { focusKind: 'form', label: role || tag };
    }
    return { focusKind: 'card', label: role || tag };
  }

  function findSemanticContainer(targetEl) {
    if (!targetEl || targetEl.nodeType !== 1) return null;
    var vw = window.innerWidth || document.documentElement.clientWidth || 0;
    var vh = window.innerHeight || document.documentElement.clientHeight || 0;
    if (vw <= 0 || vh <= 0) return null;

    var cur = targetEl;
    var bestSemantic = null;
    var bestVisual = null;
    var editable = isEditableEl(targetEl);

    for (var depth = 0; depth < 12 && cur && cur !== document.body && cur !== document.documentElement; depth++) {
      var r = cur.getBoundingClientRect();
      if (isContainerSized(r, vw, vh)) {
        var tag = (cur.tagName || '').toLowerCase();
        var role = String(cur.getAttribute('role') || '').toLowerCase();
        var isDialog = tag === 'dialog' || role === 'dialog' || role === 'alertdialog' || cur.getAttribute('aria-modal') === 'true';
        var isSemantic = isDialog || tag === 'form' || tag === 'article' || tag === 'section' || tag === 'aside' || tag === 'figure' || tag === 'video' || role === 'region' || role === 'search' || role === 'complementary';

        if (isDialog) {
          bestSemantic = cur;
          break;
        }
        if (editable) {
          var hasBtn = false;
          try { hasBtn = !!(cur.querySelector && cur.querySelector('button, [role="button"], input[type="submit"]')); } catch (_) {}
          if (hasBtn && (isSemantic || hasVisualCardChrome(cur))) {
            bestSemantic = cur;
            break;
          }
        }
        if (isSemantic && !bestSemantic) {
          bestSemantic = cur;
        } else if (!bestVisual && hasVisualCardChrome(cur)) {
          bestVisual = cur;
        }
      }
      cur = cur.parentElement;
    }

    var chosen = bestSemantic || bestVisual;
    if (!chosen && editable) {
      var trOnly = targetEl.getBoundingClientRect();
      if (isContainerSized(trOnly, vw, vh)) {
        chosen = targetEl;
      }
    }
    if (!chosen) return null;

    var cr = chosen.getBoundingClientRect();
    var tr = targetEl.getBoundingClientRect();
    var info = classifyNode(chosen, targetEl, cr);
    return {
      kind: 'focus',
      focusKind: info.focusKind,
      label: info.label,
      vw: vw,
      vh: vh,
      containerRect: [cr.left, cr.top, cr.width, cr.height],
      targetRect: isVisibleRect(tr, vw, vh) ? [tr.left, tr.top, tr.width, tr.height] : [cr.left, cr.top, cr.width, cr.height]
    };
  }

  function handleFocusOrClick(ev, isClick) {
    var target = ev && ev.target && ev.target.nodeType === 1 ? ev.target : null;
    if (!target) return;
    var res = findSemanticContainer(target);
    if (res) {
      emit(res);
    } else if (isClick) {
      emit({ kind: 'blur', focusKind: 'page', label: 'page' });
    }
  }

  function onFocusIn(ev) { handleFocusOrClick(ev, false); }
  function onClick(ev) { handleFocusOrClick(ev, true); }
  function onSubmit() {
    emit({ kind: 'blur', focusKind: 'page', label: 'submit' });
  }
  function onInput(ev) {
    var target = ev && ev.target && ev.target.nodeType === 1 ? ev.target : null;
    if (!target) return;
    var now = Date.now();
    if (now - lastInputAt >= 400) {
      lastInputAt = now;
      var res = findSemanticContainer(target);
      if (res) emit(res);
      return;
    }
    pendingInputTarget = target;
    if (!inputTimer) {
      inputTimer = setTimeout(function() {
        inputTimer = null;
        lastInputAt = Date.now();
        var t = pendingInputTarget;
        pendingInputTarget = null;
        if (t && t.isConnected) {
          var res = findSemanticContainer(t);
          if (res) emit(res);
        }
      }, 400);
    }
  }

  document.addEventListener('focusin', onFocusIn, { capture: true, passive: true });
  document.addEventListener('click', onClick, { capture: true, passive: true });
  document.addEventListener('input', onInput, { capture: true, passive: true });
  document.addEventListener('submit', onSubmit, { capture: true, passive: true });

  window.__edzetRecFocusPrefix = PREFIX;
  window.__edzetRecFocusCleanup = function() {
    document.removeEventListener('focusin', onFocusIn, true);
    document.removeEventListener('click', onClick, true);
    document.removeEventListener('input', onInput, true);
    document.removeEventListener('submit', onSubmit, true);
    if (inputTimer) { clearTimeout(inputTimer); inputTimer = null; }
    pendingInputTarget = null;
    delete window.__edzetRecFocusPrefix;
    delete window.__edzetRecFocusCleanup;
  };
})();`;
}

export function buildRecordingFocusTelemetryTeardownScript(): string {
  return `(function(){ if (typeof window.__edzetRecFocusCleanup === 'function') { try { window.__edzetRecFocusCleanup(); } catch (_) {} } })();`;
}

export function isCdpFocusRequiredCommand(method: string, cmdParams: unknown): boolean {
  if (method === 'Page.bringToFront') {
    return true;
  }
  if (method === 'Input.dispatchMouseEvent') {
    return String(asRecord(cmdParams).type ?? '') === 'mousePressed';
  }
  if (method === 'Input.dispatchKeyEvent') {
    const type = String(asRecord(cmdParams).type ?? '');
    return type !== 'keyUp';
  }
  return false;
}

/**
 * Returns true when a CDP input command should batch/lease transient native
 * WebContents focus across rapid bursts (e.g., typing keystrokes) instead of
 * bouncing macOS AppKit focus back and forth on every single command.
 * One-shot editing commands with explicit `commands` (e.g. `['paste']`),
 * clicks, and `Page.bringToFront` still restore host focus immediately.
 */
export function isCdpLeasableFocusCommand(method: string, cmdParams: unknown): boolean {
  if (method !== 'Input.dispatchKeyEvent') {
    return false;
  }
  const rec = asRecord(cmdParams);
  if (Array.isArray(rec.commands) && rec.commands.length > 0) {
    return false;
  }
  const type = String(rec.type ?? '');
  return type !== 'keyUp';
}

function sameElectronRect(
  a: Electron.Rectangle | undefined,
  b: Electron.Rectangle,
): boolean {
  return Boolean(
    a && a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height,
  );
}

function applyViewBoundsIfChanged(
  target: { view: WebContentsView; lastAppliedBounds?: Electron.Rectangle },
  rect: Electron.Rectangle,
): boolean {
  if (sameElectronRect(target.lastAppliedBounds, rect)) {
    return false;
  }
  target.view.setBounds(rect);
  target.lastAppliedBounds = { x: rect.x, y: rect.y, width: rect.width, height: rect.height };
  return true;
}

function sameEmulationParams(
  a: AppliedDeviceEmulationParams | undefined,
  b: AppliedDeviceEmulationParams,
): boolean {
  return Boolean(
    a &&
      a.screenPosition === b.screenPosition &&
      a.width === b.width &&
      a.height === b.height &&
      a.deviceScaleFactor === b.deviceScaleFactor,
  );
}

export class BrowserTabManager {
  private readonly bridge: ShellBridge;
  private readonly getMainWindow: () => BrowserWindow | null;
  private readonly getAppUrl?: () => string;
  private readonly preloadPath: string;
  private readonly originPolicy: OriginPolicy;
  private readonly isHeadlessTest: boolean;
  private readonly extensionManager?: BrowserExtensionManager;
  private readonly onExtensionPopupChanged?: (state: ExtensionPopupState) => void;
  private readonly onBubblesOverlayAction?: (action: BrowserBubblesOverlayAction) => void;
  private readonly extensionApiBridge: ChromeExtensionApiBridge;
  private readonly createWebContentsView: (
    options: Electron.WebContentsViewConstructorOptions,
  ) => WebContentsView;
  private readonly getSessionFromPartition: (partition: string) => Session;
  private readonly moveDownloadFileFn: (src: string, dest: string) => Promise<void>;
  private readonly now: () => number;
  private readonly cdpFocusLeaseIdleMs: number;
  private readonly resizeEmulationDebounceMs: number;
  private readonly cleanUserAgent: string;
  private readonly nativeElectronUserAgent: string;

  private readonly tabs = new Map<string, ManagedTab>();
  private readonly tabsByWebContentsId = new Map<number, ManagedTab>();
  private readonly popupWebContentsIds = new Set<number>();
  private readonly configuredSessions = new WeakSet<Session>();
  private readonly managedSessions = new Map<string, Session>();
  private readonly busyExtensionIds = new Set<string>();
  private extensionPopup: ManagedExtensionPopup | null = null;
  private lastExtensionPopupBounds?: ViewportRect;
  private bubblesOverlay: ManagedBubblesOverlay | null = null;
  private lastBubblesOverlayState: BrowserBubblesOverlayState | null = null;
  private unsubscribeExtensionDeactivated: (() => void) | null = null;
  private unsubscribeAllowAiChatChanged: (() => void) | null = null;

  private profilesRoot = '';
  private detachWindowListeners: (() => void) | null = null;
  private hostWindowOverride: BrowserWindow | null = null;
  private attachedHostWindow: BrowserWindow | null = null;
  private zOrderHostWindow: BrowserWindow | null = null;
  private childViewZOrder: WebContentsView[] = [];
  private topVisibleTabId: string | null = null;
  private lastActivatedChromeTabId: number | null = null;
  private pendingPopupOpen: { key: string; promise: Promise<ExtensionPopupState> } | null = null;
  private readonly pendingExtensionCreatedTabWaiters = new Set<(tab: ManagedTab) => void>();
  private restoringHostFocus = false;
  private authorizingTabFocus = false;
  private viewportPreset: BrowserViewportPreset = 'desktop';
  private lastBoundsHeight = 0;
  private recordingTelemetryEnabled = false;

  constructor(options: BrowserTabManagerOptions) {
    this.bridge = options.bridge;
    this.getMainWindow = options.getMainWindow;
    this.getAppUrl = options.getAppUrl;
    this.preloadPath = options.preloadPath ?? path.join(__dirname, 'preload.js');
    this.originPolicy = options.originPolicy;
    this.isHeadlessTest = options.isHeadlessTest;
    this.extensionManager = options.extensionManager;
    this.onExtensionPopupChanged = options.onExtensionPopupChanged;
    this.onBubblesOverlayAction = options.onBubblesOverlayAction;
    this.createWebContentsView =
      options.createWebContentsView ?? ((viewOpts) => new WebContentsView(viewOpts));
    this.getSessionFromPartition =
      options.getSessionFromPartition ?? ((partition) => session.fromPartition(partition));
    this.moveDownloadFileFn = options.moveDownloadFile ?? moveFileWithRetry;
    this.now = options.now ?? (() => Date.now());
    this.cdpFocusLeaseIdleMs =
      typeof options.cdpFocusLeaseIdleMs === 'number' &&
      Number.isFinite(options.cdpFocusLeaseIdleMs) &&
      options.cdpFocusLeaseIdleMs >= 0
        ? options.cdpFocusLeaseIdleMs
        : CDP_FOCUS_LEASE_IDLE_MS;
    this.resizeEmulationDebounceMs =
      typeof options.resizeEmulationDebounceMs === 'number' &&
      Number.isFinite(options.resizeEmulationDebounceMs) &&
      options.resizeEmulationDebounceMs >= 0
        ? options.resizeEmulationDebounceMs
        : RESIZE_EMULATION_DEBOUNCE_MS;
    this.cleanUserAgent = buildCleanBrowserUserAgent(process.versions.chrome);
    const rawNativeUA = String(options.nativeElectronUserAgent ?? '').trim();
    this.nativeElectronUserAgent =
      rawNativeUA ||
      buildNativeElectronUserAgentFallback(process.versions.chrome, process.versions.electron);
    this.extensionApiBridge = new ChromeExtensionApiBridge({
      listManagedTabs: () => this.listChromeTabDescriptors(),
      getHostWindowDescriptor: () => describeElectronWindow(this.getHostWindow()),
      createTab: (url, active) => this.createTabFromExtensionApi(url, active),
      updateTab: (tabId, props) => this.updateTabFromExtensionApi(tabId, props),
      reloadTab: (tabId, bypassCache) => this.reloadTabFromExtensionApi(tabId, bypassCache),
      removeTabs: (tabIds) => this.removeTabsFromExtensionApi(tabIds),
      captureVisibleTab: (opts) => this.captureVisibleTabFromExtensionApi(opts),
      openSidePanelOrPopup: async (extRuntimeId, panelPath) => {
        const rec = this.extensionManager?.getExtension(extRuntimeId);
        if (!rec || !rec.enabled) return;
        const runtimeId = rec.runtimeId || rec.id;
        const rel = (panelPath || rec.sidePanelPath || rec.defaultPopup || '').replace(/^\/+/, '');
        if (!rel) return;
        await this.openExtensionPopup(rec.id, `chrome-extension://${runtimeId}/${rel}`);
      },
      getExtensionCommands: (extRuntimeId) =>
        this.extensionManager?.getExtensionCommands(extRuntimeId) ?? [],
      getExtensionPermissions: (extRuntimeId) =>
        this.extensionManager?.getExtensionPermissions(extRuntimeId) ?? {
          permissions: [],
          hostPermissions: [],
        },
      getExtensionSidePanelDefaultPath: (extRuntimeId) =>
        this.extensionManager?.getExtension(extRuntimeId)?.sidePanelPath,
      getSessionForExtension: () => {
        const partition = this.resolveActiveBrowserPartition();
        return this.managedSessions.get(partition) ?? null;
      },
      isAllowedExtensionUrl: (rawUrl) => this.originPolicy.isAllowedExtensionUrl(rawUrl),
      isManagedBrowserSession: (ses) => {
        if (!ses) return false;
        for (const managed of this.managedSessions.values()) {
          if (managed === ses) return true;
        }
        return false;
      },
      isHeadlessTest: this.isHeadlessTest,
    });

    if (this.extensionManager) {
      this.unsubscribeExtensionDeactivated = this.extensionManager.onDeactivated((extId) => {
        this.extensionApiBridge.clearExtensionState(extId);
        if (this.extensionPopup && this.extensionPopup.extensionId === extId) {
          this.closeExtensionPopup();
        }
      });
      this.unsubscribeAllowAiChatChanged = this.extensionManager.onAllowAiChatChanged(
        (extId, allowAiChat) => {
          if (!allowAiChat && this.extensionPopup && this.extensionPopup.extensionId === extId) {
            this.detachPopupDebugger(this.extensionPopup, true, 'extension_ai_disabled');
          }
        },
      );
    }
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
    this.bridge.handle('browser.captureViewportPreview', (params) =>
      this.handleCaptureViewportPreview(params),
    );
    this.bridge.handle('browser.listExtensions', () => this.handleListExtensions());
    this.bridge.handle('browser.triggerExtension', (params) => this.handleTriggerExtension(params));
    this.bridge.handle('browser.getAiExtensionPopup', () => this.handleGetAiExtensionPopup());
    this.bridge.handle('browser.setRecordingTelemetryEnabled', (params) =>
      this.handleSetRecordingTelemetryEnabled(params),
    );
  }

  /**
   * Ensures the default Edzet Browser session (`persist:edzet-default`) is
   * initialized and attached to BrowserExtensionManager so enabled extensions
   * are loaded and have valid runtime IDs before triggering popups/options.
   */
  async ensureDefaultExtensionSession(): Promise<void> {
    if (!this.extensionManager) return;
    const partition = this.resolveActiveBrowserPartition();
    const sess = this.managedSessions.get(partition) ?? this.getSessionFromPartition(partition);
    this.ensureSessionHooks(partition, sess);
    await this.extensionManager.attachSession(partition, sess);
  }

  getExtensionApiBridge(): ChromeExtensionApiBridge {
    return this.extensionApiBridge;
  }

  private resolveActiveBrowserPartition(): string {
    const activeTab = this.findActiveManagedTab();
    if (activeTab && isAllowedBrowserPartition(activeTab.partition)) {
      return activeTab.partition;
    }
    for (const partition of this.managedSessions.keys()) {
      if (isAllowedBrowserPartition(partition)) {
        return partition;
      }
    }
    return 'persist:edzet-default';
  }

  private findActiveManagedTab(): ManagedTab | null {
    if (this.topVisibleTabId) {
      const top = this.tabs.get(this.topVisibleTabId);
      if (top && !top.closed && !top.webContents.isDestroyed()) {
        return top;
      }
    }
    for (const tab of this.tabs.values()) {
      if (!tab.closed && !tab.webContents.isDestroyed() && tab.visible) {
        return tab;
      }
    }
    let lastOpen: ManagedTab | null = null;
    for (const tab of this.tabs.values()) {
      if (!tab.closed && !tab.webContents.isDestroyed()) {
        lastOpen = tab;
      }
    }
    return lastOpen;
  }

  private listChromeTabDescriptors(): ChromeTabDescriptor[] {
    const hostWin = describeElectronWindow(this.getHostWindow());
    const activeTab = this.findActiveManagedTab();
    const out: ChromeTabDescriptor[] = [];
    let index = 0;

    for (const tab of this.tabs.values()) {
      if (tab.closed || tab.webContents.isDestroyed()) continue;
      out.push(this.describeChromeTab(tab, index++, hostWin.id, activeTab));
    }
    return out;
  }

  private describeChromeTab(
    tab: ManagedTab,
    indexOverride?: number,
    windowIdOverride?: number,
    activeTabOverride?: ManagedTab | null,
  ): ChromeTabDescriptor {
    const hostWinId = windowIdOverride ?? describeElectronWindow(this.getHostWindow()).id;
    const activeTab = activeTabOverride !== undefined ? activeTabOverride : this.findActiveManagedTab();
    let index = indexOverride ?? 0;
    if (indexOverride === undefined) {
      let i = 0;
      for (const candidate of this.tabs.values()) {
        if (candidate.closed || candidate.webContents.isDestroyed()) continue;
        if (candidate === tab) {
          index = i;
          break;
        }
        i += 1;
      }
    }
    const wc = tab.webContents;
    const isActive = activeTab ? tab === activeTab : tab.visible;
    const currentUrl = (!wc.isDestroyed() && wc.getURL()) || tab.url || 'about:blank';
    const currentTitle = (!wc.isDestroyed() && wc.getTitle()) || tab.title || '';
    return {
      id: wc.id,
      index,
      windowId: hostWinId,
      groupId: this.extensionApiBridge.getTabGroupId(wc.id),
      active: isActive,
      highlighted: isActive,
      selected: isActive,
      pinned: false,
      audible: !wc.isDestroyed() && typeof wc.isCurrentlyAudible === 'function' ? wc.isCurrentlyAudible() : false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url: currentUrl,
      title: currentTitle,
      ...(tab.faviconUrl ? { favIconUrl: tab.faviconUrl } : {}),
      status: tab.status === 'loading' ? 'loading' : 'complete',
      mutedInfo: { muted: tab.muted, reason: 'user' },
      ...(tab.bounds ? { width: tab.bounds.width, height: tab.bounds.height } : {}),
    };
  }

  private emitChromeTabActivated(tab: ManagedTab): void {
    if (tab.closed || tab.webContents.isDestroyed()) return;
    const wcId = tab.webContents.id;
    if (this.lastActivatedChromeTabId === wcId) return;
    this.lastActivatedChromeTabId = wcId;
    const hostWin = describeElectronWindow(this.getHostWindow());
    this.extensionApiBridge.broadcastEvent('tabs.onActivated', [
      { tabId: wcId, windowId: hostWin.id },
    ]);
  }

  private emitChromeTabUpdated(
    tab: ManagedTab,
    changeInfo: Record<string, unknown>,
  ): void {
    if (tab.closed || tab.webContents.isDestroyed()) return;
    const desc = this.describeChromeTab(tab);
    this.extensionApiBridge.broadcastEvent('tabs.onUpdated', [
      tab.webContents.id,
      changeInfo,
      desc,
    ]);
  }

  private async createTabFromExtensionApi(
    rawUrl: string,
    active: boolean,
  ): Promise<ChromeTabDescriptor | null> {
    const url = String(rawUrl ?? '').trim();
    if (!url || this.originPolicy.isBlockedRequest(url, true)) {
      return null;
    }
    if (this.originPolicy.isAllowedExtensionUrl(url)) {
      const goTabId = await this.openExtensionTab(url);
      if (goTabId) {
        const created = this.tabs.get(goTabId);
        if (created && !created.closed && !created.webContents.isDestroyed()) {
          return this.describeChromeTab(created);
        }
      }
    } else if (this.bridge.isConnected()) {
      const activeTab = this.findActiveManagedTab();
      const popup: PopupRequest = {
        parentTabId: activeTab?.tabId ?? '',
        engine: 'chromium',
        instanceToken: activeTab?.instanceToken || undefined,
        url,
        background: !active,
        isOAuth: isLikelyOAuthUrl(url),
        preserveOpener: false,
      };
      const waitForCreatedTab = new Promise<ManagedTab | null>((resolve) => {
        let settled = false;
        const onCreated = (tab: ManagedTab) => {
          if (settled) return;
          settled = true;
          clearTimeout(timer);
          this.pendingExtensionCreatedTabWaiters.delete(onCreated);
          resolve(tab);
        };
        const timer = setTimeout(() => {
          if (settled) return;
          settled = true;
          this.pendingExtensionCreatedTabWaiters.delete(onCreated);
          resolve(null);
        }, 1_500);
        this.pendingExtensionCreatedTabWaiters.add(onCreated);
      });
      this.bridge.notify('browser.popupRequested', popup);
      const created = await waitForCreatedTab;
      if (created && !created.closed && !created.webContents.isDestroyed()) {
        return this.describeChromeTab(created);
      }
    } else {
      const hostWindow = this.getHostWindow();
      if (hostWindow && !hostWindow.isDestroyed()) {
        const localTabId = `ext-tab-${Date.now()}-${crypto.randomBytes(3).toString('hex')}`;
        await this.handleOpenTab({
          tabId: localTabId,
          url,
          visible: active,
        });
        const created = this.tabs.get(localTabId);
        if (created && !created.closed && !created.webContents.isDestroyed()) {
          return this.describeChromeTab(created);
        }
      }
    }
    const hostWin = describeElectronWindow(this.getHostWindow());
    return {
      id: -1,
      index: this.tabs.size,
      windowId: hostWin.id,
      groupId: -1,
      active,
      highlighted: active,
      selected: active,
      pinned: false,
      audible: false,
      discarded: false,
      autoDiscardable: true,
      incognito: false,
      url,
      title: '',
      status: 'loading',
      mutedInfo: { muted: false, reason: 'user' },
    };
  }

  private async updateTabFromExtensionApi(
    webContentsId: number,
    props: { url?: string; active?: boolean; muted?: boolean },
  ): Promise<ChromeTabDescriptor | null> {
    const tab = this.tabsByWebContentsId.get(webContentsId);
    if (!tab || tab.closed || tab.webContents.isDestroyed()) {
      return null;
    }
    if (props.muted !== undefined) {
      tab.muted = props.muted;
      tab.webContents.setAudioMuted(props.muted);
    }
    if (props.active === true) {
      tab.visible = true;
      this.applyTabVisibility(tab);
      this.emitChromeTabActivated(tab);
    }
    if (props.url && !this.originPolicy.isBlockedRequest(props.url, true)) {
      tab.url = props.url;
      tab.status = 'loading';
      void tab.webContents.loadURL(props.url).catch(() => {
        // ignore aborted navigations
      });
    }
    return this.describeChromeTab(tab);
  }

  private async reloadTabFromExtensionApi(
    webContentsId: number,
    bypassCache: boolean,
  ): Promise<void> {
    const tab = this.tabsByWebContentsId.get(webContentsId);
    if (!tab || tab.closed || tab.webContents.isDestroyed()) {
      return;
    }
    tab.hadLoadError = false;
    if (bypassCache) {
      tab.webContents.reloadIgnoringCache();
    } else {
      tab.webContents.reload();
    }
  }

  private async removeTabsFromExtensionApi(webContentsIds: number[]): Promise<void> {
    for (const wcId of webContentsIds) {
      const tab = this.tabsByWebContentsId.get(wcId);
      if (tab && !tab.closed) {
        this.destroyTab(tab.tabId, true);
      }
    }
  }

  private async captureVisibleTabFromExtensionApi(
    options?: { format?: string; quality?: number },
  ): Promise<string> {
    const activeTab = this.findActiveManagedTab();
    if (!activeTab || activeTab.webContents.isDestroyed()) {
      return '';
    }
    if (typeof activeTab.webContents.capturePage !== 'function') {
      return '';
    }
    try {
      const img = await activeTab.webContents.capturePage();
      if (options?.format === 'jpeg') {
        const quality =
          typeof options.quality === 'number' && Number.isFinite(options.quality)
            ? Math.max(0, Math.min(100, Math.round(options.quality)))
            : 90;
        return `data:image/jpeg;base64,${img.toJPEG(quality).toString('base64')}`;
      }
      return img.toDataURL();
    } catch {
      return '';
    }
  }

  /**
   * Opens a Chrome extension popup in a dedicated secondary `WebContentsView`
   * docked beside the active webpage tab so the webpage tab is NEVER replaced
   * or navigated away from, while sharing the exact same isolated browser
   * session (`persist:edzet-*`).
   */
  async openExtensionPopup(
    extensionId: string,
    urlOverride?: string,
    bounds?: ViewportRect,
  ): Promise<ExtensionPopupState> {
    const trimmedId = String(extensionId ?? '').trim();
    if (!trimmedId) {
      throw new Error('openExtensionPopup requires extensionId');
    }

    const dedupeKey = `${trimmedId}::${String(urlOverride ?? '').trim()}`;
    if (this.pendingPopupOpen && this.pendingPopupOpen.key === dedupeKey) {
      return this.pendingPopupOpen.promise;
    }

    const promise = this.openExtensionPopupInternal(trimmedId, urlOverride, bounds);
    this.pendingPopupOpen = { key: dedupeKey, promise };
    try {
      return await promise;
    } finally {
      if (this.pendingPopupOpen?.promise === promise) {
        this.pendingPopupOpen = null;
      }
    }
  }

  private async openExtensionPopupInternal(
    trimmedId: string,
    urlOverride?: string,
    bounds?: ViewportRect,
  ): Promise<ExtensionPopupState> {
    const hostWindow = this.getHostWindow();
    if (!hostWindow || hostWindow.isDestroyed()) {
      throw new Error('Main window is not available');
    }

    await this.ensureDefaultExtensionSession();

    const record = this.extensionManager?.getExtension(trimmedId);
    let targetUrl = String(urlOverride ?? '').trim();
    if (!targetUrl && this.extensionManager) {
      const resolved = this.extensionManager.resolvePopupTarget(trimmedId);
      targetUrl = resolved.url;
    }
    if (!targetUrl) {
      throw new Error(`No popup URL available for extension: ${trimmedId}`);
    }
    if (!this.originPolicy.isAllowedExtensionUrl(targetUrl)) {
      throw new Error(`Extension popup URL is not permitted: ${targetUrl}`);
    }

    const partition = this.resolveActiveBrowserPartition();
    const sess = this.managedSessions.get(partition) ?? this.getSessionFromPartition(partition);
    this.ensureSessionHooks(partition, sess);
    if (this.extensionManager && isAllowedBrowserPartition(partition)) {
      await this.extensionManager.attachSession(partition, sess);
    }

    const liveHostWindow = this.getHostWindow();
    if (!liveHostWindow || liveHostWindow.isDestroyed()) {
      throw new Error('Main window is not available');
    }

    const sanitizedBounds = sanitizeBounds(bounds) ?? this.lastExtensionPopupBounds;
    if (bounds && sanitizedBounds && sanitizedBounds.width > 0 && sanitizedBounds.height > 0) {
      this.lastExtensionPopupBounds = sanitizedBounds;
    }

    const canonicalExtId = record?.id ?? trimmedId;
    const popupTabId = buildExtensionPopupTabId(canonicalExtId);

    // Reuse existing popup view if the exact same extension & session are already open.
    if (
      this.extensionPopup &&
      !this.extensionPopup.closed &&
      !this.extensionPopup.webContents.isDestroyed() &&
      this.extensionPopup.extensionId === canonicalExtId &&
      this.extensionPopup.partition === partition
    ) {
      const existing = this.extensionPopup;
      if (existing.url !== targetUrl) {
        existing.url = targetUrl;
        existing.loaded = false;
        void existing.webContents.loadURL(targetUrl).catch(() => {
          // ignore aborted loads
        });
      }
      if (sanitizedBounds && sanitizedBounds.width > 0 && sanitizedBounds.height > 0) {
        existing.bounds = sanitizedBounds;
        this.applyExtensionPopupVisibility(existing, liveHostWindow, true);
      }
      const state = this.getExtensionPopupState();
      this.emitExtensionPopupChanged(state);
      return state;
    }

    // Close any previously open popup cleanly without touching active webpage tabs.
    if (this.extensionPopup) {
      this.closeExtensionPopupInternal(false);
    }

    const view = this.createWebContentsView({
      webPreferences: buildBrowserTabWebPreferences(partition),
    });
    const wc = view.webContents;
    this.extensionApiBridge.trackExtensionWebContents(wc);

    const hasPositiveBounds = Boolean(
      sanitizedBounds && sanitizedBounds.width > 0 && sanitizedBounds.height > 0,
    );

    const popup: ManagedExtensionPopup = {
      tabId: popupTabId,
      extensionId: canonicalExtId,
      name: record?.name ?? trimmedId,
      title: record?.name ?? trimmedId,
      ...(record?.iconDataUrl ? { iconDataUrl: record.iconDataUrl } : {}),
      url: targetUrl,
      partition,
      view,
      webContents: wc,
      ...(hasPositiveBounds && sanitizedBounds ? { bounds: sanitizedBounds } : {}),
      viewVisible: false,
      attachedToWindow: false,
      fallbackEmulationActive: false,
      cdpFocusEmulationActive: false,
      loaded: false,
      cdpNewDocumentScriptIds: new Set<string>(),
      cdpBindingNames: new Set<string>(),
      closed: false,
    };

    this.extensionPopup = popup;
    this.wireExtensionPopupEvents(popup);

    // Hide before attaching so unpositioned popups never flash over the Studio UI.
    // Still apply sensible fallback viewport dimensions (380x600) when hidden so
    // layout, bounding boxes, and AI CDP commands work before the docked pane mounts.
    view.setVisible(false);
    this.addOrPromoteChildView(liveHostWindow, view);
    popup.attachedToWindow = true;

    if (hasPositiveBounds && sanitizedBounds) {
      this.applyExtensionPopupVisibility(popup, liveHostWindow, true);
    } else {
      applyViewBoundsIfChanged(popup, DEFAULT_EXTENSION_POPUP_FALLBACK_BOUNDS);
    }

    void wc.loadURL(targetUrl).catch((err: unknown) => {
      if (popup.closed) return;
      const msg = err instanceof Error ? err.message : String(err);
      if (msg.includes('ERR_ABORTED') || msg.includes('(-3)')) {
        return;
      }
      console.error(`[edzet] Failed to load extension popup (${targetUrl}):`, msg);
    });

    const state = this.getExtensionPopupState();
    this.emitExtensionPopupChanged(state);
    return state;
  }

  /**
   * Synchronizes the docked Extension Popup Pane geometry from the renderer.
   * Clamps cleanly to the host window and hides the view if width <= 0 || height <= 0.
   */
  setExtensionPopupBounds(rawBounds: ViewportRect): void {
    const sanitized = sanitizeBounds(rawBounds);
    if (!sanitized) {
      return;
    }
    if (sanitized.width > 0 && sanitized.height > 0) {
      this.lastExtensionPopupBounds = sanitized;
    }
    const popup = this.extensionPopup;
    if (!popup || popup.closed || popup.webContents.isDestroyed()) {
      return;
    }
    popup.bounds = sanitized;
    this.applyExtensionPopupVisibility(popup, this.getHostWindow(), false);
  }

  /**
   * Detaches and destroys the dedicated `extensionPopupView` cleanly without
   * disturbing any open browser webpage tabs.
   */
  closeExtensionPopup(): void {
    this.closeExtensionPopupInternal(true);
  }

  getExtensionPopupState(): ExtensionPopupState {
    const popup = this.extensionPopup;
    if (!popup || popup.closed || popup.webContents.isDestroyed()) {
      return { open: false };
    }
    const currentUrl = popup.webContents.getURL() || popup.url;
    const currentTitle = popup.webContents.getTitle() || popup.title || popup.name;
    return {
      open: true,
      tabId: popup.tabId,
      extensionId: popup.extensionId,
      name: popup.name,
      title: currentTitle,
      ...(popup.iconDataUrl ? { iconDataUrl: popup.iconDataUrl } : {}),
      url: currentUrl,
    };
  }

  /**
   * Returns the open extension popup ONLY when its extension is currently
   * enabled AND explicitly opted in to Allow AI Chat (`allowAiChat === true`).
   */
  private getAiAuthorizedExtensionPopup(tabId?: string): ManagedExtensionPopup | null {
    const popup = this.extensionPopup;
    if (!popup || popup.closed || popup.webContents.isDestroyed()) {
      return null;
    }
    if (tabId !== undefined && popup.tabId !== tabId) {
      return null;
    }
    if (!this.extensionManager) {
      return null;
    }
    const record = this.extensionManager.getExtension(popup.extensionId);
    if (!record || !record.enabled || record.allowAiChat !== true) {
      return null;
    }
    return popup;
  }

  /**
   * Live authorization guard for every AI/CDP call addressing an `ext-popup-*`
   * target. Immediately detaches any attached debugger and throws
   * `extension_ai_disabled` if Allow AI Chat was turned off or the extension
   * was disabled.
   */
  private requireAiAuthorizedExtensionPopup(tabId: string): ManagedExtensionPopup {
    const popup = this.extensionPopup;
    if (popup && !popup.closed && !popup.webContents.isDestroyed() && popup.tabId === tabId) {
      const record = this.extensionManager?.getExtension(popup.extensionId);
      if (!record || !record.enabled || record.allowAiChat !== true) {
        this.detachPopupDebugger(popup, true, 'extension_ai_disabled');
        throw new Error(
          `extension_ai_disabled: Extension "${record?.name ?? popup.name}" is not enabled for AI Chat.`,
        );
      }
      return popup;
    }
    const requestedExtId = tabId.slice(EXTENSION_POPUP_TAB_ID_PREFIX.length).trim();
    const requestedRecord = requestedExtId
      ? this.extensionManager?.getExtension(requestedExtId)
      : undefined;
    if (requestedRecord && (!requestedRecord.enabled || requestedRecord.allowAiChat !== true)) {
      throw new Error(
        `extension_ai_disabled: Extension "${requestedRecord.name}" is not enabled for AI Chat.`,
      );
    }
    throw new Error(`Extension popup is not open: ${tabId}`);
  }

  private waitForExtensionPopupReady(
    popup: ManagedExtensionPopup,
    timeoutMs = EXTENSION_POPUP_LOAD_WAIT_MS,
  ): Promise<void> {
    if (popup.closed || popup.webContents.isDestroyed() || popup.loaded) {
      return Promise.resolve();
    }
    const wc = popup.webContents;
    if (typeof wc.isLoading !== 'function') {
      return Promise.resolve();
    }
    const currentUrl = wc.getURL() || '';
    if (!wc.isLoading() && currentUrl.startsWith('chrome-extension://')) {
      popup.loaded = true;
      return Promise.resolve();
    }
    return new Promise<void>((resolve) => {
      let settled = false;
      const done = () => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        if (!wc.isDestroyed()) {
          wc.off('dom-ready', done);
          wc.off('did-finish-load', done);
          wc.off('did-fail-load', done);
          wc.off('destroyed', done);
        }
        resolve();
      };
      const timer = setTimeout(done, timeoutMs);
      wc.once('dom-ready', done);
      wc.once('did-finish-load', done);
      wc.once('did-fail-load', done);
      wc.once('destroyed', done);
    });
  }

  private emitExtensionPopupChanged(state: ExtensionPopupState): void {
    try {
      this.onExtensionPopupChanged?.(state);
    } catch {
      // ignore listener errors
    }
  }

  private async ensurePopupHiddenCdpViewport(popup: ManagedExtensionPopup): Promise<void> {
    if (popup.closed || popup.webContents.isDestroyed() || popup.viewVisible) {
      return;
    }
    if (popup.fallbackEmulationActive) {
      return;
    }
    const dbg = popup.webContents.debugger;
    if (!dbg.isAttached()) {
      return;
    }
    const width =
      this.lastExtensionPopupBounds && this.lastExtensionPopupBounds.width > 0
        ? Math.round(this.lastExtensionPopupBounds.width)
        : DEFAULT_EXTENSION_POPUP_FALLBACK_BOUNDS.width;
    const height =
      this.lastExtensionPopupBounds && this.lastExtensionPopupBounds.height > 0
        ? Math.round(this.lastExtensionPopupBounds.height)
        : DEFAULT_EXTENSION_POPUP_FALLBACK_BOUNDS.height;
    popup.fallbackEmulationActive = true;
    try {
      await dbg.sendCommand('Emulation.setDeviceMetricsOverride', {
        width,
        height,
        deviceScaleFactor: 1,
        mobile: false,
      });
    } catch {
      popup.fallbackEmulationActive = false;
    }
  }

  private clearPopupHiddenCdpViewport(popup: ManagedExtensionPopup): void {
    if (!popup.fallbackEmulationActive) return;
    popup.fallbackEmulationActive = false;
    if (!popup.webContents.isDestroyed() && popup.webContents.debugger.isAttached()) {
      try {
        void popup.webContents.debugger
          .sendCommand('Emulation.clearDeviceMetricsOverride')
          .catch(() => undefined);
      } catch {
        // ignore
      }
    }
  }

  private applyExtensionPopupVisibility(
    popup: ManagedExtensionPopup,
    hostWindow: BrowserWindow | null,
    focusOnShow: boolean,
  ): void {
    if (popup.closed || popup.webContents.isDestroyed()) return;
    const rect = popup.bounds ? this.toClampedElectronRect(popup.bounds, hostWindow) : null;
    if (!rect || rect.width <= 0 || rect.height <= 0) {
      const wasFocused = popup.webContents.isFocused();
      if (popup.viewVisible) {
        popup.view.setVisible(false);
        popup.viewVisible = false;
      }
      if (!this.lastExtensionPopupBounds || this.lastExtensionPopupBounds.width <= 0 || this.lastExtensionPopupBounds.height <= 0) {
        applyViewBoundsIfChanged(popup, DEFAULT_EXTENSION_POPUP_FALLBACK_BOUNDS);
      }
      this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
      return;
    }

    this.clearPopupHiddenCdpViewport(popup);
    if (!popup.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      this.addOrPromoteChildView(hostWindow, popup.view);
      popup.attachedToWindow = true;
    }
    applyViewBoundsIfChanged(popup, rect);
    const becomingVisible = !popup.viewVisible;
    if (becomingVisible) {
      popup.view.setVisible(true);
      popup.viewVisible = true;
    }
    if (
      focusOnShow &&
      !this.isHeadlessTest &&
      hostWindow &&
      !hostWindow.isDestroyed() &&
      hostWindow.isFocused()
    ) {
      this.clearAllTabFocusAuthorizations();
      try {
        popup.webContents.focus();
      } catch {
        // ignore focus errors
      }
    }
  }

  private wireExtensionPopupEvents(popup: ManagedExtensionPopup): void {
    const wc = popup.webContents;

    wc.on('will-navigate', (event, url) => {
      if (this.originPolicy.isBlockedRequest(url, true)) {
        event.preventDefault();
      }
    });

    wc.on('will-redirect', (event, url, _isInPlace, isMainFrame) => {
      if (this.originPolicy.isBlockedRequest(url, isMainFrame)) {
        event.preventDefault();
      }
    });

    wc.setWindowOpenHandler((details) => {
      if (!popup.closed && details.url && !this.originPolicy.isBlockedRequest(details.url, true)) {
        void this.createTabFromExtensionApi(details.url, details.disposition !== 'background-tab');
      }
      return { action: 'deny' };
    });

    const handlePopupPointerInteraction = (eventType: unknown) => {
      if (popup.closed || !popup.viewVisible) return;
      if (!isUserPointerFocusEventType(eventType)) return;
      this.clearAllTabFocusAuthorizations();
    };

    wc.on('before-mouse-event', (_event, mouse) => {
      handlePopupPointerInteraction(mouse?.type);
    });
    wc.on('input-event', (_event, inputEvent) => {
      handlePopupPointerInteraction(inputEvent?.type);
    });

    wc.on('context-menu', (_event, params) => {
      if (popup.closed || this.isHeadlessTest) return;
      const hostWindow = this.getHostWindow();
      if (!hostWindow || hostWindow.isDestroyed()) return;

      const template: Electron.MenuItemConstructorOptions[] = [
        { role: 'cut', enabled: params.editFlags?.canCut ?? false },
        { role: 'copy', enabled: params.editFlags?.canCopy ?? Boolean(params.selectionText) },
        { role: 'paste', enabled: params.editFlags?.canPaste ?? false },
        { role: 'selectAll', enabled: params.editFlags?.canSelectAll ?? true },
        { type: 'separator' },
        {
          label: 'Reload Popup',
          click: () => {
            if (!wc.isDestroyed()) wc.reload();
          },
        },
        {
          label: 'Inspect Popup',
          click: () => {
            if (!wc.isDestroyed()) {
              wc.openDevTools({ mode: 'detach' });
              wc.inspectElement(params.x, params.y);
            }
          },
        },
      ];
      Menu.buildFromTemplate(template).popup({ window: hostWindow });
    });

    wc.on('dom-ready', () => {
      if (!popup.closed) {
        popup.loaded = true;
      }
    });

    wc.on('did-finish-load', () => {
      if (popup.closed || wc.isDestroyed()) return;
      popup.loaded = true;
      popup.url = wc.getURL() || popup.url;
      popup.title = wc.getTitle() || popup.title;
    });

    wc.on('did-navigate', (_event, navUrl) => {
      if (!popup.closed && navUrl) {
        popup.url = navUrl;
      }
    });

    wc.on('did-navigate-in-page', (_event, navUrl, isMainFrame) => {
      if (!popup.closed && isMainFrame && navUrl) {
        popup.url = navUrl;
      }
    });

    wc.on('page-title-updated', (_event, title) => {
      if (!popup.closed) {
        popup.title = title;
      }
    });

    // If the extension itself calls window.close(), close the docked popup pane cleanly.
    wc.once('destroyed', () => {
      const hadDebugger = Boolean(popup.cdpMessageListener || popup.cdpDetachListener);
      this.removePopupDebuggerListeners(popup);
      popup.cdpNewDocumentScriptIds.clear();
      popup.cdpBindingNames.clear();
      if (this.extensionPopup === popup) {
        this.extensionPopup = null;
      }
      if (!popup.closed) {
        popup.closed = true;
        if (hadDebugger) {
          this.bridge.notify('browser.cdpDetached', {
            tabId: popup.tabId,
            reason: 'popup_destroyed',
          });
        }
        this.emitExtensionPopupChanged({ open: false });
      }
    });
  }

  private closeExtensionPopupInternal(emitEvent: boolean): void {
    const popup = this.extensionPopup;
    if (!popup) {
      if (emitEvent) {
        this.emitExtensionPopupChanged({ open: false });
      }
      return;
    }

    this.extensionPopup = null;
    const wasAttached =
      !popup.webContents.isDestroyed() &&
      (popup.webContents.debugger.isAttached() ||
        Boolean(popup.cdpMessageListener || popup.cdpDetachListener));
    this.detachPopupDebugger(popup, false, 'popup_closed', true);
    popup.closed = true;
    if (wasAttached) {
      this.bridge.notify('browser.cdpDetached', {
        tabId: popup.tabId,
        reason: 'popup_closed',
      });
    }

    const hostWindow = this.attachedHostWindow ?? this.getHostWindow();
    const wasFocused = !popup.webContents.isDestroyed() && popup.webContents.isFocused();
    try {
      popup.view.setVisible(false);
    } catch {
      // ignore if native view already torn down
    }
    popup.viewVisible = false;

    if (popup.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      this.removeTrackedChildView(hostWindow, popup.view);
      popup.attachedToWindow = false;
    }
    popup.lastAppliedBounds = undefined;

    if (!popup.webContents.isDestroyed()) {
      try {
        popup.webContents.close({ waitForBeforeUnload: false });
      } catch {
        // ignore
      }
    }

    this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
    if (emitEvent) {
      this.emitExtensionPopupChanged({ open: false });
    }
  }

  /**
   * Returns a sender descriptor for the dedicated transparent bubblesOverlayView
   * so main.ts can authorize its preload IPC calls strictly on the Edzet origin.
   */
  getBubblesOverlaySender(): { isDestroyed: () => boolean; webContents: { id: number } } | null {
    const overlay = this.bubblesOverlay;
    if (!overlay || overlay.closed || overlay.webContents.isDestroyed()) {
      return null;
    }
    return {
      isDestroyed: () => overlay.closed || overlay.webContents.isDestroyed(),
      webContents: { id: overlay.webContents.id },
    };
  }

  /** Returns the currently active host window (main or detached browser window). */
  getActiveHostWindow(): BrowserWindow | null {
    return this.getHostWindow();
  }

  private buildBubblesOverlayUrl(): string {
    const base = String(this.getAppUrl?.() ?? '').trim();
    if (!base) {
      return '';
    }
    try {
      const parsed = new URL(base);
      parsed.searchParams.set('browserBubblesOverlay', '1');
      return parsed.toString();
    } catch {
      return '';
    }
  }

  private ensureBubblesOverlayView(hostWindow: BrowserWindow): ManagedBubblesOverlay | null {
    if (this.bubblesOverlay && !this.bubblesOverlay.closed && !this.bubblesOverlay.webContents.isDestroyed()) {
      return this.bubblesOverlay;
    }

    const overlayUrl = this.buildBubblesOverlayUrl();
    if (!overlayUrl) {
      return null;
    }

    const allowedOrigin = new URL(overlayUrl).origin;
    const viewOpts: Electron.WebContentsViewConstructorOptions & { transparent?: boolean } = {
      transparent: true,
      webPreferences: {
        preload: this.preloadPath,
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
        transparent: true,
      } as Electron.WebPreferences,
    };
    const view = this.createWebContentsView(viewOpts);
    if (typeof view.setBackgroundColor === 'function') {
      view.setBackgroundColor('#00000000');
    }
    const wc = view.webContents;

    const overlay: ManagedBubblesOverlay = {
      view,
      webContents: wc,
      url: overlayUrl,
      visible: false,
      viewVisible: false,
      attachedToWindow: false,
      ready: false,
      closed: false,
    };

    this.bubblesOverlay = overlay;
    this.wireBubblesOverlayEvents(overlay, allowedOrigin);

    view.setVisible(false);
    this.addOrPromoteChildView(hostWindow, view);
    overlay.attachedToWindow = true;
    applyViewBoundsIfChanged(overlay, { x: 0, y: 0, width: 0, height: 0 });
    this.keepOverlaysAboveWebpage(hostWindow);

    void wc.loadURL(overlayUrl).catch((err: unknown) => {
      if (overlay.closed) return;
      const msg = err instanceof Error ? err.message : String(err);
      if (msg.includes('ERR_ABORTED') || msg.includes('(-3)')) {
        return;
      }
      console.error(`[edzet] Failed to load browser bubbles overlay (${overlayUrl}):`, msg);
    });

    return overlay;
  }

  private wireBubblesOverlayEvents(overlay: ManagedBubblesOverlay, allowedOrigin: string): void {
    const wc = overlay.webContents;

    wc.on('will-navigate', (event, targetUrl) => {
      try {
        if (new URL(targetUrl).origin !== allowedOrigin) {
          event.preventDefault();
        }
      } catch {
        event.preventDefault();
      }
    });

    wc.on('will-redirect', (event, targetUrl, _isInPlace, isMainFrame) => {
      if (!isMainFrame) return;
      try {
        if (new URL(targetUrl).origin !== allowedOrigin) {
          event.preventDefault();
        }
      } catch {
        event.preventDefault();
      }
    });

    wc.setWindowOpenHandler(() => ({ action: 'deny' }));

    const handleOverlayPointer = (eventType: unknown) => {
      if (overlay.closed || !overlay.viewVisible) return;
      if (!isUserPointerFocusEventType(eventType)) return;
      this.clearAllTabFocusAuthorizations();
    };

    wc.on('before-mouse-event', (_event, mouse) => {
      handleOverlayPointer(mouse?.type);
    });
    wc.on('input-event', (_event, inputEvent) => {
      handleOverlayPointer(inputEvent?.type);
    });

    wc.on('did-finish-load', () => {
      if (overlay.closed || wc.isDestroyed()) return;
      if (this.lastBubblesOverlayState) {
        this.pushBubblesOverlayStateToView(overlay, this.lastBubblesOverlayState);
      }
    });

    wc.once('destroyed', () => {
      if (this.bubblesOverlay === overlay) {
        this.bubblesOverlay = null;
      }
      overlay.closed = true;
    });
  }

  private pushBubblesOverlayStateToView(
    overlay: ManagedBubblesOverlay,
    state: BrowserBubblesOverlayState,
  ): void {
    if (overlay.closed || overlay.webContents.isDestroyed()) return;
    if (typeof overlay.webContents.send === 'function') {
      try {
        overlay.webContents.send('edzet:browser-bubbles-state', state);
      } catch {
        // ignore if view is tearing down
      }
    }
  }

  private ensureZOrderHostWindow(hostWindow: BrowserWindow): void {
    if (this.zOrderHostWindow !== hostWindow) {
      this.zOrderHostWindow = hostWindow;
      this.childViewZOrder = [];
    }
  }

  private addOrPromoteChildView(
    hostWindow: BrowserWindow,
    view: WebContentsView,
  ): void {
    this.ensureZOrderHostWindow(hostWindow);
    const len = this.childViewZOrder.length;
    if (len > 0 && this.childViewZOrder[len - 1] === view) {
      return;
    }
    hostWindow.contentView.addChildView(view);
    const existingIdx = this.childViewZOrder.indexOf(view);
    if (existingIdx >= 0) {
      this.childViewZOrder.splice(existingIdx, 1);
    }
    this.childViewZOrder.push(view);
  }

  private removeTrackedChildView(
    hostWindow: BrowserWindow | null,
    view: WebContentsView,
  ): void {
    const existingIdx = this.childViewZOrder.indexOf(view);
    if (existingIdx >= 0) {
      this.childViewZOrder.splice(existingIdx, 1);
    }
    if (hostWindow && !hostWindow.isDestroyed()) {
      try {
        hostWindow.contentView.removeChildView(view);
      } catch {
        // ignore if already removed
      }
    }
  }

  private keepOverlaysAboveWebpage(hostWindow: BrowserWindow | null): void {
    if (!hostWindow || hostWindow.isDestroyed()) return;
    this.ensureZOrderHostWindow(hostWindow);
    const desiredTop: WebContentsView[] = [];
    if (
      this.bubblesOverlay &&
      !this.bubblesOverlay.closed &&
      this.bubblesOverlay.attachedToWindow
    ) {
      desiredTop.push(this.bubblesOverlay.view);
    }
    if (
      this.extensionPopup &&
      !this.extensionPopup.closed &&
      this.extensionPopup.attachedToWindow
    ) {
      desiredTop.push(this.extensionPopup.view);
    }
    if (desiredTop.length === 0) return;

    const len = this.childViewZOrder.length;
    if (len >= desiredTop.length) {
      const offset = len - desiredTop.length;
      let alreadyInOrder = true;
      for (let i = 0; i < desiredTop.length; i++) {
        if (this.childViewZOrder[offset + i] !== desiredTop[i]) {
          alreadyInOrder = false;
          break;
        }
      }
      if (alreadyInOrder) {
        return;
      }
    }

    for (const view of desiredTop) {
      this.addOrPromoteChildView(hostWindow, view);
    }
  }

  /**
   * Receives live Pages/Trails overlay state from the active browser renderer
   * and synchronizes the dedicated transparent bubblesOverlayView above the
   * active webpage WebContentsView.
   */
  updateBubblesOverlayState(state: BrowserBubblesOverlayState): void {
    if (!state || typeof state !== 'object') {
      return;
    }
    this.lastBubblesOverlayState = state;

    const hostWindow = this.getHostWindow();
    if (!state.visible) {
      const existing = this.bubblesOverlay;
      if (existing && !existing.closed && !existing.webContents.isDestroyed()) {
        existing.visible = false;
        this.hideBubblesOverlayView(existing, hostWindow);
        this.pushBubblesOverlayStateToView(existing, state);
      }
      return;
    }

    if (!hostWindow || hostWindow.isDestroyed()) {
      return;
    }

    const overlay = this.ensureBubblesOverlayView(hostWindow);
    if (!overlay) {
      return;
    }
    overlay.visible = true;
    this.pushBubblesOverlayStateToView(overlay, state);
    if (overlay.bounds) {
      this.applyBubblesOverlayVisibility(overlay, hostWindow);
    }
  }

  /** Called by BrowserBubblesOverlayShell once mounted and subscribed to IPC. */
  markBubblesOverlayReady(): void {
    const overlay = this.bubblesOverlay;
    if (!overlay || overlay.closed || overlay.webContents.isDestroyed()) {
      return;
    }
    overlay.ready = true;
    if (this.lastBubblesOverlayState) {
      this.pushBubblesOverlayStateToView(overlay, this.lastBubblesOverlayState);
    }
  }

  /**
   * Applies the tight click-through bounding rect measured by the bubbles overlay
   * renderer (relative to the host window) and stacks the overlay above the
   * active webpage tab. Zero-sized rects hide the view cleanly.
   */
  setBubblesOverlayBounds(rawBounds: ViewportRect): void {
    const sanitized = sanitizeBounds(rawBounds);
    if (!sanitized) {
      return;
    }
    const overlay = this.bubblesOverlay;
    if (!overlay || overlay.closed || overlay.webContents.isDestroyed()) {
      return;
    }
    overlay.bounds = sanitized;
    const hostWindow = this.getHostWindow();
    if (!overlay.visible || sanitized.width <= 0 || sanitized.height <= 0) {
      this.hideBubblesOverlayView(overlay, hostWindow);
      return;
    }
    this.applyBubblesOverlayVisibility(overlay, hostWindow);
  }

  /** Explicitly hides the floating bubbles overlay view without destroying it. */
  hideBubblesOverlay(): void {
    const overlay = this.bubblesOverlay;
    if (!overlay || overlay.closed || overlay.webContents.isDestroyed()) {
      return;
    }
    overlay.visible = false;
    this.hideBubblesOverlayView(overlay, this.getHostWindow());
  }

  dispatchBubblesOverlayAction(action: BrowserBubblesOverlayAction): void {
    if (!action || typeof action !== 'object') return;
    try {
      this.onBubblesOverlayAction?.(action);
    } catch {
      // ignore listener errors
    }
  }

  private hideBubblesOverlayView(
    overlay: ManagedBubblesOverlay,
    hostWindow: BrowserWindow | null,
  ): void {
    if (overlay.closed || overlay.webContents.isDestroyed()) return;
    const wasFocused = overlay.webContents.isFocused();
    if (overlay.viewVisible) {
      overlay.view.setVisible(false);
      overlay.viewVisible = false;
    }
    applyViewBoundsIfChanged(overlay, { x: 0, y: 0, width: 0, height: 0 });
    this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
  }

  private applyBubblesOverlayVisibility(
    overlay: ManagedBubblesOverlay,
    hostWindow: BrowserWindow | null,
  ): void {
    if (overlay.closed || overlay.webContents.isDestroyed()) return;
    if (!overlay.visible) {
      this.hideBubblesOverlayView(overlay, hostWindow);
      return;
    }
    const rect = overlay.bounds ? this.toClampedElectronRect(overlay.bounds, hostWindow) : null;
    if (!rect || rect.width <= 0 || rect.height <= 0) {
      this.hideBubblesOverlayView(overlay, hostWindow);
      return;
    }
    if (!overlay.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      this.addOrPromoteChildView(hostWindow, overlay.view);
      overlay.attachedToWindow = true;
    }
    this.keepOverlaysAboveWebpage(hostWindow);
    applyViewBoundsIfChanged(overlay, rect);
    if (!overlay.viewVisible) {
      overlay.view.setVisible(true);
      overlay.viewVisible = true;
    }
  }

  private destroyBubblesOverlay(): void {
    const overlay = this.bubblesOverlay;
    if (!overlay) return;

    this.bubblesOverlay = null;
    overlay.closed = true;
    overlay.visible = false;

    const hostWindow = this.attachedHostWindow ?? this.getHostWindow();
    const wasFocused = !overlay.webContents.isDestroyed() && overlay.webContents.isFocused();
    overlay.view.setVisible(false);
    overlay.viewVisible = false;

    if (overlay.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      this.removeTrackedChildView(hostWindow, overlay.view);
      overlay.attachedToWindow = false;
    }
    overlay.lastAppliedBounds = undefined;

    if (!overlay.webContents.isDestroyed()) {
      try {
        overlay.webContents.close({ waitForBeforeUnload: false });
      } catch {
        // ignore
      }
    }

    this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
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

  private handleGetAiExtensionPopup(): AiExtensionPopupState {
    const popup = this.getAiAuthorizedExtensionPopup();
    if (!popup) {
      return { open: false };
    }
    const alive = !popup.webContents.isDestroyed();
    const currentUrl = alive ? popup.webContents.getURL() || popup.url : popup.url;
    const currentTitle = alive ? popup.webContents.getTitle() || popup.title : popup.title;
    return {
      open: true,
      tabId: popup.tabId,
      extensionId: popup.extensionId,
      name: popup.name,
      title: currentTitle || popup.name,
      url: currentUrl,
      allowAiChat: true,
    };
  }

  async triggerExtension(
    id: string,
    opts?: { fromAi?: boolean; openInTab?: boolean },
  ): Promise<TriggerBrowserExtensionResult> {
    if (!this.extensionManager) {
      throw new Error('Browser extensions are not initialized');
    }
    const openInTab = Boolean(opts?.openInTab);
    await this.ensureDefaultExtensionSession();
    const activeTab = this.findActiveManagedTab();
    const activeTabDesc: ChromeTabDescriptor = activeTab
      ? this.describeChromeTab(activeTab)
      : {
          id: -1,
          index: 0,
          windowId: describeElectronWindow(this.getHostWindow()).id,
          groupId: -1,
          active: true,
          highlighted: true,
          selected: true,
          pinned: false,
          audible: false,
          discarded: false,
          autoDiscardable: true,
          incognito: false,
          url: 'about:blank',
          title: '',
          status: 'complete',
          mutedInfo: { muted: false, reason: 'user' },
        };

    const result = await this.extensionManager.triggerExtension(id, {
      fromAi: Boolean(opts?.fromAi),
      openInTab,
      openPopup: async (rec, url) => this.openExtensionPopup(rec.id, url),
      openTabUrl: (url) => this.openExtensionTab(url),
      resolveSidePanelPath: (rec) => {
        const runtimeKey = (rec.runtimeId || rec.id).toLowerCase();
        const effective = this.extensionApiBridge.getEffectiveSidePanelOptions(
          runtimeKey,
          activeTab ? activeTab.webContents.id : undefined,
        );
        return effective.enabled ? effective.path : undefined;
      },
      onActionClicked: (rec) => {
        const targetExtId = (rec.runtimeId || rec.id).toLowerCase();
        this.extensionApiBridge.broadcastEvent('action.onClicked', [activeTabDesc], targetExtId);
      },
    });
    if (openInTab && this.extensionPopup?.extensionId === result.id) {
      this.closeExtensionPopup();
    } else if (
      !openInTab &&
      result.action === 'opened_popup' &&
      this.extensionPopup &&
      !this.extensionPopup.closed &&
      this.extensionPopup.extensionId === result.id
    ) {
      const popup = this.extensionPopup;
      await this.waitForExtensionPopupReady(popup);
      const state = this.getExtensionPopupState();
      if (state.open && state.extensionId === result.id) {
        return {
          ...result,
          tabId: state.tabId ?? popup.tabId,
          popupOpen: true,
          url: state.url || result.url,
          title: state.title || popup.name,
          popup: state,
        };
      }
    }
    return result;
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
    const openInTab = Boolean(params.openInTab ?? params.open_in_tab);
    return this.triggerExtension(id, { fromAi: true, openInTab });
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

  /**
   * Electron 45's WebContents::EnableDeviceEmulation (+0x2e1d2f0) and
   * WebContents::DisableDeviceEmulation (+0x2e1d340) dereference
   * RenderFrameHostImpl::GetView() without a null check (NULL + 0x170 SIGSEGV).
   * GetView() returns nullptr when a WebContentsView has no live renderer yet
   * (before loadURL initializes a RenderWidgetHostView) or after a renderer
   * crash (render-process-gone). Guard every native call behind this check.
   */
  private canSafelyUseDeviceEmulation(tab: ManagedTab): boolean {
    if (tab.closed || !tab.attachedToWindow) return false;
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed()) return false;
    if (typeof wc.isCrashed === 'function' && wc.isCrashed()) return false;
    if (typeof wc.getOSProcessId === 'function') {
      const osPid = wc.getOSProcessId();
      if (!Number.isFinite(osPid) || osPid <= 0) {
        return false;
      }
    }
    return true;
  }

  private clearPendingEmulationTimer(tab: ManagedTab): void {
    if (tab.pendingEmulationTimer !== undefined) {
      clearTimeout(tab.pendingEmulationTimer);
      tab.pendingEmulationTimer = undefined;
    }
  }

  private applyUserAgentIfChanged(
    tab: ManagedTab,
    nextUA: string,
    isMobileApplied: boolean,
  ): void {
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed() || typeof wc.setUserAgent !== 'function') {
      tab.mobileUserAgentApplied = isMobileApplied;
      return;
    }
    if (nextUA === '') {
      if (!tab.mobileUserAgentApplied && tab.lastAppliedUserAgent === undefined) {
        return;
      }
      if (tab.lastAppliedUserAgent === '') {
        tab.mobileUserAgentApplied = false;
        return;
      }
    } else if (tab.lastAppliedUserAgent === nextUA) {
      tab.mobileUserAgentApplied = isMobileApplied;
      return;
    }
    try {
      wc.setUserAgent(nextUA);
      tab.lastAppliedUserAgent = nextUA;
      tab.mobileUserAgentApplied = isMobileApplied;
    } catch {
      // ignore
    }
  }

  private safeEnableDeviceEmulation(
    tab: ManagedTab,
    params: Electron.Parameters,
  ): boolean {
    if (!this.canSafelyUseDeviceEmulation(tab)) {
      return false;
    }
    const wc = tab.webContents;
    if (typeof wc.enableDeviceEmulation !== 'function') {
      return false;
    }
    const nextEmulation: AppliedDeviceEmulationParams = {
      screenPosition: params.screenPosition === 'mobile' ? 'mobile' : 'desktop',
      width: params.screenSize.width,
      height: params.screenSize.height,
      deviceScaleFactor: params.deviceScaleFactor ?? 0,
    };
    if (tab.deviceEmulationEnabled && sameEmulationParams(tab.lastAppliedEmulation, nextEmulation)) {
      tab.pendingDeviceEmulationSync = false;
      return true;
    }
    try {
      wc.enableDeviceEmulation(params);
      tab.deviceEmulationEnabled = true;
      tab.pendingDeviceEmulationSync = false;
      tab.lastAppliedEmulation = nextEmulation;
      return true;
    } catch {
      return false;
    }
  }

  private safeDisableDeviceEmulation(tab: ManagedTab): boolean {
    this.clearPendingEmulationTimer(tab);
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed() || (typeof wc.isCrashed === 'function' && wc.isCrashed())) {
      tab.deviceEmulationEnabled = false;
      tab.pendingDeviceEmulationSync = false;
      tab.lastAppliedEmulation = undefined;
      return true;
    }
    if (!this.canSafelyUseDeviceEmulation(tab)) {
      return false;
    }
    if (typeof wc.disableDeviceEmulation !== 'function') {
      tab.deviceEmulationEnabled = false;
      tab.pendingDeviceEmulationSync = false;
      tab.lastAppliedEmulation = undefined;
      return true;
    }
    try {
      wc.disableDeviceEmulation();
    } catch {
      // ignore device emulation errors on closing or unsupported views
    }
    tab.deviceEmulationEnabled = false;
    tab.pendingDeviceEmulationSync = false;
    tab.lastAppliedEmulation = undefined;
    return true;
  }

  private flushPendingDeviceEmulation(tab: ManagedTab): void {
    if (!tab.pendingDeviceEmulationSync) return;
    if (!this.canSafelyUseDeviceEmulation(tab)) return;
    if (this.viewportPreset !== 'desktop') {
      this.applyViewportPresetToTab(tab);
      return;
    }
    if (this.wantsDeviceEmulation(tab.viewport) || tab.deviceEmulationEnabled) {
      this.applyViewport(tab, tab.viewport);
      return;
    }
    tab.pendingDeviceEmulationSync = false;
  }

  private scheduleViewportPresetEmulationSync(tab: ManagedTab): void {
    if (tab.closed || this.viewportPreset === 'desktop') {
      this.clearPendingEmulationTimer(tab);
      return;
    }
    const boundsHeight = this.resolveTabBoundsHeight(tab);
    const isMobile = this.viewportPreset === 'mobile';
    const width = isMobile ? 390 : 768;
    const height = isMobile ? Math.max(660, boundsHeight) : Math.max(720, boundsHeight);
    const desired: AppliedDeviceEmulationParams = {
      screenPosition: 'mobile',
      width,
      height,
      deviceScaleFactor: 0,
    };
    if (tab.deviceEmulationEnabled && sameEmulationParams(tab.lastAppliedEmulation, desired)) {
      return;
    }
    this.clearPendingEmulationTimer(tab);
    if (this.resizeEmulationDebounceMs <= 0) {
      this.applyViewportPresetToTab(tab);
      return;
    }
    tab.pendingEmulationTimer = setTimeout(() => {
      tab.pendingEmulationTimer = undefined;
      if (!tab.closed && this.viewportPreset !== 'desktop') {
        this.applyViewportPresetToTab(tab);
      }
    }, this.resizeEmulationDebounceMs);
    if (typeof tab.pendingEmulationTimer.unref === 'function') {
      tab.pendingEmulationTimer.unref();
    }
  }

  private applyViewportPresetToTab(tab: ManagedTab): void {
    this.clearPendingEmulationTimer(tab);
    if (tab.closed) return;
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed()) return;

    const preset = this.viewportPreset;

    if (preset === 'desktop') {
      if (tab.deviceEmulationEnabled) {
        if (!this.safeDisableDeviceEmulation(tab)) {
          tab.pendingDeviceEmulationSync = true;
        }
      } else {
        tab.pendingDeviceEmulationSync = false;
      }
      if (tab.mobileUserAgentApplied) {
        this.applyUserAgentIfChanged(tab, '', false);
      }
      return;
    }

    const boundsHeight = this.resolveTabBoundsHeight(tab);
    const isMobile = preset === 'mobile';
    const width = isMobile ? 390 : 768;
    const height = isMobile ? Math.max(660, boundsHeight) : Math.max(720, boundsHeight);
    const presetUA = isMobile
      ? buildMobileBrowserUserAgent(process.versions.chrome)
      : buildTabletBrowserUserAgent(process.versions.chrome);

    this.applyUserAgentIfChanged(tab, presetUA, true);

    const applied = this.safeEnableDeviceEmulation(tab, {
      screenPosition: 'mobile',
      screenSize: { width, height },
      viewSize: { width, height },
      viewPosition: { x: 0, y: 0 },
      deviceScaleFactor: 0,
      scale: 1,
    });
    if (!applied && typeof wc.enableDeviceEmulation === 'function') {
      tab.pendingDeviceEmulationSync = true;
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
    this.zOrderHostWindow = targetWin && !targetWin.isDestroyed() ? targetWin : null;
    this.childViewZOrder = [];
    const reparentedWcIds: number[] = [];

    for (const tab of this.tabs.values()) {
      if (tab.closed) continue;
      this.clearPendingEmulationTimer(tab);
      this.releaseCdpFocusLease(tab, false);
      this.revokeTabFocusAuthorization(tab);
      this.clearPendingFocusVerify(tab);
      tab.view.setVisible(false);
      tab.viewVisible = false;
      tab.lastAppliedBounds = undefined;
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
          this.addOrPromoteChildView(targetWin, tab.view);
          tab.attachedToWindow = true;
          applyViewBoundsIfChanged(tab, { x: 0, y: 0, width: 0, height: 0 });
          if (!tab.webContents.isDestroyed()) {
            reparentedWcIds.push(tab.webContents.id);
          }
          this.flushPendingDeviceEmulation(tab);
          if (!this.isHeadlessTest) {
            this.restoreHostFocusIfStolen(tab, targetWin, targetHostWasFocused);
          }
        } catch {
          tab.attachedToWindow = false;
        }
      }
    }
    if (targetWin && !targetWin.isDestroyed() && reparentedWcIds.length > 0) {
      this.extensionApiBridge.handleTabsReparented(
        describeElectronWindow(targetWin).id,
        reparentedWcIds,
      );
    }

    // Reparent the transparent bubblesOverlayView cleanly alongside browser tabs (above webpage tabs).
    const bubbles = this.bubblesOverlay;
    if (bubbles && !bubbles.closed && !bubbles.webContents.isDestroyed()) {
      bubbles.view.setVisible(false);
      bubbles.viewVisible = false;
      bubbles.lastAppliedBounds = undefined;
      if (bubbles.attachedToWindow && prevWin && !prevWin.isDestroyed()) {
        try {
          prevWin.contentView.removeChildView(bubbles.view);
        } catch {
          // ignore if already removed during window close
        }
        bubbles.attachedToWindow = false;
      }
      if (targetWin && !targetWin.isDestroyed()) {
        try {
          this.addOrPromoteChildView(targetWin, bubbles.view);
          bubbles.attachedToWindow = true;
          applyViewBoundsIfChanged(bubbles, { x: 0, y: 0, width: 0, height: 0 });
        } catch {
          bubbles.attachedToWindow = false;
        }
      }
    }

    // Reparent the dedicated extensionPopupView cleanly alongside browser tabs.
    const popup = this.extensionPopup;
    if (popup && !popup.closed && !popup.webContents.isDestroyed()) {
      popup.view.setVisible(false);
      popup.viewVisible = false;
      popup.lastAppliedBounds = undefined;
      if (popup.attachedToWindow && prevWin && !prevWin.isDestroyed()) {
        try {
          prevWin.contentView.removeChildView(popup.view);
        } catch {
          // ignore if already removed during window close
        }
        popup.attachedToWindow = false;
      }
      if (targetWin && !targetWin.isDestroyed()) {
        try {
          this.addOrPromoteChildView(targetWin, popup.view);
          popup.attachedToWindow = true;
          applyViewBoundsIfChanged(popup, { x: 0, y: 0, width: 0, height: 0 });
        } catch {
          popup.attachedToWindow = false;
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
          this.releaseCdpFocusLease(tab, false);
          this.revokeTabFocusAuthorization(tab);
          this.clearPendingFocusVerify(tab);
          const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
          if (tab.viewVisible) {
            tab.view.setVisible(false);
            tab.viewVisible = false;
          }
          if (this.topVisibleTabId === tab.tabId) {
            this.topVisibleTabId = null;
          }
          this.restoreMainWindowFocusIfNeeded(win, wasFocused);
        } else {
          const boundsChanged = applyViewBoundsIfChanged(tab, clamped);
          if (clamped.height > 0) {
            this.lastBoundsHeight = clamped.height;
          }
          if (boundsChanged && this.viewportPreset !== 'desktop') {
            this.scheduleViewportPresetEmulationSync(tab);
          }
        }
      }

      if (this.bubblesOverlay && !this.bubblesOverlay.closed && this.bubblesOverlay.visible && this.bubblesOverlay.bounds) {
        this.applyBubblesOverlayVisibility(this.bubblesOverlay, win);
      }

      if (this.extensionPopup && !this.extensionPopup.closed && this.extensionPopup.bounds) {
        this.applyExtensionPopupVisibility(this.extensionPopup, win, false);
      }
    };

    const onHostWindowFocus = () => {
      if (win.isDestroyed()) return;
      this.extensionApiBridge.broadcastEvent('windows.onFocusChanged', [
        describeElectronWindow(win).id,
      ]);
      if (this.isHeadlessTest) return;
      for (const tab of this.tabs.values()) {
        if (tab.closed || tab.webContents.isDestroyed()) continue;
        if (tab.webContents.isFocused() && !this.shouldAllowTabFocus(tab)) {
          this.bounceUnauthorizedTabFocus(tab);
          return;
        }
      }
    };

    const onHostWindowBlur = () => {
      if (win.isDestroyed()) return;
      this.extensionApiBridge.broadcastEvent('windows.onFocusChanged', [-1]);
    };

    const onHostWebContentsFocus = () => {
      if (this.restoringHostFocus || this.authorizingTabFocus) return;
      for (const tab of this.tabs.values()) {
        if (tab.cdpTemporaryFocus) {
          this.releaseCdpFocusLease(tab, false);
        }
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
    win.on('blur', onHostWindowBlur);

    const hostWc = win.webContents;
    if (hostWc && typeof hostWc.on === 'function') {
      hostWc.on('focus', onHostWebContentsFocus);
      hostWc.on('before-mouse-event', onHostBeforeMouseEvent);
      hostWc.on('input-event', onHostInputEvent);
      hostWc.on('before-input-event', onHostBeforeInputEvent);
    }

    const onClosed = () => {
      if (this.extensionPopup) {
        this.closeExtensionPopupInternal(false);
      }
      this.detachMainWindow();
    };
    win.once('closed', onClosed);

    this.detachWindowListeners = () => {
      if (!win.isDestroyed()) {
        for (const ev of events) {
          win.off(ev as 'resize', clampVisibleTabs);
        }
        win.off('focus', onHostWindowFocus);
        win.off('blur', onHostWindowBlur);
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

  /** Tears down all active WebContentsView tabs and extension popup (e.g. on app quit). */
  shutdownAll(): void {
    this.closeExtensionPopupInternal(false);
    this.destroyBubblesOverlay();
    const ids = Array.from(this.tabs.keys());
    for (const tabId of ids) {
      this.destroyTab(tabId, false);
    }
    this.extensionApiBridge.shutdown();
    this.detachMainWindow();
    this.zOrderHostWindow = null;
    this.childViewZOrder = [];
    if (this.unsubscribeExtensionDeactivated) {
      this.unsubscribeExtensionDeactivated();
      this.unsubscribeExtensionDeactivated = null;
    }
    if (this.unsubscribeAllowAiChatChanged) {
      this.unsubscribeAllowAiChatChanged();
      this.unsubscribeAllowAiChatChanged = null;
    }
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

    return {
      chromiumVersion: process.versions.chrome ?? '',
    };
  }

  private handleShutdown(): { ok: boolean } {
    this.recordingTelemetryEnabled = false;
    this.shutdownAll();
    return { ok: true };
  }

  private handleSetRecordingTelemetryEnabled(rawParams: unknown): { ok: boolean; active: boolean } {
    const params = asRecord(rawParams);
    const active = Boolean(params.active);
    this.recordingTelemetryEnabled = active;
    if (active) {
      for (const tab of this.tabs.values()) {
        if (tab.visible && !tab.closed) {
          this.maybeInjectRecordingFocusTelemetry(tab);
        } else if (tab.recordingTelemetryInjected) {
          this.teardownRecordingFocusTelemetry(tab);
        }
      }
    } else {
      for (const tab of this.tabs.values()) {
        this.teardownRecordingFocusTelemetry(tab);
      }
    }
    return { ok: true, active };
  }

  isRecordingTelemetryEnabled(): boolean {
    return this.recordingTelemetryEnabled;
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

    const liveHostWindow = this.getHostWindow();
    if (!liveHostWindow || liveHostWindow.isDestroyed()) {
      throw new Error('Main window is not available');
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
    const normalizedViewportPreset = String(viewport.preset ?? '').trim().toLowerCase();
    const wantsPresetUA = this.viewportPreset === 'mobile' || this.viewportPreset === 'tablet';
    const wantsViewportMobileUA =
      this.wantsDeviceEmulation(viewport) &&
      (Boolean(viewport.mobile) || normalizedViewportPreset === 'tablet');
    const wantsMobileUA = wantsPresetUA || wantsViewportMobileUA;

    // Desktop tabs inherit app.userAgentFallback without calling wc.setUserAgent()
    // so Chromium's native navigator.userAgentData and Sec-CH-UA metadata stay intact.
    // Apply the mobile/tablet UA before loadURL so the initial request uses the
    // right UA and Sec-CH-UA-Mobile headers without invoking enableDeviceEmulation
    // before the renderer's RenderWidgetHostView exists.
    let initialAppliedUserAgent: string | undefined;
    if (wantsMobileUA) {
      const initialPresetUA =
        this.viewportPreset === 'tablet' ||
        (!wantsPresetUA && normalizedViewportPreset === 'tablet')
          ? buildTabletBrowserUserAgent(process.versions.chrome)
          : buildMobileBrowserUserAgent(process.versions.chrome);
      try {
        if (typeof wc.setUserAgent === 'function') {
          wc.setUserAgent(initialPresetUA);
          initialAppliedUserAgent = initialPresetUA;
        }
      } catch {
        // ignore
      }
    }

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
      cdpTemporaryFocus: false,
      cdpFocusEmulationActive: false,
      deviceEmulationEnabled: false,
      pendingDeviceEmulationSync: false,
      mobileUserAgentApplied: wantsMobileUA,
      ...(initialAppliedUserAgent !== undefined ? { lastAppliedUserAgent: initialAppliedUserAgent } : {}),
      cdpNewDocumentScriptIds: new Set<string>(),
      cdpBindingNames: new Set<string>(),
      lastFindQuery: '',
      cwsChannelPrefix: `__EDZET_CWS_ACTION__:${crypto.randomBytes(12).toString('hex')}:`,
      recordingTelemetryChannelPrefix: `__EDZET_REC_FOCUS__:${crypto.randomBytes(12).toString('hex')}:`,
      recordingTelemetryInjected: false,
      closed: false,
    };

    this.tabs.set(tabId, tab);
    this.tabsByWebContentsId.set(wc.id, tab);
    for (const waiter of Array.from(this.pendingExtensionCreatedTabWaiters)) {
      waiter(tab);
    }

    this.wireTabEvents(tab);

    // Always hide BEFORE attaching to contentView so background or no-follow
    // agent tabs never flash visibly or steal clicks/focus over the Studio UI.
    const hostWasFocused = this.isHostWebContentsFocused(liveHostWindow);
    view.setVisible(false);
    this.addOrPromoteChildView(liveHostWindow, view);
    tab.attachedToWindow = true;
    if (bounds) {
      const clampedBounds = this.toClampedElectronRect(bounds, liveHostWindow);
      applyViewBoundsIfChanged(tab, clampedBounds);
      if (clampedBounds.height > 0) {
        this.lastBoundsHeight = clampedBounds.height;
      } else if (bounds.height > 0) {
        this.lastBoundsHeight = Math.round(bounds.height);
      }
    } else {
      applyViewBoundsIfChanged(tab, { x: 0, y: 0, width: 0, height: 0 });
    }
    this.applyTabVisibility(tab, hostWasFocused);
    if (!tab.visible && !this.isHeadlessTest) {
      this.restoreHostFocusIfStolen(tab, liveHostWindow, hostWasFocused);
    }

    if (zoom !== 1) {
      wc.setZoomFactor(zoom);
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

    // Apply device emulation ONLY after loadURL has started; if the renderer
    // process is not yet live (osPid === 0 in Electron 45), this marks
    // pendingDeviceEmulationSync and flushes automatically on did-navigate /
    // dom-ready / did-finish-load once RenderWidgetHostView exists.
    if (this.viewportPreset !== 'desktop') {
      this.applyViewportPresetToTab(tab);
    } else if (this.wantsDeviceEmulation(viewport)) {
      this.applyViewport(tab, tab.viewport);
    }

    return this.buildTabState(tab);
  }

  private handleCloseTab(rawParams: unknown): { ok: boolean } {
    const tabId = requireTabId(rawParams);
    if (isExtensionPopupTabId(tabId)) {
      this.requireAiAuthorizedExtensionPopup(tabId);
      this.closeExtensionPopupInternal(true);
      return { ok: true };
    }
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
    if (isSensitiveAuthUrl(url)) {
      await this.detachTabDebuggerAsync(tab, true, 'auth_navigation');
    }
    if (tab.closed || tab.webContents.isDestroyed()) {
      return { ok: false };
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
    const tabId = requireTabId(params);
    if (isExtensionPopupTabId(tabId)) {
      const popup = this.requireAiAuthorizedExtensionPopup(tabId);
      if (params.ignoreCache) {
        popup.webContents.reloadIgnoringCache();
      } else {
        popup.webContents.reload();
      }
      return { ok: true };
    }
    const tab = this.requireTab(tabId);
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

  /**
   * Direct preload IPC fast-path for browser viewport bounds updates.
   * Sanitizes, clamps, and dirty-checks bounds directly in Electron without
   * waiting on a Go round-trip, keeping pane drag/resize butter-smooth.
   */
  setViewportBoundsDirect(rawBounds: ViewportRect, visible?: boolean): boolean {
    const bounds = sanitizeBounds(rawBounds);
    if (!bounds) {
      return false;
    }

    let target: ManagedTab | null = null;
    if (this.topVisibleTabId) {
      const top = this.tabs.get(this.topVisibleTabId);
      if (top && !top.closed && !top.webContents.isDestroyed() && top.visible) {
        target = top;
      }
    }
    if (!target) {
      for (const candidate of this.tabs.values()) {
        if (!candidate.closed && !candidate.webContents.isDestroyed() && candidate.visible) {
          target = candidate;
          break;
        }
      }
    }
    if (!target) {
      return false;
    }

    target.bounds = bounds;
    const hostWindow = this.getHostWindow();
    const rect = this.toClampedElectronRect(bounds, hostWindow);
    if (rect.height > 0) {
      this.lastBoundsHeight = rect.height;
    } else if (bounds.height > 0) {
      this.lastBoundsHeight = Math.round(bounds.height);
    }

    if (visible === false || rect.width <= 0 || rect.height <= 0) {
      this.releaseCdpFocusLease(target, false);
      this.revokeTabFocusAuthorization(target);
      this.clearPendingFocusVerify(target);
      const wasFocused = !target.webContents.isDestroyed() && target.webContents.isFocused();
      if (target.viewVisible) {
        target.view.setVisible(false);
        target.viewVisible = false;
      }
      if (this.topVisibleTabId === target.tabId) {
        this.topVisibleTabId = null;
      }
      if (rect.width === 0 || rect.height === 0) {
        applyViewBoundsIfChanged(target, rect);
      }
      this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
      return true;
    }

    const boundsChanged = !sameElectronRect(target.lastAppliedBounds, rect);
    this.showTabView(target, rect, hostWindow);
    if (boundsChanged && this.viewportPreset !== 'desktop') {
      this.scheduleViewportPresetEmulationSync(target);
    }
    return true;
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
        this.releaseCdpFocusLease(tab, false);
        this.revokeTabFocusAuthorization(tab);
        this.clearPendingFocusVerify(tab);
        const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
        if (tab.viewVisible) {
          tab.view.setVisible(false);
          tab.viewVisible = false;
        }
        if (this.topVisibleTabId === tab.tabId) {
          this.topVisibleTabId = null;
        }
        applyViewBoundsIfChanged(tab, rect);
        this.restoreMainWindowFocusIfNeeded(hostWindow, wasFocused);
      } else {
        this.showTabView(tab, rect, hostWindow);
      }
    } else {
      // Keep non-empty bounds applied on hidden tabs so background CDP layout
      // and screenshots have accurate viewport dimensions without showing the view.
      if (tab.viewVisible) {
        tab.view.setVisible(false);
        tab.viewVisible = false;
      }
      if (rect.width > 0 && rect.height > 0) {
        applyViewBoundsIfChanged(tab, rect);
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
      this.releaseCdpFocusLease(other, false);
      this.revokeTabFocusAuthorization(other);
      this.clearPendingFocusVerify(other);
      this.teardownRecordingFocusTelemetry(other);
      if (other.visible) {
        other.visible = false;
      }
      if (other.viewVisible) {
        other.view.setVisible(false);
        other.viewVisible = false;
      }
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

  private clearCdpFocusLeaseTimer(tab: ManagedTab): void {
    if (tab.cdpFocusLeaseTimer !== undefined) {
      clearTimeout(tab.cdpFocusLeaseTimer);
      tab.cdpFocusLeaseTimer = undefined;
    }
  }

  private armCdpFocusLeaseTimer(tab: ManagedTab): void {
    this.clearCdpFocusLeaseTimer(tab);
    if (tab.closed || this.isHeadlessTest || !tab.cdpTemporaryFocus) {
      return;
    }
    tab.cdpFocusLeaseTimer = setTimeout(() => {
      tab.cdpFocusLeaseTimer = undefined;
      this.releaseCdpFocusLease(tab, true);
    }, this.cdpFocusLeaseIdleMs);
    if (typeof tab.cdpFocusLeaseTimer.unref === 'function') {
      tab.cdpFocusLeaseTimer.unref();
    }
  }

  private releaseCdpFocusLease(tab: ManagedTab, restoreHostFocus: boolean): void {
    this.clearCdpFocusLeaseTimer(tab);
    if (!tab.cdpTemporaryFocus) {
      return;
    }
    tab.cdpTemporaryFocus = false;
    if (
      restoreHostFocus &&
      !tab.closed &&
      !this.isHeadlessTest &&
      !this.shouldAllowTabFocus(tab) &&
      !tab.webContents.isDestroyed() &&
      tab.webContents.isFocused()
    ) {
      this.bounceUnauthorizedTabFocus(tab);
    }
  }

  private revokeTabFocusAuthorization(tab: ManagedTab): void {
    tab.userFocusAuthorized = false;
    tab.lastUserPointerDownAt = 0;
    tab.focusBounced = false;
  }

  private clearAllTabFocusAuthorizations(): void {
    for (const tab of this.tabs.values()) {
      this.releaseCdpFocusLease(tab, true);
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
      this.addOrPromoteChildView(hostWindow, tab.view);
      tab.attachedToWindow = true;
      // Keep bubblesOverlayView and extensionPopupView above the active webpage tab in z-order.
      this.keepOverlaysAboveWebpage(hostWindow);
    }
    applyViewBoundsIfChanged(tab, rect);
    if (!tab.viewVisible || needsPromote) {
      if (!tab.viewVisible) {
        tab.view.setVisible(true);
        tab.viewVisible = true;
      }
      this.topVisibleTabId = tab.tabId;
      this.emitChromeTabActivated(tab);
      if (this.recordingTelemetryEnabled) {
        this.maybeInjectRecordingFocusTelemetry(tab);
      }
    }
    this.restoreHostFocusIfStolen(tab, hostWindow, hostWasFocused);
  }

  private applyTabVisibility(tab: ManagedTab, hostWasFocusedOverride?: boolean): void {
    const hostWindow = this.getHostWindow();
    if (!tab.visible) {
      this.releaseCdpFocusLease(tab, false);
      this.revokeTabFocusAuthorization(tab);
      this.clearPendingFocusVerify(tab);
      this.teardownRecordingFocusTelemetry(tab);
      const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
      if (tab.viewVisible) {
        tab.view.setVisible(false);
        tab.viewVisible = false;
      }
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
      if (tab.viewVisible) {
        tab.view.setVisible(false);
        tab.viewVisible = false;
      }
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
    const tabId = requireTabId(params);
    const wc = isExtensionPopupTabId(tabId)
      ? this.requireAiAuthorizedExtensionPopup(tabId).webContents
      : this.requireTab(tabId).webContents;
    const accept = Boolean(params.accept);
    const promptText = typeof params.promptText === 'string' ? params.promptText : undefined;

    const dbg = wc.debugger;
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
      if (!wasAttached && !wc.isDestroyed() && dbg.isAttached()) {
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

  private async handleCdpAttach(rawParams: unknown): Promise<{ ok: boolean; tabId: string }> {
    const tabId = requireTabId(rawParams);
    if (isExtensionPopupTabId(tabId)) {
      const popup = this.requireAiAuthorizedExtensionPopup(tabId);
      this.attachPopupDebugger(popup);
      await this.ensurePopupHiddenCdpViewport(popup);
      return { ok: true, tabId: popup.tabId };
    }
    const tab = this.requireTab(tabId);
    this.attachTabDebugger(tab);
    return { ok: true, tabId: tab.tabId };
  }

  private async handleCdpDetach(rawParams: unknown): Promise<{ ok: boolean }> {
    const tabId = requireTabId(rawParams);
    if (isExtensionPopupTabId(tabId)) {
      if (this.extensionPopup && this.extensionPopup.tabId === tabId) {
        await this.detachPopupDebuggerAsync(this.extensionPopup, false);
      }
      return { ok: true };
    }
    const tab = this.tabs.get(tabId);
    if (tab) {
      await this.detachTabDebuggerAsync(tab, false);
    }
    return { ok: true };
  }

  private async handleCaptureViewportPreview(rawParams: unknown): Promise<{ dataUrl: string }> {
    const tabId = requireTabId(rawParams);
    const targetWc = isExtensionPopupTabId(tabId)
      ? this.getAiAuthorizedExtensionPopup(tabId)?.webContents
      : (() => {
          const tab = this.tabs.get(tabId);
          return tab && !tab.closed && !tab.webContents.isDestroyed() ? tab.webContents : undefined;
        })();
    if (!targetWc || targetWc.isDestroyed()) {
      return { dataUrl: '' };
    }
    if (typeof targetWc.isCrashed === 'function' && targetWc.isCrashed()) {
      return { dataUrl: '' };
    }
    if (typeof targetWc.capturePage !== 'function') {
      return { dataUrl: '' };
    }
    try {
      const img = await targetWc.capturePage();
      if (!img || (typeof img.isEmpty === 'function' && img.isEmpty())) {
        return { dataUrl: '' };
      }
      const jpeg = img.toJPEG(75);
      if (!jpeg || jpeg.length === 0) {
        return { dataUrl: '' };
      }
      return { dataUrl: `data:image/jpeg;base64,${jpeg.toString('base64')}` };
    } catch {
      return { dataUrl: '' };
    }
  }

  private async ensureCdpFocusEmulation(target: {
    webContents: WebContents;
    cdpFocusEmulationActive: boolean;
    closed: boolean;
  }): Promise<void> {
    if (target.closed || target.cdpFocusEmulationActive || target.webContents.isDestroyed()) {
      return;
    }
    const dbg = target.webContents.debugger;
    if (!dbg.isAttached()) {
      return;
    }
    target.cdpFocusEmulationActive = true;
    try {
      await dbg.sendCommand('Emulation.setFocusEmulationEnabled', { enabled: true });
    } catch {
      target.cdpFocusEmulationActive = false;
    }
  }

  private async handleCdpSendCommand(rawParams: unknown): Promise<unknown> {
    const params = asRecord(rawParams);
    const tabId = requireTabId(params);
    const method = String(params.method ?? '').trim();
    if (!method) {
      throw new Error('browser.cdpSendCommand requires method');
    }

    const cmdParams =
      params.params && typeof params.params === 'object' && !Array.isArray(params.params)
        ? params.params
        : undefined;
    const sessionId =
      typeof params.sessionId === 'string' && params.sessionId.trim()
        ? params.sessionId.trim()
        : undefined;
    const needsFocus = isCdpFocusRequiredCommand(method, cmdParams);

    if (isExtensionPopupTabId(tabId)) {
      const popup = this.requireAiAuthorizedExtensionPopup(tabId);
      this.attachPopupDebugger(popup);
      await this.ensurePopupHiddenCdpViewport(popup);
      if (needsFocus) {
        await this.ensureCdpFocusEmulation(popup);
        const hostWindow = this.getHostWindow();
        if (
          !popup.closed &&
          popup.attachedToWindow &&
          popup.viewVisible &&
          !popup.webContents.isDestroyed() &&
          hostWindow &&
          !hostWindow.isDestroyed() &&
          hostWindow.isFocused()
        ) {
          this.clearAllTabFocusAuthorizations();
          if (!popup.webContents.isFocused()) {
            try {
              popup.webContents.focus();
            } catch {
              // ignore focus errors
            }
          }
        }
      }
      try {
        if (popup.closed || popup.webContents.isDestroyed() || !popup.webContents.debugger.isAttached()) {
          return { cdpError: { code: -32000, message: `Extension popup is closed: ${popup.tabId}` } };
        }
        const dbg = popup.webContents.debugger;
        const result = sessionId
          ? await dbg.sendCommand(method, cmdParams, sessionId)
          : await dbg.sendCommand(method, cmdParams);
        if (!sessionId && !popup.closed) {
          this.trackCdpSessionScriptState(popup, method, cmdParams, result);
        }
        return result === undefined ? {} : result;
      } catch (err) {
        return { cdpError: normalizeCdpCommandError(err) };
      }
    }

    const tab = this.requireTab(tabId);
    this.attachTabDebugger(tab);

    const isSyntheticInput = isCdpSyntheticInputMethod(method);
    const isLeasableFocus = isCdpLeasableFocusCommand(method, cmdParams);
    const keepsExistingLease =
      tab.cdpTemporaryFocus &&
      (isLeasableFocus ||
        (method === 'Input.dispatchKeyEvent' && String(asRecord(cmdParams).type ?? '') === 'keyUp') ||
        method === 'Input.insertText');
    if (isSyntheticInput) {
      tab.cdpInputInFlight += 1;
    }
    let grantedTemporaryFocus = false;
    try {
      if (needsFocus) {
        await this.ensureCdpFocusEmulation(tab);
        const hostWindow = this.getHostWindow();
        if (
          !this.isHeadlessTest &&
          !tab.closed &&
          tab.attachedToWindow &&
          tab.viewVisible &&
          !tab.webContents.isDestroyed() &&
          hostWindow &&
          !hostWindow.isDestroyed() &&
          hostWindow.isFocused()
        ) {
          this.clearCdpFocusLeaseTimer(tab);
          tab.cdpTemporaryFocus = true;
          grantedTemporaryFocus = !isLeasableFocus;
          if (!tab.webContents.isFocused()) {
            this.authorizingTabFocus = true;
            try {
              tab.webContents.focus();
            } catch {
              // ignore focus errors
            } finally {
              this.authorizingTabFocus = false;
            }
          }
        }
      } else if (keepsExistingLease) {
        this.clearCdpFocusLeaseTimer(tab);
      }
      if (tab.closed || tab.webContents.isDestroyed() || !tab.webContents.debugger.isAttached()) {
        return { cdpError: { code: -32000, message: `Browser tab is closed: ${tab.tabId}` } };
      }
      const dbg = tab.webContents.debugger;
      const result = sessionId
        ? await dbg.sendCommand(method, cmdParams, sessionId)
        : await dbg.sendCommand(method, cmdParams);
      if (!sessionId && !tab.closed) {
        this.trackCdpSessionScriptState(tab, method, cmdParams, result);
      }
      return result === undefined ? {} : result;
    } catch (err) {
      return { cdpError: normalizeCdpCommandError(err) };
    } finally {
      if (isSyntheticInput) {
        tab.cdpInputInFlight = Math.max(0, tab.cdpInputInFlight - 1);
        tab.lastCdpInputEndedAt = this.now();
      }
      if (
        (isLeasableFocus || keepsExistingLease) &&
        tab.cdpTemporaryFocus &&
        !tab.closed &&
        !this.isHeadlessTest
      ) {
        this.armCdpFocusLeaseTimer(tab);
      } else {
        if (grantedTemporaryFocus || tab.cdpTemporaryFocus) {
          this.clearCdpFocusLeaseTimer(tab);
          tab.cdpTemporaryFocus = false;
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
  }

  private trackCdpSessionScriptState(
    target: { cdpNewDocumentScriptIds: Set<string>; cdpBindingNames: Set<string> },
    method: string,
    cmdParams: unknown,
    result: unknown,
  ): void {
    if (method === 'Page.addScriptToEvaluateOnNewDocument') {
      const id = String(asRecord(result).identifier ?? '').trim();
      if (id) {
        target.cdpNewDocumentScriptIds.add(id);
      }
    } else if (method === 'Page.removeScriptToEvaluateOnNewDocument') {
      const id = String(asRecord(cmdParams).identifier ?? '').trim();
      if (id) {
        target.cdpNewDocumentScriptIds.delete(id);
      }
    } else if (method === 'Runtime.addBinding') {
      const name = String(asRecord(cmdParams).name ?? '').trim();
      if (name) {
        target.cdpBindingNames.add(name);
      }
    } else if (method === 'Runtime.removeBinding') {
      const name = String(asRecord(cmdParams).name ?? '').trim();
      if (name) {
        target.cdpBindingNames.delete(name);
      }
    }
  }

  private attachPopupDebugger(popup: ManagedExtensionPopup): void {
    const mainWin = this.getMainWindow();
    if (mainWin && !mainWin.isDestroyed() && popup.webContents.id === mainWin.webContents.id) {
      throw new Error('Refusing to attach CDP debugger to mainWindow');
    }
    const hostWin = this.hostWindowOverride;
    if (hostWin && !hostWin.isDestroyed() && popup.webContents.id === hostWin.webContents.id) {
      throw new Error('Refusing to attach CDP debugger to detached Edzet window');
    }
    if (popup.closed || popup.webContents.isDestroyed()) {
      throw new Error(`Extension popup is closed: ${popup.tabId}`);
    }

    const dbg = popup.webContents.debugger;
    if (!dbg.isAttached()) {
      dbg.attach('1.3');
    }

    if (!popup.cdpMessageListener) {
      const onMessage = (
        _ev: Electron.Event,
        method: string,
        params: unknown,
        sessionId: string,
      ) => {
        if (popup.closed) return;
        this.bridge.notify('browser.cdpEvent', {
          tabId: popup.tabId,
          method,
          ...(params !== undefined ? { params } : {}),
          ...(sessionId ? { sessionId } : {}),
        });
      };
      popup.cdpMessageListener = onMessage;
      dbg.on('message', onMessage);
    }

    if (!popup.cdpDetachListener) {
      const onDetach = (_ev: Electron.Event, reason: string) => {
        popup.cdpFocusEmulationActive = false;
        popup.cdpNewDocumentScriptIds.clear();
        popup.cdpBindingNames.clear();
        this.removePopupDebuggerListeners(popup);
        if (popup.closed) return;
        this.bridge.notify('browser.cdpDetached', {
          tabId: popup.tabId,
          reason: String(reason ?? ''),
        });
      };
      popup.cdpDetachListener = onDetach;
      dbg.on('detach', onDetach);
    }
  }

  private removePopupDebuggerListeners(popup: ManagedExtensionPopup): void {
    const wc = popup.webContents;
    const messageListener = popup.cdpMessageListener;
    const detachListener = popup.cdpDetachListener;
    popup.cdpMessageListener = undefined;
    popup.cdpDetachListener = undefined;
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

  private collectAndClearPopupCdpCleanupPromises(popup: ManagedExtensionPopup): Promise<unknown>[] {
    const scriptIds = Array.from(popup.cdpNewDocumentScriptIds);
    const bindingNames = Array.from(popup.cdpBindingNames);
    const hadFocusEmulation = popup.cdpFocusEmulationActive;
    popup.cdpFocusEmulationActive = false;
    popup.cdpNewDocumentScriptIds.clear();
    popup.cdpBindingNames.clear();

    if (popup.webContents.isDestroyed() || !popup.webContents.debugger.isAttached()) {
      return [];
    }
    const dbg = popup.webContents.debugger;
    const promises: Promise<unknown>[] = [];
    if (hadFocusEmulation) {
      try {
        const p = dbg.sendCommand('Emulation.setFocusEmulationEnabled', { enabled: false });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    for (const identifier of scriptIds) {
      try {
        const p = dbg.sendCommand('Page.removeScriptToEvaluateOnNewDocument', { identifier });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    for (const name of bindingNames) {
      try {
        const p = dbg.sendCommand('Runtime.removeBinding', { name });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    return promises;
  }

  private async detachPopupDebuggerAsync(
    popup: ManagedExtensionPopup,
    notifyGo = false,
    reason = 'detached',
  ): Promise<void> {
    const wasAttached =
      !popup.webContents.isDestroyed() && popup.webContents.debugger.isAttached();
    popup.fallbackEmulationActive = false;
    if (wasAttached) {
      const cleanupPromises = this.collectAndClearPopupCdpCleanupPromises(popup);
      if (cleanupPromises.length > 0) {
        await Promise.race([
          Promise.allSettled(cleanupPromises),
          new Promise<void>((resolve) => setTimeout(resolve, 150)),
        ]);
      }
    } else {
      popup.cdpNewDocumentScriptIds.clear();
      popup.cdpBindingNames.clear();
    }
    this.removePopupDebuggerListeners(popup);
    if (!popup.webContents.isDestroyed() && popup.webContents.debugger.isAttached()) {
      try {
        popup.webContents.debugger.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
    if (notifyGo && wasAttached && !popup.closed) {
      this.bridge.notify('browser.cdpDetached', {
        tabId: popup.tabId,
        reason,
      });
    }
  }

  private detachPopupDebugger(
    popup: ManagedExtensionPopup,
    notifyGo = false,
    reason = 'detached',
    skipCleanupCommands = false,
  ): void {
    const wasAttached =
      !popup.webContents.isDestroyed() && popup.webContents.debugger.isAttached();
    popup.fallbackEmulationActive = false;
    if (wasAttached && !skipCleanupCommands) {
      void this.collectAndClearPopupCdpCleanupPromises(popup);
    } else {
      popup.cdpNewDocumentScriptIds.clear();
      popup.cdpBindingNames.clear();
    }
    this.removePopupDebuggerListeners(popup);
    if (!popup.webContents.isDestroyed() && popup.webContents.debugger.isAttached()) {
      try {
        popup.webContents.debugger.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
    if (notifyGo && wasAttached && !popup.closed) {
      this.bridge.notify('browser.cdpDetached', {
        tabId: popup.tabId,
        reason,
      });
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
        tab.cdpFocusEmulationActive = false;
        tab.cdpNewDocumentScriptIds.clear();
        tab.cdpBindingNames.clear();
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

  private collectAndClearCdpCleanupPromises(tab: ManagedTab): Promise<unknown>[] {
    const scriptIds = Array.from(tab.cdpNewDocumentScriptIds);
    const bindingNames = Array.from(tab.cdpBindingNames);
    const hadFocusEmulation = tab.cdpFocusEmulationActive;
    tab.cdpFocusEmulationActive = false;
    tab.cdpNewDocumentScriptIds.clear();
    tab.cdpBindingNames.clear();

    if (tab.webContents.isDestroyed() || !tab.webContents.debugger.isAttached()) {
      return [];
    }
    const dbg = tab.webContents.debugger;
    const promises: Promise<unknown>[] = [];
    if (hadFocusEmulation) {
      try {
        const p = dbg.sendCommand('Emulation.setFocusEmulationEnabled', { enabled: false });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    for (const identifier of scriptIds) {
      try {
        const p = dbg.sendCommand('Page.removeScriptToEvaluateOnNewDocument', { identifier });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    for (const name of bindingNames) {
      try {
        const p = dbg.sendCommand('Runtime.removeBinding', { name });
        if (p && typeof p.catch === 'function') {
          promises.push(p.catch(() => undefined));
        }
      } catch {
        // ignore cleanup errors
      }
    }
    return promises;
  }

  private async detachTabDebuggerAsync(
    tab: ManagedTab,
    notifyGo = false,
    reason = 'detached',
  ): Promise<void> {
    this.releaseCdpFocusLease(tab, true);
    const wasAttached = !tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached();
    if (wasAttached) {
      const cleanupPromises = this.collectAndClearCdpCleanupPromises(tab);
      if (cleanupPromises.length > 0) {
        await Promise.race([
          Promise.allSettled(cleanupPromises),
          new Promise<void>((resolve) => setTimeout(resolve, 150)),
        ]);
      }
    } else {
      tab.cdpNewDocumentScriptIds.clear();
      tab.cdpBindingNames.clear();
    }
    this.removeTabDebuggerListeners(tab);
    if (!tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached()) {
      try {
        tab.webContents.debugger.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
    if (notifyGo && wasAttached && !tab.closed) {
      this.bridge.notify('browser.cdpDetached', {
        tabId: tab.tabId,
        reason,
      });
    }
  }

  private detachTabDebugger(
    tab: ManagedTab,
    notifyGo = false,
    reason = 'detached',
    skipCleanupCommands = false,
  ): void {
    this.releaseCdpFocusLease(tab, !tab.closed);
    const wasAttached = !tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached();
    if (wasAttached && !skipCleanupCommands) {
      // Queue removal of any Page.addScriptToEvaluateOnNewDocument scripts and
      // Runtime bindings before synchronously detaching so auth navigations
      // commit with zero debugger attached and zero injected new-document scripts.
      void this.collectAndClearCdpCleanupPromises(tab);
    } else {
      tab.cdpNewDocumentScriptIds.clear();
      tab.cdpBindingNames.clear();
    }
    this.removeTabDebuggerListeners(tab);
    if (!tab.webContents.isDestroyed() && tab.webContents.debugger.isAttached()) {
      try {
        tab.webContents.debugger.detach();
      } catch {
        // ignore detach errors during teardown
      }
    }
    if (notifyGo && wasAttached && !tab.closed) {
      this.bridge.notify('browser.cdpDetached', {
        tabId: tab.tabId,
        reason,
      });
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
      this.emitChromeTabUpdated(tab, { status: 'loading' });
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
      this.emitChromeTabUpdated(tab, { status: 'complete' });
    });

    wc.on('did-start-navigation', (_event, url, isInPlace, isMainFrame) => {
      if (tab.closed || !isMainFrame || isInPlace) return;
      if (isSensitiveAuthUrl(url)) {
        this.detachTabDebugger(tab, true, 'auth_navigation');
        this.teardownRecordingFocusTelemetry(tab);
      }
      this.extensionApiBridge.broadcastEvent('webNavigation.onBeforeNavigate', [
        {
          tabId: wc.id,
          url,
          frameId: 0,
          parentFrameId: -1,
          processId: -1,
          timeStamp: this.now(),
        },
      ]);
    });

    wc.on('did-navigate', (_event, url) => {
      if (tab.closed) return;
      tab.url = url;
      this.flushPendingDeviceEmulation(tab);
      this.emitTabEvent(tab, {
        kind: 'navigated',
        url,
      });
      if (this.recordingTelemetryEnabled && tab.visible) {
        this.bridge.notify('browser.recordingFocusRect', {
          type: 'browser_focus_blur',
          pane: 'workspace',
          focusKind: 'page',
          label: 'navigate',
        });
      }
      this.emitChromeTabUpdated(tab, { url });
      this.extensionApiBridge.broadcastEvent('webNavigation.onCommitted', [
        {
          tabId: wc.id,
          url,
          frameId: 0,
          transitionType: 'link',
          transitionQualifiers: [],
          processId: -1,
          timeStamp: this.now(),
        },
      ]);
    });

    wc.on('did-navigate-in-page', (_event, url, isMainFrame) => {
      if (tab.closed || !isMainFrame) return;
      tab.url = url;
      this.emitTabEvent(tab, {
        kind: 'navigated',
        url,
      });
      this.emitChromeTabUpdated(tab, { url });
      this.maybeInjectChromeWebStoreBridge(tab, url);
      this.maybeInjectRecordingFocusTelemetry(tab, url);
      this.extensionApiBridge.broadcastEvent('webNavigation.onHistoryStateUpdated', [
        {
          tabId: wc.id,
          url,
          frameId: 0,
          transitionType: 'link',
          transitionQualifiers: [],
          processId: -1,
          timeStamp: this.now(),
        },
      ]);
    });

    wc.on('page-title-updated', (_event, title) => {
      if (tab.closed) return;
      tab.title = title;
      this.emitTabEvent(tab, {
        kind: 'title',
        title,
      });
      this.emitChromeTabUpdated(tab, { title });
    });

    wc.on('page-favicon-updated', (_event, favicons) => {
      if (tab.closed || !favicons || favicons.length === 0) return;
      tab.faviconUrl = favicons[0] ?? '';
      if (tab.faviconUrl) {
        this.emitTabEvent(tab, {
          kind: 'favicon',
          faviconUrl: tab.faviconUrl,
        });
        this.emitChromeTabUpdated(tab, { favIconUrl: tab.faviconUrl });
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
      this.extensionApiBridge.broadcastEvent('webNavigation.onErrorOccurred', [
        {
          tabId: wc.id,
          url: validatedURL || tab.url,
          frameId: 0,
          error: `${errorDescription} (${errorCode})`,
          processId: -1,
          timeStamp: this.now(),
        },
      ]);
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
        return;
      }
      if (isSensitiveAuthUrl(url)) {
        this.detachTabDebugger(tab, true, 'auth_navigation');
        this.teardownRecordingFocusTelemetry(tab);
      }
    });

    wc.on('will-redirect', (event, url, _isInPlace, isMainFrame) => {
      if (this.originPolicy.isBlockedRequest(url, isMainFrame)) {
        event.preventDefault();
        return;
      }
      if (isMainFrame && isSensitiveAuthUrl(url)) {
        this.detachTabDebugger(tab, true, 'auth_navigation');
        this.teardownRecordingFocusTelemetry(tab);
      }
    });

    wc.setWindowOpenHandler((details) => {
      if (tab.closed || !details.url) {
        return { action: 'deny' };
      }
      const rawUrl = String(details.url).trim();
      if (!rawUrl || rawUrl.toLowerCase() === 'about:blank' || rawUrl.toLowerCase().startsWith('about:')) {
        return { action: 'deny' };
      }
      if (this.originPolicy.isBlockedRequest(rawUrl, true)) {
        return { action: 'deny' };
      }
      let parsedProtocol = '';
      try {
        parsedProtocol = new URL(rawUrl).protocol.toLowerCase();
      } catch {
        return { action: 'deny' };
      }
      if (
        details.disposition === 'new-window' &&
        (parsedProtocol === 'http:' || parsedProtocol === 'https:')
      ) {
        return {
          action: 'allow',
          overrideBrowserWindowOptions: {
            ...(this.isHeadlessTest ? { show: false } : {}),
            webPreferences: {
              contextIsolation: true,
              nodeIntegration: false,
              sandbox: true,
            },
          },
        };
      }
      const popup: PopupRequest = {
        parentTabId: tab.tabId,
        engine: 'chromium',
        instanceToken: tab.instanceToken || undefined,
        url: rawUrl,
        background: details.disposition === 'background-tab',
        isOAuth: isLikelyOAuthUrl(rawUrl),
        preserveOpener: false,
      };
      this.bridge.notify('browser.popupRequested', popup);
      return { action: 'deny' };
    });

    wc.on('did-create-window', (popupWin) => {
      const popupWc = popupWin?.webContents;
      if (!popupWc || popupWc.isDestroyed()) {
        return;
      }
      const popupWcId = popupWc.id;
      this.popupWebContentsIds.add(popupWcId);
      popupWc.once('destroyed', () => {
        this.popupWebContentsIds.delete(popupWcId);
      });
      popupWc.setWindowOpenHandler(() => ({ action: 'deny' }));
      popupWc.on('will-navigate', (event, url) => {
        if (this.originPolicy.isBlockedRequest(url, true)) {
          event.preventDefault();
        }
      });
      popupWc.on('will-redirect', (event, url, _isInPlace, isMainFrame) => {
        if (this.originPolicy.isBlockedRequest(url, isMainFrame)) {
          event.preventDefault();
        }
      });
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

    wc.on('dom-ready', () => {
      guardSilentLoadFocus();
      if (!tab.closed) {
        this.flushPendingDeviceEmulation(tab);
        this.extensionApiBridge.broadcastEvent('webNavigation.onDOMContentLoaded', [
          {
            tabId: wc.id,
            url: wc.getURL() || tab.url,
            frameId: 0,
            processId: -1,
            timeStamp: this.now(),
          },
        ]);
      }
    });
    wc.on('did-finish-load', () => {
      guardSilentLoadFocus();
      if (!tab.closed) {
        this.flushPendingDeviceEmulation(tab);
      }
      this.maybeInjectChromeWebStoreBridge(tab);
      this.maybeInjectRecordingFocusTelemetry(tab);
      if (!tab.closed) {
        this.extensionApiBridge.broadcastEvent('webNavigation.onCompleted', [
          {
            tabId: wc.id,
            url: wc.getURL() || tab.url,
            frameId: 0,
            processId: -1,
            timeStamp: this.now(),
          },
        ]);
      }
    });

    wc.on('render-process-gone', () => {
      if (tab.closed) return;
      this.clearPendingEmulationTimer(tab);
      tab.deviceEmulationEnabled = false;
      tab.lastAppliedEmulation = undefined;
      tab.pendingDeviceEmulationSync =
        this.viewportPreset !== 'desktop' || this.wantsDeviceEmulation(tab.viewport);
    });

    wc.on('console-message', (detailsOrEvent: unknown, _level?: unknown, legacyMessage?: unknown) => {
      if (tab.closed) return;
      const msg =
        typeof (detailsOrEvent as { message?: unknown })?.message === 'string'
          ? (detailsOrEvent as { message: string }).message
          : typeof legacyMessage === 'string'
            ? legacyMessage
            : '';
      if (msg.startsWith(tab.recordingTelemetryChannelPrefix)) {
        this.handleRecordingFocusTelemetryMessage(
          tab,
          msg.slice(tab.recordingTelemetryChannelPrefix.length),
        );
        return;
      }
      if (!this.extensionManager) return;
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
      if (this.shouldAllowTabFocus(tab) || tab.cdpTemporaryFocus) {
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
      this.clearPendingEmulationTimer(tab);
      this.releaseCdpFocusLease(tab, false);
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
        if (this.lastActivatedChromeTabId === wc.id) {
          this.lastActivatedChromeTabId = null;
        }
        this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });
        this.extensionApiBridge.handleTabRemoved(wc.id);
        this.emitTabEvent(tab, { kind: 'closed' });
      }
    });
  }

  /**
   * Injects the lightweight, debugger-free semantic HTML focus telemetry script
   * ONLY while screen recording is active, ONLY on visible http(s) tabs, and
   * NEVER on sensitive auth origins.
   */
  private maybeInjectRecordingFocusTelemetry(tab: ManagedTab, urlOverride?: string): void {
    if (!this.recordingTelemetryEnabled || tab.closed || !tab.visible || tab.webContents.isDestroyed()) {
      return;
    }
    const currentUrl = urlOverride || tab.webContents.getURL() || tab.url;
    if (!currentUrl || isSensitiveAuthUrl(currentUrl)) {
      this.teardownRecordingFocusTelemetry(tab);
      return;
    }
    try {
      const protocol = new URL(currentUrl).protocol.toLowerCase();
      if (protocol !== 'http:' && protocol !== 'https:') {
        this.teardownRecordingFocusTelemetry(tab);
        return;
      }
    } catch {
      return;
    }
    if (typeof tab.webContents.executeJavaScript !== 'function') return;

    tab.recordingTelemetryInjected = true;
    const script = buildRecordingFocusTelemetryScript(tab.recordingTelemetryChannelPrefix);
    void tab.webContents.executeJavaScript(script, true).catch(() => {
      // ignore races during rapid navigation or teardown
    });
  }

  private teardownRecordingFocusTelemetry(tab: ManagedTab): void {
    if (!tab.recordingTelemetryInjected) return;
    tab.recordingTelemetryInjected = false;
    if (tab.closed || tab.webContents.isDestroyed()) return;
    if (typeof tab.webContents.executeJavaScript !== 'function') return;
    void tab.webContents
      .executeJavaScript(buildRecordingFocusTelemetryTeardownScript(), true)
      .catch(() => {
        // ignore races during teardown
      });
  }

  private mapWebpageRectToWindowNorm(
    tab: ManagedTab,
    rawRect: unknown,
    vw: number,
    vh: number,
  ): [number, number, number, number] | null {
    if (!Array.isArray(rawRect) || rawRect.length !== 4) return null;
    const rx = Number(rawRect[0]);
    const ry = Number(rawRect[1]);
    const rw = Number(rawRect[2]);
    const rh = Number(rawRect[3]);
    if (!Number.isFinite(rx) || !Number.isFinite(ry) || !Number.isFinite(rw) || !Number.isFinite(rh)) {
      return null;
    }
    if (rw <= 0 || rh <= 0) return null;

    const hostWindow = this.getHostWindow();
    if (!hostWindow || hostWindow.isDestroyed()) return null;
    let winW = 0;
    let winH = 0;
    if (typeof hostWindow.getContentBounds === 'function') {
      const cb = hostWindow.getContentBounds();
      winW = cb?.width ?? 0;
      winH = cb?.height ?? 0;
    }
    if ((winW <= 0 || winH <= 0) && typeof hostWindow.getContentSize === 'function') {
      const [cw, ch] = hostWindow.getContentSize();
      winW = cw ?? 0;
      winH = ch ?? 0;
    }
    if (winW <= 0 || winH <= 0) return null;

    const tb = tab.bounds ?? { x: 0, y: 0, width: winW, height: winH };
    if (tb.width <= 0 || tb.height <= 0) return null;

    const scaleX = vw > 0 ? tb.width / vw : 1;
    const scaleY = vh > 0 ? tb.height / vh : 1;

    const nx = Math.max(0, Math.min(1, (tb.x + rx * scaleX) / winW));
    const ny = Math.max(0, Math.min(1, (tb.y + ry * scaleY) / winH));
    const nw = Math.max(0, Math.min(1 - nx, (rw * scaleX) / winW));
    const nh = Math.max(0, Math.min(1 - ny, (rh * scaleY) / winH));
    if (nw <= 0.01 || nh <= 0.01) return null;
    return [nx, ny, nw, nh];
  }

  private handleRecordingFocusTelemetryMessage(tab: ManagedTab, rawPayload: string): void {
    if (!this.recordingTelemetryEnabled || tab.closed || !tab.visible || tab.webContents.isDestroyed()) {
      return;
    }
    const currentUrl = tab.webContents.getURL() || tab.url;
    if (!currentUrl || isSensitiveAuthUrl(currentUrl)) {
      return;
    }
    let parsed: {
      kind?: unknown;
      focusKind?: unknown;
      label?: unknown;
      vw?: unknown;
      vh?: unknown;
      containerRect?: unknown;
      targetRect?: unknown;
    };
    try {
      parsed = JSON.parse(rawPayload) as typeof parsed;
    } catch {
      return;
    }
    const kind = parsed?.kind;
    const rawFocusKind = typeof parsed?.focusKind === 'string' ? parsed.focusKind.trim().toLowerCase() : '';
    const focusKind = VALID_RECORDING_FOCUS_KINDS.has(rawFocusKind) ? rawFocusKind : 'card';
    const label = typeof parsed?.label === 'string' ? parsed.label.trim().slice(0, 48) : '';

    if (kind === 'blur') {
      this.bridge.notify('browser.recordingFocusRect', {
        type: 'browser_focus_blur',
        pane: 'workspace',
        focusKind: 'page',
        label: label || 'page',
      });
      return;
    }

    if (kind !== 'focus') return;
    const vw = Number(parsed?.vw);
    const vh = Number(parsed?.vh);
    const rect = this.mapWebpageRectToWindowNorm(
      tab,
      parsed.containerRect,
      Number.isFinite(vw) && vw > 0 ? vw : (tab.bounds?.width ?? 0),
      Number.isFinite(vh) && vh > 0 ? vh : (tab.bounds?.height ?? 0),
    );
    if (!rect) return;
    const targetRect =
      this.mapWebpageRectToWindowNorm(
        tab,
        parsed.targetRect,
        Number.isFinite(vw) && vw > 0 ? vw : (tab.bounds?.width ?? 0),
        Number.isFinite(vh) && vh > 0 ? vh : (tab.bounds?.height ?? 0),
      ) ?? rect;

    this.bridge.notify('browser.recordingFocusRect', {
      type: 'browser_focus_rect',
      pane: 'workspace',
      rect,
      targetRect,
      focusKind,
      label,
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

  private isAllowedEnabledExtensionOrigin(rawUrl: string): boolean {
    if (!this.originPolicy.isAllowedExtensionUrl(rawUrl)) {
      return false;
    }
    if (!this.extensionManager) {
      return true;
    }
    try {
      const host = new URL(rawUrl).hostname.toLowerCase();
      const record = this.extensionManager.getExtension(host);
      if (record) {
        return record.enabled === true;
      }
    } catch {
      return false;
    }
    return true;
  }

  private evaluateBrowserSessionPermission(permission: string, rawOrigin: string): boolean {
    const trimmedOrigin = String(rawOrigin ?? '').trim();
    if (!trimmedOrigin) {
      return false;
    }
    let parsed: URL;
    try {
      parsed = new URL(trimmedOrigin);
    } catch {
      return false;
    }
    const protocol = parsed.protocol.toLowerCase();
    if (protocol === 'chrome-extension:') {
      if (!this.isAllowedEnabledExtensionOrigin(trimmedOrigin)) {
        return false;
      }
      return (
        permission === 'clipboard-sanitized-write' ||
        permission === 'clipboard-read' ||
        permission === 'fullscreen'
      );
    }
    if (protocol === 'http:' || protocol === 'https:') {
      if (this.originPolicy.isBlockedOrigin(trimmedOrigin)) {
        return false;
      }
      return (
        permission === 'clipboard-sanitized-write' ||
        permission === 'fullscreen' ||
        permission === 'mediaKeySystem' ||
        permission === 'pointerLock'
      );
    }
    return false;
  }

  /**
   * Installs session-wide webRequest, permission, extension API preload/IPC, &
   * will-download hooks once per partition session and routes each event to the
   * owning ManagedTab via webContentsId.
   */
  private ensureSessionHooks(partition: string, sess: Session): void {
    this.managedSessions.set(partition, sess);
    // Register Chrome Extension API preload & SW IPC BEFORE loading extensions
    // so MV3 service workers have chrome.webNavigation/windows/contextMenus/etc.
    // on their very first startup tick!
    if (isAllowedBrowserPartition(partition)) {
      this.extensionApiBridge.attachSession(sess);
      if (this.extensionManager) {
        void this.extensionManager.attachSession(partition, sess);
      }
    }
    if (this.configuredSessions.has(sess)) {
      return;
    }
    this.configuredSessions.add(sess);

    if (typeof sess.setPermissionRequestHandler === 'function') {
      sess.setPermissionRequestHandler((webContents, permission, callback, details) => {
        const requestingUrl =
          details?.requestingUrl ||
          (webContents && !webContents.isDestroyed() ? webContents.getURL() : '');
        callback(this.evaluateBrowserSessionPermission(permission, requestingUrl));
      });
    }
    if (typeof sess.setPermissionCheckHandler === 'function') {
      sess.setPermissionCheckHandler((webContents, permission, requestingOrigin, details) => {
        const origin =
          requestingOrigin ||
          (details as { securityOrigin?: string } | undefined)?.securityOrigin ||
          (webContents && !webContents.isDestroyed() ? webContents.getURL() : '');
        return this.evaluateBrowserSessionPermission(permission, origin);
      });
    }

    // Do NOT call sess.setUserAgent(...) here: app.userAgentFallback already sets
    // the clean default Chromium UA across every partition and its Web Workers
    // without triggering Chromium's SetUserAgentOverride (preserving native
    // navigator.userAgentData and Sec-CH-UA).
    sess.webRequest.onBeforeSendHeaders(
      { urls: ['http://*/*', 'https://*/*'] },
      (details, callback) => {
        const requestHeaders = details.requestHeaders;
        if (!requestHeaders) {
          callback({});
          return;
        }
        const tab =
          details.webContentsId !== undefined
            ? this.tabsByWebContentsId.get(details.webContentsId)
            : undefined;
        const emulatedMobile = Boolean(
          tab?.mobileUserAgentApplied &&
            (this.viewportPreset === 'mobile' || Boolean(tab.viewport.mobile)),
        );
        const emulatedAndroid = Boolean(
          tab?.mobileUserAgentApplied &&
            (this.viewportPreset === 'mobile' ||
              this.viewportPreset === 'tablet' ||
              Boolean(tab.viewport.mobile)),
        );
        if (
          sanitizeRequestHeadersForBrowserTab(
            requestHeaders,
            this.cleanUserAgent,
            process.versions.chrome,
            {
              url: details.url,
              resourceType: details.resourceType,
              nativeElectronUserAgent: this.nativeElectronUserAgent,
              platform: emulatedAndroid ? 'android' : process.platform,
              mobile: emulatedMobile,
            },
          )
        ) {
          callback({ requestHeaders });
          return;
        }
        callback({});
      },
    );

    sess.webRequest.onBeforeRequest((details, callback) => {
      const wcId = details.webContentsId;
      if (
        this.extensionPopup &&
        !this.extensionPopup.closed &&
        !this.extensionPopup.webContents.isDestroyed() &&
        wcId === this.extensionPopup.webContents.id
      ) {
        const isMainFrame = details.resourceType === 'mainFrame';
        callback({ cancel: this.originPolicy.isBlockedRequest(details.url, isMainFrame) });
        return;
      }
      if (wcId !== undefined && this.popupWebContentsIds.has(wcId)) {
        const isMainFrame = details.resourceType === 'mainFrame';
        callback({ cancel: this.originPolicy.isBlockedRequest(details.url, isMainFrame) });
        return;
      }
      const tab = wcId !== undefined ? this.tabsByWebContentsId.get(wcId) : undefined;
      if (!tab || tab.closed) {
        callback({ cancel: false });
        return;
      }

      const isMainFrame = details.resourceType === 'mainFrame';
      callback({ cancel: this.originPolicy.isBlockedRequest(details.url, isMainFrame) });
    });

    sess.on('will-download', (_event, item, webContents) => {
      const tab = this.tabsByWebContentsId.get(webContents.id);
      if (!tab || tab.closed) {
        item.cancel();
        return;
      }

      const downloadUrl = item.getURL();
      const urlChain = typeof item.getURLChain === 'function' ? item.getURLChain() : [];
      const originalUrl = urlChain.length > 0 ? urlChain[0] : downloadUrl;
      const suggestedName = item.getFilename();
      const mimeType = item.getMimeType();
      const pageUrl =
        tab.url || (typeof webContents.getURL === 'function' ? webContents.getURL() : '');

      // Enforce URLPolicy synchronously before touching disk or calling Go.
      if (
        this.originPolicy.isBlockedDownloadRequest(downloadUrl, pageUrl) ||
        (originalUrl &&
          originalUrl !== downloadUrl &&
          this.originPolicy.isBlockedDownloadRequest(originalUrl, pageUrl))
      ) {
        item.cancel();
        this.bridge.notify('browser.downloadUpdated', {
          tabId: tab.tabId,
          fullPath: '',
          filename: suggestedName,
          mimeType,
          state: 'blocked',
          receivedBytes: 0,
          error: 'Download URL blocked by policy',
        });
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
      } catch (mkdirErr) {
        item.cancel();
        this.bridge.notify('browser.downloadUpdated', {
          tabId: tab.tabId,
          fullPath: '',
          filename: suggestedName,
          mimeType,
          state: 'interrupted',
          receivedBytes: 0,
          error:
            mkdirErr instanceof Error
              ? `Failed to prepare download staging directory: ${mkdirErr.message}`
              : 'Failed to prepare download staging directory',
        });
        return;
      }
      const stagingPath = path.join(
        stagingDir,
        `dl-${Date.now()}-${crypto.randomBytes(6).toString('hex')}`,
      );

      let finalDestPath = '';
      let allowed = false;
      let finished = false;
      let resolveDone: ((res: { state: string; receivedBytes: number }) => void) | null = null;

      const donePromise = new Promise<{ state: string; receivedBytes: number }>((resolve) => {
        resolveDone = resolve;
      });
      const finishDownload = (state: string, receivedBytes: number) => {
        if (finished) return;
        finished = true;
        resolveDone?.({ state, receivedBytes });
      };
      const checkAlreadyFinished = () => {
        if (finished) return;
        if (typeof item.getState === 'function') {
          const currentState = item.getState();
          if (
            currentState === 'completed' ||
            currentState === 'cancelled' ||
            currentState === 'interrupted'
          ) {
            const bytes = typeof item.getReceivedBytes === 'function' ? item.getReceivedBytes() : 0;
            finishDownload(currentState, bytes);
          }
        }
      };

      // Register 'done' BEFORE setSavePath() and pause() so instant in-memory
      // blob:/data: downloads that complete synchronously never race or hang.
      item.once('done', (_doneEvent, state) => {
        const bytes = typeof item.getReceivedBytes === 'function' ? item.getReceivedBytes() : 0;
        finishDownload(String(state || 'interrupted'), bytes);
      });

      item.setSavePath(stagingPath);
      checkAlreadyFinished();
      if (!finished) {
        try {
          item.pause();
        } catch {
          // ignore if already completed
        }
        checkAlreadyFinished();
      }

      const cleanupStaging = () => {
        try {
          if (fs.existsSync(stagingPath)) {
            fs.unlinkSync(stagingPath);
          }
        } catch {
          // ignore cleanup failure
        }
      };

      void (async () => {
        let rejectError = '';
        let rejectState = 'interrupted';
        let rejectReported = false;
        try {
          const resp = await this.bridge.call<{
            destPath?: string;
            allow?: boolean;
            error?: string;
            state?: string;
            reported?: boolean;
          }>(
            'browser.beforeDownload',
            {
              tabId: tab.tabId,
              url: downloadUrl,
              originalUrl,
              pageUrl,
              suggestedName,
              mimeType,
            },
            BEFORE_DOWNLOAD_TIMEOUT_MS,
          );
          finalDestPath = typeof resp?.destPath === 'string' ? resp.destPath.trim() : '';
          allowed = Boolean(resp?.allow) && finalDestPath.length > 0;
          if (!allowed) {
            rejectError =
              typeof resp?.error === 'string' && resp.error.trim()
                ? resp.error.trim()
                : 'Download was not permitted';
            rejectState =
              typeof resp?.state === 'string' && resp.state.trim()
                ? resp.state.trim()
                : 'interrupted';
            rejectReported = Boolean(resp?.reported);
          }
        } catch (callErr) {
          allowed = false;
          rejectError =
            callErr instanceof Error
              ? `Download preparation failed: ${callErr.message}`
              : 'Download preparation failed';
          rejectState = 'interrupted';
          rejectReported = false;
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
          if (!rejectReported) {
            this.bridge.notify('browser.downloadUpdated', {
              tabId: tab.tabId,
              fullPath: '',
              filename: suggestedName,
              mimeType,
              state: rejectState,
              receivedBytes: 0,
              error: rejectError,
            });
          }
          return;
        }

        checkAlreadyFinished();
        if (!finished) {
          try {
            item.resume();
          } catch {
            // ignore if already completed/canceled
          }
          checkAlreadyFinished();
        }

        const { state, receivedBytes: rawReceivedBytes } = await donePromise;
        const normalizedState = mapDownloadState(state);
        let receivedBytes = rawReceivedBytes;

        if (normalizedState === 'complete') {
          try {
            await fs.promises.mkdir(path.dirname(finalDestPath), { recursive: true });
            await this.moveDownloadFileFn(stagingPath, finalDestPath);
            if (receivedBytes <= 0) {
              try {
                const st = await fs.promises.stat(finalDestPath);
                receivedBytes = st.size;
              } catch {
                // ignore stat fallback error
              }
            }
          } catch (moveErr) {
            // Never delete stagingPath when finalDestPath could not be verified.
            this.bridge.notify('browser.downloadUpdated', {
              tabId: tab.tabId,
              fullPath: finalDestPath,
              filename: path.basename(finalDestPath) || suggestedName,
              mimeType,
              state: 'interrupted',
              receivedBytes,
              error:
                moveErr instanceof Error
                  ? `Failed to save download into .edzet-assets/: ${moveErr.message}`
                  : 'Failed to save download into .edzet-assets/',
            });
            return;
          }

          this.bridge.notify('browser.downloadUpdated', {
            tabId: tab.tabId,
            fullPath: finalDestPath,
            filename: path.basename(finalDestPath) || suggestedName,
            mimeType,
            state: 'complete',
            receivedBytes,
          });
          return;
        }

        cleanupStaging();
        this.bridge.notify('browser.downloadUpdated', {
          tabId: tab.tabId,
          fullPath: finalDestPath,
          filename: path.basename(finalDestPath) || suggestedName,
          mimeType,
          state: normalizedState,
          receivedBytes,
          error: normalizedState === 'canceled' ? 'Download cancelled' : 'Download interrupted',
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
    this.clearPendingEmulationTimer(tab);
    tab.viewport = { ...viewport };
    if (tab.closed) return;
    const wc = tab.webContents;
    if (!wc || wc.isDestroyed()) return;

    if (this.wantsDeviceEmulation(viewport)) {
      const width = Math.round(Number(viewport.width));
      const height = Math.round(Number(viewport.height));
      const preset = String(viewport.preset ?? '').trim().toLowerCase();
      if (preset === 'tablet') {
        this.applyUserAgentIfChanged(tab, buildTabletBrowserUserAgent(process.versions.chrome), true);
      } else if (viewport.mobile) {
        this.applyUserAgentIfChanged(tab, buildMobileBrowserUserAgent(process.versions.chrome), true);
      } else if (tab.mobileUserAgentApplied) {
        this.applyUserAgentIfChanged(tab, '', false);
      }
      const applied = this.safeEnableDeviceEmulation(tab, {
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
      if (!applied && typeof wc.enableDeviceEmulation === 'function') {
        tab.pendingDeviceEmulationSync = true;
      }
    } else {
      if (tab.deviceEmulationEnabled) {
        if (!this.safeDisableDeviceEmulation(tab)) {
          tab.pendingDeviceEmulationSync = true;
        }
      } else if (this.viewportPreset === 'desktop') {
        tab.pendingDeviceEmulationSync = false;
      }
      if (tab.mobileUserAgentApplied && this.viewportPreset === 'desktop') {
        this.applyUserAgentIfChanged(tab, '', false);
      }
    }
  }

  private destroyTab(tabId: string, emitClosed: boolean): void {
    const tab = this.tabs.get(tabId);
    if (!tab) return;

    tab.closed = true;
    this.clearPendingEmulationTimer(tab);
    this.releaseCdpFocusLease(tab, false);
    const removedWcId = tab.webContents.id;
    if (this.lastActivatedChromeTabId === removedWcId) {
      this.lastActivatedChromeTabId = null;
    }
    this.clearPendingFocusVerify(tab);
    this.revokeTabFocusAuthorization(tab);
    this.detachTabDebugger(tab, false, 'tab_closed', true);
    this.tabs.delete(tabId);
    this.tabsByWebContentsId.delete(removedWcId);
    this.clearPendingFind(tab, { count: 0, activeMatch: 0, final: true });
    this.extensionApiBridge.handleTabRemoved(removedWcId);

    const hostWindow = this.attachedHostWindow ?? this.getHostWindow();
    const wasFocused = !tab.webContents.isDestroyed() && tab.webContents.isFocused();
    try {
      tab.view.setVisible(false);
    } catch {
      // ignore if native view already torn down
    }
    tab.viewVisible = false;
    tab.lastAppliedBounds = undefined;
    if (this.topVisibleTabId === tab.tabId) {
      this.topVisibleTabId = null;
    }
    if (tab.attachedToWindow && hostWindow && !hostWindow.isDestroyed()) {
      this.removeTrackedChildView(hostWindow, tab.view);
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

export interface MoveFileOps {
  rename?: (src: string, dest: string) => Promise<void>;
  copyFile?: (src: string, dest: string) => Promise<void>;
  unlink?: (target: string) => Promise<void>;
  stat?: (target: string) => Promise<{ size: number }>;
  sleep?: (ms: number) => Promise<void>;
  retryDelaysMs?: number[];
}

const DEFAULT_MOVE_RETRY_DELAYS_MS = [40, 80, 120, 200, 300, 500];
const TRANSIENT_LOCK_CODES = new Set(['EBUSY', 'EPERM', 'EACCES']);

/**
 * Moves a staged download file to its final destination, handling cross-device
 * EXDEV moves immediately and retrying transient Windows file-lock errors
 * (EBUSY, EPERM, EACCES) with backoff before falling back to copy + verify +
 * best-effort unlink so a completed download is never lost.
 */
export async function moveFileWithRetry(
  src: string,
  dest: string,
  ops: MoveFileOps = {},
): Promise<void> {
  const rename = ops.rename ?? fs.promises.rename;
  const copyFile = ops.copyFile ?? fs.promises.copyFile;
  const unlink = ops.unlink ?? fs.promises.unlink;
  const stat = ops.stat ?? fs.promises.stat;
  const sleep = ops.sleep ?? ((ms: number) => new Promise((resolve) => setTimeout(resolve, ms)));
  const delays = ops.retryDelaysMs ?? DEFAULT_MOVE_RETRY_DELAYS_MS;

  const copyThenBestEffortUnlink = async (): Promise<void> => {
    await copyFile(src, dest);
    await stat(dest);
    try {
      await unlink(src);
    } catch {
      // Destination is safely written and verified; ignore staging unlink lock.
    }
  };

  let lastErr: unknown;
  for (let attempt = 0; attempt <= delays.length; attempt++) {
    try {
      await rename(src, dest);
      return;
    } catch (err) {
      lastErr = err;
      const code = (err as NodeJS.ErrnoException)?.code ?? '';
      if (code === 'EXDEV') {
        await copyThenBestEffortUnlink();
        return;
      }
      if (!TRANSIENT_LOCK_CODES.has(code)) {
        throw err;
      }
      if (attempt < delays.length) {
        await sleep(delays[attempt]);
      }
    }
  }

  try {
    await copyThenBestEffortUnlink();
    return;
  } catch {
    throw lastErr;
  }
}
