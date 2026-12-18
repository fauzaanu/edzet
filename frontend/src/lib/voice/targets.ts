/** Only the Chat composer can supply a dictation destination. */
export interface ChatVoiceTarget {
  kind: 'chat'
  element: HTMLTextAreaElement
  canInsert: () => boolean
}

export interface VoiceInsertResult {
  inserted: boolean
  reason?: string
}

const openingChars = new Set(['(', '[', '{', '"', "'", '“', '‘', '/', '-', '—', '«', '‹'])
const closingChars = new Set(['.', ',', ';', ':', '!', '?', ')', ']', '}', '”', '’', '،', '؛', '؟', '»', '›', '…'])

/**
 * Adds natural leading/trailing spaces when inserting a spoken transcript
 * between existing characters. Respects both Latin and Dhivehi/Thaana punctuation.
 */
export function smartSpaceText(beforeChar: string, rawText: string, afterChar: string): string {
  const text = rawText.trim()
  if (!text) return ''
  const first = text[0] ?? ''
  const last = text[text.length - 1] ?? ''
  const needsLeading =
    !!beforeChar &&
    !/\s/.test(beforeChar) &&
    !openingChars.has(beforeChar) &&
    !closingChars.has(first)
  const needsTrailing =
    !!afterChar &&
    !/\s/.test(afterChar) &&
    !closingChars.has(afterChar) &&
    !openingChars.has(last)
  return (needsLeading ? ' ' : '') + text + (needsTrailing ? ' ' : '')
}

// A textarea retains its selection across focus changes. Read it at commit
// time so typing during transcription and consecutive streaming finals compose.
export function insertIntoVoiceTarget(
  target: ChatVoiceTarget,
  rawText: string,
  options: { isComposing?: boolean } = {},
): VoiceInsertResult {
  if (options.isComposing) return { inserted: false, reason: 'Finish typing before inserting the transcript.' }
  const el = target.element
  if (target.kind !== 'chat' || !el?.isConnected || !el.matches('#bottom-chat textarea[data-chat-prompt]')) {
    return { inserted: false, reason: 'The original chat was closed.' }
  }
  if (el.disabled || el.readOnly || !target.canInsert()) {
    return { inserted: false, reason: 'The original chat is busy or has changed.' }
  }

  const { value, selectionStart: start, selectionEnd: end } = el
  const spaced = smartSpaceText(value[start - 1] ?? '', rawText, value[end] ?? '')
  if (spaced) {
    el.setRangeText(spaced, start, end, 'end')
    el.dispatchEvent(new Event('input', { bubbles: true }))
  }
  return { inserted: true }
}
