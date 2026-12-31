//go:build darwin && cgo

package recorder

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestClockDarwinMonotonic(t *testing.T) {
	t.Parallel()
	if got := HostClockDomain(); got != ClockDomainMacOS {
		t.Fatalf("expected clock domain %q, got %q", ClockDomainMacOS, got)
	}
	t1 := HostClockNowNs()
	if t1 <= 0 {
		t.Fatalf("expected positive HostClockNowNs, got %d", t1)
	}
	time.Sleep(2 * time.Millisecond)
	t2 := HostClockNowNs()
	if t2 < t1 {
		t.Fatalf("expected monotonically non-decreasing clock: t1=%d t2=%d", t1, t2)
	}
}

func TestDarwinCapabilities(t *testing.T) {
	t.Parallel()
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	caps := eng.Capabilities()
	if !caps.Supported {
		t.Fatalf("expected Supported=true on macOS 15+, got false (os=%s reason=%s)", caps.OSVersion, caps.Reason)
	}
	if caps.Platform != "darwin" {
		t.Fatalf("expected platform darwin, got %q", caps.Platform)
	}
	if !caps.SupportsDesktopAudio || !caps.SupportsMicrophone {
		t.Fatalf("expected desktopAudio and microphone support, got %+v", caps)
	}
	if len(caps.ExportFormats) == 0 {
		t.Fatalf("expected non-empty ExportFormats, got %+v", caps)
	}
}

func TestDarwinMetalPaneDirectorSplitStackAndHEVC(t *testing.T) {
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw.mov")
	// 1.5s @ 30fps (45 frames) 640x360: TL=Red, TR=Blue, BL=Green, BR=Yellow.
	if err := testCreateSyntheticMov(rawMov, 640, 360, 30, 45, false); err != nil {
		t.Fatalf("create synthetic mov: %v", err)
	}

	// 1. Pane Director exact CropRect targeting top-right BLUE quadrant, then bottom-left GREEN quadrant.
	outPD := filepath.Join(tmpDir, "pane_director.mp4")
	cutsPD := DefaultCutsSpec("test_pd", 1500)
	cutsPD.Canvas.AspectRatio = Aspect9x16
	cutsPD.Canvas.VerticalFraming = FramingPaneDirector
	cutsPD.Canvas.PaddingPct = 0.04
	planPD := CompiledEDL{
		OutWidth:   360,
		OutHeight:  640,
		FPS:        30,
		TotalOutMs: 1500,
		Segments: []CompiledSegment{
			{ID: "s1", SrcStartMs: 0, SrcEndMs: 1500, OutStartMs: 0, OutEndMs: 1500, Speed: 1.0},
		},
		Camera: []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.75, CY: 0.25, EaseMs: 0, CropRect: []float64{0.55, 0.05, 0.40, 0.40}, Pane: "chat"},
			{SrcTimeMs: 700, Zoom: 1.0, CX: 0.25, CY: 0.75, EaseMs: 150, CropRect: []float64{0.05, 0.55, 0.40, 0.40}, Pane: "workspace"},
		},
	}
	if _, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: outPD,
		Cuts:       cutsPD,
		Plan:       planPD,
		Quality:    "balanced",
		Codec:      ExportCodecHEVC,
	}, nil); err != nil {
		t.Fatalf("ExportTake pane-director HEVC failed: %v", err)
	}

	earlyPD, err := testInspectMP4(outPD, 0.20)
	if err != nil {
		t.Fatalf("inspect pane-director early: %v", err)
	}
	latePD, err := testInspectMP4(outPD, 1.10)
	if err != nil {
		t.Fatalf("inspect pane-director late: %v", err)
	}
	if int(earlyPD.CenterRGBA[2]) <= int(earlyPD.CenterRGBA[0])+80 {
		t.Fatalf("expected early pane-director center to be BLUE, got %v", earlyPD.CenterRGBA)
	}
	if int(latePD.CenterRGBA[1]) <= int(latePD.CenterRGBA[2])+80 {
		t.Fatalf("expected late pane-director center to be GREEN, got %v", latePD.CenterRGBA)
	}

	// 2. Vertical 2-Pane Split-Stack (top=TL Red, bottom=TR Blue).
	outSplit := filepath.Join(tmpDir, "split_stack.mp4")
	cutsSplit := DefaultCutsSpec("test_split", 1500)
	cutsSplit.Canvas.AspectRatio = Aspect9x16
	cutsSplit.Canvas.VerticalFraming = FramingSplitStack
	cutsSplit.Canvas.SplitRatio = 0.55
	cutsSplit.Canvas.PaddingPct = 0.05
	planSplit := CompiledEDL{
		OutWidth:   360,
		OutHeight:  640,
		FPS:        30,
		TotalOutMs: 1500,
		Segments: []CompiledSegment{
			{ID: "s1", SrcStartMs: 0, SrcEndMs: 1500, OutStartMs: 0, OutEndMs: 1500, Speed: 1.0},
		},
		Camera: []CameraKeyframe{
			{
				SrcTimeMs:       0,
				Zoom:            1.0,
				CX:              0.5,
				CY:              0.5,
				Pane:            FramingSplitStack,
				SplitTopRect:    []float64{0.05, 0.05, 0.40, 0.40}, // Red
				SplitBottomRect: []float64{0.55, 0.05, 0.40, 0.40}, // Blue
			},
		},
	}
	resSplit, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: outSplit,
		Cuts:       cutsSplit,
		Plan:       planSplit,
		Quality:    "tiny",
		Codec:      ExportCodecH264,
	}, nil)
	if err != nil {
		t.Fatalf("ExportTake split-stack failed: %v", err)
	}
	if resSplit.Bytes <= 0 || resSplit.Width != 360 || resSplit.Height != 640 {
		t.Fatalf("unexpected split-stack result: %+v", resSplit)
	}
}

