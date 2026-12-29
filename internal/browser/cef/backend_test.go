package cef

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"edzet/internal/browser"
	"edzet/internal/model"
)

type fakeLoader struct {
	loadErr       error
	initialized   bool
	loadedPath    string
	unloaded      bool
	pumpCalls     int
	nextViewID    uintptr
	viewBounds    map[uintptr]browser.ViewportRect
	viewVisible   map[uintptr]bool
	destroyedView []uintptr
}

func newFakeLoader() *fakeLoader {
	return &fakeLoader{
		initialized: true,
		nextViewID:  100,
		viewBounds:  make(map[uintptr]browser.ViewportRect),
		viewVisible: make(map[uintptr]bool),
	}
}

func (f *fakeLoader) LoadRuntime(frameworkPath, helperPath string) (*RuntimeHandle, error) {
	if f.loadErr != nil {
		return nil, f.loadErr
	}
	f.loadedPath = frameworkPath
	return &RuntimeHandle{
		Handle:        0xBEEF,
		FrameworkPath: frameworkPath,
		HelperPath:    helperPath,
		HasLoadSymbol: true,
		HasPumpSymbol: true,
		Initialized:   f.initialized,
	}, nil
}

func (f *fakeLoader) UnloadRuntime(handle *RuntimeHandle) error {
	f.unloaded = true
	if handle != nil {
		handle.Handle = 0
	}
	return nil
}

func (f *fakeLoader) ScheduleMessagePumpWork(_ int64) {
	f.pumpCalls++
}

func (f *fakeLoader) CreateChildView(_ uintptr, bounds browser.ViewportRect) (uintptr, error) {
	f.nextViewID++
	id := f.nextViewID
	f.viewBounds[id] = bounds
	return id, nil
}

func (f *fakeLoader) SetChildViewBounds(childHandle uintptr, bounds browser.ViewportRect) error {
	f.viewBounds[childHandle] = bounds
	return nil
}

func (f *fakeLoader) SetChildViewVisible(childHandle uintptr, visible bool) error {
	f.viewVisible[childHandle] = visible
	return nil
}

func (f *fakeLoader) DestroyChildView(childHandle uintptr) error {
	f.destroyedView = append(f.destroyedView, childHandle)
	return nil
}

func TestUserAgentAndClientHintsMatch(t *testing.T) {
	cases := []struct {
		goos         string
		goarch       string
		wantOSToken  string
		wantPlatform string
		wantArch     string
	}{
		{"darwin", "arm64", "Macintosh; Intel Mac OS X", `"macOS"`, `"arm"`},
		{"windows", "amd64", "Windows NT 10.0; Win64; x64", `"Windows"`, `"x86"`},
		{"linux", "amd64", "X11; Linux x86_64", `"Linux"`, `"x86"`},
		{"linux", "arm64", "X11; Linux aarch64", `"Linux"`, `"arm"`},
	}

	for _, tc := range cases {
		ua := BuildUserAgent("134.0.6998.178", tc.goos, tc.goarch)
		if !strings.Contains(ua, tc.wantOSToken) || !strings.Contains(ua, "Chrome/134.0.0.0") {
			t.Fatalf("unexpected UA for %s/%s: %s", tc.goos, tc.goarch, ua)
		}
		if strings.Contains(ua, "Edzet") || strings.Contains(ua, "HeadlessChrome") {
			t.Fatalf("UA must not leak app or headless markers: %s", ua)
		}

		hints := BuildClientHints("134.0.6998.178", tc.goos, tc.goarch)
		if hints["Sec-CH-UA-Platform"] != tc.wantPlatform {
			t.Fatalf("Sec-CH-UA-Platform = %q, want %q", hints["Sec-CH-UA-Platform"], tc.wantPlatform)
		}
		if hints["Sec-CH-UA-Arch"] != tc.wantArch {
			t.Fatalf("Sec-CH-UA-Arch = %q, want %q", hints["Sec-CH-UA-Arch"], tc.wantArch)
		}
		if !strings.Contains(hints["Sec-CH-UA"], `"Chromium";v="134"`) || !strings.Contains(hints["Sec-CH-UA"], `"Google Chrome";v="134"`) {
			t.Fatalf("Sec-CH-UA version mismatch: %s", hints["Sec-CH-UA"])
		}
		if !strings.Contains(hints["Sec-CH-UA-Full-Version-List"], "134.0.6998.178") {
			t.Fatalf("Sec-CH-UA-Full-Version-List mismatch: %s", hints["Sec-CH-UA-Full-Version-List"])
		}
	}
}

