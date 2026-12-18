package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"edzet/internal/app"
	"edzet/internal/browser"
	"edzet/internal/browser/annotations"
	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"edzet/internal/store"
)

type recordedBoundsCall struct {
	tabID string
	rect  browser.ViewportRect
}

type recordedVisibleCall struct {
	tabID   string
	visible bool
}

type stubBrowserBackend struct {
	tabs         map[string]browser.TabState
	boundsCalls  []recordedBoundsCall
	visibleCalls []recordedVisibleCall
}

func newStubBrowserBackend() *stubBrowserBackend {
	return &stubBrowserBackend{tabs: make(map[string]browser.TabState)}
}

func (b *stubBrowserBackend) Init(context.Context, browser.BackendConfig) error { return nil }
func (b *stubBrowserBackend) Shutdown(context.Context) error                    { return nil }
func (b *stubBrowserBackend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	st := browser.TabState{
		ID:         req.TabID,
		URL:        req.URL,
		Title:      "Tab " + req.TabID,
		Status:     browser.NavStatusLoaded,
		Zoom:       req.Zoom,
		Appearance: req.Appearance,
		Viewport:   req.Viewport,
		Bounds:     req.Bounds,
		Visible:    req.Visible,
	}
	b.tabs[req.TabID] = st
	return st, nil
}
func (b *stubBrowserBackend) CloseTab(_ context.Context, tabID string) error {
	delete(b.tabs, tabID)
	return nil
}
func (b *stubBrowserBackend) Navigate(_ context.Context, tabID, rawURL string) error {
	st := b.tabs[tabID]
	st.URL = rawURL
	b.tabs[tabID] = st
	return nil
}
func (b *stubBrowserBackend) Reload(context.Context, string, bool) error     { return nil }
func (b *stubBrowserBackend) Stop(context.Context, string) error             { return nil }
func (b *stubBrowserBackend) GoBack(context.Context, string) error           { return nil }
func (b *stubBrowserBackend) GoForward(context.Context, string) error        { return nil }
func (b *stubBrowserBackend) SetZoom(context.Context, string, float64) error { return nil }
func (b *stubBrowserBackend) SetMuted(context.Context, string, bool) error   { return nil }
func (b *stubBrowserBackend) SetAppearance(context.Context, string, browser.Appearance) error {
	return nil
}
func (b *stubBrowserBackend) SetViewport(context.Context, string, browser.ViewportSetting) error {
	return nil
}
func (b *stubBrowserBackend) SetBounds(_ context.Context, tabID string, rect browser.ViewportRect) error {
	b.boundsCalls = append(b.boundsCalls, recordedBoundsCall{tabID: tabID, rect: rect})
	if st, ok := b.tabs[tabID]; ok {
		r := rect
		st.Bounds = &r
		b.tabs[tabID] = st
	}
	return nil
}
func (b *stubBrowserBackend) SetVisible(_ context.Context, tabID string, visible bool) error {
	b.visibleCalls = append(b.visibleCalls, recordedVisibleCall{tabID: tabID, visible: visible})
	if st, ok := b.tabs[tabID]; ok {
		st.Visible = visible
		b.tabs[tabID] = st
	}
	return nil
}
func (b *stubBrowserBackend) FindInPage(_ context.Context, _, query string, _, _ bool) (browser.FindResult, error) {
	if query == "" {
		return browser.FindResult{Final: true}, nil
	}
	return browser.FindResult{Count: 3, ActiveMatch: 1, Final: true}, nil
}
func (b *stubBrowserBackend) DevToolsEndpoint(context.Context, string) (string, error) {
	return "", nil
}
func (b *stubBrowserBackend) Snapshot(_ context.Context, tabID string, _ browser.SnapshotOptions) (browser.SnapshotResult, error) {
	return browser.SnapshotResult{TabID: tabID, URL: b.tabs[tabID].URL}, nil
}
func (b *stubBrowserBackend) Act(context.Context, string, browser.ActionRequest) (browser.ActionResult, error) {
	return browser.ActionResult{OK: true}, nil
}
func (b *stubBrowserBackend) WaitFor(context.Context, string, browser.WaitRequest) error { return nil }
func (b *stubBrowserBackend) Evaluate(context.Context, string, browser.EvalRequest) (browser.EvalResult, error) {
	return browser.EvalResult{}, nil
}
func (b *stubBrowserBackend) HandleDialog(context.Context, string, bool, string) error { return nil }
func (b *stubBrowserBackend) ClearBrowsingData(context.Context) error                  { return nil }
func (b *stubBrowserBackend) CaptureScreenshot(_ context.Context, tabID string, opts browser.ScreenshotOptions) (browser.ScreenshotResult, error) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 26, G: 114, B: 230, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return browser.ScreenshotResult{
		TabID:        tabID,
		URL:          b.tabs[tabID].URL,
		Title:        b.tabs[tabID].Title,
		Format:       "png",
		MIMEType:     "image/png",
		Data:         buf.Bytes(),
		Selector:     opts.Selector,
		ElementLabel: "Pricing Card",
	}, nil
}

