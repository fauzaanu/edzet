package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/canvas"
	"edzet/internal/model"
	"edzet/internal/store"
)

func canvasSyncTestWorkspace(t *testing.T) (*Workspace, string, string, *[]WorkspaceChangedEvent, *sync.Mutex) {
	t.Helper()
	dbDir := t.TempDir()
	vaultDir := t.TempDir()
	db, err := store.Open(t.Context(), dbDir)
	if err != nil {
		t.Fatal(err)
	}
	var eventsMu sync.Mutex
	var events []WorkspaceChangedEvent
	w := NewWorkspace(db, EventPublisher(func(ev WorkspaceChangedEvent) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	}))
	t.Cleanup(func() {
		_ = w.CloseCanvasSync(t.Context())
		_ = db.Close()
	})
	opened, err := w.OpenFolder(t.Context(), vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	return w, opened.Workspace.ID, vaultDir, &events, &eventsMu
}

func TestCanvasSyncRapidSavesCoalescingAndDurability(t *testing.T) {
	t.Parallel()
	w, projectID, vaultDir, events, eventsMu := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	// Use a short debounce for deterministic test speed while still exercising
	// real timer-driven coalescing.
	w.canvasSync.setTimings(120*time.Millisecond, 600*time.Millisecond)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Realtime Board")
	if err != nil {
		t.Fatalf("CreateCanvas: %v", err)
	}
	initialVersion := board.Version
	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "note_1", Type: canvas.TypeNote, X: 100, Y: 200, Width: 220, Height: 140, Text: "Draggable"},
	}

	const iterations = 50
	ver := initialVersion
	start := time.Now()
	for i := 1; i <= iterations; i++ {
		next := scene.Clone()
		next.Objects[0].X = float64(100 + i*10)
		next.Objects[0].Y = float64(200 + i*5)
		saved, err := w.SaveCanvas(ctx, board.ID, ver, next)
		if err != nil {
			t.Fatalf("SaveCanvas[%d]: %v", i, err)
		}
		wantVer := initialVersion + int64(i)
		if saved.Version != wantVer {
			t.Fatalf("SaveCanvas[%d] version = %d, want %d", i, saved.Version, wantVer)
		}
		ver = saved.Version
		scene = next
	}
	elapsed := time.Since(start)
	t.Logf("50 rapid SaveCanvas calls completed in %v (avg %v/call)", elapsed, elapsed/iterations)

	finalVersion := initialVersion + iterations
	wantX := float64(100 + iterations*10)
	wantY := float64(200 + iterations*5)

	// Immediately before disk flush fires, all authoritative Workspace reads must
	// reflect the 50th scene and exact version 51.
	flushesBeforeWait := w.canvasSync.flushCount.Load()
	if flushesBeforeWait >= iterations/2 {
		t.Fatalf("expected coalesced disk writes, got %d flushes during 50 rapid saves", flushesBeforeWait)
	}

	live, err := w.GetCanvas(ctx, board.ID)
	if err != nil {
		t.Fatalf("GetCanvas immediate: %v", err)
	}
	if live.Version != finalVersion || len(live.Scene.Objects) != 1 || live.Scene.Objects[0].X != wantX || live.Scene.Objects[0].Y != wantY {
		t.Fatalf("GetCanvas before flush mismatch: ver=%d obj=%+v", live.Version, live.Scene.Objects)
	}

	doc, err := w.GetDocument(ctx, board.ID)
	if err != nil || int64(doc.Version) != finalVersion {
		t.Fatalf("GetDocument before flush: ver=%d err=%v", doc.Version, err)
	}
	summaries, err := w.ListProjectDocumentSummaries(ctx, projectID)
	if err != nil {
		t.Fatalf("ListProjectDocumentSummaries: %v", err)
	}
	var foundSummary bool
	for _, s := range summaries {
		if s.ID == board.ID {
			foundSummary = true
			if int64(s.Version) != finalVersion {
				t.Fatalf("summary version = %d, want %d", s.Version, finalVersion)
			}
		}
	}
	if !foundSummary {
		t.Fatal("canvas missing from ListProjectDocumentSummaries")
	}

	listedCanvases, err := w.ListCanvases(ctx, projectID)
	if err != nil || len(listedCanvases) != 1 || listedCanvases[0].Version != finalVersion || listedCanvases[0].ObjectCount != 1 {
		t.Fatalf("ListCanvases before flush = %+v, err=%v", listedCanvases, err)
	}

	// Wait for the coalesced background idle timer to persist and publish.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !w.canvasSync.hasDirty() && w.canvasSync.flushCount.Load() > 0 {
			eventsMu.Lock()
			published := false
			for _, ev := range *events {
				if ev.Operation == "update_document" && int64(ev.Versions[board.ID]) == finalVersion {
					published = true
					break
				}
			}
			eventsMu.Unlock()
			if published {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if w.canvasSync.hasDirty() {
		t.Fatal("expected background coalesced flusher to clean dirty canvas after idle window")
	}

	totalFlushes := w.canvasSync.flushCount.Load()
	t.Logf("Total coalesced disk flushes for 50 saves: %d", totalFlushes)
	if totalFlushes == 0 || totalFlushes > 3 {
		t.Fatalf("expected 1..3 coalesced disk flushes for 50 rapid saves, got %d", totalFlushes)
	}

	// Verify the published WorkspaceChangedEvent carried the aligned effective version (51),
	// never a lower raw DB version that could trigger false reloads.
	eventsMu.Lock()
	var sawAlignedEvent bool
	for _, ev := range *events {
		if ev.Operation == "update_document" {
			if v, ok := ev.Versions[board.ID]; ok {
				if int64(v) < finalVersion {
					eventsMu.Unlock()
					t.Fatalf("WorkspaceChangedEvent emitted unaligned version %d < %d", v, finalVersion)
				}
				if int64(v) == finalVersion {
					sawAlignedEvent = true
				}
			}
		}
	}
	eventsMu.Unlock()
	if !sawAlignedEvent {
		t.Fatalf("expected WorkspaceChangedEvent with aligned version %d", finalVersion)
	}

	// Verify background WatchVault refresh suppresses self-echo (zero changes detected).
	refreshEv, err := w.refreshVault(ctx, true)
	if err != nil {
		t.Fatalf("refreshVault after flush: %v", err)
	}
	if len(refreshEv.EntityIDs) != 0 {
		t.Fatalf("expected watcher self-echo suppression after flush, got changes: %+v", refreshEv)
	}

	// Verify the .edzet file on disk holds the exact 50th scene.
	diskPath := filepath.Join(vaultDir, "Realtime Board.edzet")
	rawBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read flushed .edzet file: %v", err)
	}
	parsedDisk := canvas.ParseBody(string(rawBytes))
	if parsedDisk.Corrupt || len(parsedDisk.Scene.Objects) != 1 || parsedDisk.Scene.Objects[0].X != wantX || parsedDisk.Scene.Objects[0].Y != wantY {
		t.Fatalf("disk file mismatch: parsed=%+v", parsedDisk)
	}

	// Verify SQLite holds the exact 50th scene too.
	rawDBDoc, err := w.store.GetDocument(ctx, board.ID)
	if err != nil {
		t.Fatalf("store.GetDocument: %v", err)
	}
	parsedDB := canvas.ParseBody(rawDBDoc.Body)
	if parsedDB.Corrupt || len(parsedDB.Scene.Objects) != 1 || parsedDB.Scene.Objects[0].X != wantX || parsedDB.Scene.Objects[0].Y != wantY {
		t.Fatalf("SQLite body mismatch: parsed=%+v", parsedDB)
	}

	// Post-flush GetCanvas/GetDocument still return exact aligned version 51.
	afterFlush, err := w.GetCanvas(ctx, board.ID)
	if err != nil || afterFlush.Version != finalVersion || afterFlush.Scene.Objects[0].X != wantX {
		t.Fatalf("GetCanvas after flush = %+v, err=%v", afterFlush, err)
	}
}

