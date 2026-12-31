package recorder

import (
	"context"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func boolPtr(b bool) *bool { return &b }

func TestAutoTrimLeakedUnclosedSpansStillCutIdle(t *testing.T) {
	t.Parallel()
	// Simulate a 60-second recording where typing_start at 1s NEVER gets typing_end,
	// and ai_thinking_start at 20s NEVER gets ai_thinking_end.
	// Previously these stretched to dur=60000 and silently blocked EVERY idle cut.
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_leak",
		DurationMediaMs: 60000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "typing_start", Zone: "chat"},
		// Unclosed typing_start! Dead silence from 4000ms to 20000ms (16 seconds).
		{Seq: 2, TMs: 20000, Type: "ai_thinking_start", Zone: "chat"},
		// Unclosed ai_thinking_start! Dead silence from 28000ms to 60000ms (32 seconds).
	}

	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	trimmed := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "balanced"})

	var cutMs int64
	var idleCuts int
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionCut && seg.Reason == "idle" {
			idleCuts++
			cutMs += seg.SrcEndMs - seg.SrcStartMs
		}
		if seg.Action == ActionSpeed && seg.SrcEndMs-seg.SrcStartMs > 10000 {
			t.Fatalf("leaked speed span stretched across dead silence: %+v", seg)
		}
	}
	if idleCuts < 2 {
		t.Fatalf("expected >= 2 idle cuts after unclosed typing/thinking spans, got %d (%+v)", idleCuts, trimmed.Segments)
	}
	if cutMs < 35000 {
		t.Fatalf("expected >= 35000ms of dead silence cut, got %dms (%+v)", cutMs, trimmed.Segments)
	}
}

func TestAutoTrimDoubleTypingStartClosesCleanly(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_dbl",
		DurationMediaMs: 20000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "typing_start", Zone: "chat"},
		// No typing_end before next typing_start at 12000ms (11s gap).
		{Seq: 2, TMs: 12000, Type: "typing_start", Zone: "chat"},
		{Seq: 3, TMs: 15000, Type: "typing_end", Zone: "chat"},
	}
	trimmed := AutoTrim(meta, markers, DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs), AutoTrimOptions{Preset: "balanced"})

	hasIdleBetween := false
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionCut && seg.Reason == "idle" && seg.SrcStartMs >= 4000 && seg.SrcEndMs <= 12000 {
			hasIdleBetween = true
		}
	}
	if !hasIdleBetween {
		t.Fatalf("expected idle cut between capped first typing_start and second typing_start, got %+v", trimmed.Segments)
	}
}

func TestAutoTrimGranularRulesAndPresets(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_rules",
		DurationMediaMs: 30000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "typing_start", Zone: "chat"},
		{Seq: 2, TMs: 4000, Type: "typing_end", Zone: "chat"},
		{Seq: 3, TMs: 5000, Type: "ai_thinking_start", Zone: "chat"},
		{Seq: 4, TMs: 9000, Type: "ai_thinking_end", Zone: "chat"},
		{Seq: 5, TMs: 10000, Type: "typing_start", Zone: "workspace"},
		{Seq: 6, TMs: 14000, Type: "typing_end", Zone: "workspace"},
		{Seq: 7, TMs: 16000, Type: "app_blur"},
		{Seq: 8, TMs: 22000, Type: "app_focus"},
		// Trailing idle gap 22000..30000 (8s).
	}
	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)

	// 1. Typing cut with endBufferMs=250 (keeps 250ms tail beat before typing_end) & scope="chat".
	chatCut := AutoTrim(meta, markers, base, AutoTrimOptions{
		Preset:     "balanced",
		Typing:     &AutoTrimRule{Action: ActionCut, MinMs: 800, EndBufferMs: 250, Scope: "chat"},
		AIThinking: &AutoTrimRule{Action: ActionCut, MinMs: 800, EndBufferMs: 200},
		Unfocused:  &AutoTrimRule{Action: ActionCut, MinMs: 1000, BufferMs: 200},
	})
	foundChatCut := false
	foundWorkspaceTypingEdit := false
	foundAICut := false
	foundUnfocusedCut := false
	for _, seg := range chatCut.Segments {
		if seg.Reason == "typing" && seg.Action == ActionCut && seg.SrcStartMs == 1100 && seg.SrcEndMs == 3750 {
			foundChatCut = true
		}
		if seg.Reason == "typing" && seg.Action != ActionKeep && seg.SrcStartMs >= 10000 && seg.SrcEndMs <= 14000 {
			foundWorkspaceTypingEdit = true
		}
		if seg.Reason == "ai_thinking" && seg.Action == ActionCut && seg.SrcStartMs == 5100 && seg.SrcEndMs == 8800 {
			foundAICut = true
		}
		if seg.Reason == "unfocused" && seg.Action == ActionCut && seg.SrcStartMs == 16200 && seg.SrcEndMs == 21800 {
			foundUnfocusedCut = true
		}
	}
	if !foundChatCut || foundWorkspaceTypingEdit || !foundAICut || !foundUnfocusedCut {
		t.Fatalf("unexpected granular rules output (chatCut=%v wsEdit=%v aiCut=%v unfocus=%v): %+v",
			foundChatCut, foundWorkspaceTypingEdit, foundAICut, foundUnfocusedCut, chatCut.Segments)
	}

	// 2. Typing cut with endBufferMs=0 hard-cuts right to typing_end (4000ms), scope="workspace" targets only workspace.
	wsHardCut := AutoTrim(meta, markers, base, AutoTrimOptions{
		Preset: "balanced",
		Typing: &AutoTrimRule{Action: ActionCut, MinMs: 800, EndBufferMs: 0, Scope: "workspace"},
	})
	foundWSHardCut := false
	foundChatEdit := false
	for _, seg := range wsHardCut.Segments {
		if seg.Reason == "typing" && seg.Action == ActionCut && seg.SrcStartMs == 10100 && seg.SrcEndMs == 14000 {
			foundWSHardCut = true
		}
		if seg.Reason == "typing" && seg.Action != ActionKeep && seg.SrcEndMs <= 4000 {
			foundChatEdit = true
		}
	}
	if !foundWSHardCut || foundChatEdit {
		t.Fatalf("expected workspace hard-cut [10100..14000] and no chat typing edit, got %+v", wsHardCut.Segments)
	}

	// 3. Typing keep + speed 2x check.
	keepTyping := AutoTrim(meta, markers, base, AutoTrimOptions{
		Preset: "balanced",
		Typing: &AutoTrimRule{Action: ActionKeep},
	})
	for _, seg := range keepTyping.Segments {
		if seg.Reason == "typing" && seg.Action != ActionKeep {
			t.Fatalf("expected no typing edits when Action=keep, got %+v", seg)
		}
	}

	// 4. Presets: punchy, tutorial, raw.
	punchy := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "punchy"})
	punchyHasTypingCut := false
	punchyHasAICut := false
	for _, seg := range punchy.Segments {
		if seg.Reason == "typing" && seg.Action == ActionCut {
			punchyHasTypingCut = true
		}
		if seg.Reason == "ai_thinking" && seg.Action == ActionCut {
			punchyHasAICut = true
		}
	}
	if !punchyHasTypingCut || !punchyHasAICut {
		t.Fatalf("expected punchy preset to cut typing & ai_thinking, got %+v", punchy.Segments)
	}

	tutorial := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "tutorial"})
	tutHas2x := false
	for _, seg := range tutorial.Segments {
		if seg.Reason == "typing" && seg.Action == ActionSpeed && seg.Speed == 2.0 {
			tutHas2x = true
		}
	}
	if !tutHas2x {
		t.Fatalf("expected tutorial preset typing speed 2.0x, got %+v", tutorial.Segments)
	}

	raw := AutoTrim(meta, markers, base, AutoTrimOptions{Preset: "raw"})
	if len(raw.Segments) != 1 || raw.Segments[0].Action != ActionKeep || raw.Segments[0].SrcEndMs != meta.DurationMediaMs {
		t.Fatalf("expected raw preset to keep entire take untouched, got %+v", raw.Segments)
	}
}

func TestAutoTrimVisualStaticSpansMergingAndManualMarkerProtection(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_static",
		DurationMediaMs: 25000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "click", Zone: "workspace"},
		{Seq: 2, TMs: 12000, Type: "manual_marker", Zone: "workspace", Label: "Keep me"},
		{Seq: 3, TMs: 24000, Type: "click", Zone: "workspace"},
	}
	staticSpans := []StaticSpan{
		{StartMs: 2000, EndMs: 22000},
	}

	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	trimmed := AutoTrimWithStaticSpans(meta, markers, base, AutoTrimOptions{
		Preset:          "balanced",
		UseVisualStatic: boolPtr(true),
	}, staticSpans)

	hasCutBefore := false
	hasCutAfter := false
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionCut {
			if seg.SrcStartMs < 12500 && seg.SrcEndMs > 11500 {
				t.Fatalf("cut encroached on manual_marker window [11500..12500]: %+v", seg)
			}
			if seg.SrcEndMs <= 11500 {
				hasCutBefore = true
			}
			if seg.SrcStartMs >= 12500 {
				hasCutAfter = true
			}
		}
	}
	if !hasCutBefore || !hasCutAfter {
		t.Fatalf("expected static/idle cuts both before and after manual_marker, got %+v", trimmed.Segments)
	}
}

func TestParseFreezeDetectOutputAndRealFFmpegDetection(t *testing.T) {
	t.Parallel()
	sampleStderr := `
[freezedetect @ 0x600001234] lavfi.freezedetect.freeze_start: 1.5
[freezedetect @ 0x600001234] lavfi.freezedetect.freeze_duration: 2.5
[freezedetect @ 0x600001234] lavfi.freezedetect.freeze_end: 4.0
[freezedetect @ 0x600001234] lavfi.freezedetect.freeze_start: 7.25
`
	spans := ParseFreezeDetectOutput(sampleStderr, 10000, 1200)
	if len(spans) != 2 || spans[0].StartMs != 1500 || spans[0].EndMs != 4000 || spans[1].StartMs != 7250 || spans[1].EndMs != 10000 {
		t.Fatalf("unexpected parsed static spans: %+v", spans)
	}

	ff := ProbeFFmpeg()
	if !ff.Available {
		t.Skip("ffmpeg not available")
	}

	// Synthesize a 4s clip: 1s moving testsrc2 + 3s solid static color.
	tmpDir := t.TempDir()
	store := NewStore(tmpDir)
	takeID := "rec_20261231_000000_frz1"
	if _, err := store.CreateTake(takeID, TakeMeta{
		TakeID:          takeID,
		DurationMediaMs: 4000,
		Status:          TakeStatusReady,
	}); err != nil {
		t.Fatalf("CreateTake: %v", err)
	}
	rawPath, _ := store.RawMovPath(takeID)

	cmd := exec.Command(ff.Path,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=15:duration=1",
		"-f", "lavfi", "-i", "color=c=0x1e3a5f:s=320x180:r=15:d=3",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]",
		"-map", "[v]",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		rawPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate synthetic freeze clip: %v (%s)", err, string(out))
	}

	analysis1, err := DetectStaticSpans(context.Background(), store, takeID, 4000, 1200)
	if err != nil {
		t.Fatalf("DetectStaticSpans pass 1: %v", err)
	}
	if analysis1.Cached || len(analysis1.StaticSpans) == 0 || analysis1.TotalStaticMs < 1500 {
		t.Fatalf("expected uncached static span >= 1500ms, got %+v", analysis1)
	}

	// Second call must hit static_spans.json cache instantaneously.
	analysis2, err := DetectStaticSpans(context.Background(), store, takeID, 4000, 1200)
	if err != nil {
		t.Fatalf("DetectStaticSpans pass 2: %v", err)
	}
	if !analysis2.Cached || len(analysis2.StaticSpans) != len(analysis1.StaticSpans) {
		t.Fatalf("expected cached hit with matching spans, got %+v", analysis2)
	}
}

