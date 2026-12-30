package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
)

// NewTestCoreGate returns a gate whose RequireCore accepts every context, for
// tests that call service methods directly. It lives in a test file, so no
// shipped binary can construct one.
func NewTestCoreGate() *CoreGate {
	gate, err := NewCoreGate()
	if err != nil {
		panic(err)
	}
	gate.allowTestBypass = true
	return gate
}

// gated serves requests through the gate. Behind it stands a handler that
// plays the Wails runtime transport and reports whether the call reached it
// as a verified core call.
func gated(t *testing.T) (*CoreGate, func(method, target string, header http.Header) *httptest.ResponseRecorder, *int) {
	t.Helper()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	reached := 0
	handler := gate.Middleware(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		reached++
		if err := gate.RequireCore(r.Context()); err != nil {
			rw.Header().Set("X-Core", "no")
		} else {
			rw.Header().Set("X-Core", "yes")
		}
		rw.WriteHeader(http.StatusOK)
	}))
	serve := func(method, target string, header http.Header) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "http://wails.localhost/", strings.NewReader(`{"object":0,"method":0}`))
		// Set the path as sent, so a variant spelling is not cleaned up for us.
		request.URL.Path = target
		for key, values := range header {
			request.Header[key] = values
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	return gate, serve, &reached
}

func redeemed(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Token string }
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &body) != nil || len(body.Token) != 64 {
		t.Fatalf("bootstrap: %d %s", response.Code, response.Body)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("the capability may be cached")
	}
	return body.Token
}

func TestCoreGateRefusesRuntimeCallsWithoutTheCapability(t *testing.T) {
	t.Parallel()
	gate, serve, reached := gated(t)
	gate.ArmWindow()
	token := redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil))

	capability := func(value string) http.Header { return http.Header{CoreCapabilityHeader: {value}} }
	for name, header := range map[string]http.Header{
		"no header":    nil,
		"empty":        capability(""),
		"wrong":        capability(strings.Repeat("0", 64)),
		"prefix":       capability(token[:63]),
		"longer":       capability(token + "0"),
		"other header": {"Authorization": {"Bearer " + token}},
	} {
		if response := serve(http.MethodPost, "/wails/runtime", header); response.Code != http.StatusForbidden {
			t.Errorf("%s: runtime call answered %d", name, response.Code)
		}
	}
	// A different spelling of the path gets no further.
	for _, target := range []string{"/wails//runtime", "/wails/./runtime", "/wails/x/../runtime", "//wails/runtime", "/wails/runtime/"} {
		if response := serve(http.MethodPost, target, nil); response.Code != http.StatusForbidden {
			t.Errorf("%s answered %d without the capability", target, response.Code)
		}
	}
	if *reached != 0 {
		t.Fatalf("%d refused calls reached the runtime", *reached)
	}

	response := serve(http.MethodPost, "/wails/runtime", capability(token))
	if response.Code != http.StatusOK || response.Header().Get("X-Core") != "yes" || *reached != 1 {
		t.Fatalf("a core call was refused: %d, core %q", response.Code, response.Header().Get("X-Core"))
	}
	// A chunked upload carries the capability on every chunk.
	chunk := capability(token)
	chunk.Set("x-wails-chunk-id", "c1")
	if response := serve(http.MethodPost, "/wails/runtime", chunk); response.Code != http.StatusOK {
		t.Fatalf("chunked core call: %d", response.Code)
	}
	chunk.Del(CoreCapabilityHeader)
	if response := serve(http.MethodPost, "/wails/runtime", chunk); response.Code != http.StatusForbidden {
		t.Fatalf("chunk without the capability: %d", response.Code)
	}

	// Everything else is served as before, but never counts as a core call.
	for _, target := range []string{"/", "/assets/index.js", "/edzet-plugins/x/index.js", "/wails/flags"} {
		response := serve(http.MethodGet, target, capability(token))
		if response.Code != http.StatusOK || response.Header().Get("X-Core") != "no" {
			t.Errorf("%s: %d, core %q", target, response.Code, response.Header().Get("X-Core"))
		}
	}
}

