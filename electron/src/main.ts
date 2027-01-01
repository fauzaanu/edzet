import { ChildProcess, spawn } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import readline from 'readline';
import {
  BrowserWindow,
  ClipboardItem,
  FileFilter,
  OpenDialogOptions,
  SaveDialogOptions,
  app,
  clipboard,
  dialog,
  ipcMain,
  nativeImage,
  nativeTheme,
  screen,
  shell,
  systemPreferences,
} from 'electron';
import { BrowserExtensionManager } from './browserExtensions';
import { BrowserTabManager, normalizeBrowserViewportPreset } from './browserTabs';
import {
  DetachedPanelManager,
  MIN_DETACHED_HEIGHT,
  MIN_DETACHED_WIDTH,
} from './detachedPanels';
import { configureNonMacWindowChromeMenu, installApplicationMenu } from './menu';
import { NATIVE_DIALOG_BUSY_MESSAGE, createNativeDialogController } from './nativeDialogs';
import { RecorderPermissionsController } from './recorderPermissions';
import { RecorderTrayController } from './recorderTray';
import { ShellBridge } from './shellBridge';
import {
  BrowserBubblesOverlayAction,
  BrowserBubblesOverlayState,
  ClipboardWriteImageResult,
  CoreHandshake,
  DefaultBrowserStatusResponse,
  FileFilterParam,
  OpenFileDialogParams,
  PrintHtmlParams,
  PrintHtmlResult,
  SaveFileDialogParams,
  SetAsDefaultBrowserResponse,
  ViewportRect,
  WindowTitleBarOverlayOptions,
} from './types';
import { OriginPolicy, validateExternalUrl } from './urlPolicy';
import { buildCleanBrowserUserAgent } from './userAgent';

const APP_DISPLAY_NAME = 'Edzet';
const IS_HEADLESS_TEST = process.env.EDZET_HEADLESS_TEST === '1';

export const CORE_CAPABILITY_HEADER = 'X-Edzet-Core-Cap';
export const CORE_WINDOW_NAME_HEADER = 'X-Edzet-Window-Name';
export const DEFAULT_KEYCHAIN_SERVICE = 'com.edzet.app.plugins';
export const DEFAULT_OAUTH_SCHEME = 'edzet';
export const WINDOWS_APP_USER_MODEL_ID = 'com.edzet.app';
export const DEFAULT_TITLEBAR_OVERLAY_HEIGHT = 32;
export const MIN_TITLEBAR_OVERLAY_HEIGHT = 28;
export const MAX_TITLEBAR_OVERLAY_HEIGHT = 48;
export const WIN32_TITLEBAR_OVERLAY_COLOR = '#00000000';
export const WIN32_DARK_TITLEBAR_BG = '#191b1f';
export const WIN32_DARK_TITLEBAR_SYMBOL = '#eff1f5';
export const WIN32_LIGHT_TITLEBAR_BG = '#f7f8fa';
export const WIN32_LIGHT_TITLEBAR_SYMBOL = '#1b1d21';
const HEX_COLOR_RE = /^#(?:[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;
export const MACOS_DEFAULT_BROWSER_SETTINGS_URL =
  'x-apple.systempreferences:com.apple.Desktop-Settings.extension';

export const DEFAULT_WINDOW_WIDTH = 1280;
export const DEFAULT_WINDOW_HEIGHT = 840;
export const MIN_WINDOW_WIDTH = 640;
export const MIN_WINDOW_HEIGHT = 480;
export const WINDOW_STATE_FILENAME = 'window-state.json';
export const CORE_FORCE_KILL_TIMEOUT_MS = 1_500;
export const HARD_EXIT_TIMEOUT_MS = 2_000;
export const MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES = 32 * 1024 * 1024;
const ALLOWED_CLIPBOARD_IMAGE_PREFIXES = [
  'data:image/png;base64,',
  'data:image/jpeg;base64,',
] as const;
const WINDOW_STATE_SAVE_DEBOUNCE_MS = 300;

export interface NativeImageLike {
  isEmpty: () => boolean;
}

export interface ClipboardImageDeps<TImage extends NativeImageLike = Electron.NativeImage> {
  createFromDataURL: (dataUrl: string) => TImage;
  writeImage: (image: TImage) => void | Promise<void>;
}

export async function writeImageToClipboard<TImage extends NativeImageLike = Electron.NativeImage>(
  dataUrl: unknown,
  deps: ClipboardImageDeps<TImage>,
): Promise<ClipboardWriteImageResult> {
  if (typeof dataUrl !== 'string' || dataUrl.length === 0) {
    return { ok: false, error: 'Image data URL must be a non-empty string' };
  }
  if (
    dataUrl.length > MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES ||
    Buffer.byteLength(dataUrl, 'utf8') > MAX_CLIPBOARD_IMAGE_DATA_URL_BYTES
  ) {
    return { ok: false, error: 'Image data URL exceeds 32 MiB limit' };
  }
  const prefixLower = dataUrl.slice(0, 24).toLowerCase();
  const matchedPrefix = ALLOWED_CLIPBOARD_IMAGE_PREFIXES.find((prefix) =>
    prefixLower.startsWith(prefix),
  );
  if (!matchedPrefix) {
    return {
      ok: false,
      error: 'Image data URL must start with data:image/png;base64, or data:image/jpeg;base64,',
    };
  }
  if (dataUrl.length <= matchedPrefix.length) {
    return { ok: false, error: 'Image data URL payload is empty' };
  }
  try {
    const img = deps.createFromDataURL(dataUrl);
    if (!img || img.isEmpty()) {
      return { ok: false, error: 'Decoded image is empty or invalid' };
    }
    await deps.writeImage(img);
    return { ok: true };
  } catch (err) {
    return {
      ok: false,
      error: err instanceof Error ? err.message : 'Failed to write image to clipboard',
    };
  }
}

// ---------------------------------------------------------------------------
// Exported pure helpers (unit-testable without booting Electron)
// ---------------------------------------------------------------------------

export function isEdzetOrigin(rawUrl: string, allowedOrigin: string): boolean {
  if (!rawUrl || !allowedOrigin || allowedOrigin === 'null') {
    return false;
  }
  try {
    return new URL(rawUrl).origin === allowedOrigin;
  } catch {
    return false;
  }
}

/**
 * Checks whether rawUrl targets the exact Edzet core origin over HTTP(S) or its
 * matching WebSocket upgrade scheme (ws:/wss:), with zero credentials and exact
 * hostname + port match (so localhost, [::1], other ports, and external origins
 * never match).
 */
export function isCoreCapabilityRequest(rawUrl: string, allowedCoreOrigin: string): boolean {
  if (!rawUrl || !allowedCoreOrigin || allowedCoreOrigin === 'null') {
    return false;
  }
  try {
    const core = new URL(allowedCoreOrigin);
    if (core.protocol !== 'http:' && core.protocol !== 'https:') {
      return false;
    }
    if (!core.hostname || core.username || core.password) {
      return false;
    }
    const target = new URL(rawUrl);
    if (target.username || target.password) {
      return false;
    }
    const protocolMatches =
      core.protocol === 'http:'
        ? target.protocol === 'http:' || target.protocol === 'ws:'
        : target.protocol === 'https:' || target.protocol === 'wss:';
    if (!protocolMatches) {
      return false;
    }
    return target.hostname === core.hostname && target.port === core.port;
  } catch {
    return false;
  }
}

export function buildCoreWebRequestUrls(allowedCoreOrigin: string): string[] {
  const core = new URL(allowedCoreOrigin);
  const wsProto = core.protocol === 'https:' ? 'wss:' : 'ws:';
  return [`${core.origin}/*`, `${wsProto}//${core.host}/*`];
}

export interface CoreHeaderDetailsLike {
  url: string;
  webContentsId?: number;
  requestHeaders: Record<string, string>;
}

/**
 * Builds the webRequest.onBeforeSendHeaders handler that injects X-Edzet-Core-Cap
 * EXCLUSIVELY on HTTP and WebSocket upgrade requests originating from mainWindow
 * or an authorized detached Edzet panel window and targeting the exact Edzet core origin.
 */
export function createCoreCapabilityHeaderInjector(
  getMainWin: () => MainWindowLike | null,
  getAllowedOrigin: () => string,
  getCapabilityToken: () => string,
  getAuthorizedWindows?: () => readonly MainWindowLike[],
): (
  details: CoreHeaderDetailsLike,
  callback: (response: { requestHeaders?: Record<string, string> }) => void,
) => void {
  return (details, callback) => {
    const token = getCapabilityToken();
    const mainWin = getMainWin();
    const wcId = details.webContentsId;
    const isMain = Boolean(
      mainWin && !mainWin.isDestroyed() && typeof wcId === 'number' && wcId === mainWin.webContents.id,
    );
    let isDetached = false;
    if (!isMain && typeof wcId === 'number' && getAuthorizedWindows) {
      for (const candidate of getAuthorizedWindows()) {
        if (candidate && !candidate.isDestroyed() && candidate.webContents.id === wcId) {
          isDetached = true;
          break;
        }
      }
    }
    if (
      !token ||
      (!isMain && !isDetached) ||
      !isCoreCapabilityRequest(details.url, getAllowedOrigin())
    ) {
      callback({});
      return;
    }

    const requestHeaders: Record<string, string> = {};
    let hasWindowName = false;
    for (const [k, v] of Object.entries(details.requestHeaders ?? {})) {
      const lower = k.toLowerCase();
      if (lower === CORE_CAPABILITY_HEADER.toLowerCase()) {
        continue;
      }
      if (lower === CORE_WINDOW_NAME_HEADER.toLowerCase()) {
        hasWindowName = true;
      }
      requestHeaders[k] = v;
    }
    requestHeaders[CORE_CAPABILITY_HEADER] = token;
    if (!hasWindowName) {
      requestHeaders[CORE_WINDOW_NAME_HEADER] = isMain ? 'main' : `detached-${wcId}`;
    }
    callback({ requestHeaders });
  };
}

export function parseCoreHandshakeLine(line: string): CoreHandshake {
  const parsed = JSON.parse(line.trim()) as Partial<CoreHandshake>;
  if (!parsed || typeof parsed !== 'object' || !parsed.url || !parsed.shellWs || !parsed.shellToken) {
    throw new Error('edzet-core handshake missing url, shellWs, or shellToken');
  }
  return {
    url: parsed.url,
    shellWs: parsed.shellWs,
    shellToken: parsed.shellToken,
    ...(typeof parsed.coreCapability === 'string' && parsed.coreCapability.length > 0
      ? { coreCapability: parsed.coreCapability }
      : {}),
  };
}

export interface MainWindowSenderEventLike {
  sender: { id: number };
  senderFrame?: { url?: string } | null;
}

export interface MainWindowLike {
  isDestroyed: () => boolean;
  webContents: { id: number };
}

export function createMainWindowSenderGuard(
  getMainWin: () => MainWindowLike | null,
  getAllowedOrigin: () => string,
  getAuthorizedWindows?: () => readonly MainWindowLike[],
): (event: MainWindowSenderEventLike) => void {
  return (event: MainWindowSenderEventLike): void => {
    const win = getMainWin();
    const senderFrameUrl = event.senderFrame?.url ?? '';
    const isMain = Boolean(win && !win.isDestroyed() && event.sender.id === win.webContents.id);
    let isDetached = false;
    if (!isMain && getAuthorizedWindows) {
      for (const candidate of getAuthorizedWindows()) {
        if (candidate && !candidate.isDestroyed() && candidate.webContents.id === event.sender.id) {
          isDetached = true;
          break;
        }
      }
    }
    if ((!isMain && !isDetached) || !isEdzetOrigin(senderFrameUrl, getAllowedOrigin())) {
      throw new Error('IPC caller is not the Edzet main window');
    }
  };
}

