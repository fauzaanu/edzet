// HTML Design belongs to the built-in html-design plugin, which starts
// enabled. Everything it adds lives in this folder and shows only while the
// plugin is enabled: the HTML view (HTMLDesign.svelte) with its CSS editor and
// Design with AI, the masthead HTML toggle, the designed PDF export format and
// the saved design as the base of HTML exports. Turning the plugin off keeps
// each document's saved design, so turning it on again restores it.
import { FileCode } from '@lucide/svelte'
import { ExportFormat } from '../api/workspace'
import { filterPublicationCSS } from '../plugins/core.svelte'
import { plugins } from '../plugins/runtime.svelte'

export const HTML_DESIGN_PLUGIN = 'html-design'

/** Whether a plugin registry has HTML Design enabled and loadable. */
export function designEnabledIn(list: readonly { id: string; enabled: boolean; error?: string }[]) {
  return list.some(plugin => plugin.id === HTML_DESIGN_PLUGIN && plugin.enabled && !plugin.error)
}

class HTMLDesignFeature {
  /** Follows the plugin registry, so views update when the plugin is toggled. */
  get enabled() { return designEnabledIn(plugins.list) }
}

export const htmlDesign = new HTMLDesignFeature()

/** The designed PDF export format, listed only while HTML Design is enabled. */
export const designPDFFormat = {
  id: ExportFormat.ExportHTMLPDF, badge: 'design', name: 'designPDFExport', extension: 'PDF', icon: FileCode,
  detail: 'Designed with HTML theme',
} as const

/**
 * The publication CSS an export sends in place of the stored one. Only HTML
 * and designed PDF exports use publication CSS. Plugins may extend it through
 * the html:css filter. The saved design is the base only while HTML Design is
 * enabled. Resolves to null when nothing changed, so the backend decides.
 */
export async function exportCSS(format: ExportFormat, document: { id: string; htmlCss?: string | null },
  enabled = htmlDesign.enabled): Promise<string | null> {
  if (format !== ExportFormat.ExportHTML && format !== ExportFormat.ExportHTMLPDF) return null
  const base = enabled ? document.htmlCss ?? '' : ''
  return filterPublicationCSS(base, { documentId: document.id, purpose: 'export', format })
}
