package spreadsheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	goScriptMaxSteps       = 200_000
	goScriptMaxRecursion   = 128
	goScriptDefaultTimeout = 5 * time.Second
)

// RunGoScript evaluates a Go-subset expression or statement block inside
// Edzet's built-in zero-dependency sandboxed interpreter. It never invokes any
// external binary and cannot access os, exec, net, syscall, or the filesystem.
func RunGoScript(ctx context.Context, req ScriptRequest) ScriptResult {
	start := time.Now()
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, goScriptDefaultTimeout)
		defer cancel()
	}

	code := strings.TrimSpace(req.Code)
	if code == "" {
		return ScriptResult{Lang: "go", Error: ErrValue, RuntimeMs: time.Since(start).Milliseconds()}
	}

	interp := newGoInterp(ctx, req)
	val, err := interp.run(code)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return ScriptResult{
			Lang:      "go",
			Error:     err.Error(),
			Stdout:    interp.stdout.String(),
			RuntimeMs: elapsed,
		}
	}
	if req.JSON != nil {
		if !boundedGoValue(unwrapSingle(val)) {
			return ScriptResult{Lang: RuntimeGo, Error: "script output is cyclic, too deeply nested or exceeds output limit", RuntimeMs: elapsed}
		}
		return ScriptResult{Lang: RuntimeGo, JSONValue: unwrapSingle(val), Stdout: interp.stdout.String(), RuntimeMs: elapsed}
	}
	res := NativeToScriptResult("go", unwrapSingle(val))
	res.Stdout = interp.stdout.String()
	res.RuntimeMs = elapsed
	return res
}

// A short script can create cycles or exponentially shared lists. Check the
// expanded size before recursive formatting, aggregation or JSON encoding.
func boundedGoValue(value any) bool {
	left := maxScriptOutputBytes
	var visit func(any, int) bool
	visit = func(v any, depth int) bool {
		left--
		if left < 0 || depth > goScriptMaxRecursion {
			return false
		}
		switch x := v.(type) {
		case string:
			left -= len(x)
		case []any:
			for _, item := range x {
				if !visit(item, depth+1) {
					return false
				}
			}
		case map[string]any:
			for key, item := range x {
				left -= len(key)
				if !visit(item, depth+1) {
					return false
				}
			}
		}
		return left >= 0
	}
	return visit(value, 0)
}

type goPkg map[string]any
type goBuiltin func(interp *goInterp, args []any) (any, error)

type goMultiVal struct {
	vals []any
}

type goErrVal struct {
	msg string
}

func (e goErrVal) Error() string { return e.msg }

type goPtr struct {
	scope *goScope
	name  string
}

type goFunc struct {
	params []string
	body   *ast.BlockStmt
	env    *goScope
}

type goScope struct {
	parent *goScope
	vars   map[string]any
}

func newGoScope(parent *goScope) *goScope {
	return &goScope{parent: parent, vars: map[string]any{}}
}

func (s *goScope) get(name string) (any, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if v, ok := cur.vars[name]; ok {
			return v, true
		}
	}
	return nil, false
}

func (s *goScope) setExisting(name string, val any) bool {
	for cur := s; cur != nil; cur = cur.parent {
		if _, ok := cur.vars[name]; ok {
			cur.vars[name] = val
			return true
		}
	}
	return false
}

func (s *goScope) define(name string, val any) {
	if name == "_" {
		return
	}
	s.vars[name] = val
}

type flowKind int

const (
	flowNone flowKind = iota
	flowReturn
	flowBreak
	flowContinue
)

type stmtOutcome struct {
	flow    flowKind
	val     any
	hasExpr bool
}

type goInterp struct {
	stdout   strings.Builder
	ctx      context.Context
	root     *goScope
	steps    int
	maxSteps int
	depth    int
	maxDepth int
}

func newGoInterp(ctx context.Context, req ScriptRequest) *goInterp {
	root := newGoScope(nil)
	root.vars["true"] = true
	root.vars["false"] = false
	root.vars["nil"] = nil

	// Pre-bind args and arg1..argN.
	if req.JSON != nil {
		root.vars["input"] = normalizeGoInput(req.JSON.Input)
	}
	args := req.nativeArgs()
	boundArgs := make([]any, len(args))
	for i, arg := range args {
		v := normalizeGoInput(arg)
		boundArgs[i] = v
		root.vars[fmt.Sprintf("arg%d", i+1)] = v
	}
	root.vars["args"] = boundArgs

	// Pre-bind read-only xl(ref) helper.
	root.vars["xl"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("xl expects 1 string reference argument")
		}
		ref, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("xl reference must be a string")
		}
		if req.XLResolver != nil {
			v, err := req.XLResolver(ref)
			if err != nil {
				return nil, err
			}
			return normalizeGoInput(v), nil
		}
		if req.XLSnapshots != nil {
			if snap, ok := req.XLSnapshots[strings.TrimSpace(ref)]; ok {
				return normalizeGoInput(snap.ToNative()), nil
			}
		}
		return nil, fmt.Errorf("xl(%q): reference unavailable", ref)
	})

	installGoBuiltins(root)
	installGoPackages(root)

	return &goInterp{
		ctx:      ctx,
		root:     root,
		maxSteps: goScriptMaxSteps,
		maxDepth: goScriptMaxRecursion,
	}
}

func normalizeGoInput(v any) any {
	switch x := v.(type) {
	case map[string]any:
		cp := make(map[string]any, len(x))
		for k, item := range x {
			cp[k] = normalizeGoInput(item)
		}
		return cp
	case [][]any:
		out := make([]any, len(x))
		for i, row := range x {
			cp := make([]any, len(row))
			copy(cp, row)
			out[i] = cp
		}
		return out
	case []any:
		cp := make([]any, len(x))
		for i, item := range x {
			cp[i] = normalizeGoInput(item)
		}
		return cp
	default:
		return v
	}
}

func (g *goInterp) step() error {
	g.steps++
	if g.steps > g.maxSteps {
		return fmt.Errorf("go script exceeded step limit (%d)", g.maxSteps)
	}
	if g.steps&0xff == 0 {
		if err := g.ctx.Err(); err != nil {
			return fmt.Errorf("go script timed out: %w", err)
		}
	}
	return nil
}

func (g *goInterp) run(code string) (any, error) {
	// 1. Try single-expression mode first.
	if expr, err := goparser.ParseExpr(code); err == nil {
		v, err := g.evalExpr(g.root, expr)
		if err != nil {
			return nil, err
		}
		return unwrapSingleOrErr(v)
	}

	// 2. Wrap as statement block inside a synthetic function.
	fset := gotoken.NewFileSet()
	wrapped := "package edzetscript\nfunc _edzet_main() any {\n" + code + "\n}\n"
	file, err := goparser.ParseFile(fset, "script.go", wrapped, 0)
	if err != nil {
		return nil, fmt.Errorf("syntax error: %w", err)
	}
	if len(file.Decls) != 1 {
		return nil, fmt.Errorf("invalid script structure")
	}
	fn, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok || fn.Body == nil {
		return nil, fmt.Errorf("invalid script body")
	}

	scope := newGoScope(g.root)
	out, err := g.evalBlock(scope, fn.Body, true)
	if err != nil {
		return nil, err
	}
	if out.flow == flowReturn || out.hasExpr {
		return unwrapSingleOrErr(out.val)
	}
	return nil, nil
}

func unwrapSingle(v any) any {
	if mv, ok := v.(goMultiVal); ok {
		if len(mv.vals) == 0 {
			return nil
		}
		return mv.vals[0]
	}
	return v
}

