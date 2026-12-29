// Wire format shared with internal/recorder/types.go.

export interface Capabilities {
  supported: boolean
  platform: string
  osVersion?: string
  reason?: string
  supportsDesktopAudio: boolean
  supportsMicrophone: boolean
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
}

export interface StartOptions {
  title?: string
  fps?: 30 | 60
  codec?: string
  desktopAudio: boolean
  desktopAudioScope?: 'edzet' | 'all'
  microphone: boolean
}

export interface RecorderState {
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

export interface TakeDetail {
  meta: TakeMeta
  markers: Marker[]
  cuts: CutsSpec
  previewUrl?: string
}

export interface Marker {
  seq: number
  tMs: number
  src: 'fe' | 'go'
  type: string
  zone?: 'workspace' | 'chat' | 'sidebar'
  rect?: number[]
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

export interface CanvasSpec {
  aspectRatio: '16:9' | '9:16' | '1:1' | '4:3'
  verticalFraming?: 'auto-follow' | 'fit'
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
}

export interface CameraKeyframe {
  srcTimeMs: number
  zoom: number
  cx: number
  cy: number
  easeMs: number
}

export interface CutsSpec {
  schemaVersion: number
  takeId: string
  canvas: CanvasSpec
  audio: AudioMixSpec
  segments: CutSegment[]
  camera: CameraKeyframe[]
}

export interface AutoTrimOptions {
  preset?: string
  cutIdleMs?: number
  speedTyping?: number
  speedAiThinking?: number
  regenerateCamera?: boolean
}

export interface ExportRequest {
  takeId: string
  outputPath?: string
  aspectRatio?: '16:9' | '9:16' | '1:1' | '4:3'
  quality?: string
  fps?: number
}

export interface ExportJob {
  jobId: string
  takeId: string
  status: 'running' | 'done' | 'failed' | 'cancelled'
  progress: number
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
