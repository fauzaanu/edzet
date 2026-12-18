package cdp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
	"time"
)

const (
	// MaxScreenshotBytes caps the raw encoded PNG/JPEG bytes returned by CaptureScreenshot.
	MaxScreenshotBytes = 16 << 20
	// MaxScreenshotDimension caps screenshot width/height in CSS or image pixels.
	MaxScreenshotDimension = 16384
	// MaxScreenshotPadding caps extra padding around an element in CSS pixels.
	MaxScreenshotPadding = 200.0
	// DefaultScreenshotQuality is the default JPEG quality (1..100).
	DefaultScreenshotQuality = 85
)

// ScreenshotClip specifies a screenshot capture rectangle in CSS pixels.
type ScreenshotClip struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ScreenshotOptions configures PageSession.CaptureScreenshot.
type ScreenshotOptions struct {
	Selector           string
	Ref                string
	Clip               *ScreenshotClip
	FullPage           bool
	Padding            float64
	ScrollIntoView     *bool
	Format             string // "png" (default) or "jpeg"
	Quality            int    // 1..100 for jpeg
	IncludeAnnotations bool
}

// ScreenshotResult contains the encoded PNG/JPEG bytes and measured metadata.
type ScreenshotResult struct {
	Data         []byte
	Format       string
	MIMEType     string
	Width        int
	Height       int
	TargetKind   string
	Selector     string
	Ref          string
	ElementLabel string
	Clip         *ScreenshotClip
}

