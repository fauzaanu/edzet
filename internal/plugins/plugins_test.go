package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
)

const validManifest = `{"id":"hello-world","name":"Hello World","version":"1.0.0","description":"Says hello","author":"Acme"}`

// writePlugin creates a plugin folder and returns its canonical path.
func writePlugin(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, dir, manifest, files)
	return dir
}

func writeFiles(t *testing.T, dir, manifest string, files map[string]string) {
	t.Helper()
	if files == nil {
		files = map[string]string{"index.js": "export function activate() {}\n"}
	}
	if manifest != "" {
		files[ManifestName] = manifest
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func newManager(t *testing.T) (*Manager, *[]ChangedEvent) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	events := &[]ChangedEvent{}
	return withoutBundled(NewManager(dir, func(event ChangedEvent) { *events = append(*events, event) })), events
}

// withoutBundled leaves out the built-in plugins, so a test sees only the
// plugins it registers itself.
func withoutBundled(manager *Manager) *Manager {
	manager.bundled = nil
	return manager
}

func wantCode(t *testing.T, err error, code model.ErrorCode) {
	t.Helper()
	if !errors.Is(err, code) {
		t.Fatalf("got error %v, want code %s", err, code)
	}
}

func TestManifestValidation(t *testing.T) {
	t.Parallel()
	manifest, err := ReadManifest(writePlugin(t, `{"id":"a","name":"  Plain  "}`, nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Manifest{APIVersion: 1, ID: "a", Name: "Plain", Version: "0.0.0", Kind: "extension", Entry: "index.js", Styles: []string{}, Permissions: []string{}}
	if !reflect.DeepEqual(manifest, want) {
		t.Fatalf("defaults: got %+v", manifest)
	}

	files := map[string]string{"dist/main.mjs": "", "theme/base.css": "", "index.js": ""}
	full := `{"id":"full_plugin-1","name":"Full","version":"2.1.0-beta+3","entry":"dist/main.mjs",
		"styles":["theme/base.css"],"permissions":["workspace:read","ui:chrome"],"future":true}`
	if manifest, err = ReadManifest(writePlugin(t, full, files)); err != nil || manifest.Entry != "dist/main.mjs" ||
		!reflect.DeepEqual(manifest.Styles, []string{"theme/base.css"}) || len(manifest.Permissions) != 2 || len(manifest.Warnings) != 1 {
		t.Fatalf("full manifest: %+v, %v", manifest, err)
	}

	rejected := map[string]string{
		"not JSON":             `{`,
		"missing id":           `{"name":"x"}`,
		"uppercase id":         `{"id":"Hello","name":"x"}`,
		"id leading dash":      `{"id":"-a","name":"x"}`,
		"id with slash":        `{"id":"a/b","name":"x"}`,
		"id with dots":         `{"id":"..","name":"x"}`,
		"id too long":          `{"id":"` + strings.Repeat("a", 65) + `","name":"x"}`,
		"missing name":         `{"id":"a","name":"   "}`,
		"multiline name":       `{"id":"a","name":"x\ny"}`,
		"bad version":          `{"id":"a","name":"x","version":"1 0"}`,
		"parent entry":         `{"id":"a","name":"x","entry":"../index.js"}`,
		"nested parent entry":  `{"id":"a","name":"x","entry":"lib/../../index.js"}`,
		"absolute entry":       `{"id":"a","name":"x","entry":"/etc/passwd.js"}`,
		"unclean entry":        `{"id":"a","name":"x","entry":"./index.js"}`,
		"backslash entry":      `{"id":"a","name":"x","entry":"lib\\index.js"}`,
		"hidden entry":         `{"id":"a","name":"x","entry":".git/index.js"}`,
		"entry wrong type":     `{"id":"a","name":"x","entry":"index.html"}`,
		"entry missing file":   `{"id":"a","name":"x","entry":"missing.js"}`,
		"style wrong type":     `{"id":"a","name":"x","styles":["index.js"]}`,
		"style parent":         `{"id":"a","name":"x","styles":["../a.css"]}`,
		"style missing file":   `{"id":"a","name":"x","styles":["missing.css"]}`,
		"bad permission":       `{"id":"a","name":"x","permissions":["Read Everything"]}`,
		"long description":     `{"id":"a","name":"x","description":"` + strings.Repeat("d", 501) + `"}`,
		"oversized manifest":   `{"id":"a","name":"x","pad":"` + strings.Repeat("p", maxManifestBytes) + `"}`,
		"entry is a directory": `{"id":"a","name":"x","entry":"folder.js"}`,
	}
	for name, content := range rejected {
		dir := writePlugin(t, content, map[string]string{"index.js": "", "folder.js/keep.js": ""})
		if _, err := ReadManifest(dir); !errors.Is(err, model.ErrValidation) {
			t.Errorf("%s: got %v, want a validation error", name, err)
		}
	}
	if _, err := ReadManifest(t.TempDir()); !errors.Is(err, model.ErrValidation) {
		t.Errorf("missing manifest: %v", err)
	}
}

func TestSymlinksCannotLeavePluginFolder(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.js")
	if err := os.WriteFile(secret, []byte("export const secret = 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	outsideManifest := filepath.Join(outside, ManifestName)
	if err := os.WriteFile(outsideManifest, []byte(validManifest), 0644); err != nil {
		t.Fatal(err)
	}

	// Entry that is a symlink to a file outside the plugin folder.
	dir := writePlugin(t, validManifest, map[string]string{"keep.js": ""})
	if err := os.Symlink(secret, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("escaping entry symlink: %v", err)
	}

	// Manifest that is itself a symlink to a file outside the plugin folder.
	dir = writePlugin(t, "", map[string]string{"index.js": ""})
	if err := os.Symlink(outsideManifest, filepath.Join(dir, ManifestName)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("escaping manifest symlink: %v", err)
	}

	// A symlinked directory must not expose its target through the manifest.
	dir = writePlugin(t, `{"id":"a","name":"x","entry":"lib/secret.js"}`, map[string]string{"index.js": ""})
	if err := os.Symlink(outside, filepath.Join(dir, "lib")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("escaping directory symlink: %v", err)
	}

	// A symlink that stays inside the plugin folder is fine.
	dir = writePlugin(t, validManifest, map[string]string{"src/main.js": ""})
	if err := os.Symlink(filepath.Join("src", "main.js"), filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadManifest(dir); err != nil {
		t.Fatalf("internal symlink: %v", err)
	}
}

func TestLocalPluginLinkReloadAndSafeRemoval(t *testing.T) {
	t.Parallel()
	manager, events := newManager(t)
	source := writePlugin(t, validManifest, map[string]string{"index.js": "export const v = 1\n", "notes/readme.txt": "keep me"})

	plugin, err := manager.AddLocal(source)
	if err != nil {
		t.Fatal(err)
	}
	if plugin.ID != "hello-world" || plugin.Source != SourceLocal || plugin.Path != source || !plugin.Enabled ||
		plugin.Revision != 1 || plugin.InstalledAt == "" || plugin.Repo != "" {
		t.Fatalf("linked plugin: %+v", plugin)
	}
	// The folder is linked in place: nothing is copied into the data directory.
	if _, err := os.Stat(filepath.Join(manager.pluginsDir(), plugin.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("local plugin was copied into the managed folder: %v", err)
	}
	if _, err := manager.AddLocal(source); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("duplicate id: %v", err)
	}
	for _, bad := range []string{"", filepath.Join(source, "missing"), filepath.Join(source, "index.js")} {
		if _, err := manager.AddLocal(bad); !errors.Is(err, model.ErrValidation) {
			t.Errorf("AddLocal(%q): %v", bad, err)
		}
	}

	// An author edits the manifest; List sees it at once and Update bumps the revision.
	writeFiles(t, source, strings.Replace(validManifest, "1.0.0", "1.1.0", 1), map[string]string{})
	listed, err := manager.List()
	if err != nil || len(listed) != 1 || listed[0].Version != "1.1.0" || listed[0].Error != "" {
		t.Fatalf("live manifest: %+v, %v", listed, err)
	}
	updated, err := manager.Update(context.Background(), plugin.ID)
	if err != nil || updated.Version != "1.1.0" || updated.Revision != 2 {
		t.Fatalf("reload: %+v, %v", updated, err)
	}

	// A broken manifest is reported on the plugin, which stays registered.
	writeFiles(t, source, `{"id":"other","name":"x"}`, map[string]string{})
	if listed, _ = manager.List(); len(listed) != 1 || listed[0].Error == "" || listed[0].ID != "hello-world" {
		t.Fatalf("changed id was not reported: %+v", listed)
	}
	if _, err := manager.Update(context.Background(), plugin.ID); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("update with changed id: %v", err)
	}

	if err := manager.Remove(plugin.ID); err != nil {
		t.Fatal(err)
	}
	// Removing a local plugin only unregisters it. Every user file must survive.
	for name, want := range map[string]string{"index.js": "export const v = 1\n", "notes/readme.txt": "keep me", ManifestName: `{"id":"other","name":"x"}`} {
		got, err := os.ReadFile(filepath.Join(source, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("local file %s was touched by Remove: %q, %v", name, got, err)
		}
	}
	if listed, _ = manager.List(); len(listed) != 0 {
		t.Fatalf("plugin still registered: %+v", listed)
	}
	if err := manager.Remove(plugin.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	var operations []string
	for _, event := range *events {
		operations = append(operations, event.Operation+":"+event.PluginID)
	}
	if got := strings.Join(operations, " "); got != "add:hello-world update:hello-world remove:hello-world" {
		t.Fatalf("change events: %s", got)
	}
}

func TestRegistryAndSettingsPersist(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	source := writePlugin(t, validManifest, nil)
	if _, err := manager.AddLocal(source); err != nil {
		t.Fatal(err)
	}
	if settings, err := manager.GetSettings("hello-world"); err != nil || len(settings) != 0 {
		t.Fatalf("initial settings: %v, %v", settings, err)
	}
	stored := map[string]any{"greeting": "ހެލޯ", "count": float64(3), "nested": map[string]any{"on": true}, "list": []any{"a", "b"}}
	if _, err := manager.SetSettings("hello-world", stored); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("hello-world", false); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetSettings("hello-world", map[string]any{"big": strings.Repeat("x", maxSettingsBytes)}); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("oversized settings: %v", err)
	}
	if _, err := manager.GetSettings("missing"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("settings of unknown plugin: %v", err)
	}
	if _, err := manager.SetSettings("missing", nil); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("set settings of unknown plugin: %v", err)
	}
	info, err := os.Stat(filepath.Join(manager.dir, registryName))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("registry permissions: %v, %v", info, err)
	}

	// A new process reads the same registry from the data directory.
	reopened := NewManager(manager.dir, nil)
	settings, err := reopened.GetSettings("hello-world")
	if err != nil || !reflect.DeepEqual(settings, stored) {
		t.Fatalf("settings after reopen: %v, %v", settings, err)
	}
	plugin, err := reopened.Get("hello-world")
	if err != nil || plugin.Enabled || plugin.Path != source || plugin.Source != SourceLocal || plugin.Revision != 2 {
		t.Fatalf("plugin after reopen: %+v, %v", plugin, err)
	}
	if plugin, err = reopened.SetEnabled("hello-world", true); err != nil || !plugin.Enabled {
		t.Fatalf("enable: %+v, %v", plugin, err)
	}
	// Settings belong to the registration and go away with it.
	if err := reopened.Remove("hello-world"); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.AddLocal(source); err != nil {
		t.Fatal(err)
	}
	if settings, err = reopened.GetSettings("hello-world"); err != nil || len(settings) != 0 {
		t.Fatalf("settings survived removal: %v, %v", settings, err)
	}

	if err := os.WriteFile(filepath.Join(manager.dir, registryName), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager(manager.dir, nil).List(); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("damaged registry: %v", err)
	}
}

func TestAssetRoute(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.js"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	source := writePlugin(t, validManifest, map[string]string{
		"index.js": "export function activate() {}\n", "lib/util.mjs": "export const util = 1\n",
		"theme.css": "body { color: red }", "data/words.json": `{"a":1}`, "img/icon.png": "png", "img/photo.JPG": "jpg",
		"page.html": "<script>alert(1)</script>", "icon.svg": "<svg/>", "notes.txt": "text", "README.md": "# hi",
		"model/decoder.wasm": "\x00asm", "fonts/body.woff2": "woff2", "fonts/body.ttf": "ttf", "fonts/body.OTF": "otf",
		"data/words.csv": "a,b\n", "run.sh": "#!/bin/sh\n", "notes.xml": "<a/>", "page.htm": "<p>",
		".env": "TOKEN=1", ".git/config.json": "{}", "lib/.hidden.js": "hidden",
	})
	if err := os.Symlink(filepath.Join(outside, "secret.js"), filepath.Join(source, "leak.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "linked")); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.AddLocal(source); err != nil {
		t.Fatal(err)
	}
	passed := 0
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		passed++
		w.WriteHeader(http.StatusTeapot)
	}))
	request := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		// Set the path directly so traversal attempts reach the handler unnormalized.
		handler.ServeHTTP(recorder, &http.Request{Method: method, URL: &url.URL{Path: path}, Header: http.Header{}})
		return recorder
	}

	served := map[string]string{
		"index.js": "text/javascript; charset=utf-8", "lib/util.mjs": "text/javascript; charset=utf-8",
		"theme.css": "text/css; charset=utf-8", "data/words.json": "application/json; charset=utf-8",
		"img/icon.png": "image/png", "img/photo.JPG": "image/jpeg",
		"model/decoder.wasm": "application/wasm", "fonts/body.woff2": "font/woff2", "fonts/body.ttf": "font/ttf",
		"fonts/body.OTF": "font/otf", "notes.txt": "text/plain; charset=utf-8", "data/words.csv": "text/csv; charset=utf-8",
		"page.html": "text/html; charset=utf-8", "icon.svg": "image/svg+xml",
	}
	// SVG and HTML can carry script, so they are served with a policy that runs none.
	const policy = "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'"
	for name, mime := range served {
		response := request(http.MethodGet, AssetPrefix+"hello-world/"+name)
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != mime ||
			response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: status %d, headers %v", name, response.Code, response.Header())
		}
		want := ""
		if name == "page.html" || name == "icon.svg" {
			want = policy
		}
		if got := response.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: Content-Security-Policy %q, want %q", name, got, want)
		}
	}
	if body := request(http.MethodGet, AssetPrefix+"hello-world/page.html").Body.String(); body != "<script>alert(1)</script>" {
		t.Fatalf("html body: %q", body)
	}
	if response := request(http.MethodHead, AssetPrefix+"hello-world/icon.svg"); response.Code != http.StatusOK ||
		response.Header().Get("Content-Security-Policy") != policy {
		t.Fatalf("HEAD svg: %d, headers %v", response.Code, response.Header())
	}
	if body := request(http.MethodGet, AssetPrefix+"hello-world/index.js").Body.String(); body != "export function activate() {}\n" {
		t.Fatalf("entry body: %q", body)
	}
	if response := request(http.MethodHead, AssetPrefix+"hello-world/index.js"); response.Code != http.StatusOK || response.Body.Len() != 0 {
		t.Fatalf("HEAD: %d with %d bytes", response.Code, response.Body.Len())
	}
	if response := request(http.MethodPost, AssetPrefix+"hello-world/index.js"); response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", response.Code)
	}

	blocked := []string{
		"hello-world/README.md", "hello-world/run.sh", "hello-world/notes.xml", "hello-world/page.htm",
		"hello-world/" + ManifestName + "x", "hello-world/.env", "hello-world/.git/config.json", "hello-world/lib/.hidden.js",
		"hello-world/leak.js", "hello-world/linked/secret.js",
		"hello-world/../secret.js", "hello-world/lib/../../secret.js", "hello-world/lib/../index.js", "hello-world//index.js",
		"hello-world/./index.js", "hello-world/lib\\util.mjs", "hello-world/" + filepath.Join(outside, "secret.js"),
		"hello-world/missing.js", "hello-world/lib", "hello-world/", "hello-world",
		"unknown/index.js", "../hello-world/index.js", "Hello-World/index.js", "",
	}
	for _, name := range blocked {
		if response := request(http.MethodGet, AssetPrefix+name); response.Code != http.StatusNotFound {
			t.Errorf("%q: status %d, body %q", name, response.Code, response.Body.String())
		}
	}

	// Only enabled plugins are served.
	if _, err := manager.SetEnabled("hello-world", false); err != nil {
		t.Fatal(err)
	}
	if response := request(http.MethodGet, AssetPrefix+"hello-world/index.js"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled plugin served: %d", response.Code)
	}
	if _, err := manager.SetEnabled("hello-world", true); err != nil {
		t.Fatal(err)
	}
	// Reload sees the file on disk at once.
	writeFiles(t, source, "", map[string]string{"index.js": "export const next = 2\n"})
	if body := request(http.MethodGet, AssetPrefix+"hello-world/index.js").Body.String(); body != "export const next = 2\n" {
		t.Fatalf("edited entry: %q", body)
	}
	if err := manager.Remove("hello-world"); err != nil {
		t.Fatal(err)
	}
	if response := request(http.MethodGet, AssetPrefix+"hello-world/index.js"); response.Code != http.StatusNotFound {
		t.Fatalf("removed plugin served: %d", response.Code)
	}

	if passed != 0 {
		t.Fatalf("plugin requests reached the next handler %d times", passed)
	}
	if response := request(http.MethodGet, "/index.html"); response.Code != http.StatusTeapot || passed != 1 {
		t.Fatalf("other routes must pass through: %d", response.Code)
	}
}

