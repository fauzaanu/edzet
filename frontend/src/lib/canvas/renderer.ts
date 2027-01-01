/**
 * Pure Canvas2D viewport renderer for Edzet Canvas.
 * Renders adaptive dot/line grids, frames, shapes, sticky notes, text,
 * pressure-sensitive variable-width ink strokes, straight/curved/elbow
 * connectors, linked card shells & distant LOD, and transient overlays.
 * Supports light/dark themes and bidirectional English LTR + Dhivehi Thaana RTL.
 * Zero Svelte or DOM dependencies.
 */

import {
  computeSceneBounds, connectorControlPoints, ELBOW_CORNER_RADIUS, evalCubicBezier,
  getObjectAnchors, getResizeHandles, isThaanaText, resolveTextDir, sampleElbowPolyline,
} from './geometry'
import { LIGHT_CANVAS_THEME, resolveInk, resolveNoteSwatch } from './types'
import type {
  CameraState,
  CanvasObject,
  CanvasScene,
  CanvasTheme,
  CardObject,
  CardPreview,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  FrameObject,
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
  layer?: 'all' | 'background' | 'foreground' | 'interleaved'
  /** Pre-partitioned slice. Avoid re-querying the scene for each pass. */
  layerObjects?: readonly CanvasObject[]
  /** When true, clears to transparent instead of filling theme.background or drawing grid/dots (used by PNG transparent export). */
  transparentBackground?: boolean
}

export interface RenderMetrics {
  visibleCount: number
  totalCount: number
  lodActive: boolean
}

