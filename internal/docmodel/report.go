package docmodel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// OutlineEntry is one heading of a document outline.
type OutlineEntry struct {
	Level  int    `json:"level"`
	Number string `json:"number,omitempty"`
	Text   string `json:"text"`
	ID     string `json:"id,omitempty"`
	Ref    string `json:"ref"`
}

// Suggestion is advice about a document, such as defining a named style.
type Suggestion struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Refs    []string `json:"refs,omitempty"`
}

// DocumentReport is what edzet_get_document_report returns.
type DocumentReport struct {
	Dialect      int            `json:"dialect"`
	Warnings     []Warning      `json:"warnings"`
	MissingFonts []string       `json:"missingFonts"`
	Suggestions  []Suggestion   `json:"suggestions"`
	Outline      []OutlineEntry `json:"outline"`
	Blocks       int            `json:"blocks"`
}

// Report collects warnings, missing fonts, outline and style advice. fonts
// lists the installed families; nil skips the font check.
func Report(d *Document, base ResolveBase, fonts map[string]FontCoverage) DocumentReport {
	res := Resolve(d, base)
	_, htmlWarnings := HTML(res, HTMLOptions{NoMath: false})
	report := DocumentReport{Dialect: d.Dialect, Warnings: append(append(append([]Warning{}, d.Warnings...), res.Warnings...), htmlWarnings...),
		MissingFonts: []string{}, Suggestions: []Suggestion{}, Outline: []OutlineEntry{}}
	used := map[string]bool{}
	note := func(p Props) {
		for _, k := range []string{"font", "dvFont", "enFont"} {
			if f, ok := p[k].(string); ok && f != "" {
				used[f] = true
			}
		}
	}
	note(res.Normal)
	for _, name := range res.StyleOrder {
		if s := res.Styles[name]; s != nil && !s.Builtin {
			note(s.Own)
		}
	}
	for name, s := range d.Layout.Styles {
		_ = name
		note(s.Props)
	}
	repeated := map[string][]string{}
	eachBlock(d.Blocks, func(b *Block) {
		report.Blocks++
		note(b.Attrs)
		if b.Kind == KindHeading {
			report.Outline = append(report.Outline, OutlineEntry{Level: b.Level, Number: b.Number, Text: PlainText(stripNotes(b.Inlines)), ID: b.ID, Ref: b.Ref})
		}
		if b.Style == "" && len(b.Attrs) >= 2 && (b.Kind == KindParagraph || b.Kind == KindHeading) {
			key := directKey(b.Attrs)
			if key != "" {
				repeated[key] = append(repeated[key], b.Ref)
			}
		}
	})
	eachInlines(d.Blocks, func(in []*Inline) {
		var walk func([]*Inline)
		walk = func(nodes []*Inline) {
			for _, n := range nodes {
				note(n.Attrs)
				walk(n.Children)
			}
		}
		walk(in)
	})
	if fonts != nil {
		for f := range used {
			found := false
			for family := range fonts {
				if strings.EqualFold(family, f) {
					found = true
					break
				}
			}
			if !found {
				report.MissingFonts = append(report.MissingFonts, f)
			}
		}
		sort.Strings(report.MissingFonts)
		for _, f := range report.MissingFonts {
			report.Warnings = append(report.Warnings, Warning{Code: WarnMissingFont, Message: fmt.Sprintf("font %q is not installed; a fallback is used", f)})
		}
	}
	keys := make([]string, 0, len(repeated))
	for k := range repeated {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if refs := repeated[k]; len(refs) >= 3 {
			report.Suggestions = append(report.Suggestions, Suggestion{Code: "define_style",
				Message: fmt.Sprintf("%d blocks repeat the same direct formatting %s; define a named style in the layout and apply it with .Name", len(refs), k), Refs: refs})
		}
	}
	return report
}

func directKey(p Props) string {
	keep := Props{}
	for k, v := range p {
		switch k {
		case "dir", "tabs", "lang":
			continue
		}
		keep[k] = v
	}
	if len(keep) < 2 {
		return ""
	}
	data, _ := marshalJSON(keep)
	return string(data)
}

// CanonicalJSON renders a value as canonical JSON: sorted keys, two-space
// indentation, HTML characters unescaped, and empty values (null, "", false,
// 0, [] and {}) omitted. Go and TypeScript produce the same text.
func CanonicalJSON(v any) ([]byte, error) {
	data, err := marshalJSON(v)
	if err != nil {
		return nil, err
	}
	var generic any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&generic); err != nil {
		return nil, err
	}
	generic = pruneEmpty(generic)
	if generic == nil {
		generic = map[string]any{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(generic); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func pruneEmpty(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		if x == "" {
			return nil
		}
	case bool:
		if !x {
			return nil
		}
	case json.Number:
		if f, err := x.Float64(); err == nil && f == 0 {
			return nil
		}
	case []any:
		var out []any
		for _, item := range x {
			p := pruneEmpty(item)
			if p == nil {
				p = map[string]any{}
			}
			out = append(out, p)
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, item := range x {
			if p := pruneEmpty(item); p != nil {
				out[k] = p
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	return v
}

func sortStrings(s []string) { sort.Strings(s) }
