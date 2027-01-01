package bytecode

import (
	"fmt"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Compile turns a parsed file into bytecode.
func Compile(prog *ast.Program) *Program {
	c := newCompiler()
	top := c.newFn("top level", Toplevel, nil)
	top.block(prog.Stmts)
	top.emit(End, 0, 0, token.Pos{})
	c.prog.Top = top.finish()
	for _, s := range prog.Stmts {
		if t, ok := s.(*ast.Test); ok {
			c.prog.Tests[t] = c.test(t)
		}
	}
	return c.prog
}

// CompileExpr turns one expression into a program that returns its value.
func CompileExpr(e ast.Expr) *Program {
	c := newCompiler()
	c.prog.Top = c.exprFn("expression", e)
	return c.prog
}

type compiler struct {
	prog    *Program
	globals map[string]int32
	refs    map[*ast.Def]map[string]bool // see outerRefs
}

func newCompiler() *compiler {
	return &compiler{
		prog:    &Program{Tests: map[*ast.Test]*Test{}},
		globals: map[string]int32{},
		refs:    map[*ast.Def]map[string]bool{},
	}
}

func (c *compiler) global(name string) int32 {
	i, ok := c.globals[name]
	if !ok {
		i = int32(len(c.prog.Globals))
		c.globals[name] = i
		c.prog.Globals = append(c.prog.Globals, name)
	}
	return i
}

func (c *compiler) test(t *ast.Test) *Test {
	out := &Test{}
	params := make([]string, len(t.Binders))
	for i, b := range t.Binders {
		params[i] = b.Name
		out.Gens = append(out.Gens, c.exprFn("generator for "+b.Name, b.Gen))
	}
	f := c.newFn("test "+t.Name, TestBody, nil)
	f.declare(params, t.Body)
	f.block(t.Body)
	f.emit(End, 0, 0, t.At)
	out.Body = f.finish()
	return out
}

func (c *compiler) exprFn(name string, e ast.Expr) *Fn {
	f := c.newFn(name, Expr, nil)
	f.expr(e)
	f.emit(Return, 0, 0, e.Pos())
	return f.finish()
}

// loop is a while or for loop being compiled.
type loop struct {
	isFor    bool
	top      int   // where `continue` goes
	breaks   []int // jumps to patch to the end
	provides int   // open provide blocks when the loop started
}

// freeKey names one variable of one enclosing function.
type freeKey struct {
	owner *fn
	name  string
}

// fn is a function being compiled.
type fn struct {
	c     *compiler
	out   *Fn
	outer *fn

	params map[string]bool  // always set, so lookups can stop there
	slots  map[string]int32 // variables on the stack
	cells  map[string]int32 // variables that inner functions use
	frees  map[freeKey]int32
	consts map[any]int32

	depth    int // values on the stack right now, not counting variables
	temps    int // hidden slots in use (match keeps its value in one)
	named    int // slots with names, temps come after these
	loops    []*loop
	provides int
}

func (c *compiler) newFn(name string, kind Kind, outer *fn) *fn {
	return &fn{
		c: c, out: &Fn{Name: name, Kind: kind}, outer: outer,
		params: map[string]bool{}, slots: map[string]int32{}, cells: map[string]int32{},
		frees: map[freeKey]int32{}, consts: map[any]int32{},
	}
}

func (f *fn) finish() *Fn { return f.out }

// declare gives every variable of the function a home: a stack slot, or a
// cell if an inner function uses it too.
func (f *fn) declare(params []string, body []ast.Stmt) {
	captured := map[string]bool{}
	f.c.shared(body, captured)
	f.out.Params = len(params)
	f.out.SlotNames = append([]string{}, params...)
	f.named = len(params)
	cell := func(name string, param int) {
		f.cells[name] = int32(len(f.out.Cells))
		f.out.Cells = append(f.out.Cells, CellVar{Name: name, Param: param})
	}
	for i, p := range params {
		f.params[p] = true
		if captured[p] || f.out.Kind == LayerBody {
			cell(p, i)
		} else {
			f.slots[p] = int32(i)
		}
	}
	for _, name := range assigned(body) {
		if f.has(name) {
			continue
		}
		if captured[name] || f.out.Kind == LayerBody {
			cell(name, -1)
		} else {
			f.slots[name] = int32(f.named)
			f.out.SlotNames = append(f.out.SlotNames, name)
			f.named++
		}
	}
	f.out.Locals = f.named
}

func (f *fn) has(name string) bool {
	_, slot := f.slots[name]
	_, cell := f.cells[name]
	return slot || cell
}

// capture returns the index of an enclosing function's variable in this
// function's Free list, passing it down through the functions in between.
func (f *fn) capture(owner *fn, name string) int32 {
	key := freeKey{owner, name}
	if i, ok := f.frees[key]; ok {
		return i
	}
	var from Ref
	if f.outer == owner {
		i, ok := owner.cells[name]
		if !ok {
			panic("bytecode: " + name + " is used by an inner function but isn't a cell")
		}
		from = Ref{RefCell, i}
	} else {
		from = Ref{RefFree, f.outer.capture(owner, name)}
	}
	i := int32(len(f.out.Captures))
	f.frees[key] = i
	f.out.Captures = append(f.out.Captures, from)
	return i
}

// resolve lists the places a name can come from, nearest first. Usually there
// is one. There are more when a function assigns a name that also exists
// outside it, because a read before the assignment sees the outer variable.
func (f *fn) resolve(name string) []Ref {
	var out []Ref
	if i, ok := f.slots[name]; ok {
		out = append(out, Ref{RefLocal, i})
	} else if i, ok := f.cells[name]; ok {
		out = append(out, Ref{RefCell, i})
	}
	if f.params[name] {
		return out
	}
	for o := f.outer; o != nil; o = o.outer {
		if o.has(name) {
			out = append(out, Ref{RefFree, f.capture(o, name)})
			if o.params[name] {
				return out
			}
		}
	}
	return append(out, Ref{RefGlobal, f.c.global(name)})
}

var loadOps = [...]Op{RefLocal: Local, RefCell: Cell, RefFree: Free, RefGlobal: Global}

func (f *fn) load(name string, at token.Pos) {
	refs := f.resolve(name)
	first, chain := refs[0], int32(0)
	if len(refs) > 1 {
		f.out.Chains = append(f.out.Chains, refs[1:])
		chain = int32(len(f.out.Chains))
	}
	f.emit(loadOps[first.Kind], first.Index, chain, at)
}

// store pops the top value into a variable. Assigning always makes or changes
// a variable of this function, never one outside it.
func (f *fn) store(name string, at token.Pos) {
	if i, ok := f.slots[name]; ok {
		f.emit(SetLocal, i, 0, at)
	} else if i, ok := f.cells[name]; ok {
		f.emit(SetCell, i, 0, at)
	} else if owner := f.shares(); owner != nil {
		f.emit(SetFree, f.capture(owner, name), 0, at)
	} else {
		f.emit(SetGlobal, f.c.global(name), 0, at)
	}
}

// shares finds the function whose variables a branch uses as its own. It is
// nil for code that isn't a branch, and for branches at the top level.
func (f *fn) shares() *fn {
	if f.out.Kind != Branch {
		return nil
	}
	o := f.outer
	for o != nil && o.out.Kind == Branch {
		o = o.outer
	}
	return o
}

// emit adds an instruction and keeps track of how high the stack is.
func (f *fn) emit(op Op, a, b int32, at token.Pos) int {
	ins := Instr{op, a, b}
	f.out.Code = append(f.out.Code, ins)
	f.out.Pos = append(f.out.Pos, at)
	f.depth += StackEffect(ins, false)
	if f.depth > f.out.MaxStack {
		f.out.MaxStack = f.depth
	}
	return len(f.out.Code) - 1
}

// patch makes the jump at i go to the next instruction.
func (f *fn) patch(i int) { f.out.Code[i].A = int32(len(f.out.Code)) }

func (f *fn) patchAll(jumps []int) {
	for _, i := range jumps {
		f.patch(i)
	}
}

func (f *fn) constant(v any) int32 {
	_, isFloat := v.(float64) // 0.0 and -0.0 are equal as map keys but print differently
	if i, ok := f.consts[v]; ok && !isFloat {
		return i
	}
	i := int32(len(f.out.Consts))
	f.out.Consts = append(f.out.Consts, v)
	f.consts[v] = i
	return i
}

func (f *fn) push(v any, at token.Pos) { f.emit(Const, f.constant(v), 0, at) }

func (f *fn) extra(at token.Pos) int32 {
	f.out.Extra = append(f.out.Extra, at)
	return int32(len(f.out.Extra) - 1)
}

func (f *fn) raise(at token.Pos, format string, args ...any) {
	f.emit(Raise, f.constant(fmt.Sprintf(format, args...)), 0, at)
}

func (f *fn) decl(d any) int32 {
	f.out.Decls = append(f.out.Decls, d)
	return int32(len(f.out.Decls) - 1)
}

// temp reserves a hidden variable slot. Free it by lowering f.temps again.
func (f *fn) temp() int32 {
	slot := f.named + f.temps
	f.temps++
	if slot+1 > f.out.Locals {
		f.out.Locals = slot + 1
	}
	return int32(slot)
}

// ---------- statements ----------

func (f *fn) block(stmts []ast.Stmt) {
	for _, s := range stmts {
		depth := f.depth
		f.stmt(s)
		f.depth = depth // every statement leaves the stack as it found it
	}
}

func (f *fn) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		f.expr(s.X)
		f.emit(Discard, 0, 0, s.X.Pos())

	case *ast.Assign:
		f.assign(s)

	case *ast.If:
		var ends []int
		branch := func(cond ast.Expr, kind int32, body []ast.Stmt, last bool) {
			f.expr(cond)
			skip := f.emit(JumpIfFalse, 0, kind, cond.Pos())
			f.block(body)
			if !last {
				ends = append(ends, f.emit(Jump, 0, 0, cond.Pos()))
			}
			f.patch(skip)
		}
		branch(s.Cond, 0, s.Then, len(s.Elifs) == 0 && s.Else == nil)
		for i, el := range s.Elifs {
			branch(el.Cond, 1, el.Body, i == len(s.Elifs)-1 && s.Else == nil)
		}
		f.block(s.Else)
		f.patchAll(ends)

	case *ast.While:
		l := &loop{top: len(f.out.Code), provides: f.provides}
		f.emit(Step, 0, 0, s.At)
		f.expr(s.Cond)
		exit := f.emit(JumpIfFalse, 0, 2, s.Cond.Pos())
		f.loopBody(l, s.Body, s.At)
		f.patch(exit)
		f.patchAll(l.breaks)

	case *ast.For:
		skip := -1
		if call, ok := s.Iter.(*ast.Call); ok && isRange(call) {
			// range() in a for loop doesn't need to build its list first.
			f.load("range", call.Fn.Pos())
			for _, a := range call.Args {
				f.expr(a)
			}
			skip = f.emit(RangeIter, int32(len(call.Args)), 0, call.At)
			f.emit(Call, int32(len(call.Args)), 0, call.At)
		} else {
			f.expr(s.Iter)
		}
		f.emit(Iter, 0, 0, s.Iter.Pos())
		if skip >= 0 {
			f.out.Code[skip].B = int32(len(f.out.Code))
		}
		l := &loop{isFor: true, top: len(f.out.Code), provides: f.provides}
		next := f.emit(Next, 0, 0, s.At)
		f.store(s.Var, s.At)
		f.loopBody(l, s.Body, s.At)
		f.patch(next)
		f.patchAll(l.breaks)

	case *ast.Break:
		if len(f.loops) == 0 {
			f.emit(End, 0, 0, s.At)
			return
		}
		l := f.loops[len(f.loops)-1]
		f.leaveProvides(l, s.At)
		if l.isFor {
			f.emit(Pop, 0, 0, s.At) // the iterator
		}
		l.breaks = append(l.breaks, f.emit(Jump, 0, 0, s.At))

	case *ast.Continue:
		if len(f.loops) == 0 {
			f.emit(End, 0, 0, s.At)
			return
		}
		l := f.loops[len(f.loops)-1]
		f.leaveProvides(l, s.At)
		f.emit(Jump, int32(l.top), 0, s.At)

	case *ast.Return:
		if s.Value == nil {
			f.emit(Nil, 0, 0, s.At)
		} else {
			f.expr(s.Value)
		}
		f.emit(Return, 0, 0, s.At)

	case *ast.Pass, *ast.Test:
		// Tests are compiled on their own and run by RunTests.

	case *ast.Def:
		f.closure(s, s.At)
		f.store(s.Name, s.At)

	case *ast.Struct:
		d := &StructDecl{Decl: s, Defaults: make([]*Fn, len(s.Fields))}
		for i, fd := range s.Fields {
			if fd.Default != nil {
				d.Defaults[i] = f.c.exprFn(s.Name+"."+fd.Name, fd.Default)
			}
		}
		f.emit(Struct, f.decl(d), 0, s.At)
		f.store(s.Name, s.At)

	case *ast.Service:
		f.emit(Service, f.decl(s), 0, s.At)
		f.store(s.Name, s.At)

	case *ast.Layer:
		body := f.c.newFn("layer "+s.Name, LayerBody, nil)
		params := make([]string, len(s.Params))
		for i, p := range s.Params {
			params[i] = p.Name
		}
		body.declare(params, s.Body)
		body.block(s.Body)
		body.emit(End, 0, 0, s.At)
		f.emit(Layer, f.decl(&LayerDecl{Decl: s, Body: body.finish()}), 0, s.At)
		f.store(s.Name, s.At)

	case *ast.Import:
		d := f.decl(s)
		f.emit(Import, d, 0, s.At)
		if s.Names == nil {
			f.store(s.Module, s.At)
			return
		}
		for i, name := range s.Names {
			f.emit(ImportName, d, int32(i), s.NameAt[i])
			f.store(name, s.NameAt[i])
		}
		f.emit(Pop, 0, 0, s.At)

	case *ast.Match:
		f.match(s)

	case *ast.Assert:
		f.assert(s)

	case *ast.Fail:
		hasMsg := int32(0)
		if s.Msg != nil {
			f.expr(s.Msg)
			hasMsg = 1
		}
		f.emit(Fail, f.constant(s.Name), hasMsg, s.At)
		f.emit(Return, 0, 0, s.At)

	case *ast.Provide:
		f.provide(s)

	case *ast.Fork:
		f.fork(s)

	default:
		f.raise(s.Pos(), "can't run this statement yet")
	}
}

