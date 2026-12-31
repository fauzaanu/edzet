package cdp

import (
	"context"
	"encoding/json"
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

// EnsureOverlay enables Page & Runtime domains (if not already enabled),
// registers the persistent __edzetAnnotationEvent CDP binding once, installs
// overlay.js on future document loads via Page.addScriptToEvaluateOnNewDocument
// once, and ensures overlay.js is present in the live document without
// re-sending the 74 KB script on every call.
func (s *PageSession) EnsureOverlay(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.overlayMu.Lock()
	defer s.overlayMu.Unlock()

	navGen := s.docNavGen.Load()
	if s.overlayBindingOn && s.overlayDocScript && s.overlayLiveInjected && s.overlayLoadedGen == navGen {
		return nil
	}

	s.domainMu.Lock()
	needPage := !s.pageEnabled
	needRuntime := !s.runtimeEnabled
	s.domainMu.Unlock()

	if needPage {
		if err := s.client.Call(ctx, s.sessionID, "Page.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Page.enable for overlay: %w", err)
		}
		s.domainMu.Lock()
		s.pageEnabled = true
		s.domainMu.Unlock()
	}
	if needRuntime {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Runtime.enable for overlay: %w", err)
		}
		s.domainMu.Lock()
		s.runtimeEnabled = true
		s.domainMu.Unlock()
	}

	if !s.overlayBindingOn {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.addBinding", map[string]any{
			"name": annotations.BindingName,
		}, nil); err != nil {
			return fmt.Errorf("cdp: Runtime.addBinding(%s): %w", annotations.BindingName, err)
		}
		s.overlayBindingOn = true
	}

	var script string
	if !s.overlayDocScript {
		script = annotations.OverlayScript()
		var addResp struct {
			Identifier string `json:"identifier"`
		}
		if err := s.client.Call(ctx, s.sessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
			"source": script,
		}, &addResp); err != nil {
			return fmt.Errorf("cdp: Page.addScriptToEvaluateOnNewDocument(overlay): %w", err)
		}
		s.overlayDocScript = true
		s.overlayScriptID = strings.TrimSpace(addResp.Identifier)
	}

	// On subsequent navigations after addScriptToEvaluateOnNewDocument is
	// installed, Chromium already executes overlay.js on document creation.
	// Probe with a tiny boolean expression before paying to re-send 74 KB.
	if s.overlayLiveInjected {
		if present, err := s.probeOverlayPresent(ctx); err == nil && present {
			s.overlayLoadedGen = navGen
			return nil
		}
	}

	if script == "" {
		script = annotations.OverlayScript()
	}
	if err := s.evalOverlayCommand(ctx, script); err != nil {
		return fmt.Errorf("cdp: inject live overlay script: %w", err)
	}
	s.overlayLiveInjected = true
	s.overlayLoadedGen = navGen
	return nil
}

const overlayProbeExpr = `Boolean(window.__edzetOverlay && window.__edzetOverlay.__initialized)`

func (s *PageSession) probeOverlayPresent(ctx context.Context) (bool, error) {
	var resp struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := s.client.Call(ctx, s.sessionID, "Runtime.evaluate", map[string]any{
		"expression":    overlayProbeExpr,
		"returnByValue": true,
		"silent":        true,
	}, &resp); err != nil {
		return false, err
	}
	if resp.ExceptionDetails != nil {
		return false, nil
	}
	return resp.Result.Value, nil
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

// SyncOverlayNavigationState ensures the overlay is present and applies
// cosmetic CSS and optional pin visibility in a single Runtime.evaluate RPC.
func (s *PageSession) SyncOverlayNavigationState(ctx context.Context, applyCosmetic bool, css string, hidePins bool) error {
	if err := s.EnsureOverlay(ctx); err != nil {
		return err
	}
	var parts []string
	if applyCosmetic {
		expr, err := annotations.BuildSetCosmeticCSSJS(css)
		if err != nil {
			return err
		}
		parts = append(parts, expr)
	}
	if hidePins {
		parts = append(parts, annotations.BuildSetPinsVisibleJS(false))
	}
	if len(parts) == 0 {
		return nil
	}
	return s.evalOverlayCommand(ctx, strings.Join(parts, ";"))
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

// EnsurePageDiagnostics enables Page, Runtime, and best-effort Media domains,
// registers the diagnostic CDP binding once, installs script on new documents
// once, and evaluates script in the current document if not yet installed.
func (s *PageSession) EnsurePageDiagnostics(ctx context.Context, bindingName, script string) error {
	if ctx == nil {
		ctx = context.Background()
	}

	s.overlayMu.Lock()
	defer s.overlayMu.Unlock()

	navGen := s.docNavGen.Load()
	if s.diagBindingOn && s.diagDocScript && s.diagLiveInjected && s.diagLoadedGen == navGen {
		return nil
	}

	s.domainMu.Lock()
	needPage := !s.pageEnabled
	needRuntime := !s.runtimeEnabled
	needMedia := !s.mediaEnabled
	s.domainMu.Unlock()

	if needPage {
		if err := s.client.Call(ctx, s.sessionID, "Page.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Page.enable for diagnostics: %w", err)
		}
		s.domainMu.Lock()
		s.pageEnabled = true
		s.domainMu.Unlock()
	}
	if needRuntime {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.enable", nil, nil); err != nil {
			return fmt.Errorf("cdp: enable Runtime.enable for diagnostics: %w", err)
		}
		s.domainMu.Lock()
		s.runtimeEnabled = true
		s.domainMu.Unlock()
	}
	if needMedia {
		_ = s.client.Call(ctx, s.sessionID, "Media.enable", nil, nil)
		s.domainMu.Lock()
		s.mediaEnabled = true
		s.domainMu.Unlock()
	}

	if !s.diagBindingOn && strings.TrimSpace(bindingName) != "" {
		if err := s.client.Call(ctx, s.sessionID, "Runtime.addBinding", map[string]any{
			"name": bindingName,
		}, nil); err != nil {
			return fmt.Errorf("cdp: Runtime.addBinding(%s): %w", bindingName, err)
		}
		s.diagBindingOn = true
		s.diagBindingName = strings.TrimSpace(bindingName)
	}

	if !s.diagDocScript && strings.TrimSpace(script) != "" {
		var addResp struct {
			Identifier string `json:"identifier"`
		}
		if err := s.client.Call(ctx, s.sessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
			"source": script,
		}, &addResp); err != nil {
			return fmt.Errorf("cdp: Page.addScriptToEvaluateOnNewDocument(diagnostics): %w", err)
		}
		s.diagDocScript = true
		s.diagScriptID = strings.TrimSpace(addResp.Identifier)
	}

	if strings.TrimSpace(script) != "" {
		if err := s.evalOverlayCommand(ctx, script); err != nil {
			return fmt.Errorf("cdp: inject live diagnostics script: %w", err)
		}
		s.diagLiveInjected = true
		s.diagLoadedGen = navGen
	}
	return nil
}

