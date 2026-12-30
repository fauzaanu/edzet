import { Lexer, Marked, Parser, Renderer, type Token, type Tokens, type Links } from 'marked'
import { localMarkdownMedia } from './media'
import { detectBlockDirection } from './editor/direction'
import { dialectOf, parseLayout, type Layout } from './docmodel/layout'
import { parse, type Document } from './docmodel/parse'
import { resolve, type Resolved, type ResolveBase } from './docmodel/resolve'
import { formatDocument, normalizeStyle, parseCitations, validStyle, type CiteGroup, type FormatResult, type Library, type StyleID } from './citations'
import type { DocumentCitations } from './docmodel/citations'
import { renderContentsBlock, renderHTML, resolveHTMLCitations, type HTMLOptions } from './docmodel/html'
import { isMathEngineLoaded, mathEngineVersion } from './docmodel/math'
import type { Block } from './docmodel/types'

export type MarkdownDirection = 'rtl' | 'ltr' | 'auto'

function highlightEnd(source: string) {
  if (!/^==(?!=|\s)/u.test(source)) return -1
  const runs = /\\[^\n]|`+|=+/g
  runs.lastIndex = 2
  for (let match = runs.exec(source); match; match = runs.exec(source)) {
    if (match[0][0] === '`') {
      const code = Lexer.rules.inline.gfm.code.exec(source.slice(match.index))
      if (code) runs.lastIndex = match.index + code[0].length
    } else if (match[0] === '==' && match.index > 2 && !/\s/u.test(source[match.index - 1])) {
      return match.index
    }
  }
  return -1
}

const markdown = new Marked({
  gfm: true,
  breaks: true,
  extensions: [{
    name: 'highlight',
    level: 'inline',
    start(src) {
      const index = src.search(/(?<!=)==(?!=|\s)/u)
      return index < 0 ? undefined : index
    },
    tokenizer(src) {
      const end = highlightEnd(src)
      if (end < 0) return
      return { type: 'highlight', raw: src.slice(0, end + 2), tokens: this.lexer.inlineTokens(src.slice(2, end)) }
    },
    renderer(token) {
      return '<mark>' + this.parser.parseInline(token.tokens as Token[]) + '</mark>'
    },
  }],
})

export function safeMarkdownLink(url: string): boolean {
  return /^(https?:\/\/|mailto:)/i.test(url)
}

function escapeHtml(text: string): string {
  return text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;').replaceAll("'", '&#39;')
}

class MarkdownRenderer extends Renderer {
  private readonly autoDirection: boolean
  private readonly vaultMedia: boolean
  private readonly blockRenderer?: CodeBlockRenderer
  private listDepth = 0

  constructor(direction: MarkdownDirection, vaultMedia: boolean, blockRenderer?: CodeBlockRenderer) {
    super()
    this.autoDirection = direction === 'auto'
    this.vaultMedia = vaultMedia
    this.blockRenderer = blockRenderer
  }

  private dirAttr(raw?: string): string {
    if (!this.autoDirection || this.listDepth > 0) return ''
    const detected = raw ? detectBlockDirection(raw) : null
    return ` dir="${detected ?? 'auto'}"`
  }

  html(token: Tokens.HTML | Tokens.Tag): string {
    const escaped = escapeHtml(token.text)
    return token.block ? `<p class="literal-html"${this.dirAttr(token.raw)}>${escaped}</p>\n` : escaped
  }

  text(token: Tokens.Text | Tokens.Escape): string {
    // Marked treats text inside raw HTML as already escaped.
    return token.type === 'text' && token.escaped ? escapeHtml(token.text) : super.text(token)
  }

  link(token: Tokens.Link): string {
    if (!safeMarkdownLink(token.href)) return this.parser.parseInline(token.tokens)
    return super.link(token).replace(/^<a /, '<a target="_blank" rel="noopener noreferrer" ')
  }

  image(token: Tokens.Image): string {
    return this.renderImage(token, false) ?? ''
  }

  private renderImage(token: Tokens.Image, block: boolean): string | undefined {
    const alt = escapeHtml(this.parser.parseInline(token.tokens, this.parser.textRenderer))
    const media = this.vaultMedia && localMarkdownMedia(token.href)
    if (!media) return block ? undefined : alt
    const src = escapeHtml(media.url)
    const label = alt || escapeHtml(media.name)
    if (media.kind === 'image') {
      const image = `<img src="${src}" alt="${label}" loading="lazy">`
      return block ? `<figure class="markdown-media">${image}</figure>\n` : image
    }
    const player = media.kind === 'video'
      ? `<video controls playsinline preload="metadata" src="${src}" aria-label="${label}"></video>`
      : `<audio controls preload="metadata" src="${src}" aria-label="${label}"></audio>`
    const caption = media.kind === 'audio' ? escapeHtml(media.name) : alt
    if (block) return `<figure class="markdown-media">${player}${caption ? `<figcaption dir="auto">${caption}</figcaption>` : ''}</figure>\n`
    return `<span class="markdown-inline-media">${player}${caption ? `<small dir="auto">${caption}</small>` : ''}</span>`
  }

