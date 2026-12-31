package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// MaxEvaluateReturnBytes is the strict serialized JSON size cap (64 KB) for Evaluate results.
	MaxEvaluateReturnBytes = 64 * 1024

	defaultWaitTimeout           = 10 * time.Second
	defaultWaitPollInterval      = 100 * time.Millisecond
	dragInterpolationSteps       = 5
	defaultMobileChromiumVersion = "156.0.8078.149"
)

var (
	// ErrElementNotFound is returned when a CSS selector or DOM node cannot be found.
	ErrElementNotFound = errors.New("cdp: element not found")
	// ErrInvalidAction is returned when an ActionRequest is missing required parameters or unknown.
	ErrInvalidAction = errors.New("cdp: invalid action request")
	// ErrEvalOutputTooLarge is returned when Runtime.evaluate returns a payload exceeding 64 KB.
	ErrEvalOutputTooLarge = errors.New("cdp: evaluate return value exceeds 64 KB limit")
	// ErrWaitTimeout is returned when WaitFor expires before all conditions match.
	ErrWaitTimeout = errors.New("cdp: wait condition timed out")
	// ErrUnknownPreset is returned when Resize receives an unknown device preset name.
	ErrUnknownPreset = errors.New("cdp: unknown device preset")
)

// ActionRequest describes an interaction to execute on a PageSession.
type ActionRequest struct {
	Action string `json:"action"` // click, type, hover, select, drag, press, scroll, upload

	// Primary target (Ref, Selector, or explicit X+Y coordinates)
	Ref      string   `json:"ref,omitempty"`
	Selector string   `json:"selector,omitempty"`
	X        *float64 `json:"x,omitempty"`
	Y        *float64 `json:"y,omitempty"`

	// Click options
	Button     string `json:"button,omitempty"`     // "left" (default), "right", "middle"
	ClickCount int    `json:"clickCount,omitempty"` // 1-3 (default 1)

	// Type options
	Text  string `json:"text,omitempty"`
	Clear bool   `json:"clear,omitempty"`

	// Select options
	Value string `json:"value,omitempty"`
	Label string `json:"label,omitempty"`

	// Drag destination target (action == "drag")
	ToRef      string   `json:"toRef,omitempty"`
	ToSelector string   `json:"toSelector,omitempty"`
	ToX        *float64 `json:"toX,omitempty"`
	ToY        *float64 `json:"toY,omitempty"`

	// Key press options (action == "press")
	Key       string   `json:"key,omitempty"`
	Modifiers []string `json:"modifiers,omitempty"` // Alt, Control, Meta, Shift

	// Scroll options (action == "scroll")
	DeltaX float64 `json:"deltaX,omitempty"`
	DeltaY float64 `json:"deltaY,omitempty"`

	// Upload options (action == "upload")
	Files []string `json:"files,omitempty"`
}

// ActionResult reports where and how an action was performed.
type ActionResult struct {
	Action    string  `json:"action"`
	SessionID string  `json:"sessionId,omitempty"`
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	Detail    string  `json:"detail,omitempty"`
}

// WaitRequest defines one or more conditions that must all hold simultaneously.
type WaitRequest struct {
	Ref          string        `json:"ref,omitempty"`
	Selector     string        `json:"selector,omitempty"`
	Text         string        `json:"text,omitempty"`
	URLContains  string        `json:"urlContains,omitempty"`
	URLRegex     string        `json:"urlRegex,omitempty"`
	Timeout      time.Duration `json:"timeout,omitempty"`
	PollInterval time.Duration `json:"pollInterval,omitempty"`
}

// EvalResult holds the JSON-serialized result from PageSession.Evaluate.
type EvalResult struct {
	Value       json.RawMessage `json:"value,omitempty"`
	Type        string          `json:"type,omitempty"`
	Subtype     string          `json:"subtype,omitempty"`
	Description string          `json:"description,omitempty"`
}

// ResizeRequest configures viewport / device metrics emulation.
type ResizeRequest struct {
	Mode        string  `json:"mode"`                  // "fill", "freeform", "preset"
	Width       int     `json:"width,omitempty"`       // required for freeform
	Height      int     `json:"height,omitempty"`      // required for freeform
	Preset      string  `json:"preset,omitempty"`      // named device preset
	Orientation string  `json:"orientation,omitempty"` // "portrait" (default) or "landscape"
	Scale       float64 `json:"scale,omitempty"`       // optional deviceScaleFactor override
	Mobile      *bool   `json:"mobile,omitempty"`      // optional mobile override
}

