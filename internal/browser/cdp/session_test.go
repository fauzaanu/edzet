package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition: %s", msg)
}

func TestPageSessionInitAndNavigationReadiness(t *testing.T) {
	srv := newMockCDPServer()
	srv.Handle("Page.getFrameTree", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		return map[string]any{
			"frameTree": map[string]any{
				"frame": map[string]any{"id": "main-frame", "url": "about:blank"},
			},
		}, nil
	})
	srv.Handle("Page.navigate", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(call.Params, &p)
		if strings.Contains(p.URL, "fail") {
			return map[string]any{"errorText": "net::ERR_NAME_NOT_RESOLVED"}, nil
		}
		if strings.Contains(p.URL, "load-page") {
			go func() {
				time.Sleep(15 * time.Millisecond)
				_ = srv.EmitEvent("", "Page.loadEventFired", map[string]any{"timestamp": 1.0})
			}()
		}
		if strings.Contains(p.URL, "dcl-page") {
			go func() {
				time.Sleep(15 * time.Millisecond)
				_ = srv.EmitEvent("", "Page.domContentLoadedEventFired", map[string]any{"timestamp": 1.0})
			}()
		}
		return map[string]any{"frameId": "main-frame", "loaderId": "loader-1"}, nil
	})

	client, _ := srv.attachWebSocket(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	if err := sess.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	required := []string{
		"Page.enable",
		"Runtime.enable",
		"DOM.enable",
		"Accessibility.enable",
		"Network.enable",
		"Target.setAutoAttach",
	}
	for _, method := range required {
		calls := srv.CallsByMethod(method)
		if len(calls) == 0 {
			t.Fatalf("expected Init to call %s", method)
		}
		if method == "Target.setAutoAttach" {
			var p struct {
				AutoAttach bool `json:"autoAttach"`
				Flatten    bool `json:"flatten"`
			}
			_ = json.Unmarshal(calls[0].Params, &p)
			if !p.AutoAttach || !p.Flatten {
				t.Fatalf("Target.setAutoAttach expected autoAttach=true flatten=true, got %+v", p)
			}
		}
	}

	// Readiness: load
	res, err := sess.Navigate(context.Background(), "https://example.com/load-page", ReadinessLoad, 2*time.Second)
	if err != nil {
		t.Fatalf("Navigate(load) failed: %v", err)
	}
	if res.FrameID != "main-frame" || res.URL != "https://example.com/load-page" {
		t.Fatalf("unexpected NavigateResult: %+v", res)
	}

	// Readiness: domContentLoaded
	if _, err := sess.Navigate(context.Background(), "https://example.com/dcl-page", ReadinessDOMContentLoaded, 2*time.Second); err != nil {
		t.Fatalf("Navigate(domContentLoaded) failed: %v", err)
	}

	// Readiness: none (no event fired, returns immediately)
	if _, err := sess.Navigate(context.Background(), "https://example.com/instant", ReadinessNone, 2*time.Second); err != nil {
		t.Fatalf("Navigate(none) failed: %v", err)
	}

	// Readiness: timeout waiting for load event
	if _, err := sess.Navigate(context.Background(), "https://example.com/never-loads", ReadinessLoad, 50*time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded on stalled load, got: %v", err)
	}

	// Navigation errorText
	if _, err := sess.Navigate(context.Background(), "https://fail.invalid/", ReadinessNone, time.Second); err == nil || !strings.Contains(err.Error(), "ERR_NAME_NOT_RESOLVED") {
		t.Fatalf("expected navigation errorText failure, got: %v", err)
	}

	// Invalid readiness
	if _, err := sess.Navigate(context.Background(), "https://example.com", Readiness("bogus"), time.Second); !errors.Is(err, ErrInvalidReadiness) {
		t.Fatalf("expected ErrInvalidReadiness, got: %v", err)
	}
}

