package docmodel

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MergeFieldInfo describes a dynamic merge field token ({{name | ...}})
// discovered in a document.
type MergeFieldInfo struct {
	Name      string   `json:"name"`
	Format    string   `json:"format,omitempty"`
	Dir       string   `json:"dir,omitempty"`
	Default   string   `json:"default,omitempty"`
	Sample    string   `json:"sample,omitempty"`
	Count     int      `json:"count"`
	Locations []string `json:"locations"`
}

const maxMergeNameRunes = 100

var (
	mergeCurrencyPat = regexp.MustCompile(`^currency:([A-Za-z]{1,6})$`)
	mergeNumberPat   = regexp.MustCompile(`^number(?::([0-6]))?$`)
	mergePercentPat  = regexp.MustCompile(`^percent(?::([0-6]))?$`)
	mergeDecimalPat  = regexp.MustCompile(`^[+-]?(?:(?:\d+(?:,\d{3})*|\d+)(?:\.\d*)?|\.\d+)$`)
	mergeQuoteEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
)

// ValidMergeFieldName reports whether name is a valid trimmed merge field name:
// 1..100 Unicode runes, containing none of {, }, |, \n, \r.
func ValidMergeFieldName(name string) bool {
	if name == "" || strings.TrimSpace(name) != name {
		return false
	}
	if strings.ContainsAny(name, "{}|\n\r") {
		return false
	}
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= maxMergeNameRunes
}

