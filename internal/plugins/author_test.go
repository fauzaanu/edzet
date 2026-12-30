package plugins

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"edzet/internal/model"
)

var starterPlugins = []string{"academic-research", "browser", "callouts", "data-notebook", "design-studio", "dhivehi-thaana", "editorial-theme", "html-design", "moodboard-designer", "openrouter", "openrouter-voice", "plugin-builder", "read-aloud", "reading-stats", "recorder", "slide-design", "toc-generator", "whisper-voice", "workspace-organizer", "writing-assistant", "writing-styles"}

func TestHTMLDesignPluginStartsEnabledAndToggles(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !(*Manager)(nil).HTMLDesignEnabled() {
		t.Fatal("a missing registry must keep HTML Design on")
	}
	// A new data directory starts with HTML Design on.
	manager := NewManager(dir, nil)
	if plugin, err := manager.Get(HTMLDesign); err != nil || !plugin.Enabled || plugin.Source != SourceBundled || plugin.Name != "HTML Design" {
		t.Fatalf("new registry: %+v, %v", plugin, err)
	}
	if !manager.HTMLDesignEnabled() {
		t.Fatal("HTMLDesignEnabled on a new registry")
	}
	// An existing registry written before the plugin existed gains it enabled.
	existing, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.WriteFile(filepath.Join(existing, registryName), []byte(`{"version":1,"plugins":[{"plugin":{"id":"reading-stats","source":"bundled","enabled":true,"revision":2}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	upgraded := NewManager(existing, nil)
	if !upgraded.HTMLDesignEnabled() || !upgraded.IsEnabled("reading-stats") || upgraded.IsEnabled("callouts") {
		t.Fatal("existing registry did not gain HTML Design enabled")
	}
	// Turning it off persists, and turning it on again restores it.
	if _, err := upgraded.SetEnabled(HTMLDesign, false); err != nil || upgraded.HTMLDesignEnabled() {
		t.Fatalf("disable: %v", err)
	}
	if NewManager(existing, nil).HTMLDesignEnabled() {
		t.Fatal("disabled HTML Design came back on after a restart")
	}
	if _, err := upgraded.SetEnabled(HTMLDesign, true); err != nil || !NewManager(existing, nil).HTMLDesignEnabled() {
		t.Fatalf("enable: %v", err)
	}
	wantCode(t, upgraded.Remove(HTMLDesign), model.ErrValidation)
}

func TestBrowserPluginStartsEnabledAndToggles(t *testing.T) {
	t.Parallel()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !(*Manager)(nil).BrowserEnabled() {
		t.Fatal("a missing registry must keep Browser on")
	}
	manager := NewManager(dir, nil)
	if plugin, err := manager.Get(Browser); err != nil || !plugin.Enabled || plugin.Source != SourceBundled || plugin.Name != "Browser" {
		t.Fatalf("new registry: %+v, %v", plugin, err)
	}
	if !manager.BrowserEnabled() {
		t.Fatal("BrowserEnabled on a new registry")
	}
	existing, _ := filepath.EvalSymlinks(t.TempDir())
	if err := os.WriteFile(filepath.Join(existing, registryName), []byte(`{"version":1,"plugins":[{"plugin":{"id":"reading-stats","source":"bundled","enabled":true,"revision":2}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	upgraded := NewManager(existing, nil)
	if !upgraded.BrowserEnabled() {
		t.Fatal("existing registry did not gain Browser enabled")
	}
	if _, err := upgraded.SetEnabled(Browser, false); err != nil || upgraded.BrowserEnabled() {
		t.Fatalf("disable: %v", err)
	}
	if NewManager(existing, nil).BrowserEnabled() {
		t.Fatal("disabled Browser came back on after a restart")
	}
	if _, err := upgraded.SetEnabled(Browser, true); err != nil || !NewManager(existing, nil).BrowserEnabled() {
		t.Fatalf("enable: %v", err)
	}
	wantCode(t, upgraded.Remove(Browser), model.ErrValidation)
}

func TestBundledPluginsStartDisabledAndCannotBeChanged(t *testing.T) {
	t.Parallel()
	if got := builtins().list(); !reflect.DeepEqual(got, starterPlugins) {
		t.Fatalf("built-in plugins: %v", got)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var events []ChangedEvent
	manager := NewManager(dir, func(event ChangedEvent) { events = append(events, event) })
	listed, err := manager.List()
	if err != nil || len(listed) != len(starterPlugins) {
		t.Fatalf("listed: %+v, %v", listed, err)
	}
	for i, plugin := range listed {
		if plugin.ID != starterPlugins[i] || plugin.Source != SourceBundled || plugin.Enabled != enabledByDefault[plugin.ID] || plugin.Path != "" ||
			plugin.Error != "" || plugin.Name == "" || plugin.Version == "" {
			t.Errorf("built-in plugin %d: %+v", i, plugin)
		}
	}
	// Listing alone writes nothing into the data directory.
	if _, err := os.Stat(filepath.Join(dir, registryName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("listing wrote a registry: %v", err)
	}

	// Enabling persists, survives a restart and serves the embedded files.
	if plugin, err := manager.SetEnabled("reading-stats", true); err != nil || !plugin.Enabled {
		t.Fatalf("enable: %+v, %v", plugin, err)
	}
	reopened := NewManager(dir, nil)
	if plugin, err := reopened.Get("reading-stats"); err != nil || !plugin.Enabled || plugin.Source != SourceBundled {
		t.Fatalf("after restart: %+v, %v", plugin, err)
	}
	handler := reopened.Middleware(http.NotFoundHandler())
	get := func(path string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, &http.Request{Method: http.MethodGet, URL: &url.URL{Path: AssetPrefix + path}, Header: http.Header{}})
		return recorder
	}
	if response := get("reading-stats/index.js"); response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "text/javascript; charset=utf-8" || !strings.Contains(response.Body.String(), "activate") {
		t.Fatalf("bundled entry: %d %v", response.Code, response.Header())
	}
	for _, path := range []string{"reading-stats/../callouts/index.js", "reading-stats/missing.js", "reading-stats/" + ManifestName + "x", "callouts/index.js"} {
		if response := get(path); response.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", path, response.Code)
		}
	}

	// Built-in plugins are read-only examples: readable, but never written or removed.
	detail, err := reopened.Inspect("reading-stats")
	if err != nil || detail.Editable || len(detail.Files) < 2 {
		t.Fatalf("inspect: %+v, %v", detail, err)
	}
	if source, err := reopened.ReadFile("reading-stats", "index.js"); err != nil || !strings.Contains(source, "registerTool") {
		t.Fatalf("read bundled entry: %v", err)
	}
	wantCode(t, ignore(reopened.ReadFile("reading-stats", "../callouts/index.js")), model.ErrValidation)
	wantCode(t, ignore(reopened.ReadFile("reading-stats", "missing.js")), model.ErrNotFound)
	wantCode(t, ignore(reopened.WriteFile("reading-stats", "index.js", "export function activate() {}")), model.ErrValidation)
	wantCode(t, reopened.Remove("reading-stats"), model.ErrValidation)
	if plugin, err := reopened.Update(context.Background(), "reading-stats"); err != nil || plugin.Revision != 3 {
		t.Fatalf("reload of a built-in plugin: %+v, %v", plugin, err)
	}
	if plugin, err := reopened.SetEnabled("reading-stats", false); err != nil || plugin.Enabled {
		t.Fatalf("disable: %+v, %v", plugin, err)
	}
	if response := get("reading-stats/index.js"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled built-in plugin served: %d", response.Code)
	}

	// A plugin the user already linked under a built-in id keeps that id.
	dir, _ = filepath.EvalSymlinks(t.TempDir())
	linked := writePlugin(t, `{"id":"callouts","name":"My Callouts"}`, nil)
	first := withoutBundled(NewManager(dir, nil))
	if _, err := first.AddLocal(linked); err != nil {
		t.Fatal(err)
	}
	plugin, err := NewManager(dir, nil).Get("callouts")
	if err != nil || plugin.Source != SourceLocal || plugin.Name != "My Callouts" {
		t.Fatalf("user plugin replaced by a built-in one: %+v, %v", plugin, err)
	}
	if listed, _ := NewManager(dir, nil).List(); len(listed) != len(starterPlugins) {
		t.Fatalf("plugins with a shadowed built-in: %+v", listed)
	}
}

func ignore[T any](_ T, err error) error { return err }

const authoredEntry = "export function activate(api) { api.ui.notify('hi') }\n"

func TestCreatedPluginsStayInsideTheManagedFolder(t *testing.T) {
	t.Parallel()
	manager, events := newManager(t)
	plugin, err := manager.Create(CreateInput{ID: "word-goal", Name: "  Word Goal ", Description: "Tracks a goal",
		Author: "AI chat", EntryCode: authoredEntry, StylesCSS: ".goal { color: var(--accent) }", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(manager.pluginsDir(), "word-goal")
	if plugin.Source != SourceCustom || plugin.Path != folder || plugin.Enabled || !plugin.PendingReview || plugin.Name != "Word Goal" ||
		plugin.Version != "1.0.0" || plugin.Revision != 1 || !reflect.DeepEqual(plugin.Styles, []string{"styles.css"}) {
		t.Fatalf("created plugin: %+v", plugin)
	}
	if manifest, err := ReadManifest(folder); err != nil || manifest.ID != "word-goal" || manifest.Author != "AI chat" {
		t.Fatalf("written manifest: %+v, %v", manifest, err)
	}
	if info, err := os.Stat(folder); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0700) {
		t.Fatalf("plugin folder permissions: %v, %v", info, err)
	}
	detail, err := manager.Inspect("word-goal")
	if err != nil || !detail.Editable {
		t.Fatalf("inspect: %+v, %v", detail, err)
	}
	var names []string
	for _, file := range detail.Files {
		names = append(names, file.Path)
	}
	if !reflect.DeepEqual(names, []string{ManifestName, "index.js", "styles.css"}) {
		t.Fatalf("files: %v", names)
	}

	// Active duplicates are refused, untracked leftover folders are safely replaced,
	// and invalid input writes nothing.
	wantCode(t, ignore(manager.Create(CreateInput{ID: "word-goal", Name: "Again", EntryCode: authoredEntry})), model.ErrConflict)
	if err := os.Mkdir(filepath.Join(manager.pluginsDir(), "leftover"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Create(CreateInput{ID: "leftover", Name: "Leftover", EntryCode: authoredEntry}); err != nil {
		t.Fatalf("leftover folder should be safely replaced: %v", err)
	}
	for name, input := range map[string]CreateInput{
		"traversal id": {ID: "../escape", Name: "x", EntryCode: authoredEntry},
		"uppercase id": {ID: "Escape", Name: "x", EntryCode: authoredEntry},
		"missing name": {ID: "nameless", EntryCode: authoredEntry},
		"empty code":   {ID: "empty", Name: "x", EntryCode: "  "},
		"binary code":  {ID: "binary", Name: "x", EntryCode: "a\x00b"},
		"huge styles":  {ID: "huge", Name: "x", EntryCode: authoredEntry, StylesCSS: strings.Repeat("a", maxAuthoredBytes+1)},
	} {
		wantCode(t, ignore(manager.Create(input)), model.ErrValidation)
		if _, err := os.Lstat(filepath.Join(manager.pluginsDir(), input.ID)); err == nil && input.ID != "" {
			t.Errorf("%s: a folder was left behind", name)
		}
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(manager.pluginsDir()), "escape")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a plugin was written outside the plugins folder: %v", err)
	}

	// Files are written in place, bump the revision and must stay plain source files.
	updated, err := manager.WriteFile("word-goal", "lib/goal.mjs", "export const goal = 500\n")
	if err != nil || updated.Revision != 2 {
		t.Fatalf("write new file: %+v, %v", updated, err)
	}
	if got, err := manager.ReadFile("word-goal", "lib/goal.mjs"); err != nil || got != "export const goal = 500\n" {
		t.Fatalf("read back: %q, %v", got, err)
	}
	for _, name := range []string{"../escape.js", "/etc/passwd.js", "lib/../../escape.js", "./index.js", ".env.js", "lib\\x.js",
		"index.html", "run.sh", "", "lib//x.js"} {
		wantCode(t, ignore(manager.WriteFile("word-goal", name, "x")), model.ErrValidation)
		wantCode(t, ignore(manager.ReadFile("word-goal", name)), model.ErrValidation)
	}
	wantCode(t, ignore(manager.WriteFile("word-goal", "big.js", strings.Repeat("a", maxAuthoredBytes+1))), model.ErrValidation)
	wantCode(t, ignore(manager.WriteFile("missing", "index.js", "x")), model.ErrNotFound)

	// Symlinks inside a plugin folder are never followed for reads or writes.
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.js")
	if err := os.WriteFile(secret, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(folder, "leak.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(folder, "linked")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, ignore(manager.ReadFile("word-goal", "leak.js")), model.ErrValidation)
	wantCode(t, ignore(manager.WriteFile("word-goal", "leak.js", "overwrite")), model.ErrValidation)
	wantCode(t, ignore(manager.WriteFile("word-goal", "linked/new.js", "planted")), model.ErrValidation)
	if got, _ := os.ReadFile(secret); string(got) != "secret" {
		t.Fatalf("a write followed a symlink: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(outside, "new.js")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a write followed a directory symlink: %v", err)
	}

	// A manifest edit must keep the id and name existing files.
	wantCode(t, ignore(manager.WriteFile("word-goal", ManifestName, `{"id":"other","name":"x"}`)), model.ErrValidation)
	wantCode(t, ignore(manager.WriteFile("word-goal", ManifestName, `{"id":"word-goal","name":"x","entry":"missing.js"}`)), model.ErrValidation)
	renamed, err := manager.WriteFile("word-goal", ManifestName, `{"id":"word-goal","name":"Daily Goal","version":"1.1.0","entry":"lib/goal.mjs"}`)
	if err != nil || renamed.Name != "Daily Goal" || renamed.Version != "1.1.0" || renamed.Entry != "lib/goal.mjs" || renamed.Revision != 3 {
		t.Fatalf("manifest edit: %+v, %v", renamed, err)
	}

	// A linked local folder is never read or written through Edzet.
	if _, err := manager.AddLocal(writePlugin(t, validManifest, nil)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, ignore(manager.ReadFile("hello-world", "index.js")), model.ErrValidation)
	wantCode(t, ignore(manager.WriteFile("hello-world", "index.js", "x")), model.ErrValidation)
	if detail, err := manager.Inspect("hello-world"); err != nil || detail.Editable || len(detail.Files) != 0 {
		t.Fatalf("inspect local: %+v, %v", detail, err)
	}

	// Reload bumps one plugin or asks for every plugin to reload.
	if err := manager.Reload("word-goal"); err != nil {
		t.Fatal(err)
	}
	if plugin, _ := manager.Get("word-goal"); plugin.Revision != 4 {
		t.Fatalf("revision after reload: %d", plugin.Revision)
	}
	if err := manager.Reload(""); err != nil {
		t.Fatal(err)
	}
	wantCode(t, manager.Reload("missing"), model.ErrNotFound)

	// Removing a custom plugin deletes its managed folder only.
	if err := manager.Remove("word-goal"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("custom plugin folder remains: %v", err)
	}
	if got, _ := os.ReadFile(secret); string(got) != "secret" {
		t.Fatalf("remove followed a symlink: %q", got)
	}
	var operations []string
	for _, event := range *events {
		operations = append(operations, event.Operation+":"+event.PluginID)
	}
	want := "create:word-goal create:leftover update:word-goal update:word-goal add:hello-world reload:word-goal reload: remove:word-goal"
	if got := strings.Join(operations, " "); got != want {
		t.Fatalf("change events: %s", got)
	}
}

func TestAuthoringRefusesASymlinkedPluginFolder(t *testing.T) {
	t.Parallel()
	manager, _ := newManager(t)
	if _, err := manager.Create(CreateInput{ID: "word-goal", Name: "Word Goal", EntryCode: authoredEntry}); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(manager.pluginsDir(), "word-goal")
	elsewhere := writePlugin(t, `{"id":"word-goal","name":"Elsewhere"}`, nil)
	if err := os.Rename(folder, folder+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, folder); err != nil {
		t.Fatal(err)
	}
	wantCode(t, ignore(manager.WriteFile("word-goal", "index.js", "planted")), model.ErrUnavailable)
	wantCode(t, ignore(manager.ReadFile("word-goal", "index.js")), model.ErrUnavailable)
	if got, _ := os.ReadFile(filepath.Join(elsewhere, "index.js")); string(got) == "planted" {
		t.Fatal("a write followed a symlinked plugin folder")
	}
}