func unwrapSingleOrErr(v any) (any, error) {
	if mv, ok := v.(goMultiVal); ok {
		if len(mv.vals) == 0 {
			return nil, nil
		}
		if last := mv.vals[len(mv.vals)-1]; last != nil {
			if ge, ok := last.(goErrVal); ok {
				return nil, errors.New(ge.msg)
			}
			if err, ok := last.(error); ok {
				return nil, err
			}
		}
		return mv.vals[0], nil
	}
	return v, nil
}

func (g *goInterp) evalBlock(scope *goScope, block *ast.BlockStmt, captureLastExpr bool) (stmtOutcome, error) {
	var lastExprVal any
	hasLastExpr := false
	for idx, stmt := range block.List {
		if err := g.step(); err != nil {
			return stmtOutcome{}, err
		}
		isLast := idx == len(block.List)-1
		out, err := g.evalStmt(scope, stmt)
		if err != nil {
			return stmtOutcome{}, err
		}
		if out.flow != flowNone {
			return out, nil
		}
		if captureLastExpr && isLast && out.hasExpr {
			lastExprVal = out.val
			hasLastExpr = true
		}
	}
	return stmtOutcome{val: lastExprVal, hasExpr: hasLastExpr}, nil
}

func (g *goInterp) evalStmt(scope *goScope, stmt ast.Stmt) (stmtOutcome, error) {
	if err := g.step(); err != nil {
		return stmtOutcome{}, err
	}
	switch s := stmt.(type) {
	case *ast.EmptyStmt:
		return stmtOutcome{}, nil
	case *ast.BlockStmt:
		return g.evalBlock(newGoScope(scope), s, false)
	case *ast.ExprStmt:
		v, err := g.evalExpr(scope, s.X)
		if err != nil {
			return stmtOutcome{}, err
		}
		return stmtOutcome{val: v, hasExpr: true}, nil
	case *ast.ReturnStmt:
		if len(s.Results) == 0 {
			return stmtOutcome{flow: flowReturn, val: nil}, nil
		}
		if len(s.Results) == 1 {
			v, err := g.evalExpr(scope, s.Results[0])
			if err != nil {
				return stmtOutcome{}, err
			}
			return stmtOutcome{flow: flowReturn, val: v}, nil
		}
		vals := make([]any, len(s.Results))
		for i, r := range s.Results {
			v, err := g.evalExpr(scope, r)
			if err != nil {
				return stmtOutcome{}, err
			}
			u, err := unwrapSingleOrErr(v)
			if err != nil {
				return stmtOutcome{}, err
			}
			vals[i] = u
		}
		return stmtOutcome{flow: flowReturn, val: goMultiVal{vals: vals}}, nil
	case *ast.BranchStmt:
		switch s.Tok {
		case gotoken.BREAK:
			return stmtOutcome{flow: flowBreak}, nil
		case gotoken.CONTINUE:
			return stmtOutcome{flow: flowContinue}, nil
		default:
			return stmtOutcome{}, fmt.Errorf("unsupported branch statement %s", s.Tok)
		}
	case *ast.DeclStmt:
		gen, ok := s.Decl.(*ast.GenDecl)
		if !ok || (gen.Tok != gotoken.VAR && gen.Tok != gotoken.CONST) {
			return stmtOutcome{}, fmt.Errorf("unsupported declaration")
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				return stmtOutcome{}, fmt.Errorf("unsupported declaration spec")
			}
			if len(vs.Values) == 0 {
				zv := zeroValueForType(vs.Type)
				for _, name := range vs.Names {
					scope.define(name.Name, zv)
				}
				continue
			}
			vals, err := g.evalRhsValues(scope, vs.Values, len(vs.Names))
			if err != nil {
				return stmtOutcome{}, err
			}
			for i, name := range vs.Names {
				scope.define(name.Name, vals[i])
			}
		}
		return stmtOutcome{}, nil
	case *ast.AssignStmt:
		return stmtOutcome{}, g.evalAssign(scope, s)
	case *ast.IncDecStmt:
		delta := 1.0
		if s.Tok == gotoken.DEC {
			delta = -1.0
		}
		cur, err := g.evalExpr(scope, s.X)
		if err != nil {
			return stmtOutcome{}, err
		}
		next, err := addNumbers(cur, delta, isIntVal(cur))
		if err != nil {
			return stmtOutcome{}, err
		}
		return stmtOutcome{}, g.assignTarget(scope, s.X, next)
	case *ast.IfStmt:
		ifScope := newGoScope(scope)
		if s.Init != nil {
			if _, err := g.evalStmt(ifScope, s.Init); err != nil {
				return stmtOutcome{}, err
			}
		}
		cond, err := g.evalBool(ifScope, s.Cond)
		if err != nil {
			return stmtOutcome{}, err
		}
		if cond {
			return g.evalBlock(newGoScope(ifScope), s.Body, false)
		}
		if s.Else != nil {
			return g.evalStmt(ifScope, s.Else)
		}
		return stmtOutcome{}, nil
	case *ast.ForStmt:
		loopScope := newGoScope(scope)
		if s.Init != nil {
			if _, err := g.evalStmt(loopScope, s.Init); err != nil {
				return stmtOutcome{}, err
			}
		}
		for {
			if err := g.step(); err != nil {
				return stmtOutcome{}, err
			}
			if s.Cond != nil {
				ok, err := g.evalBool(loopScope, s.Cond)
				if err != nil {
					return stmtOutcome{}, err
				}
				if !ok {
					break
				}
			}
			out, err := g.evalBlock(newGoScope(loopScope), s.Body, false)
			if err != nil {
				return stmtOutcome{}, err
			}
			if out.flow == flowReturn {
				return out, nil
			}
			if out.flow == flowBreak {
				break
			}
			if s.Post != nil {
				if _, err := g.evalStmt(loopScope, s.Post); err != nil {
					return stmtOutcome{}, err
				}
			}
		}
		return stmtOutcome{}, nil
	case *ast.RangeStmt:
		return g.evalRange(scope, s)
	case *ast.SwitchStmt:
		return g.evalSwitch(scope, s)
	default:
		return stmtOutcome{}, fmt.Errorf("unsupported statement %T", stmt)
	}
}

