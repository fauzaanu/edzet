import { restorePanelKey } from '../dhivehi/panel'
import { isDetachablePanelId, type DetachablePanelId } from '../stores/layout.svelte'

export type DetachedPanelChangeEvent = {
  panelId: string
  action: 'opened' | 'closed' | 'docked-back'
  detachedPanels: string[]
}

export type BrowserExtensionSource = 'webstore' | 'crx' | 'unpacked'

export interface BrowserExtensionRecord {
  id: string
  runtimeId: string
  name: string
  version: string
  description: string
  iconDataUrl?: string
  path: string
  source: BrowserExtensionSource
  storeUrl?: string
  enabled: boolean
  allowAiChat: boolean
  defaultPopup?: string
  sidePanelPath?: string
  optionsPage?: string
  installedAt: string
}

export interface ExtensionPopupState {
  open: boolean
  tabId?: string
  extensionId?: string
  name?: string
  title?: string
  iconDataUrl?: string
  url?: string
}

export interface TriggerBrowserExtensionOptions {
  openInTab?: boolean
}

export interface TriggerBrowserExtensionResult {
  ok: boolean
  id: string
  name: string
  action: 'opened_popup' | 'opened_options' | 'triggered'
  url?: string
  title?: string
  tabId?: string
  popupOpen?: boolean
  popup?: ExtensionPopupState
}

export interface BrowserBubblesOverlayNode {
  id: string
  parentId?: string | null
  depth: number
  title: string
  url: string
  faviconUrl?: string
  childCount: number
  collapsed: boolean
  active: boolean
}

export interface BrowserBubblesOverlayState {
  visible: boolean
  compact: boolean
  viewportRect: { x: number; y: number; width: number; height: number }
  activeNodeId: string | null
  activeTabId: string | null
  canSavePage: boolean
  visibleItems: BrowserBubblesOverlayNode[]
  flatItems: BrowserBubblesOverlayNode[]
  theme: string
  accentLight: string
  accentDark: string
  accentFill: string
  uiFont: string
}

export interface BrowserBubblesOverlayAction {
  type:
    | 'switch'
    | 'toggleCollapse'
    | 'expandAncestors'
    | 'addBranch'
    | 'closeNode'
    | 'extractNode'
    | 'togglePanel'
  nodeId?: string
}

export interface RemoveBrowserExtensionResult {
  ok: boolean
  id: string
}

export interface OpenBrowserExtensionOptionsResult {
  ok: boolean
  url?: string
  tabId?: string
}

export interface DetachedElectronBridge {
  platform?: string
  setWindowTitleBarOverlay?: (options: { color: string; symbolColor: string; height?: number }) => Promise<void>
  setThemeSource?: (theme: 'system' | 'light' | 'dark') => Promise<void>
  setBrowserViewportPreset?: (preset: 'desktop' | 'tablet' | 'mobile') => void | Promise<unknown>
  setBrowserViewportBounds?: (
    rect: { x: number; y: number; width: number; height: number; deviceScaleFactor?: number },
    visible?: boolean,
  ) => Promise<void>
  openDetachedPanel?: (
    panelId: string,
    title?: string,
  ) => Promise<{ ok: boolean; panelId: string; focused: boolean; detachedPanels: string[] }>
  dockPanelBack?: (
    panelId: string,
  ) => Promise<{ ok: boolean; panelId: string; detachedPanels: string[] }>
  listDetachedPanels?: () => Promise<string[]>
  onDetachedPanelChanged?: (listener: (payload: DetachedPanelChangeEvent) => void) => () => void
  listBrowserExtensions?: () => Promise<BrowserExtensionRecord[]>
  installBrowserExtensionFromStore?: (idOrUrl: string) => Promise<BrowserExtensionRecord>
  installBrowserExtensionUnpacked?: () => Promise<BrowserExtensionRecord | null>
  installBrowserExtensionCrx?: () => Promise<BrowserExtensionRecord | null>
  setBrowserExtensionEnabled?: (id: string, enabled: boolean) => Promise<BrowserExtensionRecord>
  setBrowserExtensionAllowAiChat?: (id: string, allow: boolean) => Promise<BrowserExtensionRecord>
  removeBrowserExtension?: (id: string) => Promise<RemoveBrowserExtensionResult>
  triggerBrowserExtension?: (
    id: string,
    options?: TriggerBrowserExtensionOptions,
  ) => Promise<TriggerBrowserExtensionResult>
  openBrowserExtensionOptions?: (id: string) => Promise<OpenBrowserExtensionOptionsResult>
  onBrowserExtensionsChanged?: (cb: (items: BrowserExtensionRecord[]) => void) => () => void
  openBrowserExtensionPopup?: (extensionId: string) => Promise<ExtensionPopupState>
  setBrowserExtensionPopupBounds?: (rect: {
    x: number
    y: number
    width: number
    height: number
  }) => Promise<void>
  closeBrowserExtensionPopup?: () => Promise<{ ok: boolean }>
  getBrowserExtensionPopupState?: () => Promise<ExtensionPopupState>
  onBrowserExtensionPopupChanged?: (cb: (state: ExtensionPopupState) => void) => () => void
  updateBrowserBubblesOverlay?: (state: BrowserBubblesOverlayState) => Promise<void>
  setBrowserBubblesOverlayBounds?: (rect: {
    x: number
    y: number
    width: number
    height: number
  }) => Promise<void>
  browserBubblesOverlayReady?: () => Promise<void>
  sendBrowserBubblesAction?: (action: BrowserBubblesOverlayAction) => Promise<void>
  onBrowserBubblesState?: (cb: (state: BrowserBubblesOverlayState) => void) => () => void
  onBrowserBubblesAction?: (cb: (action: BrowserBubblesOverlayAction) => void) => () => void
}

