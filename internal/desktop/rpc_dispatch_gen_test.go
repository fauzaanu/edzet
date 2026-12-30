package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/desktop/rpc"
	"edzet/internal/model"
)

func allDesktopServicesForTest(gate *CoreGate) []any {
	return []any{
		NewAIService(gate, nil, nil),
		NewBenchmarkService(gate, nil, nil),
		NewBrowserService(gate, nil),
		NewCanvasService(gate, nil, nil, nil),
		NewChatService(gate, nil, nil, nil),
		NewCitationsService(gate, nil),
		NewDesignService(gate, nil, nil, nil),
		NewDhivehiService(gate, nil, nil),
		NewExportService(gate, nil, nil),
		NewLibraryService(gate, nil),
		NewPluginHostService(gate, nil, nil),
		NewPluginService(gate, nil, nil, "", nil),
		NewPresentationService(gate, nil, nil, nil),
		NewRecorderService(gate, nil, nil, nil, nil),
		NewRemoteService(gate, nil),
		NewSkillsService(gate, nil),
		NewSpreadsheetService(gate, nil),
		NewUpdateService(gate, nil, nil),
		NewWorkspaceService(gate, nil, nil, nil, nil),
		NewWritingService(gate, nil),
	}
}

// TestGeneratedTypedDispatcherCoversAllDesktopServices verifies that every
// exported RPC method of every desktop service registered in cmd/edzet/desktop.go
// is present in the generated typed dispatcher (catching any drift in CI if a
// method or service is added, renamed, or removed without running go generate).
func TestGeneratedTypedDispatcherCoversAllDesktopServices(t *testing.T) {
	gate := NewTestCoreGate()
	services := allDesktopServicesForTest(gate)

	// 1. Verify cmd/edzet/desktop.go service list matches TypedServiceNames().
	fset := token.NewFileSet()
	desktopFile := filepath.Join("..", "..", "cmd", "edzet", "desktop.go")
	af, err := parser.ParseFile(fset, desktopFile, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", desktopFile, err)
	}
	cmdServices := make(map[string]bool)
	ast.Inspect(af, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "desktop" {
			if strings.HasPrefix(sel.Sel.Name, "New") && strings.HasSuffix(sel.Sel.Name, "Service") {
				svcName := strings.TrimPrefix(sel.Sel.Name, "New")
				cmdServices[svcName] = true
			}
		}
		return true
	})
	if len(cmdServices) == 0 {
		t.Fatal("failed to extract desktop.New*Service registrations from cmd/edzet/desktop.go")
	}

	genNames := TypedServiceNames()
	genSet := make(map[string]bool, len(genNames))
	for _, name := range genNames {
		genSet[name] = true
	}
	for name := range cmdServices {
		if !genSet[name] {
			t.Errorf("service %s registered in cmd/edzet/desktop.go is missing from rpc_dispatch_gen.go (run go generate ./internal/desktop/...)", name)
		}
	}

	// 2. Register every service through RegisterTypedService and verify exact 1:1
	// method coverage against reflect.TypeOf(svc).
	disp := rpc.NewDispatcher(nil)
	totalMethods := 0
	for _, svc := range services {
		registered, err := RegisterTypedService(disp, svc)
		if err != nil {
			t.Fatalf("RegisterTypedService(%T): %v", svc, err)
		}
		if !registered {
			t.Fatalf("RegisterTypedService(%T) returned registered=false", svc)
		}

		rt := reflect.TypeOf(svc)
		svcName := rt.Elem().Name()

		var reflectedMethods []string
		for i := range rt.NumMethod() {
			m := rt.Method(i)
			if !m.IsExported() {
				continue
			}
			reflectedMethods = append(reflectedMethods, m.Name)
			if !disp.HasTypedMethod(svcName, m.Name) {
				t.Errorf("%s.%s is exported on *%s but missing from generated typed dispatcher (run go generate ./internal/desktop/...)", svcName, m.Name, svcName)
			}
		}
		sort.Strings(reflectedMethods)

		typedMethods := disp.TypedMethods(svcName)
		if !reflect.DeepEqual(typedMethods, reflectedMethods) {
			t.Errorf("%s method set mismatch:\n  typed:     %v\n  reflected: %v\n(run go generate ./internal/desktop/...)", svcName, typedMethods, reflectedMethods)
		}
		totalMethods += len(reflectedMethods)
	}

	if totalMethods < 400 {
		t.Fatalf("expected ~424 generated methods across 20 desktop services, got %d", totalMethods)
	}

	// 3. Unknown service type returns (false, nil); typed nil returns error.
	if ok, err := RegisterTypedService(disp, struct{}{}); ok || err != nil {
		t.Fatalf("RegisterTypedService(unknown) = (%v, %v), want (false, nil)", ok, err)
	}
	var nilSvc *WorkspaceService
	if ok, err := RegisterTypedService(disp, nilSvc); !ok || err == nil {
		t.Fatalf("RegisterTypedService(nil *WorkspaceService) = (%v, %v), want (true, error)", ok, err)
	}
}

