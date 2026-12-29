package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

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
	session *stubRecorderSession
}

func (e *stubRecorderEngine) Capabilities() recorder.Capabilities {
	return recorder.Capabilities{Supported: true, Platform: "darwin", SupportsDesktopAudio: true, SupportsMicrophone: true}
}
func (e *stubRecorderEngine) CheckPermissions(context.Context) (recorder.PermissionStatus, error) {
	return recorder.PermissionStatus{Granted: true, ScreenRecording: "granted", Microphone: "granted"}, nil
}
func (e *stubRecorderEngine) OpenScreenRecordingSettings() error { return nil }
func (e *stubRecorderEngine) SetWindowProvider(func() uintptr)   {}
func (e *stubRecorderEngine) StartCapture(_ context.Context, cfg recorder.CaptureConfig, cb recorder.CaptureCallbacks) (recorder.CaptureSession, error) {
	_ = os.WriteFile(cfg.OutputMovPath, []byte("fake-mov"), 0o600)
	if cb.OnFrame0 != nil {
		cb.OnFrame0(1_000_000_000, 1920, 1080, 2.0)
	}
	e.session = &stubRecorderSession{}
	return e.session, nil
}
func (e *stubRecorderEngine) ExportTake(_ context.Context, req recorder.EngineExportRequest, onProgress func(float64)) (recorder.EngineExportResult, error) {
	if onProgress != nil {
		onProgress(1.0)
	}
	_ = os.WriteFile(req.OutputPath, []byte("fake-mp4"), 0o600)
	return recorder.EngineExportResult{OutputPath: req.OutputPath, DurationMs: 4200, Bytes: 8, Width: 1920, Height: 1080}, nil
}

func TestRecorderServiceRequiresCoreOnEveryMethod(t *testing.T) {
	gate, err := NewCoreGate()
	if err != nil {
		t.Fatal(err)
	}
	svc := NewRecorderService(gate, nil, nil, nil, nil)

	expectedMethods := []string{
		"GetCapabilities",
		"CheckPermissions",
		"OpenScreenRecordingSettings",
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
		"GenerateCamera",
		"StartExport",
		"CancelExport",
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
	ctx := context.Background()
	dir := t.TempDir()
	pm := plugins.NewManager(dir, nil)
	mgr := recorder.NewManager(dir, &stubRecorderEngine{}, nil)
	if err := mgr.StartMediaServer(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	var stateUpdates []string
	var dialogPicked string
	var revealed string
	svc := NewRecorderService(NewTestCoreGate(), mgr, pm, func(filename string, format export.FormatInfo) (string, error) {
		return dialogPicked, nil
	}, func(st recorder.RecorderState) {
		stateUpdates = append(stateUpdates, st.State)
	})
	svc.revealFn = func(path string) error {
		revealed = path
		return nil
	}

	// Recorder plugin is off by default: StartRecording must be rejected.
	if _, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "Demo"}); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable when recorder plugin is disabled, got %v", err)
	}

	// Enable recorder plugin.
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatalf("enable recorder plugin: %v", err)
	}

	summary, err := svc.StartRecording(ctx, recorder.StartOptions{Title: "My Demo"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if summary.TakeID == "" {
		t.Fatal("expected non-empty takeID")
	}

	if _, err := svc.PauseRecording(ctx); err != nil {
		t.Fatalf("PauseRecording: %v", err)
	}
	if _, err := svc.ResumeRecording(ctx); err != nil {
		t.Fatalf("ResumeRecording: %v", err)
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

	// Cancelled save dialog returns ExportStatusCancelled without error.
	dialogPicked = ""
	cancelledJob, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: summary.TakeID})
	if err != nil || cancelledJob.Status != recorder.ExportStatusCancelled {
		t.Fatalf("cancelled StartExport = (%+v, %v)", cancelledJob, err)
	}

	// Accepted save dialog starts export.
	dialogPicked = filepath.Join(dir, "out.mp4")
	job, err := svc.StartExport(ctx, recorder.ExportRequest{TakeID: summary.TakeID})
	if err != nil || job.JobID == "" || job.OutputPath != dialogPicked {
		t.Fatalf("StartExport = (%+v, %v)", job, err)
	}

	// RevealFile validates path and invokes mockable revealFn.
	sampleFile := filepath.Join(dir, "reveal.mp4")
	if err := os.WriteFile(sampleFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.RevealFile(ctx, sampleFile); err != nil || revealed != sampleFile {
		t.Fatalf("RevealFile = %v, revealed=%q", err, revealed)
	}
	if err := svc.RevealFile(ctx, ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty path, got %v", err)
	}

	if err := svc.DeleteTake(ctx, summary.TakeID); err != nil {
		t.Fatalf("DeleteTake: %v", err)
	}
	if len(stateUpdates) == 0 {
		t.Fatal("expected onStateChange callbacks")
	}
}
