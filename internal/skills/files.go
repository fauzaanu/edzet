package skills

import (
	"crypto/rand"
	"errors"
	"os"
	"slices"
	"strings"

	"edzet/internal/model"
	"gopkg.in/yaml.v3"
)

const (
	maxAssetBytes  = 4 << 20
	maxBundleBytes = 16 << 20
)

// Opening the base through the data root also protects against replacing
// the entire skills directory with a link.
func (m *Manager) userRoot() (*os.Root, error) {
	if err := os.MkdirAll(m.dataDir, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(m.dataDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return childDirectory(root, userSkillsDir, true)
}

func childDirectory(root *os.Root, name string, create bool) (*os.Root, error) {
	info, err := root.Lstat(name)
	if create && errors.Is(err, os.ErrNotExist) {
		if err = root.Mkdir(name, 0700); err != nil {
			return nil, err
		}
	} else if err != nil || !info.IsDir() {
		return nil, invalid("expected a directory without symlinks")
	}
	return root.OpenRoot(name)
}

func atomicFile(root *os.Root, name string, data []byte) error {
	tmp := ".edzet-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

func (m *Manager) ReadSkillFile(name, relPath string) (string, error) {
	return m.ReadFile(name, relPath)
}

func (m *Manager) ListSkillFiles(name string) ([]SkillFile, error) {
	d, err := m.Get(name)
	return d.Files, err
}

// ReadFile is also used by the AI runtime. Binary assets may be copied but
// cannot enter the text editor or a prompt through this API.
func (m *Manager) ReadFile(name, rel string) (string, error) {
	if !ValidName(name) || !validCompanionPath(rel) {
		return "", invalid("invalid skill or companion file path")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureStateLocked(); err != nil {
		return "", err
	}
	entry, ok := m.resolveOneLocked(name)
	if !ok {
		return "", failure(model.ErrNotFound, "skill not found")
	}
	data, err := m.readCompanion(entry, rel, MaxFileBytes)
	if err != nil {
		return "", err
	}
	if err = validateTextContent(data, "skill file"); err != nil {
		return "", err
	}
	return data, nil
}

func (m *Manager) readCompanion(entry resolvedEntry, rel string, limit int64) (string, error) {
	if entry.skill.Source == SourceBundled {
		return m.bundled.readCompanion(entry.skill.Name, rel, limit)
	}
	return readDiskCompanion(entry.diskBase, entry.dirName, rel, limit)
}

func (m *Manager) WriteSkillFile(name, rel, content string) error {
	if err := validateTextContent(content, "skill file"); err != nil {
		return err
	}
	return m.changeFile(name, rel, &content)
}

func (m *Manager) DeleteSkillFile(name, rel string) error { return m.changeFile(name, rel, nil) }

func (m *Manager) changeFile(name, rel string, content *string) error {
	if !ValidName(name) || !validCompanionPath(rel) {
		return invalid("use a file inside references/ or assets/")
	}
	m.mu.Lock()
	err := m.changeFileLocked(name, rel, content)
	m.mu.Unlock()
	if err == nil {
		m.emit(ChangedEvent{Operation: "files", Name: name})
	}
	return err
}

func (m *Manager) changeFileLocked(name, rel string, content *string) error {
	base, err := m.userRoot()
	if err != nil {
		return err
	}
	entry, ok := loadDiskSkillFromRoot(base, "", name, SourceUser, true, true)
	if !ok {
		base.Close()
		return invalid("only global user skills can be edited")
	}
	dir, err := childDirectory(base, name, false)
	base.Close()
	if err != nil {
		return err
	}
	defer dir.Close()
	if content != nil && len(entry.files) >= maxListed && !slices.ContainsFunc(entry.files, func(f SkillFile) bool { return f.Path == rel }) {
		return invalid("too many companion files")
	}
	if err = changeCompanion(dir, rel, content, false); err != nil {
		return err
	}
	m.invalidateLocked()
	return nil
}

func changeCompanion(root *os.Root, rel string, content *string, exclusive bool) error {
	if !validCompanionPath(rel) {
		return invalid("unsafe skill file path")
	}
	parts := strings.Split(rel, "/")
	dir := root
	for _, part := range parts[:len(parts)-1] {
		next, err := childDirectory(dir, part, content != nil)
		if dir != root {
			dir.Close()
		}
		if err != nil {
			return err
		}
		dir = next
	}
	defer dir.Close()
	name := parts[len(parts)-1]
	info, err := dir.Lstat(name)
	if err == nil {
		if exclusive || !info.Mode().IsRegular() {
			return invalid("duplicate or unsafe companion file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if content == nil {
		return dir.Remove(name)
	}
	return atomicFile(dir, name, []byte(*content))
}

func (m *Manager) ForkSkill(source, newName string) (SkillDetail, error) {
	if !ValidName(source) || !newNamePattern.MatchString(newName) {
		return SkillDetail{}, invalid("invalid skill name")
	}
	m.mu.Lock()
	raw, files, err := m.copySourceLocked(source, newName)
	m.mu.Unlock()
	if err != nil {
		return SkillDetail{}, err
	}
	return m.publish(newName, raw, files, false, "fork")
}

func (m *Manager) copySourceLocked(source, newName string) (string, map[string]string, error) {
	if err := m.ensureStateLocked(); err != nil {
		return "", nil, err
	}
	entry, ok := m.resolveOneLocked(source)
	if !ok {
		return "", nil, failure(model.ErrNotFound, "source skill not found")
	}
	raw, err := editHeader(entry.parsed.Raw, newName, nil)
	if err != nil {
		return "", nil, err
	}
	files := map[string]string{}
	total := 0
	for _, f := range entry.files {
		data, err := m.readCompanion(entry, f.Path, maxAssetBytes)
		if err != nil {
			return "", nil, err
		}
		total += len(data)
		if total > maxBundleBytes {
			return "", nil, invalid("skill files exceed 16 MiB")
		}
		files[f.Path] = data
	}
	return raw, files, nil
}

// Modify only the required nodes. Custom keys, multiline values and the
// original instruction body survive a fork or marketplace installation.
func editHeader(raw, newName string, origin map[string]string) (string, error) {
	head, body, ok := strings.Cut(strings.TrimPrefix(raw, "---\n")+"\n", "\n---\n")
	if !ok {
		return "", invalid("missing frontmatter")
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(head), &doc); err != nil {
		return "", err
	}
	fields := doc.Content[0]
	if fields.Kind != yaml.MappingNode {
		return "", invalid("expected skill metadata")
	}
	var metadata *yaml.Node
	for i := 0; i < len(fields.Content); i += 2 {
		switch fields.Content[i].Value {
		case "name":
			if newName != "" {
				fields.Content[i+1].SetString(newName)
			}
		case "metadata":
			metadata = fields.Content[i+1]
		}
	}
	if origin != nil || metadata != nil {
		data := map[string]yaml.Node{}
		if metadata != nil {
			if err := metadata.Decode(&data); err != nil {
				return "", err
			}
		} else {
			metadata = &yaml.Node{}
			fields.Content = append(fields.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "metadata"}, metadata)
		}
		if data == nil {
			data = map[string]yaml.Node{}
		}
		for _, key := range []string{"edzet-source-repo", "edzet-source-ref", "edzet-source-path", "edzet-source-version"} {
			delete(data, key)
		}
		for k, v := range origin {
			var node yaml.Node
			node.SetString(v)
			data[k] = node
		}
		if err := metadata.Encode(data); err != nil {
			return "", err
		}
	}
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return "", err
	}
	return "---\n" + string(out) + "---\n" + strings.TrimSuffix(body, "\n"), nil
}

// publish serializes the conflict check, commit and cache invalidation. No
// network calls run while the manager lock is held.
func (m *Manager) publish(name, raw string, files map[string]string, overwrite bool, op string) (SkillDetail, error) {
	parsed, err := parseSkillDocument(raw)
	if err != nil {
		return SkillDetail{}, err
	}
	if parsed.Name != name {
		return SkillDetail{}, invalid("skill name mismatch")
	}
	m.mu.Lock()
	detail, err := m.publishLocked(name, raw, files, overwrite)
	m.mu.Unlock()
	if err == nil {
		m.emit(ChangedEvent{Operation: op, Name: name})
	}
	return detail, err
}

func (m *Manager) publishLocked(name, raw string, files map[string]string, overwrite bool) (SkillDetail, error) {
	if err := m.ensureStateLocked(); err != nil {
		return SkillDetail{}, err
	}
	root, err := m.userRoot()
	if err != nil {
		return SkillDetail{}, err
	}
	defer root.Close()
	_, err = root.Lstat(name)
	exists := err == nil
	if exists {
		if !overwrite {
			return SkillDetail{}, failure(model.ErrConflict, "a global user skill with that name already exists")
		}
		if _, ok := loadDiskSkillFromRoot(root, "", name, SourceUser, true, true); !ok {
			return SkillDetail{}, invalid("cannot replace an invalid user skill or symlink")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return SkillDetail{}, err
	}

	// Document conversion replaces just the entry point, keeping local files.
	if exists && files == nil {
		dir, err := childDirectory(root, name, false)
		if err != nil {
			return SkillDetail{}, err
		}
		defer dir.Close()
		if err = atomicFile(dir, DefaultFilename, []byte(raw)); err != nil {
			return SkillDetail{}, err
		}
	} else if err = stageSkill(root, name, raw, files, exists); err != nil {
		return SkillDetail{}, err
	}

	m.invalidateLocked()
	if m.disabled[name] {
		delete(m.disabled, name)
		if err = m.saveStateLocked(); err != nil {
			m.disabled[name] = true
			return SkillDetail{}, err
		}
	}
	entry, ok := m.resolveOneLocked(name)
	if !ok || entry.skill.Source != SourceUser {
		return SkillDetail{}, failure(model.ErrUnavailable, "could not reload saved skill")
	}
	return detailFromEntry(entry), nil
}

func stageSkill(root *os.Root, name, raw string, files map[string]string, replace bool) error {
	stage := ".install-" + rand.Text()
	if err := root.Mkdir(stage, 0700); err != nil {
		return err
	}
	defer root.RemoveAll(stage)
	dir, err := root.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = atomicFile(dir, DefaultFilename, []byte(raw)); err != nil {
		return err
	}
	for rel, data := range files {
		if err = changeCompanion(dir, rel, &data, true); err != nil {
			return err
		}
	}
	if !replace {
		return root.Rename(stage, name)
	}
	// Exchange the directories in one operation when supported. Both names
	// are single validated components relative to the open skills root. On
	// success the deferred cleanup removes the previous installation.
	parent, err := root.Open(".")
	if err != nil {
		return err
	}
	defer parent.Close()
	if err = swapSkillDirs(int(parent.Fd()), stage, name); err == nil {
		return nil
	}
	if !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	// Keep the old directory until all files have been written and the new
	// directory can be promoted. Restore it if promotion fails.
	backup := ".previous-" + rand.Text()
	if err = root.Rename(name, backup); err != nil {
		return err
	}
	if err = root.Rename(stage, name); err != nil {
		return errors.Join(err, root.Rename(backup, name))
	}
	return root.RemoveAll(backup)
}
