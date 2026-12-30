package store

import (
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestRevisionSnapshotCompressionAndLegacyCompatibility(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	project, err := s.CreateProject(ctx, model.Project{Name: "Compression"})
	if err != nil {
		t.Fatal(err)
	}

	largeBody := strings.Repeat("# Dhivehi & English Paragraph\nމި ލިޔުމުގައި ރާއްޖޭގެ ތާރީޚާއި ސަޤާފަތް ހިމެނޭ. Realistic prose repeats words across sections.\n\n", 400)
	doc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentNote,
		Title:     "Large Document",
		Body:      largeBody,
		Direction: model.DirectionRTL,
		Layout:    map[string]any{"dialect": 2},
	})
	if err != nil {
		t.Fatal(err)
	}

	rev, err := s.CreateSnapshot(ctx, doc.ID, doc.Version, "Compressed", model.RevisionUser)
	if err != nil {
		t.Fatal(err)
	}

	// Verify the stored column is valid JSON, compressed with our prefix, and
	// drastically smaller than the uncompressed canonical snapshot size.
	var stored string
	var valid int
	if err := s.db.QueryRowContext(ctx, `SELECT snapshot_json, json_valid(snapshot_json) FROM revisions WHERE id = ?`, rev.ID).Scan(&stored, &valid); err != nil {
		t.Fatal(err)
	}
	if valid != 1 {
		t.Fatalf("stored snapshot_json failed json_valid: valid=%d", valid)
	}
	if !strings.HasPrefix(stored, snapshotGzipPrefix) {
		t.Fatalf("expected compressed prefix %q, got %q", snapshotGzipPrefix, stored[:min(len(stored), 32)])
	}
	if int64(len(stored)) >= rev.ByteSize/4 {
		t.Fatalf("expected significant compression (>75%% reduction): stored=%d raw=%d", len(stored), rev.ByteSize)
	}

	// Round-trip through GetRevision and ListRevisions.
	got, err := s.GetRevision(ctx, rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Snapshot.Body != largeBody || got.Snapshot.Title != doc.Title || got.Snapshot.Direction != model.DirectionRTL {
		t.Fatalf("compressed snapshot round-trip mismatch: title=%q dir=%q bodyLen=%d", got.Snapshot.Title, got.Snapshot.Direction, len(got.Snapshot.Body))
	}

	// Insert a legacy uncompressed plain JSON row directly and verify transparent reads.
	const legacyBody = "Legacy uncompressed snapshot body — ދިވެހި"
	legacyJSON := `{"kind":"note","title":"Legacy Title","body":"` + legacyBody + `","direction":"auto","sections":[]}`
	if _, err := s.db.ExecContext(ctx, `INSERT INTO revisions (id, document_id, version, label, source, snapshot_json, created_at, kind, byte_size)
		VALUES ('legacy-rev-1', ?, 1, 'Legacy Row', 'user', ?, '2025-01-01T00:00:00Z', 'manual', ?)`,
		doc.ID, legacyJSON, len(legacyJSON)); err != nil {
		t.Fatal(err)
	}

	legacyRev, err := s.GetRevision(ctx, "legacy-rev-1")
	if err != nil {
		t.Fatalf("reading legacy uncompressed revision failed: %v", err)
	}
	if legacyRev.Snapshot.Body != legacyBody || legacyRev.Snapshot.Title != "Legacy Title" {
		t.Fatalf("legacy revision mismatch: %+v", legacyRev.Snapshot)
	}

	allRevs, err := s.ListRevisions(ctx, doc.ID)
	if err != nil || len(allRevs) != 2 {
		t.Fatalf("ListRevisions = %d, err=%v", len(allRevs), err)
	}
	if allRevs[0].ID != "legacy-rev-1" || allRevs[0].Snapshot.Body != legacyBody || allRevs[1].ID != rev.ID || allRevs[1].Snapshot.Body != largeBody {
		t.Fatalf("mixed legacy + compressed ListRevisions mismatch")
	}

	// Restoring both a legacy uncompressed revision and a compressed revision must succeed.
	restoredLegacy, _, err := s.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: doc.Version},
		RevisionID:  "legacy-rev-1",
	})
	if err != nil || restoredLegacy.Body != legacyBody {
		t.Fatalf("restore legacy failed: doc=%+v err=%v", restoredLegacy, err)
	}
	restoredCompressed, _, err := s.RestoreRevision(ctx, model.RestoreRequest{
		VersionedID: model.VersionedID{ID: doc.ID, Version: restoredLegacy.Version},
		RevisionID:  rev.ID,
	})
	if err != nil || restoredCompressed.Body != largeBody {
		t.Fatalf("restore compressed failed: len=%d err=%v", len(restoredCompressed.Body), err)
	}
}

