import { formatDocument, normalizeStyle, validStyle, type Library, type StyleID } from '../citations'
import { bibliographyCitationStyle, bibliographyHeading, collectCitations, documentCitationOptions, resolveDocumentCitations, type DocumentCitations } from './citations'
import type { Document } from './parse'
import { formatDate, escapeHTML, safeHref, safeImagePath } from './safety'
import { blockState } from './parse'
import { eachInlines, isThaana } from './numbering'
import { fontStack, styleAttr } from './css'
import { renderMath } from './math'
import { resolveMergeNode } from './merge'
import { canonicalLength, lengthCSS, parseBorder, borderCSS, fields, trimSpace, validName } from './values'
import { sortStrings } from './attrs'
import type { Resolved } from './resolve'
import type { Band, Slot } from './layout'
import { Warn, type Block, type Footnote, type Inline, type Props, type Warning } from './types'

export interface HTMLOptions {
  /** Fills {title} fields. */
  title?: string
  /** Fills {date} fields, as YYYY-MM-DD. */
  date?: string
  /** Renders the default header and footer once (flow mode). */
  bands?: boolean
  /** Skips MathML and shows TeX source. */
  noMath?: boolean
  /** Resolves {{name}} merge fields when provided; omit to render inline template chips. */
  mergeValues?: Record<string, string>
  /** Emits Warn.UnresolvedMerge when a merge field has no value or default (or when mergeValues is unset). */
  warnUnresolvedMerge?: boolean
  /** Resolves [@key] citations and :::bibliography blocks when provided. */
  citations?: Library
  /** Pre-resolved document-wide citations for single-block rendering (preserves numbering/disambiguation/bibliography). */
  resolvedCitations?: DocumentCitations | null
  /** Optional citation style override (e.g. from document meta.citations). */
  citationStyle?: StyleID | string
  /** Optional citation locale override (e.g. 'auto' | 'en' | 'dv'). */
  citationLocale?: string
  /** Adds hover title tooltips with formatted reference text on inline citations (used in Editing canvas). */
  citationTooltips?: boolean
  /** Suppresses auto-appending a bibliography at the end of renderHTML (used when rendering a single block). */
  skipAutoBibliography?: boolean
}

/** Resolves all citations in doc against lib with optional style/locale overrides. */
export function resolveHTMLCitations(
  doc: Document | null | undefined,
  lib: Library | null | undefined,
  styleOverride?: StyleID | string,
  localeOverride?: string,
): DocumentCitations | null {
  if (!doc || !lib) return null
  const { groups, indices } = collectCitations(doc)
  if (!groups.length) return null
  const base = documentCitationOptions(doc)
  const style = styleOverride && validStyle(styleOverride) ? styleOverride : normalizeStyle(base.style)
  const locale = localeOverride !== undefined && localeOverride !== ''
    ? (localeOverride === 'auto' ? '' : localeOverride)
    : (base.locale ?? '')
  const options = { style, locale }
  const result = formatDocument(lib, groups, options)
  let hasBib = false
  eachBlock(doc.blocks, (b) => {
    if (b.kind === 'bibliography') hasBib = true
  })
  return { groups, indices, result, options, hasBib }
}

