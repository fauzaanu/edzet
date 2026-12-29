// Package plugins manages Edzet plugin packages: their manifests, the
// registry of installed plugins, per-plugin settings and the confined asset
// route that serves plugin code to the desktop webview.
package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"edzet/internal/legacy"
	"edzet/internal/model"
	"edzet/internal/version"
	"slices"
	"strconv"
)

const (
	// ManifestName is the file every plugin keeps at its root.
	ManifestName     = "edzet-plugin.json"
	defaultEntry     = "index.js"
	maxManifestBytes = 64 << 10
	maxAssetPath     = 512
)

var (
	idPattern           = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	versionPattern      = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,39}$`)
	semverPattern       = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
	iconPattern         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	settingKeyPattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)
	docKindIDPattern    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,47}$`)
	cssTokenNamePattern = regexp.MustCompile(`^--[a-zA-Z0-9_-]{1,64}$`)
)

// canonicalPermissionsList defines the canonical plugin capability strings.
var canonicalPermissionsList = []string{
	"editor:read",
	"editor:write",
	"workspace:read",
	"workspace:write",
	"media:read",
	"media:write",
	"ai:tools",
	"ai:hooks",
	"ai:provider",
	"voice:provider",
	"ui:css",
	"ui:chrome",
	"storage",
	"network",
	"database",
	"runtime:go",
	"runtime:python",
	"runtime:r",
}

var canonicalPermissionsSet = func() map[string]bool {
	m := make(map[string]bool, len(canonicalPermissionsList))
	for _, p := range canonicalPermissionsList {
		m[p] = true
	}
	return m
}()

var knownManifestKeys = map[string]bool{
	"apiVersion":      true,
	"minEdzetVersion": true,
	"id":              true,
	"name":            true,
	"version":         true,
	"description":     true,
	"author":          true,
	"icon":            true,
	"kind":            true,
	"internal":        true,
	"isolation":       true,
	"entry":           true,
	"styles":          true,
	"permissions":     true,
	"dependencies":    true,
	"settingsSchema":  true,
	"documentKinds":   true,
	"fileFormats":     true,
	"theme":           true,
	"decks":           true,
	"headlessTools":   true,
}

var validSettingTypes = map[string]bool{
	"string":    true,
	"boolean":   true,
	"number":    true,
	"select":    true,
	"color":     true,
	"multiline": true,
	// A secret is kept in the operating system's secure storage, never in settings.
	"secret": true,
}

var validHeadlessHandlers = map[string]bool{
	"template":         true,
	"reading_stats":    true,
	"word_count":       true,
	"json_transform":   true,
	"frontmatter_read": true,
	// These read the open vault's index or the plugin's own data folder.
	"index_query": true,
	"link_graph":  true,
	"task_list":   true,
	"data_read":   true,
	// A sandboxed WebAssembly module of the plugin. See wasm_runner.go.
	"wasm": true,
	"go":   true,
}

// CanonicalPermissions returns a copy of the canonical plugin permissions.
func CanonicalPermissions() []string {
	return slices.Clone(canonicalPermissionsList)
}

// HasPermission reports whether perms contains perm.
func HasPermission(perms []string, perm string) bool {
	return slices.Contains(perms, perm)
}

// SettingOption describes one choice in a select setting field.
type SettingOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// SettingField declares one typed setting in a plugin's settingsSchema.
type SettingField struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Description string          `json:"description,omitempty"`
	Type        string          `json:"type"` // "string" | "boolean" | "number" | "select" | "color" | "multiline" | "secret"
	Default     any             `json:"default,omitempty"`
	Options     []SettingOption `json:"options,omitempty"`
	Min         *float64        `json:"min,omitempty"`
	Max         *float64        `json:"max,omitempty"`
	Placeholder string          `json:"placeholder,omitempty"`
	// Section puts the field under a heading and Group in a fieldset inside it.
	Section string `json:"section,omitempty"`
	Group   string `json:"group,omitempty"`
	// When shows the field only while another field of the schema has a value.
	When *SettingCondition `json:"when,omitempty"`
}

