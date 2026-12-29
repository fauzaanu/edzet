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
const APIReference = `A plugin is an ES module (no build step, no npm imports) with edzet-plugin.json:
export function activate(api) { /* register everything here */ }
export function deactivate() { /* optional: only storage/settings work here */ }
Manifest (edzet-plugin.json): apiVersion (1), minEdzetVersion, id, name, version, description, author, icon (Lucide name), kind ('extension'|'theme'), entry, styles, permissions, dependencies, settingsSchema (types string|boolean|number|select|color|multiline|secret), documentKinds (Document subtypes), fileFormats ([{id,label,extensions,defaultExtension?,binary?,icon?,description?}]), theme, decks ({ themes, layouts, starters } for declarative JSON-only decks/{themes,layouts,starters}/*.json packs, zero extra permissions, namespaced as plugin:<id>:<stem>), headlessTools. "isolation" is retired and ignored. Skills in skills/<name>/SKILL.md may declare metadata.edzet-default-for (e.g. "presentation" or any document kind / plugin documentKind) to auto-enable for that kind.
Canonical permissions (18): editor:read, editor:write, workspace:read, workspace:write, media:read, media:write, ai:tools, ai:hooks, ai:provider, voice:provider, ui:css, ui:chrome, storage, network, database, runtime:go, runtime:python, runtime:r. Go rechecks database, runtime, storage, network and workspace access per session.
Trust on enable: every plugin runs in the one host runtime. GitHub, local, vault-local (.edzet/plugins/) and AI-built plugins start disabled until the user reviews the trust dialog and enables them. Safe Mode pauses third-party plugins.
Do not attempt: claiming core file extensions, accessing core SQL, host file paths, reading another plugin's data or secrets, listening on a port, spawning processes or shell commands, starting Edzet Chat or inline AI runs, steering the AI CLIs, hiding Edzet's own chrome.
api.plugin: { id, name, version, permissions }
api.document: getMeta(key, opts?), getAllMeta(opts?), setMeta(key, value, opts?), deleteMeta(key, opts?) (frontmatter under meta.<plugin-id>)
api.editor.registerFileFormatEditor(formatId, {createInitialContent?, mount(container,ctx)}) binds a declared fileFormats id to the full canvas (ui:chrome + workspace:read, add workspace:write for Add and saves). Use ctx.file.readText()/readBytes(), ctx.setDirty(true), ctx.requestSave(), ctx.signal and ctx.onExternalChange. Return {serialize, reload?, dispose?}. Standalone vault files are raw UTF-8 or binary (Uint8Array), 16 MiB max. Keep private artifacts in api.data.
api.editor: getContent(), setContent(text), getSelection(), getSelections(), getBlocks(), getActiveBlock(), getStats(text?), replaceSelection(text), insertAtCursor(text), replaceRange(start, end, text), getActiveDocument(), openDocument(id), scrollToOffset(offset), scrollToHeading(heading), setDecorations(group, decorations), clearDecorations(group?), registerInputRule(rule), registerBlockProcessor(language, { render, renderStatic }), registerSuggester, registerHoverProvider, registerGutterProvider, registerFoldProvider, registerInlineWidget, registerKeymap. Writes return false while an AI run locks the document. registerBlockRenderer is deprecated.
api.slides: getActiveSlide(), getSlides(), insertSlide(slide?, position?), updateSlide(slide, patch) (PluginSlide/SlidePatch include layout, variant, section, slots), getDesign() (editor:read), setDesign(patch) (editor:write: themeId, theme, sections, layouts), listDesigns(search?) (read-only merged catalog). api.sheets: getWorkbookSummary(), getActiveSheet(), getSelectionRange(), readRange(range, opts?), setCellValues(start, rows, opts?).
api.commands: registerSlashCommand({ id, name, description, run(ctx) }), registerCommand({ id, name, description, category, shortcut, when, run(ctx) })
api.ui: registerWorkspaceTab({ id, label, icon, openOnLoad, render(container, ctx) }) (a tab after Docs, Slides and Sheets), registerPage({ id, title, render }), activateTab(id), registerSettingsTab({ id, title, icon, render(container, ctx) }), registerMastheadButton({ id, label, title, icon, when, active, popover, onClick }), registerPanel({ id, title, icon, defaultSide, defaultVisible, render(container) }) (a right-side panel shares the one right sidebar with Chat through the far-right rail; icon defaults to the manifest icon), registerDocumentView({ id, label, icon, mode: 'replace'|'split', modes, when, render(container, doc), onUpdate }), registerSelectionAction, registerExportFormat({ id, label, ext, color, run(doc) -> string|Uint8Array|ArrayBuffer|Blob|{content,filename} }), registerCreditBalance({ id, label, read() }) (ui:chrome, sidebar Usage, returns disposer, read returns { balance: { amount, currency } }, { balance: { amount, unit: "credits" } } or { permissionsUnavailable: true }), registerStatusItem({ id, align, priority, text, tooltip, icon, modes, when, onClick, replacesCoreSlot: 'document-stats' }), registerContextMenuItem, registerSidebarBadge, openModal, confirm, showQuickPick, injectCSS(css, { scope: true | selector }), notify(message), openExternal(httpsUrl)
api.ai: registerTool({ name, description, inputSchema, execute(args, ctx) }), registerInlineAction({ id, label, hint, icon, scope, supportsRegister, prompt, systemHint, run, onApply, when }), registerChatCommand, registerContextProvider, registerMessageAction. These run only when the user or the model calls them. registerProvider({ id, name, description, icon, iconSvg, monochrome, settingsTab, defaultModel, status(), listModels(), quota(), run(request, ctx), generateImage(request, ctx) }) (ai:provider, plus network for a remote service) adds an AI provider to the model picker; request has mode, model, effort, system, prompt, history, attachments, optional imageOptions (aspectRatio, imageSize (1K, 2K, 4K or 8K where supported), quality, background, count, seed, editMode), tools and readOnly. Image models advertise image, imageEdit and supportsImageConfig. generateImage returns {mime,data,images?,text?} with the first image also in images. The context has signal, emitText, emitThinking, callTool(name, args) and heartbeat(). callTool resolves to {ok, text, images?}. Pass optional PNG/JPEG data URLs in images as image input to vision models. Keep them out of text and logs.
AI provider quota() may return {balance: {amount: 12.34, currency: "USD"}} for Usage, optionally alongside windows. Use major units and an ISO 4217 currency code for money, or replace currency with unit for credits, minutes or other units. Return {permissionsUnavailable: true} if credentials lack balance access.
api.voice: registerProvider({ id, name, description, icon, iconSvg, monochrome, settingsTab, local, defaultModel, languages, status(), listModels?(), prepare?(ctx), transcribe?(audio, options, ctx), startSession?(options, ctx) }) (voice:provider, plus network/storage as needed; up to 4 per plugin) adds a speech-to-text provider to Edzet dictation; host owns microphone capture, 16 kHz mono PCM resampling, audio.toWav(), UI and text insertion; getState() (no permission) returns { active, phase, providerKey }.
api.io: registerImporter({ id, label, extensions, import(file) }), registerPublisher({ id, label, icon, publish(doc, ctx) })
api.net (network; outbound only, rate limited in Go): request({ url, method, headers, body, ... }), stream(opts) for SSE and large bodies, connectWebSocket({ url, protocols, headers }), downloadToData({ url, path, scope, expectedSha256, onProgress }) straight to disk (also needs storage).
api.db (database): query(sql,params?,opts?), exec(sql,params?,opts?), transaction([{sql,params?}],opts?), migrate([{version,name?,sql}],opts?), info(opts?), close(opts?). Bind values with ?. One statement per string. Isolated per-plugin databases only, opts={scope:'global'|'vault',name:'main',timeoutMs,maxRows}. Reserve db/ for SQLite.
api.runtime: status() needs any runtime grant and lists installed library IDs including user-approved packages. Direct users to Settings → Runtimes for missing libraries. runGo (runtime:go), runPython (runtime:python), runR (runtime:r) take {code OR file,input?,args?,timeoutMs?} and return {ok,lang,value?,matrix?,stdout?,error?,runtimeMs}. Use JSON input and args. Built-in sandboxed Go accepts expressions or statements. Edzet-managed Python and R run with OS permissions and require trusted code. Files must be packaged .go/.py/.R scripts. Headless Go tools use handler:"go",file:"tools/name.go" and receive tool arguments as input.
api.data (storage; the plugin's own folder, scope 'global' (default) or 'vault'): readText, readBytes(path, { offset, length }), writeText, writeBytes, readStream, writeStream, stat, list, mkdir, delete, rename, usage. Relative paths only.
api.secrets (storage; OS secure storage): get, set, delete, has, keys. api.oauth (network): authorize({ authUrl, clientId, scopes, redirect: 'loopback'|'edzet', tokenUrl }) with PKCE in the system browser.
api.index / api.links / api.tags / api.tasks (workspace:read; read-only): index.query(filter), getDocument, listFolders, listMedia; links.getOutgoing, getBacklinks, getUnresolved, getGraph; tags.list, documentsByTag; tasks.list.
api.search: registerProvider({ id, label, query(text, { limit, signal }) }). api.jobs (no permission): every(intervalMs >= 5000, fn), once(at, fn), run(task({ signal, progress }), opts). Use jobs in place of setInterval and setTimeout.
api.hooks (44 hooks): addAction/addFilter/doAction/applyFilters/applyFiltersSync for app:ready, vault:open/close/change, mode:change, document:beforeOpen/open/change/close/create/delete/beforeSave/afterSave/update/rename/move/metaChange, folder:change, media:change, slide:change, sheet:change, selection:change, editor:paste, editor:drop, markdown:beforeRender/afterRender (sync, sanitized), html:css (priority 5 theme packs, 10 default, 20+ overrides), html:head, export:before/after, media:beforeImport/afterImport, theme:change, ai:prompt/response/reviewWarnings/runStart/toolCall/chatResponse/runEnd (ai:* requires ai:hooks), voice:start/stop/beforeInsert/transcript.
api.storage: get/set/patch/delete/reset with optional { scope: 'global'|'vault' }. api.settings: get(key), getAll(), set(key, value, opts?), onChange(fn).
api.workspace: listDocuments, getDocument, createDocument, updateDocument, deleteDocument, duplicateDocument, moveDocument, listFolders, createFolder, renameFolder, searchDocuments, listRevisions, createRevision, listMedia, importMedia, mediaUrl, deleteMedia, listTemplates, applyTemplate, listDocumentKinds, registerDocumentKind.
Rules: ids use lowercase letters, digits and hyphens. Labels have at most three words. Build DOM with document.createElement and textContent. Style with CSS variables: var(--ink), var(--muted), var(--accent), var(--bezel), var(--surface), var(--pill). Keep a plugin's own files in api.data and its keys in api.secrets. Edzet removes everything a plugin registered when it is disabled or reloaded.`

