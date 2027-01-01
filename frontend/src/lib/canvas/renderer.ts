/**
 * Pure Canvas2D viewport renderer for Edzet Canvas.
 * Renders adaptive dot/line grids, frames, shapes, sticky notes, text,
 * pressure-sensitive variable-width ink strokes, straight/curved/elbow
 * connectors, linked card shells & distant LOD, and transient overlays.
 * Supports light/dark themes and bidirectional English LTR + Dhivehi Thaana RTL.
 * Zero Svelte or DOM dependencies.
 */

import type {
  CameraState,
  CanvasObject,
  CanvasScene,
  CanvasTheme,
  CardObject,
  CardPreview,
  ConnectorEnd,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  FrameObject,
  HandleKind,
  NoteObject,
  Point,
  Rect,
  ShapeObject,
  StrokeObject,
  StrokePoint,
  TextDir,
  TextObject,
  ToolKind,
} from './types'

const DEG_TO_RAD = Math.PI / 180
const DEFAULT_LOD_ZOOM = 0.35

function polylineArcMidpoint(pts: readonly Point[]): Point {
  if (pts.length === 0) return { x: 0, y: 0 }
  if (pts.length === 1) return pts[0]
  let total = 0
  for (let i = 1; i < pts.length; i++) {
    total += Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y)
  }
  const half = total / 2
  let acc = 0
  for (let i = 1; i < pts.length; i++) {
    const seg = Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y)
    if (acc + seg >= half && seg > 1e-6) {
      const t = (half - acc) / seg
      return {
        x: pts[i - 1].x + (pts[i].x - pts[i - 1].x) * t,
        y: pts[i - 1].y + (pts[i].y - pts[i - 1].y) * t,
      }
    }
    acc += seg
  }
  return pts[Math.floor(pts.length / 2)]
}

function rectsOverlap2d(a: Rect, b: Rect): boolean {
  return (
    a.x <= b.x + b.width &&
    a.x + a.width >= b.x &&
    a.y <= b.y + b.height &&
    a.y + a.height >= b.y
  )
}

function simpleObjRect(obj: CanvasObject, objectMap: ReadonlyMap<string, CanvasObject>): Rect {
  if (obj.type === 'connector') {
    const f = resolveEndPoint(obj.from, obj.to, objectMap).pt
    const t = resolveEndPoint(obj.to, obj.from, objectMap).pt
    const minX = Math.min(f.x, t.x)
    const minY = Math.min(f.y, t.y)
    return {
      x: minX,
      y: minY,
      width: Math.max(1, Math.max(f.x, t.x) - minX),
      height: Math.max(1, Math.max(f.y, t.y) - minY),
    }
  }
  return { x: obj.x, y: obj.y, width: obj.width, height: obj.height }
}

export interface CanvasViewport {
  width: number
  height: number
  dpr?: number
}

export interface ActiveStrokePreview {
  points: readonly [number, number, number][]
  color: string
  width: number
  opacity?: number
}

export interface ActiveConnectorPreview {
  from: Point
  to: Point
  fromDir?: Point
  toDir?: Point
  routing?: ConnectorRouting
  color?: string
  strokeWidth?: number
}

export interface SnappedAnchorOverlay {
  objectId: string
  side: Exclude<ConnectorSide, 'auto'>
  x: number
  y: number
}

export interface SpatialQueryable {
  queryRect(rect: Rect): CanvasObject[]
  getObjectMap?(): ReadonlyMap<string, CanvasObject>
}

export interface CanvasRenderState {
  camera: CameraState
  theme?: CanvasTheme
  spatialIndex?: SpatialQueryable
  /** A selection can reference anchors on objects outside the rendered subset. */
  connectorTargets?: ReadonlyMap<string, CanvasObject>
  selectedIds?: ReadonlySet<string>
  hoveredId?: string | null
  focusedId?: string | null
  editingId?: string | null
  activeTool?: ToolKind
  marqueeRect?: Rect | null
  activeStroke?: ActiveStrokePreview | null
  activeConnector?: ActiveConnectorPreview | null
  eraserTrail?: readonly Point[] | null
  eraserRadius?: number
  cardPreviews?: ReadonlyMap<string, CardPreview>
  /** Optional loaded image elements keyed by card ID for full-bleed Canvas2D/LOD rendering. */
  cardImages?: ReadonlyMap<
    string,
    CanvasImageSource & {
      naturalWidth?: number
      naturalHeight?: number
      width?: number
      height?: number
    }
  >
  /** Set of object IDs rendered via DOM overlays (cards, rich notes, rich text blocks). */
  domOverlayIds?: ReadonlySet<string>
  /** Back-compat alias for `domOverlayIds`. */
  domOverlayCardIds?: ReadonlySet<string>
  /** Monotonic timestamp in milliseconds driving subtle directional connector glow. */
  animationTimeMs?: number
  /** Enable/disable directional connector flow animation (defaults to true when animationTimeMs is provided). */
  animateConnectors?: boolean
  /** Hovered connector ID in select mode for subtle illumination + endpoint rings. */
  hoveredConnectorId?: string | null
  showConnectorAnchorsForId?: string | null
  snappedAnchor?: SnappedAnchorOverlay | null
  lodZoomThreshold?: number
  /**
   * Optional render pass split when DOM card overlays sit between base canvas
   * and foreground annotations:
   * - `'all'` (default): full single-canvas render
   * - `'background'`: background, grid, cards, and objects below DOM cards
   * - `'foreground'`: transparent pass for objects above DOM cards + transient overlays
   */
  layer?: 'all' | 'background' | 'foreground'
  /** When true, clears to transparent instead of filling theme.background or drawing grid/dots (used by PNG transparent export). */
  transparentBackground?: boolean
}

export interface RenderMetrics {
  visibleCount: number
  totalCount: number
  lodActive: boolean
}

const DEFAULT_THEME: CanvasTheme = {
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

const NOTE_COLORS_LIGHT: Readonly<Record<string, { fill: string; border: string; text: string }>> = {
  yellow: { fill: '#fef09b', border: '#e5d167', text: '#1f2328' },
  blue: { fill: '#dbeafe', border: '#93c5fd', text: '#162447' },
  green: { fill: '#d6f5e6', border: '#74cfa4', text: '#153427' },
  pink: { fill: '#fce5f1', border: '#f4a7cd', text: '#4a1831' },
  purple: { fill: '#efe3fb', border: '#c4a7e7', text: '#2e1a47' },
  neutral: { fill: '#f3f4f6', border: '#d1d5db', text: '#1f2328' },
}

const NOTE_COLORS_DARK: Readonly<Record<string, { fill: string; border: string; text: string }>> = {
  yellow: { fill: '#4c431f', border: '#7b6c30', text: '#f8f3d8' },
  blue: { fill: '#1e3352', border: '#3e68a3', text: '#e3efff' },
  green: { fill: '#1b3d30', border: '#387a60', text: '#defce9' },
  pink: { fill: '#482237', border: '#8b4168', text: '#fce7f3' },
  purple: { fill: '#35244a', border: '#6f5099', text: '#f3e8ff' },
  neutral: { fill: '#2c3038', border: '#4e5665', text: '#eff1f5' },
}

const THAANA_RE = /[\u0780-\u07BF]/
const STRONG_RTL_RE = /[\u0590-\u05FF\u0600-\u06FF\u0750-\u077F\u0780-\u07BF\u08A0-\u08FF\uFB50-\uFDFF\uFE70-\uFEFF]/
const STRONG_LTR_RE = /[A-Za-z\u00C0-\u024F\u0370-\u03FF\u0400-\u04FF]/

function resolveDir(text: string, dir?: TextDir): 'ltr' | 'rtl' {
  if (dir === 'ltr' || dir === 'rtl') return dir
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (STRONG_RTL_RE.test(ch)) return 'rtl'
    if (STRONG_LTR_RE.test(ch)) return 'ltr'
  }
  return 'ltr'
}

function resolveFontFamily(family: string | undefined, theme: CanvasTheme): string {
  switch (family) {
    case 'serif':
      return theme.writingFont
    case 'mono':
      return theme.monoFont
    case 'hand':
      return theme.handFont
    case 'sans':
    case undefined:
      return theme.uiFont
    default:
      return family
  }
}

function applyDash(ctx: CanvasRenderingContext2D, dash: string | undefined, strokeWidth: number): void {
  if (!ctx.setLineDash) return
  if (dash === 'dashed') {
    ctx.setLineDash([Math.max(6, strokeWidth * 3.5), Math.max(4, strokeWidth * 2.2)])
  } else if (dash === 'dotted') {
    ctx.setLineDash([Math.max(1.5, strokeWidth), Math.max(4, strokeWidth * 2.5)])
  } else {
    ctx.setLineDash([])
  }
}

function roundedRectPath(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
): void {
  const radius = Math.max(0, Math.min(r, w / 2, h / 2))
  ctx.beginPath()
  if (radius <= 0.1) {
    ctx.rect(x, y, w, h)
    return
  }
  ctx.moveTo(x + radius, y)
  ctx.lineTo(x + w - radius, y)
  ctx.quadraticCurveTo(x + w, y, x + w, y + radius)
  ctx.lineTo(x + w, y + h - radius)
  ctx.quadraticCurveTo(x + w, y + h, x + w - radius, y + h)
  ctx.lineTo(x + radius, y + h)
  ctx.quadraticCurveTo(x, y + h, x, y + h - radius)
  ctx.lineTo(x, y + radius)
  ctx.quadraticCurveTo(x, y, x + radius, y)
  ctx.closePath()
}

function measureWidth(ctx: CanvasRenderingContext2D, text: string): number {
  if (typeof ctx.measureText === 'function') {
    return ctx.measureText(text).width
  }
  return text.length * 8
}

interface WrappedLine {
  text: string
  dir: 'ltr' | 'rtl'
}

function wrapTextLinesWithDir(
  ctx: CanvasRenderingContext2D,
  text: string,
  maxWidth: number,
  baseDir: 'auto' | 'ltr' | 'rtl',
): WrappedLine[] {
  if (!text) return []
  const paragraphs = text.replace(/\r\n/g, '\n').split('\n')
  const lines: WrappedLine[] = []
  const limit = Math.max(24, maxWidth)

  for (let p = 0; p < paragraphs.length; p++) {
    const para = paragraphs[p]
    const paraDir = baseDir === 'auto' ? resolveDir(para, 'auto') : baseDir
    if (para === '') {
      lines.push({ text: '', dir: paraDir })
      continue
    }
    const words = para.split(/(\s+)/)
    let current = ''
    for (let i = 0; i < words.length; i++) {
      const part = words[i]
      if (!part) continue
      const candidate = current ? current + part : part
      if (measureWidth(ctx, candidate) <= limit) {
        current = candidate
      } else if (!current) {
        // Hard-break an overly long word so it never overflows the box
        let chunk = ''
        for (let c = 0; c < part.length; c++) {
          const next = chunk + part[c]
          if (chunk && measureWidth(ctx, next) > limit) {
            lines.push({ text: chunk, dir: paraDir })
            chunk = part[c]
          } else {
            chunk = next
          }
        }
        current = chunk
      } else {
        lines.push({ text: current.trimEnd(), dir: paraDir })
        current = part.trimStart()
      }
    }
    if (current || lines.length === 0) {
      lines.push({ text: current.trimEnd(), dir: paraDir })
    }
  }
  return lines
}

