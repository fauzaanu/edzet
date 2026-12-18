// The editor's commands and undo history use Markdown UTF-16 offsets.
// The browser edits only the text nodes produced by the document renderer.
import { alignSourceToText, diffEdit } from './decorations'
import type { TextSelection } from './selection'

type Direction = TextSelection['direction']

/** Characters that can open, close, or alter Markdown / rich inline syntax or links. */
const SYNTAX_TRIGGER = /[*_~=`[\]{}()#>\n\r\\!$&<>:|/@\u00a0]/

function hasThaanaChar(s: string): boolean {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i)
    if (c >= 0x0780 && c <= 0x07bf) return true
  }
  return false
}

function hasAsciiAlnum(s: string): boolean {
  for (let i = 0; i < s.length; i++) {
    const c = s.charCodeAt(i)
    if ((c >= 0x30 && c <= 0x39) || (c >= 0x41 && c <= 0x5a) || (c >= 0x61 && c <= 0x7a)) return true
  }
  return false
}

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
  /** Sorted parallel arrays mirroring `this.offsets` for O(log N) binary search in `point()`. */
  private visiblePos = new Int32Array(0)
  private sourceOff = new Int32Array(0)
  private nodes: Text[] = []
  private saved = { start: 0, end: 0, direction: 'none' as Direction }

  constructor(readonly node: HTMLDivElement, private render: (source: string) => string) {}

  private rebuildIndex() {
    const size = this.offsets.size
    const pos = new Int32Array(size)
    const off = new Int32Array(size)
    let i = 0
    for (const [p, o] of this.offsets) {
      pos[i] = p
      off[i] = o
      i++
    }
    this.visiblePos = pos
    this.sourceOff = off
  }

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
    this.rebuildIndex()
  }

  private point(at: number, end: boolean) {
    // Binary search for the first entry with sourceOff[lo] >= at.
    const off = this.sourceOff
    let lo = 0
    let hi = off.length
    while (lo < hi) {
      const mid = (lo + hi) >>> 1
      if (off[mid]! < at) lo = mid + 1
      else hi = mid
    }
    let index = lo > 0 ? this.visiblePos[lo - 1]! + 1 : 0
    if (this.offsets.get(index - 1) === at - 1 && this.offsets.get(index) !== at) end = true
    for (const node of this.nodes) {
      if (index < node.length || (end && index === node.length)) return { node, offset: index }
      index -= node.length
    }
    const last = this.nodes.at(-1)
    return last ? { node: last, offset: last.length } : { node: this.node, offset: 0 }
  }

  atEnd(at: number) {
    const n = this.sourceOff.length
    return n === 0 || this.sourceOff[n - 1]! < at
  }

  range(start: number, end = start) {
    const a = this.point(start, false)
    const b = start === end ? a : this.point(end, true)
    const range = document.createRange()
    range.setStart(a.node, a.offset)
    range.setEnd(b.node, b.offset)
    return range
  }

  private renderedIndex(node: Node, pos: number): number {
    if (node instanceof Text) {
      let sum = 0
      for (let i = 0; i < this.nodes.length; i++) {
        const n = this.nodes[i]!
        if (n === node) return sum + pos
        sum += n.length
      }
    }
    const range = document.createRange()
    range.setStart(this.node, 0)
    range.setEnd(node, pos)
    return range.toString().length
  }

  private offset(node: Node, pos: number, end: boolean) {
    const index = this.renderedIndex(node, pos)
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

  /** Reads start, end, and direction in a single DOM pass. */
  selectionSnapshot() {
    return this.selection()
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

  /**
   * Attempts to apply a plain-text edit in place without rebuilding innerHTML
   * or running TreeWalker/alignSourceToText. Returns true if handled in place.
   */
  private tryPlainTextCommit(
    change: NonNullable<ReturnType<typeof diffEdit>>,
    edit: NonNullable<ReturnType<typeof visibleEdit>>,
    next: string,
  ): boolean {
    if (!this.nodes.length || !next.length || edit.start <= 0) return false
    // Must not alter deleted length vs source length (no hidden delimiters stripped/preserved).
    const deletedVisible = change.oldEnd - change.start
    const deletedSource = edit.end - edit.start
    if (deletedVisible !== deletedSource) return false
    const insertedRaw = next.slice(change.start, change.newEnd)
    if (insertedRaw !== edit.text) return false
    if (SYNTAX_TRIGGER.test(insertedRaw)) return false
    if (deletedSource > 0 && SYNTAX_TRIGGER.test(this.value.slice(edit.start, edit.end))) return false
    // Avoid fast path next to syntax characters or at trailing whitespace edge.
    const prevCh = this.value[edit.start - 1]
    const nextCh = this.value[edit.end]
    if ((prevCh && SYNTAX_TRIGGER.test(prevCh)) || (nextCh && SYNTAX_TRIGGER.test(nextCh))) return false
    if (edit.end === this.value.length && /\s/.test(insertedRaw)) return false
    if (deletedSource > 0 && edit.end === this.value.length && /\s/.test(this.value.slice(edit.start, edit.end))) return false
    // Avoid fast path across a hidden-markup boundary on pure insertion.
    if (deletedVisible === 0) {
      const left = this.offsets.get(change.start - 1)
      const right = this.offsets.get(change.start)
      if (left == null || edit.start !== left + 1) return false
      if (right != null && right !== edit.start) return false
    }
    // Verify all cached text nodes remain intact and hold the full rendered text (no DOM split/replacement).
    let totalLen = 0
    let targetNode: Text | null = null
    for (let i = 0; i < this.nodes.length; i++) {
      const n = this.nodes[i]!
      if (!this.node.contains(n)) return false
      const nodeEnd = totalLen + n.length
      if (!targetNode && change.start >= totalLen && change.newEnd <= nodeEnd) {
        targetNode = n
      }
      totalLen = nodeEnd
    }
    if (totalLen !== next.length || !targetNode) return false
    // Preserve docmodel's <span class="ez-th"> Thaana run boundaries.
    if (insertedRaw.length > 0) {
      const inThaanaSpan = !!targetNode.parentElement?.closest('.ez-th')
      if (inThaanaSpan) {
        if (hasAsciiAlnum(insertedRaw)) return false
      } else {
        if (hasThaanaChar(insertedRaw)) return false
      }
    }

    // Apply in-place: update source, rendered text, offsets, and sorted index.
    const delta = edit.text.length - deletedSource
    this.value = this.value.slice(0, edit.start) + edit.text + this.value.slice(edit.end)
    this.text = next

    const oldVisible = this.visiblePos
    const oldSource = this.sourceOff
    const oldLen = oldVisible.length
    // Locate [change.start, change.oldEnd) in sorted oldVisible.
    let splitA = 0
    let hi = oldLen
    while (splitA < hi) {
      const mid = (splitA + hi) >>> 1
      if (oldVisible[mid]! < change.start) splitA = mid + 1
      else hi = mid
    }
    let splitB = splitA
    while (splitB < oldLen && oldVisible[splitB]! < change.oldEnd) splitB++

    const insLen = edit.text.length
    const newLen = splitA + insLen + (oldLen - splitB)
    const nextPos = new Int32Array(newLen)
    const nextOff = new Int32Array(newLen)
    for (let i = 0; i < splitA; i++) {
      nextPos[i] = oldVisible[i]!
      nextOff[i] = oldSource[i]!
    }
    for (let k = 0; k < insLen; k++) {
      nextPos[splitA + k] = change.start + k
      nextOff[splitA + k] = edit.start + k
    }
    for (let i = splitB; i < oldLen; i++) {
      const j = splitA + insLen + (i - splitB)
      nextPos[j] = oldVisible[i]! + delta
      nextOff[j] = oldSource[i]! + delta
    }
    this.visiblePos = nextPos
    this.sourceOff = nextOff
    const rebuilt = new Map<number, number>()
    for (let i = 0; i < newLen; i++) rebuilt.set(nextPos[i]!, nextOff[i]!)
    this.offsets = rebuilt
    this.selection()
    return true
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
    if (edit) {
      if (!this.tryPlainTextCommit(change, edit, next)) {
        this.setRangeText(edit.text, edit.start, edit.end)
      }
    } else {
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