export type MainWindowNavigationDecision =
  | { action: 'allow' }
  | { action: 'deny'; externalUrl?: string };

export function evaluateMainWindowNavigation(
  targetUrl: string,
  allowedOrigin: string,
): MainWindowNavigationDecision {
  if (isEdzetOrigin(targetUrl, allowedOrigin)) {
    return { action: 'allow' };
  }
  try {
    const safeUrl = validateExternalUrl(targetUrl);
    return { action: 'deny', externalUrl: safeUrl };
  } catch {
    return { action: 'deny' };
  }
}

export function isAudienceWindowUrl(rawUrl: string, allowedOrigin: string): boolean {
  if (!isEdzetOrigin(rawUrl, allowedOrigin)) {
    return false;
  }
  try {
    return new URL(rawUrl).hash === '#edzet-audience';
  } catch {
    return false;
  }
}

export type WindowOpenDecision =
  | {
      action: 'allow';
      overrideBrowserWindowOptions: Electron.BrowserWindowConstructorOptions;
    }
  | {
      action: 'deny';
      externalUrl?: string;
    };

export function evaluateWindowOpen(
  rawUrl: string,
  allowedOrigin: string,
  isHeadlessTest = false,
  iconPath?: string,
): WindowOpenDecision {
  if (isEdzetOrigin(rawUrl, allowedOrigin)) {
    if (isAudienceWindowUrl(rawUrl, allowedOrigin)) {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: {
          title: 'Edzet Audience',
          ...(isHeadlessTest ? { show: false } : {}),
          ...(iconPath ? { icon: iconPath } : {}),
          webPreferences: {
            contextIsolation: true,
            nodeIntegration: false,
            sandbox: true,
          },
        },
      };
    }
    // Never forward Edzet-origin URLs to shell.openExternal.
    return { action: 'deny' };
  }

  try {
    const safe = validateExternalUrl(rawUrl);
    return { action: 'deny', externalUrl: safe };
  } catch {
    return { action: 'deny' };
  }
}

export interface ResolveWindowIconPathOptions {
  platform?: NodeJS.Platform | string;
  execPath?: string;
  resourcesPath?: string;
  moduleDir?: string;
  existsSync?: (filePath: string) => boolean;
}

export function resolveWindowIconPath(
  options?: ResolveWindowIconPathOptions,
): string | undefined {
  try {
    const platform = options?.platform ?? process.platform;
    const execPath = options?.execPath ?? process.execPath;
    const resourcesPath =
      options && 'resourcesPath' in options ? options.resourcesPath : process.resourcesPath;
    const moduleDir = options?.moduleDir ?? __dirname;
    const exists = options?.existsSync ?? fs.existsSync;

    const candidates: string[] = [];
    const execDir = execPath ? path.dirname(execPath) : '';

    if (platform === 'linux') {
      if (execDir) candidates.push(path.join(execDir, 'edzet.png'));
      if (resourcesPath) {
        candidates.push(path.join(resourcesPath, 'edzet.png'));
        candidates.push(path.join(resourcesPath, 'app', 'edzet.png'));
      }
      if (moduleDir) {
        candidates.push(path.resolve(moduleDir, '../../build/linux/edzet.png'));
        candidates.push(path.resolve(moduleDir, '../../build/icons/edzet-1024.png'));
      }
    } else {
      if (execDir) candidates.push(path.join(execDir, 'Edzet.ico'));
      if (resourcesPath) {
        candidates.push(path.join(resourcesPath, 'Edzet.ico'));
        candidates.push(path.join(resourcesPath, 'app', 'Edzet.ico'));
      }
      if (moduleDir) {
        candidates.push(path.resolve(moduleDir, '../../build/windows/Edzet.ico'));
        candidates.push(path.resolve(moduleDir, '../../build/icons/edzet-1024.png'));
      }
    }

    for (const candidate of candidates) {
      try {
        if (candidate && exists(candidate)) {
          return candidate;
        }
      } catch {
        // ignore individual path lookup errors
      }
    }
    return undefined;
  } catch {
    return undefined;
  }
}

export function buildWindowChromeOptions(
  platform: NodeJS.Platform | string,
  isDark: boolean,
  iconPath?: string,
  isDetached = false,
): Partial<Electron.BrowserWindowConstructorOptions> {
  if (platform === 'win32') {
    const bgColor = isDark ? WIN32_DARK_TITLEBAR_BG : WIN32_LIGHT_TITLEBAR_BG;
    const symbolColor = isDark ? WIN32_DARK_TITLEBAR_SYMBOL : WIN32_LIGHT_TITLEBAR_SYMBOL;
    return {
      titleBarStyle: 'hidden',
      titleBarOverlay: {
        color: WIN32_TITLEBAR_OVERLAY_COLOR,
        symbolColor,
        height: DEFAULT_TITLEBAR_OVERLAY_HEIGHT,
      },
      backgroundColor: bgColor,
      autoHideMenuBar: true,
      ...(iconPath ? { icon: iconPath } : {}),
    };
  }
  if (platform === 'darwin') {
    return isDetached ? { titleBarStyle: 'hiddenInset' } : {};
  }
  return {
    autoHideMenuBar: true,
    ...(iconPath ? { icon: iconPath } : {}),
  };
}

export interface NormalizedTitleBarOverlayOptions {
  color: string;
  symbolColor: string;
  height: number;
}

export function normalizeTitleBarOverlayOptions(
  raw: unknown,
): NormalizedTitleBarOverlayOptions {
  if (!raw || typeof raw !== 'object') {
    throw new Error('Title bar overlay options must be an object');
  }
  const obj = raw as Partial<WindowTitleBarOverlayOptions> & Record<string, unknown>;
  const color = typeof obj.color === 'string' ? obj.color.trim() : '';
  const symbolColor = typeof obj.symbolColor === 'string' ? obj.symbolColor.trim() : '';
  if (!HEX_COLOR_RE.test(color)) {
    throw new Error(`Invalid title bar overlay color: ${String(obj.color ?? '')}`);
  }
  if (!HEX_COLOR_RE.test(symbolColor)) {
    throw new Error(`Invalid title bar overlay symbolColor: ${String(obj.symbolColor ?? '')}`);
  }
  let height = DEFAULT_TITLEBAR_OVERLAY_HEIGHT;
  if (typeof obj.height === 'number' && Number.isFinite(obj.height)) {
    height = Math.min(
      MAX_TITLEBAR_OVERLAY_HEIGHT,
      Math.max(MIN_TITLEBAR_OVERLAY_HEIGHT, Math.round(obj.height)),
    );
  }
  return { color, symbolColor, height };
}

export type ThemeSource = 'system' | 'light' | 'dark';

export interface NativeThemeLike {
  themeSource: ThemeSource;
  readonly shouldUseDarkColors: boolean;
}

export interface BackgroundColorWindowLike {
  isDestroyed: () => boolean;
  setBackgroundColor?: (backgroundColor: string) => void;
}

export function normalizeThemeSource(raw: unknown): ThemeSource {
  if (raw === 'system' || raw === 'light' || raw === 'dark') {
    return raw;
  }
  throw new Error(`Invalid theme source: ${String(raw ?? '')}`);
}

export function parsePersistedThemeSource(raw: unknown): ThemeSource | undefined {
  if (raw === 'system' || raw === 'light' || raw === 'dark') {
    return raw;
  }
  return undefined;
}

export function resolveInitialIsDark(
  themeSource: ThemeSource | undefined,
  systemShouldUseDarkColors: boolean,
): boolean {
  if (themeSource === 'dark') {
    return true;
  }
  if (themeSource === 'light') {
    return false;
  }
  return Boolean(systemShouldUseDarkColors);
}

export function applyInitialThemeSource(
  themeSource: ThemeSource | undefined,
  theme: NativeThemeLike,
): boolean {
  const parsed = parsePersistedThemeSource(themeSource);
  if (parsed) {
    theme.themeSource = parsed;
  }
  return resolveInitialIsDark(parsed, theme.shouldUseDarkColors);
}

export function applyWindowBackgroundColor(
  windows: readonly (BackgroundColorWindowLike | null | undefined)[],
  bgColor: string,
): void {
  for (const win of windows) {
    if (win && !win.isDestroyed() && typeof win.setBackgroundColor === 'function') {
      try {
        win.setBackgroundColor(bgColor);
      } catch {
        // ignore window teardown errors
      }
    }
  }
}

export function buildCoreSpawnEnv(
  baseEnv: NodeJS.ProcessEnv,
  dataDir: string,
): NodeJS.ProcessEnv {
  return {
    ...baseEnv,
    EDZET_DATA_DIR: dataDir,
    EDZET_KEYCHAIN_SERVICE:
      (baseEnv.EDZET_KEYCHAIN_SERVICE ?? '').trim() || DEFAULT_KEYCHAIN_SERVICE,
    EDZET_OAUTH_SCHEME:
      (baseEnv.EDZET_OAUTH_SCHEME ?? '').trim() || DEFAULT_OAUTH_SCHEME,
  };
}

export function handleDarwinMicrophonePermission(
  getStatus: () => string,
  askAccess: () => Promise<boolean>,
  callback: (granted: boolean) => void,
): void {
  let status: string;
  try {
    status = getStatus();
  } catch {
    callback(false);
    return;
  }
  if (status === 'granted') {
    callback(true);
    return;
  }
  if (status === 'not-determined') {
    void askAccess().then(
      (granted) => callback(Boolean(granted)),
      () => callback(false),
    );
    return;
  }
  callback(false);
}

export type IncomingUrlRoute =
  | { kind: 'deep-link'; method: 'app.openUrl'; url: string }
  | { kind: 'http'; method: 'app.openHttpUrl'; url: string };

export function classifyIncomingUrl(raw: string): IncomingUrlRoute | null {
  const trimmed = String(raw ?? '').trim();
  if (!trimmed || trimmed.startsWith('-')) {
    return null;
  }
  const lower = trimmed.toLowerCase();
  if (lower.startsWith('edzet://') || lower.startsWith('edzet-electron://')) {
    return { kind: 'deep-link', method: 'app.openUrl', url: trimmed };
  }
  if (lower.startsWith('http://') || lower.startsWith('https://')) {
    try {
      const parsed = new URL(trimmed);
      if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
        return { kind: 'http', method: 'app.openHttpUrl', url: parsed.toString() };
      }
    } catch {
      return null;
    }
  }
  return null;
}

export function extractIncomingUrlsFromArgv(argv: readonly string[]): IncomingUrlRoute[] {
  const out: IncomingUrlRoute[] = [];
  for (const arg of argv) {
    if (!arg || arg.startsWith('-')) {
      continue;
    }
    const route = classifyIncomingUrl(arg);
    if (route) {
      out.push(route);
    }
  }
  return out;
}

export interface DefaultBrowserDeps {
  platform: NodeJS.Platform | string;
  isHeadlessTest?: boolean;
  isDefaultProtocolClient: (protocol: string) => boolean;
  setAsDefaultProtocolClient: (protocol: string) => boolean;
  openExternal: (url: string) => Promise<void>;
}

export function getDefaultBrowserStatus(
  deps: Pick<DefaultBrowserDeps, 'platform' | 'isDefaultProtocolClient'>,
): DefaultBrowserStatusResponse {
  const isDefault =
    Boolean(deps.isDefaultProtocolClient('http')) &&
    Boolean(deps.isDefaultProtocolClient('https'));
  return {
    isDefault,
    supported: true,
    platform: deps.platform,
  };
}

export async function setAsDefaultBrowser(
  deps: DefaultBrowserDeps,
): Promise<SetAsDefaultBrowserResponse> {
  deps.setAsDefaultProtocolClient('http');
  deps.setAsDefaultProtocolClient('https');

  const isDefault =
    Boolean(deps.isDefaultProtocolClient('http')) &&
    Boolean(deps.isDefaultProtocolClient('https'));

  let openedSettings = false;
  if (!isDefault && deps.platform === 'darwin' && !deps.isHeadlessTest) {
    try {
      await deps.openExternal(MACOS_DEFAULT_BROWSER_SETTINGS_URL);
      openedSettings = true;
    } catch {
      openedSettings = false;
    }
  }

  return { isDefault, openedSettings };
}

