package masking

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func readPNG(t *testing.T, encoded []byte) image.Image {
	t.Helper()
	img, format, err := decodeImage(encoded)
	if err != nil || format != "png" {
		t.Fatalf("decode PNG: format %q, error %v", format, err)
	}
	return img
}

func grayAt(img image.Image, x, y int) uint8 {
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}

func TestIsolateSubject(t *testing.T) {
	ctx := context.Background()
	source := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	subject := color.NRGBA{R: 230, G: 30, B: 35, A: 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			pixel := color.NRGBA{R: 10, G: 120, B: 200, A: 255}
			if image.Pt(x, y).In(image.Rect(16, 16, 48, 48)) {
				pixel = subject
			}
			source.SetNRGBA(x, y, pixel)
		}
	}
	pngData, err := encodePNG(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, source, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct {
		name string
		data []byte
	}{
		{"PNG", pngData},
		{"JPEG", jpegData.Bytes()},
	} {
		t.Run(input.name, func(t *testing.T) {
			result, err := IsolateSubject(ctx, input.data, 0.12, 2)
			if err != nil {
				t.Fatal(err)
			}
			mask := readPNG(t, result.Mask)
			if mask.Bounds() != source.Bounds() {
				t.Fatalf("mask and cutout dimensions differ from source")
			}
			for _, p := range []image.Point{{0, 0}, {63, 0}, {0, 63}, {63, 63}} {
				if grayAt(mask, p.X, p.Y) != 0 {
					t.Errorf("background corner %v should be transparent", p)
				}
			}
			if grayAt(mask, 32, 32) != 255 {
				t.Error("subject center should be opaque")
			}
			edge := grayAt(mask, 16, 32)
			if edge == 0 || edge == 255 {
				t.Errorf("transition should be feathered consistently, got %d", edge)
			}
			if result.Coverage < 0.2 || result.Coverage > 0.3 {
				t.Error(result.Coverage)
			}
		})
	}
}

func TestRefineMaskWithBrush(t *testing.T) {
	ctx := context.Background()
	maskBase64, err := encodePNG(ctx, image.NewGray(image.Rect(0, 0, 20, 20)))
	if err != nil {
		t.Fatal(err)
	}
	refined, err := RefineMaskWithBrush(ctx, maskBase64, []BrushStroke{
		{Mode: "reveal", Radius: 4, Hardness: 1, Points: []Point{{3.5, 10.5}, {16.5, 10.5}}},
		{Mode: "erase", Radius: 3, Hardness: 0, Points: []Point{{10.5, 10.5}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mask := readPNG(t, refined)
	for _, check := range []struct {
		x, y int
		want uint8
	}{
		{3, 10, 255},
		{7, 10, 255}, // Filled between the two input points.
		{10, 10, 0},
		{11, 10, 85}, // Soft erase boundary.
		{16, 10, 255},
		{0, 0, 0},
	} {
		if got := grayAt(mask, check.x, check.y); got != check.want {
			t.Errorf("mask at %d,%d = %d, want %d", check.x, check.y, got, check.want)
		}
	}
}

func TestMaskingHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := IsolateSubject(ctx, nil, 0, 0); !errors.Is(err, context.Canceled) {
		t.Errorf("isolation returned %v, want cancellation", err)
	}
	if _, err := RefineMaskWithBrush(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("refinement returned %v, want cancellation", err)
	}
}

func TestRefineMaskEdge(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 9, 9))
	for y := 3; y < 6; y++ {
		for x := 3; x < 6; x++ {
			img.SetGray(x, y, color.Gray{255})
		}
	}
	data, _ := encodePNG(t.Context(), img)
	for _, tc := range []struct {
		expand, feather int
		contrast        float64
		x               int
		want            byte
	}{
		{1, 0, 1, 2, 255}, {-1, 0, 1, 3, 0}, {-1, 0, 1, 4, 255}, {0, 1, 1, 2, 85}, {0, 1, 2, 2, 43},
	} {
		out, err := RefineMaskEdge(t.Context(), data, tc.expand, tc.feather, tc.contrast)
		if err != nil {
			t.Fatal(err)
		}
		if got := grayAt(readPNG(t, out), tc.x, 4); got != tc.want {
			t.Errorf("%+v got %d", tc, got)
		}
	}
	if _, err := RefineMaskEdge(t.Context(), data, 21, 0, 1); err == nil {
		t.Fatal("accepted oversized radius")
	}
}