func TestPageSessionMultiFrameTrackerAndRefInvalidation(t *testing.T) {
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "", WithRefNamespace("tab1"))
	defer sess.Close()

	if err := sess.Init(context.Background()); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Register a ref in generation 1
	ref1 := sess.RefStore().Register("", "main-frame", 101, "button", "Save")
	if ref1 != "aria-ref=tab1-1-1" {
		t.Fatalf("unexpected initial ref: %s", ref1)
	}

	// Attach a child iframe session
	_ = srv.EmitEvent("", "Target.attachedToTarget", map[string]any{
		"sessionId": "iframe-sess-1",
		"targetInfo": map[string]any{
			"targetId": "frame-child-1",
			"type":     "iframe",
			"title":    "Payment Form",
			"url":      "https://pay.example.com/card",
		},
		"waitingForDebugger": false,
	})

	waitUntil(t, 2*time.Second, func() bool {
		return sess.FrameSessions()["frame-child-1"] == "iframe-sess-1"
	}, "child iframe session attached")

	// Detach child iframe -> removes mapping and invalidates refs (gen 1 -> 2)
	_ = srv.EmitEvent("", "Target.detachedFromTarget", map[string]any{
		"sessionId": "iframe-sess-1",
		"targetId":  "frame-child-1",
	})

	waitUntil(t, 2*time.Second, func() bool {
		return len(sess.FrameSessions()) == 0 && sess.RefStore().Generation() == 2
	}, "child iframe detached and refs invalidated")

	if _, err := sess.RefStore().Resolve(ref1); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef after frame detach, got: %v", err)
	}

	// Main-frame navigation -> invalidates refs (gen 2 -> 3)
	ref2 := sess.RefStore().Register("", "main-frame", 202, "link", "Next")
	_ = srv.EmitEvent("", "Page.frameNavigated", map[string]any{
		"frame": map[string]any{
			"id":       "main-frame",
			"parentId": "",
			"url":      "https://example.com/step2",
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		return sess.RefStore().Generation() == 3
	}, "main-frame navigation invalidates refs")

	if _, err := sess.RefStore().Resolve(ref2); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef after main-frame navigation, got: %v", err)
	}

	// External human takeover via InvalidateRefs() -> invalidates refs (gen 3 -> 4)
	ref3 := sess.RefStore().Register("", "main-frame", 303, "textbox", "Name")
	gen := sess.InvalidateRefs()
	if gen != 4 {
		t.Fatalf("expected generation 4 after InvalidateRefs, got %d", gen)
	}
	if _, err := sess.RefStore().Resolve(ref3); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef after human takeover InvalidateRefs, got: %v", err)
	}

	// Page.frameDetached -> invalidates refs (gen 4 -> 5)
	ref4 := sess.RefStore().Register("", "subframe-x", 404, "button", "Apply")
	_ = srv.EmitEvent("", "Page.frameDetached", map[string]any{"frameId": "subframe-x"})
	waitUntil(t, 2*time.Second, func() bool {
		return sess.RefStore().Generation() == 5
	}, "Page.frameDetached invalidates refs")
	if _, err := sess.RefStore().Resolve(ref4); !errors.Is(err, ErrStaleRef) {
		t.Fatalf("expected ErrStaleRef after Page.frameDetached, got: %v", err)
	}
}

