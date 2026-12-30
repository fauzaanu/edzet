package store

import (
	"testing"

	"edzet/internal/model"
)

// A workspace from schema 9 is rebuilt to accept presentation documents
// without losing documents, their history or the search index.
func TestDocumentKindsMigration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := t.Context()
	s := openTestStore(t, dir)
	p, err := s.CreateProject(ctx, model.Project{Name: "Vault"})
	if err != nil {
		t.Fatal(err)
	}
	css := "h1 { color: red; }"
	note, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentNote, Title: "Lighthouse", Body: "Beacon keeper", HTMLCSS: &css, Direction: model.DirectionRTL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSnapshot(ctx, note.ID, note.Version, "first", model.RevisionUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 9"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	s = openTestStore(t, dir)
	again, err := s.GetDocument(ctx, note.ID)
	if err != nil || again.Body != note.Body || again.HTMLCSS == nil || *again.HTMLCSS != css || again.Direction != model.DirectionRTL {
		t.Fatalf("document changed in the rebuild: %v %#v", err, again)
	}
	if revisions, err := s.ListRevisions(ctx, note.ID); err != nil || len(revisions) != 1 {
		t.Fatalf("revisions lost: %v %d", err, len(revisions))
	}
	deck, err := s.CreateDocument(ctx, model.Document{ProjectID: p.ID, Kind: model.DocumentPresentation, Title: "Deck", Body: "Lighthouse slides"})
	if err != nil || deck.Kind != model.DocumentPresentation {
		t.Fatalf("presentation kind rejected: %v", err)
	}
	hits, err := s.SearchDocuments(ctx, p.ID, nil, "lighthouse", 10)
	if err != nil || len(hits) != 2 {
		t.Fatalf("search after rebuild: %v %#v", err, hits)
	}
}
