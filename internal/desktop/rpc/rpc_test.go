package rpc_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/canvas"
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

type blockingService struct {
	gate    *desktop.CoreGate
	release chan struct{}
	entered chan struct{}
}

func (s *blockingService) Slow(ctx context.Context) (string, error) {
	if err := s.gate.RequireCore(ctx); err != nil {
		return "", err
	}
	select {
	case s.entered <- struct{}{}:
	default:
	}
	select {
	case <-s.release:
		return "slow-done", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (s *blockingService) Fast(ctx context.Context, label string) (string, error) {
	if err := s.gate.RequireCore(ctx); err != nil {
		return "", err
	}
	return "fast:" + label, nil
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
	srv.Shell().HandleRequest("browser.urlCheck", func(_ context.Context, params json.RawMessage) (any, error) {
		var p struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(params, &p)
		return map[string]bool{"block": strings.Contains(p.URL, "blocked.example")}, nil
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
		"method": "browser.urlCheck",
		"params": map[string]any{"url": "https://blocked.example/resource.js"},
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
			t.Fatalf("unexpected urlCheck response: %s", rawRes)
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

func TestRPCConcurrentCallsDoNotBlockEachOther(t *testing.T) {
	srv, gate, token := startTestServer(t)
	bsvc := &blockingService{
		gate:    gate,
		release: make(chan struct{}),
		entered: make(chan struct{}, 8),
	}
	if err := srv.RegisterService(bsvc); err != nil {
		t.Fatal(err)
	}

	const slowCount = 4
	var wg sync.WaitGroup
	slowErrs := make(chan error, slowCount)
	for range slowCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp := postRPC(t, srv.URL(), token, map[string]any{
				"service": "blockingService",
				"method":  "Slow",
			})
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				slowErrs <- errors.New("slow RPC returned non-200")
			}
		}()
	}

	// Wait for all slow RPCs to be actively blocked inside the service method.
	for range slowCount {
		select {
		case <-bsvc.entered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for slow RPCs to enter handler")
		}
	}

	// Fast RPCs must complete immediately while slow RPCs are in flight.
	fastDone := make(chan error, 1)
	go func() {
		resp := postRPC(t, srv.URL(), token, map[string]any{
			"service": "blockingService",
			"method":  "Fast",
			"args":    []any{"cancel-subagent"},
		})
		defer resp.Body.Close()
		var got string
		if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
			fastDone <- err
			return
		}
		if got != "fast:cancel-subagent" {
			fastDone <- errors.New("unexpected fast RPC response: " + got)
			return
		}
		fastDone <- nil
	}()

	select {
	case err := <-fastDone:
		if err != nil {
			t.Fatalf("fast RPC failed while slow RPCs blocked: %v", err)
		}
	case <-time.After(1 * time.Second):
		close(bsvc.release)
		t.Fatal("fast RPC was blocked by concurrent slow RPCs")
	}

	close(bsvc.release)
	wg.Wait()
	close(slowErrs)
	for err := range slowErrs {
		t.Fatal(err)
	}
}

func TestEventHubPriorityLaneSurvivesStreamingFlood(t *testing.T) {
	srv, _, token := startTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	defer conn.CloseNow()

	authFrame, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      token,
		"windowName": "main",
	})
	if err := conn.Write(ctx, websocket.MessageText, authFrame); err != nil {
		t.Fatalf("write auth: %v", err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatalf("read ready: %v", err)
	}

	// Flood 2,500 non-terminal ai:run streaming events without reading from WS,
	// interleaving critical lifecycle events that must never be dropped.
	emitStart := time.Now()
	for i := range 2500 {
		srv.Events().Emit("ai:run", map[string]any{
			"runId":    "run-1",
			"kind":     "response",
			"sequence": i + 1,
			"text":     strings.Repeat("x", 256),
		})
		if i == 500 {
			srv.Events().Emit("chat:subagent", map[string]any{"taskId": "sub-1", "status": "cancelled"})
		}
		if i == 1500 {
			srv.Events().Emit("recorder:state", map[string]any{"state": "idle"})
		}
	}
	srv.Events().Emit("ai:run", map[string]any{
		"runId":    "run-1",
		"kind":     "status",
		"status":   "cancelled",
		"sequence": 2501,
	})
	if elapsed := time.Since(emitStart); elapsed > 3*time.Second {
		t.Fatalf("Emit blocked during streaming flood: %v", elapsed)
	}

	// Read frames and verify all critical events arrive without being dropped
	// (and ahead of the remaining streaming backlog).
	sawSubagent := false
	sawRecorder := false
	sawTerminal := false
	readCount := 0
	for !(sawSubagent && sawRecorder && sawTerminal) {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read event after %d frames: %v (subagent=%v recorder=%v terminal=%v)",
				readCount, err, sawSubagent, sawRecorder, sawTerminal)
		}
		readCount++
		var frame struct {
			Type string         `json:"type"`
			Name string         `json:"name"`
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(raw, &frame); err != nil {
			continue
		}
		switch frame.Name {
		case "chat:subagent":
			if frame.Data["taskId"] == "sub-1" && frame.Data["status"] == "cancelled" {
				sawSubagent = true
			}
		case "recorder:state":
			if frame.Data["state"] == "idle" {
				sawRecorder = true
			}
		case "ai:run":
			if frame.Data["kind"] == "status" && frame.Data["status"] == "cancelled" {
				sawTerminal = true
			}
		}
		if readCount > 2600 {
			t.Fatalf("critical events were dropped during flood (subagent=%v recorder=%v terminal=%v)",
				sawSubagent, sawRecorder, sawTerminal)
		}
	}
}

