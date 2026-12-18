package browser

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/browser/adblock"
	"edzet/internal/browser/annotations"
	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

// multiEngineMockBackend extends mockBackend with full optional capability
// interfaces (OverlayBackend, CookieBackend, ContentRulesBackend,
// DirtyFormProbeBackend, DiagnosticsBackend) and fault injection for switch tests.
type multiEngineMockBackend struct {
	*mockBackend

	initErr       error
	openErr       error
	dirtyState    DirtyFormState
	cookies       []Cookie
	openReqs      []OpenTabRequest
	navCalls      []string
	zoomCalls     []float64
	mutedCalls    []bool
	overlayCalls  int
	syncAnnCalls  int
	cosmeticCalls []string
	invalidated   map[string][]uint64
	syncedRules   []struct {
		enabled bool
		json    string
	}
	onOverlayAnn  func(tabID, instanceToken string, ev annotations.OverlayEvent)
	onBackendDiag func(tabID, instanceToken string, ev DiagnosticEvent)
}

func newMultiEngineMockBackend() *multiEngineMockBackend {
	return &multiEngineMockBackend{
		mockBackend: newMockBackend(),
		invalidated: make(map[string][]uint64),
	}
}

func (b *multiEngineMockBackend) Init(ctx context.Context, cfg BackendConfig) error {
	b.mu.Lock()
	initErr := b.initErr
	b.mu.Unlock()
	if initErr != nil {
		return initErr
	}
	return b.mockBackend.Init(ctx, cfg)
}

func (b *multiEngineMockBackend) OpenTab(ctx context.Context, req OpenTabRequest) (TabState, error) {
	b.mu.Lock()
	openErr := b.openErr
	b.openReqs = append(b.openReqs, req)
	b.mu.Unlock()
	if openErr != nil {
		return TabState{}, openErr
	}
	return b.mockBackend.OpenTab(ctx, req)
}

func (b *multiEngineMockBackend) Navigate(ctx context.Context, tabID, rawURL string) error {
	b.mu.Lock()
	b.navCalls = append(b.navCalls, tabID+"|"+rawURL)
	b.mu.Unlock()
	return b.mockBackend.Navigate(ctx, tabID, rawURL)
}

func (b *multiEngineMockBackend) SetZoom(ctx context.Context, tabID string, zoom float64) error {
	b.mu.Lock()
	b.zoomCalls = append(b.zoomCalls, zoom)
	b.mu.Unlock()
	return b.mockBackend.SetZoom(ctx, tabID, zoom)
}

func (b *multiEngineMockBackend) SetMuted(ctx context.Context, tabID string, muted bool) error {
	b.mu.Lock()
	b.mutedCalls = append(b.mutedCalls, muted)
	b.mu.Unlock()
	return b.mockBackend.SetMuted(ctx, tabID, muted)
}

func (b *multiEngineMockBackend) SetAnnotationHandler(fn func(tabID, instanceToken string, ev annotations.OverlayEvent)) {
	b.mu.Lock()
	b.onOverlayAnn = fn
	b.mu.Unlock()
}

func (b *multiEngineMockBackend) EnsureOverlay(_ context.Context, _ string) error {
	b.mu.Lock()
	b.overlayCalls++
	b.mu.Unlock()
	return nil
}

func (b *multiEngineMockBackend) SyncAnnotations(_ context.Context, _ string, _ []annotations.OverlayAnnotation, _ bool, _ string) error {
	b.mu.Lock()
	b.syncAnnCalls++
	b.mu.Unlock()
	return nil
}

func (b *multiEngineMockBackend) StartPinMode(_ context.Context, _, _ string) error   { return nil }
func (b *multiEngineMockBackend) CancelPinMode(_ context.Context, _ string) error     { return nil }
func (b *multiEngineMockBackend) AddNoteAtPoint(_ context.Context, _ string, _, _ float64) error {
	return nil
}
func (b *multiEngineMockBackend) FocusAnnotation(_ context.Context, _, _ string) error { return nil }
func (b *multiEngineMockBackend) SetPinsVisible(_ context.Context, _ string, _ bool) error {
	return nil
}
func (b *multiEngineMockBackend) SyncCosmeticCSS(_ context.Context, _, css string) error {
	b.mu.Lock()
	b.cosmeticCalls = append(b.cosmeticCalls, css)
	b.mu.Unlock()
	return nil
}
func (b *multiEngineMockBackend) CaptureViewportPreview(_ context.Context, _ string) (string, error) {
	return "data:image/jpeg;base64,d2Via2l0", nil
}
func (b *multiEngineMockBackend) InvalidateRefs(tabID string, epoch uint64) {
	b.mu.Lock()
	b.invalidated[tabID] = append(b.invalidated[tabID], epoch)
	b.mu.Unlock()
}
func (b *multiEngineMockBackend) GetCookies(_ context.Context, _, _ string) ([]Cookie, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Cookie(nil), b.cookies...), nil
}
func (b *multiEngineMockBackend) SyncAdBlockRules(_ context.Context, enabled bool, rulesJSON string) error {
	b.mu.Lock()
	b.syncedRules = append(b.syncedRules, struct {
		enabled bool
		json    string
	}{enabled: enabled, json: rulesJSON})
	b.mu.Unlock()
	return nil
}
func (b *multiEngineMockBackend) CheckDirtyForm(_ context.Context, _ string) (DirtyFormState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dirtyState, nil
}
func (b *multiEngineMockBackend) SetDiagnosticHandler(fn func(tabID, instanceToken string, ev DiagnosticEvent)) {
	b.mu.Lock()
	b.onBackendDiag = fn
	b.mu.Unlock()
}

