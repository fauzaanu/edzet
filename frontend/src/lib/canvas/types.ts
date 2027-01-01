/**
 * Core TypeScript types and theme-aware palettes for the Edzet Canvas engine.
 * Strictly aligned with CONTRACT.md (Issue #128, Schema Version 1).
 * Pure module: zero Svelte or DOM dependencies.
 */

export const CURRENT_SCHEMA_VERSION = 1
export const MAX_CANVAS_BYTES = 32 * 1024 * 1024
export const COORD_MIN = -1e6
export const COORD_MAX = 1e6
export const DEFAULT_GRID_SIZE = 24
export const DEFAULT_STROKE_PRESSURE = 0.5
export const MIN_OBJECT_WIDTH = 24
export const MIN_OBJECT_HEIGHT = 24

export interface Point {
  x: number
  y: number
}

export interface Rect {
  x: number
  y: number
  width: number
  height: number
}

/**
 * Viewport camera state (local per board & per device, never persisted in `.edzet`).
 * `(x, y)` is the world coordinate mapped to viewport `(0, 0)`.
 * `screen = (world - camera) * zoom`, `world = screen / zoom + camera`.
 */
export interface CameraState {
  x: number
  y: number
  zoom: number
}

export type ToolKind =
  | 'select'
  | 'hand'
  | 'pen'
  | 'eraser'
  | 'text'
  | 'note'
  | 'shape'
  | 'connector'
  | 'frame'

export type HandleKind = 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w'

export type TextDir = 'auto' | 'ltr' | 'rtl'
export type NoteColor = 'yellow' | 'blue' | 'green' | 'pink' | 'purple' | 'neutral'
export type ShapePaletteKey = 'blue' | 'amber' | 'mint' | 'lavender' | 'coral' | 'neutral'
export type ShapeKind = 'rectangle' | 'rounded' | 'pill' | 'ellipse' | 'diamond' | 'triangle'
export type ConnectorRouting = 'straight' | 'curved' | 'elbow'
export type ArrowHead = 'none' | 'arrow' | 'dot'
export type ConnectorSide = 'top' | 'right' | 'bottom' | 'left' | 'auto'
export type DashStyle = 'solid' | 'dashed' | 'dotted'
export type TextAlign = 'start' | 'center' | 'end'
export type FontFamily = 'sans' | 'serif' | 'mono' | 'hand'
export type BackgroundKind = 'dots' | 'grid' | 'plain'
export type BackgroundStyle = 'cover' | 'ratio' | 'repeat'
export type CardKind = 'design' | 'document' | 'presentation' | 'spreadsheet' | 'media' | 'url' | 'browser' | (string & {})
export type KnownObjectType = 'stroke' | 'text' | 'note' | 'shape' | 'frame' | 'connector' | 'card'

// Explicit colors, including legacy default hex values, stay fixed across themes.
export const AUTO_INK = 'auto'
export function resolveInk(color: string | undefined, theme: CanvasTheme): string {
  return !color || color === AUTO_INK ? theme.ink : color
}

export interface CanvasStyle {
  strokeColor?: string
  fillColor?: string
  textColor?: string
  strokeWidth?: number
  opacity?: number
  fontSize?: number
  fontFamily?: FontFamily | string
  textAlign?: TextAlign
  cornerRadius?: number
  dash?: DashStyle
  noteColor?: NoteColor | string
  extra?: Record<string, unknown>
}

export interface CanvasObjectBase {
  id: string
  type: string
  x: number
  y: number
  width: number
  height: number
  rotation?: number
  locked?: boolean
  frameId?: string
  parentId?: string
  style?: CanvasStyle
  extra?: Record<string, unknown>
}

/** Stroke sample: [dx, dy, pressure] relative to (obj.x, obj.y), pressure in 0..1. */
export type StrokePoint = [dx: number, dy: number, pressure: number]

export interface StrokeObject extends CanvasObjectBase {
  type: 'stroke'
  points: StrokePoint[]
}

export interface TextObject extends CanvasObjectBase {
  type: 'text'
  text: string
  dir?: TextDir
}

export interface NoteObject extends CanvasObjectBase {
  type: 'note'
  text: string
  dir?: TextDir
}

export interface ShapeObject extends CanvasObjectBase {
  type: 'shape'
  shape: ShapeKind
  label?: string
  dir?: TextDir
}