func TestWritingQueriesHaveNoRecursiveCTE(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	p := createProject(t, s, "NoCTE")
	f, err := s.CreateFolder(ctx, model.Folder{ProjectID: p.ID, Name: "Notes"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, FolderID: &f.ID, Kind: model.DocumentNote, Title: "Doc", Body: "Hello"})
	if err != nil {
		t.Fatal(err)
	}

	queries := []struct {
		name string
		sql  string
		args []any
	}{
		{
			name: "getDocument",
			sql:  "SELECT " + documentColumnsQualified + " FROM documents d JOIN projects p ON p.id = d.project_id " + documentVisibleJoin + " WHERE d.id = ?1 AND " + documentVisibleWhere,
			args: []any{d.ID},
		},
		{
			name: "documentVisibleCondition",
			sql:  "SELECT " + documentColumnsQualified + " FROM documents d JOIN projects p ON p.id = d.project_id WHERE d.id = ?1 AND " + documentVisibleCondition,
			args: []any{d.ID},
		},
		{
			name: "listDocumentsInFolder",
			sql:  listDocumentsQuery(documentColumnsQualified, &f.ID),
			args: []any{p.ID, f.ID},
		},
		{
			name: "nextDocumentPositionInFolder",
			sql: `SELECT COALESCE(MAX(d.position) + 1, 0)
				FROM documents d
				JOIN projects p ON p.id = d.project_id
				JOIN folders fld ON fld.id = d.folder_id AND fld.project_id = d.project_id AND fld.deleted_at IS NULL
				LEFT JOIN folders pfld ON pfld.id = fld.parent_id AND pfld.deleted_at IS NULL
				WHERE d.project_id = ?1 AND d.folder_id = ?2 AND d.deleted_at IS NULL AND p.deleted_at IS NULL
				AND (fld.parent_id IS NULL OR (pfld.id IS NOT NULL AND pfld.parent_id IS NULL))`,
			args: []any{p.ID, f.ID},
		},
	}

	for _, tc := range queries {
		plan := explainPlan(t, s, tc.sql, tc.args...)
		if strings.Contains(plan, "RECURSIVE") || strings.Contains(plan, "SCAN fld") || strings.Contains(plan, "AUTOMATIC") {
			t.Errorf("%s plan uses recursion or table scan:\n%s", tc.name, plan)
		}
	}
}

func TestUpdateDocumentFromPreservesTimestampAndChecksVersion(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t, t.TempDir())
	p := createProject(t, s, "UpdateFrom")
	d, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Init", Body: "v1"})
	if err != nil {
		t.Fatal(err)
	}

	const fixedTS = "2026-07-01T12:34:56.000000000Z"
	next := d
	next.Title = "Updated"
	next.Body = "v2"
	updated, err := s.UpdateDocumentFrom(ctx, d, next, d.Version, fixedTS)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.UpdatedAt != fixedTS || updated.Title != "Updated" || updated.Body != "v2" {
		t.Fatalf("unexpected updated doc: %+v", updated)
	}

	// Stale expected version returns ErrConflict.
	_, err = s.UpdateDocumentFrom(ctx, updated, next, 1, fixedTS)
	wantError(t, model.ErrConflict, err)

	// Stale current snapshot against newer DB version also returns ErrConflict.
	_, err = s.UpdateDocumentFrom(ctx, d, next, d.Version, fixedTS)
	wantError(t, model.ErrConflict, err)
}
