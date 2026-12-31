package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"edzet/internal/legacy"
	"edzet/internal/model"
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

// Browser is the built-in plugin that owns Edzet's embedded Chromium browser:
// its workspace tab, side pane, isolated profiles, and browser MCP tools.
// Disabling it tears down active tabs and hides the browser MCP tools without
// deleting the installed runtime binaries or user profiles.
const Browser = "browser"

// HTMLDesign is the built-in plugin that owns the HTML Design feature: the
// HTML preview and CSS editor, Design with AI, designed PDF exports, the saved
// design in HTML exports, its MCP tools and its Agent Skill. Disabling it
// hides all of that and keeps the saved designs.
const HTMLDesign = "html-design"

// SlideDesign is the built-in plugin that ships curated slide deck themes,
// declarative layouts, starter decks and the presentation-designer Agent Skill.
const SlideDesign = "slide-design"

// Recorder is the internal, off-by-default built-in plugin that owns Edzet's
// macOS screen recorder, Studio workspace tab, and recorder MCP tools.
const Recorder = "recorder"

// Dhivehi is the opt-in, off-by-default built-in plugin that owns Edzet's
// Dhivehi & Thaana writing skill, Dhivehi Dictionary sidebar panel, and
// Radheef/dictionary MCP tools.
const Dhivehi = "dhivehi-thaana"

// enabledByDefault lists the built-in plugins that start enabled, both in a
// new registry and in an existing one that has not seen them yet.
var enabledByDefault = map[string]bool{
	Browser: true, HTMLDesign: true, SlideDesign: true, "academic-research": true, "plugin-builder": true,
	"design-studio": true, "moodboard-designer": true, "workspace-organizer": true, "writing-assistant": true,
	"openrouter": true, "openrouter-voice": true, "whisper-voice": true,
}

const (
	// SourceBundled plugins ship inside the Edzet binary and cannot be
	// removed. They start disabled unless enabledByDefault lists them.
	SourceBundled SourceKind = "bundled"
	// SourceCustom plugins were written inside Edzet, usually by AI chat,
	// and live in the managed plugins folder.
	SourceCustom SourceKind = "custom"
	SourceGitHub SourceKind = "github"
	SourceLocal  SourceKind = "local"
)

// Plugin describes one registered plugin. Manifest fields are refreshed from
// disk whenever the registry is listed so a linked local folder stays current.
type Plugin struct {
	APIVersion      int                `json:"apiVersion,omitempty"`
	MinEdzetVersion string             `json:"minEdzetVersion,omitempty"`
	ID              string             `json:"id"`
	Name            string             `json:"name"`
	Version         string             `json:"version"`
	Description     string             `json:"description"`
	Author          string             `json:"author"`
	Icon            string             `json:"icon,omitempty"`
	Kind            string             `json:"kind,omitempty"`
	Isolation       string             `json:"isolation,omitempty"`
	Entry           string             `json:"entry"`
	Styles          []string           `json:"styles"`
	Permissions     []string           `json:"permissions"`
	Dependencies    []string           `json:"dependencies,omitempty"`
	SettingsSchema  []SettingField     `json:"settingsSchema,omitempty"`
	FileFormats     []FileFormatSpec   `json:"fileFormats,omitempty"`
	DocumentKinds   []DocumentKindSpec `json:"documentKinds,omitempty"`
	Theme           *ThemeSpec         `json:"theme,omitempty"`
	Decks           *DeckPacksSpec     `json:"decks,omitempty"`
	HeadlessTools   []HeadlessToolSpec `json:"headlessTools,omitempty"`
	Source          SourceKind         `json:"source"`
	// Repo is owner/repo for GitHub plugins and empty for local ones.
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
	// PinnedRef pins a GitHub plugin to a specific branch, tag or commit.
	PinnedRef string `json:"pinnedRef,omitempty"`
	// Commit is the checked-out commit of a GitHub plugin.
	Commit string `json:"commit"`
	// Path is the plugin root: an Edzet-managed directory for GitHub and
	// custom plugins, the user's own linked folder for local ones, and empty
	// for bundled plugins, which are served from the binary.
	Path    string `json:"path"`
	Enabled bool   `json:"enabled"`
	// PendingReview is true for newly installed GitHub, AI-authored, or vault
	// plugins until the user explicitly enables them.
	PendingReview bool `json:"pendingReview,omitempty"`
	// VaultScope is "" for global plugins or "vault" for plugins discovered in <vaultRoot>/.edzet/plugins/.
	VaultScope string `json:"vaultScope,omitempty"`
	// VaultOverride is the per-vault enabled override when set.
	VaultOverride *bool  `json:"vaultOverride,omitempty"`
	InstalledAt   string `json:"installedAt"`
	UpdatedAt     string `json:"updatedAt"`
	// Revision increases on every update or reload and busts the webview's
	// module cache.
	Revision int `json:"revision"`
	// Skills names the Agent Skills the plugin ships. It is not persisted.
	Skills []string `json:"skills,omitempty"`
	// Warnings holds non-fatal manifest warnings. It is not persisted.
	Warnings []string `json:"warnings,omitempty"`
	// SafeModePaused is true while Safe Mode keeps a third-party plugin from
	// loading. Its saved enabled state is untouched. It is not persisted.
	SafeModePaused bool `json:"safeModePaused,omitempty"`
	// Error reports a manifest or registry record that can no longer be loaded. It is not persisted.
	Error string `json:"error"`
}

