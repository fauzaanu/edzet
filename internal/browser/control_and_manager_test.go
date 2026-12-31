package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"edzet/internal/browser/annotations"
	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

type mockBackend struct {
	mu           sync.Mutex
	inited       bool
	cfg          BackendConfig
	shutdownCnt  int
	closedTabs   []string
	visibleCalls map[string]bool
	boundsCalls  map[string]ViewportRect
	endpoints    map[string]string
	tabs         map[string]TabState
	lastEval     string
	clearedCount int
}

func newMockBackend() *mockBackend {
	return &mockBackend{
		visibleCalls: make(map[string]bool),
		boundsCalls:  make(map[string]ViewportRect),
		endpoints:    make(map[string]string),
		tabs:         make(map[string]TabState),
	}
}

func (b *mockBackend) Init(_ context.Context, cfg BackendConfig) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inited = true
	b.cfg = cfg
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
		ID:      req.TabID,
		URL:     req.URL,
		Status:  NavStatusLoaded,
		Bounds:  req.Bounds,
		Visible: req.Visible,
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

func (b *mockBackend) ClearBrowsingData(_ context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.clearedCount++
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
	onAnnotation    func(tabID string, ev annotations.OverlayEvent)
	ensureOverlay   int
	syncAnnotations int
	startPinMode    []string
	cancelPinMode   int
	addNoteCalls    [][2]float64
	focusCalls      []string
	pinsVisible     []bool
	cosmeticCSS     []string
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
func (c *mockCDP) SetAnnotationHandler(fn func(tabID string, ev annotations.OverlayEvent)) {
	c.mu.Lock()
	c.onAnnotation = fn
	c.mu.Unlock()
}
func (c *mockCDP) EnsureOverlay(_ context.Context, _, _ string) error {
	c.mu.Lock()
	c.ensureOverlay++
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) SyncAnnotations(_ context.Context, _, _ string, _ []annotations.OverlayAnnotation, _ bool, _ string) error {
	c.mu.Lock()
	c.syncAnnotations++
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) StartPinMode(_ context.Context, _, _, repinID string) error {
	c.mu.Lock()
	c.startPinMode = append(c.startPinMode, repinID)
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) CancelPinMode(_ context.Context, _, _ string) error {
	c.mu.Lock()
	c.cancelPinMode++
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) AddNoteAtPoint(_ context.Context, _, _ string, x, y float64) error {
	c.mu.Lock()
	c.addNoteCalls = append(c.addNoteCalls, [2]float64{x, y})
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) FocusAnnotation(_ context.Context, _, _, id string) error {
	c.mu.Lock()
	c.focusCalls = append(c.focusCalls, id)
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) SetPinsVisible(_ context.Context, _, _ string, visible bool) error {
	c.mu.Lock()
	c.pinsVisible = append(c.pinsVisible, visible)
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) SyncCosmeticCSS(_ context.Context, _, _, css string) error {
	c.mu.Lock()
	c.cosmeticCSS = append(c.cosmeticCSS, css)
	c.mu.Unlock()
	return nil
}
func (c *mockCDP) CaptureViewportPreview(_ context.Context, _, _ string) (string, error) {
	return "data:image/jpeg;base64,/9j/4AAQ", nil
}
func (c *mockCDP) GetCookies(_ context.Context, _, _, _ string) ([]Cookie, error) {
	return nil, nil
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

func TestSessionControlEpochsAndAIAccess(t *testing.T) {
	t.Parallel()
	aiEnabled := true
	var invalidations []uint64
	ctrl := NewSessionControl(
		func() bool { return aiEnabled },
		func(_ string, epoch uint64, _ string) {
			invalidations = append(invalidations, epoch)
		},
	)

	epoch := ctrl.RegisterTab("t1")
	if epoch != 1 || ctrl.CurrentEpoch("t1") != 1 {
		t.Fatalf("unexpected initial epoch: got=%d current=%d", epoch, ctrl.CurrentEpoch("t1"))
	}
	if len(invalidations) != 0 {
		t.Fatalf("RegisterTab must not invalidate refs, got %v", invalidations)
	}

	// NextEpoch / InvalidateRefs bumps epoch monotonically and notifies callback.
	next := ctrl.NextEpoch("t1", "navigate")
	if next != 2 || ctrl.CurrentEpoch("t1") != 2 {
		t.Fatalf("NextEpoch failed: next=%d current=%d", next, ctrl.CurrentEpoch("t1"))
	}
	next = ctrl.InvalidateRefs("t1", "reload")
	if next != 3 || ctrl.CurrentEpoch("t1") != 3 {
		t.Fatalf("InvalidateRefs failed: next=%d current=%d", next, ctrl.CurrentEpoch("t1"))
	}

	// Global AI access enabled allows access; disabled rejects with ErrAIDisabled.
	if err := ctrl.EnsureAIAccess(); err != nil {
		t.Fatalf("expected EnsureAIAccess to succeed when enabled, got %v", err)
	}
	aiEnabled = false
	if err := ctrl.EnsureAIAccess(); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled, got %v", err)
	}
	if err := ctrl.EnsureAgentRead(); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled on read, got %v", err)
	}

	// Removing a tab invalidates refs once more and clears epoch tracking.
	ctrl.RemoveTab("t1")
	if ctrl.CurrentEpoch("t1") != 0 {
		t.Fatalf("expected epoch 0 after RemoveTab, got %d", ctrl.CurrentEpoch("t1"))
	}
	if len(invalidations) != 3 {
		t.Fatalf("expected 3 ref invalidations (navigate, reload, close), got %v", invalidations)
	}
}

