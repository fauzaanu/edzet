package remote

import (
	"fmt"
	"strings"

	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

func language(d model.Document) string {
	if d.Kind == model.DocumentBrowser || d.Kind == model.DocumentSpreadsheet || d.Kind == model.DocumentPresentation {
		return ""
	}
	if d.Direction == model.DirectionRTL {
		return "DV"
	}
	return "EN"
}

func metric(d model.Document) string {
	if len(d.Body) > 2<<20 {
		return ""
	}
	unit, n := "word", 0
	switch d.Kind {
	case model.DocumentBrowser:
		doc, _ := trail.Parse(d.Body)
		unit, n = "page", len(doc.Nodes)
	case model.DocumentPresentation:
		deck, _ := presentations.Parse(d.Body)
		unit, n = "slide", len(deck.Slides)
	case model.DocumentSpreadsheet:
		unit, n = "sheet", len(spreadsheets.FromStored(d.Body).Sheets)
	default:
		n = len(strings.Fields(d.Body))
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}
