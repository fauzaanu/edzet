// Package vault implements FuseDocs' portable YAML and Markdown files and confined
// filesystem operations. SQLite indexes those files in the application layer.
package vault

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"fusedocs/internal/model"
	"gopkg.in/yaml.v3"
)

const (
	Extension       = ".fuse"
	LegacyExtension = ".dives"
	VersionKey      = "fuse"
	DetailsKey      = "fuse_details"
)

func IsDocument(name string) bool {
	ext := filepath.Ext(name)
	return strings.EqualFold(ext, Extension) || strings.EqualFold(ext, LegacyExtension)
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
			if IsDocument(name) {
				result.renameLegacyKey("dives", VersionKey)
				result.renameLegacyKey("dives_details", DetailsKey)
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

func (f *File) renameLegacyKey(old, current string) {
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
)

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