function drawWrappedText(
  ctx: CanvasRenderingContext2D,
  text: string,
  rect: Rect,
  opts: {
    fontSize: number
    fontWeight?: string
    fontFamily: string
    color: string
    dir: 'auto' | 'ltr' | 'rtl'
    align: 'start' | 'center' | 'end'
    verticalAlign: 'top' | 'middle'
    clip?: boolean
  },
): void {
  if (!text) return
  ctx.save()
  if (opts.clip !== false) {
    ctx.beginPath()
    ctx.rect(rect.x, rect.y, rect.width, rect.height)
    ctx.clip()
  }

  const isThaana = THAANA_RE.test(text)
  const lineHeight = opts.fontSize * (isThaana ? 1.65 : 1.44)
  ctx.font = `${opts.fontWeight ?? '400'} ${opts.fontSize}px ${opts.fontFamily}`
  ctx.fillStyle = opts.color
  ctx.textBaseline = 'top'

  const lines = wrapTextLinesWithDir(ctx, text, rect.width, opts.dir)
  const totalHeight = lines.length * lineHeight
  let startY = rect.y
  if (opts.verticalAlign === 'middle') {
    startY = rect.y + Math.max(0, (rect.height - totalHeight) / 2)
  }

  for (let i = 0; i < lines.length; i++) {
    const ly = startY + i * lineHeight
    if (ly > rect.y + rect.height + lineHeight) break
    const line = lines[i]
    if ('direction' in ctx) {
      ctx.direction = line.dir
    }
    let drawX = rect.x
    if (opts.align === 'center') {
      ctx.textAlign = 'center'
      drawX = rect.x + rect.width / 2
    } else if (opts.align === 'end') {
      ctx.textAlign = line.dir === 'rtl' ? 'left' : 'right'
      drawX = line.dir === 'rtl' ? rect.x : rect.x + rect.width
    } else {
      ctx.textAlign = line.dir === 'rtl' ? 'right' : 'left'
      drawX = line.dir === 'rtl' ? rect.x + rect.width : rect.x
    }
    ctx.fillText(line.text, drawX, ly)
  }

  ctx.restore()
}

// ---------------------------------------------------------------------------
// Background & Adaptive Grid
// ---------------------------------------------------------------------------

function drawBackground(
  ctx: CanvasRenderingContext2D,
  viewport: CanvasViewport,
  scene: CanvasScene,
  camera: CameraState,
  theme: CanvasTheme,
): void {
  ctx.fillStyle = theme.background
  ctx.fillRect(0, 0, viewport.width, viewport.height)

  const kind = scene.meta?.background ?? 'dots'
  if (kind === 'plain') return

  const baseGrid = scene.meta?.gridSize && scene.meta.gridSize > 0 ? scene.meta.gridSize : 24
  const zoom = camera.zoom > 0 ? camera.zoom : 1

  // Export viewports are in world units, sometimes millions of units wide.
  // Bound work by actual output pixels, including fractional export DPR.
  const density = viewport.dpr && viewport.dpr > 0 ? Math.min(1, viewport.dpr) : 1
  let step = baseGrid
  while (step * zoom * density < 14) step *= 2

  const worldLeft = camera.x
  const worldTop = camera.y
  const worldRight = camera.x + viewport.width / zoom
  const worldBottom = camera.y + viewport.height / zoom

  const startX = Math.floor(worldLeft / step) * step
  const startY = Math.floor(worldTop / step) * step

  if (kind === 'grid') {
    ctx.save()
    ctx.strokeStyle = theme.gridLineColor
    ctx.lineWidth = 1
    ctx.beginPath()
    for (let wx = startX; wx <= worldRight; wx += step) {
      const sx = Math.round((wx - camera.x) * zoom) + 0.5
      ctx.moveTo(sx, 0)
      ctx.lineTo(sx, viewport.height)
    }
    for (let wy = startY; wy <= worldBottom; wy += step) {
      const sy = Math.round((wy - camera.y) * zoom) + 0.5
      ctx.moveTo(0, sy)
      ctx.lineTo(viewport.width, sy)
    }
    ctx.stroke()
    ctx.restore()
    return
  }

  // Crisp subtle dot grid matching mockup-whiteboard.png
  ctx.save()
  ctx.fillStyle = theme.dotColor
  const dotRadius = Math.max(0.85, Math.min(1.4, 1.05 * Math.sqrt(Math.min(zoom, 1.8)))) / density
  const dotSize = dotRadius * 2

  // Draw dots using small rects at small sizes (faster than thousands of arc paths!)
  if (dotRadius * density <= 1.2) {
    for (let wx = startX; wx <= worldRight; wx += step) {
      const sx = (wx - camera.x) * zoom - dotRadius
      for (let wy = startY; wy <= worldBottom; wy += step) {
        const sy = (wy - camera.y) * zoom - dotRadius
        ctx.fillRect(sx, sy, dotSize, dotSize)
      }
    }
  } else {
    ctx.beginPath()
    for (let wx = startX; wx <= worldRight; wx += step) {
      const sx = (wx - camera.x) * zoom
      for (let wy = startY; wy <= worldBottom; wy += step) {
        const sy = (wy - camera.y) * zoom
        ctx.moveTo(sx + dotRadius, sy)
        ctx.arc(sx, sy, dotRadius, 0, Math.PI * 2)
      }
    }
    ctx.fill()
  }
  ctx.restore()
}

// ---------------------------------------------------------------------------
// Object Renderers
// ---------------------------------------------------------------------------

function withObjectTransform(
  ctx: CanvasRenderingContext2D,
  obj: CanvasObject,
  drawFn: () => void,
): void {
  ctx.save()
  const opacity = obj.style?.opacity
  if (opacity !== undefined && opacity < 1) {
    ctx.globalAlpha *= Math.max(0, Math.min(1, opacity))
  }
  if (obj.rotation) {
    const cx = obj.x + obj.width / 2
    const cy = obj.y + obj.height / 2
    ctx.translate(cx, cy)
    ctx.rotate(obj.rotation * DEG_TO_RAD)
    ctx.translate(-cx, -cy)
  }
  drawFn()
  ctx.restore()
}

function drawFrame(
  ctx: CanvasRenderingContext2D,
  frame: FrameObject,
  theme: CanvasTheme,
  hideText: boolean,
): void {
  withObjectTransform(ctx, frame, () => {
    const r = frame.style?.cornerRadius ?? 14
    const strokeW = frame.style?.strokeWidth ?? 1.5
    roundedRectPath(ctx, frame.x, frame.y, frame.width, frame.height, r)
    ctx.fillStyle = frame.style?.fillColor || theme.frameFill
    ctx.fill()

    ctx.strokeStyle = frame.style?.strokeColor || theme.frameBorder
    ctx.lineWidth = strokeW
    applyDash(ctx, frame.style?.dash ?? 'dashed', strokeW)
    ctx.stroke()
    applyDash(ctx, 'solid', strokeW)

    // Frame header label tab
    if (!hideText && frame.title) {
      const dir = resolveDir(frame.title, frame.dir)
      const fontSize = frame.style?.fontSize ?? 13
      const fontFamily = resolveFontFamily(frame.style?.fontFamily, theme)
      ctx.font = `600 ${fontSize}px ${fontFamily}`
      const textW = Math.min(frame.width - 16, measureWidth(ctx, frame.title))
      const pillW = Math.max(44, textW + 20)
      const pillH = Math.max(24, fontSize + 10)
      const pillX = dir === 'rtl' ? frame.x + frame.width - pillW : frame.x
      const pillY = frame.y - pillH - 4

      roundedRectPath(ctx, pillX, pillY, pillW, pillH, 8)
      ctx.fillStyle = theme.frameHeaderFill
      ctx.fill()
      ctx.strokeStyle = theme.frameBorder
      ctx.lineWidth = 1
      ctx.stroke()

      drawWrappedText(
        ctx,
        frame.title,
        { x: pillX + 10, y: pillY + 4, width: pillW - 20, height: pillH - 6 },
        {
          fontSize,
          fontWeight: '600',
          fontFamily,
          color: frame.style?.textColor || theme.muted,
          dir,
          align: 'start',
          verticalAlign: 'middle',
        },
      )
    }
  })
}

function traceShapePath(ctx: CanvasRenderingContext2D, shape: ShapeObject): void {
  const { x, y, width: w, height: h } = shape
  switch (shape.shape) {
    case 'rectangle':
      ctx.beginPath()
      ctx.rect(x, y, w, h)
      return
    case 'rounded':
      roundedRectPath(ctx, x, y, w, h, shape.style?.cornerRadius ?? 12)
      return
    case 'pill':
      roundedRectPath(ctx, x, y, w, h, Math.min(w, h) / 2)
      return
    case 'ellipse':
      ctx.beginPath()
      ctx.ellipse(x + w / 2, y + h / 2, Math.max(1, w / 2), Math.max(1, h / 2), 0, 0, Math.PI * 2)
      ctx.closePath()
      return
    case 'diamond':
      ctx.beginPath()
      ctx.moveTo(x + w / 2, y)
      ctx.lineTo(x + w, y + h / 2)
      ctx.lineTo(x + w / 2, y + h)
      ctx.lineTo(x, y + h / 2)
      ctx.closePath()
      return
    case 'triangle':
      ctx.beginPath()
      ctx.moveTo(x + w / 2, y)
      ctx.lineTo(x + w, y + h)
      ctx.lineTo(x, y + h)
      ctx.closePath()
      return
  }
}

function drawShape(
  ctx: CanvasRenderingContext2D,
  shape: ShapeObject,
  theme: CanvasTheme,
  hideText: boolean,
): void {
  withObjectTransform(ctx, shape, () => {
    const strokeW = shape.style?.strokeWidth ?? 1.75
    const fillColor =
      shape.style?.fillColor || (theme.dark ? '#1f2f49' : '#e6effe')
    const strokeColor =
      shape.style?.strokeColor || (theme.dark ? '#82a7e0' : '#5a7bb5')

    traceShapePath(ctx, shape)
    if (fillColor !== 'transparent' && fillColor !== 'none') {
      ctx.fillStyle = fillColor
      ctx.fill()
    }
    if (strokeW > 0 && strokeColor !== 'transparent' && strokeColor !== 'none') {
      ctx.strokeStyle = strokeColor
      ctx.lineWidth = strokeW
      ctx.lineJoin = 'round'
      applyDash(ctx, shape.style?.dash, strokeW)
      ctx.stroke()
      applyDash(ctx, 'solid', strokeW)
    }

    if (!hideText && shape.label) {
      const dir = resolveDir(shape.label, shape.dir)
      const fontSize = shape.style?.fontSize ?? 15
      const fontFamily = resolveFontFamily(shape.style?.fontFamily, theme)
      // Narrower text box inside diamond/triangle so text sits comfortably within slopes
      const padX =
        shape.shape === 'diamond' || shape.shape === 'triangle'
          ? Math.max(12, shape.width * 0.22)
          : 14
      const padTop = shape.shape === 'triangle' ? Math.max(12, shape.height * 0.34) : 10
      const padBottom = shape.shape === 'diamond' ? Math.max(10, shape.height * 0.16) : 10

      drawWrappedText(
        ctx,
        shape.label,
        {
          x: shape.x + padX,
          y: shape.y + padTop,
          width: Math.max(16, shape.width - padX * 2),
          height: Math.max(16, shape.height - padTop - padBottom),
        },
        {
          fontSize,
          fontWeight: '500',
          fontFamily,
          color: shape.style?.textColor || theme.ink,
          dir,
          align: shape.style?.textAlign ?? 'center',
          verticalAlign: 'middle',
        },
      )
    }
  })
}

