/**
 * Sophisticated Canvas Auto-Flow & Smart Layout Engine for Edzet Canvas.
 *
 * Pure, deterministic, zero-DOM, zero-runtime-import module (Node-testable).
 * Implements a 4-stage layout pipeline:
 *   1. Scope, Locks & Compound Frame Grouping (recursive frame layout & snug resize)
 *   2. Topology Analysis & Layered Sugiyama Graph Layout (cycle breaking, rank
 *      assignment + compaction, 6-pass barycenter crossing minimization, fan-out
 *      wrapping, coordinate relaxation, smart connector anchor sides)
 *   3. Viewport-Optimal Preview Packing for Loose / Unconnected Items (DP balanced
 *      shelf rows & masonry columns scored by effective viewport preview scale)
 *   4. Macro-Level 2D Composition Packing & Locked-Obstacle Avoidance
 */

import type {
  CanvasObject,
  CardObject,
  ConnectorEnd,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  FrameObject,
  Point,
  Rect,
} from './types'

export type AutoFlowMode = 'smart' | 'flow-lr' | 'flow-tb' | 'grid'

export interface AutoFlowOptions {
  mode?: AutoFlowMode
  viewportWidth: number
  viewportHeight: number
  selectedIds?: ReadonlySet<string>
  gap?: number
  clusterGap?: number
  framePadding?: number
  paddingRatio?: number
}

export interface AutoFlowStats {
  frameGroups: number
  connectedClusters: number
  looseItems: number
  effectiveScaleBefore: number
  effectiveScaleAfter: number
}

export interface AutoFlowResult {
  objects: CanvasObject[]
  movedIds: string[]
  changed: boolean
  bounds: Rect | null
  stats: AutoFlowStats
}

export interface BatchPlacementItem {
  width: number
  height: number
}

export interface BatchPlacementOptions {
  viewportWidth?: number
  viewportHeight?: number
  gap?: number
  originX?: number
  originY?: number
  centerAt?: Point
}

export interface BatchPlacementResult {
  positions: Rect[]
  width: number
  height: number
}

// ---------------------------------------------------------------------------
// Constants & Pure Geometry Helpers (self-contained for Node ESM tests)
// ---------------------------------------------------------------------------

const COORD_LIMIT = 1e6
const DEG_TO_RAD = Math.PI / 180
const DEFAULT_GAP = 36
const DEFAULT_CLUSTER_GAP = 88
const DEFAULT_FRAME_PADDING = 32
const MIN_FRAME_TOP_HEADROOM = 52
const DEFAULT_PADDING_RATIO = 0.08
const MIN_FRAME_W = 160
const MIN_FRAME_H = 120

function clamp(v: number, min: number, max: number): number {
  if (v < min) return min
  if (v > max) return max
  return v
}

function clampCoord(v: number): number {
  if (!Number.isFinite(v)) return 0
  return Math.max(-COORD_LIMIT, Math.min(COORD_LIMIT, v))
}

function roundCoord(v: number): number {
  return clampCoord(Math.round(v))
}

function rotatePoint(pt: Point, center: Point, deg: number): Point {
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

function rotateVec(vec: Point, deg: number): Point {
  if (!deg) return vec
  const rad = deg * DEG_TO_RAD
  const cos = Math.cos(rad)
  const sin = Math.sin(rad)
  return {
    x: vec.x * cos - vec.y * sin,
    y: vec.x * sin + vec.y * cos,
  }
}

function normalizeVec(dx: number, dy: number, fallbackX = 1, fallbackY = 0): Point {
  const len = Math.hypot(dx, dy)
  if (len <= 1e-6) return { x: fallbackX, y: fallbackY }
  return { x: dx / len, y: dy / len }
}

function evalCubicBezier(p0: Point, cp1: Point, cp2: Point, p3: Point, t: number): Point {
  const u = 1 - t
  const tt = t * t
  const uu = u * u
  const uuu = uu * u
  const ttt = tt * t
  return {
    x: uuu * p0.x + 3 * uu * t * cp1.x + 3 * u * tt * cp2.x + ttt * p3.x,
    y: uuu * p0.y + 3 * uu * t * cp1.y + 3 * u * tt * cp2.y + ttt * p3.y,
  }
}

function sideToAnchor(side: Exclude<ConnectorSide, 'auto'>): {
  anchorX: number
  anchorY: number
  dir: Point
} {
  switch (side) {
    case 'top':
      return { anchorX: 0.5, anchorY: 0, dir: { x: 0, y: -1 } }
    case 'right':
      return { anchorX: 1, anchorY: 0.5, dir: { x: 1, y: 0 } }
    case 'bottom':
      return { anchorX: 0.5, anchorY: 1, dir: { x: 0, y: 1 } }
    case 'left':
      return { anchorX: 0, anchorY: 0.5, dir: { x: -1, y: 0 } }
  }
}

function pickAutoSide(obj: CanvasObject, toward: Point): Exclude<ConnectorSide, 'auto'> {
  const cx = obj.x + obj.width / 2
  const cy = obj.y + obj.height / 2
  const localToward = rotatePoint(toward, { x: cx, y: cy }, -(obj.rotation ?? 0))
  const dx = localToward.x - cx
  const dy = localToward.y - cy
  const hw = Math.max(obj.width / 2, 1)
  const hh = Math.max(obj.height / 2, 1)
  if (Math.abs(dx) / hw >= Math.abs(dy) / hh) {
    return dx >= 0 ? 'right' : 'left'
  }
  return dy >= 0 ? 'bottom' : 'top'
}

function resolveSingleEnd(
  end: ConnectorEnd,
  otherHint: Point,
  objectMap: ReadonlyMap<string, CanvasObject>,
): { point: Point; dir: Point | null } {
  if (end.objectId) {
    const target = objectMap.get(end.objectId)
    if (target) {
      const side: Exclude<ConnectorSide, 'auto'> =
        end.side && end.side !== 'auto' ? end.side : pickAutoSide(target, otherHint)
      const defaults = sideToAnchor(side)
      const ax =
        end.side && end.side !== 'auto' && end.anchorX !== undefined
          ? end.anchorX
          : defaults.anchorX
      const ay =
        end.side && end.side !== 'auto' && end.anchorY !== undefined
          ? end.anchorY
          : defaults.anchorY
      const center: Point = { x: target.x + target.width / 2, y: target.y + target.height / 2 }
      const rawPt: Point = { x: target.x + ax * target.width, y: target.y + ay * target.height }
      const rot = target.rotation ?? 0
      return {
        point: rotatePoint(rawPt, center, rot),
        dir: rotateVec(defaults.dir, rot),
      }
    }
  }
  return { point: { x: end.x, y: end.y }, dir: null }
}

function buildElbowWaypoints(from: Point, to: Point, fromDir: Point, toDir: Point): Point[] {
  const stub = 28
  const fromHoriz = Math.abs(fromDir.x) >= Math.abs(fromDir.y)
  const toHoriz = Math.abs(toDir.x) >= Math.abs(toDir.y)
  const p1: Point = { x: from.x + fromDir.x * stub, y: from.y + fromDir.y * stub }
  const p2: Point = { x: to.x + toDir.x * stub, y: to.y + toDir.y * stub }

  const raw: Point[] = [from]
  if (fromHoriz && toHoriz) {
    const forward = (to.x - from.x) * fromDir.x
    if (fromDir.x * toDir.x < 0 && forward >= stub * 1.2) {
      const midX = (from.x + to.x) / 2
      raw.push({ x: midX, y: from.y }, { x: midX, y: to.y })
    } else {
      const midY = (from.y + to.y) / 2
      raw.push(p1, { x: p1.x, y: midY }, { x: p2.x, y: midY }, p2)
    }
  } else if (!fromHoriz && !toHoriz) {
    const forward = (to.y - from.y) * fromDir.y
    if (fromDir.y * toDir.y < 0 && forward >= stub * 1.2) {
      const midY = (from.y + to.y) / 2
      raw.push({ x: from.x, y: midY }, { x: to.x, y: midY })
    } else {
      const midX = (from.x + to.x) / 2
      raw.push(p1, { x: midX, y: p1.y }, { x: midX, y: p2.y }, p2)
    }
  } else if (fromHoriz && !toHoriz) {
    const canSingleCorner =
      (to.x - from.x) * fromDir.x >= stub * 0.5 && (from.y - to.y) * toDir.y >= stub * 0.5
    if (canSingleCorner) {
      raw.push({ x: to.x, y: from.y })
    } else {
      raw.push(p1, { x: p1.x, y: p2.y }, p2)
    }
  } else {
    const canSingleCorner =
      (to.y - from.y) * fromDir.y >= stub * 0.5 && (from.x - to.x) * toDir.x >= stub * 0.5
    if (canSingleCorner) {
      raw.push({ x: from.x, y: to.y })
    } else {
      raw.push(p1, { x: p2.x, y: p1.y }, p2)
    }
  }
  raw.push(to)
  return raw
}

function computeConnectorBoundsInternal(
  connector: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): { from: Point; to: Point; bounds: Rect } {
  const fromTarget = connector.from.objectId ? objectMap.get(connector.from.objectId) : undefined
  const toTarget = connector.to.objectId ? objectMap.get(connector.to.objectId) : undefined
  const fromHint: Point = fromTarget
    ? { x: fromTarget.x + fromTarget.width / 2, y: fromTarget.y + fromTarget.height / 2 }
    : { x: connector.from.x, y: connector.from.y }
  const toHint: Point = toTarget
    ? { x: toTarget.x + toTarget.width / 2, y: toTarget.y + toTarget.height / 2 }
    : { x: connector.to.x, y: connector.to.y }

  const rFrom = resolveSingleEnd(connector.from, toHint, objectMap)
  const rTo = resolveSingleEnd(connector.to, fromHint, objectMap)
  const from = rFrom.point
  const to = rTo.point
  const fromDir = rFrom.dir ?? normalizeVec(to.x - from.x, to.y - from.y, 1, 0)
  const toDir = rTo.dir ?? normalizeVec(from.x - to.x, from.y - to.y, -1, 0)
  const routing: ConnectorRouting = connector.routing ?? 'curved'
  const pad = Math.max(10, (connector.style?.strokeWidth ?? 2) * 4)

  let minX = Math.min(from.x, to.x)
  let maxX = Math.max(from.x, to.x)
  let minY = Math.min(from.y, to.y)
  let maxY = Math.max(from.y, to.y)

  if (routing === 'curved') {
    const dist = Math.hypot(to.x - from.x, to.y - from.y)
    const handleLen = clamp(dist * 0.42, 32, 180)
    const cp1: Point = { x: from.x + fromDir.x * handleLen, y: from.y + fromDir.y * handleLen }
    const cp2: Point = { x: to.x + toDir.x * handleLen, y: to.y + toDir.y * handleLen }
    const steps = 16
    for (let i = 1; i < steps; i++) {
      const pt = evalCubicBezier(from, cp1, cp2, to, i / steps)
      if (pt.x < minX) minX = pt.x
      if (pt.x > maxX) maxX = pt.x
      if (pt.y < minY) minY = pt.y
      if (pt.y > maxY) maxY = pt.y
    }
  } else if (routing === 'elbow') {
    const wps = buildElbowWaypoints(from, to, fromDir, toDir)
    for (let i = 0; i < wps.length; i++) {
      const pt = wps[i]
      if (pt.x < minX) minX = pt.x
      if (pt.x > maxX) maxX = pt.x
      if (pt.y < minY) minY = pt.y
      if (pt.y > maxY) maxY = pt.y
    }
  }

  return {
    from,
    to,
    bounds: {
      x: minX - pad,
      y: minY - pad,
      width: Math.max(0, maxX - minX) + pad * 2,
      height: Math.max(0, maxY - minY) + pad * 2,
    },
  }
}

function getObjectAABB(obj: CanvasObject): Rect {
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
        width: Math.max(1, maxX - minX + pad * 2),
        height: Math.max(1, maxY - minY + pad * 2),
      }
    }
    return {
      x: obj.x - pad,
      y: obj.y - pad,
      width: Math.max(1, obj.width + pad * 2),
      height: Math.max(1, obj.height + pad * 2),
    }
  }

  if (!obj.rotation) {
    return {
      x: obj.x,
      y: obj.y,
      width: Math.max(1, obj.width),
      height: Math.max(1, obj.height),
    }
  }

  const center: Point = { x: obj.x + obj.width / 2, y: obj.y + obj.height / 2 }
  const corners: Point[] = [
    rotatePoint({ x: obj.x, y: obj.y }, center, obj.rotation),
    rotatePoint({ x: obj.x + obj.width, y: obj.y }, center, obj.rotation),
    rotatePoint({ x: obj.x + obj.width, y: obj.y + obj.height }, center, obj.rotation),
    rotatePoint({ x: obj.x, y: obj.y + obj.height }, center, obj.rotation),
  ]
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (let i = 0; i < corners.length; i++) {
    if (corners[i].x < minX) minX = corners[i].x
    if (corners[i].x > maxX) maxX = corners[i].x
    if (corners[i].y < minY) minY = corners[i].y
    if (corners[i].y > maxY) maxY = corners[i].y
  }
  return {
    x: minX,
    y: minY,
    width: Math.max(1, maxX - minX),
    height: Math.max(1, maxY - minY),
  }
}