func (g *goInterp) evalRange(scope *goScope, s *ast.RangeStmt) (stmtOutcome, error) {
	raw, err := g.evalExpr(scope, s.X)
	if err != nil {
		return stmtOutcome{}, err
	}
	target, err := unwrapSingleOrErr(raw)
	if err != nil {
		return stmtOutcome{}, err
	}

	bind := func(iterScope *goScope, k, v any) error {
		if s.Key != nil {
			if s.Tok == gotoken.DEFINE {
				if id, ok := s.Key.(*ast.Ident); ok {
					iterScope.define(id.Name, k)
				}
			} else if err := g.assignTarget(iterScope, s.Key, k); err != nil {
				return err
			}
		}
		if s.Value != nil {
			if s.Tok == gotoken.DEFINE {
				if id, ok := s.Value.(*ast.Ident); ok {
					iterScope.define(id.Name, v)
				}
			} else if err := g.assignTarget(iterScope, s.Value, v); err != nil {
				return err
			}
		}
		return nil
	}

	runIter := func(k, v any) (stmtOutcome, bool, error) {
		if err := g.step(); err != nil {
			return stmtOutcome{}, false, err
		}
		iterScope := newGoScope(scope)
		if err := bind(iterScope, k, v); err != nil {
			return stmtOutcome{}, false, err
		}
		out, err := g.evalBlock(iterScope, s.Body, false)
		if err != nil {
			return stmtOutcome{}, false, err
		}
		if out.flow == flowReturn {
			return out, false, nil
		}
		if out.flow == flowBreak {
			return stmtOutcome{}, false, nil
		}
		return stmtOutcome{}, true, nil
	}

	switch seq := target.(type) {
	case nil:
		return stmtOutcome{}, nil
	case []any:
		for i, item := range seq {
			out, cont, err := runIter(int64(i), item)
			if err != nil || !cont {
				return out, err
			}
		}
	case string:
		for i, r := range seq {
			out, cont, err := runIter(int64(i), int64(r))
			if err != nil || !cont {
				return out, err
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(seq))
		for k := range seq {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out, cont, err := runIter(k, seq[k])
			if err != nil || !cont {
				return out, err
			}
		}
	case int64:
		for i := int64(0); i < seq; i++ {
			out, cont, err := runIter(i, nil)
			if err != nil || !cont {
				return out, err
			}
		}
	case float64:
		n := int64(seq)
		for i := int64(0); i < n; i++ {
			out, cont, err := runIter(i, nil)
			if err != nil || !cont {
				return out, err
			}
		}
	default:
		return stmtOutcome{}, fmt.Errorf("cannot range over %T", target)
	}
	return stmtOutcome{}, nil
}

func (g *goInterp) evalSwitch(scope *goScope, s *ast.SwitchStmt) (stmtOutcome, error) {
	swScope := newGoScope(scope)
	if s.Init != nil {
		if _, err := g.evalStmt(swScope, s.Init); err != nil {
			return stmtOutcome{}, err
		}
	}
	hasTag := s.Tag != nil
	var tagVal any = true
	if hasTag {
		v, err := g.evalExpr(swScope, s.Tag)
		if err != nil {
			return stmtOutcome{}, err
		}
		tagVal, err = unwrapSingleOrErr(v)
		if err != nil {
			return stmtOutcome{}, err
		}
	}

	var defaultClause *ast.CaseClause
	for _, item := range s.Body.List {
		clause, ok := item.(*ast.CaseClause)
		if !ok {
			continue
		}
		if clause.List == nil {
			defaultClause = clause
			continue
		}
		matched := false
		for _, expr := range clause.List {
			v, err := g.evalExpr(swScope, expr)
			if err != nil {
				return stmtOutcome{}, err
			}
			u, err := unwrapSingleOrErr(v)
			if err != nil {
				return stmtOutcome{}, err
			}
			if hasTag {
				if valuesEqual(tagVal, u) {
					matched = true
					break
				}
			} else {
				if b, ok := u.(bool); ok && b {
					matched = true
					break
				}
			}
		}
		if matched {
			return g.evalCaseBody(newGoScope(swScope), clause.Body)
		}
	}
	if defaultClause != nil {
		return g.evalCaseBody(newGoScope(swScope), defaultClause.Body)
	}
	return stmtOutcome{}, nil
}

func (g *goInterp) evalCaseBody(scope *goScope, stmts []ast.Stmt) (stmtOutcome, error) {
	for _, stmt := range stmts {
		out, err := g.evalStmt(scope, stmt)
		if err != nil {
			return stmtOutcome{}, err
		}
		if out.flow == flowBreak {
			return stmtOutcome{}, nil
		}
		if out.flow != flowNone {
			return out, nil
		}
	}
	return stmtOutcome{}, nil
}

func (g *goInterp) evalRhsValues(scope *goScope, rhs []ast.Expr, want int) ([]any, error) {
	if len(rhs) == 1 && want > 1 {
		v, err := g.evalExpr(scope, rhs[0])
		if err != nil {
			return nil, err
		}
		if mv, ok := v.(goMultiVal); ok && len(mv.vals) == want {
			return mv.vals, nil
		}
		return nil, fmt.Errorf("assignment count mismatch: %d = 1", want)
	}
	if len(rhs) != want {
		return nil, fmt.Errorf("assignment count mismatch: %d = %d", want, len(rhs))
	}
	vals := make([]any, want)
	for i, expr := range rhs {
		v, err := g.evalExpr(scope, expr)
		if err != nil {
			return nil, err
		}
		u, err := unwrapSingleOrErr(v)
		if err != nil {
			return nil, err
		}
		vals[i] = u
	}
	return vals, nil
}

func (g *goInterp) evalAssign(scope *goScope, s *ast.AssignStmt) error {
	switch s.Tok {
	case gotoken.DEFINE:
		vals, err := g.evalRhsValues(scope, s.Rhs, len(s.Lhs))
		if err != nil {
			return err
		}
		for i, lhs := range s.Lhs {
			id, ok := lhs.(*ast.Ident)
			if !ok {
				return fmt.Errorf("non-name on left side of :=")
			}
			scope.define(id.Name, vals[i])
		}
		return nil
	case gotoken.ASSIGN:
		vals, err := g.evalRhsValues(scope, s.Rhs, len(s.Lhs))
		if err != nil {
			return err
		}
		for i, lhs := range s.Lhs {
			if err := g.assignTarget(scope, lhs, vals[i]); err != nil {
				return err
			}
		}
		return nil
	case gotoken.ADD_ASSIGN, gotoken.SUB_ASSIGN, gotoken.MUL_ASSIGN, gotoken.QUO_ASSIGN, gotoken.REM_ASSIGN:
		if len(s.Lhs) != 1 || len(s.Rhs) != 1 {
			return fmt.Errorf("compound assignment requires single operand")
		}
		left, err := g.evalExpr(scope, s.Lhs[0])
		if err != nil {
			return err
		}
		rightRaw, err := g.evalExpr(scope, s.Rhs[0])
		if err != nil {
			return err
		}
		right, err := unwrapSingleOrErr(rightRaw)
		if err != nil {
			return err
		}
		var op gotoken.Token
		switch s.Tok {
		case gotoken.ADD_ASSIGN:
			op = gotoken.ADD
		case gotoken.SUB_ASSIGN:
			op = gotoken.SUB
		case gotoken.MUL_ASSIGN:
			op = gotoken.MUL
		case gotoken.QUO_ASSIGN:
			op = gotoken.QUO
		case gotoken.REM_ASSIGN:
			op = gotoken.REM
		}
		res, err := evalBinaryValues(op, left, right)
		if err != nil {
			return err
		}
		return g.assignTarget(scope, s.Lhs[0], res)
	default:
		return fmt.Errorf("unsupported assignment operator %s", s.Tok)
	}
}

func (g *goInterp) assignTarget(scope *goScope, lhs ast.Expr, val any) error {
	switch target := lhs.(type) {
	case *ast.Ident:
		if target.Name == "_" {
			return nil
		}
		if !scope.setExisting(target.Name, val) {
			return fmt.Errorf("undefined variable %q", target.Name)
		}
		return nil
	case *ast.IndexExpr:
		collRaw, err := g.evalExpr(scope, target.X)
		if err != nil {
			return err
		}
		coll, err := unwrapSingleOrErr(collRaw)
		if err != nil {
			return err
		}
		idxRaw, err := g.evalExpr(scope, target.Index)
		if err != nil {
			return err
		}
		idx, err := unwrapSingleOrErr(idxRaw)
		if err != nil {
			return err
		}
		if !boundedGoValue(idx) {
			return fmt.Errorf("invalid script index")
		}
		switch c := coll.(type) {
		case []any:
			i, ok := asInt(idx)
			if !ok || i < 0 || i >= len(c) {
				return fmt.Errorf("slice index out of range")
			}
			c[i] = val
			return nil
		case map[string]any:
			k, ok := idx.(string)
			if !ok {
				k = fmt.Sprint(idx)
			}
			c[k] = val
			return nil
		default:
			return fmt.Errorf("cannot index-assign into %T", coll)
		}
	default:
		return fmt.Errorf("cannot assign to %T", lhs)
	}
}

func (g *goInterp) evalBool(scope *goScope, expr ast.Expr) (bool, error) {
	v, err := g.evalExpr(scope, expr)
	if err != nil {
		return false, err
	}
	u, err := unwrapSingleOrErr(v)
	if err != nil {
		return false, err
	}
	b, ok := u.(bool)
	if !ok {
		return false, fmt.Errorf("expected bool condition, got %T", u)
	}
	return b, nil
}

func (g *goInterp) evalExpr(scope *goScope, expr ast.Expr) (any, error) {
	if err := g.step(); err != nil {
		return nil, err
	}
	switch e := expr.(type) {
	case *ast.BasicLit:
		return evalBasicLit(e)
	case *ast.Ident:
		v, ok := scope.get(e.Name)
		if !ok {
			return nil, fmt.Errorf("unknown or disallowed identifier %q", e.Name)
		}
		return v, nil
	case *ast.ParenExpr:
		return g.evalExpr(scope, e.X)
	case *ast.UnaryExpr:
		if e.Op == gotoken.AND {
			if id, ok := e.X.(*ast.Ident); ok {
				return &goPtr{scope: scope, name: id.Name}, nil
			}
			return nil, fmt.Errorf("cannot take address of expression")
		}
		raw, err := g.evalExpr(scope, e.X)
		if err != nil {
			return nil, err
		}
		v, err := unwrapSingleOrErr(raw)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case gotoken.SUB:
			if i, ok := v.(int64); ok {
				return -i, nil
			}
			f, ok := asFloat(v)
			if !ok {
				return nil, fmt.Errorf("invalid unary - on %T", v)
			}
			return -f, nil
		case gotoken.ADD:
			if _, ok := asFloat(v); !ok {
				return nil, fmt.Errorf("invalid unary + on %T", v)
			}
			return v, nil
		case gotoken.NOT:
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("invalid unary ! on %T", v)
			}
			return !b, nil
		default:
			return nil, fmt.Errorf("unsupported unary operator %s", e.Op)
		}
	case *ast.BinaryExpr:
		if e.Op == gotoken.LAND {
			l, err := g.evalBool(scope, e.X)
			if err != nil || !l {
				return false, err
			}
			return g.evalBool(scope, e.Y)
		}
		if e.Op == gotoken.LOR {
			l, err := g.evalBool(scope, e.X)
			if err != nil || l {
				return l, err
			}
			return g.evalBool(scope, e.Y)
		}
		lr, err := g.evalExpr(scope, e.X)
		if err != nil {
			return nil, err
		}
		l, err := unwrapSingleOrErr(lr)
		if err != nil {
			return nil, err
		}
		rr, err := g.evalExpr(scope, e.Y)
		if err != nil {
			return nil, err
		}
		r, err := unwrapSingleOrErr(rr)
		if err != nil {
			return nil, err
		}
		return evalBinaryValues(e.Op, l, r)
	case *ast.SelectorExpr:
		xr, err := g.evalExpr(scope, e.X)
		if err != nil {
			return nil, err
		}
		x, err := unwrapSingleOrErr(xr)
		if err != nil {
			return nil, err
		}
		switch obj := x.(type) {
		case map[string]any:
			return obj[e.Sel.Name], nil
		case goPkg:
			member, ok := obj[e.Sel.Name]
			if !ok {
				return nil, fmt.Errorf("unknown package member %q", e.Sel.Name)
			}
			return member, nil
		case goErrVal:
			if e.Sel.Name == "Error" {
				return goBuiltin(func(_ *goInterp, _ []any) (any, error) {
					return obj.msg, nil
				}), nil
			}
		}
		return nil, fmt.Errorf("cannot select .%s on %T", e.Sel.Name, x)
	case *ast.CallExpr:
		return g.evalCall(scope, e)
	case *ast.IndexExpr:
		return g.evalIndex(scope, e)
	case *ast.SliceExpr:
		return g.evalSlice(scope, e)
	case *ast.CompositeLit:
		return g.evalCompositeLit(scope, e)
	case *ast.FuncLit:
		var params []string
		if e.Type.Params != nil {
			for _, field := range e.Type.Params.List {
				for _, name := range field.Names {
					params = append(params, name.Name)
				}
			}
		}
		return &goFunc{params: params, body: e.Body, env: scope}, nil
	case *ast.TypeAssertExpr:
		raw, err := g.evalExpr(scope, e.X)
		if err != nil {
			return nil, err
		}
		v, err := unwrapSingleOrErr(raw)
		if err != nil {
			return nil, err
		}
		return evalTypeAssert(v, e.Type)
	default:
		return nil, fmt.Errorf("unsupported expression %T", expr)
	}
}

