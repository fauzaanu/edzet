package store

import (
	"testing"

	"edzet/internal/model"
)

// A schema-12 workspace gains the layout column without losing documents,
// and layouts then round-trip through updates, revisions and restores.
func TestDocumentLayoutMigrationAndRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := t.Context()
	s := openTestStore(t, dir)
	p, err := s.CreateProject(ctx, model.Project{Name: "Vault"})
	if err != nil {
		t.Fatal(err)
	}
	old, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Old", Body: "ލިޔުން"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "ALTER TABLE documents DROP COLUMN layout"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 12"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s = openTestStore(t, dir)
	workspace, err := s.GetWorkspace(ctx)
	if err != nil || workspace.SchemaVersion != schemaVersion {
		t.Fatalf("workspace = %+v, %v", workspace, err)
	}
	kept, err := s.GetDocument(ctx, old.ID)
	if err != nil || kept.Body != old.Body || kept.Layout != nil || kept.Version != old.Version {
		t.Fatalf("document after migration = %+v, %v", kept, err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE documents SET layout = 'not json' WHERE id = ?", old.ID); err == nil {
		t.Fatal("the layout column accepted invalid JSON")
	}

	layout := map[string]any{"dialect": float64(2), "page": map[string]any{"size": "A4"}}
	doc, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "New", Body: "x", Layout: layout})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.GetDocument(ctx, doc.ID)
	if err != nil || got.Layout["dialect"] != float64(2) {
		t.Fatalf("created layout = %#v, %v", got.Layout, err)
	}
	revision, err := s.CreateSnapshot(ctx, doc.ID, got.Version, "first", model.RevisionUser)
	if err != nil || revision.Snapshot.Layout["dialect"] != float64(2) {
		t.Fatalf("snapshot layout = %#v, %v", revision.Snapshot.Layout, err)
	}
	// A nil layout keeps the saved one; an empty one removes it.
	got.Body = "y"
	got.Layout = nil
	updated, err := s.UpdateDocument(ctx, got, got.Version)
	if err != nil || updated.Layout["page"] == nil {
		t.Fatalf("nil layout update = %#v, %v", updated.Layout, err)
	}
	updated.Layout = map[string]any{}
	cleared, err := s.UpdateDocument(ctx, updated, updated.Version)
	if err != nil || cleared.Layout != nil {
		t.Fatalf("empty layout update = %#v, %v", cleared.Layout, err)
	}
	restored, _, err := s.RestoreRevision(ctx, model.RestoreRequest{VersionedID: model.VersionedID{ID: doc.ID, Version: cleared.Version}, RevisionID: revision.ID})
	if err != nil || restored.Layout["page"] == nil || restored.Body != "x" {
		t.Fatalf("restored = %#v, %v", restored, err)
	}
}
