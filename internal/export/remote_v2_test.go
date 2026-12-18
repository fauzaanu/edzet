package export

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"edzet/internal/presentations"
)

func TestDownscaleRemoteImage(t *testing.T) {
	// Oversized opaque PNG -> downscaled <= 1440px JPEG.
	big := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			big.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, big); err != nil {
		t.Fatal(err)
	}
	out, mime := downscaleRemoteImage(pngBuf.Bytes(), "image/png", remoteImageMaxEdge)
	if mime != "image/jpeg" {
		t.Fatalf("expected opaque downscaled image to be JPEG, got %s", mime)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
	if err != nil || cfg.Width != 1440 || cfg.Height != 960 {
		t.Fatalf("expected 1440x960 JPEG, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	// Oversized transparent PNG -> downscaled <= 1440px PNG (preserves alpha).
	big.SetRGBA(10, 10, color.RGBA{R: 10, G: 20, B: 30, A: 0})
	pngBuf.Reset()
	if err := png.Encode(&pngBuf, big); err != nil {
		t.Fatal(err)
	}
	outAlpha, mimeAlpha := downscaleRemoteImage(pngBuf.Bytes(), "image/png", remoteImageMaxEdge)
	if mimeAlpha != "image/png" {
		t.Fatalf("expected transparent image to remain PNG, got %s", mimeAlpha)
	}
	cfgA, err := png.DecodeConfig(bytes.NewReader(outAlpha))
	if err != nil || cfgA.Width != 1440 || cfgA.Height != 960 {
		t.Fatalf("expected 1440x960 PNG, got %dx%d err=%v", cfgA.Width, cfgA.Height, err)
	}

	// Small PNG stays untouched.
	small := image.NewRGBA(image.Rect(0, 0, 100, 80))
	pngBuf.Reset()
	_ = png.Encode(&pngBuf, small)
	outSmall, mimeSmall := downscaleRemoteImage(pngBuf.Bytes(), "image/png", remoteImageMaxEdge)
	if mimeSmall != "image/png" || !bytes.Equal(outSmall, pngBuf.Bytes()) {
		t.Fatal("small image should not be re-encoded")
	}
}

func TestRemotePagesProgressiveAndSlideSingle(t *testing.T) {
	if ok, err := PDFEngineAvailable(); err != nil {
		t.Fatal(err)
	} else if !ok {
		t.Skip("headless PDF browser unavailable")
	}
	ctx := context.Background()
	doc := Document{
		Title:   "Progressive Test",
		Source:  "# Page 1\n\nFirst page content.\n\n:::pagebreak\n\n# Page 2\n\nSecond page content.",
		Dialect: 2,
		Layout:  map[string]any{"dialect": 2},
	}
	var gotCount int
	var gotPages []ProgressivePage
	err := RemotePagesProgressive(ctx, doc,
		func(count int, dims []PageDim) {
			gotCount = count
			if len(dims) != count {
				t.Errorf("dims length mismatch: %d vs %d", len(dims), count)
			}
		},
		func(p ProgressivePage) {
			gotPages = append(gotPages, p)
		},
	)
	if err != nil {
		t.Fatalf("RemotePagesProgressive: %v", err)
	}
	if gotCount < 1 || len(gotPages) != gotCount {
		t.Fatalf("gotCount=%d gotPages=%d", gotCount, len(gotPages))
	}
	for i, p := range gotPages {
		if p.Index != i || !bytes.HasPrefix(p.PDF, []byte("%PDF-")) {
			t.Fatalf("invalid page %d: index=%d len=%d", i, p.Index, len(p.PDF))
		}
	}

	// Single slide export from multi-slide deck.
	deck := presentations.Deck{
		Settings: presentations.DefaultSettings("16:9"),
		Slides: []presentations.Slide{
			{ID: "a", Layout: "title", Elements: []presentations.Element{{Type: "text", Text: "First"}}},
			{ID: "b", Layout: "blank", Elements: []presentations.Element{{Type: "text", Text: "Second"}}},
		},
	}
	pdf, dim, err := RemoteSlideSingle(ctx, deck, 1, nil)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || dim.Width <= 0 || dim.Height <= 0 {
		t.Fatalf("RemoteSlideSingle failed: err=%v dim=%+v len=%d", err, dim, len(pdf))
	}
}
