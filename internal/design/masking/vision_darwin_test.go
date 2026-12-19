//go:build darwin && cgo

package masking

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand"
	"sync"
	"testing"
)

type ball struct {
	cx, cy, r float64
	rgb       [3]float64
}

// The two balls are the only salient objects in the scene: ballOne sits in the
// upper left and ballTwo in the lower right.
var (
	ballOne = ball{170, 150, 95, [3]float64{255, 90, 40}}
	ballTwo = ball{450, 330, 85, [3]float64{250, 220, 40}}
)

// scene draws shaded balls on a noisy gradient with a fixed seed.
func scene(width, height int, balls ...ball) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	rng := rand.New(rand.NewSource(7))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			n := rng.Intn(10)
			img.Set(x, y, color.RGBA{uint8(70 + y/12 + n), uint8(85 + y/14 + n), uint8(95 + n), 255})
		}
	}
	for _, b := range balls {
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				dx, dy := float64(x)-b.cx, float64(y)-b.cy
				if math.Hypot(dx, dy) > b.r {
					continue
				}
				shade := math.Max(.15, 1-math.Hypot((dx+b.r*.35)/b.r, (dy+b.r*.35)/b.r)*.8)
				img.Set(x, y, color.RGBA{uint8(b.rgb[0] * shade), uint8(b.rgb[1] * shade), uint8(b.rgb[2] * shade), 255})
			}
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// withOrientation adds an EXIF orientation tag directly after the JPEG SOI.
func withOrientation(t *testing.T, data []byte, orientation byte) []byte {
	t.Helper()
	payload := []byte("Exif\x00\x00" + "MM\x00\x2a\x00\x00\x00\x08" +
		"\x00\x01" + "\x01\x12\x00\x03\x00\x00\x00\x01" + "\x00" + string([]byte{orientation}) + "\x00\x00" + "\x00\x00\x00\x00")
	segment := append([]byte{0xff, 0xe1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}, payload...)
	return append(append(append([]byte{}, data[:2]...), segment...), data[2:]...)
}

func twoBalls(t *testing.T) []byte { return encodeJPEG(t, scene(640, 480, ballOne, ballTwo)) }