func TestBrowserServiceRequiresCoreOnEveryMethod(t *testing.T) {
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewBrowserService(gate, nil)

	// Every Wails RPC method exposed on BrowserService must exist and enforce CoreGate.
	expectedMethods := []string{
		"GetStatus", "InstallEngine", "CancelInstall", "VerifyEngine", "UpdateEngine", "UninstallEngine",
		"ListEngines", "SwitchTabEngine", "GetTabDiagnostics", "DismissCompatibilitySuggestion",
		"SetSiteEnginePreference", "ClearSiteEnginePreferences", "RespondEngineSwitchRequest",
		"ListTabs", "OpenTab", "CloseTab", "ActivateTab", "Navigate", "GoBack", "GoForward", "Reload",
		"Stop", "SetZoom", "SetMuted", "SetAppearance", "SetViewport", "FindInPage", "StopFindInPage",
		"SyncBounds", "SetViewportVisible", "CaptureViewportPreview", "SaveTabSnapshotToVault", "SaveTabScreenshotToVault",
		"ClearBrowsingData",
		"GetAdBlockStatus", "SetAdBlockEnabled", "ToggleAdBlockSite",
		"SyncAnnotations", "StartPinMode", "CancelPinMode", "FocusAnnotation", "SetPinsVisible",
		"EnsureBrowserDocument", "CreateBrowserFile", "GetBrowserFile", "SaveBrowserFile", "ExtractBrowserNode",
		"GetSettings", "UpdateSettings",
	}
	val := reflect.ValueOf(svc)
	typ := val.Type()
	if typ.NumMethod() != len(expectedMethods) {
		t.Fatalf("BrowserService has %d exported methods, expected %d", typ.NumMethod(), len(expectedMethods))
	}
	for _, name := range expectedMethods {
		if _, ok := typ.MethodByName(name); !ok {
			t.Errorf("BrowserService missing method %s required by browser.ts", name)
		}
	}

	contextType := reflect.TypeFor[context.Context]()
	errorType := reflect.TypeFor[error]()
	for i := range val.NumMethod() {
		method := typ.Method(i)
		sig := method.Type
		if sig.NumIn() < 2 || sig.In(1) != contextType {
			t.Errorf("BrowserService.%s does not take context.Context first", method.Name)
			continue
		}
		args := []reflect.Value{reflect.ValueOf(context.Background())}
		for in := 2; in < sig.NumIn(); in++ {
			args = append(args, reflect.Zero(sig.In(in)))
		}
		results := val.Method(i).Call(args)
		refused := false
		for _, res := range results {
			if res.Type() == errorType {
				refused = !res.IsNil() && errors.Is(res.Interface().(error), model.ErrUnauthorized)
			} else if !res.IsZero() {
				t.Errorf("BrowserService.%s returned non-zero value without core capability: %v", method.Name, res)
			}
		}
		if !refused {
			t.Errorf("BrowserService.%s did not return ErrUnauthorized without core capability", method.Name)
		}
	}
}

