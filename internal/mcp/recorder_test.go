package mcp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"edzet/internal/ai"
	"edzet/internal/app"
	"edzet/internal/plugins"
	"edzet/internal/recorder"
	"edzet/internal/skills"
	"edzet/internal/store"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTestRecorderSession struct{}

func (s *mcpTestRecorderSession) Pause() error  { return nil }
func (s *mcpTestRecorderSession) Resume() error { return nil }
func (s *mcpTestRecorderSession) Stop() (recorder.CaptureStopResult, error) {
	return recorder.CaptureStopResult{
		DurationMediaMs: 5000,
		Width:           1920,
		Height:          1080,
		ScaleFactor:     2.0,
		T0HostNs:        1_000_000_000,
		RawBytes:        1024,
	}, nil
}
func (s *mcpTestRecorderSession) Cancel() error { return nil }

type mcpTestRecorderEngine struct{}

func (e *mcpTestRecorderEngine) Capabilities() recorder.Capabilities {
	return recorder.Capabilities{Supported: true, Platform: "darwin", SupportsDesktopAudio: true, SupportsMicrophone: true}
}
func (e *mcpTestRecorderEngine) CheckPermissions(context.Context) (recorder.PermissionStatus, error) {
	return recorder.PermissionStatus{Granted: true, ScreenRecording: "granted"}, nil
}
func (e *mcpTestRecorderEngine) OpenScreenRecordingSettings() error { return nil }
func (e *mcpTestRecorderEngine) SetWindowProvider(func() uintptr)   {}
func (e *mcpTestRecorderEngine) StartCapture(_ context.Context, cfg recorder.CaptureConfig, cb recorder.CaptureCallbacks) (recorder.CaptureSession, error) {
	_ = os.WriteFile(cfg.OutputMovPath, []byte("mov"), 0o600)
	if cb.OnFrame0 != nil {
		cb.OnFrame0(1_000_000_000, 1920, 1080, 2.0)
	}
	return &mcpTestRecorderSession{}, nil
}
func (e *mcpTestRecorderEngine) ExportTake(_ context.Context, req recorder.EngineExportRequest, onProgress func(float64)) (recorder.EngineExportResult, error) {
	if onProgress != nil {
		onProgress(1.0)
	}
	_ = os.WriteFile(req.OutputPath, []byte("mp4"), 0o600)
	return recorder.EngineExportResult{OutputPath: req.OutputPath, DurationMs: 5000}, nil
}