func decodeMask(t *testing.T, data []byte, width, height int) *image.Gray {
	t.Helper()
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.ColorModel != color.GrayModel || config.Width != width || config.Height != height {
		t.Fatalf("mask is not a %dx%d 8-bit grayscale PNG: %+v, %v", width, height, config, err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	gray, ok := img.(*image.Gray)
	if !ok {
		t.Fatalf("decoded %T, want *image.Gray", img)
	}
	return gray
}

func wantKept(t *testing.T, mask *image.Gray, name string, x, y int) {
	t.Helper()
	if value := mask.GrayAt(x, y).Y; value < 235 {
		t.Errorf("%s at (%d,%d) is %d, want it kept", name, x, y, value)
	}
}

func wantHidden(t *testing.T, mask *image.Gray, name string, x, y int) {
	t.Helper()
	if value := mask.GrayAt(x, y).Y; value > 20 {
		t.Errorf("%s at (%d,%d) is %d, want it hidden", name, x, y, value)
	}
}

// instanceAt finds the detected instance whose box holds the pixel.
func instanceAt(t *testing.T, instances []Instance, width, height, x, y int) Instance {
	t.Helper()
	for _, item := range instances {
		if float64(x)/float64(width) >= item.X && float64(x)/float64(width) <= item.X+item.W &&
			float64(y)/float64(height) >= item.Y && float64(y)/float64(height) <= item.Y+item.H {
			return item
		}
	}
	t.Fatalf("no instance covers (%d,%d) in %+v", x, y, instances)
	return Instance{}
}

func near(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }

func TestVisionSubjectMask(t *testing.T) {
	service := NewService(nil)
	got, err := service.Segment(t.Context(), SegmentRequest{Image: twoBalls(t), Target: TargetSubject})
	if err != nil {
		t.Fatal(err)
	}
	// Two discs cover (pi*95^2 + pi*85^2) / (640*480) = 16.6% of the image.
	if got.Width != 640 || got.Height != 480 || !near(got.Coverage, .166, .03) || got.Warning != "" {
		t.Fatalf("unexpected result: %dx%d coverage %.3f warning %q", got.Width, got.Height, got.Coverage, got.Warning)
	}
	mask := decodeMask(t, got.Mask, 640, 480)
	wantKept(t, mask, "first ball", 170, 150)
	wantKept(t, mask, "second ball", 450, 330)
	wantHidden(t, mask, "top right corner", 620, 20)
	wantHidden(t, mask, "bottom left corner", 20, 460)
	wantHidden(t, mask, "background between the balls", 320, 240)
	if len(got.Instances) != 2 {
		t.Fatalf("expected both balls to be reported as instances: %+v", got.Instances)
	}
	first := instanceAt(t, got.Instances, 640, 480, 170, 150)
	if !near(first.X, 75./640, .03) || !near(first.Y, 55./480, .03) || !near(first.W, 190./640, .03) || !near(first.H, 190./480, .03) {
		t.Errorf("first ball box %+v is not normalized from the top-left corner", first)
	}
}

func TestVisionDetectInstances(t *testing.T) {
	service := NewService(nil)
	instances, err := service.Detect(t.Context(), twoBalls(t))
	if err != nil || len(instances) != 2 {
		t.Fatalf("%+v, %v", instances, err)
	}
	one, two := instanceAt(t, instances, 640, 480, 170, 150), instanceAt(t, instances, 640, 480, 450, 330)
	if one.ID == two.ID || one.ID < 1 || two.ID < 1 {
		t.Fatalf("instance IDs must be distinct and 1-based: %+v", instances)
	}
	if one.X+one.W/2 > .5 || one.Y+one.H/2 > .5 || two.X+two.W/2 < .5 || two.Y+two.H/2 < .5 {
		t.Errorf("boxes are not top-left based: %+v %+v", one, two)
	}

	// A flat image has nothing to detect, and that is not an error.
	flat := image.NewRGBA(image.Rect(0, 0, 128, 96))
	for i := range flat.Pix {
		flat.Pix[i] = 128
	}
	if none, err := service.Detect(t.Context(), encodeJPEG(t, flat)); err != nil || len(none) != 0 || none == nil {
		t.Fatalf("%#v, %v", none, err)
	}
}

func TestVisionObjectSelection(t *testing.T) {
	service := NewService(nil)
	data := twoBalls(t)
	instances, err := service.Detect(t.Context(), data)
	if err != nil || len(instances) != 2 {
		t.Fatalf("%+v, %v", instances, err)
	}
	one, two := instanceAt(t, instances, 640, 480, 170, 150), instanceAt(t, instances, 640, 480, 450, 330)

	for _, tc := range []struct {
		name   string
		req    SegmentRequest
		keep   [2]int
		hide   [2]int
		wantID int
	}{
		{"second ball by instance", SegmentRequest{Instances: []int{two.ID}}, [2]int{450, 330}, [2]int{170, 150}, two.ID},
		{"first ball by instance", SegmentRequest{Instances: []int{one.ID}}, [2]int{170, 150}, [2]int{450, 330}, one.ID},
		{"first ball by point", SegmentRequest{Point: &NPoint{X: 170. / 640, Y: 150. / 480}}, [2]int{170, 150}, [2]int{450, 330}, one.ID},
		{"second ball by point near its edge", SegmentRequest{Point: &NPoint{X: (450 + 85 + 4) / 640., Y: 330. / 480}}, [2]int{450, 330}, [2]int{170, 150}, two.ID},
		{"second ball by box", SegmentRequest{Box: &NBox{X: .6, Y: .55, Width: .2, Height: .3}}, [2]int{450, 330}, [2]int{170, 150}, two.ID},
		{"first ball by a box around it", SegmentRequest{Box: &NBox{X: .08, Y: .05, Width: .34, Height: .5}}, [2]int{170, 150}, [2]int{450, 330}, one.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.req.Image, tc.req.Target = data, TargetObject
			got, err := service.Segment(t.Context(), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			// One disc covers between 7% and 9.5% of the image.
			if got.Width != 640 || got.Height != 480 || got.Coverage < .06 || got.Coverage > .11 {
				t.Fatalf("coverage %.3f for %dx%d", got.Coverage, got.Width, got.Height)
			}
			mask := decodeMask(t, got.Mask, 640, 480)
			wantKept(t, mask, "selected ball", tc.keep[0], tc.keep[1])
			wantHidden(t, mask, "other ball", tc.hide[0], tc.hide[1])
			if len(got.Instances) != 2 {
				t.Errorf("all detected instances should still be reported: %+v", got.Instances)
			}
		})
	}

	t.Run("both balls", func(t *testing.T) {
		got, err := service.Segment(t.Context(), SegmentRequest{Image: data, Target: TargetObject, Instances: []int{one.ID, two.ID}})
		if err != nil || !near(got.Coverage, .166, .03) {
			t.Fatalf("%v, coverage %.3f", err, got.Coverage)
		}
		mask := decodeMask(t, got.Mask, 640, 480)
		wantKept(t, mask, "first ball", 170, 150)
		wantKept(t, mask, "second ball", 450, 330)
	})

	t.Run("a box over everything selects every ball", func(t *testing.T) {
		got, err := service.Segment(t.Context(), SegmentRequest{Image: data, Target: TargetObject, Box: &NBox{Width: 1, Height: 1}})
		if err != nil || !near(got.Coverage, .166, .03) {
			t.Fatalf("%v, coverage %.3f", err, got.Coverage)
		}
	})

	for name, req := range map[string]SegmentRequest{
		"unknown instance":   {Instances: []int{two.ID + one.ID + 7}},
		"point on the sky":   {Point: &NPoint{X: .9, Y: .08}},
		"box on empty space": {Box: &NBox{X: .62, Y: .02, Width: .3, Height: .25}},
	} {
		t.Run(name, func(t *testing.T) {
			req.Image, req.Target = data, TargetObject
			_, err := service.Segment(t.Context(), req)
			if message := validationMessage(t, err); message != "no matching object found" {
				t.Fatalf("got %q", message)
			}
		})
	}
}

func TestVisionPersonMask(t *testing.T) {
	data := twoBalls(t)
	// The pipeline renders an opaque 8-bit grayscale PNG at the image size, even
	// when it finds nobody.
	raw, err := vision.Segment(t.Context(), SegmentRequest{Image: data, Target: TargetPerson})
	if err != nil {
		t.Fatal(err)
	}
	mask := decodeMask(t, raw.Mask, 640, 480)
	if raw.Width != 640 || raw.Height != 480 || raw.Coverage > .01 {
		t.Fatalf("no one is in the scene: %dx%d coverage %.3f", raw.Width, raw.Height, raw.Coverage)
	}
	wantHidden(t, mask, "background", 320, 240)

	_, err = NewService(nil).Segment(t.Context(), SegmentRequest{Image: data, Target: TargetPerson})
	if message := validationMessage(t, err); message != "no person found" {
		t.Fatalf("got %q", message)
	}
}

func TestVisionHonorsEXIFOrientation(t *testing.T) {
	// A 640x320 landscape with a ball on the left, stored sideways.
	landscape := ball{160, 160, 110, [3]float64{255, 90, 40}}
	stored := encodeJPEG(t, scene(640, 320, landscape))
	service := NewService(nil)

	upright, err := service.Segment(t.Context(), SegmentRequest{Image: stored, Target: TargetSubject})
	if err != nil || upright.Width != 640 || upright.Height != 320 {
		t.Fatalf("unrotated: %+v, %v", upright, err)
	}
	wantKept(t, decodeMask(t, upright.Mask, 640, 320), "left ball", 160, 160)

	// Orientation 6 displays the image rotated a quarter turn clockwise, which
	// is how browsers draw it, so the mask must be 320x640 with the ball on top.
	rotated, err := service.Segment(t.Context(), SegmentRequest{Image: withOrientation(t, stored, 6), Target: TargetSubject})
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Width != 320 || rotated.Height != 640 {
		t.Fatalf("mask is %dx%d, want the displayed 320x640", rotated.Width, rotated.Height)
	}
	mask := decodeMask(t, rotated.Mask, 320, 640)
	wantKept(t, mask, "ball after rotation", 159, 160)
	wantHidden(t, mask, "bottom half after rotation", 159, 480)
	if len(rotated.Instances) != 1 || rotated.Instances[0].Y+rotated.Instances[0].H/2 > .4 {
		t.Fatalf("instance is not at the top: %+v", rotated.Instances)
	}

	// Orientation 3 is a half turn: the ball moves to the right.
	half, err := service.Segment(t.Context(), SegmentRequest{Image: withOrientation(t, stored, 3), Target: TargetSubject})
	if err != nil || half.Width != 640 || half.Height != 320 {
		t.Fatalf("half turn: %+v, %v", half, err)
	}
	wantKept(t, decodeMask(t, half.Mask, 640, 320), "ball after a half turn", 479, 159)
}

func TestVisionCapsLargeImagesAndKeepsSmallOnes(t *testing.T) {
	flat := func(width, height int) []byte {
		img := image.NewGray(image.Rect(0, 0, width, height))
		for i := range img.Pix {
			img.Pix[i] = 120
		}
		return encodeJPEG(t, img)
	}
	huge, err := vision.Segment(t.Context(), SegmentRequest{Image: flat(5000, 100), Target: TargetObject, Detect: true})
	if err != nil || huge.Width != 4096 || huge.Height < 81 || huge.Height > 82 {
		t.Fatalf("5000x100 decoded to %dx%d, %v", huge.Width, huge.Height, err)
	}
	small, err := vision.Segment(t.Context(), SegmentRequest{Image: flat(64, 48), Target: TargetObject, Detect: true})
	if err != nil || small.Width != 64 || small.Height != 48 {
		t.Fatalf("64x48 decoded to %dx%d, %v", small.Width, small.Height, err)
	}
}

func TestVisionDecodesPNG(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, scene(640, 480, ballOne, ballTwo)); err != nil {
		t.Fatal(err)
	}
	got, err := NewService(nil).Segment(t.Context(), SegmentRequest{Image: data.Bytes(), Target: TargetSubject})
	if err != nil || got.Width != 640 || !near(got.Coverage, .166, .03) {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestVisionRejectsNonRasterImages(t *testing.T) {
	for name, data := range map[string][]byte{
		"svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`),
		"garbage": []byte("this is not an image at all"),
		"text":    bytes.Repeat([]byte{0}, 64),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := vision.Segment(t.Context(), SegmentRequest{Image: data, Target: TargetSubject}); !errors.Is(err, ErrUnsupportedFormat) {
				t.Fatalf("engine: %v", err)
			}
			_, err := NewService(nil).Segment(t.Context(), SegmentRequest{Image: data, Target: TargetSubject})
			if message := validationMessage(t, err); message != "unsupported image format" {
				t.Fatalf("service: %q", message)
			}
		})
	}
}

func TestVisionSerializesConcurrentRequests(t *testing.T) {
	data := twoBalls(t)
	service := NewService(nil)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := service.Segment(t.Context(), SegmentRequest{Image: data, Target: TargetSubject})
			if err == nil && !near(got.Coverage, .166, .03) {
				err = errors.New("unexpected coverage")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}