// SettingCondition shows a settings field depending on another field's value.
// Exactly one of Equals, NotEquals and Truthy is set.
type SettingCondition struct {
	Key       string `json:"key"`
	Equals    any    `json:"equals,omitempty"`
	NotEquals any    `json:"notEquals,omitempty"`
	Truthy    *bool  `json:"truthy,omitempty"`
}

// settingScalar reports whether a condition value is a string, number or boolean.
func settingScalar(value any) bool {
	switch v := value.(type) {
	case string:
		return plainText(v, 200)
	case bool, float64, int, int64, json.Number:
		return true
	}
	return false
}

// FileFormatSpec describes a plugin-owned file, independent of Markdown documents.
type FileFormatSpec struct {
	ID               string   `json:"id"`
	Label            string   `json:"label"`
	Extensions       []string `json:"extensions"`
	DefaultExtension string   `json:"defaultExtension"`
	Binary           bool     `json:"binary,omitempty"`
	Icon             string   `json:"icon,omitempty"`
	Description      string   `json:"description,omitempty"`
}

// DocumentKindSpec declares a custom document kind contributed by a plugin.
type DocumentKindSpec struct {
	ID                  string         `json:"id"`
	Label               string         `json:"label"`
	Icon                string         `json:"icon,omitempty"`
	DefaultTemplate     string         `json:"defaultTemplate,omitempty"`
	FrontmatterDefaults map[string]any `json:"frontmatterDefaults,omitempty"`
	PreferredView       string         `json:"preferredView,omitempty"`
}

// ThemeSpec declares CSS custom properties and fonts for a theme plugin.
type ThemeSpec struct {
	Label       string            `json:"label,omitempty"`
	Tokens      map[string]string `json:"tokens,omitempty"`
	LightTokens map[string]string `json:"lightTokens,omitempty"`
	DarkTokens  map[string]string `json:"darkTokens,omitempty"`
	Fonts       map[string]string `json:"fonts,omitempty"`
}

// DeckPacksSpec declares optional slide deck design packs shipped by a plugin.
// Entries may be directory paths (such as "decks/themes") or individual .json files.
type DeckPacksSpec struct {
	Themes   []string `json:"themes,omitempty"`
	Layouts  []string `json:"layouts,omitempty"`
	Starters []string `json:"starters,omitempty"`
}

// HeadlessToolSpec declares a plugin tool that can execute in Go without a desktop webview.
type HeadlessToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
	Handler     string         `json:"handler"`
	Template    string         `json:"template,omitempty"`
	// WasmModule is the .wasm file of a "wasm" handler, inside the plugin folder.
	WasmModule string `json:"wasmModule,omitempty"`
	// File names the packaged script for a Go tool.
	File string `json:"file,omitempty"`
}

// Manifest is the validated content of edzet-plugin.json.
type Manifest struct {
	APIVersion      int                `json:"apiVersion,omitempty"`
	MinEdzetVersion string             `json:"minEdzetVersion,omitempty"`
	ID              string             `json:"id"`
	Name            string             `json:"name"`
	Version         string             `json:"version"`
	Description     string             `json:"description"`
	Author          string             `json:"author,omitempty"`
	Icon            string             `json:"icon,omitempty"`
	Kind            string             `json:"kind,omitempty"`
	Internal        bool               `json:"internal,omitempty"`
	Isolation       string             `json:"isolation,omitempty"`
	Entry           string             `json:"entry,omitempty"`
	Styles          []string           `json:"styles,omitempty"`
	Permissions     []string           `json:"permissions,omitempty"`
	Dependencies    []string           `json:"dependencies,omitempty"`
	SettingsSchema  []SettingField     `json:"settingsSchema,omitempty"`
	FileFormats     []FileFormatSpec   `json:"fileFormats,omitempty"`
	DocumentKinds   []DocumentKindSpec `json:"documentKinds,omitempty"`
	Theme           *ThemeSpec         `json:"theme,omitempty"`
	Decks           *DeckPacksSpec     `json:"decks,omitempty"`
	HeadlessTools   []HeadlessToolSpec `json:"headlessTools,omitempty"`
	// Warnings holds non-fatal manifest warnings (such as unknown top-level keys).
	Warnings []string `json:"-"`
}

