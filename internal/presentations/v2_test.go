package presentations

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestUnknownKeysAndNotesRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "unknown_keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	deck, err := Parse(want)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if deck.Settings.Extra["aDeckKey"] != "alpha" || deck.Settings.Extra["zDeckKey"] != float64(42) {
		t.Fatalf("settings extra lost: %#v", deck.Settings.Extra)
	}
	if deck.Settings.Theme.Extra["xThemeFlag"] != true {
		t.Fatalf("theme extra lost: %#v", deck.Settings.Theme.Extra)
	}
	if deck.Settings.Masters[LayoutTitle].Extra["xMasterMeta"] != "keep" {
		t.Fatalf("master extra lost: %#v", deck.Settings.Masters[LayoutTitle].Extra)
	}
	if deck.Slides[0].Extra["xSlideNote"] != "preserve" {
		t.Fatalf("slide extra lost: %#v", deck.Slides[0].Extra)
	}
	if deck.Slides[0].Elements[0].Style.Extra["xStyleCustom"] != "ok" {
		t.Fatalf("style extra lost: %#v", deck.Slides[0].Elements[0].Style.Extra)
	}
	if deck.Slides[0].Notes != "Line one --> arrow\n-->\nLine three" {
		t.Fatalf("notes --> round-trip failed: %q", deck.Slides[0].Notes)
	}
	got := Serialize(deck)
	if got != want {
		t.Fatalf("unknown_keys.md did not round-trip byte-identically:\nGOT:\n%s\nWANT:\n%s", got, want)
	}

	// Verify YAML unknown-key preservation as well.
	ybytes, err := yaml.Marshal(deck.Settings)
	if err != nil {
		t.Fatalf("yaml.Marshal failed: %v", err)
	}
	var decoded Settings
	if err := yaml.Unmarshal(ybytes, &decoded); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	if decoded.Extra["aDeckKey"] != "alpha" {
		t.Fatalf("yaml extra lost: %#v", decoded.Extra)
	}
}

func TestV1UntouchedByteIdentical(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "v1_untouched.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	deck, err := Parse(want)
	if err != nil {
		t.Fatalf("Parse v1 failed: %v", err)
	}
	if got := Serialize(deck); got != want {
		t.Fatalf("v1_untouched.md changed on round-trip:\nGOT:\n%s\nWANT:\n%s", got, want)
	}
}

func TestThemeV2AndSafePaint(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "theme_v2.md"))
	if err != nil {
		t.Fatal(err)
	}
	deck, err := Parse(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	if err != nil {
		t.Fatalf("Parse theme_v2 failed: %v", err)
	}
	if deck.Settings.Design != 2 || len(deck.Settings.Sections) != 2 {
		t.Fatalf("v2 settings lost: %#v", deck.Settings)
	}
	if deck.Slides[0].BackgroundFill == nil || deck.Slides[0].BackgroundFill.Type != "gradient" {
		t.Fatalf("gradient background lost: %#v", deck.Slides[0].BackgroundFill)
	}
	// Resolve agenda auto-populated from sections.
	agendaEls := deck.Resolved(deck.Slides[1])
	foundAgenda := false
	for _, el := range agendaEls {
		if el.Placeholder == "items" && strings.Contains(el.Text, "Overview") && strings.Contains(el.Text, "Results") {
			foundAgenda = true
		}
	}
	if !foundAgenda {
		t.Fatalf("agenda did not auto-populate from sections: %#v", agendaEls)
	}

	// SafePaint validation.
	if errs := ValidateDeckPaint(deck); len(errs) != 0 {
		t.Fatalf("valid deck failed SafePaint: %v", errs)
	}
	if err := ValidateAssetPath("https://evil.example/x.png"); err == nil {
		t.Fatal("remote URL was accepted")
	}
	if err := ValidateAssetPath("assets/../secret.txt"); err == nil {
		t.Fatal("path traversal was accepted")
	}
	if err := ValidateColor(deck.Settings.Theme, "url(javascript:alert(1))"); err == nil {
		t.Fatal("raw CSS was accepted")
	}
	if err := ValidateIconName("bad_icon!"); err == nil {
		t.Fatal("invalid icon name was accepted")
	}

	// Built-in themes & deterministic picker.
	themes := BuiltInCoreThemes()
	if len(themes) < 4 {
		t.Fatalf("expected at least 4 core themes, got %d", len(themes))
	}
	p1 := PickThemeForTitle("Quarterly Review", themes)
	p2 := PickThemeForTitle("Quarterly Review", themes)
	if p1.Name != p2.Name || strings.EqualFold(p1.Name, "Edzet") {
		t.Fatalf("PickThemeForTitle not deterministic or picked default: %q vs %q", p1.Name, p2.Name)
	}
}

