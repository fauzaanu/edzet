package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"edzet/internal/model"
)

type mockBackend struct {
	mu           sync.Mutex
	inited       bool
	shutdownCnt  int
	closedTabs   []string
	visibleCalls map[string]bool
	endpoints    map[string]string
	tabs         map[string]TabState
	lastEval     string
	clearedProfs []string
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		visibleCalls: make(map[string]bool),
		endpoints:    make(map[string]string),
		tabs:         make(map[string]TabState),
	}
}

func (b *mockBackend) Init(_ context.Context, _ BackendConfig) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inited = true
	return nil
}

func (b *mockBackend) Shutdown(_ context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inited = false
	b.shutdownCnt++
	return nil
}

func (b *mockBackend) OpenTab(_ context.Context, req OpenTabRequest) (TabState, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := TabState{
		ID:        req.TabID,
		ProfileID: req.ProfileID,
		URL:       req.URL,
		Status:    NavStatusLoaded,
		Visible:   req.Visible,
	}
	b.tabs[req.TabID] = st
	b.visibleCalls[req.TabID] = req.Visible
	return st, nil
}

func (b *mockBackend) CloseTab(_ context.Context, tabID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.tabs, tabID)
	b.closedTabs = append(b.closedTabs, tabID)
	return nil
}

func (b *mockBackend) Navigate(_ context.Context, tabID, rawURL string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.tabs[tabID]
	st.URL = rawURL
	b.tabs[tabID] = st
	return nil
}

func (b *mockBackend) Reload(_ context.Context, _ string, _ bool) error                { return nil }
func (b *mockBackend) Stop(_ context.Context, _ string) error                          { return nil }
func (b *mockBackend) GoBack(_ context.Context, _ string) error                        { return nil }
func (b *mockBackend) GoForward(_ context.Context, _ string) error                     { return nil }
func (b *mockBackend) SetZoom(_ context.Context, _ string, _ float64) error            { return nil }
func (b *mockBackend) SetMuted(_ context.Context, _ string, _ bool) error              { return nil }
func (b *mockBackend) SetAppearance(_ context.Context, _ string, _ Appearance) error   { return nil }
func (b *mockBackend) SetViewport(_ context.Context, _ string, _ ViewportSetting) error { return nil }
func (b *mockBackend) SetBounds(_ context.Context, _ string, _ ViewportRect) error     { return nil }

func (b *mockBackend) SetVisible(_ context.Context, tabID string, visible bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.visibleCalls[tabID] = visible
	return nil
}

func (b *mockBackend) FindInPage(_ context.Context, _, _ string, _, _ bool) (FindResult, error) {
	return FindResult{Count: 2, ActiveMatch: 1, Final: true}, nil
}

func (b *mockBackend) DevToolsEndpoint(_ context.Context, tabID string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.endpoints[tabID], nil
}

func (b *mockBackend) Snapshot(_ context.Context, tabID string, _ SnapshotOptions) (SnapshotResult, error) {
	return SnapshotResult{TabID: tabID, URL: "https://backend.local", Title: "Backend"}, nil
}

func (b *mockBackend) Act(_ context.Context, _ string, _ ActionRequest) (ActionResult, error) {
	return ActionResult{OK: true, Message: "backend-act"}, nil
}

func (b *mockBackend) WaitFor(_ context.Context, _ string, _ WaitRequest) error { return nil }

func (b *mockBackend) Evaluate(_ context.Context, _ string, req EvalRequest) (EvalResult, error) {
	b.mu.Lock()
	b.lastEval = req.Expression
	b.mu.Unlock()
	return EvalResult{Value: "backend-eval", Type: "string"}, nil
}

func (b *mockBackend) HandleDialog(_ context.Context, _ string, _ bool, _ string) error { return nil }

func (b *mockBackend) ClearProfileData(_ context.Context, profileID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.clearedProfs = append(b.clearedProfs, profileID)
	return nil
}

type mockCDP struct {
	mu           sync.Mutex
	invalidated  map[string][]uint64
	closedTabs   []string
	closed       bool
	snapshotHits int
	actHits      int
}

func newMockCDP() *mockCDP {
	return &mockCDP{invalidated: make(map[string][]uint64)}
}

func (c *mockCDP) Snapshot(_ context.Context, endpoint, tabID string, _ SnapshotOptions) (SnapshotResult, error) {
	c.mu.Lock()
	c.snapshotHits++
	c.mu.Unlock()
	return SnapshotResult{TabID: tabID, URL: endpoint, Title: "CDP Snapshot"}, nil
}

