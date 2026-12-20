package spreadsheets

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ScriptValue is a JSON/YAML-serializable scalar cell value stored inside a
// workbook's ScriptCache.
type ScriptValue struct {
	Kind string  `json:"kind" yaml:"kind"`
	Num  float64 `json:"num,omitempty" yaml:"num,omitempty"`
	Text string  `json:"text,omitempty" yaml:"text,omitempty"`
	Bool bool    `json:"bool,omitempty" yaml:"bool,omitempty"`
}

// ScriptResult holds the cached output of a script formula (=GO, =PYTHON, =PY,
// or =R). Either Value (scalar), Matrix (2D rows x cols), or Error is populated.
type ScriptResult struct {
	// JSONValue preserves non-cell results for JSON callers. It is never cached.
	JSONValue   any             `json:"-" yaml:"-"`
	Fingerprint string          `json:"fingerprint,omitempty" yaml:"fingerprint,omitempty"`
	Lang        string          `json:"lang,omitempty" yaml:"lang,omitempty"`
	Value       *ScriptValue    `json:"value,omitempty" yaml:"value,omitempty"`
	Matrix      [][]ScriptValue `json:"matrix,omitempty" yaml:"matrix,omitempty"`
	Error       string          `json:"error,omitempty" yaml:"error,omitempty"`
	Stdout      string          `json:"stdout,omitempty" yaml:"stdout,omitempty"`
	RuntimeMs   int64           `json:"runtimeMs,omitempty" yaml:"runtimeMs,omitempty"`
}

// ScriptArg is one evaluated argument or xl(...) range snapshot passed to a
// script runner and included in the deterministic cache fingerprint.
type ScriptArg struct {
	Scalar *ScriptValue
	Matrix [][]ScriptValue // non-nil for multi-cell ranges / arrays
	Is1D   bool            // true when a 1xN or Nx1 range/array should bind as a 1D slice/list
}

// ScriptBindings selects JSON inputs and outputs instead of spreadsheet cells.
// A non-nil binding can carry an explicit null input.
type ScriptBindings struct {
	Input any   `json:"input"`
	Args  []any `json:"args"`
}

// ScriptRequest describes one trusted script invocation.
type ScriptRequest struct {
	JSON        *ScriptBindings
	Lang        string
	Code        string
	Sheet       string
	Cell        string
	Args        []ScriptArg
	XLSnapshots map[string]ScriptArg
	XLResolver  func(ref string) (any, error)
	Fingerprint string
}

// ScriptRunnerFunc executes a script formula for a trusted workbook.
type ScriptRunnerFunc func(req ScriptRequest) ScriptResult

// ScriptValueFromValue converts an evaluator Value into a serializable ScriptValue.
func ScriptValueFromValue(v Value) ScriptValue {
	switch v.Kind {
	case KindNumber:
		return ScriptValue{Kind: "number", Num: round15(v.Num)}
	case KindText:
		return ScriptValue{Kind: "text", Text: v.Text}
	case KindBool:
		return ScriptValue{Kind: "bool", Bool: v.Bool}
	case KindError:
		return ScriptValue{Kind: "error", Text: v.Text}
	default:
		return ScriptValue{Kind: "empty"}
	}
}

// ToValue converts a serialized ScriptValue back into an evaluator Value.
func (sv ScriptValue) ToValue() Value {
	switch sv.Kind {
	case "number":
		if math.IsNaN(sv.Num) || math.IsInf(sv.Num, 0) {
			return Error(ErrNum)
		}
		return Number(round15(sv.Num))
	case "text":
		return Text(sv.Text)
	case "bool":
		return Bool(sv.Bool)
	case "error":
		if IsErrorValue(sv.Text) {
			return Error(strings.ToUpper(sv.Text))
		}
		return Error(ErrParse)
	default:
		return Value{}
	}
}

// ToNative converts a ScriptValue to a plain Go value for script runtimes.
func (sv ScriptValue) ToNative() any {
	switch sv.Kind {
	case "number":
		return sv.Num
	case "text":
		return sv.Text
	case "bool":
		return sv.Bool
	case "error":
		return sv.Text
	default:
		return nil
	}
}

