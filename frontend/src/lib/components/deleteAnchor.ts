/** Snapshot before closing a menu or replacing its trigger. Coordinates are viewport pixels. */
export interface DeleteAnchor {
  x: number
  top: number
  bottom: number
  restore: HTMLElement | null
  pointer: { x: number; y: number } | null
}

export function deleteAnchor(event: MouseEvent | KeyboardEvent, trigger: HTMLElement,
  restore: HTMLElement | null = trigger): DeleteAnchor {
  const rect = trigger.getBoundingClientRect()
  const pointer = 'clientX' in event && event.detail > 0 ? { x: event.clientX, y: event.clientY } : null
  return { x: pointer?.x ?? rect.left + rect.width / 2, top: rect.top, bottom: rect.bottom, restore, pointer }
}

export function deletePosition(anchor: DeleteAnchor, width: number, height: number,
  viewportWidth: number, viewportHeight: number, actionX: number) {
  const edge = 12
  const gap = 6
  const clamp = (value: number, max: number) => Math.max(edge, Math.min(value, max - edge))
  // Prefer the footer beside the trigger. Flip below if there is more space there.
  const above = anchor.top - gap - height
  const below = anchor.bottom + gap
  const flip = above < edge && viewportHeight - below > anchor.top - gap
  return {
    left: clamp(anchor.x - actionX, viewportWidth - width),
    top: clamp(flip ? below : above, viewportHeight - height),
  }
}

// A second click may land on a new target, resetting the browser's click count.
export function repeatsInvocation(anchor: DeleteAnchor, event: MouseEvent, elapsed: number) {
  const point = anchor.pointer
  return !!point && event.detail > 0 && elapsed < 550 && Math.hypot(event.clientX - point.x, event.clientY - point.y) <= 8
}
