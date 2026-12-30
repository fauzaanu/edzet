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

// Whisper Voice is a bundled plugin that starts enabled by default and ships
// small text files only: ONNX Runtime Web, tokenizers and quantized Whisper
// models are downloaded on demand into the plugin's own global api.data with
// pinned SHA-256 verification and never embedded in the binary.
func TestWhisperVoiceIsBundledEnabledAndShipsNoModel(t *testing.T) {
	t.Parallel()
	const id = "whisper-voice"
	if !enabledByDefault[id] {
		t.Fatal("whisper-voice must start enabled by default")
	}
	manifest, err := builtins().manifest(id)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "Whisper Voice" || manifest.Icon != "Mic" || manifest.Entry != "index.js" || manifest.APIVersion != 1 ||
		len(manifest.SettingsSchema) != 0 || len(manifest.HeadlessTools) != 0 {
		t.Fatalf("manifest: %+v", manifest)
	}
	wantPerms := []string{"network", "storage", "ui:chrome", "ui:css", "voice:provider"}
	gotPerms := slices.Clone(manifest.Permissions)
	slices.Sort(gotPerms)
	if !slices.Equal(gotPerms, wantPerms) {
		t.Fatalf("permissions: %v", gotPerms)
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
	wantFiles := []string{
		"assets.js", ManifestName, "engine.js", "index.js", "mel.js",
		"models.js", "styles.css", "tokenizer.js", "whisper.js", "worker.js",
	}
	if !slices.Equal(names, wantFiles) {
		t.Fatalf("files: %v", names)
	}
	if total > 256<<10 {
		t.Fatalf("the plugin is %d bytes (cap 256 KiB)", total)
	}

	// All runtime, tokenizer and model downloads are pinned by commit SHA and SHA-256.
	modelsSrc, err := builtins().read(id, "models.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(modelsSrc)
	if strings.Count(src, "sha256: '") < 12 {
		t.Fatalf("expected at least 12 pinned sha256 entries in models.js, got %d", strings.Count(src, "sha256: '"))
	}
	for _, needle := range []string{
		"onnxruntime-web@1.31.1/dist/",
		"whisper-tiny/resolve/ff4177021cc41f7db950912b73ea4fdf7d01d8e7/",
		"whisper-tiny.en/resolve/794207fec2761281fe63a23a94b7e9f53a4efbc1/",
		"whisper-base/resolve/27a07b4b52b3a4c5886134bb4320e93e1a4bbc7c/",
		"whisper-small/resolve/36050c46d777d46dc4b5f43f6d90574fc38f8732/",
	} {
		if !strings.Contains(src, needle) {
			t.Errorf("models.js missing pinned upstream reference %q", needle)
		}
	}

	manager := NewManager(t.TempDir(), nil)
	handler := manager.Middleware(http.NotFoundHandler())
	get := func(name string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, &http.Request{
			Method: http.MethodGet,
			URL:    &url.URL{Path: AssetPrefix + id + "/" + name},
			Header: http.Header{},
		})
		return recorder
	}

	if plugin, err := manager.Get(id); err != nil || !plugin.Enabled || plugin.Source != SourceBundled || plugin.Error != "" {
		t.Fatalf("new registry: %+v, %v", plugin, err)
	}

	// All module files and the worker script load from the plugin's own route with nosniff + no-store.
	for _, name := range []string{"index.js", "models.js", "mel.js", "tokenizer.js", "whisper.js", "assets.js", "engine.js", "worker.js"} {
		response := get(name)
		if response.Code != http.StatusOK ||
			response.Header().Get("Content-Type") != "text/javascript; charset=utf-8" ||
			response.Header().Get("X-Content-Type-Options") != "nosniff" ||
			response.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: status=%d headers=%v", name, response.Code, response.Header())
		}
	}
	if response := get("styles.css"); response.Code != http.StatusOK ||
		response.Header().Get("X-Content-Type-Options") != "nosniff" ||
		response.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(response.Body.String(), ".whisper-voice") {
		t.Fatalf("stylesheet: status=%d headers=%v", response.Code, response.Header())
	}
	if response := get("models/whisper-tiny-encoder-q8.onnx"); response.Code != http.StatusNotFound {
		t.Fatalf("a model is served from the plugin folder: %d", response.Code)
	}

	// Disabling hides its assets including the worker immediately.
	if plugin, err := manager.SetEnabled(id, false); err != nil || plugin.Enabled {
		t.Fatalf("disable: %+v, %v", plugin, err)
	}
	if response := get("worker.js"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled plugin served its worker: %d", response.Code)
	}
}