// ToNative converts a ScriptArg into a scalar, 1D []any, or 2D [][]any for scripts.
func (a ScriptArg) ToNative() any {
	if a.Scalar != nil {
		return a.Scalar.ToNative()
	}
	if a.Matrix == nil {
		return nil
	}
	rows := len(a.Matrix)
	if rows == 0 {
		return []any{}
	}
	if a.Is1D {
		var out []any
		for _, row := range a.Matrix {
			for _, cell := range row {
				out = append(out, cell.ToNative())
			}
		}
		return out
	}
	out := make([][]any, rows)
	for r, row := range a.Matrix {
		line := make([]any, len(row))
		for c, cell := range row {
			line[c] = cell.ToNative()
		}
		out[r] = line
	}
	return out
}

// NativeToScriptValue converts a plain Go/JSON scalar into a ScriptValue.
func NativeToScriptValue(v any) ScriptValue {
	switch x := v.(type) {
	case nil:
		return ScriptValue{Kind: "empty"}
	case ScriptValue:
		return x
	case Value:
		return ScriptValueFromValue(x)
	case bool:
		return ScriptValue{Kind: "bool", Bool: x}
	case int:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case int8:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case int16:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case int32:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case int64:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case uint:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case uint64:
		return ScriptValue{Kind: "number", Num: float64(x)}
	case float32:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return ScriptValue{Kind: "error", Text: ErrNum}
		}
		return ScriptValue{Kind: "number", Num: round15(f)}
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ScriptValue{Kind: "error", Text: ErrNum}
		}
		return ScriptValue{Kind: "number", Num: round15(x)}
	case string:
		if len(x) > 0 && x[0] == '#' && IsErrorValue(x) {
			return ScriptValue{Kind: "error", Text: strings.ToUpper(x)}
		}
		return ScriptValue{Kind: "text", Text: x}
	default:
		return ScriptValue{Kind: "text", Text: fmt.Sprint(x)}
	}
}

// NativeToScriptResult converts a Go scalar, 1D slice, or 2D slice into a ScriptResult.
// 1D slices spill vertically (N x 1); 2D slices spill as rows x cols.
func NativeToScriptResult(lang string, v any) ScriptResult {
	res := ScriptResult{Lang: lang}
	if v == nil {
		sv := ScriptValue{Kind: "empty"}
		res.Value = &sv
		return res
	}
	if rows, ok := asNativeMatrix(v); ok {
		if len(rows) == 0 {
			res.Error = ErrCalc
			return res
		}
		maxCols := 0
		for _, row := range rows {
			if len(row) > maxCols {
				maxCols = len(row)
			}
		}
		if maxCols == 0 {
			res.Error = ErrCalc
			return res
		}
		if errVal := checkArrayBounds(len(rows), maxCols); errVal != nil {
			res.Error = errVal.Text
			return res
		}
		matrix := make([][]ScriptValue, len(rows))
		for r, row := range rows {
			line := make([]ScriptValue, maxCols)
			for c := 0; c < maxCols; c++ {
				if c < len(row) {
					line[c] = NativeToScriptValue(row[c])
				} else {
					line[c] = ScriptValue{Kind: "empty"}
				}
			}
			matrix[r] = line
		}
		res.Matrix = matrix
		return res
	}
	sv := NativeToScriptValue(v)
	res.Value = &sv
	return res
}

