package docmodel

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// AttrItem is one item of an attribute list: "#id" (Key "id"), ".Name"
// (Key "style") or key=value.
type AttrItem struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Quoted bool   `json:"quoted,omitempty"`
}

func isNameRune(r rune) bool {
	return r == '_' || r == '-' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isKeyByte(c byte, first bool) bool {
	if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
		return true
	}
	return !first && (c >= '0' && c <= '9' || c == '-' || c == '_')
}

// attrListEnd returns the index just past the "}" that closes the attribute
// list starting at s[i] == '{', or -1. It honours quoted values.
func attrListEnd(s string, i int) int {
	if i >= len(s) || s[i] != '{' {
		return -1
	}
	quoted := false
	for j := i + 1; j < len(s); j++ {
		c := s[j]
		switch {
		case c == '\n':
			return -1
		case quoted && c == '\\':
			j++
		case c == '"':
			quoted = !quoted
		case !quoted && c == '{':
			return -1
		case !quoted && c == '}':
			return j + 1
		}
	}
	return -1
}

// ParseAttrList parses a complete attribute list such as
// `{#intro .Lead align=center font="MV Faseyha"}`. A bare word without "="
// is not an item, so `{page}` and `{TODO}` are never attribute lists.
func ParseAttrList(s string) ([]AttrItem, bool) {
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil, false
	}
	body := s[1 : len(s)-1]
	var items []AttrItem
	i := 0
	for {
		for i < len(body) && (body[i] == ' ' || body[i] == '\t') {
			i++
		}
		if i >= len(body) {
			break
		}
		start := i
		switch body[i] {
		case '#', '.':
			j := i + 1
			for j < len(body) {
				r, size := utf8.DecodeRuneInString(body[j:])
				if !isNameRune(r) {
					break
				}
				j += size
			}
			name := body[i+1 : j]
			if name == "" || utf8.RuneCountInString(name) > 64 {
				return nil, false
			}
			key := "id"
			if body[i] == '.' {
				key = "style"
			}
			items = append(items, AttrItem{Key: key, Value: name})
			i = j
		default:
			if !isKeyByte(body[i], true) {
				return nil, false
			}
			j := i + 1
			for j < len(body) && isKeyByte(body[j], false) {
				j++
			}
			if j >= len(body) || body[j] != '=' || j-i > 32 {
				return nil, false
			}
			key := body[i:j]
			j++
			if j < len(body) && body[j] == '"' {
				var value strings.Builder
				k := j + 1
				closed := false
				for k < len(body) {
					c := body[k]
					if c == '\\' && k+1 < len(body) {
						value.WriteByte(body[k+1])
						k += 2
						continue
					}
					if c == '"' {
						closed = true
						k++
						break
					}
					value.WriteByte(c)
					k++
				}
				if !closed {
					return nil, false
				}
				items = append(items, AttrItem{Key: key, Value: value.String(), Quoted: true})
				i = k
			} else {
				k := j
				for k < len(body) && body[k] != ' ' && body[k] != '\t' && body[k] != '"' && body[k] != '{' && body[k] != '}' {
					k++
				}
				if k == j {
					return nil, false
				}
				items = append(items, AttrItem{Key: key, Value: body[j:k]})
				i = k
			}
		}
		if i == start {
			return nil, false
		}
		if i < len(body) && body[i] != ' ' && body[i] != '\t' {
			return nil, false
		}
	}
	if len(items) == 0 {
		return nil, false
	}
	return items, true
}

// FormatAttrList writes items back as an attribute list.
func FormatAttrList(items []AttrItem) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		switch {
		case item.Key == "id" && ValidName(item.Value):
			parts = append(parts, "#"+item.Value)
		case item.Key == "style" && ValidName(item.Value):
			parts = append(parts, "."+item.Value)
		default:
			parts = append(parts, item.Key+"="+formatAttrValue(item.Value, item.Quoted))
		}
	}
	return "{" + strings.Join(parts, " ") + "}"
}

