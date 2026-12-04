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
  private listDepth = 0

  constructor(direction: MarkdownDirection, vaultMedia: boolean) {
    super()
    this.autoDirection = direction === 'auto'
    this.vaultMedia = vaultMedia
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

export function markdownReferences(text: string): Links | undefined {
  if (/^ {0,3}\[[^\n]+\]:/m.test(text)) return markdown.lexer(text).links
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

export function markdownOutline(text: string): OutlineHeading[] {
  const parser = new Parser(markdown.defaults)
  return markdownBlocks(text).flatMap(({ token, start, raw }) => {
    if (token.type !== 'heading' || !/^ {0,3}#{1,3}(?:[ \t]|$)/u.test(raw)) return []
    const heading = token as Tokens.Heading
    return [{ start, depth: heading.depth,
      label: parser.parseInline(heading.tokens, parser.textRenderer).trim() || '#'.repeat(heading.depth) }]
  })
}

export function renderMarkdown(text: string, direction: MarkdownDirection, vaultMedia = false, token?: Token): string {
  const options = { ...markdown.defaults, async: false as const, gfm: true, breaks: true,
    renderer: new MarkdownRenderer(direction, vaultMedia) }
  return token ? markdown.parser([token], options) : markdown.parse(text, options)
}
