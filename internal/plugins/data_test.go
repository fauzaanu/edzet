package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"edzet/internal/model"
)

// dataFixture registers alpha and beta, which may store data, and bare,
// which may not, with a vault open.
type dataFixture struct {
	manager *Manager
	store   *DataStore
	handler http.Handler
	appData string
	vault   string
	alpha   *PluginSession
	beta    *PluginSession
	bare    *PluginSession
}

func newDataFixture(t *testing.T) dataFixture {
	t.Helper()
	manager, _ := newManager(t)
	for _, manifest := range []string{
		`{"id":"alpha","name":"Alpha","permissions":["storage"]}`,
		`{"id":"beta","name":"Beta","permissions":["storage","network"]}`,
		`{"id":"bare","name":"Bare","permissions":["network"]}`,
	} {
		if _, err := manager.AddLocal(writePlugin(t, manifest, nil)); err != nil {
			t.Fatal(err)
		}
	}
	vault, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager.SetActiveVault(vault)
	f := dataFixture{manager: manager, store: manager.Data(), appData: manager.dir, vault: vault}
	f.handler = f.store.Middleware(manager.Net().Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})))
	for id, target := range map[string]**PluginSession{"alpha": &f.alpha, "beta": &f.beta, "bare": &f.bare} {
		if *target, err = manager.IssueSession(id); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f dataFixture) put(t *testing.T, session *PluginSession, scope, path string, content []byte) DataWriteResult {
	t.Helper()
	result, err := f.store.Write(t.Context(), session, scope, path, bytes.NewReader(content), "", nil)
	if err != nil {
		t.Fatalf("write %s/%s: %v", scope, path, err)
	}
	return result
}

func (f dataFixture) read(t *testing.T, session *PluginSession, scope, path string) ([]byte, error) {
	t.Helper()
	file, _, err := f.store.OpenFile(session, scope, path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// dataURL escapes each path segment the way the webview does.
func dataURL(scope, path string) string {
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		segments[index] = url.PathEscape(segment)
	}
	return dataPrefix + scope + "/" + strings.Join(segments, "/")
}

func (f dataFixture) do(method, target, token string, body io.Reader, headers ...string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, body)
	if token != "" {
		request.Header.Set(SessionHeader, token)
	}
	for index := 0; index+1 < len(headers); index += 2 {
		request.Header.Set(headers[index], headers[index+1])
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, request)
	return recorder
}

// tree lists every file below dir, links included, as slash paths.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	found := []string{}
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			rel, _ := filepath.Rel(dir, name)
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	return found
}

func noTempFiles(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		for _, name := range tree(t, dir) {
			if strings.Contains(name, dataTempPrefix) {
				t.Fatalf("a temporary file was left behind: %s", name)
			}
		}
	}
}

