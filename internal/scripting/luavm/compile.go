package luavm

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// maxNesting is how deep blocks and expressions may be nested. The compiler
// recurses into them, and a Go stack overflow can't be recovered from.
const maxNesting = 200

// maxConstants is how many different names, numbers and texts a script may
// have. The compiler compares each with all others.
const maxConstants = 16 << 10

// concatName is the hidden variable that holds the function behind "..". No
// script can write this name, so none can read or replace it.
const concatName = "(concat)"

func parseSource(file string, src []byte) ([]ast.Stmt, error) {
	if len(src) > MaxSource {
		return nil, &Error{Message: fmt.Sprintf("%s: the file is larger than %d KiB", file, MaxSource>>10)}
	}
	if bytes.HasPrefix(src, []byte("\x1bLua")) {
		return nil, &Error{Message: file + ": compiled Lua can't be loaded, only source"}
	}
	stmts, err := parse.Parse(bytes.NewReader(src), file)
	var syntax *parse.Error
	switch {
	case errors.As(err, &syntax) && syntax.Pos.Line == parse.EOF:
		return nil, &Error{Message: fmt.Sprintf("%s: %s at the end of the file", file, syntax.Message)}
	case errors.As(err, &syntax):
		return nil, newError(fmt.Sprintf("%s:%d: %s near '%s'", file, syntax.Pos.Line, syntax.Message, syntax.Token))
	case err != nil:
		return nil, newError(file + ": " + err.Error())
	}
	return stmts, nil
}

// compile turns source into a function that takes the concat function and
// returns the script's main function. Two things that the engine does in a
// single instruction, and that can't be bounded or interrupted there, are
// replaced: ".." calls concat, and tail calls become plain calls, because the
// traceback of an error has an entry for each tail call made.
func compile(file string, src []byte) (proto *lua.FunctionProto, err error) {
	stmts, err := parseSource(file, src)
	if err != nil {
		return nil, err
	}
	defer func() {
		if v := recover(); v != nil {
			limit, ok := v.(limitError)
			if !ok {
				err = newError(fmt.Sprintf("%s: can't be compiled: %v", file, v))
				return
			}
			err = newError(fmt.Sprintf("%s:%d: %s", file, limit.line, limit.message))
		}
	}()
	rewriter{constants: map[string]struct{}{}}.block(stmts)

	script := &ast.FunctionExpr{ParList: &ast.ParList{HasVargs: true, Names: []string{}}, Stmts: stmts}
	last := 1
	if len(stmts) > 0 {
		last = stmts[len(stmts)-1].LastLine() + 1
	}
	script.SetLine(1)
	script.SetLastLine(last)
	proto, err = lua.Compile([]ast.Stmt{
		&ast.LocalAssignStmt{Names: []string{concatName}, Exprs: []ast.Expr{&ast.Comma3Expr{}}},
		&ast.ReturnStmt{Exprs: []ast.Expr{script}},
	}, file)
	var compileErr *lua.CompileError
	if errors.As(err, &compileErr) {
		return nil, newError(fmt.Sprintf("%s:%d: %s", file, compileErr.Line, compileErr.Message))
	}
	if err != nil {
		return nil, newError(file + ": " + err.Error())
	}
	removeTailCalls(proto)
	return proto, nil
}

// removeTailCalls turns each tail call into a call for all results. The
// compiler always puts a return of all of them behind it.
func removeTailCalls(proto *lua.FunctionProto) {
	const (
		opShift = 26
		argC    = 0x1ff << 9 // 0: keep all results
	)
	for i, inst := range proto.Code {
		if inst>>opShift == uint32(lua.OP_TAILCALL) {
			proto.Code[i] = uint32(lua.OP_CALL)<<opShift | inst&(1<<opShift-1)&^argC
		}
	}
	for _, p := range proto.FunctionPrototypes {
		removeTailCalls(p)
	}
}

type limitError struct {
	line    int
	message string
}

// rewriter changes the syntax tree and checks its limits. It is passed by
// value, so depth is that of the node at hand.
type rewriter struct {
	depth     int
	constants map[string]struct{}
}

func (r rewriter) deeper(at ast.PositionHolder) rewriter {
	if r.depth++; r.depth > maxNesting {
		panic(limitError{at.Line(), fmt.Sprintf("more than %d blocks or expressions inside each other", maxNesting)})
	}
	return r
}

func (r rewriter) constant(at ast.PositionHolder, value string) {
	if r.constants[value] = struct{}{}; len(r.constants) > maxConstants {
		panic(limitError{at.Line(), fmt.Sprintf("more than %d different names, numbers and texts", maxConstants)})
	}
}

func (r rewriter) block(stmts []ast.Stmt) {
	for i, s := range stmts {
		stmts[i] = r.deeper(s).stmt(s)
	}
}

