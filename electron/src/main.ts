import { ChildProcess, spawn } from 'child_process';
import fs from 'fs';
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
} from 'electron';
import { BrowserTabManager } from './browserTabs';
import {
  CdpPortConfig,
  clearStaleDevToolsPortFile,
  resolveRequestedCdpPort,
} from './cdp';
import { installApplicationMenu } from './menu';
import { ShellBridge } from './shellBridge';
import {
  CoreHandshake,
  FileFilterParam,
  OpenFileDialogParams,
  SaveFileDialogParams,
} from './types';
import { OriginPolicy, validateExternalUrl } from './urlPolicy';

const APP_DISPLAY_NAME = 'Edzet Electron';
const IS_HEADLESS_TEST = process.env.EDZET_HEADLESS_TEST === '1';

// ---------------------------------------------------------------------------
// 1. Side-by-side coexistence with main Edzet.app (MUST run before app ready)
// ---------------------------------------------------------------------------
app.setName(APP_DISPLAY_NAME);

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
const cdpPortConfig: CdpPortConfig = {
  requestedPort: requestedCdpPort,
  activePortFile,
};

app.commandLine.appendSwitch('remote-debugging-port', String(requestedCdpPort));
app.commandLine.appendSwitch('remote-debugging-address', '127.0.0.1');

// Enforce single-instance lock scoped to Edzet Electron (isolated from Edzet.app).
const gotSingleInstanceLock = app.requestSingleInstanceLock();
if (!gotSingleInstanceLock) {
  app.exit(0);
}

// ---------------------------------------------------------------------------
// Runtime state
// ---------------------------------------------------------------------------
let mainWindow: BrowserWindow | null = null;
let coreProcess: ChildProcess | null = null;
let shellBridge: ShellBridge | null = null;
let browserTabs: BrowserTabManager | null = null;
let isQuitting = false;
let allowWindowClose = false;
const pendingOpenUrls: string[] = [];

// Capture macOS open-url events that arrive before app.whenReady().
app.on('open-url', (event, url) => {
  event.preventDefault();
  forwardOrQueueOpenUrl(url);
});

app.on('second-instance', (_event, argv) => {
  if (mainWindow && !mainWindow.isDestroyed()) {
    if (mainWindow.isMinimized()) {
      mainWindow.restore();
    }
    if (!IS_HEADLESS_TEST) {
      mainWindow.show();
      mainWindow.focus();
    }
  }
  const deepLink = argv.find((arg) => arg.toLowerCase().startsWith('edzet://'));
  if (deepLink) {
    forwardOrQueueOpenUrl(deepLink);
  }
});

app.on('before-quit', () => {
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
  if (IS_HEADLESS_TEST) return;
  if (mainWindow && !mainWindow.isDestroyed()) {
    mainWindow.show();
    mainWindow.focus();
  }
});

function forwardOrQueueOpenUrl(url: string): void {
  const trimmed = String(url ?? '').trim();
  if (!trimmed) return;
  if (shellBridge && shellBridge.isConnected()) {
    shellBridge.notify('app.openUrl', { url: trimmed });
  } else {
    pendingOpenUrls.push(trimmed);
  }
}

function flushPendingOpenUrls(): void {
  if (!shellBridge || !shellBridge.isConnected()) return;
  while (pendingOpenUrls.length > 0) {
    const url = pendingOpenUrls.shift();
    if (url) {
      shellBridge.notify('app.openUrl', { url });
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

  const env: NodeJS.ProcessEnv = {
    ...process.env,
    EDZET_DATA_DIR: resolveEdzetDataDir(),
  };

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
        // Core exited unexpectedly; shut down shell cleanly.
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
function registerPreloadIpc(getMainWin: () => BrowserWindow | null): void {
  const assertMainWindowSender = (event: Electron.IpcMainInvokeEvent): void => {
    const win = getMainWin();
    if (!win || win.isDestroyed() || event.sender.id !== win.webContents.id) {
      throw new Error('IPC caller is not the Edzet main window');
    }
  };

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

  bridge.handle('window.show', () => {
    if (mainWindow && !mainWindow.isDestroyed() && !IS_HEADLESS_TEST) {
      if (mainWindow.isMinimized()) mainWindow.restore();
      mainWindow.show();
      mainWindow.focus();
    }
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
    app.quit();
    return { ok: true };
  });
}

function normalizeFileFilters(rawFilters: FileFilterParam[]): FileFilter[] {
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
  ]);

  const isEdzetOrigin = (rawUrl: string): boolean => {
    try {
      return new URL(rawUrl).origin === allowedOrigin;
    } catch {
      return false;
    }
  };

  win.webContents.session.setPermissionRequestHandler((webContents, permission, callback, details) => {
    const requestingUrl = details?.requestingUrl || webContents.getURL();
    if (!isEdzetOrigin(requestingUrl) || !allowedPermissions.has(permission)) {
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
    }
    callback(true);
  });

  win.webContents.session.setPermissionCheckHandler((_webContents, permission, requestingOrigin, details) => {
    if (!isEdzetOrigin(requestingOrigin) || !allowedPermissions.has(permission)) {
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

  // Prevent the main Edzet renderer from opening stray Electron windows.
  win.webContents.setWindowOpenHandler(({ url }) => {
    try {
      const safe = validateExternalUrl(url);
      void shell.openExternal(safe);
    } catch {
      // ignore invalid or disallowed external URLs
    }
    return { action: 'deny' };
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
// 5. Bootstrap
// ---------------------------------------------------------------------------
async function bootstrap(): Promise<void> {
  if (!gotSingleInstanceLock) {
    return;
  }

  registerPreloadIpc(() => mainWindow);
  installApplicationMenu({
    isDev: !app.isPackaged || process.env.EDZET_DEV === '1',
    getMainWindow: () => mainWindow,
  });

  const { child, handshake } = await spawnEdzetCore();
  coreProcess = child;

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

  await bridge.connect();
  flushPendingOpenUrls();

  mainWindow = createMainWindow(handshake);

  // Forward any edzet:// deep link passed on initial argv.
  const initialDeepLink = process.argv.find((arg) => arg.toLowerCase().startsWith('edzet://'));
  if (initialDeepLink) {
    forwardOrQueueOpenUrl(initialDeepLink);
  }
}

if (gotSingleInstanceLock) {
  app
    .whenReady()
    .then(() => bootstrap())
    .catch((err) => {
      console.error('[edzet-electron] Fatal startup error:', err);
      teardownRuntime();
      app.exit(1);
    });
}