func (g *goInterp) evalCall(scope *goScope, e *ast.CallExpr) (any, error) {
	// Special-case make(type, len...) since the first argument is a type AST.
	if id, ok := e.Fun.(*ast.Ident); ok && id.Name == "make" {
		return g.evalMake(scope, e.Args)
	}
	calleeRaw, err := g.evalExpr(scope, e.Fun)
	if err != nil {
		return nil, err
	}
	callee, err := unwrapSingleOrErr(calleeRaw)
	if err != nil {
		return nil, err
	}
	args := make([]any, 0, len(e.Args))
	for i, argExpr := range e.Args {
		v, err := g.evalExpr(scope, argExpr)
		if err != nil {
			return nil, err
		}
		u, err := unwrapSingleOrErr(v)
		if err != nil {
			return nil, err
		}
		if e.Ellipsis.IsValid() && i == len(e.Args)-1 {
			if sl, ok := u.([]any); ok {
				args = append(args, sl...)
				continue
			}
		}
		args = append(args, u)
	}
	switch fn := callee.(type) {
	case goBuiltin:
		if !boundedGoValue(args) {
			return nil, fmt.Errorf("script arguments exceed size or nesting limit")
		}
		return fn(g, args)
	case *goFunc:
		if g.depth >= g.maxDepth {
			return nil, fmt.Errorf("maximum recursion depth exceeded (%d)", g.maxDepth)
		}
		if len(args) != len(fn.params) {
			return nil, fmt.Errorf("function expects %d arguments, got %d", len(fn.params), len(args))
		}
		g.depth++
		defer func() { g.depth-- }()
		callScope := newGoScope(fn.env)
		for i, name := range fn.params {
			callScope.define(name, args[i])
		}
		out, err := g.evalBlock(callScope, fn.body, false)
		if err != nil {
			return nil, err
		}
		if out.flow == flowReturn {
			return out.val, nil
		}
		return nil, nil
	default:
		return nil, fmt.Errorf("cannot call non-function %T", callee)
	}
}

