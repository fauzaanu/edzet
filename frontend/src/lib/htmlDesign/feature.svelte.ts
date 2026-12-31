// HTML Design belongs to the built-in html-design plugin, which starts
// enabled. Everything it adds lives in this folder and shows only while the
// plugin is enabled: the HTML view (HTMLDesign.svelte), its CSS editor,
// the masthead HTML toggle, the designed PDF export format and
// the saved design as the base of HTML exports. Turning the plugin off keeps
// each document's saved design, so turning it on again restores it.
import { FileCode } from '@lucide/svelte'
import { ExportFormat } from '../api/workspace'
import { filterPublicationCSS } from '../plugins/core.svelte'
import { plugins } from '../plugins/runtime.svelte'

/**
 * What Edzet passes a host-mounted document view: a component of Edzet's own
 * that takes the page while a plugin's document view is open. The plugin still
 * registers the view through api.ui.registerDocumentView, so its masthead
 * button, switching, `when` and teardown are the generic ones.
 */
export interface HostViewProps {
  documentId: string
  /** Whether the view is the open document view. It stays mounted while hidden. */
  visible: boolean
  /** Opens AI setup. */
  onsetup: () => void
}

export const HTML_DESIGN_PLUGIN = 'html-design'
/** The registry key of the HTML view the plugin registers with api.ui.registerDocumentView. */
export const HTML_DESIGN_VIEW = HTML_DESIGN_PLUGIN + ':view:html'

/** Whether a plugin registry has HTML Design enabled and loadable. */
export function designEnabledIn(list: readonly { id: string; enabled: boolean; error?: string }[]) {
  return list.some(plugin => plugin.id === HTML_DESIGN_PLUGIN && plugin.enabled && !plugin.error)
}

interface DesignRail {
  readonly expanded: boolean
  readonly canReset: boolean
  toggle: () => void
  reset: () => void
}

class HTMLDesignFeature {
  rail = $state.raw<DesignRail | null>(null)

  /** The host stays mounted when hidden. Only the visible document owns the tools. */
  attachRail(tools: DesignRail) {
    this.rail = tools
    return () => {
      if (this.rail === tools) this.rail = null
    }
  }

  /** Follows the plugin registry, so views update when the plugin is toggled. */
  get enabled() { return designEnabledIn(plugins.list) }
  /** The HTML view the plugin registered, while it is loaded. */
  get view() { return plugins.documentViews.find(view => view.key === HTML_DESIGN_VIEW) }
  /** Whether the HTML view is the open document view. */
  get open() { return plugins.activeDocumentViewId === HTML_DESIGN_VIEW }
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
  // With HTML Design off, exports carry no publication CSS at all: neither the
  // saved design nor what html:css filters (such as editorial-theme) add.
  if (!enabled) return ''
  return filterPublicationCSS(document.htmlCss ?? '', { documentId: document.id, purpose: 'export', format })
}
