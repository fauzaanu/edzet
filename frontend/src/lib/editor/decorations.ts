// Keeps plugin decorations on the words they were put on while the document
// is edited. A plugin computes its ranges for one version of the body and
// recomputes them later; until then every edit moves the ranges it already
// gave, so an underline or a quick fix never lands a few characters off.
//
// Offsets are UTF-16 code units, as JavaScript strings index, so Thaana and
// other right-to-left text needs nothing special: its marks and letters are
// ordinary units in logical order.
// Pure TypeScript: the editor, the plugin runtime and the Node tests share it.

export interface OffsetRange { start: number; end: number }

/** One edit: the text from `start` to `oldEnd` became the text from `start` to `newEnd`. */
export interface TextEdit { start: number; oldEnd: number; newEnd: number }

const highSurrogate = (code: number) => code >= 0xd800 && code <= 0xdbff
const lowSurrogate = (code: number) => code >= 0xdc00 && code <= 0xdfff

/**
 * The smallest single edit that turns `before` into `after`, or null when
 * they are equal. It never splits a surrogate pair.
 */
export function diffEdit(before: string, after: string): TextEdit | null {
  if (before === after) return null
  const limit = Math.min(before.length, after.length)
  let start = 0
  while (start < limit && before.charCodeAt(start) === after.charCodeAt(start)) start++
  if (start > 0 && highSurrogate(before.charCodeAt(start - 1))) start--
  let oldEnd = before.length
  let newEnd = after.length
  while (oldEnd > start && newEnd > start && before.charCodeAt(oldEnd - 1) === after.charCodeAt(newEnd - 1)) {
    oldEnd--
    newEnd--
  }
  if (oldEnd < before.length && lowSurrogate(before.charCodeAt(oldEnd))) {
    oldEnd++
    newEnd++
  }
  return { start, oldEnd, newEnd }
}

/**
 * Moves a range across one edit. Text typed at either edge of a range stays
 * outside it, text typed inside it grows it, and a range whose words were all
 * replaced or deleted is gone (null). A caret (start equals end) survives
 * unless the text around it was replaced.
 */
export function remapRange<T extends OffsetRange>(range: T, editStart: number, oldEnd: number, newEnd: number): T | null {
  const delta = newEnd - oldEnd
  const { start, end } = range
  // Wholly before the edit, or touching its start.
  if (end <= editStart) return range
  // Wholly after the edit, or touching its end.
  if (start >= oldEnd) return delta ? { ...range, start: start + delta, end: end + delta } : range
  if (start === end) return null
  // The edit is inside the range: the range grows or shrinks with it.
  if (start <= editStart && end >= oldEnd) {
    if (start === editStart && end === oldEnd) return null
    return delta ? { ...range, end: end + delta } : range
  }
  // The range is inside the replaced text.
  if (start >= editStart && end <= oldEnd) return null
  // The edit covers the head of the range: what is left starts after the new text.
  if (start >= editStart) return { ...range, start: newEnd, end: end + delta }
  // The edit covers the tail of the range: what is left ends where the edit starts.
  return { ...range, end: editStart }
}

/** Moves every range across one edit, dropping the ranges it removed. */
export function remapRanges<T extends OffsetRange>(ranges: readonly T[], edit: TextEdit | null): T[] {
  if (!edit) return ranges as T[]
  const next: T[] = []
  let changed = false
  for (const range of ranges) {
    const moved = remapRange(range, edit.start, edit.oldEnd, edit.newEnd)
    if (moved !== range) changed = true
    if (moved) next.push(moved)
  }
  return changed ? next : ranges as T[]
}

/**
 * Decoration ranges by group, for one document body. `edit` and `change`
 * move every range; `set` replaces a group when its plugin has recomputed.
 */
export class DecorationStore<T extends OffsetRange = OffsetRange> {
  private groups = new Map<string, T[]>()

  set(group: string, ranges: readonly T[]) {
    this.groups.set(group, ranges.filter(range => Number.isInteger(range?.start) && Number.isInteger(range?.end) &&
      range.start >= 0 && range.end >= range.start))
  }

  get(group: string): T[] { return this.groups.get(group) ?? [] }

  clear(group?: string) {
    if (group === undefined) this.groups.clear()
    else this.groups.delete(group)
  }

  all(): T[] { return [...this.groups.values()].flat() }

  /** Applies one edit. Returns whether any range moved or went away. */
  edit(edit: TextEdit | null) {
    if (!edit) return false
    let changed = false
    for (const [group, ranges] of this.groups) {
      const next = remapRanges(ranges, edit)
      if (next !== ranges) {
        changed = true
        this.groups.set(group, next)
      }
    }
    return changed
  }

  /** Applies the edit between two versions of the body. */
  change(before: string, after: string) { return this.edit(diffEdit(before, after)) }
}

/**
 * A range kept relative to the Markdown block it starts in, for when the
 * document offsets are no longer trusted: the block is found again by its
 * text and the range restored inside it.
 */
export interface BlockAnchor { blockText: string; offset: number; length: number }

interface BlockLike { start: number; end: number; text: string }

export function anchorRange(range: OffsetRange, blocks: readonly BlockLike[]): BlockAnchor | null {
  const block = blocks.find(item => range.start >= item.start && range.start <= item.end)
  if (!block) return null
  return { blockText: block.text, offset: range.start - block.start, length: Math.min(range.end, block.end) - range.start }
}

/** The range an anchor points at now, or null when its block changed or is gone. */
export function resolveAnchor(anchor: BlockAnchor, blocks: readonly BlockLike[]): OffsetRange | null {
  const block = blocks.find(item => item.text === anchor.blockText)
  if (!block || anchor.offset + anchor.length > block.text.length) return null
  return { start: block.start + anchor.offset, end: block.start + anchor.offset + anchor.length }
}

