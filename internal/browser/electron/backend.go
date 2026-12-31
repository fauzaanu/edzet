// Package electron implements browser.Backend backed by Electron's embedded
// Chromium (WebContentsView) controlled over rpc.ShellBridge, reusing
// internal/browser's pure-Go CDPBridge for DevTools automation and annotations.
package electron

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/adblock"
	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
)

// Compile-time checks that *Backend implements browser.Backend,
// browser.DiagnosticsBackend, browser.AdBlockSnapshotBackend,
// browser.ExtensionBackend, and browser.ViewportPreviewBackend.
var (
	_ browser.Backend                = (*Backend)(nil)
	_ browser.DiagnosticsBackend     = (*Backend)(nil)
	_ browser.AdBlockSnapshotBackend = (*Backend)(nil)
	_ browser.ExtensionBackend       = (*Backend)(nil)
	_ browser.ViewportPreviewBackend = (*Backend)(nil)
)

type electronTab struct {
	checkFile         func() error
	instanceToken     string
	state             browser.TabState
	bounds            browser.ViewportRect
	lastFindQuery     string
	lastFindMatchCase bool
	lastFindResult    browser.FindResult
}

// Backend implements browser.Backend by forwarding browser lifecycle,
// navigation, bounds, visibility, and find operations to the Electron main
// process over rpc.ShellBridge, while delegating CDP automation and Shadow DOM
// overlays to browser.CDPBridge over Electron's in-process webContents.debugger
// ShellBridge transport (zero localhost CDP TCP port).
type Backend struct {
	bridge *rpc.ShellBridge
	cdpHub *cdpTransportHub
	cdp    browser.CDPProvider

	mu                sync.RWMutex
	initialized       bool
	cfg               browser.BackendConfig
	onDiagnostic      func(tabID, instanceToken string, ev browser.DiagnosticEvent)
	onOpenExtTab      func(ctx context.Context, extURL string) (string, error)
	tabs              map[string]*electronTab

	snapshotMu        sync.Mutex
	lastSnapshot      *adblock.CompiledSnapshot
	lastPushedVersion uint64
	reconnectCancel   context.CancelFunc
	reconnectDone     chan struct{}
}

// NewBackend creates an Electron browser backend bound to bridge using the
// in-process ShellBridge CDP transport (zero localhost CDP TCP port).
func NewBackend(bridge *rpc.ShellBridge) *Backend {
	hub := newCDPTransportHub(bridge)
	b := &Backend{
		bridge: bridge,
		cdpHub: hub,
		tabs:   make(map[string]*electronTab),
	}
	b.cdp = browser.NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return b.DevToolsEndpoint(context.Background(), tabID)
	}, hub.Dial)
	return b
}

// NewBackendWithCDP creates an Electron browser backend using a custom
// CDPProvider (useful for deterministic unit tests).
func NewBackendWithCDP(bridge *rpc.ShellBridge, provider browser.CDPProvider) *Backend {
	hub := newCDPTransportHub(bridge)
	b := &Backend{
		bridge: bridge,
		cdpHub: hub,
		cdp:    provider,
		tabs:   make(map[string]*electronTab),
	}
	if b.cdp == nil {
		b.cdp = browser.NewCDPBridgeWithTransport(func(tabID string) (string, error) {
			return b.DevToolsEndpoint(context.Background(), tabID)
		}, hub.Dial)
	}
	return b
}

// CDPProvider returns the CDPProvider connected to Electron tabs via
// ShellBridge's in-process webContents.debugger transport.
func (b *Backend) CDPProvider() browser.CDPProvider {
	return b.cdp
}

// SetDiagnosticHandler implements browser.DiagnosticsBackend.
func (b *Backend) SetDiagnosticHandler(fn func(tabID, instanceToken string, ev browser.DiagnosticEvent)) {
	b.mu.Lock()
	b.onDiagnostic = fn
	b.mu.Unlock()
}

// SetExtensionTabOpener implements browser.ExtensionBackend by registering the
// handler for Electron's browser.openExtensionTab RPC so extension popups and
// options pages open as managed Edzet Browser tabs even before browser.init.
func (b *Backend) SetExtensionTabOpener(fn func(ctx context.Context, extURL string) (string, error)) {
	b.mu.Lock()
	b.onOpenExtTab = fn
	b.mu.Unlock()
	if b.bridge != nil {
		b.bridge.HandleRequest("browser.openExtensionTab", b.handleOpenExtensionTabRequest)
	}
}

