package cef

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"edzet/internal/browser"
	"edzet/internal/browser/cdp"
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

// PopupDecision is returned by OnBeforePopup to direct tab creation.
type PopupDecision struct {
	Action         PopupAction `json:"action"`
	TargetURL      string      `json:"targetUrl,omitempty"`
	PreserveOpener bool        `json:"preserveOpener,omitempty"`
	Reason         string      `json:"reason,omitempty"`
}

// RequestContextState tracks CEF's default RequestContext state.
type RequestContextState struct {
	CachePath  string `json:"cachePath"`
	Generation uint64 `json:"generation"`
	TabCount   int    `json:"tabCount"`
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
	TabID             string                    `json:"tabId"`
	ChildViewHandle   uintptr                   `json:"childViewHandle"`
	Bounds            browser.ViewportRect      `json:"bounds"`
	DeviceScaleFactor float64                   `json:"deviceScaleFactor"`
	Visible           bool                      `json:"visible"`
	URL               string                    `json:"url"`
	Zoom              float64                   `json:"zoom"`
	Muted             bool                      `json:"muted"`
	Appearance        browser.Appearance        `json:"appearance"`
	Viewport          browser.ViewportSetting   `json:"viewport"`
	DevToolsEndpoint  string                    `json:"devToolsEndpoint,omitempty"`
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
	checkFile         func() error
	instanceToken     string
	state             browser.TabState
	browserID         int
	viewHandle        uintptr
	bounds            browser.ViewportRect
	dpr               float64
	devToolsEndpoint  string
	history           []string
	historyIndex      int
	dialog            *browser.DialogState
	lastFindQuery     string
	lastFindMatchCase bool
	lastFindResult    browser.FindResult
	layoutEpoch       uint64
	layoutCSSW        float64
	layoutCSSH        float64
	layoutValid       bool
}

