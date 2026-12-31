package plugins

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

var skillPluginIDs = []string{HTMLDesign, SlideDesign, "academic-research", "design-studio", "dhivehi-thaana", "moodboard-designer", "plugin-builder", "workspace-organizer", "writing-assistant", "writing-styles"}

func TestBundledSkillsBelongToPlugins(t *testing.T) {
	t.Parallel()
	var names []string
	for _, item := range BundledSkills() {
		names = append(names, item.Name)
	}
	want := []string{"academic-research", "data-notebook", "design-studio", "dhivehi-thaana", "document-designer", "moodboard-designer", "plugin-builder", "presentation-designer", "workspace-organizer", "writing-assistant", "writing-styles"}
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

func TestDhivehiAndWritingStylesStartDisabledInANewRegistry(t *testing.T) {
	t.Parallel()
	manager := NewManager(t.TempDir(), nil)
	if manager.IsEnabled(Dhivehi) || manager.DhivehiEnabled() || SkillOwner("dhivehi-thaana") != Dhivehi {
		t.Fatal("dhivehi-thaana must start disabled and own its skill")
	}
	if manager.IsEnabled("writing-styles") || SkillOwner("writing-styles") != "writing-styles" {
		t.Fatal("writing-styles must start disabled and own its skill")
	}
}

func TestExistingRegistryGainsSkillPlugins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A registry from before the move that knows one of the plugins as off.
	data := `{"version":1,"plugins":[{"plugin":{"id":"writing-assistant","source":"bundled","enabled":false}}]}`
	if err := os.WriteFile(filepath.Join(dir, registryName), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(dir, nil)
	for _, id := range skillPluginIDs {
		want := enabledByDefault[id] && id != "writing-assistant"
		if got := manager.IsEnabled(id); got != want {
			t.Errorf("IsEnabled(%s) = %v, want %v", id, got, want)
		}
	}
}

func TestInstalledPluginSkills(t *testing.T) {
	t.Parallel()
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

func TestVaultPluginLifecycleAndSkills(t *testing.T) {
	t.Parallel()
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

	dataDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	vault, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	manager := NewManager(dataDir, nil)
	manager.SetActiveVault(vault)

	// Add a vault-scoped plugin AFTER SetActiveVault — Reload("") and List() must discover it.
	vpDir := filepath.Join(vault, vaultConfigDir, vaultPluginsDir, "vault-skill-pack")
	write(vpDir, ManifestName, `{"id":"vault-skill-pack","name":"Vault Pack","version":"1.0.0"}`)
	write(vpDir, "index.js", "export function activate() {}")
	write(vpDir, "skills/vault-guide/SKILL.md", "---\nname: vault-guide\ndescription: Vault guide\n---\n")

	if err := manager.Reload(""); err != nil {
		t.Fatalf("Reload(\"\"): %v", err)
	}
	list, err := manager.List()
	if err != nil {
		t.Fatal(err)
	}
	var found *Plugin
	for i := range list {
		if list[i].ID == "vault-skill-pack" {
			found = &list[i]
			break
		}
	}
	if found == nil || found.VaultScope != ScopeVault {
		t.Fatalf("vault plugin not discovered after Reload(\"\"): %+v", found)
	}

	// Vault plugins start disabled, so their skills are hidden until enabled.
	if got := manager.PluginSkills(); slices.ContainsFunc(got, func(s PluginSkill) bool { return s.Name == "vault-guide" }) {
		t.Fatalf("disabled vault plugin exposed skill: %+v", got)
	}

	// Enable the vault plugin: PluginSkills must now include its skill.
	if _, err := manager.SetEnabled("vault-skill-pack", true); err != nil {
		t.Fatalf("SetEnabled vault plugin: %v", err)
	}
	if got := manager.PluginSkills(); !slices.ContainsFunc(got, func(s PluginSkill) bool {
		return s.Name == "vault-guide" && s.Plugin == "vault-skill-pack"
	}) {
		t.Fatalf("enabled vault plugin skill missing: %+v", got)
	}

	// Reload(id) and Update(ctx, id) must succeed on vault-scoped plugins and re-read manifest.
	before, err := manager.Get("vault-skill-pack")
	if err != nil {
		t.Fatal(err)
	}
	write(vpDir, ManifestName, `{"id":"vault-skill-pack","name":"Vault Pack Updated","version":"1.1.0"}`)
	if err := manager.Reload("vault-skill-pack"); err != nil {
		t.Fatalf("Reload(vault-skill-pack): %v", err)
	}
	afterReload, err := manager.Get("vault-skill-pack")
	if err != nil || afterReload.Revision <= before.Revision || afterReload.Version != "1.1.0" {
		t.Fatalf("after Reload(id): %+v (err=%v)", afterReload, err)
	}
	write(vpDir, ManifestName, `{"id":"vault-skill-pack","name":"Vault Pack v2","version":"2.0.0"}`)
	updated, err := manager.Update(t.Context(), "vault-skill-pack")
	if err != nil || updated.Revision <= afterReload.Revision || updated.Version != "2.0.0" {
		t.Fatalf("Update(vault-skill-pack): %+v, %v", updated, err)
	}

	// Removing the vault plugin folder is picked up by Reload("") / List().
	if err := os.RemoveAll(vpDir); err != nil {
		t.Fatal(err)
	}
	if err := manager.Reload(""); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Get("vault-skill-pack"); err == nil {
		t.Fatal("removed vault plugin still returned by Get")
	}

	// Per-vault override on a globally disabled installed plugin must expose its skills.
	globalFolder := t.TempDir()
	write(globalFolder, ManifestName, `{"id":"global-pack","name":"Global Pack"}`)
	write(globalFolder, "index.js", "export function activate() {}")
	write(globalFolder, "skills/override-skill/SKILL.md", "---\nname: override-skill\ndescription: Override\n---\n")
	if _, err := manager.AddLocal(globalFolder); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.SetEnabled("global-pack", false); err != nil {
		t.Fatal(err)
	}
	if got := manager.PluginSkills(); slices.ContainsFunc(got, func(s PluginSkill) bool { return s.Name == "override-skill" }) {
		t.Fatalf("globally disabled plugin exposed skill: %+v", got)
	}
	on := true
	if _, err := manager.SetVaultEnabled("global-pack", &on); err != nil {
		t.Fatal(err)
	}
	if got := manager.PluginSkills(); !slices.ContainsFunc(got, func(s PluginSkill) bool {
		return s.Name == "override-skill" && s.Plugin == "global-pack"
	}) {
		t.Fatalf("vault-enabled global plugin skill missing: %+v", got)
	}
	off := false
	if _, err := manager.SetVaultEnabled("global-pack", &off); err != nil {
		t.Fatal(err)
	}
	if got := manager.PluginSkills(); slices.ContainsFunc(got, func(s PluginSkill) bool { return s.Name == "override-skill" }) {
		t.Fatalf("vault-disabled plugin still exposed skill: %+v", got)
	}
}