  code(token: Tokens.Code): string {
    const language = (token.lang ?? '').trim().split(/\s+/)[0]
    if (language && this.blockRenderer) {
      // A plugin block renderer returns HTML that is already sanitized.
      const html = this.blockRenderer(language, token.text)
      if (typeof html === 'string') return `<div class="plugin-block" data-language="${escapeHtml(language.toLowerCase())}" dir="auto">${html}</div>\n`
    }
    return super.code(token).replace(/^<pre>/, '<pre dir="ltr">')
  }

  heading(token: Tokens.Heading): string {
    return super.heading(token).replace(/^<h[1-6]/, tag => tag + this.dirAttr(token.raw))
  }

  paragraph(token: Tokens.Paragraph): string {
    const image = token.tokens[0]
    if (this.vaultMedia && token.tokens.length === 1 && image.type === 'image') {
      const figure = this.renderImage(image as Tokens.Image, true)
      if (figure !== undefined) return figure
    }
    return super.paragraph(token).replace(/^<p>/, `<p${this.dirAttr(token.raw)}>`)
  }

  blockquote(token: Tokens.Blockquote): string {
    return super.blockquote(token).replace(/^<blockquote>/, `<blockquote${this.dirAttr(token.raw)}>`)
  }

  list(token: Tokens.List): string {
    const attr = this.dirAttr(token.raw)
    this.listDepth++
    try {
      return super.list(token).replace(/^<[ou]l/, tag => tag + attr)
    } finally {
      this.listDepth--
    }
  }

  listitem(token: Tokens.ListItem): string {
    const task = token.task ? ' class="task-list-item"' : ''
    return super.listitem(token).replace(/^<li>/, `<li${task}>`)
  }

  table(token: Tokens.Table): string {
    return `<div class="markdown-table"${this.dirAttr(token.raw)}>${super.table(numericColumnsAligned(token))}</div>\n`
  }

  tablecell(token: Tokens.TableCell): string {
    return super.tablecell(token)
  }
}