// Backend implements browser.Backend backed by a dynamically loaded CEF
// Chrome-runtime library with zero link-time CEF dependency.
type Backend struct {
	loader              Loader
	goos                string
	goarch              string
	skipAppProtocolHook bool
	httpClient          *http.Client

	mu              sync.RWMutex
	loaded          bool
	handle          *RuntimeHandle
	liveBridge      LiveBridge
	remoteDebugPort int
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
		httpClient:          &http.Client{Timeout: 2 * time.Second},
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

// A system browser engine supplies its own in-process DevTools channel.
// It requires neither an installed CEF archive nor a remote debugging port.
type systemWebView interface {
	dialCDP(ctx context.Context, tabID string) (cdp.Transport, error)
}

// Init loads the installed runtime or the platform's system webview.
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

	_, system := b.loader.(systemWebView)
	if system {
		if b.goos != "windows" || cfg.FrameworkPath != "WebView2" {
			err := browser.NewError(browser.ErrEngineNotInstalled, "Edzet Browser requires the Windows WebView2 runtime")
			b.recordLoadError(err)
			return err
		}
	} else {
		if _, statErr := os.Stat(cfg.FrameworkPath); statErr != nil {
			err := browser.NewError(browser.ErrEngineNotInstalled, "Edzet Browser runtime is not installed")
			b.recordLoadError(err)
			return err
		}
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

	chromiumVer := cfg.ChromiumVersion
	if chromiumVer == "" {
		chromiumVer = b.chromiumVersion
	}
	userAgent := BuildUserAgent(chromiumVer, b.goos, b.goarch)
	clientHints := BuildClientHints(chromiumVer, b.goos, b.goarch)

	var (
		liveBridge      LiveBridge
		remoteDebugPort int
	)
	if bridge, ok := b.loader.(LiveBridge); ok {
		if !system {
			remoteDebugPort, err = pickLoopbackPort()
			if err != nil {
				_ = b.loader.UnloadRuntime(handle)
				b.recordLoadError(err)
				return err
			}
		}
		rootCache := strings.TrimSpace(cfg.ProfilesRoot)
		if rootCache != "" {
			if mkErr := os.MkdirAll(rootCache, 0o700); mkErr != nil {
				_ = b.loader.UnloadRuntime(handle)
				b.recordLoadError(mkErr)
				return mkErr
			}
		}

		// Store cfg before InitCEF so policy/event callbacks see it immediately.
		b.mu.Lock()
		b.cfg = cfg
		b.chromiumVersion = chromiumVer
		b.userAgent = userAgent
		b.clientHints = clientHints
		b.mu.Unlock()

		initCfg := LiveInitConfig{
			RuntimeDir:      cfg.RuntimeDir,
			FrameworkDir:    filepath.Dir(cfg.FrameworkPath),
			HelperPath:      cfg.HelperPath,
			RootCachePath:   rootCache,
			UserAgent:       userAgent,
			RemoteDebugPort: remoteDebugPort,
		}
		if initErr := bridge.InitCEF(handle, initCfg, b.buildLiveCallbacks()); initErr != nil {
			_ = b.loader.UnloadRuntime(handle)
			b.recordLoadError(initErr)
			return initErr
		}
		liveBridge = bridge
	} else if handle == nil || !handle.Initialized {
		if handle != nil {
			_ = b.loader.UnloadRuntime(handle)
		}
		err := browser.NewError(model.ErrUnavailable, "CEF runtime library loaded without an initialized CEF context (cef_initialize has not succeeded)")
		b.recordLoadError(err)
		return err
	}

	b.mu.Lock()
	b.loaded = true
	b.handle = handle
	b.liveBridge = liveBridge
	b.remoteDebugPort = remoteDebugPort
	b.cfg = cfg
	b.chromiumVersion = chromiumVer
	b.userAgent = userAgent
	b.clientHints = clientHints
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
	live := b.liveBridge
	b.liveBridge = nil
	b.remoteDebugPort = 0
	b.loaded = false
	b.mu.Unlock()

	var firstErr error
	if live != nil {
		if err := live.ShutdownCEF(); err != nil && firstErr == nil {
			firstErr = err
		}
	} else {
		for _, tab := range tabs {
			if tab.viewHandle != 0 {
				if err := b.loader.DestroyChildView(tab.viewHandle); err != nil && firstErr == nil {
					firstErr = err
				}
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

// OnBeforeResourceLoad enforces URLPolicy confinement FIRST (strict security
// invariant so pages can never probe Edzet's internal MCP loopback server or
// local files), and THEN delegates to the optional built-in ad blocker check.
func (b *Backend) OnBeforeResourceLoad(tabID, rawURL, resourceType string) error {
	policy := b.urlPolicy()
	if err := policy.ValidateResourceURL(rawURL); err != nil {
		return err
	}
	b.mu.RLock()
	onAdBlock := b.cfg.OnAdBlockCheck
	var pageURL string
	if tab, ok := b.tabs[tabID]; ok {
		pageURL = tab.state.URL
	}
	b.mu.RUnlock()
	if onAdBlock != nil && onAdBlock(tabID, rawURL, pageURL, resourceType) {
		return browser.NewError(browser.ErrURLBlocked, "request blocked by built-in ad blocker")
	}
	return nil
}

// OnContextMenuAddNote forwards a right-click "Add note here" context menu
// command at viewport DIP coordinates (x, y) to BackendConfig.OnContextMenuAddNote.
func (b *Backend) OnContextMenuAddNote(tabID string, x, y int) {
	b.mu.RLock()
	cb := b.cfg.OnContextMenuAddNote
	b.mu.RUnlock()
	if cb != nil {
		cb(tabID, x, y)
	}
}

// OnBeforeDownload enforces URLPolicy confinement (http:// and https:// only,
// blocking file://, javascript:, and Edzet's internal MCP loopback origin) and
// asks BackendConfig.OnBeforeDownload to reserve a sanitized, collision-free
// destination path inside the open vault's assets/ directory.
func (b *Backend) OnBeforeDownload(tabID, downloadURL, suggestedName string) (string, bool) {
	if _, err := b.urlPolicy().ValidateDownloadURL(downloadURL); err != nil {
		return "", false
	}
	b.mu.RLock()
	cb := b.cfg.OnBeforeDownload
	b.mu.RUnlock()
	if cb == nil {
		return "", false
	}
	destPath, allow := cb(tabID, downloadURL, suggestedName)
	cleaned := strings.TrimSpace(destPath)
	if !allow || cleaned == "" || strings.ContainsRune(cleaned, 0) || !filepath.IsAbs(cleaned) {
		return "", false
	}
	return filepath.Clean(cleaned), true
}

// OnDownloadUpdated forwards native CEF download completion and cancellation
// updates to BackendConfig.OnDownloadUpdated.
func (b *Backend) OnDownloadUpdated(tabID, fullPath, state string, receivedBytes int64) {
	b.mu.RLock()
	cb := b.cfg.OnDownloadUpdated
	b.mu.RUnlock()
	if cb != nil {
		cb(tabID, fullPath, state, receivedBytes)
	}
}

// OnBeforePopup enforces URL confinement and Edzet's OAuth popup/tab policy:
//   - Blocked schemes and Edzet's loopback MCP origin are always refused.
//   - OAuth/SSO popups open as a managed OAuth tab sharing the default
//     RequestContext (so cookies and login state stay in the same session).
//   - User-gesture popups and new tabs open as managed tabs.
//   - Unsolicited non-gesture popups are blocked.
func (b *Backend) OnBeforePopup(_ string, targetURL string, disposition PopupDisposition, userGesture bool) (PopupDecision, error) {
	validated, err := b.urlPolicy().ValidateNavigationURL(targetURL)
	if err != nil {
		return PopupDecision{
			Action: PopupActionBlock,
			Reason: err.Error(),
		}, err
	}

	if isLikelyOAuthURL(validated) {
		return PopupDecision{
			Action:         PopupActionOAuthTab,
			TargetURL:      validated,
			PreserveOpener: true,
			Reason:         "OAuth flow routed to managed tab",
		}, nil
	}

	if disposition == PopupDispositionCurrentTab {
		return PopupDecision{
			Action:    PopupActionNavigate,
			TargetURL: validated,
		}, nil
	}

	if !userGesture && (disposition == PopupDispositionNewPopup || disposition == PopupDispositionNewWindow) {
		return PopupDecision{
			Action:    PopupActionBlock,
			TargetURL: validated,
			Reason:    "unsolicited popup blocked without user gesture",
		}, nil
	}

	return PopupDecision{
		Action:         PopupActionNewTab,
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
	live := b.currentLiveBridge()

	now := time.Now().UTC().Format(time.RFC3339)
	tabState := browser.TabState{
		ID:         req.TabID,
		URL:        validated,
		Status:     browser.NavStatusIdle,
		Zoom:       req.Zoom,
		Appearance: req.Appearance,
		Viewport:   req.Viewport,
		Visible:    req.Visible,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if live != nil && validated != "" && validated != "about:blank" {
		tabState.Status = browser.NavStatusLoading
	}
	bCopy := bounds
	tabState.Bounds = &bCopy

	var childHandle uintptr
	if live == nil && b.parentHandle() != 0 {
		h, err := b.loader.CreateChildView(b.parentHandle(), bounds)
		if err != nil {
			return browser.TabState{}, err
		}
		childHandle = h
		_ = b.loader.SetChildViewVisible(childHandle, req.Visible)
	}

	b.mu.Lock()
	rc := b.ensureRequestContextLocked(req.ProfileDir)
	rc.TabCount++
	b.tabs[req.TabID] = &cefTab{
		checkFile:     req.CheckFile,
		instanceToken: req.InstanceToken,
		state:         tabState,
		viewHandle:    childHandle,
		bounds:        bounds,
		dpr:           bounds.DeviceScaleFactor,
		history:       []string{validated},
		historyIndex:  0,
	}
	b.mu.Unlock()

	if live != nil {
		// Edzet Browser uses Chromium's single persistent global default
		// RequestContext opened at <rootCache>/Default during cef_initialize.
		openErr := live.OpenLiveTab(LiveTabConfig{
			TabID:              req.TabID,
			InstanceToken:      req.InstanceToken,
			ProfileID:          browser.DefaultProfileID,
			CachePath:          "",
			Ephemeral:          false,
			URL:                validated,
			ParentWindowHandle: b.parentHandle(),
			Bounds:             bounds,
			Visible:            req.Visible,
		})
		if openErr != nil {
			b.mu.Lock()
			delete(b.tabs, req.TabID)
			if r, ok := b.contexts[browser.DefaultProfileID]; ok && r.TabCount > 0 {
				r.TabCount--
			}
			b.mu.Unlock()
			return browser.TabState{}, openErr
		}
	}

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
	if rc, exists := b.contexts[browser.DefaultProfileID]; exists && rc.TabCount > 0 {
		rc.TabCount--
	}
	viewHandle := tab.viewHandle
	live := b.liveBridge
	b.mu.Unlock()

	if live != nil {
		return live.CloseLiveTab(tabID)
	}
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
	prevURL := tab.state.URL
	tab.state.URL = validated
	if !sameOriginURL(prevURL, validated) {
		tab.state.FaviconURL = ""
	}
	tab.state.Status = browser.NavStatusLoading
	tab.state.CanGoBack = tab.historyIndex > 0
	tab.state.CanGoForward = false
	onEvent := b.cfg.OnTabEvent
	canBack := tab.state.CanGoBack
	canFwd := tab.state.CanGoForward
	token := tab.instanceToken
	engineID := b.engineIDLocked()
	live := b.liveBridge
	b.mu.Unlock()

	if live != nil {
		if err := live.NavigateLiveTab(tabID, validated); err != nil {
			return err
		}
		b.schedulePump(0)
		return nil
	}

	b.schedulePump(0)
	if onEvent != nil {
		onEvent(browser.TabEvent{
			Kind:          browser.TabEventNavigated,
			TabID:         tabID,
			Engine:        engineID,
			InstanceToken: token,
			URL:           validated,
			Status:        browser.NavStatusLoaded,
			CanGoBack:     &canBack,
			CanGoForward:  &canFwd,
		})
	}
	return nil
}

func (b *Backend) Reload(_ context.Context, tabID string, ignoreCache bool) error {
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
	live := b.liveBridge
	b.mu.Unlock()
	if live != nil {
		if err := live.ReloadLiveTab(tabID, ignoreCache); err != nil {
			return err
		}
	}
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
	live := b.liveBridge
	b.mu.Unlock()
	if live != nil {
		return live.StopLiveTab(tabID)
	}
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
	live := b.liveBridge
	if live == nil && tab.historyIndex > 0 {
		prevURL := tab.state.URL
		tab.historyIndex--
		tab.state.URL = tab.history[tab.historyIndex]
		if !sameOriginURL(prevURL, tab.state.URL) {
			tab.state.FaviconURL = ""
		}
		tab.state.CanGoBack = tab.historyIndex > 0
		tab.state.CanGoForward = tab.historyIndex < len(tab.history)-1
	}
	b.mu.Unlock()
	if live != nil {
		if err := live.GoBackLiveTab(tabID); err != nil {
			return err
		}
	}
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
	live := b.liveBridge
	if live == nil && tab.historyIndex < len(tab.history)-1 {
		prevURL := tab.state.URL
		tab.historyIndex++
		tab.state.URL = tab.history[tab.historyIndex]
		if !sameOriginURL(prevURL, tab.state.URL) {
			tab.state.FaviconURL = ""
		}
		tab.state.CanGoBack = tab.historyIndex > 0
		tab.state.CanGoForward = tab.historyIndex < len(tab.history)-1
	}
	b.mu.Unlock()
	if live != nil {
		if err := live.GoForwardLiveTab(tabID); err != nil {
			return err
		}
	}
	b.schedulePump(0)
	return nil
}

func (b *Backend) SetZoom(_ context.Context, tabID string, zoom float64) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Zoom = zoom
	live := b.liveBridge
	b.mu.Unlock()
	if live != nil && zoom > 0 {
		zoomLevel := math.Log(zoom) / math.Log(1.2)
		return live.SetZoomLiveTab(tabID, zoomLevel)
	}
	return nil
}

func (b *Backend) SetMuted(_ context.Context, tabID string, muted bool) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.state.Muted = muted
	live := b.liveBridge
	b.mu.Unlock()
	if live != nil {
		return live.SetMutedLiveTab(tabID, muted)
	}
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
	live := b.liveBridge
	b.mu.Unlock()

	if live != nil {
		return live.SetBoundsLiveTab(tabID, norm)
	}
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
	live := b.liveBridge
	b.mu.Unlock()

	if live != nil {
		return live.SetVisibleLiveTab(tabID, visible)
	}
	if viewHandle != 0 {
		return b.loader.SetChildViewVisible(viewHandle, visible)
	}
	return nil
}

func (b *Backend) FindInPage(_ context.Context, tabID, query string, forward, matchCase bool) (browser.FindResult, error) {
	if err := b.requireLoaded(); err != nil {
		return browser.FindResult{}, err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.FindResult{}, browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	live := b.liveBridge
	findNext := tab.lastFindQuery == query && tab.lastFindMatchCase == matchCase && query != ""
	tab.lastFindQuery = query
	tab.lastFindMatchCase = matchCase
	if query == "" {
		tab.lastFindResult = browser.FindResult{Final: true}
	} else if !findNext {
		tab.lastFindResult = browser.FindResult{}
	}
	lastRes := tab.lastFindResult
	b.mu.Unlock()

	if live != nil {
		if query == "" {
			if err := live.StopFindLiveTab(tabID, true); err != nil {
				return browser.FindResult{}, err
			}
			return browser.FindResult{Final: true}, nil
		}
		if err := live.FindLiveTab(tabID, query, forward, matchCase, findNext); err != nil {
			return browser.FindResult{}, err
		}
		b.mu.RLock()
		if current, exists := b.tabs[tabID]; exists {
			lastRes = current.lastFindResult
		}
		b.mu.RUnlock()
		return lastRes, nil
	}
	return browser.FindResult{Final: true}, nil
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

// CDPProvider selects a transport once for this backend. System webviews
// use the opaque tab ID as their endpoint, never a network address.
func (b *Backend) CDPProvider() browser.CDPProvider {
	resolve := func(tabID string) (string, error) {
		return b.DevToolsEndpoint(context.Background(), tabID)
	}
	if system, ok := b.loader.(systemWebView); ok {
		return browser.NewCDPBridgeWithTransport(resolve, system.dialCDP)
	}
	return browser.NewCDPBridge(resolve)
}

func (b *Backend) DevToolsEndpoint(ctx context.Context, tabID string) (string, error) {
	if err := b.requireLoaded(); err != nil {
		return "", err
	}
	b.mu.RLock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.RUnlock()
		return "", browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	if _, system := b.loader.(systemWebView); system {
		b.mu.RUnlock()
		return tabID, nil
	}
	endpoint := tab.devToolsEndpoint
	port := b.remoteDebugPort
	tabURL := tab.state.URL
	tabTitle := tab.state.Title
	b.mu.RUnlock()

	if endpoint != "" {
		return endpoint, nil
	}
	if port <= 0 {
		return "", nil
	}

	resolved, err := b.discoverDevToolsEndpoint(ctx, port, tabID, tabURL, tabTitle)
	if err != nil || resolved == "" {
		return "", err
	}
	b.mu.Lock()
	if t, exists := b.tabs[tabID]; exists {
		t.devToolsEndpoint = resolved
	}
	b.mu.Unlock()
	return resolved, nil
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

func (b *Backend) HandleDialog(_ context.Context, tabID string, accept bool, promptText string) error {
	if err := b.requireLoaded(); err != nil {
		return err
	}
	b.mu.Lock()
	tab, ok := b.tabs[tabID]
	if !ok {
		b.mu.Unlock()
		return browser.NewError(model.ErrNotFound, fmt.Sprintf("tab %q not found", tabID))
	}
	tab.dialog = nil
	tab.state.Dialog = nil
	live := b.liveBridge
	b.mu.Unlock()

	if live != nil {
		return live.ResolveJSDialogLiveTab(tabID, accept, promptText)
	}
	return nil
}

func (b *Backend) ClearBrowsingData(_ context.Context) error {
	b.mu.Lock()
	if rc, ok := b.contexts[browser.DefaultProfileID]; ok {
		rc.Generation++
	}
	live := b.liveBridge
	b.mu.Unlock()
	if live != nil {
		return live.ClearProfileLive(browser.DefaultProfileID)
	}
	return nil
}

func (b *Backend) ensureRequestContextLocked(profileDir string) *RequestContextState {
	if rc, ok := b.contexts[browser.DefaultProfileID]; ok {
		return rc
	}
	rc := &RequestContextState{
		CachePath:  profileDir,
		Generation: 1,
	}
	b.contexts[browser.DefaultProfileID] = rc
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
	h := b.cfg.ParentWindowHandle
	provider := b.cfg.ParentWindowHandleProvider
	b.mu.RUnlock()
	if h != 0 {
		return h
	}
	if provider != nil {
		return provider()
	}
	return 0
}

func (b *Backend) currentLiveBridge() LiveBridge {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.liveBridge
}

func (b *Backend) engineIDLocked() browser.EngineID {
	if b.cfg.EngineID != "" {
		return b.cfg.EngineID
	}
	if b.goos == "windows" {
		return browser.EngineWebView2
	}
	return browser.EngineChromium
}

func (b *Backend) buildLiveCallbacks() LiveCallbacks {
	return LiveCallbacks{
		OnAfterCreated: func(tabID string, browserID int, viewHandle uintptr) {
			b.mu.Lock()
			if tab, ok := b.tabs[tabID]; ok {
				tab.browserID = browserID
				tab.viewHandle = viewHandle
			}
			b.mu.Unlock()
		},
		OnBeforeClose: func(tabID string) {
			b.mu.Lock()
			tab, existed := b.tabs[tabID]
			var token string
			if existed {
				token = tab.instanceToken
				delete(b.tabs, tabID)
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if existed && onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventClosed,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
				})
			}
		},
		OnAddressChange: func(tabID, newURL string) {
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				prevURL := tab.state.URL
				tab.state.URL = newURL
				if !sameOriginURL(prevURL, newURL) {
					tab.state.FaviconURL = ""
				}
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventNavigated,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					URL:           newURL,
				})
			}
		},
		OnTitleChange: func(tabID, title string) {
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.state.Title = title
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventTitle,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Title:         title,
				})
			}
		},
		OnFaviconChange: func(tabID, faviconURL string) {
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.state.FaviconURL = faviconURL
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventFavicon,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					FaviconURL:    faviconURL,
				})
			}
		},
		OnLoadingStateChange: func(tabID string, isLoading, canGoBack, canGoForward bool) {
			status := browser.NavStatusLoaded
			if isLoading {
				status = browser.NavStatusLoading
			}
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.state.Status = status
				tab.state.CanGoBack = canGoBack
				tab.state.CanGoForward = canGoForward
				if isLoading {
					tab.state.LastError = ""
				}
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				cb, cf := canGoBack, canGoForward
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventStatus,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Status:        status,
					CanGoBack:     &cb,
					CanGoForward:  &cf,
				})
			}
		},
		OnLoadError: func(tabID string, errorCode int, errorText, failedURL string) {
			msg := strings.TrimSpace(errorText)
			if msg == "" {
				msg = fmt.Sprintf("Failed to load page (CEF error %d)", errorCode)
			}
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.state.Status = browser.NavStatusError
				tab.state.LastError = msg
				if failedURL != "" {
					tab.state.URL = failedURL
				}
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventError,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					URL:           failedURL,
					Status:        browser.NavStatusError,
					Error:         msg,
				})
			}
		},
		OnBeforeBrowse: func(tabID, rawURL string, isMainFrame, userGesture, _ bool) bool {
			if !isMainFrame {
				// Subframes must still respect resource confinement (blocks MCP loopback & file://)
				// and the built-in ad blocker.
				return b.OnBeforeResourceLoad(tabID, rawURL, "subdocument") != nil
			}
			if b.OnBeforeBrowse(tabID, rawURL, userGesture) != nil {
				return true
			}
			// Native links and redirects bypass Manager.Navigate. The backend
			// registers the binding before the engine starts the first load.
			b.mu.RLock()
			tab := b.tabs[tabID]
			b.mu.RUnlock()
			return tab == nil || (tab.checkFile != nil && tab.checkFile() != nil)
		},
		OnBeforeResourceLoad: func(tabID, rawURL, resourceType string) bool {
			return b.OnBeforeResourceLoad(tabID, rawURL, resourceType) != nil
		},
		OnBeforePopup: func(tabID, targetURL string, disposition PopupDisposition, userGesture bool) bool {
			dec, err := b.OnBeforePopup(tabID, targetURL, disposition, userGesture)
			if err != nil || dec.Action == PopupActionBlock {
				return true // cancel popup
			}
			b.mu.RLock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
			}
			engineID := b.engineIDLocked()
			b.mu.RUnlock()
			switch dec.Action {
			case PopupActionNavigate:
				if live := b.currentLiveBridge(); live != nil {
					_ = live.NavigateLiveTab(tabID, dec.TargetURL)
				}
				return true
			case PopupActionOAuthTab:
				if disposition == PopupDispositionNewPopup && dec.PreserveOpener {
					// Allow native Alloy OAuth popup so window.opener.postMessage works seamlessly
					// while sharing the default RequestContext cookies.
					return false
				}
				b.dispatchPopupRequest(browser.PopupRequest{
					ParentTabID:    tabID,
					Engine:         engineID,
					InstanceToken:  token,
					URL:            dec.TargetURL,
					Background:     disposition == PopupDispositionNewBackgroundTab,
					IsOAuth:        true,
					PreserveOpener: dec.PreserveOpener,
				})
				return true
			default:
				b.dispatchPopupRequest(browser.PopupRequest{
					ParentTabID:    tabID,
					Engine:         engineID,
					InstanceToken:  token,
					URL:            dec.TargetURL,
					Background:     disposition == PopupDispositionNewBackgroundTab,
					IsOAuth:        false,
					PreserveOpener: dec.PreserveOpener,
				})
				return true
			}
		},
		OnRenderProcessTerminated: func(tabID string, status, errorCode int, errorText string) {
			reason := strings.TrimSpace(errorText)
			if reason == "" {
				reason = fmt.Sprintf("Renderer process terminated (status=%d, code=%d)", status, errorCode)
			}
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.state.Status = browser.NavStatusError
				tab.state.LastError = reason
				tab.devToolsEndpoint = ""
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			diag := browser.SanitizeDiagnosticEvent(browser.DiagnosticEvent{
				Kind:     browser.DiagRendererTerminated,
				Severity: "error",
				Summary:  reason,
			})
			if onEvent != nil {
				dCopy := diag
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventError,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Status:        browser.NavStatusError,
					Error:         reason,
					Diagnostic:    &dCopy,
				})
			}
		},
		OnFindResult: func(tabID string, count, activeMatch int, finalUpdate bool) {
			res := browser.FindResult{
				Count:       count,
				ActiveMatch: activeMatch,
				Final:       finalUpdate,
			}
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.lastFindResult = res
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				r := res
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventFind,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Find:          &r,
				})
			}
		},
		OnJSDialog: func(tabID, originURL, dialogType, message, defaultPrompt string) {
			d := browser.DialogState{
				Open:          true,
				Type:          dialogType,
				Message:       message,
				DefaultPrompt: defaultPrompt,
				URL:           originURL,
			}
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				dCopy := d
				tab.dialog = &dCopy
				tab.state.Dialog = &dCopy
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				dCopy := d
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventDialog,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Dialog:        &dCopy,
				})
			}
		},
		OnDialogClosed: func(tabID string) {
			b.mu.Lock()
			var token string
			if tab, ok := b.tabs[tabID]; ok {
				token = tab.instanceToken
				tab.dialog = nil
				tab.state.Dialog = nil
			}
			engineID := b.engineIDLocked()
			onEvent := b.cfg.OnTabEvent
			b.mu.Unlock()
			if onEvent != nil {
				onEvent(browser.TabEvent{
					Kind:          browser.TabEventDialog,
					TabID:         tabID,
					Engine:        engineID,
					InstanceToken: token,
					Dialog:        nil,
				})
			}
		},
		OnContextMenuAddNote: func(tabID string, x, y int) {
			b.OnContextMenuAddNote(tabID, x, y)
		},
		OnBeforeDownload: func(tabID, downloadURL, originalURL, suggestedName, mimeType string) (string, bool) {
			if strings.TrimSpace(originalURL) != "" && originalURL != downloadURL {
				if _, err := b.urlPolicy().ValidateDownloadURL(originalURL); err != nil {
					return "", false
				}
			}
			suggested := strings.TrimSpace(suggestedName)
			if suggested != "" && filepath.Ext(suggested) == "" && strings.TrimSpace(mimeType) != "" {
				suggested = browser.SanitizeDownloadFilename(suggested, mimeType)
			}
			return b.OnBeforeDownload(tabID, downloadURL, suggested)
		},
		OnDownloadUpdated: func(tabID, fullPath, state string, receivedBytes int64) {
			b.OnDownloadUpdated(tabID, fullPath, state, receivedBytes)
		},
	}
}