func TestCameraPaneDirectorHysteresisOverridesAndSplitStack(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_cam2",
		DurationMediaMs: 12000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	layout := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.20, 1.00},
		"workspace": {0.20, 0.00, 0.45, 1.00},
		"extension": {0.65, 0.00, 0.15, 1.00},
		"chat":      {0.80, 0.00, 0.20, 1.00},
	}

	markers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: layout},
		{Seq: 2, TMs: 200, Type: "click", X: ptrFloat(0.40), Y: ptrFloat(0.50)}, // workspace
		// Brief cursor crossing into chat (should NOT switch due to hysteresis/dwell!)
		{Seq: 3, TMs: 600, Type: "cursor", X: ptrFloat(0.90), Y: ptrFloat(0.50)},
		{Seq: 4, TMs: 850, Type: "cursor", X: ptrFloat(0.42), Y: ptrFloat(0.50)},
		// Explicit typing in chat -> immediate switch to chat!
		{Seq: 5, TMs: 1200, Type: "typing_start", Zone: "chat", X: ptrFloat(0.88), Y: ptrFloat(0.80)},
		// Explicit click in extension -> switch to extension!
		{Seq: 6, TMs: 4000, Type: "click", X: ptrFloat(0.72), Y: ptrFloat(0.50)},
		// Explicit click back in workspace
		{Seq: 7, TMs: 7000, Type: "click", X: ptrFloat(0.35), Y: ptrFloat(0.40)},
	}

	canvas := CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
		DirectorHoldMs:  1500,
	}
	kfs := GenerateCameraWithCanvas(meta, markers, canvas, nil)
	if len(kfs) < 4 {
		t.Fatalf("expected >= 4 pane-director keyframes, got %+v", kfs)
	}
	if kfs[0].Pane != "workspace" || len(kfs[0].CropRect) != 4 {
		t.Fatalf("expected initial pane=workspace with cropRect, got %+v", kfs[0])
	}
	// Verify brief cursor crossing at 600ms did NOT switch away from workspace.
	stAt700 := EvalCameraState(kfs, 700)
	if stAt700.Pane != "workspace" {
		t.Fatalf("brief cursor crossing caused unwanted camera switch to %q at 700ms (kfs=%+v)", stAt700.Pane, kfs)
	}
	// Verify explicit switches to chat (1200ms) and extension (4000ms) and workspace (7000ms).
	if st := EvalCameraState(kfs, 1600); st.Pane != "chat" || len(st.CropRect) != 4 || st.CropRect[0] < 0.78 {
		t.Fatalf("expected chat crop at 1600ms, got %+v", st)
	}
	if st := EvalCameraState(kfs, 4500); st.Pane != "extension" || len(st.CropRect) != 4 || math.Abs(st.CropRect[0]-0.65) > 0.02 {
		t.Fatalf("expected extension crop at 4500ms, got %+v", st)
	}
	if st := EvalCameraState(kfs, 7500); st.Pane != "workspace" {
		t.Fatalf("expected workspace pane at 7500ms, got %+v", st)
	} else {
		wantWS := layout["workspace"]
		for i := range 4 {
			if math.Abs(st.CropRect[i]-wantWS[i]) > 1e-4 {
				t.Fatalf("expected full workspace CropRect %v, got %v", wantWS, st.CropRect)
			}
		}
	}

	// Segment PaneOverride forces "full" during [8000..10000].
	segs := []CutSegment{
		{ID: "s1", SrcStartMs: 0, SrcEndMs: 8000, Action: ActionKeep, Speed: 1.0},
		{ID: "s2", SrcStartMs: 8000, SrcEndMs: 10000, Action: ActionKeep, Speed: 1.0, PaneOverride: "full"},
		{ID: "s3", SrcStartMs: 10000, SrcEndMs: 12000, Action: ActionKeep, Speed: 1.0},
	}
	kfsOv := GenerateCameraWithCanvas(meta, markers, canvas, segs)
	stFull := EvalCameraState(kfsOv, 8500)
	if stFull.Pane != "full" || len(stFull.CropRect) != 4 || stFull.CropRect[2] < 0.99 {
		t.Fatalf("expected PaneOverride='full' at 8500ms, got %+v", stFull)
	}

	// Fallback for old takes WITHOUT layout_rects (only Zone).
	oldMarkers := []Marker{
		{Seq: 1, TMs: 100, Type: "click", Zone: "workspace"},
		{Seq: 2, TMs: 3000, Type: "typing_start", Zone: "chat"},
	}
	kfsOld := GenerateCamera(meta, oldMarkers, Aspect9x16, FramingPaneDirector)
	if len(kfsOld) < 2 || kfsOld[0].Pane != "workspace" || kfsOld[len(kfsOld)-1].Pane != "chat" {
		t.Fatalf("expected graceful zone fallback without layout_rects, got %+v", kfsOld)
	}

	// Split-Stack emits SplitTopRect and SplitBottomRect and reacts to layout resizes.
	layout2 := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.15, 1.00},
		"workspace": {0.15, 0.00, 0.50, 1.00},
		"chat":      {0.65, 0.00, 0.35, 1.00},
	}
	splitMarkers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: layout},
		{Seq: 2, TMs: 5000, Type: "layout_rects", LayoutRects: layout2},
	}
	splitCanvas := CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingSplitStack,
		SplitTopPane:    "workspace",
		SplitBottomPane: "chat",
		SplitRatio:      0.60,
	}
	splitKFs := GenerateCameraWithCanvas(meta, splitMarkers, splitCanvas, nil)
	if len(splitKFs) != 2 {
		t.Fatalf("expected 2 split-stack keyframes on layout resize, got %+v", splitKFs)
	}
	if len(splitKFs[0].SplitTopRect) != 4 || len(splitKFs[0].SplitBottomRect) != 4 {
		t.Fatalf("missing split rects on keyframe 0: %+v", splitKFs[0])
	}
	if math.Abs(splitKFs[1].SplitBottomRect[2]-0.35) > 0.01 {
		t.Fatalf("expected resized chat split width 0.35, got %+v", splitKFs[1].SplitBottomRect)
	}
}

func TestEstimateExportAndFFmpegCompressionEndToEnd(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_est",
		DurationMediaMs: 60000, // 60 seconds
		RawBytes:        120 * 1024 * 1024,
		Capture: CaptureMeta{
			Width:        1920,
			Height:       1080,
			FPS:          60,
			DesktopAudio: true,
		},
	}
	cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	mockFF := FFmpegInfo{
		Available: true,
		Path:      "/opt/homebrew/bin/ffmpeg",
		Version:   "9.0.2",
		Encoders: map[string]bool{
			"libx264":    true,
			"libx265":    true,
			"libvpx-vp9": true,
			"gif":        true,
			"libwebp":    true,
			"aac":        true,
			"libopus":    true,
		},
		Formats: []string{"mp4", "webm", "gif", "webp"},
	}

	estHigh, err := EstimateExportForTake(meta, cuts, ExportRequest{TakeID: meta.TakeID, Format: "mp4", Codec: "h264", Quality: "high"}, mockFF)
	if err != nil {
		t.Fatalf("EstimateExport high: %v", err)
	}
	estTiny, err := EstimateExportForTake(meta, cuts, ExportRequest{TakeID: meta.TakeID, Format: "mp4", Codec: "h264", Quality: "tiny", Resolution: "720p"}, mockFF)
	if err != nil {
		t.Fatalf("EstimateExport tiny 720p: %v", err)
	}
	estHEVC, err := EstimateExportForTake(meta, cuts, ExportRequest{TakeID: meta.TakeID, Format: "mp4", Codec: "hevc", Quality: "balanced"}, mockFF)
	if err != nil {
		t.Fatalf("EstimateExport hevc: %v", err)
	}
	estH264Bal, err := EstimateExportForTake(meta, cuts, ExportRequest{TakeID: meta.TakeID, Format: "mp4", Codec: "h264", Quality: "balanced"}, mockFF)
	if err != nil {
		t.Fatalf("EstimateExport h264 balanced: %v", err)
	}
	estTarget, err := EstimateExportForTake(meta, cuts, ExportRequest{TakeID: meta.TakeID, Format: "mp4", Quality: "target_size", TargetSizeMB: 8}, mockFF)
	if err != nil {
		t.Fatalf("EstimateExport target_size: %v", err)
	}

	if estTiny.OutWidth != 1280 || estTiny.OutHeight != 720 {
		t.Fatalf("expected 720p -> 1280x720, got %dx%d", estTiny.OutWidth, estTiny.OutHeight)
	}
	if estTiny.EstimatedBytes >= estHigh.EstimatedBytes {
		t.Fatalf("expected tiny 720p (%d) < high 1080p (%d)", estTiny.EstimatedBytes, estHigh.EstimatedBytes)
	}
	if estHEVC.EstimatedBytes >= estH264Bal.EstimatedBytes {
		t.Fatalf("expected HEVC (%d) < H.264 balanced (%d)", estHEVC.EstimatedBytes, estH264Bal.EstimatedBytes)
	}
	if estTarget.EstimatedBytes > 8*1024*1024 {
		t.Fatalf("expected target_size 8MB estimate <= 8MB, got %d", estTarget.EstimatedBytes)
	}

	// Real end-to-end FFmpeg encode test if ffmpeg is installed.
	ff := ProbeFFmpeg()
	if !ff.Available {
		t.Skip("ffmpeg not available")
	}

	tmpDir := t.TempDir()
	// Create a fat high-bitrate 2s synthetic MP4 (~12 Mbps) simulating a raw intermediate.
	rawIn := filepath.Join(tmpDir, "intermediate.mp4")
	genCmd := exec.Command(ff.Path,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30:duration=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-b:v", "12000k", "-minrate", "10000k", "-maxrate", "14000k", "-bufsize", "12000k",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "192k",
		rawIn,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("generate synthetic intermediate: %v (%s)", err, string(out))
	}
	inInfo, err := os.Stat(rawIn)
	if err != nil {
		t.Fatalf("stat intermediate: %v", err)
	}

	synMeta := TakeMeta{
		TakeID:          "rec_20261231_000000_ff",
		DurationMediaMs: 2000,
		RawBytes:        inInfo.Size(),
		Capture:         CaptureMeta{Width: 640, Height: 360, FPS: 30, DesktopAudio: true},
	}
	synCuts := DefaultCutsSpec(synMeta.TakeID, 2000)

	cases := []struct {
		name    string
		req     ExportRequest
		ext     string
		maxSize int64 // if > 0, assert output size <= maxSize
	}{
		{
			name: "h264_balanced",
			req:  ExportRequest{TakeID: synMeta.TakeID, Format: "mp4", Codec: "h264", Quality: "balanced", FPS: 30},
			ext:  ".mp4",
		},
		{
			name: "hevc_balanced",
			req:  ExportRequest{TakeID: synMeta.TakeID, Format: "mp4", Codec: "hevc", Quality: "balanced", FPS: 30},
			ext:  ".mp4",
		},
		{
			name: "webm_vp9",
			req:  ExportRequest{TakeID: synMeta.TakeID, Format: "webm", Codec: "vp9", Quality: "balanced", FPS: 30},
			ext:  ".webm",
		},
		{
			name: "gif_2pass",
			req:  ExportRequest{TakeID: synMeta.TakeID, Format: "gif", Quality: "balanced", FPS: 10, Resolution: "720p"},
			ext:  ".gif",
		},
		{
			name:    "target_size_0.5mb",
			req:     ExportRequest{TakeID: synMeta.TakeID, Format: "mp4", Codec: "h264", Quality: "target_size", TargetSizeMB: 0.5, FPS: 30},
			ext:     ".mp4",
			maxSize: 512 * 1024, // strictly <= 0.5 MB
		},
	}

	for _, tc := range cases {
		profile, plan, err := ResolveExportProfile(tc.req, synMeta, synCuts, ff)
		if err != nil {
			t.Fatalf("%s ResolveExportProfile: %v", tc.name, err)
		}
		// Keep GIF small for fast test runtime.
		if tc.req.Format == "gif" {
			profile.OutWidth = 320
		}
		outPath := filepath.Join(tmpDir, tc.name+tc.ext)
		var lastProg float64
		if err := EncodeWithFFmpeg(context.Background(), rawIn, outPath, profile, plan.TotalOutMs, profile.HasAudio, func(p float64) {
			if p > lastProg {
				lastProg = p
			}
		}); err != nil {
			t.Fatalf("%s EncodeWithFFmpeg: %v", tc.name, err)
		}
		st, err := os.Stat(outPath)
		if err != nil || st.Size() == 0 {
			t.Fatalf("%s expected non-empty output file, stat=(%v, %v)", tc.name, st, err)
		}
		if tc.req.Format != "gif" && tc.req.Quality != "target_size" && st.Size() >= inInfo.Size()/2 {
			t.Fatalf("%s expected significant size reduction vs %dB raw intermediate, got %dB", tc.name, inInfo.Size(), st.Size())
		}
		if tc.maxSize > 0 && st.Size() > tc.maxSize {
			t.Fatalf("%s exceeded target size cap: got %dB > %dB", tc.name, st.Size(), tc.maxSize)
		}
	}
}

