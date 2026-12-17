import { FileCode, FileText, FileType } from '@lucide/svelte'
import { ExportFormat } from '../api/workspace'
import { designPDFFormat, htmlDesign } from '../htmlDesign/feature.svelte'

const plain = [
  { id: ExportFormat.ExportMarkdown, badge: 'markdown', name: 'markdownExport', extension: 'MD', icon: FileText },
  { id: ExportFormat.ExportDOCX, badge: 'word', name: 'wordExport', extension: 'DOCX', icon: FileType },
  { id: ExportFormat.ExportHTML, badge: 'html', name: 'htmlExport', extension: 'HTML', icon: FileCode },
] as const
const markdownPDF = { id: ExportFormat.ExportPDF, badge: 'pdf', name: 'markdownPDFExport', extension: 'PDF', icon: FileText,
  detail: 'Plain Markdown layout' } as const
// The designed PDF belongs to the HTML Design plugin.
export function documentFormats() {
  return htmlDesign.enabled ? [...plain, designPDFFormat, markdownPDF] : [...plain, markdownPDF]
}