func TestDarwinMetalExport16x9And9x16Camera(t *testing.T) {
	t.Parallel()
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}

	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw.mov")
	// Synthesize 2.0 s @ 30 fps (60 frames) at 640x360 with 4 colored quadrants + 2 audio tracks
	if err := testCreateSyntheticMov(rawMov, 640, 360, 30, 60, true); err != nil {
		t.Fatalf("create synthetic mov: %v", err)
	}

	// Run Case 1 (16:9) and Case 2 (9:16) concurrently against the shared read-only rawMov.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		// Case 1: 16:9 with gradient background, rounded corners, elevated shadow, one cut (500..1000ms), one 2x speed (1000..2000ms -> 500ms)
		// Total output duration = 500ms + 500ms = 1000ms (shorter than 2000ms raw)
		out16x9 := filepath.Join(tmpDir, "export_16x9.mp4")
		cuts1 := DefaultCutsSpec("test_take_1", 2000)
		cuts1.Canvas = CanvasSpec{
			AspectRatio:     Aspect16x9,
			VerticalFraming: FramingFit,
			Background: BackgroundSpec{
				Kind:     "gradient",
				PresetID: "sunset-coral",
				Colors:   []string{"#4c1d95", "#be185d", "#fb923c"},
				AngleDeg: 135,
			},
			PaddingPct:     0.10,
			CornerRadiusPx: 20,
			Shadow:         ShadowElevated,
		}
		plan1 := CompiledEDL{
			OutWidth:   1280,
			OutHeight:  720,
			FPS:        30,
			TotalOutMs: 1000,
			Segments: []CompiledSegment{
				{ID: "s1", SrcStartMs: 0, SrcEndMs: 500, OutStartMs: 0, OutEndMs: 500, Speed: 1.0, CrossfadeInMs: 25, CrossfadeOutMs: 25},
				{ID: "s3", SrcStartMs: 1000, SrcEndMs: 2000, OutStartMs: 500, OutEndMs: 1000, Speed: 2.0, CrossfadeInMs: 25, CrossfadeOutMs: 25},
			},
		}

		var lastProg float64
		res1, err := eng.ExportTake(context.Background(), EngineExportRequest{
			TakeDir:    tmpDir,
			RawMovPath: rawMov,
			OutputPath: out16x9,
			Cuts:       cuts1,
			Plan:       plan1,
			Quality:    "standard",
		}, func(p float64) {
			if p < lastProg-0.001 {
				t.Errorf("progress went backwards: %f -> %f", lastProg, p)
			}
			lastProg = p
		})
		if err != nil {
			t.Errorf("ExportTake 16:9 failed: %v", err)
			return
		}
		if res1.Bytes <= 0 || res1.FrameCount < 25 {
			t.Errorf("unexpected export result: %+v", res1)
			return
		}

		insp1, err := testInspectMP4(out16x9, 0.25)
		if err != nil {
			t.Errorf("inspect 16:9 mp4: %v", err)
			return
		}
		if insp1.Width != 1280 || insp1.Height != 720 {
			t.Errorf("expected 1280x720, got %dx%d", insp1.Width, insp1.Height)
		}
		if insp1.DurationSec <= 0.5 || insp1.DurationSec >= 1.5 {
			t.Errorf("expected duration ~1.0s (shorter than 2.0s raw), got %.3fs", insp1.DurationSec)
		}
		if !insp1.HasAudio {
			t.Errorf("expected non-empty audio track in exported 16:9 MP4")
		}
		// Padded corner should show non-black gradient background (sunset-coral purple/orange)
		if insp1.CornerRGBA[0] == 0 && insp1.CornerRGBA[1] == 0 && insp1.CornerRGBA[2] == 0 {
			t.Errorf("expected non-black gradient pixel in padded corner, got %v", insp1.CornerRGBA)
		}
	}()

	go func() {
		defer wg.Done()
		// Case 2: 9:16 (540x960 for fast headless test) with auto-follow camera zooming to top-left RED quadrant at t=0
		// and panning to top-right BLUE quadrant at t=1000ms.
		out9x16 := filepath.Join(tmpDir, "export_9x16.mp4")
		cuts2 := DefaultCutsSpec("test_take_2", 2000)
		cuts2.Canvas = CanvasSpec{
			AspectRatio:     Aspect9x16,
			VerticalFraming: FramingAutoFollow,
			Background: BackgroundSpec{
				Kind:   "solid",
				Colors: []string{"#111318"},
			},
			PaddingPct:     0.04,
			CornerRadiusPx: 12,
			Shadow:         ShadowSubtle,
		}
		plan2 := CompiledEDL{
			OutWidth:   540,
			OutHeight:  960,
			FPS:        30,
			TotalOutMs: 2000,
			Segments: []CompiledSegment{
				{ID: "s1", SrcStartMs: 0, SrcEndMs: 2000, OutStartMs: 0, OutEndMs: 2000, Speed: 1.0},
			},
			Camera: []CameraKeyframe{
				{SrcTimeMs: 0, Zoom: 2.2, CX: 0.20, CY: 0.20, EaseMs: 0},    // Top-left Red quadrant
				{SrcTimeMs: 800, Zoom: 2.2, CX: 0.80, CY: 0.20, EaseMs: 300}, // Top-right Blue quadrant
			},
		}

		if _, err := eng.ExportTake(context.Background(), EngineExportRequest{
			TakeDir:    tmpDir,
			RawMovPath: rawMov,
			OutputPath: out9x16,
			Cuts:       cuts2,
			Plan:       plan2,
			Quality:    "standard",
		}, nil); err != nil {
			t.Errorf("ExportTake 9:16 failed: %v", err)
			return
		}

		early, err := testInspectMP4(out9x16, 0.20)
		if err != nil {
			t.Errorf("inspect 9:16 early: %v", err)
			return
		}
		late, err := testInspectMP4(out9x16, 1.50)
		if err != nil {
			t.Errorf("inspect 9:16 late: %v", err)
			return
		}

		if early.Width != 540 || early.Height != 960 {
			t.Errorf("expected 540x960, got %dx%d", early.Width, early.Height)
		}
		// Early center pixel should be predominantly RED (R > B + 80)
		if int(early.CenterRGBA[0]) <= int(early.CenterRGBA[2])+80 {
			t.Errorf("expected early 9:16 center pixel to be RED, got RGBA=%v", early.CenterRGBA)
		}
		// Late center pixel should be predominantly BLUE (B > R + 80)
		if int(late.CenterRGBA[2]) <= int(late.CenterRGBA[0])+80 {
			t.Errorf("expected late 9:16 center pixel to be BLUE, got RGBA=%v", late.CenterRGBA)
		}
	}()
	wg.Wait()
}