// ChangedEvent tells open views which plugin changed and how.
type ChangedEvent struct {
	Operation string `json:"operation"`
	PluginID  string `json:"pluginId"`
}

type record struct {
	Plugin    Plugin          `json:"plugin"`
	Settings  json.RawMessage `json:"settings,omitempty"`
	loadError string
}

type registryFile struct {
	// Trust decisions must not travel with a vault supplied by another user.
	VaultGrants map[string][]string `json:"vaultGrants,omitempty"`
	Version     int                 `json:"version"`
	Plugins     []record            `json:"plugins"`
}

type vaultPluginState struct {
	Version   int                        `json:"version"`
	Overrides map[string]bool            `json:"overrides,omitempty"`
	Settings  map[string]json.RawMessage `json:"settings,omitempty"`
}

// Manager owns the plugin registry of one Edzet data directory. The
// workspace owner process holds the only Manager for that directory.
type Manager struct {
	dir      string
	onChange func(ChangedEvent)

	// mu guards the registry and vault plugin state. It is never held across
	// manifest reads, so asset requests and enabled checks do not wait on the disk.
	mu       sync.RWMutex
	loaded   bool
	records  []record
	removing map[string]chan struct{}
	// bundled holds the built-in plugins. Tests may replace it before first use.
	bundled *bundledSet

	// Active vault state for per-vault plugin discovery, overrides & settings.
	vaultRoot         string
	vaultPlugins      []Plugin
	vaultState        vaultPluginState
	vaultGrants       map[string][]string
	vaultPluginsStamp fileStamp
	vaultStateStamp   fileStamp

	// manifests caches validated manifests by plugin folder. See manifest().
	manifestMu sync.Mutex
	manifests  map[string]cachedManifest

	// Cached derived views invalidated by toolsRev / deckRev.
	allToolsMu     sync.Mutex
	allToolsRev    int64
	allToolsValid  bool
	allTools       []Tool
	templatesMu    sync.Mutex
	templatesRev   int64
	templatesValid bool
	templates      []model.Template
	deckCacheMu    sync.Mutex
	deckRev        atomic.Int64
	deckCache      map[string]cachedDeckCatalog

	// The catalog of tools that enabled plugins expose to AI chat, and the
	// calls waiting for the webview to answer. See tools.go.
	toolMu       sync.Mutex
	tools        []Tool
	dispatchTool func(ToolCallEvent)
	pendingCalls map[string]chan toolOutcome
	toolTimeout  time.Duration
	toolsRev     atomic.Int64

	// providers is the catalog and the calls of plugin AI providers. See providers.go.
	providers providerState

	// sessions holds the per-plugin session tokens of loaded plugin instances.
	sessions *SessionManager
	// net relays the outbound web requests of plugins. See net.go.
	net *NetProxy
	// data is the confined file storage of plugins. See data.go.
	data    *DataStore
	db      *DatabaseStore
	scripts scriptRuns
	// oauth runs sign-ins and opens external links. See oauth.go.
	oauth *OAuthManager
	// secrets is the per-plugin secure storage, opened on first use.
	secretsOnce sync.Once
	secrets     *SecretStore
	// safeMode pauses every plugin that is not built in. See SetSafeMode.
	safeMode atomic.Bool
	// registryWarnings holds what load noticed about a record, by plugin id.
	registryWarnings atomic.Pointer[map[string][]string]

	// Overridable in tests so the clone flow runs against a local bare repo.
	remoteURL func(owner, repo string) string
	now       func() time.Time
}

// NewManager uses dir as the Edzet data directory. onChange may be nil.
func NewManager(dir string, onChange func(ChangedEvent)) *Manager {
	m := &Manager{dir: dir, onChange: onChange, remoteURL: githubURL, now: time.Now,
		bundled: builtins(), pendingCalls: map[string]chan toolOutcome{}, toolTimeout: toolCallTimeout}
	m.sessions = NewSessionManager(m.enabled)
	m.db = newDatabaseStore(m.sessions, dir)
	m.sessions.onRevoke = m.db.closePlugin
	m.net = NewNetProxy(m.sessions, DefaultNetLimits())
	m.oauth = NewOAuthManager(m.net.HTTPClient)
	m.data = NewDataStore(m.sessions, dir, m.activeVault, DefaultDataQuota())
	m.net.SetDataStore(m.data)
	return m
}

// Dir returns the Edzet data directory backing this plugin manager.
func (m *Manager) Dir() string {
	if m == nil {
		return ""
	}
	return m.dir
}

// Data returns the confined file storage of plugins.
func (m *Manager) Data() *DataStore { return m.data }

// activeVault returns the open vault folder, or "".
func (m *Manager) activeVault() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.vaultRoot
}

// Net returns the outbound network proxy of plugins.
func (m *Manager) Net() *NetProxy { return m.net }

// OAuth returns the sign-in and external link manager of plugins.
func (m *Manager) OAuth() *OAuthManager { return m.oauth }

// Secrets returns the secure storage of plugin secrets. Under go test it is
// in memory unless SetSecretBackend chose otherwise.
func (m *Manager) Secrets() *SecretStore {
	m.secretsOnce.Do(func() {
		if m.secrets == nil {
			m.secrets = NewSecretStore(m.dir, nil)
		}
	})
	return m.secrets
}

