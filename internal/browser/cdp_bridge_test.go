package browser

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/browser/annotations"
	"edzet/internal/browser/cdp"
	"edzet/internal/model"
)

type fakeCDPPeer struct {
	mu       sync.Mutex
	handlers map[string]func(params json.RawMessage) (any, *cdp.ProtocolError)
	calls    []string
}

func newFakeCDPPeer() *fakeCDPPeer {
	p := &fakeCDPPeer{
		handlers: make(map[string]func(params json.RawMessage) (any, *cdp.ProtocolError)),
	}
	// Default domain enable handlers required by PageSession.Init.
	for _, m := range []string{
		"Page.enable", "Runtime.enable", "DOM.enable",
		"Accessibility.enable", "Network.enable", "Log.enable",
		"Target.setAutoAttach",
	} {
		p.handlers[m] = func(json.RawMessage) (any, *cdp.ProtocolError) {
			return map[string]any{}, nil
		}
	}
	p.handlers["Page.getFrameTree"] = func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"frameTree": map[string]any{
				"frame": map[string]any{
					"id":  "frame-main",
					"url": "https://example.com/start",
				},
			},
		}, nil
	}
	return p
}

func (p *fakeCDPPeer) handle(method string, fn func(params json.RawMessage) (any, *cdp.ProtocolError)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handlers[method] = fn
}

func (p *fakeCDPPeer) callCount(method string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, m := range p.calls {
		if m == method {
			n++
		}
	}
	return n
}

func (p *fakeCDPPeer) serve(t *testing.T) *cdp.ChannelTransport {
	t.Helper()
	tr := cdp.NewChannelTransport()
	peer := tr.Peer()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = tr.Close()
	})
	go func() {
		for {
			raw, err := peer.Receive(ctx)
			if err != nil {
				return
			}
			var req struct {
				ID        int64           `json:"id"`
				Method    string          `json:"method"`
				SessionID string          `json:"sessionId"`
				Params    json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(raw, &req); err != nil {
				continue
			}
			p.mu.Lock()
			p.calls = append(p.calls, req.Method)
			h := p.handlers[req.Method]
			p.mu.Unlock()

			resp := map[string]any{"id": req.ID}
			if req.SessionID != "" {
				resp["sessionId"] = req.SessionID
			}
			if h != nil {
				result, protoErr := h(req.Params)
				if protoErr != nil {
					resp["error"] = protoErr
				} else {
					if result == nil {
						result = map[string]any{}
					}
					resp["result"] = result
				}
			} else {
				resp["result"] = map[string]any{}
			}
			out, _ := json.Marshal(resp)
			_ = peer.Send(ctx, out)
		}
	}()
	return tr
}

