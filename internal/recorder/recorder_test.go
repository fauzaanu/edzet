package recorder

import (
	"context"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStoreConfinementAndCRUD(t *testing.T) {
	store := NewStore(t.TempDir())

	// Path traversal and invalid IDs must be rejected.
	for _, bad := range []string{"", "..", "../escape", "a/b", "ab", "bad.id", "has space"} {
		if _, err := store.CreateTake(bad, TakeMeta{}); err == nil {
			t.Errorf("expected error for invalid takeID %q", bad)
		}
		if err := store.DeleteTake(bad); err == nil {
			t.Errorf("expected DeleteTake error for invalid takeID %q", bad)
		}
	}

	m1 := TakeMeta{
		TakeID:          "rec_20261230_010000_aaaa",
		Title:           "Older Take",
		CreatedAt:       "2026-12-30T01:00:00Z",
		Status:          TakeStatusReady,
		DurationMediaMs: 10000,
	}
	m2 := TakeMeta{
		TakeID:          "rec_20261230_020000_bbbb",
		Title:           "Newer Take",
		CreatedAt:       "2026-12-30T02:00:00Z",
		Status:          TakeStatusReady,
		DurationMediaMs: 20000,
	}
	if _, err := store.CreateTake(m1.TakeID, m1); err != nil {
		t.Fatalf("CreateTake m1: %v", err)
	}
	if _, err := store.CreateTake(m2.TakeID, m2); err != nil {
		t.Fatalf("CreateTake m2: %v", err)
	}

	list, err := store.ListTakes()
	if err != nil {
		t.Fatalf("ListTakes: %v", err)
	}
	if len(list) != 2 || list[0].TakeID != m2.TakeID || list[1].TakeID != m1.TakeID {
		t.Fatalf("expected newest-first order, got %+v", list)
	}

	if err := store.AppendMarkers(m1.TakeID, []Marker{
		{Seq: 1, TMs: 500, Src: "fe", Type: "click", Zone: "workspace"},
		{Seq: 2, TMs: 1200, Src: "go", Type: "ai_start", Zone: "chat"},
	}); err != nil {
		t.Fatalf("AppendMarkers: %v", err)
	}
	loadedMarkers, err := store.LoadMarkers(m1.TakeID)
	if err != nil || len(loadedMarkers) != 2 || loadedMarkers[1].Type != "ai_start" {
		t.Fatalf("LoadMarkers: %+v, %v", loadedMarkers, err)
	}

	if err := store.DeleteTake(m1.TakeID); err != nil {
		t.Fatalf("DeleteTake: %v", err)
	}
	list, err = store.ListTakes()
	if err != nil || len(list) != 1 || list[0].TakeID != m2.TakeID {
		t.Fatalf("ListTakes after delete: %+v, %v", list, err)
	}
}

func TestEDLValidationCompilationAndEvalCamera(t *testing.T) {
	w, h, err := OutputDimensions(Aspect9x16)
	if err != nil || w != 1080 || h != 1920 {
		t.Fatalf("OutputDimensions(9:16) = %dx%d, %v", w, h, err)
	}
	if _, _, err := OutputDimensions("21:9"); err == nil {
		t.Fatal("expected error for unsupported aspect ratio")
	}

	cuts := CutsSpec{
		TakeID: "rec_20261230_010000_edl1",
		Canvas: CanvasSpec{
			AspectRatio:    Aspect16x9,
			PaddingPct:     0.5,  // clamped to 0.25
			CornerRadiusPx: 120,  // clamped to 64
			Shadow:         ShadowElevated,
		},
		Audio: AudioMixSpec{
			DesktopVolume:  3.0, // clamped to 2.0
			MicVolume:      1.0,
			MuteAboveSpeed: 2.0,
		},
		Segments: []CutSegment{
			{ID: "s2", SrcStartMs: 2000, SrcEndMs: 6000, Action: ActionCut, Speed: 1.0},
			{ID: "s3", SrcStartMs: 6000, SrcEndMs: 12000, Action: ActionSpeed, Speed: 4.0},
		},
	}

	norm, err := ValidateAndNormalizeCuts(cuts, 15000)
	if err != nil {
		t.Fatalf("ValidateAndNormalizeCuts: %v", err)
	}
	if norm.Canvas.PaddingPct != 0.25 || norm.Canvas.CornerRadiusPx != 64 || norm.Audio.DesktopVolume != 2.0 {
		t.Fatalf("clamping failed: %+v %+v", norm.Canvas, norm.Audio)
	}
	// Gaps [0, 2000] and [12000, 15000] should be filled as keep.
	if len(norm.Segments) != 4 || norm.Segments[0].SrcStartMs != 0 || norm.Segments[0].SrcEndMs != 2000 ||
		norm.Segments[3].SrcStartMs != 12000 || norm.Segments[3].SrcEndMs != 15000 {
		t.Fatalf("unexpected normalized segments: %+v", norm.Segments)
	}

	meta := TakeMeta{
		TakeID:          cuts.TakeID,
		DurationMediaMs: 15000,
		Capture:         CaptureMeta{FPS: 60},
	}
	edl, err := CompileEDL(cuts, meta, "", 0)
	if err != nil {
		t.Fatalf("CompileEDL: %v", err)
	}
	// Kept segments: [0,2000] (2000ms), [6000,12000]@4x (1500ms), [12000,15000] (3000ms) -> 6500ms total.
	if edl.TotalOutMs != 6500 || len(edl.Segments) != 3 {
		t.Fatalf("unexpected compiled EDL: %+v", edl)
	}
	if !edl.Segments[1].MuteAudio || edl.Segments[0].MuteAudio {
		t.Fatalf("expected 4x segment muted and 1x unmuted: %+v", edl.Segments)
	}
	if edl.Segments[0].CrossfadeInMs != 0 || edl.Segments[0].CrossfadeOutMs != 25 ||
		edl.Segments[1].CrossfadeInMs != 25 || edl.Segments[1].CrossfadeOutMs != 25 ||
		edl.Segments[2].CrossfadeInMs != 25 || edl.Segments[2].CrossfadeOutMs != 0 {
		t.Fatalf("unexpected crossfades: %+v", edl.Segments)
	}

	// EvalCamera ease-in-out and edge clamping.
	kfs := []CameraKeyframe{
		{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 500},
		{SrcTimeMs: 1000, Zoom: 2.0, CX: 0.99, CY: 0.01, EaseMs: 500},
	}
	zMid, cxMid, _ := EvalCamera(kfs, 1250)
	if math.Abs(zMid-1.5) > 0.05 || cxMid <= 0.5 {
		t.Fatalf("unexpected midpoint camera: zoom=%v cx=%v", zMid, cxMid)
	}
	zEnd, cxEnd, cyEnd := EvalCamera(kfs, 1600)
	// At zoom=2.0, half=0.25 so cx clamped to 0.75, cy clamped to 0.25.
	if math.Abs(zEnd-2.0) > 1e-6 || math.Abs(cxEnd-0.75) > 1e-6 || math.Abs(cyEnd-0.25) > 1e-6 {
		t.Fatalf("expected clamped camera (2.0, 0.75, 0.25), got (%v, %v, %v)", zEnd, cxEnd, cyEnd)
	}
}

func TestAutoTrimAndCameraHysteresis(t *testing.T) {
	meta := TakeMeta{
		TakeID:          "rec_20261230_010000_auto",
		DurationMediaMs: 20000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 500, Type: "typing_start", Zone: "chat"},
		{Seq: 2, TMs: 4500, Type: "typing_end", Zone: "chat"},
		{Seq: 3, TMs: 5000, Type: "ai_thinking_start", Zone: "chat"},
		{Seq: 4, TMs: 9000, Type: "ai_thinking_end", Zone: "chat"},
		// Idle gap 9000..15000 (6000 ms) should be cut with balanced preset.
		{Seq: 5, TMs: 15000, Type: "manual_marker", Zone: "workspace", Label: "Important"},
		{Seq: 6, TMs: 15500, Type: "click", Zone: "sidebar"}, // within 2000 ms dwell of 15000
		{Seq: 7, TMs: 18500, Type: "click", Zone: "sidebar"}, // outside 2000 ms dwell
	}

	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	base.Canvas.AspectRatio = Aspect9x16
	base.Canvas.VerticalFraming = FramingAutoFollow

	trimmed := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "balanced", RegenerateCamera: true})
	hasTypingSpeed := false
	hasThinkingSpeed := false
	hasIdleCut := false
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionSpeed && seg.Reason == "typing" && seg.Speed == 4.0 {
			hasTypingSpeed = true
		}
		if seg.Action == ActionSpeed && seg.Reason == "ai_thinking" && seg.Speed == 6.0 {
			hasThinkingSpeed = true
		}
		if seg.Action == ActionCut && seg.Reason == "idle" {
			hasIdleCut = true
			// Must not cut manual_marker neighborhood [14500, 15500].
			if seg.SrcStartMs < 15500 && seg.SrcEndMs > 14500 {
				t.Fatalf("idle cut encroached on manual_marker: %+v", seg)
			}
		}
	}
	if !hasTypingSpeed || !hasThinkingSpeed || !hasIdleCut {
		t.Fatalf("missing expected autotrim segments: %+v", trimmed.Segments)
	}

	// Verify 9:16 camera dwell hysteresis (>= 2000 ms between pan transitions; 15500 click suppressed).
	for i := 2; i < len(trimmed.Camera); i++ {
		if trimmed.Camera[i].SrcTimeMs-trimmed.Camera[i-1].SrcTimeMs < 2000 {
			t.Fatalf("camera violated 2000ms dwell hysteresis: %+v", trimmed.Camera)
		}
	}
	for _, kf := range trimmed.Camera {
		if kf.SrcTimeMs == 15500 {
			t.Fatalf("expected 15500ms marker to be suppressed by 2000ms dwell hysteresis: %+v", trimmed.Camera)
		}
	}

	// Fit mode returns a single full-frame keyframe.
	fitCam := GenerateCamera(meta, markers, Aspect9x16, FramingFit)
	if len(fitCam) != 1 || fitCam[0].Zoom != 1.0 {
		t.Fatalf("expected single full-frame keyframe for fit mode, got %+v", fitCam)
	}
}