func TestCanvasSyncApplyOpsOnDirtyCanvasPreservesInMemoryMoves(t *testing.T) {
	t.Parallel()
	w, projectID, _, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	// Long debounce so moves remain strictly in-memory before ApplyCanvasOps.
	w.canvasSync.setTimings(5*time.Second, 10*time.Second)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Collaborative Board")
	if err != nil {
		t.Fatal(err)
	}

	ver := board.Version
	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "user_note", Type: canvas.TypeNote, X: 10, Y: 20, Width: 200, Height: 120, Text: "User draft"},
	}
	for i := 1; i <= 10; i++ {
		scene = scene.Clone()
		scene.Objects[0].X = float64(10 + i*25)
		scene.Objects[0].Y = float64(20 + i*15)
		saved, err := w.SaveCanvas(ctx, board.ID, ver, scene)
		if err != nil {
			t.Fatalf("SaveCanvas[%d]: %v", i, err)
		}
		ver = saved.Version
	}

	// Confirm nothing hit disk yet.
	if w.canvasSync.flushCount.Load() != 0 {
		t.Fatalf("expected 0 disk flushes before ApplyCanvasOps, got %d", w.canvasSync.flushCount.Load())
	}

	// AI/MCP applies an op on top of the live dirty version.
	aiObj := canvas.Object{
		ID: "ai_note", Type: canvas.TypeNote, X: 500, Y: 500, Width: 220, Height: 120, Text: "AI synthesized finding",
	}
	opRes, err := w.ApplyCanvasOps(ctx, board.ID, ver, "op-ai-1", []canvas.Op{
		{Op: canvas.OpAddObject, Object: &aiObj},
	})
	if err != nil {
		t.Fatalf("ApplyCanvasOps on dirty board: %v", err)
	}
	if opRes.Version != ver+1 {
		t.Fatalf("ApplyCanvasOps version = %d, want %d", opRes.Version, ver+1)
	}
	if len(opRes.Scene.Objects) != 2 {
		t.Fatalf("expected 2 objects, got %+v", opRes.Scene.Objects)
	}
	if opRes.Scene.Objects[0].X != 260 || opRes.Scene.Objects[0].Y != 170 {
		t.Fatalf("ApplyCanvasOps lost unsaved user move: got (%v,%v), want (260,170)",
			opRes.Scene.Objects[0].X, opRes.Scene.Objects[0].Y)
	}

	// Immediately searchable in SQLite FTS!
	hits, err := w.SearchDocuments(ctx, "AI synthesized finding", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].ID != board.ID {
		t.Fatalf("SearchDocuments after ApplyCanvasOps = %+v, err=%v", hits, err)
	}
}