// mergeTokenEnd returns the index just past the "}}" that closes a merge token
// starting at s[i:i+2] == "{{", or -1 if unclosed or structurally invalid.
// Quoted strings ("...") may contain escaped \" and \\ as well as |, {, }.
func mergeTokenEnd(s string, i int) int {
	if i+3 >= len(s) || s[i] != '{' || s[i+1] != '{' {
		return -1
	}
	quoted := false
	for j := i + 2; j < len(s); {
		c := s[j]
		if c == '\n' || c == '\r' {
			return -1
		}
		if quoted {
			if c == '\\' {
				if j+1 >= len(s) || s[j+1] == '\n' || s[j+1] == '\r' {
					return -1
				}
				j += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			j++
			continue
		}
		switch c {
		case '"':
			quoted = true
			j++
		case '{':
			return -1
		case '}':
			if j+1 < len(s) && s[j+1] == '}' {
				return j + 2
			}
			return -1
		default:
			j++
		}
	}
	return -1
}

// splitMergeParts splits the interior of {{ ... }} on unquoted '|'.
func splitMergeParts(inner string) []string {
	var parts []string
	start := 0
	quoted := false
	for i := 0; i < len(inner); {
		c := inner[i]
		if quoted {
			if c == '\\' && i+1 < len(inner) {
				i += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			i++
			continue
		}
		if c == '"' {
			quoted = true
			i++
			continue
		}
		if c == '|' {
			parts = append(parts, inner[start:i])
			start = i + 1
		}
		i++
	}
	parts = append(parts, inner[start:])
	return parts
}

func parseMergeQuoted(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	var out strings.Builder
	for i := 1; i < len(s)-1; {
		c := s[i]
		if c == '\\' {
			if i+1 >= len(s)-1 {
				return "", false
			}
			next := s[i+1]
			if next == '"' || next == '\\' {
				out.WriteByte(next)
			} else {
				out.WriteByte('\\')
				out.WriteByte(next)
			}
			i += 2
			continue
		}
		if c == '"' {
			return "", false
		}
		out.WriteByte(c)
		i++
	}
	return out.String(), true
}

func parseMergeTextValue(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	if raw[0] == '"' {
		val, ok := parseMergeQuoted(raw)
		if !ok || strings.ContainsAny(val, "\n\r") {
			return "", false
		}
		load()
		if utf8.RuneCountInString(val) > schema.Limits.StringLength {
			return "", false
		}
		return val, true
	}
	if strings.ContainsAny(raw, " \t\"\\\n\r") {
		return "", false
	}
	load()
	if utf8.RuneCountInString(raw) > schema.Limits.StringLength {
		return "", false
	}
	return raw, true
}

func parseMergeFormat(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}
	lower := strings.ToLower(s)
	switch lower {
	case "date:iso", "date:long", "date:dv":
		return lower, true
	}
	if m := mergeCurrencyPat.FindStringSubmatch(lower); m != nil {
		return "currency:" + strings.ToUpper(m[1]), true
	}
	if m := mergeNumberPat.FindStringSubmatch(lower); m != nil {
		if m[1] != "" {
			return "number:" + m[1], true
		}
		return "number", true
	}
	if m := mergePercentPat.FindStringSubmatch(lower); m != nil {
		if m[1] != "" {
			return "percent:" + m[1], true
		}
		return "percent", true
	}
	return "", false
}

// parseMergeToken parses a {{name}} or {{name | mod1 | ...}} token starting at s[i].
// Returns (nil, 0, nil) when s[i:] is not a structurally valid merge token.
func parseMergeToken(s string, i, line int) (*Inline, int, []Warning) {
	end := mergeTokenEnd(s, i)
	if end < 0 {
		return nil, 0, nil
	}
	inner := s[i+2 : end-2]
	parts := splitMergeParts(inner)
	name := strings.TrimSpace(parts[0])
	if !ValidMergeFieldName(name) {
		return nil, 0, nil
	}
	props := Props{}
	var warnings []Warning
	warn := func(msg string) {
		warnings = append(warnings, Warning{Code: WarnBadValue, Line: line, Message: msg})
	}
	for _, rawMod := range parts[1:] {
		mod := strings.TrimSpace(rawMod)
		if mod == "" {
			warn("empty merge modifier in {{" + name + "}}")
			continue
		}
		eq := indexUnquotedByte(mod, '=')
		if eq < 0 {
			if canon, ok := parseMergeFormat(mod); ok {
				props["format"] = canon
			} else {
				warn(fmt.Sprintf("unknown merge modifier %q in {{%s}}", mod, name))
			}
			continue
		}
		key := strings.ToLower(strings.TrimSpace(mod[:eq]))
		val := strings.TrimSpace(mod[eq+1:])
		switch key {
		case "format":
			if val != "" && val[0] == '"' {
				if uq, ok := parseMergeQuoted(val); ok {
					val = uq
				} else {
					warn(fmt.Sprintf("invalid merge format %q in {{%s}}", val, name))
					continue
				}
			}
			if canon, ok := parseMergeFormat(val); ok {
				props["format"] = canon
			} else {
				warn(fmt.Sprintf("invalid merge format %q in {{%s}}", val, name))
			}
		case "dir":
			if val != "" && val[0] == '"' {
				if uq, ok := parseMergeQuoted(val); ok {
					val = uq
				} else {
					warn(fmt.Sprintf("invalid merge direction %q in {{%s}}", val, name))
					continue
				}
			}
			d := strings.ToLower(strings.TrimSpace(val))
			if d == "ltr" || d == "rtl" {
				props["dir"] = d
			} else {
				warn(fmt.Sprintf("invalid merge direction %q in {{%s}}", val, name))
			}
		case "default", "sample":
			parsed, ok := parseMergeTextValue(val)
			if !ok {
				warn(fmt.Sprintf("invalid merge %s value in {{%s}}", key, name))
				continue
			}
			if parsed != "" {
				props[key] = parsed
			} else {
				delete(props, key)
			}
		default:
			warn(fmt.Sprintf("unknown merge modifier %q in {{%s}}", key, name))
		}
	}
	return &Inline{Kind: InlineField, Field: "merge", Arg: name, Attrs: nonEmpty(props)}, end, warnings
}

func indexUnquotedByte(s string, target byte) int {
	quoted := false
	for i := 0; i < len(s); {
		c := s[i]
		if quoted {
			if c == '\\' && i+1 < len(s) {
				i += 2
				continue
			}
			if c == '"' {
				quoted = false
			}
			i++
			continue
		}
		if c == '"' {
			quoted = true
			i++
			continue
		}
		if c == target {
			return i
		}
		i++
	}
	return -1
}

// validateMergeAttrs strictly validates merge field attributes for EditBlocks.
func validateMergeAttrs(attrs map[string]any) (Props, []string) {
	load()
	props := Props{}
	var errs []string
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sortStrings(keys)
	for _, k := range keys {
		raw := attrs[k]
		if raw == nil {
			continue
		}
		s, ok := raw.(string)
		if !ok {
			errs = append(errs, fmt.Sprintf("merge attribute %q must be text", k))
			continue
		}
		switch k {
		case "format":
			if s == "" {
				continue
			}
			canon, valid := parseMergeFormat(s)
			if !valid {
				errs = append(errs, fmt.Sprintf("invalid merge format %q", s))
				continue
			}
			props["format"] = canon
		case "dir":
			if s == "" {
				continue
			}
			d := strings.ToLower(strings.TrimSpace(s))
			if d != "ltr" && d != "rtl" {
				errs = append(errs, fmt.Sprintf("invalid merge direction %q", s))
				continue
			}
			props["dir"] = d
		case "default", "sample":
			if strings.ContainsAny(s, "\n\r") {
				errs = append(errs, fmt.Sprintf("merge %s cannot contain newlines", k))
				continue
			}
			if utf8.RuneCountInString(s) > schema.Limits.StringLength {
				errs = append(errs, fmt.Sprintf("merge %s is too long", k))
				continue
			}
			if s != "" {
				props[k] = s
			}
		default:
			errs = append(errs, fmt.Sprintf("unknown merge attribute %q", k))
		}
	}
	return nonEmpty(props), errs
}

// FormatMergeToken serializes a merge field name and its canonical attributes
// into canonical {{name}} or {{name | ...}} syntax.
func FormatMergeToken(name string, attrs Props) string {
	clean := strings.TrimSpace(name)
	parts := []string{clean}
	if attrs != nil {
		if f, ok := attrs["format"].(string); ok && f != "" {
			if canon, valid := parseMergeFormat(f); valid {
				parts = append(parts, canon)
			}
		}
		if d, ok := attrs["dir"].(string); ok && (d == "ltr" || d == "rtl") {
			parts = append(parts, "dir="+d)
		}
		if def, ok := attrs["default"].(string); ok && def != "" {
			parts = append(parts, `default="`+mergeQuoteEscape.Replace(def)+`"`)
		}
		if sample, ok := attrs["sample"].(string); ok && sample != "" {
			parts = append(parts, `sample="`+mergeQuoteEscape.Replace(sample)+`"`)
		}
	}
	return "{{" + strings.Join(parts, " | ") + "}}"
}

// FormatMergeValue formats a raw merge value according to a canonical format
// modifier (date:iso, date:long, date:dv, currency:<CODE>, number[:N],
// percent[:N]). Non-matching inputs are returned unchanged.
func FormatMergeValue(raw, format string) string {
	if raw == "" || format == "" {
		return raw
	}
	canon, ok := parseMergeFormat(format)
	if !ok {
		return raw
	}
	trimmed := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(canon, "date:"):
		iso := trimmed
		if len(iso) > 10 && (iso[10] == 'T' || iso[10] == ' ') {
			iso = iso[:10]
		}
		if formatted := FormatDate(iso, canon[5:]); formatted != "" {
			return formatted
		}
		return raw
	case strings.HasPrefix(canon, "currency:"):
		code := canon[9:]
		formatted, neg, ok := formatDecimalParts(trimmed, 2, true)
		if !ok {
			return raw
		}
		prefix := code + " "
		if code == "USD" {
			prefix = "$"
		}
		if neg {
			return "-" + prefix + formatted
		}
		return prefix + formatted
	case canon == "number":
		formatted, neg, ok := formatDecimalParts(trimmed, -1, true)
		if !ok {
			return raw
		}
		if neg {
			return "-" + formatted
		}
		return formatted
	case strings.HasPrefix(canon, "number:"):
		prec := int(canon[7] - '0')
		formatted, neg, ok := formatDecimalParts(trimmed, prec, true)
		if !ok {
			return raw
		}
		if neg {
			return "-" + formatted
		}
		return formatted
	case canon == "percent":
		numStr := strings.TrimSpace(strings.TrimSuffix(trimmed, "%"))
		formatted, neg, ok := formatDecimalParts(numStr, -1, false)
		if !ok {
			return raw
		}
		if neg {
			return "-" + formatted + "%"
		}
		return formatted + "%"
	case strings.HasPrefix(canon, "percent:"):
		prec := int(canon[8] - '0')
		numStr := strings.TrimSpace(strings.TrimSuffix(trimmed, "%"))
		formatted, neg, ok := formatDecimalParts(numStr, prec, false)
		if !ok {
			return raw
		}
		if neg {
			return "-" + formatted + "%"
		}
		return formatted + "%"
	}
	return raw
}

