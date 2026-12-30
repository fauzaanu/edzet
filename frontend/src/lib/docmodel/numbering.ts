import { builtin } from './schema'
import { blockState, plainText, type Document, type Parser } from './parse'
import { trimSpace } from './values'
import { Warn, type Anchor, type Block, type Footnote, type Inline } from './types'

/** Formats n in a numbering format; digits "arabic-indic" switches decimal digits. */
export function formatNumber(n: number, format: string, digits = ''): string {
  const b = builtin()
  switch (format) {
    case 'lower-alpha':
    case 'upper-alpha':
    case 'thaana': {
      const letters = b.alphabets[format] ?? []
      if (n < 1 || letters.length === 0) return String(n)
      const idx = (n - 1) % letters.length
      const reps = Math.trunc((n - 1) / letters.length) + 1
      return letters[idx]!.repeat(reps)
    }
    case 'lower-roman':
    case 'upper-roman': {
      if (n < 1 || n > 3999) return String(n)
      const r = roman(n)
      return format === 'lower-roman' ? r.toLowerCase() : r
    }
    case 'arabic-indic':
      return arabicIndic(String(n))
    case 'bullet':
      return ''
  }
  const s = String(n)
  return digits === 'arabic-indic' ? arabicIndic(s) : s
}

function arabicIndic(s: string): string {
  const digits = builtin().alphabets['arabic-indic'] ?? []
  let out = ''
  for (const ch of s) out += ch >= '0' && ch <= '9' ? digits[ch.charCodeAt(0) - 48] : ch
  return out
}

function roman(n: number): string {
  const values = [1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1]
  const symbols = ['M', 'CM', 'D', 'CD', 'C', 'XC', 'L', 'XL', 'X', 'IX', 'V', 'IV', 'I']
  let out = ''
  values.forEach((v, i) => {
    while (n >= v) {
      out += symbols[i]
      n -= v
    }
  })
  return out
}

/** Replaces %1..%9 with formatted counters. */
export function expandPattern(pattern: string, counters: number[], format: (level: number) => string, digits: string): string {
  let out = ''
  for (let i = 0; i < pattern.length; i++) {
    const next = pattern[i + 1]
    if (pattern[i] === '%' && next !== undefined && next >= '1' && next <= '9') {
      const k = next.charCodeAt(0) - 49
      out += formatNumber(counters[k] ?? 0, format(k + 1), digits)
      i++
      continue
    }
    out += pattern[i]
  }
  return out
}

interface ListDef {
  formats: string[]
  markers: string[]
  bullets: string[]
  explicit: boolean
}

interface ListCtx {
  def: ListDef
  level: number
  counters: number[]
}

/** Calls fn for every inline list in blocks, in document order. */
export function eachInlines(blocks: Block[] | undefined, fn: (nodes: Inline[]) => void) {
  for (const b of blocks ?? []) {
    if (b.image?.caption?.length) fn(b.image.caption)
    if (b.table?.caption?.length) fn(b.table.caption)
    if (b.inlines?.length) fn(b.inlines)
    eachInlines(b.children, fn)
  }
}

export class Numberer {
  p: Parser
  doc: Document
  digits = ''
  headings = [0, 0, 0, 0, 0, 0, 0, 0, 0]
  figures = 0
  tables = 0
  equations = 0
  lastCounters: number[] | null = null
  anchors: Record<string, Anchor> = {}
  footnotes = 0
  endnotes = 0

  constructor(p: Parser, doc: Document) {
    this.p = p
    this.doc = doc
  }

  get layout() {
    return this.doc.layout
  }

  run(notes: Footnote[]): Record<string, Anchor> | null {
    const d = this.layout.defaults?.digits
    if (typeof d === 'string') this.digits = d
    this.walk(this.doc.blocks, null)
    for (const note of notes) this.walk(note.blocks ?? [], null)
    const refs = (nodes: Inline[]) => {
      nodes.forEach((node, idx) => {
        if (node.kind === 'footnoteRef') {
          const note = this.p.notes.get(node.arg ?? '')
          if (!note) {
            this.p.warn(Warn.MissingNote, 0, `footnote [^${node.arg}] is not defined`)
            nodes[idx] = { kind: 'text', text: '[^' + node.arg + ']' }
            return
          }
          if (!note.label) {
            if (note.endnote) {
              this.endnotes++
              note.label = formatNumber(this.endnotes, this.layout.notes.endnoteFormat, this.digits)
            } else {
              this.footnotes++
              note.label = formatNumber(this.footnotes, this.layout.notes.footnoteFormat, this.digits)
            }
          }
          node.text = note.label
          return
        }
        if (node.children) refs(node.children)
      })
    }
    eachInlines(this.doc.blocks, refs)
    for (const note of notes) eachInlines(note.blocks, refs)
    const cross = (nodes: Inline[]) => {
      for (const node of nodes) {
        if (node.kind === 'link' && (node.href ?? '').startsWith('#')) {
          const id = node.href!.slice(1)
          const anchor = this.anchors[id]
          if (!anchor) this.p.warn(Warn.MissingAnchor, 0, `link target #${id} does not exist`)
          if (!node.children?.length) node.children = [{ kind: 'text', text: anchor?.label || id }]
        } else if (node.kind === 'field' && node.field === 'pageref') {
          if (!this.anchors[node.arg ?? '']) this.p.warn(Warn.MissingAnchor, 0, `page reference target ${node.arg} does not exist`)
        }
        if (node.children) cross(node.children)
      }
    }
    eachInlines(this.doc.blocks, cross)
    for (const note of notes) eachInlines(note.blocks, cross)
    return Object.keys(this.anchors).length ? this.anchors : null
  }

