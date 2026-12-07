package plugins

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"edzet/internal/legacy"
	"edzet/internal/model"
)

// Plugin authoring lets AI chat and other MCP clients write plugins. Every
// write stays inside <data>/plugins/<id>: files are reached through an
// os.Root for that folder, symlinks are refused, and only source file types
// up to 256 KiB are accepted.

const (
	maxAuthoredBytes = 256 << 10
	maxAuthoredFiles = 64
	maxListedFiles   = 200
	stylesName       = "styles.css"
)

// APIReference is the compact plugin API summary given to AI chat and to MCP
// clients that author plugins. docs/PLUGINS.md is the full reference.
const APIReference = `A plugin is one ES module with no build step and no npm imports:
export function activate(api) { /* register everything here */ }
export function deactivate() { /* optional: stop timers */ }
api.plugin: { id, name, version }
api.editor: getContent(), setContent(text), getSelection() -> { start, end, text } | null, replaceSelection(text), insertAtCursor(text), getActiveDocument() -> { id, title, body, kind } | null
api.commands.registerSlashCommand({ id, name, description, run(ctx) }) with ctx.insert(text), ctx.editor, ctx.document
api.ui.registerPanel({ id, title, defaultSide: 'left' | 'right', render(container) { /* build DOM, may return a cleanup function */ } }) -> { show, hide, toggle }
api.ui.registerMastheadButton({ id, label, title, onClick() })
api.ui.registerSelectionAction({ id, label, run(selection, ctx) }) with ctx.replace(text)
api.ui.registerExportFormat({ id, label, ext, run(document) -> string })
api.ui.injectCSS(css), api.ui.notify(message)
api.ai.registerTool({ name, description, inputSchema, execute(args) }) exposes a tool to AI chat. name is snake_case, inputSchema is a JSON Schema object, and execute returns a JSON value.
api.hooks.addAction(name, fn) for app:ready, document:open, document:close, document:change, document:afterSave, document:create, document:delete, export:after. Document hooks receive { id, title, body, kind }.
api.hooks.addFilter(name, fn) for document:beforeSave ({ title, body }), markdown:beforeRender (sync, Markdown), markdown:afterRender (sync, HTML), html:css (publication CSS), ai:prompt, ai:response
api.storage.get() and api.storage.set(object) persist one JSON object per plugin.
api.workspace: listDocuments(), getDocument(id), createDocument({ title, body }), updateDocument(id, { title, body }), listFolders()
Rules: ids use lowercase letters, digits and hyphens. Labels have at most three words. Build panel DOM with document.createElement and textContent. Style with the app's CSS variables: var(--ink), var(--muted), var(--accent), var(--bezel), var(--surface), var(--pill). Edzet removes everything a plugin registered when it is disabled or reloaded.`

var authoredExtensions = []string{".js", ".mjs", ".css", ".json", ".md"}

// PluginFile is one file inside a plugin folder.
type PluginFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// PluginDetail is a plugin with its file listing.
type PluginDetail struct {
	Plugin Plugin       `json:"plugin"`
	Files  []PluginFile `json:"files"`
	// Editable reports whether Edzet may change the plugin's files.
	Editable bool `json:"editable"`
}

// CreateInput describes a new custom plugin.
type CreateInput struct {
	ID          string
	Name        string
	Description string
	Version     string
	Author      string
	// EntryCode is the content of index.js.
	EntryCode string
	// StylesCSS, if set, becomes styles.css and is listed in the manifest.
	StylesCSS string
	Enabled   bool
}

func authorablePath(name string) bool {
	return validAssetPath(name) && hasExtension(name, authoredExtensions...)
}

func authoredContent(content, what string) error {
	if len(content) > maxAuthoredBytes {
		return invalid("%s exceeds 256 KiB", what)
	}
	if !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return invalid("%s must be UTF-8 text", what)
	}
	return nil
}

// openPlugin opens the folder of a managed plugin. The folder must be a real
// directory directly inside the Edzet plugins folder.
func (m *Manager) openPlugin(plugin Plugin) (*os.Root, error) {
	unavailable := failure(model.ErrUnavailable, "plugin folder is unavailable")
	if !plugin.Source.managed() || !ValidID(plugin.ID) || !m.validRecord(plugin) {
		return nil, failure(model.ErrValidation, "plugin directory is not managed by Edzet")
	}
	managed, err := m.openManaged()
	if err != nil {
		return nil, unavailable
	}
	defer managed.Close()
	if info, err := managed.Lstat(plugin.ID); err != nil || !info.IsDir() {
		return nil, unavailable
	}
	root, err := managed.OpenRoot(plugin.ID)
	if err != nil {
		return nil, unavailable
	}
	return root, nil
}

