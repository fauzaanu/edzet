package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser/annotations"
	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

// Compile-time checks that *CDPBridge implements CDPProvider and optional
// diagnostics / dirty-form interfaces.
var (
	_ CDPProvider            = (*CDPBridge)(nil)
	_ CDPDiagnosticsProvider = (*CDPBridge)(nil)
	_ CDPDirtyFormProvider   = (*CDPBridge)(nil)
	_ CDPScreenshotProvider  = (*CDPBridge)(nil)
	_ CDPDetachableProvider  = (*CDPBridge)(nil)
)

const defaultCDPMediaErrorDebounce = 1500 * time.Millisecond

// TransportFactory dials or constructs a CDP Transport for a tab's DevTools
// endpoint. Production uses cdp.DialWebSocket; tests can inject an in-memory
// cdp.ChannelTransport factory.
type TransportFactory func(ctx context.Context, endpoint string) (cdp.Transport, error)

type tabCDPSession struct {
	endpoint string
	client   *cdp.Client
	session  *cdp.PageSession

	mediaMu    sync.Mutex
	mediaTimer *time.Timer
	pendingEv  *DiagnosticEvent
	closed     bool
}

func (t *tabCDPSession) alive() bool {
	if t == nil || t.client == nil {
		return false
	}
	select {
	case <-t.client.Done():
		return false
	default:
		return true
	}
}

