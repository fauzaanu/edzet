package canvas

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"strconv"
	"strings"
	"testing"
)

func makeTestJPEG(t *testing.T, w, h int, fill color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func verifyPDFStructure(t *testing.T, pdf []byte, expectedJPEG []byte) {
	t.Helper()
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Fatalf("PDF missing %%PDF-1.4 header")
	}
	if !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatalf("PDF missing %%%%EOF trailer")
	}
	if !bytes.Contains(pdf, []byte("/Filter /DCTDecode")) {
		t.Fatalf("PDF missing /DCTDecode filter")
	}
	if !bytes.Contains(pdf, expectedJPEG) {
		t.Fatalf("PDF missing intact raw JPEG payload")
	}

	// Parse startxref and verify every xref offset points directly to "<id> 0 obj".
	startXrefMarker := []byte("startxref\n")
	idx := bytes.LastIndex(pdf, startXrefMarker)
	if idx < 0 {
		t.Fatalf("PDF missing startxref")
	}
	after := string(pdf[idx+len(startXrefMarker):])
	lineEnd := strings.IndexByte(after, '\n')
	if lineEnd <= 0 {
		t.Fatalf("malformed startxref section: %q", after)
	}
	xrefOffset, err := strconv.Atoi(strings.TrimSpace(after[:lineEnd]))
	if err != nil {
		t.Fatalf("invalid startxref offset %q: %v", after[:lineEnd], err)
	}
	if xrefOffset <= 0 || xrefOffset >= len(pdf) {
		t.Fatalf("startxref offset %d out of bounds (len=%d)", xrefOffset, len(pdf))
	}
	xrefSection := string(pdf[xrefOffset:])
	if !strings.HasPrefix(xrefSection, "xref\n0 6\n0000000000 65535 f \n") {
		t.Fatalf("unexpected xref header at offset %d: %q", xrefOffset, xrefSection[:min(60, len(xrefSection))])
	}

	lines := strings.Split(xrefSection, "\n")
	if len(lines) < 8 {
		t.Fatalf("truncated xref table: %d lines", len(lines))
	}
	for objID := 1; objID <= 5; objID++ {
		entry := lines[2+objID]
		if len(entry) != 19 { // 20 bytes including '\n'
			t.Fatalf("xref entry %d length = %d (want 19 before newline): %q", objID, len(entry), entry)
		}
		fields := strings.Fields(entry)
		if len(fields) != 3 || fields[1] != "00000" || fields[2] != "n" {
			t.Fatalf("malformed xref entry %d: %q", objID, entry)
		}
		off, err := strconv.Atoi(fields[0])
		if err != nil {
			t.Fatalf("bad offset in xref entry %d: %v", objID, err)
		}
		wantPrefix := strconv.Itoa(objID) + " 0 obj\n"
		if off < 0 || off+len(wantPrefix) > len(pdf) || string(pdf[off:off+len(wantPrefix)]) != wantPrefix {
			t.Fatalf("xref entry %d points to %q, want %q", objID, string(pdf[off:min(len(pdf), off+16)]), wantPrefix)
		}
	}
}

func TestBuildImagePDFCanvasMode(t *testing.T) {
	jpg := makeTestJPEG(t, 1600, 1000, color.RGBA{R: 250, G: 251, B: 252, A: 255})
	pdf, err := BuildImagePDF(jpg, 1600, 1000, "canvas")
	if err != nil {
		t.Fatalf("BuildImagePDF(canvas): %v", err)
	}
	verifyPDFStructure(t, pdf, jpg)

	// 1600x1000 @ 144 DPI => 800x500 pt MediaBox
	if !bytes.Contains(pdf, []byte("/MediaBox [0 0 800 500]")) {
		t.Fatalf("expected /MediaBox [0 0 800 500], got:\n%s", string(pdf[:min(len(pdf), 500)]))
	}
	if !bytes.Contains(pdf, []byte("/Width 1600 /Height 1000")) {
		t.Fatalf("expected /Width 1600 /Height 1000")
	}
	if !bytes.Contains(pdf, []byte("800 0 0 500 0 0 cm")) {
		t.Fatalf("expected full-bleed image transform 800 0 0 500 0 0 cm")
	}
}

func TestBuildImagePDFCanvasClampingPreservesAspectRatio(t *testing.T) {
	// Very small image scales up to minimum 144 pt max side preserving 2:1 ratio.
	smallGeom, err := ComputePDFPageGeometry(100, 50, "")
	if err != nil {
		t.Fatalf("ComputePDFPageGeometry(small): %v", err)
	}
	if math.Abs(smallGeom.PageWidth-144.0) > 1e-3 || math.Abs(smallGeom.PageHeight-72.0) > 1e-3 {
		t.Fatalf("small clamped page = %.3fx%.3f, want 144x72", smallGeom.PageWidth, smallGeom.PageHeight)
	}

	// Very large image scales down to 14400 pt max side preserving 4:3 ratio.
	hugeGeom, err := ComputePDFPageGeometry(32000, 24000, "canvas")
	if err != nil {
		t.Fatalf("ComputePDFPageGeometry(huge): %v", err)
	}
	if math.Abs(hugeGeom.PageWidth-14400.0) > 1e-3 || math.Abs(hugeGeom.PageHeight-10800.0) > 1e-3 {
		t.Fatalf("huge clamped page = %.3fx%.3f, want 14400x10800", hugeGeom.PageWidth, hugeGeom.PageHeight)
	}
}