// SetSecretBackend replaces the secure storage. Call it before first use.
func (m *Manager) SetSecretBackend(backend SecretBackend) {
	m.secrets = NewSecretStore(m.dir, backend)
}

// manifestOnly loads just the validated manifest for id without scanning skills.
func (m *Manager) manifestOnly(id string) (Manifest, error) {
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return Manifest{}, err
	}
	var plugin Plugin
	var found bool
	if index := m.find(id); index >= 0 {
		plugin = m.effectivePlugin(m.records[index])
		found = true
	} else if vidx := m.findVault(id); vidx >= 0 {
		plugin = m.effectiveVaultPlugin(m.vaultPlugins[vidx])
		found = true
	}
	m.mu.Unlock()
	if !found {
		return Manifest{}, failure(model.ErrNotFound, "plugin is not installed")
	}
	if plugin.Error != "" {
		return Manifest{}, errors.New(plugin.Error)
	}
	return m.manifest(plugin)
}

// secretFields returns the settings keys a plugin declares as type "secret".
// It reads the manifest, so the caller must not hold m.mu.
func (m *Manager) secretFields(id string) map[string]bool {
	manifest, err := m.manifestOnly(id)
	if err != nil {
		return nil
	}
	var fields map[string]bool
	for _, field := range manifest.SettingsSchema {
		if field.Type == "secret" {
			if fields == nil {
				fields = map[string]bool{}
			}
			fields[field.Key] = true
		}
	}
	return fields
}

// stowSecrets moves the secret fields of a settings write into secure
// storage and takes them out of settings, so they never reach a JSON file.
// A string stores the secret, null or "" deletes it, and the marker that
// GetSettings returns leaves it as it is.
func (m *Manager) stowSecrets(id string, fields map[string]bool, settings map[string]any) error {
	for key := range fields {
		value, present := settings[key]
		if !present {
			continue
		}
		delete(settings, key)
		switch typed := value.(type) {
		case nil:
			if err := m.Secrets().Delete(id, key); err != nil {
				return err
			}
		case string:
			if err := m.Secrets().Set(id, key, typed); err != nil {
				return err
			}
		case map[string]any:
			// {"__secretSet": true} is what a read returned.
		default:
			return invalid("setting %q is a secret and must be a string", key)
		}
	}
	return nil
}

// markSecrets replaces every secret field in settings that were read with a
// marker saying whether a secret is stored. The value itself is never returned.
func (m *Manager) markSecrets(id string, fields map[string]bool, settings map[string]any) {
	for key := range fields {
		delete(settings, key)
		if m.Secrets().Has(id, key) {
			settings[key] = map[string]any{SecretSetMarker: true}
		}
	}
}

// Sessions returns the session tokens of loaded plugin instances.
func (m *Manager) Sessions() *SessionManager { return m.sessions }

// IssueSession creates a session for an enabled plugin. Only Edzet's own
// frontend may ask for one, just before it activates the plugin.
func (m *Manager) IssueSession(id string) (*PluginSession, error) {
	plugin, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	vault := m.vaultRoot
	m.mu.RUnlock()
	return m.sessions.Issue(plugin, vault)
}

// SetSafeMode pauses or resumes every plugin that is not built in. Saved
// enablement and settings are left as they are.
func (m *Manager) SetSafeMode(on bool) {
	if m.safeMode.Swap(on) == on {
		return
	}
	if on {
		m.mu.Lock()
		if m.load() == nil {
			for _, item := range m.records {
				if item.Plugin.Source != SourceBundled {
					m.sessions.RevokePlugin(item.Plugin.ID)
				}
			}
		}
		for _, plugin := range m.vaultPlugins {
			m.sessions.RevokePlugin(plugin.ID)
		}
		m.mu.Unlock()
	}
	m.notify("safe_mode", "")
}

// SafeMode reports whether third-party plugins are paused.
func (m *Manager) SafeMode() bool { return m != nil && m.safeMode.Load() }

func failure(code model.ErrorCode, message string) error {
	return &model.Error{Code: code, Message: message}
}

func (m *Manager) pluginsDir() string { return filepath.Join(m.dir, managedDirectory) }

func (m *Manager) timestamp() string { return m.now().UTC().Format(timestampFormat) }