const LOD_IMG_RE = /!\[[^\]]*\]\(\s*(?:<([^>\n]+)>|([^\s)\n]+))(?:\s+(?:"[^"\n]*"|'[^'\n]*'))?\s*\)/g
const LOD_ASSET_IMG_RE = /!\[[^\]]*\]\(\s*<?(?:\.\/)?assets\/[^)\s>]+>?(?:\s+(?:"[^"\n]*"|'[^'\n]*'))?\s*\)/i

function stripLodMarkdown(rawText: string): { title: string; body: string; hasImage: boolean } {
  if (!rawText) return { title: '', body: '', hasImage: false }
  const hasImage = LOD_ASSET_IMG_RE.test(rawText)
  const lines = rawText.replace(/\r\n?/g, '\n').split('\n')
  const cleaned: string[] = []
  let inFence = false
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i]
    if (/^ {0,3}(?:`{3,}|~{3,})/.test(raw)) {
      inFence = !inFence
      continue
    }
    if (inFence) {
      const t = raw.trim()
      if (t) cleaned.push(t)
      continue
    }
    const line = raw
      .replace(LOD_IMG_RE, '')
      .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
      .replace(/^\s*(?:#{1,6}\s+|>\s*|[-*+]\s+\[[ xX]\]\s+|[-*+•◦▪→]\s+|\d+\.\s+)/, '')
      .replace(/`([^`]+)`/g, '$1')
      .replace(/(\*\*|__|~~|==|\*|_)/g, '')
      .replace(/\s+/g, ' ')
      .trim()
    if (line && !/^[-*_]{3,}$/.test(line)) cleaned.push(line)
  }
  if (cleaned.length === 0) return { title: '', body: '', hasImage }
  if (cleaned.length === 1) {
    return cleaned[0].length <= 64
      ? { title: cleaned[0], body: '', hasImage }
      : { title: '', body: cleaned[0].slice(0, 200), hasImage }
  }
  return {
    title: cleaned[0].slice(0, 80),
    body: cleaned.slice(1).join(' · ').slice(0, 220),
    hasImage,
  }
}

function drawNote(
  ctx: CanvasRenderingContext2D,
  note: NoteObject,
  theme: CanvasTheme,
  hideText: boolean,
  isLod = false,
): void {
  withObjectTransform(ctx, note, () => {
    const palette = theme.dark ? NOTE_COLORS_DARK : NOTE_COLORS_LIGHT
    const key = note.style?.noteColor && note.style.noteColor in palette ? note.style.noteColor : 'yellow'
    const swatch = palette[key]
    const fill = note.style?.fillColor || swatch.fill
    const textColor = note.style?.textColor || swatch.text
    const radius = note.style?.cornerRadius ?? 8

    ctx.save()
    if (!isLod) {
      ctx.shadowColor = theme.noteShadow
      ctx.shadowBlur = 12
      ctx.shadowOffsetX = 0
      ctx.shadowOffsetY = 4
    }
    roundedRectPath(ctx, note.x, note.y, note.width, note.height, radius)
    ctx.fillStyle = fill
    ctx.fill()
    ctx.restore()

    // Subtle crisp edge
    roundedRectPath(ctx, note.x, note.y, note.width, note.height, radius)
    ctx.strokeStyle = note.style?.strokeColor || swatch.border
    ctx.lineWidth = isLod ? 1.25 : 0.75
    ctx.stroke()

    if (!hideText && note.text) {
      const dir = note.dir ?? 'auto'
      const fontSize = note.style?.fontSize ?? 15
      const fontFamily = resolveFontFamily(note.style?.fontFamily ?? 'sans', theme)
      const pad = 16

      if (isLod) {
        const lod = stripLodMarkdown(note.text)
        const availW = Math.max(16, note.width - pad * 2 - (lod.hasImage ? 22 : 0))
        let cursorY = note.y + pad
        if (lod.title) {
          drawWrappedText(
            ctx,
            lod.title,
            {
              x: note.x + pad,
              y: cursorY,
              width: availW,
              height: Math.min(fontSize * 2.8, Math.max(18, note.height - pad * 2)),
            },
            {
              fontSize: Math.max(14, fontSize * 1.05),
              fontWeight: '700',
              fontFamily,
              color: textColor,
              dir,
              align: note.style?.textAlign ?? 'start',
              verticalAlign: 'top',
            },
          )
          cursorY += Math.max(24, fontSize * 1.8)
        }
        if (lod.body && cursorY < note.y + note.height - pad - 12) {
          drawWrappedText(
            ctx,
            lod.body,
            {
              x: note.x + pad,
              y: cursorY,
              width: Math.max(16, note.width - pad * 2),
              height: Math.max(14, note.y + note.height - pad - cursorY),
            },
            {
              fontSize,
              fontWeight: '400',
              fontFamily,
              color: textColor,
              dir,
              align: note.style?.textAlign ?? 'start',
              verticalAlign: 'top',
            },
          )
        }
        if (lod.hasImage) {
          // Tiny crisp image indicator badge in top-right corner
          const bx = note.x + note.width - pad - 16
          const by = note.y + pad
          ctx.save()
          ctx.strokeStyle = textColor
          ctx.globalAlpha *= 0.55
          ctx.lineWidth = 1.6
          roundedRectPath(ctx, bx, by, 16, 13, 3)
          ctx.stroke()
          ctx.beginPath()
          ctx.moveTo(bx + 2.5, by + 10.5)
          ctx.lineTo(bx + 6.5, by + 6.5)
          ctx.lineTo(bx + 9.5, by + 9)
          ctx.lineTo(bx + 12.5, by + 5.5)
          ctx.lineTo(bx + 14, by + 10.5)
          ctx.stroke()
          ctx.restore()
        }
        return
      }

      drawWrappedText(
        ctx,
        note.text,
        {
          x: note.x + pad,
          y: note.y + pad,
          width: Math.max(16, note.width - pad * 2),
          height: Math.max(16, note.height - pad * 2),
        },
        {
          fontSize,
          fontWeight: '400',
          fontFamily,
          color: textColor,
          dir,
          align: note.style?.textAlign ?? 'start',
          verticalAlign: 'top',
        },
      )
    }
  })
}

function drawTextObject(
  ctx: CanvasRenderingContext2D,
  textObj: TextObject,
  theme: CanvasTheme,
  hideText: boolean,
  isLod = false,
): void {
  if (hideText || !textObj.text) return
  withObjectTransform(ctx, textObj, () => {
    const dir = textObj.dir ?? 'auto'
    const fontSize = textObj.style?.fontSize ?? 18
    const fontFamily = resolveFontFamily(
      textObj.style?.fontFamily ?? (fontSize >= 24 ? 'serif' : 'sans'),
      theme,
    )
    const fontWeight = fontSize >= 24 ? '700' : '400'
    let renderText = textObj.text
    if (isLod) {
      const lod = stripLodMarkdown(textObj.text)
      renderText = lod.title && lod.body ? `${lod.title}\n${lod.body}` : lod.title || lod.body
    }
    if (!renderText) return
    drawWrappedText(
      ctx,
      renderText,
      {
        x: textObj.x + 2,
        y: textObj.y + 2,
        width: Math.max(24, textObj.width - 4),
        height: Math.max(24, textObj.height - 4),
      },
      {
        fontSize,
        fontWeight: isLod && fontSize >= 20 ? '700' : fontWeight,
        fontFamily,
        color: textObj.style?.textColor || theme.ink,
        dir,
        align: textObj.style?.textAlign ?? 'start',
        verticalAlign: 'top',
        clip: false,
      },
    )
  })
}

/**
 * Render a pressure-sensitive variable-width ink stroke.
 * Uses a closed tapered ribbon polygon for organic calligraphic weight,
 * falling back to fast smoothed quadratic strokes at tiny zoom levels.
 */
function drawInkRibbon(
  ctx: CanvasRenderingContext2D,
  originX: number,
  originY: number,
  points: readonly StrokePoint[],
  color: string,
  baseWidth: number,
  zoom: number,
): void {
  const count = points.length
  if (count === 0) return

  if (count === 1) {
    const p = points[0][2]
    const r = Math.max(0.75, (baseWidth * (0.4 + 0.85 * p)) / 2)
    ctx.beginPath()
    ctx.arc(originX + points[0][0], originY + points[0][1], r, 0, Math.PI * 2)
    ctx.fillStyle = color
    ctx.fill()
    return
  }

  // Fast quadratic midpoint path when zoomed way out or hairline thin
  if (baseWidth * zoom < 1.6 || count === 2) {
    ctx.beginPath()
    ctx.moveTo(originX + points[0][0], originY + points[0][1])
    for (let i = 1; i < count - 1; i++) {
      const x1 = originX + points[i][0]
      const y1 = originY + points[i][1]
      const x2 = originX + points[i + 1][0]
      const y2 = originY + points[i + 1][1]
      ctx.quadraticCurveTo(x1, y1, (x1 + x2) / 2, (y1 + y2) / 2)
    }
    const last = points[count - 1]
    ctx.lineTo(originX + last[0], originY + last[1])
    ctx.strokeStyle = color
    ctx.lineWidth = Math.max(1, baseWidth)
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    ctx.stroke()
    return
  }

  // Smooth sample positions and pressure slightly (Chaikin-style light pass)
  const xs = new Float64Array(count)
  const ys = new Float64Array(count)
  const rs = new Float64Array(count)
  for (let i = 0; i < count; i++) {
    xs[i] = originX + points[i][0]
    ys[i] = originY + points[i][1]
    const p = Math.max(0.05, Math.min(1, points[i][2]))
    // Gentle natural taper at endpoints
    let taper = 1
    if (i === 0 || i === count - 1) taper = 0.62
    else if (i === 1 || i === count - 2) taper = 0.86
    rs[i] = Math.max(0.45, baseWidth * (0.32 + 0.96 * p) * 0.5 * taper)
  }

  const leftX = new Float64Array(count)
  const leftY = new Float64Array(count)
  const rightX = new Float64Array(count)
  const rightY = new Float64Array(count)

  let lastNx = 0
  let lastNy = -1
  for (let i = 0; i < count; i++) {
    const prevIdx = i > 0 ? i - 1 : 0
    const nextIdx = i < count - 1 ? i + 1 : count - 1
    const dx = xs[nextIdx] - xs[prevIdx]
    const dy = ys[nextIdx] - ys[prevIdx]
    const len = Math.hypot(dx, dy)
    let nx = lastNx
    let ny = lastNy
    if (len > 1e-4) {
      nx = -dy / len
      ny = dx / len
      lastNx = nx
      lastNy = ny
    }
    const r = rs[i]
    leftX[i] = xs[i] + nx * r
    leftY[i] = ys[i] + ny * r
    rightX[i] = xs[i] - nx * r
    rightY[i] = ys[i] - ny * r
  }

  ctx.beginPath()
  ctx.moveTo(leftX[0], leftY[0])
  for (let i = 1; i < count - 1; i++) {
    const mx = (leftX[i] + leftX[i + 1]) * 0.5
    const my = (leftY[i] + leftY[i + 1]) * 0.5
    ctx.quadraticCurveTo(leftX[i], leftY[i], mx, my)
  }
  ctx.lineTo(leftX[count - 1], leftY[count - 1])

  // Rounded end cap
  ctx.lineTo(xs[count - 1], ys[count - 1])
  ctx.lineTo(rightX[count - 1], rightY[count - 1])

  for (let i = count - 2; i > 0; i--) {
    const mx = (rightX[i] + rightX[i - 1]) * 0.5
    const my = (rightY[i] + rightY[i - 1]) * 0.5
    ctx.quadraticCurveTo(rightX[i], rightY[i], mx, my)
  }
  ctx.lineTo(rightX[0], rightY[0])
  ctx.closePath()
  ctx.fillStyle = color
  ctx.fill()

  // Crisp round caps at both ends
  ctx.beginPath()
  ctx.arc(xs[0], ys[0], rs[0], 0, Math.PI * 2)
  ctx.arc(xs[count - 1], ys[count - 1], rs[count - 1], 0, Math.PI * 2)
  ctx.fill()
}

function drawStroke(
  ctx: CanvasRenderingContext2D,
  stroke: StrokeObject,
  theme: CanvasTheme,
  zoom: number,
): void {
  withObjectTransform(ctx, stroke, () => {
    const color = stroke.style?.strokeColor || theme.ink
    const baseWidth = stroke.style?.strokeWidth ?? 2.5
    drawInkRibbon(ctx, stroke.x, stroke.y, stroke.points, color, baseWidth, zoom)
  })
}

// ---------------------------------------------------------------------------
// Connector Rendering
// ---------------------------------------------------------------------------

function rotatePt(pt: Point, center: Point, deg: number): Point {
  if (!deg) return pt
  const rad = deg * DEG_TO_RAD
  const cos = Math.cos(rad)
  const sin = Math.sin(rad)
  const dx = pt.x - center.x
  const dy = pt.y - center.y
  return {
    x: center.x + dx * cos - dy * sin,
    y: center.y + dx * sin + dy * cos,
  }
}

function rotateDir(vec: Point, deg: number): Point {
  if (!deg) return vec
  const rad = deg * DEG_TO_RAD
  const cos = Math.cos(rad)
  const sin = Math.sin(rad)
  return {
    x: vec.x * cos - vec.y * sin,
    y: vec.x * sin + vec.y * cos,
  }
}

function sideInfo(side: Exclude<ConnectorSide, 'auto'>): { ax: number; ay: number; dir: Point } {
  switch (side) {
    case 'top':
      return { ax: 0.5, ay: 0, dir: { x: 0, y: -1 } }
    case 'right':
      return { ax: 1, ay: 0.5, dir: { x: 1, y: 0 } }
    case 'bottom':
      return { ax: 0.5, ay: 1, dir: { x: 0, y: 1 } }
    case 'left':
      return { ax: 0, ay: 0.5, dir: { x: -1, y: 0 } }
  }
}

function resolveEndPoint(
  end: ConnectorEnd,
  otherHint: Point,
  objectMap: ReadonlyMap<string, CanvasObject>,
): { pt: Point; dir: Point | null } {
  if (end.objectId) {
    const target = objectMap.get(end.objectId)
    if (target) {
      const cx = target.x + target.width / 2
      const cy = target.y + target.height / 2
      let side: Exclude<ConnectorSide, 'auto'>
      if (end.side && end.side !== 'auto') {
        side = end.side
      } else {
        const local = rotatePt(otherHint, { x: cx, y: cy }, -(target.rotation ?? 0))
        const dx = local.x - cx
        const dy = local.y - cy
        side =
          Math.abs(dx) / Math.max(target.width / 2, 1) >=
          Math.abs(dy) / Math.max(target.height / 2, 1)
            ? dx >= 0
              ? 'right'
              : 'left'
            : dy >= 0
              ? 'bottom'
              : 'top'
      }
      const def = sideInfo(side)
      const ax = end.side && end.side !== 'auto' && end.anchorX !== undefined ? end.anchorX : def.ax
      const ay = end.side && end.side !== 'auto' && end.anchorY !== undefined ? end.anchorY : def.ay
      const rot = target.rotation ?? 0
      return {
        pt: rotatePt({ x: target.x + ax * target.width, y: target.y + ay * target.height }, { x: cx, y: cy }, rot),
        dir: rotateDir(def.dir, rot),
      }
    }
  }
  return { pt: { x: end.x, y: end.y }, dir: null }
}

function unitVec(dx: number, dy: number, fx: number, fy: number): Point {
  const len = Math.hypot(dx, dy)
  return len <= 1e-6 ? { x: fx, y: fy } : { x: dx / len, y: dy / len }
}

function computeElbow(from: Point, to: Point, fromDir: Point, toDir: Point): Point[] {
  const stub = 28
  const fromH = Math.abs(fromDir.x) >= Math.abs(fromDir.y)
  const toH = Math.abs(toDir.x) >= Math.abs(toDir.y)
  const p1: Point = { x: from.x + fromDir.x * stub, y: from.y + fromDir.y * stub }
  const p2: Point = { x: to.x + toDir.x * stub, y: to.y + toDir.y * stub }
  if (fromH && toH) {
    if (fromDir.x * toDir.x < 0 && (to.x - from.x) * fromDir.x >= stub * 1.2) {
      const midX = (from.x + to.x) / 2
      return [from, { x: midX, y: from.y }, { x: midX, y: to.y }, to]
    }
    const midY = (from.y + to.y) / 2
    return [from, p1, { x: p1.x, y: midY }, { x: p2.x, y: midY }, p2, to]
  }
  if (!fromH && !toH) {
    if (fromDir.y * toDir.y < 0 && (to.y - from.y) * fromDir.y >= stub * 1.2) {
      const midY = (from.y + to.y) / 2
      return [from, { x: from.x, y: midY }, { x: to.x, y: midY }, to]
    }
    const midX = (from.x + to.x) / 2
    return [from, p1, { x: midX, y: p1.y }, { x: midX, y: p2.y }, p2, to]
  }
  if (fromH && !toH) {
    if ((to.x - from.x) * fromDir.x >= stub * 0.5 && (from.y - to.y) * toDir.y >= stub * 0.5) {
      return [from, { x: to.x, y: from.y }, to]
    }
    return [from, p1, { x: p1.x, y: p2.y }, p2, to]
  }
  if ((to.y - from.y) * fromDir.y >= stub * 0.5 && (from.x - to.x) * toDir.x >= stub * 0.5) {
    return [from, { x: from.x, y: to.y }, to]
  }
  return [from, p1, { x: p2.x, y: p1.y }, p2, to]
}

function drawArrowMarker(
  ctx: CanvasRenderingContext2D,
  tip: Point,
  dirIntoTip: Point,
  kind: 'none' | 'arrow' | 'dot',
  color: string,
  strokeWidth: number,
): void {
  if (kind === 'none') return
  if (kind === 'dot') {
    ctx.beginPath()
    ctx.arc(tip.x, tip.y, Math.max(3.5, strokeWidth * 2), 0, Math.PI * 2)
    ctx.fillStyle = color
    ctx.fill()
    return
  }

  // Crisp open-V arrowhead matching mockup-whiteboard.png
  const angle = Math.atan2(dirIntoTip.y, dirIntoTip.x)
  const headLen = Math.max(9, strokeWidth * 4.5)
  const spread = 0.48
  ctx.beginPath()
  ctx.moveTo(tip.x - headLen * Math.cos(angle - spread), tip.y - headLen * Math.sin(angle - spread))
  ctx.lineTo(tip.x, tip.y)
  ctx.lineTo(tip.x - headLen * Math.cos(angle + spread), tip.y - headLen * Math.sin(angle + spread))
  ctx.strokeStyle = color
  ctx.lineWidth = strokeWidth
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  ctx.stroke()
}

const ELBOW_CORNER_RADIUS = 14

function drawRoundedPolyline(ctx: CanvasRenderingContext2D, pts: readonly Point[], radius = ELBOW_CORNER_RADIUS): void {
  if (pts.length < 2) return
  ctx.beginPath()
  ctx.moveTo(pts[0].x, pts[0].y)
  for (let i = 1; i < pts.length - 1; i++) {
    const prev = pts[i - 1]
    const curr = pts[i]
    const next = pts[i + 1]
    const len1 = Math.hypot(curr.x - prev.x, curr.y - prev.y)
    const len2 = Math.hypot(next.x - curr.x, next.y - curr.y)
    const r = Math.min(radius, len1 * 0.45, len2 * 0.45)
    if (r > 0.5 && typeof ctx.arcTo === 'function') {
      ctx.arcTo(curr.x, curr.y, next.x, next.y, r)
    } else {
      ctx.lineTo(curr.x, curr.y)
    }
  }
  const last = pts[pts.length - 1]
  ctx.lineTo(last.x, last.y)
}

function evalBezierPoint(p0: Point, cp1: Point, cp2: Point, p3: Point, t: number): Point {
  const u = 1 - t
  const uu = u * u
  const tt = t * t
  return {
    x: uu * u * p0.x + 3 * uu * t * cp1.x + 3 * u * tt * cp2.x + tt * t * p3.x,
    y: uu * u * p0.y + 3 * uu * t * cp1.y + 3 * u * tt * cp2.y + tt * t * p3.y,
  }
}

function sampleElbowPoints(waypoints: readonly Point[], radius = ELBOW_CORNER_RADIUS): Point[] {
  if (waypoints.length <= 2) return waypoints.map(p => ({ x: p.x, y: p.y }))
  const out: Point[] = [{ x: waypoints[0].x, y: waypoints[0].y }]
  const cornerSteps = 6
  for (let i = 1; i < waypoints.length - 1; i++) {
    const prev = waypoints[i - 1]
    const curr = waypoints[i]
    const next = waypoints[i + 1]
    const dx1 = curr.x - prev.x
    const dy1 = curr.y - prev.y
    const dx2 = next.x - curr.x
    const dy2 = next.y - curr.y
    const len1 = Math.hypot(dx1, dy1)
    const len2 = Math.hypot(dx2, dy2)
    const r = Math.min(radius, len1 * 0.45, len2 * 0.45)
    if (r <= 0.5 || len1 <= 1e-4 || len2 <= 1e-4) {
      out.push({ x: curr.x, y: curr.y })
      continue
    }
    const uInX = dx1 / len1
    const uInY = dy1 / len1
    const uOutX = dx2 / len2
    const uOutY = dy2 / len2
    const pIn: Point = { x: curr.x - uInX * r, y: curr.y - uInY * r }
    const pOut: Point = { x: curr.x + uOutX * r, y: curr.y + uOutY * r }
    const dot = uInX * uOutX + uInY * uOutY
    if (Math.abs(dot) < 0.05) {
      const cx = pIn.x + uOutX * r
      const cy = pIn.y + uOutY * r
      const a0 = Math.atan2(pIn.y - cy, pIn.x - cx)
      const a1 = Math.atan2(pOut.y - cy, pOut.x - cx)
      let da = a1 - a0
      if (da > Math.PI) da -= Math.PI * 2
      else if (da <= -Math.PI) da += Math.PI * 2
      for (let k = 0; k <= cornerSteps; k++) {
        const a = a0 + da * (k / cornerSteps)
        out.push({ x: cx + Math.cos(a) * r, y: cy + Math.sin(a) * r })
      }
    } else {
      for (let k = 0; k <= cornerSteps; k++) {
        const t = k / cornerSteps
        const u = 1 - t
        out.push({
          x: u * u * pIn.x + 2 * u * t * curr.x + t * t * pOut.x,
          y: u * u * pIn.y + 2 * u * t * curr.y + t * t * pOut.y,
        })
      }
    }
  }
  const last = waypoints[waypoints.length - 1]
  out.push({ x: last.x, y: last.y })
  return out
}

interface SampledFlow {
  points: Point[]
  cumLengths: number[]
  totalLength: number
}

function buildSampledFlow(pts: Point[]): SampledFlow {
  const cumLengths = new Array<number>(pts.length)
  cumLengths[0] = 0
  let total = 0
  for (let i = 1; i < pts.length; i++) {
    total += Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y)
    cumLengths[i] = total
  }
  return { points: pts, cumLengths, totalLength: total }
}

function extractFlowSubPath(sampled: SampledFlow, startDist: number, endDist: number): Point[] {
  const { points, cumLengths, totalLength } = sampled
  if (points.length < 2 || totalLength <= 1e-4) return []
  const s = Math.max(0, Math.min(totalLength, startDist))
  const e = Math.max(0, Math.min(totalLength, endDist))
  if (e <= s + 1e-4) return []

  const interpAt = (d: number): { pt: Point; segIdx: number } => {
    if (d <= 0) return { pt: points[0], segIdx: 0 }
    if (d >= totalLength) return { pt: points[points.length - 1], segIdx: points.length - 2 }
    let lo = 0
    let hi = cumLengths.length - 2
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1
      if (cumLengths[mid] <= d) lo = mid
      else hi = mid - 1
    }
    const segLen = cumLengths[lo + 1] - cumLengths[lo]
    const t = segLen > 1e-6 ? (d - cumLengths[lo]) / segLen : 0
    return {
      pt: {
        x: points[lo].x + (points[lo + 1].x - points[lo].x) * t,
        y: points[lo].y + (points[lo + 1].y - points[lo].y) * t,
      },
      segIdx: lo,
    }
  }

  const startHit = interpAt(s)
  const endHit = interpAt(e)
  const out: Point[] = [startHit.pt]
  for (let i = startHit.segIdx + 1; i <= endHit.segIdx; i++) {
    if (cumLengths[i] > s + 1e-4 && cumLengths[i] < e - 1e-4) {
      out.push(points[i])
    }
  }
  out.push(endHit.pt)
  return out
}

