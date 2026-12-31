package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/ai"
	"edzet/internal/export"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
)

type stubRecorderSession struct {
	paused    bool
	stopped   bool
	cancelled bool
}

func (s *stubRecorderSession) Pause() error  { s.paused = true; return nil }
func (s *stubRecorderSession) Resume() error { s.paused = false; return nil }
func (s *stubRecorderSession) Stop() (recorder.CaptureStopResult, error) {
	s.stopped = true
	return recorder.CaptureStopResult{
		DurationMediaMs: 4200,
		Width:           1920,
		Height:          1080,
		ScaleFactor:     2.0,
		T0HostNs:        1_000_000_000,
		RawBytes:        2048,
	}, nil
}
func (s *stubRecorderSession) Cancel() error { s.cancelled = true; return nil }

type stubRecorderEngine struct {
	session       *stubRecorderSession
	unsupported   bool
	perms         *recorder.PermissionStatus
	startErr      error
	lastCfg       recorder.CaptureConfig
	lastExportReq recorder.EngineExportRequest
	exportDone    chan recorder.EngineExportRequest
}

func (e *stubRecorderEngine) Capabilities() recorder.Capabilities {
	if e.unsupported {
		return recorder.Capabilities{Supported: false, Platform: "linux"}
	}
	return recorder.Capabilities{Supported: true, Platform: "darwin", SupportsDesktopAudio: true, SupportsMicrophone: true}
}
func (e *stubRecorderEngine) CheckPermissions(context.Context) (recorder.PermissionStatus, error) {
	if e.perms != nil {
		return *e.perms, nil
	}
	return recorder.PermissionStatus{Granted: true, ScreenRecording: "granted", Microphone: "granted"}, nil
}
func (e *stubRecorderEngine) OpenScreenRecordingSettings() error { return nil }
func (e *stubRecorderEngine) SetWindowProvider(func() uintptr)   {}
func (e *stubRecorderEngine) StartCapture(_ context.Context, cfg recorder.CaptureConfig, cb recorder.CaptureCallbacks) (recorder.CaptureSession, error) {
	e.lastCfg = cfg
	if e.startErr != nil {
		return nil, e.startErr
	}
	_ = os.WriteFile(cfg.OutputMovPath, []byte("fake-mov"), 0o600)
	if cb.OnFrame0 != nil {
		cb.OnFrame0(1_000_000_000, 1920, 1080, 2.0)
	}
	e.session = &stubRecorderSession{}
	return e.session, nil
}
func (e *stubRecorderEngine) ExportTake(_ context.Context, req recorder.EngineExportRequest, onProgress func(float64)) (recorder.EngineExportResult, error) {
	e.lastExportReq = req
	if onProgress != nil {
		onProgress(1.0)
	}
	_ = os.WriteFile(req.OutputPath, []byte("fake-mp4"), 0o600)
	if e.exportDone != nil {
		select {
		case e.exportDone <- req:
		default:
		}
	}
	return recorder.EngineExportResult{OutputPath: req.OutputPath, DurationMs: 4200, Bytes: 8, Width: 1920, Height: 1080}, nil
}

type mockRecorderShell struct {
	mu             sync.Mutex
	connected      bool
	calls          []string
	lastParams     map[string]any
	notifications  []struct {
		method string
		params any
	}
	notifyHandlers map[string]func(json.RawMessage)
	callHandler    func(method string, params any) (any, error)
}

func newMockRecorderShell() *mockRecorderShell {
	return &mockRecorderShell{
		connected:      true,
		lastParams:     map[string]any{},
		notifyHandlers: map[string]func(json.RawMessage){},
	}
}

func (m *mockRecorderShell) Connected() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.connected
}

func (m *mockRecorderShell) Call(_ context.Context, method string, params any, resultOut any) error {
	m.mu.Lock()
	m.calls = append(m.calls, method)
	m.lastParams[method] = params
	handler := m.callHandler
	m.mu.Unlock()

	if handler == nil {
		return nil
	}
	res, err := handler(method, params)
	if err != nil {
		return err
	}
	if resultOut != nil && res != nil {
		raw, err := json.Marshal(res)
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, resultOut)
	}
	return nil
}

func (m *mockRecorderShell) Notify(method string, params any) error {
	m.mu.Lock()
	m.notifications = append(m.notifications, struct {
		method string
		params any
	}{method: method, params: params})
	m.mu.Unlock()
	return nil
}