func TestEventHubReentrancyPanicIsolationAndNonBlockingInbound(t *testing.T) {
	srv, _, token := startTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath

	// 1. Re-entrant Emit + On + unsub inside listener must not deadlock.
	reentrantDone := make(chan struct{}, 1)
	var unsubOuter func()
	unsubOuter = srv.Events().On("outer", func(ev rpc.Event) {
		unsubInner := srv.Events().On("inner", func(rpc.Event) {
			reentrantDone <- struct{}{}
		})
		defer unsubInner()
		srv.Events().Emit("inner", "ok")
		unsubOuter()
	})
	srv.Events().Emit("outer", "go")
	select {
	case <-reentrantDone:
	case <-time.After(2 * time.Second):
		t.Fatal("re-entrant EventHub listener deadlocked or did not fire")
	}

	// 2. Panic in one listener must not prevent subsequent listeners from running.
	survivorCh := make(chan struct{}, 1)
	unsubPanic := srv.Events().On("panic:test", func(rpc.Event) { panic("boom") })
	defer unsubPanic()
	unsubSurvivor := srv.Events().On("panic:test", func(rpc.Event) { survivorCh <- struct{}{} })
	defer unsubSurvivor()
	srv.Events().Emit("panic:test")
	select {
	case <-survivorCh:
	case <-time.After(2 * time.Second):
		t.Fatal("listener after panicking listener did not run")
	}

	// 3. Blocking inbound listener must not stall conn.Read or outbound WS delivery.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	defer conn.CloseNow()

	authFrame, _ := json.Marshal(map[string]string{"type": "auth", "token": token, "windowName": "main"})
	if err := conn.Write(ctx, websocket.MessageText, authFrame); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}

	unblockSlow := make(chan struct{})
	slowEntered := make(chan struct{}, 1)
	unsubSlow := srv.Events().On("inbound:slow", func(rpc.Event) {
		select {
		case slowEntered <- struct{}{}:
		default:
		}
		<-unblockSlow
	})
	defer unsubSlow()

	slowFrame, _ := json.Marshal(map[string]any{"type": "emit", "name": "inbound:slow", "data": "wait"})
	if err := conn.Write(ctx, websocket.MessageText, slowFrame); err != nil {
		t.Fatal(err)
	}
	select {
	case <-slowEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow inbound listener did not start")
	}

	// While inbound:slow is blocked, Ping (processed by server's conn.Read) and
	// outbound Go->client Emit must still complete cleanly. Run client conn.Read
	// concurrently as required by coder/websocket for Ping/Pong delivery.
	readCh := make(chan string, 1)
	readErrCh := make(chan error, 1)
	go func() {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			readErrCh <- err
			return
		}
		readCh <- string(raw)
	}()

	if err := conn.Ping(ctx); err != nil {
		close(unblockSlow)
		t.Fatalf("WebSocket Ping stalled while inbound listener was blocked: %v", err)
	}
	srv.Events().Emit("outbound:ping", map[string]string{"ok": "yes"})
	select {
	case raw := <-readCh:
		close(unblockSlow)
		if !strings.Contains(raw, "outbound:ping") {
			t.Fatalf("unexpected outbound event while inbound listener was blocked: %s", raw)
		}
	case err := <-readErrCh:
		close(unblockSlow)
		t.Fatalf("outbound event read failed while inbound listener was blocked: %v", err)
	case <-time.After(2 * time.Second):
		close(unblockSlow)
		t.Fatal("timed out waiting for outbound event while inbound listener was blocked")
	}
}

func TestShellBridgeCancelledCallDoesNotKillConnection(t *testing.T) {
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer shellConn.CloseNow()

	if err := srv.Shell().WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}

	releaseSlow := make(chan struct{})
	defer close(releaseSlow)

	go func() {
		for {
			_, data, err := shellConn.Read(ctx)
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
			if msg.Method == "slow.op" {
				go func(id string) {
					<-releaseSlow
					reply, _ := json.Marshal(map[string]any{"id": id, "result": map[string]bool{"ok": true}})
					_ = shellConn.Write(ctx, websocket.MessageText, reply)
				}(msg.ID)
				continue
			}
			reply, _ := json.Marshal(map[string]any{"id": msg.ID, "result": map[string]string{"method": msg.Method}})
			_ = shellConn.Write(ctx, websocket.MessageText, reply)
		}
	}()

	// 1. Pre-cancelled context must fail cleanly without hurting the bridge.
	canceledCtx, cancelNow := context.WithCancel(ctx)
	cancelNow()
	if err := srv.Shell().Call(canceledCtx, "fast.op", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	// 2. Call whose context expires while waiting must NOT close the shared ShellBridge WS.
	shortCtx, cancelShort := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancelShort()
	if err := srv.Shell().Call(shortCtx, "slow.op", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded for slow.op, got %v", err)
	}

	if !srv.Shell().Connected() {
		t.Fatal("ShellBridge disconnected after a single per-call timeout")
	}

	// 3. Subsequent calls over the same ShellBridge connection must succeed.
	var res map[string]string
	if err := srv.Shell().Call(ctx, "fast.op", nil, &res); err != nil {
		t.Fatalf("fast.op failed after cancelled call: %v", err)
	}
	if res["method"] != "fast.op" {
		t.Fatalf("unexpected fast.op result: %+v", res)
	}
}

