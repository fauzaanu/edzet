import { app, BrowserWindow, Menu, MenuItemConstructorOptions } from 'electron';

export interface ApplicationMenuApi {
  buildFromTemplate: (template: MenuItemConstructorOptions[]) => Menu;
  setApplicationMenu: (menu: Menu | null) => void;
}

export interface MenuOptions {
  isDev?: boolean;
  getMainWindow: () => BrowserWindow | null;
  platform?: NodeJS.Platform | string;
  allowReloads?: boolean;
  appName?: string;
  menuApi?: ApplicationMenuApi;
}

export interface ShortcutInputLike {
  type: string;
  key: string;
  code?: string;
  control?: boolean;
  shift?: boolean;
  alt?: boolean;
  meta?: boolean;
  isAutoRepeat?: boolean;
}

export interface ShortcutEventLike {
  preventDefault: () => void;
}

export interface ShortcutWebContentsLike {
  toggleDevTools: () => void;
  getZoomLevel: () => number;
  setZoomLevel: (level: number) => void;
  reload: () => void;
  reloadIgnoringCache: () => void;
  on?: (
    event: 'before-input-event',
    listener: (event: ShortcutEventLike, input: ShortcutInputLike) => void,
  ) => unknown;
}

export interface ShortcutWindowLike {
  isDestroyed: () => boolean;
  isFullScreen: () => boolean;
  setFullScreen: (flag: boolean) => void;
  removeMenu?: () => void;
  setMenuBarVisibility?: (visible: boolean) => void;
  webContents: ShortcutWebContentsLike;
}

export const NON_MAC_ZOOM_STEP = 0.5;
export const NON_MAC_MIN_ZOOM_LEVEL = -5;
export const NON_MAC_MAX_ZOOM_LEVEL = 5;

/**
 * Installs the native macOS application menu (App, Edit, View, Window).
 * On Windows and Linux, explicitly clears the application menu (null) so
 * pressing Alt can never pop a native "Edit | View | Window" menu bar inside
 * frameless windows; standard app shortcuts are handled via
 * configureNonMacWindowChromeMenu().
 */
export function installApplicationMenu(options: MenuOptions): void {
  const platform = options.platform ?? process.platform;
  const menuApi = options.menuApi ?? Menu;

  if (platform !== 'darwin') {
    menuApi.setApplicationMenu(null);
    return;
  }

  // Match coreGate.AllowReloads() in cmd/edzet/desktop.go: gate page reloads
  // strictly on EDZET_DEV=1 (not !app.isPackaged) so Cmd+R never hits
  // 403 core capability was already redeemed.
  const allowReloads = options.allowReloads ?? process.env.EDZET_DEV === '1';
  const viewSubmenu: MenuItemConstructorOptions[] = [];
  if (allowReloads) {
    viewSubmenu.push(
      { role: 'reload' },
      { role: 'forceReload' },
      { type: 'separator' },
    );
  }
  viewSubmenu.push(
    {
      label: 'Toggle Developer Tools',
      accelerator: 'Alt+Command+I',
      click: () => {
        const win = BrowserWindow.getFocusedWindow() ?? options.getMainWindow();
        if (win && !win.isDestroyed()) {
          win.webContents.toggleDevTools();
        }
      },
    },
    { type: 'separator' },
    { role: 'resetZoom' },
    { role: 'zoomIn' },
    { role: 'zoomOut' },
    { type: 'separator' },
    { role: 'togglefullscreen' },
  );

  const template: MenuItemConstructorOptions[] = [
    {
      label: options.appName ?? app.name,
      submenu: [
        { role: 'about' as const },
        { type: 'separator' as const },
        { role: 'services' as const },
        { type: 'separator' as const },
        { role: 'hide' as const },
        { role: 'hideOthers' as const },
        { role: 'unhide' as const },
        { type: 'separator' as const },
        { role: 'quit' as const },
      ],
    },
    {
      label: 'Edit',
      submenu: [
        { role: 'undo' },
        { role: 'redo' },
        { type: 'separator' },
        { role: 'cut' },
        { role: 'copy' },
        { role: 'paste' },
        { role: 'pasteAndMatchStyle' as const },
        { role: 'delete' as const },
        { role: 'selectAll' as const },
      ],
    },
    {
      label: 'View',
      submenu: viewSubmenu,
    },
    {
      label: 'Window',
      submenu: [
        { role: 'minimize' },
        { role: 'zoom' },
        { type: 'separator' },
        { role: 'front' },
        { type: 'separator' },
        { role: 'window' },
      ],
    },
  ];

  const menu = menuApi.buildFromTemplate(template);
  menuApi.setApplicationMenu(menu);
}