func (r rewriter) stmt(s ast.Stmt) ast.Stmt {
	switch s := s.(type) {
	case *ast.AssignStmt:
		r.exprs(s.Lhs)
		r.exprs(s.Rhs)
		return assign(s)
	case *ast.LocalAssignStmt:
		r.exprs(s.Exprs)
	case *ast.FuncCallStmt:
		s.Expr = r.expr(s.Expr)
	case *ast.DoBlockStmt:
		r.block(s.Stmts)
	case *ast.WhileStmt:
		s.Condition = r.expr(s.Condition)
		r.block(s.Stmts)
	case *ast.RepeatStmt:
		s.Condition = r.expr(s.Condition)
		r.block(s.Stmts)
	case *ast.IfStmt:
		s.Condition = r.expr(s.Condition)
		r.block(s.Then)
		r.block(s.Else)
	case *ast.NumberForStmt:
		s.Init, s.Limit = r.expr(s.Init), r.expr(s.Limit)
		if s.Step != nil {
			s.Step = r.expr(s.Step)
		}
		r.block(s.Stmts)
	case *ast.GenericForStmt:
		r.exprs(s.Exprs)
		r.block(s.Stmts)
	case *ast.FuncDefStmt:
		if s.Name.Func != nil {
			s.Name.Func = r.expr(s.Name.Func)
		}
		if s.Name.Receiver != nil {
			s.Name.Receiver = r.expr(s.Name.Receiver)
		}
		r.block(s.Func.Stmts)
	case *ast.ReturnStmt:
		r.exprs(s.Exprs)
	case *ast.BreakStmt, *ast.LabelStmt, *ast.GotoStmt:
	default:
		panic(fmt.Sprintf("unknown statement %T", s))
	}
	return s
}

// assign returns the statements for an assignment. The engine's compiler makes
// two mistakes with local variables on the left:
//
//   - In s = (f(s)), where s is the last parameter, it puts f where s is before
//     it reads s. A call that isn't cut to one value is compiled another way,
//     and with one variable it means the same.
//   - In a, b = b, a it changes a before it reads it. So several assignments go
//     by way of new variables: first all that is read, then the assignments,
//     from the last to the first as in C Lua.
func assign(s *ast.AssignStmt) ast.Stmt {
	if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		if call, ok := s.Rhs[0].(*ast.FuncCallExpr); ok {
			call.AdjustRet = false
		}
		return s
	}
	names := 0
	hidden := func() *ast.IdentExpr {
		names++
		return at(s, &ast.IdentExpr{Value: fmt.Sprintf("(temporary %d)", names)})
	}
	block := at(s, &ast.DoBlockStmt{})
	targets := make([]ast.Expr, len(s.Lhs))
	for i, lhs := range s.Lhs {
		targets[i] = lhs
		if attr, ok := lhs.(*ast.AttrGetExpr); ok {
			object, key := hidden(), hidden()
			block.Stmts = append(block.Stmts, at(s, &ast.LocalAssignStmt{
				Names: []string{object.Value, key.Value}, Exprs: []ast.Expr{one(attr.Object), one(attr.Key)},
			}))
			targets[i] = at(s, &ast.AttrGetExpr{Object: object, Key: key})
		}
	}
	values := at(s, &ast.LocalAssignStmt{Exprs: s.Rhs})
	assignments := make([]ast.Stmt, len(targets))
	for i, target := range targets {
		value := hidden()
		values.Names = append(values.Names, value.Value)
		assignments[len(targets)-1-i] = at(s, &ast.AssignStmt{Lhs: []ast.Expr{target}, Rhs: []ast.Expr{value}})
	}
	block.Stmts = append(append(block.Stmts, values), assignments...)
	return block
}

// at gives a new node the position of another.
func at[T ast.PositionHolder](other ast.PositionHolder, node T) T {
	node.SetLine(other.Line())
	node.SetLastLine(other.LastLine())
	return node
}

// one makes an expression give one value, and not all that a call or "..."
// has.
func one(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.FuncCallExpr:
		e.AdjustRet = true
	case *ast.Comma3Expr:
		e.AdjustRet = true
	}
	return e
}

func (r rewriter) exprs(list []ast.Expr) {
	for i := range list {
		list[i] = r.expr(list[i])
	}
}

func (r rewriter) expr(e ast.Expr) ast.Expr {
	r = r.deeper(e)
	switch e := e.(type) {
	case *ast.TrueExpr, *ast.FalseExpr, *ast.NilExpr, *ast.Comma3Expr:
	case *ast.NumberExpr:
		r.constant(e, e.Value)
	case *ast.StringExpr:
		r.constant(e, e.Value)
	case *ast.IdentExpr:
		r.constant(e, e.Value)
	case *ast.AttrGetExpr:
		e.Object, e.Key = r.expr(e.Object), r.expr(e.Key)
	case *ast.TableExpr:
		for _, f := range e.Fields {
			if f.Key != nil {
				f.Key = r.expr(f.Key)
			}
			f.Value = r.expr(f.Value)
		}
	case *ast.FuncCallExpr:
		if e.Func != nil {
			e.Func = r.expr(e.Func)
		}
		if e.Receiver != nil {
			e.Receiver = r.expr(e.Receiver)
		}
		r.constant(e, e.Method)
		r.exprs(e.Args)
	case *ast.LogicalOpExpr:
		e.Lhs, e.Rhs = r.expr(e.Lhs), r.expr(e.Rhs)
	case *ast.RelationalOpExpr:
		e.Lhs, e.Rhs = r.expr(e.Lhs), r.expr(e.Rhs)
	case *ast.ArithmeticOpExpr:
		e.Lhs, e.Rhs = r.expr(e.Lhs), r.expr(e.Rhs)
	case *ast.UnaryMinusOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.UnaryNotOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.UnaryLenOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.FunctionExpr:
		r.block(e.Stmts)
	case *ast.StringConcatOpExpr:
		return r.concat(e)
	default:
		panic(fmt.Sprintf("unknown expression %T", e))
	}
	return e
}