func TestShellBridgeConcurrentInboundRequestAndPerMethodNotificationIsolation(t *testing.T) {
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Inbound request handler makes a nested outbound ShellBridge.Call — must not deadlock.
	srv.Shell().HandleRequest("window.closing", func(reqCtx context.Context, _ json.RawMessage) (any, error) {
		var target map[string]any
		if err := srv.Shell().Call(reqCtx, "recorder.getTargetWindow", nil, &target); err != nil {
			return nil, err
		}
		return map[string]any{"allow": true, "windowId": target["windowId"]}, nil
	})

	// Slow browser.tabEvent handler must NOT block recorder.trayAction notifications.
	blockBrowser := make(chan struct{})
	browserEntered := make(chan struct{}, 1)
	var browserOrderMu sync.Mutex
	var browserOrder []int
	srv.Shell().HandleNotification("browser.tabEvent", func(params json.RawMessage) {
		var p struct {
			Seq int `json:"seq"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Seq == 1 {
			select {
			case browserEntered <- struct{}{}:
			default:
			}
			<-blockBrowser
		}
		browserOrderMu.Lock()
		browserOrder = append(browserOrder, p.Seq)
		browserOrderMu.Unlock()
	})

	trayStopCh := make(chan string, 1)
	srv.Shell().HandleNotification("recorder.trayAction", func(params json.RawMessage) {
		var p struct {
			Action string `json:"action"`
		}
		_ = json.Unmarshal(params, &p)
		trayStopCh <- p.Action
	})

	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer shellConn.CloseNow()

	if err := srv.Shell().WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}

	closingRespCh := make(chan json.RawMessage, 1)
	var trayNotifyCount atomic.Int32
	go func() {
		for {
			_, data, err := shellConn.Read(ctx)
			if err != nil {
				return
			}
			var msg struct {
				ID     string          `json:"id"`
				Method string          `json:"method"`
				Result json.RawMessage `json:"result"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			if msg.Method == "" && msg.ID == "el-close-1" {
				closingRespCh <- msg.Result
				continue
			}
			if msg.ID == "" && msg.Method == "recorder.trayUpdate" {
				trayNotifyCount.Add(1)
				continue
			}
			if msg.ID != "" && msg.Method == "recorder.getTargetWindow" {
				reply, _ := json.Marshal(map[string]any{
					"id":     msg.ID,
					"result": map[string]any{"windowId": 42},
				})
				_ = shellConn.Write(ctx, websocket.MessageText, reply)
			}
		}
	}()

	// 1. Block browser.tabEvent worker with seq=1 and queue seq=2 behind it.
	for _, seq := range []int{1, 2} {
		raw, _ := json.Marshal(map[string]any{
			"method": "browser.tabEvent",
			"params": map[string]int{"seq": seq},
		})
		if err := shellConn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-browserEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("browser.tabEvent handler did not start")
	}

	// 2. While browser.tabEvent is blocked, recorder.trayAction("stop") must run immediately!
	trayRaw, _ := json.Marshal(map[string]any{
		"method": "recorder.trayAction",
		"params": map[string]string{"action": "stop"},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, trayRaw); err != nil {
		t.Fatal(err)
	}
	select {
	case action := <-trayStopCh:
		if action != "stop" {
			t.Fatalf("unexpected tray action %q", action)
		}
	case <-time.After(2 * time.Second):
		close(blockBrowser)
		t.Fatal("recorder.trayAction was starved by blocked browser.tabEvent handler")
	}

	// 3. Burst outbound Notify calls concurrently with a nested inbound->outbound Call.
	for i := range 32 {
		if err := srv.Shell().Notify("recorder.trayUpdate", map[string]any{"status": "recording", "elapsedMs": i * 100}); err != nil {
			t.Fatalf("Notify failed: %v", err)
		}
	}
	closingReq, _ := json.Marshal(map[string]any{
		"id":     "el-close-1",
		"method": "window.closing",
		"params": map[string]any{},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, closingReq); err != nil {
		t.Fatal(err)
	}
	select {
	case rawRes := <-closingRespCh:
		var res struct {
			Allow    bool `json:"allow"`
			WindowID int  `json:"windowId"`
		}
		if err := json.Unmarshal(rawRes, &res); err != nil || !res.Allow || res.WindowID != 42 {
			t.Fatalf("unexpected window.closing nested Call result: %s", rawRes)
		}
	case <-time.After(2 * time.Second):
		close(blockBrowser)
		t.Fatal("nested inbound window.closing -> outbound recorder.getTargetWindow deadlocked")
	}

	// 4. Unblock browser.tabEvent and verify per-method FIFO ordering was preserved.
	close(blockBrowser)
	deadline := time.Now().Add(2 * time.Second)
	for {
		browserOrderMu.Lock()
		n := len(browserOrder)
		got := append([]int(nil), browserOrder...)
		browserOrderMu.Unlock()
		if n == 2 {
			if got[0] != 1 || got[1] != 2 {
				t.Fatalf("browser.tabEvent lost per-method FIFO order: %v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for browser.tabEvent seq=2, got %v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type capturedLog struct {
	level   slog.Level
	message string
	attrs   map[string]string
}

type testLogCapture struct {
	mu      sync.Mutex
	entries []capturedLog
}

func (c *testLogCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *testLogCapture) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]string)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.String()
		return true
	})
	c.mu.Lock()
	c.entries = append(c.entries, capturedLog{
		level:   r.Level,
		message: r.Message,
		attrs:   attrs,
	})
	c.mu.Unlock()
	return nil
}

func (c *testLogCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *testLogCapture) WithGroup(string) slog.Handler      { return c }

func (c *testLogCapture) snapshot() []capturedLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]capturedLog, len(c.entries))
	copy(out, c.entries)
	return out
}

func installTestLogCapture(t *testing.T) *testLogCapture {
	t.Helper()
	capture := &testLogCapture{}
	prev := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return capture
}

type observabilityService struct{}

func (s *observabilityService) Boom(_ context.Context, secretParam string) (string, error) {
	_ = secretParam
	panic("unexpected nil deref")
}

func (s *observabilityService) Slow(_ context.Context, secretParam string, delayMs int) (string, error) {
	_ = secretParam
	time.Sleep(time.Duration(delayMs) * time.Millisecond)
	return "ok", nil
}

func (s *observabilityService) Fast(_ context.Context) string {
	return "ok"
}