function hashConnectorPhase(id: string): number {
  let h = 2166136261
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return ((h >>> 0) % 10000) / 10000
}

function parseRgb(color: string): [number, number, number] | null {
  const c = color.trim()
  if (c.startsWith('#')) {
    const hex = c.slice(1)
    if (hex.length === 3) {
      return [
        parseInt(hex[0] + hex[0], 16),
        parseInt(hex[1] + hex[1], 16),
        parseInt(hex[2] + hex[2], 16),
      ]
    }
    if (hex.length >= 6) {
      return [
        parseInt(hex.slice(0, 2), 16),
        parseInt(hex.slice(2, 4), 16),
        parseInt(hex.slice(4, 6), 16),
      ]
    }
  }
  const m = /rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)/i.exec(c)
  if (m) {
    return [Number(m[1]), Number(m[2]), Number(m[3])]
  }
  return null
}

function rgbaColor(color: string, alpha: number, dark: boolean): string {
  const a = Math.max(0, Math.min(1, alpha))
  const rgb = parseRgb(color)
  if (rgb) {
    return `rgba(${Math.round(rgb[0])}, ${Math.round(rgb[1])}, ${Math.round(rgb[2])}, ${a.toFixed(3)})`
  }
  return dark ? `rgba(165, 205, 191, ${a.toFixed(3)})` : `rgba(8, 116, 80, ${a.toFixed(3)})`
}

