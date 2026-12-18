import type { DeleteAnchor } from '../components/deleteAnchor'
import type { Component } from 'svelte'

export type MenuAction = {
  label: string
  icon?: Component<{ size?: number; strokeWidth?: number }>
  shortcut?: string
  danger?: boolean
  disabled?: boolean
  run: (anchor?: DeleteAnchor) => void | Promise<unknown>
}
export type MenuEntry = MenuAction | 'divider'

type Viewport = { x: number; width: number }
type Span = { left: number; right: number }
type OpenMenu = {
  x: number
  y: number
  entries: MenuEntry[]
  trigger: HTMLElement | null
  opener: Element | null
  returnFocus: HTMLElement | null
  onclose?: () => void
  viewport?: () => Viewport | null
}

let current = $state.raw<OpenMenu | null>(null)
let surfaces = $state.raw<Span[]>([])

/** Keep Files menus on their side of the native view whenever they fit. */
export function sidebarMenuLeft(x: number, width: number, viewport: Viewport, edge: number, windowWidth: number) {
  const end = viewport.x + viewport.width
  if (x < viewport.x) return Math.max(edge, Math.min(x - width - 2, viewport.x - width - edge))
  if (x >= end) return Math.min(windowWidth - width - edge, Math.max(end + edge, x + 2))
  return null
}

/** One context menu for the whole app, opened from any right-click target. */
export const contextMenu = {
  get current() { return current },
  get occludesBrowser() {
    if (!current) return false
    const viewport = current.viewport?.()
    if (!viewport || viewport.width <= 0) return true
    // A Files menu is measured in the opening flush, before paint. Never
    // suppress speculatively while waiting for its first measurement.
    return surfaces.some(rect => rect.right > viewport.x && rect.left < viewport.x + viewport.width)
  },
  measure(rects: Span[]) { surfaces = rects },
  open(event: MouseEvent, entries: MenuEntry[], onclose?: () => void, viewport?: () => Viewport | null): boolean {
    event.preventDefault()
    event.stopPropagation()
    const visible = entries.filter((entry, index, list) => entry !== 'divider'
      || (index > 0 && index < list.length - 1 && list[index - 1] !== 'divider'))
    if (!visible.some(entry => entry !== 'divider')) return false
    const previous = current
    if (previous) {
      current = null
      surfaces = []
      previous.onclose?.()
    }
    let { clientX: x, clientY: y } = event
    // Keyboard-invoked menus (Shift+F10, the context key) report no pointer.
    if (!x && !y && typeof Element !== 'undefined' && event.currentTarget instanceof Element) {
      const rect = event.currentTarget.getBoundingClientRect()
      x = rect.left + 12
      y = rect.bottom - 4
    }
    surfaces = []
    const trigger = event.currentTarget
    const triggerEl = typeof HTMLElement !== 'undefined' && trigger instanceof HTMLElement ? trigger : null
    const opener = typeof Element !== 'undefined'
      ? (event.target instanceof Element ? event.target : (trigger instanceof Element ? trigger : null))
      : null
    const returnFocus = typeof HTMLElement !== 'undefined' && document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null
    current = { viewport, x, y, entries: visible, trigger: triggerEl, opener, returnFocus, onclose }
    return true
  },
  close(restoreFocus = true) {
    const menu = current
    current = null
    surfaces = []
    if (restoreFocus && menu?.returnFocus?.isConnected) menu.returnFocus.focus({ preventScroll: true })
    menu?.onclose?.()
  },
}
