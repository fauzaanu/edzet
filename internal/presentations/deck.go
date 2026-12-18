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

	"gopkg.in/yaml.v3"
)

// Layout names. Legacy v1 masters + v2 declarative archetypes.
const (
	LayoutTitle        = "title"
	LayoutTitleContent = "title-content"
	LayoutTwoColumn    = "two-column"
	LayoutSection      = "section"
	LayoutBlank        = "blank"

	// Design System v2 archetypes.
	LayoutCover      = "cover"
	LayoutAgenda     = "agenda"
	LayoutStatement  = "statement"
	LayoutStat       = "stat"
	LayoutQuote      = "quote"
	LayoutImageStart = "image-start"
	LayoutImageEnd   = "image-end"
	LayoutImageFull  = "image-full"
	LayoutCards      = "cards"
	LayoutComparison = "comparison"
	LayoutTimeline   = "timeline"
	LayoutChartFocus = "chart-focus"
	LayoutTable      = "table"
	LayoutClosing    = "closing"
)

// Layouts lists the legacy built-in master layouts in menu order.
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
	ElementIcon  = "icon"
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

// Section groups slides under a named divider and optional theme variant.
type Section struct {
	ID      string `json:"id" yaml:"id"`
	Title   string `json:"title" yaml:"title"`
	Variant string `json:"variant,omitempty" yaml:"variant,omitempty"`
}

// Settings are the deck-wide values stored in the file's `deck` frontmatter.
type Settings struct {
	Design     int                  `json:"design,omitempty" yaml:"design,omitempty"`
	Size       string               `json:"size" yaml:"size"`
	Theme      Theme                `json:"theme" yaml:"theme"`
	Transition Transition           `json:"transition" yaml:"transition"`
	Sections   []Section            `json:"sections,omitempty" yaml:"sections,omitempty"`
	Layouts    map[string]LayoutDef `json:"layouts,omitempty" yaml:"layouts,omitempty"`
	Masters    map[string]Master    `json:"masters,omitempty" yaml:"masters,omitempty"`
	Extra      map[string]any       `json:"-" yaml:"-"`
}

type settingsWire struct {
	Design     int                  `json:"design,omitempty" yaml:"design,omitempty"`
	Size       string               `json:"size" yaml:"size"`
	Theme      Theme                `json:"theme" yaml:"theme"`
	Transition Transition           `json:"transition" yaml:"transition"`
	Sections   []Section            `json:"sections,omitempty" yaml:"sections,omitempty"`
	Layouts    map[string]LayoutDef `json:"layouts,omitempty" yaml:"layouts,omitempty"`
	Masters    map[string]Master    `json:"masters,omitempty" yaml:"masters,omitempty"`
}

var settingsKnownKeys = map[string]struct{}{
	"design": {}, "size": {}, "theme": {}, "transition": {}, "sections": {}, "layouts": {}, "masters": {},
}

func (s Settings) toWire() settingsWire {
	return settingsWire{
		Design: s.Design, Size: s.Size, Theme: s.Theme, Transition: s.Transition,
		Sections: s.Sections, Layouts: s.Layouts, Masters: s.Masters,
	}
}

func (s *Settings) fromWire(w settingsWire) {
	s.Design, s.Size, s.Theme, s.Transition = w.Design, w.Size, w.Theme, w.Transition
	s.Sections, s.Layouts, s.Masters = w.Sections, w.Layouts, w.Masters
}

