package desktop

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/store"
)

// TestDesktopWorkspaceReadsStayFastDuringVaultWrite verifies that desktop RPC
// reads (GetOpenFolder, GetWorkspace, ListFolders, GetFolder, FileChatCounts,
// ProjectCounts, GetDocument) stay fast (<50ms) and never stall behind vaultMu
// or SQLite write locks while agents continuously write documents.
func TestDesktopWorkspaceReadsStayFastDuringVaultWrite(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := app.NewWorkspace(db, nil)
	defer w.CloseMediaVault()

	gate := NewTestCoreGate()
	wsSvc := NewWorkspaceService(gate, w, nil, nil, nil)
	writingSvc := NewWritingService(gate, w)

	// Before opening a folder, GetOpenFolder returns an empty folder without error.
	empty, err := wsSvc.GetOpenFolder(ctx)
	if err != nil || empty.Path != "" {
		t.Fatalf("GetOpenFolder before OpenFolder = %+v, err=%v", empty, err)
	}

	root := t.TempDir()
	opened, err := wsSvc.OpenFolder(ctx, root)
	if err != nil || opened == nil {
		t.Fatalf("OpenFolder: %+v, err=%v", opened, err)
	}
	projectID := opened.Workspace.ID

	// Verify GetOpenFolder reflects the opened folder and project updates.
	gotOpen, err := wsSvc.GetOpenFolder(ctx)
	if err != nil || gotOpen.Path != opened.Path || gotOpen.Workspace.ID != projectID {
		t.Fatalf("GetOpenFolder = %+v, err=%v", gotOpen, err)
	}

	folder, err := wsSvc.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := writingSvc.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		FolderID:  &folder.ID,
		Kind:      model.DocumentNote,
		Title:     "Agent Target",
		Body:      "Initial body",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Deterministic non-blocking check: hold a SQLite write transaction open
	// while verifying desktop navigation reads complete BEFORE the write commits.
	txEntered := make(chan struct{})
	txRelease := make(chan struct{})
	txDone := make(chan error, 1)
	go func() {
		txDone <- db.Atomic(ctx, func(tx *store.Store) error {
			if _, err := tx.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "InFlight"}); err != nil {
				return err
			}
			close(txEntered)
			<-txRelease
			return nil
		})
	}()
	<-txEntered
	if of, err := wsSvc.GetOpenFolder(ctx); err != nil || of.Workspace.ID != projectID {
		close(txRelease)
		<-txDone
		t.Fatalf("GetOpenFolder while write tx open = %+v, err=%v", of, err)
	}
	if _, err := writingSvc.GetDocument(ctx, doc.ID); err != nil {
		close(txRelease)
		<-txDone
		t.Fatalf("GetDocument while write tx open: %v", err)
	}
	if _, err := wsSvc.ListFolders(ctx, projectID, nil); err != nil {
		close(txRelease)
		<-txDone
		t.Fatalf("ListFolders while write tx open: %v", err)
	}
	close(txRelease)
	if err := <-txDone; err != nil {
		t.Fatalf("held write tx failed: %v", err)
	}

	// Simulate active agent writing documents continuously while desktop UI
	// navigates folders, reads documents, and queries open folder state.
	stop := make(chan struct{})
	var writeErr atomic.Value
	var writerWG sync.WaitGroup
	writerWG.Add(1)
	go func() {
		defer writerWG.Done()
		cur := doc
		for step := range 15 {
			cur.Body = fmt.Sprintf("Agent update %d with new content.\n", step)
			next, err := writingSvc.UpdateDocument(ctx, cur, cur.Version)
			if err != nil {
				writeErr.CompareAndSwap(nil, fmt.Errorf("UpdateDocument[%d]: %w", step, err))
				return
			}
			cur = next
		}
	}()

	var readErr atomic.Value
	const latencyLimit = 50 * time.Millisecond
	const numReaders = 4
	perReaderLatencies := make([][]time.Duration, numReaders)

	var readerWG sync.WaitGroup
	for r := range numReaders {
		readerWG.Add(1)
		go func(worker int) {
			defer readerWG.Done()
			local := make([]time.Duration, 0, 256)
			for i := 0; ; i++ {
				select {
				case <-stop:
					perReaderLatencies[worker] = local
					return
				default:
				}
				t0 := time.Now()
				var err error
				switch (worker + i) % 7 {
				case 0:
					var of model.OpenFolder
					of, err = wsSvc.GetOpenFolder(ctx)
					if err == nil && of.Workspace.ID != projectID {
						err = fmt.Errorf("unexpected OpenFolder %+v", of)
					}
				case 1:
					_, err = wsSvc.GetWorkspace(ctx)
				case 2:
					_, err = wsSvc.ListFolders(ctx, projectID, nil)
				case 3:
					_, err = wsSvc.GetFolder(ctx, folder.ID)
				case 4:
					_, err = wsSvc.FileChatCounts(ctx, projectID)
				case 5:
					_, err = wsSvc.ProjectCounts(ctx, []string{projectID})
				case 6:
					_, err = writingSvc.GetDocument(ctx, doc.ID)
				}
				local = append(local, time.Since(t0))
				if err != nil {
					readErr.CompareAndSwap(nil, err)
				}
			}
		}(r)
	}

	writerWG.Wait()
	close(stop)
	readerWG.Wait()

	if err := writeErr.Load(); err != nil {
		t.Fatalf("agent write failed: %v", err)
	}
	if err := readErr.Load(); err != nil {
		t.Fatalf("desktop read failed: %v", err)
	}
	var allLatencies []time.Duration
	for _, local := range perReaderLatencies {
		allLatencies = append(allLatencies, local...)
	}
	if len(allLatencies) == 0 {
		t.Fatal("expected concurrent desktop reads to run")
	}
	slices.Sort(allLatencies)
	p50 := allLatencies[len(allLatencies)/2]
	p95 := allLatencies[(len(allLatencies)*95)/100]
	maxLat := allLatencies[len(allLatencies)-1]
	t.Logf("desktop concurrent reads: count=%d p50=%v p95=%v max=%v", len(allLatencies), p50, p95, maxLat)
	if p95 > latencyLimit {
		t.Fatalf("desktop workspace read p95=%v exceeded %v during agent writes (count=%d p50=%v max=%v)", p95, latencyLimit, len(allLatencies), p50, maxLat)
	}

	// Verify Batch project rename is reflected immediately by GetOpenFolder.
	renamed := gotOpen.Workspace
	renamed.Name = "Renamed Studio"
	if _, err := wsSvc.Batch(ctx, []model.Command{{
		Operation: "update_project",
		Project:   &renamed,
		Version:   renamed.Version,
	}}); err != nil {
		t.Fatalf("Batch update_project: %v", err)
	}
	afterRename, err := wsSvc.GetOpenFolder(ctx)
	if err != nil || afterRename.Workspace.Name != "Renamed Studio" {
		t.Fatalf("GetOpenFolder after Batch rename = %+v, err=%v", afterRename, err)
	}
}
