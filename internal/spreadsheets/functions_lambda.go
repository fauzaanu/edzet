package spreadsheets

import (
	"math"
	"strings"
)

// Tier 3 functional and local-binding functions (9):
// LET, LAMBDA, MAP, REDUCE, SCAN, BYROW, BYCOL, MAKEARRAY, ISOMITTED.

func validBindingName(n node) (string, bool) {
	id, ok := n.(identNode)
	if !ok || id.name == "" || strings.ContainsRune(id.name, '$') {
		return "", false
	}
	return strings.ToUpper(id.name), true
}

func fnLet(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 3 || len(args)%2 == 0 {
		return fail(ErrValue)
	}
	env := &lexicalEnv{
		parent:   e.env,
		bindings: make(map[string]lexicalBinding, len(args)/2),
	}
	prevEnv := e.env
	e.env = env
	defer func() { e.env = prevEnv }()

	for i := 0; i < len(args)-1; i += 2 {
		name, ok := validBindingName(args[i])
		if !ok {
			return fail(ErrValue)
		}
		if isEmptyNode(args[i+1]) {
			return fail(ErrValue)
		}
		val := e.eval(sheet, args[i+1])
		env.bindings[name] = lexicalBinding{op: val, omitted: false}
	}
	if isEmptyNode(args[len(args)-1]) {
		return fail(ErrValue)
	}
	return e.eval(sheet, args[len(args)-1])
}

func fnLambda(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 1 {
		return fail(ErrValue)
	}
	body := args[len(args)-1]
	if isEmptyNode(body) {
		return fail(ErrValue)
	}
	params := make([]string, 0, len(args)-1)
	seen := make(map[string]bool, len(args)-1)
	for i := 0; i < len(args)-1; i++ {
		name, ok := validBindingName(args[i])
		if !ok || seen[name] {
			return fail(ErrValue)
		}
		seen[name] = true
		params = append(params, name)
	}
	return operand{
		lambda: &lambdaVal{
			params: params,
			body:   body,
			sheet:  sheet,
			env:    e.env,
		},
	}
}

func (e *Evaluator) invokeLambda(callSheet int, fn *lambdaVal, argNodes []node) operand {
	if e.lambdaDepth >= maxLambdaDepth {
		return fail(ErrNum)
	}
	if len(argNodes) > len(fn.params) {
		return fail(ErrValue)
	}
	callEnv := &lexicalEnv{
		parent:   fn.env,
		bindings: make(map[string]lexicalBinding, len(fn.params)),
	}
	for i, param := range fn.params {
		if i >= len(argNodes) || isEmptyNode(argNodes[i]) {
			callEnv.bindings[param] = lexicalBinding{
				op:      operand{value: Value{}, omitted: true},
				omitted: true,
			}
		} else {
			val := e.eval(callSheet, argNodes[i])
			val.omitted = false
			callEnv.bindings[param] = lexicalBinding{op: val, omitted: false}
		}
	}
	e.lambdaDepth++
	prevEnv := e.env
	e.env = callEnv
	defer func() {
		e.env = prevEnv
		e.lambdaDepth--
	}()
	return e.eval(fn.sheet, fn.body)
}

func (e *Evaluator) invokeLambdaOps(fn *lambdaVal, argOps []operand) operand {
	if e.lambdaDepth >= maxLambdaDepth {
		return fail(ErrNum)
	}
	if len(argOps) > len(fn.params) {
		return fail(ErrValue)
	}
	callEnv := &lexicalEnv{
		parent:   fn.env,
		bindings: make(map[string]lexicalBinding, len(fn.params)),
	}
	for i, param := range fn.params {
		if i >= len(argOps) {
			callEnv.bindings[param] = lexicalBinding{
				op:      operand{value: Value{}, omitted: true},
				omitted: true,
			}
		} else {
			op := argOps[i]
			callEnv.bindings[param] = lexicalBinding{op: op, omitted: op.omitted}
		}
	}
	e.lambdaDepth++
	prevEnv := e.env
	e.env = callEnv
	defer func() {
		e.env = prevEnv
		e.lambdaDepth--
	}()
	return e.eval(fn.sheet, fn.body)
}

func fnIsOmitted(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	if id, ok := args[0].(identNode); ok {
		b, found := e.lookupEnv(id.name)
		if !found {
			return fail(ErrName)
		}
		return scalar(Bool(b.omitted))
	}
	if isEmptyNode(args[0]) {
		return scalar(Bool(true))
	}
	return scalar(Bool(false))
}

func evalLambdaArg(e *Evaluator, sheet int, n node, expectedParams int) (*lambdaVal, *Value) {
	op := e.eval(sheet, n)
	if op.lambda == nil {
		if !op.isRange && op.arr == nil && op.value.Kind == KindError {
			cp := op.value
			return nil, &cp
		}
		err := Error(ErrValue)
		return nil, &err
	}
	if expectedParams >= 0 && len(op.lambda.params) != expectedParams {
		err := Error(ErrValue)
		return nil, &err
	}
	return op.lambda, nil
}

