package plugins

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A plugin ships Agent Skills as skills/<name>/SKILL.md inside its folder. The
// folder is not part of the plugin's web assets.
const (
	skillsDirectory = "skills"
	maxPluginSkills = 200
)

var skillDocuments = []string{"skill.md", "skills.md"}

// BundledSkill is one skill folder shipped inside a bundled plugin.
type BundledSkill struct {
	Name   string // skill slug, the folder name under skills/
	Plugin string // owning bundled plugin id
	Root   fs.FS  // the skill folder
}

// PluginSkill is one skill folder inside an installed plugin on disk.
type PluginSkill struct {
	Name   string
	Plugin string
	Dir    string // the plugin's skills folder, which holds Name
}

// BundledSkills lists the skills of every bundled plugin, sorted by name.
func BundledSkills() []BundledSkill {
	set := builtins()
	var result []BundledSkill
	for _, id := range set.list() {
		for _, name := range skillNames(set.roots[id]) {
			root, err := fs.Sub(set.roots[id], skillsDirectory+"/"+name)
			if err == nil {
				result = append(result, BundledSkill{Name: name, Plugin: id, Root: root})
			}
		}
	}
	slices.SortFunc(result, func(a, b BundledSkill) int { return strings.Compare(a.Name, b.Name) })
	return result
}

// SkillOwner returns the bundled plugin that ships the skill, or "".
func SkillOwner(name string) string {
	for _, item := range BundledSkills() {
		if item.Name == name {
			return item.Plugin
		}
	}
	return ""
}

// PluginSkills lists the skill folders of the enabled installed plugins, in
// install order. Bundled plugin skills come from BundledSkills.
func (m *Manager) PluginSkills() []PluginSkill {
	if m == nil || !m.readLock() {
		return nil
	}
	var enabled []Plugin
	for _, item := range m.records {
		if item.Plugin.Enabled && item.Plugin.Source != SourceBundled {
			enabled = append(enabled, item.Plugin)
		}
	}
	m.mu.RUnlock()
	var result []PluginSkill
	for _, plugin := range enabled {
		for _, name := range m.shippedSkills(plugin) {
			result = append(result, PluginSkill{Name: name, Plugin: plugin.ID, Dir: filepath.Join(plugin.Path, skillsDirectory)})
		}
	}
	return result
}

// shippedSkills names the skill folders a plugin carries.
func (m *Manager) shippedSkills(plugin Plugin) []string {
	if plugin.Source == SourceBundled {
		if !m.bundled.has(plugin.ID) {
			return nil
		}
		return skillNames(m.bundled.roots[plugin.ID])
	}
	var root *os.Root
	var err error
	if plugin.Source.managed() {
		root, err = m.openPlugin(plugin)
	} else {
		root, err = os.OpenRoot(plugin.Path)
	}
	if err != nil {
		return nil
	}
	defer root.Close()
	return skillNames(root.FS())
}

// skillNames returns the folders under skills/ that hold a skill document.
// Directory entries report links as links, so a symlinked skills folder, skill
// or document is never followed.
func skillNames(plugin fs.FS) []string {
	// Listing the parent shows whether skills/ is a real directory.
	top, err := fs.ReadDir(plugin, ".")
	if err != nil || !slices.ContainsFunc(top, func(entry fs.DirEntry) bool {
		return entry.Name() == skillsDirectory && entry.IsDir()
	}) {
		return nil
	}
	entries, err := fs.ReadDir(plugin, skillsDirectory)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if len(names) == maxPluginSkills {
			break
		}
		if !entry.IsDir() || !ValidID(entry.Name()) {
			continue
		}
		files, err := fs.ReadDir(plugin, skillsDirectory+"/"+entry.Name())
		if err == nil && slices.ContainsFunc(files, func(file fs.DirEntry) bool {
			return file.Type().IsRegular() && slices.Contains(skillDocuments, strings.ToLower(file.Name()))
		}) {
			names = append(names, entry.Name())
		}
	}
	return names
}

// skillAsset reports whether an asset path points into the skills folder, also
// under the spellings a case-insensitive file system treats as the same.
func skillAsset(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return strings.EqualFold(strings.TrimRight(first, ". "), skillsDirectory)
}
