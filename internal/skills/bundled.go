package skills

import (
	"io"
	"io/fs"
	"slices"
	"sync"

	"edzet/internal/plugins"
)

type bundledSkill struct {
	parsed   parsedSkill
	filename string
	files    []SkillFile
	root     fs.FS
	owner    string
}

type bundledSet struct {
	names  []string
	byName map[string]bundledSkill
}

// builtins holds the skills that ship inside the bundled plugins.
var builtins = sync.OnceValue(func() *bundledSet { return loadBundledSet(plugins.BundledSkills()) })

func loadBundledSet(sources []plugins.BundledSkill) *bundledSet {
	set := &bundledSet{byName: map[string]bundledSkill{}}
	for _, source := range sources {
		name := source.Name
		if _, seen := set.byName[name]; seen || !ValidName(name) {
			continue
		}
		docName, raw, err := readBundledSkillDoc(source.Root)
		if err != nil {
			continue
		}
		parsed, err := parseSkillDocument(raw)
		if err != nil || parsed.Name != name {
			continue
		}
		set.byName[name] = bundledSkill{
			parsed:   parsed,
			filename: docName,
			files:    listBundledCompanionFiles(source.Root),
			root:     source.Root,
			owner:    source.Plugin,
		}
		set.names = append(set.names, name)
	}
	slices.Sort(set.names)
	return set
}

func readBundledSkillDoc(dirFS fs.FS) (string, string, error) {
	entries, err := fs.ReadDir(dirFS, ".")
	if err != nil {
		return "", "", err
	}
	best := ""
	for _, entry := range entries {
		if entry.IsDir() || !isSkillDocName(entry.Name()) {
			continue
		}
		if best == "" || skillDocPriority(entry.Name()) < skillDocPriority(best) {
			best = entry.Name()
		}
	}
	if best == "" {
		return "", "", fs.ErrNotExist
	}
	f, err := dirFS.Open(best)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return "", "", err
	}
	return best, string(data), nil
}

func listBundledCompanionFiles(dirFS fs.FS) []SkillFile {
	var files []SkillFile
	for _, sub := range []string{"references", "assets"} {
		_ = fs.WalkDir(dirFS, sub, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if !validCompanionPath(p) {
				return nil
			}
			if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
				files = append(files, SkillFile{Path: p, Size: info.Size()})
			}
			return nil
		})
	}
	slices.SortFunc(files, func(a, b SkillFile) int {
		if a.Path < b.Path {
			return -1
		}
		if a.Path > b.Path {
			return 1
		}
		return 0
	})
	return files
}

func (s *bundledSet) readCompanion(name, relPath string) (string, error) {
	item, ok := s.byName[name]
	if !ok {
		return "", failure(modelErrNotFound(), "skill not found")
	}
	if !validCompanionPath(relPath) {
		return "", invalid("skill file path must be inside references/ or assets/")
	}
	f, err := item.root.Open(relPath)
	if err != nil {
		return "", failure(modelErrNotFound(), "skill file not found")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", invalid("skill file is not a regular file")
	}
	if info.Size() > MaxFileBytes {
		return "", invalid("skill file exceeds 256 KiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return "", err
	}
	text := string(data)
	if err := validateTextContent(text, "skill file"); err != nil {
		return "", err
	}
	return text, nil
}