func (t *tabCDPSession) close() error {
	if t == nil {
		return nil
	}
	t.mediaMu.Lock()
	t.closed = true
	if t.mediaTimer != nil {
		t.mediaTimer.Stop()
		t.mediaTimer = nil
	}
	t.pendingEv = nil
	t.mediaMu.Unlock()

	var firstErr error
	if t.session != nil {
		if err := t.session.Close(); err != nil {
			firstErr = err
		}
	}
	if t.client != nil {
		if err := t.client.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// CDPBridge adapts Edzet's pure-Go internal/browser/cdp client and PageSession
// to browser.CDPProvider, connecting lazily per tab on first automation or
// overlay call.
type CDPBridge struct {
	endpointFn       func(tabID string) (string, error)
	transportFactory TransportFactory

	mu                 sync.Mutex
	closed             bool
	sessions           map[string]*tabCDPSession
	onAnnotation       func(tabID string, ev annotations.OverlayEvent)
	onDiagnostic       func(tabID string, ev DiagnosticEvent)
	mediaErrorDebounce time.Duration
}

// NewCDPBridge constructs a CDPProvider that lazily connects to each tab's
// loopback DevTools WebSocket endpoint using cdp.DialWebSocket.
func NewCDPBridge(endpointFn func(tabID string) (string, error)) CDPProvider {
	return NewCDPBridgeWithTransport(endpointFn, cdp.DialWebSocket)
}

// NewCDPBridgeWithTransport constructs a *CDPBridge with a custom transport
// factory (primarily for deterministic unit tests).
func NewCDPBridgeWithTransport(endpointFn func(tabID string) (string, error), factory TransportFactory) *CDPBridge {
	if factory == nil {
		factory = cdp.DialWebSocket
	}
	return &CDPBridge{
		endpointFn:         endpointFn,
		transportFactory:   factory,
		sessions:           make(map[string]*tabCDPSession),
		mediaErrorDebounce: defaultCDPMediaErrorDebounce,
	}
}

// SetAnnotationHandler registers a callback invoked whenever any connected
// tab's Shadow DOM annotation overlay sends an event over Runtime.bindingCalled.
func (b *CDPBridge) SetAnnotationHandler(fn func(tabID string, ev annotations.OverlayEvent)) {
	b.mu.Lock()
	b.onAnnotation = fn
	b.mu.Unlock()
}

// SetDiagnosticHandler registers a callback invoked whenever any connected
// tab emits a sanitized page or CDP Media pipeline diagnostic event.
func (b *CDPBridge) SetDiagnosticHandler(fn func(tabID string, ev DiagnosticEvent)) {
	b.mu.Lock()
	b.onDiagnostic = fn
	b.mu.Unlock()
}

func (b *CDPBridge) dispatchAnnotationEvent(tabID string, ev annotations.OverlayEvent) {
	b.mu.Lock()
	cb := b.onAnnotation
	b.mu.Unlock()
	if cb != nil {
		cb(tabID, ev)
	}
}

func (b *CDPBridge) dispatchDiagnosticEvent(tabID string, ev DiagnosticEvent) {
	b.mu.Lock()
	cb := b.onDiagnostic
	b.mu.Unlock()
	if cb != nil {
		cb(tabID, SanitizeDiagnosticEvent(ev))
	}
}

func (b *CDPBridge) currentMediaErrorDebounce() time.Duration {
	b.mu.Lock()
	d := b.mediaErrorDebounce
	b.mu.Unlock()
	if d <= 0 {
		return defaultCDPMediaErrorDebounce
	}
	return d
}

func (b *CDPBridge) resolveEndpoint(endpoint, tabID string) (string, error) {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed != "" {
		return trimmed, nil
	}
	if b.endpointFn == nil {
		return "", NewError(model.ErrUnavailable, fmt.Sprintf("DevTools endpoint is not available for tab %q", tabID))
	}
	resolved, err := b.endpointFn(tabID)
	if err != nil {
		return "", err
	}
	resolved = strings.TrimSpace(resolved)
	if resolved == "" {
		return "", NewError(model.ErrUnavailable, fmt.Sprintf("DevTools endpoint is not available for tab %q", tabID))
	}
	return resolved, nil
}

func (b *CDPBridge) getOrConnect(ctx context.Context, endpoint, tabID string) (*cdp.PageSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	resolved, err := b.resolveEndpoint(endpoint, tabID)
	if err != nil {
		return nil, err
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, NewError(model.ErrUnavailable, "CDP bridge is closed")
	}
	existing := b.sessions[tabID]
	if existing != nil && existing.endpoint == resolved && existing.alive() {
		sess := existing.session
		b.mu.Unlock()
		return sess, nil
	}
	var stale *tabCDPSession
	if existing != nil {
		stale = existing
		delete(b.sessions, tabID)
	}
	b.mu.Unlock()

	if stale != nil {
		_ = stale.close()
	}

	transport, err := b.transportFactory(ctx, resolved)
	if err != nil {
		return nil, mapCDPError(err)
	}
	client := cdp.NewClient(transport)
	sess := cdp.NewPageSession(
		client,
		"",
		cdp.WithRefNamespace(refNamespaceForTab(tabID)),
		cdp.WithChromiumVersion(DefaultChromiumVersion),
	)
	entry := &tabCDPSession{
		endpoint: resolved,
		client:   client,
		session:  sess,
	}

	sess.OnAnnotationEvent(func(ev annotations.OverlayEvent) {
		b.dispatchAnnotationEvent(tabID, ev)
	})
	sess.OnBindingCalled(DiagnosticBindingName, func(payload string) {
		if ev, ok := ParseDiagnosticPayload(payload); ok {
			b.dispatchDiagnosticEvent(tabID, ev)
		}
	})
	sess.OnMediaPlayerError(func(me cdp.MediaPlayerError) {
		ev, ok := DiagnosticFromCDPMediaErrors(me.ErrorType, me.Code, me.StackFiles, me.Summary)
		if !ok {
			return
		}
		b.scheduleCDPMediaDiagnostic(tabID, entry, ev)
	})
	if err := sess.InitBase(ctx); err != nil {
		_ = entry.close()
		return nil, mapCDPError(err)
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		_ = entry.close()
		return nil, NewError(model.ErrUnavailable, "CDP bridge is closed")
	}
	if winner := b.sessions[tabID]; winner != nil && winner.endpoint == resolved && winner.alive() {
		winnerSess := winner.session
		b.mu.Unlock()
		_ = entry.close()
		return winnerSess, nil
	}
	var replaced *tabCDPSession
	if prev := b.sessions[tabID]; prev != nil {
		replaced = prev
	}
	b.sessions[tabID] = entry
	b.mu.Unlock()

	if replaced != nil {
		_ = replaced.close()
	}
	return sess, nil
}

// Snapshot captures the tab's structured accessibility tree, generation-scoped
// aria-refs, and optional visible page text via CDP.
func (b *CDPBridge) Snapshot(ctx context.Context, endpoint, tabID string, opts SnapshotOptions) (SnapshotResult, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return SnapshotResult{}, err
	}
	if err := sess.EnsureAgentDomains(ctx); err != nil {
		return SnapshotResult{}, mapCDPError(err)
	}

	cdpOpts := cdp.SnapshotOptions{
		MaxNodes: opts.MaxNodes,
	}
	if opts.IncludeText {
		cdpOpts.MaxTextBytes = cdp.MaxVisibleTextBytes
	}

	raw, err := sess.Snapshot(ctx, cdpOpts)
	if err != nil {
		return SnapshotResult{}, mapCDPError(err)
	}

	nodes := convertAXNodes(raw.Tree, opts.InteractiveOnly, opts.MaxDepth, 1)
	res := SnapshotResult{
		TabID:       tabID,
		URL:         raw.URL,
		Title:       raw.Title,
		ContentType: raw.ContentType,
		IsPDF:       raw.IsPDF,
		PDFURL:      raw.PDFURL,
		Epoch:       raw.Generation,
		Nodes:       nodes,
		Truncated:   raw.Truncated,
		CapturedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	if opts.IncludeText {
		res.Text = raw.Text
	}
	return res, nil
}

// Act maps a browser.ActionRequest to cdp.PageSession.Act and optionally
// presses Enter when Submit is set on a "type" action.
func (b *CDPBridge) Act(ctx context.Context, endpoint, tabID string, req ActionRequest) (ActionResult, error) {
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "upload" {
		return ActionResult{}, NewError(model.ErrUnauthorized, "file uploads must be performed directly by the user in the browser")
	}

	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return ActionResult{}, err
	}
	if err := sess.EnsureAgentDomains(ctx); err != nil {
		return ActionResult{}, mapCDPError(err)
	}

	actCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutMs > 0 {
		actCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMs)*time.Millisecond)
		defer cancel()
	}

	cdpReq := cdp.ActionRequest{
		Action:     action,
		Ref:        req.Ref,
		Selector:   req.Selector,
		X:          req.X,
		Y:          req.Y,
		ToRef:      req.ToRef,
		ToSelector: req.ToSelector,
		ToX:        req.ToX,
		ToY:        req.ToY,
		Button:     req.Button,
		Text:       req.Text,
		Value:      req.Value,
		Key:        req.Key,
		Modifiers:  req.Modifiers,
		DeltaX:     req.DeltaX,
		DeltaY:     req.DeltaY,
	}
	if action == "select" && cdpReq.Value == "" && len(req.Values) > 0 {
		cdpReq.Value = req.Values[0]
	}

	res, err := sess.Act(actCtx, cdpReq)
	if err != nil {
		return ActionResult{}, mapCDPError(err)
	}

	if req.Submit && action == "type" {
		if _, err := sess.Act(actCtx, cdp.ActionRequest{
			Action: "press",
			Key:    "Enter",
		}); err != nil {
			return ActionResult{}, mapCDPError(err)
		}
	}

	return ActionResult{
		OK:      true,
		Epoch:   sess.RefStore().Generation(),
		Message: res.Detail,
	}, nil
}