export interface DisplayLike {
  workArea: Electron.Rectangle;
}

export interface ScreenLike {
  getDisplayMatching: (rect: Electron.Rectangle) => DisplayLike;
  getPrimaryDisplay: () => DisplayLike;
}

export interface PersistedWindowState {
  x?: number;
  y?: number;
  width: number;
  height: number;
  maximized: boolean;
  themeSource?: ThemeSource;
}

export function resolveWindowStatePath(userDataDir: string): string {
  return path.join(userDataDir, WINDOW_STATE_FILENAME);
}

function safeWorkArea(display: DisplayLike | null | undefined): Electron.Rectangle | null {
  const wa = display?.workArea;
  if (
    !wa ||
    ![wa.x, wa.y, wa.width, wa.height].every(Number.isFinite) ||
    wa.width <= 0 ||
    wa.height <= 0
  ) {
    return null;
  }
  return {
    x: Math.round(wa.x),
    y: Math.round(wa.y),
    width: Math.round(wa.width),
    height: Math.round(wa.height),
  };
}

function defaultWindowStateForScreen(screenLike?: ScreenLike | null): PersistedWindowState {
  let width = DEFAULT_WINDOW_WIDTH;
  let height = DEFAULT_WINDOW_HEIGHT;
  try {
    const work = safeWorkArea(screenLike?.getPrimaryDisplay?.());
    if (work) {
      width = Math.max(MIN_WINDOW_WIDTH, Math.min(DEFAULT_WINDOW_WIDTH, work.width));
      height = Math.max(MIN_WINDOW_HEIGHT, Math.min(DEFAULT_WINDOW_HEIGHT, work.height));
    }
  } catch {
    // Fall back to default dimensions when screen API is unavailable.
  }
  return { width, height, maximized: false };
}

export function validateWindowBounds(
  raw: Partial<PersistedWindowState> | null | undefined,
  screenLike?: ScreenLike | null,
): PersistedWindowState {
  const fallback = defaultWindowStateForScreen(screenLike);
  if (!raw || typeof raw !== 'object') {
    return fallback;
  }
  const savedTheme = parsePersistedThemeSource(raw.themeSource);
  const withTheme = (bounds: PersistedWindowState): PersistedWindowState =>
    savedTheme ? { ...bounds, themeSource: savedTheme } : bounds;

  const rawW = Number(raw.width);
  const rawH = Number(raw.height);
  if (!Number.isFinite(rawW) || !Number.isFinite(rawH) || rawW <= 0 || rawH <= 0) {
    return withTheme(fallback);
  }

  let width = Math.max(MIN_WINDOW_WIDTH, Math.round(rawW));
  let height = Math.max(MIN_WINDOW_HEIGHT, Math.round(rawH));
  const maximized = Boolean(raw.maximized);

  const hasPos = Number.isFinite(raw.x) && Number.isFinite(raw.y);
  if (!hasPos) {
    try {
      const work = safeWorkArea(screenLike?.getPrimaryDisplay?.());
      if (work) {
        width = Math.min(width, Math.max(MIN_WINDOW_WIDTH, work.width));
        height = Math.min(height, Math.max(MIN_WINDOW_HEIGHT, work.height));
      }
    } catch {
      // keep clamped width/height
    }
    return withTheme({ width, height, maximized });
  }

  const candX = Math.round(Number(raw.x));
  const candY = Math.round(Number(raw.y));
  const candidate: Electron.Rectangle = { x: candX, y: candY, width, height };

  let work: Electron.Rectangle | null = null;
  try {
    work =
      safeWorkArea(screenLike?.getDisplayMatching?.(candidate)) ??
      safeWorkArea(screenLike?.getPrimaryDisplay?.());
  } catch {
    work = null;
  }

  if (!work) {
    return withTheme({ x: candX, y: candY, width, height, maximized });
  }

  const clampedW = Math.min(width, Math.max(MIN_WINDOW_WIDTH, work.width));
  const clampedH = Math.min(height, Math.max(MIN_WINDOW_HEIGHT, work.height));

  const overlapX =
    Math.min(candX + clampedW, work.x + work.width) - Math.max(candX, work.x);
  const overlapY =
    Math.min(candY + clampedH, work.y + work.height) - Math.max(candY, work.y);
  const minVisibleW = Math.min(120, clampedW);
  const minVisibleH = Math.min(60, clampedH);
  const titlebarVisible =
    candY >= work.y && candY <= work.y + Math.max(0, work.height - 40);

  if (overlapX >= minVisibleW && overlapY >= minVisibleH && titlebarVisible) {
    return withTheme({ x: candX, y: candY, width: clampedW, height: clampedH, maximized });
  }

  // Disconnected display or completely off-screen -> center inside workArea.
  if (overlapX <= 0 || overlapY <= 0) {
    return withTheme({
      x: work.x + Math.round(Math.max(0, work.width - clampedW) / 2),
      y: work.y + Math.round(Math.max(0, work.height - clampedH) / 2),
      width: clampedW,
      height: clampedH,
      maximized,
    });
  }

  // Partially off-screen -> pull back inside workArea.
  const maxX = work.x + Math.max(0, work.width - clampedW);
  const maxY = work.y + Math.max(0, work.height - clampedH);
  return withTheme({
    x: Math.min(Math.max(candX, work.x), maxX),
    y: Math.min(Math.max(candY, work.y), maxY),
    width: clampedW,
    height: clampedH,
    maximized,
  });
}

export function loadWindowState(
  statePath: string,
  screenLike?: ScreenLike | null,
  isHeadlessTest = false,
): PersistedWindowState {
  if (isHeadlessTest) {
    return { width: DEFAULT_WINDOW_WIDTH, height: DEFAULT_WINDOW_HEIGHT, maximized: false };
  }
  try {
    const rawText = fs.readFileSync(statePath, 'utf8');
    const parsed = JSON.parse(rawText) as Partial<PersistedWindowState>;
    return validateWindowBounds(parsed, screenLike);
  } catch {
    return defaultWindowStateForScreen(screenLike);
  }
}

export function loadPersistedThemeSource(
  statePath: string,
  isHeadlessTest = false,
): ThemeSource | undefined {
  if (isHeadlessTest || !statePath) {
    return undefined;
  }
  try {
    const rawText = fs.readFileSync(statePath, 'utf8');
    const parsed = JSON.parse(rawText) as { themeSource?: unknown };
    return parsePersistedThemeSource(parsed?.themeSource);
  } catch {
    return undefined;
  }
}

function normalizePersistedWindowState(state: PersistedWindowState): PersistedWindowState {
  const themeSource = parsePersistedThemeSource(state.themeSource);
  return {
    ...(Number.isFinite(state.x) ? { x: Math.round(Number(state.x)) } : {}),
    ...(Number.isFinite(state.y) ? { y: Math.round(Number(state.y)) } : {}),
    width: Math.max(MIN_WINDOW_WIDTH, Math.round(state.width)),
    height: Math.max(MIN_WINDOW_HEIGHT, Math.round(state.height)),
    maximized: Boolean(state.maximized),
    ...(themeSource ? { themeSource } : {}),
  };
}

let windowStateTmpSeq = 0;

export function savePersistedThemeSourceSync(
  statePath: string,
  themeSource: ThemeSource,
  isHeadlessTest = false,
): boolean {
  const normalized = normalizeThemeSource(themeSource);
  if (isHeadlessTest || !statePath) {
    return false;
  }
  try {
    let existing: Record<string, unknown> = {};
    try {
      const rawText = fs.readFileSync(statePath, 'utf8');
      const parsed = JSON.parse(rawText);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        existing = parsed as Record<string, unknown>;
      }
    } catch {
      // ignore missing/corrupt prior state
    }
    if (existing.themeSource === normalized) {
      return true;
    }
    const payload = { ...existing, themeSource: normalized };
    fs.mkdirSync(path.dirname(statePath), { recursive: true });
    const tmpPath = `${statePath}.${process.pid}.${Date.now()}.${++windowStateTmpSeq}.tmp`;
    fs.writeFileSync(tmpPath, JSON.stringify(payload, null, 2) + '\n', {
      encoding: 'utf8',
      mode: 0o600,
    });
    fs.renameSync(tmpPath, statePath);
    return true;
  } catch {
    return false;
  }
}

export function saveWindowStateSync(
  statePath: string,
  state: PersistedWindowState,
  isHeadlessTest = false,
): boolean {
  if (isHeadlessTest || !statePath) {
    return false;
  }
  const normalized = normalizePersistedWindowState(state);
  try {
    let detachedPanels: unknown;
    let prevThemeSource: ThemeSource | undefined;
    try {
      const prev = JSON.parse(fs.readFileSync(statePath, 'utf8')) as {
        detachedPanels?: unknown;
        themeSource?: unknown;
      };
      if (prev && typeof prev === 'object') {
        if (prev.detachedPanels && typeof prev.detachedPanels === 'object') {
          detachedPanels = prev.detachedPanels;
        }
        prevThemeSource = parsePersistedThemeSource(prev.themeSource);
      }
    } catch {
      // ignore missing/corrupt prior state
    }
    const payload = {
      ...normalized,
      ...(!normalized.themeSource && prevThemeSource ? { themeSource: prevThemeSource } : {}),
      ...(detachedPanels ? { detachedPanels } : {}),
    };
    fs.mkdirSync(path.dirname(statePath), { recursive: true });
    const tmpPath = `${statePath}.${process.pid}.${Date.now()}.${++windowStateTmpSeq}.tmp`;
    fs.writeFileSync(tmpPath, JSON.stringify(payload, null, 2) + '\n', {
      encoding: 'utf8',
      mode: 0o600,
    });
    fs.renameSync(tmpPath, statePath);
    return true;
  } catch {
    return false;
  }
}

export async function saveWindowStateAsync(
  statePath: string,
  state: PersistedWindowState,
  isHeadlessTest = false,
  shouldCommit?: () => boolean,
): Promise<boolean> {
  if (isHeadlessTest || !statePath) {
    return false;
  }
  const normalized = normalizePersistedWindowState(state);
  let tmpPath = '';
  try {
    let detachedPanels: unknown;
    let prevThemeSource: ThemeSource | undefined;
    try {
      const rawText = await fs.promises.readFile(statePath, 'utf8');
      const prev = JSON.parse(rawText) as {
        detachedPanels?: unknown;
        themeSource?: unknown;
      };
      if (prev && typeof prev === 'object') {
        if (prev.detachedPanels && typeof prev.detachedPanels === 'object') {
          detachedPanels = prev.detachedPanels;
        }
        prevThemeSource = parsePersistedThemeSource(prev.themeSource);
      }
    } catch {
      // ignore missing/corrupt prior state
    }
    const payload = {
      ...normalized,
      ...(!normalized.themeSource && prevThemeSource ? { themeSource: prevThemeSource } : {}),
      ...(detachedPanels ? { detachedPanels } : {}),
    };
    await fs.promises.mkdir(path.dirname(statePath), { recursive: true });
    tmpPath = `${statePath}.${process.pid}.${Date.now()}.${++windowStateTmpSeq}.tmp`;
    await fs.promises.writeFile(tmpPath, JSON.stringify(payload, null, 2) + '\n', {
      encoding: 'utf8',
      mode: 0o600,
    });
    if (shouldCommit && !shouldCommit()) {
      await fs.promises.unlink(tmpPath).catch(() => undefined);
      return false;
    }
    await fs.promises.rename(tmpPath, statePath);
    return true;
  } catch {
    if (tmpPath) {
      await fs.promises.unlink(tmpPath).catch(() => undefined);
    }
    return false;
  }
}

