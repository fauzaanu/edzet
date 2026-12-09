import { ExportService } from '../../../bindings/edzet/internal/desktop'
import type { ExportFormat } from '../../../bindings/edzet/internal/model'

export const exportDocument = (documentId: string, format: ExportFormat) =>
  ExportService.ExportDocument({ documentId, format, destination: '' })

/** Exports with publication CSS that plugins changed through the html:css filter. */
export const exportStyled = (documentId: string, format: ExportFormat, css: string) =>
  ExportService.ExportDocumentStyled({ documentId, format, destination: '' }, css)

/** Saves content a plugin export format produced, at a path the user picks. */
export const exportCustom = ExportService.SaveCustomExport

export const previewHTML = ExportService.PreviewHTML

export const printDocument = ExportService.PrintDocument

export const openExportedFile = ExportService.OpenExportedFile
export const revealExportedFile = ExportService.RevealExportedFile
export const exportPlatform = ExportService.Platform

/**
 * Exports HTML or PDF with what the export pipeline prepared: publication CSS
 * (null keeps the backend's), HTML rendered by the webview so plugin renderers
 * appear in the file ('' lets the backend render), head tags from the
 * html:head filter and a changed title (null keeps the saved one). Go
 * sanitizes the CSS, the HTML and the head tags again.
 */
export const exportRendered = (documentId: string, format: ExportFormat, css: string | null, renderedHTML: string,
  headHTML = '', title: string | null = null) =>
  ExportService.ExportDocumentRendered({ documentId, format, destination: '' }, css, renderedHTML, headHTML, title)

/** Exports Markdown or DOCX from a Markdown body that plugins filtered. The saved document is not changed. */
export const exportMarkdown = (documentId: string, format: ExportFormat, body: string, title: string | null = null) =>
  ExportService.ExportDocumentMarkdown({ documentId, format, destination: '' }, body, title)

/** Saves binary plugin output. Resolves to an empty path when the user cancels. */
export const saveCustomExportBytes = (defaultName: string, ext: string, base64Data: string) =>
  ExportService.SaveCustomExportBytes(defaultName, ext, base64Data)