type measuredElementBox struct {
	Found          bool    `json:"found"`
	Visible        bool    `json:"visible"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	ScrollX        float64 `json:"scrollX"`
	ScrollY        float64 `json:"scrollY"`
	ViewportWidth  float64 `json:"viewportWidth"`
	ViewportHeight float64 `json:"viewportHeight"`
	Label          string  `json:"label"`
	Error          string  `json:"error"`
}

// CaptureScreenshot captures the viewport, full page, a specific DOM element
// (by Ref or CSS Selector), or an explicit CSS-pixel clip region via CDP.
func (s *PageSession) CaptureScreenshot(ctx context.Context, opts ScreenshotOptions) (ScreenshotResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	selector := strings.TrimSpace(opts.Selector)
	ref := strings.TrimSpace(opts.Ref)
	hasSelector := selector != ""
	hasRef := ref != ""
	hasClip := opts.Clip != nil

	if opts.FullPage && (hasSelector || hasRef || hasClip) {
		return ScreenshotResult{}, fmt.Errorf("%w: fullPage cannot be combined with selector, ref, or clip", ErrInvalidAction)
	}
	targetCount := 0
	if hasSelector {
		targetCount++
	}
	if hasRef {
		targetCount++
	}
	if hasClip {
		targetCount++
	}
	if targetCount > 1 {
		return ScreenshotResult{}, fmt.Errorf("%w: specify at most one of selector, ref, or clip", ErrInvalidAction)
	}

	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = "png"
	} else if format == "jpg" {
		format = "jpeg"
	}
	if format != "png" && format != "jpeg" {
		return ScreenshotResult{}, fmt.Errorf("%w: unsupported screenshot format %q", ErrInvalidAction, opts.Format)
	}
	quality := opts.Quality
	if quality == 0 {
		quality = DefaultScreenshotQuality
	}
	if quality < 1 || quality > 100 {
		return ScreenshotResult{}, fmt.Errorf("%w: screenshot quality must be between 1 and 100", ErrInvalidAction)
	}

	padding := opts.Padding
	if math.IsNaN(padding) || math.IsInf(padding, 0) {
		return ScreenshotResult{}, fmt.Errorf("%w: padding must be a finite number", ErrInvalidAction)
	}
	if padding < 0 {
		padding = 0
	} else if padding > MaxScreenshotPadding {
		padding = MaxScreenshotPadding
	}

	scrollIntoView := true
	if opts.ScrollIntoView != nil {
		scrollIntoView = *opts.ScrollIntoView
	}

	// Temporarily hide Edzet's Shadow DOM annotation overlay host when
	// IncludeAnnotations is false, and restore its previous display state in defer.
	if !opts.IncludeAnnotations {
		if prevDisplay, hid := s.hideOverlayHostForCapture(ctx); hid {
			defer func() {
				restoreCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				s.restoreOverlayHostAfterCapture(restoreCtx, prevDisplay)
			}()
		}
	}

	params := map[string]any{
		"format": format,
	}
	if format == "jpeg" {
		params["quality"] = quality
	}

	targetKind := "viewport"
	var (
		elementLabel string
		appliedClip  *ScreenshotClip
	)

	switch {
	case opts.FullPage:
		targetKind = "full_page"
		w, h, err := s.measureFullPageSize(ctx)
		if err != nil {
			return ScreenshotResult{}, err
		}
		appliedClip = &ScreenshotClip{X: 0, Y: 0, Width: w, Height: h}
		params["captureBeyondViewport"] = true
		params["clip"] = map[string]any{
			"x":      0.0,
			"y":      0.0,
			"width":  w,
			"height": h,
			"scale":  1.0,
		}

	case hasRef:
		targetKind = "element"
		box, err := s.measureRefElementBox(ctx, ref, scrollIntoView)
		if err != nil {
			return ScreenshotResult{}, err
		}
		clip := computeElementPageClip(box, padding)
		if clip.Width <= 0 || clip.Height <= 0 {
			return ScreenshotResult{}, fmt.Errorf("%w: element for %s is outside the page bounds", ErrInvalidAction, ref)
		}
		appliedClip = &clip
		elementLabel = box.Label
		params["captureBeyondViewport"] = true
		params["clip"] = map[string]any{
			"x":      clip.X,
			"y":      clip.Y,
			"width":  clip.Width,
			"height": clip.Height,
			"scale":  1.0,
		}

	case hasSelector:
		targetKind = "element"
		box, err := s.measureSelectorElementBox(ctx, selector, scrollIntoView)
		if err != nil {
			return ScreenshotResult{}, err
		}
		clip := computeElementPageClip(box, padding)
		if clip.Width <= 0 || clip.Height <= 0 {
			return ScreenshotResult{}, fmt.Errorf("%w: element matching %q is outside the page bounds", ErrInvalidAction, selector)
		}
		appliedClip = &clip
		elementLabel = box.Label
		params["captureBeyondViewport"] = true
		params["clip"] = map[string]any{
			"x":      clip.X,
			"y":      clip.Y,
			"width":  clip.Width,
			"height": clip.Height,
			"scale":  1.0,
		}

	case hasClip:
		targetKind = "region"
		c := *opts.Clip
		if err := validateScreenshotClip(c); err != nil {
			return ScreenshotResult{}, err
		}
		appliedClip = &c
		params["clip"] = map[string]any{
			"x":      c.X,
			"y":      c.Y,
			"width":  c.Width,
			"height": c.Height,
			"scale":  1.0,
		}
	}

	var shotResp struct {
		Data string `json:"data"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Page.captureScreenshot", params, &shotResp); err != nil {
		return ScreenshotResult{}, fmt.Errorf("cdp: Page.captureScreenshot: %w", err)
	}
	if strings.TrimSpace(shotResp.Data) == "" {
		return ScreenshotResult{}, fmt.Errorf("cdp: Page.captureScreenshot returned empty image data")
	}
	if len(shotResp.Data) > base64.StdEncoding.EncodedLen(MaxScreenshotBytes)+4 {
		return ScreenshotResult{}, fmt.Errorf("%w: screenshot exceeds %d MiB limit", ErrInvalidAction, MaxScreenshotBytes/(1<<20))
	}

	raw, err := base64.StdEncoding.DecodeString(shotResp.Data)
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("cdp: decode screenshot base64: %w", err)
	}
	if len(raw) == 0 {
		return ScreenshotResult{}, fmt.Errorf("cdp: screenshot image data is empty")
	}
	if len(raw) > MaxScreenshotBytes {
		return ScreenshotResult{}, fmt.Errorf("%w: screenshot exceeds %d MiB limit (%d bytes)", ErrInvalidAction, MaxScreenshotBytes/(1<<20), len(raw))
	}

	cfg, detectedFormat, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("cdp: decode screenshot image dimensions: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return ScreenshotResult{}, fmt.Errorf("cdp: screenshot has invalid dimensions %dx%d", cfg.Width, cfg.Height)
	}
	if cfg.Width > MaxScreenshotDimension || cfg.Height > MaxScreenshotDimension {
		return ScreenshotResult{}, fmt.Errorf("%w: screenshot dimensions %dx%d exceed %d px limit", ErrInvalidAction, cfg.Width, cfg.Height, MaxScreenshotDimension)
	}

	mimeType := "image/png"
	outFormat := "png"
	if detectedFormat == "jpeg" || (detectedFormat == "" && format == "jpeg") {
		mimeType = "image/jpeg"
		outFormat = "jpeg"
	}

	return ScreenshotResult{
		Data:         raw,
		Format:       outFormat,
		MIMEType:     mimeType,
		Width:        cfg.Width,
		Height:       cfg.Height,
		TargetKind:   targetKind,
		Selector:     selector,
		Ref:          ref,
		ElementLabel: elementLabel,
		Clip:         appliedClip,
	}, nil
}

