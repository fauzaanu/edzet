package cdp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func encodeTestPNG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 32, G: 128, B: 210, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func encodeTestJPEG(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 210, G: 110, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestPageSessionCaptureScreenshotModesAndOverlayRestore(t *testing.T) {
	ctx := context.Background()
	srv := newMockCDPServer()
	pngB64 := encodeTestPNG(t, 320, 180)
	jpegB64 := encodeTestJPEG(t, 640, 480)

	var (
		overlayHideCount    int
		overlayRestoreCount int
		lastCaptureParams   map[string]any
	)

	srv.Handle("Runtime.evaluate", func(_ context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Expression string `json:"expression"`
		}
		_ = json.Unmarshal(call.Params, &p)
		switch {
		case strings.Contains(p.Expression, "prevDisplay"):
			overlayHideCount++
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{"hidden": true, "prevDisplay": "block"},
				},
			}, nil
		case strings.Contains(p.Expression, `host.style.display = "block"`):
			overlayRestoreCount++
			return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
		case strings.Contains(p.Expression, "#hero-card"):
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"found":          true,
						"visible":        true,
						"x":              100.0,
						"y":              50.0,
						"width":          300.0,
						"height":         160.0,
						"scrollX":        0.0,
						"scrollY":        200.0,
						"viewportWidth":  1280.0,
						"viewportHeight": 800.0,
						"label":          "Hero Card",
					},
				},
			}, nil
		case strings.Contains(p.Expression, "#missing"):
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{"found": false},
				},
			}, nil
		case strings.Contains(p.Expression, "#hidden"):
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"found":   true,
						"visible": false,
						"width":   0.0,
						"height":  0.0,
					},
				},
			}, nil
		case strings.Contains(p.Expression, "#offcanvas"):
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"found":   true,
						"visible": true,
						"x":       -9999.0,
						"y":       10.0,
						"width":   100.0,
						"height":  40.0,
						"scrollX": 0.0,
						"scrollY": 0.0,
					},
				},
			}, nil
		default:
			return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
		}
	})

	srv.Handle("Page.getLayoutMetrics", func(_ context.Context, _ recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"cssContentSize": map[string]any{"width": 1280.0, "height": 3400.0},
		}, nil
	})

	srv.Handle("Page.captureScreenshot", func(_ context.Context, call recordedCall) (any, *ProtocolError) {
		var p map[string]any
		_ = json.Unmarshal(call.Params, &p)
		lastCaptureParams = p
		if p["format"] == "jpeg" {
			return map[string]any{"data": jpegB64}, nil
		}
		return map[string]any{"data": pngB64}, nil
	})

	srv.Handle("DOM.resolveNode", func(_ context.Context, _ recordedCall) (any, *ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-ref-1"}}, nil
	})
	srv.Handle("Runtime.callFunctionOn", func(_ context.Context, _ recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"value": map[string]any{
					"found":   true,
					"visible": true,
					"x":       20.0,
					"y":       40.0,
					"width":   220.0,
					"height":  90.0,
					"scrollX": 0.0,
					"scrollY": 0.0,
					"label":   "Primary CTA",
				},
			},
		}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	if err := sess.Init(ctx); err != nil {
		t.Fatal(err)
	}

	// 1. Selector capture with padding hides overlay and restores in defer.
	res, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{
		Selector: "#hero-card",
		Padding:  10,
	})
	if err != nil {
		t.Fatalf("selector CaptureScreenshot: %v", err)
	}
	if res.TargetKind != "element" || res.Format != "png" || res.MIMEType != "image/png" || res.Width != 320 || res.Height != 180 {
		t.Fatalf("unexpected selector result: %+v", res)
	}
	if res.ElementLabel != "Hero Card" {
		t.Fatalf("ElementLabel = %q, want Hero Card", res.ElementLabel)
	}
	if res.Clip == nil || res.Clip.X != 90 || res.Clip.Y != 240 || res.Clip.Width != 320 || res.Clip.Height != 180 {
		t.Fatalf("unexpected computed page clip: %+v", res.Clip)
	}
	if lastCaptureParams["captureBeyondViewport"] != true {
		t.Fatalf("expected captureBeyondViewport=true for element capture, got %+v", lastCaptureParams)
	}
	if overlayHideCount != 1 || overlayRestoreCount != 1 {
		t.Fatalf("overlay hide/restore counts = %d/%d, want 1/1", overlayHideCount, overlayRestoreCount)
	}

	// 2. Ref capture + stale ref rejection after InvalidateRefs.
	ref := sess.RefStore().Register("", "", 42, "button", "Buy now")
	refRes, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{
		Ref:                ref,
		Format:             "jpeg",
		Quality:            90,
		IncludeAnnotations: true,
	})
	if err != nil {
		t.Fatalf("ref CaptureScreenshot: %v", err)
	}
	if refRes.Format != "jpeg" || refRes.MIMEType != "image/jpeg" || refRes.Width != 640 || refRes.Height != 480 {
		t.Fatalf("unexpected ref jpeg result: %+v", refRes)
	}
	if overlayHideCount != 1 {
		t.Fatalf("IncludeAnnotations=true should not hide overlay, got hideCount=%d", overlayHideCount)
	}
	sess.InvalidateRefs()
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Ref: ref}); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef after InvalidateRefs, got %v", err)
	}

	// 3. Full-page capture uses Page.getLayoutMetrics and captureBeyondViewport=true.
	fpRes, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{FullPage: true})
	if err != nil {
		t.Fatalf("fullPage CaptureScreenshot: %v", err)
	}
	if fpRes.TargetKind != "full_page" || fpRes.Clip == nil || fpRes.Clip.Width != 1280 || fpRes.Clip.Height != 3400 {
		t.Fatalf("unexpected fullPage result: %+v", fpRes)
	}

	// 4. Region clip capture.
	regRes, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{
		Clip: &ScreenshotClip{X: 10, Y: 20, Width: 200, Height: 120},
	})
	if err != nil {
		t.Fatalf("region CaptureScreenshot: %v", err)
	}
	if regRes.TargetKind != "region" || regRes.Clip.Width != 200 || regRes.Clip.Height != 120 {
		t.Fatalf("unexpected region result: %+v", regRes)
	}

	// 5. Validation & element error cases.
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{FullPage: true, Selector: "#hero-card"}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for fullPage+selector, got %v", err)
	}
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Selector: "#hero-card", Ref: ref}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for selector+ref, got %v", err)
	}
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Selector: "#missing"}); !errors.Is(err, ErrElementNotFound) {
		t.Fatalf("expected ErrElementNotFound for missing selector, got %v", err)
	}
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Selector: "#hidden"}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for hidden element, got %v", err)
	}
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Selector: "#offcanvas"}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for off-canvas element, got %v", err)
	}
	if _, err := sess.CaptureScreenshot(ctx, ScreenshotOptions{Clip: &ScreenshotClip{X: 0, Y: 0, Width: 0, Height: 100}}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for zero-width clip, got %v", err)
	}
}