func isRange(call *ast.Call) bool {
	id, ok := call.Fn.(*ast.Ident)
	return ok && id.Name == "range" && len(call.Kwargs) == 0
}

func (f *fn) loopBody(l *loop, body []ast.Stmt, at token.Pos) {
	f.loops = append(f.loops, l)
	f.block(body)
	f.loops = f.loops[:len(f.loops)-1]
	f.emit(Jump, int32(l.top), 0, at)
}

// leaveProvides undoes the provide blocks a break or continue jumps out of.
func (f *fn) leaveProvides(l *loop, at token.Pos) {
	for i := l.provides; i < f.provides; i++ {
		f.emit(ProvideExit, 0, 0, at)
	}
}

var compoundOps = map[token.Kind]Op{token.PlusEq: Add, token.MinusEq: Sub, token.StarEq: Mul, token.SlashEq: Div}

func (f *fn) assign(s *ast.Assign) {
	op, compound := compoundOps[s.Op]
	switch t := s.Target.(type) {
	case *ast.Ident:
		switch {
		case !compound:
			f.expr(s.Value)
		case isLiteral(s.Value): // can't fail or change anything, so the order doesn't matter
			f.expr(t)
			f.expr(s.Value)
			f.emit(op, 0, 0, s.At)
		default:
			f.expr(s.Value)
			f.expr(t)
			f.emit(Swap, 0, 0, s.At)
			f.emit(op, 0, 0, s.At)
		}
		if _, isLayer := services.Layers[t.Name]; isLayer {
			f.raise(t.At, "'%s' is a built-in layer name and can't be reassigned", t.Name)
			return
		}
		if _, isService := services.All[t.Name]; isService {
			f.raise(t.At, "'%s' is a built-in service name and can't be reassigned", t.Name)
			return
		}
		f.store(t.Name, t.At)

	case *ast.Index:
		f.expr(s.Value)
		f.expr(t.X)
		f.expr(t.Idx)
		if compound { // value, x, i
			f.emit(Pick, 1, 0, t.At)
			f.emit(Pick, 1, 0, t.At)
			f.emit(Index, 0, 0, t.At) // value, x, i, x[i]
			f.emit(Pick, 3, 0, t.At)
			f.emit(op, 0, 0, s.At)  // value, x, i, new
			f.emit(Put, 2, 0, t.At) // new, x, i
		}
		f.emit(SetIndex, 0, 0, t.At)

	case *ast.Attr:
		f.expr(s.Value)
		f.expr(t.X)
		name := f.constant(t.Name)
		if compound { // value, x
			f.emit(Pick, 0, 0, t.At)
			f.emit(Attr, name, 0, t.At) // value, x, x.name
			f.emit(Pick, 2, 0, t.At)
			f.emit(op, 0, 0, s.At)  // value, x, new
			f.emit(Put, 1, 0, t.At) // new, x
		}
		f.emit(SetAttr, name, 0, t.At)

	default:
		f.expr(s.Value)
		f.raise(s.At, "can't assign to this")
	}
}