func TestCanvasSyncConflictSafetyAndExternalDiskEdit(t *testing.T) {
	t.Parallel()
	w, projectID, vaultDir, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	w.canvasSync.setTimings(5*time.Second, 10*time.Second)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Conflict Board")
	if err != nil {
		t.Fatal(err)
	}

	ver := board.Version
	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 0, Y: 0, Width: 180, Height: 100, Text: "step 0"},
	}
	for i := 1; i <= 5; i++ {
		scene = scene.Clone()
		scene.Objects[0].X = float64(i * 40)
		saved, err := w.SaveCanvas(ctx, board.ID, ver, scene)
		if err != nil {
			t.Fatal(err)
		}
		ver = saved.Version
	}
	// ver == 6; flush to disk -> dbVer == 2, offset == 4.
	if err := w.FlushCanvas(ctx, board.ID); err != nil {
		t.Fatalf("FlushCanvas: %v", err)
	}

	// Both stale effective version (5) and stale raw DB version (2) must fail with ErrConflict.
	for _, stale := range []int64{1, 2, 5} {
		if _, err := w.SaveCanvas(ctx, board.ID, stale, scene); !errors.Is(err, model.ErrConflict) {
			t.Fatalf("SaveCanvas with stale version %d expected ErrConflict, got %v", stale, err)
		}
	}

	// Rename via UpdateDocument at aligned effective version (6) must succeed and advance to 7.
	doc, err := w.GetDocument(ctx, board.ID)
	if err != nil || int64(doc.Version) != ver {
		t.Fatalf("GetDocument = %+v, err=%v", doc, err)
	}
	doc.Title = "Conflict Board Renamed"
	renamed, err := w.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatalf("UpdateDocument rename: %v", err)
	}
	if int64(renamed.Version) != ver+1 {
		t.Fatalf("renamed version = %d, want %d", renamed.Version, ver+1)
	}
	// Old version (6) now conflicts on SaveCanvas.
	if _, err := w.SaveCanvas(ctx, board.ID, ver, scene); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("SaveCanvas after rename expected ErrConflict, got %v", err)
	}

	// Simulate an external editor modifying the .edzet file on disk.
	diskPath := filepath.Join(vaultDir, "Conflict Board Renamed.edzet")
	origBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read renamed file: %v", err)
	}
	extBytes := strings.Replace(string(origBytes), `"step 0"`, `"edited externally"`, 1)
	if extBytes == string(origBytes) {
		t.Fatal("failed to patch disk file for external edit simulation")
	}
	if err := os.WriteFile(diskPath, []byte(extBytes), 0644); err != nil {
		t.Fatalf("write external edit: %v", err)
	}
	refEv, err := w.RefreshVault(ctx)
	if err != nil {
		t.Fatalf("RefreshVault: %v", err)
	}
	if extVer := refEv.Versions[board.ID]; extVer <= renamed.Version {
		t.Fatalf("external edit event version = %d, want > %d", extVer, renamed.Version)
	}
	reloaded, err := w.GetCanvas(ctx, board.ID)
	if err != nil || reloaded.Version <= int64(renamed.Version) || reloaded.Scene.Objects[0].Text != "edited externally" {
		t.Fatalf("reloaded after external edit = %+v, err=%v", reloaded, err)
	}

	// Dirty local edit + concurrent external disk edit: external edit must NOT be clobbered,
	// next SaveCanvas returns ErrConflict, and GetCanvas recovers the external edit.
	dirtyScene := reloaded.Scene.Clone()
	dirtyScene.Objects[0].Text = "unsaved local"
	dirtySaved, err := w.SaveCanvas(ctx, board.ID, reloaded.Version, dirtyScene)
	if err != nil {
		t.Fatalf("SaveCanvas dirty: %v", err)
	}
	extBytes2 := strings.Replace(extBytes, `"edited externally"`, `"external wins"`, 1)
	if err := os.WriteFile(diskPath, []byte(extBytes2), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RefreshVault(ctx); err != nil {
		t.Fatalf("RefreshVault 2: %v", err)
	}
	if _, err := w.SaveCanvas(ctx, board.ID, dirtySaved.Version, dirtyScene); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("SaveCanvas after external disk edit while dirty expected ErrConflict, got %v", err)
	}
	recovered, err := w.GetCanvas(ctx, board.ID)
	if err != nil || recovered.Version <= dirtySaved.Version || recovered.Scene.Objects[0].Text != "external wins" {
		t.Fatalf("GetCanvas recovery = %+v, err=%v", recovered, err)
	}
}