func formatAttrValue(value string, quoted bool) string {
	bare := value != "" && !strings.ContainsAny(value, " \t\"{}\\")
	if bare && !quoted {
		return value
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

func findSpec(context, name string) *propSpec {
	load()
	groups := schema.Contexts[context]
	for _, spec := range schema.Properties {
		if spec.Name != name {
			continue
		}
		for _, g := range spec.Groups {
			for _, want := range groups {
				if g == want {
					return spec
				}
			}
		}
	}
	return nil
}

// validation collects warnings; strict callers reject any of them.
type validation struct {
	warnings []Warning
	line     int
}

func (v *validation) add(code, message string) {
	v.warnings = append(v.warnings, Warning{Code: code, Line: v.line, Message: message})
}

// validateItems checks attribute items for a context and returns the id,
// style and canonical properties.
func (v *validation) validateItems(items []AttrItem, context string) (id, style string, props Props) {
	load()
	props = Props{}
	limit := schema.Limits.AttrsPerList
	if len(items) > limit {
		v.add(WarnTooManyAttributes, fmt.Sprintf("attribute list has %d items; only the first %d are used", len(items), limit))
		items = items[:limit]
	}
	for _, item := range items {
		spec := findSpec(context, item.Key)
		if spec == nil {
			v.add(WarnUnknownAttribute, fmt.Sprintf("unknown attribute %q here", item.Key))
			continue
		}
		value, problem := canonicalValue(spec, item.Value)
		if problem != nil {
			v.add(WarnBadValue, problem.message)
			if !problem.clamped {
				continue
			}
		}
		switch item.Key {
		case "id":
			id = value.(string)
		case "style":
			style = value.(string)
		default:
			props[item.Key] = value
		}
	}
	return id, style, props
}

// validateProps checks a map of values (YAML or JSON) for a context.
func (v *validation) validateProps(values map[string]any, context string, path string) Props {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	props := Props{}
	for _, key := range keys {
		raw := values[key]
		if raw == nil {
			continue
		}
		if key == "font" {
			if m, ok := raw.(map[string]any); ok {
				for _, slot := range []struct{ yaml, prop string }{{"dhivehi", "dvFont"}, {"english", "enFont"}} {
					if f, ok := m[slot.yaml]; ok && f != nil {
						text, _ := valueText(f)
						if family, ok := SafeFontFamily(text); ok {
							props[slot.prop] = family
						} else {
							v.add(WarnBadValue, fmt.Sprintf("invalid font %q at %s.font.%s", text, path, slot.yaml))
						}
					}
				}
				for k := range m {
					if k != "dhivehi" && k != "english" {
						v.add(WarnUnknownLayoutKey, fmt.Sprintf("unknown key %s.font.%s", path, k))
					}
				}
				continue
			}
		}
		name := key
		switch key {
		case "dhivehiSize":
			name = "dvSize"
		case "dhivehiLineHeight":
			name = "dvLineHeight"
		case "dhivehiFont":
			name = "dvFont"
		case "englishFont":
			name = "enFont"
		}
		spec := findSpec(context, name)
		if spec == nil || name == "id" || name == "style" {
			v.add(WarnUnknownLayoutKey, fmt.Sprintf("unknown key %s.%s", path, key))
			continue
		}
		if _, isMap := raw.(map[string]any); isMap {
			v.add(WarnBadValue, fmt.Sprintf("invalid value for %s.%s", path, key))
			continue
		}
		if _, isList := raw.([]any); isList {
			v.add(WarnBadValue, fmt.Sprintf("invalid value for %s.%s", path, key))
			continue
		}
		value, problem := canonicalValue(spec, raw)
		if problem != nil {
			v.add(WarnBadValue, path+": "+problem.message)
			if !problem.clamped {
				continue
			}
		}
		props[name] = value
	}
	return props
}

// itemsFromProps converts canonical-or-source values into attribute items,
// used when tools set attributes.
func itemValue(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), false
	case float64, int, int64:
		text, _ := valueText(x)
		return text, false
	}
	return "", false
}