func (b *multiEngineMockBackend) lastOpenToken() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.openReqs) == 0 {
		return ""
	}
	return b.openReqs[len(b.openReqs)-1].InstanceToken
}

func (b *multiEngineMockBackend) emitTabEvent(ev TabEvent) {
	b.mu.Lock()
	cb := b.cfg.OnTabEvent
	b.mu.Unlock()
	if cb != nil {
		cb(ev)
	}
}

func newDualEngineTestManager(t *testing.T, extraOpts ...func(*ManagerOptions)) (*Manager, *multiEngineMockBackend, *mockCDP, *multiEngineMockBackend) {
	t.Helper()
	chromiumBE := newMultiEngineMockBackend()
	chromiumCDP := newMockCDP()
	webkitBE := newMultiEngineMockBackend()

	opts := ManagerOptions{
		ResolveFile:      testBrowserFile,
		AppDataDir:       t.TempDir(),
		InstallerOptions: &InstallerOptions{GOOS: "darwin", GOARCH: "arm64"},
		Backends: []EngineRegistration{
			{ID: EngineChromium, Backend: chromiumBE, CDP: chromiumCDP},
			{ID: EngineWebKit, Backend: webkitBE},
		},
	}
	for _, fn := range extraOpts {
		if fn != nil {
			fn(&opts)
		}
	}
	mgr, err := NewManager(opts)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr, chromiumBE, chromiumCDP, webkitBE
}

func TestMultiEngineCoexistenceAndListEngines(t *testing.T) {
	mgr, chromiumBE, chromiumCDP, webkitBE := newDualEngineTestManager(t)
	ctx := context.Background()

	status := mgr.ListEngines(ctx)
	if status.Platform != "darwin/arm64" || status.DefaultEngine != EngineChromium || status.AgentSwitchPolicy != AgentSwitchAutomatic {
		t.Fatalf("unexpected EnginesStatus header: %+v", status)
	}
	if len(status.Engines) != 2 || status.Engines[0].ID != EngineChromium || status.Engines[1].ID != EngineWebKit {
		t.Fatalf("unexpected EnginesStatus list: %+v", status.Engines)
	}
	if !status.Engines[1].SystemManaged || !status.Engines[1].Ready || status.Engines[1].Capabilities.MediaCodecs != "system_codecs" {
		t.Fatalf("expected WebKit system-managed ready with system_codecs: %+v", status.Engines[1])
	}
	if status.Engines[0].Capabilities.MediaCodecs != "open_codecs" || len(status.Engines[1].Limitations) == 0 {
		t.Fatalf("unexpected capabilities/limitations: %+v", status.Engines)
	}

	// Open Tab A on Chromium (default) and Tab B on WebKit explicitly.
	tabA, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/a"})
	if err != nil {
		t.Fatalf("OpenTab A: %v", err)
	}
	tabB, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/b", Engine: EngineWebKit})
	if err != nil {
		t.Fatalf("OpenTab B: %v", err)
	}
	if tabA.Engine != EngineChromium || tabA.EngineGeneration != 1 {
		t.Fatalf("unexpected Tab A engine: %+v", tabA)
	}
	if tabB.Engine != EngineWebKit || tabB.EngineGeneration != 1 {
		t.Fatalf("unexpected Tab B engine: %+v", tabB)
	}

	// Wire CDP endpoint for Chromium tab A; WebKit tab B has no CDP and uses OverlayBackend.
	chromiumBE.mu.Lock()
	chromiumBE.endpoints[tabA.ID] = "ws://127.0.0.1:9222/devtools/page/A"
	chromiumBE.mu.Unlock()

	if _, err := mgr.Navigate(ctx, tabA.ID, "https://example.com/a2"); err != nil {
		t.Fatalf("Navigate A: %v", err)
	}
	if _, err := mgr.Navigate(ctx, tabB.ID, "https://example.com/b2"); err != nil {
		t.Fatalf("Navigate B: %v", err)
	}
	if err := mgr.EnsureOverlay(ctx, tabA.ID); err != nil {
		t.Fatalf("EnsureOverlay A: %v", err)
	}
	if err := mgr.EnsureOverlay(ctx, tabB.ID); err != nil {
		t.Fatalf("EnsureOverlay B: %v", err)
	}

	chromiumCDP.mu.Lock()
	cdpOverlay := chromiumCDP.ensureOverlay
	chromiumCDP.mu.Unlock()
	webkitBE.mu.Lock()
	wkOverlay := webkitBE.overlayCalls
	wkNavs := len(webkitBE.navCalls)
	webkitBE.mu.Unlock()
	chromiumBE.mu.Lock()
	chrNavs := len(chromiumBE.navCalls)
	chromiumBE.mu.Unlock()

	if cdpOverlay != 1 || wkOverlay != 1 || chrNavs != 1 || wkNavs != 1 {
		t.Fatalf("expected isolated routing: cdpOverlay=%d wkOverlay=%d chrNavs=%d wkNavs=%d", cdpOverlay, wkOverlay, chrNavs, wkNavs)
	}

	// CookieBackend fallback works for WebKit tab without CDP.
	webkitBE.mu.Lock()
	webkitBE.cookies = []Cookie{{Name: "sid", Value: "wk-secret-cookie"}}
	webkitBE.mu.Unlock()
	if got := mgr.cookieHeaderForURL(ctx, tabB.ID, "https://example.com/file.bin"); got != "sid=wk-secret-cookie" {
		t.Fatalf("cookieHeaderForURL on WebKit tab = %q, want sid=wk-secret-cookie", got)
	}

	// WebKit CaptureViewportPreview routes via OverlayBackend.
	preview, err := mgr.CaptureViewportPreview(ctx, tabB.ID)
	if err != nil || preview != "data:image/jpeg;base64,d2Via2l0" {
		t.Fatalf("CaptureViewportPreview WebKit = (%q, %v)", preview, err)
	}

	// Closing Tab B promotes Tab A cleanly on Chromium's backend without touching WebKit.
	if err := mgr.CloseTab(ctx, tabB.ID); err != nil {
		t.Fatalf("CloseTab B: %v", err)
	}
	if mgr.ActiveTabID() != tabA.ID {
		t.Fatalf("expected Tab A promoted active, got %q", mgr.ActiveTabID())
	}
}

