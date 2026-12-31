package cdp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func floatPtr(v float64) *float64 { return &v }

func TestSnapshotMultiFramePruningTextCapAndScreenshot(t *testing.T) {
	srv := newMockCDPServer()

	// Build a large multi-byte UTF-8 visible text (Dhivehi Thaana characters are 2 bytes each)
	// exceeding MaxVisibleTextBytes (20,000 bytes) to verify UTF-8 safe truncation.
	thaanaWord := "ދިވެހި "
	longText := strings.Repeat(thaanaWord, 3000) // > 20,000 bytes

	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02}

	srv.Handle("Accessibility.getFullAXTree", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		if call.SessionID == "child-sess-1" {
			return map[string]any{
				"nodes": []map[string]any{
					{
						"nodeId":   "c1",
						"role":     map[string]any{"type": "role", "value": "RootWebArea"},
						"name":     map[string]any{"type": "computedString", "value": "Embedded Frame"},
						"childIds": []string{"c2"},
					},
					{
						"nodeId":           "c2",
						"role":             map[string]any{"type": "role", "value": "button"},
						"name":             map[string]any{"type": "computedString", "value": "Pay Now"},
						"backendDOMNodeId": 901,
						"frameId":          "child-frame-1",
					},
				},
			}, nil
		}

		// Main frame AX tree with ignored wrapper, noise nodes, landmarks, and interactive controls.
		return map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":   "1",
					"role":     map[string]any{"type": "role", "value": "RootWebArea"},
					"name":     map[string]any{"type": "computedString", "value": "Edzet Test Page"},
					"childIds": []string{"2", "6", "7"},
				},
				{
					"nodeId":   "2",
					"ignored":  true, // ignored wrapper whose children must be hoisted
					"role":     map[string]any{"type": "role", "value": "generic"},
					"childIds": []string{"3", "4", "5"},
				},
				{
					"nodeId":           "3",
					"role":             map[string]any{"type": "role", "value": "navigation"},
					"name":             map[string]any{"type": "computedString", "value": "Primary"},
					"backendDOMNodeId": 10,
					"childIds":         []string{"3a"},
				},
				{
					"nodeId":           "3a",
					"role":             map[string]any{"type": "role", "value": "link"},
					"name":             map[string]any{"type": "computedString", "value": "Docs"},
					"backendDOMNodeId": 11,
				},
				{
					"nodeId": "4",
					"role":   map[string]any{"type": "role", "value": "InlineTextBox"},
					"name":   map[string]any{"type": "computedString", "value": "noise"},
				},
				{
					"nodeId": "5",
					"role":   map[string]any{"type": "role", "value": "StaticText"},
					"name":   map[string]any{"type": "computedString", "value": "   "},
				},
				{
					"nodeId":           "6",
					"role":             map[string]any{"type": "role", "value": "textbox"},
					"name":             map[string]any{"type": "computedString", "value": "Email"},
					"value":            map[string]any{"type": "string", "value": "user@edzet.com"},
					"backendDOMNodeId": 20,
					"properties": []map[string]any{
						{"name": "focused", "value": map[string]any{"type": "boolean", "value": true}},
						{"name": "required", "value": map[string]any{"type": "boolean", "value": true}},
					},
				},
				{
					"nodeId":           "7",
					"role":             map[string]any{"type": "role", "value": "Iframe"},
					"name":             map[string]any{"type": "computedString", "value": "Checkout"},
					"backendDOMNodeId": 30,
					"frameId":          "child-frame-1",
				},
			},
		}, nil
	})

	srv.Handle("Runtime.evaluate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"type": "object",
				"value": map[string]any{
					"url":    "https://edzet.com/app",
					"title":  "Edzet Test Page",
					"width":  1280,
					"height": 800,
					"dpr":    2.0,
					"text":   longText,
				},
			},
		}, nil
	})

	srv.Handle("Page.captureScreenshot", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"data": base64.StdEncoding.EncodeToString(fakePNG),
		}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithRefNamespace("p"))
	defer sess.Close()

	// Attach child iframe before snapshot
	_ = srv.EmitEvent("", "Target.attachedToTarget", map[string]any{
		"sessionId": "child-sess-1",
		"targetInfo": map[string]any{
			"targetId": "child-frame-1",
			"type":     "iframe",
			"title":    "Checkout",
			"url":      "https://pay.edzet.com/frame",
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return sess.FrameSessions()["child-frame-1"] == "child-sess-1"
	}, "child frame attached")

	// Also add a dialog and console message to verify inclusion in SnapshotResult
	_ = srv.EmitEvent("", "Page.javascriptDialogOpening", map[string]any{
		"type":    "alert",
		"message": "Saved!",
	})
	_ = srv.EmitEvent("", "Runtime.consoleAPICalled", map[string]any{
		"type": "info",
		"args": []map[string]any{{"type": "string", "value": "ready"}},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return sess.OpenDialog() != nil && len(sess.ConsoleEntries()) == 1
	}, "dialog and console ready")

	savePath := filepath.Join(t.TempDir(), "shots", "page.png")
	snap, err := sess.Snapshot(context.Background(), SnapshotOptions{
		IncludeImage: true,
		SavePath:     savePath,
		ImageFormat:  "png",
	})
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	if snap.URL != "https://edzet.com/app" || snap.Title != "Edzet Test Page" {
		t.Fatalf("unexpected page meta: url=%q title=%q", snap.URL, snap.Title)
	}
	if snap.Viewport.Width != 1280 || snap.Viewport.Height != 800 || snap.Viewport.DeviceScaleFactor != 2.0 {
		t.Fatalf("unexpected viewport: %+v", snap.Viewport)
	}
	if !snap.Truncated || len(snap.Text) > MaxVisibleTextBytes || !utf8.ValidString(snap.Text) {
		t.Fatalf("expected valid UTF-8 text truncated to <= %d bytes; truncated=%v len=%d valid=%v",
			MaxVisibleTextBytes, snap.Truncated, len(snap.Text), utf8.ValidString(snap.Text))
	}
	if snap.Dialog == nil || snap.Dialog.Message != "Saved!" {
		t.Fatalf("expected dialog in snapshot, got %+v", snap.Dialog)
	}
	if len(snap.Console) != 1 || snap.Console[0].Text != "ready" {
		t.Fatalf("expected console entries in snapshot, got %+v", snap.Console)
	}
	if !bytes.Equal(snap.Image, fakePNG) || snap.ImageFormat != "png" || snap.SavedPath != savePath {
		t.Fatalf("unexpected screenshot fields: len=%d format=%q saved=%q", len(snap.Image), snap.ImageFormat, snap.SavedPath)
	}
	diskBytes, err := os.ReadFile(savePath)
	if err != nil || !bytes.Equal(diskBytes, fakePNG) {
		t.Fatalf("saved screenshot mismatch: err=%v len=%d", err, len(diskBytes))
	}

	// Verify noise nodes pruned and interactive + child iframe nodes retained with aria-refs.
	if strings.Contains(snap.TreeText, "InlineTextBox") || strings.Contains(snap.TreeText, "noise") {
		t.Fatalf("expected noise nodes pruned from TreeText:\n%s", snap.TreeText)
	}
	for _, want := range []string{`navigation "Primary"`, `link "Docs"`, `textbox "Email"`, `button "Pay Now"`, `aria-ref=p-1-`} {
		if !strings.Contains(snap.TreeText, want) {
			t.Fatalf("expected %q in TreeText:\n%s", want, snap.TreeText)
		}
	}

	// Verify child iframe button ref resolves to child-sess-1 and backendDOMNodeId 901!
	var payRef string
	var findPay func([]AXNode)
	findPay = func(nodes []AXNode) {
		for _, n := range nodes {
			if n.Role == "button" && n.Name == "Pay Now" {
				payRef = n.Ref
				return
			}
			findPay(n.Children)
		}
	}
	findPay(snap.Tree)
	if payRef == "" {
		t.Fatalf("expected Pay Now button ref in child iframe tree")
	}
	target, err := sess.RefStore().Resolve(payRef)
	if err != nil {
		t.Fatalf("Resolve(%s): %v", payRef, err)
	}
	if target.SessionID != "child-sess-1" || target.BackendDOMNodeID != 901 {
		t.Fatalf("unexpected child ref target: %+v", target)
	}

	// Taking a second snapshot without invalidation keeps refs stable in same generation,
	// and supports JPEG capture with quality.
	snap2, err := sess.Snapshot(context.Background(), SnapshotOptions{
		IncludeImage: true,
		ImageFormat:  "jpeg",
		ImageQuality: 80,
		FullPage:     true,
	})
	if err != nil {
		t.Fatalf("second Snapshot failed: %v", err)
	}
	if snap2.Generation != snap.Generation || snap2.ImageFormat != "jpeg" || len(snap2.Image) == 0 {
		t.Fatalf("unexpected second snapshot: gen=%d format=%q imgLen=%d", snap2.Generation, snap2.ImageFormat, len(snap2.Image))
	}
}

