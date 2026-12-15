package cef

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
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

	policy := browser.NewURLPolicy("http://127.0.0.1:54321/mcp")
	if err := be.Init(context.Background(), browser.BackendConfig{
		RuntimeDir:         dir,
		FrameworkPath:      fakeFramework,
		HelperPath:         filepath.Join(dir, "helper"),
		ChromiumVersion:    "134.0.6998.178",
		URLPolicy:          policy,
		ParentWindowHandle: 0x1000,
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}

	status := be.LoadStatus()
	if !status.Loaded || !status.HasLoadSymbol || !status.HasPumpSymbol {
		t.Fatalf("unexpected LoadStatus: %+v", status)
	}

	// Open persistent and ephemeral tabs.
	tab1, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:      "t1",
		ProfileID:  "work",
		ProfileDir: filepath.Join(dir, "profiles", "work"),
		URL:        "https://example.com",
		Bounds:     &browser.ViewportRect{X: 10, Y: 20, Width: 1200, Height: 800, DeviceScaleFactor: 2.0},
		Visible:    true,
	})
	if err != nil {
		t.Fatalf("OpenTab persistent: %v", err)
	}
	if tab1.URL != "https://example.com" {
		t.Fatalf("unexpected tab1 URL: %q", tab1.URL)
	}

	rcWork, ok := be.RequestContext("work")
	if !ok || rcWork.Ephemeral || rcWork.CachePath == "" || rcWork.TabCount != 1 {
		t.Fatalf("unexpected work RequestContext: %+v (ok=%v)", rcWork, ok)
	}

	if _, err := be.OpenTab(context.Background(), browser.OpenTabRequest{
		TabID:     "t2",
		ProfileID: browser.IncognitoProfileID,
		Ephemeral: true,
		URL:       "https://edzet.com",
		Visible:   false,
	}); err != nil {
		t.Fatalf("OpenTab incognito: %v", err)
	}
	rcInc, ok := be.RequestContext(browser.IncognitoProfileID)
	if !ok || !rcInc.Ephemeral || rcInc.CachePath != "" {
		t.Fatalf("incognito RequestContext must be ephemeral with empty CachePath: %+v", rcInc)
	}

	// URL confinement on browse & subresource loads.
	if err := be.OnBeforeBrowse("t1", "http://localhost:54321/mcp", true); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeBrowse to block MCP loopback, got %v", err)
	}
	if err := be.OnBeforeBrowse("t1", "file:///etc/passwd", true); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeBrowse to block file://, got %v", err)
	}
	if err := be.OnBeforeResourceLoad("t1", "http://127.0.0.1:54321/mcp", "xhr"); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected OnBeforeResourceLoad to block MCP loopback, got %v", err)
	}
	if err := be.OnBeforeResourceLoad("t1", "https://cdn.example.com/app.js", "script"); err != nil {
		t.Fatalf("expected normal HTTPS resource allowed, got %v", err)
	}

	// OAuth popup policy preserves parent tab's profile & opener.
	oauthDec, err := be.OnBeforePopup("t1", "https://accounts.google.com/o/oauth2/v2/auth?client_id=abc&redirect_uri=https://example.com/cb", PopupDispositionNewPopup, true)
	if err != nil || oauthDec.Action != PopupActionOAuthTab || oauthDec.ProfileID != "work" || !oauthDec.PreserveOpener {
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

	// Closing incognito tab removes ephemeral RequestContext.
	if err := be.CloseTab(context.Background(), "t2"); err != nil {
		t.Fatalf("CloseTab t2: %v", err)
	}
	if _, ok := be.RequestContext(browser.IncognitoProfileID); ok {
		t.Fatalf("expected ephemeral incognito RequestContext removed after last tab closed")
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
