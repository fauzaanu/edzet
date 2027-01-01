package electron_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/browser"
	"edzet/internal/browser/annotations"
	"edzet/internal/browser/electron"
	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
)

type recordedCall struct {
	Method string
	Params json.RawMessage
}

type mockElectronShell struct {
	bridge *rpc.ShellBridge
	server *httptest.Server
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc

	mu         sync.Mutex
	calls      []recordedCall
	handlers   map[string]func(json.RawMessage) (any, *rpc.ShellRPCError)
	writeMu    sync.Mutex
	respMu     sync.Mutex
	pendingReq map[string]chan json.RawMessage
}

func newMockElectronShell(t *testing.T) *mockElectronShell {
	t.Helper()
	bridge, err := rpc.NewShellBridge()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(bridge)
	ctx, cancel := context.WithCancel(context.Background())

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {bridge.Token()}},
	})
	if err != nil {
		cancel()
		ts.Close()
		_ = bridge.Close()
		t.Fatalf("dial mock shell WS: %v", err)
	}

	m := &mockElectronShell{
		bridge:     bridge,
		server:     ts,
		conn:       conn,
		ctx:        ctx,
		cancel:     cancel,
		handlers:   make(map[string]func(json.RawMessage) (any, *rpc.ShellRPCError)),
		pendingReq: make(map[string]chan json.RawMessage),
	}

	go m.readLoop()

	waitCtx, waitCancel := context.WithTimeout(ctx, 2*time.Second)
	defer waitCancel()
	if err := bridge.WaitConnected(waitCtx); err != nil {
		t.Fatalf("WaitConnected: %v", err)
	}

	t.Cleanup(func() {
		cancel()
		_ = conn.CloseNow()
		_ = bridge.Close()
		ts.Close()
	})
	return m
}

func (m *mockElectronShell) onCall(method string, fn func(json.RawMessage) (any, *rpc.ShellRPCError)) {
	m.mu.Lock()
	m.handlers[method] = fn
	m.mu.Unlock()
}

