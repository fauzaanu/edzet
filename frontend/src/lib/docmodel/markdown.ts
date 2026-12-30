import { formatDocument, type Library } from '../citations'
import { bibliographyCitationStyle, bibliographyHeading, resolveDocumentCitations, type DocumentCitations } from './citations'
import type { Document } from './parse'
import { eachBlock } from './html'
import { resolveMergeNode } from './merge'
import { noteIDs } from './resolve'
import type { Block, Inline } from './types'

export interface PlainMarkdownOptions {
  mergeValues?: Record<string, string>
  citations?: Library
}

interface MDState {
  doc: Document
  values?: Record<string, string>
  lib?: Library
  cites: DocumentCitations | null
  citeNotes: { id: string; text: string }[]
}

const escapeChars = /[\\`*_[\]<~|]/g
const mergeEscapeChars = /[\\`*_[\]<~|!]/g

function mdEscape(s: string): string {
  return s.replace(escapeChars, (c) => '\\' + c)
}

function isAtLineStart(s: string): boolean {
  const i = s.lastIndexOf('\n')
  const tail = s.slice(i + 1)
  for (let j = 0; j < tail.length; j++) {
    if (tail[j] !== ' ' && tail[j] !== '\t') return false
  }
  return true
}

function mdEscapeMergeValue(val: string, atLineStart: boolean): string {
  if (!val) return ''
  const clean = val.replace(/\r\n|\r|\n/g, ' ')
  const escaped = clean.replace(mergeEscapeChars, (c) => '\\' + c)
  if (!atLineStart) return escaped
  let idx = 0
  while (idx < escaped.length && (escaped[idx] === ' ' || escaped[idx] === '\t')) idx++
  if (idx >= escaped.length) return escaped
  const ch = escaped[idx]!
  if (ch === '#' || ch === '>' || ch === '-' || ch === '+' || ch === '=') {
    return escaped.slice(0, idx) + '\\' + escaped.slice(idx)
  }
  if (ch >= '0' && ch <= '9') {
    let j = idx
    while (j < escaped.length && escaped[j]! >= '0' && escaped[j]! <= '9') j++
    if (j < escaped.length && (escaped[j] === '.' || escaped[j] === ')')) {
      return escaped.slice(0, j) + '\\' + escaped.slice(j)
    }
  }
  return escaped
}

function prefixLines(s: string, first: string, rest: string): string {
  return s
    .split('\n')
    .map((line, i) => {
      const p = i === 0 ? first : rest
      return line === '' ? p.replace(/ +$/, '') : p + line
    })
    .join('\n')
}

function isBulletList(b: Block): boolean {
  if (b.list?.formats?.length) {
    const f = b.list.format || b.list.formats[Math.min(Math.max((b.level ?? 0) - 1, 0), b.list.formats.length - 1)]
    return f === 'bullet'
  }
  return !b.list || !b.list.ordered
}

function codeFence(s: string): string {
  let fence = '`'
  while (s.includes(fence)) fence += '`'
  return fence
}

/**
 * Degrades a dialect-2 document to portable Markdown: attributes and layout
 * dropped, spans keep their text, containers unwrapped, tables as GFM, tabs as
 * an em space, form fields as blanks and boxes, page fields and breaks removed.
 * When mergeValues is provided, {{name}} merge fields resolve to their values;
 * otherwise they render as {{name}}.
 */
export function plainMarkdown(d: Document, mergeValues?: Record<string, string>, citations?: Library): string {
  return plainMarkdownWithOptions(d, { mergeValues, citations })
}

/** Degrades a dialect-2 document to portable Markdown, resolving merge fields when values is provided. */
export function plainMarkdownWithMerge(d: Document, values?: Record<string, string>): string {
  return plainMarkdownWithOptions(d, { mergeValues: values })
}

/** Degrades a dialect-2 document to portable Markdown with optional merge values and citation library. */
export function plainMarkdownWithOptions(d: Document, opts: PlainMarkdownOptions = {}): string {
  const state: MDState = {
    doc: d,
    values: opts.mergeValues,
    lib: opts.citations,
    cites: resolveDocumentCitations(d, opts.citations),
    citeNotes: [],
  }
  const parts = blocks(state, d.blocks)
  if (state.cites && !state.cites.hasBib && d.layout.citations?.autoBibliography && state.cites.result.bibliography.length > 0) {
    const bib = bibliography(state, null)
    if (bib) parts.push(bib)
  }
  for (const id of noteIDs(d)) {
    const note = d.footnotes![id]!
    if (!note.label) continue
    const lines = blocks(state, note.blocks).join('\n\n').split('\n')
    for (let i = 1; i < lines.length; i++) if (lines[i] !== '') lines[i] = '    ' + lines[i]
    parts.push('[^' + id + ']: ' + lines.join('\n'))
  }
  for (const cn of state.citeNotes) {
    parts.push('[^' + cn.id + ']: ' + cn.text)
  }
  return parts.join('\n\n') + '\n'
}