// ListExtensions implements browser.ExtensionBackend.
func (b *Backend) ListExtensions(ctx context.Context) ([]browser.ExtensionSummary, error) {
	if err := b.requireInitialized(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var resp struct {
		Extensions []browser.ExtensionSummary `json:"extensions"`
	}
	if err := b.bridge.Call(ctx, "browser.listExtensions", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Extensions == nil {
		return []browser.ExtensionSummary{}, nil
	}
	return resp.Extensions, nil
}

// TriggerExtension implements browser.ExtensionBackend.
func (b *Backend) TriggerExtension(ctx context.Context, extensionID string) (browser.ExtensionTriggerResult, error) {
	if err := b.requireInitialized(); err != nil {
		return browser.ExtensionTriggerResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(extensionID)
	if trimmed == "" {
		return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrValidation, "extension_id is required")
	}
	var res browser.ExtensionTriggerResult
	if err := b.bridge.Call(ctx, "browser.triggerExtension", map[string]any{"id": trimmed}, &res); err != nil {
		msg := err.Error()
		if strings.Contains(strings.ToLower(msg), "not enabled for ai chat") {
			return browser.ExtensionTriggerResult{}, browser.NewError(browser.ErrAIDisabled, msg)
		}
		if strings.Contains(strings.ToLower(msg), "not found") {
			return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrNotFound, msg)
		}
		return browser.ExtensionTriggerResult{}, browser.NewError(model.ErrValidation, msg)
	}
	return res, nil
}

// LastFindQuery returns the active in-page find query for tabID, if any.
func (b *Backend) LastFindQuery(tabID string) string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if tab, ok := b.tabs[tabID]; ok {
		return tab.lastFindQuery
	}
	return ""
}

