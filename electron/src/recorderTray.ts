import type { BrowserWindow, Menu, MenuItemConstructorOptions, NativeImage, Tray } from 'electron';
import { ShellBridge } from './shellBridge';
import { RecorderTrayAction, RecorderTrayUpdateParams } from './types';

export interface RecorderTrayInstance {
  setTitle(title: string): void;
  setToolTip(toolTip: string): void;
  setContextMenu(menu: Menu | null): void;
  destroy(): void;
  isDestroyed(): boolean;
}

export interface RecorderTrayDeps {
  createTray: (icon: NativeImage) => RecorderTrayInstance;
  createTemplateIcon: () => NativeImage;
  buildMenu: (template: MenuItemConstructorOptions[]) => Menu;
  now: () => number;
}

export interface RecorderTrayControllerOptions {
  bridge: ShellBridge;
  getMainWindow: () => BrowserWindow | null;
  isHeadlessTest?: boolean;
  deps?: Partial<RecorderTrayDeps>;
}

/**
 * Format elapsed milliseconds as MM:SS (or H:MM:SS for recordings >= 1 hour).
 */
export function formatRecorderElapsed(elapsedMs: number): string {
  const clamped = Number.isFinite(elapsedMs) && elapsedMs > 0 ? Math.floor(elapsedMs / 1000) : 0;
  const hours = Math.floor(clamped / 3600);
  const minutes = Math.floor((clamped % 3600) / 60);
  const seconds = clamped % 60;
  const mm = String(minutes).padStart(2, '0');
  const ss = String(seconds).padStart(2, '0');
  if (hours > 0) {
    return `${hours}:${mm}:${ss}`;
  }
  return `${mm}:${ss}`;
}

/**
 * Build the macOS menu-bar title string for an active recording or paused state.
 */
export function buildRecorderTrayTitle(status: 'recording' | 'paused', elapsedMs: number): string {
  const prefix = status === 'paused' ? '❚❚' : '●';
  return `${prefix} ${formatRecorderElapsed(elapsedMs)}`;
}

/**
 * Generate a crisp 16×16@2x (32×32) macOS template image (outer ring + record dot)
 * from raw BGRA/RGBA bitmap bytes so no external asset file is required and macOS
 * tints it natively for light & dark menu bars.
 */
function buildDefaultTemplateIcon(nativeImageApi: typeof import('electron').nativeImage): NativeImage {
  const size = 32; // 16pt @2x Retina
  const buf = Buffer.alloc(size * size * 4, 0);
  const cx = (size - 1) / 2;
  const cy = (size - 1) / 2;
  const outerR = 12.5;
  const innerRingR = 9.5;
  const dotR = 5.2;

  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const dx = x - cx;
      const dy = y - cy;
      const dist = Math.hypot(dx, dy);

      let alpha = 0;
      if (dist <= dotR + 0.5) {
        alpha = dist <= dotR - 0.5 ? 255 : Math.round(255 * (dotR + 0.5 - dist));
      } else if (dist >= innerRingR - 0.5 && dist <= outerR + 0.5) {
        const innerFade = dist < innerRingR + 0.5 ? dist - (innerRingR - 0.5) : 1;
        const outerFade = dist > outerR - 0.5 ? outerR + 0.5 - dist : 1;
        alpha = Math.round(255 * Math.max(0, Math.min(1, innerFade, outerFade)));
      }

      if (alpha > 0) {
        const idx = (y * size + x) * 4;
        // Black pixels with alpha for macOS template image tinting.
        buf[idx + 0] = 0;
        buf[idx + 1] = 0;
        buf[idx + 2] = 0;
        buf[idx + 3] = alpha;
      }
    }
  }

  const image = nativeImageApi.createFromBitmap(buf, {
    width: size,
    height: size,
    scaleFactor: 2.0,
  });
  image.setTemplateImage(true);
  return image;
}