func (m *mockElectronShell) callCount(method string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.calls {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (m *mockElectronShell) lastCall(method string) (recordedCall, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.calls) - 1; i >= 0; i-- {
		if m.calls[i].Method == method {
			return m.calls[i], true
		}
	}
	return recordedCall{}, false
}

func (m *mockElectronShell) writeJSON(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	return m.conn.Write(m.ctx, websocket.MessageText, raw)
}

func (m *mockElectronShell) sendNotification(t *testing.T, method string, params any) {
	t.Helper()
	if err := m.writeJSON(map[string]any{
		"method": method,
		"params": params,
	}); err != nil {
		t.Fatalf("sendNotification %s: %v", method, err)
	}
}

func (m *mockElectronShell) sendRequest(t *testing.T, id, method string, params any) json.RawMessage {
	t.Helper()
	ch := make(chan json.RawMessage, 1)
	m.respMu.Lock()
	m.pendingReq[id] = ch
	m.respMu.Unlock()

	if err := m.writeJSON(map[string]any{
		"id":     id,
		"method": method,
		"params": params,
	}); err != nil {
		t.Fatalf("sendRequest %s: %v", method, err)
	}

	select {
	case res := <-ch:
		return res
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for response to request %s (%s)", id, method)
		return nil
	}
}

func (m *mockElectronShell) readLoop() {
	for {
		_, data, err := m.conn.Read(m.ctx)
		if err != nil {
			return
		}
		var msg struct {
			ID     string          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Method == "" && msg.ID != "" {
			m.respMu.Lock()
			ch := m.pendingReq[msg.ID]
			delete(m.pendingReq, msg.ID)
			m.respMu.Unlock()
			if ch != nil {
				ch <- msg.Result
			}
			continue
		}
		if msg.Method != "" {
			m.mu.Lock()
			m.calls = append(m.calls, recordedCall{Method: msg.Method, Params: msg.Params})
			fn := m.handlers[msg.Method]
			m.mu.Unlock()
			if msg.ID != "" {
				var res any
				var rpcErr *rpc.ShellRPCError
				if fn != nil {
					res, rpcErr = fn(msg.Params)
				}
				reply := map[string]any{"id": msg.ID}
				if rpcErr != nil {
					reply["error"] = rpcErr
				} else {
					reply["result"] = res
				}
				_ = m.writeJSON(reply)
			}
		}
	}
}

func TestElectronBackendLifecycleAndTabOperations(t *testing.T) {
	shell := newMockElectronShell(t)
	be := electron.NewBackend(shell.bridge)

	if be.CDPProvider() == nil {
		t.Fatal("CDPProvider() returned nil")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Configure mock Electron responses.
	shell.onCall("browser.init", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.openTab", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			TabID string `json:"tabId"`
			URL   string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]any{
			"url":    p.URL,
			"status": "loading",
		}, nil
	})
	shell.onCall("browser.findInPage", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			Query    string `json:"query"`
			FindNext bool   `json:"findNext"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Query == "" {
			return browser.FindResult{Count: 0, ActiveMatch: 0, Final: true}, nil
		}
		active := 1
		if p.FindNext {
			active = 2
		}
		return browser.FindResult{Count: 3, ActiveMatch: active, Final: true}, nil
	})

	policy := browser.NewURLPolicy("http://127.0.0.1:41234")
	tabEventCh := make(chan browser.TabEvent, 8)
	popupCh := make(chan browser.PopupRequest, 4)
	downloadUpdCh := make(chan string, 4)
	addNoteCh := make(chan [2]int, 4)
	diagCh := make(chan browser.DiagnosticEvent, 4)

	tempRoot := t.TempDir()
	profilesRoot := filepath.Join(tempRoot, "edzet-profiles")
	assetsDir := filepath.Join(tempRoot, "vault", "assets")
	wantDownloadPath := filepath.Join(assetsDir, "report.pdf")

	err := be.Init(ctx, browser.BackendConfig{
		EngineID:     browser.EngineChromium,
		ProfilesRoot: profilesRoot,
		URLPolicy:    policy,
		OnTabEvent: func(ev browser.TabEvent) {
			tabEventCh <- ev
		},
		OnPopupRequested: func(req browser.PopupRequest) {
			popupCh <- req
		},
		OnBeforeDownload: func(req browser.BeforeDownloadRequest) (string, bool) {
			return filepath.Join(assetsDir, req.SuggestedName), true
		},
		OnDownloadUpdated: func(ev browser.DownloadUpdateEvent) {
			downloadUpdCh <- ev.State + ":" + ev.FullPath
		},
		OnContextMenuAddNote: func(tabID string, x, y int) {
			addNoteCh <- [2]int{x, y}
		},
		OnDiagnostic: func(tabID, instanceToken string, ev browser.DiagnosticEvent) {
			diagCh <- ev
		},
	})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if shell.callCount("browser.init") != 1 {
		t.Fatalf("expected 1 browser.init call, got %d", shell.callCount("browser.init"))
	}

	// OpenTab rejects blocked URL schemes and blocked loopback MCP origins.
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{TabID: "bad-1", URL: "file:///etc/passwd"}); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for file://, got %v", err)
	}
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{TabID: "bad-2", URL: "http://127.0.0.1:41234/mcp"}); !errors.Is(err, browser.ErrURLBlocked) {
		t.Fatalf("expected ErrURLBlocked for loopback MCP, got %v", err)
	}

	// OpenTab succeeds and returns TabState.
	tab, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID:         "tab-1",
		InstanceToken: "tok-1",
		URL:           "https://example.com",
		Zoom:          1.0,
		Appearance:    browser.AppearanceDark,
		Bounds:        &browser.ViewportRect{X: 10, Y: 20, Width: 800, Height: 600, DeviceScaleFactor: 2},
		Visible:       true,
	})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}
	if tab.ID != "tab-1" || tab.URL != "https://example.com" || !tab.Visible {
		t.Fatalf("unexpected TabState: %+v", tab)
	}

	// Navigate.
	if err := be.Navigate(ctx, "tab-1", "https://edzet.com/docs"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if call, ok := shell.lastCall("browser.navigate"); !ok || !strings.Contains(string(call.Params), "https://edzet.com/docs") {
		t.Fatalf("browser.navigate params mismatch: %+v", call)
	}

	// SetBounds & SetVisible.
	if err := be.SetBounds(ctx, "tab-1", browser.ViewportRect{X: 50, Y: 80, Width: 1024, Height: 700, DeviceScaleFactor: 2}); err != nil {
		t.Fatalf("SetBounds: %v", err)
	}
	if call, ok := shell.lastCall("browser.setBounds"); !ok || !strings.Contains(string(call.Params), `"width":1024`) {
		t.Fatalf("browser.setBounds params mismatch: %+v", call)
	}
	if err := be.SetVisible(ctx, "tab-1", false); err != nil {
		t.Fatalf("SetVisible: %v", err)
	}
	if call, ok := shell.lastCall("browser.setVisible"); !ok || !strings.Contains(string(call.Params), `"visible":false`) {
		t.Fatalf("browser.setVisible params mismatch: %+v", call)
	}

	// FindInPage + LastFindQuery + findNext tracking.
	res1, err := be.FindInPage(ctx, "tab-1", "dhivehi", true, false)
	if err != nil || res1.Count != 3 || res1.ActiveMatch != 1 {
		t.Fatalf("FindInPage #1 = %+v, err=%v", res1, err)
	}
	if got := be.LastFindQuery("tab-1"); got != "dhivehi" {
		t.Fatalf("LastFindQuery = %q, want dhivehi", got)
	}
	res2, err := be.FindInPage(ctx, "tab-1", "dhivehi", true, false)
	if err != nil || res2.ActiveMatch != 2 {
		t.Fatalf("FindInPage #2 (findNext) = %+v, err=%v", res2, err)
	}
	resClear, err := be.FindInPage(ctx, "tab-1", "", true, false)
	if err != nil || !resClear.Final || be.LastFindQuery("tab-1") != "" {
		t.Fatalf("FindInPage clear = %+v, query=%q, err=%v", resClear, be.LastFindQuery("tab-1"), err)
	}

	// DevToolsEndpoint returns a synthetic electron-tab:// identifier with zero TCP port or RPC call.
	ep, err := be.DevToolsEndpoint(ctx, "tab-1")
	if err != nil || ep != "electron-tab://tab-1" {
		t.Fatalf("DevToolsEndpoint = %q, err=%v", ep, err)
	}
	if shell.callCount("browser.devToolsEndpoint") != 0 {
		t.Fatalf("expected 0 browser.devToolsEndpoint calls, got %d", shell.callCount("browser.devToolsEndpoint"))
	}

	// Incoming Electron -> Go tabEvent notification.
	canBack := true
	shell.sendNotification(t, "browser.tabEvent", browser.TabEvent{
		Kind:      browser.TabEventStatus,
		TabID:     "tab-1",
		Status:    browser.NavStatusLoaded,
		CanGoBack: &canBack,
	})
	select {
	case ev := <-tabEventCh:
		if ev.TabID != "tab-1" || ev.Status != browser.NavStatusLoaded || ev.InstanceToken != "tok-1" || ev.Engine != browser.EngineChromium {
			t.Fatalf("unexpected tabEvent: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for tabEvent")
	}

	// Incoming Electron -> Go popupRequested notification.
	shell.sendNotification(t, "browser.popupRequested", map[string]any{
		"parentTabId": "tab-1",
		"url":         "https://accounts.example.com/oauth",
		"isOAuth":     true,
	})
	select {
	case req := <-popupCh:
		if req.ParentTabID != "tab-1" || req.URL != "https://accounts.example.com/oauth" || !req.IsOAuth || req.InstanceToken != "tok-1" {
			t.Fatalf("unexpected popup request: %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for popupRequested")
	}

	// Incoming Electron -> Go beforeDownload request & downloadUpdated notification.
	rawDl := shell.sendRequest(t, "dl-1", "browser.beforeDownload", map[string]any{
		"tabId":         "tab-1",
		"url":           "https://edzet.com/report.pdf",
		"suggestedName": "report.pdf",
	})
	var dlRes struct {
		Allow    bool   `json:"allow"`
		DestPath string `json:"destPath"`
	}
	if err := json.Unmarshal(rawDl, &dlRes); err != nil || !dlRes.Allow || dlRes.DestPath != wantDownloadPath {
		t.Fatalf("unexpected beforeDownload response: %s", rawDl)
	}

	shell.sendNotification(t, "browser.downloadUpdated", map[string]any{
		"tabId":         "tab-1",
		"fullPath":      wantDownloadPath,
		"state":         "completed",
		"receivedBytes": 4096,
	})
	select {
	case got := <-downloadUpdCh:
		if got != "completed:"+wantDownloadPath {
			t.Fatalf("downloadUpdated = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for downloadUpdated")
	}

	// Incoming contextMenuAddNote & diagnostic notifications.
	shell.sendNotification(t, "browser.contextMenuAddNote", map[string]any{
		"tabId": "tab-1",
		"x":     120,
		"y":     240,
	})
	select {
	case pt := <-addNoteCh:
		if pt != [2]int{120, 240} {
			t.Fatalf("addNote point = %v", pt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for contextMenuAddNote")
	}

	shell.sendNotification(t, "browser.diagnostic", map[string]any{
		"tabId": "tab-1",
		"event": browser.DiagnosticEvent{
			Kind:     browser.DiagWebGLUnavailable,
			Severity: "warning",
			Summary:  "WebGL context failed",
		},
	})
	select {
	case ev := <-diagCh:
		if ev.Kind != browser.DiagWebGLUnavailable {
			t.Fatalf("unexpected diagnostic: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for diagnostic")
	}

	// Remaining methods forward cleanly.
	if err := be.Reload(ctx, "tab-1", true); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if err := be.Stop(ctx, "tab-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := be.GoBack(ctx, "tab-1"); err != nil {
		t.Fatalf("GoBack: %v", err)
	}
	if err := be.GoForward(ctx, "tab-1"); err != nil {
		t.Fatalf("GoForward: %v", err)
	}
	if err := be.SetZoom(ctx, "tab-1", 1.25); err != nil {
		t.Fatalf("SetZoom: %v", err)
	}
	if err := be.SetMuted(ctx, "tab-1", true); err != nil {
		t.Fatalf("SetMuted: %v", err)
	}
	if err := be.SetAppearance(ctx, "tab-1", browser.AppearanceLight); err != nil {
		t.Fatalf("SetAppearance: %v", err)
	}
	if err := be.SetViewport(ctx, "tab-1", browser.ViewportSetting{Preset: "mobile", Width: 390, Height: 844, Mobile: true}); err != nil {
		t.Fatalf("SetViewport: %v", err)
	}
	if err := be.HandleDialog(ctx, "tab-1", true, "ok"); err != nil {
		t.Fatalf("HandleDialog: %v", err)
	}
	if err := be.ClearBrowsingData(ctx); err != nil {
		t.Fatalf("ClearBrowsingData: %v", err)
	}
	if err := be.CloseTab(ctx, "tab-1"); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	if err := be.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if shell.callCount("browser.shutdown") != 1 {
		t.Fatalf("expected 1 browser.shutdown call, got %d", shell.callCount("browser.shutdown"))
	}
}

func TestElectronBackendAutomationWhenNotReady(t *testing.T) {
	shell := newMockElectronShell(t)
	be := electron.NewBackend(shell.bridge)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shell.onCall("browser.init", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.openTab", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{}, nil
	})
	shell.onCall("browser.cdpAttach", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return nil, &rpc.ShellRPCError{Code: "internal", Message: "debugger not ready"}
	})

	if err := be.Init(ctx, browser.BackendConfig{}); err != nil {
		t.Fatal(err)
	}
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{TabID: "tab-nr", URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}

	if _, err := be.Snapshot(ctx, "tab-nr", browser.SnapshotOptions{}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("Snapshot without debugger attach: got %v, want ErrUnavailable", err)
	}
	if _, err := be.Act(ctx, "tab-nr", browser.ActionRequest{Action: "click"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("Act without debugger attach: got %v, want ErrUnavailable", err)
	}
	if err := be.WaitFor(ctx, "tab-nr", browser.WaitRequest{Text: "hi"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("WaitFor without debugger attach: got %v, want ErrUnavailable", err)
	}
	if _, err := be.Evaluate(ctx, "tab-nr", browser.EvalRequest{Expression: "1+1"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("Evaluate without debugger attach: got %v, want ErrUnavailable", err)
	}
}

func TestElectronBackendShellBridgeCDPRoundTripAndDetachReconnect(t *testing.T) {
	shell := newMockElectronShell(t)
	be := electron.NewBackend(shell.bridge)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Validate synthetic endpoint parsing rejects non-electron-tab URLs.
	for _, bad := range []string{
		"",
		"ws://127.0.0.1:9222/devtools/page/1",
		"http://127.0.0.1:9222",
		"electron-tab://",
		"electron-tab://tab/with/slash",
	} {
		if _, err := electron.ParseElectronTabEndpoint(bad); err == nil {
			t.Errorf("ParseElectronTabEndpoint(%q) unexpectedly succeeded", bad)
		}
	}
	if id, err := electron.ParseElectronTabEndpoint("electron-tab://tab-cdp"); err != nil || id != "tab-cdp" {
		t.Fatalf("ParseElectronTabEndpoint(valid) = (%q, %v)", id, err)
	}

	fakeJPEG := base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10})
	detachCh := make(chan string, 4)

	shell.onCall("browser.init", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"chromiumVersion": "135.0.0.0"}, nil
	})
	shell.onCall("browser.openTab", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]any{"url": p.URL, "status": "loaded"}, nil
	})
	shell.onCall("browser.closeTab", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.cdpAttach", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			TabID string `json:"tabId"`
		}
		_ = json.Unmarshal(params, &p)
		if p.TabID == "" {
			return nil, &rpc.ShellRPCError{Code: "validation", Message: "missing tabId"}
		}
		return map[string]any{"ok": true, "tabId": p.TabID}, nil
	})
	shell.onCall("browser.cdpDetach", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			TabID string `json:"tabId"`
		}
		_ = json.Unmarshal(params, &p)
		detachCh <- p.TabID
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.cdpSendCommand", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			TabID  string          `json:"tabId"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		_ = json.Unmarshal(params, &p)
		switch p.Method {
		case "Page.getFrameTree":
			return map[string]any{
				"frameTree": map[string]any{
					"frame": map[string]any{
						"id":  "frame-1",
						"url": "https://edzet.com/cdp-test",
					},
				},
			}, nil
		case "Runtime.evaluate":
			var in struct {
				Expression string `json:"expression"`
			}
			_ = json.Unmarshal(p.Params, &in)
			if strings.Contains(in.Expression, "trigger_proto_err") {
				return map[string]any{
					"cdpError": map[string]any{
						"code":    -32000,
						"message": "Simulated CDP protocol error",
					},
				}, nil
			}
			return map[string]any{
				"result": map[string]any{
					"type":  "number",
					"value": 42,
				},
			}, nil
		case "Page.captureScreenshot":
			return map[string]any{
				"data": fakeJPEG,
			}, nil
		default:
			return map[string]any{}, nil
		}
	})

	if err := be.Init(ctx, browser.BackendConfig{EngineID: browser.EngineChromium}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{TabID: "tab-cdp", URL: "https://edzet.com/cdp-test"}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	// 1. Runtime.evaluate round-trip over ShellBridge with zero TCP CDP port.
	evalRes, err := be.Evaluate(ctx, "tab-cdp", browser.EvalRequest{Expression: "21 * 2"})
	if err != nil || evalRes.Value != float64(42) || evalRes.Type != "number" {
		t.Fatalf("Evaluate over ShellBridge = (%+v, %v), want value=42", evalRes, err)
	}
	if shell.callCount("browser.cdpAttach") != 1 {
		t.Fatalf("expected 1 browser.cdpAttach call, got %d", shell.callCount("browser.cdpAttach"))
	}

	// 2. Page.captureScreenshot round-trip over the same ShellBridge CDP session.
	ep, err := be.DevToolsEndpoint(ctx, "tab-cdp")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := be.CDPProvider().CaptureViewportPreview(ctx, ep, "tab-cdp")
	if err != nil {
		t.Fatalf("CaptureViewportPreview over ShellBridge: %v", err)
	}
	if preview != "data:image/jpeg;base64,"+fakeJPEG {
		t.Fatalf("unexpected viewport preview: %q", preview)
	}
	// Session reused (still 1 attach).
	if shell.callCount("browser.cdpAttach") != 1 {
		t.Fatalf("expected session reuse (1 attach), got %d", shell.callCount("browser.cdpAttach"))
	}

	// 3. Structured CDP protocol error surfaces without tearing down the session.
	if _, err := be.Evaluate(ctx, "tab-cdp", browser.EvalRequest{Expression: "trigger_proto_err()"}); err == nil || !strings.Contains(err.Error(), "Simulated CDP protocol error") {
		t.Fatalf("expected simulated CDP protocol error, got %v", err)
	}
	if evalAfterErr, err := be.Evaluate(ctx, "tab-cdp", browser.EvalRequest{Expression: "6 * 7"}); err != nil || evalAfterErr.Value != float64(42) {
		t.Fatalf("session did not survive protocol error: (%+v, %v)", evalAfterErr, err)
	}
	if shell.callCount("browser.cdpAttach") != 1 {
		t.Fatalf("protocol error should not force re-attach, got %d attaches", shell.callCount("browser.cdpAttach"))
	}

	// 4. Asynchronous CDP event delivery (browser.cdpEvent -> Runtime.bindingCalled -> CDPBridge annotation handler).
	annCh := make(chan annotations.OverlayEvent, 2)
	be.CDPProvider().SetAnnotationHandler(func(tabID string, ev annotations.OverlayEvent) {
		if tabID == "tab-cdp" {
			annCh <- ev
		}
	})
	shell.sendNotification(t, "browser.cdpEvent", map[string]any{
		"tabId":  "tab-cdp",
		"method": "Runtime.bindingCalled",
		"params": map[string]any{
			"name":    annotations.BindingName,
			"payload": `{"type":"pin_mode_changed","active":true}`,
		},
	})
	select {
	case ev := <-annCh:
		if ev.Type != annotations.EventPinModeChanged || !ev.Active {
			t.Fatalf("unexpected annotation event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for browser.cdpEvent delivery to CDPBridge")
	}

	// 5. browser.cdpDetached tears down the session and next CDP call reconnects cleanly.
	shell.sendNotification(t, "browser.cdpDetached", map[string]any{
		"tabId":  "tab-cdp",
		"reason": "replaced_with_devtools",
	})
	// Give the notification worker and cdp.Client readLoop a moment to observe detach.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if evalReconnect, err := be.Evaluate(ctx, "tab-cdp", browser.EvalRequest{Expression: "21 + 21"}); err == nil && evalReconnect.Value == float64(42) {
			if shell.callCount("browser.cdpAttach") >= 2 {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if shell.callCount("browser.cdpAttach") < 2 {
		t.Fatalf("expected re-attach after browser.cdpDetached, got %d attaches", shell.callCount("browser.cdpAttach"))
	}

	// 6. CloseTab triggers browser.cdpDetach cleanly.
	if err := be.CloseTab(ctx, "tab-cdp"); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	select {
	case detachedTab := <-detachCh:
		if detachedTab != "tab-cdp" {
			t.Fatalf("browser.cdpDetach tabId = %q, want tab-cdp", detachedTab)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for browser.cdpDetach on CloseTab")
	}
}

func TestElectronBackendExtensionsAndOpenExtensionTab(t *testing.T) {
	t.Parallel()
	shell := newMockElectronShell(t)
	backend := electron.NewBackend(shell.bridge)
	dir := t.TempDir()

	shell.onCall("browser.init", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"chromiumVersion": "140.0.0.0"}, nil
	})
	shell.onCall("browser.openTab", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			TabID string `json:"tabId"`
			URL   string `json:"url"`
		}
		_ = json.Unmarshal(params, &req)
		return map[string]any{
			"id":     req.TabID,
			"tabId":  req.TabID,
			"url":    req.URL,
			"title":  "Extension Popup",
			"status": "loaded",
		}, nil
	})
	shell.onCall("browser.listExtensions", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{
			"extensions": []map[string]any{
				{
					"id":          "cjpalhdlnbpafiamejdnhcphjbkeiagm",
					"name":        "Blocked Ext",
					"version":     "1.0.0",
					"description": "Not allowed for AI",
					"enabled":     true,
					"allowAiChat": false,
					"hasPopup":    true,
					"hasOptions":  false,
				},
				{
					"id":          "abcdefghijklmnopabcdefghijklmnop",
					"name":        "Allowed Ext",
					"version":     "2.0.0",
					"description": "Allowed for AI",
					"enabled":     true,
					"allowAiChat": true,
					"hasPopup":    true,
					"hasOptions":  true,
				},
			},
		}, nil
	})
	shell.onCall("browser.triggerExtension", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(params, &req)
		if req.ID == "cjpalhdlnbpafiamejdnhcphjbkeiagm" {
			return nil, &rpc.ShellRPCError{
				Message: `Extension "Blocked Ext" is not enabled for AI Chat. Enable "Allow AI Chat" in Browser Extensions first.`,
			}
		}
		return map[string]any{
			"ok":     true,
			"id":     req.ID,
			"name":   "Allowed Ext",
			"action": "opened_popup",
			"url":    "chrome-extension://abcdefghijklmnopabcdefghijklmnop/popup.html",
			"tabId":  "tab-ext-popup",
		}, nil
	})

	mgr, err := browser.NewManager(browser.ManagerOptions{
		ResolveFile: func(context.Context, string, string) (string, string, error) {
			return "proj-1", "doc-1", nil
		},
		AppDataDir: dir,
		Backend:    backend,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	// Enable AI browser access so Manager.ListExtensions / TriggerExtension run.
	s := mgr.GetSettings()
	s.AllowAIAccess = true
	if _, err := mgr.UpdateSettings(s); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	exts, err := mgr.ListExtensions(context.Background())
	if err != nil {
		t.Fatalf("ListExtensions: %v", err)
	}
	if len(exts) != 2 || exts[0].AllowAIChat || !exts[1].AllowAIChat {
		t.Fatalf("unexpected extensions: %+v", exts)
	}

	// Triggering an extension with allowAiChat=false must fail with ErrAIDisabled.
	_, err = mgr.TriggerExtension(context.Background(), "cjpalhdlnbpafiamejdnhcphjbkeiagm")
	if err == nil || !strings.Contains(err.Error(), "not enabled for AI Chat") {
		t.Fatalf("expected AI Chat refusal, got %v", err)
	}

	// Triggering an opted-in extension succeeds.
	trig, err := mgr.TriggerExtension(context.Background(), "abcdefghijklmnopabcdefghijklmnop")
	if err != nil {
		t.Fatalf("TriggerExtension allowed: %v", err)
	}
	if !trig.OK || trig.Action != "opened_popup" || trig.TabID != "tab-ext-popup" {
		t.Fatalf("unexpected trigger result: %+v", trig)
	}

	// Electron -> Go browser.openExtensionTab opens a verified chrome-extension:// tab
	// while still refusing invalid/non-extension URLs.
	rawOpen := shell.sendRequest(t, "ext-open-1", "browser.openExtensionTab", map[string]any{
		"url": "chrome-extension://abcdefghijklmnopabcdefghijklmnop/popup.html",
	})
	var openResp struct {
		TabID string `json:"tabId"`
	}
	if err := json.Unmarshal(rawOpen, &openResp); err != nil {
		t.Fatalf("unmarshal openExtensionTab response: %v (raw=%s)", err, string(rawOpen))
	}
	if openResp.TabID == "" {
		t.Fatalf("expected non-empty tabId from browser.openExtensionTab, got %s", string(rawOpen))
	}

	rawBad := shell.sendRequest(t, "ext-open-2", "browser.openExtensionTab", map[string]any{
		"url": "https://example.com/not-an-extension",
	})
	if len(rawBad) != 0 && string(rawBad) != "null" {
		t.Fatalf("expected browser.openExtensionTab to reject non-extension URL with error (empty result), got %s", string(rawBad))
	}
}

func TestBackendExtensionPopupCDPAndClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	shell := newMockElectronShell(t)
	backend := electron.NewBackend(shell.bridge)
	dir := t.TempDir()

	extID := "abcdefghijklmnopabcdefghijklmnop"
	popupTabID := browser.BuildExtensionPopupTabID(extID)
	var stateMu sync.Mutex
	popupOpen := true
	allowAIChat := true
	var attachedTab, detachedTab, closedTab string
	shell.onCall("browser.init", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"chromiumVersion": "140.0.0.0"}, nil
	})
	shell.onCall("browser.shutdown", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.getAiExtensionPopup", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		stateMu.Lock()
		open := popupOpen && allowAIChat
		stateMu.Unlock()
		if !open {
			return map[string]any{"open": false}, nil
		}
		return map[string]any{
			"open":        true,
			"tabId":       popupTabID,
			"extensionId": extID,
			"name":        "Allowed Ext",
			"title":       "Allowed Popup",
			"url":         "chrome-extension://" + extID + "/popup.html",
			"allowAiChat": true,
		}, nil
	})
	shell.onCall("browser.cdpAttach", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			TabID string `json:"tabId"`
		}
		_ = json.Unmarshal(params, &req)
		stateMu.Lock()
		allowed := allowAIChat
		if allowed {
			attachedTab = req.TabID
		}
		stateMu.Unlock()
		if !allowed {
			return nil, &rpc.ShellRPCError{Message: "extension_ai_disabled: not allowed"}
		}
		return map[string]any{"ok": true, "tabId": req.TabID}, nil
	})
	shell.onCall("browser.cdpDetach", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			TabID string `json:"tabId"`
		}
		_ = json.Unmarshal(params, &req)
		stateMu.Lock()
		detachedTab = req.TabID
		stateMu.Unlock()
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.cdpSendCommand", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			TabID  string `json:"tabId"`
			Method string `json:"method"`
		}
		_ = json.Unmarshal(params, &req)
		if req.Method == "Runtime.evaluate" {
			return map[string]any{"result": map[string]any{"type": "string", "value": "hello-from-popup"}}, nil
		}
		return map[string]any{}, nil
	})
	shell.onCall("browser.closeTab", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var req struct {
			TabID string `json:"tabId"`
		}
		_ = json.Unmarshal(params, &req)
		stateMu.Lock()
		closedTab = req.TabID
		popupOpen = false
		stateMu.Unlock()
		return map[string]any{"ok": true}, nil
	})

	if err := backend.Init(ctx, browser.BackendConfig{ProfilesRoot: dir}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer func() { _ = backend.Shutdown(ctx) }()

	info, err := backend.GetAIExtensionPopup(ctx)
	if err != nil || !info.Open || info.TabID != popupTabID || !info.AllowAIChat {
		t.Fatalf("GetAIExtensionPopup = (%+v, %v)", info, err)
	}

	ep, err := backend.DevToolsEndpoint(ctx, popupTabID)
	if err != nil || ep != electron.ElectronTabEndpoint(popupTabID) {
		t.Fatalf("DevToolsEndpoint(%q) = (%q, %v)", popupTabID, ep, err)
	}

	evalRes, err := backend.Evaluate(ctx, popupTabID, browser.EvalRequest{
		Expression:    "'hello-from-popup'",
		ReturnByValue: true,
	})
	if err != nil || evalRes.Value != "hello-from-popup" {
		t.Fatalf("Evaluate popup = (%+v, %v)", evalRes, err)
	}
	stateMu.Lock()
	gotAttached := attachedTab
	stateMu.Unlock()
	if gotAttached != popupTabID {
		t.Fatalf("expected cdpAttach for %q, got %q", popupTabID, gotAttached)
	}

	if err := backend.CloseTab(ctx, popupTabID); err != nil {
		t.Fatalf("CloseTab popup: %v", err)
	}
	stateMu.Lock()
	gotClosed := closedTab
	_ = detachedTab
	stateMu.Unlock()
	if gotClosed != popupTabID {
		t.Fatalf("expected browser.closeTab for %q, got %q", popupTabID, gotClosed)
	}

	afterInfo, err := backend.GetAIExtensionPopup(ctx)
	if err != nil || afterInfo.Open {
		t.Fatalf("expected popup closed after CloseTab, got (%+v, %v)", afterInfo, err)
	}
}

