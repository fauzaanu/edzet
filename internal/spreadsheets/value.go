package spreadsheets

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind is the type of an evaluated value.
type Kind int

const (
	KindEmpty Kind = iota
	KindNumber
	KindText
	KindBool
	KindError
)

// Value is an evaluated cell or formula result.
type Value struct {
	Kind Kind
	Num  float64
	Text string // text, or the error value
	Bool bool
}

func Number(n float64) Value { return Value{Kind: KindNumber, Num: n} }
func Text(s string) Value    { return Value{Kind: KindText, Text: s} }
func Bool(b bool) Value      { return Value{Kind: KindBool, Bool: b} }
func Error(e string) Value   { return Value{Kind: KindError, Text: e} }

// numberResult turns an arithmetic result into a value, failing on overflow.
func numberResult(n float64) Value {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return Error(ErrNum)
	}
	return Number(n)
}

// String renders a value the way a cell shows it without a number format.
func (v Value) String() string {
	switch v.Kind {
	case KindNumber:
		return NumberText(v.Num)
	case KindText, KindError:
		return v.Text
	case KindBool:
		if v.Bool {
			return "TRUE"
		}
		return "FALSE"
	}
	return ""
}

// JSON renders a value for tools: numbers and booleans as JSON values, text
// and errors as strings, and empty cells as nil.
func (v Value) JSON() any {
	switch v.Kind {
	case KindNumber:
		return v.Num
	case KindBool:
		return v.Bool
	case KindText, KindError:
		return v.Text
	}
	return nil
}

var pow10f = [...]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10,
	1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22,
}

// round15 rounds to 15 significant digits, the precision spreadsheets show,
// so binary rounding noise such as 0.1+0.2 does not leak into results.
func round15(n float64) float64 {
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return n
	}
	abs := math.Abs(n)
	if abs < 1e15 && math.Trunc(n) == n {
		return n
	}
	if abs >= 1e-7 && abs < 1e15 {
		exp := int(math.Floor(math.Log10(abs)))
		shift := 14 - exp
		if shift >= 0 && shift < len(pow10f) {
			scale := pow10f[shift]
			scaled := abs * scale
			if scaled >= 1e15 && shift > 0 {
				shift--
				scale = pow10f[shift]
				scaled = abs * scale
			} else if scaled < 1e14 && shift+1 < len(pow10f) {
				shift++
				scale = pow10f[shift]
				scaled = abs * scale
			}
			// Guard against double-rounding near halfway (.5) ties where
			// exact decimal conversion is needed to break ties identically
			// to strconv.FormatFloat(..., 'g', 15, 64).
			if math.Abs(scaled-math.Floor(scaled)-0.5) > 1e-3 {
				rounded := math.RoundToEven(scaled) / scale
				if n < 0 {
					return -rounded
				}
				return rounded
			}
		}
	}
	var buf [32]byte
	b := strconv.AppendFloat(buf[:0], n, 'g', 15, 64)
	result, err := strconv.ParseFloat(string(b), 64)
	// Near MaxFloat64, rounding can push a finite input above the limit.
	if err != nil {
		return n
	}
	return result
}

// compareNumbers compares two float64 values at 15-significant-digit precision.
func compareNumbers(a, b float64) int {
	if a == b {
		return 0
	}
	m := math.Abs(a)
	if mb := math.Abs(b); mb > m {
		m = mb
	}
	if math.Abs(a-b) > 1e-12*m {
		if a < b {
			return -1
		}
		return 1
	}
	return cmpFloat(round15(a), round15(b))
}

// compareFold compares two strings case-insensitively with a zero-allocation ASCII fast path.
func compareFold(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		ca, cb := a[i], b[i]
		if ca >= 0x80 || cb >= 0x80 {
			return strings.Compare(strings.ToLower(a), strings.ToLower(b))
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			if ca < cb {
				return -1
			}
			return 1
		}
	}
	if len(a) == len(b) {
		return 0
	}
	// Check if remaining tail has non-ASCII bytes? Not needed: shorter prefix is always < longer string
	// because strings.ToLower never maps a non-empty UTF-8 string to empty.
	if len(a) < len(b) {
		return -1
	}
	return 1
}

