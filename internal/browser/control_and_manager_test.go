package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

type mockBackend struct {
	mu           sync.Mutex
	inited       bool
	shutdownCnt  int
	closedTabs   []string
	visibleCalls map[string]bool
	boundsCalls  map[string]ViewportRect
	endpoints    map[string]string
	tabs         map[string]TabState
	lastEval     string
	clearedProfs []string
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		visibleCalls: make(map[string]bool),
		boundsCalls:  make(map[string]ViewportRect),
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
		Bounds:    req.Bounds,
		Visible:   req.Visible,
	}
	b.tabs[req.TabID] = st
	b.visibleCalls[req.TabID] = req.Visible
	if req.Bounds != nil {
		b.boundsCalls[req.TabID] = *req.Bounds
	}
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
func (b *mockBackend) SetBounds(_ context.Context, tabID string, rect ViewportRect) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.boundsCalls[tabID] = rect
	return nil
}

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
	mu              sync.Mutex
	invalidated     map[string][]uint64
	closedTabs      []string
	closed          bool
	snapshotHits    int
	actHits         int
	lastResize      ViewportSetting
	resizeHits      int
	lastAppearance  Appearance
	appearanceHits  int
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
func (c *mockCDP) Resize(_ context.Context, _, _ string, viewport ViewportSetting) error {
	c.mu.Lock()
	c.resizeHits++
	c.lastResize = viewport
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) SetAppearance(_ context.Context, _, _ string, appearance Appearance) error {
	c.mu.Lock()
	c.appearanceHits++
	c.lastAppearance = appearance
	c.mu.Unlock()
	return nil
}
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

	// Agent can claim an unclaimed tab WITHOUT bumping epoch or invalidating refs.
	st, err := ctrl.ClaimAgent("t1", "agent-a")
	if err != nil || st.Controller != ControllerAgent || st.AgentID != "agent-a" || st.Epoch != 1 {
		t.Fatalf("ClaimAgent failed: st=%+v err=%v", st, err)
	}
	if len(invalidations) != 0 {
		t.Fatalf("ClaimAgent from ControllerNone must not invalidate refs, got %v", invalidations)
	}

	// Another agent cannot steal an active agent's tab.
	if err := ctrl.EnsureAgentWrite("t1", "agent-b"); !errors.Is(err, model.ErrBusy) {
		t.Fatalf("expected ErrBusy for competing agent, got %v", err)
	}

	// Human takes control -> bumps epoch and blocks agent writes with ErrHumanControl.
	st, err = ctrl.TakeControl("t1")
	if err != nil || st.Controller != ControllerHuman || st.Epoch != 2 {
		t.Fatalf("TakeControl failed: st=%+v err=%v", st, err)
	}
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); !errors.Is(err, ErrHumanControl) {
		t.Fatalf("expected ErrHumanControl, got %v", err)
	}

	// HandBack releases control and bumps epoch again.
	st, err = ctrl.HandBack("t1")
	if err != nil || st.Controller != ControllerNone || st.Epoch != 3 {
		t.Fatalf("HandBack failed: st=%+v err=%v", st, err)
	}
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); err != nil {
		t.Fatalf("expected EnsureAgentWrite to succeed after HandBack, got %v", err)
	}
	if ctrl.Epoch("t1") != 3 {
		t.Fatalf("EnsureAgentWrite from ControllerNone must not bump epoch, got %d", ctrl.Epoch("t1"))
	}

	// Global AI access disabled blocks writes & reads with ErrAIDisabled.
	aiEnabled = false
	if err := ctrl.EnsureAgentWrite("t1", "agent-a"); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled on write, got %v", err)
	}
	if err := ctrl.EnsureAgentRead(); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled on read, got %v", err)
	}
	if len(invalidations) != 2 {
		t.Fatalf("expected ref invalidations only on TakeControl and HandBack (2), got %v", invalidations)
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

	// SetViewport and SetAppearance forward through CDPProvider when attached.
	if err := mgr.SetViewport(ctx, tab1.ID, ViewportSetting{Preset: "mobile", Width: 390, Height: 844, Mobile: true}); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	if err := mgr.SetAppearance(ctx, tab1.ID, AppearanceDark); err != nil {
		t.Fatalf("SetAppearance: %v", err)
	}
	cdp.mu.Lock()
	resizeHits := cdp.resizeHits
	appearanceHits := cdp.appearanceHits
	lastAppearance := cdp.lastAppearance
	cdp.mu.Unlock()
	if resizeHits != 1 || appearanceHits != 1 || lastAppearance != AppearanceDark {
		t.Fatalf("expected SetViewport/SetAppearance forwarded to CDP, resize=%d appearance=%d (%q)", resizeHits, appearanceHits, lastAppearance)
	}

	// Upload action is unconditionally rejected for agents.
	if _, err := mgr.AgentAct(ctx, tab1.ID, "agent-1", ActionRequest{Action: "upload", Values: []string{"/etc/passwd"}}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for upload action, got %v", err)
	}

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

func TestAgentSnapshotFollowedByAgentActPreservesRefsAndEmitsControlChanged(t *testing.T) {
	ctx := context.Background()
	peer := newFakeCDPPeer()
	peer.handle("Accessibility.getFullAXTree", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":   "1",
					"role":     map[string]any{"type": "role", "value": "RootWebArea"},
					"name":     map[string]any{"type": "string", "value": "Page"},
					"childIds": []string{"2"},
				},
				{
					"nodeId":           "2",
					"role":             map[string]any{"type": "role", "value": "button"},
					"name":             map[string]any{"type": "string", "value": "Continue"},
					"backendDOMNodeId": 201,
					"properties": []map[string]any{
						{"name": "focusable", "value": map[string]any{"type": "boolean", "value": true}},
					},
				},
			},
		}, nil
	})
	peer.handle("Runtime.evaluate", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"type": "object",
				"value": map[string]any{
					"url":    "https://example.com",
					"title":  "Page",
					"width":  1280,
					"height": 800,
					"dpr":    1,
					"text":   "Continue",
				},
			},
		}, nil
	})
	peer.handle("DOM.resolveNode", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-201"}}, nil
	})
	peer.handle("DOM.getBoxModel", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"model": map[string]any{
				"content": []float64{10, 10, 110, 10, 110, 50, 10, 50},
			},
		}, nil
	})

	be := newMockBackend()
	bridge := NewCDPBridgeWithTransport(nil, func(_ context.Context, _ string) (cdp.Transport, error) {
		return peer.serve(t), nil
	})
	defer bridge.Close()

	var evMu sync.Mutex
	var events []ChangedEvent
	mgr, err := NewManager(ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
		CDP:        bridge,
		OnChanged: func(ev ChangedEvent) {
			evMu.Lock()
			events = append(events, ev)
			evMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// 1. Human opens tab (ControllerNone), agent snapshots, then immediately acts with the returned aria-ref.
	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/" + tab.ID
	be.mu.Unlock()

	snap, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{InteractiveOnly: true})
	if err != nil || len(snap.Nodes) != 1 || snap.Nodes[0].Ref == "" {
		t.Fatalf("AgentSnapshot failed: snap=%+v err=%v", snap, err)
	}

	evMu.Lock()
	events = nil
	evMu.Unlock()

	res, err := mgr.AgentAct(ctx, tab.ID, "agent-1", ActionRequest{
		Action: "click",
		Ref:    snap.Nodes[0].Ref,
		Epoch:  snap.Epoch,
	})
	if err != nil || !res.OK {
		t.Fatalf("AgentAct right after AgentSnapshot on human tab failed: res=%+v err=%v", res, err)
	}

	// Verify control_changed was emitted when EnsureAgentWrite newly claimed the tab.
	evMu.Lock()
	sawControlChanged := false
	for _, ev := range events {
		if ev.Operation == "control_changed" && ev.TabID == tab.ID && ev.Controller == ControllerAgent {
			sawControlChanged = true
		}
	}
	evMu.Unlock()
	if !sawControlChanged {
		t.Fatalf("expected control_changed event with ControllerAgent after AgentAct claimed tab")
	}

	// 2. Human takes control and hands back -> agent snapshots -> immediately acts with new aria-ref -> succeeds!
	if _, err := mgr.TakeControl(tab.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.HandBack(tab.ID); err != nil {
		t.Fatal(err)
	}
	snap2, err := mgr.AgentSnapshot(ctx, tab.ID, SnapshotOptions{InteractiveOnly: true})
	if err != nil || len(snap2.Nodes) != 1 {
		t.Fatalf("AgentSnapshot after HandBack failed: snap=%+v err=%v", snap2, err)
	}
	res2, err := mgr.AgentAct(ctx, tab.ID, "agent-1", ActionRequest{
		Action: "click",
		Ref:    snap2.Nodes[0].Ref,
		Epoch:  snap2.Epoch,
	})
	if err != nil || !res2.OK {
		t.Fatalf("AgentAct right after HandBack+AgentSnapshot failed: res=%+v err=%v", res2, err)
	}

	// 3. Hand back again and verify AgentEvaluate also emits control_changed when claiming.
	if _, err := mgr.HandBack(tab.ID); err != nil {
		t.Fatal(err)
	}
	evMu.Lock()
	events = nil
	evMu.Unlock()
	if _, err := mgr.AgentEvaluate(ctx, tab.ID, "agent-2", EvalRequest{Expression: "1+1"}); err != nil {
		t.Fatalf("AgentEvaluate after HandBack failed: %v", err)
	}
	evMu.Lock()
	sawEvalClaim := false
	for _, ev := range events {
		if ev.Operation == "control_changed" && ev.TabID == tab.ID && ev.Controller == ControllerAgent {
			sawEvalClaim = true
		}
	}
	evMu.Unlock()
	if !sawEvalClaim {
		t.Fatalf("expected control_changed event when AgentEvaluate newly claimed tab")
	}
}

type blockingOpenBackend struct {
	*mockBackend
	entered chan struct{}
	release chan struct{}
}

func (b *blockingOpenBackend) OpenTab(ctx context.Context, req OpenTabRequest) (TabState, error) {
	close(b.entered)
	<-b.release
	return b.mockBackend.OpenTab(ctx, req)
}

func TestManagerOpenTabConcurrentDisableClosesBackendTab(t *testing.T) {
	ctx := context.Background()
	be := &blockingOpenBackend{
		mockBackend: newMockBackend(),
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	mgr, err := NewManager(ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	errCh := make(chan error, 1)
	go func() {
		_, openErr := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
		errCh <- openErr
	}()

	<-be.entered
	if err := mgr.SetPluginEnabled(ctx, false); err != nil {
		t.Fatalf("SetPluginEnabled(false): %v", err)
	}
	close(be.release)

	openErr := <-errCh
	if !errors.Is(openErr, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled when plugin disabled mid-OpenTab, got %v", openErr)
	}
	if len(mgr.ListTabs()) != 0 {
		t.Fatalf("expected 0 tabs in manager after concurrent disable, got %d", len(mgr.ListTabs()))
	}
	be.mu.Lock()
	closedCount := len(be.closedTabs)
	remainingBackendTabs := len(be.tabs)
	be.mu.Unlock()
	if closedCount != 1 || remainingBackendTabs != 0 {
		t.Fatalf("expected orphaned backend tab closed immediately, closed=%d remaining=%d", closedCount, remainingBackendTabs)
	}
}

func TestManagerAppliesLastBoundsOnOpenActivateAndClosePromotion(t *testing.T) {
	ctx := context.Background()
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	initial := ViewportRect{X: 120, Y: 70, Width: 420, Height: 780, DeviceScaleFactor: 2}
	tab1, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/1", Bounds: &initial})
	if err != nil {
		t.Fatal(err)
	}
	// Second tab opened without explicit bounds inherits lastBounds.
	tab2, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/2"})
	if err != nil {
		t.Fatal(err)
	}
	if tab2.Bounds == nil || tab2.Bounds.Width != 420 || tab2.Bounds.Height != 780 {
		t.Fatalf("expected tab2 to inherit lastBounds 420x780, got %+v", tab2.Bounds)
	}

	// Resizing tab2 updates manager lastBounds; activating tab1 applies it to tab1.
	resized := ViewportRect{X: 80, Y: 70, Width: 640, Height: 900, DeviceScaleFactor: 2}
	if err := mgr.SetBounds(ctx, tab2.ID, resized); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.SetActiveTab(ctx, tab1.ID); err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	gotTab1Bounds := be.boundsCalls[tab1.ID]
	be.mu.Unlock()
	if gotTab1Bounds.Width != 640 || gotTab1Bounds.Height != 900 {
		t.Fatalf("expected SetActiveTab to apply 640x900 to tab1, got %+v", gotTab1Bounds)
	}

	// Resizing tab1 then closing it applies latest bounds to promoted tab2.
	wider := ViewportRect{X: 40, Y: 70, Width: 800, Height: 920, DeviceScaleFactor: 2}
	if err := mgr.SetBounds(ctx, tab1.ID, wider); err != nil {
		t.Fatal(err)
	}
	if err := mgr.CloseTab(ctx, tab1.ID); err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	gotTab2Bounds := be.boundsCalls[tab2.ID]
	be.mu.Unlock()
	if gotTab2Bounds.Width != 800 || gotTab2Bounds.Height != 920 {
		t.Fatalf("expected CloseTab promotion to apply 800x920 to tab2, got %+v", gotTab2Bounds)
	}
}
