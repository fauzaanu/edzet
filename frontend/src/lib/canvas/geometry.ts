/**
 * Pure geometry, camera transforms, connector routing/attachment, stroke
 * normalization & hit testing, frame membership, resizing, and Thaana/RTL
 * direction detection for the Edzet Canvas engine.
 * Zero Svelte or DOM dependencies.
 */

import type {
  CameraState,
  CanvasObject,
  CardObject,
  ConnectorEnd,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  HandleKind,
  Point,
  Rect,
  StrokeObject,
  StrokePoint,
  TextDir,
} from './types'

const MIN_OBJ_W = 24
const MIN_OBJ_H = 24
const DEFAULT_PRESSURE = 0.5
const DEG_TO_RAD = Math.PI / 180

export interface AnchorPoint {
  side: Exclude<ConnectorSide, 'auto'>
  x: number
  y: number
  anchorX: number
  anchorY: number
  dir: Point
}

export interface ResolvedConnectorEndpoints {
  from: Point
  to: Point
  fromDir: Point
  toDir: Point
}

export interface ConnectorPathData {
  routing: ConnectorRouting
  from: Point
  to: Point
  fromDir: Point
  toDir: Point
  cp1?: Point
  cp2?: Point
  waypoints?: Point[]
  midpoint: Point
  /** Unit tangent at `from` pointing away from `from` along the curve. */
  startTangent: Point
  /** Unit tangent at `to` pointing into `to` along the curve. */
  endTangent: Point
}

export interface ResizeHandle {
  kind: HandleKind
  x: number
  y: number
}

// ---------------------------------------------------------------------------
// Coordinate & Camera Transforms
// ---------------------------------------------------------------------------

export function clamp(value: number, min: number, max: number): number {
  if (value < min) return min
  if (value > max) return max
  return value
}

export function homeCamera(): CameraState {
  return { x: 0, y: 0, zoom: 1 }
}

export function screenToWorld(pt: Point, camera: CameraState): Point {
  const z = camera.zoom > 0 ? camera.zoom : 1
  return {
    x: pt.x / z + camera.x,
    y: pt.y / z + camera.y,
  }
}

export function worldToScreen(pt: Point, camera: CameraState): Point {
  const z = camera.zoom > 0 ? camera.zoom : 1
  return {
    x: (pt.x - camera.x) * z,
    y: (pt.y - camera.y) * z,
  }
}

export function zoomCameraAt(
  camera: CameraState,
  factor: number,
  screenCenter: Point,
  minZoom = 0.1,
  maxZoom = 5,
): CameraState {
  const oldZoom = camera.zoom > 0 ? camera.zoom : 1
  const safeFactor = Number.isFinite(factor) && factor > 0 ? factor : 1
  const newZoom = clamp(oldZoom * safeFactor, minZoom, maxZoom)
  const worldX = screenCenter.x / oldZoom + camera.x
  const worldY = screenCenter.y / oldZoom + camera.y
  return {
    x: worldX - screenCenter.x / newZoom,
    y: worldY - screenCenter.y / newZoom,
    zoom: newZoom,
  }
}

export function getViewportWorldRect(
  camera: CameraState,
  viewportWidth: number,
  viewportHeight: number,
): Rect {
  const z = camera.zoom > 0 ? camera.zoom : 1
  return {
    x: camera.x,
    y: camera.y,
    width: Math.max(0, viewportWidth) / z,
    height: Math.max(0, viewportHeight) / z,
  }
}

// ---------------------------------------------------------------------------
// Basic Rect & Segment Math
// ---------------------------------------------------------------------------

export function rectsIntersect(a: Rect, b: Rect): boolean {
  return (
    a.x <= b.x + b.width &&
    a.x + a.width >= b.x &&
    a.y <= b.y + b.height &&
    a.y + a.height >= b.y
  )
}

export function pointInRect(pt: Point, rect: Rect, pad = 0): boolean {
  return (
    pt.x >= rect.x - pad &&
    pt.x <= rect.x + rect.width + pad &&
    pt.y >= rect.y - pad &&
    pt.y <= rect.y + rect.height + pad
  )
}

export function distanceSq(a: Point, b: Point): number {
  const dx = a.x - b.x
  const dy = a.y - b.y
  return dx * dx + dy * dy
}

export function pointToSegmentDistSq(p: Point, a: Point, b: Point): number {
  const vx = b.x - a.x
  const vy = b.y - a.y
  const lenSq = vx * vx + vy * vy
  if (lenSq <= 1e-12) return distanceSq(p, a)
  const t = clamp(((p.x - a.x) * vx + (p.y - a.y) * vy) / lenSq, 0, 1)
  const projX = a.x + t * vx
  const projY = a.y + t * vy
  const dx = p.x - projX
  const dy = p.y - projY
  return dx * dx + dy * dy
}

function orient2d(a: Point, b: Point, c: Point): number {
  return (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x)
}

function onSegmentCollinear(a: Point, b: Point, p: Point): boolean {
  return (
    p.x >= Math.min(a.x, b.x) - 1e-9 &&
    p.x <= Math.max(a.x, b.x) + 1e-9 &&
    p.y >= Math.min(a.y, b.y) - 1e-9 &&
    p.y <= Math.max(a.y, b.y) + 1e-9
  )
}

