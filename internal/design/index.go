package design

import (
	"reflect"
	"slices"
	"strings"

	"edzet/internal/model"
)

func ExtractSearchText(body string) string {
	s, _ := ParseBody(body)
	parts := []string{}
	for _, l := range s.Layers {
		if l.Kind == "text" {
			parts = append(parts, l.Content)
		}
	}
	return strings.TrimSpace(strings.Join(append(parts, s.Artboard.Caption, s.Artboard.AltText), "\n"))
}

func MatchLayerID(body, query string) string {
	s, _ := ParseBody(body)
	q := strings.ToLower(strings.TrimSpace(query))
	for _, l := range s.Layers {
		if q != "" && l.Kind == "text" && strings.Contains(strings.ToLower(l.Content), q) {
			return l.ID
		}
	}
	return ""
}

func ExtractAssetPaths(body string) []string { s, _ := ParseBody(body); return s.AssetPaths() }
func (s Scene) AssetPaths() []string {
	var paths []string
	for _, l := range s.Layers {
		if l.Kind == "image" && !slices.Contains(paths, l.Src) {
			paths = append(paths, l.Src)
		}
		if m := l.Mask; m != nil && m.MaskSrc != "" && !slices.Contains(paths, m.MaskSrc) {
			paths = append(paths, m.MaskSrc)
		}
	}
	return paths
}

func ExtractBacklinkDocIDs(body string) []string { s, _ := ParseBody(body); return s.ContextDocs }
func BuildPreview(body string) *model.DesignPreview {
	s, err := ParseBody(body)
	r := []rune(ExtractSearchText(body))
	return &model.DesignPreview{Width: s.Artboard.Width, Height: s.Artboard.Height, LayerCount: len(s.Layers), Text: string(r[:min(len(r), 600)]), Corrupt: err != nil}
}

func Diff(from, to string) *model.DesignDiff {
	a, _ := ParseBody(from)
	b, _ := ParseBody(to)
	d := &model.DesignDiff{ArtboardChanged: !reflect.DeepEqual(a.Artboard, b.Artboard), ContextChanged: !slices.Equal(a.ContextDocs, b.ContextDocs), Items: []model.CanvasDiffItem{}}
	old := map[string]int{}
	for i, l := range a.Layers {
		old[l.ID] = i
	}
	add := func(l Layer, status string) {
		d.Items = append(d.Items, model.CanvasDiffItem{ID: l.ID, Type: l.Kind, Status: status, Summary: l.Name})
	}
	for i, l := range b.Layers {
		if j, ok := old[l.ID]; !ok {
			add(l, "added")
		} else if !reflect.DeepEqual(a.Layers[j], l) {
			add(l, "modified")
		} else if i != j {
			add(l, "moved")
		}
		delete(old, l.ID)
	}
	for _, l := range a.Layers {
		if _, ok := old[l.ID]; ok {
			add(l, "removed")
		}
	}
	return d
}
