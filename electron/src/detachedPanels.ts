import fs from 'fs';
import path from 'path';
import type Electron from 'electron';

export const DETACHED_PANEL_BUILTIN_IDS = [
  'files',
  'chat',
  'citations',
  'outline',
  'dictionary',
  'history',
  'export',
  'appearance',
  'browser',
  'usage',
  'controls',
] as const;

export type DetachedBuiltinPanelId = (typeof DETACHED_PANEL_BUILTIN_IDS)[number];

const BUILTIN_SET = new Set<string>(DETACHED_PANEL_BUILTIN_IDS);
const PLUGIN_PANEL_RE = /^plugin:[a-z0-9_:-]{1,160}$/;
export const FILE_PANEL_PREFIX = 'file:';
const FILE_PANEL_RE = /^file:[A-Za-z0-9._:/-]{1,200}$/;
export const DEFAULT_DETACHED_FILE_WIDTH = 820;
export const DEFAULT_DETACHED_FILE_HEIGHT = 680;

export const MIN_DETACHED_WIDTH = 320;
export const MIN_DETACHED_HEIGHT = 360;
export const DEFAULT_DETACHED_WIDTH = 520;
export const DEFAULT_DETACHED_HEIGHT = 720;
export const DETACHED_BOUNDS_SAVE_DEBOUNCE_MS = 300;

const PANEL_DEFAULT_SIZES: Partial<Record<DetachedBuiltinPanelId, { width: number; height: number }>> = {
  files: { width: 380, height: 740 },
  chat: { width: 480, height: 760 },
  citations: { width: 460, height: 700 },
  outline: { width: 360, height: 680 },
  dictionary: { width: 440, height: 680 },
  history: { width: 420, height: 680 },
  export: { width: 420, height: 640 },
  appearance: { width: 460, height: 700 },
  browser: { width: 920, height: 720 },
  usage: { width: 340, height: 480 },
  controls: { width: 320, height: 560 },
};

const PANEL_DEFAULT_TITLES: Record<DetachedBuiltinPanelId, string> = {
  files: 'Projects',
  chat: 'Chat',
  citations: 'Citations',
  outline: 'Outline',
  dictionary: 'Dictionary',
  history: 'History',
  export: 'Export',
  appearance: 'Appearance',
  browser: 'Browser',
  usage: 'Usage',
  controls: 'Controls',
};

export interface DetachedPanelBounds {
  x?: number;
  y?: number;
  width: number;
  height: number;
}

export interface DetachedDisplayLike {
  workArea: Electron.Rectangle;
}

export interface DetachedScreenLike {
  getAllDisplays?: () => readonly DetachedDisplayLike[];
  getPrimaryDisplay: () => DetachedDisplayLike;
}

export function isValidFilePanelId(raw: unknown): raw is string {
  if (typeof raw !== 'string') return false;
  if (!FILE_PANEL_RE.test(raw)) return false;
  const docId = raw.slice(FILE_PANEL_PREFIX.length);
  if (!docId || docId.includes('..') || docId.startsWith('/') || docId.endsWith('/')) {
    return false;
  }
  return true;
}

export function isValidDetachedPanelId(raw: unknown): raw is string {
  if (typeof raw !== 'string') {
    return false;
  }
  const trimmed = raw.trim();
  if (!trimmed || trimmed !== raw) {
    return false;
  }
  return BUILTIN_SET.has(trimmed) || PLUGIN_PANEL_RE.test(trimmed) || isValidFilePanelId(trimmed);
}

export function normalizeDetachedPanelId(raw: unknown): string {
  if (!isValidDetachedPanelId(raw)) {
    throw new Error(`Invalid detached panel ID: ${String(raw ?? '')}`);
  }
  return raw;
}

export function buildDetachedPanelUrl(baseUrl: string, panelId: string): string {
  const validId = normalizeDetachedPanelId(panelId);
  const parsed = new URL(baseUrl);
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error('Detached panel base URL must use http or https');
  }
  const target = new URL('/', parsed.origin);
  target.searchParams.set('detachedPanel', validId);
  return target.toString();
}