func TestManagerTabsControlCDPAndPluginDisable(t *testing.T) {
	t.Parallel()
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
		ResolveFile: testBrowserFile,
		AppDataDir:  appData,
		Backend:     be,
		CDP:         cdp,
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
	tab2, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://edzet.com"})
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

	// Navigation bumps epoch and invalidates refs; stale epoch is rejected with ErrConflict.
	if _, err := mgr.Navigate(ctx, tab1.ID, "https://example.com/v2"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if _, err := mgr.AgentAct(ctx, tab1.ID, ActionRequest{Action: "click", Ref: "e1", Epoch: 1}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale epoch, got %v", err)
	}

	// Fresh action succeeds via CDP without any turn-taking locks.
	actRes, err := mgr.AgentAct(ctx, tab1.ID, ActionRequest{Action: "click", Ref: "e1"})
	if err != nil || !actRes.OK || actRes.Message != "cdp-act" {
		t.Fatalf("expected cdp-act success, got res=%+v err=%v", actRes, err)
	}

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
	if _, err := mgr.AgentAct(ctx, tab1.ID, ActionRequest{Action: "upload", Values: []string{"/etc/passwd"}}); !errors.Is(err, model.ErrUnauthorized) {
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

func TestAgentSnapshotFollowedByAgentActPreservesRefsAndBackgroundTabEvents(t *testing.T) {
	t.Parallel()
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
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		CDP:         bridge,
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

	// 1. Human opens tab, agent snapshots, then immediately acts with the returned aria-ref.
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

	res, err := mgr.AgentAct(ctx, tab.ID, ActionRequest{
		Action: "click",
		Ref:    snap.Nodes[0].Ref,
		Epoch:  snap.Epoch,
	})
	if err != nil || !res.OK {
		t.Fatalf("AgentAct right after AgentSnapshot failed: res=%+v err=%v", res, err)
	}

	if _, err := mgr.AgentEvaluate(ctx, tab.ID, EvalRequest{Expression: "1+1"}); err != nil {
		t.Fatalf("AgentEvaluate failed: %v", err)
	}

	// 2. A background open stays inactive until an agent targets the tab.
	evMu.Lock()
	events = nil
	evMu.Unlock()

	bgTab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.org", Background: true, FromAgent: true})
	if err != nil {
		t.Fatalf("OpenTab background: %v", err)
	}
	if bgTab.Active || bgTab.ParentTabID != tab.ID || mgr.ActiveTabID() != tab.ID {
		t.Fatalf("background tab unexpected state: bg=%+v active=%q", bgTab, mgr.ActiveTabID())
	}
	if _, err := mgr.AgentNavigate(ctx, bgTab.ID, "https://example.org/next"); err != nil {
		t.Fatalf("AgentNavigate inactive tab: %v", err)
	}
	be.cfg.OnTabEvent(TabEvent{
		TabID:      bgTab.ID,
		Kind:       TabEventTitle,
		Title:      "Next Page",
		FaviconURL: "https://example.org/favicon.ico",
	})

	evMu.Lock()
	sawBgOpen, sawBgUpdate := false, false
	for _, ev := range events {
		if ev.Operation == "tab_opened" && ev.TabID == bgTab.ID {
			sawBgOpen = true
		}
		if ev.Operation == "tab_updated" && ev.TabID == bgTab.ID {
			sawBgUpdate = true
		}
	}
	evMu.Unlock()
	if !sawBgOpen || !sawBgUpdate {
		t.Fatalf("expected tab_opened and tab_updated for background tab, open=%v update=%v", sawBgOpen, sawBgUpdate)
	}
}

func TestAgentFollowsTargetTab(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	var activated []string
	mgr, err := NewManager(ManagerOptions{ResolveFile: testBrowserFile, AppDataDir: t.TempDir(), Backend: be, OnChanged: func(ev ChangedEvent) {
		if ev.Operation == "tab_activated" {
			activated = append(activated, ev.TabID)
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	open := func(bg bool) string {
		tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.org", Background: bg, FromAgent: true})
		if err != nil {
			t.Fatal(err)
		}
		return tab.ID
	}
	a, b := open(false), open(true)
	check := func(id string, visible bool, count int) {
		t.Helper()
		be.mu.Lock()
		defer be.mu.Unlock()
		if mgr.ActiveTabID() != id || be.visibleCalls[a] != (visible && id == a) || be.visibleCalls[b] != (visible && id == b) || len(activated) != count || (count > 0 && activated[count-1] != id) {
			t.Fatalf("expected %s visible=%t, got active=%s, visibility=%v, events=%v", id, visible, mgr.ActiveTabID(), be.visibleCalls, activated)
		}
	}
	check(a, true, 0)
	if _, err := mgr.AgentAct(ctx, b, ActionRequest{Action: "click", Epoch: 99}); err == nil {
		t.Fatal("stale action succeeded")
	}
	check(a, true, 0)
	if _, err := mgr.AgentEvaluate(ctx, b, EvalRequest{Expression: "1"}); err != nil {
		t.Fatal(err)
	}
	check(b, true, 1)
	if err := mgr.AgentWaitFor(ctx, b, WaitRequest{}); err != nil {
		t.Fatal(err)
	}
	check(b, true, 1)
	if _, err := mgr.AgentSnapshot(ctx, a, SnapshotOptions{}); err != nil {
		t.Fatal(err)
	}
	check(a, true, 2)
	if err := mgr.SetViewportVisible(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.AgentNavigate(ctx, b, "https://example.org/page"); err != nil {
		t.Fatal(err)
	}
	check(b, false, 3)
	if err := mgr.SetViewportVisible(ctx, true); err != nil {
		t.Fatal(err)
	}
	check(b, true, 3)
	if _, err := mgr.AgentAct(ctx, a, ActionRequest{Action: "click"}); err != nil {
		t.Fatal(err)
	}
	check(a, true, 4)
	mgr.control.SetAIAccessChecker(func() bool { return false })
	if _, err := mgr.AgentEvaluate(ctx, b, EvalRequest{}); err == nil {
		t.Fatal("disabled access succeeded")
	}
	check(a, true, 4)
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
	t.Parallel()
	ctx := context.Background()
	be := &blockingOpenBackend{
		mockBackend: newMockBackend(),
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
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
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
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

func TestManagerAdBlockOverlayContextMenuAndClearBrowsingData(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	cdpMock := newMockCDP()

	var annEvents []AnnotationEvent
	var annMu sync.Mutex
	var changedEvents []ChangedEvent
	var changedMu sync.Mutex

	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		CDP:         cdpMock,
		OnChanged: func(ev ChangedEvent) {
			changedMu.Lock()
			changedEvents = append(changedEvents, ev)
			changedMu.Unlock()
		},
		OnAnnotation: func(ev AnnotationEvent) {
			annMu.Lock()
			annEvents = append(annEvents, ev)
			annMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://news.example.com/article"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/1"
	cfg := be.cfg
	be.mu.Unlock()

	if cfg.OnAdBlockCheck == nil || cfg.OnContextMenuAddNote == nil {
		t.Fatalf("expected OnAdBlockCheck and OnContextMenuAddNote callbacks to be wired in BackendConfig")
	}

	// Ad blocker blocks known ad tracker and increments tab blocked count.
	if !cfg.OnAdBlockCheck(tab.ID, "https://doubleclick.net/ads.js", "https://news.example.com/article", "script") {
		t.Fatalf("expected doubleclick.net script to be blocked by built-in ad blocker")
	}
	if cfg.OnAdBlockCheck(tab.ID, "https://news.example.com/app.js", "https://news.example.com/article", "script") {
		t.Fatalf("expected first-party app.js not to be blocked")
	}

	st := mgr.GetAdBlockStatus(tab.ID)
	if !st.Enabled || st.Paused || st.Host != "news.example.com" || st.BlockedCount != 1 || st.RuleCount == 0 {
		t.Fatalf("unexpected GetAdBlockStatus: %+v", st)
	}
	gotTab, err := mgr.GetTab(tab.ID)
	if err != nil || gotTab.BlockedCount != 1 || gotTab.AdBlockPaused || gotTab.AdBlockHost != "news.example.com" {
		t.Fatalf("unexpected TabState adblock fields: %+v, err=%v", gotTab, err)
	}

	// Pause site via ToggleAdBlockSite -> allowlist persists and blocking pauses for that host.
	pausedSt, err := mgr.ToggleAdBlockSite(ctx, "https://news.example.com/article")
	if err != nil || !pausedSt.Paused || pausedSt.Host != "news.example.com" {
		t.Fatalf("ToggleAdBlockSite pause: %+v, err=%v", pausedSt, err)
	}
	if cfg.OnAdBlockCheck(tab.ID, "https://doubleclick.net/ads.js", "https://news.example.com/article", "script") {
		t.Fatalf("expected ad blocking to be paused on news.example.com")
	}

	// Resume site and test SetAdBlockEnabled(false).
	resumedSt, err := mgr.ToggleAdBlockSite(ctx, "news.example.com")
	if err != nil || resumedSt.Paused {
		t.Fatalf("ToggleAdBlockSite resume: %+v, err=%v", resumedSt, err)
	}
	disabledSt, err := mgr.SetAdBlockEnabled(ctx, false)
	if err != nil || disabledSt.Enabled {
		t.Fatalf("SetAdBlockEnabled(false): %+v, err=%v", disabledSt, err)
	}
	if cfg.OnAdBlockCheck(tab.ID, "https://doubleclick.net/ads.js", "https://news.example.com/article", "script") {
		t.Fatalf("expected ad blocking to be disabled globally")
	}
	if _, err := mgr.SetAdBlockEnabled(ctx, true); err != nil {
		t.Fatal(err)
	}

	// TabEventNavigated resets per-tab blocked count and keeps human browsing
	// debugger-free (must NOT eagerly call EnsureOverlay on normal navigation).
	cfg.OnTabEvent(TabEvent{
		Kind:  TabEventNavigated,
		TabID: tab.ID,
		URL:   "https://another.example.org/post",
	})
	if mgr.AdBlock().BlockedCount(tab.ID) != 0 {
		t.Fatalf("expected BlockedCount reset on TabEventNavigated")
	}
	cdpMock.mu.Lock()
	eagerEnsureCount := cdpMock.ensureOverlay
	cdpMock.mu.Unlock()
	if eagerEnsureCount != 0 {
		t.Fatalf("expected zero eager EnsureOverlay calls on normal TabEventNavigated, got %d", eagerEnsureCount)
	}

	// Right-click "Add note here" triggers Manager.AddNoteAtPoint -> CDP.AddNoteAtPoint on demand.
	cfg.OnContextMenuAddNote(tab.ID, 320, 180)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cdpMock.mu.Lock()
		nAdd := len(cdpMock.addNoteCalls)
		cdpMock.mu.Unlock()
		if nAdd > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cdpMock.mu.Lock()
	addCalls := append([][2]float64(nil), cdpMock.addNoteCalls...)
	cdpMock.mu.Unlock()
	if len(addCalls) == 0 || addCalls[0][0] != 320 || addCalls[0][1] != 180 {
		t.Fatalf("expected AddNoteAtPoint(320, 180) from context menu, got %+v", addCalls)
	}

	// Overlay methods delegate cleanly through Manager -> CDPProvider.
	if err := mgr.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "c1", Body: "hi"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations: %v", err)
	}
	if err := mgr.StartPinMode(ctx, tab.ID, "c1"); err != nil {
		t.Fatalf("StartPinMode: %v", err)
	}
	if err := mgr.CancelPinMode(ctx, tab.ID); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if err := mgr.FocusAnnotation(ctx, tab.ID, "c1"); err != nil {
		t.Fatalf("FocusAnnotation: %v", err)
	}
	if err := mgr.SetPinsVisible(ctx, tab.ID, false); err != nil {
		t.Fatalf("SetPinsVisible: %v", err)
	}

	// CDP annotation event forwards to Manager OnAnnotation callback.
	cdpMock.mu.Lock()
	handler := cdpMock.onAnnotation
	cdpMock.mu.Unlock()
	if handler == nil {
		t.Fatalf("expected CDP annotation handler to be registered")
	}
	handler(tab.ID, annotations.OverlayEvent{Type: annotations.EventReady})
	annMu.Lock()
	gotAnn := append([]AnnotationEvent(nil), annEvents...)
	annMu.Unlock()
	if len(gotAnn) != 1 || gotAnn[0].TabID != tab.ID || gotAnn[0].Event.Type != annotations.EventReady {
		t.Fatalf("unexpected annotation events: %+v", gotAnn)
	}

	// ClearBrowsingData delegates to backend and wipes default session dir.
	if err := mgr.ClearBrowsingData(ctx); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}
	be.mu.Lock()
	cleared := be.clearedCount
	be.mu.Unlock()
	if cleared != 1 {
		t.Fatalf("expected backend ClearBrowsingData count 1, got %d", cleared)
	}
	_ = changedEvents
}

func TestManagerClearsStaleFaviconOnCrossOriginNavigation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tabA, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://site-a.example.com/start"})
	if err != nil {
		t.Fatalf("OpenTab tabA: %v", err)
	}
	tabB, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://keep.example.net/page", Background: true})
	if err != nil {
		t.Fatalf("OpenTab tabB: %v", err)
	}

	be.cfg.OnTabEvent(TabEvent{
		TabID:      tabA.ID,
		Kind:       TabEventFavicon,
		FaviconURL: "https://site-a.example.com/favicon.ico",
	})
	be.cfg.OnTabEvent(TabEvent{
		TabID:      tabB.ID,
		Kind:       TabEventFavicon,
		FaviconURL: "https://keep.example.net/icon.svg",
	})

	gotA, _ := mgr.GetTab(tabA.ID)
	if gotA.FaviconURL != "https://site-a.example.com/favicon.ico" {
		t.Fatalf("tabA favicon = %q, want site-a favicon", gotA.FaviconURL)
	}

	// Explicit Manager.Navigate to a different origin must clear stale FaviconURL immediately.
	navUpdated, err := mgr.Navigate(ctx, tabA.ID, "https://site-b.example.org/article")
	if err != nil {
		t.Fatalf("Navigate cross-origin: %v", err)
	}
	if navUpdated.FaviconURL != "" {
		t.Fatalf("Navigate cross-origin leaked stale favicon %q", navUpdated.FaviconURL)
	}

	// Site B loads its own favicon.
	be.cfg.OnTabEvent(TabEvent{
		TabID:      tabA.ID,
		Kind:       TabEventFavicon,
		FaviconURL: "https://site-b.example.org/favicon.png",
	})
	gotA, _ = mgr.GetTab(tabA.ID)
	if gotA.FaviconURL != "https://site-b.example.org/favicon.png" {
		t.Fatalf("tabA favicon = %q, want site-b favicon", gotA.FaviconURL)
	}

	// Same-origin SPA navigation preserves Site B's favicon until a new one arrives.
	be.cfg.OnTabEvent(TabEvent{
		TabID: tabA.ID,
		Kind:  TabEventNavigated,
		URL:   "https://site-b.example.org/article/part-2",
	})
	gotA, _ = mgr.GetTab(tabA.ID)
	if gotA.FaviconURL != "https://site-b.example.org/favicon.png" {
		t.Fatalf("same-origin navigation dropped favicon: got %q", gotA.FaviconURL)
	}

	// Cross-origin TabEventNavigated (user link click) clears stale Site B favicon immediately.
	be.cfg.OnTabEvent(TabEvent{
		TabID: tabA.ID,
		Kind:  TabEventNavigated,
		URL:   "https://site-c.example.edu/research",
	})
	gotA, _ = mgr.GetTab(tabA.ID)
	if gotA.FaviconURL != "" {
		t.Fatalf("cross-origin TabEventNavigated leaked stale favicon %q", gotA.FaviconURL)
	}

	// Explicit empty TabEventFavicon clears an active favicon.
	be.cfg.OnTabEvent(TabEvent{
		TabID:      tabA.ID,
		Kind:       TabEventFavicon,
		FaviconURL: "https://site-c.example.edu/fav.ico",
	})
	be.cfg.OnTabEvent(TabEvent{
		TabID:      tabA.ID,
		Kind:       TabEventFavicon,
		FaviconURL: "",
	})
	gotA, _ = mgr.GetTab(tabA.ID)
	if gotA.FaviconURL != "" {
		t.Fatalf("empty TabEventFavicon did not clear favicon: got %q", gotA.FaviconURL)
	}

	// Other tab's favicon remained completely isolated.
	gotB, _ := mgr.GetTab(tabB.ID)
	if gotB.FaviconURL != "https://keep.example.net/icon.svg" {
		t.Fatalf("tabB favicon was clobbered: got %q", gotB.FaviconURL)
	}
}

func TestViewportSuppressionSurvivesTabChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{ResolveFile: testBrowserFile, AppDataDir: t.TempDir(), Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	visibility := func(show bool) {
		t.Helper()
		if err := mgr.SetViewportVisible(ctx, show); err != nil {
			t.Fatal(err)
		}
	}
	check := func(show bool) {
		t.Helper()
		for _, tab := range mgr.ListTabs() {
			want := show && tab.Active
			if tab.Visible != want || be.visibleCalls[tab.ID] != want {
				t.Fatalf("tab %s active=%t state=%t native=%t want=%t", tab.ID, tab.Active, tab.Visible, be.visibleCalls[tab.ID], want)
			}
		}
	}
	open := func() string {
		t.Helper()
		tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
		if err != nil {
			t.Fatal(err)
		}
		check(false)
		return tab.ID
	}
	visibility(false)
	first := open()
	second := open()
	visibility(true)
	check(true)
	visibility(false)
	if _, err := mgr.SetActiveTab(ctx, first); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := mgr.CloseTab(ctx, first); err != nil {
		t.Fatal(err)
	}
	check(false)
	third := open()
	mgr.handleTabEvent(TabEvent{Kind: TabEventClosed, TabID: third})
	if mgr.ActiveTabID() != second {
		t.Fatal("expected surviving tab to become active")
	}
	check(false)
	visibility(true)
	check(true)
}

func TestClearProfileDoesNotDeleteLiveDirectory(t *testing.T) {
	t.Parallel()
	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{ResolveFile: testBrowserFile, AppDataDir: t.TempDir(), Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	dir, err := mgr.profiles.SessionDir()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "in-use")
	if err := os.WriteFile(marker, []byte("open"), 0600); err != nil {
		t.Fatal(err)
	}
	mgr.backendReady = true
	if err := mgr.ClearBrowsingData(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil || be.clearedCount != 1 {
		t.Fatalf("live clear: marker=%v, native clears=%d", err, be.clearedCount)
	}
	mgr.backendReady = false
	if err := mgr.ClearBrowsingData(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("closed profile not removed: %v", err)
	}
}

func TestSingleEngineStatusAndDiagnostics(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	be := newMockBackend()
	var diagEvents []DiagnosticEvent
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		OnDiagnostic: func(_ string, ev DiagnosticEvent) {
			diagEvents = append(diagEvents, ev)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	st := mgr.Status()
	if !st.Installed || !st.Ready || !st.SystemManaged || st.Version != "electron" || st.State != EngineStateReady {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://alice:pw@example.com/page?token=secret999"})
	if err != nil {
		t.Fatal(err)
	}
	if tab.Engine != EngineChromium {
		t.Fatalf("tab.Engine = %q, want %q", tab.Engine, EngineChromium)
	}
	if stRun := mgr.Status(); stRun.State != EngineStateRunning || !stRun.Installed || !stRun.Ready {
		t.Fatalf("unexpected running status: %+v", stRun)
	}

	be.cfg.OnDiagnostic(tab.ID, "", DiagnosticEvent{
		Kind:        DiagWebGLUnavailable,
		Severity:    "warning",
		Summary:     "WebGL failed on https://alice:pw@cdn.example.com/a?token=secret111",
		MediaOrigin: "https://alice:pw@cdn.example.com/a?token=secret111",
	})
	if len(diagEvents) != 1 || diagEvents[0].MediaOrigin != "https://cdn.example.com" {
		t.Fatalf("unexpected diagnostic callback events: %+v", diagEvents)
	}

	diag, err := mgr.GetTabDiagnostics(ctx, tab.ID)
	if err != nil {
		t.Fatalf("GetTabDiagnostics: %v", err)
	}
	if diag.TabID != tab.ID || diag.Engine != EngineChromium || len(diag.Issues) != 1 {
		t.Fatalf("unexpected TabDiagnostics: %+v", diag)
	}
}

func testBrowserFile(_ context.Context, project, _ string) (string, string, error) {
	if project == "" {
		project = "test-project"
	}
	return project, "test-browser", nil
}

func TestOpenTabRequiresWorkspaceResolver(t *testing.T) {
	t.Parallel()
	manager, err := NewManager(ManagerOptions{AppDataDir: t.TempDir(), Backend: newMockBackend()})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if _, err := manager.OpenTab(t.Context(), OpenTabOptions{URL: "https://example.org"}); err == nil || len(manager.ListTabs()) != 0 {
		t.Fatal("opened without a file resolver")
	}
}

func TestConcurrentAgentOpensPublishEachSelectionBeforeNextOpen(t *testing.T) {
	t.Parallel()
	backend := newMockBackend()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	mgr, err := NewManager(ManagerOptions{
		AppDataDir: t.TempDir(), ResolveFile: testBrowserFile, Backend: backend,
		OnChanged: func(ev ChangedEvent) {
			if ev.Operation == "tab_opened" {
				once.Do(func() { close(started); <-release })
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()
	results := make(chan TabState, 2)
	open := func(url string) {
		tab, err := mgr.OpenTab(t.Context(), OpenTabOptions{URL: url, FromAgent: true})
		if err != nil {
			t.Error(err)
		}
		results <- tab
	}
	go open("https://www.britannica.com/")
	select {
	case <-started:
	case <-results:
		t.Fatal("first selection was never published")
	}
	go open("https://orias.berkeley.edu/")
	if mgr.agentOpenMu.TryLock() {
		mgr.agentOpenMu.Unlock()
		t.Error("released agent open before delivering selection")
	}
	close(release)
	<-results
	<-results
	tabs, active, revision := mgr.TabSnapshot()
	if len(tabs) != 2 || tabs[1].URL != "https://orias.berkeley.edu/" || tabs[1].ID != active || revision != 2 {
		t.Fatalf("out of order opens: %+v", tabs)
	}
}