function unionRects(rects: readonly Rect[]): Rect | null {
  if (rects.length === 0) return null
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (let i = 0; i < rects.length; i++) {
    const r = rects[i]
    if (r.x < minX) minX = r.x
    if (r.y < minY) minY = r.y
    if (r.x + r.width > maxX) maxX = r.x + r.width
    if (r.y + r.height > maxY) maxY = r.y + r.height
  }
  if (!Number.isFinite(minX)) return null
  return {
    x: minX,
    y: minY,
    width: Math.max(0, maxX - minX),
    height: Math.max(0, maxY - minY),
  }
}

function rectsOverlap(a: Rect, b: Rect, pad = 0): boolean {
  return (
    a.x < b.x + b.width + pad &&
    a.x + a.width + pad > b.x &&
    a.y < b.y + b.height + pad &&
    a.y + a.height + pad > b.y
  )
}

function computeFitScale(
  bounds: Rect | null,
  viewportW: number,
  viewportH: number,
  paddingRatio: number,
): number {
  if (!bounds || bounds.width <= 0 || bounds.height <= 0) return 1
  const availW = Math.max(1, viewportW * (1 - 2 * paddingRatio))
  const availH = Math.max(1, viewportH * (1 - 2 * paddingRatio))
  return Math.min(availW / bounds.width, availH / bounds.height)
}

// ---------------------------------------------------------------------------
// Internal Layout Unit Types
// ---------------------------------------------------------------------------

interface LayoutUnit {
  id: string
  /** Current layout AABB width and height */
  width: number
  height: number
  /** Original visual AABB top-left (used for deterministic reading order) */
  origX: number
  origY: number
  /** Category for gentle semantic cohesion in loose packing */
  category: string
  /** True when this unit represents a compound frame group */
  isFrameGroup: boolean
  /**
   * Relative placements of all member objects inside this unit (relative to the
   * unit's own `(0, 0)` top-left). For a single object, contains 1 entry.
   * For a compound frame, contains the resized frame plus all its arranged children.
   */
  members: UnitMemberPlacement[]
  /** Connector side overrides computed when laying out children inside a frame */
  sideOverrides: Map<string, { fromSide?: Exclude<ConnectorSide, 'auto'>; toSide?: Exclude<ConnectorSide, 'auto'> }>
}

interface UnitMemberPlacement {
  id: string
  /** Relative AABB offset from unit origin */
  relX: number
  relY: number
  /** Current width and height of this member */
  width: number
  height: number
  /** Offset from AABB top-left to object's `x, y` (non-zero for rotated objects/strokes) */
  aabbOffsetX: number
  aabbOffsetY: number
  /** Optional new width/height (used when resizing a frame around arranged children) */
  newWidth?: number
  newHeight?: number
}

interface DirectedEdge {
  connectorId: string
  fromUnit: string
  toUnit: string
  /** Original connector from/to object IDs */
  origFromObjId: string
  origToObjId: string
  /** True if logical flow direction was reversed relative to connector.from -> connector.to */
  reversed: boolean
  hasLabel: boolean
}

interface PackableBox {
  id: string
  width: number
  height: number
  origX: number
  origY: number
  category: string
}

interface PackedBoxResult {
  positions: Map<string, Point>
  width: number
  height: number
}

const NON_IMAGE_MEDIA_EXT_RE = /\.(?:mp3|wav|m4a|ogg|flac|aac|mp4|webm|mov|m4v)$/i

function classifyObjectCategory(obj: CanvasObject): string {
  if (obj.type === 'card') {
    const card = obj as CardObject
    if (card.cardKind === 'media') {
      const mk = card.target?.mediaKind
      if (mk === 'audio' || mk === 'video') return 'media-av'
      if (mk === 'image') return 'image'
      if (card.asset && NON_IMAGE_MEDIA_EXT_RE.test(card.asset.trim())) return 'media-av'
      return 'image'
    }
    return `card-${card.cardKind}`
  }
  return obj.type
}

// ---------------------------------------------------------------------------
// Deterministic Reading-Order Sorting
// ---------------------------------------------------------------------------

function sortReadingOrder<T extends { id: string; origX: number; origY: number; height: number }>(
  items: readonly T[],
): T[] {
  if (items.length <= 1) return [...items]

  // Detect already column-aligned (masonry / grid) layouts: when >= half of items
  // share an exact X column with another item, use a tight 2px Y tolerance so
  // greedy masonry placement order (strictly non-decreasing (y, x)) is preserved
  // identically across repeated runs (100% idempotency).
  const xBucketCounts = new Map<number, number>()
  for (let i = 0; i < items.length; i++) {
    const key = Math.round(items[i].origX / 2)
    xBucketCounts.set(key, (xBucketCounts.get(key) ?? 0) + 1)
  }
  let columnAlignedItems = 0
  for (const count of xBucketCounts.values()) {
    if (count >= 2) columnAlignedItems += count
  }
  const isColumnAligned = items.length >= 4 && columnAlignedItems >= Math.ceil(items.length * 0.5)

  const heights = items.map(i => i.height).sort((a, b) => a - b)
  const medianH = heights[Math.floor(heights.length / 2)] || 120
  const bandTol = isColumnAligned ? 2 : Math.max(36, medianH * 0.55)

  const byY = [...items].sort((a, b) => {
    if (Math.abs(a.origY - b.origY) > 1e-3) return a.origY - b.origY
    if (Math.abs(a.origX - b.origX) > 1e-3) return a.origX - b.origX
    return a.id.localeCompare(b.id)
  })

  const bands: T[][] = []
  let currentBand: T[] = [byY[0]]
  let bandAnchorY = byY[0].origY

  for (let i = 1; i < byY.length; i++) {
    const item = byY[i]
    if (item.origY - bandAnchorY <= bandTol) {
      currentBand.push(item)
    } else {
      bands.push(currentBand)
      currentBand = [item]
      bandAnchorY = item.origY
    }
  }
  bands.push(currentBand)

  const ordered: T[] = []
  for (const band of bands) {
    band.sort((a, b) => {
      if (Math.abs(a.origX - b.origX) > 1e-3) return a.origX - b.origX
      if (Math.abs(a.origY - b.origY) > 1e-3) return a.origY - b.origY
      return a.id.localeCompare(b.id)
    })
    ordered.push(...band)
  }
  return ordered
}

function orderLooseBoxes(boxes: readonly PackableBox[]): PackableBox[] {
  const reading = sortReadingOrder(boxes)
  if (reading.length <= 3) return reading

  // Gentle semantic grouping: only group by category if there are >= 2 distinct
  // categories that each have >= 2 items (e.g., 10 images + 4 sticky notes).
  const counts = new Map<string, number>()
  const firstIdx = new Map<string, number>()
  for (let i = 0; i < reading.length; i++) {
    const cat = reading[i].category
    counts.set(cat, (counts.get(cat) ?? 0) + 1)
    if (!firstIdx.has(cat)) firstIdx.set(cat, i)
  }

  let substantialCategories = 0
  for (const c of counts.values()) {
    if (c >= 2) substantialCategories++
  }
  if (substantialCategories < 2) return reading

  const catOrder = [...counts.keys()].sort((a, b) => {
    const ca = counts.get(a) ?? 0
    const cb = counts.get(b) ?? 0
    const aSubst = ca >= 2 ? 0 : 1
    const bSubst = cb >= 2 ? 0 : 1
    if (aSubst !== bSubst) return aSubst - bSubst
    return (firstIdx.get(a) ?? 0) - (firstIdx.get(b) ?? 0)
  })

  const grouped: PackableBox[] = []
  for (const cat of catOrder) {
    for (const item of reading) {
      if (item.category === cat) grouped.push(item)
    }
  }
  return grouped
}

// ---------------------------------------------------------------------------
// Stage 3: Viewport-Optimal Preview Packing (Balanced Shelves + Masonry)
// ---------------------------------------------------------------------------

interface LayoutCandidate {
  positions: Map<string, Point>
  width: number
  height: number
  score: number
}

function scoreCandidate(
  width: number,
  height: number,
  itemArea: number,
  availW: number,
  availH: number,
  targetAspect: number,
  orphanPenalty: number,
  familyBias: number,
): number {
  const safeW = Math.max(1, width)
  const safeH = Math.max(1, height)
  const fitScale = Math.min(availW / safeW, availH / safeH)
  const fillEff = clamp(itemArea / (safeW * safeH), 0, 1)
  const aspect = safeW / safeH
  const aspectMismatch = Math.abs(Math.log(Math.max(0.05, aspect) / targetAspect))
  return (
    fitScale *
    (1 + 0.09 * fillEff) *
    (1 - 0.045 * Math.min(aspectMismatch, 2.2)) *
    orphanPenalty *
    familyBias
  )
}

/**
 * Exact DP partition of `n` ordered items into `k` contiguous rows minimizing
 * the maximum row width (with variance tie-breaking and orphan avoidance).
 */
function buildDPBalancedShelf(
  items: readonly PackableBox[],
  rowCount: number,
  gap: number,
): { rows: PackableBox[][]; width: number; height: number } {
  const n = items.length
  const k = clamp(rowCount, 1, n)
  if (k === 1) {
    const w = items.reduce((s, it) => s + it.width, 0) + Math.max(0, n - 1) * gap
    const h = items.reduce((m, it) => Math.max(m, it.height), 0)
    return { rows: [[...items]], width: w, height: h }
  }
  if (k === n) {
    const w = items.reduce((m, it) => Math.max(m, it.width), 0)
    const h = items.reduce((s, it) => s + it.height, 0) + Math.max(0, n - 1) * gap
    return { rows: items.map(it => [it]), width: w, height: h }
  }

  // Prefix sums of widths for O(1) row width calculation
  const prefW = new Float64Array(n + 1)
  for (let i = 0; i < n; i++) {
    prefW[i + 1] = prefW[i] + items[i].width
  }
  const rowWidth = (start: number, end: number) =>
    prefW[end] - prefW[start] + Math.max(0, end - start - 1) * gap

  const totalLinearW = rowWidth(0, n)
  const idealRowW = Math.max(1, (totalLinearW - (k - 1) * gap) / k)

  // dp[r][i] = min cost to partition first `i` items into `r` rows
  // Cost blends maxRowWidth (primary) + small squared deviation from idealRowW (smooth balance)
  const stride = n + 1
  const dpMax = new Float64Array((k + 1) * stride)
  const dpCost = new Float64Array((k + 1) * stride)
  const split = new Int32Array((k + 1) * stride)
  dpMax.fill(Infinity)
  dpCost.fill(Infinity)

  for (let i = 1; i <= n; i++) {
    const rw = rowWidth(0, i)
    dpMax[stride + i] = rw
    const dev = rw - idealRowW
    dpCost[stride + i] = rw + (dev * dev) / (idealRowW * 12)
    split[stride + i] = 0
  }

  for (let r = 2; r <= k; r++) {
    const rOff = r * stride
    const prevOff = (r - 1) * stride
    for (let i = r; i <= n; i++) {
      let bestCost = Infinity
      let bestMax = Infinity
      let bestJ = r - 1
      for (let j = r - 1; j < i; j++) {
        const rw = rowWidth(j, i)
        const maxW = Math.max(dpMax[prevOff + j], rw)
        const dev = rw - idealRowW
        // Gentle discourage single-item trailing row when n >= 4
        const orphanPen = r === k && i === n && i - j === 1 && n >= 4 ? idealRowW * 0.14 : 0
        // Slight preference for fuller upper rows (e.g. 6/6/5 over 5/6/6) on near-ties
        const topBalanceBias = (r - 1) * rw * 0.0005
        const cost = maxW + (dev * dev) / (idealRowW * 14) + orphanPen + topBalanceBias
        if (cost < bestCost) {
          bestCost = cost
          bestMax = maxW
          bestJ = j
        }
      }
      dpMax[rOff + i] = bestMax
      dpCost[rOff + i] = bestCost
      split[rOff + i] = bestJ
    }
  }

  const rows: PackableBox[][] = new Array(k)
  let end = n
  for (let r = k; r >= 1; r--) {
    const start = split[r * stride + end]
    rows[r - 1] = items.slice(start, end)
    end = start
  }

  let maxW = 0
  let totalH = 0
  for (let r = 0; r < rows.length; r++) {
    let rw = 0
    let rh = 0
    for (let j = 0; j < rows[r].length; j++) {
      if (j > 0) rw += gap
      rw += rows[r][j].width
      if (rows[r][j].height > rh) rh = rows[r][j].height
    }
    if (rw > maxW) maxW = rw
    if (r > 0) totalH += gap
    totalH += rh
  }

  return { rows, width: maxW, height: totalH }
}

