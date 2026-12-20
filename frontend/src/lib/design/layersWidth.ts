export const widthKey = 'edzet.design.layersWidth.v1'
export const defaultWidth = 256
export const minWidth = 180
export const maxWidth = 440

// Keep the zoom controls and full artboard in view whenever both panes fit.
export const floatBelow = minWidth + 180
export function panelLimit(workspace: number) {
  if (!workspace) return maxWidth
  const stage = workspace < floatBelow ? 64 : Math.min(320, Math.max(180, workspace - defaultWidth))
  return Math.max(minWidth, Math.min(maxWidth, workspace - stage))
}

export function clampWidth(value: number, limit: number) {
  return Math.min(limit, Math.max(minWidth, Math.round(value)))
}

export function loadWidth() {
  try {
    const width = Number(localStorage.getItem(widthKey))
    if (Number.isInteger(width) && width >= minWidth && width <= maxWidth) return width
  } catch {
    /* Storage can be disabled. */
  }
  return defaultWidth
}

export function saveWidth(width: number) {
  try {
    localStorage.setItem(widthKey, String(width))
  } catch {
    /* Session only. */
  }
}

export function keyWidth(key: string, width: number, limit: number) {
  if (key === 'ArrowLeft') return clampWidth(width - 12, limit)
  if (key === 'ArrowRight') return clampWidth(width + 12, limit)
  if (key === 'Home') return minWidth
  if (key === 'End') return limit
  if (key === 'Enter') return defaultWidth
}
