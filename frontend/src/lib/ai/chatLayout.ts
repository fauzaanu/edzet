// Chat sidebar sizing: when chat sits beside the workspace, when it overlays
// it, and how wide it may be so the writing canvas keeps a comfortable width.

export const CHAT_MIN_WIDTH = 300
export const CHAT_OVERLAY_BREAKPOINT = 900
export const CANVAS_COMFORT_MIN = 460
export const CHAT_OVERLAY_MAX = 520
export const BROWSER_COMFORT_MIN = 680

/** Chat overlays the workspace in narrow windows, or when open docks leave the canvas too little room beside it. */
export function shouldOverlayChat(viewportWidth: number, openDockWidth: number): boolean {
  if (viewportWidth <= CHAT_OVERLAY_BREAKPOINT) return true
  return openDockWidth > 0 && viewportWidth - openDockWidth - CHAT_MIN_WIDTH < CANVAS_COMFORT_MIN
}

/** The widest chat may be: capped in overlay mode, otherwise whatever the docks and a comfortable canvas leave. */
export function maxChatWidth(viewportWidth: number, openDockWidth: number, overlay: boolean, canvasWidth = CANVAS_COMFORT_MIN): number {
  if (overlay) return Math.min(viewportWidth, Math.max(CHAT_MIN_WIDTH, Math.min(CHAT_OVERLAY_MAX, viewportWidth - 24)))
  return Math.max(CHAT_MIN_WIDTH, viewportWidth - openDockWidth - canvasWidth)
}

/** Fits a requested (dragged or persisted) chat width into the allowed range. */
export function clampChatWidth(requestedWidth: number, viewportWidth: number, openDockWidth: number, overlay: boolean, canvasWidth = CANVAS_COMFORT_MIN): number {
  const min = Math.min(CHAT_MIN_WIDTH, viewportWidth)
  return Math.max(min, Math.min(requestedWidth, maxChatWidth(viewportWidth, openDockWidth, overlay, canvasWidth)))
}
