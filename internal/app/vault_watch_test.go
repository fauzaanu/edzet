package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"edzet/internal/model"
	"edzet/internal/store"
)

func unsetVaultEnv(t *testing.T) {
	t.Helper()
	t.Setenv("EDZET_VAULT_DIR", "")
	t.Setenv("DIVES_VAULT_DIR", "")
	t.Setenv("FUSEDOCS_VAULT_DIR", "")
}

type eventCollector struct {
	mu     sync.Mutex
	events []WorkspaceChangedEvent
	ch     chan WorkspaceChangedEvent
}

func newEventCollector() *eventCollector {
	return &eventCollector{ch: make(chan WorkspaceChangedEvent, 64)}
}

func (c *eventCollector) Publish(ev WorkspaceChangedEvent) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
	select {
	case c.ch <- ev:
	default:
	}
}

func (c *eventCollector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.events)
}

func (c *eventCollector) snapshot() []WorkspaceChangedEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]WorkspaceChangedEvent, len(c.events))
	copy(out, c.events)
	return out
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, desc)
}

func TestInitVaultFastExistingIndexedVaultZeroDiskReads(t *testing.T) {
	unsetVaultEnv(t)
	ctx := t.Context()
	dbDir := t.TempDir()
	vaultDir := t.TempDir()

	// Seed an indexed vault via normal OpenFolder.
	db1, err := store.Open(ctx, dbDir)
	if err != nil {
		t.Fatal(err)
	}
	w1 := NewWorkspace(db1, nil)
	writeVaultFile(t, vaultDir, "Target.edzet", "---\nedzet: 1\ntitle: Target\n---\nTarget body\n")
	writeVaultFile(t, vaultDir, "Source.edzet", "---\nedzet: 1\ntitle: Source\n---\nLinks to [[Target]]\n")
	writeVaultFile(t, vaultDir, "Notes/Sub.edzet", "---\nedzet: 1\ntitle: Sub\n---\nSub body\n")
	for i := range 10 {
		writeVaultFile(t, vaultDir, fmt.Sprintf("Extra %02d.edzet", i), fmt.Sprintf("---\nedzet: 1\ntitle: Extra %02d\n---\nBody %d\n", i, i))
	}
	settle(t, vaultDir)
	opened1, err := w1.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	docs1 := documentTitles(t, w1, opened1.Workspace.ID)
	w1.CloseMediaVault()
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	// Re-open SQLite in a fresh Workspace and lock EVERY document file on disk
	// so any attempt by InitVaultFast to read file bodies fails immediately.
	db2, err := store.Open(ctx, dbDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	ev := newEventCollector()
	w2 := NewWorkspace(db2, ev)
	defer w2.CloseMediaVault()

	allFiles := []string{"Target.edzet", "Source.edzet", "Notes/Sub.edzet"}
	for i := range 10 {
		allFiles = append(allFiles, fmt.Sprintf("Extra %02d.edzet", i))
	}
	unlock := lockFiles(t, opened1.Path, allFiles...)
	needsSync, err := w2.InitVaultFast(ctx)
	if err != nil {
		unlock()
		t.Fatalf("InitVaultFast failed with locked files (must not read file bodies): %v", err)
	}
	if !needsSync {
		unlock()
		t.Fatal("InitVaultFast returned needsSync=false for active vault")
	}

	// Verify immediate SQLite-backed queries work cleanly BEFORE SyncVaultBackground
	// while files remain locked on disk.
	if got := w2.OpenVaultPath(); got != opened1.Path {
		unlock()
		t.Fatalf("OpenVaultPath = %q, want %q", got, opened1.Path)
	}
	openInfo, err := w2.GetOpenFolder(ctx)
	if err != nil || openInfo.Workspace.ID != opened1.Workspace.ID || openInfo.Path != opened1.Path {
		unlock()
		t.Fatalf("GetOpenFolder = %+v, %v", openInfo, err)
	}
	snapPath, snapProj, ok := w2.ActiveProjectSnapshot()
	if !ok || snapPath != opened1.Path || snapProj.ID != opened1.Workspace.ID {
		unlock()
		t.Fatalf("ActiveProjectSnapshot = (%q, %+v, %v)", snapPath, snapProj, ok)
	}
	projects, err := w2.ListProjects(ctx)
	if err != nil || len(projects) == 0 || projects[0].ID != opened1.Workspace.ID {
		unlock()
		t.Fatalf("ListProjects = %+v, %v", projects, err)
	}
	folders, err := w2.ListFolders(ctx, opened1.Workspace.ID, nil)
	if err != nil || len(folders) != 1 || folders[0].Name != "Notes" {
		unlock()
		t.Fatalf("ListFolders = %+v, %v", folders, err)
	}
	rootDocs, err := w2.ListDocuments(ctx, opened1.Workspace.ID, nil)
	if err != nil || len(rootDocs) != 12 {
		unlock()
		t.Fatalf("ListDocuments(root) = %d, %v", len(rootDocs), err)
	}
	gotSrc, err := w2.GetDocument(ctx, docs1["Source"].ID)
	if err != nil || gotSrc.Body != "Links to [[Target]]\n" {
		unlock()
		t.Fatalf("GetDocument(Source) = %+v, %v", gotSrc, err)
	}
	if settings, err := w2.GetSettings(ctx); err != nil || len(settings) == 0 {
		unlock()
		t.Fatalf("GetSettings: %d, %v", len(settings), err)
	}
	unlock()

	// Subcase A: SyncVaultBackground with no external changes hydrates snapshot
	// and VaultIndex without emitting a spurious WorkspaceChanged event.
	if err := w2.SyncVaultBackground(ctx); err != nil {
		t.Fatalf("SyncVaultBackground (unchanged): %v", err)
	}
	if ev.count() != 0 {
		t.Fatalf("expected 0 WorkspaceChanged events on unchanged SyncVaultBackground, got %d: %+v", ev.count(), ev.snapshot())
	}
	if bl, err := w2.Backlinks(docs1["Target"].ID); err != nil || len(bl) != 1 || bl[0].SourceID != docs1["Source"].ID {
		t.Fatalf("VaultIndex backlinks after SyncVaultBackground = %+v, %v", bl, err)
	}

	// Snapshot must now be populated so the next background refresh reads 0 files.
	unlock = lockFiles(t, opened1.Path, allFiles...)
	syncsBefore := w2.vaultSyncs
	refreshEv, err := w2.refreshVault(ctx, true)
	unlock()
	if err != nil || w2.vaultSyncs != syncsBefore || len(refreshEv.EntityIDs) != 0 {
		t.Fatalf("refreshVault after settled SyncVaultBackground did work: syncs=%d ev=%+v err=%v", w2.vaultSyncs-syncsBefore, refreshEv, err)
	}

	// Subcase B: Re-open with an offline external edit on disk -> SyncVaultBackground
	// reconciles the edit and emits WorkspaceChanged.
	writeVaultFile(t, opened1.Path, "Target.edzet", fmt.Sprintf("---\nedzet: 1\nid: %s\ntitle: Target\n---\nEdited offline\n", docs1["Target"].ID))
	ev3 := newEventCollector()
	w3 := NewWorkspace(db2, ev3)
	defer w3.CloseMediaVault()

	needsSync, err = w3.InitVaultFast(ctx)
	if err != nil || !needsSync {
		t.Fatalf("InitVaultFast (offline edit): needsSync=%v err=%v", needsSync, err)
	}
	if err := w3.SyncVaultBackground(ctx); err != nil {
		t.Fatalf("SyncVaultBackground (offline edit): %v", err)
	}
	if ev3.count() != 1 {
		t.Fatalf("expected 1 WorkspaceChanged event after offline edit, got %d: %+v", ev3.count(), ev3.snapshot())
	}
	updated, err := w3.GetDocument(ctx, docs1["Target"].ID)
	if err != nil || updated.Body != "Edited offline\n" {
		t.Fatalf("updated Target = %+v, %v", updated, err)
	}
}

func TestInitVaultFastClosedVaultReturnsNeedsSyncFalse(t *testing.T) {
	unsetVaultEnv(t)
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w1 := NewWorkspace(db, nil)
	defer w1.CloseMediaVault()
	opened, err := w1.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := w1.RemoveFolderCard(ctx, opened.Path); err != nil {
		t.Fatal(err)
	}

	w2 := NewWorkspace(db, nil)
	defer w2.CloseMediaVault()
	needsSync, err := w2.InitVaultFast(ctx)
	if err != nil {
		t.Fatalf("InitVaultFast on closed vault: %v", err)
	}
	if needsSync {
		t.Fatal("expected needsSync=false when user explicitly closed active vault")
	}
	if got := w2.OpenVaultPath(); got != "" {
		t.Fatalf("OpenVaultPath = %q, want empty", got)
	}
}

func TestInitVaultFastBrandNewVaultAndSyncBackground(t *testing.T) {
	unsetVaultEnv(t)
	ctx := t.Context()
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)

	writeVaultFile(t, vaultDir, "Welcome.edzet", "---\nedzet: 1\ntitle: Welcome\n---\nHello new vault\n")
	writeVaultFile(t, vaultDir, "Guides/Start.edzet", "---\nedzet: 1\ntitle: Start\n---\nLinks to [[Welcome]]\n")
	settle(t, vaultDir)

	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ev := newEventCollector()
	w := NewWorkspace(db, ev)
	defer w.CloseMediaVault()

	// Lock files during InitVaultFast to prove brand-new vault init does not scan files.
	unlock := lockFiles(t, vaultDir, "Welcome.edzet", "Guides/Start.edzet")
	needsSync, err := w.InitVaultFast(ctx)
	unlock()
	if err != nil {
		t.Fatalf("InitVaultFast on brand-new vault: %v", err)
	}
	if !needsSync {
		t.Fatal("expected needsSync=true on brand-new vault")
	}
	openInfo, err := w.GetOpenFolder(ctx)
	if err != nil || openInfo.Workspace.ID == "" {
		t.Fatalf("GetOpenFolder after brand-new InitVaultFast = %+v, %v", openInfo, err)
	}
	if docs, err := w.ListDocuments(ctx, openInfo.Workspace.ID, nil); err != nil || len(docs) != 0 {
		t.Fatalf("expected 0 indexed docs before SyncVaultBackground, got %d, %v", len(docs), err)
	}

	if err := w.SyncVaultBackground(ctx); err != nil {
		t.Fatalf("SyncVaultBackground on brand-new vault: %v", err)
	}
	if ev.count() == 0 {
		t.Fatal("expected WorkspaceChanged event after SyncVaultBackground loaded new vault files")
	}
	docs := documentTitles(t, w, openInfo.Workspace.ID)
	if len(docs) != 2 || docs["Welcome"].Body != "Hello new vault\n" || docs["Start"].FolderID == nil {
		t.Fatalf("indexed docs after brand-new SyncVaultBackground = %+v", docs)
	}
	if bl, err := w.Backlinks(docs["Welcome"].ID); err != nil || len(bl) != 1 || bl[0].SourceID != docs["Start"].ID {
		t.Fatalf("VaultIndex backlinks after brand-new SyncVaultBackground = %+v, %v", bl, err)
	}
}

