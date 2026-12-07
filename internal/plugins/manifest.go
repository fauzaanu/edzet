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
)

const (
	// ManifestName is the file every plugin keeps at its root.
	ManifestName     = "edzet-plugin.json"
	defaultEntry     = "index.js"
	maxManifestBytes = 64 << 10
	maxAssetPath     = 512
)

var (
	idPattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	versionPattern    = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,39}$`)
	permissionPattern = regexp.MustCompile(`^[a-z][a-z0-9:._-]{0,63}$`)
)

// Manifest is the validated content of edzet-plugin.json.
type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Entry       string   `json:"entry"`
	Styles      []string `json:"styles"`
	Permissions []string `json:"permissions"`
}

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
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, invalid("%s is not valid JSON", ManifestName)
	}
	if err := manifest.normalize(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func (m *Manifest) normalize() error {
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Description = strings.TrimSpace(m.Description)
	m.Author = strings.TrimSpace(m.Author)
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
		if !permissionPattern.MatchString(permission) {
			return invalid("plugin permission %q is not a valid identifier", permission)
		}
	}
	if m.Styles == nil {
		m.Styles = []string{}
	}
	if m.Permissions == nil {
		m.Permissions = []string{}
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
