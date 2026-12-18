export interface TextSelection {
  start: number
  end: number
  text: string
  direction: 'forward' | 'backward' | 'none'
}

type SelectionTarget = Pick<HTMLTextAreaElement, 'selectionStart' | 'selectionEnd' | 'selectionDirection' | 'value'> & {
  selectionSnapshot?: () => { start: number; end: number; direction: 'forward' | 'backward' | 'none' }
}

export function readSelection(canvas: SelectionTarget): TextSelection {
  if (canvas.selectionSnapshot) {
    const { start, end, direction } = canvas.selectionSnapshot()
    return { start, end, direction, text: canvas.value.slice(start, end) }
  }
  const { selectionStart: start, selectionEnd: end, selectionDirection: direction, value } = canvas
  return { start, end, direction, text: value.slice(start, end) }
}