export function buildDetachedPanelTitle(panelId: string, requestedTitle?: unknown): string {
  const validId = normalizeDetachedPanelId(panelId);
  if (typeof requestedTitle === 'string') {
    const clean = requestedTitle.replace(/[\r\n\t]+/g, ' ').trim().slice(0, 80);
    if (clean) {
      return `${clean} — Edzet`;
    }
  }
  const fallback = BUILTIN_SET.has(validId)
    ? PANEL_DEFAULT_TITLES[validId as DetachedBuiltinPanelId]
    : validId.startsWith(FILE_PANEL_PREFIX)
      ? 'Document'
      : validId.slice('plugin:'.length).replace(/[:_-]+/g, ' ').trim() || 'Panel';
  return `${fallback} — Edzet`;
}

function safeWorkArea(display: DetachedDisplayLike | null | undefined): Electron.Rectangle | null {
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

function defaultDetachedSize(panelId: string): { width: number; height: number } {
  if (BUILTIN_SET.has(panelId)) {
    return PANEL_DEFAULT_SIZES[panelId as DetachedBuiltinPanelId] ?? {
      width: DEFAULT_DETACHED_WIDTH,
      height: DEFAULT_DETACHED_HEIGHT,
    };
  }
  if (panelId.startsWith(FILE_PANEL_PREFIX)) {
    return {
      width: DEFAULT_DETACHED_FILE_WIDTH,
      height: DEFAULT_DETACHED_FILE_HEIGHT,
    };
  }
  return { width: DEFAULT_DETACHED_WIDTH, height: DEFAULT_DETACHED_HEIGHT };
}

function defaultDetachedBoundsForScreen(
  panelId: string,
  screenLike?: DetachedScreenLike | null,
): DetachedPanelBounds {
  const base = defaultDetachedSize(panelId);
  let width = base.width;
  let height = base.height;
  try {
    const work = safeWorkArea(screenLike?.getPrimaryDisplay?.());
    if (work) {
      width = Math.max(MIN_DETACHED_WIDTH, Math.min(width, work.width));
      height = Math.max(MIN_DETACHED_HEIGHT, Math.min(height, work.height));
      return {
        x: work.x + Math.round(Math.max(0, work.width - width) / 2),
        y: work.y + Math.round(Math.max(0, work.height - height) / 2),
        width,
        height,
      };
    }
  } catch {
    // Fall back to default dimensions when screen API is unavailable.
  }
  return { width, height };
}

/**
 * Validates saved detached panel bounds against every connected display's workArea
 * (screen.getAllDisplays()). If the panel lived on a second monitor that is now
 * disconnected or off-screen, it gracefully falls back onto the primary display.
 */
export function validateDetachedPanelBounds(
  raw: Partial<DetachedPanelBounds> | null | undefined,
  screenLike?: DetachedScreenLike | null,
  panelId = 'chat',
): DetachedPanelBounds {
  const fallback = defaultDetachedBoundsForScreen(panelId, screenLike);
  if (!raw || typeof raw !== 'object') {
    return fallback;
  }
  const rawW = Number(raw.width);
  const rawH = Number(raw.height);
  if (!Number.isFinite(rawW) || !Number.isFinite(rawH) || rawW <= 0 || rawH <= 0) {
    return fallback;
  }

  let width = Math.max(MIN_DETACHED_WIDTH, Math.round(rawW));
  let height = Math.max(MIN_DETACHED_HEIGHT, Math.round(rawH));

  const primaryWork = (() => {
    try {
      return safeWorkArea(screenLike?.getPrimaryDisplay?.());
    } catch {
      return null;
    }
  })();

  const hasPos = Number.isFinite(raw.x) && Number.isFinite(raw.y);
  if (!hasPos) {
    if (primaryWork) {
      width = Math.min(width, Math.max(MIN_DETACHED_WIDTH, primaryWork.width));
      height = Math.min(height, Math.max(MIN_DETACHED_HEIGHT, primaryWork.height));
      return {
        x: primaryWork.x + Math.round(Math.max(0, primaryWork.width - width) / 2),
        y: primaryWork.y + Math.round(Math.max(0, primaryWork.height - height) / 2),
        width,
        height,
      };
    }
    return { width, height };
  }

  const candX = Math.round(Number(raw.x));
  const candY = Math.round(Number(raw.y));

  const displayWorks: Electron.Rectangle[] = [];
  try {
    const displays = screenLike?.getAllDisplays?.();
    if (Array.isArray(displays)) {
      for (const d of displays) {
        const wa = safeWorkArea(d);
        if (wa) displayWorks.push(wa);
      }
    }
  } catch {
    // ignore
  }
  if (displayWorks.length === 0 && primaryWork) {
    displayWorks.push(primaryWork);
  }
  if (displayWorks.length === 0) {
    return { x: candX, y: candY, width, height };
  }

  // Find the display with the greatest intersection area with the saved bounds.
  let bestWork: Electron.Rectangle | null = null;
  let bestArea = 0;
  for (const work of displayWorks) {
    const clampedW = Math.min(width, Math.max(MIN_DETACHED_WIDTH, work.width));
    const clampedH = Math.min(height, Math.max(MIN_DETACHED_HEIGHT, work.height));
    const ox = Math.min(candX + clampedW, work.x + work.width) - Math.max(candX, work.x);
    const oy = Math.min(candY + clampedH, work.y + work.height) - Math.max(candY, work.y);
    if (ox > 0 && oy > 0) {
      const area = ox * oy;
      if (area > bestArea) {
        bestArea = area;
        bestWork = work;
      }
    }
  }

  // Disconnected external monitor or completely off-screen -> center on primary display.
  if (!bestWork) {
    const target = primaryWork ?? displayWorks[0];
    const clampedW = Math.min(width, Math.max(MIN_DETACHED_WIDTH, target.width));
    const clampedH = Math.min(height, Math.max(MIN_DETACHED_HEIGHT, target.height));
    return {
      x: target.x + Math.round(Math.max(0, target.width - clampedW) / 2),
      y: target.y + Math.round(Math.max(0, target.height - clampedH) / 2),
      width: clampedW,
      height: clampedH,
    };
  }

  const clampedW = Math.min(width, Math.max(MIN_DETACHED_WIDTH, bestWork.width));
  const clampedH = Math.min(height, Math.max(MIN_DETACHED_HEIGHT, bestWork.height));
  const overlapX =
    Math.min(candX + clampedW, bestWork.x + bestWork.width) - Math.max(candX, bestWork.x);
  const overlapY =
    Math.min(candY + clampedH, bestWork.y + bestWork.height) - Math.max(candY, bestWork.y);
  const minVisibleW = Math.min(120, clampedW);
  const minVisibleH = Math.min(60, clampedH);
  const titlebarVisible =
    candY >= bestWork.y && candY <= bestWork.y + Math.max(0, bestWork.height - 40);

  if (overlapX >= minVisibleW && overlapY >= minVisibleH && titlebarVisible) {
    return { x: candX, y: candY, width: clampedW, height: clampedH };
  }

  const maxX = bestWork.x + Math.max(0, bestWork.width - clampedW);
  const maxY = bestWork.y + Math.max(0, bestWork.height - clampedH);
  return {
    x: Math.min(Math.max(candX, bestWork.x), maxX),
    y: Math.min(Math.max(candY, bestWork.y), maxY),
    width: clampedW,
    height: clampedH,
  };
}

export function loadDetachedPanelBounds(
  statePath: string,
  panelId: string,
  screenLike?: DetachedScreenLike | null,
  isHeadlessTest = false,
): DetachedPanelBounds {
  const validId = normalizeDetachedPanelId(panelId);
  if (isHeadlessTest || !statePath) {
    return defaultDetachedSize(validId);
  }
  try {
    const rawText = fs.readFileSync(statePath, 'utf8');
    const parsed = JSON.parse(rawText) as { detachedPanels?: Record<string, Partial<DetachedPanelBounds>> };
    const saved = parsed?.detachedPanels?.[validId];
    return validateDetachedPanelBounds(saved, screenLike, validId);
  } catch {
    return defaultDetachedBoundsForScreen(validId, screenLike);
  }
}

function normalizeDetachedPanelBounds(bounds: DetachedPanelBounds): DetachedPanelBounds | null {
  if (!Number.isFinite(bounds.width) || !Number.isFinite(bounds.height)) {
    return null;
  }
  return {
    ...(Number.isFinite(bounds.x) ? { x: Math.round(Number(bounds.x)) } : {}),
    ...(Number.isFinite(bounds.y) ? { y: Math.round(Number(bounds.y)) } : {}),
    width: Math.max(MIN_DETACHED_WIDTH, Math.round(bounds.width)),
    height: Math.max(MIN_DETACHED_HEIGHT, Math.round(bounds.height)),
  };
}

function sameDetachedBounds(
  a: DetachedPanelBounds | undefined,
  b: DetachedPanelBounds,
): boolean {
  return Boolean(
    a && a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height,
  );
}

let detachedSyncTmpSeq = 0;

function mergeAndWriteDetachedPanelsSync(
  statePath: string,
  panelsPatch: Record<string, DetachedPanelBounds>,
): boolean {
  try {
    let existing: Record<string, unknown> = {};
    try {
      const rawText = fs.readFileSync(statePath, 'utf8');
      const parsed = JSON.parse(rawText);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        existing = parsed as Record<string, unknown>;
      }
    } catch {
      // Start fresh if the file doesn't exist yet or is malformed.
    }
    const existingPanels =
      existing.detachedPanels &&
      typeof existing.detachedPanels === 'object' &&
      !Array.isArray(existing.detachedPanels)
        ? { ...(existing.detachedPanels as Record<string, unknown>) }
        : {};
    for (const [panelId, normalized] of Object.entries(panelsPatch)) {
      existingPanels[panelId] = normalized;
    }
    const nextState = {
      ...existing,
      detachedPanels: existingPanels,
    };
    fs.mkdirSync(path.dirname(statePath), { recursive: true });
    const tmpPath = `${statePath}.${process.pid}.${Date.now()}.${++detachedSyncTmpSeq}.tmp`;
    fs.writeFileSync(tmpPath, JSON.stringify(nextState, null, 2) + '\n', {
      encoding: 'utf8',
      mode: 0o600,
    });
    fs.renameSync(tmpPath, statePath);
    return true;
  } catch {
    return false;
  }
}

