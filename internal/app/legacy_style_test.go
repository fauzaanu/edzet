package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyStyleFrontmatterSurvivesOpenAndSave(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, _, _ := workspaceFixture(t)
	dir := t.TempDir()
	files := map[string]string{"a.edzet": "edzet", "b.fuse": "fuse", "c.dives": "dives"}
	for name, format := range files {
		data := "---\n" + format + ": 1\ntitle: " + format + "\nstyle_id: retired-style\ncustom: kept\n---\nBody\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	opened, err := w.OpenFolder(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	documents, err := w.ListDocuments(ctx, opened.Workspace.ID, nil)
	if err != nil || len(documents) != len(files) {
		t.Fatalf("documents = %+v, %v", documents, err)
	}
	for _, document := range documents {
		document.Body = "Edited"
		if _, err := w.UpdateDocument(ctx, document, document.Version); err != nil {
			t.Fatal(err)
		}
	}
	for name := range files {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"style_id: retired-style", "custom: kept", "Edited"} {
			if !strings.Contains(string(data), want) {
				t.Fatalf("%s lost %q:\n%s", name, want, data)
			}
		}
	}
}