export function stripMarkdownPreview(source: string, limit = 450): string {
  // A detached template keeps any rendered elements inert while extracting text.
  const template = document.createElement('template')
  template.innerHTML = renderMarkdown(source, 'auto')
  for (const br of template.content.querySelectorAll('br')) br.replaceWith(' ')
  return (template.content.textContent ?? '')
    .replace(/^\s*(?:#{1,6}|>+|[-+*])\s+/gm, '')
    .replace(/\*{1,3}|~~|==/g, '')
    .replace(/\s+/gu, ' ')
    .trim()
    .slice(0, limit)
}

/**
 * Reference link definitions (`[id]: url`) in a stretch of Markdown. Only the
 * block pass runs: definitions are block-level, so inline text is never parsed.
 */
export function markdownReferences(text: string): Links | undefined {
  if (!/^ {0,3}\[[^\n]+\]:/m.test(text)) return undefined
  const lexer = new Lexer({ ...markdown.defaults })
  lexer.blockTokens(text.replace(/\r\n?/g, '\n'), [])
  return lexer.tokens.links
}

/**
 * Joins the definitions of consecutive stretches of one document, the first
 * definition of an id winning as it does in a single parse. Returns `previous`
 * itself when nothing changed, so blocks parsed against it stay memoized while
 * the writer types elsewhere.
 */
export function mergeReferences(previous: Links | undefined, parts: (Links | undefined)[]): Links | undefined {
  let merged: Links | undefined
  for (const part of parts) {
    if (!part) continue
    for (const id in part) {
      merged ??= {}
      merged[id] ??= part[id]
    }
  }
  if (!merged || !previous) return merged
  const ids = Object.keys(merged)
  if (ids.length !== Object.keys(previous).length) return merged
  for (const id of ids) {
    const before = previous[id]
    if (!before || before.href !== merged[id].href || before.title !== merged[id].title) return merged
  }
  return previous
}

// A figure, optionally signed, with a currency or a short unit: 4,120 · 18% · 22 min · $1.5k.
const NUMERIC_CELL = /^[-+\u2212]?[$\u20ac\u00a3]?\d[\d,.\s]*(?:%|[a-z]{1,3})?$/i

/** Aligns columns that hold only figures to the end edge, as editorial tables do. */
function numericColumnsAligned(token: Tokens.Table): Tokens.Table {
  const numeric = token.align.map((align, column) => {
    if (align) return false
    const cells = token.rows.map(row => row[column]?.text.trim() ?? '').filter(Boolean)
    return cells.length > 0 && cells.every(text => NUMERIC_CELL.test(text))
  })
  if (!numeric.some(Boolean)) return token
  const right = <T extends Tokens.TableCell>(cell: T, column: number): T => numeric[column] ? { ...cell, align: 'right' } : cell
  return {
    ...token,
    align: token.align.map((align, column) => numeric[column] ? 'right' : align),
    header: token.header.map(right),
    rows: token.rows.map(row => row.map(right)),
  }
}

/** How a rich (dialect-2, or laid out) document parses and resolves. */
export interface RichContext {
  layout: Layout
  direction: MarkdownDirection
  base?: ResolveBase
  title?: string
}

/** The rich context of a stored edzet_layout, or null for a classic document. */
export function richContext(layout: unknown, direction: MarkdownDirection, title = '', base?: ResolveBase): RichContext | null {
  if (!layout || typeof layout !== 'object' || (dialectOf(layout) !== 2 && !Object.keys(layout).length)) return null
  return { layout: parseLayout(layout).layout, direction, title, base }
}

export type MarkdownBlock = { start: number; end: number; raw: string; token: Token; block?: Block }

/** A wrapper whose children are edited one by one, or one editable unit. */
export type RichNode =
  | { type: 'wrapper'; block: Block; children: RichNode[] }
  | { type: 'unit'; index: number }

export interface RichDocument {
  units: MarkdownBlock[]
  tree: RichNode[]
  doc: Document
  resolved: Resolved
}

const WRAPPERS = new Set(['section', 'columns', 'callout', 'box', 'grid', 'keep', 'unknown', 'cell'])
const TOKEN_TYPES: Partial<Record<Block['kind'], string>> = { rule: 'hr', quote: 'blockquote', image: 'paragraph' }

function inlineText(nodes: Block['inlines']): string {
  return (nodes ?? []).map(node => node.children ? inlineText(node.children) : node.kind === 'footnoteRef' ? '' : node.text ?? '').join('')
}

function richToken(block: Block, raw: string): Token {
  if (block.kind === 'heading') {
    const label = inlineText(block.inlines).trim()
    return { type: 'heading', raw, depth: block.level ?? 1, text: label, tokens: [{ type: 'text', raw: label, text: label }] } as Token
  }
  return { type: TOKEN_TYPES[block.kind] ?? block.kind, raw, text: raw, tokens: [] } as unknown as Token
}

/** Parses a rich body into editable units (in source order) and the wrappers around them. */
export function richDocumentBlocks(text: string, context: RichContext): RichDocument {
  const doc = parse(text, context.layout, { direction: context.direction })
  const resolved = resolve(doc, context.base ?? {})
  const units: MarkdownBlock[] = []
  const unit = (start: number, end: number, block?: Block): RichNode => {
    const raw = text.slice(start, end).replace(/\n+$/, '')
    const token = block ? richToken(block, raw) : { type: 'def', raw, text: raw } as unknown as Token
    units.push({ start, end: start + raw.length, raw, token, block })
    return { type: 'unit', index: units.length - 1 }
  }
  const walk = (blocks: Block[] | undefined): RichNode[] => (blocks ?? []).map(block =>
    WRAPPERS.has(block.kind) ? { type: 'wrapper', block, children: walk(block.children) } : unit(block.start, block.end, block))
  const tree = walk(doc.blocks)
  // Footnote definitions are not in the flow, but the writer still edits them.
  const notes = Object.values(doc.footnotes ?? {}).map(note => {
    let start = 0
    for (let line = 1; line < note.line; line++) start = text.indexOf('\n', start) + 1
    const first = text.indexOf('\n', start)
    const end = Math.max(first < 0 ? text.length : first, ...(note.blocks ?? []).map(block => block.end))
    return { start, end }
  }).sort((a, b) => a.start - b.start)
  for (const note of notes) tree.push(unit(note.start, note.end))
  // Link definitions render nothing, yet must stay reachable.
  const defs = /^ {0,3}\[(?!\^)[^\]\n]+\]:[ \t]*\S.*$/gm
  for (let match = defs.exec(text); match; match = defs.exec(text)) {
    const at = match.index
    if (!units.some(item => at >= item.start && at < item.end)) tree.push(unit(at, at + match[0].length))
  }
  if (notes.length || units.some(item => !item.block)) {
    // Keep units in source order, and the tree's indexes with them.
    const order = units.map((_, index) => index).sort((a, b) => units[a].start - units[b].start)
    const position = new Map(order.map((from, to) => [from, to]))
    const sorted = order.map(index => units[index])
    const renumber = (nodes: RichNode[]) => {
      for (const node of nodes) {
        if (node.type === 'unit') node.index = position.get(node.index)!
        else renumber(node.children)
      }
    }
    renumber(tree)
    const first = (node: RichNode): number => node.type === 'unit' ? sorted[node.index].start : node.block.start
    tree.sort((a, b) => first(a) - first(b))
    units.splice(0, units.length, ...sorted)
  }
  return { units, tree, doc, resolved }
}

// The last few rich parses. The editor asks for the same text several times per change.
const richParses: { text: string; context: RichContext; parsed: RichDocument }[] = []

export function richParse(text: string, context: RichContext): RichDocument {
  const index = richParses.findIndex(item => item.context === context && item.text === text)
  if (index >= 0) {
    const hit = richParses[index]!
    if (index > 0) {
      richParses.splice(index, 1)
      richParses.unshift(hit)
    }
    return hit.parsed
  }
  const parsed = richDocumentBlocks(text, context)
  richParses.unshift({ text, context, parsed })
  richParses.length = Math.min(richParses.length, 6)
  return parsed
}

const mediaSource = /(<img class="ez-img" src=")([^"]*)(")/g

function vaultImages(html: string) {
  return html.replace(mediaSource, (whole, before: string, src: string, after: string) => {
    const media = localMarkdownMedia(src.replaceAll('&amp;', '&'))
    return media ? before + escapeHtml(media.url) + after : whole
  })
}

/** Citation library + formatting config passed into editor block rendering. */
export interface CitationRenderConfig {
  library: Library
  style?: StyleID | string
  locale?: string
  /** Optional precomputed cache key (busts cache when library, style, or locale changes). */
  key?: string
}

interface NormalizedCitations {
  library: Library
  style?: StyleID | string
  locale?: string
  key: string
}

function normalizeCitationInput(
  citations?: Library | CitationRenderConfig | null,
  citationStyle?: StyleID | string,
  citationLocale?: string,
): NormalizedCitations | null {
  if (!citations) return null
  const isConfig = 'library' in citations
  const library = isConfig ? citations.library : citations
  if (!library || !Array.isArray(library.items) || library.items.length === 0) return null
  const style = (isConfig ? citations.style : undefined) ?? citationStyle
  const locale = (isConfig ? citations.locale : undefined) ?? citationLocale
  const rawKey = isConfig && citations.key ? citations.key : JSON.stringify(library)
  const key = `${style ?? ''}\u0000${locale ?? ''}\u0000${rawKey}`
  return { library, style, locale, key }
}

const today = () => new Date().toISOString().slice(0, 10)
const CONTENTS = new Set(['toc', 'listOf', 'index', 'bibliography'])
const richBlockCache = new WeakMap<RichDocument, WeakMap<Block, { key: string; html: string }>>()
const richCitationsCache = new WeakMap<RichDocument, { key: string; resolved: DocumentCitations | null }>()

function resolveRichCitations(parsed: RichDocument, cites: NormalizedCitations): DocumentCitations | null {
  const hit = richCitationsCache.get(parsed)
  if (hit && hit.key === cites.key) return hit.resolved
  const resolved = resolveHTMLCitations(parsed.doc, cites.library, cites.style, cites.locale)
  richCitationsCache.set(parsed, { key: cites.key, resolved })
  return resolved
}

/** The HTML of one block of a parsed rich document, with vault images and document-wide citations resolved. */
export function renderRichBlock(
  parsed: RichDocument,
  block: Block,
  title = '',
  citations?: Library | CitationRenderConfig | null,
  citationStyle?: StyleID | string,
  citationLocale?: string,
): string {
  const date = today()
  const cites = normalizeCitationInput(citations, citationStyle, citationLocale)
  const citeKey = cites?.key ?? ''
  const key = `${title}\u0000${date}\u0000${mathEngineVersion()}\u0000${citeKey}`
  let byBlock = richBlockCache.get(parsed)
  const cached = byBlock?.get(block)
  if (cached && cached.key === key) return cached.html

  const resolvedCitations = cites ? resolveRichCitations(parsed, cites) : null
  const options: HTMLOptions = {
    title,
    date,
    citations: cites?.library,
    resolvedCitations,
    citationStyle: cites?.style,
    citationLocale: cites?.locale,
    citationTooltips: true,
    skipAutoBibliography: true,
  }
  let html: string
  if (CONTENTS.has(block.kind)) {
    // Contents & bibliography blocks inspect the whole document without rendering every block.
    html = vaultImages(renderContentsBlock(parsed.resolved, block, options).html)
  } else {
    const doc = { ...parsed.doc, blocks: [block] }
    html = vaultImages(renderHTML({ ...parsed.resolved, doc }, options).html)
  }
  // Never pin a pending math fallback into cache before lazy Temml finishes loading.
  if (isMathEngineLoaded() || !html.includes('ez-math-pending')) {
    if (!byBlock) richBlockCache.set(parsed, byBlock = new WeakMap())
    byBlock.set(block, { key, html })
  }
  return html
}

/** A whole rich document as the canvas shows it. */
export function renderRichDocument(
  text: string,
  context: RichContext,
  citations?: Library | CitationRenderConfig | null,
  citationStyle?: StyleID | string,
  citationLocale?: string,
): string {
  const parsed = richParse(text, context)
  const cites = normalizeCitationInput(citations, citationStyle, citationLocale)
  return vaultImages(renderHTML(parsed.resolved, {
    title: context.title,
    date: today(),
    bands: false,
    citations: cites?.library,
    citationStyle: cites?.style,
    citationLocale: cites?.locale,
  }).html)
}

interface ClassicCitationResolution {
  groups: CiteGroup[]
  result: FormatResult
  bibByKey: Map<string, string>
}

const classicCitationsCache = new Map<string, ClassicCitationResolution>()
const CLASSIC_BIB_BLOCK = /^ {0,3}:::bibliography(?:\{([^}\n]*)\})?[ \t]*(?:\n[ \t]*:::[ \t]*)?$/
const HTML_SKIP_SEGMENTS = /(<pre\b[^>]*>[\s\S]*?<\/pre>|<code\b[^>]*>[\s\S]*?<\/code>|<[^>]+>)/gi