function buildGreedyShelf(
  items: readonly PackableBox[],
  targetWidth: number,
  gap: number,
): { rows: PackableBox[][]; width: number; height: number } {
  const rows: PackableBox[][] = []
  let current: PackableBox[] = []
  let curW = 0

  for (let i = 0; i < items.length; i++) {
    const it = items[i]
    const nextW = current.length === 0 ? it.width : curW + gap + it.width
    if (current.length > 0 && nextW > targetWidth) {
      rows.push(current)
      current = [it]
      curW = it.width
    } else {
      current.push(it)
      curW = nextW
    }
  }
  if (current.length > 0) rows.push(current)

  let maxW = 0
  let totalH = 0
  for (let r = 0; r < rows.length; r++) {
    let rw = 0
    let rh = 0
    for (let j = 0; j < rows[r].length; j++) {
      if (j > 0) rw += gap
      rw += rows[r][j].width
      if (rows[r][j].height > rh) rh = rows[r][j].height
    }
    if (rw > maxW) maxW = rw
    if (r > 0) totalH += gap
    totalH += rh
  }

  return { rows, width: maxW, height: totalH }
}

function layoutRows(
  rows: readonly PackableBox[][],
  gap: number,
): { positions: Map<string, Point>; width: number; height: number } {
  const positions = new Map<string, Point>()
  let maxW = 0
  let y = 0
  for (let r = 0; r < rows.length; r++) {
    const row = rows[r]
    let x = 0
    let rowH = 0
    for (let j = 0; j < row.length; j++) {
      const it = row[j]
      positions.set(it.id, { x, y })
      x += it.width + gap
      if (it.height > rowH) rowH = it.height
    }
    const rw = Math.max(0, x - gap)
    if (rw > maxW) maxW = rw
    y += rowH + (r < rows.length - 1 ? gap : 0)
  }
  return { positions, width: maxW, height: y }
}

function buildMasonryColumns(
  items: readonly PackableBox[],
  colCount: number,
  gap: number,
): { positions: Map<string, Point>; width: number; height: number } {
  const c = clamp(colCount, 1, items.length)
  const cols: PackableBox[][] = Array.from({ length: c }, () => [])
  const colHeights = new Float64Array(c)
  const colWidths = new Float64Array(c)

  for (let i = 0; i < items.length; i++) {
    const it = items[i]
    let bestCol = 0
    let minH = colHeights[0]
    for (let j = 1; j < c; j++) {
      if (colHeights[j] < minH - 1e-3) {
        minH = colHeights[j]
        bestCol = j
      }
    }
    cols[bestCol].push(it)
    colHeights[bestCol] += (cols[bestCol].length > 1 ? gap : 0) + it.height
    if (it.width > colWidths[bestCol]) colWidths[bestCol] = it.width
  }

  const positions = new Map<string, Point>()
  let x = 0
  let maxH = 0
  for (let j = 0; j < c; j++) {
    let y = 0
    const col = cols[j]
    for (let k = 0; k < col.length; k++) {
      const it = col[k]
      positions.set(it.id, { x, y })
      y += it.height + (k < col.length - 1 ? gap : 0)
    }
    if (y > maxH) maxH = y
    x += colWidths[j] + (j < c - 1 ? gap : 0)
  }

  return { positions, width: x, height: maxH }
}

function packBoxesOptimal(
  boxes: readonly PackableBox[],
  viewportW: number,
  viewportH: number,
  gap: number,
  paddingRatio: number,
  preserveOrder = false,
): PackedBoxResult {
  if (boxes.length === 0) {
    return { positions: new Map(), width: 0, height: 0 }
  }
  if (boxes.length === 1) {
    const b = boxes[0]
    return {
      positions: new Map([[b.id, { x: 0, y: 0 }]]),
      width: b.width,
      height: b.height,
    }
  }

  const ordered = preserveOrder ? [...boxes] : orderLooseBoxes(boxes)
  const n = ordered.length
  const availW = Math.max(1, viewportW * (1 - 2 * paddingRatio))
  const availH = Math.max(1, viewportH * (1 - 2 * paddingRatio))
  const targetAspect = clamp(availW / availH, 0.5, 2.6)

  let itemArea = 0
  let totalLinearW = 0
  let maxItemW = 0
  for (let i = 0; i < n; i++) {
    itemArea += ordered[i].width * ordered[i].height
    totalLinearW += ordered[i].width + (i > 0 ? gap : 0)
    if (ordered[i].width > maxItemW) maxItemW = ordered[i].width
  }

  let best: LayoutCandidate | null = null
  const consider = (
    positions: Map<string, Point>,
    width: number,
    height: number,
    orphanPenalty: number,
    familyBias: number,
  ) => {
    const score = scoreCandidate(
      width,
      height,
      itemArea,
      availW,
      availH,
      targetAspect,
      orphanPenalty,
      familyBias,
    )
    if (!best || score > best.score + 1e-6) {
      best = { positions, width, height, score }
    }
  }

  // Family A: Balanced Shelf Rows (exact DP for n <= 120, sweep fallback for huge boards)
  if (n <= 120) {
    const maxRows = Math.min(n, Math.max(12, Math.ceil(Math.sqrt(n) * 2.5)))
    for (let r = 1; r <= maxRows; r++) {
      const shelf = buildDPBalancedShelf(ordered, r, gap)
      const laid = layoutRows(shelf.rows, gap)
      const lastRowLen = shelf.rows[shelf.rows.length - 1]?.length ?? 0
      const prevRowLen = shelf.rows.length >= 2 ? shelf.rows[shelf.rows.length - 2].length : 0
      const orphanPenalty =
        shelf.rows.length >= 2 && lastRowLen === 1 && prevRowLen >= 3 && n >= 4 ? 0.93 : 1
      consider(laid.positions, laid.width, laid.height, orphanPenalty, 1.015)
    }
  } else {
    const steps = 28
    for (let s = 0; s <= steps; s++) {
      const t = s / steps
      const targetW = maxItemW + (totalLinearW - maxItemW) * (t * t)
      const shelf = buildGreedyShelf(ordered, targetW, gap)
      const laid = layoutRows(shelf.rows, gap)
      const lastRowLen = shelf.rows[shelf.rows.length - 1]?.length ?? 0
      const prevRowLen = shelf.rows.length >= 2 ? shelf.rows[shelf.rows.length - 2].length : 0
      const orphanPenalty =
        shelf.rows.length >= 2 && lastRowLen === 1 && prevRowLen >= 3 && n >= 4 ? 0.93 : 1
      consider(laid.positions, laid.width, laid.height, orphanPenalty, 1.015)
    }
  }

  // Family B: Balanced Masonry Columns (excels with variable-height sticky notes & mixed cards)
  const maxCols = Math.min(n, 10)
  for (let c = 1; c <= maxCols; c++) {
    const masonry = buildMasonryColumns(ordered, c, gap)
    consider(masonry.positions, masonry.width, masonry.height, 1, 1.0)
  }

  if (!best) {
    const fallback = layoutRows([ordered], gap)
    return fallback
  }
  const win = best as LayoutCandidate
  return {
    positions: win.positions,
    width: win.width,
    height: win.height,
  }
}

// ---------------------------------------------------------------------------
// Stage 2: Topology Analysis & Layered Sugiyama Graph Layout
// ---------------------------------------------------------------------------

interface SugiyamaResult {
  positions: Map<string, Point>
  width: number
  height: number
  orientation: 'lr' | 'tb'
  ranks: Map<string, number>
  backEdges: Set<string>
  crossings: number
}

function breakCyclesDFS(
  nodeIds: readonly string[],
  edges: readonly DirectedEdge[],
  origOrder: ReadonlyMap<string, number>,
): { dagEdges: { u: string; v: string; edge: DirectedEdge; reversedForDag: boolean }[]; backEdges: Set<string> } {
  const inDeg = new Map<string, number>()
  const outDeg = new Map<string, number>()
  const adj = new Map<string, { to: string; idx: number }[]>()
  for (const id of nodeIds) {
    inDeg.set(id, 0)
    outDeg.set(id, 0)
    adj.set(id, [])
  }
  for (let i = 0; i < edges.length; i++) {
    const e = edges[i]
    adj.get(e.fromUnit)?.push({ to: e.toUnit, idx: i })
    outDeg.set(e.fromUnit, (outDeg.get(e.fromUnit) ?? 0) + 1)
    inDeg.set(e.toUnit, (inDeg.get(e.toUnit) ?? 0) + 1)
  }
  // Sort adjacency deterministically
  for (const list of adj.values()) {
    list.sort((a, b) => (origOrder.get(a.to) ?? 0) - (origOrder.get(b.to) ?? 0))
  }

  // Prefer natural sources (inDegree === 0), then lowest (inDeg - outDeg), then origOrder
  const startOrder = [...nodeIds].sort((a, b) => {
    const inA = inDeg.get(a) ?? 0
    const inB = inDeg.get(b) ?? 0
    if ((inA === 0) !== (inB === 0)) return inA === 0 ? -1 : 1
    const diffA = inA - (outDeg.get(a) ?? 0)
    const diffB = inB - (outDeg.get(b) ?? 0)
    if (diffA !== diffB) return diffA - diffB
    return (origOrder.get(a) ?? 0) - (origOrder.get(b) ?? 0)
  })

  const state = new Map<string, 0 | 1 | 2>() // 0 unvisited, 1 onStack, 2 done
  const backEdgeIdx = new Set<number>()
  const backEdges = new Set<string>()

  const dfs = (u: string) => {
    state.set(u, 1)
    const neighbors = adj.get(u) ?? []
    for (let i = 0; i < neighbors.length; i++) {
      const { to, idx } = neighbors[i]
      const s = state.get(to) ?? 0
      if (s === 1) {
        backEdgeIdx.add(idx)
        backEdges.add(edges[idx].connectorId)
      } else if (s === 0) {
        dfs(to)
      }
    }
    state.set(u, 2)
  }

  for (const id of startOrder) {
    if ((state.get(id) ?? 0) === 0) dfs(id)
  }

  const dagEdges = edges.map((edge, idx) => {
    if (backEdgeIdx.has(idx)) {
      return { u: edge.toUnit, v: edge.fromUnit, edge, reversedForDag: true }
    }
    return { u: edge.fromUnit, v: edge.toUnit, edge, reversedForDag: false }
  })

  return { dagEdges, backEdges }
}

