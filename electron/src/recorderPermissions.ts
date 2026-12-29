import type { BrowserWindow } from 'electron';
import { ShellBridge } from './shellBridge';
import {
  RecorderMediaStatus,
  RecorderOpenSettingsParams,
  RecorderPermissionResponse,
  RecorderRequestPermissionsParams,
  RecorderTargetWindowResponse,
} from './types';

const SCREEN_CAPTURE_SETTINGS_URL =
  'x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture';
const MICROPHONE_SETTINGS_URL =
  'x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone';

export interface RecorderPermissionsDeps {
  platform: NodeJS.Platform | string;
  pid: number;
  getMediaAccessStatus: (mediaType: 'screen' | 'microphone') => string;
  askForMediaAccess: (mediaType: 'microphone') => Promise<boolean>;
  probeDesktopCapturer: () => Promise<void>;
  openExternalUrl: (url: string) => Promise<void>;
  getWindowScaleFactor: (win: BrowserWindow) => number;
}

export interface RecorderPermissionsControllerOptions {
  bridge: ShellBridge;
  getMainWindow: () => BrowserWindow | null;
  isHeadlessTest?: boolean;
  deps?: Partial<RecorderPermissionsDeps>;
}

/**
 * Normalize Electron's systemPreferences.getMediaAccessStatus() values into the
 * Go recorder's canonical status strings.
 */
export function normalizeMediaAccessStatus(raw: unknown): RecorderMediaStatus {
  switch (String(raw ?? '').trim().toLowerCase()) {
    case 'granted':
      return 'granted';
    case 'denied':
    case 'restricted':
      return 'denied';
    case 'not-determined':
    case 'not_determined':
      return 'not_determined';
    default:
      return 'unknown';
  }
}

/**
 * Extract the native macOS CGWindowID from Electron's BrowserWindow.getMediaSourceId()
 * string, which has the format "window:<CGWindowID>:0".
 */
export function parseMediaSourceWindowId(mediaSourceId: unknown): number {
  const raw = String(mediaSourceId ?? '').trim();
  const match = /^window:(\d+):/i.exec(raw);
  if (!match) {
    return 0;
  }
  const parsed = Number.parseInt(match[1], 10);
  if (!Number.isSafeInteger(parsed) || parsed <= 0 || parsed > 0xffffffff) {
    return 0;
  }
  return parsed;
}

/**
 * Return a strictly allowlisted macOS System Settings privacy pane URL.
 */
export function resolveSystemSettingsUrl(pane?: unknown): string {
  const normalized = String(pane ?? '').trim().toLowerCase();
  if (normalized === 'microphone' || normalized === 'mic') {
    return MICROPHONE_SETTINGS_URL;
  }
  return SCREEN_CAPTURE_SETTINGS_URL;
}

function defaultElectronDeps(): RecorderPermissionsDeps {
  // Lazy require so unit tests can import this module under plain Node.js.
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const electron = require('electron') as typeof import('electron');
  return {
    platform: process.platform,
    pid: process.pid,
    getMediaAccessStatus: (mediaType) => {
      if (process.platform !== 'darwin') {
        return 'unknown';
      }
      return electron.systemPreferences.getMediaAccessStatus(mediaType);
    },
    askForMediaAccess: async (mediaType) => {
      if (process.platform !== 'darwin') {
        return false;
      }
      return electron.systemPreferences.askForMediaAccess(mediaType);
    },
    probeDesktopCapturer: async () => {
      await electron.desktopCapturer.getSources({
        types: ['screen'],
        thumbnailSize: { width: 1, height: 1 },
      });
    },
    openExternalUrl: async (url) => {
      await electron.shell.openExternal(url);
    },
    getWindowScaleFactor: (win) => {
      try {
        const bounds = win.getBounds();
        const display = electron.screen.getDisplayMatching(bounds);
        if (display && typeof display.scaleFactor === 'number' && display.scaleFactor > 0) {
          return display.scaleFactor;
        }
      } catch {
        // fall through to primary display
      }
      try {
        const primary = electron.screen.getPrimaryDisplay();
        if (primary && typeof primary.scaleFactor === 'number' && primary.scaleFactor > 0) {
          return primary.scaleFactor;
        }
      } catch {
        // fall through
      }
      return 2;
    },
  };
}

/**
 * Handles macOS Screen Recording & Microphone TCC permission checks/prompts and
 * target window lookup from the signed Electron parent app bundle so macOS TCC
 * attributes permissions cleanly to Edzet Electron instead of the child edzet-core binary.
 */
export class RecorderPermissionsController {
  private readonly bridge: ShellBridge;
  private readonly getMainWindow: () => BrowserWindow | null;
  private readonly isHeadlessTest: boolean;
  private readonly deps: RecorderPermissionsDeps;

  constructor(options: RecorderPermissionsControllerOptions) {
    this.bridge = options.bridge;
    this.getMainWindow = options.getMainWindow;
    this.isHeadlessTest = Boolean(options.isHeadlessTest);
    this.deps = {
      ...(options.deps && hasAllDeps(options.deps)
        ? (options.deps as RecorderPermissionsDeps)
        : { ...defaultElectronDeps(), ...options.deps }),
    };
  }