// Init wires all Electron -> Go browser ShellBridge handlers and initializes
// Electron's browser host via "browser.init".
func (b *Backend) Init(ctx context.Context, cfg browser.BackendConfig) error {
	if b.bridge == nil {
		return browser.NewError(model.ErrUnavailable, "Electron shell bridge is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.Lock()
	if b.initialized {
		b.mu.Unlock()
		return nil
	}
	if cfg.EngineID == "" {
		cfg.EngineID = browser.EngineChromium
	}
	b.cfg = cfg
	b.mu.Unlock()

	b.registerShellHandlers()

	params := map[string]any{
		"engineId":     cfg.EngineID,
		"profilesRoot": cfg.ProfilesRoot,
	}
	if err := b.bridge.Call(ctx, "browser.init", params, nil); err != nil {
		return err
	}

	b.mu.Lock()
	b.initialized = true
	b.mu.Unlock()

	if snap, ok := b.currentAdBlockSnapshot(); ok {
		if err := b.SyncAdBlockSnapshot(ctx, snap); err != nil {
			b.mu.Lock()
			b.initialized = false
			b.mu.Unlock()
			return err
		}
	}
	b.startReconnectWatcher()
	return nil
}

// SyncAdBlockSnapshot implements browser.AdBlockSnapshotBackend by pushing a
// compiled ad-block snapshot to Electron main over ShellBridge so request
// filtering runs synchronously in-process.
func (b *Backend) SyncAdBlockSnapshot(ctx context.Context, snap adblock.CompiledSnapshot) error {
	if ctx == nil {
		ctx = context.Background()
	}

	b.snapshotMu.Lock()
	defer b.snapshotMu.Unlock()

	snapCopy := snap
	b.lastSnapshot = &snapCopy

	b.mu.RLock()
	init := b.initialized
	b.mu.RUnlock()
	if !init || b.bridge == nil || !b.bridge.Connected() {
		return nil
	}
	if snap.Version > 0 && snap.Version <= b.lastPushedVersion {
		return nil
	}

	if err := b.bridge.Call(ctx, "browser.setAdBlockSnapshot", snap, nil); err != nil {
		if !b.bridge.Connected() {
			b.lastPushedVersion = 0
		}
		return err
	}
	if snap.Version > 0 {
		b.lastPushedVersion = snap.Version
	}
	return nil
}

func (b *Backend) currentAdBlockSnapshot() (adblock.CompiledSnapshot, bool) {
	b.mu.RLock()
	getter := b.cfg.GetAdBlockSnapshot
	b.mu.RUnlock()
	if getter != nil {
		return getter(), true
	}
	b.snapshotMu.Lock()
	defer b.snapshotMu.Unlock()
	if b.lastSnapshot != nil {
		return *b.lastSnapshot, true
	}
	return adblock.CompiledSnapshot{}, false
}

func (b *Backend) resetPushedSnapshotVersion() {
	b.snapshotMu.Lock()
	b.lastPushedVersion = 0
	b.snapshotMu.Unlock()
}

func (b *Backend) pushLatestAdBlockSnapshot(ctx context.Context) error {
	snap, ok := b.currentAdBlockSnapshot()
	if !ok {
		return nil
	}
	return b.SyncAdBlockSnapshot(ctx, snap)
}

func (b *Backend) startReconnectWatcher() {
	if b.bridge == nil {
		return
	}
	b.mu.Lock()
	if b.reconnectCancel != nil {
		b.mu.Unlock()
		return
	}
	watchCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	b.reconnectCancel = cancel
	b.reconnectDone = done
	b.mu.Unlock()

	go func() {
		defer close(done)
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()

		for {
			if !b.bridge.Connected() {
				b.resetPushedSnapshotVersion()
				if err := b.bridge.WaitConnected(watchCtx); err != nil {
					return
				}
				pushCtx, pushCancel := context.WithTimeout(watchCtx, 5*time.Second)
				_ = b.pushLatestAdBlockSnapshot(pushCtx)
				pushCancel()
				continue
			}
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (b *Backend) stopReconnectWatcher() {
	b.mu.Lock()
	cancel := b.reconnectCancel
	done := b.reconnectDone
	b.reconnectCancel = nil
	b.reconnectDone = nil
	b.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Shutdown closes local tab tracking and instructs Electron to shut down its
// browser host via "browser.shutdown".
func (b *Backend) Shutdown(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}

	b.stopReconnectWatcher()
	b.resetPushedSnapshotVersion()

	b.mu.Lock()
	wasInit := b.initialized
	b.initialized = false
	tabIDs := make([]string, 0, len(b.tabs))
	for id := range b.tabs {
		tabIDs = append(tabIDs, id)
	}
	b.tabs = make(map[string]*electronTab)
	b.mu.Unlock()

	if b.cdp != nil {
		for _, id := range tabIDs {
			_ = b.cdp.CloseTab(id)
		}
	}
	if b.cdpHub != nil {
		b.cdpHub.CloseAll()
	}

	if !wasInit || b.bridge == nil {
		return nil
	}
	return b.bridge.Call(ctx, "browser.shutdown", nil, nil)
}

func (b *Backend) OpenTab(ctx context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	if err := b.requireInitialized(); err != nil {
		return browser.TabState{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return browser.TabState{}, err
	}

	targetURL := strings.TrimSpace(req.URL)
	if targetURL == "" {
		targetURL = "about:blank"
	}
	var (
		validated string
		err       error
	)
	if req.AllowExtensionURL {
		validated, err = browser.ValidateExtensionPageURL(targetURL)
	} else {
		validated, err = b.urlPolicy().ValidateNavigationURL(targetURL)
	}
	if err != nil {
		return browser.TabState{}, err
	}

	bounds := normalizeBounds(req.Bounds)
	now := time.Now().UTC().Format(time.RFC3339)

	status := browser.NavStatusIdle
	if validated != "" && validated != "about:blank" {
		status = browser.NavStatusLoading
	}

	bCopy := bounds
	tabState := browser.TabState{
		ID:         req.TabID,
		URL:        validated,
		Status:     status,
		Zoom:       req.Zoom,
		Appearance: req.Appearance,
		Viewport:   req.Viewport,
		Bounds:     &bCopy,
		Visible:    req.Visible,
		Engine:     b.engineID(),
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	// Register the tab before dispatching browser.openTab so early Electron
	// events (tabEvent, adBlockCheck) observe the tab immediately.
	b.mu.Lock()
	b.tabs[req.TabID] = &electronTab{
		checkFile:     req.CheckFile,
		instanceToken: req.InstanceToken,
		state:         tabState,
		bounds:        bounds,
	}
	b.mu.Unlock()

	params := map[string]any{
		"tabId":         req.TabID,
		"instanceToken": req.InstanceToken,
		"profileDir":    req.ProfileDir,
		"url":           validated,
		"zoom":          req.Zoom,
		"appearance":    req.Appearance,
		"viewport":      req.Viewport,
		"bounds":        bounds,
		"visible":       req.Visible,
	}
	var resp struct {
		URL    string            `json:"url,omitempty"`
		Title  string            `json:"title,omitempty"`
		Status browser.NavStatus `json:"status,omitempty"`
	}
	if err := b.bridge.Call(ctx, "browser.openTab", params, &resp); err != nil {
		b.mu.Lock()
		delete(b.tabs, req.TabID)
		b.mu.Unlock()
		return browser.TabState{}, err
	}

	b.mu.Lock()
	if tab, ok := b.tabs[req.TabID]; ok {
		if resp.URL != "" {
			tab.state.URL = resp.URL
		}
		if resp.Title != "" {
			tab.state.Title = resp.Title
		}
		if resp.Status != "" {
			tab.state.Status = resp.Status
		}
		tabState = tab.state
	}
	b.mu.Unlock()

	return tabState, nil
}

func (b *Backend) CloseTab(ctx context.Context, tabID string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	b.mu.Lock()
	_, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	delete(b.tabs, tabID)
	b.mu.Unlock()

	if b.cdp != nil {
		_ = b.cdp.CloseTab(tabID)
	}
	return b.bridge.Call(ctx, "browser.closeTab", map[string]any{"tabId": tabID}, nil)
}

func (b *Backend) Navigate(ctx context.Context, tabID, rawURL string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	validated, err := b.urlPolicy().ValidateNavigationURL(rawURL)
	if err != nil {
		return err
	}

	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	prevURL := tab.state.URL
	tab.state.URL = validated
	if !sameOriginURL(prevURL, validated) {
		tab.state.FaviconURL = ""
	}
	tab.state.Status = browser.NavStatusLoading
	b.mu.Unlock()

	return b.bridge.Call(ctx, "browser.navigate", map[string]any{
		"tabId": tabID,
		"url":   validated,
	}, nil)
}

func (b *Backend) Reload(ctx context.Context, tabID string, ignoreCache bool) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if err := b.requireTab(tabID); err != nil {
		return err
	}
	b.mu.Lock()
	if tab, ok := b.tabs[tabID]; ok {
		tab.state.Status = browser.NavStatusLoading
	}
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.reload", map[string]any{
		"tabId":       tabID,
		"ignoreCache": ignoreCache,
	}, nil)
}

func (b *Backend) Stop(ctx context.Context, tabID string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if err := b.requireTab(tabID); err != nil {
		return err
	}
	b.mu.Lock()
	if tab, ok := b.tabs[tabID]; ok {
		tab.state.Status = browser.NavStatusIdle
	}
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.stop", map[string]any{"tabId": tabID}, nil)
}

func (b *Backend) GoBack(ctx context.Context, tabID string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if err := b.requireTab(tabID); err != nil {
		return err
	}
	return b.bridge.Call(ctx, "browser.goBack", map[string]any{"tabId": tabID}, nil)
}

func (b *Backend) GoForward(ctx context.Context, tabID string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	if err := b.requireTab(tabID); err != nil {
		return err
	}
	return b.bridge.Call(ctx, "browser.goForward", map[string]any{"tabId": tabID}, nil)
}

func (b *Backend) SetZoom(ctx context.Context, tabID string, zoom float64) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Zoom = zoom
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.setZoom", map[string]any{
		"tabId": tabID,
		"zoom":  zoom,
	}, nil)
}

func (b *Backend) SetMuted(ctx context.Context, tabID string, muted bool) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Muted = muted
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.setMuted", map[string]any{
		"tabId": tabID,
		"muted": muted,
	}, nil)
}