func TestCanvasSyncFlushAllAndShutdown(t *testing.T) {
	t.Parallel()
	w, projectID, vaultDir, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	// Very long debounce so nothing flushes before CloseCanvasSync.
	w.canvasSync.setTimings(30*time.Second, 60*time.Second)

	names := []string{"Board A", "Board B", "Board C"}
	boards := make([]CanvasDocument, len(names))
	for i, name := range names {
		b, err := w.CreateCanvas(ctx, projectID, nil, name)
		if err != nil {
			t.Fatal(err)
		}
		boards[i] = b
		sc := b.Scene.Clone()
		sc.Objects = []canvas.Object{
			{ID: "obj", Type: canvas.TypeNote, X: float64((i + 1) * 111), Y: 42, Width: 180, Height: 90, Text: name + " final"},
		}
		if _, err := w.SaveCanvas(ctx, b.ID, b.Version, sc); err != nil {
			t.Fatalf("SaveCanvas %s: %v", name, err)
		}
	}

	if w.canvasSync.flushCount.Load() != 0 {
		t.Fatalf("expected 0 flushes before CloseCanvasSync, got %d", w.canvasSync.flushCount.Load())
	}
	if err := w.CloseCanvasSync(ctx); err != nil {
		t.Fatalf("CloseCanvasSync: %v", err)
	}
	if w.canvasSync.hasDirty() {
		t.Fatal("dirty canvases remained after CloseCanvasSync")
	}

	for i, name := range names {
		raw, err := os.ReadFile(filepath.Join(vaultDir, name+".edzet"))
		if err != nil {
			t.Fatalf("read %s.edzet: %v", name, err)
		}
		parsed := canvas.ParseBody(string(raw))
		if len(parsed.Scene.Objects) != 1 || parsed.Scene.Objects[0].X != float64((i+1)*111) || parsed.Scene.Objects[0].Text != name+" final" {
			t.Fatalf("%s on disk mismatch: %+v", name, parsed.Scene.Objects)
		}
	}
}