export interface DebouncedWindowStateSaver {
  schedule: (state: PersistedWindowState) => void;
  flushSync: (state?: PersistedWindowState) => boolean;
  cancel: () => void;
  waitForIdle: () => Promise<void>;
}

export function createDebouncedWindowStateSaver(options: {
  statePath: string;
  isHeadlessTest?: boolean;
  debounceMs?: number;
  writeAsync?: (
    statePath: string,
    state: PersistedWindowState,
    isHeadlessTest: boolean,
    shouldCommit?: () => boolean,
  ) => Promise<boolean>;
  writeSync?: (
    statePath: string,
    state: PersistedWindowState,
    isHeadlessTest: boolean,
  ) => boolean;
}): DebouncedWindowStateSaver {
  const isHeadlessTest = Boolean(options.isHeadlessTest);
  const debounceMs =
    typeof options.debounceMs === 'number' && Number.isFinite(options.debounceMs) && options.debounceMs >= 0
      ? options.debounceMs
      : WINDOW_STATE_SAVE_DEBOUNCE_MS;
  const writeAsync = options.writeAsync ?? saveWindowStateAsync;
  const writeSync = options.writeSync ?? saveWindowStateSync;

  let timer: NodeJS.Timeout | null = null;
  let latestState: PersistedWindowState | null = null;
  let dirty = false;
  let writeInFlight: Promise<void> | null = null;
  let needsFollowUp = false;
  let generation = 0;
  let canceled = false;

  const clearDebounceTimer = (): void => {
    if (timer !== null) {
      clearTimeout(timer);
      timer = null;
    }
  };

  const startAsyncWrite = (): void => {
    if (isHeadlessTest || canceled || !dirty || !latestState) return;
    if (writeInFlight) {
      needsFollowUp = true;
      return;
    }
    const snapshot = { ...latestState };
    const gen = ++generation;
    dirty = false;
    needsFollowUp = false;
    writeInFlight = writeAsync(options.statePath, snapshot, isHeadlessTest, () => gen === generation)
      .then(() => undefined)
      .catch(() => undefined)
      .finally(() => {
        writeInFlight = null;
        if ((needsFollowUp || dirty) && timer === null && !canceled) {
          needsFollowUp = false;
          startAsyncWrite();
        }
      });
  };

  return {
    schedule: (state: PersistedWindowState): void => {
      if (isHeadlessTest || canceled) return;
      latestState = { ...state };
      dirty = true;
      clearDebounceTimer();
      timer = setTimeout(() => {
        timer = null;
        startAsyncWrite();
      }, debounceMs);
      if (typeof timer.unref === 'function') {
        timer.unref();
      }
    },
    flushSync: (state?: PersistedWindowState): boolean => {
      clearDebounceTimer();
      if (isHeadlessTest) return false;
      if (state) {
        latestState = { ...state };
        dirty = true;
      }
      if (!dirty || !latestState) return false;
      generation += 1;
      dirty = false;
      needsFollowUp = false;
      return writeSync(options.statePath, latestState, isHeadlessTest);
    },
    cancel: (): void => {
      canceled = true;
      clearDebounceTimer();
      dirty = false;
      needsFollowUp = false;
    },
    waitForIdle: async (): Promise<void> => {
      while (writeInFlight) {
        await writeInFlight;
      }
    },
  };
}

export function normalizeFileFilters(rawFilters: FileFilterParam[]): FileFilter[] {
  const out: FileFilter[] = [];
  for (const f of rawFilters) {
    if (!f || typeof f !== 'object') continue;
    const name = String(f.name || f.displayName || 'Files');
    let extensions: string[] = [];
    if (Array.isArray(f.extensions) && f.extensions.length > 0) {
      extensions = f.extensions
        .map((ext) => String(ext).replace(/^\*?\./, '').trim())
        .filter(Boolean);
    } else if (typeof f.pattern === 'string' && f.pattern.trim()) {
      extensions = f.pattern
        .split(/[;,]/)
        .map((part) => part.trim().replace(/^\*?\./, ''))
        .filter(Boolean);
    }
    if (extensions.length > 0) {
      out.push({ name, extensions });
    }
  }
  return out;
}

export function shouldQuitOnWindowAllClosed(_platform: NodeJS.Platform | string): boolean {
  // Edzet is a single-window app: when macOS Edzet Remote keeps the app alive
  // on close, window.closing returns allow:false and hides the window rather
  // than closing it. Whenever window-all-closed fires on ANY platform
  // (including darwin), all windows are gone and the app must quit cleanly.
  return true;
}

export function shouldBypassPreventUnload(state: {
  isQuitting: boolean;
  allowWindowClose: boolean;
}): boolean {
  return Boolean(state.isQuitting || state.allowWindowClose);
}

export interface ClosableWindowLike {
  isDestroyed: () => boolean;
  destroy: () => void;
}

export interface TerminableProcessLike {
  killed?: boolean;
  exitCode?: number | null;
  signalCode?: NodeJS.Signals | null;
  kill: (signal?: NodeJS.Signals | number) => boolean | void;
  once?: (event: 'exit', listener: (...args: unknown[]) => void) => unknown;
}

export interface QuitFinalizerDeps {
  onBeginQuit?: () => void;
  flushWindowState?: () => void;
  clearCapability?: () => void;
  disposeRecorderTray?: () => void;
  shutdownBrowserTabs?: () => void;
  closeShellBridge?: () => void;
  getCoreProcess?: () => TerminableProcessLike | null;
  clearCoreProcess?: () => void;
  getAllWindows: () => ClosableWindowLike[];
  clearMainWindow?: () => void;
  appQuit: () => void;
  appExit: (code: number) => void;
  coreForceKillTimeoutMs?: number;
  hardExitTimeoutMs?: number;
  setTimer?: (fn: () => void, ms: number) => NodeJS.Timeout;
  clearTimer?: (timer: NodeJS.Timeout) => void;
}

export interface QuitFinalizer {
  finalizeQuit: () => void;
  teardownRuntime: () => void;
  clearTimers: () => void;
  isFinalized: () => boolean;
}

export function createQuitFinalizer(deps: QuitFinalizerDeps): QuitFinalizer {
  const coreForceKillTimeoutMs = deps.coreForceKillTimeoutMs ?? CORE_FORCE_KILL_TIMEOUT_MS;
  const hardExitTimeoutMs = deps.hardExitTimeoutMs ?? HARD_EXIT_TIMEOUT_MS;
  const setTimer = deps.setTimer ?? ((fn, ms) => setTimeout(fn, ms));
  const clearTimer = deps.clearTimer ?? ((timer) => clearTimeout(timer));

  let finalized = false;
  let terminatingCore: TerminableProcessLike | null = null;
  let coreKillTimer: NodeJS.Timeout | null = null;
  let hardExitTimer: NodeJS.Timeout | null = null;

  const isProcessAlive = (proc: TerminableProcessLike | null): proc is TerminableProcessLike =>
    Boolean(proc && proc.exitCode == null && proc.signalCode == null);

  const clearCoreKillTimer = (): void => {
    if (coreKillTimer !== null) {
      clearTimer(coreKillTimer);
      coreKillTimer = null;
    }
  };

  const clearHardExitTimer = (): void => {
    if (hardExitTimer !== null) {
      clearTimer(hardExitTimer);
      hardExitTimer = null;
    }
  };

  const forceKillCoreIfAlive = (): void => {
    const proc = terminatingCore ?? deps.getCoreProcess?.() ?? null;
    if (!isProcessAlive(proc)) {
      terminatingCore = null;
      return;
    }
    try {
      proc.kill('SIGKILL');
    } catch {
      // ignore
    }
  };

  const terminateCoreProcess = (): void => {
    const proc = deps.getCoreProcess?.() ?? null;
    deps.clearCoreProcess?.();
    if (!isProcessAlive(proc)) {
      return;
    }
    terminatingCore = proc;
    proc.once?.('exit', () => {
      clearCoreKillTimer();
      if (terminatingCore === proc) {
        terminatingCore = null;
      }
    });
    try {
      proc.kill('SIGTERM');
    } catch {
      // ignore
    }
    clearCoreKillTimer();
    const timer = setTimer(() => {
      coreKillTimer = null;
      forceKillCoreIfAlive();
    }, coreForceKillTimeoutMs);
    if (timer && typeof timer.unref === 'function') {
      timer.unref();
    }
    coreKillTimer = timer;
  };

  const teardownRuntime = (): void => {
    try {
      deps.clearCapability?.();
    } catch {
      // ignore
    }
    try {
      deps.disposeRecorderTray?.();
    } catch {
      // ignore
    }
    try {
      deps.shutdownBrowserTabs?.();
    } catch {
      // ignore
    }
    try {
      deps.closeShellBridge?.();
    } catch {
      // ignore
    }
    terminateCoreProcess();
  };

  const finalizeQuit = (): void => {
    deps.onBeginQuit?.();
    if (finalized) {
      return;
    }
    finalized = true;

    try {
      deps.flushWindowState?.();
    } catch {
      // ignore
    }

    teardownRuntime();

    for (const win of deps.getAllWindows()) {
      try {
        if (win && !win.isDestroyed()) {
          win.destroy();
        }
      } catch {
        // ignore
      }
    }
    try {
      deps.clearMainWindow?.();
    } catch {
      // ignore
    }

    clearHardExitTimer();
    const exitTimer = setTimer(() => {
      hardExitTimer = null;
      forceKillCoreIfAlive();
      deps.appExit(0);
    }, hardExitTimeoutMs);
    if (exitTimer && typeof exitTimer.unref === 'function') {
      exitTimer.unref();
    }
    hardExitTimer = exitTimer;

    deps.appQuit();
  };

  return {
    finalizeQuit,
    teardownRuntime,
    clearTimers: () => {
      clearCoreKillTimer();
      clearHardExitTimer();
    },
    isFinalized: () => finalized,
  };
}

// ---------------------------------------------------------------------------
// Electron Main Process Runtime
// ---------------------------------------------------------------------------

let mainWindow: BrowserWindow | null = null;
let flushMainWindowState: (() => void) | null = null;
let currentThemeSource: ThemeSource | undefined;
let mainAllowedOrigin = '';
let mainCoreUrl = '';
let mainCoreCapability = '';
let nativeElectronUserAgent = '';
let coreProcess: ChildProcess | null = null;
let shellBridge: ShellBridge | null = null;
let browserExtensions: BrowserExtensionManager | null = null;
let browserTabs: BrowserTabManager | null = null;
let detachedPanels: DetachedPanelManager<BrowserWindow> | null = null;
let recorderPermissions: RecorderPermissionsController | null = null;
let recorderTray: RecorderTrayController | null = null;
let gotSingleInstanceLock = false;
let isQuitting = false;
let beforeQuitInFlight = false;
let allowWindowClose = false;
const pendingIncomingUrls: IncomingUrlRoute[] = [];

const nativeDialogs = createNativeDialogController({
  platform: process.platform,
  isHeadlessTest: IS_HEADLESS_TEST,
  dialog,
  focusApp: (options) => app.focus(options),
  getFocusedWindow: () => BrowserWindow.getFocusedWindow(),
  getMainWindow: () => mainWindow,
});

function showNativeOpenDialog(
  opts: OpenDialogOptions,
  senderWindow?: BrowserWindow | null,
) {
  return nativeDialogs.showNativeOpenDialog(opts, senderWindow);
}

function showNativeSaveDialog(
  opts: SaveDialogOptions,
  senderWindow?: BrowserWindow | null,
) {
  return nativeDialogs.showNativeSaveDialog(opts, senderWindow);
}

