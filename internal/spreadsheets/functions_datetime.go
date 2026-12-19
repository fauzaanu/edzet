package spreadsheets

import (
	"math"
	"strconv"
	"strings"
)

const (
	// Days from 1970-01-01 to Excel epochs.
	civilEpoch1900     = -25569 // 1899-12-30
	civilEpoch1900Jan1 = -25568 // 1899-12-31
	civilEpoch1904     = -24107 // 1904-01-01
	maxSerial1900      = 2958465
	maxSerial1904      = 2957003
)

func maxSerialForSystem(date1904 bool) int {
	if date1904 {
		return maxSerial1904
	}
	return maxSerial1900
}

func floorDivInt(a, b int) int {
	q := a / b
	r := a % b
	if r != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func floorModInt(a, b int) int {
	return a - floorDivInt(a, b)*b
}

// daysFromCivil returns the number of days since 1970-01-01 using Howard Hinnant's algorithm.
func daysFromCivil(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := floorDivInt(y, 400)
	yoe := y - era*400
	mp := m - 3
	if mp < 0 {
		mp += 12
	}
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// civilFromDays converts days since 1970-01-01 into a proleptic Gregorian (year, month, day).
func civilFromDays(z int) (y, m, d int) {
	z += 719468
	era := floorDivInt(z, 146097)
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y = yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d = doy - (153*mp+2)/5 + 1
	if mp < 10 {
		m = mp + 3
	} else {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return y, m, d
}

func isGregorianLeapYear(y int) bool {
	return (y%4 == 0 && y%100 != 0) || y%400 == 0
}

func isExcelLeapYear(y int, date1904 bool) bool {
	if !date1904 && y == 1900 {
		return true
	}
	return isGregorianLeapYear(y)
}

func daysInExcelMonth(y, m int, date1904 bool) int {
	switch m {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isExcelLeapYear(y, date1904) {
			return 29
		}
		return 28
	}
	return 30
}

// serialToYMD extracts (year, month, day) from an Excel date serial.
// In the 1900 system, serial 0 yields (1900, 1, 0) and serial 60 yields (1900, 2, 29).
func serialToYMD(serial float64, date1904 bool) (y, m, d int, ok bool) {
	if math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 {
		return 0, 0, 0, false
	}
	n := int(math.Floor(serial))
	if n > maxSerialForSystem(date1904) {
		return 0, 0, 0, false
	}
	if date1904 {
		y, m, d = civilFromDays(civilEpoch1904 + n)
		return y, m, d, true
	}
	if n == 0 {
		return 1900, 1, 0, true
	}
	if n == 60 {
		return 1900, 2, 29, true
	}
	if n < 60 {
		y, m, d = civilFromDays(civilEpoch1900Jan1 + n)
		return y, m, d, true
	}
	y, m, d = civilFromDays(civilEpoch1900 + n)
	return y, m, d, true
}

// ymdToSerialRollover converts (y, m, d) with Excel month/day rollover into a date serial.
func ymdToSerialRollover(y, m, d int, date1904 bool) (float64, bool) {
	totalMonths := y*12 + (m - 1)
	adjY := floorDivInt(totalMonths, 12)
	adjM := floorModInt(totalMonths, 12) + 1
	var firstOfMonth int
	if date1904 {
		firstOfMonth = daysFromCivil(adjY, adjM, 1) - civilEpoch1904
	} else {
		if adjY < 1900 || (adjY == 1900 && adjM <= 2) {
			firstOfMonth = daysFromCivil(adjY, adjM, 1) - civilEpoch1900Jan1
		} else {
			firstOfMonth = daysFromCivil(adjY, adjM, 1) - civilEpoch1900
		}
	}
	serial := firstOfMonth + (d - 1)
	if serial < 0 || serial > maxSerialForSystem(date1904) {
		return 0, false
	}
	return float64(serial), true
}

// serialDow0 returns day-of-week with Sunday=0, Monday=1, ..., Saturday=6.
func serialDow0(daySerial int, date1904 bool) int {
	if date1904 {
		return floorModInt(daySerial+5, 7)
	}
	return floorModInt(daySerial+6, 7)
}

// serialISODow returns day-of-week with Monday=0, Tuesday=1, ..., Sunday=6.
func serialISODow(daySerial int, date1904 bool) int {
	return (serialDow0(daySerial, date1904) + 6) % 7
}

// serialToHMS extracts (hour, minute, second) from a serial, rounding to the
// nearest second so floating-point drift like 59.9999999 wraps cleanly.
func serialToHMS(serial float64) (h, m, s int, ok bool) {
	if math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 {
		return 0, 0, 0, false
	}
	frac := serial - math.Floor(serial)
	totalSec := int(math.Floor(frac*86400.0 + 0.5))
	totalSec = floorModInt(totalSec, 86400)
	return totalSec / 3600, (totalSec % 3600) / 60, totalSec % 60, true
}

var monthNames = map[string]int{
	"jan": 1, "january": 1,
	"feb": 2, "february": 2,
	"mar": 3, "march": 3,
	"apr": 4, "april": 4,
	"may": 5,
	"jun": 6, "june": 6,
	"jul": 7, "july": 7,
	"aug": 8, "august": 8,
	"sep": 9, "sept": 9, "september": 9,
	"oct": 10, "october": 10,
	"nov": 11, "november": 11,
	"dec": 12, "december": 12,
}

func expandTwoDigitYear(y int) int {
	if y >= 0 && y <= 29 {
		return 2000 + y
	}
	return 1900 + y
}

func parseYearToken(tok string) (int, bool) {
	if len(tok) != 2 && len(tok) != 4 {
		return 0, false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false
		}
	}
	y, err := strconv.Atoi(tok)
	if err != nil {
		return 0, false
	}
	if len(tok) == 2 {
		return expandTwoDigitYear(y), true
	}
	return y, true
}

func parseIntDigits(tok string, minLen, maxLen int) (int, bool) {
	if len(tok) < minLen || len(tok) > maxLen {
		return 0, false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < '0' || tok[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(tok)
	return v, err == nil
}

func parseDateOnly(s string, date1904 bool) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	// Slash-separated: YYYY/M/D or M/D/YYYY or M/D/YY
	if strings.Contains(s, "/") {
		parts := strings.Split(s, "/")
		if len(parts) != 3 {
			return 0, false
		}
		p0, p1, p2 := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if len(p0) == 4 {
			y, ok0 := parseYearToken(p0)
			m, ok1 := parseIntDigits(p1, 1, 2)
			d, ok2 := parseIntDigits(p2, 1, 2)
			if ok0 && ok1 && ok2 {
				return DateSerialForSystem(y, m, d, date1904)
			}
			return 0, false
		}
		m, ok0 := parseIntDigits(p0, 1, 2)
		d, ok1 := parseIntDigits(p1, 1, 2)
		y, ok2 := parseYearToken(p2)
		if ok0 && ok1 && ok2 {
			return DateSerialForSystem(y, m, d, date1904)
		}
		return 0, false
	}
	// Dash-separated: YYYY-MM-DD, YYYY-M-D, D-Mon-YYYY, Mon-D-YYYY, YYYY-Mon-D
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 3 {
			return 0, false
		}
		p0, p1, p2 := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		if len(p0) == 4 {
			y, ok0 := parseYearToken(p0)
			d, ok2 := parseIntDigits(p2, 1, 2)
			if ok0 && ok2 {
				if m, ok1 := parseIntDigits(p1, 1, 2); ok1 {
					return DateSerialForSystem(y, m, d, date1904)
				}
				if m, ok1 := monthNames[strings.ToLower(p1)]; ok1 {
					return DateSerialForSystem(y, m, d, date1904)
				}
			}
			return 0, false
		}
		// D-Mon-YYYY or D-Mon-YY
		if m, ok := monthNames[strings.ToLower(p1)]; ok {
			d, ok0 := parseIntDigits(p0, 1, 2)
			y, ok2 := parseYearToken(p2)
			if ok0 && ok2 {
				return DateSerialForSystem(y, m, d, date1904)
			}
		}
		// Mon-D-YYYY or Mon-D-YY
		if m, ok := monthNames[strings.ToLower(p0)]; ok {
			d, ok1 := parseIntDigits(p1, 1, 2)
			y, ok2 := parseYearToken(p2)
			if ok1 && ok2 {
				return DateSerialForSystem(y, m, d, date1904)
			}
		}
		return 0, false
	}
	// Space / comma month-name formats:
	// "Jan 15, 2024", "January 15 2024", "15 Jan 2024", "15 Jan, 2024"
	cleaned := strings.ReplaceAll(s, ",", " ")
	fields := strings.Fields(cleaned)
	if len(fields) == 3 {
		// Mon D YYYY
		if m, ok := monthNames[strings.ToLower(fields[0])]; ok {
			d, ok1 := parseIntDigits(fields[1], 1, 2)
			y, ok2 := parseYearToken(fields[2])
			if ok1 && ok2 {
				return DateSerialForSystem(y, m, d, date1904)
			}
		}
		// D Mon YYYY
		if m, ok := monthNames[strings.ToLower(fields[1])]; ok {
			d, ok0 := parseIntDigits(fields[0], 1, 2)
			y, ok2 := parseYearToken(fields[2])
			if ok0 && ok2 {
				return DateSerialForSystem(y, m, d, date1904)
			}
		}
	}
	return 0, false
}

func parseTimeOnly(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	upper := strings.ToUpper(s)
	ampm := ""
	if strings.HasSuffix(upper, "AM") {
		ampm = "AM"
		s = strings.TrimSpace(s[:len(s)-2])
	} else if strings.HasSuffix(upper, "PM") {
		ampm = "PM"
		s = strings.TrimSpace(s[:len(s)-2])
	}
	if s == "" {
		return 0, false
	}
	parts := strings.Split(s, ":")
	var h, m int
	var sec float64
	switch len(parts) {
	case 1:
		if ampm == "" {
			return 0, false
		}
		var ok bool
		h, ok = parseIntDigits(parts[0], 1, 2)
		if !ok {
			return 0, false
		}
	case 2, 3:
		var ok bool
		h, ok = parseIntDigits(parts[0], 1, 2)
		if !ok {
			return 0, false
		}
		m, ok = parseIntDigits(parts[1], 1, 2)
		if !ok || m < 0 || m >= 60 {
			return 0, false
		}
		if len(parts) == 3 {
			sp := parts[2]
			if sp == "" {
				return 0, false
			}
			intPart, fracPart, hasDot := strings.Cut(sp, ".")
			if _, ok := parseIntDigits(intPart, 1, 2); !ok {
				return 0, false
			}
			if hasDot {
				if fracPart == "" {
					return 0, false
				}
				for i := 0; i < len(fracPart); i++ {
					if fracPart[i] < '0' || fracPart[i] > '9' {
						return 0, false
					}
				}
			}
			var err error
			sec, err = strconv.ParseFloat(sp, 64)
			if err != nil || sec < 0 || sec >= 60 {
				return 0, false
			}
		}
	default:
		return 0, false
	}
	if ampm != "" {
		if h < 1 || h > 12 {
			return 0, false
		}
		if ampm == "AM" {
			if h == 12 {
				h = 0
			}
		} else {
			if h != 12 {
				h += 12
			}
		}
	} else {
		if h == 24 && m == 0 && sec == 0 {
			return 0, true
		}
		if h < 0 || h > 23 {
			return 0, false
		}
	}
	frac := (float64(h)*3600 + float64(m)*60 + sec) / 86400.0
	frac -= math.Floor(frac)
	return frac, true
}

func parseDateTimeParts(s string, date1904 bool) (hasDate bool, dateSerial float64, hasTime bool, timeFrac float64) {
	s = strings.TrimSpace(s)
	if s == "" {
		return false, 0, false, 0
	}
	if ds, ok := parseDateOnly(s, date1904); ok {
		return true, ds, false, 0
	}
	if tf, ok := parseTimeOnly(s); ok {
		return false, 0, true, tf
	}
	// ISO-8601 datetime with 'T' or 't' separator (e.g. 2024-03-15T14:30:00)
	if idx := strings.IndexAny(s, "Tt"); idx > 0 && idx < len(s)-1 {
		left, right := s[:idx], s[idx+1:]
		if ds, ok1 := parseDateOnly(left, date1904); ok1 {
			if tf, ok2 := parseTimeOnly(right); ok2 {
				return true, ds, true, tf
			}
		}
	}
	// Space-separated datetime: try splitting last 2 whitespace tokens, then last 1 token as time.
	fields := strings.Fields(s)
	if len(fields) >= 2 {
		if len(fields) >= 3 {
			timeCandidate := fields[len(fields)-2] + " " + fields[len(fields)-1]
			dateCandidate := strings.Join(fields[:len(fields)-2], " ")
			if tf, ok2 := parseTimeOnly(timeCandidate); ok2 {
				if ds, ok1 := parseDateOnly(dateCandidate, date1904); ok1 {
					return true, ds, true, tf
				}
			}
		}
		timeCandidate := fields[len(fields)-1]
		dateCandidate := strings.Join(fields[:len(fields)-1], " ")
		if tf, ok2 := parseTimeOnly(timeCandidate); ok2 {
			if ds, ok1 := parseDateOnly(dateCandidate, date1904); ok1 {
				return true, ds, true, tf
			}
		}
	}
	return false, 0, false, 0
}

func parseDateTimeText(s string, date1904 bool) (float64, bool) {
	hasD, ds, hasT, tf := parseDateTimeParts(s, date1904)
	if !hasD && !hasT {
		return 0, false
	}
	return ds + tf, true
}

func dateSerialArg(e *Evaluator, sheet int, n node) (float64, *Value) {
	v := e.scalarOf(sheet, n)
	if v.Kind == KindError {
		return 0, &v
	}
	if v.Kind == KindText {
		if ser, ok := parseDateTimeText(v.Text, e.date1904); ok {
			return ser, nil
		}
	}
	return toNumber(v)
}

func isEmptyASTNode(n node) bool {
	_, ok := n.(emptyNode)
	return ok
}

// ------------------------------------------------------------ Date & Time Fns

func fnDate(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	yf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	df, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	y := math.Trunc(yf)
	if y < 0 || y >= 10000 {
		return fail(ErrNum)
	}
	yi := int(y)
	if yi < 1900 {
		yi += 1900
	}
	mi := int(math.Trunc(mf))
	di := int(math.Trunc(df))
	serial, ok := ymdToSerialRollover(yi, mi, di, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(serial))
}

func fnDateValue(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind == KindError {
		return scalar(v)
	}
	if v.Kind != KindText {
		return fail(ErrValue)
	}
	hasD, ds, _, _ := parseDateTimeParts(v.Text, e.date1904)
	if !hasD {
		return fail(ErrValue)
	}
	return scalar(Number(ds))
}

func fnTime(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	hf, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	sf, failure := numberArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	totalSec := math.Trunc(hf)*3600 + math.Trunc(mf)*60 + math.Trunc(sf)
	if totalSec < 0 || math.IsNaN(totalSec) || math.IsInf(totalSec, 0) {
		return fail(ErrNum)
	}
	secOfDay := math.Mod(totalSec, 86400)
	return scalar(numberResult(secOfDay / 86400.0))
}

func fnTimeValue(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind == KindError {
		return scalar(v)
	}
	if v.Kind != KindText {
		return fail(ErrValue)
	}
	_, _, hasT, tf := parseDateTimeParts(v.Text, e.date1904)
	if !hasT {
		return fail(ErrValue)
	}
	return scalar(numberResult(tf))
}

func fnToday(e *Evaluator, _ int, args []node) operand {
	if !arity(args, 0, 0) {
		return fail(ErrValue)
	}
	now := e.now()
	serial, ok := DateSerialForSystem(now.Year(), int(now.Month()), now.Day(), e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(serial))
}

func fnNow(e *Evaluator, _ int, args []node) operand {
	if !arity(args, 0, 0) {
		return fail(ErrValue)
	}
	now := e.now()
	serial, ok := DateSerialForSystem(now.Year(), int(now.Month()), now.Day(), e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	frac := (float64(now.Hour())*3600 + float64(now.Minute())*60 + float64(now.Second()) + float64(now.Nanosecond())/1e9) / 86400.0
	return scalar(numberResult(serial + frac))
}

func fnYear(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	y, _, _, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(y)))
}

func fnMonth(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	_, m, _, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(m)))
}