const languagePattern = /^[A-Za-z0-9_+.#-]{1,32}$/
const letterOrDigit = /^[\p{L}\p{Nd}]$/u

type Attr = [string, string]

function openTag(name: string, attrs: Attr[] = []): string {
  let out = '<' + name
  for (const [k, v] of attrs) {
    if (v === '' && k !== 'alt') continue
    out += ` ${k}="${escapeHTML(v)}"`
  }
  return out + '>'
}

function classes(...names: string[]): string {
  return names.filter((n) => n !== '').join(' ')
}

function styleClass(name: string | undefined): string {
  return name && validName(name) ? 'ez-style-' + name : ''
}

function anchorID(id: string | undefined): string {
  return id ? 'ez-' + id : ''
}

function cssLength(v: unknown): string {
  const l = canonicalLength(v)
  return l ? lengthCSS(l) : ''
}

function cssBorder(v: unknown): string {
  const b = parseBorder(v)
  return b ? borderCSS(b) : ''
}

function cssNumber(v: unknown): string {
  return typeof v === 'number' && Number.isFinite(v) ? String(v) : ''
}

function str(v: unknown): string | null {
  return typeof v === 'string' ? v : null
}

function int(v: unknown): number | null {
  return typeof v === 'number' && Number.isInteger(v) ? v : null
}

function dropKeys(p: Props | undefined, ...keys: string[]): Props {
  const out: Props = { ...(p ?? {}) }
  for (const k of keys) delete out[k]
  return out
}

function attrValue(v: unknown): string {
  if (typeof v === 'string') return v
  if (typeof v === 'boolean' || typeof v === 'number') return String(v)
  return ''
}

function tracksCSS(cols: string): string {
  return fields(cols)
    .map((part) => {
      const l = canonicalLength(part)
      return l ? lengthCSS(l) : part
    })
    .join(' ')
}

function ruleStyle(p: Props): string {
  const css: string[] = []
  let line = ''
  for (const key of ['borderBottom', 'borderTop', 'border']) {
    const b = parseBorder(p[key])
    if (b) {
      if (!b.none) line = borderCSS(b)
      break
    }
  }
  if (line) css.push('border:0', 'border-top:' + line)
  else if ('border' in p) css.push('border:0')
  const color = str(p.color)
  if (color !== null) css.push('border-top-color:' + color)
  const width = cssLength(p.width)
  if (width) css.push('width:' + width)
  if (p.align === 'center') css.push('margin-inline:auto')
  else if (p.align === 'end' || p.align === 'right') css.push('margin-inline-start:auto')
  const before = cssLength(p.spaceBefore)
  if (before) css.push('margin-block-start:' + before)
  const after = cssLength(p.spaceAfter)
  if (after) css.push('margin-block-end:' + after)
  return css.join(';')
}

function listFormat(list: Block): string {
  const l = list.list
  if (!l) return 'bullet'
  if (l.format) return l.format
  if (l.formats?.length) return l.formats[Math.min(Math.max((list.level ?? 0) - 1, 0), l.formats.length - 1)]!
  return l.ordered ? 'decimal' : 'bullet'
}

function isBullet(list: Block): boolean {
  if (list.list?.formats?.length) return listFormat(list) === 'bullet'
  return !list.list || !list.list.ordered
}

function truncate(s: string, n: number): string {
  const r = [...s]
  return r.length <= n ? s : r.slice(0, n).join('') + '…'
}

export function eachBlock(blocks: Block[] | undefined, fn: (b: Block) => void) {
  for (const b of blocks ?? []) {
    fn(b)
    eachBlock(b.children, fn)
  }
}

function stripNotes(nodes: Inline[] | undefined): Inline[] {
  return (nodes ?? []).filter((n) => n.kind !== 'footnoteRef')
}

/** Splits text into Thaana runs [start, end): each starts and ends with Thaana and holds no other letters or digits. */
export function thaanaRuns(s: string): [number, number][] {
  const runs: [number, number][] = []
  let i = 0
  while (i < s.length) {
    const r = s.codePointAt(i)!
    const size = r > 0xffff ? 2 : 1
    if (!isThaana(r)) {
      i += size
      continue
    }
    const start = i
    let end = i + size
    let j = end
    while (j < s.length) {
      const r2 = s.codePointAt(j)!
      const size2 = r2 > 0xffff ? 2 : 1
      if (isThaana(r2)) {
        j += size2
        end = j
        continue
      }
      if (r2 < 0x80) {
        if ((r2 >= 0x30 && r2 <= 0x39) || (r2 >= 0x41 && r2 <= 0x5a) || (r2 >= 0x61 && r2 <= 0x7a)) break
        j += 1
        continue
      }
      if (letterOrDigit.test(String.fromCodePoint(r2))) break
      j += size2
    }
    runs.push([start, end])
    i = end
  }
  return runs
}

export function thaanaWrap(s: string, style = ''): string {
  const runs = thaanaRuns(s)
  if (!runs.length) return escapeHTML(s)
  const open = style ? `<span class="ez-th" lang="dv" style="${escapeHTML(style)}">` : '<span class="ez-th" lang="dv">'
  let out = ''
  let last = 0
  for (const [a, b] of runs) {
    out += escapeHTML(s.slice(last, a)) + open + escapeHTML(s.slice(a, b)) + '</span>'
    last = b
  }
  return out + escapeHTML(s.slice(last))
}

function thaanaStyle(p: Props | undefined): string {
  const decls: string[] = []
  const props = p ?? {}
  const dv = str(props.dvFont)
  if (dv !== null) decls.push('font-family:' + fontStack(str(props.enFont) ?? '', dv, true))
  if ('dvSize' in props) decls.push('font-size:' + cssLength(props.dvSize))
  if ('dvLineHeight' in props) decls.push('line-height:' + cssNumber(props.dvLineHeight))
  return decls.join(';')
}

function blockData(b: Block): Attr[] {
  const out: Attr[] = []
  const a = b.attrs ?? {}
  if (typeof a.tabs === 'string') out.push(['data-ez-tabs', a.tabs])
  if (a.toc === false) out.push(['data-ez-toc', 'false'])
  const ol = int(a.outlineLevel)
  if (ol !== null) out.push(['data-ez-outline', String(ol)])
  if (typeof a.lang === 'string') out.push(['lang', a.lang])
  return out
}

interface HTMLNote {
  id: string
  label: string
  endnote: boolean
  fn?: Footnote
  html?: string
  dir?: string
}

class HTMLWriter {
  r: Resolved
  opts: HTMLOptions
  out = ''
  warnings: Warning[] = []
  headingID = new Map<Block, string>()
  fnSeen = new Set<string>()
  notes: HTMLNote[] = []
  thStyle: string[] = []
  ids = new Set<string>()
  cites: DocumentCitations | null = null
  bibByKey: Map<string, string> | null = null

  constructor(r: Resolved, opts: HTMLOptions) {
    this.r = r
    this.opts = opts
    if (opts.resolvedCitations !== undefined) {
      this.cites = opts.resolvedCitations
    } else if (opts.citations) {
      this.cites = opts.citationStyle || opts.citationLocale
        ? resolveHTMLCitations(r.doc, opts.citations, opts.citationStyle, opts.citationLocale)
        : resolveDocumentCitations(r.doc, opts.citations)
    } else {
      this.cites = null
    }
  }

  id(id: string | undefined): string {
    if (!id || this.ids.has(id)) return ''
    this.ids.add(id)
    return anchorID(id)
  }

  warn(code: string, message: string, line: number) {
    const w: Warning = { code, message }
    if (line) w.line = line
    this.warnings.push(w)
  }

  band(bands: Record<string, Band> | undefined, tag: string) {
    const band = bands?.default
    if (!band || band.none) return
    this.out += openTag(tag, [['class', 'ez-' + tag], ['data-ez-rule', band.rule ? 'true' : '']])
    for (const [name, slot] of [['start', band.start], ['center', band.center], ['end', band.end]] as [string, Slot | undefined][]) {
      this.out += openTag('div', [['class', 'ez-band-' + name]])
      if (slot) {
        if (slot.children?.length) this.blocks(slot.children, '')
        else this.inlines(slot.inlines, 0)
      }
      this.out += '</div>'
    }
    this.out += `</${tag}>\n`
  }

  dirAttr(b: Block, parent: string): string {
    if (parent === '' || b.dir !== parent || blockState(b).explicit) return b.dir
    return ''
  }

  blocks(blocks: Block[] | undefined, parentDir: string) {
    for (const b of blocks ?? []) this.block(b, parentDir)
  }

  pushTh(p: Props | undefined) {
    let style = thaanaStyle(p)
    if (style === '' && this.thStyle.length) style = this.thStyle[this.thStyle.length - 1]!
    this.thStyle.push(style)
  }

  popTh() {
    this.thStyle.pop()
  }

  text(s: string | undefined): string {
    return thaanaWrap(s ?? '', this.thStyle.length ? this.thStyle[this.thStyle.length - 1]! : '')
  }

  block(b: Block, parentDir: string) {
    const dir = this.dirAttr(b, parentDir)
    const style = styleAttr(b.attrs)
    let id = this.id(b.id)
    const a = b.attrs ?? {}
    this.pushTh(b.attrs)
    try {
      switch (b.kind) {
        case 'paragraph': {
          let cls = classes('ez-p', styleClass(b.style))
          const drop = int(a.dropCap)
          if (drop !== null && drop > 0) cls += ' ez-dropcap'
          this.out += openTag('p', [['class', cls], ['id', id], ['dir', dir], ['style', style], ...blockData(b)])
          this.inlines(b.inlines, b.lines[0])
          this.out += '</p>\n'
          break
        }
        case 'heading': {
          const level = Math.min(Math.max(b.level ?? 1, 1), 6)
          const tag = 'h' + level
          if (id === '') id = this.headingID.get(b) ?? ''
          const name = b.style || 'Heading' + level
          this.out += openTag(tag, [['class', classes('ez-h', styleClass(name))], ['id', id], ['dir', dir], ['style', style], ...blockData(b)])
          if (b.number) this.out += `<span class="ez-num">${this.text(b.number)}</span>`
          this.inlines(b.inlines, b.lines[0])
          this.out += `</${tag}>\n`
          break
        }
        case 'list': {
          let tag = 'ul'
          let format = 'bullet'
          if (b.children?.length && !isBullet(b)) {
            tag = 'ol'
            format = listFormat(b)
          }
          this.out += openTag(tag, [['class', classes('ez-list', 'ez-list-' + format, styleClass(b.style))], ['id', id], ['dir', dir], ['style', style]]) + '\n'
          for (const item of b.children ?? []) this.listItem(item, b.dir)
          this.out += `</${tag}>\n`
          break
        }
        case 'quote':
          this.out += openTag('blockquote', [['class', classes('ez-quote', styleClass(b.style))], ['id', id], ['dir', dir], ['style', style]]) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</blockquote>\n'
          break
        case 'code': {
          const lang = b.name && languagePattern.test(b.name) ? 'language-' + b.name : ''
          this.out += openTag('pre', [['class', classes('ez-code', styleClass(b.style))], ['id', id], ['dir', 'ltr'], ['style', style]])
          this.out += openTag('code', [['class', lang]]) + escapeHTML(b.literal ?? '') + '</code></pre>\n'
          break
        }
        case 'math':
          if (b.number) {
            this.out += openTag('div', [['class', 'ez-math ez-math-numbered'], ['id', id], ['dir', 'ltr'], ['style', style]])
            this.out += '<span class="ez-math-body">'
            this.math(b.literal ?? '', true, b.lines[0])
            this.out += `</span><span class="ez-eq-num">${this.text(b.number)}</span></div>\n`
          } else {
            this.out += openTag('div', [['class', 'ez-math'], ['id', id], ['dir', 'ltr'], ['style', style]])
            this.math(b.literal ?? '', true, b.lines[0])
            this.out += '</div>\n'
          }
          break
        case 'rule':
          this.out += openTag('hr', [['class', 'ez-rule'], ['id', id], ['style', ruleStyle(a)]]) + '\n'
          break
        case 'table':
          this.table(b, dir)
          break
        case 'image':
          this.figure(b, dir)
          break
        case 'section': {
          const data: Attr[] = [['class', classes('ez-section', styleClass(b.style))], ['id', id], ['dir', dir]]
          for (const key of ['size', 'orientation', 'margin', 'columns', 'gap', 'rule', 'header', 'footer', 'watermark', 'break', 'pageStart', 'pageFormat', 'verticalAlign', 'lineNumbers']) {
            if (key in a) data.push(['data-ez-' + key.toLowerCase(), attrValue(a[key])])
          }
          const n = int(a.columns)
          if (n !== null && n > 1) {
            let css = 'column-count:' + n
            const g = cssLength(a.gap)
            if (g) css += ';column-gap:' + g
            data.push(['style', css])
          }
          this.out += openTag('section', data) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</section>\n'
          break
        }
        case 'columns': {
          const count = int(a.count) ?? 2
          const css = ['column-count:' + count]
          const g = cssLength(a.gap)
          if (g) css.push('column-gap:' + g)
          const s = styleAttr(dropKeys(a, 'gap'))
          if (s) css.push(s)
          const rule = a.rule === true ? 'ez-rule-between' : ''
          const data: Attr[] = [['class', classes('ez-columns', rule, styleClass(b.style))], ['id', id], ['dir', dir], ['style', css.join(';')]]
          if (typeof a.widths === 'string') data.push(['data-ez-widths', a.widths])
          if (typeof a.balance === 'boolean') data.push(['data-ez-balance', String(a.balance)])
          this.out += openTag('div', data) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</div>\n'
          break
        }
        case 'callout': {
          const kind = str(a.type) ?? 'info'
          this.out += openTag('aside', [['class', classes('ez-callout', 'ez-callout-' + kind, styleClass(b.style))], ['id', id], ['dir', dir], ['role', 'note'], ['style', style]]) + '\n'
          const title = str(a.title)
          if (title) this.out += `<p class="ez-callout-title">${this.text(title)}</p>\n`
          this.blocks(b.children, b.dir)
          this.out += '</aside>\n'
          break
        }
        case 'box': {
          const css: string[] = []
          if (style) css.push(style)
          for (const [key, prop] of [['width', 'width'], ['radius', 'border-radius'], ['x', 'inset-inline-start'], ['y', 'top']]) {
            const v = cssLength(a[key!])
            if (v) css.push(prop + ':' + v)
          }
          const extra: string[] = []
          if (typeof a.float === 'string') extra.push('ez-float-' + a.float)
          if (typeof a.position === 'string') extra.push('ez-position-' + a.position)
          if (typeof a.align === 'string') extra.push('ez-align-' + a.align)
          this.out += openTag('div', [['class', classes('ez-box', ...extra, styleClass(b.style))], ['id', id], ['dir', dir], ['style', css.join(';')]]) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</div>\n'
          break
        }
        case 'grid': {
          const css: string[] = []
          if (typeof a.cols === 'string') css.push('grid-template-columns:' + tracksCSS(a.cols))
          const g = cssLength(a.gap)
          if (g) css.push('column-gap:' + g)
          if (typeof a.valign === 'string') css.push('align-items:' + ({ top: 'start', middle: 'center', bottom: 'end' } as Record<string, string>)[a.valign])
          this.out += openTag('div', [['class', classes('ez-grid', styleClass(b.style))], ['id', id], ['dir', dir], ['style', css.join(';')]]) + '\n'
          for (const cell of b.children ?? []) {
            if (cell.kind !== 'cell') this.block(cell, b.dir)
            else this.gridCell(cell, b.dir)
          }
          this.out += '</div>\n'
          break
        }
        case 'cell':
          this.gridCell(b, parentDir)
          break
        case 'keep':
          this.out += openTag('div', [['class', classes('ez-keep', styleClass(b.style))], ['id', id], ['dir', dir]]) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</div>\n'
          break
        case 'pageBreak':
          this.out += openTag('div', [['class', 'ez-pagebreak'], ['id', id], ['role', 'separator'], ['aria-label', 'Page break']]) + '</div>\n'
          break
        case 'columnBreak':
          this.out += openTag('div', [['class', 'ez-colbreak'], ['id', id]]) + '</div>\n'
          break
        case 'toc':
          this.toc(b, id, dir)
          break
        case 'listOf':
          this.listOf(b, id, dir)
          break
        case 'index':
          this.index(b, id, dir)
          break
        case 'bibliography':
          this.bibliography(b, id, dir)
          break
        case 'row':
          this.blocks(b.children, parentDir)
          break
        default:
          this.out += openTag('div', [['class', 'ez-unknown'], ['id', id], ['dir', dir], ['data-ez-name', b.name ?? '']]) + '\n'
          this.blocks(b.children, b.dir)
          this.out += '</div>\n'
      }
    } finally {
      this.popTh()
    }
  }

  listItem(item: Block, parentDir: string) {
    const dir = this.dirAttr(item, parentDir)
    this.out += openTag('li', [['class', 'ez-li'], ['id', this.id(item.id)], ['dir', dir]])
    this.out += `<span class="ez-marker" aria-hidden="true">${this.text(item.number)}</span>`
    if (item.task) {
      const done = item.task === 'done'
      this.out += `<span class="ez-task" role="checkbox" aria-checked="${done}">${done ? '☑' : '☐'}</span>`
    }
    this.out += '\n'
    this.blocks(item.children, item.dir)
    this.out += '</li>\n'
  }

  gridCell(cell: Block, parentDir: string) {
    const css: string[] = []
    const s = styleAttr(dropKeys(cell.attrs, 'valign'))
    if (s) css.push(s)
    const valign = typeof cell.attrs?.valign === 'string' ? 'ez-valign-' + cell.attrs.valign : ''
    this.out += openTag('div', [['class', classes('ez-grid-cell', valign, styleClass(cell.style))], ['id', this.id(cell.id)], ['dir', this.dirAttr(cell, parentDir)], ['style', css.join(';')]]) + '\n'
    this.blocks(cell.children, cell.dir)
    this.out += '</div>\n'
  }

  table(b: Block, dir: string) {
    const effective: Props = {}
    if (b.style) Object.assign(effective, this.r.styles[b.style]?.chain ?? {})
    Object.assign(effective, b.attrs ?? {})
    const borders = str(effective.borders) ?? 'all'
    const css: string[] = []
    const width = cssLength(effective.width)
    if (width) css.push('width:' + width)
    if (effective.align === 'center') css.push('margin-inline:auto')
    else if (effective.align === 'end' || effective.align === 'right') css.push('margin-inline-start:auto')
    const border = cssBorder(effective.border)
    if (border) css.push('border:' + border)
    const s = styleAttr(dropKeys(b.attrs, 'border', 'padding', 'align', 'bg'))
    if (s) css.push(s)
    const data: Attr[] = [['class', classes('ez-table', 'ez-borders-' + borders, styleClass(b.style))], ['id', this.id(b.id)], ['dir', dir], ['style', css.join(';')]]
    if (typeof effective.repeatHeader === 'boolean') data.push(['data-ez-repeat-header', String(effective.repeatHeader)])
    this.out += openTag('table', data) + '\n'
    if (b.table?.caption?.length) {
      this.out += '<caption>'
      this.inlines(b.table.caption, b.lines[0])
      this.out += '</caption>\n'
    }
    if (b.table?.widths?.length) {
      this.out += '<colgroup>'
      for (const w of b.table.widths) this.out += openTag('col', [['style', 'width:' + cssLength(w)]])
      this.out += '</colgroup>\n'
    }
    const headerBg = str(effective.headerBg) ?? ''
    let stripe = ''
    if (typeof effective.stripe === 'string') stripe = effective.stripe
    else if (effective.stripe === true) stripe = '#f5f5f5'
    const padding = cssLength(effective.padding)
    const rows = b.children ?? []
    let headCount = 0
    for (const row of rows) {
      if (row.attrs?.header !== true) break
      headCount++
    }
    rows.forEach((row, r) => {
      const header = r < headCount
      if (r === 0 && header) this.out += '<thead>\n'
      if (r === headCount) {
        if (headCount > 0) this.out += '</thead>\n'
        this.out += '<tbody>\n'
      }
      this.row(b, row, header, r - headCount + 1, headerBg, stripe, padding)
    })
    if (headCount === rows.length && headCount > 0) this.out += '</thead>\n'
    else if (rows.length > headCount) this.out += '</tbody>\n'
    this.out += '</table>\n'
  }

  row(b: Block, row: Block, header: boolean, bodyRow: number, headerBg: string, stripe: string, padding: string) {
    const rowCSS: string[] = []
    const height = cssLength(row.attrs?.height)
    if (height) rowCSS.push('height:' + height)
    if (typeof row.attrs?.bg === 'string') rowCSS.push('background-color:' + row.attrs.bg)
    const rowData: Attr[] = [['class', 'ez-row'], ['id', this.id(row.id)], ['style', rowCSS.join(';')]]
    if (row.attrs?.cantSplit === true) rowData.push(['data-ez-cant-split', 'true'])
    this.out += openTag('tr', rowData)
    for (const cell of row.children ?? []) {
      if (cell.cell?.covered) continue
      const tag = header || cell.cell?.header ? 'th' : 'td'
      const cellCSS: string[] = []
      if (tag === 'th' && headerBg) cellCSS.push('background-color:' + headerBg)
      else if (tag === 'td' && stripe && bodyRow % 2 === 0) cellCSS.push('background-color:' + stripe)
      if (padding) cellCSS.push('padding:' + padding)
      const s = styleAttr(dropKeys(cell.attrs, 'valign'))
      if (s) cellCSS.push(s)
      const valign = typeof cell.attrs?.valign === 'string' ? 'ez-valign-' + cell.attrs.valign : ''
      const cs = (cell.cell?.colSpan ?? 0) > 1 ? String(cell.cell!.colSpan) : ''
      const rs = (cell.cell?.rowSpan ?? 0) > 1 ? String(cell.cell!.rowSpan) : ''
      this.pushTh(cell.attrs)
      this.out += openTag(tag, [['class', classes('ez-cell', valign, styleClass(cell.style))], ['id', this.id(cell.id)], ['dir', this.dirAttr(cell, b.dir)], ['colspan', cs], ['rowspan', rs], ['style', cellCSS.join(';')]])
      if (cell.children?.length) {
        this.out += '\n'
        this.blocks(cell.children, cell.dir)
      } else this.inlines(cell.inlines, cell.lines[0])
      this.popTh()
      this.out += `</${tag}>`
    }
    this.out += '</tr>\n'
  }

  figure(b: Block, dir: string) {
    const a = b.attrs ?? {}
    const cls = ['ez-figure']
    if (typeof a.align === 'string') cls.push('ez-align-' + a.align)
    if (typeof a.wrap === 'string' && a.wrap !== 'none') cls.push('ez-wrap-' + a.wrap)
    cls.push(styleClass(b.style))
    const figCSS: string[] = []
    const before = cssLength(a.spaceBefore)
    if (before) figCSS.push('margin-block-start:' + before)
    const after = cssLength(a.spaceAfter)
    if (after) figCSS.push('margin-block-end:' + after)
    this.out += openTag('figure', [['class', classes(...cls)], ['id', this.id(b.id)], ['dir', dir], ['style', figCSS.join(';')]])
    this.image(b.image!.src, b.image!.alt ?? '', b.image!.title ?? '', a, b.lines[0])
    if (b.image!.caption?.length) {
      this.out += '<figcaption>'
      this.inlines(b.image!.caption, b.lines[0])
      this.out += '</figcaption>'
    }
    this.out += '</figure>\n'
  }

  image(src: string, alt: string, title: string, p: Props | undefined, line: number) {
    if (!safeImagePath(src)) {
      this.warn(Warn.UnsafeImage, `image source ${src} is not a vault path`, line)
      this.out += `<span class="ez-image-missing">${this.text(alt)}</span>`
      return
    }
    const css: string[] = []
    const width = cssLength(p?.width)
    if (width) css.push('width:' + width)
    const height = cssLength(p?.height)
    if (height) css.push('height:' + height)
    const border = cssBorder(p?.border)
    if (border) css.push('border:' + border)
    this.out += openTag('img', [['class', 'ez-img'], ['src', src], ['alt', alt], ['title', title], ['style', css.join(';')]])
  }

  headingEntries(depth: number): Block[] {
    const out: Block[] = []
    eachBlock(this.r.doc.blocks, (b) => {
      if (b.kind !== 'heading' || (b.level ?? 0) > depth) return
      if (b.attrs?.toc === false) return
      out.push(b)
    })
    return out
  }

  toc(b: Block, id: string, dir: string) {
    const a = b.attrs ?? {}
    const depth = int(a.depth) ?? 3
    const leader = str(a.leader) ?? 'dot'
    this.out += openTag('nav', [['class', 'ez-toc'], ['id', id], ['dir', dir], ['data-ez-depth', String(depth)], ['data-ez-leader', leader]]) + '\n'
    const title = str(a.title)
    if (title) this.out += `<p class="ez-toc-title">${this.text(title)}</p>\n`
    this.out += '<ol>\n'
    for (const h of this.headingEntries(depth)) {
      const target = anchorID(h.id) || this.headingID.get(h) || ''
      this.out += openTag('li', [['class', 'ez-toc-entry ez-toc-l' + h.level]])
      this.out += openTag('a', [['href', '#' + target]])
      if (h.number) this.out += `<span class="ez-num">${this.text(h.number)}</span>`
      this.inlines(stripNotes(h.inlines), h.lines[0])
      this.out += '</a><span class="ez-toc-leader"></span>'
      this.out += openTag('span', [['class', 'ez-toc-page'], ['data-ez-pageref', target]]) + '</span></li>\n'
    }
    this.out += '</ol>\n</nav>\n'
  }

  listOf(b: Block, id: string, dir: string) {
    const a = b.attrs ?? {}
    const kind = str(a.kind) ?? 'figure'
    this.out += openTag('nav', [['class', 'ez-listof'], ['id', id], ['dir', dir], ['data-ez-kind', kind]]) + '\n'
    const title = str(a.title)
    if (title) this.out += `<p class="ez-toc-title">${this.text(title)}</p>\n`
    this.out += '<ol>\n'
    const want = kind === 'table' ? 'table' : kind === 'equation' ? 'math' : 'image'
    eachBlock(this.r.doc.blocks, (t) => {
      if (t.kind !== want || !t.number) return
      this.out += '<li class="ez-toc-entry">'
      if (t.id) this.out += openTag('a', [['href', '#' + anchorID(t.id)]])
      if (t.kind === 'math') {
        let eqLabel = t.id ? this.r.doc.anchors?.[t.id]?.label ?? '' : ''
        if (!eqLabel) {
          if (t.number.startsWith('(') && t.number.endsWith(')')) eqLabel = 'Equation ' + t.number.slice(1, -1)
          else eqLabel = t.number
        }
        this.out += this.text(eqLabel)
      } else {
        const caption = t.image ? t.image.caption : t.table?.caption
        this.inlines(caption, t.lines[0])
      }
      if (t.id) this.out += '</a>'
      this.out += '<span class="ez-toc-leader"></span>'
      this.out += openTag('span', [['class', 'ez-toc-page'], ['data-ez-pageref', anchorID(t.id)]]) + '</span></li>\n'
    })
    this.out += '</ol>\n</nav>\n'
  }

  index(b: Block, id: string, dir: string) {
    const terms = new Set<string>()
    const collect = (nodes: Inline[]) => {
      for (const n of nodes) {
        const t = n.attrs?.index
        if (typeof t === 'string' && n.kind === 'span' && trimSpace(t) !== '') terms.add(trimSpace(t))
        if (n.children) collect(n.children)
      }
    }
    eachInlines(this.r.doc.blocks, collect)
    this.out += openTag('nav', [['class', 'ez-index'], ['id', id], ['dir', dir]]) + '\n'
    const title = str(b.attrs?.title)
    if (title) this.out += `<p class="ez-toc-title">${this.text(title)}</p>\n`
    this.out += '<ul>\n'
    for (const t of sortStrings([...terms])) this.out += `<li class="ez-index-entry">${this.text(t)}</li>\n`
    this.out += '</ul>\n</nav>\n'
  }

  bibliography(b: Block | null, id: string, dir: string) {
    const lib = this.opts.citations
    let res = this.cites?.result ?? null
    if (res && lib) {
      const override = bibliographyCitationStyle(b)
      if (override && override !== res.style && this.cites) {
        res = formatDocument(lib, this.cites.groups, { ...this.cites.options, style: override })
      }
    }
    if (!res || !res.bibliography.length) {
      if (b && this.opts.citationTooltips) {
        let secDir = dir
        if (!secDir && (this.r.doc.direction === 'rtl' || this.r.doc.direction === 'ltr')) secDir = this.r.doc.direction
        const title = typeof b.attrs?.title === 'string' && b.attrs.title !== ''
          ? b.attrs.title
          : this.r.doc.layout.citations?.bibliographyTitle || 'References'
        this.out += openTag('section', [['class', 'ez-bibliography ez-bibliography-empty'], ['role', 'doc-bibliography'], ['id', id], ['dir', secDir]]) + '\n'
        if (title) this.out += `<h2 class="ez-bib-title">${this.text(title)}</h2>\n`
        this.out += '<p class="ez-bib-empty">Cited references will appear here.</p>\n</section>\n'
      }
      return
    }
    let secDir = dir
    if (!secDir) {
      if (this.r.doc.direction === 'rtl' || this.r.doc.direction === 'ltr') secDir = this.r.doc.direction
      else secDir = res.dir
    }
    let cls = 'ez-bibliography'
    if (b?.style && !bibliographyCitationStyle(b)) cls = classes(cls, styleClass(b.style))
    this.out += openTag('section', [['class', cls], ['role', 'doc-bibliography'], ['id', id], ['dir', secDir]]) + '\n'
    const title = bibliographyHeading(this.r.doc, b, res)
    if (title) this.out += `<h2 class="ez-bib-title">${this.text(title)}</h2>\n`
    this.out += '<div class="ez-bib-list">\n'
    for (const entry of res.bibliography) {
      this.out += openTag('p', [
        ['class', 'ez-bib-entry ez-style-Bibliography'],
        ['id', 'ez-ref-' + entry.id],
        ['data-ez-cite-key', entry.id],
        ['dir', entry.dir],
      ])
      this.out += entry.html
      this.out += '</p>\n'
    }
    this.out += '</div>\n</section>\n'
  }

  footnotes() {
    if (!this.notes.length) return
    for (const endnotes of [false, true]) {
      const notes = this.notes.filter((n) => n.endnote === endnotes)
      if (!notes.length) continue
      this.out += openTag('section', [['class', endnotes ? 'ez-endnotes' : 'ez-footnotes'], ['role', 'doc-endnotes']]) + '\n<ol>\n'
      for (const n of notes) {
        this.out += openTag('li', [['id', 'ez-fn-' + n.id]])
        this.out += `<span class="ez-note-label">${this.text(n.label)}</span>\n`
        if (n.fn) this.blocks(n.fn.blocks, '')
        else this.out += openTag('p', [['class', 'ez-p'], ['dir', n.dir ?? '']]) + (n.html ?? '') + '</p>\n'
        this.out += openTag('a', [['class', 'ez-backref'], ['href', '#ez-fnref-' + n.id], ['aria-label', 'Back to reference']]) + '↩</a></li>\n'
      }
      this.out += '</ol>\n</section>\n'
    }
  }

  math(tex: string, display: boolean, line: number) {
    if (!this.opts.noMath) {
      try {
        this.out += renderMath(tex, display)
        return
      } catch {
        this.warn(Warn.MathError, 'formula could not be rendered: ' + truncate(tex, 40), line)
      }
    }
    this.out += `<code class="ez-math-error">${escapeHTML(tex)}</code>`
  }

  inlines(nodes: Inline[] | undefined, line: number) {
    for (const n of nodes ?? []) this.inline(n, line)
  }

  wrap(tag: string, attrs: Attr[], children: Inline[] | undefined, line: number) {
    this.out += openTag(tag, attrs)
    this.inlines(children, line)
    this.out += `</${tag}>`
  }

  inline(n: Inline, line: number) {
    switch (n.kind) {
      case 'text':
        this.out += this.text(n.text)
        break
      case 'emph':
        this.wrap('em', [], n.children, line)
        break
      case 'strong':
        this.wrap('strong', [], n.children, line)
        break
      case 'strike':
        this.wrap('s', [], n.children, line)
        break
      case 'highlight':
        this.wrap('mark', [], n.children, line)
        break
      case 'code':
        this.out += '<code>' + escapeHTML(n.text ?? '') + '</code>'
        break
      case 'link': {
        const href = n.href ?? ''
        if (!safeHref(href)) {
          this.warn(Warn.UnsafeLink, `link target ${truncate(href, 60)} is not allowed`, line)
          this.inlines(n.children, line)
          return
        }
        const attrs: Attr[] = href.startsWith('#') ? [['href', '#' + anchorID(href.slice(1))]] : [['href', href], ['rel', 'noopener noreferrer']]
        attrs.push(['title', n.arg ?? ''])
        this.wrap('a', attrs, n.children, line)
        break
      }
      case 'image':
        this.image(n.href ?? '', n.text ?? '', n.arg ?? '', n.attrs, line)
        break
      case 'math':
        this.out += '<span class="ez-math">'
        this.math(n.text ?? '', n.field === 'display', line)
        this.out += '</span>'
        break
      case 'tab':
        this.out += '<span class="ez-tab">\t</span>'
        break
      case 'break':
        this.out += '<br>'
        break
      case 'field':
        switch (n.field) {
          case 'title':
            this.out += `<span class="ez-field" data-ez-field="title">${this.text(this.opts.title ?? '')}</span>`
            break
          case 'date': {
            const format = n.arg ?? ''
            this.out += openTag('span', [['class', 'ez-field'], ['data-ez-field', 'date'], ['data-ez-format', format]]) + this.text(formatDate(this.opts.date ?? '', format)) + '</span>'
            break
          }
          case 'datefield':
            this.out += '<span class="ez-datefield" data-ez-field="datefield"></span>'
            break
          case 'pageref':
            this.out += openTag('a', [['class', 'ez-pageref'], ['href', '#' + anchorID(n.arg)], ['data-ez-pageref', anchorID(n.arg)]]) + '</a>'
            break
          case 'merge':
            this.mergeField(n, line)
            break
          default:
            this.out += openTag('span', [['class', 'ez-field'], ['data-ez-field', n.field ?? '']]) + '</span>'
        }
        break
      case 'blank':
        this.out += openTag('span', [['class', 'ez-blank'], ['style', 'width:' + cssLength(n.attrs?.width)]]) + '</span>'
        break
      case 'check':
        this.out += n.attrs?.checked === true ? '<span class="ez-check" role="checkbox" aria-checked="true">☑</span>' : '<span class="ez-check" role="checkbox" aria-checked="false">☐</span>'
        break
      case 'select': {
        const arg = n.arg ?? ''
        this.out += openTag('span', [['class', 'ez-select'], ['data-ez-options', arg]]) + this.text(arg.split('|')[0]) + '</span>'
        break
      }
      case 'footnoteRef': {
        const argId = n.arg ?? ''
        const note = this.r.doc.footnotes?.[argId]
        let id = ''
        if (!this.fnSeen.has(argId)) {
          this.fnSeen.add(argId)
          id = 'ez-fnref-' + argId
          if (note) this.notes.push({ id: note.id, label: note.label ?? '', endnote: !!note.endnote, fn: note })
        }
        this.out += openTag('sup', [['class', 'ez-fnref'], ['id', id]]) + openTag('a', [['href', '#ez-fn-' + argId]]) + this.text(n.text) + '</a></sup>'
        break
      }
      case 'citation':
        this.citation(n)
        break
      case 'span':
        this.span(n, line)
        break
    }
  }

  citeTooltip(idx: number, rcText: string, isNote: boolean): string {
    if (!this.opts.citationTooltips || !this.cites) return ''
    if (isNote) return rcText
    if (!this.bibByKey) {
      this.bibByKey = new Map()
      for (const entry of this.cites.result.bibliography) {
        this.bibByKey.set(entry.id, entry.text)
      }
    }
    const group = this.cites.groups[idx]
    if (!group) return ''
    const seen = new Set<string>()
    const lines: string[] = []
    for (const item of group.items) {
      if (!item.key || seen.has(item.key)) continue
      seen.add(item.key)
      const formatted = this.bibByKey.get(item.key)
      lines.push(formatted || `Missing reference: @${item.key}`)
    }
    return lines.join('\n')
  }

  citation(n: Inline) {
    const keys = n.arg ?? ''
    if (this.cites) {
      const idx = this.cites.indices.get(n)
      if (idx !== undefined && idx < this.cites.result.citations.length) {
        const rc = this.cites.result.citations[idx]!
        if (rc.isNote) {
          const num = rc.noteNumber ?? idx + 1
          const noteID = 'cite-' + num
          const label = String(num)
          const tooltip = this.citeTooltip(idx, rc.text, true)
          this.notes.push({ id: noteID, label, endnote: false, html: rc.html, dir: rc.dir })
          const attrs: Attr[] = [['class', 'ez-fnref ez-cite-fnref'], ['id', 'ez-fnref-' + noteID], ['data-ez-keys', keys]]
          if (tooltip) attrs.push(['title', tooltip])
          this.out +=
            openTag('sup', attrs) +
            openTag('a', [['href', '#ez-fn-' + noteID]]) +
            this.text(label) +
            '</a></sup>'
          return
        }
        const cls = rc.missingKeys?.length ? 'ez-cite ez-cite-missing' : 'ez-cite'
        const tooltip = this.citeTooltip(idx, rc.text, false)
        const attrs: Attr[] = [['class', cls], ['data-ez-keys', keys], ['dir', rc.dir]]
        if (tooltip) attrs.push(['title', tooltip])
        this.out += openTag('span', attrs) + rc.html + '</span>'
        return
      }
    }
    this.out += openTag('span', [['class', 'ez-cite'], ['data-ez-keys', keys], ['dir', 'ltr']]) + '<bdi dir="ltr">' + this.text(n.text) + '</bdi></span>'
  }

  span(n: Inline, line: number) {
    const p = n.attrs ?? {}
    const attrs: Attr[] = [['class', classes('ez-span', styleClass(n.style))]]
    if (typeof p.id === 'string') attrs.push(['id', this.id(p.id)])
    if (typeof p.dir === 'string') attrs.push(['dir', p.dir])
    if (typeof p.lang === 'string') attrs.push(['lang', p.lang])
    attrs.push(['style', styleAttr(p)])
    if (typeof p.comment === 'string') attrs.push(['data-ez-comment', p.comment])
    if (typeof p.index === 'string') attrs.push(['data-ez-index', p.index])
    this.pushTh(p)
    const inner = () => {
      this.out += openTag('span', attrs)
      this.inlines(n.children, line)
      this.out += '</span>'
    }
    if (typeof p.del === 'string') {
      this.out += openTag('del', [['data-ez-rev', p.del]])
      inner()
      this.out += '</del>'
    } else if (typeof p.ins === 'string') {
      this.out += openTag('ins', [['data-ez-rev', p.ins]])
      inner()
      this.out += '</ins>'
    } else inner()
    this.popTh()
  }

  mergeField(n: Inline, line: number) {
    const name = n.arg ?? ''
    const dir = typeof n.attrs?.dir === 'string' ? n.attrs.dir : ''
    if (this.opts.mergeValues != null) {
      const { value, resolved } = resolveMergeNode(n, this.opts.mergeValues)
      if (!resolved) {
        if (this.opts.warnUnresolvedMerge) this.warn(Warn.UnresolvedMerge, 'unresolved merge field ' + name, line)
        return
      }
      if (!value) return
      this.out += openTag('bdi', [['dir', dir]])
      const lines = value.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n')
      for (let i = 0; i < lines.length; i++) {
        if (i > 0) this.out += '<br>'
        this.out += this.text(lines[i])
      }
      this.out += '</bdi>'
      return
    }
    if (this.opts.warnUnresolvedMerge) this.warn(Warn.UnresolvedMerge, 'unresolved merge field ' + name, line)
    const format = typeof n.attrs?.format === 'string' ? n.attrs.format : ''
    const def = typeof n.attrs?.default === 'string' ? n.attrs.default : ''
    const sample = typeof n.attrs?.sample === 'string' ? n.attrs.sample : ''
    const attrs: Attr[] = [
      ['class', 'ez-merge-field'],
      ['data-ez-merge', name],
      ['data-ez-format', format],
      ['data-ez-dir', dir],
      ['data-ez-default', def],
      ['data-ez-sample', sample],
    ]
    const label = sample || '{{' + name + '}}'
    this.out += openTag('span', attrs) + openTag('bdi', [['dir', dir]]) + this.text(label) + '</bdi></span>'
  }
}

/** Renders a resolved document as <div class="ez-doc">…</div>; pairs with documentCSS and layoutCSS. */
export function renderHTML(r: Resolved, opts: HTMLOptions = {}): { html: string; warnings: Warning[] } {
  const w = new HTMLWriter(r, opts)
  const doc = r.doc
  let hasTOC = false
  eachBlock(doc.blocks, (b) => {
    if (b.kind === 'toc') hasTOC = true
  })
  if (hasTOC) {
    let n = 0
    eachBlock(doc.blocks, (b) => {
      if (b.kind === 'heading' && !b.id) w.headingID.set(b, 'ez-h-' + ++n)
    })
  }
  const dir = doc.direction === 'rtl' || doc.direction === 'ltr' ? doc.direction : ''
  w.out += openTag('div', [['class', 'ez-doc'], ['dir', dir]]) + '\n'
  if (opts.bands) w.band(doc.layout.headers, 'header')
  w.blocks(doc.blocks, '')
  if (!opts.skipAutoBibliography && w.cites && !w.cites.hasBib && doc.layout.citations?.autoBibliography && w.cites.result.bibliography.length > 0) {
    w.bibliography(null, '', '')
  }
  w.footnotes()
  if (opts.bands) w.band(doc.layout.footers, 'footer')
  w.out += '</div>\n'
  return { html: w.out, warnings: w.warnings }
}

/** Renders a single contents block (`toc`, `listOf`, or `index`) without rendering the full document HTML. */
export function renderContentsBlock(r: Resolved, block: Block, opts: HTMLOptions = {}): { html: string; warnings: Warning[] } {
  const w = new HTMLWriter(r, opts)
  const doc = r.doc
  if (block.kind === 'toc') {
    let n = 0
    eachBlock(doc.blocks, (b) => {
      if (b.kind === 'heading' && !b.id) w.headingID.set(b, 'ez-h-' + ++n)
    })
  }
  const dir = doc.direction === 'rtl' || doc.direction === 'ltr' ? doc.direction : ''
  w.out += openTag('div', [['class', 'ez-doc'], ['dir', dir]]) + '\n'
  w.block(block, '')
  w.out += '</div>\n'
  return { html: w.out, warnings: w.warnings }
}