function tracePolyline(ctx: CanvasRenderingContext2D, pts: readonly Point[]): void {
  if (pts.length < 2) return
  ctx.beginPath()
  ctx.moveTo(pts[0].x, pts[0].y)
  for (let i = 1; i < pts.length; i++) {
    ctx.lineTo(pts[i].x, pts[i].y)
  }
}

function drawFlowingConnectorGlow(
  ctx: CanvasRenderingContext2D,
  conn: ConnectorObject,
  sampled: SampledFlow,
  destTip: Point,
  destDirIntoTip: Point,
  destArrowKind: 'none' | 'arrow' | 'dot',
  strokeWidth: number,
  theme: CanvasTheme,
  animationTimeMs: number,
  isHovered: boolean,
): void {
  const totalLen = sampled.totalLength
  if (totalLen < 28) return

  const phase = hashConnectorPhase(conn.id)
  const cycleMs = Math.max(3200, Math.min(6000, 2400 + totalLen * 4.5))
  const rawT = (animationTimeMs / cycleMs + phase) % 1
  const t = rawT < 0 ? rawT + 1 : rawT
  const env = Math.sin(Math.PI * t)
  if (env <= 0.01) return

  const tailLen = Math.max(24, Math.min(92, totalLen * 0.24))
  const headDist = t * totalLen
  const tailDist = Math.max(0, headDist - tailLen)
  const sub = extractFlowSubPath(sampled, tailDist, headDist)
  if (sub.length < 2) return

  const boost = isHovered ? 1.45 : 1
  const glowBaseColor = conn.style?.strokeColor || theme.accentSolid
  const pStart = sub[0]
  const pEnd = sub[sub.length - 1]
  const canGrad = typeof ctx.createLinearGradient === 'function' && Math.hypot(pEnd.x - pStart.x, pEnd.y - pStart.y) > 0.5

  ctx.save()
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  applyDash(ctx, 'solid', strokeWidth)

  // Pass 1: Soft outer ambient halo
  const haloPeak = Math.min(0.42, (theme.dark ? 0.19 : 0.14) * env * boost)
  if (canGrad) {
    const g1 = ctx.createLinearGradient(pStart.x, pStart.y, pEnd.x, pEnd.y)
    g1.addColorStop(0, rgbaColor(glowBaseColor, 0, theme.dark))
    g1.addColorStop(0.78, rgbaColor(glowBaseColor, haloPeak, theme.dark))
    g1.addColorStop(1, rgbaColor(glowBaseColor, haloPeak * 0.3, theme.dark))
    ctx.strokeStyle = g1
  } else {
    ctx.strokeStyle = rgbaColor(glowBaseColor, haloPeak, theme.dark)
  }
  ctx.lineWidth = strokeWidth + 4.5
  tracePolyline(ctx, sub)
  ctx.stroke()

  // Pass 2: Crisp delicate inner sheen
  const sheenPeak = Math.min(0.72, (theme.dark ? 0.48 : 0.36) * env * boost)
  const sheenColor = theme.dark ? theme.ink : glowBaseColor
  if (canGrad) {
    const g2 = ctx.createLinearGradient(pStart.x, pStart.y, pEnd.x, pEnd.y)
    g2.addColorStop(0, rgbaColor(sheenColor, 0, theme.dark))
    g2.addColorStop(0.84, rgbaColor(sheenColor, sheenPeak, theme.dark))
    g2.addColorStop(1, rgbaColor(sheenColor, sheenPeak * 0.35, theme.dark))
    ctx.strokeStyle = g2
  } else {
    ctx.strokeStyle = rgbaColor(sheenColor, sheenPeak, theme.dark)
  }
  ctx.lineWidth = strokeWidth + 0.6
  tracePolyline(ctx, sub)
  ctx.stroke()

  // Pass 3: Gentle micro-bloom on the destination arrowhead as the pulse arrives
  if (t > 0.8 && destArrowKind !== 'none') {
    const arrivalPhase = Math.sin(((t - 0.8) / 0.2) * Math.PI)
    const bloomAlpha = Math.min(0.38, (theme.dark ? 0.24 : 0.18) * arrivalPhase * boost)
    if (bloomAlpha > 0.01) {
      const bloomR = Math.max(7, strokeWidth * 5)
      if (typeof ctx.createRadialGradient === 'function') {
        const rg = ctx.createRadialGradient(destTip.x, destTip.y, 0, destTip.x, destTip.y, bloomR)
        rg.addColorStop(0, rgbaColor(glowBaseColor, bloomAlpha, theme.dark))
        rg.addColorStop(1, rgbaColor(glowBaseColor, 0, theme.dark))
        ctx.fillStyle = rg
      } else {
        ctx.fillStyle = rgbaColor(glowBaseColor, bloomAlpha, theme.dark)
      }
      ctx.beginPath()
      ctx.arc(destTip.x, destTip.y, bloomR, 0, Math.PI * 2)
      ctx.fill()

      drawArrowMarker(
        ctx,
        destTip,
        destDirIntoTip,
        destArrowKind,
        rgbaColor(sheenColor, Math.min(0.65, arrivalPhase * 0.45 * boost), theme.dark),
        strokeWidth + 0.45,
      )
    }
  }

  ctx.restore()
}

interface ConnectorRenderOpts {
  hideLabel: boolean
  isLod: boolean
  isHovered: boolean
  animate: boolean
  animationTimeMs?: number
}

function drawConnector(
  ctx: CanvasRenderingContext2D,
  conn: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
  theme: CanvasTheme,
  opts: ConnectorRenderOpts,
): void {
  ctx.save()
  if (conn.style?.opacity !== undefined && conn.style.opacity < 1) {
    ctx.globalAlpha *= Math.max(0, Math.min(1, conn.style.opacity))
  }

  const fromTarget = conn.from.objectId ? objectMap.get(conn.from.objectId) : undefined
  const toTarget = conn.to.objectId ? objectMap.get(conn.to.objectId) : undefined
  const fromHint: Point = fromTarget
    ? { x: fromTarget.x + fromTarget.width / 2, y: fromTarget.y + fromTarget.height / 2 }
    : { x: conn.from.x, y: conn.from.y }
  const toHint: Point = toTarget
    ? { x: toTarget.x + toTarget.width / 2, y: toTarget.y + toTarget.height / 2 }
    : { x: conn.to.x, y: conn.to.y }

  const rf = resolveEndPoint(conn.from, toHint, objectMap)
  const rt = resolveEndPoint(conn.to, fromHint, objectMap)
  const from = rf.pt
  const to = rt.pt
  const fromDir = rf.dir ?? unitVec(to.x - from.x, to.y - from.y, 1, 0)
  const toDir = rt.dir ?? unitVec(from.x - to.x, from.y - to.y, -1, 0)

  const baseColor = conn.style?.strokeColor || theme.connectorDefault
  const color = opts.isHovered && !conn.style?.strokeColor ? theme.accentSolid : baseColor
  const baseStrokeWidth = conn.style?.strokeWidth ?? 1.85
  const strokeWidth = opts.isHovered ? baseStrokeWidth + 0.75 : baseStrokeWidth
  const routing: ConnectorRouting = conn.routing ?? 'curved'

  let mid: Point = { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 }
  let startTan = unitVec(to.x - from.x, to.y - from.y, 1, 0)
  let endTan = startTan
  let cp1: Point | undefined
  let cp2: Point | undefined
  let elbowPts: Point[] | undefined

  if (routing === 'elbow') {
    elbowPts = computeElbow(from, to, fromDir, toDir)
    startTan = unitVec(elbowPts[1].x - elbowPts[0].x, elbowPts[1].y - elbowPts[0].y, fromDir.x, fromDir.y)
    endTan = unitVec(
      elbowPts[elbowPts.length - 1].x - elbowPts[elbowPts.length - 2].x,
      elbowPts[elbowPts.length - 1].y - elbowPts[elbowPts.length - 2].y,
      -toDir.x,
      -toDir.y,
    )
    mid = polylineArcMidpoint(elbowPts)
  } else if (routing === 'curved') {
    const dist = Math.hypot(to.x - from.x, to.y - from.y)
    const h = Math.max(32, Math.min(180, dist * 0.42))
    cp1 = { x: from.x + fromDir.x * h, y: from.y + fromDir.y * h }
    cp2 = { x: to.x + toDir.x * h, y: to.y + toDir.y * h }
    mid = evalBezierPoint(from, cp1, cp2, to, 0.5)
    startTan = unitVec(cp1.x - from.x, cp1.y - from.y, fromDir.x, fromDir.y)
    endTan = unitVec(to.x - cp2.x, to.y - cp2.y, -toDir.x, -toDir.y)
  }

  const traceMainPath = () => {
    if (routing === 'straight') {
      ctx.beginPath()
      ctx.moveTo(from.x, from.y)
      ctx.lineTo(to.x, to.y)
    } else if (routing === 'elbow' && elbowPts) {
      drawRoundedPolyline(ctx, elbowPts, ELBOW_CORNER_RADIUS)
    } else if (cp1 && cp2) {
      ctx.beginPath()
      ctx.moveTo(from.x, from.y)
      ctx.bezierCurveTo(cp1.x, cp1.y, cp2.x, cp2.y, to.x, to.y)
    }
  }

  // Subtle hover halo beneath connector stroke
  if (opts.isHovered) {
    ctx.save()
    ctx.strokeStyle = theme.accentTint
    ctx.lineWidth = strokeWidth + 5.5
    ctx.lineCap = 'round'
    ctx.lineJoin = 'round'
    applyDash(ctx, 'solid', strokeWidth)
    traceMainPath()
    ctx.stroke()
    ctx.restore()
  }

  ctx.strokeStyle = color
  ctx.lineWidth = strokeWidth
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  applyDash(ctx, conn.style?.dash, strokeWidth)
  traceMainPath()
  ctx.stroke()

  const startArrow = conn.startArrow ?? 'none'
  const endArrow = conn.endArrow ?? 'arrow'
  const isDirectional = endArrow !== 'none' || startArrow !== 'none'
  const reverseFlow = endArrow === 'none' && startArrow !== 'none'

  // Subtle flowing directional glow along directional connectors
  if (
    opts.animate &&
    !opts.isLod &&
    isDirectional &&
    opts.animationTimeMs !== undefined &&
    Number.isFinite(opts.animationTimeMs)
  ) {
    let rawPts: Point[]
    if (routing === 'straight') {
      rawPts = [from, to]
    } else if (routing === 'elbow' && elbowPts) {
      rawPts = sampleElbowPoints(elbowPts, ELBOW_CORNER_RADIUS)
    } else if (cp1 && cp2) {
      const steps = 40
      rawPts = new Array<Point>(steps + 1)
      for (let i = 0; i <= steps; i++) {
        rawPts[i] = evalBezierPoint(from, cp1, cp2, to, i / steps)
      }
    } else {
      rawPts = [from, to]
    }
    if (reverseFlow && rawPts.length > 1) {
      rawPts = [...rawPts].reverse()
    }
    const sampled = buildSampledFlow(rawPts)
    const destTip = reverseFlow ? from : to
    const destDirIntoTip = reverseFlow ? { x: -startTan.x, y: -startTan.y } : endTan
    const destArrowKind = reverseFlow ? startArrow : endArrow
    drawFlowingConnectorGlow(
      ctx,
      conn,
      sampled,
      destTip,
      destDirIntoTip,
      destArrowKind,
      strokeWidth,
      theme,
      opts.animationTimeMs,
      opts.isHovered,
    )
  }

  applyDash(ctx, 'solid', strokeWidth)
  drawArrowMarker(
    ctx,
    from,
    { x: -startTan.x, y: -startTan.y },
    startArrow,
    color,
    strokeWidth,
  )
  drawArrowMarker(ctx, to, endTan, endArrow, color, strokeWidth)

  // Delicate endpoint rings when hovering a connector in select mode
  if (opts.isHovered) {
    ctx.save()
    for (const ep of [from, to]) {
      ctx.beginPath()
      ctx.arc(ep.x, ep.y, 4.2, 0, Math.PI * 2)
      ctx.fillStyle = theme.background
      ctx.fill()
      ctx.strokeStyle = theme.accentSolid
      ctx.lineWidth = 1.6
      ctx.stroke()
    }
    ctx.restore()
  }

  if (!opts.hideLabel && conn.label) {
    const fontSize = conn.style?.fontSize ?? 13
    const fontFamily = resolveFontFamily(conn.style?.fontFamily, theme)
    ctx.font = `500 ${fontSize}px ${fontFamily}`
    const tw = measureWidth(ctx, conn.label)
    const pillW = tw + 14
    const pillH = fontSize + 10
    roundedRectPath(ctx, mid.x - pillW / 2, mid.y - pillH / 2, pillW, pillH, pillH / 2)
    ctx.fillStyle = theme.background
    ctx.fill()
    drawWrappedText(
      ctx,
      conn.label,
      { x: mid.x - pillW / 2 + 4, y: mid.y - pillH / 2 + 2, width: pillW - 8, height: pillH - 4 },
      {
        fontSize,
        fontWeight: '500',
        fontFamily,
        color: conn.style?.textColor || theme.ink,
        dir: resolveDir(conn.label, conn.dir),
        align: 'center',
        verticalAlign: 'middle',
      },
    )
  }

  ctx.restore()
}

