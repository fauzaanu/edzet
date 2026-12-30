import { contextBridge, ipcRenderer } from 'electron';
import type {
  BrowserExtensionRecord,
  BrowserViewportPreset,
  DetachedPanelChangePayload,
  DockPanelBackResponse,
  OpenBrowserExtensionOptionsResult,
  OpenDetachedPanelResponse,
  RemoveBrowserExtensionResult,
  SetBrowserViewportPresetResponse,
  TriggerBrowserExtensionResult,
} from './types';

export interface EdzetElectronBridge {
  platform: NodeJS.Platform;
  clipboardWriteText: (text: string) => Promise<void>;
  clipboardReadText: () => Promise<string>;
  openExternal: (url: string) => Promise<void>;
  openDetachedPanel: (panelId: string, title?: string) => Promise<OpenDetachedPanelResponse>;
  dockPanelBack: (panelId: string) => Promise<DockPanelBackResponse>;
  listDetachedPanels: () => Promise<string[]>;
  onDetachedPanelChanged: (listener: (payload: DetachedPanelChangePayload) => void) => () => void;
  setBrowserViewportPreset: (
    preset: BrowserViewportPreset,
  ) => Promise<SetBrowserViewportPresetResponse>;
  listBrowserExtensions: () => Promise<BrowserExtensionRecord[]>;
  installBrowserExtensionFromStore: (idOrUrl: string) => Promise<BrowserExtensionRecord>;
  installBrowserExtensionUnpacked: () => Promise<BrowserExtensionRecord | null>;
  installBrowserExtensionCrx: () => Promise<BrowserExtensionRecord | null>;
  setBrowserExtensionEnabled: (id: string, enabled: boolean) => Promise<BrowserExtensionRecord>;
  setBrowserExtensionAllowAiChat: (id: string, allow: boolean) => Promise<BrowserExtensionRecord>;
  removeBrowserExtension: (id: string) => Promise<RemoveBrowserExtensionResult>;
  triggerBrowserExtension: (id: string) => Promise<TriggerBrowserExtensionResult>;
  openBrowserExtensionOptions: (id: string) => Promise<OpenBrowserExtensionOptionsResult>;
  onBrowserExtensionsChanged: (cb: (items: BrowserExtensionRecord[]) => void) => () => void;
}

const bridge: EdzetElectronBridge = {
  platform: process.platform,
  clipboardWriteText: (text: string): Promise<void> =>
    ipcRenderer.invoke('edzet:clipboard-write', String(text ?? '')),
  clipboardReadText: (): Promise<string> =>
    ipcRenderer.invoke('edzet:clipboard-read'),
  openExternal: (url: string): Promise<void> =>
    ipcRenderer.invoke('edzet:open-external', String(url ?? '')),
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
  triggerBrowserExtension: (id: string): Promise<TriggerBrowserExtensionResult> =>
    ipcRenderer.invoke('edzet:browser-extensions-trigger', String(id ?? '')),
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
};

contextBridge.exposeInMainWorld('__edzetElectron', bridge);
