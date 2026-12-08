// Package presentations holds Edzet's slide decks: the deck model, the portable
// Marp-style Markdown format stored in .edzet files, slide editing operations
// shared by the desktop and MCP, and native PPTX export.
//
// The package depends only on the standard library and model, so the vault,
// export and MCP layers can all use it without import cycles.
package presentations

import (
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
)

// Layout names. A slide's layout selects the master whose placeholders and
// background it inherits.
const (
	LayoutTitle        = "title"
	LayoutTitleContent = "title-content"
	LayoutTwoColumn    = "two-column"
	LayoutSection      = "section"
	LayoutBlank        = "blank"
)

// Layouts lists the built-in layouts in menu order.
var Layouts = []string{LayoutTitle, LayoutTitleContent, LayoutTwoColumn, LayoutSection, LayoutBlank}

// Element types.
const (
	ElementText  = "text"
	ElementImage = "image"
	ElementShape = "shape"
	ElementLine  = "line"
	ElementTable = "table"
	ElementChart = "chart"
	ElementAudio = "audio"
	ElementVideo = "video"
)

// Slide sizes and their canvas units.
const (
	Size16x9 = "16:9"
	Size4x3  = "4:3"
)

// Dimensions returns the canvas width and height of a slide size in slide units.
func Dimensions(size string) (float64, float64) {
	if size == Size4x3 {
		return 960, 720
	}
	return 1280, 720
}

// Deck is a whole presentation: its settings and its slides in order.
type Deck struct {
	Settings Settings `json:"settings"`
	Slides   []Slide  `json:"slides"`
}

// Settings are the deck-wide values stored in the file's `deck` frontmatter.
type Settings struct {
	Size       string            `json:"size" yaml:"size"`
	Theme      Theme             `json:"theme" yaml:"theme"`
	Transition Transition        `json:"transition" yaml:"transition"`
	Masters    map[string]Master `json:"masters,omitempty" yaml:"masters,omitempty"`
}

// Theme applies one set of colours and fonts to every slide. Empty fonts use
// the writer's Edzet typography.
type Theme struct {
	Name        string `json:"name,omitempty" yaml:"name,omitempty"`
	Background  string `json:"background" yaml:"background"`
	Text        string `json:"text" yaml:"text"`
	Accent      string `json:"accent" yaml:"accent"`
	Accent2     string `json:"accent2,omitempty" yaml:"accent2,omitempty"`
	HeadingFont string `json:"headingFont,omitempty" yaml:"headingFont,omitempty"`
	BodyFont    string `json:"bodyFont,omitempty" yaml:"bodyFont,omitempty"`
}

// Transition is how a slide enters and when the show advances past it.
type Transition struct {
	Type         string  `json:"type" yaml:"type"`                                     // none, fade, slide
	DurationMs   int     `json:"durationMs,omitempty" yaml:"durationMs,omitempty"`     // transition length
	Advance      string  `json:"advance,omitempty" yaml:"advance,omitempty"`           // click, delay, media
	DelaySeconds float64 `json:"delaySeconds,omitempty" yaml:"delaySeconds,omitempty"` // for delay
}

// Master is a slide layout: placeholders, decorative elements and a background
// shared by every slide using it. Editing a master updates all those slides.
type Master struct {
	Name       string    `json:"name,omitempty" yaml:"name,omitempty"`
	Background string    `json:"background,omitempty" yaml:"background,omitempty"`
	Elements   []Element `json:"elements" yaml:"elements"`
}

// Slide is one slide. Elements that name a placeholder inherit their
// position and style from the layout's master unless they set their own.
type Slide struct {
	ID         string      `json:"id"`
	Layout     string      `json:"layout"`
	Background string      `json:"background,omitempty"`
	Hidden     bool        `json:"hidden,omitempty"`
	Transition *Transition `json:"transition,omitempty"`
	Elements   []Element   `json:"elements"`
	Notes      string      `json:"notes"`
}