func TestActionsAllTypesAndStaleRefRejection(t *testing.T) {
	srv := newMockCDPServer()

	srv.Handle("DOM.getDocument", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"root": map[string]any{"nodeId": 1}}, nil
	})
	srv.Handle("DOM.querySelector", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Selector string `json:"selector"`
		}
		_ = json.Unmarshal(call.Params, &p)
		switch p.Selector {
		case "#submit":
			return map[string]any{"nodeId": 42}, nil
		case "#country":
			return map[string]any{"nodeId": 43}, nil
		case "#dropzone":
			return map[string]any{"nodeId": 44}, nil
		case "#file-input":
			return map[string]any{"nodeId": 45}, nil
		default:
			return map[string]any{"nodeId": 0}, nil
		}
	})
	srv.Handle("DOM.describeNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			NodeID int64 `json:"nodeId"`
		}
		_ = json.Unmarshal(call.Params, &p)
		return map[string]any{"node": map[string]any{"backendNodeId": p.NodeID + 1000}}, nil
	})
	srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-1"}}, nil
	})
	srv.Handle("DOM.getBoxModel", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			BackendNodeID int64 `json:"backendNodeId"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if p.BackendNodeID == 1044 {
			// #dropzone at (200..300, 300..400) -> center (250, 350)
			return map[string]any{
				"model": map[string]any{
					"content": []float64{200, 300, 300, 300, 300, 400, 200, 400},
				},
			}, nil
		}
		// Default box at (10..50, 20..60) -> center (30, 40)
		return map[string]any{
			"model": map[string]any{
				"content": []float64{10, 20, 50, 20, 50, 60, 10, 60},
			},
		}, nil
	})
	srv.Handle("Runtime.callFunctionOn", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Arguments []struct {
				Value string `json:"value"`
			} `json:"arguments"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if len(p.Arguments) == 2 {
			val := p.Arguments[0].Value
			if val == "" {
				val = "mv" // matched by label "Maldives"
			}
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{"ok": true, "value": val, "label": p.Arguments[1].Value},
				},
			}, nil
		}
		return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
	})
	srv.Handle("Runtime.evaluate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"value": map[string]any{"width": 1000, "height": 800},
			},
		}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithRefNamespace("t"))
	defer sess.Close()

	// Register refs for main session and a child iframe session.
	btnRef := sess.RefStore().Register("child-sess-1", "f-child", 500, "button", "Confirm")
	inputRef := sess.RefStore().Register("", "main", 501, "textbox", "Search")
	fileRef := sess.RefStore().Register("", "main", 502, "button", "Upload")

	ctx := context.Background()

	// 1. Click via aria-ref in child iframe (right double-click)
	srv.ResetCalls()
	res, err := sess.Act(ctx, ActionRequest{
		Action:     "click",
		Ref:        btnRef,
		Button:     "right",
		ClickCount: 2,
	})
	if err != nil {
		t.Fatalf("click via ref failed: %v", err)
	}
	if res.SessionID != "child-sess-1" || res.X != 30 || res.Y != 40 {
		t.Fatalf("unexpected click result: %+v", res)
	}
	mouseCalls := srv.CallsByMethod("Input.dispatchMouseEvent")
	// 1 mouseMoved + 2*(mousePressed + mouseReleased) = 5
	if len(mouseCalls) != 5 {
		t.Fatalf("expected 5 mouse events for double click, got %d", len(mouseCalls))
	}
	for _, mc := range mouseCalls {
		if mc.SessionID != "child-sess-1" {
			t.Fatalf("expected mouse event routed to child-sess-1, got %q", mc.SessionID)
		}
	}

	// Click via CSS selector and explicit coordinates
	if _, err := sess.Act(ctx, ActionRequest{Action: "click", Selector: "#submit"}); err != nil {
		t.Fatalf("click via selector failed: %v", err)
	}
	if _, err := sess.Act(ctx, ActionRequest{Action: "click", X: floatPtr(12), Y: floatPtr(34), Button: "middle", ClickCount: 3}); err != nil {
		t.Fatalf("click via coords failed: %v", err)
	}
	if _, err := sess.Act(ctx, ActionRequest{Action: "click", X: floatPtr(1), Y: floatPtr(2), ClickCount: 4}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for clickCount=4, got: %v", err)
	}

	// 2. Type with clear: true
	srv.ResetCalls()
	if _, err := sess.Act(ctx, ActionRequest{
		Action: "type",
		Ref:    inputRef,
		Text:   "hello edzet",
		Clear:  true,
	}); err != nil {
		t.Fatalf("type action failed: %v", err)
	}
	if len(srv.CallsByMethod("Runtime.callFunctionOn")) != 1 {
		t.Fatalf("expected clear callFunctionOn, got %d", len(srv.CallsByMethod("Runtime.callFunctionOn")))
	}
	insertCalls := srv.CallsByMethod("Input.insertText")
	if len(insertCalls) != 1 || !strings.Contains(string(insertCalls[0].Params), `"hello edzet"`) {
		t.Fatalf("expected Input.insertText with literal text, got %+v", insertCalls)
	}

	// 3. Hover
	srv.ResetCalls()
	if _, err := sess.Act(ctx, ActionRequest{Action: "hover", Selector: "#submit"}); err != nil {
		t.Fatalf("hover failed: %v", err)
	}
	if len(srv.CallsByMethod("Input.dispatchMouseEvent")) != 1 {
		t.Fatalf("expected 1 mouseMoved event for hover")
	}

	// 4. Select by value and by label
	selRes, err := sess.Act(ctx, ActionRequest{Action: "select", Selector: "#country", Value: "mv"})
	if err != nil || selRes.Detail != "mv" {
		t.Fatalf("select by value failed: res=%+v err=%v", selRes, err)
	}
	selRes2, err := sess.Act(ctx, ActionRequest{Action: "select", Selector: "#country", Label: "Maldives"})
	if err != nil || selRes2.Detail != "mv" {
		t.Fatalf("select by label failed: res=%+v err=%v", selRes2, err)
	}

	// 5. Drag from ref to selector
	srv.ResetCalls()
	dragRes, err := sess.Act(ctx, ActionRequest{
		Action:     "drag",
		Ref:        inputRef,
		ToSelector: "#dropzone",
	})
	if err != nil {
		t.Fatalf("drag failed: %v", err)
	}
	if dragRes.X != 250 || dragRes.Y != 350 {
		t.Fatalf("expected drag destination (250,350), got (%v,%v)", dragRes.X, dragRes.Y)
	}
	// mouseMoved + mousePressed + 5 interpolated moves + mouseReleased = 8
	if len(srv.CallsByMethod("Input.dispatchMouseEvent")) != 8 {
		t.Fatalf("expected 8 mouse events for drag, got %d", len(srv.CallsByMethod("Input.dispatchMouseEvent")))
	}

	// 6. Press with Alt + Control + Meta + Shift modifiers (bitmask = 1+2+4+8 = 15)
	srv.ResetCalls()
	if _, err := sess.Act(ctx, ActionRequest{
		Action:    "press",
		Key:       "Enter",
		Modifiers: []string{"Alt", "Control", "Meta", "Shift"},
	}); err != nil {
		t.Fatalf("press failed: %v", err)
	}
	keyCalls := srv.CallsByMethod("Input.dispatchKeyEvent")
	if len(keyCalls) != 2 {
		t.Fatalf("expected 2 key events (down+up), got %d", len(keyCalls))
	}
	var downP struct {
		Key       string `json:"key"`
		Modifiers int    `json:"modifiers"`
	}
	_ = json.Unmarshal(keyCalls[0].Params, &downP)
	if downP.Key != "Enter" || downP.Modifiers != 15 {
		t.Fatalf("unexpected keyDown params: %+v", downP)
	}
	if _, err := sess.Act(ctx, ActionRequest{Action: "press", Key: "a", Modifiers: []string{"SuperDuper"}}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for unknown modifier, got %v", err)
	}

	// 7. Scroll (page-level and container-level)
	srv.ResetCalls()
	scrollPage, err := sess.Act(ctx, ActionRequest{Action: "scroll", DeltaX: 10, DeltaY: 450})
	if err != nil || scrollPage.X != 500 || scrollPage.Y != 400 {
		t.Fatalf("page scroll failed: res=%+v err=%v", scrollPage, err)
	}
	scrollEl, err := sess.Act(ctx, ActionRequest{Action: "scroll", Selector: "#dropzone", DeltaY: -120})
	if err != nil || scrollEl.X != 250 || scrollEl.Y != 350 {
		t.Fatalf("container scroll failed: res=%+v err=%v", scrollEl, err)
	}

	// 8. Upload via ref and selector; coordinate-only upload rejected
	srv.ResetCalls()
	if _, err := sess.Act(ctx, ActionRequest{
		Action: "upload",
		Ref:    fileRef,
		Files:  []string{"/tmp/report.pdf", "/tmp/chart.png"},
	}); err != nil {
		t.Fatalf("upload via ref failed: %v", err)
	}
	uploadCalls := srv.CallsByMethod("DOM.setFileInputFiles")
	if len(uploadCalls) != 1 || !strings.Contains(string(uploadCalls[0].Params), "/tmp/report.pdf") {
		t.Fatalf("unexpected DOM.setFileInputFiles call: %+v", uploadCalls)
	}
	if _, err := sess.Act(ctx, ActionRequest{
		Action:   "upload",
		Selector: "#file-input",
		Files:    []string{"/tmp/doc.edzet"},
	}); err != nil {
		t.Fatalf("upload via selector failed: %v", err)
	}
	if _, err := sess.Act(ctx, ActionRequest{
		Action: "upload",
		X:      floatPtr(10),
		Y:      floatPtr(10),
		Files:  []string{"/tmp/a.txt"},
	}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for coordinate-only upload, got %v", err)
	}

	// 9. Stale-ref rejection in Act after invalidation
	sess.InvalidateRefs()
	if _, err := sess.Act(ctx, ActionRequest{Action: "click", Ref: btnRef}); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef on stale ref click, got %v", err)
	}
}

