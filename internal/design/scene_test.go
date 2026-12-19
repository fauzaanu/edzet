package design

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSceneRoundTripAndUndo(t *testing.T) {
	s := NewScene("ig-story", 0, 0)
	err := json.Unmarshal([]byte(`{"version":1,"future":true,"artboard":{"width":1080,"height":1920,"safeZonePreset":"ig-story","extra":2},"layers":[{"id":"a","kind":"text","width":340,"height":80,"color":"#ffffff","content":"Headline","metadata":{"x":1}},{"id":"b","kind":"rect","x":100,"width":120,"height":80}]}`), &s)
	if err != nil {
		t.Fatal(err)
	}
	next, inv, err := ApplyOps(s, []Op{{Op: "align_layers", IDs: []string{"a", "b"}, Align: "left"}, {Op: "group_layers", ID: "g", IDs: []string{"a", "b"}}, {Op: "update_layer", ID: "g", Patch: map[string]any{"x": 100}}, {Op: "apply_smart_scrim", ID: "a"}})
	if err != nil || next.Layers[1].X != 100 || s.Layers[0].X != 0 {
		t.Fatal(next, err)
	}
	body, err := Serialize(next)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"future", "extra", "metadata"} {
		if !strings.Contains(body, k) {
			t.Fatal(k)
		}
	}
	if _, err := ParseBody(body); err != nil {
		t.Fatal(err)
	}
	restored, _, err := ApplyOps(next, inv)
	if err != nil || !reflect.DeepEqual(s, restored) {
		t.Fatal(err)
	}
	if findings := Lint(s); len(findings) < 2 {
		t.Fatal(findings)
	}
	if _, _, err := ApplyOps(s, []Op{{Op: "delete_layers", IDs: []string{"a"}}, {Op: "update_layer", ID: "b", Patch: map[string]any{"parentId": "b"}}}); err == nil || s.Layers[0].ID != "a" {
		t.Fatal("non-atomic invalid group")
	}
}

func TestDesignRejectsUnconfinedImages(t *testing.T) {
	for _, src := range []string{"../a.png", "assets/../a.png", "assets/a/b.png", "assets/.hidden.png", "https://example.org/a.png", "/assets/a.png", "assets/video.mp4", "assets/C:\\a.png"} {
		s := NewScene("", 0, 0)
		s.Layers = []Layer{{ID: "bad", Kind: "image", Width: 1, Height: 1, Src: src}}
		if _, err := Serialize(s); err == nil {
			t.Fatal(src)
		}
	}
}

func TestGroupLintAndEditing(t *testing.T) {
	s := NewScene("custom", 200, 200)
	s.Layers = []Layer{
		{Kind: "group", ID: "g", Width: 200, Height: 200, Visible: true, Rotation: 90, Opacity: 1},
		{Kind: "text", Content: "A", FontSize: 12, Color: "#ffffff", ID: "a", ParentID: "g", X: 10, Y: 10, Width: 30, Height: 30, Visible: true, Opacity: 1},
	}
	s.Artboard.SafeZonePreset = "ig-feed"
	f := Lint(s)
	if len(f) != 2 || f[0].Code != "safe_zone_overlap" || f[1].Code != "wcag_contrast" {
		t.Fatalf("%+v", f)
	}
	next, _, err := ApplyOps(s, []Op{{Op: "ungroup_layer", ID: "g"}, {Op: "apply_smart_scrim", ID: "a"}})
	if err != nil || len(next.Layers) != 2 || next.Layers[1].X != 160 || next.Layers[1].Rotation != 90 {
		t.Fatal(next, err)
	}
	if f = Lint(next); len(f) != 1 || f[0].Code != "safe_zone_overlap" {
		t.Fatal(f)
	}
	scaled, err := ResizeArtboard(next, "custom", 400, 400)
	if err != nil || scaled.Layers[1].FontSize != 24 || next.Layers[1].FontSize != 12 {
		t.Fatal(scaled, err)
	}
}

