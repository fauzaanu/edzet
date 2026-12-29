package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/ai"
	"edzet/internal/browser"
	"edzet/internal/browser/electron"
	"edzet/internal/desktop"
	"edzet/internal/desktop/rpc"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
)

func TestDesktopLaunchFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{nil, true},
		{[]string{"--safe-mode"}, true},
		{[]string{"--headless"}, true},
		{[]string{"--safe-mode", "--headless"}, true},
		{[]string{"version"}, false},
		{[]string{"mcp"}, false},
		{[]string{"--unknown"}, false},
	} {
		if got := desktopLaunch(tc.args); got != tc.want {
			t.Errorf("desktopLaunch(%v) = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestMakeFileFilters(t *testing.T) {
	filters := makeFileFilters("Images", "*.png;*.jpg;*.jpeg;*.webp")
	if len(filters) != 1 || filters[0].Name != "Images" {
		t.Fatalf("unexpected filters: %+v", filters)
	}
	want := []string{"png", "jpg", "jpeg", "webp"}
	if !slices.Equal(filters[0].Extensions, want) {
		t.Fatalf("extensions = %v, want %v", filters[0].Extensions, want)
	}

	pdf := makeFileFilters(".pdf", "*.pdf")
	if len(pdf) != 1 || !slices.Equal(pdf[0].Extensions, []string{"pdf"}) {
		t.Fatalf("unexpected pdf filter: %+v", pdf)
	}

	attachments := makeFileFilters("Chat attachments", ai.ChatAttachmentFilter())
	if len(attachments) != 1 || !slices.Contains(attachments[0].Extensions, "png") {
		t.Fatalf("unexpected attachment filter: %+v", attachments)
	}
}

func TestElectronBrowserManagerSystemManaged(t *testing.T) {
	shell, err := rpc.NewShellBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()

	be := electron.NewBackend(shell)
	mgr, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
		CDP:        be.CDPProvider(),
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	engineStatus := mgr.Status()
	if !engineStatus.Installed || !engineStatus.Ready || !engineStatus.SystemManaged || engineStatus.Version != "electron" || engineStatus.State != browser.EngineStateReady {
		t.Fatalf("expected installed/ready/systemManaged electron status, got %+v", engineStatus)
	}

	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	svc := desktop.NewBrowserService(gate, mgr)
	status, err := svc.GetStatus(gate.WithCore(t.Context()))
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if !status.Installed || !status.Ready || !status.SystemManaged || status.State != "installed" {
		t.Fatalf("unexpected BrowserEngineStatus: %+v", status)
	}
}

func TestCDPPortBlockingFromEnvAndShellNotification(t *testing.T) {
	// Start three local listeners representing CDP ports discovered via:
	// 1. EDZET_CDP_PORT env var at startup
	// 2. shell.cdpReady notification with {"port": <int>}
	// 3. shell.cdpReady notification with {"cdpBaseUrl": "http://127.0.0.1:<port>"}
	var hits atomic.Int32
	newDummyCDP := func() (*httptest.Server, int) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			_, _ = w.Write([]byte("[]"))
		}))
		t.Cleanup(srv.Close)
		u, err := url.Parse(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		port, err := strconv.Atoi(u.Port())
		if err != nil {
			t.Fatal(err)
		}
		return srv, port
	}

	_, envPort := newDummyCDP()
	_, notifPort := newDummyCDP()
	baseURLSrv, baseURLPort := newDummyCDP()
	t.Setenv("EDZET_CDP_PORT", strconv.Itoa(envPort))

	// Create a plugin manager with one network-enabled plugin.
	pm := plugins.NewManager(t.TempDir(), nil)
	pluginDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pluginDir, "edzet-plugin.json"), []byte(`{"id":"netprobe","name":"NetProbe","permissions":["network"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte("export default {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := pm.AddLocal(pluginDir); err != nil {
		t.Fatal(err)
	}
	session, err := pm.IssueSession("netprobe")
	if err != nil {
		t.Fatal(err)
	}

	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	shell, err := rpc.NewShellBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate: gate,
		Shell:    shell,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	be := electron.NewBackend(srv.Shell())
	bm, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
		CDP:        be.CDPProvider(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bm.Close()

	wireCDPPortBlocking(srv.Shell(), pm.Net(), bm)

	assertPortBlocked := func(label string, port int) {
		t.Helper()
		portStr := strconv.Itoa(port)

		// 1. Plugin NetProxy must block HTTP + WS across 127.0.0.1, localhost, [::1].
		for _, target := range []string{
			"http://127.0.0.1:" + portStr + "/json/list",
			"http://localhost:" + portStr + "/json/version",
			"http://[::1]:" + portStr + "/json/list",
		} {
			if _, err := pm.Net().Request(t.Context(), session, plugins.NetRequest{URL: target}); err == nil {
				t.Errorf("%s: plugin HTTP request to %s was not blocked", label, target)
			}
		}
		handler := pm.Net().Middleware(http.NotFoundHandler())
		for _, target := range []string{
			"ws://127.0.0.1:" + portStr + "/devtools/browser/1",
			"ws://localhost:" + portStr + "/devtools/page/1",
			"ws://[::1]:" + portStr + "/devtools/page/1",
		} {
			body, _ := json.Marshal(plugins.SocketRequest{URL: target})
			req := httptest.NewRequest(http.MethodPost, plugins.IOPrefix+"net/ws/open", strings.NewReader(string(body)))
			req.Header.Set(plugins.SessionHeader, session.Token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s: plugin WS to %s returned %d, want 403", label, target, rec.Code)
			}
		}

		// 2. Browser URLPolicy must block navigation and subresource/WS access on all loopback aliases.
		policy := bm.URLPolicy()
		for _, target := range []string{
			"http://127.0.0.1:" + portStr + "/json/list",
			"http://localhost:" + portStr + "/json/list",
			"http://[::1]:" + portStr + "/json/list",
		} {
			if _, err := policy.ValidateNavigationURL(target); err == nil {
				t.Errorf("%s: browser navigation to %s was not blocked", label, target)
			}
		}
		for _, target := range []string{
			"ws://127.0.0.1:" + portStr + "/devtools/browser/1",
			"ws://localhost:" + portStr + "/devtools/page/1",
			"ws://[::1]:" + portStr + "/devtools/page/1",
		} {
			if err := policy.ValidateResourceURL(target); err == nil {
				t.Errorf("%s: browser WS resource %s was not blocked", label, target)
			}
		}
	}

	// Verify EDZET_CDP_PORT was blocked immediately at startup.
	assertPortBlocked("EDZET_CDP_PORT", envPort)

	// Connect a mock Electron shell and deliver shell.cdpReady notifications.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hs := srv.Handshake()
	wsConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer wsConn.CloseNow()

	sendNotif := func(params map[string]any) {
		raw, _ := json.Marshal(map[string]any{
			"method": "shell.cdpReady",
			"params": params,
		})
		if err := wsConn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatalf("write shell.cdpReady: %v", err)
		}
	}

	sendNotif(map[string]any{"port": notifPort})
	sendNotif(map[string]any{"cdpBaseUrl": baseURLSrv.URL})

	// Wait briefly for the ShellBridge notification worker to process both notifications.
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err1 := bm.URLPolicy().ValidateNavigationURL("http://127.0.0.1:" + strconv.Itoa(notifPort))
		_, err2 := bm.URLPolicy().ValidateNavigationURL("http://127.0.0.1:" + strconv.Itoa(baseURLPort))
		if err1 != nil && err2 != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for shell.cdpReady notifications to block CDP ports")
		}
		time.Sleep(10 * time.Millisecond)
	}

	assertPortBlocked("shell.cdpReady port", notifPort)
	assertPortBlocked("shell.cdpReady cdpBaseUrl", baseURLPort)

	if hits.Load() != 0 {
		t.Fatalf("blocked CDP servers received %d hits", hits.Load())
	}
}

func TestParseExternalHTTPURL(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"https://edzet.com/docs?q=1", true},
		{"http://example.org/path#frag", true},
		{"HTTPS://EXAMPLE.COM/", true},
		{"", false},
		{"   ", false},
		{"javascript:alert(1)", false},
		{"file:///etc/passwd", false},
		{"edzet://oauth/callback?code=123", false},
		{"data:text/html,<h1>hi</h1>", false},
		{"ftp://example.com/file", false},
		{"mailto:user@example.com", false},
		{"http:///no-host", false},
		{"https://", false},
	} {
		got, ok := parseExternalHTTPURL(tc.raw)
		if ok != tc.want {
			t.Errorf("parseExternalHTTPURL(%q) = (%q, %v), want ok=%v", tc.raw, got, ok, tc.want)
		}
	}
}

type stubDesktopBrowserBackend struct {
	opened atomic.Int32
}

func (b *stubDesktopBrowserBackend) Init(context.Context, browser.BackendConfig) error { return nil }
func (b *stubDesktopBrowserBackend) Shutdown(context.Context) error                    { return nil }
func (b *stubDesktopBrowserBackend) OpenTab(_ context.Context, req browser.OpenTabRequest) (browser.TabState, error) {
	b.opened.Add(1)
	return browser.TabState{
		ID:     req.TabID,
		URL:    req.URL,
		Title:  "External",
		Status: browser.NavStatusLoaded,
		Zoom:   1,
	}, nil
}
func (b *stubDesktopBrowserBackend) CloseTab(context.Context, string) error                  { return nil }
func (b *stubDesktopBrowserBackend) Navigate(context.Context, string, string) error          { return nil }
func (b *stubDesktopBrowserBackend) Reload(context.Context, string, bool) error              { return nil }
func (b *stubDesktopBrowserBackend) Stop(context.Context, string) error                      { return nil }
func (b *stubDesktopBrowserBackend) GoBack(context.Context, string) error                    { return nil }
func (b *stubDesktopBrowserBackend) GoForward(context.Context, string) error                 { return nil }
func (b *stubDesktopBrowserBackend) SetZoom(context.Context, string, float64) error          { return nil }
func (b *stubDesktopBrowserBackend) SetMuted(context.Context, string, bool) error            { return nil }
func (b *stubDesktopBrowserBackend) SetAppearance(context.Context, string, browser.Appearance) error {
	return nil
}
func (b *stubDesktopBrowserBackend) SetViewport(context.Context, string, browser.ViewportSetting) error {
	return nil
}
func (b *stubDesktopBrowserBackend) SetBounds(context.Context, string, browser.ViewportRect) error {
	return nil
}
func (b *stubDesktopBrowserBackend) SetVisible(context.Context, string, bool) error { return nil }
func (b *stubDesktopBrowserBackend) FindInPage(context.Context, string, string, bool, bool) (browser.FindResult, error) {
	return browser.FindResult{}, nil
}
func (b *stubDesktopBrowserBackend) DevToolsEndpoint(context.Context, string) (string, error) {
	return "", nil
}
func (b *stubDesktopBrowserBackend) Snapshot(context.Context, string, browser.SnapshotOptions) (browser.SnapshotResult, error) {
	return browser.SnapshotResult{}, nil
}
func (b *stubDesktopBrowserBackend) Act(context.Context, string, browser.ActionRequest) (browser.ActionResult, error) {
	return browser.ActionResult{OK: true}, nil
}
func (b *stubDesktopBrowserBackend) WaitFor(context.Context, string, browser.WaitRequest) error {
	return nil
}
func (b *stubDesktopBrowserBackend) Evaluate(context.Context, string, browser.EvalRequest) (browser.EvalResult, error) {
	return browser.EvalResult{}, nil
}
func (b *stubDesktopBrowserBackend) HandleDialog(context.Context, string, bool, string) error {
	return nil
}
func (b *stubDesktopBrowserBackend) ClearBrowsingData(context.Context) error { return nil }

func TestOpenHTTPURLHandlerFiltersSchemesAndFocusesWorkspace(t *testing.T) {
	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	shell, err := rpc.NewShellBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer shell.Close()

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate: gate,
		Shell:    shell,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	stubBE := &stubDesktopBrowserBackend{}
	bm, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    stubBE,
		ResolveFile: func(_ context.Context, projectID, _ string) (string, string, error) {
			if projectID == "" {
				projectID = "proj-1"
			}
			return projectID, "doc-browser", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer bm.Close()

	wireOpenHTTPURLHandler(srv.Shell(), srv.Events(), bm)

	focusCh := make(chan map[string]any, 4)
	unsub := srv.Events().On(desktop.BrowserFocusWorkspaceEvent, func(ev rpc.Event) {
		if m, ok := ev.Data.(map[string]any); ok {
			focusCh <- m
		}
	})
	defer unsub()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	hs := srv.Handshake()
	wsConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer wsConn.CloseNow()

	showCalledCh := make(chan struct{}, 4)
	go func() {
		for {
			_, data, err := wsConn.Read(ctx)
			if err != nil {
				return
			}
			var msg struct {
				ID     string `json:"id"`
				Method string `json:"method"`
			}
			if err := json.Unmarshal(data, &msg); err != nil || msg.ID == "" {
				continue
			}
			if msg.Method == "window.show" {
				showCalledCh <- struct{}{}
			}
			reply, _ := json.Marshal(map[string]any{"id": msg.ID, "result": map[string]any{"ok": true}})
			_ = wsConn.Write(ctx, websocket.MessageText, reply)
		}
	}()

	sendOpenHTTP := func(rawURL string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"method": "app.openHttpUrl",
			"params": map[string]any{"url": rawURL},
		})
		if err := wsConn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatalf("write app.openHttpUrl: %v", err)
		}
	}

	// Disallowed schemes must be dropped cleanly without opening a tab.
	for _, bad := range []string{
		"javascript:alert(1)",
		"file:///etc/passwd",
		"edzet://oauth/callback?code=abc",
		"data:text/html,hi",
	} {
		sendOpenHTTP(bad)
	}

	// Send one valid https URL and verify only it opens a tab, focuses workspace, and shows window.
	sendOpenHTTP("https://edzet.com/article?id=42")

	select {
	case ev := <-focusCh:
		if ev["url"] != "https://edzet.com/article?id=42" || ev["tabId"] == "" {
			t.Fatalf("unexpected focus workspace payload: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for browser:focus_workspace event")
	}

	select {
	case <-showCalledCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for window.show call")
	}

	if got := stubBE.opened.Load(); got != 1 {
		t.Fatalf("expected exactly 1 tab opened (only https URL), got %d", got)
	}
}

func TestRecorderPluginLifecycleSyncDoesNotDeadlock(t *testing.T) {
	syncCh := make(chan struct{}, 1)
	dir := t.TempDir()
	pm := plugins.NewManager(dir, func(event plugins.ChangedEvent) {
		if event.PluginID == "" || event.PluginID == plugins.Recorder {
			select {
			case syncCh <- struct{}{}:
			default:
			}
		}
	})
	rec := recorder.NewManager(dir, nil, nil)
	t.Cleanup(func() { _ = rec.Close() })

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go syncRecorderPluginLifecycle(ctx, syncCh, pm, rec, nil, done)
	t.Cleanup(func() {
		cancel()
		<-done
	})

	// Toggling recorder on and off must return promptly without deadlocking pm.mu.
	resultCh := make(chan error, 1)
	go func() {
		if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
			resultCh <- err
			return
		}
		if !pm.RecorderEnabled() {
			resultCh <- context.DeadlineExceeded
			return
		}
		if _, err := pm.SetEnabled(plugins.Recorder, false); err != nil {
			resultCh <- err
			return
		}
		resultCh <- nil
	}()

	select {
	case err := <-resultCh:
		if err != nil {
			t.Fatalf("SetEnabled(recorder) failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("SetEnabled(recorder) deadlocked")
	}
}

func TestIsStreamAIEventClassification(t *testing.T) {
	cases := []struct {
		label   string
		name    string
		payload any
		want    bool
	}{
		{"response chunk", ai.RunEvent, ai.Event{Kind: "response", Text: "hello"}, true},
		{"thinking chunk", ai.RunEvent, ai.Event{Kind: "thinking", Text: "hmm"}, true},
		{"running status", ai.RunEvent, ai.Event{Kind: "status", Status: "running"}, true},
		{"queued status", ai.RunEvent, ai.Event{Kind: "status", Status: "queued"}, true},
		{"mcp event", ai.RunEvent, ai.Event{Kind: "mcp", Status: "Running"}, true},
		{"terminal status cancelled", ai.RunEvent, ai.Event{Kind: "status", Status: "cancelled"}, false},
		{"terminal status done", ai.RunEvent, ai.Event{Kind: "status", Status: "done"}, false},
		{"terminal status failed", ai.RunEvent, ai.Event{Kind: "status", Status: "failed"}, false},
		{"terminal kind cancelled", ai.RunEvent, ai.Event{Kind: "cancelled"}, false},
		{"terminal kind done", ai.RunEvent, ai.Event{Kind: "done"}, false},
		{"terminal kind error", ai.RunEvent, ai.Event{Kind: "error"}, false},
		{"recorder state", recorder.EventState, recorder.RecorderState{State: recorder.StateIdle}, false},
		{"chat subagent", "chat:subagent", map[string]any{"status": "cancelled"}, false},
		{"workspace changed", "workspace:changed", map[string]any{"operation": "save"}, false},
	}
	for _, tc := range cases {
		if got := isStreamAIEvent(tc.name, tc.payload); got != tc.want {
			t.Errorf("%s: isStreamAIEvent(%q, %T) = %v, want %v", tc.label, tc.name, tc.payload, got, tc.want)
		}
	}
}

type fakeRecorderEngine struct{}

type fakeRecorderSession struct{}

func (fakeRecorderSession) Pause() error  { return nil }
func (fakeRecorderSession) Resume() error { return nil }
func (fakeRecorderSession) Stop() (recorder.CaptureStopResult, error) {
	return recorder.CaptureStopResult{DurationMediaMs: 1000, T0HostNs: recorder.HostClockNowNs()}, nil
}
func (fakeRecorderSession) Cancel() error { return nil }

func (fakeRecorderEngine) Capabilities() recorder.Capabilities {
	return recorder.Capabilities{Supported: true}
}
func (fakeRecorderEngine) CheckPermissions(context.Context) (recorder.PermissionStatus, error) {
	return recorder.PermissionStatus{Granted: true, ScreenRecording: "granted"}, nil
}
func (fakeRecorderEngine) OpenScreenRecordingSettings() error { return nil }
func (fakeRecorderEngine) SetWindowProvider(func() uintptr)   {}
func (fakeRecorderEngine) StartCapture(_ context.Context, _ recorder.CaptureConfig, cb recorder.CaptureCallbacks) (recorder.CaptureSession, error) {
	if cb.OnFrame0 != nil {
		cb.OnFrame0(recorder.HostClockNowNs(), 1280, 720, 2)
	}
	return fakeRecorderSession{}, nil
}
func (fakeRecorderEngine) ExportTake(context.Context, recorder.EngineExportRequest, func(float64)) (recorder.EngineExportResult, error) {
	return recorder.EngineExportResult{}, nil
}

func TestAsyncRecorderMarkerQueueNonBlockingAndDeduplicatesThinking(t *testing.T) {
	mgr := recorder.NewManager(t.TempDir(), fakeRecorderEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	var mgrRef atomic.Pointer[recorder.Manager]
	mgrRef.Store(mgr)
	q := newRecorderMarkerQueue(&mgrRef)
	t.Cleanup(q.Close)

	summary, err := mgr.StartRecording(t.Context(), recorder.StartOptions{Title: "Agent Burst"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}

	// Emit a burst of 200 streaming thinking chunks concurrently across 4 runs.
	var wg sync.WaitGroup
	start := time.Now()
	for r := range 4 {
		runID := "run-" + strconv.Itoa(r)
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.EnqueueAIRunEvent(ai.Event{RunID: runID, Kind: "start"})
			for range 50 {
				q.EnqueueAIRunEvent(ai.Event{RunID: runID, Kind: "thinking", Text: "step"})
			}
			q.EnqueueAIRunEvent(ai.Event{RunID: runID, Kind: "thinking", Status: "Done"})
			q.EnqueueAIRunEvent(ai.Event{RunID: runID, Kind: "done"})
		}()
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("async marker enqueue blocked: %v", elapsed)
	}

	// Wait briefly for worker to drain markers into the active take.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if mgr.State().MarkerCount >= 16 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for async markers, count=%d", mgr.State().MarkerCount)
		}
		time.Sleep(10 * time.Millisecond)
	}

	detail, err := mgr.StopRecording()
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if detail.Meta.TakeID != summary.TakeID {
		t.Fatalf("unexpected take id %q", detail.Meta.TakeID)
	}

	// Each of the 4 runs should have produced exactly 1 ai_thinking_start (not 50!).
	thinkStarts := 0
	for _, m := range detail.Markers {
		if m.Type == "ai_thinking_start" {
			thinkStarts++
		}
	}
	if thinkStarts != 4 {
		t.Fatalf("expected 4 deduplicated ai_thinking_start markers (1 per run), got %d (total markers=%d)", thinkStarts, len(detail.Markers))
	}

	// Enqueue after Close must be a safe no-op (never panic).
	q.Close()
	q.Enqueue(recorder.MarkerInput{Src: "go", Type: "view_switch", Zone: "workspace", Label: "after-close"})
	q.EnqueueAIRunEvent(ai.Event{RunID: "run-after", Kind: "start"})
}