func TestWaitForConditionsAndTimeout(t *testing.T) {
	srv := newMockCDPServer()
	var pollCount atomic.Int32

	srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-live"}}, nil
	})
	srv.Handle("Runtime.evaluate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		n := pollCount.Add(1)
		if n < 3 {
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"selectorOk": false,
						"textOk":     false,
						"url":        "https://edzet.com/loading",
					},
				},
			}, nil
		}
		return map[string]any{
			"result": map[string]any{
				"value": map[string]any{
					"selectorOk": true,
					"textOk":     true,
					"url":        "https://edzet.com/docs/123",
				},
			},
		}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	liveRef := sess.RefStore().Register("", "main", 77, "button", "Open")

	if err := sess.WaitFor(context.Background(), WaitRequest{
		Ref:          liveRef,
		Selector:     ".ready",
		Text:         "Loaded",
		URLContains:  "/docs/",
		URLRegex:     `/docs/\d+$`,
		Timeout:      2 * time.Second,
		PollInterval: 10 * time.Millisecond,
	}); err != nil {
		t.Fatalf("WaitFor failed: %v", err)
	}
	if pollCount.Load() < 3 {
		t.Fatalf("expected at least 3 polls before match, got %d", pollCount.Load())
	}

	// Timeout case
	pollCount.Store(0)
	if err := sess.WaitFor(context.Background(), WaitRequest{
		URLContains:  "/never-matches",
		Timeout:      45 * time.Millisecond,
		PollInterval: 10 * time.Millisecond,
	}); !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("expected ErrWaitTimeout, got: %v", err)
	}

	// Stale ref fails fast without waiting for timeout
	sess.InvalidateRefs()
	start := time.Now()
	if err := sess.WaitFor(context.Background(), WaitRequest{
		Ref:     liveRef,
		Timeout: 5 * time.Second,
	}); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef, got: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("WaitFor on stale ref should fail fast")
	}

	// Invalid regex fails fast
	if err := sess.WaitFor(context.Background(), WaitRequest{URLRegex: "[invalid"}); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for bad regex, got: %v", err)
	}
}