func (g *goInterp) evalMake(scope *goScope, args []ast.Expr) (any, error) {
	if len(args) < 1 {
		return nil, fmt.Errorf("make requires a type argument")
	}
	switch t := args[0].(type) {
	case *ast.MapType:
		return map[string]any{}, nil
	case *ast.ArrayType:
		n := 0
		if len(args) >= 2 {
			v, err := g.evalExpr(scope, args[1])
			if err != nil {
				return nil, err
			}
			u, err := unwrapSingleOrErr(v)
			if err != nil {
				return nil, err
			}
			ni, ok := asInt(u)
			if !ok || ni < 0 || ni > maxArrayCells {
				return nil, fmt.Errorf("invalid slice length")
			}
			n = ni
		}
		elemZero := zeroValueForType(t.Elt)
		out := make([]any, n)
		for i := range out {
			out[i] = elemZero
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported make type")
	}
}

func (g *goInterp) evalIndex(scope *goScope, e *ast.IndexExpr) (any, error) {
	collRaw, err := g.evalExpr(scope, e.X)
	if err != nil {
		return nil, err
	}
	coll, err := unwrapSingleOrErr(collRaw)
	if err != nil {
		return nil, err
	}
	idxRaw, err := g.evalExpr(scope, e.Index)
	if err != nil {
		return nil, err
	}
	idx, err := unwrapSingleOrErr(idxRaw)
	if err != nil {
		return nil, err
	}
	if !boundedGoValue(idx) {
		return nil, fmt.Errorf("invalid script index")
	}
	switch c := coll.(type) {
	case []any:
		i, ok := asInt(idx)
		if !ok || i < 0 || i >= len(c) {
			return nil, fmt.Errorf("slice index %v out of bounds (len %d)", idx, len(c))
		}
		return c[i], nil
	case string:
		i, ok := asInt(idx)
		if !ok || i < 0 || i >= len(c) {
			return nil, fmt.Errorf("string index %v out of bounds (len %d)", idx, len(c))
		}
		return int64(c[i]), nil
	case map[string]any:
		k, ok := idx.(string)
		if !ok {
			k = fmt.Sprint(idx)
		}
		v, exists := c[k]
		return goMultiVal{vals: []any{v, exists}}, nil
	default:
		return nil, fmt.Errorf("cannot index %T", coll)
	}
}

func (g *goInterp) evalSlice(scope *goScope, e *ast.SliceExpr) (any, error) {
	collRaw, err := g.evalExpr(scope, e.X)
	if err != nil {
		return nil, err
	}
	coll, err := unwrapSingleOrErr(collRaw)
	if err != nil {
		return nil, err
	}
	evalOptInt := func(expr ast.Expr, fallback int) (int, error) {
		if expr == nil {
			return fallback, nil
		}
		v, err := g.evalExpr(scope, expr)
		if err != nil {
			return 0, err
		}
		u, err := unwrapSingleOrErr(v)
		if err != nil {
			return 0, err
		}
		i, ok := asInt(u)
		if !ok {
			return 0, fmt.Errorf("slice bound must be integer")
		}
		return i, nil
	}
	switch c := coll.(type) {
	case []any:
		lo, err := evalOptInt(e.Low, 0)
		if err != nil {
			return nil, err
		}
		hi, err := evalOptInt(e.High, len(c))
		if err != nil {
			return nil, err
		}
		if lo < 0 || hi > len(c) || lo > hi {
			return nil, fmt.Errorf("slice bounds [%d:%d] out of range (len %d)", lo, hi, len(c))
		}
		cp := make([]any, hi-lo)
		copy(cp, c[lo:hi])
		return cp, nil
	case string:
		lo, err := evalOptInt(e.Low, 0)
		if err != nil {
			return nil, err
		}
		hi, err := evalOptInt(e.High, len(c))
		if err != nil {
			return nil, err
		}
		if lo < 0 || hi > len(c) || lo > hi {
			return nil, fmt.Errorf("string slice bounds [%d:%d] out of range (len %d)", lo, hi, len(c))
		}
		return c[lo:hi], nil
	default:
		return nil, fmt.Errorf("cannot slice %T", coll)
	}
}

func (g *goInterp) evalCompositeLit(scope *goScope, e *ast.CompositeLit) (any, error) {
	if len(e.Elts) > maxArrayCells {
		return nil, fmt.Errorf("composite literal exceeds maximum size")
	}
	isMap := false
	if _, ok := e.Type.(*ast.MapType); ok {
		isMap = true
	} else if len(e.Elts) > 0 {
		if _, ok := e.Elts[0].(*ast.KeyValueExpr); ok {
			isMap = true
		}
	}
	if isMap {
		m := make(map[string]any, len(e.Elts))
		for _, elt := range e.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				return nil, fmt.Errorf("map literal requires key: value pairs")
			}
			kr, err := g.evalExpr(scope, kv.Key)
			if err != nil {
				return nil, err
			}
			ku, err := unwrapSingleOrErr(kr)
			if err != nil {
				return nil, err
			}
			vr, err := g.evalExpr(scope, kv.Value)
			if err != nil {
				return nil, err
			}
			vu, err := unwrapSingleOrErr(vr)
			if err != nil {
				return nil, err
			}
			if !boundedGoValue(ku) {
				return nil, fmt.Errorf("invalid map key")
			}
			ks, ok := ku.(string)
			if !ok {
				ks = fmt.Sprint(ku)
			}
			m[ks] = vu
		}
		return m, nil
	}
	out := make([]any, 0, len(e.Elts))
	for _, elt := range e.Elts {
		v, err := g.evalExpr(scope, elt)
		if err != nil {
			return nil, err
		}
		u, err := unwrapSingleOrErr(v)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

func evalBasicLit(lit *ast.BasicLit) (any, error) {
	switch lit.Kind {
	case gotoken.INT:
		n, err := strconv.ParseInt(lit.Value, 0, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(lit.Value, 64)
			if ferr != nil {
				return nil, err
			}
			return f, nil
		}
		return n, nil
	case gotoken.FLOAT:
		return strconv.ParseFloat(lit.Value, 64)
	case gotoken.STRING:
		return strconv.Unquote(lit.Value)
	case gotoken.CHAR:
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return nil, err
		}
		runes := []rune(s)
		if len(runes) == 0 {
			return int64(0), nil
		}
		return int64(runes[0]), nil
	default:
		return nil, fmt.Errorf("unsupported literal %s", lit.Value)
	}
}

func zeroValueForType(t ast.Expr) any {
	switch typ := t.(type) {
	case *ast.Ident:
		switch typ.Name {
		case "float64", "float32":
			return 0.0
		case "int", "int64", "int32", "uint":
			return int64(0)
		case "string":
			return ""
		case "bool":
			return false
		}
	case *ast.ArrayType:
		return []any{}
	case *ast.MapType:
		return map[string]any{}
	}
	return nil
}

func evalTypeAssert(v any, typ ast.Expr) (any, error) {
	switch t := typ.(type) {
	case *ast.Ident:
		switch t.Name {
		case "float64", "float32":
			if f, ok := asFloat(v); ok {
				return goMultiVal{vals: []any{f, true}}, nil
			}
			return goMultiVal{vals: []any{0.0, false}}, nil
		case "int", "int64", "int32":
			if i, ok := asInt64(v); ok {
				return goMultiVal{vals: []any{i, true}}, nil
			}
			return goMultiVal{vals: []any{int64(0), false}}, nil
		case "string":
			if s, ok := v.(string); ok {
				return goMultiVal{vals: []any{s, true}}, nil
			}
			return goMultiVal{vals: []any{"", false}}, nil
		case "bool":
			if b, ok := v.(bool); ok {
				return goMultiVal{vals: []any{b, true}}, nil
			}
			return goMultiVal{vals: []any{false, false}}, nil
		case "any":
			return goMultiVal{vals: []any{v, true}}, nil
		}
	case *ast.ArrayType:
		if sl, ok := v.([]any); ok {
			return goMultiVal{vals: []any{sl, true}}, nil
		}
		return goMultiVal{vals: []any{[]any(nil), false}}, nil
	case *ast.MapType:
		if m, ok := v.(map[string]any); ok {
			return goMultiVal{vals: []any{m, true}}, nil
		}
		return goMultiVal{vals: []any{map[string]any(nil), false}}, nil
	}
	return nil, fmt.Errorf("unsupported type assertion")
}

func isIntVal(v any) bool {
	_, ok := v.(int64)
	return ok
}

func asInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return int64(x), true
	}
	return 0, false
}

func asInt(v any) (int, bool) {
	n, ok := asInt64(v)
	return int(n), ok
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case nil:
		return 0, true
	}
	return 0, false
}

func addNumbers(a any, b float64, keepInt bool) (any, error) {
	f, ok := asFloat(a)
	if !ok {
		return nil, fmt.Errorf("expected number, got %T", a)
	}
	res := f + b
	if keepInt && math.Trunc(res) == res {
		return int64(res), nil
	}
	return res, nil
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if fa, okA := asFloat(a); okA {
		if fb, okB := asFloat(b); okB {
			return fa == fb
		}
		return false
	}
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	}
	return false
}

