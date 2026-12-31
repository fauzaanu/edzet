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
	t.Parallel()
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
	t.Parallel()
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

	// EvalCamera ease-in-out and [0, 1] coordinate clamping.
	kfs := []CameraKeyframe{
		{SrcTimeMs: 0, Zoom: 1.0, CX: 0.5, CY: 0.5, EaseMs: 500},
		{SrcTimeMs: 1000, Zoom: 2.0, CX: 0.99, CY: 0.01, EaseMs: 500},
		{SrcTimeMs: 2000, Zoom: 1.0, CX: 1.5, CY: -0.2, EaseMs: 0},
	}
	zMid, cxMid, _ := EvalCamera(kfs, 1250)
	if math.Abs(zMid-1.5) > 0.05 || cxMid <= 0.5 {
		t.Fatalf("unexpected midpoint camera: zoom=%v cx=%v", zMid, cxMid)
	}
	zEnd, cxEnd, cyEnd := EvalCamera(kfs, 1600)
	if math.Abs(zEnd-2.0) > 1e-6 || math.Abs(cxEnd-0.99) > 1e-6 || math.Abs(cyEnd-0.01) > 1e-6 {
		t.Fatalf("expected camera (2.0, 0.99, 0.01), got (%v, %v, %v)", zEnd, cxEnd, cyEnd)
	}
	zClamped, cxClamped, cyClamped := EvalCamera(kfs, 2100)
	if math.Abs(zClamped-1.0) > 1e-6 || math.Abs(cxClamped-1.0) > 1e-6 || math.Abs(cyClamped-0.0) > 1e-6 {
		t.Fatalf("expected [0,1] clamped camera (1.0, 1.0, 0.0), got (%v, %v, %v)", zClamped, cxClamped, cyClamped)
	}
}

func TestAutoTrimAndCameraHysteresis(t *testing.T) {
	t.Parallel()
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
		if seg.Action == ActionSpeed && seg.Reason == "typing" && seg.Speed == 3.0 {
			hasTypingSpeed = true
		}
		if seg.Action == ActionSpeed && seg.Reason == "ai_thinking" && seg.Speed == 5.0 {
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

	// Verify 9:16 camera minimum spacing (>= 160 ms) and continuous ease capping.
	for i := 1; i < len(trimmed.Camera); i++ {
		gap := trimmed.Camera[i].SrcTimeMs - trimmed.Camera[i-1].SrcTimeMs
		if gap < cameraMinSpacingMs {
			t.Fatalf("camera violated %dms minimum spacing: %+v", cameraMinSpacingMs, trimmed.Camera)
		}
		if trimmed.Camera[i-1].EaseMs > gap {
			t.Fatalf("camera easeMs (%d) exceeded gap (%d): %+v", trimmed.Camera[i-1].EaseMs, gap, trimmed.Camera)
		}
	}

	// Fit mode returns a single full-frame keyframe.
	fitCam := GenerateCamera(meta, markers, Aspect9x16, FramingFit)
	if len(fitCam) != 1 || fitCam[0].Zoom != 1.0 {
		t.Fatalf("expected single full-frame keyframe for fit mode, got %+v", fitCam)
	}
}

func ptrFloat(v float64) *float64 { return &v }

func TestCameraCursorAutoFollowPanAndClickPunchIn(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261230_010000_pan",
		DurationMediaMs: 8000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}

	// Continuous cursor sweep from x=0.08 -> 0.50 -> 0.92, with a click punch-in at 2000ms
	// and continued cursor movement past the 1600ms punch hold.
	markers := []Marker{
		{Seq: 1, TMs: 100, Type: "cursor", X: ptrFloat(0.08), Y: ptrFloat(0.50)},
		{Seq: 2, TMs: 300, Type: "cursor", X: ptrFloat(0.08), Y: ptrFloat(0.50)},
		{Seq: 3, TMs: 600, Type: "cursor", X: ptrFloat(0.25), Y: ptrFloat(0.50)},
		{Seq: 4, TMs: 900, Type: "cursor", X: ptrFloat(0.40), Y: ptrFloat(0.50)},
		{Seq: 5, TMs: 1200, Type: "cursor", X: ptrFloat(0.50), Y: ptrFloat(0.50)},
		{Seq: 6, TMs: 1500, Type: "cursor", X: ptrFloat(0.50), Y: ptrFloat(0.50)},
		{Seq: 7, TMs: 2000, Type: "click", X: ptrFloat(0.50), Y: ptrFloat(0.50)},
		{Seq: 8, TMs: 3800, Type: "cursor", X: ptrFloat(0.75), Y: ptrFloat(0.50)},
		{Seq: 9, TMs: 4100, Type: "cursor", X: ptrFloat(0.88), Y: ptrFloat(0.50)},
		{Seq: 10, TMs: 4400, Type: "cursor", X: ptrFloat(0.92), Y: ptrFloat(0.50)},
		{Seq: 11, TMs: 4700, Type: "cursor", X: ptrFloat(0.92), Y: ptrFloat(0.50)},
		{Seq: 12, TMs: 5000, Type: "cursor", X: ptrFloat(0.92), Y: ptrFloat(0.50)},
	}

	kfs := GenerateCamera(meta, markers, Aspect9x16, FramingAutoFollow)
	if len(kfs) < 4 {
		t.Fatalf("expected smooth multi-keyframe camera path, got %d keyframes: %+v", len(kfs), kfs)
	}

	// Anchored at t=0 near the left edge (~0.15-0.17) with base zoom ~1.05.
	if kfs[0].SrcTimeMs != 0 || math.Abs(kfs[0].Zoom-1.05) > 0.01 || kfs[0].CX > 0.18 {
		t.Fatalf("expected t=0 anchored near left edge at zoom 1.05, got %+v", kfs[0])
	}

	// Verify punch-in on click (~1.28) and ease back to ~1.05 afterwards,
	// and final keyframe reaches right edge (~0.83-0.86).
	sawPunch := false
	for _, kf := range kfs {
		if kf.SrcTimeMs == 2000 && math.Abs(kf.Zoom-1.28) < 0.01 {
			sawPunch = true
		}
	}
	if !sawPunch {
		t.Fatalf("expected click punch-in to zoom ~1.28 at 2000ms, got %+v", kfs)
	}

	last := kfs[len(kfs)-1]
	if math.Abs(last.Zoom-1.05) > 0.01 || last.CX < 0.80 {
		t.Fatalf("expected final keyframe near right edge (>=0.80) at zoom ~1.05, got %+v", last)
	}
}