func TestRPCDispatcherPanicLoggingAndNoSecretLeak(t *testing.T) {
	logs := installTestLogCapture(t)
	disp := rpc.NewDispatcher(marshalTestWorkspaceError)
	if err := disp.RegisterService(&observabilityService{}); err != nil {
		t.Fatal(err)
	}

	const secret = "super-secret-api-key-999"
	body, _ := json.Marshal(map[string]any{
		"service": "observabilityService",
		"method":  "Boom",
		"args":    []any{secret},
	})
	req := httptest.NewRequest(http.MethodPost, rpc.RPCCallPath, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	disp.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("RPC response leaked secret arg: %s", rec.Body.String())
	}

	stats := disp.Stats()
	if stats.TotalCalls != 1 || stats.Panics != 1 {
		t.Fatalf("unexpected dispatcher stats: %+v", stats)
	}

	found := false
	for _, entry := range logs.snapshot() {
		for k, v := range entry.attrs {
			if strings.Contains(v, secret) {
				t.Fatalf("log attr %q leaked secret arg: %q", k, v)
			}
		}
		if entry.level == slog.LevelError && strings.Contains(entry.message, "panicked") {
			if entry.attrs["method"] != "Boom" || entry.attrs["service"] != "observabilityService" {
				t.Fatalf("unexpected panic log attrs: %+v", entry.attrs)
			}
			if !strings.Contains(entry.attrs["panic"], "unexpected nil deref") {
				t.Fatalf("panic log missing panic value: %+v", entry.attrs)
			}
			if !strings.Contains(entry.attrs["stack"], "rpc_test.go") {
				t.Fatalf("panic log missing stack trace: %q", entry.attrs["stack"])
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("expected slog.Error entry for recovered RPC panic, got %+v", logs.snapshot())
	}
}

func TestRPCDispatcherSlowCallWarning(t *testing.T) {
	logs := installTestLogCapture(t)
	disp := rpc.NewDispatcher(marshalTestWorkspaceError)
	if err := disp.RegisterService(&observabilityService{}); err != nil {
		t.Fatal(err)
	}

	// 1. Fast call must not trigger slow warning.
	fastBody, _ := json.Marshal(map[string]any{
		"service": "observabilityService",
		"method":  "Fast",
	})
	recFast := httptest.NewRecorder()
	disp.ServeHTTP(recFast, httptest.NewRequest(http.MethodPost, rpc.RPCCallPath, bytes.NewReader(fastBody)))
	if recFast.Code != http.StatusOK {
		t.Fatalf("Fast status = %d, want 200", recFast.Code)
	}
	if st := disp.Stats(); st.SlowCalls != 0 {
		t.Fatalf("Fast call incremented SlowCalls: %+v", st)
	}

	// 2. Call exceeding default 100ms threshold emits slog.Warn without logging params.
	const secret = "sensitive-slow-call-payload"
	slowBody, _ := json.Marshal(map[string]any{
		"service": "observabilityService",
		"method":  "Slow",
		"args":    []any{secret, 120},
	})
	recSlow := httptest.NewRecorder()
	disp.ServeHTTP(recSlow, httptest.NewRequest(http.MethodPost, rpc.RPCCallPath, bytes.NewReader(slowBody)))
	if recSlow.Code != http.StatusOK {
		t.Fatalf("Slow status = %d, want 200", recSlow.Code)
	}

	stats := disp.Stats()
	if stats.TotalCalls != 2 || stats.SlowCalls != 1 {
		t.Fatalf("unexpected dispatcher stats after slow call: %+v", stats)
	}

	found := false
	for _, entry := range logs.snapshot() {
		for k, v := range entry.attrs {
			if strings.Contains(v, secret) {
				t.Fatalf("slow RPC log attr %q leaked secret arg: %q", k, v)
			}
		}
		if entry.level == slog.LevelWarn && strings.Contains(entry.message, "slow RPC") {
			if entry.attrs["service"] != "observabilityService" || entry.attrs["method"] != "Slow" {
				t.Fatalf("unexpected slow RPC log attrs: %+v", entry.attrs)
			}
			if entry.attrs["duration"] == "" {
				t.Fatalf("slow RPC log missing duration attr: %+v", entry.attrs)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("expected slog.Warn entry for slow RPC call, got %+v", logs.snapshot())
	}
}

func TestEventHubFullQueueDropsAndHighWaterWithoutUnboundedGoroutines(t *testing.T) {
	logs := installTestLogCapture(t)
	srv, _, token := startTestServer(t)
	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	defer conn.CloseNow()

	authFrame, _ := json.Marshal(map[string]string{"type": "auth", "token": token, "windowName": "flood-win"})
	if err := conn.Write(ctx, websocket.MessageText, authFrame); err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatal(err)
	}

	// Block the inbound worker on the first event so the 256-slot inbound queue fills.
	unblock := make(chan struct{})
	firstEntered := make(chan struct{}, 1)
	var processed atomic.Int32
	unsub := srv.Events().On("flood:in", func(rpc.Event) {
		if processed.Add(1) == 1 {
			select {
			case firstEntered <- struct{}{}:
			default:
			}
			<-unblock
		}
	})
	defer unsub()

	const secretPayload = "do-not-log-inbound-secret"
	frameBytes, _ := json.Marshal(map[string]any{
		"type": "emit",
		"name": "flood:in",
		"data": map[string]string{"secret": secretPayload},
	})
	if err := conn.Write(ctx, websocket.MessageText, frameBytes); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		close(unblock)
		t.Fatal("inbound listener did not start")
	}

	baseGoroutines := runtime.NumGoroutine()
	const burst = 400
	for range burst {
		if err := conn.Write(ctx, websocket.MessageText, frameBytes); err != nil {
			close(unblock)
			t.Fatalf("write burst frame: %v", err)
		}
	}

	// Ensure server processed the entire burst: send a Ping while reading so
	// coder/websocket processes Pong and confirms the WS read loop is NOT blocked.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	if err := conn.Ping(ctx); err != nil {
		close(unblock)
		t.Fatalf("Ping failed while inbound queue was saturated: %v", err)
	}

	// Goroutine count must remain bounded (no 1-goroutine-per-overflowing-event leak).
	goroutineDelta := runtime.NumGoroutine() - baseGoroutines
	if goroutineDelta > 30 {
		close(unblock)
		t.Fatalf("unbounded goroutine spawn on full inbound queue: delta=%d (burst=%d)", goroutineDelta, burst)
	}

	stats := srv.Events().Stats()
	if stats.DroppedInbound == 0 {
		close(unblock)
		t.Fatalf("expected DroppedInbound > 0 after %d burst on 256-slot queue, got %+v", burst, stats)
	}
	if stats.InboundQueueHighWater != 256 {
		close(unblock)
		t.Fatalf("InboundQueueHighWater = %d, want 256", stats.InboundQueueHighWater)
	}

	// Also exercise outbound stream overflow metrics.
	for i := range 2200 {
		srv.Events().Emit("ai:run", map[string]any{"kind": "response", "seq": i})
	}
	outStats := srv.Events().Stats()
	if outStats.StreamQueueHighWater == 0 {
		close(unblock)
		t.Fatalf("expected StreamQueueHighWater > 0, got %+v", outStats)
	}

	close(unblock)

	// Verify warning log emitted without leaking event payload data.
	warned := false
	for _, entry := range logs.snapshot() {
		for k, v := range entry.attrs {
			if strings.Contains(v, secretPayload) {
				t.Fatalf("inbound drop log attr %q leaked secret payload: %q", k, v)
			}
		}
		if entry.level == slog.LevelWarn && strings.Contains(entry.message, "dropped inbound event") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("expected rate-limited slog.Warn for dropped inbound event")
	}
	_ = conn.CloseNow()
	<-readDone
}

func TestShellBridgeFullQueueDropsAndHighWaterWithoutUnboundedGoroutines(t *testing.T) {
	logs := installTestLogCapture(t)
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	unblock := make(chan struct{})
	firstEntered := make(chan struct{}, 1)
	var floodCount atomic.Int32
	srv.Shell().HandleNotification("flood.notify", func(json.RawMessage) {
		if floodCount.Add(1) == 1 {
			select {
			case firstEntered <- struct{}{}:
			default:
			}
			<-unblock
		}
	})

	otherCh := make(chan struct{}, 1)
	srv.Shell().HandleNotification("other.fast", func(json.RawMessage) {
		select {
		case otherCh <- struct{}{}:
		default:
		}
	})

	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer shellConn.CloseNow()

	if err := srv.Shell().WaitConnected(ctx); err != nil {
		t.Fatal(err)
	}

	const secretParam = "shell-secret-param-xyz"
	floodFrame, _ := json.Marshal(map[string]any{
		"method": "flood.notify",
		"params": map[string]string{"token": secretParam},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, floodFrame); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		close(unblock)
		t.Fatal("flood.notify handler did not start")
	}

	baseGoroutines := runtime.NumGoroutine()
	const burst = 400
	for range burst {
		if err := shellConn.Write(ctx, websocket.MessageText, floodFrame); err != nil {
			close(unblock)
			t.Fatalf("write shell flood frame: %v", err)
		}
	}

	// Send an unrelated notification to confirm the WS read loop is NOT blocked
	// and has already processed all 400 preceding flood frames.
	otherFrame, _ := json.Marshal(map[string]any{
		"method": "other.fast",
		"params": map[string]any{},
	})
	if err := shellConn.Write(ctx, websocket.MessageText, otherFrame); err != nil {
		close(unblock)
		t.Fatal(err)
	}
	select {
	case <-otherCh:
	case <-time.After(2 * time.Second):
		close(unblock)
		t.Fatal("other.fast notification did not run while flood.notify queue was full")
	}

	goroutineDelta := runtime.NumGoroutine() - baseGoroutines
	if goroutineDelta > 30 {
		close(unblock)
		t.Fatalf("unbounded goroutine spawn on full shell notification queue: delta=%d (burst=%d)", goroutineDelta, burst)
	}

	stats := srv.Shell().Stats()
	if stats.DroppedInboundNotifications == 0 {
		close(unblock)
		t.Fatalf("expected DroppedInboundNotifications > 0, got %+v", stats)
	}
	if stats.InboundNotifyQueueHighWater != 256 {
		close(unblock)
		t.Fatalf("InboundNotifyQueueHighWater = %d, want 256", stats.InboundNotifyQueueHighWater)
	}

	// Also burst outbound notifications without reading from shellConn so notifyCh fills.
	for i := range 600 {
		if err := srv.Shell().Notify("tray.tick", map[string]int{"i": i}); err != nil {
			close(unblock)
			t.Fatalf("Notify failed: %v", err)
		}
	}
	outStats := srv.Shell().Stats()
	if outStats.OutboundNotifyQueueHighWater == 0 {
		close(unblock)
		t.Fatalf("expected OutboundNotifyQueueHighWater > 0, got %+v", outStats)
	}

	close(unblock)

	warned := false
	for _, entry := range logs.snapshot() {
		for k, v := range entry.attrs {
			if strings.Contains(v, secretParam) {
				t.Fatalf("shell drop log attr %q leaked secret param: %q", k, v)
			}
		}
		if entry.level == slog.LevelWarn && strings.Contains(entry.message, "dropped inbound notification") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("expected rate-limited slog.Warn for dropped shell inbound notification")
	}
}

type wsTestFrame struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Data   json.RawMessage `json:"data"`
	Result json.RawMessage `json:"result"`
	Error  *rpc.RPCError   `json:"error"`
}

