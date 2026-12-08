// Resolves the slide or sheet an AI call names against the open deck or
// workbook. Only the lazily loaded presentation and spreadsheet views use it.
import type { ItemRef } from './presence'

/**
 * The 0-based slide a call touches in the deck as loaded now, or null when it
 * names none (a theme update, a reorder) or the slide is not there yet.
 */
export function slideIndex(item: ItemRef | undefined, slides: readonly { id: string }[]): number | null {
  if (!item || !slides.length) return null
  if (item.slideId) {
    const index = slides.findIndex(slide => slide.id === item.slideId)
    return index >= 0 ? index : null
  }
  if (item.number) return Math.min(item.number, slides.length) - 1
  if (item.added) return slides.length - 1
  return null
}

/** The sheet tab a call touches, or null when it uses the active sheet. */
export function sheetIndex(item: ItemRef | undefined, names: readonly string[]): number | null {
  if (!item || !names.length) return null
  if (item.sheet) {
    const exact = names.indexOf(item.sheet)
    if (exact >= 0) return exact
    const folded = names.findIndex(name => name.toLowerCase() === item.sheet!.toLowerCase())
    if (folded >= 0) return folded
    return null
  }
  if (item.added) return item.position !== undefined ? Math.min(item.position, names.length - 1) : names.length - 1
  return null
}
