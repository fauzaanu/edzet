package cef

import (
	"context"
	"encoding/json"
	"errors"
	"math"
)

// Never use discovery here. Two tabs can have identical URLs and titles.
// A supported loader must dispatch directly to its retained native view.
type pageCaller interface {
	callPage(context.Context, string, string, any, any) error
}

var errPageUnavailable = errors.New("browser surface unavailable")

func (b *Backend) pageCaller(id string) (pageCaller, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	tab := b.tabs[id]
	caller, ok := b.loader.(pageCaller)
	if !ok || !b.loaded || tab == nil || !tab.state.Visible || tab.dialog != nil {
		return nil, errPageUnavailable
	}
	return caller, nil
}

func (b *Backend) CapturePage(ctx context.Context, id string) ([]byte, error) {
	caller, err := b.pageCaller(id)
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

func (b *Backend) PagePointer(ctx context.Context, id, action string, x, y, dx, dy float64, current func() bool) error {
	caller, err := b.pageCaller(id)
	if err != nil {
		return err
	}
	var metrics struct {
		Viewport struct {
			Width  float64 `json:"clientWidth"`
			Height float64 `json:"clientHeight"`
		} `json:"cssVisualViewport"`
	}
	if err := caller.callPage(ctx, id, "Page.getLayoutMetrics", struct{}{}, &metrics); err != nil {
		return err
	}
	v := metrics.Viewport
	if v.Width < 1 || v.Height < 1 || !current() {
		return errPageUnavailable
	}
	p := map[string]any{"x": math.Min(v.Width-1, x*v.Width), "y": math.Min(v.Height-1, y*v.Height)}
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

func decodePageReply(data []byte, out any) error {
	if len(data) == 0 {
		return errPageUnavailable
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}