function defaultElectronTrayDeps(): RecorderTrayDeps {
  // Lazy require so unit tests can import this module under plain Node.js.
  // eslint-disable-next-line @typescript-eslint/no-require-imports
  const electron = require('electron') as typeof import('electron');
  return {
    createTray: (icon: NativeImage): Tray => new electron.Tray(icon),
    createTemplateIcon: () => buildDefaultTemplateIcon(electron.nativeImage),
    buildMenu: (template) => electron.Menu.buildFromTemplate(template),
    now: () => Date.now(),
  };
}

/**
 * Native Electron menu-bar Tray controller for Edzet's Screen Recorder.
 *
 * The Tray exists ONLY while status is 'recording' or 'paused', and is cleanly
 * destroyed on 'idle', 'processing', 'finalizing', or app shutdown.
 */
export class RecorderTrayController {
  private readonly bridge: ShellBridge;
  private readonly getMainWindow: () => BrowserWindow | null;
  private readonly isHeadlessTest: boolean;
  private readonly deps: RecorderTrayDeps;

  private tray: RecorderTrayInstance | null = null;
  private tickTimer: NodeJS.Timeout | null = null;
  private currentStatus: 'idle' | 'recording' | 'paused' = 'idle';
  private stopping = false;
  private baseElapsedMs = 0;
  private syncedAtMs = 0;
  private markerCount = 0;
  private unsubscribeNotification: (() => void) | null = null;

  constructor(options: RecorderTrayControllerOptions) {
    this.bridge = options.bridge;
    this.getMainWindow = options.getMainWindow;
    this.isHeadlessTest = Boolean(options.isHeadlessTest);
    this.deps = {
      ...(options.deps && hasAllTrayDeps(options.deps)
        ? (options.deps as RecorderTrayDeps)
        : { ...defaultElectronTrayDeps(), ...options.deps }),
    };
  }

  registerHandlers(): void {
    this.unsubscribeNotification = this.bridge.onNotification('recorder.trayUpdate', (params) => {
      this.update(params as RecorderTrayUpdateParams | undefined);
    });
    // Also accept RPC calls in case Go invokes Call("recorder.trayUpdate", ...).
    this.bridge.handle('recorder.trayUpdate', (params) => {
      this.update(params as RecorderTrayUpdateParams | undefined);
      return { ok: true };
    });
  }

  update(rawParams?: RecorderTrayUpdateParams): void {
    const params = rawParams && typeof rawParams === 'object' ? rawParams : {};
    const rawStatus = String(params.status ?? params.state ?? 'idle')
      .trim()
      .toLowerCase();
    const elapsedMs =
      typeof params.elapsedMs === 'number' && Number.isFinite(params.elapsedMs) && params.elapsedMs >= 0
        ? params.elapsedMs
        : 0;
    const markerCount =
      typeof params.markerCount === 'number' && Number.isFinite(params.markerCount) && params.markerCount >= 0
        ? Math.floor(params.markerCount)
        : 0;

    if (rawStatus !== 'recording' && rawStatus !== 'paused') {
      this.destroy();
      return;
    }

    this.currentStatus = rawStatus;
    this.stopping = false;
    this.baseElapsedMs = elapsedMs;
    this.syncedAtMs = this.deps.now();
    this.markerCount = markerCount;

    if (this.isHeadlessTest) {
      this.stopTimer();
      return;
    }

    try {
      if (!this.tray || this.tray.isDestroyed()) {
        const icon = this.deps.createTemplateIcon();
        this.tray = this.deps.createTray(icon);
      }

      this.renderTray(elapsedMs);
    } catch (err) {
      console.error(
        '[edzet-electron] recorder tray update failed:',
        err instanceof Error ? err.message : String(err),
      );
      this.stopTimer();
      return;
    }

    if (rawStatus === 'recording') {
      this.ensureTimer();
    } else {
      this.stopTimer();
    }
  }

  destroy(): void {
    this.stopTimer();
    this.currentStatus = 'idle';
    this.stopping = false;
    this.baseElapsedMs = 0;
    this.syncedAtMs = 0;
    this.markerCount = 0;
    if (this.tray) {
      try {
        if (!this.tray.isDestroyed()) {
          this.tray.destroy();
        }
      } catch {
        // ignore tray cleanup errors on shutdown
      }
      this.tray = null;
    }
  }

