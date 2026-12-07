package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"fusedocs/internal/model"
)

const (
	// Changed is the desktop event emitted after the registry changes.
	Changed          = "plugins:changed"
	registryName     = "plugins.json"
	managedDirectory = "plugins"
	maxSettingsBytes = 256 << 10
	timestampFormat  = "2006-01-02T15:04:05.000Z"
)

type SourceKind string

// HTMLDesign is the built-in plugin that owns the HTML Design feature: the
// HTML preview and CSS editor, Design with AI, designed PDF exports, the saved
// design in HTML exports, its MCP tools and its Agent Skill. Disabling it
// hides all of that and keeps the saved designs.
const HTMLDesign = "html-design"

// HTMLDesignSkill is the bundled Agent Skill that belongs to HTML Design.
const HTMLDesignSkill = "document-designer"

// enabledByDefault lists the built-in plugins that start enabled, both in a
// new registry and in an existing one that has not seen them yet.
var enabledByDefault = map[string]bool{HTMLDesign: true}

const (
	// SourceBundled plugins ship inside the FuseDocs binary and cannot be
	// removed. They start disabled unless enabledByDefault lists them.
	SourceBundled SourceKind = "bundled"
	// SourceCustom plugins were written inside FuseDocs, usually by AI chat,
	// and live in the managed plugins folder.
	SourceCustom SourceKind = "custom"
	SourceGitHub SourceKind = "github"
	SourceLocal  SourceKind = "local"
)

// Plugin describes one registered plugin. Manifest fields are refreshed from
// disk whenever the registry is listed so a linked local folder stays current.
type Plugin struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Version     string     `json:"version"`
	Description string     `json:"description"`
	Author      string     `json:"author"`
	Entry       string     `json:"entry"`
	Styles      []string   `json:"styles"`
	Permissions []string   `json:"permissions"`
	Source      SourceKind `json:"source"`
	// Repo is owner/repo for GitHub plugins and empty for local ones.
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	// Commit is the checked-out commit of a GitHub plugin.
	Commit string `json:"commit"`
	// Path is the plugin root: a FuseDocs-managed directory for GitHub and
	// custom plugins, the user's own linked folder for local ones, and empty
	// for bundled plugins, which are served from the binary.
	Path        string `json:"path"`
	Enabled     bool   `json:"enabled"`
	InstalledAt string `json:"installedAt"`
	UpdatedAt   string `json:"updatedAt"`
	// Revision increases on every update or reload and busts the webview's
	// module cache.
	Revision int `json:"revision"`
	// Error reports a manifest that can no longer be loaded. It is not persisted.
	Error string `json:"error"`
}

// ChangedEvent tells open views which plugin changed and how.
type ChangedEvent struct {
	Operation string `json:"operation"`
	PluginID  string `json:"pluginId"`
}

type record struct {
	Plugin   Plugin          `json:"plugin"`
	Settings json.RawMessage `json:"settings,omitempty"`
}

type registryFile struct {
	Version int      `json:"version"`
	Plugins []record `json:"plugins"`
}

// Manager owns the plugin registry of one FuseDocs data directory. The
// workspace owner process holds the only Manager for that directory.
type Manager struct {
	dir      string
	onChange func(ChangedEvent)

	mu      sync.Mutex
	loaded  bool
	records []record
	// bundled holds the built-in plugins. Tests may replace it before first use.
	bundled *bundledSet

	// The catalog of tools that enabled plugins expose to AI chat, and the
	// calls waiting for the webview to answer. See tools.go.
	toolMu       sync.Mutex
	tools        []Tool
	dispatchTool func(ToolCallEvent)
	pendingCalls map[string]chan toolOutcome
	toolTimeout  time.Duration

	// Overridable in tests so the clone flow runs against a local bare repo.
	remoteURL func(owner, repo string) string
	now       func() time.Time
}

// NewManager uses dir as the FuseDocs data directory. onChange may be nil.
func NewManager(dir string, onChange func(ChangedEvent)) *Manager {
	return &Manager{dir: dir, onChange: onChange, remoteURL: githubURL, now: time.Now,
		bundled: builtins(), pendingCalls: map[string]chan toolOutcome{}, toolTimeout: toolCallTimeout}
}

