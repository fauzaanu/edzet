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
