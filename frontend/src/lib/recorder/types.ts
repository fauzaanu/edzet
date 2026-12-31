// Wire format shared with internal/recorder/types.go.

export interface Capabilities {
  supported: boolean
  platform: string
  osVersion?: string
  reason?: string
  supportsDesktopAudio: boolean
  supportsMicrophone: boolean
  ffmpegAvailable: boolean
  ffmpegVersion?: string
  exportFormats?: ExportFormat[]
  isAdHocSigned: boolean
}

export interface PermissionRequest {
  screen: boolean
  microphone: boolean
}

export interface PermissionStatus {
  granted: boolean
  screenRecording: string
  microphone: string
  isAdHocSigned: boolean
  needsRelaunch?: boolean
  hint?: string
  nativeHint?: string
}

export interface StartOptions {
  hideFloatingHud?: boolean
  title?: string
  fps?: 30 | 60
  codec?: string
  desktopAudio: boolean
  desktopAudioScope?: 'edzet' | 'all'
  microphone: boolean
}

export interface RecorderState {
  hideFloatingHud?: boolean
  state: 'idle' | 'recording' | 'paused' | 'finalizing'
  takeId?: string
  elapsedMs: number
  markerCount?: number
  desktopAudio: boolean
  desktopAudioScope?: 'edzet' | 'all'
  microphone: boolean
  warning?: string
}

export interface PauseSpan {
  startHostNs: number
  endHostNs: number
  startMediaMs: number
  endMediaMs: number
}

export interface CaptureMeta {
  width: number
  height: number
  scaleFactor: number
  fps: number
  codec: string
  desktopAudio: boolean
  desktopAudioScope?: 'edzet' | 'all'
  microphone: boolean
}

export interface ClockMeta {
  domain: string
  t0HostNs: number
  pauseSpans: PauseSpan[]
}

export interface TakeMeta {
  schemaVersion: number
  takeId: string
  title: string
  createdAt: string
  status: 'recording' | 'ready' | 'error'
  durationMediaMs: number
  capture: CaptureMeta
  clock: ClockMeta
  rawBytes: number
  markerCount: number
}

export interface TakeSummary {
  takeId: string
  title: string
  createdAt: string
  status: 'recording' | 'ready' | 'error'
  durationMediaMs: number
  width: number
  height: number
  fps: number
  desktopAudio: boolean
  desktopAudioScope?: 'edzet' | 'all'
  microphone: boolean
  rawBytes: number
  markerCount: number
}

export type AutoTrimCategoryId = 'typing' | 'ai_thinking' | 'agent_browsing' | 'agent_tools'
  | 'unfocused' | 'idle' | 'browsing' | 'activity'

export interface DetectedCategory {
  id: AutoTrimCategoryId
  label: string
  spanCount: number
  totalMs: number
  defaultAction: CutSegment['action']
  defaultSpeed: number
  hasChatScope?: boolean
  hasWorkScope?: boolean
}

export interface TakeDetail {
  categories?: DetectedCategory[]
  meta: TakeMeta
  markers: Marker[]
  cuts: CutsSpec
  previewUrl?: string
}

export type Rect = [number, number, number, number]
export type Pane = 'chat' | 'workspace' | 'extension' | 'projects'
export type FocusKind = 'composer' | 'form' | 'dialog' | 'media' | 'card' | 'page'
export type LayoutRects = Record<string, Rect>

export interface Marker {
  seq: number
  tMs: number
  src: 'fe' | 'go'
  type: string
  zone?: 'workspace' | 'chat' | 'sidebar'
  rect?: number[]
  pane?: string
  layoutRects?: LayoutRects
  targetRect?: Rect
  focusKind?: FocusKind
  x?: number
  y?: number
  runId?: string
  tool?: string
  label?: string
}

export interface MarkerInput {
  hostTimeNs?: number
  tMs?: number
  src?: 'fe' | 'go'
  type: string
  zone?: 'workspace' | 'chat' | 'sidebar'
  rect?: number[]
  pane?: string
  layoutRects?: LayoutRects
  targetRect?: Rect
  focusKind?: FocusKind
  x?: number
  y?: number
  runId?: string
  tool?: string
  label?: string
}

export interface FrameIndexEntry {
  mediaNs: number
  contentRect?: number[]
}

export interface BackgroundSpec {
  kind: 'solid' | 'gradient'
  presetId?: string
  colors: string[]
  angleDeg?: number
}

export interface BackgroundPreset {
  id: string
  name: string
  kind: 'solid' | 'gradient'
  colors: string[]
  angleDeg?: number
}

export interface OutroSpec {
  enabled: boolean
  variant?: 'emerald-bloom' | 'minimal-stamp' | 'split-reveal' | 'spotlight-glow' | 'glass-pill'
  durationMs?: number
  theme?: 'backdrop' | 'light' | 'dark'
  title?: string
  subtitle?: string
}

export type AspectRatio = '16:9' | '9:16' | '1:1' | '4:3' | 'source'

export interface CanvasSpec {
  smartHtmlFocus?: boolean
  excludeRecordingHud?: boolean
  outro?: OutroSpec | null
  aspectRatio: AspectRatio
  verticalFraming?: 'auto-follow' | 'fit' | 'pane-director' | 'split-stack'
  splitTopPane?: Pane
  splitBottomPane?: Pane
  splitRatio?: number
  directorHoldMs?: number
  background: BackgroundSpec
  paddingPct: number
  cornerRadiusPx: number
  shadow: 'none' | 'subtle' | 'elevated'
}