const isolationDeprecated = `manifest field "isolation" is deprecated and ignored; all plugins run in Edzet's unified host runtime with Go-side confinement`

func invalid(format string, args ...any) error {
	return &model.Error{Code: model.ErrValidation, Message: fmt.Sprintf(format, args...)}
}

// ValidID reports whether id is a safe plugin slug.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// validAssetPath accepts a clean, slash-separated path that stays inside the
// plugin root and names no hidden file or directory.
func validAssetPath(name string) bool {
	if name == "" || len(name) > maxAssetPath || !utf8.ValidString(name) || !filepath.IsLocal(name) ||
		strings.ContainsAny(name, "\\:\x00") || name != path.Clean(name) {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

func plainText(value string, limit int) bool {
	if utf8.RuneCountInString(value) > limit || !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

// ReadManifest reads and validates the manifest in dir. Files are opened
// through an os.Root so a symlink cannot point the manifest, the entry or a
// stylesheet outside the plugin folder.
func ReadManifest(dir string) (Manifest, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Manifest{}, invalid("plugin folder is unavailable")
	}
	defer root.Close()
	return readManifest(root)
}

func readManifest(root *os.Root) (Manifest, error) {
	return readManifestFrom(func(name string) (io.ReadCloser, error) { return openRegular(root, name) })
}

// readManifestFrom validates a manifest and the files it names. open returns
// regular files inside the plugin only.
func readManifestFrom(open func(name string) (io.ReadCloser, error)) (Manifest, error) {
	file, err := open(ManifestName)
	// Plugins written before the rename keep their earlier manifest name.
	if errors.Is(err, os.ErrNotExist) {
		file, err = open(legacy.PluginManifest)
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Manifest{}, invalid("%s was not found in the plugin folder", ManifestName)
		}
		return Manifest{}, invalid("%s must be a regular file inside the plugin folder", ManifestName)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxManifestBytes+1))
	if err != nil {
		return Manifest{}, invalid("%s could not be read", ManifestName)
	}
	manifest, err := parseManifest(data)
	if err != nil {
		return Manifest{}, err
	}
	for _, name := range append([]string{manifest.Entry}, manifest.Styles...) {
		file, err := open(name)
		if err != nil {
			return Manifest{}, invalid("plugin file %q is missing or leaves the plugin folder", name)
		}
		file.Close()
	}
	return manifest, nil
}

