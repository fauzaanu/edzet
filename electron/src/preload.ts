import { contextBridge, ipcRenderer } from 'electron';

export interface EdzetElectronBridge {
  platform: NodeJS.Platform;
  clipboardWriteText: (text: string) => Promise<void>;
  clipboardReadText: () => Promise<string>;
  openExternal: (url: string) => Promise<void>;
}

const bridge: EdzetElectronBridge = {
  platform: process.platform,
  clipboardWriteText: (text: string): Promise<void> =>
    ipcRenderer.invoke('edzet:clipboard-write', String(text ?? '')),
  clipboardReadText: (): Promise<string> =>
    ipcRenderer.invoke('edzet:clipboard-read'),
  openExternal: (url: string): Promise<void> =>
    ipcRenderer.invoke('edzet:open-external', String(url ?? '')),
};

contextBridge.exposeInMainWorld('__edzetElectron', bridge);