func TestEvaluateCapAndExceptions(t *testing.T) {
	srv := newMockCDPServer()
	srv.Handle("Runtime.evaluate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Expression    string `json:"expression"`
			ReturnByValue bool   `json:"returnByValue"`
			AwaitPromise  bool   `json:"awaitPromise"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if !p.ReturnByValue {
			t.Errorf("expected returnByValue=true")
		}
		switch p.Expression {
		case "1 + 1":
			return map[string]any{
				"result": map[string]any{"type": "number", "value": 2},
			}, nil
		case "big()":
			return map[string]any{
				"result": map[string]any{"type": "string", "value": strings.Repeat("a", MaxEvaluateReturnBytes+10)},
			}, nil
		case "throw new Error('bad')":
			return map[string]any{
				"exceptionDetails": map[string]any{
					"text":      "Uncaught",
					"exception": map[string]any{"description": "Error: bad"},
				},
			}, nil
		default:
			return map[string]any{
				"result": map[string]any{"type": "boolean", "value": p.AwaitPromise},
			}, nil
		}
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	res, err := sess.Evaluate(context.Background(), "1 + 1", false)
	if err != nil || string(res.Value) != "2" || res.Type != "number" {
		t.Fatalf("Evaluate(1+1) failed: res=%+v err=%v", res, err)
	}

	resAsync, err := sess.Evaluate(context.Background(), "Promise.resolve(true)", true)
	if err != nil || string(resAsync.Value) != "true" {
		t.Fatalf("Evaluate(awaitPromise=true) failed: res=%+v err=%v", resAsync, err)
	}

	if _, err := sess.Evaluate(context.Background(), "big()", false); !errors.Is(err, ErrEvalOutputTooLarge) {
		t.Fatalf("expected ErrEvalOutputTooLarge for >64KB return, got: %v", err)
	}

	if _, err := sess.Evaluate(context.Background(), "throw new Error('bad')", false); err == nil || !strings.Contains(err.Error(), "Error: bad") {
		t.Fatalf("expected exception error, got: %v", err)
	}
}

func TestResizePresetsAndSetAppearance(t *testing.T) {
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	ctx := context.Background()

	// 1. Fill mode clears override
	if err := sess.Resize(ctx, ResizeRequest{Mode: "fill"}); err != nil {
		t.Fatalf("Resize(fill) failed: %v", err)
	}
	if len(srv.CallsByMethod("Emulation.clearDeviceMetricsOverride")) != 1 {
		t.Fatalf("expected Emulation.clearDeviceMetricsOverride call")
	}

	// 2. Freeform mode
	srv.ResetCalls()
	if err := sess.Resize(ctx, ResizeRequest{Mode: "freeform", Width: 1024, Height: 768, Scale: 2}); err != nil {
		t.Fatalf("Resize(freeform) failed: %v", err)
	}
	calls := srv.CallsByMethod("Emulation.setDeviceMetricsOverride")
	if len(calls) != 1 {
		t.Fatalf("expected 1 setDeviceMetricsOverride call, got %d", len(calls))
	}
	var freeP struct {
		Width  int     `json:"width"`
		Height int     `json:"height"`
		Scale  float64 `json:"deviceScaleFactor"`
		Mobile bool    `json:"mobile"`
	}
	_ = json.Unmarshal(calls[0].Params, &freeP)
	if freeP.Width != 1024 || freeP.Height != 768 || freeP.Scale != 2 || freeP.Mobile {
		t.Fatalf("unexpected freeform metrics: %+v", freeP)
	}

	// 3. Preset mode in portrait and landscape
	srv.ResetCalls()
	if err := sess.Resize(ctx, ResizeRequest{Mode: "preset", Preset: "iphone-15", Orientation: "portrait"}); err != nil {
		t.Fatalf("Resize(preset portrait) failed: %v", err)
	}
	if err := sess.Resize(ctx, ResizeRequest{Mode: "preset", Preset: "iphone-15", Orientation: "landscape"}); err != nil {
		t.Fatalf("Resize(preset landscape) failed: %v", err)
	}
	calls = srv.CallsByMethod("Emulation.setDeviceMetricsOverride")
	if len(calls) != 2 {
		t.Fatalf("expected 2 preset calls, got %d", len(calls))
	}
	var portP, landP struct {
		Width             int  `json:"width"`
		Height            int  `json:"height"`
		Mobile            bool `json:"mobile"`
		ScreenOrientation struct {
			Type  string `json:"type"`
			Angle int    `json:"angle"`
		} `json:"screenOrientation"`
	}
	_ = json.Unmarshal(calls[0].Params, &portP)
	_ = json.Unmarshal(calls[1].Params, &landP)
	if portP.Width != 390 || portP.Height != 844 || !portP.Mobile || portP.ScreenOrientation.Type != "portraitPrimary" {
		t.Fatalf("unexpected portrait metrics: %+v", portP)
	}
	if landP.Width != 844 || landP.Height != 390 || !landP.Mobile || landP.ScreenOrientation.Type != "landscapePrimary" || landP.ScreenOrientation.Angle != 90 {
		t.Fatalf("unexpected landscape metrics: %+v", landP)
	}

	// Unknown preset rejected
	if err := sess.Resize(ctx, ResizeRequest{Mode: "preset", Preset: "nokia-3310"}); !errors.Is(err, ErrUnknownPreset) {
		t.Fatalf("expected ErrUnknownPreset, got: %v", err)
	}

	// 4. SetAppearance: light, dark, system, invalid
	srv.ResetCalls()
	for _, scheme := range []string{"light", "dark", "system"} {
		if err := sess.SetAppearance(ctx, scheme); err != nil {
			t.Fatalf("SetAppearance(%q) failed: %v", scheme, err)
		}
	}
	mediaCalls := srv.CallsByMethod("Emulation.setEmulatedMedia")
	if len(mediaCalls) != 3 {
		t.Fatalf("expected 3 setEmulatedMedia calls, got %d", len(mediaCalls))
	}
	if !strings.Contains(string(mediaCalls[0].Params), `"light"`) ||
		!strings.Contains(string(mediaCalls[1].Params), `"dark"`) ||
		!strings.Contains(string(mediaCalls[2].Params), `"features":[]`) {
		t.Fatalf("unexpected setEmulatedMedia params: [0]=%s [1]=%s [2]=%s",
			mediaCalls[0].Params, mediaCalls[1].Params, mediaCalls[2].Params)
	}
	if err := sess.SetAppearance(ctx, "sepia"); !errors.Is(err, ErrInvalidAction) {
		t.Fatalf("expected ErrInvalidAction for unknown appearance, got: %v", err)
	}
}

func TestResizeMobileUserAgentAndTouchEmulation(t *testing.T) {
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithChromiumVersion("156.0.8078.149"))
	defer sess.Close()

	ctx := context.Background()

	// 1. Mobile preset enables touch emulation and sets a realistic mobile Chrome UA + metadata.
	if err := sess.Resize(ctx, ResizeRequest{Mode: "preset", Preset: "mobile"}); err != nil {
		t.Fatalf("Resize(mobile) failed: %v", err)
	}
	metricCalls := srv.CallsByMethod("Emulation.setDeviceMetricsOverride")
	if len(metricCalls) != 1 {
		t.Fatalf("expected 1 setDeviceMetricsOverride call, got %d", len(metricCalls))
	}
	var mParams struct {
		Width        int  `json:"width"`
		Height       int  `json:"height"`
		ScreenWidth  int  `json:"screenWidth"`
		ScreenHeight int  `json:"screenHeight"`
		Mobile       bool `json:"mobile"`
	}
	_ = json.Unmarshal(metricCalls[0].Params, &mParams)
	if mParams.Width != 390 || mParams.Height != 844 || mParams.ScreenWidth != 390 || mParams.ScreenHeight != 844 || !mParams.Mobile {
		t.Fatalf("unexpected mobile device metrics: %+v", mParams)
	}

	touchCalls := srv.CallsByMethod("Emulation.setTouchEmulationEnabled")
	if len(touchCalls) != 1 {
		t.Fatalf("expected 1 setTouchEmulationEnabled call, got %d", len(touchCalls))
	}
	var tParams struct {
		Enabled        bool `json:"enabled"`
		MaxTouchPoints int  `json:"maxTouchPoints"`
	}
	_ = json.Unmarshal(touchCalls[0].Params, &tParams)
	if !tParams.Enabled || tParams.MaxTouchPoints != 5 {
		t.Fatalf("expected touch emulation enabled with 5 touch points, got %+v", tParams)
	}

	uaCalls := srv.CallsByMethod("Emulation.setUserAgentOverride")
	if len(uaCalls) != 1 {
		t.Fatalf("expected 1 setUserAgentOverride call, got %d", len(uaCalls))
	}
	var uaParams struct {
		UserAgent         string `json:"userAgent"`
		Platform          string `json:"platform"`
		UserAgentMetadata struct {
			Platform string `json:"platform"`
			Mobile   bool   `json:"mobile"`
		} `json:"userAgentMetadata"`
	}
	_ = json.Unmarshal(uaCalls[0].Params, &uaParams)
	if !strings.Contains(uaParams.UserAgent, "Mobile Safari/537.36") ||
		!strings.Contains(uaParams.UserAgent, "Chrome/156.0.0.0") ||
		strings.Contains(uaParams.UserAgent, "Headless") ||
		strings.Contains(uaParams.UserAgent, "Edzet") {
		t.Fatalf("unexpected mobile User-Agent: %q", uaParams.UserAgent)
	}
	if uaParams.Platform != "Android" || !uaParams.UserAgentMetadata.Mobile {
		t.Fatalf("unexpected mobile UA metadata: %+v", uaParams)
	}

	// 2. Desktop preset (mobile: false) clears touch emulation and User-Agent override.
	srv.ResetCalls()
	if err := sess.Resize(ctx, ResizeRequest{Mode: "preset", Preset: "desktop"}); err != nil {
		t.Fatalf("Resize(desktop) failed: %v", err)
	}
	touchCalls = srv.CallsByMethod("Emulation.setTouchEmulationEnabled")
	uaCalls = srv.CallsByMethod("Emulation.setUserAgentOverride")
	if len(touchCalls) != 1 || len(uaCalls) != 1 {
		t.Fatalf("expected desktop preset to clear touch and UA override, touch=%d ua=%d", len(touchCalls), len(uaCalls))
	}
	_ = json.Unmarshal(touchCalls[0].Params, &tParams)
	_ = json.Unmarshal(uaCalls[0].Params, &uaParams)
	if tParams.Enabled || uaParams.UserAgent != "" {
		t.Fatalf("expected desktop preset to disable touch & clear UA, touch=%+v ua=%q", tParams, uaParams.UserAgent)
	}

	// 3. Fill (responsive) clears metrics, touch emulation, and User-Agent override.
	srv.ResetCalls()
	if err := sess.Resize(ctx, ResizeRequest{Mode: "fill"}); err != nil {
		t.Fatalf("Resize(fill) failed: %v", err)
	}
	if len(srv.CallsByMethod("Emulation.clearDeviceMetricsOverride")) != 1 {
		t.Fatalf("expected Emulation.clearDeviceMetricsOverride on fill")
	}
	touchCalls = srv.CallsByMethod("Emulation.setTouchEmulationEnabled")
	uaCalls = srv.CallsByMethod("Emulation.setUserAgentOverride")
	if len(touchCalls) != 1 || len(uaCalls) != 1 {
		t.Fatalf("expected fill to clear touch and UA override, touch=%d ua=%d", len(touchCalls), len(uaCalls))
	}
	_ = json.Unmarshal(touchCalls[0].Params, &tParams)
	_ = json.Unmarshal(uaCalls[0].Params, &uaParams)
	if tParams.Enabled || uaParams.UserAgent != "" {
		t.Fatalf("expected fill to disable touch & clear UA, touch=%+v ua=%q", tParams, uaParams.UserAgent)
	}
}

func TestDetectPDFPage(t *testing.T) {
	t.Parallel()

	// 1. Direct PDF document via document.contentType === application/pdf.
	isPDF, target := detectPDFPage(pageMetadata{
		URL:         "https://arxiv.org/pdf/2301.00001",
		ContentType: "application/pdf; charset=binary",
		HasPDFEmbed: true,
		PDFSrc:      "",
	}, nil)
	if !isPDF || target != "https://arxiv.org/pdf/2301.00001" {
		t.Fatalf("contentType detection = (%v, %q)", isPDF, target)
	}

	// 2. HTML wrapper embedding a PDF via <embed type="application/pdf"> with little DOM text.
	isPDF, target = detectPDFPage(pageMetadata{
		URL:         "https://journal.example/viewer",
		ContentType: "text/html",
		HasPDFEmbed: true,
		PDFSrc:      "https://cdn.journal.example/files/article-42.pdf",
		Text:        "Download",
	}, nil)
	if !isPDF || target != "https://cdn.journal.example/files/article-42.pdf" {
		t.Fatalf("embed detection = (%v, %q)", isPDF, target)
	}

	// 3. Chromium PDF viewer extension child iframe with little DOM text.
	isPDF, target = detectPDFPage(pageMetadata{
		URL:         "https://example.org/doc?id=7",
		ContentType: "text/html",
		Text:        "",
	}, []FrameSessionInfo{{URL: pdfViewerExtensionPrefix + "/index.html"}})
	if !isPDF || target != "https://example.org/doc?id=7" {
		t.Fatalf("extension child detection = (%v, %q)", isPDF, target)
	}

	// 4. URL ending in .pdf with empty DOM text.
	isPDF, target = detectPDFPage(pageMetadata{
		URL:  "https://example.org/files/report.PDF?download=1",
		Text: "   ",
	}, nil)
	if !isPDF || target != "https://example.org/files/report.PDF?download=1" {
		t.Fatalf(".pdf URL detection = (%v, %q)", isPDF, target)
	}

	// 5. Regular HTML page with substantive DOM text is not treated as a PDF.
	isPDF, target = detectPDFPage(pageMetadata{
		URL:         "https://example.org/about.pdf",
		ContentType: "text/html",
		Text:        "This is a regular HTML page describing a PDF.",
	}, nil)
	if isPDF || target != "" {
		t.Fatalf("regular HTML page falsely flagged as PDF: (%v, %q)", isPDF, target)
	}
}

func TestPressEditingCommandsAndKeyChords(t *testing.T) {
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithRefNamespace("k"))
	defer sess.Close()

	ctx := context.Background()

	type keyEventParams struct {
		Type      string   `json:"type"`
		Key       string   `json:"key"`
		Code      string   `json:"code"`
		Modifiers int      `json:"modifiers"`
		Commands  []string `json:"commands"`
	}

	metaCases := []struct {
		name     string
		key      string
		mods     []string
		wantKey  string
		wantCode string
		wantMask int
		wantCmds []string
	}{
		{name: "Meta+v chord", key: "Meta+v", wantKey: "v", wantCode: "KeyV", wantMask: 4, wantCmds: []string{"paste"}},
		{name: "Cmd+v chord", key: "Cmd+v", wantKey: "v", wantCode: "KeyV", wantMask: 4, wantCmds: []string{"paste"}},
		{name: "Command+v chord", key: "Command+v", wantKey: "v", wantCode: "KeyV", wantMask: 4, wantCmds: []string{"paste"}},
		{name: "Meta+v split modifiers", key: "v", mods: []string{"Meta"}, wantKey: "v", wantCode: "KeyV", wantMask: 4, wantCmds: []string{"paste"}},
		{name: "Meta+c chord", key: "Meta+c", wantKey: "c", wantCode: "KeyC", wantMask: 4, wantCmds: []string{"copy"}},
		{name: "Meta+x chord", key: "Meta+x", wantKey: "x", wantCode: "KeyX", wantMask: 4, wantCmds: []string{"cut"}},
		{name: "Meta+a chord", key: "Meta+a", wantKey: "a", wantCode: "KeyA", wantMask: 4, wantCmds: []string{"selectAll"}},
		{name: "Meta+z chord", key: "Meta+z", wantKey: "z", wantCode: "KeyZ", wantMask: 4, wantCmds: []string{"undo"}},
		{name: "Meta+Shift+z chord", key: "Meta+Shift+z", wantKey: "z", wantCode: "KeyZ", wantMask: 12, wantCmds: []string{"redo"}},
		{name: "Shift+Enter chord", key: "Shift+Enter", wantKey: "Enter", wantCode: "Enter", wantMask: 8, wantCmds: nil},
		{name: "literal plus key", key: "+", wantKey: "+", wantCode: "", wantMask: 0, wantCmds: nil},
		{name: "Ctrl++ chord", key: "Ctrl++", wantKey: "+", wantCode: "", wantMask: 2, wantCmds: nil},
		{name: "merged chord and modifiers", key: "Shift+z", mods: []string{"Meta"}, wantKey: "z", wantCode: "KeyZ", wantMask: 12, wantCmds: []string{"redo"}},
	}

	for _, tc := range metaCases {
		t.Run(tc.name, func(t *testing.T) {
			srv.ResetCalls()
			if _, err := sess.Act(ctx, ActionRequest{
				Action:    "press",
				Key:       tc.key,
				Modifiers: tc.mods,
			}); err != nil {
				t.Fatalf("Act(press %q, %v) failed: %v", tc.key, tc.mods, err)
			}
			calls := srv.CallsByMethod("Input.dispatchKeyEvent")
			if len(calls) != 2 {
				t.Fatalf("expected 2 key events, got %d", len(calls))
			}
			var down, up keyEventParams
			_ = json.Unmarshal(calls[0].Params, &down)
			_ = json.Unmarshal(calls[1].Params, &up)

			if down.Key != tc.wantKey || down.Code != tc.wantCode || down.Modifiers != tc.wantMask {
				t.Fatalf("down event mismatch: got %+v, want key=%q code=%q mod=%d", down, tc.wantKey, tc.wantCode, tc.wantMask)
			}
			if len(down.Commands) != len(tc.wantCmds) || (len(tc.wantCmds) > 0 && down.Commands[0] != tc.wantCmds[0]) {
				t.Fatalf("down commands mismatch: got %v, want %v", down.Commands, tc.wantCmds)
			}
			if len(up.Commands) != 0 {
				t.Fatalf("expected no commands on keyUp, got %v", up.Commands)
			}
		})
	}

	// Verify OS-specific editing command mapping directly for both darwin and non-darwin.
	if cmds := editingCommandsForKey(resolveKeySpec("v"), 2, false); len(cmds) != 1 || cmds[0] != "paste" {
		t.Fatalf("non-darwin Control+v commands = %v, want [paste]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("c"), 2, false); len(cmds) != 1 || cmds[0] != "copy" {
		t.Fatalf("non-darwin Control+c commands = %v, want [copy]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("x"), 2, false); len(cmds) != 1 || cmds[0] != "cut" {
		t.Fatalf("non-darwin Control+x commands = %v, want [cut]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("a"), 2, false); len(cmds) != 1 || cmds[0] != "selectAll" {
		t.Fatalf("non-darwin Control+a commands = %v, want [selectAll]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("z"), 2, false); len(cmds) != 1 || cmds[0] != "undo" {
		t.Fatalf("non-darwin Control+z commands = %v, want [undo]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("z"), 2|8, false); len(cmds) != 1 || cmds[0] != "redo" {
		t.Fatalf("non-darwin Control+Shift+z commands = %v, want [redo]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("y"), 2, false); len(cmds) != 1 || cmds[0] != "redo" {
		t.Fatalf("non-darwin Control+y commands = %v, want [redo]", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("v"), 2, true); len(cmds) != 0 {
		t.Fatalf("darwin Control+v should not emit paste commands, got %v", cmds)
	}
	if cmds := editingCommandsForKey(resolveKeySpec("v"), 4|1, true); len(cmds) != 0 {
		t.Fatalf("Meta+Alt+v should not emit paste commands, got %v", cmds)
	}
}

func TestClickBelowTheFoldScrollIntoViewAndFallbackRecovery(t *testing.T) {
	t.Run("recovers when DOM.scrollIntoViewIfNeeded and DOM.getBoxModel fail", func(t *testing.T) {
		srv := newMockCDPServer()
		srv.Handle("DOM.scrollIntoViewIfNeeded", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return nil, &ProtocolError{Code: -32000, Message: "Node does not have a layout object"}
		})
		srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{"object": map[string]any{"objectId": "obj-copy-btn"}}, nil
		})
		srv.Handle("DOM.getBoxModel", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return nil, &ProtocolError{Code: -32000, Message: "Could not compute box model."}
		})
		srv.Handle("DOM.getContentQuads", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return nil, &ProtocolError{Code: -32000, Message: "Could not compute content quads."}
		})
		srv.Handle("Runtime.callFunctionOn", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{"ok": true, "x": 190.0, "y": 310.0},
				},
			}, nil
		})

		client := srv.attachChannel(t)
		sess := NewPageSession(client, "", WithRefNamespace("sp"))
		defer sess.Close()

		copyRef := sess.RefStore().Register("", "main", 777, "button", "Copy username")
		res, err := sess.Act(context.Background(), ActionRequest{Action: "click", Ref: copyRef})
		if err != nil {
			t.Fatalf("below-the-fold click fallback failed: %v", err)
		}
		if res.X != 190 || res.Y != 310 {
			t.Fatalf("expected JS scroll+rect fallback coordinates (190,310), got (%v,%v)", res.X, res.Y)
		}
		if len(srv.CallsByMethod("Runtime.callFunctionOn")) != 1 {
			t.Fatalf("expected 1 JS scroll+rect fallback call, got %d", len(srv.CallsByMethod("Runtime.callFunctionOn")))
		}
	})

	t.Run("re-centers off-viewport box model in 380x600 side panel", func(t *testing.T) {
		srv := newMockCDPServer()
		srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{"object": map[string]any{"objectId": "obj-offscreen"}}, nil
		})
		srv.Handle("DOM.getBoxModel", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			// Below the 600px fold at y=850..890
			return map[string]any{
				"model": map[string]any{
					"content": []float64{20, 850, 220, 850, 220, 890, 20, 890},
				},
			}, nil
		})
		srv.Handle("Page.getLayoutMetrics", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{
				"cssVisualViewport": map[string]any{"clientWidth": 380, "clientHeight": 600},
			}, nil
		})
		srv.Handle("Runtime.callFunctionOn", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{"ok": true, "x": 120.0, "y": 300.0},
				},
			}, nil
		})

		client := srv.attachChannel(t)
		sess := NewPageSession(client, "", WithRefNamespace("sp"))
		defer sess.Close()

		copyRef := sess.RefStore().Register("", "main", 778, "button", "Copy username")
		res, err := sess.Act(context.Background(), ActionRequest{Action: "click", Ref: copyRef})
		if err != nil {
			t.Fatalf("off-viewport click recovery failed: %v", err)
		}
		if res.X != 120 || res.Y != 300 {
			t.Fatalf("expected re-centered viewport point (120,300), got (%v,%v)", res.X, res.Y)
		}
	})

	t.Run("falls back to DOM.getContentQuads when DOM.getBoxModel fails", func(t *testing.T) {
		srv := newMockCDPServer()
		srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{"object": map[string]any{"objectId": "obj-quads"}}, nil
		})
		srv.Handle("DOM.getBoxModel", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return nil, &ProtocolError{Code: -32000, Message: "Could not compute box model."}
		})
		srv.Handle("DOM.getContentQuads", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
			return map[string]any{
				"quads": [][]float64{{10, 20, 110, 20, 110, 60, 10, 60}},
			}, nil
		})

		client := srv.attachChannel(t)
		sess := NewPageSession(client, "", WithRefNamespace("sp"))
		defer sess.Close()

		btnRef := sess.RefStore().Register("", "main", 779, "button", "Copy")
		res, err := sess.Act(context.Background(), ActionRequest{Action: "click", Ref: btnRef})
		if err != nil {
			t.Fatalf("getContentQuads fallback failed: %v", err)
		}
		if res.X != 60 || res.Y != 40 {
			t.Fatalf("expected quad center (60,40), got (%v,%v)", res.X, res.Y)
		}
	})
}

func TestSnapshotExposesReadonlyTextInputAndFillAction(t *testing.T) {
	srv := newMockCDPServer()
	srv.Handle("Accessibility.getFullAXTree", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"nodes": []map[string]any{
				{
					"nodeId":   "1",
					"role":     map[string]any{"type": "role", "value": "RootWebArea"},
					"name":     map[string]any{"type": "computedString", "value": "Extension Panel"},
					"childIds": []string{"2"},
				},
				{
					"nodeId":           "2",
					"role":             map[string]any{"type": "role", "value": "textbox"},
					"name":             map[string]any{"type": "computedString", "value": "Username"},
					"value":            map[string]any{"type": "string", "value": "stored-user@example.com"},
					"backendDOMNodeId": 88,
					"properties": []map[string]any{
						{"name": "readonly", "value": map[string]any{"type": "boolean", "value": true}},
						{"name": "focusable", "value": map[string]any{"type": "boolean", "value": true}},
					},
				},
			},
		}, nil
	})
	srv.Handle("Runtime.evaluate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"result": map[string]any{
				"value": map[string]any{"url": "chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/sidepanel.html", "title": "Ingest Dev", "width": 380, "height": 600, "dpr": 1.0, "text": "Username"},
			},
		}, nil
	})
	srv.Handle("DOM.resolveNode", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"object": map[string]any{"objectId": "obj-email"}}, nil
	})
	srv.Handle("DOM.getBoxModel", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"model": map[string]any{"content": []float64{10, 10, 210, 10, 210, 40, 10, 40}},
		}, nil
	})
	srv.Handle("Runtime.callFunctionOn", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{"result": map[string]any{"type": "undefined"}}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithRefNamespace("ext"))
	defer sess.Close()

	snap, err := sess.Snapshot(context.Background(), SnapshotOptions{})
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if !strings.Contains(snap.TreeText, `textbox "Username" value="stored-user@example.com"`) {
		t.Fatalf("expected readonly textbox value in snapshot TreeText:\n%s", snap.TreeText)
	}

	// Verify fill clears and inserts text using Value fallback cleanly.
	emailRef := sess.RefStore().Register("", "main", 89, "textbox", "Email")
	srv.ResetCalls()
	if _, err := sess.Act(context.Background(), ActionRequest{
		Action: "fill",
		Ref:    emailRef,
		Value:  "stored-user@example.com",
	}); err != nil {
		t.Fatalf("fill action failed: %v", err)
	}
	if len(srv.CallsByMethod("Runtime.callFunctionOn")) != 1 {
		t.Fatalf("expected fill to clear existing value")
	}
	inserts := srv.CallsByMethod("Input.insertText")
	if len(inserts) != 1 || !strings.Contains(string(inserts[0].Params), `"stored-user@example.com"`) {
		t.Fatalf("expected Input.insertText with filled value, got %+v", inserts)
	}
}