export interface FrameObject extends CanvasObjectBase {
  type: 'frame'
  title: string
  dir?: TextDir
  background?: string
  backgroundStyle?: BackgroundStyle
}

export interface ConnectorEnd {
  x: number
  y: number
  objectId?: string
  side?: ConnectorSide
  anchorX?: number
  anchorY?: number
  extra?: Record<string, unknown>
}

export interface ConnectorObject extends CanvasObjectBase {
  type: 'connector'
  from: ConnectorEnd
  to: ConnectorEnd
  label?: string
  dir?: TextDir
  routing?: ConnectorRouting
  startArrow?: ArrowHead
  endArrow?: ArrowHead
}

export interface CardTarget {
  mode?: 'cover' | 'slide' | 'start' | 'heading' | 'range' | 'chart' | string
  slideId?: string
  slideTitle?: string
  headingSlug?: string
  headingText?: string
  sheetName?: string
  rangeRef?: string
  chartId?: string
  mediaKind?: 'image' | 'audio' | 'video' | string
  poster?: string
  browserDocId?: string
  trailNodeId?: string
  annotationId?: string
  faviconUrl?: string
  snapshotAsset?: string
  capturedAt?: string
  excerpt?: string
  anchorColor?: string
  selector?: string
  elementLabel?: string
  lockAspectRatio?: boolean
  extra?: Record<string, unknown>
}

export interface CardObject extends CanvasObjectBase {
  type: 'card'
  cardKind: CardKind
  docId?: string
  asset?: string
  url?: string
  title: string
  description?: string
  target?: CardTarget
}

/**
 * Forward-compatible container for unrecognized object types encountered in a
 * v1 file so they survive round-trips intact without breaking strict narrowing.
 */
export interface UnknownCanvasObject extends CanvasObjectBase {
  type: 'unknown'
  unknownType: string
}

export type CanvasObject =
  | StrokeObject
  | TextObject
  | NoteObject
  | ShapeObject
  | FrameObject
  | ConnectorObject
  | CardObject
  | UnknownCanvasObject

export interface CanvasMeta {
  background?: BackgroundKind
  gridSize?: number
  extra?: Record<string, unknown>
}

export interface CanvasScene {
  version: number
  objects: CanvasObject[]
  meta: CanvasMeta
  extra?: Record<string, unknown>
}

export type ReadOnlyReason = '' | 'newer_version' | 'corrupt'

export type CanvasParseResult =
  | { scene: CanvasScene; readOnly: boolean; readOnlyReason: '' | 'newer_version'; corrupt: false; rawBody: string; errorMessage?: string }
  | { scene: null; readOnly: true; readOnlyReason: 'corrupt'; corrupt: true; rawBody: string; errorMessage: string }

export type CardPreviewStatus = 'ok' | 'missing_source' | 'missing_target' | 'unavailable' | 'loading'

export interface PresentationCardPreview {
  kind?: 'presentation'
  slideCount: number
  resolvedSlideId?: string
  slideIndex?: number
  slideTitle?: string
  thumbnailDataUrl?: string
  deckSubset?: unknown
  slides?: { id: string; index: number; title: string; layout?: string }[]
}

export interface DocumentCardPreview {
  kind?: 'document'
  title: string
  heading?: string
  excerpt?: string
  direction?: 'ltr' | 'rtl'
  ambiguousHeadings?: boolean
  headings?: { slug: string; text: string; level: number; line: number }[]
}

export interface SpreadsheetCellPreview {
  display: string
  formula?: boolean
  numeric?: boolean
}

export interface SpreadsheetChartOptionPreview {
  id: string
  sheetName: string
  type: string
  range: string
  title?: string
}

export interface SpreadsheetChartDataPreview {
  chartId: string
  type: 'bar' | 'line' | 'pie'
  title?: string
  rangeRef: string
  sheetName: string
  labels: string[]
  series: { name: string; values: number[] }[]
  rtl?: boolean
}

export interface SpreadsheetCardPreview {
  kind?: 'spreadsheet'
  sheetName: string
  rangeRef: string
  colLabels: string[]
  rowLabels: string[]
  cells: SpreadsheetCellPreview[][]
  rtl?: boolean
  truncated?: boolean
  sheetNames?: string[]
  charts?: SpreadsheetChartOptionPreview[]
  chart?: SpreadsheetChartDataPreview
}

