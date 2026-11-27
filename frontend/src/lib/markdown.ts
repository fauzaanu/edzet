import { marked, Renderer, type Tokens } from 'marked'

export type MarkdownDirection = 'rtl' | 'auto'

export function safeMarkdownLink(url: string): boolean {
  return /^(https?:\/\/|mailto:)/i.test(url)
}

function escapeHtml(text: string): string {
  return text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;').replaceAll("'", '&#39;')
}

class MarkdownRenderer extends Renderer {
  private readonly blockDirection: string

  constructor(direction: MarkdownDirection) {
    super()
    this.blockDirection = direction === 'auto' ? ' dir="auto"' : ''
  }

  html(token: Tokens.HTML | Tokens.Tag): string {
    const escaped = escapeHtml(token.text)
    return token.block ? `<p class="literal-html"${this.blockDirection}>${escaped}</p>\n` : escaped
  }

  link(token: Tokens.Link): string {
    if (!safeMarkdownLink(token.href)) return this.parser.parseInline(token.tokens)
    return super.link(token).replace(/^<a /, '<a target="_blank" rel="noopener noreferrer" ')
  }

  image(token: Tokens.Image): string {
    return escapeHtml(this.parser.parseInline(token.tokens, this.parser.textRenderer))
  }

  code(token: Tokens.Code): string {
    return super.code(token).replace(/^<pre>/, '<pre dir="ltr">')
  }

  heading(token: Tokens.Heading): string {
    return super.heading(token).replace(/^<h[1-6]/, tag => tag + this.blockDirection)
  }

  paragraph(token: Tokens.Paragraph): string {
    return super.paragraph(token).replace(/^<p>/, `<p${this.blockDirection}>`)
  }

  blockquote(token: Tokens.Blockquote): string {
    return super.blockquote(token).replace(/^<blockquote>/, `<blockquote${this.blockDirection}>`)
  }

  list(token: Tokens.List): string {
    return super.list(token).replace(/^<[ou]l/, tag => tag + this.blockDirection)
  }

  listitem(token: Tokens.ListItem): string {
    const task = token.task ? ' class="task-list-item"' : ''
    return super.listitem(token).replace(/^<li>/, `<li${this.blockDirection}${task}>`)
  }

  table(token: Tokens.Table): string {
    return `<div class="markdown-table"${this.blockDirection}>${super.table(token)}</div>\n`
  }

  tablecell(token: Tokens.TableCell): string {
    return super.tablecell(token).replace(/^<t[hd]/, tag => tag + this.blockDirection)
  }
}

export function renderMarkdown(text: string, direction: MarkdownDirection): string {
  return marked.parse(text, {
    async: false,
    gfm: true,
    breaks: true,
    renderer: new MarkdownRenderer(direction),
  })
}
