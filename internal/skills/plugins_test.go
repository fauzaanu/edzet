package skills

import (
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/plugins"
)

func TestPluginSkillsFollowTheirPlugin(t *testing.T) {
	t.Parallel()
	dir, folder := t.TempDir(), t.TempDir()
	writeDiskSkill(t, filepath.Join(folder, "skills"), "shipped", "From a plugin")
	writeDiskSkill(t, filepath.Join(folder, "skills"), "writing-assistant", "Installed override")
	for name, content := range map[string]string{
		plugins.ManifestName: `{"id":"shipper","name":"Shipper"}`, "index.js": "export function activate() {}",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	registry := plugins.NewManager(dir, nil)
	m := NewManager(dir, nil, nil)
	m.SetOwnerEnabled(registry.IsEnabled)
	m.SetPluginSkills(registry.PluginSkills)
	if _, err := registry.AddLocal(folder); err != nil {
		t.Fatal(err)
	}

	shipped, ok := skillNamed(t, m, "shipped")
	if !ok || shipped.Source != SourcePlugin || shipped.Owner != "shipper" || shipped.Editable || !shipped.Enabled {
		t.Fatalf("plugin skill = %+v, %v", shipped, ok)
	}
	if got, err := m.ReadFile("shipped", "references/notes.md"); err != nil || got != "notes" {
		t.Fatalf("ReadFile = %q, %v", got, err)
	}
	if item, _ := skillNamed(t, m, "writing-assistant"); item.Source != SourcePlugin || item.Owner != "shipper" {
		t.Fatalf("installed skill did not override bundled skill: %+v", item)
	}

	if _, err := m.Toggle("shipped", false); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.SetEnabled("shipper", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillNamed(t, m, "shipped"); ok {
		t.Fatal("skill of a disabled plugin listed")
	}
	if _, err := registry.SetEnabled("shipper", true); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "shipped"); !ok || item.Enabled {
		t.Fatalf("enabled state lost: %+v, %v", item, ok)
	}

	// A user skill overrides a bundled one, has no owner and stays visible while
	// the plugin is off. Deleting it keeps the saved state of the bundled skill.
	if _, err := m.Create(CreateInput{Name: "writing-assistant", Description: "Mine", Body: "Body"}); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.SetEnabled("writing-assistant", false); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "writing-assistant"); !ok || item.Source != SourceUser || item.Owner != "" {
		t.Fatalf("user override = %+v, %v", item, ok)
	}
	if _, err := m.Toggle("writing-assistant", false); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("writing-assistant"); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.SetEnabled("writing-assistant", true); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "writing-assistant"); !ok || item.Enabled {
		t.Fatalf("bundled state lost: %+v, %v", item, ok)
	}
}

func TestOptInBundledSkillsFollowDhivehiAndWritingStylesPlugins(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	registry := plugins.NewManager(dir, nil)
	m := NewManager(dir, nil, nil)
	m.SetOwnerEnabled(registry.IsEnabled)
	m.SetPluginSkills(registry.PluginSkills)

	// Opt-in plugins start disabled, so their skills must be hidden and unreadable.
	for _, name := range []string{"dhivehi-thaana", "writing-styles"} {
		if _, ok := skillNamed(t, m, name); ok {
			t.Fatalf("disabled opt-in plugin exposed skill %q by default", name)
		}
		if _, err := m.Get(name); err == nil {
			t.Fatalf("Get(%q) succeeded while owning plugin is disabled", name)
		}
	}

	// Enabling dhivehi-thaana exposes its skill immediately; disabling hides it again.
	if _, err := registry.SetEnabled(plugins.Dhivehi, true); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "dhivehi-thaana"); !ok || !item.Enabled || item.Owner != plugins.Dhivehi {
		t.Fatalf("expected dhivehi-thaana skill when plugin enabled, got %+v, %v", item, ok)
	}
	if detail, err := m.Get("dhivehi-thaana"); err != nil || detail.Skill.Name != "dhivehi-thaana" {
		t.Fatalf("Get(dhivehi-thaana) after enable: %+v, %v", detail, err)
	}
	if _, ok := skillNamed(t, m, "writing-styles"); ok {
		t.Fatal("enabling dhivehi-thaana should not expose writing-styles")
	}

	if _, err := registry.SetEnabled(plugins.Dhivehi, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillNamed(t, m, "dhivehi-thaana"); ok {
		t.Fatal("dhivehi-thaana skill remained visible after disabling plugin")
	}

	// Enabling writing-styles exposes its skill and disabling hides it again.
	if _, err := registry.SetEnabled("writing-styles", true); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "writing-styles"); !ok || !item.Enabled || item.Owner != "writing-styles" {
		t.Fatalf("expected writing-styles skill when plugin enabled, got %+v, %v", item, ok)
	}
	if _, err := registry.SetEnabled("writing-styles", false); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillNamed(t, m, "writing-styles"); ok {
		t.Fatal("writing-styles skill remained visible after disabling plugin")
	}
}
