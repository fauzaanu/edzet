import { contextBridge, ipcRenderer } from 'electron';
import type {
  BrowserBubblesOverlayAction,
  BrowserBubblesOverlayState,
  BrowserExtensionRecord,
  BrowserViewportPreset,
  ClipboardWriteImageResult,
  DetachedPanelChangePayload,
  DockPanelBackResponse,
  ExtensionPopupState,
  OpenBrowserExtensionOptionsResult,
  OpenDetachedPanelResponse,
  RemoveBrowserExtensionResult,
  SetBrowserViewportPresetResponse,
  TriggerBrowserExtensionOptions,
  TriggerBrowserExtensionResult,
  ViewportRect,
  WindowTitleBarOverlayOptions,
} from './types';

export interface EdzetElectronBridge {
  platform: NodeJS.Platform;
  clipboardWriteText: (text: string) => Promise<void>;
  clipboardReadText: () => Promise<string>;
  writeClipboardImage: (dataUrl: string) => Promise<ClipboardWriteImageResult>;
  openExternal: (url: string) => Promise<void>;
  setWindowTitleBarOverlay: (options: WindowTitleBarOverlayOptions) => Promise<void>;
  setThemeSource: (theme: 'system' | 'light' | 'dark') => Promise<void>;
  openDetachedPanel: (panelId: string, title?: string) => Promise<OpenDetachedPanelResponse>;
  dockPanelBack: (panelId: string) => Promise<DockPanelBackResponse>;
  listDetachedPanels: () => Promise<string[]>;
  onDetachedPanelChanged: (listener: (payload: DetachedPanelChangePayload) => void) => () => void;
  setBrowserViewportPreset: (
    preset: BrowserViewportPreset,
  ) => Promise<SetBrowserViewportPresetResponse>;
  setBrowserViewportBounds: (rect: ViewportRect, visible?: boolean) => Promise<void>;
  listBrowserExtensions: () => Promise<BrowserExtensionRecord[]>;
  installBrowserExtensionFromStore: (idOrUrl: string) => Promise<BrowserExtensionRecord>;
  installBrowserExtensionUnpacked: () => Promise<BrowserExtensionRecord | null>;
  installBrowserExtensionCrx: () => Promise<BrowserExtensionRecord | null>;
  setBrowserExtensionEnabled: (id: string, enabled: boolean) => Promise<BrowserExtensionRecord>;
  setBrowserExtensionAllowAiChat: (id: string, allow: boolean) => Promise<BrowserExtensionRecord>;
  removeBrowserExtension: (id: string) => Promise<RemoveBrowserExtensionResult>;
  triggerBrowserExtension: (
    id: string,
    options?: TriggerBrowserExtensionOptions,
  ) => Promise<TriggerBrowserExtensionResult>;
  openBrowserExtensionOptions: (id: string) => Promise<OpenBrowserExtensionOptionsResult>;
  onBrowserExtensionsChanged: (cb: (items: BrowserExtensionRecord[]) => void) => () => void;
  openBrowserExtensionPopup: (extensionId: string) => Promise<ExtensionPopupState>;
  setBrowserExtensionPopupBounds: (rect: {
    x: number;
    y: number;
    width: number;
    height: number;
  }) => Promise<void>;
  closeBrowserExtensionPopup: () => Promise<{ ok: boolean }>;
  getBrowserExtensionPopupState: () => Promise<ExtensionPopupState>;
  onBrowserExtensionPopupChanged: (cb: (state: ExtensionPopupState) => void) => () => void;
  updateBrowserBubblesOverlay: (state: BrowserBubblesOverlayState) => Promise<void>;
  setBrowserBubblesOverlayBounds: (rect: ViewportRect) => Promise<void>;
  browserBubblesOverlayReady: () => Promise<void>;
  sendBrowserBubblesAction: (action: BrowserBubblesOverlayAction) => Promise<void>;
  onBrowserBubblesState: (cb: (state: BrowserBubblesOverlayState) => void) => () => void;
  onBrowserBubblesAction: (cb: (action: BrowserBubblesOverlayAction) => void) => () => void;
}