func (b *Backend) SetAppearance(ctx context.Context, tabID string, appearance browser.Appearance) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Appearance = appearance
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.setAppearance", map[string]any{
		"tabId":      tabID,
		"appearance": appearance,
	}, nil)
}

func (b *Backend) SetViewport(ctx context.Context, tabID string, viewport browser.ViewportSetting) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Viewport = viewport
	b.mu.Unlock()
	return b.bridge.Call(ctx, "browser.setViewport", map[string]any{
		"tabId":    tabID,
		"viewport": viewport,
	}, nil)
}

func (b *Backend) SetBounds(ctx context.Context, tabID string, bounds browser.ViewportRect) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	norm := normalizeBounds(&bounds)
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.bounds = norm
	bCopy := norm
	tab.state.Bounds = &bCopy
	b.mu.Unlock()

	return b.bridge.Call(ctx, "browser.setBounds", map[string]any{
		"tabId":  tabID,
		"bounds": norm,
	}, nil)
}

func (b *Backend) SetVisible(ctx context.Context, tabID string, visible bool) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Visible = visible
	b.mu.Unlock()

	return b.bridge.Call(ctx, "browser.setVisible", map[string]any{
		"tabId":   tabID,
		"visible": visible,
	}, nil)
}

func (b *Backend) FindInPage(ctx context.Context, tabID, query string, forward, matchCase bool) (browser.FindResult, error) {
	if err := b.requireInitialized(); err != nil {
		return browser.FindResult{}, err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.FindResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	findNext := tab.lastFindQuery == query && tab.lastFindMatchCase == matchCase && query != ""
	tab.lastFindQuery = query
	tab.lastFindMatchCase = matchCase
	if query == "" {
		tab.lastFindResult = browser.FindResult{Final: true}
	} else if !findNext {
		tab.lastFindResult = browser.FindResult{}
	}
	b.mu.Unlock()

	var res browser.FindResult
	if err := b.bridge.Call(ctx, "browser.findInPage", map[string]any{
		"tabId":     tabID,
		"query":     query,
		"forward":   forward,
		"matchCase": matchCase,
		"findNext":  findNext,
	}, &res); err != nil {
		return browser.FindResult{}, err
	}
	if query == "" {
		res.Final = true
	}

	b.mu.Lock()
	if current, exists := b.tabs[tabID]; exists {
		current.lastFindResult = res
	}
	b.mu.Unlock()
	return res, nil
}

// DevToolsEndpoint returns the synthetic in-process ShellBridge tab identifier
// ("electron-tab://<tabID>") used by CDPBridge without opening any TCP CDP port.
func (b *Backend) DevToolsEndpoint(_ context.Context, tabID string) (string, error) {
	if err := b.requireInitialized(); err != nil {
		return "", err
	}
	if err := b.requireTab(tabID); err != nil {
		return "", err
	}
	return ElectronTabEndpoint(tabID), nil
}

func (b *Backend) Snapshot(ctx context.Context, tabID string, opts browser.SnapshotOptions) (browser.SnapshotResult, error) {
	endpoint, err := b.requireAutomationEndpoint(ctx, tabID)
	if err != nil {
		return browser.SnapshotResult{}, err
	}
	return b.cdp.Snapshot(ctx, endpoint, tabID, opts)
}

func (b *Backend) Act(ctx context.Context, tabID string, req browser.ActionRequest) (browser.ActionResult, error) {
	endpoint, err := b.requireAutomationEndpoint(ctx, tabID)
	if err != nil {
		return browser.ActionResult{}, err
	}
	return b.cdp.Act(ctx, endpoint, tabID, req)
}

func (b *Backend) WaitFor(ctx context.Context, tabID string, req browser.WaitRequest) error {
	endpoint, err := b.requireAutomationEndpoint(ctx, tabID)
	if err != nil {
		return err
	}
	return b.cdp.WaitFor(ctx, endpoint, tabID, req)
}

func (b *Backend) Evaluate(ctx context.Context, tabID string, req browser.EvalRequest) (browser.EvalResult, error) {
	endpoint, err := b.requireAutomationEndpoint(ctx, tabID)
	if err != nil {
		return browser.EvalResult{}, err
	}
	return b.cdp.Evaluate(ctx, endpoint, tabID, req)
}

func (b *Backend) HandleDialog(ctx context.Context, tabID string, accept bool, promptText string) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Dialog = nil
	b.mu.Unlock()

	return b.bridge.Call(ctx, "browser.handleDialog", map[string]any{
		"tabId":      tabID,
		"accept":     accept,
		"promptText": promptText,
	}, nil)
}

