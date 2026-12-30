package electron_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/browser"
	"edzet/internal/browser/adblock"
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

	err := be.Init(ctx, browser.BackendConfig{
		EngineID:     browser.EngineChromium,
		ProfilesRoot: "/tmp/edzet-profiles",
		URLPolicy:    policy,
		OnTabEvent: func(ev browser.TabEvent) {
			tabEventCh <- ev
		},
		OnPopupRequested: func(req browser.PopupRequest) {
			popupCh <- req
		},
		OnAdBlockCheck: func(tabID, reqURL, pageURL, resourceType string) bool {
			return strings.Contains(reqURL, "doubleclick.net")
		},
		OnBeforeDownload: func(tabID, downloadURL, suggestedName string) (string, bool) {
			return "/tmp/vault/assets/" + suggestedName, true
		},
		OnDownloadUpdated: func(tabID, fullPath, state string, receivedBytes int64) {
			downloadUpdCh <- state + ":" + fullPath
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

	// Incoming Electron -> Go adBlockCheck request (ad URL blocked, loopback MCP blocked, normal URL allowed).
	rawBlocked := shell.sendRequest(t, "ab-1", "browser.adBlockCheck", map[string]any{
		"tabId":        "tab-1",
		"url":          "https://pagead.doubleclick.net/ad.js",
		"resourceType": "script",
	})
	var abRes struct{ Block bool }
	if err := json.Unmarshal(rawBlocked, &abRes); err != nil || !abRes.Block {
		t.Fatalf("expected ad URL to be blocked, got %s", rawBlocked)
	}

	rawLoopback := shell.sendRequest(t, "ab-2", "browser.adBlockCheck", map[string]any{
		"tabId": "tab-1",
		"url":   "http://127.0.0.1:41234/mcp",
	})
	if err := json.Unmarshal(rawLoopback, &abRes); err != nil || !abRes.Block {
		t.Fatalf("expected blocked loopback URL to be blocked, got %s", rawLoopback)
	}

	rawAllowed := shell.sendRequest(t, "ab-3", "browser.adBlockCheck", map[string]any{
		"tabId": "tab-1",
		"url":   "https://edzet.com/app.js",
	})
	if err := json.Unmarshal(rawAllowed, &abRes); err != nil || abRes.Block {
		t.Fatalf("expected normal URL to be allowed, got %s", rawAllowed)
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
	if err := json.Unmarshal(rawDl, &dlRes); err != nil || !dlRes.Allow || dlRes.DestPath != "/tmp/vault/assets/report.pdf" {
		t.Fatalf("unexpected beforeDownload response: %s", rawDl)
	}

	shell.sendNotification(t, "browser.downloadUpdated", map[string]any{
		"tabId":         "tab-1",
		"fullPath":      "/tmp/vault/assets/report.pdf",
		"state":         "completed",
		"receivedBytes": 4096,
	})
	select {
	case got := <-downloadUpdCh:
		if got != "completed:/tmp/vault/assets/report.pdf" {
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

func TestElectronBackendAdBlockSnapshotPushReconnectAndBatchTelemetry(t *testing.T) {
	shell := newMockElectronShell(t)
	be := electron.NewBackend(shell.bridge)

	snapshotCh := make(chan adblock.CompiledSnapshot, 16)
	shell.onCall("browser.init", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.openTab", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]any{"url": p.URL, "status": "loaded"}, nil
	})
	shell.onCall("browser.setVisible", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.setBounds", func(_ json.RawMessage) (any, *rpc.ShellRPCError) {
		return map[string]any{"ok": true}, nil
	})
	shell.onCall("browser.setAdBlockSnapshot", func(params json.RawMessage) (any, *rpc.ShellRPCError) {
		var snap adblock.CompiledSnapshot
		if err := json.Unmarshal(params, &snap); err != nil {
			return nil, &rpc.ShellRPCError{Code: "bad_params", Message: err.Error()}
		}
		snapshotCh <- snap
		return map[string]any{"ok": true, "version": snap.Version}, nil
	})

	waitSnap := func(label string, pred func(adblock.CompiledSnapshot) bool) adblock.CompiledSnapshot {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case snap := <-snapshotCh:
				if pred(snap) {
					return snap
				}
			case <-deadline:
				t.Fatalf("timed out waiting for adBlock snapshot: %s", label)
			}
		}
	}

	mgr, err := browser.NewManager(browser.ManagerOptions{
		AppDataDir: t.TempDir(),
		Backend:    be,
		ResolveFile: func(_ context.Context, project, doc string) (string, string, error) {
			if project == "" {
				project = "proj-1"
			}
			if doc == "" {
				doc = "doc-1"
			}
			return project, doc, nil
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer func() { _ = mgr.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Opening the first tab initializes Electron backend and pushes initial ad-block snapshot.
	tab, err := mgr.OpenTab(ctx, browser.OpenTabOptions{
		URL: "https://news.example.com/article",
	})
	if err != nil {
		t.Fatalf("OpenTab: %v", err)
	}

	initSnap := waitSnap("initial snapshot", func(s adblock.CompiledSnapshot) bool {
		return s.Version >= 1 && s.Enabled
	})
	if len(initSnap.PlainBlockDomains) < 100 {
		t.Fatalf("expected curated PlainBlockDomains in initial snapshot, got %d", len(initSnap.PlainBlockDomains))
	}

	// SetAdBlockEnabled(false) pushes disabled snapshot with higher version.
	if _, err := mgr.SetAdBlockEnabled(ctx, false); err != nil {
		t.Fatalf("SetAdBlockEnabled(false): %v", err)
	}
	disabledSnap := waitSnap("disabled snapshot", func(s adblock.CompiledSnapshot) bool {
		return s.Version > initSnap.Version && !s.Enabled
	})

	// Re-enable ad blocking.
	if _, err := mgr.SetAdBlockEnabled(ctx, true); err != nil {
		t.Fatalf("SetAdBlockEnabled(true): %v", err)
	}
	enabledSnap := waitSnap("re-enabled snapshot", func(s adblock.CompiledSnapshot) bool {
		return s.Version > disabledSnap.Version && s.Enabled
	})

	// Pause site via ToggleAdBlockSite -> allowlist updated and pushed.
	if _, err := mgr.ToggleAdBlockSite(ctx, "https://news.example.com/article"); err != nil {
		t.Fatalf("ToggleAdBlockSite(pause): %v", err)
	}
	pausedSnap := waitSnap("paused site snapshot", func(s adblock.CompiledSnapshot) bool {
		return s.Version > enabledSnap.Version && len(s.Allowlist) == 1 && s.Allowlist[0] == "news.example.com"
	})

	// Resume site via ToggleAdBlockSite -> allowlist cleared and pushed.
	if _, err := mgr.ToggleAdBlockSite(ctx, "news.example.com"); err != nil {
		t.Fatalf("ToggleAdBlockSite(resume): %v", err)
	}
	resumedSnap := waitSnap("resumed site snapshot", func(s adblock.CompiledSnapshot) bool {
		return s.Version > pausedSnap.Version && len(s.Allowlist) == 0
	})

	// Direct LoadRules on adblock.Engine triggers snapshot push automatically.
	mgr.AdBlock().LoadRules("||custom-live-tracker.example.test^\n")
	customSnap := waitSnap("custom LoadRules snapshot", func(s adblock.CompiledSnapshot) bool {
		if s.Version <= resumedSnap.Version {
			return false
		}
		for _, d := range s.PlainBlockDomains {
			if d == "custom-live-tracker.example.test" {
				return true
			}
		}
		return false
	})

	// Electron can also pull the current snapshot via browser.getAdBlockSnapshot.
	rawPulled := shell.sendRequest(t, "snap-pull-1", "browser.getAdBlockSnapshot", map[string]any{})
	var pulled adblock.CompiledSnapshot
	if err := json.Unmarshal(rawPulled, &pulled); err != nil {
		t.Fatalf("unmarshal browser.getAdBlockSnapshot: %v", err)
	}
	if pulled.Version != customSnap.Version || !pulled.Enabled {
		t.Fatalf("pulled snapshot mismatch: got v=%d enabled=%v, want v=%d enabled=true", pulled.Version, pulled.Enabled, customSnap.Version)
	}

	// Batched blocked-request telemetry updates adblock.Engine.BlockedCount & GetAdBlockStatus.
	shell.sendNotification(t, "browser.adBlockBlockedBatch", map[string]any{
		"counts": map[string]int{
			tab.ID:        7,
			"unknown-tab": 99,
			"":            5,
		},
	})
	shell.sendNotification(t, "browser.adBlockBlockedBatch", map[string]any{
		"counts": map[string]int{
			tab.ID: 5,
		},
	})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mgr.AdBlock().BlockedCount(tab.ID) == 12 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := mgr.AdBlock().BlockedCount(tab.ID); got != 12 {
		t.Fatalf("BlockedCount(%q) = %d, want 12", tab.ID, got)
	}
	if got := mgr.AdBlock().BlockedCount("unknown-tab"); got != 0 {
		t.Fatalf("unknown-tab should be ignored, got BlockedCount=%d", got)
	}
	if st := mgr.GetAdBlockStatus(tab.ID); st.BlockedCount != 12 {
		t.Fatalf("GetAdBlockStatus(%q).BlockedCount = %d, want 12", tab.ID, st.BlockedCount)
	}

	// Simulate ShellBridge disconnect and reconnect: backend must automatically re-push snapshot.
	_ = shell.conn.Close(websocket.StatusNormalClosure, "test reconnect")
	disconnectDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(disconnectDeadline) && shell.bridge.Connected() {
		time.Sleep(15 * time.Millisecond)
	}
	if shell.bridge.Connected() {
		t.Fatal("expected shell bridge to observe disconnect")
	}
	// Give the reconnect watcher a tick to observe disconnect and enter WaitConnected.
	time.Sleep(120 * time.Millisecond)

	wsURL := "ws" + strings.TrimPrefix(shell.server.URL, "http")
	conn2, _, err := websocket.Dial(shell.ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {shell.bridge.Token()}},
	})
	if err != nil {
		t.Fatalf("redial mock shell WS: %v", err)
	}
	t.Cleanup(func() { _ = conn2.CloseNow() })

	// Read frames on the reconnected WebSocket and reply to browser.setAdBlockSnapshot and shutdown.
	reconnectedSnapCh := make(chan adblock.CompiledSnapshot, 2)
	go func() {
		for {
			_, data, readErr := conn2.Read(shell.ctx)
			if readErr != nil {
				return
			}
			var msg struct {
				ID     string          `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			if msg.Method == "browser.setAdBlockSnapshot" {
				var snap adblock.CompiledSnapshot
				if err := json.Unmarshal(msg.Params, &snap); err == nil {
					reconnectedSnapCh <- snap
				}
			}
			if msg.Method != "" && msg.ID != "" {
				reply, _ := json.Marshal(map[string]any{"id": msg.ID, "result": map[string]any{"ok": true}})
				_ = conn2.Write(shell.ctx, websocket.MessageText, reply)
			}
		}
	}()

	select {
	case snap := <-reconnectedSnapCh:
		if snap.Version != customSnap.Version || !snap.Enabled {
			t.Fatalf("reconnected snapshot mismatch: got v=%d enabled=%v, want v=%d", snap.Version, snap.Enabled, customSnap.Version)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for automatic browser.setAdBlockSnapshot push after reconnect")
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