func TestBuildImagePDFA4LandscapeAndPortrait(t *testing.T) {
	darkBg := color.RGBA{R: 24, G: 26, B: 31, A: 255}
	jpgLand := makeTestJPEG(t, 1200, 800, darkBg)
	pdfLand, err := BuildImagePDF(jpgLand, 1200, 800, "a4")
	if err != nil {
		t.Fatalf("BuildImagePDF(a4 landscape): %v", err)
	}
	verifyPDFStructure(t, pdfLand, jpgLand)
	if !bytes.Contains(pdfLand, []byte("/MediaBox [0 0 841.89 595.28]")) {
		t.Fatalf("expected A4 landscape MediaBox [0 0 841.89 595.28]")
	}
	// Dark theme background fill should NOT be pure white 1 1 1 rg.
	if bytes.Contains(pdfLand, []byte("1 1 1 rg")) {
		t.Fatalf("dark-background A4 page should fill matching dark margins, not pure white")
	}

	jpgPort := makeTestJPEG(t, 600, 1000, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	pdfPort, err := BuildImagePDF(jpgPort, 600, 1000, "a4")
	if err != nil {
		t.Fatalf("BuildImagePDF(a4 portrait): %v", err)
	}
	verifyPDFStructure(t, pdfPort, jpgPort)
	if !bytes.Contains(pdfPort, []byte("/MediaBox [0 0 595.28 841.89]")) {
		t.Fatalf("expected A4 portrait MediaBox [0 0 595.28 841.89]")
	}

	geom, err := ComputePDFPageGeometry(600, 1000, "a4")
	if err != nil {
		t.Fatal(err)
	}
	// Check centered with >= 24pt margin on all sides and exact 0.6 aspect ratio.
	if geom.ImageX < 23.99 || geom.ImageY < 23.99 {
		t.Fatalf("margins violated: x=%.2f y=%.2f", geom.ImageX, geom.ImageY)
	}
	if math.Abs((geom.ImageWidth/geom.ImageHeight)-0.6) > 1e-4 {
		t.Fatalf("aspect ratio drifted: got %.6f, want 0.6", geom.ImageWidth/geom.ImageHeight)
	}
}

func TestBuildImagePDFLetterLandscapeAndPortrait(t *testing.T) {
	jpgLand := makeTestJPEG(t, 1000, 1000, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	pdfLand, err := BuildImagePDF(jpgLand, 1000, 1000, "letter")
	if err != nil {
		t.Fatalf("BuildImagePDF(letter landscape): %v", err)
	}
	verifyPDFStructure(t, pdfLand, jpgLand)
	if !bytes.Contains(pdfLand, []byte("/MediaBox [0 0 792 612]")) {
		t.Fatalf("expected US Letter landscape MediaBox [0 0 792 612]")
	}

	jpgPort := makeTestJPEG(t, 800, 1200, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	pdfPort, err := BuildImagePDF(jpgPort, 800, 1200, "letter")
	if err != nil {
		t.Fatalf("BuildImagePDF(letter portrait): %v", err)
	}
	verifyPDFStructure(t, pdfPort, jpgPort)
	if !bytes.Contains(pdfPort, []byte("/MediaBox [0 0 612 792]")) {
		t.Fatalf("expected US Letter portrait MediaBox [0 0 612 792]")
	}
}

func TestBuildImagePDFValidationErrors(t *testing.T) {
	validJPG := makeTestJPEG(t, 32, 32, color.RGBA{R: 200, G: 200, B: 200, A: 255})

	cases := []struct {
		name     string
		data     []byte
		w, h     int
		pageMode string
	}{
		{"empty data", nil, 100, 100, "canvas"},
		{"non-jpeg png header", []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}, 100, 100, "canvas"},
		{"zero width", validJPG, 0, 100, "canvas"},
		{"negative height", validJPG, 100, -1, "canvas"},
		{"huge dimensions", validJPG, MaxExportImageDimension + 1, 100, "canvas"},
		{"unknown page mode", validJPG, 100, 100, "tabloid"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildImagePDF(tc.data, tc.w, tc.h, tc.pageMode); err == nil {
				t.Fatalf("BuildImagePDF(%s) succeeded, want error", tc.name)
			}
		})
	}

	// Oversized payload guard (without allocating 51 MiB if avoidable? 50 MiB + 1 byte is small enough in Go tests).
	oversized := make([]byte, MaxExportImageBytes+1)
	oversized[0] = 0xFF
	oversized[1] = 0xD8
	if _, err := BuildImagePDF(oversized, 100, 100, "canvas"); err == nil {
		t.Fatalf("BuildImagePDF(oversized) succeeded, want error")
	}
}

func TestSanitizeExportFilename(t *testing.T) {
	tests := []struct {
		title string
		ext   string
		want  string
	}{
		{"Q3 Roadmap", "pdf", "Q3 Roadmap.pdf"},
		{"  My / Bad: File?*Name  ", ".JPG", "My Bad File Name.jpg"},
		{"board.pdf", "pdf", "board.pdf"},
		{"...", "png", "canvas.png"},
		{"", ".jpg", "canvas.jpg"},
		{"މަޝްރޫޢު ޕްލޭން", "pdf", "މަޝްރޫޢު ޕްލޭން.pdf"},
	}
	for _, tc := range tests {
		if got := SanitizeExportFilename(tc.title, tc.ext); got != tc.want {
			t.Errorf("SanitizeExportFilename(%q, %q) = %q, want %q", tc.title, tc.ext, got, tc.want)
		}
	}
}
