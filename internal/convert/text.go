package convert

import (
	"bytes"
	"fmt"
	stdhtml "html"
	"regexp"
	"strings"
	"unicode"

	"fusedocs/internal/vault"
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

func setMetadata(file *vault.File, filename string) error {
	title := strings.TrimSpace(file.String("title"))
	counts := [3]int{}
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
		// Generated Markdown uses URLs in links and asset references. Their
		// descriptions contribute to the language, while the URLs do not.
		visible := markdownDestination.ReplaceAllString(line, "]")
		for _, r := range stdhtml.UnescapeString(visible) {
			switch {
			case !unicode.IsLetter(r):
			case unicode.Is(unicode.Thaana, r):
				counts[0]++
			case unicode.Is(unicode.Arabic, r):
				counts[1]++
			default:
				counts[2]++
			}
		}
	}
	if title == "" {
		title = file.Title(filename)
	}
	lang, dir := "en", "ltr"
	switch {
	case counts[0] > counts[2] && counts[0] >= counts[1]:
		lang, dir = "dv", "rtl"
	case counts[1] > counts[2] && counts[1] > counts[0]:
		lang, dir = "ar", "rtl"
	}
	for _, field := range []struct{ key, value string }{{"title", title}, {"lang", lang}, {"dir", dir}} {
		if err := file.Set(field.key, field.value); err != nil {
			return err
		}
	}
	return file.Set(vault.VersionKey, 1)
}

var markdownDestination = regexp.MustCompile(`\]\((?:<[^>]*>|[^()\s]*)\)`)

func headingTitle(line string) string {
	source := []byte(line)
	root := goldmark.DefaultParser().Parse(text.NewReader(source))
	if node, ok := root.FirstChild().(*ast.Heading); ok && node.Level == 1 {
		return strings.TrimSpace(stdhtml.UnescapeString(string(util.UnescapePunctuations(node.Text(source)))))
	}
	return ""
}