const CHANNEL_NAME = 'edzet:detached-panels'

function getBridge(): DetachedElectronBridge | undefined {
  if (typeof globalThis === 'undefined') return undefined
  return (globalThis as unknown as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron
}

export function isMacPlatform(): boolean {
  const platform = getBridge()?.platform
  if (platform) return platform === 'darwin'
  if (typeof navigator !== 'undefined') {
    return /mac|iphone|ipad/i.test(navigator.platform || navigator.userAgent)
  }
  return false
}

export function hasDetachedWindowBridge(): boolean {
  return typeof getBridge()?.openDetachedPanel === 'function'
}

export function hasNativeBrowserBubblesOverlay(): boolean {
  return typeof getBridge()?.updateBrowserBubblesOverlay === 'function'
}

export function getBrowserBubblesOverlayParam(
  search = typeof location !== 'undefined' ? location.search : '',
): boolean {
  try {
    return new URLSearchParams(search).get('browserBubblesOverlay') === '1'
  } catch {
    return false
  }
}

/** Parses and strictly validates `?detachedPanel=<panelId>` from location.search. */
export function getDetachedPanelParam(search = typeof location !== 'undefined' ? location.search : ''): DetachablePanelId | null {
  try {
    const params = new URLSearchParams(search)
    const raw = restorePanelKey(params.get('detachedPanel'))
    if (raw && isDetachablePanelId(raw)) return raw
  } catch {
    // ignore malformed query strings
  }
  return null
}

function postBroadcast(event: DetachedPanelChangeEvent) {
  if (typeof BroadcastChannel === 'undefined') return
  try {
    const ch = new BroadcastChannel(CHANNEL_NAME)
    ch.postMessage(event)
    ch.close()
  } catch {
    // BroadcastChannel may be unavailable in restricted contexts.
  }
}

export async function openDetachedPanelWindow(
  panelId: DetachablePanelId,
  title?: string,
): Promise<{ ok: boolean; focused: boolean; detachedPanels: DetachablePanelId[] }> {
  if (!isDetachablePanelId(panelId)) {
    throw new Error(`Invalid panel ID: ${String(panelId)}`)
  }
  const bridge = getBridge()
  if (typeof bridge?.openDetachedPanel === 'function') {
    const res = await bridge.openDetachedPanel(panelId, title)
    const list = Array.isArray(res?.detachedPanels)
      ? res.detachedPanels.filter(isDetachablePanelId)
      : [panelId]
    return { ok: Boolean(res?.ok ?? true), focused: Boolean(res?.focused), detachedPanels: list }
  }
  postBroadcast({ panelId, action: 'opened', detachedPanels: [panelId] })
  return { ok: true, focused: false, detachedPanels: [panelId] }
}

export async function dockDetachedPanelBack(
  panelId: DetachablePanelId,
): Promise<{ ok: boolean; detachedPanels: DetachablePanelId[] }> {
  if (!isDetachablePanelId(panelId)) {
    throw new Error(`Invalid panel ID: ${String(panelId)}`)
  }
  const bridge = getBridge()
  if (typeof bridge?.dockPanelBack === 'function') {
    const res = await bridge.dockPanelBack(panelId)
    const list = Array.isArray(res?.detachedPanels)
      ? res.detachedPanels.filter(isDetachablePanelId)
      : []
    return { ok: Boolean(res?.ok ?? true), detachedPanels: list }
  }
  postBroadcast({ panelId, action: 'docked-back', detachedPanels: [] })
  return { ok: true, detachedPanels: [] }
}

export async function listDetachedPanelWindows(): Promise<DetachablePanelId[]> {
  const bridge = getBridge()
  if (typeof bridge?.listDetachedPanels === 'function') {
    const list = await bridge.listDetachedPanels()
    return Array.isArray(list) ? list.filter(isDetachablePanelId) : []
  }
  return []
}

export function subscribeDetachedPanelChanges(
  listener: (event: DetachedPanelChangeEvent) => void,
): () => void {
  const cleanups: (() => void)[] = []
  const bridge = getBridge()
  if (typeof bridge?.onDetachedPanelChanged === 'function') {
    cleanups.push(bridge.onDetachedPanelChanged(listener))
  }
  if (typeof BroadcastChannel !== 'undefined') {
    try {
      const ch = new BroadcastChannel(CHANNEL_NAME)
      const onMsg = (msg: MessageEvent<DetachedPanelChangeEvent>) => {
        if (msg.data && typeof msg.data.panelId === 'string') {
          listener(msg.data)
        }
      }
      ch.addEventListener('message', onMsg)
      cleanups.push(() => {
        ch.removeEventListener('message', onMsg)
        ch.close()
      })
    } catch {
      // ignore if BroadcastChannel is unavailable
    }
  }
  return () => {
    for (const fn of cleanups) {
      try { fn() } catch { /* ignore */ }
    }
  }
}