func TestSwitchTabEngineStateMachinePreservesStateAndInvalidatesRefs(t *testing.T) {
	var eventsMu sync.Mutex
	var events []ChangedEvent

	mgr, chromiumBE, chromiumCDP, webkitBE := newDualEngineTestManager(t, func(o *ManagerOptions) {
		o.OnChanged = func(ev ChangedEvent) {
			eventsMu.Lock()
			events = append(events, ev)
			eventsMu.Unlock()
		}
	})
	ctx := context.Background()

	bounds := ViewportRect{X: 10, Y: 40, Width: 1000, Height: 700, DeviceScaleFactor: 2}
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{
		URL:    "https://video.example.com/watch/42",
		Bounds: &bounds,
	})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	_ = mgr.SetZoom(ctx, tab.ID, 1.25)
	_ = mgr.SetMuted(ctx, tab.ID, true)
	_ = mgr.SetAppearance(ctx, tab.ID, AppearanceDark)
	_ = mgr.SetViewport(ctx, tab.ID, ViewportSetting{Preset: "desktop", Width: 1280, Height: 800})

	before, _ := mgr.GetTab(tab.ID)
	oldToken := chromiumBE.lastOpenToken()

	res, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{})
	if err != nil {
		t.Fatalf("SwitchTabEngine: %v", err)
	}
	if !res.Switched || res.PreviousEngine != EngineChromium || res.Engine != EngineWebKit {
		t.Fatalf("unexpected SwitchResult: %+v", res)
	}
	if res.Tab.ID != before.ID ||
		res.Tab.URL != before.URL ||
		res.Tab.ProjectID != before.ProjectID ||
		res.Tab.DocumentID != before.DocumentID ||
		res.Tab.Zoom != 1.25 ||
		!res.Tab.Muted ||
		res.Tab.Appearance != AppearanceDark ||
		res.Tab.Viewport.Preset != "desktop" ||
		res.Tab.Engine != EngineWebKit ||
		res.Tab.EngineGeneration != 2 ||
		res.Tab.Epoch <= before.Epoch {
		t.Fatalf("switch did not preserve state / bump generation & epoch:\nbefore=%+v\nafter=%+v", before, res.Tab)
	}

	newToken := webkitBE.lastOpenToken()
	if newToken == "" || newToken == oldToken {
		t.Fatalf("expected fresh InstanceToken on target engine, old=%q new=%q", oldToken, newToken)
	}

	// Old CDP and old backend tab must be closed; refs invalidated.
	chromiumCDP.mu.Lock()
	closedCDP := append([]string(nil), chromiumCDP.closedTabs...)
	inv := append([]uint64(nil), chromiumCDP.invalidated[tab.ID]...)
	chromiumCDP.mu.Unlock()
	if len(closedCDP) == 0 || closedCDP[0] != tab.ID || len(inv) == 0 {
		t.Fatalf("expected old CDP closed & refs invalidated: closed=%v inv=%v", closedCDP, inv)
	}

	// Pre-switch epoch MUST be rejected by AgentAct with ErrConflict.
	_, err = mgr.AgentAct(ctx, tab.ID, ActionRequest{
		Action: "click",
		Ref:    "aria-ref=old-1-1",
		Epoch:  before.Epoch,
	})
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale pre-switch epoch, got %v", err)
	}

	// Verify tab_engine_switched event was emitted.
	eventsMu.Lock()
	foundSwitchEv := false
	for _, ev := range events {
		if ev.Operation == "tab_engine_switched" && ev.TabID == tab.ID && ev.Engine == EngineWebKit {
			foundSwitchEv = true
		}
	}
	eventsMu.Unlock()
	if !foundSwitchEv {
		t.Fatalf("expected tab_engine_switched ChangedEvent")
	}
}

