package plugins

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"edzet/internal/model"
	"edzet/internal/vault"
)

var fileExtension = regexp.MustCompile(`^(\.[a-z0-9][a-z0-9_-]*)+$`)

func normalizeExtension(ext string) string {
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return strings.ToLower(ext)
}

// Compound suffixes must not capture an import source or any native file.
// Bare JSON is reserved but a specific suffix such as .canvas.json is fine.
func reservedExtension(ext string) bool {
	if _, ok := vault.MediaPath("file" + ext); ok || vault.IsDocument(ext) || ext == ".json" {
		return true
	}
	switch path.Ext(ext) {
	case ".canvas", ".design", ".slides", ".sheets", ".md", ".markdown", ".txt", ".html", ".htm",
		".docx", ".doc", ".rtf", ".odt", ".webarchive", ".pdf", ".ppt", ".pptx", ".odp",
		".xlsx", ".xls", ".csv", ".tsv", ".ods", ".zip", ".xml",
		".db", ".sqlite", ".sqlite3", ".db3", ".db-shm", ".db-wal", ".db-journal",
		".db3-shm", ".db3-wal", ".db3-journal",
		".sqlite-shm", ".sqlite-wal", ".sqlite-journal", ".sqlite3-shm", ".sqlite3-wal", ".sqlite3-journal":
		return true
	}
	return false
}

func overlaps(a, b string) bool {
	return strings.HasSuffix(a, b) || strings.HasSuffix(b, a)
}

func (m *Manifest) validateFileFormats() error {
	if len(m.FileFormats) > 32 {
		return invalid("fileFormats may contain at most 32 formats")
	}
	ids := map[string]bool{}
	var extensions []string
	for i := range m.FileFormats {
		f := &m.FileFormats[i]
		if !docKindIDPattern.MatchString(f.ID) || ids[f.ID] {
			return invalid("fileFormats id %q must be a unique lowercase slug", f.ID)
		}
		ids[f.ID] = true
		if !plainText(f.Label, 60) || strings.ContainsAny(f.Label, "\n\t\u2028\u2029") || strings.TrimSpace(f.Label) == "" {
			return invalid("fileFormats %q needs a single-line label of 1–60 characters", f.ID)
		}
		f.Label = strings.TrimSpace(f.Label)
		if f.Icon != "" && !iconPattern.MatchString(f.Icon) {
			return invalid("invalid fileFormats icon for %q", f.ID)
		}
		if !plainText(f.Description, 240) {
			return invalid("invalid fileFormats description for %q", f.ID)
		}
		if len(f.Extensions) == 0 || len(f.Extensions) > 8 {
			return invalid("fileFormats %q needs 1–8 extensions", f.ID)
		}
		for j, raw := range f.Extensions {
			ext := normalizeExtension(raw)
			if len(ext) > 48 || !fileExtension.MatchString(ext) || reservedExtension(ext) {
				return invalid("fileFormats extension %q is invalid or reserved by Edzet", raw)
			}
			for _, existing := range extensions {
				if overlaps(existing, ext) {
					return invalid("fileFormats extension %q conflicts with %q", ext, existing)
				}
			}
			extensions = append(extensions, ext)
			f.Extensions[j] = ext
		}
		if f.DefaultExtension == "" {
			f.DefaultExtension = f.Extensions[0]
		} else {
			f.DefaultExtension = normalizeExtension(f.DefaultExtension)
			if !slices.Contains(f.Extensions, f.DefaultExtension) {
				return invalid("fileFormats %q defaultExtension must be in extensions", f.ID)
			}
		}
	}
	return nil
}

func cloneFileFormats(formats []FileFormatSpec) []FileFormatSpec {
	out := slices.Clone(formats)
	for i := range out {
		out[i].Extensions = slices.Clone(out[i].Extensions)
	}
	return out
}

// Extension preserves the original casing on disk, including compound suffixes.
func (f FileFormatSpec) Extension(name string) string {
	base := path.Base(name)
	for _, ext := range f.Extensions {
		if len(base) > len(ext) && strings.EqualFold(base[len(base)-len(ext):], ext) {
			return base[len(base)-len(ext):]
		}
	}
	return ""
}

// Claim all suffixes together. A failed registration leaves every existing editor intact.
func (sm *SessionManager) RegisterFileFormat(s *PluginSession, id string) error {
	if !s.HasPermission("ui:chrome") || !s.HasPermission("workspace:read") {
		return sessionRefused("file editors require ui:chrome and workspace:read")
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.byToken[s.Token] != s || s.Ctx.Err() != nil {
		return sessionRefused("plugin session was revoked")
	}
	i := slices.IndexFunc(s.formats, func(f FileFormatSpec) bool { return f.ID == id })
	if i < 0 {
		return invalid("declare %q in fileFormats before registering an editor", id)
	}
	f := s.formats[i]
	for _, owner := range sm.byToken {
		for _, bound := range owner.bindings {
			for _, ext := range f.Extensions {
				for _, claimed := range bound.Extensions {
					if overlaps(claimed, ext) {
						return failure(model.ErrConflict, fmt.Sprintf("%s conflicts with %s registered by %s. Disable that editor or choose another extension.", ext, claimed, owner.PluginID))
					}
				}
			}
		}
	}
	if s.bindings == nil {
		s.bindings = make(map[string]FileFormatSpec)
	}
	s.bindings[id] = f
	return nil
}

func (sm *SessionManager) UnregisterFileFormat(s *PluginSession, id string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	delete(s.bindings, id)
}

func (sm *SessionManager) FileFormat(s *PluginSession, id string) (FileFormatSpec, error) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	if f, ok := s.bindings[id]; ok {
		return f, nil
	}
	return FileFormatSpec{}, sessionRefused("this session has no active editor for that format")
}

func (sm *SessionManager) revokeFileSessions() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, s := range sm.byToken {
		if len(s.formats) > 0 {
			sm.revoke(s)
		}
	}
}

// VaultFormat is metadata for Files only. A declaration without a live editor
// allows the user to find the file and see the recovery view, never read bytes.
type VaultFormat struct {
	PluginID string
	Spec     FileFormatSpec
}

func (m *Manager) VaultFormats() ([]VaultFormat, error) {
	list, err := m.List()
	if err != nil {
		return nil, err
	}
	var formats []VaultFormat
	m.sessions.mu.RLock()
	defer m.sessions.mu.RUnlock()
	for _, s := range m.sessions.byToken {
		for _, f := range s.bindings {
			formats = append(formats, VaultFormat{s.PluginID, f})
		}
	}
	for _, p := range list {
		for _, f := range p.FileFormats {
			formats = append(formats, VaultFormat{p.ID, f})
		}
	}
	return formats, nil
}
