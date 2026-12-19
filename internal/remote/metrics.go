package remote

import (
	"context"
	"fmt"
	"strings"

	"edzet/internal/browser/trail"
	"edzet/internal/canvas"
	"edzet/internal/design"
	"edzet/internal/model"
	"edzet/internal/presentations"
	"edzet/internal/spreadsheets"
)

func language(d model.Document) string {
	if d.Kind == model.DocumentBrowser || d.Kind == model.DocumentSpreadsheet || d.Kind == model.DocumentPresentation || d.Kind == model.DocumentCanvas || d.Kind == model.DocumentDesign {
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
	case model.DocumentDesign:
		unit, n = "layer", design.BuildPreview(d.Body).LayerCount
	case model.DocumentCanvas:
		unit, n = "item", len(canvas.ParseBody(d.Body).Scene.Objects)
	default:
		n = len(strings.Fields(d.Body))
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("%d %s", n, unit)
}

// cachedMetric returns the display metric for a document summary, reading the
// full document body from SQLite only on cache misses for (projectID, docID, version).
func (s *Session) cachedMetric(ctx context.Context, projectID string, summary model.Document) string {
	cache := s.getCache()
	key := metricCacheKey{projectID: projectID, docID: summary.ID, version: summary.Version}
	if cached, ok := cache.Get(key); ok {
		return cached.(string)
	}
	full := summary
	shouldCache := true
	if full.Body == "" {
		d, err := s.workspace.GetDocument(ctx, summary.ID)
		if err != nil || d.ProjectID != projectID || d.Version != summary.Version {
			shouldCache = false
		} else {
			full = d
		}
	}
	m := metric(full)
	if shouldCache {
		cache.Put(key, m, len(m)+64)
	}
	return m
}