// parseManifest validates the content of a manifest without checking that the
// files it names exist.
func parseManifest(data []byte) (Manifest, error) {
	if len(data) > maxManifestBytes {
		return Manifest{}, invalid("%s exceeds 64 KiB", ManifestName)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Manifest{}, invalid("%s is not valid JSON", ManifestName)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, invalid("%s is not valid JSON", ManifestName)
	}
	var unknownKeys []string
	for k := range raw {
		if !knownManifestKeys[k] {
			unknownKeys = append(unknownKeys, k)
		}
	}
	if len(unknownKeys) > 0 {
		slices.Sort(unknownKeys)
		for _, k := range unknownKeys {
			manifest.Warnings = append(manifest.Warnings, fmt.Sprintf("unknown manifest key %q", k))
		}
	}
	if err := manifest.normalize(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func parseSemver(v string) (major, minor, patch int, ok bool) {
	m := semverPattern.FindStringSubmatch(strings.TrimSpace(v))
	if len(m) != 4 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[1])
	min, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return maj, min, pat, true
}

func compareSemver(a, b string) (int, bool) {
	aMaj, aMin, aPat, okA := parseSemver(a)
	bMaj, bMin, bPat, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	if aMaj != bMaj {
		if aMaj < bMaj {
			return -1, true
		}
		return 1, true
	}
	if aMin != bMin {
		if aMin < bMin {
			return -1, true
		}
		return 1, true
	}
	if aPat != bPat {
		if aPat < bPat {
			return -1, true
		}
		return 1, true
	}
	return 0, true
}

func (m *Manifest) normalize() error {
	if m.APIVersion == 0 {
		m.APIVersion = 1
	}
	if m.APIVersion != 1 {
		return invalid("plugin apiVersion %d is not supported (expected 1)", m.APIVersion)
	}
	m.MinEdzetVersion = strings.TrimSpace(m.MinEdzetVersion)
	if m.MinEdzetVersion != "" {
		if _, _, _, ok := parseSemver(m.MinEdzetVersion); !ok {
			return invalid("plugin minEdzetVersion %q must be a semantic version such as 0.1.0", m.MinEdzetVersion)
		}
		if cmp, ok := compareSemver(version.Version, m.MinEdzetVersion); ok && cmp < 0 {
			return invalid("plugin requires Edzet %s or newer (current version is %s)", m.MinEdzetVersion, version.Version)
		}
	}
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Description = strings.TrimSpace(m.Description)
	m.Author = strings.TrimSpace(m.Author)
	m.Icon = strings.TrimSpace(m.Icon)
	m.Kind = strings.TrimSpace(m.Kind)
	m.Isolation = strings.TrimSpace(m.Isolation)
	if !ValidID(m.ID) {
		return invalid("plugin id must match %s", idPattern)
	}
	if m.Name == "" || !plainText(m.Name, 80) || strings.ContainsAny(m.Name, "\n\t") {
		return invalid("plugin name must be 1 to 80 characters on one line")
	}
	if m.Version == "" {
		m.Version = "0.0.0"
	}
	if !versionPattern.MatchString(m.Version) {
		return invalid("plugin version must be a short version string such as 1.2.0")
	}
	if !plainText(m.Description, 500) || !plainText(m.Author, 120) {
		return invalid("plugin description or author is too long")
	}
	if m.Icon != "" && !iconPattern.MatchString(m.Icon) {
		return invalid("plugin icon %q must be a valid Lucide icon name", m.Icon)
	}
	if m.Kind == "" {
		m.Kind = "extension"
	}
	if m.Kind != "extension" && m.Kind != "theme" {
		return invalid("plugin kind %q must be \"extension\" or \"theme\"", m.Kind)
	}
	// Earlier manifests chose "host" or "sandbox". There is one runtime now, so
	// the field loads, does nothing and says so.
	if m.Isolation != "" {
		m.Isolation = ""
		if !slices.Contains(m.Warnings, isolationDeprecated) {
			m.Warnings = append(m.Warnings, isolationDeprecated)
		}
	}
	if m.Entry == "" {
		m.Entry = defaultEntry
	}
	if !validAssetPath(m.Entry) || !hasExtension(m.Entry, ".js", ".mjs") {
		return invalid("plugin entry must be a relative .js or .mjs path inside the plugin folder")
	}
	if len(m.Styles) > 16 {
		return invalid("a plugin can list at most 16 stylesheets")
	}
	for _, style := range m.Styles {
		if !validAssetPath(style) || !hasExtension(style, ".css") {
			return invalid("plugin styles must be relative .css paths inside the plugin folder")
		}
	}
	if len(m.Permissions) > 32 {
		return invalid("a plugin can list at most 32 permissions")
	}
	for _, permission := range m.Permissions {
		if !canonicalPermissionsSet[permission] {
			return invalid("plugin permission %q is not a canonical permission", permission)
		}
	}
	if len(m.Dependencies) > 32 {
		return invalid("a plugin can list at most 32 dependencies")
	}
	for _, dep := range m.Dependencies {
		if !ValidID(dep) {
			return invalid("plugin dependency %q is not a valid plugin id", dep)
		}
		if dep == m.ID {
			return invalid("plugin cannot depend on itself")
		}
	}
	if err := m.validateSettingsSchema(); err != nil {
		return err
	}
	if err := m.validateFileFormats(); err != nil {
		return err
	}
	if err := m.validateDocumentKinds(); err != nil {
		return err
	}
	if err := m.validateTheme(); err != nil {
		return err
	}
	if err := m.validateDecks(); err != nil {
		return err
	}
	if err := m.validateHeadlessTools(); err != nil {
		return err
	}
	if m.Styles == nil {
		m.Styles = []string{}
	}
	if m.Permissions == nil {
		m.Permissions = []string{}
	}
	return nil
}

func (m *Manifest) validateSettingsSchema() error {
	if len(m.SettingsSchema) > 64 {
		return invalid("a plugin can declare at most 64 settings fields")
	}
	seen := map[string]bool{}
	for i := range m.SettingsSchema {
		f := &m.SettingsSchema[i]
		f.Key = strings.TrimSpace(f.Key)
		f.Label = strings.TrimSpace(f.Label)
		f.Type = strings.TrimSpace(f.Type)
		if !settingKeyPattern.MatchString(f.Key) {
			return invalid("settingsSchema key %q is not a valid identifier", f.Key)
		}
		if seen[f.Key] {
			return invalid("settingsSchema key %q is declared twice", f.Key)
		}
		seen[f.Key] = true
		if f.Label == "" || !plainText(f.Label, 80) {
			return invalid("settingsSchema field %q needs a label up to 80 characters", f.Key)
		}
		if !plainText(f.Description, 300) {
			return invalid("settingsSchema field %q description is too long", f.Key)
		}
		if !validSettingTypes[f.Type] {
			return invalid("settingsSchema field %q has unsupported type %q", f.Key, f.Type)
		}
		if f.Type == "select" && len(f.Options) == 0 {
			return invalid("settingsSchema select field %q must provide at least one option", f.Key)
		}
		if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			return invalid("settingsSchema field %q has min greater than max", f.Key)
		}
		f.Section = strings.TrimSpace(f.Section)
		f.Group = strings.TrimSpace(f.Group)
		for _, heading := range []string{f.Section, f.Group} {
			if !plainText(heading, 60) || strings.ContainsAny(heading, "\n\t") {
				return invalid("settingsSchema field %q section and group must be one line up to 60 characters", f.Key)
			}
		}
	}
	// A condition names another field of this schema, which may be declared later.
	for i := range m.SettingsSchema {
		f := &m.SettingsSchema[i]
		if f.When == nil {
			continue
		}
		f.When.Key = strings.TrimSpace(f.When.Key)
		if !seen[f.When.Key] {
			return invalid("settingsSchema field %q has a when condition on unknown key %q", f.Key, f.When.Key)
		}
		if f.When.Key == f.Key {
			return invalid("settingsSchema field %q cannot depend on itself", f.Key)
		}
		for _, other := range m.SettingsSchema {
			if other.Key == f.When.Key && other.Type == "secret" {
				return invalid("settingsSchema field %q cannot depend on the secret %q", f.Key, other.Key)
			}
		}
		set := 0
		for _, value := range []any{f.When.Equals, f.When.NotEquals} {
			if value == nil {
				continue
			}
			set++
			if !settingScalar(value) {
				return invalid("settingsSchema field %q when values must be a string, number or boolean", f.Key)
			}
		}
		if f.When.Truthy != nil {
			set++
		}
		if set != 1 {
			return invalid("settingsSchema field %q when needs exactly one of equals, notEquals and truthy", f.Key)
		}
	}
	return nil
}

