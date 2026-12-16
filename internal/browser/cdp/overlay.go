package cdp

import (
	"context"
	"fmt"
	"strings"

	"edzet/internal/browser/annotations"
)

// Cookie represents a browser cookie returned by CDP Network.getCookies.
type Cookie struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain,omitempty"`
	Path     string `json:"path,omitempty"`
	Secure   bool   `json:"secure,omitempty"`
	HTTPOnly bool   `json:"httpOnly,omitempty"`
}

// OnAnnotationEvent registers fn to receive parsed Shadow DOM annotation
// overlay events sent over CDP Runtime.bindingCalled for annotations.BindingName.
// Malformed event payloads are ignored cleanly.
func (s *PageSession) OnAnnotationEvent(fn func(annotations.OverlayEvent)) func() {
	if fn == nil {
		return func() {}
	}
	return s.OnBindingCalled(annotations.BindingName, func(payload string) {
		ev, err := annotations.ParseOverlayEvent(payload)
		if err != nil {
			return
		}
		fn(ev)
	})
}

// EnsureOverlay enables Page & Runtime domains, registers the persistent
// __edzetAnnotationEvent CDP binding, installs overlay.js on future document
// loads via Page.addScriptToEvaluateOnNewDocument, and evaluates overlay.js
// once in the live document (idempotent).
func (s *PageSession) EnsureOverlay(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.overlayMu.Lock()
	defer s.overlayMu.Unlock()

	if err := s.client.Call(ctx, s.sessionID, "Page.enable", nil, nil); err != nil {
		return fmt.Errorf("cdp: enable Page.enable for overlay: %w", err)
	}
	if err := s.client.Call(ctx, s.sessionID, "Runtime.enable", nil, nil); err != nil {
		return fmt.Errorf("cdp: enable Runtime.enable for overlay: %w", err)
	}

	if !s.overlayBindingOn {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.addBinding", map[string]any{
			"name": annotations.BindingName,
		}, nil); err != nil {
			return fmt.Errorf("cdp: Runtime.addBinding(%s): %w", annotations.BindingName, err)
		}
		s.overlayBindingOn = true
	}

	script := annotations.OverlayScript()
	if !s.overlayDocScript {
		if err := s.client.Call(ctx, s.sessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
			"source": script,
		}, nil); err != nil {
			return fmt.Errorf("cdp: Page.addScriptToEvaluateOnNewDocument(overlay): %w", err)
		}
		s.overlayDocScript = true
	}

	if err := s.evalOverlayCommand(ctx, script); err != nil {
		return fmt.Errorf("cdp: inject live overlay script: %w", err)
	}
	return nil
}

// SyncAnnotations reconciles the live page overlay's annotations, visibility,
// and active trail node ID.
func (s *PageSession) SyncAnnotations(ctx context.Context, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	expr, err := annotations.BuildSetAnnotationsJS(anns, visible, activeNodeID)
	if err != nil {
		return err
	}
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, expr)
}

// StartPinMode activates one-shot crosshair pin mode in the page overlay.
// If repinAnnotationID is non-empty, clicking an element emits a repin event
// for that annotation ID.
func (s *PageSession) StartPinMode(ctx context.Context, repinAnnotationID string) error {
	expr, err := annotations.BuildStartPinModeJS(repinAnnotationID)
	if err != nil {
		return err
	}
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, expr)
}

// CancelPinMode exits crosshair pin mode in the page overlay cleanly.
func (s *PageSession) CancelPinMode(ctx context.Context) error {
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, annotations.BuildCancelPinModeJS())
}

// AddNoteAtPoint opens the inline note composer anchored to the deepest DOM
// element at viewport DIP coordinates (x, y).
func (s *PageSession) AddNoteAtPoint(ctx context.Context, x, y float64) error {
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, annotations.BuildAddNoteAtPointJS(x, y))
}

// FocusAnnotation scrolls to, pulses, and opens the popover for annotationID.
func (s *PageSession) FocusAnnotation(ctx context.Context, annotationID string) error {
	expr, err := annotations.BuildFocusAnnotationJS(annotationID)
	if err != nil {
		return err
	}
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, expr)
}

// SetPinsVisible toggles pin visibility on the page (quiet view).
func (s *PageSession) SetPinsVisible(ctx context.Context, visible bool) error {
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, annotations.BuildSetPinsVisibleJS(visible))
}

// SyncCosmeticCSS injects or clears the domain-scoped ad-blocker cosmetic
// hiding stylesheet via the overlay helper.
func (s *PageSession) SyncCosmeticCSS(ctx context.Context, css string) error {
	expr, err := annotations.BuildSetCosmeticCSSJS(css)
	if err != nil {
		return err
	}
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	return s.evalOverlayCommand(ctx, expr)
}

// CaptureViewportPreview grabs a fast viewport-only JPEG preview data URL via
// CDP Page.captureScreenshot so Edzet can show the live page frame behind
// global desktop modals without pausing or blanking the viewport.
func (s *PageSession) CaptureViewportPreview(ctx context.Context) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var shotResp struct {
		Data string `json:"data"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Page.captureScreenshot", map[string]any{
		"format":  "jpeg",
		"quality": 75,
	}, &shotResp); err != nil {
		return "", fmt.Errorf("cdp: Page.captureScreenshot preview: %w", err)
	}
	if shotResp.Data == "" {
		return "", nil
	}
	return "data:image/jpeg;base64," + shotResp.Data, nil
}

// GetCookies retrieves browser cookies matching targetURL via CDP
// Network.getCookies so streaming asset downloads can reuse live authenticated
// sessions without persisting credentials.
func (s *PageSession) GetCookies(ctx context.Context, targetURL string) ([]Cookie, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	params := map[string]any{}
	if trimmed := strings.TrimSpace(targetURL); trimmed != "" {
		params["urls"] = []string{trimmed}
	}
	var resp struct {
		Cookies []Cookie `json:"cookies"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Network.getCookies", params, &resp); err != nil {
		return nil, fmt.Errorf("cdp: Network.getCookies: %w", err)
	}
	return resp.Cookies, nil
}

func (s *PageSession) evalOverlayCommand(ctx context.Context, expr string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var resp struct {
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
		"silent":        true,
	}, &resp); err != nil {
		return err
	}
	if resp.ExceptionDetails != nil {
		msg := resp.ExceptionDetails.Text
		if resp.ExceptionDetails.Exception != nil && resp.ExceptionDetails.Exception.Description != "" {
			msg = resp.ExceptionDetails.Exception.Description
		}
		if msg == "" {
			msg = "overlay evaluation exception"
		}
		return fmt.Errorf("cdp: overlay evaluation failed: %s", RedactSensitive(msg))
	}
	return nil
}
