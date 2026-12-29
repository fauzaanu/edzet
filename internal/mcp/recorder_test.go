package mcp

import (
	"context"
	"encoding/json"
	"os"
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
