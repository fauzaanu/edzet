package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func assertNoStagedTempFiles(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".edzet-write-") {
			t.Errorf("leftover temp file found: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpdateDocumentPreparedVaultWriteConflictsAndRollback(t *testing.T) {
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

	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: projectID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		FolderID:  &folder.ID,
		Kind:      model.DocumentNote,
		Title:     "Alpha",
		Body:      "Initial body",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. In-place update writes matching updated timestamp to both SQLite and disk.
	doc.Body = "Updated body in place"
	updated, err := w.UpdateDocument(ctx, doc, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Body != "Updated body in place" {
		t.Fatalf("unexpected updated doc: %+v", updated)
	}
	diskPath := filepath.Join(opened.Path, "Drafts", "Alpha.edzet")
	raw, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := vault.Parse("Drafts/Alpha.edzet", raw)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.String("updated") != updated.UpdatedAt || parsed.Body != updated.Body {
		t.Fatalf("disk file diverged from SQLite: disk updated=%q sql updated=%q body=%q", parsed.String("updated"), updated.UpdatedAt, parsed.Body)
	}
	assertNoStagedTempFiles(t, opened.Path)

	// 2. Title rename (including case-only rename) updates path and removes old file cleanly.
	updated.Title = "alpha"
	updated.Body = "Case renamed"
	renamed, err := w.UpdateDocument(ctx, updated, updated.Version)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Version != 3 || renamed.Title != "alpha" {
		t.Fatalf("case rename failed: %+v", renamed)
	}
	renamed.Title = "Beta"
	renamed.Body = "Full renamed"
	renamed, err = w.UpdateDocument(ctx, renamed, renamed.Version)
	if err != nil {
		t.Fatal(err)
	}
	betaPath := filepath.Join(opened.Path, "Drafts", "Beta.edzet")
	if _, err := os.Stat(betaPath); err != nil {
		t.Fatalf("Beta.edzet missing after rename: %v", err)
	}
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Fatalf("old Alpha.edzet still exists after rename: %v", err)
	}
	assertNoStagedTempFiles(t, opened.Path)

	// 3. Stale version fails with ErrConflict before touching disk.
	stale := renamed
	stale.Body = "Should not write"
	if _, err := w.UpdateDocument(ctx, stale, renamed.Version-1); err == nil {
		t.Fatal("expected version conflict")
	} else {
		var domErr *model.Error
		if !errors.As(err, &domErr) || domErr.Code != model.ErrConflict {
			t.Fatalf("expected ErrConflict, got %v", err)
		}
	}
	afterStale, err := os.ReadFile(betaPath)
	if err != nil || !strings.Contains(string(afterStale), "Full renamed") {
		t.Fatalf("stale update touched disk: %q, err=%v", string(afterStale), err)
	}
	assertNoStagedTempFiles(t, opened.Path)

	// 4. Invalid CSS fails cleanly with no leftover temp files and untouched disk.
	badCSS := `@import url("https://evil.example/a.css");`
	badDoc := renamed
	badDoc.HTMLCSS = &badCSS
	if _, err := w.UpdateDocument(ctx, badDoc, renamed.Version); err == nil {
		t.Fatal("expected invalid CSS error")
	}
	assertNoStagedTempFiles(t, opened.Path)

	// 5. External disk modification is caught as ErrConflict without advancing SQLite version.
	if err := os.WriteFile(betaPath, []byte("---\nedzet: 1\n---\nExternally edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	conflictDoc := renamed
	conflictDoc.Body = "Should conflict with disk"
	if _, err := w.UpdateDocument(ctx, conflictDoc, renamed.Version); err == nil {
		t.Fatal("expected external disk conflict")
	} else {
		var domErr *model.Error
		if !errors.As(err, &domErr) || domErr.Code != model.ErrConflict {
			t.Fatalf("expected ErrConflict for disk change, got %v", err)
		}
	}
	curDB, err := w.GetDocument(ctx, renamed.ID)
	if err != nil || curDB.Version != renamed.Version || curDB.Body != "Full renamed" {
		t.Fatalf("SQLite mutated despite disk conflict: %+v, err=%v", curDB, err)
	}
	assertNoStagedTempFiles(t, opened.Path)

	// 6. SetDocumentMeta on a clean file also prepares outside tx and persists cleanly.
	doc2, err := w.CreateDocument(ctx, model.Document{
		ProjectID: projectID,
		Kind:      model.DocumentNote,
		Title:     "MetaDoc",
		Body:      "Meta body",
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := w.SetDocumentMeta(ctx, doc2.ID, "review", map[string]any{"status": "approved"})
	if err != nil || meta["status"] != "approved" {
		t.Fatalf("SetDocumentMeta = %+v, err=%v", meta, err)
	}
	gotMeta, err := w.GetDocumentMeta(ctx, doc2.ID, "review")
	if err != nil || gotMeta["status"] != "approved" {
		t.Fatalf("GetDocumentMeta = %+v, err=%v", gotMeta, err)
	}
	assertNoStagedTempFiles(t, opened.Path)
}
