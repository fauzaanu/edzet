package cef

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser"
	"edzet/internal/model"
)

// Compile-time check that *cef.Backend implements browser.Backend.
var _ browser.Backend = (*Backend)(nil)

// PopupDisposition mirrors CEF's window open disposition for OnBeforePopup.
type PopupDisposition string

const (
	PopupDispositionNewForegroundTab PopupDisposition = "new_foreground_tab"
	PopupDispositionNewBackgroundTab PopupDisposition = "new_background_tab"
	PopupDispositionNewPopup         PopupDisposition = "new_popup"
	PopupDispositionNewWindow        PopupDisposition = "new_window"
	PopupDispositionCurrentTab       PopupDisposition = "current_tab"
)

// PopupAction specifies how OnBeforePopup handles a popup request.
type PopupAction string

const (
	PopupActionBlock     PopupAction = "block"
	PopupActionNewTab    PopupAction = "new_tab"
	PopupActionOAuthTab  PopupAction = "oauth_tab"
	PopupActionNavigate  PopupAction = "navigate"
)

// PopupDecision is returned by OnBeforePopup to direct tab creation while
// preserving the parent tab's RequestContext/ProfileID.
type PopupDecision struct {
	Action         PopupAction `json:"action"`
	ProfileID      string      `json:"profileId,omitempty"`
	TargetURL      string      `json:"targetUrl,omitempty"`
	PreserveOpener bool        `json:"preserveOpener,omitempty"`
	Reason         string      `json:"reason,omitempty"`
}

// RequestContextState tracks a CEF RequestContext bound to a single profile.
type RequestContextState struct {
	ProfileID string `json:"profileId"`
	CachePath string `json:"cachePath"`
	Ephemeral bool   `json:"ephemeral"`
	Generation uint64 `json:"generation"`
	TabCount  int    `json:"tabCount"`
}

// LoadStatus reports the dynamic CEF runtime loading state.
type LoadStatus struct {
	Loaded          bool   `json:"loaded"`
	Initialized     bool   `json:"initialized"`
	RuntimeDir      string `json:"runtimeDir,omitempty"`
	FrameworkPath   string `json:"frameworkPath,omitempty"`
	HelperPath      string `json:"helperPath,omitempty"`
	ChromiumVersion string `json:"chromiumVersion,omitempty"`
	UserAgent       string `json:"userAgent"`
	HasLoadSymbol   bool   `json:"hasLoadSymbol"`
	HasPumpSymbol   bool   `json:"hasPumpSymbol"`
	LastError       string `json:"lastError,omitempty"`
}

// TabViewState captures native child-view geometry, DPR, and visibility for a tab.
type TabViewState struct {
	TabID             string               `json:"tabId"`
	ProfileID         string               `json:"profileId"`
	ChildViewHandle   uintptr              `json:"childViewHandle"`
	Bounds            browser.ViewportRect `json:"bounds"`
	DeviceScaleFactor float64              `json:"deviceScaleFactor"`
	Visible           bool                 `json:"visible"`
	URL               string               `json:"url"`
	Zoom              float64              `json:"zoom"`
	Muted             bool                 `json:"muted"`
	Appearance        browser.Appearance   `json:"appearance"`
	Viewport          browser.ViewportSetting `json:"viewport"`
	DevToolsEndpoint  string               `json:"devToolsEndpoint,omitempty"`
}

// BackendOptions configures a cef.Backend.
type BackendOptions struct {
	Loader          Loader
	GOOS            string
	GOARCH          string
	ChromiumVersion string
	// SkipAppProtocolHook skips installing the macOS NSApplication hook in Init.
	SkipAppProtocolHook bool
}

type cefTab struct {
	state            browser.TabState
	viewHandle       uintptr
	bounds           browser.ViewportRect
	dpr              float64
	devToolsEndpoint string
	history          []string
	historyIndex     int
	dialog           *browser.DialogState
}