type parityLogEntry struct {
	level   slog.Level
	message string
	attrs   map[string]string
}

type parityLogCapture struct {
	mu      sync.Mutex
	entries []parityLogEntry
}

func (c *parityLogCapture) Enabled(context.Context, slog.Level) bool { return true }
func (c *parityLogCapture) Handle(_ context.Context, r slog.Record) error {
	attrs := make(map[string]string)
	r.Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.String()
		return true
	})
	c.mu.Lock()
	c.entries = append(c.entries, parityLogEntry{level: r.Level, message: r.Message, attrs: attrs})
	c.mu.Unlock()
	return nil
}
func (c *parityLogCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *parityLogCapture) WithGroup(string) slog.Handler      { return c }
func (c *parityLogCapture) snapshot() []parityLogEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]parityLogEntry, len(c.entries))
	copy(out, c.entries)
	return out
}

type parityService struct{}

type parityReply struct {
	Sum   int    `json:"sum"`
	Label string `json:"label"`
}

func (s *parityService) Void(ctx context.Context)                  {}
func (s *parityService) Single(ctx context.Context, a int) int     { return a * 2 }
func (s *parityService) NoCtx(a, b int) int                        { return a + b }
func (s *parityService) ErrOnly(ctx context.Context, fail bool) error {
	if fail {
		return &model.Error{Code: model.ErrNotFound, Message: "bad input"}
	}
	return nil
}
func (s *parityService) Multi(ctx context.Context, a, b int, opt *string) (parityReply, error) {
	label := ""
	if opt != nil {
		label = *opt
	}
	return parityReply{Sum: a + b, Label: label}, nil
}
func (s *parityService) Boom(ctx context.Context) (string, error) {
	panic("typed boom")
}
func (s *parityService) Slow(ctx context.Context) (string, error) {
	time.Sleep(25 * time.Millisecond)
	return "slow-ok", nil
}

func registerParityTyped(d *rpc.Dispatcher, s *parityService) error {
	return d.RegisterTypedService("parityService", map[string]rpc.TypedHandler{
		"Void": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 0, "parityService", "Void"); err != nil {
				return nil, err
			}
			s.Void(ctx)
			return nil, nil
		},
		"Single": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 1, "parityService", "Single"); err != nil {
				return nil, err
			}
			a0, err := rpc.DecodeArg[int](args, 0, "parityService", "Single")
			if err != nil {
				return nil, err
			}
			return s.Single(ctx, a0), nil
		},
		"NoCtx": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 2, "parityService", "NoCtx"); err != nil {
				return nil, err
			}
			a0, err := rpc.DecodeArg[int](args, 0, "parityService", "NoCtx")
			if err != nil {
				return nil, err
			}
			a1, err := rpc.DecodeArg[int](args, 1, "parityService", "NoCtx")
			if err != nil {
				return nil, err
			}
			return s.NoCtx(a0, a1), nil
		},
		"ErrOnly": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 1, "parityService", "ErrOnly"); err != nil {
				return nil, err
			}
			a0, err := rpc.DecodeArg[bool](args, 0, "parityService", "ErrOnly")
			if err != nil {
				return nil, err
			}
			return nil, s.ErrOnly(ctx, a0)
		},
		"Multi": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 3, "parityService", "Multi"); err != nil {
				return nil, err
			}
			a0, err := rpc.DecodeArg[int](args, 0, "parityService", "Multi")
			if err != nil {
				return nil, err
			}
			a1, err := rpc.DecodeArg[int](args, 1, "parityService", "Multi")
			if err != nil {
				return nil, err
			}
			a2, err := rpc.DecodeArg[*string](args, 2, "parityService", "Multi")
			if err != nil {
				return nil, err
			}
			return s.Multi(ctx, a0, a1, a2)
		},
		"Boom": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 0, "parityService", "Boom"); err != nil {
				return nil, err
			}
			return s.Boom(ctx)
		},
		"Slow": func(ctx context.Context, args []json.RawMessage) (any, error) {
			if err := rpc.CheckMaxArgs(args, 0, "parityService", "Slow"); err != nil {
				return nil, err
			}
			return s.Slow(ctx)
		},
	})
}