func TestDiagnosticRingBuffersCap200AndSecretRedaction(t *testing.T) {
	srv := newMockCDPServer()
	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	// Emit 250 console entries (mix of Runtime.consoleAPICalled and Log.entryAdded)
	for i := 0; i < 245; i++ {
		_ = srv.EmitEvent("", "Runtime.consoleAPICalled", map[string]any{
			"type": "log",
			"args": []map[string]any{
				{"type": "string", "value": fmt.Sprintf("msg-%03d Authorization: Bearer super-secret-jwt-%d", i, i)},
			},
			"timestamp": float64(1700000000000 + i),
		})
	}
	for i := 245; i < 250; i++ {
		_ = srv.EmitEvent("", "Log.entryAdded", map[string]any{
			"entry": map[string]any{
				"source":    "security",
				"level":     "warning",
				"text":      fmt.Sprintf("log-%03d Cookie: sid=secretcookie-%d; theme=dark", i, i),
				"url":       fmt.Sprintf("https://user:pass@api.example.com/v1?access_token=tok_%d&page=1", i),
				"timestamp": float64(1700000000000 + i),
			},
		})
	}

	// Emit 200+ network errors (>= 400 and loadingFailed) plus 200 OK (which must NOT be buffered)
	_ = srv.EmitEvent("", "Network.responseReceived", map[string]any{
		"requestId": "req-ok",
		"type":      "XHR",
		"response": map[string]any{
			"url":    "https://api.example.com/ok",
			"status": 200,
		},
	})
	for i := 0; i < 220; i++ {
		reqID := fmt.Sprintf("req-%03d", i)
		_ = srv.EmitEvent("", "Network.requestWillBeSent", map[string]any{
			"requestId": reqID,
			"type":      "Fetch",
			"request": map[string]any{
				"url":    fmt.Sprintf("https://api.example.com/items/%d?token=leak_%d&ok=1", i, i),
				"method": "GET",
			},
		})
		if i%2 == 0 {
			_ = srv.EmitEvent("", "Network.responseReceived", map[string]any{
				"requestId": reqID,
				"type":      "Fetch",
				"response": map[string]any{
					"url":        fmt.Sprintf("https://api.example.com/items/%d?token=leak_%d&ok=1", i, i),
					"status":     401,
					"statusText": "Unauthorized Bearer eyJabc123",
					"headers": map[string]string{
						"Set-Cookie":    "session=topsecret; HttpOnly",
						"Authorization": "Bearer raw-secret-token",
						"Content-Type":  "application/json",
					},
					"requestHeaders": map[string]string{
						"Cookie":    "sid=anothersecret",
						"X-Api-Key": "sk-secret-key",
					},
				},
			})
		} else {
			_ = srv.EmitEvent("", "Network.loadingFailed", map[string]any{
				"requestId": reqID,
				"type":      "Fetch",
				"errorText": "net::ERR_FAILED Authorization: Basic dXNlcjpwYXNz",
			})
		}
	}

	waitUntil(t, 2*time.Second, func() bool {
		c := sess.ConsoleEntries()
		n := sess.NetworkEntries()
		return len(c) == 200 && strings.HasPrefix(c[199].Text, "log-249") &&
			len(n) == 200 && n[199].RequestID == "req-219"
	}, "ring buffers populated to 200 entries")

	console := sess.ConsoleEntries()
	if len(console) != DefaultDiagnosticCap {
		t.Fatalf("expected 200 console entries, got %d", len(console))
	}
	if !strings.HasPrefix(console[0].Text, "msg-050") {
		t.Fatalf("expected oldest retained console entry msg-050, got %q", console[0].Text)
	}
	for _, entry := range console {
		if strings.Contains(entry.Text, "super-secret-jwt") || strings.Contains(entry.Text, "secretcookie") {
			t.Fatalf("secret leaked in console text: %q", entry.Text)
		}
		if strings.Contains(entry.URL, "user:pass") || strings.Contains(entry.URL, "tok_") {
			t.Fatalf("secret leaked in console url: %q", entry.URL)
		}
	}
	if !strings.Contains(console[0].Text, "[REDACTED]") || !strings.Contains(console[199].Text, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] markers in console entries: first=%q last=%q", console[0].Text, console[199].Text)
	}

	netEntries := sess.NetworkEntries()
	if len(netEntries) != DefaultDiagnosticCap {
		t.Fatalf("expected 200 network entries, got %d", len(netEntries))
	}
	if netEntries[0].RequestID != "req-020" {
		t.Fatalf("expected oldest retained network entry req-020, got %q", netEntries[0].RequestID)
	}
	for _, entry := range netEntries {
		if entry.RequestID == "req-ok" {
			t.Fatal("200 OK response should not be buffered in network diagnostics")
		}
		if strings.Contains(entry.URL, "leak_") {
			t.Fatalf("query token leaked in network URL: %q", entry.URL)
		}
		if strings.Contains(entry.StatusText, "eyJabc123") || strings.Contains(entry.ErrorText, "dXNlcjpwYXNz") {
			t.Fatalf("auth token leaked in network error/status text: %+v", entry)
		}
		for k, v := range entry.Headers {
			if strings.Contains(v, "topsecret") || strings.Contains(v, "raw-secret-token") ||
				strings.Contains(v, "anothersecret") || strings.Contains(v, "sk-secret-key") {
				t.Fatalf("header secret leaked for %s: %q", k, v)
			}
		}
		if entry.Status == 401 {
			if entry.Headers["Authorization"] != "[REDACTED]" || entry.Headers["Set-Cookie"] != "[REDACTED]" ||
				entry.Headers["Cookie"] != "[REDACTED]" || entry.Headers["X-Api-Key"] != "[REDACTED]" {
				t.Fatalf("expected sensitive headers redacted, got %+v", entry.Headers)
			}
			if entry.Headers["Content-Type"] != "application/json" {
				t.Fatalf("non-sensitive header should be preserved, got %q", entry.Headers["Content-Type"])
			}
		}
	}
}

