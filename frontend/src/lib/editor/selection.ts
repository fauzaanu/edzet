export interface TextSelection {
  start: number
  end: number
  text: string
  direction: 'forward' | 'backward' | 'none'
}

export function readSelection(canvas: Pick<HTMLTextAreaElement, 'selectionStart' | 'selectionEnd' | 'selectionDirection' | 'value'>): TextSelection {
  const { selectionStart: start, selectionEnd: end, selectionDirection: direction, value } = canvas
  return { start, end, direction, text: value.slice(start, end) }
}
