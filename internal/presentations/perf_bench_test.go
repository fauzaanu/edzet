package presentations

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestPPTXMediaSVGIconDeduplicationAndZipStore(t *testing.T) {
	deck := Deck{Settings: DefaultSettings(Size16x9)}
	deck.Settings.Design = 2
	for i := 0; i < 10; i++ {
		slide := Slide{
			ID:     fmt.Sprintf("s%d", i+1),
			Layout: LayoutBlank,
			Elements: []Element{
				{ID: "img", Type: ElementImage, X: 40, Y: 40, W: 200, H: 120, Src: "assets/photo.png", Alt: "Photo"},
				{ID: "svg", Type: ElementImage, X: 260, Y: 40, W: 120, H: 120, Src: "assets/logo.svg", Alt: "Logo"},
				{ID: "ic1", Type: ElementIcon, X: 400, Y: 40, W: 48, H: 48, Icon: "check", Style: &Style{Color: "#0f766e"}},
				{ID: "ic2", Type: ElementIcon, X: 460, Y: 40, W: 48, H: 48, Icon: "star", Style: &Style{Color: "#0f766e"}},
			},
		}
		deck.Slides = append(deck.Slides, slide)
	}

	pngBytes := []byte("\x89PNG\r\n\x1a\nshared-photo-bytes")
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	rasterizedPNG := []byte("\x89PNG\r\n\x1a\nrasterized-svg-bytes")

	mediaReads := map[string]int{}
	svgRasters := 0
	media := func(src string) ([]byte, error) {
		mediaReads[src]++
		if strings.HasSuffix(src, ".svg") {
			return svgBytes, nil
		}
		return pngBytes, nil
	}
	opts := PPTXOptions{
		RasterizeSVG: func(svg []byte, w, h int) ([]byte, error) {
			svgRasters++
			return rasterizedPNG, nil
		},
	}

	data, warnings, err := PPTXWithWarnings("Dedup Deck", deck, media, opts)
	if err != nil || len(warnings) != 0 {
		t.Fatalf("PPTXWithWarnings: err=%v warnings=%v", err, warnings)
	}
	if mediaReads["assets/photo.png"] != 1 {
		t.Fatalf("photo.png read %d times, want 1", mediaReads["assets/photo.png"])
	}
	if mediaReads["assets/logo.svg"] != 1 {
		t.Fatalf("logo.svg read %d times, want 1", mediaReads["assets/logo.svg"])
	}
	if svgRasters != 1 {
		t.Fatalf("RasterizeSVG called %d times, want 1", svgRasters)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	mediaParts := 0
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/media/") {
			mediaParts++
			if f.Method != zip.Store {
				t.Errorf("%s method = %d, want zip.Store (%d)", f.Name, f.Method, zip.Store)
			}
		} else if strings.HasSuffix(f.Name, ".xml") {
			if f.Method != zip.Deflate {
				t.Errorf("%s method = %d, want zip.Deflate (%d)", f.Name, f.Method, zip.Deflate)
			}
		}
	}
	// 1 photo + 1 svg raster + 1 regular icon + 1 star icon = 4 unique media parts (not 40).
	if mediaParts != 4 {
		t.Fatalf("ppt/media has %d parts, want 4", mediaParts)
	}
}

func TestSummarizeSlideDesignMatchesCheckDeck(t *testing.T) {
	deck := Deck{Settings: DefaultSettings(Size16x9)}
	deck.Settings.Design = 2
	deck.Settings.Sections = []Section{{ID: "sec1", Title: "Intro"}}
	deck.Slides = []Slide{
		{ID: "s1", Layout: LayoutTitleContent, Elements: []Element{
			{ID: "t1", Type: ElementText, Placeholder: "title", Text: "Not a cover"},
		}},
		{ID: "s2", Layout: LayoutAgenda, Slots: map[string]any{"title": "Agenda"}},
		{ID: "s3", Layout: LayoutCards, Slots: map[string]any{
			"title": "Highlights",
			"cards": []any{
				map[string]any{"title": "One", "body": "First card", "icon": "star"},
				map[string]any{"title": "Two", "body": "Second card", "icon": "check"},
			},
		}},
		{ID: "s4", Layout: LayoutImageEnd, Slots: map[string]any{"title": "Empty image gets motif"}},
		{ID: "s5", Layout: LayoutStatement, Slots: map[string]any{"statement": "A bold statement without visuals"}},
		{ID: "s6", Layout: LayoutTitleContent, Elements: []Element{
			{ID: "b1", Type: ElementText, Placeholder: "body", Text: "Lorem ipsum TBD", Style: &Style{FontSize: 10, Color: "#f0f0f0"}},
		}},
	}
	full := CheckDeck(deck, nil)
	for i := range deck.Slides {
		got := SummarizeSlideDesign(deck, i, nil)
		wantWarnings := []Finding{}
		for _, f := range full.Findings {
			if f.SlideIndex == i {
				wantWarnings = append(wantWarnings, f)
			}
		}
		if got.SlideID != deck.Slides[i].ID {
			t.Errorf("slide %d SlideID = %q, want %q", i, got.SlideID, deck.Slides[i].ID)
		}
		if got.LongestSameLayoutRun != full.Metrics.LongestSameLayoutRun {
			t.Errorf("slide %d LongestSameLayoutRun = %d, want %d", i, got.LongestSameLayoutRun, full.Metrics.LongestSameLayoutRun)
		}
		if got.SlidesSinceLastVisual != full.Metrics.SlidesSinceLastVisual {
			t.Errorf("slide %d SlidesSinceLastVisual = %d, want %d", i, got.SlidesSinceLastVisual, full.Metrics.SlidesSinceLastVisual)
		}
		if !reflect.DeepEqual(got.Warnings, wantWarnings) {
			t.Errorf("slide %d warnings mismatch:\ngot:  %#v\nwant: %#v", i, got.Warnings, wantWarnings)
		}
	}
}