function resolveClassicCitations(fullBody: string, cites: NormalizedCitations): ClassicCitationResolution {
  const cacheKey = `${cites.key}\u0000${fullBody}`
  const hit = classicCitationsCache.get(cacheKey)
  if (hit) {
    classicCitationsCache.delete(cacheKey)
    classicCitationsCache.set(cacheKey, hit)
    return hit
  }
  const groups = parseCitations(fullBody)
  const style = normalizeStyle(cites.style)
  const locale = cites.locale === 'auto' ? '' : (cites.locale ?? '')
  const result = formatDocument(cites.library, groups, { style, locale })
  const bibByKey = new Map<string, string>()
  for (const entry of result.bibliography) bibByKey.set(entry.id, entry.text)
  const resolved: ClassicCitationResolution = { groups, result, bibByKey }
  classicCitationsCache.set(cacheKey, resolved)
  if (classicCitationsCache.size > 6) {
    const oldest = classicCitationsCache.keys().next().value
    if (oldest !== undefined) classicCitationsCache.delete(oldest)
  }
  return resolved
}

function classicCiteTooltip(group: CiteGroup, bibByKey: Map<string, string>): string {
  const seen = new Set<string>()
  const lines: string[] = []
  for (const item of group.items) {
    if (!item.key || seen.has(item.key)) continue
    seen.add(item.key)
    lines.push(bibByKey.get(item.key) || `Missing reference: @${item.key}`)
  }
  return lines.join('\n')
}

