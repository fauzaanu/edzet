import { ExportService } from '../../../bindings/fusedocs/internal/desktop'
import type { ExportFormat } from '../../../bindings/fusedocs/internal/model'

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