func (f *fn) assert(s *ast.Assert) {
	var ok int
	how := int32(AssertDetail)
	if b, isBin := s.Cond.(*ast.Binary); isBin && isComparison(b.Op) {
		f.expr(b.L)
		f.expr(b.R)
		ok = f.emit(AssertCmp, 0, int32(b.Op), b.At)
		if s.Msg != nil {
			how = AssertBoth
		}
	} else {
		f.expr(s.Cond)
		ok = f.emit(AssertTrue, 0, 0, s.Cond.Pos())
		if s.Msg != nil {
			how = AssertOnlyGiven
		}
	}
	if s.Msg != nil {
		f.expr(s.Msg)
	}
	f.emit(AssertFail, how, 0, s.At)
	f.patch(ok)
}

func isComparison(k token.Kind) bool {
	switch k {
	case token.Eq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq, token.In:
		return true
	}
	return false
}

func (f *fn) provide(s *ast.Provide) {
	f.emit(ProvideBegin, 0, 0, s.At)
	for i, l := range s.Layers {
		var name string
		var args []ast.Expr
		switch x := l.(type) {
		case *ast.Ident:
			name = x.Name
		case *ast.Call:
			name, args = x.Fn.(*ast.Ident).Name, x.Args
		default:
			f.raise(l.Pos(), "provide takes layer names like MemFs")
			return
		}
		for _, a := range args {
			f.expr(a)
		}
		if i < len(s.Names) && s.Names[i] != "" {
			f.emit(ProvideNamed, f.constant(name), int32(len(args)), l.Pos())
			f.store(s.Names[i], l.Pos())
		} else {
			f.emit(ProvideLayer, f.constant(name), int32(len(args)), l.Pos())
		}
	}
	f.emit(ProvideEnter, 0, 0, s.At)
	f.provides++
	f.block(s.Body)
	f.provides--
	f.emit(ProvideExit, 0, 0, s.At)
}

