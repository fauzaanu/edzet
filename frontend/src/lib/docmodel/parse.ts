import { parseCitations } from '../citations'
import { attrListEnd, parseAttrList, findSpec, Validation } from './attrs'
import { withAutomaticProfile, type Layout, type Band, type Slot } from './layout'
import { mergeTokenEnd, parseMergeToken } from './merge'
import { detectDirection, Numberer, resolveDirs } from './numbering'
import { schema } from './schema'
import { canonicalValue, trimSpace, fields } from './values'
import { Warn, type AttrItem, type Block, type BlockKind, type Footnote, type Inline, type Props, type Warning, type Anchor } from './types'

export interface ParseOptions {
  /** Overrides layout.dialect when non-zero. */
  dialect?: number
  /** Document direction: auto, rtl or ltr. */
  direction?: string
}

export interface Document {
  layout: Layout
  blocks: Block[]
  footnotes?: Record<string, Footnote>
  anchors?: Record<string, Anchor>
  warnings?: Warning[]
  dialect: number
  direction?: string
  source: string
}

interface SrcLine {
  text: string
  start: number
  no: number
}

interface LinkRef {
  href: string
  title: string
}

/** Parser-private block state (inline source, segments). */
export interface BlockState {
  text?: string
  textLine?: number
  segments?: [number, number][]
  explicit?: boolean
}

const state = new WeakMap<Block, BlockState>()

export function blockState(b: Block): BlockState {
  let s = state.get(b)
  if (!s) {
    s = {}
    state.set(b, s)
  }
  return s
}

/** Source ranges of a paragraph's or heading's text lines (used by Upgrade). */
export function blockSegments(b: Block): [number, number][] {
  return state.get(b)?.segments ?? []
}