// Backend implements browser.Backend backed by a dynamically loaded CEF
// Chrome-runtime library with zero link-time CEF dependency.
type Backend struct {
	loader              Loader
	goos                string
	goarch              string
	skipAppProtocolHook bool

	mu              sync.RWMutex
	loaded          bool
	handle          *RuntimeHandle
	cfg             browser.BackendConfig
	chromiumVersion string
	userAgent       string
	clientHints     map[string]string
	lastErr         string
	contexts        map[string]*RequestContextState
	tabs            map[string]*cefTab
}

// NewBackend creates a cef.Backend using the platform native loader (or
// opts.Loader in tests).
func NewBackend(opts BackendOptions) *Backend {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	chromiumVer := opts.ChromiumVersion
	if chromiumVer == "" {
		chromiumVer = browser.DefaultChromiumVersion
	}
	loader := opts.Loader
	if loader == nil {
		loader = newNativeLoader()
	}

	return &Backend{
		loader:              loader,
		goos:                goos,
		goarch:              goarch,
		skipAppProtocolHook: opts.SkipAppProtocolHook,
		chromiumVersion:     chromiumVer,
		userAgent:           BuildUserAgent(chromiumVer, goos, goarch),
		clientHints:         BuildClientHints(chromiumVer, goos, goarch),
		contexts:            make(map[string]*RequestContextState),
		tabs:                make(map[string]*cefTab),
	}
}

// LoadStatus returns the current dynamic load status of the CEF runtime.
func (b *Backend) LoadStatus() LoadStatus {
	b.mu.RLock()
	defer b.mu.RUnlock()
	st := LoadStatus{
		Loaded:          b.loaded,
		RuntimeDir:      b.cfg.RuntimeDir,
		FrameworkPath:   b.cfg.FrameworkPath,
		HelperPath:      b.cfg.HelperPath,
		ChromiumVersion: b.chromiumVersion,
		UserAgent:       b.userAgent,
		LastError:       b.lastErr,
	}
	if b.handle != nil {
		st.HasLoadSymbol = b.handle.HasLoadSymbol
		st.HasPumpSymbol = b.handle.HasPumpSymbol
		st.Initialized = b.handle.Initialized
	}
	return st
}

// UserAgent returns the configured Chrome-runtime User-Agent string.
func (b *Backend) UserAgent() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.userAgent
}

// ClientHints returns a copy of the matching Sec-CH-UA headers.
func (b *Backend) ClientHints() map[string]string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make(map[string]string, len(b.clientHints))
	maps.Copy(out, b.clientHints)
	return out
}

// RequestContext returns the tracked RequestContext state for profileID.
func (b *Backend) RequestContext(profileID string) (RequestContextState, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	ctx, ok := b.contexts[profileID]
	if !ok {
		return RequestContextState{}, false
	}
	return *ctx, true
}

// TabView returns the tracked child-view bounds, DPR, and visibility for tabID.
func (b *Backend) TabView(tabID string) (TabViewState, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return TabViewState{}, false
	}
	return TabViewState{
		TabID:             tab.state.ID,
		ProfileID:         tab.state.ProfileID,
		ChildViewHandle:   tab.viewHandle,
		Bounds:            tab.bounds,
		DeviceScaleFactor: tab.dpr,
		Visible:           tab.state.Visible,
		URL:               tab.state.URL,
		Zoom:              tab.state.Zoom,
		Muted:             tab.state.Muted,
		Appearance:        tab.state.Appearance,
		Viewport:          tab.state.Viewport,
		DevToolsEndpoint:  tab.devToolsEndpoint,
	}, true
}

// SetDevToolsEndpoint sets the DevTools WebSocket endpoint for tabID (used by
// the native CEF target attachment or tests).
func (b *Backend) SetDevToolsEndpoint(tabID, endpoint string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.devToolsEndpoint = endpoint
	return nil
}