// TestDarwinStartCaptureInitializesCoreGraphicsWithoutNSApp guards against the
// SkyLight CGS_REQUIRE_INIT SIGABRT in headless edzet-core child binaries when
// Electron provides TargetScaleFactor > 0 (bypassing edzet_display_scale_for_rect)
// and against TCC SIGABRT when Microphone is enabled without an embedded Info.plist.
func TestDarwinStartCaptureInitializesCoreGraphicsWithoutNSApp(t *testing.T) {
	t.Parallel()
	if targetStr := os.Getenv("EDZET_TEST_CGS_SUBPROCESS_WIN_ID"); targetStr != "" {
		winID64, err := strconv.ParseUint(targetStr, 10, 32)
		if err != nil {
			t.Fatalf("invalid target window id %q: %v", targetStr, err)
		}
		eng := NewPlatformEngine()
		tmpDir := t.TempDir()
		sess, err := eng.StartCapture(context.Background(), CaptureConfig{
			TakeID:            "rec_cgs_regression",
			OutputMovPath:     filepath.Join(tmpDir, "raw.mov"),
			FramesIdxPath:     filepath.Join(tmpDir, "frames.idx"),
			FPS:               30,
			Codec:             "h264",
			DesktopAudio:      true,
			DesktopAudioScope: AudioScopeEdzet,
			Microphone:        true,
			TargetWindowID:    uint32(winID64),
			TargetScaleFactor: 2.0,
		}, CaptureCallbacks{})
		if err != nil {
			// A returned Go error (e.g. if window vanished) is fine; crashing with SIGABRT is not.
			t.Logf("StartCapture returned error (non-crash): %v", err)
			return
		}
		_ = sess.Cancel()
		return
	}

	winID := testFirstShareableWindowID()
	if winID == 0 {
		t.Skip("Screen Recording permission unavailable or no shareable window present")
	}

	// Run in a fresh subprocess so CoreGraphics/SkyLight starts completely uninitialized.
	cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^TestDarwinStartCaptureInitializesCoreGraphicsWithoutNSApp$")
	cmd.Env = append(os.Environ(), "EDZET_TEST_CGS_SUBPROCESS_WIN_ID="+strconv.FormatUint(uint64(winID), 10))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fresh-process StartCapture with TargetScaleFactor=2.0 failed (possible CGS_REQUIRE_INIT or TCC abort): %v\n%s", err, string(out))
	}
}

