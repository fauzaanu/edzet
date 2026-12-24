//go:build darwin && cgo

package webkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"edzet/internal/browser"
	"edzet/internal/browser/adblock"
	"edzet/internal/browser/annotations"
	"edzet/internal/browser/webkit/internal/wktest"
	"edzet/internal/model"
)

var testHeadlessWindow uintptr

func TestMain(m *testing.M) {
	runtime.LockOSThread()
	testHeadlessWindow = wktest.InitHeadlessWindow()

	done := make(chan int, 1)
	go func() {
		code := m.Run()
		done <- code
		wktest.WakeMainRunLoop()
	}()

	var exitCode int
loop:
	for {
		select {
		case exitCode = <-done:
			break loop
		default:
			wktest.PumpRunLoopOnce()
		}
	}

	wktest.CleanupHeadlessWindow()
	os.Exit(exitCode)
}

type testEventRecorder struct {
	mu          sync.Mutex
	events      []browser.TabEvent
	annotations []annotations.OverlayEvent
	annTokens   []string
	diagnostics []browser.DiagnosticEvent
	diagTokens  []string
	downloads   []struct {
		tabID string
		path  string
		state string
		bytes int64
	}
}

func (r *testEventRecorder) onTabEvent(ev browser.TabEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *testEventRecorder) onAnnotation(tabID, token string, ev annotations.OverlayEvent) {
	r.mu.Lock()
	r.annotations = append(r.annotations, ev)
	r.annTokens = append(r.annTokens, token)
	r.mu.Unlock()
}

func (r *testEventRecorder) onDiagnostic(tabID, token string, ev browser.DiagnosticEvent) {
	r.mu.Lock()
	r.diagnostics = append(r.diagnostics, ev)
	r.diagTokens = append(r.diagTokens, token)
	r.mu.Unlock()
}

