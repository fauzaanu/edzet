/**
 * High-performance uniform-grid spatial hash index for Edzet Canvas.
 * Preserves z-order (back-to-front), uses zero-string numeric cell keys and
 * stamp-array deduplication, and accurately indexes connectors whose path
 * crosses a query rectangle even when both endpoints lie offscreen.
 * Zero Svelte or DOM dependencies.
 */

import type {
  CanvasObject,
  ConnectorEnd,
  ConnectorObject,
  ConnectorRouting,
  ConnectorSide,
  Point,
  Rect,
} from './types'

const DEFAULT_CELL_SIZE = 256
const MAX_CELLS_PER_OBJECT = 64
const CELL_BIAS = 1048576 // 2^20
const CELL_STRIDE = 2097152 // 2^21
const DEG_TO_RAD = Math.PI / 180

interface SpatialEntry {
  index: number
  obj: CanvasObject
  bounds: Rect
  /** Pre-sampled world polyline for connectors so queryRect/queryPoint are exact and fast. */
  connectorPolyline?: Point[]
}

function cellKey(cx: number, cy: number): number {
  return (cx + CELL_BIAS) * CELL_STRIDE + (cy + CELL_BIAS)
}

function rectsOverlap(a: Rect, b: Rect): boolean {
  return (
    a.x <= b.x + b.width &&
    a.x + a.width >= b.x &&
    a.y <= b.y + b.height &&
    a.y + a.height >= b.y
  )
}

function orient2d(a: Point, b: Point, c: Point): number {
  return (b.x - a.x) * (c.y - a.y) - (b.y - a.y) * (c.x - a.x)
}

function onSegment(a: Point, b: Point, p: Point): boolean {
  return (
    p.x >= Math.min(a.x, b.x) - 1e-9 &&
    p.x <= Math.max(a.x, b.x) + 1e-9 &&
    p.y >= Math.min(a.y, b.y) - 1e-9 &&
    p.y <= Math.max(a.y, b.y) + 1e-9
  )
}