func fnDay(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	_, _, d, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(d)))
}

func fnHour(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	h, _, _, ok := serialToHMS(ser)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(h)))
}

func fnMinute(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	_, m, _, ok := serialToHMS(ser)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(m)))
}

func fnSecond(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	_, _, s, ok := serialToHMS(ser)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(s)))
}

func fnWeekday(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if _, _, _, ok := serialToYMD(ser, e.date1904); !ok {
		return fail(ErrNum)
	}
	retType := 1
	if len(args) == 2 && !isEmptyASTNode(args[1]) {
		rt, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		retType = int(math.Trunc(rt))
	}
	dow0 := serialDow0(int(math.Floor(ser)), e.date1904)
	var out int
	switch retType {
	case 1, 17:
		out = dow0 + 1
	case 2, 11:
		out = ((dow0 + 6) % 7) + 1
	case 3:
		out = (dow0 + 6) % 7
	case 12:
		out = ((dow0 + 5) % 7) + 1
	case 13:
		out = ((dow0 + 4) % 7) + 1
	case 14:
		out = ((dow0 + 3) % 7) + 1
	case 15:
		out = ((dow0 + 2) % 7) + 1
	case 16:
		out = ((dow0 + 1) % 7) + 1
	default:
		return fail(ErrNum)
	}
	return scalar(Number(float64(out)))
}