func TestSwitchTabEngineRollbackOnInitOrOpenFailure(t *testing.T) {
	mgr, chromiumBE, _, webkitBE := newDualEngineTestManager(t)
	ctx := context.Background()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/keep"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	// Case 1: Target backend Init fails.
	webkitBE.mu.Lock()
	webkitBE.initErr = NewError(ErrEngineUnavailable, "webkit init boom")
	webkitBE.mu.Unlock()

	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{}); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("expected ErrEngineUnavailable on Init failure, got %v", err)
	}
	afterInitFail, err := mgr.GetTab(tab.ID)
	if err != nil || afterInitFail.Engine != EngineChromium || afterInitFail.EngineGeneration != 1 || !afterInitFail.Visible || !afterInitFail.Active {
		t.Fatalf("expected original tab intact after Init failure: %+v err=%v", afterInitFail, err)
	}

	// Case 2: Target backend Init succeeds, OpenTab fails.
	webkitBE.mu.Lock()
	webkitBE.initErr = nil
	webkitBE.openErr = NewError(model.ErrUnavailable, "webkit open boom")
	webkitBE.mu.Unlock()

	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable on OpenTab failure, got %v", err)
	}
	afterOpenFail, err := mgr.GetTab(tab.ID)
	if err != nil || afterOpenFail.Engine != EngineChromium || afterOpenFail.EngineGeneration != 1 || !afterOpenFail.Visible || !afterOpenFail.Active {
		t.Fatalf("expected original tab intact after OpenTab failure: %+v err=%v", afterOpenFail, err)
	}
	chromiumBE.mu.Lock()
	closedCount := len(chromiumBE.closedTabs)
	chromiumBE.mu.Unlock()
	if closedCount != 0 {
		t.Fatalf("expected original Chromium tab NOT closed on rollback, got closed=%d", closedCount)
	}
}

func TestLateEventsFromOutgoingInstanceAreDropped(t *testing.T) {
	var (
		mu       sync.Mutex
		annCount int
		fndCount int
		diaCount int
	)
	mgr, chromiumBE, _, webkitBE := newDualEngineTestManager(t, func(o *ManagerOptions) {
		o.OnAnnotation = func(AnnotationEvent) {
			mu.Lock()
			annCount++
			mu.Unlock()
		}
		o.OnFindResult = func(string, FindResult) {
			mu.Lock()
			fndCount++
			mu.Unlock()
		}
		o.OnDiagnostic = func(string, DiagnosticEvent) {
			mu.Lock()
			diaCount++
			mu.Unlock()
		}
	})
	ctx := context.Background()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/start"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	oldToken := chromiumBE.lastOpenToken()

	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{}); err != nil {
		t.Fatalf("SwitchTabEngine: %v", err)
	}

	// Deliver stale events from old Chromium instance.
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventClosed, TabID: tab.ID, InstanceToken: oldToken})
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventNavigated, TabID: tab.ID, InstanceToken: oldToken, URL: "https://stale.example.com"})
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventTitle, TabID: tab.ID, InstanceToken: oldToken, Title: "Stale Title"})
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventFind, TabID: tab.ID, InstanceToken: oldToken, Find: &FindResult{Count: 99}})
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventError, TabID: tab.ID, InstanceToken: oldToken, Error: "stale error"})
	chromiumBE.mu.Lock()
	annCB := chromiumBE.onOverlayAnn
	diagCB := chromiumBE.onBackendDiag
	chromiumBE.mu.Unlock()
	if annCB != nil {
		annCB(tab.ID, oldToken, annotations.OverlayEvent{Type: "created"})
	}
	if diagCB != nil {
		diagCB(tab.ID, oldToken, DiagnosticEvent{Kind: DiagMediaUnsupportedCodec, Summary: "stale"})
	}

	got, err := mgr.GetTab(tab.ID)
	if err != nil {
		t.Fatalf("tab should survive stale TabEventClosed: %v", err)
	}
	if got.Engine != EngineWebKit || got.URL != "https://example.com/start" || got.Title == "Stale Title" || got.LastError != "" {
		t.Fatalf("stale events mutated active tab: %+v", got)
	}
	mu.Lock()
	if annCount != 0 || fndCount != 0 || diaCount != 0 {
		t.Fatalf("stale callbacks were not dropped: ann=%d find=%d diag=%d", annCount, fndCount, diaCount)
	}
	mu.Unlock()

	// Switch back to Chromium (WebKit -> Chromium): oldToken from generation 1
	// MUST STILL be dropped even though engine is Chromium again!
	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineChromium, SwitchOptions{}); err != nil {
		t.Fatalf("SwitchTabEngine back to Chromium: %v", err)
	}
	newChromiumToken := chromiumBE.lastOpenToken()
	if newChromiumToken == oldToken {
		t.Fatalf("expected distinct token on re-switch to Chromium")
	}
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventClosed, TabID: tab.ID, InstanceToken: oldToken})
	chromiumBE.emitTabEvent(TabEvent{Kind: TabEventTitle, TabID: tab.ID, InstanceToken: oldToken, Title: "Gen1 Ghost"})
	if got2, err := mgr.GetTab(tab.ID); err != nil || got2.Title == "Gen1 Ghost" {
		t.Fatalf("same-engine stale token was not dropped: tab=%+v err=%v", got2, err)
	}

	// Active WebKit token from gen 2 must also be dropped now that tab is on Chromium gen 3.
	wkToken := webkitBE.lastOpenToken()
	webkitBE.emitTabEvent(TabEvent{Kind: TabEventClosed, TabID: tab.ID, InstanceToken: wkToken})
	if _, err := mgr.GetTab(tab.ID); err != nil {
		t.Fatalf("tab deleted by stale WebKit close event: %v", err)
	}
}