// formatDecimalParts formats a base-10 decimal string with optional comma
// grouping and exact decimal half-away-from-zero rounding (prec < 0 preserves
// original fractional digits). Returns (unsignedFormatted, negative, ok).
func formatDecimalParts(s string, prec int, group bool) (string, bool, bool) {
	if !mergeDecimalPat.MatchString(s) {
		return "", false, false
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		s = s[1:]
	}
	s = strings.ReplaceAll(s, ",", "")
	intPart, fracPart, hasDot := strings.Cut(s, ".")
	_ = hasDot
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}
	if prec >= 0 {
		if len(fracPart) < prec {
			fracPart += strings.Repeat("0", prec-len(fracPart))
		} else if len(fracPart) > prec {
			roundUp := fracPart[prec] >= '5'
			fracPart = fracPart[:prec]
			if roundUp {
				digits := []byte(intPart + fracPart)
				carry := 1
				for i := len(digits) - 1; i >= 0 && carry > 0; i-- {
					d := int(digits[i]-'0') + carry
					if d >= 10 {
						digits[i] = '0'
					} else {
						digits[i] = byte('0' + d)
						carry = 0
					}
				}
				combined := string(digits)
				if carry > 0 {
					combined = "1" + combined
				}
				if prec == 0 {
					intPart = combined
					fracPart = ""
				} else {
					intPart = combined[:len(combined)-prec]
					fracPart = combined[len(combined)-prec:]
				}
			}
		}
	}
	allZero := true
	for i := 0; i < len(intPart); i++ {
		if intPart[i] != '0' {
			allZero = false
			break
		}
	}
	if allZero {
		for i := 0; i < len(fracPart); i++ {
			if fracPart[i] != '0' {
				allZero = false
				break
			}
		}
	}
	if allZero {
		neg = false
	}
	grouped := intPart
	if group {
		grouped = groupDigits(intPart)
	}
	if fracPart != "" {
		return grouped + "." + fracPart, neg, true
	}
	return grouped, neg, true
}