func failure(code model.ErrorCode, message string) error {
	return &model.Error{Code: code, Message: message}
}

func (m *Manager) pluginsDir() string { return filepath.Join(m.dir, managedDirectory) }

func (m *Manager) timestamp() string { return m.now().UTC().Format(timestampFormat) }

// managed reports whether FuseDocs owns the plugin's files under its plugins folder.
func (k SourceKind) managed() bool { return k == SourceGitHub || k == SourceCustom }

// load reads the registry once. A missing file is an empty registry. Bundled
// plugins the registry does not know yet are added, enabled only when they
// are listed in enabledByDefault.
func (m *Manager) load() error {
	if m.loaded {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(m.dir, registryName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return failure(model.ErrUnavailable, "plugin registry could not be read")
	}
	var file registryFile
	if err == nil {
		if err := json.Unmarshal(data, &file); err != nil || file.Version != 1 {
			return failure(model.ErrUnavailable, "plugin registry is damaged")
		}
	}
	m.records = m.records[:0]
	for _, item := range file.Plugins {
		// Drop entries that could not have been written by this package.
		if !ValidID(item.Plugin.ID) || m.find(item.Plugin.ID) >= 0 || !m.validRecord(item.Plugin) {
			continue
		}
		item.Plugin.Error = ""
		m.records = append(m.records, item)
	}
	for _, id := range m.bundled.list() {
		// A plugin the user installed under the same id keeps its place.
		if m.find(id) < 0 {
			now := m.timestamp()
			m.records = append(m.records, record{Plugin: Plugin{ID: id, Source: SourceBundled, Enabled: enabledByDefault[id],
				InstalledAt: now, UpdatedAt: now, Revision: 1}})
		}
	}
	m.loaded = true
	return nil
}

func (m *Manager) validRecord(plugin Plugin) bool {
	switch plugin.Source {
	case SourceBundled:
		return plugin.Path == "" && m.bundled.has(plugin.ID)
	case SourceGitHub, SourceCustom:
		return plugin.Path == filepath.Join(m.pluginsDir(), plugin.ID)
	case SourceLocal:
		return filepath.IsAbs(plugin.Path)
	}
	return false
}

func (m *Manager) save() error {
	if err := os.MkdirAll(m.dir, 0700); err != nil {
		return failure(model.ErrUnavailable, "plugin registry could not be saved")
	}
	file := registryFile{Version: 1, Plugins: make([]record, len(m.records))}
	for i, item := range m.records {
		item.Plugin.Error = ""
		file.Plugins[i] = item
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return failure(model.ErrUnavailable, "plugin registry could not be saved")
	}
	temporary, err := os.CreateTemp(m.dir, ".plugins-*")
	if err != nil {
		return failure(model.ErrUnavailable, "plugin registry could not be saved")
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.Write(data)
	if err == nil {
		err = temporary.Sync()
	}
	if err = errors.Join(err, temporary.Close()); err == nil {
		err = os.Rename(temporary.Name(), filepath.Join(m.dir, registryName))
	}
	if err != nil {
		return failure(model.ErrUnavailable, "plugin registry could not be saved")
	}
	return nil
}

func (m *Manager) find(id string) int {
	return slices.IndexFunc(m.records, func(item record) bool { return item.Plugin.ID == id })
}

func (m *Manager) lookup(id string) (int, error) {
	if err := m.load(); err != nil {
		return -1, err
	}
	index := m.find(id)
	if index < 0 {
		return -1, failure(model.ErrNotFound, "plugin is not installed")
	}
	return index, nil
}

func (m *Manager) notify(operation, id string) {
	if m.onChange != nil {
		m.onChange(ChangedEvent{Operation: operation, PluginID: id})
	}
}

// manifest reads a plugin's manifest from its folder or from the binary.
func (m *Manager) manifest(plugin Plugin) (Manifest, error) {
	if plugin.Source == SourceBundled {
		return m.bundled.manifest(plugin.ID)
	}
	return ReadManifest(plugin.Path)
}

// view refreshes the manifest fields from disk without touching the registry.
func (m *Manager) view(plugin Plugin) Plugin {
	manifest, err := m.manifest(plugin)
	switch {
	case err != nil:
		plugin.Error = err.Error()
	case manifest.ID != plugin.ID:
		plugin.Error = "the plugin folder now declares a different id: " + manifest.ID
	default:
		plugin.apply(manifest)
	}
	if plugin.Styles == nil {
		plugin.Styles = []string{}
	}
	if plugin.Permissions == nil {
		plugin.Permissions = []string{}
	}
	return plugin
}

func (p *Plugin) apply(manifest Manifest) {
	p.ID, p.Name, p.Version = manifest.ID, manifest.Name, manifest.Version
	p.Description, p.Author, p.Entry = manifest.Description, manifest.Author, manifest.Entry
	p.Styles, p.Permissions = manifest.Styles, manifest.Permissions
}

// List returns every registered plugin in install order.
func (m *Manager) List() ([]Plugin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return nil, err
	}
	result := make([]Plugin, len(m.records))
	for i, item := range m.records {
		result[i] = m.view(item.Plugin)
	}
	return result, nil
}

// Get returns one registered plugin.
func (m *Manager) Get(id string) (Plugin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return Plugin{}, err
	}
	return m.view(m.records[index].Plugin), nil
}