// fork compiles each branch as code of its own, because each runs on a stack
// of its own.
func (f *fn) fork(s *ast.Fork) {
	code := ForkCode{Stmt: s, Branches: make([]*Fn, len(s.Branches))}
	for i, b := range s.Branches {
		g := f.c.newFn(fmt.Sprintf("branch %d of %s", i+1, s.Word()), Branch, f.around())
		g.block(b.Body)
		g.emit(End, 0, 0, b.At)
		code.Branches[i] = g.finish()
	}
	f.out.Forks = append(f.out.Forks, code)
	end := f.emit(Fork, 0, int32(len(f.out.Forks)-1), s.At)
	f.emit(Return, 0, 0, s.At)
	f.patch(end)
}

// around is the function that code inside f captures variables from. At the
// top level there is none: those names are found by name, not captured.
func (f *fn) around() *fn {
	if f.out.Kind == Toplevel || f.out.Kind == Expr {
		return nil
	}
	return f
}

// ---------- match ----------

func (f *fn) match(m *ast.Match) {
	temps := f.temps
	subject := f.temp()
	f.expr(m.Subject)
	f.emit(SetLocal, subject, 0, m.At)
	var ends []int
	for _, mc := range m.Cases {
		inner := f.temps
		p := &pattern{f: f}
		// Names are kept aside until the whole pattern fits, so a case that
		// matches halfway doesn't change any variable.
		if bind, ok := mc.Pat.(*ast.PatBind); ok {
			f.emit(Local, subject, 0, bind.At)
			p.fails = append(p.fails, f.emit(PatBind, 0, 0, bind.At))
			f.store(bind.Name, bind.At)
		} else {
			optional := hasChoice(mc.Pat)
			if optional {
				p.unset(mc.Pat)
			}
			p.match(mc.Pat, subject)
			for _, b := range p.binds {
				skip := -1
				if optional {
					skip = f.emit(IfUnset, 0, b.slot, mc.At)
				}
				f.emit(Local, b.slot, 0, mc.At)
				f.store(b.name, mc.At)
				if skip >= 0 {
					f.patch(skip)
				}
			}
		}
		if mc.Guard != nil {
			f.expr(mc.Guard)
			p.fails = append(p.fails, f.emit(JumpIfFalse, 0, 3, mc.Guard.Pos()))
		}
		f.block(mc.Body)
		ends = append(ends, f.emit(Jump, 0, 0, mc.At))
		f.patchAll(p.fails)
		f.temps = inner
	}
	f.patchAll(ends)
	f.temps = temps
}