func TestCoreBootstrapIsRedeemedOncePerWindow(t *testing.T) {
	t.Parallel()
	gate, serve, reached := gated(t)

	// No native window was created yet, so nothing can be redeemed.
	if response := serve(http.MethodPost, CoreBootstrapPath, nil); response.Code != http.StatusForbidden {
		t.Fatalf("bootstrap before a window exists: %d", response.Code)
	}
	gate.ArmWindow()
	// Only a POST redeems, and a refused request does not use the window's turn.
	if response := serve(http.MethodGet, CoreBootstrapPath, nil); response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET bootstrap: %d", response.Code)
	}
	token := redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil))
	second := serve(http.MethodPost, CoreBootstrapPath, nil)
	if second.Code != http.StatusForbidden || strings.Contains(second.Body.String(), token) {
		t.Fatalf("second bootstrap: %d %s", second.Code, second.Body)
	}
	if response := serve(http.MethodPost, "/edzet-internal//core-bootstrap", nil); response.Code != http.StatusForbidden {
		t.Fatalf("respelled bootstrap: %d", response.Code)
	}

	// A second native window gets its own single redemption of the same capability.
	gate.ArmWindow()
	if again := redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil)); again != token {
		t.Fatal("the capability changed within one process")
	}
	if response := serve(http.MethodPost, CoreBootstrapPath, nil); response.Code != http.StatusForbidden {
		t.Fatalf("third bootstrap: %d", response.Code)
	}
	if response := serve(http.MethodGet, "/edzet-internal/anything", nil); response.Code != http.StatusNotFound {
		t.Fatalf("unknown internal path: %d", response.Code)
	}
	if *reached != 0 {
		t.Fatal("an internal path reached the asset server")
	}

	// Each process mints its own capability.
	other, _ := NewCoreGate()
	if other.tokenHex == token {
		t.Fatal("two gates share a capability")
	}

	// A developer may allow reloads, which re-arms on every page load.
	gate.AllowReloads()
	redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil))
	redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil))
}

func TestWailsRuntimeScriptsAreNotServed(t *testing.T) {
	t.Parallel()
	_, serve, reached := gated(t)
	for _, target := range []string{"/wails/runtime.js", "/wails/transport.js", "/wails//runtime.js"} {
		if response := serve(http.MethodGet, target, nil); response.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", target, response.Code)
		}
	}
	if *reached != 0 {
		t.Fatal("a runtime script request reached Wails")
	}
}