func TestParseRepoAndRef(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"acme/hello", " acme/hello ", "https://github.com/acme/hello", "https://github.com/acme/hello.git",
		"https://github.com/acme/hello/", "github.com/acme/hello", "https://www.github.com/acme/hello"} {
		owner, repo, err := ParseRepo(input)
		if err != nil || owner != "acme" || repo != "hello" {
			t.Errorf("ParseRepo(%q) = %q, %q, %v", input, owner, repo, err)
		}
	}
	if owner, repo, err := ParseRepo("Some-Org/my.plugin_v2"); err != nil || owner != "Some-Org" || repo != "my.plugin_v2" {
		t.Errorf("mixed repo name: %q, %q, %v", owner, repo, err)
	}
	for _, input := range []string{"", "hello", "acme/hello/extra", "https://gitlab.com/acme/hello", "http://github.com/acme/hello",
		"https://user:token@github.com/acme/hello", "https://github.com/acme/hello?x=1", "https://github.com/acme/hello#x",
		"--upload-pack=touch /acme", "-acme/hello", "acme/..", "acme/hello world", "acme/$(id)", "file:///tmp/repo",
		"git@github.com:acme/hello.git", "https://github.com.evil.example/acme/hello"} {
		if _, _, err := ParseRepo(input); !errors.Is(err, model.ErrValidation) {
			t.Errorf("ParseRepo(%q) accepted: %v", input, err)
		}
	}
	for _, ref := range []string{"", "main", "v1.2.0", "release/2026-12", "feature_x"} {
		if !validRef(ref) {
			t.Errorf("ref %q rejected", ref)
		}
	}
	for _, ref := range []string{"-b", "--upload-pack=x", "a..b", "a b", "a;b", "a//b", "main/", "x.lock", "$(id)", strings.Repeat("a", 201)} {
		if validRef(ref) {
			t.Errorf("ref %q accepted", ref)
		}
	}
}