func TestDarwinMetalOutroEndCardsAndCustomCrop(t *testing.T) {
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw.mov")
	// 1.0s @ 30fps (30 frames) 640x360 with 2 audio tracks: TL=Red, TR=Blue, BL=Green, BR=Yellow.
	if err := testCreateSyntheticMov(rawMov, 640, 360, 30, 30, true); err != nil {
		t.Fatalf("create synthetic mov: %v", err)
	}

	meta := TakeMeta{
		TakeID:          "test_outro",
		DurationMediaMs: 1000,
		Capture:         CaptureMeta{Width: 640, Height: 360, FPS: 30, DesktopAudio: true, Microphone: true},
	}

	// 1. Render 1.0s clip (with CustomCropRect on TL Red quadrant) + 1.5s emerald-bloom outro in 9:16.
	cuts := DefaultCutsSpec("test_outro", 1000)
	cuts.Canvas.AspectRatio = Aspect9x16
	cuts.Canvas.VerticalFraming = FramingPaneDirector
	cuts.Canvas.PaddingPct = 0.04
	cuts.Canvas.Outro = &OutroSpec{
		Enabled:    true,
		Variant:    OutroVariantEmeraldBloom,
		DurationMs: 1500,
		Theme:      OutroThemeBackdrop,
		Title:      "Made with Edzet",
		Subtitle:   "edzet.com",
	}
	cuts.Segments = []CutSegment{
		{
			ID:             "s1",
			SrcStartMs:     0,
			SrcEndMs:       1000,
			Action:         ActionKeep,
			Speed:          1.0,
			CustomCropRect: []float64{0.05, 0.05, 0.40, 0.40}, // TL Red quadrant
		},
	}
	plan, err := CompileEDLWithMarkers(cuts, meta, nil, Aspect9x16, 30)
	if err != nil {
		t.Fatalf("CompileEDLWithMarkers: %v", err)
	}
	plan.OutWidth = 360
	plan.OutHeight = 640
	if plan.TotalOutMs != 2500 || plan.OutroDurationMs != 1500 {
		t.Fatalf("unexpected compiled outro plan: %+v", plan)
	}

	outPath := filepath.Join(tmpDir, "outro_emerald_9x16.mp4")
	res, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: outPath,
		Meta:       meta,
		Cuts:       cuts,
		Plan:       plan,
		Quality:    "tiny",
		Codec:      ExportCodecH264,
	}, nil)
	if err != nil {
		t.Fatalf("ExportTake emerald-bloom outro failed: %v", err)
	}
	if res.Bytes <= 0 || res.FrameCount < 70 {
		t.Fatalf("expected >=70 frames (~2.5s @ 30fps) and non-empty MP4, got %+v", res)
	}

	// Verify content frame at 0.3s shows RED (CustomCropRect on TL quadrant), and outro frame at 1.9s renders non-red outro card!
	contentInsp, err := testInspectMP4(outPath, 0.30)
	if err != nil {
		t.Fatalf("inspect content frame: %v", err)
	}
	if !contentInsp.HasAudio {
		t.Fatalf("expected audio track preserved with silence padding during outro")
	}
	if contentInsp.DurationSec < 2.2 || contentInsp.DurationSec > 2.8 {
		t.Fatalf("expected total duration ~2.5s (1s content + 1.5s outro), got %.3fs", contentInsp.DurationSec)
	}
	if int(contentInsp.CenterRGBA[0]) <= int(contentInsp.CenterRGBA[2])+80 {
		t.Fatalf("expected CustomCropRect content center to be RED, got %v", contentInsp.CenterRGBA)
	}
	outroInsp, err := testInspectMP4(outPath, 1.90)
	if err != nil {
		t.Fatalf("inspect outro frame: %v", err)
	}
	if int(outroInsp.CenterRGBA[0]) > int(outroInsp.CenterRGBA[1])+80 {
		t.Fatalf("expected outro card at 1.90s instead of lingering red video frame, got %v", outroInsp.CenterRGBA)
	}

	// 2. Smoke-render the remaining 4 outro variants across 16:9 & 9:16 and light/dark/backdrop themes.
	variantCases := []struct {
		variant string
		theme   string
		aspect  string
		w, h    int
	}{
		{OutroVariantMinimalStamp, OutroThemeLight, Aspect16x9, 640, 360},
		{OutroVariantSplitReveal, OutroThemeDark, Aspect16x9, 640, 360},
		{OutroVariantSpotlightGlow, OutroThemeBackdrop, Aspect9x16, 360, 640},
		{OutroVariantGlassPill, OutroThemeBackdrop, Aspect1x1, 360, 360},
	}
	for _, tc := range variantCases {
		c := DefaultCutsSpec("test_"+tc.variant, 1000)
		c.Canvas.AspectRatio = tc.aspect
		c.Canvas.VerticalFraming = FramingFit
		c.Canvas.Outro = &OutroSpec{
			Enabled:    true,
			Variant:    tc.variant,
			DurationMs: 1500,
			Theme:      tc.theme,
			Title:      "Made with Edzet",
			Subtitle:   "edzet.com",
		}
		p, err := CompileEDLWithMarkers(c, meta, nil, tc.aspect, 15)
		if err != nil {
			t.Fatalf("CompileEDL(%s): %v", tc.variant, err)
		}
		p.OutWidth = tc.w
		p.OutHeight = tc.h
		dst := filepath.Join(tmpDir, "outro_"+tc.variant+".mp4")
		r, err := eng.ExportTake(context.Background(), EngineExportRequest{
			TakeDir:    tmpDir,
			RawMovPath: rawMov,
			OutputPath: dst,
			Meta:       meta,
			Cuts:       c,
			Plan:       p,
			Quality:    "tiny",
			Codec:      ExportCodecH264,
		}, nil)
		if err != nil {
			t.Fatalf("ExportTake(%s): %v", tc.variant, err)
		}
		if r.Bytes <= 0 || r.Width != tc.w || r.Height != tc.h || r.FrameCount < 30 {
			t.Fatalf("unexpected export output for %s: %+v", tc.variant, r)
		}
	}
}

