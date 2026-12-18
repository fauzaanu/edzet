package skills

import (
	"os"
	"path/filepath"
	"testing"

	"edzet/internal/plugins"
)

func BenchmarkEnabledSkillsAndGet(b *testing.B) {
	dataDir := b.TempDir()
	pluginSkillsDir := filepath.Join(b.TempDir(), "skills")
	for _, dir := range []string{
		filepath.Join(dataDir, "skills", "user-skill-one"),
		filepath.Join(pluginSkillsDir, "plugin-skill-one"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			b.Fatal(err)
		}
		name := filepath.Base(dir)
		md := "---\nname: " + name + "\ndescription: Benchmark skill " + name + "\n---\n\n# " + name + "\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(md), 0o600); err != nil {
			b.Fatal(err)
		}
	}

	mgr := NewManager(dataDir, nil, nil)
	mgr.SetPluginSkills(func() []plugins.PluginSkill {
		return []plugins.PluginSkill{{Name: "plugin-skill-one", Plugin: "demo-plugin", Dir: pluginSkillsDir}}
	})
	if _, err := mgr.EnabledSkills(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := mgr.EnabledSkills(); err != nil {
			b.Fatal(err)
		}
		if _, err := mgr.Get("user-skill-one"); err != nil {
			b.Fatal(err)
		}
		if _, err := mgr.Get("plugin-skill-one"); err != nil {
			b.Fatal(err)
		}
	}
}