func (m *mockRecorderShell) HandleNotification(method string, fn func(params json.RawMessage)) {
	m.mu.Lock()
	m.notifyHandlers[method] = fn
	m.mu.Unlock()
}

func (m *mockRecorderShell) emitFromElectron(method string, payload any) {
	m.mu.Lock()
	fn := m.notifyHandlers[method]
	m.mu.Unlock()
	if fn != nil {
		raw, _ := json.Marshal(payload)
		fn(raw)
	}
}

func TestRecorderServiceRequiresCoreOnEveryMethod(t *testing.T) {
	t.Parallel()
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewRecorderService(gate, nil, nil, nil, nil)

	expectedMethods := []string{
		"GetCapabilities",
		"GetState",
		"CheckPermissions",
		"RequestPermissions",
		"OpenScreenRecordingSettings",
		"OpenPermissionSettings",
		"StartRecording",
		"PauseRecording",
		"ResumeRecording",
		"StopRecording",
		"CancelRecording",
		"DropManualMarker",
		"SyncClock",
		"IngestMarkers",
		"ListTakes",
		"GetTake",
		"GetPreviewURL",
		"SaveCuts",
		"AutoTrim",
		"AnalyzeTakeActivity",
		"EstimateExport",
		"GenerateCamera",
		"StartExport",
		"CancelExport",
		"ExtractFrame",
		"DeleteTake",
		"RevealFile",
	}

	val := reflect.ValueOf(svc)
	typ := val.Type()
	if typ.NumMethod() != len(expectedMethods) {
		t.Fatalf("RecorderService has %d exported methods, expected %d", typ.NumMethod(), len(expectedMethods))
	}
	for _, name := range expectedMethods {
		if _, ok := typ.MethodByName(name); !ok {
			t.Errorf("RecorderService missing method %s", name)
		}
	}

	contextType := reflect.TypeFor[context.Context]()
	errorType := reflect.TypeFor[error]()
	for i := range val.NumMethod() {
		method := typ.Method(i)
		sig := method.Type
		if sig.NumIn() < 2 || sig.In(1) != contextType {
			t.Errorf("RecorderService.%s does not take context.Context first", method.Name)
			continue
		}
		args := []reflect.Value{reflect.ValueOf(context.Background())}
		for in := 2; in < sig.NumIn(); in++ {
			args = append(args, reflect.Zero(sig.In(in)))
		}
		results := val.Method(i).Call(args)
		refused := false
		for _, res := range results {
			if res.Type() == errorType {
				refused = !res.IsNil() && errors.Is(res.Interface().(error), model.ErrUnauthorized)
			} else if !res.IsZero() {
				t.Errorf("RecorderService.%s returned non-zero value without core capability: %v", method.Name, res)
			}
		}
		if !refused {
			t.Errorf("RecorderService.%s did not return ErrUnauthorized without core capability", method.Name)
		}
	}
}

