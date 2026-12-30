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

func TestRecorderPluginIsBundledDisabledByDefaultAndToggles(t *testing.T) {
	t.Parallel()
	if enabledByDefault[Recorder] {
		t.Fatal("recorder must start disabled by default")
	}
	manifest, err := builtins().manifest(Recorder)
	if err != nil {
		t.Fatalf("read bundled recorder manifest: %v", err)
	}
	if manifest.ID != Recorder || manifest.Name != "Screen Recorder" || manifest.Icon != "Video" ||
		manifest.Entry != "index.js" || manifest.APIVersion != 1 || manifest.Kind != "extension" ||
		len(manifest.SettingsSchema) != 0 || len(manifest.HeadlessTools) != 0 {
		t.Fatalf("unexpected recorder manifest: %+v", manifest)
	}
	wantPerms := []string{"ui:chrome", "ui:css"}
	gotPerms := slices.Clone(manifest.Permissions)
	slices.Sort(gotPerms)
	if !slices.Equal(gotPerms, wantPerms) {
		t.Fatalf("permissions = %v, want %v", gotPerms, wantPerms)
	}

	files := builtins().files(Recorder)
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Path)
		ext := path.Ext(file.Path)
		if ext != ".js" && ext != ".json" && ext != ".css" {
			t.Errorf("%s: only JavaScript, JSON and CSS may be bundled", file.Path)
		}
		if file.Size > 64<<10 {
			t.Errorf("%s is %d bytes: bundled recorder assets must stay <= 64 KiB", file.Path, file.Size)
		}
	}
	slices.Sort(names)
	if want := []string{ManifestName, "index.js", "styles.css"}; !slices.Equal(names, want) {
		t.Fatalf("bundled files = %v, want %v", names, want)
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if (*Manager)(nil).RecorderEnabled() {
		t.Fatal("a nil manager must keep Recorder off by default")
	}

	manager := NewManager(dir, nil)
	handler := manager.Middleware(http.NotFoundHandler())
	get := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, &http.Request{
			Method: http.MethodGet,
			URL:    &url.URL{Path: AssetPrefix + Recorder + "/" + name},
			Header: http.Header{},
		})
		return rec
	}

	plugin, err := manager.Get(Recorder)
	if err != nil {
		t.Fatalf("get recorder: %v", err)
	}
	if plugin.Source != SourceBundled || plugin.Error != "" {
		t.Fatalf("expected clean bundled plugin, got %+v", plugin)
	}
	if plugin.Enabled || manager.RecorderEnabled() {
		t.Fatal("expected recorder plugin to start disabled by default")
	}
	if resp := get("index.js"); resp.Code != http.StatusNotFound {
		t.Fatalf("disabled recorder plugin served index.js: %d", resp.Code)
	}

	// Enable and verify asset serving + persistence across restart.
	if _, err := manager.SetEnabled(Recorder, true); err != nil {
		t.Fatalf("enable recorder: %v", err)
	}
	if !manager.RecorderEnabled() {
		t.Fatal("expected RecorderEnabled() == true after enabling")
	}
	if !NewManager(dir, nil).RecorderEnabled() {
		t.Fatal("expected enabled recorder to persist after restart")
	}
	for _, name := range []string{"index.js", "styles.css"} {
		resp := get(name)
		if resp.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", name, resp.Code)
		}
		if resp.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing X-Content-Type-Options: nosniff (%v)", name, resp.Header())
		}
		if !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
			t.Errorf("%s: missing Cache-Control: no-store (%v)", name, resp.Header())
		}
	}

	// Disable and verify persistence across restart + 404 on assets again.
	if _, err := manager.SetEnabled(Recorder, false); err != nil {
		t.Fatalf("disable recorder: %v", err)
	}
	if manager.RecorderEnabled() {
		t.Fatal("expected RecorderEnabled() == false after disabling")
	}
	if NewManager(dir, nil).RecorderEnabled() {
		t.Fatal("expected disabled recorder to stay off after restart")
	}
	if resp := get("index.js"); resp.Code != http.StatusNotFound {
		t.Fatalf("re-disabled recorder plugin served index.js: %d", resp.Code)
	}

	// Bundled plugins cannot be removed.
	wantCode(t, manager.Remove(Recorder), model.ErrValidation)
}
