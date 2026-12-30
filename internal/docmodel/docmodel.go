// Package docmodel is Edzet's rich document model: the edzet_layout
// frontmatter key, the dialect-2 Markdown extensions (attribute lines, spans,
// ::: containers, field tokens, footnotes and math), the style cascade and the
// HTML and CSS every surface renders from. frontend/src/lib/docmodel is the
// TypeScript twin of this package; both read the same assets and are held
// together by the golden cases in testdata.
package docmodel

import (
	"embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:embed assets/schema.json assets/builtin.json assets/document.css assets/temml.min.js assets/paginate.js
var assets embed.FS

// BlockKind names a block node.
type BlockKind string

const (
	KindParagraph   BlockKind = "paragraph"
	KindHeading     BlockKind = "heading"
	KindList        BlockKind = "list"
	KindListItem    BlockKind = "listItem"
	KindQuote       BlockKind = "quote"
	KindCode        BlockKind = "code"
	KindMath        BlockKind = "math"
	KindRule        BlockKind = "rule"
	KindTable       BlockKind = "table"
	KindRow         BlockKind = "row"
	KindCell        BlockKind = "cell"
	KindImage       BlockKind = "image"
	KindSection     BlockKind = "section"
	KindColumns     BlockKind = "columns"
	KindCallout     BlockKind = "callout"
	KindBox         BlockKind = "box"
	KindGrid        BlockKind = "grid"
	KindKeep        BlockKind = "keep"
	KindPageBreak   BlockKind = "pageBreak"
	KindColumnBreak BlockKind = "columnBreak"
	KindTOC         BlockKind = "toc"
	KindListOf       BlockKind = "listOf"
	KindIndex        BlockKind = "index"
	KindBibliography BlockKind = "bibliography"
	KindUnknown      BlockKind = "unknown"
)

// InlineKind names an inline node.
type InlineKind string

const (
	InlineText        InlineKind = "text"
	InlineSpan        InlineKind = "span"
	InlineEmph        InlineKind = "emph"
	InlineStrong      InlineKind = "strong"
	InlineStrike      InlineKind = "strike"
	InlineHighlight   InlineKind = "highlight"
	InlineCode        InlineKind = "code"
	InlineLink        InlineKind = "link"
	InlineImage       InlineKind = "image"
	InlineMath        InlineKind = "math"
	InlineTab         InlineKind = "tab"
	InlineBreak       InlineKind = "break"
	InlineField       InlineKind = "field"
	InlineBlank       InlineKind = "blank"
	InlineCheck       InlineKind = "check"
	InlineSelect      InlineKind = "select"
	InlineFootnoteRef InlineKind = "footnoteRef"
	InlineCitation    InlineKind = "citation"
)

// Props holds validated, canonical property values: strings (lengths as
// "<twips>tw", "<n>%" or "<n>em", colors as "#rrggbb", borders, tab stops),
// booleans, and numbers (float64 or int).
type Props map[string]any

// Document is a parsed body.
type Document struct {
	Layout    Layout               `json:"layout"`
	Blocks    []*Block             `json:"blocks"`
	Footnotes map[string]*Footnote `json:"footnotes,omitempty"`
	Anchors   map[string]Anchor    `json:"anchors,omitempty"`
	Warnings  []Warning            `json:"warnings,omitempty"`
	// Dialect is the body dialect the document was parsed with.
	Dialect int `json:"dialect"`
	// Direction is the explicit document direction (rtl or ltr), if any.
	Direction string `json:"direction,omitempty"`
	// Source is the parsed body. Block offsets index into it.
	Source string `json:"-"`
}

// Block is one block node. Start, End, ContentStart and ContentEnd are byte
// offsets into Document.Source (the TypeScript model uses UTF-16 offsets);
// they are not part of the canonical JSON.
type Block struct {
	Kind     BlockKind `json:"kind"`
	Ref      string    `json:"ref"`
	Lines    [2]int    `json:"lines"`
	ID       string    `json:"id,omitempty"`
	Style    string    `json:"style,omitempty"`
	Attrs    Props     `json:"attrs,omitempty"`
	Level    int       `json:"level,omitempty"`
	Number   string    `json:"number,omitempty"`
	Dir      string    `json:"dir"`
	Inlines  []*Inline `json:"inlines,omitempty"`
	Children []*Block  `json:"children,omitempty"`
	Table    *Table    `json:"table,omitempty"`
	List     *List     `json:"list,omitempty"`
	Image    *Image    `json:"image,omitempty"`
	Cell     *Cell     `json:"cell,omitempty"`
	Literal  string    `json:"literal,omitempty"`
	Name     string    `json:"name,omitempty"`
	Task     string    `json:"task,omitempty"`

	Start        int `json:"-"`
	End          int `json:"-"`
	ContentStart int `json:"-"`
	ContentEnd   int `json:"-"`

	// AttrKind records where the block's attribute list lives in the source:
	// "line" (an attribute line above), "fence" (a container opening line),
	// "heading" (trailing on an ATX heading) or "" (none).
	AttrKind  string     `json:"-"`
	AttrStart int        `json:"-"`
	AttrEnd   int        `json:"-"`
	RawAttrs  []AttrItem `json:"-"`

	text     string   // inline source, parsed after the block pass
	textLine int      // first line of text, for warnings
	segments [][2]int // source ranges of text lines (for Upgrade)
	explicit bool     // dir came from an attribute
}

// Inline is one inline node.
type Inline struct {
	Kind     InlineKind `json:"kind"`
	Text     string     `json:"text,omitempty"`
	Style    string     `json:"style,omitempty"`
	Attrs    Props      `json:"attrs,omitempty"`
	Href     string     `json:"href,omitempty"`
	Field    string     `json:"field,omitempty"`
	Arg      string     `json:"arg,omitempty"`
	Children []*Inline  `json:"children,omitempty"`
}

// Table holds table-level layout. Rows are the block's children.
type Table struct {
	Widths     []string  `json:"widths,omitempty"`
	HeaderRows int       `json:"headerRows"`
	Columns    int       `json:"columns"`
	Caption    []*Inline `json:"caption,omitempty"`
	Form       string    `json:"form,omitempty"` // "gfm", "pipe" (form A) or "blocks" (form B)
}

// Cell is set on cell blocks of tables.
type Cell struct {
	ColSpan int  `json:"colSpan,omitempty"`
	RowSpan int  `json:"rowSpan,omitempty"`
	Covered bool `json:"covered,omitempty"`
	Header  bool `json:"header,omitempty"`
}

// List describes a list block.
type List struct {
	Ordered  bool     `json:"ordered,omitempty"`
	Start    int      `json:"start,omitempty"`
	Formats  []string `json:"formats,omitempty"`
	Markers  []string `json:"markers,omitempty"`
	Bullets  []string `json:"bullets,omitempty"`
	Loose    bool     `json:"loose,omitempty"`
	Continue bool     `json:"continue,omitempty"`
	// Format is the resolved numbering format of this list's level.
	Format string `json:"format,omitempty"`
}

// Image is set on image blocks.
type Image struct {
	Src     string    `json:"src"`
	Alt     string    `json:"alt,omitempty"`
	Title   string    `json:"title,omitempty"`
	Caption []*Inline `json:"caption,omitempty"`
}

// Footnote is a footnote or endnote definition.
type Footnote struct {
	ID      string   `json:"id"`
	Label   string   `json:"label,omitempty"`
	Endnote bool     `json:"endnote,omitempty"`
	Blocks  []*Block `json:"blocks,omitempty"`
	Line    int      `json:"line"`
	order   int
}

// Anchor is a bookmark target: a block, heading, figure or table with an id.
type Anchor struct {
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
	Ref   string `json:"ref"`
}

// Warning is a non-fatal problem found while reading a document.
type Warning struct {
	Code    string `json:"code"`
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

// Warning codes.
const (
	WarnUnknownAttribute  = "unknown_attribute"
	WarnBadValue          = "bad_value"
	WarnUnknownContainer  = "unknown_container"
	WarnUnclosedContainer = "unclosed_container"
	WarnBadMerge          = "bad_merge"
	WarnMissingAnchor     = "missing_anchor"
	WarnMissingNote       = "missing_note"
	WarnMissingFont       = "missing_font"
	WarnMissingMedia      = "missing_media"
	WarnStyleCycle        = "style_cycle"
	WarnDocxFallback      = "docx_fallback"
	WarnDepthLimit        = "depth_limit"
	WarnStrayClose        = "stray_close"
	WarnOrphanAttributes  = "orphan_attributes"
	WarnDuplicateID       = "duplicate_id"
	WarnDuplicateNote     = "duplicate_note"
	WarnUnsafeLink        = "unsafe_link"
	WarnUnsafeImage       = "unsafe_image"
	WarnMathError         = "math_error"
	WarnUnknownStyle      = "unknown_style"
	WarnTooManyAttributes = "too_many_attributes"
	WarnTableLimit        = "table_limit"
	WarnUnknownLayoutKey  = "unknown_layout_key"
	WarnMisplaced         = "misplaced_container"
	WarnUnresolvedMerge   = "unresolved_merge_field"
)

func (w Warning) Error() string {
	if w.Line > 0 {
		return fmt.Sprintf("line %d: %s", w.Line, w.Message)
	}
	return w.Message
}

// ---- assets ----

type propSpec struct {
	Name      string          `json:"name"`
	Groups    []string        `json:"groups"`
	Type      string          `json:"type"`
	Values    []string        `json:"values"`
	TrueValue string          `json:"trueValue"`
	Units     []string        `json:"units"`
	Min       json.RawMessage `json:"min"`
	Max       json.RawMessage `json:"max"`
	CSS       string          `json:"css"`

	minLen, maxLen *Length
	minNum, maxNum *float64
}

type schemaFile struct {
	Version int `json:"version"`
	Limits  struct {
		AttrsPerList int `json:"attrsPerList"`
		Depth        int `json:"depth"`
		InlineDepth  int `json:"inlineDepth"`
		TableColumns int `json:"tableColumns"`
		TableRows    int `json:"tableRows"`
		StyleDepth   int `json:"styleDepth"`
		ListLevels   int `json:"listLevels"`
		Operations   int `json:"operations"`
		StringLength int `json:"stringLength"`
	} `json:"limits"`
	Contexts   map[string][]string `json:"contexts"`
	Properties []*propSpec         `json:"properties"`
	Containers map[string]struct {
		Kind BlockKind `json:"kind"`
		Leaf bool      `json:"leaf"`
	} `json:"containers"`
	CSS struct {
		Inheritable []string `json:"inheritable"`
	} `json:"css"`
}

type builtinFile struct {
	StyleSelectors map[string]string         `json:"styleSelectors"`
	Profiles       map[string]map[string]any `json:"profiles"`
	Styles         map[string]map[string]any `json:"styles"`
	StyleOrder     []string                  `json:"styleOrder"`
	PageSizes      map[string]struct {
		Width  string `json:"width"`
		Height string `json:"height"`
	} `json:"pageSizes"`
	Page struct {
		Size        string            `json:"size"`
		Orientation string            `json:"orientation"`
		Margins     map[string]string `json:"margins"`
		ColumnGap   string            `json:"columnGap"`
	} `json:"page"`
	Defaults    map[string]string          `json:"defaults"`
	Alphabets   map[string][]string        `json:"alphabets"`
	ListFormats []string                   `json:"listFormats"`
	Bullets     []string                   `json:"bullets"`
	Months      map[string][]string        `json:"months"`
	Colors      map[string]string          `json:"colors"`
	Captions    map[string]string          `json:"captions"`
	Callouts    map[string]string          `json:"callouts"`
	Presets     map[string]json.RawMessage `json:"presets"`
}

var (
	loadOnce    sync.Once
	schema      schemaFile
	builtin     builtinFile
	inheritable map[string]bool
	specIndex   map[string]map[string]*propSpec
)

func load() {
	loadOnce.Do(func() {
		must := func(err error) {
			if err != nil {
				panic("docmodel assets: " + err.Error())
			}
		}
		data, err := assets.ReadFile("assets/schema.json")
		must(err)
		must(json.Unmarshal(data, &schema))
		data, err = assets.ReadFile("assets/builtin.json")
		must(err)
		must(json.Unmarshal(data, &builtin))
		for _, spec := range schema.Properties {
			if spec.Type == "length" {
				if len(spec.Min) > 0 {
					var s string
					must(json.Unmarshal(spec.Min, &s))
					l, ok := parseLengthText(s)
					if !ok {
						panic("docmodel assets: bad min " + s)
					}
					spec.minLen = &l
				}
				if len(spec.Max) > 0 {
					var s string
					must(json.Unmarshal(spec.Max, &s))
					l, ok := parseLengthText(s)
					if !ok {
						panic("docmodel assets: bad max " + s)
					}
					spec.maxLen = &l
				}
			} else if spec.Type == "int" || spec.Type == "number" {
				if len(spec.Min) > 0 {
					var n float64
					must(json.Unmarshal(spec.Min, &n))
					spec.minNum = &n
				}
				if len(spec.Max) > 0 {
					var n float64
					must(json.Unmarshal(spec.Max, &n))
					spec.maxNum = &n
				}
			}
		}
		inheritable = map[string]bool{}
		for _, name := range schema.CSS.Inheritable {
			inheritable[name] = true
		}
		specIndex = make(map[string]map[string]*propSpec, len(schema.Contexts))
		for ctx, groups := range schema.Contexts {
			groupSet := make(map[string]bool, len(groups))
			for _, g := range groups {
				groupSet[g] = true
			}
			byName := make(map[string]*propSpec, len(schema.Properties))
			for _, spec := range schema.Properties {
				if _, exists := byName[spec.Name]; exists {
					continue
				}
				for _, g := range spec.Groups {
					if groupSet[g] {
						byName[spec.Name] = spec
						break
					}
				}
			}
			specIndex[ctx] = byName
		}
	})
}

var (
	paginateJSOnce = sync.OnceValue(func() string {
		data, err := assets.ReadFile("assets/paginate.js")
		if err != nil {
			panic(err)
		}
		return string(data)
	})
	documentCSSOnce = sync.OnceValue(func() string {
		data, _ := assets.ReadFile("assets/document.css")
		return string(data)
	})
	schemaJSONOnce = sync.OnceValue(func() []byte {
		data, _ := assets.ReadFile("assets/schema.json")
		return data
	})
	builtinJSONOnce = sync.OnceValue(func() []byte {
		data, _ := assets.ReadFile("assets/builtin.json")
		return data
	})
)

// PaginateJS returns the paginator script (assets/paginate.js). It defines
// window.edzetPaginate(root, config) and is shared by the Go export engines
// and the frontend page preview.
func PaginateJS() string {
	return paginateJSOnce()
}

// DocumentCSS returns the base stylesheet (the ez-base layer).
func DocumentCSS() string {
	return documentCSSOnce()
}

// SchemaJSON returns the shared property registry.
func SchemaJSON() []byte {
	return schemaJSONOnce()
}

// BuiltinJSON returns the shared built-in data (styles, page sizes, alphabets).
func BuiltinJSON() []byte {
	return builtinJSONOnce()
}

// Presets lists the names of the built-in layout presets.
func Presets() []string {
	load()
	return []string{"report", "letter", "letter-dv", "memo", "form", "apa7", "mla9", "chicago17", "ieee", "thesis", "academic-dv"}
}

// Preset returns the edzet_layout JSON of a built-in preset and the document
// direction it implies ("" when none).
func Preset(name string) (json.RawMessage, string, bool) {
	load()
	raw, ok := builtin.Presets[name]
	if !ok {
		return nil, "", false
	}
	var preset struct {
		Direction string          `json:"direction"`
		Layout    json.RawMessage `json:"layout"`
	}
	if err := json.Unmarshal(raw, &preset); err != nil {
		return nil, "", false
	}
	return preset.Layout, preset.Direction, true
}

// BuiltinStyles lists the built-in style names in their display order.
func BuiltinStyles() []string {
	load()
	return append([]string(nil), builtin.StyleOrder...)
}
