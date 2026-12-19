package spreadsheets

import (
	"fmt"
	"strconv"
	"strings"
)

// The formula language follows common spreadsheet syntax. Its grammar, from
// lowest precedence:
//
//	comparison := concat (("=" | "<>" | "<" | ">" | "<=" | ">=") concat)*
//	concat     := additive ("&" additive)*
//	additive   := term (("+" | "-") term)*
//	term       := power (("*" | "/") power)*
//	power      := unary ("^" unary)*
//	unary      := ("+" | "-") unary | postfix
//	postfix    := primary "%"*
//	primary    := number | string | TRUE | FALSE | error | reference | name "(" args ")" | "(" comparison ")"
//
// The TypeScript engine in frontend/src/lib/spreadsheets/formula.ts mirrors
// this file; testdata/formulas.json holds cases both must pass.

// Error values.
const (
	ErrDiv0  = "#DIV/0!"
	ErrNA    = "#N/A"
	ErrName  = "#NAME?"
	ErrRef   = "#REF!"
	ErrValue = "#VALUE!"
	ErrNum   = "#NUM!"
	ErrNull  = "#NULL!"
	ErrSpill   = "#SPILL!"
	ErrCalc    = "#CALC!"
	ErrBlocked = "#BLOCKED!"
	ErrCycle   = "#CYCLE!"
	ErrParse   = "#ERROR!"
)

var errorValues = []string{ErrDiv0, ErrNA, ErrName, ErrRef, ErrValue, ErrNum, ErrNull, ErrSpill, ErrCalc, ErrBlocked, ErrCycle, ErrParse}

// normalizeFunctionName canonicalizes a formula function name to uppercase and
// strips Excel's _xlfn. / _xlfn._xlws. / _xlfn.xlws. compatibility prefixes.
func normalizeFunctionName(name string) string {
	upper := strings.ToUpper(name)
	for _, prefix := range []string{"_XLFN._XLWS.", "_XLFN.XLWS.", "_XLFN."} {
		if rest, ok := strings.CutPrefix(upper, prefix); ok {
			return rest
		}
	}
	return upper
}

// IsErrorValue reports whether text is one of the error values.
func IsErrorValue(text string) bool {
	for _, item := range errorValues {
		if strings.EqualFold(item, text) {
			return true
		}
	}
	return false
}

type tokenKind int

const (
	tokNumber tokenKind = iota
	tokString
	tokError
	tokIdent
	tokSheet // a sheet prefix, Name! or 'Name'!
	tokOp
	tokLParen
	tokRParen
	tokLBrace
	tokRBrace
	tokComma
	tokSemicolon
	tokColon
	tokHash
	tokEnd
)

type token struct {
	kind tokenKind
	text string
	// start and end locate identifiers and sheet prefixes (including "!") in the source.
	start, end int
}