func groupDigits(intPart string) string {
	n := len(intPart)
	if n <= 3 {
		return intPart
	}
	var out strings.Builder
	rem := n % 3
	if rem == 0 {
		rem = 3
	}
	out.WriteString(intPart[:rem])
	for i := rem; i < n; i += 3 {
		out.WriteByte(',')
		out.WriteString(intPart[i : i+3])
	}
	return out.String()
}

// resolveMergeNode resolves a single InlineField{Field: "merge"} against values.
// Returns (text, resolved). When values has no non-empty entry and no default
// is set, returns ("", false).
func resolveMergeNode(n *Inline, values map[string]string) (string, bool) {
	if raw := values[n.Arg]; raw != "" {
		format, _ := n.Attrs["format"].(string)
		return FormatMergeValue(raw, format), true
	}
	if def, ok := n.Attrs["default"].(string); ok && def != "" {
		return def, true
	}
	return "", false
}

// ExtractMergeFields scans a parsed document (body blocks including tables,
// lists, callouts, captions, and footnotes, plus layout headers, footers, and
// watermark text) and returns unique merge fields in first-seen document order.
func ExtractMergeFields(doc *Document) []MergeFieldInfo {
	if doc == nil {
		return []MergeFieldInfo{}
	}
	var order []string
	byName := map[string]*MergeFieldInfo{}
	locSeen := map[string]map[string]bool{}

	record := func(n *Inline, location string) {
		if n == nil || n.Kind != InlineField || n.Field != "merge" || n.Arg == "" {
			return
		}
		name := n.Arg
		info, exists := byName[name]
		if !exists {
			info = &MergeFieldInfo{Name: name, Locations: []string{}}
			byName[name] = info
			locSeen[name] = map[string]bool{}
			order = append(order, name)
		}
		info.Count++
		if location != "" && !locSeen[name][location] {
			locSeen[name][location] = true
			info.Locations = append(info.Locations, location)
		}
		if info.Format == "" {
			if f, ok := n.Attrs["format"].(string); ok && f != "" {
				info.Format = f
			}
		}
		if info.Dir == "" {
			if d, ok := n.Attrs["dir"].(string); ok && d != "" {
				info.Dir = d
			}
		}
		if info.Default == "" {
			if def, ok := n.Attrs["default"].(string); ok && def != "" {
				info.Default = def
			}
		}
		if info.Sample == "" {
			if sample, ok := n.Attrs["sample"].(string); ok && sample != "" {
				info.Sample = sample
			}
		}
	}

	var walkInlines func(nodes []*Inline, location string)
	walkInlines = func(nodes []*Inline, location string) {
		for _, n := range nodes {
			record(n, location)
			walkInlines(n.Children, location)
		}
	}

	var walkBlocks func(blocks []*Block, location string)
	walkBlocks = func(blocks []*Block, location string) {
		for _, b := range blocks {
			loc := location
			if loc == "body" {
				switch b.Kind {
				case KindTable:
					loc = "table"
				case KindList:
					loc = "list"
				case KindCallout:
					loc = "callout"
				}
			}
			if b.Image != nil && len(b.Image.Caption) > 0 {
				walkInlines(b.Image.Caption, loc)
			}
			if b.Table != nil && len(b.Table.Caption) > 0 {
				walkInlines(b.Table.Caption, loc)
			}
			if len(b.Inlines) > 0 {
				walkInlines(b.Inlines, loc)
			}
			walkBlocks(b.Children, loc)
		}
	}

	walkBlocks(doc.Blocks, "body")

	for _, id := range noteIDs(doc) {
		if note := doc.Footnotes[id]; note != nil {
			walkBlocks(note.Blocks, "footnote:"+id)
		}
	}

	scanRawText := func(text, location string) {
		for i := 0; i < len(text); {
			if text[i] == '\\' && i+1 < len(text) && isASCIIPunct(text[i+1]) {
				i += 2
				continue
			}
			if text[i] == '{' && i+1 < len(text) && text[i+1] == '{' {
				if node, end, _ := parseMergeToken(text, i, 0); node != nil {
					record(node, location)
					i = end
					continue
				}
			}
			i++
		}
	}

	for _, group := range []struct {
		kind  string
		bands map[string]*Band
	}{{"header", doc.Layout.Headers}, {"footer", doc.Layout.Footers}} {
		for _, variant := range sortedBandNames(group.bands) {
			band := group.bands[variant]
			if band == nil || band.None {
				continue
			}
			loc := group.kind + ":" + variant
			for _, slot := range []*Slot{band.Start, band.Center, band.End} {
				if slot == nil {
					continue
				}
				switch {
				case len(slot.Children) > 0:
					walkBlocks(slot.Children, loc)
				case len(slot.Inlines) > 0:
					walkInlines(slot.Inlines, loc)
				case slot.Text != "":
					scanRawText(slot.Text, loc)
				}
			}
		}
	}

	if doc.Layout.Watermark != nil && doc.Layout.Watermark.Text != "" {
		scanRawText(doc.Layout.Watermark.Text, "watermark")
	}

	out := make([]MergeFieldInfo, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out
}

// ResolveMergeText resolves {{...}} merge tokens inside plain text (such as a
// watermark string) using values. Escaped \{{ remains literal {{.
func ResolveMergeText(text string, values map[string]string) (string, []Warning) {
	if !strings.Contains(text, "{{") {
		return text, nil
	}
	var out strings.Builder
	var warnings []Warning
	for i := 0; i < len(text); {
		if text[i] == '\\' {
			j := i
			for j < len(text) && text[j] == '\\' {
				j++
			}
			if j+1 < len(text) && text[j] == '{' && text[j+1] == '{' {
				slashes := j - i
				for k := 0; k < slashes/2; k++ {
					out.WriteByte('\\')
				}
				if slashes%2 == 1 {
					out.WriteString("{{")
					i = j + 2
				} else {
					i = j
				}
				continue
			}
		}
		if text[i] == '{' && i+1 < len(text) && text[i+1] == '{' {
			if node, end, _ := parseMergeToken(text, i, 0); node != nil {
				if values == nil {
					out.WriteString("{{" + node.Arg + "}}")
				} else {
					val, resolved := resolveMergeNode(node, values)
					if !resolved {
						warnings = append(warnings, Warning{Code: WarnUnresolvedMerge, Message: "unresolved merge field " + node.Arg})
					}
					out.WriteString(val)
				}
				i = end
				continue
			}
		}
		out.WriteByte(text[i])
		i++
	}
	return out.String(), warnings
}

// ApplyMergeValues returns a cloned Document with every merge field replaced
// by its resolved value across blocks, footnotes, headers, footers, and
// watermark text. The input document is not mutated.
func ApplyMergeValues(doc *Document, values map[string]string) *Document {
	if doc == nil {
		return nil
	}
	cloned := *doc
	cloned.Blocks = cloneAndMergeBlocks(doc.Blocks, values)
	if doc.Footnotes != nil {
		cloned.Footnotes = make(map[string]*Footnote, len(doc.Footnotes))
		for id, note := range doc.Footnotes {
			if note == nil {
				continue
			}
			nc := *note
			nc.Blocks = cloneAndMergeBlocks(note.Blocks, values)
			cloned.Footnotes[id] = &nc
		}
	}
	if doc.Layout.Headers != nil {
		cloned.Layout.Headers = cloneAndMergeBands(doc.Layout.Headers, values)
	}
	if doc.Layout.Footers != nil {
		cloned.Layout.Footers = cloneAndMergeBands(doc.Layout.Footers, values)
	}
	if doc.Layout.Watermark != nil {
		wc := *doc.Layout.Watermark
		if values != nil && wc.Text != "" {
			wc.Text, _ = ResolveMergeText(wc.Text, values)
		}
		cloned.Layout.Watermark = &wc
	}
	return &cloned
}

func cloneAndMergeBands(bands map[string]*Band, values map[string]string) map[string]*Band {
	out := make(map[string]*Band, len(bands))
	for k, band := range bands {
		if band == nil {
			continue
		}
		bc := *band
		bc.Start = cloneAndMergeSlot(band.Start, values)
		bc.Center = cloneAndMergeSlot(band.Center, values)
		bc.End = cloneAndMergeSlot(band.End, values)
		out[k] = &bc
	}
	return out
}

func cloneAndMergeSlot(slot *Slot, values map[string]string) *Slot {
	if slot == nil {
		return nil
	}
	sc := *slot
	if len(slot.Inlines) > 0 {
		sc.Inlines = cloneAndMergeInlines(slot.Inlines, values)
	}
	if len(slot.Children) > 0 {
		sc.Children = cloneAndMergeBlocks(slot.Children, values)
	}
	if values != nil && sc.Text != "" {
		sc.Text, _ = ResolveMergeText(sc.Text, values)
	}
	return &sc
}

func cloneAndMergeBlocks(blocks []*Block, values map[string]string) []*Block {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]*Block, len(blocks))
	for i, b := range blocks {
		bc := *b
		if len(b.Inlines) > 0 {
			bc.Inlines = cloneAndMergeInlines(b.Inlines, values)
		}
		if len(b.Children) > 0 {
			bc.Children = cloneAndMergeBlocks(b.Children, values)
		}
		if b.Table != nil {
			tc := *b.Table
			if len(b.Table.Caption) > 0 {
				tc.Caption = cloneAndMergeInlines(b.Table.Caption, values)
			}
			bc.Table = &tc
		}
		if b.Image != nil {
			ic := *b.Image
			if len(b.Image.Caption) > 0 {
				ic.Caption = cloneAndMergeInlines(b.Image.Caption, values)
			}
			bc.Image = &ic
		}
		out[i] = &bc
	}
	return out
}

func cloneAndMergeInlines(nodes []*Inline, values map[string]string) []*Inline {
	if len(nodes) == 0 {
		return nil
	}
	var out []*Inline
	for _, n := range nodes {
		if values != nil && n.Kind == InlineField && n.Field == "merge" {
			val, _ := resolveMergeNode(n, values)
			if val == "" {
				continue
			}
			parts := splitLinesToInlines(val)
			if dir, ok := n.Attrs["dir"].(string); ok && (dir == "ltr" || dir == "rtl") {
				out = append(out, &Inline{Kind: InlineSpan, Attrs: Props{"dir": dir}, Children: parts})
			} else {
				out = append(out, parts...)
			}
			continue
		}
		nc := *n
		if len(n.Children) > 0 {
			nc.Children = cloneAndMergeInlines(n.Children, values)
		}
		out = append(out, &nc)
	}
	return mergeText(out)
}

func splitLinesToInlines(val string) []*Inline {
	normalized := strings.ReplaceAll(strings.ReplaceAll(val, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	var out []*Inline
	for i, line := range lines {
		if i > 0 {
			out = append(out, &Inline{Kind: InlineBreak})
		}
		if line != "" {
			out = append(out, textNode(line))
		}
	}
	return out
}