const quitFinalizer = createQuitFinalizer({
  onBeginQuit: () => {
    isQuitting = true;
    allowWindowClose = true;
  },
  flushWindowState: () => {
    flushMainWindowState?.();
    detachedPanels?.flushPendingBoundsSync();
    detachedPanels?.closeAllForQuit();
  },
  clearCapability: () => {
    mainCoreCapability = '';
  },
  disposeRecorderTray: () => {
    if (recorderTray) {
      recorderTray.dispose();
      recorderTray = null;
    }
    recorderPermissions = null;
  },
  shutdownBrowserTabs: () => {
    if (browserTabs) {
      browserTabs.shutdownAll();
      browserTabs = null;
    }
  },
  closeShellBridge: () => {
    if (shellBridge) {
      shellBridge.close();
      shellBridge = null;
    }
  },
  getCoreProcess: () => coreProcess,
  clearCoreProcess: () => {
    coreProcess = null;
  },
  getAllWindows: () => BrowserWindow.getAllWindows(),
  clearMainWindow: () => {
    flushMainWindowState = null;
    mainWindow = null;
  },
  appQuit: () => {
    app.quit();
  },
  appExit: (code) => {
    app.exit(code);
  },
});

function teardownRuntime(): void {
  quitFinalizer.teardownRuntime();
}

function finalizeQuit(): void {
  quitFinalizer.finalizeQuit();
}

function focusMainWindow(): void {
  if (IS_HEADLESS_TEST || !mainWindow || mainWindow.isDestroyed()) {
    return;
  }
  if (mainWindow.isMinimized()) {
    mainWindow.restore();
  }
  mainWindow.show();
  mainWindow.focus();
}

function forwardOrQueueIncomingUrl(route: IncomingUrlRoute): void {
  if (route.kind === 'http') {
    focusMainWindow();
  }
  if (shellBridge && shellBridge.isConnected()) {
    shellBridge.notify(route.method, { url: route.url });
  } else {
    pendingIncomingUrls.push(route);
  }
}

function handleIncomingRawUrl(rawUrl: string): void {
  const route = classifyIncomingUrl(rawUrl);
  if (route) {
    forwardOrQueueIncomingUrl(route);
  }
}

function flushPendingIncomingUrls(): void {
  if (!shellBridge || !shellBridge.isConnected()) return;
  while (pendingIncomingUrls.length > 0) {
    const route = pendingIncomingUrls.shift();
    if (route) {
      if (route.kind === 'http') {
        focusMainWindow();
      }
      shellBridge.notify(route.method, { url: route.url });
    }
  }
}

// ---------------------------------------------------------------------------
// 2. Locating & spawning edzet-core
// ---------------------------------------------------------------------------
function resolveCoreBinaryPath(): string {
  const envBin = (process.env.EDZET_CORE_BIN ?? '').trim();
  if (envBin) {
    return envBin;
  }

  const exeName = process.platform === 'win32' ? 'edzet-core.exe' : 'edzet-core';
  const packagedBin = path.join(process.resourcesPath, 'bin', exeName);
  if (fs.existsSync(packagedBin)) {
    return packagedBin;
  }

  return path.resolve(__dirname, '../../build/bin', exeName);
}

function resolveEdzetDataDir(): string {
  const envDir = (process.env.EDZET_DATA_DIR ?? '').trim();
  if (envDir) {
    return envDir;
  }
  return path.join(app.getPath('appData'), APP_DISPLAY_NAME);
}

/**
 * Continuously drains post-handshake bytes from edzet-core's stdout pipe so
 * >64 KB of later stdout output can never fill the OS pipe buffer and block
 * the Go child process on write(1).
 */
export function drainCoreStdout(stdout: NodeJS.ReadableStream | null | undefined): void {
  if (!stdout) return;
  stdout.on('data', () => {
    // Discard post-handshake stdout chunks to prevent OS pipe backpressure.
  });
  if (typeof stdout.resume === 'function') {
    stdout.resume();
  }
}

/**
 * Reads the single-line JSON handshake from edzet-core's stdout and immediately
 * switches stdout into continuous draining mode after closing readline.
 */
export function readCoreHandshakeFromStdout(
  stdout: NodeJS.ReadableStream,
  timeoutMs = 20_000,
): { promise: Promise<CoreHandshake>; cancel: () => void } {
  let settled = false;
  let timeout: NodeJS.Timeout | null = null;
  let rl: readline.Interface | null = null;

  const cleanup = () => {
    if (timeout !== null) {
      clearTimeout(timeout);
      timeout = null;
    }
    if (rl) {
      rl.close();
      rl = null;
    }
  };

  const promise = new Promise<CoreHandshake>((resolve, reject) => {
    timeout = setTimeout(() => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(new Error('Timed out waiting for edzet-core handshake on stdout'));
    }, timeoutMs);

    rl = readline.createInterface({ input: stdout });
    rl.once('line', (line) => {
      if (settled) return;
      cleanup();
      drainCoreStdout(stdout);
      try {
        const handshake = parseCoreHandshakeLine(line);
        settled = true;
        resolve(handshake);
      } catch (err) {
        settled = true;
        reject(
          new Error(
            `Failed to parse edzet-core handshake: ${err instanceof Error ? err.message : String(err)}`,
          ),
        );
      }
    });
  });

  return {
    promise,
    cancel: () => {
      settled = true;
      cleanup();
    },
  };
}

function spawnEdzetCore(
  onSpawn?: (child: ChildProcess) => void,
): Promise<{ child: ChildProcess; handshake: CoreHandshake }> {
  const binPath = resolveCoreBinaryPath();
  if (!fs.existsSync(binPath)) {
    return Promise.reject(
      new Error(`edzet-core binary not found at "${binPath}". Build edzet-core or set EDZET_CORE_BIN.`),
    );
  }

  const args: string[] = [];
  if (process.argv.includes('--safe-mode')) {
    args.push('--safe-mode');
  }

  const env = buildCoreSpawnEnv(process.env, resolveEdzetDataDir());

  const child = spawn(binPath, args, {
    cwd: os.tmpdir(),
    stdio: ['ignore', 'pipe', 'inherit'],
    env,
    windowsHide: true,
  });
  onSpawn?.(child);

  return new Promise((resolve, reject) => {
    let settled = false;
    const handshakeReader = readCoreHandshakeFromStdout(child.stdout!, 20_000);

    handshakeReader.promise.then(
      (handshake) => {
        if (settled) return;
        settled = true;
        resolve({ child, handshake });
      },
      (err) => {
        if (settled) return;
        settled = true;
        try {
          child.kill('SIGTERM');
        } catch {
          // ignore
        }
        reject(err);
      },
    );

    child.once('error', (err) => {
      if (!settled) {
        settled = true;
        handshakeReader.cancel();
        reject(err);
      }
    });

    child.once('exit', (code, signal) => {
      if (coreProcess === child) {
        coreProcess = null;
      }
      if (!settled) {
        settled = true;
        handshakeReader.cancel();
        reject(
          new Error(`edzet-core exited before handshake (code=${code}, signal=${signal})`),
        );
      } else if (!isQuitting) {
        // Core exited unexpectedly; log and shut down shell cleanly.
        console.error(
          `[edzet] edzet-core exited unexpectedly (code=${code}, signal=${signal})`,
        );
        finalizeQuit();
      }
    });
  });
}

