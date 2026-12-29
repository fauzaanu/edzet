// The one export pipeline. The top bar's Export menu and the Files sidebar's
// row menu both call exportDocumentUnified, so a document exports the same
// way from either place: the same plugin filters, block renderers, publication
// CSS and head tags, in the same order.
//
// For HTML, PDF and designed PDF:
//   export:before -> markdown:beforeRender -> Markdown -> plugin block
//   renderers -> markdown:afterRender -> sanitize -> html:css -> html:head
//   -> sanitize -> Go (which sanitizes again) -> export:after
// For Markdown and DOCX there is no HTML and no head, so only export:before
// and markdown:beforeRender apply; markdown:afterRender, html:css and
// html:head do not run.
import { exportDocument, exportMarkdown, exportRendered } from '../api/exports'
import { ExportFormat, type Document } from '../api/workspace'
import { writing } from '../api/writing'
import { dialectOf, parse, parseLayout, renderHTML, resolve } from '../docmodel'
import { ensureMathEngine } from '../docmodel/math'
import { exportCSS } from '../htmlDesign/feature.svelte'
import { renderMarkdown } from '../markdown'
import { hooks, pluginDocument } from '../plugins/core.svelte'
import { applyExportBefore } from '../plugins/hooks'
import { plugins, type ExportFormatEntry } from '../plugins/runtime.svelte'
import { sanitizeHeadHTML, sanitizePluginHTML } from '../plugins/sanitize'
import { editor } from '../stores/editor.svelte'

/** What export:before filters receive and may return changed. Returning false or null, or setting cancel, stops the export. */
export interface ExportBefore {
  documentId: string
  format: string
  title: string
  /** The Markdown body. */
  content: string
  /** The saved publication CSS. */
  htmlCss: string
  /** Head tags for HTML and PDF output. Only inert meta and link tags are kept. */
  headTags: string
  cancel?: boolean
}

export type ExportOutcome =
  | { status: 'saved'; path: string; filename: string }
  /** A plugin's export:before filter stopped the export. */
  | { status: 'cancelled' }
  /** The user closed the save dialog. */
  | { status: 'dismissed' }
  /** The open document has edits that could not be saved first. */
  | { status: 'unsaved' }

/** What an export sends to Go, after every filter ran. */
export interface PreparedExport {
  documentId: string
  format: ExportFormat
  /** The changed title, or null when it is the saved one. */
  title: string | null
  /** The Markdown body after export:before and markdown:beforeRender. */
  markdown: string
  /** Whether plugins changed the Markdown body. */
  markdownChanged: boolean
  /** HTML rendered by the webview, or '' when Go renders the saved body itself. */
  html: string
  /** The publication CSS to send, or null to keep the backend's. */
  css: string | null
  /** Sanitized head tags, or ''. */
  head: string
}

type Direction = 'rtl' | 'ltr' | 'auto'
type Layout = Record<string, unknown> | null | undefined
type Source = Pick<Document, 'id' | 'title' | 'body'> & { htmlCss?: string | null; direction?: string; layout?: Layout }

/**
 * Whether a document renders through the docmodel engines: dialect 2, or any
 * edzet_layout. Classic dialect-1 documents without a layout keep the classic
 * Markdown renderer, exactly as Go does (export.Document.Rich).
 */
export function richDocument(layout: Layout): boolean {
  return !!layout && (dialectOf(layout) === 2 || Object.keys(layout).length > 0)
}

const today = () => {
  const d = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate())
}

/** Renders a rich document with the TypeScript docmodel, the twin of Go's renderer. */
export function renderRich(markdown: string, layout: Layout, options: { direction: Direction; title?: string; bands?: boolean; date?: string }): string {
  const parsed = parseLayout(layout ?? {})
  const doc = parse(markdown, parsed.layout, { direction: options.direction })
  return renderHTML(resolve(doc), { title: options.title, date: options.date ?? today(), bands: options.bands }).html
}

const renderedFormats: readonly string[] = [ExportFormat.ExportHTML, ExportFormat.ExportPDF, ExportFormat.ExportHTMLPDF]
const markdownFormats: readonly string[] = [ExportFormat.ExportMarkdown, ExportFormat.ExportDOCX]

/** Whether plugins change how Markdown renders, so the file must carry the webview's rendering. */
const pluginRendering = () => plugins.blockRenderers.length > 0 ||
  hooks.hasFilter('markdown:beforeRender') || hooks.hasFilter('markdown:afterRender')

const entities: Record<string, string> = { '&amp;': '&', '&lt;': '<', '&gt;': '>', '&quot;': '"', '&#39;': "'" }
const unescapeCode = (text: string) => text.replace(/&(?:amp|lt|gt|quot|#39);/g, entity => entities[entity])
const fencedBlock = /<pre[^>]*><code class="language-([^"\s]+)"[^>]*>([\s\S]*?)<\/code><\/pre>\n?/g

