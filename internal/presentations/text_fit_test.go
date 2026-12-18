package presentations

import (
	"strings"
	"testing"
)

func TestPresentationTextFit(t *testing.T) {
	for _, tt := range []struct {
		name, text  string
		w, h, size  float64
		split, clip bool
	}{
		{"cover", "Edhuru\nPortal", 620, 168, 78, false, true},
		{"repaired", "Edhuru\nPortal", 620, 275, 78, false, false},
		{"word wrap", "ocean ocean ocean", 125, 72, 20, false, true},
		{"short words", "one two", 125, 45, 20, false, false},
		{"long token", "Extraordinary", 80, 160, 20, true, false},
		{"vowel marks", "ދިވެހި", 60, 45, 20, false, false},
		{"list inset", "- ocean", 80, 100, 20, true, false},
		{"heading", "# Hi", 150, 40, 20, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			el := Element{ID: "headline", Type: ElementText, Text: tt.text, W: tt.w, H: tt.h, Style: &Style{FontSize: tt.size}}
			if tt.size == 78 {
				el.Placeholder = "title"
			}
			deck := Deck{Settings: DefaultSettings("16:9"), Slides: []Slide{{ID: "cover", Layout: LayoutBlank, Elements: []Element{el}}}}
			summary := SummarizeSlideDesign(deck, 0, nil)
			got := map[string]bool{}
			for _, f := range summary.Warnings {
				if f.Code == "word_split" || f.Code == "text_overflow" {
					if f.SlideID != "cover" || f.ElementID != "headline" || !strings.Contains(f.Suggestion, "px") {
						t.Fatalf("missing repair details: %+v", f)
					}
					got[f.Code] = true
				}
			}
			if got["word_split"] != tt.split || got["text_overflow"] != tt.clip {
				t.Fatalf("unexpected findings: %+v", summary.Warnings)
			}
		})
	}
}
