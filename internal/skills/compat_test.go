package skills

import (
	"os"
	"path/filepath"
	"testing"
)

// Skills in a vault's earlier folder and in the user's data directory stay
// available; the current vault folder wins on a name clash.
func TestEarlierSkillFolders(t *testing.T) {
	t.Parallel()
	data, vault := t.TempDir(), t.TempDir()
	write := func(root, name, description string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + name + "\ndescription: " + description + "\n---\n\nBody\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	earlier := filepath.Join(vault, ".fusedocs", "skills")
	write(filepath.Join(data, "skills"), "mine", "user skill")
	write(earlier, "house-style", "earlier folder")
	write(earlier, "shared", "earlier copy")
	write(filepath.Join(vault, ".edzet", "skills"), "shared", "current copy")

	manager := NewManager(data, func() string { return vault }, nil)
	list, err := manager.EnabledSkills()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, skill := range list {
		got[skill.Name] = skill.Description
	}
	for name, want := range map[string]string{"mine": "user skill", "house-style": "earlier folder", "shared": "current copy"} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	for name, want := range map[string]string{"house-style": "earlier folder", "shared": "current copy"} {
		if detail, err := manager.Get(name); err != nil || detail.Skill.Description != want {
			t.Errorf("read %s = %+v, %v", name, detail, err)
		}
	}
}