func TestBackendNotInstalledGracefulError(t *testing.T) {
	be := NewBackend(BackendOptions{
		Loader:              newFakeLoader(),
		SkipAppProtocolHook: true,
	})
	err := be.Init(context.Background(), browser.BackendConfig{
		FrameworkPath: filepath.Join(t.TempDir(), "nonexistent-cef"),
	})
	if !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("expected ErrEngineNotInstalled for missing framework, got %v", err)
	}
	if be.LoadStatus().Loaded {
		t.Fatalf("expected Loaded == false when runtime missing")
	}
}

func TestBackendLifecycleRequestContextsPopupsAndBounds(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "libcef.fake")
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}

	loader := newFakeLoader()
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})

	var adBlockCalls []string
	var contextMenuCalls []string
	policy := browser.NewURLPolicy("http://127.0.0.1:54321/mcp")
	if err := be.Init(context.Background(), browser.BackendConfig{
		RuntimeDir:         dir,
		FrameworkPath:      fakeFramework,
		HelperPath:         filepath.Join(dir, "helper"),
		ChromiumVersion:    "134.0.6998.178",
		URLPolicy:          policy,
		ParentWindowHandle: 0x1000,
		OnAdBlockCheck: func(tabID, reqURL, pageURL, resourceType string) bool {
			adBlockCalls = append(adBlockCalls, tabID+"|"+resourceType+"|"+reqURL+"|"+pageURL)
			return strings.Contains(reqURL, "doubleclick.net")
		},
		OnContextMenuAddNote: func(tabID string, x, y int) {
			contextMenuCalls = append(contextMenuCalls, tabID+":"+strconv.Itoa(x)+","+strconv.Itoa(y))
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	status := be.LoadStatus()
	if !status.Loaded || !status.HasLoadSymbol || !status.HasPumpSymbol {
		t.Fatalf("unexpected LoadStatus: %+v", status)
	}

	// Open persistent tabs in the single default session.
	tab1, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:      "t1",
		ProfileDir: filepath.Join(dir, "profiles", "default"),
		URL:        "https://example.com",
		Bounds:     &browser.ViewportRect{X: 10, Y: 20, Width: 1200, Height: 800, DeviceScaleFactor: 2.0},
		Visible:    true,
	})
	if err != nil {
		t.Fatalf("OpenTab 1: %v", err)
	}
	if tab1.URL != "https://example.com" {
		t.Fatalf("unexpected tab1 URL: %q", tab1.URL)
	}

	rcDefault, ok := be.RequestContext(browser.DefaultProfileID)
	if !ok || rcDefault.CachePath == "" || rcDefault.TabCount != 1 {
		t.Fatalf("unexpected default RequestContext: %+v (ok=%v)", rcDefault, ok)
	}

	if _, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:      "t2",
		ProfileDir: filepath.Join(dir, "profiles", "default"),
		URL:        "https://edzet.com",
		Visible:    false,
	}); err != nil {
		t.Fatalf("OpenTab 2: %v", err)
	}

	// URL confinement on browse & subresource loads (URLPolicy MUST run before OnAdBlockCheck).
	if err := be.OnBeforeBrowse("t1", "http://localhost:54321/mcp", true); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeBrowse to block MCP loopback, got %v", err)
	}
	if err := be.OnBeforeBrowse("t1", "file:///etc/passwd", true); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeBrowse to block file://, got %v", err)
	}
	adBlockCalls = nil
	if err := be.OnBeforeResourceLoad("t1", "http://127.0.0.1:54321/mcp", "xhr"); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeResourceLoad to block MCP loopback, got %v", err)
	}
	if len(adBlockCalls) != 0 {
		t.Fatalf("URLPolicy must reject MCP loopback BEFORE calling OnAdBlockCheck, got calls=%v", adBlockCalls)
	}
	if err := be.OnBeforeResourceLoad("t1", "https://doubleclick.net/ads.js", "script"); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected ad blocker to cancel doubleclick.net script, got %v", err)
	}
	if len(adBlockCalls) != 1 || adBlockCalls[0] != "t1|script|https://doubleclick.net/ads.js|https://example.com" {
		t.Fatalf("unexpected OnAdBlockCheck args: %v", adBlockCalls)
	}
	if err := be.OnBeforeResourceLoad("t1", "https://cdn.example.com/app.js", "script"); err != nil {
		t.Fatalf("expected normal HTTPS resource allowed, got %v", err)
	}

	// Context menu "Add note here" forwards coordinates.
	be.OnContextMenuAddNote("t1", 125, 240)
	if len(contextMenuCalls) != 1 || contextMenuCalls[0] != "t1:125,240" {
		t.Fatalf("unexpected OnContextMenuAddNote calls: %v", contextMenuCalls)
	}

	// OAuth popup policy preserves opener.
	oauthDec, err := be.OnBeforePopup("t1", "https://accounts.google.com/o/oauth2/v2/auth?client_id=abc&redirect_uri=https://example.com/cb", PopupDispositionNewPopup, true)
	if err != nil || oauthDec.Action != PopupActionOAuthTab || !oauthDec.PreserveOpener {
		t.Fatalf("unexpected OAuth popup decision: %+v err=%v", oauthDec, err)
	}

	// Unsolicited non-gesture popup is blocked.
	unsolicited, err := be.OnBeforePopup("t1", "https://ads.example.com/promo", PopupDispositionNewPopup, false)
	if err != nil || unsolicited.Action != PopupActionBlock {
		t.Fatalf("expected unsolicited popup blocked, got %+v err=%v", unsolicited, err)
	}

	// Popup targeting blocked scheme or loopback is rejected.
	if _, err := be.OnBeforePopup("t1", "http://127.0.0.1:54321/mcp", PopupDispositionNewForegroundTab, true); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected popup to MCP loopback to fail with ErrURLBlocked, got %v", err)
	}

	// Bounds clamping, DPR, and visibility tracking.
	if err := be.SetBounds(context.Background(), "t1", browser.ViewportRect{X: 0, Y: 40, Width: -10, Height: 600, DeviceScaleFactor: 2.0}); err != nil {
		t.Fatalf("SetBounds: %v", err)
	}
	if err := be.SetVisible(context.Background(), "t1", false); err != nil {
		t.Fatalf("SetVisible: %v", err)
	}
	tv, ok := be.TabView("t1")
	if !ok || tv.Bounds.Width != 0 || tv.Bounds.Height != 600 || tv.DeviceScaleFactor != 2.0 || tv.Visible {
		t.Fatalf("unexpected TabView state: %+v", tv)
	}

	if err := be.CloseTab(context.Background(), "t2"); err != nil {
		t.Fatalf("CloseTab t2: %v", err)
	}
	if rcAfter, ok := be.RequestContext(browser.DefaultProfileID); !ok || rcAfter.TabCount != 1 {
		t.Fatalf("expected default RequestContext TabCount=1 after closing t2, got %+v (ok=%v)", rcAfter, ok)
	}
	if err := be.ClearBrowsingData(context.Background()); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}

	if err := be.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if !loader.unloaded || len(loader.destroyedView) != 2 {
		t.Fatalf("expected runtime unloaded and child views destroyed, unloaded=%v destroyed=%v", loader.unloaded, loader.destroyedView)
	}
}