func evalBinaryValues(op gotoken.Token, l, r any) (any, error) {
	switch op {
	case gotoken.EQL:
		return valuesEqual(l, r), nil
	case gotoken.NEQ:
		return !valuesEqual(l, r), nil
	case gotoken.ADD:
		if ls, ok := l.(string); ok {
			if rs, ok := r.(string); ok {
				if len(ls)+len(rs) > maxScriptOutputBytes {
					return nil, fmt.Errorf("script string exceeds output limit")
				}
				return ls + rs, nil
			}
			return nil, fmt.Errorf("cannot add string and %T", r)
		}
		if li, okL := l.(int64); okL {
			if ri, okR := r.(int64); okR {
				return li + ri, nil
			}
		}
		lf, okL := asFloat(l)
		rf, okR := asFloat(r)
		if !okL || !okR {
			return nil, fmt.Errorf("cannot add %T and %T", l, r)
		}
		return lf + rf, nil
	case gotoken.SUB:
		if li, okL := l.(int64); okL {
			if ri, okR := r.(int64); okR {
				return li - ri, nil
			}
		}
		lf, okL := asFloat(l)
		rf, okR := asFloat(r)
		if !okL || !okR {
			return nil, fmt.Errorf("cannot subtract %T and %T", l, r)
		}
		return lf - rf, nil
	case gotoken.MUL:
		if li, okL := l.(int64); okL {
			if ri, okR := r.(int64); okR {
				return li * ri, nil
			}
		}
		lf, okL := asFloat(l)
		rf, okR := asFloat(r)
		if !okL || !okR {
			return nil, fmt.Errorf("cannot multiply %T and %T", l, r)
		}
		return lf * rf, nil
	case gotoken.QUO:
		if li, okL := l.(int64); okL {
			if ri, okR := r.(int64); okR {
				if ri == 0 {
					return nil, errors.New(ErrDiv0)
				}
				return li / ri, nil
			}
		}
		lf, okL := asFloat(l)
		rf, okR := asFloat(r)
		if !okL || !okR {
			return nil, fmt.Errorf("cannot divide %T and %T", l, r)
		}
		if rf == 0 {
			return nil, errors.New(ErrDiv0)
		}
		return lf / rf, nil
	case gotoken.REM:
		li, okL := asInt64(l)
		ri, okR := asInt64(r)
		if !okL || !okR {
			return nil, fmt.Errorf("modulo requires integer operands")
		}
		if ri == 0 {
			return nil, errors.New(ErrDiv0)
		}
		return li % ri, nil
	case gotoken.LSS, gotoken.LEQ, gotoken.GTR, gotoken.GEQ:
		if ls, okL := l.(string); okL {
			if rs, okR := r.(string); okR {
				switch op {
				case gotoken.LSS:
					return ls < rs, nil
				case gotoken.LEQ:
					return ls <= rs, nil
				case gotoken.GTR:
					return ls > rs, nil
				case gotoken.GEQ:
					return ls >= rs, nil
				}
			}
		}
		lf, okL := asFloat(l)
		rf, okR := asFloat(r)
		if !okL || !okR {
			return nil, fmt.Errorf("cannot compare %T and %T", l, r)
		}
		switch op {
		case gotoken.LSS:
			return lf < rf, nil
		case gotoken.LEQ:
			return lf <= rf, nil
		case gotoken.GTR:
			return lf > rf, nil
		case gotoken.GEQ:
			return lf >= rf, nil
		}
	case gotoken.AND, gotoken.OR, gotoken.XOR, gotoken.SHL, gotoken.SHR:
		li, okL := asInt64(l)
		ri, okR := asInt64(r)
		if !okL || !okR {
			return nil, fmt.Errorf("bitwise operator requires integer operands")
		}
		switch op {
		case gotoken.AND:
			return li & ri, nil
		case gotoken.OR:
			return li | ri, nil
		case gotoken.XOR:
			return li ^ ri, nil
		case gotoken.SHL:
			if ri < 0 {
				return nil, fmt.Errorf("negative shift count")
			}
			return li << uint(ri), nil
		case gotoken.SHR:
			if ri < 0 {
				return nil, fmt.Errorf("negative shift count")
			}
			return li >> uint(ri), nil
		}
	}
	return nil, fmt.Errorf("unsupported binary operator %s", op)
}

// collectNumbers flattens scalar numbers, 1D slices, and 2D slices into a float64 slice.
func collectGoNumbers(args []any) []float64 {
	var out []float64
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case float64:
			if !math.IsNaN(x) && !math.IsInf(x, 0) {
				out = append(out, x)
			}
		case int64:
			out = append(out, float64(x))
		case int:
			out = append(out, float64(x))
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	for _, arg := range args {
		walk(arg)
	}
	return out
}

func goStatsSum(args []any) float64 {
	total := 0.0
	for _, n := range collectGoNumbers(args) {
		total += n
	}
	return total
}

func goStatsMean(args []any) (float64, error) {
	nums := collectGoNumbers(args)
	if len(nums) == 0 {
		return 0, errors.New(ErrDiv0)
	}
	total := 0.0
	for _, n := range nums {
		total += n
	}
	return total / float64(len(nums)), nil
}

func goStatsMedian(args []any) (float64, error) {
	nums := collectGoNumbers(args)
	if len(nums) == 0 {
		return 0, errors.New(ErrNum)
	}
	sort.Float64s(nums)
	mid := len(nums) / 2
	if len(nums)%2 == 1 {
		return nums[mid], nil
	}
	return (nums[mid-1] + nums[mid]) / 2, nil
}

func goStatsVariance(args []any) (float64, error) {
	nums := collectGoNumbers(args)
	if len(nums) < 2 {
		return 0, errors.New(ErrDiv0)
	}
	mean := 0.0
	for _, n := range nums {
		mean += n
	}
	mean /= float64(len(nums))
	sumSq := 0.0
	for _, n := range nums {
		d := n - mean
		sumSq += d * d
	}
	return sumSq / float64(len(nums)-1), nil
}