// Init dynamically loads the on-demand CEF runtime library. If the runtime
// archive has not been installed yet, it returns browser.ErrEngineNotInstalled.
func (b *Backend) Init(ctx context.Context, cfg browser.BackendConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.Lock()
	if b.loaded {
		b.mu.Unlock()
		return nil
	}
	b.mu.Unlock()

	if cfg.FrameworkPath == "" {
		err := browser.NewError(browser.ErrEngineNotInstalled, "Edzet Browser runtime is not installed")
		b.recordLoadError(err)
		return err
	}
	if _, statErr := os.Stat(cfg.FrameworkPath); statErr != nil {
		err := browser.NewError(browser.ErrEngineNotInstalled, "Edzet Browser runtime is not installed")
		b.recordLoadError(err)
		return err
	}

	if !b.skipAppProtocolHook {
		if err := InstallAppProtocolHook(); err != nil {
			b.recordLoadError(err)
			return err
		}
	}

	handle, err := b.loader.LoadRuntime(cfg.FrameworkPath, cfg.HelperPath)
	if err != nil {
		b.recordLoadError(err)
		return err
	}
	if handle == nil || !handle.Initialized {
		if handle != nil {
			_ = b.loader.UnloadRuntime(handle)
		}
		err := browser.NewError(model.ErrUnavailable, "CEF runtime library loaded without an initialized CEF context (cef_initialize has not succeeded)")
		b.recordLoadError(err)
		return err
	}

	chromiumVer := cfg.ChromiumVersion
	if chromiumVer == "" {
		chromiumVer = b.chromiumVersion
	}

	b.mu.Lock()
	b.loaded = true
	b.handle = handle
	b.cfg = cfg
	b.chromiumVersion = chromiumVer
	b.userAgent = BuildUserAgent(chromiumVer, b.goos, b.goarch)
	b.clientHints = BuildClientHints(chromiumVer, b.goos, b.goarch)
	b.lastErr = ""
	b.mu.Unlock()

	b.schedulePump(0)
	return nil
}

func (b *Backend) schedulePump(delayMs int64) {
	b.mu.RLock()
	ready := b.loaded && b.handle != nil && b.handle.Initialized
	b.mu.RUnlock()
	if !ready {
		return
	}
	b.loader.ScheduleMessagePumpWork(delayMs)
}

