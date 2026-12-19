package canvas

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"strings"
	"unicode"
)

const (
	// MaxExportImageBytes caps incoming canvas snapshot image payloads (50 MiB).
	MaxExportImageBytes = 50 << 20
	// MaxExportImageDimension guards against malformed or huge pixel dimensions.
	MaxExportImageDimension = 32768

	// DefaultCanvasPDFDPI maps 2x Retina pixels (144 DPI) to natural PDF points (72 pt/in).
	DefaultCanvasPDFDPI = 144.0

	pdfMinPagePt = 144.0
	pdfMaxPagePt = 14400.0

	pdfMarginPt     = 24.0
	pdfA4ShortPt    = 595.28
	pdfA4LongPt     = 841.89
	pdfLetterShort  = 612.0
	pdfLetterLongPt = 792.0
)

// PDFPageGeometry holds computed page and image placement metrics in PDF points.
type PDFPageGeometry struct {
	PageWidth  float64
	PageHeight float64
	ImageX     float64
	ImageY     float64
	ImageWidth float64
	ImageHeight float64
	HasMargins bool
}

// ComputePDFPageGeometry calculates page /MediaBox and image placement in points
// for pageMode ("canvas", "a4", or "letter").
func ComputePDFPageGeometry(widthPx, heightPx int, pageMode string) (PDFPageGeometry, error) {
	if widthPx <= 0 || heightPx <= 0 {
		return PDFPageGeometry{}, errors.New("image dimensions must be positive")
	}
	if widthPx > MaxExportImageDimension || heightPx > MaxExportImageDimension {
		return PDFPageGeometry{}, fmt.Errorf("image dimensions exceed maximum %d px", MaxExportImageDimension)
	}

	mode := strings.ToLower(strings.TrimSpace(pageMode))
	if mode == "" {
		mode = "canvas"
	}

	w := float64(widthPx)
	h := float64(heightPx)

	switch mode {
	case "canvas":
		wPt := w * 72.0 / DefaultCanvasPDFDPI
		hPt := h * 72.0 / DefaultCanvasPDFDPI
		maxDim := math.Max(wPt, hPt)
		if maxDim > pdfMaxPagePt {
			s := pdfMaxPagePt / maxDim
			wPt *= s
			hPt *= s
		} else if maxDim < pdfMinPagePt {
			s := pdfMinPagePt / maxDim
			wPt *= s
			hPt *= s
			if math.Max(wPt, hPt) > pdfMaxPagePt {
				s2 := pdfMaxPagePt / math.Max(wPt, hPt)
				wPt *= s2
				hPt *= s2
			}
		}
		if wPt < 1.0 {
			wPt = 1.0
		}
		if hPt < 1.0 {
			hPt = 1.0
		}
		return PDFPageGeometry{
			PageWidth:   wPt,
			PageHeight:  hPt,
			ImageX:      0,
			ImageY:      0,
			ImageWidth:  wPt,
			ImageHeight: hPt,
			HasMargins:  false,
		}, nil

	case "a4":
		pageW, pageH := pdfA4ShortPt, pdfA4LongPt
		if widthPx >= heightPx {
			pageW, pageH = pdfA4LongPt, pdfA4ShortPt
		}
		return fitOnPagedSheet(w, h, pageW, pageH, pdfMarginPt), nil

	case "letter":
		pageW, pageH := pdfLetterShort, pdfLetterLongPt
		if widthPx >= heightPx {
			pageW, pageH = pdfLetterLongPt, pdfLetterShort
		}
		return fitOnPagedSheet(w, h, pageW, pageH, pdfMarginPt), nil

	default:
		return PDFPageGeometry{}, fmt.Errorf("unsupported PDF page mode %q (expected canvas, a4, or letter)", pageMode)
	}
}

func fitOnPagedSheet(wPx, hPx, pageW, pageH, margin float64) PDFPageGeometry {
	availW := math.Max(1.0, pageW-margin*2)
	availH := math.Max(1.0, pageH-margin*2)
	scale := math.Min(availW/wPx, availH/hPx)
	imgW := wPx * scale
	imgH := hPx * scale
	imgX := (pageW - imgW) / 2.0
	imgY := (pageH - imgH) / 2.0
	return PDFPageGeometry{
		PageWidth:   pageW,
		PageHeight:  pageH,
		ImageX:      imgX,
		ImageY:      imgY,
		ImageWidth:  imgW,
		ImageHeight: imgH,
		HasMargins:  true,
	}
}