func installGoBuiltins(root *goScope) {
	// Capture output inside this invocation. Never print to the host process.
	printer := func(format func(...any) string) goBuiltin {
		return func(g *goInterp, args []any) (any, error) {
			line := format(args...)
			if g.stdout.Len()+len(line) > maxScriptOutputBytes {
				return nil, fmt.Errorf("script stdout exceeds output limit")
			}
			g.stdout.WriteString(line)
			return nil, nil
		}
	}
	root.vars["print"] = printer(fmt.Sprint)
	root.vars["println"] = printer(fmt.Sprintln)
	root.vars["fmt"] = goPkg{"Print": root.vars["print"], "Println": root.vars["println"]}
	root.vars["len"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("len expects 1 argument")
		}
		switch x := args[0].(type) {
		case nil:
			return int64(0), nil
		case []any:
			return int64(len(x)), nil
		case string:
			return int64(len(x)), nil
		case map[string]any:
			return int64(len(x)), nil
		default:
			return nil, fmt.Errorf("invalid argument to len: %T", x)
		}
	})
	root.vars["cap"] = root.vars["len"]
	root.vars["append"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) < 1 {
			return nil, fmt.Errorf("append expects at least 1 argument")
		}
		var base []any
		if args[0] != nil {
			sl, ok := args[0].([]any)
			if !ok {
				return nil, fmt.Errorf("append first argument must be a slice")
			}
			base = sl
		}
		if len(base)+len(args)-1 > maxArrayCells {
			return nil, fmt.Errorf("slice exceeds maximum cell limit")
		}
		out := make([]any, len(base), len(base)+len(args)-1)
		copy(out, base)
		out = append(out, args[1:]...)
		return out, nil
	})
	root.vars["delete"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("delete expects 2 arguments")
		}
		if m, ok := args[0].(map[string]any); ok {
			delete(m, fmt.Sprint(args[1]))
		}
		return nil, nil
	})
	root.vars["min"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		nums := collectGoNumbers(args)
		if len(nums) == 0 {
			return nil, errors.New(ErrValue)
		}
		best := nums[0]
		for _, n := range nums[1:] {
			if n < best {
				best = n
			}
		}
		return best, nil
	})
	root.vars["max"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		nums := collectGoNumbers(args)
		if len(nums) == 0 {
			return nil, errors.New(ErrValue)
		}
		best := nums[0]
		for _, n := range nums[1:] {
			if n > best {
				best = n
			}
		}
		return best, nil
	})
	root.vars["float64"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("float64 expects 1 argument")
		}
		if s, ok := args[0].(string); ok {
			return strconv.ParseFloat(strings.TrimSpace(s), 64)
		}
		if b, ok := args[0].(bool); ok {
			if b {
				return 1.0, nil
			}
			return 0.0, nil
		}
		f, ok := asFloat(args[0])
		if !ok {
			return nil, fmt.Errorf("cannot convert %T to float64", args[0])
		}
		return f, nil
	})
	root.vars["int"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("int expects 1 argument")
		}
		if s, ok := args[0].(string); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			return n, err
		}
		if b, ok := args[0].(bool); ok {
			if b {
				return int64(1), nil
			}
			return int64(0), nil
		}
		n, ok := asInt64(args[0])
		if !ok {
			return nil, fmt.Errorf("cannot convert %T to int", args[0])
		}
		return n, nil
	})
	root.vars["string"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("string expects 1 argument")
		}
		switch x := args[0].(type) {
		case string:
			return x, nil
		case int64:
			return string(rune(x)), nil
		case nil:
			return "", nil
		default:
			return fmt.Sprint(x), nil
		}
	})
	root.vars["bool"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("bool expects 1 argument")
		}
		switch x := args[0].(type) {
		case bool:
			return x, nil
		case int64:
			return x != 0, nil
		case float64:
			return x != 0, nil
		case string:
			return strings.EqualFold(strings.TrimSpace(x), "true"), nil
		case nil:
			return false, nil
		default:
			return false, nil
		}
	})
	root.vars["sum"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		return goStatsSum(args), nil
	})
	root.vars["mean"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		return goStatsMean(args)
	})
	root.vars["median"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		return goStatsMedian(args)
	})
	root.vars["rangeSlice"] = goBuiltin(func(_ *goInterp, args []any) (any, error) {
		var start, stop, step int64
		switch len(args) {
		case 1:
			n, ok := asInt64(args[0])
			if !ok {
				return nil, fmt.Errorf("rangeSlice expects numeric arguments")
			}
			start, stop, step = 0, n, 1
		case 2:
			a, okA := asInt64(args[0])
			b, okB := asInt64(args[1])
			if !okA || !okB {
				return nil, fmt.Errorf("rangeSlice expects numeric arguments")
			}
			start, stop, step = a, b, 1
		case 3:
			a, okA := asInt64(args[0])
			b, okB := asInt64(args[1])
			c, okC := asInt64(args[2])
			if !okA || !okB || !okC || c == 0 {
				return nil, fmt.Errorf("rangeSlice expects non-zero numeric step")
			}
			start, stop, step = a, b, c
		default:
			return nil, fmt.Errorf("rangeSlice expects 1 to 3 arguments")
		}
		var out []any
		for i := start; (step > 0 && i < stop) || (step < 0 && i > stop); i += step {
			if len(out) >= maxArrayCells {
				return nil, errors.New(ErrNum)
			}
			out = append(out, i)
		}
		return out, nil
	})
}

func mathUnary(fn func(float64) float64) goBuiltin {
	return func(_ *goInterp, args []any) (any, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("math function expects 1 argument")
		}
		x, ok := asFloat(args[0])
		if !ok {
			return nil, fmt.Errorf("expected number")
		}
		return fn(x), nil
	}
}

func mathBinary(fn func(float64, float64) float64) goBuiltin {
	return func(_ *goInterp, args []any) (any, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("math function expects 2 arguments")
		}
		a, okA := asFloat(args[0])
		b, okB := asFloat(args[1])
		if !okA || !okB {
			return nil, fmt.Errorf("expected numbers")
		}
		return fn(a, b), nil
	}
}

