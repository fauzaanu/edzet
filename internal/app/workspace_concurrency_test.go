package app

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/model"
	"edzet/internal/store"
)

// TestWorkspaceReadsStayFastDuringHeavyAgentWrites verifies that UI navigation
// reads (GetWorkspace, GetDocument, ListDocuments, ListProjectDocumentMeta,
// ListFolders, GetFolder, ListProjects, GetProject) stay under 50ms even while
// concurrent agent mutations hold vaultMu + SQLite write transactions + disk
// fsyncs in the same vault.
func TestWorkspaceReadsStayFastDuringHeavyAgentWrites(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	w := NewWorkspace(db, nil)
	defer w.CloseMediaVault()

	root := t.TempDir()
	opened, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	projectID := opened.Workspace.ID

	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	var docs []model.Document
	for i := range 3 {
		d, err := w.CreateDocument(ctx, model.Document{
			ProjectID: projectID,
			FolderID:  &folder.ID,
			Kind:      model.DocumentNote,
			Title:     fmt.Sprintf("Doc %d", i),
			Body:      fmt.Sprintf("Initial content %d", i),
		})
		if err != nil {
			t.Fatal(err)
		}
		docs = append(docs, d)
	}

	// Verify ListProjects does NOT block even when vaultMu is explicitly held
	// (simulating an in-flight disk scan or fsync inside atomicSync).
	w.vaultMu.Lock()
	start := time.Now()
	projects, err := w.ListProjects(ctx)
	elapsed := time.Since(start)
	w.vaultMu.Unlock()
	if err != nil {
		t.Fatalf("ListProjects while vaultMu held: %v", err)
	}
	if len(projects) == 0 || projects[0].ID != projectID {
		t.Fatalf("ListProjects did not place active project first: %+v", projects)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("ListProjects took %v while vaultMu held (limit 50ms)", elapsed)
	}

	// Run concurrent document writes (hitting SQLite + vault disk fsync + VaultIndex)
	// alongside continuous navigation reads.
	stop := make(chan struct{})
	var writeErr atomic.Value
	var writers sync.WaitGroup
	for i := range len(docs) {
		writers.Add(1)
		go func(idx int) {
			defer writers.Done()
			cur := docs[idx]
			for step := range 10 {
				cur.Body = fmt.Sprintf("Agent %d wrote paragraph %d.\n", idx, step)
				next, err := w.UpdateDocument(ctx, cur, cur.Version)
				if err != nil {
					writeErr.CompareAndSwap(nil, fmt.Errorf("UpdateDocument[%d:%d]: %w", idx, step, err))
					return
				}
				cur = next
			}
		}(i)
	}

	var readErr atomic.Value
	const latencyLimit = 50 * time.Millisecond
	const numReaders = 4
	perReaderLatencies := make([][]time.Duration, numReaders)

	var readers sync.WaitGroup
	for r := range numReaders {
		readers.Add(1)
		go func(worker int) {
			defer readers.Done()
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
					_, err = w.GetWorkspace(ctx)
				case 1:
					_, err = w.GetDocument(ctx, docs[i%len(docs)].ID)
				case 2:
					_, err = w.ListDocuments(ctx, projectID, &folder.ID)
				case 3:
					_, err = w.ListProjectDocumentMeta(ctx, projectID)
				case 4:
					_, err = w.ListFolders(ctx, projectID, nil)
				case 5:
					_, err = w.GetFolder(ctx, folder.ID)
				case 6:
					_, err = w.ListProjects(ctx)
				}
				local = append(local, time.Since(t0))
				if err != nil {
					readErr.CompareAndSwap(nil, err)
				}
			}
		}(r)
	}

	writers.Wait()
	close(stop)
	readers.Wait()

	if err := writeErr.Load(); err != nil {
		t.Fatalf("concurrent agent write failed: %v", err)
	}
	if err := readErr.Load(); err != nil {
		t.Fatalf("concurrent workspace read failed: %v", err)
	}
	var allLatencies []time.Duration
	for _, local := range perReaderLatencies {
		allLatencies = append(allLatencies, local...)
	}
	if len(allLatencies) == 0 {
		t.Fatal("expected concurrent workspace reads to execute")
	}
	slices.Sort(allLatencies)
	p50 := allLatencies[len(allLatencies)/2]
	p95 := allLatencies[(len(allLatencies)*95)/100]
	maxLat := allLatencies[len(allLatencies)-1]
	t.Logf("workspace concurrent reads: count=%d p50=%v p95=%v max=%v", len(allLatencies), p50, p95, maxLat)
	if p95 > latencyLimit {
		t.Fatalf("workspace read p95=%v exceeded %v during agent writes (count=%d p50=%v max=%v)", p95, latencyLimit, len(allLatencies), p50, maxLat)
	}
}
