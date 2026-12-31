package plugins

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestDhivehiPluginIsBundledDisabledByDefaultAndToggles(t *testing.T) {
	t.Parallel()
	if enabledByDefault[Dhivehi] {
		t.Fatal("dhivehi-thaana must start disabled by default")
	}
	if enabledByDefault["writing-styles"] {
		t.Fatal("writing-styles must start disabled by default")
	}
	manifest, err := builtins().manifest(Dhivehi)
	if err != nil {
		t.Fatalf("read bundled dhivehi-thaana manifest: %v", err)
	}
	if manifest.ID != Dhivehi || manifest.Name != "Dhivehi & Thaana" || manifest.Icon != "Languages" ||
		manifest.Entry != "index.js" || manifest.APIVersion != 1 || manifest.Kind != "extension" ||
		len(manifest.SettingsSchema) != 0 || len(manifest.HeadlessTools) != 0 {
		t.Fatalf("unexpected dhivehi-thaana manifest: %+v", manifest)
	}
	if !slices.Equal(manifest.Permissions, []string{"ui:chrome"}) {
		t.Fatalf("permissions = %v, want [ui:chrome]", manifest.Permissions)
	}

	files := builtins().files(Dhivehi)
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Path)
		ext := path.Ext(file.Path)
		if ext != ".js" && ext != ".json" {
			t.Errorf("%s: unexpected bundled asset extension", file.Path)
		}
		if file.Size > 64<<10 {
			t.Errorf("%s is %d bytes: bundled dhivehi assets must stay <= 64 KiB", file.Path, file.Size)
		}
	}
	slices.Sort(names)
	if want := []string{ManifestName, "index.js"}; !slices.Equal(names, want) {
		t.Fatalf("bundled files = %v, want %v", names, want)
	}

	entryBytes, err := builtins().read(Dhivehi, "index.js")
	if err != nil {
		t.Fatalf("read bundled index.js: %v", err)
	}
	entrySource := string(entryBytes)
	for _, want := range []string{"id: 'dictionary'", "'Dhivehi Dictionary'", "defaultSide: 'right'", "Open Dhivehi Dictionary", "export function deactivate()"} {
		if !strings.Contains(entrySource, want) {
			t.Errorf("dhivehi-thaana index.js missing %q", want)
		}
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if (*Manager)(nil).DhivehiEnabled() {
		t.Fatal("a nil manager must keep Dhivehi off by default")
	}
	if (*Manager)(nil).IsEnabled("writing-styles") {
		t.Fatal("a nil manager must keep writing-styles off by default")
	}

	manager := NewManager(dir, nil)
	handler := manager.Middleware(http.NotFoundHandler())
	get := func(id, name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, &http.Request{
			Method: http.MethodGet,
			URL:    &url.URL{Path: AssetPrefix + id + "/" + name},
			Header: http.Header{},
		})
		return rec
	}

	plugin, err := manager.Get(Dhivehi)
	if err != nil {
		t.Fatalf("get dhivehi-thaana: %v", err)
	}
	if plugin.Source != SourceBundled || plugin.Error != "" {
		t.Fatalf("expected clean bundled plugin, got %+v", plugin)
	}
	if plugin.Enabled || manager.DhivehiEnabled() || manager.IsEnabled(Dhivehi) {
		t.Fatal("expected dhivehi-thaana plugin to start disabled by default")
	}
	if !slices.Equal(plugin.Skills, []string{"dhivehi-thaana"}) {
		t.Fatalf("expected dhivehi-thaana skill, got %v", plugin.Skills)
	}
	if resp := get(Dhivehi, "index.js"); resp.Code != http.StatusNotFound {
		t.Fatalf("disabled dhivehi-thaana plugin served index.js: %d", resp.Code)
	}

	// Enable and verify asset serving + persistence across restart.
	if _, err := manager.SetEnabled(Dhivehi, true); err != nil {
		t.Fatalf("enable dhivehi-thaana: %v", err)
	}
	if !manager.DhivehiEnabled() {
		t.Fatal("expected DhivehiEnabled() == true after enabling")
	}
	if !NewManager(dir, nil).DhivehiEnabled() {
		t.Fatal("expected enabled dhivehi-thaana to persist after restart")
	}
	resp := get(Dhivehi, "index.js")
	if resp.Code != http.StatusOK {
		t.Fatalf("index.js: status = %d, want 200", resp.Code)
	}
	if resp.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("index.js: missing X-Content-Type-Options: nosniff (%v)", resp.Header())
	}
	if !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
		t.Errorf("index.js: missing Cache-Control: no-store (%v)", resp.Header())
	}

	// Disable and verify persistence across restart + 404 on assets again.
	if _, err := manager.SetEnabled(Dhivehi, false); err != nil {
		t.Fatalf("disable dhivehi-thaana: %v", err)
	}
	if manager.DhivehiEnabled() {
		t.Fatal("expected DhivehiEnabled() == false after disabling")
	}
	if NewManager(dir, nil).DhivehiEnabled() {
		t.Fatal("expected disabled dhivehi-thaana to stay off after restart")
	}
	if resp := get(Dhivehi, "index.js"); resp.Code != http.StatusNotFound {
		t.Fatalf("re-disabled dhivehi-thaana plugin served index.js: %d", resp.Code)
	}

	// Writing styles also starts disabled and toggles cleanly.
	ws, err := manager.Get("writing-styles")
	if err != nil || ws.Enabled || ws.Source != SourceBundled || !slices.Equal(ws.Skills, []string{"writing-styles"}) {
		t.Fatalf("unexpected writing-styles plugin: %+v, %v", ws, err)
	}
	if _, err := manager.SetEnabled("writing-styles", true); err != nil {
		t.Fatalf("enable writing-styles: %v", err)
	}
	if !NewManager(dir, nil).IsEnabled("writing-styles") {
		t.Fatal("expected enabled writing-styles to persist after restart")
	}
	if _, err := manager.SetEnabled("writing-styles", false); err != nil {
		t.Fatalf("disable writing-styles: %v", err)
	}
	if NewManager(dir, nil).IsEnabled("writing-styles") {
		t.Fatal("expected disabled writing-styles to stay off after restart")
	}

	// Bundled plugins cannot be removed.
	wantCode(t, manager.Remove(Dhivehi), model.ErrValidation)
	wantCode(t, manager.Remove("writing-styles"), model.ErrValidation)
}