func tokenize(src string) ([]token, error) {
	var tokens []token
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c >= '0' && c <= '9' || c == '.' && i+1 < len(src) && src[i+1] >= '0' && src[i+1] <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.') {
				j++
			}
			if j < len(src) && (src[j] == 'e' || src[j] == 'E') {
				k := j + 1
				if k < len(src) && (src[k] == '+' || src[k] == '-') {
					k++
				}
				if k < len(src) && src[k] >= '0' && src[k] <= '9' {
					for k < len(src) && src[k] >= '0' && src[k] <= '9' {
						k++
					}
					j = k
				}
			}
			tokens = append(tokens, token{kind: tokNumber, text: src[i:j]})
			i = j
		case c == '"':
			var text strings.Builder
			j := i + 1
			for {
				if j >= len(src) {
					return nil, fmt.Errorf("unterminated text")
				}
				if src[j] == '"' {
					if j+1 < len(src) && src[j+1] == '"' {
						text.WriteByte('"')
						j += 2
						continue
					}
					j++
					break
				}
				text.WriteByte(src[j])
				j++
			}
			tokens = append(tokens, token{kind: tokString, text: text.String()})
			i = j
		case c == '\'':
			var name strings.Builder
			j := i + 1
			for {
				if j >= len(src) {
					return nil, fmt.Errorf("unterminated sheet name")
				}
				if src[j] == '\'' {
					if j+1 < len(src) && src[j+1] == '\'' {
						name.WriteByte('\'')
						j += 2
						continue
					}
					j++
					break
				}
				name.WriteByte(src[j])
				j++
			}
			if j >= len(src) || src[j] != '!' {
				return nil, fmt.Errorf("expected ! after sheet name")
			}
			tokens = append(tokens, token{tokSheet, name.String(), i, j + 1})
			i = j + 1
		case c == '#':
			matched := ""
			for _, item := range errorValues {
				if len(src)-i >= len(item) && strings.EqualFold(src[i:i+len(item)], item) {
					matched = item
					break
				}
			}
			if matched != "" {
				tokens = append(tokens, token{kind: tokError, text: matched})
				i += len(matched)
			} else {
				tokens = append(tokens, token{kind: tokHash, text: "#", start: i, end: i + 1})
				i++
			}
		case isIdentStart(c):
			j := i
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			if j < len(src) && src[j] == '!' {
				tokens = append(tokens, token{tokSheet, src[i:j], i, j + 1})
				i = j + 1
				continue
			}
			tokens = append(tokens, token{kind: tokIdent, text: src[i:j], start: i, end: j})
			i = j
		case c == '(':
			tokens = append(tokens, token{kind: tokLParen, text: "("})
			i++
		case c == ')':
			tokens = append(tokens, token{kind: tokRParen, text: ")"})
			i++
		case c == '{':
			tokens = append(tokens, token{kind: tokLBrace, text: "{"})
			i++
		case c == '}':
			tokens = append(tokens, token{kind: tokRBrace, text: "}"})
			i++
		case c == ',':
			tokens = append(tokens, token{kind: tokComma, text: ","})
			i++
		case c == ';':
			tokens = append(tokens, token{kind: tokSemicolon, text: ";"})
			i++
		case c == ':':
			tokens = append(tokens, token{kind: tokColon, text: ":"})
			i++
		case c == '<' || c == '>':
			if i+1 < len(src) && (src[i+1] == '=' || c == '<' && src[i+1] == '>') {
				tokens = append(tokens, token{kind: tokOp, text: src[i : i+2]})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokOp, text: string(c)})
				i++
			}
		case strings.IndexByte("+-*/^&=%", c) >= 0:
			tokens = append(tokens, token{kind: tokOp, text: string(c)})
			i++
		default:
			// Thaana or other letters in a sheet name without quotes.
			if c >= 0x80 {
				j := i
				for j < len(src) && (src[j] >= 0x80 || isIdentPart(src[j])) {
					j++
				}
				if j < len(src) && src[j] == '!' {
					tokens = append(tokens, token{tokSheet, src[i:j], i, j + 1})
					i = j + 1
					continue
				}
			}
			return nil, fmt.Errorf("unexpected character %q", c)
		}
	}
	return append(tokens, token{kind: tokEnd, text: ""}), nil
}

func isIdentStart(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9' || c == '.'
}

// Formula syntax tree.
type node interface{}

type (
	numNode   struct{ value float64 }
	textNode  struct{ value string }
	boolNode  struct{ value bool }
	errNode   struct{ value string }
	emptyNode struct{}
	identNode struct{ name string }
	refNode   struct {
		sheet          string
		hasSheet       bool
		cell           Cell
		absCol, absRow bool
	}
	spillRefNode struct {
		sheet    string
		hasSheet bool
		cell     Cell
	}
	rangeNode struct {
		sheet    string
		hasSheet bool
		rng      Range
		// whole marks whole-column or whole-row ranges, which are clipped to
		// the used extent of the sheet.
		whole bool
	}
	arrayLiteralNode struct {
		rows, cols int
		items      []node
	}
	unaryNode struct {
		op string
		x  node
	}
	binaryNode struct {
		op   string
		l, r node
	}
	percentNode struct{ x node }
	callNode    struct {
		name string
		args []node
	}
	invokeNode struct {
		callee node
		args   []node
	}
)

// maxParseDepth bounds nested parentheses, calls and sign prefixes, so the
// recursive parser cannot overflow the stack.
const maxParseDepth = 128

type parser struct {
	tokens []token
	pos    int
	depth  int
}

// nest parses one level deeper.
func (p *parser) nest(parse func() (node, error)) (node, error) {
	if p.depth >= maxParseDepth {
		return nil, fmt.Errorf("the formula is nested more than %d levels deep", maxParseDepth)
	}
	p.depth++
	defer func() { p.depth-- }()
	return parse()
}