/**
 * Handles essential application shortcuts on Windows and Linux without a native
 * application menu (standard Edit shortcuts continue working natively in Chromium).
 */
export function handleNonMacWindowInput(
  win: ShortcutWindowLike,
  event: ShortcutEventLike,
  input: ShortcutInputLike,
  options?: { allowReloads?: boolean },
): boolean {
  if (!win || win.isDestroyed() || input.type !== 'keyDown') {
    return false;
  }
  if (input.alt || input.meta) {
    return false;
  }

  const key = typeof input.key === 'string' ? input.key : '';
  const keyLower = key.toLowerCase();
  const code = typeof input.code === 'string' ? input.code : '';
  const ctrl = Boolean(input.control);
  const shift = Boolean(input.shift);
  const repeat = Boolean(input.isAutoRepeat);

  // F11 -> toggle fullscreen
  if (!ctrl && !shift && (key === 'F11' || code === 'F11')) {
    event.preventDefault();
    if (!repeat) {
      win.setFullScreen(!win.isFullScreen());
    }
    return true;
  }

  if (!ctrl) {
    return false;
  }

  // Ctrl+Shift+I -> toggle DevTools
  if (shift && (keyLower === 'i' || code === 'KeyI')) {
    event.preventDefault();
    if (!repeat) {
      win.webContents.toggleDevTools();
    }
    return true;
  }

  // Ctrl+= / Ctrl++ / Ctrl+NumpadAdd -> zoom in
  if (key === '=' || key === '+' || code === 'Equal' || code === 'NumpadAdd') {
    event.preventDefault();
    const next = Math.min(
      NON_MAC_MAX_ZOOM_LEVEL,
      win.webContents.getZoomLevel() + NON_MAC_ZOOM_STEP,
    );
    win.webContents.setZoomLevel(next);
    return true;
  }

  // Ctrl+- / Ctrl+NumpadSubtract -> zoom out
  if (!shift && (key === '-' || code === 'Minus' || code === 'NumpadSubtract')) {
    event.preventDefault();
    const next = Math.max(
      NON_MAC_MIN_ZOOM_LEVEL,
      win.webContents.getZoomLevel() - NON_MAC_ZOOM_STEP,
    );
    win.webContents.setZoomLevel(next);
    return true;
  }

  // Ctrl+0 / Ctrl+Numpad0 -> reset zoom
  if (!shift && (key === '0' || code === 'Digit0' || code === 'Numpad0')) {
    event.preventDefault();
    win.webContents.setZoomLevel(0);
    return true;
  }

  // Ctrl+R / Ctrl+Shift+R -> reload ONLY when EDZET_DEV === '1'
  const allowReloads = options?.allowReloads ?? process.env.EDZET_DEV === '1';
  if (allowReloads && (keyLower === 'r' || code === 'KeyR')) {
    event.preventDefault();
    if (!repeat) {
      if (shift) {
        win.webContents.reloadIgnoringCache();
      } else {
        win.webContents.reload();
      }
    }
    return true;
  }

  return false;
}

/**
 * Removes the native window menu on Windows/Linux (preventing Alt from showing
 * a native menu bar) and wires the before-input-event shortcut handler.
 */
export function configureNonMacWindowChromeMenu(
  win: ShortcutWindowLike,
  options?: { platform?: NodeJS.Platform | string; allowReloads?: boolean },
): boolean {
  const platform = options?.platform ?? process.platform;
  if (platform === 'darwin') {
    return false;
  }
  if (typeof win.removeMenu === 'function') {
    win.removeMenu();
  }
  if (typeof win.setMenuBarVisibility === 'function') {
    win.setMenuBarVisibility(false);
  }
  win.webContents.on?.('before-input-event', (event, input) => {
    handleNonMacWindowInput(win, event, input, {
      allowReloads: options?.allowReloads,
    });
  });
  return true;
}
