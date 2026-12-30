package vault_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/vault"
)

func TestEarlierFilesStayListedAndImportAsCurrent(t *testing.T) {
	t.Parallel()
	w, _, root, _, _ := workspace(t)
	ctx := t.Context()
	files := map[string]string{
		"One.fuse":   "---\nfuse: 1\n---\n\nOne",
		"Two.dives":  "---\ndives: 1\n---\n\nTwo",
		"New.edzet":  "---\nedzet: 1\n---\n\nNew",
		"plain.fuse": "No frontmatter",
		// Staging folders from either name stay hidden.
		".fusedocs-delete-1/Gone.fuse":  "gone",
		".edzet-delete-1/Gone.edzet":    "gone",
		".fusedocs-workspaces/Old.fuse": "kept apart",
	}
	for name, body := range files {
		check(t, os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755))
		check(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0600))
	}
	require[model.WorkspaceChangedEvent](t)(w.RefreshVault(ctx))
	for name, body := range files {
		if got := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, name)))); got != body {
			t.Errorf("refresh rewrote %s: %q", name, got)
		}
	}
	disk := require[*vault.Disk](t)(vault.Open(root))
	defer disk.Close()
	if count := require[int](t)(disk.CountDocuments()); count != 4 {
		t.Fatalf("documents = %d, want 4", count)
	}
	imported := require[model.Document](t)(w.ImportDocumentBytes(ctx, "", "Old.dives",
		base64.StdEncoding.EncodeToString([]byte("---\ndives: 1\ntitle: Imported\nkeep: yes\n---\n\nBody"))))
	raw := string(require[[]byte](t)(os.ReadFile(filepath.Join(root, imported.Title+".edzet"))))
	if !strings.Contains(raw, "edzet: 1") || strings.Contains(raw, "dives") || !strings.Contains(raw, "keep: yes") {
		t.Fatalf("imported document = %s", raw)
	}
}

func TestEarlierMediaRoute(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	check(t, os.MkdirAll(filepath.Join(root, "assets"), 0755))
	check(t, os.WriteFile(filepath.Join(root, "assets", "a.png"), []byte("image"), 0600))
	handler := vault.MediaMiddleware(func() (*vault.Disk, error) { return vault.Open(root) }, http.NotFoundHandler())
	for _, prefix := range []string{vault.MediaPrefix, "/fusedocs-media/"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, prefix+"assets/a.png", nil))
		if response.Code != http.StatusOK || response.Body.String() != "image" {
			t.Fatalf("%s = %d %q", prefix, response.Code, response.Body.String())
		}
	}
}
