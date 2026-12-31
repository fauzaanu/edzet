package browser

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/browser/annotations"
	"edzet/internal/browser/cdp"
)

type previewCapableMockBackend struct {
	*mockBackend
	previewCalls atomic.Int32
}

func (b *previewCapableMockBackend) CaptureViewportPreview(_ context.Context, _ string) (string, error) {
	b.previewCalls.Add(1)
	return "data:image/jpeg;base64,nativepreview", nil
}

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestIsSensitiveAuthURL(t *testing.T) {
	t.Parallel()
	positive := []string{
		"https://accounts.google.com/v3/signin/identifier",
		"https://accounts.youtube.com/accounts/CheckConnection",
		"https://ogs.google.com/widget/app/so",
		"https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
		"https://appleid.apple.com/auth/authorize",
		"https://auth0.com/login",
		"https://my-tenant.us.auth0.com/u/login",
		"https://corp.okta.com/login/login.htm",
		"https://github.com/login",
		"https://github.com/sessions/two-factor",
	}
	for _, raw := range positive {
		if !IsSensitiveAuthURL(raw) {
			t.Errorf("IsSensitiveAuthURL(%q) = false, want true", raw)
		}
	}

	negative := []string{
		"",
		"about:blank",
		"https://example.com/",
		"https://accounts.google.com.evil.com/phish",
		"https://notauth0.com/login",
		"https://github.com/edzet/edzet",
		"javascript:alert(1)",
	}
	for _, raw := range negative {
		if IsSensitiveAuthURL(raw) {
			t.Errorf("IsSensitiveAuthURL(%q) = true, want false", raw)
		}
	}
}

func TestHumanBrowsingNeverAttachesCDP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()

	var dialCount atomic.Int32
	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		dialCount.Add(1)
		return peer.serve(t), nil
	})
	defer bridge.Close()

	be := &previewCapableMockBackend{mockBackend: newMockBackend()}
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		CDP:         bridge,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/start"})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/" + tab.ID
	cfg := be.cfg
	be.mu.Unlock()

	// Normal human navigation, load completion, empty annotation sync, pin-visibility
	// toggle, ad-block toggle, modal viewport preview, and diagnostics inspection
	// must all keep the tab completely debugger-free.
	if _, err := mgr.Navigate(ctx, tab.ID, "https://example.org/article"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	cfg.OnTabEvent(TabEvent{Kind: TabEventNavigated, TabID: tab.ID, URL: "https://example.org/article"})
	cfg.OnTabEvent(TabEvent{Kind: TabEventStatus, TabID: tab.ID, URL: "https://example.org/article", Status: NavStatusLoaded})

	if err := mgr.SyncAnnotations(ctx, tab.ID, nil, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations(empty): %v", err)
	}
	if err := mgr.SetPinsVisible(ctx, tab.ID, false); err != nil {
		t.Fatalf("SetPinsVisible: %v", err)
	}
	if err := mgr.CancelPinMode(ctx, tab.ID); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if _, err := mgr.SetAdBlockEnabled(ctx, false); err != nil {
		t.Fatalf("SetAdBlockEnabled(false): %v", err)
	}
	if _, err := mgr.SetAdBlockEnabled(ctx, true); err != nil {
		t.Fatalf("SetAdBlockEnabled(true): %v", err)
	}
	if preview, err := mgr.CaptureViewportPreview(ctx, tab.ID); err != nil || preview == "" {
		t.Fatalf("CaptureViewportPreview = (%q, %v), want native preview", preview, err)
	}
	if be.previewCalls.Load() != 1 {
		t.Fatalf("expected native ViewportPreviewBackend call, got %d", be.previewCalls.Load())
	}
	if _, err := mgr.GetTabDiagnostics(ctx, tab.ID); err != nil {
		t.Fatalf("GetTabDiagnostics: %v", err)
	}

	if dialCount.Load() != 0 {
		t.Fatalf("expected 0 CDP dials during normal human browsing, got %d", dialCount.Load())
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP not to be attached during normal human browsing")
	}
}