const bridge: EdzetElectronBridge = {
  platform: process.platform,
  clipboardWriteText: (text: string): Promise<void> =>
    ipcRenderer.invoke('edzet:clipboard-write', String(text ?? '')),
  clipboardReadText: (): Promise<string> =>
    ipcRenderer.invoke('edzet:clipboard-read'),
  writeClipboardImage: (dataUrl: string): Promise<ClipboardWriteImageResult> =>
    ipcRenderer.invoke('edzet:clipboard-write-image', dataUrl),
  openExternal: (url: string): Promise<void> =>
    ipcRenderer.invoke('edzet:open-external', String(url ?? '')),
  setWindowTitleBarOverlay: (options: WindowTitleBarOverlayOptions): Promise<void> =>
    ipcRenderer.invoke('edzet:window-set-titlebar-overlay', options),
  setThemeSource: (theme: 'system' | 'light' | 'dark'): Promise<void> =>
    ipcRenderer.invoke('edzet:window-set-theme-source', theme),
  openDetachedPanel: (panelId: string, title?: string): Promise<OpenDetachedPanelResponse> =>
    ipcRenderer.invoke('edzet:open-detached-panel', String(panelId ?? ''), title === undefined ? undefined : String(title)),
  dockPanelBack: (panelId: string): Promise<DockPanelBackResponse> =>
    ipcRenderer.invoke('edzet:dock-panel-back', String(panelId ?? '')),
  listDetachedPanels: (): Promise<string[]> =>
    ipcRenderer.invoke('edzet:list-detached-panels'),
  onDetachedPanelChanged: (listener: (payload: DetachedPanelChangePayload) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, payload: DetachedPanelChangePayload) => {
      listener(payload);
    };
    ipcRenderer.on('edzet:detached-panel-changed', handler);
    return () => {
      ipcRenderer.off('edzet:detached-panel-changed', handler);
    };
  },
  setBrowserViewportPreset: (
    preset: BrowserViewportPreset,
  ): Promise<SetBrowserViewportPresetResponse> =>
    ipcRenderer.invoke('edzet:browser-set-viewport-preset', preset),
  setBrowserViewportBounds: (rect: ViewportRect, visible?: boolean): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-set-bounds', rect, visible),
  listBrowserExtensions: (): Promise<BrowserExtensionRecord[]> =>
    ipcRenderer.invoke('edzet:browser-extensions-list'),
  installBrowserExtensionFromStore: (idOrUrl: string): Promise<BrowserExtensionRecord> =>
    ipcRenderer.invoke('edzet:browser-extensions-install-store', String(idOrUrl ?? '')),
  installBrowserExtensionUnpacked: (): Promise<BrowserExtensionRecord | null> =>
    ipcRenderer.invoke('edzet:browser-extensions-install-unpacked'),
  installBrowserExtensionCrx: (): Promise<BrowserExtensionRecord | null> =>
    ipcRenderer.invoke('edzet:browser-extensions-install-crx'),
  setBrowserExtensionEnabled: (id: string, enabled: boolean): Promise<BrowserExtensionRecord> =>
    ipcRenderer.invoke('edzet:browser-extensions-set-enabled', String(id ?? ''), Boolean(enabled)),
  setBrowserExtensionAllowAiChat: (id: string, allow: boolean): Promise<BrowserExtensionRecord> =>
    ipcRenderer.invoke('edzet:browser-extensions-set-allow-ai', String(id ?? ''), Boolean(allow)),
  removeBrowserExtension: (id: string): Promise<RemoveBrowserExtensionResult> =>
    ipcRenderer.invoke('edzet:browser-extensions-remove', String(id ?? '')),
  triggerBrowserExtension: (
    id: string,
    options?: TriggerBrowserExtensionOptions,
  ): Promise<TriggerBrowserExtensionResult> =>
    ipcRenderer.invoke('edzet:browser-extensions-trigger', String(id ?? ''), options),
  openBrowserExtensionOptions: (id: string): Promise<OpenBrowserExtensionOptionsResult> =>
    ipcRenderer.invoke('edzet:browser-extensions-open-options', String(id ?? '')),
  onBrowserExtensionsChanged: (cb: (items: BrowserExtensionRecord[]) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, items: BrowserExtensionRecord[]) => {
      cb(Array.isArray(items) ? items : []);
    };
    ipcRenderer.on('edzet:browser-extensions-changed', handler);
    return () => {
      ipcRenderer.off('edzet:browser-extensions-changed', handler);
    };
  },
  openBrowserExtensionPopup: (extensionId: string): Promise<ExtensionPopupState> =>
    ipcRenderer.invoke('edzet:browser-extension-popup-open', String(extensionId ?? '')),
  setBrowserExtensionPopupBounds: (rect: {
    x: number;
    y: number;
    width: number;
    height: number;
  }): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-extension-popup-bounds', rect),
  closeBrowserExtensionPopup: (): Promise<{ ok: boolean }> =>
    ipcRenderer.invoke('edzet:browser-extension-popup-close'),
  getBrowserExtensionPopupState: (): Promise<ExtensionPopupState> =>
    ipcRenderer.invoke('edzet:browser-extension-popup-state'),
  onBrowserExtensionPopupChanged: (cb: (state: ExtensionPopupState) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, state: ExtensionPopupState) => {
      cb(state && typeof state === 'object' ? state : { open: false });
    };
    ipcRenderer.on('edzet:browser-extension-popup-changed', handler);
    return () => {
      ipcRenderer.off('edzet:browser-extension-popup-changed', handler);
    };
  },
  updateBrowserBubblesOverlay: (state: BrowserBubblesOverlayState): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-bubbles-state', state),
  setBrowserBubblesOverlayBounds: (rect: ViewportRect): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-bubbles-bounds', rect),
  browserBubblesOverlayReady: (): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-bubbles-ready'),
  sendBrowserBubblesAction: (action: BrowserBubblesOverlayAction): Promise<void> =>
    ipcRenderer.invoke('edzet:browser-bubbles-action', action),
  onBrowserBubblesState: (cb: (state: BrowserBubblesOverlayState) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, state: BrowserBubblesOverlayState) => {
      if (state && typeof state === 'object') {
        cb(state);
      }
    };
    ipcRenderer.on('edzet:browser-bubbles-state', handler);
    return () => {
      ipcRenderer.off('edzet:browser-bubbles-state', handler);
    };
  },
  onBrowserBubblesAction: (cb: (action: BrowserBubblesOverlayAction) => void): (() => void) => {
    const handler = (_event: Electron.IpcRendererEvent, action: BrowserBubblesOverlayAction) => {
      if (action && typeof action === 'object') {
        cb(action);
      }
    };
    ipcRenderer.on('edzet:browser-bubbles-action', handler);
    return () => {
      ipcRenderer.off('edzet:browser-bubbles-action', handler);
    };
  },
};

contextBridge.exposeInMainWorld('__edzetElectron', bridge);