func TestLayoutGoldenAndSlotValidation(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "layout_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name   string             `json:"name"`
			Size   string             `json:"size"`
			Slide  Slide              `json:"slide"`
			Expect map[string]any     `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			deck := Deck{Settings: DefaultSettings(tc.Size)}
			els := ResolveLayout(deck, tc.Slide, nil)
			byID := map[string]Element{}
			for _, el := range els {
				byID[el.ID] = el
			}
			if wantX, ok := tc.Expect["titleX"].(float64); ok {
				if byID["title"].X != wantX {
					t.Fatalf("title.X = %v, want %v", byID["title"].X, wantX)
				}
			}
			if wantW, ok := tc.Expect["titleW"].(float64); ok {
				if byID["title"].W != wantW {
					t.Fatalf("title.W = %v, want %v", byID["title"].W, wantW)
				}
			}
			if wantMotif, ok := tc.Expect["hasMotif"].(bool); ok && wantMotif {
				if _, ok := byID["image-motif"]; !ok {
					t.Fatalf("expected image-motif element, got %#v", els)
				}
			}
			if wantImgX, ok := tc.Expect["imageX"].(float64); ok {
				if byID["image"].X != wantImgX {
					t.Fatalf("image.X = %v, want %v", byID["image"].X, wantImgX)
				}
			}
			if wantAxisX, ok := tc.Expect["axisX"].(float64); ok {
				if byID["timeline-axis"].X != wantAxisX {
					t.Fatalf("timeline-axis.X = %v, want %v", byID["timeline-axis"].X, wantAxisX)
				}
			}
		})
	}

	// ValidateSlots checks unknown, required, and min/max.
	cardsDef, _ := lookupLayout(LayoutCards, nil)
	errs := ValidateSlots(cardsDef, map[string]any{"bogus": 1, "cards": []any{"only-one"}})
	if len(errs) < 3 {
		t.Fatalf("expected unknown + required + min errors, got: %v", errs)
	}
}

func TestCheckGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "check_golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Deck                       Deck     `json:"deck"`
		ExpectCodes                []string `json:"expectCodes"`
		ExpectLongestSameLayoutRun int      `json:"expectLongestSameLayoutRun"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	rep := CheckDeck(fixture.Deck, nil)
	if rep.Metrics.LongestSameLayoutRun != fixture.ExpectLongestSameLayoutRun {
		t.Fatalf("LongestSameLayoutRun = %d, want %d", rep.Metrics.LongestSameLayoutRun, fixture.ExpectLongestSameLayoutRun)
	}
	var gotCodes []string
	for _, f := range rep.Findings {
		gotCodes = append(gotCodes, f.Code)
	}
	for _, want := range fixture.ExpectCodes {
		if !slices.Contains(gotCodes, want) {
			t.Fatalf("missing expected finding code %q; got %v", want, gotCodes)
		}
	}
	summary := SummarizeSlideDesign(fixture.Deck, 0, nil)
	if summary.SlideID != "c1" || len(summary.Warnings) == 0 {
		t.Fatalf("unexpected slide summary: %#v", summary)
	}
}

func TestPPTXV2FeaturesAndWarnings(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "theme_v2.md"))
	if err != nil {
		t.Fatal(err)
	}
	deck, err := Parse(strings.ReplaceAll(string(raw), "\r\n", "\n"))
	if err != nil {
		t.Fatal(err)
	}
	// Add an SVG image to test fidelity warning when RasterizeSVG is nil.
	deck.Slides[1].Elements = append(deck.Slides[1].Elements, Element{
		ID: "svg1", Type: ElementImage, X: 800, Y: 200, W: 200, H: 200, Src: "assets/logo.svg", Alt: "Logo", Pinned: true,
	})
	media := func(src string) ([]byte, error) {
		if strings.HasSuffix(src, ".svg") {
			return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`), nil
		}
		return nil, os.ErrNotExist
	}
	data, warnings, err := PPTXWithWarnings("V2 Deck", deck, media, PPTXOptions{})
	if err != nil {
		t.Fatalf("PPTXWithWarnings failed: %v", err)
	}
	if len(warnings) == 0 || !strings.Contains(warnings[0], "SVG") {
		t.Fatalf("expected SVG fidelity warning, got %v", warnings)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	readPart := func(name string) string {
		for _, f := range zr.File {
			if f.Name == name {
				rc, _ := f.Open()
				defer rc.Close()
				b, _ := io.ReadAll(rc)
				return string(b)
			}
		}
		return ""
	}
	presXML := readPart("ppt/presentation.xml")
	if !strings.Contains(presXML, "p14:sectionLst") {
		t.Fatalf("missing PowerPoint sections in presentation.xml")
	}
	themeXML := readPart("ppt/theme/theme1.xml")
	if !strings.Contains(themeXML, `script="Thaa"`) {
		t.Fatalf("missing Thaana font script in theme1.xml")
	}
	slide1XML := readPart("ppt/slides/slide1.xml")
	if !strings.Contains(slide1XML, "<a:gradFill>") {
		t.Fatalf("missing gradient fill in slide1.xml")
	}
}
