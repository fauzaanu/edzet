// HTML Design: a built-in Edzet plugin, enabled by default.
// It dogfoods the generic plugin API: the HTML view is a document view (its
// masthead button, switching and auto-close come from registerDocumentView)
// and Design in the inline slip is an inline action. Edzet mounts its own
// designer (src/lib/htmlDesign/HTMLDesign.svelte) in this view: the sandboxed
// publication preview with html:css filters and plugin Markdown rendering,
// the CSS editor with save and reset, and Design with AI. Designed PDF export,
// the saved design in HTML exports and the edzet_*_document_design MCP tools
// follow this plugin's enabled state. Disabling it removes all of them and
// keeps every saved design in the document, so enabling it restores them.

export function activate(api) {
  const view = api.ui.registerDocumentView({
    id: 'html',
    label: 'HTML',
    icon: 'Palette',
    mode: 'replace',
    when: ctx => !!ctx.document,
    // Edzet renders its designer here. This placeholder shows only if a host
    // cannot mount it, so the view never comes up blank.
    render(container, doc) {
      const note = document.createElement('p')
      note.dir = 'auto'
      note.textContent = 'HTML Design for ' + (doc?.title || 'this document')
      container.append(note)
      return () => note.remove()
    },
    onUpdate() {},
  })

  api.ai.registerInlineAction({
    id: 'design',
    label: 'Design',
    hint: 'Open HTML Design',
    icon: 'Palette',
    scope: 'both',
    supportsRegister: false,
    // Opening the view finishes the action; nothing is written to the text.
    run() {
      view.open()
      return null
    },
  })
}
