// Package export renders complete, saved writing snapshots.
package export

import (
	"encoding/json"
	"strings"

	"edzet/internal/citations"
	"edzet/internal/docmodel"

	"edzet/internal/model"
	"edzet/internal/vault"
)

// Typography holds optional writing font overrides; empty strings use automatic defaults.
type Typography struct {
	Dhivehi string
	English string
	// LineHeight is the app's lineHeight setting; zero uses the default.
	LineHeight float64
}

// Stack returns the CSS font-family stack for the writing font.
func (t Typography) Stack() string {
	var parts []string
	if name := strings.TrimSpace(t.English); name != "" {
		parts = append(parts, quoteCSSFont(name))
	} else {
		parts = append(parts, `"Source Serif 4"`)
	}
	parts = append(parts, "system-ui", "-apple-system", `"Segoe UI"`)
	if name := strings.TrimSpace(t.Dhivehi); name != "" {
		parts = append(parts, quoteCSSFont(name))
	} else {
		parts = append(parts, `"Faruma"`, `"MV Faseyha"`, `"Noto Sans Thaana"`)
	}
	parts = append(parts, "sans-serif")
	return strings.Join(parts, ", ")
}

func quoteCSSFont(name string) string {
	cleaned := strings.NewReplacer(`"`, "", `;`, "", `{`, "", `}`, "", `<`, "", `>`, "", `'`, "", `\`, "").Replace(name)
	return `"` + strings.TrimSpace(cleaned) + `"`
}

type Document struct {
	Media         *vault.Disk
	HTMLCSS       *string
	RenderedHTML  string
	Typography    Typography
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
	// Layout is the edzet_layout frontmatter, nil when the document has none.
	Layout map[string]any
	// Dialect is the body dialect: 2 for rich documents, 1 for classic Markdown.
	Dialect int
	// ExplicitDirection is the stored direction preference (rtl, ltr or "").
	ExplicitDirection string
	// Date fills {date} fields as YYYY-MM-DD; empty leaves them blank.
	Date string
	// Fonts lists installed font coverage, used to split a single font
	// family between the Latin and Thaana slots. Nil skips the check.
	Fonts map[string]docmodel.FontCoverage
	// MergeValues resolves {{name}} merge fields during export when non-nil.
	MergeValues map[string]string
	// WarnUnresolvedMerge reports unresolved merge fields as export warnings.
	WarnUnresolvedMerge bool
	// Citations holds the document's bibliography library (from meta.citations).
	Citations *citations.Library
}

// CitationsFromMeta extracts a citation library from a document's frontmatter
// meta map (meta.citations) or directly from a raw citations map.
func CitationsFromMeta(meta map[string]any) *citations.Library {
	if len(meta) == 0 {
		return nil
	}
	if raw, ok := meta["citations"]; ok && raw != nil {
		return CitationsFromRaw(raw)
	}
	if nested, ok := meta["meta"].(map[string]any); ok {
		if raw, ok := nested["citations"]; ok && raw != nil {
			return CitationsFromRaw(raw)
		}
	}
	return nil
}

// CitationsFromRaw decodes an untyped YAML/JSON citation library value into *citations.Library.
func CitationsFromRaw(raw any) *citations.Library {
	if raw == nil {
		return nil
	}
	if lib, ok := raw.(*citations.Library); ok {
		if lib == nil || len(lib.Items) == 0 {
			return nil
		}
		return lib
	}
	if lib, ok := raw.(citations.Library); ok {
		if len(lib.Items) == 0 {
			return nil
		}
		return &lib
	}
	data, err := json.Marshal(docmodel.NormalizeValue(raw))
	if err != nil {
		return nil
	}
	var lib citations.Library
	if err := json.Unmarshal(data, &lib); err != nil || len(lib.Items) == 0 {
		return nil
	}
	return &lib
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
	d := Document{Title: snapshot.Title, HTMLCSS: snapshot.HTMLCSS, Kind: snapshot.Kind, Source: snapshot.Body,
		Layout: snapshot.Layout, Dialect: 1}
	if len(snapshot.Layout) > 0 {
		d.Dialect = docmodel.Dialect(model.LayoutJSON(snapshot.Layout))
	}
	if normalized, ok := model.NormalizeDirection(snapshot.Direction); ok && (normalized == model.DirectionRTL || normalized == model.DirectionLTR) {
		d.ExplicitDirection = string(normalized)
	}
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
