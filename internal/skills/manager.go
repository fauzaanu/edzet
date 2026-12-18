package skills

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"edzet/internal/legacy"
	"edzet/internal/model"
	"edzet/internal/plugins"
)

const (
	// Changed is the desktop event emitted after skills or enabled state change.
	Changed       = "skills:changed"
	stateFileName = "skills-state.json"
	userSkillsDir = "skills"
	maxListed     = 200
	// scanTTL bounds how long a disk scan is reused. Edits made through the
	// manager, and skill folders added or removed by hand, show at once; an
	// edit made by hand inside an existing skill folder shows within scanTTL.
	scanTTL = 3 * time.Second
)

// Source identifies where a skill is loaded from.
type Source string

const (
	SourceBundled Source = "bundled"
	SourceUser    Source = "user"
	SourceVault   Source = "vault"
	// SourcePlugin skills ship inside an installed (not bundled) plugin.
	SourcePlugin Source = "plugin"
)

// Skill is the Level-1 progressive disclosure metadata for a skill.
type Skill struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	Source        Source            `json:"source"`
	Enabled       bool              `json:"enabled"`
	Editable      bool              `json:"editable"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	DefaultFor    []string          `json:"defaultFor,omitempty"`
	AllowedTools  []string          `json:"allowedTools,omitempty"`
	HasReferences bool              `json:"hasReferences"`
	Filename      string            `json:"filename,omitempty"`
	// Owner is the plugin that ships a bundled or plugin skill.
	Owner string `json:"owner,omitempty"`
}

// SkillFile describes a companion file under references/ or assets/.
type SkillFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// SkillDetail is the Level-2 disclosure payload for a skill.
type SkillDetail struct {
	Skill Skill       `json:"skill"`
	Body  string      `json:"body"`
	Raw   string      `json:"raw"`
	Files []SkillFile `json:"files"`
}

// ChangedEvent notifies desktop views when skills change.
type ChangedEvent struct {
	Operation string `json:"operation"`
	Name      string `json:"name,omitempty"`
}

// CreateInput creates a new user skill under <dataDir>/skills/<name>/SKILL.md.
type CreateInput struct {
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Body          string            `json:"body,omitempty"`
	Raw           string            `json:"raw,omitempty"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	DefaultFor    []string          `json:"defaultFor,omitempty"`
	AllowedTools  []string          `json:"allowedTools,omitempty"`
}

