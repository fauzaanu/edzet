import { ChildProcess, spawn } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import readline from 'readline';
import {
  BrowserWindow,
  FileFilter,
  OpenDialogOptions,
  SaveDialogOptions,
  app,
  clipboard,
  dialog,
  ipcMain,
  shell,
  systemPreferences,
} from 'electron';
import { BrowserTabManager } from './browserTabs';
import {
  CdpPortConfig,
  clearStaleDevToolsPortFile,
  resolveActiveCdpPort,
  resolveRequestedCdpPort,
} from './cdp';
import { installApplicationMenu } from './menu';
import { RecorderPermissionsController } from './recorderPermissions';
import { RecorderTrayController } from './recorderTray';
import { ShellBridge } from './shellBridge';
import {
  CoreHandshake,
  DefaultBrowserStatusResponse,
  FileFilterParam,
  OpenFileDialogParams,
  PrintHtmlParams,
  PrintHtmlResult,
  SaveFileDialogParams,
  SetAsDefaultBrowserResponse,
  ShellCdpReadyParams,
} from './types';
import { OriginPolicy, validateExternalUrl } from './urlPolicy';
import { buildCleanBrowserUserAgent } from './userAgent';

const APP_DISPLAY_NAME = 'Edzet Electron';
const IS_HEADLESS_TEST = process.env.EDZET_HEADLESS_TEST === '1';