// Shutdown destroys any remaining child views, clears RequestContext state, and
// unloads the dynamic CEF runtime handle.
func (b *Backend) Shutdown(_ context.Context) error {
	b.mu.Lock()
	tabs := b.tabs
	b.tabs = make(map[string]*cefTab)
	b.contexts = make(map[string]*RequestContextState)
	handle := b.handle
	b.handle = nil
	b.loaded = false
	b.mu.Unlock()

	var firstErr error
	for _, tab := range tabs {
		if tab.viewHandle != 0 {
			if err := b.loader.DestroyChildView(tab.viewHandle); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	if handle != nil {
		if err := b.loader.UnloadRuntime(handle); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// OnBeforeBrowse enforces URLPolicy confinement for top-level and frame
// navigations inside CEF.
func (b *Backend) OnBeforeBrowse(_ string, rawURL string, _ bool) error {
	policy := b.urlPolicy()
	_, err := policy.ValidateNavigationURL(rawURL)
	return err
}

// OnBeforeResourceLoad enforces URLPolicy confinement for subresource requests
// (fetch, XHR, scripts, stylesheets, images, WebSockets) so web pages can never
// probe Edzet's internal MCP loopback server or local files.
func (b *Backend) OnBeforeResourceLoad(_ string, rawURL, _ string) error {
	policy := b.urlPolicy()
	return policy.ValidateResourceURL(rawURL)
}

// OnBeforePopup enforces URL confinement and Edzet's OAuth popup/tab policy:
//   - Blocked schemes and Edzet's loopback MCP origin are always refused.
//   - OAuth/SSO popups open as a managed OAuth tab sharing the parent tab's
//     RequestContext (so cookies and login state stay in the same profile).
//   - User-gesture popups and new tabs open as managed tabs in the parent profile.
//   - Unsolicited non-gesture popups are blocked.
func (b *Backend) OnBeforePopup(parentTabID, targetURL string, disposition PopupDisposition, userGesture bool) (PopupDecision, error) {
	validated, err := b.urlPolicy().ValidateNavigationURL(targetURL)
	if err != nil {
		return PopupDecision{
			Action: PopupActionBlock,
			Reason: err.Error(),
		}, err
	}

	b.mu.RLock()
	parent, ok := b.tabs[parentTabID]
	profileID := browser.DefaultProfileID
	if ok {
		profileID = parent.state.ProfileID
	}
	b.mu.RUnlock()

	if isLikelyOAuthURL(validated) {
		return PopupDecision{
			Action:         PopupActionOAuthTab,
			ProfileID:      profileID,
			TargetURL:      validated,
			PreserveOpener: true,
			Reason:         "OAuth flow routed to managed tab in parent profile",
		}, nil
	}

	if disposition == PopupDispositionCurrentTab {
		return PopupDecision{
			Action:    PopupActionNavigate,
			ProfileID: profileID,
			TargetURL: validated,
		}, nil
	}

	if !userGesture && (disposition == PopupDispositionNewPopup || disposition == PopupDispositionNewWindow) {
		return PopupDecision{
			Action:    PopupActionBlock,
			ProfileID: profileID,
			TargetURL: validated,
			Reason:    "unsolicited popup blocked without user gesture",
		}, nil
	}

	return PopupDecision{
		Action:         PopupActionNewTab,
		ProfileID:      profileID,
		TargetURL:      validated,
		PreserveOpener: disposition == PopupDispositionNewPopup,
	}, nil
}

func (b *Backend) OpenTab(ctx context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.TabState{}, err
	}
	if err := ctx.Err(); err != nil {
		return browser.TabState{}, err
	}

	targetURL := req.URL
	if targetURL == "" {
		targetURL = "about:blank"
	}
	validated, err := b.urlPolicy().ValidateNavigationURL(targetURL)
	if err != nil {
		return browser.TabState{}, err
	}

	bounds := normalizeBounds(req.Bounds)
	var childHandle uintptr
	if b.parentHandle() != 0 {
		h, err := b.loader.CreateChildView(b.parentHandle(), bounds)
		if err != nil {
			return browser.TabState{}, err
		}
		childHandle = h
		_ = b.loader.SetChildViewVisible(childHandle, req.Visible)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	tabState := browser.TabState{
		ID:         req.TabID,
		ProfileID:  req.ProfileID,
		URL:        validated,
		Status:     browser.NavStatusIdle,
		Zoom:       req.Zoom,
		Appearance: req.Appearance,
		Viewport:   req.Viewport,
		Visible:    req.Visible,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	bCopy := bounds
	tabState.Bounds = &bCopy

	b.mu.Lock()
	rc := b.ensureRequestContextLocked(req.ProfileID, req.ProfileDir, req.Ephemeral)
	rc.TabCount++
	b.tabs[req.TabID] = &cefTab{
		state:        tabState,
		viewHandle:   childHandle,
		bounds:       bounds,
		dpr:          bounds.DeviceScaleFactor,
		history:      []string{validated},
		historyIndex: 0,
	}
	b.mu.Unlock()

	b.schedulePump(0)
	return tabState, nil
}

func (b *Backend) CloseTab(_ context.Context, tabID string) error {
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	delete(b.tabs, tabID)
	if rc, exists := b.contexts[tab.state.ProfileID]; exists && rc.TabCount > 0 {
		rc.TabCount--
		if rc.Ephemeral && rc.TabCount == 0 {
			delete(b.contexts, tab.state.ProfileID)
		}
	}
	viewHandle := tab.viewHandle
	b.mu.Unlock()

	if viewHandle != 0 {
		return b.loader.DestroyChildView(viewHandle)
	}
	return nil
}

func (b *Backend) Navigate(ctx context.Context, tabID, rawURL string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := b.OnBeforeBrowse(tabID, rawURL, true); err != nil {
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
	if tab.historyIndex < len(tab.history)-1 {
		tab.history = tab.history[:tab.historyIndex+1]
	}
	tab.history = append(tab.history, validated)
	tab.historyIndex = len(tab.history) - 1
	tab.state.URL = validated
	tab.state.Status = browser.NavStatusLoading
	tab.state.CanGoBack = tab.historyIndex > 0
	tab.state.CanGoForward = false
	onEvent := b.cfg.OnTabEvent
	canBack := tab.state.CanGoBack
	canFwd := tab.state.CanGoForward
	b.mu.Unlock()

	b.schedulePump(0)
	if onEvent != nil {
		onEvent(browser.TabEvent{
			Kind:         browser.TabEventNavigated,
			TabID:        tabID,
			URL:          validated,
			Status:       browser.NavStatusLoaded,
			CanGoBack:    &canBack,
			CanGoForward: &canFwd,
		})
	}
	return nil
}

func (b *Backend) Reload(_ context.Context, tabID string, _ bool) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Status = browser.NavStatusLoading
	b.mu.Unlock()
	b.schedulePump(0)
	return nil
}

func (b *Backend) Stop(_ context.Context, tabID string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Status = browser.NavStatusIdle
	b.mu.Unlock()
	return nil
}

func (b *Backend) GoBack(_ context.Context, tabID string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	if tab.historyIndex > 0 {
		tab.historyIndex--
		tab.state.URL = tab.history[tab.historyIndex]
		tab.state.CanGoBack = tab.historyIndex > 0
		tab.state.CanGoForward = tab.historyIndex < len(tab.history)-1
	}
	b.mu.Unlock()
	b.schedulePump(0)
	return nil
}

func (b *Backend) GoForward(_ context.Context, tabID string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	if tab.historyIndex < len(tab.history)-1 {
		tab.historyIndex++
		tab.state.URL = tab.history[tab.historyIndex]
		tab.state.CanGoBack = tab.historyIndex > 0
		tab.state.CanGoForward = tab.historyIndex < len(tab.history)-1
	}
	b.mu.Unlock()
	b.schedulePump(0)
	return nil
}

func (b *Backend) SetZoom(_ context.Context, tabID string, zoom float64) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Zoom = zoom
	return nil
}

func (b *Backend) SetMuted(_ context.Context, tabID string, muted bool) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Muted = muted
	return nil
}

func (b *Backend) SetAppearance(_ context.Context, tabID string, appearance browser.Appearance) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Appearance = appearance
	return nil
}

func (b *Backend) SetViewport(_ context.Context, tabID string, viewport browser.ViewportSetting) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Viewport = viewport
	if viewport.DeviceScaleFactor > 0 {
		tab.dpr = viewport.DeviceScaleFactor
	}
	return nil
}

func (b *Backend) SetBounds(_ context.Context, tabID string, bounds browser.ViewportRect) error {
	if err := b.requireLoaded(); err != nil {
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
	tab.dpr = norm.DeviceScaleFactor
	bCopy := norm
	tab.state.Bounds = &bCopy
	viewHandle := tab.viewHandle
	b.mu.Unlock()

	if viewHandle != 0 {
		return b.loader.SetChildViewBounds(viewHandle, norm)
	}
	return nil
}

func (b *Backend) SetVisible(_ context.Context, tabID string, visible bool) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Visible = visible
	viewHandle := tab.viewHandle
	b.mu.Unlock()

	if viewHandle != 0 {
		return b.loader.SetChildViewVisible(viewHandle, visible)
	}
	return nil
}

func (b *Backend) FindInPage(_ context.Context, tabID, _ string, _, _ bool) (browser.FindResult, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.FindResult{}, err
	}
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.FindResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return browser.FindResult{Final: true}, nil
}

