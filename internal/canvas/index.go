package canvas

import (
	"encoding/json"
	"slices"
	"strings"

	"edzet/internal/model"
	"edzet/internal/vault"
)

const (
	maxPreviewSamples = 12
	maxDiffItems      = 100
)

// SceneSummary reports high-level metrics for a canvas scene without shipping
// dense geometry or stroke point arrays.
type SceneSummary struct {
	ObjectCount int            `json:"objectCount"`
	Counts      map[string]int `json:"counts"`
	Bounds      Rect           `json:"bounds"`
}

// Summary computes object counts by type and world bounds for scene.
func Summary(scene Scene) SceneSummary {
	counts := make(map[string]int)
	for _, obj := range scene.Objects {
		counts[obj.Type]++
	}
	return SceneSummary{
		ObjectCount: len(scene.Objects),
		Counts:      counts,
		Bounds:      Bounds(scene),
	}
}

// ExtractSearchText returns ONLY human-visible text from a canvas Markdown body:
// note.text, text.text, shape.label, frame.title, connector.label, card.title,
// and card.description, joined by newlines. Coordinates, stroke points, IDs,
// styles, URLs, asset paths, and JSON syntax are strictly excluded.
func ExtractSearchText(body string) string {
	parsed := ParseBody(body)
	if parsed.Corrupt || len(parsed.Scene.Objects) == 0 {
		return ""
	}
	var parts []string
	add := func(s string) {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	for _, obj := range parsed.Scene.Objects {
		switch obj.Type {
		case TypeNote, TypeText, TypeShape, TypeFrame, TypeConnector:
			add(canonicalObjectText(obj))
		case TypeCard:
			add(canonicalObjectText(obj))
			add(obj.Description)
			if obj.Target != nil {
				add(obj.Target.Excerpt)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// MatchObjectID finds the first canvas object whose human-visible text contains
// query (case-insensitive) so global search can jump straight to the matching node.
func MatchObjectID(body, query string) string {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return ""
	}
	parsed := ParseBody(body)
	if parsed.Corrupt || len(parsed.Scene.Objects) == 0 {
		return ""
	}
	matches := func(s string) bool {
		return s != "" && strings.Contains(strings.ToLower(s), needle)
	}
	for _, obj := range parsed.Scene.Objects {
		switch obj.Type {
		case TypeNote, TypeText, TypeShape, TypeConnector, TypeFrame:
			if matches(canonicalObjectText(obj)) {
				return obj.ID
			}
		case TypeCard:
			if matches(canonicalObjectText(obj)) || matches(obj.Description) || (obj.Target != nil && matches(obj.Target.Excerpt)) {
				return obj.ID
			}
		}
	}
	return ""
}

// ExtractBacklinkDocIDs returns unique vault document IDs linked by cards on the
// canvas board, in first-seen order.
func ExtractBacklinkDocIDs(body string) []string {
	parsed := ParseBody(body)
	if parsed.Corrupt || len(parsed.Scene.Objects) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var ids []string
	for _, obj := range parsed.Scene.Objects {
		if obj.Type != TypeCard {
			continue
		}
		docID := strings.TrimSpace(obj.DocID)
		if docID != "" && !seen[docID] {
			seen[docID] = true
			ids = append(ids, docID)
		}
		if obj.Target != nil {
			browserDocID := strings.TrimSpace(obj.Target.BrowserDocID)
			if browserDocID != "" && !seen[browserDocID] {
				seen[browserDocID] = true
				ids = append(ids, browserDocID)
			}
		}
	}
	return ids
}

// ExtractNoteTexts returns non-empty note and text object contents for scanning
// [[wikilinks]] and #tags.
func ExtractNoteTexts(body string) []string {
	parsed := ParseBody(body)
	if parsed.Corrupt || len(parsed.Scene.Objects) == 0 {
		return nil
	}
	var texts []string
	for _, obj := range parsed.Scene.Objects {
		if obj.Type != TypeNote && obj.Type != TypeText {
			continue
		}
		if text := canonicalObjectText(obj); strings.TrimSpace(text) != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

// ExtractAssetPaths returns unique valid vault-relative media paths referenced
// by media cards (asset), card posters (target.poster), and frame backgrounds
// (frame.background). Invalid or unsafe paths are excluded.
func ExtractAssetPaths(body string) []string {
	parsed := ParseBody(body)
	if parsed.Corrupt || len(parsed.Scene.Objects) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var paths []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		if _, err := vault.MediaName(p); err != nil {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	for _, obj := range parsed.Scene.Objects {
		if obj.Asset != "" {
			add(obj.Asset)
		}
		if obj.Target != nil && obj.Target.Poster != "" {
			add(obj.Target.Poster)
		}
		if obj.Target != nil && obj.Target.SnapshotAsset != "" {
			add(obj.Target.SnapshotAsset)
		}
		if obj.Background != "" {
			add(obj.Background)
		}
	}
	return paths
}

// BuildPreview constructs a bounded revision preview for a canvas body so raw
// multi-megabyte scenes never cross Wails IPC unnecessarily.
func BuildPreview(body string) *model.CanvasPreview {
	parsed := ParseBody(body)
	counts := make(map[string]int)
	var samples []string
	for _, obj := range parsed.Scene.Objects {
		counts[obj.Type]++
		if len(samples) < maxPreviewSamples {
			if label := objectSummaryLabel(obj); label != "" {
				samples = append(samples, label)
			}
		}
	}
	return &model.CanvasPreview{
		SchemaVersion:  parsed.Scene.Version,
		ObjectCount:    len(parsed.Scene.Objects),
		CountsByType:   counts,
		ReadOnly:       parsed.ReadOnly,
		ReadOnlyReason: parsed.ReadOnlyReason,
		Corrupt:        parsed.Corrupt,
		Samples:        samples,
	}
}

// Diff compares two canvas Markdown bodies and returns a structured, bounded
// object-level diff suitable for revision history inspection.
func Diff(fromBody, toBody string) *model.CanvasDiff {
	fromParsed := ParseBody(fromBody)
	toParsed := ParseBody(toBody)

	fromObjs := fromParsed.Scene.Objects
	toObjs := toParsed.Scene.Objects

	diff := &model.CanvasDiff{
		FromObjectCount: len(fromObjs),
		ToObjectCount:   len(toObjs),
		Items:           []model.CanvasDiffItem{},
	}

	fromByID := make(map[string]Object, len(fromObjs))
	fromJSON := make(map[string]string, len(fromObjs))
	for _, o := range fromObjs {
		fromByID[o.ID] = o
		raw, _ := json.Marshal(o)
		fromJSON[o.ID] = string(raw)
	}
	toByID := make(map[string]Object, len(toObjs))
	for _, o := range toObjs {
		toByID[o.ID] = o
	}

	addItem := func(item model.CanvasDiffItem) {
		if len(diff.Items) < maxDiffItems {
			diff.Items = append(diff.Items, item)
		} else {
			diff.Truncated = true
		}
	}

	for _, o := range toObjs {
		if _, existed := fromByID[o.ID]; !existed {
			diff.AddedCount++
			addItem(model.CanvasDiffItem{
				ID:      o.ID,
				Type:    o.Type,
				Status:  "added",
				Summary: objectSummaryLabel(o),
			})
			continue
		}
		raw, _ := json.Marshal(o)
		if string(raw) != fromJSON[o.ID] {
			diff.ModifiedCount++
			addItem(model.CanvasDiffItem{
				ID:      o.ID,
				Type:    o.Type,
				Status:  "modified",
				Summary: objectSummaryLabel(o),
			})
		} else {
			diff.UnchangedCount++
		}
	}
	for _, o := range fromObjs {
		if _, kept := toByID[o.ID]; !kept {
			diff.RemovedCount++
			addItem(model.CanvasDiffItem{
				ID:      o.ID,
				Type:    o.Type,
				Status:  "removed",
				Summary: objectSummaryLabel(o),
			})
		}
	}
	return diff
}

func canonicalObjectText(obj Object) string {
	switch obj.Type {
	case TypeNote, TypeText:
		if obj.Text != "" {
			return obj.Text
		}
		if obj.Label != "" {
			return obj.Label
		}
		return obj.Title
	case TypeShape, TypeConnector:
		if obj.Label != "" {
			return obj.Label
		}
		if obj.Text != "" {
			return obj.Text
		}
		return obj.Title
	case TypeFrame, TypeCard:
		if obj.Title != "" {
			return obj.Title
		}
		if obj.Label != "" {
			return obj.Label
		}
		return obj.Text
	default:
		return ""
	}
}

func objectSummaryLabel(obj Object) string {
	raw := canonicalObjectText(obj)
	if obj.Type == TypeCard && raw == "" {
		raw = obj.Description
	}
	raw = strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	runes := []rune(raw)
	if len(runes) > 80 {
		return strings.TrimSpace(string(runes[:79])) + "…"
	}
	return raw
}

// Keep slices imported cleanly if helper expands.
var _ = slices.Clone[[]string]
