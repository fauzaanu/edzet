// Package masking provides local subject isolation and mask refinement.
package masking

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"

	_ "golang.org/x/image/webp"
)

// Point is a position in mask pixel coordinates, measured from its upper left.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type BrushStroke struct {
	Mode     string  `json:"mode"`
	Radius   float64 `json:"radius"`
	Hardness float64 `json:"hardness"`
	Points   []Point `json:"points"`
}

const maxPixels = 24_000_000

func decodeImage(data []byte) (image.Image, string, error) {
	return decodeImageLimit(data, maxPixels)
}

func decodeImageLimit(data []byte, pixelLimit int) (image.Image, string, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("read image dimensions: %w", err)
	}
	if format != "png" && format != "jpeg" && format != "gif" && format != "webp" {
		return nil, "", errors.New("expected a raster image")
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > pixelLimit/config.Height {
		return nil, "", errors.New("image exceeds masking limits")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	return decoded, format, err
}

func encodePNG(ctx context.Context, img image.Image) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var output bytes.Buffer
	if err := png.Encode(&output, img); err != nil {
		return nil, err
	}
	return output.Bytes(), ctx.Err()
}

type rgb struct{ r, g, b int }

func colorDistanceSquared(a, b rgb) int {
	dr, dg, db := a.r-b.r, a.g-b.g, a.b-b.b
	return dr*dr + dg*dg + db*db
}

func rgbAt(pixels []byte, index int) rgb {
	p := index * 4
	return rgb{int(pixels[p]), int(pixels[p+1]), int(pixels[p+2])}
}

func forEachBorderPixel(width, height int, visit func(int)) {
	for x := 0; x < width; x++ {
		visit(x)
		if height > 1 {
			visit((height-1)*width + x)
		}
	}
	for y := 1; y < height-1; y++ {
		visit(y * width)
		if width > 1 {
			visit(y*width + width - 1)
		}
	}
}

func borderPalette(pixels []byte, width, height int) []rgb {
	type bin struct {
		sum   rgb
		count int
	}
	var bins [512]bin
	forEachBorderPixel(width, height, func(index int) {
		if pixels[index*4+3] < 128 {
			return
		}
		c := rgbAt(pixels, index)
		group := &bins[(c.r/32)*64+(c.g/32)*8+c.b/32]
		group.sum.r += c.r
		group.sum.g += c.g
		group.sum.b += c.b
		group.count++
	})
	var palette []rgb
	for len(palette) < 8 {
		strongest := 0
		for i := range bins {
			if bins[i].count > bins[strongest].count {
				strongest = i
			}
		}
		group := bins[strongest]
		if group.count == 0 {
			break
		}
		palette = append(palette, rgb{
			group.sum.r / group.count, group.sum.g / group.count, group.sum.b / group.count,
		})
		bins[strongest].count = 0
	}
	return palette
}

// IsolateSubject estimates the background palette from the full source border.
func IsolateSubject(ctx context.Context, data []byte, tolerance float64, featherPx int) (SegmentResult, error) {
	if err := ctx.Err(); err != nil {
		return SegmentResult{}, err
	}
	if !unit(tolerance) || featherPx < 0 || featherPx > 100 {
		return SegmentResult{}, invalid("expected tolerance from 0 to 1 and feather from 0 to 100")
	}
	source, _, err := decodeImage(data)
	if err != nil {
		return SegmentResult{}, err
	}
	width, height := source.Bounds().Dx(), source.Bounds().Dy()
	bounds := image.Rect(0, 0, width, height)
	cutout := image.NewNRGBA(bounds)
	for y := 0; y < height; y++ {
		if err := ctx.Err(); err != nil {
			return SegmentResult{}, err
		}
		for x := 0; x < width; x++ {
			original := source.At(x+source.Bounds().Min.X, y+source.Bounds().Min.Y)
			cutout.Set(x, y, original)
		}
	}

	palette := borderPalette(cutout.Pix, width, height)
	mask, err := subjectMatte(ctx, cutout, palette, tolerance, featherPx, false)
	if err != nil {
		return SegmentResult{}, err
	}
	var sum int64
	for _, v := range mask.Pix {
		sum += int64(v)
	}
	result := SegmentResult{Width: width, Height: height, Coverage: float64(sum) / (255 * float64(len(mask.Pix)))}
	if result.Coverage < minCoverage {
		return SegmentResult{}, invalid(emptyMessage(TargetSubject))
	}
	if result.Coverage > maxCoverage {
		result.Warning = fullCoverageWarning(TargetSubject)
	}
	result.Mask, err = encodePNG(ctx, mask)
	return result, err
}