// ---------------------------------------------------------------------------
// 3. Preload IPC handlers & shell RPC handlers
// ---------------------------------------------------------------------------
function registerPreloadIpc(
  getMainWin: () => BrowserWindow | null,
  getAllowedOrigin: () => string,
  getAuthorizedWindows: () => readonly MainWindowLike[],
): void {
  const assertAuthorizedWindowSender = createMainWindowSenderGuard(
    getMainWin,
    getAllowedOrigin,
    getAuthorizedWindows,
  );

  ipcMain.handle('edzet:clipboard-write', (event, text: unknown) => {
    assertAuthorizedWindowSender(event);
    clipboard.writeText(String(text ?? ''));
  });

  ipcMain.handle('edzet:clipboard-read', (event) => {
    assertAuthorizedWindowSender(event);
    return clipboard.readText();
  });

  ipcMain.handle('edzet:clipboard-write-image', async (event, dataUrl: unknown) => {
    assertAuthorizedWindowSender(event);
    return writeImageToClipboard(dataUrl, {
      createFromDataURL: (url) => nativeImage.createFromDataURL(url),
      writeImage: async (img) => {
        const legacyClipboard = clipboard as unknown as {
          writeImage?: (image: Electron.NativeImage) => void;
        };
        if (typeof legacyClipboard.writeImage === 'function') {
          legacyClipboard.writeImage(img);
          return;
        }
        const png = img.toPNG();
        if (!png || png.length === 0) {
          throw new Error('Failed to encode clipboard image as PNG');
        }
        await clipboard.write([
          new ClipboardItem({
            'image/png': new Blob([new Uint8Array(png)], { type: 'image/png' }),
          }),
        ]);
      },
    });
  });

  ipcMain.handle('edzet:open-external', async (event, rawUrl: unknown) => {
    assertAuthorizedWindowSender(event);
    const safeUrl = validateExternalUrl(String(rawUrl ?? ''));
    await shell.openExternal(safeUrl);
  });

  ipcMain.handle('edzet:window-set-titlebar-overlay', (event, rawOptions: unknown) => {
    assertAuthorizedWindowSender(event);
    const overlay = normalizeTitleBarOverlayOptions(rawOptions);
    if (process.platform !== 'win32') {
      return;
    }
    const win = BrowserWindow.fromWebContents(event.sender);
    if (win && !win.isDestroyed() && typeof win.setTitleBarOverlay === 'function') {
      win.setTitleBarOverlay(overlay);
    }
  });

  ipcMain.handle('edzet:window-set-theme-source', (event, rawTheme: unknown) => {
    assertAuthorizedWindowSender(event);
    const theme = normalizeThemeSource(rawTheme);
    currentThemeSource = theme;
    nativeTheme.themeSource = theme;
    const windowStatePath = resolveWindowStatePath(app.getPath('userData'));
    savePersistedThemeSourceSync(windowStatePath, theme, IS_HEADLESS_TEST);
    if (process.platform === 'win32') {
      const isDark = resolveInitialIsDark(theme, nativeTheme.shouldUseDarkColors);
      const bgColor = isDark ? WIN32_DARK_TITLEBAR_BG : WIN32_LIGHT_TITLEBAR_BG;
      applyWindowBackgroundColor(
        [mainWindow, ...(detachedPanels ? detachedPanels.getAllWindows() : [])],
        bgColor,
      );
    }
  });

  ipcMain.handle('edzet:open-detached-panel', (event, panelId: unknown, title?: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!detachedPanels) {
      throw new Error('Detached panel manager is not initialized');
    }
    return detachedPanels.openDetachedPanel(panelId, title);
  });

  ipcMain.handle('edzet:dock-panel-back', (event, panelId: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!detachedPanels) {
      throw new Error('Detached panel manager is not initialized');
    }
    return detachedPanels.dockPanelBack(panelId);
  });

  ipcMain.handle('edzet:list-detached-panels', (event) => {
    assertAuthorizedWindowSender(event);
    return detachedPanels ? detachedPanels.listDetachedPanels() : [];
  });

  ipcMain.handle('edzet:browser-set-viewport-preset', (event, rawPreset: unknown) => {
    assertAuthorizedWindowSender(event);
    const preset = normalizeBrowserViewportPreset(rawPreset);
    const applied = browserTabs ? browserTabs.setViewportPreset(preset) : preset;
    return { ok: true, preset: applied };
  });

  ipcMain.handle('edzet:browser-set-bounds', (event, rawRect: unknown, rawVisible?: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserTabs || !rawRect || typeof rawRect !== 'object') {
      return;
    }
    const visible = rawVisible === undefined ? undefined : Boolean(rawVisible);
    browserTabs.setViewportBoundsDirect(rawRect as ViewportRect, visible);
  });

  ipcMain.handle('edzet:browser-extensions-list', (event) => {
    assertAuthorizedWindowSender(event);
    return browserExtensions ? browserExtensions.listExtensions() : [];
  });

  ipcMain.handle('edzet:browser-extensions-install-store', async (event, idOrUrl: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    return browserExtensions.installFromWebStore(String(idOrUrl ?? ''));
  });

  ipcMain.handle('edzet:browser-extensions-install-unpacked', async (event) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    const opts: OpenDialogOptions = {
      title: 'Load Unpacked Chrome Extension',
      buttonLabel: 'Load Extension',
      properties: ['openDirectory'],
    };
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    const result = await showNativeOpenDialog(opts, senderWindow);
    if (result.busy) {
      throw new Error(result.error || NATIVE_DIALOG_BUSY_MESSAGE);
    }
    if (result.canceled || result.filePaths.length === 0) {
      return null;
    }
    return browserExtensions.installUnpacked(result.filePaths[0]);
  });

  ipcMain.handle('edzet:browser-extensions-install-crx', async (event) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    const opts: OpenDialogOptions = {
      title: 'Install Chrome Extension (.crx)',
      buttonLabel: 'Install Extension',
      filters: [{ name: 'Chrome Extension (.crx)', extensions: ['crx'] }],
      properties: ['openFile'],
    };
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    const result = await showNativeOpenDialog(opts, senderWindow);
    if (result.busy) {
      throw new Error(result.error || NATIVE_DIALOG_BUSY_MESSAGE);
    }
    if (result.canceled || result.filePaths.length === 0) {
      return null;
    }
    return browserExtensions.installFromCrxFile(result.filePaths[0]);
  });

  ipcMain.handle(
    'edzet:browser-extensions-set-enabled',
    async (event, id: unknown, enabled: unknown) => {
      assertAuthorizedWindowSender(event);
      if (!browserExtensions) {
        throw new Error('Browser extension manager is not initialized');
      }
      return browserExtensions.setEnabled(String(id ?? ''), Boolean(enabled));
    },
  );

  ipcMain.handle(
    'edzet:browser-extensions-set-allow-ai',
    (event, id: unknown, allow: unknown) => {
      assertAuthorizedWindowSender(event);
      if (!browserExtensions) {
        throw new Error('Browser extension manager is not initialized');
      }
      return browserExtensions.setAllowAiChat(String(id ?? ''), Boolean(allow));
    },
  );

  ipcMain.handle('edzet:browser-extensions-remove', async (event, id: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    return browserExtensions.removeExtension(String(id ?? ''));
  });

  ipcMain.handle('edzet:browser-extensions-trigger', async (event, id: unknown, rawOpts?: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    const opts =
      rawOpts && typeof rawOpts === 'object' ? (rawOpts as { openInTab?: unknown }) : {};
    const openInTab = Boolean(opts.openInTab);
    if (browserTabs) {
      return browserTabs.triggerExtension(String(id ?? ''), {
        fromAi: false,
        openInTab,
      });
    }
    return browserExtensions.triggerExtension(String(id ?? ''), {
      fromAi: false,
      openInTab,
    });
  });

  ipcMain.handle('edzet:browser-extensions-open-options', async (event, id: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions) {
      throw new Error('Browser extension manager is not initialized');
    }
    await browserTabs?.ensureDefaultExtensionSession();
    return browserExtensions.openOptions(
      String(id ?? ''),
      (url) => (browserTabs ? browserTabs.openExtensionTab(url) : Promise.resolve('')),
    );
  });

  ipcMain.handle('edzet:browser-extension-popup-open', async (event, extensionId: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserExtensions || !browserTabs) {
      throw new Error('Browser extension popup host is not initialized');
    }
    const id = String(extensionId ?? '').trim();
    await browserTabs.ensureDefaultExtensionSession();
    const { record, url } = browserExtensions.resolvePopupTarget(id);
    return browserTabs.openExtensionPopup(record.id, url);
  });

  ipcMain.handle('edzet:browser-extension-popup-bounds', (event, rawRect: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserTabs || !rawRect || typeof rawRect !== 'object') {
      return;
    }
    const rect = rawRect as { x: number; y: number; width: number; height: number };
    browserTabs.setExtensionPopupBounds(rect);
  });

  ipcMain.handle('edzet:browser-extension-popup-close', (event) => {
    assertAuthorizedWindowSender(event);
    browserTabs?.closeExtensionPopup();
    return { ok: true };
  });

  ipcMain.handle('edzet:browser-extension-popup-state', (event) => {
    assertAuthorizedWindowSender(event);
    return browserTabs ? browserTabs.getExtensionPopupState() : { open: false };
  });

  ipcMain.handle('edzet:browser-bubbles-state', (event, rawState: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserTabs || !rawState || typeof rawState !== 'object') {
      return;
    }
    browserTabs.updateBubblesOverlayState(rawState as BrowserBubblesOverlayState);
  });

  ipcMain.handle('edzet:browser-bubbles-bounds', (event, rawRect: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserTabs || !rawRect || typeof rawRect !== 'object') {
      return;
    }
    browserTabs.setBubblesOverlayBounds(rawRect as ViewportRect);
  });

  ipcMain.handle('edzet:browser-bubbles-ready', (event) => {
    assertAuthorizedWindowSender(event);
    browserTabs?.markBubblesOverlayReady();
  });

  ipcMain.handle('edzet:browser-bubbles-action', (event, rawAction: unknown) => {
    assertAuthorizedWindowSender(event);
    if (!browserTabs || !rawAction || typeof rawAction !== 'object') {
      return;
    }
    browserTabs.dispatchBubblesOverlayAction(rawAction as BrowserBubblesOverlayAction);
  });
}

async function printHtmlDocument(rawParams: unknown): Promise<PrintHtmlResult> {
  const params = (
    rawParams && typeof rawParams === 'object' ? rawParams : {}
  ) as PrintHtmlParams;
  const html = typeof params.html === 'string' ? params.html : '';
  if (!html.trim()) {
    throw new Error('print.html requires non-empty html');
  }

  if (IS_HEADLESS_TEST) {
    return { ok: true, headless: true };
  }

  let tempDir: string | null = null;
  let printWin: BrowserWindow | null = null;

  try {
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'edzet-print-'));
    const tempFile = path.join(tempDir, 'document.html');
    fs.writeFileSync(tempFile, html, { encoding: 'utf8', mode: 0o600 });

    printWin = new BrowserWindow({
      show: false,
      webPreferences: {
        javascript: false,
        contextIsolation: true,
        nodeIntegration: false,
        sandbox: true,
      },
    });

    printWin.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));

    await new Promise<void>((resolve, reject) => {
      if (!printWin || printWin.isDestroyed()) {
        reject(new Error('Print window was destroyed before load'));
        return;
      }
      let settled = false;
      const finish = (err?: Error) => {
        if (settled) return;
        settled = true;
        clearTimeout(loadTimer);
        if (err) reject(err);
        else resolve();
      };
      const loadTimer = setTimeout(() => {
        finish(new Error('Timed out loading print HTML'));
      }, 15_000);

      printWin.webContents.once('did-finish-load', () => finish());
      printWin.webContents.once('did-fail-load', (_ev, code, desc) => {
        finish(new Error(`Failed to load print HTML (${code}): ${desc}`));
      });

      void printWin.loadFile(tempFile).catch((err: unknown) => {
        finish(err instanceof Error ? err : new Error(String(err)));
      });
    });

    const result = await new Promise<PrintHtmlResult>((resolve, reject) => {
      if (!printWin || printWin.isDestroyed()) {
        reject(new Error('Print window was destroyed before printing'));
        return;
      }
      printWin.webContents.print({ silent: false }, (success, failureReason) => {
        if (success) {
          resolve({ ok: true, canceled: false });
          return;
        }
        const reason = String(failureReason ?? '').trim();
        if (!reason || /^cancel/i.test(reason)) {
          resolve({ ok: false, canceled: true });
          return;
        }
        reject(new Error(`Print failed: ${reason}`));
      });
    });

    return result;
  } finally {
    if (printWin && !printWin.isDestroyed()) {
      try {
        printWin.destroy();
      } catch {
        // ignore
      }
    }
    if (tempDir) {
      try {
        fs.rmSync(tempDir, { recursive: true, force: true });
      } catch {
        // ignore
      }
    }
  }
}

function registerShellHandlers(bridge: ShellBridge): void {
  bridge.handle('dialog.openFile', async (rawParams) => {
    const params = (rawParams && typeof rawParams === 'object'
      ? rawParams
      : {}) as OpenFileDialogParams;

    const properties: OpenDialogOptions['properties'] = [];
    const canChooseDirectories = Boolean(params.canChooseDirectories);
    const canChooseFiles =
      params.canChooseFiles !== undefined ? Boolean(params.canChooseFiles) : !canChooseDirectories;
    if (canChooseFiles) properties.push('openFile');
    if (canChooseDirectories) properties.push('openDirectory');
    if (params.canCreateDirectories) properties.push('createDirectory');
    if (params.allowMultiple || params.allowsMultipleSelection || params.multiSelections) {
      properties.push('multiSelections');
    }
    if (params.showHiddenFiles) {
      properties.push('showHiddenFiles');
    }
    if (properties.length === 0) {
      properties.push('openFile');
    }

    const opts: OpenDialogOptions = {
      ...(params.title ? { title: params.title } : {}),
      ...(params.buttonLabel ? { buttonLabel: params.buttonLabel } : {}),
      ...(params.defaultPath || params.defaultDirectory
        ? { defaultPath: params.defaultPath || params.defaultDirectory }
        : {}),
      ...(params.filters ? { filters: normalizeFileFilters(params.filters) } : {}),
      properties,
    };

    const result = await showNativeOpenDialog(opts);
    if (result.busy) {
      throw new Error(result.error || NATIVE_DIALOG_BUSY_MESSAGE);
    }

    return {
      paths: result.canceled ? [] : result.filePaths,
      canceled: result.canceled,
    };
  });

  bridge.handle('dialog.saveFile', async (rawParams) => {
    const params = (rawParams && typeof rawParams === 'object'
      ? rawParams
      : {}) as SaveFileDialogParams;

    let defaultPath = params.defaultPath ?? '';
    if (!defaultPath && params.defaultDirectory && params.filename) {
      defaultPath = path.join(params.defaultDirectory, params.filename);
    } else if (!defaultPath && params.filename) {
      defaultPath = params.filename;
    } else if (!defaultPath && params.defaultDirectory) {
      defaultPath = params.defaultDirectory;
    }

    const opts: SaveDialogOptions = {
      ...(params.title ? { title: params.title } : {}),
      ...(params.buttonLabel ? { buttonLabel: params.buttonLabel } : {}),
      ...(defaultPath ? { defaultPath } : {}),
      ...(params.filters ? { filters: normalizeFileFilters(params.filters) } : {}),
      ...(params.canCreateDirectories ? { properties: ['createDirectory'] } : {}),
    };

    const result = await showNativeSaveDialog(opts);
    if (result.busy) {
      throw new Error(result.error || NATIVE_DIALOG_BUSY_MESSAGE);
    }

    return {
      path: result.canceled ? '' : (result.filePath ?? ''),
      canceled: result.canceled,
    };
  });

  bridge.handle('shell.openExternal', async (rawParams) => {
    const params =
      rawParams && typeof rawParams === 'object'
        ? (rawParams as { url?: unknown })
        : { url: rawParams };
    const safeUrl = validateExternalUrl(String(params.url ?? ''));
    await shell.openExternal(safeUrl);
    return { ok: true };
  });

  bridge.handle('shell.getDefaultBrowserStatus', () =>
    getDefaultBrowserStatus({
      platform: process.platform,
      isDefaultProtocolClient: (protocol) => app.isDefaultProtocolClient(protocol),
    }),
  );

  bridge.handle('shell.setAsDefaultBrowser', () =>
    setAsDefaultBrowser({
      platform: process.platform,
      isHeadlessTest: IS_HEADLESS_TEST,
      isDefaultProtocolClient: (protocol) => app.isDefaultProtocolClient(protocol),
      setAsDefaultProtocolClient: (protocol) => app.setAsDefaultProtocolClient(protocol),
      openExternal: (url) => shell.openExternal(url),
    }),
  );

  bridge.handle('print.html', (rawParams) => printHtmlDocument(rawParams));

  bridge.handle('window.show', () => {
    focusMainWindow();
    return { ok: true };
  });

  bridge.handle('window.hide', () => {
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.hide();
    }
    return { ok: true };
  });

  bridge.handle('window.close', () => {
    allowWindowClose = true;
    if (mainWindow && !mainWindow.isDestroyed()) {
      mainWindow.close();
    }
    return { ok: true };
  });

  bridge.handle('window.openDetachedPanel', (rawParams) => {
    const params = (
      rawParams && typeof rawParams === 'object' ? rawParams : {}
    ) as { panelId?: unknown; title?: unknown };
    if (!detachedPanels) {
      throw new Error('Detached panel manager is not initialized');
    }
    return detachedPanels.openDetachedPanel(params.panelId, params.title);
  });

  bridge.handle('window.dockPanelBack', (rawParams) => {
    const params = (
      rawParams && typeof rawParams === 'object' ? rawParams : {}
    ) as { panelId?: unknown };
    if (!detachedPanels) {
      throw new Error('Detached panel manager is not initialized');
    }
    return detachedPanels.dockPanelBack(params.panelId);
  });

  bridge.handle('window.listDetachedPanels', () => ({
    detachedPanels: detachedPanels ? detachedPanels.listDetachedPanels() : [],
  }));

  bridge.handle('app.quit', () => {
    isQuitting = true;
    allowWindowClose = true;
    setImmediate(() => {
      finalizeQuit();
    });
    return { ok: true };
  });
}