func TestCameraClickPrefersExactXYOverRect(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261230_010000_xy",
		DurationMediaMs: 5000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}

	// Click has BOTH a giant Rect (center 0.5, 0.5) and exact X=0.84, Y=0.35.
	markers := []Marker{
		{
			Seq:  1,
			TMs:  500,
			Type: "click",
			Zone: "workspace",
			Rect: []float64{0.0, 0.0, 1.0, 1.0},
			X:    ptrFloat(0.84),
			Y:    ptrFloat(0.35),
		},
	}

	kfs := GenerateCamera(meta, markers, Aspect9x16, FramingAutoFollow)
	if len(kfs) == 0 {
		t.Fatal("expected non-empty keyframes")
	}
	// Should anchor and follow X=0.84 (well to the right of 0.50).
	if kfs[0].CX < 0.75 {
		t.Fatalf("expected click with X=0.84 and giant Rect to follow X, got CX=%v (kfs=%+v)", kfs[0].CX, kfs)
	}
}

func TestAutoTrimIgnoresCursorMarkersForIdle(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261230_010000_idle_cursor",
		DurationMediaMs: 10000,
	}
	// Only cursor markers between 1000ms and 8000ms (7000ms idle span).
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "click", X: ptrFloat(0.2), Y: ptrFloat(0.5)},
		{Seq: 2, TMs: 2500, Type: "cursor", X: ptrFloat(0.3), Y: ptrFloat(0.5)},
		{Seq: 3, TMs: 4000, Type: "cursor", X: ptrFloat(0.4), Y: ptrFloat(0.5)},
		{Seq: 4, TMs: 5500, Type: "cursor", X: ptrFloat(0.5), Y: ptrFloat(0.5)},
		{Seq: 5, TMs: 7000, Type: "cursor", X: ptrFloat(0.6), Y: ptrFloat(0.5)},
		{Seq: 6, TMs: 8000, Type: "click", X: ptrFloat(0.7), Y: ptrFloat(0.5)},
	}

	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	trimmed := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "balanced"})

	hasIdleCut := false
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionCut && seg.Reason == "idle" && seg.SrcStartMs >= 1000 && seg.SrcEndMs <= 8000 {
			hasIdleCut = true
			break
		}
	}
	if !hasIdleCut {
		t.Fatalf("expected AutoTrim to cut idle span despite cursor markers, got segments: %+v", trimmed.Segments)
	}
}