func (s Settings) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(s.toWire(), s.Extra) }
func (s *Settings) UnmarshalJSON(data []byte) error {
	var w settingsWire
	if err := unmarshalJSONWithExtra(data, &w, settingsKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
}
func (s Settings) MarshalYAML() (any, error) { return marshalYAMLWithExtra(s.toWire(), s.Extra) }
func (s *Settings) UnmarshalYAML(node *yaml.Node) error {
	var w settingsWire
	if err := unmarshalYAMLWithExtra(node, &w, settingsKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
}

// ThemeRoles maps semantic design roles to hex colors or palette aliases.
type ThemeRoles struct {
	Surface    string   `json:"surface,omitempty" yaml:"surface,omitempty"`
	OnSurface  string   `json:"onSurface,omitempty" yaml:"onSurface,omitempty"`
	SurfaceAlt string   `json:"surfaceAlt,omitempty" yaml:"surfaceAlt,omitempty"`
	Primary    string   `json:"primary,omitempty" yaml:"primary,omitempty"`
	Secondary  string   `json:"secondary,omitempty" yaml:"secondary,omitempty"`
	Emphasis   string   `json:"emphasis,omitempty" yaml:"emphasis,omitempty"`
	Muted      string   `json:"muted,omitempty" yaml:"muted,omitempty"`
	Chart      []string `json:"chart,omitempty" yaml:"chart,omitempty"`
}

// ScriptFont pairs Latin and Thaana font families.
type ScriptFont struct {
	Latin  string `json:"latin,omitempty" yaml:"latin,omitempty"`
	Thaana string `json:"thaana,omitempty" yaml:"thaana,omitempty"`
}

// TypeScale defines font sizes in slide units.
type TypeScale struct {
	Display float64 `json:"display,omitempty" yaml:"display,omitempty"`
	H1      float64 `json:"h1,omitempty" yaml:"h1,omitempty"`
	H2      float64 `json:"h2,omitempty" yaml:"h2,omitempty"`
	Body    float64 `json:"body,omitempty" yaml:"body,omitempty"`
	Caption float64 `json:"caption,omitempty" yaml:"caption,omitempty"`
}

// ScriptLineHeight defines line-height multipliers per script.
type ScriptLineHeight struct {
	Latin  float64 `json:"latin,omitempty" yaml:"latin,omitempty"`
	Thaana float64 `json:"thaana,omitempty" yaml:"thaana,omitempty"`
}

// ThemeType holds v2 typography settings.
type ThemeType struct {
	Heading    *ScriptFont       `json:"heading,omitempty" yaml:"heading,omitempty"`
	Body       *ScriptFont       `json:"body,omitempty" yaml:"body,omitempty"`
	Scale      *TypeScale        `json:"scale,omitempty" yaml:"scale,omitempty"`
	LineHeight *ScriptLineHeight `json:"lineHeight,omitempty" yaml:"lineHeight,omitempty"`
}

// Scrim overlays a translucent tint over a background image for text contrast.
type Scrim struct {
	Color   string  `json:"color" yaml:"color"`
	Opacity float64 `json:"opacity" yaml:"opacity"`
}

// Background represents a solid, gradient, or image slide/master/motif background.
type Background struct {
	Type  string   `json:"type" yaml:"type"` // solid, gradient, image
	Color string   `json:"color,omitempty" yaml:"color,omitempty"`
	Angle float64  `json:"angle,omitempty" yaml:"angle,omitempty"`
	Stops []string `json:"stops,omitempty" yaml:"stops,omitempty"`
	Src   string   `json:"src,omitempty" yaml:"src,omitempty"`
	Fit   string   `json:"fit,omitempty" yaml:"fit,omitempty"` // cover, contain
	Focus string   `json:"focus,omitempty" yaml:"focus,omitempty"`
	Scrim *Scrim   `json:"scrim,omitempty" yaml:"scrim,omitempty"`
}

// ThemeMotif holds decorative defaults shared by a theme.
type ThemeMotif struct {
	Radius     float64     `json:"radius,omitempty" yaml:"radius,omitempty"`
	Shadow     string      `json:"shadow,omitempty" yaml:"shadow,omitempty"`         // none, soft, lifted
	ImageFrame string      `json:"imageFrame,omitempty" yaml:"imageFrame,omitempty"` // none, rounded, circle
	Card       string      `json:"card,omitempty" yaml:"card,omitempty"`             // tint, outline, shadow
	Background *Background `json:"background,omitempty" yaml:"background,omitempty"`
}

// Theme applies one set of colours and fonts to every slide. Empty fonts use
// the writer's Edzet typography. V1 keys are kept in sync alongside v2 fields.
type Theme struct {
	Name        string                `json:"name,omitempty" yaml:"name,omitempty"`
	Background  string                `json:"background" yaml:"background"`
	Text        string                `json:"text" yaml:"text"`
	Accent      string                `json:"accent" yaml:"accent"`
	Accent2     string                `json:"accent2,omitempty" yaml:"accent2,omitempty"`
	HeadingFont string                `json:"headingFont,omitempty" yaml:"headingFont,omitempty"`
	BodyFont    string                `json:"bodyFont,omitempty" yaml:"bodyFont,omitempty"`
	Source      string                `json:"source,omitempty" yaml:"source,omitempty"`
	Colors      map[string]string     `json:"colors,omitempty" yaml:"colors,omitempty"`
	Roles       *ThemeRoles           `json:"roles,omitempty" yaml:"roles,omitempty"`
	Variants    map[string]ThemeRoles `json:"variants,omitempty" yaml:"variants,omitempty"`
	Type        *ThemeType            `json:"type,omitempty" yaml:"type,omitempty"`
	Motif       *ThemeMotif           `json:"motif,omitempty" yaml:"motif,omitempty"`
	Extra       map[string]any        `json:"-" yaml:"-"`
}

type themeWire struct {
	Name        string                `json:"name,omitempty" yaml:"name,omitempty"`
	Background  string                `json:"background" yaml:"background"`
	Text        string                `json:"text" yaml:"text"`
	Accent      string                `json:"accent" yaml:"accent"`
	Accent2     string                `json:"accent2,omitempty" yaml:"accent2,omitempty"`
	HeadingFont string                `json:"headingFont,omitempty" yaml:"headingFont,omitempty"`
	BodyFont    string                `json:"bodyFont,omitempty" yaml:"bodyFont,omitempty"`
	Source      string                `json:"source,omitempty" yaml:"source,omitempty"`
	Colors      map[string]string     `json:"colors,omitempty" yaml:"colors,omitempty"`
	Roles       *ThemeRoles           `json:"roles,omitempty" yaml:"roles,omitempty"`
	Variants    map[string]ThemeRoles `json:"variants,omitempty" yaml:"variants,omitempty"`
	Type        *ThemeType            `json:"type,omitempty" yaml:"type,omitempty"`
	Motif       *ThemeMotif           `json:"motif,omitempty" yaml:"motif,omitempty"`
}

var themeKnownKeys = map[string]struct{}{
	"name": {}, "background": {}, "text": {}, "accent": {}, "accent2": {},
	"headingFont": {}, "bodyFont": {}, "source": {}, "colors": {}, "roles": {},
	"variants": {}, "type": {}, "motif": {},
}

func (t Theme) toWire() themeWire {
	return themeWire{
		Name: t.Name, Background: t.Background, Text: t.Text, Accent: t.Accent, Accent2: t.Accent2,
		HeadingFont: t.HeadingFont, BodyFont: t.BodyFont, Source: t.Source, Colors: t.Colors,
		Roles: t.Roles, Variants: t.Variants, Type: t.Type, Motif: t.Motif,
	}
}

func (t *Theme) fromWire(w themeWire) {
	t.Name, t.Background, t.Text, t.Accent, t.Accent2 = w.Name, w.Background, w.Text, w.Accent, w.Accent2
	t.HeadingFont, t.BodyFont, t.Source, t.Colors = w.HeadingFont, w.BodyFont, w.Source, w.Colors
	t.Roles, t.Variants, t.Type, t.Motif = w.Roles, w.Variants, w.Type, w.Motif
}

func (t Theme) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(t.toWire(), t.Extra) }
func (t *Theme) UnmarshalJSON(data []byte) error {
	var w themeWire
	if err := unmarshalJSONWithExtra(data, &w, themeKnownKeys, &t.Extra); err != nil {
		return err
	}
	t.fromWire(w)
	return nil
}
func (t Theme) MarshalYAML() (any, error) { return marshalYAMLWithExtra(t.toWire(), t.Extra) }
func (t *Theme) UnmarshalYAML(node *yaml.Node) error {
	var w themeWire
	if err := unmarshalYAMLWithExtra(node, &w, themeKnownKeys, &t.Extra); err != nil {
		return err
	}
	t.fromWire(w)
	return nil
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
	Name           string         `json:"name,omitempty" yaml:"name,omitempty"`
	Background     string         `json:"-" yaml:"-"`
	BackgroundFill *Background    `json:"-" yaml:"-"`
	Elements       []Element      `json:"elements" yaml:"elements"`
	Extra          map[string]any `json:"-" yaml:"-"`
}

// EffectiveBackground returns the master's structured background, if any.
func (m Master) EffectiveBackground() *Background {
	if m.BackgroundFill != nil {
		return m.BackgroundFill
	}
	if m.Background != "" {
		return &Background{Type: "solid", Color: m.Background}
	}
	return nil
}

type masterWire struct {
	Name       string           `json:"name,omitempty" yaml:"name,omitempty"`
	Background *backgroundUnion `json:"background,omitempty" yaml:"background,omitempty"`
	Elements   []Element        `json:"elements" yaml:"elements"`
}

var masterKnownKeys = map[string]struct{}{
	"name": {}, "background": {}, "elements": {},
}

func (m Master) toWire() masterWire {
	var bg *backgroundUnion
	if m.BackgroundFill != nil || m.Background != "" {
		bg = &backgroundUnion{str: m.Background, fill: m.BackgroundFill}
	}
	return masterWire{Name: m.Name, Background: bg, Elements: m.Elements}
}

func (m *Master) fromWire(w masterWire) {
	m.Name, m.Elements = w.Name, w.Elements
	if w.Background != nil {
		m.Background, m.BackgroundFill = w.Background.str, w.Background.fill
	}
}

func (m Master) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(m.toWire(), m.Extra) }
func (m *Master) UnmarshalJSON(data []byte) error {
	var w masterWire
	if err := unmarshalJSONWithExtra(data, &w, masterKnownKeys, &m.Extra); err != nil {
		return err
	}
	m.fromWire(w)
	return nil
}
func (m Master) MarshalYAML() (any, error) { return marshalYAMLWithExtra(m.toWire(), m.Extra) }
func (m *Master) UnmarshalYAML(node *yaml.Node) error {
	var w masterWire
	if err := unmarshalYAMLWithExtra(node, &w, masterKnownKeys, &m.Extra); err != nil {
		return err
	}
	m.fromWire(w)
	return nil
}

