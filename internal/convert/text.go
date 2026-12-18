package convert

import (
	"bytes"
	"fmt"
	stdhtml "html"
	"strings"

	"edzet/internal/model"
	"edzet/internal/vault"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	unicodeEncoding "golang.org/x/text/encoding/unicode"
)

func textFile(filename string, data []byte) (vault.File, error) {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		var err error
		data, err = unicodeEncoding.UTF16(unicodeEncoding.LittleEndian, unicodeEncoding.ExpectBOM).NewDecoder().Bytes(data)
		if err != nil {
			return vault.File{}, fmt.Errorf("invalid UTF-16 document: %w", err)
		}
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return vault.File{}, fmt.Errorf("text document contains NUL bytes")
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	data = bytes.ReplaceAll(data, []byte("\r"), []byte("\n"))
	return vault.Parse(filename, data)
}

func setMetadata(file *vault.File, filename string, scripts *vault.ScriptCounts) error {
	title := strings.TrimSpace(file.String("title"))
	var counts vault.ScriptCounts
	var fence byte
	var fenceLength int
	for line := range strings.SplitSeq(file.Body, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			marker := trimmed[0]
			end := 1
			for end < len(trimmed) && trimmed[end] == marker {
				end++
			}
			if end >= 3 {
				if fence == 0 {
					fence, fenceLength = marker, end
					continue
				}
				if marker == fence && end >= fenceLength && strings.TrimSpace(trimmed[end:]) == "" {
					fence = 0
					continue
				}
			}
		}
		if fence != 0 {
			continue
		}
		if title == "" && len(line)-len(trimmed) <= 3 && len(trimmed) <= 4096 &&
			(strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "#\t")) {
			title = headingTitle(trimmed)
		}
		if scripts == nil {
			counts.Add(line)
		}
	}
	if title == "" {
		title = file.Title(filename)
	}
	if scripts != nil {
		counts = *scripts
	}
	lang, dir := counts.Language()
	if scripts != nil {
		// The editor reads direction, while Markdown metadata also exposes dir.
		// An explicit section direction takes precedence over script counts.
		if direction := file.Direction(); direction != model.DirectionAuto {
			dir = string(direction)
		} else if err := file.SetDirection(model.DocumentDirection(dir)); err != nil {
			return err
		}
	}
	for _, field := range []struct{ key, value string }{{"title", title}, {"lang", lang}, {"dir", dir}} {
		if err := file.Set(field.key, field.value); err != nil {
			return err
		}
	}
	// The import becomes a new document, so it takes the current format keys.
	if vault.IsDocument(filename) {
		file.Upgrade()
	}
	return file.Set(vault.VersionKey, 1)
}

func headingTitle(line string) string {
	source := []byte(line)
	root := goldmark.DefaultParser().Parse(text.NewReader(source))
	if node, ok := root.FirstChild().(*ast.Heading); ok && node.Level == 1 {
		return strings.TrimSpace(stdhtml.UnescapeString(string(util.UnescapePunctuations(node.Text(source)))))
	}
	return ""
}