export function saveDetachedPanelBoundsSync(
  statePath: string,
  panelId: string,
  bounds: DetachedPanelBounds,
  isHeadlessTest = false,
): boolean {
  if (isHeadlessTest || !statePath || !isValidDetachedPanelId(panelId)) {
    return false;
  }
  const normalized = normalizeDetachedPanelBounds(bounds);
  if (!normalized) {
    return false;
  }
  return mergeAndWriteDetachedPanelsSync(statePath, { [panelId]: normalized });
}

export interface DetachedPanelWindowLike {
  isDestroyed: () => boolean;
  isMinimized?: () => boolean;
  restore?: () => void;
  show?: () => void;
  focus?: () => void;
  close: () => void;
  destroy: () => void;
  getBounds: () => Electron.Rectangle;
  getNormalBounds?: () => Electron.Rectangle;
  webContents: { id: number };
  on(event: 'move', listener: () => void): unknown;
  on(event: 'resize', listener: () => void): unknown;
  on(event: 'close', listener: () => void): unknown;
  on(event: 'closed', listener: () => void): unknown;
}

export interface DetachedPanelChangeEvent {
  panelId: string;
  action: 'opened' | 'closed' | 'docked-back';
  detachedPanels: string[];
}

export interface DetachedPanelManagerOptions<TWin extends DetachedPanelWindowLike = DetachedPanelWindowLike> {
  getBaseUrl: () => string;
  getStatePath: () => string;
  screen?: DetachedScreenLike | null;
  isHeadlessTest?: boolean;
  boundsSaveDebounceMs?: number;
  createWindow: (spec: {
    panelId: string;
    title: string;
    url: string;
    bounds: DetachedPanelBounds;
  }) => TWin;
  onChanged?: (event: DetachedPanelChangeEvent) => void;
  onBrowserWindowChanged?: (win: TWin | null) => void;
}