// Slide is one slide. Elements that name a placeholder inherit their
// position and style from the layout's master unless they set their own.
type Slide struct {
	ID             string         `json:"id" yaml:"id"`
	Layout         string         `json:"layout" yaml:"layout"`
	Variant        string         `json:"variant,omitempty" yaml:"variant,omitempty"`
	Section        string         `json:"section,omitempty" yaml:"section,omitempty"`
	Background     string         `json:"-" yaml:"-"`
	BackgroundFill *Background    `json:"-" yaml:"-"`
	Hidden         bool           `json:"hidden,omitempty" yaml:"hidden,omitempty"`
	Transition     *Transition    `json:"transition,omitempty" yaml:"transition,omitempty"`
	Slots          map[string]any `json:"slots,omitempty" yaml:"slots,omitempty"`
	Elements       []Element      `json:"elements" yaml:"elements"`
	Notes          string         `json:"notes" yaml:"notes"`
	Extra          map[string]any `json:"-" yaml:"-"`
}

// EffectiveBackground returns the slide's structured background, if any.
func (s Slide) EffectiveBackground() *Background {
	if s.BackgroundFill != nil {
		return s.BackgroundFill
	}
	if s.Background != "" {
		return &Background{Type: "solid", Color: s.Background}
	}
	return nil
}