func TestRecorderServicePluginGuardAndFlow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	if err := mgr.StartMediaServer(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	var stateUpdates []string
	var dialogPicked string
	var revealed string
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, func(_ context.Context, filename string, format export.FormatInfo) (string, error) {
		return dialogPicked, nil
	}, func(st recorder.RecorderState) {
		stateUpdates = append(stateUpdates, st.State)
	})
	svc.revealFn = func(path string) error {
		revealed = path
		return nil
	}

	// Recorder plugin is off by default: all mutating/OS methods must be rejected.
	if _, err := svc.RequestPermissions(ctx, recorder.PermissionRequest{Screen: true}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("RequestPermissions disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.OpenScreenRecordingSettings(ctx); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("OpenScreenRecordingSettings disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.OpenPermissionSettings(ctx, "microphone"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("OpenPermissionSettings disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Demo"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("StartRecording disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.PauseRecording(ctx); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("PauseRecording disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.ResumeRecording(ctx); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("ResumeRecording disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.DropManualMarker(ctx, "x"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("DropManualMarker disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.IngestMarkers(ctx, "rec_1", nil); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("IngestMarkers disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.SaveCuts(ctx, "rec_1", recorder.CutsSpec{}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("SaveCuts disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.AutoTrim(ctx, "rec_1", recorder.AutoTrimOptions{}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("AutoTrim disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.AnalyzeTakeActivity(ctx, "rec_1"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("AnalyzeTakeActivity disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.GenerateCamera(ctx, "rec_1", "9:16", "follow"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("GenerateCamera disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: "rec_1"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("StartExport disabled = %v, want ErrUnavailable", err)
	}
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{TakeID: "rec_1"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("ExtractFrame disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.DeleteTake(ctx, "rec_1"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("DeleteTake disabled = %v, want ErrUnavailable", err)
	}
	if err := svc.RevealFile(ctx, filepath.Join(dir, "out.mp4")); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("RevealFile disabled = %v, want ErrUnavailable", err)
	}

	// Read-only queries still work while disabled.
	if _, err := svc.GetCapabilities(ctx); err != nil {
		t.Fatalf("GetCapabilities while disabled: %v", err)
	}
	if _, err := svc.GetState(ctx); err != nil {
		t.Fatalf("GetState while disabled: %v", err)
	}

	// Enable recorder plugin.
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatalf("enable recorder plugin: %v", err)
	}

	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StateIdle {
		t.Fatalf("initial GetState = (%+v, %v), want idle", st, err)
	}

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "My Demo"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if summary.TakeID == "" {
		t.Fatal("expected non-empty takeID")
	}
	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StateRecording || st.TakeID != summary.TakeID {
		t.Fatalf("recording GetState = (%+v, %v), want recording for %s", st, err, summary.TakeID)
	}

	if _, err := svc.PauseRecording(ctx); err != nil {
		t.Fatalf("PauseRecording: %v", err)
	}
	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StatePaused || st.TakeID != summary.TakeID {
		t.Fatalf("paused GetState = (%+v, %v), want paused for %s", st, err, summary.TakeID)
	}
	if _, err := svc.ResumeRecording(ctx); err != nil {
		t.Fatalf("ResumeRecording: %v", err)
	}
	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StateRecording || st.TakeID != summary.TakeID {
		t.Fatalf("resumed GetState = (%+v, %v), want recording for %s", st, err, summary.TakeID)
	}
	if err := svc.DropManualMarker(ctx, "Highlight"); err != nil {
		t.Fatalf("DropManualMarker: %v", err)
	}
	if ts, err := svc.SyncClock(ctx); err != nil || ts <= 0 {
		t.Fatalf("SyncClock = (%d, %v)", ts, err)
	}

	detail, err := svc.StopRecording(ctx)
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if detail.Meta.TakeID != summary.TakeID || detail.PreviewURL == "" {
		t.Fatalf("unexpected TakeDetail: %+v", detail)
	}
	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StateIdle {
		t.Fatalf("post-stop GetState = (%+v, %v), want idle", st, err)
	}

	// Cancelled save dialog returns ExportStatusCancelled without error.
	dialogPicked = ""
	cancelledJob, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: summary.TakeID})
	if err != nil || cancelledJob.Status != recorder.ExportStatusCancelled {
		t.Fatalf("cancelled StartExport = (%+v, %v)", cancelledJob, err)
	}

	// Accepted save dialog starts export and records path in RevealFile allowlist.
	est, err := svc.EstimateExport(ctx, recorder.ExportRequest{TakeID: summary.TakeID, Format: "mp4", Quality: "balanced"})
	if err != nil || est.EstimatedBytes <= 0 || est.OutWidth != 1920 || est.OutHeight != 1080 {
		t.Fatalf("EstimateExport = (%+v, %v)", est, err)
	}
	activity, actErr := svc.AnalyzeTakeActivity(ctx, summary.TakeID)
	if activity.TakeID != summary.TakeID {
		t.Fatalf("AnalyzeTakeActivity TakeID = %q, want %q (err=%v)", activity.TakeID, summary.TakeID, actErr)
	}
	if !activity.FFmpegAvailable && actErr != nil {
		t.Fatalf("AnalyzeTakeActivity without ffmpeg returned unexpected error: %v", actErr)
	}

	dialogPicked = filepath.Join(dir, "out.mp4")
	job, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: summary.TakeID})
	if err != nil || job.JobID == "" || job.OutputPath != dialogPicked {
		t.Fatalf("StartExport = (%+v, %v)", job, err)
	}
	// Wait briefly for stub export goroutine to write the file.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, statErr := os.Stat(dialogPicked); statErr == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// RevealFile succeeds for session-exported file.
	if err := svc.RevealFile(ctx, dialogPicked); err != nil || revealed != dialogPicked {
		t.Fatalf("RevealFile(exported) = %v, revealed=%q", err, revealed)
	}

	// RevealFile rejects empty, relative, traversal, unexported, and symlink paths.
	if err := svc.RevealFile(ctx, ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("RevealFile('') = %v, want ErrValidation", err)
	}
	if err := svc.RevealFile(ctx, "relative/out.mp4"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("RevealFile(relative) = %v, want ErrValidation", err)
	}
	if err := svc.RevealFile(ctx, "../escape.mp4"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("RevealFile(traversal) = %v, want ErrValidation", err)
	}
	unexported := filepath.Join(dir, "unexported.mp4")
	if err := os.WriteFile(unexported, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.RevealFile(ctx, unexported); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("RevealFile(unexported) = %v, want ErrValidation", err)
	}
	linkPath := filepath.Join(dir, "link.mp4")
	if err := os.Symlink(dialogPicked, linkPath); err != nil {
		t.Fatal(err)
	}
	svc.rememberExport(linkPath)
	if err := svc.RevealFile(ctx, linkPath); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("RevealFile(symlink) = %v, want ErrValidation", err)
	}

	if err := svc.DeleteTake(ctx, summary.TakeID); err != nil {
		t.Fatalf("DeleteTake: %v", err)
	}
	if len(stateUpdates) == 0 {
		t.Fatal("expected onStateChange callbacks")
	}
}

func TestRecorderServiceElectronShellBridgeIntegration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}

	eng := &stubRecorderEngine{
		perms: &recorder.PermissionStatus{
			Granted:         false,
			ScreenRecording: "denied",
			Microphone:      "not_determined",
			IsAdHocSigned:   true,
		},
	}
	mgr := recorder.NewManager(dir, eng, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	shell := newMockRecorderShell()
	shell.callHandler = func(method string, params any) (any, error) {
		switch method {
		case "recorder.checkPermissions":
			return electronPermissionResponse{
				Screen:     "granted",
				Microphone: "not-determined",
				Platform:   "darwin",
			}, nil
		case "recorder.requestPermissions":
			return electronPermissionResponse{
				Screen:        "denied",
				Microphone:    "granted",
				Platform:      "darwin",
				NeedsRelaunch: true,
			}, nil
		case "recorder.getTargetWindow":
			return recorder.TargetWindowInfo{
				WindowID:    4242,
				PID:         9999,
				ScaleFactor: 2.0,
			}, nil
		case "recorder.openScreenSettings", "window.show":
			return map[string]bool{"ok": true}, nil
		default:
			return nil, nil
		}
	}

	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)
	AttachRecorderShell(svc, shell)

	// 1. Electron reports screen=granted while native preflight is false => NeedsRelaunch=true.
	perms, err := svc.CheckPermissions(ctx)
	if err != nil {
		t.Fatalf("CheckPermissions: %v", err)
	}
	if perms.Granted || !perms.NeedsRelaunch || perms.Microphone != "not_determined" {
		t.Fatalf("expected NeedsRelaunch=true and mic=not_determined, got %+v", perms)
	}

	// 2. RequestPermissions delegates to Electron and reconciles result.
	reqPerms, err := svc.RequestPermissions(ctx, recorder.PermissionRequest{Screen: true, Microphone: true})
	if err != nil {
		t.Fatalf("RequestPermissions: %v", err)
	}
	if !reqPerms.NeedsRelaunch || reqPerms.Microphone != "granted" {
		t.Fatalf("unexpected RequestPermissions result: %+v", reqPerms)
	}

	// 3. OpenPermissionSettings routes to Electron recorder.openScreenSettings.
	if err := svc.OpenPermissionSettings(ctx, "microphone"); err != nil {
		t.Fatalf("OpenPermissionSettings(microphone): %v", err)
	}

	// 4. StartRecording queries Electron target window and passes it to CaptureConfig,
	//    and sends recorder.trayUpdate notification.
	if _, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Electron Demo", Microphone: true}); err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if eng.lastCfg.TargetWindowID != 4242 || eng.lastCfg.TargetPID != 9999 || eng.lastCfg.TargetScaleFactor != 2.0 {
		t.Fatalf("expected Electron target window info in CaptureConfig, got %+v", eng.lastCfg)
	}

	// 5. Tray actions from Electron control pause -> resume -> marker -> stop.
	shell.emitFromElectron("recorder.trayAction", map[string]string{"action": "pause"})
	if st, _ := svc.GetState(ctx); st.State != recorder.StatePaused {
		t.Fatalf("after tray pause, state = %q, want paused", st.State)
	}
	shell.emitFromElectron("recorder.trayAction", map[string]string{"action": "resume"})
	if st, _ := svc.GetState(ctx); st.State != recorder.StateRecording {
		t.Fatalf("after tray resume, state = %q, want recording", st.State)
	}
	shell.emitFromElectron("recorder.trayAction", map[string]string{"action": "marker"})
	if st, _ := svc.GetState(ctx); st.MarkerCount < 1 {
		t.Fatalf("after tray marker, markerCount = %d, want >= 1", st.MarkerCount)
	}
	shell.emitFromElectron("recorder.trayAction", map[string]string{"action": "stop"})
	if st, _ := svc.GetState(ctx); st.State != recorder.StateIdle {
		t.Fatalf("after tray stop, state = %q, want idle", st.State)
	}

	shell.mu.Lock()
	notifyCount := len(shell.notifications)
	shell.mu.Unlock()
	if notifyCount == 0 {
		t.Fatal("expected recorder.trayUpdate notifications to be sent to Electron")
	}
}

