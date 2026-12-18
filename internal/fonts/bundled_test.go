package fonts

import (
	"strings"
	"testing"
)

func TestDocumentCSSForSelectiveInlining(t *testing.T) {
	// Pure English with custom sans-serif font needs zero bundled faces.
	if got := DocumentCSSFor(`<style>body{font-family:"Helvetica",sans-serif}</style><p>Hello world</p>`); got != "" {
		t.Fatalf("expected empty font CSS for non-serif English, got %d bytes", len(got))
	}
	// Pure English with Source Serif 4 (no italic) skips Thaana & italic faces.
	en := DocumentCSSFor(`<style>.ez-doc{font-family:"Source Serif 4","Faruma",serif}</style><p>Hello</p>`)
	if !strings.Contains(en, `font-family:"Source Serif 4"`) {
		t.Fatal("missing Source Serif 4")
	}
	if strings.Contains(en, "Faruma") || strings.Contains(en, "MV Waheed") {
		t.Fatal("pure English document should not inline Thaana fonts")
	}
	if strings.Contains(en, "font-style:italic") {
		t.Fatal("non-italic document should not inline italic font")
	}
	// Thaana content includes Faruma and MV Waheed.
	dv := DocumentCSSFor(`<style>.ez-doc{font-family:"Helvetica","Faruma"}</style><p>ދިވެހި</p>`)
	if !strings.Contains(dv, `font-family:"Faruma"`) || !strings.Contains(dv, `font-family:"MV Waheed"`) {
		t.Fatal("missing Thaana fonts for Thaana text")
	}
	if strings.Contains(dv, "Source Serif 4") {
		t.Fatal("non-serif Thaana doc should not inline Source Serif 4")
	}
}
