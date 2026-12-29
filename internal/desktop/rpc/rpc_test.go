package rpc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/desktop"
	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
)

type sampleService struct {
	gate *desktop.CoreGate
}

type samplePayload struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func (s *sampleService) Echo(ctx context.Context, text string, count int, optional *string) (samplePayload, error) {
	if err := s.gate.RequireCore(ctx); err != nil {
		return samplePayload{}, err
	}
	suffix := ""
	if optional != nil {
		suffix = *optional
	}
	return samplePayload{ID: "echo", Text: strings.Repeat(text, count) + suffix}, nil
}

func (s *sampleService) NoContext(a, b int) int {
	return a + b
}

func (s *sampleService) VoidMethod(ctx context.Context) error {
	return s.gate.RequireCore(ctx)
}

func (s *sampleService) FailDomain(ctx context.Context) (string, error) {
	if err := s.gate.RequireCore(ctx); err != nil {
		return "", err
	}
	return "", &model.Error{Code: model.ErrNotFound, Message: "document not found"}
}

func (s *sampleService) FailInternal(ctx context.Context) error {
	if err := s.gate.RequireCore(ctx); err != nil {
		return err
	}
	return errors.New("sqlite3: /secret/path/db locked")
}

func (s *sampleService) JoinVariadic(ctx context.Context, sep string, parts ...string) (string, error) {
	if err := s.gate.RequireCore(ctx); err != nil {
		return "", err
	}
	return strings.Join(parts, sep), nil
}

func marshalTestWorkspaceError(err error) []byte {
	var domain *model.Error
	if !errors.As(err, &domain) {
		domain = &model.Error{Code: model.ErrUnavailable, Message: "workspace operation failed"}
	}
	data, _ := json.Marshal(domain)
	return data
}

func startTestServer(t *testing.T) (*rpc.Server, *desktop.CoreGate, string) {
	t.Helper()
	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	gate.ArmWindow()

	assets := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>Edzet</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('edzet');")},
	}

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate:     gate,
		AssetHandler: rpc.SPAFileServer(assets),
		AssetMiddleware: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/edzet-media/test.txt" {
					rw.Header().Set("Content-Type", "text/plain")
					_, _ = rw.Write([]byte("media-ok"))
					return
				}
				next.ServeHTTP(rw, r)
			})
		},
		MarshalError: marshalTestWorkspaceError,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	if err := srv.RegisterService(&sampleService{gate: gate}); err != nil {
		t.Fatal(err)
	}

	// Redeem core token once via bootstrap endpoint.
	resp, err := http.Post(srv.URL()+desktop.CoreBootstrapPath, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("bootstrap failed: %d %s", resp.StatusCode, body)
	}
	var boot struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&boot); err != nil || len(boot.Token) != 64 {
		t.Fatalf("invalid bootstrap token response: %v %q", err, boot.Token)
	}
	return srv, gate, boot.Token
}

func postRPC(t *testing.T, baseURL, token string, payload any) *http.Response {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+rpc.RPCCallPath, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(desktop.CoreCapabilityHeader, token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestRPCDispatchAndCoreGate(t *testing.T) {
	srv, _, token := startTestServer(t)

	// 1. Missing token is rejected by CoreGate with 403.
	resp := postRPC(t, srv.URL(), "", map[string]any{
		"service": "sampleService",
		"method":  "Echo",
		"args":    []any{"hi", 2, nil},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing token: got %d, want 403", resp.StatusCode)
	}

	// 2. Wrong token is rejected with 403.
	resp = postRPC(t, srv.URL(), strings.Repeat("f", 64), map[string]any{
		"service": "sampleService",
		"method":  "Echo",
		"args":    []any{"hi", 2, nil},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong token: got %d, want 403", resp.StatusCode)
	}

	// 3. Valid token calls service method with context injected and CoreGate verified.
	resp = postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "Echo",
		"args":    []any{"ha", 3, "!"},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("Echo failed: %d %s", resp.StatusCode, body)
	}
	var got samplePayload
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "echo" || got.Text != "hahaha!" {
		t.Fatalf("Echo result = %+v, want {echo hahaha!}", got)
	}

	// 4. Omitted trailing optional arg defaults to zero value (nil *string).
	resp2 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "Echo",
		"args":    []any{"ok", 2},
	})
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("Echo omitted arg: got %d", resp2.StatusCode)
	}
	var got2 samplePayload
	if err := json.NewDecoder(resp2.Body).Decode(&got2); err != nil {
		t.Fatal(err)
	}
	if got2.Text != "okok" {
		t.Fatalf("Echo omitted arg text = %q, want okok", got2.Text)
	}

	// 5. Method without context.Context works.
	resp3 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "NoContext",
		"args":    []any{19, 23},
	})
	defer resp3.Body.Close()
	var sum int
	if err := json.NewDecoder(resp3.Body).Decode(&sum); err != nil || sum != 42 {
		t.Fatalf("NoContext = %d (err=%v), want 42", sum, err)
	}

	// 6. Void method returning nil error responds with JSON null.
	resp4 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "VoidMethod",
		"args":    []any{},
	})
	defer resp4.Body.Close()
	voidBody, _ := io.ReadAll(resp4.Body)
	if resp4.StatusCode != http.StatusOK || strings.TrimSpace(string(voidBody)) != "null" {
		t.Fatalf("VoidMethod = %d %q, want 200 null", resp4.StatusCode, string(voidBody))
	}

	// 7. Variadic method works.
	resp5 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "JoinVariadic",
		"args":    []any{"-", "a", "b", "c"},
	})
	defer resp5.Body.Close()
	var joined string
	if err := json.NewDecoder(resp5.Body).Decode(&joined); err != nil || joined != "a-b-c" {
		t.Fatalf("JoinVariadic = %q (err=%v), want a-b-c", joined, err)
	}
}