// managed reports whether Edzet owns the plugin's files under its plugins folder.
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
	m.vaultGrants = file.VaultGrants
	m.records = m.records[:0]
	duplicates := map[string][]string{}
	for _, item := range file.Plugins {
		item.Plugin.Error, item.Plugin.Skills, item.Plugin.Warnings = "", nil, nil
		item.Plugin.VaultScope, item.Plugin.VaultOverride = "", nil
		// Never silently drop invalid registry entries or their saved settings.
		// Retain them disabled with a clear error message.
		if !ValidID(item.Plugin.ID) {
			item.Plugin.Enabled = false
			item.loadError = "plugin registry entry has an invalid id"
			m.records = append(m.records, item)
			continue
		}
		if m.find(item.Plugin.ID) >= 0 {
			// The first entry wins. Say so on it instead of dropping the second silently.
			slog.Warn("duplicate plugin registry entry ignored", "plugin", item.Plugin.ID)
			duplicates[item.Plugin.ID] = []string{"duplicate registry entry ignored"}
			continue
		}
		if !m.validRecord(item.Plugin) {
			item.Plugin.Enabled = false
			item.loadError = "plugin registry entry has an invalid source or path"
			m.records = append(m.records, item)
			continue
		}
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
	m.registryWarnings.Store(&duplicates)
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
	file := registryFile{Version: 1, VaultGrants: m.vaultGrants, Plugins: make([]record, len(m.records))}
	for i, item := range m.records {
		item.Plugin.Error, item.Plugin.Skills, item.Plugin.Warnings = "", nil, nil
		item.Plugin.VaultScope, item.Plugin.VaultOverride = "", nil
		item.Plugin.SafeModePaused, item.Plugin.Isolation = false, ""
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
	// Every registry change, update and reload reads manifests afresh and bumps
	// the monotonic tools revision so MCP servers refresh cleanly.
	m.toolsRev.Add(1)
	m.manifestMu.Lock()
	if id == "" || operation == "safe_mode" || operation == "vault" {
		m.manifests = nil
	} else {
		for key, entry := range m.manifests {
			if entry.manifest.ID == id {
				delete(m.manifests, key)
			}
		}
	}
	m.manifestMu.Unlock()
	// Code that changed or stopped must lose its session at once.
	switch operation {
	case "disable", "remove", "update", "reload", "pending_review":
		if id == "" {
			m.sessions.RevokeAll()
		} else {
			m.sessions.RevokePlugin(id)
		}
	}
	m.providersChanged(operation, id)
	if m.onChange != nil {
		m.onChange(ChangedEvent{Operation: operation, PluginID: id})
	}
}

// ToolsRevision returns a monotonic counter bumped on every plugin registry,
// vault-scope, enable/disable, reload, or tool-sync change.
func (m *Manager) ToolsRevision() int64 {
	if m == nil {
		return 0
	}
	return m.toolsRev.Load()
}

// manifest reads a plugin's manifest from its folder or from the binary.
func (m *Manager) manifest(plugin Plugin) (Manifest, error) {
	if plugin.Source == SourceBundled {
		return m.bundled.manifest(plugin.ID)
	}
	return m.cachedManifest(plugin)
}

// fileStat is what a cached manifest remembers about a file it depends on.
type fileStat struct {
	name    string
	size    int64
	modTime time.Time
}

type cachedManifest struct {
	manifest Manifest
	// files are the manifest and the files it names, for linked local
	// folders, which their author edits outside Edzet.
	files []fileStat
	// skills caches shippedSkills for managed plugins until invalidated.
	skills      []string
	skillsKnown bool
}

func (c cachedManifest) copy() Manifest {
	manifest := c.manifest
	manifest.Styles = slices.Clone(manifest.Styles)
	manifest.Permissions = slices.Clone(manifest.Permissions)
	manifest.Dependencies = slices.Clone(manifest.Dependencies)
	manifest.SettingsSchema = slices.Clone(manifest.SettingsSchema)
	manifest.FileFormats = cloneFileFormats(manifest.FileFormats)
	manifest.DocumentKinds = slices.Clone(manifest.DocumentKinds)
	if manifest.Decks != nil {
		decks := *manifest.Decks
		decks.Themes = slices.Clone(decks.Themes)
		decks.Layouts = slices.Clone(decks.Layouts)
		decks.Starters = slices.Clone(decks.Starters)
		manifest.Decks = &decks
	}
	manifest.HeadlessTools = slices.Clone(manifest.HeadlessTools)
	manifest.Warnings = slices.Clone(manifest.Warnings)
	return manifest
}

// statRegular describes a regular file inside root without reading it.
func statRegular(root *os.Root, name string) (fileStat, bool) {
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		return fileStat{}, false
	}
	return fileStat{name: name, size: info.Size(), modTime: info.ModTime()}, true
}

// cachedManifest returns a plugin's validated manifest. Edzet owns the files
// of GitHub and custom plugins, so their manifest is read once and again
// after an update, write, reload or other registry change. A linked local
// folder is checked on every call, by file size and modification time, so
// edits its author makes still show at once. Only valid manifests are kept.
func (m *Manager) cachedManifest(plugin Plugin) (Manifest, error) {
	m.manifestMu.Lock()
	cached, found := m.manifests[plugin.Path]
	m.manifestMu.Unlock()
	if found && plugin.Source.managed() {
		return cached.copy(), nil
	}
	root, err := os.OpenRoot(plugin.Path)
	if err != nil {
		return Manifest{}, invalid("plugin folder is unavailable")
	}
	defer root.Close()
	if found && unchanged(root, cached.files) {
		return cached.copy(), nil
	}
	manifest, err := readManifest(root)
	if err != nil {
		m.manifestMu.Lock()
		delete(m.manifests, plugin.Path)
		m.manifestMu.Unlock()
		return Manifest{}, err
	}
	entry := cachedManifest{manifest: manifest}
	keep := true
	if !plugin.Source.managed() {
		name := ManifestName
		if _, ok := statRegular(root, name); !ok {
			name = legacy.PluginManifest
		}
		for _, name := range append([]string{name, manifest.Entry}, manifest.Styles...) {
			stat, ok := statRegular(root, name)
			keep = keep && ok
			entry.files = append(entry.files, stat)
		}
	}
	if keep {
		m.manifestMu.Lock()
		if m.manifests == nil {
			m.manifests = map[string]cachedManifest{}
		}
		m.manifests[plugin.Path] = entry
		m.manifestMu.Unlock()
	}
	return entry.copy(), nil
}