func TestInitVaultFastLegacyMigrationDeferred(t *testing.T) {
	unsetVaultEnv(t)
	ctx := t.Context()
	vaultDir := t.TempDir()
	t.Setenv("EDZET_VAULT_DIR", vaultDir)

	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Seed a legacy pre-vault SQLite project and document with no vault_roots rows.
	proj, err := db.CreateProject(ctx, model.Project{Name: "Legacy Project"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := db.CreateDocument(ctx, model.Document{
		ProjectID: proj.ID,
		Kind:      model.DocumentNote,
		Title:     "Legacy Note",
		Body:      "Stored only in SQLite",
	})
	if err != nil {
		t.Fatal(err)
	}

	ev := newEventCollector()
	w := NewWorkspace(db, ev)
	defer w.CloseMediaVault()

	needsSync, err := w.InitVaultFast(ctx)
	if err != nil || !needsSync {
		t.Fatalf("InitVaultFast legacy: needsSync=%v err=%v", needsSync, err)
	}
	// Legacy project and document are readable immediately before disk materialization.
	gotDoc, err := w.GetDocument(ctx, doc.ID)
	if err != nil || gotDoc.Body != "Stored only in SQLite" {
		t.Fatalf("GetDocument before legacy migration = %+v, %v", gotDoc, err)
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "Legacy Note.edzet")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy file not yet materialized during InitVaultFast, stat err=%v", err)
	}

	if err := w.SyncVaultBackground(ctx); err != nil {
		t.Fatalf("SyncVaultBackground legacy migration: %v", err)
	}
	if _, err := os.Stat(filepath.Join(vaultDir, "Legacy Note.edzet")); err != nil {
		t.Fatalf("expected Legacy Note.edzet materialized after SyncVaultBackground: %v", err)
	}
	if ev.count() == 0 {
		t.Fatal("expected WorkspaceChanged after legacy migration")
	}
}

func TestInitVaultFastConcurrentWriteAndTriggerVaultSync(t *testing.T) {
	unsetVaultEnv(t)
	ctx := t.Context()
	dbDir := t.TempDir()
	vaultDir := t.TempDir()

	db, err := store.Open(ctx, dbDir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w1 := NewWorkspace(db, nil)
	writeVaultFile(t, vaultDir, "Shared.edzet", "---\nedzet: 1\ntitle: Shared\n---\nInitial\n")
	for i := range 20 {
		writeVaultFile(t, vaultDir, fmt.Sprintf("Pad %02d.edzet", i), "---\nedzet: 1\n---\n"+strings.Repeat("padding ", 100)+"\n")
	}
	settle(t, vaultDir)
	opened, err := w1.OpenFolder(ctx, vaultDir)
	if err != nil {
		t.Fatal(err)
	}
	shared := documentTitles(t, w1, opened.Workspace.ID)["Shared"]
	w1.CloseMediaVault()

	w2 := NewWorkspace(db, nil)
	defer w2.CloseMediaVault()
	needsSync, err := w2.InitVaultFast(ctx)
	if err != nil || !needsSync {
		t.Fatalf("InitVaultFast: needsSync=%v err=%v", needsSync, err)
	}

	// Run SyncVaultBackground concurrently with a document write and TriggerVaultSync.
	var wg sync.WaitGroup
	errCh := make(chan error, 3)
	wg.Add(3)
	go func() {
		defer wg.Done()
		if err := w2.SyncVaultBackground(ctx); err != nil {
			errCh <- fmt.Errorf("SyncVaultBackground: %w", err)
		}
	}()
	go func() {
		defer wg.Done()
		doc := shared
		doc.Body = "Updated concurrently\n"
		if _, err := w2.UpdateDocument(ctx, doc, doc.Version); err != nil {
			errCh <- fmt.Errorf("UpdateDocument: %w", err)
		}
	}()
	go func() {
		defer wg.Done()
		if err := w2.TriggerVaultSync(ctx); err != nil {
			errCh <- fmt.Errorf("TriggerVaultSync: %w", err)
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	got, err := w2.GetDocument(ctx, shared.ID)
	if err != nil || got.Body != "Updated concurrently\n" {
		t.Fatalf("concurrent write lost: got=%+v err=%v", got, err)
	}

	// TriggerVaultSync also picks up an external edit immediately.
	writeVaultFile(t, opened.Path, "Shared.edzet", fmt.Sprintf("---\nedzet: 1\nid: %s\ntitle: Shared\n---\nExternal trigger edit\n", shared.ID))
	if err := w2.TriggerVaultSync(ctx); err != nil {
		t.Fatalf("TriggerVaultSync external edit: %v", err)
	}
	got, err = w2.GetDocument(ctx, shared.ID)
	if err != nil || got.Body != "External trigger edit\n" {
		t.Fatalf("TriggerVaultSync missed external edit: got=%+v err=%v", got, err)
	}
}

func TestWatchVaultOSNotificationsDetectAllChangesFast(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("OS watcher test requires darwin, linux, or windows")
	}

	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ev := newEventCollector()
	w := NewWorkspace(db, ev)
	defer w.CloseMediaVault()

	root := t.TempDir()
	writeVaultFile(t, root, "Seed.edzet", "---\nedzet: 1\ntitle: Seed\n---\nSeed body\n")
	settle(t, root)
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	project := opened.Workspace.ID

	watchCtx, cancelWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		w.WatchVault(watchCtx)
	}()
	defer func() {
		cancelWatch()
		select {
		case <-watchDone:
		case <-time.After(2 * time.Second):
			t.Error("WatchVault did not stop promptly on context cancel")
		}
	}()

	rt := w.watchRuntime()
	waitForCondition(t, time.Second, "OS watcher attached", func() bool {
		watchedRoot, watcher := rt.watchedState()
		return watchedRoot == opened.Path && watcher != nil
	})

	// 1. External file create (must be detected well under 1s, not 60s fallback).
	start := time.Now()
	writeVaultFile(t, opened.Path, "Created.edzet", "---\nedzet: 1\ntitle: Created\n---\nCreated body\n")
	waitForCondition(t, 950*time.Millisecond, "external file create", func() bool {
		docs := documentTitles(t, w, project)
		return docs["Created"].Body == "Created body\n"
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("external create took %v (want < 1s)", elapsed)
	}
	createdDoc := documentTitles(t, w, project)["Created"]

	// 2. External in-place file edit (os.WriteFile truncates & writes in-place).
	start = time.Now()
	writeVaultFile(t, opened.Path, "Created.edzet", fmt.Sprintf("---\nedzet: 1\nid: %s\ntitle: Created\n---\nEdited in place\n", createdDoc.ID))
	waitForCondition(t, 950*time.Millisecond, "external in-place edit", func() bool {
		doc, err := w.GetDocument(ctx, createdDoc.ID)
		return err == nil && doc.Body == "Edited in place\n"
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("external in-place edit took %v (want < 1s)", elapsed)
	}

	// 3. External file rename.
	start = time.Now()
	if err := os.Rename(filepath.Join(opened.Path, "Created.edzet"), filepath.Join(opened.Path, "Renamed.edzet")); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 950*time.Millisecond, "external file rename", func() bool {
		_, err := os.Stat(filepath.Join(opened.Path, "Renamed.edzet"))
		if err != nil {
			return false
		}
		entry, err := db.VaultEntryByID(ctx, createdDoc.ID)
		return err == nil && entry.Path == "Renamed.edzet"
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("external rename took %v (want < 1s)", elapsed)
	}

	// 4. External new subfolder creation + file inside it + subsequent in-place edit.
	start = time.Now()
	writeVaultFile(t, opened.Path, "NewSub/Nested.edzet", "---\nedzet: 1\ntitle: Nested\n---\nNested initial\n")
	waitForCondition(t, 950*time.Millisecond, "external subfolder + file create", func() bool {
		docs := documentTitles(t, w, project)
		return docs["Nested"].Body == "Nested initial\n" && docs["Nested"].FolderID != nil
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("external subfolder create took %v (want < 1s)", elapsed)
	}
	nestedDoc := documentTitles(t, w, project)["Nested"]

	// Follow-up in-place edit inside the dynamically discovered subfolder.
	start = time.Now()
	writeVaultFile(t, opened.Path, "NewSub/Nested.edzet", fmt.Sprintf("---\nedzet: 1\nid: %s\ntitle: Nested\n---\nNested edited\n", nestedDoc.ID))
	waitForCondition(t, 950*time.Millisecond, "in-place edit inside new subfolder", func() bool {
		doc, err := w.GetDocument(ctx, nestedDoc.ID)
		return err == nil && doc.Body == "Nested edited\n"
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("edit inside new subfolder took %v (want < 1s)", elapsed)
	}

	// 5. External file delete.
	start = time.Now()
	if err := os.Remove(filepath.Join(opened.Path, "Renamed.edzet")); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, 950*time.Millisecond, "external file delete", func() bool {
		_, err := w.GetDocument(ctx, createdDoc.ID)
		return err != nil
	})
	if elapsed := time.Since(start); elapsed >= time.Second {
		t.Fatalf("external delete took %v (want < 1s)", elapsed)
	}
}

func TestWatchVaultNoSelfWriteEchoWithLiveWatcher(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ev := newEventCollector()
	w := NewWorkspace(db, ev)
	defer w.CloseMediaVault()

	root := t.TempDir()
	writeVaultFile(t, root, "Note.edzet", "---\nedzet: 1\ntitle: Note\n---\nInitial body\n")
	settle(t, root)
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	doc := documentTitles(t, w, opened.Workspace.ID)["Note"]

	watchCtx, cancelWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		w.WatchVault(watchCtx)
	}()
	defer func() {
		cancelWatch()
		<-watchDone
	}()

	rt := w.watchRuntime()
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		waitForCondition(t, time.Second, "OS watcher attached", func() bool {
			watchedRoot, watcher := rt.watchedState()
			return watchedRoot == opened.Path && watcher != nil
		})
	}

	syncsBefore := w.vaultSyncs
	eventsBefore := ev.count()

	doc.Body = "Saved by Edzet\n"
	doc, err = w.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}

	// Wait past the debounce window so any OS notifications from Edzet's atomic
	// save are delivered and processed by WatchVault.
	time.Sleep(watchDebounceWindow + 250*time.Millisecond)

	w.vaultMu.Lock()
	syncsAfter := w.vaultSyncs
	w.vaultMu.Unlock()
	if syncsAfter != syncsBefore {
		t.Fatalf("live WatchVault echoed Edzet's own save: vaultSyncs increased by %d", syncsAfter-syncsBefore)
	}
	allEvents := ev.snapshot()[eventsBefore:]
	for _, item := range allEvents {
		if item.Operation == "refresh_vault" {
			t.Fatalf("live WatchVault published redundant refresh_vault after Edzet's own save: %+v", item)
		}
	}
}

func TestWatchVaultSwitchVaultAndCancelClosesResources(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("OS watcher test requires darwin, linux, or windows")
	}

	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := NewWorkspace(db, nil)
	defer w.CloseMediaVault()

	rootA := t.TempDir()
	rootB := t.TempDir()
	writeVaultFile(t, rootA, "Alpha.edzet", "---\nedzet: 1\ntitle: Alpha\n---\nA\n")
	writeVaultFile(t, rootB, "Beta.edzet", "---\nedzet: 1\ntitle: Beta\n---\nB\n")
	settle(t, rootA)
	settle(t, rootB)

	openedA, err := w.OpenFolder(ctx, rootA)
	if err != nil {
		t.Fatal(err)
	}

	watchCtx, cancelWatch := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		w.WatchVault(watchCtx)
	}()

	rt := w.watchRuntime()
	waitForCondition(t, time.Second, "watcher attached to vault A", func() bool {
		watchedRoot, watcher := rt.watchedState()
		return watchedRoot == openedA.Path && watcher != nil
	})
	_, watcherA := rt.watchedState()

	// Switch to vault B -> watcher must close A's watcher and re-attach to B.
	openedB, err := w.OpenFolder(ctx, rootB)
	if err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, time.Second, "watcher re-targeted to vault B", func() bool {
		watchedRoot, watcher := rt.watchedState()
		return watchedRoot == openedB.Path && watcher != nil && watcher != watcherA
	})
	_, watcherB := rt.watchedState()

	if dw, ok := watcherA.(interface{ openFDCount() int }); ok {
		if got := dw.openFDCount(); got != 0 {
			t.Fatalf("old vault A watcher still holds %d open FDs after switch", got)
		}
	}

	// External create in vault B is detected quickly.
	writeVaultFile(t, openedB.Path, "Gamma.edzet", "---\nedzet: 1\ntitle: Gamma\n---\nG\n")
	waitForCondition(t, 950*time.Millisecond, "external file in switched vault B", func() bool {
		return documentTitles(t, w, openedB.Workspace.ID)["Gamma"].Body == "G\n"
	})

	// Closing active vault detaches watcher and releases FDs.
	if err := w.RemoveFolderCard(ctx, openedB.Path); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, time.Second, "watcher detached on vault close", func() bool {
		watchedRoot, watcher := rt.watchedState()
		return watchedRoot == "" && watcher == nil
	})
	if dw, ok := watcherB.(interface{ openFDCount() int }); ok {
		if got := dw.openFDCount(); got != 0 {
			t.Fatalf("vault B watcher still holds %d open FDs after RemoveFolderCard", got)
		}
	}

	// Re-open A, then cancel ctx and confirm clean exit with zero open FDs.
	if _, err := w.OpenFolder(ctx, rootA); err != nil {
		t.Fatal(err)
	}
	waitForCondition(t, time.Second, "watcher re-attached to vault A", func() bool {
		watchedRoot, watcher := rt.watchedState()
		return watchedRoot == openedA.Path && watcher != nil
	})
	_, watcherA2 := rt.watchedState()

	cancelWatch()
	select {
	case <-watchDone:
	case <-time.After(2 * time.Second):
		t.Fatal("WatchVault did not exit after ctx cancel")
	}
	if dw, ok := watcherA2.(interface{ openFDCount() int }); ok {
		if got := dw.openFDCount(); got != 0 {
			t.Fatalf("watcher still holds %d open FDs after ctx cancel", got)
		}
	}
}

