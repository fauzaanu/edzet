package masking

import (
	"context"
	"image"

	"golang.org/x/image/draw"
)

// CutoutPNG keeps a clean background or a genuine transparent PNG byte-for-byte.
// Only opaque foregrounds need a new matte.
func CutoutPNG(ctx context.Context, data []byte, background bool) ([]byte, error) {
	return NewService(nil).cutoutPNG(ctx, data, background)
}

func (s *Service) cutoutPNG(ctx context.Context, data []byte, background bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Accept 8K planes without lifting the limits for general mask operations.
	source, format, err := decodeImageLimit(data, 8192*8192)
	if err != nil {
		return nil, err
	}
	if background {
		if format == "png" {
			return data, nil
		}
		return encodePNG(ctx, source)
	}
	bounds := source.Bounds()
	img, ok := source.(*image.NRGBA)
	if !ok {
		img = image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(img, img.Bounds(), source, bounds.Min, draw.Src)
	}
	if !img.Opaque() {
		if !hasVisiblePixel(img) {
			return nil, invalid("The cutout is entirely transparent. Regenerate the foreground.")
		}
		if format == "png" {
			return data, nil
		}
		return encodePNG(ctx, img)
	}

	// Limit the working matte and flood queue to 4K per side. Keep the
	// original color pixels and restore the alpha to their full dimensions.
	work := img
	if side := max(bounds.Dx(), bounds.Dy()); side > 4096 {
		work = image.NewNRGBA(image.Rect(0, 0, max(1, bounds.Dx()*4096/side), max(1, bounds.Dy()*4096/side)))
		draw.ApproxBiLinear.Scale(work, work.Rect, img, img.Rect, draw.Src, nil)
	}
	mask, key, err := s.foreground(ctx, work, data)
	if err != nil {
		return nil, err
	}
	if mask.Rect != img.Rect {
		full := image.NewGray(img.Rect)
		draw.ApproxBiLinear.Scale(full, full.Rect, mask, mask.Rect, draw.Src, nil)
		mask = full
	}
	for i, a := range mask.Pix {
		if i%mask.Stride == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if key != (rgb{}) && a != 0 && (a < 255 || touchesClear(mask, i)) {
			a = despill(img.Pix[i*4:], a, key)
		}
		img.Pix[i*4+3] = a
	}
	if !hasVisiblePixel(img) || img.Opaque() {
		return nil, invalid("Could not isolate the cutout. Try a contrasting backdrop.")
	}
	return encodePNG(ctx, img)
}

func hasVisiblePixel(img *image.NRGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return true
		}
	}
	return false
}

func (s *Service) foreground(ctx context.Context, img *image.NRGBA, data []byte) (*image.Gray, rgb, error) {
	palette := cutoutPalette(img)
	if len(palette) > 0 {
		checker := len(palette) == 2
		tolerance := .09
		var key rgb
		if chroma(palette[0]) != 0 {
			key, tolerance = palette[0], .14
		}
		mask, err := subjectMatte(ctx, img, palette, tolerance, 0, checker)
		if err != nil {
			return nil, rgb{}, err
		}
		if usableMatte(mask) {
			return mask, key, nil
		}
	}

	// A photograph or a weak color key needs subject isolation. Vision may
	// return a smaller mask. On other platforms (or if it misses), use the
	// same full border palette and tolerance as IsolateSubject on decoded pixels.
	result, err := s.Segment(ctx, SegmentRequest{Image: data, Target: TargetSubject})
	if err == nil {
		mask, err := decodeGrayMask(ctx, result.Mask)
		if err == nil && usableMatte(mask) {
			return mask, rgb{}, nil
		}
	}
	palette = borderPalette(img.Pix, img.Rect.Dx(), img.Rect.Dy())
	mask, err := subjectMatte(ctx, img, palette, .12, 0, true)
	if err != nil {
		return nil, rgb{}, err
	}
	if !usableMatte(mask) {
		return nil, rgb{}, invalid("Could not isolate a foreground subject. Regenerate it on a contrasting backdrop.")
	}
	return mask, rgb{}, nil
}

