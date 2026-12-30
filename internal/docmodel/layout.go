package docmodel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// LayoutKey is the frontmatter key that holds the layout.
const LayoutKey = "edzet_layout"

// Layout is the typed view of edzet_layout. Unknown keys are not represented
// here; they stay in the stored JSON and in the file.
type Layout struct {
	automaticProfile bool
	Profile          any               `json:"profile,omitempty"`
	Dialect          int               `json:"dialect,omitempty"`
	Page             Page              `json:"page"`
	Defaults         Props             `json:"defaults,omitempty"`
	Styles           map[string]*Style `json:"styles,omitempty"`
	Headers          map[string]*Band  `json:"headers,omitempty"`
	Footers          map[string]*Band  `json:"footers,omitempty"`
	Watermark        *Watermark        `json:"watermark,omitempty"`
	Numbering        Numbering         `json:"numbering"`
	Notes            Notes             `json:"notes"`
	Comments         map[string]*Note  `json:"comments,omitempty"`
	Citations        *CitationConfig   `json:"citations,omitempty"`
}

// CitationConfig configures citation and bibliography formatting in edzet_layout.citations.
type CitationConfig struct {
	Style             string `json:"style,omitempty"`
	Locale            string `json:"locale,omitempty"`
	AutoBibliography  bool   `json:"autoBibliography,omitempty"`
	BibliographyTitle string `json:"bibliographyTitle,omitempty"`
}

// Page is the page setup. Lengths are twips.
type Page struct {
	Set           bool        `json:"set,omitempty"`
	Size          string      `json:"size"`
	Orientation   string      `json:"orientation"`
	Width         int         `json:"width"`
	Height        int         `json:"height"`
	Margins       Margins     `json:"margins"`
	MirrorMargins bool        `json:"mirrorMargins,omitempty"`
	VerticalAlign string      `json:"verticalAlign,omitempty"`
	Columns       PageColumns `json:"columns"`
	Border        *PageBorder `json:"border,omitempty"`
	Background    string      `json:"background,omitempty"`
}

// Margins are page margins in twips; Start and End are logical.
type Margins struct {
	Top    int `json:"top"`
	Bottom int `json:"bottom"`
	Start  int `json:"start"`
	End    int `json:"end"`
	Header int `json:"header"`
	Footer int `json:"footer"`
	Gutter int `json:"gutter,omitempty"`
}

// PageColumns is the default column layout.
type PageColumns struct {
	Count int  `json:"count"`
	Gap   int  `json:"gap"`
	Rule  bool `json:"rule,omitempty"`
}

// PageBorder is a page border.
type PageBorder struct {
	Line   string `json:"line"`
	Offset int    `json:"offset,omitempty"`
	Pages  string `json:"pages,omitempty"`
}

// Style is a named style.
type Style struct {
	Type    string `json:"type,omitempty"`
	BasedOn string `json:"basedOn,omitempty"`
	Next    string `json:"next,omitempty"`
	Props   Props  `json:"props,omitempty"`
}

// Band is a header or footer definition.
type Band struct {
	None   bool   `json:"none,omitempty"`
	Start  *Slot  `json:"start,omitempty"`
	Center *Slot  `json:"center,omitempty"`
	End    *Slot  `json:"end,omitempty"`
	Rule   bool   `json:"rule,omitempty"`
	Style  string `json:"style,omitempty"`
}

// Slot is one header or footer slot: one line of inline Markdown, or blocks.
type Slot struct {
	Text     string    `json:"text,omitempty"`
	Blocks   string    `json:"blocks,omitempty"`
	Inlines  []*Inline `json:"inlines,omitempty"`
	Children []*Block  `json:"children,omitempty"`
}

// Watermark is a text or image watermark.
type Watermark struct {
	Text    string  `json:"text,omitempty"`
	Image   string  `json:"image,omitempty"`
	Color   string  `json:"color,omitempty"`
	Opacity float64 `json:"opacity,omitempty"`
	Angle   int     `json:"angle,omitempty"`
	Size    string  `json:"size,omitempty"`
	Width   string  `json:"width,omitempty"`
}

// Numbering holds heading, page and caption numbering.
type Numbering struct {
	Headings HeadingNumbering  `json:"headings"`
	Pages    PageNumbering     `json:"pages"`
	Captions map[string]string `json:"captions,omitempty"`
}