func TestMediaServerAuthAndRange(t *testing.T) {
	store := NewStore(t.TempDir())
	takeID := "rec_20261230_010000_srv1"
	if _, err := store.CreateTake(takeID, TakeMeta{TakeID: takeID, Status: TakeStatusReady}); err != nil {
		t.Fatalf("CreateTake: %v", err)
	}
	rawPath, _ := store.RawMovPath(takeID)
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	if err := os.WriteFile(rawPath, payload, 0o600); err != nil {
		t.Fatalf("write raw.mov: %v", err)
	}

	srv := NewMediaServer(store)
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Close()

	mediaURL, err := srv.URLForTake(takeID)
	if err != nil {
		t.Fatalf("URLForTake: %v", err)
	}
	if !strings.HasPrefix(mediaURL, "http://localhost:") {
		t.Fatalf("expected localhost URL, got %q", mediaURL)
	}

	// Missing cap token -> 403.
	noCapURL := strings.Split(mediaURL, "?")[0]
	resp, err := http.Get(noCapURL)
	if err != nil {
		t.Fatalf("GET without cap: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without cap, got %d", resp.StatusCode)
	}

	// Wrong HTTP method -> 405.
	reqPost, _ := http.NewRequest(http.MethodPost, mediaURL, nil)
	respPost, err := http.DefaultClient.Do(reqPost)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	respPost.Body.Close()
	if respPost.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST, got %d", respPost.StatusCode)
	}

	// Byte-range request -> 206 Partial Content.
	reqRange, _ := http.NewRequest(http.MethodGet, mediaURL, nil)
	reqRange.Header.Set("Range", "bytes=10-15")
	respRange, err := http.DefaultClient.Do(reqRange)
	if err != nil {
		t.Fatalf("Range GET: %v", err)
	}
	body, _ := io.ReadAll(respRange.Body)
	respRange.Body.Close()
	if respRange.StatusCode != http.StatusPartialContent || string(body) != "abcdef" {
		t.Fatalf("expected 206 'abcdef', got %d %q", respRange.StatusCode, string(body))
	}
}