// DevicePreset defines viewport metrics for a named device profile.
type DevicePreset struct {
	Name   string  `json:"name"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Scale  float64 `json:"scale"`
	Mobile bool    `json:"mobile"`
}

var devicePresets = map[string]DevicePreset{
	"mobile":            {Name: "mobile", Width: 390, Height: 844, Scale: 3, Mobile: true},
	"tablet":            {Name: "tablet", Width: 768, Height: 1024, Scale: 2, Mobile: true},
	"desktop":           {Name: "desktop", Width: 1280, Height: 800, Scale: 1, Mobile: false},
	"desktop-hd":        {Name: "desktop-hd", Width: 1280, Height: 800, Scale: 1, Mobile: false},
	"desktop-fhd":       {Name: "desktop-fhd", Width: 1920, Height: 1080, Scale: 1, Mobile: false},
	"iphone-se":         {Name: "iphone-se", Width: 375, Height: 667, Scale: 2, Mobile: true},
	"iphone-14":         {Name: "iphone-14", Width: 390, Height: 844, Scale: 3, Mobile: true},
	"iphone-15":         {Name: "iphone-15", Width: 390, Height: 844, Scale: 3, Mobile: true},
	"iphone-15-pro-max": {Name: "iphone-15-pro-max", Width: 430, Height: 932, Scale: 3, Mobile: true},
	"pixel-7":           {Name: "pixel-7", Width: 412, Height: 915, Scale: 2.625, Mobile: true},
	"ipad":              {Name: "ipad", Width: 820, Height: 1180, Scale: 2, Mobile: true},
	"ipad-air":          {Name: "ipad-air", Width: 820, Height: 1180, Scale: 2, Mobile: true},
	"ipad-pro":          {Name: "ipad-pro", Width: 1024, Height: 1366, Scale: 2, Mobile: true},
}

// LookupDevicePreset returns a named device preset (case-insensitive, spaces/underscores normalized to hyphens).
func LookupDevicePreset(name string) (DevicePreset, bool) {
	norm := strings.ToLower(strings.TrimSpace(name))
	norm = strings.ReplaceAll(norm, "_", "-")
	norm = strings.ReplaceAll(norm, " ", "-")
	p, ok := devicePresets[norm]
	return p, ok
}

// DevicePresetNames returns all supported device preset names in sorted order.
func DevicePresetNames() []string {
	names := make([]string, 0, len(devicePresets))
	for k := range devicePresets {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

type targetSpec struct {
	ref      string
	selector string
	x        *float64
	y        *float64
}

func (t targetSpec) isSet() bool {
	return strings.TrimSpace(t.ref) != "" || strings.TrimSpace(t.selector) != "" || t.x != nil || t.y != nil
}

type resolvedTarget struct {
	sessionID        string
	nodeID           int64
	backendDOMNodeID int64
	objectID         string
	x                float64
	y                float64
	hasPoint         bool
}

// Act executes a high-level user interaction (click, type, hover, select, drag, press, scroll, upload).
func (s *PageSession) Act(ctx context.Context, req ActionRequest) (ActionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "click":
		return s.actClick(ctx, req)
	case "type":
		return s.actType(ctx, req)
	case "fill":
		fillReq := req
		fillReq.Clear = true
		if fillReq.Text == "" && fillReq.Value != "" {
			fillReq.Text = fillReq.Value
		}
		return s.actType(ctx, fillReq)
	case "hover":
		return s.actHover(ctx, req)
	case "select":
		return s.actSelect(ctx, req)
	case "drag":
		return s.actDrag(ctx, req)
	case "press":
		return s.actPress(ctx, req)
	case "scroll":
		return s.actScroll(ctx, req)
	case "upload":
		return s.actUpload(ctx, req)
	default:
		return ActionResult{}, fmt.Errorf("%w: unsupported action %q", ErrInvalidAction, req.Action)
	}
}

func (s *PageSession) resolveTarget(ctx context.Context, spec targetSpec, requirePoint bool, requireNode bool) (resolvedTarget, error) {
	hasRef := strings.TrimSpace(spec.ref) != ""
	hasSel := strings.TrimSpace(spec.selector) != ""
	hasCoords := spec.x != nil || spec.y != nil

	count := 0
	if hasRef {
		count++
	}
	if hasSel {
		count++
	}
	if hasCoords {
		count++
	}
	if count == 0 {
		return resolvedTarget{}, fmt.Errorf("%w: target requires ref, selector, or x/y coordinates", ErrInvalidAction)
	}
	if count > 1 {
		return resolvedTarget{}, fmt.Errorf("%w: target must specify only one of ref, selector, or x/y coordinates", ErrInvalidAction)
	}

	if hasCoords {
		if requireNode {
			return resolvedTarget{}, fmt.Errorf("%w: this action requires ref or selector rather than x/y coordinates", ErrInvalidAction)
		}
		if spec.x == nil || spec.y == nil {
			return resolvedTarget{}, fmt.Errorf("%w: both x and y coordinates must be provided", ErrInvalidAction)
		}
		if math.IsNaN(*spec.x) || math.IsInf(*spec.x, 0) || math.IsNaN(*spec.y) || math.IsInf(*spec.y, 0) {
			return resolvedTarget{}, fmt.Errorf("%w: coordinates must be finite numbers", ErrInvalidAction)
		}
		return resolvedTarget{
			sessionID: s.sessionID,
			x:         *spec.x,
			y:         *spec.y,
			hasPoint:  true,
		}, nil
	}

	if hasRef {
		refTarget, err := s.refs.Resolve(spec.ref)
		if err != nil {
			return resolvedTarget{}, err
		}
		sid := refTarget.SessionID
		backendID := refTarget.BackendDOMNodeID

		scrollErr := s.client.Call(ctx, sid, "DOM.scrollIntoViewIfNeeded", map[string]any{
			"backendNodeId": backendID,
		}, nil)

		var resolved struct {
			Object struct {
				ObjectID string `json:"objectId"`
			} `json:"object"`
		}
		if err := s.client.Call(ctx, sid, "DOM.resolveNode", map[string]any{
			"backendNodeId": backendID,
		}, &resolved); err != nil {
			return resolvedTarget{}, fmt.Errorf("cdp: resolve ref %s: %w", refTarget.Ref, err)
		}

		res := resolvedTarget{
			sessionID:        sid,
			backendDOMNodeID: backendID,
			objectID:         resolved.Object.ObjectID,
		}
		if requirePoint {
			x, y, err := s.resolveElementPoint(ctx, sid, map[string]any{"backendNodeId": backendID}, res.objectID, scrollErr)
			if err != nil {
				return resolvedTarget{}, fmt.Errorf("cdp: box model for %s: %w", refTarget.Ref, err)
			}
			res.x = x
			res.y = y
			res.hasPoint = true
		}
		return res, nil
	}

	// CSS selector resolution on main session.
	var doc struct {
		Root struct {
			NodeID int64 `json:"nodeId"`
		} `json:"root"`
	}
	if err := s.client.Call(ctx, s.sessionID, "DOM.getDocument", map[string]any{
		"depth": 0,
	}, &doc); err != nil {
		return resolvedTarget{}, fmt.Errorf("cdp: DOM.getDocument: %w", err)
	}

	var queried struct {
		NodeID int64 `json:"nodeId"`
	}
	if err := s.client.Call(ctx, s.sessionID, "DOM.querySelector", map[string]any{
		"nodeId":   doc.Root.NodeID,
		"selector": spec.selector,
	}, &queried); err != nil {
		return resolvedTarget{}, fmt.Errorf("cdp: DOM.querySelector %q: %w", spec.selector, err)
	}
	if queried.NodeID == 0 {
		return resolvedTarget{}, fmt.Errorf("%w: selector %q", ErrElementNotFound, spec.selector)
	}

	var described struct {
		Node struct {
			BackendNodeID int64 `json:"backendNodeId"`
		} `json:"node"`
	}
	_ = s.client.Call(ctx, s.sessionID, "DOM.describeNode", map[string]any{
		"nodeId": queried.NodeID,
	}, &described)

	scrollErr := s.client.Call(ctx, s.sessionID, "DOM.scrollIntoViewIfNeeded", map[string]any{
		"nodeId": queried.NodeID,
	}, nil)

	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := s.client.Call(ctx, s.sessionID, "DOM.resolveNode", map[string]any{
		"nodeId": queried.NodeID,
	}, &resolved); err != nil {
		return resolvedTarget{}, fmt.Errorf("cdp: resolve selector %q: %w", spec.selector, err)
	}

	res := resolvedTarget{
		sessionID:        s.sessionID,
		nodeID:           queried.NodeID,
		backendDOMNodeID: described.Node.BackendNodeID,
		objectID:         resolved.Object.ObjectID,
	}
	if requirePoint {
		boxParams := map[string]any{"nodeId": queried.NodeID}
		if res.backendDOMNodeID > 0 {
			boxParams = map[string]any{"backendNodeId": res.backendDOMNodeID}
		}
		x, y, err := s.resolveElementPoint(ctx, s.sessionID, boxParams, res.objectID, scrollErr)
		if err != nil {
			return resolvedTarget{}, fmt.Errorf("cdp: box model for selector %q: %w", spec.selector, err)
		}
		res.x = x
		res.y = y
		res.hasPoint = true
	}
	return res, nil
}

func quadCenter(quad []float64) (float64, float64, bool) {
	if len(quad) < 8 {
		return 0, 0, false
	}
	minX, maxX := quad[0], quad[0]
	minY, maxY := quad[1], quad[1]
	for i := 2; i < 8; i += 2 {
		if quad[i] < minX {
			minX = quad[i]
		}
		if quad[i] > maxX {
			maxX = quad[i]
		}
		if quad[i+1] < minY {
			minY = quad[i+1]
		}
		if quad[i+1] > maxY {
			maxY = quad[i+1]
		}
	}
	if maxX-minX <= 0 && maxY-minY <= 0 {
		return 0, 0, false
	}
	x := (quad[0] + quad[2] + quad[4] + quad[6]) / 4
	y := (quad[1] + quad[3] + quad[5] + quad[7]) / 4
	if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return 0, 0, false
	}
	return x, y, true
}

func (s *PageSession) boxCenter(ctx context.Context, sessionID string, params map[string]any) (float64, float64, error) {
	var resp struct {
		Model struct {
			Content []float64 `json:"content"`
			Padding []float64 `json:"padding"`
			Border  []float64 `json:"border"`
		} `json:"model"`
	}
	boxErr := s.client.Call(ctx, sessionID, "DOM.getBoxModel", params, &resp)
	if boxErr == nil {
		for _, quad := range [][]float64{resp.Model.Content, resp.Model.Padding, resp.Model.Border} {
			if x, y, ok := quadCenter(quad); ok {
				return x, y, nil
			}
		}
		boxErr = errors.New("empty box model quad")
	}

	var quadsResp struct {
		Quads [][]float64 `json:"quads"`
	}
	if qErr := s.client.Call(ctx, sessionID, "DOM.getContentQuads", params, &quadsResp); qErr == nil {
		for _, quad := range quadsResp.Quads {
			if x, y, ok := quadCenter(quad); ok {
				return x, y, nil
			}
		}
	}

	return 0, 0, boxErr
}

func (s *PageSession) layoutViewportSize(ctx context.Context, sessionID string) (float64, float64) {
	var metrics struct {
		CSSVisualViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"cssVisualViewport"`
		CSSLayoutViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"cssLayoutViewport"`
		VisualViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"visualViewport"`
		LayoutViewport struct {
			ClientWidth  float64 `json:"clientWidth"`
			ClientHeight float64 `json:"clientHeight"`
		} `json:"layoutViewport"`
	}
	if err := s.client.Call(ctx, sessionID, "Page.getLayoutMetrics", nil, &metrics); err != nil {
		return 0, 0
	}
	for _, vp := range [][2]float64{
		{metrics.CSSVisualViewport.ClientWidth, metrics.CSSVisualViewport.ClientHeight},
		{metrics.CSSLayoutViewport.ClientWidth, metrics.CSSLayoutViewport.ClientHeight},
		{metrics.VisualViewport.ClientWidth, metrics.VisualViewport.ClientHeight},
		{metrics.LayoutViewport.ClientWidth, metrics.LayoutViewport.ClientHeight},
	} {
		if vp[0] > 0 && vp[1] > 0 {
			return vp[0], vp[1]
		}
	}
	return 0, 0
}

