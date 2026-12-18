package plugins

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"edzet/internal/model"
)

const (
	templatesDirectory = "templates"
	maxPackFileBytes   = 256 << 10
)

type packTemplateJSON struct {
	Name    string          `json:"name"`
	Kind    string          `json:"kind"`
	Title   string          `json:"title,omitempty"`
	Body    string          `json:"body,omitempty"`
	Content json.RawMessage `json:"content,omitempty"`
}

// PluginTemplates loads declarative templates/*.json and templates/*.md from
// all currently enabled plugins. IDs are stable and prefixed "plugin:<pluginId>:<name>".
func (m *Manager) PluginTemplates() []model.Template {
	if m == nil {
		return nil
	}
	rev := m.ToolsRevision()
	m.templatesMu.Lock()
	if m.templatesValid && m.templatesRev == rev {
		out := slices.Clone(m.templates)
		m.templatesMu.Unlock()
		return out
	}
	m.templatesMu.Unlock()

	list, err := m.List()
	if err != nil {
		return nil
	}
	var out []model.Template
	hasLocal := false
	for _, p := range list {
		if !p.Enabled || p.Error != "" {
			continue
		}
		if p.Source == SourceLocal {
			hasLocal = true
		}
		files := m.readPackDir(p, templatesDirectory, ".json", ".md")
		for _, f := range files {
			if tpl, ok := parsePackTemplate(p.ID, f.name, f.data); ok {
				out = append(out, tpl)
			}
		}
	}
	if !hasLocal && m.ToolsRevision() == rev {
		m.templatesMu.Lock()
		m.templates = slices.Clone(out)
		m.templatesRev = rev
		m.templatesValid = true
		m.templatesMu.Unlock()
	}
	return out
}

type packFile struct {
	name string
	data []byte
}

func (m *Manager) readPackDir(p Plugin, dir string, exts ...string) []packFile {
	var results []packFile
	if p.Source == SourceBundled {
		if !m.bundled.has(p.ID) {
			return nil
		}
		entries, err := fs.ReadDir(m.bundled.roots[p.ID], dir)
		if err != nil {
			return nil
		}
		for _, entry := range entries {
			if entry.IsDir() || !hasExtension(entry.Name(), exts...) {
				continue
			}
			data, err := m.bundled.read(p.ID, path.Join(dir, entry.Name()))
			if err != nil || len(data) > maxPackFileBytes {
				continue
			}
			results = append(results, packFile{name: entry.Name(), data: data})
		}
		slices.SortFunc(results, func(a, b packFile) int { return strings.Compare(a.name, b.name) })
		return results
	}

	root, err := os.OpenRoot(p.Path)
	if err != nil {
		return nil
	}
	defer root.Close()
	sub, err := root.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer sub.Close()
	entries, err := fs.ReadDir(sub.FS(), ".")
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() || !hasExtension(entry.Name(), exts...) {
			continue
		}
		f, err := openRegular(sub, entry.Name())
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxPackFileBytes+1))
		f.Close()
		if err != nil || len(data) > maxPackFileBytes {
			continue
		}
		results = append(results, packFile{name: entry.Name(), data: data})
	}
	slices.SortFunc(results, func(a, b packFile) int { return strings.Compare(a.name, b.name) })
	return results
}

func parsePackTemplate(pluginID, filename string, data []byte) (model.Template, bool) {
	stem := strings.TrimSuffix(filename, path.Ext(filename))
	id := "plugin:" + pluginID + ":" + stem

	if strings.EqualFold(path.Ext(filename), ".md") {
		text := string(data)
		meta := parseSimpleFrontmatter(text)
		body := text
		if strings.HasPrefix(strings.TrimPrefix(text, "\uFEFF"), "---\n") {
			rest := strings.TrimPrefix(text, "\uFEFF")[4:]
			if idx := strings.Index(rest, "\n---"); idx >= 0 {
				body = strings.TrimLeft(rest[idx+4:], "\r\n")
			}
		}
		name := meta["name"]
		if name == "" {
			name = stem
		}
		kind := model.DocumentKind(meta["kind"])
		if kind == "" {
			kind = model.DocumentNote
		}
		title := meta["title"]
		if title == "" {
			title = name
		}
		content, _ := json.Marshal(map[string]any{
			"title": title,
			"body":  body,
			"kind":  kind,
		})
		return model.Template{
			Record:  model.Record{ID: id, Version: 1},
			Name:    name,
			Kind:    kind,
			Content: content,
		}, true
	}

	var raw packTemplateJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return model.Template{}, false
	}
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		name = stem
	}
	kind := model.DocumentKind(strings.TrimSpace(raw.Kind))
	if kind == "" {
		kind = model.DocumentNote
	}
	content := raw.Content
	if len(content) == 0 {
		title := raw.Title
		if title == "" {
			title = name
		}
		content, _ = json.Marshal(map[string]any{
			"title": title,
			"body":  raw.Body,
			"kind":  kind,
		})
	}
	return model.Template{
		Record:  model.Record{ID: id, Version: 1},
		Name:    name,
		Kind:    kind,
		Content: content,
	}, true
}