func dialAuthenticatedEventsWS(t *testing.T, srv *rpc.Server, token string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial events ws: %v", err)
	}
	authFrame, _ := json.Marshal(map[string]string{
		"type":       "auth",
		"token":      token,
		"windowName": "main",
	})
	if err := conn.Write(ctx, websocket.MessageText, authFrame); err != nil {
		_ = conn.CloseNow()
		t.Fatalf("write auth: %v", err)
	}
	_, readyRaw, err := conn.Read(ctx)
	if err != nil {
		_ = conn.CloseNow()
		t.Fatalf("read ready: %v", err)
	}
	var ready wsTestFrame
	if err := json.Unmarshal(readyRaw, &ready); err != nil || ready.Type != "ready" {
		_ = conn.CloseNow()
		t.Fatalf("expected ready frame, got %s", readyRaw)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func TestWSRPCMultiplexingConcurrentAndInterleavedEvents(t *testing.T) {
	srv, gate, token := startTestServer(t)
	bsvc := &blockingService{
		gate:    gate,
		release: make(chan struct{}),
		entered: make(chan struct{}, 8),
	}
	if err := srv.RegisterService(bsvc); err != nil {
		t.Fatal(err)
	}

	conn := dialAuthenticatedEventsWS(t, srv, token)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Reader goroutine demultiplexes rpc_res and event frames concurrently.
	resCh := make(chan wsTestFrame, 32)
	evCh := make(chan wsTestFrame, 32)
	readErrCh := make(chan error, 1)
	go func() {
		for {
			_, raw, err := conn.Read(ctx)
			if err != nil {
				readErrCh <- err
				return
			}
			var f wsTestFrame
			if err := json.Unmarshal(raw, &f); err != nil {
				continue
			}
			switch f.Type {
			case "rpc_res":
				resCh <- f
			case "event":
				evCh <- f
			}
		}
	}()

	// 1. Start a blocking RPC over WS.
	slowReq, _ := json.Marshal(map[string]any{
		"type":   "rpc_req",
		"id":     "slow-1",
		"method": "blockingService.Slow",
		"args":   []any{},
	})
	if err := conn.Write(ctx, websocket.MessageText, slowReq); err != nil {
		t.Fatal(err)
	}
	select {
	case <-bsvc.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("slow WS RPC did not enter handler")
	}

	// 2. While Slow is blocked, fire multiple fast concurrent RPCs AND emit Go events!
	const fastCount = 8
	for i := range fastCount {
		fastReq, _ := json.Marshal(map[string]any{
			"type":   "rpc_req",
			"id":     "fast-" + string(rune('a'+i)),
			"method": "sampleService.Echo",
			"args":   []any{"x", i + 1, "!"},
		})
		if err := conn.Write(ctx, websocket.MessageText, fastReq); err != nil {
			t.Fatal(err)
		}
		srv.Events().Emit("interleaved:tick", map[string]int{"i": i})
	}

	// Collect all fast RPC responses BEFORE Slow is released.
	gotFast := make(map[string]samplePayload, fastCount)
	for len(gotFast) < fastCount {
		select {
		case f := <-resCh:
			if f.ID == "slow-1" {
				t.Fatal("slow-1 completed before release")
			}
			if f.Error != nil {
				t.Fatalf("unexpected WS RPC error for %s: %+v", f.ID, f.Error)
			}
			var p samplePayload
			if err := json.Unmarshal(f.Result, &p); err != nil {
				t.Fatalf("unmarshal result for %s: %v (%s)", f.ID, err, f.Result)
			}
			gotFast[f.ID] = p
		case <-time.After(3 * time.Second):
			close(bsvc.release)
			t.Fatalf("timed out waiting for fast WS RPCs while Slow was blocked (got %d/%d)", len(gotFast), fastCount)
		}
	}
	for i := range fastCount {
		id := "fast-" + string(rune('a'+i))
		want := strings.Repeat("x", i+1) + "!"
		if gotFast[id].Text != want {
			t.Fatalf("WS RPC %s text = %q, want %q", id, gotFast[id].Text, want)
		}
	}

	// Verify interleaved events were delivered without corruption or racing.
	evCount := 0
	for evCount < fastCount {
		select {
		case f := <-evCh:
			if f.Name == "interleaved:tick" {
				evCount++
			}
		case <-time.After(3 * time.Second):
			close(bsvc.release)
			t.Fatalf("timed out waiting for interleaved events (got %d/%d)", evCount, fastCount)
		}
	}

	// 3. Release Slow and verify its response arrives cleanly.
	close(bsvc.release)
	select {
	case f := <-resCh:
		if f.ID != "slow-1" || f.Error != nil || string(f.Result) != `"slow-done"` {
			t.Fatalf("unexpected slow-1 response: %+v (result=%s)", f, f.Result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for slow-1 WS RPC response")
	}
}

func TestWSRPCErrorMarshalingPanicRecoveryAndSizeLimit(t *testing.T) {
	logs := installTestLogCapture(t)
	srv, _, token := startTestServer(t)
	if err := srv.RegisterService(&observabilityService{}); err != nil {
		t.Fatal(err)
	}

	conn := dialAuthenticatedEventsWS(t, srv, token)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sendAndRecv := func(req map[string]any) wsTestFrame {
		t.Helper()
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
		_, respRaw, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var f wsTestFrame
		if err := json.Unmarshal(respRaw, &f); err != nil {
			t.Fatalf("unmarshal rpc_res: %v (%s)", err, respRaw)
		}
		return f
	}

	// 1. Domain *model.Error preserves kind, message, and structured cause.
	f := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e1", "method": "sampleService.FailDomain", "args": []any{}})
	if f.Type != "rpc_res" || f.ID != "e1" || f.Error == nil || f.Error.Kind != "RuntimeError" || f.Error.Message != "document not found" {
		t.Fatalf("unexpected FailDomain WS response: %+v", f)
	}
	var cause struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(f.Error.Cause, &cause); err != nil || cause.Code != string(model.ErrNotFound) {
		t.Fatalf("unexpected FailDomain cause: %s", f.Error.Cause)
	}

	// 2. Internal error is sanitized by MarshalError.
	f2 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e2", "method": "sampleService.FailInternal", "args": []any{}})
	if f2.Error == nil || strings.Contains(string(f2.Error.Cause), "/secret/path") || f2.Error.Message != "workspace operation failed" {
		t.Fatalf("unexpected FailInternal WS response: %+v", f2)
	}

	// 3. Unknown method returns ReferenceError.
	f3 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e3", "method": "sampleService.Nope", "args": []any{}})
	if f3.Error == nil || f3.Error.Kind != "ReferenceError" {
		t.Fatalf("expected ReferenceError for unknown method, got %+v", f3)
	}

	// 4. Malformed method name (missing dot) returns TypeError.
	f4 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e4", "method": "NoDotHere", "args": []any{}})
	if f4.Error == nil || f4.Error.Kind != "TypeError" {
		t.Fatalf("expected TypeError for missing dot, got %+v", f4)
	}

	// 5. Panic recovery logs stack trace, increments panics counter, returns sanitized error, and keeps WS alive.
	f5 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e5", "method": "observabilityService.Boom", "args": []any{"secret-val"}})
	if f5.Error == nil || f5.Error.Kind != "RuntimeError" || strings.Contains(f5.Error.Message, "secret-val") {
		t.Fatalf("unexpected panic WS response: %+v", f5)
	}
	if srv.Dispatcher().Stats().Panics != 1 {
		t.Fatalf("expected Panics=1, got %+v", srv.Dispatcher().Stats())
	}
	sawPanicLog := false
	for _, entry := range logs.snapshot() {
		if entry.level == slog.LevelError && strings.Contains(entry.message, "panicked") {
			sawPanicLog = true
		}
	}
	if !sawPanicLog {
		t.Fatal("expected slog.Error panic log for WS RPC panic")
	}

	// 6. Oversized WS RPC frame (> 256 KiB) is rejected cleanly without killing WS.
	huge := strings.Repeat("a", rpc.MaxWSRPCFrameBytes+1024)
	f6 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e6", "method": "sampleService.Echo", "args": []any{huge, 1, nil}})
	if f6.Error == nil || f6.Error.Kind != "Error" || !strings.Contains(f6.Error.Message, "256 KiB") {
		t.Fatalf("expected 256 KiB limit error, got %+v", f6)
	}

	// 7. Subsequent normal WS RPC and void RPC still succeed on the same connection.
	f7 := sendAndRecv(map[string]any{"type": "rpc_req", "id": "e7", "method": "sampleService.VoidMethod", "args": []any{}})
	if f7.Error != nil || string(f7.Result) != "null" {
		t.Fatalf("expected null result for VoidMethod, got %+v (result=%s)", f7, f7.Result)
	}
}

func TestWSRPCCancelAndDisconnectCancellation(t *testing.T) {
	srv, gate, token := startTestServer(t)
	bsvc := &blockingService{
		gate:    gate,
		release: make(chan struct{}),
		entered: make(chan struct{}, 4),
	}
	defer close(bsvc.release)
	if err := srv.RegisterService(bsvc); err != nil {
		t.Fatal(err)
	}

	// 1. Explicit rpc_cancel cancels the in-flight handler's ctx.
	conn := dialAuthenticatedEventsWS(t, srv, token)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	reqBytes, _ := json.Marshal(map[string]any{"type": "rpc_req", "id": "c1", "method": "blockingService.Slow", "args": []any{}})
	if err := conn.Write(ctx, websocket.MessageText, reqBytes); err != nil {
		t.Fatal(err)
	}
	select {
	case <-bsvc.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Slow did not enter handler")
	}
	cancelBytes, _ := json.Marshal(map[string]any{"type": "rpc_cancel", "id": "c1"})
	if err := conn.Write(ctx, websocket.MessageText, cancelBytes); err != nil {
		t.Fatal(err)
	}
	_, respRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var f wsTestFrame
	if err := json.Unmarshal(respRaw, &f); err != nil || f.ID != "c1" || f.Error == nil {
		t.Fatalf("expected cancelled rpc_res error for c1, got %s", respRaw)
	}

	// 2. Closing the WebSocket cancels in-flight RPC contexts immediately.
	cancelledCh := make(chan struct{}, 1)
	if err := srv.Dispatcher().RegisterTypedMethod("cancelProbe", "Wait", func(reqCtx context.Context, _ []json.RawMessage) (any, error) {
		<-reqCtx.Done()
		select {
		case cancelledCh <- struct{}{}:
		default:
		}
		return nil, reqCtx.Err()
	}); err != nil {
		t.Fatal(err)
	}

	waitReq, _ := json.Marshal(map[string]any{"type": "rpc_req", "id": "c2", "method": "cancelProbe.Wait", "args": []any{}})
	if err := conn.Write(ctx, websocket.MessageText, waitReq); err != nil {
		t.Fatal(err)
	}
	// Give server a moment to start Wait, then close the client socket.
	time.Sleep(25 * time.Millisecond)
	_ = conn.Close(websocket.StatusNormalClosure, "bye")

	select {
	case <-cancelledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("closing WebSocket did not cancel in-flight WS RPC context")
	}
}

func TestWSRPCHeaderAuthenticatedElectronMode(t *testing.T) {
	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	gate.DisableBootstrap()

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate:     gate,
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

	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.CoreCapabilityHeader: {srv.Handshake().CoreCapability}},
	})
	if err != nil {
		t.Fatalf("header-auth WS dial failed: %v", err)
	}
	defer conn.CloseNow()

	if _, _, err := conn.Read(ctx); err != nil {
		t.Fatalf("read ready: %v", err)
	}

	reqBytes, _ := json.Marshal(map[string]any{
		"type":   "rpc_req",
		"id":     "hdr-1",
		"method": "sampleService.Echo",
		"args":   []any{"ok", 2, "!"},
	})
	if err := conn.Write(ctx, websocket.MessageText, reqBytes); err != nil {
		t.Fatal(err)
	}
	_, respRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var f wsTestFrame
	if err := json.Unmarshal(respRaw, &f); err != nil || f.Error != nil {
		t.Fatalf("header-auth WS RPC failed: %s", respRaw)
	}
	var got samplePayload
	if err := json.Unmarshal(f.Result, &got); err != nil || got.Text != "okok!" {
		t.Fatalf("unexpected header-auth WS RPC result: %s", f.Result)
	}
}