// WaitFor maps a browser.WaitRequest to cdp.PageSession.WaitFor.
func (b *CDPBridge) WaitFor(ctx context.Context, endpoint, tabID string, req WaitRequest) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.EnsureAgentDomains(ctx); err != nil {
		return mapCDPError(err)
	}

	cdpReq := cdp.WaitRequest{
		Ref:      req.Ref,
		Selector: req.Selector,
		Text:     req.Text,
	}
	if req.URLPattern != "" {
		cond := strings.ToLower(strings.TrimSpace(req.Condition))
		if strings.Contains(cond, "regex") {
			cdpReq.URLRegex = req.URLPattern
		} else {
			cdpReq.URLContains = req.URLPattern
		}
	}
	if req.TimeoutMs > 0 {
		cdpReq.Timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	if err := sess.WaitFor(ctx, cdpReq); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// Evaluate executes a bounded JavaScript expression in the tab via CDP.
func (b *CDPBridge) Evaluate(ctx context.Context, endpoint, tabID string, req EvalRequest) (EvalResult, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return EvalResult{}, err
	}
	if err := sess.EnsureAgentDomains(ctx); err != nil {
		return EvalResult{}, mapCDPError(err)
	}

	evalCtx := ctx
	var cancel context.CancelFunc
	if req.TimeoutMs > 0 {
		evalCtx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMs)*time.Millisecond)
		defer cancel()
	}

	raw, err := sess.Evaluate(evalCtx, req.Expression, req.AwaitPromise)
	if err != nil {
		if errors.Is(err, cdp.ErrEvalOutputTooLarge) {
			return EvalResult{
				Truncated: true,
				Exception: RedactError(err),
			}, NewError(model.ErrValidation, RedactError(err))
		}
		return EvalResult{
			Exception: RedactError(err),
		}, mapCDPError(err)
	}

	var decoded any
	if len(raw.Value) > 0 && string(raw.Value) != "null" {
		if err := json.Unmarshal(raw.Value, &decoded); err != nil {
			decoded = string(raw.Value)
		}
	}
	return EvalResult{
		Value: decoded,
		Type:  raw.Type,
	}, nil
}