type slideWire struct {
	ID         string           `json:"id" yaml:"id"`
	Layout     string           `json:"layout" yaml:"layout"`
	Variant    string           `json:"variant,omitempty" yaml:"variant,omitempty"`
	Section    string           `json:"section,omitempty" yaml:"section,omitempty"`
	Background *backgroundUnion `json:"background,omitempty" yaml:"background,omitempty"`
	Hidden     bool             `json:"hidden,omitempty" yaml:"hidden,omitempty"`
	Transition *Transition      `json:"transition,omitempty" yaml:"transition,omitempty"`
	Slots      map[string]any   `json:"slots,omitempty" yaml:"slots,omitempty"`
	Elements   []Element        `json:"elements" yaml:"elements"`
	Notes      string           `json:"notes" yaml:"notes"`
}

var slideKnownKeys = map[string]struct{}{
	"id": {}, "layout": {}, "variant": {}, "section": {}, "background": {},
	"hidden": {}, "transition": {}, "slots": {}, "elements": {}, "notes": {},
}

func (s Slide) toWire() slideWire {
	var bg *backgroundUnion
	if s.BackgroundFill != nil || s.Background != "" {
		bg = &backgroundUnion{str: s.Background, fill: s.BackgroundFill}
	}
	return slideWire{
		ID: s.ID, Layout: s.Layout, Variant: s.Variant, Section: s.Section,
		Background: bg, Hidden: s.Hidden, Transition: s.Transition,
		Slots: s.Slots, Elements: s.Elements, Notes: s.Notes,
	}
}