function segsIntersect(a1: Point, a2: Point, b1: Point, b2: Point): boolean {
  const o1 = orient2d(a1, a2, b1)
  const o2 = orient2d(a1, a2, b2)
  const o3 = orient2d(b1, b2, a1)
  const o4 = orient2d(b1, b2, a2)
  if (((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) && ((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0))) {
    return true
  }
  if (Math.abs(o1) <= 1e-9 && onSegment(a1, a2, b1)) return true
  if (Math.abs(o2) <= 1e-9 && onSegment(a1, a2, b2)) return true
  if (Math.abs(o3) <= 1e-9 && onSegment(b1, b2, a1)) return true
  if (Math.abs(o4) <= 1e-9 && onSegment(b1, b2, a2)) return true
  return false
}

function segIntersectsRect(a: Point, b: Point, r: Rect): boolean {
  const rx2 = r.x + r.width
  const ry2 = r.y + r.height
  if (
    (a.x >= r.x && a.x <= rx2 && a.y >= r.y && a.y <= ry2) ||
    (b.x >= r.x && b.x <= rx2 && b.y >= r.y && b.y <= ry2)
  ) {
    return true
  }
  if (
    Math.max(a.x, b.x) < r.x ||
    Math.min(a.x, b.x) > rx2 ||
    Math.max(a.y, b.y) < r.y ||
    Math.min(a.y, b.y) > ry2
  ) {
    return false
  }
  const tl: Point = { x: r.x, y: r.y }
  const tr: Point = { x: rx2, y: r.y }
  const br: Point = { x: rx2, y: ry2 }
  const bl: Point = { x: r.x, y: ry2 }
  return (
    segsIntersect(a, b, tl, tr) ||
    segsIntersect(a, b, tr, br) ||
    segsIntersect(a, b, br, bl) ||
    segsIntersect(a, b, bl, tl)
  )
}

function polylineIntersectsRect(pts: readonly Point[], rect: Rect, pad: number): boolean {
  const expanded: Rect =
    pad > 0
      ? {
          x: rect.x - pad,
          y: rect.y - pad,
          width: rect.width + pad * 2,
          height: rect.height + pad * 2,
        }
      : rect
  if (pts.length === 0) return false
  if (pts.length === 1) {
    const p = pts[0]
    return (
      p.x >= expanded.x &&
      p.x <= expanded.x + expanded.width &&
      p.y >= expanded.y &&
      p.y <= expanded.y + expanded.height
    )
  }
  for (let i = 1; i < pts.length; i++) {
    if (segIntersectsRect(pts[i - 1], pts[i], expanded)) return true
  }
  return false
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

function sideDefaults(side: Exclude<ConnectorSide, 'auto'>): { ax: number; ay: number; dir: Point } {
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

function pickSide(obj: CanvasObject, toward: Point): Exclude<ConnectorSide, 'auto'> {
  const cx = obj.x + obj.width / 2
  const cy = obj.y + obj.height / 2
  const local = rotatePoint(toward, { x: cx, y: cy }, -(obj.rotation ?? 0))
  const dx = local.x - cx
  const dy = local.y - cy
  const hw = Math.max(obj.width / 2, 1)
  const hh = Math.max(obj.height / 2, 1)
  if (Math.abs(dx) / hw >= Math.abs(dy) / hh) return dx >= 0 ? 'right' : 'left'
  return dy >= 0 ? 'bottom' : 'top'
}

function resolveEnd(
  end: ConnectorEnd,
  otherHint: Point,
  objectMap: ReadonlyMap<string, CanvasObject>,
): { point: Point; dir: Point | null } {
  if (end.objectId) {
    const target = objectMap.get(end.objectId)
    if (target) {
      const side: Exclude<ConnectorSide, 'auto'> =
        end.side && end.side !== 'auto' ? end.side : pickSide(target, otherHint)
      const def = sideDefaults(side)
      const ax = end.side && end.side !== 'auto' && end.anchorX !== undefined ? end.anchorX : def.ax
      const ay = end.side && end.side !== 'auto' && end.anchorY !== undefined ? end.anchorY : def.ay
      const center: Point = { x: target.x + target.width / 2, y: target.y + target.height / 2 }
      const rawPt: Point = { x: target.x + ax * target.width, y: target.y + ay * target.height }
      const rot = target.rotation ?? 0
      return {
        point: rotatePoint(rawPt, center, rot),
        dir: rotateVec(def.dir, rot),
      }
    }
  }
  return { point: { x: end.x, y: end.y }, dir: null }
}

function normalize(dx: number, dy: number, fx: number, fy: number): Point {
  const len = Math.hypot(dx, dy)
  return len <= 1e-6 ? { x: fx, y: fy } : { x: dx / len, y: dy / len }
}

function sampleConnectorPolyline(
  connector: ConnectorObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): Point[] {
  const fromTarget = connector.from.objectId ? objectMap.get(connector.from.objectId) : undefined
  const toTarget = connector.to.objectId ? objectMap.get(connector.to.objectId) : undefined
  const fromHint: Point = fromTarget
    ? { x: fromTarget.x + fromTarget.width / 2, y: fromTarget.y + fromTarget.height / 2 }
    : { x: connector.from.x, y: connector.from.y }
  const toHint: Point = toTarget
    ? { x: toTarget.x + toTarget.width / 2, y: toTarget.y + toTarget.height / 2 }
    : { x: connector.to.x, y: connector.to.y }

  const rf = resolveEnd(connector.from, toHint, objectMap)
  const rt = resolveEnd(connector.to, fromHint, objectMap)
  const from = rf.point
  const to = rt.point
  const fromDir = rf.dir ?? normalize(to.x - from.x, to.y - from.y, 1, 0)
  const toDir = rt.dir ?? normalize(from.x - to.x, from.y - to.y, -1, 0)

  const routing: ConnectorRouting = connector.routing ?? 'curved'
  if (routing === 'straight') {
    return [from, to]
  }

  if (routing === 'elbow') {
    const stub = 28
    const fromHoriz = Math.abs(fromDir.x) >= Math.abs(fromDir.y)
    const toHoriz = Math.abs(toDir.x) >= Math.abs(toDir.y)
    const p1: Point = { x: from.x + fromDir.x * stub, y: from.y + fromDir.y * stub }
    const p2: Point = { x: to.x + toDir.x * stub, y: to.y + toDir.y * stub }
    if (fromHoriz && toHoriz) {
      if (fromDir.x * toDir.x < 0 && (to.x - from.x) * fromDir.x >= stub * 1.2) {
        const midX = (from.x + to.x) / 2
        return [from, { x: midX, y: from.y }, { x: midX, y: to.y }, to]
      }
      const midY = (from.y + to.y) / 2
      return [from, p1, { x: p1.x, y: midY }, { x: p2.x, y: midY }, p2, to]
    }
    if (!fromHoriz && !toHoriz) {
      if (fromDir.y * toDir.y < 0 && (to.y - from.y) * fromDir.y >= stub * 1.2) {
        const midY = (from.y + to.y) / 2
        return [from, { x: from.x, y: midY }, { x: to.x, y: midY }, to]
      }
      const midX = (from.x + to.x) / 2
      return [from, p1, { x: midX, y: p1.y }, { x: midX, y: p2.y }, p2, to]
    }
    if (fromHoriz && !toHoriz) {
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

  // Curved cubic bezier sampled into 16 segments
  const dist = Math.hypot(to.x - from.x, to.y - from.y)
  const h = Math.max(32, Math.min(180, dist * 0.42))
  const cp1: Point = { x: from.x + fromDir.x * h, y: from.y + fromDir.y * h }
  const cp2: Point = { x: to.x + toDir.x * h, y: to.y + toDir.y * h }
  const steps = 16
  const pts: Point[] = [from]
  for (let i = 1; i < steps; i++) {
    const t = i / steps
    const u = 1 - t
    const uu = u * u
    const tt = t * t
    pts.push({
      x: uu * u * from.x + 3 * uu * t * cp1.x + 3 * u * tt * cp2.x + tt * t * to.x,
      y: uu * u * from.y + 3 * uu * t * cp1.y + 3 * u * tt * cp2.y + tt * t * to.y,
    })
  }
  pts.push(to)
  return pts
}

function computeEntryBounds(
  obj: CanvasObject,
  objectMap: ReadonlyMap<string, CanvasObject>,
): { bounds: Rect; connectorPolyline?: Point[] } {
  if (obj.type === 'connector') {
    const poly = sampleConnectorPolyline(obj, objectMap)
    const pad = Math.max(10, (obj.style?.strokeWidth ?? 2) * 4)
    let minX = Infinity
    let minY = Infinity
    let maxX = -Infinity
    let maxY = -Infinity
    for (let i = 0; i < poly.length; i++) {
      const p = poly[i]
      if (p.x < minX) minX = p.x
      if (p.x > maxX) maxX = p.x
      if (p.y < minY) minY = p.y
      if (p.y > maxY) maxY = p.y
    }
    return {
      bounds: {
        x: minX - pad,
        y: minY - pad,
        width: Math.max(0, maxX - minX) + pad * 2,
        height: Math.max(0, maxY - minY) + pad * 2,
      },
      connectorPolyline: poly,
    }
  }

  if (obj.type === 'stroke') {
    const pad = (obj.style?.strokeWidth ?? 2.5) / 2
    return {
      bounds: {
        x: obj.x - pad,
        y: obj.y - pad,
        width: obj.width + pad * 2,
        height: obj.height + pad * 2,
      },
    }
  }

  if (obj.type === 'frame') {
    // Include top header tab area in spatial bounds so header clicks & renders are never culled
    return {
      bounds: {
        x: obj.x - 4,
        y: obj.y - 32,
        width: obj.width + 8,
        height: obj.height + 36,
      },
    }
  }

  if (!obj.rotation) {
    return {
      bounds: { x: obj.x, y: obj.y, width: obj.width, height: obj.height },
    }
  }

  const center: Point = { x: obj.x + obj.width / 2, y: obj.y + obj.height / 2 }
  const c0 = rotatePoint({ x: obj.x, y: obj.y }, center, obj.rotation)
  const c1 = rotatePoint({ x: obj.x + obj.width, y: obj.y }, center, obj.rotation)
  const c2 = rotatePoint({ x: obj.x + obj.width, y: obj.y + obj.height }, center, obj.rotation)
  const c3 = rotatePoint({ x: obj.x, y: obj.y + obj.height }, center, obj.rotation)
  const minX = Math.min(c0.x, c1.x, c2.x, c3.x)
  const maxX = Math.max(c0.x, c1.x, c2.x, c3.x)
  const minY = Math.min(c0.y, c1.y, c2.y, c3.y)
  const maxY = Math.max(c0.y, c1.y, c2.y, c3.y)
  return {
    bounds: { x: minX, y: minY, width: maxX - minX, height: maxY - minY },
  }
}

export class SpatialIndex {
  private readonly cellSize: number
  private readonly invCellSize: number
  private cells = new Map<number, number[]>()
  private entries: SpatialEntry[] = []
  private largeIndices: number[] = []
  private objectMap = new Map<string, CanvasObject>()
  private seen = new Uint32Array(0)
  private stamp = 0

  constructor(cellSize = DEFAULT_CELL_SIZE) {
    this.cellSize = Math.max(16, cellSize)
    this.invCellSize = 1 / this.cellSize
  }

  get size(): number {
    return this.entries.length
  }

  getObjectMap(): ReadonlyMap<string, CanvasObject> {
    return this.objectMap
  }

  rebuild(objects: readonly CanvasObject[]): void {
    this.cells.clear()
    this.largeIndices = []
    this.objectMap = new Map()
    const n = objects.length
    this.entries = new Array(n)

    for (let i = 0; i < n; i++) {
      this.objectMap.set(objects[i].id, objects[i])
    }

    if (this.seen.length < n) {
      this.seen = new Uint32Array(Math.max(n, 64))
      this.stamp = 0
    }

    const inv = this.invCellSize
    for (let i = 0; i < n; i++) {
      const obj = objects[i]
      const { bounds, connectorPolyline } = computeEntryBounds(obj, this.objectMap)
      this.entries[i] = { index: i, obj, bounds, connectorPolyline }

      const minCX = Math.floor(bounds.x * inv)
      const maxCX = Math.floor((bounds.x + bounds.width) * inv)
      const minCY = Math.floor(bounds.y * inv)
      const maxCY = Math.floor((bounds.y + bounds.height) * inv)
      const span = (maxCX - minCX + 1) * (maxCY - minCY + 1)

      if (span > MAX_CELLS_PER_OBJECT) {
        this.largeIndices.push(i)
        continue
      }

      for (let cx = minCX; cx <= maxCX; cx++) {
        for (let cy = minCY; cy <= maxCY; cy++) {
          const key = cellKey(cx, cy)
          let bucket = this.cells.get(key)
          if (!bucket) {
            bucket = [i]
            this.cells.set(key, bucket)
          } else {
            bucket.push(i)
          }
        }
      }
    }
  }

  private nextStamp(): number {
    this.stamp += 1
    if (this.stamp === 0xffffffff) {
      this.seen.fill(0)
      this.stamp = 1
    }
    return this.stamp
  }

  /**
   * Return all objects overlapping `rect` in strict z-order (back-to-front).
   * Connectors whose path crosses `rect` are returned even when both endpoints
   * are outside `rect`.
   */
  queryRect(rect: Rect): CanvasObject[] {
    if (this.entries.length === 0) return []
    const stamp = this.nextStamp()
    const seen = this.seen
    const matchedIndices: number[] = []

    const inv = this.invCellSize
    const minCX = Math.floor(rect.x * inv)
    const maxCX = Math.floor((rect.x + rect.width) * inv)
    const minCY = Math.floor(rect.y * inv)
    const maxCY = Math.floor((rect.y + rect.height) * inv)

    const consider = (idx: number) => {
      if (seen[idx] === stamp) return
      seen[idx] = stamp
      const entry = this.entries[idx]
      if (!rectsOverlap(entry.bounds, rect)) return
      if (entry.connectorPolyline) {
        const pad = Math.max(12, (entry.obj.style?.strokeWidth ?? 2) * 3)
        if (!polylineIntersectsRect(entry.connectorPolyline, rect, pad)) return
      }
      matchedIndices.push(idx)
    }

    for (let i = 0; i < this.largeIndices.length; i++) {
      consider(this.largeIndices[i])
    }

    const queryCellCount = (maxCX - minCX + 1) * (maxCY - minCY + 1)
    if (queryCellCount > this.cells.size * 2 && this.cells.size > 0) {
      // Very zoomed-out viewport: scanning entries directly is faster than iterating empty grid cells
      for (let i = 0; i < this.entries.length; i++) {
        consider(i)
      }
    } else {
      for (let cx = minCX; cx <= maxCX; cx++) {
        for (let cy = minCY; cy <= maxCY; cy++) {
          const bucket = this.cells.get(cellKey(cx, cy))
          if (!bucket) continue
          for (let j = 0; j < bucket.length; j++) {
            consider(bucket[j])
          }
        }
      }
    }

    matchedIndices.sort((a, b) => a - b)
    const out: CanvasObject[] = new Array(matchedIndices.length)
    for (let i = 0; i < matchedIndices.length; i++) {
      out[i] = this.entries[matchedIndices[i]].obj
    }
    return out
  }

  /**
   * Return candidate objects within `tolerance` world units of `(x, y)` in
   * strict z-order (back-to-front).
   */
  queryPoint(x: number, y: number, tolerance = 6): CanvasObject[] {
    const tol = Math.max(0, tolerance)
    return this.queryRect({
      x: x - tol,
      y: y - tol,
      width: tol * 2,
      height: tol * 2,
    })
  }
}