func TestDirtyFormProtectionAndNoPostReplay(t *testing.T) {
	mgr, chromiumBE, _, webkitBE := newDualEngineTestManager(t)
	ctx := context.Background()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://forms.example.com/checkout"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	chromiumBE.mu.Lock()
	chromiumBE.dirtyState = DirtyFormState{Dirty: true, FieldCount: 2, HasBeforeUnload: true}
	chromiumBE.mu.Unlock()

	// Non-forced user switch blocked with ErrDirtyForm & NeedsConfirmation.
	res, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{Force: false})
	if !errors.Is(err, ErrDirtyForm) || !res.NeedsConfirmation || res.Switched || res.DirtyForm == nil || res.DirtyForm.FieldCount != 2 {
		t.Fatalf("expected ErrDirtyForm + NeedsConfirmation, got res=%+v err=%v", res, err)
	}

	// Agent switch MUST be refused even if Force is passed.
	_, err = mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{FromAgent: true, Force: true, RunID: "run-1"})
	if !errors.Is(err, ErrDirtyForm) {
		t.Fatalf("expected ErrDirtyForm for agent on dirty page, got %v", err)
	}

	// Forced user switch succeeds and opens target with GET URL.
	res, err = mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{Force: true})
	if err != nil || !res.Switched || res.Engine != EngineWebKit {
		t.Fatalf("expected forced user switch to succeed, got res=%+v err=%v", res, err)
	}
	webkitBE.mu.Lock()
	lastReq := webkitBE.openReqs[len(webkitBE.openReqs)-1]
	webkitBE.mu.Unlock()
	if lastReq.URL != "https://forms.example.com/checkout" {
		t.Fatalf("expected fresh GET URL on target, got %q", lastReq.URL)
	}
}

func TestCompatibilityDiagnosticsSanitizationBannerAndDismissal(t *testing.T) {
	mgr, chromiumBE, _, _ := newDualEngineTestManager(t)
	ctx := context.Background()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://media.example.com/video/123?token=supersecret"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	tok := chromiumBE.lastOpenToken()

	// Raw probe payload MUST be rejected and never trigger a suggestion.
	if _, ok := ParseDiagnosticPayload(`{"kind":"can_play_type_probe","summary":"probed avc1"}`); ok {
		t.Fatalf("expected unknown/probe diagnostic kind to be rejected")
	}

	// Sanitization strips credentials, query tokens, bearer headers, and caps length.
	noisy := DiagnosticEvent{
		Kind:        DiagMediaUnsupportedCodec,
		Summary:     "Failed https://user:pass@cdn.example.com/seg.mp4?token=abc123&sig=xyz Authorization: Bearer secret-jwt-token Cookie: sid=secret-cookie " + strings.Repeat("x", 300),
		MediaOrigin: "https://user:pass@cdn.example.com/path/video.mp4?token=leaked",
		Codec:       "avc1.64001f",
	}
	chromiumBE.mu.Lock()
	diagCB := chromiumBE.onBackendDiag
	chromiumBE.mu.Unlock()
	diagCB(tab.ID, tok, noisy)

	got, err := mgr.GetTab(tab.ID)
	if err != nil {
		t.Fatalf("GetTab: %v", err)
	}
	if got.CompatibilitySuggestion == nil || got.CompatibilitySuggestion.SuggestedEngine != EngineWebKit || got.CompatibilitySuggestion.Host != "media.example.com" {
		t.Fatalf("expected CompatibilitySuggestion for WebKit, got %+v", got.CompatibilitySuggestion)
	}

	diagSnap, err := mgr.GetTabDiagnostics(ctx, tab.ID)
	if err != nil {
		t.Fatalf("GetTabDiagnostics: %v", err)
	}
	if len(diagSnap.Issues) != 1 {
		t.Fatalf("expected 1 diagnostic issue, got %d", len(diagSnap.Issues))
	}
	issue := diagSnap.Issues[0]
	if issue.MediaOrigin != "https://cdn.example.com" {
		t.Fatalf("MediaOrigin leaked path/query/userinfo: %q", issue.MediaOrigin)
	}
	if strings.Contains(issue.Summary, "pass") || strings.Contains(issue.Summary, "abc123") || strings.Contains(issue.Summary, "secret-jwt") || strings.Contains(issue.Summary, "secret-cookie") {
		t.Fatalf("Summary leaked secrets: %q", issue.Summary)
	}
	if len(issue.Summary) > maxDiagnosticSummaryLen+len("…") {
		t.Fatalf("Summary exceeded 240-byte cap: len=%d", len(issue.Summary))
	}
	if strings.Contains(diagSnap.URL, "supersecret") {
		t.Fatalf("TabDiagnostics URL leaked secret query param: %q", diagSnap.URL)
	}

	// Dismissing without remember suppresses repeats in the same session.
	if err := mgr.DismissCompatibilitySuggestion(ctx, tab.ID, false); err != nil {
		t.Fatalf("DismissCompatibilitySuggestion: %v", err)
	}
	got, _ = mgr.GetTab(tab.ID)
	if got.CompatibilitySuggestion != nil {
		t.Fatalf("expected suggestion cleared after dismiss")
	}
	diagCB(tab.ID, tok, DiagnosticEvent{Kind: DiagMediaUnsupportedCodec, Summary: "second failure"})
	got, _ = mgr.GetTab(tab.ID)
	if got.CompatibilitySuggestion != nil {
		t.Fatalf("expected dismissed suggestion NOT to reappear in session: %+v", got.CompatibilitySuggestion)
	}

	// Dismissing with remember persists Keep Chromium and overrides agent switch.
	if err := mgr.DismissCompatibilitySuggestion(ctx, tab.ID, true); err != nil {
		t.Fatalf("DismissCompatibilitySuggestion(remember=true): %v", err)
	}
	if pref := mgr.GetSettings().SiteEnginePreferences["media.example.com"]; pref != EngineChromium {
		t.Fatalf("expected remembered preference chromium, got %q", pref)
	}
	_, err = mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{FromAgent: true, RunID: "run-keep"})
	if !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("expected ErrPolicyDenied when site preference locks engine, got %v", err)
	}
}

