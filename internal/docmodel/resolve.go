package docmodel

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"edzet/internal/citations"
)

// FontCoverage tells which scripts an installed family covers.
type FontCoverage struct {
	Thaana bool `json:"thaana"`
	Latin  bool `json:"latin"`
}

// ResolveBase holds what sits below the document in the cascade: the app
// settings fonts and line height, and the installed fonts.
type ResolveBase struct {
	DhivehiFont string                  `json:"dhivehiFont,omitempty"`
	EnglishFont string                  `json:"englishFont,omitempty"`
	LineHeight  float64                 `json:"lineHeight,omitempty"`
	Fonts       map[string]FontCoverage `json:"fonts,omitempty"`
}

// ResolvedStyle is a named style after basedOn inheritance.
type ResolvedStyle struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	BasedOn string `json:"basedOn,omitempty"`
	Next    string `json:"next,omitempty"`
	// Own holds the properties the style itself sets.
	Own Props `json:"own,omitempty"`
	// Chain holds the inherited properties without Normal's.
	Chain Props `json:"chain,omitempty"`
	// Builtin marks a built-in style.
	Builtin bool `json:"builtin,omitempty"`
}

// Resolved is a document with its cascade applied.
type Resolved struct {
	Doc        *Document                 `json:"-"`
	Normal     Props                     `json:"normal"`
	Styles     map[string]*ResolvedStyle `json:"styles"`
	StyleOrder []string                  `json:"styleOrder"`
	// Blocks holds the effective paragraph and run properties per block ref.
	Blocks   map[string]Props `json:"blocks"`
	Warnings []Warning        `json:"warnings,omitempty"`
	base     ResolveBase
}

var (
	builtinStylesOnce sync.Once
	builtinStyleDefs  map[string]*Style
)

func builtinStyles() map[string]*Style {
	load()
	builtinStylesOnce.Do(func() {
		raw := map[string]any{}
		for name, props := range builtin.Styles {
			m := map[string]any{}
			for k, v := range props {
				m[k] = v
			}
			raw[name] = m
		}
		v := &validation{}
		builtinStyleDefs = parseStyles(v, raw)
		if len(v.warnings) > 0 {
			panic("docmodel assets: invalid built-in styles: " + v.warnings[0].Message)
		}
	})
	return builtinStyleDefs
}

type resolver struct {
	layout   *Layout
	base     ResolveBase
	defs     map[string]*Style
	builtin  map[string]bool
	styles   map[string]*ResolvedStyle
	order    []string
	normal   Props
	warnings []Warning
}

func (r *resolver) warn(code, format string, args ...any) {
	r.warnings = append(r.warnings, Warning{Code: code, Message: fmt.Sprintf(format, args...)})
}

func copyProps(p Props) Props {
	out := make(Props, len(p))
	for k, v := range p {
		out[k] = v
	}
	return out
}

func mergeProps(dst Props, src Props) {
	for k, v := range src {
		dst[k] = v
	}
}

// splitFontWithCoverage turns "font" into the dvFont and enFont slots by coverage.
func splitFontWithCoverage(p Props, fonts map[string]FontCoverage) Props {
	f, ok := p["font"].(string)
	if !ok {
		return p
	}
	out := copyProps(p)
	delete(out, "font")
	dv, en := true, true
	for family, cov := range fonts {
		if strings.EqualFold(family, f) {
			if cov.Thaana && !cov.Latin {
				en = false
			} else if cov.Latin && !cov.Thaana {
				dv = false
			}
			break
		}
	}
	if _, has := p["dvFont"]; !has && dv {
		out["dvFont"] = f
	}
	if _, has := p["enFont"]; !has && en {
		out["enFont"] = f
	}
	return out
}

// splitFont turns "font" into the dvFont and enFont slots by coverage.
func (r *resolver) splitFont(p Props) Props {
	return splitFontWithCoverage(p, r.base.Fonts)
}