func (c *mockCDP) Act(_ context.Context, _, _ string, _ ActionRequest) (ActionResult, error) {
	c.mu.Lock()
	c.actHits++
	c.mu.Unlock()
	return ActionResult{OK: true, Message: "cdp-act"}, nil
}

func (c *mockCDP) WaitFor(_ context.Context, _, _ string, _ WaitRequest) error { return nil }
func (c *mockCDP) Evaluate(_ context.Context, _, _ string, _ EvalRequest) (EvalResult, error) {
	return EvalResult{Value: 42, Type: "number"}, nil
}
func (c *mockCDP) HandleDialog(_ context.Context, _, _ string, _ bool, _ string) error { return nil }
func (c *mockCDP) InvalidateRefs(tabID string, epoch uint64) {
	c.mu.Lock()
	c.invalidated[tabID] = append(c.invalidated[tabID], epoch)
	c.mu.Unlock()
}
func (c *mockCDP) CloseTab(tabID string) error {
	c.mu.Lock()
	c.closedTabs = append(c.closedTabs, tabID)
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func TestSessionControlTurnTakingAndEpochs(t *testing.T) {
	aiEnabled := true
	var invalidations []uint64
	ctrl := NewSessionControl(
		func() bool { return aiEnabled },
		func(_ string, epoch uint64, _ string) {
			invalidations = append(invalidations, epoch)
		},
	)

	st := ctrl.RegisterTab("t1")
	if st.Controller != ControllerNone || st.Epoch != 1 {
		t.Fatalf("unexpected initial state: %+v", st)
	}

	// Agent can claim an unclaimed tab.
	st, err := ctrl.ClaimAgent("t1", "agent-a")
	if err != nil || st.Controller != ControllerAgent || st.AgentID != "agent-a" || st.Epoch != 2 {
		t.Fatalf("ClaimAgent failed: st=%+v err=%v", st, err)
	}

	// Another agent cannot steal an active agent's tab.
	if err := ctrl.EnsureAgentWrite("t1", "agent-b"); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("expected ErrBusy for competing agent, got %v", err)
	}

	// Human takes control -> bumps epoch and blocks agent writes with ErrHumanControl.
	st, err = ctrl.TakeControl("t1")
	if err != nil || st.Controller != ControllerHuman || st.Epoch != 3 {
		t.Fatalf("TakeControl failed: st=%+v err=%v", st, err)
	}
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); !errors.Is(err, ErrHumanControl) {
		t.Fatalf("expected ErrHumanControl, got %v", err)
	}

	// HandBack releases control and bumps epoch again.
	st, err = ctrl.HandBack("t1")
	if err != nil || st.Controller != ControllerNone || st.Epoch != 4 {
		t.Fatalf("HandBack failed: st=%+v err=%v", st, err)
	}
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); err != nil {
		t.Fatalf("expected EnsureAgentWrite to succeed after HandBack, got %v", err)
	}

	// Global AI access disabled blocks writes & reads with ErrAIDisabled.
	aiEnabled = false
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled on write, got %v", err)
	}
	if err := ctrl.EnsureAgentRead(); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled on read, got %v", err)
	}
	if len(invalidations) < 3 {
		t.Fatalf("expected ref invalidations on transitions, got %v", invalidations)
	}
}