function renderClassicBibliography(
  attrText: string,
  resolved: ClassicCitationResolution,
  cites: NormalizedCitations,
  direction: MarkdownDirection,
): string {
  const titleMatch = /\btitle\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s}]+))/.exec(attrText)
  const styleMatch = /\bstyle\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s}]+))/.exec(attrText)
  const explicitTitle = titleMatch ? (titleMatch[1] ?? titleMatch[2] ?? titleMatch[3] ?? '') : ''
  const overrideStyle = styleMatch ? (styleMatch[1] ?? styleMatch[2] ?? styleMatch[3] ?? '') : ''

  let res = resolved.result
  if (overrideStyle && validStyle(overrideStyle) && overrideStyle !== res.style) {
    const locale = cites.locale === 'auto' ? '' : (cites.locale ?? '')
    res = formatDocument(cites.library, resolved.groups, { style: overrideStyle, locale })
  }
  const heading = explicitTitle || res.heading || 'References'
  const secDir = direction === 'rtl' || direction === 'ltr' ? direction : res.dir
  if (!res.bibliography.length) {
    return `<section class="ez-bibliography ez-bibliography-empty" role="doc-bibliography" dir="${escapeHtml(secDir)}"><h2 class="ez-bib-title">${escapeHtml(heading)}</h2><p class="ez-bib-empty">Cited references will appear here.</p></section>\n`
  }
  let out = `<section class="ez-bibliography" role="doc-bibliography" dir="${escapeHtml(secDir)}">\n`
  if (heading) out += `<h2 class="ez-bib-title">${escapeHtml(heading)}</h2>\n`
  out += '<div class="ez-bib-list">\n'
  for (const entry of res.bibliography) {
    out += `<p class="ez-bib-entry ez-style-Bibliography" id="ez-ref-${escapeHtml(entry.id)}" data-ez-cite-key="${escapeHtml(entry.id)}" dir="${escapeHtml(entry.dir)}">${entry.html}</p>\n`
  }
  out += '</div>\n</section>\n'
  return out
}

