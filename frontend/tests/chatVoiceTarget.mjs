/** Minimal Chat textarea for voice controller tests, including selection after a streaming final. */
export function chatVoiceTarget(overrides = {}) {
  const element = {
    isConnected: true,
    disabled: false,
    readOnly: false,
    value: '',
    selectionStart: 0,
    selectionEnd: 0,
    matches: selector => selector === '#bottom-chat textarea[data-chat-prompt]',
    setRangeText(text, start, end, mode) {
      if (mode !== 'end') throw new Error('Expected caret after transcript')
      this.value = this.value.slice(0, start) + text + this.value.slice(end)
      this.selectionStart = this.selectionEnd = start + text.length
    },
    dispatchEvent() { return true },
    ...overrides,
  }
  return { kind: 'chat', element, canInsert: () => true }
}