func TestAICDPAttachesOnDemandAndAutoDetachesOnIdleAndRelease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()
	peer.handle("Runtime.evaluate", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"result": map[string]any{"type": "number", "value": 7}}, nil
	})

	var dialCount atomic.Int32
	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		dialCount.Add(1)
		return peer.serve(t), nil
	})
	defer bridge.Close()

	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile:      testBrowserFile,
		AppDataDir:       t.TempDir(),
		Backend:          be,
		CDP:              bridge,
		AICDPIdleTimeout: 60 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/" + tab.ID
	be.mu.Unlock()

	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("tab should start debugger-free before AI call")
	}

	// 1. AI evaluate attaches CDP on demand.
	res, err := mgr.AgentEvaluate(ctx, tab.ID, EvalRequest{Expression: "3 + 4"})
	if err != nil || res.Value != float64(7) {
		t.Fatalf("AgentEvaluate = (%+v, %v), want 7", res, err)
	}
	if dialCount.Load() != 1 || !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached after AI call (dials=%d attached=%v)", dialCount.Load(), bridge.IsTabAttached(tab.ID))
	}

	// 2. Idle timeout automatically detaches CDP cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && bridge.IsTabAttached(tab.ID) {
		time.Sleep(10 * time.Millisecond)
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected AI CDP session to auto-detach after idle timeout")
	}

	// 3. Subsequent AI diagnostics call re-attaches on demand, installs diagnostics,
	//    and ReleaseAllAICDP detaches immediately when the AI turn finishes.
	if _, err := mgr.AgentGetTabDiagnostics(ctx, tab.ID); err != nil {
		t.Fatalf("AgentGetTabDiagnostics: %v", err)
	}
	if dialCount.Load() != 2 || !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected re-attach on AgentGetTabDiagnostics (dials=%d attached=%v)", dialCount.Load(), bridge.IsTabAttached(tab.ID))
	}
	if peer.callCount("Network.enable") == 0 {
		t.Fatalf("expected Network.enable to run on explicit AI diagnostics request")
	}

	mgr.ReleaseAllAICDP()
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected immediate detach on ReleaseAllAICDP")
	}
}

func TestAuthNavigationDetachesCDPAndRemovesNewDocumentScripts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()
	var (
		mu         sync.Mutex
		removedIDs []string
	)
	peer.handle("Page.addScriptToEvaluateOnNewDocument", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"identifier": "script-overlay-1"}, nil
	})
	peer.handle("Page.removeScriptToEvaluateOnNewDocument", func(params json.RawMessage) (any, *cdp.ProtocolError) {
		var p struct {
			Identifier string `json:"identifier"`
		}
		_ = json.Unmarshal(params, &p)
		mu.Lock()
		removedIDs = append(removedIDs, p.Identifier)
		mu.Unlock()
		return map[string]any{}, nil
	})

	var dialCount atomic.Int32
	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		dialCount.Add(1)
		return peer.serve(t), nil
	})
	defer bridge.Close()

	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile: testBrowserFile,
		AppDataDir:  t.TempDir(),
		Backend:     be,
		CDP:         bridge,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/notes"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/" + tab.ID
	be.mu.Unlock()

	// Attach overlay via saved annotations.
	if err := mgr.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "a1", Body: "Saved note"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations: %v", err)
	}
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached for saved annotations")
	}

	// Navigating to accounts.google.com must remove new-document script IDs and detach CDP immediately.
	if _, err := mgr.Navigate(ctx, tab.ID, "https://accounts.google.com/v3/signin/identifier"); err != nil {
		t.Fatalf("Navigate to accounts.google.com: %v", err)
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP detached immediately on navigation to accounts.google.com")
	}
	mu.Lock()
	gotRemoved := append([]string(nil), removedIDs...)
	mu.Unlock()
	if len(gotRemoved) != 1 || gotRemoved[0] != "script-overlay-1" {
		t.Fatalf("expected Page.removeScriptToEvaluateOnNewDocument(script-overlay-1), got %+v", gotRemoved)
	}

	// Overlay/Pin calls while on accounts.google.com must NOT re-attach CDP.
	dialsBefore := dialCount.Load()
	if err := mgr.StartPinMode(ctx, tab.ID, ""); err != nil {
		t.Fatalf("StartPinMode on auth URL: %v", err)
	}
	if err := mgr.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "a2", Body: "No"}}, true, "n2"); err != nil {
		t.Fatalf("SyncAnnotations on auth URL: %v", err)
	}
	if dialCount.Load() != dialsBefore || bridge.IsTabAttached(tab.ID) {
		t.Fatalf("must never attach CDP on accounts.google.com (dials=%d->%d, attached=%v)", dialsBefore, dialCount.Load(), bridge.IsTabAttached(tab.ID))
	}
}

func TestAnnotationsPinClipAndDetachLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()
	tinyPNG := makeTinyPNG(t)
	peer.handle("Page.captureScreenshot", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"data": base64.StdEncoding.EncodeToString(tinyPNG)}, nil
	})
	peer.handle("Runtime.evaluate", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"type": "object",
				"value": map[string]any{
					"found":          true,
					"visible":        true,
					"x":              0.0,
					"y":              0.0,
					"width":          4.0,
					"height":         4.0,
					"scrollX":        0.0,
					"scrollY":        0.0,
					"viewportWidth":  100.0,
					"viewportHeight": 100.0,
					"label":          "Hero",
				},
			},
		}, nil
	})

	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		return peer.serve(t), nil
	})
	defer bridge.Close()

	be := newMockBackend()
	mgr, err := NewManager(ManagerOptions{
		ResolveFile:      testBrowserFile,
		AppDataDir:       t.TempDir(),
		Backend:          be,
		CDP:              bridge,
		AICDPIdleTimeout: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	tab, err := mgr.OpenTab(ctx, OpenTabOptions{URL: "https://example.com/doc"})
	if err != nil {
		t.Fatal(err)
	}
	be.mu.Lock()
	be.endpoints[tab.ID] = "ws://127.0.0.1:9222/devtools/page/" + tab.ID
	cfg := be.cfg
	be.mu.Unlock()

	// 1. Entering Pin mode attaches CDP; cancelling Pin mode with 0 annotations detaches CDP cleanly.
	if err := mgr.StartPinMode(ctx, tab.ID, ""); err != nil {
		t.Fatalf("StartPinMode: %v", err)
	}
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached during Pin mode")
	}
	if err := mgr.CancelPinMode(ctx, tab.ID); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP detached after CancelPinMode on page with 0 annotations")
	}

	// 2. Clip element mode attaches CDP, then CaptureScreenshot completes and detaches CDP cleanly.
	if err := mgr.StartPinMode(ctx, tab.ID, annotations.ClipModeToken); err != nil {
		t.Fatalf("StartPinMode(clip): %v", err)
	}
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached during Clip element mode")
	}
	mgr.handleAnnotationEvent(tab.ID, "", annotations.OverlayEvent{Type: annotations.EventPinModeChanged, Active: false})
	mgr.handleAnnotationEvent(tab.ID, "", annotations.OverlayEvent{Type: annotations.EventClipElement, Selector: "#hero"})
	if _, err := mgr.CaptureScreenshot(ctx, tab.ID, ScreenshotOptions{Selector: "#hero"}); err != nil {
		t.Fatalf("CaptureScreenshot after clip: %v", err)
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP detached after element clip screenshot on page with 0 annotations")
	}

	// 3. Page with saved annotations stays attached across AI idle timeout & ReleaseAllAICDP,
	//    and detaches cleanly once annotations are deleted or user navigates away.
	if err := mgr.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "c1", Body: "Important"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations(non-empty): %v", err)
	}
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached when page has saved annotations")
	}
	if _, err := mgr.AgentEvaluate(ctx, tab.ID, EvalRequest{Expression: "1+1"}); err != nil {
		t.Fatalf("AgentEvaluate with annotations: %v", err)
	}
	mgr.ReleaseAllAICDP()
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP to remain attached while saved annotations are active")
	}

	// Deleting last annotation detaches CDP cleanly.
	if err := mgr.SyncAnnotations(ctx, tab.ID, nil, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations(clear): %v", err)
	}
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP detached after clearing last annotation")
	}

	// Re-attach for saved annotations, then navigating to a new URL detaches cleanly.
	if err := mgr.SyncAnnotations(ctx, tab.ID, []annotations.OverlayAnnotation{{ID: "c2", Body: "Another"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations(re-attach): %v", err)
	}
	if !bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP attached again")
	}
	cfg.OnTabEvent(TabEvent{Kind: TabEventNavigated, TabID: tab.ID, URL: "https://example.com/clean-page"})
	if bridge.IsTabAttached(tab.ID) {
		t.Fatalf("expected CDP detached when navigating away from annotated page")
	}
}
