package spreadsheets

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	shortMonthNames = [13]string{"", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	fullMonthNames  = [13]string{"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	shortDayNames   = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	fullDayNames    = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
)

// splitFormatSections splits an Excel format string on unquoted, unescaped ';'.
func splitFormatSections(fmtStr string) []string {
	var sections []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(fmtStr); i++ {
		ch := fmtStr[i]
		if ch == '\\' && !inQuote && i+1 < len(fmtStr) {
			cur.WriteByte(ch)
			i++
			cur.WriteByte(fmtStr[i])
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			cur.WriteByte(ch)
			continue
		}
		if ch == ';' && !inQuote {
			sections = append(sections, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	sections = append(sections, cur.String())
	return sections
}

// stripFormatBrackets removes bracketed color/locale codes like [Red] or [$-409],
// preserving elapsed time tokens [h], [hh], [m], [mm], [s], [ss].
func stripFormatBrackets(sec string) string {
	var out strings.Builder
	inQuote := false
	for i := 0; i < len(sec); i++ {
		ch := sec[i]
		if ch == '\\' && !inQuote && i+1 < len(sec) {
			out.WriteByte(ch)
			i++
			out.WriteByte(sec[i])
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			out.WriteByte(ch)
			continue
		}
		if ch == '[' && !inQuote {
			end := strings.IndexByte(sec[i+1:], ']')
			if end >= 0 {
				inner := sec[i+1 : i+1+end]
				low := strings.ToLower(inner)
				if low == "h" || low == "hh" || low == "m" || low == "mm" || low == "s" || low == "ss" {
					out.WriteString(sec[i : i+2+end])
				}
				i += end + 1
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}

type fmtToken struct {
	kind string // "lit", "code", "elapsed"
	text string
}

func tokenizeDateFormat(sec string) ([]fmtToken, bool) {
	var tokens []fmtToken
	hasDateTime := false
	i := 0
	for i < len(sec) {
		ch := sec[i]
		if ch == '"' {
			j := i + 1
			for j < len(sec) && sec[j] != '"' {
				j++
			}
			tokens = append(tokens, fmtToken{"lit", sec[i+1 : j]})
			if j < len(sec) {
				i = j + 1
			} else {
				i = j
			}
			continue
		}
		if ch == '\\' && i+1 < len(sec) {
			tokens = append(tokens, fmtToken{"lit", sec[i+1 : i+2]})
			i += 2
			continue
		}
		if ch == '_' && i+1 < len(sec) {
			tokens = append(tokens, fmtToken{"lit", " "})
			i += 2
			continue
		}
		if ch == '*' && i+1 < len(sec) {
			i += 2
			continue
		}
		if ch == '[' {
			end := strings.IndexByte(sec[i+1:], ']')
			if end >= 0 {
				inner := strings.ToLower(sec[i+1 : i+1+end])
				if inner == "h" || inner == "hh" || inner == "m" || inner == "mm" || inner == "s" || inner == "ss" {
					tokens = append(tokens, fmtToken{"elapsed", inner})
					hasDateTime = true
					i += end + 2
					continue
				}
			}
		}
		// AM/PM or A/P
		rest := strings.ToUpper(sec[i:])
		if strings.HasPrefix(rest, "AM/PM") {
			tokens = append(tokens, fmtToken{"code", "AM/PM"})
			hasDateTime = true
			i += 5
			continue
		}
		if strings.HasPrefix(rest, "A/P") {
			tokens = append(tokens, fmtToken{"code", "A/P"})
			hasDateTime = true
			i += 3
			continue
		}
		low := ch
		if low >= 'A' && low <= 'Z' {
			low += 'a' - 'A'
		}
		if low == 'y' || low == 'm' || low == 'd' || low == 'h' || low == 's' {
			j := i + 1
			for j < len(sec) {
				c := sec[j]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				if c != low {
					break
				}
				j++
			}
			code := strings.ToLower(sec[i:j])
			tokens = append(tokens, fmtToken{"code", code})
			hasDateTime = true
			i = j
			continue
		}
		tokens = append(tokens, fmtToken{"lit", sec[i : i+1]})
		i++
	}
	return tokens, hasDateTime
}

func isNumericSection(sec string) bool {
	inQuote := false
	for i := 0; i < len(sec); i++ {
		ch := sec[i]
		if ch == '\\' && !inQuote && i+1 < len(sec) {
			i++
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '0' || ch == '#' || ch == '?') {
			return true
		}
	}
	return false
}

func formatTextSection(sec, text string) string {
	var out strings.Builder
	inQuote := false
	for i := 0; i < len(sec); i++ {
		ch := sec[i]
		if ch == '\\' && !inQuote && i+1 < len(sec) {
			i++
			out.WriteByte(sec[i])
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && ch == '@' {
			out.WriteString(text)
			continue
		}
		if !inQuote && ch == '_' && i+1 < len(sec) {
			out.WriteByte(' ')
			i++
			continue
		}
		if !inQuote && ch == '*' && i+1 < len(sec) {
			i++
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func formatDateTimeSection(serial float64, sec string, date1904 bool) (string, bool) {
	y, mo, d, ok := serialToYMD(serial, date1904)
	if !ok {
		return "", false
	}
	h, mi, s, ok := serialToHMS(serial)
	if !ok {
		return "", false
	}
	tokens, _ := tokenizeDateFormat(sec)
	hasAMPM := false
	for _, tok := range tokens {
		if tok.kind == "code" && (tok.text == "AM/PM" || tok.text == "A/P") {
			hasAMPM = true
			break
		}
	}
	dow0 := serialDow0(int(math.Floor(serial)), date1904)
	totalDays := int(math.Floor(serial))
	totalHours := totalDays*24 + h
	totalMins := totalHours*60 + mi
	totalSecs := totalMins*60 + s

	// Determine whether each m/mm token is minute vs month.
	isMinute := make([]bool, len(tokens))
	for i, tok := range tokens {
		if tok.kind != "code" || (tok.text != "m" && tok.text != "mm") {
			continue
		}
		// Look backward for last non-literal token.
		for j := i - 1; j >= 0; j-- {
			if tokens[j].kind == "lit" {
				continue
			}
			if (tokens[j].kind == "code" || tokens[j].kind == "elapsed") && strings.HasPrefix(tokens[j].text, "h") {
				isMinute[i] = true
			}
			break
		}
		if !isMinute[i] {
			// Look forward for next non-literal token.
			for j := i + 1; j < len(tokens); j++ {
				if tokens[j].kind == "lit" {
					continue
				}
				if (tokens[j].kind == "code" || tokens[j].kind == "elapsed") && strings.HasPrefix(tokens[j].text, "s") {
					isMinute[i] = true
				}
				break
			}
		}
	}

	var out strings.Builder
	for i, tok := range tokens {
		switch tok.kind {
		case "lit":
			out.WriteString(tok.text)
		case "elapsed":
			switch tok.text {
			case "h":
				out.WriteString(strconv.Itoa(totalHours))
			case "hh":
				out.WriteString(fmt.Sprintf("%02d", totalHours))
			case "m":
				out.WriteString(strconv.Itoa(totalMins))
			case "mm":
				out.WriteString(fmt.Sprintf("%02d", totalMins))
			case "s":
				out.WriteString(strconv.Itoa(totalSecs))
			case "ss":
				out.WriteString(fmt.Sprintf("%02d", totalSecs))
			}
		case "code":
			switch tok.text {
			case "AM/PM":
				if h < 12 {
					out.WriteString("AM")
				} else {
					out.WriteString("PM")
				}
			case "A/P":
				if h < 12 {
					out.WriteString("A")
				} else {
					out.WriteString("P")
				}
			default:
				switch tok.text[0] {
				case 'y':
					if len(tok.text) <= 2 {
						out.WriteString(fmt.Sprintf("%02d", y%100))
					} else {
						out.WriteString(fmt.Sprintf("%04d", y))
					}
				case 'm':
					if isMinute[i] {
						if len(tok.text) == 1 {
							out.WriteString(strconv.Itoa(mi))
						} else {
							out.WriteString(fmt.Sprintf("%02d", mi))
						}
					} else {
						switch len(tok.text) {
						case 1:
							out.WriteString(strconv.Itoa(mo))
						case 2:
							out.WriteString(fmt.Sprintf("%02d", mo))
						case 3:
							out.WriteString(shortMonthNames[mo])
						case 4:
							out.WriteString(fullMonthNames[mo])
						default:
							out.WriteByte(fullMonthNames[mo][0])
						}
					}
				case 'd':
					switch len(tok.text) {
					case 1:
						out.WriteString(strconv.Itoa(d))
					case 2:
						out.WriteString(fmt.Sprintf("%02d", d))
					case 3:
						out.WriteString(shortDayNames[dow0])
					default:
						out.WriteString(fullDayNames[dow0])
					}
				case 'h':
					hv := h
					if hasAMPM {
						hv = h % 12
						if hv == 0 {
							hv = 12
						}
					}
					if len(tok.text) == 1 {
						out.WriteString(strconv.Itoa(hv))
					} else {
						out.WriteString(fmt.Sprintf("%02d", hv))
					}
				case 's':
					if len(tok.text) == 1 {
						out.WriteString(strconv.Itoa(s))
					} else {
						out.WriteString(fmt.Sprintf("%02d", s))
					}
				}
			}
		}
	}
	return out.String(), true
}

// fixedAbsN rounds abs (>= 0) to decimals places (0..20) half away from zero on
// the exact IEEE 754 float64 value, matching JS Number.prototype.toFixed.
func fixedAbsN(abs float64, decimals int) (whole, frac string, nonZero bool) {
	if decimals <= 10 {
		return fixedAbs(abs, decimals)
	}
	r := new(big.Rat).SetFloat64(abs)
	if r == nil {
		return strconv.FormatFloat(abs, 'g', -1, 64), "", abs != 0
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	num := new(big.Int).Mul(r.Num(), scale)
	denom := r.Denom()
	q, rem := new(big.Int).QuoRem(num, denom, new(big.Int))
	if new(big.Int).Lsh(rem, 1).Cmp(denom) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	nonZero = q.Sign() != 0
	digits := q.String()
	if len(digits) <= decimals {
		digits = strings.Repeat("0", decimals-len(digits)+1) + digits
	}
	split := len(digits) - decimals
	return digits[:split], digits[split:], nonZero
}

func formatNumericSection(n float64, sec string, addMinus bool) string {
	// Parse section into prefix, number pattern, suffix (and count unquoted '%').
	type part struct {
		isPlaceholder bool // '0', '#', '?', '.', ','
		ch            byte
		lit           string
	}
	var parts []part
	pctCount := 0
	for i := 0; i < len(sec); i++ {
		ch := sec[i]
		if ch == '"' {
			j := i + 1
			for j < len(sec) && sec[j] != '"' {
				j++
			}
			parts = append(parts, part{lit: sec[i+1 : j]})
			if j < len(sec) {
				i = j
			} else {
				i = j - 1
			}
			continue
		}
		if ch == '\\' && i+1 < len(sec) {
			parts = append(parts, part{lit: sec[i+1 : i+2]})
			i++
			continue
		}
		if ch == '_' && i+1 < len(sec) {
			parts = append(parts, part{lit: " "})
			i++
			continue
		}
		if ch == '*' && i+1 < len(sec) {
			i++
			continue
		}
		if ch == '%' {
			pctCount++
			parts = append(parts, part{lit: "%"})
			continue
		}
		if ch == '0' || ch == '#' || ch == '?' || ch == '.' || ch == ',' {
			parts = append(parts, part{isPlaceholder: true, ch: ch})
			continue
		}
		parts = append(parts, part{lit: string(ch)})
	}

	// Find span of numeric placeholders (first 0/#/?/. to last 0/#/?/./,).
	firstIdx, lastIdx := -1, -1
	for i, p := range parts {
		if p.isPlaceholder && (p.ch == '0' || p.ch == '#' || p.ch == '?' || p.ch == '.') {
			if firstIdx < 0 {
				firstIdx = i
			}
			lastIdx = i
		}
	}
	if firstIdx < 0 {
		var out strings.Builder
		for _, p := range parts {
			if p.isPlaceholder {
				out.WriteByte(p.ch)
			} else {
				out.WriteString(p.lit)
			}
		}
		return out.String()
	}

	// Trailing scaling commas immediately after lastIdx.
	scaleCommas := 0
	endIdx := lastIdx
	for endIdx+1 < len(parts) && parts[endIdx+1].isPlaceholder && parts[endIdx+1].ch == ',' {
		scaleCommas++
		endIdx++
	}

	var prefix, suffix strings.Builder
	for i := 0; i < firstIdx; i++ {
		if parts[i].isPlaceholder {
			prefix.WriteByte(parts[i].ch)
		} else {
			prefix.WriteString(parts[i].lit)
		}
	}
	for i := endIdx + 1; i < len(parts); i++ {
		if parts[i].isPlaceholder {
			suffix.WriteByte(parts[i].ch)
		} else {
			suffix.WriteString(parts[i].lit)
		}
	}

	// Inspect placeholders between firstIdx..lastIdx.
	dotIdx := -1
	for i := firstIdx; i <= lastIdx; i++ {
		if parts[i].isPlaceholder && parts[i].ch == '.' {
			dotIdx = i
			break
		}
	}
	intEnd := lastIdx
	if dotIdx >= 0 {
		intEnd = dotIdx - 1
	}

	minInt := 0
	hasGroup := false
	for i := firstIdx; i <= intEnd; i++ {
		if !parts[i].isPlaceholder {
			continue
		}
		switch parts[i].ch {
		case '0':
			minInt++
		case ',':
			hasGroup = true
		}
	}
	var fracSlots []byte
	if dotIdx >= 0 {
		for i := dotIdx + 1; i <= lastIdx; i++ {
			if parts[i].isPlaceholder && (parts[i].ch == '0' || parts[i].ch == '#' || parts[i].ch == '?') {
				fracSlots = append(fracSlots, parts[i].ch)
			}
		}
	}

	scaled := math.Abs(n)
	for i := 0; i < pctCount; i++ {
		scaled *= 100
	}
	for i := 0; i < scaleCommas; i++ {
		scaled /= 1000
	}

	decPlaces := len(fracSlots)
	if decPlaces > 20 {
		decPlaces = 20
	}
	whole, frac, nonZero := fixedAbsN(scaled, decPlaces)

	// Trim leading zero if value's integer part is 0 and minInt == 0.
	if whole == "0" && minInt == 0 {
		whole = ""
	} else if len(whole) < minInt {
		whole = strings.Repeat("0", minInt-len(whole)) + whole
	}
	if hasGroup && len(whole) > 3 {
		whole = insertCommas(whole)
	}

	// Trim trailing zeros for '#' slots in fraction.
	if decPlaces > 0 {
		keep := len(frac)
		for keep > 0 && keep <= len(fracSlots) && fracSlots[keep-1] == '#' && frac[keep-1] == '0' {
			keep--
		}
		frac = frac[:keep]
	}

	signStr := ""
	if addMinus && n < 0 && nonZero {
		signStr = "-"
	}
	var out strings.Builder
	out.WriteString(signStr)
	out.WriteString(prefix.String())
	out.WriteString(whole)
	if frac != "" {
		out.WriteByte('.')
		out.WriteString(frac)
	}
	out.WriteString(suffix.String())
	return out.String()
}

func formatExcelText(v Value, fmtStr string, date1904 bool) (string, bool) {
	if fmtStr == "" {
		return "", true
	}
	sections := splitFormatSections(fmtStr)
	if v.Kind == KindBool {
		return v.String(), true
	}
	if v.Kind == KindText {
		if len(sections) >= 4 {
			return formatTextSection(stripFormatBrackets(sections[3]), v.Text), true
		}
		sec0 := stripFormatBrackets(sections[0])
		if strings.Contains(sec0, "@") && !isNumericSection(sec0) {
			return formatTextSection(sec0, v.Text), true
		}
		// Excel attempts to parse text as number or date if format is numeric/date.
		if parsed, ok := parseValueText(v.Text, date1904); ok {
			v = Number(parsed)
		} else {
			return v.Text, true
		}
	}
	n := 0.0
	if v.Kind == KindNumber {
		n = v.Num
	}
	secIdx := 0
	addMinus := false
	switch len(sections) {
	case 1:
		secIdx = 0
		addMinus = n < 0
	case 2:
		if n < 0 {
			secIdx = 1
		}
	default:
		if n < 0 {
			secIdx = 1
		} else if n == 0 {
			secIdx = 2
		}
	}
	sec := stripFormatBrackets(sections[secIdx])
	if strings.EqualFold(strings.TrimSpace(sec), "General") {
		if addMinus {
			return NumberText(n), true
		}
		return NumberText(math.Abs(n)), true
	}
	if strings.Contains(sec, "@") && !isNumericSection(sec) {
		return formatTextSection(sec, NumberText(n)), true
	}
	if isNumericSection(sec) {
		return formatNumericSection(n, sec, addMinus), true
	}
	if _, hasDT := tokenizeDateFormat(sec); hasDT {
		return formatDateTimeSection(n, sec, date1904)
	}
	// Literal-only format section.
	return formatTextSection(sec, ""), true
}

func parseValueText(raw string, date1904 bool) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if n, ok := ParseNumber(s); ok {
		// Re-interpret ISO date in 1904 system if needed.
		if date1904 && len(s) == 10 && s[4] == '-' && s[7] == '-' {
			if ds, ok2 := parseDateOnly(s, true); ok2 {
				return ds, true
			}
		}
		return n, true
	}
	// Try currency / parenthesized negative / percent numeric strings.
	work := s
	neg := false
	if strings.HasPrefix(work, "(") && strings.HasSuffix(work, ")") && len(work) > 2 {
		neg = true
		work = strings.TrimSpace(work[1 : len(work)-1])
	}
	// Leading sign before currency (e.g. -$1,234.50)
	if !neg && strings.HasPrefix(work, "-") {
		neg = true
		work = strings.TrimSpace(work[1:])
	} else if !neg && strings.HasPrefix(work, "+") {
		work = strings.TrimSpace(work[1:])
	}
	// Strip known currency symbols (prefix or suffix)
	stripCurrency := func(str string) string {
		for _, sym := range []string{"MVR", "USD", "EUR", "GBP", "$", "€", "£", "¥"} {
			if len(str) >= len(sym) && strings.EqualFold(str[:len(sym)], sym) {
				return strings.TrimSpace(str[len(sym):])
			}
			if len(str) >= len(sym) && strings.EqualFold(str[len(str)-len(sym):], sym) {
				return strings.TrimSpace(str[:len(str)-len(sym)])
			}
		}
		return str
	}
	work2 := stripCurrency(work)
	if work2 != work {
		work = work2
		// Allow sign after currency (e.g. $-100) only if not already negated.
		if !neg && strings.HasPrefix(work, "-") {
			neg = true
			work = strings.TrimSpace(work[1:])
		} else if !neg && strings.HasPrefix(work, "+") {
			work = strings.TrimSpace(work[1:])
		}
	}
	if work != "" && (work[0] >= '0' && work[0] <= '9' || work[0] == '.') {
		if n, ok := ParseNumber(work); ok {
			if neg {
				n = -n
			}
			return n, true
		}
	}
	// Fall back to date/time parser.
	if ser, ok := parseDateTimeText(s, date1904); ok {
		return ser, true
	}
	return 0, false
}

// ------------------------------------------------------------ Text Functions

func fnText(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind == KindError {
		return scalar(v)
	}
	fmtStr, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	out, ok := formatExcelText(v, fmtStr, e.date1904)
	if !ok {
		return fail(ErrValue)
	}
	if utf8.RuneCountInString(out) > MaxCellText {
		return fail(ErrValue)
	}
	return scalar(Text(out))
}

func fnValue(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	switch v.Kind {
	case KindError:
		return scalar(v)
	case KindNumber:
		return scalar(v)
	case KindEmpty:
		return scalar(Number(0))
	case KindBool:
		return fail(ErrValue)
	case KindText:
		n, ok := parseValueText(v.Text, e.date1904)
		if !ok {
			return fail(ErrValue)
		}
		return scalar(numberResult(n))
	}
	return fail(ErrValue)
}

func fnTextJoin(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, -1) {
		return fail(ErrValue)
	}
	delim, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	ignoreVal := e.scalarOf(sheet, args[1])
	if ignoreVal.Kind == KindError {
		return scalar(ignoreVal)
	}
	ignoreEmpty, failure := toBool(ignoreVal)
	if failure != nil {
		return scalar(*failure)
	}
	delimRunes := utf8.RuneCountInString(delim)
	var out strings.Builder
	totalRunes := 0
	first := true
	appendItem := func(s string) bool {
		if ignoreEmpty && s == "" {
			return true
		}
		addRunes := utf8.RuneCountInString(s)
		if !first {
			addRunes += delimRunes
		}
		if totalRunes+addRunes > MaxCellText {
			return false
		}
		if !first {
			out.WriteString(delim)
		}
		out.WriteString(s)
		totalRunes += addRunes
		first = false
		return true
	}
	for _, arg := range args[2:] {
		op := e.eval(sheet, arg)
		if op.lambda != nil {
			return fail(ErrValue)
		}
		if op.arr != nil {
			for _, v := range op.arr.cells {
				if v.Kind == KindError {
					return scalar(v)
				}
				if !appendItem(v.String()) {
					return fail(ErrValue)
				}
			}
			continue
		}
		if op.isRange {
			if ignoreEmpty {
				var errVal *Value
				overflow := false
				op.rng.each(e, func(v Value) bool {
					if v.Kind == KindError {
						cp := v
						errVal = &cp
						return false
					}
					if !appendItem(v.String()) {
						overflow = true
						return false
					}
					return true
				})
				if errVal != nil {
					return scalar(*errVal)
				}
				if overflow {
					return fail(ErrValue)
				}
			} else {
				rows, cols := op.rng.rows(), op.rng.cols()
				if int64(rows)*int64(cols) > MaxCellText+1 && delimRunes > 0 {
					return fail(ErrValue)
				}
				for r := 0; r < rows; r++ {
					for c := 0; c < cols; c++ {
						v := op.rng.at(e, r, c)
						if v.Kind == KindError {
							return scalar(v)
						}
						if !appendItem(v.String()) {
							return fail(ErrValue)
						}
					}
				}
			}
			continue
		}
		if op.value.Kind == KindError {
			return op
		}
		if !appendItem(op.value.String()) {
			return fail(ErrValue)
		}
	}
	return scalar(Text(out.String()))
}

func fnLower(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Text(strings.ToLower(s)))
}

func fnUpper(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Text(strings.ToUpper(s)))
}

func fnProper(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	var out strings.Builder
	out.Grow(len(s))
	inWord := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			if !inWord {
				out.WriteRune(unicode.ToUpper(r))
				inWord = true
			} else {
				out.WriteRune(unicode.ToLower(r))
			}
		} else {
			out.WriteRune(r)
			inWord = false
		}
	}
	return scalar(Text(out.String()))
}

func fnFind(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	needle, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	haystack, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	startNum := 1
	if len(args) == 3 && !isEmptyASTNode(args[2]) {
		sf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		startNum = int(math.Floor(sf))
	}
	hRunes := []rune(haystack)
	nRunes := []rune(needle)
	if startNum < 1 || startNum > len(hRunes)+1 {
		return fail(ErrValue)
	}
	if len(nRunes) == 0 {
		return scalar(Number(float64(startNum)))
	}
	for i := startNum - 1; i+len(nRunes) <= len(hRunes); i++ {
		matched := true
		for j := range nRunes {
			if hRunes[i+j] != nRunes[j] {
				matched = false
				break
			}
		}
		if matched {
			return scalar(Number(float64(i + 1)))
		}
	}
	return fail(ErrValue)
}

func compileSearchWildcard(pattern string) *regexp.Regexp {
	var out strings.Builder
	out.WriteString("(?is)")
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; {
		case r == '~' && i+1 < len(runes):
			i++
			out.WriteString(regexp.QuoteMeta(string(runes[i])))
		case r == '*':
			out.WriteString(".*")
		case r == '?':
			out.WriteString(".")
		default:
			out.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	return regexp.MustCompile(out.String())
}

func fnSearch(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	needle, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	haystack, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	startNum := 1
	if len(args) == 3 && !isEmptyASTNode(args[2]) {
		sf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		startNum = int(math.Floor(sf))
	}
	hRunes := []rune(haystack)
	if startNum < 1 || startNum > len(hRunes)+1 {
		return fail(ErrValue)
	}
	if needle == "" {
		return scalar(Number(float64(startNum)))
	}
	sub := string(hRunes[startNum-1:])
	re := compileSearchWildcard(needle)
	loc := re.FindStringIndex(sub)
	if loc == nil {
		return fail(ErrValue)
	}
	offset := utf8.RuneCountInString(sub[:loc[0]])
	return scalar(Number(float64(startNum + offset)))
}

func fnSubstitute(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 4) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	oldText, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	newText, failure := textArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	if len(args) == 4 && !isEmptyASTNode(args[3]) {
		instF, failure := numberArg(e, sheet, args[3])
		if failure != nil {
			return scalar(*failure)
		}
		inst := int(math.Trunc(instF))
		if inst < 1 {
			return fail(ErrValue)
		}
		if oldText == "" {
			return scalar(Text(s))
		}
		pos := 0
		count := 0
		for {
			idx := strings.Index(s[pos:], oldText)
			if idx < 0 {
				return scalar(Text(s))
			}
			count++
			if count == inst {
				res := s[:pos+idx] + newText + s[pos+idx+len(oldText):]
				if utf8.RuneCountInString(res) > MaxCellText {
					return fail(ErrValue)
				}
				return scalar(Text(res))
			}
			pos += idx + len(oldText)
		}
	}
	if oldText == "" {
		return scalar(Text(s))
	}
	// Check output length before allocating huge output.
	occurrences := strings.Count(s, oldText)
	if occurrences == 0 {
		return scalar(Text(s))
	}
	finalRunes := utf8.RuneCountInString(s) + occurrences*(utf8.RuneCountInString(newText)-utf8.RuneCountInString(oldText))
	if finalRunes > MaxCellText {
		return fail(ErrValue)
	}
	return scalar(Text(strings.ReplaceAll(s, oldText, newText)))
}

func fnReplace(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 4, 4) {
		return fail(ErrValue)
	}
	oldText, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	startF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	numF, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	newText, failure := textArg(e, sheet, args[3])
	if failure != nil {
		return scalar(*failure)
	}
	startNum := int(math.Floor(startF))
	numChars := int(math.Floor(numF))
	if startNum < 1 || numChars < 0 {
		return fail(ErrValue)
	}
	runes := []rune(oldText)
	newRunes := []rune(newText)
	from := min(startNum-1, len(runes))
	to := min(from+numChars, len(runes))
	if from+len(newRunes)+(len(runes)-to) > MaxCellText {
		return fail(ErrValue)
	}
	out := make([]rune, 0, from+len(newRunes)+(len(runes)-to))
	out = append(out, runes[:from]...)
	out = append(out, newRunes...)
	out = append(out, runes[to:]...)
	return scalar(Text(string(out)))
}

func fnRept(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	nF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if nF < 0 || math.IsNaN(nF) || math.IsInf(nF, 0) {
		return fail(ErrValue)
	}
	count := int(math.Floor(nF))
	if count == 0 || s == "" {
		return scalar(Text(""))
	}
	rLen := utf8.RuneCountInString(s)
	if int64(rLen)*int64(count) > MaxCellText {
		return fail(ErrValue)
	}
	return scalar(Text(strings.Repeat(s, count)))
}

func computeSplit(s, delim string, splitByEach, removeEmpty bool) []string {
	var raw []string
	if splitByEach {
		delimSet := map[rune]struct{}{}
		for _, r := range delim {
			delimSet[r] = struct{}{}
		}
		var cur strings.Builder
		for _, r := range s {
			if _, ok := delimSet[r]; ok {
				raw = append(raw, cur.String())
				cur.Reset()
			} else {
				cur.WriteRune(r)
			}
		}
		raw = append(raw, cur.String())
	} else {
		raw = strings.Split(s, delim)
	}
	if !removeEmpty {
		return raw
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func fnSplit(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 4) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	delim, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if delim == "" {
		return fail(ErrValue)
	}
	splitByEach := true
	if len(args) >= 3 && !isEmptyASTNode(args[2]) {
		v := e.scalarOf(sheet, args[2])
		if v.Kind == KindError {
			return scalar(v)
		}
		splitByEach, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}
	removeEmpty := true
	if len(args) == 4 && !isEmptyASTNode(args[3]) {
		v := e.scalarOf(sheet, args[3])
		if v.Kind == KindError {
			return scalar(v)
		}
		removeEmpty, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}
	parts := computeSplit(s, delim, splitByEach, removeEmpty)
	if len(parts) == 0 {
		return scalar(Text(""))
	}
	if err := checkArrayBounds(1, len(parts)); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, len(parts))
	for i, p := range parts {
		cells[i] = Text(p)
	}
	return arrayOperand(1, len(parts), cells)
}

func splitByDelim(s, delim string, caseInsensitive bool) []string {
	if delim == "" {
		return []string{s}
	}
	if !caseInsensitive {
		return strings.Split(s, delim)
	}
	sRunes := []rune(s)
	dRunes := []rune(strings.ToLower(delim))
	dLen := len(dRunes)
	var out []string
	start := 0
	for i := 0; i+dLen <= len(sRunes); {
		matched := true
		for j := 0; j < dLen; j++ {
			if unicode.ToLower(sRunes[i+j]) != dRunes[j] {
				matched = false
				break
			}
		}
		if matched {
			out = append(out, string(sRunes[start:i]))
			i += dLen
			start = i
		} else {
			i++
		}
	}
	out = append(out, string(sRunes[start:]))
	return out
}

func computeTextSplit(s, colDelim, rowDelim string, ignoreEmpty, caseInsensitive bool, padWith Value) [][]Value {
	rawRows := []string{s}
	if rowDelim != "" {
		rawRows = splitByDelim(s, rowDelim, caseInsensitive)
	}
	var matrix [][]Value
	maxCols := 0
	for _, rr := range rawRows {
		if ignoreEmpty && rr == "" && rowDelim != "" {
			continue
		}
		var cols []string
		if colDelim != "" {
			cols = splitByDelim(rr, colDelim, caseInsensitive)
		} else {
			cols = []string{rr}
		}
		var rowVals []Value
		for _, c := range cols {
			if ignoreEmpty && c == "" {
				continue
			}
			rowVals = append(rowVals, Text(c))
		}
		if ignoreEmpty && len(rowVals) == 0 {
			continue
		}
		if len(rowVals) > maxCols {
			maxCols = len(rowVals)
		}
		matrix = append(matrix, rowVals)
	}
	for i := range matrix {
		for len(matrix[i]) < maxCols {
			matrix[i] = append(matrix[i], padWith)
		}
	}
	return matrix
}

func fnTextSplit(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 6) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	colDelim := ""
	if !isEmptyASTNode(args[1]) {
		colDelim, failure = textArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
	}
	rowDelim := ""
	if len(args) >= 3 && !isEmptyASTNode(args[2]) {
		rowDelim, failure = textArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
	}
	if colDelim == "" && rowDelim == "" {
		return fail(ErrValue)
	}
	ignoreEmpty := false
	if len(args) >= 4 && !isEmptyASTNode(args[3]) {
		v := e.scalarOf(sheet, args[3])
		if v.Kind == KindError {
			return scalar(v)
		}
		ignoreEmpty, failure = toBool(v)
		if failure != nil {
			return scalar(*failure)
		}
	}
	matchMode := 0
	if len(args) >= 5 && !isEmptyASTNode(args[4]) {
		mf, failure := numberArg(e, sheet, args[4])
		if failure != nil {
			return scalar(*failure)
		}
		matchMode = int(math.Trunc(mf))
		if matchMode != 0 && matchMode != 1 {
			return fail(ErrValue)
		}
	}
	padWith := Error(ErrNA)
	if len(args) == 6 && !isEmptyASTNode(args[5]) {
		padWith = e.scalarOf(sheet, args[5])
	}
	matrix := computeTextSplit(s, colDelim, rowDelim, ignoreEmpty, matchMode == 1, padWith)
	if len(matrix) == 0 || len(matrix[0]) == 0 {
		return fail(ErrCalc)
	}
	rows, cols := len(matrix), len(matrix[0])
	if err := checkArrayBounds(rows, cols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, rows*cols)
	for r := 0; r < rows; r++ {
		copy(cells[r*cols:(r+1)*cols], matrix[r])
	}
	return arrayOperand(rows, cols, cells)
}

func evalTextBeforeAfter(e *Evaluator, sheet int, args []node, before bool) operand {
	if !arity(args, 2, 6) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	delim, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	instanceNum := 1
	if len(args) >= 3 && !isEmptyASTNode(args[2]) {
		inf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		instanceNum = int(math.Trunc(inf))
	}
	if instanceNum == 0 {
		return fail(ErrValue)
	}
	matchMode := 0
	if len(args) >= 4 && !isEmptyASTNode(args[3]) {
		mf, failure := numberArg(e, sheet, args[3])
		if failure != nil {
			return scalar(*failure)
		}
		matchMode = int(math.Trunc(mf))
		if matchMode != 0 && matchMode != 1 {
			return fail(ErrValue)
		}
	}
	matchEnd := 0
	if len(args) >= 5 && !isEmptyASTNode(args[4]) {
		ef, failure := numberArg(e, sheet, args[4])
		if failure != nil {
			return scalar(*failure)
		}
		matchEnd = int(math.Trunc(ef))
		if matchEnd != 0 && matchEnd != 1 {
			return fail(ErrValue)
		}
	}
	notFound := func() operand {
		if len(args) == 6 && !isEmptyASTNode(args[5]) {
			return scalar(e.scalarOf(sheet, args[5]))
		}
		return fail(ErrNA)
	}

	if delim == "" {
		if before {
			if instanceNum > 0 {
				return scalar(Text(""))
			}
			return scalar(Text(s))
		}
		if instanceNum > 0 {
			return scalar(Text(s))
		}
		return scalar(Text(""))
	}

	sRunes := []rune(s)
	dRunes := []rune(delim)
	if matchMode == 1 {
		for i := range dRunes {
			dRunes[i] = unicode.ToLower(dRunes[i])
		}
	}
	dLen := len(dRunes)
	matchAt := func(idx int) bool {
		if idx < 0 || idx+dLen > len(sRunes) {
			return false
		}
		for j := 0; j < dLen; j++ {
			r := sRunes[idx+j]
			if matchMode == 1 {
				r = unicode.ToLower(r)
			}
			if r != dRunes[j] {
				return false
			}
		}
		return true
	}

	type span struct{ start, end int }
	var matches []span
	if instanceNum > 0 {
		for i := 0; i+dLen <= len(sRunes); {
			if matchAt(i) {
				matches = append(matches, span{i, i + dLen})
				i += dLen
			} else {
				i++
			}
		}
		if instanceNum <= len(matches) {
			m := matches[instanceNum-1]
			if before {
				return scalar(Text(string(sRunes[:m.start])))
			}
			return scalar(Text(string(sRunes[m.end:])))
		}
		if matchEnd == 1 && instanceNum == len(matches)+1 {
			if before {
				return scalar(Text(s))
			}
			return scalar(Text(""))
		}
		return notFound()
	}

	// Negative instanceNum: scan right-to-left for non-overlapping matches.
	k := -instanceNum
	for i := len(sRunes) - dLen; i >= 0; {
		if matchAt(i) {
			matches = append(matches, span{i, i + dLen})
			i -= dLen
		} else {
			i--
		}
	}
	if k <= len(matches) {
		m := matches[k-1]
		if before {
			return scalar(Text(string(sRunes[:m.start])))
		}
		return scalar(Text(string(sRunes[m.end:])))
	}
	if matchEnd == 1 && k == len(matches)+1 {
		if before {
			return scalar(Text(""))
		}
		return scalar(Text(s))
	}
	return notFound()
}

func fnTextBefore(e *Evaluator, sheet int, args []node) operand {
	return evalTextBeforeAfter(e, sheet, args, true)
}

func fnTextAfter(e *Evaluator, sheet int, args []node) operand {
	return evalTextBeforeAfter(e, sheet, args, false)
}

func fnExact(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	a, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	b, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Bool(a == b))
}

func fnClean(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		if r >= 32 {
			out.WriteRune(r)
		}
	}
	return scalar(Text(out.String()))
}

func fnChar(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	nf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	n := int(math.Floor(nf))
	if n < 1 || n > 255 {
		return fail(ErrValue)
	}
	return scalar(Text(string(rune(n))))
}

func fnCode(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if s == "" {
		return fail(ErrValue)
	}
	r, _ := utf8.DecodeRuneInString(s)
	return scalar(Number(float64(r)))
}

func fnUnicode(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if s == "" {
		return fail(ErrValue)
	}
	r, _ := utf8.DecodeRuneInString(s)
	return scalar(Number(float64(r)))
}

func fnUnichar(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	nf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if math.IsNaN(nf) || math.IsInf(nf, 0) {
		return fail(ErrValue)
	}
	n := int(math.Floor(nf))
	if n < 1 || n > 0x10FFFF || (n >= 0xD800 && n <= 0xDFFF) {
		return fail(ErrValue)
	}
	return scalar(Text(string(rune(n))))
}

func fnNumberValue(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 3) {
		return fail(ErrValue)
	}
	raw, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	decSep := "."
	if len(args) >= 2 && !isEmptyASTNode(args[1]) {
		ds, failure := textArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		if ds == "" {
			return fail(ErrValue)
		}
		r, _ := utf8.DecodeRuneInString(ds)
		decSep = string(r)
	}
	hasGrp := false
	grpSep := ""
	if len(args) == 3 && !isEmptyASTNode(args[2]) {
		gs, failure := textArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		if gs == "" {
			return fail(ErrValue)
		}
		r, _ := utf8.DecodeRuneInString(gs)
		grpSep = string(r)
		if grpSep == decSep {
			return fail(ErrValue)
		}
		hasGrp = true
	} else if decSep != "," {
		grpSep = ","
		hasGrp = true
	}

	// Remove all whitespace.
	var stripped strings.Builder
	for _, r := range raw {
		if !unicode.IsSpace(r) {
			stripped.WriteRune(r)
		}
	}
	s := stripped.String()
	if s == "" {
		return scalar(Number(0))
	}

	// Count trailing '%' signs.
	pctCount := 0
	for strings.HasSuffix(s, "%") {
		pctCount++
		s = s[:len(s)-1]
	}
	if s == "" {
		return fail(ErrValue)
	}

	decIdx := strings.Index(s, decSep)
	if decIdx >= 0 && strings.Index(s[decIdx+len(decSep):], decSep) >= 0 {
		return fail(ErrValue)
	}

	intPart := s
	fracPart := ""
	hasDec := false
	if decIdx >= 0 {
		intPart = s[:decIdx]
		fracPart = s[decIdx+len(decSep):]
		hasDec = true
	}

	if hasGrp {
		if hasDec && strings.Contains(fracPart, grpSep) {
			return fail(ErrValue)
		}
		intPart = strings.ReplaceAll(intPart, grpSep, "")
	}

	normalized := intPart
	if hasDec {
		normalized += "." + fracPart
	}
	if !numberInput.MatchString(normalized) || strings.HasSuffix(normalized, "%") {
		return fail(ErrValue)
	}
	n, err := strconv.ParseFloat(normalized, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return fail(ErrValue)
	}
	if pctCount > 0 {
		n = round15(n / math.Pow(100, float64(pctCount)))
	}
	return scalar(numberResult(n))
}

// expandRegexReplacement expands $1..$9, ${N}, $0, $&, $$, \1..\9, \0, \\ consistently
// with the TypeScript implementation.
func expandRegexReplacement(repl string, groups []string) string {
	var out strings.Builder
	out.Grow(len(repl))
	for i := 0; i < len(repl); i++ {
		ch := repl[i]
		if ch == '$' && i+1 < len(repl) {
			next := repl[i+1]
			if next == '$' {
				out.WriteByte('$')
				i++
				continue
			}
			if next == '&' {
				if len(groups) > 0 {
					out.WriteString(groups[0])
				}
				i++
				continue
			}
			if next >= '0' && next <= '9' {
				idx := int(next - '0')
				if idx < len(groups) {
					out.WriteString(groups[idx])
				}
				i++
				continue
			}
			if next == '{' {
				end := strings.IndexByte(repl[i+2:], '}')
				if end > 0 {
					numStr := repl[i+2 : i+2+end]
					if idx, ok := parseIntDigits(numStr, 1, 3); ok {
						if idx < len(groups) {
							out.WriteString(groups[idx])
						}
						i += end + 2
						continue
					}
				}
			}
		} else if ch == '\\' && i+1 < len(repl) {
			next := repl[i+1]
			if next == '\\' {
				out.WriteByte('\\')
				i++
				continue
			}
			if next >= '0' && next <= '9' {
				idx := int(next - '0')
				if idx < len(groups) {
					out.WriteString(groups[idx])
				}
				i++
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func fnRegexMatch(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	pat, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return fail(ErrValue)
	}
	return scalar(Bool(re.MatchString(s)))
}

func fnRegexExtract(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	pat, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return fail(ErrValue)
	}
	m := re.FindStringSubmatch(s)
	if m == nil {
		return fail(ErrNA)
	}
	if len(m) > 1 {
		return scalar(Text(m[1]))
	}
	return scalar(Text(m[0]))
}

func fnRegexReplace(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	s, failure := textArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	pat, failure := textArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	repl, failure := textArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return fail(ErrValue)
	}
	locs := re.FindAllStringSubmatchIndex(s, -1)
	if len(locs) == 0 {
		return scalar(Text(s))
	}
	var out strings.Builder
	last := 0
	for _, loc := range locs {
		out.WriteString(s[last:loc[0]])
		groups := make([]string, len(loc)/2)
		for g := 0; g < len(loc); g += 2 {
			if loc[g] >= 0 && loc[g+1] >= 0 {
				groups[g/2] = s[loc[g]:loc[g+1]]
			}
		}
		out.WriteString(expandRegexReplacement(repl, groups))
		last = loc[1]
		if utf8.RuneCountInString(out.String()) > MaxCellText {
			return fail(ErrValue)
		}
	}
	out.WriteString(s[last:])
	res := out.String()
	if utf8.RuneCountInString(res) > MaxCellText {
		return fail(ErrValue)
	}
	return scalar(Text(res))
}
