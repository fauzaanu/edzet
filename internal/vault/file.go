// Package vault implements Edzet' portable YAML and Markdown files and confined
// filesystem operations. SQLite indexes those files in the application layer.
package vault

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"edzet/internal/browser/trail"
	"edzet/internal/model"
	"gopkg.in/yaml.v3"
)

const (
	Extension  = ".edzet"
	VersionKey = "edzet"
	DetailsKey = "edzet_details"
)

// format is one generation of the document format. Existing files keep their
// extension and keys when saved; only new documents use the current format.
type format struct{ extension, version, details string }

// formats is ordered newest first.
var formats = []format{
	{Extension, VersionKey, DetailsKey},
	{".fuse", "fuse", "fuse_details"},
	{".dives", "dives", "dives_details"},
}

// Extensions returns the extensions of every readable document format.
func Extensions() []string {
	result := make([]string, len(formats))
	for i, item := range formats {
		result[i] = item.extension
	}
	return result
}

func IsDocument(name string) bool {
	ext := filepath.Ext(name)
	return slices.ContainsFunc(formats, func(item format) bool { return strings.EqualFold(ext, item.extension) })
}

// key picks the frontmatter key to use for the file at name: the one for its
// own format if present, then any other the file already has, and otherwise
// the one its format writes.
func (f File) key(name string, of func(format) string) string {
	own := formats[0]
	for _, item := range formats {
		if strings.EqualFold(filepath.Ext(name), item.extension) {
			own = item
		}
	}
	for _, item := range append([]format{own}, formats...) {
		if f.Has(of(item)) {
			return of(item)
		}
	}
	return of(own)
}

func versionKey(item format) string { return item.version }
func detailsKey(item format) string { return item.details }

// SetVersion marks the format version of the file saved at name.
func (f *File) SetVersion(name string) error { return f.Set(f.key(name, versionKey), 1) }

// Details decodes the writing details of the file at name.
func (f File) Details(name string, value any) (bool, error) {
	return f.Decode(f.key(name, detailsKey), value)
}

// SetDetails saves writing details into the file saved at name.
func (f *File) SetDetails(name string, value any) error { return f.Set(f.key(name, detailsKey), value) }

// Upgrade renames earlier format keys to the current ones. Use it only on the
// content of a document that is about to be written as a new file.
func (f *File) Upgrade() {
	for _, item := range formats[1:] {
		f.renameKey(item.version, VersionKey)
		f.renameKey(item.details, DetailsKey)
	}
}

// File retains the YAML syntax tree so fields owned by other tools survive saves.
type File struct {
	Body  string
	front yaml.Node
}

