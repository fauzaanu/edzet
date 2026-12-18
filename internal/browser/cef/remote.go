package cef

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"edzet/internal/browser"
)

// Never use discovery here. Two tabs can have identical URLs and titles.
// A supported loader must dispatch directly to its retained native view.
type pageCaller interface {
	callPage(context.Context, string, string, any, any) error
}

var errPageUnavailable = errors.New("browser surface unavailable")

func (b *Backend) pageCaller(id string) (pageCaller, uint64, float64, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	tab := b.tabs[id]
	caller, ok := b.loader.(pageCaller)
	if !ok || !b.loaded || tab == nil || !tab.state.Visible || tab.dialog != nil {
		return nil, 0, 0, errPageUnavailable
	}
	dpr := tab.dpr
	if dpr <= 0 {
		dpr = 1
	}
	return caller, tab.state.Epoch, dpr, nil
}

// pageLayoutMetrics returns CSS viewport dimensions cached per (tabID, epoch).
func (b *Backend) pageLayoutMetrics(ctx context.Context, id string, caller pageCaller, epoch uint64) (float64, float64, error) {
	b.mu.RLock()
	if tab := b.tabs[id]; tab != nil && tab.layoutValid && tab.layoutEpoch == epoch && tab.layoutCSSW >= 1 && tab.layoutCSSH >= 1 {
		w, h := tab.layoutCSSW, tab.layoutCSSH
		b.mu.RUnlock()
		return w, h, nil
	}
	b.mu.RUnlock()

	var metrics struct {
		Viewport struct {
			Width  float64 `json:"clientWidth"`
			Height float64 `json:"clientHeight"`
		} `json:"cssVisualViewport"`
	}
	if err := caller.callPage(ctx, id, "Page.getLayoutMetrics", struct{}{}, &metrics); err != nil {
		return 0, 0, err
	}
	w, h := metrics.Viewport.Width, metrics.Viewport.Height
	if w < 1 || h < 1 {
		return 0, 0, errPageUnavailable
	}
	b.mu.Lock()
	if tab := b.tabs[id]; tab != nil && tab.state.Epoch == epoch {
		tab.layoutEpoch = epoch
		tab.layoutCSSW = w
		tab.layoutCSSH = h
		tab.layoutValid = true
	}
	b.mu.Unlock()
	return w, h, nil
}

func (b *Backend) invalidateLayoutMetrics(id string) {
	b.mu.Lock()
	if tab := b.tabs[id]; tab != nil {
		tab.layoutValid = false
	}
	b.mu.Unlock()
}

func (b *Backend) CapturePage(ctx context.Context, id string) ([]byte, error) {
	caller, _, _, err := b.pageCaller(id)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []byte `json:"data"`
	}
	err = caller.callPage(ctx, id, "Page.captureScreenshot", map[string]any{
		"format": "jpeg", "quality": 82, "fromSurface": true, "captureBeyondViewport": false,
	}, &result)
	return result.Data, err
}

// CapturePageOptions captures the active page using adaptive WebP/JPEG format,
// quality, and optional resolution scaling, returning CSS viewport dimensions.
func (b *Backend) CapturePageOptions(ctx context.Context, id string, opts browser.CaptureOptions) ([]byte, string, float64, float64, error) {
	caller, epoch, dpr, err := b.pageCaller(id)
	if err != nil {
		return nil, "", 0, 0, err
	}
	cssW, cssH, _ := b.pageLayoutMetrics(ctx, id, caller, epoch)

	format := opts.Format
	if format != "webp" && format != "jpeg" {
		format = "jpeg"
	}
	quality := opts.Quality
	if quality == 0 {
		if format == "webp" {
			quality = 75
		} else {
			quality = 82
		}
	}
	if quality < 40 {
		quality = 40
	} else if quality > 90 {
		quality = 90
	}

	params := map[string]any{
		"format":                format,
		"quality":               quality,
		"fromSurface":           true,
		"captureBeyondViewport": false,
	}
	if (opts.MaxWidth > 0 || opts.MaxHeight > 0) && cssW >= 1 && cssH >= 1 {
		scale := 1.0
		if opts.MaxWidth > 0 && cssW*dpr > float64(opts.MaxWidth) {
			scale = min(scale, float64(opts.MaxWidth)/(cssW*dpr))
		}
		if opts.MaxHeight > 0 && cssH*dpr > float64(opts.MaxHeight) {
			scale = min(scale, float64(opts.MaxHeight)/(cssH*dpr))
		}
		if scale < 0.99 && scale >= 0.1 {
			params["clip"] = map[string]any{
				"x":      0,
				"y":      0,
				"width":  cssW,
				"height": cssH,
				"scale":  scale,
			}
		}
	}

	var result struct {
		Data []byte `json:"data"`
	}
	err = caller.callPage(ctx, id, "Page.captureScreenshot", params, &result)
	if (err != nil || len(result.Data) == 0) && format == "webp" {
		// Fall back cleanly to JPEG if the embedded Chromium build rejects WebP.
		format = "jpeg"
		params["format"] = "jpeg"
		result.Data = nil
		err = caller.callPage(ctx, id, "Page.captureScreenshot", params, &result)
	}
	return result.Data, format, cssW, cssH, err
}