// git runs a fixture command with a fixed identity and no signing.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-c", "user.name=Edzet Test", "-c", "user.email=test@edzet.invalid",
		"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", "-c", "init.defaultBranch=main", "-c", "core.hooksPath=/dev/null"}, args...)...)
	command.Dir = dir
	command.Env = append(gitEnvironment(), "GIT_CONFIG_NOSYSTEM=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// TestGitHubInstallUpdateRemove drives the clone flow against a local bare
// repository, so it needs git but no network.
func TestGitHubInstallUpdateRemove(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	manager, events := newManager(t)
	fixtures := t.TempDir()
	bare := filepath.Join(fixtures, "hello.git")
	work := filepath.Join(fixtures, "work")
	git(t, fixtures, "init", "--bare", "--initial-branch=main", bare)
	git(t, fixtures, "init", "--initial-branch=main", work)
	git(t, work, "remote", "add", "origin", bare)
	commit := func(manifest, entry, message string) string {
		t.Helper()
		writeFiles(t, work, manifest, map[string]string{"index.js": entry})
		git(t, work, "add", "-A")
		git(t, work, "commit", "-m", message)
		git(t, work, "push", "origin", "main")
		return git(t, work, "rev-parse", "HEAD")
	}
	first := commit(validManifest, "export const version = 1\n", "first")
	git(t, work, "tag", "v1.0.0")
	git(t, work, "push", "origin", "v1.0.0")

	var requested []string
	manager.remoteURL = func(owner, repo string) string {
		requested = append(requested, owner+"/"+repo)
		return "file://" + bare
	}

	plugin, err := manager.InstallFromGitHub(context.Background(), "https://github.com/acme/hello.git", "")
	if err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(manager.pluginsDir(), "hello-world")
	if plugin.ID != "hello-world" || plugin.Source != SourceGitHub || plugin.Repo != "acme/hello" || plugin.Ref != "" ||
		plugin.Path != managed || plugin.Commit != first || plugin.Enabled || !plugin.PendingReview || plugin.Version != "1.0.0" {
		t.Fatalf("installed plugin: %+v", plugin)
	}
	if !reflect.DeepEqual(requested, []string{"acme/hello"}) {
		t.Fatalf("clone source: %v", requested)
	}
	if got, err := os.ReadFile(filepath.Join(managed, "index.js")); err != nil || strings.ReplaceAll(string(got), "\r\n", "\n") != "export const version = 1\n" {
		t.Fatalf("cloned entry: %q, %v", got, err)
	}
	if shallow, err := os.Stat(filepath.Join(managed, ".git", "shallow")); err != nil || shallow.IsDir() {
		t.Fatalf("clone is not shallow: %v", err)
	}
	if _, err := manager.InstallFromGitHub(context.Background(), "acme/hello", ""); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("second install: %v", err)
	}
	// The managed copy also conflicts with a local folder that declares the same id.
	if _, err := manager.AddLocal(writePlugin(t, validManifest, nil)); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("local duplicate of a GitHub plugin: %v", err)
	}

	second := commit(strings.Replace(validManifest, "1.0.0", "2.0.0", 1), "export const version = 2\n", "second")
	updated, err := manager.Update(context.Background(), "hello-world")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != "2.0.0" || updated.Commit != second || updated.Revision != plugin.Revision+1 || updated.Path != managed {
		t.Fatalf("updated plugin: %+v", updated)
	}
	if got, _ := os.ReadFile(filepath.Join(managed, "index.js")); strings.ReplaceAll(string(got), "\r\n", "\n") != "export const version = 2\n" {
		t.Fatalf("updated entry: %q", got)
	}

	// A release that breaks the manifest must leave the installed copy in place.
	commit(`{"id":"hello-world","name":"Hello","entry":"../escape.js"}`, "export const version = 3\n", "broken")
	if _, err := manager.Update(context.Background(), "hello-world"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("update to a broken manifest: %v", err)
	}
	commit(`{"id":"renamed","name":"Hello"}`, "export const version = 4\n", "renamed")
	if _, err := manager.Update(context.Background(), "hello-world"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("update to a different id: %v", err)
	}
	kept, err := manager.Get("hello-world")
	if err != nil || kept.Version != "2.0.0" || kept.Commit != second || kept.Error != "" {
		t.Fatalf("plugin after failed updates: %+v, %v", kept, err)
	}
	if got, _ := os.ReadFile(filepath.Join(managed, "index.js")); strings.ReplaceAll(string(got), "\r\n", "\n") != "export const version = 2\n" {
		t.Fatalf("failed update replaced the installed entry: %q", got)
	}

	// Remove deletes the managed directory and nothing beside it.
	sibling := filepath.Join(manager.pluginsDir(), "unrelated")
	if err := os.MkdirAll(sibling, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sibling, "keep.txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Remove("hello-world"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(managed); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("managed directory still exists: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(sibling, "keep.txt")); err != nil || string(got) != "keep" {
		t.Fatalf("Remove touched a sibling directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, ManifestName)); err != nil {
		t.Fatalf("source repository was touched: %v", err)
	}

	// A tag pins the install to that release.
	tagged, err := manager.InstallFromGitHub(context.Background(), "acme/hello", "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if tagged.Ref != "v1.0.0" || tagged.Version != "1.0.0" || tagged.Commit != first {
		t.Fatalf("tagged install: %+v", tagged)
	}
	if again, err := manager.Update(context.Background(), "hello-world"); err != nil || again.Commit != first || again.Version != "1.0.0" {
		t.Fatalf("update of a tagged install: %+v, %v", again, err)
	}
	if err := manager.Remove("hello-world"); err != nil {
		t.Fatal(err)
	}

	// Failed fetches leave no staging directories or registrations behind.
	if _, err := manager.InstallFromGitHub(context.Background(), "acme/hello", "no-such-branch"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("missing branch: %v", err)
	}
	if _, err := manager.InstallFromGitHub(context.Background(), "acme/hello", "--upload-pack=touch x"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("option injection through ref: %v", err)
	}
	commit(`{"id":"Not A Slug","name":"Hello"}`, "export const version = 5\n", "invalid id")
	if _, err := manager.InstallFromGitHub(context.Background(), "acme/hello", ""); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("install of a repository with a broken manifest: %v", err)
	}
	entries, err := os.ReadDir(manager.pluginsDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !reflect.DeepEqual(names, []string{"unrelated"}) {
		t.Fatalf("managed folder after failures: %v", names)
	}
	if listed, _ := manager.List(); len(listed) != 0 {
		t.Fatalf("registry after failures: %+v", listed)
	}
	var operations []string
	for _, event := range *events {
		operations = append(operations, event.Operation)
	}
	if got := strings.Join(operations, " "); got != "install update remove install update remove" {
		t.Fatalf("change events: %s", got)
	}
}