func TestCameraComposerRectNeverOverwritesFullChatPane(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_comp",
		DurationMediaMs: 8000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	canvas := CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
		DirectorHoldMs:  1500,
	}

	// Repeat across many iterations to rule out Go map-iteration randomness
	// between "chat" and "composer" keys inside layout_rects.
	for iter := range 50 {
		markers := []Marker{
			{
				Seq:  1,
				TMs:  0,
				Type: "layout_rects",
				LayoutRects: map[string][4]float64{
					"projects":  {0.00, 0.00, 0.20, 1.00},
					"workspace": {0.20, 0.00, 0.52, 1.00},
					"chat":      {0.72, 0.00, 0.28, 1.00},
					"composer":  {0.72, 0.84, 0.27, 0.14},
				},
			},
			{
				Seq:  2,
				TMs:  200,
				Type: "click",
				Zone: "workspace",
				X:    ptrFloat(0.45),
				Y:    ptrFloat(0.50),
			},
			// Subsequent composer-only update must also never clobber chat bounds.
			{
				Seq:  3,
				TMs:  900,
				Type: "layout_rects",
				LayoutRects: map[string][4]float64{
					"composer": {0.72, 0.85, 0.27, 0.13},
				},
			},
			// Typing inside the small composer textarea box in the chat zone.
			{
				Seq:  4,
				TMs:  1500,
				Type: "typing_start",
				Zone: "chat",
				Rect: []float64{0.72, 0.84, 0.27, 0.14},
			},
			{
				Seq:  5,
				TMs:  4000,
				Type: "typing_end",
				Zone: "chat",
				Rect: []float64{0.72, 0.84, 0.27, 0.14},
			},
		}

		kfs := GenerateCameraWithCanvas(meta, markers, canvas, nil)
		st := EvalCameraState(kfs, 2000)
		if st.Pane != "chat" || len(st.CropRect) != 4 {
			t.Fatalf("iter %d: expected chat pane crop at 2000ms, got %+v", iter, st)
		}
		want := [4]float64{0.72, 0.0, 0.28, 1.0}
		for i := range 4 {
			if math.Abs(st.CropRect[i]-want[i]) > 1e-4 {
				t.Fatalf("iter %d: expected full chat pane crop %v, got %v (composer rect leaked into chat bounds)", iter, want, st.CropRect)
			}
		}
	}
}

type captureExportEngine struct {
	reqCh chan EngineExportRequest
}

func (e *captureExportEngine) Capabilities() Capabilities {
	return Capabilities{Supported: true, Platform: "test", SupportsDesktopAudio: true, SupportsMicrophone: true}
}
func (e *captureExportEngine) CheckPermissions(context.Context) (PermissionStatus, error) {
	return PermissionStatus{Granted: true, ScreenRecording: "granted", Microphone: "granted"}, nil
}
func (e *captureExportEngine) OpenScreenRecordingSettings() error { return nil }
func (e *captureExportEngine) SetWindowProvider(func() uintptr)   {}
func (e *captureExportEngine) StartCapture(context.Context, CaptureConfig, CaptureCallbacks) (CaptureSession, error) {
	return nil, nil
}
func (e *captureExportEngine) ExportTake(_ context.Context, req EngineExportRequest, onProgress func(float64)) (EngineExportResult, error) {
	if onProgress != nil {
		onProgress(1.0)
	}
	e.reqCh <- req
	return EngineExportResult{
		OutputPath: req.OutputPath,
		DurationMs: req.Plan.TotalOutMs,
		Width:      req.Plan.OutWidth,
		Height:     req.Plan.OutHeight,
	}, nil
}

func TestCompileEDLAndStartExportPaneOverrideUsesRecordedLayoutRects(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_edlov",
		DurationMediaMs: 10000,
		Status:          TakeStatusReady,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	customLayout := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.15, 1.00},
		"workspace": {0.15, 0.00, 0.30, 1.00},
		"extension": {0.45, 0.00, 0.20, 1.00},
		"chat":      {0.65, 0.00, 0.35, 1.00},
	}
	markers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: customLayout},
	}
	cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	cuts.Canvas.AspectRatio = Aspect9x16
	cuts.Canvas.VerticalFraming = FramingPaneDirector
	cuts.Segments = []CutSegment{
		{ID: "s1", SrcStartMs: 0, SrcEndMs: 3000, Action: ActionKeep, Speed: 1.0},
		{ID: "s2", SrcStartMs: 3000, SrcEndMs: 7000, Action: ActionKeep, Speed: 1.0, PaneOverride: "extension"},
		{ID: "s3", SrcStartMs: 7000, SrcEndMs: 10000, Action: ActionKeep, Speed: 1.0, PaneOverride: "chat"},
	}

	// 1. Direct CompileEDLWithMarkers must resolve exact recorded layout_rects.
	edl, err := CompileEDLWithMarkers(cuts, meta, markers, Aspect9x16, 60)
	if err != nil {
		t.Fatalf("CompileEDLWithMarkers: %v", err)
	}
	stExt := EvalCameraState(edl.Camera, 4500)
	wantExt := [4]float64{0.45, 0.0, 0.20, 1.0}
	if stExt.Pane != "extension" || len(stExt.CropRect) != 4 {
		t.Fatalf("expected extension override at 4500ms, got %+v", stExt)
	}
	for i := range 4 {
		if math.Abs(stExt.CropRect[i]-wantExt[i]) > 1e-4 {
			t.Fatalf("expected extension CropRect %v, got %v", wantExt, stExt.CropRect)
		}
	}
	stChat := EvalCameraState(edl.Camera, 8500)
	wantChat := [4]float64{0.65, 0.0, 0.35, 1.0}
	if stChat.Pane != "chat" || len(stChat.CropRect) != 4 {
		t.Fatalf("expected chat override at 8500ms, got %+v", stChat)
	}
	for i := range 4 {
		if math.Abs(stChat.CropRect[i]-wantChat[i]) > 1e-4 {
			t.Fatalf("expected chat CropRect %v, got %v", wantChat, stChat.CropRect)
		}
	}

	// 2. Manager.StartExport must load take markers and compile exact PaneOverride CropRects.
	eng := &captureExportEngine{reqCh: make(chan EngineExportRequest, 1)}
	mgr := NewManager(t.TempDir(), eng, nil)
	defer mgr.Close()

	if _, err := mgr.store.CreateTake(meta.TakeID, meta); err != nil {
		t.Fatalf("CreateTake: %v", err)
	}
	if err := mgr.store.AppendMarkers(meta.TakeID, markers); err != nil {
		t.Fatalf("AppendMarkers: %v", err)
	}
	if err := mgr.store.SaveCuts(cuts); err != nil {
		t.Fatalf("SaveCuts: %v", err)
	}

	outPath := filepath.Join(t.TempDir(), "override.mp4")
	if _, err := mgr.StartExport(context.Background(), ExportRequest{
		TakeID:      meta.TakeID,
		OutputPath:  outPath,
		AspectRatio: Aspect9x16,
		Format:      ExportFormatMP4,
		Quality:     "balanced",
		Encoder:     "videotoolbox",
	}); err != nil {
		t.Fatalf("StartExport: %v", err)
	}

	gotReq := <-eng.reqCh
	gotExt := EvalCameraState(gotReq.Plan.Camera, 4500)
	if gotExt.Pane != "extension" || len(gotExt.CropRect) != 4 {
		t.Fatalf("StartExport expected extension CropRect at 4500ms, got %+v", gotExt)
	}
	for i := range 4 {
		if math.Abs(gotExt.CropRect[i]-wantExt[i]) > 1e-4 {
			t.Fatalf("StartExport expected extension CropRect %v, got %v", wantExt, gotExt.CropRect)
		}
	}

	// 3. Both "balanced" and "standard" quality profiles align on CRF 23.
	mockFF := FFmpegInfo{Available: true, Encoders: map[string]bool{"libx264": true, "aac": true}}
	profBal, _, err := ResolveExportProfileWithMarkers(ExportRequest{TakeID: meta.TakeID, Format: "mp4", Quality: "balanced"}, meta, cuts, markers, mockFF)
	if err != nil {
		t.Fatalf("ResolveExportProfile balanced: %v", err)
	}
	profStd, _, err := ResolveExportProfileWithMarkers(ExportRequest{TakeID: meta.TakeID, Format: "mp4", Quality: "standard"}, meta, cuts, markers, mockFF)
	if err != nil {
		t.Fatalf("ResolveExportProfile standard: %v", err)
	}
	if profBal.CRF != 23 || profStd.CRF != 23 {
		t.Fatalf("expected balanced (%d) and standard (%d) to both resolve to CRF 23", profBal.CRF, profStd.CRF)
	}
}

func TestCameraPaneDirectorFullWorkspaceAndPortraitPanes(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_fullws",
		DurationMediaMs: 10000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	layout := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.14, 1.00},
		"workspace": {0.14, 0.00, 0.60, 1.00},
		"extension": {0.58, 0.00, 0.16, 1.00},
		"chat":      {0.74, 0.00, 0.26, 1.00},
	}
	markers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: layout},
		{Seq: 2, TMs: 100, Type: "click", Pane: "workspace", X: ptrFloat(0.20), Y: ptrFloat(0.30)},
		// Cursor traverses across the entire wide workspace: must stay rock-steady without horizontal panning.
		{Seq: 3, TMs: 500, Type: "cursor", Pane: "workspace", X: ptrFloat(0.45), Y: ptrFloat(0.50)},
		{Seq: 4, TMs: 900, Type: "cursor", Pane: "workspace", X: ptrFloat(0.70), Y: ptrFloat(0.70)},
		// Explicit switch to chat -> full chat rect.
		{Seq: 5, TMs: 2500, Type: "typing_start", Pane: "chat", X: ptrFloat(0.85), Y: ptrFloat(0.88)},
		// Explicit switch to narrow extension -> full extension rect without vertical clipping.
		{Seq: 6, TMs: 5500, Type: "click", Pane: "extension", X: ptrFloat(0.66), Y: ptrFloat(0.20)},
	}
	canvas := CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
		DirectorHoldMs:  1500,
	}

	kfs := GenerateCameraWithCanvas(meta, markers, canvas, nil)
	if len(kfs) != 3 {
		t.Fatalf("expected exactly 3 rock-steady keyframes (workspace, chat, extension), got %d: %+v", len(kfs), kfs)
	}

	checkRect := func(name string, got []float64, want [4]float64) {
		t.Helper()
		if len(got) != 4 {
			t.Fatalf("%s: expected 4-element CropRect, got %v", name, got)
		}
		for i := range 4 {
			if math.Abs(got[i]-want[i]) > 1e-4 {
				t.Fatalf("%s: expected full pane CropRect %v, got %v", name, want, got)
			}
		}
	}

	checkRect("workspace", EvalCameraState(kfs, 1000).CropRect, layout["workspace"])
	checkRect("chat", EvalCameraState(kfs, 3200).CropRect, layout["chat"])
	checkRect("extension", EvalCameraState(kfs, 6200).CropRect, layout["extension"])
}