// unchanged reports whether every file a cached manifest depends on is as it
// was, and that no current manifest has replaced an earlier-named one.
func unchanged(root *os.Root, files []fileStat) bool {
	if len(files) == 0 {
		return false
	}
	if files[0].name != ManifestName {
		if _, err := root.Stat(ManifestName); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	for _, want := range files {
		if got, ok := statRegular(root, want.name); !ok || got != want {
			return false
		}
	}
	return true
}

// New database and script capabilities require explicit consent, including
// when a linked manifest changes between launches or during a reload.
func needsGrantReview(previous, requested []string) bool {
	for _, permission := range requested {
		if (permission == "database" || strings.HasPrefix(permission, "runtime:")) && !slices.Contains(previous, permission) {
			return true
		}
	}
	return false
}

// view refreshes the manifest fields from disk without touching the registry.
func (m *Manager) view(plugin Plugin) Plugin {
	if plugin.Error != "" {
		if plugin.Styles == nil {
			plugin.Styles = []string{}
		}
		if plugin.Permissions == nil {
			plugin.Permissions = []string{}
		}
		return plugin
	}
	manifest, err := m.manifest(plugin)
	switch {
	case err != nil:
		plugin.Error = err.Error()
	case manifest.ID != plugin.ID:
		plugin.Error = "the plugin folder now declares a different id: " + manifest.ID
	default:
		if plugin.Source != SourceBundled && needsGrantReview(plugin.Permissions, manifest.Permissions) {
			plugin.Enabled, plugin.PendingReview = false, true
		}
		plugin.apply(manifest)
		plugin.Skills = m.shippedSkills(plugin)
	}
	// view can run under the registry lock, so the warnings are read without it.
	if noted := m.registryWarnings.Load(); noted != nil && plugin.VaultScope == "" {
		if extra := (*noted)[plugin.ID]; len(extra) > 0 {
			plugin.Warnings = append(slices.Clone(plugin.Warnings), extra...)
		}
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
	p.APIVersion = manifest.APIVersion
	p.MinEdzetVersion = manifest.MinEdzetVersion
	p.ID, p.Name, p.Version = manifest.ID, manifest.Name, manifest.Version
	p.Description, p.Author, p.Entry = manifest.Description, manifest.Author, manifest.Entry
	p.Icon, p.Kind, p.Isolation = manifest.Icon, manifest.Kind, manifest.Isolation
	p.Styles, p.Permissions = manifest.Styles, manifest.Permissions
	p.Dependencies = manifest.Dependencies
	p.SettingsSchema = manifest.SettingsSchema
	p.FileFormats = manifest.FileFormats
	p.DocumentKinds = manifest.DocumentKinds
	p.Theme = manifest.Theme
	p.Decks = manifest.Decks
	p.HeadlessTools = manifest.HeadlessTools
	p.Warnings = manifest.Warnings
}

// effectivePlugin copies a global record's Plugin and applies any loadError and
// active vault override. Caller must hold m.mu.
func (m *Manager) effectivePlugin(item record) Plugin {
	p := item.Plugin
	if item.loadError != "" {
		p.Error = item.loadError
		p.Enabled = false
		return p
	}
	if m.vaultRoot != "" {
		if ov, ok := m.vaultState.Overrides[p.ID]; ok && !(p.PendingReview && needsGrantReview(nil, p.Permissions)) {
			val := ov
			p.VaultOverride = &val
			p.Enabled = ov
		}
	}
	return m.safeModeView(p)
}

// safeModeView pauses a plugin that is not built in while Safe Mode is on.
func (m *Manager) safeModeView(p Plugin) Plugin {
	if m.safeMode.Load() && p.Source != SourceBundled && p.Enabled {
		p.Enabled = false
		p.SafeModePaused = true
	}
	return p
}

// effectiveVaultPlugin applies vault overrides to a vault-scoped plugin. Caller must hold m.mu.
func (m *Manager) effectiveVaultPlugin(p Plugin) Plugin {
	if ov, ok := m.vaultState.Overrides[p.ID]; ok {
		val := ov
		p.VaultOverride = &val
		p.Enabled = ov
		if ov && needsGrantReview(m.vaultGrants[p.Path], p.Permissions) {
			p.Enabled = false
		} else if ov {
			p.PendingReview = false
		}
	}
	return m.safeModeView(p)
}

// List returns every registered plugin in install order, followed by any
// vault-scoped plugins discovered in the active vault.
func (m *Manager) List() ([]Plugin, error) {
	m.refreshVaultPlugins(false)
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	result := make([]Plugin, 0, len(m.records)+len(m.vaultPlugins))
	for _, item := range m.records {
		result = append(result, m.effectivePlugin(item))
	}
	for _, vp := range m.vaultPlugins {
		result = append(result, m.effectiveVaultPlugin(vp))
	}
	m.mu.Unlock()
	// Manifests are read from the snapshot, outside the registry lock.
	for i := range result {
		result[i] = m.view(result[i])
	}
	return result, nil
}

// Get returns one registered plugin (global or active vault-scoped).
func (m *Manager) Get(id string) (Plugin, error) {
	m.refreshVaultPlugins(false)
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return Plugin{}, err
	}
	if index := m.find(id); index >= 0 {
		plugin := m.effectivePlugin(m.records[index])
		m.mu.Unlock()
		return m.view(plugin), nil
	}
	if vidx := m.findVault(id); vidx >= 0 {
		plugin := m.effectiveVaultPlugin(m.vaultPlugins[vidx])
		m.mu.Unlock()
		return m.view(plugin), nil
	}
	m.mu.Unlock()
	return Plugin{}, failure(model.ErrNotFound, "plugin is not installed")
}

func (m *Manager) findVault(id string) int {
	return slices.IndexFunc(m.vaultPlugins, func(p Plugin) bool { return p.ID == id })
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
	if err := m.idTaken(manifest.ID); err != nil {
		return Plugin{}, err
	}
	now := m.timestamp()
	plugin := Plugin{Source: SourceLocal, Path: resolved, Enabled: true, InstalledAt: now, UpdatedAt: now, Revision: 1}
	plugin.apply(manifest)
	if needsGrantReview(nil, plugin.Permissions) {
		plugin.Enabled, plugin.PendingReview = false, true
	}
	if err := m.insert(plugin); err != nil {
		return Plugin{}, err
	}
	m.notify("add", plugin.ID)
	plugin.Skills = m.shippedSkills(plugin)
	return plugin, nil
}

// waitRemovingLocked blocks until any in-flight Remove for id finishes deleting
// secrets, data, and managed files. The caller holds m.mu.
func (m *Manager) waitRemovingLocked(id string) {
	for {
		ch := m.removing[id]
		if ch == nil {
			return
		}
		m.mu.Unlock()
		<-ch
		m.mu.Lock()
	}
}

func (m *Manager) waitRemoving(id string) {
	m.mu.Lock()
	m.waitRemovingLocked(id)
	m.mu.Unlock()
}

// idTaken refuses an id that a registered plugin or a plugin of the open
// vault already uses. The caller holds m.mu.
func (m *Manager) idTaken(id string) error {
	m.waitRemovingLocked(id)
	if m.find(id) >= 0 {
		return failure(model.ErrConflict, "a plugin with id "+id+" is already installed")
	}
	if m.findVault(id) >= 0 {
		return failure(model.ErrConflict, "the open folder already has a plugin with id "+id+" in .edzet/plugins")
	}
	return nil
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
// Enabling a plugin checks its declared dependencies and clears PendingReview.
func (m *Manager) SetEnabled(id string, enabled bool) (Plugin, error) {
	var reviewed []string
	if enabled {
		current, err := m.Get(id)
		if err != nil {
			return Plugin{}, err
		}
		if current.Error != "" {
			return Plugin{}, invalid("plugin %s cannot be enabled: %s", id, current.Error)
		}
		if err := m.checkDependencies(current); err != nil {
			return Plugin{}, err
		}
		reviewed = current.Permissions
	}
	plugin, err := m.setEnabled(id, enabled, reviewed)
	if err != nil {
		return Plugin{}, err
	}
	return m.view(plugin), nil
}

// reviewRequired is what an MCP client is told when it tries to turn on code
// the user has not looked at.
const reviewRequired = "plugin requires explicit user review and confirmation in Plugins Studio before enabling"

// EnableFromMCP turns a plugin on for an MCP client. It refuses a plugin that
// waits for review, so an AI cannot write code and then run it by itself.
func (m *Manager) EnableFromMCP(id string) (Plugin, error) {
	current, err := m.Get(id)
	if err != nil {
		return Plugin{}, err
	}
	if current.PendingReview {
		return Plugin{}, failure(model.ErrUnauthorized, reviewRequired)
	}
	return m.SetEnabled(id, true)
}

func (m *Manager) checkDependencies(plugin Plugin) error {
	if len(plugin.Dependencies) == 0 {
		return nil
	}
	enabled := m.enabledIDs()
	for _, dep := range plugin.Dependencies {
		if !enabled[dep] {
			return invalid("plugin %s requires dependency %q to be installed and enabled", plugin.ID, dep)
		}
	}
	return nil
}

func (m *Manager) setEnabled(id string, enabled bool, reviewed []string) (Plugin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	// Vault-scoped plugins are toggled via the active vault's override map.
	if vidx := m.findVault(id); vidx >= 0 {
		if enabled {
			if err := m.approveVaultLocked(m.vaultPlugins[vidx], reviewed); err != nil {
				return Plugin{}, err
			}
		}
		if m.vaultState.Overrides == nil {
			m.vaultState.Overrides = map[string]bool{}
		}
		m.vaultState.Overrides[id] = enabled
		if err := m.saveVaultStateLocked(); err != nil {
			return Plugin{}, err
		}
		op := "disable"
		if enabled {
			op = "enable"
		}
		m.notify(op, id)
		return m.effectiveVaultPlugin(m.vaultPlugins[vidx]), nil
	}
	index := m.find(id)
	if index < 0 {
		return Plugin{}, failure(model.ErrNotFound, "plugin is not installed")
	}
	if m.records[index].loadError != "" {
		return Plugin{}, invalid("plugin %s cannot be toggled: %s", id, m.records[index].loadError)
	}
	previous := m.records[index].Plugin
	changed := previous.Enabled != enabled || (enabled && (previous.PendingReview || needsGrantReview(previous.Permissions, reviewed)))
	if changed {
		m.records[index].Plugin.Enabled = enabled
		if enabled {
			m.records[index].Plugin.PendingReview = false
			m.records[index].Plugin.Permissions = slices.Clone(reviewed)
		}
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
	return m.effectivePlugin(m.records[index]), nil
}

// Update fetches a GitHub plugin again. For every other source it re-reads
// the manifest and bumps the revision so the webview loads the files afresh.
// The registry lock is released while the network fetch runs.
func (m *Manager) Update(ctx context.Context, id string) (Plugin, error) {
	m.waitRemoving(id)
	m.refreshVaultPlugins(false)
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
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	if m.find(id) < 0 {
		if vidx := m.findVault(id); vidx >= 0 {
			previous := m.vaultPlugins[vidx]
			if previous.Source != current.Source || previous.Path != current.Path {
				return Plugin{}, failure(model.ErrConflict, "plugin changed while it was updating")
			}
			plugin := previous
			plugin.apply(manifest)
			if needsGrantReview(m.vaultGrants[plugin.Path], plugin.Permissions) {
				plugin.PendingReview = true
			}
			plugin.UpdatedAt = m.timestamp()
			plugin.Revision++
			m.vaultPlugins[vidx] = plugin
			effective := m.effectiveVaultPlugin(plugin)
			if !effective.Enabled {
				m.sessions.RevokePlugin(id)
			}
			m.notify("update", id)
			effective.Skills = m.shippedSkills(effective)
			return effective, nil
		}
	}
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
	if needsGrantReview(previous.Permissions, plugin.Permissions) {
		plugin.Enabled, plugin.PendingReview = false, true
	}
	plugin.UpdatedAt = m.timestamp()
	plugin.Revision++
	m.records[index].Plugin = plugin
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return Plugin{}, err
	}
	m.notify("update", id)
	plugin.Skills = m.shippedSkills(plugin)
	return plugin, nil
}

// Remove unregisters a plugin. Only the managed directory of a GitHub or
// custom plugin under the Edzet plugins folder is deleted. A linked local
// folder is left alone, and a bundled plugin can only be disabled.
// plugins.json is saved BEFORE deleting managed files so a failed save never
// leaves a dangling record pointing at a deleted directory.
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	m.waitRemovingLocked(id)
	index, err := m.lookup(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	plugin := m.records[index].Plugin
	if plugin.Source == SourceBundled {
		m.mu.Unlock()
		return failure(model.ErrValidation, "built-in plugins cannot be removed; disable the plugin instead")
	}
	if plugin.Source.managed() {
		if !ValidID(plugin.ID) || plugin.Path != filepath.Join(m.pluginsDir(), plugin.ID) {
			m.mu.Unlock()
			return failure(model.ErrValidation, "plugin directory is not managed by Edzet")
		}
	}
	previous := slices.Clone(m.records)
	m.records = slices.Delete(m.records, index, index+1)
	if err := m.save(); err != nil {
		m.records = previous
		m.mu.Unlock()
		return err
	}
	if m.removing == nil {
		m.removing = map[string]chan struct{}{}
	}
	done := make(chan struct{})
	m.removing[id] = done
	// Cancel scripts and release SQLite (including WAL/SHM) before deleting files.
	m.sessions.RevokePlugin(id)
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.removing, id)
		close(done)
		m.mu.Unlock()
	}()

	// Release m.mu before Keychain subprocesses and recursive disk deletes so
	// readers (IsEnabled, Middleware, SessionManager.Resolve) never stall.
	// The plugin is gone from the registry, so its secrets go too.
	secretsErr := m.Secrets().DeleteAll(id)
	// Its global data goes as well, so a later plugin with this id starts empty.
	dataErr := m.data.RemovePlugin(id)
	m.net.DropPlugin(id)
	if plugin.Source.managed() {
		if err := m.removeManaged(plugin); err != nil {
			m.notify("remove", id)
			return err
		}
	}
	m.notify("remove", id)
	if secretsErr != nil {
		return failure(model.ErrUnavailable, "the plugin was removed, but its saved secrets could not be deleted from secure storage")
	}
	if dataErr != nil {
		return failure(model.ErrUnavailable, "the plugin was removed, but its stored data could not be deleted")
	}
	return nil
}