func isoWeekNumForSerial(daySerial int, date1904 bool) (int, bool) {
	y, m, d, ok := serialToYMD(float64(daySerial), date1904)
	if !ok {
		return 0, false
	}
	var dayNum int
	switch {
	case !date1904 && daySerial == 0:
		dayNum = daysFromCivil(1899, 12, 31)
	case !date1904 && daySerial == 60:
		dayNum = daysFromCivil(1900, 2, 28)
	default:
		dayNum = daysFromCivil(y, m, d)
	}
	isoDow := floorModInt(dayNum+3, 7) // Mon=0..Sun=6
	thuDay := dayNum + (3 - isoDow)
	thuY, _, _ := civilFromDays(thuDay)
	jan1ThuY := daysFromCivil(thuY, 1, 1)
	return (thuDay-jan1ThuY)/7 + 1, true
}

func fnISOWeekNum(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	if ser < 0 || math.IsNaN(ser) || math.IsInf(ser, 0) {
		return fail(ErrNum)
	}
	w, ok := isoWeekNumForSerial(int(math.Floor(ser)), e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(float64(w)))
}

func fnWeekNum(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 2) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	y, _, _, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	retType := 1
	if len(args) == 2 && !isEmptyASTNode(args[1]) {
		rt, failure := numberArg(e, sheet, args[1])
		if failure != nil {
			return scalar(*failure)
		}
		retType = int(math.Trunc(rt))
	}
	daySerial := int(math.Floor(ser))
	if retType == 21 {
		w, ok := isoWeekNumForSerial(daySerial, e.date1904)
		if !ok {
			return fail(ErrNum)
		}
		return scalar(Number(float64(w)))
	}
	var weekStartDow0 int
	switch retType {
	case 1, 17:
		weekStartDow0 = 0
	case 2, 11:
		weekStartDow0 = 1
	case 12:
		weekStartDow0 = 2
	case 13:
		weekStartDow0 = 3
	case 14:
		weekStartDow0 = 4
	case 15:
		weekStartDow0 = 5
	case 16:
		weekStartDow0 = 6
	default:
		return fail(ErrNum)
	}
	if !e.date1904 && daySerial == 0 {
		return scalar(Number(0))
	}
	jan1F, ok := DateSerialForSystem(y, 1, 1, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	jan1 := int(jan1F)
	jan1Dow0 := serialDow0(jan1, e.date1904)
	offset := (jan1Dow0 - weekStartDow0 + 7) % 7
	dayOfYear := daySerial - jan1
	return scalar(Number(float64((dayOfYear+offset)/7 + 1)))
}