func (b *Backend) ClearBrowsingData(ctx context.Context) error {
	if err := b.requireInitialized(); err != nil {
		return err
	}
	return b.bridge.Call(ctx, "browser.clearBrowsingData", nil, nil)
}

// CaptureViewportPreview implements browser.ViewportPreviewBackend using
// Electron's native webContents.capturePage() without attaching wc.debugger.
func (b *Backend) CaptureViewportPreview(ctx context.Context, tabID string) (string, error) {
	if err := b.requireInitialized(); err != nil {
		return "", err
	}
	if err := b.requireTab(tabID); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var resp struct {
		DataURL string `json:"dataUrl"`
	}
	if err := b.bridge.Call(ctx, "browser.captureViewportPreview", map[string]any{
		"tabId": tabID,
	}, &resp); err != nil {
		return "", err
	}
	return resp.DataURL, nil
}

func (b *Backend) requireAutomationEndpoint(ctx context.Context, tabID string) (string, error) {
	if err := b.requireInitialized(); err != nil {
		return "", err
	}
	if err := b.requireTab(tabID); err != nil {
		return "", err
	}
	if b.cdp == nil {
		return "", browser.NewError(model.ErrUnavailable, "CDP automation provider is not attached")
	}
	endpoint, err := b.DevToolsEndpoint(ctx, tabID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(endpoint) == "" {
		return "", browser.NewError(model.ErrUnavailable, fmt.Sprintf("DevTools endpoint is not ready for tab %q", tabID))
	}
	return endpoint, nil
}

func (b *Backend) registerShellHandlers() {
	b.bridge.HandleNotification("browser.tabEvent", b.handleTabEventNotification)
	b.bridge.HandleNotification("browser.popupRequested", b.handlePopupNotification)
	b.bridge.HandleRequest("browser.adBlockCheck", b.handleAdBlockCheckRequest)
	b.bridge.HandleNotification("browser.adBlockBlockedBatch", b.handleAdBlockBlockedBatchNotification)
	b.bridge.HandleRequest("browser.getAdBlockSnapshot", b.handleGetAdBlockSnapshotRequest)
	b.bridge.HandleRequest("browser.beforeDownload", b.handleBeforeDownloadRequest)
	b.bridge.HandleNotification("browser.downloadUpdated", b.handleDownloadUpdatedNotification)
	b.bridge.HandleNotification("browser.contextMenuAddNote", b.handleContextMenuAddNoteNotification)
	b.bridge.HandleNotification("browser.diagnostic", b.handleDiagnosticNotification)
	b.bridge.HandleRequest("browser.openExtensionTab", b.handleOpenExtensionTabRequest)
	if b.cdpHub != nil {
		b.cdpHub.RegisterHandlers()
	}
}

func (b *Backend) handleOpenExtensionTabRequest(ctx context.Context, params json.RawMessage) (any, error) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, browser.NewError(model.ErrValidation, "invalid browser.openExtensionTab payload")
	}
	validated, err := browser.ValidateExtensionPageURL(req.URL)
	if err != nil {
		return nil, err
	}
	b.mu.RLock()
	opener := b.onOpenExtTab
	b.mu.RUnlock()
	if opener == nil {
		return nil, browser.NewError(model.ErrUnavailable, "extension tab opener is not configured")
	}
	tabID, err := opener(ctx, validated)
	if err != nil {
		return nil, err
	}
	return map[string]any{"tabId": tabID}, nil
}

