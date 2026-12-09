package export

import (
	"strings"

	"edzet/internal/docmodel"
)

// Rich reports whether the document renders through the docmodel engines:
// dialect-2 documents and documents with an edzet_layout. Classic documents
// without a layout keep today's HTML template and PDF path unchanged.
func (d Document) Rich() bool { return d.Dialect == 2 || len(d.Layout) > 0 }

// richModel is a document parsed and resolved by docmodel.
type richModel struct {
	doc      *docmodel.Document
	res      *docmodel.Resolved
	warnings []docmodel.Warning
	// legacy marks a classic document without a layout. Its title and
	// metadata render ahead of the body, as the classic template does.
	legacy bool
}

// Classic documents without a layout export at A4 with 900-twip (15.9 mm)
// margins, the page today's DOCX export has always used.
const (
	legacyMargin       = 900
	legacyHeaderMargin = 450
)

func (d Document) model() *richModel {
	var layout docmodel.Layout
	var warnings []docmodel.Warning
	if len(d.Layout) > 0 {
		layout, warnings = docmodel.ParseLayout(d.Layout)
	} else {
		layout = docmodel.DefaultLayout()
	}
	legacy := !d.Rich()
	body := d.Source
	if legacy {
		body = d.legacyBody()
		m := &layout.Page.Margins
		m.Top, m.Bottom, m.Start, m.End = legacyMargin, legacyMargin, legacyMargin, legacyMargin
		m.Header, m.Footer, m.Gutter = legacyHeaderMargin, legacyHeaderMargin, 0
	}
	direction := d.ExplicitDirection
	if direction == "" {
		direction = "auto"
	}
	dialect := 1
	if d.Dialect == 2 {
		dialect = 2
	}
	doc := docmodel.Parse(body, layout, docmodel.Options{Dialect: dialect, Direction: direction})
	res := docmodel.Resolve(doc, docmodel.ResolveBase{
		DhivehiFont: strings.TrimSpace(d.Typography.Dhivehi),
		EnglishFont: strings.TrimSpace(d.Typography.English),
		LineHeight:  d.Typography.LineHeight,
		Fonts:       d.Fonts,
	})
	warnings = append(warnings, doc.Warnings...)
	warnings = append(warnings, res.Warnings...)
	return &richModel{doc: doc, res: res, warnings: warnings, legacy: legacy}
}

// legacyBody joins a classic document's blocks into one Markdown body:
// section titles become level-2 headings and a letter's closing a paragraph.
func (d Document) legacyBody() string {
	parts := make([]string, 0, len(d.Blocks))
	for _, block := range d.Blocks {
		switch {
		case block.Heading > 0:
			parts = append(parts, strings.Repeat("#", min(block.Heading, 6))+" "+markdownText(strings.Join(strings.Fields(block.Text), " ")))
		case block.Closing:
			parts = append(parts, markdownText(block.Text))
		default:
			parts = append(parts, strings.TrimRight(block.Text, "\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

// WarningStrings formats warnings as "code: message", deduplicated.
func WarningStrings(warnings []docmodel.Warning) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range warnings {
		s := w.Code + ": " + w.Error()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