func (m *Manifest) validateDocumentKinds() error {
	if len(m.DocumentKinds) > 32 {
		return invalid("a plugin can declare at most 32 document kinds")
	}
	seen := map[string]bool{}
	for i := range m.DocumentKinds {
		k := &m.DocumentKinds[i]
		k.ID = strings.TrimSpace(k.ID)
		k.Label = strings.TrimSpace(k.Label)
		if !docKindIDPattern.MatchString(k.ID) {
			return invalid("documentKinds id %q must be a lowercase slug", k.ID)
		}
		if seen[k.ID] {
			return invalid("documentKinds id %q is declared twice", k.ID)
		}
		seen[k.ID] = true
		if k.Label == "" || !plainText(k.Label, 80) {
			return invalid("documentKinds %q needs a label up to 80 characters", k.ID)
		}
		if k.Icon != "" && !iconPattern.MatchString(k.Icon) {
			return invalid("documentKinds %q icon %q is not a valid Lucide icon name", k.ID, k.Icon)
		}
	}
	return nil
}

func (m *Manifest) validateTheme() error {
	if m.Theme == nil {
		return nil
	}
	for _, group := range []map[string]string{m.Theme.Tokens, m.Theme.LightTokens, m.Theme.DarkTokens} {
		for k, v := range group {
			if !cssTokenNamePattern.MatchString(k) {
				return invalid("theme token %q must start with -- and contain only safe CSS identifier characters", k)
			}
			if !plainText(v, 256) {
				return invalid("theme token %q has an invalid value", k)
			}
		}
	}
	return nil
}

