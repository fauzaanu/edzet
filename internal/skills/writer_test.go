package skills

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"edzet/internal/model"
	"edzet/internal/plugins"
)

func TestWriterMetadata(t *testing.T) {
	t.Parallel()
	m := NewManager(t.TempDir(), nil, nil)
	in := CreateInput{Name: "writer", Description: "My skill", Body: "Write.", License: "MIT", Compatibility: "Edzet", AllowedTools: []string{"Read", "Bash(git status)"}, DefaultFor: []string{"note", "presentation"}, Metadata: map[string]string{"custom": "one: two"}}
	created, err := m.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	if _, mutated := in.Metadata["edzet-default-for"]; mutated {
		t.Fatal("mutated caller metadata")
	}
	verify := func(got SkillDetail) {
		if got.Skill.Name != in.Name || got.Skill.Description != in.Description || strings.TrimSpace(got.Body) != in.Body || got.Skill.License != in.License || got.Skill.Compatibility != in.Compatibility || !slices.Equal(got.Skill.DefaultFor, in.DefaultFor) || !slices.Equal(got.Skill.AllowedTools, in.AllowedTools) || got.Skill.Metadata["custom"] != in.Metadata["custom"] {
			t.Fatal(got.Raw)
		}
	}
	verify(created)
	in.DefaultFor = []string{"design"}
	in.License = "Apache-2.0"
	in.Compatibility = "Portable"
	in.AllowedTools = []string{"Search"}
	in.Metadata["custom"] = "ދިވެހި"
	updated, err := m.Update(UpdateInput(in))
	if err != nil {
		t.Fatal(err)
	}
	verify(updated)
	updated, err = m.Update(UpdateInput{Name: in.Name, DefaultFor: []string{}, AllowedTools: []string{}})
	if err != nil || len(updated.Skill.DefaultFor) != 0 || len(updated.Skill.AllowedTools) != 0 || updated.Skill.Metadata["custom"] != "ދިވެހި" {
		t.Fatal(updated, err)
	}
}