func TestRecorderServiceStartExportUnsupportedFailsBeforeDialog(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	mgr := recorder.NewManager(dir, &stubRecorderEngine{unsupported: true}, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	dialogCalled := false
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, func(_ context.Context, filename string, format export.FormatInfo) (string, error) {
		dialogCalled = true
		return filepath.Join(dir, "never.mp4"), nil
	}, nil)

	if _, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: "rec_1"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("StartExport unsupported = %v, want ErrUnavailable", err)
	}
	if dialogCalled {
		t.Fatal("SaveFile dialog must not be opened when platform is unsupported")
	}
}

func TestSanitizeRecorderFilename(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"My Demo 2026!", "My Demo 2026"},
		{"CON", "edzet-recording"},
		{"con", "edzet-recording"},
		{"prn", "edzet-recording"},
		{"AUX", "edzet-recording"},
		{"nul", "edzet-recording"},
		{"COM1", "edzet-recording"},
		{"com9", "edzet-recording"},
		{"LPT1", "edzet-recording"},
		{"lpt9", "edzet-recording"},
		{"COM10", "COM10"},
	}
	for _, tc := range cases {
		if got := sanitizeRecorderFilename(tc.in); got != tc.want {
			t.Errorf("sanitizeRecorderFilename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRecorderServiceTrayStopDuringConcurrentAgentActivity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}

	eng := &stubRecorderEngine{}
	mgr := recorder.NewManager(dir, eng, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	shell := newMockRecorderShell()
	windowShown := make(chan struct{}, 1)
	shell.callHandler = func(method string, _ any) (any, error) {
		if method == "window.show" {
			select {
			case windowShown <- struct{}{}:
			default:
			}
			return map[string]bool{"ok": true}, nil
		}
		return nil, nil
	}

	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)
	AttachRecorderShell(svc, shell)

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Agent Tray Stop"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}

	stopLoad := make(chan struct{})
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopLoad:
					return
				default:
					TapRecorderAIRunMarker(mgr, ai.Event{Kind: "thinking", RunID: "run_1"})
					TapRecorderAIRunMarker(mgr, ai.Event{Kind: "thinking", Status: "Done", RunID: "run_1"})
					_ = svc.IngestMarkers(ctx, summary.TakeID, []recorder.MarkerInput{
						{Src: "fe", Type: "cursor", Zone: "workspace"},
					})
				}
			}
		}()
	}

	time.Sleep(15 * time.Millisecond)
	shell.emitFromElectron("recorder.trayAction", map[string]string{"action": "stop"})
	close(stopLoad)
	wg.Wait()

	if st, err := svc.GetState(ctx); err != nil || st.State != recorder.StateIdle {
		t.Fatalf("expected idle after tray stop, got (%+v, %v)", st, err)
	}
	select {
	case <-windowShown:
	case <-time.After(2 * time.Second):
		t.Fatal("expected tray stop to invoke window.show")
	}
}