func TestCDPBridgeSnapshotActInvalidateWaitEvaluateDialog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()

	peer.handle("Accessibility.getFullAXTree", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":   "1",
					"role":     map[string]any{"type": "role", "value": "RootWebArea"},
					"name":     map[string]any{"type": "string", "value": "Example"},
					"childIds": []string{"2", "3"},
				},
				{
					"nodeId":           "2",
					"role":             map[string]any{"type": "role", "value": "button"},
					"name":             map[string]any{"type": "string", "value": "Submit"},
					"backendDOMNodeId": 101,
					"properties": []map[string]any{
						{"name": "focusable", "value": map[string]any{"type": "boolean", "value": true}},
					},
				},
				{
					"nodeId":           "3",
					"role":             map[string]any{"type": "role", "value": "textbox"},
					"name":             map[string]any{"type": "string", "value": "Query"},
					"backendDOMNodeId": 102,
				},
			},
		}, nil
	})
	peer.handle("Runtime.evaluate", func(params json.RawMessage) (any, *cdp.ProtocolError) {
		var in struct {
			Expression string `json:"expression"`
		}
		_ = json.Unmarshal(params, &in)
		if strings.Contains(in.Expression, "document.body.innerText") && strings.Contains(in.Expression, "dpr:") {
			return map[string]any{
				"result": map[string]any{
					"type": "object",
					"value": map[string]any{
						"url":    "https://example.com/form",
						"title":  "Example Form",
						"width":  1280,
						"height": 800,
						"dpr":    2,
						"text":   "Hello Example Body",
					},
				},
			}, nil
		}
		if strings.Contains(in.Expression, "selectorOk") {
			return map[string]any{
				"result": map[string]any{
					"type": "object",
					"value": map[string]any{
						"selectorOk": true,
						"textOk":     true,
						"url":        "https://example.com/form?ok=1",
					},
				},
			}, nil
		}
		if strings.Contains(in.Expression, "huge") {
			return map[string]any{
				"result": map[string]any{
					"type":  "string",
					"value": strings.Repeat("x", cdp.MaxEvaluateReturnBytes+16),
				},
			}, nil
		}
		return map[string]any{
			"result": map[string]any{
				"type":  "number",
				"value": 42,
			},
		}, nil
	})
	peer.handle("DOM.resolveNode", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-1"}}, nil
	})
	peer.handle("DOM.getBoxModel", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"model": map[string]any{
				"content": []float64{10, 20, 110, 20, 110, 60, 10, 60},
			},
		}, nil
	})

	var dialCount atomic.Int32
	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		dialCount.Add(1)
		return peer.serve(t), nil
	})
	defer bridge.Close()

	// Snapshot lazily connects using endpointFn when endpoint is empty.
	snap, err := bridge.Snapshot(ctx, "", "tab-1", SnapshotOptions{
		InteractiveOnly: true,
		IncludeText:     true,
	})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if dialCount.Load() != 1 {
		t.Fatalf("expected 1 dial, got %d", dialCount.Load())
	}
	if snap.URL != "https://example.com/form" || snap.Title != "Example Form" || snap.Text != "Hello Example Body" {
		t.Fatalf("unexpected snapshot metadata: %+v", snap)
	}
	if len(snap.Nodes) != 2 || snap.Nodes[0].Ref == "" || snap.Nodes[1].Ref == "" {
		t.Fatalf("expected 2 interactive nodes with refs, got %+v", snap.Nodes)
	}

	// Click using the captured aria-ref reuses the existing CDP session.
	actRes, err := bridge.Act(ctx, "", "tab-1", ActionRequest{
		Action: "click",
		Ref:    snap.Nodes[0].Ref,
	})
	if err != nil || !actRes.OK {
		t.Fatalf("Act click: %+v, %v", actRes, err)
	}
	if dialCount.Load() != 1 {
		t.Fatalf("expected session reuse (1 dial), got %d", dialCount.Load())
	}
	if peer.callCount("Input.dispatchMouseEvent") < 3 {
		t.Fatalf("expected mouseMoved + mousePressed + mouseReleased, got %d", peer.callCount("Input.dispatchMouseEvent"))
	}

	// Type with Submit dispatches Input.insertText and Enter key press.
	if _, err := bridge.Act(ctx, "", "tab-1", ActionRequest{
		Action: "type",
		Ref:    snap.Nodes[1].Ref,
		Text:   "dhivehi",
		Submit: true,
	}); err != nil {
		t.Fatalf("Act type+submit: %v", err)
	}
	if peer.callCount("Input.insertText") != 1 || peer.callCount("Input.dispatchKeyEvent") < 2 {
		t.Fatalf("expected insertText + Enter key events, insert=%d key=%d",
			peer.callCount("Input.insertText"), peer.callCount("Input.dispatchKeyEvent"))
	}

	// WaitFor succeeds on matching selector/url_regex.
	if err := bridge.WaitFor(ctx, "", "tab-1", WaitRequest{
		Condition:  "url_regex",
		Selector:   "#ready",
		URLPattern: `ok=\d+`,
		TimeoutMs:  1000,
	}); err != nil {
		t.Fatalf("WaitFor: %v", err)
	}

	// Evaluate decodes JSON value and enforces 64KB cap.
	evalRes, err := bridge.Evaluate(ctx, "", "tab-1", EvalRequest{Expression: "21 * 2"})
	if err != nil || evalRes.Value != float64(42) || evalRes.Type != "number" {
		t.Fatalf("Evaluate: %+v, %v", evalRes, err)
	}
	hugeRes, err := bridge.Evaluate(ctx, "", "tab-1", EvalRequest{Expression: "huge()"})
	if !errors.Is(err, model.ErrValidation) || !hugeRes.Truncated {
		t.Fatalf("expected ErrValidation + Truncated for >64KB eval, got %+v, %v", hugeRes, err)
	}

	// HandleDialog forwards to Page.handleJavaScriptDialog.
	if err := bridge.HandleDialog(ctx, "", "tab-1", true, "answer"); err != nil {
		t.Fatalf("HandleDialog: %v", err)
	}
	if peer.callCount("Page.handleJavaScriptDialog") != 1 {
		t.Fatalf("expected 1 Page.handleJavaScriptDialog call, got %d", peer.callCount("Page.handleJavaScriptDialog"))
	}

	// InvalidateRefs invalidates previous aria-refs so subsequent Act returns ErrConflict.
	bridge.InvalidateRefs("tab-1", 2)
	_, err = bridge.Act(ctx, "", "tab-1", ActionRequest{
		Action: "click",
		Ref:    snap.Nodes[0].Ref,
	})
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected ErrConflict for stale ref after InvalidateRefs, got %v", err)
	}

	// CloseTab closes and drops the session; next call reconnects cleanly.
	if err := bridge.CloseTab("tab-1"); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	if _, err := bridge.Snapshot(ctx, "", "tab-1", SnapshotOptions{}); err != nil {
		t.Fatalf("Snapshot after CloseTab: %v", err)
	}
	if dialCount.Load() != 2 {
		t.Fatalf("expected reconnect after CloseTab (2 dials), got %d", dialCount.Load())
	}

	// Close shuts down all sessions and rejects further calls.
	if err := bridge.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := bridge.Snapshot(ctx, "", "tab-1", SnapshotOptions{}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable after Close, got %v", err)
	}
}

