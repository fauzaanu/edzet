package store

import (
	"fmt"
	"strings"
	"testing"

	"edzet/internal/chat"
	"edzet/internal/model"
)

func explainPlan(t *testing.T, s *Store, query string, args ...any) string {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN %q: %v", query, err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	return strings.Join(lines, "\n")
}

func TestPerformanceQueryPlansAndIndexes(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()

	// Duplicate revisions_created index must be dropped.
	var dupCount int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_schema WHERE type='index' AND name='revisions_created'").Scan(&dupCount); err != nil || dupCount != 0 {
		t.Fatalf("revisions_created still exists: count=%d err=%v", dupCount, err)
	}

	p := createProject(t, s, "Plans")
	f, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, FolderID: &f.ID, Kind: model.DocumentNote, Title: "Doc", Body: "Hello"})
	if err != nil {
		t.Fatal(err)
	}

	// getDocument must not scan folders or create an automatic index.
	docPlan := explainPlan(t, s, "SELECT "+documentColumnsQualified+
		" FROM documents d JOIN projects p ON p.id = d.project_id WHERE d.id = ?1 AND "+documentVisibleCondition, d.ID)
	if strings.Contains(docPlan, "SCAN f") || strings.Contains(docPlan, "AUTOMATIC") {
		t.Errorf("getDocument plan uses table scan or automatic index:\n%s", docPlan)
	}

	// ListProjectDocuments must not build a recursive CTE or scan folders.
	projDocsPlan := explainPlan(t, s, listProjectDocumentsQuery(documentMetaColumnsQualified), p.ID)
	if strings.Contains(projDocsPlan, "SCAN f") || strings.Contains(projDocsPlan, "AUTOMATIC") {
		t.Errorf("ListProjectDocumentMeta plan scans folders:\n%s", projDocsPlan)
	}

	// ListChatThreads(AllDocuments=true) must use chat_threads_project_active with zero temp B-tree sort.
	chatListPlan := explainPlan(t, s, "SELECT "+chatThreadQuery+
		" WHERE t.project_id = ? AND t.relation = 'chat' AND t.archived_at IS NULL ORDER BY t.updated_at DESC, t.id DESC LIMIT ?", p.ID, 20)
	if strings.Contains(chatListPlan, "USE TEMP B-TREE FOR ORDER BY") {
		t.Errorf("ListChatThreads(AllDocuments=true) still uses temp B-tree sort:\n%s", chatListPlan)
	}

	// CountChatSubagents must use chat_threads_root instead of scanning chat_threads.
	subPlan := explainPlan(t, s, `SELECT
		(SELECT COUNT(*) FROM chat_subagents WHERE parent_thread_id = ?1 AND status IN ('queued', 'running')),
		(SELECT COUNT(*) FROM chat_subagents a JOIN chat_threads p ON p.id = a.parent_thread_id
			WHERE p.root_thread_id = (SELECT root_thread_id FROM chat_threads WHERE id = ?1))`, "thread-1")
	if strings.Contains(subPlan, "SCAN p") || strings.Contains(subPlan, "SCAN chat_threads") {
		t.Errorf("CountChatSubagents scans chat_threads:\n%s", subPlan)
	}

	// FailLiveChatSubagents must use chat_subagents_live partial index.
	failPlan := explainPlan(t, s, `UPDATE chat_subagents SET status = 'failed', error = ?, finished_at = ? WHERE status IN ('queued', 'running')`, "err", "now")
	if !strings.Contains(failPlan, "chat_subagents_live") {
		t.Errorf("FailLiveChatSubagents does not use chat_subagents_live:\n%s", failPlan)
	}

	// ListRunRevisions with documentID must use revisions_run & revisions_parent_run.
	runRevPlan := explainPlan(t, s,
		"SELECT "+revisionSummaryColumns+" FROM revisions WHERE run_id <> '' AND run_id IN (?) AND document_id = ?"+
			" UNION SELECT "+revisionSummaryColumns+" FROM revisions WHERE parent_run_id <> '' AND parent_run_id IN (?) AND document_id = ?"+
			" ORDER BY created_at ASC, id ASC", "run-1", d.ID, "run-1", d.ID)
	if !strings.Contains(runRevPlan, "revisions_run") || !strings.Contains(runRevPlan, "revisions_parent_run") {
		t.Errorf("ListRunRevisions does not use run indexes:\n%s", runRevPlan)
	}

	// Verify ListChatThreads still works end-to-end with the new index.
	th, err := s.CreateChatThread(ctx, chat.Thread{ProjectID: p.ID, Title: "Main"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.ListChatThreads(ctx, chat.ListThreadsRequest{ProjectID: p.ID, AllDocuments: true, Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != th.ID {
		t.Fatalf("ListChatThreads = %+v, %v", page, err)
	}
}

func TestListDocumentMetaAndSiblingHelpers(t *testing.T) {
	t.Parallel()
	s := openTestStore(t, t.TempDir())
	ctx := t.Context()
	p := createProject(t, s, "Meta")
	f, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Sub"})
	if err != nil {
		t.Fatal(err)
	}
	css := "body { color: red; }"
	bigBody := strings.Repeat("Large document content. ", 1000)
	d1, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID, Kind: model.DocumentNote, Title: "Root Doc", Body: bigBody,
		Position: 0, HTMLCSS: &css, Layout: map[string]any{"dialect": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	d2, err := s.CreateDocument(ctx, model.Document{
		ProjectID: p.ID, FolderID: &f.ID, Kind: model.DocumentSpreadsheet, Title: "Big Sheet", Body: bigBody,
		Position: 3,
	})
	if err != nil {
		t.Fatal(err)
	}

	metaAll, err := s.ListProjectDocumentMeta(ctx, p.ID)
	if err != nil || len(metaAll) != 2 {
		t.Fatalf("ListProjectDocumentMeta = %+v, %v", metaAll, err)
	}
	if metaAll[0].ID != d1.ID || metaAll[1].ID != d2.ID {
		t.Fatalf("unexpected order: %+v", metaAll)
	}
	if metaAll[0].Body != "" || metaAll[0].HTMLCSS != nil || metaAll[0].Layout != nil {
		t.Fatalf("meta row leaked body/css/layout: %+v", metaAll[0])
	}

	versions, err := s.ListSiblingVersions(ctx, p.ID, &f.ID)
	if err != nil || versions[d2.ID] != d2.Version || len(versions) != 1 {
		t.Fatalf("ListSiblingVersions = %+v, %v", versions, err)
	}
	nextPos, err := s.NextDocumentPosition(ctx, p.ID, &f.ID)
	if err != nil || nextPos != 4 {
		t.Fatalf("NextDocumentPosition = %d, want 4 (%v)", nextPos, err)
	}
}

func BenchmarkStoreHotPaths(b *testing.B) {
	ctx := b.Context()
	dir := b.TempDir()
	s, err := Open(ctx, dir)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()

	var targetProj model.Project
	var targetDoc model.Document
	largeBody := strings.Repeat("Spreadsheet cell payload and text data for benchmarking. ", 2000) // ~114KB
	err = s.Atomic(ctx, func(tx *Store) error {
		for pi := range 5 {
			p, err := tx.CreateProject(ctx, model.Project{Name: fmt.Sprintf("Project %d", pi)})
			if err != nil {
				return err
			}
			if pi == 0 {
				targetProj = p
			}
			for fi := range 10 {
				f, err := tx.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: fmt.Sprintf("Folder %d", fi), Position: fi})
				if err != nil {
					return err
				}
				for di := range 10 {
					d, err := tx.CreateDocument(ctx, model.Document{
						ProjectID: p.ID, FolderID: &f.ID, Kind: model.DocumentNote,
						Title: fmt.Sprintf("Doc %d-%d", fi, di), Body: largeBody, Position: di,
					})
					if err != nil {
						return err
					}
					if pi == 0 && fi == 0 && di == 0 {
						targetDoc = d
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}

	b.Run("GetDocument", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.GetDocument(ctx, targetDoc.ID); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ListProjectDocuments_Full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.ListProjectDocuments(ctx, targetProj.ID); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ListProjectDocumentMeta", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := s.ListProjectDocumentMeta(ctx, targetProj.ID); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("UpdateDocument", func(b *testing.B) {
		b.ReportAllocs()
		cur := targetDoc
		for b.Loop() {
			cur.Body = "Updated prose paragraph for autosave benchmark."
			var err error
			cur, err = s.UpdateDocument(ctx, cur, cur.Version)
			if err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("RepairSearchIndexFastPath", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if err := repairSearchIndex(ctx, s.db); err != nil {
				b.Fatal(err)
			}
		}
	})
}
