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

// OpenRouter Voice is a bundled cloud speech-to-text plugin that starts enabled
// by default and ships small JS/JSON/CSS files only, with its own isolated OS
// Keychain secret and global-only HTTPS base URL.
func TestOpenRouterVoiceIsBundledEnabledAndClean(t *testing.T) {
	t.Parallel()
	const id = "openrouter-voice"
	if !enabledByDefault[id] {
		t.Fatal("openrouter-voice must start enabled by default")
	}
	manifest, err := builtins().manifest(id)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "OpenRouter Voice" || manifest.Icon != "Mic" || manifest.Entry != "index.js" ||
		manifest.APIVersion != 1 || len(manifest.HeadlessTools) != 0 {
		t.Fatalf("manifest: %+v", manifest)
	}
	wantPerms := []string{"network", "storage", "ui:chrome", "ui:css", "voice:provider"}
	gotPerms := slices.Clone(manifest.Permissions)
	slices.Sort(gotPerms)
	if !slices.Equal(gotPerms, wantPerms) {
		t.Fatalf("permissions: %v", gotPerms)
	}
	if len(manifest.SettingsSchema) != 6 || manifest.SettingsSchema[0].Key != "apiKey" || manifest.SettingsSchema[0].Type != "secret" {
		t.Fatalf("settingsSchema: %+v", manifest.SettingsSchema)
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
			t.Errorf("%s is %d bytes (cap 64 KiB)", file.Path, file.Size)
		}
	}
	slices.Sort(names)
	wantFiles := []string{
		"client.js", ManifestName, "index.js", "prompts.js", "settings.js", "styles.css",
	}
	if !slices.Equal(names, wantFiles) {
		t.Fatalf("files: %v", names)
	}
	if total > 256<<10 {
		t.Fatalf("the plugin is %d bytes (cap 256 KiB)", total)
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

	for _, name := range []string{"index.js", "client.js", "prompts.js", "settings.js"} {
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
		!strings.Contains(response.Body.String(), ".or-voice-settings") {
		t.Fatalf("stylesheet: status=%d headers=%v", response.Code, response.Header())
	}

	// Disabling hides its assets immediately.
	if plugin, err := manager.SetEnabled(id, false); err != nil || plugin.Enabled {
		t.Fatalf("disable: %+v, %v", plugin, err)
	}
	if response := get("index.js"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled plugin served its entry: %d", response.Code)
	}
}