// ---------------------------------------------------------------------------
// Linked Card Rendering (Chrome, Fallback Preview & Distant LOD)
// ---------------------------------------------------------------------------

function cardSubtitle(card: CardObject, preview?: CardPreview): string {
  if (preview?.subtitle) return preview.subtitle
  if (card.cardKind === 'presentation') {
    if (preview?.presentation) {
      const idx = (preview.presentation.slideIndex ?? 0) + 1
      return `Slide ${idx} of ${preview.presentation.slideCount}`
    }
    return card.target?.slideTitle || (card.target?.mode === 'slide' ? 'Slide' : 'Cover')
  }
  if (card.cardKind === 'document') {
    return preview?.document?.heading || card.target?.headingText || ''
  }
  if (card.cardKind === 'spreadsheet') {
    const ch = preview?.spreadsheet?.chart
    if (ch) {
      return ch.title || `${ch.sheetName} · ${ch.type}`
    }
    if (card.target?.mode === 'chart' || card.target?.chartId) {
      return card.target.sheetName ? `${card.target.sheetName} · Chart` : 'Chart'
    }
    const sheet = preview?.spreadsheet?.sheetName || card.target?.sheetName || ''
    const range = preview?.spreadsheet?.rangeRef || card.target?.rangeRef || ''
    if (sheet && range) return `${sheet} · ${range}`
    return sheet || range
  }
  if (card.cardKind === 'media') {
    if (preview?.media?.durationSec !== undefined) {
      const mins = Math.floor(preview.media.durationSec / 60)
      const secs = Math.floor(preview.media.durationSec % 60)
      return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`
    }
    return card.target?.mediaKind || 'Media'
  }
  if (card.cardKind === 'url' || card.cardKind === 'browser') {
    if (preview?.browser?.host) return preview.browser.host
    if (preview?.url?.host) return preview.url.host
    if (card.url) {
      try {
        return new URL(card.url).host
      } catch {
        return card.url
      }
    }
    if (card.cardKind === 'browser') return 'Browser'
  }
  return ''
}

function drawCardKindIcon(
  ctx: CanvasRenderingContext2D,
  kind: CardObject['cardKind'],
  x: number,
  y: number,
  size: number,
  color: string,
): void {
  ctx.save()
  ctx.strokeStyle = color
  ctx.fillStyle = color
  ctx.lineWidth = 1.4
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'

  if (kind === 'presentation') {
    roundedRectPath(ctx, x, y + 1, size, size * 0.72, 2)
    ctx.stroke()
    ctx.beginPath()
    ctx.moveTo(x + size * 0.5, y + size * 0.72 + 1)
    ctx.lineTo(x + size * 0.5, y + size)
    ctx.moveTo(x + size * 0.25, y + size)
    ctx.lineTo(x + size * 0.75, y + size)
    ctx.stroke()
  } else if (kind === 'spreadsheet') {
    roundedRectPath(ctx, x, y + 1, size, size - 2, 2)
    ctx.stroke()
    ctx.beginPath()
    ctx.moveTo(x, y + size * 0.42)
    ctx.lineTo(x + size, y + size * 0.42)
    ctx.moveTo(x + size * 0.4, y + 1)
    ctx.lineTo(x + size * 0.4, y + size - 1)
    ctx.stroke()
  } else if (kind === 'media') {
    // Crisp audio/media waveform bars
    const bars = [0.35, 0.75, 1, 0.6, 0.85, 0.4]
    const gap = size / bars.length
    ctx.beginPath()
    for (let i = 0; i < bars.length; i++) {
      const bx = x + gap * i + gap * 0.5
      const bh = size * 0.8 * bars[i]
      ctx.moveTo(bx, y + (size - bh) / 2)
      ctx.lineTo(bx, y + (size + bh) / 2)
    }
    ctx.stroke()
  } else if (kind === 'url' || kind === 'browser') {
    ctx.beginPath()
    ctx.arc(x + size / 2, y + size / 2, size * 0.42, 0, Math.PI * 2)
    ctx.stroke()
    ctx.beginPath()
    ctx.moveTo(x + size * 0.1, y + size / 2)
    ctx.lineTo(x + size * 0.9, y + size / 2)
    ctx.stroke()
  } else {
    // Document page lines
    roundedRectPath(ctx, x + 1, y, size - 2, size, 2)
    ctx.stroke()
    ctx.beginPath()
    ctx.moveTo(x + 3.5, y + size * 0.35)
    ctx.lineTo(x + size - 3.5, y + size * 0.35)
    ctx.moveTo(x + 3.5, y + size * 0.6)
    ctx.lineTo(x + size - 3.5, y + size * 0.6)
    ctx.moveTo(x + 3.5, y + size * 0.82)
    ctx.lineTo(x + size * 0.62, y + size * 0.82)
    ctx.stroke()
  }
  ctx.restore()
}

const NON_IMAGE_MEDIA_EXT_RE = /\.(?:mp3|wav|m4a|ogg|flac|aac|mp4|webm|mov|m4v)$/i

function isPureImageMediaCard(card: CardObject, resolvedMediaKind?: string): boolean {
  if (card.cardKind !== 'media') return false
  const kind = resolvedMediaKind || card.target?.mediaKind
  if (kind === 'audio' || kind === 'video') return false
  if (kind === 'image') return true
  if (card.asset && NON_IMAGE_MEDIA_EXT_RE.test(card.asset.trim())) return false
  return true
}

function drawImageCover(
  ctx: CanvasRenderingContext2D,
  img: CanvasImageSource & {
    naturalWidth?: number
    naturalHeight?: number
    width?: number
    height?: number
  },
  x: number,
  y: number,
  width: number,
  height: number,
): boolean {
  if (typeof ctx.drawImage !== 'function') return false
  const iw = img.naturalWidth || img.width || 0
  const ih = img.naturalHeight || img.height || 0
  if (iw <= 0 || ih <= 0 || width <= 0 || height <= 0) return false
  const imgRatio = iw / ih
  const boxRatio = width / height
  let sx = 0
  let sy = 0
  let sw = iw
  let sh = ih
  if (imgRatio > boxRatio) {
    sw = ih * boxRatio
    sx = (iw - sw) / 2
  } else if (imgRatio < boxRatio) {
    sh = iw / boxRatio
    sy = (ih - sh) / 2
  }
  ctx.drawImage(img, sx, sy, sw, sh, x, y, width, height)
  return true
}

function drawPureImagePlaceholder(
  ctx: CanvasRenderingContext2D,
  card: CardObject,
  theme: CanvasTheme,
): void {
  // Subtle rounded image frame surface with centered minimalist photo glyph (no header bar)
  ctx.fillStyle = theme.cardHeaderFill
  ctx.fillRect(card.x, card.y, card.width, card.height)
  const iconSize = Math.max(14, Math.min(36, Math.min(card.width, card.height) * 0.24))
  const ix = card.x + (card.width - iconSize) / 2
  const iy = card.y + (card.height - iconSize) / 2
  ctx.save()
  ctx.strokeStyle = theme.quiet
  ctx.fillStyle = theme.quiet
  ctx.lineWidth = Math.max(1.25, iconSize * 0.065)
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  roundedRectPath(ctx, ix, iy, iconSize, iconSize * 0.82, Math.max(2, iconSize * 0.14))
  ctx.stroke()
  ctx.beginPath()
  ctx.arc(ix + iconSize * 0.3, iy + iconSize * 0.28, Math.max(1.5, iconSize * 0.09), 0, Math.PI * 2)
  ctx.fill()
  ctx.beginPath()
  ctx.moveTo(ix + iconSize * 0.12, iy + iconSize * 0.72)
  ctx.lineTo(ix + iconSize * 0.42, iy + iconSize * 0.44)
  ctx.lineTo(ix + iconSize * 0.62, iy + iconSize * 0.62)
  ctx.lineTo(ix + iconSize * 0.76, iy + iconSize * 0.5)
  ctx.lineTo(ix + iconSize * 0.9, iy + iconSize * 0.72)
  ctx.stroke()
  ctx.restore()
}

function drawCard(
  ctx: CanvasRenderingContext2D,
  card: CardObject,
  theme: CanvasTheme,
  isLod: boolean,
  preview: CardPreview | undefined,
  isDomOverlay: boolean,
  cardImage?: CanvasImageSource & {
    naturalWidth?: number
    naturalHeight?: number
    width?: number
    height?: number
  },
): void {
  const isPureImage = isPureImageMediaCard(card, preview?.media?.mediaKind)
  withObjectTransform(ctx, card, () => {
    const r = card.style?.cornerRadius ?? 12

    // Pure image media cards render completely chromeless (zero top header bar)
    if (isPureImage) {
      if (isDomOverlay) return

      ctx.save()
      if (!isLod) {
        ctx.shadowColor = theme.cardShadow
        ctx.shadowBlur = 14
        ctx.shadowOffsetX = 0
        ctx.shadowOffsetY = 4
      }
      roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
      ctx.fillStyle = card.style?.fillColor || theme.cardHeaderFill
      ctx.fill()
      ctx.restore()

      ctx.save()
      roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
      ctx.clip()
      const drewImage = cardImage
        ? drawImageCover(ctx, cardImage, card.x, card.y, card.width, card.height)
        : false
      if (!drewImage) {
        drawPureImagePlaceholder(ctx, card, theme)
      }
      ctx.restore()

      roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
      ctx.strokeStyle = card.style?.strokeColor || theme.cardBorder
      ctx.lineWidth = 1
      ctx.stroke()
      return
    }

    // Card surface + soft shadow matching mockup-desktop.png
    ctx.save()
    if (!isLod) {
      ctx.shadowColor = theme.cardShadow
      ctx.shadowBlur = 14
      ctx.shadowOffsetX = 0
      ctx.shadowOffsetY = 4
    }
    roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
    ctx.fillStyle = card.style?.fillColor || theme.cardFill
    ctx.fill()
    ctx.restore()

    // Crisp 1px card border
    roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
    ctx.strokeStyle = card.style?.strokeColor || theme.cardBorder
    ctx.lineWidth = 1
    ctx.stroke()

    if (isDomOverlay) return

    const headerH = Math.min(36, Math.max(24, card.height * 0.25))

    if (isLod) {
      // Distant LOD: simplified tinted header + crisp kind-aware placeholder glyph
      ctx.save()
      roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
      ctx.clip()
      ctx.fillStyle = theme.cardHeaderFill
      ctx.fillRect(card.x, card.y, card.width, headerH)
      drawCardKindIcon(ctx, card.cardKind, card.x + 10, card.y + (headerH - 12) / 2, 12, theme.muted)
      ctx.fillStyle = theme.cardBorder
      ctx.fillRect(card.x + 28, card.y + headerH * 0.35, Math.min(card.width * 0.52, 112), 6)
      const bodyTop = card.y + headerH + 12
      const bodyAvailH = Math.max(0, card.height - headerH - 22)
      const barW = Math.max(20, card.width - 28)
      const isChartCard =
        card.cardKind === 'spreadsheet' &&
        (card.target?.mode === 'chart' || Boolean(card.target?.chartId) || Boolean(preview?.spreadsheet?.chart))
      if (isChartCard && bodyAvailH >= 24) {
        const chartType = preview?.spreadsheet?.chart?.type ?? 'bar'
        ctx.save()
        if (chartType === 'pie') {
          const rad = Math.min(barW, bodyAvailH) * 0.36
          const cx = card.x + card.width * 0.5
          const cy = bodyTop + bodyAvailH * 0.5
          ctx.fillStyle = theme.accentSolid
          ctx.beginPath()
          ctx.moveTo(cx, cy)
          ctx.arc(cx, cy, rad, -Math.PI / 2, Math.PI * 0.65)
          ctx.closePath()
          ctx.fill()
          ctx.fillStyle = theme.accentTint
          ctx.beginPath()
          ctx.moveTo(cx, cy)
          ctx.arc(cx, cy, rad, Math.PI * 0.65, Math.PI * 1.5)
          ctx.closePath()
          ctx.fill()
        } else if (chartType === 'line') {
          const pts = [0.75, 0.42, 0.58, 0.25, 0.38]
          ctx.strokeStyle = theme.accentSolid
          ctx.lineWidth = 2.5
          ctx.lineJoin = 'round'
          ctx.beginPath()
          for (let i = 0; i < pts.length; i++) {
            const px = card.x + 18 + (barW - 8) * (i / (pts.length - 1))
            const py = bodyTop + bodyAvailH * pts[i]
            if (i === 0) ctx.moveTo(px, py)
            else ctx.lineTo(px, py)
          }
          ctx.stroke()
        } else {
          const heights = [0.45, 0.85, 0.62, 0.92, 0.55]
          const slotW = barW / heights.length
          const bW = Math.max(4, slotW * 0.62)
          ctx.fillStyle = theme.accentSolid
          for (let i = 0; i < heights.length; i++) {
            const bh = bodyAvailH * heights[i]
            roundedRectPath(ctx, card.x + 14 + i * slotW + (slotW - bW) / 2, bodyTop + bodyAvailH - bh, bW, bh, 2)
            ctx.fill()
          }
        }
        ctx.restore()
      } else if ((card.cardKind === 'browser' || card.cardKind === 'url') && bodyAvailH >= 20) {
        const sub = cardSubtitle(card, preview)
        if (sub) {
          ctx.font = `500 11px ${theme.uiFont}`
          ctx.fillStyle = theme.muted
          ctx.textAlign = 'left'
          ctx.textBaseline = 'top'
          ctx.fillText(sub, card.x + 14, bodyTop, barW)
        }
        if (bodyAvailH >= 40) {
          ctx.fillStyle = theme.cardBorder
          ctx.fillRect(card.x + 14, bodyTop + 18, barW * 0.72, 6)
        }
      } else {
        const barY = card.y + headerH + 14
        if (card.height > headerH + 28) {
          ctx.fillRect(card.x + 14, barY, barW * 0.82, 7)
        }
        if (card.height > headerH + 46) {
          ctx.fillRect(card.x + 14, barY + 16, barW * 0.64, 7)
        }
        if (card.height > headerH + 64) {
          ctx.fillRect(card.x + 14, barY + 32, barW * 0.48, 7)
        }
      }
      ctx.restore()
      return
    }

    // Full canvas card chrome
    ctx.save()
    roundedRectPath(ctx, card.x, card.y, card.width, card.height, r)
    ctx.clip()

    ctx.fillStyle = theme.cardHeaderFill
    ctx.fillRect(card.x, card.y, card.width, headerH)

    // Header bottom hairline
    ctx.fillStyle = theme.cardBorder
    ctx.fillRect(card.x, card.y + headerH - 1, card.width, 1)

    // Kind icon badge
    drawCardKindIcon(ctx, card.cardKind, card.x + 12, card.y + (headerH - 14) / 2, 14, theme.muted)

    const subtitle = cardSubtitle(card, preview)
    const subFont = `400 12px ${theme.uiFont}`
    let subW = 0
    if (subtitle) {
      ctx.font = subFont
      subW = Math.min(card.width * 0.42, measureWidth(ctx, subtitle) + 12)
      ctx.fillStyle = theme.quiet
      ctx.textAlign = 'right'
      ctx.textBaseline = 'middle'
      ctx.fillText(subtitle, card.x + card.width - 12, card.y + headerH / 2, subW)
    }

    const titleText = card.title || preview?.title || 'Untitled'
    const titleMaxW = Math.max(24, card.width - 36 - subW - 12)
    ctx.font = `600 13px ${theme.uiFont}`
    ctx.fillStyle = theme.ink
    ctx.textAlign = 'left'
    ctx.textBaseline = 'middle'
    ctx.fillText(titleText, card.x + 34, card.y + headerH / 2, titleMaxW)

    // Body fallback content
    const bodyX = card.x + 14
    const bodyY = card.y + headerH + 12
    const bodyW = Math.max(16, card.width - 28)
    const bodyH = Math.max(0, card.height - headerH - 22)

    if (bodyH > 14) {
      if (preview?.status === 'missing_source' || preview?.status === 'missing_target') {
        drawWrappedText(
          ctx,
          preview.status === 'missing_source' ? 'Linked source not found' : 'Linked target not found',
          { x: bodyX, y: bodyY, width: bodyW, height: bodyH },
          {
            fontSize: 12,
            fontFamily: theme.uiFont,
            color: theme.quiet,
            dir: 'ltr',
            align: 'center',
            verticalAlign: 'middle',
          },
        )
      } else if (preview?.document?.excerpt) {
        drawWrappedText(
          ctx,
          preview.document.excerpt,
          { x: bodyX, y: bodyY, width: bodyW, height: bodyH },
          {
            fontSize: 13,
            fontFamily: theme.writingFont,
            color: theme.muted,
            dir: preview.document.direction ?? resolveDir(preview.document.excerpt),
            align: 'start',
            verticalAlign: 'top',
          },
        )
      } else if (card.description) {
        drawWrappedText(
          ctx,
          card.description,
          { x: bodyX, y: bodyY, width: bodyW, height: bodyH },
          {
            fontSize: 13,
            fontFamily: theme.uiFont,
            color: theme.muted,
            dir: resolveDir(card.description),
            align: 'start',
            verticalAlign: 'top',
          },
        )
      } else {
        // Subtle placeholder bars matching clean card chrome
        ctx.fillStyle = theme.dark ? 'rgba(232, 238, 255, 0.08)' : 'rgba(16, 24, 40, 0.06)'
        const rows = Math.min(4, Math.floor(bodyH / 18))
        const widths = [0.78, 0.92, 0.65, 0.5]
        for (let i = 0; i < rows; i++) {
          roundedRectPath(ctx, bodyX, bodyY + i * 18, bodyW * widths[i % widths.length], 8, 4)
          ctx.fill()
        }
      }
    }

    ctx.restore()
  })
}

// ---------------------------------------------------------------------------
// Transient Overlays (Selection, Handles, Anchors, Marquee, Previews, Focus)
// ---------------------------------------------------------------------------

function getHandles(bounds: Rect): Array<{ kind: HandleKind; x: number; y: number }> {
  const x0 = bounds.x
  const xm = bounds.x + bounds.width / 2
  const x1 = bounds.x + bounds.width
  const y0 = bounds.y
  const ym = bounds.y + bounds.height / 2
  const y1 = bounds.y + bounds.height
  return [
    { kind: 'nw', x: x0, y: y0 },
    { kind: 'n', x: xm, y: y0 },
    { kind: 'ne', x: x1, y: y0 },
    { kind: 'e', x: x1, y: ym },
    { kind: 'se', x: x1, y: y1 },
    { kind: 's', x: xm, y: y1 },
    { kind: 'sw', x: x0, y: y1 },
    { kind: 'w', x: x0, y: ym },
  ]
}

function drawSelectionOverlays(
  ctx: CanvasRenderingContext2D,
  scene: CanvasScene,
  state: CanvasRenderState,
  theme: CanvasTheme,
  zoom: number,
): void {
  const selectedIds = state.selectedIds
  if (!selectedIds || selectedIds.size === 0) return

  const selected: CanvasObject[] = []
  for (let i = 0; i < scene.objects.length; i++) {
    if (selectedIds.has(scene.objects[i].id)) selected.push(scene.objects[i])
  }
  if (selected.length === 0) return

  const invZ = 1 / zoom

  // Selection outline around each selected object
  for (let i = 0; i < selected.length; i++) {
    const obj = selected[i]
    if (obj.type === 'connector') continue
    const pad = 2 * invZ
    const r =
      obj.type === 'card'
        ? (obj.style?.cornerRadius ?? 12) + pad
        : obj.type === 'note'
          ? (obj.style?.cornerRadius ?? 8) + pad
          : 4 * invZ

    withObjectTransform(ctx, obj, () => {
      roundedRectPath(
        ctx,
        obj.x - pad,
        obj.y - pad,
        obj.width + pad * 2,
        obj.height + pad * 2,
        r,
      )
      ctx.strokeStyle = theme.accentTint
      ctx.lineWidth = 6 * invZ
      ctx.stroke()

      ctx.strokeStyle = theme.accentSolid
      ctx.lineWidth = 2 * invZ
      ctx.stroke()
    })
  }

  // Group or single resize handles (skip if editing text, only connectors, or locked)
  if (state.editingId) return
  const resizable = selected.filter(o => o.type !== 'connector' && !o.locked)
  if (resizable.length === 0) return

  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (let i = 0; i < resizable.length; i++) {
    const o = resizable[i]
    if (o.x < minX) minX = o.x
    if (o.y < minY) minY = o.y
    if (o.x + o.width > maxX) maxX = o.x + o.width
    if (o.y + o.height > maxY) maxY = o.y + o.height
  }

  const groupRect: Rect = {
    x: minX,
    y: minY,
    width: maxX - minX,
    height: maxY - minY,
  }

  if (resizable.length > 1) {
    ctx.save()
    ctx.strokeStyle = theme.accentSolid
    ctx.lineWidth = 1.25 * invZ
    applyDash(ctx, 'dashed', 1.25 * invZ)
    ctx.strokeRect(groupRect.x, groupRect.y, groupRect.width, groupRect.height)
    applyDash(ctx, 'solid', 1)
    ctx.restore()
  }

  const handleSize = 8 * invZ
  const half = handleSize / 2
  const handles = getHandles(groupRect)
  ctx.save()
  ctx.fillStyle = theme.handleFill
  ctx.strokeStyle = theme.accentSolid
  ctx.lineWidth = 1.5 * invZ
  for (let i = 0; i < handles.length; i++) {
    const h = handles[i]
    roundedRectPath(ctx, h.x - half, h.y - half, handleSize, handleSize, 2 * invZ)
    ctx.fill()
    ctx.stroke()
  }
  ctx.restore()
}

function drawConnectorAnchors(
  ctx: CanvasRenderingContext2D,
  objectMap: ReadonlyMap<string, CanvasObject>,
  state: CanvasRenderState,
  theme: CanvasTheme,
  zoom: number,
): void {
  const targetId =
    state.showConnectorAnchorsForId ??
    (state.activeTool === 'connector' ? state.hoveredId : null)
  if (!targetId && !state.snappedAnchor) return

  const invZ = 1 / zoom
  if (targetId) {
    const obj = objectMap.get(targetId)
    if (obj && obj.type !== 'connector' && obj.type !== 'stroke') {
      const center: Point = { x: obj.x + obj.width / 2, y: obj.y + obj.height / 2 }
      const rot = obj.rotation ?? 0
      const anchors = [
        rotatePt({ x: obj.x + obj.width / 2, y: obj.y }, center, rot),
        rotatePt({ x: obj.x + obj.width, y: obj.y + obj.height / 2 }, center, rot),
        rotatePt({ x: obj.x + obj.width / 2, y: obj.y + obj.height }, center, rot),
        rotatePt({ x: obj.x, y: obj.y + obj.height / 2 }, center, rot),
      ]
      ctx.save()
      for (let i = 0; i < anchors.length; i++) {
        ctx.beginPath()
        ctx.arc(anchors[i].x, anchors[i].y, 4.5 * invZ, 0, Math.PI * 2)
        ctx.fillStyle = theme.handleFill
        ctx.fill()
        ctx.strokeStyle = theme.accentSolid
        ctx.lineWidth = 1.5 * invZ
        ctx.stroke()
      }
      ctx.restore()
    }
  }

  if (state.snappedAnchor) {
    const a = state.snappedAnchor
    ctx.save()
    ctx.beginPath()
    ctx.arc(a.x, a.y, 7 * invZ, 0, Math.PI * 2)
    ctx.fillStyle = theme.accentTint
    ctx.fill()
    ctx.beginPath()
    ctx.arc(a.x, a.y, 4.5 * invZ, 0, Math.PI * 2)
    ctx.fillStyle = theme.accentSolid
    ctx.fill()
    ctx.restore()
  }
}

function drawFocusIndicator(
  ctx: CanvasRenderingContext2D,
  objectMap: ReadonlyMap<string, CanvasObject>,
  state: CanvasRenderState,
  theme: CanvasTheme,
  zoom: number,
): void {
  if (!state.focusedId) return
  if (state.selectedIds?.has(state.focusedId)) return
  const obj = objectMap.get(state.focusedId)
  if (!obj) return
  const invZ = 1 / zoom
  const pad = 4 * invZ

  withObjectTransform(ctx, obj, () => {
    roundedRectPath(
      ctx,
      obj.x - pad,
      obj.y - pad,
      obj.width + pad * 2,
      obj.height + pad * 2,
      6 * invZ,
    )
    ctx.fillStyle = theme.accentTint
    ctx.fill()
    ctx.strokeStyle = theme.accent
    ctx.lineWidth = 1.5 * invZ
    ctx.stroke()
  })
}

function drawTransientPreviews(
  ctx: CanvasRenderingContext2D,
  state: CanvasRenderState,
  theme: CanvasTheme,
  zoom: number,
): void {
  const invZ = 1 / zoom

  // Marquee selection rectangle
  if (state.marqueeRect) {
    const m = state.marqueeRect
    ctx.save()
    ctx.fillStyle = theme.selectionFill
    ctx.fillRect(m.x, m.y, m.width, m.height)
    ctx.strokeStyle = theme.accentSolid
    ctx.lineWidth = 1.25 * invZ
    ctx.strokeRect(m.x, m.y, m.width, m.height)
    ctx.restore()
  }

  // Active freehand pen stroke preview
  if (state.activeStroke && state.activeStroke.points.length > 0) {
    const s = state.activeStroke
    ctx.save()
    if (s.opacity !== undefined && s.opacity < 1) {
      ctx.globalAlpha *= s.opacity
    }
    drawInkRibbon(ctx, 0, 0, s.points, s.color, s.width, zoom)
    ctx.restore()
  }

  // Active connector drag preview
  if (state.activeConnector) {
    const ac = state.activeConnector
    const previewConn: ConnectorObject = {
      id: '__preview_conn__',
      type: 'connector',
      x: 0,
      y: 0,
      width: 0,
      height: 0,
      from: { x: ac.from.x, y: ac.from.y },
      to: { x: ac.to.x, y: ac.to.y },
      routing: ac.routing ?? 'curved',
      endArrow: 'arrow',
      style: {
        strokeColor: ac.color || theme.accentSolid,
        strokeWidth: ac.strokeWidth ?? 2,
        dash: 'dashed',
      },
    }
    drawConnector(ctx, previewConn, new Map(), theme, {
      hideLabel: true,
      isLod: false,
      isHovered: false,
      animate: false,
    })
  }

  // Eraser swipe trail & cursor
  if (state.eraserTrail && state.eraserTrail.length > 0) {
    const pts = state.eraserTrail
    const radius = state.eraserRadius ?? 10
    ctx.save()
    if (pts.length >= 2) {
      ctx.beginPath()
      ctx.moveTo(pts[0].x, pts[0].y)
      for (let i = 1; i < pts.length; i++) {
        ctx.lineTo(pts[i].x, pts[i].y)
      }
      ctx.strokeStyle = theme.dark ? 'rgba(242, 139, 130, 0.28)' : 'rgba(217, 48, 37, 0.18)'
      ctx.lineWidth = radius * 2
      ctx.lineCap = 'round'
      ctx.lineJoin = 'round'
      ctx.stroke()
    }
    const tip = pts[pts.length - 1]
    ctx.beginPath()
    ctx.arc(tip.x, tip.y, radius, 0, Math.PI * 2)
    ctx.strokeStyle = theme.dark ? 'rgba(242, 139, 130, 0.7)' : 'rgba(217, 48, 37, 0.55)'
    ctx.lineWidth = 1.5 * invZ
    ctx.stroke()
    ctx.restore()
  }
}

// ---------------------------------------------------------------------------
// Main Entry Point
// ---------------------------------------------------------------------------

export function renderCanvas(
  ctx: CanvasRenderingContext2D,
  viewport: CanvasViewport,
  scene: CanvasScene,
  state: CanvasRenderState,
): RenderMetrics {
  const theme = state.theme ?? DEFAULT_THEME
  const camera = state.camera
  const zoom = camera.zoom > 0 ? camera.zoom : 1
  const dpr = viewport.dpr && viewport.dpr > 0 ? viewport.dpr : 1
  const lodZoom = state.lodZoomThreshold ?? DEFAULT_LOD_ZOOM
  const lodActive = zoom < lodZoom
  const layer = state.layer ?? 'all'

  ctx.save()
  if (typeof ctx.setTransform === 'function') {
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
  }

  // 1. Background + adaptive dot/grid pattern in screen coordinates (or transparent clear for foreground/transparent pass)
  if (layer === 'foreground' || state.transparentBackground) {
    ctx.clearRect(0, 0, viewport.width, viewport.height)
  } else {
    drawBackground(ctx, viewport, scene, camera, theme)
  }

  // 2. Determine visible objects via SpatialIndex (or fallback)
  const pad = 48 / zoom
  const queryRect: Rect = {
    x: camera.x - pad,
    y: camera.y - pad,
    width: viewport.width / zoom + pad * 2,
    height: viewport.height / zoom + pad * 2,
  }

  const visibleObjects = state.spatialIndex
    ? state.spatialIndex.queryRect(queryRect)
    : scene.objects

  const objectMap: ReadonlyMap<string, CanvasObject> =
    state.connectorTargets ?? state.spatialIndex?.getObjectMap?.() ??
    (() => {
      const m = new Map<string, CanvasObject>()
      for (let i = 0; i < scene.objects.length; i++) m.set(scene.objects[i].id, scene.objects[i])
      return m
    })()

  const overlayIds = state.domOverlayIds ?? state.domOverlayCardIds
  const animateConnectors = state.animateConnectors !== false
  const hoveredConnectorId = state.hoveredConnectorId ?? (state.activeTool === 'select' ? state.hoveredId : null)

  // Collect visible DOM overlay objects (cards, notes, text) with their z-indices so
  // Canvas2D objects interleaved between them stay behind any later overlapping DOM overlay.
  const domOverlays: Array<{ idx: number; bounds: Rect }> = []
  if (layer !== 'all' && overlayIds && overlayIds.size > 0) {
    for (let i = 0; i < visibleObjects.length; i++) {
      if (overlayIds.has(visibleObjects[i].id)) {
        const c = visibleObjects[i]
        domOverlays.push({ idx: i, bounds: { x: c.x, y: c.y, width: c.width, height: c.height } })
      }
    }
  }
  const firstDomIdx = domOverlays.length > 0 ? domOverlays[0].idx : -1
  const lastDomIdx = domOverlays.length > 0 ? domOverlays[domOverlays.length - 1].idx : -1

  // 3. Apply camera world-to-screen transform
  ctx.save()
  ctx.scale(zoom, zoom)
  ctx.translate(-camera.x, -camera.y)

  // 4. Draw visible objects in strict back-to-front z-order
  for (let i = 0; i < visibleObjects.length; i++) {
    const obj = visibleObjects[i]
    const isDomOverlay = Boolean(overlayIds?.has(obj.id))
    if (layer !== 'all' && firstDomIdx >= 0) {
      let isForegroundObj = false
      if (!isDomOverlay && i > firstDomIdx) {
        if (i > lastDomIdx) {
          isForegroundObj = true
        } else {
          // Interleaved between DOM overlays: only promote to foreground if it overlaps an
          // earlier DOM overlay and does NOT overlap any DOM overlay above it in z-order.
          const objBounds = simpleObjRect(obj, objectMap)
          let overlapsBelow = false
          let overlapsAbove = false
          for (let c = 0; c < domOverlays.length; c++) {
            const dc = domOverlays[c]
            if (dc.idx < i && !overlapsBelow && rectsOverlap2d(objBounds, dc.bounds)) {
              overlapsBelow = true
            } else if (dc.idx > i && rectsOverlap2d(objBounds, dc.bounds)) {
              overlapsAbove = true
              break
            }
          }
          isForegroundObj = overlapsBelow && !overlapsAbove
        }
      }
      if (layer === 'background' && isForegroundObj) continue
      if (layer === 'foreground' && !isForegroundObj) continue
    } else if (layer === 'foreground') {
      continue
    }
    const isEditing = state.editingId === obj.id
    switch (obj.type) {
      case 'frame':
        drawFrame(ctx, obj, theme, isEditing)
        break
      case 'shape':
        drawShape(ctx, obj, theme, isEditing)
        break
      case 'note':
        if (!isDomOverlay) drawNote(ctx, obj, theme, isEditing, lodActive)
        break
      case 'text':
        if (!isDomOverlay) drawTextObject(ctx, obj, theme, isEditing, lodActive)
        break
      case 'stroke':
        drawStroke(ctx, obj, theme, zoom)
        break
      case 'connector':
        drawConnector(ctx, obj, objectMap, theme, {
          hideLabel: isEditing,
          isLod: lodActive,
          isHovered: hoveredConnectorId === obj.id,
          animate: animateConnectors,
          animationTimeMs: state.animationTimeMs,
        })
        break
      case 'card':
        drawCard(
          ctx,
          obj,
          theme,
          lodActive,
          state.cardPreviews?.get(obj.id),
          isDomOverlay,
          state.cardImages?.get(obj.id),
        )
        break
      case 'unknown':
        // Render subtle placeholder box for forward-compatible unknown objects
        withObjectTransform(ctx, obj, () => {
          roundedRectPath(ctx, obj.x, obj.y, obj.width, obj.height, 8)
          ctx.fillStyle = theme.frameFill
          ctx.fill()
          ctx.strokeStyle = theme.frameBorder
          ctx.lineWidth = 1
          applyDash(ctx, 'dashed', 1)
          ctx.stroke()
          applyDash(ctx, 'solid', 1)
        })
        break
    }
  }

  // 5. Transient overlays (drawn on foreground pass when split, or base pass when 'all')
  if (layer !== 'background') {
    drawFocusIndicator(ctx, objectMap, state, theme, zoom)
    drawSelectionOverlays(ctx, scene, state, theme, zoom)
    drawConnectorAnchors(ctx, objectMap, state, theme, zoom)
    drawTransientPreviews(ctx, state, theme, zoom)
  }

  ctx.restore()
  ctx.restore()

  return {
    visibleCount: visibleObjects.length,
    totalCount: scene.objects.length,
    lodActive,
  }
}
