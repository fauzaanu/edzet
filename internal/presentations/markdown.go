package presentations

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// The stored body of a presentation is portable Marp-style Markdown:
//
//	<!-- edzet:deck {settings JSON} -->
//
//	<!-- slide {"id":"…","layout":"title"} -->
//
//	<!-- el {"id":"title","type":"text","placeholder":"title"} -->
//	# Welcome
//
//	<!-- notes
//	Private speaker notes.
//	-->
//
//	---
//
//	<!-- slide … -->
//
// Slides are separated by `---` lines. Each element starts with an `el`
// comment holding its geometry and style; the Markdown after it is the
// element's content (text, `![alt](assets/…)` for media, a GFM table for
// tables). In the vault file the deck line moves into the `deck` frontmatter
// key (see SplitBody and JoinBody); in SQLite it stays in the body.
const (
	deckPrefix  = "<!-- edzet:deck "
	slidePrefix = "<!-- slide "
	elPrefix    = "<!-- el "
	notesOpen   = "<!-- notes"
	commentEnd  = " -->"
	separator   = "---"
)

// IsDeckBody reports whether a stored body carries a deck line.
func IsDeckBody(body string) bool { return strings.HasPrefix(body, deckPrefix) }

// SplitBody separates the deck settings from the slide Markdown. A body
// without a deck line returns default settings and the whole body.
func SplitBody(body string) (Settings, string, error) {
	if !IsDeckBody(body) {
		return DefaultSettings(Size16x9), body, nil
	}
	line, rest, _ := strings.Cut(body, "\n")
	line = strings.TrimSuffix(strings.TrimRight(line, "\r"), commentEnd)
	var settings Settings
	if err := json.Unmarshal([]byte(strings.TrimPrefix(line, deckPrefix)), &settings); err != nil {
		return Settings{}, "", fmt.Errorf("invalid deck settings: %w", err)
	}
	return settings, strings.TrimLeft(rest, "\r\n"), nil
}

// JoinBody is the inverse of SplitBody.
func JoinBody(settings Settings, slides string) string {
	data, _ := json.Marshal(settings)
	return deckPrefix + string(data) + commentEnd + "\n\n" + strings.TrimLeft(slides, "\r\n")
}

// Parse reads a stored presentation body. Plain Markdown slides without
// element comments become a title placeholder from the first heading and a
// body placeholder from the rest, so hand-written Marp decks open too.
func Parse(body string) (Deck, error) {
	settings, slides, err := SplitBody(body)
	if err != nil {
		return Deck{}, err
	}
	deck := Deck{Settings: settings, Slides: []Slide{}}
	deck.Normalize()
	lines := strings.Split(strings.ReplaceAll(slides, "\r\n", "\n"), "\n")
	var chunk []string
	flush := func() error {
		if strings.TrimSpace(strings.Join(chunk, "")) == "" {
			chunk = nil
			return nil
		}
		slide, err := parseSlide(chunk)
		chunk = nil
		if err != nil {
			return err
		}
		deck.Slides = append(deck.Slides, slide)
		return nil
	}
	inNotes := false
	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t")
		switch {
		case inNotes:
			inNotes = trimmed != "-->"
		case strings.HasPrefix(line, notesOpen):
			inNotes = !strings.HasSuffix(trimmed, "-->")
		case trimmed == separator:
			if err := flush(); err != nil {
				return Deck{}, err
			}
			continue
		}
		chunk = append(chunk, line)
	}
	if err := flush(); err != nil {
		return Deck{}, err
	}
	deck.Normalize()
	return deck, nil
}

func parseSlide(lines []string) (Slide, error) {
	slide := Slide{Elements: []Element{}}
	var current *Element
	var content []string
	var loose []string
	finish := func() {
		if current != nil {
			setContent(current, strings.Trim(strings.Join(content, "\n"), "\n"))
			slide.Elements = append(slide.Elements, *current)
		}
		current, content = nil, nil
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case strings.HasPrefix(line, slidePrefix):
			finish()
			var meta slideMeta
			if err := decodeComment(line, slidePrefix, &meta); err != nil {
				return slide, err
			}
			slide.ID, slide.Layout, slide.Variant, slide.Section = meta.ID, meta.Layout, meta.Variant, meta.Section
			slide.Background, slide.BackgroundFill = meta.Background, meta.BackgroundFill
			slide.Hidden, slide.Transition, slide.Slots, slide.Extra = meta.Hidden, meta.Transition, meta.Slots, meta.Extra
		case strings.HasPrefix(line, elPrefix):
			finish()
			current = &Element{}
			if err := decodeComment(line, elPrefix, current); err != nil {
				return slide, err
			}
		case strings.HasPrefix(line, notesOpen):
			finish()
			var notes []string
			first := strings.TrimPrefix(line, notesOpen)
			closed := strings.HasSuffix(strings.TrimRight(first, " \t"), "-->")
			if closed {
				first = strings.TrimSuffix(strings.TrimRight(first, " \t"), "-->")
			}
			if strings.TrimSpace(first) != "" {
				notes = append(notes, unescapeLine(strings.TrimSpace(first)))
			}
			for !closed && i+1 < len(lines) {
				i++
				if strings.TrimRight(lines[i], " \t") == "-->" {
					break
				}
				notes = append(notes, unescapeLine(lines[i]))
			}
			slide.Notes = strings.ReplaceAll(strings.Trim(strings.Join(notes, "\n"), "\n"), "--&gt;", "-->")
		case current != nil:
			content = append(content, unescapeLine(line))
		default:
			loose = append(loose, unescapeLine(line))
		}
	}
	finish()
	if text := strings.Trim(strings.Join(loose, "\n"), "\n"); text != "" {
		slide.Elements = append(looseElements(text, slide.Layout == ""), slide.Elements...)
		if slide.Layout == "" {
			slide.Layout = LayoutTitleContent
		}
	}
	return slide, nil
}