func asNativeMatrix(v any) ([][]any, bool) {
	switch s := v.(type) {
	case [][]any:
		return s, true
	case [][]float64:
		out := make([][]any, len(s))
		for i, row := range s {
			line := make([]any, len(row))
			for j, cell := range row {
				line[j] = cell
			}
			out[i] = line
		}
		return out, true
	case [][]string:
		out := make([][]any, len(s))
		for i, row := range s {
			line := make([]any, len(row))
			for j, cell := range row {
				line[j] = cell
			}
			out[i] = line
		}
		return out, true
	case []any:
		if len(s) == 0 {
			return [][]any{}, true
		}
		hasNested := false
		for _, item := range s {
			if _, ok := asNativeRow(item); ok {
				hasNested = true
				break
			}
		}
		if hasNested {
			out := make([][]any, len(s))
			for i, item := range s {
				if row, ok := asNativeRow(item); ok {
					out[i] = row
				} else {
					out[i] = []any{item}
				}
			}
			return out, true
		}
		// 1D slice spills vertically (N rows x 1 col).
		out := make([][]any, len(s))
		for i, item := range s {
			out[i] = []any{item}
		}
		return out, true
	case []float64:
		out := make([][]any, len(s))
		for i, item := range s {
			out[i] = []any{item}
		}
		return out, true
	case []int:
		out := make([][]any, len(s))
		for i, item := range s {
			out[i] = []any{item}
		}
		return out, true
	case []string:
		out := make([][]any, len(s))
		for i, item := range s {
			out[i] = []any{item}
		}
		return out, true
	case []bool:
		out := make([][]any, len(s))
		for i, item := range s {
			out[i] = []any{item}
		}
		return out, true
	}
	return nil, false
}

func asNativeRow(v any) ([]any, bool) {
	switch s := v.(type) {
	case []any:
		return s, true
	case []float64:
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out, true
	case []int:
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out, true
	case []string:
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out, true
	case []bool:
		out := make([]any, len(s))
		for i, x := range s {
			out[i] = x
		}
		return out, true
	}
	return nil, false
}

func cloneScriptCache(src map[string]ScriptResult) map[string]ScriptResult {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ScriptResult, len(src))
	for k, v := range src {
		cp := v
		if v.Value != nil {
			sv := *v.Value
			cp.Value = &sv
		}
		if len(v.Matrix) > 0 {
			cp.Matrix = make([][]ScriptValue, len(v.Matrix))
			for i, row := range v.Matrix {
				cp.Matrix[i] = slices.Clone(row)
			}
		}
		out[k] = cp
	}
	return out
}

var xlRefCallRe = regexp.MustCompile(`\bxl\s*\(\s*(?:"([^"]+)"|'([^']+)')\s*\)`)

// ExtractXLRefs extracts unique literal range/cell references from xl("...") or
// xl('...') calls in script code, sorted deterministically.
func ExtractXLRefs(code string) []string {
	matches := xlRefCallRe.FindAllStringSubmatch(code, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	refs := make([]string, 0, len(matches))
	for _, m := range matches {
		ref := m[1]
		if ref == "" {
			ref = m[2]
		}
		ref = strings.TrimSpace(ref)
		if ref != "" && !seen[ref] {
			seen[ref] = true
			refs = append(refs, ref)
		}
	}
	sort.Strings(refs)
	return refs
}

func writeCanonicalString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
}

func writeCanonicalScriptValue(b *strings.Builder, sv ScriptValue) {
	switch sv.Kind {
	case "number":
		b.WriteString("N:")
		b.WriteString(NumberText(sv.Num))
	case "text":
		b.WriteString("T:")
		writeCanonicalString(b, sv.Text)
	case "bool":
		if sv.Bool {
			b.WriteString("B:1")
		} else {
			b.WriteString("B:0")
		}
	case "error":
		b.WriteString("X:")
		writeCanonicalString(b, strings.ToUpper(sv.Text))
	default:
		b.WriteByte('E')
	}
}

func writeCanonicalScriptArg(b *strings.Builder, arg ScriptArg) {
	if arg.Scalar != nil {
		b.WriteString("S(")
		writeCanonicalScriptValue(b, *arg.Scalar)
		b.WriteByte(')')
		return
	}
	rows := len(arg.Matrix)
	cols := 0
	if rows > 0 {
		cols = len(arg.Matrix[0])
	}
	b.WriteString("M(")
	b.WriteString(strconv.Itoa(rows))
	b.WriteByte('x')
	b.WriteString(strconv.Itoa(cols))
	if arg.Is1D {
		b.WriteString(",1d")
	}
	b.WriteString(":[")
	first := true
	for _, row := range arg.Matrix {
		for _, cell := range row {
			if !first {
				b.WriteByte(',')
			}
			first = false
			writeCanonicalScriptValue(b, cell)
		}
	}
	b.WriteString("])")
}