/**
 * Manages native secondary Electron windows for detached Edzet panels.
 * Enforces panel ID allowlist, multi-monitor bounds persistence, browser view
 * reparenting callbacks, main-window dock-back notifications, and clean quit teardown.
 */
export class DetachedPanelManager<TWin extends DetachedPanelWindowLike = DetachedPanelWindowLike> {
  private readonly opts: DetachedPanelManagerOptions<TWin>;
  private readonly windows = new Map<string, TWin>();
  private readonly closingReasons = new Map<string, 'closed' | 'docked-back'>();
  private cachedStatePath = '';
  private cachedBoundsLoaded = false;
  private readonly cachedBounds = new Map<string, DetachedPanelBounds>();
  private dirtyBounds = false;
  private boundsSaveTimer: NodeJS.Timeout | null = null;
  private boundsWriteInFlight: Promise<void> | null = null;
  private boundsWriteNeedsFollowUp = false;
  private boundsFlushGeneration = 0;
  private boundsTmpSeq = 0;
  private quitting = false;

  constructor(options: DetachedPanelManagerOptions<TWin>) {
    this.opts = options;
  }

  private getDebounceMs(): number {
    const raw = this.opts.boundsSaveDebounceMs;
    if (typeof raw === 'number' && Number.isFinite(raw) && raw >= 0) {
      return raw;
    }
    return DETACHED_BOUNDS_SAVE_DEBOUNCE_MS;
  }

