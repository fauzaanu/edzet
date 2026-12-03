// Package export renders complete, saved writing snapshots.
package export

import (
	"strings"

	"fusedocs/internal/model"
	"fusedocs/internal/vault"
)

const (
	fontStack = "'MV Faseyha', Faruma, 'Noto Sans Thaana', system-ui, sans-serif"
)

type Document struct {
	Media     *vault.Disk
	HTMLCSS   *string
	Title     string
	Language  string
	Direction string
	Kind      model.DocumentKind
	Variant   model.LetterVariant
	Metadata  []Field
	Blocks    []Block
}

type Field struct {
	Label string
	Text  string
}

type Block struct {
	Text    string
	Heading int
	Closing bool
}

// FromSnapshot preserves the order of sections captured by the workspace.
func FromSnapshot(snapshot model.DocumentSnapshot) Document {
	d := Document{Title: snapshot.Title, HTMLCSS: snapshot.HTMLCSS, Kind: snapshot.Kind}
	if snapshot.Kind == model.DocumentKindCustom && snapshot.CustomTypeName != "" {
		d.Metadata = append(d.Metadata, Field{"ބާވަތް", snapshot.CustomTypeName})
	}
	if letter := snapshot.Letter; letter != nil {
		d.Variant = letter.Variant
		for _, field := range []Field{
			{"ފޮނުވާ ފަރާތް", letter.Sender},
			{"ލިބޭ ފަރާތް", letter.Recipient},
			{"ތާރީޚު", letter.LetterDate},
			{"މައުޟޫޢު", letter.Subject},
		} {
			if field.Text != "" {
				d.Metadata = append(d.Metadata, field)
			}
		}
	}
	d.markdown(snapshot.Body)
	if story := snapshot.Outline; story != nil {
		d.section("ވާހަކައިގެ ހުލާސާ", story.Plot)
		d.section("ވާހަކައިގެ އޮނިގަނޑު", story.Outline)
	}
	for _, section := range snapshot.Sections {
		if section.Title != "" {
			d.Blocks = append(d.Blocks, Block{Text: section.Title, Heading: 2})
		}
		d.markdown(section.Body)
	}
	if snapshot.Letter != nil && snapshot.Letter.Closing != "" {
		d.Blocks = append(d.Blocks, Block{Text: snapshot.Letter.Closing, Closing: true})
	}
	d.detectLanguage()
	return d
}

// detectLanguage sets the direction from the rendered text, including the
// Dhivehi labels of letters and stories. Exports stay right to left when any
// Thaana or Arabic is present, since RTL documents often quote English; text
// without either is English, left to right.
func (d *Document) detectLanguage() {
	var counts vault.ScriptCounts
	counts.Add(d.Title)
	for _, field := range d.Metadata {
		counts.Add(field.Label)
		counts.Add(field.Text)
	}
	for _, block := range d.Blocks {
		counts.Add(block.Text)
	}
	switch {
	case counts.Thaana > 0 && counts.Thaana >= counts.Arabic:
		d.Language, d.Direction = "dv", "rtl"
	case counts.Arabic > 0:
		d.Language, d.Direction = "ar", "rtl"
	default:
		d.Language, d.Direction = "en", "ltr"
	}
}

func (d *Document) section(title, body string) {
	if body == "" {
		return
	}
	d.Blocks = append(d.Blocks, Block{Text: title, Heading: 2})
	d.markdown(body)
}

// Keep each body intact so Markdown containers can span blank lines.
func (d *Document) markdown(body string) {
	body = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(body)
	if strings.TrimSpace(body) != "" {
		d.Blocks = append(d.Blocks, Block{Text: body})
	}
}
