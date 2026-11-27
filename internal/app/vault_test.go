package app

import (
	"path/filepath"
	"testing"

	"fusedocs/internal/model"
	"fusedocs/internal/store"
)

func TestBackgroundScanKeepsPendingFolderUntilItHasADocument(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := NewWorkspace(db, nil)
	opened, err := w.OpenFolder(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder, err := w.CreateFolder(ctx, model.Folder{ProjectID: opened.Workspace.ID, Name: "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.GetFolder(ctx, folder.ID); err != nil {
		t.Fatalf("background scan hid new folder: %v", err)
	}
	doc, err := w.CreateDocument(ctx, model.Document{ProjectID: folder.ProjectID, FolderID: &folder.ID, Kind: model.DocumentNote, Title: "Draft"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.DeleteDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshVault(ctx, true); err != nil {
		t.Fatal(err)
	}
	folders, err := w.ListFolders(ctx, folder.ProjectID, nil)
	if err != nil || len(folders) != 0 {
		t.Fatalf("empty %s was still listed: %v, %v", filepath.Join(opened.Path, folder.Name), folders, err)
	}
}
