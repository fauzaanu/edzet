import { Events } from '@wailsio/runtime'
import { ExportService } from '../../../bindings/edzet/internal/desktop'
import type { PickedMailMergeFile } from '../../../bindings/edzet/internal/desktop/models'
import type {
  ConfigureMailMergeRequest,
  ConvertToMergeFieldsRequest,
  ConvertToMergeFieldsResult,
  InspectMailMergeRequest,
  MailMergeExportRequest,
  MailMergeExportResult,
  MailMergeInspection,
  MailMergePreview,
  MailMergeSource,
  MergeFieldConversion,
  PreviewMailMergeRequest,
} from '../../../bindings/edzet/internal/app/models'
import type { MergeFieldInfo } from '../../../bindings/edzet/internal/docmodel/models'
import type { Config as MailMergeConfig, FieldMappingStatus } from '../../../bindings/edzet/internal/mailmerge/models'
import type { ExportFormat } from '../../../bindings/edzet/internal/model'

export type {
  ConfigureMailMergeRequest,
  ConvertToMergeFieldsRequest,
  ConvertToMergeFieldsResult,
  FieldMappingStatus,
  InspectMailMergeRequest,
  MailMergeConfig,
  MailMergeExportRequest,
  MailMergeExportResult,
  MailMergeInspection,
  MailMergePreview,
  MailMergeSource,
  MergeFieldConversion,
  MergeFieldInfo,
  PickedMailMergeFile,
  PreviewMailMergeRequest,
}

export interface MailMergeProgress {
  done: number
  total: number
}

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

export const inspectMailMerge = (req: InspectMailMergeRequest) =>
  ExportService.InspectMailMerge(req)

export const previewMailMergeRecord = (req: PreviewMailMergeRequest) =>
  ExportService.PreviewMailMergeRecord(req)

export const configureMailMerge = (req: ConfigureMailMergeRequest) =>
  ExportService.ConfigureMailMerge(req)

export const convertToMergeFields = (req: ConvertToMergeFieldsRequest) =>
  ExportService.ConvertToMergeFields(req)

export const pickMailMergeSource = () =>
  ExportService.PickMailMergeSource()

export const exportMailMerge = (req: MailMergeExportRequest) =>
  ExportService.ExportMailMerge(req)

/** Subscribes to desktop mail merge export progress events (`{ done, total }`). */
export function onMailMergeProgress(listener: (progress: MailMergeProgress) => void) {
  return Events.On('mailmerge:progress', event => {
    const data = event?.data as MailMergeProgress | undefined
    if (data && typeof data.done === 'number' && typeof data.total === 'number') {
      listener({ done: data.done, total: data.total })
    }
  })
}