func fnMap(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 {
		return fail(ErrValue)
	}
	k := len(args) - 1
	fn, errVal := evalLambdaArg(e, sheet, args[k], k)
	if errVal != nil {
		return scalar(*errVal)
	}
	arrs := make([]*arrayVal, k)
	outRows, outCols := 0, 0
	for i := 0; i < k; i++ {
		arr, errVal := evalArrayArg(e, sheet, args[i], false)
		if errVal != nil {
			return scalar(*errVal)
		}
		if arr.rows == 0 || arr.cols == 0 {
			return fail(ErrCalc)
		}
		arrs[i] = arr
		if arr.rows > outRows {
			outRows = arr.rows
		}
		if arr.cols > outCols {
			outCols = arr.cols
		}
	}
	if err := checkArrayBounds(outRows, outCols); err != nil {
		return scalar(*err)
	}
	cells := make([]Value, outRows*outCols)
	callArgs := make([]operand, k)
	for r := 0; r < outRows; r++ {
		for c := 0; c < outCols; c++ {
			oob := false
			for i, a := range arrs {
				ar, rOk := broadcastIdx(r, a.rows)
				ac, cOk := broadcastIdx(c, a.cols)
				if !rOk || !cOk {
					oob = true
					break
				}
				callArgs[i] = scalar(a.cells[ar*a.cols+ac])
			}
			if oob {
				cells[r*outCols+c] = Error(ErrNA)
				continue
			}
			res := e.invokeLambdaOps(fn, callArgs)
			cells[r*outCols+c] = operandToScalarCell(e, res)
		}
	}
	return arrayOperand(outRows, outCols, cells)
}

func fnReduce(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	var acc operand
	var arrNode, lamNode node
	if len(args) == 3 {
		if isEmptyNode(args[0]) {
			acc = scalar(Value{})
		} else {
			acc = e.eval(sheet, args[0])
		}
		arrNode = args[1]
		lamNode = args[2]
	} else {
		acc = scalar(Value{})
		arrNode = args[0]
		lamNode = args[1]
	}
	fn, errVal := evalLambdaArg(e, sheet, lamNode, 2)
	if errVal != nil {
		return scalar(*errVal)
	}
	arr, errVal := evalArrayArg(e, sheet, arrNode, false)
	if errVal != nil {
		return scalar(*errVal)
	}
	for _, v := range arr.cells {
		acc = e.invokeLambdaOps(fn, []operand{acc, scalar(v)})
	}
	return acc
}

func fnScan(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 3) {
		return fail(ErrValue)
	}
	var acc operand
	var arrNode, lamNode node
	if len(args) == 3 {
		if isEmptyNode(args[0]) {
			acc = scalar(Value{})
		} else {
			acc = e.eval(sheet, args[0])
		}
		arrNode = args[1]
		lamNode = args[2]
	} else {
		acc = scalar(Value{})
		arrNode = args[0]
		lamNode = args[1]
	}
	fn, errVal := evalLambdaArg(e, sheet, lamNode, 2)
	if errVal != nil {
		return scalar(*errVal)
	}
	arr, errVal := evalArrayArg(e, sheet, arrNode, false)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	if err := checkArrayBounds(arr.rows, arr.cols); err != nil {
		return scalar(*err)
	}
	out := make([]Value, len(arr.cells))
	for i, v := range arr.cells {
		res := e.invokeLambdaOps(fn, []operand{acc, scalar(v)})
		val := operandToScalarCell(e, res)
		out[i] = val
		acc = scalar(val)
	}
	return arrayOperand(arr.rows, arr.cols, out)
}

func fnByRow(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], false)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	fn, errVal := evalLambdaArg(e, sheet, args[1], 1)
	if errVal != nil {
		return scalar(*errVal)
	}
	out := make([]Value, arr.rows)
	for r := 0; r < arr.rows; r++ {
		rowSlice := arr.cells[r*arr.cols : (r+1)*arr.cols]
		res := e.invokeLambdaOps(fn, []operand{arrayOperand(1, arr.cols, rowSlice)})
		out[r] = operandToScalarCell(e, res)
	}
	return arrayOperand(arr.rows, 1, out)
}

func fnByCol(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	arr, errVal := evalArrayArg(e, sheet, args[0], false)
	if errVal != nil {
		return scalar(*errVal)
	}
	if arr.rows == 0 || arr.cols == 0 {
		return fail(ErrCalc)
	}
	fn, errVal := evalLambdaArg(e, sheet, args[1], 1)
	if errVal != nil {
		return scalar(*errVal)
	}
	out := make([]Value, arr.cols)
	colBuf := make([]Value, arr.rows)
	for c := 0; c < arr.cols; c++ {
		for r := 0; r < arr.rows; r++ {
			colBuf[r] = arr.cells[r*arr.cols+c]
		}
		colCopy := make([]Value, arr.rows)
		copy(colCopy, colBuf)
		res := e.invokeLambdaOps(fn, []operand{arrayOperand(arr.rows, 1, colCopy)})
		out[c] = operandToScalarCell(e, res)
	}
	return arrayOperand(1, arr.cols, out)
}

func fnMakeArray(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 3, 3) {
		return fail(ErrValue)
	}
	rowsF, failure := numberArg(e, sheet, args[0])
	if failure != nil {
		return scalar(*failure)
	}
	colsF, failure := numberArg(e, sheet, args[1])
	if failure != nil {
		return scalar(*failure)
	}
	if math.IsNaN(rowsF) || math.IsInf(rowsF, 0) || math.IsNaN(colsF) || math.IsInf(colsF, 0) {
		return fail(ErrNum)
	}
	rows := int(math.Trunc(rowsF))
	cols := int(math.Trunc(colsF))
	if rows <= 0 || cols <= 0 {
		return fail(ErrValue)
	}
	if err := checkArrayBounds(rows, cols); err != nil {
		return scalar(*err)
	}
	fn, errVal := evalLambdaArg(e, sheet, args[2], 2)
	if errVal != nil {
		return scalar(*errVal)
	}
	out := make([]Value, rows*cols)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			res := e.invokeLambdaOps(fn, []operand{
				scalar(Number(float64(r + 1))),
				scalar(Number(float64(c + 1))),
			})
			out[r*cols+c] = operandToScalarCell(e, res)
		}
	}
	return arrayOperand(rows, cols, out)
}
