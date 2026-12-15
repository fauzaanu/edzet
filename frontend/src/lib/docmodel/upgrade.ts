import { attrListEnd, parseAttrList } from './attrs'
import { defaultLayout } from './layout'
import { parseMergeToken } from './merge'
import {
  attrLine,
  autolinkPat,
  blankTokenPat,
  blockSegments,
  codeSpanEnd,
  containerClosePat,
  containerOpenPat,
  destination,
  fieldTokenPat,
  footnoteDefPat,
  footnoteRefPat,
  isMathFence,
  isSpaceChar,
  pagerefPat,
  parse,
  plainText,
  selectTokenPat,
  stripCols,
  type Document,
} from './parse'
import type { Block } from './types'

/** One edit made by upgrade. */
export interface Change {
  line: number
  kind: 'fence' | 'escape' | 'trim'
  message: string
}

interface TextEdit {
  start: number
  end: number
  text: string
  order: number
}

export function applyEdits(src: string, edits: TextEdit[]): string {
  const sorted = edits.map((e, i) => ({ e, i })).sort((a, b) => b.e.start - a.e.start || b.e.order - a.e.order || a.i - b.i)
  let out = src
  for (const { e } of sorted) out = out.slice(0, e.start) + e.text + out.slice(e.end)
  return out
}

function lineStartOf(src: string, offset: number): number {
  return src.lastIndexOf('\n', offset - 1) + 1
}

function lineNumber(src: string, offset: number): number {
  let n = 1
  for (let i = 0; i < offset; i++) if (src.charCodeAt(i) === 10) n++
  return n
}

/**
 * Converts a dialect-1 body to dialect 2 without changing its rendered text:
 * indented code becomes fenced, lines that would now be directives or
 * attribute lines are escaped, inline text that would now parse as spans,
 * fields, math or footnote references is escaped, and paragraph whitespace
 * dialect 1 dropped is removed.
 */
export function upgrade(body: string): { body: string; changes: Change[] } {
  const layout = defaultLayout()
  const doc = parse(body, layout, { dialect: 1 })
  const edits: TextEdit[] = []
  const changes: Change[] = []
  let order = 0
  const add = (e: Omit<TextEdit, 'order'>, c: Change) => {
    edits.push({ ...e, order: ++order })
    changes.push(c)
  }
  const walk = (blocks: Block[] | undefined) => {
    for (const b of blocks ?? []) {
      if (b.kind === 'code' && b.attrKind === 'indented') {
        const first = lineStartOf(body, b.start)
        const prefixLen = b.start - first
        const prefix = body.slice(first, b.start)
        const lines = body
          .slice(first, b.end)
          .split('\n')
          .map((rawLine) => {
            const raw = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine
            const p = raw.length >= prefixLen ? raw.slice(0, prefixLen) : raw
            const content = raw.length >= prefixLen ? raw.slice(prefixLen) : ''
            return p + stripCols({ text: content, start: 0, no: 0 }, 4).text
          })
        let fence = '```'
        while ((b.literal ?? '').includes(fence)) fence += '`'
        add({ start: b.start, end: b.end, text: fence + '\n' + lines.join('\n') + '\n' + prefix + fence }, { line: b.lines[0], kind: 'fence', message: 'indented code block became a fenced code block' })
      } else if (b.kind === 'paragraph' || b.kind === 'heading') {
        const segs = blockSegments(b)
        let lineLevel = b.kind === 'paragraph'
        if (!lineLevel && segs.length) {
          const s0 = segs[0]!
          const head = body.slice(lineStartOf(body, s0[0]), s0[0] + Math.min(1, s0[1] - s0[0])).replace(/^[ \t>]+/, '')
          lineLevel = !head.startsWith('#')
        }
        for (const seg of segs) escapeSegment(body, seg, lineLevel, lineLevel, add)
      } else if (b.kind === 'table') {
        for (const row of b.children ?? []) escapeSegment(body, [row.start, row.end], false, true, add)
      }
      walk(b.children)
    }
  }
  walk(doc.blocks)
  if (!edits.length) return { body, changes: [] }
  return { body: applyEdits(body, edits), changes }
}

function escapeSegment(body: string, seg: [number, number], paragraph: boolean, lineLevel: boolean, add: (e: Omit<TextEdit, 'order'>, c: Change) => void) {
  const text = body.slice(seg[0], seg[1])
  const line = lineNumber(body, seg[0])
  let start = 0
  const escape = (at: number, message: string) => add({ start: seg[0] + at, end: seg[0] + at, text: '\\' }, { line, kind: 'escape', message })
  if (paragraph) {
    const lead = text.length - text.replace(/^[ \t]+/, '').length
    if (lead > 0) {
      add({ start: seg[0], end: seg[0] + lead, text: '' }, { line, kind: 'trim', message: 'leading whitespace that dialect 1 ignored was removed' })
      start = lead
    }
    const tail = text.replace(/[ \t]+$/, '')
    if (tail.length < text.length && tail.length >= start && text.slice(tail.length).includes('\t')) {
      add({ start: seg[0] + tail.length, end: seg[1], text: '' }, { line, kind: 'trim', message: 'trailing tab that dialect 1 ignored was removed' })
    }
  }
  if (lineLevel) {
    const rest = text.slice(start)
    if (containerOpenPat.test(rest) || containerClosePat.test(rest) || isMathFence(rest) || footnoteDefPat.test(rest)) {
      escape(start, 'line would now start a directive')
      start++
    } else if (attrLine(rest)) {
      escape(start, 'line would now be an attribute line')
      start++
    }
  }
  for (let i = start; i < text.length; i++) {
    const c = text[i]
    if (c === '\\') i++
    else if (c === '`') i = codeSpanEnd(text, i)[2] - 1
    else if (c === '<') {
      const m = autolinkPat.exec(text.slice(i))
      if (m) i += m[0].length - 1
    } else if (c === ']') {
      if (text[i + 1] === '(') {
        const d = destination(text, i + 1)
        if (d) i = d[2] - 1
      }
    } else if (c === '$') {
      if (i + 1 < text.length && !isSpaceChar(text[i + 1])) escape(i, '$ would now start math')
    } else if (c === '{') {
      const rest = text.slice(i)
      let should = false
      if (rest.startsWith('{{')) {
        if (parseMergeToken(text, i, line)) should = true
      } else {
        should = fieldTokenPat.test(rest) || blankTokenPat.test(rest) || selectTokenPat.test(rest) || pagerefPat.test(rest)
        if (!should) {
          const end = attrListEnd(text, i)
          if (end > 0 && parseAttrList(text.slice(i, end))) should = true
        }
      }
      if (should) escape(i, '{ would now start a field or attribute list')
    } else if (c === '[') {
      if (footnoteRefPat.test(text.slice(i))) escape(i, '[^ would now be a footnote reference')
    }
  }
}

/** Visible text of a document, block by block; what upgrade preserves. */
export function renderedText(d: Document): string {
  const out: string[] = []
  const walk = (blocks: Block[] | undefined) => {
    for (const b of blocks ?? []) {
      if (b.kind === 'code' || b.kind === 'math') out.push(b.literal ?? '')
      else if (b.image) out.push(b.image.alt ?? '')
      else if (b.inlines?.length) out.push(plainText(b.inlines))
      walk(b.children)
    }
  }
  walk(d.blocks)
  return out.join('\n')
}