func TestBrowserServiceEndToEnd(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	backend := newStubBrowserBackend()

	var emitted []string
	var lastSettingsEvent BrowserSettings
	var lastTabEvent BrowserTab
	var lastList BrowserTabList
	var svc *BrowserService
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  dir,
		Backend:     backend,
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
		},
		OnChanged: func(ev browser.ChangedEvent) {
			EmitBrowserChangedEvents(svc, ev, func(name string, payload any) {
				emitted = append(emitted, name)
				switch p := payload.(type) {
				case BrowserTabList:
					lastList = p
				case BrowserSettings:
					lastSettingsEvent = p
				case BrowserTab:
					lastTabEvent = p
				}
			})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	svc = NewBrowserService(NewTestCoreGate(), mgr)

	// Status before installation.
	status, err := svc.GetStatus(ctx)
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status.State != "not_installed" || status.Installed || status.DownloadSizeBytes <= 0 {
		t.Fatalf("unexpected status: %+v", status)
	}
	verifyRes, err := svc.VerifyEngine(ctx)
	if err != nil || verifyRes.OK {
		t.Fatalf("VerifyEngine when not installed: %+v, %v", verifyRes, err)
	}

	// Settings partial patch & JSON field names.
	aiOff := false
	hidePins := true
	preset := "tablet"
	custom := "custom"
	customURL := "https://search.example.com/?q=%s"
	updatedSettings, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{
		AIAccessEnabled:       &aiOff,
		DefaultViewportPreset: &preset,
		SearchEngine:          &custom,
		CustomSearchURL:       &customURL,
		HideAnnotationPins:    &hidePins,
	})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updatedSettings.AIAccessEnabled || updatedSettings.DefaultViewportPreset != "tablet" ||
		updatedSettings.SearchEngine != "custom" || updatedSettings.CustomSearchURL != customURL ||
		!updatedSettings.AdBlockEnabled || !updatedSettings.HideAnnotationPins {
		t.Fatalf("unexpected updatedSettings: %+v", updatedSettings)
	}
	if lastSettingsEvent.SearchEngine != "custom" || lastSettingsEvent.CustomSearchURL != customURL {
		t.Fatalf("browser:settings event carried stale custom search state: %+v", lastSettingsEvent)
	}
	rawSettings, _ := json.Marshal(updatedSettings)
	var settingsJSON map[string]any
	_ = json.Unmarshal(rawSettings, &settingsJSON)
	for _, key := range []string{"searchEngine", "customSearchUrl", "defaultZoom", "defaultAppearance", "defaultViewportPreset", "aiAccessEnabled", "adBlockEnabled", "adBlockAllowlist", "hideAnnotationPins", "defaultEngine", "agentEngineSwitchPolicy", "siteEnginePreferences"} {
		if _, ok := settingsJSON[key]; !ok {
			t.Errorf("BrowserSettings JSON missing key %q: %s", key, rawSettings)
		}
	}

	// Tabs, navigation, bounds, visibility, find, adblock, and overlay.
	tab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com"})
	if err != nil || tab.URL != "https://example.com" || tab.AdBlockHost != "example.com" {
		t.Fatalf("OpenTab: %+v, %v", tab, err)
	}
	tabList, err := svc.ListTabs(ctx)
	if err != nil || len(tabList.Tabs) != 1 || tabList.ActiveTabID == nil || *tabList.ActiveTabID != tab.ID {
		t.Fatalf("ListTabs: %+v, %v", tabList, err)
	}

	if lastList.AgentProjectID != "" {
		t.Fatal("manual open should not request foreground")
	}
	if err := mgr.SelectAgentTab(browser.WithAgentProject(ctx, "proj"), tab.ID); err == nil || lastList.AgentProjectID != "" {
		t.Fatal("disabled AI access should not request foreground")
	}

	// Ad blocker methods.
	adStatus, err := svc.GetAdBlockStatus(ctx, tab.ID)
	if err != nil || !adStatus.Enabled || adStatus.Paused || adStatus.Host != "example.com" || adStatus.RuleCount == 0 {
		t.Fatalf("GetAdBlockStatus: %+v, %v", adStatus, err)
	}
	pausedStatus, err := svc.ToggleAdBlockSite(ctx, "https://example.com/page")
	if err != nil || !pausedStatus.Paused || pausedStatus.Host != "example.com" {
		t.Fatalf("ToggleAdBlockSite pause: %+v, %v", pausedStatus, err)
	}
	disabledAd, err := svc.SetAdBlockEnabled(ctx, false)
	if err != nil || disabledAd.Enabled {
		t.Fatalf("SetAdBlockEnabled(false): %+v, %v", disabledAd, err)
	}
	if _, err := svc.SetAdBlockEnabled(ctx, true); err != nil {
		t.Fatalf("SetAdBlockEnabled(true): %v", err)
	}

	// Annotation overlay methods succeed cleanly on open tab.
	if err := svc.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "c1", Body: "hi"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations: %v", err)
	}
	if err := svc.StartPinMode(ctx, tab.ID, ""); err != nil {
		t.Fatalf("StartPinMode: %v", err)
	}
	if err := svc.CancelPinMode(ctx, tab.ID); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if err := svc.FocusAnnotation(ctx, tab.ID, "c1"); err != nil {
		t.Fatalf("FocusAnnotation: %v", err)
	}
	if err := svc.SetPinsVisible(ctx, tab.ID, true); err != nil {
		t.Fatalf("SetPinsVisible: %v", err)
	}

	// Custom search URL resolves search queries.
	navTab, err := svc.Navigate(ctx, tab.ID, "edzet dhivehi")
	if err != nil || navTab.URL != "https://search.example.com/?q=edzet+dhivehi" {
		t.Fatalf("Navigate custom search: %+v, %v", navTab, err)
	}

	if err := svc.SyncBounds(ctx, BrowserViewportRect{X: 10, Y: 20, Width: 800, Height: 600, DPR: 2}); err != nil {
		t.Fatalf("SyncBounds: %v", err)
	}
	if err := svc.SetViewportVisible(ctx, true); err != nil {
		t.Fatalf("SetViewportVisible: %v", err)
	}
	if err := svc.SetZoom(ctx, tab.ID, 1.25); err != nil {
		t.Fatalf("SetZoom: %v", err)
	}
	if err := svc.SetMuted(ctx, tab.ID, true); err != nil {
		t.Fatalf("SetMuted: %v", err)
	}
	if err := svc.SetAppearance(ctx, tab.ID, "dark"); err != nil {
		t.Fatalf("SetAppearance: %v", err)
	}
	if err := svc.SetViewport(ctx, tab.ID, "mobile"); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	findRes, err := svc.FindInPage(ctx, tab.ID, "edzet", BrowserFindOptions{MatchCase: true})
	if err != nil || findRes.Matches != 3 || findRes.ActiveMatchOrdinal != 1 || !findRes.FinalUpdate {
		t.Fatalf("FindInPage: %+v, %v", findRes, err)
	}
	if err := svc.StopFindInPage(ctx, tab.ID); err != nil {
		t.Fatalf("StopFindInPage: %v", err)
	}

	// Re-enable AI and verify background tab open/navigate emit tab events with Active=false and ParentTabID.
	aiOn := true
	if _, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{AIAccessEnabled: &aiOn}); err != nil {
		t.Fatalf("enable AI: %v", err)
	}
	if err := mgr.SelectAgentTab(browser.WithAgentProject(ctx, "proj"), tab.ID); err != nil {
		t.Fatal(err)
	}
	if lastList.AgentProjectID != "proj" || lastList.ActiveTabID == nil || *lastList.ActiveTabID != tab.ID {
		t.Fatalf("missing workspace request: %+v", lastList)
	}

	bgActivate := false
	bgTab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.org", Activate: &bgActivate})
	if err != nil || bgTab.Active || bgTab.ParentTabID != tab.ID {
		t.Fatalf("background OpenTab: %+v, %v", bgTab, err)
	}
	if _, err := svc.Navigate(ctx, bgTab.ID, "https://example.org/sub"); err != nil {
		t.Fatalf("background Navigate: %v", err)
	}
	if lastTabEvent.ID != bgTab.ID || lastTabEvent.Active || lastTabEvent.URL != "https://example.org/sub" {
		t.Fatalf("browser:tab_updated event for inactive tab mismatched: %+v", lastTabEvent)
	}
	if err := svc.CloseTab(ctx, bgTab.ID); err != nil {
		t.Fatalf("CloseTab bg: %v", err)
	}

	if err := svc.CloseTab(ctx, tab.ID); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	if err := svc.ClearBrowsingData(ctx); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}
	if len(emitted) == 0 {
		t.Fatal("expected fine-grained browser events to be emitted")
	}

	// MapBrowserEngineProgress converts ready -> installed.
	prog := MapBrowserEngineProgress(browser.EngineProgress{
		Stage:   browser.EngineStateReady,
		Percent: 100,
		Message: "Ready",
	})
	if prog.Stage != "installed" || prog.Percent != 100 {
		t.Fatalf("MapBrowserEngineProgress: %+v", prog)
	}
}