/**
 * Where each character of a block's Markdown source sits in its rendered
 * text. `map[i]` is the rendered offset of source offset `i` (`map` has one
 * more entry than the source, for the end), and `shown[i]` is whether that
 * source character is itself in the rendered text; Markdown syntax is not.
 */
export interface SourceAlignment { map: Int32Array; shown: Uint8Array; textLength: number }

const whitespace = (code: number) => code === 0x20 || code === 0x0a || code === 0x09 || code === 0x0d
/** Link and image destinations, reference labels and HTML tags: source the renderer never shows as text. */
const neverShown = /\]\([^)\n]*\)|\]\[[^\]\n]*\]|<\/?[a-zA-Z][^>\n]*>/g
/** Inline marks the renderer consumes. */
const inlineMark = /[*_~=`\\]/

/**
 * Aligns Markdown source with the text the renderer produced from it, by
 * walking both in order: a source character that is next in the rendered
 * text is shown, anything else is syntax the renderer consumed.
 */
export function alignSourceToText(source: string, text: string): SourceAlignment {
  const map = new Int32Array(source.length + 1)
  const shown = new Uint8Array(source.length)
  const syntax = new Uint8Array(source.length)
  for (const match of source.matchAll(neverShown)) syntax.fill(1, match.index, match.index + match[0].length)
  let at = 0
  for (let index = 0; index < source.length; index++) {
    map[index] = at
    if (syntax[index]) continue
    const code = source.charCodeAt(index)
    // The renderer puts line breaks between elements (list items, table
    // cells) that the source does not have, so a word may follow some.
    let probe = at
    if (!whitespace(code)) while (probe < text.length && whitespace(text.charCodeAt(probe))) probe++
    if (probe < text.length && code === text.charCodeAt(probe)) {
      shown[index] = 1
      map[index] = probe
      at = probe + 1
    }
  }
  map[source.length] = at
  return { map, shown, textLength: text.length }
}

/**
 * The rendered-text range of a source range, or null when none of it is
 * shown or the alignment did not hold there: the rendered words must be the
 * source words without their inline marks, as they are not in a plugin block
 * or across a list marker. The caller then looks for the words instead.
 */
export function renderedOffsets(alignment: SourceAlignment, source: string, text: string, from: number, to: number): OffsetRange | null {
  const { map, shown } = alignment
  let first = Math.max(0, from)
  let last = Math.min(source.length, to)
  while (first < last && !shown[first]) first++
  while (last > first && !shown[last - 1]) last--
  if (first >= last) return null
  const start = map[first]
  const end = map[last - 1] + 1
  const rendered = text.slice(start, end)
  const words = source.slice(first, last).replace(neverShown, '').split('').filter(char => !inlineMark.test(char)).join('')
  return rendered === words ? { start, end } : null
}

/** The source offset of a rendered-text offset: the first source character shown at or after it. */
export function sourceOffset(alignment: SourceAlignment, textOffset: number): number {
  const { map, shown } = alignment
  for (let index = 0; index < shown.length; index++) {
    if (shown[index] && map[index] >= textOffset) return index
  }
  return shown.length
}

/**
 * The text node and the offset inside it for an offset into the joined text
 * of some nodes, given each node's length. An offset on a boundary belongs to
 * the earlier node when `end` is set, so a range ends before the next node.
 */
export function locateInNodes(lengths: readonly number[], offset: number, end = false): { node: number; offset: number } | null {
  let passed = 0
  for (let node = 0; node < lengths.length; node++) {
    const next = passed + lengths[node]
    if (offset < next || (end && offset === next && lengths[node] > 0)) return { node, offset: offset - passed }
    passed = next
  }
  return null
}

/**
 * The inner source of a fenced code block and where it sits in the block's
 * Markdown, or null when the text is not one fenced block.
 */
export function fenceSource(raw: string): { start: number; end: number; source: string } | null {
  const open = /^( {0,3})(`{3,}|~{3,})[^\n]*(\n|$)/.exec(raw)
  if (!open) return null
  const start = open[0].length
  const marker = open[2]
  const close = new RegExp('(^|\\n) {0,3}' + marker[0] + '{' + marker.length + ',}[ \\t]*\\n*$').exec(raw.slice(start))
  if (!close) return { start, end: raw.replace(/\n+$/, '').length, source: raw.slice(start).replace(/\n+$/, '') }
  const end = start + close.index
  return { start, end, source: raw.slice(start, end) }
}

/** The block's Markdown with the inner source of its fence replaced, or null when it cannot hold the new source. */
export function replaceFenceSource(raw: string, next: string): string | null {
  const found = fenceSource(raw)
  const marker = /^ {0,3}(`{3,}|~{3,})/.exec(raw)?.[1]
  if (!found || !marker) return null
  const text = next.replace(/\r\n?/g, '\n').replace(/\n+$/, '')
  // A line that would close the fence early cannot be part of the source.
  if (new RegExp('(^|\\n) {0,3}' + marker[0] + '{' + marker.length + ',}[ \\t]*(\\n|$)').test(text)) return null
  const tail = raw.slice(found.end)
  // An unclosed fence gets its closing line.
  const closing = tail.trim() ? tail : '\n' + marker + tail.replace(/[^\n]/g, '')
  if (!text) return raw.slice(0, found.start) + closing.replace(/^\n/, '')
  return raw.slice(0, found.start) + text + (closing.startsWith('\n') ? closing : '\n' + closing)
}
