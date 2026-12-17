// The editor's commands and undo history use Markdown UTF-16 offsets.
// The browser edits only the text nodes produced by the document renderer.
import { alignSourceToText, diffEdit } from './decorations'
import type { TextSelection } from './selection'

type Direction = TextSelection['direction']

export function visibleOffsets(source: string, text: string) {
  // Avoid matching a subsequent word in the preceding span's attributes.
  const masked = source.replace(/\]\{[^}\n]*\}/g, match =>
    text.includes(match) ? match : '\0'.repeat(match.length))
  const { shown, map } = alignSourceToText(masked, text)
  const offsets = new Map<number, number>()
  for (let i = 0; i < shown.length; i++) if (shown[i]) offsets.set(map[i], i)
  return offsets
}

export class RenderedCanvas {
  value = ''
  private text = ''
  private offsets = new Map<number, number>()
  private nodes: Text[] = []
  private saved = { start: 0, end: 0, direction: 'none' as Direction }

  constructor(readonly node: HTMLDivElement, private render: (source: string) => string) {}

  paint(source: string) {
    this.value = source
    this.node.innerHTML = this.render(source).trim()
    // Ignore pretty-print whitespace between block tags. Keep spaces within prose.
    const walker = document.createTreeWalker(this.node, NodeFilter.SHOW_TEXT)
    this.nodes = []
    while (walker.nextNode()) this.nodes.push(walker.currentNode as Text)
    this.nodes = this.nodes.filter(node => {
      if (!/^\s*\n\s*$/.test(node.data) || node.parentElement?.closest('pre, code')) return true
      node.remove()
      return false
    })
    // Markdown trims unfinished lines, but their whitespace is editable.
    const trailing = /\s+$/.exec(source)?.[0]
    if (trailing && !this.node.textContent?.endsWith(trailing)) {
      const last = this.nodes.at(-1)
      const parent = last?.parentElement?.closest('p, li, h1, h2, h3, h4, h5, h6') ?? this.node
      const space = document.createTextNode(trailing)
      parent.append(space)
      this.nodes.push(space)
    }
    this.text = this.node.textContent ?? ''
    this.offsets = visibleOffsets(source, this.text)
  }

  private point(at: number, end: boolean) {
    let index = 0
    for (const [pos, offset] of this.offsets) {
      if (offset >= at) break
      index = pos + 1
    }
    if (this.offsets.get(index - 1) === at - 1 && this.offsets.get(index) !== at) end = true
    for (const node of this.nodes) {
      if (index < node.length || (end && index === node.length)) return { node, offset: index }
      index -= node.length
    }
    const last = this.nodes.at(-1)
    return last ? { node: last, offset: last.length } : { node: this.node, offset: 0 }
  }

  atEnd(at: number) {
    for (const offset of this.offsets.values()) if (offset >= at) return false
    return true
  }

  range(start: number, end = start) {
    const a = this.point(start, false)
    const b = start === end ? a : this.point(end, true)
    const range = document.createRange()
    range.setStart(a.node, a.offset)
    range.setEnd(b.node, b.offset)
    return range
  }

  private offset(node: Node, pos: number, end: boolean) {
    const range = document.createRange()
    range.setStart(this.node, 0)
    range.setEnd(node, pos)
    const index = range.toString().length
    const left = this.offsets.get(index - 1)
    const right = this.offsets.get(index)
    if (left != null && (end || right == null || (node instanceof Text && pos === node.length))) return left + 1
    return right ?? this.value.length
  }

  private selection() {
    const sel = window.getSelection()
    if (sel?.rangeCount && this.node.contains(sel.getRangeAt(0).commonAncestorContainer)) {
      const range = sel.getRangeAt(0)
      const start = this.offset(range.startContainer, range.startOffset, false)
      const end = range.collapsed ? start : this.offset(range.endContainer, range.endOffset, true)
      this.saved = { start, end, direction: range.collapsed ? 'none' :
        sel.anchorNode === range.startContainer && sel.anchorOffset === range.startOffset ? 'forward' : 'backward' }
    }
    return this.saved
  }

  get selectionStart() { return this.selection().start }
  get selectionEnd() { return this.selection().end }
  get selectionDirection() { return this.selection().direction }
  get isConnected() { return this.node.isConnected }
  focus(options?: FocusOptions) { this.node.focus(options) }
  select() { this.setSelectionRange(0, this.value.length) }

  setSelectionRange(start: number, end: number, direction: Direction = 'none') {
    this.saved = { start, end, direction }
    const range = this.range(start, end)
    const sel = window.getSelection()
    if (direction === 'backward') sel?.setBaseAndExtent(range.endContainer, range.endOffset, range.startContainer, range.startOffset)
    else sel?.setBaseAndExtent(range.startContainer, range.startOffset, range.endContainer, range.endOffset)
  }

  setRangeText(text: string, start: number, end: number) {
    this.paint(this.value.slice(0, start) + text + this.value.slice(end))
    this.setSelectionRange(start + text.length, start + text.length)
  }

  // Native editing handles grapheme deletion, autocorrect and composition.
  // Transfer the changed visible characters only, preserving hidden syntax.
  commitInput() {
    const next = this.node.textContent ?? ''
    const change = diffEdit(this.text, next)
    if (!change) {
      // A browser may replace a text node even when its content is identical.
      if (this.nodes.some(node => !this.node.contains(node))) {
        this.paint(this.value)
        this.setSelectionRange(this.saved.end, this.saved.end)
      }
      return
    }
    const edit = visibleEdit(this.value, this.offsets, change, next, this.saved.start)
    if (edit) this.setRangeText(edit.text, edit.start, edit.end)
    else {
      this.paint(this.value)
      this.setSelectionRange(this.saved.start, this.saved.end)
    }
  }
}

// Preserve syntax between separate text runs. For generated content (such
// as a field value) there may be no editable source character at all.
export function visibleEdit(source: string, offsets: Map<number, number>,
  change: NonNullable<ReturnType<typeof diffEdit>>, next: string, caret: number) {
  const { start, oldEnd, newEnd } = change
  const inserted = next.slice(start, newEnd).replaceAll('\u00a0', ' ')
  const left = offsets.get(start - 1)
  let at = offsets.get(start)
  if (start === oldEnd) {
    if (left != null && (at == null || caret === left + 1)) at = left + 1
    if (!source) at = 0
    if (at == null) return null
    // A space inside the closing delimiter would expose the literal marks.
    if (/^\s/.test(inserted)) at += /^(?:\*{1,3}|_{1,3}|~~|==)(?=\s|$)/.exec(source.slice(at))?.[0].length ?? 0
    return { start: at, end: at, text: inserted }
  }
  if (at == null) return null
  if (start === 0 && oldEnd === offsets.size && !next && !source.includes('![')) return { start: 0, end: source.length, text: '' }
  let end = at
  let tail = ''
  for (let i = start; i < oldEnd; i++) {
    const offset = offsets.get(i)
    if (offset == null) return null
    tail += source.slice(end, offset)
    end = offset + 1
  }
  if (!inserted && !tail) {
    // Remove the delimiters as well when their entire contents are deleted.
    const before = source.slice(0, at)
    const after = source.slice(end)
    const marks = /(\*{1,3}|_{1,3}|~~|==|`+)$/.exec(before)?.[0]
    if (marks && after.startsWith(marks)) { at -= marks.length; end += marks.length }
    const suffix = /^\](?:\{[^}]*\}|\([^)]*\))/.exec(after)?.[0]
    if (before.endsWith('[') && suffix) { at--; end += suffix.length }
  }
  return { start: at, end, text: inserted + tail }
}