func TestBrowserServiceCustomSearchPersistenceAndBlockedSchemes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	newSvc := func() (*BrowserService, *browser.Manager) {
		mgr, err := browser.NewManager(browser.ManagerOptions{
			ResolveFile: testBrowserFile,
			AppDataDir:  dir,
			Backend:     newStubBrowserBackend(),
			InstallerOptions: &browser.InstallerOptions{
				GOOS:   "darwin",
				GOARCH: "arm64",
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = mgr.Close() })
		return NewBrowserService(NewTestCoreGate(), mgr), mgr
	}

	svc1, _ := newSvc()

	// Default settings align: aiAccessEnabled=true, searchEngine=google, defaultViewportPreset=responsive.
	def, err := svc1.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !def.AIAccessEnabled || def.SearchEngine != "google" || def.DefaultViewportPreset != "responsive" {
		t.Fatalf("unexpected default desktop BrowserSettings: %+v", def)
	}

	// Reject blocked custom search URL.
	custom := "custom"
	badCustom := "javascript:alert({query})"
	if _, err := svc1.UpdateSettings(ctx, BrowserSettingsPatch{
		SearchEngine:    &custom,
		CustomSearchURL: &badCustom,
	}); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for javascript: customSearchUrl, got %v", err)
	}

	// Persist custom search URL with {query} placeholder across service/manager reload.
	tpl := "https://kagi.example.com/search?q={query}"
	if _, err := svc1.UpdateSettings(ctx, BrowserSettingsPatch{
		SearchEngine:    &custom,
		CustomSearchURL: &tpl,
	}); err != nil {
		t.Fatalf("UpdateSettings custom: %v", err)
	}

	svc2, _ := newSvc()
	reloaded, err := svc2.GetSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SearchEngine != "custom" || reloaded.CustomSearchURL != tpl {
		t.Fatalf("custom search settings did not survive reload: %+v", reloaded)
	}

	tab, err := svc2.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	navTab, err := svc2.Navigate(ctx, tab.ID, "dhivehi search")
	if err != nil || navTab.URL != "https://kagi.example.com/search?q=dhivehi+search" {
		t.Fatalf("Navigate with persisted {query} template = (%+v, %v)", navTab, err)
	}

	// Blocked explicit schemes never fall through to custom search.
	for _, blocked := range []string{"data:text/html,hi", "blob:https://example.com/1", "vbscript:x", "view-source:https://example.com", "file:///etc/passwd"} {
		if _, err := svc2.Navigate(ctx, tab.ID, blocked); !errors.Is(err, browser.ErrURLBlocked) {
			t.Fatalf("Navigate(%q) err = %v, want ErrURLBlocked", blocked, err)
		}
	}
}