// ---------------------------------------------------------------------------
// 4. Main window creation & origin-scoped permissions
// ---------------------------------------------------------------------------
function createMainWindow(handshake: CoreHandshake): BrowserWindow {
  const allowedOrigin = new URL(handshake.url).origin;
  const windowStatePath = resolveWindowStatePath(app.getPath('userData'));
  const initialState = loadWindowState(windowStatePath, screen, IS_HEADLESS_TEST);
  currentThemeSource = initialState.themeSource;
  const initialIsDark = applyInitialThemeSource(initialState.themeSource, nativeTheme);
  const iconPath = resolveWindowIconPath();
  const chromeOptions = buildWindowChromeOptions(
    process.platform,
    initialIsDark,
    iconPath,
    false,
  );

  const win = new BrowserWindow({
    ...(initialState.x !== undefined && initialState.y !== undefined
      ? { x: initialState.x, y: initialState.y }
      : {}),
    width: initialState.width,
    height: initialState.height,
    minWidth: MIN_WINDOW_WIDTH,
    minHeight: MIN_WINDOW_HEIGHT,
    title: APP_DISPLAY_NAME,
    ...chromeOptions,
    show: !IS_HEADLESS_TEST,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });

  configureNonMacWindowChromeMenu(win);

  if (!IS_HEADLESS_TEST && initialState.maximized) {
    win.maximize();
  }

  let lastNormalBounds: Electron.Rectangle = {
    x: initialState.x ?? win.getBounds().x,
    y: initialState.y ?? win.getBounds().y,
    width: initialState.width,
    height: initialState.height,
  };
  const windowStateSaver = createDebouncedWindowStateSaver({
    statePath: windowStatePath,
    isHeadlessTest: IS_HEADLESS_TEST,
    debounceMs: WINDOW_STATE_SAVE_DEBOUNCE_MS,
  });

  const captureWindowState = (): PersistedWindowState => {
    if (!win.isDestroyed() && !win.isMaximized() && !win.isMinimized() && !win.isFullScreen()) {
      const current = typeof win.getNormalBounds === 'function' ? win.getNormalBounds() : win.getBounds();
      if (current.width >= MIN_WINDOW_WIDTH && current.height >= MIN_WINDOW_HEIGHT) {
        lastNormalBounds = { ...current };
      }
    }
    return {
      x: Math.round(lastNormalBounds.x),
      y: Math.round(lastNormalBounds.y),
      width: Math.max(MIN_WINDOW_WIDTH, Math.round(lastNormalBounds.width)),
      height: Math.max(MIN_WINDOW_HEIGHT, Math.round(lastNormalBounds.height)),
      maximized: !win.isDestroyed() && win.isMaximized(),
      ...(currentThemeSource ? { themeSource: currentThemeSource } : {}),
    };
  };

  const flushWindowState = () => {
    if (IS_HEADLESS_TEST || win.isDestroyed()) return;
    windowStateSaver.flushSync(captureWindowState());
  };
  flushMainWindowState = flushWindowState;

  const scheduleWindowStateSave = () => {
    if (IS_HEADLESS_TEST || win.isDestroyed()) return;
    // Update lastNormalBounds immediately when resizing/moving in normal state
    // so maximize/close immediately after never loses the latest geometry.
    if (!win.isMaximized() && !win.isMinimized() && !win.isFullScreen()) {
      const current = typeof win.getNormalBounds === 'function' ? win.getNormalBounds() : win.getBounds();
      if (current.width >= MIN_WINDOW_WIDTH && current.height >= MIN_WINDOW_HEIGHT) {
        lastNormalBounds = { ...current };
      }
    }
    windowStateSaver.schedule(captureWindowState());
  };

  if (!IS_HEADLESS_TEST) {
    win.on('resize', scheduleWindowStateSave);
    win.on('move', scheduleWindowStateSave);
    win.on('maximize', scheduleWindowStateSave);
    win.on('unmaximize', scheduleWindowStateSave);
  }

  const allowedPermissions = new Set([
    'clipboard-read',
    'clipboard-sanitized-write',
    'media',
    'fullscreen',
  ]);

  win.webContents.session.setPermissionRequestHandler((webContents, permission, callback, details) => {
    const requestingUrl = details?.requestingUrl || webContents.getURL();
    if (!isEdzetOrigin(requestingUrl, allowedOrigin) || !allowedPermissions.has(permission)) {
      callback(false);
      return;
    }
    if (permission === 'media') {
      const mediaTypes = (details as Electron.MediaAccessPermissionRequest)?.mediaTypes;
      // Grant microphone ('audio') cleanly; deny camera ('video') unless requested by audio-only check.
      if (Array.isArray(mediaTypes) && mediaTypes.some((m) => m !== 'audio')) {
        callback(false);
        return;
      }
      if (process.platform === 'darwin') {
        handleDarwinMicrophonePermission(
          () => systemPreferences.getMediaAccessStatus('microphone'),
          () => systemPreferences.askForMediaAccess('microphone'),
          callback,
        );
        return;
      }
    }
    callback(true);
  });

  win.webContents.session.setPermissionCheckHandler((_webContents, permission, requestingOrigin, details) => {
    if (!isEdzetOrigin(requestingOrigin, allowedOrigin) || !allowedPermissions.has(permission)) {
      return false;
    }
    if (permission === 'media') {
      const mediaType = (details as { mediaType?: string })?.mediaType;
      if (mediaType && mediaType !== 'audio') {
        return false;
      }
    }
    return true;
  });

  // Never allow mainWindow to navigate away from Edzet while keeping preload IPC.
  win.webContents.on('will-navigate', (event, targetUrl) => {
    const decision = evaluateMainWindowNavigation(targetUrl, allowedOrigin);
    if (decision.action === 'allow') {
      return;
    }
    event.preventDefault();
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
  });

  win.webContents.on('will-redirect', (event, targetUrl, _isInPlace, isMainFrame) => {
    if (!isMainFrame) {
      return;
    }
    const decision = evaluateMainWindowNavigation(targetUrl, allowedOrigin);
    if (decision.action === 'allow') {
      return;
    }
    event.preventDefault();
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
  });

  // Allow only the sandboxed #edzet-audience presenter window (no preload).
  // Never forward Edzet-origin URLs to shell.openExternal.
  win.webContents.setWindowOpenHandler(({ url }) => {
    const decision = evaluateWindowOpen(
      url,
      allowedOrigin,
      IS_HEADLESS_TEST,
      process.platform === 'darwin' ? undefined : iconPath,
    );
    if (decision.action === 'allow') {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: decision.overrideBrowserWindowOptions,
      };
    }
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
    return { action: 'deny' };
  });

  // Never let renderer beforeunload listeners veto a confirmed close or quit.
  win.webContents.on('will-prevent-unload', (event) => {
    if (shouldBypassPreventUnload({ isQuitting, allowWindowClose })) {
      event.preventDefault();
    }
  });

  // Lock down any child audience window so it cannot navigate off-origin or spawn popups.
  win.webContents.on('did-create-window', (childWin) => {
    configureNonMacWindowChromeMenu(childWin);
    childWin.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    childWin.webContents.on('will-navigate', (event, targetUrl) => {
      if (!isEdzetOrigin(targetUrl, allowedOrigin)) {
        event.preventDefault();
      }
    });
    childWin.webContents.on('will-prevent-unload', (event) => {
      if (shouldBypassPreventUnload({ isQuitting, allowWindowClose })) {
        event.preventDefault();
      }
    });
  });

  // Coordinate close with edzet-core via window.closing with a short timeout fallback.
  let closeInFlight = false;
  win.on('close', (event) => {
    flushWindowState();
    if (allowWindowClose || isQuitting || !shellBridge || !shellBridge.isConnected()) {
      return;
    }
    event.preventDefault();
    if (beforeQuitInFlight || closeInFlight) {
      return;
    }
    closeInFlight = true;

    void shellBridge
      .call<{ preventClose?: boolean; cancel?: boolean; allow?: boolean }>('window.closing', {}, 2_500)
      .then((res) => {
        const shouldPrevent = Boolean(
          res && (res.preventClose === true || res.cancel === true || res.allow === false),
        );
        if (!shouldPrevent && !isQuitting) {
          allowWindowClose = true;
          if (!win.isDestroyed()) {
            win.close();
          }
        }
      })
      .catch(() => {
        // Never deadlock window close if edzet-core doesn't respond in time.
        if (!isQuitting) {
          allowWindowClose = true;
          if (!win.isDestroyed()) {
            win.close();
          }
        }
      })
      .finally(() => {
        closeInFlight = false;
      });
  });

  win.on('closed', () => {
    windowStateSaver.cancel();
    if (mainWindow === win) {
      // Closing the main workspace closes all detached panel windows so macOS quit never hangs.
      detachedPanels?.closeAllForQuit();
      try {
        win.webContents.session.webRequest.onBeforeSendHeaders(null);
      } catch {
        // ignore session teardown errors
      }
      flushMainWindowState = null;
      mainWindow = null;
    }
  });

  // Inject X-Edzet-Core-Cap ONLY on same-origin HTTP/WS requests originating from
  // mainWindow or an authorized detached Edzet panel window so the capability never
  // touches renderer JS, URLs, browser tab WebContentsViews, audience windows, or external origins.
  const injectCoreCap = createCoreCapabilityHeaderInjector(
    () => (win.isDestroyed() ? null : win),
    () => allowedOrigin,
    () => mainCoreCapability,
    () => (detachedPanels ? detachedPanels.getAllWindows() : []),
  );
  win.webContents.session.webRequest.onBeforeSendHeaders(
    { urls: buildCoreWebRequestUrls(allowedOrigin) },
    (details, callback) => {
      injectCoreCap(details, callback);
    },
  );

  void win.loadURL(handshake.url);
  return win;
}