// plainPath refuses a path that passes through a symlink or anything other
// than directories. It reports whether the final element exists.
func plainPath(root *os.Root, name string) (exists bool, err error) {
	refused := invalid("plugin file %q passes through a link or is not a regular file", name)
	segments := strings.Split(name, "/")
	for i := range segments {
		info, err := root.Lstat(strings.Join(segments[:i+1], "/"))
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, refused
		}
		last := i == len(segments)-1
		if (last && !info.Mode().IsRegular()) || (!last && !info.IsDir()) {
			return false, refused
		}
	}
	return true, nil
}

func listFiles(root *os.Root) []PluginFile {
	result := []PluginFile{}
	_ = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if name != "." && strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		if len(result) == maxListedFiles {
			return fs.SkipAll
		}
		if info, err := entry.Info(); err == nil {
			result = append(result, PluginFile{Path: name, Size: info.Size()})
		}
		return nil
	})
	return result
}

// Inspect returns a plugin with the files in its folder. A linked local
// folder is not listed, because Edzet only loads it and never browses it.
func (m *Manager) Inspect(id string) (PluginDetail, error) {
	plugin, err := m.Get(id)
	if err != nil {
		return PluginDetail{}, err
	}
	detail := PluginDetail{Plugin: plugin, Files: []PluginFile{}, Editable: plugin.Source.managed()}
	switch {
	case plugin.Source == SourceBundled:
		detail.Files = m.bundled.files(id)
	case plugin.Source.managed():
		root, err := m.openPlugin(plugin)
		if err != nil {
			return PluginDetail{}, err
		}
		defer root.Close()
		detail.Files = listFiles(root)
	}
	return detail, nil
}

// ReadFile returns a source file of a bundled or managed plugin.
func (m *Manager) ReadFile(id, name string) (string, error) {
	plugin, err := m.Get(id)
	if err != nil {
		return "", err
	}
	if !authorablePath(name) {
		return "", invalid("path must be a relative .js, .mjs, .css, .json or .md file inside the plugin")
	}
	missing := failure(model.ErrNotFound, "plugin file was not found")
	var file io.ReadCloser
	switch {
	case plugin.Source == SourceBundled:
		if file, err = m.bundled.open(id, name); err != nil {
			return "", missing
		}
	case plugin.Source.managed():
		root, err := m.openPlugin(plugin)
		if err != nil {
			return "", err
		}
		defer root.Close()
		exists, err := plainPath(root, name)
		if err != nil {
			return "", err
		}
		if !exists {
			return "", missing
		}
		if file, err = openRegular(root, name); err != nil {
			return "", missing
		}
	default:
		return "", invalid("files of a linked local folder are not read through Edzet")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAuthoredBytes+1))
	if err != nil {
		return "", failure(model.ErrUnavailable, "plugin file could not be read")
	}
	if len(data) > maxAuthoredBytes {
		return "", invalid("plugin file exceeds 256 KiB")
	}
	if !utf8.Valid(data) {
		return "", invalid("plugin file is not UTF-8 text")
	}
	return string(data), nil
}

// writeAtomic replaces name with content through a sibling temporary file,
// which the asset route never serves because its name starts with a dot.
func writeAtomic(root *os.Root, name, content string) error {
	unavailable := failure(model.ErrUnavailable, "plugin file could not be written")
	dir := path.Dir(name)
	if err := root.MkdirAll(dir, 0700); err != nil {
		return unavailable
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return unavailable
	}
	temporary := path.Join(dir, ".write-"+hex.EncodeToString(suffix))
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return unavailable
	}
	_, err = file.WriteString(content)
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(temporary, name)
	}
	if err != nil {
		_ = root.Remove(temporary)
		return unavailable
	}
	return nil
}

