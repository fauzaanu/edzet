export interface CoreHandshake {
  url: string;
  shellWs: string;
  shellToken: string;
  coreCapability?: string;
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

export type RecorderMediaStatus = 'granted' | 'denied' | 'not_determined' | 'unknown';

export interface RecorderPermissionResponse {
  screen: RecorderMediaStatus;
  microphone: RecorderMediaStatus;
  platform: NodeJS.Platform | string;
  needsRelaunch?: boolean;
  hint?: string;
}

export interface RecorderRequestPermissionsParams {
  screen?: boolean;
  microphone?: boolean;
}

export interface RecorderOpenSettingsParams {
  pane?: 'screen' | 'microphone';
}

export interface RecorderTargetWindowResponse {
  windowId: number;
  pid: number;
  scaleFactor: number;
}

export type RecorderTrayStatus = 'idle' | 'recording' | 'paused' | 'processing' | 'finalizing';

export interface RecorderTrayUpdateParams {
  status?: RecorderTrayStatus | string;
  state?: RecorderTrayStatus | string;
  elapsedMs?: number;
  markerCount?: number;
}

export type RecorderTrayAction = 'pause' | 'resume' | 'marker' | 'stop' | 'cancel';

export interface CdpAttachParams {
  tabId: string;
}

export interface CdpDetachParams {
  tabId: string;
}

export interface CdpSendCommandParams {
  tabId: string;
  method: string;
  params?: Record<string, unknown>;
  sessionId?: string;
}

export interface CdpCommandError {
  code: number;
  message: string;
  data?: string;
}

export interface CdpEventNotification {
  tabId: string;
  method: string;
  params?: unknown;
  sessionId?: string;
}

export interface CdpDetachedNotification {
  tabId: string;
  reason: string;
}

export interface PrintHtmlParams {
  html?: string;
}

export interface PrintHtmlResult {
  ok: boolean;
  canceled?: boolean;
  headless?: boolean;
}

export interface DefaultBrowserStatusResponse {
  isDefault: boolean;
  supported: boolean;
  platform: NodeJS.Platform | string;
}

export interface SetAsDefaultBrowserResponse {
  isDefault: boolean;
  openedSettings: boolean;
}

export interface DetachedPanelChangePayload {
  panelId: string;
  action: 'opened' | 'closed' | 'docked-back';
  detachedPanels: string[];
}

export interface OpenDetachedPanelParams {
  panelId: string;
  title?: string;
}

export interface OpenDetachedPanelResponse {
  ok: boolean;
  panelId: string;
  focused: boolean;
  detachedPanels: string[];
}

export interface DockPanelBackResponse {
  ok: boolean;
  panelId: string;
  detachedPanels: string[];
}

export type BrowserViewportPreset = 'desktop' | 'tablet' | 'mobile';

export interface SetBrowserViewportPresetResponse {
  ok: boolean;
  preset: BrowserViewportPreset;
}

export type BrowserExtensionSource = 'webstore' | 'crx' | 'unpacked';

export interface BrowserExtensionRecord {
  id: string;
  runtimeId: string;
  name: string;
  version: string;
  description: string;
  iconDataUrl?: string;
  path: string;
  source: BrowserExtensionSource;
  storeUrl?: string;
  enabled: boolean;
  allowAiChat: boolean;
  defaultPopup?: string;
  sidePanelPath?: string;
  sidePanelHydrated?: boolean;
  optionsPage?: string;
  installedAt: string;
}

export interface BrowserExtensionSummary {
  id: string;
  name: string;
  version: string;
  description: string;
  enabled: boolean;
  allowAiChat: boolean;
  hasPopup: boolean;
  hasSidePanel: boolean;
  hasOptions: boolean;
}

export interface ExtensionPopupState {
  open: boolean;
  tabId?: string;
  extensionId?: string;
  name?: string;
  title?: string;
  iconDataUrl?: string;
  url?: string;
}

export interface AiExtensionPopupState {
  open: boolean;
  tabId?: string;
  extensionId?: string;
  name?: string;
  title?: string;
  url?: string;
  allowAiChat?: boolean;
}

export interface TriggerBrowserExtensionOptions {
  openInTab?: boolean;
}

export interface TriggerBrowserExtensionResult {
  ok: boolean;
  id: string;
  name: string;
  action: 'opened_popup' | 'opened_options' | 'triggered';
  url?: string;
  title?: string;
  tabId?: string;
  popupOpen?: boolean;
  popup?: ExtensionPopupState;
}

export interface RemoveBrowserExtensionResult {
  ok: boolean;
  id: string;
}

export interface OpenBrowserExtensionOptionsResult {
  ok: boolean;
  url?: string;
  tabId?: string;
}

export interface BrowserBubblesOverlayNode {
  id: string;
  parentId?: string | null;
  depth: number;
  title: string;
  url: string;
  faviconUrl?: string;
  childCount: number;
  collapsed: boolean;
  active: boolean;
}

export interface BrowserBubblesOverlayState {
  visible: boolean;
  compact: boolean;
  viewportRect: ViewportRect;
  activeNodeId: string | null;
  activeTabId: string | null;
  canSavePage: boolean;
  visibleItems: BrowserBubblesOverlayNode[];
  flatItems: BrowserBubblesOverlayNode[];
  theme: string;
  accentLight: string;
  accentDark: string;
  accentFill: string;
  uiFont: string;
}

export interface ClipboardWriteImageResult {
  ok: boolean;
  error?: string;
}

export interface WindowTitleBarOverlayOptions {
  color: string;
  symbolColor: string;
  height?: number;
}

export interface BrowserBubblesOverlayAction {
  type:
    | 'switch'
    | 'toggleCollapse'
    | 'expandAncestors'
    | 'addBranch'
    | 'closeNode'
    | 'extractNode'
    | 'togglePanel';
  nodeId?: string;
}