func TestAttachRecorderShellBrowserFocusTelemetry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	shell := newMockRecorderShell()
	telemetryCh := make(chan bool, 4)
	shell.callHandler = func(method string, params any) (any, error) {
		if method == "browser.setRecordingTelemetryEnabled" {
			raw, _ := json.Marshal(params)
			var payload struct {
				Active bool `json:"active"`
			}
			_ = json.Unmarshal(raw, &payload)
			telemetryCh <- payload.Active
			return map[string]any{"ok": true, "active": payload.Active}, nil
		}
		return nil, nil
	}

	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)
	AttachRecorderShell(svc, shell)

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "HTML Focus Test"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	select {
	case active := <-telemetryCh:
		if !active {
			t.Fatal("expected browser.setRecordingTelemetryEnabled active=true on StartRecording")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for browser.setRecordingTelemetryEnabled active=true")
	}

	// Emit browser.recordingFocusRect notification from Electron while recording.
	shell.emitFromElectron("browser.recordingFocusRect", map[string]any{
		"type":       "browser_focus_rect",
		"pane":       "workspace",
		"rect":       []float64{0.25, 0.65, 0.38, 0.16},
		"targetRect": []float64{0.27, 0.68, 0.30, 0.08},
		"focusKind":  "composer",
		"label":      "form",
	})
	shell.emitFromElectron("browser.recordingFocusRect", map[string]any{
		"type":      "browser_focus_blur",
		"pane":      "workspace",
		"focusKind": "page",
		"label":     "submit",
	})

	detail, err := svc.StopRecording(ctx)
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if detail.Meta.TakeID != summary.TakeID {
		t.Fatalf("take ID mismatch: %s vs %s", detail.Meta.TakeID, summary.TakeID)
	}

	select {
	case active := <-telemetryCh:
		if active {
			t.Fatal("expected browser.setRecordingTelemetryEnabled active=false on StopRecording")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for browser.setRecordingTelemetryEnabled active=false")
	}

	var foundFocus, foundBlur bool
	for _, m := range detail.Markers {
		if m.Type == "browser_focus_rect" && m.FocusKind == "composer" && len(m.Rect) == 4 && len(m.TargetRect) == 4 {
			foundFocus = true
		}
		if m.Type == "browser_focus_blur" && m.FocusKind == "page" {
			foundBlur = true
		}
	}
	if !foundFocus || !foundBlur {
		t.Fatalf("expected browser_focus_rect + browser_focus_blur markers, got %+v", detail.Markers)
	}
}

func TestRecorderServiceStartRecordingPermissionErrorIsHumanReadable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}

	// Case 1: Electron reports screen=granted while native preflight is false (NeedsRelaunch)
	// and native StartCapture returns a raw ScreenCaptureKit permission error.
	eng := &stubRecorderEngine{
		perms: &recorder.PermissionStatus{
			Granted:         false,
			ScreenRecording: "denied",
			Microphone:      "granted",
			IsAdHocSigned:   true,
		},
		startErr: errors.New("ScreenCaptureKit declined permission"),
	}
	mgr := recorder.NewManager(dir, eng, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	shell := newMockRecorderShell()
	shell.callHandler = func(method string, _ any) (any, error) {
		if method == "recorder.checkPermissions" {
			return electronPermissionResponse{
				Screen:     "granted",
				Microphone: "granted",
				Platform:   "darwin",
			}, nil
		}
		return nil, nil
	}

	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)
	AttachRecorderShell(svc, shell)

	_, err = svc.StartRecording(ctx, recorder.StartOptions{Title: "Permission Test"})
	if err == nil {
		t.Fatal("expected StartRecording error when Screen Recording permission requires relaunch")
	}
	var domainErr *model.Error
	if !errors.As(err, &domainErr) {
		t.Fatalf("expected *model.Error so RPC never falls back to 'workspace operation failed', got %T: %v", err, err)
	}
	if domainErr.Code != model.ErrUnavailable {
		t.Fatalf("expected ErrUnavailable, got %q", domainErr.Code)
	}
	if domainErr.Message == "workspace operation failed" || !strings.Contains(domainErr.Message, "Screen Recording permission") {
		t.Fatalf("expected clean Screen Recording permission message, got %q", domainErr.Message)
	}

	// Case 2: Raw permission error without Electron shell still returns clean *model.Error.
	eng2 := &stubRecorderEngine{
		startErr: errors.New("Screen Recording permission is required. Enable Edzet in System Settings, then quit and relaunch Edzet."),
	}
	mgr2 := recorder.NewManager(t.TempDir(), eng2, nil)
	t.Cleanup(func() { _ = mgr2.Close() })
	svc2 := NewRecorderService(NewTestCoreGate(), mgr2, pm, nil, nil)

	_, err2 := svc2.StartRecording(ctx, recorder.StartOptions{Title: "Permission Test 2"})
	var domainErr2 *model.Error
	if !errors.As(err2, &domainErr2) {
		t.Fatalf("expected *model.Error without shell, got %T: %v", err2, err2)
	}
	if domainErr2.Message == "workspace operation failed" || !strings.Contains(domainErr2.Message, "Screen Recording") {
		t.Fatalf("expected readable Screen Recording error, got %q", domainErr2.Message)
	}

	// Case 3: Path-containing internal failure never leaks filesystem path.
	eng3 := &stubRecorderEngine{
		startErr: errors.New("open /Users/secret/raw.mov: permission denied"),
	}
	mgr3 := recorder.NewManager(t.TempDir(), eng3, nil)
	t.Cleanup(func() { _ = mgr3.Close() })
	svc3 := NewRecorderService(NewTestCoreGate(), mgr3, pm, nil, nil)
	_, err3 := svc3.StartRecording(ctx, recorder.StartOptions{Title: "Path Leak Test"})
	var domainErr3 *model.Error
	if !errors.As(err3, &domainErr3) || strings.Contains(domainErr3.Message, "/Users/secret") {
		t.Fatalf("expected sanitized *model.Error without raw path, got %v", err3)
	}
}