func TestCanvasSyncMaxWaitCeilingDuringContinuousEditing(t *testing.T) {
	t.Parallel()
	w, projectID, _, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	w.canvasSync.setTimings(150*time.Millisecond, 260*time.Millisecond)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Continuous Board")
	if err != nil {
		t.Fatal(err)
	}

	ver := board.Version
	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 0, Y: 0, Width: 120, Height: 80, Text: "stream"},
	}

	// Edit every 40ms for 440ms (continuously resetting the 150ms debounce timer).
	// The 260ms maxWait ceiling must still trigger at least one coalesced flush.
	const steps = 11
	for i := 1; i <= steps; i++ {
		scene = scene.Clone()
		scene.Objects[0].X = float64(i * 15)
		saved, err := w.SaveCanvas(ctx, board.ID, ver, scene)
		if err != nil {
			t.Fatalf("SaveCanvas[%d]: %v", i, err)
		}
		ver = saved.Version
		time.Sleep(40 * time.Millisecond)
	}

	midFlushes := w.canvasSync.flushCount.Load()
	if midFlushes < 1 {
		t.Fatalf("expected maxWait ceiling to trigger at least 1 flush during continuous edits, got %d", midFlushes)
	}
	if midFlushes >= steps {
		t.Fatalf("expected coalesced flushes < %d saves, got %d", steps, midFlushes)
	}

	if err := w.FlushCanvas(ctx, board.ID); err != nil {
		t.Fatalf("FlushCanvas: %v", err)
	}
	final, err := w.GetCanvas(ctx, board.ID)
	if err != nil || final.Scene.Objects[0].X != float64(steps*15) {
		t.Fatalf("final canvas mismatch: %+v, err=%v", final, err)
	}
}

func TestCanvasSyncConcurrentSaveFlushNoLockInversion(t *testing.T) {
	t.Parallel()
	w, projectID, _, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	// Aggressive debounce/maxWait so background flushes overlap tightly with
	// SaveCanvas, FlushCanvas, GetCanvas, and CloseCanvasSync.
	w.canvasSync.setTimings(2*time.Millisecond, 5*time.Millisecond)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Lock Order Stress Board")
	if err != nil {
		t.Fatal(err)
	}

	scene := board.Scene.Clone()
	scene.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 0, Y: 0, Width: 160, Height: 90, Text: "stress"},
	}

	done := make(chan struct{})
	var bgWG sync.WaitGroup
	bgWG.Add(2)
	go func() {
		defer bgWG.Done()
		for {
			select {
			case <-done:
				return
			default:
				_ = w.FlushCanvas(ctx, board.ID)
			}
		}
	}()
	go func() {
		defer bgWG.Done()
		for {
			select {
			case <-done:
				return
			default:
				_, _ = w.GetCanvas(ctx, board.ID)
				_, _ = w.GetDocument(ctx, board.ID)
			}
		}
	}()

	ver := board.Version
	const saves = 120
	for i := 1; i <= saves; i++ {
		next := scene.Clone()
		next.Objects[0].X = float64(i * 3)
		next.Objects[0].Y = float64(i * 2)
		saved, err := w.SaveCanvas(ctx, board.ID, ver, next)
		if err != nil {
			close(done)
			bgWG.Wait()
			t.Fatalf("SaveCanvas[%d]: %v", i, err)
		}
		ver = saved.Version
		scene = next
	}

	close(done)
	bgWG.Wait()

	if err := w.CloseCanvasSync(ctx); err != nil {
		t.Fatalf("CloseCanvasSync: %v", err)
	}
	final, err := w.GetCanvas(ctx, board.ID)
	if err != nil {
		t.Fatalf("GetCanvas after stress: %v", err)
	}
	if final.Scene.Objects[0].X != float64(saves*3) || final.Scene.Objects[0].Y != float64(saves*2) {
		t.Fatalf("final object position mismatch: got (%v,%v), want (%v,%v)",
			final.Scene.Objects[0].X, final.Scene.Objects[0].Y, float64(saves*3), float64(saves*2))
	}
}