/**
 * Renders a classic (dialect 1) Markdown block with live formatted citations
 * and :::bibliography support, or returns undefined when the block has no citations.
 */
export function renderClassicBlockWithCitations(
  fullBody: string,
  blockRaw: string,
  blockStart: number,
  direction: MarkdownDirection,
  vaultMedia = false,
  token?: Token,
  citations?: Library | CitationRenderConfig | null,
  citationStyle?: StyleID | string,
  citationLocale?: string,
): string | undefined {
  const cites = normalizeCitationInput(citations, citationStyle, citationLocale)
  if (!cites) return undefined
  const trimmed = blockRaw.trim()
  const bibMatch = CLASSIC_BIB_BLOCK.exec(trimmed)
  if (!bibMatch && !blockRaw.includes('@')) return undefined

  const resolved = resolveClassicCitations(fullBody, cites)
  if (bibMatch) {
    return renderClassicBibliography(bibMatch[1] ?? '', resolved, cites, direction)
  }

  const blockEnd = blockStart + blockRaw.length
  const targets: { index: number; group: CiteGroup }[] = []
  for (let i = 0; i < resolved.groups.length; i++) {
    const g = resolved.groups[i]!
    if (g.start >= blockStart && g.end <= blockEnd) {
      targets.push({ index: i, group: g })
    }
  }
  if (!targets.length) return undefined

  const baseHtml = renderMarkdown(blockRaw, direction, vaultMedia, token)
  let cursor = 0
  const notes: { id: string; label: string; html: string; dir: string }[] = []
  const parts = baseHtml.split(HTML_SKIP_SEGMENTS)
  for (let p = 0; p < parts.length && cursor < targets.length; p++) {
    // Odd indexes are <pre>, <code>, or HTML tags matched by the capturing group.
    if (p % 2 === 1) continue
    let segment = parts[p]!
    let out = ''
    let pos = 0
    while (cursor < targets.length) {
      const target = targets[cursor]!
      const needleRaw = target.group.raw
      const needleEsc = escapeHtml(needleRaw)
      let at = segment.indexOf(needleEsc, pos)
      let needleLen = needleEsc.length
      if (at < 0 && needleEsc !== needleRaw) {
        at = segment.indexOf(needleRaw, pos)
        needleLen = needleRaw.length
      }
      if (at < 0) break
      const rc = resolved.result.citations[target.index]
      if (!rc) break
      out += segment.slice(pos, at)
      const keys = target.group.items.map(item => item.key).join(',')
      if (rc.isNote) {
        const num = rc.noteNumber ?? target.index + 1
        const noteID = 'cite-' + num
        const label = String(num)
        notes.push({ id: noteID, label, html: rc.html, dir: rc.dir })
        out += `<sup class="ez-fnref ez-cite-fnref" id="ez-fnref-${escapeHtml(noteID)}" data-ez-keys="${escapeHtml(keys)}" title="${escapeHtml(rc.text)}"><a href="#ez-fn-${escapeHtml(noteID)}">${escapeHtml(label)}</a></sup>`
      } else {
        const cls = rc.missingKeys?.length ? 'ez-cite ez-cite-missing' : 'ez-cite'
        const tooltip = classicCiteTooltip(target.group, resolved.bibByKey)
        out += `<span class="${cls}" data-ez-keys="${escapeHtml(keys)}" dir="${escapeHtml(rc.dir)}"${tooltip ? ` title="${escapeHtml(tooltip)}"` : ''}>${rc.html}</span>`
      }
      pos = at + needleLen
      cursor++
    }
    if (pos > 0) parts[p] = out + segment.slice(pos)
  }

  let html = parts.join('')
  if (notes.length) {
    html += '<section class="ez-footnotes" role="doc-endnotes">\n<ol>\n'
    for (const n of notes) {
      html += `<li id="ez-fn-${escapeHtml(n.id)}"><span class="ez-note-label">${escapeHtml(n.label)}</span>\n<p class="ez-p" dir="${escapeHtml(n.dir)}">${n.html}</p>\n<a class="ez-backref" href="#ez-fnref-${escapeHtml(n.id)}" aria-label="Back to reference">↩</a></li>\n`
    }
    html += '</ol>\n</section>\n'
  }
  return html
}