function assignRanks(
  nodeIds: readonly string[],
  dagEdges: readonly { u: string; v: string }[],
  origOrder: ReadonlyMap<string, number>,
): Map<string, number> {
  const outAdj = new Map<string, string[]>()
  const inAdj = new Map<string, string[]>()
  const inDeg = new Map<string, number>()

  for (const id of nodeIds) {
    outAdj.set(id, [])
    inAdj.set(id, [])
    inDeg.set(id, 0)
  }
  const seenPair = new Set<string>()
  for (const { u, v } of dagEdges) {
    if (u === v) continue
    const key = `${u}->${v}`
    if (seenPair.has(key)) continue
    seenPair.add(key)
    outAdj.get(u)?.push(v)
    inAdj.get(v)?.push(u)
    inDeg.set(v, (inDeg.get(v) ?? 0) + 1)
  }

  // Kahn's topological sort
  const queue: string[] = nodeIds
    .filter(id => (inDeg.get(id) ?? 0) === 0)
    .sort((a, b) => (origOrder.get(a) ?? 0) - (origOrder.get(b) ?? 0))
  const topo: string[] = []
  const remIn = new Map(inDeg)

  while (queue.length > 0) {
    const u = queue.shift()!
    topo.push(u)
    for (const v of outAdj.get(u) ?? []) {
      const next = (remIn.get(v) ?? 1) - 1
      remIn.set(v, next)
      if (next === 0) {
        queue.push(v)
        queue.sort((a, b) => (origOrder.get(a) ?? 0) - (origOrder.get(b) ?? 0))
      }
    }
  }
  // Safety fallback if any node was missed
  for (const id of nodeIds) {
    if (!topo.includes(id)) topo.push(id)
  }

  const rank = new Map<string, number>()
  for (const id of topo) rank.set(id, 0)
  for (const u of topo) {
    const ru = rank.get(u) ?? 0
    for (const v of outAdj.get(u) ?? []) {
      const rv = rank.get(v) ?? 0
      if (ru + 1 > rv) rank.set(v, ru + 1)
    }
  }

  // Compaction pass: pull isolated sources close to their earliest downstream consumer
  for (let i = topo.length - 1; i >= 0; i--) {
    const u = topo[i]
    const preds = inAdj.get(u) ?? []
    const succs = outAdj.get(u) ?? []
    if (preds.length === 0 && succs.length > 0) {
      let minSucc = Infinity
      for (const v of succs) {
        const rv = rank.get(v) ?? 0
        if (rv < minSucc) minSucc = rv
      }
      if (Number.isFinite(minSucc) && minSucc - 1 > (rank.get(u) ?? 0)) {
        rank.set(u, minSucc - 1)
      }
    }
  }

  // Normalize ranks to start at 0
  let minR = Infinity
  for (const r of rank.values()) {
    if (r < minR) minR = r
  }
  if (Number.isFinite(minR) && minR > 0) {
    for (const [id, r] of rank) rank.set(id, r - minR)
  }

  return rank
}

function countLayerCrossings(
  layers: readonly string[][],
  dagEdges: readonly { u: string; v: string }[],
): number {
  const posInLayer = new Map<string, number>()
  const layerOf = new Map<string, number>()
  for (let l = 0; l < layers.length; l++) {
    for (let i = 0; i < layers[l].length; i++) {
      posInLayer.set(layers[l][i], i)
      layerOf.set(layers[l][i], l)
    }
  }

  let total = 0
  for (let l = 0; l < layers.length - 1; l++) {
    const pairs: [number, number][] = []
    for (let i = 0; i < dagEdges.length; i++) {
      const { u, v } = dagEdges[i]
      const lu = layerOf.get(u)
      const lv = layerOf.get(v)
      if (lu === undefined || lv === undefined) continue
      if (lu === l && lv === l + 1) {
        pairs.push([posInLayer.get(u) ?? 0, posInLayer.get(v) ?? 0])
      }
    }
    for (let i = 0; i < pairs.length; i++) {
      for (let j = i + 1; j < pairs.length; j++) {
        const [u1, v1] = pairs[i]
        const [u2, v2] = pairs[j]
        if ((u1 < u2 && v1 > v2) || (u1 > u2 && v1 < v2)) total++
      }
    }
  }
  return total
}

function orderLayersBarycenter(
  nodeIds: readonly string[],
  ranks: ReadonlyMap<string, number>,
  dagEdges: readonly { u: string; v: string }[],
  origOrder: ReadonlyMap<string, number>,
): { layers: string[][]; crossings: number } {
  let maxRank = 0
  for (const r of ranks.values()) {
    if (r > maxRank) maxRank = r
  }
  const layers: string[][] = Array.from({ length: maxRank + 1 }, () => [])
  for (const id of nodeIds) {
    const r = ranks.get(id) ?? 0
    layers[r].push(id)
  }
  for (const layer of layers) {
    layer.sort((a, b) => {
      const oa = origOrder.get(a) ?? 0
      const ob = origOrder.get(b) ?? 0
      if (oa !== ob) return oa - ob
      return a.localeCompare(b)
    })
  }

  const preds = new Map<string, string[]>()
  const succs = new Map<string, string[]>()
  for (const id of nodeIds) {
    preds.set(id, [])
    succs.set(id, [])
  }
  for (const { u, v } of dagEdges) {
    if (u === v) continue
    succs.get(u)?.push(v)
    preds.get(v)?.push(u)
  }

  let bestLayers = layers.map(l => [...l])
  let bestCrossings = countLayerCrossings(bestLayers, dagEdges)

  const getIndexMap = (ls: readonly string[][]) => {
    const m = new Map<string, number>()
    for (let l = 0; l < ls.length; l++) {
      for (let i = 0; i < ls[l].length; i++) m.set(ls[l][i], i)
    }
    return m
  }

  const sweeps = 6
  for (let sweep = 0; sweep < sweeps; sweep++) {
    const forward = sweep % 2 === 0
    if (forward) {
      for (let l = 1; l < layers.length; l++) {
        const idxMap = getIndexMap(layers)
        const bary = new Map<string, number>()
        for (let i = 0; i < layers[l].length; i++) {
          const id = layers[l][i]
          const ns = (preds.get(id) ?? []).filter(p => (ranks.get(p) ?? -1) === l - 1)
          if (ns.length === 0) {
            bary.set(id, i)
          } else {
            let sum = 0
            for (const p of ns) sum += idxMap.get(p) ?? 0
            bary.set(id, sum / ns.length)
          }
        }
        layers[l].sort((a, b) => {
          const ba = bary.get(a) ?? 0
          const bb = bary.get(b) ?? 0
          if (Math.abs(ba - bb) > 1e-6) return ba - bb
          const oa = origOrder.get(a) ?? 0
          const ob = origOrder.get(b) ?? 0
          if (oa !== ob) return oa - ob
          return a.localeCompare(b)
        })
      }
    } else {
      for (let l = layers.length - 2; l >= 0; l--) {
        const idxMap = getIndexMap(layers)
        const bary = new Map<string, number>()
        for (let i = 0; i < layers[l].length; i++) {
          const id = layers[l][i]
          const ns = (succs.get(id) ?? []).filter(s => (ranks.get(s) ?? -1) === l + 1)
          if (ns.length === 0) {
            bary.set(id, i)
          } else {
            let sum = 0
            for (const s of ns) sum += idxMap.get(s) ?? 0
            bary.set(id, sum / ns.length)
          }
        }
        layers[l].sort((a, b) => {
          const ba = bary.get(a) ?? 0
          const bb = bary.get(b) ?? 0
          if (Math.abs(ba - bb) > 1e-6) return ba - bb
          const oa = origOrder.get(a) ?? 0
          const ob = origOrder.get(b) ?? 0
          if (oa !== ob) return oa - ob
          return a.localeCompare(b)
        })
      }
    }

    const c = countLayerCrossings(layers, dagEdges)
    if (c < bestCrossings) {
      bestCrossings = c
      bestLayers = layers.map(l => [...l])
    }
  }

  return { layers: bestLayers, crossings: bestCrossings }
}

function assignSugiyamaCoordinates(
  layers: readonly string[][],
  unitMap: ReadonlyMap<string, LayoutUnit>,
  dagEdges: readonly { u: string; v: string; edge: DirectedEdge }[],
  orientation: 'lr' | 'tb',
  gap: number,
): { positions: Map<string, Point>; width: number; height: number } {
  const isLR = orientation === 'lr'
  const baseMainGap = Math.max(Math.round(gap * 1.9), 68)
  const labelMainGap = Math.max(baseMainGap, 112)
  const crossGap = Math.max(gap, 36)

  const rankOf = new Map<string, number>()
  for (let l = 0; l < layers.length; l++) {
    for (const id of layers[l]) rankOf.set(id, l)
  }

  // Detect whether any edge crossing between layer l and l+1 has a label
  const layerHasLabelAfter = new Array<boolean>(layers.length).fill(false)
  for (const { u, v, edge } of dagEdges) {
    if (!edge.hasLabel) continue
    const lu = rankOf.get(u) ?? 0
    const lv = rankOf.get(v) ?? 0
    const lo = Math.min(lu, lv)
    const hi = Math.max(lu, lv)
    for (let l = lo; l < hi; l++) layerHasLabelAfter[l] = true
  }

  const mainSize = (id: string) => {
    const u = unitMap.get(id)!
    return isLR ? u.width : u.height
  }
  const crossSize = (id: string) => {
    const u = unitMap.get(id)!
    return isLR ? u.height : u.width
  }

  // 1. Main-axis coordinate for each layer
  const layerThick = layers.map(layer =>
    layer.reduce((m, id) => Math.max(m, mainSize(id)), 0),
  )
  const layerMainPos: number[] = new Array(layers.length).fill(0)
  for (let l = 1; l < layers.length; l++) {
    const stepGap = layerHasLabelAfter[l - 1] ? labelMainGap : baseMainGap
    layerMainPos[l] = layerMainPos[l - 1] + layerThick[l - 1] + stepGap
  }

  // 2. Initial cross-axis positions (centered around widest layer)
  const layerSpans = layers.map(layer => {
    let s = 0
    for (let i = 0; i < layer.length; i++) {
      if (i > 0) s += crossGap
      s += crossSize(layer[i])
    }
    return s
  })
  const maxSpan = layerSpans.reduce((m, s) => Math.max(m, s), 0)

  const crossPos = new Map<string, number>()
  for (let l = 0; l < layers.length; l++) {
    let cursor = (maxSpan - layerSpans[l]) / 2
    for (const id of layers[l]) {
      crossPos.set(id, cursor)
      cursor += crossSize(id) + crossGap
    }
  }

  // Build neighbor maps for coordinate relaxation
  const preds = new Map<string, string[]>()
  const succs = new Map<string, string[]>()
  for (const layer of layers) {
    for (const id of layer) {
      preds.set(id, [])
      succs.set(id, [])
    }
  }
  for (const { u, v } of dagEdges) {
    if (u === v) continue
    succs.get(u)?.push(v)
    preds.get(v)?.push(u)
  }

  const crossCenter = (id: string) => (crossPos.get(id) ?? 0) + crossSize(id) / 2

  const packLayerWithoutOverlap = (layer: readonly string[], desired: ReadonlyMap<string, number>) => {
    if (layer.length === 0) return
    const placed = layer.map(id => desired.get(id) ?? crossPos.get(id) ?? 0)
    // Forward push so consecutive nodes maintain >= crossGap
    for (let i = 1; i < layer.length; i++) {
      const minAllowed = placed[i - 1] + crossSize(layer[i - 1]) + crossGap
      if (placed[i] < minAllowed) placed[i] = minAllowed
    }
    // Re-center shift so layer average matches desired average when pushed
    let sumDes = 0
    let sumAct = 0
    for (let i = 0; i < layer.length; i++) {
      sumDes += desired.get(layer[i]) ?? placed[i]
      sumAct += placed[i]
    }
    const shift = (sumDes - sumAct) / layer.length
    for (let i = 0; i < layer.length; i++) {
      crossPos.set(layer[i], placed[i] + shift)
    }
  }

  // 2 alternating relaxation sweeps to align parents/children cleanly
  for (let pass = 0; pass < 2; pass++) {
    // Forward: align children toward parents
    for (let l = 1; l < layers.length; l++) {
      const desired = new Map<string, number>()
      for (const id of layers[l]) {
        const ps = preds.get(id) ?? []
        if (ps.length > 0) {
          let avgC = 0
          for (const p of ps) avgC += crossCenter(p)
          avgC /= ps.length
          desired.set(id, avgC - crossSize(id) / 2)
        } else {
          desired.set(id, crossPos.get(id) ?? 0)
        }
      }
      packLayerWithoutOverlap(layers[l], desired)
    }
    // Backward: center hub/parent nodes over their children
    for (let l = layers.length - 2; l >= 0; l--) {
      const desired = new Map<string, number>()
      for (const id of layers[l]) {
        const ss = succs.get(id) ?? []
        if (ss.length > 0) {
          let avgC = 0
          for (const s of ss) avgC += crossCenter(s)
          avgC /= ss.length
          desired.set(id, avgC - crossSize(id) / 2)
        } else {
          desired.set(id, crossPos.get(id) ?? 0)
        }
      }
      packLayerWithoutOverlap(layers[l], desired)
    }
  }

  // Assemble normalized positions starting at (0, 0) over real (non-dummy) nodes
  const rawPos = new Map<string, Point>()
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity

  for (let l = 0; l < layers.length; l++) {
    const mainStart = layerMainPos[l]
    const thick = layerThick[l]
    for (const id of layers[l]) {
      const u = unitMap.get(id)!
      if (id.startsWith('__dummy_')) continue
      const mSize = mainSize(id)
      const mainCoord = mainStart + (thick - mSize) / 2
      const crossCoord = crossPos.get(id) ?? 0
      const x = isLR ? mainCoord : crossCoord
      const y = isLR ? crossCoord : mainCoord
      rawPos.set(id, { x, y })
      if (x < minX) minX = x
      if (y < minY) minY = y
      if (x + u.width > maxX) maxX = x + u.width
      if (y + u.height > maxY) maxY = y + u.height
    }
  }

  const positions = new Map<string, Point>()
  for (const [id, pt] of rawPos) {
    positions.set(id, { x: pt.x - minX, y: pt.y - minY })
  }

  return {
    positions,
    width: Math.max(0, maxX - minX),
    height: Math.max(0, maxY - minY),
  }
}

