/**
 * High-resolution offscreen whole-canvas (or selection) snapshot compositor
 * for Edzet Canvas PDF, JPEG, and PNG exports.
 *
 * Pure geometry, selection, scaling, and formatting helpers are exported at the
 * top level with zero DOM/Svelte imports so Node unit tests can import them
 * directly. DOM/Svelte/modern-screenshot modules are loaded lazily inside
 * `captureCanvasSnapshot`.
 */

import type { DesktopCardPreview } from './api'
import type {
  CameraState,
  CanvasObject,
  CanvasScene,
  CardObject,
  ConnectorEnd,
  ConnectorObject,
  NoteObject,
  Point,
  Rect,
  TextObject,
} from './types'

export const MAX_EXPORT_DIMENSION_PX = 8192
export const MAX_EXPORT_TOTAL_PIXELS = 36_000_000
export const EMPTY_EXPORT_WIDTH = 640
export const EMPTY_EXPORT_HEIGHT = 400
export const DEFAULT_EXPORT_PADDING = 48

export type CanvasExportFormat = 'pdf' | 'jpeg' | 'png'
export type CanvasExportScope = 'all' | 'selection'
export type CanvasExportScale = 1 | 2 | 3

export interface ExportBoundsResult {
  objects: CanvasObject[]
  bounds: Rect
  paddedBounds: Rect
  worldWidth: number
  worldHeight: number
  empty: boolean
}

export interface ClampedScaleResult {
  effectiveScale: number
  widthPx: number
  heightPx: number
  clamped: boolean
}

export interface CanvasExportSnapshotOptions {
  scene: CanvasScene
  canvasId: string
  vaultPath?: string
  cardPreviews?: ReadonlyMap<string, DesktopCardPreview>
  cardImages?: ReadonlyMap<string, HTMLImageElement>
  mediaVersion?: number
  theme: 'light' | 'dark'
  scope: CanvasExportScope
  selectedIds?: ReadonlySet<string>
  scale?: CanvasExportScale | number
  /** Default true. Only PNG supports `false` for transparent background. */
  includeBackground?: boolean
  /** Default true. When false (and background is solid), forces plain theme surface without grid/dots. */
  includeGrid?: boolean
  padding?: number
  format: CanvasExportFormat
  jpegQuality?: number
  /** Optional max pixel dimension cap (e.g. for fast live thumbnail previews). */
  maxDimensionPx?: number
}

export interface CanvasSnapshotResult {
  dataUrl: string
  base64: string
  mimeType: 'image/jpeg' | 'image/png'
  widthPx: number
  heightPx: number
  worldWidth: number
  worldHeight: number
  effectiveScale: number
  objectCount: number
  clamped: boolean
}

// ---------------------------------------------------------------------------
// Pure Testable Helpers
// ---------------------------------------------------------------------------

/**
 * Selects target objects for export in strict original `scene.objects` z-order.
 * For `scope === 'selection'`, includes all selected objects plus any connector
 * whose BOTH endpoints are attached to selected objects.
 */
export function selectExportObjects(
  scene: CanvasScene,
  scope: CanvasExportScope,
  selectedIds?: ReadonlySet<string>,
): CanvasObject[] {
  if (scope !== 'selection' || !selectedIds || selectedIds.size === 0) {
    return [...scene.objects]
  }
  const out: CanvasObject[] = []
  for (let i = 0; i < scene.objects.length; i++) {
    const obj = scene.objects[i]
    if (selectedIds.has(obj.id)) {
      out.push(obj)
      continue
    }
    if (
      obj.type === 'connector' &&
      obj.from.objectId &&
      obj.to.objectId &&
      selectedIds.has(obj.from.objectId) &&
      selectedIds.has(obj.to.objectId)
    ) {
      out.push(obj)
    }
  }
  return out
}

const DEG_TO_RAD = Math.PI / 180

