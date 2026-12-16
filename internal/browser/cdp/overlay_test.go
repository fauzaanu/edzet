package cdp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"edzet/internal/browser/annotations"
)

func TestPageSessionOverlayEnsureAndCommands(t *testing.T) {
	ctx := context.Background()
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	if err := sess.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	srv.ResetCalls()

	// First EnsureOverlay registers binding + new-document script + evaluates live script.
	if err := sess.EnsureOverlay(ctx); err != nil {
		t.Fatalf("EnsureOverlay 1: %v", err)
	}
	if got := len(srv.CallsByMethod("Runtime.addBinding")); got != 1 {
		t.Fatalf("Runtime.addBinding count = %d, want 1", got)
	}
	if got := len(srv.CallsByMethod("Page.addScriptToEvaluateOnNewDocument")); got != 1 {
		t.Fatalf("Page.addScriptToEvaluateOnNewDocument count = %d, want 1", got)
	}
	if got := len(srv.CallsByMethod("Runtime.evaluate")); got != 1 {
		t.Fatalf("Runtime.evaluate count = %d, want 1", got)
	}

	var addBindingParams struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(srv.CallsByMethod("Runtime.addBinding")[0].Params, &addBindingParams)
	if addBindingParams.Name != annotations.BindingName {
		t.Fatalf("Runtime.addBinding name = %q, want %q", addBindingParams.Name, annotations.BindingName)
	}

	// Second EnsureOverlay is idempotent: does not re-register addBinding or addScriptToEvaluateOnNewDocument.
	if err := sess.EnsureOverlay(ctx); err != nil {
		t.Fatalf("EnsureOverlay 2: %v", err)
	}
	if got := len(srv.CallsByMethod("Runtime.addBinding")); got != 1 {
		t.Fatalf("Runtime.addBinding re-registered: %d", got)
	}
	if got := len(srv.CallsByMethod("Page.addScriptToEvaluateOnNewDocument")); got != 1 {
		t.Fatalf("Page.addScriptToEvaluateOnNewDocument re-registered: %d", got)
	}

	// Overlay commands evaluate the expected JS expressions.
	srv.ResetCalls()
	if err := sess.SyncAnnotations(ctx, []annotations.OverlayAnnotation{
		{ID: "c1", Node: "n1", Selector: "#hero", Body: "Check headline", Color: "blue"},
	}, true, "n1"); err != nil {
		t.Fatalf("SyncAnnotations: %v", err)
	}
	if err := sess.StartPinMode(ctx, "c1"); err != nil {
		t.Fatalf("StartPinMode: %v", err)
	}
	if err := sess.CancelPinMode(ctx); err != nil {
		t.Fatalf("CancelPinMode: %v", err)
	}
	if err := sess.AddNoteAtPoint(ctx, 140.5, 280.25); err != nil {
		t.Fatalf("AddNoteAtPoint: %v", err)
	}
	if err := sess.FocusAnnotation(ctx, "c1"); err != nil {
		t.Fatalf("FocusAnnotation: %v", err)
	}
	if err := sess.SetPinsVisible(ctx, false); err != nil {
		t.Fatalf("SetPinsVisible: %v", err)
	}
	if err := sess.SyncCosmeticCSS(ctx, ".ad-banner { display: none !important; }"); err != nil {
		t.Fatalf("SyncCosmeticCSS: %v", err)
	}

	evals := srv.CallsByMethod("Runtime.evaluate")
	var exprs []string
	for _, c := range evals {
		var p struct {
			Expression string `json:"expression"`
		}
		_ = json.Unmarshal(c.Params, &p)
		exprs = append(exprs, p.Expression)
	}
	joined := strings.Join(exprs, "\n")
	for _, want := range []string{
		"setAnnotations(",
		`startPinMode("c1")`,
		"cancelPinMode()",
		"addNoteAtPoint(140.5, 280.25)",
		`focusAnnotation("c1")`,
		"setPinsVisible(false)",
		"setCosmeticCSS(",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected Runtime.evaluate calls to include %q", want)
		}
	}
}

func TestPageSessionBindingCalledDeliversAnnotationEvents(t *testing.T) {
	ctx := context.Background()
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	if err := sess.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}

	received := make(chan annotations.OverlayEvent, 4)
	unsub := sess.OnAnnotationEvent(func(ev annotations.OverlayEvent) {
		received <- ev
	})
	defer unsub()

	// Emit a valid create event over Runtime.bindingCalled.
	if err := srv.EmitEvent("", "Runtime.bindingCalled", map[string]any{
		"name":    annotations.BindingName,
		"payload": `{"type":"create","annotation":{"id":"c1","node":"n1","selector":"h1","body":"Nice title","color":"green","pageLevel":false,"unanchored":false}}`,
	}); err != nil {
		t.Fatalf("EmitEvent create: %v", err)
	}

	// Unrelated binding name and malformed payloads are ignored cleanly.
	_ = srv.EmitEvent("", "Runtime.bindingCalled", map[string]any{
		"name":    "__otherBinding",
		"payload": `{"type":"ready"}`,
	})
	_ = srv.EmitEvent("", "Runtime.bindingCalled", map[string]any{
		"name":    annotations.BindingName,
		"payload": `not-json`,
	})
	_ = srv.EmitEvent("", "Runtime.bindingCalled", map[string]any{
		"name":    annotations.BindingName,
		"payload": `{"type":"ready"}`,
	})

	select {
	case ev := <-received:
		if ev.Type != annotations.EventCreate || ev.Annotation == nil || ev.Annotation.ID != "c1" || ev.Annotation.Body != "Nice title" {
			t.Fatalf("unexpected create event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for create overlay event")
	}

	select {
	case ev := <-received:
		if ev.Type != annotations.EventReady {
			t.Fatalf("unexpected second event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ready overlay event")
	}
}

func TestPageSessionCaptureViewportPreview(t *testing.T) {
	ctx := context.Background()
	srv := newMockCDPServer()
	srv.Handle("Page.captureScreenshot", func(_ context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Format  string `json:"format"`
			Quality int    `json:"quality"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if p.Format != "jpeg" || p.Quality != 75 {
			t.Errorf("unexpected captureScreenshot params: %+v", p)
		}
		return map[string]any{"data": "/9j/4AAQSkZJRg=="}, nil
	})
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	dataURL, err := sess.CaptureViewportPreview(ctx)
	if err != nil {
		t.Fatalf("CaptureViewportPreview: %v", err)
	}
	want := "data:image/jpeg;base64,/9j/4AAQSkZJRg=="
	if dataURL != want {
		t.Fatalf("CaptureViewportPreview = %q, want %q", dataURL, want)
	}
}

func TestPageSessionGetCookies(t *testing.T) {
	ctx := context.Background()
	srv := newMockCDPServer()
	srv.Handle("Network.getCookies", func(_ context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			URLs []string `json:"urls"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if len(p.URLs) != 1 || p.URLs[0] != "https://example.com/asset.pdf" {
			t.Errorf("unexpected Network.getCookies params: %+v", p)
		}
		return map[string]any{
			"cookies": []map[string]any{
				{"name": "sid", "value": "abc123", "domain": "example.com", "path": "/", "secure": true, "httpOnly": true},
			},
		}, nil
	})
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	cookies, err := sess.GetCookies(ctx, "https://example.com/asset.pdf")
	if err != nil {
		t.Fatalf("GetCookies: %v", err)
	}
	if len(cookies) != 1 || cookies[0].Name != "sid" || cookies[0].Value != "abc123" || !cookies[0].HTTPOnly {
		t.Fatalf("unexpected cookies: %+v", cookies)
	}
}