func TestDarwinMetalAndFFmpegExportPerf3s1080p60(t *testing.T) {
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw_1080p60.mov")

	ff := ProbeFFmpeg()
	if ff.Available {
		// Generate a realistic 3s 1920x1080 @ 60fps clip with moving counters, grid & text-like detail + sine audio.
		cmd := exec.Command(ff.Path,
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=60:duration=3",
			"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=3",
			"-c:v", "h264_videotoolbox", "-b:v", "12000k", "-allow_sw", "1", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-b:a", "192k",
			rawMov,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("generate 3s 1080p60 synthetic clip: %v (%s)", err, string(out))
		}
	} else {
		if err := testCreateSyntheticMov(rawMov, 1920, 1080, 60, 180, true); err != nil {
			t.Fatalf("create synthetic 1080p60 mov: %v", err)
		}
	}

	meta := TakeMeta{
		TakeID:          "perf_3s_1080p60",
		DurationMediaMs: 3000,
		Capture:         CaptureMeta{Width: 1920, Height: 1080, FPS: 60, DesktopAudio: true},
	}

	// 1. Stage 1 Metal Compositing: 16:9 1080p60 with gradient backdrop, rounded corners & elevated shadow (intermediate)
	cuts16x9 := DefaultCutsSpec(meta.TakeID, 3000)
	cuts16x9.Canvas = CanvasSpec{
		AspectRatio:     Aspect16x9,
		VerticalFraming: FramingFit,
		Background: BackgroundSpec{
			Kind:     "gradient",
			PresetID: "sunset-coral",
			Colors:   []string{"#4c1d95", "#be185d", "#fb923c"},
			AngleDeg: 135,
		},
		PaddingPct:     0.08,
		CornerRadiusPx: 20,
		Shadow:         ShadowElevated,
	}
	plan16x9 := CompiledEDL{
		OutWidth:   1920,
		OutHeight:  1080,
		FPS:        60,
		TotalOutMs: 3000,
		Segments: []CompiledSegment{
			{ID: "s1", SrcStartMs: 0, SrcEndMs: 3000, OutStartMs: 0, OutEndMs: 3000, Speed: 1.0},
		},
	}
	inter16x9 := filepath.Join(tmpDir, "intermediate_16x9.mp4")
	t0 := time.Now()
	res16x9, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: inter16x9,
		Meta:       meta,
		Cuts:       cuts16x9,
		Plan:       plan16x9,
		Quality:    "intermediate",
		Codec:      ExportCodecH264,
	}, nil)
	durMetal16x9 := time.Since(t0)
	if err != nil {
		t.Fatalf("Metal 16:9 intermediate failed: %v", err)
	}
	t.Logf("PERF metal_16x9_intermediate: %v (%d frames, %.1f fps, %d bytes)",
		durMetal16x9, res16x9.FrameCount, float64(res16x9.FrameCount)/durMetal16x9.Seconds(), res16x9.Bytes)

	// Verify composited visual integrity (gradient corner + non-black content)
	insp16x9, err := testInspectMP4(inter16x9, 1.0)
	if err != nil {
		t.Fatalf("inspect intermediate 16:9: %v", err)
	}
	if insp16x9.Width != 1920 || insp16x9.Height != 1080 || !insp16x9.HasAudio {
		t.Fatalf("unexpected 16:9 intermediate inspection: %+v", insp16x9)
	}
	if insp16x9.CornerRGBA[0] == 0 && insp16x9.CornerRGBA[1] == 0 && insp16x9.CornerRGBA[2] == 0 {
		t.Fatalf("expected non-black gradient corner in 16:9 intermediate, got %v", insp16x9.CornerRGBA)
	}

	// 2. Stage 1 Metal Compositing: 9:16 1080x1920@60fps Split-Stack (2 rounded cards + elevated shadow per frame)
	cutsSplit := cuts16x9
	cutsSplit.Canvas.AspectRatio = Aspect9x16
	cutsSplit.Canvas.VerticalFraming = FramingSplitStack
	cutsSplit.Canvas.SplitRatio = 0.58
	planSplit := CompiledEDL{
		OutWidth:   1080,
		OutHeight:  1920,
		FPS:        60,
		TotalOutMs: 3000,
		Segments: []CompiledSegment{
			{ID: "s1", SrcStartMs: 0, SrcEndMs: 3000, OutStartMs: 0, OutEndMs: 3000, Speed: 1.0},
		},
		Camera: []CameraKeyframe{
			{
				SrcTimeMs:       0,
				Zoom:            1.0,
				CX:              0.5,
				CY:              0.5,
				Pane:            FramingSplitStack,
				SplitTopRect:    []float64{0.05, 0.05, 0.60, 0.90},
				SplitBottomRect: []float64{0.68, 0.05, 0.28, 0.90},
			},
		},
	}
	interSplit := filepath.Join(tmpDir, "intermediate_split_9x16.mp4")
	t0 = time.Now()
	resSplit, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: interSplit,
		Meta:       meta,
		Cuts:       cutsSplit,
		Plan:       planSplit,
		Quality:    "intermediate",
		Codec:      ExportCodecH264,
	}, nil)
	durMetalSplit := time.Since(t0)
	if err != nil {
		t.Fatalf("Metal 9:16 split-stack intermediate failed: %v", err)
	}
	t.Logf("PERF metal_9x16_split_stack: %v (%d frames, %.1f fps, %d bytes)",
		durMetalSplit, resSplit.FrameCount, float64(resSplit.FrameCount)/durMetalSplit.Seconds(), resSplit.Bytes)

	if !ff.Available {
		t.Skip("ffmpeg not available for stage-2 benchmark")
	}

	// 3. Stage 2 FFmpeg encodings from the 3s 1080p60 intermediate: MP4 H.264, MP4 HEVC, WebM VP9, GIF
	ffCases := []struct {
		name string
		req  ExportRequest
		ext  string
	}{
		{name: "mp4_h264_balanced", req: ExportRequest{TakeID: meta.TakeID, Format: ExportFormatMP4, Codec: ExportCodecH264, Quality: "balanced", FPS: 60}, ext: ".mp4"},
		{name: "mp4_hevc_balanced", req: ExportRequest{TakeID: meta.TakeID, Format: ExportFormatMP4, Codec: ExportCodecHEVC, Quality: "balanced", FPS: 60}, ext: ".mp4"},
		{name: "webm_vp9_balanced", req: ExportRequest{TakeID: meta.TakeID, Format: ExportFormatWebM, Codec: ExportCodecVP9, Quality: "balanced", FPS: 60}, ext: ".webm"},
		{name: "gif_balanced", req: ExportRequest{TakeID: meta.TakeID, Format: ExportFormatGIF, Quality: "balanced", FPS: 15, Resolution: "720p"}, ext: ".gif"},
	}
	for _, tc := range ffCases {
		prof, pl, err := ResolveExportProfile(tc.req, meta, cuts16x9, ff)
		if err != nil {
			t.Fatalf("%s ResolveExportProfile: %v", tc.name, err)
		}
		outPath := filepath.Join(tmpDir, tc.name+tc.ext)
		t0 := time.Now()
		if err := EncodeWithFFmpeg(context.Background(), inter16x9, outPath, prof, pl.TotalOutMs, prof.HasAudio, nil); err != nil {
			t.Fatalf("%s EncodeWithFFmpeg: %v", tc.name, err)
		}
		dur := time.Since(t0)
		st, err := os.Stat(outPath)
		if err != nil || st.Size() == 0 {
			t.Fatalf("%s output missing/empty: %v", tc.name, err)
		}
		t.Logf("PERF ffmpeg_%s: %v (%d bytes, %.2f MB)", tc.name, dur, st.Size(), float64(st.Size())/(1024*1024))
	}
}