function rotatePt(pt: Point, center: Point, deg: number): Point {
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

function resolveEndPt(
  end: ConnectorEnd,
  objectMap: ReadonlyMap<string, CanvasObject>,
): Point {
  if (end.objectId) {
    const target = objectMap.get(end.objectId)
    if (target) {
      const ax =
        end.anchorX !== undefined
          ? end.anchorX
          : end.side === 'left'
            ? 0
            : end.side === 'right'
              ? 1
              : 0.5
      const ay =
        end.anchorY !== undefined
          ? end.anchorY
          : end.side === 'top'
            ? 0
            : end.side === 'bottom'
              ? 1
              : 0.5
      const raw: Point = {
        x: target.x + ax * target.width,
        y: target.y + ay * target.height,
      }
      return target.rotation
        ? rotatePt(raw, { x: target.x + target.width / 2, y: target.y + target.height / 2 }, target.rotation)
        : raw
    }
  }
  return { x: end.x, y: end.y }
}

function measureObjectBounds(
  obj: CanvasObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): Rect {
  if (obj.type === 'connector') {
    const c = obj as ConnectorObject
    const a = resolveEndPt(c.from, objectMap)
    const b = resolveEndPt(c.to, objectMap)
    const pad = Math.max(12, (c.style?.strokeWidth ?? 2) * 3)
    const minX = Math.min(a.x, b.x) - pad
    const minY = Math.min(a.y, b.y) - pad
    const maxX = Math.max(a.x, b.x) + pad
    const maxY = Math.max(a.y, b.y) + pad
    return { x: minX, y: minY, width: Math.max(1, maxX - minX), height: Math.max(1, maxY - minY) }
  }

  if (obj.type === 'stroke') {
    const pad = (obj.style?.strokeWidth ?? 2.5) / 2
    if (obj.width === 0 && obj.height === 0 && obj.points.length > 0) {
      let minX = Infinity
      let minY = Infinity
      let maxX = -Infinity
      let maxY = -Infinity
      for (let i = 0; i < obj.points.length; i++) {
        const px = obj.x + obj.points[i][0]
        const py = obj.y + obj.points[i][1]
        if (px < minX) minX = px
        if (px > maxX) maxX = px
        if (py < minY) minY = py
        if (py > maxY) maxY = py
      }
      return {
        x: minX - pad,
        y: minY - pad,
        width: maxX - minX + pad * 2,
        height: maxY - minY + pad * 2,
      }
    }
    return {
      x: obj.x - pad,
      y: obj.y - pad,
      width: obj.width + pad * 2,
      height: obj.height + pad * 2,
    }
  }

  if (!obj.rotation) {
    return { x: obj.x, y: obj.y, width: obj.width, height: obj.height }
  }

  const center: Point = { x: obj.x + obj.width / 2, y: obj.y + obj.height / 2 }
  const corners = [
    rotatePt({ x: obj.x, y: obj.y }, center, obj.rotation),
    rotatePt({ x: obj.x + obj.width, y: obj.y }, center, obj.rotation),
    rotatePt({ x: obj.x + obj.width, y: obj.y + obj.height }, center, obj.rotation),
    rotatePt({ x: obj.x, y: obj.y + obj.height }, center, obj.rotation),
  ]
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (const pt of corners) {
    if (pt.x < minX) minX = pt.x
    if (pt.x > maxX) maxX = pt.x
    if (pt.y < minY) minY = pt.y
    if (pt.y > maxY) maxY = pt.y
  }
  return { x: minX, y: minY, width: maxX - minX, height: maxY - minY }
}

/**
 * Computes exact world bounds and padded export dimensions for the whole board
 * or current selection. Extends top bounds for frame header pills so frame
 * titles never clip, and falls back to a clean 640x400 empty board.
 */
export function computeExportBounds(
  scene: CanvasScene,
  scope: CanvasExportScope = 'all',
  selectedIds?: ReadonlySet<string>,
  padding = DEFAULT_EXPORT_PADDING,
): ExportBoundsResult {
  const pad = Number.isFinite(padding) && padding >= 0 ? padding : DEFAULT_EXPORT_PADDING
  const objects = selectExportObjects(scene, scope, selectedIds)
  if (objects.length === 0) {
    const fallback: Rect = { x: 0, y: 0, width: EMPTY_EXPORT_WIDTH, height: EMPTY_EXPORT_HEIGHT }
    return {
      objects: [],
      bounds: fallback,
      paddedBounds: fallback,
      worldWidth: EMPTY_EXPORT_WIDTH,
      worldHeight: EMPTY_EXPORT_HEIGHT,
      empty: true,
    }
  }

  const fullMap = new Map<string, CanvasObject>()
  for (let i = 0; i < scene.objects.length; i++) {
    fullMap.set(scene.objects[i].id, scene.objects[i])
  }
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity

  for (let i = 0; i < objects.length; i++) {
    const obj = objects[i]
    const b = measureObjectBounds(obj, fullMap)
    let topY = b.y
    if (obj.type === 'frame' && obj.title) {
      const fontSize = obj.style?.fontSize ?? 13
      const pillH = Math.max(24, fontSize + 10)
      topY = Math.min(topY, b.y - pillH - 6)
    }
    if (b.x < minX) minX = b.x
    if (topY < minY) minY = topY
    if (b.x + b.width > maxX) maxX = b.x + b.width
    if (b.y + b.height > maxY) maxY = b.y + b.height
  }

  if (!Number.isFinite(minX) || !Number.isFinite(minY)) {
    const fallback: Rect = { x: 0, y: 0, width: EMPTY_EXPORT_WIDTH, height: EMPTY_EXPORT_HEIGHT }
    return {
      objects,
      bounds: fallback,
      paddedBounds: fallback,
      worldWidth: EMPTY_EXPORT_WIDTH,
      worldHeight: EMPTY_EXPORT_HEIGHT,
      empty: true,
    }
  }

  const rawW = Math.max(1, maxX - minX)
  const rawH = Math.max(1, maxY - minY)
  const bounds: Rect = { x: minX, y: minY, width: rawW, height: rawH }
  const worldWidth = Math.max(1, Math.ceil(rawW + pad * 2))
  const worldHeight = Math.max(1, Math.ceil(rawH + pad * 2))
  const paddedBounds: Rect = {
    x: minX - pad,
    y: minY - pad,
    width: worldWidth,
    height: worldHeight,
  }

  return {
    objects,
    bounds,
    paddedBounds,
    worldWidth,
    worldHeight,
    empty: false,
  }
}

/**
 * Computes a memory-safe pixel scale for WKWebView / Chromium canvases so
 * neither dimension exceeds `maxDim` (default 8192) nor total pixels exceed
 * `maxPixels` (default 36 MP).
 */
export function computeClampedExportScale(
  worldWidth: number,
  worldHeight: number,
  requestedScale = 2,
  maxDim = MAX_EXPORT_DIMENSION_PX,
  maxPixels = MAX_EXPORT_TOTAL_PIXELS,
): ClampedScaleResult {
  const safeW = Number.isFinite(worldWidth) && worldWidth > 0 ? worldWidth : EMPTY_EXPORT_WIDTH
  const safeH = Number.isFinite(worldHeight) && worldHeight > 0 ? worldHeight : EMPTY_EXPORT_HEIGHT
  const req = Number.isFinite(requestedScale) && requestedScale > 0 ? requestedScale : 2
  const dimCap = Math.max(64, maxDim)
  const areaCap = Math.max(4096, maxPixels)

  const maxByDim = dimCap / Math.max(safeW, safeH)
  const maxByArea = Math.sqrt(areaCap / (safeW * safeH))
  const effectiveScale = Math.max(0.05, Math.min(req, maxByDim, maxByArea))
  const widthPx = Math.max(1, Math.min(dimCap, Math.round(safeW * effectiveScale)))
  const heightPx = Math.max(1, Math.min(dimCap, Math.round(safeH * effectiveScale)))
  const clamped = effectiveScale < req - 1e-6

  return { effectiveScale, widthPx, heightPx, clamped }
}

/** Formats export pixel dimensions cleanly for the modal readout. */
export function formatPixelSummary(widthPx: number, heightPx: number): string {
  const w = Math.max(1, Math.round(widthPx))
  const h = Math.max(1, Math.round(heightPx))
  return `${w} × ${h} px`
}

/** Extracts raw base64 payload from a data URL. */
export function dataUrlToBase64(dataUrl: string): string {
  const comma = dataUrl.indexOf(',')
  return comma >= 0 ? dataUrl.slice(comma + 1) : dataUrl
}

/** Produces a clean user-facing export filename with normalized extension. */
export function sanitizeExportFilename(title: string, ext: string): string {
  const normExt = ext ? (ext.startsWith('.') ? ext.toLowerCase() : `.${ext.toLowerCase()}`) : ''
  let base = (title || '').trim()
  if (normExt && base.toLowerCase().endsWith(normExt)) {
    base = base.slice(0, -normExt.length).trim()
  }
  base = base
    .replace(/[\\/:*?"<>|\u0000-\u001f]+/g, ' ')
    .replace(/\s+/g, ' ')
    .replace(/^[. ]+|[. ]+$/g, '')
    .slice(0, 100)
  return `${base || 'canvas'}${normExt}`
}

// ---------------------------------------------------------------------------
// Offscreen 3-Layer High-Resolution Snapshot Compositor
// ---------------------------------------------------------------------------

const TRANSPARENT_GIF = 'data:image/gif;base64,R0lGODlhAQABAAD/ACwAAAAAAQABAAACADs='
const NOOP = () => {}

function nextFrame(): Promise<void> {
  return new Promise(resolve => {
    if (typeof requestAnimationFrame === 'function') {
      requestAnimationFrame(() => resolve())
    } else {
      setTimeout(resolve, 16)
    }
  })
}

async function waitForFontsAndImages(container: HTMLElement, timeoutMs = 2500): Promise<void> {
  const tasks: Promise<unknown>[] = []

  if (typeof document !== 'undefined' && document.fonts?.ready) {
    tasks.push(
      Promise.race([
        document.fonts.ready.catch(() => undefined),
        new Promise(resolve => setTimeout(resolve, Math.min(1500, timeoutMs))),
      ]),
    )
  }

  const imgs = Array.from(container.querySelectorAll('img'))
  for (const img of imgs) {
    // Offscreen containers at left:-99999px never intersect the viewport, so
    // Markdown's `loading="lazy"` images must be switched to eager loading.
    if (img.loading === 'lazy' || img.getAttribute('loading') === 'lazy') {
      img.loading = 'eager'
      img.setAttribute('loading', 'eager')
      const rawSrc = img.getAttribute('src')
      if (!img.complete && rawSrc) {
        img.src = rawSrc
      }
    }
    if (img.complete) {
      if (img.naturalWidth > 0 && typeof img.decode === 'function') {
        tasks.push(img.decode().catch(() => undefined))
      }
      continue
    }
    tasks.push(
      new Promise<void>(resolve => {
        const done = () => {
          img.removeEventListener('load', done)
          img.removeEventListener('error', done)
          resolve()
        }
        img.addEventListener('load', done, { once: true })
        img.addEventListener('error', done, { once: true })
      }),
    )
  }

  if (tasks.length === 0) return
  await Promise.race([
    Promise.all(tasks),
    new Promise(resolve => setTimeout(resolve, timeoutMs)),
  ])
}

function copyThemeOverridesFromLiveApp(target: HTMLElement): void {
  const liveApp = document.querySelector<HTMLElement>('.app')
  if (!liveApp) return
  const props = [
    '--accent',
    '--accent-solid',
    '--accent-tint',
    '--on-accent',
    '--ui-font',
    '--writing-font',
    '--mono-font',
    '--dhivehi-font',
    '--english-font',
  ]
  for (const prop of props) {
    const val = liveApp.style.getPropertyValue(prop)
    if (val) target.style.setProperty(prop, val)
  }
}

function isSameOriginUrl(rawUrl: string): boolean {
  if (!rawUrl || rawUrl.startsWith('/')) return true
  try {
    const parsed = new URL(rawUrl, window.location.href)
    return parsed.origin === window.location.origin
  } catch {
    return false
  }
}

async function resolveMissingCardPreviews(
  canvasId: string,
  cards: readonly CardObject[],
  existing?: ReadonlyMap<string, DesktopCardPreview>,
): Promise<Map<string, DesktopCardPreview>> {
  const merged = new Map<string, DesktopCardPreview>(existing ?? [])
  const missing = cards.filter(c => !merged.has(c.id))
  if (missing.length === 0) return merged

  const w = typeof window !== 'undefined' ? (window as unknown as { _wails?: unknown; wails?: unknown }) : null
  if (!w || (!w._wails && !w.wails)) return merged

  try {
    const { resolveCardPreview } = await import('./api')
    await Promise.race([
      Promise.all(
        missing.map(async card => {
          try {
            const preview = await resolveCardPreview(canvasId, card)
            merged.set(card.id, preview)
          } catch {
            // Keep graceful card fallback if preview cannot be resolved
          }
        }),
      ),
      new Promise(resolve => setTimeout(resolve, 2500)),
    ])
  } catch {
    // Fallback cleanly without blocking export
  }
  return merged
}

/**
 * Captures the entire canvas (or current selection) at crisp Retina resolution
 * via exact 3-layer compositing:
 * 1. Background Canvas2D (surface, dot/grid, frames, shapes, back connectors/strokes)
 * 2. Offscreen DOM overlay stack (`CanvasCardOverlay` + `CanvasRichTextOverlay` at zoom=1)
 * 3. Foreground Canvas2D (strokes, shapes, and connectors z-ordered above rich objects)
 */
export async function captureCanvasSnapshot(
  opts: CanvasExportSnapshotOptions,
): Promise<CanvasSnapshotResult> {
  if (typeof document === 'undefined') {
    throw new Error('Canvas snapshot capture requires a browser DOM')
  }

  const padding = opts.padding ?? DEFAULT_EXPORT_PADDING
  const plan = computeExportBounds(opts.scene, opts.scope, opts.selectedIds, padding)
  const requestedScale = opts.scale ?? 2
  const maxDim = opts.maxDimensionPx ?? MAX_EXPORT_DIMENSION_PX
  const sizing = computeClampedExportScale(plan.worldWidth, plan.worldHeight, requestedScale, maxDim)
  const { effectiveScale, widthPx, heightPx, clamped } = sizing
  const exportW = plan.worldWidth
  const exportH = plan.worldHeight

  const transparent = opts.format === 'png' && opts.includeBackground === false
  const includeGrid = !transparent && opts.includeGrid !== false

  const exportScene: CanvasScene = {
    version: opts.scene.version,
    objects: plan.objects,
    meta: {
      ...opts.scene.meta,
      background: includeGrid ? (opts.scene.meta?.background ?? 'dots') : 'plain',
    },
    extra: opts.scene.extra,
  }

  const cards: CardObject[] = []
  const richObjects: Array<NoteObject | TextObject> = []
  const domOverlayIds = new Set<string>()
  const zIndexMap = new Map<string, number>()

  for (let i = 0; i < exportScene.objects.length; i++) {
    const obj = exportScene.objects[i]
    zIndexMap.set(obj.id, i + 1)
    if (obj.type === 'card') {
      cards.push(obj)
      domOverlayIds.add(obj.id)
    } else if (obj.type === 'note' || obj.type === 'text') {
      richObjects.push(obj)
      domOverlayIds.add(obj.id)
    }
  }

  const resolvedPreviews =
    cards.length > 0
      ? await resolveMissingCardPreviews(opts.canvasId, cards, opts.cardPreviews)
      : new Map<string, DesktopCardPreview>(opts.cardPreviews ?? [])

  const camera: CameraState = {
    x: plan.paddedBounds.x,
    y: plan.paddedBounds.y,
    zoom: 1,
  }

  const host = document.createElement('div')
  host.className = 'canvas-export-host'
  host.setAttribute('aria-hidden', 'true')
  host.style.cssText =
    'position:fixed;left:-99999px;top:0;pointer-events:none;contain:layout style;z-index:-1;'

  // Disable entrance animations/transitions inside the offscreen capture host so
  // rich sticky notes and cards are never captured mid-fade (e.g. opacity < 1).
  const staticStyle = document.createElement('style')
  staticStyle.textContent =
    '.canvas-export-host *, .canvas-export-host *::before, .canvas-export-host *::after { animation: none !important; transition: none !important; }'
  host.appendChild(staticStyle)

  const appWrapper = document.createElement('div')
  appWrapper.className = 'app'
  appWrapper.setAttribute('data-theme', opts.theme)
  appWrapper.style.cssText = `color-scheme:${opts.theme};width:${exportW}px;height:${exportH}px;position:relative;overflow:hidden;background:transparent;`
  copyThemeOverridesFromLiveApp(appWrapper)
  host.appendChild(appWrapper)
  document.body.appendChild(host)

  const mounted: Array<{ unmount: () => void }> = []

  try {
    const [{ renderCanvas }, { resolveCanvasThemeFromElement }] = await Promise.all([
      import('./renderer'),
      import('./types'),
    ])
    const themeTokens = resolveCanvasThemeFromElement(appWrapper, opts.theme === 'dark')
    const emptySet = new Set<string>()

    const commonRenderState = {
      camera,
      theme: themeTokens,
      selectedIds: emptySet,
      hoveredId: null,
      focusedId: null,
      editingId: null,
      hoveredConnectorId: null,
      activeTool: 'select' as const,
      animateConnectors: false,
      cardPreviews: resolvedPreviews,
      cardImages: opts.cardImages,
      domOverlayIds,
      domOverlayCardIds: domOverlayIds,
      lodZoomThreshold: 0.01,
    }

    // Layer 1: Background Canvas2D
    const bgCanvas = document.createElement('canvas')
    bgCanvas.width = widthPx
    bgCanvas.height = heightPx
    const bgCtx = bgCanvas.getContext('2d')
    if (!bgCtx) throw new Error('Unable to acquire 2D context for background export layer')

    renderCanvas(
      bgCtx,
      { width: exportW, height: exportH, dpr: effectiveScale },
      exportScene,
      {
        ...commonRenderState,
        layer: domOverlayIds.size > 0 ? 'background' : 'all',
        transparentBackground: transparent,
      },
    )

    // Layer 2: DOM Rich Layer (cards, sticky notes, rich text blocks in exact z-order)
    let domCanvas: HTMLCanvasElement | null = null
    if (domOverlayIds.size > 0) {
      const domLayerEl = document.createElement('div')
      domLayerEl.className = 'dom-overlay-stack'
      domLayerEl.style.cssText =
        `position:relative;width:${exportW}px;height:${exportH}px;overflow:hidden;background:transparent;isolation:isolate;color-scheme:${opts.theme};`
      appWrapper.appendChild(domLayerEl)

      const [
        svelteMod,
        modernScreenshot,
        fontCss,
        cardOverlayMod,
        richOverlayMod,
        designRendererMod,
      ] = await Promise.all([
        import('svelte'),
        import('modern-screenshot'),
        import('../documentFonts').then(m => m.loadDocumentFontCSS()).catch(() => ''),
        cards.length > 0 ? import('./CanvasCardOverlay.svelte') : Promise.resolve(null),
        richObjects.length > 0 ? import('./CanvasRichTextOverlay.svelte') : Promise.resolve(null),
        cards.some(c => c.cardKind === 'design') ? import('../design/canvasRenderer') : Promise.resolve(null),
      ])

      if (cardOverlayMod && cards.length > 0) {
        const inst = svelteMod.mount(cardOverlayMod.default, {
          target: domLayerEl,
          props: {
            canvasId: opts.canvasId,
            vaultPath: opts.vaultPath ?? '',
            mediaVersion: opts.mediaVersion ?? 0,
            cards,
            zIndexMap,
            camera,
            selectedIds: emptySet,
            focusedId: null,
            activeTool: 'select',
            readOnly: true,
            previewsOverride: resolvedPreviews,
            staticExport: true,
            oncardpointerdown: NOOP,
            oncardcontextmenu: NOOP,
            onactivate: NOOP,
            oninspect: NOOP,
            onrelink: NOOP,
            onremove: NOOP,
            onopenparent: NOOP,
          },
        })
        mounted.push({ unmount: () => void svelteMod.unmount(inst) })
      }

      if (richOverlayMod && richObjects.length > 0) {
        const inst = svelteMod.mount(richOverlayMod.default, {
          target: domLayerEl,
          props: {
            objects: richObjects,
            zIndexMap,
            camera,
            dark: opts.theme === 'dark',
            theme: themeTokens,
            selectedIds: emptySet,
            focusedId: null,
            editingId: null,
            activeTool: 'select',
            readOnly: true,
            mediaVersion: opts.mediaVersion ?? 0,
            onobjectpointerdown: NOOP,
            onobjectdblclick: NOOP,
            onobjectcontextmenu: NOOP,
            ontoggletask: NOOP,
            onopenimage: NOOP,
            onmeasureheights: NOOP,
          },
        })
        mounted.push({ unmount: () => void svelteMod.unmount(inst) })
      }

      await svelteMod.tick()
      await nextFrame()
      await Promise.all([
        waitForFontsAndImages(domLayerEl, 2500),
        designRendererMod ? designRendererMod.waitForDesignCanvases(domLayerEl, 2500) : Promise.resolve(),
      ])
      await nextFrame()

      domCanvas = await modernScreenshot.domToCanvas(domLayerEl, {
        scale: effectiveScale,
        width: exportW,
        height: exportH,
        backgroundColor: null,
        timeout: 5000,
        font: fontCss ? { cssText: fontCss } : undefined,
        filter(node: Node) {
          if (!(node instanceof Element)) return true
          if (node.matches('button.canvas-img-expand, .card-hover-actions, .card-popover, script, iframe')) {
            return false
          }
          if (node instanceof HTMLImageElement && (!node.complete || node.naturalWidth === 0)) {
            return false
          }
          return true
        },
        fetchFn: async (url: string) => {
          if (url.startsWith('data:') || url.startsWith('blob:')) return false
          if (isSameOriginUrl(url)) return false
          return TRANSPARENT_GIF
        },
      })
    }

    // Layer 3: Foreground Canvas2D (strokes, shapes, connectors z-ordered above rich overlays)
    let fgCanvas: HTMLCanvasElement | null = null
    if (domOverlayIds.size > 0) {
      fgCanvas = document.createElement('canvas')
      fgCanvas.width = widthPx
      fgCanvas.height = heightPx
      const fgCtx = fgCanvas.getContext('2d')
      if (fgCtx) {
        renderCanvas(
          fgCtx,
          { width: exportW, height: exportH, dpr: effectiveScale },
          exportScene,
          {
            ...commonRenderState,
            layer: 'foreground',
            transparentBackground: false,
          },
        )
      }
    }

    // Master Composite
    const master = document.createElement('canvas')
    master.width = widthPx
    master.height = heightPx
    const masterCtx = master.getContext('2d')
    if (!masterCtx) throw new Error('Unable to acquire 2D context for master export canvas')

    if (!transparent) {
      masterCtx.fillStyle = themeTokens.background
      masterCtx.fillRect(0, 0, widthPx, heightPx)
    }
    masterCtx.drawImage(bgCanvas, 0, 0, widthPx, heightPx)
    if (domCanvas) {
      masterCtx.drawImage(domCanvas, 0, 0, widthPx, heightPx)
    }
    if (fgCanvas) {
      masterCtx.drawImage(fgCanvas, 0, 0, widthPx, heightPx)
    }

    const mimeType: 'image/jpeg' | 'image/png' = opts.format === 'png' ? 'image/png' : 'image/jpeg'
    const quality = Math.max(0.5, Math.min(1, opts.jpegQuality ?? 0.92))
    const dataUrl =
      mimeType === 'image/png'
        ? master.toDataURL('image/png')
        : master.toDataURL('image/jpeg', quality)

    return {
      dataUrl,
      base64: dataUrlToBase64(dataUrl),
      mimeType,
      widthPx,
      heightPx,
      worldWidth: exportW,
      worldHeight: exportH,
      effectiveScale,
      objectCount: plan.objects.length,
      clamped,
    }
  } finally {
    for (const m of mounted) {
      try {
        m.unmount()
      } catch {
        // Ignore cleanup errors
      }
    }
    host.remove()
  }
}
