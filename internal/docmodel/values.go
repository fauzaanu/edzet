package docmodel

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Length is a validated length. Absolute lengths are integer twips
// (1pt = 20 twips) so Go and TypeScript compare exactly; em and percent keep
// their value in thousandths.
type Length struct {
	Unit string // "tw", "em" or "%"
	V    int    // twips, or thousandths of an em or a percent
}

func (l Length) String() string {
	if l.Unit == "tw" {
		return strconv.Itoa(l.V) + "tw"
	}
	return formatMilli(l.V) + l.Unit
}

// CSS formats the length for a stylesheet: points for absolute lengths.
func (l Length) CSS() string {
	if l.Unit == "tw" {
		return formatTwipsPt(l.V) + "pt"
	}
	return formatMilli(l.V) + l.Unit
}

// Points returns an absolute length in points.
func (l Length) Points() float64 { return float64(l.V) / 20 }

var (
	lengthPattern   = regexp.MustCompile(`^(-?)(\d{1,4})(?:\.(\d{1,3}))?(pt|mm|cm|in|em|%)$`)
	numberPattern   = regexp.MustCompile(`^(-?)(\d{1,4})(?:\.(\d{1,3}))?$`)
	intPattern      = regexp.MustCompile(`^-?\d{1,7}$`)
	colorPattern    = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	fontPattern     = regexp.MustCompile(`^[\p{L}\p{M}\p{N} ._+()-]{1,120}$`)
	namePattern     = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,64}$`)
	langPattern     = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
	frPattern       = regexp.MustCompile(`^(\d{1,3})(?:\.(\d{1,3}))?fr$`)
	canonLenPattern = regexp.MustCompile(`^(-?\d+)tw$|^(-?\d+(?:\.\d{1,3})?)(em|%)$`)
)

func milli(sign, whole, frac string) int {
	n, _ := strconv.Atoi(whole)
	f := 0
	if frac != "" {
		f, _ = strconv.Atoi((frac + "00")[:3])
	}
	v := n*1000 + f
	if sign == "-" {
		v = -v
	}
	return v
}

func roundDiv(a, b int) int {
	if a < 0 {
		return -roundDiv(-a, b)
	}
	return (2*a + b) / (2 * b)
}

// formatMilli prints thousandths as a short decimal: 12500 → "12.5".
func formatMilli(v int) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := strconv.Itoa(v / 1000)
	if frac := v % 1000; frac != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%03d", frac), "0")
	}
	return sign + s
}

// formatTwipsPt prints twips as points with up to two decimals.
func formatTwipsPt(t int) string {
	sign := ""
	if t < 0 {
		sign, t = "-", -t
	}
	s := strconv.Itoa(t / 20)
	if rem := t % 20; rem != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%02d", rem*5), "0")
	}
	return sign + s
}

func parseLengthText(s string) (Length, bool) {
	m := lengthPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Length{}, false
	}
	v := milli(m[1], m[2], m[3])
	switch m[4] {
	case "pt":
		return Length{"tw", roundDiv(v, 50)}, true
	case "mm":
		return Length{"tw", roundDiv(v*72, 1270)}, true
	case "cm":
		return Length{"tw", roundDiv(v*72, 127)}, true
	case "in":
		return Length{"tw", roundDiv(v*36, 25)}, true
	case "em":
		return Length{"em", v}, true
	}
	return Length{"%", v}, true
}

// ParseLength reads a source length such as "12pt" or "25mm".
func ParseLength(s string) (Length, bool) { return parseLengthText(s) }

// CanonicalLength reads a canonical length value ("240tw", "60%", "0.05em").
func CanonicalLength(v any) (Length, bool) {
	s, ok := v.(string)
	if !ok {
		return Length{}, false
	}
	m := canonLenPattern.FindStringSubmatch(s)
	if m == nil {
		return Length{}, false
	}
	if m[1] != "" {
		n, _ := strconv.Atoi(m[1])
		return Length{"tw", n}, true
	}
	num := m[2]
	sign := ""
	if strings.HasPrefix(num, "-") {
		sign, num = "-", num[1:]
	}
	whole, frac, _ := strings.Cut(num, ".")
	return Length{m[3], milli(sign, whole, frac)}, true
}

func unitAllowed(l Length, units []string) bool {
	if len(units) == 0 {
		units = []string{"abs"}
	}
	for _, u := range units {
		if (u == "abs" && l.Unit == "tw") || u == l.Unit {
			return true
		}
	}
	return false
}

func parseColor(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if colorPattern.MatchString(s) {
		s = strings.ToLower(s)
		if len(s) == 4 {
			s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
		}
		return s, true
	}
	load()
	if hex, ok := builtin.Colors[strings.ToLower(s)]; ok {
		return hex, true
	}
	return "", false
}

var borderStyles = map[string]bool{"solid": true, "dashed": true, "dotted": true, "double": true}

// Border is a parsed border value.
type Border struct {
	None  bool
	Width int // twips
	Style string
	Color string
}

func (b Border) String() string {
	if b.None {
		return "none"
	}
	return fmt.Sprintf("%dtw %s %s", b.Width, b.Style, b.Color)
}

// CSS formats the border for a stylesheet.
func (b Border) CSS() string {
	if b.None {
		return "none"
	}
	return formatTwipsPt(b.Width) + "pt " + b.Style + " " + b.Color
}

func parseBorder(s string) (Border, bool) {
	fields := strings.Fields(s)
	if len(fields) == 1 && strings.EqualFold(fields[0], "none") {
		return Border{None: true}, true
	}
	if len(fields) != 3 {
		return Border{}, false
	}
	width, ok := parseLengthText(fields[0])
	if !ok {
		width, ok = CanonicalLength(fields[0])
	}
	if !ok || width.Unit != "tw" || width.V < 0 || width.V > 400 {
		return Border{}, false
	}
	style := strings.ToLower(fields[1])
	if !borderStyles[style] {
		return Border{}, false
	}
	color, ok := parseColor(fields[2])
	if !ok {
		return Border{}, false
	}
	return Border{Width: width.V, Style: style, Color: color}, true
}

// ParseBorder reads a canonical or source border value.
func ParseBorder(v any) (Border, bool) {
	s, ok := v.(string)
	if !ok {
		return Border{}, false
	}
	return parseBorder(s)
}

// TabStop is one tab stop.
type TabStop struct {
	Pos    int    // twips from the start margin
	Align  string // start center end decimal
	Leader string // none dot dash underline heavy
}

var (
	tabAligns  = map[string]bool{"start": true, "center": true, "end": true, "decimal": true}
	tabLeaders = map[string]bool{"none": true, "dot": true, "dash": true, "underline": true, "heavy": true}
)

func parseTabs(s string) ([]TabStop, bool) {
	var stops []TabStop
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false
		}
		fields := strings.Split(part, ":")
		if len(fields) < 1 || len(fields) > 3 {
			return nil, false
		}
		pos, ok := parseLengthText(fields[0])
		if !ok {
			pos, ok = CanonicalLength(fields[0])
		}
		if !ok || pos.Unit != "tw" || pos.V < 0 || pos.V > 56693 {
			return nil, false
		}
		stop := TabStop{Pos: pos.V, Align: "start", Leader: "none"}
		if len(fields) > 1 {
			stop.Align = strings.ToLower(fields[1])
			if !tabAligns[stop.Align] {
				return nil, false
			}
		}
		if len(fields) > 2 {
			stop.Leader = strings.ToLower(fields[2])
			if !tabLeaders[stop.Leader] {
				return nil, false
			}
		}
		stops = append(stops, stop)
	}
	if len(stops) == 0 || len(stops) > 32 {
		return nil, false
	}
	sort.SliceStable(stops, func(i, j int) bool { return stops[i].Pos < stops[j].Pos })
	return stops, true
}

// ParseTabs reads a canonical or source tab stop list.
func ParseTabs(v any) ([]TabStop, bool) {
	s, ok := v.(string)
	if !ok {
		return nil, false
	}
	return parseTabs(s)
}

func formatTabs(stops []TabStop) string {
	parts := make([]string, len(stops))
	for i, stop := range stops {
		parts[i] = fmt.Sprintf("%dtw:%s:%s", stop.Pos, stop.Align, stop.Leader)
	}
	return strings.Join(parts, ",")
}

// SafeFontFamily validates a font family name. It is the one sanitizer for
// family names that reach CSS or OOXML.
func SafeFontFamily(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if !fontPattern.MatchString(s) {
		return "", false
	}
	return s, true
}

// ValidName reports whether s is a valid id or style name.
func ValidName(s string) bool { return namePattern.MatchString(s) }

// valueText returns the source text of an attribute or YAML value.
func valueText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		if x {
			return "true", true
		}
		return "false", true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", false
		}
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}

func parseBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func numberMilli(v any) (int, bool) {
	text, ok := valueText(v)
	if !ok {
		return 0, false
	}
	if f, isFloat := v.(float64); isFloat {
		// JSON numbers: round to thousandths
		if math.Abs(f) >= 10000 {
			return 0, false
		}
		return int(math.Round(f * 1000)), true
	}
	m := numberPattern.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return 0, false
	}
	return milli(m[1], m[2], m[3]), true
}

func listItems(s string, max int) ([]string, bool) {
	parts := strings.Split(s, ",")
	if len(parts) == 0 || len(parts) > max {
		return nil, false
	}
	out := make([]string, len(parts))
	for i, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || len([]rune(part)) > 16 {
			return nil, false
		}
		out[i] = part
	}
	return out, true
}

// valueProblem describes why a value was rejected or changed.
type valueProblem struct {
	clamped bool
	message string
}

// canonicalValue validates v for spec and returns its canonical form.
func canonicalValue(spec *propSpec, v any) (any, *valueProblem) {
	load()
	bad := func() (any, *valueProblem) {
		text, _ := valueText(v)
		return nil, &valueProblem{message: fmt.Sprintf("invalid value %q for %s", text, spec.Name)}
	}
	text, ok := valueText(v)
	if !ok {
		return bad()
	}
	switch spec.Type {
	case "bool":
		b, ok := parseBool(v)
		if !ok {
			return bad()
		}
		return b, nil
	case "enum":
		if b, ok := parseBool(v); ok && spec.TrueValue != "" {
			if b {
				return spec.TrueValue, nil
			}
			return false, nil
		}
		for _, value := range spec.Values {
			if strings.EqualFold(value, strings.TrimSpace(text)) {
				return value, nil
			}
		}
		return bad()
	case "length":
		l, ok := parseLengthText(text)
		if !ok {
			l, ok = CanonicalLength(text)
		}
		if !ok || !unitAllowed(l, spec.Units) {
			return bad()
		}
		if l.Unit == "tw" {
			if spec.minLen != nil && l.V < spec.minLen.V {
				return Length{"tw", spec.minLen.V}.String(), &valueProblem{clamped: true, message: fmt.Sprintf("%s %s is below the minimum %s", spec.Name, text, spec.minLen.CSS())}
			}
			if spec.maxLen != nil && l.V > spec.maxLen.V {
				return Length{"tw", spec.maxLen.V}.String(), &valueProblem{clamped: true, message: fmt.Sprintf("%s %s is above the maximum", spec.Name, text)}
			}
		} else if l.Unit == "%" && (l.V < 0 || l.V > 1000000) {
			return bad()
		}
		return l.String(), nil
	case "int":
		t := strings.TrimSpace(text)
		if f, isFloat := v.(float64); isFloat {
			if f != math.Trunc(f) {
				return bad()
			}
			t = strconv.FormatInt(int64(f), 10)
		}
		if !intPattern.MatchString(t) {
			return bad()
		}
		n, _ := strconv.Atoi(t)
		if spec.minNum != nil && float64(n) < *spec.minNum {
			return int(*spec.minNum), &valueProblem{clamped: true, message: fmt.Sprintf("%s %d is below the minimum %d", spec.Name, n, int(*spec.minNum))}
		}
		if spec.maxNum != nil && float64(n) > *spec.maxNum {
			return int(*spec.maxNum), &valueProblem{clamped: true, message: fmt.Sprintf("%s %d is above the maximum %d", spec.Name, n, int(*spec.maxNum))}
		}
		return n, nil
	case "number":
		m, ok := numberMilli(v)
		if !ok {
			return bad()
		}
		if spec.minNum != nil && float64(m) < *spec.minNum*1000 {
			return *spec.minNum, &valueProblem{clamped: true, message: fmt.Sprintf("%s %s is below the minimum", spec.Name, text)}
		}
		if spec.maxNum != nil && float64(m) > *spec.maxNum*1000 {
			return *spec.maxNum, &valueProblem{clamped: true, message: fmt.Sprintf("%s %s is above the maximum", spec.Name, text)}
		}
		return float64(m) / 1000, nil
	case "color":
		c, ok := parseColor(text)
		if !ok {
			return bad()
		}
		return c, nil
	case "border":
		b, ok := parseBorder(text)
		if !ok {
			return bad()
		}
		return b.String(), nil
	case "tabs":
		stops, ok := parseTabs(text)
		if !ok {
			return bad()
		}
		return formatTabs(stops), nil
	case "font":
		f, ok := SafeFontFamily(text)
		if !ok {
			return bad()
		}
		return f, nil
	case "id", "name":
		t := strings.TrimSpace(text)
		if !namePattern.MatchString(t) {
			return bad()
		}
		return t, nil
	case "lang":
		t := strings.TrimSpace(text)
		if !langPattern.MatchString(t) {
			return bad()
		}
		return t, nil
	case "string", "revision":
		if len([]rune(text)) > schema.Limits.StringLength || strings.ContainsAny(text, "\n\r\x00") {
			return bad()
		}
		return text, nil
	case "csv":
		items, ok := listItems(text, schema.Limits.ListLevels)
		if !ok {
			return bad()
		}
		return strings.Join(items, ","), nil
	case "listFormats":
		items, ok := listItems(text, schema.Limits.ListLevels)
		if !ok {
			return bad()
		}
		for i, item := range items {
			item = strings.ToLower(item)
			found := false
			for _, f := range builtin.ListFormats {
				if f == item {
					found = true
				}
			}
			if !found {
				return bad()
			}
			items[i] = item
		}
		return strings.Join(items, ","), nil
	case "lengthList":
		parts := strings.Split(text, ",")
		if len(parts) > schema.Limits.TableColumns {
			return bad()
		}
		out := make([]string, len(parts))
		for i, part := range parts {
			l, ok := parseLengthText(strings.TrimSpace(part))
			if !ok {
				l, ok = CanonicalLength(strings.TrimSpace(part))
			}
			if !ok || !unitAllowed(l, spec.Units) || l.V < 0 {
				return bad()
			}
			out[i] = l.String()
		}
		return strings.Join(out, ","), nil
	case "tracks":
		parts := strings.Fields(text)
		if len(parts) == 0 || len(parts) > 12 {
			return bad()
		}
		out := make([]string, len(parts))
		for i, part := range parts {
			if part == "auto" {
				out[i] = part
				continue
			}
			if m := frPattern.FindStringSubmatch(part); m != nil {
				out[i] = formatMilli(milli("", m[1], m[2])) + "fr"
				continue
			}
			l, ok := parseLengthText(part)
			if !ok {
				l, ok = CanonicalLength(part)
			}
			if !ok || l.Unit == "em" || l.V < 0 {
				return bad()
			}
			out[i] = l.String()
		}
		return strings.Join(out, " "), nil
	case "margin":
		parts := strings.Fields(text)
		if len(parts) < 1 || len(parts) > 4 {
			return bad()
		}
		ls := make([]Length, len(parts))
		for i, part := range parts {
			l, ok := parseLengthText(part)
			if !ok {
				l, ok = CanonicalLength(part)
			}
			if !ok || l.Unit != "tw" || l.V < 0 || l.V > 5669 {
				return bad()
			}
			ls[i] = l
		}
		// CSS shorthand order: top end bottom start
		switch len(ls) {
		case 1:
			ls = []Length{ls[0], ls[0], ls[0], ls[0]}
		case 2:
			ls = []Length{ls[0], ls[1], ls[0], ls[1]}
		case 3:
			ls = []Length{ls[0], ls[1], ls[2], ls[1]}
		}
		out := make([]string, 4)
		for i, l := range ls {
			out[i] = l.String()
		}
		return strings.Join(out, " "), nil
	case "stripe":
		if b, ok := parseBool(v); ok {
			return b, nil
		}
		c, ok := parseColor(text)
		if !ok {
			return bad()
		}
		return c, nil
	}
	return bad()
}