func pattern(size int) []byte {
	data := make([]byte, size)
	for index := range data {
		data[index] = byte(index*31 + index>>11)
	}
	return data
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestDataPathsStayInsideThePluginFolder(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	f.put(t, f.alpha, ScopeGlobal, "kept.txt", []byte("kept"))
	outside := filepath.Join(f.appData, "outside.txt")
	if err := os.WriteFile(outside, []byte("host file"), 0600); err != nil {
		t.Fatal(err)
	}
	deep := strings.Repeat("d/", 16) + "file"
	refused := []string{"../outside.txt", "a/../../outside.txt", "..", "../beta/kept.txt", "/etc/passwd", outside,
		`a\b`, `..\outside.txt`, `C:\Windows\x`, "C:/x", "a\x00b", "a//b", "./a", "a/.", "a/", "a/..",
		dataTempPrefix + "x", "sub/" + dataTempPrefix + "x", ManifestName, "EDZET-PLUGIN.JSON", "fusedocs-plugin.json",
		"con", "sub/NUL.txt", "trailing.", "trailing ", "tab\there", "new\nline", deep, strings.Repeat("x", 300)}
	for _, scope := range []string{ScopeGlobal, ScopeVault} {
		for _, bad := range refused {
			name := fmt.Sprintf("%s %q", scope, bad)
			_, err := f.store.Write(t.Context(), f.alpha, scope, bad, strings.NewReader("x"), "", nil)
			wantCode(t, err, model.ErrValidation)
			if _, _, err := f.store.OpenFile(f.alpha, scope, bad); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("open %s: %v", name, err)
			}
			if _, err := f.store.Stat(f.alpha, scope, bad); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("stat %s: %v", name, err)
			}
			if _, err := f.store.List(f.alpha, scope, bad, true); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("list %s: %v", name, err)
			}
			if err := f.store.Remove(f.alpha, scope, bad, true); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("remove %s: %v", name, err)
			}
			if err := f.store.Mkdir(f.alpha, scope, bad); !errors.Is(err, model.ErrValidation) {
				t.Fatalf("mkdir %s: %v", name, err)
			}
			if scope == ScopeGlobal {
				if err := f.store.Rename(f.alpha, scope, "kept.txt", bad); !errors.Is(err, model.ErrValidation) {
					t.Fatalf("rename to %s: %v", name, err)
				}
				if err := f.store.Rename(f.alpha, scope, bad, "moved.txt"); !errors.Is(err, model.ErrValidation) {
					t.Fatalf("rename from %s: %v", name, err)
				}
			}
			for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
				if got := f.do(method, dataURL(scope, bad), f.alpha.Token, strings.NewReader("x")); got.Code != http.StatusBadRequest {
					t.Fatalf("%s %s answered %d", method, name, got.Code)
				}
			}
		}
	}
	// An unknown scope is refused too.
	_, err := f.store.Write(t.Context(), f.alpha, "host", "a.txt", strings.NewReader("x"), "", nil)
	wantCode(t, err, model.ErrValidation)
	if got := f.do(http.MethodGet, dataPrefix+"host/a.txt", f.alpha.Token, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown scope answered %d", got.Code)
	}
	// Nothing was written anywhere but the one file, and the host file is untouched.
	if got := tree(t, filepath.Join(f.appData, globalDataDirectory)); !slices.Equal(got, []string{"alpha/kept.txt"}) {
		t.Fatalf("global data after refused writes: %v", got)
	}
	if got := tree(t, filepath.Join(f.vault, vaultConfigDir, vaultPluginsDir)); len(got) != 0 {
		t.Fatalf("vault data after refused writes: %v", got)
	}
	if data, _ := os.ReadFile(outside); string(data) != "host file" {
		t.Fatalf("the host file changed: %q", data)
	}
}

