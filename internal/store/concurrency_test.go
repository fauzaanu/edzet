package store

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func TestReadDBRejectsWritesAndSeesCommittedWritesImmediately(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())

	// Reader pool must reject writes at SQLite level (query_only=1).
	if _, err := s.readDB.ExecContext(ctx, `INSERT INTO projects (id, name, version, created_at, updated_at) VALUES ('ro-fail', 'Nope', 1, 'now', 'now')`); err == nil {
		t.Fatal("expected readDB to reject write statement")
	}

	// Read-your-own-writes consistency across writer -> reader pool in WAL mode.
	p, err := s.CreateProject(ctx, model.Project{Name: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	gotProject, err := s.GetProject(ctx, p.ID)
	if err != nil || gotProject.Name != "Alpha" {
		t.Fatalf("GetProject immediately after CreateProject = %+v, err=%v", gotProject, err)
	}

	doc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID,
		Kind:      model.DocumentNote,
		Title:     "Spec",
		Body:      "Initial body",
	})
	if err != nil {
		t.Fatal(err)
	}
	gotDoc, err := s.GetDocument(ctx, doc.ID)
	if err != nil || gotDoc.Body != "Initial body" {
		t.Fatalf("GetDocument immediately after CreateDocument = %+v, err=%v", gotDoc, err)
	}

	doc.Body = "Updated body"
	doc, err = s.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	gotDoc, err = s.GetDocument(ctx, doc.ID)
	if err != nil || gotDoc.Version != doc.Version || gotDoc.Body != "Updated body" {
		t.Fatalf("GetDocument immediately after UpdateDocument = %+v, err=%v", gotDoc, err)
	}
}