func usableMatte(mask *image.Gray) bool {
	var visible, clear int
	for _, a := range mask.Pix {
		if a >= 128 {
			visible++
		} else if a <= 16 {
			clear++
		}
	}
	minimum := max(1, int(float64(len(mask.Pix))*minCoverage))
	return visible >= minimum && clear >= minimum
}

// Prefer a deliberate chroma key even when a cropped subject occupies more
// border than the backdrop. Never key an arbitrary second foreground color.
func cutoutPalette(img *image.NRGBA) []rgb {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	candidates := borderPalette(img.Pix, w, h)
	neutral := func(c rgb) bool { return min(c.r, c.g, c.b) >= 120 && max(c.r, c.g, c.b)-min(c.r, c.g, c.b) <= 20 }
	var best []rgb
	for _, c := range candidates {
		if neutral(c) {
			for _, other := range candidates {
				if neutral(other) && colorDistanceSquared(c, other) > 24*24 && checkerBorder(img, c, other) {
					return []rgb{c, other}
				}
			}
		}
		hits, tight, total := 0, 0, 0
		tolerance := 32
		if chroma(c) != 0 {
			tolerance = 50
		}
		forEachBorderPixel(w, h, func(i int) {
			total++
			d := colorDistanceSquared(rgbAt(img.Pix, i), c)
			if d <= tolerance*tolerance {
				hits++
			}
			if d <= 14*14 {
				tight++
			}
		})
		// A broad patch of a natural sky can meet the loose tolerance.
		// Require a flat core for colors other than a deliberate chroma key.
		if hits*4 < total || (chroma(c) == 0 && tight*10 < total) {
			continue
		}
		if chroma(c) < 0 {
			return []rgb{c} // The requested magenta key.
		}
		if len(best) == 0 || chroma(c) > 0 {
			best = []rgb{c}
		}
	}
	return best
}

// Look for repeated changes between two neutral shades on the same edge.
// A single white or gray object touching one edge should stay in the layer.
func checkerBorder(img *image.NRGBA, a, b rgb) bool {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	changes, hits := 0, 0
	for _, edge := range [][3]int{{0, 1, w}, {(h - 1) * w, 1, w}, {0, w, h}, {w - 1, w, h}} {
		last := 0
		for j := 0; j < edge[2]; j++ {
			c := rgbAt(img.Pix, edge[0]+j*edge[1])
			da, db := colorDistanceSquared(c, a), colorDistanceSquared(c, b)
			if min(da, db) > 24*24 {
				last = 0
				continue
			}
			hits++
			tone := 1
			if db < da {
				tone = 2
			}
			if last != 0 && tone != last {
				changes++
			}
			last = tone
		}
	}
	return changes >= 4 && hits*4 >= 2*(w+h)
}

// Negative is magenta, positive is green. Only use saturated backdrop colors.
func chroma(c rgb) int {
	if d := min(c.r, c.b) - c.g; d >= 120 {
		return -d
	}
	if d := c.g - max(c.r, c.b); d >= 120 {
		return d
	}
	return 0
}

func touchesClear(mask *image.Gray, i int) bool {
	w := mask.Stride
	p := mask.Pix
	return (i%w > 0 && p[i-1] == 0) || (i%w+1 < w && p[i+1] == 0) ||
		(i >= w && p[i-w] == 0) || (i+w < len(p) && p[i+w] == 0)
}

// Estimate the composited key contribution on the contour, then invert
// C = alpha*foreground + (1-alpha)*key in straight (NRGBA) color.
func despill(p []byte, alpha byte, key rgb) byte {
	c := rgbAt(p, 0)
	strength := chroma(key)
	spill := c.g - max(c.r, c.b)
	if strength < 0 {
		strength, spill = -strength, min(c.r, c.b)-c.g
	}
	if spill <= 0 {
		return alpha
	}
	a := min(int(alpha), max(0, 255-spill*255/strength))
	if a == 0 {
		return 0
	}
	for i, channel := range [3]int{key.r, key.g, key.b} {
		p[i] = byte(min(255, max(0, (int(p[i])*255-(255-a)*channel+a/2)/a)))
	}
	return byte(a)
}
