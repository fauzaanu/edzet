package spreadsheets

import "strings"

// xlsxFnPrefix maps canonical uppercase function names introduced after Excel
// 2007 to the OOXML compatibility prefix Excel requires in worksheet XML.
var xlsxFnPrefix = map[string]string{
	"FILTER":          "_xlfn._xlws.",
	"SORT":            "_xlfn._xlws.",
	"XLOOKUP":         "_xlfn.",
	"XMATCH":          "_xlfn.",
	"IFS":             "_xlfn.",
	"SWITCH":          "_xlfn.",
	"TEXTJOIN":        "_xlfn.",
	"CONCAT":          "_xlfn.",
	"MAXIFS":          "_xlfn.",
	"MINIFS":          "_xlfn.",
	"TEXTSPLIT":       "_xlfn.",
	"TEXTBEFORE":      "_xlfn.",
	"TEXTAFTER":       "_xlfn.",
	"NUMBERVALUE":     "_xlfn.",
	"UNICODE":         "_xlfn.",
	"UNICHAR":         "_xlfn.",
	"ISOWEEKNUM":       "_xlfn.",
	"DAYS":             "_xlfn.",
	"NETWORKDAYS.INTL": "_xlfn.",
	"WORKDAY.INTL":     "_xlfn.",
	"XOR":             "_xlfn.",
	"IFNA":            "_xlfn.",
	"STDEV.S":         "_xlfn.",
	"STDEV.P":         "_xlfn.",
	"VAR.S":           "_xlfn.",
	"VAR.P":           "_xlfn.",
	"PERCENTILE.INC":  "_xlfn.",
	"PERCENTILE.EXC":  "_xlfn.",
	"QUARTILE.INC":    "_xlfn.",
	"QUARTILE.EXC":    "_xlfn.",
	"PERCENTRANK.INC": "_xlfn.",
	"RANK.EQ":         "_xlfn.",
	"RANK.AVG":        "_xlfn.",
	"FORECAST.LINEAR": "_xlfn.",
	"NORM.DIST":       "_xlfn.",
	"NORM.INV":        "_xlfn.",
	"NORM.S.DIST":     "_xlfn.",
	"NORM.S.INV":      "_xlfn.",
	"T.DIST":          "_xlfn.",
	"T.INV":           "_xlfn.",
	"CHISQ.DIST":      "_xlfn.",
	"CONFIDENCE.NORM": "_xlfn.",
	"MODE.SNGL":       "_xlfn.",
	"SORTBY":          "_xlfn.",
	"UNIQUE":          "_xlfn.",
	"SEQUENCE":        "_xlfn.",
	"TOCOL":           "_xlfn.",
	"TOROW":           "_xlfn.",
	"VSTACK":          "_xlfn.",
	"HSTACK":          "_xlfn.",
	"TAKE":            "_xlfn.",
	"DROP":            "_xlfn.",
	"CHOOSECOLS":      "_xlfn.",
	"CHOOSEROWS":      "_xlfn.",
	"LET":             "_xlfn.",
	"LAMBDA":          "_xlfn.",
	"MAP":             "_xlfn.",
	"REDUCE":          "_xlfn.",
	"SCAN":            "_xlfn.",
	"BYROW":           "_xlfn.",
	"BYCOL":           "_xlfn.",
	"MAKEARRAY":       "_xlfn.",
	"ISOMITTED":       "_xlfn.",
	"ANCHORARRAY":     "_xlfn.",
	"GO":              "_xlfn.",
	"PYTHON":          "_xlfn.",
	"PY":              "_xlfn.",
	"R":               "_xlfn.",
}

// stripXlfnPrefixes removes _xlfn. / _xlfn._xlws. / _xlfn.xlws. prefixes from
// function calls in formula text (without leading "=") on XLSX import.
func stripXlfnPrefixes(expr string) string {
	if !strings.Contains(strings.ToLower(expr), "_xlfn.") {
		return expr
	}
	tokens, err := tokenize(expr)
	if err != nil {
		return expr
	}
	var out strings.Builder
	last := 0
	for i := 0; i < len(tokens)-1; i++ {
		t := tokens[i]
		if t.kind != tokIdent || tokens[i+1].kind != tokLParen {
			continue
		}
		upper := strings.ToUpper(t.text)
		prefixLen := 0
		switch {
		case strings.HasPrefix(upper, "_XLFN._XLWS."):
			prefixLen = len("_XLFN._XLWS.")
		case strings.HasPrefix(upper, "_XLFN.XLWS."):
			prefixLen = len("_XLFN.XLWS.")
		case strings.HasPrefix(upper, "_XLFN."):
			prefixLen = len("_XLFN.")
		}
		if prefixLen == 0 || prefixLen >= len(t.text) {
			continue
		}
		out.WriteString(expr[last:t.start])
		out.WriteString(t.text[prefixLen:])
		last = t.end
	}
	if last == 0 {
		return expr
	}
	out.WriteString(expr[last:])
	return out.String()
}

// addXlfnPrefixes adds required _xlfn. / _xlfn._xlws. prefixes to post-2007
// Excel function calls in formula text (without leading "=") on XLSX export.
func addXlfnPrefixes(expr string) string {
	tokens, err := tokenize(expr)
	if err != nil {
		return expr
	}
	var out strings.Builder
	last := 0
	for i := 0; i < len(tokens)-1; i++ {
		t := tokens[i]
		if t.kind != tokIdent || tokens[i+1].kind != tokLParen {
			continue
		}
		canonical := normalizeFunctionName(t.text)
		prefix, ok := xlsxFnPrefix[canonical]
		if !ok {
			continue
		}
		// Keep the original identifier tail if already unprefixed, or emit canonical.
		replacement := prefix + canonical
		if strings.EqualFold(t.text, replacement) {
			continue
		}
		out.WriteString(expr[last:t.start])
		out.WriteString(replacement)
		last = t.end
	}
	if last == 0 {
		return expr
	}
	out.WriteString(expr[last:])
	return out.String()
}