  dispose(): void {
    if (this.unsubscribeNotification) {
      this.unsubscribeNotification();
      this.unsubscribeNotification = null;
    }
    this.bridge.unhandle('recorder.trayUpdate');
    this.destroy();
  }

  /** Exposed for unit tests to inspect active tray status. */
  getStatus(): 'idle' | 'recording' | 'paused' {
    return this.currentStatus;
  }

  private currentElapsedMs(): number {
    if (this.currentStatus !== 'recording') {
      return this.baseElapsedMs;
    }
    const delta = Math.max(0, this.deps.now() - this.syncedAtMs);
    return this.baseElapsedMs + delta;
  }

  private ensureTimer(): void {
    if (this.tickTimer) {
      return;
    }
    this.tickTimer = setInterval(() => {
      if (this.currentStatus !== 'recording' || !this.tray || this.tray.isDestroyed()) {
        this.stopTimer();
        return;
      }
      this.renderTray(this.currentElapsedMs());
    }, 1_000);
    if (typeof this.tickTimer.unref === 'function') {
      this.tickTimer.unref();
    }
  }

  private stopTimer(): void {
    if (this.tickTimer) {
      clearInterval(this.tickTimer);
      this.tickTimer = null;
    }
  }

  private renderTray(elapsedMs: number): void {
    if (!this.tray || this.tray.isDestroyed() || this.currentStatus === 'idle') {
      return;
    }

    const isPaused = this.currentStatus === 'paused';
    const statusWord = this.stopping ? 'Stopping…' : isPaused ? 'Paused' : 'Recording';
    const formatted = formatRecorderElapsed(elapsedMs);
    const title = this.stopping ? '■ Stopping…' : buildRecorderTrayTitle(this.currentStatus, elapsedMs);
    const markerSuffix =
      this.markerCount > 0
        ? ` · ${this.markerCount} marker${this.markerCount === 1 ? '' : 's'}`
        : '';

    this.tray.setTitle(title);
    this.tray.setToolTip(`Edzet Screen Recorder — ${statusWord} ${formatted}${markerSuffix}`);

    const template: MenuItemConstructorOptions[] = [
      {
        label: `${statusWord} · ${formatted}${markerSuffix}`,
        enabled: false,
      },
      { type: 'separator' },
      {
        label: isPaused ? 'Resume Recording' : 'Pause Recording',
        enabled: !this.stopping,
        click: () => this.sendAction(isPaused ? 'resume' : 'pause'),
      },
      {
        label: 'Drop Marker',
        enabled: !this.stopping,
        click: () => this.sendAction('marker'),
      },
      {
        label: this.stopping ? 'Stopping…' : 'Stop & Open Studio',
        enabled: !this.stopping,
        click: () => {
          if (this.stopping) {
            return;
          }
          this.stopping = true;
          this.stopTimer();
          this.sendAction('stop');
          this.focusMainWindow();
          this.renderTray(this.currentElapsedMs());
        },
      },
      { type: 'separator' },
      {
        label: 'Cancel Recording',
        click: () => this.sendAction('cancel'),
      },
    ];

    this.tray.setContextMenu(this.deps.buildMenu(template));
  }

  private sendAction(action: RecorderTrayAction): void {
    this.bridge.notify('recorder.trayAction', { action });
  }

  private focusMainWindow(): void {
    if (this.isHeadlessTest) {
      return;
    }
    const win = this.getMainWindow();
    if (!win || win.isDestroyed()) {
      return;
    }
    if (win.isMinimized()) {
      win.restore();
    }
    win.show();
    win.focus();
  }
}

function hasAllTrayDeps(deps: Partial<RecorderTrayDeps>): boolean {
  return (
    typeof deps.createTray === 'function' &&
    typeof deps.createTemplateIcon === 'function' &&
    typeof deps.buildMenu === 'function' &&
    typeof deps.now === 'function'
  );
}
