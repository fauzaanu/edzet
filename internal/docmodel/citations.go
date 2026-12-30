package docmodel

import (
	"edzet/internal/citations"
)

// DocumentCitations holds the resolved citations and bibliography for a document.
type DocumentCitations struct {
	Groups  []citations.CiteGroup
	Indices map[*Inline]int
	Result  citations.FormatResult
	Options citations.FormatOptions
	HasBib  bool
}

// CollectCitations gathers all InlineCitation nodes in document order.
func CollectCitations(doc *Document) ([]citations.CiteGroup, map[*Inline]int) {
	var groups []citations.CiteGroup
	indices := map[*Inline]int{}
	var walk func(in []*Inline)
	walk = func(in []*Inline) {
		for _, n := range in {
			if n.Kind == InlineCitation {
				if parsed := citations.ParseCitations(n.Text); len(parsed) == 1 {
					indices[n] = len(groups)
					groups = append(groups, parsed[0])
				}
			}
			walk(n.Children)
		}
	}
	eachInlines(doc.Blocks, walk)
	for _, id := range noteIDs(doc) {
		eachInlines(doc.Footnotes[id].Blocks, walk)
	}
	return groups, indices
}

// BibliographyCitationStyle returns a valid citation StyleID overridden on a
// bibliography block (via style= or attrs["style"]), or "" if none.
func BibliographyCitationStyle(b *Block) citations.StyleID {
	if b == nil {
		return ""
	}
	if b.Style != "" && citations.ValidStyle(citations.StyleID(b.Style)) {
		return citations.StyleID(b.Style)
	}
	if s, ok := b.Attrs["style"].(string); ok && citations.ValidStyle(citations.StyleID(s)) {
		return citations.StyleID(s)
	}
	return ""
}

// DocumentCitationOptions resolves the FormatOptions for a document from
// edzet_layout.citations and any explicit :::bibliography block.
func DocumentCitationOptions(doc *Document) citations.FormatOptions {
	var style citations.StyleID
	locale := ""
	if doc.Layout.Citations != nil {
		if doc.Layout.Citations.Style != "" {
			style = citations.StyleID(doc.Layout.Citations.Style)
		}
		locale = doc.Layout.Citations.Locale
	}
	if style == "" {
		eachBlock(doc.Blocks, func(b *Block) {
			if style == "" && b.Kind == KindBibliography {
				style = BibliographyCitationStyle(b)
			}
		})
	}
	if style == "" {
		style = citations.StyleAPA7
	}
	return citations.FormatOptions{
		Style:  citations.NormalizeStyle(style),
		Locale: locale,
	}
}

// ResolveDocumentCitations resolves all citations in doc against lib.
// Returns nil when lib is nil or the document contains no citations.
func ResolveDocumentCitations(doc *Document, lib *citations.Library) *DocumentCitations {
	if doc == nil || lib == nil {
		return nil
	}
	groups, indices := CollectCitations(doc)
	if len(groups) == 0 {
		return nil
	}
	opts := DocumentCitationOptions(doc)
	res := citations.FormatDocument(*lib, groups, opts)
	return &DocumentCitations{
		Groups:  groups,
		Indices: indices,
		Result:  res,
		Options: opts,
		HasBib:  hasKind(doc.Blocks, KindBibliography),
	}
}

// BibliographyHeading chooses the heading for a bibliography block or auto-appended bibliography.
func BibliographyHeading(doc *Document, b *Block, res citations.FormatResult) string {
	if b != nil {
		if t, ok := b.Attrs["title"].(string); ok && t != "" {
			return t
		}
	}
	if doc != nil && doc.Layout.Citations != nil && doc.Layout.Citations.BibliographyTitle != "" {
		return doc.Layout.Citations.BibliographyTitle
	}
	return res.Heading
}