/** Replaces each fenced code block whose language a plugin renders with that plugin's sanitized output. */
function renderPluginBlocks(html: string) {
  if (!plugins.blockRenderers.length) return html
  return html.replace(fencedBlock, (whole, language: string, code: string) => {
    const name = unescapeCode(language).toLowerCase()
    const block = plugins.renderBlock(name, unescapeCode(code).replace(/\n$/, ''))
    return block === null ? whole
      : '<div class="plugin-block" data-language="' + name.replace(/[^a-z0-9_+#.-]/g, '') + '" dir="auto">' + block + '</div>\n'
  })
}

function filterMarkdown(source: string, context: Record<string, unknown>) {
  const filtered: unknown = hooks.applyFiltersSync('markdown:beforeRender', source, context)
  return typeof filtered === 'string' ? filtered : source
}

/** Renders Markdown the way the canvas shows it, for a file: plugin block renderers, then a sanitized markdown:afterRender. */
function renderForExport(markdown: string, context: Record<string, unknown> & { direction: Direction }, rich?: { layout: Layout; title: string; bands: boolean }) {
  const html = renderPluginBlocks(rich
    ? renderRich(markdown, rich.layout, { direction: context.direction, title: rich.title, bands: rich.bands })
    : renderMarkdown(markdown, context.direction, true))
  const output: unknown = hooks.applyFiltersSync('markdown:afterRender', html, { ...context, source: markdown })
  return sanitizePluginHTML(typeof output === 'string' ? output : html)
}

/**
 * Runs every plugin filter for one export and returns what to send to Go, or
 * null when export:before cancelled it. It saves nothing and opens no dialog.
 */
export async function prepareExport(document: Source, format: ExportFormat): Promise<PreparedExport | null> {
  const initial: ExportBefore = { documentId: document.id, format, title: document.title, content: document.body,
    htmlCss: document.htmlCss ?? '', headTags: '' }
  const filtered = await applyExportBefore(hooks, initial)
  if (!filtered) return null
  const text = (value: unknown, fallback: string) => typeof value === 'string' ? value : fallback
  const title = text(filtered.title, initial.title)
  const content = text(filtered.content, initial.content)
  const htmlCss = text(filtered.htmlCss, initial.htmlCss)
  const direction: Direction = document.direction === 'rtl' || document.direction === 'ltr' ? document.direction : 'auto'
  const context = { direction, document: true, purpose: 'export', format, documentId: document.id }
  const prepared: PreparedExport = { documentId: document.id, format, title: title === initial.title ? null : title,
    markdown: content, markdownChanged: content !== initial.content, html: '', css: null, head: '' }

  if (renderedFormats.includes(format)) {
    // Go renders the saved body itself unless a plugin changed the Markdown or how it renders.
    if (pluginRendering() || prepared.markdownChanged) {
      prepared.markdown = filterMarkdown(content, context)
      const rich = richDocument(document.layout)
        ? { layout: document.layout, title, bands: format === ExportFormat.ExportHTML }
        : undefined
      if (rich && prepared.markdown.includes('$')) {
        await ensureMathEngine().catch(() => undefined)
      }
      prepared.html = renderForExport(prepared.markdown, context, rich)
    }
    prepared.css = await exportCSS(format, { id: document.id, htmlCss })
    const head: unknown = await hooks.applyFilters<unknown>('html:head', text(filtered.headTags, ''),
      { documentId: document.id, format, title })
    prepared.head = sanitizeHeadHTML(head)
  } else if (markdownFormats.includes(format)) {
    prepared.markdown = filterMarkdown(content, context)
    prepared.markdownChanged = prepared.markdown !== initial.content
  }
  return prepared
}

/** Hands a prepared export to Go, which shows the save dialog and writes the file. */
function send(prepared: PreparedExport) {
  const { documentId, format, title } = prepared
  if (renderedFormats.includes(format)) return exportRendered(documentId, format, prepared.css, prepared.html, prepared.head, title)
  if (markdownFormats.includes(format) && (prepared.markdownChanged || title !== null)) {
    return exportMarkdown(documentId, format, prepared.markdown, title)
  }
  return exportDocument(documentId, format)
}

/**
 * Exports a document in a built-in or plugin format. Unsaved edits of the open document
 * are saved first, and the export always reads the saved document, so the
 * file matches what Go has on disk whichever menu started it.
 */
export async function exportDocumentUnified(target: { id: string }, format: ExportFormat | ExportFormatEntry): Promise<ExportOutcome> {
  let source: Document
  if (editor.draft?.document.id === target.id) {
    if (!await editor.flush()) return { status: 'unsaved' }
    source = editor.draft?.document.id === target.id ? editor.draft.document : await writing.GetDocument(target.id)
  } else {
    source = await writing.GetDocument(target.id)
  }
  if (typeof format !== 'string') {
    const file = await plugins.runExportFormat(format, pluginDocument(source))
    if (!file) return { status: 'dismissed' }
    void hooks.doAction('export:after', { documentId: target.id, format: format.key, ...file })
    return { status: 'saved', ...file }
  }
  const prepared = await prepareExport(source, format)
  if (!prepared) return { status: 'cancelled' }
  const result = await send(prepared)
  if (result.cancelled || !result.path) return { status: 'dismissed' }
  const file = { path: result.path, filename: result.filename }
  void hooks.doAction('export:after', { documentId: target.id, format, ...file })
  return { status: 'saved', ...file }
}