// UpdateInput updates an existing user skill.
type UpdateInput struct {
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Body          string            `json:"body,omitempty"`
	Raw           string            `json:"raw,omitempty"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	DefaultFor    []string          `json:"defaultFor,omitempty"`
	AllowedTools  []string          `json:"allowedTools,omitempty"`
}

type stateFile struct {
	Version  int             `json:"version"`
	Disabled map[string]bool `json:"disabled"`
}

type resolvedEntry struct {
	skill    Skill
	parsed   parsedSkill
	files    []SkillFile
	diskBase string // parent skills root directory for disk-backed skills
	dirName  string // skill folder name inside diskBase
	// stamps records the skill directory + references/assets stamps when scanned,
	// so out-of-band file additions inside an existing skill folder show immediately.
	stamps []dirStamp
}

func skillFolderStamps(diskBase, dirName, filename string) []dirStamp {
	if diskBase == "" || dirName == "" {
		return nil
	}
	skillDir := filepath.Join(diskBase, dirName)
	stamps := []dirStamp{
		stampDir(skillDir),
		stampDir(filepath.Join(skillDir, "references")),
		stampDir(filepath.Join(skillDir, "assets")),
	}
	if filename != "" {
		stamps = append(stamps, stampDir(filepath.Join(skillDir, filename)))
	}
	return stamps
}

func stampsMatch(stamps []dirStamp) bool {
	for _, s := range stamps {
		if stampDir(s.path) != s {
			return false
		}
	}
	return true
}

// Manager discovers, toggles, reads, and manages Agent Skills across bundled,
// plugin, user (<dataDir>/skills/), and vault (<vaultRoot>/.edzet/skills/) sources.
type Manager struct {
	dataDir   string
	vaultRoot func() string
	onChange  func(ChangedEvent)

	mu          sync.Mutex
	stateLoaded bool
	disabled    map[string]bool
	bundled     *bundledSet
	// ownerEnabled hides the skills of turned-off plugins.
	ownerEnabled func(owner string) bool
	// pluginSkills lists the skill folders of installed plugins.
	pluginSkills func() []plugins.PluginSkill
	// scan is the last scan of the user and vault skill folders, reused by
	// List, EnabledSkills, and Get so a prompt build does not walk the disk.
	scan       *diskScan
	pluginScan *pluginSkillScan
	now        func() time.Time
}

// pluginSkillScan caches parsed installed-plugin skills within scanTTL while
// the plugin skill list and directory stamps are unchanged.
type pluginSkillScan struct {
	at      time.Time
	sources []plugins.PluginSkill
	stamps  []dirStamp
	entries []resolvedEntry
}

// diskScan is one scan of the user and vault skill folders, in the order
// they override each other (later entries win).
type diskScan struct {
	vaultRoot string
	at        time.Time
	stamps    []dirStamp
	entries   []resolvedEntry
}

// dirStamp records a skills folder as the scan found it. Adding or removing
// a skill folder changes the parent's modification time.
type dirStamp struct {
	path    string
	exists  bool
	mode    os.FileMode
	modTime time.Time
}

func stampDir(path string) dirStamp {
	info, err := os.Lstat(path)
	if err != nil {
		return dirStamp{path: path}
	}
	return dirStamp{path: path, exists: true, mode: info.Mode(), modTime: info.ModTime()}
}

func (m *Manager) invalidateLocked() {
	m.scan = nil
	m.pluginScan = nil
}

func (m *Manager) currentVaultRoot() string {
	if m.vaultRoot == nil {
		return ""
	}
	return strings.TrimSpace(m.vaultRoot())
}

// diskEntriesLocked returns the user and vault skills, lowest precedence
// first, from the cached scan while it is fresh.
func (m *Manager) diskEntriesLocked() []resolvedEntry {
	vaultRoot := m.currentVaultRoot()
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	if scan := m.scan; scan != nil && scan.vaultRoot == vaultRoot {
		age := now.Sub(scan.at)
		fresh := age >= 0 && age < scanTTL
		for i := 0; fresh && i < len(scan.stamps); i++ {
			fresh = stampDir(scan.stamps[i].path) == scan.stamps[i]
		}
		if fresh {
			return scan.entries
		}
	}
	userDir := filepath.Join(m.dataDir, userSkillsDir)
	scan := &diskScan{vaultRoot: vaultRoot, at: now, stamps: []dirStamp{stampDir(userDir)}}
	if vaultRoot != "" {
		for _, meta := range []string{".edzet", legacy.VaultDir} {
			scan.stamps = append(scan.stamps,
				stampDir(filepath.Join(vaultRoot, meta)), stampDir(filepath.Join(vaultRoot, meta, "skills")))
		}
	}
	scan.entries = scanDiskSkills(userDir, SourceUser, true)
	for _, vaultSkillsDir := range slices.Backward(m.vaultSkillsDirs()) {
		scan.entries = append(scan.entries, scanDiskSkills(vaultSkillsDir, SourceVault, false)...)
	}
	for i := range scan.entries {
		scan.entries[i].stamps = skillFolderStamps(scan.entries[i].diskBase, scan.entries[i].dirName, scan.entries[i].skill.Filename)
	}
	m.scan = scan
	return scan.entries
}

// SetOwnerEnabled hides the plugin skills whose owner is turned off. A hidden
// skill disappears from listings, prompts and reads, and keeps its enabled
// state for when it shows again. User and vault skills are never hidden.
func (m *Manager) SetOwnerEnabled(enabled func(owner string) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ownerEnabled = enabled
}

// SetPluginSkills supplies the skills shipped by installed plugins. It is read
// on every lookup, so installing or removing a plugin shows at once.
func (m *Manager) SetPluginSkills(list func() []plugins.PluginSkill) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pluginSkills = list
	m.pluginScan = nil
}

func (m *Manager) hiddenLocked(owner string) bool {
	return owner != "" && m.ownerEnabled != nil && !m.ownerEnabled(owner)
}

// bundledEntryLocked returns a bundled skill whose plugin is on.
func (m *Manager) bundledEntryLocked(name string) (resolvedEntry, bool) {
	if m.bundled == nil {
		return resolvedEntry{}, false
	}
	b, ok := m.bundled.byName[name]
	if !ok || m.hiddenLocked(b.owner) {
		return resolvedEntry{}, false
	}
	return resolvedEntry{
		skill: Skill{
			Name:          b.parsed.Name,
			Description:   b.parsed.Description,
			Source:        SourceBundled,
			Enabled:       !m.disabled[name],
			License:       b.parsed.License,
			Compatibility: b.parsed.Compatibility,
			Metadata:      b.parsed.Metadata,
			DefaultFor:    slices.Clone(b.parsed.DefaultFor),
			AllowedTools:  b.parsed.AllowedTools,
			HasReferences: len(b.files) > 0,
			Filename:      b.filename,
			Owner:         b.owner,
		},
		parsed: b.parsed,
		files:  b.files,
	}, true
}

func (m *Manager) nowTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// pluginEntriesLocked loads installed plugin skills. When two plugins ship the
// same name, the first one wins. An empty name loads every skill.
func (m *Manager) pluginEntriesLocked(name string) []resolvedEntry {
	if m.pluginSkills == nil {
		return nil
	}
	sources := m.pluginSkills()
	if len(sources) == 0 {
		m.pluginScan = nil
		return nil
	}
	now := m.nowTime()
	var cached []resolvedEntry
	if scan := m.pluginScan; scan != nil && slices.Equal(scan.sources, sources) {
		age := now.Sub(scan.at)
		fresh := age >= 0 && age < scanTTL
		for i := 0; fresh && i < len(scan.stamps); i++ {
			fresh = stampDir(scan.stamps[i].path) == scan.stamps[i]
		}
		if fresh {
			cached = scan.entries
		}
	}
	if cached == nil {
		seen := make(map[string]bool, len(sources))
		seenDir := make(map[string]bool, len(sources))
		var stamps []dirStamp
		var entries []resolvedEntry
		for _, source := range sources {
			if !seenDir[source.Dir] {
				seenDir[source.Dir] = true
				stamps = append(stamps, stampDir(source.Dir))
			}
			skillDir := filepath.Join(source.Dir, source.Name)
			stamps = append(stamps, stampDir(skillDir))
			if seen[source.Name] {
				continue
			}
			entry, ok := loadDiskSkill(source.Dir, source.Name, SourcePlugin, false, true)
			if !ok {
				continue
			}
			entry.skill.Owner = source.Plugin
			entry.stamps = skillFolderStamps(entry.diskBase, entry.dirName, entry.skill.Filename)
			seen[source.Name] = true
			entries = append(entries, entry)
		}
		m.pluginScan = &pluginSkillScan{
			at:      now,
			sources: slices.Clone(sources),
			stamps:  stamps,
			entries: entries,
		}
		cached = entries
	}
	var result []resolvedEntry
	for _, entry := range cached {
		if (name != "" && entry.skill.Name != name) || m.hiddenLocked(entry.skill.Owner) {
			continue
		}
		entry.skill.Enabled = !m.disabled[entry.skill.Name]
		result = append(result, entry)
	}
	return result
}

// NewManager creates a skills manager rooted at dataDir. vaultRoot may return
// the currently open vault path (or empty string if none is open).
func NewManager(dataDir string, vaultRoot func() string, onChange func(ChangedEvent)) *Manager {
	return &Manager{
		dataDir:   dataDir,
		vaultRoot: vaultRoot,
		onChange:  onChange,
		disabled:  map[string]bool{},
		bundled:   builtins(),
	}
}

func modelErrNotFound() model.ErrorCode { return model.ErrNotFound }

// List returns all effective skills (vault overrides user overrides plugins),
// sorted by name.
func (m *Manager) List() ([]Skill, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureStateLocked(); err != nil {
		return nil, err
	}
	entries := m.resolveAllLocked()
	result := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.skill)
	}
	return result, nil
}

// EnabledSkills returns only currently enabled skills for Level-1 prompt injection.
func (m *Manager) EnabledSkills() ([]Skill, error) {
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	out := make([]Skill, 0, len(all))
	for _, item := range all {
		if item.Enabled {
			out = append(out, item)
		}
	}
	return out, nil
}

// DefaultSkillsForKind returns the sorted names of currently enabled skills
// whose DefaultFor includes kind (matched case-insensitively). Disabled skills
// are never returned.
func (m *Manager) DefaultSkillsForKind(kind string) []string {
	needle := strings.ToLower(strings.TrimSpace(kind))
	if needle == "" {
		return nil
	}
	enabled, err := m.EnabledSkills()
	if err != nil {
		return nil
	}
	var out []string
	for _, item := range enabled {
		if slices.Contains(item.DefaultFor, needle) {
			out = append(out, item.Name)
		}
	}
	slices.Sort(out)
	return out
}

// Get returns Level-2 skill detail (metadata, Markdown body, full raw document,
// and companion files).
func (m *Manager) Get(name string) (SkillDetail, error) {
	if !ValidName(name) {
		return SkillDetail{}, invalid("invalid skill name")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureStateLocked(); err != nil {
		return SkillDetail{}, err
	}
	entry, ok := m.resolveOneLocked(name)
	if !ok {
		return SkillDetail{}, failure(model.ErrNotFound, "skill not found")
	}
	files := slices.Clone(entry.files)
	if files == nil {
		files = []SkillFile{}
	}
	return SkillDetail{
		Skill: entry.skill,
		Body:  entry.parsed.Body,
		Raw:   entry.parsed.Raw,
		Files: files,
	}, nil
}

// ReadFile returns Level-3 companion file content under references/ or assets/,
// confined strictly via os.Root (or embed.FS for bundled skills).
func (m *Manager) ReadFile(name, relPath string) (string, error) {
	if !ValidName(name) {
		return "", invalid("invalid skill name")
	}
	if !validCompanionPath(relPath) {
		return "", invalid("skill file path must be a relative path inside references/ or assets/")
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
	if entry.skill.Source == SourceBundled {
		return m.bundled.readCompanion(name, relPath)
	}
	return readDiskCompanion(entry.diskBase, entry.dirName, relPath)
}

// Toggle enables or disables any discovered skill (bundled, user, or vault)
// and persists the disabled state.
func (m *Manager) Toggle(name string, enabled bool) (Skill, error) {
	if !ValidName(name) {
		return Skill{}, invalid("invalid skill name")
	}
	m.mu.Lock()
	if err := m.ensureStateLocked(); err != nil {
		m.mu.Unlock()
		return Skill{}, err
	}
	entry, ok := m.resolveOneLocked(name)
	if !ok {
		m.mu.Unlock()
		return Skill{}, failure(model.ErrNotFound, "skill not found")
	}
	m.invalidateLocked()
	if enabled {
		delete(m.disabled, name)
	} else {
		m.disabled[name] = true
	}
	if err := m.saveStateLocked(); err != nil {
		m.mu.Unlock()
		return Skill{}, err
	}
	entry.skill.Enabled = enabled
	m.mu.Unlock()
	m.emit(ChangedEvent{Operation: "toggle", Name: name})
	return entry.skill, nil
}

// Create creates a new user skill in <dataDir>/skills/<name>/SKILL.md.
func (m *Manager) Create(in CreateInput) (SkillDetail, error) {
	raw, name, err := prepareSkillContent(in.Name, in.Description, in.Body, in.Raw, in.License, in.Compatibility, in.Metadata, in.AllowedTools)
	if err != nil {
		return SkillDetail{}, err
	}
	m.mu.Lock()
	if err := m.ensureStateLocked(); err != nil {
		m.mu.Unlock()
		return SkillDetail{}, err
	}
	m.invalidateLocked()
	userDir := filepath.Join(m.dataDir, userSkillsDir)
	if err := os.MkdirAll(userDir, 0755); err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not prepare skills directory")
	}
	root, err := os.OpenRoot(userDir)
	if err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not open skills directory")
	}
	defer root.Close()
	if _, err := root.Lstat(name); err == nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrConflict, "a user skill with that name already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not inspect skills directory")
	}
	if err := root.Mkdir(name, 0755); err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not create skill directory")
	}
	skillRoot, err := root.OpenRoot(name)
	if err != nil {
		_ = root.Remove(name)
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not open new skill directory")
	}
	defer skillRoot.Close()
	if err := writeRootFile(skillRoot, DefaultFilename, []byte(raw)); err != nil {
		_ = root.Remove(name)
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not write SKILL.md")
	}
	delete(m.disabled, name)
	_ = m.saveStateLocked()
	entry, ok := m.resolveOneLocked(name)
	m.mu.Unlock()
	if !ok {
		return SkillDetail{}, failure(model.ErrUnavailable, "created skill could not be loaded")
	}
	m.emit(ChangedEvent{Operation: "create", Name: name})
	return detailFromEntry(entry), nil
}

// Update replaces the SKILL.md / skills.md document of an existing user skill.
func (m *Manager) Update(in UpdateInput) (SkillDetail, error) {
	if !ValidName(in.Name) {
		return SkillDetail{}, invalid("invalid skill name")
	}
	m.mu.Lock()
	if err := m.ensureStateLocked(); err != nil {
		m.mu.Unlock()
		return SkillDetail{}, err
	}
	m.invalidateLocked()
	userDir := filepath.Join(m.dataDir, userSkillsDir)
	existing, ok := loadDiskSkill(userDir, in.Name, SourceUser, true, !m.disabled[in.Name])
	if !ok {
		// Distinguish bundled/vault read-only skill vs truly missing skill.
		if resolved, found := m.resolveOneLocked(in.Name); found && resolved.skill.Source != SourceUser {
			m.mu.Unlock()
			return SkillDetail{}, invalid("only user skills can be edited directly")
		}
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrNotFound, "user skill not found")
	}
	desc := in.Description
	body := in.Body
	license := in.License
	compat := in.Compatibility
	meta := in.Metadata
	allowed := in.AllowedTools
	if in.Raw == "" {
		if strings.TrimSpace(desc) == "" {
			desc = existing.parsed.Description
		}
		if body == "" {
			body = existing.parsed.Body
		}
		if license == "" {
			license = existing.parsed.License
		}
		if compat == "" {
			compat = existing.parsed.Compatibility
		}
		if meta == nil {
			meta = existing.parsed.Metadata
		}
		if allowed == nil {
			allowed = existing.parsed.AllowedTools
		}
	}
	raw, name, err := prepareSkillContent(in.Name, desc, body, in.Raw, license, compat, meta, allowed)
	if err != nil {
		m.mu.Unlock()
		return SkillDetail{}, err
	}
	root, err := os.OpenRoot(userDir)
	if err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not open skills directory")
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		m.mu.Unlock()
		return SkillDetail{}, invalid("user skill folder is not a regular directory")
	}
	skillRoot, err := root.OpenRoot(name)
	if err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not open skill directory")
	}
	defer skillRoot.Close()
	filename := existing.skill.Filename
	if filename == "" {
		filename = DefaultFilename
	}
	if err := writeRootFile(skillRoot, filename, []byte(raw)); err != nil {
		m.mu.Unlock()
		return SkillDetail{}, failure(model.ErrUnavailable, "could not update skill file")
	}
	entry, ok := m.resolveOneLocked(name)
	m.mu.Unlock()
	if !ok {
		return SkillDetail{}, failure(model.ErrUnavailable, "updated skill could not be loaded")
	}
	m.emit(ChangedEvent{Operation: "update", Name: name})
	return detailFromEntry(entry), nil
}

// Delete removes a user skill from <dataDir>/skills/<name>. Bundled and vault
// skills cannot be deleted.
func (m *Manager) Delete(name string) error {
	if !ValidName(name) {
		return invalid("invalid skill name")
	}
	m.mu.Lock()
	if err := m.ensureStateLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	m.invalidateLocked()
	userDir := filepath.Join(m.dataDir, userSkillsDir)
	if _, ok := loadDiskSkill(userDir, name, SourceUser, true, true); !ok {
		if resolved, found := m.resolveOneLocked(name); found && resolved.skill.Source != SourceUser {
			m.mu.Unlock()
			return invalid("only user skills can be deleted")
		}
		m.mu.Unlock()
		return failure(model.ErrNotFound, "user skill not found")
	}
	root, err := os.OpenRoot(userDir)
	if err != nil {
		m.mu.Unlock()
		return failure(model.ErrUnavailable, "could not open skills directory")
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		m.mu.Unlock()
		return invalid("user skill folder is not a regular directory")
	}
	if err := removeRootTree(root, name); err != nil {
		m.mu.Unlock()
		return failure(model.ErrUnavailable, "could not delete skill directory")
	}
	// If no bundled/vault fallback remains, clean up any saved disabled flag.
	// A bundled skill hidden by its turned-off plugin keeps the flag too.
	_, isBundled := m.bundled.byName[name]
	if _, stillExists := m.resolveOneLocked(name); !stillExists && !isBundled {
		delete(m.disabled, name)
		_ = m.saveStateLocked()
	}
	m.mu.Unlock()
	m.emit(ChangedEvent{Operation: "delete", Name: name})
	return nil
}

// Reload re-reads persisted toggle state from disk and re-scans all sources.
func (m *Manager) Reload() ([]Skill, error) {
	m.mu.Lock()
	m.stateLoaded = false
	m.invalidateLocked()
	if err := m.ensureStateLocked(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	entries := m.resolveAllLocked()
	result := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		result = append(result, entry.skill)
	}
	m.mu.Unlock()
	m.emit(ChangedEvent{Operation: "reload"})
	return result, nil
}

func (m *Manager) emit(event ChangedEvent) {
	if m.onChange != nil {
		m.onChange(event)
	}
}

func (m *Manager) ensureStateLocked() error {
	if m.stateLoaded {
		return nil
	}
	m.disabled = map[string]bool{}
	path := filepath.Join(m.dataDir, stateFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		m.stateLoaded = true
		return nil
	}
	if err != nil {
		return failure(model.ErrUnavailable, "could not read skills state")
	}
	var state stateFile
	if err := json.Unmarshal(data, &state); err == nil && state.Disabled != nil {
		for k, v := range state.Disabled {
			if v && ValidName(k) {
				m.disabled[k] = true
			}
		}
	}
	m.stateLoaded = true
	return nil
}

func (m *Manager) saveStateLocked() error {
	if err := os.MkdirAll(m.dataDir, 0755); err != nil {
		return failure(model.ErrUnavailable, "could not prepare Edzet data directory")
	}
	disabled := map[string]bool{}
	for k, v := range m.disabled {
		if v && ValidName(k) {
			disabled[k] = true
		}
	}
	data, err := json.MarshalIndent(stateFile{Version: 1, Disabled: disabled}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(m.dataDir, ".skills-state-*")
	if err != nil {
		return failure(model.ErrUnavailable, "could not write skills state")
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return failure(model.ErrUnavailable, "could not secure skills state")
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return failure(model.ErrUnavailable, "could not write skills state")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return failure(model.ErrUnavailable, "could not sync skills state")
	}
	if err := tmp.Close(); err != nil {
		return failure(model.ErrUnavailable, "could not close skills state")
	}
	if err := os.Rename(tmp.Name(), filepath.Join(m.dataDir, stateFileName)); err != nil {
		return failure(model.ErrUnavailable, "could not save skills state")
	}
	return nil
}

// resolveAllLocked collects skills with precedence:
// vault > user > bundled > installed plugin.
func (m *Manager) resolveAllLocked() []resolvedEntry {
	byName := map[string]resolvedEntry{}

	// 1. Plugin skills (lowest precedence, enabled unless disabled).
	for _, entry := range m.pluginEntriesLocked("") {
		byName[entry.skill.Name] = entry
	}
	if m.bundled != nil {
		for _, name := range m.bundled.names {
			if entry, ok := m.bundledEntryLocked(name); ok {
				byName[name] = entry
			}
		}
	}

	// 2. User skills (<dataDir>/skills/), then 3. vault skills
	// (<vaultRoot>/.edzet/skills/, plus the earlier folder). The scan is
	// shared, so the enabled state is applied to a copy.
	for _, entry := range m.diskEntriesLocked() {
		entry.skill.Enabled = !m.disabled[entry.skill.Name]
		byName[entry.skill.Name] = entry
	}

	out := make([]resolvedEntry, 0, len(byName))
	for _, entry := range byName {
		out = append(out, entry)
	}
	slices.SortFunc(out, func(a, b resolvedEntry) int {
		return strings.Compare(a.skill.Name, b.skill.Name)
	})
	return out
}

func (m *Manager) resolveOneLocked(name string) (resolvedEntry, bool) {
	// Check highest precedence first: vault -> user -> bundled -> plugin.
	// Reuse the cached disk scan (lowest precedence first) by scanning backwards
	// so vault overrides user without opening os.Root on every turn.
	for _, entry := range slices.Backward(m.diskEntriesLocked()) {
		if entry.skill.Name == name {
			if len(entry.stamps) > 0 && !stampsMatch(entry.stamps) {
				m.scan = nil
				if fresh, ok := loadDiskSkill(entry.diskBase, entry.dirName, entry.skill.Source, entry.skill.Editable, !m.disabled[name]); ok {
					return fresh, true
				}
				break
			}
			entry.skill.Enabled = !m.disabled[name]
			return entry, true
		}
	}
	if entry, found := m.bundledEntryLocked(name); found {
		return entry, true
	}
	if entries := m.pluginEntriesLocked(name); len(entries) > 0 {
		entry := entries[0]
		if len(entry.stamps) > 0 && !stampsMatch(entry.stamps) {
			m.pluginScan = nil
			if fresh, ok := loadDiskSkill(entry.diskBase, entry.dirName, SourcePlugin, false, !m.disabled[name]); ok {
				fresh.skill.Owner = entry.skill.Owner
				return fresh, true
			}
		}
		return entry, true
	}
	return resolvedEntry{}, false
}

// vaultSkillsDirs lists the open vault's skill folders, highest precedence
// first. Skills left in the folder older versions used stay available.
func (m *Manager) vaultSkillsDirs() []string {
	if m.vaultRoot == nil {
		return nil
	}
	rootPath := strings.TrimSpace(m.vaultRoot())
	if rootPath == "" {
		return nil
	}
	var dirs []string
	for _, meta := range []string{".edzet", legacy.VaultDir} {
		if dir, ok := safeVaultSkillsDir(rootPath, meta); ok {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// safeVaultSkillsDir verifies <vaultRoot>/<meta>/skills exists as real
// non-symlink directories confined inside vaultRoot using os.Root.
func safeVaultSkillsDir(vaultPath, meta string) (string, bool) {
	root, err := os.OpenRoot(vaultPath)
	if err != nil {
		return "", false
	}
	defer root.Close()
	info, err := root.Lstat(meta)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	metaRoot, err := root.OpenRoot(meta)
	if err != nil {
		return "", false
	}
	defer metaRoot.Close()
	sInfo, err := metaRoot.Lstat("skills")
	if err != nil || !sInfo.IsDir() || sInfo.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	return filepath.Join(vaultPath, meta, "skills"), true
}

// scanDiskSkills loads every skill folder in baseDir through one os.Root.
func scanDiskSkills(baseDir string, source Source, editable bool) []resolvedEntry {
	info, err := os.Lstat(baseDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	baseRoot, err := os.OpenRoot(baseDir)
	if err != nil {
		return nil
	}
	defer baseRoot.Close()
	dirEntries, err := fs.ReadDir(baseRoot.FS(), ".")
	if err != nil {
		return nil
	}
	var results []resolvedEntry
	for _, de := range dirEntries {
		if len(results) >= maxListed {
			break
		}
		name := de.Name()
		if !ValidName(name) || !de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			continue
		}
		if entry, ok := loadDiskSkillFromRoot(baseRoot, baseDir, name, source, editable, true); ok {
			results = append(results, entry)
		}
	}
	return results
}

func loadDiskSkill(baseDir, name string, source Source, editable, enabled bool) (resolvedEntry, bool) {
	if !ValidName(name) {
		return resolvedEntry{}, false
	}
	baseRoot, err := os.OpenRoot(baseDir)
	if err != nil {
		return resolvedEntry{}, false
	}
	defer baseRoot.Close()
	return loadDiskSkillFromRoot(baseRoot, baseDir, name, source, editable, enabled)
}

// loadDiskSkillFromRoot loads one skill folder confined to baseRoot, the
// opened baseDir.
func loadDiskSkillFromRoot(baseRoot *os.Root, baseDir, name string, source Source, editable, enabled bool) (resolvedEntry, bool) {
	if !ValidName(name) {
		return resolvedEntry{}, false
	}
	info, err := baseRoot.Lstat(name)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return resolvedEntry{}, false
	}
	skillRoot, err := baseRoot.OpenRoot(name)
	if err != nil {
		return resolvedEntry{}, false
	}
	defer skillRoot.Close()

	docName, raw, err := readDiskSkillDoc(skillRoot)
	if err != nil {
		return resolvedEntry{}, false
	}
	parsed, err := parseSkillDocument(raw)
	if err != nil || parsed.Name != name {
		return resolvedEntry{}, false
	}
	files := listDiskCompanionFiles(skillRoot)
	return resolvedEntry{
		skill: Skill{
			Name:          parsed.Name,
			Description:   parsed.Description,
			Source:        source,
			Enabled:       enabled,
			Editable:      editable,
			License:       parsed.License,
			Compatibility: parsed.Compatibility,
			Metadata:      parsed.Metadata,
			DefaultFor:    slices.Clone(parsed.DefaultFor),
			AllowedTools:  parsed.AllowedTools,
			HasReferences: len(files) > 0,
			Filename:      docName,
		},
		parsed:   parsed,
		files:    files,
		diskBase: baseDir,
		dirName:  name,
	}, true
}

func readDiskSkillDoc(skillRoot *os.Root) (string, string, error) {
	entries, err := fs.ReadDir(skillRoot.FS(), ".")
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
	info, err := skillRoot.Lstat(best)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return "", "", invalid("skill document must be a regular file")
	}
	if info.Size() > MaxFileBytes {
		return "", "", invalid("skill document exceeds 256 KiB")
	}
	f, err := skillRoot.Open(best)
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

func listDiskCompanionFiles(skillRoot *os.Root) []SkillFile {
	var files []SkillFile
	for _, sub := range []string{"references", "assets"} {
		info, err := skillRoot.Lstat(sub)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		walkDiskSubdir(skillRoot, sub, &files)
	}
	slices.SortFunc(files, func(a, b SkillFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return files
}

func walkDiskSubdir(skillRoot *os.Root, relDir string, out *[]SkillFile) {
	if len(*out) >= maxListed {
		return
	}
	entries, err := fs.ReadDir(skillRoot.FS(), relDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if len(*out) >= maxListed {
			return
		}
		child := relDir + "/" + entry.Name()
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		info, err := skillRoot.Lstat(child)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.IsDir() {
			walkDiskSubdir(skillRoot, child, out)
			continue
		}
		if info.Mode().IsRegular() && validCompanionPath(child) {
			*out = append(*out, SkillFile{Path: child, Size: info.Size()})
		}
	}
}

func readDiskCompanion(baseDir, skillName, relPath string) (string, error) {
	baseRoot, err := os.OpenRoot(baseDir)
	if err != nil {
		return "", failure(model.ErrUnavailable, "skills directory is unavailable")
	}
	defer baseRoot.Close()
	dirInfo, err := baseRoot.Lstat(skillName)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", failure(model.ErrNotFound, "skill not found")
	}
	skillRoot, err := baseRoot.OpenRoot(skillName)
	if err != nil {
		return "", failure(model.ErrUnavailable, "skill directory is unavailable")
	}
	defer skillRoot.Close()

	// Check every path segment via Lstat to reject symlinks anywhere along the path.
	segments := strings.Split(relPath, "/")
	prefix := ""
	for i, seg := range segments {
		if prefix == "" {
			prefix = seg
		} else {
			prefix += "/" + seg
		}
		info, err := skillRoot.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			return "", failure(model.ErrNotFound, "skill file not found")
		}
		if err != nil {
			return "", failure(model.ErrUnavailable, "could not inspect skill file")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", invalid("skill file path cannot traverse symlinks")
		}
		if i < len(segments)-1 {
			if !info.IsDir() {
				return "", invalid("skill file path is invalid")
			}
		} else {
			if !info.Mode().IsRegular() {
				return "", invalid("skill file must be a regular file")
			}
			if info.Size() > MaxFileBytes {
				return "", invalid("skill file exceeds 256 KiB")
			}
		}
	}
	f, err := skillRoot.Open(relPath)
	if err != nil {
		return "", failure(model.ErrNotFound, "skill file not found")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return "", failure(model.ErrUnavailable, "could not read skill file")
	}
	text := string(data)
	if err := validateTextContent(text, "skill file"); err != nil {
		return "", err
	}
	return text, nil
}

func prepareSkillContent(name, description, body, raw, license, compatibility string, metadata map[string]string, allowedTools []string) (string, string, error) {
	if strings.TrimSpace(raw) != "" {
		parsed, err := parseSkillDocument(raw)
		if err != nil {
			return "", "", err
		}
		if name != "" && parsed.Name != name {
			return "", "", invalid("frontmatter name %q does not match skill name %q", parsed.Name, name)
		}
		return parsed.Raw, parsed.Name, nil
	}
	rendered, err := renderSkillDocument(name, description, license, compatibility, metadata, allowedTools, body)
	if err != nil {
		return "", "", err
	}
	return rendered, strings.TrimSpace(name), nil
}

func writeRootFile(root *os.Root, filename string, data []byte) error {
	f, err := root.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// removeRootTree removes a directory tree confined inside root without
// following symlinks.
func removeRootTree(root *os.Root, rel string) error {
	info, err := root.Lstat(rel)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return root.Remove(rel)
	}
	entries, err := fs.ReadDir(root.FS(), rel)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := removeRootTree(root, rel+"/"+entry.Name()); err != nil {
			return err
		}
	}
	return root.Remove(rel)
}

func detailFromEntry(entry resolvedEntry) SkillDetail {
	files := slices.Clone(entry.files)
	if files == nil {
		files = []SkillFile{}
	}
	return SkillDetail{
		Skill: entry.skill,
		Body:  entry.parsed.Body,
		Raw:   entry.parsed.Raw,
		Files: files,
	}
}
