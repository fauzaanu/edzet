// Pure source edits for dialect-2 attributes: the `{...}` line above a block,
// a heading's trailing list, a container fence's list and `[text]{...}` spans.
// Items that a patch does not name keep their exact source text.
import { attrListEnd, parseAttrList } from '../docmodel/attrs'
import { defaultLayout } from '../docmodel/layout'
import { parse, type Document } from '../docmodel/parse'
import type { Block } from '../docmodel/types'
import { upgrade } from '../docmodel/upgrade'

export type AttrPatch = Record<string, unknown>

/** Keys that belong to the paragraph, so they go to the block even while text is selected. */
export const paragraphKeys = new Set(['align', 'dir', 'indent', 'indentEnd', 'firstLine', 'hanging', 'lineHeight', 'dvLineHeight',
  'spaceBefore', 'spaceAfter', 'keepNext', 'keepTogether', 'pageBreakBefore', 'widows', 'border', 'borderTop', 'borderBottom',
  'borderStart', 'borderEnd', 'padding', 'tabs', 'outlineLevel', 'dropCap', 'toc'])

const wrappers = new Set(['section', 'columns', 'callout', 'box', 'grid', 'keep', 'unknown', 'cell'])
const itemPattern = /[#.][^\s{}"]+|[A-Za-z][A-Za-z0-9_-]*=(?:"(?:\\.|[^"\\])*"|[^\s"{}]+)/g
const attributeLine = (line: string) => { const t = line.trim(); return t.startsWith('{') && !!parseAttrList(t) }

const itemKey = (source: string) => source[0] === '#' ? 'id' : source[0] === '.' ? 'style' : source.slice(0, source.indexOf('='))

function itemSource(key: string, value: unknown): string {
  const text = String(value)
  if (key === 'id' && /^[\p{L}\p{N}_-]+$/u.test(text)) return '#' + text
  if (key === 'style' && /^[\p{L}\p{N}_-]+$/u.test(text)) return '.' + text
  if (typeof value !== 'string' || /^(?:true|false|-?\d+(?:\.\d+)?(?:pt|mm|cm|in|em|%)?|[A-Za-z-]+)$/.test(text)) return key + '=' + text
  return key + '="' + text.replace(/\\/g, '\\\\').replace(/"/g, '\\"') + '"'
}

/** Applies a patch to an attribute list (or ''). Returns '' when nothing is left. */
export function patchAttrList(source: string, patch: AttrPatch): string {
  const items: string[] = source.slice(1, -1).match(itemPattern) ?? []
  for (const [key, value] of Object.entries(patch)) {
    const at = items.findIndex(item => itemKey(item) === key)
    if (value === null || value === undefined || value === '') {
      for (let i = items.length - 1; i >= 0; i--) if (itemKey(items[i]!) === key) items.splice(i, 1)
    } else if (at >= 0) items[at] = itemSource(key, value)
    else items.push(itemSource(key, value))
  }
  return items.length ? '{' + items.join(' ') + '}' : ''
}

export function attrObject(source: string): Record<string, string | boolean> {
  const out: Record<string, string | boolean> = {}
  for (const item of parseAttrList(source) ?? []) out[item.key] = item.value === 'true' ? true : item.value === 'false' ? false : item.value
  return out
}

const parseRich = (body: string) => parse(body, defaultLayout(), { dialect: 2 })

/** The innermost editable block at an offset within an already-parsed document. */
export function blockAtInDoc(doc: Document, offset: number): Block | null {
  let found: Block | null = null
  const walk = (blocks: Block[] | undefined) => {
    for (const block of blocks ?? []) {
      if (offset < block.start || offset > block.end) continue
      found = block
      if (wrappers.has(block.kind)) walk(block.children)
      return
    }
  }
  walk(doc.blocks)
  return found
}

/** The innermost editable block at an offset; wrappers give way to their children. */
export function blockAt(body: string, offset: number, doc?: Document): Block | null {
  return blockAtInDoc(doc ?? parseRich(body), offset)
}

function attrRange(body: string, block: Block): string {
  return block.attrKind && block.attrKind !== 'indented' ? body.slice(block.attrStart, block.attrEnd) : ''
}

/** The attributes written on the block at an offset. */
export function blockAttrs(body: string, offset: number, doc?: Document): Record<string, string | boolean> {
  const block = blockAt(body, offset, doc)
  return block ? attrObject(attrRange(body, block)) : {}
}

export interface Edit {
  body: string
  /** Where the edit starts and how far text after it moved. */
  at: number
  delta: number
}

const splice = (body: string, start: number, end: number, text: string): Edit =>
  ({ body: body.slice(0, start) + text + body.slice(end), at: start, delta: text.length - (end - start) })

/** Sets or removes (null) attributes of the block at an offset. */
export function setBlockAttrs(body: string, offset: number, patch: AttrPatch, doc?: Document): Edit {
  const block = blockAt(body, offset, doc)
  if (!block) return { body, at: offset, delta: 0 }
  const source = attrRange(body, block)
  const next = patchAttrList(source, patch)
  if (next === source) return { body, at: block.start, delta: 0 }
  if (block.attrKind === 'line') {
    if (next) return splice(body, block.attrStart, block.attrEnd, next)
    const newline = body.indexOf('\n', block.attrEnd)
    return splice(body, block.attrStart, newline < 0 ? block.attrEnd : newline + 1, '')
  }
  if (block.attrKind === 'fence') return splice(body, block.attrStart, block.attrEnd, next)
  if (block.attrKind === 'heading') {
    const from = next ? block.attrStart : block.attrStart - (body.slice(0, block.attrStart).match(/[ \t]+$/)?.[0].length ?? 0)
    return splice(body, from, block.attrEnd, next)
  }
  if (!next) return { body, at: block.start, delta: 0 }
  const lineStart = body.lastIndexOf('\n', block.start - 1) + 1
  return splice(body, lineStart, lineStart, next + '\n')
}

export interface Span {
  start: number
  end: number
  textStart: number
  textEnd: number
}

/** Every `[text]{...}` span in a stretch of source, outer spans first. */
export function findSpans(text: string): Span[] {
  const spans: Span[] = []
  const open: number[] = []
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (c === '\\') i++
    else if (c === '\n' && text[i + 1] === '\n') open.length = 0
    else if (c === '[') open.push(i)
    else if (c === ']' && open.length) {
      const start = open.pop()!
      const end = text[i + 1] === '{' ? attrListEnd(text, i + 1) : -1
      if (end > 0 && parseAttrList(text.slice(i + 1, end))) spans.push({ start, end, textStart: start + 1, textEnd: i })
    }
  }
  return spans.sort((a, b) => a.start - b.start)
}

export interface RangeEdit {
  body: string
  /** The selected words after the edit. */
  start: number
  end: number
}

/** The span whose words are exactly, or contain, the selection. */
export function spanAt(body: string, start: number, end: number): Span | null {
  // Spans never cross blank lines (`\n\n`), so only scan the enclosing paragraph.
  const paraBreakBefore = body.lastIndexOf('\n\n', Math.max(0, start - 1))
  const paraStart = paraBreakBefore < 0 ? 0 : paraBreakBefore + 2
  const paraBreakAfter = body.indexOf('\n\n', Math.max(end, paraStart))
  const paraEnd = paraBreakAfter < 0 ? body.length : paraBreakAfter
  const localStart = start - paraStart
  const localEnd = end - paraStart
  const local = findSpans(body.slice(paraStart, paraEnd))
    .filter(span => (localStart >= span.textStart && localEnd <= span.textEnd) ||
      (localStart === span.start && localEnd === span.end))
    .sort((a, b) => (a.end - a.start) - (b.end - b.start))[0]
  if (!local) return null
  return {
    start: local.start + paraStart,
    end: local.end + paraStart,
    textStart: local.textStart + paraStart,
    textEnd: local.textEnd + paraStart,
  }
}

/** Formats a selection. Paragraph keys go to the containing block, the rest to a span. */
export function setSpanAttrs(body: string, start: number, end: number, patch: AttrPatch): RangeEdit {
  const inline: AttrPatch = {}
  const block: AttrPatch = {}
  for (const [key, value] of Object.entries(patch)) (paragraphKeys.has(key) ? block : inline)[key] = value
  let next = body
  if (Object.keys(inline).length && end > start) {
    const span = spanAt(next, start, end)
    const exact = span && ((start === span.textStart && end === span.textEnd) || (start === span.start && end === span.end))
    if (span && exact) {
      const list = patchAttrList(next.slice(span.textEnd + 1, span.end), inline)
      const words = next.slice(span.textStart, span.textEnd)
      next = next.slice(0, span.start) + (list ? '[' + words + ']' + list : words) + next.slice(span.end)
      start = span.start + (list ? 1 : 0)
      end = start + words.length
    } else {
      const list = patchAttrList('', inline)
      if (list) {
        const scope = trimScope(next, start, end)
        next = next.slice(0, scope.start) + '[' + scope.text + ']' + list + next.slice(scope.end)
        start = scope.start + 1
        end = start + scope.text.length
      }
    }
  }
  if (Object.keys(block).length) {
    const edit = setBlockAttrs(next, start, block)
    next = edit.body
    if (edit.at <= start) {
      start = Math.max(0, start + edit.delta)
      end = Math.max(start, end + edit.delta)
    }
  }
  return { body: next, start, end }
}

/**
 * A selection ready for the action slip: no outer whitespace, no leading
 * attribute line, and never half of a span or of an attribute list.
 */
export function trimScope(text: string, start: number, end: number) {
  const trim = () => {
    while (start < end && /\s/.test(text[start]!)) start++
    while (end > start && /\s/.test(text[end - 1]!)) end--
  }
  trim()
  while (start < end) {
    const newline = text.indexOf('\n', start)
    if (newline < 0 || newline >= end || (start > 0 && text[start - 1] !== '\n') || !attributeLine(text.slice(start, newline))) break
    start = newline + 1
    trim()
  }
  const spans = findSpans(text)
  for (let changed = true; changed;) {
    changed = false
    for (const span of spans) {
      if (end <= span.start || start >= span.end) continue
      // Inside the words, or around the whole span, is fine.
      if ((start >= span.textStart && end <= span.textEnd) || (start <= span.start && end >= span.end)) continue
      start = Math.min(start, span.start)
      end = Math.max(end, span.end)
      changed = true
    }
  }
  return { start, end, text: text.slice(start, end) }
}

/** Upgrades a dialect-1 body and carries offsets over to the new text. */
export function upgradeWithOffsets(body: string, offsets: number[]): { body: string; offsets: number[] } {
  const next = upgrade(body).body
  if (next === body) return { body, offsets }
  return { body: next, offsets: offsets.map(offset => Math.min(next.length, upgrade(body.slice(0, offset)).body.length)) }
}
