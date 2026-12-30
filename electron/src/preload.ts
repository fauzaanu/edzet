import { contextBridge, ipcRenderer } from 'electron';
import type {
  BrowserViewportPreset,
  DetachedPanelChangePayload,
  DockPanelBackResponse,
  OpenDetachedPanelResponse,
  SetBrowserViewportPresetResponse,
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
};

contextBridge.exposeInMainWorld('__edzetElectron', bridge);
