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
	if !validChartPage([]byte("/MediaBox [0 0 630 457.5]"), 840, 610) {
		t.Fatal("expected h=610 map PDF MediaBox 457.5pt to be accepted")
	}
	for _, bad := range []string{"", "/MediaBox [0 0 630 NaN]", "/MediaBox [0 0 612 792]", "/MediaBox [0 0 630 363] /MediaBox [0 0 630 363]"} {
		if validChartPage([]byte(bad), 840, 484) {
			t.Fatal(bad)
		}
	}
}

func TestChartDimensionsAllChartFamilies(t *testing.T) {
	ctx := t.Context()
	// Radar
	{
		wb := spreadsheets.NewWorkbook("Radar", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "Metric", "B1": "Plan", "C1": "Actual",
			"A2": "Speed", "B2": "80", "C2": "90",
			"A3": "Cost", "B3": "70", "C3": "65",
			"A4": "Quality", "B4": "85", "C4": "88",
		}
		c := spreadsheets.Chart{Schema: 2, ID: "r1", Type: "radar", Range: "A1:C4", Headers: "first", Title: "Radar"}
		p, err := spreadsheets.PreviewChart(wb, s, c)
		if err != nil {
			t.Fatalf("radar preview: %v", err)
		}
		svg, err := spreadsheets.ChartSVG(c, p)
		if err != nil {
			t.Fatalf("radar svg: %v", err)
		}
		if w, h, err := chartDimensions(ctx, svg); err != nil || w != 840 || h < 484 {
			t.Fatalf("radar chartDimensions = (%d,%d,%v)", w, h, err)
		}
	}
	// Graph (network, sankey, alluvial, chord)
	{
		wb := spreadsheets.NewWorkbook("Graph", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "Src", "B1": "Dst", "C1": "Weight",
			"A2": "A", "B2": "B", "C2": "10",
			"A3": "B", "B3": "C", "C3": "6",
			"A4": "A", "B4": "C", "C4": "4",
		}
		for _, kind := range []string{"network", "sankey", "chord"} {
			c := spreadsheets.Chart{
				Schema: 2, ID: "g-" + kind, Type: kind, Range: "A1:C4", Headers: "first", Title: kind,
				Graph: &spreadsheets.GraphOptions{Source: "A", Target: "B", Weight: "C", Directed: kind == "network"},
			}
			p, err := spreadsheets.PreviewChart(wb, s, c)
			if err != nil {
				t.Fatalf("%s preview: %v", kind, err)
			}
			svg, err := spreadsheets.ChartSVG(c, p)
			if err != nil {
				t.Fatalf("%s svg: %v", kind, err)
			}
			if w, h, err := chartDimensions(ctx, svg); err != nil || w != 840 || (h != 560 && h != 576) {
				t.Fatalf("%s chartDimensions = (%d,%d,%v)", kind, w, h, err)
			}
		}
	}
	// Hierarchy (treemap, sunburst)
	{
		wb := spreadsheets.NewWorkbook("Hier", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "ID", "B1": "Parent", "C1": "Val",
			"A2": "Root", "B2": "", "C2": "",
			"A3": "North", "B3": "Root", "C3": "40",
			"A4": "South", "B4": "Root", "C4": "60",
		}
		for _, kind := range []string{"treemap", "sunburst"} {
			c := spreadsheets.Chart{
				Schema: 2, ID: "h-" + kind, Type: kind, Range: "A1:C4", Headers: "first", Title: kind,
				Hierarchy: &spreadsheets.HierarchyOptions{ID: "A", Parent: "B", Value: "C"},
			}
			p, err := spreadsheets.PreviewChart(wb, s, c)
			if err != nil {
				t.Fatalf("%s preview: %v", kind, err)
			}
			svg, err := spreadsheets.ChartSVG(c, p)
			if err != nil {
				t.Fatalf("%s svg: %v", kind, err)
			}
			if w, h, err := chartDimensions(ctx, svg); err != nil || w != 840 || h != 560 {
				t.Fatalf("%s chartDimensions = (%d,%d,%v)", kind, w, h, err)
			}
		}
	}
	// GeoMap (geomap, markermap, arcmap)
	{
		wb := spreadsheets.NewWorkbook("Map", false)
		s := wb.Sheets[0]
		s.Cells = map[string]string{
			"A1": "Atoll", "B1": "Val", "C1": "Lat", "D1": "Lon", "E1": "DstLat", "F1": "DstLon",
			"A2": "MV-MLE", "B2": "100", "C2": "4.175", "D2": "73.509", "E2": "-0.63", "F2": "73.158",
			"A3": "MV-01", "B3": "65", "C3": "-0.63", "D3": "73.158", "E3": "4.175", "F3": "73.509",
		}
		mapCases := []spreadsheets.Chart{
			{
				Schema: 2, ID: "m-geo", Type: "geomap", Range: "A1:B3", Headers: "first", Title: "Geo",
				Map: &spreadsheets.MapOptions{Preset: spreadsheets.DefaultMapPreset, Projection: "mercator", Key: "A", Value: "B"},
			},
			{
				Schema: 2, ID: "m-mk", Type: "markermap", Range: "A1:D3", Headers: "first", Title: "Markers",
				Map: &spreadsheets.MapOptions{Preset: spreadsheets.DefaultMapPreset, Projection: "mercator", Label: "A", Value: "B", Lat: "C", Lon: "D"},
			},
			{
				Schema: 2, ID: "m-arc", Type: "arcmap", Range: "A1:F3", Headers: "first", Title: "Arcs",
				Map: &spreadsheets.MapOptions{Preset: spreadsheets.DefaultMapPreset, Projection: "mercator", FromLat: "C", FromLon: "D", ToLat: "E", ToLon: "F", Weight: "B", Directed: true},
			},
		}
		for _, c := range mapCases {
			p, err := spreadsheets.PreviewChart(wb, s, c)
			if err != nil {
				t.Fatalf("%s preview: %v", c.Type, err)
			}
			svg, err := spreadsheets.ChartSVG(c, p)
			if err != nil {
				t.Fatalf("%s svg: %v", c.Type, err)
			}
			if w, h, err := chartDimensions(ctx, svg); err != nil || w != 840 || h != 610 {
				t.Fatalf("%s chartDimensions = (%d,%d,%v)", c.Type, w, h, err)
			}
		}
	}
	// Reject remote URLs on clip-path / marker-end
	svg := chartRenderFixture(t)
	for _, bad := range []string{
		strings.Replace(string(svg), "</svg>", `<g clip-path="url(https://evil.example/#c)"></g></svg>`, 1),
		strings.Replace(string(svg), "</svg>", `<path marker-end="url(http://evil.example/#m)"/></svg>`, 1),
	} {
		if _, _, err := chartDimensions(ctx, []byte(bad)); !errors.Is(err, model.ErrValidation) {
			t.Fatalf("expected ErrValidation for remote url(), got %v", err)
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