func TestRecorderMCPPluginGatingAndTools(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := app.NewWorkspace(db, nil)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	rec := recorder.NewManager(dir, &mcpTestRecorderEngine{}, nil)
	t.Cleanup(func() { _ = rec.Close() })

	// 1. Plugin is off by default: recorder tools must be hidden.
	catDisabled := buildCatalogWithAll(w, app.NewExports(w, dir), pm, sm, nil, false, nil, nil, nil, rec)
	if entry := catDisabled.byName["edzet_recorder_status"]; entry == nil {
		t.Fatal("expected edzet_recorder_status in catalog")
	} else if catDisabled.available(entry) {
		t.Fatal("expected edzet_recorder_status to be unavailable while recorder plugin is disabled")
	}

	// 2. Enable recorder plugin: all 7 tools become available.
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatalf("enable recorder plugin: %v", err)
	}
	catEnabled := buildCatalogWithAll(w, app.NewExports(w, dir), pm, sm, nil, false, nil, nil, nil, rec)
	for _, name := range recorderToolNames {
		entry := catEnabled.byName[name]
		if entry == nil || !catEnabled.available(entry) {
			t.Fatalf("expected %s to be available when recorder plugin is enabled", name)
		}
	}

	// 3. Connect client/server in full mode with follow observer to test invocations & follow suppression.
	var mu sync.Mutex
	var followEvents []ai.Event
	srv := serverFromCatalog(catEnabled, ModeFull)
	observeTools(srv, nil, func(s string) string { return s }, catEnabled, func(ev ai.Event) {
		mu.Lock()
		followEvents = append(followEvents, ev)
		mu.Unlock()
	})

	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// Status while idle.
	res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_recorder_status", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("edzet_recorder_status: %+v, %v", res, err)
	}

	// Start recording must also suppress follow events (no race before IsRecording flips true).
	mu.Lock()
	followEvents = nil
	mu.Unlock()

	startRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_start",
		Arguments: map[string]any{"title": "MCP Demo", "fps": 60},
	})
	if err != nil || startRes.IsError {
		t.Fatalf("edzet_recorder_start: %+v, %v", startRes, err)
	}
	mu.Lock()
	startFollowCount := len(followEvents)
	mu.Unlock()
	if startFollowCount != 0 {
		t.Fatalf("expected 0 follow events for edzet_recorder_start, got %d", startFollowCount)
	}
	var started recorder.TakeSummary
	raw, _ := json.Marshal(startRes.StructuredContent)
	_ = json.Unmarshal(raw, &started)
	if started.TakeID == "" {
		t.Fatalf("expected takeId from edzet_recorder_start, got %s", raw)
	}

	// While recording is active, calling edzet_recorder_status must NOT emit follow events.
	mu.Lock()
	followEvents = nil
	mu.Unlock()

	if _, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_recorder_status", Arguments: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	suppressedCount := len(followEvents)
	mu.Unlock()
	if suppressedCount != 0 {
		t.Fatalf("expected 0 follow events for edzet_recorder_* while recording, got %d", suppressedCount)
	}

	// Stop recording.
	stopRes, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_recorder_stop", Arguments: map[string]any{}})
	if err != nil || stopRes.IsError {
		t.Fatalf("edzet_recorder_stop: %+v, %v", stopRes, err)
	}

	// List takes.
	listRes, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_recorder_list_takes", Arguments: map[string]any{}})
	if err != nil || listRes.IsError {
		t.Fatalf("edzet_recorder_list_takes: %+v, %v", listRes, err)
	}

	// Get markers.
	markersRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_get_markers",
		Arguments: map[string]any{"takeId": started.TakeID},
	})
	if err != nil || markersRes.IsError {
		t.Fatalf("edzet_recorder_get_markers: %+v, %v", markersRes, err)
	}

	// Set cuts with autoTrimPreset.
	cutsRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_recorder_set_cuts",
		Arguments: map[string]any{
			"takeId":           started.TakeID,
			"autoTrimPreset":   "balanced",
			"regenerateCamera": true,
		},
	})
	if err != nil || cutsRes.IsError {
		t.Fatalf("edzet_recorder_set_cuts: %+v, %v", cutsRes, err)
	}

	// Verify followCoordinates returns "{}" for edzet_recorder_* tools.
	if coords := followCoordinates("edzet_recorder_set_cuts", json.RawMessage(`{"takeId":"rec_1"}`), func(s string) string { return s }); coords != "{}" {
		t.Fatalf("followCoordinates for edzet_recorder_set_cuts = %q, want {}", coords)
	}

	// Export confinement: reject arbitrary paths, traversal, and overwrites; allow empty or confined paths.
	for _, badPath := range []string{"/etc/passwd", "~/.zshrc", "../escape.mp4", filepath.Join(dir, "outside.mp4"), "not-a-video.txt"} {
		badRes, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name:      "edzet_recorder_export",
			Arguments: map[string]any{"takeId": started.TakeID, "outputPath": badPath},
		})
		if err == nil && !badRes.IsError {
			t.Fatalf("expected edzet_recorder_export to reject %q, got %+v", badPath, badRes)
		}
	}

	// Empty outputPath generates a safe unique .mp4 inside <appData>/plugins-data/recorder/exports/.
	autoRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_export",
		Arguments: map[string]any{"takeId": started.TakeID},
	})
	if err != nil || autoRes.IsError {
		t.Fatalf("edzet_recorder_export(auto): %+v, %v", autoRes, err)
	}
	var autoJob recorder.ExportJob
	rawAuto, _ := json.Marshal(autoRes.StructuredContent)
	_ = json.Unmarshal(rawAuto, &autoJob)
	if !strings.HasSuffix(autoJob.OutputPath, ".mp4") || !strings.Contains(autoJob.OutputPath, filepath.Join("plugins-data", "recorder", "exports")) {
		t.Fatalf("unexpected auto export path: %q", autoJob.OutputPath)
	}

	// Confined explicit path succeeds, and overwriting an existing file is rejected.
	exportsDir := filepath.Join(dir, "plugins-data", "recorder", "exports")
	explicitOut := filepath.Join(exportsDir, "demo.mp4")
	expRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_export",
		Arguments: map[string]any{"takeId": started.TakeID, "outputPath": explicitOut},
	})
	if err != nil || expRes.IsError {
		t.Fatalf("edzet_recorder_export(confined): %+v, %v", expRes, err)
	}
	existingOut := filepath.Join(exportsDir, "existing.mp4")
	if err := os.WriteFile(existingOut, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	overwriteRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_export",
		Arguments: map[string]any{"takeId": started.TakeID, "outputPath": existingOut},
	})
	if err == nil && !overwriteRes.IsError {
		t.Fatalf("expected edzet_recorder_export to refuse overwriting existing file %q", existingOut)
	}
}

