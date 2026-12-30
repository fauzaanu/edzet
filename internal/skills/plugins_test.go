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