func (s *PageSession) scrollAndRectCenter(ctx context.Context, sessionID, objectID string) (float64, float64, error) {
	const scrollRectFn = `function() {
		if (typeof this.scrollIntoView === 'function') {
			try {
				this.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
			} catch (_) {
				this.scrollIntoView(true);
			}
		}
		var r = typeof this.getBoundingClientRect === 'function' ? this.getBoundingClientRect() : null;
		if (!r || (r.width === 0 && r.height === 0)) {
			return { ok: false };
		}
		return {
			ok: true,
			x: r.left + r.width / 2,
			y: r.top + r.height / 2
		};
	}`

	var resp struct {
		Result struct {
			Value struct {
				OK bool    `json:"ok"`
				X  float64 `json:"x"`
				Y  float64 `json:"y"`
			} `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": scrollRectFn,
		"returnByValue":       true,
	}, &resp); err != nil {
		return 0, 0, err
	}
	if resp.ExceptionDetails != nil {
		return 0, 0, errors.New(resp.ExceptionDetails.Text)
	}
	if !resp.Result.Value.OK {
		return 0, 0, errors.New("empty bounding client rect")
	}
	x, y := resp.Result.Value.X, resp.Result.Value.Y
	if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return 0, 0, errors.New("non-finite bounding client rect")
	}
	return x, y, nil
}

func (s *PageSession) resolveElementPoint(
	ctx context.Context,
	sessionID string,
	boxParams map[string]any,
	objectID string,
	scrollErr error,
) (float64, float64, error) {
	x, y, boxErr := s.boxCenter(ctx, sessionID, boxParams)
	needJSFallback := scrollErr != nil || boxErr != nil || x < 0 || y < 0
	if !needJSFallback && objectID != "" {
		if vw, vh := s.layoutViewportSize(ctx, sessionID); vw > 0 && vh > 0 {
			if x < 0 || y < 0 || x >= vw || y >= vh {
				needJSFallback = true
			}
		}
	}
	if needJSFallback && objectID != "" {
		if rx, ry, jsErr := s.scrollAndRectCenter(ctx, sessionID, objectID); jsErr == nil {
			return rx, ry, nil
		}
		if boxErr != nil {
			if bx, by, retryErr := s.boxCenter(ctx, sessionID, boxParams); retryErr == nil {
				return bx, by, nil
			}
		}
	}
	return x, y, boxErr
}

func (s *PageSession) actClick(ctx context.Context, req ActionRequest) (ActionResult, error) {
	target, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}, true, false)
	if err != nil {
		return ActionResult{}, err
	}

	button := strings.ToLower(strings.TrimSpace(req.Button))
	if button == "" {
		button = "left"
	}
	var buttonsMask int
	switch button {
	case "left":
		buttonsMask = 1
	case "right":
		buttonsMask = 2
	case "middle":
		buttonsMask = 4
	default:
		return ActionResult{}, fmt.Errorf("%w: unsupported mouse button %q", ErrInvalidAction, req.Button)
	}

	clickCount := req.ClickCount
	if clickCount == 0 {
		clickCount = 1
	}
	if clickCount < 1 || clickCount > 3 {
		return ActionResult{}, fmt.Errorf("%w: clickCount must be between 1 and 3 (got %d)", ErrInvalidAction, req.ClickCount)
	}

	if err := s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
		"type": "mouseMoved",
		"x":    target.x,
		"y":    target.y,
	}); err != nil {
		return ActionResult{}, err
	}

	for i := 1; i <= clickCount; i++ {
		if err := s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
			"type":       "mousePressed",
			"x":          target.x,
			"y":          target.y,
			"button":     button,
			"buttons":    buttonsMask,
			"clickCount": i,
		}); err != nil {
			return ActionResult{}, err
		}
		if err := s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
			"type":       "mouseReleased",
			"x":          target.x,
			"y":          target.y,
			"button":     button,
			"buttons":    0,
			"clickCount": i,
		}); err != nil {
			return ActionResult{}, err
		}
	}

	return ActionResult{
		Action:    "click",
		SessionID: target.sessionID,
		X:         target.x,
		Y:         target.y,
	}, nil
}

func (s *PageSession) actHover(ctx context.Context, req ActionRequest) (ActionResult, error) {
	target, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}, true, false)
	if err != nil {
		return ActionResult{}, err
	}

	if err := s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
		"type": "mouseMoved",
		"x":    target.x,
		"y":    target.y,
	}); err != nil {
		return ActionResult{}, err
	}

	return ActionResult{
		Action:    "hover",
		SessionID: target.sessionID,
		X:         target.x,
		Y:         target.y,
	}, nil
}

func (s *PageSession) actType(ctx context.Context, req ActionRequest) (ActionResult, error) {
	spec := targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}

	sessionID := s.sessionID
	var target resolvedTarget
	if spec.isSet() {
		var err error
		target, err = s.resolveTarget(ctx, spec, true, false)
		if err != nil {
			return ActionResult{}, err
		}
		sessionID = target.sessionID
		if err := s.focusTarget(ctx, target); err != nil {
			return ActionResult{}, err
		}
	}

	if req.Clear {
		if target.objectID != "" {
			if err := s.clearElementValue(ctx, sessionID, target.objectID); err != nil {
				return ActionResult{}, err
			}
		} else {
			selectAllMod := "Control"
			if runtime.GOOS == "darwin" {
				selectAllMod = "Meta"
			}
			if err := s.dispatchKeyPress(ctx, sessionID, "a", []string{selectAllMod}); err != nil {
				return ActionResult{}, err
			}
			if err := s.dispatchKeyPress(ctx, sessionID, "Backspace", nil); err != nil {
				return ActionResult{}, err
			}
		}
	}

	if req.Text != "" {
		if err := s.client.Call(ctx, sessionID, "Input.insertText", map[string]any{
			"text": req.Text,
		}, nil); err != nil {
			return ActionResult{}, fmt.Errorf("cdp: Input.insertText: %w", err)
		}
	}

	return ActionResult{
		Action:    "type",
		SessionID: sessionID,
		X:         target.x,
		Y:         target.y,
	}, nil
}

func (s *PageSession) focusTarget(ctx context.Context, target resolvedTarget) error {
	if target.backendDOMNodeID > 0 {
		if err := s.client.Call(ctx, target.sessionID, "DOM.focus", map[string]any{
			"backendNodeId": target.backendDOMNodeID,
		}, nil); err == nil {
			return nil
		}
	} else if target.nodeID > 0 {
		if err := s.client.Call(ctx, target.sessionID, "DOM.focus", map[string]any{
			"nodeId": target.nodeID,
		}, nil); err == nil {
			return nil
		}
	}

	if target.hasPoint {
		if err := s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
			"type":       "mousePressed",
			"x":          target.x,
			"y":          target.y,
			"button":     "left",
			"buttons":    1,
			"clickCount": 1,
		}); err != nil {
			return err
		}
		return s.dispatchMouseEvent(ctx, target.sessionID, map[string]any{
			"type":       "mouseReleased",
			"x":          target.x,
			"y":          target.y,
			"button":     "left",
			"buttons":    0,
			"clickCount": 1,
		})
	}
	return nil
}

func (s *PageSession) clearElementValue(ctx context.Context, sessionID, objectID string) error {
	const clearFn = `function() {
		if (typeof this.focus === 'function') this.focus();
		if ('value' in this) {
			this.value = '';
		} else if (this.isContentEditable) {
			this.textContent = '';
		}
		this.dispatchEvent(new Event('input', { bubbles: true }));
		this.dispatchEvent(new Event('change', { bubbles: true }));
	}`
	var resp struct {
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            objectID,
		"functionDeclaration": clearFn,
		"returnByValue":       true,
	}, &resp); err != nil {
		return fmt.Errorf("cdp: clear input value: %w", err)
	}
	if resp.ExceptionDetails != nil {
		return fmt.Errorf("cdp: clear input exception: %s", resp.ExceptionDetails.Text)
	}
	return nil
}

func (s *PageSession) actSelect(ctx context.Context, req ActionRequest) (ActionResult, error) {
	if req.Value == "" && req.Label == "" {
		return ActionResult{}, fmt.Errorf("%w: select requires value or label", ErrInvalidAction)
	}
	target, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}, false, true)
	if err != nil {
		return ActionResult{}, err
	}
	if target.objectID == "" {
		return ActionResult{}, fmt.Errorf("%w: select target could not be resolved to a DOM object", ErrElementNotFound)
	}

	const selectFn = `function(targetValue, targetLabel) {
		if (!this || String(this.tagName || '').toUpperCase() !== 'SELECT') {
			return { ok: false, error: 'target element is not a <select>' };
		}
		var opts = Array.from(this.options || []);
		var match = null;
		if (targetValue !== '') {
			match = opts.find(function(o) { return o.value === targetValue; });
		}
		if (!match && targetLabel !== '') {
			var want = targetLabel.trim();
			match = opts.find(function(o) {
				return String(o.text || '').trim() === want || String(o.label || '').trim() === want;
			});
		}
		if (!match) {
			return { ok: false, error: 'matching option not found' };
		}
		this.value = match.value;
		match.selected = true;
		this.dispatchEvent(new Event('input', { bubbles: true }));
		this.dispatchEvent(new Event('change', { bubbles: true }));
		return { ok: true, value: match.value, label: String(match.text || match.label || '') };
	}`

	var resp struct {
		Result struct {
			Value struct {
				OK    bool   `json:"ok"`
				Value string `json:"value"`
				Label string `json:"label"`
				Error string `json:"error"`
			} `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}

	if err := s.client.Call(ctx, target.sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            target.objectID,
		"functionDeclaration": selectFn,
		"arguments": []map[string]any{
			{"value": req.Value},
			{"value": req.Label},
		},
		"returnByValue": true,
	}, &resp); err != nil {
		return ActionResult{}, fmt.Errorf("cdp: select option: %w", err)
	}
	if resp.ExceptionDetails != nil {
		return ActionResult{}, fmt.Errorf("cdp: select option exception: %s", resp.ExceptionDetails.Text)
	}
	if !resp.Result.Value.OK {
		msg := resp.Result.Value.Error
		if msg == "" {
			msg = "option selection failed"
		}
		return ActionResult{}, fmt.Errorf("cdp: select: %s", msg)
	}

	return ActionResult{
		Action:    "select",
		SessionID: target.sessionID,
		Detail:    resp.Result.Value.Value,
	}, nil
}

