// Package export renders complete, saved writing snapshots.
package export

import (
	"strings"

	"edzet/internal/model"
	"edzet/internal/vault"
)

const (
	fontStack = "'MV Faseyha', Faruma, 'Noto Sans Thaana', system-ui, sans-serif"
)

type Document struct {
	Media         *vault.Disk
	HTMLCSS       *string
	Title         string
	Language      string
	Direction     string
	AutoDirection bool
	Kind          model.DocumentKind
	Variant       model.LetterVariant
	Metadata      []Field
	Blocks        []Block
	// Source is the stored Markdown body, which presentation exports read.
	Source string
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
	d := Document{Title: snapshot.Title, HTMLCSS: snapshot.HTMLCSS, Kind: snapshot.Kind, Source: snapshot.Body}
	if snapshot.Kind == model.DocumentKindCustom && snapshot.CustomTypeName != "" {
		d.Metadata = append(d.Metadata, Field{"Type", snapshot.CustomTypeName})
	}
	if letter := snapshot.Letter; letter != nil {
		d.Variant = letter.Variant
		for _, field := range []Field{
			{"From", letter.Sender},
			{"To", letter.Recipient},
			{"Date", letter.LetterDate},
			{"Subject", letter.Subject},
		} {
			if field.Text != "" {
				d.Metadata = append(d.Metadata, field)
			}
		}
	}
	d.markdown(snapshot.Body)
	if story := snapshot.Outline; story != nil {
		d.section("Plot", story.Plot)
		d.section("Outline", story.Outline)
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
	d.detectLanguage(snapshot.Direction)
	return d
}

// detectLanguage sets the language from the rendered text and resolves the
// document direction from the explicit preference or detected RTL script.
func (d *Document) detectLanguage(explicit model.DocumentDirection) {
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
	case counts.Thaana > 0 && counts.Thaana >= counts.Arabic && counts.Thaana >= counts.OtherRTL:
		d.Language, d.Direction = "dv", "rtl"
	case counts.Arabic > 0 && counts.Arabic >= counts.OtherRTL:
		d.Language, d.Direction = "ar", "rtl"
	case counts.OtherRTL > 0:
		d.Language, d.Direction = "he", "rtl"
	default:
		d.Language, d.Direction = "en", "ltr"
	}
	switch normalized, ok := model.NormalizeDirection(explicit); {
	case ok && normalized == model.DirectionRTL:
		d.Direction = "rtl"
		d.AutoDirection = false
	case ok && normalized == model.DirectionLTR:
		d.Direction = "ltr"
		d.AutoDirection = false
	default:
		d.AutoDirection = true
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
