package remote

import (
	"strings"

	"edzet/internal/browser/trail"
	"edzet/internal/model"
)

// Project only the saved Trail structure. Even a fallback page title may
// contain its address. Do not emit browser metadata, anchors or annotations.
func browserPreview(d model.Document) []byte {
	if len(d.Body) > 2<<20 {
		return failure("too_large")
	}
	doc, err := trail.Parse(d.Body)
	if err != nil {
		return failure("unsupported")
	}
	if len(doc.Nodes) > 500 {
		return failure("too_large")
	}
	type page struct {
		Title  string `json:"title"`
		Parent int    `json:"parent,omitempty"`
		Active bool   `json:"active,omitempty"`
	}
	indexes := make(map[string]int, len(doc.Nodes))
	for i, n := range doc.Nodes {
		indexes[n.ID] = i + 1
	}
	pages := make([]page, 0, len(doc.Nodes))
	for _, node := range doc.Nodes {
		title := strings.TrimSpace(node.Title)
		if title == "" || strings.ContainsAny(title, "/\\?@#=:") || title == node.URL || catalogURL.MatchString(title) {
			title = "Untitled page"
		}
		pages = append(pages, page{title, indexes[node.ParentID], node.ID == doc.Meta.ActiveNode})
	}
	return encode(map[string]any{"ok": true, "format": "browser", "version": d.Version, "nodes": pages})
}