func TestServerShutdownFastWithActiveWebSockets(t *testing.T) {
	gate, err := desktop.NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	gate.DisableBootstrap()

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate:     gate,
		MarshalError: marshalTestWorkspaceError,
	})
	if err != nil {
		t.Fatal(err)
	}

	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	eventsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + rpc.RPCEventsPath
	eventsConn, _, err := websocket.Dial(ctx, eventsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.CoreCapabilityHeader: {hs.CoreCapability}},
	})
	if err != nil {
		t.Fatalf("dial events WS: %v", err)
	}
	defer eventsConn.CloseNow()
	if _, _, err := eventsConn.Read(ctx); err != nil {
		t.Fatalf("read events ready: %v", err)
	}

	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell WS: %v", err)
	}
	defer shellConn.CloseNow()

	// Do NOT read or answer close frames on either client; Server.Shutdown must
	// still return almost immediately instead of blocking on 5s WS close handshakes.
	start := time.Now()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Server.Shutdown: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("Server.Shutdown took %v with open WebSockets (want <= 500ms)", elapsed)
	}
}

type benchService struct{}

func (b *benchService) Add(ctx context.Context, x, y int, label string) (samplePayload, error) {
	return samplePayload{ID: label, Text: "ok"}, nil
}

func BenchmarkDispatchTyped(b *testing.B) {
	svc := &benchService{}
	disp := rpc.NewDispatcher(nil)
	disp.SetSlowThreshold(0)
	if err := disp.RegisterTypedMethod("benchService", "Add", func(ctx context.Context, args []json.RawMessage) (any, error) {
		if err := rpc.CheckMaxArgs(args, 3, "benchService", "Add"); err != nil {
			return nil, err
		}
		a0, err := rpc.DecodeArg[int](args, 0, "benchService", "Add")
		if err != nil {
			return nil, err
		}
		a1, err := rpc.DecodeArg[int](args, 1, "benchService", "Add")
		if err != nil {
			return nil, err
		}
		a2, err := rpc.DecodeArg[string](args, 2, "benchService", "Add")
		if err != nil {
			return nil, err
		}
		return svc.Add(ctx, a0, a1, a2)
	}); err != nil {
		b.Fatal(err)
	}
	rawArgs := []json.RawMessage{json.RawMessage("19"), json.RawMessage("23"), json.RawMessage(`"sum"`)}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, rpcErr := disp.Call(ctx, "benchService", "Add", rawArgs); rpcErr != nil {
			b.Fatal(rpcErr)
		}
	}
}