  private ensureBoundsCacheLoaded(statePath: string): void {
    if (this.opts.isHeadlessTest || !statePath) return;
    if (this.cachedBoundsLoaded && this.cachedStatePath === statePath) return;
    this.cachedBounds.clear();
    this.cachedStatePath = statePath;
    this.cachedBoundsLoaded = true;
    try {
      const rawText = fs.readFileSync(statePath, 'utf8');
      const parsed = JSON.parse(rawText) as {
        detachedPanels?: Record<string, Partial<DetachedPanelBounds>>;
      };
      const panels = parsed?.detachedPanels;
      if (panels && typeof panels === 'object' && !Array.isArray(panels)) {
        for (const [panelId, rawBounds] of Object.entries(panels)) {
          if (!isValidDetachedPanelId(panelId) || !rawBounds || typeof rawBounds !== 'object') {
            continue;
          }
          const normalized = normalizeDetachedPanelBounds(rawBounds as DetachedPanelBounds);
          if (normalized) {
            this.cachedBounds.set(panelId, normalized);
          }
        }
      }
    } catch {
      // File may not exist yet or may be malformed; start with empty in-memory cache.
    }
  }

  private loadInitialPanelBounds(panelId: string): DetachedPanelBounds {
    if (this.opts.isHeadlessTest) {
      return defaultDetachedSize(panelId);
    }
    const statePath = this.opts.getStatePath();
    if (!statePath) {
      return defaultDetachedSize(panelId);
    }
    this.ensureBoundsCacheLoaded(statePath);
    const saved = this.cachedBounds.get(panelId);
    return validateDetachedPanelBounds(saved, this.opts.screen, panelId);
  }

  private recordWindowBoundsInMemory(panelId: string, win: TWin): boolean {
    if (this.opts.isHeadlessTest || win.isDestroyed()) return false;
    try {
      const rect = typeof win.getNormalBounds === 'function' ? win.getNormalBounds() : win.getBounds();
      if (rect.width < MIN_DETACHED_WIDTH || rect.height < MIN_DETACHED_HEIGHT) {
        return false;
      }
      const normalized = normalizeDetachedPanelBounds({
        x: rect.x,
        y: rect.y,
        width: rect.width,
        height: rect.height,
      });
      if (!normalized) return false;
      const statePath = this.opts.getStatePath();
      if (statePath) {
        this.ensureBoundsCacheLoaded(statePath);
      }
      if (sameDetachedBounds(this.cachedBounds.get(panelId), normalized)) {
        return false;
      }
      this.cachedBounds.set(panelId, normalized);
      this.dirtyBounds = true;
      return true;
    } catch {
      // ignore bounds read failures during close
      return false;
    }
  }

  private clearBoundsSaveTimer(): void {
    if (this.boundsSaveTimer !== null) {
      clearTimeout(this.boundsSaveTimer);
      this.boundsSaveTimer = null;
    }
  }

  private scheduleBoundsFlush(): void {
    if (this.opts.isHeadlessTest || this.quitting) return;
    this.clearBoundsSaveTimer();
    this.boundsSaveTimer = setTimeout(() => {
      this.boundsSaveTimer = null;
      this.triggerAsyncBoundsFlush();
    }, this.getDebounceMs());
    if (typeof this.boundsSaveTimer.unref === 'function') {
      this.boundsSaveTimer.unref();
    }
  }

