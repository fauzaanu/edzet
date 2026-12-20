package plugins

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

var skillPluginIDs = []string{HTMLDesign, SlideDesign, "data-notebook", "design-studio", "dhivehi-thaana", "moodboard-designer", "plugin-builder", "workspace-organizer", "writing-assistant", "writing-styles"}

func TestBundledSkillsBelongToPlugins(t *testing.T) {
	var names []string
	for _, item := range BundledSkills() {
		names = append(names, item.Name)
	}
	want := []string{"data-notebook", "design-studio", "dhivehi-thaana", "document-designer", "moodboard-designer", "plugin-builder", "presentation-designer", "workspace-organizer", "writing-assistant", "writing-styles"}
	if !slices.Equal(names, want) {
		t.Fatalf("BundledSkills = %v", names)
	}
	if SkillOwner("document-designer") != HTMLDesign || SkillOwner("writing-assistant") != "writing-assistant" || SkillOwner("none") != "" {
		t.Fatal("wrong skill owner")
	}
	detail, err := NewManager(t.TempDir(), nil).Inspect(HTMLDesign)
	if err != nil || !slices.Equal(detail.Plugin.Skills, []string{"document-designer"}) {
		t.Fatalf("Inspect = %+v, %v", detail, err)
	}
	for _, file := range detail.Files {
		if skillAsset(file.Path) {
			t.Fatalf("skill file listed as plugin source: %s", file.Path)
		}
	}
}

func TestWritingStylesStartsEnabledInANewRegistry(t *testing.T) {
	if !NewManager(t.TempDir(), nil).IsEnabled("writing-styles") || SkillOwner("writing-styles") != "writing-styles" {
		t.Fatal("writing-styles must start enabled and own its skill")
	}
}

func TestExistingRegistryGainsSkillPlugins(t *testing.T) {
	dir := t.TempDir()
	// A registry from before the move that knows one of the plugins as off.
	data := `{"version":1,"plugins":[{"plugin":{"id":"writing-assistant","source":"bundled","enabled":false}}]}`
	if err := os.WriteFile(filepath.Join(dir, registryName), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(dir, nil)
	for _, id := range skillPluginIDs {
		if got, want := manager.IsEnabled(id), id != "writing-assistant"; got != want {
			t.Errorf("IsEnabled(%s) = %v, want %v", id, got, want)
		}
	}
}

func TestInstalledPluginSkills(t *testing.T) {
	folder, outside := t.TempDir(), t.TempDir()
	write := func(base, name, content string) {
		t.Helper()
		path := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(folder, ManifestName, `{"id":"shipper","name":"Shipper"}`)
	write(folder, "index.js", "export function activate() {}")
	write(folder, "skills/own/SKILL.md", "---\nname: own\ndescription: Own\n---\n")
	write(folder, "skills/own/assets/data.json", "{}")
	write(outside, "SKILL.md", "---\nname: escaped\ndescription: Escaped\n---\n")
	if err := os.Symlink(outside, filepath.Join(folder, "skills", "escaped")); err != nil {
		t.Skip("symlinks unavailable")
	}
	manager := NewManager(t.TempDir(), nil)
	plugin, err := manager.AddLocal(folder)
	if err != nil || !slices.Equal(plugin.Skills, []string{"own"}) {
		t.Fatalf("AddLocal = %+v, %v", plugin, err)
	}
	if got := manager.PluginSkills(); len(got) != 1 || got[0].Name != "own" || got[0].Plugin != "shipper" {
		t.Fatalf("PluginSkills = %+v", got)
	}

	handler := manager.Middleware(http.NotFoundHandler())
	status := func(path string) int {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, AssetPrefix+path, nil))
		return response.Code
	}
	if code := status("shipper/index.js"); code != http.StatusOK {
		t.Fatalf("index.js = %d", code)
	}
	for _, path := range []string{"shipper/skills/own/assets/data.json", "shipper/Skills/own/assets/data.json"} {
		if code := status(path); code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, code)
		}
	}

	if _, err := manager.SetEnabled("shipper", false); err != nil {
		t.Fatal(err)
	}
	if got := manager.PluginSkills(); len(got) != 0 {
		t.Fatalf("disabled plugin still ships skills: %+v", got)
	}

	// A linked skills folder is not followed.
	linked := t.TempDir()
	write(linked, ManifestName, `{"id":"linker","name":"Linker"}`)
	write(linked, "index.js", "export function activate() {}")
	if err := os.Symlink(filepath.Join(folder, "skills"), filepath.Join(linked, "skills")); err != nil {
		t.Fatal(err)
	}
	if plugin, err := manager.AddLocal(linked); err != nil || len(plugin.Skills) != 0 {
		t.Fatalf("symlinked skills folder = %+v, %v", plugin, err)
	}
}