func BenchmarkDispatchReflect(b *testing.B) {
	svc := &benchService{}
	disp := rpc.NewDispatcher(nil)
	disp.SetSlowThreshold(0)
	if err := disp.RegisterService(svc); err != nil {
		b.Fatal(err)
	}
	rawArgs := []json.RawMessage{json.RawMessage("19"), json.RawMessage("23"), json.RawMessage(`"sum"`)}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, rpcErr := disp.Call(ctx, "benchService", "Add", rawArgs); rpcErr != nil {
			b.Fatal(rpcErr)
		}
	}
}

func TestMaxRPCBodyBytesAccommodatesMaxCanvasExportImage(t *testing.T) {
	t.Parallel()
	const want = 72 << 20
	if rpc.MaxRPCBodyBytes != want {
		t.Fatalf("MaxRPCBodyBytes = %d, want %d (72 MiB)", rpc.MaxRPCBodyBytes, want)
	}
	encodedMax := base64.StdEncoding.EncodedLen(canvas.MaxExportImageBytes)
	if rpc.MaxRPCBodyBytes <= encodedMax {
		t.Fatalf("MaxRPCBodyBytes (%d) must exceed base64-encoded MaxExportImageBytes (%d)", rpc.MaxRPCBodyBytes, encodedMax)
	}
}

