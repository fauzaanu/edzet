import { Lexer, Marked, Parser, Renderer, type Token, type Tokens, type Links } from 'marked'
import { localMarkdownMedia } from './media'
import { detectBlockDirection } from './editor/direction'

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

export function markdownBlocks(text: string, links?: Links) {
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
export function blockOutline(blocks: readonly { start: number; raw: string; token: Token }[], shift = 0): OutlineHeading[] {
  const headings: OutlineHeading[] = []
  for (const { token, start, raw } of blocks) {
    if (token.type !== 'heading' || !OUTLINE_HEADING.test(raw)) continue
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