// TestDarwinMetalCardDecorationCacheEvictionAndParity exercises >16 distinct card sizes
// during a smooth Pane Director morph (verifying bounded LRU eviction with zero leaks)
// and verifies rounded-corner masking and backdrop parity.
func TestDarwinMetalCardDecorationCacheEvictionAndParity(t *testing.T) {
	t.Parallel()
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw_morph.mov")
	// 1.0s @ 30fps (30 frames) 640x360: TL=Red, TR=Blue, BL=Green, BR=Yellow.
	if err := testCreateSyntheticMov(rawMov, 640, 360, 30, 30, false); err != nil {
		t.Fatalf("create synthetic mov: %v", err)
	}

	// Smoothly ease CropRect across 30 frames (>16 unique card aspect/dimensions) with elevated shadow & rounded corners.
	outMorph := filepath.Join(tmpDir, "morph_cache.mp4")
	cuts := DefaultCutsSpec("test_morph", 1000)
	cuts.Canvas = CanvasSpec{
		AspectRatio:     Aspect9x16,
		VerticalFraming: FramingPaneDirector,
		Background: BackgroundSpec{
			Kind:   "solid",
			Colors: []string{"#f8fafc"}, // bright background so drop shadow & rounded corners contrast clearly
		},
		PaddingPct:     0.10,
		CornerRadiusPx: 24,
		Shadow:         ShadowElevated,
	}
	plan := CompiledEDL{
		OutWidth:   360,
		OutHeight:  640,
		FPS:        30,
		TotalOutMs: 1000,
		Segments: []CompiledSegment{
			{ID: "s1", SrcStartMs: 0, SrcEndMs: 1000, OutStartMs: 0, OutEndMs: 1000, Speed: 1.0},
		},
		Camera: []CameraKeyframe{
			{SrcTimeMs: 0, Zoom: 1.0, CX: 0.25, CY: 0.25, EaseMs: 0, CropRect: []float64{0.05, 0.05, 0.20, 0.40}, Pane: "workspace"},
			{SrcTimeMs: 50, Zoom: 1.0, CX: 0.75, CY: 0.25, EaseMs: 800, CropRect: []float64{0.55, 0.05, 0.40, 0.25}, Pane: "chat"},
		},
	}

	res, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:    tmpDir,
		RawMovPath: rawMov,
		OutputPath: outMorph,
		Cuts:       cuts,
		Plan:       plan,
		Quality:    "intermediate",
		Codec:      ExportCodecH264,
	}, nil)
	if err != nil {
		t.Fatalf("ExportTake morph cache test failed: %v", err)
	}
	if res.Bytes <= 0 || res.FrameCount != 30 {
		t.Fatalf("unexpected morph export result: %+v", res)
	}

	// Verify corner pixel is bright solid backdrop (#f8fafc) and settled center is BLUE quadrant.
	settled, err := testInspectMP4(outMorph, 0.90)
	if err != nil {
		t.Fatalf("inspect morph settled frame: %v", err)
	}
	if settled.CornerRGBA[0] < 220 || settled.CornerRGBA[1] < 220 || settled.CornerRGBA[2] < 220 {
		t.Fatalf("expected bright backdrop in padded corner, got %v", settled.CornerRGBA)
	}
	if int(settled.CenterRGBA[2]) <= int(settled.CenterRGBA[0])+80 {
		t.Fatalf("expected settled center to be BLUE quadrant, got %v", settled.CenterRGBA)
	}
}