var authoredExtensions = []string{".js", ".mjs", ".css", ".json", ".md", ".go", ".py", ".r"}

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
	Permissions []string
	// EntryCode is the content of index.js.
	EntryCode string
	// StylesCSS, if set, becomes styles.css and is listed in the manifest.
	StylesCSS string
	Enabled   bool
	// Confirmed must be true for a newly authored plugin to start enabled
	// immediately. Otherwise it starts disabled with PendingReview: true.
	Confirmed bool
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
		return "", invalid("path must be a relative .js, .mjs, .css, .json, .md, .go, .py or .R file inside the plugin")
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
		Author: input.Author, Entry: defaultEntry, Permissions: input.Permissions}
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
	if err := m.idTaken(manifest.ID); err != nil {
		return Plugin{}, err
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

	// Stage the new plugin in a private directory and promote atomically using
	// the same leftover-folder policy as GitHub installs.
	stagingAbs, err := os.MkdirTemp(m.pluginsDir(), ".staging-")
	if err != nil {
		return Plugin{}, unavailable
	}
	stagingBase := filepath.Base(stagingAbs)
	defer func() { _ = managed.RemoveAll(stagingBase) }()

	stagedRel := filepath.Join(stagingBase, "plugin")
	if err := managed.Mkdir(stagedRel, 0700); err != nil {
		return Plugin{}, unavailable
	}
	if err := func() error {
		root, err := managed.OpenRoot(stagedRel)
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
		return nil
	}(); err != nil {
		return Plugin{}, err
	}

	if err := m.promoteManagedDir(manifest.ID, stagingBase, stagedRel); err != nil {
		return Plugin{}, err
	}

	enabled := false
	pendingReview := true
	if input.Confirmed {
		enabled = input.Enabled
		pendingReview = false
	}
	now := m.timestamp()
	plugin := Plugin{Source: SourceCustom, Path: filepath.Join(m.pluginsDir(), manifest.ID),
		Enabled: enabled, PendingReview: pendingReview, InstalledAt: now, UpdatedAt: now, Revision: 1}
	plugin.apply(manifest)
	if err := m.insert(plugin); err != nil {
		_ = managed.RemoveAll(manifest.ID)
		return Plugin{}, err
	}
	m.notify("create", plugin.ID)
	return plugin, nil
}