  anchor(id: string | undefined, a: Anchor, line: number) {
    if (!id) return
    if (Object.prototype.hasOwnProperty.call(this.anchors, id)) {
      this.p.warn(Warn.DuplicateID, line, `id #${id} is used more than once`)
      return
    }
    const out: Anchor = { kind: a.kind, ref: a.ref }
    if (a.label) out.label = a.label
    this.anchors[id] = out
  }

  captionLabel(kind: string, count: number): string {
    const pattern = this.layout.numbering.captions?.[kind] || builtin().captions[kind] || ''
    return pattern.split('{n}').join(formatNumber(count, 'decimal', this.digits))
  }

  walk(blocks: Block[] | undefined, ctx: ListCtx | null) {
    for (const b of blocks ?? []) {
      switch (b.kind) {
        case 'heading': {
          const h = this.layout.numbering.headings
          const level = b.level ?? 0
          if (h.enabled && level >= 1 && level <= 9) {
            this.headings[level - 1]!++
            for (let k = level; k < 9; k++) this.headings[k] = 0
            const pattern = h.levels?.[level - 1]
            if (pattern) {
              const format = h.format || 'decimal'
              b.number = expandPattern(pattern, this.headings, () => format, this.digits)
            }
          }
          const label = trimSpace(trimSpace(b.number ?? '') + ' ' + plainText(b.inlines))
          this.anchor(b.id, { kind: 'heading', label, ref: b.ref }, b.lines[0])
          break
        }
        case 'image': {
          let label = ''
          let caption = b.attrs?.caption
          if (typeof caption === 'string') {
            if (caption.includes('{n}')) {
              this.figures++
              label = this.captionLabel('figure', this.figures)
              b.number = label
              caption = caption.split('{n}').join(label)
            }
            const parsed = this.p.inlines(caption, b.lines[0])
            if (parsed.length) b.image!.caption = parsed
          }
          this.anchor(b.id, { kind: 'figure', label, ref: b.ref }, b.lines[0])
          break
        }
        case 'table': {
          let label = ''
          let caption = b.attrs?.caption
          if (typeof caption === 'string' && b.table) {
            if (caption.includes('{n}')) {
              this.tables++
              label = this.captionLabel('table', this.tables)
              b.number = label
              caption = caption.split('{n}').join(label)
            }
            const parsed = this.p.inlines(caption, b.lines[0])
            if (parsed.length) b.table.caption = parsed
          }
          const widths = b.attrs?.widths
          if (typeof widths === 'string' && b.table) b.table.widths = widths.split(',')
          const hr = b.attrs?.headerRows
          if (typeof hr === 'number' && b.table && b.table.form === 'pipe') {
            b.table.headerRows = hr
            ;(b.children ?? []).forEach((row, r) => {
              const header = r < hr
              if (header) row.attrs = { header: true }
              else delete row.attrs
              for (const cell of row.children ?? []) {
                if (header) cell.cell!.header = true
                else delete cell.cell!.header
              }
            })
          }
          this.anchor(b.id, { kind: 'table', label, ref: b.ref }, b.lines[0])
          break
        }
        case 'math': {
          let label = ''
          const numAttr = b.attrs?.number === true
          const explicitFalse = b.attrs?.number === false
          if ((b.id && !explicitFalse) || numAttr) {
            this.equations++
            b.number = this.captionLabel('equation', this.equations)
            label = 'Equation ' + formatNumber(this.equations, 'decimal', this.digits)
          }
          this.anchor(b.id, { kind: 'equation', label, ref: b.ref }, b.lines[0])
          break
        }
        case 'list':
          this.list(b, ctx)
          continue
        default:
          this.anchor(b.id, { kind: 'block', ref: b.ref }, b.lines[0])
      }
      this.spanAnchors(b.inlines, b)
      this.walk(b.children, ctx)
    }
  }

  spanAnchors(nodes: Inline[] | undefined, b: Block) {
    for (const node of nodes ?? []) {
      const id = node.attrs?.id
      if (typeof id === 'string' && (node.kind === 'span' || node.kind === 'image')) {
        this.anchor(id, { kind: node.kind === 'image' ? 'figure' : 'span', label: plainText(node.children), ref: b.ref }, b.lines[0])
      }
      this.spanAnchors(node.children, b)
    }
  }

