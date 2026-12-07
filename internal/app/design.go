package app

import (
	"fusedocs/internal/export"
	"fusedocs/internal/model"
)

// HTML Design belongs to the built-in html-design plugin. While the plugin is
// off, the design_html inline action and the designed PDF format are refused
// and HTML exports ignore the saved design. Saved designs stay in SQLite and
// in .fuse frontmatter, so turning the plugin on again restores them.

// SetHTMLDesign supplies the plugin state. Without it, HTML Design is on.
func (w *Workspace) SetHTMLDesign(enabled func() bool) { w.htmlDesign = enabled }

// HTMLDesignEnabled reports whether the HTML Design plugin is on.
func (w *Workspace) HTMLDesignEnabled() bool { return w.htmlDesign == nil || w.htmlDesign() }

func htmlDesignOff() error {
	return &model.Error{Code: model.ErrValidation, Message: "HTML Design is turned off. Enable the HTML Design plugin in Plugins to use it."}
}

// RequireHTMLDesign fails while the HTML Design plugin is off.
func (w *Workspace) RequireHTMLDesign() error {
	if !w.HTMLDesignEnabled() {
		return htmlDesignOff()
	}
	return nil
}

// applyDesign settles the CSS an export or preview uses. The saved design
// counts only while HTML Design is on. overrideCSS is publication CSS that
// plugins composed through the html:css filter, and it replaces the base.
func (s *Exports) applyDesign(document *export.Document, overrideCSS *string) {
	if !s.workspace.HTMLDesignEnabled() {
		document.HTMLCSS = nil
	}
	if overrideCSS != nil {
		document.HTMLCSS = overrideCSS
	}
}
