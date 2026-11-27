import { ExportService } from '../../../bindings/fusedocs/internal/desktop'
import type { ExportFormat } from '../../../bindings/fusedocs/internal/model'

export const exportDocument = (documentId: string, format: ExportFormat) =>
  ExportService.ExportDocument({ documentId, format, destination: '' })

export const previewHTML = ExportService.PreviewHTML

export const printDocument = ExportService.PrintDocument