func TestRecorderServiceHideFloatingHUDAndAIRunMarkers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	var states []recorder.RecorderState
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, func(st recorder.RecorderState) {
		states = append(states, st)
	})

	if _, err := svc.StartRecording(ctx, recorder.StartOptions{
		Title:           "Frameless Demo",
		HideFloatingHUD: true,
	}); err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if st, err := svc.GetState(ctx); err != nil || !st.HideFloatingHUD {
		t.Fatalf("expected HideFloatingHUD=true while recording, got (%+v, %v)", st, err)
	}

	// Simulate a live AI chat turn with streaming thinking, tool call, commentary reset, streaming text, and terminal status.
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "status", Status: "running", RunID: "turn_1"})
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "thinking", Text: "Step 1", RunID: "turn_1"})
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "thinking", Text: "Step 2", RunID: "turn_1"}) // deduplicated
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "mcp", ToolName: "edzet_edit_document", Status: "Running", RunID: "turn_1"})
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "thinking", Text: "Summarizing", RunID: "turn_1"})
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "response", Text: "", RunID: "turn_1"}) // commentary reset, ignored
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "response", Text: "Done!", RunID: "turn_1"})
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "response", Text: "Done! Here is the file.", RunID: "turn_1"}) // deduplicated
	TapRecorderAIRunMarker(mgr, ai.Event{Kind: "status", Status: "done", RunID: "turn_1"})

	detail, err := svc.StopRecording(ctx)
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if st, err := svc.GetState(ctx); err != nil || st.HideFloatingHUD {
		t.Fatalf("expected HideFloatingHUD=false after stop, got (%+v, %v)", st, err)
	}
	if len(states) == 0 || !states[0].HideFloatingHUD {
		t.Fatalf("expected initial onStateChange to report HideFloatingHUD=true, got %+v", states)
	}

	wantTypes := []string{
		"ai_start",
		"ai_thinking_start",
		"ai_thinking_end",
		"ai_thinking_start",
		"ai_response",
		"ai_done",
	}
	gotTypes := make([]string, 0, len(detail.Markers))
	for _, m := range detail.Markers {
		gotTypes = append(gotTypes, m.Type)
	}
	if !reflect.DeepEqual(gotTypes, wantTypes) {
		t.Fatalf("marker sequence = %v, want %v", gotTypes, wantTypes)
	}
}