export interface AudioMixSpec {
  desktopVolume: number
  micVolume: number
  muteAboveSpeed: number
}

export interface CutSegment {
  id: string
  srcStartMs: number
  srcEndMs: number
  action: 'keep' | 'cut' | 'speed'
  speed: number
  reason?: string
  customCropRect?: Rect
  paneOverride?: '' | Pane | 'full' | 'split-stack'
}

export interface CameraKeyframe {
  srcTimeMs: number
  zoom: number
  cx: number
  cy: number
  easeMs: number
  focusRect?: Rect
  focusKind?: string
  cropRect?: Rect
  pane?: string
  splitTopRect?: Rect
  splitBottomRect?: Rect
}

export interface CutsSpec {
  schemaVersion: number
  takeId: string
  canvas: CanvasSpec
  audio: AudioMixSpec
  segments: CutSegment[]
  camera: CameraKeyframe[]
}

export interface TakeActivityAnalysis {
  categories?: DetectedCategory[]
  takeId: string
  staticSpans: { startMs: number; endMs: number }[]
  totalStaticMs: number
  cached: boolean
  ffmpegAvailable: boolean
}

export interface AutoTrimRule {
  action?: CutSegment['action']
  speed?: number
  minMs?: number
  bufferMs?: number
  endBufferMs?: number
  scope?: 'all' | 'chat' | 'workspace'
}

export type TrimPreset = 'punchy' | 'balanced' | 'demo' | 'tutorial' | 'tight' | 'gentle' | 'raw'

export interface AutoTrimOptions {
  preset?: TrimPreset
  categories?: Partial<Record<AutoTrimCategoryId, AutoTrimRule>>
  typing?: AutoTrimRule
  aiThinking?: AutoTrimRule
  idle?: AutoTrimRule
  unfocused?: AutoTrimRule
  useVisualStatic?: boolean
  cutIdleMs?: number
  speedTyping?: number
  speedAiThinking?: number
  regenerateCamera?: boolean
}

export type ExportFormat = 'mp4' | 'webm' | 'gif' | 'webp'
export type ExportCodec = 'h264' | 'hevc' | 'vp9' | 'gif' | 'webp'
export type Encoder = 'ffmpeg' | 'videotoolbox'

export interface ExportEstimate {
  outroDurationMs?: number
  estimatedBytes: number
  estimatedMinBytes: number
  estimatedMaxBytes: number
  outWidth: number
  outHeight: number
  fps: number
  durationMs: number
  videoKbps: number
  audioKbps: number
  encoder: Encoder
  format: ExportFormat
  codec: ExportCodec
  rawBytes: number
}

export type ExportProfile = 'studio' | 'balanced' | 'web' | 'compact' | 'tiny' | 'custom'

export interface ExportRequest {
  takeId: string
  outputPath?: string
  aspectRatio?: AspectRatio
  format?: ExportFormat
  codec?: ExportCodec
  exportProfile?: ExportProfile
  quality?: 'tiny' | 'balanced' | 'standard' | 'high' | 'custom' | 'target_size'
  crf?: number
  targetSizeMb?: number
  resolution?: 'original' | 'source' | '1080p' | '720p'
  encoder?: 'auto' | Encoder
  fps?: number
  endCard?: OutroSpec | null
  includeAudio?: boolean
}

export interface ExtractFrameRequest {
  takeId?: string
  sourcePath?: string
  atMs?: number | 'end'
  outputPath?: string
}

export interface FrameExtractResult {
  outputPath: string
  width: number
  height: number
  bytes: number
  atMs: number
}

export interface ExportJob {
  jobId: string
  takeId: string
  status: 'running' | 'done' | 'failed' | 'cancelled'
  progress: number
  stage?: 'compositing' | 'encoding' | 'done'
  outputBytes?: number
  rawBytes?: number
  encoder?: Encoder
  outputPath?: string
  error?: string
}

export type ExportProgressEvent = ExportJob

export const BACKGROUND_PRESETS: BackgroundPreset[] = [
  { id: 'twilight', name: 'Twilight', kind: 'gradient', colors: ['#0f172a', '#1e3a5f', '#0d9488'], angleDeg: 135 },
  { id: 'sunset-coral', name: 'Sunset Coral', kind: 'gradient', colors: ['#4c1d95', '#be185d', '#fb923c'], angleDeg: 135 },
  { id: 'emerald-mist', name: 'Emerald Mist', kind: 'gradient', colors: ['#064e3b', '#047857', '#6ee7b7'], angleDeg: 140 },
  { id: 'obsidian-slate', name: 'Obsidian Slate', kind: 'gradient', colors: ['#09090b', '#18181b', '#3f3f46'], angleDeg: 150 },
  { id: 'warm-linen', name: 'Warm Linen', kind: 'gradient', colors: ['#f5f0e6', '#e7dccb', '#d6c5ad'], angleDeg: 135 },
  { id: 'ocean-glass', name: 'Ocean Glass', kind: 'gradient', colors: ['#0c4a6e', '#0284c7', '#38bdf8'], angleDeg: 135 },
  { id: 'midnight-violet', name: 'Midnight Violet', kind: 'gradient', colors: ['#1e1b4b', '#4c1d95', '#7c3aed'], angleDeg: 130 },
  { id: 'solid-dark', name: 'Solid Dark', kind: 'solid', colors: ['#111318'], angleDeg: 0 },
  { id: 'solid-light', name: 'Solid Light', kind: 'solid', colors: ['#f4f4f6'], angleDeg: 0 },
]