export function segmentsIntersect(a1: Point, a2: Point, b1: Point, b2: Point): boolean {
  const o1 = orient2d(a1, a2, b1)
  const o2 = orient2d(a1, a2, b2)
  const o3 = orient2d(b1, b2, a1)
  const o4 = orient2d(b1, b2, a2)

  if (((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) && ((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0))) {
    return true
  }
  if (Math.abs(o1) <= 1e-9 && onSegmentCollinear(a1, a2, b1)) return true
  if (Math.abs(o2) <= 1e-9 && onSegmentCollinear(a1, a2, b2)) return true
  if (Math.abs(o3) <= 1e-9 && onSegmentCollinear(b1, b2, a1)) return true
  if (Math.abs(o4) <= 1e-9 && onSegmentCollinear(b1, b2, a2)) return true
  return false
}

export function segmentToSegmentDistSq(a1: Point, a2: Point, b1: Point, b2: Point): number {
  if (segmentsIntersect(a1, a2, b1, b2)) return 0
  return Math.min(
    pointToSegmentDistSq(a1, b1, b2),
    pointToSegmentDistSq(a2, b1, b2),
    pointToSegmentDistSq(b1, a1, a2),
    pointToSegmentDistSq(b2, a1, a2),
  )
}

export function segmentIntersectsRect(a: Point, b: Point, rect: Rect): boolean {
  if (pointInRect(a, rect) || pointInRect(b, rect)) return true
  const minX = Math.min(a.x, b.x)
  const maxX = Math.max(a.x, b.x)
  const minY = Math.min(a.y, b.y)
  const maxY = Math.max(a.y, b.y)
  if (
    maxX < rect.x ||
    minX > rect.x + rect.width ||
    maxY < rect.y ||
    minY > rect.y + rect.height
  ) {
    return false
  }
  const tl: Point = { x: rect.x, y: rect.y }
  const tr: Point = { x: rect.x + rect.width, y: rect.y }
  const br: Point = { x: rect.x + rect.width, y: rect.y + rect.height }
  const bl: Point = { x: rect.x, y: rect.y + rect.height }
  return (
    segmentsIntersect(a, b, tl, tr) ||
    segmentsIntersect(a, b, tr, br) ||
    segmentsIntersect(a, b, br, bl) ||
    segmentsIntersect(a, b, bl, tl)
  )
}

function normalizeVec(dx: number, dy: number, fallbackX = 1, fallbackY = 0): Point {
  const len = Math.hypot(dx, dy)
  if (len <= 1e-6) return { x: fallbackX, y: fallbackY }
  return { x: dx / len, y: dy / len }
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

export function worldToObjectLocal(pt: Point, obj: CanvasObject): Point {
  if (!obj.rotation) {
    return { x: pt.x - obj.x, y: pt.y - obj.y }
  }
  const cx = obj.x + obj.width / 2
  const cy = obj.y + obj.height / 2
  const unrotated = rotatePoint(pt, { x: cx, y: cy }, -obj.rotation)
  return { x: unrotated.x - obj.x, y: unrotated.y - obj.y }
}

export function buildObjectMap(objects: readonly CanvasObject[]): Map<string, CanvasObject> {
  const map = new Map<string, CanvasObject>()
  for (let i = 0; i < objects.length; i++) {
    map.set(objects[i].id, objects[i])
  }
  return map
}

// ---------------------------------------------------------------------------
// Cubic Bezier Evaluation
// ---------------------------------------------------------------------------

export function evalCubicBezier(p0: Point, cp1: Point, cp2: Point, p3: Point, t: number): Point {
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

// ---------------------------------------------------------------------------
// Connector Geometry
// ---------------------------------------------------------------------------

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

export function getObjectAnchors(obj: CanvasObject): AnchorPoint[] {
  const cx = obj.x + obj.width / 2
  const cy = obj.y + obj.height / 2
  const center: Point = { x: cx, y: cy }
  const rot = obj.rotation ?? 0
  const sides: Exclude<ConnectorSide, 'auto'>[] = ['top', 'right', 'bottom', 'left']

  return sides.map(side => {
    const info = sideToAnchor(side)
    const rawPt: Point = {
      x: obj.x + info.anchorX * obj.width,
      y: obj.y + info.anchorY * obj.height,
    }
    const worldPt = rotatePoint(rawPt, center, rot)
    const dir = rotateVec(info.dir, rot)
    return {
      side,
      x: worldPt.x,
      y: worldPt.y,
      anchorX: info.anchorX,
      anchorY: info.anchorY,
      dir,
    }
  })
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
      const ax = end.side && end.side !== 'auto' && end.anchorX !== undefined ? end.anchorX : defaults.anchorX
      const ay = end.side && end.side !== 'auto' && end.anchorY !== undefined ? end.anchorY : defaults.anchorY
      const center: Point = { x: target.x + target.width / 2, y: target.y + target.height / 2 }
      const rawPt: Point = { x: target.x + ax * target.width, y: target.y + ay * target.height }
      const rot = target.rotation ?? 0
      return {
        point: rotatePoint(rawPt, center, rot),
        dir: rotateVec(defaults.dir, rot),
      }
    }
  }
  return {
    point: { x: end.x, y: end.y },
    dir: null,
  }
}

export function resolveConnectorEndpoints(
  connector: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): ResolvedConnectorEndpoints {
  const fromTarget = connector.from.objectId ? objectMap.get(connector.from.objectId) : undefined
  const toTarget = connector.to.objectId ? objectMap.get(connector.to.objectId) : undefined

  const fromHint: Point = fromTarget
    ? { x: fromTarget.x + fromTarget.width / 2, y: fromTarget.y + fromTarget.height / 2 }
    : { x: connector.from.x, y: connector.from.y }
  const toHint: Point = toTarget
    ? { x: toTarget.x + toTarget.width / 2, y: toTarget.y + toTarget.height / 2 }
    : { x: connector.to.x, y: connector.to.y }

  const resolvedFrom = resolveSingleEnd(connector.from, toHint, objectMap)
  const resolvedTo = resolveSingleEnd(connector.to, fromHint, objectMap)

  const fromDir =
    resolvedFrom.dir ??
    normalizeVec(resolvedTo.point.x - resolvedFrom.point.x, resolvedTo.point.y - resolvedFrom.point.y, 1, 0)
  const toDir =
    resolvedTo.dir ??
    normalizeVec(resolvedFrom.point.x - resolvedTo.point.x, resolvedFrom.point.y - resolvedTo.point.y, -1, 0)

  return {
    from: resolvedFrom.point,
    to: resolvedTo.point,
    fromDir,
    toDir,
  }
}

export function attachConnectorEnd(
  worldPt: Point,
  objects: readonly CanvasObject[],
  snapRadius = 24,
  excludeIds?: ReadonlySet<string>,
): ConnectorEnd {
  let bestDistSq = snapRadius * snapRadius
  let best: ConnectorEnd | null = null

  for (let i = objects.length - 1; i >= 0; i--) {
    const obj = objects[i]
    if (obj.type === 'connector' || obj.type === 'stroke') continue
    if (excludeIds && excludeIds.has(obj.id)) continue
    const anchors = getObjectAnchors(obj)
    for (let j = 0; j < anchors.length; j++) {
      const a = anchors[j]
      const dSq = distanceSq(worldPt, a)
      if (dSq < bestDistSq || (!best && dSq === bestDistSq)) {
        bestDistSq = dSq
        best = {
          x: a.x,
          y: a.y,
          objectId: obj.id,
          side: a.side,
          anchorX: a.anchorX,
          anchorY: a.anchorY,
        }
      }
    }
  }

  return best ?? { x: worldPt.x, y: worldPt.y }
}

function buildElbowWaypoints(from: Point, to: Point, fromDir: Point, toDir: Point): Point[] {
  const stub = 28
  const fromHoriz = Math.abs(fromDir.x) >= Math.abs(fromDir.y)
  const toHoriz = Math.abs(toDir.x) >= Math.abs(toDir.y)
  const p1: Point = { x: from.x + fromDir.x * stub, y: from.y + fromDir.y * stub }
  const p2: Point = { x: to.x + toDir.x * stub, y: to.y + toDir.y * stub }

  const raw: Point[] = [from]

  if (fromHoriz && toHoriz) {
    // Facing opposite directions horizontally (classic flowchart branch like mockup-whiteboard.png)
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

  // Deduplicate near-identical consecutive points
  const clean: Point[] = [raw[0]]
  for (let i = 1; i < raw.length; i++) {
    const prev = clean[clean.length - 1]
    if (Math.hypot(raw[i].x - prev.x, raw[i].y - prev.y) > 0.5) {
      clean.push(raw[i])
    }
  }
  if (clean.length === 1) clean.push(to)
  return clean
}

function polylineMidpoint(pts: readonly Point[]): Point {
  if (pts.length === 0) return { x: 0, y: 0 }
  if (pts.length === 1) return pts[0]
  let total = 0
  const lens: number[] = []
  for (let i = 1; i < pts.length; i++) {
    const len = Math.hypot(pts[i].x - pts[i - 1].x, pts[i].y - pts[i - 1].y)
    lens.push(len)
    total += len
  }
  if (total <= 1e-6) return pts[0]
  let target = total / 2
  for (let i = 0; i < lens.length; i++) {
    if (target <= lens[i] || i === lens.length - 1) {
      const t = lens[i] > 1e-6 ? target / lens[i] : 0
      return {
        x: pts[i].x + (pts[i + 1].x - pts[i].x) * t,
        y: pts[i].y + (pts[i + 1].y - pts[i].y) * t,
      }
    }
    target -= lens[i]
  }
  return pts[pts.length - 1]
}

export function connectorControlPoints(
  connector: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): ConnectorPathData {
  const { from, to, fromDir, toDir } = resolveConnectorEndpoints(connector, objectMap)
  const routing: ConnectorRouting = connector.routing ?? 'curved'

  if (routing === 'straight') {
    const tan = normalizeVec(to.x - from.x, to.y - from.y, 1, 0)
    return {
      routing,
      from,
      to,
      fromDir,
      toDir,
      waypoints: [from, to],
      midpoint: { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 },
      startTangent: tan,
      endTangent: tan,
    }
  }

  if (routing === 'elbow') {
    const waypoints = buildElbowWaypoints(from, to, fromDir, toDir)
    const first = waypoints[0]
    const second = waypoints[1] ?? to
    const prevLast = waypoints[waypoints.length - 2] ?? from
    const last = waypoints[waypoints.length - 1]
    return {
      routing,
      from,
      to,
      fromDir,
      toDir,
      waypoints,
      midpoint: polylineMidpoint(waypoints),
      startTangent: normalizeVec(second.x - first.x, second.y - first.y, fromDir.x, fromDir.y),
      endTangent: normalizeVec(last.x - prevLast.x, last.y - prevLast.y, -toDir.x, -toDir.y),
    }
  }

  // Curved (cubic bezier)
  const dist = Math.hypot(to.x - from.x, to.y - from.y)
  const handleLen = clamp(dist * 0.42, 32, 180)
  const cp1: Point = {
    x: from.x + fromDir.x * handleLen,
    y: from.y + fromDir.y * handleLen,
  }
  const cp2: Point = {
    x: to.x + toDir.x * handleLen,
    y: to.y + toDir.y * handleLen,
  }
  return {
    routing: 'curved',
    from,
    to,
    fromDir,
    toDir,
    cp1,
    cp2,
    midpoint: evalCubicBezier(from, cp1, cp2, to, 0.5),
    startTangent: normalizeVec(cp1.x - from.x, cp1.y - from.y, fromDir.x, fromDir.y),
    endTangent: normalizeVec(to.x - cp2.x, to.y - cp2.y, -toDir.x, -toDir.y),
  }
}

export const ELBOW_CORNER_RADIUS = 14

export interface SampledConnectorPath {
  points: Point[]
  cumLengths: number[]
  totalLength: number
  isDirectional: boolean
  reverseFlow: boolean
}

/**
 * Samples an orthogonal/polyline path with exact circular arc corners matching
 * Canvas2D `arcTo(..., radius)` so stroke and moving glow align to sub-pixel precision.
 */
export function sampleElbowPolyline(
  waypoints: readonly Point[],
  radius = ELBOW_CORNER_RADIUS,
): Point[] {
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
      // Exact circular 90-degree arc matching ctx.arcTo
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
      // Non-orthogonal fallback: smooth quadratic corner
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

/**
 * Samples a connector's exact rendered path (straight, curved Bézier, or
 * rounded-corner elbow) into an arc-length-parameterized polyline oriented in
 * the arrow's direction of flow.
 */
export function sampleConnectorPath(
  connector: ConnectorObject,
  objects: readonly CanvasObject[] | ReadonlyMap<string, CanvasObject>,
): SampledConnectorPath {
  const objectMap = objects instanceof Map ? objects : buildObjectMap(objects as readonly CanvasObject[])
  const path = connectorControlPoints(connector, objectMap)
  const endArrow = connector.endArrow ?? 'arrow'
  const startArrow = connector.startArrow ?? 'none'
  const isDirectional = endArrow !== 'none' || startArrow !== 'none'
  const reverseFlow = endArrow === 'none' && startArrow !== 'none'

  let points: Point[]
  if (path.routing === 'straight') {
    points = [path.from, path.to]
  } else if (path.routing === 'elbow' && path.waypoints) {
    points = sampleElbowPolyline(path.waypoints, ELBOW_CORNER_RADIUS)
  } else if (path.cp1 && path.cp2) {
    const steps = 40
    points = new Array<Point>(steps + 1)
    for (let i = 0; i <= steps; i++) {
      points[i] = evalCubicBezier(path.from, path.cp1, path.cp2, path.to, i / steps)
    }
  } else {
    points = [path.from, path.to]
  }

  if (reverseFlow && points.length > 1) {
    points = [...points].reverse()
  }

  const cumLengths = new Array<number>(points.length)
  cumLengths[0] = 0
  let total = 0
  for (let i = 1; i < points.length; i++) {
    total += Math.hypot(points[i].x - points[i - 1].x, points[i].y - points[i - 1].y)
    cumLengths[i] = total
  }

  return {
    points,
    cumLengths,
    totalLength: total,
    isDirectional,
    reverseFlow,
  }
}

function pointAtDistance(sampled: SampledConnectorPath, dist: number): { point: Point; segIdx: number } {
  const { points, cumLengths, totalLength } = sampled
  if (dist <= 0 || points.length <= 1) return { point: points[0], segIdx: 0 }
  if (dist >= totalLength) return { point: points[points.length - 1], segIdx: points.length - 2 }

  // Binary search for segment containing dist
  let lo = 0
  let hi = cumLengths.length - 2
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1
    if (cumLengths[mid] <= dist) lo = mid
    else hi = mid - 1
  }
  const segStart = cumLengths[lo]
  const segLen = cumLengths[lo + 1] - segStart
  const t = segLen > 1e-6 ? (dist - segStart) / segLen : 0
  return {
    point: {
      x: points[lo].x + (points[lo + 1].x - points[lo].x) * t,
      y: points[lo].y + (points[lo + 1].y - points[lo].y) * t,
    },
    segIdx: lo,
  }
}

/**
 * Extracts an interpolated sub-polyline between arc-length distances
 * `[startDist, endDist]` along a `SampledConnectorPath`.
 */
export function extractSubPath(
  sampled: SampledConnectorPath,
  startDist: number,
  endDist: number,
): Point[] {
  if (sampled.points.length < 2 || sampled.totalLength <= 1e-4) return []
  const s = clamp(startDist, 0, sampled.totalLength)
  const e = clamp(endDist, 0, sampled.totalLength)
  if (e <= s + 1e-4) return []

  const startHit = pointAtDistance(sampled, s)
  const endHit = pointAtDistance(sampled, e)
  const out: Point[] = [startHit.point]

  for (let i = startHit.segIdx + 1; i <= endHit.segIdx; i++) {
    if (sampled.cumLengths[i] > s + 1e-4 && sampled.cumLengths[i] < e - 1e-4) {
      out.push(sampled.points[i])
    }
  }
  out.push(endHit.point)
  return out
}

export function computeConnectorBounds(
  connector: ConnectorObject,
  objectMap?: ReadonlyMap<string, CanvasObject>,
): Rect {
  const map = objectMap ?? new Map<string, CanvasObject>()
  const path = connectorControlPoints(connector, map)
  const pad = Math.max(10, (connector.style?.strokeWidth ?? 2) * 4)
  let minX = Math.min(path.from.x, path.to.x)
  let maxX = Math.max(path.from.x, path.to.x)
  let minY = Math.min(path.from.y, path.to.y)
  let maxY = Math.max(path.from.y, path.to.y)

  if (path.routing === 'curved' && path.cp1 && path.cp2) {
    // Each coordinate reaches an interior extremum only where its derivative vanishes.
    for (const axis of ['x', 'y'] as const) {
      const p0 = path.from[axis], p1 = path.cp1[axis], p2 = path.cp2[axis], p3 = path.to[axis]
      const a = -p0 + 3 * p1 - 3 * p2 + p3
      const b = 2 * (p0 - 2 * p1 + p2)
      const c = p1 - p0
      const disc = b * b - 4 * a * c
      if (disc < 0) continue
      const roots = Math.abs(a) < 1e-9
        ? (b === 0 ? [] : [-c / b])
        : [(-b + Math.sqrt(disc)) / (2 * a), (-b - Math.sqrt(disc)) / (2 * a)]
      for (const t of roots) {
        if (t <= 0 || t >= 1) continue
        const pt = evalCubicBezier(path.from, path.cp1, path.cp2, path.to, t)
        minX = Math.min(minX, pt.x)
        maxX = Math.max(maxX, pt.x)
        minY = Math.min(minY, pt.y)
        maxY = Math.max(maxY, pt.y)
      }
    }
  } else if (path.waypoints) {
    for (let i = 0; i < path.waypoints.length; i++) {
      const pt = path.waypoints[i]
      if (pt.x < minX) minX = pt.x
      if (pt.x > maxX) maxX = pt.x
      if (pt.y < minY) minY = pt.y
      if (pt.y > maxY) maxY = pt.y
    }
  }

  return {
    x: minX - pad,
    y: minY - pad,
    width: Math.max(0, maxX - minX) + pad * 2,
    height: Math.max(0, maxY - minY) + pad * 2,
  }
}

export function hitTestConnector(
  pt: Point,
  connector: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
  tolerance = 8,
): boolean {
  const tol = Math.max(tolerance, (connector.style?.strokeWidth ?? 2) / 2 + 4)
  const tolSq = tol * tol
  const path = connectorControlPoints(connector, objectMap)

  if (path.routing === 'straight') {
    return pointToSegmentDistSq(pt, path.from, path.to) <= tolSq
  }

  if (path.routing === 'elbow' && path.waypoints) {
    for (let i = 1; i < path.waypoints.length; i++) {
      if (pointToSegmentDistSq(pt, path.waypoints[i - 1], path.waypoints[i]) <= tolSq) {
        return true
      }
    }
    return false
  }

  if (path.cp1 && path.cp2) {
    const steps = 24
    let prev = path.from
    for (let i = 1; i <= steps; i++) {
      const curr = evalCubicBezier(path.from, path.cp1, path.cp2, path.to, i / steps)
      if (pointToSegmentDistSq(pt, prev, curr) <= tolSq) return true
      prev = curr
    }
  }
  return false
}

export function connectorIntersectsRect(
  connector: ConnectorObject,
  rect: Rect,
  objectMap?: ReadonlyMap<string, CanvasObject>,
): boolean {
  const map = objectMap ?? new Map<string, CanvasObject>()
  const path = connectorControlPoints(connector, map)

  if (path.routing === 'straight') {
    return segmentIntersectsRect(path.from, path.to, rect)
  }

  if (path.routing === 'elbow' && path.waypoints) {
    for (let i = 1; i < path.waypoints.length; i++) {
      if (segmentIntersectsRect(path.waypoints[i - 1], path.waypoints[i], rect)) {
        return true
      }
    }
    return false
  }

  if (path.cp1 && path.cp2) {
    // Quick convex-hull AABB reject
    const hullMinX = Math.min(path.from.x, path.cp1.x, path.cp2.x, path.to.x)
    const hullMaxX = Math.max(path.from.x, path.cp1.x, path.cp2.x, path.to.x)
    const hullMinY = Math.min(path.from.y, path.cp1.y, path.cp2.y, path.to.y)
    const hullMaxY = Math.max(path.from.y, path.cp1.y, path.cp2.y, path.to.y)
    if (
      hullMaxX < rect.x ||
      hullMinX > rect.x + rect.width ||
      hullMaxY < rect.y ||
      hullMinY > rect.y + rect.height
    ) {
      return false
    }
    const steps = 20
    let prev = path.from
    for (let i = 1; i <= steps; i++) {
      const curr = evalCubicBezier(path.from, path.cp1, path.cp2, path.to, i / steps)
      if (segmentIntersectsRect(prev, curr, rect)) return true
      prev = curr
    }
  }
  return false
}

function toIdSet(ids: ReadonlySet<string> | readonly string[]): ReadonlySet<string> {
  return ids instanceof Set ? ids : new Set(ids)
}

export function recomputeAttachedConnectors(
  objects: readonly CanvasObject[],
  movedIds: ReadonlySet<string> | readonly string[],
): CanvasObject[] {
  const moved = toIdSet(movedIds)
  if (moved.size === 0) return [...objects]
  const map = buildObjectMap(objects)

  return objects.map(obj => {
    if (obj.type !== 'connector') return obj
    const touchesFrom = Boolean(obj.from.objectId && moved.has(obj.from.objectId))
    const touchesTo = Boolean(obj.to.objectId && moved.has(obj.to.objectId))
    if (!touchesFrom && !touchesTo) return obj

    const resolved = resolveConnectorEndpoints(obj, map)
    const updated: ConnectorObject = {
      ...obj,
      from: { ...obj.from, x: resolved.from.x, y: resolved.from.y },
      to: { ...obj.to, x: resolved.to.x, y: resolved.to.y },
    }
    const bbox = computeConnectorBounds(updated, map)
    return {
      ...updated,
      x: bbox.x,
      y: bbox.y,
      width: bbox.width,
      height: bbox.height,
    }
  })
}

export function detachConnectorsForDeleted(
  objects: readonly CanvasObject[],
  deletedIds: ReadonlySet<string> | readonly string[],
): CanvasObject[] {
  const deleted = toIdSet(deletedIds)
  if (deleted.size === 0) return [...objects]
  const preMap = buildObjectMap(objects)
  const out: CanvasObject[] = []

  for (let i = 0; i < objects.length; i++) {
    const obj = objects[i]
    if (deleted.has(obj.id)) continue
    if (obj.type !== 'connector') {
      out.push(obj)
      continue
    }

    const detachFrom = Boolean(obj.from.objectId && deleted.has(obj.from.objectId))
    const detachTo = Boolean(obj.to.objectId && deleted.has(obj.to.objectId))
    if (!detachFrom && !detachTo) {
      out.push(obj)
      continue
    }

    const resolved = resolveConnectorEndpoints(obj, preMap)
    const nextFrom: ConnectorEnd = detachFrom
      ? {
          x: resolved.from.x,
          y: resolved.from.y,
          ...(obj.from.extra ? { extra: obj.from.extra } : {}),
        }
      : { ...obj.from, x: resolved.from.x, y: resolved.from.y }

    const nextTo: ConnectorEnd = detachTo
      ? {
          x: resolved.to.x,
          y: resolved.to.y,
          ...(obj.to.extra ? { extra: obj.to.extra } : {}),
        }
      : { ...obj.to, x: resolved.to.x, y: resolved.to.y }

    const updated: ConnectorObject = {
      ...obj,
      from: nextFrom,
      to: nextTo,
    }
    const bbox = computeConnectorBounds(updated, preMap)
    out.push({
      ...updated,
      x: bbox.x,
      y: bbox.y,
      width: bbox.width,
      height: bbox.height,
    })
  }

  return out
}

// ---------------------------------------------------------------------------
// Bounds & Scene Camera Fitting
// ---------------------------------------------------------------------------

export function getObjectBounds(
  obj: CanvasObject,
  objectMap?: ReadonlyMap<string, CanvasObject>,
): Rect {
  if (obj.type === 'connector') {
    if (objectMap) return computeConnectorBounds(obj, objectMap)
    if (obj.width > 0 || obj.height > 0) {
      return { x: obj.x, y: obj.y, width: obj.width, height: obj.height }
    }
    return computeConnectorBounds(obj)
  }

  // The rotation pivot stays at the body center even when the title extends above it.
  const center = { x: obj.x + obj.width / 2, y: obj.y + obj.height / 2 }
  let { x, y, width, height } = obj
  if (obj.type === 'stroke') {
    if (!width && !height && obj.points.length) {
      let right = -Infinity, bottom = -Infinity
      x = y = Infinity
      for (const [px, py] of obj.points) {
        x = Math.min(x, obj.x + px)
        y = Math.min(y, obj.y + py)
        right = Math.max(right, obj.x + px)
        bottom = Math.max(bottom, obj.y + py)
      }
      width = right - x
      height = bottom - y
    }
    const pad = Math.max(0.75, (obj.style?.strokeWidth ?? 2.5) * 0.64)
    x -= pad
    y -= pad
    width += pad * 2
    height += pad * 2
  } else if (obj.type === 'frame' && obj.title) {
    const header = Math.max(24, (obj.style?.fontSize ?? 13) + 10) + 6
    y -= header
    height += header
  }
  if (!obj.rotation) return { x, y, width, height }
  const mid = rotatePoint({ x: x + width / 2, y: y + height / 2 }, center, obj.rotation)
  const cos = Math.abs(Math.cos(obj.rotation * DEG_TO_RAD))
  const sin = Math.abs(Math.sin(obj.rotation * DEG_TO_RAD))
  const w = cos * width + sin * height
  const h = cos * height + sin * width
  return { x: mid.x - w / 2, y: mid.y - h / 2, width: w, height: h }
}

export function computeSceneBounds(
  objects: readonly CanvasObject[],
  objectMap?: ReadonlyMap<string, CanvasObject>,
): Rect | null {
  if (objects.length === 0) return null
  const map = objectMap ?? buildObjectMap(objects)
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity

  for (let i = 0; i < objects.length; i++) {
    const b = getObjectBounds(objects[i], map)
    if (b.x < minX) minX = b.x
    if (b.y < minY) minY = b.y
    if (b.x + b.width > maxX) maxX = b.x + b.width
    if (b.y + b.height > maxY) maxY = b.y + b.height
  }

  if (!Number.isFinite(minX)) return null
  return {
    x: minX,
    y: minY,
    width: Math.max(0, maxX - minX),
    height: Math.max(0, maxY - minY),
  }
}

export function fitBounds(
  bounds: Rect | null,
  viewportWidth: number,
  viewportHeight: number,
  padding = 64,
  minZoom = 0,
  maxZoom = 1.5,
): CameraState {
  if (!bounds || viewportWidth <= 0 || viewportHeight <= 0) {
    return homeCamera()
  }
  padding = Math.min(padding, viewportWidth / 3, viewportHeight / 3)
  const availW = Math.max(1, viewportWidth - padding * 2)
  const availH = Math.max(1, viewportHeight - padding * 2)
  const bw = Math.max(bounds.width, 1)
  const bh = Math.max(bounds.height, 1)
  const zoom = clamp(Math.min(availW / bw, availH / bh), minZoom, maxZoom)
  const cx = bounds.x + bounds.width / 2
  const cy = bounds.y + bounds.height / 2
  return {
    x: cx - viewportWidth / (2 * zoom),
    y: cy - viewportHeight / (2 * zoom),
    zoom,
  }
}

// ---------------------------------------------------------------------------
// Stroke Normalization, Simplification & Hit Testing
// ---------------------------------------------------------------------------

function rdpSimplify(
  pts: readonly [number, number, number][],
  epsilon: number,
): [number, number, number][] {
  if (pts.length <= 2) return pts.map(p => [p[0], p[1], p[2]])
  const epsSq = epsilon * epsilon
  const keep = new Uint8Array(pts.length)
  keep[0] = 1
  keep[pts.length - 1] = 1

  const stack: Array<[number, number]> = [[0, pts.length - 1]]
  while (stack.length > 0) {
    const [start, end] = stack.pop()!
    let maxDistSq = -1
    let maxIdx = -1
    const a: Point = { x: pts[start][0], y: pts[start][1] }
    const b: Point = { x: pts[end][0], y: pts[end][1] }

    const dx = b.x - a.x, dy = b.y - a.y
    for (let i = start + 1; i < end; i++) {
      // Keep pressure extrema even on a perfectly straight line.
      const t = clamp(((pts[i][0] - a.x) * dx + (pts[i][1] - a.y) * dy) /
        (dx * dx + dy * dy || 1), 0, 1)
      const predicted = pts[start][2] + (pts[end][2] - pts[start][2]) * t
      const pressureError = (pts[i][2] - predicted) / 0.055
      const dSq = Math.max((pts[i][0] - a.x - t * dx) ** 2 + (pts[i][1] - a.y - t * dy) ** 2,
        pressureError * pressureError * epsSq)
      if (dSq > maxDistSq) {
        maxDistSq = dSq
        maxIdx = i
      }
    }

    if (maxDistSq > epsSq && maxIdx !== -1) {
      keep[maxIdx] = 1
      stack.push([start, maxIdx], [maxIdx, end])
    }
  }

  const out: [number, number, number][] = []
  for (let i = 0; i < pts.length; i++) {
    if (keep[i]) out.push([pts[i][0], pts[i][1], pts[i][2]])
  }
  return out
}

export function normalizeStrokePoints(
  worldPoints: readonly [number, number, number][],
  simplifyEpsilon = 0.6,
): { x: number; y: number; width: number; height: number; points: StrokePoint[] } {
  if (worldPoints.length === 0) {
    return { x: 0, y: 0, width: 0, height: 0, points: [] }
  }

  // Distance pre-filter to remove redundant jitter samples while preserving endpoints
  const filtered: [number, number, number][] = [worldPoints[0]]
  const minDistSq = 0.25 // 0.5 world units
  for (let i = 1; i < worldPoints.length - 1; i++) {
    const prev = filtered[filtered.length - 1]
    const dx = worldPoints[i][0] - prev[0]
    const dy = worldPoints[i][1] - prev[1]
    if (dx * dx + dy * dy >= minDistSq || Math.abs(worldPoints[i][2] - prev[2]) >= 0.05) {
      filtered.push(worldPoints[i])
    }
  }
  if (worldPoints.length > 1) {
    filtered.push(worldPoints[worldPoints.length - 1])
  }

  const simplified =
    simplifyEpsilon > 0 && filtered.length > 2 ? rdpSimplify(filtered, simplifyEpsilon) : filtered

  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  for (let i = 0; i < simplified.length; i++) {
    const [x, y] = simplified[i]
    if (x < minX) minX = x
    if (x > maxX) maxX = x
    if (y < minY) minY = y
    if (y > maxY) maxY = y
  }

  const points: StrokePoint[] = simplified.map(([x, y, p]) => [
    Math.round((x - minX) * 100) / 100,
    Math.round((y - minY) * 100) / 100,
    Math.round(clamp(Number.isFinite(p) ? p : DEFAULT_PRESSURE, 0, 1) * 1000) / 1000,
  ])

  return {
    x: minX,
    y: minY,
    width: Math.max(0, maxX - minX),
    height: Math.max(0, maxY - minY),
    points,
  }
}

function unrotateStrokePoint(pt: Point, stroke: StrokeObject): Point {
  if (!stroke.rotation) return pt
  return rotatePoint(pt, { x: stroke.x + stroke.width / 2, y: stroke.y + stroke.height / 2 }, -stroke.rotation)
}

export function hitTestStroke(pt: Point, stroke: StrokeObject, tolerance = 6): boolean {
  pt = unrotateStrokePoint(pt, stroke)
  const halfW = (stroke.style?.strokeWidth ?? 2.5) * 0.64
  const r = tolerance + halfW
  if (
    pt.x < stroke.x - r ||
    pt.x > stroke.x + stroke.width + r ||
    pt.y < stroke.y - r ||
    pt.y > stroke.y + stroke.height + r
  ) {
    return false
  }
  const pts = stroke.points
  if (pts.length === 0) return false
  const rSq = r * r
  if (pts.length === 1) {
    return distanceSq(pt, { x: stroke.x + pts[0][0], y: stroke.y + pts[0][1] }) <= rSq
  }
  let prev: Point = { x: stroke.x + pts[0][0], y: stroke.y + pts[0][1] }
  for (let i = 1; i < pts.length; i++) {
    const curr: Point = { x: stroke.x + pts[i][0], y: stroke.y + pts[i][1] }
    if (pointToSegmentDistSq(pt, prev, curr) <= rSq) return true
    prev = curr
  }
  return false
}

export function strokeIntersectsSegment(
  stroke: StrokeObject,
  a: Point,
  b: Point,
  radius = 8,
): boolean {
  a = unrotateStrokePoint(a, stroke)
  b = unrotateStrokePoint(b, stroke)
  const halfW = (stroke.style?.strokeWidth ?? 2.5) * 0.64
  const r = radius + halfW
  const segMinX = Math.min(a.x, b.x) - r
  const segMaxX = Math.max(a.x, b.x) + r
  const segMinY = Math.min(a.y, b.y) - r
  const segMaxY = Math.max(a.y, b.y) + r

  if (
    stroke.x + stroke.width < segMinX ||
    stroke.x > segMaxX ||
    stroke.y + stroke.height < segMinY ||
    stroke.y > segMaxY
  ) {
    return false
  }

  const pts = stroke.points
  if (pts.length === 0) return false
  const rSq = r * r
  if (pts.length === 1) {
    return pointToSegmentDistSq({ x: stroke.x + pts[0][0], y: stroke.y + pts[0][1] }, a, b) <= rSq
  }
  let prev: Point = { x: stroke.x + pts[0][0], y: stroke.y + pts[0][1] }
  for (let i = 1; i < pts.length; i++) {
    const curr: Point = { x: stroke.x + pts[i][0], y: stroke.y + pts[i][1] }
    if (segmentToSegmentDistSq(prev, curr, a, b) <= rSq) return true
    prev = curr
  }
  return false
}

// ---------------------------------------------------------------------------
// Object Hit Testing, Frame Membership & Resizing
// ---------------------------------------------------------------------------

function pointInTriangle(p: Point, a: Point, b: Point, c: Point): boolean {
  const d1 = orient2d(a, b, p)
  const d2 = orient2d(b, c, p)
  const d3 = orient2d(c, a, p)
  const hasNeg = d1 < 0 || d2 < 0 || d3 < 0
  const hasPos = d1 > 0 || d2 > 0 || d3 > 0
  return !(hasNeg && hasPos)
}

export function hitTestObject(
  pt: Point,
  obj: CanvasObject,
  objectMap?: ReadonlyMap<string, CanvasObject>,
  tolerance = 6,
): boolean {
  if (obj.type === 'stroke') {
    return hitTestStroke(pt, obj, tolerance)
  }
  if (obj.type === 'connector') {
    return hitTestConnector(pt, obj, objectMap ?? new Map(), tolerance)
  }

  const local = worldToObjectLocal(pt, obj)
  const w = obj.width
  const h = obj.height

  if (obj.type === 'frame') {
    const borderTol = Math.max(tolerance, 10)
    // Header tab sits just above or inside top of frame
    const inHeader =
      local.x >= -borderTol &&
      local.x <= w + borderTol &&
      local.y >= -Math.max(28, (obj.style?.fontSize ?? 13) + 14) &&
      local.y <= 32
    if (inHeader) return true

    const inOuter =
      local.x >= -borderTol &&
      local.x <= w + borderTol &&
      local.y >= -borderTol &&
      local.y <= h + borderTol
    if (!inOuter) return false

    const inInner =
      local.x > borderTol &&
      local.x < w - borderTol &&
      local.y > borderTol &&
      local.y < h - borderTol
    return !inInner
  }

  if (obj.type === 'shape') {
    const hw = Math.max(w / 2, 1)
    const hh = Math.max(h / 2, 1)
    const cx = w / 2
    const cy = h / 2

    if (obj.shape === 'diamond') {
      const nx = Math.abs(local.x - cx) / (hw + tolerance)
      const ny = Math.abs(local.y - cy) / (hh + tolerance)
      return nx + ny <= 1
    }

    if (obj.shape === 'ellipse') {
      const nx = (local.x - cx) / (hw + tolerance)
      const ny = (local.y - cy) / (hh + tolerance)
      return nx * nx + ny * ny <= 1
    }

    if (obj.shape === 'triangle') {
      const a: Point = { x: w / 2, y: 0 }
      const b: Point = { x: w, y: h }
      const c: Point = { x: 0, y: h }
      if (pointInTriangle(local, a, b, c)) return true
      const tolSq = tolerance * tolerance
      return (
        pointToSegmentDistSq(local, a, b) <= tolSq ||
        pointToSegmentDistSq(local, b, c) <= tolSq ||
        pointToSegmentDistSq(local, c, a) <= tolSq
      )
    }

    if (obj.shape === 'pill') {
      const pad = tolerance * 0.5
      if (local.x < -pad || local.x > w + pad || local.y < -pad || local.y > h + pad) {
        return false
      }
      const r = Math.min(w, h) / 2
      if (w >= h) {
        if (local.x >= r && local.x <= w - r) return true
        const capX = local.x < r ? r : w - r
        const dx = local.x - capX
        const dy = local.y - h / 2
        return dx * dx + dy * dy <= (r + pad) * (r + pad)
      } else {
        if (local.y >= r && local.y <= h - r) return true
        const capY = local.y < r ? r : h - r
        const dx = local.x - w / 2
        const dy = local.y - capY
        return dx * dx + dy * dy <= (r + pad) * (r + pad)
      }
    }

    // rectangle / rounded
    return (
      local.x >= -tolerance * 0.5 &&
      local.x <= w + tolerance * 0.5 &&
      local.y >= -tolerance * 0.5 &&
      local.y <= h + tolerance * 0.5
    )
  }

  // note, text, card, unknown
  const pad = Math.min(tolerance, 4)
  return local.x >= -pad && local.x <= w + pad && local.y >= -pad && local.y <= h + pad
}

/**
 * Expand a selection set with explicit members of any selected frame (`obj.frameId === frame.id`).
 * Visual overlap alone NEVER establishes frame membership.
 */
export function expandWithFrameMembers(
  selectedIds: ReadonlySet<string> | readonly string[],
  objects: readonly CanvasObject[],
): Set<string> {
  const result = new Set<string>(selectedIds)
  const queue: string[] = []
  const byId = buildObjectMap(objects)

  for (const id of result) {
    const obj = byId.get(id)
    if (obj && obj.type === 'frame') queue.push(id)
  }

  const visitedFrames = new Set<string>(queue)
  while (queue.length > 0) {
    const frameId = queue.pop()!
    for (let i = 0; i < objects.length; i++) {
      const obj = objects[i]
      if ((obj.frameId ?? obj.parentId) === frameId && !result.has(obj.id)) {
        result.add(obj.id)
        if (obj.type === 'frame' && !visitedFrames.has(obj.id)) {
          visitedFrames.add(obj.id)
          queue.push(obj.id)
        }
      }
    }
  }

  return result
}

export function getResizeHandles(bounds: Rect & { rotation?: number }): ResizeHandle[] {
  const x0 = bounds.x
  const xm = bounds.x + bounds.width / 2
  const x1 = bounds.x + bounds.width
  const y0 = bounds.y
  const ym = bounds.y + bounds.height / 2
  const y1 = bounds.y + bounds.height

  const handles: ResizeHandle[] = [
    { kind: 'nw', x: x0, y: y0 },
    { kind: 'n', x: xm, y: y0 },
    { kind: 'ne', x: x1, y: y0 },
    { kind: 'e', x: x1, y: ym },
    { kind: 'se', x: x1, y: y1 },
    { kind: 's', x: xm, y: y1 },
    { kind: 'sw', x: x0, y: y1 },
    { kind: 'w', x: x0, y: ym },
  ]
  if (!bounds.rotation) return handles
  const center = { x: xm, y: ym }
  return handles.map(handle => ({ ...handle, ...rotatePoint(handle, center, bounds.rotation!) }))
}

export const MAX_CANVAS_COORD = 1e6

export function clampCoord(v: number): number {
  if (!Number.isFinite(v)) return 0
  return Math.max(-MAX_CANVAS_COORD, Math.min(MAX_CANVAS_COORD, v))
}

export function clampDim(v: number): number {
  if (!Number.isFinite(v)) return 0
  return Math.max(0, Math.min(MAX_CANVAS_COORD, v))
}

export function resizeObject<T extends CanvasObject>(
  obj: T,
  handle: HandleKind,
  dx: number,
  dy: number,
  keepAspect = false,
  minWidth = MIN_OBJ_W,
  minHeight = MIN_OBJ_H,
): T {
  return withResizedBounds(obj, resizeBounds(obj, handle, dx, dy, keepAspect, minWidth, minHeight))
}

function resizeBounds(
  obj: Rect & { rotation?: number },
  handle: HandleKind,
  dx: number,
  dy: number,
  keepAspect: boolean,
  minWidth: number,
  minHeight: number,
): Rect {
  // For rotated objects, project world delta into the object's local axes so
  // resize handles track the pointer in rotated space and keep the opposite anchor fixed.
  const rotDeg = obj.rotation ?? 0
  let localDx = dx
  let localDy = dy
  if (rotDeg) {
    const rad = (-rotDeg * Math.PI) / 180
    const cos = Math.cos(rad)
    const sin = Math.sin(rad)
    localDx = dx * cos - dy * sin
    localDy = dx * sin + dy * cos
  }

  const right0 = obj.x + obj.width
  const bottom0 = obj.y + obj.height

  let x = obj.x
  let y = obj.y
  let width = obj.width
  let height = obj.height

  const movesW = handle === 'nw' || handle === 'w' || handle === 'sw'
  const movesE = handle === 'ne' || handle === 'e' || handle === 'se'
  const movesN = handle === 'nw' || handle === 'n' || handle === 'ne'
  const movesS = handle === 'sw' || handle === 's' || handle === 'se'

  if (movesW) {
    const newW = clampDim(Math.max(minWidth, obj.width - localDx))
    x = right0 - newW
    width = newW
  } else if (movesE) {
    width = clampDim(Math.max(minWidth, obj.width + localDx))
  }

  if (movesN) {
    const newH = clampDim(Math.max(minHeight, obj.height - localDy))
    y = bottom0 - newH
    height = newH
  } else if (movesS) {
    height = clampDim(Math.max(minHeight, obj.height + localDy))
  }

  if (keepAspect && obj.width > 0 && obj.height > 0) {
    const aspect = obj.width / obj.height
    const isCorner = (movesW || movesE) && (movesN || movesS)
    if (isCorner) {
      const scaleW = width / obj.width
      const scaleH = height / obj.height
      if (Math.abs(scaleW - 1) >= Math.abs(scaleH - 1)) {
        height = clampDim(Math.max(minHeight, width / aspect))
        width = clampDim(height * aspect)
      } else {
        width = clampDim(Math.max(minWidth, height * aspect))
        height = clampDim(width / aspect)
      }
      if (movesW) x = right0 - width
      if (movesN) y = bottom0 - height
    } else if (movesW || movesE) {
      const cy = obj.y + obj.height / 2
      height = clampDim(Math.max(minHeight, width / aspect))
      width = clampDim(height * aspect)
      if (movesW) x = right0 - width
      y = cy - height / 2
    } else if (movesN || movesS) {
      const cx = obj.x + obj.width / 2
      width = clampDim(Math.max(minWidth, height * aspect))
      height = clampDim(width / aspect)
      x = cx - width / 2
      if (movesN) y = bottom0 - height
    }
  }

  if (rotDeg) {
    // Adjust center in world space so the anchor opposite the dragged handle stays fixed.
    const oldCx = obj.x + obj.width / 2
    const oldCy = obj.y + obj.height / 2
    const localShiftX = (x + width / 2) - oldCx
    const localShiftY = (y + height / 2) - oldCy
    const rad = (rotDeg * Math.PI) / 180
    const cos = Math.cos(rad)
    const sin = Math.sin(rad)
    const newCx = oldCx + localShiftX * cos - localShiftY * sin
    const newCy = oldCy + localShiftX * sin + localShiftY * cos
    x = newCx - width / 2
    y = newCy - height / 2
  }

  x = clampCoord(x)
  y = clampCoord(y)
  width = clampDim(width)
  height = clampDim(height)

  return { x, y, width, height }
}

/** Resize one bounding box, constraining its scale so no member hits a minimum independently. */
export function resizeGroup(
  objects: readonly CanvasObject[],
  targets: ReadonlySet<string>,
  bounds: Rect,
  handle: HandleKind,
  dx: number,
  dy: number,
  keepAspect: boolean,
  minSize: (obj: CanvasObject) => { width: number; height: number },
): CanvasObject[] {
  let minScaleX = 0
  let minScaleY = 0
  for (const obj of objects) {
    if (!targets.has(obj.id) || obj.locked) continue
    const min = minSize(obj)
    if (obj.width) minScaleX = Math.max(minScaleX, Math.min(1, min.width / obj.width))
    if (obj.height) minScaleY = Math.max(minScaleY, Math.min(1, min.height / obj.height))
    if (obj.type === 'card' && obj.target?.lockAspectRatio) keepAspect = true
  }
  const box = resizeBounds(bounds, handle, dx, dy,
    keepAspect, bounds.width * minScaleX, bounds.height * minScaleY)
  const sx = bounds.width ? box.width / bounds.width : 1
  const sy = bounds.height ? box.height / bounds.height : 1
  return objects.map(obj => {
    if (!targets.has(obj.id) || obj.locked) return obj
    return withResizedBounds(obj, {
      x: clampCoord(box.x + (obj.x - bounds.x) * sx),
      y: clampCoord(box.y + (obj.y - bounds.y) * sy),
      width: clampDim(obj.width * sx),
      height: clampDim(obj.height * sy),
    })
  })
}

function withResizedBounds<T extends CanvasObject>(obj: T, { x, y, width, height }: Rect): T {
  if (obj.type === 'stroke') {
    const sx = obj.width > 1e-6 ? width / obj.width : 1
    const sy = obj.height > 1e-6 ? height / obj.height : 1
    const scaledPoints: StrokePoint[] = obj.points.map(([px, py, p]) => [
      Math.round(px * sx * 100) / 100,
      Math.round(py * sy * 100) / 100,
      p,
    ])
    return {
      ...obj,
      x,
      y,
      width,
      height,
      points: scaledPoints,
    }
  }

  return {
    ...obj,
    x,
    y,
    width,
    height,
  }
}

export const CARD_CHROME_WIDTH = 2
export const CARD_DEFAULT_CHROME_HEIGHT = 36
export const CARD_IMAGE_CHROME_HEIGHT = 0
const MAX_AUTO_FIT_INNER = 4000
const NON_IMAGE_MEDIA_EXT_RE = /\.(?:mp3|wav|m4a|ogg|flac|aac|mp4|webm|mov|m4v)$/i

/**
 * Returns true when `card` is a pure image media card that renders chromeless
 * (without a top header bar). Audio, video, document, presentation,
 * spreadsheet, URL, and browser cards keep their headers.
 */
export function isPureImageMediaCard(
  card: Pick<CardObject, 'cardKind' | 'asset' | 'target'>,
  resolvedMediaKind?: string,
): boolean {
  if (card.cardKind !== 'media') return false
  const kind = resolvedMediaKind || card.target?.mediaKind
  if (kind === 'audio' || kind === 'video') return false
  if (kind === 'image') return true
  if (card.asset && NON_IMAGE_MEDIA_EXT_RE.test(card.asset.trim())) return false
  return true
}

export function defaultChromeHeightForCard(
  card: Pick<CardObject, 'cardKind' | 'asset' | 'target'>,
  resolvedMediaKind?: string,
): number {
  return isPureImageMediaCard(card, resolvedMediaKind)
    ? CARD_IMAGE_CHROME_HEIGHT
    : CARD_DEFAULT_CHROME_HEIGHT
}

/**
 * Snap an image card's outer dimensions so its inner image frame matches
 * `naturalWidth / naturalHeight`, keeping its current width when possible.
 */
export function fitCardToImageRatio(
  card: CardObject,
  naturalWidth: number,
  naturalHeight: number,
  chromeHeight = defaultChromeHeightForCard(card),
  minWidth = 160,
  minHeight = 88,
): CardObject {
  if (
    !Number.isFinite(naturalWidth) ||
    !Number.isFinite(naturalHeight) ||
    naturalWidth <= 0 ||
    naturalHeight <= 0
  ) {
    return card
  }
  const fallbackChromeH = defaultChromeHeightForCard(card)
  const safeChromeH = Math.max(0, Number.isFinite(chromeHeight) ? chromeHeight : fallbackChromeH)
  const chromeW = safeChromeH === 0 ? 0 : CARD_CHROME_WIDTH
  const ratio = naturalWidth / naturalHeight
  const minInnerW = Math.max(16, minWidth - chromeW)
  const minInnerH = Math.max(16, minHeight - safeChromeH)
  const maxInner = Math.max(MAX_AUTO_FIT_INNER, card.width - chromeW)

  let innerW = Math.max(minInnerW, card.width - chromeW)
  let innerH = innerW / ratio

  if (innerH < minInnerH) {
    innerH = minInnerH
    innerW = innerH * ratio
  }
  if (innerH > maxInner) {
    innerH = maxInner
    innerW = Math.max(minInnerW, innerH * ratio)
  }
  if (innerW > maxInner) {
    innerW = maxInner
    innerH = Math.max(minInnerH, innerW / ratio)
  }

  const width = clampDim(Math.max(minWidth, Math.round(innerW + chromeW)))
  const height = clampDim(Math.max(minHeight, Math.round(innerH + safeChromeH)))
  if (width === card.width && height === card.height) return card
  return {
    ...card,
    width,
    height,
  }
}

/**
 * Resize an image card while keeping its inner image box locked to `naturalRatio`
 * (subtracting card border & header/caption chrome so the ratio never drifts).
 */
export function resizeCardWithImageRatio(
  card: CardObject,
  handle: HandleKind,
  dx: number,
  dy: number,
  naturalRatio: number,
  chromeHeight = defaultChromeHeightForCard(card),
  minWidth = 160,
  minHeight = 88,
): CardObject {
  if (!Number.isFinite(naturalRatio) || naturalRatio <= 0) {
    return resizeObject(card, handle, dx, dy, true, minWidth, minHeight)
  }

  const fallbackChromeH = defaultChromeHeightForCard(card)
  const safeChromeH = Math.max(0, Number.isFinite(chromeHeight) ? chromeHeight : fallbackChromeH)
  const chromeW = safeChromeH === 0 ? 0 : CARD_CHROME_WIDTH
  const rotDeg = card.rotation ?? 0
  let localDx = dx
  let localDy = dy
  if (rotDeg) {
    const rad = (-rotDeg * Math.PI) / 180
    const cos = Math.cos(rad)
    const sin = Math.sin(rad)
    localDx = dx * cos - dy * sin
    localDy = dx * sin + dy * cos
  }

  const right0 = card.x + card.width
  const bottom0 = card.y + card.height

  let x = card.x
  let y = card.y
  let width = card.width
  let height = card.height

  const movesW = handle === 'nw' || handle === 'w' || handle === 'sw'
  const movesE = handle === 'ne' || handle === 'e' || handle === 'se'
  const movesN = handle === 'nw' || handle === 'n' || handle === 'ne'
  const movesS = handle === 'sw' || handle === 's' || handle === 'se'

  if (movesW) {
    width = clampDim(Math.max(minWidth, card.width - localDx))
  } else if (movesE) {
    width = clampDim(Math.max(minWidth, card.width + localDx))
  }

  if (movesN) {
    height = clampDim(Math.max(minHeight, card.height - localDy))
  } else if (movesS) {
    height = clampDim(Math.max(minHeight, card.height + localDy))
  }

  const minInnerW = Math.max(16, minWidth - chromeW)
  const minInnerH = Math.max(16, minHeight - safeChromeH)
  const effMinInnerW = Math.max(minInnerW, minInnerH * naturalRatio)
  const effMinInnerH = effMinInnerW / naturalRatio
  const origInnerW = Math.max(1, card.width - chromeW)
  const origInnerH = Math.max(1, card.height - safeChromeH)

  const isCorner = (movesW || movesE) && (movesN || movesS)
  if (isCorner) {
    const scaleW = Math.max(1, width - chromeW) / origInnerW
    const scaleH = Math.max(1, height - safeChromeH) / origInnerH
    let innerW: number
    let innerH: number
    if (Math.abs(scaleW - 1) >= Math.abs(scaleH - 1)) {
      innerW = Math.max(effMinInnerW, width - chromeW)
      innerH = innerW / naturalRatio
    } else {
      innerH = Math.max(effMinInnerH, height - safeChromeH)
      innerW = innerH * naturalRatio
    }
    width = clampDim(innerW + chromeW)
    height = clampDim(innerH + safeChromeH)
    if (movesW) x = right0 - width
    if (movesN) y = bottom0 - height
  } else if (movesW || movesE) {
    const cy = card.y + card.height / 2
    const innerW = Math.max(effMinInnerW, width - chromeW)
    const innerH = innerW / naturalRatio
    width = clampDim(innerW + chromeW)
    height = clampDim(innerH + safeChromeH)
    if (movesW) x = right0 - width
    y = cy - height / 2
  } else if (movesN || movesS) {
    const cx = card.x + card.width / 2
    const innerH = Math.max(effMinInnerH, height - safeChromeH)
    const innerW = innerH * naturalRatio
    width = clampDim(innerW + chromeW)
    height = clampDim(innerH + safeChromeH)
    x = cx - width / 2
    if (movesN) y = bottom0 - height
  }

  if (rotDeg) {
    const oldCx = card.x + card.width / 2
    const oldCy = card.y + card.height / 2
    const localShiftX = (x + width / 2) - oldCx
    const localShiftY = (y + height / 2) - oldCy
    const rad = (rotDeg * Math.PI) / 180
    const cos = Math.cos(rad)
    const sin = Math.sin(rad)
    const newCx = oldCx + localShiftX * cos - localShiftY * sin
    const newCy = oldCy + localShiftX * sin + localShiftY * cos
    x = newCx - width / 2
    y = newCy - height / 2
  }

  return {
    ...card,
    x: clampCoord(x),
    y: clampCoord(y),
    width: clampDim(width),
    height: clampDim(height),
  }
}

// ---------------------------------------------------------------------------
// Thaana & BiDi Text Direction Helpers
// ---------------------------------------------------------------------------

const THAANA_RE = /[\u0780-\u07BF]/
const STRONG_RTL_RE = /[\u0590-\u05FF\u0600-\u06FF\u0750-\u077F\u0780-\u07BF\u08A0-\u08FF\uFB50-\uFDFF\uFE70-\uFEFF]/
const STRONG_LTR_RE = /[A-Za-z\u00C0-\u024F\u0370-\u03FF\u0400-\u04FF]/

export function isThaanaText(text: string): boolean {
  return THAANA_RE.test(text)
}

export function resolveTextDir(text: string, dir: TextDir = 'auto'): 'ltr' | 'rtl' {
  if (dir === 'ltr' || dir === 'rtl') return dir
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (STRONG_RTL_RE.test(ch)) return 'rtl'
    if (STRONG_LTR_RE.test(ch)) return 'ltr'
  }
  return 'ltr'
}