// ParseFormula parses formula text without its leading "=".
func ParseFormula(src string) (node, error) {
	tokens, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	result, err := p.comparison()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokEnd {
		return nil, fmt.Errorf("unexpected %q", p.peek().text)
	}
	return result, nil
}

func (p *parser) peek() token { return p.tokens[p.pos] }
func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.kind != tokEnd {
		p.pos++
	}
	return t
}

func (p *parser) isOp(ops ...string) (string, bool) {
	t := p.peek()
	if t.kind != tokOp {
		return "", false
	}
	for _, op := range ops {
		if t.text == op {
			return op, true
		}
	}
	return "", false
}

func (p *parser) binary(next func() (node, error), ops ...string) (node, error) {
	left, err := next()
	if err != nil {
		return nil, err
	}
	for {
		op, ok := p.isOp(ops...)
		if !ok {
			return left, nil
		}
		p.next()
		right, err := next()
		if err != nil {
			return nil, err
		}
		left = binaryNode{op, left, right}
	}
}

func (p *parser) comparison() (node, error) {
	return p.binary(p.concat, "=", "<>", "<", ">", "<=", ">=")
}
func (p *parser) concat() (node, error)   { return p.binary(p.additive, "&") }
func (p *parser) additive() (node, error) { return p.binary(p.term, "+", "-") }
func (p *parser) term() (node, error)     { return p.binary(p.power, "*", "/") }
func (p *parser) power() (node, error)    { return p.binary(p.unary, "^") }

func (p *parser) unary() (node, error) {
	if op, ok := p.isOp("+", "-"); ok {
		p.next()
		x, err := p.nest(p.unary)
		if err != nil {
			return nil, err
		}
		return unaryNode{op, x}, nil
	}
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		if p.peek().kind == tokLParen {
			p.next()
			args, err := p.parseArgList("callable")
			if err != nil {
				return nil, err
			}
			x = invokeNode{callee: x, args: args}
			continue
		}
		if _, ok := p.isOp("%"); ok {
			p.next()
			x = percentNode{x}
			continue
		}
		return x, nil
	}
}

func (p *parser) primary() (node, error) {
	t := p.next()
	switch t.kind {
	case tokNumber:
		if p.peek().kind == tokColon && isRowNumber(t.text) {
			return p.rowRange("", false, t.text)
		}
		value, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", t.text)
		}
		return numNode{value}, nil
	case tokString:
		return textNode{t.text}, nil
	case tokError:
		return errNode{t.value()}, nil
	case tokLParen:
		inner, err := p.nest(p.comparison)
		if err != nil {
			return nil, err
		}
		if p.next().kind != tokRParen {
			return nil, fmt.Errorf("expected )")
		}
		return inner, nil
	case tokLBrace:
		return p.arrayLiteral()
	case tokSheet:
		return p.reference(t.text, true)
	case tokIdent:
		if p.peek().kind == tokLParen {
			p.next()
			return p.call(t.text)
		}
		upper := strings.ToUpper(t.text)
		if upper == "TRUE" || upper == "FALSE" {
			return boolNode{upper == "TRUE"}, nil
		}
		p.pos--
		return p.reference("", false)
	}
	return nil, fmt.Errorf("unexpected %q", t.text)
}

func (p *parser) arrayLiteral() (node, error) {
	if p.peek().kind == tokRBrace {
		return nil, fmt.Errorf("empty array literal")
	}
	var items []node
	rows := 0
	cols := -1
	for {
		rowLen := 0
		for {
			elem, err := p.nest(p.comparison)
			if err != nil {
				return nil, err
			}
			items = append(items, elem)
			rowLen++
			if len(items) > maxArrayCells {
				return nil, fmt.Errorf("array literal exceeds maximum cell count")
			}
			if p.peek().kind == tokComma {
				p.next()
				continue
			}
			break
		}
		if cols < 0 {
			cols = rowLen
		} else if rowLen != cols {
			return nil, fmt.Errorf("inconsistent row length in array literal")
		}
		rows++
		switch p.next().kind {
		case tokSemicolon:
			continue
		case tokRBrace:
			return arrayLiteralNode{rows: rows, cols: cols, items: items}, nil
		default:
			return nil, fmt.Errorf("expected , ; or } in array literal")
		}
	}
}

