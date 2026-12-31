import type { AspectRatio, CameraKeyframe, CanvasSpec, Rect } from './types'

const clamp = (value: number, min: number, max: number) => Math.max(min, Math.min(max, value))

export function previewDimensions(aspect: AspectRatio, sourceWidth: number, sourceHeight: number) {
  if (aspect === 'source') {
    return sourceWidth > 0 && sourceHeight > 0
      ? { width: sourceWidth, height: sourceHeight }
      : { width: 1728, height: 1080 }
  }
  const width = { '16:9': 1920, '9:16': 1080, '1:1': 1080, '4:3': 1440 }[aspect]
  return { width, height: aspect === '9:16' ? 1920 : 1080 }
}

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
  // Metal eases into and out of a manual crop against the full source when
  // the adjacent keyframe has no crop (including landscape and Fit).
  const full: Rect = [0,0,1,1]
  const entering = current.pane === 'custom'
  const leaving = previous.pane === 'custom' && !current.cropRect && !current.splitTopRect && u < 1
  return {
    srcTimeMs: time, easeMs: 0, pane: leaving ? 'custom' : current.pane,
    zoom: mix(clamp(previous.zoom, 1, 4), clamp(current.zoom, 1, 4)),
    cx: mix(clamp(previous.cx, 0, 1), clamp(current.cx, 0, 1)),
    cy: mix(clamp(previous.cy, 0, 1), clamp(current.cy, 0, 1)),
    focusKind:current.focusKind,
    focusRect:rect(previous.focusRect, current.focusRect),
    cropRect: rect(previous.cropRect ?? (entering ? full : undefined), leaving ? full : current.cropRect),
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
export function cameraCards(canvas: CanvasSpec, frame: CameraKeyframe, srcW: number, srcH: number, outW: number, outH: number, customCropRect?: Rect): Card[] {
  const vertical = canvas.aspectRatio === '9:16' && canvas.verticalFraming !== 'fit'
  const padX = outW * canvas.paddingPct, padY = outH * canvas.paddingPct
  const w = Math.max(16, outW - 2 * padX), h = Math.max(16, outH - 2 * padY)
  if (!customCropRect && vertical && frame.splitTopRect && frame.splitBottomRect) {
    const gap = Math.max(12, Math.round(outH * .018))
    const ratio = canvas.splitRatio && canvas.splitRatio >= .3 && canvas.splitRatio <= .75 ? canvas.splitRatio : .58
    const top = Math.round((h - gap) * ratio), bottom = Math.max(16, h - gap - top)
    // Contain-fit the top card centered in topSlot (matches edzet_composite_rounded_card aspectFill=NO, anchorBottom=NO).
    const topSrc = frame.splitTopRect
    const topCropW = topSrc[2] * srcW, topCropH = topSrc[3] * srcH
    const topFit = Math.min(w / topCropW, top / topCropH)
    const topW = Math.round(topCropW * topFit), topH = Math.round(topCropH * topFit)
    const topCard: Card = {
      x: Math.round(padX + (w - topW) / 2),
      y: outH - Math.round(padY + bottom + gap + (top - topH) / 2) - topH,
      width: topW,
      height: topH,
      source: topSrc,
    }
    // Aspect-fill and bottom-anchor the bottom card (matches aspectFill=YES, anchorBottom=YES).
    const [bx, by, brw, brh] = frame.splitBottomRect
    const botW = Math.round(w), botH = Math.round(bottom)
    const botScale = Math.max(botW / (brw * srcW), botH / (brh * srcH))
    const bsw = botW / botScale / srcW, bsh = botH / botScale / srcH
    const bottomCard: Card = {
      x: Math.round(padX),
      y: outH - Math.round(padY) - botH,
      width: botW,
      height: botH,
      source: [bx + (brw - bsw) / 2, by + (brh - bsh), bsw, bsh],
    }
    return [topCard, bottomCard]
  }
  let source: Rect = [0, 0, 1, 1]
  if (customCropRect) source = customCropRect
  else if ((vertical || frame.pane === 'custom') && frame.cropRect) source = frame.cropRect
  else if (vertical && (canvas.verticalFraming ?? 'auto-follow') === 'auto-follow') {
    const sw = Math.min(1, srcH * w / h / srcW) / frame.zoom
    const sh = Math.min(1, srcW * h / w / srcH) / frame.zoom
    source = [clamp(frame.cx - sw / 2, 0, 1 - sw), clamp(frame.cy - sh / 2, 0, 1 - sh), sw, sh]
  }
  const fit = Math.min(w / (srcW * source[2]), h / (srcH * source[3]))
  const width = Math.round(srcW * source[2] * fit), height = Math.round(srcH * source[3] * fit)
  return [{ x: Math.round((outW - width) / 2), y: outH - Math.round((outH - height) / 2) - height, width, height, source }]
}
