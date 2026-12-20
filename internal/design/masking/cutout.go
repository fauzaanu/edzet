package masking

import (
	"context"
	"image"
	"image/draw"
)

// CutoutPNG retains an existing alpha channel byte-for-byte for PNGs. For
// opaque subjects, remove only a dominant, edge-connected backdrop. Interior
// details of the same color are protected by the subject's contour.
func CutoutPNG(ctx context.Context, data []byte, background bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source, format, err := decodeImage(data)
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
	img := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(img, img.Bounds(), source, bounds.Min, draw.Src)
	if !img.Opaque() {
		if format == "png" {
			return data, nil
		}
		return encodePNG(ctx, img)
	}
	w, h := bounds.Dx(), bounds.Dy()
	key := borderPalette(img.Pix, w, h)[0]
	matches, total := 0, 0
	forEachBorderPixel(w, h, func(i int) {
		total++
		if colorDistanceSquared(rgbAt(img.Pix, i), key) <= 36*36 {
			matches++
		}
	})
	if 2*matches < total {
		return nil, invalid("No solid backdrop detected. Regenerate the subject on a flat contrasting color.")
	}
	mask, err := subjectMatte(ctx, img, []rgb{key}, .08, 0)
	if err != nil {
		return nil, err
	}
	visible, clear := false, false
	for i, a := range mask.Pix {
		visible = visible || a > 0
		clear = clear || a == 0
		img.Pix[i*4+3] = a
	}
	if !visible || !clear {
		return nil, invalid("Could not isolate the cutout. Try a contrasting backdrop.")
	}
	return encodePNG(ctx, img)
}
