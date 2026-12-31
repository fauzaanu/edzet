package docmodel

import (
	"strconv"
	"strings"
	"sync"
)

var (
	cssPropertyOrderOnce sync.Once
	cssPropertyOrder     []string
)

func propertyOrder() []string {
	cssPropertyOrderOnce.Do(func() {
		load()
		seen := map[string]bool{}
		var order []string
		for _, spec := range schema.Properties {
			if !seen[spec.Name] {
				seen[spec.Name] = true
				order = append(order, spec.Name)
			}
		}
		cssPropertyOrder = order
	})
	return cssPropertyOrder
}

func quoteFont(f string) string { return `"` + f + `"` }

// FontStack returns the CSS font-family list: English first, then Dhivehi,
// then a generic family. With dhivehiFirst the Dhivehi family leads.
func FontStack(en, dv string, dhivehiFirst bool) string {
	var parts []string
	add := func(f string) {
		if f == "" {
			return
		}
		if safe, ok := SafeFontFamily(f); ok {
			for _, p := range parts {
				if p == quoteFont(safe) {
					return
				}
			}
			parts = append(parts, quoteFont(safe))
		}
	}
	if dhivehiFirst {
		add(dv)
		add(en)
	} else {
		add(en)
		add(dv)
	}
	parts = append(parts, "serif")
	return strings.Join(parts, ", ")
}

func cssLength(v any) string {
	if l, ok := CanonicalLength(v); ok {
		return l.CSS()
	}
	return ""
}

func cssBorder(v any) string {
	if b, ok := ParseBorder(v); ok {
		return b.CSS()
	}
	return ""
}

func cssNumber(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	}
	return ""
}

var decorationStyles = map[string]string{"single": "solid", "double": "double", "dotted": "dotted", "dashed": "dashed", "wave": "wavy", "thick": "solid"}

// declarations turns properties into CSS declarations in schema order.
// Font families are handled by the caller (they need both slots).
func declarations(p Props) []string {
	var out []string
	add := func(name, value string) {
		if value != "" {
			out = append(out, name+":"+value)
		}
	}
	decorated := false
	for _, key := range propertyOrder() {
		v, ok := p[key]
		if !ok {
			continue
		}
		switch key {
		case "size":
			add("font-size", cssLength(v))
		case "weight":
			add("font-weight", cssNumber(v))
		case "bold":
			if v == true {
				add("font-weight", "700")
			} else {
				add("font-weight", "400")
			}
		case "italic":
			if v == true {
				add("font-style", "italic")
			} else {
				add("font-style", "normal")
			}
		case "color":
			add("color", v.(string))
		case "bg", "highlight":
			add("background-color", v.(string))
		case "u", "strike":
			if decorated {
				continue
			}
			decorated = true
			var lines []string
			style := ""
			if u, ok := p["u"]; ok && u != false {
				lines = append(lines, "underline")
				style = decorationStyles[u.(string)]
			}
			if s, ok := p["strike"]; ok && s != false {
				lines = append(lines, "line-through")
				if s == "double" && style == "" {
					style = "double"
				}
			}
			if len(lines) == 0 {
				add("text-decoration-line", "none")
			} else {
				add("text-decoration-line", strings.Join(lines, " "))
				if style != "" && style != "solid" {
					add("text-decoration-style", style)
				}
				if p["u"] == "thick" {
					add("text-decoration-thickness", "2px")
				}
			}
		case "uColor":
			add("text-decoration-color", v.(string))
		case "sup":
			if v == true {
				add("vertical-align", "super")
				add("font-size", "smaller")
			}
		case "sub":
			if v == true {
				add("vertical-align", "sub")
				add("font-size", "smaller")
			}
		case "smallCaps":
			if v == true {
				add("font-variant-caps", "small-caps")
			} else {
				add("font-variant-caps", "normal")
			}
		case "caps":
			if v == true {
				add("text-transform", "uppercase")
			} else {
				add("text-transform", "none")
			}
		case "tracking":
			add("letter-spacing", cssLength(v))
		case "hidden":
			if v == true {
				add("display", "none")
			}
		case "align":
			add("text-align", v.(string))
		case "indent":
			add("margin-inline-start", cssLength(v))
		case "indentEnd":
			add("margin-inline-end", cssLength(v))
		case "firstLine":
			if _, hanging := p["hanging"]; !hanging {
				add("text-indent", cssLength(v))
			}
		case "hanging":
			l := cssLength(v)
			if l != "" {
				add("padding-inline-start", l)
				add("text-indent", "-"+l)
			}
		case "lineHeight":
			add("line-height", cssNumber(v))
		case "spaceBefore":
			add("margin-block-start", cssLength(v))
		case "spaceAfter":
			add("margin-block-end", cssLength(v))
		case "keepNext":
			if v == true {
				add("break-after", "avoid")
			}
		case "keepTogether":
			if v == true {
				add("break-inside", "avoid")
			}
		case "pageBreakBefore":
			if v == true {
				add("break-before", "page")
			}
		case "widows":
			add("widows", cssNumber(v))
			add("orphans", cssNumber(v))
		case "border":
			add("border", cssBorder(v))
		case "borderTop":
			add("border-block-start", cssBorder(v))
		case "borderBottom":
			add("border-block-end", cssBorder(v))
		case "borderStart":
			add("border-inline-start", cssBorder(v))
		case "borderEnd":
			add("border-inline-end", cssBorder(v))
		case "padding":
			add("padding", cssLength(v))
		}
	}
	return out
}

