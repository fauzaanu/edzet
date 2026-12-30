package store

import (
	"context"
	"testing"

	"edzet/internal/model"
)

func TestExtensibleDocumentKinds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	project, err := s.CreateProject(ctx, model.Project{Name: "Workspace"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Create custom kind document directly.
	doc, err := s.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentKind("presentation"),
		Title:     "Q4 Deck",
		Body:      "Slide one content",
	})
	if err != nil {
		t.Fatalf("CreateDocument(presentation): %v", err)
	}
	if doc.Kind != "presentation" {
		t.Fatalf("Kind = %q, want presentation", doc.Kind)
	}

	// Verify FTS search still works after documents table rebuild.
	matches, err := s.SearchDocuments(ctx, project.ID, nil, "Slide one", 10)
	if err != nil {
		t.Fatalf("SearchDocuments: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != doc.ID || matches[0].Kind != "presentation" {
		t.Fatalf("unexpected search matches: %+v", matches)
	}

	// Update to another valid custom kind.
	doc.Kind = "kanban_board"
	updated, err := s.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatalf("UpdateDocument(kanban_board): %v", err)
	}
	if updated.Kind != "kanban_board" {
		t.Fatalf("updated Kind = %q, want kanban_board", updated.Kind)
	}

	// Invalid kind rejected on CreateDocument.
	if _, err := s.CreateDocument(ctx, model.Document{
		ProjectID: project.ID,
		Kind:      model.DocumentKind("Invalid Kind!"),
		Title:     "Bad",
	}); err == nil {
		t.Fatal("expected error for invalid kind")
	}

	// ImportVaultDocument preserves valid custom kind and falls back on invalid kind.
	err = s.Atomic(ctx, func(tx *Store) error {
		imported, err := tx.ImportVaultDocument(ctx, model.Document{
			ProjectID: project.ID,
			Kind:      "spreadsheet",
			Title:     "Budget",
			Body:      "| A | B |",
		}, "", nil)
		if err != nil {
			return err
		}
		if imported.Kind != "spreadsheet" {
			t.Fatalf("imported Kind = %q, want spreadsheet", imported.Kind)
		}

		fallback, err := tx.ImportVaultDocument(ctx, model.Document{
			ProjectID: project.ID,
			Kind:      "Not Valid!",
			Title:     "Fallback",
			Body:      "hello",
		}, "", nil)
		if err != nil {
			return err
		}
		if fallback.Kind != model.DocumentNote {
			t.Fatalf("fallback Kind = %q, want note", fallback.Kind)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Atomic ImportVaultDocument: %v", err)
	}
}