// AddLocal links a folder on disk. The folder is never copied, modified or
// deleted, so its author can keep editing it and reload.
func (m *Manager) AddLocal(folder string) (Plugin, error) {
	if strings.TrimSpace(folder) == "" {
		return Plugin{}, invalid("choose a plugin folder")
	}
	absolute, err := filepath.Abs(folder)
	if err != nil {
		return Plugin{}, invalid("plugin folder is unavailable")
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return Plugin{}, invalid("plugin folder is unavailable")
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return Plugin{}, invalid("a plugin folder is required")
	}
	manifest, err := ReadManifest(resolved)
	if err != nil {
		return Plugin{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	if m.find(manifest.ID) >= 0 {
		return Plugin{}, failure(model.ErrConflict, "a plugin with id "+manifest.ID+" is already installed")
	}
	now := m.timestamp()
	plugin := Plugin{Source: SourceLocal, Path: resolved, Enabled: true, InstalledAt: now, UpdatedAt: now, Revision: 1}
	plugin.apply(manifest)
	if err := m.insert(plugin); err != nil {
		return Plugin{}, err
	}
	m.notify("add", plugin.ID)
	return plugin, nil
}

func (m *Manager) insert(plugin Plugin) error {
	m.records = append(m.records, record{Plugin: plugin})
	if err := m.save(); err != nil {
		m.records = m.records[:len(m.records)-1]
		return err
	}
	return nil
}

// SetEnabled turns a plugin on or off without touching its files.
func (m *Manager) SetEnabled(id string, enabled bool) (Plugin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return Plugin{}, err
	}
	previous := m.records[index].Plugin
	if previous.Enabled != enabled {
		m.records[index].Plugin.Enabled = enabled
		m.records[index].Plugin.UpdatedAt = m.timestamp()
		m.records[index].Plugin.Revision++
		if err := m.save(); err != nil {
			m.records[index].Plugin = previous
			return Plugin{}, err
		}
		operation := "disable"
		if enabled {
			operation = "enable"
		}
		m.notify(operation, id)
	}
	return m.view(m.records[index].Plugin), nil
}

// Update fetches a GitHub plugin again. For every other source it re-reads
// the manifest and bumps the revision so the webview loads the files afresh.
// The registry lock is released while the network fetch runs.
func (m *Manager) Update(ctx context.Context, id string) (Plugin, error) {
	current, err := m.Get(id)
	if err != nil {
		return Plugin{}, err
	}
	var manifest Manifest
	var clone *staged
	if current.Source != SourceGitHub {
		if manifest, err = m.manifest(current); err != nil {
			return Plugin{}, err
		}
		if manifest.ID != id {
			return Plugin{}, invalid("the plugin folder now declares a different id: %s", manifest.ID)
		}
	} else {
		if clone, err = m.refetch(ctx, current); err != nil {
			return Plugin{}, err
		}
		defer m.discard(clone)
		manifest = clone.manifest
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return Plugin{}, err
	}
	previous := m.records[index].Plugin
	if previous.Source != current.Source || previous.Path != current.Path {
		return Plugin{}, failure(model.ErrConflict, "plugin changed while it was updating")
	}
	plugin := previous
	if clone != nil {
		if err := m.promote(clone); err != nil {
			return Plugin{}, err
		}
		plugin.Commit = clone.commit
	}
	plugin.apply(manifest)
	plugin.UpdatedAt = m.timestamp()
	plugin.Revision++
	m.records[index].Plugin = plugin
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return Plugin{}, err
	}
	m.notify("update", id)
	return plugin, nil
}