func TestNewCDPBridgeRejectsNonLoopbackEndpoint(t *testing.T) {
	t.Parallel()
	bridge := NewCDPBridge(nil)
	defer bridge.Close()

	_, err := bridge.Snapshot(context.Background(), "ws://evil.example.com:9222/devtools/page/1", "tab-1", SnapshotOptions{})
	if !errors.Is(err, ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for non-loopback CDP endpoint, got %v", err)
	}
}

func TestCDPBridgeDragResizeAppearanceAndUploadRejected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()
	peer.handle("DOM.resolveNode", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-1"}}, nil
	})
	peer.handle("DOM.getBoxModel", func(json.RawMessage) (any, *cdp.ProtocolError) {
		return map[string]any{
			"model": map[string]any{
				"content": []float64{10, 10, 50, 10, 50, 50, 10, 50},
			},
		}, nil
	})

	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		return peer.serve(t), nil
	})
	defer bridge.Close()

	// Upload is rejected with ErrUnauthorized before touching CDP.
	if _, err := bridge.Act(ctx, "", "tab-1", ActionRequest{
		Action: "upload",
		Values: []string{"/etc/passwd"},
	}); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for upload, got %v", err)
	}

	// Drag forwards ToX/ToY destination coordinates to CDP mouse events.
	x1, y1, x2, y2 := 10.0, 20.0, 200.0, 300.0
	res, err := bridge.Act(ctx, "", "tab-1", ActionRequest{
		Action: "drag",
		X:      &x1,
		Y:      &y1,
		ToX:    &x2,
		ToY:    &y2,
	})
	if err != nil || !res.OK {
		t.Fatalf("drag failed: res=%+v err=%v", res, err)
	}
	if peer.callCount("Input.dispatchMouseEvent") < 4 {
		t.Fatalf("expected drag mouse events, got %d", peer.callCount("Input.dispatchMouseEvent"))
	}

	// Resize forwards to Emulation.setDeviceMetricsOverride and clearDeviceMetricsOverride.
	if err := bridge.Resize(ctx, "", "tab-1", ViewportSetting{Preset: "mobile", Width: 390, Height: 844, DeviceScaleFactor: 3, Mobile: true}); err != nil {
		t.Fatalf("Resize mobile: %v", err)
	}
	if peer.callCount("Emulation.setDeviceMetricsOverride") != 1 {
		t.Fatalf("expected 1 Emulation.setDeviceMetricsOverride, got %d", peer.callCount("Emulation.setDeviceMetricsOverride"))
	}
	if err := bridge.Resize(ctx, "", "tab-1", ViewportSetting{Preset: "responsive"}); err != nil {
		t.Fatalf("Resize responsive: %v", err)
	}
	if peer.callCount("Emulation.clearDeviceMetricsOverride") != 1 {
		t.Fatalf("expected 1 Emulation.clearDeviceMetricsOverride, got %d", peer.callCount("Emulation.clearDeviceMetricsOverride"))
	}

	// SetAppearance forwards to Emulation.setEmulatedMedia.
	if err := bridge.SetAppearance(ctx, "", "tab-1", AppearanceDark); err != nil {
		t.Fatalf("SetAppearance dark: %v", err)
	}
	if peer.callCount("Emulation.setEmulatedMedia") != 1 {
		t.Fatalf("expected 1 Emulation.setEmulatedMedia, got %d", peer.callCount("Emulation.setEmulatedMedia"))
	}
}

func TestCDPBridgeOverlayAndBindingEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peer := newFakeCDPPeer()
	tr := peer.serve(t)

	bridge := NewCDPBridgeWithTransport(func(tabID string) (string, error) {
		return "ws://127.0.0.1:9222/devtools/page/" + tabID, nil
	}, func(_ context.Context, _ string) (cdp.Transport, error) {
		return tr, nil
	})
	defer bridge.Close()

	gotCh := make(chan annotations.OverlayEvent, 2)
	bridge.SetAnnotationHandler(func(tabID string, ev annotations.OverlayEvent) {
		if tabID == "tab-overlay" {
			gotCh <- ev
		}
	})

	if err := bridge.EnsureOverlay(ctx, "", "tab-overlay"); err != nil {
		t.Fatalf("EnsureOverlay: %v", err)
	}
	if err := bridge.SyncAnnotations(ctx, "", "tab-overlay", []annotations.OverlayAnnotation{{ID: "c1", Body: "Note"}}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations: %v", err)
	}
	if err := bridge.StartPinMode(ctx, "", "tab-overlay", ""); err != nil {
		t.Fatalf("StartPinMode: %v", err)
	}
	if err := bridge.CancelPinMode(ctx, "", "tab-overlay"); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if err := bridge.AddNoteAtPoint(ctx, "", "tab-overlay", 42, 84); err != nil {
		t.Fatalf("AddNoteAtPoint: %v", err)
	}
	if err := bridge.FocusAnnotation(ctx, "", "tab-overlay", "c1"); err != nil {
		t.Fatalf("FocusAnnotation: %v", err)
	}
	if err := bridge.SetPinsVisible(ctx, "", "tab-overlay", false); err != nil {
		t.Fatalf("SetPinsVisible: %v", err)
	}
	if err := bridge.SyncCosmeticCSS(ctx, "", "tab-overlay", ".ad{display:none!important}"); err != nil {
		t.Fatalf("SyncCosmeticCSS: %v", err)
	}

	if peer.callCount("Runtime.addBinding") != 1 {
		t.Fatalf("expected 1 Runtime.addBinding call, got %d", peer.callCount("Runtime.addBinding"))
	}
	if peer.callCount("Page.addScriptToEvaluateOnNewDocument") != 1 {
		t.Fatalf("expected 1 Page.addScriptToEvaluateOnNewDocument call, got %d", peer.callCount("Page.addScriptToEvaluateOnNewDocument"))
	}

	// Send a Runtime.bindingCalled event from the peer transport and confirm delivery.
	evtRaw, _ := json.Marshal(map[string]any{
		"method": "Runtime.bindingCalled",
		"params": map[string]any{
			"name":    annotations.BindingName,
			"payload": `{"type":"pin_mode_changed","active":true}`,
		},
	})
	if err := tr.Peer().Send(ctx, evtRaw); err != nil {
		t.Fatalf("send bindingCalled event: %v", err)
	}

	select {
	case ev := <-gotCh:
		if ev.Type != annotations.EventPinModeChanged || !ev.Active {
			t.Fatalf("unexpected overlay event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for annotation event from CDPBridge")
	}
}