func (b *Backend) PagePointer(ctx context.Context, id, action string, x, y, dx, dy float64, current func() bool) error {
	caller, epoch, _, err := b.pageCaller(id)
	if err != nil {
		return err
	}
	w, h, err := b.pageLayoutMetrics(ctx, id, caller, epoch)
	if err != nil {
		return err
	}
	if w < 1 || h < 1 || !current() {
		return errPageUnavailable
	}
	p := map[string]any{"x": math.Min(w-1, x*w), "y": math.Min(h-1, y*h)}
	send := func(kind string) error {
		p["type"] = kind
		return caller.callPage(ctx, id, "Input.dispatchMouseEvent", p, nil)
	}
	switch action {
	case "scroll":
		p["deltaX"], p["deltaY"] = dx, dy
		return send("mouseWheel")
	case "click":
		p["button"], p["clickCount"], p["buttons"] = "left", 1, 1
		if err := send("mousePressed"); err != nil {
			return err
		}
		p["buttons"] = 0
		return send("mouseReleased")
	}
	return errPageUnavailable
}

// SetRemoteViewport applies or clears CDP device metrics emulation for remote
// phone viewport sync and invalidates cached layout metrics.
func (b *Backend) SetRemoteViewport(ctx context.Context, id string, ov browser.RemoteViewportOverride) error {
	b.invalidateLayoutMetrics(id)
	if ov.Reset {
		// Allow clearing even if visibility changed while disconnecting.
		b.mu.RLock()
		caller, ok := b.loader.(pageCaller)
		tab := b.tabs[id]
		loaded := b.loaded
		b.mu.RUnlock()
		if !ok || !loaded || tab == nil {
			return nil
		}
		return caller.callPage(ctx, id, "Emulation.clearDeviceMetricsOverride", struct{}{}, nil)
	}
	caller, _, _, err := b.pageCaller(id)
	if err != nil {
		return err
	}
	w := min(1920, max(280, ov.Width))
	h := min(2400, max(320, ov.Height))
	dpr := ov.DPR
	if dpr < 1 {
		dpr = 1
	} else if dpr > 3 {
		dpr = 3
	}
	return caller.callPage(ctx, id, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             w,
		"height":            h,
		"deviceScaleFactor": dpr,
		"mobile":            ov.Mobile,
	}, nil)
}

type cdpKeySpec struct {
	key  string
	code string
	vk   int
	text string
}

var allowedRemoteKeys = map[string]cdpKeySpec{
	"Enter":      {key: "Enter", code: "Enter", vk: 13, text: "\r"},
	"Backspace":  {key: "Backspace", code: "Backspace", vk: 8},
	"Tab":        {key: "Tab", code: "Tab", vk: 9},
	"Escape":     {key: "Escape", code: "Escape", vk: 27},
	"ArrowUp":    {key: "ArrowUp", code: "ArrowUp", vk: 38},
	"ArrowDown":  {key: "ArrowDown", code: "ArrowDown", vk: 40},
	"ArrowLeft":  {key: "ArrowLeft", code: "ArrowLeft", vk: 37},
	"ArrowRight": {key: "ArrowRight", code: "ArrowRight", vk: 39},
}

// PageKeyboard dispatches bounded printable text via Input.insertText or an
// allowlisted navigation/edit key via Input.dispatchKeyEvent.
func (b *Backend) PageKeyboard(ctx context.Context, id, text, key string, current func() bool) error {
	caller, _, _, err := b.pageCaller(id)
	if err != nil {
		return err
	}
	if !current() {
		return errPageUnavailable
	}
	if text != "" {
		if err := caller.callPage(ctx, id, "Input.insertText", map[string]any{"text": text}, nil); err != nil {
			return err
		}
		if key == "" {
			return nil
		}
	}
	spec, ok := allowedRemoteKeys[key]
	if !ok {
		return errPageUnavailable
	}
	down := map[string]any{
		"type":                  "rawKeyDown",
		"key":                   spec.key,
		"code":                  spec.code,
		"windowsVirtualKeyCode": spec.vk,
		"nativeVirtualKeyCode":  spec.vk,
	}
	if err := caller.callPage(ctx, id, "Input.dispatchKeyEvent", down, nil); err != nil {
		return err
	}
	if spec.text != "" {
		ch := map[string]any{
			"type":                  "char",
			"key":                   spec.key,
			"code":                  spec.code,
			"text":                  spec.text,
			"unmodifiedText":        spec.text,
			"windowsVirtualKeyCode": spec.vk,
			"nativeVirtualKeyCode":  spec.vk,
		}
		if err := caller.callPage(ctx, id, "Input.dispatchKeyEvent", ch, nil); err != nil {
			return err
		}
	}
	up := map[string]any{
		"type":                  "keyUp",
		"key":                   spec.key,
		"code":                  spec.code,
		"windowsVirtualKeyCode": spec.vk,
		"nativeVirtualKeyCode":  spec.vk,
	}
	return caller.callPage(ctx, id, "Input.dispatchKeyEvent", up, nil)
}

func decodePageReply(data []byte, out any) error {
	if len(data) == 0 {
		return errPageUnavailable
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