// CleanupInjectedScripts best-effort removes any scripts registered via
// Page.addScriptToEvaluateOnNewDocument and any Runtime bindings installed by
// EnsureOverlay or EnsurePageDiagnostics prior to detaching the debugger.
func (s *PageSession) CleanupInjectedScripts(ctx context.Context) {
	if s == nil || s.client == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.overlayMu.Lock()
	overlayScriptID := s.overlayScriptID
	diagScriptID := s.diagScriptID
	removeOverlayBinding := s.overlayBindingOn
	diagBindingName := ""
	if s.diagBindingOn {
		diagBindingName = s.diagBindingName
	}
	s.overlayScriptID = ""
	s.overlayDocScript = false
	s.overlayBindingOn = false
	s.overlayLiveInjected = false
	s.diagScriptID = ""
	s.diagDocScript = false
	s.diagBindingOn = false
	s.diagBindingName = ""
	s.diagLiveInjected = false
	s.overlayMu.Unlock()

	if overlayScriptID != "" {
		_ = s.client.Call(ctx, s.sessionID, "Page.removeScriptToEvaluateOnNewDocument", map[string]any{
			"identifier": overlayScriptID,
		}, nil)
	}
	if diagScriptID != "" {
		_ = s.client.Call(ctx, s.sessionID, "Page.removeScriptToEvaluateOnNewDocument", map[string]any{
			"identifier": diagScriptID,
		}, nil)
	}
	if removeOverlayBinding {
		_ = s.client.Call(ctx, s.sessionID, "Runtime.removeBinding", map[string]any{
			"name": annotations.BindingName,
		}, nil)
	}
	if diagBindingName != "" {
		_ = s.client.Call(ctx, s.sessionID, "Runtime.removeBinding", map[string]any{
			"name": diagBindingName,
		}, nil)
	}
}

// CheckDirtyForm evaluates a read-only dirty-form probe script in the main
// document and returns the resulting booleans and modified field count.
func (s *PageSession) CheckDirtyForm(ctx context.Context, script string) (dirty bool, fieldCount int, hasBeforeUnload bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out struct {
		Dirty           bool `json:"dirty"`
		FieldCount      int  `json:"fieldCount"`
		HasBeforeUnload bool `json:"hasBeforeUnload"`
	}
	if evalErr := s.evalJSONResult(ctx, script, &out); evalErr != nil {
		return false, 0, false, evalErr
	}
	return out.Dirty, out.FieldCount, out.HasBeforeUnload, nil
}

// CheckMediaHealth evaluates a read-only media-health script in the main
// document to verify whether any visible video/audio element is playing or ready.
func (s *PageSession) CheckMediaHealth(ctx context.Context, script string) (playingCount, readyCount int, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var out struct {
		PlayingCount int `json:"playingCount"`
		ReadyCount   int `json:"readyCount"`
	}
	if evalErr := s.evalJSONResult(ctx, script, &out); evalErr != nil {
		return 0, 0, evalErr
	}
	return out.PlayingCount, out.ReadyCount, nil
}

func (s *PageSession) evalJSONResult(ctx context.Context, expr string, dst any) error {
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
		"returnByValue": true,
		"silent":        true,
	}, &resp); err != nil {
		return err
	}
	if resp.ExceptionDetails != nil {
		return fmt.Errorf("cdp: evaluation exception: %s", RedactSensitive(resp.ExceptionDetails.Text))
	}
	if len(resp.Result.Value) == 0 || string(resp.Result.Value) == "null" {
		return nil
	}
	return json.Unmarshal(resp.Result.Value, dst)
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