  list(b: Block, ctx: ListCtx | null) {
    const list = b.list!
    let level = 1
    let counters: number[]
    let def: ListDef = { formats: [], markers: [], bullets: [], explicit: false }
    if (ctx) {
      level = ctx.level + 1
      counters = ctx.counters
      def = ctx.def
    } else {
      counters = [0, 0, 0, 0, 0, 0, 0, 0, 0]
    }
    if (list.formats?.length || list.markers?.length || list.bullets?.length) {
      const next: ListDef = { formats: list.formats ?? [], markers: list.markers ?? [], bullets: list.bullets ?? [], explicit: !!list.formats?.length }
      if (ctx && !list.formats?.length) {
        next.formats = ctx.def.formats
        next.explicit = ctx.def.explicit
      }
      def = next
    }
    if (level > 9) level = 9
    b.level = level
    const formatFor = (l: number): string => {
      if (def.explicit && def.formats.length) return def.formats[Math.min(l - 1, def.formats.length - 1)]!
      if (l === level) return list.ordered ? 'decimal' : 'bullet'
      return 'decimal'
    }
    let start = 1
    if (list.ordered || typeof b.attrs?.start === 'number') start = list.start ?? 0
    if (!ctx && list.continue && this.lastCounters) {
      for (let k = 0; k < counters.length; k++) counters[k] = this.lastCounters[k] ?? 0
    } else {
      counters[level - 1] = start - 1
    }
    for (let k = level; k < 9; k++) counters[k] = 0
    const format = formatFor(level)
    list.format = format
    for (const item of b.children ?? []) {
      counters[level - 1]!++
      for (let k = level; k < 9; k++) counters[k] = 0
      item.level = level
      if (format === 'bullet') {
        const bullets = def.bullets.length ? def.bullets : builtin().bullets
        item.number = bullets[(level - 1) % bullets.length]
      } else {
        let pattern = '%' + level + '.'
        if (level - 1 < def.markers.length) pattern = def.markers[level - 1]!
        else if (def.markers.length && def.explicit) pattern = def.markers[def.markers.length - 1]!
        item.number = expandPattern(pattern, counters, formatFor, this.digits)
      }
      this.anchor(item.id, { kind: 'block', label: item.number, ref: item.ref }, item.lines[0])
      this.walk(item.children, { def, level, counters })
    }
    if (!ctx && format !== 'bullet') this.lastCounters = [...counters]
    this.anchor(b.id, { kind: 'block', ref: b.ref }, b.lines[0])
  }
}

// ---- direction ----

/** Strong right-to-left letters (Thaana, Arabic, Hebrew, Syriac, N'Ko). */
export function isStrongRTL(r: number): boolean {
  return (
    (r >= 0x0780 && r <= 0x07bf) ||
    (r >= 0x0620 && r <= 0x064a) ||
    (r >= 0x066e && r <= 0x06d3) ||
    r === 0x06d5 ||
    (r >= 0x06ee && r <= 0x06ef) ||
    (r >= 0x06fa && r <= 0x06fc) ||
    r === 0x06ff ||
    (r >= 0x0750 && r <= 0x077f) ||
    (r >= 0x08a0 && r <= 0x08ff) ||
    (r >= 0xfb50 && r <= 0xfdff) ||
    (r >= 0xfe70 && r <= 0xfeff) ||
    (r >= 0x05d0 && r <= 0x05ea) ||
    (r >= 0x05ef && r <= 0x05f2) ||
    (r >= 0xfb1d && r <= 0xfb4f) ||
    (r >= 0x0710 && r <= 0x072f) ||
    (r >= 0x074d && r <= 0x074f) ||
    (r >= 0x07ca && r <= 0x07ea)
  )
}

export function isThaana(r: number): boolean {
  return r >= 0x0780 && r <= 0x07bf
}

const letter = /^\p{L}$/u

/** Direction of the first strong letter, or "". */
export function detectDirection(text: string): string {
  for (const ch of text) {
    const r = ch.codePointAt(0)!
    if (isStrongRTL(r)) return 'rtl'
    if (letter.test(ch)) return 'ltr'
  }
  return ''
}

function blockDirection(b: Block): string {
  let d = detectDirection(plainText(b.inlines))
  if (d) return d
  if (b.image) {
    d = detectDirection((b.image.alt ?? '') + plainText(b.image.caption))
    if (d) return d
  }
  if (b.table) {
    d = detectDirection(plainText(b.table.caption))
    if (d) return d
  }
  for (const child of b.children ?? []) {
    d = blockDirection(child)
    if (d) return d
  }
  return ''
}

export function resolveDirs(blocks: Block[] | undefined, inherited: string, parent: string, document: string) {
  for (const b of blocks ?? []) {
    const own = typeof b.attrs?.dir === 'string' ? b.attrs.dir : ''
    if (b.kind === 'code' || b.kind === 'math') b.dir = 'ltr'
    else if (own) {
      b.dir = own
      blockState(b).explicit = true
    } else if (inherited) b.dir = inherited
    else if (document === 'rtl' || document === 'ltr') b.dir = document
    else b.dir = blockDirection(b) || parent || 'ltr'
    resolveDirs(b.children, own || inherited, b.dir, document)
  }
}