// concat returns the call that does what a..b..c does.
func (r rewriter) concat(e *ast.StringConcatOpExpr) ast.Expr {
	call := at(e, &ast.FuncCallExpr{Func: at(e, &ast.IdentExpr{Value: concatName}), AdjustRet: true})
	var rest ast.Expr = e
	for {
		next, ok := rest.(*ast.StringConcatOpExpr)
		if !ok {
			break
		}
		call.Args = append(call.Args, r.expr(next.Lhs))
		rest = next.Rhs
	}
	call.Args = append(call.Args, one(r.expr(rest)))
	return call
}

// Declaration reads the table a script gives to the function called name, as
// in name{...}, without running anything. That call must be the first
// statement of the script, and its values constants. It returns nil if the
// script starts with something else.
func Declaration(file string, src []byte, name string) (map[string]any, error) {
	table, fail, err := declaration(file, src, name)
	if err != nil || table == nil {
		return nil, err
	}
	out := map[string]any{}
	for _, f := range table.Fields {
		key, ok := f.Key.(*ast.StringExpr)
		if !ok {
			return nil, fail(name + " takes a table of named fields")
		}
		if _, ok := out[key.Value]; ok {
			return nil, fail(fmt.Sprintf("%s: %q is given twice", name, key.Value))
		}
		v, ok := constant(f.Value, true)
		if !ok {
			return nil, fail(fmt.Sprintf("%s: %q must be a text or a list of texts, written out, since it is read without running the script", name, key.Value))
		}
		out[key.Value] = v
	}
	return out, nil
}

// ListDeclaration is Declaration for a function that takes a list of texts.
func ListDeclaration(file string, src []byte, name string) ([]any, error) {
	table, fail, err := declaration(file, src, name)
	if err != nil || table == nil {
		return nil, err
	}
	list, ok := constant(table, true)
	if !ok {
		return nil, fail(name + " takes a list of texts, written out, since it is read without running the script")
	}
	return list.([]any), nil
}

// declaration finds the table that a script starts with, or nil. fail makes an
// error about it.
func declaration(file string, src []byte, name string) (table *ast.TableExpr, fail func(string) error, err error) {
	stmts, err := parseSource(file, src)
	if err != nil || len(stmts) == 0 {
		return nil, nil, err
	}
	stmt, ok := stmts[0].(*ast.FuncCallStmt)
	if !ok {
		return nil, nil, nil
	}
	call, ok := stmt.Expr.(*ast.FuncCallExpr)
	if !ok || call.Func == nil || dottedName(call.Func) != name {
		return nil, nil, nil
	}
	fail = func(what string) error {
		return newError(fmt.Sprintf("%s:%d: %s", file, max(call.Line(), stmt.Line()), what))
	}
	if len(call.Args) != 1 {
		return nil, nil, fail(name + " takes one table")
	}
	if table, ok = call.Args[0].(*ast.TableExpr); !ok {
		return nil, nil, fail(name + " takes a table written out in place")
	}
	return table, fail, nil
}

// constant is the value of a literal, or of a list of them.
func constant(e ast.Expr, lists bool) (any, bool) {
	switch e := e.(type) {
	case *ast.StringExpr:
		return e.Value, true
	case *ast.TrueExpr:
		return true, true
	case *ast.FalseExpr:
		return false, true
	case *ast.TableExpr:
		list := []any{}
		for _, f := range e.Fields {
			v, ok := constant(f.Value, false)
			if f.Key != nil || !ok || !lists {
				return nil, false
			}
			list = append(list, v)
		}
		return list, true
	}
	return nil, false
}

// dottedName is "a.b" for that expression, and "" for others.
func dottedName(e ast.Expr) string {
	var parts []string
	for len(parts) < 4 {
		switch x := e.(type) {
		case *ast.IdentExpr:
			return strings.Join(append([]string{x.Value}, parts...), ".")
		case *ast.AttrGetExpr:
			key, ok := x.Key.(*ast.StringExpr)
			if !ok {
				return ""
			}
			parts = append([]string{key.Value}, parts...)
			e = x.Object
		default:
			return ""
		}
	}
	return ""
}