const fenceOpenPattern = /^( {0,3})(`{3,}|~{3,})[ \t]*(.*)$/
export const containerOpenPat = /^ {0,3}(:{3,})[ \t]*([A-Za-z][A-Za-z0-9-]*)[ \t]*(\{.*\})?[ \t]*$/
export const containerClosePat = /^ {0,3}:{3,}[ \t]*$/
const atxPattern = /^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$/
const atxClosePattern = /(?:^|[ \t]+)#+$/g
const hrPattern = /^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$/
const setextPattern = /^ {0,3}(=+|-+)[ \t]*$/
const quotePattern = /^ {0,3}>/
const listPattern = /^( {0,3})([-+*]|\d{1,9}[.)])([ \t]+|$)/
export const footnoteDefPat = /^ {0,3}\[\^([^\]\t\n\f\r ]{1,64})\]:(?:[ \t]+|$)/
const refDefPattern = /^ {0,3}\[([^\]^\\][^\]\\]{0,998})\]:[ \t]*(<[^>\n]*>|[^ \t]+)(?:[ \t]+("[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*$/
const delimCellPattern = /^:?-+:?$/
const taskPattern = /^\[([ xX])\](?:[ \t]+|$)/

function newBlock(kind: BlockKind, init: Partial<Block> = {}): Block {
  return { kind, ref: '', lines: [0, 0], dir: '', start: 0, end: 0, contentStart: 0, contentEnd: 0, attrKind: '', attrStart: 0, attrEnd: 0, ...init }
}

/** Automatic profiles follow an explicit direction, then the first strong letter. */
export function profileFor(direction: string, body: string): 'english' | 'dhivehi' {
  const dir = direction.toLowerCase()
  return (dir === 'rtl' || (dir !== 'ltr' && detectDirection(body) === 'rtl')) ? 'dhivehi' : 'english'
}

/** Parses a document body. It never fails: problems become warnings. */
export function parse(body: string, layout: Layout, opts: ParseOptions = {}): Document {
  if (!layout.profile) layout = withAutomaticProfile(layout, profileFor(opts.direction ?? '', body))
  let dialect = layout.dialect
  if (opts.dialect) dialect = opts.dialect
  if (dialect !== 2) dialect = 1
  const p = new Parser(body, dialect, layout, (opts.direction ?? '').toLowerCase())
  const blocks = p.parseLines(splitLines(body), 0)
  const doc: Document = { layout, blocks, dialect, source: body }
  if (p.direction === 'rtl' || p.direction === 'ltr') doc.direction = p.direction
  p.finishAll(doc)
  return doc
}

function splitLines(body: string): SrcLine[] {
  const lines: SrcLine[] = []
  let start = 0
  let no = 1
  for (;;) {
    const end = body.indexOf('\n', start)
    let text = end < 0 ? body.slice(start) : body.slice(start, end)
    if (text.endsWith('\r')) text = text.slice(0, -1)
    lines.push({ text, start, no })
    if (end < 0) break
    start = end + 1
    no++
  }
  const last = lines[lines.length - 1]
  if (last && last.text === '' && last.start === body.length) lines.pop()
  return lines
}

export function isBlank(s: string): boolean {
  return /^[ \t]*$/.test(s)
}

export function indentCols(s: string): number {
  let cols = 0
  for (let i = 0; i < s.length; i++) {
    if (s[i] === ' ') cols++
    else if (s[i] === '\t') cols += 4 - (cols % 4)
    else return cols
  }
  return cols
}

export function stripCols(l: SrcLine, n: number): SrcLine {
  let cols = 0
  let i = 0
  while (i < l.text.length && cols < n) {
    const c = l.text[i]
    if (c === ' ') cols++
    else if (c === '\t') cols += 4 - (cols % 4)
    else break
    i++
  }
  return { text: l.text.slice(i), start: l.start + i, no: l.no }
}

interface ListMark {
  ordered: boolean
  char: string
  num: number
  width: number
  end: number
  empty: boolean
}

function afterMarker(l: SrcLine, mark: ListMark): SrcLine {
  const rest = { text: l.text.slice(mark.end), start: l.start + mark.end, no: l.no }
  let cols = mark.end
  let i = 0
  while (i < rest.text.length && cols < mark.width) {
    const c = rest.text[i]
    if (c === ' ') cols++
    else if (c === '\t') {
      const next = cols + 4 - (cols % 4)
      if (next > mark.width) break
      cols = next
    } else break
    i++
  }
  return { text: rest.text.slice(i), start: rest.start + i, no: l.no }
}

function lineEnd(l: SrcLine): number {
  return l.start + l.text.length
}

interface Fence {
  indent: number
  marker: string
  info: string
}

function fenceOpen(text: string): Fence | null {
  const m = fenceOpenPattern.exec(text)
  if (!m) return null
  const marker = m[2]!
  const info = m[3] ?? ''
  if (marker[0] === '`' && info.includes('`')) return null
  return { indent: m[1]!.length, marker, info: trimSpace(info) }
}

function isFenceClose(text: string, f: Fence): boolean {
  let t = text.replace(/[ \t]+$/, '')
  const lead = t.length - t.replace(/^ +/, '').length
  if (lead > 3) return false
  t = t.slice(lead)
  if (t.length < f.marker.length) return false
  for (let i = 0; i < t.length; i++) if (t[i] !== f.marker[0]) return false
  return true
}

export function isMathFence(text: string): boolean {
  return trimSpace(text) === '$$'
}

export function attrLine(text: string): AttrItem[] | null {
  const t = trimSpace(text)
  if (indentCols(text) > 3 || !t.startsWith('{')) return null
  return parseAttrList(t)
}

function listMarker(text: string): ListMark | null {
  const m = listPattern.exec(text)
  if (!m) return null
  const marker = m[2]!
  const mark: ListMark = { ordered: false, char: '', num: 0, width: 0, end: 0, empty: false }
  if (marker[0]! >= '0' && marker[0]! <= '9') {
    mark.ordered = true
    mark.char = marker[marker.length - 1]!
    mark.num = parseInt(marker.slice(0, -1), 10)
  } else {
    mark.char = marker[0]!
  }
  const markerEnd = m[1]!.length + marker.length
  mark.end = markerEnd
  const rest = text.slice(markerEnd)
  mark.empty = isBlank(rest)
  let spaces = 0
  let col = markerEnd
  for (let i = 0; i < rest.length && (rest[i] === ' ' || rest[i] === '\t'); i++) {
    if (rest[i] === ' ') {
      spaces++
      col++
    } else {
      const step = 4 - (col % 4)
      spaces += step
      col += step
    }
  }
  mark.width = mark.empty || spaces > 4 ? markerEnd + 1 : markerEnd + spaces
  return mark
}

function sameList(a: ListMark, b: ListMark): boolean {
  return a.ordered === b.ordered && a.char === b.char
}

function isTableDelimiter(text: string): string[] | null {
  const cells = splitTableRow(text, false)
  if (cells.length === 0) return null
  const aligns: string[] = []
  for (const cell of cells) {
    if (!delimCellPattern.test(cell)) return null
    const left = cell.startsWith(':')
    const right = cell.endsWith(':')
    aligns.push(left && right ? 'center' : right ? 'right' : left ? 'left' : '')
  }
  return aligns
}

function splitTableRow(text: string, d2: boolean): string[] {
  let t = trimSpace(text)
  if (t.startsWith('|')) t = t.slice(1)
  if (t.endsWith('|') && !t.endsWith('\\|')) t = t.slice(0, -1)
  const cells: string[] = []
  let cur = ''
  for (let i = 0; i < t.length; i++) {
    if (t[i] === '\\' && i + 1 < t.length) {
      cur += t[i]! + t[i + 1]!
      i++
      continue
    }
    if (d2 && t[i] === '{' && t[i + 1] === '{') {
      const end = mergeTokenEnd(t, i)
      if (end > 0) {
        cur += t.slice(i, end)
        i = end - 1
        continue
      }
    }
    if (t[i] === '|') {
      cells.push(trimSpace(cur))
      cur = ''
      continue
    }
    cur += t[i]
  }
  cells.push(trimSpace(cur))
  return cells
}

function normalizeLabel(s: string): string {
  return fields(s).join(' ').toLowerCase()
}

export function isASCIIPunct(c: string | undefined): boolean {
  if (c === undefined || c.length !== 1) return false
  return (c >= '!' && c <= '/') || (c >= ':' && c <= '@') || (c >= '[' && c <= '`') || (c >= '{' && c <= '~')
}

export function isSpaceChar(c: string | undefined): boolean {
  return c === ' ' || c === '\t' || c === '\n'
}

function isASCIIAlnum(c: string | undefined): boolean {
  if (c === undefined) return false
  return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

const letterOrDigit = /^[\p{L}\p{Nd}]$/u

function alnumBefore(s: string, i: number): boolean {
  if (i <= 0) return false
  let k = i - 1
  const c = s.charCodeAt(k)
  if (c >= 0xdc00 && c <= 0xdfff && k > 0) k--
  return letterOrDigit.test(String.fromCodePoint(s.codePointAt(k)!))
}

function alnumAt(s: string, i: number): boolean {
  if (i >= s.length) return false
  return letterOrDigit.test(String.fromCodePoint(s.codePointAt(i)!))
}

/** Escapes ASCII punctuation so text stays literal. */
export function escapeInline(s: string): string {
  let out = ''
  for (let i = 0; i < s.length; i++) {
    if (isASCIIPunct(s[i])) out += '\\'
    out += s[i]
  }
  return out
}

interface Frame {
  block: Block
  flat: boolean
  name: string
}

interface Pending {
  items: AttrItem[]
  line: SrcLine
}

/** FNV-1a 32-bit over the UTF-8 bytes of the block source: "b<ordinal>:<hash>". */
export function blockRef(ordinal: number, raw: string): string {
  let h = 0x811c9dc5
  const len = raw.length
  for (let i = 0; i < len; i++) {
    let cp = raw.charCodeAt(i)
    if (cp < 0x80) {
      h = Math.imul(h ^ cp, 0x01000193) >>> 0
    } else if (cp < 0x800) {
      h = Math.imul(h ^ (0xc0 | (cp >> 6)), 0x01000193) >>> 0
      h = Math.imul(h ^ (0x80 | (cp & 0x3f)), 0x01000193) >>> 0
    } else if (cp >= 0xd800 && cp <= 0xdbff) {
      if (i + 1 < len) {
        const lo = raw.charCodeAt(i + 1)
        if (lo >= 0xdc00 && lo <= 0xdfff) {
          i++
          cp = 0x10000 + ((cp - 0xd800) << 10) + (lo - 0xdc00)
          h = Math.imul(h ^ (0xf0 | (cp >> 18)), 0x01000193) >>> 0
          h = Math.imul(h ^ (0x80 | ((cp >> 12) & 0x3f)), 0x01000193) >>> 0
          h = Math.imul(h ^ (0x80 | ((cp >> 6) & 0x3f)), 0x01000193) >>> 0
          h = Math.imul(h ^ (0x80 | (cp & 0x3f)), 0x01000193) >>> 0
          continue
        }
      }
      // Unpaired high surrogate -> UTF-8 U+FFFD
      h = Math.imul(h ^ 0xef, 0x01000193) >>> 0
      h = Math.imul(h ^ 0xbf, 0x01000193) >>> 0
      h = Math.imul(h ^ 0xbd, 0x01000193) >>> 0
    } else if (cp >= 0xdc00 && cp <= 0xdfff) {
      // Unpaired low surrogate -> UTF-8 U+FFFD
      h = Math.imul(h ^ 0xef, 0x01000193) >>> 0
      h = Math.imul(h ^ 0xbf, 0x01000193) >>> 0
      h = Math.imul(h ^ 0xbd, 0x01000193) >>> 0
    } else {
      h = Math.imul(h ^ (0xe0 | (cp >> 12)), 0x01000193) >>> 0
      h = Math.imul(h ^ (0x80 | ((cp >> 6) & 0x3f)), 0x01000193) >>> 0
      h = Math.imul(h ^ (0x80 | (cp & 0x3f)), 0x01000193) >>> 0
    }
  }
  return `b${ordinal}:${h.toString(16).padStart(8, '0')}`
}

export function contextFor(b: Block, parent: Block | null): string {
  switch (b.kind) {
    case 'paragraph':
    case 'heading':
    case 'quote':
    case 'code':
    case 'math':
    case 'list':
    case 'image':
    case 'rule':
      return b.kind
    case 'cell':
      if (parent && parent.kind === 'grid') return 'container:gridcell'
      if (!b.name) return 'tablecell'
      return 'container:cell'
    case 'table':
      return 'container:table'
    case 'unknown':
      return 'container:unknown'
  }
  if (b.name) return 'container:' + b.name
  return 'paragraph'
}

export function nonEmpty(props: Props): Props | undefined {
  return Object.keys(props).length ? props : undefined
}

export class Parser {
  src: string
  dialect: number
  layout: Layout
  direction: string
  warnings: Warning[] = []
  refs = new Map<string, LinkRef>()
  notes = new Map<string, Footnote & { order: number }>()
  noteCount = 0
  depthLimit: number

  constructor(src: string, dialect: number, layout: Layout, direction: string) {
    this.src = src
    this.dialect = dialect
    this.layout = layout
    this.direction = direction
    this.depthLimit = schema().limits.depth
  }

  warn(code: string, line: number, message: string) {
    const w: Warning = { code, message }
    if (line) w.line = line
    this.warnings.push(w)
  }

  tableStart(ls: SrcLine[], i: number): boolean {
    if (i + 1 >= ls.length || !ls[i]!.text.includes('|') || indentCols(ls[i]!.text) > 3) return false
    const aligns = isTableDelimiter(ls[i + 1]!.text)
    return aligns !== null && ls[i + 1]!.text.includes('-') && splitTableRow(ls[i]!.text, this.dialect >= 2).length === aligns.length
  }

  startsBlock(ls: SrcLine[], i: number): boolean {
    const text = ls[i]!.text
    if (isBlank(text) || fenceOpen(text) || atxPattern.test(text) || hrPattern.test(text) || quotePattern.test(text)) return true
    if (this.dialect >= 2) {
      if (isMathFence(text) || containerClosePat.test(text) || containerOpenPat.test(text) || footnoteDefPat.test(text)) return true
      if (attrLine(text) && i + 1 < ls.length && !isBlank(ls[i + 1]!.text)) return true
    }
    const m = listMarker(text)
    return !!m && !m.empty && (!m.ordered || m.num === 1)
  }

  attach(b: Block, pend: Pending | null) {
    if (!pend) return
    b.rawAttrs = [...pend.items, ...(b.rawAttrs ?? [])]
    if (b.attrKind === '') {
      b.attrKind = 'line'
      b.attrStart = pend.line.start
      b.attrEnd = lineEnd(pend.line)
    }
    b.start = pend.line.start
    b.lines[0] = pend.line.no
  }

  parseLines(ls: SrcLine[], depth: number): Block[] {
    const root = newBlock('paragraph', { children: [] })
    let stack: Frame[] = [{ block: root, flat: false, name: '' }]
    let pend: Pending | null = null
    const target = () => {
      for (let k = stack.length - 1; k >= 0; k--) if (!stack[k]!.flat) return stack[k]!.block
      return root
    }
    const add = (b: Block) => {
      this.attach(b, pend)
      pend = null
      const t = target()
      ;(t.children ??= []).push(b)
    }
    const dropPending = () => {
      if (pend) {
        this.warn(Warn.OrphanAttributes, pend.line.no, 'attribute line is not followed by a block')
        pend = null
      }
    }
    let i = 0
    while (i < ls.length) {
      const l = ls[i]!
      if (isBlank(l.text)) {
        dropPending()
        i++
        continue
      }
      const f = fenceOpen(l.text)
      if (f) {
        const [b, next] = this.fenced(ls, i, f)
        add(b)
        i = next
        continue
      }
      if (this.dialect >= 2) {
        if (isMathFence(l.text)) {
          const [b, next] = this.mathBlock(ls, i)
          add(b)
          i = next
          continue
        }
        if (containerClosePat.test(l.text)) {
          dropPending()
          if (stack.length > 1) {
            const top = stack.pop()!
            if (!top.flat) {
              top.block.end = lineEnd(l)
              top.block.lines[1] = l.no
              top.block.contentEnd = l.start
              if (top.block.contentEnd > top.block.contentStart) top.block.contentEnd--
            }
          } else {
            this.warn(Warn.StrayClose, l.no, 'closing ::: without an open container')
          }
          i++
          continue
        }
        const cm = containerOpenPat.exec(l.text)
        if (cm) {
          const name = cm[2]!.toLowerCase()
          const b = newBlock('unknown', { name, start: l.start, end: lineEnd(l), lines: [l.no, l.no], contentStart: lineEnd(l), contentEnd: lineEnd(l) })
          const attrText = cm[3] ?? ''
          if (attrText !== '') {
            const items = parseAttrList(attrText)
            if (items) {
              b.rawAttrs = items
              b.attrKind = 'fence'
              const idx = l.text.lastIndexOf(attrText)
              b.attrStart = l.start + idx
              b.attrEnd = l.start + idx + attrText.length
            } else {
              this.warn(Warn.BadValue, l.no, `invalid attribute list on :::${name}`)
            }
          }
          if (b.attrKind === '') {
            b.attrKind = 'fence'
            b.attrStart = b.attrEnd = lineEnd(l)
          }
          const spec = schema().containers[name]
          if (spec) b.kind = spec.kind
          else this.warn(Warn.UnknownContainer, l.no, `unknown container :::${name}`)
          if (spec && spec.leaf) {
            add(b)
            i++
            continue
          }
          if (i + 1 < ls.length) b.contentStart = ls[i + 1]!.start
          let flat = false
          if (stack.length > this.depthLimit) {
            this.warn(Warn.DepthLimit, l.no, `containers nest deeper than ${this.depthLimit}; :::${name} is flattened`)
            flat = true
          } else if (name === 'section') {
            for (const fr of stack.slice(1)) {
              if (!fr.flat && fr.name === 'section') {
                this.warn(Warn.Misplaced, l.no, 'sections cannot be nested; :::section is flattened')
                flat = true
              }
            }
          }
          if (flat) dropPending()
          else add(b)
          stack.push({ block: b, flat, name })
          i++
          continue
        }
        const items = attrLine(l.text)
        if (items && i + 1 < ls.length && !isBlank(ls[i + 1]!.text)) {
          if (pend) (pend as Pending).items.push(...items)
          else pend = { items, line: l }
          i++
          continue
        } else if (items) {
          this.warn(Warn.OrphanAttributes, l.no, 'attribute line is not followed by a block; it shows as text')
        }
        if (footnoteDefPat.test(l.text)) {
          dropPending()
          i = this.footnote(ls, i, depth)
          continue
        }
      } else if (indentCols(l.text) >= 4) {
        const [b, next] = this.indentedCode(ls, i)
        add(b)
        i = next
        continue
      }
      const am = atxPattern.exec(l.text)
      if (am) {
        add(this.heading(l, am[1]!.length, am[2] ?? ''))
        i++
        continue
      }
      if (hrPattern.test(l.text)) {
        add(newBlock('rule', { start: l.start, end: lineEnd(l), contentStart: l.start, contentEnd: lineEnd(l), lines: [l.no, l.no] }))
        i++
        continue
      }
      if (quotePattern.test(l.text)) {
        const [b, next] = this.quote(ls, i, depth)
        add(b)
        i = next
        continue
      }
      if (listMarker(l.text)) {
        const [b, next] = this.list(ls, i, depth)
        add(b)
        i = next
        continue
      }
      if (this.tableStart(ls, i)) {
        const [b, next] = this.pipeTable(ls, i)
        add(b)
        i = next
        continue
      }
      const rm = refDefPattern.exec(l.text)
      if (rm && pend === null) {
        const label = normalizeLabel(rm[1]!)
        if (!this.refs.has(label)) {
          let href = rm[2]!
          if (href.startsWith('<')) href = href.slice(1, -1)
          const t = rm[3] ?? ''
          this.refs.set(label, { href, title: t.length >= 2 ? t.slice(1, -1) : '' })
        }
        i++
        continue
      }
      const [b, next] = this.paragraph(ls, i)
      add(b)
      i = next
    }
    dropPending()
    while (stack.length > 1) {
      const top = stack.pop()!
      if (top.flat) continue
      this.warn(Warn.UnclosedContainer, top.block.lines[0], `:::${top.name} is not closed`)
      if (ls.length) {
        const last = ls[ls.length - 1]!
        top.block.end = lineEnd(last)
        top.block.lines[1] = last.no
        top.block.contentEnd = lineEnd(last)
      }
    }
    return root.children ?? []
  }

  fenced(ls: SrcLine[], i: number, f: Fence): [Block, number] {
    const open = ls[i]!
    const b = newBlock('code', { start: open.start, lines: [open.no, open.no] })
    if (f.info !== '') b.name = fields(f.info)[0]
    const content: string[] = []
    let j = i + 1
    let closed = false
    for (; j < ls.length; j++) {
      if (isFenceClose(ls[j]!.text, f)) {
        closed = true
        break
      }
      content.push(stripCols(ls[j]!, f.indent).text)
    }
    b.literal = content.join('\n')
    b.contentStart = i + 1 < ls.length ? ls[i + 1]!.start : lineEnd(open)
    if (closed) {
      b.end = lineEnd(ls[j]!)
      b.lines[1] = ls[j]!.no
      b.contentEnd = ls[j]!.start
      if (b.contentEnd > b.contentStart) b.contentEnd--
      return [b, j + 1]
    }
    const last = ls[ls.length - 1]!
    b.end = lineEnd(last)
    b.lines[1] = last.no
    b.contentEnd = lineEnd(last)
    return [b, ls.length]
  }

  mathBlock(ls: SrcLine[], i: number): [Block, number] {
    const open = ls[i]!
    const b = newBlock('math', { start: open.start, lines: [open.no, open.no] })
    const content: string[] = []
    let j = i + 1
    for (; j < ls.length; j++) {
      if (isMathFence(ls[j]!.text)) break
      content.push(ls[j]!.text)
    }
    b.literal = trimSpace(content.join('\n'))
    b.contentStart = i + 1 < ls.length ? ls[i + 1]!.start : lineEnd(open)
    if (j < ls.length) {
      b.end = lineEnd(ls[j]!)
      b.lines[1] = ls[j]!.no
      b.contentEnd = ls[j]!.start
      if (b.contentEnd > b.contentStart) b.contentEnd--
      return [b, j + 1]
    }
    const last = ls[ls.length - 1]!
    b.end = lineEnd(last)
    b.lines[1] = last.no
    b.contentEnd = lineEnd(last)
    return [b, ls.length]
  }

  indentedCode(ls: SrcLine[], i: number): [Block, number] {
    const content: string[] = []
    let j = i
    let last = i
    while (j < ls.length) {
      if (isBlank(ls[j]!.text)) {
        let k = j
        while (k < ls.length && isBlank(ls[k]!.text)) k++
        if (k < ls.length && indentCols(ls[k]!.text) >= 4) {
          for (; j < k; j++) content.push(stripCols(ls[j]!, 4).text)
          continue
        }
        break
      }
      if (indentCols(ls[j]!.text) < 4) break
      content.push(stripCols(ls[j]!, 4).text)
      last = j
      j++
    }
    const b = newBlock('code', {
      start: ls[i]!.start,
      end: lineEnd(ls[last]!),
      contentStart: ls[i]!.start,
      contentEnd: lineEnd(ls[last]!),
      lines: [ls[i]!.no, ls[last]!.no],
      literal: content.join('\n'),
      attrKind: 'indented',
    })
    return [b, last + 1]
  }

  heading(l: SrcLine, level: number, content: string): Block {
    const b = newBlock('heading', { level, start: l.start, end: lineEnd(l), lines: [l.no, l.no] })
    const st = blockState(b)
    st.textLine = l.no
    content = content.replace(atxClosePattern, '')
    if (content.replace(/^#+|#+$/g, '') === '' && content.startsWith('#')) content = ''
    content = trimSpace(content)
    let offset = l.text.indexOf(content)
    if (content === '') offset = l.text.length
    if (this.dialect >= 2 && content.endsWith('}')) {
      for (let k = content.lastIndexOf('{'); k >= 0; k = k > 0 ? content.lastIndexOf('{', k - 1) : -1) {
        if (k > 0 && content[k - 1] !== ' ' && content[k - 1] !== '\t') continue
        const items = parseAttrList(content.slice(k))
        if (items) {
          b.rawAttrs = items
          b.attrKind = 'heading'
          b.attrStart = l.start + offset + k
          b.attrEnd = l.start + offset + content.length
          content = content.slice(0, k).replace(/[ \t]+$/, '')
        }
        break
      }
    }
    st.text = content
    b.contentStart = l.start + offset
    b.contentEnd = b.contentStart + content.length
    if (offset < l.text.length) st.segments = [[l.start + offset, l.start + offset + content.length]]
    return b
  }

  quote(ls: SrcLine[], i: number, depth: number): [Block, number] {
    const inner: SrcLine[] = []
    let j = i
    let lastText = false
    while (j < ls.length) {
      const l = ls[j]!
      if (quotePattern.test(l.text)) {
        let k = l.text.indexOf('>') + 1
        if (k < l.text.length && (l.text[k] === ' ' || l.text[k] === '\t')) k++
        const stripped = { text: l.text.slice(k), start: l.start + k, no: l.no }
        inner.push(stripped)
        lastText = !isBlank(stripped.text)
        j++
        continue
      }
      if (lastText && !isBlank(l.text) && !this.startsBlock(ls, j)) {
        inner.push(l)
        j++
        continue
      }
      break
    }
    const b = newBlock('quote', { start: ls[i]!.start, end: lineEnd(ls[j - 1]!), lines: [ls[i]!.no, ls[j - 1]!.no] })
    b.contentStart = inner[0]!.start
    b.contentEnd = lineEnd(inner[inner.length - 1]!)
    if (depth >= this.depthLimit) {
      this.warn(Warn.DepthLimit, ls[i]!.no, `quotes nest deeper than ${this.depthLimit}`)
      b.children = [this.flatParagraph(inner)]
    } else {
      b.children = this.parseLines(inner, depth + 1)
    }
    return [b, j]
  }

  flatParagraph(ls: SrcLine[]): Block {
    const last = ls[ls.length - 1]!
    const b = newBlock('paragraph', { start: ls[0]!.start, end: lineEnd(last), contentStart: ls[0]!.start, contentEnd: lineEnd(last), lines: [ls[0]!.no, last.no] })
    const st = blockState(b)
    st.text = escapeInline(ls.map((l) => l.text).join('\n'))
    st.textLine = ls[0]!.no
    return b
  }

  list(ls: SrcLine[], i: number, depth: number): [Block, number] {
    const first = listMarker(ls[i]!.text)!
    const b = newBlock('list', { start: ls[i]!.start, lines: [ls[i]!.no, ls[i]!.no], contentStart: ls[i]!.start, list: {} })
    if (first.ordered) {
      b.list!.ordered = true
      b.list!.start = first.num
    }
    let end = i
    for (;;) {
      const mark = listMarker(ls[i]!.text)!
      let itemLines: SrcLine[] = [afterMarker(ls[i]!, mark)]
      if (mark.empty) itemLines[0] = { text: '', start: lineEnd(ls[i]!), no: ls[i]!.no }
      let lastBlank = mark.empty
      let lastLine = i
      let j = i + 1
      while (j < ls.length) {
        const t = ls[j]!.text
        if (isBlank(t)) {
          let k = j
          while (k < ls.length && isBlank(ls[k]!.text)) k++
          if (k < ls.length && indentCols(ls[k]!.text) >= mark.width && !(mark.empty && j === i + 1)) {
            for (; j < k; j++) itemLines.push({ text: '', start: ls[j]!.start, no: ls[j]!.no })
            lastBlank = true
            continue
          }
          break
        }
        if (indentCols(t) >= mark.width) {
          itemLines.push(stripCols(ls[j]!, mark.width))
          lastBlank = false
          lastLine = j
          j++
          continue
        }
        if (listMarker(t)) break
        if (!lastBlank && !this.startsBlock(ls, j) && !(mark.empty && j === i + 1)) {
          itemLines.push(ls[j]!)
          lastLine = j
          j++
          continue
        }
        break
      }
      const item = newBlock('listItem', { start: ls[i]!.start, end: lineEnd(ls[lastLine]!), lines: [ls[i]!.no, ls[lastLine]!.no] })
      item.contentStart = itemLines[0]!.start
      item.contentEnd = item.end
      while (itemLines.length && isBlank(itemLines[itemLines.length - 1]!.text)) itemLines.pop()
      if (itemLines.length) {
        const tm = taskPattern.exec(itemLines[0]!.text)
        if (tm && !(itemLines.length === 1 && isBlank(itemLines[0]!.text.slice(tm[0].length)))) {
          item.task = tm[1] === ' ' ? 'open' : 'done'
          itemLines[0] = { text: itemLines[0]!.text.slice(tm[0].length), start: itemLines[0]!.start + tm[0].length, no: itemLines[0]!.no }
        }
      }
      if (depth >= this.depthLimit && itemLines.length) {
        this.warn(Warn.DepthLimit, ls[i]!.no, `lists nest deeper than ${this.depthLimit}`)
        item.children = [this.flatParagraph(itemLines)]
      } else if (itemLines.length) {
        item.children = this.parseLines(itemLines, depth + 1)
      }
      ;(b.children ??= []).push(item)
      end = lastLine
      let k = j
      while (k < ls.length && isBlank(ls[k]!.text)) k++
      if (k < ls.length && indentCols(ls[k]!.text) < first.width) {
        const next = listMarker(ls[k]!.text)
        if (next && sameList(first, next) && !hrPattern.test(ls[k]!.text)) {
          if (k > j) b.list!.loose = true
          i = k
          continue
        }
      }
      break
    }
    b.end = lineEnd(ls[end]!)
    b.lines[1] = ls[end]!.no
    b.contentEnd = b.end
    return [b, end + 1]
  }

  paragraph(ls: SrcLine[], i: number): [Block, number] {
    const lines = [ls[i]!]
    let j = i + 1
    let level = 0
    while (j < ls.length) {
      const t = ls[j]!.text
      if (isBlank(t)) break
      const sm = setextPattern.exec(t)
      if (sm) {
        level = sm[1]![0] === '-' ? 2 : 1
        break
      }
      if (this.startsBlock(ls, j)) break
      lines.push(ls[j]!)
      j++
    }
    const last = lines[lines.length - 1]!
    const b = newBlock('paragraph', { start: ls[i]!.start, end: lineEnd(last), lines: [ls[i]!.no, last.no], contentStart: ls[i]!.start, contentEnd: lineEnd(last) })
    const st = blockState(b)
    st.textLine = ls[i]!.no
    const joined = this.joinText(lines)
    st.text = joined.text
    st.segments = joined.segments
    if (level > 0) {
      b.kind = 'heading'
      b.level = level
      b.end = lineEnd(ls[j]!)
      b.lines[1] = ls[j]!.no
      j++
    }
    return [b, j]
  }

  joinText(lines: SrcLine[]): { text: string; segments: [number, number][] } {
    const parts = lines.map((l) => (this.dialect >= 2 ? l.text.replace(/ +$/, '') : l.text.replace(/^[ \t]+|[ \t]+$/g, '')))
    return { text: parts.join('\n'), segments: lines.map((l) => [l.start, lineEnd(l)] as [number, number]) }
  }

  pipeTable(ls: SrcLine[], i: number): [Block, number] {
    const aligns = isTableDelimiter(ls[i + 1]!.text)!
    let cols = aligns.length
    const b = newBlock('table', { start: ls[i]!.start, lines: [ls[i]!.no, ls[i]!.no], contentStart: ls[i]!.start, table: { columns: cols, headerRows: 1, form: 'gfm' } })
    let rowLines = [ls[i]!]
    let j = i + 2
    while (j < ls.length && !isBlank(ls[j]!.text) && !this.startsBlock(ls, j)) {
      rowLines.push(ls[j]!)
      j++
    }
    const limits = schema().limits
    if (rowLines.length > limits.tableRows) {
      this.warn(Warn.TableLimit, ls[i]!.no, `table has more than ${limits.tableRows} rows; the rest are ignored`)
      rowLines = rowLines.slice(0, limits.tableRows)
    }
    if (cols > limits.tableColumns) {
      this.warn(Warn.TableLimit, ls[i]!.no, `table has more than ${limits.tableColumns} columns; the rest are ignored`)
      cols = limits.tableColumns
      b.table!.columns = cols
    }
    rowLines.forEach((l, r) => {
      const row = newBlock('row', { start: l.start, end: lineEnd(l), contentStart: l.start, contentEnd: lineEnd(l), lines: [l.no, l.no], children: [] })
      const cells = splitTableRow(l.text, this.dialect >= 2)
      for (let c = 0; c < cols; c++) {
        const cell = newBlock('cell', { start: l.start, end: lineEnd(l), contentStart: l.start, contentEnd: lineEnd(l), lines: [l.no, l.no], cell: {} })
        const st = blockState(cell)
        st.textLine = l.no
        st.text = c < cells.length ? cells[c]! : ''
        if (aligns[c]) cell.attrs = { align: aligns[c]! }
        if (r === 0) cell.cell!.header = true
        row.children!.push(cell)
      }
      if (r === 0) row.attrs = { header: true }
      ;(b.children ??= []).push(row)
    })
    let last = rowLines[rowLines.length - 1]!
    if (rowLines.length === 1) last = ls[i + 1]!
    b.end = lineEnd(last)
    b.lines[1] = last.no
    b.contentEnd = lineEnd(last)
    if (j > i + 2 && rowLines.length > 1) {
      const lastRow = ls[j - 1]!
      b.end = lineEnd(lastRow)
      b.lines[1] = lastRow.no
      b.contentEnd = lineEnd(lastRow)
    }
    return [b, j]
  }

  footnote(ls: SrcLine[], i: number, depth: number): number {
    const l = ls[i]!
    const m = footnoteDefPat.exec(l.text)!
    const id = m[1]!
    let first: SrcLine = { text: l.text.slice(m[0].length), start: l.start + m[0].length, no: l.no }
    const note: Footnote & { order: number } = { id, line: l.no, order: 0 }
    if (first.text.startsWith('{')) {
      const end = attrListEnd(first.text, 0)
      if (end > 0 && (end === first.text.length || first.text[end] === ' ' || first.text[end] === '\t')) {
        const items = parseAttrList(first.text.slice(0, end))
        if (items) {
          const v = new Validation(l.no)
          const { props } = v.validateItems(items, 'footnote')
          this.warnings.push(...v.warnings)
          if (props.note === 'end') note.endnote = true
          const rest = first.text.slice(end).replace(/^[ \t]+/, '')
          first = { text: rest, start: first.start + first.text.length - rest.length, no: first.no }
        }
      }
    }
    const lines = [first]
    let j = i + 1
    while (j < ls.length) {
      const t = ls[j]!.text
      if (isBlank(t)) {
        let k = j
        while (k < ls.length && isBlank(ls[k]!.text)) k++
        if (k < ls.length && indentCols(ls[k]!.text) >= 2) {
          for (; j < k; j++) lines.push({ text: '', start: ls[j]!.start, no: ls[j]!.no })
          continue
        }
        break
      }
      if (indentCols(t) >= 2) {
        lines.push(stripCols(ls[j]!, Math.min(indentCols(t), 4)))
        j++
        continue
      }
      break
    }
    if (this.notes.has(id)) {
      this.warn(Warn.DuplicateNote, l.no, `footnote [^${id}] is defined more than once`)
      return j
    }
    if (depth < this.depthLimit) note.blocks = this.parseLines(lines, depth + 1)
    this.noteCount++
    note.order = this.noteCount
    this.notes.set(id, note)
    return j
  }

  // ---- finishing pass ----

  sortedNotes(): (Footnote & { order: number })[] {
    return [...this.notes.values()].sort((a, b) => a.order - b.order)
  }

  finishAll(doc: Document) {
    this.finishBlocks(doc.blocks, null)
    const notes = this.sortedNotes()
    for (const note of notes) this.finishBlocks(note.blocks ?? [], null)
    let ordinal = 0
    const assign = (blocks: Block[] | undefined) => {
      for (const b of blocks ?? []) {
        ordinal++
        b.ref = blockRef(ordinal, this.src.slice(b.start, b.end))
        if (b.lines[1] < b.lines[0]) b.lines[1] = b.lines[0]
        assign(b.children)
      }
    }
    assign(doc.blocks)
    for (const note of notes) assign(note.blocks)
    const anchors = new Numberer(this, doc).run(notes)
    if (anchors) doc.anchors = anchors
    this.layoutSlots(doc)
    resolveDirs(doc.blocks, '', '', this.direction)
    for (const note of notes) resolveDirs(note.blocks ?? [], '', '', this.direction)
    if (this.notes.size) {
      const out: Record<string, Footnote> = {}
      for (const [id, note] of this.notes) {
        const { order: _order, ...rest } = note
        void _order
        out[id] = rest
      }
      doc.footnotes = out
    }
    doc.warnings = this.warnings
  }

  finishBlocks(blocks: Block[] | undefined, parent: Block | null) {
    for (const b of blocks ?? []) this.finishBlock(b, parent)
  }

  finishBlock(b: Block, parent: Block | null) {
    const line = b.lines[0]
    const st = blockState(b)
    if (!st.textLine) st.textLine = line
    if (b.kind === 'paragraph' || b.kind === 'heading') {
      b.inlines = this.inlines(st.text ?? '', st.textLine)
      if (b.kind === 'paragraph' && b.inlines.length === 1 && b.inlines[0]!.kind === 'image') {
        const img = b.inlines[0]!
        b.kind = 'image'
        b.image = { src: img.href ?? '' }
        if (img.text) b.image.alt = img.text
        if (img.arg) b.image.title = img.arg
        delete b.inlines
        const v = new Validation(line)
        let { id, style, props } = v.validateItems(b.rawAttrs ?? [], 'image')
        this.warnings.push(...v.warnings)
        Object.assign(props, img.attrs ?? {})
        if (img.style) style = img.style
        if (typeof props.id === 'string') {
          id = props.id
          delete props.id
        }
        setIdStyle(b, id, style)
        const attrs = nonEmpty(props)
        if (attrs) b.attrs = attrs
        return
      }
    } else if (b.kind === 'cell' && b.cell && !b.name) {
      b.inlines = this.inlines(st.text ?? '', st.textLine)
    }
    if (b.kind === 'table' && b.name === 'table') this.finishTableContainer(b)
    const context = contextFor(b, parent)
    if (b.rawAttrs?.length) {
      const v = new Validation(line)
      const { id, style, props } = v.validateItems(b.rawAttrs, context)
      this.warnings.push(...v.warnings)
      setIdStyle(b, id, style)
      if (Object.keys(props).length) b.attrs = Object.assign(b.attrs ?? {}, props)
    }
    if (b.kind === 'list') this.listAttrs(b)
    for (const child of b.children ?? []) this.finishBlock(child, b)
    if (b.kind === 'table' && b.table?.form === 'blocks') this.tableColumns(b)
  }

  listAttrs(b: Block) {
    const a = b.attrs
    if (!a) return
    if (typeof a.list === 'string') b.list!.formats = a.list.split(',')
    if (typeof a.marker === 'string') b.list!.markers = a.marker.split(',')
    if (typeof a.bullets === 'string') b.list!.bullets = a.bullets.split(',')
    if (typeof a.start === 'number') b.list!.start = a.start
    if (typeof a.continue === 'boolean') b.list!.continue = a.continue
  }

  finishTableContainer(b: Block) {
    let pipe: Block | null = null
    for (const child of b.children ?? []) {
      if (child.kind === 'table' && child.table?.form === 'gfm' && pipe === null) pipe = child
      else if (child.kind !== 'row') this.warn(Warn.Misplaced, child.lines[0], ':::table holds one pipe table or :::row blocks')
    }
    b.table = { headerRows: 1, columns: 0 }
    if (pipe) {
      b.table.form = 'pipe'
      b.table.columns = pipe.table!.columns
      b.children = pipe.children
      this.mergeCells(b)
    } else {
      b.table.form = 'blocks'
      b.table.headerRows = 0
      b.children = (b.children ?? []).filter((c) => c.kind === 'row')
    }
  }

  mergeCells(b: Block) {
    const origin = new Map<Block, { r: number; c: number }>()
    const rows = b.children ?? []
    const owner: (Block | null)[][] = rows.map((row) => (row.children ?? []).map(() => null))
    rows.forEach((row, r) => {
      ;(row.children ?? []).forEach((cell, c) => {
        const st = blockState(cell)
        let text = trimSpace(st.text ?? '')
        if (text.startsWith('{')) {
          const end = attrListEnd(text, 0)
          if (end > 0 && (end === text.length || text[end] === ' ' || text[end] === '\t')) {
            const items = parseAttrList(text.slice(0, end))
            if (items) {
              cell.rawAttrs = items
              text = text.slice(end).replace(/^[ \t]+/, '')
              st.text = text
            }
          }
        }
        const bad = (msg: string) => {
          this.warn(Warn.BadMerge, cell.lines[0], msg)
          owner[r]![c] = cell
          origin.set(cell, { r, c })
        }
        const cover = (o: Block) => {
          owner[r]![c] = o
          cell.cell!.covered = true
          st.text = ''
        }
        if (text === '<') {
          const o = c > 0 ? owner[r]![c - 1] : null
          if (!o) return bad('cell merge < has no cell before it')
          const op = origin.get(o)!
          if (op.r === r) {
            o.cell!.colSpan = Math.max(o.cell!.colSpan ?? 0, 1) + 1
            cover(o)
          } else if (op.c + Math.max(o.cell!.colSpan ?? 0, 1) - 1 >= c) {
            cover(o)
          } else bad('cell merge < does not form a rectangle')
        } else if (text === '^') {
          const o = r > 0 && c < owner[r - 1]!.length ? owner[r - 1]![c] : null
          if (!o) return bad('cell merge ^ has no cell above it')
          const op = origin.get(o)!
          if (op.c === c) {
            o.cell!.rowSpan = r - op.r + 1
            cover(o)
          } else if (c > 0 && owner[r]![c - 1] === o) {
            cover(o)
          } else bad('cell merge ^ does not form a rectangle')
        } else {
          owner[r]![c] = cell
          origin.set(cell, { r, c })
        }
      })
    })
    for (const [cell, at] of origin) {
      const cs = Math.max(cell.cell!.colSpan ?? 0, 1)
      const rs = Math.max(cell.cell!.rowSpan ?? 0, 1)
      if (cs === 1 && rs === 1) continue
      let ok = true
      for (let r = at.r; r < at.r + rs && ok; r++) {
        for (let c = at.c; c < at.c + cs; c++) {
          if (r >= owner.length || c >= owner[r]!.length || owner[r]![c] !== cell) {
            ok = false
            break
          }
        }
      }
      if (!ok) this.warn(Warn.BadMerge, cell.lines[0], 'merged cell is not rectangular')
    }
    for (const row of rows) for (const cell of row.children ?? []) if (cell.cell?.covered) delete cell.attrs
  }

  tableColumns(b: Block) {
    const occupied = new Set<string>()
    let cols = 0
    ;(b.children ?? []).forEach((row, r) => {
      let c = 0
      const cells: Block[] = []
      for (const cell of row.children ?? []) {
        if (cell.kind !== 'cell') {
          this.warn(Warn.Misplaced, cell.lines[0], ':::row holds :::cell blocks')
          continue
        }
        cells.push(cell)
        while (occupied.has(`${r},${c}`)) c++
        cell.cell ??= {}
        let cs = 1
        let rs = 1
        if (typeof cell.attrs?.colspan === 'number') {
          cs = cell.attrs.colspan
          cell.cell.colSpan = cs
          delete cell.attrs.colspan
        }
        if (typeof cell.attrs?.rowspan === 'number') {
          rs = cell.attrs.rowspan
          cell.cell.rowSpan = rs
          delete cell.attrs.rowspan
        }
        if (cell.cell.colSpan === 1) delete cell.cell.colSpan
        if (cell.cell.rowSpan === 1) delete cell.cell.rowSpan
        if (cell.attrs && Object.keys(cell.attrs).length === 0) delete cell.attrs
        for (let dr = 0; dr < rs; dr++) for (let dc = 0; dc < cs; dc++) occupied.add(`${r + dr},${c + dc}`)
        c += cs
      }
      row.children = cells
      if (row.attrs?.header === true) {
        b.table!.headerRows++
        for (const cell of cells) cell.cell!.header = true
      }
      if (c > cols) cols = c
    })
    b.table!.columns = cols
  }

  layoutSlots(doc: Document) {
    for (const bands of [doc.layout.headers, doc.layout.footers]) {
      if (!bands) continue
      for (const name of Object.keys(bands).sort()) {
        const band: Band = bands[name]!
        for (const slot of [band.start, band.center, band.end] as (Slot | undefined)[]) {
          if (!slot) continue
          if (slot.text) slot.inlines = this.inlines(slot.text, 0)
          if (slot.blocks) {
            const sub = new Parser(slot.blocks, 2, this.layout, this.direction)
            sub.refs = this.refs
            slot.children = sub.parseLines(splitLines(slot.blocks), 1)
            sub.finishBlocks(slot.children, null)
            resolveDirs(slot.children, '', '', this.direction)
            this.warnings.push(...sub.warnings)
          }
        }
      }
    }
  }

  inlines(s: string, line: number): Inline[] {
    return new InlineParser(this, line).parse(s, 0)
  }
}

function setIdStyle(b: Block, id: string, style: string) {
  if (id) b.id = id
  else delete b.id
  if (style) b.style = style
  else delete b.style
}

// ---- inline parsing ----

export const footnoteRefPat = /^\[\^([^\]\t\n\f\r ]{1,64})\]/
export const autolinkPat = /^<([A-Za-z][A-Za-z0-9+.-]{1,31}:[^ \t\n<>]*)>/
const emailLinkPat = /^<([A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*)>/
const bareURLPat = /^https?:\/\/[^ \t\n<]+/
export const fieldTokenPat = /^\{(page|pages|sectionpages|title|date|date:iso|date:long|date:dv|check|checked|datefield|br|tab)\}/
export const blankTokenPat = /^\{blank:([^}\t\n ]{1,16})\}/
export const selectTokenPat = /^\{select:"((?:[^"\\\n]|\\.){1,500})"\}/
export const pagerefPat = /^\{pageref:([\p{L}\p{N}_-]{1,64})\}/u

function textNode(s: string): Inline {
  return { kind: 'text', text: s }
}

function mergeText(nodes: Inline[]): Inline[] {
  const out: Inline[] = []
  for (const node of nodes) {
    const last = out[out.length - 1]
    if (node.kind === 'text' && last && last.kind === 'text') {
      out[out.length - 1] = textNode((last.text ?? '') + (node.text ?? ''))
      continue
    }
    if (node.kind === 'text' && !node.text) continue
    out.push(node)
  }
  return out
}

interface InlineScanCache {
  noCodeSpanFrom: Map<number, number> | null
  noCloserFrom: Map<string, number> | null
  noPairFrom: Map<string, number> | null
  noDisplayMathFrom: number
  noInlineMathUntil: number
  bracketMatchFrom: number
  bracketMatches: Map<number, number> | null
}

function createScanCache(len: number): InlineScanCache {
  return {
    noCodeSpanFrom: null,
    noCloserFrom: null,
    noPairFrom: null,
    noDisplayMathFrom: len + 1,
    noInlineMathUntil: -1,
    bracketMatchFrom: len + 1,
    bracketMatches: null,
  }
}

/** [contentStart, contentEnd, end] of the code span at s[i] == '`'; starts are -1 when unclosed. */
export function codeSpanEnd(s: string, i: number, cache?: InlineScanCache): [number, number, number] {
  let n = 0
  while (i + n < s.length && s[i + n] === '`') n++
  const fail = cache?.noCodeSpanFrom?.get(n)
  if (fail !== undefined && i + n >= fail) return [-1, -1, i + n]
  let j = i + n
  while (j < s.length) {
    if (s[j] !== '`') {
      j++
      continue
    }
    let m = 0
    while (j + m < s.length && s[j + m] === '`') m++
    if (m === n) return [i + n, j, j + m]
    j += m
  }
  if (cache) (cache.noCodeSpanFrom ??= new Map()).set(n, i + n)
  return [-1, -1, i + n]
}

function runLength(s: string, i: number, c: string): number {
  let n = 0
  while (i + n < s.length && s[i + n] === c) n++
  return n
}

function trimURL(url: string): string {
  const count = (ch: string) => url.split(ch).length - 1
  while (url.length) {
    const last = url[url.length - 1]!
    if ('.,:;!?"\'*_~'.includes(last)) {
      url = url.slice(0, -1)
      continue
    }
    if (last === ')' && count('(') < count(')')) {
      url = url.slice(0, -1)
      continue
    }
    break
  }
  return url
}

function bracketEnd(s: string, i: number, cache?: InlineScanCache): number {
  if (cache && i >= cache.bracketMatchFrom) return cache.bracketMatches?.get(i) ?? -1
  let depth = 0
  let skippedCodeSpan = false
  for (let j = i; j < s.length; j++) {
    const c = s[j]
    if (c === '\\') j++
    else if (c === '`') {
      const span = codeSpanEnd(s, j, cache)
      if (span[0] >= 0) skippedCodeSpan = true
      j = span[2] - 1
    } else if (c === '[') depth++
    else if (c === ']') {
      depth--
      if (depth === 0) return j
    }
  }
  if (cache && !skippedCodeSpan) {
    // One linear stack pass indexes every remaining matched [...] pair in O(L).
    const stack: number[] = []
    let matches: Map<number, number> | null = null
    for (let j = i; j < s.length; j++) {
      const c = s[j]
      if (c === '\\') j++
      else if (c === '`') j = codeSpanEnd(s, j, cache)[2] - 1
      else if (c === '[') stack.push(j)
      else if (c === ']' && stack.length > 0) {
        const openPos = stack.pop()!
        ;(matches ??= new Map()).set(openPos, j)
      }
    }
    cache.bracketMatchFrom = i
    cache.bracketMatches = matches
  }
  return -1
}

export function unescapeText(s: string): string {
  if (!s.includes('\\')) return s
  let out = ''
  for (let i = 0; i < s.length; i++) {
    if (s[i] === '\\' && i + 1 < s.length && isASCIIPunct(s[i + 1])) i++
    out += s[i]
  }
  return out
}

/** Parses "(dest "title")" at s[i] == '('. Returns [href, title, end] or null. */
export function destination(s: string, i: number): [string, string, number] | null {
  let j = i + 1
  const skip = () => {
    while (j < s.length && isSpaceChar(s[j])) j++
  }
  skip()
  let href: string
  let title = ''
  if (j < s.length && s[j] === '<') {
    let k = j + 1
    while (k < s.length && s[k] !== '>' && s[k] !== '\n') k++
    if (k >= s.length || s[k] !== '>') return null
    href = s.slice(j + 1, k)
    j = k + 1
  } else {
    let k = j
    let parens = 0
    while (k < s.length) {
      const ch = s[k]
      if (isSpaceChar(ch)) break
      if (ch === '\\' && k + 1 < s.length) {
        k += 2
        continue
      }
      if (ch === '(') parens++
      else if (ch === ')') {
        if (parens === 0) break
        parens--
      }
      k++
    }
    href = s.slice(j, k)
    j = k
  }
  skip()
  if (j < s.length && (s[j] === '"' || s[j] === "'" || s[j] === '(')) {
    const closeCh = s[j] === '(' ? ')' : s[j]!
    const k = s.indexOf(closeCh, j + 1)
    if (k < 0) return null
    title = s.slice(j + 1, k)
    j = k + 1
    skip()
  }
  if (j >= s.length || s[j] !== ')') return null
  return [unescapeText(href), unescapeText(title), j + 1]
}

class InlineParser {
  p: Parser
  line: number

  constructor(p: Parser, line: number) {
    this.p = p
    this.line = line
  }

  parse(s: string, depth: number): Inline[] {
    const out: Inline[] = []
    let text = ''
    const flush = () => {
      if (text) {
        out.push(textNode(text))
        text = ''
      }
    }
    const emit = (node: Inline) => {
      flush()
      out.push(node)
    }
    const d2 = this.p.dialect >= 2
    const nested = depth < schema().limits.inlineDepth
    const cache = createScanCache(s.length)
    let i = 0
    while (i < s.length) {
      const c = s[i]!
      if (c === '\\') {
        if (s[i + 1] === '\n') {
          emit({ kind: 'break' })
          i += 2
          continue
        }
        if (i + 1 < s.length && isASCIIPunct(s[i + 1])) {
          text += s[i + 1]
          i += 2
          continue
        }
        text += c
        i++
      } else if (c === '\n') {
        emit({ kind: 'break' })
        i++
      } else if (c === '\t' && d2) {
        emit({ kind: 'tab' })
        i++
      } else if (c === '`') {
        const [start, stop, end] = codeSpanEnd(s, i, cache)
        if (start < 0) {
          text += s.slice(i, end)
          i = end
          continue
        }
        let content = s.slice(start, stop).replace(/\n/g, ' ')
        if (content.length >= 2 && content[0] === ' ' && content[content.length - 1] === ' ' && content.replace(/^ +| +$/g, '') !== '') content = content.slice(1, -1)
        emit({ kind: 'code', text: content })
        i = end
      } else if (c === '$' && d2) {
        const r = this.math(s, i, cache)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        text += c
        i++
      } else if (c === '!' && s[i + 1] === '[' && nested) {
        const r = this.bracket(s, i, true, depth, cache)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        text += c
        i++
      } else if (c === '[' && nested) {
        const r = this.bracket(s, i, false, depth, cache)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        text += c
        i++
      } else if (c === '<') {
        const rest = s.slice(i)
        let m = autolinkPat.exec(rest)
        if (m) {
          emit({ kind: 'link', href: m[1], children: [textNode(m[1]!)] })
          i += m[0].length
          continue
        }
        m = emailLinkPat.exec(rest)
        if (m) {
          emit({ kind: 'link', href: 'mailto:' + m[1], children: [textNode(m[1]!)] })
          i += m[0].length
          continue
        }
        text += c
        i++
      } else if (c === '{' && d2) {
        const r = this.token(s, i)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        text += c
        i++
      } else if ((c === '*' || c === '_') && nested) {
        const r = this.emphasis(s, i, depth, cache)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        const n = runLength(s, i, c)
        text += s.slice(i, i + n)
        i += n
      } else if ((c === '~' || c === '=') && nested) {
        const r = this.pair(s, i, c, depth, cache)
        if (r) {
          emit(r[0])
          i = r[1]
          continue
        }
        const n = runLength(s, i, c)
        text += s.slice(i, i + n)
        i += n
      } else if (c === 'h' && !(i > 0 && isASCIIAlnum(s[i - 1]))) {
        const m = bareURLPat.exec(s.slice(i))
        if (m) {
          const url = trimURL(m[0])
          if (url.length > url.indexOf('://') + 3) {
            emit({ kind: 'link', href: url, children: [textNode(url)] })
            i += url.length
            continue
          }
        }
        text += c
        i++
      } else {
        text += c
        i++
      }
    }
    flush()
    return mergeText(out)
  }

  math(s: string, i: number, cache?: InlineScanCache): [Inline, number] | null {
    if (s[i + 1] === '$') {
      if (cache && i + 2 >= cache.noDisplayMathFrom) return null
      const found = s.indexOf('$$', i + 2)
      if (found < 0) {
        if (cache) cache.noDisplayMathFrom = i + 2
        return null
      }
      const end = found - (i + 2)
      if (end <= 0) return null
      const content = trimSpace(s.slice(i + 2, found))
      if (content === '') return null
      return [{ kind: 'math', text: content, field: 'display' }, found + 2]
    }
    if (i + 1 >= s.length || isSpaceChar(s[i + 1])) return null
    if (cache && i < cache.noInlineMathUntil) return null
    for (let j = i + 1; j < s.length; j++) {
      const ch = s[j]
      if (ch === '\\') j++
      else if (ch === '\n') {
        if (cache) cache.noInlineMathUntil = j
        return null
      } else if (ch === '$') {
        const next = s[j + 1]
        if (!isSpaceChar(s[j - 1]) && !(next !== undefined && next >= '0' && next <= '9')) return [{ kind: 'math', text: s.slice(i + 1, j) }, j + 1]
      }
    }
    if (cache) cache.noInlineMathUntil = s.length
    return null
  }

  bracket(s: string, i: number, image: boolean, depth: number, cache?: InlineScanCache): [Inline, number] | null {
    const open = image ? i + 1 : i
    const d2 = this.p.dialect >= 2
    if (!image && d2) {
      const m = footnoteRefPat.exec(s.slice(open))
      if (m) return [{ kind: 'footnoteRef', arg: m[1] }, open + m[0].length]
    }
    const closeAt = bracketEnd(s, open, cache)
    if (closeAt < 0) return null
    const label = s.slice(open + 1, closeAt)
    const after = closeAt + 1
    let href = ''
    let title = ''
    let end = -1
    if (s[after] === '(') {
      const d = destination(s, after)
      if (d) [href, title, end] = d
    } else if (s[after] === '[') {
      const k = s.indexOf(']', after + 1)
      if (k >= 0) {
        let key = s.slice(after + 1, k)
        if (key === '') key = label
        const def = this.p.refs.get(normalizeLabel(key))
        if (def) {
          href = def.href
          title = def.title
          end = k + 1
        }
      }
      if (end < 0) return null
    } else if (!image && d2 && s[after] === '{') {
      const e = attrListEnd(s, after)
      if (e > 0) {
        const items = parseAttrList(s.slice(after, e))
        if (items) {
          const v = new Validation(this.line)
          const { id, style, props } = v.validateItems(items, 'span')
          this.p.warnings.push(...v.warnings)
          if (id) props.id = id
          const node: Inline = { kind: 'span', children: this.parse(label, depth + 1) }
          if (style) node.style = style
          const attrs = nonEmpty(props)
          if (attrs) node.attrs = attrs
          return [node, e]
        }
      }
    }
    if (end < 0) {
      if (!image && label.includes('@')) {
        const raw = s.slice(open, closeAt + 1)
        const groups = parseCitations(raw)
        if (groups.length === 1 && groups[0]!.start === 0 && groups[0]!.end === raw.length) {
          const keys = groups[0]!.items.map((item) => item.key).join(',')
          return [{ kind: 'citation', text: groups[0]!.raw, arg: keys }, after]
        }
      }
      const def = this.p.refs.get(normalizeLabel(label))
      if (def && label !== '') {
        href = def.href
        title = def.title
        end = after
      } else return null
    }
    if (image) {
      const node: Inline = { kind: 'image', href, text: plainText(this.parse(label, depth + 1)) }
      if (title) node.arg = title
      if (d2 && s[end] === '{') {
        const e = attrListEnd(s, end)
        if (e > 0) {
          const items = parseAttrList(s.slice(end, e))
          if (items) {
            const v = new Validation(this.line)
            const { id, style, props } = v.validateItems(items, 'inlineImage')
            this.p.warnings.push(...v.warnings)
            if (id) props.id = id
            if (style) node.style = style
            const attrs = nonEmpty(props)
            if (attrs) node.attrs = attrs
            end = e
          }
        }
      }
      return [node, end]
    }
    const node: Inline = { kind: 'link', href, children: this.parse(label, depth + 1) }
    if (title) node.arg = title
    return [node, end]
  }

  token(s: string, i: number): [Inline, number] | null {
    const rest = s.slice(i)
    if (rest.startsWith('{{')) {
      const parsed = parseMergeToken(s, i, this.line)
      if (parsed) {
        this.p.warnings.push(...parsed.warnings)
        return [parsed.node, parsed.end]
      }
      return null
    }
    let m = fieldTokenPat.exec(rest)
    if (m) {
      const end = i + m[0].length
      switch (m[1]) {
        case 'br':
          return [{ kind: 'break' }, end]
        case 'tab':
          return [{ kind: 'tab' }, end]
        case 'check':
          return [{ kind: 'check' }, end]
        case 'checked':
          return [{ kind: 'check', attrs: { checked: true } }, end]
      }
      const [name, arg] = m[1]!.split(':') as [string, string | undefined]
      const node: Inline = { kind: 'field', field: name }
      if (arg) node.arg = arg
      return [node, end]
    }
    m = blankTokenPat.exec(rest)
    if (m) {
      const { value, problem } = canonicalValue(findSpec('image', 'width')!, m[1])
      if (problem && !problem.clamped) return null
      return [{ kind: 'blank', attrs: { width: value as string } }, i + m[0].length]
    }
    m = selectTokenPat.exec(rest)
    if (m) return [{ kind: 'select', arg: unescapeText(m[1]!) }, i + m[0].length]
    m = pagerefPat.exec(rest)
    if (m) return [{ kind: 'field', field: 'pageref', arg: m[1] }, i + m[0].length]
    return null
  }

  emphasis(s: string, i: number, depth: number, cache?: InlineScanCache): [Inline, number] | null {
    const c = s[i]!
    const r = runLength(s, i, c)
    if (c === '_' && alnumBefore(s, i)) return null
    for (const k of [3, 2, 1]) {
      if (r < k || i + k >= s.length || isSpaceChar(s[i + k])) continue
      if (r !== k && r !== 3) continue
      const closeAt = findCloser(s, i + k, c, k, cache)
      if (closeAt < 0) continue
      const children = this.parse(s.slice(i + k, closeAt), depth + 1)
      let node: Inline
      if (k === 3) node = { kind: 'strong', children: [{ kind: 'emph', children }] }
      else if (k === 2) node = { kind: 'strong', children }
      else node = { kind: 'emph', children }
      return [node, closeAt + k]
    }
    return null
  }

  pair(s: string, i: number, c: string, depth: number, cache?: InlineScanCache): [Inline, number] | null {
    if (runLength(s, i, c) !== 2 || i + 2 >= s.length || isSpaceChar(s[i + 2])) return null
    const fail = cache?.noPairFrom?.get(c)
    if (fail !== undefined && i + 2 >= fail) return null
    let j = i + 2
    let skippedCodeSpan = false
    while (j < s.length) {
      const ch = s[j]
      if (ch === '\\') {
        j += 2
        continue
      }
      if (ch === '`') {
        const span = codeSpanEnd(s, j, cache)
        if (span[0] >= 0) skippedCodeSpan = true
        j = span[2]
        continue
      }
      if (ch === c) {
        const r = runLength(s, j, c)
        if (r === 2 && j > i + 2 && !isSpaceChar(s[j - 1])) {
          return [{ kind: c === '=' ? 'highlight' : 'strike', children: this.parse(s.slice(i + 2, j), depth + 1) }, j + 2]
        }
        j += r
        continue
      }
      j++
    }
    if (cache && !skippedCodeSpan) (cache.noPairFrom ??= new Map()).set(c, i + 2)
    return null
  }
}

function findCloser(s: string, from: number, c: string, k: number, cache?: InlineScanCache): number {
  const key = c + k
  const fail = cache?.noCloserFrom?.get(key)
  if (fail !== undefined && from >= fail) return -1
  let j = from
  let skippedCodeSpan = false
  while (j < s.length) {
    const ch = s[j]
    if (ch === '\\') {
      j += 2
      continue
    }
    if (ch === '`') {
      const span = codeSpanEnd(s, j, cache)
      if (span[0] >= 0) skippedCodeSpan = true
      j = span[2]
      continue
    }
    if (ch !== c) {
      j++
      continue
    }
    const r = runLength(s, j, c)
    if (r === k || (r === 3 && k < 3)) {
      const cand = j + r - k
      const okBefore = cand > from && !isSpaceChar(s[cand - 1])
      const okAfter = c !== '_' || !alnumAt(s, j + r)
      if (okBefore && okAfter) return cand
    }
    j += r
  }
  if (cache && !skippedCodeSpan) (cache.noCloserFrom ??= new Map()).set(key, from)
  return -1
}

/** Visible text of inline nodes. */
export function plainText(nodes: Inline[] | undefined): string {
  let out = ''
  const walk = (list: Inline[] | undefined) => {
    for (const n of list ?? []) {
      switch (n.kind) {
        case 'text':
        case 'code':
        case 'math':
        case 'image':
        case 'citation':
          out += n.text ?? ''
          break
        case 'tab':
          out += '\t'
          break
        case 'break':
          out += '\n'
          break
        case 'field':
          if (n.field === 'merge' && n.arg) out += '{{' + n.arg + '}}'
          break
        case 'footnoteRef':
        case 'blank':
        case 'check':
        case 'select':
          break
        default:
          walk(n.children)
      }
    }
  }
  walk(nodes)
  return out
}