export function resolveFontFamily(family: string | undefined, theme: CanvasTheme): string {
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

const graphemes = typeof Intl.Segmenter === 'function'
  ? new Intl.Segmenter(undefined, { granularity: 'grapheme' }) : undefined

export function wrapTextLinesWithDir(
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
    const paraDir = baseDir === 'auto' ? resolveTextDir(para, 'auto') : baseDir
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
        continue
      }
      if (current.trimEnd()) lines.push({ text: current.trimEnd(), dir: paraDir })
      current = part.trimStart()
      if (measureWidth(ctx, current) <= limit) continue
      const clusters = graphemes
        ? Array.from(graphemes.segment(current), item => item.segment)
        : Array.from(current)
      current = ''
      for (const cluster of clusters) {
        if (current && measureWidth(ctx, current + cluster) > limit) {
          lines.push({ text: current, dir: paraDir })
          current = ''
        }
        current += cluster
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

  const isThaana = isThaanaText(text)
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
      const dir = resolveTextDir(frame.title, frame.dir)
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
      const dir = resolveTextDir(shape.label, shape.dir)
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
    const swatch = resolveNoteSwatch(note.style?.noteColor, theme.dark)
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

/** Shared curved, pressure-weighted outline for live, raster and vector ink. */
export function traceInkRibbon(
  ctx: Pick<CanvasRenderingContext2D, 'moveTo' | 'quadraticCurveTo' | 'closePath' | 'arc'>,
  originX: number,
  originY: number,
  points: readonly StrokePoint[],
  baseWidth: number,
): void {
  const count = points.length
  if (!count) return
  if (count === 1) {
    const [x, y, pressure] = points[0]
    ctx.arc(originX + x, originY + y, Math.max(0.75, baseWidth * (0.2 + 0.425 * pressure)), 0, 2 * Math.PI)
    return
  }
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

  // Midpoints give adjacent quadratics a common tangent. Curve around each
  // tip as part of the outline, so distant caps never share a filled chord.
  const end = count - 1
  ctx.moveTo((leftX[0] + leftX[1]) / 2, (leftY[0] + leftY[1]) / 2)
  for (let i = 1; i < end; i++) {
    ctx.quadraticCurveTo(leftX[i], leftY[i], (leftX[i] + leftX[i + 1]) / 2, (leftY[i] + leftY[i + 1]) / 2)
  }
  ctx.quadraticCurveTo(leftX[end], leftY[end], xs[end] + leftY[end] - ys[end], ys[end] - leftX[end] + xs[end])
  for (let i = end; i > 0; i--) {
    ctx.quadraticCurveTo(rightX[i], rightY[i], (rightX[i] + rightX[i - 1]) / 2, (rightY[i] + rightY[i - 1]) / 2)
  }
  ctx.quadraticCurveTo(rightX[0], rightY[0], xs[0] + rightY[0] - ys[0], ys[0] - rightX[0] + xs[0])
  ctx.quadraticCurveTo(leftX[0], leftY[0], (leftX[0] + leftX[1]) / 2, (leftY[0] + leftY[1]) / 2)
  ctx.closePath()
}

function drawInkRibbon(ctx: CanvasRenderingContext2D, x: number, y: number,
  points: readonly StrokePoint[], color: string, width: number): void {
  ctx.beginPath()
  traceInkRibbon(ctx, x, y, points, width)
  ctx.fillStyle = color
  ctx.fill()
}

function drawStroke(
  ctx: CanvasRenderingContext2D,
  stroke: StrokeObject,
  theme: CanvasTheme,
): void {
  withObjectTransform(ctx, stroke, () => {
    const color = resolveInk(stroke.style?.strokeColor, theme)
    const baseWidth = stroke.style?.strokeWidth ?? 2.5
    drawInkRibbon(ctx, stroke.x, stroke.y, stroke.points, color, baseWidth)
  })
}

// ---------------------------------------------------------------------------
// Connector Rendering
// ---------------------------------------------------------------------------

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

  const { from, to, routing, cp1, cp2, waypoints: elbowPts, midpoint: mid,
    startTangent: startTan, endTangent: endTan } = connectorControlPoints(conn, objectMap)

  const baseColor = conn.style?.strokeColor || theme.connectorDefault
  const color = opts.isHovered && !conn.style?.strokeColor ? theme.accentSolid : baseColor
  const baseStrokeWidth = conn.style?.strokeWidth ?? 1.85
  const strokeWidth = opts.isHovered ? baseStrokeWidth + 0.75 : baseStrokeWidth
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
      rawPts = sampleElbowPolyline(elbowPts, ELBOW_CORNER_RADIUS)
    } else if (cp1 && cp2) {
      const steps = 40
      rawPts = new Array<Point>(steps + 1)
      for (let i = 0; i <= steps; i++) {
        rawPts[i] = evalCubicBezier(from, cp1, cp2, to, i / steps)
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
        dir: resolveTextDir(conn.label, conn.dir),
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
            dir: preview.document.direction ?? resolveTextDir(preview.document.excerpt),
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
            dir: resolveTextDir(card.description),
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

function drawSelectionOverlays(
  ctx: CanvasRenderingContext2D,
  objectMap: ReadonlyMap<string, CanvasObject>,
  state: CanvasRenderState,
  theme: CanvasTheme,
  zoom: number,
): void {
  const selectedIds = state.selectedIds
  if (!selectedIds || selectedIds.size === 0) return

  const selected: CanvasObject[] = []
  for (const id of selectedIds) {
    const obj = objectMap.get(id)
    if (obj) selected.push(obj)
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

  const groupRect = resizable.length === 1 ? resizable[0] : computeSceneBounds(resizable)!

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
  const handles = getResizeHandles(groupRect)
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
      const anchors = getObjectAnchors(obj)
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
    drawInkRibbon(ctx, 0, 0, s.points, resolveInk(s.color, theme), s.width)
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
  const theme = state.theme ?? LIGHT_CANVAS_THEME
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
  if (layer === 'foreground' || layer === 'interleaved' || state.transparentBackground) {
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

  const visibleObjects = state.layerObjects ?? state.spatialIndex?.queryRect(queryRect) ?? scene.objects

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

  // 3. Apply camera world-to-screen transform
  ctx.save()
  ctx.scale(zoom, zoom)
  ctx.translate(-camera.x, -camera.y)

  // 4. Draw visible objects in strict back-to-front z-order
  for (let i = 0; i < visibleObjects.length; i++) {
    const obj = visibleObjects[i]
    const isDomOverlay = Boolean(overlayIds?.has(obj.id))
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
        drawStroke(ctx, obj, theme)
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
  if (layer === 'foreground' || layer === 'all') {
    drawFocusIndicator(ctx, objectMap, state, theme, zoom)
    drawSelectionOverlays(ctx, objectMap, state, theme, zoom)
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

/** One linear walk, one cropped surface per contiguous run between DOM nodes. */
export function partitionCanvasLayers(objects: readonly CanvasObject[], domIds: ReadonlySet<string>) {
  const background: CanvasObject[] = []
  const middle: CanvasObject[][] = []
  let run = background
  for (const obj of objects) {
    if (!domIds.has(obj.id)) {
      run.push(obj)
      continue
    }
    if (run !== background && run.length) middle.push(run)
    run = []
  }
  return { background, middle, foreground: run === background ? [] : run }
}

export function paintIntermediateLayers(
  host: HTMLElement,
  runs: readonly CanvasObject[][],
  zIndex: ReadonlyMap<string, number>,
  viewport: CanvasViewport,
  scene: CanvasScene,
  state: CanvasRenderState,
  targets: ReadonlyMap<string, CanvasObject>,
): void {
  const { camera } = state
  const { zoom } = camera
  const dpr = viewport.dpr ?? 1
  let index = 0
  for (const objects of runs) {
    const b = computeSceneBounds(objects, targets)
    if (!b) continue
    // Leave room for shadows, arrowheads and the label pill.
    let pad = 24
    for (const obj of objects) {
      if (obj.type === 'connector' && obj.label) pad = Math.max(pad, obj.label.length * (obj.style?.fontSize ?? 13))
      pad = Math.max(pad, obj.style?.strokeWidth ?? 0)
    }
    const x = Math.max(0, Math.floor((b.x - camera.x - pad) * zoom))
    const y = Math.max(0, Math.floor((b.y - camera.y - pad) * zoom))
    const width = Math.min(viewport.width, Math.ceil((b.x + b.width - camera.x + pad) * zoom)) - x
    const height = Math.min(viewport.height, Math.ceil((b.y + b.height - camera.y + pad) * zoom)) - y
    if (width <= 0 || height <= 0) continue

    let surface = host.children[index++] as HTMLCanvasElement | undefined
    if (!surface) {
      surface = document.createElement('canvas')
      surface.style.cssText = 'position:absolute;pointer-events:none'
      host.appendChild(surface)
    }
    surface.style.zIndex = String(zIndex.get(objects[0].id))
    surface.style.left = x + 'px'
    surface.style.top = y + 'px'
    const w = Math.ceil(width * dpr), h = Math.ceil(height * dpr)
    if (surface.width !== w) surface.width = w
    if (surface.height !== h) surface.height = h
    surface.style.width = w / dpr + 'px'
    surface.style.height = h / dpr + 'px'
    const ctx = surface.getContext('2d')
    if (ctx) renderCanvas(ctx, { width: w / dpr, height: h / dpr, dpr }, scene, {
      ...state, layer: 'interleaved', layerObjects: objects, connectorTargets: targets,
      camera: { x: camera.x + x / zoom, y: camera.y + y / zoom, zoom },
    })
  }
  while (host.children.length > index) host.lastElementChild?.remove()
}