const richFence = /<pre[^>]*><code class="language-([^"\s]+)"[^>]*>([\s\S]*?)<\/code><\/pre>\n?/g
const unescapeHtml = (text: string) => text.replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&quot;', '"')
  .replaceAll('&#34;', '"').replaceAll('&#39;', "'").replaceAll('&amp;', '&')

/** Plugin block renderers and markdown:afterRender over docmodel HTML, as for classic Markdown. */
export function withRichPlugins(html: string, direction: MarkdownDirection, source: string): string {
  const adapter = pluginAdapter
  if (!adapter) return html
  const next = adapter.hasBlockRenderers() ? html.replace(richFence, (whole, language: string, code: string) => {
    const name = unescapeHtml(language).toLowerCase()
    if (!adapter.hasBlockRenderer(name)) return whole
    const block = adapter.renderBlock(name, unescapeHtml(code).replace(/\n$/, ''))
    return block === null ? whole : `<div class="plugin-block" data-language="${escapeHtml(name)}" dir="auto">${block}</div>\n`
  }) : html
  return adapter.hasFilters() ? adapter.afterRender(next, { direction, document: true, source }) : next
}

export function markdownBlocks(text: string, links?: Links, rich?: RichContext | null): MarkdownBlock[] {
  if (rich) return richParse(text, rich).units
  let offset = 0
  const lexer = new Lexer({ ...markdown.defaults })
  if (links) Object.assign(lexer.tokens.links, links)
  return lexer.lex(text).flatMap(token => {
    const start = offset
    offset += token.raw.length
    if (token.type === 'space') return []
    // Keep the source's separators outside the editable range.
    const raw = token.raw.replace(/\n+$/, '')
    return [{ start, end: start + raw.length, raw, token }]
  })
}

export type OutlineHeading = { start: number; depth: number; label: string }

const OUTLINE_HEADING = /^ {0,3}#{1,3}(?:[ \t]|$)/u
const outlineParser = new Parser(markdown.defaults)

function outlineLabel(heading: Tokens.Heading): string {
  return outlineParser.parseInline(heading.tokens, outlineParser.textRenderer).trim() || '#'.repeat(heading.depth)
}

export function markdownOutline(text: string): OutlineHeading[] {
  return markdownBlocks(text).flatMap(({ token, start, raw }) => {
    if (token.type !== 'heading' || !OUTLINE_HEADING.test(raw)) return []
    const heading = token as Tokens.Heading
    return [{ start, depth: heading.depth, label: outlineLabel(heading) }]
  })
}

/** Whether a stretch of Markdown can hold an outline heading at all. */
export function mayHoldHeading(text: string): boolean {
  return /^ {0,3}#{1,3}(?:[ \t]|$)/mu.test(text)
}

// A heading's label, kept for as long as its parsed block lives.
const outlineLabels = new WeakMap<Token, string>()

/**
 * The outline of blocks that are already parsed, with `shift` added to each
 * offset. Nothing is parsed again and each label is worked out once per block,
 * so the outline costs nothing while the writer types in another block.
 */
export function blockOutline(blocks: readonly { start: number; raw: string; token: Token; block?: Block }[], shift = 0): OutlineHeading[] {
  const headings: OutlineHeading[] = []
  for (const { token, start, raw, block } of blocks) {
    // A rich heading's raw text may begin with its attribute line.
    if (token.type !== 'heading' || (block ? (block.level ?? 1) > 3 : !OUTLINE_HEADING.test(raw))) continue
    let label = outlineLabels.get(token)
    if (label === undefined) outlineLabels.set(token, label = outlineLabel(token as Tokens.Heading))
    headings.push({ start: start + shift, depth: (token as Tokens.Heading).depth, label })
  }
  return headings
}

type RenderOptions = typeof markdown.defaults & { async: false; renderer: MarkdownRenderer }

// One renderer and options object per direction and media mode. A renderer
// keeps no state between renders: list() restores listDepth in a finally.
const renderers = new Map<string, RenderOptions>()

function renderOptions(direction: MarkdownDirection, vaultMedia: boolean): RenderOptions {
  const key = direction + (vaultMedia ? ':media' : ':plain')
  let options = renderers.get(key)
  if (!options) {
    options = { ...markdown.defaults, async: false, gfm: true, breaks: true, renderer: new MarkdownRenderer(direction, vaultMedia) }
    renderers.set(key, options)
  }
  return options
}