func TestRecorderMCPv2ParityTools(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", t.TempDir())

	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	w := app.NewWorkspace(db, nil)
	if err := w.InitVault(ctx); err != nil {
		t.Fatal(err)
	}
	pm := plugins.NewManager(dir, nil)
	if _, err := pm.SetEnabled(plugins.Recorder, true); err != nil {
		t.Fatalf("enable recorder plugin: %v", err)
	}
	sm := skills.NewManager(dir, w.OpenVaultPath, nil)
	rec := recorder.NewManager(dir, &mcpTestRecorderEngine{}, nil)
	t.Cleanup(func() { _ = rec.Close() })

	cat := buildCatalogWithAll(w, app.NewExports(w, dir), pm, sm, nil, false, nil, nil, nil, rec)
	if len(recorderToolNames) != 10 {
		t.Fatalf("expected 10 recorder MCP tools, got %d: %v", len(recorderToolNames), recorderToolNames)
	}
	srv := serverFromCatalog(cat, ModeFull)
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// 1. Start recording with hideFloatingHud=true and verify status propagates it.
	startRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_recorder_start",
		Arguments: map[string]any{
			"title":           "v2 Demo",
			"fps":             60,
			"hideFloatingHud": true,
		},
	})
	if err != nil || startRes.IsError {
		t.Fatalf("edzet_recorder_start: %+v, %v", startRes, err)
	}
	var started recorder.TakeSummary
	rawStart, _ := json.Marshal(startRes.StructuredContent)
	_ = json.Unmarshal(rawStart, &started)

	stRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_status",
		Arguments: map[string]any{},
	})
	if err != nil || stRes.IsError {
		t.Fatalf("edzet_recorder_status: %+v, %v", stRes, err)
	}
	var stOut recorderStatusResult
	rawSt, _ := json.Marshal(stRes.StructuredContent)
	_ = json.Unmarshal(rawSt, &stOut)
	if !stOut.State.HideFloatingHUD {
		t.Fatalf("expected hideFloatingHud=true in status, got %+v", stOut.State)
	}

	// Stop recording -> hideFloatingHud resets to false.
	if stopRes, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "edzet_recorder_stop", Arguments: map[string]any{}}); err != nil || stopRes.IsError {
		t.Fatalf("edzet_recorder_stop: %+v, %v", stopRes, err)
	}
	if err := rec.IngestMarkers(started.TakeID, []recorder.MarkerInput{
		{TMs: int64Ptr(200), Type: "typing_start", Zone: "chat"},
		{TMs: int64Ptr(1500), Type: "typing_end", Zone: "chat"},
		{TMs: int64Ptr(1600), Type: "ai_thinking_start", Zone: "chat", RunID: "r1"},
		{TMs: int64Ptr(3200), Type: "ai_response", Zone: "chat", RunID: "r1"},
		{TMs: int64Ptr(4200), Type: "ai_done", Zone: "chat", RunID: "r1"},
	}); err != nil {
		t.Fatalf("IngestMarkers: %v", err)
	}

	// If ffmpeg is available, write a real valid QuickTime file to raw.mov so
	// both edzet_recorder_analyze (freezedetect) and edzet_recorder_extract_frame (takeId) exercise real media.
	ff := recorder.ProbeFFmpeg()
	if ff.Available {
		rawMov, rawErr := rec.RawMovPath(started.TakeID)
		if rawErr != nil {
			t.Fatalf("RawMovPath: %v", rawErr)
		}
		cmd := exec.CommandContext(ctx, ff.Path,
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=0x0f172a:s=320x200:d=2:r=10",
			"-c:v", "libx264", "-pix_fmt", "yuv420p",
			rawMov,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("synthesize raw.mov via ffmpeg: %v (%s)", err, string(out))
		}
	}

	// 2. edzet_recorder_analyze returns categories and recommendedDefaults (including preset: "demo").
	anRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_analyze",
		Arguments: map[string]any{"takeId": started.TakeID, "staticMinMs": 1000, "preset": "demo"},
	})
	if err != nil || anRes.IsError {
		t.Fatalf("edzet_recorder_analyze: %+v, %v", anRes, err)
	}
	var anOut recorderAnalyzeResult
	rawAn, _ := json.Marshal(anRes.StructuredContent)
	_ = json.Unmarshal(rawAn, &anOut)
	if anOut.TakeID != started.TakeID || len(anOut.Categories) == 0 || len(anOut.RecommendedDefaults) == 0 {
		t.Fatalf("unexpected edzet_recorder_analyze result: %+v", anOut)
	}
	if r := anOut.RecommendedDefaults[recorder.CategoryTyping]; r.Action != recorder.ActionSpeed || r.Speed != 3.0 {
		t.Fatalf("analyze(preset=demo) typing default = %+v, want speed 3.0", r)
	}
	if r := anOut.RecommendedDefaults[recorder.CategoryAIThinking]; r.Action != recorder.ActionSpeed || r.Speed != 6.0 {
		t.Fatalf("analyze(preset=demo) ai_thinking default = %+v, want speed 6.0", r)
	}

	// 3. edzet_recorder_set_cuts supports all 7 presets (including demo), autoTrimOptions, and frameless source canvas.
	for _, preset := range []string{"demo", "punchy", "balanced", "tutorial", "tight", "gentle", "raw"} {
		res, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name: "edzet_recorder_set_cuts",
			Arguments: map[string]any{
				"takeId":         started.TakeID,
				"autoTrimPreset": preset,
			},
		})
		if err != nil || res.IsError {
			t.Fatalf("edzet_recorder_set_cuts preset=%q failed: %+v, %v", preset, res, err)
		}
	}
	framelessRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_recorder_set_cuts",
		Arguments: map[string]any{
			"takeId": started.TakeID,
			"autoTrimOptions": map[string]any{
				"preset":          "balanced",
				"useVisualStatic": false,
				"staticMinMs":     1500,
				"categories": map[string]any{
					"ai_thinking": map[string]any{"action": "speed", "speed": 6.0},
				},
			},
			"canvas": map[string]any{
				"aspectRatio":  "source",
				"padding":      0,
				"cornerRadius": 0,
				"shadow":       "none",
				"excludeHud":   true,
				"endCard":      map[string]any{"enabled": false},
			},
		},
	})
	if err != nil || framelessRes.IsError {
		t.Fatalf("edzet_recorder_set_cuts(frameless): %+v, %v", framelessRes, err)
	}
	var savedCuts recorder.CutsSpec
	rawCuts, _ := json.Marshal(framelessRes.StructuredContent)
	_ = json.Unmarshal(rawCuts, &savedCuts)
	if savedCuts.Canvas.AspectRatio != recorder.AspectSource ||
		savedCuts.Canvas.PaddingPct != 0 ||
		savedCuts.Canvas.CornerRadiusPx != 0 ||
		savedCuts.Canvas.Shadow != recorder.ShadowNone ||
		savedCuts.Canvas.ExcludeRecordingHud == nil || !*savedCuts.Canvas.ExcludeRecordingHud {
		t.Fatalf("unexpected frameless canvas saved: %+v", savedCuts.Canvas)
	}

	// 4. edzet_recorder_export with v2 fields + wait: true returns completed ExportJob,
	//    and edzet_recorder_export_status retrieves the same job.
	expRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name: "edzet_recorder_export",
		Arguments: map[string]any{
			"takeId":        started.TakeID,
			"aspectRatio":   "source",
			"exportProfile": "web",
			"codec":         "h264",
			"fps":           30,
			"resolution":    "1080p",
			"includeAudio":  false,
			"endCard":       map[string]any{"enabled": false},
			"wait":          true,
		},
	})
	if err != nil || expRes.IsError {
		t.Fatalf("edzet_recorder_export(wait): %+v, %v", expRes, err)
	}
	var doneJob recorder.ExportJob
	rawJob, _ := json.Marshal(expRes.StructuredContent)
	_ = json.Unmarshal(rawJob, &doneJob)
	if doneJob.Status != recorder.ExportStatusDone || doneJob.OutputPath == "" || doneJob.OutputBytes <= 0 {
		t.Fatalf("expected completed ExportJob from wait=true, got %+v", doneJob)
	}

	statusRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_export_status",
		Arguments: map[string]any{"jobId": doneJob.JobID},
	})
	if err != nil || statusRes.IsError {
		t.Fatalf("edzet_recorder_export_status: %+v, %v", statusRes, err)
	}
	var queriedJob recorder.ExportJob
	rawQ, _ := json.Marshal(statusRes.StructuredContent)
	_ = json.Unmarshal(rawQ, &queriedJob)
	if queriedJob.JobID != doneJob.JobID || queriedJob.Status != recorder.ExportStatusDone {
		t.Fatalf("unexpected export status job: %+v", queriedJob)
	}
	if badJobRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_export_status",
		Arguments: map[string]any{"jobId": "exp_does_not_exist"},
	}); err == nil && !badJobRes.IsError {
		t.Fatalf("expected unknown jobId to fail, got %+v", badJobRes)
	}

	// 5. edzet_recorder_extract_frame confinement & real ffmpeg PNG extraction.
	for _, badOut := range []string{"../escape.png", "/etc/passwd.png", "bad.jpg"} {
		badRes, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name:      "edzet_recorder_extract_frame",
			Arguments: map[string]any{"takeId": started.TakeID, "outputPath": badOut},
		})
		if err == nil && !badRes.IsError {
			t.Fatalf("expected extract_frame to reject outputPath %q", badOut)
		}
	}
	if badSrcRes, err := session.CallTool(ctx, &sdk.CallToolParams{
		Name:      "edzet_recorder_extract_frame",
		Arguments: map[string]any{"sourcePath": "/etc/passwd"},
	}); err == nil && !badSrcRes.IsError {
		t.Fatalf("expected extract_frame to reject unconfined sourcePath")
	}

	if ff.Available {
		exportsDir := filepath.Join(dir, "plugins-data", "recorder", "exports")
		if err := os.MkdirAll(exportsDir, 0o700); err != nil {
			t.Fatal(err)
		}
		// Extract frame directly from takeId's raw.mov at integer ms.
		takeFrameRes, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name: "edzet_recorder_extract_frame",
			Arguments: map[string]any{
				"takeId": started.TakeID,
				"atMs":   250,
			},
		})
		if err != nil || takeFrameRes.IsError {
			t.Fatalf("edzet_recorder_extract_frame(takeId): %+v, %v", takeFrameRes, err)
		}
		var takeFR recorder.FrameExtractResult
		rawTakeFR, _ := json.Marshal(takeFrameRes.StructuredContent)
		_ = json.Unmarshal(rawTakeFR, &takeFR)
		if takeFR.Width != 320 || takeFR.Height != 200 || takeFR.Bytes <= 0 || takeFR.AtMs != 250 {
			t.Fatalf("unexpected takeId FrameExtractResult: %+v", takeFR)
		}

		// Extract frame from confined exported sourcePath at "end".
		realMP4 := filepath.Join(exportsDir, "real_clip.mp4")
		cmd := exec.CommandContext(ctx, ff.Path,
			"-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "color=c=0x10b981:s=320x200:d=1:r=30",
			"-c:v", "libx264", "-pix_fmt", "yuv420p",
			realMP4,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("synthesize mp4 via ffmpeg: %v (%s)", err, string(out))
		}
		frameRes, err := session.CallTool(ctx, &sdk.CallToolParams{
			Name: "edzet_recorder_extract_frame",
			Arguments: map[string]any{
				"sourcePath": realMP4,
				"atMs":       "end",
				"outputPath": filepath.Join(exportsDir, "clean_end.png"),
			},
		})
		if err != nil || frameRes.IsError {
			t.Fatalf("edzet_recorder_extract_frame(end): %+v, %v", frameRes, err)
		}
		var fr recorder.FrameExtractResult
		rawFR, _ := json.Marshal(frameRes.StructuredContent)
		_ = json.Unmarshal(rawFR, &fr)
		if fr.Width != 320 || fr.Height != 200 || fr.Bytes <= 0 || !strings.HasSuffix(fr.OutputPath, "clean_end.png") || fr.AtMs < 850 {
			t.Fatalf("unexpected FrameExtractResult: %+v", fr)
		}
	}
}

func int64Ptr(v int64) *int64 { return &v }