func TestWatchVaultFDCapGracefulDegradation(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("FD cap degradation test targets darwin kqueue budget")
	}

	root := t.TempDir()
	writeVaultFile(t, root, "Dir1/A.edzet", "---\nedzet: 1\n---\nA\n")
	writeVaultFile(t, root, "Dir2/B.edzet", "---\nedzet: 1\n---\nB\n")
	for i := range 8 {
		writeVaultFile(t, root, fmt.Sprintf("Root %02d.edzet", i), "---\nedzet: 1\n---\nR\n")
	}

	watchMaxFDsOverride.Store(4)
	defer watchMaxFDsOverride.Store(0)

	watcher, err := newOSVaultWatcher(root)
	if err != nil {
		t.Fatalf("newOSVaultWatcher with low FD cap failed: %v", err)
	}
	defer watcher.Close()

	if !watcher.Degraded() {
		t.Fatal("expected watcher.Degraded()=true when files exceed FD cap")
	}
	if dw, ok := watcher.(interface{ openFDCount() int }); ok {
		if got := dw.openFDCount(); got > 4 || got < 3 {
			t.Fatalf("openFDCount = %d, want between 3 (all dirs) and 4 (cap)", got)
		}
	}

	// Directory watches must still fire immediately when a new file is created.
	writeVaultFile(t, root, "Dir1/New.edzet", "---\nedzet: 1\n---\nNew\n")
	select {
	case <-watcher.Events():
	case <-time.After(time.Second):
		t.Fatal("degraded watcher did not fire directory event for new file")
	}

	if err := watcher.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if dw, ok := watcher.(interface{ openFDCount() int }); ok {
		if got := dw.openFDCount(); got != 0 {
			t.Fatalf("openFDCount after Close = %d, want 0", got)
		}
	}
}

func TestDefaultVaultDirIgnoresLegacyFolderAndUsesEdzetDocuments(t *testing.T) {
	unsetVaultEnv(t)
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	docsDir := filepath.Join(fakeHome, "Documents")
	for _, legacyName := range []string{"FuseDocs", "Fusedocs", "Edzet"} {
		if err := os.MkdirAll(filepath.Join(docsDir, legacyName), 0755); err != nil {
			t.Fatalf("mkdir %s: %v", legacyName, err)
		}
	}

	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	w := NewWorkspace(st, nil)
	got, ok, err := w.resolveInitVaultPath(ctx)
	if err != nil {
		t.Fatalf("resolveInitVaultPath: %v", err)
	}
	if !ok {
		t.Fatal("expected ok=true for default vault path")
	}
	want := filepath.Join(docsDir, "edzet-documents")
	if got != want {
		t.Fatalf("default vault path = %q, want %q", got, want)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Fatalf("expected %q to exist as directory, err=%v", want, err)
	}
}