// HeadingNumbering configures numbered headings.
type HeadingNumbering struct {
	Enabled bool     `json:"enabled,omitempty"`
	Levels  []string `json:"levels,omitempty"`
	Format  string   `json:"format,omitempty"`
}

// PageNumbering configures page numbers.
type PageNumbering struct {
	Start  int    `json:"start,omitempty"`
	Format string `json:"format,omitempty"`
}

// Notes configures footnotes and endnotes.
type Notes struct {
	FootnoteFormat string `json:"footnoteFormat"`
	EndnoteFormat  string `json:"endnoteFormat"`
	Restart        string `json:"restart"`
}

// Note is a comment body for {comment=id} spans.
type Note struct {
	Author string `json:"author,omitempty"`
	Date   string `json:"date,omitempty"`
	Text   string `json:"text,omitempty"`
}

var numberFormats = map[string]bool{"decimal": true, "lower-roman": true, "upper-roman": true, "arabic-indic": true, "thaana": true, "lower-alpha": true, "upper-alpha": true}

// NormalizeValue converts a decoded YAML or JSON value to JSON-compatible
// types: maps with string keys, []any, strings, float64, bool and nil.
func NormalizeValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = NormalizeValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = NormalizeValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = NormalizeValue(val)
		}
		return out
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	case float32:
		return float64(x)
	case time.Time:
		if x.Hour() == 0 && x.Minute() == 0 && x.Second() == 0 && x.Nanosecond() == 0 {
			return x.Format("2006-01-02")
		}
		return x.Format(time.RFC3339)
	}
	return v
}

// DefaultLayout returns the layout of a document without edzet_layout.
func DefaultLayout() Layout {
	l, _ := ParseLayout(nil)
	return l
}

// ParseLayoutJSON reads stored layout JSON leniently.
func ParseLayoutJSON(raw json.RawMessage) (Layout, []Warning) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return ParseLayout(nil)
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		l, _ := ParseLayout(nil)
		return l, []Warning{{Code: WarnBadValue, Message: "edzet_layout is not valid JSON"}}
	}
	return ParseLayout(value)
}