func TestShellBridgeDialogBusySurfacesError(t *testing.T) {
	srv, _, _ := startTestServer(t)
	hs := srv.Handshake()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	shellConn, _, err := websocket.Dial(ctx, hs.ShellWS, &websocket.DialOptions{
		HTTPHeader: http.Header{rpc.ShellTokenHeader: {hs.ShellToken}},
	})
	if err != nil {
		t.Fatalf("dial shell ws: %v", err)
	}
	defer shellConn.CloseNow()

	if err := srv.Shell().WaitConnected(ctx); err != nil {
		t.Fatalf("WaitConnected: %v", err)
	}

	go func() {
		for {
			_, data, err := shellConn.Read(ctx)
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
			reply, _ := json.Marshal(map[string]any{
				"id": msg.ID,
				"result": map[string]any{
					"canceled": false,
					"busy":     true,
					"error":    "Another file dialog is already open. Close it and try again.",
				},
			})
			_ = shellConn.Write(ctx, websocket.MessageText, reply)
		}
	}()

	if _, err := srv.Shell().SaveFileDialog(ctx, rpc.SaveFileDialogOptions{Filename: "board.png"}); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Fatalf("SaveFileDialog busy error = %v, want busy error", err)
	}
	if _, err := srv.Shell().OpenFileDialog(ctx, rpc.OpenFileDialogOptions{CanChooseFiles: true}); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Fatalf("OpenFileDialog busy error = %v, want busy error", err)
	}
}