func (m *Manifest) validateDecks() error {
	if m.Decks == nil {
		return nil
	}
	check := func(kind string, entries []string) error {
		if len(entries) > 64 {
			return invalid("decks.%s can list at most 64 entries", kind)
		}
		for i, raw := range entries {
			trimmed := strings.TrimSpace(raw)
			entries[i] = trimmed
			if !validAssetPath(trimmed) {
				return invalid("decks.%s path %q must be a relative path inside the plugin folder", kind, raw)
			}
		}
		return nil
	}
	if err := check("themes", m.Decks.Themes); err != nil {
		return err
	}
	if err := check("layouts", m.Decks.Layouts); err != nil {
		return err
	}
	if err := check("starters", m.Decks.Starters); err != nil {
		return err
	}
	return nil
}

func (m *Manifest) validateHeadlessTools() error {
	if len(m.HeadlessTools) > 32 {
		return invalid("a plugin can declare at most 32 headless tools")
	}
	seen := map[string]bool{}
	for i := range m.HeadlessTools {
		t := &m.HeadlessTools[i]
		t.Name = strings.TrimSpace(t.Name)
		t.Description = strings.TrimSpace(t.Description)
		t.Handler = strings.TrimSpace(t.Handler)
		if !toolNamePattern.MatchString(t.Name) {
			return invalid("headlessTools name %q must be snake_case", t.Name)
		}
		if seen[t.Name] {
			return invalid("headlessTools name %q is declared twice", t.Name)
		}
		seen[t.Name] = true
		if t.Description == "" || !plainText(t.Description, 500) {
			return invalid("headlessTools %q needs a description up to 500 characters", t.Name)
		}
		if !validHeadlessHandlers[t.Handler] {
			return invalid("headlessTools %q has unsupported handler %q", t.Name, t.Handler)
		}
		t.WasmModule = strings.TrimSpace(t.WasmModule)
		switch {
		case t.Handler == "go" && !HasPermission(m.Permissions, "runtime:go"):
			return invalid("headlessTools %q needs the runtime:go permission", t.Name)
		case t.Handler == "go" && (!validAssetPath(t.File) || !hasExtension(t.File, ".go")):
			return invalid("headlessTools %q needs file, a .go file inside the plugin", t.Name)
		case t.Handler != "go" && t.File != "":
			return invalid("headlessTools %q sets file without the go handler", t.Name)
		case t.Handler != "wasm" && t.WasmModule != "":
			return invalid("headlessTools %q sets wasmModule without the wasm handler", t.Name)
		case t.Handler == "wasm" && (!validAssetPath(t.WasmModule) || !hasExtension(t.WasmModule, ".wasm")):
			return invalid("headlessTools %q needs wasmModule, a .wasm file inside the plugin", t.Name)
		}
		if t.InputSchema != nil {
			if raw, err := json.Marshal(t.InputSchema); err != nil || len(raw) > maxSchemaBytes {
				return invalid("headlessTools %q inputSchema exceeds 16 KiB", t.Name)
			}
		}
	}
	return nil
}

func hasExtension(name string, extensions ...string) bool {
	ext := strings.ToLower(path.Ext(name))
	for _, candidate := range extensions {
		if ext == candidate {
			return true
		}
	}
	return false
}

// openRegular opens a regular file below root. os.Root refuses symlinks that
// resolve outside the root, and the Stat check refuses directories and devices.
func openRegular(root *os.Root, name string) (*os.File, error) {
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("not a regular file")
	}
	return file, nil
}