// Dialect returns the body dialect stored in layout JSON (1 when absent).
func Dialect(raw json.RawMessage) int {
	var probe struct {
		Dialect any `json:"dialect"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &probe) != nil {
		return 1
	}
	if f, ok := probe.Dialect.(float64); ok && f == 2 {
		return 2
	}
	return 1
}

// ParseLayout reads an edzet_layout value leniently: invalid values are
// ignored and reported, never fatal.
func ParseLayout(raw any) (Layout, []Warning) {
	load()
	v := &validation{}
	layout := Layout{Dialect: 1}
	root, _ := NormalizeValue(raw).(map[string]any)
	if raw != nil && root == nil {
		v.add(WarnBadValue, "edzet_layout must be a mapping")
	}
	if root == nil {
		root = map[string]any{}
	}
	known := map[string]bool{"dialect": true, "profile": true, "page": true, "defaults": true, "styles": true, "headers": true, "footers": true, "watermark": true, "numbering": true, "notes": true, "comments": true, "citations": true}
	for _, key := range sortedKeys(root) {
		if !known[key] {
			v.add(WarnUnknownLayoutKey, "unknown key edzet_layout."+key)
		}
	}
	if d, ok := root["dialect"]; ok && d != nil {
		if f, ok := d.(float64); ok && (f == 1 || f == 2) {
			layout.Dialect = int(f)
		} else {
			v.add(WarnBadValue, "dialect must be 1 or 2")
		}
	}
	layout.Page = parsePage(v, root["page"])
	layout.Defaults = parseDefaults(v, root["defaults"])
	layout.Styles = parseStyles(v, root["styles"])
	layout.Headers = parseBands(v, root["headers"], "headers")
	layout.Footers = parseBands(v, root["footers"], "footers")
	layout.Watermark = parseWatermark(v, root["watermark"])
	layout.Numbering = parseNumbering(v, root["numbering"])
	layout.Notes = parseNotes(v, root["notes"])
	layout.Comments = parseComments(v, root["comments"])
	layout.Citations = parseCitationsConfig(v, root["citations"])
	return applyProfile(v, layout, root["profile"], ResolveBase{}), v.warnings
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func asMap(v *validation, raw any, path string) map[string]any {
	if raw == nil {
		return nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		v.add(WarnBadValue, path+" must be a mapping")
		return nil
	}
	return m
}

func lengthField(v *validation, m map[string]any, key, path string, min, max int) (int, bool) {
	raw, ok := m[key]
	if !ok || raw == nil {
		return 0, false
	}
	text, _ := valueText(raw)
	l, ok := parseLengthText(text)
	if !ok {
		l, ok = CanonicalLength(text)
	}
	if !ok || l.Unit != "tw" {
		v.add(WarnBadValue, fmt.Sprintf("invalid length %q at %s.%s", text, path, key))
		return 0, false
	}
	if l.V < min || l.V > max {
		v.add(WarnBadValue, fmt.Sprintf("%s.%s is out of range", path, key))
		if l.V < min {
			return min, true
		}
		return max, true
	}
	return l.V, true
}

func stringField(v *validation, m map[string]any, key, path string, allowed ...string) (string, bool) {
	raw, ok := m[key]
	if !ok || raw == nil {
		return "", false
	}
	text, ok := raw.(string)
	if !ok {
		v.add(WarnBadValue, fmt.Sprintf("%s.%s must be text", path, key))
		return "", false
	}
	if len(allowed) == 0 {
		return text, true
	}
	for _, a := range allowed {
		if strings.EqualFold(a, text) {
			return a, true
		}
	}
	v.add(WarnBadValue, fmt.Sprintf("invalid value %q at %s.%s", text, path, key))
	return "", false
}

func boolField(v *validation, m map[string]any, key, path string) (bool, bool) {
	raw, ok := m[key]
	if !ok || raw == nil {
		return false, false
	}
	b, ok := parseBool(raw)
	if !ok {
		v.add(WarnBadValue, fmt.Sprintf("%s.%s must be true or false", path, key))
	}
	return b, ok
}

func intField(v *validation, m map[string]any, key, path string, min, max int) (int, bool) {
	raw, ok := m[key]
	if !ok || raw == nil {
		return 0, false
	}
	f, ok := raw.(float64)
	if !ok {
		if s, isString := raw.(string); isString {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err == nil {
				f, ok = float64(n), true
			}
		}
	}
	if !ok || f != float64(int(f)) {
		v.add(WarnBadValue, fmt.Sprintf("%s.%s must be a whole number", path, key))
		return 0, false
	}
	n := int(f)
	if n < min || n > max {
		v.add(WarnBadValue, fmt.Sprintf("%s.%s is out of range", path, key))
		if n < min {
			return min, true
		}
		return max, true
	}
	return n, true
}

func unknownKeys(v *validation, m map[string]any, path string, known ...string) {
	set := map[string]bool{}
	for _, k := range known {
		set[k] = true
	}
	for _, k := range sortedKeys(m) {
		if !set[k] {
			v.add(WarnUnknownLayoutKey, "unknown key "+path+"."+k)
		}
	}
}

const maxPageTwips = 56693 // 1000mm

func parsePage(v *validation, raw any) Page {
	load()
	page := Page{Size: builtin.Page.Size, Orientation: builtin.Page.Orientation}
	margin := func(key string) int {
		l, _ := parseLengthText(builtin.Page.Margins[key])
		return l.V
	}
	page.Margins = Margins{Top: margin("top"), Bottom: margin("bottom"), Start: margin("start"), End: margin("end"), Header: margin("header"), Footer: margin("footer")}
	gap, _ := parseLengthText(builtin.Page.ColumnGap)
	page.Columns = PageColumns{Count: 1, Gap: gap.V}
	m := asMap(v, raw, "page")
	var width, height int
	if m != nil {
		page.Set = true
		unknownKeys(v, m, "page", "size", "width", "height", "orientation", "margins", "mirrorMargins", "verticalAlign", "columns", "border", "background")
		sizes := []string{"custom"}
		for name := range builtin.PageSizes {
			sizes = append(sizes, name)
		}
		sort.Strings(sizes)
		if s, ok := stringField(v, m, "size", "page", sizes...); ok {
			page.Size = s
		}
		if s, ok := stringField(v, m, "orientation", "page", "portrait", "landscape"); ok {
			page.Orientation = s
		}
		width, _ = lengthField(v, m, "width", "page", 1440, maxPageTwips)
		height, _ = lengthField(v, m, "height", "page", 1440, maxPageTwips)
		if mm := asMap(v, m["margins"], "page.margins"); mm != nil {
			unknownKeys(v, mm, "page.margins", "top", "bottom", "start", "end", "header", "footer", "gutter")
			for _, f := range []struct {
				key string
				dst *int
			}{{"top", &page.Margins.Top}, {"bottom", &page.Margins.Bottom}, {"start", &page.Margins.Start}, {"end", &page.Margins.End}, {"header", &page.Margins.Header}, {"footer", &page.Margins.Footer}, {"gutter", &page.Margins.Gutter}} {
				if n, ok := lengthField(v, mm, f.key, "page.margins", 0, 5669); ok {
					*f.dst = n
				}
			}
		}
		if b, ok := boolField(v, m, "mirrorMargins", "page"); ok {
			page.MirrorMargins = b
		}
		if s, ok := stringField(v, m, "verticalAlign", "page", "top", "center", "bottom"); ok {
			page.VerticalAlign = s
		}
		if cm := asMap(v, m["columns"], "page.columns"); cm != nil {
			unknownKeys(v, cm, "page.columns", "count", "gap", "rule")
			if n, ok := intField(v, cm, "count", "page.columns", 1, 4); ok {
				page.Columns.Count = n
			}
			if n, ok := lengthField(v, cm, "gap", "page.columns", 0, 5669); ok {
				page.Columns.Gap = n
			}
			if b, ok := boolField(v, cm, "rule", "page.columns"); ok {
				page.Columns.Rule = b
			}
		}
		if bm := asMap(v, m["border"], "page.border"); bm != nil {
			unknownKeys(v, bm, "page.border", "line", "offset", "pages")
			border := &PageBorder{}
			if s, ok := stringField(v, bm, "line", "page.border"); ok {
				if b, ok := parseBorder(s); ok {
					border.Line = b.String()
				} else {
					v.add(WarnBadValue, "invalid page.border.line")
				}
			}
			if n, ok := lengthField(v, bm, "offset", "page.border", 0, 2835); ok {
				border.Offset = n
			}
			if s, ok := stringField(v, bm, "pages", "page.border", "all", "first", "notFirst"); ok {
				border.Pages = s
			}
			if border.Line != "" {
				page.Border = border
			}
		}
		if s, ok := stringField(v, m, "background", "page"); ok {
			if c, ok := parseColor(s); ok {
				page.Background = c
			} else {
				v.add(WarnBadValue, "invalid page.background")
			}
		}
	}
	if size, ok := builtin.PageSizes[page.Size]; ok {
		w, _ := parseLengthText(size.Width)
		h, _ := parseLengthText(size.Height)
		width, height = w.V, h.V
	} else if width == 0 || height == 0 {
		if page.Size == "custom" {
			v.add(WarnBadValue, "page.size custom needs width and height")
		}
		page.Size = builtin.Page.Size
		w, _ := parseLengthText(builtin.PageSizes[page.Size].Width)
		h, _ := parseLengthText(builtin.PageSizes[page.Size].Height)
		width, height = w.V, h.V
	}
	if page.Orientation == "landscape" && width < height || page.Orientation == "portrait" && width > height {
		width, height = height, width
	}
	page.Width, page.Height = width, height
	return page
}

func parseDefaults(v *validation, raw any) Props {
	m := asMap(v, raw, "defaults")
	if m == nil {
		return nil
	}
	props := v.validateProps(m, "defaults", "defaults")
	if len(props) == 0 {
		return nil
	}
	return props
}

func parseStyles(v *validation, raw any) map[string]*Style {
	m := asMap(v, raw, "styles")
	if m == nil {
		return nil
	}
	styles := map[string]*Style{}
	for _, name := range sortedKeys(m) {
		if !ValidName(name) {
			v.add(WarnBadValue, fmt.Sprintf("invalid style name %q", name))
			continue
		}
		sm := asMap(v, m[name], "styles."+name)
		if sm == nil {
			continue
		}
		style := &Style{}
		rest := map[string]any{}
		for k, val := range sm {
			switch k {
			case "type", "basedOn", "next":
			default:
				rest[k] = val
			}
		}
		if s, ok := stringField(v, sm, "type", "styles."+name, "paragraph", "character", "table"); ok && s != "paragraph" {
			style.Type = s
		}
		for _, f := range []struct {
			key string
			dst *string
		}{{"basedOn", &style.BasedOn}, {"next", &style.Next}} {
			if s, ok := stringField(v, sm, f.key, "styles."+name); ok {
				if ValidName(s) {
					*f.dst = s
				} else {
					v.add(WarnBadValue, fmt.Sprintf("invalid style name %q at styles.%s.%s", s, name, f.key))
				}
			}
		}
		props := v.validateProps(rest, "style", "styles."+name)
		if len(props) > 0 {
			style.Props = props
		}
		styles[name] = style
	}
	if len(styles) == 0 {
		return nil
	}
	return styles
}

func parseSlot(v *validation, raw any, path string) *Slot {
	switch x := raw.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return nil
		}
		if strings.ContainsAny(x, "\n\r") {
			v.add(WarnBadValue, path+" must be one line; use {blocks: ...} for several")
			return nil
		}
		return &Slot{Text: x}
	case map[string]any:
		unknownKeys(v, x, path, "blocks")
		if s, ok := stringField(v, x, "blocks", path); ok && s != "" {
			return &Slot{Blocks: s}
		}
		return nil
	}
	v.add(WarnBadValue, path+" must be text")
	return nil
}

func parseBands(v *validation, raw any, path string) map[string]*Band {
	m := asMap(v, raw, path)
	if m == nil {
		return nil
	}
	bands := map[string]*Band{}
	for _, name := range sortedKeys(m) {
		if !ValidName(name) {
			v.add(WarnBadValue, fmt.Sprintf("invalid %s name %q", path, name))
			continue
		}
		p := path + "." + name
		if s, ok := m[name].(string); ok {
			if s == "none" {
				bands[name] = &Band{None: true}
			} else {
				v.add(WarnBadValue, p+" must be a mapping or none")
			}
			continue
		}
		bm := asMap(v, m[name], p)
		if bm == nil {
			continue
		}
		unknownKeys(v, bm, p, "start", "center", "end", "rule", "style")
		band := &Band{Start: parseSlot(v, bm["start"], p+".start"), Center: parseSlot(v, bm["center"], p+".center"), End: parseSlot(v, bm["end"], p+".end")}
		if b, ok := boolField(v, bm, "rule", p); ok {
			band.Rule = b
		}
		if s, ok := stringField(v, bm, "style", p); ok {
			if ValidName(s) {
				band.Style = s
			} else {
				v.add(WarnBadValue, p+".style is not a valid style name")
			}
		}
		bands[name] = band
	}
	if len(bands) == 0 {
		return nil
	}
	return bands
}

func parseWatermark(v *validation, raw any) *Watermark {
	m := asMap(v, raw, "watermark")
	if m == nil {
		return nil
	}
	unknownKeys(v, m, "watermark", "text", "image", "color", "opacity", "angle", "size", "width")
	w := &Watermark{}
	if s, ok := stringField(v, m, "text", "watermark"); ok {
		if len([]rune(s)) > 200 || strings.ContainsAny(s, "\n\r") {
			v.add(WarnBadValue, "watermark.text is too long")
		} else {
			w.Text = s
		}
	}
	if s, ok := stringField(v, m, "image", "watermark"); ok {
		if safeImagePath(s) {
			w.Image = s
		} else {
			v.add(WarnUnsafeImage, "watermark.image must be a vault assets path")
		}
	}
	if s, ok := stringField(v, m, "color", "watermark"); ok {
		if c, ok := parseColor(s); ok {
			w.Color = c
		} else {
			v.add(WarnBadValue, "invalid watermark.color")
		}
	}
	if raw, ok := m["opacity"]; ok && raw != nil {
		if mv, ok := numberMilli(raw); ok && mv >= 0 && mv <= 1000 {
			w.Opacity = float64(mv) / 1000
		} else {
			v.add(WarnBadValue, "watermark.opacity must be between 0 and 1")
		}
	}
	if n, ok := intField(v, m, "angle", "watermark", -90, 90); ok {
		w.Angle = n
	}
	if raw, ok := m["size"]; ok && raw != nil {
		value, problem := canonicalValue(findSpec("span", "size"), raw)
		if problem == nil || problem.clamped {
			w.Size, _ = value.(string)
		} else {
			v.add(WarnBadValue, "invalid watermark.size")
		}
	}
	if raw, ok := m["width"]; ok && raw != nil {
		value, problem := canonicalValue(findSpec("image", "width"), raw)
		if problem == nil || problem.clamped {
			w.Width, _ = value.(string)
		} else {
			v.add(WarnBadValue, "invalid watermark.width")
		}
	}
	if w.Text == "" && w.Image == "" {
		return nil
	}
	return w
}

func parseNumbering(v *validation, raw any) Numbering {
	load()
	n := Numbering{}
	m := asMap(v, raw, "numbering")
	if m == nil {
		return n
	}
	unknownKeys(v, m, "numbering", "headings", "pages", "captions")
	if hm := asMap(v, m["headings"], "numbering.headings"); hm != nil {
		unknownKeys(v, hm, "numbering.headings", "enabled", "levels", "format")
		if b, ok := boolField(v, hm, "enabled", "numbering.headings"); ok {
			n.Headings.Enabled = b
		}
		if raw, ok := hm["levels"]; ok && raw != nil {
			list, ok := raw.([]any)
			if !ok || len(list) > 9 {
				v.add(WarnBadValue, "numbering.headings.levels must be a list of up to 9 patterns")
			} else {
				for _, item := range list {
					s, ok := item.(string)
					if !ok || len([]rune(s)) > 40 || strings.ContainsAny(s, "\n\r") {
						v.add(WarnBadValue, "invalid heading number pattern")
						s = ""
					}
					n.Headings.Levels = append(n.Headings.Levels, s)
				}
			}
		}
		if s, ok := stringField(v, hm, "format", "numbering.headings"); ok {
			if numberFormats[s] {
				n.Headings.Format = s
			} else {
				v.add(WarnBadValue, "invalid numbering.headings.format")
			}
		}
		if n.Headings.Enabled && len(n.Headings.Levels) == 0 {
			n.Headings.Levels = []string{"%1.", "%1.%2", "%1.%2.%3"}
		}
	}
	if pm := asMap(v, m["pages"], "numbering.pages"); pm != nil {
		unknownKeys(v, pm, "numbering.pages", "start", "format")
		if s, ok := intField(v, pm, "start", "numbering.pages", 0, 10000); ok {
			n.Pages.Start = s
		}
		if s, ok := stringField(v, pm, "format", "numbering.pages"); ok {
			if numberFormats[s] {
				n.Pages.Format = s
			} else {
				v.add(WarnBadValue, "invalid numbering.pages.format")
			}
		}
	}
	if cm := asMap(v, m["captions"], "numbering.captions"); cm != nil {
		unknownKeys(v, cm, "numbering.captions", "figure", "table", "equation")
		for _, kind := range []string{"figure", "table", "equation"} {
			if s, ok := stringField(v, cm, kind, "numbering.captions"); ok {
				if len([]rune(s)) <= 60 && !strings.ContainsAny(s, "\n\r") {
					if n.Captions == nil {
						n.Captions = map[string]string{}
					}
					n.Captions[kind] = s
				} else {
					v.add(WarnBadValue, "invalid caption pattern")
				}
			}
		}
	}
	return n
}

func parseNotes(v *validation, raw any) Notes {
	n := Notes{FootnoteFormat: "decimal", EndnoteFormat: "lower-roman", Restart: "never"}
	m := asMap(v, raw, "notes")
	if m == nil {
		return n
	}
	unknownKeys(v, m, "notes", "footnoteFormat", "endnoteFormat", "restart")
	for _, f := range []struct {
		key string
		dst *string
	}{{"footnoteFormat", &n.FootnoteFormat}, {"endnoteFormat", &n.EndnoteFormat}} {
		if s, ok := stringField(v, m, f.key, "notes"); ok {
			if numberFormats[s] {
				*f.dst = s
			} else {
				v.add(WarnBadValue, "invalid notes."+f.key)
			}
		}
	}
	if s, ok := stringField(v, m, "restart", "notes", "never", "page", "section"); ok {
		n.Restart = s
	}
	return n
}

func parseComments(v *validation, raw any) map[string]*Note {
	m := asMap(v, raw, "comments")
	if m == nil {
		return nil
	}
	out := map[string]*Note{}
	for _, id := range sortedKeys(m) {
		if !ValidName(id) {
			v.add(WarnBadValue, fmt.Sprintf("invalid comment id %q", id))
			continue
		}
		cm := asMap(v, m[id], "comments."+id)
		if cm == nil {
			continue
		}
		unknownKeys(v, cm, "comments."+id, "author", "date", "text")
		note := &Note{}
		note.Author, _ = stringField(v, cm, "author", "comments."+id)
		note.Date, _ = stringField(v, cm, "date", "comments."+id)
		note.Text, _ = stringField(v, cm, "text", "comments."+id)
		out[id] = note
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseCitationsConfig(v *validation, raw any) *CitationConfig {
	m := asMap(v, raw, "citations")
	if m == nil {
		return nil
	}
	unknownKeys(v, m, "citations", "style", "locale", "autoBibliography", "bibliographyTitle")
	cfg := &CitationConfig{}
	if s, ok := stringField(v, m, "style", "citations", "apa7", "mla9", "chicago17-author-date", "chicago17-notes", "harvard", "ieee", "vancouver"); ok {
		cfg.Style = s
	}
	if s, ok := stringField(v, m, "locale", "citations", "en", "dv", "auto"); ok {
		cfg.Locale = s
	}
	if b, ok := boolField(v, m, "autoBibliography", "citations"); ok {
		cfg.AutoBibliography = b
	}
	if s, ok := stringField(v, m, "bibliographyTitle", "citations"); ok {
		if len([]rune(s)) > 200 || strings.ContainsAny(s, "\n\r") {
			v.add(WarnBadValue, "citations.bibliographyTitle is too long")
		} else {
			cfg.BibliographyTitle = s
		}
	}
	return cfg
}

// ValidateLayout strictly checks an edzet_layout value and returns every
// problem. Tool and UI writes are rejected when it returns any.
func ValidateLayout(raw any) []Warning {
	_, warnings := ParseLayout(stripNulls(NormalizeValue(raw)))
	if v := styleCycles(raw); len(v) > 0 {
		warnings = append(warnings, v...)
	}
	return warnings
}

func stripNulls(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			if val != nil {
				out[k] = stripNulls(val)
			}
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, val := range x {
			out = append(out, stripNulls(val))
		}
		return out
	}
	return v
}

func styleCycles(raw any) []Warning {
	layout, _ := ParseLayout(stripNulls(NormalizeValue(raw)))
	r := &resolver{layout: &layout}
	r.buildStyles()
	return r.warnings
}

// MergePatch applies an RFC 7386 JSON merge patch: maps merge recursively,
// null deletes a key and anything else replaces the target.
func MergePatch(target, patch any) any {
	pm, ok := patch.(map[string]any)
	if !ok {
		return patch
	}
	tm, ok := target.(map[string]any)
	if !ok {
		tm = map[string]any{}
	} else {
		copied := make(map[string]any, len(tm))
		for k, v := range tm {
			copied[k] = v
		}
		tm = copied
	}
	for k, v := range pm {
		if v == nil {
			delete(tm, k)
			continue
		}
		// A named profile is a whole snapshot, even when the previous
		// profile was also custom.
		if profile, ok := v.(map[string]any); k == "profile" && ok {
			if _, replacing := profile["id"]; replacing {
				delete(tm, k)
			}
		}
		tm[k] = MergePatch(tm[k], v)
	}
	return tm
}

// PatchLayout applies a JSON merge patch to stored layout JSON. The patch is
// validated strictly (every problem is returned as an error); keys of the
// current layout that the patch does not touch, including unknown ones, are
// kept as they are.
func PatchLayout(current json.RawMessage, patch json.RawMessage) (json.RawMessage, error) {
	var patchValue any
	if err := json.Unmarshal(patch, &patchValue); err != nil {
		return nil, fmt.Errorf("layout patch is not valid JSON: %w", err)
	}
	if _, ok := patchValue.(map[string]any); !ok {
		return nil, fmt.Errorf("layout patch must be a JSON object")
	}
	var currentValue any = map[string]any{}
	if len(bytes.TrimSpace(current)) > 0 && string(bytes.TrimSpace(current)) != "null" {
		if err := json.Unmarshal(current, &currentValue); err != nil {
			return nil, fmt.Errorf("stored layout is not valid JSON: %w", err)
		}
	}
	if problems := ValidateLayout(patchValue); len(problems) > 0 {
		return nil, Problems(problems)
	}
	merged := MergePatch(currentValue, patchValue)
	if problems := styleCycles(merged); len(problems) > 0 {
		return nil, Problems(problems)
	}
	if m, ok := merged.(map[string]any); ok && len(m) == 0 {
		return nil, nil
	}
	return marshalJSON(merged)
}

// Problems is a list of validation problems reported as one error.
type Problems []Warning

func (p Problems) Error() string {
	parts := make([]string, len(p))
	for i, w := range p {
		parts[i] = w.Error()
	}
	return strings.Join(parts, "; ")
}

func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}