func TestMediaServerAuthAndRange(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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

type stressSession struct {
	mu       sync.Mutex
	onStop   func() (CaptureStopResult, error)
	canceled bool
	cancelCh chan struct{}
}

func (s *stressSession) Pause() error  { return nil }
func (s *stressSession) Resume() error { return nil }
func (s *stressSession) Stop() (CaptureStopResult, error) {
	if s.onStop != nil {
		return s.onStop()
	}
	return CaptureStopResult{DurationMediaMs: 1200, Width: 1920, Height: 1080, ScaleFactor: 2.0}, nil
}
func (s *stressSession) Cancel() error {
	s.mu.Lock()
	already := s.canceled
	s.canceled = true
	ch := s.cancelCh
	s.mu.Unlock()
	if !already && ch != nil {
		close(ch)
	}
	return nil
}

type stressEngine struct {
	mu           sync.Mutex
	startCapture func(ctx context.Context, cfg CaptureConfig, cb CaptureCallbacks) (CaptureSession, error)
}

func (e *stressEngine) Capabilities() Capabilities {
	return Capabilities{Supported: true, Platform: "test", SupportsDesktopAudio: true, SupportsMicrophone: true}
}
func (e *stressEngine) CheckPermissions(context.Context) (PermissionStatus, error) {
	return PermissionStatus{Granted: true, ScreenRecording: "granted", Microphone: "granted"}, nil
}
func (e *stressEngine) OpenScreenRecordingSettings() error { return nil }
func (e *stressEngine) SetWindowProvider(func() uintptr)   {}
func (e *stressEngine) StartCapture(ctx context.Context, cfg CaptureConfig, cb CaptureCallbacks) (CaptureSession, error) {
	return e.startCapture(ctx, cfg, cb)
}
func (e *stressEngine) ExportTake(context.Context, EngineExportRequest, func(float64)) (EngineExportResult, error) {
	return EngineExportResult{}, nil
}

func TestManagerStopRecordingUnderHeavyConcurrentMarkersAndLateError(t *testing.T) {
	t.Parallel()
	var capturedCB CaptureCallbacks
	eng := &stressEngine{}
	eng.startCapture = func(_ context.Context, cfg CaptureConfig, cb CaptureCallbacks) (CaptureSession, error) {
		capturedCB = cb
		_ = os.WriteFile(cfg.OutputMovPath, []byte("fake-mov-data"), 0o600)
		return &stressSession{
			onStop: func() (CaptureStopResult, error) {
				// Simulate a late SCStream error & warning racing while Stop() is finalizing.
				if capturedCB.OnWarning != nil {
					capturedCB.OnWarning("late audio warning")
				}
				if capturedCB.OnError != nil {
					capturedCB.OnError(io.ErrUnexpectedEOF)
				}
				time.Sleep(40 * time.Millisecond)
				return CaptureStopResult{
					DurationMediaMs: 2500,
					Width:           1920,
					Height:          1080,
					ScaleFactor:     2.0,
					T0HostNs:        HostClockNowNs() - int64(2500*time.Millisecond),
					RawBytes:        13,
				}, nil
			},
		}, nil
	}

	var sawFinalizing sync.WaitGroup
	sawFinalizing.Add(1)
	var finalizeOnce sync.Once
	var recordingDuringFinalize bool
	var mgr *Manager
	mgr = NewManager(t.TempDir(), eng, func(name string, payload any) {
		if name == EventState {
			if st, ok := payload.(RecorderState); ok && st.State == StateFinalizing {
				finalizeOnce.Do(func() {
					recordingDuringFinalize = mgr.IsRecording()
					sawFinalizing.Done()
				})
			}
		}
	})
	defer mgr.Close()

	summary, err := mgr.StartRecording(context.Background(), StartOptions{Title: "Agent Storm", FPS: 60})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	capturedCB.OnFrame0(HostClockNowNs()-int64(time.Second), 1920, 1080, 2.0)

	// Hammer RecordGoMarker, IngestMarkers, and State concurrently like active AI agents.
	stopLoad := make(chan struct{})
	var loadWG sync.WaitGroup
	for g := range 10 {
		loadWG.Add(1)
		go func(id int) {
			defer loadWG.Done()
			for i := 0; ; i++ {
				select {
				case <-stopLoad:
					return
				default:
				}
				mgr.RecordGoMarker(MarkerInput{
					Src:   "go",
					Type:  "tool_start",
					Zone:  "workspace",
					RunID: "run_agent",
					Tool:  "edit_document",
				})
				if i%3 == 0 {
					_ = mgr.IngestMarkers(summary.TakeID, []MarkerInput{
						{Src: "fe", Type: "click", Zone: "chat"},
					})
				}
				_ = mgr.State()
			}
		}(g)
	}

	time.Sleep(20 * time.Millisecond)

	stopDone := make(chan struct{})
	var detail TakeDetail
	var stopErr error
	go func() {
		detail, stopErr = mgr.StopRecording()
		close(stopDone)
	}()

	select {
	case <-stopDone:
	case <-time.After(5 * time.Second):
		close(stopLoad)
		t.Fatal("StopRecording deadlocked or hung under concurrent marker load")
	}
	close(stopLoad)
	loadWG.Wait()
	sawFinalizing.Wait()

	if stopErr != nil {
		t.Fatalf("StopRecording failed under concurrent load + late error: %v", stopErr)
	}
	if recordingDuringFinalize {
		t.Fatal("expected IsRecording() == false immediately upon entering StateFinalizing")
	}
	if mgr.IsRecording() {
		t.Fatal("expected IsRecording() == false after stop")
	}
	if st := mgr.State(); st.State != StateIdle {
		t.Fatalf("expected StateIdle after stop, got %+v", st)
	}
	if detail.Meta.TakeID != summary.TakeID || detail.Meta.Status != TakeStatusReady {
		t.Fatalf("unexpected finalized take: %+v", detail.Meta)
	}
	if len(detail.Markers) == 0 {
		t.Fatal("expected concurrent markers to be persisted cleanly")
	}
}

func TestManagerStopErrorAndOnErrorRecovery(t *testing.T) {
	t.Parallel()
	// 1. sess.Stop() returns an error (e.g. AVAssetWriter failed): manager must return to idle with warning.
	eng1 := &stressEngine{
		startCapture: func(_ context.Context, _ CaptureConfig, _ CaptureCallbacks) (CaptureSession, error) {
			return &stressSession{
				onStop: func() (CaptureStopResult, error) {
					return CaptureStopResult{}, io.ErrClosedPipe
				},
			}, nil
		},
	}
	mgr1 := NewManager(t.TempDir(), eng1, nil)
	defer mgr1.Close()

	summary1, err := mgr1.StartRecording(context.Background(), StartOptions{Title: "Writer Fail"})
	if err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if _, err := mgr1.StopRecording(); err == nil {
		t.Fatal("expected StopRecording error when native stop fails")
	}
	if mgr1.IsRecording() {
		t.Fatal("expected IsRecording == false after failed stop")
	}
	st := mgr1.State()
	if st.State != StateIdle || !strings.Contains(st.Warning, io.ErrClosedPipe.Error()) {
		t.Fatalf("expected idle state with error warning after failed stop, got %+v", st)
	}
	if meta, err := mgr1.store.LoadMeta(summary1.TakeID); err != nil || meta.Status != TakeStatusError {
		t.Fatalf("expected TakeStatusError persisted, got (%+v, %v)", meta, err)
	}

	// 2. Async OnError while recording must cancel the leaked session and reset to idle.
	cancelCh := make(chan struct{})
	var cb2 CaptureCallbacks
	eng2 := &stressEngine{
		startCapture: func(_ context.Context, _ CaptureConfig, cb CaptureCallbacks) (CaptureSession, error) {
			cb2 = cb
			return &stressSession{cancelCh: cancelCh}, nil
		},
	}
	mgr2 := NewManager(t.TempDir(), eng2, nil)
	defer mgr2.Close()

	if _, err := mgr2.StartRecording(context.Background(), StartOptions{Title: "Stream Died"}); err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	cb2.OnError(io.ErrUnexpectedEOF)
	select {
	case <-cancelCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected OnError to cancel underlying capture session")
	}
	if st := mgr2.State(); st.State != StateIdle || st.Warning == "" {
		t.Fatalf("expected idle state with warning after OnError, got %+v", st)
	}

	// 3. CancelRecording while StartCapture is still running must cancel the returned session.
	startEntered := make(chan struct{})
	releaseStart := make(chan struct{})
	lateCancelCh := make(chan struct{})
	eng3 := &stressEngine{
		startCapture: func(_ context.Context, _ CaptureConfig, _ CaptureCallbacks) (CaptureSession, error) {
			close(startEntered)
			<-releaseStart
			return &stressSession{cancelCh: lateCancelCh}, nil
		},
	}
	mgr3 := NewManager(t.TempDir(), eng3, nil)
	defer mgr3.Close()

	startErrCh := make(chan error, 1)
	go func() {
		_, err := mgr3.StartRecording(context.Background(), StartOptions{Title: "Cancel During Start"})
		startErrCh <- err
	}()
	<-startEntered
	if err := mgr3.CancelRecording(); err != nil {
		t.Fatalf("CancelRecording: %v", err)
	}
	close(releaseStart)
	if err := <-startErrCh; err == nil {
		t.Fatal("expected StartRecording to fail after concurrent CancelRecording")
	}
	select {
	case <-lateCancelCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected StartRecording to cancel late session after CancelRecording")
	}
	if st := mgr3.State(); st.State != StateIdle {
		t.Fatalf("expected StateIdle, got %+v", st)
	}
}