func (s *PageSession) actDrag(ctx context.Context, req ActionRequest) (ActionResult, error) {
	src, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}, true, false)
	if err != nil {
		return ActionResult{}, fmt.Errorf("cdp: drag source: %w", err)
	}

	dst, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.ToRef,
		selector: req.ToSelector,
		x:        req.ToX,
		y:        req.ToY,
	}, true, false)
	if err != nil {
		return ActionResult{}, fmt.Errorf("cdp: drag destination: %w", err)
	}

	sessionID := src.sessionID
	if err := s.dispatchMouseEvent(ctx, sessionID, map[string]any{
		"type": "mouseMoved",
		"x":    src.x,
		"y":    src.y,
	}); err != nil {
		return ActionResult{}, err
	}
	if err := s.dispatchMouseEvent(ctx, sessionID, map[string]any{
		"type":       "mousePressed",
		"x":          src.x,
		"y":          src.y,
		"button":     "left",
		"buttons":    1,
		"clickCount": 1,
	}); err != nil {
		return ActionResult{}, err
	}

	for step := 1; step <= dragInterpolationSteps; step++ {
		t := float64(step) / float64(dragInterpolationSteps)
		ix := src.x + (dst.x-src.x)*t
		iy := src.y + (dst.y-src.y)*t
		if err := s.dispatchMouseEvent(ctx, sessionID, map[string]any{
			"type":    "mouseMoved",
			"x":       ix,
			"y":       iy,
			"button":  "left",
			"buttons": 1,
		}); err != nil {
			return ActionResult{}, err
		}
	}

	if err := s.dispatchMouseEvent(ctx, sessionID, map[string]any{
		"type":       "mouseReleased",
		"x":          dst.x,
		"y":          dst.y,
		"button":     "left",
		"buttons":    0,
		"clickCount": 1,
	}); err != nil {
		return ActionResult{}, err
	}

	return ActionResult{
		Action:    "drag",
		SessionID: sessionID,
		X:         dst.x,
		Y:         dst.y,
	}, nil
}