// detectJPEGCornerFillRGB samples the top-left corner pixel of a valid JPEG so
// A4/Letter margins match dark or light canvas surfaces seamlessly. Falls back
// to pure white (1, 1, 1) when decoding is unavailable or fails.
func detectJPEGCornerFillRGB(jpegBytes []byte) (float64, float64, float64) {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return 1.0, 1.0, 1.0
	}
	b := img.Bounds()
	if b.Empty() {
		return 1.0, 1.0, 1.0
	}
	r16, g16, b16, _ := img.At(b.Min.X, b.Min.Y).RGBA()
	return float64(r16) / 65535.0, float64(g16) / 65535.0, float64(b16) / 65535.0
}

func fmtPDFNum(v float64) string {
	// Format cleanly up to 4 decimals without trailing zeros.
	s := fmt.Sprintf("%.4f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// BuildImagePDF embeds raw JPEG bytes directly as a single-page PDF 1.4
// document using /DCTDecode (zero re-encoding).
// Supported pageMode values: "canvas" (default), "a4", "letter".
func BuildImagePDF(jpegBytes []byte, widthPx, heightPx int, pageMode string) ([]byte, error) {
	if len(jpegBytes) < 4 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return nil, errors.New("invalid JPEG image data")
	}
	if len(jpegBytes) > MaxExportImageBytes {
		return nil, fmt.Errorf("JPEG payload exceeds maximum %d bytes", MaxExportImageBytes)
	}

	geom, err := ComputePDFPageGeometry(widthPx, heightPx, pageMode)
	if err != nil {
		return nil, err
	}

	var content bytes.Buffer
	if geom.HasMargins {
		r, g, b := detectJPEGCornerFillRGB(jpegBytes)
		fmt.Fprintf(
			&content,
			"q\n%s %s %s rg\n0 0 %s %s re\nf\nQ\n",
			fmtPDFNum(r),
			fmtPDFNum(g),
			fmtPDFNum(b),
			fmtPDFNum(geom.PageWidth),
			fmtPDFNum(geom.PageHeight),
		)
	}
	fmt.Fprintf(
		&content,
		"q\n%s 0 0 %s %s %s cm\n/Im0 Do\nQ\n",
		fmtPDFNum(geom.ImageWidth),
		fmtPDFNum(geom.ImageHeight),
		fmtPDFNum(geom.ImageX),
		fmtPDFNum(geom.ImageY),
	)
	contentBytes := content.Bytes()

	// Pre-allocate buffer for header + metadata + JPEG stream + xref.
	var buf bytes.Buffer
	buf.Grow(len(jpegBytes) + 1024)

	// PDF 1.4 header + binary hint comment.
	buf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	offsets := make([]int, 6) // 1..5 used; index 0 is free head.

	// 1: Catalog
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2: Pages
	offsets[2] = buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")

	// 3: Page
	offsets[3] = buf.Len()
	fmt.Fprintf(
		&buf,
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources << /XObject << /Im0 4 0 R >> /ProcSet [/PDF /ImageC] >> /Contents 5 0 R >>\nendobj\n",
		fmtPDFNum(geom.PageWidth),
		fmtPDFNum(geom.PageHeight),
	)

	// 4: Image XObject (/DCTDecode raw JPEG)
	offsets[4] = buf.Len()
	fmt.Fprintf(
		&buf,
		"4 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
		widthPx,
		heightPx,
		len(jpegBytes),
	)
	buf.Write(jpegBytes)
	buf.WriteString("\nendstream\nendobj\n")

	// 5: Page content stream
	offsets[5] = buf.Len()
	fmt.Fprintf(
		&buf,
		"5 0 obj\n<< /Length %d >>\nstream\n",
		len(contentBytes),
	)
	buf.Write(contentBytes)
	buf.WriteString("endstream\nendobj\n")

	// xref table (exact 20-byte entries per PDF 1.4 §3.4.3)
	xrefOffset := buf.Len()
	buf.WriteString("xref\n0 6\n")
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}

	// trailer
	fmt.Fprintf(
		&buf,
		"trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		xrefOffset,
	)

	return buf.Bytes(), nil
}

// SanitizeExportFilename produces a safe cross-platform filename for canvas
// exports, appending the normalized lowercase extension when provided.
func SanitizeExportFilename(title, ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}

	clean := strings.TrimSpace(title)
	if ext != "" && strings.HasSuffix(strings.ToLower(clean), ext) {
		clean = strings.TrimSpace(clean[:len(clean)-len(ext)])
	}

	var b strings.Builder
	lastSpace := false
	runeCount := 0
	for _, r := range clean {
		if runeCount >= 100 {
			break
		}
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
				runeCount++
			}
			continue
		}
		if unicode.IsSpace(r) {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
				runeCount++
			}
			continue
		}
		b.WriteRune(r)
		lastSpace = false
		runeCount++
	}

	base := strings.Trim(b.String(), " .")
	if base == "" {
		base = "canvas"
	}
	return base + ext
}