// Create writes a new custom plugin into the managed plugins folder and
// registers it.
func (m *Manager) Create(input CreateInput) (Plugin, error) {
	manifest := Manifest{ID: input.ID, Name: input.Name, Version: input.Version, Description: input.Description,
		Author: input.Author, Entry: defaultEntry}
	if manifest.Version == "" {
		manifest.Version = "1.0.0"
	}
	if input.StylesCSS != "" {
		manifest.Styles = []string{stylesName}
	}
	if err := manifest.normalize(); err != nil {
		return Plugin{}, err
	}
	if strings.TrimSpace(input.EntryCode) == "" {
		return Plugin{}, invalid("entryCode must hold the plugin's JavaScript module")
	}
	if err := errors.Join(authoredContent(input.EntryCode, "entryCode"), authoredContent(input.StylesCSS, "stylesCss")); err != nil {
		return Plugin{}, invalid("entryCode and stylesCss must each be UTF-8 text up to 256 KiB")
	}
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Plugin{}, invalid("plugin manifest could not be written")
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.load(); err != nil {
		return Plugin{}, err
	}
	if m.find(manifest.ID) >= 0 {
		return Plugin{}, failure(model.ErrConflict, "a plugin with id "+manifest.ID+" is already installed")
	}
	unavailable := failure(model.ErrUnavailable, "Edzet plugins folder is unavailable")
	if err := os.MkdirAll(m.pluginsDir(), 0700); err != nil {
		return Plugin{}, unavailable
	}
	managed, err := m.openManaged()
	if err != nil {
		return Plugin{}, unavailable
	}
	defer managed.Close()
	// A leftover folder is never overwritten or adopted.
	if _, err := managed.Lstat(manifest.ID); err == nil {
		return Plugin{}, failure(model.ErrConflict, "a folder named "+manifest.ID+" already exists in the Edzet plugins folder")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Plugin{}, unavailable
	}
	if err := managed.Mkdir(manifest.ID, 0700); err != nil {
		return Plugin{}, unavailable
	}
	now := m.timestamp()
	plugin := Plugin{Source: SourceCustom, Path: filepath.Join(m.pluginsDir(), manifest.ID),
		Enabled: input.Enabled, InstalledAt: now, UpdatedAt: now, Revision: 1}
	plugin.apply(manifest)
	err = func() error {
		root, err := managed.OpenRoot(manifest.ID)
		if err != nil {
			return unavailable
		}
		defer root.Close()
		files := map[string]string{ManifestName: string(encoded) + "\n", defaultEntry: input.EntryCode}
		if input.StylesCSS != "" {
			files[stylesName] = input.StylesCSS
		}
		for name, content := range files {
			if err := writeAtomic(root, name, content); err != nil {
				return err
			}
		}
		if _, err := readManifest(root); err != nil {
			return err
		}
		return m.insert(plugin)
	}()
	if err != nil {
		_ = managed.RemoveAll(manifest.ID)
		return Plugin{}, err
	}
	m.notify("create", plugin.ID)
	return plugin, nil
}

// WriteFile creates or replaces one source file of a managed plugin and bumps
// its revision so the webview reloads it. Bundled plugins and linked local
// folders are refused.
func (m *Manager) WriteFile(id, name, content string) (Plugin, error) {
	if !authorablePath(name) {
		return Plugin{}, invalid("path must be a relative .js, .mjs, .css, .json or .md file inside the plugin")
	}
	if err := authoredContent(content, "content"); err != nil {
		return Plugin{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return Plugin{}, err
	}
	previous := m.records[index].Plugin
	switch previous.Source {
	case SourceBundled:
		return Plugin{}, invalid("built-in plugins are read-only; create a custom plugin with edzet_create_plugin instead")
	case SourceLocal:
		return Plugin{}, invalid("a linked local folder is edited outside Edzet, then reloaded")
	}
	root, err := m.openPlugin(previous)
	if err != nil {
		return Plugin{}, err
	}
	defer root.Close()
	exists, err := plainPath(root, name)
	if err != nil {
		return Plugin{}, err
	}
	if !exists && len(listFiles(root)) >= maxAuthoredFiles {
		return Plugin{}, invalid("a plugin edited through Edzet can hold at most %d files", maxAuthoredFiles)
	}
	if name == ManifestName || name == legacy.PluginManifest {
		// A manifest is only accepted if it keeps the id and names files that exist.
		manifest, err := parseManifest([]byte(content))
		if err != nil {
			return Plugin{}, err
		}
		if manifest.ID != id {
			return Plugin{}, invalid("the manifest must keep the plugin id %s", id)
		}
		for _, file := range append([]string{manifest.Entry}, manifest.Styles...) {
			if exists, err := plainPath(root, file); err != nil || !exists {
				return Plugin{}, invalid("plugin file %q is missing; write it before the manifest names it", file)
			}
		}
	}
	if err := writeAtomic(root, name, content); err != nil {
		return Plugin{}, err
	}
	plugin := previous
	if manifest, err := readManifest(root); err == nil && manifest.ID == id {
		plugin.apply(manifest)
	}
	plugin.UpdatedAt = m.timestamp()
	plugin.Revision++
	m.records[index].Plugin = plugin
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return Plugin{}, err
	}
	m.notify("update", id)
	return m.view(plugin), nil
}

// Reload asks the open desktop app to load plugin files afresh. With an id it
// bumps that plugin's revision; with an empty id every enabled plugin reloads.
func (m *Manager) Reload(id string) error {
	if id == "" {
		m.notify("reload", "")
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	index, err := m.lookup(id)
	if err != nil {
		return err
	}
	previous := m.records[index].Plugin
	m.records[index].Plugin.UpdatedAt = m.timestamp()
	m.records[index].Plugin.Revision++
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return err
	}
	m.notify("reload", id)
	return nil
}