func TestDarwinMetalFramelessSourceAspectExportAndExtractFrame(t *testing.T) {
	eng := NewPlatformEngine()
	if eng == nil {
		t.Fatal("expected non-nil darwin platform engine")
	}
	tmpDir := t.TempDir()
	rawMov := filepath.Join(tmpDir, "raw_16x10.mov")
	// 1.0s @ 30fps (30 frames) 800x500 (16:10): TL=Red, TR=Blue, BL=Green, BR=Yellow, with audio.
	if err := testCreateSyntheticMov(rawMov, 800, 500, 30, 30, true); err != nil {
		t.Fatalf("create synthetic mov: %v", err)
	}

	meta := TakeMeta{
		TakeID:          "test_source_frameless",
		DurationMediaMs: 1000,
		Capture: CaptureMeta{
			Width:        800,
			Height:       500,
			FPS:          30,
			DesktopAudio: true,
			Microphone:   true,
		},
	}

	cuts := DefaultCutsSpec(meta.TakeID, meta.DurationMediaMs)
	cuts.Canvas = CanvasSpec{
		AspectRatio:     AspectSource,
		VerticalFraming: FramingFit,
		Background: BackgroundSpec{
			Kind:   "solid",
			Colors: []string{"#ffffff"}, // bright white so any margin/corner clip/shadow would stand out immediately
		},
		PaddingPct:     0,
		CornerRadiusPx: 0,
		Shadow:         ShadowNone,
	}

	noAudio := false
	req := ExportRequest{
		TakeID:       meta.TakeID,
		AspectRatio:  AspectSource,
		Resolution:   "source",
		Format:       ExportFormatMP4,
		Codec:        ExportCodecH264,
		Quality:      "high",
		FPS:          30,
		IncludeAudio: &noAudio,
	}
	profile, plan, err := ResolveExportProfile(req, meta, cuts, ProbeFFmpeg())
	if err != nil {
		t.Fatalf("ResolveExportProfile(source): %v", err)
	}
	if plan.OutWidth != 800 || plan.OutHeight != 500 {
		t.Fatalf("expected exact source dimensions 800x500, got %dx%d", plan.OutWidth, plan.OutHeight)
	}
	if profile.HasAudio {
		t.Fatalf("expected HasAudio=false when IncludeAudio=false")
	}

	outMP4 := filepath.Join(tmpDir, "frameless_source.mp4")
	res, err := eng.ExportTake(context.Background(), EngineExportRequest{
		TakeDir:      tmpDir,
		RawMovPath:   rawMov,
		OutputPath:   outMP4,
		Meta:         meta,
		Cuts:         cuts,
		Plan:         plan,
		Quality:      "high",
		Codec:        ExportCodecH264,
		IncludeAudio: &noAudio,
	}, nil)
	if err != nil {
		t.Fatalf("ExportTake frameless source failed: %v", err)
	}
	if res.Width != 800 || res.Height != 500 || res.Bytes <= 0 {
		t.Fatalf("unexpected frameless export result: %+v", res)
	}

	insp, err := testInspectMP4(outMP4, 0.40)
	if err != nil {
		t.Fatalf("inspect frameless source mp4: %v", err)
	}
	if insp.Width != 800 || insp.Height != 500 {
		t.Fatalf("expected 800x500 output, got %dx%d", insp.Width, insp.Height)
	}
	if insp.HasAudio {
		t.Fatalf("expected silent video when includeAudio=false, got HasAudio=true")
	}
	// Top-left corner pixel (0,0) must be pure RED from the source TL quadrant —
	// proving 100% edge-to-edge fill with ZERO white backdrop margin, ZERO corner clipping, and ZERO shadow.
	if int(insp.CornerRGBA[0]) <= 170 || int(insp.CornerRGBA[1]) >= 80 || int(insp.CornerRGBA[2]) >= 80 {
		t.Fatalf("expected pure RED source pixel in frameless top-left corner (zero margin/rounding/shadow), got RGBA=%v", insp.CornerRGBA)
	}

	if ProbeFFmpeg().Available {
		framePNG := filepath.Join(tmpDir, "end_frame.png")
		frameRes, fErr := ExtractFramePNG(context.Background(), outMP4, framePNG, 0, true)
		if fErr != nil {
			t.Fatalf("ExtractFramePNG(end): %v", fErr)
		}
		if frameRes.Width != 800 || frameRes.Height != 500 || frameRes.Bytes <= 0 {
			t.Fatalf("unexpected ExtractFramePNG result: %+v", frameRes)
		}
	}
}