func TestCameraSmartHtmlFocusBoundaryAndPullback(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_htmlfocus",
		DurationMediaMs: 12000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	layout := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.14, 1.00},
		"workspace": {0.14, 0.00, 0.60, 1.00},
		"chat":      {0.74, 0.00, 0.26, 1.00},
	}
	// Prompt composer card inside workspace: x=[0.26..0.60], y=[0.70..0.84]
	composerRect := []float64{0.26, 0.70, 0.34, 0.14}
	// Modal dialog inside workspace: x=[0.30..0.56], y=[0.28..0.62]
	dialogRect := []float64{0.30, 0.28, 0.26, 0.34}

	markers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: layout},
		{Seq: 2, TMs: 100, Type: "click", Pane: "workspace", X: ptrFloat(0.40), Y: ptrFloat(0.50)},
		{Seq: 3, TMs: 1000, Type: "browser_focus_rect", Pane: "workspace", Rect: composerRect, TargetRect: []float64{0.28, 0.72, 0.24, 0.08}, FocusKind: "composer", Label: "form"},
		// Explicit blur/submit at 2500ms -> smooth pullback to Full Browser!
		{Seq: 4, TMs: 2500, Type: "browser_focus_blur", Pane: "workspace", FocusKind: "page", Label: "submit"},
		// Dialog focus at 5000ms with NO explicit blur -> must pull back after ~2.2s inactivity (~7200ms)!
		{Seq: 5, TMs: 5000, Type: "browser_focus_rect", Pane: "workspace", Rect: dialogRect, TargetRect: dialogRect, FocusKind: "dialog", Label: "dialog"},
	}

	canvas := CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
		DirectorHoldMs:  1500,
	}
	kfs := GenerateCameraWithCanvas(meta, markers, canvas, nil)

	// 1. Composer focus at 1600ms: 100% of composerRect must remain inside CropRect with breathing margin.
	stComposer := EvalCameraState(kfs, 1600)
	if stComposer.Pane != "workspace" || stComposer.FocusKind != "composer" || len(stComposer.FocusRect) != 4 {
		t.Fatalf("expected workspace composer focus state at 1600ms, got %+v", stComposer)
	}
	cr := stComposer.CropRect
	if len(cr) != 4 {
		t.Fatalf("missing CropRect on composer keyframe: %+v", stComposer)
	}
	if cr[0] > composerRect[0]+1e-6 || cr[0]+cr[2] < composerRect[0]+composerRect[2]-1e-6 {
		t.Fatalf("composer clipped horizontally! crop=%v container=%v", cr, composerRect)
	}
	if cr[1] > composerRect[1]+1e-6 || cr[1]+cr[3] < composerRect[1]+composerRect[3]-1e-6 {
		t.Fatalf("composer clipped vertically! crop=%v container=%v", cr, composerRect)
	}
	if cr[2] >= layout["workspace"][2]-0.01 {
		t.Fatalf("expected focused zoom tighter than full workspace width %.3f, got %.3f", layout["workspace"][2], cr[2])
	}

	// 2. Pullback on submit/blur at 2500ms -> back to Full Browser by 3100ms!
	stAfterBlur := EvalCameraState(kfs, 3100)
	if stAfterBlur.FocusKind != "" || math.Abs(stAfterBlur.CropRect[2]-layout["workspace"][2]) > 1e-4 {
		t.Fatalf("expected pullback to full workspace after blur at 3100ms, got %+v", stAfterBlur)
	}

	// 3. Dialog focus at 5600ms -> 100% of dialogRect inside CropRect, strictly tighter than full workspace.
	stDialog := EvalCameraState(kfs, 5600)
	if stDialog.FocusKind != "dialog" || len(stDialog.CropRect) != 4 {
		t.Fatalf("expected dialog focus at 5600ms, got %+v", stDialog)
	}
	dc := stDialog.CropRect
	if dc[0] > dialogRect[0]+1e-6 || dc[0]+dc[2] < dialogRect[0]+dialogRect[2]-1e-6 ||
		dc[1] > dialogRect[1]+1e-6 || dc[1]+dc[3] < dialogRect[1]+dialogRect[3]-1e-6 {
		t.Fatalf("dialog clipped! crop=%v container=%v", dc, dialogRect)
	}

	// 4. Inactivity pullback after 5000 + 2200 = 7200ms -> Full Browser by 8000ms!
	stAfterIdle := EvalCameraState(kfs, 8000)
	if stAfterIdle.FocusKind != "" || math.Abs(stAfterIdle.CropRect[2]-layout["workspace"][2]) > 1e-4 {
		t.Fatalf("expected inactivity pullback to full workspace by 8000ms, got %+v", stAfterIdle)
	}

	// 5. SmartHtmlFocus=false disables HTML focus zoom and keeps full workspace throughout.
	canvasOff := canvas
	canvasOff.SmartHtmlFocus = boolPtr(false)
	kfsOff := GenerateCameraWithCanvas(meta, markers, canvasOff, nil)
	stOff := EvalCameraState(kfsOff, 1600)
	if stOff.FocusKind != "" || math.Abs(stOff.CropRect[2]-layout["workspace"][2]) > 1e-4 {
		t.Fatalf("expected SmartHtmlFocus=false to keep full workspace, got %+v", stOff)
	}
}

func TestCameraRecordingHudExclusion(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_hud",
		DurationMediaMs: 6000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	// Bottom recording HUD pill sits at y=0.92 (bottom 8% of window) overlapping workspace.
	layout := map[string][4]float64{
		"projects":  {0.00, 0.00, 0.14, 1.00},
		"workspace": {0.14, 0.00, 0.60, 1.00},
		"chat":      {0.74, 0.00, 0.26, 1.00},
		"hud":       {0.34, 0.92, 0.22, 0.045},
	}
	markers := []Marker{
		{Seq: 1, TMs: 0, Type: "layout_rects", LayoutRects: layout},
		{Seq: 2, TMs: 200, Type: "click", Pane: "workspace", X: ptrFloat(0.42), Y: ptrFloat(0.50)},
	}

	// Default (ExcludeRecordingHud == nil => true): workspace bottom clamped strictly above hud.y - 0.008.
	kfs := GenerateCameraWithCanvas(meta, markers, CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
	}, nil)
	wsCrop := EvalCameraState(kfs, 500).CropRect
	if len(wsCrop) != 4 {
		t.Fatalf("expected workspace CropRect, got %+v", kfs)
	}
	maxExpectedBottom := layout["hud"][1] - hudExclusionMarginY
	if wsCrop[1]+wsCrop[3] > maxExpectedBottom+1e-4 {
		t.Fatalf("workspace crop bottom %.4f was NOT clamped above HUD %.4f", wsCrop[1]+wsCrop[3], maxExpectedBottom)
	}

	// Split-Stack top pane (workspace) also excludes HUD.
	splitKFs := GenerateCameraWithCanvas(meta, markers, CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingSplitStack,
		SplitTopPane:    "workspace",
		SplitBottomPane: "chat",
	}, nil)
	topRect := splitKFs[0].SplitTopRect
	if topRect[1]+topRect[3] > maxExpectedBottom+1e-4 {
		t.Fatalf("split-stack workspace topRect %.4f did not exclude HUD %.4f", topRect[1]+topRect[3], maxExpectedBottom)
	}

	// Explicit ExcludeRecordingHud = false keeps full workspace height (1.0).
	kfsNoExcl := GenerateCameraWithCanvas(meta, markers, CanvasSpec{
		AspectRatio:         Aspect9x16,
		VerticalFraming:     FramingPaneDirector,
		ExcludeRecordingHud: boolPtr(false),
	}, nil)
	wsFull := EvalCameraState(kfsNoExcl, 500).CropRect
	if math.Abs((wsFull[1]+wsFull[3])-1.0) > 1e-4 {
		t.Fatalf("expected ExcludeRecordingHud=false to keep full height 1.0, got %v", wsFull)
	}
}

func TestSegmentCustomCropRectOverridesAutoFraming(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_customcrop",
		DurationMediaMs: 9000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}
	customBox := []float64{0.25, 0.15, 0.40, 0.50}
	cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	cuts.Canvas.AspectRatio = Aspect9x16
	cuts.Canvas.VerticalFraming = FramingPaneDirector
	cuts.Segments = []CutSegment{
		{ID: "s1", SrcStartMs: 0, SrcEndMs: 3000, Action: ActionKeep, Speed: 1.0},
		{ID: "s2", SrcStartMs: 3000, SrcEndMs: 6000, Action: ActionKeep, Speed: 1.0, PaneOverride: "chat", CustomCropRect: customBox},
		{ID: "s3", SrcStartMs: 6000, SrcEndMs: 9000, Action: ActionKeep, Speed: 1.0},
	}

	norm, err := ValidateAndNormalizeCuts(cuts, meta.DurationMediaMs)
	if err != nil {
		t.Fatalf("ValidateAndNormalizeCuts: %v", err)
	}
	if len(norm.Segments[1].CustomCropRect) != 4 || math.Abs(norm.Segments[1].CustomCropRect[0]-0.25) > 1e-4 {
		t.Fatalf("CustomCropRect did not survive ValidateAndNormalizeCuts: %+v", norm.Segments[1])
	}

	plan, err := CompileEDLWithMarkers(cuts, meta, nil, Aspect9x16, 60)
	if err != nil {
		t.Fatalf("CompileEDLWithMarkers: %v", err)
	}
	stCustom := EvalCameraState(plan.Camera, 4500)
	if stCustom.Pane != "custom" || len(stCustom.CropRect) != 4 {
		t.Fatalf("expected custom crop state at 4500ms, got %+v", stCustom)
	}
	for i := range 4 {
		if math.Abs(stCustom.CropRect[i]-customBox[i]) > 1e-4 {
			t.Fatalf("expected verbatim CustomCropRect %v, got %v", customBox, stCustom.CropRect)
		}
	}

	// CustomCropRect also works in 16:9 exports!
	cuts16x9 := cuts
	cuts16x9.Canvas.AspectRatio = Aspect16x9
	plan16x9, err := CompileEDLWithMarkers(cuts16x9, meta, nil, Aspect16x9, 60)
	if err != nil {
		t.Fatalf("CompileEDLWithMarkers 16:9: %v", err)
	}
	st16x9 := EvalCameraState(plan16x9.Camera, 4500)
	if st16x9.Pane != "custom" || len(st16x9.CropRect) != 4 || math.Abs(st16x9.CropRect[2]-0.40) > 1e-4 {
		t.Fatalf("expected CustomCropRect to apply in 16:9 too, got %+v", st16x9)
	}
}