func validateScreenshotClip(c ScreenshotClip) error {
	if math.IsNaN(c.X) || math.IsInf(c.X, 0) ||
		math.IsNaN(c.Y) || math.IsInf(c.Y, 0) ||
		math.IsNaN(c.Width) || math.IsInf(c.Width, 0) ||
		math.IsNaN(c.Height) || math.IsInf(c.Height, 0) {
		return fmt.Errorf("%w: clip coordinates must be finite numbers", ErrInvalidAction)
	}
	if c.X < 0 || c.Y < 0 {
		return fmt.Errorf("%w: clip x and y must be non-negative", ErrInvalidAction)
	}
	if c.Width <= 0 || c.Height <= 0 {
		return fmt.Errorf("%w: clip width and height must be positive", ErrInvalidAction)
	}
	if c.Width > MaxScreenshotDimension || c.Height > MaxScreenshotDimension {
		return fmt.Errorf("%w: clip dimensions exceed %d px limit", ErrInvalidAction, MaxScreenshotDimension)
	}
	return nil
}

func computeElementPageClip(box measuredElementBox, padding float64) ScreenshotClip {
	pageX := box.X + box.ScrollX
	pageY := box.Y + box.ScrollY
	x := math.Max(0, pageX-padding)
	y := math.Max(0, pageY-padding)
	leftPad := pageX - x
	topPad := pageY - y
	w := box.Width + leftPad + padding
	h := box.Height + topPad + padding
	if w > MaxScreenshotDimension {
		w = MaxScreenshotDimension
	}
	if h > MaxScreenshotDimension {
		h = MaxScreenshotDimension
	}
	return ScreenshotClip{
		X:      math.Round(x*100) / 100,
		Y:      math.Round(y*100) / 100,
		Width:  math.Round(w*100) / 100,
		Height: math.Round(h*100) / 100,
	}
}