  private async writeDetachedBoundsAsync(
    statePath: string,
    panelsSnapshot: Record<string, DetachedPanelBounds>,
    generation: number,
  ): Promise<void> {
    let existing: Record<string, unknown> = {};
    try {
      const rawText = await fs.promises.readFile(statePath, 'utf8');
      const parsed = JSON.parse(rawText);
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        existing = parsed as Record<string, unknown>;
      }
    } catch {
      // Start fresh if the file doesn't exist yet or is malformed.
    }
    const existingPanels =
      existing.detachedPanels &&
      typeof existing.detachedPanels === 'object' &&
      !Array.isArray(existing.detachedPanels)
        ? { ...(existing.detachedPanels as Record<string, unknown>) }
        : {};
    for (const [panelId, bounds] of Object.entries(panelsSnapshot)) {
      existingPanels[panelId] = bounds;
    }
    const nextState = {
      ...existing,
      detachedPanels: existingPanels,
    };
    await fs.promises.mkdir(path.dirname(statePath), { recursive: true });
    const tmpPath = `${statePath}.${process.pid}.${Date.now()}.${++this.boundsTmpSeq}.tmp`;
    await fs.promises.writeFile(tmpPath, JSON.stringify(nextState, null, 2) + '\n', {
      encoding: 'utf8',
      mode: 0o600,
    });
    if (generation !== this.boundsFlushGeneration) {
      await fs.promises.unlink(tmpPath).catch(() => undefined);
      return;
    }
    try {
      await fs.promises.rename(tmpPath, statePath);
    } catch (err) {
      await fs.promises.unlink(tmpPath).catch(() => undefined);
      throw err;
    }
  }

  private triggerAsyncBoundsFlush(): void {
    if (this.opts.isHeadlessTest || !this.dirtyBounds) return;
    if (this.boundsWriteInFlight) {
      this.boundsWriteNeedsFollowUp = true;
      return;
    }
    const statePath = this.opts.getStatePath();
    if (!statePath) return;

    const snapshot: Record<string, DetachedPanelBounds> = {};
    for (const [panelId, bounds] of this.cachedBounds.entries()) {
      snapshot[panelId] = { ...bounds };
    }
    const generation = ++this.boundsFlushGeneration;
    this.dirtyBounds = false;
    this.boundsWriteNeedsFollowUp = false;

    this.boundsWriteInFlight = this.writeDetachedBoundsAsync(statePath, snapshot, generation)
      .catch(() => {
        // Ignore transient write failures; next move/close will persist.
      })
      .finally(() => {
        this.boundsWriteInFlight = null;
        if ((this.boundsWriteNeedsFollowUp || this.dirtyBounds) && !this.boundsSaveTimer && !this.quitting) {
          this.boundsWriteNeedsFollowUp = false;
          this.triggerAsyncBoundsFlush();
        }
      });
  }

  /**
   * Synchronously flushes any pending debounced detached panel bounds to disk.
   * Intended ONLY for window `close`, `app.before-quit`, and teardown paths.
   */
  flushPendingBoundsSync(): boolean {
    this.clearBoundsSaveTimer();
    if (this.opts.isHeadlessTest) {
      this.dirtyBounds = false;
      this.boundsWriteNeedsFollowUp = false;
      return false;
    }
    for (const [panelId, win] of this.windows.entries()) {
      if (win && !win.isDestroyed()) {
        this.recordWindowBoundsInMemory(panelId, win);
      }
    }
    if (!this.dirtyBounds) {
      return false;
    }
    const statePath = this.opts.getStatePath();
    if (!statePath) {
      return false;
    }
    const snapshot: Record<string, DetachedPanelBounds> = {};
    for (const [panelId, bounds] of this.cachedBounds.entries()) {
      snapshot[panelId] = { ...bounds };
    }
    this.boundsFlushGeneration += 1;
    this.dirtyBounds = false;
    this.boundsWriteNeedsFollowUp = false;
    return mergeAndWriteDetachedPanelsSync(statePath, snapshot);
  }

  /** Waits for any currently running async bounds write (and follow-up) to finish. */
  async waitForPendingBoundsWrite(): Promise<void> {
    while (this.boundsWriteInFlight) {
      await this.boundsWriteInFlight;
    }
  }

  listDetachedPanels(): string[] {
    const active: string[] = [];
    for (const [panelId, win] of this.windows.entries()) {
      if (win && !win.isDestroyed()) {
        active.push(panelId);
      } else {
        this.windows.delete(panelId);
      }
    }
    return active;
  }

  getWindow(panelId: string): TWin | null {
    if (!isValidDetachedPanelId(panelId)) return null;
    const win = this.windows.get(panelId);
    if (!win || win.isDestroyed()) {
      this.windows.delete(panelId);
      return null;
    }
    return win;
  }

  getAllWindows(): TWin[] {
    const out: TWin[] = [];
    for (const [panelId, win] of this.windows.entries()) {
      if (win && !win.isDestroyed()) {
        out.push(win);
      } else {
        this.windows.delete(panelId);
      }
    }
    return out;
  }

  hasWebContentsId(webContentsId: number): boolean {
    for (const win of this.getAllWindows()) {
      if (win.webContents.id === webContentsId) {
        return true;
      }
    }
    return false;
  }

  panelIdForWebContentsId(webContentsId: number): string | null {
    for (const [panelId, win] of this.windows.entries()) {
      if (win && !win.isDestroyed() && win.webContents.id === webContentsId) {
        return panelId;
      }
    }
    return null;
  }

  openDetachedPanel(rawPanelId: unknown, requestedTitle?: unknown): {
    ok: boolean;
    panelId: string;
    focused: boolean;
    detachedPanels: string[];
  } {
    const panelId = normalizeDetachedPanelId(rawPanelId);
    const existing = this.getWindow(panelId);
    if (existing) {
      if (!this.opts.isHeadlessTest) {
        if (existing.isMinimized?.()) existing.restore?.();
        existing.show?.();
        existing.focus?.();
      }
      return {
        ok: true,
        panelId,
        focused: true,
        detachedPanels: this.listDetachedPanels(),
      };
    }

    const baseUrl = this.opts.getBaseUrl();
    if (!baseUrl) {
      throw new Error('Edzet core URL is not ready');
    }
    const url = buildDetachedPanelUrl(baseUrl, panelId);
    const title = buildDetachedPanelTitle(panelId, requestedTitle);
    const bounds = this.loadInitialPanelBounds(panelId);

    const win = this.opts.createWindow({ panelId, title, url, bounds });
    this.windows.set(panelId, win);

    const onWindowMovedOrResized = () => {
      if (this.recordWindowBoundsInMemory(panelId, win)) {
        this.scheduleBoundsFlush();
      }
    };

    if (!this.opts.isHeadlessTest) {
      win.on('move', onWindowMovedOrResized);
      win.on('resize', onWindowMovedOrResized);
    }

    win.on('close', () => {
      this.recordWindowBoundsInMemory(panelId, win);
      this.flushPendingBoundsSync();
      if (panelId === 'browser') {
        this.opts.onBrowserWindowChanged?.(null);
      }
    });

    win.on('closed', () => {
      if (this.windows.get(panelId) === win) {
        this.windows.delete(panelId);
      }
      if (panelId === 'browser') {
        this.opts.onBrowserWindowChanged?.(null);
      }
      const action = this.closingReasons.get(panelId) ?? 'closed';
      this.closingReasons.delete(panelId);
      if (!this.quitting) {
        this.opts.onChanged?.({
          panelId,
          action,
          detachedPanels: this.listDetachedPanels(),
        });
      }
    });

    if (panelId === 'browser') {
      this.opts.onBrowserWindowChanged?.(win);
    }

    const detachedPanels = this.listDetachedPanels();
    this.opts.onChanged?.({
      panelId,
      action: 'opened',
      detachedPanels,
    });

    return {
      ok: true,
      panelId,
      focused: false,
      detachedPanels,
    };
  }

  dockPanelBack(rawPanelId: unknown): {
    ok: boolean;
    panelId: string;
    detachedPanels: string[];
  } {
    const panelId = normalizeDetachedPanelId(rawPanelId);
    const win = this.getWindow(panelId);
    if (!win) {
      return {
        ok: true,
        panelId,
        detachedPanels: this.listDetachedPanels(),
      };
    }
    this.closingReasons.set(panelId, 'docked-back');
    if (panelId === 'browser') {
      this.opts.onBrowserWindowChanged?.(null);
    }
    try {
      win.close();
    } catch {
      try {
        win.destroy();
      } catch {
        // ignore
      }
    }
    return {
      ok: true,
      panelId,
      detachedPanels: this.listDetachedPanels(),
    };
  }

  closeAllForQuit(): void {
    this.quitting = true;
    this.flushPendingBoundsSync();
    const entries = Array.from(this.windows.entries());
    this.windows.clear();
    this.closingReasons.clear();
    for (const [panelId, win] of entries) {
      if (panelId === 'browser') {
        this.opts.onBrowserWindowChanged?.(null);
      }
      try {
        if (win && !win.isDestroyed()) {
          win.destroy();
        }
      } catch {
        // ignore
      }
    }
  }
}
