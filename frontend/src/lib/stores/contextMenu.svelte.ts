import type { Component } from 'svelte'

export type MenuAction = {
  label: string
  icon?: Component<{ size?: number; strokeWidth?: number }>
  shortcut?: string
  danger?: boolean
  disabled?: boolean
  run: () => void | Promise<unknown>
}
export type MenuEntry = MenuAction | 'divider'

type OpenMenu = { x: number; y: number; entries: MenuEntry[]; returnFocus: HTMLElement | null; onclose?: () => void }

let current = $state.raw<OpenMenu | null>(null)

/** One context menu for the whole app, opened from any right-click target. */
export const contextMenu = {
  get current() { return current },
  open(event: MouseEvent, entries: MenuEntry[], onclose?: () => void) {
    event.preventDefault()
    event.stopPropagation()
    const visible = entries.filter((entry, index, list) => entry !== 'divider'
      || (index > 0 && index < list.length - 1 && list[index - 1] !== 'divider'))
    if (!visible.some(entry => entry !== 'divider')) return
    let { clientX: x, clientY: y } = event
    // Keyboard-invoked menus (Shift+F10, the context key) report no pointer.
    if (!x && !y && event.currentTarget instanceof Element) {
      const rect = event.currentTarget.getBoundingClientRect()
      x = rect.left + 12
      y = rect.bottom - 4
    }
    current = { x, y, entries: visible, returnFocus: document.activeElement instanceof HTMLElement ? document.activeElement : null, onclose }
  },
  close(restoreFocus = true) {
    const menu = current
    current = null
    if (restoreFocus && menu?.returnFocus?.isConnected) menu.returnFocus.focus({ preventScroll: true })
    menu?.onclose?.()
  },
}
