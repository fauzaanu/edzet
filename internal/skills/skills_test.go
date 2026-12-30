package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"edzet/internal/model"
)

func TestBundledDefaultsAndTogglePersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var events []ChangedEvent
	m := NewManager(dir, nil, func(e ChangedEvent) { events = append(events, e) })

	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	wantDefaults := []string{"academic-research", "data-notebook", "design-studio", "dhivehi-thaana", "document-designer", "moodboard-designer", "plugin-builder", "presentation-designer", "workspace-organizer", "writing-assistant", "writing-styles"}
	if len(list) != len(wantDefaults) {
		t.Fatalf("got %d bundled skills, want %d: %+v", len(list), len(wantDefaults), list)
	}
	for i, name := range wantDefaults {
		if list[i].Name != name || list[i].Source != SourceBundled || !list[i].Enabled || list[i].Editable {
			t.Fatalf("bundled skill[%d] = %+v, want %s enabled bundled non-editable", i, list[i], name)
		}
		if list[i].Description == "" {
			t.Fatalf("bundled skill %s missing description", name)
		}
	}

	// Level 2 read works for bundled skills.
	detail, err := m.Get("writing-styles")
	if err != nil || !strings.Contains(detail.Body, "އެންމެ މާތް") {
		t.Fatalf("Get(writing-styles) = %+v, %v", detail, err)
	}

	// Toggle off persists across reload and new Manager instances.
	toggled, err := m.Toggle("plugin-builder", false)
	if err != nil || toggled.Enabled {
		t.Fatalf("Toggle off: %+v, %v", toggled, err)
	}
	enabled, err := m.EnabledSkills()
	if err != nil || len(enabled) != len(wantDefaults)-1 {
		t.Fatalf("EnabledSkills = %+v, %v", enabled, err)
	}
	for _, s := range enabled {
		if s.Name == "plugin-builder" {
			t.Fatal("disabled skill still returned by EnabledSkills")
		}
	}

	m2 := NewManager(dir, nil, nil)
	enabled2, err := m2.EnabledSkills()
	if err != nil || len(enabled2) != len(wantDefaults)-1 {
		t.Fatalf("persisted EnabledSkills = %+v, %v", enabled2, err)
	}

	// Bundled skills cannot be updated or deleted directly.
	if _, err := m.Update(UpdateInput{Name: "plugin-builder", Description: "hacked", Body: "x"}); err == nil {
		t.Fatal("Update allowed modifying bundled skill")
	}
	if err := m.Delete("plugin-builder"); err == nil {
		t.Fatal("Delete allowed removing bundled skill")
	}
	if len(events) != 1 || events[0].Operation != "toggle" || events[0].Name != "plugin-builder" {
		t.Fatalf("events = %+v", events)
	}
}

func TestUserSkillsCRUDAndSkillsMdAlias(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := NewManager(dir, nil, nil)

	// Create via structured fields writes SKILL.md.
	created, err := m.Create(CreateInput{
		Name:         "custom-notes",
		Description:  "Structured note conventions",
		Body:         "# Custom Notes\nAlways use bullet points.",
		License:      "MIT",
		AllowedTools: []string{"edzet_get_document", "edzet_update_document"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Skill.Source != SourceUser || !created.Skill.Editable || !created.Skill.Enabled || created.Skill.Filename != "SKILL.md" {
		t.Fatalf("created = %+v", created)
	}
	if len(created.Skill.AllowedTools) != 2 {
		t.Fatalf("allowedTools = %+v", created.Skill.AllowedTools)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "custom-notes", "SKILL.md")); err != nil {
		t.Fatalf("SKILL.md not written: %v", err)
	}

	// Duplicate creation conflicts.
	if _, err := m.Create(CreateInput{Name: "custom-notes", Description: "dup", Body: "x"}); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}

	// Update via raw SKILL.md content.
	updated, err := m.Update(UpdateInput{
		Name: "custom-notes",
		Raw:  "---\nname: custom-notes\ndescription: Updated description\n---\n\n# Updated Body\n",
	})
	if err != nil || updated.Skill.Description != "Updated description" || !strings.Contains(updated.Body, "# Updated Body") {
		t.Fatalf("updated = %+v, %v", updated, err)
	}

	// Manually place a skills.md (lowercase alias) user skill and verify discovery + reading.
	aliasDir := filepath.Join(dir, "skills", "lowercase-alias")
	if err := os.MkdirAll(filepath.Join(aliasDir, "references"), 0755); err != nil {
		t.Fatal(err)
	}
	aliasContent := "---\nname: lowercase-alias\ndescription: Loaded from skills.md\n---\n\nBody from lowercase skills.md\n"
	if err := os.WriteFile(filepath.Join(aliasDir, "skills.md"), []byte(aliasContent), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aliasDir, "references", "guide.md"), []byte("Reference detail"), 0644); err != nil {
		t.Fatal(err)
	}

	aliasDetail, err := m.Get("lowercase-alias")
	if err != nil || aliasDetail.Skill.Filename != "skills.md" || !aliasDetail.Skill.HasReferences || len(aliasDetail.Files) != 1 {
		t.Fatalf("aliasDetail = %+v, %v", aliasDetail, err)
	}
	refText, err := m.ReadFile("lowercase-alias", "references/guide.md")
	if err != nil || refText != "Reference detail" {
		t.Fatalf("ReadFile = %q, %v", refText, err)
	}

	// Delete user skill works.
	if err := m.Delete("custom-notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Get("custom-notes"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted skill still found: %v", err)
	}
}