type binding struct {
	name string
	slot int32
}

// pattern compiles one case: jumps in fails are taken when it doesn't match.
type pattern struct {
	f     *fn
	binds []binding
	fails []int
}

func (p *pattern) slot(name string) int32 {
	for _, b := range p.binds {
		if b.name == name {
			return b.slot
		}
	}
	slot := p.f.temp()
	p.binds = append(p.binds, binding{name, slot})
	return slot
}

// hasChoice reports whether a `|` decides which names get bound.
func hasChoice(pat ast.Pattern) bool {
	switch x := pat.(type) {
	case *ast.PatOr:
		return true
	case *ast.PatStruct:
		for _, sub := range x.Pos_ {
			if hasChoice(sub) {
				return true
			}
		}
		for _, k := range x.Kw {
			if hasChoice(k.Pat) {
				return true
			}
		}
	}
	return false
}

func (p *pattern) unset(pat ast.Pattern) {
	switch x := pat.(type) {
	case *ast.PatBind:
		p.f.emit(Unset, p.slot(x.Name), 0, x.At)
	case *ast.PatOr:
		for _, alt := range x.Alts {
			p.unset(alt)
		}
	case *ast.PatStruct:
		for _, sub := range x.Pos_ {
			p.unset(sub)
		}
		for _, k := range x.Kw {
			p.unset(k.Pat)
		}
	}
}

