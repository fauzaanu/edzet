package plugins

import (
	"embed"
	"errors"
	"io"
	"io/fs"
	"slices"
	"sync"
)

// The built-in starter plugins. Each folder under bundled/ is one plugin with
// the same layout as an installed one.
//
//go:embed bundled
var bundledFiles embed.FS

// bundledDeckPacks holds pre-parsed deck packs for one bundled plugin.
type bundledDeckPacks struct {
	themes   []DeckThemePack
	layouts  []DeckLayoutPack
	starters []DeckStarterPack
	warnings []string
}

// bundledSet is a read-only collection of plugins held in the binary.
type bundledSet struct {
	ids        []string
	roots      map[string]fs.FS
	manifests  map[string]cachedManifest
	skills     map[string][]string
	allSkills  []BundledSkill
	skillOwner map[string]string

	deckOnce sync.Once
	decks    map[string]bundledDeckPacks
}

var builtins = sync.OnceValue(func() *bundledSet {
	root, err := fs.Sub(bundledFiles, "bundled")
	if err != nil {
		return nil
	}
	return newBundledSet(root)
})

// newBundledSet indexes every valid plugin folder at the top of files.
func newBundledSet(files fs.FS) *bundledSet {
	set := &bundledSet{
		roots:      map[string]fs.FS{},
		manifests:  map[string]cachedManifest{},
		skills:     map[string][]string{},
		skillOwner: map[string]string{},
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return set
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !ValidID(id) {
			continue
		}
		root, err := fs.Sub(files, id)
		if err != nil {
			continue
		}
		set.roots[id] = root
		manifest, err := readManifestFrom(func(name string) (io.ReadCloser, error) { return set.open(id, name) })
		if err != nil || manifest.ID != id {
			delete(set.roots, id)
			continue
		}
		set.manifests[id] = cachedManifest{manifest: manifest}
		set.ids = append(set.ids, id)
	}
	slices.Sort(set.ids)
	for _, id := range set.ids {
		names := skillNames(set.roots[id])
		if len(names) == 0 {
			continue
		}
		set.skills[id] = names
		for _, name := range names {
			sub, err := fs.Sub(set.roots[id], skillsDirectory+"/"+name)
			if err == nil {
				set.allSkills = append(set.allSkills, BundledSkill{Name: name, Plugin: id, Root: sub})
			}
		}
	}
	slices.SortFunc(set.allSkills, func(a, b BundledSkill) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	for _, item := range set.allSkills {
		if _, exists := set.skillOwner[item.Name]; !exists {
			set.skillOwner[item.Name] = item.Plugin
		}
	}
	return set
}

func (s *bundledSet) list() []string {
	if s == nil {
		return nil
	}
	return s.ids
}

func (s *bundledSet) has(id string) bool {
	return s != nil && s.roots[id] != nil
}

func (s *bundledSet) open(id, name string) (io.ReadCloser, error) {
	if !s.has(id) || !validAssetPath(name) {
		return nil, fs.ErrNotExist
	}
	file, err := s.roots[id].Open(name)
	if err != nil {
		return nil, err
	}
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("not a regular file")
	}
	return file, nil
}

func (s *bundledSet) read(id, name string) ([]byte, error) {
	file, err := s.open(id, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func (s *bundledSet) manifest(id string) (Manifest, error) {
	if s == nil {
		return Manifest{}, invalid("built-in plugin %s is not part of this Edzet version", id)
	}
	cached, ok := s.manifests[id]
	if !ok {
		return Manifest{}, invalid("built-in plugin %s is not part of this Edzet version", id)
	}
	return cached.copy(), nil
}

func (s *bundledSet) skillNames(id string) []string {
	if s == nil {
		return nil
	}
	return slices.Clone(s.skills[id])
}

// files lists the regular files of a bundled plugin.
func (s *bundledSet) files(id string) []PluginFile {
	result := []PluginFile{}
	if !s.has(id) {
		return result
	}
	_ = fs.WalkDir(s.roots[id], ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		// Skills are listed by the skills catalog, not as plugin source.
		if entry.IsDir() {
			if name == skillsDirectory {
				return fs.SkipDir
			}
			return nil
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			result = append(result, PluginFile{Path: name, Size: info.Size()})
		}
		return nil
	})
	return result
}