// Rendered HTML of whole strings, most recently used last. Chat messages and
// previews render the same text again whenever the view updates.
const CACHE_ENTRIES = 256
const CACHE_TEXT_LIMIT = 32_000
const CACHE_CHARACTERS = 2_000_000
const rendered = new Map<string, string>()
let renderedCharacters = 0

// Rendered HTML of parsed blocks, which the editor keeps while their source is unchanged.
const renderedTokens = new WeakMap<Token, Map<string, string>>()

/** Entries and characters held by the render cache, for tests. */
export function markdownCacheSize() {
  return { entries: rendered.size, characters: renderedCharacters }
}

export function clearMarkdownCache() {
  rendered.clear()
  renderedCharacters = 0
}

export function renderMarkdown(text: string, direction: MarkdownDirection, vaultMedia = false, token?: Token): string {
  const options = renderOptions(direction, vaultMedia)
  if (token) {
    const mode = direction + (vaultMedia ? ':media' : ':plain')
    let byMode = renderedTokens.get(token)
    if (!byMode) renderedTokens.set(token, byMode = new Map())
    let html = byMode.get(mode)
    if (html === undefined) byMode.set(mode, html = markdown.parser([token], options))
    return html
  }
  if (text.length > CACHE_TEXT_LIMIT) return markdown.parse(text, options)
  const key = direction + (vaultMedia ? ':1:' : ':0:') + text
  const hit = rendered.get(key)
  if (hit !== undefined) {
    // Move to the end so the least recently used entry is evicted first.
    rendered.delete(key)
    rendered.set(key, hit)
    return hit
  }
  const html = markdown.parse(text, options)
  rendered.set(key, html)
  renderedCharacters += key.length + html.length
  for (const [oldest, value] of rendered) {
    if (rendered.size <= CACHE_ENTRIES && renderedCharacters <= CACHE_CHARACTERS) break
    rendered.delete(oldest)
    renderedCharacters -= oldest.length + value.length
  }
  return html
}

/** Renders a fenced code block of a language a plugin claims, or returns null. */
export type CodeBlockRenderer = (language: string, source: string) => string | null

/**
 * The plugin side of rendering, registered by the plugin runtime host
 * (MarkdownContent.svelte) so this module stays free of runtime imports.
 */
export interface MarkdownPluginAdapter {
  /** Whether any plugin renders this fence language. */
  hasBlockRenderer(language: string): boolean
  /** Whether any plugin renders fenced blocks at all. */
  hasBlockRenderers(): boolean
  renderBlock: CodeBlockRenderer
  beforeRender(source: string, context: { direction: MarkdownDirection; document: boolean }): string
  /** Must return sanitized HTML. */
  afterRender(html: string, context: { direction: MarkdownDirection; document: boolean; source: string }): string
  /** Whether a markdown:beforeRender or markdown:afterRender filter is registered. */
  hasFilters(): boolean
}

let pluginAdapter: MarkdownPluginAdapter | null = null

export function registerMarkdownPlugins(adapter: MarkdownPluginAdapter | null) {
  pluginAdapter = adapter
}

const FENCE = /^ {0,3}(`{3,}|~{3,})[ \t]*([^\s`]+)/gmu

/** Whether the Markdown holds a fence whose language a plugin renders. */
export function hasPluginBlocks(text: string): boolean {
  const adapter = pluginAdapter
  if (!adapter?.hasBlockRenderers()) return false
  FENCE.lastIndex = 0
  for (let match = FENCE.exec(text); match; match = FENCE.exec(text)) {
    if (adapter.hasBlockRenderer(match[2].toLowerCase())) return true
  }
  return false
}

/**
 * Markdown rendered as the canvas shows it: markdown:beforeRender, plugin
 * block renderers for fenced code, and a sanitized markdown:afterRender. The
 * HTML view and HTML/PDF export use this for the same output as the editor.
 */
export function renderMarkdownWithPlugins(text: string, direction: MarkdownDirection, vaultMedia = false, token?: Token): string {
  const adapter = pluginAdapter
  if (!adapter) return renderMarkdown(text, direction, vaultMedia, token)
  const filters = adapter.hasFilters()
  const context = { direction, document: vaultMedia }
  const source = filters ? adapter.beforeRender(text, context) : text
  let html: string
  if (hasPluginBlocks(source)) {
    // Plugin output can change at any time, so it is never cached.
    const options = { ...renderOptions(direction, vaultMedia), renderer: new MarkdownRenderer(direction, vaultMedia, adapter.renderBlock) }
    html = source === text && token ? markdown.parser([token], options) : markdown.parse(source, options)
  } else {
    html = renderMarkdown(source, direction, vaultMedia, source === text ? token : undefined)
  }
  return filters ? adapter.afterRender(html, { ...context, source }) : html
}