function blocks(s: MDState, list: Block[] | undefined): string[] {
  const out: string[] = []
  for (const b of list ?? []) {
    const str = block(s, b)
    if (str !== '') out.push(str)
  }
  return out
}

function bibliography(s: MDState, b: Block | null): string {
  if (!s.cites || !s.lib) return ''
  let res = s.cites.result
  const override = bibliographyCitationStyle(b)
  if (override && override !== res.style) {
    res = formatDocument(s.lib, s.cites.groups, { ...s.cites.options, style: override })
  }
  if (!res.bibliography.length) return ''
  const parts: string[] = []
  const title = bibliographyHeading(s.doc, b, res)
  if (title) parts.push('## ' + title)
  for (const entry of res.bibliography) parts.push(entry.text)
  return parts.join('\n\n')
}

function block(s: MDState, b: Block): string {
  switch (b.kind) {
    case 'paragraph':
      return inlines(s, b.inlines)
    case 'heading': {
      const level = Math.min(Math.max(b.level ?? 1, 1), 6)
      let text = inlines(s, b.inlines)
      if (b.number) text = b.number + ' ' + text
      return '#'.repeat(level) + ' ' + text.replace(/\n/g, ' ')
    }
    case 'list': {
      const items: string[] = []
      let n = b.list?.start && b.list.start > 0 ? b.list.start : 1
      const ordered = !isBulletList(b)
      for (const item of b.children ?? []) {
        let marker = '-'
        if (ordered) marker = n++ + '.'
        let body = blocks(s, item.children).join('\n\n')
        if (item.task === 'open') body = '[ ] ' + body
        else if (item.task === 'done') body = '[x] ' + body
        items.push(prefixLines(body, marker + ' ', ' '.repeat(marker.length + 1)))
      }
      return items.join(b.list?.loose ? '\n\n' : '\n')
    }
    case 'quote':
      return prefixLines(blocks(s, b.children).join('\n\n'), '> ', '> ')
    case 'code': {
      let fence = '```'
      const literal = b.literal ?? ''
      while (literal.includes(fence)) fence += '`'
      return fence + (b.name ?? '') + '\n' + literal + '\n' + fence
    }
    case 'math':
      return '$$\n' + (b.literal ?? '') + '\n$$'
    case 'rule':
      return '---'
    case 'image': {
      let out = '![' + mdEscape(b.image!.alt ?? '') + '](' + b.image!.src + ')'
      if (b.image!.caption?.length) out += '\n\n*' + inlines(s, b.image!.caption) + '*'
      return out
    }
    case 'table':
      return table(s, b)
    case 'callout': {
      let body = blocks(s, b.children).join('\n\n')
      const title = b.attrs?.title
      if (typeof title === 'string' && title !== '') body = '**' + mdEscape(title) + '**\n\n' + body
      return prefixLines(body, '> ', '> ')
    }
    case 'pageBreak':
    case 'columnBreak':
    case 'listOf':
    case 'index':
      return ''
    case 'bibliography':
      return bibliography(s, b)
    case 'toc': {
      const items: string[] = []
      eachBlock(s.doc.blocks, (h) => {
        if (h.kind !== 'heading') return
        let text = inlines(s, (h.inlines ?? []).filter((n) => n.kind !== 'footnoteRef'))
        if (h.number) text = h.number + ' ' + text
        const indent = '  '.repeat(Math.max((h.level ?? 0) - 1, 0))
        items.push(h.id ? `${indent}- [${text}](#${h.id})` : `${indent}- ${text}`)
      })
      return items.join('\n')
    }
  }
  return blocks(s, b.children).join('\n\n')
}

