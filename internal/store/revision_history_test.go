package store

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

func TestMigration013FromSchema13(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dir := t.TempDir()
	s := openTestStore(t, dir)
	project, err := s.CreateProject(ctx, model.Project{Name: "Migrate"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Legacy", Body: "Hello legacy"})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a schema-13 database by rebuilding revisions with only pre-013 columns.
	if _, err := s.db.ExecContext(ctx, `
		DROP INDEX IF EXISTS revisions_doc_created;
		DROP INDEX IF EXISTS revisions_run;
		DROP INDEX IF EXISTS revisions_parent_run;
		DROP INDEX IF EXISTS revisions_thread;
		CREATE TABLE revisions_v13 (
			id TEXT PRIMARY KEY NOT NULL,
			document_id TEXT NOT NULL REFERENCES documents(id),
			version INTEGER NOT NULL CHECK (version > 0),
			label TEXT NOT NULL,
			source TEXT NOT NULL CHECK (source IN ('user', 'ai', 'mcp', 'restore')),
			snapshot_json TEXT NOT NULL CHECK (json_valid(snapshot_json)),
			created_at TEXT NOT NULL
		);
		INSERT INTO revisions_v13 VALUES ('rev-13', ?, 1, 'Saved v13', 'user', '{"kind":"note","title":"Legacy","body":"Hello legacy","sections":[]}', '2026-01-01T00:00:00Z');
		DROP TABLE revisions;
		ALTER TABLE revisions_v13 RENAME TO revisions;
		CREATE INDEX revisions_created ON revisions(document_id, created_at, id);
		PRAGMA user_version = 13;
	`, doc.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded := openTestStore(t, dir)
	ws, err := upgraded.GetWorkspace(ctx)
	if err != nil || !ws.Ready || ws.SchemaVersion != schemaVersion {
		t.Fatalf("workspace after migration 013 = %+v, err = %v", ws, err)
	}
	rev, err := upgraded.GetRevision(ctx, "rev-13")
	if err != nil {
		t.Fatal(err)
	}
	if rev.Kind != model.RevisionKindManual || rev.ByteSize == 0 || rev.Label != "Saved v13" || rev.Snapshot.Body != "Hello legacy" {
		t.Fatalf("migrated revision = %+v", rev)
	}
}

func TestRevisionMetadataSummariesAndRunLookup(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	project, err := s.CreateProject(ctx, model.Project{Name: "History"})
	if err != nil {
		t.Fatal(err)
	}
	doc1, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Doc 1", Body: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Doc 2", Body: "other"})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	ts := func(d time.Duration) string { return t0.Add(d).Format(timestampFormat) }

	r1, err := s.CreateSnapshotWithMeta(ctx, doc1.ID, doc1.Version, model.RevisionMeta{
		Label:     "Before AI edit",
		Source:    model.RevisionAI,
		Kind:      model.RevisionKindAIBefore,
		RunID:     "run-1",
		ThreadID:  "thread-1",
		Harness:   "codex",
		Model:     "gpt-5",
		Summary:   "Polish intro",
		Tools:     []string{"edzet_update_document", "edzet_update_document"},
		CreatedAt: ts(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r1.ContentHash == "" || r1.ByteSize == 0 || !slices.Equal(r1.Tools, []string{"edzet_update_document"}) {
		t.Fatalf("unexpected r1 metadata: %+v", r1)
	}

	doc1.Body = "v2"
	doc1, err = s.UpdateDocument(ctx, doc1, doc1.Version)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.CreateSnapshotWithMeta(ctx, doc1.ID, doc1.Version, model.RevisionMeta{
		Label:       "AI edit",
		Source:      model.RevisionAI,
		Kind:        model.RevisionKindAIAfter,
		RunID:       "sub-run-1",
		ThreadID:    "child-thread",
		ParentRunID: "run-1",
		Harness:     "claude",
		Model:       "sonnet",
		Summary:     "Draft section",
		Tools:       []string{"edzet_update_document", "edzet_edit_document_blocks"},
		CreatedAt:   ts(time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r2.ContentHash == r1.ContentHash {
		t.Fatal("distinct snapshots produced identical content hash")
	}

	// Snapshot on doc2 for the same parent run.
	_, err = s.CreateSnapshotWithMeta(ctx, doc2.ID, doc2.Version, model.RevisionMeta{
		Label:       "Doc 2 AI edit",
		Source:      model.RevisionAI,
		Kind:        model.RevisionKindAIAfter,
		RunID:       "sub-run-2",
		ParentRunID: "run-1",
		CreatedAt:   ts(2 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}

	// ListRevisionSummaries returns newest-first.
	summaries, err := s.ListRevisionSummaries(ctx, doc1.ID)
	if err != nil || len(summaries) != 2 {
		t.Fatalf("summaries = %+v, err = %v", summaries, err)
	}
	if summaries[0].ID != r2.ID || summaries[1].ID != r1.ID {
		t.Fatalf("expected newest-first order: %+v", summaries)
	}
	if summaries[0].ParentRunID != "run-1" || summaries[0].Harness != "claude" || len(summaries[0].Tools) != 2 {
		t.Fatalf("summary metadata lost: %+v", summaries[0])
	}

	// LatestRevisionSummary returns r2.
	latest, ok, err := s.LatestRevisionSummary(ctx, doc1.ID)
	if err != nil || !ok || latest.ID != r2.ID {
		t.Fatalf("latest = %+v, ok=%v, err=%v", latest, ok, err)
	}

	// ListRunRevisions scoped to doc1 matches both run_id="run-1" and parent_run_id="run-1".
	runRevs, err := s.ListRunRevisions(ctx, doc1.ID, []string{"run-1"})
	if err != nil || len(runRevs) != 2 || runRevs[0].ID != r1.ID || runRevs[1].ID != r2.ID {
		t.Fatalf("doc1 run revisions = %+v, err = %v", runRevs, err)
	}

	// Unscoped ListRunRevisions returns all 3 across doc1 and doc2.
	allRunRevs, err := s.ListRunRevisions(ctx, "", []string{"run-1"})
	if err != nil || len(allRunRevs) != 3 {
		t.Fatalf("all run revisions = %+v, err = %v", allRunRevs, err)
	}
}

func TestRevisionRetentionPruning(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	project, err := s.CreateProject(ctx, model.Project{Name: "Retention"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, model.Document{ProjectID: project.ID, Kind: model.DocumentNote, Title: "Retention", Body: "start"})
	if err != nil {
		t.Fatal(err)
	}

	t0 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	// Create 3 manual snapshots and 65 automatic snapshots.
	for i := range 3 {
		if _, err := s.CreateSnapshotWithMeta(ctx, doc.ID, doc.Version, model.RevisionMeta{
			Label:     fmt.Sprintf("manual-%d", i),
			Source:    model.RevisionUser,
			Kind:      model.RevisionKindManual,
			CreatedAt: t0.Add(time.Duration(i) * time.Second).Format(timestampFormat),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 65 {
		if _, err := s.CreateSnapshotWithMeta(ctx, doc.ID, doc.Version, model.RevisionMeta{
			Label:     fmt.Sprintf("auto-%d", i),
			Source:    model.RevisionUser,
			Kind:      model.RevisionKindAutoHuman,
			CreatedAt: t0.Add(time.Duration(10+i) * time.Second).Format(timestampFormat),
		}); err != nil {
			t.Fatal(err)
		}
	}

	summaries, err := s.ListRevisionSummaries(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	manualCount, autoCount := 0, 0
	for _, item := range summaries {
		if item.Kind == model.RevisionKindManual {
			manualCount++
		} else {
			autoCount++
		}
	}
	if manualCount != 3 {
		t.Fatalf("expected all 3 manual snapshots retained, got %d", manualCount)
	}
	if autoCount != MaxAutoRevisions {
		t.Fatalf("expected %d auto snapshots after count pruning, got %d", MaxAutoRevisions, autoCount)
	}

	// Byte-cap test: create a large document (~3 MiB body) and save 1 manual + 10 auto snapshots.
	// 16 MiB cap should prune oldest auto snapshots down to MinRetainedAutoRevisions (6)
	// while keeping the manual snapshot intact.
	bigDoc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentNote,
		Title:     "Large",
		Body:      strings.Repeat("x", 3<<20),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSnapshotWithMeta(ctx, bigDoc.ID, bigDoc.Version, model.RevisionMeta{
		Label:     "Keep manual",
		Source:    model.RevisionUser,
		Kind:      model.RevisionKindManual,
		CreatedAt: t0.Format(timestampFormat),
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		if _, err := s.CreateSnapshotWithMeta(ctx, bigDoc.ID, bigDoc.Version, model.RevisionMeta{
			Label:     fmt.Sprintf("big-auto-%d", i),
			Source:    model.RevisionAI,
			Kind:      model.RevisionKindAIAfter,
			CreatedAt: t0.Add(time.Duration(i+1) * time.Second).Format(timestampFormat),
		}); err != nil {
			t.Fatal(err)
		}
	}
	bigSummaries, err := s.ListRevisionSummaries(ctx, bigDoc.ID)
	if err != nil {
		t.Fatal(err)
	}
	bigManual, bigAuto := 0, 0
	for _, item := range bigSummaries {
		if item.Kind == model.RevisionKindManual {
			bigManual++
		} else {
			bigAuto++
		}
	}
	if bigManual != 1 {
		t.Fatalf("manual snapshot was pruned by byte cap: got %d", bigManual)
	}
	if bigAuto != MinRetainedAutoRevisions {
		t.Fatalf("expected minimum %d auto snapshots retained under byte cap, got %d", MinRetainedAutoRevisions, bigAuto)
	}
}