// WriteFile creates or replaces one source file of a managed plugin and bumps
// its revision so the webview reloads it. Bundled plugins and linked local
// folders are refused. It is for edits the user makes in Plugins Studio.
func (m *Manager) WriteFile(id, name, content string) (Plugin, error) {
	return m.writeFile(id, name, content, true)
}

// WriteFileForReview is WriteFile for an MCP client. The plugin is paused and
// marked for review, so code the user has not seen never reloads live.
func (m *Manager) WriteFileForReview(id, name, content string) (Plugin, error) {
	return m.writeFile(id, name, content, false)
}

func (m *Manager) writeFile(id, name, content string, reviewed bool) (Plugin, error) {
	if !authorablePath(name) {
		return Plugin{}, invalid("path must be a relative .js, .mjs, .css, .json, .md, .go, .py or .R file inside the plugin")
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
	operation := "update"
	if !reviewed || needsGrantReview(previous.Permissions, plugin.Permissions) {
		plugin.Enabled, plugin.PendingReview = false, true
		operation = "pending_review"
	}
	m.records[index].Plugin = plugin
	if err := m.save(); err != nil {
		m.records[index].Plugin = previous
		return Plugin{}, err
	}
	m.notify(operation, id)
	return m.view(plugin), nil
}

// Reload asks the open desktop app to load plugin files afresh. With an id it
// bumps that plugin's revision; with an empty id every enabled plugin reloads.
func (m *Manager) Reload(id string) error {
	if id == "" {
		m.refreshVaultPlugins(true)
		m.notify("reload", "")
		return nil
	}
	m.refreshVaultPlugins(false)
	m.mu.Lock()
	if err := m.load(); err != nil {
		m.mu.Unlock()
		return err
	}
	if index := m.find(id); index >= 0 {
		previous := m.records[index].Plugin
		m.records[index].Plugin.UpdatedAt = m.timestamp()
		m.records[index].Plugin.Revision++
		if err := m.save(); err != nil {
			m.records[index].Plugin = previous
			m.mu.Unlock()
			return err
		}
		m.mu.Unlock()
		m.notify("reload", id)
		return nil
	}
	if vidx := m.findVault(id); vidx >= 0 {
		dir := m.vaultPlugins[vidx].Path
		m.mu.Unlock()
		manifest, readErr := ReadManifest(dir)
		m.mu.Lock()
		vidx = m.findVault(id)
		if vidx < 0 {
			m.mu.Unlock()
			return failure(model.ErrNotFound, "plugin is not installed")
		}
		if readErr == nil && manifest.ID == id {
			m.vaultPlugins[vidx].apply(manifest)
			if needsGrantReview(m.vaultGrants[m.vaultPlugins[vidx].Path], m.vaultPlugins[vidx].Permissions) {
				m.vaultPlugins[vidx].PendingReview = true
			}
		}
		m.vaultPlugins[vidx].UpdatedAt = m.timestamp()
		m.vaultPlugins[vidx].Revision++
		if !m.effectiveVaultPlugin(m.vaultPlugins[vidx]).Enabled {
			m.sessions.RevokePlugin(id)
		}
		m.mu.Unlock()
		m.notify("reload", id)
		return nil
	}
	m.mu.Unlock()
	return failure(model.ErrNotFound, "plugin is not installed")
}