func TestAskFirstManualPolicyOpenTabParityAndAntiLoop(t *testing.T) {
	reqCh := make(chan EngineSwitchApprovalRequest, 4)
	mgr, _, _, _ := newDualEngineTestManager(t, func(o *ManagerOptions) {
		o.OnSwitchRequest = func(req EngineSwitchApprovalRequest) {
			reqCh <- req
		}
	})
	mgr.approvalTimeout = 200 * time.Millisecond
	ctx := context.Background()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://stream.example.com/live"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	// 1. Manual policy blocks both SwitchTabEngine and non-default OpenTab from agent.
	s := mgr.GetSettings()
	s.AgentEngineSwitchPolicy = AgentSwitchManual
	if _, err := mgr.UpdateSettings(s); err != nil {
		t.Fatalf("UpdateSettings manual: %v", err)
	}
	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{FromAgent: true, RunID: "r1"}); !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("expected ErrPolicyDenied under manual policy, got %v", err)
	}
	if _, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://stream.example.com/new", Engine: EngineWebKit, FromAgent: true, RunID: "r1"}); !errors.Is(err, ErrPolicyDenied) {
		t.Fatalf("expected ErrPolicyDenied for OpenTab non-default engine under manual policy, got %v", err)
	}

	// 2. Ask-first policy: deny -> ErrApprovalDenied.
	s.AgentEngineSwitchPolicy = AgentSwitchAsk
	if _, err := mgr.UpdateSettings(s); err != nil {
		t.Fatalf("UpdateSettings ask: %v", err)
	}
	go func() {
		req := <-reqCh
		_ = mgr.RespondEngineSwitchRequest(req.RequestID, EngineSwitchApprovalDecision{Approved: false})
	}()
	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{FromAgent: true, RunID: "r2", Reason: "H.264 unsupported"}); !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("expected ErrApprovalDenied when user denies, got %v", err)
	}

	// 3. Ask-first policy: approve once -> switches without remembering.
	go func() {
		req := <-reqCh
		_ = mgr.RespondEngineSwitchRequest(req.RequestID, EngineSwitchApprovalDecision{Approved: true, Remember: false})
	}()
	res, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineWebKit, SwitchOptions{FromAgent: true, RunID: "r3", Reason: "H.264 unsupported"})
	if err != nil || !res.Switched || res.Engine != EngineWebKit {
		t.Fatalf("expected Ask-first approve once to switch, got res=%+v err=%v", res, err)
	}
	if _, exists := mgr.GetSettings().SiteEnginePreferences["stream.example.com"]; exists {
		t.Fatalf("approve once must not persist site preference")
	}

	// 4. Ask-first policy: approve with Remember on OpenTab -> opens & remembers.
	go func() {
		req := <-reqCh
		_ = mgr.RespondEngineSwitchRequest(req.RequestID, EngineSwitchApprovalDecision{Approved: true, Remember: true})
	}()
	tab2, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://remember.example.com/watch", Engine: EngineWebKit, FromAgent: true, RunID: "r4"})
	if err != nil || tab2.Engine != EngineWebKit {
		t.Fatalf("expected Ask-first OpenTab approve+remember to succeed, got tab=%+v err=%v", tab2, err)
	}
	if got := mgr.GetSettings().SiteEnginePreferences["remember.example.com"]; got != EngineWebKit {
		t.Fatalf("expected remembered preference webkit, got %q", got)
	}

	// 5. Ask-first policy: timeout -> ErrApprovalDenied; nil listener -> ErrApprovalRequired.
	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineChromium, SwitchOptions{FromAgent: true, RunID: "r5"}); !errors.Is(err, ErrApprovalDenied) {
		t.Fatalf("expected ErrApprovalDenied on timeout, got %v", err)
	}
	select {
	case <-reqCh:
	default:
	}
	mgr.SetOnSwitchRequest(nil)
	if _, err := mgr.SwitchTabEngine(ctx, tab.ID, EngineChromium, SwitchOptions{FromAgent: true, RunID: "r6"}); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("expected ErrApprovalRequired with no listener, got %v", err)
	}

	// 6. Anti-loop guard in Automatic mode: max 1 agent switch per (runID, tabID, host) & no ping-pong.
	s = mgr.GetSettings()
	s.AgentEngineSwitchPolicy = AgentSwitchAutomatic
	if _, err := mgr.UpdateSettings(s); err != nil {
		t.Fatalf("UpdateSettings auto: %v", err)
	}
	loopTab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://loop.example.com/clip"})
	if err != nil {
		t.Fatalf("OpenTab loopTab: %v", err)
	}
	if res, err := mgr.SwitchTabEngine(ctx, loopTab.ID, EngineWebKit, SwitchOptions{FromAgent: true, RunID: "run-loop"}); err != nil || !res.Switched {
		t.Fatalf("first automatic switch should succeed: res=%+v err=%v", res, err)
	}
	if _, err := mgr.SwitchTabEngine(ctx, loopTab.ID, EngineChromium, SwitchOptions{FromAgent: true, RunID: "run-loop"}); !errors.Is(err, ErrSwitchLoop) {
		t.Fatalf("second agent switch on same (run, tab, host) must fail with ErrSwitchLoop, got %v", err)
	}
}