func TestExtraJSONScannerEdgeCases(t *testing.T) {
	raw := `{"id":"e1","type":"text","style":{"bold":true,"xNested":{"a":[1,2,"hello \"world\""]}},"\u0078Escaped":123}`
	var el Element
	if err := json.Unmarshal([]byte(raw), &el); err != nil {
		t.Fatal(err)
	}
	if el.ID != "e1" || el.Style == nil || !el.Style.Bold {
		t.Fatalf("known fields lost: %+v", el)
	}
	if el.Extra["xEscaped"] != float64(123) {
		t.Fatalf("escaped unknown key lost: %#v", el.Extra)
	}
	if el.Style.Extra["xNested"] == nil {
		t.Fatalf("nested style unknown key lost: %#v", el.Style.Extra)
	}
}

func buildBenchDeck(slides int) Deck {
	deck := Deck{Settings: DefaultSettings(Size16x9)}
	deck.Settings.Design = 2
	deck.Settings.Theme = BuiltInCoreThemes()[1]
	deck.Settings.Sections = []Section{{ID: "sec1", Title: "Overview"}, {ID: "sec2", Title: "Details"}}
	for i := 0; i < slides; i++ {
		switch i % 4 {
		case 0:
			deck.Slides = append(deck.Slides, Slide{
				ID: fmt.Sprintf("s%d", i+1), Layout: LayoutCards, Section: "sec1",
				Slots: map[string]any{
					"title": fmt.Sprintf("Key Drivers %d", i+1),
					"cards": []any{
						map[string]any{"title": "Speed", "body": "Sub-millisecond evaluation across large models", "icon": "zap"},
						map[string]any{"title": "Quality", "body": "Deterministic design checks and layout parity", "icon": "star"},
						map[string]any{"title": "Reach", "body": "Native Thaana and Latin typography support", "icon": "globe"},
					},
				},
			})
		case 1:
			deck.Slides = append(deck.Slides, Slide{
				ID: fmt.Sprintf("s%d", i+1), Layout: LayoutTitleContent, Section: "sec2",
				Elements: []Element{
					{ID: "title", Type: ElementText, Placeholder: "title", Text: fmt.Sprintf("Analysis Slide %d", i+1)},
					{ID: "body", Type: ElementText, Placeholder: "body", Text: "- First bullet point with clear metrics\n- Second bullet point describing impact\n- Third point in ދިވެހި ބަސް"},
				},
			})
		case 2:
			deck.Slides = append(deck.Slides, Slide{
				ID: fmt.Sprintf("s%d", i+1), Layout: LayoutImageEnd,
				Slots: map[string]any{
					"title": fmt.Sprintf("Visual Story %d", i+1),
					"body":  "Consistent layout margins, readable typography, and strong visual hierarchy.",
					"image": map[string]any{"src": "assets/photo.png", "alt": "Shared visual"},
				},
			})
		default:
			deck.Slides = append(deck.Slides, Slide{
				ID: fmt.Sprintf("s%d", i+1), Layout: LayoutStat,
				Slots: map[string]any{
					"title":  "Performance Gain",
					"value":  "10x",
					"label":  "Faster document workflows",
					"detail": "Measured end-to-end across backend parsing, checking, and export.",
				},
			})
		}
	}
	return deck
}

func BenchmarkParseDeck100Slides(b *testing.B) {
	body := Serialize(buildBenchDeck(100))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Parse(body); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCheckDeck100Slides(b *testing.B) {
	deck := buildBenchDeck(100)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = CheckDeck(deck, nil)
	}
}

func BenchmarkSummarizeSlideDesign100Slides(b *testing.B) {
	deck := buildBenchDeck(100)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = SummarizeSlideDesign(deck, 50, nil)
	}
}

func BenchmarkExportPPTX30SlidesRepeatedAssets(b *testing.B) {
	deck := buildBenchDeck(30)
	for i := range deck.Slides {
		deck.Slides[i].Elements = append(deck.Slides[i].Elements, Element{
			ID: "logo", Type: ElementImage, X: 1180, Y: 20, W: 80, H: 40, Src: "assets/logo.svg", Alt: "Logo", Pinned: true,
		})
	}
	pngBytes := bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 1, 2, 3, 4}, 512)
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="80" height="40"></svg>`)
	media := func(src string) ([]byte, error) {
		if strings.HasSuffix(src, ".svg") {
			return svgBytes, nil
		}
		return pngBytes, nil
	}
	opts := PPTXOptions{
		RasterizeSVG: func(svg []byte, w, h int) ([]byte, error) { return pngBytes, nil },
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := PPTXWithWarnings("Bench Deck", deck, media, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCheckTextFit(b *testing.B) {
	el := Element{
		ID: "body", Type: ElementText, X: 64, Y: 170, W: 560, H: 400,
		Text: "# Overview\n- Performance optimization eliminates redundant allocations across Go backends\n- Native Dhivehi text rendering: ދިވެހިރާއްޖޭގެ ޖުމްހޫރިއްޔާ\n- Long token check: https://edzet.com/docs/presentations/design-system-v2",
	}
	ps := Paragraphs(el.Text)
	typ := ResolveTheme(DefaultTheme()).Type
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = checkTextFit(el, ps, 22, false, typ)
	}
}
