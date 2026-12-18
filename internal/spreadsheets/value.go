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

// round15 rounds to 15 significant digits, the precision spreadsheets show,
// so binary rounding noise such as 0.1+0.2 does not leak into results.
func round15(n float64) float64 {
	if n == 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return n
	}
	result, err := strconv.ParseFloat(strconv.FormatFloat(n, 'g', 15, 64), 64)
	// Near MaxFloat64, rounding can push a finite input above the limit.
	if err != nil {
		return n
	}
	return result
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
	numberInput    = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?%?$`)
	groupedInput   = regexp.MustCompile(`^[+-]?\d{1,3}(,\d{3})+(\.\d*)?%?$`)
	isoDateInput   = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	excelEpochDays = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
)

// ParseNumber reads typed numeric text: plain or grouped digits, an optional
// exponent and percent sign, or an ISO date as a date serial number.
func ParseNumber(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	if match := isoDateInput.FindStringSubmatch(text); match != nil {
		return DateSerial(match[1], match[2], match[3])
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

// DateSerial converts a calendar date to a spreadsheet date serial: days
// since 1899-12-30.
func DateSerial(year, month, day string) (float64, bool) {
	y, _ := strconv.Atoi(year)
	m, _ := strconv.Atoi(month)
	d, _ := strconv.Atoi(day)
	date := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if y < 1900 || date.Year() != y || int(date.Month()) != m || date.Day() != d {
		return 0, false
	}
	// A time.Duration saturates for dates more than 292 years from the epoch.
	return float64(date.Unix()-excelEpochDays.Unix()) / 86400, true
}

// SerialDate converts a date serial back to an ISO date.
func SerialDate(serial float64) string {
	return excelEpochDays.AddDate(0, 0, int(math.Floor(serial))).Format("2006-01-02")
}

// ParseInput reads raw cell input that is not a formula.
func ParseInput(raw string) Value {
	if raw == "" {
		return Value{}
	}
	if strings.HasPrefix(raw, "'") {
		return Text(raw[1:])
	}
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "TRUE":
		return Bool(true)
	case "FALSE":
		return Bool(false)
	}
	if IsErrorValue(strings.TrimSpace(raw)) {
		return Error(strings.ToUpper(strings.TrimSpace(raw)))
	}
	if n, ok := ParseNumber(raw); ok {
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
		return cmpFloat(round15(a.Num), round15(b.Num))
	case KindText:
		return strings.Compare(strings.ToLower(a.Text), strings.ToLower(b.Text))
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