func (r *testEventRecorder) waitFor(t *testing.T, timeout time.Duration, pred func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		ok := pred()
		r.mu.Unlock()
		if ok {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

func waitForLoadedURL(t *testing.T, rec *testEventRecorder, tabID, wantSubstring string) {
	t.Helper()
	ok := rec.waitFor(t, 10*time.Second, func() bool {
		seenURL := false
		seenLoaded := false
		for _, ev := range rec.events {
			if ev.TabID != tabID {
				continue
			}
			if ev.Kind == browser.TabEventNavigated && strings.Contains(ev.URL, wantSubstring) {
				seenURL = true
			}
			if ev.Kind == browser.TabEventStatus && ev.Status == browser.NavStatusLoaded && seenURL {
				seenLoaded = true
			}
		}
		return seenURL && seenLoaded
	})
	if !ok {
		rec.mu.Lock()
		evs := append([]browser.TabEvent(nil), rec.events...)
		rec.mu.Unlock()
		t.Fatalf("timed out waiting for tab %s to finish loading %q; events=%+v", tabID, wantSubstring, evs)
	}
}

func TestWebKitBackendNavigationCodecsAndUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Edzet WebKit Home</title></head><body><h1>Hello WebKit</h1></body></html>`)
	}))
	defer srv.Close()

	rec := &testEventRecorder{}
	be := NewBackend()
	ctx := context.Background()
	err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		WebKitStoreID:      "", // non-persistent isolated store
		URLPolicy:          browser.NewURLPolicy(),
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
	})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	token := "tok-nav-1"
	_, err = be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-nav",
		InstanceToken: token,
		URL:           srv.URL + "/index",
		Bounds:        &browser.ViewportRect{X: 0, Y: 0, Width: 800, Height: 600},
		Visible:       true,
	})
	if err != nil {
		t.Fatalf("OpenTab failed: %v", err)
	}

	waitForLoadedURL(t, rec, "tab-nav", "/index")

	// Verify KVO title + URL + InstanceToken echoed on every event.
	titleOK := rec.waitFor(t, 5*time.Second, func() bool {
		for _, ev := range rec.events {
			if ev.TabID == "tab-nav" && ev.Kind == browser.TabEventTitle && ev.Title == "Edzet WebKit Home" {
				return true
			}
		}
		return false
	})
	if !titleOK {
		t.Fatal("did not observe KVO title event 'Edzet WebKit Home'")
	}

	rec.mu.Lock()
	for _, ev := range rec.events {
		if ev.TabID == "tab-nav" && ev.InstanceToken != token {
			t.Errorf("event %+v missing expected InstanceToken %q", ev, token)
		}
	}
	rec.mu.Unlock()

	// Verify default customUserAgent is nil (keeps Apple WebKit Site-Specific Quirks active).
	if ua, ok := wktest.TabCustomUserAgent("tab-nav"); ok {
		t.Fatalf("expected customUserAgent to be nil by default, got %q", ua)
	}

	// Switch to mobile preset -> sets mobile Safari UA; switch back to responsive -> resets to nil.
	if err := be.SetViewport(ctx, "tab-nav", browser.ViewportSetting{Preset: "mobile"}); err != nil {
		t.Fatalf("SetViewport mobile failed: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if ua, ok := wktest.TabCustomUserAgent("tab-nav"); !ok || !strings.Contains(ua, "iPhone") {
		t.Fatalf("expected mobile customUserAgent, got %q (set=%v)", ua, ok)
	}
	if err := be.SetViewport(ctx, "tab-nav", browser.ViewportSetting{Preset: "responsive"}); err != nil {
		t.Fatalf("SetViewport responsive failed: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if ua, ok := wktest.TabCustomUserAgent("tab-nav"); ok {
		t.Fatalf("expected customUserAgent to reset to nil on responsive viewport, got %q", ua)
	}

	// Verify Apple WebKit reports proprietary H.264/AAC codec support.
	evalRes, err := be.Evaluate(ctx, "tab-nav", browser.EvalRequest{
		Expression: `document.createElement('video').canPlayType('video/mp4; codecs="avc1.42E01E, mp4a.40.2"')`,
	})
	if err != nil {
		t.Fatalf("Evaluate canPlayType failed: %v", err)
	}
	canPlay, _ := evalRes.Value.(string)
	if canPlay == "" {
		t.Fatalf("expected WebKit canPlayType(H.264+AAC) to return non-empty, got %q", canPlay)
	}
}

func TestWebKitBackendDataStoreIsolationAndCookies(t *testing.T) {
	cookieName := "edzet_wk_iso_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	var (
		mu           sync.Mutex
		checkCookies []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{
				Name:     cookieName,
				Value:    "secret_val_123",
				Path:     "/",
				MaxAge:   3600,
				Expires:  time.Now().Add(time.Hour),
				HttpOnly: true,
			})
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>SetCookie</title></head><body>ok</body></html>`)
			return
		}
		got := ""
		if c, err := r.Cookie(cookieName); err == nil {
			got = c.Value
		}
		mu.Lock()
		checkCookies = append(checkCookies, got)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Check</title></head><body>check</body></html>`)
	}))
	defer srv.Close()

	storeUUID := uuid.NewString()
	ctx := context.Background()

	// View 1: set cookie in UUID-isolated WKWebsiteDataStore.
	rec := &testEventRecorder{}
	be := NewBackend()
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		WebKitStoreID:      storeUUID,
		URLPolicy:          browser.NewURLPolicy(),
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
	}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() {
		_ = be.ClearBrowsingData(ctx)
		_ = be.Shutdown(ctx)
	}()

	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-c1",
		InstanceToken: "tok-c1",
		URL:           srv.URL + "/set",
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab view 1 failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-c1", "/set")

	cookies, err := be.GetCookies(ctx, "tab-c1", srv.URL+"/set")
	if err != nil {
		t.Fatalf("GetCookies failed: %v", err)
	}
	found := false
	for _, c := range cookies {
		if c.Name == cookieName && c.Value == "secret_val_123" && c.HTTPOnly {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected cookie %q in isolated WKWebsiteDataStore, got %+v", cookieName, cookies)
	}

	// Verify cookie did NOT leak into WKWebsiteDataStore.defaultDataStore (Wails UI store!).
	if wktest.DefaultStoreHasCookie(cookieName) {
		t.Fatalf("SECURITY VIOLATION: cookie %q leaked into WKWebsiteDataStore.defaultDataStore", cookieName)
	}

	// Close view 1 and open view 2 on the same UUID WKWebsiteDataStore: cookie must persist
	// across distinct WKWebView instances and be sent on subsequent requests.
	if err := be.CloseTab(ctx, "tab-c1"); err != nil {
		t.Fatalf("CloseTab view 1 failed: %v", err)
	}
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-c2",
		InstanceToken: "tok-c2",
		URL:           srv.URL + "/check",
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab view 2 failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-c2", "/check")

	cookies2, err := be.GetCookies(ctx, "tab-c2", srv.URL+"/check")
	if err != nil {
		t.Fatalf("GetCookies view 2 failed: %v", err)
	}
	persisted := false
	for _, c := range cookies2 {
		if c.Name == cookieName && c.Value == "secret_val_123" {
			persisted = true
			break
		}
	}
	mu.Lock()
	firstCheck := ""
	if len(checkCookies) > 0 {
		firstCheck = checkCookies[0]
	}
	mu.Unlock()
	if !persisted || firstCheck != "secret_val_123" {
		t.Fatalf("expected cookie %q to persist across views with same UUID, cookies=%+v serverSaw=%q", cookieName, cookies2, firstCheck)
	}

	// ClearBrowsingData must wipe the cookie from both the store and subsequent requests.
	if err := be.ClearBrowsingData(ctx); err != nil {
		t.Fatalf("ClearBrowsingData failed: %v", err)
	}
	cookiesAfter, err := be.GetCookies(ctx, "", srv.URL+"/check")
	if err != nil {
		t.Fatalf("GetCookies after clear failed: %v", err)
	}
	for _, c := range cookiesAfter {
		if c.Name == cookieName {
			t.Fatalf("expected cookie %q to be wiped by ClearBrowsingData", cookieName)
		}
	}
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-c3",
		InstanceToken: "tok-c3",
		URL:           srv.URL + "/check?after=clear",
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab view 3 failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-c3", "after=clear")
	mu.Lock()
	afterClear := ""
	if len(checkCookies) > 1 {
		afterClear = checkCookies[len(checkCookies)-1]
	}
	mu.Unlock()
	if afterClear != "" {
		t.Fatalf("expected cookie %q to be absent after ClearBrowsingData, serverSaw=%q", cookieName, afterClear)
	}
}

func TestWebKitBackendURLPolicyAndLoopbackConfinement(t *testing.T) {
	var blockedHits atomic.Int32
	mockMCP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blockedHits.Add(1)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = fmt.Fprint(w, "SECRET_MCP_DATA")
	}))
	defer mockMCP.Close()

	pageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Confinement</title></head><body>page</body></html>`)
	}))
	defer pageSrv.Close()

	policy := browser.NewURLPolicy(mockMCP.URL)
	rec := &testEventRecorder{}
	be := NewBackend()
	ctx := context.Background()
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		URLPolicy:          policy,
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
	}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-sec",
		InstanceToken: "tok-sec",
		URL:           pageSrv.URL,
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-sec", "127.0.0.1")

	// Direct Navigate to dangerous schemes and blocked MCP origin must be rejected.
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", mockMCP.URL + "/mcp"} {
		if err := be.Navigate(ctx, "tab-sec", bad); err == nil {
			t.Errorf("expected Navigate(%q) to be blocked by URLPolicy", bad)
		}
	}

	// Subresource fetch() from inside the page to mock blocked MCP loopback server
	// MUST be blocked natively by WKContentRuleList in WebKit's Network Process!
	evalRes, err := be.Evaluate(ctx, "tab-sec", browser.EvalRequest{
		Expression:   fmt.Sprintf(`fetch(%q).then(() => 'FETCH_SUCCEEDED', () => 'FETCH_BLOCKED')`, mockMCP.URL+"/secret"),
		AwaitPromise: true,
	})
	if err != nil {
		t.Fatalf("Evaluate fetch probe failed: %v", err)
	}
	if evalRes.Value != "FETCH_BLOCKED" {
		t.Fatalf("expected WKContentRuleList to block fetch to MCP loopback port, got %v", evalRes.Value)
	}
	if blockedHits.Load() != 0 {
		t.Fatalf("mock MCP server received %d requests; expected 0", blockedHits.Load())
	}

	// Also verify compiling & applying AdBlock rules succeeds cleanly on real WebKit.
	adEng := adblock.NewEngine(adblock.DefaultOptions())
	adJSON, err := CompileAdBlockRules(adEng.SnapshotForContentBlocker())
	if err != nil {
		t.Fatalf("CompileAdBlockRules failed: %v", err)
	}
	if err := be.SyncAdBlockRules(ctx, true, adJSON); err != nil {
		t.Fatalf("SyncAdBlockRules failed on real WKContentRuleListStore: %v", err)
	}
}