func TestDataRefusesSymlinks(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	f.put(t, f.alpha, ScopeGlobal, "mine.txt", []byte("alpha"))
	f.put(t, f.beta, ScopeGlobal, "private.txt", []byte("beta only"))
	outsideDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(secret, []byte("host secret"), 0600); err != nil {
		t.Fatal(err)
	}
	alphaDir := filepath.Join(f.appData, globalDataDirectory, "alpha")
	for name, target := range map[string]string{"out": outsideDir, "file-link": secret, "sibling": filepath.Join("..", "beta"),
		"inner": "mine.txt"} {
		if err := os.Symlink(target, filepath.Join(alphaDir, name)); err != nil {
			t.Skip("symbolic links are not available:", err)
		}
	}
	for _, path := range []string{"out/secret.txt", "file-link", "sibling/private.txt", "inner"} {
		if data, err := f.read(t, f.alpha, ScopeGlobal, path); err == nil {
			t.Fatalf("read through the link %s: %q", path, data)
		}
		if entry, err := f.store.Stat(f.alpha, ScopeGlobal, path); err == nil && entry != nil && path != "file-link" && path != "inner" {
			t.Fatalf("stat through the link %s: %+v", path, entry)
		}
		if got := f.do(http.MethodGet, dataURL(ScopeGlobal, path), f.alpha.Token, nil); got.Code == http.StatusOK {
			t.Fatalf("GET through the link %s: %q", path, got.Body.String())
		}
	}
	for _, path := range []string{"out/new.txt", "file-link", "sibling/new.txt", "sibling/private.txt", "inner"} {
		if _, err := f.store.Write(t.Context(), f.alpha, ScopeGlobal, path, strings.NewReader("overwritten"), "", nil); err == nil {
			t.Fatalf("wrote through the link %s", path)
		}
		if got := f.do(http.MethodPut, dataURL(ScopeGlobal, path), f.alpha.Token, strings.NewReader("overwritten")); got.Code == http.StatusOK {
			t.Fatalf("PUT through the link %s", path)
		}
	}
	for _, dir := range []string{"out", "sibling"} {
		if entries, err := f.store.List(f.alpha, ScopeGlobal, dir, true); err == nil {
			t.Fatalf("listed through the link %s: %v", dir, entries)
		}
		if err := f.store.Mkdir(f.alpha, ScopeGlobal, dir+"/made"); err == nil {
			t.Fatalf("made a folder through the link %s", dir)
		}
		if err := f.store.Rename(f.alpha, ScopeGlobal, "mine.txt", dir+"/moved.txt"); err == nil {
			t.Fatalf("renamed through the link %s", dir)
		}
		if err := f.store.Remove(f.alpha, ScopeGlobal, dir+"/secret.txt", true); err == nil {
			t.Fatalf("removed through the link %s", dir)
		}
	}
	// A listing never shows or follows a link.
	entries, err := f.store.List(f.alpha, ScopeGlobal, "", true)
	if err != nil || len(entries) != 1 || entries[0].Path != "mine.txt" {
		t.Fatalf("listing with links present: %+v, %v", entries, err)
	}
	// Removing a link removes the link, never what it points at.
	for _, name := range []string{"out", "file-link", "sibling"} {
		if err := f.store.Remove(f.alpha, ScopeGlobal, name, true); err != nil {
			t.Fatalf("remove the link %s: %v", name, err)
		}
	}
	if data, _ := os.ReadFile(secret); string(data) != "host secret" {
		t.Fatalf("the host file changed: %q", data)
	}
	if data, _ := f.read(t, f.beta, ScopeGlobal, "private.txt"); string(data) != "beta only" {
		t.Fatalf("beta's file changed: %q", data)
	}
	if got := tree(t, outsideDir); !slices.Equal(got, []string{"secret.txt"}) {
		t.Fatalf("the outside folder changed: %v", got)
	}

	// A plugin folder that is itself a link to another plugin's is not used.
	if err := os.RemoveAll(alphaDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("beta", alphaDir); err != nil {
		t.Fatal(err)
	}
	if data, err := f.read(t, f.alpha, ScopeGlobal, "private.txt"); err == nil {
		t.Fatalf("alpha read beta's file through a linked folder: %q", data)
	}
	if _, err := f.store.Write(t.Context(), f.alpha, ScopeGlobal, "private.txt", strings.NewReader("x"), "", nil); err == nil {
		t.Fatal("alpha wrote into beta's folder through a linked folder")
	}
	if entries, err := f.store.List(f.alpha, ScopeGlobal, "", true); err == nil && len(entries) > 0 {
		t.Fatalf("alpha listed beta's folder: %v", entries)
	}
	// The same holds for the vault's plugin folders.
	f.put(t, f.beta, ScopeVault, "vault.txt", []byte("beta vault"))
	if err := os.Symlink("beta", filepath.Join(f.vault, vaultConfigDir, vaultPluginsDir, "alpha")); err != nil {
		t.Fatal(err)
	}
	if data, err := f.read(t, f.alpha, ScopeVault, "vault.txt"); err == nil {
		t.Fatalf("alpha read beta's vault file through a linked folder: %q", data)
	}
	if data, _ := f.read(t, f.beta, ScopeGlobal, "private.txt"); string(data) != "beta only" {
		t.Fatalf("beta's file changed: %q", data)
	}
}

func TestDataIsIsolatedPerPluginAndSession(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	for _, scope := range []string{ScopeGlobal, ScopeVault} {
		f.put(t, f.alpha, scope, "notes/a.txt", []byte("alpha "+scope))
		if entry, err := f.store.Stat(f.beta, scope, "notes/a.txt"); err != nil || entry != nil {
			t.Fatalf("beta sees alpha's %s file: %+v, %v", scope, entry, err)
		}
		if entries, err := f.store.List(f.beta, scope, "", true); err != nil || len(entries) != 0 {
			t.Fatalf("beta lists alpha's %s data: %v, %v", scope, entries, err)
		}
		if _, err := f.read(t, f.beta, scope, "notes/a.txt"); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("beta read alpha's %s file: %v", scope, err)
		}
		if err := f.store.Remove(f.beta, scope, "notes", true); err != nil {
			t.Fatal(err)
		}
		if err := f.store.Rename(f.beta, scope, "notes/a.txt", "stolen.txt"); err == nil {
			t.Fatalf("beta renamed alpha's %s file", scope)
		}
		if usage, err := f.store.Usage(f.beta, scope); err != nil || usage.UsedBytes != 0 || usage.FileCount != 0 {
			t.Fatalf("beta's %s usage counts alpha's data: %+v, %v", scope, usage, err)
		}
		f.put(t, f.beta, scope, "notes/a.txt", []byte("beta"))
		if data, err := f.read(t, f.alpha, scope, "notes/a.txt"); err != nil || string(data) != "alpha "+scope {
			t.Fatalf("alpha's %s file after beta wrote the same path: %q, %v", scope, data, err)
		}
		// Over HTTP the token alone picks the folder.
		if got := f.do(http.MethodGet, dataURL(scope, "notes/a.txt"), f.beta.Token, nil); got.Body.String() != "beta" {
			t.Fatalf("beta's GET: %d %q", got.Code, got.Body.String())
		}
		if got := f.do(http.MethodDelete, dataURL(scope, "notes/a.txt"), f.beta.Token, nil); got.Code != http.StatusOK {
			t.Fatalf("beta's DELETE: %d", got.Code)
		}
		if got := f.do(http.MethodGet, dataURL(scope, "notes/a.txt"), f.beta.Token, nil); got.Code != http.StatusNotFound {
			t.Fatalf("beta's GET after its delete: %d", got.Code)
		}
		if got := f.do(http.MethodGet, dataURL(scope, "notes/a.txt"), f.alpha.Token, nil); got.Body.String() != "alpha "+scope {
			t.Fatalf("alpha's GET after beta's delete: %d %q", got.Code, got.Body.String())
		}
	}
	// The files are where the layout says, and nowhere else.
	if got := tree(t, filepath.Join(f.appData, globalDataDirectory)); !slices.Equal(got, []string{"alpha/notes/a.txt"}) {
		t.Fatalf("global layout: %v", got)
	}
	if got := tree(t, filepath.Join(f.vault, vaultConfigDir, vaultPluginsDir)); !slices.Equal(got, []string{"alpha/notes/a.txt"}) {
		t.Fatalf("vault layout: %v", got)
	}

	// No token, a made-up token and a plugin id are not sessions.
	target := dataURL(ScopeGlobal, "notes/a.txt")
	for name, token := range map[string]string{"no token": "", "forged": strings.Repeat("a", 64), "plugin id": "alpha"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPost} {
			if got := f.do(method, target, token, strings.NewReader("x")); got.Code != http.StatusUnauthorized {
				t.Fatalf("%s %s answered %d", method, name, got.Code)
			}
		}
	}
	// A header naming another plugin changes nothing.
	if got := f.do(http.MethodGet, target, f.beta.Token, nil, "X-Edzet-Plugin-Id", "alpha"); got.Code != http.StatusNotFound {
		t.Fatalf("a plugin id header was honoured: %d", got.Code)
	}
	// A plugin without the storage permission has no data at all.
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		if got := f.do(method, target, f.bare.Token, strings.NewReader("x")); got.Code != http.StatusForbidden {
			t.Fatalf("%s without the permission answered %d", method, got.Code)
		}
	}
	if _, err := f.store.Write(t.Context(), f.bare, ScopeGlobal, "a.txt", strings.NewReader("x"), "", nil); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("a plugin without the permission wrote: %v", err)
	}
	if _, err := f.store.List(f.bare, ScopeGlobal, "../alpha", true); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("a plugin without the permission listed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.appData, globalDataDirectory, "bare")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("a folder was made for a plugin without the permission")
	}
	// A revoked session is refused at once.
	f.manager.Sessions().RevokePlugin("alpha")
	if got := f.do(http.MethodGet, target, f.alpha.Token, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked session answered %d", got.Code)
	}
	// Without an open vault there is no vault scope; the global scope stays.
	f.manager.SetActiveVault("")
	if _, err := f.store.Write(t.Context(), f.beta, ScopeVault, "a.txt", strings.NewReader("x"), "", nil); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("vault write without a vault: %v", err)
	}
	f.put(t, f.beta, ScopeGlobal, "still.txt", []byte("ok"))
}

