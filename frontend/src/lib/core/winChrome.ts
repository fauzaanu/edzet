import type { DetachedElectronBridge } from './detachedBridge'

const captionHeight = 32
const bridge = (globalThis as { __edzetElectron?: DetachedElectronBridge }).__edzetElectron

export function titleBarHeight(platform?: string, search = '') {
  return platform === 'win32' || new URLSearchParams(search).get('edzetWinChrome') === '1' ? captionHeight : 0
}

// The preload and query are fixed for the lifetime of this renderer. Keep fixed
// overlays in viewport coordinates, including the native caption inset.
export const winTitleBarHeight = titleBarHeight(bridge?.platform, globalThis.location?.search)

export function colorToHex(color: string): string | undefined {
  const value = color.trim().toLowerCase()
  if (/^#[\da-f]{6}$/.test(value)) return value
  // Chromium serializes resolved light-dark() tokens as rgb() or rgba().
  const match = /^rgba?\(([^)]+)\)$/.exec(value)
  if (!match) return
  const channels = match[1].trim().split(/[\s,/]+/).slice(0, 3)
  if (channels.length !== 3 || !channels.every(c => /^\d+(?:\.\d+)?%?$/.test(c))) return
  return '#' + channels.map(c => {
    const n = c.endsWith('%') ? parseFloat(c) * 255 / 100 : Number(c)
    return Math.min(255, Math.round(n)).toString(16).padStart(2, '0')
  }).join('')
}

export function syncWinChrome(
  theme: string,
  style: Pick<CSSStyleDeclaration, 'backgroundColor' | 'color'>,
  host = bridge,
) {
  // The browser preview must never change another platform's native theme.
  if (host?.platform !== 'win32') return
  const source = theme === 'light' || theme === 'dark' ? theme : 'system'
  void host.setThemeSource?.(source).catch(() => {})
  const color = colorToHex(style.backgroundColor)
  const symbolColor = colorToHex(style.color)
  if (color && symbolColor) {
    void host.setWindowTitleBarOverlay?.({ color, symbolColor, height: captionHeight }).catch(() => {})
  }
}