// match checks the value in a slot against a pattern.
func (p *pattern) match(pat ast.Pattern, slot int32) {
	f := p.f
	test := func(op Op, b int32, at token.Pos) {
		f.emit(Local, slot, 0, at)
		p.fails = append(p.fails, f.emit(op, 0, b, at))
	}
	switch x := pat.(type) {
	case *ast.PatWild:

	case *ast.PatBind:
		test(PatBind, 0, x.At)
		f.emit(SetLocal, p.slot(x.Name), 0, x.At)

	case *ast.PatLit:
		v, isNil := literal(x.Value)
		if isNil {
			test(PatNil, 0, x.At)
		} else {
			test(PatLit, f.constant(v), x.At)
		}

	case *ast.PatName:
		test(PatName, f.constant(x.Name), x.At)

	case *ast.PatStruct:
		f.out.Structs = append(f.out.Structs, StructPat{Name: x.Name, Fields: len(x.Pos_)})
		test(PatStruct, int32(len(f.out.Structs)-1), x.At)
		for i, sub := range x.Pos_ {
			if _, wild := sub.(*ast.PatWild); wild {
				continue
			}
			field := f.temp()
			f.emit(Local, slot, 0, x.At)
			f.emit(Field, int32(i), 0, x.At)
			f.emit(SetLocal, field, 0, x.At)
			p.match(sub, field)
		}
		for _, k := range x.Kw {
			field := f.temp()
			f.emit(Local, slot, 0, k.At)
			f.emit(Attr, f.constant(k.Name), 0, k.At)
			f.emit(SetLocal, field, 0, k.At)
			p.match(k.Pat, field)
		}

	case *ast.PatOr:
		outside := p.fails
		var done []int
		for i, alt := range x.Alts {
			p.fails = nil
			p.match(alt, slot)
			if i == len(x.Alts)-1 {
				break
			}
			done = append(done, f.emit(Jump, 0, 0, x.At))
			f.patchAll(p.fails)
		}
		p.fails = append(outside, p.fails...)
		f.patchAll(done)

	default:
		f.raise(pat.Pos(), "unknown pattern")
	}
}