// cutReader fails after its data, the way a dropped connection does.
type cutReader struct {
	data []byte
	then func() error
}

func (r *cutReader) Read(buffer []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.then()
	}
	n := copy(buffer, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestDataQuotaAndCleanup(t *testing.T) {
	t.Parallel()
	if quota := DefaultDataQuota(); quota.MaxGlobalBytes < 2<<30 || quota.MaxVaultBytes < 256<<20 {
		t.Fatalf("the default quota is too small for a speech model: %+v", quota)
	}
	f := newDataFixture(t)
	f.store.SetQuota(DataQuota{MaxVaultBytes: 1 << 20, MaxGlobalBytes: 2 << 20, MaxFileCount: 6, MaxPathDepth: 16})
	globalDir := filepath.Join(f.appData, globalDataDirectory)
	vaultDir := filepath.Join(f.vault, vaultConfigDir, vaultPluginsDir)

	// A write larger than the quota is refused and leaves nothing.
	for scope, limit := range map[string]int{ScopeVault: 1 << 20, ScopeGlobal: 2 << 20} {
		_, err := f.store.Write(t.Context(), f.alpha, scope, "big.bin", bytes.NewReader(pattern(limit+1)), "", nil)
		wantCode(t, err, ErrDataQuota)
		if got := f.do(http.MethodPut, dataURL(scope, "big.bin"), f.alpha.Token, bytes.NewReader(pattern(limit+1))); got.Code != http.StatusRequestEntityTooLarge ||
			got.Header().Get(dataErrorHeader) != string(ErrDataQuota) {
			t.Fatalf("oversized %s PUT answered %d %s", scope, got.Code, got.Body.String())
		}
		// Without a Content-Length the write is cut off byte by byte.
		request := httptest.NewRequest(http.MethodPut, dataURL(scope, "big.bin"), io.NopCloser(bytes.NewReader(pattern(limit+1))))
		request.Header.Set(SessionHeader, f.alpha.Token)
		request.ContentLength = -1
		recorder := httptest.NewRecorder()
		f.handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("oversized chunked %s PUT answered %d", scope, recorder.Code)
		}
	}
	if got := append(tree(t, globalDir), tree(t, vaultDir)...); len(got) != 0 {
		t.Fatalf("refused writes left files: %v", got)
	}

	// Exactly the quota fits, replacing a file needs no extra room, and one more byte does not fit.
	f.put(t, f.alpha, ScopeVault, "model.bin", pattern(1<<20))
	f.put(t, f.alpha, ScopeVault, "model.bin", pattern(1<<20))
	_, err := f.store.Write(t.Context(), f.alpha, ScopeVault, "extra.txt", strings.NewReader("x"), "", nil)
	wantCode(t, err, ErrDataQuota)
	if usage, err := f.store.Usage(f.alpha, ScopeVault); err != nil || usage.UsedBytes != 1<<20 || usage.QuotaBytes != 1<<20 || usage.FileCount != 1 {
		t.Fatalf("vault usage: %+v, %v", usage, err)
	}
	// One plugin's full quota is not another's, and not the other scope's.
	f.put(t, f.beta, ScopeVault, "model.bin", pattern(1<<20))
	f.put(t, f.alpha, ScopeGlobal, "a.bin", pattern(1<<20))
	// Deleting frees the room again.
	if err := f.store.Remove(f.alpha, ScopeVault, "model.bin", false); err != nil {
		t.Fatal(err)
	}
	f.put(t, f.alpha, ScopeVault, "extra.txt", []byte("x"))

	// A cancelled write, a dropped connection, an unloaded plugin and a wrong
	// checksum all leave no file and no temporary file.
	ctx, cancel := context.WithCancel(t.Context())
	_, err = f.store.Write(ctx, f.alpha, ScopeGlobal, "cancelled.bin", &cutReader{data: pattern(300 << 10), then: func() error {
		cancel()
		return nil
	}}, "", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled write: %v", err)
	}
	_, err = f.store.Write(t.Context(), f.alpha, ScopeGlobal, "dropped.bin", &cutReader{data: pattern(300 << 10),
		then: func() error { return io.ErrUnexpectedEOF }}, "", nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("dropped write: %v", err)
	}
	_, err = f.store.Write(t.Context(), f.alpha, ScopeGlobal, "wrong.bin", strings.NewReader("content"), sha([]byte("other")), nil)
	wantCode(t, err, ErrDataChecksum)
	_, err = f.store.Write(t.Context(), f.alpha, ScopeGlobal, "wrong.bin", strings.NewReader("content"), "not-a-checksum", nil)
	wantCode(t, err, model.ErrValidation)
	if result, err := f.store.Write(t.Context(), f.alpha, ScopeGlobal, "right.bin", strings.NewReader("content"),
		strings.ToUpper(sha([]byte("content"))), nil); err != nil || result.SHA256 != sha([]byte("content")) || result.Entry.Size != 7 {
		t.Fatalf("checked write: %+v, %v", result, err)
	}
	gamma, err := f.manager.IssueSession("beta")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.store.Write(t.Context(), gamma, ScopeGlobal, "unloaded.bin", &cutReader{data: pattern(300 << 10), then: func() error {
		f.manager.Sessions().RevokeToken(gamma.Token)
		return nil
	}}, "", nil)
	wantCode(t, err, model.ErrUnauthorized)
	if got := tree(t, globalDir); !slices.Equal(got, []string{"alpha/a.bin", "alpha/right.bin"}) {
		t.Fatalf("global data after failed writes: %v", got)
	}
	noTempFiles(t, globalDir, vaultDir)
	// The room the failed writes held is free again.
	if usage, err := f.store.Usage(f.alpha, ScopeGlobal); err != nil || usage.UsedBytes != 1<<20+7 {
		t.Fatalf("global usage after failed writes: %+v, %v", usage, err)
	}

	// The file count is capped too, folders included.
	for index := range 4 {
		f.put(t, f.alpha, ScopeGlobal, fmt.Sprintf("small-%d.txt", index), []byte("x"))
	}
	_, err = f.store.Write(t.Context(), f.alpha, ScopeGlobal, "one-too-many.txt", strings.NewReader("x"), "", nil)
	wantCode(t, err, ErrDataQuota)
	wantCode(t, f.store.Mkdir(f.alpha, ScopeGlobal, "folder"), ErrDataQuota)
	f.put(t, f.alpha, ScopeGlobal, "small-0.txt", []byte("y"))

	// A temporary file an earlier crash left is removed and never listed.
	stale := filepath.Join(globalDir, "alpha", dataTempPrefix+"crashed")
	if err := os.WriteFile(stale, pattern(1<<10), 0600); err != nil {
		t.Fatal(err)
	}
	if entries, err := f.store.List(f.alpha, ScopeGlobal, "", true); err != nil || len(entries) != 6 {
		t.Fatalf("listing with a stale temporary file: %v, %v", entries, err)
	}
	if _, err := f.store.Usage(f.alpha, ScopeGlobal); err != nil {
		t.Fatal(err)
	}
	noTempFiles(t, globalDir)
}