func (s *Slide) fromWire(w slideWire) {
	s.ID, s.Layout, s.Variant, s.Section = w.ID, w.Layout, w.Variant, w.Section
	s.Hidden, s.Transition, s.Slots, s.Elements, s.Notes = w.Hidden, w.Transition, w.Slots, w.Elements, w.Notes
	if w.Background != nil {
		s.Background, s.BackgroundFill = w.Background.str, w.Background.fill
	}
}

func (s Slide) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(s.toWire(), s.Extra) }
func (s *Slide) UnmarshalJSON(data []byte) error {
	var w slideWire
	if err := unmarshalJSONWithExtra(data, &w, slideKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
}
func (s Slide) MarshalYAML() (any, error) { return marshalYAMLWithExtra(s.toWire(), s.Extra) }
func (s *Slide) UnmarshalYAML(node *yaml.Node) error {
	var w slideWire
	if err := unmarshalYAMLWithExtra(node, &w, slideKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
}

// Element is one object on a slide or master.
type Element struct {
	ID          string         `json:"id" yaml:"id"`
	Type        string         `json:"type" yaml:"type"`
	Placeholder string         `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	X           float64        `json:"x,omitempty" yaml:"x,omitempty"`
	Y           float64        `json:"y,omitempty" yaml:"y,omitempty"`
	W           float64        `json:"w,omitempty" yaml:"w,omitempty"`
	H           float64        `json:"h,omitempty" yaml:"h,omitempty"`
	Shape       string         `json:"shape,omitempty" yaml:"shape,omitempty"` // rect, roundRect, ellipse
	Icon        string         `json:"icon,omitempty" yaml:"icon,omitempty"`   // Lucide icon name
	Radius      float64        `json:"radius,omitempty" yaml:"radius,omitempty"`
	Shadow      string         `json:"shadow,omitempty" yaml:"shadow,omitempty"` // none, soft, lifted
	Opacity     float64        `json:"opacity,omitempty" yaml:"opacity,omitempty"`
	Rotation    float64        `json:"rotation,omitempty" yaml:"rotation,omitempty"`
	Fit         string         `json:"fit,omitempty" yaml:"fit,omitempty"`     // cover, contain
	Focus       string         `json:"focus,omitempty" yaml:"focus,omitempty"` // center, top, etc.
	Frame       string         `json:"frame,omitempty" yaml:"frame,omitempty"` // none, rounded, circle
	Pinned      bool           `json:"pinned,omitempty" yaml:"pinned,omitempty"`
	Style       *Style         `json:"style,omitempty" yaml:"style,omitempty"`
	Chart       *Chart         `json:"chart,omitempty" yaml:"chart,omitempty"`
	Text        string         `json:"text,omitempty" yaml:"text,omitempty"`
	Src         string         `json:"src,omitempty" yaml:"src,omitempty"`
	Alt         string         `json:"alt,omitempty" yaml:"alt,omitempty"`
	Table       [][]string     `json:"table,omitempty" yaml:"table,omitempty"`
	Extra       map[string]any `json:"-" yaml:"-"`
}

type elementWire struct {
	ID          string     `json:"id" yaml:"id"`
	Type        string     `json:"type" yaml:"type"`
	Placeholder string     `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	X           float64    `json:"x,omitempty" yaml:"x,omitempty"`
	Y           float64    `json:"y,omitempty" yaml:"y,omitempty"`
	W           float64    `json:"w,omitempty" yaml:"w,omitempty"`
	H           float64    `json:"h,omitempty" yaml:"h,omitempty"`
	Shape       string     `json:"shape,omitempty" yaml:"shape,omitempty"`
	Icon        string     `json:"icon,omitempty" yaml:"icon,omitempty"`
	Radius      float64    `json:"radius,omitempty" yaml:"radius,omitempty"`
	Shadow      string     `json:"shadow,omitempty" yaml:"shadow,omitempty"`
	Opacity     float64    `json:"opacity,omitempty" yaml:"opacity,omitempty"`
	Rotation    float64    `json:"rotation,omitempty" yaml:"rotation,omitempty"`
	Fit         string     `json:"fit,omitempty" yaml:"fit,omitempty"`
	Focus       string     `json:"focus,omitempty" yaml:"focus,omitempty"`
	Frame       string     `json:"frame,omitempty" yaml:"frame,omitempty"`
	Pinned      bool       `json:"pinned,omitempty" yaml:"pinned,omitempty"`
	Style       *Style     `json:"style,omitempty" yaml:"style,omitempty"`
	Chart       *Chart     `json:"chart,omitempty" yaml:"chart,omitempty"`
	Text        string     `json:"text,omitempty" yaml:"text,omitempty"`
	Src         string     `json:"src,omitempty" yaml:"src,omitempty"`
	Alt         string     `json:"alt,omitempty" yaml:"alt,omitempty"`
	Table       [][]string `json:"table,omitempty" yaml:"table,omitempty"`
}

var elementKnownKeys = map[string]struct{}{
	"id": {}, "type": {}, "placeholder": {}, "x": {}, "y": {}, "w": {}, "h": {},
	"shape": {}, "icon": {}, "radius": {}, "shadow": {}, "opacity": {}, "rotation": {},
	"fit": {}, "focus": {}, "frame": {}, "pinned": {}, "style": {}, "chart": {},
	"text": {}, "src": {}, "alt": {}, "table": {},
}

func (e Element) toWire() elementWire {
	return elementWire{
		ID: e.ID, Type: e.Type, Placeholder: e.Placeholder,
		X: e.X, Y: e.Y, W: e.W, H: e.H,
		Shape: e.Shape, Icon: e.Icon, Radius: e.Radius, Shadow: e.Shadow,
		Opacity: e.Opacity, Rotation: e.Rotation, Fit: e.Fit, Focus: e.Focus,
		Frame: e.Frame, Pinned: e.Pinned, Style: e.Style, Chart: e.Chart,
		Text: e.Text, Src: e.Src, Alt: e.Alt, Table: e.Table,
	}
}

func (e *Element) fromWire(w elementWire) {
	e.ID, e.Type, e.Placeholder = w.ID, w.Type, w.Placeholder
	e.X, e.Y, e.W, e.H = w.X, w.Y, w.W, w.H
	e.Shape, e.Icon, e.Radius, e.Shadow = w.Shape, w.Icon, w.Radius, w.Shadow
	e.Opacity, e.Rotation, e.Fit, e.Focus = w.Opacity, w.Rotation, w.Fit, w.Focus
	e.Frame, e.Pinned, e.Style, e.Chart = w.Frame, w.Pinned, w.Style, w.Chart
	e.Text, e.Src, e.Alt, e.Table = w.Text, w.Src, w.Alt, w.Table
}

func (e Element) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(e.toWire(), e.Extra) }
func (e *Element) UnmarshalJSON(data []byte) error {
	var w elementWire
	if err := unmarshalJSONWithExtra(data, &w, elementKnownKeys, &e.Extra); err != nil {
		return err
	}
	e.fromWire(w)
	return nil
}
func (e Element) MarshalYAML() (any, error) { return marshalYAMLWithExtra(e.toWire(), e.Extra) }
func (e *Element) UnmarshalYAML(node *yaml.Node) error {
	var w elementWire
	if err := unmarshalYAMLWithExtra(node, &w, elementKnownKeys, &e.Extra); err != nil {
		return err
	}
	e.fromWire(w)
	return nil
}

// Style is box-level formatting. Runs inside text use Markdown **bold** and
// *italic*; lists use "- " and "1. " with two spaces per indent level.
type Style struct {
	FontFamily  string         `json:"fontFamily,omitempty" yaml:"fontFamily,omitempty"`
	FontSize    float64        `json:"fontSize,omitempty" yaml:"fontSize,omitempty"`
	Bold        bool           `json:"bold,omitempty" yaml:"bold,omitempty"`
	Italic      bool           `json:"italic,omitempty" yaml:"italic,omitempty"`
	Align       string         `json:"align,omitempty" yaml:"align,omitempty"` // start, center, end
	Color       string         `json:"color,omitempty" yaml:"color,omitempty"`
	Fill        string         `json:"fill,omitempty" yaml:"fill,omitempty"`
	Stroke      string         `json:"stroke,omitempty" yaml:"stroke,omitempty"`
	StrokeWidth float64        `json:"strokeWidth,omitempty" yaml:"strokeWidth,omitempty"`
	Extra       map[string]any `json:"-" yaml:"-"`
}

type styleWire struct {
	FontFamily  string  `json:"fontFamily,omitempty" yaml:"fontFamily,omitempty"`
	FontSize    float64 `json:"fontSize,omitempty" yaml:"fontSize,omitempty"`
	Bold        bool    `json:"bold,omitempty" yaml:"bold,omitempty"`
	Italic      bool    `json:"italic,omitempty" yaml:"italic,omitempty"`
	Align       string  `json:"align,omitempty" yaml:"align,omitempty"`
	Color       string  `json:"color,omitempty" yaml:"color,omitempty"`
	Fill        string  `json:"fill,omitempty" yaml:"fill,omitempty"`
	Stroke      string  `json:"stroke,omitempty" yaml:"stroke,omitempty"`
	StrokeWidth float64 `json:"strokeWidth,omitempty" yaml:"strokeWidth,omitempty"`
}

var styleKnownKeys = map[string]struct{}{
	"fontFamily": {}, "fontSize": {}, "bold": {}, "italic": {}, "align": {},
	"color": {}, "fill": {}, "stroke": {}, "strokeWidth": {},
}

func (s Style) toWire() styleWire {
	return styleWire{
		FontFamily: s.FontFamily, FontSize: s.FontSize, Bold: s.Bold, Italic: s.Italic,
		Align: s.Align, Color: s.Color, Fill: s.Fill, Stroke: s.Stroke, StrokeWidth: s.StrokeWidth,
	}
}

func (s *Style) fromWire(w styleWire) {
	s.FontFamily, s.FontSize, s.Bold, s.Italic = w.FontFamily, w.FontSize, w.Bold, w.Italic
	s.Align, s.Color, s.Fill, s.Stroke, s.StrokeWidth = w.Align, w.Color, w.Fill, w.Stroke, w.StrokeWidth
}

func (s Style) MarshalJSON() ([]byte, error) { return marshalJSONWithExtra(s.toWire(), s.Extra) }
func (s *Style) UnmarshalJSON(data []byte) error {
	var w styleWire
	if err := unmarshalJSONWithExtra(data, &w, styleKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
}
func (s Style) MarshalYAML() (any, error) { return marshalYAMLWithExtra(s.toWire(), s.Extra) }
func (s *Style) UnmarshalYAML(node *yaml.Node) error {
	var w styleWire
	if err := unmarshalYAMLWithExtra(node, &w, styleKnownKeys, &s.Extra); err != nil {
		return err
	}
	s.fromWire(w)
	return nil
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
	if s.Theme.Roles != nil {
		SyncThemeV1(&s.Theme)
	}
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
		if !isKnownLayout(slide.Layout, s.Masters, s.Layouts) {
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

func isKnownLayout(name string, masters map[string]Master, custom map[string]LayoutDef) bool {
	if _, ok := masters[name]; ok {
		return true
	}
	if _, ok := custom[name]; ok {
		return true
	}
	_, ok := builtInLayoutMap()[name]
	return ok
}

// NewSlide returns an empty slide whose placeholders follow the layout's master
// or declarative layout definition.
func (d *Deck) NewSlide(layout string) Slide {
	if master, ok := d.Settings.Masters[layout]; ok {
		slide := Slide{ID: NewID(), Layout: layout, Elements: []Element{}}
		for _, el := range master.Elements {
			if el.Placeholder != "" {
				slide.Elements = append(slide.Elements, Element{ID: el.Placeholder, Type: ElementText, Placeholder: el.Placeholder})
			}
		}
		return slide
	}
	if isKnownLayout(layout, d.Settings.Masters, d.Settings.Layouts) {
		return Slide{ID: NewID(), Layout: layout, Slots: map[string]any{}, Elements: []Element{}}
	}
	layout = LayoutTitleContent
	master := d.Settings.Masters[layout]
	slide := Slide{ID: NewID(), Layout: layout, Elements: []Element{}}
	for _, el := range master.Elements {
		if el.Placeholder != "" {
			slide.Elements = append(slide.Elements, Element{ID: el.Placeholder, Type: ElementText, Placeholder: el.Placeholder})
		}
	}
	return slide
}

// Resolved returns the elements to draw for a slide. For slides using v2
// declarative layouts or slots, it delegates to ResolveLayout. For legacy
// master-based slides, it merges master placeholders with slide elements.
func (d *Deck) Resolved(slide Slide) []Element {
	if len(slide.Slots) > 0 || isV2Archetype(slide.Layout, d.Settings.Layouts) {
		return ResolveLayout(*d, slide, d.Settings.Layouts)
	}
	return d.resolvedMaster(slide)
}

func (d *Deck) resolvedWith(slide Slide, rt ResolvedTheme, roles ResolvedRoles) []Element {
	if len(slide.Slots) > 0 || isV2Archetype(slide.Layout, d.Settings.Layouts) {
		return resolveLayoutWith(*d, slide, d.Settings.Layouts, rt, roles)
	}
	return d.resolvedMaster(slide)
}

func (d *Deck) resolvedMaster(slide Slide) []Element {
	master := d.Settings.Masters[slide.Layout]
	var out []Element
	var byName map[string]Element
	for _, el := range master.Elements {
		if el.Placeholder != "" {
			if byName == nil {
				byName = make(map[string]Element, len(master.Elements))
			}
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
	if len(own.Extra) > 0 {
		merged.Extra = cloneMap(own.Extra)
	}
	return &merged
}

// SlideTitle returns the text of a slide's title placeholder/slot, or its first text.
func SlideTitle(slide Slide) string {
	if slide.Slots != nil {
		for _, key := range []string{"title", "statement", "quote"} {
			if v, ok := slide.Slots[key].(string); ok && strings.TrimSpace(v) != "" {
				return firstLine(v)
			}
		}
	}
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
