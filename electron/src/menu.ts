import { app, BrowserWindow, Menu, MenuItemConstructorOptions } from 'electron';

export interface MenuOptions {
  isDev?: boolean;
  getMainWindow: () => BrowserWindow | null;
}

/**
 * Installs the native application menu (macOS App, Edit, View, Window menus
 * plus standard cross-platform equivalents).
 */
export function installApplicationMenu(options: MenuOptions): void {
  const isMac = process.platform === 'darwin';

  // Match coreGate.AllowReloads() in cmd/edzet/desktop.go: gate page reloads
  // strictly on EDZET_DEV=1 (not !app.isPackaged) so Cmd+R never hits
  // 403 core capability was already redeemed.
  const allowReloads = process.env.EDZET_DEV === '1';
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
      accelerator: isMac ? 'Alt+Command+I' : 'Ctrl+Shift+I',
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
    ...(isMac
      ? [
          {
            label: app.name,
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
        ]
      : []),
    {
      label: 'Edit',
      submenu: [
        { role: 'undo' },
        { role: 'redo' },
        { type: 'separator' },
        { role: 'cut' },
        { role: 'copy' },
        { role: 'paste' },
        ...(isMac
          ? [
              { role: 'pasteAndMatchStyle' as const },
              { role: 'delete' as const },
              { role: 'selectAll' as const },
            ]
          : [
              { role: 'delete' as const },
              { type: 'separator' as const },
              { role: 'selectAll' as const },
            ]),
      ],
    },
    {
      label: 'View',
      submenu: viewSubmenu,
    },
    {
      label: 'Window',
      submenu: isMac
        ? [
            { role: 'minimize' },
            { role: 'zoom' },
            { type: 'separator' },
            { role: 'front' },
            { type: 'separator' },
            { role: 'window' },
          ]
        : [{ role: 'minimize' }, { role: 'close' }],
    },
  ];

  const menu = Menu.buildFromTemplate(template);
  Menu.setApplicationMenu(menu);
}