func (b *Backend) handleTabEventNotification(params json.RawMessage) {
	var ev browser.TabEvent
	if err := json.Unmarshal(params, &ev); err != nil || strings.TrimSpace(ev.TabID) == "" {
		return
	}

	b.mu.Lock()
	tab, exists := b.tabs[ev.TabID]
	if ev.Engine == "" {
		ev.Engine = b.engineIDLocked()
	}
	closeCDPSession := ev.Kind == browser.TabEventClosed
	if exists {
		if ev.InstanceToken == "" {
			ev.InstanceToken = tab.instanceToken
		}
		switch ev.Kind {
		case browser.TabEventClosed:
			delete(b.tabs, ev.TabID)
		case browser.TabEventNavigated:
			if ev.URL != "" {
				prevURL := tab.state.URL
				tab.state.URL = ev.URL
				if !sameOriginURL(prevURL, ev.URL) {
					tab.state.FaviconURL = ""
				}
			}
			if ev.Status != "" {
				tab.state.Status = ev.Status
			}
		case browser.TabEventTitle:
			if ev.Title != "" {
				tab.state.Title = ev.Title
			}
		case browser.TabEventFavicon:
			tab.state.FaviconURL = ev.FaviconURL
		case browser.TabEventStatus:
			if ev.Status != "" {
				tab.state.Status = ev.Status
				if ev.Status == browser.NavStatusLoading {
					tab.state.LastError = ""
				}
			}
			if ev.CanGoBack != nil {
				tab.state.CanGoBack = *ev.CanGoBack
			}
			if ev.CanGoForward != nil {
				tab.state.CanGoForward = *ev.CanGoForward
			}
		case browser.TabEventDialog:
			if ev.Dialog != nil {
				d := *ev.Dialog
				tab.state.Dialog = &d
			} else {
				tab.state.Dialog = nil
			}
		case browser.TabEventFind:
			if ev.Find != nil {
				tab.lastFindResult = *ev.Find
			}
		case browser.TabEventError:
			tab.state.Status = browser.NavStatusError
			if ev.Error != "" {
				tab.state.LastError = ev.Error
			}
			if ev.Diagnostic != nil && ev.Diagnostic.Kind == browser.DiagRendererTerminated {
				closeCDPSession = true
			}
		}
	}
	onEvent := b.cfg.OnTabEvent
	b.mu.Unlock()

	if closeCDPSession && b.cdp != nil {
		_ = b.cdp.CloseTab(ev.TabID)
	}
	if onEvent != nil {
		onEvent(ev)
	}
}

