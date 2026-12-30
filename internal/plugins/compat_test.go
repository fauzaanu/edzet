package plugins

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// A plugin installed before the rename keeps its manifest name, stays enabled
// in the existing registry and is still served on the earlier route.
func TestEarlierPluginStillLoads(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	dir := filepath.Join(t.TempDir(), "old-plugin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"fusedocs-plugin.json": `{"id":"old-plugin","name":"Old Plugin","version":"1.0.0"}`,
		"index.js":             "export function activate() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := NewManager(data, nil).AddLocal(dir); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(data, nil)
	installed, err := manager.List()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, plugin := range installed {
		found = found || plugin.ID == "old-plugin" && plugin.Name == "Old Plugin" && plugin.Enabled && plugin.Error == ""
	}
	if !found {
		t.Fatalf("earlier plugin did not load: %+v", installed)
	}
	handler := manager.Middleware(http.NotFoundHandler())
	for _, prefix := range []string{AssetPrefix, "/fusedocs-plugins/"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, prefix+"old-plugin/index.js", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s = %d", prefix, response.Code)
		}
	}
}