func Parse(name string, data []byte) (File, error) {
	if !utf8.Valid(data) {
		return File{}, fmt.Errorf("%s: expected UTF-8", name)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	result := File{Body: string(data)}
	opening, rest, ok := bytes.Cut(data, []byte("\n"))
	if !ok || string(bytes.TrimSuffix(opening, []byte("\r"))) != "---" {
		return result, nil
	}
	for offset := 0; offset < len(rest); {
		line, _, newline := bytes.Cut(rest[offset:], []byte("\n"))
		next := offset + len(line)
		if newline {
			next++
		}
		if string(bytes.TrimSuffix(line, []byte("\r"))) == "---" {
			decoder := yaml.NewDecoder(bytes.NewReader(rest[:offset]))
			if err := decoder.Decode(&result.front); err != nil && err != io.EOF {
				return File{}, fmt.Errorf("%s: invalid frontmatter: %w", name, err)
			}
			if len(result.front.Content) > 0 && result.front.Content[0].Kind != yaml.MappingNode {
				return File{}, fmt.Errorf("%s: frontmatter must be a mapping", name)
			}
			body := rest[next:]
			if bytes.HasPrefix(body, []byte("\r\n")) {
				body = body[2:]
			} else {
				body = bytes.TrimPrefix(body, []byte("\n"))
			}
			result.Body = string(body)
			return result, nil
		}
		offset = next
	}
	return result, nil
}

func (f File) index(key string) int {
	if len(f.front.Content) > 0 {
		for i, node := range f.front.Content[0].Content {
			if i%2 == 0 && node.Value == key {
				return i
			}
		}
	}
	return -1
}

func (f File) Has(key string) bool { return f.index(key) >= 0 }

func (f *File) renameKey(old, current string) {
	if i := f.index(old); i >= 0 {
		mapping := f.front.Content[0]
		if f.Has(current) {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
		} else {
			mapping.Content[i].Value = current
		}
	}
}

func (f File) Decode(key string, value any) (bool, error) {
	i := f.index(key)
	if i < 0 {
		return false, nil
	}
	return true, f.front.Content[0].Content[i+1].Decode(value)
}

func (f File) String(key string) string {
	var value string
	_, _ = f.Decode(key, &value)
	return value
}

const (
	htmlCSSKey   = "html_css"
	directionKey = "direction"
	metaKey      = "meta"
	// LayoutKey holds the document layout: page setup, named styles, bands
	// and the body dialect (internal/docmodel).
	LayoutKey = "edzet_layout"
)

var (
	metaNamespacePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,63}$`)
	reservedMetaNamespace = map[string]bool{
		"edzet":          true,
		"kind":           true,
		"style_id":       true,
		"custom_type_id": true,
		"html_css":       true,
		"direction":      true,
		"title":          true,
		LayoutKey:        true,
	}
)

func validateMetaNamespace(namespace string) error {
	if !metaNamespacePattern.MatchString(namespace) {
		return fmt.Errorf("invalid metadata namespace %q", namespace)
	}
	if reservedMetaNamespace[namespace] {
		return fmt.Errorf("reserved metadata namespace %q", namespace)
	}
	return nil
}

// AllMeta returns all plugin/extension metadata namespaces stored under the
// top-level "meta" frontmatter mapping. Returns nil if no metadata is present.
func (f File) AllMeta() map[string]map[string]any {
	var raw map[string]any
	ok, err := f.Decode(metaKey, &raw)
	if !ok || err != nil || len(raw) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(raw))
	for ns, val := range raw {
		if m, ok := val.(map[string]any); ok && len(m) > 0 {
			cp := make(map[string]any, len(m))
			for k, v := range m {
				cp[k] = v
			}
			out[ns] = cp
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Meta returns the metadata map for namespace under frontmatter "meta.<namespace>",
// or nil if absent.
func (f File) Meta(namespace string) map[string]any {
	all := f.AllMeta()
	if all == nil {
		return nil
	}
	return all[namespace]
}

// SetMeta merges data into frontmatter "meta.<namespace>". Nil values delete
// individual keys; if the resulting namespace map is empty, the namespace is
// removed (and "meta" itself is removed when no namespaces remain).
func (f *File) SetMeta(namespace string, data map[string]any) error {
	if err := validateMetaNamespace(namespace); err != nil {
		return err
	}
	all := f.AllMeta()
	if all == nil {
		all = make(map[string]map[string]any)
	}
	existing := all[namespace]
	if existing == nil {
		existing = make(map[string]any)
	}
	for k, v := range data {
		if v == nil {
			delete(existing, k)
		} else {
			existing[k] = v
		}
	}
	if len(existing) == 0 {
		delete(all, namespace)
	} else {
		all[namespace] = existing
	}
	if len(all) == 0 {
		f.Delete(metaKey)
		return nil
	}
	return f.Set(metaKey, all)
}

// DeleteMeta removes key from frontmatter "meta.<namespace>", or removes the
// entire namespace when key is empty.
func (f *File) DeleteMeta(namespace string, key string) error {
	if err := validateMetaNamespace(namespace); err != nil {
		return err
	}
	all := f.AllMeta()
	if all == nil {
		return nil
	}
	if key == "" {
		delete(all, namespace)
	} else if ns, ok := all[namespace]; ok {
		delete(ns, key)
		if len(ns) == 0 {
			delete(all, namespace)
		} else {
			all[namespace] = ns
		}
	}
	if len(all) == 0 {
		f.Delete(metaKey)
		return nil
	}
	return f.Set(metaKey, all)
}

func (f File) HTMLCSS() *string {
	if css := f.String(htmlCSSKey); css != "" {
		return &css
	}
	return nil
}

func (f *File) SetHTMLCSS(css *string) error {
	if css != nil {
		return f.Set(htmlCSSKey, *css)
	}
	if f.Has(htmlCSSKey) {
		return f.Set(htmlCSSKey, "")
	}
	return nil
}

// Layout returns the edzet_layout frontmatter as compact JSON, or nil when the
// file has none or it cannot be expressed as a JSON object.
func (f File) Layout() json.RawMessage {
	var value any
	if ok, err := f.Decode(LayoutKey, &value); !ok || err != nil {
		return nil
	}
	value, ok := jsonValue(value)
	if !ok {
		return nil
	}
	if _, isMap := value.(map[string]any); !isMap {
		return nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return data
}

// SetLayout saves layout JSON under edzet_layout. Nil, empty or JSON null
// removes a layout the file holds; a value there that is not a layout object
// (which Layout does not report) is left as it is. A layout equal to the one already in the file leaves its
// YAML untouched, so formatting and comments survive unchanged saves.
func (f *File) SetLayout(layout json.RawMessage) error {
	trimmed := bytes.TrimSpace(layout)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		if f.Layout() != nil {
			f.Delete(LayoutKey)
		}
		return nil
	}
	var value any
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return fmt.Errorf("layout must be valid JSON: %w", err)
	}
	if _, ok := value.(map[string]any); !ok {
		return fmt.Errorf("layout must be a JSON object")
	}
	if current := f.Layout(); current != nil {
		var existing any
		if json.Unmarshal(current, &existing) == nil && reflect.DeepEqual(existing, value) {
			return nil
		}
	}
	return f.Set(LayoutKey, value)
}

// jsonValue converts a decoded YAML value to one encoding/json accepts:
// mappings need string keys, and integers become float64 like JSON numbers.
func jsonValue(value any) (any, bool) {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			converted, ok := jsonValue(item)
			if !ok {
				return nil, false
			}
			out[k] = converted
		}
		return out, true
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			key, ok := k.(string)
			if !ok {
				return nil, false
			}
			converted, ok := jsonValue(item)
			if !ok {
				return nil, false
			}
			out[key] = converted
		}
		return out, true
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			converted, ok := jsonValue(item)
			if !ok {
				return nil, false
			}
			out[i] = converted
		}
		return out, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, false
		}
		return v, true
	case string, bool, nil:
		return v, true
	default:
		// Timestamps and other YAML-only scalars have no JSON form.
		return nil, false
	}
}

func (f File) Direction() model.DocumentDirection {
	if dir, ok := model.NormalizeDirection(model.DocumentDirection(f.String(directionKey))); ok {
		return dir
	}
	return model.DirectionAuto
}

func (f *File) Delete(key string) {
	if i := f.index(key); i >= 0 {
		mapping := f.front.Content[0]
		mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
	}
}

func (f *File) SetDirection(direction model.DocumentDirection) error {
	normalized, ok := model.NormalizeDirection(direction)
	if !ok || normalized == model.DirectionAuto {
		f.Delete(directionKey)
		return nil
	}
	return f.Set(directionKey, string(normalized))
}

// BrowserMeta decodes browser workspace frontmatter keys (active_node, zoom,
// appearance, viewport) with defaults applied.
func (f File) BrowserMeta() trail.BrowserSettingsMeta {
	raw := map[string]any{}
	for _, key := range []string{
		trail.FrontmatterActiveNode,
		trail.FrontmatterZoom,
		trail.FrontmatterAppearance,
		trail.FrontmatterViewport,
	} {
		var v any
		if ok, err := f.Decode(key, &v); ok && err == nil {
			raw[key] = v
		}
	}
	return trail.ParseMetaFromFrontmatter(raw)
}

// SetBrowserMeta writes browser workspace frontmatter keys while preserving
// unrelated YAML keys, formatting, and comments.
func (f *File) SetBrowserMeta(meta trail.BrowserSettingsMeta) error {
	meta.Normalize()
	if meta.ActiveNode != "" {
		if err := f.Set(trail.FrontmatterActiveNode, meta.ActiveNode); err != nil {
			return err
		}
	} else {
		f.Delete(trail.FrontmatterActiveNode)
	}
	if err := f.Set(trail.FrontmatterZoom, meta.Zoom); err != nil {
		return err
	}
	if err := f.Set(trail.FrontmatterAppearance, meta.Appearance); err != nil {
		return err
	}
	return f.Set(trail.FrontmatterViewport, meta.Viewport)
}

func (f File) Title(name string) string {
	if title := f.String("title"); strings.TrimSpace(title) != "" {
		return title
	}
	return strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
}

func (f *File) Set(key string, value any) error {
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		return err
	}
	if len(f.front.Content) == 0 {
		f.front = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	mapping := f.front.Content[0]
	if i := f.index(key); i >= 0 {
		existing := mapping.Content[i+1]
		node.Anchor, node.HeadComment, node.LineComment, node.FootComment = existing.Anchor, existing.HeadComment, existing.LineComment, existing.FootComment
		*existing = node
	} else {
		mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &node)
	}
	return nil
}

func (f File) Bytes() ([]byte, error) {
	if !utf8.ValidString(f.Body) {
		return nil, fmt.Errorf("expected UTF-8 Markdown")
	}
	if len(f.front.Content) == 0 || (f.front.Content[0].Kind == yaml.MappingNode && len(f.front.Content[0].Content) == 0) {
		return []byte(f.Body), nil
	}
	var out bytes.Buffer
	out.WriteString("---\n")
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&f.front); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	out.WriteString("---\n\n")
	out.WriteString(f.Body)
	return out.Bytes(), nil
}