func TestBrowserServiceVerifyCountAndUpdateAvailable(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	manifest := browser.RuntimeManifest{
		Platform:        "linux/amd64",
		CEFVersion:      "135.0.0",
		ChromiumVersion: "135.0.0.0",
		ArchiveName:     "Edzet-browser-runtime-linux-amd64.tar.gz",
		Size:            1024,
		SHA256:          "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		BinaryRelPath:   "libcef.so",
		HelperRelPath:   "edzet-browser-helper",
	}

	// Seed an older installed marker to test UpdateAvailable == true.
	oldDir := filepath.Join(dir, "browser-runtime", "134.0.0")
	if err := os.MkdirAll(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldDir, ".installed.json"), []byte(`{"version":"134.0.0","platform":"linux/amd64","sha256":"aaaa"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  dir,
		Backend:     newStubBrowserBackend(),
		InstallerOptions: &browser.InstallerOptions{
			GOOS:     "linux",
			GOARCH:   "amd64",
			Manifest: &manifest,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	svc := NewBrowserService(NewTestCoreGate(), mgr)
	status, err := svc.GetStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !status.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable == true when older version marker is installed")
	}

	// Install matching version files and verify CheckedFiles == 3 and UpdateAvailable == false.
	curDir := mgr.Installer().InstallDir()
	if err := os.MkdirAll(curDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(curDir, ".installed.json"), []byte(`{"version":"135.0.0","platform":"linux/amd64","sha256":"`+manifest.SHA256+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(curDir, "libcef.so"), []byte("lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(curDir, "edzet-browser-helper"), []byte("hlp"), 0o755); err != nil {
		t.Fatal(err)
	}

	verifyRes, err := svc.VerifyEngine(ctx)
	if err != nil || !verifyRes.OK || verifyRes.CheckedFiles != 3 {
		t.Fatalf("VerifyEngine = (%+v, %v), want OK=true CheckedFiles=3", verifyRes, err)
	}
	status2, err := svc.GetStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status2.UpdateAvailable {
		t.Fatalf("expected UpdateAvailable == false when installed version matches manifest")
	}
}

func TestBrowserServiceBoundsReappliedOnActivateAndVisibilityRestore(t *testing.T) {
	ctx := context.Background()
	backend := newStubBrowserBackend()
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     backend,
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	svc := NewBrowserService(NewTestCoreGate(), mgr)

	// Initial bounds recorded before any tab opens (narrow 390x844 pane).
	narrow := BrowserViewportRect{X: 100, Y: 60, Width: 390, Height: 844, DPR: 2}
	if err := svc.SyncBounds(ctx, narrow); err != nil {
		t.Fatalf("initial SyncBounds: %v", err)
	}

	tab1, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com/1"})
	if err != nil {
		t.Fatalf("OpenTab 1: %v", err)
	}
	tab2, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com/2"})
	if err != nil {
		t.Fatalf("OpenTab 2: %v", err)
	}

	// User widens side pane while tab2 is active.
	wide := BrowserViewportRect{X: 100, Y: 60, Width: 602, Height: 912, DPR: 2}
	if err := svc.SyncBounds(ctx, wide); err != nil {
		t.Fatalf("wide SyncBounds: %v", err)
	}

	// Switching back to tab1 must re-apply the latest 602x912 bounds to tab1.
	backend.boundsCalls = nil
	if err := svc.ActivateTab(ctx, tab1.ID); err != nil {
		t.Fatalf("ActivateTab(tab1): %v", err)
	}
	var tab1SawWide bool
	for _, call := range backend.boundsCalls {
		if call.tabID == tab1.ID && call.rect.Width == 602 && call.rect.Height == 912 {
			tab1SawWide = true
		}
	}
	if !tab1SawWide {
		t.Fatalf("expected ActivateTab to re-apply latest bounds (602x912) to %s, got calls=%+v", tab1.ID, backend.boundsCalls)
	}
	if got, err := mgr.GetTab(tab1.ID); err != nil || got.Bounds == nil || got.Bounds.Width != 602 || got.Bounds.Height != 912 {
		t.Fatalf("tab1 state bounds = %+v (err=%v), want 602x912", got.Bounds, err)
	}

	// Hiding and restoring viewport visibility must re-apply latest bounds to the active tab.
	if err := svc.SetViewportVisible(ctx, false); err != nil {
		t.Fatalf("SetViewportVisible(false): %v", err)
	}
	backend.boundsCalls = nil
	backend.visibleCalls = nil
	if err := svc.SetViewportVisible(ctx, true); err != nil {
		t.Fatalf("SetViewportVisible(true): %v", err)
	}
	if len(backend.boundsCalls) == 0 || backend.boundsCalls[len(backend.boundsCalls)-1].tabID != tab1.ID ||
		backend.boundsCalls[len(backend.boundsCalls)-1].rect.Width != 602 {
		t.Fatalf("expected SetViewportVisible(true) to re-apply latest bounds to %s, got %+v", tab1.ID, backend.boundsCalls)
	}
	if len(backend.visibleCalls) == 0 || !backend.visibleCalls[len(backend.visibleCalls)-1].visible {
		t.Fatalf("expected SetVisible(true) call, got %+v", backend.visibleCalls)
	}

	// Closing tab1 promotes tab2 and applies latest bounds.
	wider := BrowserViewportRect{X: 80, Y: 60, Width: 720, Height: 920, DPR: 2}
	if err := svc.SyncBounds(ctx, wider); err != nil {
		t.Fatalf("wider SyncBounds: %v", err)
	}
	backend.boundsCalls = nil
	if err := svc.CloseTab(ctx, tab1.ID); err != nil {
		t.Fatalf("CloseTab(tab1): %v", err)
	}
	var tab2SawWider bool
	for _, call := range backend.boundsCalls {
		if call.tabID == tab2.ID && call.rect.Width == 720 && call.rect.Height == 920 {
			tab2SawWider = true
		}
	}
	if !tab2SawWider {
		t.Fatalf("expected CloseTab promotion to apply latest bounds (720x920) to %s, got %+v", tab2.ID, backend.boundsCalls)
	}
}

func TestBrowserServiceWorkspaceFileMethods(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := app.NewWorkspace(db, nil)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}

	svc := NewBrowserService(NewTestCoreGate(), nil)
	AttachBrowserWorkspace(svc, w)

	created, err := svc.CreateBrowserFile(ctx, BrowserCreateFileRequest{
		Title:      "Research Session",
		InitialURL: "https://example.com/start",
		PageTitle:  "Start Page",
	})
	if err != nil {
		t.Fatalf("CreateBrowserFile: %v", err)
	}
	if created.ID == "" || created.Title != "Research Session" || len(created.Nodes) != 1 || created.Nodes[0].ID != "n1" {
		t.Fatalf("unexpected created BrowserFileDTO: %+v", created)
	}

	loaded, err := svc.GetBrowserFile(ctx, created.ID)
	if err != nil || loaded.ID != created.ID || len(loaded.Nodes) != 1 {
		t.Fatalf("GetBrowserFile: %+v, %v", loaded, err)
	}

	// Save an added child node + annotation.
	saved, err := svc.SaveBrowserFile(ctx, loaded.ID, BrowserFileSavePayload{
		Version: loaded.Version,
		Meta: trail.BrowserSettingsMeta{
			ActiveNode: "n2",
			Zoom:       1.25,
			Appearance: "dark",
			Viewport:   "desktop",
		},
		Nodes: []trail.TrailNode{
			{ID: "n1", Title: "Start Page", URL: "https://example.com/start"},
			{ID: "n2", ParentID: "n1", Title: "Deep Dive", URL: "https://example.com/deep", Active: true},
		},
		Annotations: []trail.Annotation{
			{ID: "c1", NodeID: "n2", Selector: "article h1", Body: "Key takeaway", Color: "green"},
		},
	})
	if err != nil {
		t.Fatalf("SaveBrowserFile: %v", err)
	}
	if saved.Version <= loaded.Version || len(saved.Nodes) != 2 || len(saved.Annotations) != 1 || saved.Meta.Zoom != 1.25 {
		t.Fatalf("unexpected saved BrowserFileDTO: %+v", saved)
	}

	// Extract n2 into its own standalone kind: browser file.
	extracted, err := svc.ExtractBrowserNode(ctx, saved.ID, "n2", "Extracted Deep Dive")
	if err != nil {
		t.Fatalf("ExtractBrowserNode: %v", err)
	}
	if extracted.ID == saved.ID || extracted.Title != "Extracted Deep Dive" || len(extracted.Nodes) != 1 || len(extracted.Annotations) != 1 {
		t.Fatalf("unexpected extracted BrowserFileDTO: %+v", extracted)
	}
	if extracted.Nodes[0].ID != "n1" || extracted.Annotations[0].NodeID != "n1" {
		t.Fatalf("expected extracted node and annotation remapped to n1, got %+v", extracted)
	}
}