// ScriptFingerprint computes a deterministic SHA-256 cache key matching the
// TypeScript formulaScript.ts engine byte-for-byte.
func ScriptFingerprint(lang, code string, args []ScriptArg, xlSnapshots map[string]ScriptArg) string {
	var b strings.Builder
	b.WriteString("v1|lang=")
	b.WriteString(lang)
	b.WriteString("|code=")
	writeCanonicalString(&b, code)
	b.WriteString("|args=[")
	for i, arg := range args {
		if i > 0 {
			b.WriteByte(',')
		}
		writeCanonicalScriptArg(&b, arg)
	}
	b.WriteString("]|xl={")
	if len(xlSnapshots) > 0 {
		keys := make([]string, 0, len(xlSnapshots))
		for k := range xlSnapshots {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanonicalString(&b, k)
			b.WriteByte(':')
			writeCanonicalScriptArg(&b, xlSnapshots[k])
		}
	}
	b.WriteByte('}')
	sum := sha256.Sum256([]byte(b.String()))
	return "v1:" + hex.EncodeToString(sum[:])
}

func operandToScriptArg(e *Evaluator, op operand) (ScriptArg, *Value) {
	if op.lambda != nil {
		errVal := Error(ErrValue)
		return ScriptArg{}, &errVal
	}
	if op.arr != nil {
		if op.arr.rows == 1 && op.arr.cols == 1 {
			sv := ScriptValueFromValue(op.arr.cells[0])
			return ScriptArg{Scalar: &sv}, nil
		}
		matrix := make([][]ScriptValue, op.arr.rows)
		for r := 0; r < op.arr.rows; r++ {
			line := make([]ScriptValue, op.arr.cols)
			for c := 0; c < op.arr.cols; c++ {
				line[c] = ScriptValueFromValue(op.arr.cells[r*op.arr.cols+c])
			}
			matrix[r] = line
		}
		return ScriptArg{Matrix: matrix, Is1D: op.arr.rows == 1 || op.arr.cols == 1}, nil
	}
	if op.isRange {
		if op.rng.rows() == 1 && op.rng.cols() == 1 && !op.rng.empty {
			sv := ScriptValueFromValue(op.rng.at(e, 0, 0))
			return ScriptArg{Scalar: &sv}, nil
		}
		arr, errVal := rangeToArray(e, op.rng)
		if errVal != nil {
			return ScriptArg{}, errVal
		}
		matrix := make([][]ScriptValue, arr.rows)
		for r := 0; r < arr.rows; r++ {
			line := make([]ScriptValue, arr.cols)
			for c := 0; c < arr.cols; c++ {
				line[c] = ScriptValueFromValue(arr.cells[r*arr.cols+c])
			}
			matrix[r] = line
		}
		return ScriptArg{Matrix: matrix, Is1D: arr.rows == 1 || arr.cols == 1}, nil
	}
	sv := ScriptValueFromValue(op.value)
	return ScriptArg{Scalar: &sv}, nil
}

func resolveXLRefToScriptArg(e *Evaluator, sheet int, ref string) (ScriptArg, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ScriptArg{}, fmt.Errorf("empty reference")
	}
	parsed, err := ParseFormula(ref)
	if err != nil {
		return ScriptArg{}, fmt.Errorf("invalid reference %q", ref)
	}
	switch parsed.(type) {
	case refNode, rangeNode, spillRefNode:
	default:
		return ScriptArg{}, fmt.Errorf("expected cell or range reference, got %q", ref)
	}
	op := e.eval(sheet, parsed)
	arg, errVal := operandToScriptArg(e, op)
	if errVal != nil {
		return ScriptArg{}, fmt.Errorf("%s", errVal.Text)
	}
	return arg, nil
}

func scriptResultToOperand(res ScriptResult) operand {
	if res.Error != "" {
		if IsErrorValue(res.Error) {
			return fail(strings.ToUpper(res.Error))
		}
		return fail(ErrParse)
	}
	if len(res.Matrix) > 0 {
		rows := len(res.Matrix)
		cols := 0
		for _, row := range res.Matrix {
			if len(row) > cols {
				cols = len(row)
			}
		}
		if rows == 0 || cols == 0 {
			return fail(ErrCalc)
		}
		if errVal := checkArrayBounds(rows, cols); errVal != nil {
			return scalar(*errVal)
		}
		cells := make([]Value, rows*cols)
		for r, row := range res.Matrix {
			for c := 0; c < cols; c++ {
				if c < len(row) {
					cells[r*cols+c] = row[c].ToValue()
				}
			}
		}
		return arrayOperand(rows, cols, cells)
	}
	if res.Value != nil {
		return scalar(res.Value.ToValue())
	}
	return scalar(Value{})
}