func TestDataStreamsLargeFilesWithRangeReads(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	server := httptest.NewServer(f.handler)
	defer server.Close()
	call := func(method, target string, body io.Reader, headers ...string) (*http.Response, []byte) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, server.URL+target, body)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set(SessionHeader, f.alpha.Token)
		for index := 0; index+1 < len(headers); index += 2 {
			request.Header.Set(headers[index], headers[index+1])
		}
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response, data
	}
	// 20 MiB is past the old 16 MiB in-memory ceiling. The body has no
	// Content-Length, so it arrives chunked.
	content := pattern(20<<20 + 12345)
	target := dataURL(ScopeGlobal, "models/ggml-base.bin")
	response, body := call(http.MethodPut, target, io.NopCloser(bytes.NewReader(content)))
	var written DataWriteResult
	if err := json.Unmarshal(body, &written); err != nil || response.StatusCode != http.StatusOK ||
		written.SHA256 != sha(content) || written.Entry.Size != int64(len(content)) || written.Entry.Path != "models/ggml-base.bin" {
		t.Fatalf("streamed PUT: %d %s", response.StatusCode, body)
	}
	response, body = call(http.MethodGet, target, nil)
	if response.StatusCode != http.StatusOK || !bytes.Equal(body, content) ||
		response.Header.Get("Content-Type") != "application/octet-stream" || response.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("full GET: %d, %d bytes, %v", response.StatusCode, len(body), response.Header)
	}
	if response, _ = call(http.MethodHead, target, nil); response.ContentLength != int64(len(content)) || response.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("HEAD: %d %v", response.ContentLength, response.Header)
	}
	for _, span := range []struct {
		header     string
		start, end int
	}{
		{"bytes=0-0", 0, 1},
		{"bytes=1048576-2097151", 1 << 20, 2 << 20},
		{fmt.Sprintf("bytes=%d-", 18<<20), 18 << 20, len(content)},
		{"bytes=-4096", len(content) - 4096, len(content)},
	} {
		response, body = call(http.MethodGet, target, nil, "Range", span.header)
		wantRange := fmt.Sprintf("bytes %d-%d/%d", span.start, span.end-1, len(content))
		if response.StatusCode != http.StatusPartialContent || response.Header.Get("Content-Range") != wantRange ||
			!bytes.Equal(body, content[span.start:span.end]) {
			t.Fatalf("Range %s: %d %q, %d bytes", span.header, response.StatusCode, response.Header.Get("Content-Range"), len(body))
		}
	}
	if response, _ = call(http.MethodGet, target, nil, "Range", fmt.Sprintf("bytes=%d-", len(content)+10)); response.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("a range past the end answered %d", response.StatusCode)
	}

	// A chunked upload, for webviews that cannot stream one request body.
	upload := dataURL(ScopeVault, "backup/archive.bin")
	response, body = call(http.MethodPost, upload+"?upload=start", nil)
	var started struct{ UploadID string }
	if err := json.Unmarshal(body, &started); err != nil || started.UploadID == "" {
		t.Fatalf("upload start: %d %s", response.StatusCode, body)
	}
	chunk := 6 << 20
	for offset := 0; offset < len(content); offset += chunk {
		end := min(offset+chunk, len(content))
		if offset == chunk {
			// A repeated or skipped chunk is refused and changes nothing.
			if response, _ = call(http.MethodPut, fmt.Sprintf("%s?upload=%s&offset=%d", upload, started.UploadID, 0),
				bytes.NewReader(content[:10])); response.StatusCode != http.StatusConflict {
				t.Fatalf("an out-of-order chunk answered %d", response.StatusCode)
			}
			// Another plugin cannot touch the upload.
			request, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s%s?upload=%s&offset=%d", server.URL, upload, started.UploadID, offset),
				strings.NewReader("injected"))
			request.Header.Set(SessionHeader, f.beta.Token)
			foreign, err := server.Client().Do(request)
			if err != nil || foreign.StatusCode != http.StatusNotFound {
				t.Fatalf("another plugin's chunk: %v, %v", foreign, err)
			}
			foreign.Body.Close()
		}
		response, body = call(http.MethodPut, fmt.Sprintf("%s?upload=%s&offset=%d", upload, started.UploadID, offset), bytes.NewReader(content[offset:end]))
		if response.StatusCode != http.StatusOK {
			t.Fatalf("chunk at %d: %d %s", offset, response.StatusCode, body)
		}
	}
	// The file does not exist until the upload is committed.
	if entry, _ := f.store.Stat(f.alpha, ScopeVault, "backup/archive.bin"); entry != nil {
		t.Fatal("an unfinished upload is visible")
	}
	response, body = call(http.MethodPost, fmt.Sprintf("%s?upload=%s&sha256=%s", upload, started.UploadID, sha(content)), nil)
	if err := json.Unmarshal(body, &written); err != nil || response.StatusCode != http.StatusOK || written.SHA256 != sha(content) {
		t.Fatalf("upload commit: %d %s", response.StatusCode, body)
	}
	if data, err := f.read(t, f.alpha, ScopeVault, "backup/archive.bin"); err != nil || !bytes.Equal(data, content) {
		t.Fatalf("the uploaded file differs: %d bytes, %v", len(data), err)
	}

	// An aborted upload, and one whose plugin is unloaded, leave nothing.
	for _, end := range []string{"abort", "revoke"} {
		_, body = call(http.MethodPost, dataURL(ScopeGlobal, "partial-"+end+".bin")+"?upload=start", nil)
		if err := json.Unmarshal(body, &started); err != nil {
			t.Fatal(err)
		}
		call(http.MethodPut, fmt.Sprintf("%s?upload=%s&offset=0", upload, started.UploadID), bytes.NewReader(content[:1<<20]))
		if end == "abort" {
			call(http.MethodDelete, upload+"?upload="+started.UploadID, nil)
		} else {
			f.manager.Sessions().RevokePlugin("alpha")
		}
	}
	// The unload drops the upload a moment after the session ends.
	var left []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if left = tree(t, filepath.Join(f.appData, globalDataDirectory)); len(left) == 1 {
			break
		}
	}
	if !slices.Equal(left, []string{"alpha/models/ggml-base.bin"}) {
		t.Fatalf("global data after dropped uploads: %v", left)
	}
}

