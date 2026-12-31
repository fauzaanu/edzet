import type { CameraKeyframe, CanvasSpec, Rect } from './types'

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value))

// Match EvalCameraState in edl.go. Easing begins at the destination timestamp.
// A switch between a crop and a pair of cards has no compatible rect to blend.
export function evaluateCamera(frames: CameraKeyframe[], time: number): CameraKeyframe {
  if (!frames?.length) return { srcTimeMs: time, zoom: 1, cx: .5, cy: .5, easeMs: 0 }
  let i = 0, end = frames.length
  while (i + 1 < end) {
    const mid = Math.floor((i + end) / 2)
    if (frames[mid].srcTimeMs <= time) i = mid
    else end = mid
  }
  const current = frames[i], previous = frames[i - 1] ?? current
  const u = current.easeMs > 0 ? clamp((time - current.srcTimeMs) / current.easeMs, 0, 1) : 1
  const ease = u < .5 ? 4 * u ** 3 : 1 - 4 * (1 - u) ** 3
  const mix = (a: number, b: number) => a + ease * (b - a)
  function rect(from?: Rect, to?: Rect): Rect | undefined {
    if (to?.length !== 4) return
    const [x, y, w, h] = from?.length === 4 ? to.map((n, k) => mix(from[k], n)) : to
    const left = clamp(x, 0, .95), top = clamp(y, 0, .95)
    return [left, top, clamp(w, .05, 1 - left), clamp(h, .05, 1 - top)]
  }
  const split = previous.splitTopRect && previous.splitBottomRect
  return {
    srcTimeMs: time, easeMs: 0, pane: current.pane,
    zoom: mix(clamp(previous.zoom, 1, 4), clamp(current.zoom, 1, 4)),
    cx: mix(clamp(previous.cx, 0, 1), clamp(current.cx, 0, 1)),
    cy: mix(clamp(previous.cy, 0, 1), clamp(current.cy, 0, 1)),
    cropRect: rect(previous.cropRect, current.cropRect),
    splitTopRect: rect(split && previous.splitTopRect, current.splitTopRect),
    splitBottomRect: rect(split && previous.splitBottomRect, current.splitBottomRect),
  }
}

export interface Card {
  x: number
  y: number
  width: number
  height: number
  source: Rect
}

// Core Image uses bottom-left origins. Round in output pixels before converting
// back to DOM coordinates, including the bottom anchor on the lower card.
export function cameraCards(canvas: CanvasSpec, frame: CameraKeyframe, srcW: number, srcH: number, outW: number, outH: number): Card[] {
  const vertical = canvas.aspectRatio === '9:16' && canvas.verticalFraming !== 'fit'
  const padX = outW * canvas.paddingPct, padY = outH * canvas.paddingPct
  const w = outW - 2 * padX, h = outH - 2 * padY
  if (vertical && frame.splitTopRect && frame.splitBottomRect) {
    const gap = Math.max(12, Math.round(outH * .018))
    const ratio = canvas.splitRatio && canvas.splitRatio >= .3 && canvas.splitRatio <= .75 ? canvas.splitRatio : .58
    const top = Math.round((h - gap) * ratio), bottom = Math.max(16, h - gap - top)
    function fill([x, y, rw, rh]: Rect, slot: number, lower: boolean): Card {
      const width = Math.round(w), height = Math.round(slot)
      const scale = Math.max(width / (rw * srcW), height / (rh * srcH))
      const sw = width / scale / srcW, sh = height / scale / srcH
      return {
        x: Math.round(padX), y: outH - Math.round(lower ? padY : padY + bottom + gap) - height,
        width, height, source: [x + (rw - sw) / 2, y + (rh - sh) * (lower ? 1 : .5), sw, sh],
      }
    }
    return [fill(frame.splitTopRect, top, false), fill(frame.splitBottomRect, bottom, true)]
  }
  let source: Rect = [0, 0, 1, 1]
  if (vertical && frame.cropRect) source = frame.cropRect
  else if (vertical && (canvas.verticalFraming ?? 'auto-follow') === 'auto-follow') {
    const sw = Math.min(1, srcH * w / h / srcW) / frame.zoom
    const sh = Math.min(1, srcW * h / w / srcH) / frame.zoom
    source = [clamp(frame.cx - sw / 2, 0, 1 - sw), clamp(frame.cy - sh / 2, 0, 1 - sh), sw, sh]
  }
  const fit = Math.min(w / (srcW * source[2]), h / (srcH * source[3]))
  const width = Math.round(srcW * source[2] * fit), height = Math.round(srcH * source[3] * fit)
  return [{ x: Math.round((outW - width) / 2), y: outH - Math.round((outH - height) / 2) - height, width, height, source }]
}