func TestWebKitBackendAutomationEvalDirtyFormFindPreviewOverlayAndDialogs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html>
<html>
<head><title>Automation Lab</title></head>
<body style="background:#ffffff;color:#111;font-family:sans-serif;padding:24px;">
  <h1 id="heading">Automation Lab</h1>
  <p>Needle word appears here and needle word appears again.</p>
  <form id="f">
    <label for="nameInput">Name</label>
    <input id="nameInput" type="text" value="" />
    <label for="colorSelect">Color</label>
    <select id="colorSelect">
      <option value="red">Red</option>
      <option value="blue">Blue</option>
    </select>
    <button id="goBtn" type="button" onclick="document.getElementById('status').textContent = 'Clicked:' + document.getElementById('nameInput').value + ':' + document.getElementById('colorSelect').value">Submit Action</button>
  </form>
  <div id="status">Idle</div>
</body>
</html>`)
	}))
	defer srv.Close()

	rec := &testEventRecorder{}
	be := NewBackend()
	be.SetAnnotationHandler(rec.onAnnotation)
	ctx := context.Background()
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		URLPolicy:          browser.NewURLPolicy(),
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
	}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-auto",
		InstanceToken: "tok-auto",
		URL:           srv.URL,
		Bounds:        &browser.ViewportRect{X: 0, Y: 0, Width: 800, Height: 600},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-auto", "127.0.0.1")

	// 1. Evaluate sync + promise + 64KB cap.
	syncRes, err := be.Evaluate(ctx, "tab-auto", browser.EvalRequest{Expression: `21 * 2`})
	if err != nil || syncRes.Value != float64(42) {
		t.Fatalf("Evaluate sync failed: val=%#v err=%v", syncRes.Value, err)
	}
	promRes, err := be.Evaluate(ctx, "tab-auto", browser.EvalRequest{
		Expression:   `Promise.resolve({ ok: true, n: 7 })`,
		AwaitPromise: true,
	})
	if err != nil {
		t.Fatalf("Evaluate promise failed: %v", err)
	}
	if m, ok := promRes.Value.(map[string]any); !ok || m["ok"] != true || m["n"] != float64(7) {
		t.Fatalf("unexpected promise eval result: %#v", promRes.Value)
	}
	bigRes, bigErr := be.Evaluate(ctx, "tab-auto", browser.EvalRequest{
		Expression: `'x'.repeat(70000)`,
	})
	if bigErr == nil || !bigRes.Truncated {
		t.Fatalf("expected 64KB cap error + Truncated=true, got res=%+v err=%v", bigRes, bigErr)
	}
	var domErr *model.Error
	if !errors.As(bigErr, &domErr) || domErr.Code != model.ErrValidation {
		t.Fatalf("expected ErrValidation for oversized eval, got %v", bigErr)
	}

	// 2. Dirty form check starts clean.
	dirtyBefore, err := be.CheckDirtyForm(ctx, "tab-auto")
	if err != nil {
		t.Fatalf("CheckDirtyForm before edit failed: %v", err)
	}
	if dirtyBefore.Dirty || dirtyBefore.FieldCount != 0 {
		t.Fatalf("expected clean form initially, got %+v", dirtyBefore)
	}

	// 3. Snapshot -> find refs for input, select, button -> Act (type, select, click).
	snap, err := be.Snapshot(ctx, "tab-auto", browser.SnapshotOptions{
		IncludeText:   true,
		IncludeBounds: true,
	})
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if !strings.Contains(snap.Text, "Automation Lab") {
		t.Fatalf("expected snapshot text to include 'Automation Lab', got %q", snap.Text)
	}

	var inputRef, selectRef, buttonRef string
	var walk func(nodes []browser.SnapshotNode)
	walk = func(nodes []browser.SnapshotNode) {
		for _, n := range nodes {
			if n.Role == "textbox" && n.Ref != "" && inputRef == "" {
				inputRef = n.Ref
			}
			if n.Role == "combobox" && n.Ref != "" && selectRef == "" {
				selectRef = n.Ref
			}
			if n.Role == "button" && strings.Contains(n.Name, "Submit Action") && n.Ref != "" {
				buttonRef = n.Ref
			}
			walk(n.Children)
		}
	}
	walk(snap.Nodes)
	if inputRef == "" || selectRef == "" || buttonRef == "" {
		t.Fatalf("missing refs in snapshot: input=%q select=%q button=%q nodes=%+v", inputRef, selectRef, buttonRef, snap.Nodes)
	}

	if _, err := be.Act(ctx, "tab-auto", browser.ActionRequest{Action: "type", Ref: inputRef, Text: "Alice"}); err != nil {
		t.Fatalf("Act type failed: %v", err)
	}
	if _, err := be.Act(ctx, "tab-auto", browser.ActionRequest{Action: "select", Ref: selectRef, Value: "blue"}); err != nil {
		t.Fatalf("Act select failed: %v", err)
	}
	if _, err := be.Act(ctx, "tab-auto", browser.ActionRequest{Action: "click", Ref: buttonRef}); err != nil {
		t.Fatalf("Act click failed: %v", err)
	}

	// Verify DOM updated.
	statusRes, err := be.Evaluate(ctx, "tab-auto", browser.EvalRequest{Expression: `document.getElementById('status').textContent`})
	if err != nil || statusRes.Value != "Clicked:Alice:blue" {
		t.Fatalf("expected Clicked:Alice:blue after actions, got %#v (err=%v)", statusRes.Value, err)
	}

	// Upload must be refused with ErrUnauthorized.
	_, upErr := be.Act(ctx, "tab-auto", browser.ActionRequest{Action: "upload", Ref: inputRef})
	if !errors.As(upErr, &domErr) || domErr.Code != model.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized for upload, got %v", upErr)
	}

	// Dirty form check must now detect modified fields.
	dirtyAfter, err := be.CheckDirtyForm(ctx, "tab-auto")
	if err != nil {
		t.Fatalf("CheckDirtyForm after edit failed: %v", err)
	}
	if !dirtyAfter.Dirty || dirtyAfter.FieldCount < 2 {
		t.Fatalf("expected Dirty=true FieldCount>=2 after edits, got %+v", dirtyAfter)
	}

	// InvalidateRefs must reject stale ref with model.ErrConflict.
	be.InvalidateRefs("tab-auto", 99)
	_, staleErr := be.Act(ctx, "tab-auto", browser.ActionRequest{Action: "click", Ref: buttonRef})
	if !errors.As(staleErr, &domErr) || domErr.Code != model.ErrConflict {
		t.Fatalf("expected ErrConflict for stale ref, got %v", staleErr)
	}

	// 4. FindInPage.
	findRes, err := be.FindInPage(ctx, "tab-auto", "needle", true, false)
	if err != nil {
		t.Fatalf("FindInPage failed: %v", err)
	}
	if findRes.Count < 2 || findRes.ActiveMatch < 1 || !findRes.Final {
		t.Fatalf("unexpected FindInPage result: %+v", findRes)
	}

	// 5. CaptureViewportPreview returns a valid JPEG data URL.
	previewURL, err := be.CaptureViewportPreview(ctx, "tab-auto")
	if err != nil {
		t.Fatalf("CaptureViewportPreview failed: %v", err)
	}
	if !strings.HasPrefix(previewURL, "data:image/jpeg;base64,") {
		t.Fatalf("expected JPEG data URL, got prefix %q", previewURL[:min(len(previewURL), 40)])
	}
	rawJPEG, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(previewURL, "data:image/jpeg;base64,"))
	if err != nil {
		t.Fatalf("base64 decode failed: %v", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(rawJPEG))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		t.Fatalf("invalid JPEG decoded from CaptureViewportPreview: cfg=%+v err=%v", cfg, err)
	}

	// 6. Annotations overlay round-trip in defaultClientWorld.
	if err := be.EnsureOverlay(ctx, "tab-auto"); err != nil {
		t.Fatalf("EnsureOverlay failed: %v", err)
	}
	if err := be.SyncAnnotations(ctx, "tab-auto", []annotations.OverlayAnnotation{
		{ID: "ann-1", Selector: "#heading", Exact: "Automation Lab", Color: annotations.ColorBlue, Body: "Test note"},
	}, true, "node-1"); err != nil {
		t.Fatalf("SyncAnnotations failed: %v", err)
	}
	if err := be.StartPinMode(ctx, "tab-auto", ""); err != nil {
		t.Fatalf("StartPinMode failed: %v", err)
	}
	if err := be.CancelPinMode(ctx, "tab-auto"); err != nil {
		t.Fatalf("CancelPinMode failed: %v", err)
	}
	annOK := rec.waitFor(t, 5*time.Second, func() bool {
		for i, ev := range rec.annotations {
			if ev.Type == annotations.EventPinModeChanged && rec.annTokens[i] == "tok-auto" {
				return true
			}
		}
		return false
	})
	if !annOK {
		t.Fatalf("did not receive pin_mode_changed annotation overlay event from WebKit defaultClientWorld")
	}

	// 7. Pending JS dialog completion-handler safety on CloseTab (must not crash!).
	go func() {
		_, _ = be.Evaluate(ctx, "tab-auto", browser.EvalRequest{Expression: `setTimeout(() => confirm('Unsaved?'), 10); true`})
	}()
	dialogSeen := rec.waitFor(t, 5*time.Second, func() bool {
		for _, ev := range rec.events {
			if ev.TabID == "tab-auto" && ev.Kind == browser.TabEventDialog && ev.Dialog != nil && ev.Dialog.Open {
				return true
			}
		}
		return false
	})
	if !dialogSeen {
		t.Fatal("expected JS confirm dialog event")
	}
	// Close tab while confirm() completion handler is still pending — must auto-cancel cleanly!
	if err := be.CloseTab(ctx, "tab-auto"); err != nil {
		t.Fatalf("CloseTab with pending dialog failed: %v", err)
	}
}

func TestWebKitBackendDownloadAndMediaDiagnostics(t *testing.T) {
	payload := []byte("Edzet WebKit Download Content 2026")
	tmpDir := t.TempDir()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/download":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="sample.bin"`)
			_, _ = w.Write(payload)
		case "/broken-video":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Broken Video</title></head><body>
				<video id="v" width="320" height="240" controls autoplay muted>
					<source src="/not-a-video.mp4" type='video/mp4; codecs="avc1.64001F, mp4a.40.2"' />
				</video>
			</body></html>`)
		case "/not-a-video.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.WriteHeader(http.StatusNotFound)
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<!doctype html><html><body>ok</body></html>`)
		}
	}))
	defer srv.Close()

	rec := &testEventRecorder{}
	be := NewBackend()
	be.SetDiagnosticHandler(rec.onDiagnostic)
	ctx := context.Background()
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		URLPolicy:          browser.NewURLPolicy(),
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
		OnBeforeDownload: func(tabID, downloadURL, suggestedName string) (string, bool) {
			return filepath.Join(tmpDir, suggestedName), true
		},
		OnDownloadUpdated: func(tabID, fullPath, state string, receivedBytes int64) {
			rec.mu.Lock()
			rec.downloads = append(rec.downloads, struct {
				tabID string
				path  string
				state string
				bytes int64
			}{tabID, fullPath, state, receivedBytes})
			rec.mu.Unlock()
		},
	}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	// 1. Download via WKDownloadDelegate.
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-dl",
		InstanceToken: "tok-dl",
		URL:           srv.URL + "/download",
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab download failed: %v", err)
	}

	dlOK := rec.waitFor(t, 10*time.Second, func() bool {
		for _, d := range rec.downloads {
			if d.tabID == "tab-dl" && d.state == "complete" {
				return true
			}
		}
		return false
	})
	if !dlOK {
		t.Fatal("timed out waiting for WKDownloadDelegate completion")
	}
	gotBytes, err := os.ReadFile(filepath.Join(tmpDir, "sample.bin"))
	if err != nil {
		t.Fatalf("failed reading downloaded file: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("downloaded file mismatch: got %q, want %q", gotBytes, payload)
	}

	// 2. Broken <video> triggers sanitized media diagnostic via page-world diagnostics.js -> edzetDiag.
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-media",
		InstanceToken: "tok-media",
		URL:           srv.URL + "/broken-video",
		Bounds:        &browser.ViewportRect{Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab broken-video failed: %v", err)
	}

	diagOK := rec.waitFor(t, 8*time.Second, func() bool {
		for i, ev := range rec.diagnostics {
			if rec.diagTokens[i] == "tok-media" &&
				(ev.Kind == browser.DiagMediaUnsupportedCodec || ev.Kind == browser.DiagMediaDecodeError) {
				return true
			}
		}
		return false
	})
	if !diagOK {
		rec.mu.Lock()
		ds := append([]browser.DiagnosticEvent(nil), rec.diagnostics...)
		rec.mu.Unlock()
		t.Fatalf("expected media diagnostic on broken <video>, got %+v", ds)
	}
}

