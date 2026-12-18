package convert

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/spreadsheets"
)

func chartRenderFixture(t *testing.T) []byte {
	t.Helper()
	wb := spreadsheets.NewWorkbook("Data", true)
	s := wb.Sheets[0]
	s.Cells = map[string]string{"A1": "Place", "B1": "ޚަރަދު", "A2": "މާލެ", "B2": "40", "A3": "އައްޑޫ", "B3": "-10", "A4": "North", "B4": "27"}
	c := spreadsheets.Chart{ID: "sales", Type: "column", Title: "ދިވެހި · Sales 2026", Range: "A1:B4"}
	p, err := spreadsheets.PreviewChart(wb, s, c)
	if err != nil {
		t.Fatal(err)
	}
	svg, err := spreadsheets.ChartSVG(c, p)
	if err != nil {
		t.Fatal(err)
	}
	return svg
}

func TestChartImageValidation(t *testing.T) {
	svg := chartRenderFixture(t)
	w, h, err := chartDimensions(t.Context(), svg)
	if err != nil || w != 840 || h != 484 {
		t.Fatal(w, h, err)
	}
	t.Setenv("EDZET_PDF_BROWSER", filepath.Join(t.TempDir(), "missing"))
	for _, bad := range []string{
		"", "<html/>", string(svg[:len(svg)-2]), string(svg) + string(svg),
		strings.Replace(string(svg), `width="840"`, `width="-1"`, 1),
		strings.Replace(string(svg), `width="840"`, `width="2" width="840"`, 1),
		strings.Replace(string(svg), `height="484"`, `height="99999999999999999999"`, 1),
		strings.Replace(string(svg), "0 0 840 484", "0 0 1 1", 1),
		strings.Replace(string(svg), "<svg ", `<svg onload="alert()" `, 1),
		strings.Replace(string(svg), "</svg>", `<script>alert()</script></svg>`, 1),
		strings.Replace(string(svg), "</svg>", `<image href="https://invalid.example"/></svg>`, 1),
		strings.Replace(string(svg), "</svg>", `<path fill="url(#r)"/></svg>`, 1),
		"<!DOCTYPE svg>" + string(svg),
	} {
		if _, err := RenderChartImage(t.Context(), []byte(bad), "png"); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	if _, err := RenderChartImage(t.Context(), make([]byte, 8<<20+1), "pdf"); !errors.Is(err, model.ErrValidation) {
		t.Fatal(err)
	}
	if _, err := RenderChartImage(t.Context(), svg, "jpg"); !errors.Is(err, model.ErrValidation) {
		t.Fatal(err)
	}
	if _, err := RenderChartImage(t.Context(), svg, "pdf"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := RenderChartImage(ctx, svg, "png"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestValidChartPage(t *testing.T) {
	for _, input := range []string{"/MediaBox [0 0 630 363.12]", "/MediaBox[0 0 630 362.88]", "/MediaBox [0 0 630 363]"} {
		data := []byte(input)
		if !validChartPage(data, 840, 484) || string(data) != input {
			t.Fatal(string(data))
		}
	}
	for _, bad := range []string{"", "/MediaBox [0 0 630 NaN]", "/MediaBox [0 0 612 792]", "/MediaBox [0 0 630 363] /MediaBox [0 0 630 363]"} {
		if validChartPage([]byte(bad), 840, 484) {
			t.Fatal(bad)
		}
	}
}

func TestChartPNGResolution(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 4))); err != nil {
		t.Fatal(err)
	}
	data := chartPNGResolution(chartPNGResolution(b.Bytes()))
	if bytes.Count(data, []byte("pHYs")) != 1 {
		t.Fatal("missing or duplicate physical resolution")
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func TestChartImageChromium(t *testing.T) {
	if os.Getenv("EDZET_TEST_CHART_RENDER") != "1" || os.Getenv("EDZET_PDF_BROWSER") == "" {
		t.Skip("requires an explicitly selected local headless Chromium")
	}
	svg := chartRenderFixture(t)
	for _, format := range []string{"png", "pdf"} {
		data, err := RenderChartImage(t.Context(), svg, format)
		if err != nil {
			t.Fatal(format, err)
		}
		if format == "png" {
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds() != image.Rect(0, 0, 1680, 968) || color.NRGBAModel.Convert(img.At(0, 0)) != (color.NRGBA{255, 255, 255, 255}) {
				t.Fatal("wrong dimensions or background", err)
			}
		} else if !bytes.Contains(data, []byte("/Font")) || bytes.Contains(data, []byte("/Subtype /Image")) {
			t.Fatal("expected vector chart text and shapes")
		}
	}
}
