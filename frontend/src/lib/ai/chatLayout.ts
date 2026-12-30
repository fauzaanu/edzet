// Chat sidebar sizing: compact windows start folded. Explicitly opened panels
// always stay in flow, even if the workspace needs horizontal scrolling.

export const CHAT_MIN_WIDTH = 300
export const CHAT_COMPACT_BREAKPOINT = 900
export const CANVAS_COMFORT_MIN = 460
export const BROWSER_COMFORT_MIN = 680

/** Start folded in narrow windows, or when open docks leave the canvas too little room beside it. */
export function shouldCompactChat(viewportWidth: number, openDockWidth: number): boolean {
  if (viewportWidth <= CHAT_COMPACT_BREAKPOINT) return true
  return openDockWidth > 0 && viewportWidth - openDockWidth - CHAT_MIN_WIDTH < CANVAS_COMFORT_MIN
}

/** The widest chat may be: whatever the docks and a comfortable canvas leave. */
export function maxChatWidth(viewportWidth: number, openDockWidth: number, canvasWidth = CANVAS_COMFORT_MIN): number {
  return Math.min(viewportWidth, Math.max(CHAT_MIN_WIDTH, viewportWidth - openDockWidth - canvasWidth))
}

/** Fits a requested (dragged or persisted) chat width into the allowed range. */
export function clampChatWidth(requestedWidth: number, viewportWidth: number, openDockWidth: number, canvasWidth = CANVAS_COMFORT_MIN): number {
  const min = Math.min(CHAT_MIN_WIDTH, viewportWidth)
  return Math.max(min, Math.min(requestedWidth, maxChatWidth(viewportWidth, openDockWidth, canvasWidth)))
}
