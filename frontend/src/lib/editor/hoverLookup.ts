// Dictionary hover lookup requires holding Option (macOS) or Alt (Windows/Linux)
// so plain pointer movement never pops up unsolicited definitions.

export interface ModifierState {
  altKey: boolean
  metaKey: boolean
  ctrlKey: boolean
  shiftKey: boolean
}

export interface HoverKeyEvent extends ModifierState {
  key: string
  code?: string
  isComposing?: boolean
  keyCode?: number
  repeat?: boolean
}

export interface HoverLookupEligibility {
  containsThaana: boolean
  hoverLookupEnabled: boolean
  hotkeyActive: boolean
  hasDhivehiDecoration: boolean
  hasReviewHit: boolean
}

export const isMacPlatform =
  typeof navigator !== 'undefined' && /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent || '')

export function hoverLookupHotkeyLabel(mac = isMacPlatform): string {
  return mac ? '⌥ Option' : 'Alt'
}

/** True when the dictionary hover modifier (Option/Alt alone) is held on a pointer event. */
export function hasHoverLookupModifier(event: ModifierState): boolean {
  return event.altKey && !event.metaKey && !event.ctrlKey && !event.shiftKey
}

/** True when the key itself is the Option/Alt modifier key. */
export function isAltKeyEvent(event: Pick<HoverKeyEvent, 'key' | 'code'>): boolean {
  return event.key === 'Alt' || event.code === 'AltLeft' || event.code === 'AltRight'
}

/** True when a non-repeating Option/Alt keydown should trigger hover dictionary lookup. */
export function isHoverLookupHotkey(event: HoverKeyEvent): boolean {
  if (event.isComposing || event.keyCode === 229 || event.repeat) return false
  if (event.metaKey || event.ctrlKey || event.shiftKey) return false
  return isAltKeyEvent(event)
}

/** True when a keydown should dismiss an open hover card (Option/Alt alone must keep it alive). */
export function shouldDismissHoverOnKeydown(event: HoverKeyEvent): boolean {
  if (isAltKeyEvent(event) && !event.metaKey && !event.ctrlKey && !event.shiftKey) return false
  return true
}

/**
 * Decides whether a pointer hover at a rendered block should look up a dictionary
 * entry and/or open a Dhivehi hover card.
 *
 * Plain hover (hotkeyActive === false) NEVER triggers dictionary definitions;
 * it only surfaces explicit orthography/punctuation diagnostics or active AI Review hits.
 */
export function resolveDhivehiHoverMode(input: HoverLookupEligibility): {
  includeDictionary: boolean
  shouldInspectDhivehi: boolean
} {
  const includeDictionary = input.containsThaana && input.hoverLookupEnabled && input.hotkeyActive
  return {
    includeDictionary,
    shouldInspectDhivehi: includeDictionary || input.hasDhivehiDecoration || input.hasReviewHit,
  }
}