export interface MediaCardPreview {
  kind?: 'media'
  mediaKind: 'image' | 'audio' | 'video'
  filename: string
  asset: string
  mediaUrl?: string
  posterUrl?: string
  sizeBytes?: number
  durationSec?: number
}

export interface UrlCardPreview {
  kind?: 'url'
  url: string
  host: string
  browserDocId?: string
  trailNodeId?: string
  annotationId?: string
  faviconUrl?: string
  snapshotAsset?: string
  snapshotUrl?: string
  capturedAt?: string
  excerpt?: string
  anchorColor?: string
}

export interface BrowserCardPreview {
  kind?: 'browser'
  url?: string
  host?: string
  browserDocId?: string
  trailNodeId?: string
  trailTitle?: string
  annotationId?: string
  faviconUrl?: string
  snapshotAsset?: string
  snapshotUrl?: string
  capturedAt?: string
  excerpt?: string
  anchorColor?: string
  nodeCount?: number
  annotationCount?: number
  nodes?: { id: string; title: string; url: string; active?: boolean }[]
}

export interface CardPreview {
  objectId?: string
  status: CardPreviewStatus
  cardKind?: CardKind
  title?: string
  subtitle?: string
  errorMessage?: string
  presentation?: PresentationCardPreview
  document?: DocumentCardPreview
  spreadsheet?: SpreadsheetCardPreview
  media?: MediaCardPreview
  url?: UrlCardPreview
  browser?: BrowserCardPreview
}

export type CanvasOp =
  | { op: 'add_object'; object: CanvasObject; index?: number }
  | { op: 'update_object'; id: string; patch: Partial<CanvasObject> }
  | { op: 'move_objects'; ids: string[]; dx: number; dy: number }
  | { op: 'delete_objects'; ids: string[] }
  | { op: 'reorder_objects'; ids: string[]; action: 'front' | 'back' | 'forward' | 'backward' }
  | { op: 'connect'; connector: ConnectorObject }
  | { op: 'add_card'; card: CardObject }
  | { op: 'update_meta'; meta: Partial<CanvasMeta> }

export interface SwatchColors {
  fill: string
  border: string
  text: string
}

export interface ThemeSwatch {
  light: SwatchColors
  dark: SwatchColors
}

/**
 * Sticky note palette matching the warm butter-yellow note and soft pastel
 * family from `mockup-whiteboard.png`, with calibrated dark-mode equivalents.
 */
export const NOTE_PALETTE: Readonly<Record<NoteColor, ThemeSwatch>> = {
  yellow: {
    light: { fill: '#fef09b', border: '#e5d167', text: '#1f2328' },
    dark: { fill: '#4c431f', border: '#7b6c30', text: '#f8f3d8' },
  },
  blue: {
    light: { fill: '#dbeafe', border: '#93c5fd', text: '#162447' },
    dark: { fill: '#1e3352', border: '#3e68a3', text: '#e3efff' },
  },
  green: {
    light: { fill: '#d6f5e6', border: '#74cfa4', text: '#153427' },
    dark: { fill: '#1b3d30', border: '#387a60', text: '#defce9' },
  },
  pink: {
    light: { fill: '#fce5f1', border: '#f4a7cd', text: '#4a1831' },
    dark: { fill: '#482237', border: '#8b4168', text: '#fce7f3' },
  },
  purple: {
    light: { fill: '#efe3fb', border: '#c4a7e7', text: '#2e1a47' },
    dark: { fill: '#35244a', border: '#6f5099', text: '#f3e8ff' },
  },
  neutral: {
    light: { fill: '#f3f4f6', border: '#d1d5db', text: '#1f2328' },
    dark: { fill: '#2c3038', border: '#4e5665', text: '#eff1f5' },
  },
}

/**
 * Soft pastel shape fills and crisp borders matching `mockup-whiteboard.png`
 * (blue pill, warm amber diamond, mint & lavender rounded boxes).
 */
