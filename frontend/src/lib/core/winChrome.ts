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
  // Chromium keeps color(srgb ...) channels in the 0–1 range, unlike rgb().
  const srgb = /^color\(srgb\s+([^)]+)\)$/.exec(value)
  const match = srgb ?? /^rgba?\(([^)]+)\)$/.exec(value)
  if (!match) return
  const channels = match[1].trim().split(/[\s,/]+/).slice(0, 3)
  if (channels.length !== 3 || !channels.every(c => /^[+-]?(?:\d*\.)?\d+(?:e[+-]?\d+)?%?$/.test(c))) return
  return '#' + channels.map(c => {
    const n = c.endsWith('%') ? parseFloat(c) * 255 / 100 : Number(c) * (srgb ? 255 : 1)
    return Math.max(0, Math.min(255, Math.round(n))).toString(16).padStart(2, '0')
  }).join('')
}

export function syncNativeTheme(theme: string, host = bridge) {
  const source = theme === 'light' || theme === 'dark' ? theme : 'system'
  void host?.setThemeSource?.(source).catch(() => {})
}

export function syncWinChrome(style: Pick<CSSStyleDeclaration, 'color'>, host = bridge) {
  if (host?.platform !== 'win32') return
  const symbolColor = colorToHex(style.color)
  if (symbolColor) {
    // Let the renderer paint --chrome and the 1px divider through the caption buttons.
    void host.setWindowTitleBarOverlay?.({ color: '#00000000', symbolColor, height: captionHeight }).catch(() => {})
  }
}

export function watchWinChrome(bar: HTMLElement, host = bridge) {
  const doc = bar.ownerDocument
  const view = doc.defaultView
  if (!view || host?.platform !== 'win32' || !host.setWindowTitleBarOverlay) return

  let lastColor: string | undefined
  let frame: number | undefined
  const sync = () => {
    const style = view.getComputedStyle(bar)
    if (style.color === lastColor) return
    lastColor = style.color
    syncWinChrome(style, host)
  }
  const refresh = () => {
    sync()
    // Recheck once after the scheme and plugin cascade settle, even during boot.
    if (frame !== undefined) return
    frame = view.requestAnimationFrame(() => {
      frame = undefined
      sync()
    })
  }

  const observer = new view.MutationObserver(refresh)
  const attributes = { attributeFilter: ['data-theme', 'style'] }
  observer.observe(doc.documentElement, attributes)
  const app = bar.closest('.app')
  if (app) observer.observe(app, attributes)
  // Theme packs switch existing styles and links on/off via their media attribute.
  observer.observe(doc.head, {
    subtree: true, childList: true, characterData: true,
    attributeFilter: ['data-theme-plugin', 'media', 'href', 'disabled'],
  })
  doc.head.addEventListener('load', refresh, { capture: true })
  const scheme = view.matchMedia('(prefers-color-scheme: dark)')
  scheme.addEventListener('change', refresh)
  refresh()
  return () => {
    observer.disconnect()
    doc.head.removeEventListener('load', refresh, { capture: true })
    scheme.removeEventListener('change', refresh)
    if (frame !== undefined) view.cancelAnimationFrame(frame)
  }
}