func TestCompanionMutations(t *testing.T) {
	t.Parallel()
	var events []ChangedEvent
	base := t.TempDir()
	m := NewManager(base, nil, func(e ChangedEvent) { events = append(events, e) })
	const name = "handbook"
	if _, err := m.Create(CreateInput{Name: name, Description: "Guide"}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"references/one.md", "assets/a/ދިވެހި.txt"} {
		for _, body := range []string{"first", "ދިވެހި"} {
			if err := m.WriteSkillFile(name, file, body); err != nil {
				t.Fatal(err)
			}
			if text, err := m.ReadFile(name, file); err != nil || text != body {
				t.Fatal(text, err)
			}
		}
		if files, err := m.ListSkillFiles(name); err != nil || len(files) != 1 || files[0].Path != file {
			t.Fatal(files, err)
		}
		if err := m.DeleteSkillFile(name, file); err != nil {
			t.Fatal(err)
		}
		if _, err := m.ReadFile(name, file); err == nil {
			t.Fatal("deleted companion readable")
		}
	}
	if len(events) != 7 || events[6].Operation != "files" {
		t.Fatal(events)
	}
	dir := filepath.Join(base, "skills", name)
	if err := os.Symlink(filepath.Join(dir, "assets"), filepath.Join(dir, "references", "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "SKILL.md"), filepath.Join(dir, "assets", "file")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"references/../SKILL.md", "references/linked/file", "assets/file", "assets/.hidden", "references/.git/config", "scripts/a", "SKILL.md", "references//file", "assets/..", "assets/a:b", "assets/x\\y", "/assets/escape"} {
		if m.WriteSkillFile(name, rel, "invalid") == nil || m.DeleteSkillFile(name, rel) == nil {
			t.Errorf("unsafe path %q accepted", rel)
		}
	}
	for _, body := range []string{"\x00", "\xff", strings.Repeat("a", MaxFileBytes+1)} {
		if m.WriteSkillFile(name, "references/bad", body) == nil {
			t.Fatal("invalid payload accepted")
		}
	}
	if err := os.Rename(filepath.Join(base, "skills"), filepath.Join(base, "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "other"), filepath.Join(base, "skills")); err != nil {
		t.Fatal(err)
	}
	if m.WriteSkillFile(name, "references/foo", "bad") == nil {
		t.Fatal("linked skills root accepted")
	}
}

func TestForkEverySource(t *testing.T) {
	t.Parallel()
	vault, plugin := t.TempDir(), t.TempDir()
	writeDiskSkill(t, filepath.Join(vault, ".edzet", "skills"), "local", "Vault")
	writeDiskSkill(t, plugin, "plugin-notes", "Plugin")
	m := NewManager(t.TempDir(), func() string { return vault }, nil)
	m.SetPluginSkills(func() []plugins.PluginSkill {
		return []plugins.PluginSkill{{Plugin: "test-plugin", Name: "plugin-notes", Dir: plugin}}
	})
	for _, source := range []string{"writing-assistant", "local", "plugin-notes"} {
		if m.WriteSkillFile(source, "references/notes.md", "bad") == nil || m.DeleteSkillFile(source, "references/notes.md") == nil {
			t.Fatal("edited read-only skill")
		}
		before, err := m.Get(source)
		if err != nil {
			t.Fatal(err)
		}
		name := source + "-copy"
		got, err := m.ForkSkill(source, name)
		if err != nil || got.Skill.Name != name || got.Skill.Source != SourceUser || !got.Skill.Enabled || !got.Skill.Editable || got.Body != before.Body || !slices.Equal(got.Files, before.Files) {
			t.Fatal(source, got.Skill, err)
		}
		if source != "writing-assistant" {
			if text, err := m.ReadFile(name, "references/notes.md"); err != nil || text != "notes" {
				t.Fatal(text, err)
			}
		}
		if _, err := m.ForkSkill(source, name); !errors.Is(err, model.ErrConflict) {
			t.Fatal(err)
		}
	}
}

func TestSaveDocumentAsSkill(t *testing.T) {
	t.Parallel()
	vault, dir := t.TempDir(), t.TempDir()
	writeDiskSkill(t, filepath.Join(vault, ".edzet", "skills"), "sample-skill", "Vault")
	m := NewManager(dir, func() string { return vault }, nil)
	input := DocumentInput{Title: " Sample — SKILL! ", Content: "\ufeff---\r\nedzet: 1\r\ntitle: Original\r\ndescription: |\r\n  Some\r\n  instructions\r\n---\r\n\r\n# Heading\r\n\r\nދިވެހި", DefaultFor: []string{"essay"}, License: "MIT"}
	d, err := m.SaveDocumentAsSkill(input)
	if err != nil || d.Skill.Name != "sample-skill" || d.Skill.Description != "Some instructions" || d.Skill.License != "MIT" || d.Body != "# Heading\n\nދިވެހި\n" || strings.Contains(d.Raw, "edzet: 1") {
		t.Fatal(d, err)
	}
	if s, ok := skillNamed(t, m, d.Skill.Name); !ok || s.Source != SourceUser || !s.Enabled || !slices.Equal(s.DefaultFor, input.DefaultFor) {
		t.Fatal(s)
	}
	if _, err = m.Toggle(d.Skill.Name, false); err != nil {
		t.Fatal(err)
	}
	if _, err = m.SaveDocumentAsSkill(input); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	input.Overwrite = true
	input.Content = "# Fresh\n\nBody"
	d, err = m.SaveDocumentAsSkill(input)
	if err != nil || !d.Skill.Enabled || d.Skill.Description != "Fresh" {
		t.Fatal(d, err)
	}
	if d, err = NewManager(dir, nil, nil).Get("sample-skill"); err != nil || !d.Skill.Enabled {
		t.Fatal(d, err)
	}
	for _, title := range []string{"ދިވެހި", "🎨", strings.Repeat("A", 120)} {
		d, err = m.SaveDocumentAsSkill(DocumentInput{Title: title, Overwrite: true, Content: "ރަނގަޅު"})
		if err != nil || !newNamePattern.MatchString(d.Skill.Name) || d.Skill.Description != "ރަނގަޅު" {
			t.Fatal(d, err)
		}
	}
	if _, err = m.SaveDocumentAsSkill(DocumentInput{Name: "bad_name"}); err == nil {
		t.Fatal("accepted invalid name")
	}
}
