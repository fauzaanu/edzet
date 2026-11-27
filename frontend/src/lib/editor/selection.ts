export interface TextSelection {
  start: number
  end: number
  text: string
  direction: 'forward' | 'backward' | 'none'
}

export function readSelection(canvas: HTMLTextAreaElement): TextSelection {
  const { selectionStart: start, selectionEnd: end, selectionDirection: direction, value } = canvas
  return { start, end, direction, text: value.slice(start, end) }
}

export function restoreSelection(canvas: HTMLTextAreaElement, selection: TextSelection) {
  canvas.focus()
  canvas.setSelectionRange(selection.start, selection.end, selection.direction)
}