// TestConcurrentReadsNotBlockedByLongWriteTransaction simulates an active agent
// Atomic transaction holding the SQLite writer connection across slow work
// (such as YAML serialization and fsync) and proves UI/navigation/subagent reads
// complete in <50ms without waiting for the write transaction to commit.
func TestConcurrentReadsNotBlockedByLongWriteTransaction(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())

	p, err := s.CreateProject(ctx, model.Project{Name: "Studio"})
	if err != nil {
		t.Fatal(err)
	}
	folder, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID,
		FolderID:  &folder.ID,
		Kind:      model.DocumentNote,
		Title:     "Chapter 1",
		Body:      "Searchable unique keyword xylophone in chapter one.",
	})
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID,
		Kind:      model.DocumentSpreadsheet,
		Title:     "Budget",
		Body:      `{"sheets":[{"name":"Sheet1","cells":{}}]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	parentThread, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: p.ID, DocumentID: doc.ID, Title: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	childThread, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: p.ID, DocumentID: doc.ID, ParentThreadID: parentThread.ID, Title: "Worker"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.CreateChatSubagent(ctx, chat.Subagent{
		ParentThreadID: parentThread.ID,
		ChildThreadID:  childThread.ID,
		Role:           "research",
		Mode:           "async",
		Title:          "Research",
		Task:           "Investigate",
		Harness:        "claude",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Warm up idle reader connections (matching steady-state app behavior) so
	// latency assertions measure query execution rather than cold pure-Go SQLite
	// connection open + schema load under -race.
	var warmWG sync.WaitGroup
	for range 4 {
		warmWG.Add(1)
		go func() {
			defer warmWG.Done()
			_, _ = s.GetWorkspace(ctx)
		}()
	}
	warmWG.Wait()

	txEntered := make(chan struct{})
	releaseTx := make(chan struct{})
	txDone := make(chan error, 1)

	go func() {
		txDone <- s.Atomic(ctx, func(tx *Store) error {
			// Perform an actual write so SQLite holds the RESERVED/WAL write lock.
			if _, err := tx.UpdateDocument(ctx, model.Document{
				Record:   model.Record{ID: doc.ID},
				FolderID: doc.FolderID,
				Kind:     doc.Kind,
				Title:    doc.Title,
				Body:     "In-flight uncommitted agent edit",
			}, doc.Version); err != nil {
				return err
			}
			close(txEntered)
			<-releaseTx
			return nil
		})
	}()

	<-txEntered

	// Verify every read operation completes well under 50ms while the write
	// transaction is held open (note: releaseTx is not closed until all reads
	// finish, proving zero blocking on the writer).
	const maxReadLatency = 50 * time.Millisecond
	readOps := []struct {
		name string
		fn   func() error
	}{
		{"GetWorkspace", func() error {
			ws, err := s.GetWorkspace(ctx)
			if err == nil && !ws.Ready {
				return fmt.Errorf("workspace not ready")
			}
			return err
		}},
		{"GetDocument", func() error {
			got, err := s.GetDocument(ctx, doc.ID)
			if err == nil && got.Body != doc.Body {
				return fmt.Errorf("read saw uncommitted body %q", got.Body)
			}
			return err
		}},
		{"ListDocuments", func() error {
			_, err := s.ListDocuments(ctx, p.ID, &folder.ID)
			return err
		}},
		{"ListProjectDocumentMeta", func() error {
			_, err := s.ListProjectDocumentMeta(ctx, p.ID)
			return err
		}},
		{"ListFolders", func() error {
			_, err := s.ListFolders(ctx, p.ID, nil)
			return err
		}},
		{"GetFolder", func() error {
			_, err := s.GetFolder(ctx, folder.ID)
			return err
		}},
		{"ListProjects", func() error {
			_, err := s.ListProjects(ctx)
			return err
		}},
		{"GetChatSubagent", func() error {
			_, err := s.GetChatSubagent(ctx, sub.TaskID)
			return err
		}},
		{"ListChatSubagents", func() error {
			_, err := s.ListChatSubagents(ctx, parentThread.ID)
			return err
		}},
		{"ListChatThreads", func() error {
			_, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{ProjectID: p.ID, AllDocuments: true, Limit: 20})
			return err
		}},
		{"SavedSnapshot", func() error {
			_, err := s.SavedSnapshot(ctx, doc.ID)
			return err
		}},
		{"SearchDocuments", func() error {
			matches, err := s.SearchDocuments(ctx, p.ID, nil, "xylophone", 10)
			if err == nil && len(matches) != 1 {
				return fmt.Errorf("expected 1 search match, got %d", len(matches))
			}
			return err
		}},
		{"ChartSourceRevision", func() error {
			_, _, _, err := s.ChartSourceRevision(ctx, sheet.ID)
			return err
		}},
		{"ProjectCounts", func() error {
			_, err := s.ProjectCounts(ctx, []string{p.ID})
			return err
		}},
	}

	// Verify warm reads complete without blocking on the open write transaction
	// (releaseTx is not closed until all reads finish, proving zero blocking on
	// the writer), and that p95 latency stays well below 50ms.
	latencies := make([]time.Duration, 0, len(readOps))
	for _, op := range readOps {
		start := time.Now()
		err := op.fn()
		elapsed := time.Since(start)
		if err != nil {
			t.Errorf("%s failed while write tx was open: %v", op.name, err)
			continue
		}
		latencies = append(latencies, elapsed)
	}
	slices.Sort(latencies)
	if len(latencies) > 0 {
		p95 := latencies[(len(latencies)*95)/100]
		if p95 > maxReadLatency {
			t.Errorf("read p95 while write tx open = %v (limit %v, max=%v)", p95, maxReadLatency, latencies[len(latencies)-1])
		}
		t.Logf("reads while write tx held: count=%d p50=%v p95=%v max=%v",
			len(latencies), latencies[len(latencies)/2], p95, latencies[len(latencies)-1])
	}

	var wg sync.WaitGroup
	errs := make(chan error, len(readOps))
	for _, op := range readOps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := op.fn(); err != nil {
				errs <- fmt.Errorf("concurrent %s failed: %w", op.name, err)
			}
		}()
	}
	wg.Wait()
	close(errs)

	close(releaseTx)
	if err := <-txDone; err != nil {
		t.Fatalf("write tx failed: %v", err)
	}

	for err := range errs {
		t.Error(err)
	}

	// After commit, reader immediately sees the new version.
	after, err := s.GetDocument(ctx, doc.ID)
	if err != nil || after.Version != doc.Version+1 || after.Body != "In-flight uncommitted agent edit" {
		t.Fatalf("post-commit GetDocument = %+v, err=%v", after, err)
	}
}

// TestHeavyConcurrentAgentWritesAndUIReads hammers the store with concurrent
// agent writes (document updates, snapshots, chat messages, subagent updates)
// while UI reader goroutines continuously navigate documents, folders, and
// subagents. Every read must succeed without SQLITE_BUSY and stay under 50ms.
func TestHeavyConcurrentAgentWritesAndUIReads(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())

	p, err := s.CreateProject(ctx, model.Project{Name: "HeavyLoad"})
	if err != nil {
		t.Fatal(err)
	}
	folder, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Agents"})
	if err != nil {
		t.Fatal(err)
	}

	const numAgentDocs = 4
	docs := make([]model.Document, numAgentDocs)
	for i := range numAgentDocs {
		d, err := s.CreateDocument(ctx, model.Document{
			ProjectID: p.ID,
			FolderID:  &folder.ID,
			Kind:      model.DocumentNote,
			Title:     fmt.Sprintf("Agent Doc %d", i),
			Body:      fmt.Sprintf("Initial content for agent %d", i),
		})
		if err != nil {
			t.Fatal(err)
		}
		docs[i] = d
	}

	parentThread, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: p.ID, Title: "Orchestrator"})
	if err != nil {
		t.Fatal(err)
	}
	childThread, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: p.ID, ParentThreadID: parentThread.ID, Title: "Sub"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.CreateChatSubagent(ctx, chat.Subagent{
		ParentThreadID: parentThread.ID,
		ChildThreadID:  childThread.ID,
		Role:           "general",
		Mode:           "async",
		Title:          "Subtask",
		Task:           "Work",
		Harness:        "claude",
	})
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	var writeErrs atomic.Int64
	var firstWriteErr atomic.Value
	recordWriteErr := func(err error) {
		if err != nil {
			writeErrs.Add(1)
			firstWriteErr.CompareAndSwap(nil, err)
		}
	}

	var writers sync.WaitGroup
	// Document writer goroutines simulating active agents editing & snapshotting.
	for i := range numAgentDocs {
		writers.Add(1)
		go func(idx int) {
			defer writers.Done()
			cur := docs[idx]
			for step := range 25 {
				cur.Body = fmt.Sprintf("Agent %d edit iteration %d with prose content.", idx, step)
				next, err := s.UpdateDocument(ctx, cur, cur.Version)
				if err != nil {
					recordWriteErr(fmt.Errorf("UpdateDocument[%d:%d]: %w", idx, step, err))
					return
				}
				cur = next
				if step%5 == 0 {
					if _, err := s.CreateSnapshotWithMeta(ctx, cur.ID, cur.Version, model.RevisionMeta{
						Label:  fmt.Sprintf("step-%d", step),
						Source: model.RevisionAI,
						Kind:   model.RevisionKindAIAfter,
					}); err != nil {
						recordWriteErr(fmt.Errorf("CreateSnapshot[%d:%d]: %w", idx, step, err))
						return
					}
				}
			}
		}(i)
	}

	// Chat message + subagent writer goroutine.
	writers.Add(1)
	go func() {
		defer writers.Done()
		for step := range 40 {
			if _, err := s.AppendChatMessages(ctx, parentThread.ID, []chat.Message{{
				Role: "assistant",
				Text: fmt.Sprintf("Streaming reply chunk %d", step),
			}}); err != nil {
				recordWriteErr(fmt.Errorf("AppendChatMessages[%d]: %w", step, err))
				return
			}
			if step == 5 {
				if err := s.StartChatSubagent(ctx, sub.TaskID, "run-1"); err != nil {
					recordWriteErr(fmt.Errorf("StartChatSubagent: %w", err))
					return
				}
			}
			if step == 15 {
				if err := s.SetChatSubagentCancelledBy(ctx, sub.TaskID, chat.CancelledByUser); err != nil {
					recordWriteErr(fmt.Errorf("SetChatSubagentCancelledBy: %w", err))
					return
				}
			}
		}
	}()

	// Concurrent UI reader goroutines measuring latency under write load.
	var readers sync.WaitGroup
	var readErrs atomic.Int64
	var firstReadErr atomic.Value

	const latencyLimit = 50 * time.Millisecond
	const numReaders = 4
	perReaderLatencies := make([][]time.Duration, numReaders)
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
				start := time.Now()
				var err error
				switch (worker + i) % 5 {
				case 0:
					_, err = s.GetDocument(ctx, docs[i%numAgentDocs].ID)
				case 1:
					_, err = s.ListFolders(ctx, p.ID, nil)
				case 2:
					_, err = s.GetWorkspace(ctx)
				case 3:
					_, err = s.ListProjectDocumentMeta(ctx, p.ID)
				case 4:
					_, err = s.GetChatSubagent(ctx, sub.TaskID)
				}
				local = append(local, time.Since(start))
				if err != nil {
					readErrs.Add(1)
					firstReadErr.CompareAndSwap(nil, err)
				}
			}
		}(r)
	}

	writers.Wait()
	close(stop)
	readers.Wait()

	if n := writeErrs.Load(); n > 0 {
		t.Fatalf("encountered %d write errors, first: %v", n, firstWriteErr.Load())
	}
	if n := readErrs.Load(); n > 0 {
		t.Fatalf("encountered %d read errors, first: %v", n, firstReadErr.Load())
	}
	var allLatencies []time.Duration
	for _, local := range perReaderLatencies {
		allLatencies = append(allLatencies, local...)
	}
	if len(allLatencies) == 0 {
		t.Fatal("expected concurrent reads to execute during write load")
	}
	slices.Sort(allLatencies)
	p50 := allLatencies[len(allLatencies)/2]
	p95 := allLatencies[(len(allLatencies)*95)/100]
	maxLat := allLatencies[len(allLatencies)-1]
	t.Logf("heavy load reads: count=%d p50=%v p95=%v max=%v", len(allLatencies), p50, p95, maxLat)
	if p95 > latencyLimit {
		t.Fatalf("concurrent read p95=%v exceeded %v (count=%d p50=%v max=%v)", p95, latencyLimit, len(allLatencies), p50, maxLat)
	}
}

// TestExternalConnectionImmediateLockBusyTimeout verifies that two separate
// Store instances pointing at the same SQLite database (such as the desktop app
// and an external MCP CLI process) wait cleanly via BEGIN IMMEDIATE +
// busy_timeout instead of immediately failing with SQLITE_BUSY.
func TestExternalConnectionImmediateLockBusyTimeout(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s1 := openTestStore(t, dir)
	s2 := openTestStore(t, dir)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, st := range []*Store{s1, s2} {
		wg.Add(1)
		go func(idx int, s *Store) {
			defer wg.Done()
			for n := range 15 {
				if _, err := s.CreateProject(ctx, model.Project{Name: fmt.Sprintf("Ext-%d-%d", idx, n)}); err != nil {
					errs <- fmt.Errorf("store %d iter %d: %w", idx, n, err)
					return
				}
			}
		}(i, st)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	projects, err := s1.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 30 {
		t.Fatalf("expected 30 projects across both stores, got %d", len(projects))
	}
}

// TestConcurrentDescendantIDsConsistentSnapshot checks DescendantIDs uses the
// read pool cleanly while a writer is active.
func TestConcurrentDescendantIDsConsistentSnapshot(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	p, err := s.CreateProject(ctx, model.Project{Name: "Tree"})
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Top"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, FolderID: &f.ID, Kind: model.DocumentNote, Title: "Leaf"})
	if err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.Atomic(ctx, func(tx *Store) error {
			if _, err := tx.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Pending"}); err != nil {
				return err
			}
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	start := time.Now()
	folders, docs, err := s.DescendantIDs(ctx, p.ID, nil)
	elapsed := time.Since(start)
	close(release)
	if txErr := <-done; txErr != nil {
		t.Fatal(txErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 50*time.Millisecond {
		t.Fatalf("DescendantIDs took %v while write tx was open", elapsed)
	}
	if len(folders) != 1 || folders[0] != f.ID || len(docs) != 1 || docs[0] != d.ID {
		t.Fatalf("DescendantIDs = folders %v docs %v, want [%s] [%s]", folders, docs, f.ID, d.ID)
	}
}

// Verify context cancellation while waiting on the writer pool returns promptly.
func TestWriterRespectsContextCancellation(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())

	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- s.Atomic(ctx, func(tx *Store) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	cancelCtx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := s.CreateProject(cancelCtx, model.Project{Name: "ShouldCancel"})
	elapsed := time.Since(start)
	close(release)
	<-done

	if err == nil {
		t.Fatal("expected context deadline exceeded while writer connection held")
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("cancelled write waited %v, expected prompt cancellation", elapsed)
	}
}
