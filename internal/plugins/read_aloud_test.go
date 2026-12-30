package plugins

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"
)

// Read Aloud is a bundled plugin that is off until the user turns it on. It
// ships small text files only: the Kokoro model, its runtime and the voices
// are downloaded into the plugin's own data, never embedded in the binary.
func TestReadAloudIsBundledDisabledAndShipsNoModel(t *testing.T) {
	t.Parallel()
	const id = "read-aloud"
	if enabledByDefault[id] {
		t.Fatal("read-aloud must start disabled")
	}
	manifest, err := builtins().manifest(id)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "Read Aloud" || manifest.Icon != "Volume2" || manifest.Entry != "index.js" || manifest.APIVersion != 1 ||
		len(manifest.SettingsSchema) != 0 || len(manifest.HeadlessTools) != 0 {
		t.Fatalf("manifest: %+v", manifest)
	}
	want := []string{"editor:read", "editor:write", "network", "storage", "ui:chrome", "ui:css"}
	got := slices.Clone(manifest.Permissions)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("permissions: %v", got)
	}

	files := builtins().files(id)
	names := make([]string, 0, len(files))
	var total int64
	for _, file := range files {
		names = append(names, file.Path)
		total += file.Size
		ext := path.Ext(file.Path)
		if ext != ".js" && ext != ".json" && ext != ".css" {
			t.Errorf("%s: only JavaScript, JSON and CSS may be bundled", file.Path)
		}
		if file.Size > 64<<10 {
			t.Errorf("%s is %d bytes: models and runtimes are downloaded, not bundled", file.Path, file.Size)
		}
	}
	slices.Sort(names)
	if want := []string{"assets.js", ManifestName, "engine.js", "index.js", "kokoro.js", "player.js", "styles.css", "text.js", "worker.js"}; !slices.Equal(names, want) {
		t.Fatalf("files: %v", names)
	}
	if total > 256<<10 {
		t.Fatalf("the plugin is %d bytes", total)
	}
	// The downloads are pinned by checksum, and nothing starts an OS process.
	source, err := builtins().read(id, "kokoro.js")
	if err != nil || strings.Count(string(source), "sha256: '") < 4 || !strings.Contains(string(source), "Kokoro-82M-v1.0-ONNX/resolve/") {
		t.Fatalf("kokoro.js pins: %v", err)
	}

	manager := NewManager(t.TempDir(), nil)
	handler := manager.Middleware(http.NotFoundHandler())
	get := func(name string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, &http.Request{Method: http.MethodGet, URL: &url.URL{Path: AssetPrefix + id + "/" + name}, Header: http.Header{}})
		return recorder
	}
	if plugin, err := manager.Get(id); err != nil || plugin.Enabled || plugin.Source != SourceBundled || plugin.Error != "" {
		t.Fatalf("new registry: %+v, %v", plugin, err)
	}
	if response := get("worker.js"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled plugin served its worker: %d", response.Code)
	}
	if plugin, err := manager.SetEnabled(id, true); err != nil || !plugin.Enabled {
		t.Fatalf("enable: %+v, %v", plugin, err)
	}
	// The entry, the modules it imports and the worker script all load from the plugin's own route.
	for _, name := range []string{"index.js", "text.js", "kokoro.js", "assets.js", "engine.js", "player.js", "worker.js"} {
		response := get(name)
		if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/javascript; charset=utf-8" ||
			response.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v", name, response.Code, response.Header())
		}
	}
	if response := get("styles.css"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), ".read-aloud") {
		t.Fatalf("stylesheet: %d", response.Code)
	}
	if response := get("models/kokoro-82m-v1.0-q8.onnx"); response.Code != http.StatusNotFound {
		t.Fatalf("a model is served from the plugin folder: %d", response.Code)
	}
}