/**
 * Special 2-tier fan-out layout for star/hub topologies (e.g. 1 hub -> 8 leaves)
 * where pure 2-layer Sugiyama would create an extreme > 3.2:1 strip.
 */
function tryWrappedFanOutLayout(
  layers: readonly string[][],
  unitMap: ReadonlyMap<string, LayoutUnit>,
  orientation: 'lr' | 'tb',
  gap: number,
): { positions: Map<string, Point>; width: number; height: number } | null {
  if (layers.length !== 2) return null
  const [l0, l1] = layers
  const isHubFirst = l0.length <= 2 && l1.length >= 5
  const isHubSecond = l1.length <= 2 && l0.length >= 5
  if (!isHubFirst && !isHubSecond) return null

  const hubIds = isHubFirst ? l0 : l1
  const leafIds = isHubFirst ? l1 : l0
  const isLR = orientation === 'lr'
  const mainGap = Math.max(Math.round(gap * 1.9), 68)
  const crossGap = Math.max(gap, 36)

  // Split leaves into 2 balanced tiers
  const half = Math.ceil(leafIds.length / 2)
  const tierA = leafIds.slice(0, half)
  const tierB = leafIds.slice(half)

  const measureBand = (ids: readonly string[]) => {
    let main = 0
    let cross = 0
    for (let i = 0; i < ids.length; i++) {
      const u = unitMap.get(ids[i])!
      const m = isLR ? u.width : u.height
      const c = isLR ? u.height : u.width
      if (m > main) main = m
      if (i > 0) cross += crossGap
      cross += c
    }
    return { main, cross }
  }

  const hubM = measureBand(hubIds)
  const aM = measureBand(tierA)
  const bM = measureBand(tierB)
  const maxCross = Math.max(hubM.cross, aM.cross, bM.cross)

  const orderedBands = isHubFirst
    ? [
        { ids: hubIds, m: hubM, gapAfter: mainGap },
        { ids: tierA, m: aM, gapAfter: Math.round(mainGap * 0.85) },
        { ids: tierB, m: bM, gapAfter: 0 },
      ]
    : [
        { ids: tierA, m: aM, gapAfter: Math.round(mainGap * 0.85) },
        { ids: tierB, m: bM, gapAfter: mainGap },
        { ids: hubIds, m: hubM, gapAfter: 0 },
      ]

  const positions = new Map<string, Point>()
  let mainCursor = 0
  let maxX = 0
  let maxY = 0

  for (const band of orderedBands) {
    let crossCursor = (maxCross - band.m.cross) / 2
    for (const id of band.ids) {
      const u = unitMap.get(id)!
      const m = isLR ? u.width : u.height
      const c = isLR ? u.height : u.width
      const mainCoord = mainCursor + (band.m.main - m) / 2
      const x = isLR ? mainCoord : crossCursor
      const y = isLR ? crossCursor : mainCoord
      positions.set(id, { x, y })
      if (x + u.width > maxX) maxX = x + u.width
      if (y + u.height > maxY) maxY = y + u.height
      crossCursor += c + crossGap
    }
    mainCursor += band.m.main + band.gapAfter
  }

  return { positions, width: maxX, height: maxY }
}

function layoutConnectedComponent(
  compUnits: readonly LayoutUnit[],
  compEdges: readonly DirectedEdge[],
  mode: AutoFlowMode,
  viewportW: number,
  viewportH: number,
  gap: number,
  paddingRatio: number,
): SugiyamaResult {
  const unitMap = new Map<string, LayoutUnit>()
  for (const u of compUnits) unitMap.set(u.id, u)

  const reading = sortReadingOrder(compUnits)
  const origOrder = new Map<string, number>()
  const nodeIds = reading.map((u, idx) => {
    origOrder.set(u.id, idx)
    return u.id
  })

  const { dagEdges, backEdges } = breakCyclesDFS(nodeIds, compEdges, origOrder)
  const ranks = assignRanks(nodeIds, dagEdges, origOrder)

  // Insert virtual dummy lane nodes for long-span edges (rank diff > 1) so
  // multi-layer connectors reserve clean routing lanes and never cross through
  // intermediate boxes!
  const expandedUnitMap = new Map<string, LayoutUnit>(unitMap)
  const expandedNodeIds = [...nodeIds]
  const expandedRanks = new Map<string, number>(ranks)
  const expandedOrder = new Map<string, number>(origOrder)
  const expandedDagEdges: { u: string; v: string; edge: DirectedEdge }[] = []

  let dummySeq = 0
  for (let i = 0; i < dagEdges.length; i++) {
    const de = dagEdges[i]
    const ru = ranks.get(de.u) ?? 0
    const rv = ranks.get(de.v) ?? 0
    if (rv - ru <= 1) {
      expandedDagEdges.push({ u: de.u, v: de.v, edge: de.edge })
      continue
    }
    let prev = de.u
    const orderHint = ((origOrder.get(de.u) ?? 0) + (origOrder.get(de.v) ?? 0)) / 2
    for (let r = ru + 1; r < rv; r++) {
      const dummyId = `__dummy_${dummySeq++}_${r}`
      expandedNodeIds.push(dummyId)
      expandedRanks.set(dummyId, r)
      expandedOrder.set(dummyId, orderHint)
      expandedUnitMap.set(dummyId, {
        id: dummyId,
        width: 28,
        height: 28,
        origX: 0,
        origY: 0,
        category: 'dummy',
        isFrameGroup: false,
        members: [],
        sideOverrides: new Map(),
      })
      expandedDagEdges.push({ u: prev, v: dummyId, edge: de.edge })
      prev = dummyId
    }
    expandedDagEdges.push({ u: prev, v: de.v, edge: de.edge })
  }

  const { layers, crossings } = orderLayersBarycenter(
    expandedNodeIds,
    expandedRanks,
    expandedDagEdges,
    expandedOrder,
  )
  const realLayers = layers.map(layer => layer.filter(id => !id.startsWith('__dummy_')))

  const availW = Math.max(1, viewportW * (1 - 2 * paddingRatio))
  const availH = Math.max(1, viewportH * (1 - 2 * paddingRatio))
  const viewportAspect = clamp(availW / availH, 0.5, 2.6)

  const orientations: ('lr' | 'tb')[] =
    mode === 'flow-lr' ? ['lr'] : mode === 'flow-tb' ? ['tb'] : ['lr', 'tb']

  let best: {
    positions: Map<string, Point>
    width: number
    height: number
    orientation: 'lr' | 'tb'
    score: number
  } | null = null

  for (const orient of orientations) {
    const standard = assignSugiyamaCoordinates(layers, expandedUnitMap, expandedDagEdges, orient, gap)
    const lrBonus = orient === 'lr' && viewportAspect >= 1.15 ? 1.05 : 1.0
    const stdScale = Math.min(availW / Math.max(1, standard.width), availH / Math.max(1, standard.height))
    const stdScore = stdScale * lrBonus
    if (!best || stdScore > best.score + 1e-6) {
      best = { ...standard, orientation: orient, score: stdScore }
    }

    // In smart mode, check if wrapping an extreme fan-out improves previewability
    if (mode === 'smart') {
      const ratio =
        Math.max(standard.width, standard.height) /
        Math.max(1, Math.min(standard.width, standard.height))
      if (ratio > 2.8) {
        const wrapped = tryWrappedFanOutLayout(realLayers, unitMap, orient, gap)
        if (wrapped) {
          const wScale = Math.min(availW / Math.max(1, wrapped.width), availH / Math.max(1, wrapped.height))
          const wScore = wScale * lrBonus
          if (wScore > (best?.score ?? -1) * 1.04) {
            best = { ...wrapped, orientation: orient, score: wScore }
          }
        }
      }
    }
  }

  const chosen = best!
  return {
    positions: chosen.positions,
    width: chosen.width,
    height: chosen.height,
    orientation: chosen.orientation,
    ranks,
    backEdges,
    crossings,
  }
}

// ---------------------------------------------------------------------------
// Smart Connector Anchor Side Selection
// ---------------------------------------------------------------------------

function pickConnectorSidesForLayout(
  fromRect: Rect,
  toRect: Rect,
  orientation: 'lr' | 'tb',
  isBackEdge: boolean,
  rankDiff: number,
): { fromSide: Exclude<ConnectorSide, 'auto'>; toSide: Exclude<ConnectorSide, 'auto'> } {
  const fx = fromRect.x + fromRect.width / 2
  const fy = fromRect.y + fromRect.height / 2
  const tx = toRect.x + toRect.width / 2
  const ty = toRect.y + toRect.height / 2
  const dx = tx - fx
  const dy = ty - fy

  if (orientation === 'lr') {
    const horizThresh = Math.max(fromRect.width, toRect.width) * 0.25
    if (dx > horizThresh) {
      return { fromSide: 'right', toSide: 'left' }
    }
    if (dx < -horizThresh) {
      if (isBackEdge && Math.abs(rankDiff) >= 2) {
        return { fromSide: 'bottom', toSide: 'bottom' }
      }
      return { fromSide: 'left', toSide: 'right' }
    }
    return dy >= 0
      ? { fromSide: 'bottom', toSide: 'top' }
      : { fromSide: 'top', toSide: 'bottom' }
  }

  // Top-to-bottom orientation
  const vertThresh = Math.max(fromRect.height, toRect.height) * 0.25
  if (dy > vertThresh) {
    return { fromSide: 'bottom', toSide: 'top' }
  }
  if (dy < -vertThresh) {
    if (isBackEdge && Math.abs(rankDiff) >= 2) {
      return { fromSide: 'right', toSide: 'right' }
    }
    return { fromSide: 'top', toSide: 'bottom' }
  }
  return dx >= 0
    ? { fromSide: 'right', toSide: 'left' }
    : { fromSide: 'left', toSide: 'right' }
}

// ---------------------------------------------------------------------------
// Stage 1-4 Orchestration: Layout a Level (Canvas Root OR Inside a Frame)
// ---------------------------------------------------------------------------

