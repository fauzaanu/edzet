package spreadsheets

func fnIfs(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 2 || len(args)%2 != 0 {
		return fail(ErrValue)
	}
	for i := 0; i < len(args); i += 2 {
		cond := e.scalarOf(sheet, args[i])
		if cond.Kind == KindError {
			return scalar(cond)
		}
		truth, failure := toBool(cond)
		if failure != nil {
			return scalar(*failure)
		}
		if truth {
			return e.eval(sheet, args[i+1])
		}
	}
	return fail(ErrNA)
}

func fnSwitch(e *Evaluator, sheet int, args []node) operand {
	if len(args) < 3 {
		return fail(ErrValue)
	}
	expr := e.scalarOf(sheet, args[0])
	if expr.Kind == KindError {
		return scalar(expr)
	}
	hasDefault := len(args)%2 == 0
	limit := len(args)
	if hasDefault {
		limit--
	}
	for i := 1; i < limit; i += 2 {
		cand := e.scalarOf(sheet, args[i])
		if cand.Kind == KindError {
			return scalar(cand)
		}
		if compareValues(expr, cand) == 0 {
			return e.eval(sheet, args[i+1])
		}
	}
	if hasDefault {
		return e.eval(sheet, args[len(args)-1])
	}
	return fail(ErrNA)
}

func fnXor(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, -1) {
		return fail(ErrValue)
	}
	seen := false
	trueCount := 0
	var failure *Value
	take := func(v Value, fromRange bool) bool {
		switch v.Kind {
		case KindError:
			cp := v
			failure = &cp
			return false
		case KindEmpty:
			return true
		case KindText:
			if fromRange {
				return true
			}
		}
		truth, bad := toBool(v)
		if bad != nil {
			failure = bad
			return false
		}
		seen = true
		if truth {
			trueCount++
		}
		return true
	}
	for _, arg := range args {
		value := e.eval(sheet, arg)
		if value.lambda != nil {
			return fail(ErrValue)
		}
		if value.arr != nil {
			for _, v := range value.arr.cells {
				if !take(v, true) {
					break
				}
			}
		} else if value.isRange {
			value.rng.each(e, func(v Value) bool { return take(v, true) })
		} else {
			take(value.value, false)
		}
		if failure != nil {
			return scalar(*failure)
		}
	}
	if !seen {
		return fail(ErrValue)
	}
	return scalar(Bool(trueCount%2 == 1))
}

func fnIfNA(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 2, 2) {
		return fail(ErrValue)
	}
	op := e.eval(sheet, args[0])
	if op.arr != nil {
		hasNA := false
		for _, v := range op.arr.cells {
			if v.Kind == KindError && v.Text == ErrNA {
				hasNA = true
				break
			}
		}
		if !hasNA {
			return op
		}
		fb := e.scalarOf(sheet, args[1])
		cells := make([]Value, len(op.arr.cells))
		for i, v := range op.arr.cells {
			if v.Kind == KindError && v.Text == ErrNA {
				cells[i] = fb
			} else {
				cells[i] = v
			}
		}
		return arrayOperand(op.arr.rows, op.arr.cols, cells)
	}
	v := e.extractScalar(op)
	if v.Kind == KindError && v.Text == ErrNA {
		return e.eval(sheet, args[1])
	}
	return op
}

func fnIsBlank(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	return scalar(Bool(e.scalarOf(sheet, args[0]).Kind == KindEmpty))
}

func fnIsNumber(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	return scalar(Bool(e.scalarOf(sheet, args[0]).Kind == KindNumber))
}

func fnIsText(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	return scalar(Bool(e.scalarOf(sheet, args[0]).Kind == KindText))
}

func fnIsLogical(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	return scalar(Bool(e.scalarOf(sheet, args[0]).Kind == KindBool))
}

func fnIsError(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	return scalar(Bool(e.scalarOf(sheet, args[0]).Kind == KindError))
}

func fnIsNA(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	return scalar(Bool(v.Kind == KindError && v.Text == ErrNA))
}

func fnIsErr(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	return scalar(Bool(v.Kind == KindError && v.Text != ErrNA))
}

func fnErrorType(e *Evaluator, sheet int, args []node) operand {
	if !arity(args, 1, 1) {
		return fail(ErrValue)
	}
	v := e.scalarOf(sheet, args[0])
	if v.Kind != KindError {
		return fail(ErrNA)
	}
	switch v.Text {
	case ErrNull:
		return scalar(Number(1))
	case ErrDiv0:
		return scalar(Number(2))
	case ErrValue:
		return scalar(Number(3))
	case ErrRef:
		return scalar(Number(4))
	case ErrName:
		return scalar(Number(5))
	case ErrNum:
		return scalar(Number(6))
	case ErrNA:
		return scalar(Number(7))
	case ErrSpill:
		return scalar(Number(9))
	case ErrBlocked:
		return scalar(Number(13))
	case ErrCalc:
		return scalar(Number(14))
	}
	return fail(ErrNA)
}

func fnNA(_ *Evaluator, _ int, args []node) operand {
	if !arity(args, 0, 0) {
		return fail(ErrValue)
	}
	return fail(ErrNA)
}