func fontDeclarations(p Props, full Props) []string {
	_, hasEn := p["enFont"]
	_, hasDv := p["dvFont"]
	if !hasEn && !hasDv {
		return nil
	}
	en, _ := full["enFont"].(string)
	dv, _ := full["dvFont"].(string)
	return []string{"font-family:" + FontStack(en, dv, false)}
}

func thaanaDeclarations(p Props, full Props) []string {
	var out []string
	_, hasEn := p["enFont"]
	_, hasDv := p["dvFont"]
	if hasEn || hasDv {
		en, _ := full["enFont"].(string)
		dv, _ := full["dvFont"].(string)
		out = append(out, "font-family:"+FontStack(en, dv, true))
	}
	if v, ok := p["dvSize"]; ok {
		if ratio := dvRatio(v, full["size"]); ratio != "" {
			out = append(out, "font-size:"+ratio)
		}
	}
	if v, ok := p["dvLineHeight"]; ok {
		out = append(out, "line-height:"+cssNumber(v))
	}
	return out
}

// dvRatio expresses the Dhivehi size relative to the Latin size, so Thaana
// runs scale with the surrounding text.
func dvRatio(dv, size any) string {
	d, ok := CanonicalLength(dv)
	if !ok || d.Unit != "tw" {
		return ""
	}
	s, ok := CanonicalLength(size)
	if !ok || s.Unit != "tw" || s.V <= 0 {
		return d.CSS()
	}
	return formatMilli(roundDiv(d.V*1000, s.V)) + "em"
}

// StyleAttr builds a style attribute value from direct formatting.
func StyleAttr(p Props) string {
	decls := append(fontDeclarations(p, p), declarations(p)...)
	return strings.Join(decls, ";")
}

// CSS returns the ez-layout layer: page variables, document defaults and one
// rule per named style (.ez-style-<Name>).
func CSS(r *Resolved) string {
	var out strings.Builder
	out.WriteString("@layer ez-layout {\n")
	page := r.Doc.Layout.Page
	vars := []string{
		"--ez-page-width:" + formatTwipsPt(page.Width) + "pt",
		"--ez-page-height:" + formatTwipsPt(page.Height) + "pt",
		"--ez-margin-top:" + formatTwipsPt(page.Margins.Top) + "pt",
		"--ez-margin-bottom:" + formatTwipsPt(page.Margins.Bottom) + "pt",
		"--ez-margin-start:" + formatTwipsPt(page.Margins.Start) + "pt",
		"--ez-margin-end:" + formatTwipsPt(page.Margins.End) + "pt",
	}
	tab := 720
	if l, ok := CanonicalLength(r.Doc.Layout.Defaults["tabWidth"]); ok && l.Unit == "tw" {
		tab = l.V
	} else if l, ok := parseLengthText(builtin.Defaults["tabWidth"]); ok {
		tab = l.V
	}
	vars = append(vars, "--ez-tab-width:"+formatTwipsPt(tab)+"pt")
	if page.Background != "" {
		vars = append(vars, "--ez-page-background:"+page.Background)
	}
	normal := r.Normal
	inherited, block := Props{}, Props{}
	for k, v := range normal {
		if inheritable[k] {
			inherited[k] = v
		} else {
			block[k] = v
		}
	}
	decls := append(vars, fontDeclarations(normal, normal)...)
	decls = append(decls, declarations(inherited)...)
	out.WriteString(".ez-doc{" + strings.Join(decls, ";") + "}\n")
	if d := declarations(block); len(d) > 0 {
		// Paragraph spacing of Normal applies to blocks, never to the page
		// container; :where keeps it weaker than every named style.
		out.WriteString(":where(.ez-doc) :is(.ez-p,.ez-h,.ez-li){" + strings.Join(d, ";") + "}\n")
	}
	if th := thaanaDeclarations(normal, normal); len(th) > 0 {
		out.WriteString(".ez-doc .ez-th{" + strings.Join(th, ";") + "}\n")
	}
	for _, name := range r.StyleOrder {
		s := r.Styles[name]
		if s == nil || name == "Normal" || len(s.Chain) == 0 {
			continue
		}
		full := copyProps(normal)
		mergeProps(full, s.Chain)
		class := ".ez-style-" + name
		// A semantic element uses its default style only when it has no
		// explicit named style. Keep the original HTML and plugin hooks.
		selector := builtin.StyleSelectors[name]
		if selector != "" && (r.Doc.Layout.Styles[name] != nil || (name == "TableHeader" && r.Doc.Layout.Styles["TableText"] != nil)) {
			class = ":is(" + class + "," + selector + `:where(:not([class*="ez-style-"])))`
			if name == "Code" {
				out.WriteString(".ez-code > code{font-family:inherit}\n")
			}
		}
		d := append(fontDeclarations(s.Chain, full), declarations(s.Chain)...)
		if len(d) > 0 {
			out.WriteString(class + "{" + strings.Join(d, ";") + "}\n")
		}
		if th := thaanaDeclarations(s.Chain, full); len(th) > 0 {
			out.WriteString(class + " .ez-th{" + strings.Join(th, ";") + "}\n")
		}
	}
	out.WriteString("}\n")
	return out.String()
}
