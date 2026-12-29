// Keyboard rules for the slide editor and the slide show, kept pure so they
// are tested headlessly.

export type EditorCommand = 'new-slide' | 'duplicate-slide' | 'delete-slide' | 'previous-slide' | 'next-slide' |
  'first-slide' | 'last-slide' | 'undo' | 'redo' | 'present' | 'present-current'

export interface KeyLike {
  key: string; metaKey?: boolean; ctrlKey?: boolean; shiftKey?: boolean; altKey?: boolean; isComposing?: boolean
}

/**
 * Maps a key press in the slide editor to a command. Text fields keep their
 * own keys: only modified shortcuts reach the deck while typing.
 */
export function editorCommand(event: KeyLike, typing: boolean): EditorCommand | null {
  if (event.isComposing) return null
  const mod = !!(event.metaKey || event.ctrlKey)
  const key = event.key.toLowerCase()
  if (mod && !event.altKey) {
    if (key === 'z') return event.shiftKey ? 'redo' : 'undo'
    if (key === 'y' && !event.shiftKey) return 'redo'
    if (key === 'm' && !event.shiftKey) return 'new-slide'
    if (key === 'd' && !event.shiftKey) return 'duplicate-slide'
    if (key === 'enter') return event.shiftKey ? 'present-current' : 'present'
  }
  if (typing || mod || event.altKey) return null
  switch (event.key) {
    case 'ArrowUp': case 'ArrowLeft': case 'PageUp': return 'previous-slide'
    case 'ArrowDown': case 'ArrowRight': case 'PageDown': return 'next-slide'
    case 'Home': return 'first-slide'
    case 'End': return 'last-slide'
    case 'Delete': case 'Backspace': return 'delete-slide'
    case 'F5': return event.shiftKey ? 'present-current' : 'present'
  }
  return null
}

export type ShowAction =
  | { type: 'next' } | { type: 'back' } | { type: 'first' } | { type: 'last' }
  | { type: 'goto'; number: number } | { type: 'blank'; color: 'black' | 'white' } | { type: 'unblank' } | { type: 'exit' }

/**
 * The slide show keyboard: Next/Back with arrows, Space and Page keys,
 * typed numbers then Enter to jump, B and W to blank the screen, Escape to
 * exit. While the screen is blank any key but Escape brings it back.
 */
export class ShowKeys {
  typed = ''

  handle(event: KeyLike, blanked: boolean): ShowAction | null {
    if (event.isComposing || event.metaKey || event.ctrlKey || event.altKey) return null
    const key = event.key
    if (key === 'Escape') {
      this.typed = ''
      return { type: 'exit' }
    }
    if (/^[0-9]$/.test(key)) {
      this.typed = (this.typed + key).slice(-4)
      return null
    }
    if (key === 'Enter' && this.typed) {
      const number = Number(this.typed)
      this.typed = ''
      return number > 0 ? { type: 'goto', number } : null
    }
    this.typed = ''
    if (blanked && !['b', 'B', 'w', 'W', '.', ','].includes(key)) return { type: 'unblank' }
    switch (key) {
      case 'ArrowRight': case 'ArrowDown': case 'PageDown': case ' ': case 'Enter': case 'n': case 'N':
        return event.shiftKey && key === ' ' ? { type: 'back' } : { type: 'next' }
      case 'ArrowLeft': case 'ArrowUp': case 'PageUp': case 'Backspace': case 'p': case 'P':
        return { type: 'back' }
      case 'Home': return { type: 'first' }
      case 'End': return { type: 'last' }
      case 'b': case 'B': case '.': return { type: 'blank', color: 'black' }
      case 'w': case 'W': case ',': return { type: 'blank', color: 'white' }
    }
    return null
  }
}

/** Index of the next visible slide in a direction, or -1 when there is none. */
export function step(hidden: boolean[], from: number, direction: 1 | -1) {
  for (let i = from + direction; i >= 0 && i < hidden.length; i += direction) if (!hidden[i]) return i
  return -1
}
