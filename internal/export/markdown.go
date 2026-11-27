package export

import (
	"strings"
	"unicode"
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
