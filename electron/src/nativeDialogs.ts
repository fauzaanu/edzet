import type {
  BrowserWindow,
  OpenDialogOptions,
  OpenDialogReturnValue,
  SaveDialogOptions,
  SaveDialogReturnValue,
} from 'electron';

export interface DialogWindowLike {
  isDestroyed(): boolean;
  isVisible?: () => boolean;
  isMinimized?: () => boolean;
  focus?: () => void;
}

export interface NativeDialogApi<TWindow extends DialogWindowLike = BrowserWindow> {
  showOpenDialog(options: OpenDialogOptions): Promise<OpenDialogReturnValue>;
  showOpenDialog(window: TWindow, options: OpenDialogOptions): Promise<OpenDialogReturnValue>;
  showSaveDialog(options: SaveDialogOptions): Promise<SaveDialogReturnValue>;
  showSaveDialog(window: TWindow, options: SaveDialogOptions): Promise<SaveDialogReturnValue>;
}

export interface NativeDialogControllerDeps<TWindow extends DialogWindowLike = BrowserWindow> {
  platform: NodeJS.Platform | string;
  isHeadlessTest?: boolean;
  dialog: NativeDialogApi<TWindow>;
  focusApp?: (options?: { steal: boolean }) => void;
  getFocusedWindow?: () => TWindow | null | undefined;
  getMainWindow?: () => TWindow | null | undefined;
}

export const NATIVE_DIALOG_BUSY_MESSAGE =
  'Another file dialog is already open. Close it and try again.';

export interface NativeOpenDialogResult extends OpenDialogReturnValue {
  busy?: boolean;
  error?: string;
}

export interface NativeSaveDialogResult extends SaveDialogReturnValue {
  busy?: boolean;
  error?: string;
}

export interface NativeDialogController<TWindow extends DialogWindowLike = BrowserWindow> {
  showNativeOpenDialog(
    opts: OpenDialogOptions,
    senderWindow?: TWindow | null,
  ): Promise<NativeOpenDialogResult>;
  showNativeSaveDialog(
    opts: SaveDialogOptions,
    senderWindow?: TWindow | null,
  ): Promise<NativeSaveDialogResult>;
  isDialogOpen(): boolean;
}

function aliveWindow<TWindow extends DialogWindowLike>(
  win: TWindow | null | undefined,
): TWindow | null {
  if (!win) {
    return null;
  }
  try {
    return win.isDestroyed() ? null : win;
  } catch {
    return null;
  }
}

function canRestoreFocus(win: DialogWindowLike): boolean {
  try {
    if (win.isDestroyed()) return false;
    if (typeof win.isVisible === 'function' && !win.isVisible()) return false;
    if (typeof win.isMinimized === 'function' && win.isMinimized()) return false;
    return typeof win.focus === 'function';
  } catch {
    return false;
  }
}

/**
 * Centralizes native Electron open/save dialogs with:
 * 1. Single-flight locking so overlapping requests never collide in AppKit.
 * 2. Standalone panels on macOS (no BrowserWindow sheet parent), avoiding
 *    AppKit beginSheetModalForWindow: presentation failures and deadlocks
 *    when child WebContentsViews, detached panels, or Space switches are active.
 * 3. Guaranteed finally-block lock release so UI callers can never stick busy.
 */
export function createNativeDialogController<TWindow extends DialogWindowLike = BrowserWindow>(
  deps: NativeDialogControllerDeps<TWindow>,
): NativeDialogController<TWindow> {
  const isDarwin = deps.platform === 'darwin';
  const isHeadless = Boolean(deps.isHeadlessTest);
  let activeDialogCount = 0;

  function focusDarwinApp(): void {
    if (!isDarwin || isHeadless || typeof deps.focusApp !== 'function') {
      return;
    }
    try {
      deps.focusApp({ steal: true });
    } catch {
      // Ignore AppKit focus quirks; still proceed with the panel.
    }
  }

  function resolveNonDarwinParent(senderWindow?: TWindow | null): TWindow | null {
    return (
      aliveWindow(senderWindow) ??
      aliveWindow(deps.getFocusedWindow?.()) ??
      aliveWindow(deps.getMainWindow?.())
    );
  }

  function restoreFocusIfNeeded(
    hadFocusedWindow: boolean,
    senderWindow?: TWindow | null,
  ): void {
    if (!isDarwin || isHeadless || !hadFocusedWindow) {
      return;
    }
    if (aliveWindow(deps.getFocusedWindow?.())) {
      return;
    }
    const target = aliveWindow(senderWindow) ?? aliveWindow(deps.getMainWindow?.());
    if (!target || !canRestoreFocus(target)) {
      return;
    }
    try {
      target.focus?.();
    } catch {
      // Ignore post-dismissal focus errors.
    }
  }

  async function showNativeOpenDialog(
    opts: OpenDialogOptions,
    senderWindow?: TWindow | null,
  ): Promise<NativeOpenDialogResult> {
    if (activeDialogCount > 0) {
      focusDarwinApp();
      return {
        canceled: false,
        busy: true,
        error: NATIVE_DIALOG_BUSY_MESSAGE,
        filePaths: [],
      };
    }

    activeDialogCount += 1;
    try {
      const hadFocusedWindow = Boolean(aliveWindow(deps.getFocusedWindow?.()));
      if (isDarwin) {
        focusDarwinApp();
        const result = await deps.dialog.showOpenDialog(opts);
        restoreFocusIfNeeded(hadFocusedWindow, senderWindow);
        return result;
      }
      const parent = resolveNonDarwinParent(senderWindow);
      return parent
        ? await deps.dialog.showOpenDialog(parent, opts)
        : await deps.dialog.showOpenDialog(opts);
    } finally {
      activeDialogCount = Math.max(0, activeDialogCount - 1);
    }
  }

  async function showNativeSaveDialog(
    opts: SaveDialogOptions,
    senderWindow?: TWindow | null,
  ): Promise<NativeSaveDialogResult> {
    if (activeDialogCount > 0) {
      focusDarwinApp();
      return {
        canceled: false,
        busy: true,
        error: NATIVE_DIALOG_BUSY_MESSAGE,
        filePath: '',
      };
    }

    activeDialogCount += 1;
    try {
      const hadFocusedWindow = Boolean(aliveWindow(deps.getFocusedWindow?.()));
      if (isDarwin) {
        focusDarwinApp();
        const result = await deps.dialog.showSaveDialog(opts);
        restoreFocusIfNeeded(hadFocusedWindow, senderWindow);
        return result;
      }
      const parent = resolveNonDarwinParent(senderWindow);
      return parent
        ? await deps.dialog.showSaveDialog(parent, opts)
        : await deps.dialog.showSaveDialog(opts);
    } finally {
      activeDialogCount = Math.max(0, activeDialogCount - 1);
    }
  }

  return {
    showNativeOpenDialog,
    showNativeSaveDialog,
    isDialogOpen: () => activeDialogCount > 0,
  };
}
