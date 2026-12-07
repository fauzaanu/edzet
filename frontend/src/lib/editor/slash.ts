export type CaretAnchor = { x: number; top: number; bottom: number }

export function showInTopLayer(node: HTMLElement) {
  node.showPopover()
}
