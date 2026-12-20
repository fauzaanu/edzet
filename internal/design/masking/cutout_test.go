package masking

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestCutoutAlphaAndBorderConnectivity(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			pixel := color.NRGBA{255, 0, 255, 255}
			if x >= 2 && x <= 9 && y >= 2 && y <= 9 && !(x == 5 && y == 5) {
				pixel = color.NRGBA{10, 200, 90, 255}
			}
			img.SetNRGBA(x, y, pixel)
		}
	}
	data, _ := encodePNG(t.Context(), img)
	bg, err := CutoutPNG(t.Context(), data, true)
	if err != nil || !bytes.Equal(bg, data) {
		t.Fatal("changed background", err)
	}
	result, err := CutoutPNG(t.Context(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	cut, err := png.Decode(bytes.NewReader(result))
	if err != nil {
		t.Fatal(err)
	}
	for point, want := range map[image.Point]uint32{{0, 0}: 0, {3, 3}: 65535, {5, 5}: 65535} {
		if _, _, _, a := cut.At(point.X, point.Y).RGBA(); a != want {
			t.Fatalf("alpha at %v = %v", point, a)
		}
	}
	img.SetNRGBA(1, 1, color.NRGBA{1, 2, 3, 42})
	transparent, _ := encodePNG(t.Context(), img)
	if preserved, err := CutoutPNG(t.Context(), transparent, false); err != nil || !bytes.Equal(preserved, transparent) {
		t.Fatal("lost real alpha", err)
	}
}

func cutoutFixture(t *testing.T, size int, pixel func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.SetNRGBA(x, y, pixel(x, y))
		}
	}
	data, err := encodePNG(t.Context(), img)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCutoutNoisyChromaWithBottomAndSidesCovered(t *testing.T) {
	// 41 pixels along the top and 15 on each side = 71/200 border pixels.
	data := cutoutFixture(t, 51, func(x, y int) color.NRGBA {
		if y < 16 && (y > 0 || x >= 5 && x <= 45) {
			return color.NRGBA{byte(255 - x/3), byte((x + y) % 17), byte(255 - y), 255}
		}
		return color.NRGBA{38, 74, 96, 255}
	})
	result, err := CutoutPNG(t.Context(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	img := readPNG(t, result)
	for point, want := range map[image.Point]uint32{{25, 0}: 0, {50, 14}: 0, {0, 18}: 65535, {25, 50}: 65535} {
		if _, _, _, a := img.At(point.X, point.Y).RGBA(); a != want {
			t.Fatalf("alpha at %v = %v", point, a)
		}
	}
}

func TestCutoutSuppressesChromaFringe(t *testing.T) {
	for _, key := range []color.NRGBA{{255, 0, 255, 255}, {0, 255, 0, 255}} {
		data := cutoutFixture(t, 24, func(x, y int) color.NRGBA {
			if image.Pt(x, y).In(image.Rect(6, 6, 18, 18)) {
				return color.NRGBA{100, 100, 100, 255}
			}
			if image.Pt(x, y).In(image.Rect(5, 5, 19, 19)) {
				return color.NRGBA{key.R/2 + 50, key.G/2 + 50, key.B/2 + 50, 255}
			}
			return key
		})
		result, err := CutoutPNG(t.Context(), data, false)
		if err != nil {
			t.Fatal(err)
		}
		img := readPNG(t, result)
		c := color.NRGBAModel.Convert(img.At(5, 10)).(color.NRGBA)
		if c.A < 120 || c.A > 135 || c.R < 96 || c.R > 104 || max(c.R, c.G, c.B)-min(c.R, c.G, c.B) > 3 {
			t.Fatalf("residual spill from %v: %v", key, c)
		}
	}
}

func TestCutoutCheckerboard(t *testing.T) {
	data := cutoutFixture(t, 64, func(x, y int) color.NRGBA {
		if image.Pt(x, y).In(image.Rect(18, 18, 46, 46)) {
			return color.NRGBA{18, 54, 76, 255}
		}
		v := byte(255)
		if (x/8+y/8)%2 == 0 {
			v = 183
		}
		return color.NRGBA{v, v, v, 255}
	})
	result, err := CutoutPNG(t.Context(), data, false)
	if err != nil {
		t.Fatal(err)
	}
	img := readPNG(t, result)
	for y := range 64 {
		for x := range 64 {
			_, _, _, a := img.At(x, y).RGBA()
			if (a != 0) != image.Pt(x, y).In(image.Rect(18, 18, 46, 46)) {
				t.Fatalf("wrong alpha at %d,%d: %d", x, y, a)
			}
		}
	}
}

func TestCutoutSubjectFallback(t *testing.T) {
	// Five broad color bands, none with a quarter of the border.
	colors := []color.NRGBA{{35, 65, 96, 255}, {72, 108, 151, 255}, {132, 89, 62, 255}, {212, 164, 111, 255}, {131, 153, 174, 255}}
	data := cutoutFixture(t, 50, func(x, y int) color.NRGBA {
		if image.Pt(x, y).In(image.Rect(12, 12, 38, 38)) {
			return color.NRGBA{244, 55, 8, 255}
		}
		return colors[(x+y)%len(colors)]
	})
	mask := image.NewGray(image.Rect(0, 0, 25, 25))
	for y := 6; y < 19; y++ {
		for x := 6; x < 19; x++ {
			mask.SetGray(x, y, color.Gray{255})
		}
	}
	encoded, err := encodePNG(t.Context(), mask)
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []*fakeSegmenter{
		{result: SegmentResult{Width: 25, Height: 25, Coverage: .27, Mask: encoded}},
		{err: ErrUnsupported},
		{result: SegmentResult{Width: 25, Height: 25, Coverage: 1, Mask: grayMask(t, 25, 25)}},
	} {
		got, err := NewService(engine).cutoutPNG(t.Context(), data, false)
		if err != nil || len(engine.calls) != 1 || engine.calls[0].Target != TargetSubject {
			t.Fatal("missing subject fallback", len(engine.calls), err)
		}
		img := readPNG(t, got)
		_, _, _, a := img.At(25, 25).RGBA()
		_, _, _, edge := img.At(0, 0).RGBA()
		_, _, _, backdrop := img.At(7, 9).RGBA()
		if img.Bounds().Dx() != 50 || a != 65535 || edge != 0 || backdrop != 0 {
			t.Fatal("incorrectly scaled subject mask", img.Bounds(), a, edge)
		}
	}
}

func TestCutoutRejectsEmptyOrSolidLayers(t *testing.T) {
	for _, alpha := range []byte{0, 255} {
		data := cutoutFixture(t, 32, func(x, y int) color.NRGBA { return color.NRGBA{100, 100, 100, alpha} })
		if _, err := NewService(&fakeSegmenter{err: ErrUnsupported}).cutoutPNG(t.Context(), data, false); err == nil {
			t.Fatalf("accepted uniform layer with alpha %d", alpha)
		}
	}
}