func TestReconcileElectronPermissionsPreservesNativeHint(t *testing.T) {
	t.Parallel()
	native := recorder.PermissionStatus{
		Granted:         false,
		ScreenRecording: "denied",
		Microphone:      "granted",
		IsAdHocSigned:   false,
		Hint:            "SCShareableContent failed: The user declined TCCs for application, window, display capture",
	}
	shellResp := electronPermissionResponse{
		Screen:     "granted",
		Microphone: "granted",
		Platform:   "darwin",
	}
	got := reconcileElectronPermissions(native, shellResp)
	if got.Granted || !got.NeedsRelaunch {
		t.Fatalf("expected Granted=false NeedsRelaunch=true, got %+v", got)
	}
	if got.NativeHint != native.Hint {
		t.Fatalf("NativeHint = %q, want %q", got.NativeHint, native.Hint)
	}
	if !strings.Contains(got.Hint, native.Hint) {
		t.Fatalf("Hint = %q, expected it to preserve native hint %q", got.Hint, native.Hint)
	}
}

func TestRecorderServiceStartExportProfileAndIncludeAudio(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	eng := &stubRecorderEngine{exportDone: make(chan recorder.EngineExportRequest, 1)}
	mgr := recorder.NewManager(dir, eng, nil)
	t.Cleanup(func() { _ = mgr.Close() })
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Profile Demo", FPS: 60})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if _, err := svc.StopRecording(ctx); err != nil {
		t.Fatalf("StopRecording: %v", err)
	}

	// Invalid exportProfile is rejected cleanly with ErrValidation.
	if _, err := svc.StartExport(ctx, recorder.ExportRequest{
		TakeID:        summary.TakeID,
		OutputPath:    filepath.Join(dir, "bad.mp4"),
		ExportProfile: "invalid_profile",
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("invalid exportProfile = %v, want ErrValidation", err)
	}

	// Valid exportProfile="web" and includeAudio=false propagate cleanly.
	includeAudio := false
	outPath := filepath.Join(dir, "web.mp4")
	job, err := svc.StartExport(ctx, recorder.ExportRequest{
		TakeID:        summary.TakeID,
		OutputPath:    outPath,
		ExportProfile: "web",
		Codec:         "h264",
		IncludeAudio:  &includeAudio,
	})
	if err != nil || job.JobID == "" {
		t.Fatalf("StartExport(web) = (%+v, %v)", job, err)
	}

	select {
	case req := <-eng.exportDone:
		if req.Plan.FPS != 30 {
			t.Fatalf("web profile FPS = %d, want 30", req.Plan.FPS)
		}
		if req.Quality != "balanced" {
			t.Fatalf("web profile Quality = %q, want balanced", req.Quality)
		}
		if req.IncludeAudio == nil || *req.IncludeAudio {
			t.Fatalf("expected IncludeAudio=false, got %v", req.IncludeAudio)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for export to reach engine")
	}
}

func TestRecorderServiceExtractFrameConfinement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Frame Confinement"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if _, err := svc.StopRecording(ctx); err != nil {
		t.Fatalf("StopRecording: %v", err)
	}

	// Rejects missing source/takeId.
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExtractFrame(empty) = %v, want ErrValidation", err)
	}
	// Rejects path traversal in outputPath.
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{
		TakeID:     summary.TakeID,
		OutputPath: "../escape.png",
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExtractFrame(traversal) = %v, want ErrValidation", err)
	}
	// Rejects non-.png outputPath.
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{
		TakeID:     summary.TakeID,
		OutputPath: "frame.jpg",
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExtractFrame(non-png) = %v, want ErrValidation", err)
	}
	// Rejects outputPath outside recorder exports directory.
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{
		TakeID:     summary.TakeID,
		OutputPath: filepath.Join(dir, "outside.png"),
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExtractFrame(outside) = %v, want ErrValidation", err)
	}
	// Rejects unexported sourcePath outside exports dir.
	outsideMP4 := filepath.Join(dir, "other.mp4")
	if err := os.WriteFile(outsideMP4, []byte("fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExtractFrame(ctx, recorder.ExtractFrameRequest{
		SourcePath: outsideMP4,
		OutputPath: "ok.png",
	}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("ExtractFrame(unexported sourcePath) = %v, want ErrValidation", err)
	}
}

