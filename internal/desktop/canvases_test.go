package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/app"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/store"
)

func encodeCanvasTestJPEG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 245, G: 247, B: 250, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func encodeCanvasTestPNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.SetNRGBA(0, 0, color.NRGBA{R: 26, G: 114, B: 230, A: 200})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestCanvasServiceExportImageAndPDF(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	workspace := app.NewWorkspace(db, nil)
	exports := app.NewExports(workspace, dir)

	var chosen string
	var offeredName string
	var offeredExt string
	gate := NewTestCoreGate()
	exportSvc := NewExportService(gate, exports, nil)
	svc := NewCanvasService(gate, workspace, exports, func(_ context.Context, name string, format export.FormatInfo) (string, error) {
		offeredName = name
		offeredExt = format.Extension
		return chosen, nil
	}, exportSvc)

	jpgB64 := encodeCanvasTestJPEG(t, 400, 240)
	pngB64 := encodeCanvasTestPNG(t, 320, 180)

	// JPEG export
	chosen = filepath.Join(dir, "roadmap.jpg")
	res, err := svc.ExportCanvasImageFile(ctx, "Product Roadmap", "jpeg", jpgB64)
	if err != nil || res.Path != chosen || res.Cancelled {
		t.Fatalf("ExportCanvasImageFile(jpeg) = %+v, %v", res, err)
	}
	if offeredName != "Product Roadmap.jpg" || offeredExt != ".jpg" {
		t.Fatalf("offered = (%q, %q), want (Product Roadmap.jpg, .jpg)", offeredName, offeredExt)
	}
	data, err := os.ReadFile(chosen)
	if err != nil || len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatalf("saved JPEG invalid: len=%d err=%v", len(data), err)
	}
	if err := exportSvc.checkExportedFile(chosen); err != nil {
		t.Fatalf("JPEG export not registered in ExportService allowlist: %v", err)
	}

	// PNG export
	chosen = filepath.Join(dir, "board.png")
	res, err = svc.ExportCanvasImageFile(ctx, "Visual / Notes", "png", pngB64)
	if err != nil || res.Path != chosen || res.Cancelled {
		t.Fatalf("ExportCanvasImageFile(png) = %+v, %v", res, err)
	}
	if offeredExt != ".png" {
		t.Fatalf("offeredExt = %q, want .png", offeredExt)
	}
	pngData, err := os.ReadFile(chosen)
	if err != nil || !bytes.HasPrefix(pngData, pngMagicHeader) {
		t.Fatalf("saved PNG invalid: len=%d err=%v", len(pngData), err)
	}

	// PDF export
	chosen = filepath.Join(dir, "architecture.pdf")
	res, err = svc.ExportCanvasPDFFile(ctx, "Architecture Map", jpgB64, 400, 240, "a4")
	if err != nil || res.Path != chosen || res.Cancelled {
		t.Fatalf("ExportCanvasPDFFile(a4) = %+v, %v", res, err)
	}
	if offeredName != "Architecture Map.pdf" || offeredExt != ".pdf" {
		t.Fatalf("offered PDF = (%q, %q)", offeredName, offeredExt)
	}
	pdfData, err := os.ReadFile(chosen)
	if err != nil || !bytes.HasPrefix(pdfData, []byte("%PDF-1.4\n")) || !bytes.Contains(pdfData, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("saved PDF invalid: len=%d err=%v", len(pdfData), err)
	}
	if err := exportSvc.checkExportedFile(chosen); err != nil {
		t.Fatalf("PDF export not registered in ExportService allowlist: %v", err)
	}

	// Cancel dialog returns Cancelled=true with nil error
	chosen = ""
	res, err = svc.ExportCanvasPDFFile(ctx, "Cancelled", jpgB64, 400, 240, "canvas")
	if err != nil || !res.Cancelled || res.Path != "" {
		t.Fatalf("cancelled export = %+v, %v", res, err)
	}

	// Validation errors
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "gif", jpgB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("unsupported format error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "jpeg", pngB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("PNG bytes as JPEG error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "png", jpgB64); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("JPEG bytes as PNG error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasImageFile(ctx, "Bad", "jpeg", "not!base64!"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("invalid base64 error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasPDFFile(ctx, "Bad", pngB64, 320, 180, "canvas"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("PNG bytes as PDF error = %v, want ErrValidation", err)
	}
	if _, err := svc.ExportCanvasPDFFile(ctx, "Bad", jpgB64, 0, 240, "canvas"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("zero width PDF error = %v, want ErrValidation", err)
	}
}