export const DEFAULT_KEYCHAIN_SERVICE = 'com.edzet.electron.plugins';
export const DEFAULT_OAUTH_SCHEME = 'edzet-electron';
export const MACOS_DEFAULT_BROWSER_SETTINGS_URL =
  'x-apple.systempreferences:com.apple.Desktop-Settings.extension';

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
): (event: MainWindowSenderEventLike) => void {
  return (event: MainWindowSenderEventLike): void => {
    const win = getMainWin();
    const senderFrameUrl = event.senderFrame?.url ?? '';
    if (
      !win ||
      win.isDestroyed() ||
      event.sender.id !== win.webContents.id ||
      !isEdzetOrigin(senderFrameUrl, getAllowedOrigin())
    ) {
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
): WindowOpenDecision {
  if (isEdzetOrigin(rawUrl, allowedOrigin)) {
    if (isAudienceWindowUrl(rawUrl, allowedOrigin)) {
      return {
        action: 'allow',
        overrideBrowserWindowOptions: {
          title: 'Edzet Audience',
          ...(isHeadlessTest ? { show: false } : {}),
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

// ---------------------------------------------------------------------------
// Electron Main Process Runtime
// ---------------------------------------------------------------------------

let mainWindow: BrowserWindow | null = null;
let mainAllowedOrigin = '';
let coreProcess: ChildProcess | null = null;
let shellBridge: ShellBridge | null = null;
let browserTabs: BrowserTabManager | null = null;
let recorderPermissions: RecorderPermissionsController | null = null;
let recorderTray: RecorderTrayController | null = null;
let cdpPortConfig: CdpPortConfig = { requestedPort: 0, activePortFile: '' };
let gotSingleInstanceLock = false;
let isQuitting = false;
let beforeQuitInFlight = false;
let allowWindowClose = false;
const pendingIncomingUrls: IncomingUrlRoute[] = [];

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

function spawnEdzetCore(): Promise<{ child: ChildProcess; handshake: CoreHandshake }> {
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
    stdio: ['ignore', 'pipe', 'inherit'],
    env,
  });

  return new Promise((resolve, reject) => {
    let settled = false;
    const timeout = setTimeout(() => {
      if (!settled) {
        settled = true;
        try {
          child.kill('SIGTERM');
        } catch {
          // ignore
        }
        reject(new Error('Timed out waiting for edzet-core handshake on stdout'));
      }
    }, 20_000);

    const rl = readline.createInterface({ input: child.stdout! });

    rl.once('line', (line) => {
      if (settled) return;
      rl.close();
      clearTimeout(timeout);
      try {
        const parsed = JSON.parse(line.trim()) as Partial<CoreHandshake>;
        if (!parsed.url || !parsed.shellWs || !parsed.shellToken) {
          throw new Error('edzet-core handshake missing url, shellWs, or shellToken');
        }
        settled = true;
        resolve({
          child,
          handshake: {
            url: parsed.url,
            shellWs: parsed.shellWs,
            shellToken: parsed.shellToken,
          },
        });
      } catch (err) {
        settled = true;
        try {
          child.kill('SIGTERM');
        } catch {
          // ignore
        }
        reject(
          new Error(
            `Failed to parse edzet-core handshake: ${err instanceof Error ? err.message : String(err)}`,
          ),
        );
      }
    });

    child.once('error', (err) => {
      if (!settled) {
        settled = true;
        clearTimeout(timeout);
        rl.close();
        reject(err);
      }
    });

    child.once('exit', (code, signal) => {
      if (!settled) {
        settled = true;
        clearTimeout(timeout);
        rl.close();
        reject(
          new Error(`edzet-core exited before handshake (code=${code}, signal=${signal})`),
        );
      } else if (!isQuitting) {
        // Core exited unexpectedly; log and shut down shell cleanly.
        console.error(
          `[edzet-electron] edzet-core exited unexpectedly (code=${code}, signal=${signal})`,
        );
        isQuitting = true;
        allowWindowClose = true;
        app.quit();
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
): void {
  const assertMainWindowSender = createMainWindowSenderGuard(getMainWin, getAllowedOrigin);

  ipcMain.handle('edzet:clipboard-write', (event, text: unknown) => {
    assertMainWindowSender(event);
    clipboard.writeText(String(text ?? ''));
  });

  ipcMain.handle('edzet:clipboard-read', (event) => {
    assertMainWindowSender(event);
    return clipboard.readText();
  });

  ipcMain.handle('edzet:open-external', async (event, rawUrl: unknown) => {
    assertMainWindowSender(event);
    const safeUrl = validateExternalUrl(String(rawUrl ?? ''));
    await shell.openExternal(safeUrl);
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

    const result =
      mainWindow && !mainWindow.isDestroyed()
        ? await dialog.showOpenDialog(mainWindow, opts)
        : await dialog.showOpenDialog(opts);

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

    const result =
      mainWindow && !mainWindow.isDestroyed()
        ? await dialog.showSaveDialog(mainWindow, opts)
        : await dialog.showSaveDialog(opts);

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

  bridge.handle('app.quit', () => {
    isQuitting = true;
    allowWindowClose = true;
    setImmediate(() => {
      app.quit();
    });
    return { ok: true };
  });
}

// ---------------------------------------------------------------------------
// 4. Main window creation & origin-scoped permissions
// ---------------------------------------------------------------------------
function createMainWindow(handshake: CoreHandshake): BrowserWindow {
  const allowedOrigin = new URL(handshake.url).origin;

  const win = new BrowserWindow({
    width: 1080,
    height: 760,
    minWidth: 640,
    minHeight: 480,
    title: APP_DISPLAY_NAME,
    show: !IS_HEADLESS_TEST,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });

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
    const decision = evaluateWindowOpen(url, allowedOrigin, IS_HEADLESS_TEST);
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

  // Lock down any child audience window so it cannot navigate off-origin or spawn popups.
  win.webContents.on('did-create-window', (childWin) => {
    childWin.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    childWin.webContents.on('will-navigate', (event, targetUrl) => {
      if (!isEdzetOrigin(targetUrl, allowedOrigin)) {
        event.preventDefault();
      }
    });
  });

  // Coordinate close with edzet-core via window.closing with a short timeout fallback.
  let closeInFlight = false;
  win.on('close', (event) => {
    if (allowWindowClose || isQuitting || !shellBridge || !shellBridge.isConnected()) {
      return;
    }
    event.preventDefault();
    if (closeInFlight) {
      return;
    }
    closeInFlight = true;

    void shellBridge
      .call<{ preventClose?: boolean; cancel?: boolean; allow?: boolean }>('window.closing', {}, 2_500)
      .then((res) => {
        const shouldPrevent = Boolean(
          res && (res.preventClose === true || res.cancel === true || res.allow === false),
        );
        if (!shouldPrevent) {
          allowWindowClose = true;
          if (!win.isDestroyed()) {
            win.close();
          }
        }
      })
      .catch(() => {
        // Never deadlock window close if edzet-core doesn't respond in time.
        allowWindowClose = true;
        if (!win.isDestroyed()) {
          win.close();
        }
      })
      .finally(() => {
        closeInFlight = false;
      });
  });

  win.on('closed', () => {
    if (mainWindow === win) {
      mainWindow = null;
    }
  });

  void win.loadURL(handshake.url);
  return win;
}

function teardownRuntime(): void {
  if (recorderTray) {
    try {
      recorderTray.dispose();
    } catch {
      // ignore
    }
    recorderTray = null;
  }
  recorderPermissions = null;

  if (browserTabs) {
    try {
      browserTabs.shutdownAll();
    } catch {
      // ignore
    }
    browserTabs = null;
  }

  if (shellBridge) {
    try {
      shellBridge.close();
    } catch {
      // ignore
    }
    shellBridge = null;
  }

  if (coreProcess && !coreProcess.killed) {
    const proc = coreProcess;
    coreProcess = null;
    try {
      proc.kill('SIGTERM');
    } catch {
      // ignore
    }
    const forceKillTimer = setTimeout(() => {
      if (proc.exitCode === null && proc.signalCode === null) {
        try {
          proc.kill('SIGKILL');
        } catch {
          // ignore
        }
      }
    }, 3_000);
    forceKillTimer.unref();
  }
}

// ---------------------------------------------------------------------------
// 5. Bootstrap & Electron lifecycle
// ---------------------------------------------------------------------------
async function bootstrap(): Promise<void> {
  if (!gotSingleInstanceLock) {
    return;
  }

  registerPreloadIpc(
    () => mainWindow,
    () => mainAllowedOrigin,
  );
  installApplicationMenu({
    isDev: !app.isPackaged || process.env.EDZET_DEV === '1',
    getMainWindow: () => mainWindow,
  });

  const { child, handshake } = await spawnEdzetCore();
  coreProcess = child;
  mainAllowedOrigin = new URL(handshake.url).origin;

  const originPolicy = new OriginPolicy();
  originPolicy.blockOriginUrl(handshake.url);
  originPolicy.blockOriginUrl(handshake.shellWs);

  const bridge = new ShellBridge({
    url: handshake.shellWs,
    token: handshake.shellToken,
    onError: (err) => {
      console.error('[edzet-electron] shellBridge error:', err.message);
    },
  });
  shellBridge = bridge;

  registerShellHandlers(bridge);

  browserTabs = new BrowserTabManager({
    bridge,
    getMainWindow: () => mainWindow,
    cdpPortConfig,
    originPolicy,
    isHeadlessTest: IS_HEADLESS_TEST,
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

  // Report the active Chromium CDP port to edzet-core BEFORE loading the UI so
  // Go's NetProxy and browser URL policy immediately block loopback CDP access.
  try {
    const cdpPort = await resolveActiveCdpPort(cdpPortConfig);
    if (cdpPort > 0) {
      const cdpBaseUrl = `http://127.0.0.1:${cdpPort}`;
      originPolicy.blockOriginUrl(cdpBaseUrl);
      const payload: ShellCdpReadyParams = { port: cdpPort, cdpBaseUrl };
      bridge.notify('shell.cdpReady', payload);
    }
  } catch (err) {
    console.error(
      '[edzet-electron] Failed to resolve active CDP port before window load:',
      err instanceof Error ? err.message : String(err),
    );
  }

  mainWindow = createMainWindow(handshake);

  flushPendingIncomingUrls();

  // Forward any edzet://, edzet-electron://, or http(s):// URL passed on initial argv.
  for (const route of extractIncomingUrlsFromArgv(process.argv)) {
    forwardOrQueueIncomingUrl(route);
  }
}

function startElectronApp(): void {
  // -------------------------------------------------------------------------
  // 1. Side-by-side coexistence with main Edzet.app (MUST run before app ready)
  // -------------------------------------------------------------------------
  app.setName(APP_DISPLAY_NAME);
  app.userAgentFallback = buildCleanBrowserUserAgent(process.versions.chrome);

  const userDataDir = (process.env.EDZET_ELECTRON_USER_DATA ?? '').trim()
    || path.join(app.getPath('appData'), APP_DISPLAY_NAME);
  fs.mkdirSync(userDataDir, { recursive: true });
  app.setPath('userData', userDataDir);

  if (IS_HEADLESS_TEST && process.platform === 'darwin' && app.dock) {
    app.dock.hide();
  }

  // Configure Chromium remote debugging on 127.0.0.1 synchronously before ready.
  const requestedCdpPort = resolveRequestedCdpPort(process.env);
  const activePortFile = clearStaleDevToolsPortFile(userDataDir);
  cdpPortConfig = {
    requestedPort: requestedCdpPort,
    activePortFile,
  };

  app.commandLine.appendSwitch('remote-debugging-port', String(requestedCdpPort));
  app.commandLine.appendSwitch('remote-debugging-address', '127.0.0.1');
  app.commandLine.appendSwitch('disable-blink-features', 'AutomationControlled');

  // Enforce single-instance lock scoped to Edzet Electron (isolated from Edzet.app).
  // Skip in headless test mode so isolated test runs never collide with or focus
  // a live user instance of Edzet Electron.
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
    if (!isQuitting && shellBridge?.isConnected()) {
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
          isQuitting = true;
          allowWindowClose = true;
          teardownRuntime();
          app.quit();
        })
        .catch(() => {
          // Never deadlock quit on error or timeout.
          isQuitting = true;
          allowWindowClose = true;
          teardownRuntime();
          app.quit();
        })
        .finally(() => {
          beforeQuitInFlight = false;
        });
      return;
    }

    isQuitting = true;
    allowWindowClose = true;
    teardownRuntime();
  });

  app.on('window-all-closed', () => {
    if (process.platform !== 'darwin' || isQuitting || IS_HEADLESS_TEST) {
      app.quit();
    }
  });

  app.on('activate', () => {
    focusMainWindow();
  });

  app
    .whenReady()
    .then(() => bootstrap())
    .catch((err) => {
      console.error('[edzet-electron] Fatal startup error:', err);
      teardownRuntime();
      app.exit(1);
    });
}

if (typeof process.versions.electron === 'string') {
  startElectronApp();
}