interface LevelLayoutResult {
  unitPositions: Map<string, Point>
  width: number
  height: number
  connectedClusters: number
  looseItems: number
  sideOverrides: Map<string, { fromSide?: Exclude<ConnectorSide, 'auto'>; toSide?: Exclude<ConnectorSide, 'auto'> }>
}

function buildDirectedEdgesForUnits(
  units: readonly LayoutUnit[],
  connectors: readonly ConnectorObject[],
  objectToUnit: ReadonlyMap<string, string>,
  unitMap: ReadonlyMap<string, LayoutUnit>,
): DirectedEdge[] {
  const unitIdSet = new Set(units.map(u => u.id))
  const edges: DirectedEdge[] = []

  for (let i = 0; i < connectors.length; i++) {
    const conn = connectors[i]
    const fObj = conn.from.objectId
    const tObj = conn.to.objectId
    if (!fObj || !tObj) continue
    const u = objectToUnit.get(fObj)
    const v = objectToUnit.get(tObj)
    if (!u || !v || u === v) continue
    if (!unitIdSet.has(u) || !unitIdSet.has(v)) continue

    const endArrow = conn.endArrow ?? 'arrow'
    const startArrow = conn.startArrow ?? 'none'
    let fromUnit = u
    let toUnit = v
    let reversed = false

    if (startArrow !== 'none' && endArrow === 'none') {
      fromUnit = v
      toUnit = u
      reversed = true
    } else if (
      (startArrow === 'none' && endArrow === 'none') ||
      (startArrow !== 'none' && endArrow !== 'none')
    ) {
      // Undirected or bidirectional: orient by original visual order
      const uu = unitMap.get(u)!
      const vv = unitMap.get(v)!
      const dx = vv.origX - uu.origX
      const dy = vv.origY - uu.origY
      const forwardVisual = Math.abs(dx) >= Math.abs(dy) ? dx >= 0 : dy >= 0
      if (!forwardVisual) {
        fromUnit = v
        toUnit = u
        reversed = true
      }
    }

    edges.push({
      connectorId: conn.id,
      fromUnit,
      toUnit,
      origFromObjId: fObj,
      origToObjId: tObj,
      reversed,
      hasLabel: Boolean(conn.label && conn.label.trim().length > 0),
    })
  }

  return edges
}

function partitionConnectedComponents(
  units: readonly LayoutUnit[],
  edges: readonly DirectedEdge[],
): { connected: LayoutUnit[][]; loose: LayoutUnit[] } {
  const adj = new Map<string, Set<string>>()
  const unitMap = new Map<string, LayoutUnit>()
  for (const u of units) {
    adj.set(u.id, new Set())
    unitMap.set(u.id, u)
  }
  for (const e of edges) {
    adj.get(e.fromUnit)?.add(e.toUnit)
    adj.get(e.toUnit)?.add(e.fromUnit)
  }

  const visited = new Set<string>()
  const connected: LayoutUnit[][] = []
  const loose: LayoutUnit[] = []

  // Deterministic traversal order
  const ordered = sortReadingOrder(units)
  for (const start of ordered) {
    if (visited.has(start.id)) continue
    const queue = [start.id]
    visited.add(start.id)
    const comp: LayoutUnit[] = []
    while (queue.length > 0) {
      const cur = queue.shift()!
      comp.push(unitMap.get(cur)!)
      const neighbors = [...(adj.get(cur) ?? [])].sort()
      for (const nxt of neighbors) {
        if (!visited.has(nxt)) {
          visited.add(nxt)
          queue.push(nxt)
        }
      }
    }
    if (comp.length >= 2) connected.push(comp)
    else loose.push(comp[0])
  }

  return { connected, loose }
}

interface MacroBlock {
  id: string
  width: number
  height: number
  origX: number
  origY: number
  category: string
  unitPositions: Map<string, Point>
}

function layoutLevel(
  units: readonly LayoutUnit[],
  connectors: readonly ConnectorObject[],
  objectToUnit: ReadonlyMap<string, string>,
  mode: AutoFlowMode,
  viewportW: number,
  viewportH: number,
  gap: number,
  clusterGap: number,
  paddingRatio: number,
): LevelLayoutResult {
  const sideOverrides = new Map<
    string,
    { fromSide?: Exclude<ConnectorSide, 'auto'>; toSide?: Exclude<ConnectorSide, 'auto'> }
  >()

  if (units.length === 0) {
    return {
      unitPositions: new Map(),
      width: 0,
      height: 0,
      connectedClusters: 0,
      looseItems: 0,
      sideOverrides,
    }
  }

  const unitMap = new Map<string, LayoutUnit>()
  for (const u of units) unitMap.set(u.id, u)

  // Grid mode packs every unit directly into a single viewport-optimal layout
  if (mode === 'grid') {
    const boxes: PackableBox[] = units.map(u => ({
      id: u.id,
      width: u.width,
      height: u.height,
      origX: u.origX,
      origY: u.origY,
      category: u.category,
    }))
    const packed = packBoxesOptimal(boxes, viewportW, viewportH, gap, paddingRatio)
    return {
      unitPositions: packed.positions,
      width: packed.width,
      height: packed.height,
      connectedClusters: 0,
      looseItems: units.length,
      sideOverrides,
    }
  }

  const edges = buildDirectedEdgesForUnits(units, connectors, objectToUnit, unitMap)
  const { connected, loose } = partitionConnectedComponents(units, edges)

  const macroBlocks: MacroBlock[] = []

  // Stage 2: Layout each connected component with Sugiyama
  for (let ci = 0; ci < connected.length; ci++) {
    const comp = connected[ci]
    const compIds = new Set(comp.map(u => u.id))
    const compEdges = edges.filter(e => compIds.has(e.fromUnit) && compIds.has(e.toUnit))
    const sug = layoutConnectedComponent(
      comp,
      compEdges,
      mode,
      viewportW,
      viewportH,
      gap,
      paddingRatio,
    )

    // Compute smart connector anchor sides based on laid-out unit rectangles
    for (const edge of compEdges) {
      const fromUnitId = edge.reversed ? edge.toUnit : edge.fromUnit
      const toUnitId = edge.reversed ? edge.fromUnit : edge.toUnit
      const fPos = sug.positions.get(fromUnitId)
      const tPos = sug.positions.get(toUnitId)
      const fUnit = unitMap.get(fromUnitId)
      const tUnit = unitMap.get(toUnitId)
      if (!fPos || !tPos || !fUnit || !tUnit) continue

      // Use exact child rect if connecting to an object inside a compound frame
      const resolveMemberRect = (unit: LayoutUnit, uPos: Point, objId: string): Rect => {
        const member = unit.members.find(m => m.id === objId)
        if (member && unit.members.length > 1) {
          return {
            x: uPos.x + member.relX,
            y: uPos.y + member.relY,
            width: member.newWidth ?? member.width,
            height: member.newHeight ?? member.height,
          }
        }
        return { x: uPos.x, y: uPos.y, width: unit.width, height: unit.height }
      }

      const fRect = resolveMemberRect(fUnit, fPos, edge.origFromObjId)
      const tRect = resolveMemberRect(tUnit, tPos, edge.origToObjId)
      const rankDiff = (sug.ranks.get(toUnitId) ?? 0) - (sug.ranks.get(fromUnitId) ?? 0)
      const sides = pickConnectorSidesForLayout(
        fRect,
        tRect,
        sug.orientation,
        sug.backEdges.has(edge.connectorId),
        rankDiff,
      )
      sideOverrides.set(edge.connectorId, sides)
    }

    let minOrigX = Infinity
    let minOrigY = Infinity
    for (const u of comp) {
      if (u.origX < minOrigX) minOrigX = u.origX
      if (u.origY < minOrigY) minOrigY = u.origY
    }

    macroBlocks.push({
      id: `cluster:${ci}`,
      width: sug.width,
      height: sug.height,
      origX: minOrigX,
      origY: minOrigY,
      category: 'cluster',
      unitPositions: sug.positions,
    })
  }

  // Separate standalone framed groups vs loose unframed items so frames stand cleanly
  // as distinct macro-blocks while unframed loose items pack into a cohesive gallery!
  const looseFrames = loose.filter(u => u.isFrameGroup)
  const looseItems = loose.filter(u => !u.isFrameGroup)

  for (const fr of looseFrames) {
    macroBlocks.push({
      id: `frame:${fr.id}`,
      width: fr.width,
      height: fr.height,
      origX: fr.origX,
      origY: fr.origY,
      category: 'frame',
      unitPositions: new Map([[fr.id, { x: 0, y: 0 }]]),
    })
  }

  // Stage 3 + Stage 4: Pack loose items and compose all macro-blocks cleanly
  const packMacroComposition = (blocks: readonly MacroBlock[]): {
    unitPositions: Map<string, Point>
    width: number
    height: number
  } => {
    if (blocks.length === 0) {
      return { unitPositions: new Map(), width: 0, height: 0 }
    }
    if (blocks.length === 1) {
      return {
        unitPositions: new Map(blocks[0].unitPositions),
        width: blocks[0].width,
        height: blocks[0].height,
      }
    }

    const macroBoxes: PackableBox[] = blocks.map(b => ({
      id: b.id,
      width: b.width,
      height: b.height,
      origX: b.origX,
      origY: b.origY,
      category: b.category,
    }))

    // Evaluate both viewport-optimal shelf/masonry AND explicit vertical/horizontal stacks
    const packed = packBoxesOptimal(macroBoxes, viewportW, viewportH, clusterGap, paddingRatio, true)

    const availW = Math.max(1, viewportW * (1 - 2 * paddingRatio))
    const availH = Math.max(1, viewportH * (1 - 2 * paddingRatio))
    let bestPos = packed.positions
    let bestW = packed.width
    let bestH = packed.height
    let bestScale = Math.min(availW / Math.max(1, bestW), availH / Math.max(1, bestH))

    // Also try placing largest block first (clusters -> frames -> loose gallery)
    const sortedByImportance = [...blocks].sort((a, b) => {
      const rank = (cat: string) => (cat === 'cluster' ? 0 : cat === 'frame' ? 1 : 2)
      if (rank(a.category) !== rank(b.category)) return rank(a.category) - rank(b.category)
      return b.width * b.height - a.width * a.height
    })
    const impBoxes: PackableBox[] = sortedByImportance.map(b => ({
      id: b.id,
      width: b.width,
      height: b.height,
      origX: b.origX,
      origY: b.origY,
      category: b.category,
    }))
    const packedImp = packBoxesOptimal(impBoxes, viewportW, viewportH, clusterGap, paddingRatio, true)
    const impScale = Math.min(
      availW / Math.max(1, packedImp.width),
      availH / Math.max(1, packedImp.height),
    )
    if (impScale > bestScale + 1e-4) {
      bestPos = packedImp.positions
      bestW = packedImp.width
      bestH = packedImp.height
      bestScale = impScale
    }

    const unitPositions = new Map<string, Point>()
    for (const block of blocks) {
      const origin = bestPos.get(block.id) ?? { x: 0, y: 0 }
      for (const [uid, pt] of block.unitPositions) {
        unitPositions.set(uid, { x: origin.x + pt.x, y: origin.y + pt.y })
      }
    }
    return { unitPositions, width: bestW, height: bestH }
  }

  if (looseItems.length > 0) {
    const looseBoxes: PackableBox[] = looseItems.map(u => ({
      id: u.id,
      width: u.width,
      height: u.height,
      origX: u.origX,
      origY: u.origY,
      category: u.category,
    }))

    if (macroBlocks.length === 0) {
      // Pure loose canvas (e.g. 17 images in a strip): optimize directly for full viewport!
      const packed = packBoxesOptimal(looseBoxes, viewportW, viewportH, gap, paddingRatio)
      return {
        unitPositions: packed.positions,
        width: packed.width,
        height: packed.height,
        connectedClusters: 0,
        looseItems: looseItems.length,
        sideOverrides,
      }
    }

    // Mixed canvas: try 3 viewport aspect hints for the loose gallery block (normal, wide, tall)
    // and pick the macro composition with the highest overall preview scale!
    const aspectCandidates: [number, number][] = [
      [viewportW, viewportH],
      [viewportW * 1.45, viewportH * 0.72],
      [viewportW * 0.72, viewportH * 1.35],
    ]
    const availW = Math.max(1, viewportW * (1 - 2 * paddingRatio))
    const availH = Math.max(1, viewportH * (1 - 2 * paddingRatio))

    let minLooseX = Infinity
    let minLooseY = Infinity
    for (const u of looseItems) {
      if (u.origX < minLooseX) minLooseX = u.origX
      if (u.origY < minLooseY) minLooseY = u.origY
    }

    let bestCombined: { unitPositions: Map<string, Point>; width: number; height: number } | null =
      null
    let bestCombinedScale = -1

    for (const [vw, vh] of aspectCandidates) {
      const packedLoose = packBoxesOptimal(looseBoxes, vw, vh, gap, paddingRatio)
      const galleryBlock: MacroBlock = {
        id: 'loose:gallery',
        width: packedLoose.width,
        height: packedLoose.height,
        origX: minLooseX,
        origY: minLooseY,
        category: 'loose',
        unitPositions: packedLoose.positions,
      }
      const composed = packMacroComposition([...macroBlocks, galleryBlock])
      const sc = Math.min(
        availW / Math.max(1, composed.width),
        availH / Math.max(1, composed.height),
      )
      if (sc > bestCombinedScale + 1e-5) {
        bestCombinedScale = sc
        bestCombined = composed
      }
    }

    return {
      unitPositions: bestCombined!.unitPositions,
      width: bestCombined!.width,
      height: bestCombined!.height,
      connectedClusters: connected.length,
      looseItems: looseItems.length,
      sideOverrides,
    }
  }

  const composed = packMacroComposition(macroBlocks)
  return {
    unitPositions: composed.unitPositions,
    width: composed.width,
    height: composed.height,
    connectedClusters: connected.length,
    looseItems: 0,
    sideOverrides,
  }
}