func subjectMatte(ctx context.Context, source *image.NRGBA, palette []rgb, tolerance float64, feather int, crossPaletteEdges bool) (*image.Gray, error) {
	width, height := source.Rect.Dx(), source.Rect.Dy()
	mask := image.NewGray(source.Rect)
	const maxDistanceSquared = 3 * 255 * 255
	threshold := 12 + tolerance*(math.Sqrt(maxDistanceSquared)-12)
	edgeThresholdSquared := int(math.Pow(12+threshold*0.65, 2))
	thresholdSquared := int(threshold * threshold)
	distances := make([]int32, width*height)
	for index := range distances {
		if index%width == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		distance := maxDistanceSquared
		c := rgbAt(source.Pix, index)
		for _, background := range palette {
			distance = min(distance, colorDistanceSquared(c, background))
		}
		distances[index] = int32(distance)
		mask.Pix[index] = 255
	}

	// Visit only border-connected pixels with background-like colors. A sharp
	// local color change prevents the flood from crossing subject contours.
	queue := make([]int32, 0, width+height)
	visit := func(index, previous int) {
		if distances[index] < 0 {
			return
		}
		distance := int(distances[index])
		transparent := source.Pix[index*4+3] == 0
		if !transparent {
			if len(palette) == 0 || distance > thresholdSquared {
				return
			}
			// A step between background tones (e.g. two checkerboard tiles)
			// can exceed the edge threshold. Cross only close palette matches.
			if (!crossPaletteEdges || distance > 32*32) && previous >= 0 && source.Pix[previous*4+3] != 0 &&
				colorDistanceSquared(rgbAt(source.Pix, previous), rgbAt(source.Pix, index)) > edgeThresholdSquared {
				return
			}
			// A connected pixel near the tolerance boundary may contain
			// foreground color, so preserve a fractional contribution.
			saliency := (math.Sqrt(float64(distance))/threshold - 0.7) / 0.3
			mask.Pix[index] = byte(math.Round(255 * min(1, max(0, saliency))))
		} else {
			mask.Pix[index] = 0
		}
		distances[index] = -1
		queue = append(queue, int32(index))
	}
	forEachBorderPixel(width, height, func(index int) { visit(index, -1) })
	for head := 0; head < len(queue); head++ {
		if head%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		index := int(queue[head])
		if index%width > 0 {
			visit(index-1, index)
		}
		if index%width+1 < width {
			visit(index+1, index)
		}
		if index >= width {
			visit(index-width, index)
		}
		if index+width < width*height {
			visit(index+width, index)
		}
	}
	if feather > 0 {
		// Two sliding-window passes keep feathering linear in the pixel count.
		horizontal := make([]byte, len(mask.Pix))
		if err := blurLines(ctx, horizontal, mask.Pix, height, width, width, 1, feather); err != nil {
			return nil, err
		}
		if err := blurLines(ctx, mask.Pix, horizontal, width, height, 1, width, feather); err != nil {
			return nil, err
		}
	}
	for i, value := range mask.Pix {
		originalAlpha := int(source.Pix[i*4+3])
		mask.Pix[i] = byte((int(value)*originalAlpha + 127) / 255)
	}
	return mask, ctx.Err()
}

func blurLines(ctx context.Context, dst, src []byte, lines, length, lineStep, pixelStep, radius int) error {
	radius = min(radius, length-1)
	for line := 0; line < lines; line++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := line * lineStep
		left, right, sum := 0, 0, 0
		for pixel := 0; pixel < length; pixel++ {
			for right < length && right <= pixel+radius {
				sum += int(src[base+right*pixelStep])
				right++
			}
			for left < pixel-radius {
				sum -= int(src[base+left*pixelStep])
				left++
			}
			count := right - left
			dst[base+pixel*pixelStep] = byte((sum + count/2) / count)
		}
	}
	return nil
}

func finite(value float64) bool {
	return !math.IsInf(value, 0) && !math.IsNaN(value)
}

func decodeGrayMask(ctx context.Context, data []byte) (*image.Gray, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source, format, err := decodeImage(data)
	if err != nil {
		return nil, err
	}
	if format != "png" {
		return nil, errors.New("expected a PNG mask")
	}
	bounds := source.Bounds()
	mask := image.NewGray(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	for y := 0; y < bounds.Dy(); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for x := 0; x < bounds.Dx(); x++ {
			value := color.GrayModel.Convert(source.At(x+bounds.Min.X, y+bounds.Min.Y)).(color.Gray)
			mask.SetGray(x, y, value)
		}
	}
	return mask, nil
}