func TestOutroSpecValidationEDLAndSizeEstimate(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_outro",
		DurationMediaMs: 10000,
		RawBytes:        15 * 1024 * 1024,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60, DesktopAudio: true},
	}
	ff := FFmpegInfo{
		Available: true,
		Path:      "/usr/bin/ffmpeg",
		Encoders:  map[string]bool{"libx264": true, "aac": true},
	}

	baseCuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	baseEst, err := EstimateExportForTakeWithMarkers(meta, baseCuts, nil, ExportRequest{
		TakeID:  meta.TakeID,
		Format:  ExportFormatMP4,
		Codec:   ExportCodecH264,
		Quality: "balanced",
	}, ff)
	if err != nil {
		t.Fatalf("base EstimateExport: %v", err)
	}

	variants := []string{
		OutroVariantEmeraldBloom,
		OutroVariantMinimalStamp,
		OutroVariantSplitReveal,
		OutroVariantSpotlightGlow,
		OutroVariantGlassPill,
	}
	themes := []string{OutroThemeBackdrop, OutroThemeLight, OutroThemeDark}

	for idx, variant := range variants {
		cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
		cuts.Canvas.Outro = &OutroSpec{
			Enabled:    true,
			Variant:    variant,
			DurationMs: 2400,
			Theme:      themes[idx%len(themes)],
			Title:      "", // defaults to "Made with Edzet"
			Subtitle:   "edzet.com",
		}
		norm, err := ValidateAndNormalizeCuts(cuts, meta.DurationMediaMs)
		if err != nil {
			t.Fatalf("variant %s validation failed: %v", variant, err)
		}
		if norm.Canvas.Outro.Title != "Made with Edzet" || norm.Canvas.Outro.DurationMs != 2400 {
			t.Fatalf("unexpected normalized outro for %s: %+v", variant, norm.Canvas.Outro)
		}

		plan, err := CompileEDLWithMarkers(cuts, meta, nil, Aspect16x9, 60)
		if err != nil {
			t.Fatalf("CompileEDLWithMarkers(%s): %v", variant, err)
		}
		if plan.Outro == nil || plan.OutroDurationMs != 2400 || plan.TotalOutMs != 12400 {
			t.Fatalf("expected TotalOutMs=12400 with OutroDurationMs=2400 for %s, got %+v", variant, plan)
		}

		est, err := EstimateExportForTakeWithMarkers(meta, cuts, nil, ExportRequest{
			TakeID:  meta.TakeID,
			Format:  ExportFormatMP4,
			Codec:   ExportCodecH264,
			Quality: "balanced",
		}, ff)
		if err != nil {
			t.Fatalf("EstimateExport(%s): %v", variant, err)
		}
		if est.DurationMs != 12400 || est.EstimatedBytes <= baseEst.EstimatedBytes {
			t.Fatalf("expected outro to increase DurationMs (%d) and EstimatedBytes (%d > %d)",
				est.DurationMs, est.EstimatedBytes, baseEst.EstimatedBytes)
		}
	}

	// Duration clamping (500 -> 1500, 9999 -> 4000) and empty subtitle preserved.
	clampedCuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	clampedCuts.Canvas.Outro = &OutroSpec{Enabled: true, Variant: OutroVariantGlassPill, DurationMs: 500, Subtitle: ""}
	nLow, err := ValidateAndNormalizeCuts(clampedCuts, meta.DurationMediaMs)
	if err != nil || nLow.Canvas.Outro.DurationMs != MinOutroDurationMs || nLow.Canvas.Outro.Subtitle != "" {
		t.Fatalf("expected low clamp to %d with empty subtitle, got (%+v, %v)", MinOutroDurationMs, nLow.Canvas.Outro, err)
	}
	clampedCuts.Canvas.Outro.DurationMs = 9999
	nHigh, err := ValidateAndNormalizeCuts(clampedCuts, meta.DurationMediaMs)
	if err != nil || nHigh.Canvas.Outro.DurationMs != MaxOutroDurationMs {
		t.Fatalf("expected high clamp to %d, got (%+v, %v)", MaxOutroDurationMs, nHigh.Canvas.Outro, err)
	}

	// Invalid variant / theme rejected.
	bad := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	bad.Canvas.Outro = &OutroSpec{Enabled: true, Variant: "invalid-variant"}
	if _, err := ValidateAndNormalizeCuts(bad, meta.DurationMediaMs); err == nil {
		t.Fatal("expected error for unsupported outro variant")
	}
	bad.Canvas.Outro = &OutroSpec{Enabled: true, Variant: OutroVariantEmeraldBloom, Theme: "neon"}
	if _, err := ValidateAndNormalizeCuts(bad, meta.DurationMediaMs); err == nil {
		t.Fatal("expected error for unsupported outro theme")
	}
}

func TestAutoTrimPartitionAndZeroHiddenKeepInvariant(t *testing.T) {
	t.Parallel()

	validReasons := map[string]bool{
		CategoryTyping:        true,
		CategoryAIThinking:    true,
		CategoryAgentBrowsing: true,
		CategoryAgentTools:    true,
		CategoryUnfocused:     true,
		CategoryIdle:          true,
		CategoryBrowsing:      true,
		CategoryActivity:      true,
	}

	cases := []struct {
		name            string
		dur             int64
		markers         []Marker
		staticSpans     []StaticSpan
		hasManualMarker bool
	}{
		{
			name: "short_activity_only",
			dur:  1500,
			markers: []Marker{
				{Seq: 1, TMs: 300, Type: "click", Zone: "workspace"},
			},
		},
		{
			name:    "no_markers_mostly_idle",
			dur:     10000,
			markers: nil,
		},
		{
			name: "manual_doc_with_typing_and_idle",
			dur:  15000,
			markers: []Marker{
				{Seq: 1, TMs: 500, Type: "click", Zone: "workspace"},
				{Seq: 2, TMs: 1000, Type: "typing_start", Zone: "workspace"},
				{Seq: 3, TMs: 4000, Type: "typing_end", Zone: "workspace"},
				{Seq: 4, TMs: 11000, Type: "click", Zone: "workspace"},
			},
		},
		{
			name:            "full_ai_browsing_tools_unfocused_and_manual_marker",
			dur:             36000,
			hasManualMarker: true,
			markers: []Marker{
				{Seq: 1, TMs: 500, Type: "typing_start", Zone: "chat"},
				{Seq: 2, TMs: 3000, Type: "typing_end", Zone: "chat"},
				{Seq: 3, TMs: 3100, Type: "ai_start", Zone: "chat", RunID: "run_1"},
				{Seq: 4, TMs: 3200, Type: "ai_thinking_start", Zone: "chat", RunID: "run_1"},
				{Seq: 5, TMs: 5200, Type: "ai_thinking_end", Zone: "chat", RunID: "run_1"},
				{Seq: 6, TMs: 5400, Type: "tool_start", Zone: "workspace", RunID: "run_1", Tool: "edzet_browser_navigate"},
				{Seq: 7, TMs: 7000, Type: "tool_end", Zone: "workspace", RunID: "run_1", Tool: "edzet_browser_navigate"},
				{Seq: 8, TMs: 9000, Type: "tool_start", Zone: "workspace", RunID: "run_1", Tool: "edzet_browser_act"},
				{Seq: 9, TMs: 10500, Type: "tool_end", Zone: "workspace", RunID: "run_1", Tool: "edzet_browser_act"},
				{Seq: 10, TMs: 11500, Type: "tool_start", Zone: "workspace", RunID: "run_1", Tool: "edzet_edit_document"},
				{Seq: 11, TMs: 13500, Type: "tool_end", Zone: "workspace", RunID: "run_1", Tool: "edzet_edit_document"},
				{Seq: 12, TMs: 14000, Type: "ai_end", Zone: "chat", RunID: "run_1"},
				{Seq: 13, TMs: 15000, Type: "browser_focus_rect", Zone: "workspace", Pane: "workspace"},
				{Seq: 14, TMs: 17500, Type: "browser_focus_blur", Zone: "workspace", Pane: "workspace"},
				{Seq: 15, TMs: 19000, Type: "app_blur"},
				{Seq: 16, TMs: 24000, Type: "app_focus"},
				{Seq: 17, TMs: 30000, Type: "manual_marker", Zone: "workspace", Label: "Highlight"},
			},
			staticSpans: []StaticSpan{
				{StartMs: 7200, EndMs: 8800},
				{StartMs: 24500, EndMs: 34500},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := TakeMeta{
				TakeID:          "rec_20261231_000000_part",
				DurationMediaMs: tc.dur,
			}
			cats := AnalyzeCategories(meta, tc.markers, tc.staticSpans, AutoTrimOptions{})
			if len(cats) == 0 {
				t.Fatalf("expected non-empty DetectedCategories for dur=%d", tc.dur)
			}

			var totalMs int64
			allSpeedRules := make(map[string]AutoTrimRule, len(cats))
			allCutRules := make(map[string]AutoTrimRule, len(cats))
			for _, c := range cats {
				if c.SpanCount <= 0 || c.TotalMs <= 0 {
					t.Fatalf("DetectedCategory must only include present categories with positive count/ms: %+v", c)
				}
				if !validReasons[c.ID] {
					t.Fatalf("unexpected category ID %q", c.ID)
				}
				totalMs += c.TotalMs
				allSpeedRules[c.ID] = AutoTrimRule{Action: ActionSpeed, Speed: 2.5}
				allCutRules[c.ID] = AutoTrimRule{Action: ActionCut}
			}
			if totalMs != tc.dur {
				t.Fatalf("partition invariant violated: sum(TotalMs)=%d != dur=%d (cats=%+v)", totalMs, tc.dur, cats)
			}

			base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)

			// 1. Setting EVERY detected category to speed must leave ZERO ActionKeep segments
			//    (even when manual_marker events exist!).
			sped := AutoTrimWithStaticSpans(meta, tc.markers, base, AutoTrimOptions{
				Preset:     "balanced",
				Categories: allSpeedRules,
			}, tc.staticSpans)
			var coveredMs int64
			for _, seg := range sped.Segments {
				if !validReasons[seg.Reason] {
					t.Fatalf("segment missing canonical category reason: %+v", seg)
				}
				if seg.Action == ActionKeep {
					t.Fatalf("hidden ActionKeep segment survived when all detected categories set to speed: %+v (cats=%+v)", seg, cats)
				}
				coveredMs += seg.SrcEndMs - seg.SrcStartMs
			}
			if coveredMs != tc.dur {
				t.Fatalf("segments covered %dms != dur %dms (%+v)", coveredMs, tc.dur, sped.Segments)
			}

			// 2. Setting EVERY detected category to cut (when no manual_marker protection exists)
			//    must leave ZERO ActionKeep segments.
			if !tc.hasManualMarker {
				cutAll := AutoTrimWithStaticSpans(meta, tc.markers, base, AutoTrimOptions{
					Preset:     "balanced",
					Categories: allCutRules,
				}, tc.staticSpans)
				for _, seg := range cutAll.Segments {
					if !validReasons[seg.Reason] {
						t.Fatalf("cut-all segment missing canonical category reason: %+v", seg)
					}
					if seg.Action == ActionKeep {
						t.Fatalf("hidden ActionKeep segment survived when all detected categories set to cut: %+v (cats=%+v)", seg, cats)
					}
				}
			}
		})
	}
}

