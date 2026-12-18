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

func TestBuildSlideHTMLSanitizesThemeFontsAndBgFocus(t *testing.T) {
	assets := t.TempDir()
	// Write a tiny valid 1x1 PNG so image background CSS branch runs.
	png1x1 := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53, 0xde, 0x00, 0x00, 0x00,
		0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
		0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00,
		0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(filepath.Join(assets, "bg.png"), png1x1, 0o600); err != nil {
		t.Fatal(err)
	}

	deck := presentations.Deck{
		Settings: presentations.DefaultSettings(presentations.Size16x9),
		Slides: []presentations.Slide{
			{
				ID:     "s1",
				Layout: presentations.LayoutCover,
				BackgroundFill: &presentations.Background{
					Type:  "image",
					Src:   "assets/bg.png",
					Focus: "center; background-image: url(https://evil.example/beacon)",
				},
				Slots: map[string]any{"title": "Safe"},
			},
		},
	}
	deck.Settings.Design = 2
	deck.Settings.Theme.HeadingFont = `</style><script>alert(1)</script>`
	deck.Settings.Theme.BodyFont = `Inter; } body { display: none`

	htmlOut, err := BuildSlideHTML(deck, 0, assets, 1280, 720)
	if err != nil {
		t.Fatalf("BuildSlideHTML failed: %v", err)
	}
	if strings.Contains(htmlOut, "<script>") || strings.Contains(htmlOut, "evil.example") || strings.Contains(htmlOut, "display: none") {
		t.Fatalf("slide HTML contained unsanitized font or focus injection:\n%s", htmlOut)
	}
	if !strings.Contains(htmlOut, "background-position: center;") {
		t.Fatalf("expected invalid bg.Focus to fall back to center:\n%s", htmlOut)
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