func TestBackendRejectsUninitializedRuntimeWithoutPumping(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "libcef.fake")
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}

	loader := newFakeLoader()
	loader.initialized = false
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})

	err := be.Init(context.Background(), browser.BackendConfig{
		RuntimeDir:    dir,
		FrameworkPath: fakeFramework,
	})
	if !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected model.ErrUnavailable for uninitialized CEF runtime, got %v", err)
	}
	if loader.pumpCalls != 0 {
		t.Fatalf("expected 0 pump calls when cef_initialize has not succeeded, got %d", loader.pumpCalls)
	}
	if !loader.unloaded {
		t.Fatalf("expected uninitialized runtime handle to be unloaded")
	}
	if be.LoadStatus().Loaded {
		t.Fatalf("expected Loaded == false when CEF context is uninitialized")
	}
}

type fakeLiveLoader struct {
	*fakeLoader
	mu          sync.Mutex
	initCfg     LiveInitConfig
	cb          LiveCallbacks
	openedTabs  []LiveTabConfig
	navCalls    map[string]string
	zoomLevels  map[string]float64
	mutedStates map[string]bool
	findCalls   []string
	stopFinds   int
	shutdowns   int
}

func newFakeLiveLoader() *fakeLiveLoader {
	return &fakeLiveLoader{
		fakeLoader:  newFakeLoader(),
		navCalls:    make(map[string]string),
		zoomLevels:  make(map[string]float64),
		mutedStates: make(map[string]bool),
	}
}