// looseElements turns plain Markdown into title and body placeholders.
func looseElements(text string, plain bool) []Element {
	lines := strings.Split(text, "\n")
	if plain && strings.HasPrefix(lines[0], "# ") {
		title := Element{ID: "title", Type: ElementText, Placeholder: "title", Text: strings.TrimPrefix(lines[0], "# ")}
		rest := strings.Trim(strings.Join(lines[1:], "\n"), "\n")
		if rest == "" {
			return []Element{title}
		}
		return []Element{title, {ID: "body", Type: ElementText, Placeholder: "body", Text: rest}}
	}
	return []Element{{ID: "body", Type: ElementText, Placeholder: "body", Text: text}}
}

type slideMeta struct {
	ID             string         `json:"id"`
	Layout         string         `json:"layout"`
	Variant        string         `json:"variant,omitempty"`
	Section        string         `json:"section,omitempty"`
	Background     string         `json:"-"`
	BackgroundFill *Background    `json:"-"`
	Hidden         bool           `json:"hidden,omitempty"`
	Transition     *Transition    `json:"transition,omitempty"`
	Slots          map[string]any `json:"slots,omitempty"`
	Extra          map[string]any `json:"-"`
}

type slideMetaWire struct {
	ID         string           `json:"id"`
	Layout     string           `json:"layout"`
	Variant    string           `json:"variant,omitempty"`
	Section    string           `json:"section,omitempty"`
	Background *backgroundUnion `json:"background,omitempty"`
	Hidden     bool             `json:"hidden,omitempty"`
	Transition *Transition      `json:"transition,omitempty"`
	Slots      map[string]any   `json:"slots,omitempty"`
}

var slideMetaKnownKeys = map[string]struct{}{
	"id": {}, "layout": {}, "variant": {}, "section": {}, "background": {},
	"hidden": {}, "transition": {}, "slots": {},
}

func (m slideMeta) MarshalJSON() ([]byte, error) {
	var bg *backgroundUnion
	if m.BackgroundFill != nil || m.Background != "" {
		bg = &backgroundUnion{str: m.Background, fill: m.BackgroundFill}
	}
	w := slideMetaWire{
		ID: m.ID, Layout: m.Layout, Variant: m.Variant, Section: m.Section,
		Background: bg, Hidden: m.Hidden, Transition: m.Transition, Slots: m.Slots,
	}
	return marshalJSONWithExtra(w, m.Extra)
}

func (m *slideMeta) UnmarshalJSON(data []byte) error {
	var w slideMetaWire
	if err := unmarshalJSONWithExtra(data, &w, slideMetaKnownKeys, &m.Extra); err != nil {
		return err
	}
	m.ID, m.Layout, m.Variant, m.Section = w.ID, w.Layout, w.Variant, w.Section
	m.Hidden, m.Transition, m.Slots = w.Hidden, w.Transition, w.Slots
	if w.Background != nil {
		m.Background, m.BackgroundFill = w.Background.str, w.Background.fill
	}
	return nil
}

func decodeComment(line, prefix string, value any) error {
	payload := strings.TrimSuffix(strings.TrimRight(strings.TrimPrefix(line, prefix), " \t\r"), "-->")
	if err := json.Unmarshal([]byte(strings.TrimSpace(payload)), value); err != nil {
		return fmt.Errorf("invalid %s comment: %w", strings.TrimSpace(strings.TrimPrefix(prefix, "<!--")), err)
	}
	return nil
}

var mediaPattern = regexp.MustCompile(`^!\[((?:\\.|[^\]\\])*)\]\((<[^<>\n]*>|[^()\s]*)\)$`)

func setContent(el *Element, content string) {
	switch el.Type {
	case ElementImage, ElementAudio, ElementVideo:
		if match := mediaPattern.FindStringSubmatch(strings.TrimSpace(content)); match != nil {
			el.Alt, el.Src = unescapeAlt(match[1]), strings.TrimSuffix(strings.TrimPrefix(match[2], "<"), ">")
			return
		}
		el.Text = content
	case ElementTable:
		el.Table = parseTable(content)
	case ElementChart:
	default:
		el.Text = content
	}
}