func (b *Backend) dispatchPopupRequest(req browser.PopupRequest) {
	b.mu.RLock()
	cb := b.cfg.OnPopupRequested
	b.mu.RUnlock()
	if cb != nil {
		go cb(req)
	}
}

type devToolsTarget struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func (b *Backend) discoverDevToolsEndpoint(ctx context.Context, port int, tabID, tabURL, tabTitle string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	listURL := fmt.Sprintf("http://127.0.0.1:%d/json/list", port)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, listURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("DevTools /json/list returned HTTP %d", resp.StatusCode)
	}
	var targets []devToolsTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return "", err
	}

	// Collect endpoints already assigned to other tabs so multiple tabs at the
	// same URL don't alias onto the same WebSocket target.
	assigned := make(map[string]bool)
	b.mu.RLock()
	for id, t := range b.tabs {
		if id != tabID && t.devToolsEndpoint != "" {
			assigned[t.devToolsEndpoint] = true
		}
	}
	b.mu.RUnlock()

	var candidates []devToolsTarget
	for _, tgt := range targets {
		if tgt.Type != "page" || tgt.WebSocketDebuggerURL == "" {
			continue
		}
		if !isLoopbackWSURL(tgt.WebSocketDebuggerURL) {
			continue
		}
		if assigned[tgt.WebSocketDebuggerURL] {
			continue
		}
		candidates = append(candidates, tgt)
	}

	for _, tgt := range candidates {
		if tabURL != "" && tgt.URL == tabURL {
			return tgt.WebSocketDebuggerURL, nil
		}
	}
	for _, tgt := range candidates {
		if tabTitle != "" && tgt.Title == tabTitle {
			return tgt.WebSocketDebuggerURL, nil
		}
	}
	if len(candidates) > 0 {
		return candidates[0].WebSocketDebuggerURL, nil
	}
	return "", nil
}

func isLoopbackWSURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "ws" && u.Scheme != "wss" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func pickLoopbackPort() (int, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("pick loopback remote debugging port: %w", err)
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	_ = ln.Close()
	if !ok || addr.Port <= 0 {
		return 0, fmt.Errorf("failed to resolve ephemeral TCP port")
	}
	return addr.Port, nil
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

func sameOriginURL(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Scheme == "" || ub.Scheme == "" {
		return false
	}
	schemeA := strings.ToLower(ua.Scheme)
	schemeB := strings.ToLower(ub.Scheme)
	if schemeA != schemeB || (schemeA != "http" && schemeA != "https") {
		return false
	}
	hostA := strings.ToLower(ua.Hostname())
	hostB := strings.ToLower(ub.Hostname())
	if hostA == "" || hostA != hostB {
		return false
	}
	portA := ua.Port()
	if portA == "" {
		if schemeA == "http" {
			portA = "80"
		} else {
			portA = "443"
		}
	}
	portB := ub.Port()
	if portB == "" {
		if schemeB == "http" {
			portB = "80"
		} else {
			portB = "443"
		}
	}
	return portA == portB
}