func (s *PageSession) actPress(ctx context.Context, req ActionRequest) (ActionResult, error) {
	if strings.TrimSpace(req.Key) == "" && req.Key != " " {
		return ActionResult{}, fmt.Errorf("%w: press requires a non-empty key", ErrInvalidAction)
	}

	sessionID := s.sessionID
	spec := targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}
	if spec.isSet() {
		target, err := s.resolveTarget(ctx, spec, true, false)
		if err != nil {
			return ActionResult{}, err
		}
		sessionID = target.sessionID
		if err := s.focusTarget(ctx, target); err != nil {
			return ActionResult{}, err
		}
	}

	if err := s.dispatchKeyPress(ctx, sessionID, req.Key, req.Modifiers); err != nil {
		return ActionResult{}, err
	}

	return ActionResult{
		Action:    "press",
		SessionID: sessionID,
		Detail:    req.Key,
	}, nil
}

func (s *PageSession) actScroll(ctx context.Context, req ActionRequest) (ActionResult, error) {
	sessionID := s.sessionID
	x := 100.0
	y := 100.0

	spec := targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}
	if spec.isSet() {
		target, err := s.resolveTarget(ctx, spec, true, false)
		if err != nil {
			return ActionResult{}, err
		}
		sessionID = target.sessionID
		x = target.x
		y = target.y
	} else {
		if meta, err := s.extractPageMetadata(ctx); err == nil && meta.Viewport.Width > 0 && meta.Viewport.Height > 0 {
			x = float64(meta.Viewport.Width) / 2
			y = float64(meta.Viewport.Height) / 2
		}
	}

	if err := s.dispatchMouseEvent(ctx, sessionID, map[string]any{
		"type":   "mouseWheel",
		"x":      x,
		"y":      y,
		"deltaX": req.DeltaX,
		"deltaY": req.DeltaY,
	}); err != nil {
		return ActionResult{}, err
	}

	return ActionResult{
		Action:    "scroll",
		SessionID: sessionID,
		X:         x,
		Y:         y,
	}, nil
}

func (s *PageSession) actUpload(ctx context.Context, req ActionRequest) (ActionResult, error) {
	if len(req.Files) == 0 {
		return ActionResult{}, fmt.Errorf("%w: upload requires at least one file path", ErrInvalidAction)
	}
	target, err := s.resolveTarget(ctx, targetSpec{
		ref:      req.Ref,
		selector: req.Selector,
		x:        req.X,
		y:        req.Y,
	}, false, true)
	if err != nil {
		return ActionResult{}, err
	}

	params := map[string]any{
		"files": req.Files,
	}
	if target.backendDOMNodeID > 0 {
		params["backendNodeId"] = target.backendDOMNodeID
	} else if target.nodeID > 0 {
		params["nodeId"] = target.nodeID
	} else {
		return ActionResult{}, fmt.Errorf("%w: upload target missing DOM node identifier", ErrElementNotFound)
	}

	if err := s.client.Call(ctx, target.sessionID, "DOM.setFileInputFiles", params, nil); err != nil {
		return ActionResult{}, fmt.Errorf("cdp: DOM.setFileInputFiles: %w", err)
	}

	return ActionResult{
		Action:    "upload",
		SessionID: target.sessionID,
		Detail:    fmt.Sprintf("%d file(s)", len(req.Files)),
	}, nil
}

func (s *PageSession) dispatchMouseEvent(ctx context.Context, sessionID string, params map[string]any) error {
	if err := s.client.Call(ctx, sessionID, "Input.dispatchMouseEvent", params, nil); err != nil {
		return fmt.Errorf("cdp: Input.dispatchMouseEvent (%v): %w", params["type"], err)
	}
	return nil
}

type keySpec struct {
	key  string
	code string
	vk   int
	text string
}

var namedKeys = map[string]keySpec{
	"enter":      {key: "Enter", code: "Enter", vk: 13, text: "\r"},
	"tab":        {key: "Tab", code: "Tab", vk: 9},
	"escape":     {key: "Escape", code: "Escape", vk: 27},
	"esc":        {key: "Escape", code: "Escape", vk: 27},
	"backspace":  {key: "Backspace", code: "Backspace", vk: 8},
	"delete":     {key: "Delete", code: "Delete", vk: 46},
	"arrowup":    {key: "ArrowUp", code: "ArrowUp", vk: 38},
	"arrowdown":  {key: "ArrowDown", code: "ArrowDown", vk: 40},
	"arrowleft":  {key: "ArrowLeft", code: "ArrowLeft", vk: 37},
	"arrowright": {key: "ArrowRight", code: "ArrowRight", vk: 39},
	"home":       {key: "Home", code: "Home", vk: 36},
	"end":        {key: "End", code: "End", vk: 35},
	"pageup":     {key: "PageUp", code: "PageUp", vk: 33},
	"pagedown":   {key: "PageDown", code: "PageDown", vk: 34},
	"space":      {key: " ", code: "Space", vk: 32, text: " "},
	" ":          {key: " ", code: "Space", vk: 32, text: " "},
}