  registerHandlers(): void {
    this.bridge.handle('recorder.checkPermissions', () => this.checkPermissions());
    this.bridge.handle('recorder.requestPermissions', (params) =>
      this.requestPermissions(params as RecorderRequestPermissionsParams | undefined),
    );
    this.bridge.handle('recorder.openScreenSettings', (params) =>
      this.openScreenSettings(params as RecorderOpenSettingsParams | undefined),
    );
    this.bridge.handle('recorder.getTargetWindow', () => this.getTargetWindow());
  }

  checkPermissions(): RecorderPermissionResponse {
    if (this.deps.platform !== 'darwin') {
      return {
        screen: 'unknown',
        microphone: 'unknown',
        platform: this.deps.platform,
      };
    }

    const screen = normalizeMediaAccessStatus(this.deps.getMediaAccessStatus('screen'));
    const microphone = normalizeMediaAccessStatus(this.deps.getMediaAccessStatus('microphone'));
    return {
      screen,
      microphone,
      platform: this.deps.platform,
    };
  }

  async requestPermissions(
    rawParams?: RecorderRequestPermissionsParams,
  ): Promise<RecorderPermissionResponse> {
    const params =
      rawParams && typeof rawParams === 'object' ? rawParams : { screen: true };
    const wantScreen =
      params.screen === undefined && params.microphone === undefined
        ? true
        : Boolean(params.screen);
    const wantMic = Boolean(params.microphone);

    if (this.deps.platform !== 'darwin') {
      return {
        screen: 'unknown',
        microphone: 'unknown',
        platform: this.deps.platform,
      };
    }

    if (wantMic && !this.isHeadlessTest) {
      const currentMic = normalizeMediaAccessStatus(
        this.deps.getMediaAccessStatus('microphone'),
      );
      if (currentMic !== 'granted') {
        try {
          await this.deps.askForMediaAccess('microphone');
        } catch {
          // Return refreshed status below even if the user declines.
        }
      }
    }

    let needsRelaunch = false;
    if (wantScreen && !this.isHeadlessTest) {
      const beforeScreen = normalizeMediaAccessStatus(
        this.deps.getMediaAccessStatus('screen'),
      );
      if (beforeScreen !== 'granted') {
        try {
          // Calling desktopCapturer.getSources from the signed Electron parent app
          // cleanly triggers macOS's Screen & System Audio Recording TCC prompt
          // and registers Edzet Electron in System Settings.
          await this.deps.probeDesktopCapturer();
        } catch {
          // ScreenCaptureKit / desktopCapturer rejects when TCC is not yet granted.
        }
      }
    }

    const screen = normalizeMediaAccessStatus(this.deps.getMediaAccessStatus('screen'));
    const microphone = normalizeMediaAccessStatus(this.deps.getMediaAccessStatus('microphone'));

    if (wantScreen && screen !== 'granted') {
      needsRelaunch = true;
    }

    return {
      screen,
      microphone,
      platform: this.deps.platform,
      ...(needsRelaunch ? { needsRelaunch: true } : {}),
      ...(wantScreen && screen !== 'granted'
        ? {
            hint: 'Turn on Screen Recording for Edzet Electron in System Settings → Privacy & Security → Screen & System Audio Recording, then quit and relaunch Edzet Electron.',
          }
        : {}),
    };
  }

  async openScreenSettings(rawParams?: RecorderOpenSettingsParams): Promise<{ ok: boolean }> {
    if (this.deps.platform !== 'darwin') {
      return { ok: false };
    }
    const url = resolveSystemSettingsUrl(rawParams?.pane);
    if (this.isHeadlessTest) {
      return { ok: true };
    }
    await this.deps.openExternalUrl(url);
    return { ok: true };
  }

  getTargetWindow(): RecorderTargetWindowResponse {
    const win = this.getMainWindow();
    if (!win || win.isDestroyed()) {
      return {
        windowId: 0,
        pid: this.deps.pid,
        scaleFactor: 0,
      };
    }
    let windowId = 0;
    try {
      if (typeof win.getMediaSourceId === 'function') {
        windowId = parseMediaSourceWindowId(win.getMediaSourceId());
      }
    } catch {
      windowId = 0;
    }
    const scaleFactor = this.deps.getWindowScaleFactor(win);
    return {
      windowId,
      pid: this.deps.pid,
      scaleFactor,
    };
  }
}

function hasAllDeps(deps: Partial<RecorderPermissionsDeps>): boolean {
  return (
    deps.platform !== undefined &&
    deps.pid !== undefined &&
    typeof deps.getMediaAccessStatus === 'function' &&
    typeof deps.askForMediaAccess === 'function' &&
    typeof deps.probeDesktopCapturer === 'function' &&
    typeof deps.openExternalUrl === 'function' &&
    typeof deps.getWindowScaleFactor === 'function'
  );
}