func TestRememberedSitePreferenceOnOpenAndNavigate(t *testing.T) {
	mgr, _, _, _ := newDualEngineTestManager(t)
	ctx := context.Background()

	if err := mgr.SetSiteEnginePreference(ctx, "https://vimeo.com/123", EngineWebKit); err != nil {
		t.Fatalf("SetSiteEnginePreference: %v", err)
	}

	// Opening vimeo.com without explicit engine launches directly on WebKit.
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://vimeo.com/999"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	if tab.Engine != EngineWebKit {
		t.Fatalf("expected vimeo.com to open on WebKit, got %s", tab.Engine)
	}

	// Navigating a clean Chromium tab to vimeo.com switches cleanly to WebKit once.
	chrTab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://docs.example.com"})
	if err != nil {
		t.Fatalf("OpenTab chrTab: %v", err)
	}
	if chrTab.Engine != EngineChromium {
		t.Fatalf("expected docs.example.com on Chromium, got %s", chrTab.Engine)
	}
	navTab, err := mgr.Navigate(ctx, chrTab.ID, "https://vimeo.com/watch/456")
	if err != nil {
		t.Fatalf("Navigate to remembered host: %v", err)
	}
	if navTab.Engine != EngineWebKit || navTab.URL != "https://vimeo.com/watch/456" {
		t.Fatalf("expected Navigate to remembered host to switch to WebKit: %+v", navTab)
	}

	// ClearSiteEnginePreferences removes all remembered choices.
	if err := mgr.ClearSiteEnginePreferences(ctx); err != nil {
		t.Fatalf("ClearSiteEnginePreferences: %v", err)
	}
	if len(mgr.GetSettings().SiteEnginePreferences) != 0 {
		t.Fatalf("expected empty site preferences after clear")
	}
}