// literal is the value of a number, bool, nil or plain string.
func literal(e ast.Expr) (v any, isNil bool) {
	switch x := e.(type) {
	case *ast.IntLit:
		return x.Value, false
	case *ast.FloatLit:
		return x.Value, false
	case *ast.BoolLit:
		return x.Value, false
	case *ast.NilLit:
		return nil, true
	case *ast.StrLit:
		var b strings.Builder
		for _, p := range x.Parts {
			if p.Expr != nil {
				return nil, false
			}
			b.WriteString(p.Text)
		}
		return b.String(), false
	case *ast.Unary:
		if x.Op == token.Minus {
			switch n := x.X.(type) {
			case *ast.IntLit:
				return -n.Value, false
			case *ast.FloatLit:
				return -n.Value, false
			}
		}
	}
	return nil, false
}

func isLiteral(e ast.Expr) bool {
	v, isNil := literal(e)
	return v != nil || isNil
}

// ---------- expressions ----------

var binaryOps = map[token.Kind]Op{
	token.Plus: Add, token.Minus: Sub, token.Star: Mul, token.Slash: Div, token.Percent: Mod,
	token.Eq: Eq, token.NotEq: NotEq, token.Lt: Lt, token.LtEq: LtEq, token.Gt: Gt, token.GtEq: GtEq, token.In: In,
}

// expr adds code that leaves the value of e on top of the stack.
func (f *fn) expr(e ast.Expr) {
	depth := f.depth
	f.exprCode(e)
	f.depth = depth + 1
}