func (b *Backend) handlePopupNotification(params json.RawMessage) {
	var payload struct {
		ParentTabID    string           `json:"parentTabId"`
		Engine         browser.EngineID `json:"engine,omitempty"`
		InstanceToken  string           `json:"instanceToken,omitempty"`
		URL            string           `json:"url"`
		Background     bool             `json:"background,omitempty"`
		IsOAuth        bool             `json:"isOAuth,omitempty"`
		PreserveOpener bool             `json:"preserveOpener,omitempty"`
	}
	if err := json.Unmarshal(params, &payload); err != nil {
		return
	}
	validated, err := b.urlPolicy().ValidateNavigationURL(payload.URL)
	if err != nil {
		return
	}

	b.mu.RLock()
	engineID := payload.Engine
	if engineID == "" {
		engineID = b.engineIDLocked()
	}
	token := payload.InstanceToken
	if token == "" && payload.ParentTabID != "" {
		if parent, ok := b.tabs[payload.ParentTabID]; ok {
			token = parent.instanceToken
		}
	}
	cb := b.cfg.OnPopupRequested
	b.mu.RUnlock()

	if cb != nil {
		go cb(browser.PopupRequest{
			ParentTabID:    payload.ParentTabID,
			Engine:         engineID,
			InstanceToken:  token,
			URL:            validated,
			Background:     payload.Background,
			IsOAuth:        payload.IsOAuth,
			PreserveOpener: payload.PreserveOpener,
		})
	}
}

func (b *Backend) handleAdBlockCheckRequest(_ context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TabID        string `json:"tabId"`
		URL          string `json:"url"`
		PageURL      string `json:"pageUrl,omitempty"`
		ResourceType string `json:"resourceType,omitempty"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return map[string]bool{"block": false}, nil
	}

	// Strict URL confinement always runs first: pages must never probe Edzet's
	// loopback RPC/MCP origins or blocked schemes (file://, chrome://, etc.).
	if err := b.urlPolicy().ValidateResourceURL(req.URL); err != nil {
		return map[string]bool{"block": true}, nil
	}

	b.mu.RLock()
	onAdBlock := b.cfg.OnAdBlockCheck
	pageURL := req.PageURL
	if pageURL == "" && req.TabID != "" {
		if tab, ok := b.tabs[req.TabID]; ok {
			pageURL = tab.state.URL
		}
	}
	b.mu.RUnlock()

	blocked := onAdBlock != nil && onAdBlock(req.TabID, req.URL, pageURL, req.ResourceType)
	return map[string]bool{"block": blocked}, nil
}

func (b *Backend) handleAdBlockBlockedBatchNotification(params json.RawMessage) {
	var req struct {
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal(params, &req); err != nil || len(req.Counts) == 0 {
		return
	}
	filtered := make(map[string]int, len(req.Counts))
	for tabID, count := range req.Counts {
		tabID = strings.TrimSpace(tabID)
		if tabID == "" || count <= 0 {
			continue
		}
		filtered[tabID] = count
	}
	if len(filtered) == 0 {
		return
	}
	b.mu.RLock()
	cb := b.cfg.OnAdBlockBlockedBatch
	b.mu.RUnlock()
	if cb != nil {
		cb(filtered)
	}
}

func (b *Backend) handleGetAdBlockSnapshotRequest(_ context.Context, _ json.RawMessage) (any, error) {
	if snap, ok := b.currentAdBlockSnapshot(); ok {
		return snap, nil
	}
	return adblock.CompiledSnapshot{
		Allowlist:         []string{},
		PlainBlockDomains: []string{},
		PlainAllowDomains: []string{},
	}, nil
}

func (b *Backend) handleBeforeDownloadRequest(_ context.Context, params json.RawMessage) (any, error) {
	var req struct {
		TabID         string `json:"tabId"`
		URL           string `json:"url"`
		OriginalURL   string `json:"originalUrl,omitempty"`
		SuggestedName string `json:"suggestedName,omitempty"`
		MimeType      string `json:"mimeType,omitempty"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return map[string]any{"allow": false}, nil
	}

	if _, err := b.urlPolicy().ValidateDownloadURL(req.URL); err != nil {
		return map[string]any{"allow": false}, nil
	}
	if strings.TrimSpace(req.OriginalURL) != "" && req.OriginalURL != req.URL {
		if _, err := b.urlPolicy().ValidateDownloadURL(req.OriginalURL); err != nil {
			return map[string]any{"allow": false}, nil
		}
	}

	b.mu.RLock()
	cb := b.cfg.OnBeforeDownload
	b.mu.RUnlock()
	if cb == nil {
		return map[string]any{"allow": false}, nil
	}

	suggested := strings.TrimSpace(req.SuggestedName)
	if suggested != "" && filepath.Ext(suggested) == "" && strings.TrimSpace(req.MimeType) != "" {
		suggested = browser.SanitizeDownloadFilename(suggested, req.MimeType)
	}

	destPath, allow := cb(req.TabID, req.URL, suggested)
	cleaned := strings.TrimSpace(destPath)
	if !allow || cleaned == "" || strings.ContainsRune(cleaned, 0) || !filepath.IsAbs(cleaned) {
		return map[string]any{"allow": false}, nil
	}
	return map[string]any{
		"allow":    true,
		"destPath": filepath.Clean(cleaned),
	}, nil
}