func TestAutoTrimAgentBrowsingAndToolsClassification(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_abrw",
		DurationMediaMs: 30000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 500, Type: "ai_start", Zone: "chat", RunID: "r_browse"},
		{Seq: 2, TMs: 1000, Type: "tool_start", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_open"},
		{Seq: 3, TMs: 2200, Type: "tool_end", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_open"},
		// 2.0s pause while page renders (must NOT become idle!)
		{Seq: 4, TMs: 4200, Type: "tool_start", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_snapshot"},
		{Seq: 5, TMs: 4700, Type: "tool_end", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_snapshot"},
		// 2.3s pause while model picks element + Electron browser_focus_rect
		{Seq: 6, TMs: 7000, Type: "tool_start", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_act"},
		{Seq: 7, TMs: 7300, Type: "browser_focus_rect", Zone: "workspace", Pane: "workspace"},
		{Seq: 8, TMs: 8500, Type: "tool_end", Zone: "workspace", RunID: "r_browse", Tool: "edzet_browser_act"},
		// Non-browser AI tool action after browsing
		{Seq: 9, TMs: 10000, Type: "tool_start", Zone: "workspace", RunID: "r_browse", Tool: "edzet_edit_document"},
		{Seq: 10, TMs: 12000, Type: "tool_end", Zone: "workspace", RunID: "r_browse", Tool: "edzet_edit_document"},
		{Seq: 11, TMs: 12500, Type: "ai_end", Zone: "chat", RunID: "r_browse"},
		// Unclosed browser tool call at 15000 followed by 15s of freeze -> capped at 6000ms ([15000..21000]), rest is idle!
		{Seq: 12, TMs: 15000, Type: "tool_start", Zone: "workspace", RunID: "r_hung", Tool: "edzet_browser_navigate"},
	}
	// Visual static spans during the 2s inter-step pause AND during the trailing freeze.
	staticSpans := []StaticSpan{
		{StartMs: 2300, EndMs: 4100},
		{StartMs: 4800, EndMs: 6900},
		{StartMs: 21500, EndMs: 29500},
	}

	base := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	trimmed := AutoTrimWithStaticSpans(meta, markers, base, AutoTrimOptions{
		Preset: "balanced",
		Categories: map[string]AutoTrimRule{
			CategoryAgentBrowsing: {Action: ActionSpeed, Speed: 3.0},
			CategoryAgentTools:    {Action: ActionSpeed, Speed: 4.0},
		},
	}, staticSpans)

	var foundFullAgentBrowsing bool
	var foundAgentTools bool
	var foundTrailingIdle bool
	for _, seg := range trimmed.Segments {
		// Nothing in [1000..8500] may ever be classified as idle or manual browsing!
		if seg.SrcStartMs < 8500 && seg.SrcEndMs > 1000 {
			if seg.Reason == CategoryIdle || seg.Reason == CategoryBrowsing {
				t.Fatalf("agent browsing window [1000..8500] misclassified as %q: %+v", seg.Reason, seg)
			}
		}
		if seg.Reason == CategoryAgentBrowsing && seg.Action == ActionSpeed && seg.Speed == 3.0 &&
			seg.SrcStartMs <= 1000 && seg.SrcEndMs >= 8500 {
			foundFullAgentBrowsing = true
		}
		if seg.Reason == CategoryAgentTools && seg.Action == ActionSpeed && seg.Speed == 4.0 &&
			seg.SrcStartMs == 10000 && seg.SrcEndMs == 12000 {
			foundAgentTools = true
		}
		if seg.Reason == CategoryIdle && seg.Action == ActionCut && seg.SrcStartMs >= 21000 {
			foundTrailingIdle = true
		}
	}
	if !foundFullAgentBrowsing {
		t.Fatalf("expected entire coalesced agent_browsing [1000..8500] sped at 3.0x, got %+v", trimmed.Segments)
	}
	if !foundAgentTools {
		t.Fatalf("expected agent_tools [10000..12000] sped at 4.0x, got %+v", trimmed.Segments)
	}
	if !foundTrailingIdle {
		t.Fatalf("expected trailing dead silence after capped unclosed browser tool to be idle cut, got %+v", trimmed.Segments)
	}
}

func TestAutoTrimTwoDistinctTakesDynamicCategories(t *testing.T) {
	t.Parallel()
	mgr := NewManager(t.TempDir(), &captureExportEngine{reqCh: make(chan EngineExportRequest, 1)}, nil)
	defer mgr.Close()

	// Take 1: Manual document-only take (only typing, idle, activity).
	docID := "rec_20261231_000000_doc1"
	docMeta := TakeMeta{
		TakeID:          docID,
		Title:           "Manual Doc Edit",
		Status:          TakeStatusReady,
		DurationMediaMs: 12000,
	}
	if _, err := mgr.store.CreateTake(docID, docMeta); err != nil {
		t.Fatalf("CreateTake doc: %v", err)
	}
	if err := mgr.store.AppendMarkers(docID, []Marker{
		{Seq: 1, TMs: 500, Type: "click", Zone: "workspace"},
		{Seq: 2, TMs: 1000, Type: "typing_start", Zone: "workspace"},
		{Seq: 3, TMs: 4000, Type: "typing_end", Zone: "workspace"},
		// Idle gap 4000..10000
		{Seq: 4, TMs: 10000, Type: "click", Zone: "workspace"},
	}); err != nil {
		t.Fatalf("AppendMarkers doc: %v", err)
	}

	docDetail, err := mgr.GetTake(docID)
	if err != nil {
		t.Fatalf("GetTake doc: %v", err)
	}
	docAnalysis, err := mgr.AnalyzeTakeActivity(context.Background(), docID)
	if err != nil {
		t.Fatalf("AnalyzeTakeActivity doc: %v", err)
	}

	checkCats := func(label string, dur int64, got []DetectedCategory, wantIDs []string) {
		t.Helper()
		var sum int64
		gotIDs := make([]string, 0, len(got))
		for _, c := range got {
			gotIDs = append(gotIDs, c.ID)
			sum += c.TotalMs
		}
		if sum != dur {
			t.Fatalf("%s: sum(TotalMs)=%d != dur=%d (%+v)", label, sum, dur, got)
		}
		if len(gotIDs) != len(wantIDs) {
			t.Fatalf("%s: got categories %v, want %v", label, gotIDs, wantIDs)
		}
		for i := range wantIDs {
			if gotIDs[i] != wantIDs[i] {
				t.Fatalf("%s: got categories %v, want %v", label, gotIDs, wantIDs)
			}
		}
	}

	wantDoc := []string{CategoryTyping, CategoryIdle, CategoryActivity}
	checkCats("doc GetTake", docMeta.DurationMediaMs, docDetail.Categories, wantDoc)
	checkCats("doc AnalyzeTakeActivity", docMeta.DurationMediaMs, docAnalysis.Categories, wantDoc)
	if docDetail.Categories[0].HasChatScope || !docDetail.Categories[0].HasWorkScope {
		t.Fatalf("expected doc typing HasWorkScope=true HasChatScope=false, got %+v", docDetail.Categories[0])
	}

	// Take 2: Full AI-browsing take (typing, ai_thinking, agent_browsing, unfocused, idle, activity).
	aiID := "rec_20261231_000000_aib1"
	aiMeta := TakeMeta{
		TakeID:          aiID,
		Title:           "AI Browser Demo",
		Status:          TakeStatusReady,
		DurationMediaMs: 25000,
	}
	if _, err := mgr.store.CreateTake(aiID, aiMeta); err != nil {
		t.Fatalf("CreateTake ai: %v", err)
	}
	if err := mgr.store.AppendMarkers(aiID, []Marker{
		{Seq: 1, TMs: 500, Type: "typing_start", Zone: "chat"},
		{Seq: 2, TMs: 3000, Type: "typing_end", Zone: "chat"},
		{Seq: 3, TMs: 3100, Type: "ai_start", Zone: "chat", RunID: "r1"},
		{Seq: 4, TMs: 3200, Type: "ai_thinking_start", Zone: "chat", RunID: "r1"},
		{Seq: 5, TMs: 5500, Type: "ai_thinking_end", Zone: "chat", RunID: "r1"},
		{Seq: 6, TMs: 5700, Type: "tool_start", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_navigate"},
		{Seq: 7, TMs: 7500, Type: "tool_end", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_navigate"},
		{Seq: 8, TMs: 9500, Type: "tool_start", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_act"},
		{Seq: 9, TMs: 11000, Type: "tool_end", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_act"},
		{Seq: 10, TMs: 11500, Type: "ai_end", Zone: "chat", RunID: "r1"},
		{Seq: 11, TMs: 12500, Type: "app_blur"},
		{Seq: 12, TMs: 16000, Type: "app_focus"},
		// Idle gap 16000..24000
		{Seq: 13, TMs: 24000, Type: "click", Zone: "workspace"},
	}); err != nil {
		t.Fatalf("AppendMarkers ai: %v", err)
	}

	aiDetail, err := mgr.GetTake(aiID)
	if err != nil {
		t.Fatalf("GetTake ai: %v", err)
	}
	aiAnalysis, err := mgr.AnalyzeTakeActivity(context.Background(), aiID)
	if err != nil {
		t.Fatalf("AnalyzeTakeActivity ai: %v", err)
	}

	wantAI := []string{CategoryTyping, CategoryAIThinking, CategoryAgentBrowsing, CategoryUnfocused, CategoryIdle, CategoryActivity}
	checkCats("ai GetTake", aiMeta.DurationMediaMs, aiDetail.Categories, wantAI)
	checkCats("ai AnalyzeTakeActivity", aiMeta.DurationMediaMs, aiAnalysis.Categories, wantAI)
	if !aiDetail.Categories[0].HasChatScope || aiDetail.Categories[0].HasWorkScope {
		t.Fatalf("expected ai typing HasChatScope=true HasWorkScope=false, got %+v", aiDetail.Categories[0])
	}
}

func TestSourceAspectDimensionsAndResolutionCaps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		aspect     string
		resolution string
		srcW, srcH int
		wantW      int
		wantH      int
	}{
		{"retina 16:10 source", AspectSource, "source", 2880, 1800, 2880, 1800},
		{"retina 16:10 original", AspectSource, "original", 2880, 1800, 2880, 1800},
		{"retina 16:10 1080p", AspectSource, "1080p", 2880, 1800, 1728, 1080},
		{"retina 16:10 720p", AspectSource, "720p", 2880, 1800, 1152, 720},
		{"ultrawide 1080p width cap", AspectSource, "1080p", 3440, 1440, 1920, 804},
		{"ultrawide 720p height cap", AspectSource, "720p", 3440, 1440, 1720, 720},
		{"small window no upscale 1080p", AspectSource, "1080p", 1280, 800, 1280, 800},
		{"small window no upscale 720p", AspectSource, "720p", 1024, 640, 1024, 640},
		{"odd source dims rounded even", AspectSource, "source", 1441, 901, 1442, 902},
		{"fallback when src unknown", AspectSource, "source", 0, 0, 1920, 1080},
		{"standard 16:9 with source res", Aspect16x9, "source", 2880, 1800, 1920, 1080},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, err := OutputDimensionsForSource(tc.aspect, tc.resolution, tc.srcW, tc.srcH)
			if err != nil {
				t.Fatalf("OutputDimensionsForSource(%q, %q, %d, %d): %v", tc.aspect, tc.resolution, tc.srcW, tc.srcH, err)
			}
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
			if w%2 != 0 || h%2 != 0 {
				t.Fatalf("expected even dimensions, got %dx%d", w, h)
			}
		})
	}

	// Verify ValidateAndNormalizeCuts and CompileEDL accept AspectSource with frameless canvas.
	meta := TakeMeta{
		TakeID:          "rec_source_edl",
		DurationMediaMs: 4000,
		Capture:         CaptureMeta{Width: 2880, Height: 1800, FPS: 60},
	}
	cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	cuts.Canvas.AspectRatio = AspectSource
	cuts.Canvas.PaddingPct = 0
	cuts.Canvas.CornerRadiusPx = 0
	cuts.Canvas.Shadow = ShadowNone

	plan, err := CompileEDL(cuts, meta, "", 0)
	if err != nil {
		t.Fatalf("CompileEDL(source): %v", err)
	}
	if plan.OutWidth != 2880 || plan.OutHeight != 1800 {
		t.Fatalf("CompileEDL(source) = %dx%d, want 2880x1800", plan.OutWidth, plan.OutHeight)
	}
	profile, plan720, err := ResolveExportProfile(ExportRequest{
		TakeID:      meta.TakeID,
		AspectRatio: AspectSource,
		Resolution:  "720p",
		Format:      ExportFormatMP4,
		Codec:       ExportCodecH264,
		Quality:     "balanced",
	}, meta, cuts, FFmpegInfo{})
	if err != nil {
		t.Fatalf("ResolveExportProfile(source, 720p): %v", err)
	}
	if profile.OutWidth != 1152 || profile.OutHeight != 720 || plan720.OutWidth != 1152 || plan720.OutHeight != 720 {
		t.Fatalf("ResolveExportProfile(source, 720p) = %dx%d / %dx%d, want 1152x720", profile.OutWidth, profile.OutHeight, plan720.OutWidth, plan720.OutHeight)
	}
}

func TestHideFloatingHUDStateLifecycle(t *testing.T) {
	t.Parallel()
	mgr := NewManager(t.TempDir(), &mockEngine{}, nil)
	t.Cleanup(func() { _ = mgr.Close() })

	if _, err := mgr.StartRecording(context.Background(), StartOptions{
		Title:           "Clean Demo",
		FPS:             60,
		HideFloatingHUD: true,
	}); err != nil {
		t.Fatalf("StartRecording: %v", err)
	}
	if st := mgr.State(); !st.HideFloatingHUD || st.State != StateRecording {
		t.Fatalf("expected HideFloatingHUD=true while recording, got %+v", st)
	}
	if st, err := mgr.PauseRecording(); err != nil || !st.HideFloatingHUD {
		t.Fatalf("expected HideFloatingHUD=true while paused, got (%+v, %v)", st, err)
	}
	if _, err := mgr.StopRecording(); err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if st := mgr.State(); st.HideFloatingHUD || st.State != StateIdle {
		t.Fatalf("expected HideFloatingHUD=false after StopRecording, got %+v", st)
	}

	// CancelRecording also resets HideFloatingHUD to false.
	if _, err := mgr.StartRecording(context.Background(), StartOptions{
		Title:           "Cancelled Clean Demo",
		HideFloatingHUD: true,
	}); err != nil {
		t.Fatalf("StartRecording 2: %v", err)
	}
	if err := mgr.CancelRecording(); err != nil {
		t.Fatalf("CancelRecording: %v", err)
	}
	if st := mgr.State(); st.HideFloatingHUD || st.State != StateIdle {
		t.Fatalf("expected HideFloatingHUD=false after CancelRecording, got %+v", st)
	}
}

func TestAutoTrimRealisticFullChatTurnTimeline(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_chat_turn_full",
		DurationMediaMs: 20000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60},
	}

	// Realistic live AI Chat turn:
	// - 500..3000ms: user types prompt in chat
	// - 3200..6200ms: silent AI thinking #1 (closed implicitly by tool_start — no ai_thinking_end!)
	// - 6200..8200ms: AI workspace tool edit (tool_start -> tool_end)
	// - 8300..10800ms: silent AI thinking #2 (closed cleanly by first live ai_response token!)
	// - 10800..13500ms: visible streaming response tokens (ai_response -> ai_token -> ai_done) -> MUST STAY KEPT AT 1x!
	// - 13500..20000ms: long idle tail -> MUST BE CUT!
	markers := []Marker{
		{Seq: 1, TMs: 500, Type: "typing_start", Zone: "chat", Pane: "composer"},
		{Seq: 2, TMs: 3000, Type: "typing_end", Zone: "chat", Pane: "composer"},
		{Seq: 3, TMs: 3100, Type: "ai_start", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 4, TMs: 3200, Type: "ai_thinking_start", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 5, TMs: 6200, Type: "tool_start", Zone: "workspace", RunID: "run_chat_1", Tool: "edzet_edit_document"},
		{Seq: 6, TMs: 8200, Type: "tool_end", Zone: "workspace", RunID: "run_chat_1", Tool: "edzet_edit_document"},
		{Seq: 7, TMs: 8300, Type: "ai_thinking_start", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 8, TMs: 10800, Type: "ai_response", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 9, TMs: 11500, Type: "ai_token", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 10, TMs: 12200, Type: "ai_token", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 11, TMs: 13000, Type: "ai_token", Zone: "chat", RunID: "run_chat_1"},
		{Seq: 12, TMs: 13500, Type: "ai_done", Zone: "chat", RunID: "run_chat_1"},
	}

	cats := AnalyzeCategories(meta, markers, nil, AutoTrimOptions{})
	catTotal := map[string]int64{}
	var sumMs int64
	for _, c := range cats {
		catTotal[c.ID] = c.TotalMs
		sumMs += c.TotalMs
	}
	if sumMs != meta.DurationMediaMs {
		t.Fatalf("categories sum=%d != duration=%d (%+v)", sumMs, meta.DurationMediaMs, cats)
	}
	// Thinking should equal exactly (6200-3200) + (10800-8300) = 5500ms — never leaking into tool or response!
	if catTotal[CategoryAIThinking] != 5500 {
		t.Fatalf("expected ai_thinking=5500ms, got %dms (cats=%+v)", catTotal[CategoryAIThinking], cats)
	}
	if catTotal[CategoryAgentTools] != 2000 {
		t.Fatalf("expected agent_tools=2000ms, got %dms (cats=%+v)", catTotal[CategoryAgentTools], cats)
	}
	if catTotal[CategoryTyping] != 2500 {
		t.Fatalf("expected typing=2500ms, got %dms (cats=%+v)", catTotal[CategoryTyping], cats)
	}
	// Tail after ai_done (13500..20000 = 6500ms) preserves 750ms post-ai_done dwell
	// plus 1200ms end-of-take hold beat, leaving 4550ms as idle.
	if catTotal[CategoryIdle] < 4000 {
		t.Fatalf("expected idle tail >= 4000ms, got %dms (cats=%+v)", catTotal[CategoryIdle], cats)
	}

	trimmed := AutoTrim(meta, markers, DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs), AutoTrimOptions{Preset: "balanced"})
	var spedThinkingCount int
	var keptStreamingResponse bool
	var cutIdleTail bool
	for _, seg := range trimmed.Segments {
		if seg.Reason == CategoryAIThinking && seg.Action == ActionSpeed && seg.Speed >= 5.0 {
			spedThinkingCount++
		}
		// Streaming response window 10800..13500 must remain ActionKeep at 1.0x!
		if seg.SrcStartMs <= 10800 && seg.SrcEndMs >= 13500 {
			if seg.Action != ActionKeep || seg.Speed != 1.0 {
				t.Fatalf("streaming response window [10800..13500] was swallowed or over-sped: %+v", seg)
			}
			keptStreamingResponse = true
		}
		if seg.Reason == CategoryIdle && seg.Action == ActionCut && seg.SrcStartMs >= 13500 {
			cutIdleTail = true
		}
	}
	if spedThinkingCount != 2 {
		t.Fatalf("expected 2 sped-up ai_thinking segments, got %d (%+v)", spedThinkingCount, trimmed.Segments)
	}
	if !keptStreamingResponse {
		t.Fatalf("expected streaming response [10800..13500] kept at 1x, got %+v", trimmed.Segments)
	}
	if !cutIdleTail {
		t.Fatalf("expected idle tail cut, got %+v", trimmed.Segments)
	}

	// Verify ai_thinking_start also closes cleanly on point tool_call or bare done without ai_thinking_end.
	leakCheckMarkers := []Marker{
		{Seq: 1, TMs: 1000, Type: "ai_thinking_start", Zone: "chat", RunID: "r2"},
		{Seq: 2, TMs: 3000, Type: "tool_call", Zone: "workspace", RunID: "r2", Tool: "edzet_read_document"},
		{Seq: 3, TMs: 5000, Type: "ai_thinking_start", Zone: "chat", RunID: "r2"},
		{Seq: 4, TMs: 7000, Type: "done", Zone: "chat", RunID: "r2"},
	}
	leakCats := AnalyzeCategories(TakeMeta{TakeID: "rec_leak", DurationMediaMs: 15000}, leakCheckMarkers, nil, AutoTrimOptions{})
	var leakThinkingMs int64
	for _, c := range leakCats {
		if c.ID == CategoryAIThinking {
			leakThinkingMs = c.TotalMs
		}
	}
	if leakThinkingMs != 4000 {
		t.Fatalf("expected ai_thinking=4000ms (closed by tool_call and done without leaking), got %dms (%+v)", leakThinkingMs, leakCats)
	}
}