func TestManagerTabsControlCDPAndPluginDisable(t *testing.T) {
	appData := t.TempDir()
	// Create a fake installed runtime file & profile file to verify SetPluginEnabled(false)
	// never deletes engine binaries or profiles.
	runtimeFile := filepath.Join(appData, "browser-runtime", "marker.bin")
	if err := os.MkdirAll(filepath.Dir(runtimeFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(runtimeFile, []byte("engine-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	be := newMockBackend()
	cdp := newMockCDP()

	var events []ChangedEvent
	var evMu sync.Mutex
	mgr, err := NewManager(ManagerOptions{
		AppDataDir: appData,
		Backend:    be,
		CDP:        cdp,
		OnChanged: func(ev ChangedEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	if err := mgr.BlockLoopbackURL("http://127.0.0.1:50123/mcp"); err != nil {
		t.Fatalf("BlockLoopbackURL: %v", err)
	}

	ctx := context.Background()
	tab1, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("OpenTab 1: %v", err)
	}
	if !tab1.Active || !tab1.Visible {
		t.Fatalf("expected tab1 active and visible, got %+v", tab1)
	}

	// Opening a second foreground tab hides tab1 and activates tab2.
	tab2, err := mgr.OpenTab(ctx, OpenTabOptions{ProfileID: IncognitoProfileID, URL: "https://edzet.com"})
	if err != nil {
		t.Fatalf("OpenTab 2: %v", err)
	}
	if mgr.ActiveTabID() != tab2.ID {
		t.Fatalf("expected tab2 active, got %q", mgr.ActiveTabID())
	}
	be.mu.Lock()
	if be.visibleCalls[tab1.ID] {
		t.Fatalf("expected tab1 to be hidden when tab2 became active")
	}
	be.mu.Unlock()

	// Blocked MCP loopback navigation must fail.
	if _, err := mgr.Navigate(ctx, tab1.ID, "http://localhost:50123/mcp"); !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked on MCP loopback, got %v", err)
	}

	// CDP delegation works when endpoint is present.
	be.mu.Lock()
	be.endpoints[tab1.ID] = "ws://127.0.0.1:9222/devtools/page/1"
	be.mu.Unlock()

	snap, err := mgr.AgentSnapshot(ctx, tab1.ID, SnapshotOptions{InteractiveOnly: true})
	if err != nil || snap.Title != "CDP Snapshot" {
		t.Fatalf("expected CDP Snapshot delegation, got snap=%+v err=%v", snap, err)
	}

	// Human takes control -> blocks agent act; HandBack restores + invalidates refs.
	if _, err := mgr.TakeControl(tab1.ID); err != nil {
		t.Fatalf("TakeControl: %v", err)
	}
	if _, err := mgr.AgentAct(ctx, tab1.ID, "agent-1", ActionRequest{Action: "click", Ref: "e1"}); !errors.Is(err, ErrHumanControl) {
		t.Fatalf("expected ErrHumanControl on AgentAct, got %v", err)
	}
	handed, err := mgr.HandBack(tab1.ID)
	if err != nil {
		t.Fatalf("HandBack: %v", err)
	}

	// Stale epoch is rejected with ErrConflict.
	if _, err := mgr.AgentAct(ctx, tab1.ID, "agent-1", ActionRequest{Action: "click", Ref: "e1", Epoch: 1}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale epoch, got %v", err)
	}

	// Fresh action succeeds via CDP.
	actRes, err := mgr.AgentAct(ctx, tab1.ID, "agent-1", ActionRequest{Action: "click", Ref: "e1"})
	if err != nil || !actRes.OK || actRes.Message != "cdp-act" {
		t.Fatalf("expected cdp-act success, got res=%+v err=%v", actRes, err)
	}
	_ = handed

	// Disable AI access in settings -> agent reads & writes return ErrAIDisabled.
	settings := mgr.GetSettings()
	settings.AllowAIAccess = false
	if _, err := mgr.UpdateSettings(settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if _, err := mgr.AgentSnapshot(ctx, tab1.ID, SnapshotOptions{}); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled after disabling allowAIAccess, got %v", err)
	}

	// Disabling the Browser plugin tears down all tabs and shuts down backend,
	// without deleting engine files or profiles!
	if err := mgr.SetPluginEnabled(ctx, false); err != nil {
		t.Fatalf("SetPluginEnabled(false): %v", err)
	}
	if len(mgr.ListTabs()) != 0 {
		t.Fatalf("expected all tabs closed on plugin disable, got %d", len(mgr.ListTabs()))
	}
	be.mu.Lock()
	shutdowns := be.shutdownCnt
	be.mu.Unlock()
	if shutdowns == 0 {
		t.Fatalf("expected backend Shutdown to be called on plugin disable")
	}
	if _, err := os.Stat(runtimeFile); err != nil {
		t.Fatalf("SetPluginEnabled(false) must NOT delete runtime files: %v", err)
	}
	if _, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"}); !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled while plugin is off, got %v", err)
	}

	// Re-enabling plugin restores tab opening.
	if err := mgr.SetPluginEnabled(ctx, true); err != nil {
		t.Fatalf("SetPluginEnabled(true): %v", err)
	}
	if _, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"}); err != nil {
		t.Fatalf("OpenTab after re-enable: %v", err)
	}

	cdp.mu.Lock()
	invCount := len(cdp.invalidated[tab1.ID])
	cdp.mu.Unlock()
	if invCount == 0 {
		t.Fatalf("expected CDPProvider.InvalidateRefs to be called")
	}
}
