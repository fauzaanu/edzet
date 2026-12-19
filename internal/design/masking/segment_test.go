package masking

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"edzet/internal/model"
)

type fakeSegmenter struct {
	result SegmentResult
	err    error
	calls  []SegmentRequest
}

func (f *fakeSegmenter) Segment(_ context.Context, req SegmentRequest) (SegmentResult, error) {
	f.calls = append(f.calls, req)
	return f.result, f.err
}

func grayMask(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func rasterBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func validationMessage(t *testing.T, err error) string {
	t.Helper()
	var domain *model.Error
	if !errors.As(err, &domain) || domain.Code != model.ErrValidation {
		t.Fatalf("expected a validation error, got %v", err)
	}
	return domain.Message
}

func TestServiceSegmentTargets(t *testing.T) {
	image := rasterBytes(t)
	for _, tc := range []struct {
		name string
		req  SegmentRequest
	}{
		{"subject", SegmentRequest{Target: TargetSubject}},
		{"person", SegmentRequest{Target: TargetPerson}},
		{"object by instances", SegmentRequest{Target: TargetObject, Instances: []int{1, 3}}},
		{"object by point", SegmentRequest{Target: TargetObject, Point: &NPoint{X: .25, Y: .75}}},
		{"object by box", SegmentRequest{Target: TargetObject, Box: &NBox{X: .1, Y: .2, Width: .5, Height: .4}}},
		{"object by union", SegmentRequest{Target: TargetObject, Instances: []int{2}, Point: &NPoint{X: 1, Y: 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := &fakeSegmenter{result: SegmentResult{
				Mask: grayMask(t, 8, 6), Width: 8, Height: 6, Coverage: .25, Instances: []Instance{{ID: 2, X: .1, Y: .2, W: .3, H: .4}},
			}}
			tc.req.Image = image
			got, err := NewService(engine).Segment(t.Context(), tc.req)
			if err != nil {
				t.Fatal(err)
			}
			if got.Width != 8 || got.Height != 6 || got.Coverage != .25 || got.Warning != "" || len(got.Mask) == 0 || len(got.Instances) != 1 {
				t.Fatalf("unexpected result: %+v", got)
			}
			if len(engine.calls) != 1 || !bytes.Equal(engine.calls[0].Image, image) || engine.calls[0].Target != tc.req.Target ||
				fmt.Sprint(engine.calls[0].Instances, engine.calls[0].Point, engine.calls[0].Box) != fmt.Sprint(tc.req.Instances, tc.req.Point, tc.req.Box) {
				t.Fatalf("engine received %+v", engine.calls)
			}
		})
	}
}

func TestServiceRejectsEmptyMasks(t *testing.T) {
	image := rasterBytes(t)
	for _, tc := range []struct {
		req  SegmentRequest
		want string
	}{
		{SegmentRequest{Target: TargetSubject}, "no subject found"},
		{SegmentRequest{Target: TargetPerson}, "no person found"},
		{SegmentRequest{Target: TargetObject, Instances: []int{4}}, "no matching object found"},
	} {
		for name, result := range map[string]SegmentResult{
			"nothing found":      {Width: 8, Height: 6},
			"almost empty mask":  {Mask: grayMask(t, 8, 6), Width: 8, Height: 6, Coverage: .0009},
			"unmasked":           {Mask: nil, Width: 8, Height: 6, Coverage: .5},
			"instances but none": {Width: 8, Height: 6, Instances: []Instance{{ID: 1, W: .5, H: .5}}},
		} {
			t.Run(string(tc.req.Target)+" "+name, func(t *testing.T) {
				tc.req.Image = image
				_, err := NewService(&fakeSegmenter{result: result}).Segment(t.Context(), tc.req)
				if message := validationMessage(t, err); message != tc.want {
					t.Fatalf("got %q, want %q", message, tc.want)
				}
			})
		}
	}
}

func TestServiceWarnsWhenMaskCoversEverything(t *testing.T) {
	for _, target := range []Target{TargetSubject, TargetPerson, TargetObject} {
		req := SegmentRequest{Image: rasterBytes(t), Target: target, Instances: nil}
		if target == TargetObject {
			req.Instances = []int{1}
		}
		engine := &fakeSegmenter{result: SegmentResult{Mask: grayMask(t, 8, 6), Width: 8, Height: 6, Coverage: .9995}}
		got, err := NewService(engine).Segment(t.Context(), req)
		if err != nil || got.Warning == "" || len(got.Mask) == 0 {
			t.Fatalf("%s: %+v, %v", target, got, err)
		}
	}
	// The boundaries themselves are accepted without a warning.
	engine := &fakeSegmenter{result: SegmentResult{Mask: grayMask(t, 8, 6), Width: 8, Height: 6, Coverage: minCoverage}}
	if got, err := NewService(engine).Segment(t.Context(), SegmentRequest{Image: rasterBytes(t), Target: TargetSubject}); err != nil || got.Warning != "" {
		t.Fatalf("minimum coverage: %+v, %v", got, err)
	}
	engine.result.Coverage = maxCoverage
	if got, err := NewService(engine).Segment(t.Context(), SegmentRequest{Image: rasterBytes(t), Target: TargetSubject}); err != nil || got.Warning != "" {
		t.Fatalf("maximum coverage: %+v, %v", got, err)
	}
}

func TestServiceValidatesRequests(t *testing.T) {
	image := rasterBytes(t)
	engine := &fakeSegmenter{result: SegmentResult{Mask: grayMask(t, 8, 6), Width: 8, Height: 6, Coverage: .5}}
	service := NewService(engine)
	for _, tc := range []struct {
		name string
		req  SegmentRequest
		want string
	}{
		{"no image", SegmentRequest{Target: TargetSubject}, "image data is required"},
		{"unknown target", SegmentRequest{Image: image, Target: "background"}, "target must be"},
		{"object without selector", SegmentRequest{Image: image, Target: TargetObject}, "needs instances, a point, or a box"},
		{"empty selector", SegmentRequest{Image: image, Target: TargetObject, Instances: []int{}}, "needs instances, a point, or a box"},
		{"selector on subject", SegmentRequest{Image: image, Target: TargetSubject, Instances: []int{1}}, "apply only to the object target"},
		{"point on person", SegmentRequest{Image: image, Target: TargetPerson, Point: &NPoint{}}, "apply only to the object target"},
		{"zero instance", SegmentRequest{Image: image, Target: TargetObject, Instances: []int{0}}, "instance IDs"},
		{"huge instance", SegmentRequest{Image: image, Target: TargetObject, Instances: []int{256}}, "instance IDs"},
		{"point out of range", SegmentRequest{Image: image, Target: TargetObject, Point: &NPoint{X: 1.1}}, "point x and y"},
		{"negative point", SegmentRequest{Image: image, Target: TargetObject, Point: &NPoint{Y: -.1}}, "point x and y"},
		{"empty box", SegmentRequest{Image: image, Target: TargetObject, Box: &NBox{X: .1, Y: .1}}, "box must"},
		{"box past the edge", SegmentRequest{Image: image, Target: TargetObject, Box: &NBox{X: .6, Y: 0, Width: .5, Height: .5}}, "box must"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Segment(t.Context(), tc.req)
			if message := validationMessage(t, err); !strings.Contains(message, tc.want) {
				t.Fatalf("got %q, want it to contain %q", message, tc.want)
			}
		})
	}
	if len(engine.calls) != 0 {
		t.Fatalf("the engine ran for %d invalid requests", len(engine.calls))
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.Segment(canceled, SegmentRequest{Image: image, Target: TargetSubject}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context: %v", err)
	}
}

func TestServiceRejectsVectorImages(t *testing.T) {
	engine := &fakeSegmenter{}
	service := NewService(engine)
	for _, svg := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"></svg>`,
		"\n  <?xml version=\"1.0\"?>\n<SVG viewBox=\"0 0 4 4\"></SVG>",
		"\xef\xbb\xbf<svg></svg>",
	} {
		_, err := service.Segment(t.Context(), SegmentRequest{Image: []byte(svg), Target: TargetSubject})
		if !errors.Is(err, ErrUnsupportedFormat) || validationMessage(t, err) != "unsupported image format" {
			t.Fatalf("%q: %v", svg, err)
		}
	}
	if len(engine.calls) != 0 {
		t.Fatal("the engine received a vector image")
	}
}

func TestServicePassesEngineErrorsThrough(t *testing.T) {
	broken := errors.New("vision exploded")
	if _, err := NewService(&fakeSegmenter{err: broken}).Segment(t.Context(), SegmentRequest{Image: rasterBytes(t), Target: TargetSubject}); !errors.Is(err, broken) {
		t.Fatalf("got %v", err)
	}
}

func TestServiceDetect(t *testing.T) {
	engine := &fakeSegmenter{result: SegmentResult{Width: 8, Height: 6, Mask: grayMask(t, 8, 6), Instances: []Instance{{ID: 1, X: .1, Y: .2, W: .3, H: .4}, {ID: 2, W: .1, H: .1}}}}
	service := NewService(engine)
	got, err := service.Detect(t.Context(), rasterBytes(t))
	if err != nil || len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	if call := engine.calls[0]; !call.Detect {
		t.Fatalf("detect request: %+v", call)
	}

	// No objects is a valid answer for detection, not an error.
	empty, err := NewService(&fakeSegmenter{result: SegmentResult{Width: 8, Height: 6}}).Detect(t.Context(), rasterBytes(t))
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("%#v, %v", empty, err)
	}
	if _, err := service.Detect(t.Context(), nil); err == nil {
		t.Fatal("detect accepted no image")
	}
}