// removeManaged deletes <data>/plugins/<id> and nothing else. The removal runs
// inside an os.Root for the plugins folder, so it cannot follow a symlink out.
func (m *Manager) removeManaged(plugin Plugin) error {
	if !ValidID(plugin.ID) || plugin.Path != filepath.Join(m.pluginsDir(), plugin.ID) {
		return failure(model.ErrValidation, "plugin directory is not managed by Edzet")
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

// openManaged opens the Edzet-owned plugins folder, refusing a symlink.
func (m *Manager) openManaged() (*os.Root, error) {
	info, err := os.Lstat(m.pluginsDir())
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, failure(model.ErrUnavailable, "Edzet plugins folder must be a real directory")
	}
	root, err := os.OpenRoot(m.pluginsDir())
	if err != nil {
		return nil, failure(model.ErrUnavailable, "Edzet plugins folder is unavailable")
	}
	return root, nil
}

// GetSettings returns the key-value settings a plugin stored.
func (m *Manager) GetSettings(id string) (map[string]any, error) {
	fields := m.secretFields(id)
	m.mu.Lock()
	index, err := m.lookup(id)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	raw := slices.Clone(m.records[index].Settings)
	m.mu.Unlock()
	settings := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &settings); err != nil {
			return nil, failure(model.ErrUnavailable, "plugin settings are damaged")
		}
	}
	m.markSecrets(id, fields, settings)
	return settings, nil
}