type mockSession struct {
	mu       sync.Mutex
	paused   bool
	stopped  bool
	canceled bool
	stopRes  CaptureStopResult
}

func (s *mockSession) Pause() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = true
	return nil
}

func (s *mockSession) Resume() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = false
	return nil
}

func (s *mockSession) Stop() (CaptureStopResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	return s.stopRes, nil
}

func (s *mockSession) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canceled = true
	return nil
}

type mockEngine struct {
	mu          sync.Mutex
	lastCfg     CaptureConfig
	lastCB      CaptureCallbacks
	sess        *mockSession
	exportBlock chan struct{}
}

func (e *mockEngine) Capabilities() Capabilities {
	return Capabilities{Supported: true, Platform: "test", SupportsDesktopAudio: true, SupportsMicrophone: true}
}

func (e *mockEngine) CheckPermissions(ctx context.Context) (PermissionStatus, error) {
	return PermissionStatus{Granted: true, ScreenRecording: "granted", Microphone: "granted"}, nil
}

func (e *mockEngine) OpenScreenRecordingSettings() error { return nil }
func (e *mockEngine) SetWindowProvider(fn func() uintptr) {}

func (e *mockEngine) StartCapture(ctx context.Context, cfg CaptureConfig, cb CaptureCallbacks) (CaptureSession, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastCfg = cfg
	e.lastCB = cb
	if e.sess == nil {
		e.sess = &mockSession{
			stopRes: CaptureStopResult{
				DurationMediaMs: 5000,
				Width:           2880,
				Height:          1800,
				ScaleFactor:     2.0,
				RawBytes:        1024,
			},
		}
	}
	return e.sess, nil
}