// RefineMaskWithBrush applies ordered reveal/erase strokes. Hardness in [0, 1]
// is the solid fraction of the brush radius. Each stroke is applied once per
// pixel, so the result is independent of the density of recorded points.
func RefineMaskWithBrush(ctx context.Context, maskPNG []byte, strokes []BrushStroke) ([]byte, error) {
	mask, err := decodeGrayMask(ctx, maskPNG)
	if err != nil {
		return nil, err
	}
	if len(strokes) == 0 || len(strokes) > 512 {
		return nil, invalid("expected 1 to 512 brush strokes")
	}
	coverage := image.NewGray(mask.Rect)
	for _, stroke := range strokes {
		if stroke.Mode != "keep" && stroke.Mode != "reveal" && stroke.Mode != "erase" {
			return nil, fmt.Errorf("unknown brush mode %q", stroke.Mode)
		}
		if len(stroke.Points) == 0 || len(stroke.Points) > 65536 || !finite(stroke.Radius) || stroke.Radius <= 0 || !finite(stroke.Hardness) || stroke.Hardness < 0 || stroke.Hardness > 1 {
			return nil, errors.New("expected a positive brush radius and hardness from 0 to 1")
		}
		clear(coverage.Pix)
		for index, point := range stroke.Points {
			if !finite(point.X) || !finite(point.Y) {
				return nil, errors.New("invalid brush point")
			}
			start := stroke.Points[max(0, index-1)]
			if err := paintSegment(ctx, coverage, start, point, stroke.Radius, stroke.Hardness); err != nil {
				return nil, err
			}
		}
		target := 0
		if stroke.Mode != "erase" {
			target = 255
		}
		for i, amount := range coverage.Pix {
			value := int(mask.Pix[i])
			weight := int(amount)
			mask.Pix[i] = byte((value*(255-weight) + target*weight + 127) / 255)
		}
	}
	return encodePNG(ctx, mask)
}

func paintSegment(ctx context.Context, coverage *image.Gray, start, end Point, radius, hardness float64) error {
	left := int(max(0, min(float64(coverage.Rect.Dx()), math.Floor(min(start.X, end.X)-radius))))
	right := int(max(0, min(float64(coverage.Rect.Dx()), math.Ceil(max(start.X, end.X)+radius))))
	top := int(max(0, min(float64(coverage.Rect.Dy()), math.Floor(min(start.Y, end.Y)-radius))))
	bottom := int(max(0, min(float64(coverage.Rect.Dy()), math.Ceil(max(start.Y, end.Y)+radius))))
	dx, dy := end.X-start.X, end.Y-start.Y
	length := math.Hypot(dx, dy)
	if !finite(length) {
		return errors.New("brush segment is too long")
	}
	var ux, uy float64
	if length > 0 {
		ux, uy = dx/length, dy/length
	}
	innerRadius := radius * hardness
	for y := top; y < bottom; y++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := left; x < right; x++ {
			px, py := float64(x)+0.5-start.X, float64(y)+0.5-start.Y
			along := max(0, min(length, px*ux+py*uy))
			distance := math.Hypot(px-along*ux, py-along*uy)
			if distance > radius {
				continue
			}
			amount := byte(255)
			if distance > innerRadius {
				amount = byte(math.Round(255 * (radius - distance) / (radius - innerRadius)))
			}
			index := coverage.PixOffset(x, y)
			coverage.Pix[index] = max(coverage.Pix[index], amount)
		}
	}
	return nil
}

// RefineMaskEdge operates on the stored grayscale matte, leaving the original
// available to undo. Radii are in source pixels and contrast pivots at midgray.
func RefineMaskEdge(ctx context.Context, data []byte, expand, feather int, contrast float64) ([]byte, error) {
	if expand < -20 || expand > 20 || feather < 0 || feather > 50 || !finite(contrast) || contrast < .5 || contrast > 4 {
		return nil, invalid("expected expand -20 to 20, feather 0 to 50 and contrast 0.5 to 4")
	}
	mask, err := decodeGrayMask(ctx, data)
	if err != nil {
		return nil, err
	}
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	tmp := make([]byte, len(mask.Pix))
	if expand != 0 {
		radius := max(expand, -expand)
		if err = extrema(ctx, tmp, mask.Pix, h, w, w, 1, radius, expand > 0); err != nil {
			return nil, err
		}
		if err = extrema(ctx, mask.Pix, tmp, w, h, 1, w, radius, expand > 0); err != nil {
			return nil, err
		}
	}
	if feather > 0 {
		if err = blurLines(ctx, tmp, mask.Pix, h, w, w, 1, feather); err != nil {
			return nil, err
		}
		if err = blurLines(ctx, mask.Pix, tmp, w, h, 1, w, feather); err != nil {
			return nil, err
		}
	}
	if contrast != 1 {
		for i, value := range mask.Pix {
			mask.Pix[i] = byte(math.Round(max(0, min(255, (float64(value)-127.5)*contrast+127.5))))
		}
	}
	return encodePNG(ctx, mask)
}

// A monotone queue finds each window's maximum (dilate) or minimum (erode)
// in linear time. Two perpendicular passes form a square structuring element.
func extrema(ctx context.Context, dst, src []byte, lines, length, lineStep, pixelStep, radius int, dilate bool) error {
	queue := make([]int, length)
	for line := 0; line < lines; line++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := line * lineStep
		front, end, right := 0, 0, 0
		for x := 0; x < length; x++ {
			for front < end && queue[front] < x-radius {
				front++
			}
			for right < length && right <= x+radius {
				v := src[base+right*pixelStep]
				for front < end {
					last := src[base+queue[end-1]*pixelStep]
					if (dilate && last > v) || (!dilate && last < v) {
						break
					}
					end--
				}
				queue[end] = right
				end++
				right++
			}
			dst[base+x*pixelStep] = src[base+queue[front]*pixelStep]
		}
	}
	return nil
}