// SetSettings replaces a plugin's settings with a JSON object.
func (m *Manager) SetSettings(id string, settings map[string]any) (map[string]any, error) {
	m.waitRemoving(id)
	// The caller's map is not changed.
	settings = maps.Clone(settings)
	if settings == nil {
		settings = map[string]any{}
	}
	fields := m.secretFields(id)
	if err := m.stowSecrets(id, fields, settings); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return nil, invalid("plugin settings must be JSON values")
	}
	if len(raw) > maxSettingsBytes {
		return nil, invalid("plugin settings exceed 256 KiB")
	}
	m.mu.Lock()
	index, err := m.lookup(id)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	previous := m.records[index].Settings
	m.records[index].Settings = raw
	if err := m.save(); err != nil {
		m.records[index].Settings = previous
		m.mu.Unlock()
		return nil, err
	}
	m.mu.Unlock()
	m.markSecrets(id, fields, settings)
	return settings, nil
}

// enabled returns the registration of an enabled plugin (global or vault-scoped).
func (m *Manager) enabled(id string) (Plugin, bool) {
	if !m.readLock() {
		return Plugin{}, false
	}
	defer m.mu.RUnlock()
	if index := m.find(id); index >= 0 {
		p := m.effectivePlugin(m.records[index])
		if p.Enabled && p.Error == "" {
			return p, true
		}
		return Plugin{}, false
	}
	if vidx := m.findVault(id); vidx >= 0 {
		p := m.effectiveVaultPlugin(m.vaultPlugins[vidx])
		if p.Enabled && p.Error == "" {
			return p, true
		}
	}
	return Plugin{}, false
}

