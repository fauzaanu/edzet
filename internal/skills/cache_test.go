package skills

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeDiskSkill(t testing.TB, base, name, description string) {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nname: " + name + "\ndescription: " + description + "\n---\n\nBody of " + name + ".\n"
	if err := os.WriteFile(filepath.Join(dir, DefaultFilename), []byte(doc), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "notes.md"), []byte("notes"), 0644); err != nil {
		t.Fatal(err)
	}
}

func skillNamed(t *testing.T, m *Manager, name string) (Skill, bool) {
	t.Helper()
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Name == name {
			return item, true
		}
	}
	return Skill{}, false
}

func TestDiskScanIsCachedAndInvalidated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	vaultA, vaultB := t.TempDir(), t.TempDir()
	writeDiskSkill(t, filepath.Join(vaultA, ".edzet", "skills"), "vault-a", "From vault A")
	writeDiskSkill(t, filepath.Join(vaultB, ".edzet", "skills"), "vault-b", "From vault B")
	vault := vaultA
	m := NewManager(dir, func() string { return vault }, nil)
	clock := time.Unix(1_700_000_000, 0)
	m.now = func() time.Time { return clock }

	if _, err := m.Create(CreateInput{Name: "mine", Description: "First", Body: "Body"}); err != nil {
		t.Fatal(err)
	}
	if item, ok := skillNamed(t, m, "mine"); !ok || item.Description != "First" || !item.Enabled || !item.Editable {
		t.Fatalf("created skill = %+v, %v", item, ok)
	}
	first := m.scan
	if first == nil {
		t.Fatal("List did not keep its scan")
	}
	if _, err := m.EnabledSkills(); err != nil {
		t.Fatal(err)
	}
	if m.scan != first {
		t.Fatal("a repeated listing rescanned the disk")
	}
	if item, ok := skillNamed(t, m, "vault-a"); !ok || item.Source != SourceVault || !item.HasReferences {
		t.Fatalf("vault skill = %+v, %v", item, ok)
	}

	// An edit by hand inside a skill folder shows once the scan expires.
	doc := filepath.Join(dir, userSkillsDir, "mine", DefaultFilename)
	if err := os.WriteFile(doc, []byte("---\nname: mine\ndescription: By hand\n---\n\nBody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(scanTTL)
	if item, _ := skillNamed(t, m, "mine"); item.Description != "By hand" {
		t.Fatalf("expired scan was reused: %+v", item)
	}

	// A skill folder added by hand changes its parent and shows at once.
	writeDiskSkill(t, filepath.Join(dir, userSkillsDir), "dropped", "Dropped in")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, userSkillsDir), future, future); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillNamed(t, m, "dropped"); !ok {
		t.Fatal("a new skill folder was hidden by the cached scan")
	}

	// Every manager mutation is visible on the next listing.
	if _, err := m.Update(UpdateInput{Name: "mine", Description: "Updated"}); err != nil {
		t.Fatal(err)
	}
	if item, _ := skillNamed(t, m, "mine"); item.Description != "Updated" {
		t.Fatalf("update not listed: %+v", item)
	}
	if _, err := m.Toggle("mine", false); err != nil {
		t.Fatal(err)
	}
	if item, _ := skillNamed(t, m, "mine"); item.Enabled {
		t.Fatal("toggle not listed")
	}
	if enabled, err := m.EnabledSkills(); err != nil {
		t.Fatal(err)
	} else {
		for _, item := range enabled {
			if item.Name == "mine" {
				t.Fatal("disabled skill still enabled in the prompt list")
			}
		}
	}
	if _, err := m.Toggle("mine", true); err != nil {
		t.Fatal(err)
	}
	if item, _ := skillNamed(t, m, "mine"); !item.Enabled {
		t.Fatal("re-enable not listed")
	}
	if err := m.Delete("mine"); err != nil {
		t.Fatal(err)
	}
	if _, ok := skillNamed(t, m, "mine"); ok {
		t.Fatal("deleted skill still listed")
	}

	// Reload rescans, so an edit by hand shows without waiting.
	skillNamed(t, m, "dropped")
	if err := os.WriteFile(filepath.Join(dir, userSkillsDir, "dropped", DefaultFilename),
		[]byte("---\nname: dropped\ndescription: Reloaded\n---\n\nBody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if item, _ := skillNamed(t, m, "dropped"); item.Description != "Dropped in" {
		t.Fatalf("fresh scan was not reused: %+v", item)
	}
	if _, err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if item, _ := skillNamed(t, m, "dropped"); item.Description != "Reloaded" {
		t.Fatalf("reload did not rescan: %+v", item)
	}

	// SetOwnerEnabled and a vault switch take effect at once.
	m.SetOwnerEnabled(func(owner string) bool { return owner != "html-design" })
	if _, ok := skillNamed(t, m, "document-designer"); ok {
		t.Fatal("hidden bundled skill still listed")
	}
	m.SetOwnerEnabled(nil)
	if _, ok := skillNamed(t, m, "document-designer"); !ok {
		t.Fatal("shown bundled skill missing")
	}
	vault = vaultB
	if _, ok := skillNamed(t, m, "vault-a"); ok {
		t.Fatal("skill of the previous vault still listed")
	}
	if _, ok := skillNamed(t, m, "vault-b"); !ok {
		t.Fatal("skill of the new vault missing")
	}
	vault = ""
	if _, ok := skillNamed(t, m, "vault-b"); ok {
		t.Fatal("vault skill listed with no vault open")
	}
}

func TestCachedScanKeepsSymlinksOut(t *testing.T) {
	t.Parallel()
	dir, outside := t.TempDir(), t.TempDir()
	writeDiskSkill(t, outside, "escaped", "Outside the skills folder")
	userDir := filepath.Join(dir, userSkillsDir)
	if err := os.MkdirAll(userDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "escaped"), filepath.Join(userDir, "escaped")); err != nil {
		t.Skip("symlinks unavailable")
	}
	m := NewManager(dir, nil, nil)
	for range 2 {
		if _, ok := skillNamed(t, m, "escaped"); ok {
			t.Fatal("symlinked skill folder was listed")
		}
	}
}

func BenchmarkManagerEnabledSkills(b *testing.B) {
	dir, vault := b.TempDir(), b.TempDir()
	for i := range 20 {
		writeDiskSkill(b, filepath.Join(dir, userSkillsDir), fmt.Sprintf("user-skill-%02d", i), "User skill")
		writeDiskSkill(b, filepath.Join(vault, ".edzet", "skills"), fmt.Sprintf("vault-skill-%02d", i), "Vault skill")
	}
	want := 40 + len(builtins().names)
	run := func(b *testing.B, cached bool) {
		m := NewManager(dir, func() string { return vault }, nil)
		b.ReportAllocs()
		for b.Loop() {
			if !cached {
				m.mu.Lock()
				m.invalidateLocked()
				m.mu.Unlock()
			}
			list, err := m.EnabledSkills()
			if err != nil || len(list) != want {
				b.Fatalf("EnabledSkills = %d, want %d, %v", len(list), want, err)
			}
		}
	}
	b.Run("cached", func(b *testing.B) { run(b, true) })
	b.Run("rescan", func(b *testing.B) { run(b, false) })
}