func TestAutoTrimPostTransitionDwellAndEndOfTakeHoldBeat(t *testing.T) {
	t.Parallel()
	// Reproduce the Wave 3A appearance.mp4 pattern: a fast tool call, view_switch,
	// and ai_done followed by long idle/static spans through EOF.
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_dwell",
		DurationMediaMs: 24000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 1000, Type: "tool_start", Zone: "workspace", RunID: "r1", Tool: "edzet_update_appearance"},
		{Seq: 2, TMs: 1020, Type: "tool_end", Zone: "workspace", RunID: "r1", Tool: "edzet_update_appearance"},
		// 5s idle gap after tool_end
		{Seq: 3, TMs: 6000, Type: "view_switch", Zone: "workspace", Label: "open_document"},
		// 5s idle gap after view_switch
		{Seq: 4, TMs: 11000, Type: "ai_response", Zone: "chat", RunID: "r1"},
		{Seq: 5, TMs: 14000, Type: "ai_done", Zone: "chat", RunID: "r1"},
		// 10s idle tail after ai_done -> EOF at 24000ms
	}
	// Even if visual static spans cover the entire clip, dwell and end-of-take hold must be preserved.
	staticSpans := []StaticSpan{{StartMs: 0, EndMs: 24000}}

	trimmed := AutoTrimWithStaticSpans(meta, markers, DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs), AutoTrimOptions{
		Preset:          AutoTrimPresetPunchy,
		UseVisualStatic: boolPtr(true),
	}, staticSpans)

	assertKeptWindow := func(label string, startMs, endMs int64) {
		t.Helper()
		for _, seg := range trimmed.Segments {
			if seg.SrcEndMs <= startMs || seg.SrcStartMs >= endMs {
				continue
			}
			if seg.Action == ActionCut {
				t.Fatalf("%s [%d..%d] was cut by segment %+v (all=%+v)", label, startMs, endMs, seg, trimmed.Segments)
			}
		}
	}

	// Post-tool dwell: [1020..1770] (750ms)
	assertKeptWindow("post-tool_end dwell", 1020, 1020+postTransitionDwellMs)
	// Post-view_switch dwell: [6000..6750] (750ms)
	assertKeptWindow("post-view_switch dwell", 6000, 6000+postTransitionDwellMs)
	// Post-ai_response dwell: [11000..11750] (750ms)
	assertKeptWindow("post-ai_response dwell", 11000, 11000+postTransitionDwellMs)
	// Post-ai_done dwell: [14000..14750] (750ms)
	assertKeptWindow("post-ai_done dwell", 14000, 14000+postTransitionDwellMs)
	// End-of-take hold beat: [22800..24000] (1200ms)
	assertKeptWindow("end-of-take hold beat", meta.DurationMediaMs-endOfTakeHoldMs, meta.DurationMediaMs)

	// Verify the final segment itself is kept at 1x and spans at least 1200ms.
	last := trimmed.Segments[len(trimmed.Segments)-1]
	if last.Action != ActionKeep || last.SrcEndMs != meta.DurationMediaMs || last.SrcEndMs-last.SrcStartMs < endOfTakeHoldMs {
		t.Fatalf("expected final keep hold >= %dms, got %+v", endOfTakeHoldMs, last)
	}

	// Verify dead idle middle between ai_done+dwell and end-of-take hold IS still cut.
	hasTailIdleCut := false
	for _, seg := range trimmed.Segments {
		if seg.Action == ActionCut && seg.Reason == CategoryIdle && seg.SrcStartMs >= 14000+postTransitionDwellMs && seg.SrcEndMs <= meta.DurationMediaMs-endOfTakeHoldMs {
			hasTailIdleCut = true
		}
	}
	if !hasTailIdleCut {
		t.Fatalf("expected dead idle between ai_done dwell and end-of-take hold to be cut, got %+v", trimmed.Segments)
	}

	// Short take (< 1200ms) clamps end-of-take hold cleanly without panic or cuts.
	shortMeta := TakeMeta{TakeID: "rec_short_hold", DurationMediaMs: 900}
	shortTrimmed := AutoTrim(shortMeta, nil, DefaultCutsSpec(shortMeta.TakeID, shortMeta.DurationMediaMs), AutoTrimOptions{Preset: AutoTrimPresetDemo})
	if len(shortTrimmed.Segments) != 1 || shortTrimmed.Segments[0].Action != ActionKeep || shortTrimmed.Segments[0].SrcEndMs != 900 {
		t.Fatalf("expected short 900ms take fully kept, got %+v", shortTrimmed.Segments)
	}
}

