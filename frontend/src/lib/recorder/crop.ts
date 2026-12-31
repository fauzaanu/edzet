import type { Rect } from './types'

export const handles = ['nw','n','ne','e','se','s','sw','w'] as const
export type Handle = typeof handles[number] | 'move'
const limit = (v: number, min: number, max: number) => Math.max(min, Math.min(v, max))
const minimum = .12

// Ratio is expressed in normalized source coordinates, not display pixels.
export function fitCrop([x,y,w,h]: Rect, ratio = 0): Rect {
  if (ratio > 0) {
    w = limit(Math.min(w, h * ratio), Math.max(minimum, minimum * ratio), Math.min(1, ratio))
    h = w / ratio
  }
  w = limit(w, minimum, 1)
  h = limit(h, minimum, 1)
  return [limit(x, 0, 1-w), limit(y, 0, 1-h), w, h]
}

export function resizeCrop(rect: Rect, handle: Handle, dx: number, dy: number, ratio = 0): Rect {
  const [x,y,w,h] = rect
  if (handle === 'move') return fitCrop([x + dx, y + dy, w, h])
  const sx = handle.includes('w') ? -1 : handle.includes('e') ? 1 : 0
  const sy = handle.includes('n') ? -1 : handle.includes('s') ? 1 : 0
  const anchorX = x + (1 - sx) * w / 2, anchorY = y + (1 - sy) * h / 2
  const room = (a: number, sign: number) => sign < 0 ? a : sign > 0 ? 1-a : 2 * Math.min(a, 1-a)
  const maxW = room(anchorX, sx), maxH = room(anchorY, sy)
  let width = limit(w + sx * dx, minimum, maxW)
  let height = limit(h + sy * dy, minimum, maxH)
  if (ratio) {
    const target = !sx || (sy && Math.abs(dy * ratio) > Math.abs(dx)) ? height * ratio : width
    width = limit(target, Math.max(minimum, minimum * ratio), Math.min(maxW, maxH * ratio))
    height = width / ratio
  }
  return fitCrop([anchorX - width * (1 - sx) / 2, anchorY - height * (1 - sy) / 2, width, height])
}