func TestRecorderServiceAutoTrimDemoPreset(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatal(err)
	}
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, nil, nil)

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Demo Preset"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if _, err := svc.StopRecording(ctx); err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	t0, t1, t2, t3 := int64(200), int64(1400), int64(1500), int64(2700)
	if err := svc.IngestMarkers(ctx, summary.TakeID, []recorder.MarkerInput{
		{TMs: &t0, Type: "typing_start", Zone: "chat"},
		{TMs: &t1, Type: "typing_end", Zone: "chat"},
		{TMs: &t2, Type: "ai_thinking_start", Zone: "chat", RunID: "r1"},
		{TMs: &t3, Type: "ai_done", Zone: "chat", RunID: "r1"},
	}); err != nil {
		t.Fatalf("IngestMarkers: %v", err)
	}

	cuts, err := svc.AutoTrim(ctx, summary.TakeID, recorder.AutoTrimOptions{Preset: recorder.AutoTrimPresetDemo})
	if err != nil {
		t.Fatalf("AutoTrim(demo): %v", err)
	}
	var sawTyping, sawThinking bool
	for _, seg := range cuts.Segments {
		if seg.Reason == recorder.CategoryTyping && seg.Action == recorder.ActionSpeed && seg.Speed == 3.0 {
			sawTyping = true
		}
		if seg.Reason == recorder.CategoryAIThinking && seg.Action == recorder.ActionSpeed && seg.Speed == 6.0 {
			sawThinking = true
		}
	}
	if !sawTyping || !sawThinking {
		t.Fatalf("expected demo preset typing 3.0x & ai_thinking 6.0x, got %+v", cuts.Segments)
	}
}