func fnEDate(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	y, m, d, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	totalMonths := y*12 + (m - 1) + int(math.Trunc(mf))
	ty := floorDivInt(totalMonths, 12)
	tm := floorModInt(totalMonths, 12) + 1
	maxD := daysInExcelMonth(ty, tm, e.date1904)
	td := min(d, maxD)
	out, ok := ymdToSerialRollover(ty, tm, td, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(out))
}

func fnEOMonth(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	ser, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	mf, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	y, m, _, ok := serialToYMD(ser, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	totalMonths := y*12 + (m - 1) + int(math.Trunc(mf))
	ty := floorDivInt(totalMonths, 12)
	tm := floorModInt(totalMonths, 12) + 1
	td := daysInExcelMonth(ty, tm, e.date1904)
	out, ok := ymdToSerialRollover(ty, tm, td, e.date1904)
	if !ok {
		return fail(ErrNum)
	}
	return scalar(Number(out))
}

func fnDateDif(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	startF, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	endF, failure := dateSerialArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	unit, failure := textArg(e, sheet, args[2])
	if failure != nil {
		return scalar(*failure)
	}
	y1, m1, d1, ok1 := serialToYMD(startF, e.date1904)
	y2, m2, d2, ok2 := serialToYMD(endF, e.date1904)
	if !ok1 || !ok2 {
		return fail(ErrNum)
	}
	sInt := int(math.Floor(startF))
	eInt := int(math.Floor(endF))
	if sInt > eInt {
		return fail(ErrNum)
	}
	switch strings.ToUpper(unit) {
	case "D":
		return scalar(Number(float64(eInt - sInt)))
	case "Y":
		years := y2 - y1
		if m2 < m1 || (m2 == m1 && d2 < d1) {
			years--
		}
		return scalar(Number(float64(years)))
	case "M":
		months := (y2-y1)*12 + (m2 - m1)
		if d2 < d1 {
			months--
		}
		return scalar(Number(float64(months)))
	case "YM":
		months := m2 - m1
		if d2 < d1 {
			months--
		}
		if months < 0 {
			months += 12
		}
		return scalar(Number(float64(months)))
	case "YD":
		annY := y2
		if m2 < m1 || (m2 == m1 && d2 < d1) {
			annY--
		}
		ad := min(d1, daysInExcelMonth(annY, m1, e.date1904))
		diff := daysFromCivil(y2, m2, d2) - daysFromCivil(annY, m1, ad)
		return scalar(Number(float64(diff)))
	case "MD":
		if d2 >= d1 {
			return scalar(Number(float64(d2 - d1)))
		}
		prevY, prevM := y2, m2-1
		if prevM == 0 {
			prevM = 12
			prevY--
		}
		prevDays := daysInExcelMonth(prevY, prevM, e.date1904)
		clampedD1 := min(d1, prevDays)
		return scalar(Number(float64(prevDays - clampedD1 + d2)))
	default:
		return fail(ErrNum)
	}
}

func fnDays(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	endF, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	startF, failure := dateSerialArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	return scalar(Number(math.Floor(endF) - math.Floor(startF)))
}

// parseWeekendSpec parses the Excel NETWORKDAYS.INTL / WORKDAY.INTL weekend
// argument into a 7-element array indexed by Monday=0..Sunday=6.
func parseWeekendSpec(e *Evaluator, sheet int, n node) ([7]bool, *Value) {
	var wk [7]bool
	if isEmptyASTNode(n) {
		wk[5], wk[6] = true, true
		return wk, nil
	}
	v := e.scalarOf(sheet, n)
	if v.Kind == KindError {
		return wk, &v
	}
	if v.Kind == KindEmpty {
		wk[5], wk[6] = true, true
		return wk, nil
	}
	if v.Kind == KindText {
		if len(v.Text) == 7 {
			valid := true
			for i := 0; i < 7; i++ {
				if v.Text[i] == '1' {
					wk[i] = true
				} else if v.Text[i] != '0' {
					valid = false
					break
				}
			}
			if valid {
				return wk, nil
			}
		}
		errVal := Error(ErrValue)
		return wk, &errVal
	}
	codeF, failure := toNumber(v)
	if failure != nil {
		return wk, failure
	}
	code := int(math.Trunc(codeF))
	switch code {
	case 1:
		wk[5], wk[6] = true, true // Sat, Sun
	case 2:
		wk[6], wk[0] = true, true // Sun, Mon
	case 3:
		wk[0], wk[1] = true, true // Mon, Tue
	case 4:
		wk[1], wk[2] = true, true // Tue, Wed
	case 5:
		wk[2], wk[3] = true, true // Wed, Thu
	case 6:
		wk[3], wk[4] = true, true // Thu, Fri
	case 7:
		wk[4], wk[5] = true, true // Fri, Sat
	case 11:
		wk[6] = true // Sun
	case 12:
		wk[0] = true // Mon
	case 13:
		wk[1] = true // Tue
	case 14:
		wk[2] = true // Wed
	case 15:
		wk[3] = true // Thu
	case 16:
		wk[4] = true // Fri
	case 17:
		wk[5] = true // Sat
	default:
		errVal := Error(ErrNum)
		return wk, &errVal
	}
	return wk, nil
}

func parseHolidaySet(e *Evaluator, sheet int, n node) (map[int]struct{}, *Value) {
	if isEmptyASTNode(n) {
		return nil, nil
	}
	op := e.eval(sheet, n)
	holidays := map[int]struct{}{}
	addVal := func(v Value) *Value {
		if v.Kind == KindError {
			return &v
		}
		if v.Kind == KindEmpty {
			return nil
		}
		var ser float64
		if v.Kind == KindText {
			if parsed, ok := parseDateTimeText(v.Text, e.date1904); ok {
				ser = parsed
			} else {
				var failure *Value
				ser, failure = toNumber(v)
				if failure != nil {
					return failure
				}
			}
		} else {
			var failure *Value
			ser, failure = toNumber(v)
			if failure != nil {
				return failure
			}
		}
		if ser < 0 || math.IsNaN(ser) || math.IsInf(ser, 0) {
			errVal := Error(ErrNum)
			return &errVal
		}
		holidays[int(math.Floor(ser))] = struct{}{}
		return nil
	}
	if op.lambda != nil {
		errVal := Error(ErrValue)
		return nil, &errVal
	}
	if op.arr != nil {
		for _, v := range op.arr.cells {
			if f := addVal(v); f != nil {
				return nil, f
			}
		}
		return holidays, nil
	}
	if op.isRange {
		var failure *Value
		op.rng.each(e, func(v Value) bool {
			if f := addVal(v); f != nil {
				failure = f
				return false
			}
			return true
		})
		if failure != nil {
			return nil, failure
		}
		return holidays, nil
	}
	if f := addVal(op.value); f != nil {
		return nil, f
	}
	return holidays, nil
}

func countWorkdays(lo, hi int, weekend [7]bool, holidays map[int]struct{}, date1904 bool) int {
	workPerWeek := 0
	for i := 0; i < 7; i++ {
		if !weekend[i] {
			workPerWeek++
		}
	}
	if workPerWeek == 0 {
		return 0
	}
	totalDays := hi - lo + 1
	count := (totalDays / 7) * workPerWeek
	rem := totalDays % 7
	for i := 0; i < rem; i++ {
		if !weekend[serialISODow(lo+i, date1904)] {
			count++
		}
	}
	for h := range holidays {
		if h >= lo && h <= hi && !weekend[serialISODow(h, date1904)] {
			count--
		}
	}
	return count
}

func evalNetworkdays(e *Evaluator, sheet int, startNode, endNode node, weekend [7]bool, holidayNode node) operand {
	startF, failure := dateSerialArg(e, sheet, startNode)
	if failure != nil {
		return scalar(*failure)
	}
	endF, failure := dateSerialArg(e, sheet, endNode)
	if failure != nil {
		return scalar(*failure)
	}
	if _, _, _, ok := serialToYMD(startF, e.date1904); !ok {
		return fail(ErrNum)
	}
	if _, _, _, ok := serialToYMD(endF, e.date1904); !ok {
		return fail(ErrNum)
	}
	var holidays map[int]struct{}
	if holidayNode != nil {
		holidays, failure = parseHolidaySet(e, sheet, holidayNode)
		if failure != nil {
			return scalar(*failure)
		}
	}
	sInt := int(math.Floor(startF))
	eInt := int(math.Floor(endF))
	sign := 1
	lo, hi := sInt, eInt
	if lo > hi {
		sign = -1
		lo, hi = hi, lo
	}
	return scalar(Number(float64(sign * countWorkdays(lo, hi, weekend, holidays, e.date1904))))
}

func fnNetworkdays(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	wk := [7]bool{false, false, false, false, false, true, true}
	var holidayNode node
	if len(args) == 3 {
		holidayNode = args[2]
	}
	return evalNetworkdays(e, sheet, args[0], args[1], wk, holidayNode)
}

func fnNetworkdaysIntl(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 4) {
		return fail(ErrValue)
	}
	wk := [7]bool{false, false, false, false, false, true, true}
	if len(args) >= 3 {
		var failure *Value
		wk, failure = parseWeekendSpec(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
	}
	var holidayNode node
	if len(args) == 4 {
		holidayNode = args[3]
	}
	return evalNetworkdays(e, sheet, args[0], args[1], wk, holidayNode)
}

func evalWorkday(e *Evaluator, sheet int, startNode, daysNode node, weekend [7]bool, holidayNode node) operand {
	startF, failure := dateSerialArg(e, sheet, startNode)
	if failure != nil {
		return scalar(*failure)
	}
	daysF, failure := numberArg(e, sheet, daysNode)
	if failure != nil {
		return scalar(*failure)
	}
	if _, _, _, ok := serialToYMD(startF, e.date1904); !ok {
		return fail(ErrNum)
	}
	var holidays map[int]struct{}
	if holidayNode != nil {
		holidays, failure = parseHolidaySet(e, sheet, holidayNode)
		if failure != nil {
			return scalar(*failure)
		}
	}
	workPerWeek := 0
	for i := 0; i < 7; i++ {
		if !weekend[i] {
			workPerWeek++
		}
	}
	if workPerWeek == 0 {
		return fail(ErrValue)
	}
	cur := int(math.Floor(startF))
	days := int(math.Trunc(daysF))
	if days == 0 {
		return scalar(Number(float64(cur)))
	}
	maxSer := maxSerialForSystem(e.date1904)
	isWorkday := func(d int) bool {
		if weekend[serialISODow(d, e.date1904)] {
			return false
		}
		_, isHol := holidays[d]
		return !isHol
	}
	if days > 0 {
		if days <= 10000 {
			rem := days
			for rem > 0 {
				cur++
				if cur > maxSer {
					return fail(ErrNum)
				}
				if isWorkday(cur) {
					rem--
				}
			}
			return scalar(Number(float64(cur)))
		}
		if cur >= maxSer || countWorkdays(cur+1, maxSer, weekend, holidays, e.date1904) < days {
			return fail(ErrNum)
		}
		lo, hi := cur+1, maxSer
		for lo < hi {
			mid := lo + (hi-lo)/2
			if countWorkdays(cur+1, mid, weekend, holidays, e.date1904) >= days {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return scalar(Number(float64(lo)))
	}
	need := -days
	if need <= 10000 {
		rem := need
		for rem > 0 {
			cur--
			if cur < 0 {
				return fail(ErrNum)
			}
			if isWorkday(cur) {
				rem--
			}
		}
		return scalar(Number(float64(cur)))
	}
	if cur <= 0 || countWorkdays(0, cur-1, weekend, holidays, e.date1904) < need {
		return fail(ErrNum)
	}
	lo, hi := 0, cur-1
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		if countWorkdays(mid, cur-1, weekend, holidays, e.date1904) >= need {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return scalar(Number(float64(lo)))
}

func fnWorkday(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	wk := [7]bool{false, false, false, false, false, true, true}
	var holidayNode node
	if len(args) == 3 {
		holidayNode = args[2]
	}
	return evalWorkday(e, sheet, args[0], args[1], wk, holidayNode)
}

func fnWorkdayIntl(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 4) {
		return fail(ErrValue)
	}
	wk := [7]bool{false, false, false, false, false, true, true}
	if len(args) >= 3 {
		var failure *Value
		wk, failure = parseWeekendSpec(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
	}
	var holidayNode node
	if len(args) == 4 {
		holidayNode = args[3]
	}
	return evalWorkday(e, sheet, args[0], args[1], wk, holidayNode)
}

func fnYearFrac(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	startF, failure := dateSerialArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	endF, failure := dateSerialArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	basis := 0
	if len(args) == 3 && !isEmptyASTNode(args[2]) {
		bf, failure := numberArg(e, sheet, args[2])
		if failure != nil {
			return scalar(*failure)
		}
		basis = int(math.Trunc(bf))
	}
	if basis < 0 || basis > 4 {
		return fail(ErrNum)
	}
	if _, _, _, ok := serialToYMD(startF, e.date1904); !ok {
		return fail(ErrNum)
	}
	if _, _, _, ok := serialToYMD(endF, e.date1904); !ok {
		return fail(ErrNum)
	}
	sInt := int(math.Floor(startF))
	eInt := int(math.Floor(endF))
	if sInt == eInt {
		return scalar(Number(0))
	}
	if sInt > eInt {
		sInt, eInt = eInt, sInt
	}
	y1, m1, d1, _ := serialToYMD(float64(sInt), e.date1904)
	y2, m2, d2, _ := serialToYMD(float64(eInt), e.date1904)

	isEndOfFeb := func(y, m, d int) bool {
		return m == 2 && d == daysInExcelMonth(y, 2, e.date1904)
	}

	var result float64
	switch basis {
	case 0: // US (NASD) 30/360
		dd1, dd2 := d1, d2
		if isEndOfFeb(y1, m1, d1) && isEndOfFeb(y2, m2, d2) {
			dd2 = 30
		}
		if dd1 == 31 || isEndOfFeb(y1, m1, d1) {
			dd1 = 30
		}
		if dd2 == 31 && dd1 >= 30 {
			dd2 = 30
		}
		result = float64((y2-y1)*360+(m2-m1)*30+(dd2-dd1)) / 360.0
	case 1: // Actual/Actual
		actualDays := float64(eInt - sInt)
		var yearDays float64
		if y1 == y2 {
			if isExcelLeapYear(y1, e.date1904) {
				yearDays = 366
			} else {
				yearDays = 365
			}
		} else if y2 == y1+1 && (m2 < m1 || (m2 == m1 && d2 <= d1)) {
			hasFeb29 := (isExcelLeapYear(y1, e.date1904) && (m1 < 2 || (m1 == 2 && d1 <= 29))) ||
				(isExcelLeapYear(y2, e.date1904) && (m2 > 2 || (m2 == 2 && d2 == 29)))
			if hasFeb29 {
				yearDays = 366
			} else {
				yearDays = 365
			}
		} else {
			totalYearDays := 0
			for y := y1; y <= y2; y++ {
				if isExcelLeapYear(y, e.date1904) {
					totalYearDays += 366
				} else {
					totalYearDays += 365
				}
			}
			yearDays = float64(totalYearDays) / float64(y2-y1+1)
		}
		result = actualDays / yearDays
	case 2: // Actual/360
		result = float64(eInt-sInt) / 360.0
	case 3: // Actual/365
		result = float64(eInt-sInt) / 365.0
	case 4: // European 30/360
		dd1 := min(d1, 30)
		dd2 := min(d2, 30)
		result = float64((y2-y1)*360+(m2-m1)*30+(dd2-dd1)) / 360.0
	}
	return scalar(numberResult(result))
}
