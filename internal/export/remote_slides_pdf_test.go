//go:build !darwin || !cgo

package export

import (
	"bytes"
	"regexp"
	"testing"
)

func TestRemoteSlidesPDF(t *testing.T) {
	if _, err := findPDFBrowser(); err == errNoPDFBrowser {
		t.Skip("headless PDF browser unavailable")
	} else if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"deck", "theme_v2"} {
		deck := remoteSlideFixture(t, name)
		data, err := RemoteSlides(t.Context(), deck, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		pages := regexp.MustCompile(`/Type\s*/Page\b`).FindAll(data, -1)
		if !bytes.HasPrefix(data, []byte("%PDF-")) || len(pages) != len(deck.Slides) {
			t.Fatalf("%s: got %d pages for %d slides", name, len(pages), len(deck.Slides))
		}
	}
}