func (s *PageSession) measureFullPageSize(ctx context.Context) (float64, float64, error) {
	var metrics struct {
		CSSContentSize *struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"cssContentSize"`
		ContentSize *struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"contentSize"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Page.getLayoutMetrics", nil, &metrics); err != nil {
		return 0, 0, fmt.Errorf("cdp: Page.getLayoutMetrics: %w", err)
	}
	var w, h float64
	if metrics.CSSContentSize != nil && metrics.CSSContentSize.Width > 0 && metrics.CSSContentSize.Height > 0 {
		w, h = metrics.CSSContentSize.Width, metrics.CSSContentSize.Height
	} else if metrics.ContentSize != nil && metrics.ContentSize.Width > 0 && metrics.ContentSize.Height > 0 {
		w, h = metrics.ContentSize.Width, metrics.ContentSize.Height
	}
	if w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("%w: full-page content size is empty", ErrInvalidAction)
	}
	if w > MaxScreenshotDimension {
		w = MaxScreenshotDimension
	}
	if h > MaxScreenshotDimension {
		h = MaxScreenshotDimension
	}
	return w, h, nil
}

const elementMeasureFunctionJS = `async function(scrollIntoView) {
  const el = this;
  if (!el || !el.isConnected) {
    return { found: false, error: 'element is no longer connected to the DOM' };
  }
  if (scrollIntoView && typeof el.scrollIntoView === 'function') {
    try { el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' }); }
    catch (_) { try { el.scrollIntoView(); } catch (_) {} }
    await new Promise(r => {
      let done = false;
      const fin = () => { if (!done) { done = true; r(); } };
      setTimeout(fin, 200);
      requestAnimationFrame(() => requestAnimationFrame(fin));
    });
  }
  const rect = el.getBoundingClientRect();
  const cs = typeof getComputedStyle === 'function' ? getComputedStyle(el) : null;
  const visible = rect.width > 0 && rect.height > 0 && (!cs || (cs.display !== 'none' && cs.visibility !== 'hidden' && cs.opacity !== '0'));
  const tag = (el.tagName || 'element').toLowerCase();
  const label = (
    el.getAttribute && (el.getAttribute('aria-label') || el.getAttribute('alt') || el.getAttribute('title')) ||
    (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 64) ||
    (el.id ? tag + '#' + el.id : tag)
  ).slice(0, 80);
  return {
    found: true,
    visible: visible,
    x: rect.left,
    y: rect.top,
    width: rect.width,
    height: rect.height,
    scrollX: window.scrollX || window.pageXOffset || 0,
    scrollY: window.scrollY || window.pageYOffset || 0,
    viewportWidth: window.innerWidth || 0,
    viewportHeight: window.innerHeight || 0,
    label: label
  };
}`

func (s *PageSession) measureRefElementBox(ctx context.Context, ref string, scrollIntoView bool) (measuredElementBox, error) {
	refTarget, err := s.refs.Resolve(ref)
	if err != nil {
		return measuredElementBox{}, err
	}
	sid := refTarget.SessionID
	backendID := refTarget.BackendDOMNodeID

	if scrollIntoView {
		_ = s.client.Call(ctx, sid, "DOM.scrollIntoViewIfNeeded", map[string]any{
			"backendNodeId": backendID,
		}, nil)
	}

	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := s.client.Call(ctx, sid, "DOM.resolveNode", map[string]any{
		"backendNodeId": backendID,
	}, &resolved); err != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: resolve ref %s: %w", refTarget.Ref, err)
	}
	if resolved.Object.ObjectID == "" {
		return measuredElementBox{}, fmt.Errorf("%w: ref %s", ErrElementNotFound, refTarget.Ref)
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.client.Call(releaseCtx, sid, "Runtime.releaseObject", map[string]any{
			"objectId": resolved.Object.ObjectID,
		}, nil)
	}()

	var resp struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, sid, "Runtime.callFunctionOn", map[string]any{
		"objectId":            resolved.Object.ObjectID,
		"functionDeclaration": elementMeasureFunctionJS,
		"arguments":           []map[string]any{{"value": scrollIntoView}},
		"awaitPromise":        true,
		"returnByValue":       true,
	}, &resp); err != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: measure ref %s: %w", refTarget.Ref, err)
	}
	if resp.ExceptionDetails != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: measure ref %s exception: %s", refTarget.Ref, RedactSensitive(resp.ExceptionDetails.Text))
	}
	var box measuredElementBox
	if len(resp.Result.Value) == 0 || json.Unmarshal(resp.Result.Value, &box) != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: failed to decode element bounding box for %s", refTarget.Ref)
	}
	if !box.Found {
		return measuredElementBox{}, fmt.Errorf("%w: ref %s", ErrElementNotFound, refTarget.Ref)
	}
	if box.Width <= 0 || box.Height <= 0 || !box.Visible {
		return measuredElementBox{}, fmt.Errorf("%w: element for %s is hidden or has zero size", ErrInvalidAction, refTarget.Ref)
	}
	if box.Label == "" && refTarget.Name != "" {
		box.Label = refTarget.Name
	}
	return box, nil
}

func (s *PageSession) measureSelectorElementBox(ctx context.Context, selector string, scrollIntoView bool) (measuredElementBox, error) {
	selJSON, err := json.Marshal(selector)
	if err != nil {
		return measuredElementBox{}, fmt.Errorf("%w: invalid selector", ErrInvalidAction)
	}
	scrollLiteral := "false"
	if scrollIntoView {
		scrollLiteral = "true"
	}
	expr := fmt.Sprintf(`(async () => {
  let el;
  try { el = document.querySelector(%s); }
  catch (e) { return { found: false, error: 'invalid CSS selector: ' + String(e && e.message || e) }; }
  if (!el) return { found: false };
  if (%s && typeof el.scrollIntoView === 'function') {
    try { el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' }); }
    catch (_) { try { el.scrollIntoView(); } catch (_) {} }
    await new Promise(r => {
      let done = false;
      const fin = () => { if (!done) { done = true; r(); } };
      setTimeout(fin, 200);
      requestAnimationFrame(() => requestAnimationFrame(fin));
    });
  }
  const rect = el.getBoundingClientRect();
  const cs = typeof getComputedStyle === 'function' ? getComputedStyle(el) : null;
  const visible = rect.width > 0 && rect.height > 0 && (!cs || (cs.display !== 'none' && cs.visibility !== 'hidden' && cs.opacity !== '0'));
  const tag = (el.tagName || 'element').toLowerCase();
  const label = (
    el.getAttribute && (el.getAttribute('aria-label') || el.getAttribute('alt') || el.getAttribute('title')) ||
    (el.innerText || el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 64) ||
    (el.id ? tag + '#' + el.id : tag)
  ).slice(0, 80);
  return {
    found: true,
    visible: visible,
    x: rect.left,
    y: rect.top,
    width: rect.width,
    height: rect.height,
    scrollX: window.scrollX || window.pageXOffset || 0,
    scrollY: window.scrollY || window.pageYOffset || 0,
    viewportWidth: window.innerWidth || 0,
    viewportHeight: window.innerHeight || 0,
    label: label
  };
})()`, string(selJSON), scrollLiteral)

	var resp struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"awaitPromise":  true,
		"returnByValue": true,
		"silent":        true,
	}, &resp); err != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: measure selector %q: %w", selector, err)
	}
	if resp.ExceptionDetails != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: measure selector %q exception: %s", selector, RedactSensitive(resp.ExceptionDetails.Text))
	}
	var box measuredElementBox
	if len(resp.Result.Value) == 0 || json.Unmarshal(resp.Result.Value, &box) != nil {
		return measuredElementBox{}, fmt.Errorf("cdp: failed to decode bounding box for selector %q", selector)
	}
	if !box.Found {
		if box.Error != "" {
			return measuredElementBox{}, fmt.Errorf("%w: %s", ErrInvalidAction, box.Error)
		}
		return measuredElementBox{}, fmt.Errorf("%w: selector %q", ErrElementNotFound, selector)
	}
	if box.Width <= 0 || box.Height <= 0 || !box.Visible {
		return measuredElementBox{}, fmt.Errorf("%w: element matching %q is hidden or has zero size", ErrInvalidAction, selector)
	}
	return box, nil
}

func (s *PageSession) hideOverlayHostForCapture(ctx context.Context) (string, bool) {
	var resp struct {
		Result struct {
			Value struct {
				Hidden      bool   `json:"hidden"`
				PrevDisplay string `json:"prevDisplay"`
			} `json:"value"`
		} `json:"result"`
	}
	const expr = `(() => {
  const host = document.getElementById('edzet-annotation-overlay-root');
  if (!host) return { hidden: false, prevDisplay: '' };
  const prev = host.style.display || '';
  host.style.display = 'none';
  return { hidden: true, prevDisplay: prev };
})()`
	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"silent":        true,
	}, &resp); err != nil {
		return "", false
	}
	return resp.Result.Value.PrevDisplay, resp.Result.Value.Hidden
}

func (s *PageSession) restoreOverlayHostAfterCapture(ctx context.Context, prevDisplay string) {
	prevJSON, err := json.Marshal(prevDisplay)
	if err != nil {
		return
	}
	expr := fmt.Sprintf(`(() => {
  const host = document.getElementById('edzet-annotation-overlay-root');
  if (host) host.style.display = %s;
})()`, string(prevJSON))
	_ = s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"silent":        true,
	}, nil)
}