func (t token) value() string { return t.text }

func isRowNumber(text string) bool {
	n, err := strconv.Atoi(strings.ReplaceAll(text, "$", ""))
	return err == nil && n >= 1 && n <= MaxRows
}

func (p *parser) rowRange(sheet string, hasSheet bool, first string) (node, error) {
	p.next() // colon
	second := p.next()
	if second.kind != tokNumber || !isRowNumber(second.text) {
		return nil, fmt.Errorf("invalid row range")
	}
	a, _ := strconv.Atoi(first)
	b, _ := strconv.Atoi(second.text)
	return rangeNode{sheet: sheet, hasSheet: hasSheet, whole: true,
		rng: normalizeRange(Cell{a - 1, 0}, Cell{b - 1, MaxColumns - 1})}, nil
}

// reference reads a cell, range, or whole column or row range. An identifier
// that is none of these is an unknown name.
func (p *parser) reference(sheet string, hasSheet bool) (node, error) {
	t := p.next()
	if t.kind == tokNumber && hasSheet && p.peek().kind == tokColon && isRowNumber(t.text) {
		return p.rowRange(sheet, hasSheet, t.text)
	}
	if t.kind != tokIdent {
		return nil, fmt.Errorf("expected a reference")
	}
	start, absCol, absRow, ok := parseCellRef(t.text)
	if !ok {
		column := ColumnIndex(strings.TrimPrefix(t.text, "$"))
		if column >= 0 && p.peek().kind == tokColon {
			p.next()
			end := p.next()
			other := ColumnIndex(strings.TrimPrefix(end.text, "$"))
			if end.kind != tokIdent || other < 0 {
				return nil, fmt.Errorf("invalid column range")
			}
			return rangeNode{sheet: sheet, hasSheet: hasSheet, whole: true,
				rng: normalizeRange(Cell{0, column}, Cell{MaxRows - 1, other})}, nil
		}
		if hasSheet {
			return nil, fmt.Errorf("invalid reference %q", t.text)
		}
		return identNode{name: t.text}, nil
	}
	if p.peek().kind != tokColon {
		if p.peek().kind == tokHash {
			p.next()
			return spillRefNode{sheet: sheet, hasSheet: hasSheet, cell: start}, nil
		}
		return refNode{sheet: sheet, hasSheet: hasSheet, cell: start, absCol: absCol, absRow: absRow}, nil
	}
	p.next()
	end := p.next()
	stop, _, _, ok := parseCellRef(end.text)
	if end.kind != tokIdent || !ok {
		return nil, fmt.Errorf("invalid range")
	}
	return rangeNode{sheet: sheet, hasSheet: hasSheet, rng: normalizeRange(start, stop)}, nil
}

func (p *parser) call(name string) (node, error) {
	args, err := p.parseArgList(name)
	if err != nil {
		return nil, err
	}
	return callNode{name: normalizeFunctionName(name), args: args}, nil
}

func (p *parser) parseArgList(name string) ([]node, error) {
	var args []node
	if p.peek().kind == tokRParen {
		p.next()
		return args, nil
	}
	for {
		if k := p.peek().kind; k == tokComma || k == tokSemicolon || k == tokRParen {
			args = append(args, emptyNode{})
		} else {
			arg, err := p.nest(p.comparison)
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
		}
		switch p.next().kind {
		case tokComma, tokSemicolon:
			continue
		case tokRParen:
			return args, nil
		default:
			return nil, fmt.Errorf("expected , or ) in %s", name)
		}
	}
}

// RenameSheetInFormula rewrites references to a renamed sheet in formula
// input. Other text, spacing and references are kept exactly.
func RenameSheetInFormula(raw, from, to string) string {
	if !IsFormula(raw) {
		return raw
	}
	tokens, err := tokenize(raw[1:])
	if err != nil {
		return raw
	}
	var out strings.Builder
	last := 0
	src := raw[1:]
	for _, t := range tokens {
		if t.kind == tokSheet && strings.EqualFold(t.text, from) {
			out.WriteString(src[last:t.start])
			out.WriteString(QuoteSheet(to) + "!")
			last = t.end
		}
	}
	if last == 0 {
		return raw
	}
	out.WriteString(src[last:])
	return "=" + out.String()
}