func (e *mockEngine) ExportTake(ctx context.Context, req EngineExportRequest, onProgress func(float64)) (EngineExportResult, error) {
	if onProgress != nil {
		onProgress(0.25)
	}
	if e.exportBlock != nil {
		select {
		case <-ctx.Done():
			return EngineExportResult{}, ctx.Err()
		case <-e.exportBlock:
		}
	}
	return EngineExportResult{
		OutputPath: req.OutputPath,
		DurationMs: req.Plan.TotalOutMs,
		Width:      req.Plan.OutWidth,
		Height:     req.Plan.OutHeight,
	}, nil
}

func TestManagerLifecycleMarkerRebasingAndExportCancel(t *testing.T) {
	eng := &mockEngine{exportBlock: make(chan struct{})}
	var eventsMu sync.Mutex
	var events []string
	var lastExportStatus string
	exportDone := make(chan string, 4)

	mgr := NewManager(t.TempDir(), eng, func(name string, payload any) {
		eventsMu.Lock()
		events = append(events, name)
		if name == EventExportProgress {
			if ev, ok := payload.(ExportJob); ok && (ev.Status == ExportStatusDone || ev.Status == ExportStatusCancelled || ev.Status == ExportStatusFailed) {
				lastExportStatus = ev.Status
				select {
				case exportDone <- ev.Status:
				default:
				}
			}
		}
		eventsMu.Unlock()
	})
	if err := mgr.StartMediaServer(); err != nil {
		t.Fatalf("StartMediaServer: %v", err)
	}
	defer mgr.Close()

	// Fast-path no-op when idle.
	mgr.RecordGoMarker(MarkerInput{Type: "ai_start"})
	if mgr.IsRecording() {
		t.Fatal("expected IsRecording == false while idle")
	}

	summary, err := mgr.StartRecording(context.Background(), StartOptions{
		Title:        "Demo Take",
		FPS:          60,
		DesktopAudio: true,
		Microphone:   true,
	})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if !mgr.IsRecording() {
		t.Fatal("expected IsRecording == true")
	}

	// Send a marker BEFORE Frame 0 arrives; it should be buffered and rebased once OnFrame0 fires.
	t0 := int64(100_000_000_000)
	if err := mgr.IngestMarkers(summary.TakeID, []MarkerInput{
		{HostTimeNs: t0 + int64(350*time.Millisecond), Src: "fe", Type: "click", Zone: "workspace"},
	}); err != nil {
		t.Fatalf("IngestMarkers pre-frame0: %v", err)
	}

	// Trigger Frame 0.
	eng.mu.Lock()
	cb := eng.lastCB
	eng.mu.Unlock()
	cb.OnFrame0(t0, 2880, 1800, 2.0)

	// Pause and resume.
	if st, err := mgr.PauseRecording(); err != nil || st.State != StatePaused {
		t.Fatalf("PauseRecording: %+v, %v", st, err)
	}
	if st, err := mgr.ResumeRecording(); err != nil || st.State != StateRecording {
		t.Fatalf("ResumeRecording: %+v, %v", st, err)
	}

	// Stop recording.
	detail, err := mgr.StopRecording()
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if mgr.IsRecording() {
		t.Fatal("expected IsRecording == false after stop")
	}
	if len(detail.Markers) != 1 || detail.Markers[0].TMs != 350 {
		t.Fatalf("expected rebased pre-frame0 marker at 350ms, got %+v", detail.Markers)
	}
	if detail.PreviewURL == "" {
		t.Fatal("expected PreviewURL to be populated")
	}

	// Start export and cancel it.
	outPath := filepath.Join(t.TempDir(), "demo.mp4")
	job, err := mgr.StartExport(context.Background(), ExportRequest{
		TakeID:     summary.TakeID,
		OutputPath: outPath,
	})
	if err != nil {
		t.Fatalf("StartExport: %v", err)
	}
	if err := mgr.CancelExport(job.JobID); err != nil {
		t.Fatalf("CancelExport: %v", err)
	}
	select {
	case st := <-exportDone:
		if st != ExportStatusCancelled {
			t.Fatalf("expected cancelled export status, got %q", st)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for cancelled export event (last=%q)", lastExportStatus)
	}
}