// ---------------------------------------------------------------------------
// Stage 1: Frame Membership Detection & Compound Unit Construction
// ---------------------------------------------------------------------------

function detectFrameChildren(
  frames: readonly FrameObject[],
  movableObjects: readonly CanvasObject[],
  aabbMap: ReadonlyMap<string, Rect>,
): Map<string, string[]> {
  const frameIds = new Set(frames.map(f => f.id))
  const childrenByFrame = new Map<string, string[]>()
  for (const fr of frames) childrenByFrame.set(fr.id, [])

  // Helper to check if assigning child -> parentFrame creates a cycle
  const parentOf = new Map<string, string>()

  const createsCycle = (childId: string, parentId: string): boolean => {
    let cur: string | undefined = parentId
    while (cur) {
      if (cur === childId) return true
      cur = parentOf.get(cur)
    }
    return false
  }

  // Pass 1: Explicit `frameId` references
  const assigned = new Set<string>()
  for (const obj of movableObjects) {
    if (obj.frameId && frameIds.has(obj.frameId) && obj.frameId !== obj.id) {
      if (!createsCycle(obj.id, obj.frameId)) {
        parentOf.set(obj.id, obj.frameId)
        childrenByFrame.get(obj.frameId)!.push(obj.id)
        assigned.add(obj.id)
      }
    }
  }

  // Pass 2: Geometric containment fallback for objects without explicit frameId
  // Sort frames by area ascending so innermost containing frame wins
  const sortedFrames = [...frames].sort((a, b) => a.width * a.height - b.width * b.height)
  for (const obj of movableObjects) {
    if (assigned.has(obj.id) || obj.type === 'frame' || obj.frameId) continue
    const ob = aabbMap.get(obj.id)!
    const ocx = ob.x + ob.width / 2
    const ocy = ob.y + ob.height / 2
    const objArea = Math.max(1, ob.width * ob.height)

    for (const fr of sortedFrames) {
      if (fr.id === obj.id) continue
      const fb = aabbMap.get(fr.id)!
      if (ocx < fb.x || ocx > fb.x + fb.width || ocy < fb.y || ocy > fb.y + fb.height) continue
      const ix = Math.max(0, Math.min(ob.x + ob.width, fb.x + fb.width) - Math.max(ob.x, fb.x))
      const iy = Math.max(0, Math.min(ob.y + ob.height, fb.y + fb.height) - Math.max(ob.y, fb.y))
      if ((ix * iy) / objArea >= 0.75) {
        parentOf.set(obj.id, fr.id)
        childrenByFrame.get(fr.id)!.push(obj.id)
        assigned.add(obj.id)
        break
      }
    }
  }

  return childrenByFrame
}

// ---------------------------------------------------------------------------
// Public API: computeAutoFlowLayout
// ---------------------------------------------------------------------------

