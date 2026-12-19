package design

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

type Finding struct {
	Code    string `json:"code"`
	LayerID string `json:"layerId"`
	Message string `json:"message"`
}

type rgbaColor struct{ R, G, B, A float64 }

func clampUnit(v float64) float64 { return min(1, max(0, v)) }
func BuildSmartScrim(l Layer) Layer {
	fill := "#ffffff"
	if relativeLuminance(parseHexOrRGBA(l.Color, rgbaColor{})) > .179 {
		fill = "#000000"
	}
	pad := max(8, l.FontSize*.25)
	id := "scrim-" + l.ID
	if len(id) > 128 {
		id = id[:128]
	}
	return Layer{ID: id, Kind: "rect", Name: "Contrast scrim", ParentID: l.ParentID, Rotation: l.Rotation, X: l.X - pad, Y: l.Y - pad, Width: l.Width + 2*pad, Height: l.Height + 2*pad, Fill: fill, Opacity: .94, Visible: true, CornerRadius: pad / 2}
}

func Lint(s Scene) []Finding {
	a := s.Artboard
	out := []Finding{}
	parents := map[string]Layer{}
	for _, l := range s.Layers {
		parents[l.ID] = l
	}
	// Resolve nested rotations and alpha exactly as the Canvas renderer does.
	layers := make([]Layer, len(s.Layers))
	for i, l := range s.Layers {
		for id, n := l.ParentID, 0; id != "" && n < 32; n++ {
			p := parents[id]
			sn, cs := math.Sincos(p.Rotation * math.Pi / 180)
			dx, dy := l.X+l.Width/2-p.X-p.Width/2, l.Y+l.Height/2-p.Y-p.Height/2
			l.X += dx*cs - dy*sn - dx
			l.Y += dx*sn + dy*cs - dy
			l.Rotation += p.Rotation
			l.Opacity *= p.Opacity
			l.Visible = l.Visible && p.Visible
			id = p.ParentID
		}
		if !l.Visible {
			l.Opacity = 0
		}
		layers[i] = l
	}
	for i, l := range layers {
		if l.Opacity == 0 || !(l.Kind == "text" || l.Kind == "icon") {
			continue
		}
		add := func(code, msg string) { out = append(out, Finding{code, l.ID, msg}) }
		sn, cs := math.Sincos(l.Rotation * math.Pi / 180)
		w, h := math.Abs(cs)*l.Width+math.Abs(sn)*l.Height, math.Abs(sn)*l.Width+math.Abs(cs)*l.Height
		x, y := l.X+(l.Width-w)/2, l.Y+(l.Height-h)/2
		if x < 0 || y < 0 || x+w > a.Width || y+h > a.Height {
			add("clipped_layer", "Layer extends past the artboard")
		}
		for _, z := range SafeZones[a.SafeZonePreset] {
			if x < (z.X+z.Width)*a.Width && x+w > z.X*a.Width && y < (z.Y+z.Height)*a.Height && y+h > z.Y*a.Height {
				add("safe_zone_overlap", z.Label)
				break
			}
		}
		if l.Kind != "text" || l.Content == "" {
			continue
		}
		size, line := l.FontSize, l.LineHeight
		if size == 0 {
			size = 48
		}
		if line == 0 {
			line = 1.25
		}
		if !l.AutoFit {
			rows := 0
			for _, part := range strings.Split(l.Content, "\n") {
				width := 0.
				for _, r := range part {
					if !unicode.IsMark(r) {
						width += .54*size + l.LetterSpacing
					}
				}
				rows += max(1, int(math.Ceil(width/l.Width)))
			}
			if float64(rows)*size*line > l.Height {
				add("text_overflow", "Text may overflow. Increase the box or enable auto fit.")
			}
		}
		bg := compositeOver(parseHexOrRGBA(a.BackgroundColor, rgbaColor{}), rgbaColor{1, 1, 1, 1})
		uncertain := a.BackgroundGradient != nil
		for _, b := range layers[:i] {
			sn, cs := math.Sincos(-b.Rotation * math.Pi / 180)
			dx, dy := l.X+l.Width/2-b.X-b.Width/2, l.Y+l.Height/2-b.Y-b.Height/2
			u, v := (dx*cs-dy*sn)*2/b.Width, (dx*sn+dy*cs)*2/b.Height
			if b.Opacity == 0 || math.Abs(u) > 1 || math.Abs(v) > 1 || b.Kind == "ellipse" && u*u+v*v > 1 {
				continue
			}
			if b.Kind == "image" || b.FillGradient != nil {
				uncertain = true
				continue
			}
			if b.Kind == "rect" || b.Kind == "ellipse" {
				c := parseHexOrRGBA(b.Fill, rgbaColor{})
				c.A *= b.Opacity
				bg = compositeOver(c, bg)
				if c.A >= .9 {
					uncertain = false
				}
			}
		}
		if c, ok := tryParseColor(l.HighlightBg); ok {
			bg = compositeOver(c, bg)
			if c.A == 1 {
				uncertain = false
			}
		}
		fg := parseHexOrRGBA(l.Color, rgbaColor{0, 0, 0, 1})
		fg.A *= l.Opacity
		required := 4.5
		if size >= 24 || size >= 18.66 && l.FontWeight >= 700 {
			required = 3
		}
		ratio := contrastRatio(compositeOver(fg, bg), bg)
		if uncertain {
			add("contrast_preview", "Check contrast over the image or gradient in preview")
		} else if ratio < required {
			add("wcag_contrast", fmt.Sprintf("Contrast %.2f:1 needs %.1f:1", ratio, required))
		}
	}
	return out
}

func compositeOver(fg, bg rgbaColor) rgbaColor {
	a := clampUnit(fg.A)
	inv := 1 - a
	return rgbaColor{
		R: fg.R*a + bg.R*inv,
		G: fg.G*a + bg.G*inv,
		B: fg.B*a + bg.B*inv,
		A: 1,
	}
}

func relativeLuminance(c rgbaColor) float64 {
	lin := func(v float64) float64 {
		v = clampUnit(v)
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}

func contrastRatio(a, b rgbaColor) float64 {
	la := relativeLuminance(a)
	lb := relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func parseHexOrRGBA(raw string, fallback rgbaColor) rgbaColor {
	if c, ok := tryParseColor(raw); ok {
		return c
	}
	return fallback
}

func tryParseColor(raw string) (rgbaColor, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "transparent" {
		return rgbaColor{}, true
	}
	if s == "" || s == "none" {
		return rgbaColor{}, false
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		switch len(hex) {
		case 3:
			r, err1 := strconv.ParseUint(strings.Repeat(hex[0:1], 2), 16, 8)
			g, err2 := strconv.ParseUint(strings.Repeat(hex[1:2], 2), 16, 8)
			b, err3 := strconv.ParseUint(strings.Repeat(hex[2:3], 2), 16, 8)
			if err1 == nil && err2 == nil && err3 == nil {
				return rgbaColor{float64(r) / 255, float64(g) / 255, float64(b) / 255, 1}, true
			}
		case 6, 8:
			r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
			g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
			b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
			a := uint64(255)
			var err4 error
			if len(hex) == 8 {
				a, err4 = strconv.ParseUint(hex[6:8], 16, 8)
			}
			if err1 == nil && err2 == nil && err3 == nil && err4 == nil {
				return rgbaColor{float64(r) / 255, float64(g) / 255, float64(b) / 255, float64(a) / 255}, true
			}
		}
		return rgbaColor{}, false
	}
	return rgbaColor{}, false
}