func installGoPackages(root *goScope) {
	root.vars["math"] = goPkg{
		"Abs":   mathUnary(math.Abs),
		"Sqrt":  mathUnary(math.Sqrt),
		"Pow":   mathBinary(math.Pow),
		"Log":   mathUnary(math.Log),
		"Log10": mathUnary(math.Log10),
		"Exp":   mathUnary(math.Exp),
		"Floor": mathUnary(math.Floor),
		"Ceil":  mathUnary(math.Ceil),
		"Round": mathUnary(math.Round),
		"Sin":   mathUnary(math.Sin),
		"Cos":   mathUnary(math.Cos),
		"Tan":   mathUnary(math.Tan),
		"Min":   mathBinary(math.Min),
		"Max":   mathBinary(math.Max),
		"Pi":    math.Pi,
		"E":     math.E,
		"IsNaN": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("math.IsNaN expects 1 argument")
			}
			x, ok := asFloat(args[0])
			return ok && math.IsNaN(x), nil
		}),
		"IsInf": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("math.IsInf expects 2 arguments")
			}
			x, okX := asFloat(args[0])
			sign, okS := asInt(args[1])
			return okX && okS && math.IsInf(x, sign), nil
		}),
	}

	root.vars["strings"] = goPkg{
		"ToLower": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("strings.ToLower expects 1 argument")
			}
			return strings.ToLower(fmt.Sprint(args[0])), nil
		}),
		"ToUpper": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("strings.ToUpper expects 1 argument")
			}
			return strings.ToUpper(fmt.Sprint(args[0])), nil
		}),
		"TrimSpace": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("strings.TrimSpace expects 1 argument")
			}
			return strings.TrimSpace(fmt.Sprint(args[0])), nil
		}),
		"Contains": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Contains expects 2 arguments")
			}
			return strings.Contains(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
		"HasPrefix": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.HasPrefix expects 2 arguments")
			}
			return strings.HasPrefix(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
		"HasSuffix": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.HasSuffix expects 2 arguments")
			}
			return strings.HasSuffix(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
		"Split": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Split expects 2 arguments")
			}
			parts := strings.Split(fmt.Sprint(args[0]), fmt.Sprint(args[1]))
			out := make([]any, len(parts))
			for i, p := range parts {
				out[i] = p
			}
			return out, nil
		}),
		"Join": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Join expects 2 arguments")
			}
			sl, ok := args[0].([]any)
			if !ok {
				return nil, fmt.Errorf("strings.Join expects slice as first argument")
			}
			parts := make([]string, len(sl))
			for i, item := range sl {
				parts[i] = fmt.Sprint(item)
			}
			sep := fmt.Sprint(args[1])
			if len(parts) > 1 && len(sep) > maxScriptOutputBytes/(len(parts)-1) {
				return nil, fmt.Errorf("strings.Join exceeds output limit")
			}
			return strings.Join(parts, sep), nil
		}),
		"ReplaceAll": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 3 {
				return nil, fmt.Errorf("strings.ReplaceAll expects 3 arguments")
			}
			source, old, replacement := fmt.Sprint(args[0]), fmt.Sprint(args[1]), fmt.Sprint(args[2])
			if growth := len(replacement) - len(old); growth > 0 && strings.Count(source, old) > (maxScriptOutputBytes-len(source))/growth {
				return nil, fmt.Errorf("strings.ReplaceAll exceeds output limit")
			}
			return strings.ReplaceAll(source, old, replacement), nil
		}),
		"Index": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Index expects 2 arguments")
			}
			return int64(strings.Index(fmt.Sprint(args[0]), fmt.Sprint(args[1]))), nil
		}),
		"Count": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Count expects 2 arguments")
			}
			return int64(strings.Count(fmt.Sprint(args[0]), fmt.Sprint(args[1]))), nil
		}),
		"Repeat": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Repeat expects 2 arguments")
			}
			n, ok := asInt(args[1])
			if !ok || n < 0 || n > MaxCellText/max(1, len(fmt.Sprint(args[0]))) {
				return nil, fmt.Errorf("invalid strings.Repeat count")
			}
			return strings.Repeat(fmt.Sprint(args[0]), n), nil
		}),
		"Trim": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.Trim expects 2 arguments")
			}
			return strings.Trim(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
		"TrimPrefix": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.TrimPrefix expects 2 arguments")
			}
			return strings.TrimPrefix(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
		"TrimSuffix": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("strings.TrimSuffix expects 2 arguments")
			}
			return strings.TrimSuffix(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
		}),
	}

	root.vars["strconv"] = goPkg{
		"Atoi": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("strconv.Atoi expects 1 argument")
			}
			n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(args[0])))
			if err != nil {
				return goMultiVal{vals: []any{int64(0), goErrVal{msg: err.Error()}}}, nil
			}
			return goMultiVal{vals: []any{int64(n), nil}}, nil
		}),
		"Itoa": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("strconv.Itoa expects 1 argument")
			}
			n, ok := asInt(args[0])
			if !ok {
				return nil, fmt.Errorf("strconv.Itoa expects integer")
			}
			return strconv.Itoa(n), nil
		}),
		"ParseFloat": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("strconv.ParseFloat expects 1 or 2 arguments")
			}
			bitSize := 64
			if len(args) == 2 {
				if b, ok := asInt(args[1]); ok {
					bitSize = b
				}
			}
			f, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(args[0])), bitSize)
			if err != nil {
				return goMultiVal{vals: []any{0.0, goErrVal{msg: err.Error()}}}, nil
			}
			return goMultiVal{vals: []any{f, nil}}, nil
		}),
		"FormatFloat": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) < 3 || len(args) > 4 {
				return nil, fmt.Errorf("strconv.FormatFloat expects 3 or 4 arguments")
			}
			f, okF := asFloat(args[0])
			prec, okP := asInt(args[2])
			if !okF || !okP {
				return nil, fmt.Errorf("invalid strconv.FormatFloat arguments")
			}
			fmtChar := byte('f')
			switch fc := args[1].(type) {
			case int64:
				fmtChar = byte(fc)
			case string:
				if len(fc) > 0 {
					fmtChar = fc[0]
				}
			}
			bitSize := 64
			if len(args) == 4 {
				if b, ok := asInt(args[3]); ok {
					bitSize = b
				}
			}
			return strconv.FormatFloat(f, fmtChar, prec, bitSize), nil
		}),
	}

	root.vars["sort"] = goPkg{
		"Float64s": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("sort.Float64s expects 1 slice")
			}
			sl, ok := args[0].([]any)
			if !ok {
				return nil, fmt.Errorf("sort.Float64s expects slice")
			}
			sort.SliceStable(sl, func(i, j int) bool {
				a, _ := asFloat(sl[i])
				b, _ := asFloat(sl[j])
				return a < b
			})
			return sl, nil
		}),
		"Ints": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("sort.Ints expects 1 slice")
			}
			sl, ok := args[0].([]any)
			if !ok {
				return nil, fmt.Errorf("sort.Ints expects slice")
			}
			sort.SliceStable(sl, func(i, j int) bool {
				a, _ := asInt64(sl[i])
				b, _ := asInt64(sl[j])
				return a < b
			})
			return sl, nil
		}),
		"Strings": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("sort.Strings expects 1 slice")
			}
			sl, ok := args[0].([]any)
			if !ok {
				return nil, fmt.Errorf("sort.Strings expects slice")
			}
			sort.SliceStable(sl, func(i, j int) bool {
				return fmt.Sprint(sl[i]) < fmt.Sprint(sl[j])
			})
			return sl, nil
		}),
	}

	root.vars["regexp"] = goPkg{
		"MatchString": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("regexp.MatchString expects 2 arguments")
			}
			ok, err := regexp.MatchString(fmt.Sprint(args[0]), fmt.Sprint(args[1]))
			if err != nil {
				return goMultiVal{vals: []any{false, goErrVal{msg: err.Error()}}}, nil
			}
			return goMultiVal{vals: []any{ok, nil}}, nil
		}),
		"FindString": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("regexp.FindString expects 2 arguments")
			}
			re, err := regexp.Compile(fmt.Sprint(args[0]))
			if err != nil {
				return nil, err
			}
			return re.FindString(fmt.Sprint(args[1])), nil
		}),
		"FindAllString": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) < 2 || len(args) > 3 {
				return nil, fmt.Errorf("regexp.FindAllString expects 2 or 3 arguments")
			}
			re, err := regexp.Compile(fmt.Sprint(args[0]))
			if err != nil {
				return nil, err
			}
			limit := -1
			if len(args) == 3 {
				if n, ok := asInt(args[2]); ok {
					limit = n
				}
			}
			matches := re.FindAllString(fmt.Sprint(args[1]), limit)
			out := make([]any, len(matches))
			for i, m := range matches {
				out[i] = m
			}
			return out, nil
		}),
		"ReplaceAllString": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 3 {
				return nil, fmt.Errorf("regexp.ReplaceAllString expects 3 arguments")
			}
			re, err := regexp.Compile(fmt.Sprint(args[0]))
			if err != nil {
				return nil, err
			}
			source, template := fmt.Sprint(args[1]), fmt.Sprint(args[2])
			// A capture can insert at most its match length. Matches do not
			// overlap, so bound both literal copies and capture expansions
			// before asking regexp to allocate the result.
			budget := int64(maxScriptOutputBytes) - int64(len(source))*(1+int64(strings.Count(template, "$")))
			if budget < 0 {
				return nil, fmt.Errorf("regexp replacement exceeds output limit")
			}
			if n := int(budget) / max(1, len(template)); n < len(source)+1 {
				n = min(n, maxArrayCells)
				if len(re.FindAllStringIndex(source, n+1)) > n {
					return nil, fmt.Errorf("regexp replacement exceeds output limit")
				}
			}
			return re.ReplaceAllString(source, template), nil
		}),
	}

	root.vars["json"] = goPkg{
		"Marshal": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("json.Marshal expects 1 argument")
			}
			b, err := json.Marshal(args[0])
			if err != nil {
				return goMultiVal{vals: []any{"", goErrVal{msg: err.Error()}}}, nil
			}
			return goMultiVal{vals: []any{string(b), nil}}, nil
		}),
		"Unmarshal": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("json.Unmarshal expects 1 or 2 arguments")
			}
			raw := fmt.Sprint(args[0])
			var decoded any
			if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
				if len(args) == 2 {
					return goErrVal{msg: err.Error()}, nil
				}
				return goMultiVal{vals: []any{nil, goErrVal{msg: err.Error()}}}, nil
			}
			if len(args) == 2 {
				ptr, ok := args[1].(*goPtr)
				if !ok {
					return nil, fmt.Errorf("json.Unmarshal second argument must be &var")
				}
				if !ptr.scope.setExisting(ptr.name, decoded) {
					return nil, fmt.Errorf("undefined variable %q", ptr.name)
				}
				return nil, nil
			}
			return goMultiVal{vals: []any{decoded, nil}}, nil
		}),
	}

	root.vars["stats"] = goPkg{
		"Sum": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			return goStatsSum(args), nil
		}),
		"Mean": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			return goStatsMean(args)
		}),
		"Median": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			return goStatsMedian(args)
		}),
		"Min": root.vars["min"],
		"Max": root.vars["max"],
		"Variance": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			return goStatsVariance(args)
		}),
		"Stdev": goBuiltin(func(_ *goInterp, args []any) (any, error) {
			v, err := goStatsVariance(args)
			if err != nil {
				return nil, err
			}
			return math.Sqrt(v), nil
		}),
	}
}
