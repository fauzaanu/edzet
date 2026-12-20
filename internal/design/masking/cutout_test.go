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