// HandleDialog accepts or dismisses an open JavaScript dialog on tabID.
// Human-only HTTP authentication challenges are rejected with ErrUnauthorized.
func (b *CDPBridge) HandleDialog(ctx context.Context, endpoint, tabID string, accept bool, promptText string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.HandleDialog(ctx, accept, promptText); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// Resize applies responsive or emulated viewport metrics via CDP Emulation.
func (b *CDPBridge) Resize(ctx context.Context, endpoint, tabID string, viewport ViewportSetting) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	preset := strings.ToLower(strings.TrimSpace(viewport.Preset))
	var req cdp.ResizeRequest
	switch {
	case preset == "responsive" || (preset == "" && viewport.Width == 0 && viewport.Height == 0):
		req = cdp.ResizeRequest{Mode: "fill"}
	case viewport.Width > 0 && viewport.Height > 0:
		mobile := viewport.Mobile
		req = cdp.ResizeRequest{
			Mode:   "freeform",
			Width:  viewport.Width,
			Height: viewport.Height,
			Scale:  viewport.DeviceScaleFactor,
			Mobile: &mobile,
		}
	default:
		req = cdp.ResizeRequest{
			Mode:   "preset",
			Preset: preset,
			Scale:  viewport.DeviceScaleFactor,
		}
		if viewport.Mobile {
			mobile := true
			req.Mobile = &mobile
		}
	}
	if err := sess.Resize(ctx, req); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// SetAppearance emulates prefers-color-scheme on tabID via CDP Emulation.
func (b *CDPBridge) SetAppearance(ctx context.Context, endpoint, tabID string, appearance Appearance) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.SetAppearance(ctx, string(appearance)); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// EnsureOverlay installs the persistent __edzetAnnotationEvent binding and
// Shadow DOM annotation overlay on tabID (idempotent).
func (b *CDPBridge) EnsureOverlay(ctx context.Context, endpoint, tabID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.EnsureOverlay(ctx); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// SyncAnnotations reconciles the page overlay annotations for tabID.
func (b *CDPBridge) SyncAnnotations(ctx context.Context, endpoint, tabID string, anns []annotations.OverlayAnnotation, visible bool, activeNodeID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.SyncAnnotations(ctx, anns, visible, activeNodeID); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// StartPinMode enters one-shot crosshair pin mode on tabID.
func (b *CDPBridge) StartPinMode(ctx context.Context, endpoint, tabID, repinAnnotationID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.StartPinMode(ctx, repinAnnotationID); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// CancelPinMode exits crosshair pin mode on tabID.
func (b *CDPBridge) CancelPinMode(ctx context.Context, endpoint, tabID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.CancelPinMode(ctx); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// AddNoteAtPoint opens the inline note composer at viewport DIP coordinates (x, y) on tabID.
func (b *CDPBridge) AddNoteAtPoint(ctx context.Context, endpoint, tabID string, x, y float64) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.AddNoteAtPoint(ctx, x, y); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// FocusAnnotation scrolls to, pulses, and opens the popover for annotationID on tabID.
func (b *CDPBridge) FocusAnnotation(ctx context.Context, endpoint, tabID, annotationID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.FocusAnnotation(ctx, annotationID); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// SetPinsVisible toggles annotation pin visibility (quiet view) on tabID.
func (b *CDPBridge) SetPinsVisible(ctx context.Context, endpoint, tabID string, visible bool) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.SetPinsVisible(ctx, visible); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// SyncCosmeticCSS injects or clears the domain-scoped ad-blocker cosmetic CSS on tabID.
func (b *CDPBridge) SyncCosmeticCSS(ctx context.Context, endpoint, tabID, css string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.SyncCosmeticCSS(ctx, css); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// EnsureDiagnostics enables Network/Log/Media diagnostics domains, installs
// the persistent __edzetDiagnosticEvent CDP binding, and injects diagnostics.js
// on tabID on demand.
func (b *CDPBridge) EnsureDiagnostics(ctx context.Context, endpoint, tabID string) error {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return err
	}
	if err := sess.EnsureDiagnostics(ctx); err != nil {
		return mapCDPError(err)
	}
	if err := sess.EnsurePageDiagnostics(ctx, DiagnosticBindingName, DiagnosticsScript()); err != nil {
		return mapCDPError(err)
	}
	return nil
}

// CheckDirtyForm evaluates a read-only form dirty-state check on tabID via CDP
// without reading or returning any field values.
func (b *CDPBridge) CheckDirtyForm(ctx context.Context, endpoint, tabID string) (DirtyFormState, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return DirtyFormState{}, err
	}
	dirty, count, hasBeforeUnload, err := sess.CheckDirtyForm(ctx, DirtyFormCheckScript())
	if err != nil {
		return DirtyFormState{}, mapCDPError(err)
	}
	return DirtyFormState{
		Dirty:           dirty,
		FieldCount:      count,
		HasBeforeUnload: hasBeforeUnload,
	}, nil
}

func (b *CDPBridge) scheduleCDPMediaDiagnostic(tabID string, entry *tabCDPSession, ev DiagnosticEvent) {
	if entry == nil {
		return
	}
	delay := b.currentMediaErrorDebounce()
	entry.mediaMu.Lock()
	if entry.closed {
		entry.mediaMu.Unlock()
		return
	}
	evCopy := ev
	entry.pendingEv = &evCopy
	if entry.mediaTimer != nil {
		entry.mediaMu.Unlock()
		return
	}
	entry.mediaTimer = time.AfterFunc(delay, func() {
		entry.mediaMu.Lock()
		entry.mediaTimer = nil
		pending := entry.pendingEv
		entry.pendingEv = nil
		closed := entry.closed
		entry.mediaMu.Unlock()
		if closed || pending == nil || !entry.alive() {
			return
		}
		// False-positive guard: verify no visible <video> recovered via a
		// royalty-free fallback (e.g. VP9/AV1) before reporting.
		checkCtx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		playing, ready, err := entry.session.CheckMediaHealth(checkCtx, MediaHealthCheckScript())
		if err == nil && (playing > 0 || ready > 0) {
			return
		}
		b.dispatchDiagnosticEvent(tabID, *pending)
	})
	entry.mediaMu.Unlock()
}

// CaptureViewportPreview captures a fast JPEG data URL preview of tabID's
// current viewport via CDP Page.captureScreenshot.
func (b *CDPBridge) CaptureViewportPreview(ctx context.Context, endpoint, tabID string) (string, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return "", err
	}
	dataURL, err := sess.CaptureViewportPreview(ctx)
	if err != nil {
		return "", mapCDPError(err)
	}
	return dataURL, nil
}

// CaptureScreenshot captures a viewport, full-page, element, or region
// screenshot on tabID via CDP Page.captureScreenshot.
func (b *CDPBridge) CaptureScreenshot(ctx context.Context, endpoint, tabID string, opts ScreenshotOptions) (ScreenshotResult, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return ScreenshotResult{}, err
	}
	if err := sess.EnsureAgentDomains(ctx); err != nil {
		return ScreenshotResult{}, mapCDPError(err)
	}
	var cdpClip *cdp.ScreenshotClip
	if opts.Clip != nil {
		c := cdp.ScreenshotClip{
			X:      opts.Clip.X,
			Y:      opts.Clip.Y,
			Width:  opts.Clip.Width,
			Height: opts.Clip.Height,
		}
		cdpClip = &c
	}
	raw, err := sess.CaptureScreenshot(ctx, cdp.ScreenshotOptions{
		Selector:           opts.Selector,
		Ref:                opts.Ref,
		Clip:               cdpClip,
		FullPage:           opts.FullPage,
		Padding:            opts.Padding,
		ScrollIntoView:     opts.ScrollIntoView,
		Format:             opts.Format,
		Quality:            opts.Quality,
		IncludeAnnotations: opts.IncludeAnnotations,
	})
	if err != nil {
		return ScreenshotResult{}, mapCDPError(err)
	}
	var outClip *ScreenshotClip
	if raw.Clip != nil {
		c := ScreenshotClip{
			X:      raw.Clip.X,
			Y:      raw.Clip.Y,
			Width:  raw.Clip.Width,
			Height: raw.Clip.Height,
		}
		outClip = &c
	}
	return ScreenshotResult{
		TabID:        tabID,
		Engine:       EngineChromium,
		Format:       raw.Format,
		MIMEType:     raw.MIMEType,
		Data:         raw.Data,
		Width:        raw.Width,
		Height:       raw.Height,
		Bytes:        len(raw.Data),
		CapturedAt:   time.Now().UTC().Format(time.RFC3339),
		TargetKind:   raw.TargetKind,
		Selector:     raw.Selector,
		Ref:          raw.Ref,
		ElementLabel: raw.ElementLabel,
		Clip:         outClip,
	}, nil
}

// GetCookies retrieves session cookies matching targetURL for tabID via CDP
// Network.getCookies.
func (b *CDPBridge) GetCookies(ctx context.Context, endpoint, tabID, targetURL string) ([]Cookie, error) {
	sess, err := b.getOrConnect(ctx, endpoint, tabID)
	if err != nil {
		return nil, err
	}
	raw, err := sess.GetCookies(ctx, targetURL)
	if err != nil {
		return nil, mapCDPError(err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]Cookie, len(raw))
	for i, c := range raw {
		out[i] = Cookie{
			Name:     c.Name,
			Value:    c.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Secure:   c.Secure,
			HTTPOnly: c.HTTPOnly,
		}
	}
	return out, nil
}

// InvalidateRefs advances the tab's CDP RefStore generation so previously
// captured aria-refs are rejected on subsequent actions.
func (b *CDPBridge) InvalidateRefs(tabID string, _ uint64) {
	b.mu.Lock()
	entry := b.sessions[tabID]
	b.mu.Unlock()
	if entry != nil && entry.session != nil {
		entry.session.InvalidateRefs()
	}
}

// IsTabAttached reports whether tabID currently has a live attached CDP session.
func (b *CDPBridge) IsTabAttached(tabID string) bool {
	b.mu.Lock()
	entry := b.sessions[tabID]
	b.mu.Unlock()
	return entry != nil && entry.alive()
}

// DetachTab removes any injected new-document scripts/bindings while the
// session is alive and closes the tab's CDP session (detaching wc.debugger).
func (b *CDPBridge) DetachTab(tabID string) error {
	b.mu.Lock()
	entry := b.sessions[tabID]
	delete(b.sessions, tabID)
	b.mu.Unlock()
	if entry == nil {
		return nil
	}
	if entry.alive() && entry.session != nil {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		entry.session.CleanupInjectedScripts(cleanCtx)
		cancel()
	}
	return entry.close()
}

// CloseTab closes and removes the CDP session for tabID.
func (b *CDPBridge) CloseTab(tabID string) error {
	b.mu.Lock()
	entry := b.sessions[tabID]
	delete(b.sessions, tabID)
	b.mu.Unlock()
	return entry.close()
}

// Close shuts down all open tab CDP sessions and prevents new connections.
func (b *CDPBridge) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	sessions := b.sessions
	b.sessions = nil
	b.mu.Unlock()

	var firstErr error
	for _, entry := range sessions {
		if err := entry.close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func refNamespaceForTab(tabID string) string {
	trimmed := strings.TrimSpace(tabID)
	if trimmed == "" {
		return "t"
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 12 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "t"
	}
	return b.String()
}

func convertAXNodes(in []cdp.AXNode, interactiveOnly bool, maxDepth, depth int) []SnapshotNode {
	if len(in) == 0 {
		return nil
	}
	if maxDepth > 0 && depth > maxDepth {
		return nil
	}
	out := make([]SnapshotNode, 0, len(in))
	for _, n := range in {
		children := convertAXNodes(n.Children, interactiveOnly, maxDepth, depth+1)
		if interactiveOnly && n.Ref == "" && !n.Focused {
			out = append(out, children...)
			continue
		}
		node := SnapshotNode{
			Ref:         n.Ref,
			Role:        n.Role,
			Name:        n.Name,
			Value:       n.Value,
			Description: n.Description,
			Focused:     n.Focused,
			Disabled:    n.Disabled,
			Children:    children,
		}
		switch n.Checked {
		case "true":
			v := true
			node.Checked = &v
		case "false":
			v := false
			node.Checked = &v
		}
		if n.Expanded != nil {
			v := *n.Expanded
			node.Expanded = &v
		}
		if n.Selected {
			v := true
			node.Selected = &v
		}
		out = append(out, node)
	}
	return out
}

func mapCDPError(err error) error {
	if err == nil {
		return nil
	}
	var domain *model.Error
	if errors.As(err, &domain) {
		return err
	}
	msg := RedactError(err)
	switch {
	case errors.Is(err, cdp.ErrHumanOnlyDialog):
		return NewError(model.ErrUnauthorized, msg)
	case errors.Is(err, cdp.ErrStaleRef):
		return NewError(model.ErrConflict, msg)
	case errors.Is(err, cdp.ErrRefNotFound), errors.Is(err, cdp.ErrElementNotFound):
		return NewError(model.ErrNotFound, msg)
	case errors.Is(err, cdp.ErrInvalidAction), errors.Is(err, cdp.ErrInvalidRef),
		errors.Is(err, cdp.ErrInvalidWSURL), errors.Is(err, cdp.ErrEvalOutputTooLarge):
		return NewError(model.ErrValidation, msg)
	case errors.Is(err, cdp.ErrNonLoopbackURL):
		return NewError(ErrURLBlocked, msg)
	default:
		return NewError(model.ErrUnavailable, msg)
	}
}
