package export

import (
	"strings"
	"unicode"

	"edzet/internal/docmodel"
)

// Escape literal manuscript punctuation so Markdown readers preserve the text.
func markdownText(text string) string {
	var out strings.Builder
	for _, r := range text {
		if r < unicode.MaxASCII && strings.ContainsRune("\\`*_{}[]<>()#+-.!|>&~", r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}

func Markdown(d Document) []byte {
	var out strings.Builder
	if d.Title != "" {
		out.WriteString("# ")
		out.WriteString(markdownText(strings.Join(strings.Fields(d.Title), " ")))
		out.WriteString("\n\n")
	}
	for _, field := range d.Metadata {
		out.WriteString("**" + field.Label + "**  \n")
		out.WriteString(markdownText(field.Text) + "\n\n")
	}
	for _, block := range d.Blocks {
		if block.Heading != 0 {
			out.WriteString(strings.Repeat("#", block.Heading) + " ")
			out.WriteString(markdownText(strings.Join(strings.Fields(block.Text), " ")))
		} else if block.Closing {
			out.WriteString(markdownText(block.Text))
		} else {
			out.WriteString(strings.TrimRight(block.Text, "\n"))
		}
		out.WriteString("\n\n")
	}
	return []byte(out.String())
}

// richMarkdown writes a dialect-2 document as plain, portable Markdown:
// docmodel.PlainMarkdown drops attribute syntax that other readers would
// show as text, and keeps the words, structure, links, images and notes.
func richMarkdown(d Document) ([]byte, []docmodel.Warning) {
	m := d.model()
	var out strings.Builder
	if d.Title != "" {
		out.WriteString("# " + markdownText(strings.Join(strings.Fields(d.Title), " ")) + "\n\n")
	}
	out.WriteString(strings.TrimRight(docmodel.PlainMarkdown(m.doc), "\n"))
	out.WriteString("\n")
	return []byte(out.String()), m.warnings
}
