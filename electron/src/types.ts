export interface CoreHandshake {
  url: string;
  shellWs: string;
  shellToken: string;
}

export interface RpcError {
  code?: string;
  message: string;
}

export interface RpcMessage {
  id?: string;
  method?: string;
  params?: unknown;
  result?: unknown;
  error?: RpcError | string;
}

export interface ViewportRect {
  x: number;
  y: number;
  width: number;
  height: number;
  deviceScaleFactor?: number;
}

export interface ViewportSetting {
  preset?: string;
  width?: number;
  height?: number;
  deviceScaleFactor?: number;
  mobile?: boolean;
}

export type Appearance = 'system' | 'light' | 'dark';

export type NavStatus = 'idle' | 'loading' | 'loaded' | 'error';

export type TabEventKind =
  | 'navigated'
  | 'title'
  | 'favicon'
  | 'status'
  | 'dialog'
  | 'find'
  | 'closed'
  | 'error'
  | 'diagnostic';

export interface FindResult {
  count: number;
  activeMatch: number;
  final: boolean;
}

export interface DialogState {
  open: boolean;
  type?: string;
  message?: string;
  defaultPrompt?: string;
  url?: string;
}

export interface TabEvent {
  kind: TabEventKind;
  tabId: string;
  engine: 'chromium';
  instanceToken?: string;
  url?: string;
  title?: string;
  faviconUrl?: string;
  status?: NavStatus;
  canGoBack?: boolean;
  canGoForward?: boolean;
  dialog?: DialogState;
  find?: FindResult;
  error?: string;
}

export interface PopupRequest {
  parentTabId: string;
  engine: 'chromium';
  instanceToken?: string;
  url: string;
  background: boolean;
  isOAuth: boolean;
  preserveOpener: boolean;
}

export interface OpenTabParams {
  tabId: string;
  instanceToken?: string;
  profileDir?: string;
  url?: string;
  zoom?: number;
  appearance?: Appearance;
  viewport?: ViewportSetting;
  bounds?: ViewportRect;
  visible?: boolean;
}

export interface TabStateResponse {
  id: string;
  tabId: string;
  url: string;
  title: string;
  faviconUrl?: string;
  status: NavStatus;
  canGoBack: boolean;
  canGoForward: boolean;
  zoom: number;
  muted: boolean;
  appearance: Appearance;
  viewport: ViewportSetting;
  bounds?: ViewportRect;
  visible: boolean;
  engine: 'chromium';
  devToolsEndpoint?: string;
  endpoint?: string;
}

export interface FileFilterParam {
  name?: string;
  displayName?: string;
  extensions?: string[];
  pattern?: string;
}

export interface OpenFileDialogParams {
  title?: string;
  defaultPath?: string;
  defaultDirectory?: string;
  buttonLabel?: string;
  canChooseFiles?: boolean;
  canChooseDirectories?: boolean;
  canCreateDirectories?: boolean;
  allowMultiple?: boolean;
  allowsMultipleSelection?: boolean;
  multiSelections?: boolean;
  showHiddenFiles?: boolean;
  filters?: FileFilterParam[];
}

export interface SaveFileDialogParams {
  title?: string;
  defaultPath?: string;
  defaultDirectory?: string;
  filename?: string;
  buttonLabel?: string;
  canCreateDirectories?: boolean;
  filters?: FileFilterParam[];
}