export function computeAutoFlowLayout(
  objects: readonly CanvasObject[],
  options: AutoFlowOptions,
): AutoFlowResult {
  const mode: AutoFlowMode = options.mode ?? 'smart'
  const viewportW = Math.max(240, Number.isFinite(options.viewportWidth) ? options.viewportWidth : 1200)
  const viewportH = Math.max(200, Number.isFinite(options.viewportHeight) ? options.viewportHeight : 800)
  const gap = Math.max(8, Number.isFinite(options.gap) ? options.gap! : DEFAULT_GAP)
  const clusterGap = Math.max(gap, Number.isFinite(options.clusterGap) ? options.clusterGap! : DEFAULT_CLUSTER_GAP)
  const framePadding = Math.max(12, Number.isFinite(options.framePadding) ? options.framePadding! : DEFAULT_FRAME_PADDING)
  const frameTopHeadroom = Math.max(MIN_FRAME_TOP_HEADROOM, framePadding + 20)
  const paddingRatio = clamp(
    Number.isFinite(options.paddingRatio) ? options.paddingRatio! : DEFAULT_PADDING_RATIO,
    0,
    0.3,
  )

  const objectMap = new Map<string, CanvasObject>()
  const aabbMap = new Map<string, Rect>()
  const connectors: ConnectorObject[] = []
  for (let i = 0; i < objects.length; i++) {
    const obj = objects[i]
    objectMap.set(obj.id, obj)
    if (obj.type === 'connector') {
      connectors.push(obj)
    } else {
      aabbMap.set(obj.id, getObjectAABB(obj))
    }
  }

  // Stage 1: Determine target scope (selection vs full canvas)
  const allUnlockedNonConn = objects.filter(o => o.type !== 'connector' && !o.locked)
  if (allUnlockedNonConn.length === 0) {
    return {
      objects: [...objects],
      movedIds: [],
      changed: false,
      bounds: null,
      stats: {
        frameGroups: 0,
        connectedClusters: 0,
        looseItems: 0,
        effectiveScaleBefore: 1,
        effectiveScaleAfter: 1,
      },
    }
  }

  let isSelectionScope = false
  const targetIdSet = new Set<string>()
  if (options.selectedIds && options.selectedIds.size >= 2) {
    const unlockedSelected = allUnlockedNonConn.filter(o => options.selectedIds!.has(o.id))
    if (unlockedSelected.length >= 2) {
      isSelectionScope = true
      for (const o of unlockedSelected) targetIdSet.add(o.id)
      // Include unlocked children of any selected frame so frames move coherently
      let added = true
      while (added) {
        added = false
        for (const o of allUnlockedNonConn) {
          if (!targetIdSet.has(o.id) && o.frameId && targetIdSet.has(o.frameId)) {
            targetIdSet.add(o.id)
            added = true
          }
        }
      }
    }
  }

  if (!isSelectionScope) {
    for (const o of allUnlockedNonConn) targetIdSet.add(o.id)
  }

  const targetObjects = objects.filter(o => targetIdSet.has(o.id))
  const beforeRects = targetObjects.map(o => aabbMap.get(o.id)!)
  const origScopeBounds = unionRects(beforeRects)
  const effectiveScaleBefore = computeFitScale(origScopeBounds, viewportW, viewportH, paddingRatio)

  if (targetObjects.length < 2) {
    return {
      objects: [...objects],
      movedIds: [],
      changed: false,
      bounds: origScopeBounds,
      stats: {
        frameGroups: 0,
        connectedClusters: 0,
        looseItems: targetObjects.length,
        effectiveScaleBefore,
        effectiveScaleAfter: effectiveScaleBefore,
      },
    }
  }

  // Detect frames in target scope and their children
  const targetFrames = targetObjects.filter((o): o is FrameObject => o.type === 'frame')
  const childrenByFrame = detectFrameChildren(targetFrames, targetObjects, aabbMap)
  const childToFrame = new Map<string, string>()
  for (const [fid, cids] of childrenByFrame) {
    for (const cid of cids) childToFrame.set(cid, fid)
  }

  // Also note any locked children belonging to a target frame so the frame keeps wrapping them
  const lockedChildrenByFrame = new Map<string, CanvasObject[]>()
  for (const fr of targetFrames) lockedChildrenByFrame.set(fr.id, [])
  for (const obj of objects) {
    if (obj.type !== 'connector' && obj.locked && obj.frameId && lockedChildrenByFrame.has(obj.frameId)) {
      lockedChildrenByFrame.get(obj.frameId)!.push(obj)
    }
  }

  // Recursively construct LayoutUnit for each top-level target object (bottom-up for nested frames)
  let frameGroupsCount = 0
  const builtUnits = new Map<string, LayoutUnit>()
  const allSideOverrides = new Map<
    string,
    { fromSide?: Exclude<ConnectorSide, 'auto'>; toSide?: Exclude<ConnectorSide, 'auto'> }
  >()

  const buildUnit = (obj: CanvasObject): LayoutUnit => {
    const existing = builtUnits.get(obj.id)
    if (existing) return existing

    const aabb = aabbMap.get(obj.id)!
    const aabbOffsetX = obj.x - aabb.x
    const aabbOffsetY = obj.y - aabb.y

    if (obj.type === 'frame') {
      const childIds = childrenByFrame.get(obj.id) ?? []
      const lockedKids = lockedChildrenByFrame.get(obj.id) ?? []

      if (childIds.length > 0 && lockedKids.length === 0) {
        frameGroupsCount++
        const childUnits = childIds.map(cid => buildUnit(objectMap.get(cid)!))
        const childObjToUnit = new Map<string, string>()
        for (const cu of childUnits) {
          for (const m of cu.members) childObjToUnit.set(m.id, cu.id)
        }

        // Arrange children neatly inside this frame using Stage 2 + Stage 3
        const innerGap = Math.max(20, Math.round(gap * 0.78))
        const innerClusterGap = Math.max(36, Math.round(clusterGap * 0.55))
        const innerLayout = layoutLevel(
          childUnits,
          connectors,
          childObjToUnit,
          mode,
          Math.max(480, viewportW * 0.65),
          Math.max(360, viewportH * 0.65),
          innerGap,
          innerClusterGap,
          0.04,
        )

        for (const [cid, ov] of innerLayout.sideOverrides) {
          allSideOverrides.set(cid, ov)
        }

        const frameW = Math.max(MIN_FRAME_W, Math.round(innerLayout.width + framePadding * 2))
        const frameH = Math.max(
          MIN_FRAME_H,
          Math.round(innerLayout.height + frameTopHeadroom + framePadding),
        )

        const members: UnitMemberPlacement[] = [
          {
            id: obj.id,
            relX: 0,
            relY: 0,
            width: frameW,
            height: frameH,
            aabbOffsetX,
            aabbOffsetY,
            newWidth: frameW,
            newHeight: frameH,
          },
        ]

        // Center content horizontally if frame hit MIN_FRAME_W
        const extraX = Math.max(0, (frameW - framePadding * 2 - innerLayout.width) / 2)
        for (const cu of childUnits) {
          const pos = innerLayout.unitPositions.get(cu.id) ?? { x: 0, y: 0 }
          const baseX = framePadding + extraX + pos.x
          const baseY = frameTopHeadroom + pos.y
          for (const m of cu.members) {
            members.push({
              ...m,
              relX: baseX + m.relX,
              relY: baseY + m.relY,
            })
          }
        }

        const unit: LayoutUnit = {
          id: obj.id,
          width: frameW,
          height: frameH,
          origX: aabb.x,
          origY: aabb.y,
          category: 'frame',
          isFrameGroup: true,
          members,
          sideOverrides: innerLayout.sideOverrides,
        }
        builtUnits.set(obj.id, unit)
        return unit
      }

      // Frame with locked children: keep frame & children rigid so locked children aren't orphaned
      if (childIds.length > 0 && lockedKids.length > 0) {
        frameGroupsCount++
        const members: UnitMemberPlacement[] = [
          {
            id: obj.id,
            relX: 0,
            relY: 0,
            width: aabb.width,
            height: aabb.height,
            aabbOffsetX,
            aabbOffsetY,
          },
        ]
        for (const cid of childIds) {
          const cObj = objectMap.get(cid)!
          const cb = aabbMap.get(cid)!
          members.push({
            id: cid,
            relX: cb.x - aabb.x,
            relY: cb.y - aabb.y,
            width: cb.width,
            height: cb.height,
            aabbOffsetX: cObj.x - cb.x,
            aabbOffsetY: cObj.y - cb.y,
          })
        }
        const unit: LayoutUnit = {
          id: obj.id,
          width: aabb.width,
          height: aabb.height,
          origX: aabb.x,
          origY: aabb.y,
          category: 'frame',
          isFrameGroup: true,
          members,
          sideOverrides: new Map(),
        }
        builtUnits.set(obj.id, unit)
        return unit
      }
    }

    const unit: LayoutUnit = {
      id: obj.id,
      width: aabb.width,
      height: aabb.height,
      origX: aabb.x,
      origY: aabb.y,
      category: classifyObjectCategory(obj),
      isFrameGroup: obj.type === 'frame',
      members: [
        {
          id: obj.id,
          relX: 0,
          relY: 0,
          width: aabb.width,
          height: aabb.height,
          aabbOffsetX,
          aabbOffsetY,
        },
      ],
      sideOverrides: new Map(),
    }
    builtUnits.set(obj.id, unit)
    return unit
  }

  const topLevelObjects = targetObjects.filter(o => !childToFrame.has(o.id))
  const topUnits = topLevelObjects.map(o => buildUnit(o))

  const topObjToUnit = new Map<string, string>()
  for (const u of topUnits) {
    for (const m of u.members) topObjToUnit.set(m.id, u.id)
  }

  // Stages 2, 3, 4 on top-level units
  const rootLayout = layoutLevel(
    topUnits,
    connectors,
    topObjToUnit,
    mode,
    viewportW,
    viewportH,
    gap,
    clusterGap,
    paddingRatio,
  )

  for (const [cid, ov] of rootLayout.sideOverrides) {
    allSideOverrides.set(cid, ov)
  }

  // Anchor top-left near original scope bounds (and avoid locked obstacles in full-canvas scope)
  let anchorX = origScopeBounds ? Math.round(origScopeBounds.x) : 80
  let anchorY = origScopeBounds ? Math.round(origScopeBounds.y) : 80

  if (!isSelectionScope) {
    const lockedRects: Rect[] = []
    for (const obj of objects) {
      if (obj.type !== 'connector' && obj.locked) {
        lockedRects.push(aabbMap.get(obj.id)!)
      }
    }

    if (lockedRects.length > 0) {
      const collides = (ax: number, ay: number): boolean => {
        for (const u of topUnits) {
          const pos = rootLayout.unitPositions.get(u.id) ?? { x: 0, y: 0 }
          const rect: Rect = {
            x: ax + pos.x,
            y: ay + pos.y,
            width: u.width,
            height: u.height,
          }
          for (let i = 0; i < lockedRects.length; i++) {
            if (rectsOverlap(rect, lockedRects[i], Math.min(gap * 0.5, 18))) {
              return true
            }
          }
        }
        return false
      }

      if (collides(anchorX, anchorY)) {
        const lb = unionRects(lockedRects)!
        const candidates: Point[] = [
          { x: Math.round(lb.x + lb.width + clusterGap), y: Math.round(lb.y) },
          { x: Math.round(lb.x), y: Math.round(lb.y + lb.height + clusterGap) },
          { x: Math.round(lb.x), y: Math.round(lb.y - rootLayout.height - clusterGap) },
          { x: Math.round(lb.x - rootLayout.width - clusterGap), y: Math.round(lb.y) },
        ]
        let bestAnchor: Point | null = null
        let bestScore = -Infinity
        for (const cand of candidates) {
          if (collides(cand.x, cand.y)) continue
          const placedRect: Rect = {
            x: cand.x,
            y: cand.y,
            width: rootLayout.width,
            height: rootLayout.height,
          }
          const combined = unionRects([lb, placedRect])
          const sc = computeFitScale(combined, viewportW, viewportH, paddingRatio)
          if (sc > bestScore) {
            bestScore = sc
            bestAnchor = cand
          }
        }
        if (bestAnchor) {
          anchorX = bestAnchor.x
          anchorY = bestAnchor.y
        }
      }
    }
  }

  // Apply final coordinates to every member object
  const nextPosById = new Map<string, { x: number; y: number; width?: number; height?: number }>()
  for (const u of topUnits) {
    const uPos = rootLayout.unitPositions.get(u.id) ?? { x: 0, y: 0 }
    for (const m of u.members) {
      nextPosById.set(m.id, {
        x: roundCoord(anchorX + uPos.x + m.relX + m.aabbOffsetX),
        y: roundCoord(anchorY + uPos.y + m.relY + m.aabbOffsetY),
        ...(m.newWidth !== undefined ? { width: m.newWidth } : {}),
        ...(m.newHeight !== undefined ? { height: m.newHeight } : {}),
      })
    }
  }

  const movedIdSet = new Set<string>()
  const intermediateObjects: CanvasObject[] = objects.map(obj => {
    const patch = nextPosById.get(obj.id)
    if (!patch) return obj
    const nextW = patch.width ?? obj.width
    const nextH = patch.height ?? obj.height
    const changedGeom =
      Math.abs(patch.x - obj.x) > 0.5 ||
      Math.abs(patch.y - obj.y) > 0.5 ||
      Math.abs(nextW - obj.width) > 0.5 ||
      Math.abs(nextH - obj.height) > 0.5
    if (!changedGeom) return obj
    movedIdSet.add(obj.id)
    return {
      ...obj,
      x: patch.x,
      y: patch.y,
      width: nextW,
      height: nextH,
    }
  })

  // Apply smart connector anchor side overrides & recompute all attached connectors
  const nextObjMap = new Map<string, CanvasObject>()
  for (let i = 0; i < intermediateObjects.length; i++) {
    nextObjMap.set(intermediateObjects[i].id, intermediateObjects[i])
  }

  const finalObjects: CanvasObject[] = intermediateObjects.map(obj => {
    if (obj.type !== 'connector') return obj
    const ov = allSideOverrides.get(obj.id)
    const touchesMoved =
      Boolean(obj.from.objectId && movedIdSet.has(obj.from.objectId)) ||
      Boolean(obj.to.objectId && movedIdSet.has(obj.to.objectId))
    if (!touchesMoved && !ov) return obj

    let nextFrom = obj.from
    let nextTo = obj.to
    let sideChanged = false

    if (ov?.fromSide && obj.from.objectId) {
      const a = sideToAnchor(ov.fromSide)
      if (obj.from.side !== ov.fromSide || obj.from.anchorX !== a.anchorX || obj.from.anchorY !== a.anchorY) {
        sideChanged = true
      }
      nextFrom = {
        ...obj.from,
        side: ov.fromSide,
        anchorX: a.anchorX,
        anchorY: a.anchorY,
      }
    }
    if (ov?.toSide && obj.to.objectId) {
      const a = sideToAnchor(ov.toSide)
      if (obj.to.side !== ov.toSide || obj.to.anchorX !== a.anchorX || obj.to.anchorY !== a.anchorY) {
        sideChanged = true
      }
      nextTo = {
        ...obj.to,
        side: ov.toSide,
        anchorX: a.anchorX,
        anchorY: a.anchorY,
      }
    }

    const candidate: ConnectorObject = { ...obj, from: nextFrom, to: nextTo }
    const computed = computeConnectorBoundsInternal(candidate, nextObjMap)
    const updated: ConnectorObject = {
      ...candidate,
      from: { ...nextFrom, x: computed.from.x, y: computed.from.y },
      to: { ...nextTo, x: computed.to.x, y: computed.to.y },
      x: computed.bounds.x,
      y: computed.bounds.y,
      width: computed.bounds.width,
      height: computed.bounds.height,
    }

    const geomChanged =
      sideChanged ||
      Math.abs(updated.from.x - obj.from.x) > 0.5 ||
      Math.abs(updated.from.y - obj.from.y) > 0.5 ||
      Math.abs(updated.to.x - obj.to.x) > 0.5 ||
      Math.abs(updated.to.y - obj.to.y) > 0.5
    if (geomChanged) {
      movedIdSet.add(obj.id)
      return updated
    }
    return obj
  })

  // Compute post-layout bounds for target scope
  const afterRects: Rect[] = []
  for (let i = 0; i < finalObjects.length; i++) {
    const obj = finalObjects[i]
    if (obj.type === 'connector') continue
    if (targetIdSet.has(obj.id)) {
      afterRects.push(getObjectAABB(obj))
    }
  }
  const afterScopeBounds = unionRects(afterRects)
  const effectiveScaleAfter = computeFitScale(afterScopeBounds, viewportW, viewportH, paddingRatio)

  // For full-canvas zoom-to-fit, include locked objects too if present so nothing is clipped
  let fitTargetBounds = afterScopeBounds
  if (!isSelectionScope) {
    const allRects: Rect[] = []
    for (let i = 0; i < finalObjects.length; i++) {
      const obj = finalObjects[i]
      if (obj.type === 'connector') {
        if (obj.width > 0 || obj.height > 0) {
          allRects.push({ x: obj.x, y: obj.y, width: obj.width, height: obj.height })
        }
      } else {
        allRects.push(getObjectAABB(obj))
      }
    }
    fitTargetBounds = unionRects(allRects) ?? afterScopeBounds
  }

  return {
    objects: finalObjects,
    movedIds: [...movedIdSet],
    changed: movedIdSet.size > 0,
    bounds: fitTargetBounds,
    stats: {
      frameGroups: frameGroupsCount,
      connectedClusters: rootLayout.connectedClusters,
      looseItems: rootLayout.looseItems,
      effectiveScaleBefore,
      effectiveScaleAfter,
    },
  }
}

// ---------------------------------------------------------------------------
// Public Helper: Viewport-Balanced Multi-Drop / Multi-Insert Placement
// ---------------------------------------------------------------------------

/**
 * Computes clean, viewport-balanced 2D shelf positions for a batch of newly
 * dropped or inserted objects (e.g. 12 OS-dropped images) instead of a long
 * horizontal strip or narrow 3-column tower.
 */
export function computeBatchPlacement(
  items: readonly BatchPlacementItem[],
  options: BatchPlacementOptions = {},
): BatchPlacementResult {
  if (items.length === 0) {
    return { positions: [], width: 0, height: 0 }
  }
  const viewportW = Math.max(240, Number.isFinite(options.viewportWidth) ? options.viewportWidth! : 1200)
  const viewportH = Math.max(200, Number.isFinite(options.viewportHeight) ? options.viewportHeight! : 800)
  const gap = Math.max(8, Number.isFinite(options.gap) ? options.gap! : 28)

  const boxes: PackableBox[] = items.map((it, idx) => ({
    id: String(idx),
    width: Math.max(1, it.width),
    height: Math.max(1, it.height),
    origX: idx,
    origY: 0,
    category: 'batch',
  }))

  const packed = packBoxesOptimal(boxes, viewportW, viewportH, gap, DEFAULT_PADDING_RATIO, true)
  const baseX =
    options.centerAt !== undefined
      ? Math.round(options.centerAt.x - packed.width / 2)
      : Math.round(options.originX ?? 0)
  const baseY =
    options.centerAt !== undefined
      ? Math.round(options.centerAt.y - packed.height / 2)
      : Math.round(options.originY ?? 0)

  const positions: Rect[] = items.map((it, idx) => {
    const pt = packed.positions.get(String(idx)) ?? { x: 0, y: 0 }
    return {
      x: roundCoord(baseX + pt.x),
      y: roundCoord(baseY + pt.y),
      width: it.width,
      height: it.height,
    }
  })

  return {
    positions,
    width: packed.width,
    height: packed.height,
  }
}
