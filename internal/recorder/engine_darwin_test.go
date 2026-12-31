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
