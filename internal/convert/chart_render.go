package convert

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"edzet/internal/model"
)

const maxChartOutput = 32 << 20

// RenderChartImage accepts only the self-contained output of spreadsheets.ChartSVG.
// Chromium loads it as an inert image, never as a navigable SVG document.
func RenderChartImage(ctx context.Context, svg []byte, format string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if format != "png" && format != "pdf" {
		return nil, &model.Error{Code: model.ErrValidation, Message: "chart image format must be png or pdf"}
	}
	w, h, err := chartDimensions(ctx, svg)
	if err != nil {
		return nil, err
	}
	browser, err := findHeadlessBrowser()
	if err != nil {
		return nil, &model.Error{Code: model.ErrUnavailable, Message: "Chart image export requires a local Chromium browser. Check EDZET_PDF_BROWSER."}
	}
	dir, err := os.MkdirTemp("", "edzet-chart-render-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// Explicit page dimensions avoid paper-size defaults and fit-to-page scaling.
	markup := fmt.Sprintf(`<!doctype html><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'">
<title>Edzet chart</title><style>
@page { size: %[1]dpx %[2]dpx; margin: 0 }
html, body, img { display:block; margin:0; padding:0; width:%[1]dpx; height:%[2]dpx; overflow:hidden; background:white; print-color-adjust:exact }
</style><img alt="" src="data:image/svg+xml;base64,%[3]s">`, w, h, base64.StdEncoding.EncodeToString(svg))
	source := filepath.Join(dir, "chart.html")
	if err := os.WriteFile(source, []byte(markup), 0600); err != nil {
		return nil, err
	}
	output := filepath.Join(dir, "chart."+format)
	args := []string{
		"--headless", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-sync", "--disable-background-networking",
		"--disable-component-update", "--mute-audio", "--hide-scrollbars",
		"--user-data-dir=" + filepath.Join(dir, "profile"),
	}
	if format == "png" {
		args = append(args, "--force-device-scale-factor=2", fmt.Sprintf("--window-size=%d,%d", w, h), "--screenshot="+output)
	} else {
		args = append(args, "--no-pdf-header-footer", "--print-to-pdf="+output)
	}
	ctx, cancel := context.WithTimeout(ctx, slideRenderTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, browser, append(args, slideFileURL(source))...)
	cmd.Dir, cmd.Env, cmd.WaitDelay = dir, headlessBrowserEnv(dir), 5*time.Second
	failed := &model.Error{Code: model.ErrUnavailable, Message: "Headless chart renderer failed to produce a valid " + strings.ToUpper(format) + "."}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, failed
	}
	file, err := os.Open(output)
	if err != nil {
		return nil, failed
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxChartOutput+1))
	if err != nil || len(data) > maxChartOutput {
		return nil, failed
	}
	if format == "pdf" {
		if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("%%EOF")) || !validChartPage(data, w, h) {
			return nil, failed
		}
		return data, nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 2*w || cfg.Height != 2*h || !bytes.HasSuffix(data, []byte("IEND\xaeB\x60\x82")) {
		return nil, failed
	}
	return chartPNGResolution(data), nil
}

// Check the single MediaBox in local Chromium output without changing it.
// Chromium rounds CSS page sizes to its print resolution, e.g. 363.12pt
// for 484 CSS pixels. Allow at most 0.2pt of rounding on each dimension.
func validChartPage(data []byte, w, h int) bool {
	const key = "/MediaBox"
	_, rest, found := bytes.Cut(data, []byte(key))
	if !found || bytes.Contains(rest, []byte(key)) {
		return false
	}
	rest = bytes.TrimLeft(rest, " \t\r\n")
	if len(rest) == 0 || rest[0] != '[' {
		return false
	}
	box, _, found := bytes.Cut(rest[1:], []byte("]"))
	if !found || len(box) > 64 {
		return false
	}
	parts := bytes.Fields(box)
	if len(parts) != 4 || string(parts[0]) != "0" || string(parts[1]) != "0" {
		return false
	}
	width, height := float64(w)*3/4, float64(h)*3/4
	for i, want := range []float64{width, height} {
		v, err := strconv.ParseFloat(string(parts[i+2]), 64)
		if err != nil || !(math.Abs(v-want) <= 0.2) {
			return false
		}
	}
	return true
}