func TestEstimateCanvasSceneBytesIncludesDescriptionAndExtra(t *testing.T) {
	t.Parallel()
	bigDesc := strings.Repeat("d", 3<<20)
	bigExtra := json.RawMessage(`"` + strings.Repeat("x", 2<<20) + `"`)

	baseScene := canvas.NewScene()
	baseScene.Objects = []canvas.Object{
		{ID: "card_1", Type: canvas.TypeCard, CardKind: canvas.CardURL, X: 0, Y: 0, Width: 200, Height: 120},
	}
	baseEst := estimateCanvasSceneBytes(baseScene)

	withDesc := baseScene.Clone()
	withDesc.Objects[0].Description = bigDesc
	descEst := estimateCanvasSceneBytes(withDesc)
	if descEst-baseEst < len(bigDesc) {
		t.Fatalf("estimateCanvasSceneBytes missed Description: base=%d withDesc=%d", baseEst, descEst)
	}

	withExtra := baseScene.Clone()
	withExtra.Extra = map[string]json.RawMessage{"sceneBlob": bigExtra}
	withExtra.Meta.Extra = map[string]json.RawMessage{"metaBlob": bigExtra}
	withExtra.Objects[0].Extra = map[string]json.RawMessage{"objBlob": bigExtra}
	withExtra.Objects[0].Style = &canvas.Style{Extra: map[string]json.RawMessage{"styleBlob": bigExtra}}
	withExtra.Objects[0].Target = &canvas.CardTarget{Extra: map[string]json.RawMessage{"targetBlob": bigExtra}}
	extraEst := estimateCanvasSceneBytes(withExtra)
	if extraEst-baseEst < 5*len(bigExtra) {
		t.Fatalf("estimateCanvasSceneBytes missed Extra fields: base=%d withExtra=%d", baseEst, extraEst)
	}
}