export const SHAPE_PALETTE: Readonly<Record<ShapePaletteKey, ThemeSwatch>> = {
  blue: {
    light: { fill: '#e6effe', border: '#5a7bb5', text: '#1b1d21' },
    dark: { fill: '#1f2f49', border: '#82a7e0', text: '#eff1f5' },
  },
  amber: {
    light: { fill: '#fbf0cf', border: '#c49a3a', text: '#1b1d21' },
    dark: { fill: '#40341a', border: '#e0bc5f', text: '#eff1f5' },
  },
  mint: {
    light: { fill: '#d7f1e6', border: '#4f8e73', text: '#1b1d21' },
    dark: { fill: '#1b392e', border: '#6db998', text: '#eff1f5' },
  },
  lavender: {
    light: { fill: '#efe3fb', border: '#9575bd', text: '#1b1d21' },
    dark: { fill: '#332447', border: '#b697dc', text: '#eff1f5' },
  },
  coral: {
    light: { fill: '#fde8e4', border: '#c76859', text: '#1b1d21' },
    dark: { fill: '#432520', border: '#e38f81', text: '#eff1f5' },
  },
  neutral: {
    light: { fill: '#f4f6f9', border: '#64748b', text: '#1b1d21' },
    dark: { fill: '#262b34', border: '#94a3b8', text: '#eff1f5' },
  },
}

export interface CanvasTheme {
  dark: boolean
  background: string
  dotColor: string
  gridLineColor: string
  ink: string
  muted: string
  quiet: string
  accent: string
  accentSolid: string
  accentTint: string
  selectionFill: string
  cardFill: string
  cardHeaderFill: string
  cardBorder: string
  cardShadow: string
  noteShadow: string
  frameFill: string
  frameBorder: string
  frameHeaderFill: string
  connectorDefault: string
  handleFill: string
  uiFont: string
  writingFont: string
  monoFont: string
  handFont: string
}

export const LIGHT_CANVAS_THEME: CanvasTheme = {
  dark: false,
  background: '#fafbfc',
  dotColor: 'rgba(100, 116, 139, 0.28)',
  gridLineColor: 'rgba(16, 24, 40, 0.06)',
  ink: '#1b1d21',
  muted: '#505764',
  quiet: '#717988',
  accent: '#065a3e',
  accentSolid: '#087450',
  accentTint: 'rgba(8, 116, 80, 0.12)',
  selectionFill: 'rgba(8, 116, 80, 0.10)',
  cardFill: '#ffffff',
  cardHeaderFill: '#fcfcfd',
  cardBorder: 'rgba(16, 24, 40, 0.13)',
  cardShadow: 'rgba(16, 24, 40, 0.09)',
  noteShadow: 'rgba(16, 24, 40, 0.13)',
  frameFill: 'rgba(238, 240, 244, 0.45)',
  frameBorder: 'rgba(16, 24, 40, 0.18)',
  frameHeaderFill: 'rgba(238, 240, 244, 0.85)',
  connectorDefault: '#64748b',
  handleFill: '#ffffff',
  uiFont: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", "Segoe UI", system-ui, "MV Faseyha", "Faruma", "Noto Sans Thaana", sans-serif',
  writingFont: 'Georgia, "Iowan Old Style", "MV Faseyha", "Faruma", "Noto Sans Thaana", serif',
  monoFont: 'ui-monospace, "SF Mono", Menlo, Consolas, monospace',
  handFont: '"Comic Neue", "Marker Felt", "Segoe Print", "Bradley Hand", "MV Faseyha", "Noto Sans Thaana", cursive, sans-serif',
}

export const DARK_CANVAS_THEME: CanvasTheme = {
  dark: true,
  background: '#17191d',
  dotColor: 'rgba(182, 189, 201, 0.22)',
  gridLineColor: 'rgba(232, 238, 255, 0.06)',
  ink: '#eff1f5',
  muted: '#b6bdc9',
  quiet: '#939cab',
  accent: '#3ee882',
  accentSolid: '#3ee882',
  accentTint: 'rgba(62, 232, 130, 0.16)',
  selectionFill: 'rgba(62, 232, 130, 0.14)',
  cardFill: '#22252b',
  cardHeaderFill: '#272b32',
  cardBorder: 'rgba(232, 238, 255, 0.14)',
  cardShadow: 'rgba(0, 0, 0, 0.36)',
  noteShadow: 'rgba(0, 0, 0, 0.38)',
  frameFill: 'rgba(38, 41, 48, 0.45)',
  frameBorder: 'rgba(232, 238, 255, 0.18)',
  frameHeaderFill: 'rgba(43, 46, 53, 0.88)',
  connectorDefault: '#94a3b8',
  handleFill: '#1f2227',
  uiFont: '-apple-system, BlinkMacSystemFont, "SF Pro Text", "Inter", "Segoe UI", system-ui, "MV Faseyha", "Faruma", "Noto Sans Thaana", sans-serif',
  writingFont: 'Georgia, "Iowan Old Style", "MV Faseyha", "Faruma", "Noto Sans Thaana", serif',
  monoFont: 'ui-monospace, "SF Mono", Menlo, Consolas, monospace',
  handFont: '"Comic Neue", "Marker Felt", "Segoe Print", "Bradley Hand", "MV Faseyha", "Noto Sans Thaana", cursive, sans-serif',
}

