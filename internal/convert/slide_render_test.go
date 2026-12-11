package convert

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/presentations"
)

func TestBuildSlideHTML(t *testing.T) {
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{
				ID:      "s1",
				Layout:  presentations.LayoutCover,
				Variant: "dark",
				Slots: map[string]any{
					"eyebrow":  "Q4 <Review>",
					"title":    "ދިވެހި ޕްރެޒެންޓޭޝަން",
					"subtitle": "Annual Update",
				},
			},
		},
	}
	deck.Settings.Design = 2

	htmlOut, err := BuildSlideHTML(deck, 0, "", 1280, 720)
	if err != nil {
		t.Fatalf("BuildSlideHTML failed: %v", err)
	}
	if !strings.Contains(htmlOut, "Q4 &lt;Review&gt;") {
		t.Fatalf("expected HTML-escaped eyebrow in output")
	}
	if !strings.Contains(htmlOut, "ދިވެހި ޕްރެޒެންޓޭޝަން") {
		t.Fatalf("expected Thaana title in output")
	}
	if _, err := BuildSlideHTML(deck, 5, "", 1280, 720); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for out-of-range slide, got %v", err)
	}
}

func TestRenderSlidePNGAndRasterizeSVGWithFakeBrowser(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script test is unix-only")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-chrome.sh")
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    --screenshot=*)
      out="${arg#--screenshot=}"
      printf '\211PNG\r\n\032\nFAKEPNGDATA' > "$out"
      ;;
  esac
done
exit 0
`
	if err := os.WriteFile(fake, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDZET_PDF_BROWSER", fake)

	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{
				ID:     "s1",
				Layout: presentations.LayoutCover,
				Slots:  map[string]any{"title": "Hello"},
			},
		},
	}
	pngBytes, err := RenderSlidePNG(t.Context(), deck, 0, "", 0, 0)
	if err != nil {
		t.Fatalf("RenderSlidePNG failed: %v", err)
	}
	if !bytes.HasPrefix(pngBytes, pngSignature) {
		t.Fatalf("expected PNG signature, got %x", pngBytes)
	}

	svgPNG, err := RasterizeSVGToPNG(t.Context(), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="100" height="100" fill="red"/></svg>`), 100, 100)
	if err != nil {
		t.Fatalf("RasterizeSVGToPNG failed: %v", err)
	}
	if !bytes.HasPrefix(svgPNG, pngSignature) {
		t.Fatalf("expected PNG signature from SVG rasterizer, got %x", svgPNG)
	}
}

func TestRenderSlidePNGMissingBrowser(t *testing.T) {
	t.Setenv("EDZET_PDF_BROWSER", filepath.Join(t.TempDir(), "does-not-exist"))
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{ID: "s1", Layout: presentations.LayoutCover, Slots: map[string]any{"title": "Hello"}},
		},
	}
	if _, err := RenderSlidePNG(t.Context(), deck, 0, "", 640, 360); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}
	if _, err := RasterizeSVGToPNG(t.Context(), nil, 100, 100); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty SVG, got %v", err)
	}
}
