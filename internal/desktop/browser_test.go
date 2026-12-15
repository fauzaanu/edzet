package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"edzet/internal/browser"
	"edzet/internal/model"
)

type stubBrowserBackend struct {
	tabs map[string]browser.TabState
}

func newStubBrowserBackend() *stubBrowserBackend {
	return &stubBrowserBackend{tabs: make(map[string]browser.TabState)}
}

func (b *stubBrowserBackend) Init(context.Context, browser.BackendConfig) error { return nil }
func (b *stubBrowserBackend) Shutdown(context.Context) error                    { return nil }
func (b *stubBrowserBackend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	st := browser.TabState{
		ID:         req.TabID,
		ProfileID:  req.ProfileID,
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
func (b *stubBrowserBackend) Reload(context.Context, string, bool) error               { return nil }
func (b *stubBrowserBackend) Stop(context.Context, string) error                       { return nil }
func (b *stubBrowserBackend) GoBack(context.Context, string) error                     { return nil }
func (b *stubBrowserBackend) GoForward(context.Context, string) error                  { return nil }
func (b *stubBrowserBackend) SetZoom(context.Context, string, float64) error           { return nil }
func (b *stubBrowserBackend) SetMuted(context.Context, string, bool) error             { return nil }
func (b *stubBrowserBackend) SetAppearance(context.Context, string, browser.Appearance) error {
	return nil
}
func (b *stubBrowserBackend) SetViewport(context.Context, string, browser.ViewportSetting) error {
	return nil
}
func (b *stubBrowserBackend) SetBounds(context.Context, string, browser.ViewportRect) error {
	return nil
}
func (b *stubBrowserBackend) SetVisible(context.Context, string, bool) error { return nil }
func (b *stubBrowserBackend) FindInPage(_ context.Context, _, query string, _, _ bool) (browser.FindResult, error) {
	if query == "" {
		return browser.FindResult{Final: true}, nil
	}
	return browser.FindResult{Count: 3, ActiveMatch: 1, Final: true}, nil
}
func (b *stubBrowserBackend) DevToolsEndpoint(context.Context, string) (string, error) { return "", nil }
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
func (b *stubBrowserBackend) ClearProfileData(context.Context, string) error           { return nil }

func TestBrowserServiceRequiresCoreOnEveryMethod(t *testing.T) {
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewBrowserService(gate, nil)

	// Every method called in frontend/src/lib/api/browser.ts must exist on BrowserService.
	expectedMethods := []string{
		"GetStatus", "InstallEngine", "CancelInstall", "VerifyEngine", "UpdateEngine", "UninstallEngine",
		"ListTabs", "OpenTab", "CloseTab", "ActivateTab", "Navigate", "GoBack", "GoForward", "Reload",
		"Stop", "SetZoom", "SetMuted", "SetAppearance", "SetViewport", "FindInPage", "StopFindInPage",
		"SyncBounds", "SetViewportVisible", "TakeControl", "HandBack",
		"ListProfiles", "CreateProfile", "DeleteProfile", "ClearProfileData",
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
	var svc *BrowserService
	mgr, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: dir,
		Backend:    backend,
		InstallerOptions: &browser.InstallerOptions{
			GOOS:   "darwin",
			GOARCH: "arm64",
		},
		OnChanged: func(ev browser.ChangedEvent) {
			EmitBrowserChangedEvents(svc, ev, func(name string, payload any) {
				emitted = append(emitted, name)
				switch p := payload.(type) {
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
	if status.State != "not_installed" || status.Installed || status.DownloadSizeBytes <= 0 || status.DiskUsage.ProfileCount != 2 {
		t.Fatalf("unexpected status: %+v", status)
	}
	verifyRes, err := svc.VerifyEngine(ctx)
	if err != nil || verifyRes.OK {
		t.Fatalf("VerifyEngine when not installed: %+v, %v", verifyRes, err)
	}

	// Profiles.
	profiles, err := svc.ListProfiles(ctx)
	if err != nil || len(profiles) != 2 || profiles[0].Kind != "default" || profiles[1].Kind != "incognito" {
		t.Fatalf("ListProfiles: %+v, %v", profiles, err)
	}
	workProf, err := svc.CreateProfile(ctx, "Work")
	if err != nil || workProf.Kind != "named" || workProf.Name != "Work" {
		t.Fatalf("CreateProfile: %+v, %v", workProf, err)
	}

	// Settings partial patch & JSON field names.
	aiOff := false
	preset := "tablet"
	custom := "custom"
	customURL := "https://search.example.com/?q=%s"
	updatedSettings, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{
		AIAccessEnabled:       &aiOff,
		DefaultViewportPreset: &preset,
		SearchEngine:          &custom,
		CustomSearchURL:       &customURL,
	})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updatedSettings.AIAccessEnabled || updatedSettings.DefaultViewportPreset != "tablet" ||
		updatedSettings.SearchEngine != "custom" || updatedSettings.CustomSearchURL != customURL {
		t.Fatalf("unexpected updatedSettings: %+v", updatedSettings)
	}
	if lastSettingsEvent.SearchEngine != "custom" || lastSettingsEvent.CustomSearchURL != customURL {
		t.Fatalf("browser:settings event carried stale custom search state: %+v", lastSettingsEvent)
	}
	rawSettings, _ := json.Marshal(updatedSettings)
	var settingsJSON map[string]any
	_ = json.Unmarshal(rawSettings, &settingsJSON)
	for _, key := range []string{"searchEngine", "customSearchUrl", "defaultZoom", "defaultAppearance", "defaultViewportPreset", "aiAccessEnabled", "defaultProfileId"} {
		if _, ok := settingsJSON[key]; !ok {
			t.Errorf("BrowserSettings JSON missing key %q: %s", key, rawSettings)
		}
	}

	// Tabs, navigation, bounds, visibility, find, and TakeControl/HandBack.
	tab, err := svc.OpenTab(ctx, BrowserOpenTabOptions{URL: "https://example.com", ProfileID: workProf.ID})
	if err != nil || tab.URL != "https://example.com" || tab.ProfileID != workProf.ID {
		t.Fatalf("OpenTab: %+v, %v", tab, err)
	}
	tabList, err := svc.ListTabs(ctx)
	if err != nil || len(tabList.Tabs) != 1 || tabList.ActiveTabID == nil || *tabList.ActiveTabID != tab.ID {
		t.Fatalf("ListTabs: %+v, %v", tabList, err)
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

	// Re-enable AI, claim tab as agent, then TakeControl & HandBack.
	aiOn := true
	if _, err := svc.UpdateSettings(ctx, BrowserSettingsPatch{AIAccessEnabled: &aiOn}); err != nil {
		t.Fatalf("enable AI: %v", err)
	}
	if _, err := mgr.ClaimAgent(tab.ID, "run-42"); err != nil {
		t.Fatalf("ClaimAgent: %v", err)
	}
	humanTab, err := svc.TakeControl(ctx, tab.ID)
	if err != nil || humanTab.Controller != "human" || !humanTab.AgentOwned || humanTab.AgentLabel != "run-42" {
		t.Fatalf("TakeControl: %+v, %v", humanTab, err)
	}
	handedBack, err := svc.HandBack(ctx, tab.ID)
	if err != nil || handedBack.Controller != "ai" || !handedBack.AgentOwned {
		t.Fatalf("HandBack: %+v, %v", handedBack, err)
	}
	if lastTabEvent.ID != tab.ID || lastTabEvent.Controller != "ai" || !lastTabEvent.AgentOwned {
		t.Fatalf("browser:tab_updated event after HandBack mismatched: %+v", lastTabEvent)
	}

	if err := svc.CloseTab(ctx, tab.ID); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	if err := svc.ClearProfileData(ctx, workProf.ID); err != nil {
		t.Fatalf("ClearProfileData: %v", err)
	}
	if err := svc.DeleteProfile(ctx, workProf.ID); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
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