func fnScript(lang string) function {
	return func(e *Evaluator, sheet int, args []node) operand {
		if !arity(args, 1, -1) {
			return fail(ErrValue)
		}
		codeVal := e.scalarOf(sheet, args[0])
		if codeVal.Kind == KindError {
			return scalar(codeVal)
		}
		if codeVal.Kind != KindText {
			return fail(ErrValue)
		}
		code := codeVal.Text
		if strings.TrimSpace(code) == "" {
			return fail(ErrValue)
		}

		// Evaluate all optional arguments so dependency tracking & shifting work.
		evalArgs := make([]ScriptArg, 0, len(args)-1)
		for _, argNode := range args[1:] {
			op := e.eval(sheet, argNode)
			arg, errVal := operandToScriptArg(e, op)
			if errVal != nil {
				return scalar(*errVal)
			}
			evalArgs = append(evalArgs, arg)
		}

		// Resolve statically referenced xl("...") ranges for deterministic cache keys.
		xlRefs := ExtractXLRefs(code)
		var xlSnapshots map[string]ScriptArg
		if len(xlRefs) > 0 {
			xlSnapshots = make(map[string]ScriptArg, len(xlRefs))
			for _, ref := range xlRefs {
				if snap, err := resolveXLRefToScriptArg(e, sheet, ref); err == nil {
					xlSnapshots[ref] = snap
				}
			}
		}

		fp := ScriptFingerprint(lang, code, evalArgs, xlSnapshots)

		sheetName := ""
		if sheet >= 0 && sheet < len(e.wb.Sheets) && e.wb.Sheets[sheet] != nil {
			sheetName = e.wb.Sheets[sheet].Name
		}
		cellName := ""
		cellCacheKey := ""
		if e.hasCurrentCell {
			cellName = e.currentCell.String()
			if sheetName != "" {
				cellCacheKey = sheetName + "!" + cellName
			} else {
				cellCacheKey = cellName
			}
		}

		if e.scriptRunner != nil {
			if e.scriptCache != nil {
				if cached, ok := e.scriptCache[fp]; ok && (cached.Fingerprint == "" || cached.Fingerprint == fp) {
					return scriptResultToOperand(cached)
				}
			}
			req := ScriptRequest{
				Lang:        lang,
				Code:        code,
				Sheet:       sheetName,
				Cell:        cellName,
				Args:        evalArgs,
				XLSnapshots: xlSnapshots,
				XLResolver: func(ref string) (any, error) {
					snap, err := resolveXLRefToScriptArg(e, sheet, ref)
					if err != nil {
						return nil, err
					}
					return snap.ToNative(), nil
				},
				Fingerprint: fp,
			}
			res := e.scriptRunner(req)
			res.Fingerprint = fp
			if res.Lang == "" {
				res.Lang = lang
			}
			if e.scriptCache != nil {
				e.scriptCache[fp] = res
			}
			return scriptResultToOperand(res)
		}

		// Untrusted / read-only evaluation: check cache by fingerprint or cell key.
		if e.scriptCache != nil {
			if cached, ok := e.scriptCache[fp]; ok && (cached.Fingerprint == "" || cached.Fingerprint == fp) {
				return scriptResultToOperand(cached)
			}
			if cellCacheKey != "" {
				if cached, ok := e.scriptCache[cellCacheKey]; ok && (cached.Fingerprint == "" || cached.Fingerprint == fp) {
					return scriptResultToOperand(cached)
				}
			}
			if cellName != "" && sheet == 0 {
				if cached, ok := e.scriptCache[cellName]; ok && (cached.Fingerprint == "" || cached.Fingerprint == fp) {
					return scriptResultToOperand(cached)
				}
			}
		}

		return fail(ErrBlocked)
	}
}