function table(s: MDState, b: Block): string {
  const rowsIn = b.children ?? []
  if (!rowsIn.length || !b.table) return ''
  const cols = b.table.columns
  const rows: string[] = []
  rowsIn.forEach((row, r) => {
    const cells: string[] = []
    for (const cell of row.children ?? []) {
      let text = ''
      if (!cell.cell?.covered) text = cell.children?.length ? blocks(s, cell.children).join('; ') : inlines(s, cell.inlines)
      cells.push(text.replace(/\n/g, ' ').replace(/\|/g, '\\|'))
      if ((cell.cell?.colSpan ?? 0) > 1 && b.table!.form === 'blocks') for (let k = 1; k < cell.cell!.colSpan!; k++) cells.push('')
    }
    while (cells.length < cols) cells.push('')
    rows.push('| ' + cells.join(' | ') + ' |')
    if (r === 0) {
      const delims: string[] = []
      for (let c = 0; c < cols; c++) {
        let delim = '---'
        const align = row.children?.[c]?.attrs?.align
        if (align === 'left' || align === 'start') delim = ':--'
        else if (align === 'right' || align === 'end') delim = '--:'
        else if (align === 'center') delim = ':-:'
        delims.push(delim)
      }
      rows.push('| ' + delims.join(' | ') + ' |')
    }
  })
  let out = rows.join('\n')
  if (b.table.caption?.length) out = '*' + inlines(s, b.table.caption) + '*\n\n' + out
  return out
}

function inlines(s: MDState, nodes: Inline[] | undefined, lineStart = true): string {
  let out = ''
  for (const n of nodes ?? []) {
    const curStart = out.length === 0 ? lineStart : isAtLineStart(out)
    out += inline(s, n, curStart)
  }
  return out
}

function inline(s: MDState, n: Inline, atLineStart = false): string {
  switch (n.kind) {
    case 'text':
      return mdEscape(n.text ?? '')
    case 'emph':
      return '*' + inlines(s, n.children, false) + '*'
    case 'strong':
      return '**' + inlines(s, n.children, false) + '**'
    case 'strike':
      return '~~' + inlines(s, n.children, false) + '~~'
    case 'highlight':
      return '==' + inlines(s, n.children, false) + '=='
    case 'code': {
      const text = n.text ?? ''
      const fence = codeFence(text)
      const pad = text.startsWith('`') || text.endsWith('`') ? ' ' : ''
      return fence + pad + text + pad + fence
    }
    case 'link': {
      const title = n.arg ? ' "' + n.arg.replace(/"/g, '\\"') + '"' : ''
      return '[' + inlines(s, n.children, false) + '](' + (n.href ?? '') + title + ')'
    }
    case 'image':
      return '![' + mdEscape(n.text ?? '') + '](' + (n.href ?? '') + ')'
    case 'math':
      return n.field === 'display' ? '$$' + n.text + '$$' : '$' + n.text + '$'
    case 'tab':
      return ' '
    case 'break':
      return '\n'
    case 'blank':
    case 'select':
      return '______'
    case 'check':
      return n.attrs?.checked === true ? '[x]' : '[ ]'
    case 'field':
      if (n.field === 'merge') {
        if (s.values != null) {
          const { value } = resolveMergeNode(n, s.values)
          return mdEscapeMergeValue(value, atLineStart)
        }
        return '{{' + (n.arg ?? '') + '}}'
      }
      return ''
    case 'footnoteRef':
      return '[^' + n.arg + ']'
    case 'citation': {
      if (s.cites) {
        const idx = s.cites.indices.get(n)
        if (idx !== undefined && idx < s.cites.result.citations.length) {
          const rc = s.cites.result.citations[idx]!
          if (rc.isNote) {
            const id = 'cite-' + (rc.noteNumber ?? idx + 1)
            s.citeNotes.push({ id, text: rc.text })
            return '[^' + id + ']'
          }
          return rc.text
        }
      }
      return n.text ?? ''
    }
    case 'span': {
      const p = n.attrs ?? {}
      if ('del' in p) return ''
      const wrapped =
        p.sup === true ||
        p.sub === true ||
        (typeof p.strike === 'string' && p.strike !== '') ||
        p.italic === true ||
        p.bold === true ||
        (typeof p.weight === 'number' && p.weight >= 600)
      let text = inlines(s, n.children, atLineStart && !wrapped)
      if (text === '') return ''
      if (p.sup === true) text = '^' + text + '^'
      if (p.sub === true) text = '~' + text + '~'
      if (typeof p.strike === 'string' && p.strike !== '') text = '~~' + text + '~~'
      if (p.italic === true) text = '*' + text + '*'
      if (p.bold === true) text = '**' + text + '**'
      else if (typeof p.weight === 'number' && p.weight >= 600) text = '**' + text + '**'
      return text
    }
  }
  return ''
}