func TestDataFoldersRenameAndUninstall(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	f.put(t, f.alpha, ScopeGlobal, "cache/one.json", []byte("1"))
	f.put(t, f.alpha, ScopeGlobal, "cache/deep/two.json", []byte("22"))
	f.put(t, f.alpha, ScopeGlobal, "top.txt", []byte("333"))
	if err := f.store.Mkdir(f.alpha, ScopeGlobal, "empty/inner"); err != nil {
		t.Fatal(err)
	}
	paths := func(entries []DataEntry) string {
		names := []string{}
		for _, entry := range entries {
			name := entry.Path
			if entry.IsDir {
				name += "/"
			}
			names = append(names, name)
		}
		return strings.Join(names, " ")
	}
	entries, err := f.store.List(f.alpha, ScopeGlobal, "", false)
	if err != nil || paths(entries) != "cache/ empty/ top.txt" {
		t.Fatalf("top listing: %q, %v", paths(entries), err)
	}
	entries, err = f.store.List(f.alpha, ScopeGlobal, "cache", true)
	if err != nil || paths(entries) != "cache/deep/ cache/deep/two.json cache/one.json" {
		t.Fatalf("recursive listing: %q, %v", paths(entries), err)
	}
	if entry, err := f.store.Stat(f.alpha, ScopeGlobal, "cache/deep/two.json"); err != nil || entry == nil || entry.Size != 2 || entry.IsDir || entry.ModifiedAt == "" {
		t.Fatalf("stat: %+v, %v", entry, err)
	}
	if entries, err := f.store.List(f.alpha, ScopeGlobal, "top.txt", false); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("listing a file: %v, %v", entries, err)
	}
	if err := f.store.Rename(f.alpha, ScopeGlobal, "cache/one.json", "archive/2026/one.json"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, f.store.Rename(f.alpha, ScopeGlobal, "top.txt", "archive/2026/one.json"), model.ErrConflict)
	wantCode(t, f.store.Rename(f.alpha, ScopeGlobal, "missing.txt", "x.txt"), model.ErrNotFound)
	wantCode(t, f.store.Rename(f.alpha, ScopeGlobal, "cache", "cache/deep/cache"), model.ErrValidation)
	wantCode(t, f.store.Remove(f.alpha, ScopeGlobal, "cache", false), model.ErrValidation)
	_, err = f.store.Write(t.Context(), f.alpha, ScopeGlobal, "cache", strings.NewReader("x"), "", nil)
	wantCode(t, err, model.ErrValidation)
	if err := f.store.Remove(f.alpha, ScopeGlobal, "cache", true); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Remove(f.alpha, ScopeGlobal, "never-there/file", false); err != nil {
		t.Fatal(err)
	}
	if usage, err := f.store.Usage(f.alpha, ScopeGlobal); err != nil || usage.UsedBytes != 4 || usage.FileCount != 6 {
		t.Fatalf("usage: %+v, %v", usage, err)
	}

	// Uninstalling removes the plugin's global data, not its vault data and not another plugin's.
	f.put(t, f.alpha, ScopeVault, "state.json", []byte("{}"))
	f.put(t, f.beta, ScopeGlobal, "keep.txt", []byte("beta"))
	if err := f.manager.Remove("alpha"); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, filepath.Join(f.appData, globalDataDirectory)); !slices.Equal(got, []string{"beta/keep.txt"}) {
		t.Fatalf("global data after uninstall: %v", got)
	}
	if got := tree(t, filepath.Join(f.vault, vaultConfigDir, vaultPluginsDir)); !slices.Equal(got, []string{"alpha/state.json"}) {
		t.Fatalf("vault data after uninstall: %v", got)
	}
	// What a plugin stored in the vault is never taken for a plugin of that vault.
	if found := scanVaultPlugins(f.vault, "now"); len(found) != 0 {
		t.Fatalf("vault data was discovered as a plugin: %+v", found)
	}
}