func (f *fn) exprCode(e ast.Expr) {
	if v, isNil := literal(e); isNil {
		f.emit(Nil, 0, 0, e.Pos())
		return
	} else if v != nil {
		f.push(v, e.Pos())
		return
	}
	switch e := e.(type) {
	case *ast.StrLit:
		for _, p := range e.Parts {
			if p.Expr == nil {
				f.push(p.Text, e.At)
				continue
			}
			f.expr(p.Expr)
			f.emit(Show, 0, 0, p.Expr.Pos())
		}
		if len(e.Parts) > 1 {
			f.emit(Concat, int32(len(e.Parts)), 0, e.At)
		}

	case *ast.Ident:
		f.load(e.Name, e.At)

	case *ast.ListLit:
		for _, it := range e.Items {
			f.expr(it)
		}
		f.emit(List, int32(len(e.Items)), 0, e.At)

	case *ast.MapLit:
		f.emit(Map, 0, 0, e.At)
		for _, en := range e.Entries {
			f.expr(en.Key)
			f.emit(MapKey, 0, 0, en.Key.Pos())
			f.expr(en.Value)
			f.emit(MapSet, 0, 0, en.Key.Pos())
		}

	case *ast.Unary:
		f.expr(e.X)
		op := Neg
		if e.Op == token.Not {
			op = Not
		}
		f.emit(op, 0, f.extra(e.X.Pos()), e.At)

	case *ast.Binary:
		f.expr(e.L)
		f.expr(e.R)
		f.emit(binaryOps[e.Op], 0, 0, e.At)

	case *ast.Logical:
		left, right := And, AndRight
		if e.Op == token.Or {
			left, right = Or, OrRight
		}
		f.expr(e.L)
		end := f.emit(left, 0, 0, e.L.Pos())
		f.expr(e.R)
		f.emit(right, 0, 0, e.R.Pos())
		f.patch(end)

	case *ast.Coalesce:
		f.expr(e.L)
		end := f.emit(Coalesce, 0, 0, e.At)
		f.expr(e.R)
		f.patch(end)

	case *ast.Capture:
		f.expr(e.X)

	case *ast.Lambda:
		f.closure(e.Def, e.At)

	case *ast.Try:
		f.expr(e.X)
		f.emit(Try, 0, 0, e.At)

	case *ast.Index:
		f.expr(e.X)
		f.expr(e.Idx)
		f.emit(Index, 0, 0, e.At)

	case *ast.Attr:
		f.expr(e.X)
		f.emit(Attr, f.constant(e.Name), 0, e.At)

	case *ast.Call:
		f.call(e)

	default:
		f.raise(e.Pos(), "can't evaluate this expression yet")
	}
}

func (f *fn) call(e *ast.Call) {
	args := func() {
		for _, a := range e.Args {
			f.expr(a)
		}
	}
	if m, ok := e.Fn.(*ast.Attr); ok && len(e.Kwargs) == 0 {
		f.expr(m.X)
		f.emit(Method, f.constant(m.Name), methodIndex[m.Name], m.At)
		args()
		f.emit(CallMethod, int32(len(e.Args)), 0, e.At)
		return
	}
	f.expr(e.Fn)
	args()
	if len(e.Kwargs) == 0 {
		f.emit(Call, int32(len(e.Args)), 0, e.At)
		return
	}
	names := make([]string, len(e.Kwargs))
	for i, k := range e.Kwargs {
		names[i] = k.Name
		f.expr(k.Value)
	}
	f.out.Kwargs = append(f.out.Kwargs, names)
	f.emit(CallKw, int32(len(e.Args)), int32(len(f.out.Kwargs)-1), e.At)
	f.depth -= len(names) // StackEffect can't see Kwargs
}

// closure compiles a function and adds code that makes a value of it.
func (f *fn) closure(d *ast.Def, at token.Pos) {
	g := f.c.newFn(d.Name, Function, f.around())
	g.out.Def = d
	params := make([]string, len(d.Params))
	g.out.ParamTypes = make([]TypeCode, len(d.Params))
	for i, p := range d.Params {
		params[i] = p.Name
		g.out.ParamTypes[i] = typeCode(p.Type)
	}
	g.out.RetType = typeCode(d.Ret)
	g.declare(params, d.Body)
	g.block(d.Body)
	g.emit(End, 0, 0, d.At)
	f.out.Fns = append(f.out.Fns, g.finish())
	f.emit(Closure, int32(len(f.out.Fns)-1), 0, at)
}

func typeCode(t *ast.TypeRef) TypeCode {
	if t == nil {
		return TypeAny
	}
	if len(t.Args) > 0 {
		return TypeOther
	}
	switch t.Name {
	case "any":
		return TypeAny
	case "int":
		return TypeInt
	case "float":
		return TypeFloat
	case "str":
		return TypeStr
	case "bool":
		return TypeBool
	case "list":
		return TypeList
	case "map":
		return TypeMap
	}
	return TypeOther
}
