/**
 * High-performance uniform-grid spatial hash index for Edzet Canvas.
 * Preserves z-order (back-to-front), uses zero-string numeric cell keys and
 * stamp-array deduplication, and accurately indexes connectors whose path
 * crosses a query rectangle even when both endpoints lie offscreen.
 * Zero Svelte or DOM dependencies.
 */

import type { CanvasObject, Point, Rect } from './types'
import { getObjectBounds, sampleConnectorPath } from './geometry'

const DEFAULT_CELL_SIZE = 256
const MAX_CELLS_PER_OBJECT = 64
const CELL_BIAS = 1048576 // 2^20
const CELL_STRIDE = 2097152 // 2^21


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

function computeEntryBounds(obj: CanvasObject, map: ReadonlyMap<string, CanvasObject>) {
  const bounds = getObjectBounds(obj, map)
  if (obj.type === 'frame') {
    // Include the border hit slop on every side after rotation.
    bounds.x -= 10
    bounds.y -= 10
    bounds.width += 20
    bounds.height += 20
  }
  const connectorPolyline = obj.type === 'connector' ? sampleConnectorPath(obj, map).points : undefined
  return { bounds, connectorPolyline }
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
  private moved = new Set<number>()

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
    this.moved.clear()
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

  /** Immutable drag snapshots retain order. Recompute only replaced objects and
   * incident paths, then probe these alongside the frozen grid until commit. */
  update(objects: readonly CanvasObject[]): void {
    if (objects.length !== this.entries.length) return this.rebuild(objects)
    const changed = new Set<string>()
    for (let i = 0; i < objects.length; i++) {
      const obj = objects[i]
      if (this.entries[i].obj === obj) continue
      if (this.entries[i].obj.id !== obj.id) return this.rebuild(objects)
      changed.add(obj.id)
      this.objectMap.set(obj.id, obj)
    }
    if (!changed.size) return
    for (let i = 0; i < objects.length; i++) {
      const obj = objects[i]
      if (this.entries[i].obj === obj && !(obj.type === 'connector' &&
        (changed.has(obj.from.objectId ?? '') || changed.has(obj.to.objectId ?? '')))) continue
      this.entries[i] = { index: i, obj, ...computeEntryBounds(obj, this.objectMap) }
      this.moved.add(i)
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

    for (const i of this.moved) consider(i)
    for (let i = 0; i < this.largeIndices.length; i++) {
      consider(this.largeIndices[i])
    }

    const queryCellCount = (maxCX - minCX + 1) * (maxCY - minCY + 1)
    if (queryCellCount > this.cells.size * 2) {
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