func TestCanvasSyncBackgroundFlushErrorDurabilityAndRecovery(t *testing.T) {
	t.Parallel()
	w, projectID, vaultDir, events, eventsMu := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	w.canvasSync.setTimings(50*time.Millisecond, 150*time.Millisecond)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Durable Error Board")
	if err != nil {
		t.Fatal(err)
	}

	// Move the vault directory offline so background persistence fails with a
	// non-conflict disk I/O error across both POSIX and Windows.
	offlineVaultDir := filepath.Join(t.TempDir(), "vault-offline")
	if err := os.Rename(vaultDir, offlineVaultDir); err != nil {
		t.Fatalf("move vaultDir offline: %v", err)
	}
	t.Cleanup(func() { _ = os.Rename(offlineVaultDir, vaultDir) })

	sc1 := board.Scene.Clone()
	sc1.Objects = []canvas.Object{
		{ID: "n1", Type: canvas.TypeNote, X: 10, Y: 10, Width: 180, Height: 90, Text: "edit 1"},
	}
	saved1, err := w.SaveCanvas(ctx, board.ID, board.Version, sc1)
	if err != nil {
		t.Fatalf("SaveCanvas 1: %v", err)
	}

	// Wait for the background flush to fail and emit a canvas_flush_error event.
	deadline := time.Now().Add(3 * time.Second)
	var sawFlushErrEvent bool
	for time.Now().Before(deadline) {
		if w.CanvasFlushError(board.ID) != nil {
			eventsMu.Lock()
			for _, ev := range *events {
				if ev.Operation == CanvasFlushErrorOperation && ev.Error != "" && len(ev.DocumentIDs) == 1 && ev.DocumentIDs[0] == board.ID {
					sawFlushErrEvent = true
					break
				}
			}
			eventsMu.Unlock()
			if sawFlushErrEvent {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if w.CanvasFlushError(board.ID) == nil {
		t.Fatal("expected CanvasFlushError to be non-nil after background flush failure")
	}
	if !sawFlushErrEvent {
		t.Fatal("expected canvas_flush_error WorkspaceChangedEvent to be emitted")
	}

	// A subsequent SaveCanvas MUST NOT clear lastFlushErr and MUST surface FlushError.
	sc2 := sc1.Clone()
	sc2.Objects[0].Text = "edit 2 while disk failing"
	saved2, err := w.SaveCanvas(ctx, board.ID, saved1.Version, sc2)
	if err != nil {
		t.Fatalf("SaveCanvas 2: %v", err)
	}
	if saved2.FlushError == "" {
		t.Fatal("expected SaveCanvas to preserve and report unrecovered FlushError")
	}
	if w.CanvasFlushError(board.ID) == nil {
		t.Fatal("SaveCanvas silently cleared CanvasFlushError")
	}
	live, err := w.GetCanvas(ctx, board.ID)
	if err != nil {
		t.Fatalf("GetCanvas: %v", err)
	}
	if live.FlushError == "" {
		t.Fatal("expected GetCanvas to expose unrecovered FlushError")
	}

	// Restore vault directory so flush can recover cleanly.
	if err := os.Rename(offlineVaultDir, vaultDir); err != nil {
		t.Fatalf("restore vaultDir: %v", err)
	}
	if err := w.FlushCanvas(ctx, board.ID); err != nil {
		t.Fatalf("FlushCanvas recovery: %v", err)
	}
	if err := w.CanvasFlushError(board.ID); err != nil {
		t.Fatalf("expected CanvasFlushError to clear after successful flush, got %v", err)
	}
	recovered, err := w.GetCanvas(ctx, board.ID)
	if err != nil || recovered.FlushError != "" {
		t.Fatalf("expected clean GetCanvas after recovery, got %+v, err=%v", recovered, err)
	}
	sc3 := sc2.Clone()
	sc3.Objects[0].Text = "edit 3 after recovery"
	saved3, err := w.SaveCanvas(ctx, board.ID, saved2.Version, sc3)
	if err != nil || saved3.FlushError != "" {
		t.Fatalf("expected clean SaveCanvas after recovery, got %+v, err=%v", saved3, err)
	}
}

func TestCanvasSyncConcurrentSaveCanvasVsApplyCanvasOpsSerialization(t *testing.T) {
	t.Parallel()
	w, projectID, _, _, _ := canvasSyncTestWorkspace(t)
	ctx := t.Context()

	w.canvasSync.setTimings(10*time.Millisecond, 30*time.Millisecond)

	board, err := w.CreateCanvas(ctx, projectID, nil, "Race Hardening Board")
	if err != nil {
		t.Fatal(err)
	}

	// Seed an initial note.
	seedScene := board.Scene.Clone()
	seedScene.Objects = []canvas.Object{
		{ID: "ui_note", Type: canvas.TypeNote, X: 0, Y: 0, Width: 180, Height: 100, Text: "initial"},
	}
	savedSeed, err := w.SaveCanvas(ctx, board.ID, board.Version, seedScene)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.FlushCanvas(ctx, board.ID); err != nil {
		t.Fatal(err)
	}

	// Race SaveCanvas (UI) against ApplyCanvasOps (MCP) at the exact same version
	// across 25 rounds. In every round, AT MOST ONE writer may succeed at ver+1
	// and the other must receive ErrConflict; committed MCP ops must never be
	// silently overwritten by a concurrent SaveCanvas at the same version.
	curVer := savedSeed.Version
	committedMCPIDs := make(map[string]bool)

	for round := 0; round < 25; round++ {
		live, err := w.GetCanvas(ctx, board.ID)
		if err != nil {
			t.Fatalf("round %d GetCanvas: %v", round, err)
		}
		if live.Version != curVer {
			t.Fatalf("round %d live.Version = %d, want %d", round, live.Version, curVer)
		}
		uiScene := live.Scene.Clone()
		uiScene.Objects[0].X = float64((round + 1) * 10)
		mcpObjID := fmt.Sprintf("mcp_note_%d", round)
		mcpObj := canvas.Object{
			ID: mcpObjID, Type: canvas.TypeNote, X: float64(round * 20), Y: 200, Width: 160, Height: 90, Text: mcpObjID,
		}

		startCh := make(chan struct{})
		var uiSaved CanvasSaved
		var uiErr error
		var mcpRes CanvasOpResult
		var mcpErr error
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			<-startCh
			uiSaved, uiErr = w.SaveCanvas(ctx, board.ID, curVer, uiScene)
		}()
		go func() {
			defer wg.Done()
			<-startCh
			mcpRes, mcpErr = w.ApplyCanvasOps(ctx, board.ID, curVer, fmt.Sprintf("op-%d", round), []canvas.Op{
				{Op: canvas.OpAddObject, Object: &mcpObj},
			})
		}()

		close(startCh)
		wg.Wait()

		// Exactly one must succeed and advance version by 1; the loser must get ErrConflict.
		switch {
		case uiErr == nil && mcpErr == nil:
			t.Fatalf("round %d: BOTH SaveCanvas (v=%d) and ApplyCanvasOps (v=%d) succeeded at version %d!",
				round, uiSaved.Version, mcpRes.Version, curVer)
		case uiErr != nil && mcpErr != nil:
			t.Fatalf("round %d: BOTH failed: uiErr=%v mcpErr=%v", round, uiErr, mcpErr)
		case uiErr == nil:
			if !errors.Is(mcpErr, model.ErrConflict) {
				t.Fatalf("round %d: expected mcp ErrConflict, got %v", round, mcpErr)
			}
			if uiSaved.Version != curVer+1 {
				t.Fatalf("round %d: uiSaved.Version = %d, want %d", round, uiSaved.Version, curVer+1)
			}
			curVer = uiSaved.Version
		case mcpErr == nil:
			if !errors.Is(uiErr, model.ErrConflict) {
				t.Fatalf("round %d: expected ui ErrConflict, got %v", round, uiErr)
			}
			if mcpRes.Version != curVer+1 {
				t.Fatalf("round %d: mcpRes.Version = %d, want %d", round, mcpRes.Version, curVer+1)
			}
			committedMCPIDs[mcpObjID] = true
			curVer = mcpRes.Version
		}
	}

	if err := w.FlushCanvas(ctx, board.ID); err != nil {
		t.Fatalf("final FlushCanvas: %v", err)
	}
	final, err := w.GetCanvas(ctx, board.ID)
	if err != nil {
		t.Fatalf("final GetCanvas: %v", err)
	}
	present := make(map[string]bool, len(final.Scene.Objects))
	for _, obj := range final.Scene.Objects {
		present[obj.ID] = true
	}
	for id := range committedMCPIDs {
		if !present[id] {
			t.Fatalf("committed MCP object %q was silently lost!", id)
		}
	}

	// Verify failed ApplyCanvasOps on a dirty canvas re-arms the flush timer so
	// dirty UI edits still auto-flush.
	w.canvasSync.setTimings(60*time.Millisecond, 120*time.Millisecond)
	dirtyScene := final.Scene.Clone()
	dirtyScene.Objects[0].Text = "dirty before failed op"
	dirtySaved, err := w.SaveCanvas(ctx, board.ID, final.Version, dirtyScene)
	if err != nil {
		t.Fatalf("SaveCanvas dirty: %v", err)
	}
	// Invalid op (missing object for add_object) must fail without stranding the dirty timer.
	if _, err := w.ApplyCanvasOps(ctx, board.ID, dirtySaved.Version, "bad-op", []canvas.Op{
		{Op: canvas.OpAddObject, Object: nil},
	}); err == nil {
		t.Fatal("expected invalid ApplyCanvasOps to fail")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !w.canvasSync.hasDirty() {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if w.canvasSync.hasDirty() {
		t.Fatal("dirty canvas failed to auto-flush after rejected ApplyCanvasOps")
	}
}