func TestRPCErrorMarshaling(t *testing.T) {
	srv, _, token := startTestServer(t)

	// Domain *model.Error preserves code and message in cause.
	resp := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "FailDomain",
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("FailDomain status = %d, want 500", resp.StatusCode)
	}
	var errResp struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Cause   struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"cause"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Kind != "RuntimeError" || errResp.Cause.Code != string(model.ErrNotFound) || errResp.Cause.Message != "document not found" || errResp.Message != "document not found" {
		t.Fatalf("unexpected domain error envelope: %+v", errResp)
	}

	// Non-domain error is sanitized by MarshalError and never leaks raw path.
	resp2 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "FailInternal",
	})
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)
	if resp2.StatusCode != http.StatusInternalServerError {
		t.Fatalf("FailInternal status = %d, want 500", resp2.StatusCode)
	}
	if strings.Contains(string(body2), "/secret/path") {
		t.Fatalf("internal error leaked secret path: %s", body2)
	}
	var errResp2 struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
		Cause   struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"cause"`
	}
	if err := json.Unmarshal(body2, &errResp2); err != nil {
		t.Fatal(err)
	}
	if errResp2.Kind != "RuntimeError" || errResp2.Cause.Code != string(model.ErrUnavailable) || errResp2.Cause.Message != "workspace operation failed" {
		t.Fatalf("unexpected internal error envelope: %+v", errResp2)
	}

	// Unknown method returns 404 ReferenceError.
	resp3 := postRPC(t, srv.URL(), token, map[string]any{
		"service": "sampleService",
		"method":  "DoesNotExist",
	})
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown method status = %d, want 404", resp3.StatusCode)
	}
}

func TestServerAssetsAndHandshake(t *testing.T) {
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	if !strings.HasPrefix(hs.URL, "http://127.0.0.1:") {
		t.Fatalf("unexpected handshake URL: %q", hs.URL)
	}
	if !strings.HasPrefix(hs.ShellWS, "ws://127.0.0.1:") || !strings.HasSuffix(hs.ShellWS, rpc.ShellWSPath) {
		t.Fatalf("unexpected handshake ShellWS: %q", hs.ShellWS)
	}
	if len(hs.ShellToken) != 64 {
		t.Fatalf("unexpected shell token length: %d", len(hs.ShellToken))
	}

	// AssetMiddleware handles /edzet-media/test.txt.
	resp, err := http.Get(srv.URL() + "/edzet-media/test.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "media-ok" {
		t.Fatalf("media middleware: %d %q", resp.StatusCode, string(body))
	}

	// SPA fallback serves index.html for client routes.
	resp2, err := http.Get(srv.URL() + "/projects/123")
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || !strings.Contains(string(body2), "Edzet") {
		t.Fatalf("SPA fallback: %d %q", resp2.StatusCode, string(body2))
	}
}

func TestEventHubAuthAndBidirectionalEvents(t *testing.T) {
	srv, _, token := startTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath

	// 1. Invalid token in first auth frame closes with StatusPolicyViolation.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	badConn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	badAuth, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      strings.Repeat("0", 64),
		"windowName": "attacker",
	})
	if err := badConn.Write(ctx, websocket.MessageText, badAuth); err != nil {
		t.Fatalf("write bad auth: %v", err)
	}
	_, _, readErr := badConn.Read(ctx)
	if status := websocket.CloseStatus(readErr); status != websocket.StatusPolicyViolation {
		t.Fatalf("expected StatusPolicyViolation on bad token, got status=%v err=%v", status, readErr)
	}
	_ = badConn.CloseNow()

	// 2. Valid token receives ready frame, receives Go->client emits, and sends client->Go emits.
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	defer conn.CloseNow()

	goodAuth, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      token,
		"windowName": "main",
	})
	if err := conn.Write(ctx, websocket.MessageText, goodAuth); err != nil {
		t.Fatalf("write good auth: %v", err)
	}
	_, readyRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read ready: %v", err)
	}
	var readyFrame struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(readyRaw, &readyFrame); err != nil || readyFrame.Type != "ready" {
		t.Fatalf("expected ready frame, got %s", readyRaw)
	}

	// Subscribe Go-side listener for Go->Go and Client->Go events.
	goGotCh := make(chan rpc.Event, 2)
	unsub := srv.Events().On("workspace:changed", func(ev rpc.Event) {
		goGotCh <- ev
	})
	defer unsub()

	clientEmitCh := make(chan rpc.Event, 1)
	unsubClient := srv.Events().On("remote:opened", func(ev rpc.Event) {
		clientEmitCh <- ev
	})
	defer unsubClient()

	// Go -> WS client & Go listener.
	cancelled := srv.Events().Emit("workspace:changed", map[string]any{"operation": "save", "id": "doc-1"})
	if cancelled {
		t.Fatal("Emit returned true (cancelled), want false")
	}

	_, evRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read outbound event: %v", err)
	}
	var outbound struct {
		Type string         `json:"type"`
		Name string         `json:"name"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(evRaw, &outbound); err != nil {
		t.Fatalf("decode outbound event: %v", err)
	}
	if outbound.Type != "event" || outbound.Name != "workspace:changed" || outbound.Data["id"] != "doc-1" {
		t.Fatalf("unexpected outbound event: %+v", outbound)
	}

	select {
	case ev := <-goGotCh:
		if ev.Name != "workspace:changed" || ev.Sender != "" {
			t.Fatalf("unexpected Go-side event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Go-side listener")
	}

	// WS client -> Go listener (with Sender == windowName).
	inbound, _ := json.Marshal(map[string]any{
		"type": "emit",
		"name": "remote:opened",
		"data": map[string]any{"requestId": "req-1", "opened": true},
	})
	if err := conn.Write(ctx, websocket.MessageText, inbound); err != nil {
		t.Fatalf("write inbound emit: %v", err)
	}

	select {
	case ev := <-clientEmitCh:
		m, ok := ev.Data.(map[string]any)
		if !ok || ev.Sender != "main" || m["requestId"] != "req-1" || m["opened"] != true {
			t.Fatalf("unexpected inbound event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inbound client event")
	}
}

func TestShellBridgeAuthAndRoundtrips(t *testing.T) {
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Unauthorized WebSocket upgrade is rejected with 403.
	_, resp, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {"wrong-token"}},
	})
	if err == nil {
		t.Fatal("expected shell WS dial with wrong token to fail")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid shell token, got resp=%v err=%v", resp, err)
	}

	// Register Go-side request & notification handlers before Electron connects.
	srv.Shell().HandleRequest("browser.adBlockCheck", func(_ context.Context, params json.RawMessage) (any, error) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]bool{"block": strings.Contains(p.URL, "ads.example")}, nil
	})
	openURLCh := make(chan string, 1)
	srv.Shell().HandleNotification("app.openUrl", func(params json.RawMessage) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		openURLCh <- p.URL
	})

	// 2. Connect mock Electron shell client with valid X-Edzet-Shell-Token.
	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell WS: %v", err)
	}
	defer shellConn.CloseNow()

	if err := srv.Shell().WaitConnected(ctx); err != nil {
		t.Fatalf("WaitConnected: %v", err)
	}

	notifyRecvCh := make(chan string, 1)
	electronRespCh := make(chan json.RawMessage, 1)
	printHTMLCh := make(chan string, 1)

	// Mock Electron loop: responds to Go -> Electron calls, captures Go -> Electron notifications,
	// and forwards responses to Electron -> Go requests.
	go func() {
		for {
			_, data, err := shellConn.Read(ctx)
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
				electronRespCh <- msg.Result
				continue
			}
			if msg.ID == "" {
				notifyRecvCh <- msg.Method
				continue
			}
			var result any
			switch msg.Method {
			case "dialog.openFile":
				result = map[string]any{"paths": []string{"/tmp/note.edzet"}}
			case "dialog.saveFile":
				result = map[string]any{"path": "/tmp/out.pdf"}
			case "window.show", "window.hide", "window.close", "app.quit", "shell.openExternal":
				result = map[string]any{"ok": true}
			case "shell.getDefaultBrowserStatus":
				result = map[string]any{"isDefault": true, "supported": true, "platform": "darwin"}
			case "shell.setAsDefaultBrowser":
				result = map[string]any{"isDefault": false, "openedSettings": true}
			case "print.html":
				var p struct {
					HTML string `json:"html"`
				}
				_ = json.Unmarshal(msg.Params, &p)
				printHTMLCh <- p.HTML
				result = map[string]any{"ok": true}
			default:
				result = map[string]any{"echo": msg.Method}
			}
			reply, _ := json.Marshal(map[string]any{"id": msg.ID, "result": result})
			_ = shellConn.Write(ctx, websocket.MessageText, reply)
		}
	}()

	// 3. Go -> Electron Call convenience methods.
	paths, err := srv.Shell().OpenFileDialog(ctx, rpc.OpenFileDialogOptions{Title: "Pick", CanChooseFiles: true})
	if err != nil || len(paths) != 1 || paths[0] != "/tmp/note.edzet" {
		t.Fatalf("OpenFileDialog = %v, %v", paths, err)
	}
	saved, err := srv.Shell().SaveFileDialog(ctx, rpc.SaveFileDialogOptions{Filename: "out.pdf"})
	if err != nil || saved != "/tmp/out.pdf" {
		t.Fatalf("SaveFileDialog = %q, %v", saved, err)
	}
	if err := srv.Shell().OpenExternal(ctx, "https://edzet.com"); err != nil {
		t.Fatalf("OpenExternal: %v", err)
	}
	defStatus, err := srv.Shell().GetDefaultBrowserStatus(ctx)
	if err != nil || !defStatus.IsDefault || !defStatus.Supported || defStatus.Platform != "darwin" {
		t.Fatalf("GetDefaultBrowserStatus = (%+v, %v)", defStatus, err)
	}
	setDefRes, err := srv.Shell().SetAsDefaultBrowser(ctx)
	if err != nil || setDefRes.IsDefault || !setDefRes.OpenedSettings {
		t.Fatalf("SetAsDefaultBrowser = (%+v, %v)", setDefRes, err)
	}
	if err := srv.Shell().ShowWindow(ctx); err != nil {
		t.Fatalf("ShowWindow: %v", err)
	}
	if err := srv.Shell().HideWindow(ctx); err != nil {
		t.Fatalf("HideWindow: %v", err)
	}
	if err := srv.Shell().PrintHTML(ctx, "<html><body>Print Me</body></html>"); err != nil {
		t.Fatalf("PrintHTML: %v", err)
	}
	select {
	case gotHTML := <-printHTMLCh:
		if gotHTML != "<html><body>Print Me</body></html>" {
			t.Fatalf("print.html received %q", gotHTML)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for print.html payload")
	}

	// 4. Go -> Electron Notify.
	if err := srv.Shell().Notify("window.setTitle", map[string]string{"title": "Edzet"}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
	select {
	case m := <-notifyRecvCh:
		if m != "window.setTitle" {
			t.Fatalf("received notify method %q, want window.setTitle", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Go->Electron notification")
	}

	// 5. Electron -> Go Request.
	reqFrame, _ := json.Marshal(map[string]any{
		"id":     "el-1",
		"method": "browser.adBlockCheck",
		"params": map[string]any{"url": "https://ads.example/banner.js"},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, reqFrame); err != nil {
		t.Fatalf("write electron request: %v", err)
	}
	select {
	case rawRes := <-electronRespCh:
		var parsed struct {
			Block bool `json:"block"`
		}
		if err := json.Unmarshal(rawRes, &parsed); err != nil || !parsed.Block {
			t.Fatalf("unexpected adBlockCheck response: %s", rawRes)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Electron->Go request response")
	}

	// 6. Electron -> Go Notification.
	notifFrame, _ := json.Marshal(map[string]any{
		"method": "app.openUrl",
		"params": map[string]any{"url": "edzet://oauth/callback?code=123"},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, notifFrame); err != nil {
		t.Fatalf("write electron notification: %v", err)
	}
	select {
	case gotURL := <-openURLCh:
		if gotURL != "edzet://oauth/callback?code=123" {
			t.Fatalf("openUrl = %q", gotURL)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Electron->Go notification")
	}
}