func TestAutoTrimDemoPreset(t *testing.T) {
	t.Parallel()
	meta := TakeMeta{
		TakeID:          "rec_20261231_000000_demo",
		DurationMediaMs: 32000,
	}
	markers := []Marker{
		{Seq: 1, TMs: 500, Type: "typing_start", Zone: "chat"},
		{Seq: 2, TMs: 3500, Type: "typing_end", Zone: "chat"},
		{Seq: 3, TMs: 3600, Type: "ai_start", Zone: "chat", RunID: "r1"},
		{Seq: 4, TMs: 3700, Type: "ai_thinking_start", Zone: "chat", RunID: "r1"},
		{Seq: 5, TMs: 7700, Type: "tool_start", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_navigate"},
		{Seq: 6, TMs: 9700, Type: "tool_end", Zone: "workspace", RunID: "r1", Tool: "edzet_browser_navigate"},
		{Seq: 7, TMs: 11000, Type: "tool_start", Zone: "workspace", RunID: "r1", Tool: "edzet_edit_document"},
		{Seq: 8, TMs: 13000, Type: "tool_end", Zone: "workspace", RunID: "r1", Tool: "edzet_edit_document"},
		{Seq: 9, TMs: 14000, Type: "ai_response", Zone: "chat", RunID: "r1"},
		{Seq: 10, TMs: 15500, Type: "ai_done", Zone: "chat", RunID: "r1"},
		{Seq: 11, TMs: 19000, Type: "app_blur"},
		{Seq: 12, TMs: 23000, Type: "app_focus"},
		// Idle tail 23000..32000
	}

	cats := AnalyzeCategories(meta, markers, nil, AutoTrimOptions{Preset: AutoTrimPresetDemo})
	catByID := map[string]DetectedCategory{}
	for _, c := range cats {
		catByID[c.ID] = c
	}
	if catByID[CategoryTyping].DefaultAction != ActionSpeed || catByID[CategoryTyping].DefaultSpeed != 3.0 {
		t.Fatalf("demo typing defaults = %+v, want speed 3.0x", catByID[CategoryTyping])
	}
	if catByID[CategoryAIThinking].DefaultAction != ActionSpeed || catByID[CategoryAIThinking].DefaultSpeed != 6.0 {
		t.Fatalf("demo ai_thinking defaults = %+v, want speed 6.0x", catByID[CategoryAIThinking])
	}
	if catByID[CategoryAgentBrowsing].DefaultAction != ActionSpeed || catByID[CategoryAgentBrowsing].DefaultSpeed != 3.0 {
		t.Fatalf("demo agent_browsing defaults = %+v, want speed 3.0x", catByID[CategoryAgentBrowsing])
	}
	if catByID[CategoryAgentTools].DefaultAction != ActionSpeed || catByID[CategoryAgentTools].DefaultSpeed != 2.0 {
		t.Fatalf("demo agent_tools defaults = %+v, want speed 2.0x", catByID[CategoryAgentTools])
	}
	if catByID[CategoryIdle].DefaultAction != ActionCut || catByID[CategoryUnfocused].DefaultAction != ActionCut {
		t.Fatalf("demo idle/unfocused defaults = %+v / %+v, want cut", catByID[CategoryIdle], catByID[CategoryUnfocused])
	}

	trimmed := AutoTrim(meta, markers, DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs), AutoTrimOptions{Preset: AutoTrimPresetDemo})
	var sawTyping, sawThinking, sawBrowsing, sawTools, sawIdleCut, sawUnfocusedCut bool
	for _, seg := range trimmed.Segments {
		switch seg.Reason {
		case CategoryTyping:
			if seg.Action == ActionSpeed && seg.Speed == 3.0 {
				sawTyping = true
			}
		case CategoryAIThinking:
			if seg.Action == ActionSpeed && seg.Speed == 6.0 {
				sawThinking = true
			}
		case CategoryAgentBrowsing:
			if seg.Action == ActionSpeed && seg.Speed == 3.0 {
				sawBrowsing = true
			}
		case CategoryAgentTools:
			if seg.Action == ActionSpeed && seg.Speed == 2.0 {
				sawTools = true
			}
		case CategoryIdle:
			if seg.Action == ActionCut {
				sawIdleCut = true
			}
		case CategoryUnfocused:
			if seg.Action == ActionCut {
				sawUnfocusedCut = true
			}
		}
	}
	if !sawTyping || !sawThinking || !sawBrowsing || !sawTools || !sawIdleCut || !sawUnfocusedCut {
		t.Fatalf("demo preset missing expected segments (typing=%v think=%v browse=%v tools=%v idle=%v unfocus=%v): %+v",
			sawTyping, sawThinking, sawBrowsing, sawTools, sawIdleCut, sawUnfocusedCut, trimmed.Segments)
	}
	last := trimmed.Segments[len(trimmed.Segments)-1]
	if last.Action != ActionKeep || last.SrcEndMs-last.SrcStartMs < endOfTakeHoldMs {
		t.Fatalf("demo preset did not preserve %dms end-of-take hold beat: %+v", endOfTakeHoldMs, last)
	}
}

func TestExtractFramePNGEndOffsetAccuracy(t *testing.T) {
	t.Parallel()
	ff := ProbeFFmpeg()
	if !ff.Available {
		t.Skip("ffmpeg not available")
	}

	tmpDir := t.TempDir()
	videoPath := filepath.Join(tmpDir, "settle.mp4")
	outPNG := filepath.Join(tmpDir, "end.png")

	// Synthesize a 2.0s clip: pure red [0..1.80s] followed by pure emerald green [1.80s..2.00s].
	// With the old -250ms offset (1.75s) this landed on RED; with -80ms (1.92s) it lands on GREEN.
	cmd := exec.Command(ff.Path,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=0xff0000:s=320x200:r=30:d=1.80",
		"-f", "lavfi", "-i", "color=c=0x10b981:s=320x200:r=30:d=0.20",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0[v]",
		"-map", "[v]",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		videoPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthesize settle clip: %v (%s)", err, string(out))
	}

	res, err := ExtractFramePNG(context.Background(), videoPath, outPNG, 0, true)
	if err != nil {
		t.Fatalf("ExtractFramePNG(fromEnd=true): %v", err)
	}
	if res.Width != 320 || res.Height != 200 || res.Bytes <= 0 {
		t.Fatalf("unexpected frame result: %+v", res)
	}
	if res.AtMs < 1850 || res.AtMs > 1980 {
		t.Fatalf("expected fromEnd AtMs near 1920ms (-80ms), got %dms", res.AtMs)
	}

	f, err := os.Open(outPNG)
	if err != nil {
		t.Fatalf("open extracted png: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	r, g, b, _ := img.At(160, 100).RGBA()
	// Emerald green (0x10b981) has green >> red, whereas red (0xff0000) has red >> green.
	if g <= r {
		t.Fatalf("expected settled final emerald frame (G > R), got RGBA=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	// Verify -250ms fallback triggers cleanly when a low-fps clip's final frame PTS
	// precedes durMs-80ms (e.g. 10fps 1.0s clip whose last frame starts at 900ms).
	lowFPSPath := filepath.Join(tmpDir, "lowfps.mp4")
	lowFPSPNG := filepath.Join(tmpDir, "lowfps_end.png")
	lowCmd := exec.Command(ff.Path,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=0x10b981:s=320x200:r=10:d=1.0",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		lowFPSPath,
	)
	if out, err := lowCmd.CombinedOutput(); err != nil {
		t.Fatalf("synthesize low-fps clip: %v (%s)", err, string(out))
	}
	fbRes, err := ExtractFramePNG(context.Background(), lowFPSPath, lowFPSPNG, 0, true)
	if err != nil {
		t.Fatalf("ExtractFramePNG(low-fps fallback): %v", err)
	}
	if fbRes.Width != 320 || fbRes.Height != 200 || fbRes.Bytes <= 0 || fbRes.AtMs != 750 {
		t.Fatalf("expected -250ms fallback (AtMs=750) on 10fps 1s clip, got %+v", fbRes)
	}
}

func TestDetectStaticSpansLocalizedUIUpdateCalibration(t *testing.T) {
	t.Parallel()
	ff := ProbeFFmpeg()
	if !ff.Available {
		t.Skip("ffmpeg not available")
	}

	tmpDir := t.TempDir()
	store := NewStore(tmpDir)
	takeID := "rec_20261231_000000_calib"
	if _, err := store.CreateTake(takeID, TakeMeta{
		TakeID:          takeID,
		DurationMediaMs: 5500,
		Status:          TakeStatusReady,
	}); err != nil {
		t.Fatalf("CreateTake: %v", err)
	}
	rawPath, _ := store.RawMovPath(takeID)

	// Synthesize a realistic 1280x880 Edzet-sized clip:
	// - [0..2.5s]: dark backdrop with a small localized 220x44 animated typing/cell block (~0.85% of screen area)
	// - [2.5..5.5s]: 3.0s completely static screen (true idle)
	cmd := exec.Command(ff.Path,
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=0x0f172a:s=1280x880:r=15:d=2.5",
		"-f", "lavfi", "-i", "color=c=0xf8fafc:s=220x44:r=15:d=2.5",
		"-f", "lavfi", "-i", "color=c=0x0f172a:s=1280x880:r=15:d=3.0",
		"-filter_complex", "[0:v][1:v]overlay=x='900+mod(n*22,120)':y=780[active];[active][2:v]concat=n=2:v=1:a=0[v]",
		"-map", "[v]",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		rawPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthesize localized UI clip: %v (%s)", err, string(out))
	}

	// Seed a stale legacy cache (no version, old noise=0.003 flagging 100% static) and ensure it is invalidated!
	info, err := os.Stat(rawPath)
	if err != nil {
		t.Fatalf("stat raw: %v", err)
	}
	if err := store.SaveStaticSpansCache(takeID, staticSpansCache{
		RawSize:       info.Size(),
		RawModTimeNs:  info.ModTime().UnixNano(),
		MinDurationMs: 1200,
		Noise:         0.003,
		Spans:         []StaticSpan{{StartMs: 0, EndMs: 5500}},
	}); err != nil {
		t.Fatalf("SaveStaticSpansCache: %v", err)
	}

	analysis, err := DetectStaticSpans(context.Background(), store, takeID, 5500, 1200)
	if err != nil {
		t.Fatalf("DetectStaticSpans: %v", err)
	}
	if analysis.Cached {
		t.Fatal("expected legacy n=0.003 cache to be invalidated and recomputed")
	}
	if len(analysis.StaticSpans) == 0 {
		t.Fatalf("expected true idle tail [2500..5500] to be detected as static, got %+v", analysis)
	}
	for _, sp := range analysis.StaticSpans {
		if sp.StartMs < 2000 {
			t.Fatalf("localized desktop UI update [0..2500] was falsely flagged as static: %+v", analysis.StaticSpans)
		}
	}
	if analysis.TotalStaticMs < 2000 {
		t.Fatalf("expected >= 2000ms static idle tail detected, got %dms (%+v)", analysis.TotalStaticMs, analysis.StaticSpans)
	}
}