func resolveKeySpec(rawKey string) keySpec {
	if spec, ok := namedKeys[strings.ToLower(rawKey)]; ok {
		return spec
	}
	if utf8.RuneCountInString(rawKey) == 1 {
		r, _ := utf8.DecodeRuneInString(rawKey)
		spec := keySpec{key: rawKey, text: rawKey}
		switch {
		case r >= 'a' && r <= 'z':
			upper := r - 'a' + 'A'
			spec.code = "Key" + string(upper)
			spec.vk = int(upper)
		case r >= 'A' && r <= 'Z':
			spec.code = "Key" + string(r)
			spec.vk = int(r)
		case r >= '0' && r <= '9':
			spec.code = "Digit" + string(r)
			spec.vk = int(r)
		}
		return spec
	}
	return keySpec{key: rawKey, code: rawKey}
}

func parseModifierToken(tok string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "alt", "option":
		return 1, true
	case "control", "ctrl":
		return 2, true
	case "meta", "command", "cmd":
		return 4, true
	case "shift":
		return 8, true
	default:
		return 0, false
	}
}

func parseModifiers(mods []string) (int, error) {
	mask := 0
	for _, m := range mods {
		if strings.TrimSpace(m) == "" {
			continue
		}
		bit, ok := parseModifierToken(m)
		if !ok {
			return 0, fmt.Errorf("%w: unsupported key modifier %q", ErrInvalidAction, m)
		}
		mask |= bit
	}
	return mask, nil
}

func parseKeyChord(rawKey string, modifiers []string) (string, int, error) {
	modMask, err := parseModifiers(modifiers)
	if err != nil {
		return "", 0, err
	}
	if rawKey == "+" || rawKey == " " || !strings.Contains(rawKey, "+") {
		return rawKey, modMask, nil
	}

	// Support literal "+" as the final key in chords like "Ctrl++" or "Meta+Shift++".
	if strings.HasSuffix(rawKey, "++") {
		prefix := rawKey[:len(rawKey)-2]
		if prefix != "" {
			parts := strings.Split(prefix, "+")
			chordMask := 0
			allMods := true
			for _, part := range parts {
				bit, ok := parseModifierToken(part)
				if !ok {
					allMods = false
					break
				}
				chordMask |= bit
			}
			if allMods {
				return "+", modMask | chordMask, nil
			}
		}
		return rawKey, modMask, nil
	}

	parts := strings.Split(rawKey, "+")
	if len(parts) < 2 {
		return rawKey, modMask, nil
	}
	last := parts[len(parts)-1]
	if last == "" {
		return rawKey, modMask, nil
	}
	chordMask := 0
	for _, part := range parts[:len(parts)-1] {
		bit, ok := parseModifierToken(part)
		if !ok {
			return rawKey, modMask, nil
		}
		chordMask |= bit
	}
	key := last
	if key != " " {
		key = strings.TrimSpace(key)
	}
	if key == "" {
		return rawKey, modMask, nil
	}
	return key, modMask | chordMask, nil
}

func editingCommandsForKey(spec keySpec, modMask int, isDarwin bool) []string {
	hasAlt := (modMask & 1) != 0
	hasCtrl := (modMask & 2) != 0
	hasMeta := (modMask & 4) != 0
	hasShift := (modMask & 8) != 0
	if hasAlt {
		return nil
	}

	lowerKey := strings.ToLower(spec.key)
	if hasMeta && !hasCtrl {
		switch lowerKey {
		case "v":
			if !hasShift {
				return []string{"paste"}
			}
		case "c":
			if !hasShift {
				return []string{"copy"}
			}
		case "x":
			if !hasShift {
				return []string{"cut"}
			}
		case "a":
			if !hasShift {
				return []string{"selectAll"}
			}
		case "z":
			if hasShift {
				return []string{"redo"}
			}
			return []string{"undo"}
		}
		return nil
	}

	if hasCtrl && !hasMeta && !isDarwin {
		switch lowerKey {
		case "v":
			if !hasShift {
				return []string{"paste"}
			}
		case "c":
			if !hasShift {
				return []string{"copy"}
			}
		case "x":
			if !hasShift {
				return []string{"cut"}
			}
		case "a":
			if !hasShift {
				return []string{"selectAll"}
			}
		case "z":
			if hasShift {
				return []string{"redo"}
			}
			return []string{"undo"}
		case "y":
			if !hasShift {
				return []string{"redo"}
			}
		}
	}

	return nil
}

func (s *PageSession) dispatchKeyPress(ctx context.Context, sessionID, rawKey string, modifiers []string) error {
	key, modMask, err := parseKeyChord(rawKey, modifiers)
	if err != nil {
		return err
	}
	spec := resolveKeySpec(key)

	downType := "rawKeyDown"
	text := ""
	if spec.text != "" && (modMask&(1|2|4)) == 0 {
		downType = "keyDown"
		text = spec.text
	}

	downParams := map[string]any{
		"type":      downType,
		"key":       spec.key,
		"modifiers": modMask,
	}
	if spec.code != "" {
		downParams["code"] = spec.code
	}
	if spec.vk > 0 {
		downParams["windowsVirtualKeyCode"] = spec.vk
		downParams["nativeVirtualKeyCode"] = spec.vk
	}
	if text != "" {
		downParams["text"] = text
		downParams["unmodifiedText"] = text
	}
	if cmds := editingCommandsForKey(spec, modMask, runtime.GOOS == "darwin"); len(cmds) > 0 {
		downParams["commands"] = cmds
	}

	if err := s.client.Call(ctx, sessionID, "Input.dispatchKeyEvent", downParams, nil); err != nil {
		return fmt.Errorf("cdp: Input.dispatchKeyEvent (down %q): %w", spec.key, err)
	}

	upParams := map[string]any{
		"type":      "keyUp",
		"key":       spec.key,
		"modifiers": modMask,
	}
	if spec.code != "" {
		upParams["code"] = spec.code
	}
	if spec.vk > 0 {
		upParams["windowsVirtualKeyCode"] = spec.vk
		upParams["nativeVirtualKeyCode"] = spec.vk
	}

	if err := s.client.Call(ctx, sessionID, "Input.dispatchKeyEvent", upParams, nil); err != nil {
		return fmt.Errorf("cdp: Input.dispatchKeyEvent (up %q): %w", spec.key, err)
	}
	return nil
}