export function resolveNoteSwatch(
  noteColor: string | undefined,
  dark: boolean,
  customFill?: string,
  customText?: string,
): SwatchColors {
  const key: NoteColor =
    noteColor && noteColor in NOTE_PALETTE ? (noteColor as NoteColor) : 'yellow'
  const base = dark ? NOTE_PALETTE[key].dark : NOTE_PALETTE[key].light
  return {
    fill: customFill || base.fill,
    border: base.border,
    text: customText || base.text,
  }
}

export function resolveShapeSwatch(
  paletteKey: ShapePaletteKey = 'blue',
  dark = false,
): SwatchColors {
  const entry = SHAPE_PALETTE[paletteKey] ?? SHAPE_PALETTE.blue
  return dark ? entry.dark : entry.light
}

/**
 * Derive a `CanvasTheme` from `.app` CSS custom properties when running in a
 * browser, falling back cleanly to `LIGHT_CANVAS_THEME` / `DARK_CANVAS_THEME`.
 *
 * Resolves modern CSS functions such as `light-dark(...)` and `color-mix(...)`
 * via a temporary hidden probe element inside `el` so Canvas2D always receives
 * concrete `rgb(...)` / `rgba(...)` / `color(...)` strings.
 */
export function resolveCanvasThemeFromElement(el: Element | null, dark: boolean): CanvasTheme {
  const fallback = dark ? DARK_CANVAS_THEME : LIGHT_CANVAS_THEME
  if (!el || typeof getComputedStyle !== 'function') return { ...fallback }
  const cs = getComputedStyle(el)

  // Probe element inherits `el`'s `color-scheme` and CSS custom properties,
  // forcing the browser to resolve `light-dark()` and `color-mix()` to concrete colors.
  let probe: HTMLSpanElement | null = null
  if (typeof document !== 'undefined' && el instanceof HTMLElement) {
    probe = document.createElement('span')
    probe.style.cssText =
      'position:fixed;inset:0;visibility:hidden;pointer-events:none;contain:strict;'
    el.appendChild(probe)
  }

  const pickColor = (name: string, def: string) => {
    const raw = cs.getPropertyValue(name).trim()
    if (!raw) return def
    if (probe) {
      probe.style.color = ''
      probe.style.color = `var(${name})`
      const resolved = getComputedStyle(probe).color.trim()
      if (resolved && !resolved.includes('light-dark(') && !resolved.includes('var(')) {
        return resolved
      }
    }
    if (raw.includes('light-dark(') || raw.includes('color-mix(') || raw.includes('var(')) {
      return def
    }
    return raw
  }

  const pickFont = (name: string, def: string) => {
    const val = cs.getPropertyValue(name).trim()
    return val || def
  }

  try {
    return {
      ...fallback,
      dark,
      background: pickColor('--canvas-bg', fallback.background),
      ink: pickColor('--ink', fallback.ink),
      muted: pickColor('--muted', fallback.muted),
      quiet: pickColor('--quiet', fallback.quiet),
      accent: pickColor('--accent', fallback.accent),
      accentSolid: pickColor('--accent-solid', fallback.accentSolid),
      accentTint: pickColor('--accent-tint', fallback.accentTint),
      selectionFill: pickColor('--selection', fallback.selectionFill),
      cardFill: pickColor('--paper', fallback.cardFill),
      cardHeaderFill: pickColor('--chrome', fallback.cardHeaderFill),
      cardBorder: pickColor('--bezel', fallback.cardBorder),
      uiFont: pickFont('--ui-font', fallback.uiFont),
      writingFont: pickFont('--writing-font', fallback.writingFont),
      monoFont: pickFont('--mono-font', fallback.monoFont),
    }
  } finally {
    probe?.remove()
  }
}
