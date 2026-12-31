import type { LayoutRects, Pane, Rect } from './types'

// A dock can contain multiple stacked panels. Measure each visible leaf, not
// the enclosing sidebar (which can remain mounted behind another panel).
const panes = {
  hud: '[data-recorder-hud]',
  projects: '.document-tree, [data-dock="files"], [data-right-pane="files"], [data-edge-panel="files"]',
  workspace: '[data-recorder-zone="workspace"]',
  extension: '.extension-popup-pane',
  chat: '[data-chat-pane]',
  composer: '[data-chat-pane] .composer',
  usage: '[data-usage-panel]',
}

export function paneFor(el: Element | null, zone: string | undefined): Pane {
  if (el?.closest(panes.extension)) return 'extension'
  if (el?.closest(panes.projects)) return 'projects'
  if (el?.closest(panes.chat)) return 'chat'
  if (el?.closest(panes.workspace)) return 'workspace'
  return zone === 'sidebar' ? 'projects' : zone === 'chat' ? 'chat' : 'workspace'
}

export function normalizedRect(box: Pick<DOMRect, 'left' | 'top' | 'right' | 'bottom'>, width: number, height: number): Rect | undefined {
  const left = Math.max(0, box.left), top = Math.max(0, box.top)
  const w = Math.min(width, box.right) - left, h = Math.min(height, box.bottom) - top
  if (w > 0 && h > 0) return [left / width, top / height, w / width, h / height]
}

export function observeLayout(report: (rects: LayoutRects) => void) {
  let timer: ReturnType<typeof setTimeout> | undefined
  let previous = ''
  const observed = new Set<Element>()
  function schedule() {
    timer ??= setTimeout(measure, 150)
  }
  const resize = new ResizeObserver(schedule)
  function measure() {
    timer = undefined
    const rects: LayoutRects = {}
    const nodes = new Set<Element>()
    for (const [key, selector] of Object.entries(panes)) {
      for (const node of document.querySelectorAll(selector)) {
        let pane = node
        if (key === 'chat') {
          // Both .chat-view and the unstacked wrapper use display:contents.
          pane = node.closest('.chat-pane-wrapper.stacked-pane, .bottom-chat') ?? node
        } else if (key === 'workspace') {
          // Exclude stacked edge panels and a docked browser extension.
          pane = node.querySelector('.canvas-workspace:not([hidden]) .canvas-primary, .tab-slot .browser-stage .browser-viewport, .studio-stage')
            ?? node.querySelector('.canvas-stage') ?? node
        } else if (key === 'projects' || key === 'usage') {
          pane = node.closest('.dock-panel, [data-right-pane], [data-edge-panel]') ?? node
        }
        nodes.add(pane)
        if (node.closest('[hidden]') || pane.closest('[hidden]') || !pane.checkVisibility({ visibilityProperty: true })) continue
        const rect = normalizedRect(pane.getBoundingClientRect(), window.innerWidth, window.innerHeight)
        if (rect) rects[key] = rect
      }
    }
    for (const node of observed) {
      if (!nodes.has(node)) { resize.unobserve(node); observed.delete(node) }
    }
    for (const node of nodes) {
      if (!observed.has(node)) { resize.observe(node); observed.add(node) }
    }
    const signature = JSON.stringify(rects)
    if (signature !== previous) report(rects)
    previous = signature
  }
  const mutation = new MutationObserver(schedule)
  mutation.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['hidden', 'inert'] })
  window.addEventListener('edzet:floatable-move', schedule)
  window.addEventListener('resize', schedule)
  window.addEventListener('scroll', schedule, true)
  measure()
  return () => {
    clearTimeout(timer)
    resize.disconnect()
    mutation.disconnect()
    window.removeEventListener('edzet:floatable-move', schedule)
    window.removeEventListener('resize', schedule)
    window.removeEventListener('scroll', schedule, true)
  }
}