func TestRequireCore(t *testing.T) {
	t.Parallel()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := NewCoreGate()
	var missing *CoreGate
	for name, err := range map[string]error{
		"plain context":      gate.RequireCore(context.Background()),
		"another gate":       gate.RequireCore(other.WithCore(context.Background())),
		"no gate":            missing.RequireCore(gate.WithCore(context.Background())),
		"nil context":        gate.RequireCore(nil), //nolint:staticcheck // a nil context must be refused, not dereferenced
		"zero-value service": (&WritingService{}).check(gate.WithCore(context.Background())),
	} {
		if !errors.Is(err, model.ErrUnauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := gate.RequireCore(gate.WithCore(context.Background())); err != nil {
		t.Fatal(err)
	}
	if err := NewTestCoreGate().RequireCore(context.Background()); err != nil {
		t.Fatalf("the test gate refused a direct call: %v", err)
	}
}

// Every bound method of every desktop service must check the gate before it
// does anything. The services here have no dependencies at all, so a method
// that skipped the check would panic on a nil pointer instead of refusing.
func TestEveryServiceMethodRequiresCore(t *testing.T) {
	t.Parallel()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	services := []any{
		NewDesignService(gate, nil, nil, nil),
		NewAIService(gate, nil, nil), NewExportService(gate, nil, nil), NewLibraryService(gate, nil),
		NewPluginService(gate, nil, nil, "", nil), NewPresentationService(gate, nil, nil, nil), NewSkillsService(gate, nil),
		NewSpreadsheetService(gate, nil), NewUpdateService(gate, nil, nil), NewWorkspaceService(gate, nil, nil, nil, nil),
		NewWritingService(gate, nil), NewPluginHostService(gate, nil, nil), NewRemoteService(gate, nil),
	}
	contextType := reflect.TypeFor[context.Context]()
	errorType := reflect.TypeFor[error]()
	total := 0
	for _, service := range services {
		value := reflect.ValueOf(service)
		for i := range value.NumMethod() {
			method := value.Type().Method(i)
			name := value.Type().Elem().Name() + "." + method.Name
			signature := method.Type
			if signature.NumIn() < 2 || signature.In(1) != contextType {
				t.Errorf("%s does not take a context first, so it cannot check the gate", name)
				continue
			}
			arguments := []reflect.Value{reflect.ValueOf(context.Background())}
			for in := 2; in < signature.NumIn(); in++ {
				arguments = append(arguments, reflect.Zero(signature.In(in)))
			}
			results := value.Method(i).Call(arguments)
			total++
			refused := false
			for _, result := range results {
				if result.Type() == errorType {
					refused = !result.IsNil() && errors.Is(result.Interface().(error), model.ErrUnauthorized)
				} else if !result.IsZero() {
					t.Errorf("%s returned data to a call without the capability: %v", name, result)
				}
			}
			if signature.NumOut() > 0 && signature.Out(signature.NumOut()-1) == errorType && !refused {
				t.Errorf("%s did not refuse a call without the capability", name)
			}
		}
	}
	// 112 bound methods existed before the gate; sessions, Safe Mode and the plugin host add more.
	if total < 112 {
		t.Fatalf("only %d methods were checked", total)
	}
}

func TestCoreGateRefusesRPCCallsWithoutTheCapability(t *testing.T) {
	t.Parallel()
	gate, serve, reached := gated(t)
	gate.ArmWindow()
	token := redeemed(t, serve(http.MethodPost, CoreBootstrapPath, nil))

	capability := func(value string) http.Header { return http.Header{CoreCapabilityHeader: {value}} }
	for name, header := range map[string]http.Header{
		"no header":    nil,
		"empty":        capability(""),
		"wrong":        capability(strings.Repeat("0", 64)),
		"prefix":       capability(token[:63]),
		"longer":       capability(token + "0"),
		"other header": {"Authorization": {"Bearer " + token}},
	} {
		if response := serve(http.MethodPost, CoreRPCCallPath, header); response.Code != http.StatusForbidden {
			t.Errorf("%s: RPC call answered %d", name, response.Code)
		}
	}
	for _, target := range []string{"/edzet-rpc//call", "/edzet-rpc/./call", "/edzet-rpc/x/../call", "//edzet-rpc/call", "/edzet-rpc/call/"} {
		if response := serve(http.MethodPost, target, nil); response.Code != http.StatusForbidden {
			t.Errorf("%s answered %d without the capability", target, response.Code)
		}
	}
	if *reached != 0 {
		t.Fatalf("%d refused RPC calls reached the handler", *reached)
	}

	response := serve(http.MethodPost, CoreRPCCallPath, capability(token))
	if response.Code != http.StatusOK || response.Header().Get("X-Core") != "yes" || *reached != 1 {
		t.Fatalf("a core RPC call was refused: %d, core %q, reached %d", response.Code, response.Header().Get("X-Core"), *reached)
	}

	// The WebSocket events endpoint passes through for first-frame auth and never
	// attaches coreVerifiedKey{} to the HTTP request context.
	evResp := serve(http.MethodGet, CoreRPCEventsPath, capability(token))
	if evResp.Code != http.StatusOK || evResp.Header().Get("X-Core") != "no" {
		t.Fatalf("events endpoint: %d, core %q", evResp.Code, evResp.Header().Get("X-Core"))
	}
}

func TestCoreGateVerifyToken(t *testing.T) {
	t.Parallel()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	var nilGate *CoreGate
	if nilGate.VerifyToken(gate.tokenHex) {
		t.Fatal("nil gate accepted a token")
	}
	if !gate.VerifyToken(gate.tokenHex) {
		t.Fatal("gate rejected its own token")
	}
	for _, bad := range []string{"", strings.Repeat("a", 64), gate.tokenHex[:63], gate.tokenHex + "0"} {
		if gate.VerifyToken(bad) {
			t.Errorf("gate accepted invalid token %q", bad)
		}
	}
}

func TestCoreGateDisableBootstrapRejectsBootstrapAndAllowsHeaderAuth(t *testing.T) {
	gate, serve, reached := gated(t)
	gate.ArmWindow()
	gate.ArmWindow()
	gate.AllowReloads()
	gate.DisableBootstrap()

	if !gate.BootstrapDisabled() {
		t.Fatal("BootstrapDisabled() = false, want true")
	}
	token := gate.HandshakeToken()
	if len(token) != 64 {
		t.Fatalf("HandshakeToken() length = %d, want 64", len(token))
	}

	// POST /edzet-internal/core-bootstrap is rejected even with open tickets and AllowReloads.
	resp := serve(http.MethodPost, CoreBootstrapPath, nil)
	if resp.Code != http.StatusForbidden {
		t.Fatalf("disabled bootstrap returned %d, want 403", resp.Code)
	}
	if strings.Contains(resp.Body.String(), token) {
		t.Fatal("disabled bootstrap leaked capability token")
	}

	// Valid X-Edzet-Core-Cap succeeds on HTTP RPC calls.
	capability := func(value string) http.Header { return http.Header{CoreCapabilityHeader: {value}} }
	rpcResp := serve(http.MethodPost, CoreRPCCallPath, capability(token))
	if rpcResp.Code != http.StatusOK || rpcResp.Header().Get("X-Core") != "yes" || *reached != 1 {
		t.Fatalf("header-authenticated RPC call failed: %d core=%q reached=%d", rpcResp.Code, rpcResp.Header().Get("X-Core"), *reached)
	}

	// Events WS upgrade requires valid X-Edzet-Core-Cap header when bootstrap is disabled
	// (rejects missing header, wrong header, and query-param token attempts).
	if evNoHeader := serve(http.MethodGet, CoreRPCEventsPath, nil); evNoHeader.Code != http.StatusForbidden {
		t.Fatalf("events without header returned %d, want 403", evNoHeader.Code)
	}
	if evWrongHeader := serve(http.MethodGet, CoreRPCEventsPath, capability(strings.Repeat("0", 64))); evWrongHeader.Code != http.StatusForbidden {
		t.Fatalf("events with wrong header returned %d, want 403", evWrongHeader.Code)
	}
	if evOK := serve(http.MethodGet, CoreRPCEventsPath, capability(token)); evOK.Code != http.StatusOK || evOK.Header().Get("X-Core") != "no" {
		t.Fatalf("events with valid header returned %d core=%q, want 200 core=no", evOK.Code, evOK.Header().Get("X-Core"))
	}
}

func TestCoreGateDisableBootstrapWebSocketHeaderUpgradeEndToEnd(t *testing.T) {
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	gate.ArmWindow()
	gate.DisableBootstrap()

	srv, err := rpc.NewServer(rpc.Config{
		CoreGate: gate,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	hs := srv.Handshake()
	if hs.CoreCapability != gate.HandshakeToken() || len(hs.CoreCapability) != 64 {
		t.Fatalf("Handshake().CoreCapability length=%d, want 64 matching gate token", len(hs.CoreCapability))
	}

	// 1. Bootstrap endpoint rejects POST with 403.
	bootResp, err := http.Post(srv.URL()+CoreBootstrapPath, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST %s returned %d, want 403", CoreBootstrapPath, bootResp.StatusCode)
	}

	wsURL := "ws" + strings.TrimPrefix(srv.URL(), "http") + CoreRPCEventsPath
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 2. WebSocket upgrade without header (and even with token in query string) is refused with 403.
	_, respNoHdr, err := websocket.Dial(ctx, wsURL+"?token="+hs.CoreCapability, nil)
	if err == nil || respNoHdr == nil || respNoHdr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for WS upgrade without X-Edzet-Core-Cap header, got resp=%v err=%v", respNoHdr, err)
	}

	// 3. WebSocket upgrade with wrong header is refused with 403.
	_, respBadHdr, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{CoreCapabilityHeader: {strings.Repeat("f", 64)}},
	})
	if err == nil || respBadHdr == nil || respBadHdr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for WS upgrade with wrong X-Edzet-Core-Cap header, got resp=%v err=%v", respBadHdr, err)
	}

	// 4. WebSocket upgrade with valid X-Edzet-Core-Cap header receives ready frame immediately
	// without sending a client auth frame, and supports bidirectional events.
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{CoreCapabilityHeader: {hs.CoreCapability}},
	})
	if err != nil {
		t.Fatalf("WS dial with valid X-Edzet-Core-Cap failed: %v", err)
	}
	defer conn.CloseNow()

	_, readyRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read ready frame: %v", err)
	}
	var readyFrame struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(readyRaw, &readyFrame); err != nil || readyFrame.Type != "ready" {
		t.Fatalf("expected ready frame, got %s", readyRaw)
	}

	inboundCh := make(chan rpc.Event, 1)
	unsub := srv.Events().On("electron:ping", func(ev rpc.Event) {
		inboundCh <- ev
	})
	defer unsub()

	// Go -> client event
	srv.Events().Emit("electron:pong", map[string]any{"ok": true})
	_, evRaw, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read outbound event: %v", err)
	}
	var outbound struct {
		Type string         `json:"type"`
		Name string         `json:"name"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(evRaw, &outbound); err != nil || outbound.Name != "electron:pong" || outbound.Data["ok"] != true {
		t.Fatalf("unexpected outbound event: %s", evRaw)
	}

	// Client -> Go event (default sender "main")
	inbound, _ := json.Marshal(map[string]any{
		"type": "emit",
		"name": "electron:ping",
		"data": map[string]any{"seq": 1},
	})
	if err := conn.Write(ctx, websocket.MessageText, inbound); err != nil {
		t.Fatalf("write inbound event: %v", err)
	}
	select {
	case ev := <-inboundCh:
		if ev.Sender != "main" {
			t.Fatalf("inbound event sender = %q, want main", ev.Sender)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for inbound client event")
	}
}