func (f *fakeLiveLoader) InitCEF(handle *RuntimeHandle, cfg LiveInitConfig, cb LiveCallbacks) error {
	f.mu.Lock()
	f.initCfg = cfg
	f.cb = cb
	f.mu.Unlock()
	handle.Initialized = true
	return nil
}

func (f *fakeLiveLoader) ShutdownCEF() error {
	f.mu.Lock()
	f.shutdowns++
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) OpenLiveTab(cfg LiveTabConfig) error {
	f.mu.Lock()
	f.openedTabs = append(f.openedTabs, cfg)
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) CloseLiveTab(string) error { return nil }

func (f *fakeLiveLoader) NavigateLiveTab(tabID, u string) error {
	f.mu.Lock()
	f.navCalls[tabID] = u
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) GoBackLiveTab(string) error         { return nil }
func (f *fakeLiveLoader) GoForwardLiveTab(string) error      { return nil }
func (f *fakeLiveLoader) ReloadLiveTab(string, bool) error   { return nil }
func (f *fakeLiveLoader) StopLiveTab(string) error           { return nil }
func (f *fakeLiveLoader) SetBoundsLiveTab(string, browser.ViewportRect) error { return nil }
func (f *fakeLiveLoader) SetVisibleLiveTab(string, bool) error                { return nil }
func (f *fakeLiveLoader) ResolveJSDialogLiveTab(string, bool, string) error   { return nil }
func (f *fakeLiveLoader) ClearProfileLive(string) error                       { return nil }

func (f *fakeLiveLoader) SetZoomLiveTab(tabID string, level float64) error {
	f.mu.Lock()
	f.zoomLevels[tabID] = level
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) SetMutedLiveTab(tabID string, muted bool) error {
	f.mu.Lock()
	f.mutedStates[tabID] = muted
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) FindLiveTab(tabID, query string, _, _, _ bool) error {
	f.mu.Lock()
	f.findCalls = append(f.findCalls, tabID+":"+query)
	f.mu.Unlock()
	return nil
}

func (f *fakeLiveLoader) StopFindLiveTab(string, bool) error {
	f.mu.Lock()
	f.stopFinds++
	f.mu.Unlock()
	return nil
}