func TestWebKitBackendPreservesSiblingFirstResponderDuringAgentActions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><title>Autofocus Page</title></head><body>
			<input id="q" type="text" autofocus value="" />
			<button id="go" type="button" onclick="document.getElementById('q').focus()">Go</button>
			<script>window.addEventListener('load', () => { document.getElementById('q').focus(); });</script>
		</body></html>`)
	}))
	defer srv.Close()

	rec := &testEventRecorder{}
	be := NewBackend()
	ctx := context.Background()
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:           browser.EngineWebKit,
		WebKitStoreID:      "",
		URLPolicy:          browser.NewURLPolicy(),
		ParentWindowHandle: testHeadlessWindow,
		OnTabEvent:         rec.onTabEvent,
	}); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	// Simulate Wails's app WKWebView (Chat composer) holding NSWindow firstResponder.
	if !wktest.FocusSiblingChatView() {
		t.Fatal("failed to focus sibling chat view")
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("sibling chat view should start as NSWindow firstResponder")
	}

	// Open a visible WebKit tab loading a page with <input autofocus> + JS focus().
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-focus",
		InstanceToken: "tok-focus",
		URL:           srv.URL + "/form",
		Bounds:        &browser.ViewportRect{X: 20, Y: 40, Width: 640, Height: 480},
		Visible:       true,
	}); err != nil {
		t.Fatalf("OpenTab failed: %v", err)
	}
	waitForLoadedURL(t, rec, "tab-focus", "/form")

	// Navigating and loading an autofocus page must NOT steal firstResponder.
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("opening/loading an autofocus WebKit tab stole NSWindow firstResponder from sibling chat view")
	}

	// Programmatic agent click + type via automation.js must work inside the page
	// WITHOUT stealing NSWindow firstResponder from the sibling chat view.
	if _, err := be.Act(ctx, "tab-focus", browser.ActionRequest{
		Action:   "click",
		Selector: "#go",
	}); err != nil {
		t.Fatalf("Act click failed: %v", err)
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("Act(click) stole NSWindow firstResponder from sibling chat view")
	}

	if _, err := be.Act(ctx, "tab-focus", browser.ActionRequest{
		Action:   "type",
		Selector: "#q",
		Text:     "hello agent",
	}); err != nil {
		t.Fatalf("Act type failed: %v", err)
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("Act(type) stole NSWindow firstResponder from sibling chat view")
	}

	evalRes, err := be.Evaluate(ctx, "tab-focus", browser.EvalRequest{
		Expression: `document.getElementById('q').value`,
	})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if got := fmt.Sprint(evalRes.Value); !strings.Contains(got, "hello agent") {
		t.Fatalf("expected input #q to receive typed text without stealing OS focus, got %q", got)
	}

	// Direct programmatic makeFirstResponder without a user click is rejected.
	if wktest.TryFocusTab("tab-focus", false) {
		t.Fatal("programmatic makeFirstResponder on EdzetWKWebView should be rejected while sibling holds focus")
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("sibling chat view must still be firstResponder after rejected programmatic focus")
	}
	if resigns := wktest.SiblingChatViewResignCount(); resigns != 0 {
		t.Fatalf("sibling chat view resigned firstResponder %d times during agent browser actions (want 0)", resigns)
	}

	// A genuine user click inside the non-cutout viewport followed by benign MouseMoved + LeftMouseUp
	// events must still authorize focus transfer to EdzetWKWebView within the 350ms grace window.
	if !wktest.TryFocusTabAfterClickAndFollowUp("tab-focus") {
		t.Fatal("expected LeftMouseDown -> MouseMoved -> LeftMouseUp in EdzetWKPageHost to authorize focus transfer to EdzetWKWebView")
	}

	// Returning focus to the sibling Chat view must immediately clear browser authorization so
	// subsequent agent actions, JS focus(), and programmatic makeFirstResponder stay blocked with resignCount == 0.
	if !wktest.FocusSiblingChatView() {
		t.Fatal("failed to return focus to sibling chat view")
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("sibling chat view should be firstResponder after returning from browser")
	}
	if wktest.TryFocusTab("tab-focus", false) {
		t.Fatal("stale browser click authorization must be cleared after returning focus to sibling chat view")
	}
	if _, err := be.Act(ctx, "tab-focus", browser.ActionRequest{
		Action:   "click",
		Selector: "#go",
	}); err != nil {
		t.Fatalf("Act click after return to chat failed: %v", err)
	}
	if _, err := be.Evaluate(ctx, "tab-focus", browser.EvalRequest{
		Expression: `document.getElementById('q').focus(); true`,
	}); err != nil {
		t.Fatalf("Evaluate focus() after return to chat failed: %v", err)
	}
	if !wktest.SiblingChatViewIsFirstResponder() {
		t.Fatal("sibling chat view lost focus after returning from browser and running agent actions")
	}
	if resigns := wktest.SiblingChatViewResignCount(); resigns != 0 {
		t.Fatalf("sibling chat view resigned firstResponder %d times after returning from browser (want 0)", resigns)
	}
}