// WaitFor polls the page until all specified conditions (Ref, Selector, Text, URLContains, URLRegex)
// are satisfied or the timeout expires.
func (s *PageSession) WaitFor(ctx context.Context, req WaitRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Ref == "" && req.Selector == "" && req.Text == "" && req.URLContains == "" && req.URLRegex == "" {
		return fmt.Errorf("%w: wait requires at least one condition (ref, selector, text, urlContains, or urlRegex)", ErrInvalidAction)
	}

	var urlRE *regexp.Regexp
	if req.URLRegex != "" {
		var err error
		urlRE, err = regexp.Compile(req.URLRegex)
		if err != nil {
			return fmt.Errorf("%w: invalid urlRegex: %v", ErrInvalidAction, err)
		}
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultWaitTimeout
	}
	interval := req.PollInterval
	if interval <= 0 {
		interval = defaultWaitPollInterval
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	matched, err := s.checkWaitConditions(waitCtx, req, urlRE)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return fmt.Errorf("%w: %v", ErrWaitTimeout, err)
		}
		return err
	}
	if matched {
		return nil
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-waitCtx.Done():
			if errors.Is(waitCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
				return fmt.Errorf("%w: %v", ErrWaitTimeout, waitCtx.Err())
			}
			return waitCtx.Err()
		case <-s.client.Done():
			return s.client.Err()
		case <-ticker.C:
			matched, err := s.checkWaitConditions(waitCtx, req, urlRE)
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
					return fmt.Errorf("%w: %v", ErrWaitTimeout, err)
				}
				return err
			}
			if matched {
				return nil
			}
		}
	}
}