func TestDialogTrackingAndHTTPAuthHumanOnly(t *testing.T) {
	srv := newMockCDPServer()
	var handledAccept bool
	var handledPrompt string
	srv.Handle("Page.handleJavaScriptDialog", func(ctx context.Context, call recordedCall) (any, *ProtocolError) {
		var p struct {
			Accept     bool   `json:"accept"`
			PromptText string `json:"promptText"`
		}
		_ = json.Unmarshal(call.Params, &p)
		handledAccept = p.Accept
		handledPrompt = p.PromptText
		return map[string]any{}, nil
	})

	client := srv.attachChannel(t)
	sess := NewPageSession(client, "")
	defer sess.Close()

	// 1. JS prompt dialog
	_ = srv.EmitEvent("", "Page.javascriptDialogOpening", map[string]any{
		"type":          "prompt",
		"message":       "Enter your name",
		"defaultPrompt": "Ada",
		"url":           "https://example.com/form",
	})
	waitUntil(t, 2*time.Second, func() bool { return sess.OpenDialog() != nil }, "JS dialog tracked")

	dlg := sess.OpenDialog()
	if dlg.Type != "prompt" || dlg.Message != "Enter your name" || dlg.DefaultPrompt != "Ada" || dlg.HumanOnly {
		t.Fatalf("unexpected DialogInfo: %+v", dlg)
	}

	if err := sess.HandleDialog(context.Background(), true, "Grace"); err != nil {
		t.Fatalf("HandleDialog failed: %v", err)
	}
	if !handledAccept || handledPrompt != "Grace" {
		t.Fatalf("unexpected Page.handleJavaScriptDialog params: accept=%v prompt=%q", handledAccept, handledPrompt)
	}
	if sess.OpenDialog() != nil {
		t.Fatalf("expected dialog cleared after HandleDialog")
	}

	// 2. Dialog closed by event
	_ = srv.EmitEvent("", "Page.javascriptDialogOpening", map[string]any{
		"type":    "confirm",
		"message": "Leave page?",
	})
	waitUntil(t, 2*time.Second, func() bool { return sess.OpenDialog() != nil }, "confirm dialog tracked")
	_ = srv.EmitEvent("", "Page.javascriptDialogClosed", map[string]any{"result": false})
	waitUntil(t, 2*time.Second, func() bool { return sess.OpenDialog() == nil }, "confirm dialog closed")

	// 3. HTTP auth challenge via Fetch.authRequired is marked human-only and rejected by HandleDialog
	srv.ResetCalls()
	_ = srv.EmitEvent("", "Fetch.authRequired", map[string]any{
		"request": map[string]any{"url": "https://intranet.example.com/admin"},
		"authChallenge": map[string]any{
			"source": "Server",
			"origin": "https://intranet.example.com",
			"scheme": "Basic",
			"realm":  "Admin Area",
		},
	})
	waitUntil(t, 2*time.Second, func() bool {
		d := sess.OpenDialog()
		return d != nil && d.HumanOnly
	}, "HTTP auth challenge tracked as human-only")

	authDlg := sess.OpenDialog()
	if authDlg.Type != "httpAuth" || !authDlg.HumanOnly || authDlg.Realm != "Admin Area" {
		t.Fatalf("unexpected HTTP auth DialogInfo: %+v", authDlg)
	}

	if err := sess.HandleDialog(context.Background(), true, "creds"); !errors.Is(err, ErrHumanOnlyDialog) {
		t.Fatalf("expected ErrHumanOnlyDialog, got: %v", err)
	}
	if len(srv.CallsByMethod("Page.handleJavaScriptDialog")) != 0 {
		t.Fatal("Page.handleJavaScriptDialog must NOT be called for human-only HTTP auth challenge")
	}

	sess.ClearHTTPAuthChallenge()
	if sess.OpenDialog() != nil {
		t.Fatal("expected HTTP auth challenge cleared")
	}
}