func (b *Backend) DevToolsEndpoint(_ context.Context, tabID string) (string, error) {
	if err := b.requireLoaded(); err != nil {
		return "", err
	}
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.RUnlock()
		return "", browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	endpoint := tab.devToolsEndpoint
	b.mu.RUnlock()
	return endpoint, nil
}

func (b *Backend) Snapshot(_ context.Context, tabID string, _ browser.SnapshotOptions) (browser.SnapshotResult, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.SnapshotResult{}, err
	}
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.RUnlock()
		return browser.SnapshotResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	res := browser.SnapshotResult{
		TabID:      tabID,
		URL:        tab.state.URL,
		Title:      tab.state.Title,
		CapturedAt: time.Now().UTC().Format(time.RFC3339),
	}
	b.mu.RUnlock()
	return res, nil
}

func (b *Backend) Act(_ context.Context, tabID string, _ browser.ActionRequest) (browser.ActionResult, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.ActionResult{}, err
	}
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.ActionResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return browser.ActionResult{}, browser.NewError(model.ErrUnavailable, "CDP automation provider is not attached to this CEF tab")
}

func (b *Backend) WaitFor(_ context.Context, tabID string, _ browser.WaitRequest) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return browser.NewError(model.ErrUnavailable, "CDP automation provider is not attached to this CEF tab")
}

