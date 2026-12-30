package skills

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"edzet/internal/plugins"
)

func TestParseDefaultFor(t *testing.T) {
	t.Parallel()
	raw := `---
name: slide-craft
description: Design slide decks
metadata:
  edzet-default-for: " Presentation , spreadsheet , presentation , "
---

Body text.
`
	parsed, err := parseSkillDocument(raw)
	if err != nil {
		t.Fatalf("parseSkillDocument: %v", err)
	}
	want := []string{"presentation", "spreadsheet"}
	if !slices.Equal(parsed.DefaultFor, want) {
		t.Fatalf("DefaultFor = %v, want %v", parsed.DefaultFor, want)
	}
}

func TestDefaultSkillsForKind(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	vaultDir := t.TempDir()
	pluginSkillsDir := filepath.Join(t.TempDir(), "plugin-skills")

	// Plugin skill with defaultFor: presentation
	pluginSkillPath := filepath.Join(pluginSkillsDir, "deck-plugin")
	if err := os.MkdirAll(pluginSkillPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginSkillPath, "SKILL.md"), []byte(`---
name: deck-plugin
description: Plugin presentation skill
metadata:
  edzet-default-for: presentation
---

Plugin instructions.
`), 0644); err != nil {
		t.Fatal(err)
	}

	// Vault skill with defaultFor: presentation,spreadsheet
	vaultSkillPath := filepath.Join(vaultDir, ".edzet", "skills", "vault-deck")
	if err := os.MkdirAll(vaultSkillPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultSkillPath, "SKILL.md"), []byte(`---
name: vault-deck
description: Vault presentation skill
metadata:
  edzet-default-for: "presentation, spreadsheet"
---

Vault instructions.
`), 0644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(dataDir, func() string { return vaultDir }, nil)
	mgr.SetPluginSkills(func() []plugins.PluginSkill {
		return []plugins.PluginSkill{{Plugin: "test-plugin", Name: "deck-plugin", Dir: pluginSkillsDir}}
	})

	// User skill with defaultFor: presentation
	if _, err := mgr.Create(CreateInput{
		Name:        "user-deck",
		Description: "User presentation skill",
		Metadata:    map[string]string{"edzet-default-for": "presentation"},
		Body:        "User instructions.",
	}); err != nil {
		t.Fatalf("Create user-deck: %v", err)
	}

	// Unrelated user skill without defaultFor
	if _, err := mgr.Create(CreateInput{
		Name:        "plain-skill",
		Description: "No defaultFor",
		Body:        "Plain.",
	}); err != nil {
		t.Fatalf("Create plain-skill: %v", err)
	}

	got := mgr.DefaultSkillsForKind("PRESENTATION")
	for _, name := range []string{"deck-plugin", "user-deck", "vault-deck"} {
		if !slices.Contains(got, name) {
			t.Fatalf("DefaultSkillsForKind(PRESENTATION) = %v, missing %q", got, name)
		}
	}
	if slices.Contains(got, "plain-skill") {
		t.Fatalf("DefaultSkillsForKind(PRESENTATION) = %v, should not contain plain-skill", got)
	}

	gotSheet := mgr.DefaultSkillsForKind("spreadsheet")
	if !slices.Equal(gotSheet, []string{"vault-deck"}) {
		t.Fatalf("DefaultSkillsForKind(spreadsheet) = %v, want [vault-deck]", gotSheet)
	}

	if gotNote := mgr.DefaultSkillsForKind("note"); len(gotNote) != 0 {
		t.Fatalf("DefaultSkillsForKind(note) = %v, want empty", gotNote)
	}

	// Disabling a skill excludes it immediately.
	if _, err := mgr.Toggle("user-deck", false); err != nil {
		t.Fatalf("Toggle user-deck off: %v", err)
	}
	gotAfterDisable := mgr.DefaultSkillsForKind("presentation")
	if slices.Contains(gotAfterDisable, "user-deck") {
		t.Fatalf("after disable: DefaultSkillsForKind(presentation) = %v, should not contain user-deck", gotAfterDisable)
	}
	for _, name := range []string{"deck-plugin", "vault-deck"} {
		if !slices.Contains(gotAfterDisable, name) {
			t.Fatalf("after disable: DefaultSkillsForKind(presentation) = %v, missing %q", gotAfterDisable, name)
		}
	}
}

func TestMoodboardDesignerCanvasDefault(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir(), nil, nil)
	const name = "moodboard-designer"
	if plugins.SkillOwner(name) != name || !slices.Equal(m.DefaultSkillsForKind("canvas"), []string{name}) {
		t.Fatal("expected bundled Moodboard Designer for Canvas")
	}
	if _, err := m.Toggle(name, false); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(m.DefaultSkillsForKind("canvas"), name) {
		t.Fatal("disabled Moodboard Designer still selected")
	}
}