func (s *PageSession) checkWaitConditions(ctx context.Context, req WaitRequest, urlRE *regexp.Regexp) (bool, error) {
	if req.Ref != "" {
		refTarget, err := s.refs.Resolve(req.Ref)
		if err != nil {
			if errors.Is(err, ErrStaleRef) || errors.Is(err, ErrInvalidRef) {
				return false, err
			}
			return false, nil
		}
		var resolved struct {
			Object struct {
				ObjectID string `json:"objectId"`
			} `json:"object"`
		}
		if err := s.client.Call(ctx, refTarget.SessionID, "DOM.resolveNode", map[string]any{
			"backendNodeId": refTarget.BackendDOMNodeID,
		}, &resolved); err != nil || resolved.Object.ObjectID == "" {
			return false, nil
		}
	}

	needDOMEval := req.Selector != "" || req.Text != "" || req.URLContains != "" || urlRE != nil
	if !needDOMEval {
		return true, nil
	}

	selJSON, _ := json.Marshal(req.Selector)
	textJSON, _ := json.Marshal(req.Text)
	expr := fmt.Sprintf(`(() => {
		const sel = %s;
		const wantText = %s;
		const url = typeof location !== 'undefined' ? String(location.href || '') : '';
		const selectorOk = sel === '' ? true : (typeof document !== 'undefined' && document.querySelector(sel) !== null);
		const bodyText = (typeof document !== 'undefined' && document.body) ? String(document.body.innerText || '') : '';
		const textOk = wantText === '' ? true : bodyText.includes(wantText);
		return { selectorOk, textOk, url };
	})()`, string(selJSON), string(textJSON))

	var resp struct {
		Result struct {
			Value struct {
				SelectorOK bool   `json:"selectorOk"`
				TextOK     bool   `json:"textOk"`
				URL        string `json:"url"`
			} `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  false,
	}, &resp); err != nil {
		// Transient evaluation errors during navigation keep polling until timeout/cancel.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrClientClosed) {
			return false, err
		}
		return false, nil
	}
	if resp.ExceptionDetails != nil {
		return false, nil
	}

	if !resp.Result.Value.SelectorOK || !resp.Result.Value.TextOK {
		return false, nil
	}
	if req.URLContains != "" && !strings.Contains(resp.Result.Value.URL, req.URLContains) {
		return false, nil
	}
	if urlRE != nil && !urlRE.MatchString(resp.Result.Value.URL) {
		return false, nil
	}
	return true, nil
}

// Evaluate executes expr via Runtime.evaluate with returnByValue: true and enforces
// a strict 64 KB cap on the serialized return value.
func (s *PageSession) Evaluate(ctx context.Context, expr string, awaitPromise bool) (EvalResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(expr) == "" {
		return EvalResult{}, fmt.Errorf("%w: evaluate requires a non-empty expression", ErrInvalidAction)
	}

	var resp struct {
		Result struct {
			Type        string          `json:"type"`
			Subtype     string          `json:"subtype"`
			Description string          `json:"description"`
			Value       json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}

	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
		"awaitPromise":  awaitPromise,
	}, &resp); err != nil {
		return EvalResult{}, fmt.Errorf("cdp: Runtime.evaluate: %w", err)
	}

	if resp.ExceptionDetails != nil {
		msg := resp.ExceptionDetails.Text
		if resp.ExceptionDetails.Exception != nil && resp.ExceptionDetails.Exception.Description != "" {
			msg = resp.ExceptionDetails.Exception.Description
		}
		return EvalResult{}, fmt.Errorf("cdp: evaluate exception: %s", msg)
	}

	if len(resp.Result.Value) > MaxEvaluateReturnBytes {
		return EvalResult{}, fmt.Errorf("%w: got %d bytes", ErrEvalOutputTooLarge, len(resp.Result.Value))
	}

	return EvalResult{
		Value:       append(json.RawMessage(nil), resp.Result.Value...),
		Type:        resp.Result.Type,
		Subtype:     resp.Result.Subtype,
		Description: resp.Result.Description,
	}, nil
}

// Resize configures viewport emulation via Emulation.setDeviceMetricsOverride or clears it on "fill".
func (s *PageSession) Resize(ctx context.Context, req ResizeRequest) error {
	if ctx == nil {
		ctx = context.Background()
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		if req.Preset != "" {
			mode = "preset"
		} else if req.Width > 0 || req.Height > 0 {
			mode = "freeform"
		} else {
			mode = "fill"
		}
	}

	switch mode {
	case "fill":
		if err := s.client.Call(ctx, s.sessionID, "Emulation.clearDeviceMetricsOverride", nil, nil); err != nil {
			return fmt.Errorf("cdp: Emulation.clearDeviceMetricsOverride: %w", err)
		}
		if err := s.applyMobileEmulation(ctx, false); err != nil {
			return err
		}
		return nil

	case "freeform":
		if req.Width <= 0 || req.Height <= 0 {
			return fmt.Errorf("%w: freeform resize requires positive width and height", ErrInvalidAction)
		}
		scale := req.Scale
		if scale <= 0 {
			scale = 1
		}
		mobile := false
		if req.Mobile != nil {
			mobile = *req.Mobile
		}
		return s.applyDeviceMetrics(ctx, req.Width, req.Height, scale, mobile, req.Orientation)

	case "preset":
		preset, ok := LookupDevicePreset(req.Preset)
		if !ok {
			return fmt.Errorf("%w: %q", ErrUnknownPreset, req.Preset)
		}
		w, h := preset.Width, preset.Height
		orientation := strings.ToLower(strings.TrimSpace(req.Orientation))
		switch orientation {
		case "", "portrait":
			if preset.Mobile && w > h {
				w, h = h, w
			}
			orientation = "portrait"
		case "landscape":
			if w < h {
				w, h = h, w
			}
		default:
			return fmt.Errorf("%w: unsupported orientation %q (expected portrait or landscape)", ErrInvalidAction, req.Orientation)
		}
		scale := preset.Scale
		if req.Scale > 0 {
			scale = req.Scale
		}
		mobile := preset.Mobile
		if req.Mobile != nil {
			mobile = *req.Mobile
		}
		return s.applyDeviceMetrics(ctx, w, h, scale, mobile, orientation)

	default:
		return fmt.Errorf("%w: unsupported resize mode %q (expected fill, freeform, or preset)", ErrInvalidAction, req.Mode)
	}
}

func (s *PageSession) applyDeviceMetrics(ctx context.Context, width, height int, scale float64, mobile bool, orientation string) error {
	params := map[string]any{
		"width":             width,
		"height":            height,
		"screenWidth":       width,
		"screenHeight":      height,
		"deviceScaleFactor": scale,
		"mobile":            mobile,
	}
	normOrientation := strings.ToLower(strings.TrimSpace(orientation))
	if normOrientation == "" && mobile {
		if width > height {
			normOrientation = "landscape"
		} else {
			normOrientation = "portrait"
		}
	}
	switch normOrientation {
	case "landscape":
		params["screenOrientation"] = map[string]any{
			"type":  "landscapePrimary",
			"angle": 90,
		}
	case "portrait":
		params["screenOrientation"] = map[string]any{
			"type":  "portraitPrimary",
			"angle": 0,
		}
	}
	if err := s.client.Call(ctx, s.sessionID, "Emulation.setDeviceMetricsOverride", params, nil); err != nil {
		return fmt.Errorf("cdp: Emulation.setDeviceMetricsOverride: %w", err)
	}
	if err := s.applyMobileEmulation(ctx, mobile); err != nil {
		return err
	}
	return nil
}

func (s *PageSession) applyMobileEmulation(ctx context.Context, mobile bool) error {
	if mobile {
		if err := s.client.Call(ctx, s.sessionID, "Emulation.setTouchEmulationEnabled", map[string]any{
			"enabled":        true,
			"maxTouchPoints": 5,
		}, nil); err != nil {
			return fmt.Errorf("cdp: Emulation.setTouchEmulationEnabled: %w", err)
		}
		ua, major, full := buildMobileUserAgent(s.chromiumVersion)
		if err := s.client.Call(ctx, s.sessionID, "Emulation.setUserAgentOverride", map[string]any{
			"userAgent": ua,
			"platform":  "Android",
			"userAgentMetadata": map[string]any{
				"brands": []map[string]any{
					{"brand": "Chromium", "version": major},
					{"brand": "Not:A-Brand", "version": "24"},
					{"brand": "Google Chrome", "version": major},
				},
				"fullVersion":     full,
				"platform":        "Android",
				"platformVersion": "14.0.0",
				"architecture":    "",
				"model":           "Pixel 8",
				"mobile":          true,
			},
		}, nil); err != nil {
			return fmt.Errorf("cdp: Emulation.setUserAgentOverride: %w", err)
		}
		return nil
	}

	if err := s.client.Call(ctx, s.sessionID, "Emulation.setTouchEmulationEnabled", map[string]any{
		"enabled": false,
	}, nil); err != nil {
		return fmt.Errorf("cdp: Emulation.setTouchEmulationEnabled: %w", err)
	}
	if err := s.client.Call(ctx, s.sessionID, "Emulation.setUserAgentOverride", map[string]any{
		"userAgent": "",
	}, nil); err != nil {
		return fmt.Errorf("cdp: Emulation.setUserAgentOverride: %w", err)
	}
	return nil
}

func buildMobileUserAgent(chromiumVersion string) (ua, major, full string) {
	full = strings.TrimSpace(chromiumVersion)
	if full == "" {
		full = defaultMobileChromiumVersion
	}
	major = full
	if dot := strings.IndexByte(full, '.'); dot > 0 {
		major = full[:dot]
	} else {
		full = major + ".0.0.0"
	}
	ua = fmt.Sprintf(
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%s.0.0.0 Mobile Safari/537.36",
		major,
	)
	return ua, major, full
}

// SetAppearance emulates prefers-color-scheme ("light", "dark") or clears the override ("system").
func (s *PageSession) SetAppearance(ctx context.Context, scheme string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	switch strings.ToLower(strings.TrimSpace(scheme)) {
	case "light":
		return s.client.Call(ctx, s.sessionID, "Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{
				{"name": "prefers-color-scheme", "value": "light"},
			},
		}, nil)
	case "dark":
		return s.client.Call(ctx, s.sessionID, "Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{
				{"name": "prefers-color-scheme", "value": "dark"},
			},
		}, nil)
	case "system", "":
		return s.client.Call(ctx, s.sessionID, "Emulation.setEmulatedMedia", map[string]any{
			"features": []map[string]string{},
		}, nil)
	default:
		return fmt.Errorf("%w: unsupported appearance scheme %q (expected light, dark, or system)", ErrInvalidAction, scheme)
	}
}

// HandleDialog accepts or dismisses an open JavaScript dialog via Page.handleJavaScriptDialog.
// HTTP authentication challenges are marked human-only and rejected with ErrHumanOnlyDialog.
func (s *PageSession) HandleDialog(ctx context.Context, accept bool, promptText string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	dlg := s.OpenDialog()
	if dlg != nil && (dlg.HumanOnly || dlg.Type == "httpAuth") {
		return ErrHumanOnlyDialog
	}

	params := map[string]any{
		"accept": accept,
	}
	if promptText != "" || (dlg != nil && dlg.Type == "prompt") {
		params["promptText"] = promptText
	}

	if err := s.client.Call(ctx, s.sessionID, "Page.handleJavaScriptDialog", params, nil); err != nil {
		return fmt.Errorf("cdp: Page.handleJavaScriptDialog: %w", err)
	}

	s.mu.Lock()
	if s.dialog != nil && !s.dialog.HumanOnly {
		s.dialog = nil
	}
	s.mu.Unlock()
	return nil
}