// Element is one object on a slide or master.
type Element struct {
	ID          string     `json:"id" yaml:"id"`
	Type        string     `json:"type" yaml:"type"`
	Placeholder string     `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	X           float64    `json:"x,omitempty" yaml:"x,omitempty"`
	Y           float64    `json:"y,omitempty" yaml:"y,omitempty"`
	W           float64    `json:"w,omitempty" yaml:"w,omitempty"`
	H           float64    `json:"h,omitempty" yaml:"h,omitempty"`
	Shape       string     `json:"shape,omitempty" yaml:"shape,omitempty"` // rect, roundRect, ellipse
	Style       *Style     `json:"style,omitempty" yaml:"style,omitempty"`
	Chart       *Chart     `json:"chart,omitempty" yaml:"chart,omitempty"`
	Text        string     `json:"text,omitempty" yaml:"text,omitempty"`
	Src         string     `json:"src,omitempty" yaml:"src,omitempty"`
	Alt         string     `json:"alt,omitempty" yaml:"alt,omitempty"`
	Table       [][]string `json:"table,omitempty" yaml:"table,omitempty"`
}

// Style is box-level formatting. Runs inside text use Markdown **bold** and
// *italic*; lists use "- " and "1. " with two spaces per indent level.
type Style struct {
	FontFamily  string  `json:"fontFamily,omitempty" yaml:"fontFamily,omitempty"`
	FontSize    float64 `json:"fontSize,omitempty" yaml:"fontSize,omitempty"`
	Bold        bool    `json:"bold,omitempty" yaml:"bold,omitempty"`
	Italic      bool    `json:"italic,omitempty" yaml:"italic,omitempty"`
	Align       string  `json:"align,omitempty" yaml:"align,omitempty"` // start, center, end
	Color       string  `json:"color,omitempty" yaml:"color,omitempty"`
	Fill        string  `json:"fill,omitempty" yaml:"fill,omitempty"`
	Stroke      string  `json:"stroke,omitempty" yaml:"stroke,omitempty"`
	StrokeWidth float64 `json:"strokeWidth,omitempty" yaml:"strokeWidth,omitempty"`
}

// Chart is an editable data chart rendered as SVG in the app.
type Chart struct {
	Type   string   `json:"type" yaml:"type"` // bar, line, pie
	Title  string   `json:"title,omitempty" yaml:"title,omitempty"`
	Labels []string `json:"labels" yaml:"labels"`
	Series []Series `json:"series" yaml:"series"`
}

// Series is one named row of chart values.
type Series struct {
	Name   string    `json:"name" yaml:"name"`
	Values []float64 `json:"values" yaml:"values"`
}

// NewID returns a short random identifier for slides and elements.
func NewID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// DefaultTheme is the theme of a new deck.
func DefaultTheme() Theme {
	return Theme{Name: "Edzet", Background: "#ffffff", Text: "#1f2328", Accent: "#0f766e", Accent2: "#b45309"}
}

// DefaultSettings returns the settings of a new deck of the given size.
func DefaultSettings(size string) Settings {
	if size != Size4x3 {
		size = Size16x9
	}
	return Settings{Size: size, Theme: DefaultTheme(), Transition: Transition{Type: "none", Advance: "click"},
		Masters: DefaultMasters(size)}
}

func placeholder(name string, x, y, w, h, size float64, bold bool, align string) Element {
	return Element{ID: name, Type: ElementText, Placeholder: name, X: x, Y: y, W: w, H: h,
		Style: &Style{FontSize: size, Bold: bold, Align: align}}
}

// DefaultMasters returns the built-in layout masters for a slide size.
func DefaultMasters(size string) map[string]Master {
	width, _ := Dimensions(size)
	s := width / 1280
	m := func(name string, elements ...Element) Master {
		elements = append([]Element{}, elements...)
		for i := range elements {
			elements[i].X *= s
			elements[i].W *= s
		}
		return Master{Name: name, Elements: elements}
	}
	return map[string]Master{
		LayoutTitle: m("Title",
			placeholder("title", 80, 220, 1120, 150, 56, true, "center"),
			placeholder("subtitle", 80, 390, 1120, 90, 28, false, "center")),
		LayoutTitleContent: m("Title and Content",
			placeholder("title", 64, 40, 1152, 110, 40, true, "start"),
			placeholder("body", 64, 170, 1152, 500, 26, false, "start")),
		LayoutTwoColumn: m("Two Column",
			placeholder("title", 64, 40, 1152, 110, 40, true, "start"),
			placeholder("left", 64, 170, 560, 500, 24, false, "start"),
			placeholder("right", 656, 170, 560, 500, 24, false, "start")),
		LayoutSection: m("Section Header",
			placeholder("title", 80, 250, 1120, 130, 50, true, "start"),
			placeholder("subtitle", 80, 390, 1120, 70, 24, false, "start")),
		LayoutBlank: m("Blank"),
	}
}

// Normalize fills in missing settings and masters and gives every slide and
// element an ID and a known layout. It never removes content.
func (d *Deck) Normalize() {
	s := &d.Settings
	if s.Size != Size4x3 {
		s.Size = Size16x9
	}
	defaults := DefaultSettings(s.Size)
	if s.Theme.Background == "" {
		s.Theme.Background = defaults.Theme.Background
	}
	if s.Theme.Text == "" {
		s.Theme.Text = defaults.Theme.Text
	}
	if s.Theme.Accent == "" {
		s.Theme.Accent = defaults.Theme.Accent
	}
	if s.Transition.Type == "" {
		s.Transition.Type = "none"
	}
	if s.Transition.Advance == "" {
		s.Transition.Advance = "click"
	}
	if s.Masters == nil {
		s.Masters = map[string]Master{}
	}
	for name, master := range defaults.Masters {
		if _, ok := s.Masters[name]; !ok {
			s.Masters[name] = master
		}
	}
	for name, master := range s.Masters {
		if master.Elements == nil {
			master.Elements = []Element{}
			s.Masters[name] = master
		}
	}
	seen := map[string]bool{}
	for i := range d.Slides {
		slide := &d.Slides[i]
		if slide.ID == "" || seen[slide.ID] {
			slide.ID = NewID()
		}
		seen[slide.ID] = true
		if _, ok := s.Masters[slide.Layout]; !ok {
			slide.Layout = LayoutTitleContent
		}
		if slide.Elements == nil {
			slide.Elements = []Element{}
		}
		ids := map[string]bool{}
		for j := range slide.Elements {
			el := &slide.Elements[j]
			if el.ID == "" || ids[el.ID] {
				el.ID = NewID()
			}
			ids[el.ID] = true
			if el.Type == "" {
				el.Type = ElementText
			}
		}
	}
}

// NewSlide returns an empty slide whose placeholders follow the layout's master.
func (d *Deck) NewSlide(layout string) Slide {
	master, ok := d.Settings.Masters[layout]
	if !ok {
		layout = LayoutTitleContent
		master = d.Settings.Masters[layout]
	}
	slide := Slide{ID: NewID(), Layout: layout, Elements: []Element{}}
	for _, el := range master.Elements {
		if el.Placeholder != "" {
			slide.Elements = append(slide.Elements, Element{ID: el.Placeholder, Type: ElementText, Placeholder: el.Placeholder})
		}
	}
	return slide
}

// Resolved returns the elements to draw for a slide: the master's decorative
// elements first, then the slide's own, with placeholders taking position and
// style from the master where the slide sets none.
func (d *Deck) Resolved(slide Slide) []Element {
	master := d.Settings.Masters[slide.Layout]
	var out []Element
	byName := map[string]Element{}
	for _, el := range master.Elements {
		if el.Placeholder != "" {
			byName[el.Placeholder] = el
		} else {
			out = append(out, el)
		}
	}
	width, height := Dimensions(d.Settings.Size)
	for _, el := range slide.Elements {
		if base, ok := byName[el.Placeholder]; ok && el.Placeholder != "" {
			if el.W == 0 && el.H == 0 {
				el.X, el.Y, el.W, el.H = base.X, base.Y, base.W, base.H
			}
			el.Style = mergeStyle(base.Style, el.Style)
		}
		if el.W == 0 || el.H == 0 {
			el.X, el.Y, el.W, el.H = width*0.05, height*0.2, width*0.9, height*0.7
		}
		out = append(out, el)
	}
	return out
}

func mergeStyle(base, own *Style) *Style {
	if base == nil {
		return own
	}
	merged := *base
	if own == nil {
		return &merged
	}
	if own.FontFamily != "" {
		merged.FontFamily = own.FontFamily
	}
	if own.FontSize != 0 {
		merged.FontSize = own.FontSize
	}
	merged.Bold = merged.Bold || own.Bold
	merged.Italic = merged.Italic || own.Italic
	for _, pair := range [][2]*string{{&merged.Align, &own.Align}, {&merged.Color, &own.Color},
		{&merged.Fill, &own.Fill}, {&merged.Stroke, &own.Stroke}} {
		if *pair[1] != "" {
			*pair[0] = *pair[1]
		}
	}
	if own.StrokeWidth != 0 {
		merged.StrokeWidth = own.StrokeWidth
	}
	return &merged
}

// SlideTitle returns the text of a slide's title placeholder, or its first text.
func SlideTitle(slide Slide) string {
	for _, el := range slide.Elements {
		if el.Placeholder == "title" {
			return firstLine(el.Text)
		}
	}
	for _, el := range slide.Elements {
		if el.Type == ElementText && strings.TrimSpace(el.Text) != "" {
			return firstLine(el.Text)
		}
	}
	return ""
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(strings.TrimLeft(line, "#-*0123456789. "))
}

// MasterNames returns master names in menu order, built-in layouts first.
func (s Settings) MasterNames() []string {
	names := slices.Collect(maps.Keys(s.Masters))
	slices.SortFunc(names, func(a, b string) int {
		ia, ib := slices.Index(Layouts, a), slices.Index(Layouts, b)
		switch {
		case ia >= 0 && ib >= 0:
			return ia - ib
		case ia >= 0:
			return -1
		case ib >= 0:
			return 1
		}
		return strings.Compare(a, b)
	})
	return names
}