func (b *Backend) Evaluate(_ context.Context, tabID string, _ browser.EvalRequest) (browser.EvalResult, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.EvalResult{}, err
	}
	b.mu.RLock()
	_, ok := b.tabs[tabID]
	b.mu.RUnlock()
	if !ok {
		return browser.EvalResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	return browser.EvalResult{}, browser.NewError(model.ErrUnavailable, "CDP automation provider is not attached to this CEF tab")
}

func (b *Backend) HandleDialog(_ context.Context, tabID string, _ bool, _ string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	tab, ok := b.tabs[tabID]
	if !ok {
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.dialog = nil
	tab.state.Dialog = nil
	return nil
}

func (b *Backend) ClearProfileData(_ context.Context, profileID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if rc, ok := b.contexts[profileID]; ok {
		rc.Generation++
	}
	return nil
}

func (b *Backend) ensureRequestContextLocked(profileID, profileDir string, ephemeral bool) *RequestContextState {
	if rc, ok := b.contexts[profileID]; ok {
		return rc
	}
	cachePath := profileDir
	if ephemeral || profileID == browser.IncognitoProfileID {
		cachePath = ""
		ephemeral = true
	}
	rc := &RequestContextState{
		ProfileID:  profileID,
		CachePath:  cachePath,
		Ephemeral:  ephemeral,
		Generation: 1,
	}
	b.contexts[profileID] = rc
	return rc
}

func (b *Backend) requireLoaded() error {
	b.mu.RLock()
	loaded := b.loaded
	b.mu.RUnlock()
	if !loaded {
		return browser.NewError(browser.ErrEngineNotInstalled, "CEF browser runtime is not initialized")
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

func (b *Backend) parentHandle() uintptr {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.cfg.ParentWindowHandle
}

func (b *Backend) recordLoadError(err error) {
	b.mu.Lock()
	b.lastErr = browser.RedactError(err)
	b.mu.Unlock()
}

func normalizeBounds(in *browser.ViewportRect) browser.ViewportRect {
	if in == nil {
		return browser.ViewportRect{DeviceScaleFactor: 1.0}
	}
	out := *in
	if out.Width < 0 {
		out.Width = 0
	}
	if out.Height < 0 {
		out.Height = 0
	}
	if out.DeviceScaleFactor <= 0 {
		out.DeviceScaleFactor = 1.0
	}
	return out
}

var oauthHosts = []string{
	"accounts.google.com",
	"login.microsoftonline.com",
	"login.live.com",
	"appleid.apple.com",
	"auth0.com",
	"okta.com",
	"accounts.spotify.com",
	"discord.com",
}

func isLikelyOAuthURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, oh := range oauthHosts {
		if host == oh || strings.HasSuffix(host, "."+oh) {
			return true
		}
	}
	lowerPath := strings.ToLower(u.Path)
	if strings.Contains(lowerPath, "/oauth") ||
		strings.Contains(lowerPath, "/authorize") ||
		strings.Contains(lowerPath, "/oidc") ||
		strings.Contains(lowerPath, "/sso/") {
		return true
	}
	q := u.Query()
	return q.Get("client_id") != "" && (q.Get("redirect_uri") != "" || q.Get("response_type") != "")
}