// readLock takes the registry read lock, loading the registry first if this
// is its first use. It reports false, without the lock, if that fails.
func (m *Manager) readLock() bool {
	m.mu.RLock()
	for !m.loaded {
		m.mu.RUnlock()
		m.mu.Lock()
		err := m.load()
		m.mu.Unlock()
		if err != nil {
			return false
		}
		m.mu.RLock()
	}
	return true
}

// enabledIDs returns the ids of the enabled plugins in one lock acquisition.
func (m *Manager) enabledIDs() map[string]bool {
	if !m.readLock() {
		return nil
	}
	defer m.mu.RUnlock()
	ids := make(map[string]bool, len(m.records)+len(m.vaultPlugins))
	for _, item := range m.records {
		p := m.effectivePlugin(item)
		if p.Enabled && p.Error == "" {
			ids[p.ID] = true
		}
	}
	for _, vp := range m.vaultPlugins {
		p := m.effectiveVaultPlugin(vp)
		if p.Enabled && p.Error == "" {
			ids[p.ID] = true
		}
	}
	return ids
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

// BrowserEnabled reports whether the built-in Browser plugin is on.
func (m *Manager) BrowserEnabled() bool { return m.IsEnabled(Browser) }

// RecorderEnabled reports whether the internal built-in Screen Recorder plugin is on.
func (m *Manager) RecorderEnabled() bool { return m.IsEnabled(Recorder) }

// DhivehiEnabled reports whether the opt-in built-in Dhivehi & Thaana plugin is on.
func (m *Manager) DhivehiEnabled() bool { return m.IsEnabled(Dhivehi) }

// PinRef pins a GitHub plugin to a specific branch, tag, or commit. Passing an
// empty ref unpins it.
func (m *Manager) PinRef(id, ref string) (Plugin, error) {
	ref = strings.TrimSpace(ref)
	if !validRef(ref) {
		return Plugin{}, invalid("enter a valid branch, tag or commit ref")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return Plugin{}, err
	}
	if m.records[index].Plugin.Source != SourceGitHub {
		return Plugin{}, invalid("only GitHub plugins can be pinned to a ref")
	}
	previous := m.records[index].Plugin
	m.records[index].Plugin.PinnedRef = ref
	m.records[index].Plugin.UpdatedAt = m.timestamp()
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return Plugin{}, err
	}
	m.notify("pin", id)
	return m.view(m.effectivePlugin(m.records[index])), nil
}

// ListDocumentKinds returns all document kinds declared by currently enabled plugins.
func (m *Manager) ListDocumentKinds() []DocumentKindSpec {
	if m == nil {
		return nil
	}
	list, err := m.List()
	if err != nil {
		return nil
	}
	var kinds []DocumentKindSpec
	seen := map[string]bool{}
	for _, p := range list {
		if !p.Enabled || p.Error != "" {
			continue
		}
		for _, k := range p.DocumentKinds {
			if !seen[k.ID] {
				seen[k.ID] = true
				kinds = append(kinds, k)
			}
		}
	}
	return kinds
}