func TestWindowsBrowserStatusUsesSystemRuntime(t *testing.T) {
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile:      testBrowserFile,
		AppDataDir:       t.TempDir(),
		Backend:          newStubBrowserBackend(),
		InstallerOptions: &browser.InstallerOptions{GOOS: "windows", GOARCH: "amd64"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	svc := NewBrowserService(NewTestCoreGate(), mgr)
	status, err := svc.GetStatus(t.Context())
	if err != nil || !status.SystemManaged || status.DownloadSizeBytes != 0 || status.SHA256 != "" || status.InstallPath != "" || status.UpdateAvailable {
		t.Fatalf("system runtime status: %+v, %v", status, err)
	}
	if !status.Installed && !strings.Contains(status.Error, "WebView2") {
		t.Fatalf("no repair guidance: %+v", status)
	}
}

func testBrowserFile(_ context.Context, project, _ string) (string, string, error) {
	if project == "" {
		project = "proj"
	}
	return project, "test-browser", nil
}

type desktopMultiEngineBackend struct {
	*stubBrowserBackend
	dirty      browser.DirtyFormState
	diagFn     func(tabID, instanceToken string, ev browser.DiagnosticEvent)
	lastTokens map[string]string
}

func newDesktopMultiEngineBackend() *desktopMultiEngineBackend {
	return &desktopMultiEngineBackend{
		stubBrowserBackend: newStubBrowserBackend(),
		lastTokens:         make(map[string]string),
	}
}

func (b *desktopMultiEngineBackend) OpenTab(ctx context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	b.lastTokens[req.TabID] = req.InstanceToken
	return b.stubBrowserBackend.OpenTab(ctx, req)
}

func (b *desktopMultiEngineBackend) CheckDirtyForm(context.Context, string) (browser.DirtyFormState, error) {
	return b.dirty, nil
}

func (b *desktopMultiEngineBackend) SetDiagnosticHandler(fn func(tabID, instanceToken string, ev browser.DiagnosticEvent)) {
	b.diagFn = fn
}

func TestBrowserServiceMultiEngineAndEvents(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	chromBackend := newDesktopMultiEngineBackend()
	wkBackend := newDesktopMultiEngineBackend()

	var (
		emittedNames   []string
		lastEnginesEvt BrowserEnginesStatus
		lastTabsEvt    BrowserTabList
		lastDiagEvt    BrowserDiagnosticEvent
		switchReqCh    = make(chan BrowserEngineSwitchRequest, 2)
		svc            *BrowserService
	)
	emit := func(name string, payload any) {
		emittedNames = append(emittedNames, name)
		switch p := payload.(type) {
		case BrowserEnginesStatus:
			lastEnginesEvt = p
		case BrowserTabList:
			lastTabsEvt = p
		case BrowserDiagnosticEvent:
			lastDiagEvt = p
		case BrowserEngineSwitchRequest:
			switchReqCh <- p
		}
	}

	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  dir,
		Backends: []browser.EngineRegistration{
			{ID: browser.EngineChromium, Backend: chromBackend},
			{ID: browser.EngineWebKit, Backend: wkBackend},
		},
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
		},
		OnChanged: func(ev browser.ChangedEvent) {
			EmitBrowserChangedEvents(svc, ev, emit)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	svc = NewBrowserService(NewTestCoreGate(), mgr)
	AttachBrowserEventEmitter(svc, emit)

	// 1. ListEngines reports both Chromium and WebKit on darwin/arm64.
	enginesStatus, err := svc.ListEngines(ctx)
	if err != nil {
		t.Fatalf("ListEngines: %v", err)
	}
	if enginesStatus.Platform != "darwin/arm64" || enginesStatus.DefaultEngine != "chromium" || enginesStatus.AgentSwitchPolicy != "automatic" || len(enginesStatus.Engines) != 2 {
		t.Fatalf("unexpected ListEngines: %+v", enginesStatus)
	}
	if enginesStatus.Engines[0].ID != "chromium" || enginesStatus.Engines[1].ID != "webkit" || !enginesStatus.Engines[1].SystemManaged || !enginesStatus.Engines[1].Installed {
		t.Fatalf("unexpected engine entries: %+v", enginesStatus.Engines)
	}

	// 2. OpenTab with explicit Engine opens directly on WebKit; default opens on Chromium.
	wkTab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://media.example.com/watch", Engine: "webkit"})
	if err != nil || wkTab.Engine != "webkit" || wkTab.EngineGeneration != 1 {
		t.Fatalf("OpenTab(webkit) = (%+v, %v)", wkTab, err)
	}
	tab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://alice:pw@video.example.com/clip?token=secret999"})
	if err != nil || tab.Engine != "chromium" || tab.EngineGeneration != 1 {
		t.Fatalf("OpenTab(chromium) = (%+v, %v)", tab, err)
	}
	if err := svc.SyncBounds(ctx, BrowserViewportRect{X: 10, Y: 20, Width: 900, Height: 640, DPR: 2}); err != nil {
		t.Fatal(err)
	}

	// 3. Diagnostics & compatibility suggestion + dismiss with remember.
	chromBackend.diagFn(tab.ID, chromBackend.lastTokens[tab.ID], browser.DiagnosticEvent{
		Kind:        browser.DiagMediaUnsupportedCodec,
		Severity:    "error",
		Summary:     "Failed playing https://alice:pw@cdn.example.com/v.mp4?token=secret111",
		Codec:       "avc1.64001f",
		MediaOrigin: "https://alice:pw@cdn.example.com/v.mp4?token=secret111",
	})
	if lastDiagEvt.TabID != tab.ID || lastDiagEvt.Kind != string(browser.DiagMediaUnsupportedCodec) || strings.Contains(lastDiagEvt.Summary, "secret111") {
		t.Fatalf("unexpected browser:diagnostics event: %+v", lastDiagEvt)
	}
	diag, err := svc.GetTabDiagnostics(ctx, tab.ID)
	if err != nil {
		t.Fatalf("GetTabDiagnostics: %v", err)
	}
	if diag.TabID != tab.ID || diag.Engine != "chromium" || diag.SuggestedEngine != "webkit" || len(diag.Issues) != 1 || strings.Contains(diag.URL, "secret999") {
		t.Fatalf("unexpected GetTabDiagnostics: %+v", diag)
	}
	tabsWithSuggestion, err := svc.ListTabs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var foundSuggestion *BrowserCompatSuggestion
	for _, item := range tabsWithSuggestion.Tabs {
		if item.ID == tab.ID {
			foundSuggestion = item.CompatibilitySuggestion
		}
	}
	if foundSuggestion == nil || foundSuggestion.SuggestedEngine != "webkit" || foundSuggestion.Host != "video.example.com" {
		t.Fatalf("expected CompatibilitySuggestion on BrowserTab, got %+v", foundSuggestion)
	}
	if err := svc.DismissCompatibilitySuggestion(ctx, tab.ID, true); err != nil {
		t.Fatalf("DismissCompatibilitySuggestion: %v", err)
	}
	diagAfterDismiss, err := svc.GetTabDiagnostics(ctx, tab.ID)
	if err != nil || !diagAfterDismiss.SuggestionDismissed || diagAfterDismiss.RememberedEngine != "chromium" {
		t.Fatalf("unexpected diagnostics after dismiss+remember: %+v, %v", diagAfterDismiss, err)
	}

	// 4. Site engine preferences + partial BrowserSettingsPatch never clobbers SiteEnginePreferences.
	if err := svc.SetSiteEnginePreference(ctx, "https://vimeo.com/12345", "webkit"); err != nil {
		t.Fatalf("SetSiteEnginePreference: %v", err)
	}
	zoom := 1.25
	patched, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{DefaultZoom: &zoom})
	if err != nil {
		t.Fatalf("partial UpdateSettings: %v", err)
	}
	if patched.SiteEnginePreferences["vimeo.com"] != "webkit" || patched.SiteEnginePreferences["video.example.com"] != "chromium" {
		t.Fatalf("partial BrowserSettingsPatch clobbered SiteEnginePreferences: %+v", patched.SiteEnginePreferences)
	}
	if lastEnginesEvt.SitePreferences["vimeo.com"] != "webkit" {
		t.Fatalf("expected browser:engines event with updated site preferences, got %+v", lastEnginesEvt)
	}

	// 5. Dirty form protection returns NeedsConfirmation=true with nil error, Force=true completes switch.
	chromBackend.dirty = browser.DirtyFormState{Dirty: true, FieldCount: 3}
	confirmRes, err := svc.SwitchTabEngine(ctx, tab.ID, "webkit", BrowserSwitchEngineOptions{Remember: true})
	if err != nil {
		t.Fatalf("expected nil error with NeedsConfirmation=true on dirty form, got err=%v", err)
	}
	if confirmRes.Switched || !confirmRes.NeedsConfirmation || confirmRes.DirtyFieldCount != 3 || confirmRes.Engine != "chromium" {
		t.Fatalf("unexpected dirty-form switch result: %+v", confirmRes)
	}
	wkBackend.boundsCalls = nil
	switchedRes, err := svc.SwitchTabEngine(ctx, tab.ID, "webkit", BrowserSwitchEngineOptions{Force: true, Remember: true})
	if err != nil {
		t.Fatalf("forced SwitchTabEngine: %v", err)
	}
	if !switchedRes.Switched || switchedRes.PreviousEngine != "chromium" || switchedRes.Engine != "webkit" || switchedRes.Tab.Engine != "webkit" || switchedRes.Tab.EngineGeneration != 2 {
		t.Fatalf("unexpected forced switch result: %+v", switchedRes)
	}
	if len(switchedRes.UnavailableFeatures) == 0 || len(switchedRes.Limitations) == 0 {
		t.Fatalf("expected WebKit limitations & unavailable features, got %+v", switchedRes)
	}
	if len(wkBackend.boundsCalls) == 0 {
		t.Fatal("expected bounds reapplied to WebKit backend after SwitchTabEngine")
	}

	// 6. ClearSiteEnginePreferences clears all remembered site preferences.
	if err := svc.ClearSiteEnginePreferences(ctx); err != nil {
		t.Fatalf("ClearSiteEnginePreferences: %v", err)
	}
	clearedSettings, err := svc.GetSettings(ctx)
	if err != nil || len(clearedSettings.SiteEnginePreferences) != 0 {
		t.Fatalf("expected empty SiteEnginePreferences after clear, got %+v, %v", clearedSettings.SiteEnginePreferences, err)
	}

	// 7. Ask-first approval request emits redacted BrowserEngineSwitchRequest + RespondEngineSwitchRequest approves,
	//    and EmitBrowserChangedEvents emits foreground BrowserTabsEvent with AgentProjectID/AgentDocumentID on tab_engine_switched.
	askPolicy := "ask"
	if _, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{AgentEngineSwitchPolicy: &askPolicy}); err != nil {
		t.Fatalf("set ask policy: %v", err)
	}
	agentCtx := browser.WithAgentProject(ctx, "proj")
	switchDone := make(chan error, 1)
	go func() {
		_, sErr := mgr.SwitchTabEngine(agentCtx, tab.ID, browser.EngineChromium, browser.SwitchOptions{
			FromAgent: true,
			RunID:     "run-1",
			Reason:    "Need full CDP DevTools",
		})
		switchDone <- sErr
	}()

	reqEvt := <-switchReqCh
	if reqEvt.RequestID == "" || reqEvt.TabID != tab.ID || reqEvt.CurrentEngine != "webkit" || reqEvt.TargetEngine != "chromium" {
		t.Fatalf("unexpected BrowserEngineSwitchRequest: %+v", reqEvt)
	}
	if strings.Contains(reqEvt.URL, "secret999") || strings.Contains(reqEvt.URL, "pw") {
		t.Fatalf("BrowserEngineSwitchRequest leaked URL secrets: %q", reqEvt.URL)
	}
	if err := svc.RespondEngineSwitchRequest(ctx, reqEvt.RequestID, true, true); err != nil {
		t.Fatalf("RespondEngineSwitchRequest: %v", err)
	}
	if err := <-switchDone; err != nil {
		t.Fatalf("agent SwitchTabEngine after approval: %v", err)
	}
	if lastTabsEvt.AgentProjectID != "proj" || lastTabsEvt.AgentDocumentID != "test-browser" || lastTabsEvt.ActiveTabID == nil || *lastTabsEvt.ActiveTabID != tab.ID {
		t.Fatalf("expected foreground BrowserTabsEvent on agent tab_engine_switched, got %+v", lastTabsEvt)
	}
	afterApprovalSettings, err := svc.GetSettings(ctx)
	if err != nil || afterApprovalSettings.SiteEnginePreferences["video.example.com"] != "chromium" {
		t.Fatalf("expected remembered site preference after approval(remember=true), got %+v, %v", afterApprovalSettings.SiteEnginePreferences, err)
	}
}