function createDetachedPanelWindow(spec: {
  panelId: string;
  title: string;
  url: string;
  bounds: { x?: number; y?: number; width: number; height: number };
}): BrowserWindow {
  const allowedOrigin = mainAllowedOrigin;
  const iconPath = resolveWindowIconPath();
  const initialIsDark = resolveInitialIsDark(currentThemeSource, nativeTheme.shouldUseDarkColors);
  const chromeOptions = buildWindowChromeOptions(
    process.platform,
    initialIsDark,
    iconPath,
    true,
  );
  const win = new BrowserWindow({
    ...(spec.bounds.x !== undefined && spec.bounds.y !== undefined
      ? { x: spec.bounds.x, y: spec.bounds.y }
      : {}),
    width: spec.bounds.width,
    height: spec.bounds.height,
    minWidth: MIN_DETACHED_WIDTH,
    minHeight: MIN_DETACHED_HEIGHT,
    title: spec.title,
    ...chromeOptions,
    show: !IS_HEADLESS_TEST,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });

  configureNonMacWindowChromeMenu(win);

  win.webContents.on('will-navigate', (event, targetUrl) => {
    const decision = evaluateMainWindowNavigation(targetUrl, allowedOrigin);
    if (decision.action === 'allow') {
      return;
    }
    event.preventDefault();
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
  });

  win.webContents.on('will-redirect', (event, targetUrl, _isInPlace, isMainFrame) => {
    if (!isMainFrame) {
      return;
    }
    const decision = evaluateMainWindowNavigation(targetUrl, allowedOrigin);
    if (decision.action === 'allow') {
      return;
    }
    event.preventDefault();
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
  });

  win.webContents.setWindowOpenHandler(({ url }) => {
    const decision = evaluateWindowOpen(
      url,
      allowedOrigin,
      IS_HEADLESS_TEST,
      process.platform === 'darwin' ? undefined : iconPath,
    );
    if (decision.action === 'allow') {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: decision.overrideBrowserWindowOptions,
      };
    }
    if (decision.externalUrl) {
      void shell.openExternal(decision.externalUrl);
    }
    return { action: 'deny' };
  });

  win.webContents.on('will-prevent-unload', (event) => {
    if (shouldBypassPreventUnload({ isQuitting, allowWindowClose })) {
      event.preventDefault();
    }
  });

  void win.loadURL(spec.url);
  return win;
}

// ---------------------------------------------------------------------------
// 5. Bootstrap & Electron lifecycle
// ---------------------------------------------------------------------------
async function bootstrap(coreBoot: {
  child: ChildProcess;
  handshake: CoreHandshake;
}): Promise<void> {
  if (!gotSingleInstanceLock || isQuitting) {
    teardownRuntime();
    return;
  }

  registerPreloadIpc(
    () => mainWindow,
    () => mainAllowedOrigin,
    () => {
      const authorized: MainWindowLike[] = detachedPanels ? [...detachedPanels.getAllWindows()] : [];
      const overlaySender = browserTabs?.getBubblesOverlaySender();
      if (overlaySender) {
        authorized.push(overlaySender);
      }
      return authorized;
    },
  );
  installApplicationMenu({
    isDev: !app.isPackaged || process.env.EDZET_DEV === '1',
    getMainWindow: () => mainWindow,
  });

  if (process.platform === 'win32') {
    nativeTheme.on('updated', () => {
      const isDark = resolveInitialIsDark(currentThemeSource, nativeTheme.shouldUseDarkColors);
      const bgColor = isDark ? WIN32_DARK_TITLEBAR_BG : WIN32_LIGHT_TITLEBAR_BG;
      applyWindowBackgroundColor(
        [mainWindow, ...(detachedPanels ? detachedPanels.getAllWindows() : [])],
        bgColor,
      );
    });
  }

  const { child, handshake } = coreBoot;
  coreProcess = child;
  mainCoreUrl = handshake.url;
  mainAllowedOrigin = new URL(handshake.url).origin;
  mainCoreCapability = handshake.coreCapability ?? '';

  detachedPanels = new DetachedPanelManager<BrowserWindow>({
    getBaseUrl: () => mainCoreUrl,
    getStatePath: () => resolveWindowStatePath(app.getPath('userData')),
    screen,
    isHeadlessTest: IS_HEADLESS_TEST,
    createWindow: (spec) => createDetachedPanelWindow(spec),
    onChanged: (payload) => {
      if (mainWindow && !mainWindow.isDestroyed()) {
        try {
          mainWindow.webContents.send('edzet:detached-panel-changed', payload);
        } catch {
          // ignore if window is tearing down
        }
      }
      for (const win of detachedPanels?.getAllWindows() ?? []) {
        if (!win.isDestroyed()) {
          try {
            win.webContents.send('edzet:detached-panel-changed', payload);
          } catch {
            // ignore
          }
        }
      }
    },
    onBrowserWindowChanged: (detachedBrowserWin) => {
      browserTabs?.reparentToWindow(detachedBrowserWin ?? mainWindow);
    },
  });

  const originPolicy = new OriginPolicy();
  originPolicy.blockOriginUrl(handshake.url);
  originPolicy.blockOriginUrl(handshake.shellWs);

  browserExtensions = new BrowserExtensionManager({
    userDataDir: app.getPath('userData'),
    chromiumVersion: process.versions.chrome,
    onAllowedRuntimeIdsChanged: (runtimeIds) => {
      originPolicy.setAllowedExtensionIds(runtimeIds);
    },
    onChanged: (items) => {
      browserTabs?.syncChromeWebStoreTabs();
      if (mainWindow && !mainWindow.isDestroyed()) {
        try {
          mainWindow.webContents.send('edzet:browser-extensions-changed', items);
        } catch {
          // ignore if window is tearing down
        }
      }
      for (const win of detachedPanels?.getAllWindows() ?? []) {
        if (!win.isDestroyed()) {
          try {
            win.webContents.send('edzet:browser-extensions-changed', items);
          } catch {
            // ignore
          }
        }
      }
    },
  });

  const bridge = new ShellBridge({
    url: handshake.shellWs,
    token: handshake.shellToken,
    onError: (err) => {
      console.error('[edzet] shellBridge error:', err.message);
    },
  });
  shellBridge = bridge;

  registerShellHandlers(bridge);

  browserTabs = new BrowserTabManager({
    bridge,
    getMainWindow: () => mainWindow,
    getAppUrl: () => mainCoreUrl,
    originPolicy,
    isHeadlessTest: IS_HEADLESS_TEST,
    nativeElectronUserAgent,
    extensionManager: browserExtensions,
    onExtensionPopupChanged: (state) => {
      if (mainWindow && !mainWindow.isDestroyed()) {
        try {
          mainWindow.webContents.send('edzet:browser-extension-popup-changed', state);
        } catch {
          // ignore if window is tearing down
        }
      }
      for (const win of detachedPanels?.getAllWindows() ?? []) {
        if (!win.isDestroyed()) {
          try {
            win.webContents.send('edzet:browser-extension-popup-changed', state);
          } catch {
            // ignore
          }
        }
      }
    },
    onBubblesOverlayAction: (action) => {
      const targetWin = browserTabs?.getActiveHostWindow() ?? mainWindow;
      if (targetWin && !targetWin.isDestroyed()) {
        try {
          targetWin.webContents.send('edzet:browser-bubbles-action', action);
        } catch {
          // ignore if window is tearing down
        }
      }
    },
  });
  browserTabs.registerHandlers();

  recorderPermissions = new RecorderPermissionsController({
    bridge,
    getMainWindow: () => mainWindow,
    isHeadlessTest: IS_HEADLESS_TEST,
  });
  recorderPermissions.registerHandlers();

  recorderTray = new RecorderTrayController({
    bridge,
    getMainWindow: () => mainWindow,
    isHeadlessTest: IS_HEADLESS_TEST,
  });
  recorderTray.registerHandlers();

  await bridge.connect();
  if (isQuitting) {
    teardownRuntime();
    return;
  }

  mainWindow = createMainWindow(handshake);
  browserTabs.attachMainWindow(mainWindow);

  flushPendingIncomingUrls();

  // Forward any edzet://, edzet-electron://, or http(s):// URL passed on initial argv.
  for (const route of extractIncomingUrlsFromArgv(process.argv)) {
    forwardOrQueueIncomingUrl(route);
  }
}

function startElectronApp(): void {
  // -------------------------------------------------------------------------
  // 1. App identity and userData setup (MUST run before app ready)
  // -------------------------------------------------------------------------
  app.setName(APP_DISPLAY_NAME);
  if (process.platform === 'win32') {
    app.setAppUserModelId(WINDOWS_APP_USER_MODEL_ID);
  }
  // Preserve the unmodified native Electron User-Agent BEFORE overwriting
  // app.userAgentFallback so https://accounts.google.com/* can receive the
  // honest Electron UA (serving Google's lite sign-in flow instead of rejecting
  // an embedded browser claiming a Chrome UA).
  nativeElectronUserAgent = app.userAgentFallback;
  app.userAgentFallback = buildCleanBrowserUserAgent(process.versions.chrome);

  const userDataDir = (process.env.EDZET_USER_DATA ?? process.env.EDZET_ELECTRON_USER_DATA ?? '').trim()
    || path.join(app.getPath('appData'), APP_DISPLAY_NAME);
  fs.mkdirSync(userDataDir, { recursive: true });
  app.setPath('userData', userDataDir);

  if (IS_HEADLESS_TEST && process.platform === 'darwin' && app.dock) {
    app.dock.hide();
  }

  // Never open a localhost --remote-debugging-port TCP listener; browser tabs
  // use Electron's in-process webContents.debugger API over ShellBridge instead.
  app.commandLine.appendSwitch('disable-blink-features', 'AutomationControlled');

  // Enforce single-instance lock scoped to Edzet.
  // Skip in headless test mode so isolated test runs never collide with or focus
  // a live user instance of Edzet.
  gotSingleInstanceLock = IS_HEADLESS_TEST ? true : app.requestSingleInstanceLock();
  if (!gotSingleInstanceLock) {
    app.exit(0);
    return;
  }

  // Capture macOS open-url events that arrive before app.whenReady().
  app.on('open-url', (event, url) => {
    event.preventDefault();
    handleIncomingRawUrl(url);
  });

  app.on('second-instance', (_event, argv) => {
    focusMainWindow();
    for (const route of extractIncomingUrlsFromArgv(argv)) {
      forwardOrQueueIncomingUrl(route);
    }
  });

  app.on('before-quit', (event) => {
    if (isQuitting) {
      finalizeQuit();
      return;
    }
    if (shellBridge?.isConnected()) {
      event.preventDefault();
      if (beforeQuitInFlight) {
        return;
      }
      beforeQuitInFlight = true;

      void shellBridge
        .call<{ allow?: boolean }>('app.beforeQuit', {}, 2_500)
        .then((res) => {
          if (res && res.allow === false) {
            // Let Go's app.quit RPC resume quit once unsaved notebooks/files finish saving.
            return;
          }
          finalizeQuit();
        })
        .catch(() => {
          // Never deadlock quit on error or timeout.
          finalizeQuit();
        })
        .finally(() => {
          beforeQuitInFlight = false;
        });
      return;
    }

    finalizeQuit();
  });

  app.on('window-all-closed', () => {
    if (shouldQuitOnWindowAllClosed(process.platform)) {
      finalizeQuit();
    }
  });

  app.on('activate', () => {
    focusMainWindow();
  });

  // Start edzet-core concurrently with Electron/Chromium initialization to
  // eliminate the sequential app.whenReady() -> spawnEdzetCore() cold-start waterfall.
  const coreBootPromise = spawnEdzetCore((child) => {
    coreProcess = child;
  });
  coreBootPromise.catch(() => undefined);

  Promise.all([app.whenReady(), coreBootPromise])
    .then(([, coreBoot]) => bootstrap(coreBoot))
    .catch((err) => {
      console.error('[edzet] Fatal startup error:', err);
      teardownRuntime();
      app.exit(1);
    });
}

if (typeof process.versions.electron === 'string') {
  startElectronApp();
}