func (r *resolver) buildStyles() {
	r.defs = map[string]*Style{}
	r.builtin = map[string]bool{}
	for name, style := range builtinStyles() {
		copied := *style
		copied.Props = copyProps(style.Props)
		r.defs[name] = &copied
		r.builtin[name] = true
	}
	names := []string{}
	for name := range r.layout.Styles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		style := r.layout.Styles[name]
		if existing, ok := r.defs[name]; ok {
			merged := *existing
			merged.Props = copyProps(existing.Props)
			mergeProps(merged.Props, style.Props)
			if style.Type != "" {
				merged.Type = style.Type
			}
			if style.BasedOn != "" {
				merged.BasedOn = style.BasedOn
			}
			if style.Next != "" {
				merged.Next = style.Next
			}
			r.defs[name] = &merged
		} else {
			copied := *style
			copied.Props = copyProps(style.Props)
			if copied.BasedOn == "" && copied.Type == "" {
				copied.BasedOn = "Normal"
			}
			r.defs[name] = &copied
		}
	}
	// Normal: built-in → settings → defaults → styles.Normal
	normal := Props{}
	mergeProps(normal, r.splitFont(builtinStyles()["Normal"].Props))
	if f, ok := SafeFontFamily(r.base.DhivehiFont); ok {
		normal["dvFont"] = f
	}
	if f, ok := SafeFontFamily(r.base.EnglishFont); ok {
		normal["enFont"] = f
	}
	if r.base.LineHeight >= 0.5 && r.base.LineHeight <= 5 {
		normal["lineHeight"] = float64(int(r.base.LineHeight*1000+0.5)) / 1000
	}
	for k, v := range r.splitFont(r.layout.Defaults) {
		if k == "tabWidth" || k == "digits" {
			continue
		}
		normal[k] = v
	}
	if style, ok := r.layout.Styles["Normal"]; ok {
		mergeProps(normal, r.splitFont(style.Props))
	}
	r.normal = normal
	r.styles = map[string]*ResolvedStyle{}
	for _, name := range builtin.StyleOrder {
		r.order = append(r.order, name)
	}
	for _, name := range names {
		if !r.builtin[name] {
			r.order = append(r.order, name)
		}
	}
	for _, name := range r.order {
		r.flatten(name)
	}
}

func (r *resolver) flatten(name string) *ResolvedStyle {
	if s, ok := r.styles[name]; ok {
		return s
	}
	def := r.defs[name]
	if def == nil {
		return nil
	}
	result := &ResolvedStyle{Name: name, Type: def.Type, BasedOn: def.BasedOn, Next: def.Next, Own: r.splitFont(def.Props), Builtin: r.builtin[name]}
	if result.Type == "" {
		result.Type = "paragraph"
	}
	chain := Props{}
	if name != "Normal" {
		seen := map[string]bool{name: true}
		var parents []*Style
		parent := def.BasedOn
		for depth := 0; parent != "" && parent != "Normal"; depth++ {
			if seen[parent] {
				r.warn(WarnStyleCycle, "style %s has a basedOn cycle through %s", name, parent)
				break
			}
			if depth >= schema.Limits.StyleDepth {
				r.warn(WarnStyleCycle, "style %s inherits more than %d levels deep", name, schema.Limits.StyleDepth)
				break
			}
			pd := r.defs[parent]
			if pd == nil {
				r.warn(WarnUnknownStyle, "style %s is based on unknown style %s", name, parent)
				break
			}
			seen[parent] = true
			parents = append(parents, pd)
			parent = pd.BasedOn
		}
		for k := len(parents) - 1; k >= 0; k-- {
			mergeProps(chain, r.splitFont(parents[k].Props))
		}
		mergeProps(chain, result.Own)
	}
	result.Chain = nonEmpty(chain)
	result.Own = nonEmpty(result.Own)
	r.styles[name] = result
	return result
}