// Serialize writes a deck in the stored body format. Serialize(Parse(x))
// returns x for any body Serialize wrote.
func Serialize(deck Deck) string {
	var b strings.Builder
	for i, slide := range deck.Slides {
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		meta, _ := json.Marshal(slideMeta{
			ID: slide.ID, Layout: slide.Layout, Variant: slide.Variant, Section: slide.Section,
			Background: slide.Background, BackgroundFill: slide.BackgroundFill,
			Hidden: slide.Hidden, Transition: slide.Transition, Slots: slide.Slots, Extra: slide.Extra,
		})
		b.WriteString(slidePrefix + string(meta) + commentEnd + "\n")
		for _, el := range slide.Elements {
			header := el
			header.Text, header.Table, header.Src, header.Alt = "", nil, "", ""
			data, _ := json.Marshal(header)
			b.WriteString("\n" + elPrefix + string(data) + commentEnd + "\n")
			if content := elementContent(el); content != "" {
				b.WriteString(escapeLines(content) + "\n")
			}
		}
		if notes := strings.Trim(slide.Notes, "\n"); notes != "" {
			b.WriteString("\n" + notesOpen + "\n" + escapeLines(strings.ReplaceAll(notes, "-->", "--&gt;")) + "\n-->\n")
		}
	}
	return JoinBody(deck.Settings, b.String())
}

func elementContent(el Element) string {
	switch el.Type {
	case ElementImage, ElementAudio, ElementVideo:
		if el.Src == "" {
			return strings.Trim(el.Text, "\n")
		}
		src := el.Src
		if strings.ContainsAny(src, " ()") {
			src = "<" + src + ">"
		}
		return "![" + escapeAlt(el.Alt) + "](" + src + ")"
	case ElementTable:
		return formatTable(el.Table)
	case ElementChart:
		return ""
	default:
		return strings.Trim(el.Text, "\n")
	}
}

var (
	altEscaper       = strings.NewReplacer("\\", "\\\\", "]", "\\]", "\n", " ")
	altUnescaper     = strings.NewReplacer("\\]", "]", "\\\\", "\\")
	tableCellEscaper = strings.NewReplacer("\\", "\\\\", "|", "\\|", "\r\n", "<br>", "\n", "<br>")
)

func escapeAlt(alt string) string {
	if !strings.ContainsAny(alt, "\\]\n") {
		return alt
	}
	return altEscaper.Replace(alt)
}

func unescapeAlt(alt string) string {
	if !strings.Contains(alt, "\\") {
		return alt
	}
	return altUnescaper.Replace(alt)
}

// isMarker reports whether a content line would be read as format syntax.
func isMarker(line string) bool {
	trimmed := strings.TrimRight(line, " \t")
	return trimmed == separator || trimmed == "-->" || strings.HasPrefix(line, slidePrefix) || strings.HasPrefix(line, elPrefix) ||
		strings.HasPrefix(line, notesOpen) || strings.HasPrefix(line, deckPrefix)
}

// escapeLines prefixes a backslash to every line that is, after its own
// leading backslashes, format syntax. unescapeLine removes exactly one.
func escapeLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if isMarker(strings.TrimLeft(line, "\\")) {
			lines[i] = "\\" + line
		}
	}
	return strings.Join(lines, "\n")
}

func unescapeLine(line string) string {
	if strings.HasPrefix(line, "\\") && isMarker(strings.TrimLeft(line, "\\")) {
		return line[1:]
	}
	return line
}

func formatTable(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	columns := 0
	for _, row := range rows {
		columns = max(columns, len(row))
	}
	if columns == 0 {
		return ""
	}
	var b strings.Builder
	for i, row := range rows {
		b.WriteByte('|')
		for c := range columns {
			value := ""
			if c < len(row) {
				value = row[c]
				if strings.ContainsAny(value, "\\|\r\n") {
					value = tableCellEscaper.Replace(value)
				}
			}
			b.WriteByte(' ')
			b.WriteString(value)
			b.WriteString(" |")
		}
		b.WriteString("\n")
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", columns) + "\n")
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func parseTable(content string) [][]string {
	rows := [][]string{}
	for i, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		if i == 1 && strings.Trim(line, "|-: ") == "" {
			continue
		}
		rows = append(rows, splitRow(line))
	}
	return rows
}

func splitRow(line string) []string {
	line = strings.TrimPrefix(line, "|")
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && (line[i+1] == '|' || line[i+1] == '\\'):
			cell.WriteByte(line[i+1])
			i++
		case line[i] == '|':
			cells = append(cells, cell.String())
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	if strings.TrimSpace(cell.String()) != "" {
		cells = append(cells, cell.String())
	}
	for i, value := range cells {
		value = strings.TrimPrefix(value, " ")
		value = strings.TrimSuffix(value, " ")
		cells[i] = strings.ReplaceAll(value, "<br>", "\n")
	}
	return cells
}