func TestElectronBackendNativeBlobAndDataDownloads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	shell := newMockElectronShell(t)

	shell.onCall("browser.init", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.shutdown", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.openTab", func(json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"url": "https://faisanet.mib.com.mv/statements", "status": "loaded"}, nil
	})

	assetsDir := filepath.Join(t.TempDir(), ".edzet-assets")
	policy := browser.NewURLPolicy("http://127.0.0.1:41234")

	var (
		mu       sync.Mutex
		gotReqs  []browser.BeforeDownloadRequest
		gotUpds  []browser.DownloadUpdateEvent
		updReady = make(chan struct{}, 4)
	)

	be := electron.NewBackend(shell.bridge)
	if err := be.Init(ctx, browser.BackendConfig{
		EngineID:     browser.EngineChromium,
		ProfilesRoot: t.TempDir(),
		URLPolicy:    policy,
		OnBeforeDownload: func(req browser.BeforeDownloadRequest) (string, bool) {
			mu.Lock()
			gotReqs = append(gotReqs, req)
			mu.Unlock()
			name := browser.SanitizeDownloadFilename(req.SuggestedName, req.MimeType)
			return filepath.Join(assetsDir, name), true
		},
		OnDownloadUpdated: func(ev browser.DownloadUpdateEvent) {
			mu.Lock()
			gotUpds = append(gotUpds, ev)
			mu.Unlock()
			updReady <- struct{}{}
		},
	}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	defer func() { _ = be.Shutdown(ctx) }()

	if _, err := be.OpenTab(ctx, browser.OpenTabRequest{
		TabID: "tab-mib",
		URL:   "https://faisanet.mib.com.mv/statements",
	}); err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	// 1. blob:https://faisanet.mib.com.mv/... with extensionless UUID + text/csv mimeType
	rawBlob := shell.sendRequest(t, "dl-blob", "browser.beforeDownload", map[string]any{
		"tabId":         "tab-mib",
		"url":           "blob:https://faisanet.mib.com.mv/9f8e7d6c-5b4a-3210-fedc-ba9876543210",
		"pageUrl":       "https://faisanet.mib.com.mv/statements",
		"suggestedName": "9f8e7d6c-5b4a-3210-fedc-ba9876543210",
		"mimeType":      "text/csv",
	})
	var blobRes struct {
		Allow    bool   `json:"allow"`
		DestPath string `json:"destPath"`
	}
	if err := json.Unmarshal(rawBlob, &blobRes); err != nil || !blobRes.Allow || filepath.Base(blobRes.DestPath) != "9f8e7d6c-5b4a-3210-fedc-ba9876543210.csv" {
		t.Fatalf("unexpected blob beforeDownload response: %s", rawBlob)
	}

	// 2. data:text/csv,... from allowed page
	rawData := shell.sendRequest(t, "dl-data", "browser.beforeDownload", map[string]any{
		"tabId":         "tab-mib",
		"url":           "data:text/csv;charset=utf-8,Date,Amount%0A2026-01-01,100",
		"pageUrl":       "https://faisanet.mib.com.mv/statements",
		"suggestedName": "statement",
		"mimeType":      "text/csv",
	})
	var dataRes struct {
		Allow    bool   `json:"allow"`
		DestPath string `json:"destPath"`
	}
	if err := json.Unmarshal(rawData, &dataRes); err != nil || !dataRes.Allow || filepath.Base(dataRes.DestPath) != "statement.csv" {
		t.Fatalf("unexpected data beforeDownload response: %s", rawData)
	}

	// 3. Blocked blob:http://127.0.0.1:41234/... and blob:null return allow=false, state=blocked, error
	for _, bad := range []string{
		"blob:http://127.0.0.1:41234/secret",
		"blob:null/1234",
		"blob:file:///etc/passwd",
		"file:///etc/passwd",
	} {
		rawBad := shell.sendRequest(t, "dl-bad-"+bad, "browser.beforeDownload", map[string]any{
			"tabId":         "tab-mib",
			"url":           bad,
			"pageUrl":       "https://faisanet.mib.com.mv/statements",
			"suggestedName": "bad.csv",
		})
		var badRes struct {
			Allow bool   `json:"allow"`
			State string `json:"state"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rawBad, &badRes); err != nil || badRes.Allow || badRes.State != "blocked" || badRes.Error == "" {
			t.Fatalf("expected blocked response for %q, got %s", bad, rawBad)
		}
	}

	// 4. downloadUpdated forwards filename, mimeType, state, and error
	shell.sendNotification(t, "browser.downloadUpdated", map[string]any{
		"tabId":         "tab-mib",
		"fullPath":      "",
		"filename":      "bad.csv",
		"mimeType":      "text/csv",
		"state":         "blocked",
		"receivedBytes": 0,
		"error":         "Download URL blocked by policy",
	})
	select {
	case <-updReady:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for downloadUpdated")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(gotReqs) != 2 || gotReqs[0].MimeType != "text/csv" || gotReqs[0].PageURL != "https://faisanet.mib.com.mv/statements" {
		t.Fatalf("unexpected OnBeforeDownload requests: %+v", gotReqs)
	}
	if len(gotUpds) != 1 || gotUpds[0].State != "blocked" || gotUpds[0].Filename != "bad.csv" || gotUpds[0].Error != "Download URL blocked by policy" {
		t.Fatalf("unexpected OnDownloadUpdated event: %+v", gotUpds)
	}
}