func TestDataNestedMkdirAndRenameRespectMaxFileCount(t *testing.T) {
	t.Parallel()
	f := newDataFixture(t)
	f.store.SetQuota(DataQuota{
		MaxGlobalBytes: 1 << 20,
		MaxVaultBytes:  1 << 20,
		MaxFileCount:   4,
		MaxPathDepth:   16,
	})
	// Occupy 3 entries (leaves room for only 1 more entry).
	f.put(t, f.alpha, ScopeGlobal, "a.txt", []byte("1"))
	f.put(t, f.alpha, ScopeGlobal, "b.txt", []byte("2"))
	f.put(t, f.alpha, ScopeGlobal, "c.txt", []byte("3"))

	// Nested Mkdir creating 3 directories must fail MaxFileCount quota.
	wantCode(t, f.store.Mkdir(f.alpha, ScopeGlobal, "d1/d2/d3"), ErrDataQuota)
	// Rename creating 2 missing parent directories must also fail MaxFileCount quota.
	wantCode(t, f.store.Rename(f.alpha, ScopeGlobal, "a.txt", "p1/p2/a.txt"), ErrDataQuota)
	// Write creating a parent dir + new file (2 entries) must fail MaxFileCount quota.
	_, err := f.store.Write(t.Context(), f.alpha, ScopeGlobal, "sub/new.txt", strings.NewReader("x"), "", nil)
	wantCode(t, err, ErrDataQuota)
	// Single-directory Mkdir fits the exact remaining 1 slot.
	if err := f.store.Mkdir(f.alpha, ScopeGlobal, "okdir"); err != nil {
		t.Fatalf("single Mkdir within quota failed: %v", err)
	}
}