func TestCDPMediaErrorDiagnosticWithHealthDebounceGuard(t *testing.T) {
	peer := newFakeCDPPeer()
	var healthPlaying bool
	peer.handle("Runtime.evaluate", func(params json.RawMessage) (any, *cdp.ProtocolError) {
		var p struct {
			Expression string `json:"expression"`
		}
		_ = json.Unmarshal(params, &p)
		if strings.Contains(p.Expression, "__edzetDiagnosticsCheckMediaHealth") {
			cnt := 0
			if healthPlaying {
				cnt = 1
			}
			return map[string]any{
				"result": map[string]any{
					"type":  "object",
					"value": map[string]any{"playingCount": cnt, "readyCount": cnt},
				},
			}, nil
		}
		if strings.Contains(p.Expression, "__edzetHasBeforeUnload") {
			return map[string]any{
				"result": map[string]any{
					"type":  "object",
					"value": map[string]any{"dirty": true, "fieldCount": 1, "hasBeforeUnload": true},
				},
			}, nil
		}
		return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
	})

	tr := peer.serve(t)
	bridge := NewCDPBridgeWithTransport(nil, func(context.Context, string) (cdp.Transport, error) {
		return tr, nil
	})
	bridge.mediaErrorDebounce = 25 * time.Millisecond
	defer bridge.Close()

	diagCh := make(chan DiagnosticEvent, 4)
	bridge.SetDiagnosticHandler(func(_ string, ev DiagnosticEvent) {
		diagCh <- ev
	})

	ctx := context.Background()
	if err := bridge.EnsureDiagnostics(ctx, "ws://127.0.0.1:9222/page/1", "tab-cdp"); err != nil {
		t.Fatalf("EnsureDiagnostics: %v", err)
	}
	if peer.callCount("Media.enable") == 0 {
		t.Fatalf("expected Media.enable to be called")
	}

	// CheckDirtyForm parses the CDP evaluation response.
	dirty, err := bridge.CheckDirtyForm(ctx, "ws://127.0.0.1:9222/page/1", "tab-cdp")
	if err != nil || !dirty.Dirty || dirty.FieldCount != 1 || !dirty.HasBeforeUnload {
		t.Fatalf("CheckDirtyForm = (%+v, %v)", dirty, err)
	}

	// Case 1: Media.playerErrorsRaised code 14 with NO playing video -> emits DiagMediaUnsupportedCodec.
	healthPlaying = false
	cdpErrEvent, _ := json.Marshal(map[string]any{
		"method": "Media.playerErrorsRaised",
		"params": map[string]any{
			"playerId": "p-1",
			"errors": []map[string]any{
				{
					"errorType": "PipelineStatus::DEMUXER_ERROR_NO_SUPPORTED_STREAMS",
					"code":      14,
					"stack":     []map[string]any{{"file": "media/filters/ffmpeg_demuxer.cc", "line": 1582}},
				},
			},
		},
	})
	if err := tr.Peer().Send(ctx, cdpErrEvent); err != nil {
		t.Fatalf("send CDP event: %v", err)
	}
	select {
	case ev := <-diagCh:
		if ev.Kind != DiagMediaUnsupportedCodec || ev.PipelineErrorType != "PipelineStatus::DEMUXER_ERROR_NO_SUPPORTED_STREAMS" {
			t.Fatalf("unexpected CDP diagnostic: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for CDP Media.playerErrorsRaised diagnostic")
	}

	// Case 2: Media.playerErrorsRaised while a visible fallback video IS playing -> suppressed!
	healthPlaying = true
	if err := tr.Peer().Send(ctx, cdpErrEvent); err != nil {
		t.Fatalf("send CDP event 2: %v", err)
	}
	select {
	case ev := <-diagCh:
		t.Fatalf("expected false-positive guard to suppress diagnostic when video is playing, got %+v", ev)
	case <-time.After(120 * time.Millisecond):
	}
}

func TestAdBlockSnapshotForContentBlockerAndContentRulesSync(t *testing.T) {
	eng := adblock.NewEngine(adblock.Options{
		Enabled:   adblock.Bool(true),
		Allowlist: []string{"news.example.com"},
	})
	snap1 := eng.SnapshotForContentBlocker()
	snap2 := eng.SnapshotForContentBlocker()
	if !snap1.Enabled || len(snap1.PlainBlockDomains) == 0 || len(snap1.Allowlist) != 1 || snap1.Allowlist[0] != "news.example.com" {
		t.Fatalf("unexpected ContentBlockerSnapshot: enabled=%v domains=%d allowlist=%v", snap1.Enabled, len(snap1.PlainBlockDomains), snap1.Allowlist)
	}
	b1, _ := json.Marshal(snap1)
	b2, _ := json.Marshal(snap2)
	if string(b1) != string(b2) {
		t.Fatalf("expected deterministic SnapshotForContentBlocker output")
	}

	// Verify Manager syncs content rules to ContentRulesBackend on init and toggle.
	mgr, _, _, webkitBE := newDualEngineTestManager(t, func(o *ManagerOptions) {
		o.ContentRulesCompiler = func(s adblock.ContentBlockerSnapshot) (string, error) {
			if !s.Enabled {
				return "[]", nil
			}
			return `[{"trigger":{"url-filter":"doubleclick"},"action":{"type":"block"}}]`, nil
		}
	})
	ctx := context.Background()
	if err := mgr.EnsureEngineReady(ctx, EngineWebKit); err != nil {
		t.Fatalf("EnsureEngineReady webkit: %v", err)
	}
	if _, err := mgr.SetAdBlockEnabled(ctx, false); err != nil {
		t.Fatalf("SetAdBlockEnabled(false): %v", err)
	}
	webkitBE.mu.Lock()
	syncs := append([]struct {
		enabled bool
		json    string
	}(nil), webkitBE.syncedRules...)
	webkitBE.mu.Unlock()
	if len(syncs) < 2 || !syncs[0].enabled || syncs[len(syncs)-1].enabled {
		t.Fatalf("expected initial enabled + updated disabled SyncAdBlockRules calls, got %+v", syncs)
	}
}