func TestRemoveRefusesUnmanagedGitHubPath(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	victim := writePlugin(t, validManifest, map[string]string{"index.js": "", "precious.txt": "keep"})
	// Forge a registry entry that claims a user folder is a managed clone.
	manager.loaded = true
	manager.records = []record{{Plugin: Plugin{ID: "hello-world", Source: SourceGitHub, Path: victim, Enabled: true}}}
	if err := manager.Remove("hello-world"); !errors.Is(err, model.ErrValidation) {
		t.Fatalf("remove of a forged path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(victim, "precious.txt")); err != nil {
		t.Fatalf("user folder was deleted: %v", err)
	}
	// The same forged entry is retained disabled with an error when read from disk (never silently dropped).
	if err := manager.save(); err != nil {
		t.Fatal(err)
	}
	if listed, err := withoutBundled(NewManager(manager.dir, nil)).List(); err != nil || len(listed) != 1 || listed[0].Enabled || listed[0].Error == "" {
		t.Fatalf("forged entry on reload: %+v, %v", listed, err)
	}

	// A managed plugins folder that is a symlink is never followed for removal.
	manager, _ = newManager(t)
	elsewhere := t.TempDir()
	target := filepath.Join(elsewhere, "hello-world")
	writeFiles(t, target, validManifest, map[string]string{"index.js": ""})
	if err := os.Symlink(elsewhere, manager.pluginsDir()); err != nil {
		t.Fatal(err)
	}
	manager.loaded = true
	manager.records = []record{{Plugin: Plugin{ID: "hello-world", Source: SourceGitHub,
		Path: filepath.Join(manager.pluginsDir(), "hello-world"), Enabled: true}}}
	if err := manager.Remove("hello-world"); !errors.Is(err, model.ErrUnavailable) {
		t.Fatalf("remove through a symlinked plugins folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ManifestName)); err != nil {
		t.Fatalf("directory behind the symlink was deleted: %v", err)
	}
}
