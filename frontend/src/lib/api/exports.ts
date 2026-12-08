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

/** Exports with HTML rendered by the webview, so plugin renderers appear in the file. */
export const exportRendered = (documentId: string, format: ExportFormat, css: string | null, renderedHTML: string) =>
  ExportService.ExportDocumentRendered({ documentId, format, destination: '' }, css, renderedHTML)

/** Saves binary plugin output. Resolves to an empty path when the user cancels. */
export const saveCustomExportBytes = (defaultName: string, ext: string, base64Data: string) =>
  ExportService.SaveCustomExportBytes(defaultName, ext, base64Data)