// Remove unregisters a plugin. Only the managed directory of a GitHub or
// custom plugin under the FuseDocs plugins folder is deleted. A linked local
// folder is left alone, and a bundled plugin can only be disabled.
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return err
	}
	plugin := m.records[index].Plugin
	if plugin.Source == SourceBundled {
		return failure(model.ErrValidation, "built-in plugins cannot be removed; disable the plugin instead")
	}
	if plugin.Source.managed() {
		if err := m.removeManaged(plugin); err != nil {
			return err
		}
	}
	previous := slices.Clone(m.records)
	m.records = slices.Delete(m.records, index, index+1)
	if err := m.save(); err != nil {
		m.records = previous
		return err
	}
	m.notify("remove", id)
	return nil
}

// removeManaged deletes <data>/plugins/<id> and nothing else. The removal runs
// inside an os.Root for the plugins folder, so it cannot follow a symlink out.
func (m *Manager) removeManaged(plugin Plugin) error {
	if !ValidID(plugin.ID) || plugin.Path != filepath.Join(m.pluginsDir(), plugin.ID) {
		return failure(model.ErrValidation, "plugin directory is not managed by FuseDocs")
	}
	root, err := m.openManaged()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.RemoveAll(plugin.ID); err != nil {
		return failure(model.ErrUnavailable, "plugin directory could not be removed")
	}
	return nil
}

// openManaged opens the FuseDocs-owned plugins folder, refusing a symlink.
func (m *Manager) openManaged() (*os.Root, error) {
	info, err := os.Lstat(m.pluginsDir())
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, failure(model.ErrUnavailable, "FuseDocs plugins folder must be a real directory")
	}
	root, err := os.OpenRoot(m.pluginsDir())
	if err != nil {
		return nil, failure(model.ErrUnavailable, "FuseDocs plugins folder is unavailable")
	}
	return root, nil
}

// GetSettings returns the key-value settings a plugin stored.
func (m *Manager) GetSettings(id string) (map[string]any, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return nil, err
	}
	settings := map[string]any{}
	if raw := m.records[index].Settings; len(raw) > 0 {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, failure(model.ErrUnavailable, "plugin settings are damaged")
		}
	}
	return settings, nil
}

// SetSettings replaces a plugin's settings with a JSON object.
func (m *Manager) SetSettings(id string, settings map[string]any) (map[string]any, error) {
	if settings == nil {
		settings = map[string]any{}
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, invalid("plugin settings must be JSON values")
	}
	if len(raw) > maxSettingsBytes {
		return nil, invalid("plugin settings exceed 256 KiB")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return nil, err
	}
	previous := m.records[index].Settings
	m.records[index].Settings = raw
	if err := m.save(); err != nil {
		m.records[index].Settings = previous
		return nil, err
	}
	return settings, nil
}

// enabled returns the registration of an enabled plugin.
func (m *Manager) enabled(id string) (Plugin, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.load() != nil {
		return Plugin{}, false
	}
	index := m.find(id)
	if index < 0 || !m.records[index].Plugin.Enabled {
		return Plugin{}, false
	}
	return m.records[index].Plugin, true
}

// IsEnabled reports whether a registered plugin is turned on. A nil Manager
// stands for the defaults, so callers without a registry keep the built-in
// features that start enabled.
func (m *Manager) IsEnabled(id string) bool {
	if m == nil {
		return enabledByDefault[id]
	}
	_, ok := m.enabled(id)
	return ok
}

// HTMLDesignEnabled reports whether the HTML Design plugin is on.
func (m *Manager) HTMLDesignEnabled() bool { return m.IsEnabled(HTMLDesign) }