// NumberText formats a number as text: up to 15 significant digits, plain
// decimals between 1e-6 and 1e21 and exponent form outside, like JavaScript.
func NumberText(n float64) string {
	n = round15(n)
	if n == 0 {
		return "0"
	}
	abs := math.Abs(n)
	if abs >= 1e21 || abs < 1e-6 {
		text := strconv.FormatFloat(n, 'e', -1, 64)
		mantissa, exponent, _ := strings.Cut(text, "e")
		sign := exponent[:1]
		digits := strings.TrimLeft(exponent[1:], "0")
		return mantissa + "e" + sign + digits
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

var (
	numberInput      = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?%?$`)
	groupedInput     = regexp.MustCompile(`^[+-]?\d{1,3}(,\d{3})+(\.\d*)?%?$`)
	isoDateInput     = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	excelEpochDays   = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	excel1900Jan1Ref = time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	excel1904Epoch   = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
)

// ParseNumber reads typed numeric text: plain or grouped digits, an optional
// exponent and percent sign, or an ISO date as a date serial number.
func ParseNumber(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	c0 := text[0]
	if !((c0 >= '0' && c0 <= '9') || c0 == '+' || c0 == '-' || c0 == '.') {
		return 0, false
	}
	if len(text) == 10 && text[4] == '-' && text[7] == '-' {
		if match := isoDateInput.FindStringSubmatch(text); match != nil {
			return DateSerial(match[1], match[2], match[3])
		}
	}
	// Fast path for plain ASCII numbers without commas (the overwhelming majority of cells).
	if n, ok, handled := parsePlainNumber(text); handled {
		return n, ok
	}
	if !numberInput.MatchString(text) && !groupedInput.MatchString(text) {
		return 0, false
	}
	percent := strings.HasSuffix(text, "%")
	text = strings.ReplaceAll(strings.TrimSuffix(text, "%"), ",", "")
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(n, 0) {
		return 0, false
	}
	if percent {
		n = round15(n / 100)
	}
	return n, true
}

// parsePlainNumber handles ^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?%?$ without regexes.
// Returns handled=false if a comma is present so groupedInput can run.
func parsePlainNumber(text string) (float64, bool, bool) {
	s := text
	percent := false
	if s[len(s)-1] == '%' {
		percent = true
		s = s[:len(s)-1]
		if s == "" {
			return 0, false, true
		}
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
		if i == len(s) {
			return 0, false, true
		}
	}
	intDigits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		intDigits++
		i++
	}
	if i < len(s) && s[i] == ',' {
		return 0, false, false
	}
	// Fast path for pure integers up to 15 digits (no decimal, no exponent, no percent).
	if i == len(s) && intDigits > 0 && intDigits <= 15 && !percent {
		neg := s[0] == '-'
		start := 0
		if s[0] == '+' || s[0] == '-' {
			start = 1
		}
		var v int64
		for j := start; j < len(s); j++ {
			v = v*10 + int64(s[j]-'0')
		}
		if neg {
			return -float64(v), true, true
		}
		return float64(v), true, true
	}
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			fracDigits++
			i++
		}
	}
	if intDigits == 0 && fracDigits == 0 {
		return 0, false, true
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return 0, false, true
		}
	}
	if i != len(s) {
		return 0, false, true
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(n, 0) {
		return 0, false, true
	}
	if percent {
		n = round15(n / 100)
	}
	return n, true, true
}

// DateSerial converts a calendar date to a spreadsheet date serial in the
// 1900 date system (with Excel's 1900 leap-year bug: serial 1 = 1900-01-01,
// serial 59 = 1900-02-28, serial 60 = 1900-02-29, serial 61 = 1900-03-01).
func DateSerial(year, month, day string) (float64, bool) {
	y, _ := strconv.Atoi(year)
	m, _ := strconv.Atoi(month)
	d, _ := strconv.Atoi(day)
	return DateSerialForSystem(y, m, d, false)
}

// DateSerialForSystem converts a calendar date to a spreadsheet date serial
// for either the 1900 date system (date1904=false) or the 1904 date system.
func DateSerialForSystem(y, m, d int, date1904 bool) (float64, bool) {
	if date1904 {
		date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if y < 1904 || date.Year() != y || int(date.Month()) != m || date.Day() != d {
			return 0, false
		}
		return float64(date.Unix()-excel1904Epoch.Unix()) / 86400, true
	}
	if y == 1900 && m == 2 && d == 29 {
		return 60, true
	}
	date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if y < 1900 || date.Year() != y || int(date.Month()) != m || date.Day() != d {
		return 0, false
	}
	// A time.Duration saturates for dates more than 292 years from the epoch.
	serial := float64(date.Unix()-excelEpochDays.Unix()) / 86400
	if serial < 61 {
		serial--
	}
	return serial, true
}

// SerialDate converts a 1900-system date serial back to an ISO date.
func SerialDate(serial float64) string {
	return SerialDateForSystem(serial, false)
}

// SerialDateForSystem converts a date serial back to an ISO date under the
// 1900 (date1904=false) or 1904 date system.
func SerialDateForSystem(serial float64, date1904 bool) string {
	n := int(math.Floor(serial))
	if date1904 {
		return excel1904Epoch.AddDate(0, 0, n).Format("2006-01-02")
	}
	if n == 60 {
		return "1900-02-29"
	}
	if n >= 1 && n < 60 {
		return excel1900Jan1Ref.AddDate(0, 0, n).Format("2006-01-02")
	}
	return excelEpochDays.AddDate(0, 0, n).Format("2006-01-02")
}

// ParseInput reads raw cell input that is not a formula.
func ParseInput(raw string) Value {
	if raw == "" {
		return Value{}
	}
	if raw[0] == '\'' {
		return Text(raw[1:])
	}
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) == 4 && strings.EqualFold(trimmed, "TRUE") {
		return Bool(true)
	}
	if len(trimmed) == 5 && strings.EqualFold(trimmed, "FALSE") {
		return Bool(false)
	}
	if len(trimmed) > 0 && trimmed[0] == '#' && IsErrorValue(trimmed) {
		return Error(strings.ToUpper(trimmed))
	}
	if n, ok := ParseNumber(trimmed); ok {
		return Number(n)
	}
	return Text(raw)
}

// IsFormula reports whether raw input is a formula.
func IsFormula(raw string) bool { return len(raw) > 1 && raw[0] == '=' }

// toNumber coerces a scalar for arithmetic.
func toNumber(v Value) (float64, *Value) {
	switch v.Kind {
	case KindEmpty:
		return 0, nil
	case KindNumber:
		return v.Num, nil
	case KindBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case KindText:
		if n, ok := ParseNumber(v.Text); ok {
			return n, nil
		}
		e := Error(ErrValue)
		return 0, &e
	}
	return 0, &v
}

// toBool coerces a scalar for logical functions.
func toBool(v Value) (bool, *Value) {
	switch v.Kind {
	case KindEmpty:
		return false, nil
	case KindNumber:
		return v.Num != 0, nil
	case KindBool:
		return v.Bool, nil
	case KindText:
		switch strings.ToUpper(v.Text) {
		case "TRUE":
			return true, nil
		case "FALSE":
			return false, nil
		}
		e := Error(ErrValue)
		return false, &e
	}
	return false, &v
}

// typeRank orders values of different kinds: numbers, then text, then
// booleans.
func typeRank(v Value) int {
	switch v.Kind {
	case KindNumber:
		return 0
	case KindText:
		return 1
	case KindBool:
		return 2
	}
	return 3
}

// compareValues orders two non-error scalars. Text compares ignoring case.
// An empty value takes the empty form of the other value's kind.
func compareValues(a, b Value) int {
	if a.Kind == KindEmpty {
		a = emptyAs(b)
	}
	if b.Kind == KindEmpty {
		b = emptyAs(a)
	}
	if ra, rb := typeRank(a), typeRank(b); ra != rb {
		return cmp(ra, rb)
	}
	switch a.Kind {
	case KindNumber:
		return compareNumbers(a.Num, b.Num)
	case KindText:
		return compareFold(a.Text, b.Text)
	case KindBool:
		return cmp(boolInt(a.Bool), boolInt(b.Bool))
	}
	return 0
}

func emptyAs(other Value) Value {
	switch other.Kind {
	case KindText:
		return Text("")
	case KindBool:
		return Bool(false)
	}
	return Number(0)
}

func cmp(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