func TestLiveBridgeControlsCallbacksAndDevToolsDiscovery(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "Chromium Embedded Framework.framework", "Chromium Embedded Framework")
	if err := os.MkdirAll(filepath.Dir(fakeFramework), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Mock loopback DevTools /json/list server.
	devSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]devToolsTarget{
			{
				ID:                   "page-1",
				Type:                 "page",
				Title:                "Example Domain",
				URL:                  "https://example.com/",
				WebSocketDebuggerURL: "ws://127.0.0.1:9222/devtools/page/page-1",
			},
		})
	}))
	defer devSrv.Close()
	parsedDev, _ := url.Parse(devSrv.URL)
	devPort, _ := strconv.Atoi(parsedDev.Port())

	loader := newFakeLiveLoader()
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})

	var (
		evMu          sync.Mutex
		events        []browser.TabEvent
		popups        []browser.PopupRequest
		addNoteEvents []string
		lazyWinID     uintptr = 0xCAFE
	)

	if err := be.Init(context.Background(), browser.BackendConfig{
		RuntimeDir:                 dir,
		FrameworkPath:              fakeFramework,
		HelperPath:                 filepath.Join(dir, "Edzet Helper.app/Contents/MacOS/Edzet Helper"),
		ChromiumVersion:            browser.DefaultChromiumVersion,
		ProfilesRoot:               filepath.Join(dir, "browser-profiles"),
		URLPolicy:                  browser.NewURLPolicy("http://127.0.0.1:54321/mcp"),
		ParentWindowHandleProvider: func() uintptr { return lazyWinID },
		OnTabEvent: func(ev browser.TabEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
		OnPopupRequested: func(req browser.PopupRequest) {
			evMu.Lock()
			popups = append(popups, req)
			evMu.Unlock()
		},
		OnAdBlockCheck: func(tabID, reqURL, pageURL, resourceType string) bool {
			return resourceType == "script" && strings.Contains(reqURL, "ads.tracker.example")
		},
		OnContextMenuAddNote: func(tabID string, x, y int) {
			evMu.Lock()
			addNoteEvents = append(addNoteEvents, tabID+":"+strconv.Itoa(x)+","+strconv.Itoa(y))
			evMu.Unlock()
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if loader.initCfg.RemoteDebugPort <= 0 {
		t.Fatalf("expected ephemeral remote debugging port > 0, got %d", loader.initCfg.RemoteDebugPort)
	}

	// Point remoteDebugPort at mock /json/list server for deterministic discovery test.
	be.mu.Lock()
	be.remoteDebugPort = devPort
	be.mu.Unlock()

	var fileErr error
	if _, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		CheckFile:  func() error { return fileErr },
		TabID:      "t-live",
		ProfileDir: filepath.Join(dir, "browser-profiles", "default"),
		URL:        "https://example.com/",
		Zoom:       1.0,
		Visible:    true,
	}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	if len(loader.openedTabs) != 1 || loader.openedTabs[0].ParentWindowHandle != 0xCAFE {
		t.Fatalf("expected lazy parent window handle 0xCAFE forwarded to OpenLiveTab, got %+v", loader.openedTabs)
	}
	if loader.openedTabs[0].CachePath != "" || loader.openedTabs[0].Ephemeral {
		t.Fatalf("expected built-in default profile to use global RequestContext (empty live CachePath, non-ephemeral), got %+v", loader.openedTabs[0])
	}

	// Zoom factor -> CEF zoom level conversion: log(1.44)/log(1.2) == 2.0.
	if err := be.SetZoom(context.Background(), "t-live", 1.44); err != nil {
		t.Fatalf("SetZoom: %v", err)
	}
	if diff := math.Abs(loader.zoomLevels["t-live"] - 2.0); diff > 1e-9 {
		t.Fatalf("zoom level = %v, want 2.0", loader.zoomLevels["t-live"])
	}

	if err := be.SetMuted(context.Background(), "t-live", true); err != nil {
		t.Fatalf("SetMuted: %v", err)
	}
	if !loader.mutedStates["t-live"] {
		t.Fatalf("expected muted state propagated to live bridge")
	}

	if _, err := be.FindInPage(context.Background(), "t-live", "hello", true, false); err != nil {
		t.Fatalf("FindInPage: %v", err)
	}
	if _, err := be.FindInPage(context.Background(), "t-live", "", true, false); err != nil {
		t.Fatalf("StopFindInPage: %v", err)
	}
	if len(loader.findCalls) != 1 || loader.stopFinds != 1 {
		t.Fatalf("unexpected find calls=%v stopFinds=%d", loader.findCalls, loader.stopFinds)
	}

	// Live DevTools WebSocket discovery via /json/list.
	ep, err := be.DevToolsEndpoint(context.Background(), "t-live")
	if err != nil || ep != "ws://127.0.0.1:9222/devtools/page/page-1" {
		t.Fatalf("DevToolsEndpoint = (%q, %v), want ws://127.0.0.1:9222/devtools/page/page-1", ep, err)
	}

	// Simulate live CEF callbacks (title, favicon isolation across origin change, crash, find, adblock, context menu, popup).
	loader.cb.OnFaviconChange("t-live", "https://example.com/favicon.ico")
	be.mu.RLock()
	favAfterSameOrigin := be.tabs["t-live"].state.FaviconURL
	be.mu.RUnlock()
	if favAfterSameOrigin != "https://example.com/favicon.ico" {
		t.Fatalf("expected favicon stored on t-live, got %q", favAfterSameOrigin)
	}
	loader.cb.OnAddressChange("t-live", "https://example.com/same-origin-route")
	be.mu.RLock()
	favStillSameOrigin := be.tabs["t-live"].state.FaviconURL
	be.mu.RUnlock()
	if favStillSameOrigin != "https://example.com/favicon.ico" {
		t.Fatalf("expected same-origin OnAddressChange to keep favicon, got %q", favStillSameOrigin)
	}
	loader.cb.OnAddressChange("t-live", "https://other.example.org/new-site")
	be.mu.RLock()
	favAfterCrossOrigin := be.tabs["t-live"].state.FaviconURL
	be.mu.RUnlock()
	if favAfterCrossOrigin != "" {
		t.Fatalf("expected cross-origin OnAddressChange to clear stale favicon, got %q", favAfterCrossOrigin)
	}
	loader.cb.OnTitleChange("t-live", "Example Domain")
	loader.cb.OnFindResult("t-live", 3, 1, true)
	loader.cb.OnRenderProcessTerminated("t-live", 2, 11, "Renderer crashed")
	if loader.cb.OnBeforeBrowse("t-live", "https://example.org", true, true, false) {
		t.Fatal("valid file rejected")
	}
	fileErr = errors.New("browser file removed")
	if !loader.cb.OnBeforeBrowse("t-live", "https://example.org", true, true, false) || !loader.cb.OnBeforeBrowse("t-live", "https://example.org", true, false, true) {
		t.Fatal("native link or redirect bypassed file check")
	}
	fileErr = nil
	if !loader.cb.OnBeforeBrowse("t-live", "http://127.0.0.1:54321/mcp", true, true, false) {
		t.Fatalf("expected OnBeforeBrowse to block MCP loopback URL")
	}
	if !loader.cb.OnBeforeResourceLoad("t-live", "https://ads.tracker.example/banner.js", "script") {
		t.Fatalf("expected live OnBeforeResourceLoad to cancel ad script")
	}
	if loader.cb.OnBeforeResourceLoad("t-live", "https://example.com/main.js", "script") {
		t.Fatalf("expected live OnBeforeResourceLoad to allow first-party script")
	}
	loader.cb.OnContextMenuAddNote("t-live", 90, 145)
	evMu.Lock()
	gotNotes := append([]string(nil), addNoteEvents...)
	evMu.Unlock()
	if len(gotNotes) != 1 || gotNotes[0] != "t-live:90,145" {
		t.Fatalf("expected OnContextMenuAddNote forwarded, got %v", gotNotes)
	}
	if !loader.cb.OnBeforePopup("t-live", "https://edzet.com/docs", PopupDispositionNewForegroundTab, true) {
		t.Fatalf("expected target=_blank popup cancelled in CEF and routed to OnPopupRequested")
	}
	if loader.cb.OnBeforePopup("t-live", "https://accounts.google.com/o/oauth2/v2/auth?client_id=1&redirect_uri=https://example.com", PopupDispositionNewPopup, true) {
		t.Fatalf("expected OAuth window.open popup allowed natively to preserve window.opener")
	}

	evMu.Lock()
	gotEvents := len(events)
	evMu.Unlock()
	if gotEvents < 3 {
		t.Fatalf("expected >= 3 forwarded tab events, got %d", gotEvents)
	}

	if err := be.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if loader.shutdowns != 1 {
		t.Fatalf("expected ShutdownCEF called once, got %d", loader.shutdowns)
	}
}

func TestBackendDownloadHandlerPolicyAndConfinement(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "libcef.fake")
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}
	assetsDir := filepath.Join(t.TempDir(), "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	loader := newFakeLiveLoader()
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})

	var (
		beforeCalls  []string
		updatedCalls []string
		returnPath   string
		returnAllow  bool
	)
	policy := browser.NewURLPolicy("http://127.0.0.1:54321/mcp")
	if err := be.Init(context.Background(), browser.BackendConfig{
		RuntimeDir:      dir,
		FrameworkPath:   fakeFramework,
		HelperPath:      filepath.Join(dir, "helper"),
		ChromiumVersion: "146.0.0.0",
		ProfilesRoot:    filepath.Join(dir, "profiles"),
		URLPolicy:       policy,
		OnBeforeDownload: func(tabID, downloadURL, suggestedName string) (string, bool) {
			beforeCalls = append(beforeCalls, tabID+"|"+downloadURL+"|"+suggestedName)
			return returnPath, returnAllow
		},
		OnDownloadUpdated: func(tabID, fullPath, state string, receivedBytes int64) {
			updatedCalls = append(updatedCalls, tabID+"|"+state+"|"+filepath.Base(fullPath)+"|"+strconv.FormatInt(receivedBytes, 10))
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer be.Shutdown(context.Background())

	// 1. Blocked URLs must be rejected by URLPolicy BEFORE OnBeforeDownload callback runs.
	returnPath = filepath.Join(assetsDir, "should-never-run.pdf")
	returnAllow = true
	for _, blocked := range []string{"http://localhost:54321/mcp", "file:///etc/passwd", "javascript:alert(1)", "about:blank"} {
		if dest, allow := be.OnBeforeDownload("t1", blocked, "file.pdf"); allow || dest != "" {
			t.Fatalf("expected OnBeforeDownload to block %q, got (%q, %v)", blocked, dest, allow)
		}
	}
	if len(beforeCalls) != 0 {
		t.Fatalf("URLPolicy must reject blocked download URLs before calling callback; got %v", beforeCalls)
	}

	// 2. LiveCallbacks.OnBeforeDownload also blocks when originalURL is blocked.
	if dest, allow := loader.cb.OnBeforeDownload("t1", "https://example.com/ok.pdf", "http://127.0.0.1:54321/mcp", "ok.pdf", "application/pdf"); allow || dest != "" {
		t.Fatalf("expected live OnBeforeDownload to block blocked originalURL, got (%q, %v)", dest, allow)
	}

	// 3. Relative/non-absolute destination paths from callback are rejected safely.
	returnPath = "assets/relative.pdf"
	returnAllow = true
	if dest, allow := be.OnBeforeDownload("t1", "https://example.com/doc.pdf", "doc.pdf"); allow || dest != "" {
		t.Fatalf("expected non-absolute destination rejected, got (%q, %v)", dest, allow)
	}

	// 4. Valid HTTPS download succeeds and infers extension from MIME when suggestedName lacks one.
	beforeCalls = nil
	wantDest := filepath.Join(assetsDir, "report.pdf")
	returnPath = wantDest
	returnAllow = true
	dest, allow := loader.cb.OnBeforeDownload("t1", "https://example.com/download", "https://example.com/download", "report", "application/pdf")
	if !allow || dest != wantDest {
		t.Fatalf("expected allowed download to %q, got (%q, %v)", wantDest, dest, allow)
	}
	if len(beforeCalls) != 1 || beforeCalls[0] != "t1|https://example.com/download|report.pdf" {
		t.Fatalf("expected inferred .pdf suggestedName forwarded, got %v", beforeCalls)
	}

	// 5. OnDownloadUpdated forwards completion state & byte count.
	loader.cb.OnDownloadUpdated("t1", wantDest, "complete", 4096)
	if len(updatedCalls) != 1 || updatedCalls[0] != "t1|complete|report.pdf|4096" {
		t.Fatalf("unexpected OnDownloadUpdated calls: %v", updatedCalls)
	}
}

func TestBackendPropagatesInstanceTokenAndEngine(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "libcef.fake")
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}

	loader := newFakeLiveLoader()
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})

	var events []browser.TabEvent
	var diags []browser.DiagnosticEvent
	if err := be.Init(context.Background(), browser.BackendConfig{
		EngineID:      browser.EngineChromium,
		RuntimeDir:    dir,
		FrameworkPath: fakeFramework,
		HelperPath:    filepath.Join(dir, "helper"),
		ProfilesRoot:  filepath.Join(dir, "profiles"),
		OnTabEvent: func(ev browser.TabEvent) {
			events = append(events, ev)
		},
		OnDiagnostic: func(_, token string, ev browser.DiagnosticEvent) {
			if token == "tok-gen-1" {
				diags = append(diags, ev)
			}
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer be.Shutdown(context.Background())

	if _, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:         "t-tok",
		InstanceToken: "tok-gen-1",
		ProfileDir:    filepath.Join(dir, "profiles", "default"),
		URL:           "https://example.com",
	}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	loader.cb.OnAddressChange("t-tok", "https://example.com/2")
	loader.cb.OnTitleChange("t-tok", "Page 2")
	loader.cb.OnFindResult("t-tok", 3, 1, true)
	loader.cb.OnRenderProcessTerminated("t-tok", 1, 9, "crash")
	loader.cb.OnBeforeClose("t-tok")

	if len(events) != 5 {
		t.Fatalf("expected 5 TabEvents, got %d", len(events))
	}
	for i, ev := range events {
		if ev.Engine != browser.EngineChromium || ev.InstanceToken != "tok-gen-1" {
			t.Fatalf("event[%d] (%s) missing Engine/InstanceToken: %+v", i, ev.Kind, ev)
		}
	}
	if len(diags) != 0 {
		t.Fatalf("expected no duplicate OnDiagnostic callback when TabEventError carries Diagnostic, got %+v", diags)
	}
	var sawTermDiag bool
	for _, ev := range events {
		if ev.Kind == browser.TabEventError && ev.Diagnostic != nil && ev.Diagnostic.Kind == browser.DiagRendererTerminated {
			sawTermDiag = true
		}
	}
	if !sawTermDiag {
		t.Fatalf("expected TabEventError to carry renderer_terminated diagnostic, got %+v", events)
	}
}

func TestFindInPageTracksQueryAndClearsStaleResult(t *testing.T) {
	dir := t.TempDir()
	fakeFramework := filepath.Join(dir, "libcef.fake")
	if err := os.WriteFile(fakeFramework, []byte("cef"), 0o755); err != nil {
		t.Fatal(err)
	}
	loader := newFakeLiveLoader()
	be := NewBackend(BackendOptions{
		Loader:              loader,
		GOOS:                "darwin",
		GOARCH:              "arm64",
		SkipAppProtocolHook: true,
	})
	if err := be.Init(context.Background(), browser.BackendConfig{
		EngineID:      browser.EngineChromium,
		RuntimeDir:    dir,
		FrameworkPath: fakeFramework,
		HelperPath:    filepath.Join(dir, "helper"),
		ProfilesRoot:  filepath.Join(dir, "profiles"),
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer be.Shutdown(context.Background())

	if _, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:      "t-find",
		ProfileDir: filepath.Join(dir, "profiles", "default"),
		URL:        "https://example.com",
	}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	// First search sets LastFindQuery and starts fresh.
	res, err := be.FindInPage(context.Background(), "t-find", "alpha", true, false)
	if err != nil {
		t.Fatalf("FindInPage(alpha): %v", err)
	}
	if got := be.LastFindQuery("t-find"); got != "alpha" {
		t.Fatalf("LastFindQuery = %q, want alpha", got)
	}
	if res.Count != 0 || res.Final {
		t.Fatalf("expected initial pending FindResult{Count:0,Final:false}, got %+v", res)
	}

	// Async CEF callback populates lastFindResult.
	loader.cb.OnFindResult("t-find", 4, 2, true)

	// New query clears stale lastFindResult instead of returning previous count.
	res2, err := be.FindInPage(context.Background(), "t-find", "beta", true, false)
	if err != nil {
		t.Fatalf("FindInPage(beta): %v", err)
	}
	if got := be.LastFindQuery("t-find"); got != "beta" {
		t.Fatalf("LastFindQuery = %q, want beta", got)
	}
	if res2.Count != 0 || res2.ActiveMatch != 0 || res2.Final {
		t.Fatalf("expected stale result cleared for new query, got %+v", res2)
	}

	// Empty query stops find and clears LastFindQuery.
	res3, err := be.FindInPage(context.Background(), "t-find", "", true, false)
	if err != nil {
		t.Fatalf("FindInPage(empty): %v", err)
	}
	if got := be.LastFindQuery("t-find"); got != "" || !res3.Final {
		t.Fatalf("expected cleared query and final result, got query=%q res=%+v", got, res3)
	}
}