func (b *Backend) handleDownloadUpdatedNotification(params json.RawMessage) {
	var req struct {
		TabID         string `json:"tabId"`
		FullPath      string `json:"fullPath"`
		State         string `json:"state"`
		ReceivedBytes int64  `json:"receivedBytes"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return
	}
	b.mu.RLock()
	cb := b.cfg.OnDownloadUpdated
	b.mu.RUnlock()
	if cb != nil {
		cb(req.TabID, req.FullPath, req.State, req.ReceivedBytes)
	}
}

func (b *Backend) handleContextMenuAddNoteNotification(params json.RawMessage) {
	var req struct {
		TabID string `json:"tabId"`
		X     int    `json:"x"`
		Y     int    `json:"y"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return
	}
	b.mu.RLock()
	cb := b.cfg.OnContextMenuAddNote
	b.mu.RUnlock()
	if cb != nil {
		cb(req.TabID, req.X, req.Y)
	}
}

func (b *Backend) handleDiagnosticNotification(params json.RawMessage) {
	var req struct {
		TabID         string                  `json:"tabId"`
		InstanceToken string                  `json:"instanceToken,omitempty"`
		Event         browser.DiagnosticEvent `json:"event"`
	}
	if err := json.Unmarshal(params, &req); err != nil || strings.TrimSpace(req.TabID) == "" {
		return
	}

	ev := browser.SanitizeDiagnosticEvent(req.Event)
	b.mu.RLock()
	token := req.InstanceToken
	if token == "" {
		if tab, ok := b.tabs[req.TabID]; ok {
			token = tab.instanceToken
		}
	}
	cfgCb := b.cfg.OnDiagnostic
	extraCb := b.onDiagnostic
	b.mu.RUnlock()

	if extraCb != nil {
		extraCb(req.TabID, token, ev)
		return
	}
	if cfgCb != nil {
		cfgCb(req.TabID, token, ev)
	}
}

func (b *Backend) requireInitialized() error {
	b.mu.RLock()
	init := b.initialized
	b.mu.RUnlock()
	if !init {
		return browser.NewError(browser.ErrEngineNotInstalled, "Electron browser backend is not initialized")
	}
	return nil
}

func (b *Backend) requireTab(tabID string) error {
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return nil
}

func (b *Backend) urlPolicy() *browser.URLPolicy {
	b.mu.RLock()
	policy := b.cfg.URLPolicy
	b.mu.RUnlock()
	if policy == nil {
		return browser.NewURLPolicy()
	}
	return policy
}

func (b *Backend) engineID() browser.EngineID {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.engineIDLocked()
}

func (b *Backend) engineIDLocked() browser.EngineID {
	if b.cfg.EngineID != "" {
		return b.cfg.EngineID
	}
	return browser.EngineChromium
}

func normalizeBounds(in *browser.ViewportRect) browser.ViewportRect {
	if in == nil {
		return browser.ViewportRect{Width: 1024, Height: 768, DeviceScaleFactor: 1}
	}
	out := *in
	if out.Width < 0 {
		out.Width = 0
	}
	if out.Height < 0 {
		out.Height = 0
	}
	if out.DeviceScaleFactor <= 0 {
		out.DeviceScaleFactor = 1
	}
	return out
}

func sameOriginURL(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	sa, sb := strings.ToLower(ua.Scheme), strings.ToLower(ub.Scheme)
	if sa != sb || (sa != "http" && sa != "https") {
		return false
	}
	ha, hb := strings.ToLower(ua.Hostname()), strings.ToLower(ub.Hostname())
	if ha == "" || ha != hb {
		return false
	}
	portA, portB := ua.Port(), ub.Port()
	if portA == "" {
		if sa == "http" {
			portA = "80"
		} else {
			portA = "443"
		}
	}
	if portB == "" {
		if sb == "http" {
			portB = "80"
		} else {
			portB = "443"
		}
	}
	return portA == portB
}