func TestReviewRegressions(t *testing.T) {
	// 1. Filenames with '&' serialize unescaped so vault media tracking matches literally.
	s := NewScene("ig-square", 0, 0)
	s.Layers = []Layer{{ID: "img", Kind: "image", Width: 100, Height: 100, Src: "assets/salt & sea.png", Visible: true, Opacity: 1}}
	body, err := Serialize(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"assets/salt & sea.png"`) {
		t.Fatalf("expected unescaped ampersand in serialized body, got:\n%s", body)
	}

	// 2. Patch rejects case-folded kind/id (including Kelvin sign U+212A).
	if _, _, err := ApplyOps(s, []Op{{Op: "update_layer", ID: "img", Patch: map[string]any{"\u212Aind": "rect"}}}); err == nil {
		t.Fatal("expected Kelvin-folded kind patch to be rejected")
	}

	// 3. group_layers preserves stack position and ungroup_layer inherits blendMode and locked.
	s2 := NewScene("ig-square", 0, 0)
	s2.Layers = []Layer{
		{ID: "l1", Kind: "rect", Width: 50, Height: 50, Visible: true, Opacity: 1},
		{ID: "l2", Kind: "rect", X: 60, Width: 50, Height: 50, Visible: true, Opacity: 1},
		{ID: "top", Kind: "rect", Width: 100, Height: 100, Visible: true, Opacity: 1},
	}
	grouped, _, err := ApplyOps(s2, []Op{
		{Op: "group_layers", ID: "g", IDs: []string{"l1", "l2"}},
		{Op: "update_layer", ID: "g", Patch: map[string]any{"blendMode": "multiply", "locked": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if grouped.Layers[len(grouped.Layers)-1].ID != "top" {
		t.Fatalf("expected top layer to stay above lower group, got order %+v", grouped.Layers)
	}
	ungrouped, _, err := ApplyOps(grouped, []Op{{Op: "ungroup_layer", ID: "g"}})
	if err != nil {
		t.Fatal(err)
	}
	if ungrouped.Layers[0].BlendMode != "multiply" || !ungrouped.Layers[0].Locked {
		t.Fatalf("expected ungroup to inherit blendMode and locked, got %+v", ungrouped.Layers[0])
	}

	// 4. Smart scrim ID stays within 128-char Validate cap.
	longID := strings.Repeat("a", 128)
	scrim := BuildSmartScrim(Layer{ID: longID, Kind: "text", Width: 100, Height: 40, FontSize: 20, Color: "#ffffff"})
	if len(scrim.ID) > 128 {
		t.Fatalf("expected scrim ID <= 128 chars, got %d", len(scrim.ID))
	}

	// 5. Duotone rejects transparent.
	s3 := NewScene("ig-square", 0, 0)
	s3.Layers = []Layer{{ID: "i", Kind: "image", Width: 10, Height: 10, Src: "assets/a.png", Effects: &Effects{Duotone: &Duotone{Dark: "transparent", Light: "#ffffff"}}}}
	if _, err := Serialize(s3); err == nil {
		t.Fatal("expected duotone transparent color to be rejected")
	}

	// 6. RenderHTML still escapes </script> cleanly inside embedded script config.
	s4 := NewScene("ig-square", 0, 0)
	s4.Layers = []Layer{{ID: "t", Kind: "text", Width: 200, Height: 80, Content: "</script><img src=x onerror=alert(1)>", Visible: true, Opacity: 1}}
	html, err := RenderHTML(s4, nil, "png", 1, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(html), "</script><img") {
		t.Fatalf("expected </script> to be escaped in RenderHTML output")
	}
}

func TestMaskAssetsAndValidation(t *testing.T) {
	s := NewScene("ig-square", 0, 0)
	for _, kind := range []string{"image", "rect", "line", "ellipse", "icon", "group"} {
		s.Layers = []Layer{{ID: "a", Kind: kind, Width: 80, Height: 40, Src: "assets/photo.png", IconName: "sun"}}
		for _, m := range []Mask{{Kind: "clip-shape", Shape: "arch"}, {Kind: "gradient", Direction: "radial"}, {Kind: "text-clip", Text: "ދިވެހި", Direction: "rtl", Align: "start", FontSize: 28}, {Kind: "alpha", MaskSrc: "assets/custom.png"}, {Kind: "subject", MaskSrc: "assets/mask.png"}} {
			m.Feather = 3
			s.Layers[0].Mask = &m
			body, err := Serialize(s)
			if err != nil {
				t.Fatal(kind, m, err)
			}
			parsed, err := ParseBody(body)
			if err != nil || !reflect.DeepEqual(*parsed.Layers[0].Mask, m) {
				t.Fatal(body, err)
			}
			if m.MaskSrc != "" {
				paths := ExtractAssetPaths(body)
				if len(paths) == 0 || paths[len(paths)-1] != m.MaskSrc {
					t.Fatal(paths)
				}
			}
		}
		for _, src := range []string{"", "assets/../outside.png", "assets/nested/x.png", "assets/movie.mp4", "https://example.com/file.jpg"} {
			s.Layers[0].Mask = &Mask{Kind: "alpha", MaskSrc: src}
			if s.Validate() == nil {
				t.Fatal("accepted unsafe matte", src)
			}
		}
	}
}