func TestVaultSkillsPrecedenceAndConfinement(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	vaultDir := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0644); err != nil {
		t.Fatal(err)
	}

	// Vault skill overrides bundled writing-assistant AND adds a project skill.
	vaultSkillDir := filepath.Join(vaultDir, ".edzet", "skills", "writing-assistant")
	if err := os.MkdirAll(filepath.Join(vaultSkillDir, "references"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultSkillDir, "SKILL.md"),
		[]byte("---\nname: writing-assistant\ndescription: Vault override\n---\n\nVault custom rules.\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultSkillDir, "references", "ok.md"), []byte("Safe ref"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(vaultSkillDir, "references", "escape.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultSkillDir, "references", "huge.md"), make([]byte, MaxFileBytes+1), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vaultSkillDir, "references", "binary.bin"), []byte{0xff, 0xfe, 0x00}, 0644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(dataDir, func() string { return vaultDir }, nil)
	detail, err := m.Get("writing-assistant")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Skill.Source != SourceVault || detail.Skill.Description != "Vault override" || detail.Skill.Editable {
		t.Fatalf("expected vault override, got %+v", detail.Skill)
	}
	// Vault skill is read-only for delete/update, but toggleable.
	if err := m.Delete("writing-assistant"); err == nil {
		t.Fatal("vault skill should not be deletable")
	}
	if _, err := m.Toggle("writing-assistant", false); err != nil {
		t.Fatalf("vault skill should be toggleable: %v", err)
	}

	// Safe companion read succeeds.
	got, err := m.ReadFile("writing-assistant", "references/ok.md")
	if err != nil || got != "Safe ref" {
		t.Fatalf("ReadFile(ok.md) = %q, %v", got, err)
	}
	// Unsafe companion paths fail.
	for _, bad := range []string{
		"SKILL.md",
		"../writing-assistant/SKILL.md",
		"references/../SKILL.md",
		"references/escape.md",
		"references/huge.md",
		"references/binary.bin",
		"/etc/passwd",
	} {
		if _, err := m.ReadFile("writing-assistant", bad); err == nil {
			t.Fatalf("ReadFile accepted unsafe path %q", bad)
		}
	}
}

func TestHiddenBundledSkillLeavesEverySurface(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := NewManager(dir, nil, nil)
	off := true
	m.SetOwnerEnabled(func(owner string) bool { return !off || owner != "html-design" })
	list, err := m.EnabledSkills()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Name == "document-designer" {
			t.Fatal("hidden skill listed")
		}
	}
	if _, err := m.Get("document-designer"); err == nil {
		t.Fatal("hidden skill readable")
	}
	if _, err := m.Toggle("document-designer", false); err == nil {
		t.Fatal("hidden skill toggled")
	}
	// Showing it again restores it with its enabled state.
	off = false
	if detail, err := m.Get("document-designer"); err != nil || !detail.Skill.Enabled {
		t.Fatalf("restored skill: %+v, %v", detail, err)
	}
	if list, _ := m.EnabledSkills(); len(list) != 11 {
		t.Fatalf("restored list: %+v", list)
	}
}