func TestBrowserServiceSaveTabScreenshotToVault(t *testing.T) {
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	ctx := gate.WithCore(context.Background())
	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ws := app.NewWorkspace(db, nil)
	if err := ws.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	backend := newStubBrowserBackend()
	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: ws.ResolveBrowserFile,
		AppDataDir:  dir,
		Backend:     backend,
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	svc := NewBrowserService(gate, mgr)
	AttachBrowserWorkspace(svc, ws)

	tab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com/pricing?token=secret"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	saved, err := svc.SaveTabScreenshotToVault(ctx, tab.ID, BrowserScreenshotOptions{
		Selector: "#pricing-card",
		Padding:  8,
		Format:   "png",
	})
	if err != nil {
		t.Fatalf("SaveTabScreenshotToVault: %v", err)
	}
	if !strings.HasPrefix(saved.AssetPath, "assets/") || !strings.HasSuffix(saved.AssetPath, ".png") {
		t.Fatalf("unexpected AssetPath: %+v", saved)
	}
	if saved.Width != 320 || saved.Height != 200 || saved.Selector != "#pricing-card" || saved.ElementLabel != "Pricing Card" || saved.TargetKind != "element" {
		t.Fatalf("unexpected saved screenshot metadata: %+v", saved)
	}
	if strings.Contains(saved.URL, "secret") {
		t.Fatalf("expected URL redaction, got %q", saved.URL)
	}
	assetsDir, err := ws.AssetsDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(assetsDir, filepath.Base(saved.AssetPath))); err != nil {
		t.Fatalf("expected saved screenshot file on disk: %v", err)
	}
}