func marshalParityErr(err error) []byte {
	var domain *model.Error
	if !errors.As(err, &domain) {
		domain = &model.Error{Code: model.ErrUnavailable, Message: "workspace operation failed"}
	}
	data, _ := json.Marshal(domain)
	return data
}

func postDispatcher(d *rpc.Dispatcher, body any) (int, string) {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, rpc.RPCCallPath, bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	d.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

// TestTypedVsReflectDispatchParity confirms byte-for-byte HTTP status, payload,
// error envelope, panic recovery, and slow-RPC counter parity between typed
// handlers and the reflect dispatcher, plus end-to-end calls on generated
// desktop service handlers.
func TestTypedVsReflectDispatchParity(t *testing.T) {
	logs := &parityLogCapture{}
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(logs))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	typedDisp := rpc.NewDispatcher(marshalParityErr)
	reflectDisp := rpc.NewDispatcher(marshalParityErr)
	typedDisp.SetSlowThreshold(15 * time.Millisecond)
	reflectDisp.SetSlowThreshold(15 * time.Millisecond)

	svc := &parityService{}
	if err := registerParityTyped(typedDisp, svc); err != nil {
		t.Fatal(err)
	}
	if err := reflectDisp.RegisterService(svc); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		req  map[string]any
	}{
		{"void", map[string]any{"service": "parityService", "method": "Void", "args": []any{}}},
		{"single", map[string]any{"service": "parityService", "method": "Single", "args": []any{21}}},
		{"no_ctx", map[string]any{"service": "parityService", "method": "NoCtx", "args": []any{19, 23}}},
		{"err_only_nil", map[string]any{"service": "parityService", "method": "ErrOnly", "args": []any{false}}},
		{"err_only_domain", map[string]any{"service": "parityService", "method": "ErrOnly", "args": []any{true}}},
		{"multi_full", map[string]any{"service": "parityService", "method": "Multi", "args": []any{3, 4, "hi"}}},
		{"multi_omitted_optional", map[string]any{"service": "parityService", "method": "Multi", "args": []any{5, 6}}},
		{"too_many_args", map[string]any{"service": "parityService", "method": "Single", "args": []any{1, 2}}},
		{"bad_arg_json", map[string]any{"service": "parityService", "method": "Single", "args": []any{"not-an-int"}}},
		{"panic_recovery", map[string]any{"service": "parityService", "method": "Boom", "args": []any{}}},
		{"slow_call", map[string]any{"service": "parityService", "method": "Slow", "args": []any{}}},
		{"unknown_method", map[string]any{"service": "parityService", "method": "Missing", "args": []any{}}},
		{"unknown_service", map[string]any{"service": "NoSuchService", "method": "Foo", "args": []any{}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStatus, gotBody := postDispatcher(typedDisp, tc.req)
			wantStatus, wantBody := postDispatcher(reflectDisp, tc.req)
			if gotStatus != wantStatus {
				t.Fatalf("status mismatch: typed=%d reflect=%d (typedBody=%s reflectBody=%s)", gotStatus, wantStatus, gotBody, wantBody)
			}
			if gotBody != wantBody {
				t.Fatalf("body mismatch:\n  typed:   %s\n  reflect: %s", gotBody, wantBody)
			}
		})
	}

	if typedDisp.Stats() != reflectDisp.Stats() {
		t.Fatalf("dispatcher stats mismatch: typed=%+v reflect=%+v", typedDisp.Stats(), reflectDisp.Stats())
	}
	if st := typedDisp.Stats(); st.Panics != 1 || st.SlowCalls < 1 {
		t.Fatalf("expected Panics=1 and SlowCalls>=1, got %+v", st)
	}

	// Verify panic slog.Error with stack trace and slow RPC slog.Warn were emitted.
	var sawPanicLog, sawSlowLog bool
	for _, entry := range logs.snapshot() {
		if entry.level == slog.LevelError && strings.Contains(entry.message, "panicked") && entry.attrs["stack"] != "" {
			sawPanicLog = true
		}
		if entry.level == slog.LevelWarn && strings.Contains(entry.message, "slow RPC") {
			sawSlowLog = true
		}
	}
	if !sawPanicLog || !sawSlowLog {
		t.Fatalf("expected panic & slow logs (sawPanic=%v sawSlow=%v)", sawPanicLog, sawSlowLog)
	}

	// End-to-end parity on real generated desktop service handlers (void, single value, unauthorized error).
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	expSvc := NewExportService(gate, nil, nil)
	updSvc := NewUpdateService(gate, nil, nil)
	wrtSvc := NewWritingService(gate, nil)

	genDisp := rpc.NewDispatcher(marshalParityErr)
	refDisp := rpc.NewDispatcher(marshalParityErr)
	for _, s := range []any{expSvc, updSvc, wrtSvc} {
		ok, err := RegisterTypedService(genDisp, s)
		if err != nil || !ok {
			t.Fatalf("RegisterTypedService(%T) = (%v, %v)", s, ok, err)
		}
		if err := refDisp.RegisterService(s); err != nil {
			t.Fatal(err)
		}
	}

	coreCtx := gate.WithCore(context.Background())
	// 1. ExportService.Platform (single string return with core ctx)
	pTyped, errT := genDisp.Call(coreCtx, "ExportService", "Platform", nil)
	pReflect, errR := refDisp.Call(coreCtx, "ExportService", "Platform", nil)
	if errT != nil || errR != nil || !bytes.Equal(pTyped, pReflect) {
		t.Fatalf("ExportService.Platform mismatch: typed=(%s,%v) reflect=(%s,%v)", pTyped, errT, pReflect, errR)
	}

	// 2. UpdateService.CancelUpdateDownload (void return)
	vTyped, errT := genDisp.Call(context.Background(), "UpdateService", "CancelUpdateDownload", nil)
	vReflect, errR := refDisp.Call(context.Background(), "UpdateService", "CancelUpdateDownload", nil)
	if errT != nil || errR != nil || string(vTyped) != "null" || string(vReflect) != "null" {
		t.Fatalf("CancelUpdateDownload mismatch: typed=(%s,%v) reflect=(%s,%v)", vTyped, errT, vReflect, errR)
	}

	// 3. WritingService.GetDocument without CoreGate -> exact unauthorized error parity
	_, errT = genDisp.Call(context.Background(), "WritingService", "GetDocument", []json.RawMessage{json.RawMessage(`"doc-1"`)})
	_, errR = refDisp.Call(context.Background(), "WritingService", "GetDocument", []json.RawMessage{json.RawMessage(`"doc-1"`)})
	if errT == nil || errR == nil || errT.Kind != errR.Kind || errT.Message != errR.Message || !bytes.Equal(errT.Cause, errR.Cause) {
		t.Fatalf("WritingService.GetDocument error mismatch: typed=%+v reflect=%+v", errT, errR)
	}
}

func BenchmarkDesktopDispatchTyped(b *testing.B) {
	gate := NewTestCoreGate()
	expSvc := NewExportService(gate, nil, nil)
	disp := rpc.NewDispatcher(nil)
	disp.SetSlowThreshold(0)
	if err := RegisterExportServiceTyped(disp, expSvc); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, rpcErr := disp.Call(ctx, "ExportService", "Platform", nil); rpcErr != nil {
			b.Fatal(rpcErr)
		}
	}
}

func BenchmarkDesktopDispatchReflect(b *testing.B) {
	gate := NewTestCoreGate()
	expSvc := NewExportService(gate, nil, nil)
	disp := rpc.NewDispatcher(nil)
	disp.SetSlowThreshold(0)
	if err := disp.RegisterService(expSvc); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, rpcErr := disp.Call(ctx, "ExportService", "Platform", nil); rpcErr != nil {
			b.Fatal(rpcErr)
		}
	}
}