// Resolve applies the style cascade to a parsed document.
func Resolve(d *Document, base ResolveBase) *Resolved {
	load()
	layout := d.Layout
	if layout.automaticProfile {
		layout = applyProfile(&validation{}, layout, layout.Profile, base)
	}
	r := &resolver{layout: &layout, base: base}
	r.buildStyles()
	res := &Resolved{Doc: d, Normal: r.normal, Styles: r.styles, StyleOrder: r.order, Blocks: map[string]Props{}, base: base}
	var walk func(blocks []*Block, inherited Props, table Props)
	walk = func(blocks []*Block, inherited Props, table Props) {
		for _, b := range blocks {
			props := copyProps(r.normal)
			name := b.Style
			if name == "" {
				name = defaultStyle(b)
			}
			var styleProps Props
			if name != "" {
				if s := r.styles[name]; s != nil {
					styleProps = s.Chain
				} else if b.Kind == KindBibliography && citations.ValidStyle(citations.StyleID(name)) {
					if s := r.styles["Bibliography"]; s != nil {
						styleProps = s.Chain
					}
				} else if b.Style != "" {
					r.warn(WarnUnknownStyle, "style %s is not defined (line %d)", b.Style, b.Lines[0])
				}
			}
			mergeProps(props, styleProps)
			mergeProps(props, inherited)
			if b.Kind == KindCell && table != nil {
				mergeProps(props, pickInheritable(table))
			}
			own := r.splitFont(b.Attrs)
			mergeProps(props, own)
			if b.Ref != "" {
				res.Blocks[b.Ref] = props
			}
			next := copyProps(inherited)
			if isContainer(b.Kind) {
				mergeProps(next, pickInheritable(styleProps))
			}
			mergeProps(next, pickInheritable(own))
			childTable := table
			if b.Kind == KindTable {
				childTable = copyProps(styleProps)
				mergeProps(childTable, own)
			}
			walk(b.Children, next, childTable)
		}
	}
	walk(d.Blocks, Props{}, nil)
	for _, id := range noteIDs(d) {
		walk(d.Footnotes[id].Blocks, Props{}, nil)
	}
	res.Warnings = r.warnings
	return res
}

func noteIDs(d *Document) []string {
	ids := make([]string, 0, len(d.Footnotes))
	for id := range d.Footnotes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return d.Footnotes[ids[i]].order < d.Footnotes[ids[j]].order })
	return ids
}

func isContainer(k BlockKind) bool {
	switch k {
	case KindSection, KindColumns, KindCallout, KindBox, KindGrid, KindKeep, KindTable, KindRow, KindCell, KindQuote, KindList, KindListItem, KindUnknown:
		return true
	}
	return false
}

func pickInheritable(p Props) Props {
	out := Props{}
	for k, v := range p {
		if inheritable[k] {
			out[k] = v
		}
	}
	return out
}

var headingStyleNames = [...]string{"", "Heading1", "Heading2", "Heading3", "Heading4", "Heading5", "Heading6"}

func defaultStyle(b *Block) string {
	switch b.Kind {
	case KindHeading:
		if b.Level >= 1 && b.Level <= 6 {
			return headingStyleNames[b.Level]
		}
	case KindCode:
		return "Code"
	case KindQuote:
		return "Quote"
	case KindListItem:
		return "ListParagraph"
	case KindCell:
		if b.Cell != nil && b.Cell.Header {
			return "TableHeader"
		}
		return "TableText"
	}
	return ""
}

// Block returns the effective properties of a block.
func (r *Resolved) Block(b *Block) Props {
	if p, ok := r.Blocks[b.Ref]; ok {
		return p
	}
	return r.Normal
}

// Run returns the effective run properties of an inline, given the path of
// inline ancestors from the block down to (and including) the inline.
func (r *Resolved) Run(b *Block, path []*Inline) Props {
	load()
	spanSpecs := specIndex["span"]
	blockProps := r.Block(b)
	out := make(Props, len(blockProps))
	for k, v := range blockProps {
		if spanSpecs[k] != nil {
			out[k] = v
		}
	}
	for _, node := range path {
		switch node.Kind {
		case InlineEmph:
			out["italic"] = true
		case InlineStrong:
			out["bold"] = true
		case InlineStrike:
			out["strike"] = "single"
		case InlineSpan:
			if node.Style != "" {
				if s := r.Styles[node.Style]; s != nil {
					for k, v := range s.Chain {
						if spanSpecs[k] != nil {
							out[k] = v
						}
					}
				}
			}
			if len(node.Attrs) > 0 {
				mergeProps(out, splitFontWithCoverage(node.Attrs, r.base.Fonts))
			}
		}
	}
	return out
}
