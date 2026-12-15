package spreadsheets

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Date serial bounds matching Excel and frontend/src/lib/spreadsheets/format.ts:
// 1 is 1899-12-31 and 2958465 is 9999-12-31.
const (
	minDateSerial = 1
	maxDateSerial = 2958466 // exclusive
)

var pow10 = [11]int64{
	1,
	10,
	100,
	1_000,
	10_000,
	100_000,
	1_000_000,
	10_000_000,
	100_000_000,
	1_000_000_000,
	10_000_000_000,
}

// CurrencySymbol returns the display prefix for a currency code or symbol:
// "MVR " by default (and for MVR), "$" for USD, or "<symbol> " otherwise.
// Matches currencySymbol in frontend/src/lib/spreadsheets/format.ts and
// NumberFormatCode in xlsx_write.go.
func CurrencySymbol(currency string) string {
	symbol := strings.TrimSpace(currency)
	switch strings.ToUpper(symbol) {
	case "", "MVR":
		return "MVR "
	case "USD":
		return "$"
	}
	return symbol + " "
}

// FormatValue formats an evaluated Value according to a cell Style's number
// format, matching frontend/src/lib/spreadsheets/format.ts.
func FormatValue(v Value, style Style) string {
	switch v.Kind {
	case KindEmpty:
		return ""
	case KindText, KindError:
		return v.Text
	case KindBool:
		if v.Bool {
			return "TRUE"
		}
		return "FALSE"
	case KindNumber:
		return formatNumberValue(v.Num, style)
	}
	return ""
}

func formatNumberValue(n float64, style Style) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return strconv.FormatFloat(n, 'g', -1, 64)
	}
	format := strings.ToLower(strings.TrimSpace(style.Format))
	if format == "" || format == "general" {
		return NumberText(n)
	}
	decimals := 2
	if style.Decimals != nil {
		decimals = max(0, min(10, *style.Decimals))
	}
	switch format {
	case "number":
		text, nonZero := formatMagnitude(math.Abs(n), decimals, true)
		if n < 0 && nonZero {
			return "-" + text
		}
		return text
	case "percent":
		scaled := n * 100
		if math.IsNaN(scaled) || math.IsInf(scaled, 0) {
			return strconv.FormatFloat(scaled, 'g', -1, 64) + "%"
		}
		text, nonZero := formatMagnitude(math.Abs(scaled), decimals, false)
		if scaled < 0 && nonZero {
			return "-" + text + "%"
		}
		return text + "%"
	case "currency":
		text, nonZero := formatMagnitude(math.Abs(n), decimals, true)
		prefix := ""
		if n < 0 && nonZero {
			prefix = "-"
		}
		return prefix + CurrencySymbol(style.Currency) + text
	case "date":
		if n >= minDateSerial && n < maxDateSerial {
			return SerialDate(n)
		}
		return NumberText(n)
	}
	return NumberText(n)
}

// FormatCell evaluates cell on sheet and formats the result using the cell's
// stored Style. Out-of-bounds evaluators, sheets, or cells return "".
func FormatCell(e *Evaluator, sheet int, cell Cell) string {
	if e == nil || e.wb == nil || sheet < 0 || sheet >= len(e.wb.Sheets) {
		return ""
	}
	s := e.wb.Sheets[sheet]
	if s == nil || cell.Row < 0 || cell.Col < 0 || cell.Row >= MaxRows || cell.Col >= MaxColumns {
		return ""
	}
	var style Style
	if s.Styles != nil {
		style = s.Styles[cell.String()]
	}
	return FormatValue(e.Value(sheet, cell), style)
}

// FormatNumberWithSpec formats a numeric value using a mail-merge field format
// specification so callers reuse the spreadsheet display formatter.
//
// Supported specs:
//   - "general"
//   - "number" or "number:<decimals>" (e.g., "number:0", "number:2")
//   - "percent" or "percent:<decimals>" (e.g., "percent:0", "percent:1")
//   - "currency", "currency:<symbol>", or "currency:<symbol>:<decimals>"
//     (e.g., "currency:MVR", "currency:USD", "currency:EUR:0")
//   - "date" or "date:iso"
//
// Returns ("", false) when formatSpec is empty or not a recognized numeric
// specification.
func FormatNumberWithSpec(num float64, formatSpec string) (string, bool) {
	spec := strings.TrimSpace(formatSpec)
	if spec == "" {
		return "", false
	}
	kind, arg, hasArg := strings.Cut(spec, ":")
	kind = strings.ToLower(strings.TrimSpace(kind))
	arg = strings.TrimSpace(arg)

	switch kind {
	case "general":
		if hasArg {
			return "", false
		}
		return FormatValue(Number(num), Style{Format: "general"}), true
	case "number", "percent":
		style := Style{Format: kind}
		if hasArg {
			d, ok := parseSpecDecimals(arg)
			if !ok {
				return "", false
			}
			style.Decimals = &d
		}
		return FormatValue(Number(num), style), true
	case "currency":
		style := Style{Format: "currency"}
		if hasArg {
			sym, decStr, hasDec := strings.Cut(arg, ":")
			sym = strings.TrimSpace(sym)
			if sym == "" {
				return "", false
			}
			style.Currency = sym
			if hasDec {
				d, ok := parseSpecDecimals(strings.TrimSpace(decStr))
				if !ok {
					return "", false
				}
				style.Decimals = &d
			}
		}
		return FormatValue(Number(num), style), true
	case "date":
		if hasArg && !strings.EqualFold(arg, "iso") {
			return "", false
		}
		return FormatValue(Number(num), Style{Format: "date"}), true
	}
	return "", false
}

func parseSpecDecimals(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	d, err := strconv.Atoi(s)
	if err != nil || d < 0 {
		return 0, false
	}
	return min(10, d), true
}

// formatMagnitude formats abs (>= 0) with fixed decimals (0..10) and optional
// thousands grouping, reporting whether the rounded value is non-zero.
func formatMagnitude(abs float64, decimals int, group bool) (text string, nonZero bool) {
	whole, frac, nonZero := fixedAbs(abs, decimals)
	if group {
		whole = insertCommas(whole)
	}
	if frac != "" {
		return whole + "." + frac, nonZero
	}
	return whole, nonZero
}

// fixedAbs rounds abs (>= 0) to decimals places (0..10) using half-away-from-zero
// rounding on the exact IEEE 754 float64 value, matching JS Number.prototype.toFixed.
func fixedAbs(abs float64, decimals int) (whole, frac string, nonZero bool) {
	r := new(big.Rat).SetFloat64(abs)
	if r == nil {
		return strconv.FormatFloat(abs, 'g', -1, 64), "", abs != 0
	}
	num := new(big.Int).Mul(r.Num(), big.NewInt(pow10[decimals]))
	denom := r.Denom()
	q, rem := new(big.Int).QuoRem(num, denom, new(big.Int))
	if new(big.Int).Lsh(rem, 1).Cmp(denom) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	nonZero = q.Sign() != 0
	digits := q.String()
	if decimals == 0 {
		return digits, "", nonZero
	}
	if len(digits) <= decimals {
		digits = strings.Repeat("0", decimals-len(digits)+1) + digits
	}
	split := len(digits) - decimals
	return digits[:split], digits[split:], nonZero
}

func insertCommas(digits string) string {
	n := len(digits)
	if n <= 3 {
		return digits
	}
	var b strings.Builder
	b.Grow(n + (n-1)/3)
	rem := n % 3
	if rem > 0 {
		b.WriteString(digits[:rem])
	}
	for i := rem; i < n; i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}
