package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"edzet/internal/app"
	"edzet/internal/model"
	"edzet/internal/plugins"
	"edzet/internal/store"
	"edzet/internal/vault"
)

func fileFixture(t *testing.T, dir, root string) (hostFixture, func()) {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	w := app.NewWorkspace(db, nil)
	manager := plugins.NewManager(dir, nil)
	w.SetOnVaultChange(manager.SetActiveVault)
	w.SetPluginFileFormats(manager.VaultFormats)
	folder, err := w.OpenFolder(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	return hostFixture{NewPluginHostService(NewTestCoreGate(), manager, w), manager, w, folder.Workspace.ID}, func() { w.CloseMediaVault(); _ = db.Close() }
}

func addFileEditor(t *testing.T, f hostFixture, id, permissions string) string {
	t.Helper()
	dir := t.TempDir()
	manifest := fmt.Sprintf(`{"id":%q,"name":"Test","permissions":[%s],"fileFormats":[
        {"id":"tasks","label":"Tasks","extensions":["todo","canvas.json"]},
        {"id":"binary","label":"Binary","extensions":["widget"],"binary":true}]}`, id, permissions)
	for name, data := range map[string]string{plugins.ManifestName: manifest, "index.js": "export function activate(){}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.manager.AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	return f.token(t, id)
}

const editorGrants = `"ui:chrome","workspace:read","workspace:write"`

func encodedFile(data string) string { return base64.StdEncoding.EncodeToString([]byte(data)) }

func TestPluginVaultFileLifecycle(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root, dir := t.TempDir(), t.TempDir()
	f, closeDB := fileFixture(t, dir, root)
	token := addFileEditor(t, f, "boards", editorGrants)
	if err := os.Mkdir(filepath.Join(root, "One"), 0700); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ name, data string }{
		"tasks":  {"Draft.Canvas.JSON", "\ufeffދިވެހި\r\nuniquefilecontent\n"},
		"binary": {"Raw.widget", "\x00\xff\x01\x80\x00"},
	}
	for id, tc := range cases {
		if err := f.host.RegisterFileFormat(ctx, token, id); err != nil {
			t.Fatal(err)
		}
		file, err := f.host.CreateVaultFile(ctx, token, id, tc.name, encodedFile("initial"))
		if err != nil || file.Revision != vault.Hash([]byte("initial")) {
			t.Fatal(file, err)
		}
		if _, err = f.host.CreateVaultFile(ctx, token, id, tc.name, ""); err == nil {
			t.Fatal("overwrote existing file")
		}
		updated, err := f.host.SaveVaultFile(ctx, token, id, tc.name, encodedFile(tc.data), file.Revision)
		if err != nil || updated.Size != int64(len(tc.data)) || updated.Revision == file.Revision {
			t.Fatal(updated, err)
		}
		moved, err := f.host.MoveVaultFile(ctx, token, id, tc.name, "One/New "+tc.name, updated.Revision)
		if err != nil || moved.Revision != updated.Revision || moved.Extension != file.Extension {
			t.Fatal(moved, err)
		}
		data, err := os.ReadFile(filepath.Join(root, moved.Path))
		if err != nil || string(data) != tc.data {
			t.Fatalf("raw bytes %q, err %v", data, err)
		}
	}
	closeDB()
	f, closeDB = fileFixture(t, dir, root)
	defer closeDB()
	files, err := f.workspace.ListPluginFiles(ctx, f.projectID)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	if docs, err := f.workspace.QueryIndex(model.IndexQuery{}); err != nil || len(docs) != 0 {
		t.Fatal(docs, err)
	}
	if hits, err := f.workspace.SearchDocuments(ctx, "uniquefilecontent", nil, 10); err != nil || len(hits) != 0 {
		t.Fatal(hits, err)
	}
	token = f.token(t, "boards")
	for _, file := range files {
		if file.PluginID != "boards" || file.Path != file.RelativePath || file.ModTime == "" {
			t.Fatal(file)
		}
		if err := f.host.RegisterFileFormat(ctx, token, file.FormatID); err != nil {
			t.Fatal(err)
		}
		result, err := f.host.ReadVaultFile(ctx, token, file.FormatID, file.Path)
		if err != nil || result.File != file || result.Base64 != encodedFile(cases[file.FormatID].data) {
			t.Fatal(result, err)
		}
		if err := f.host.DeleteVaultFile(ctx, token, file.FormatID, file.Path, file.Revision); err != nil {
			t.Fatal(err)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(root, "One")); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestPluginVaultFileAccess(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root := t.TempDir()
	f, closeDB := fileFixture(t, t.TempDir(), root)
	defer closeDB()
	alpha := addFileEditor(t, f, "alpha", editorGrants)
	beta := addFileEditor(t, f, "beta", `"ui:chrome","workspace:read"`)
	none := addFileEditor(t, f, "none", `"ui:chrome","workspace:write"`)
	h := f.host
	unauthorized(t, "forged", h.RegisterFileFormat(ctx, "bad", "tasks"))
	unauthorized(t, "no read", h.RegisterFileFormat(ctx, none, "tasks"))
	if err := h.RegisterFileFormat(ctx, alpha, "missing"); err == nil {
		t.Fatal("undeclared format")
	}
	if err := h.RegisterFileFormat(ctx, alpha, "tasks"); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterFileFormat(ctx, beta, "tasks"); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	_, err := h.ReadVaultFile(ctx, beta, "tasks", "work.todo")
	unauthorized(t, "not registered", err)
	if err := h.RegisterFileFormat(ctx, beta, "binary"); err != nil {
		t.Fatal(err)
	}
	_, err = h.CreateVaultFile(ctx, beta, "binary", "work.widget", "")
	unauthorized(t, "read only", err)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "work.todo"), []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".edzet"), 0700); err != nil {
		t.Fatal(err)
	}
	paths := []string{"../work.todo", "one/../work.todo", "one/two/work.todo", ".edzet/work.todo", ".hidden.todo", "assets/work.todo", "edzet.db", "other.sqlite", "file.edzet", "other.widget", "file.todo/..", `C:\work.todo`, filepath.ToSlash(filepath.Join(outside, "work.todo"))}
	if os.Symlink(outside, filepath.Join(root, "escape")) == nil {
		paths = append(paths, "escape/work.todo", "escape/new.todo")
	}
	if os.Symlink(filepath.Join(outside, "work.todo"), filepath.Join(root, "link.todo")) == nil {
		paths = append(paths, "link.todo")
	}
	if os.Link(filepath.Join(outside, "work.todo"), filepath.Join(root, "alias.todo")) == nil {
		paths = append(paths, "alias.todo")
	}
	for _, name := range paths {
		if _, err := h.ReadVaultFile(ctx, alpha, "tasks", name); err == nil {
			t.Errorf("read %s", name)
		}
		if _, err := h.CreateVaultFile(ctx, alpha, "tasks", name, ""); err == nil {
			t.Errorf("created %s", name)
		}
		if _, err := h.SaveVaultFile(ctx, alpha, "tasks", name, "", vault.Hash([]byte("secret"))); err == nil {
			t.Errorf("wrote %s", name)
		}
	}
	if _, err := h.CreateVaultFile(ctx, alpha, "tasks", "bad.todo", encodedFile("\xff")); err == nil {
		t.Fatal("invalid UTF-8")
	}
	if err := os.WriteFile(filepath.Join(root, "large.todo"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(root, "large.todo"), vault.MaxPluginFileBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ReadVaultFile(ctx, alpha, "tasks", "large.todo"); !errors.Is(err, model.ErrValidation) {
		t.Fatal(err)
	}
	if err := h.UnregisterFileFormat(ctx, alpha, "tasks"); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterFileFormat(ctx, beta, "tasks"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.workspace.OpenFolder(ctx, outside); err != nil {
		t.Fatal(err)
	}
	_, err = h.ReadVaultFile(ctx, beta, "tasks", "work.todo")
	unauthorized(t, "vault switch", err)
	if _, err = f.workspace.OpenFolder(ctx, root); err != nil {
		t.Fatal(err)
	}
	unauthorized(t, "stale after return", h.RegisterFileFormat(ctx, alpha, "tasks"))
}

func TestPluginVaultFileConflictAndDisable(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	root := t.TempDir()
	f, closeDB := fileFixture(t, t.TempDir(), root)
	defer closeDB()
	token := addFileEditor(t, f, "boards", editorGrants)
	h := f.host
	if err := h.RegisterFileFormat(ctx, token, "tasks"); err != nil {
		t.Fatal(err)
	}
	file, err := h.CreateVaultFile(ctx, token, "tasks", "work.todo", encodedFile("draft"))
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, file.Name)
	if err := os.WriteFile(name, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = h.SaveVaultFile(ctx, token, "tasks", file.Path, encodedFile("mine"), file.Revision); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	if err = h.DeleteVaultFile(ctx, token, "tasks", file.Path, file.Revision); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = h.SaveVaultFile(ctx, token, "tasks", file.Path, "%%%", vault.Hash([]byte("other"))); err == nil {
		t.Fatal("invalid bytes")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 1 {
		t.Fatal(entries)
	}
	if _, err = f.manager.SetEnabled("boards", false); err != nil {
		t.Fatal(err)
	}
	_, err = h.ReadVaultFile(ctx, token, "tasks", file.Path)
	unauthorized(t, "disabled", err)
	if files, err := f.workspace.ListPluginFiles(ctx, f.projectID); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err = f.manager.Remove("boards"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "other" {
		t.Fatal(string(data), err)
	}
}

func TestPluginFileCloseGuard(t *testing.T) {
	t.Parallel()
	s := NewWorkspaceService(NewTestCoreGate(), nil, nil, nil, nil)
	requested, closed := make(chan bool, 2), make(chan bool, 2)
	canClose := GuardPluginFileClose(s, func() { requested <- true }, func(quit bool) { closed <- quit })
	ctx := context.Background()
	if !canClose(false) || s.SetPluginFileOpen(ctx, true) != nil || canClose(false) {
		t.Fatal("close guard did not arm")
	}
	select {
	case <-requested:
	case <-time.After(time.Second):
		t.Fatal("native close did not request a flush")
	}
	if s.FinishPluginFileClose(ctx, false) != nil || canClose(true) {
		t.Fatal("failed save allowed close")
	}
	select {
	case <-requested:
	case <-time.After(time.Second):
		t.Fatal("native close did not request a flush")
	}
	if err := s.FinishPluginFileClose(ctx, true); err != nil {
		t.Fatal(err)
	}
	select {
	case quit := <-closed:
		if !quit || !canClose(false) {
			t.Fatal("lost quit request")
		}
	case <-time.After(time.Second):
		t.Fatal("quit was not resumed")
	}
}
