// The page preview document: the same stylesheet layers, page template and
// band templates Go writes for PDF (internal/export/rich_html.go), paginated
// by the same script.
import { documentCSS, paginateJS } from '../docmodel/assets'
import { layoutCSS } from '../docmodel/css'
import { renderHTML } from '../docmodel/html'
import type { Layout } from '../docmodel/layout'
import { escapeHTML } from '../docmodel/safety'
import { borderCSS, parseBorder } from '../docmodel/values'
import { withFallback } from './documentType'
import type { RichDocument } from '../markdown'

const pt = (twips: number) => twips / 20 + 'pt'
const tw = (twips: number) => twips + 'tw'

function pagedCSS(page: Layout['page']) {
  return `@page { size: ${pt(page.width)} ${pt(page.height)}; margin: 0; }
html, body { margin: 0; padding: 0; }
.ez-pages { margin: 0; padding: 0; }
.ez-page { background: var(--ez-page-background, #ffffff); }
.ez-page-header, .ez-page-footer { display: block; }
.ez-page-header > .ez-header, .ez-page-footer > .ez-footer { display: flex; gap: 1em; }
.ez-page-header > * > *, .ez-page-footer > * > * { flex: 1; }
.ez-band-center { text-align: center; }
.ez-band-end { text-align: end; }
.ez-header[data-ez-rule="true"] { border-block-end: 0.75pt solid; }
.ez-footer[data-ez-rule="true"] { border-block-start: 0.75pt solid; }
.ez-page-footnotes { margin-block-start: 0.5em; }`
}

export function pageConfig(layout: Layout, direction: string | undefined, image?: (path: string) => string) {
  const page = layout.page
  const m = page.margins
  const config: Record<string, unknown> = {
    width: tw(page.width), height: tw(page.height),
    margin: { top: tw(m.top), end: tw(m.end), bottom: tw(m.bottom), start: tw(m.start) },
    headerOffset: tw(m.header), footerOffset: tw(m.footer),
    differentFirst: !!(layout.headers?.first || layout.footers?.first),
    evenOdd: !!(layout.headers?.even || layout.footers?.even),
    pageStart: Math.max(1, layout.numbering.pages.start ?? 1),
    pageFormat: layout.numbering.pages.format ?? '',
    pageGap: '16px',
  }
  if (direction === 'rtl' || direction === 'ltr') config.direction = direction
  if (page.columns.count > 1) Object.assign(config, { columns: page.columns.count, gap: tw(page.columns.gap), rule: !!page.columns.rule })
  const border = page.border ? parseBorder(page.border.line) : null
  if (border && !border.none) config.border = borderCSS(border)
  const mark = layout.watermark
  if (mark && (mark.text || mark.image)) {
    config.watermark = {
      ...(mark.text && { text: mark.text }), ...(mark.image && image && { image: image(mark.image) }),
      ...(mark.opacity && { opacity: mark.opacity }), ...(mark.angle && { angle: mark.angle }), ...(mark.color && { color: mark.color }),
    }
  }
  return config
}

export function bandTemplates(parsed: RichDocument, title: string, date: string): string {
  const { doc, resolved } = parsed
  let out = ''
  for (const kind of ['header', 'footer'] as const) {
    const bands = kind === 'header' ? doc.layout.headers : doc.layout.footers
    for (const variant of ['default', 'first', 'even']) {
      const band = bands?.[variant]
      if (!band) continue
      const name = kind + ':' + variant
      if (band.none) { out += `<div data-ez-band="${name}" data-ez-none="true"></div>`; continue }
      const one = { default: band }
      const layout = { ...doc.layout, headers: kind === 'header' ? one : undefined, footers: kind === 'footer' ? one : undefined }
      const html = renderHTML({ ...resolved, doc: { ...doc, blocks: [], footnotes: undefined, layout } }, { title, date, bands: true }).html
      const start = html.indexOf('<' + kind)
      const end = html.lastIndexOf('</' + kind + '>')
      if (start >= 0 && end > start) out += `<div data-ez-band="${name}">${html.slice(start, end + kind.length + 3)}</div>`
    }
  }
  return out
}

// Reports the clicked words so the editor can open their block. Links stay put.
const clickScript = `addEventListener('click', function (event) {
  event.preventDefault();
  var el = event.target.closest && event.target.closest('p, h1, h2, h3, h4, h5, h6, li, td, th, pre, figcaption, figure');
  if (el) parent.postMessage({ edzetPreview: (el.textContent || '').trim().slice(0, 120) }, '*');
});`

export function previewDocument(parsed: RichDocument, options: { title: string; date: string; css?: string; image?: (path: string) => string }): string {
  const { doc, resolved } = parsed
  const absolute = options.image
  let body = renderHTML(resolved, { title: options.title, date: options.date }).html
  if (absolute) body = body.replace(/(<img class="ez-img" src=")([^"]*)(")/g, (_m, a: string, src: string, b: string) => a + escapeHTML(absolute(src)) + b)
  const style = (css: string) => '<style>\n' + css.replace(/<\//g, '<\\/') + '\n</style>'
  const config = JSON.stringify(pageConfig(doc.layout, doc.direction, absolute))
  const script = (source: string) => '<script>' + source.replace(/<\/script/gi, '<\\/script') + '</' + 'script>'
  return '<!doctype html><html dir="' + (doc.direction ?? 'auto') + '"><head><meta charset="utf-8">' +
    style(documentCSS) + style(withFallback(layoutCSS(resolved))) + style(pagedCSS(doc.layout.page)) + (options.css ? style(options.css) : '') +
    style('@media screen { body { background: #8a8a8a; padding: 16px 0; } .ez-page { margin-inline: auto; box-shadow: 0 1px 6px #0006; cursor: pointer; } }') +
    '</head><body><template id="ez-pages" data-config="' + escapeHTML(config) + '" data-auto="true">' +
    bandTemplates(parsed, options.title, options.date) + '</template>' + body + script(paginateJS) + script(clickScript) + '</body></html>'
}

/** The block whose words were clicked in the preview, as a body offset. */
export function findClicked(parsed: RichDocument, words: string, title: string): number | null {
  const squash = (text: string) => text.replace(/<[^>]*>/g, '').replace(/&[#a-z0-9]+;/gi, '').replace(/[^\p{L}\p{M}\p{N}]/gu, '')
  const wanted = squash(words).slice(0, 40)
  if (!wanted) return null
  for (const unit of parsed.units) {
    if (!unit.block || unit.block.kind === 'toc') continue
    const html = renderHTML({ ...parsed.resolved, doc: { ...parsed.doc, blocks: [unit.block] } }, { title }).html
    if (squash(html).includes(wanted)) return unit.start
  }
  return null
}