var localSVGURLRef = regexp.MustCompile(`^url\(#[a-zA-Z0-9_-]+\)$`)

func validChartSVGHeight(h int) bool {
	if h == 560 || h == 576 || h == 610 {
		return true
	}
	return h >= 484 && h <= 12748 && (h-460)%24 == 0
}

// Restrict input to the small SVG dialect and canvas envelope emitted by
// ChartSVG (840 CSS pixels and at most 512 two-entry legend rows).
func chartDimensions(ctx context.Context, svg []byte) (int, int, error) {
	invalid := &model.Error{Code: model.ErrValidation, Message: "Invalid or oversized chart SVG."}
	if len(svg) == 0 || len(svg) > 8<<20 {
		return 0, 0, invalid
	}
	d := xml.NewDecoder(bytes.NewReader(svg))
	var w, h, depth int
	var text bool
	for {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, invalid
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if depth >= 8 || len(e.Attr) > 32 || e.Name.Space != "http://www.w3.org/2000/svg" || (depth == 0) != (e.Name.Local == "svg") {
				return 0, 0, invalid
			}
			switch e.Name.Local {
			case "svg":
				if w != 0 {
					return 0, 0, invalid
				}
				var box string
				for _, attr := range e.Attr {
					switch attr.Name.Local {
					case "width":
						w, _ = strconv.Atoi(attr.Value)
					case "height":
						h, _ = strconv.Atoi(attr.Value)
					case "viewBox":
						box = attr.Value
					}
				}
				if w != 840 || !validChartSVGHeight(h) || box != fmt.Sprintf("0 0 %d %d", w, h) {
					return 0, 0, invalid
				}
			case "text":
				text = true
			case "title", "desc", "g", "circle", "rect", "path", "defs", "clipPath", "marker", "line", "polygon", "tspan":
			default:
				return 0, 0, invalid
			}
			for i, attr := range e.Attr {
				for _, prev := range e.Attr[:i] {
					if attr.Name == prev.Name {
						return 0, 0, invalid
					}
				}
				name := strings.ToLower(attr.Name.Local)
				if attr.Name.Space != "" || strings.HasPrefix(name, "on") || name == "href" || name == "style" {
					return 0, 0, invalid
				}
				if strings.Contains(strings.ToLower(attr.Value), "url(") {
					if (name != "clip-path" && name != "marker-end") || !localSVGURLRef.MatchString(attr.Value) {
						return 0, 0, invalid
					}
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(e)) != 0 {
				return 0, 0, invalid
			}
		default:
			return 0, 0, invalid
		}
	}
	if depth != 0 || !text {
		return 0, 0, invalid
	}
	return w, h, nil
}

// Chromium screenshots carry pixel dimensions only. Set 192 DPI so inserting
// the 2x PNG into a document preserves the chart's original physical size.
func chartPNGResolution(data []byte) []byte {
	var chunk [21]byte
	binary.BigEndian.PutUint32(chunk[:], 9)
	copy(chunk[4:], "pHYs")
	binary.BigEndian.PutUint32(chunk[8:], 7559)
	binary.BigEndian.PutUint32(chunk[12:], 7559)
	chunk[16] = 1
	binary.BigEndian.PutUint32(chunk[17:], crc32.ChecksumIEEE(chunk[4:17]))
	for at := 33; at <= len(data)-12; {
		size := int(binary.BigEndian.Uint32(data[at:]))
		if size < 0 || size > len(data)-at-12 || string(data[at+4:at+8]) == "IDAT" {
			break
		}
		if size == 9 && string(data[at+4:at+8]) == "pHYs" {
			copy(data[at:], chunk[:])
			return data
		}
		at += 12 + size
	}
	// Signature and IHDR occupy the first 33 bytes of every valid PNG.
	data = append(data, chunk[:]...)
	copy(data[54:], data[33:len(data)-21])
	copy(data[33:], chunk[:])
	return data
}
