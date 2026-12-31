export interface Point { x: number; y: number }
export interface Size { width: number; height: number }
const key = 'edzet.floatables.pos.v1'

export function readPosition(storage: Pick<Storage, 'getItem'>): Point | undefined {
  try {
    const value = JSON.parse(storage.getItem(key) ?? 'null')
    if (Number.isFinite(value?.x) && Number.isFinite(value?.y)) return { x:value.x, y:value.y }
  } catch { /* Storage can be restricted. */ }
}

export function savePosition(storage: Pick<Storage, 'setItem' | 'removeItem'>, point?: Point) {
  try {
    if (point) storage.setItem(key, JSON.stringify(point))
    else storage.removeItem(key)
  } catch { /* Keep dragging available in memory. */ }
}

export function placeDock(view: Size & { top?: number }, dock: Size, obstacles: DOMRect[], desired?: Point, snap = false): Point {
  const minY = view.top ?? 0
  const maxX = Math.max(0, view.width - dock.width), maxY = Math.max(minY, view.height - dock.height)
  const gap = Math.min(12, maxX / 2, (maxY - minY) / 2)
  const anchors = [maxY - gap, minY + gap].flatMap(y => [maxX / 2, maxX - gap, gap].map(x => ({ x, y })))
  const point = desired ? { x:Math.min(maxX, Math.max(0, desired.x)), y:Math.min(maxY, Math.max(minY, desired.y)) } : anchors[0]
  const distance = (p: Point) => Math.hypot(p.x - point.x, p.y - point.y)
  const clear = (p: Point) => !obstacles.some(r =>
    p.x < r.right && p.x + dock.width > r.left && p.y < r.bottom && p.y + dock.height > r.top)
  if (snap) {
    const near = anchors.find(p => clear(p) && distance(p) < 36)
    if (near) return near
  }
  if (clear(point)) return point
  // Include flush positions when only a narrow header is available above a native view.
  const candidates = [...anchors, { x:maxX / 2, y:minY }, ...obstacles.flatMap(r => [
    { x:r.left - dock.width, y:point.y }, { x:r.right, y:point.y },
    { x:point.x, y:r.top - dock.height }, { x:point.x, y:r.bottom },
  ])]
  const safe = candidates.filter(p => p.x >= 0 && p.y >= minY && p.x <= maxX && p.y <= maxY && clear(p))
  if (desired) safe.sort((a,b) => distance(a) - distance(b))
  return safe[0] ?? { x:maxX / 2, y:minY }
}
