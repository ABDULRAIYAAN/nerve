// Package interp runs Nerve programs.
//
// There are two engines. The tree-walker (this file) runs the syntax tree
// directly; it is simple, and it is the reference for what a program means.
// The VM (vm.go) compiles to bytecode first and is faster. Both use the same
// values, built-ins, operators and services, and the tests run every program
// through both and compare.
package interp

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// MaxDepth is how deep function calls can go before Nerve stops the program.
const MaxDepth = 10000

// Env is one scope of variables. Functions get their own Env whose parent is
// the scope they were defined in, so inner functions can see outer variables.
//
// The VM keeps function variables on its stack and only uses Env for the
// top level of a file and for layers. Those have cells instead of vars, so
// compiled code can hold on to a variable without looking up its name.
type Env struct {
	vars   map[string]Value
	cells  map[string]*Cell // nil in the tree-walker
	parent *Env
}

// Cell holds one variable. v is nil until the variable is set.
type Cell struct{ v Value }

func NewEnv(parent *Env) *Env { return &Env{vars: map[string]Value{}, parent: parent} }

func (e *Env) Get(name string) (Value, bool) {
	for s := e; s != nil; s = s.parent {
		if v, ok := s.Own(name); ok {
			return v, true
		}
	}
	return nil, false
}

func (e *Env) Set(name string, v Value) {
	if e.cells != nil {
		e.cell(name).v = v
		return
	}
	e.vars[name] = v
}

// Own looks a name up in this scope only, not in the scopes around it.
func (e *Env) Own(name string) (Value, bool) {
	if e.cells != nil {
		if c := e.cells[name]; c != nil && c.v != nil {
			return c.v, true
		}
		return nil, false
	}
	v, ok := e.vars[name]
	return v, ok
}

// cell returns the cell for a name, making an unset one if needed.
func (e *Env) cell(name string) *Cell {
	c := e.cells[name]
	if c == nil {
		c = &Cell{}
		e.cells[name] = c
	}
	return c
}

// providerFrame is one `provide` block: the layers it swapped in.
type providerFrame struct {
	impls  map[string]ServiceImpl
	parent *providerFrame
}

// Interp runs Nerve code.
type Interp struct {
	Globals   *Env
	Out       io.Writer
	providers *providerFrame
	depth     int

	// Seed and Cases control property tests (`test "x" for n in ints(0, 9):`).
	Seed  int64
	Cases int

	userServices map[string]*ast.Service
	userLayers   map[string]*layerDecl

	// Modules holds the parsed files this program may import, by name.
	Modules map[string]*ast.Program
	loaded  map[string]*Module

	// vm is the bytecode machine, or nil when the tree-walker runs the program.
	vm *machine

	// sched takes care of race and parallel blocks. It is nil while none is
	// running. order says how their branches take turns.
	sched *scheduler
	order order
	start *snapshot // what the top level left behind, for tests

	// MaxSteps stops a run after this many loop turns and calls (0 = no
	// limit). The browser playground uses it so an endless loop can't hang the page.
	MaxSteps int
	steps    int

	// MaxMemory stops a run after it has made about this many bytes of text
	// and lists, whether it still uses them or not (0 = no limit).
	MaxMemory int
	made      int

	// MaxNesting limits how deep the VM may go through Go code (0 = no
	// limit): a function called by xs.map(), a layer's method, a field
	// default. Those use the Go stack, which is small in a browser.
	MaxNesting int
}

func (in *Interp) step(at token.Pos) error {
	if in.MaxSteps <= 0 {
		return nil
	}
	in.steps++
	if in.steps > in.MaxSteps {
		return rtErr(at, "stopped after %d steps. Is there a loop that never ends?", in.MaxSteps)
	}
	return nil
}

// ProvideSandbox is like ProvideReal, but with an in-memory file system and
// an empty environment, for running code you don't trust (the playground).
func (in *Interp) ProvideSandbox() {
	impls := map[string]ServiceImpl{}
	impls["Fs"], _ = newLayer("MemFs", nil)
	impls["Clock"], _ = newLayer("SystemClock", nil)
	impls["Random"], _ = newLayer("SystemRandom", nil)
	impls["Env"], _ = newLayer("FakeEnv", []Value{NewMap()})
	in.providers = &providerFrame{impls: impls, parent: in.providers}
}

// New makes an interpreter that walks the syntax tree and prints to out.
func New(out io.Writer) *Interp { return newInterp(out, nil) }

// NewVM makes an interpreter that compiles to bytecode first. It does the
// same as New, faster.
func NewVM(out io.Writer) *Interp { return newInterp(out, &machine{}) }

func newInterp(out io.Writer, vm *machine) *Interp {
	if out == nil {
		out = os.Stdout
	}
	in := &Interp{Out: out, userServices: map[string]*ast.Service{}, userLayers: map[string]*layerDecl{}, loaded: map[string]*Module{}, vm: vm}
	in.Globals = in.baseEnv()
	return in
}

// baseEnv is a fresh top-level scope holding the built-in functions,
// services and layers. Every file (the program and each module) gets one.
func (in *Interp) baseEnv() *Env {
	env := NewEnv(nil)
	if in.vm != nil {
		env = &Env{cells: map[string]*Cell{}}
	}
	for name, b := range builtins() {
		env.Set(name, b)
	}
	for name := range services.All {
		env.Set(name, &ServiceRef{Name: name})
	}
	for name := range services.Layers {
		env.Set(name, &LayerRef{Name: name})
	}
	return env
}

// Module is an imported file: `import config` makes config.page_size work.
type Module struct {
	Name string
	Env  *Env
	done bool
}

// member is a name brought in with `from module import name`.
func (m *Module) member(name string, at token.Pos) (Value, error) {
	v, ok := m.Env.Own(name)
	if !ok {
		return nil, rtErr(at, "%s has no '%s' to import", m.Name, name)
	}
	return v, nil
}

func (in *Interp) loadModule(name string, at token.Pos) (*Module, error) {
	if m, ok := in.loaded[name]; ok {
		if !m.done {
			return nil, rtErr(at, "%s is imported while it is still loading (an import loop)", name)
		}
		return m, nil
	}
	prog, ok := in.Modules[name]
	if !ok {
		return nil, rtErr(at, "can't import %s here; imports work in files run with `nerve run` or `nerve test`", name)
	}
	m := &Module{Name: name, Env: in.baseEnv()}
	in.loaded[name] = m
	v, err := in.runTop(prog, m.Env)
	if err != nil {
		return nil, Unhandled(err)
	}
	if ev, ok := v.(*ErrorValue); ok {
		return nil, diag.New("unhandled error", ev.At, "in module %s: %s", name, ev.String())
	}
	m.done = true
	return m, nil
}

// ProvideReal makes the real file system, clock, randomness and environment
// available, as `nerve run` does for a program.
func (in *Interp) ProvideReal() {
	impls := map[string]ServiceImpl{}
	for name, s := range services.All {
		impl, _ := newLayer(s.Real, nil)
		impls[name] = impl
	}
	in.providers = &providerFrame{impls: impls, parent: in.providers}
}

// ClearProviders removes every provided service (tests start with none).
func (in *Interp) ClearProviders() { in.providers = nil }

func (in *Interp) lookupService(name string) ServiceImpl {
	for f := in.providers; f != nil; f = f.parent {
		if impl, ok := f.impls[name]; ok {
			return impl
		}
	}
	return nil
}

// ---------- control flow ----------

type ctrl int

const (
	ctrlNone ctrl = iota
	ctrlBreak
	ctrlContinue
	ctrlReturn
)

// propagate carries an error passed up by `?` to the nearest function call.
type propagate struct {
	err *ErrorValue
}

func (p *propagate) Error() string { return "unhandled error " + p.err.String() }

func rtErr(at token.Pos, format string, args ...any) error {
	return diag.New("runtime error", at, format, args...)
}

// Unhandled turns an error that escaped to the top of a program or test into
// a located diagnostic.
func Unhandled(err error) error {
	if p, ok := err.(*propagate); ok {
		return diag.New("unhandled error", p.err.At, "%s (nothing caught it with ?? before it reached the top)", p.err.String())
	}
	return err
}

// Run executes a whole program at the top level.
func (in *Interp) Run(prog *ast.Program) error {
	v, err := in.runTop(prog, in.Globals)
	if err != nil {
		return Unhandled(err)
	}
	if ev, ok := v.(*ErrorValue); ok {
		return diag.New("unhandled error", ev.At, "%s", ev.String())
	}
	return nil
}

// runTop runs a file's top-level code. The value is what a `return` or
// `fail` outside any function gave, or nil.
func (in *Interp) runTop(prog *ast.Program, env *Env) (Value, error) {
	if in.vm != nil {
		return in.vmRunTop(prog, env)
	}
	_, v, err := in.execBlock(prog.Stmts, env)
	return v, err
}

// EvalTop evaluates one expression at the top level (used by the REPL).
func (in *Interp) EvalTop(e ast.Expr) (Value, error) {
	var v Value
	var err error
	if in.vm != nil {
		v, err = in.vmEvalTop(e)
	} else {
		v, err = in.eval(e, in.Globals)
	}
	return v, Unhandled(err)
}

func (in *Interp) execBlock(stmts []ast.Stmt, env *Env) (ctrl, Value, error) {
	for _, s := range stmts {
		c, v, err := in.exec(s, env)
		if err != nil || c != ctrlNone {
			return c, v, err
		}
	}
	return ctrlNone, nil, nil
}

func (in *Interp) exec(s ast.Stmt, env *Env) (ctrl, Value, error) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		v, err := in.eval(s.X, env)
		if err != nil {
			return ctrlNone, nil, err
		}
		if e, ok := v.(*ErrorValue); ok {
			return ctrlNone, nil, diag.New("unhandled error", s.X.Pos(), "%s (handle it with ? to pass it up, or ?? to use a fallback)", e.String())
		}
		return ctrlNone, nil, nil

	case *ast.Assign:
		return ctrlNone, nil, in.assign(s, env)

	case *ast.If:
		ok, err := in.cond(s.Cond, env, "if")
		if err != nil {
			return ctrlNone, nil, err
		}
		if ok {
			return in.execBlock(s.Then, env)
		}
		for _, el := range s.Elifs {
			ok, err := in.cond(el.Cond, env, "elif")
			if err != nil {
				return ctrlNone, nil, err
			}
			if ok {
				return in.execBlock(el.Body, env)
			}
		}
		if s.Else != nil {
			return in.execBlock(s.Else, env)
		}
		return ctrlNone, nil, nil

	case *ast.While:
		for {
			if err := in.step(s.At); err != nil {
				return ctrlNone, nil, err
			}
			ok, err := in.cond(s.Cond, env, "while")
			if err != nil {
				return ctrlNone, nil, err
			}
			if !ok {
				return ctrlNone, nil, nil
			}
			c, v, err := in.execBlock(s.Body, env)
			if err != nil {
				return ctrlNone, nil, err
			}
			if c == ctrlBreak {
				return ctrlNone, nil, nil
			}
			if c == ctrlReturn {
				return c, v, nil
			}
		}

	case *ast.For:
		items, err := in.loopItems(s.Iter, env)
		if err != nil {
			return ctrlNone, nil, err
		}
		for _, it := range items {
			if err := in.step(s.At); err != nil {
				return ctrlNone, nil, err
			}
			env.Set(s.Var, it)
			c, v, err := in.execBlock(s.Body, env)
			if err != nil {
				return ctrlNone, nil, err
			}
			if c == ctrlBreak {
				break
			}
			if c == ctrlReturn {
				return c, v, nil
			}
		}
		return ctrlNone, nil, nil

	case *ast.Return:
		if s.Value == nil {
			return ctrlReturn, Nil{}, nil
		}
		v, err := in.eval(s.Value, env)
		if err != nil {
			return ctrlNone, nil, err
		}
		return ctrlReturn, v, nil

	case *ast.Break:
		return ctrlBreak, nil, nil
	case *ast.Continue:
		return ctrlContinue, nil, nil
	case *ast.Pass:
		return ctrlNone, nil, nil

	case *ast.Def:
		env.Set(s.Name, &Function{Def: s, Env: env})
		return ctrlNone, nil, nil

	case *ast.Test:
		// Tests are collected and run by RunTests, not when the file runs.
		return ctrlNone, nil, nil

	case *ast.Service:
		v, err := in.declareService(s)
		if err != nil {
			return ctrlNone, nil, err
		}
		env.Set(s.Name, v)
		return ctrlNone, nil, nil

	case *ast.Struct:
		env.Set(s.Name, &StructType{Decl: s, Env: env})
		return ctrlNone, nil, nil

	case *ast.Import:
		m, err := in.loadModule(s.Module, s.At)
		if err != nil {
			return ctrlNone, nil, err
		}
		if s.Names == nil {
			env.Set(s.Module, m)
			return ctrlNone, nil, nil
		}
		for i, name := range s.Names {
			v, err := m.member(name, s.NameAt[i])
			if err != nil {
				return ctrlNone, nil, err
			}
			env.Set(name, v)
		}
		return ctrlNone, nil, nil

	case *ast.Match:
		return in.execMatch(s, env)

	case *ast.Layer:
		v, err := in.declareLayer(&layerDecl{ast: s, env: env})
		if err != nil {
			return ctrlNone, nil, err
		}
		env.Set(s.Name, v)
		return ctrlNone, nil, nil

	case *ast.Assert:
		return ctrlNone, nil, in.assert(s, env)

	case *ast.Fail:
		e := &ErrorValue{Name: s.Name, At: s.At}
		if s.Msg != nil {
			m, err := in.eval(s.Msg, env)
			if err != nil {
				return ctrlNone, nil, err
			}
			e.Msg = Show(m)
		}
		return ctrlReturn, e, nil

	case *ast.Provide:
		frame := &providerFrame{impls: map[string]ServiceImpl{}, parent: in.providers}
		for li, l := range s.Layers {
			name, args, err := in.layerArgs(l, env)
			if err != nil {
				return ctrlNone, nil, err
			}
			named := li < len(s.Names) && s.Names[li] != ""
			inst, err := in.addLayer(frame, name, args, named, l.Pos())
			if err != nil {
				return ctrlNone, nil, err
			}
			if named {
				env.Set(s.Names[li], inst)
			}
		}
		saved := in.providers
		in.providers = frame
		c, v, err := in.execBlock(s.Body, env)
		in.providers = saved
		return c, v, err

	case *ast.Fork:
		v, err := in.fork(s, func(i int) (Value, error) {
			_, v, err := in.execBlock(s.Branches[i].Body, env)
			return v, err
		})
		if err != nil || v == nil {
			return ctrlNone, nil, err
		}
		return ctrlReturn, v, nil
	}
	return ctrlNone, nil, rtErr(s.Pos(), "can't run this statement yet")
}

// addLayer starts a layer and puts it in a provide block's frame. When the
// layer is named with `as`, it also returns the value for that name.
func (in *Interp) addLayer(frame *providerFrame, name string, args []Value, named bool, at token.Pos) (Value, error) {
	var svcName string
	var impl ServiceImpl
	var err error
	if info, ok := services.Layers[name]; ok {
		svcName = info.Service
		if impl, err = newLayer(name, args); err != nil {
			return nil, rtErr(at, "%s", err.Error())
		}
	} else if ul, ok := in.userLayers[name]; ok {
		svcName = ul.ast.Service
		if impl, err = in.newUserLayer(ul, args, at); err != nil {
			return nil, err
		}
	} else {
		return nil, rtErr(at, "'%s' isn't a layer", name)
	}
	if _, dup := frame.impls[svcName]; dup {
		return nil, rtErr(at, "this provide already gives a layer for %s", svcName)
	}
	frame.impls[svcName] = impl
	if !named {
		return nil, nil
	}
	ul, ok := impl.(*userLayer)
	if !ok {
		return nil, rtErr(at, "only your own layers can be named with `as`; built-in layers have nothing to look at")
	}
	return &LayerInstance{layer: ul}, nil
}

func (in *Interp) layerArgs(l ast.Expr, env *Env) (string, []Value, error) {
	switch x := l.(type) {
	case *ast.Ident:
		return x.Name, nil, nil
	case *ast.Call:
		id := x.Fn.(*ast.Ident)
		args := make([]Value, len(x.Args))
		for i, a := range x.Args {
			v, err := in.eval(a, env)
			if err != nil {
				return "", nil, err
			}
			args[i] = v
		}
		return id.Name, args, nil
	}
	return "", nil, rtErr(l.Pos(), "provide takes layer names like MemFs")
}

func (in *Interp) cond(e ast.Expr, env *Env, what string) (bool, error) {
	v, err := in.eval(e, env)
	if err != nil {
		return false, err
	}
	b, ok := v.(bool)
	if !ok {
		return false, notCond(v, what, e.Pos())
	}
	return b, nil
}

func notCond(v Value, what string, at token.Pos) error {
	return rtErr(at, "the %s condition must be true or false, but it is %s %s", what, TypeName(v), Repr(v))
}

// notLogical is the error for `and` and `or` on something that isn't a bool.
func notLogical(v Value, op token.Kind, side string, at token.Pos) error {
	return rtErr(at, "'%s' needs true or false on the %s, but got %s %s", op, side, TypeName(v), Repr(v))
}

// AssertError is a failed assert. The test runner shows it as a test failure.
type AssertError struct {
	At  token.Pos
	Msg string
}

func (a *AssertError) Error() string { return "assertion failed: " + a.Msg }

func (in *Interp) assert(s *ast.Assert, env *Env) error {
	// For comparisons, show both sides when the assert fails.
	if b, ok := s.Cond.(*ast.Binary); ok && isComparison(b.Op) {
		l, err := in.eval(b.L, env)
		if err != nil {
			return err
		}
		r, err := in.eval(b.R, env)
		if err != nil {
			return err
		}
		v, err := in.binary(b.Op, l, r, b.At)
		if err != nil {
			return err
		}
		if v == true {
			return nil
		}
		msg := fmt.Sprintf("%s %s %s is false", Repr(l), b.Op, Repr(r))
		if s.Msg != nil {
			m, err := in.eval(s.Msg, env)
			if err != nil {
				return err
			}
			msg = Show(m) + " (" + msg + ")"
		}
		return &AssertError{At: s.At, Msg: msg}
	}
	v, err := in.eval(s.Cond, env)
	if err != nil {
		return err
	}
	b, ok := v.(bool)
	if !ok {
		return rtErr(s.Cond.Pos(), "assert needs true or false, but got %s %s", TypeName(v), Repr(v))
	}
	if b {
		return nil
	}
	msg := "the condition is false"
	if s.Msg != nil {
		m, err := in.eval(s.Msg, env)
		if err != nil {
			return err
		}
		msg = Show(m)
	}
	return &AssertError{At: s.At, Msg: msg}
}

func isComparison(k token.Kind) bool {
	switch k {
	case token.Eq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq, token.In:
		return true
	}
	return false
}

// compoundOps maps `+=` and friends to the operator they apply.
var compoundOps = map[token.Kind]token.Kind{token.PlusEq: token.Plus, token.MinusEq: token.Minus, token.StarEq: token.Star, token.SlashEq: token.Slash}

// assign runs `target = value` and `target += value`. The value is worked out
// first, then the parts of the target, each exactly once: `xs[next()] += 1`
// calls next() one time.
func (in *Interp) assign(s *ast.Assign, env *Env) error {
	v, err := in.eval(s.Value, env)
	if err != nil {
		return err
	}
	op, compound := compoundOps[s.Op]
	switch t := s.Target.(type) {
	case *ast.Ident:
		if compound {
			old, err := in.eval(t, env)
			if err != nil {
				return err
			}
			if v, err = in.binary(op, old, v, s.At); err != nil {
				return err
			}
		}
		if _, isLayer := services.Layers[t.Name]; isLayer {
			return rtErr(t.At, "'%s' is a built-in layer name and can't be reassigned", t.Name)
		}
		if _, isService := services.All[t.Name]; isService {
			return rtErr(t.At, "'%s' is a built-in service name and can't be reassigned", t.Name)
		}
		env.Set(t.Name, v)
		return nil
	case *ast.Index:
		obj, err := in.eval(t.X, env)
		if err != nil {
			return err
		}
		idx, err := in.eval(t.Idx, env)
		if err != nil {
			return err
		}
		if compound {
			old, err := index(obj, idx, t.At)
			if err != nil {
				return err
			}
			if v, err = in.binary(op, old, v, s.At); err != nil {
				return err
			}
		}
		return setIndex(obj, idx, v, t.At)
	case *ast.Attr:
		obj, err := in.eval(t.X, env)
		if err != nil {
			return err
		}
		if compound {
			old, err := in.attr(obj, t.Name, t.At)
			if err != nil {
				return err
			}
			if v, err = in.binary(op, old, v, s.At); err != nil {
				return err
			}
		}
		return setAttr(obj, t.Name, v, t.At)
	}
	return rtErr(s.At, "can't assign to this")
}

// setIndex runs obj[idx] = v.
func setIndex(obj, idx, v Value, at token.Pos) error {
	switch o := obj.(type) {
	case *List:
		i, err := listIndex(o, idx, at)
		if err != nil {
			return err
		}
		o.Items[i] = v
		return nil
	case *Map:
		k, err := mapKey(idx, at)
		if err != nil {
			return err
		}
		o.Set(k, v)
		return nil
	}
	return rtErr(at, "can't set items of %s", aType(obj))
}

// setAttr runs obj.name = v.
func setAttr(obj Value, name string, v Value, at token.Pos) error {
	sv, ok := obj.(*StructVal)
	if !ok {
		return rtErr(at, "%s has no fields you can set", aType(obj))
	}
	return sv.set(name, v, at)
}

// ---------- expressions ----------

func (in *Interp) eval(e ast.Expr, env *Env) (Value, error) {
	switch e := e.(type) {
	case *ast.IntLit:
		return e.Value, nil
	case *ast.FloatLit:
		return e.Value, nil
	case *ast.BoolLit:
		return e.Value, nil
	case *ast.NilLit:
		return Nil{}, nil
	case *ast.StrLit:
		parts, size := make([]string, len(e.Parts)), 0
		for i, p := range e.Parts {
			parts[i] = p.Text
			if p.Expr != nil {
				v, err := in.eval(p.Expr, env)
				if err != nil {
					return nil, err
				}
				parts[i] = Show(v)
			}
			size += len(parts[i])
		}
		if len(parts) > 1 {
			if err := in.room(e.At, size); err != nil {
				return nil, err
			}
		}
		return strings.Join(parts, ""), nil
	case *ast.Ident:
		v, ok := env.Get(e.Name)
		if !ok {
			return nil, rtErr(e.At, "'%s' is not defined", e.Name)
		}
		return v, nil
	case *ast.ListLit:
		l := &List{Items: make([]Value, 0, len(e.Items))}
		for _, it := range e.Items {
			v, err := in.eval(it, env)
			if err != nil {
				return nil, err
			}
			l.Items = append(l.Items, v)
		}
		return l, nil
	case *ast.MapLit:
		m := NewMap()
		for _, en := range e.Entries {
			k, err := in.eval(en.Key, env)
			if err != nil {
				return nil, err
			}
			if k, err = mapKey(k, en.Key.Pos()); err != nil {
				return nil, err
			}
			v, err := in.eval(en.Value, env)
			if err != nil {
				return nil, err
			}
			m.Set(k, v)
		}
		return m, nil
	case *ast.Unary:
		x, err := in.eval(e.X, env)
		if err != nil {
			return nil, err
		}
		if e.Op == token.Not {
			return not(x, e.At, e.X.Pos())
		}
		return negate(x, e.At, e.X.Pos())
	case *ast.Binary:
		l, err := in.eval(e.L, env)
		if err != nil {
			return nil, err
		}
		r, err := in.eval(e.R, env)
		if err != nil {
			return nil, err
		}
		return in.binary(e.Op, l, r, e.At)
	case *ast.Logical:
		l, err := in.eval(e.L, env)
		if err != nil {
			return nil, err
		}
		lb, ok := l.(bool)
		if !ok {
			return nil, notLogical(l, e.Op, "left", e.L.Pos())
		}
		if e.Op == token.And && !lb {
			return false, nil
		}
		if e.Op == token.Or && lb {
			return true, nil
		}
		r, err := in.eval(e.R, env)
		if err != nil {
			return nil, err
		}
		rb, ok := r.(bool)
		if !ok {
			return nil, notLogical(r, e.Op, "right", e.R.Pos())
		}
		return rb, nil
	case *ast.Coalesce:
		l, err := in.eval(e.L, env)
		if err != nil {
			return nil, err
		}
		switch l.(type) {
		case *ErrorValue, Nil, nil:
			return in.eval(e.R, env)
		}
		return l, nil
	case *ast.Capture:
		return in.eval(e.X, env)
	case *ast.Lambda:
		return &Function{Def: e.Def, Env: env}, nil
	case *ast.Try:
		v, err := in.eval(e.X, env)
		if err != nil {
			return nil, err
		}
		if ev, ok := v.(*ErrorValue); ok {
			return nil, &propagate{err: ev}
		}
		return v, nil
	case *ast.Index:
		x, err := in.eval(e.X, env)
		if err != nil {
			return nil, err
		}
		idx, err := in.eval(e.Idx, env)
		if err != nil {
			return nil, err
		}
		return index(x, idx, e.At)
	case *ast.Attr:
		x, err := in.eval(e.X, env)
		if err != nil {
			return nil, err
		}
		return in.attr(x, e.Name, e.At)
	case *ast.Call:
		return in.call(e, env)
	}
	return nil, rtErr(e.Pos(), "can't evaluate this expression yet")
}

func checkNotError(v Value, at token.Pos) error {
	if ev, ok := v.(*ErrorValue); ok {
		return diag.New("unhandled error", at, "%s (handle it with ? to pass it up, or ?? to use a fallback)", ev.String())
	}
	return nil
}

func (in *Interp) attr(x Value, name string, at token.Pos) (Value, error) {
	if ev, ok := x.(*ErrorValue); ok {
		switch name {
		case "name":
			return ev.Name, nil
		case "message":
			return ev.Msg, nil
		}
		return nil, rtErr(at, "an error only has .name and .message, not '%s'", name)
	}
	switch o := x.(type) {
	case *ServiceRef:
		svc, builtin := services.All[o.Name]
		if !builtin {
			return in.userServiceMethod(o.Name, name, at)
		}
		m, ok := svc.Methods[name]
		if !ok {
			return nil, rtErr(at, "%s has no operation '%s'%s", o.Name, name, suggestService(svc))
		}
		return &BoundMethod{Recv: o, Name: o.Name + "." + name, Fn: func(in *Interp, at token.Pos, args []Value) (Value, error) {
			impl := in.lookupService(o.Name)
			if impl == nil {
				return nil, rtErr(at, "%s isn't provided here. Wrap this code in `provide %s:` (or another %s layer: %s)",
					o.Name, svc.Layers[len(svc.Layers)-1], o.Name, strings.Join(svc.Layers, ", "))
			}
			if m.Arity >= 0 && len(args) != m.Arity {
				return nil, rtErr(at, "%s.%s takes %d argument%s but got %d", o.Name, name, m.Arity, plural(m.Arity), len(args))
			}
			if err := in.takeTurn(o.Name+"."+name, at); err != nil {
				return nil, err
			}
			return impl.Call(in, name, at, args)
		}}, nil
	}
	if li, ok := x.(*LayerInstance); ok {
		return li.field(name, at)
	}
	if sv, ok := x.(*StructVal); ok {
		return sv.get(name, at)
	}
	if m, ok := x.(*Module); ok {
		if v, ok := m.Env.Own(name); ok {
			return v, nil
		}
		return nil, rtErr(at, "module %s has no '%s'", m.Name, name)
	}
	if f := method(x, name); f != nil {
		return &BoundMethod{Recv: x, Name: name, Fn: f}, nil
	}
	return nil, rtErr(at, "%s has no method or field '%s'", aType(x), name)
}

func suggestService(s *services.Service) string {
	var names []string
	for n := range s.Methods {
		names = append(names, n)
	}
	sortStrings(names)
	return " (it has: " + strings.Join(names, ", ") + ")"
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// loopItems returns what a for loop goes over. range() right in the loop makes
// no list in the VM, so its list doesn't count as memory here.
func (in *Interp) loopItems(e ast.Expr, env *Env) ([]Value, error) {
	if call, ok := e.(*ast.Call); ok && len(call.Kwargs) == 0 {
		if id, ok := call.Fn.(*ast.Ident); ok && id.Name == "range" {
			fn, args, err := in.callParts(call, env)
			if err != nil {
				return nil, err
			}
			if b, ok := fn.(*Builtin); ok && b.Name == "range" {
				return rangeItems(call.At, args)
			}
			v, err := in.CallValue(fn, args, call.At)
			if err != nil {
				return nil, err
			}
			return iterate(v, e.Pos())
		}
	}
	v, err := in.eval(e, env)
	if err != nil {
		return nil, err
	}
	return iterate(v, e.Pos())
}

// callParts works out the function of a call and its unnamed arguments.
func (in *Interp) callParts(e *ast.Call, env *Env) (fn Value, args []Value, err error) {
	if fn, err = in.eval(e.Fn, env); err != nil {
		return nil, nil, err
	}
	args = make([]Value, len(e.Args))
	for i, a := range e.Args {
		if args[i], err = in.eval(a, env); err != nil {
			return nil, nil, err
		}
	}
	return fn, args, nil
}

func (in *Interp) call(e *ast.Call, env *Env) (Value, error) {
	fn, args, err := in.callParts(e, env)
	if err != nil {
		return nil, err
	}
	if len(e.Kwargs) == 0 {
		return in.CallValue(fn, args, e.At)
	}
	kw := map[string]Value{}
	var order []string
	for _, k := range e.Kwargs {
		v, err := in.eval(k.Value, env)
		if err != nil {
			return nil, err
		}
		kw[k.Name] = v
		order = append(order, k.Name)
	}
	return in.callNamed(fn, args, kw, order, e.At)
}

// callNamed calls a struct or function with some arguments given by name.
// order lists the names as written.
func (in *Interp) callNamed(fn Value, args []Value, kw map[string]Value, order []string, at token.Pos) (Value, error) {
	switch f := fn.(type) {
	case *StructType:
		return in.construct(f, args, kw, order, at)
	case *Function:
		full, err := f.bindNamed(args, kw, order, at)
		if err != nil {
			return nil, err
		}
		return in.callFunction(f, full, at)
	}
	return nil, rtErr(at, "named arguments like %s=... only work for structs and functions you define", order[0])
}

// bindNamed puts named arguments in their parameter's place.
func (f *Function) bindNamed(args []Value, kw map[string]Value, order []string, at token.Pos) ([]Value, error) {
	full := make([]Value, len(f.Def.Params))
	set := make([]bool, len(full))
	if len(args) > len(full) {
		return nil, rtErr(at, "%s() takes %d argument%s but got %d", f.Def.Name, len(full), plural(len(full)), len(args)+len(order))
	}
	for i, a := range args {
		full[i], set[i] = a, true
	}
	for _, name := range order {
		idx := -1
		for i, p := range f.Def.Params {
			if p.Name == name {
				idx = i
			}
		}
		if idx < 0 {
			return nil, rtErr(at, "%s() has no parameter '%s'", f.Def.Name, name)
		}
		if set[idx] {
			return nil, rtErr(at, "%s() got '%s' twice", f.Def.Name, name)
		}
		full[idx], set[idx] = kw[name], true
	}
	for i, ok := range set {
		if !ok {
			return nil, rtErr(at, "%s() is missing '%s'", f.Def.Name, f.Def.Params[i].Name)
		}
	}
	return full, nil
}

// CallValue calls any callable Nerve value.
func (in *Interp) CallValue(fn Value, args []Value, at token.Pos) (Value, error) {
	switch f := fn.(type) {
	case *Function:
		return in.callFunction(f, args, at)
	case *Builtin:
		v, err := f.Fn(in, at, args)
		return in.countResult(v, err, at)
	case *BoundMethod:
		v, err := f.Fn(in, at, args)
		return in.countResult(v, err, at)
	case *LayerRef:
		return &LayerCall{Name: f.Name, Args: append([]Value(nil), args...)}, nil
	case *StructType:
		return in.construct(f, args, nil, nil, at)
	}
	if err := checkNotError(fn, at); err != nil {
		return nil, err
	}
	return nil, rtErr(at, "%s can't be called like a function", aType(fn))
}

func (in *Interp) callFunction(f *Function, args []Value, at token.Pos) (Value, error) {
	if err := in.checkCall(f, args, at); err != nil {
		return nil, err
	}
	if f.code != nil {
		if err := in.checkNesting(at); err != nil {
			return nil, err
		}
		return in.vmCall(f, args)
	}
	d := f.Def
	local := NewEnv(f.Env)
	for i, p := range d.Params {
		local.Set(p.Name, args[i])
	}
	in.depth++
	_, v, err := in.execBlock(d.Body, local)
	in.depth--
	if p, ok := err.(*propagate); ok {
		v, err = p.err, nil
	}
	if err != nil {
		return nil, err
	}
	if v == nil {
		v = Nil{}
	}
	if err := checkReturn(d, v); err != nil {
		return nil, err
	}
	return v, nil
}

// checkCall makes sure a function can be called with these arguments now.
func (in *Interp) checkCall(f *Function, args []Value, at token.Pos) error {
	d := f.Def
	if len(args) != len(d.Params) {
		return rtErr(at, "%s() takes %d argument%s but got %d", d.Name, len(d.Params), plural(len(d.Params)), len(args))
	}
	if err := in.step(at); err != nil {
		return err
	}
	if in.depth >= MaxDepth {
		return rtErr(at, "too much recursion (more than %d calls deep) in %s()", MaxDepth, d.Name)
	}
	for i := range d.Params {
		if f.code != nil && hasType(f.code.ParamTypes[i], args[i]) {
			continue
		}
		p := &d.Params[i]
		if err := checkType(p.Type, args[i]); err != nil {
			return rtErr(at, "%s() expects %s to be %s, but got %s %s", d.Name, p.Name, p.Type, TypeName(args[i]), Repr(args[i]))
		}
	}
	return nil
}

// checkReturn checks a returned value against the written return type.
// Errors are always fine; the checker makes sure `fails` lists them.
func checkReturn(d *ast.Def, v Value) error {
	if _, isErr := v.(*ErrorValue); isErr || d.Ret == nil {
		return nil
	}
	if err := checkType(d.Ret, v); err != nil {
		return rtErr(d.At, "%s() should return %s, but returned %s %s", d.Name, d.Ret, TypeName(v), Repr(v))
	}
	return nil
}

// checkType checks a value against a written type. Types it doesn't know
// (for example ones a later version of Nerve adds) are accepted.
func checkType(t *ast.TypeRef, v Value) error {
	if t == nil {
		return nil
	}
	got := TypeName(v)
	switch t.Name {
	case "any":
		return nil
	case "float":
		if got == "float" || got == "int" {
			return nil
		}
	case "int", "str", "bool", "nil", "list", "map", "function":
		if got == t.Name {
			if l, ok := v.(*List); ok && len(t.Args) == 1 {
				for _, it := range l.Items {
					if err := checkType(t.Args[0], it); err != nil {
						return err
					}
				}
			}
			return nil
		}
	default:
		// A capitalized type is a struct name: the value must be that struct.
		if t.Name != "" && t.Name[0] >= 'A' && t.Name[0] <= 'Z' {
			if sv, ok := v.(*StructVal); ok && sv.Type.Decl.Name == t.Name {
				return nil
			}
			break
		}
		return nil
	}
	return fmt.Errorf("type mismatch")
}

// ---------- operators ----------

// negate runs -x. xAt is where x is, for when it's an unhandled error.
func negate(x Value, at, xAt token.Pos) (Value, error) {
	switch n := x.(type) {
	case int64:
		if n == math.MinInt64 {
			return nil, rtErr(at, "integer overflow")
		}
		return -n, nil
	case float64:
		return -n, nil
	}
	if err := checkNotError(x, xAt); err != nil {
		return nil, err
	}
	return nil, rtErr(at, "can't negate %s", aType(x))
}

func not(x Value, at, xAt token.Pos) (Value, error) {
	if b, ok := x.(bool); ok {
		return !b, nil
	}
	if err := checkNotError(x, xAt); err != nil {
		return nil, err
	}
	return nil, rtErr(at, "'not' needs true or false, but got %s %s", TypeName(x), Repr(x))
}

// mapKey makes v ready to be a map key, or says why it can't be one.
func mapKey(v Value, at token.Pos) (Value, error) {
	k := normKey(v)
	if !hashable(k) {
		return nil, rtErr(at, "%s can't be a map key (use int, float, str, bool or nil)", aType(v))
	}
	return k, nil
}

func (in *Interp) binary(op token.Kind, l, r Value, at token.Pos) (Value, error) {
	if err := checkNotError(l, at); err != nil {
		return nil, err
	}
	if err := checkNotError(r, at); err != nil {
		return nil, err
	}
	switch op {
	case token.Eq:
		return Equal(l, r), nil
	case token.NotEq:
		return !Equal(l, r), nil
	case token.Lt, token.LtEq, token.Gt, token.GtEq:
		c, ok := compare(l, r)
		if !ok {
			return nil, rtErr(at, "can't compare %s with %s using '%s'", TypeName(l), TypeName(r), op)
		}
		switch op {
		case token.Lt:
			return c < 0, nil
		case token.LtEq:
			return c <= 0, nil
		case token.Gt:
			return c > 0, nil
		default:
			return c >= 0, nil
		}
	case token.In:
		switch c := r.(type) {
		case *List:
			for _, it := range c.Items {
				if Equal(it, l) {
					return true, nil
				}
			}
			return false, nil
		case *Map:
			_, ok := c.Get(normKey(l))
			return ok, nil
		case string:
			s, ok := l.(string)
			if !ok {
				return nil, rtErr(at, "'in' on a str needs a str on the left, got %s", TypeName(l))
			}
			return strings.Contains(c, s), nil
		}
		return nil, rtErr(at, "'in' needs a list, map or str on the right, got %s", TypeName(r))
	}

	// arithmetic
	switch a := l.(type) {
	case int64:
		switch b := r.(type) {
		case int64:
			return intOp(op, a, b, at)
		case float64:
			return floatOp(op, float64(a), b, at)
		}
	case float64:
		switch b := r.(type) {
		case int64:
			return floatOp(op, a, float64(b), at)
		case float64:
			return floatOp(op, a, b, at)
		}
	case string:
		if b, ok := r.(string); ok && op == token.Plus {
			if err := in.room(at, len(a)+len(b)); err != nil {
				return nil, err
			}
			return a + b, nil
		}
		if n, ok := r.(int64); ok && op == token.Star {
			if n < 0 || n > 10_000_000 {
				return nil, rtErr(at, "can't repeat a str %d times", n)
			}
			if err := in.fitsMany(at, int(n), len(a), 0); err != nil {
				return nil, err
			}
			in.made += int(n) * len(a)
			return strings.Repeat(a, int(n)), nil
		}
	case *List:
		if b, ok := r.(*List); ok && op == token.Plus {
			if err := in.room(at, (len(a.Items)+len(b.Items))*itemSize); err != nil {
				return nil, err
			}
			items := make([]Value, 0, len(a.Items)+len(b.Items))
			items = append(items, a.Items...)
			items = append(items, b.Items...)
			return &List{Items: items}, nil
		}
	}
	return nil, rtErr(at, "can't use '%s' on %s and %s", op, TypeName(l), TypeName(r))
}

func intOp(op token.Kind, a, b int64, at token.Pos) (Value, error) {
	switch op {
	case token.Plus:
		c := a + b
		if (c > a) != (b > 0) {
			return nil, rtErr(at, "integer overflow in %d + %d", a, b)
		}
		return c, nil
	case token.Minus:
		c := a - b
		if (c < a) != (b > 0) {
			return nil, rtErr(at, "integer overflow in %d - %d", a, b)
		}
		return c, nil
	case token.Star:
		if a == 0 || b == 0 {
			return int64(0), nil
		}
		c := a * b
		if c/b != a || (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
			return nil, rtErr(at, "integer overflow in %d * %d", a, b)
		}
		return c, nil
	case token.Slash:
		if b == 0 {
			return nil, rtErr(at, "division by zero")
		}
		if a == math.MinInt64 && b == -1 {
			return nil, rtErr(at, "integer overflow in %d / %d", a, b)
		}
		return a / b, nil
	case token.Percent:
		if b == 0 {
			return nil, rtErr(at, "division by zero (in %%)")
		}
		if b == -1 {
			return int64(0), nil
		}
		return a % b, nil
	}
	return nil, rtErr(at, "can't use '%s' on int and int", op)
}

func floatOp(op token.Kind, a, b float64, at token.Pos) (Value, error) {
	switch op {
	case token.Plus:
		return a + b, nil
	case token.Minus:
		return a - b, nil
	case token.Star:
		return a * b, nil
	case token.Slash:
		if b == 0 {
			return nil, rtErr(at, "division by zero")
		}
		return a / b, nil
	case token.Percent:
		if b == 0 {
			return nil, rtErr(at, "division by zero (in %%)")
		}
		return math.Mod(a, b), nil
	}
	return nil, rtErr(at, "can't use '%s' on floats", op)
}

func listIndex(l *List, idx Value, at token.Pos) (int, error) {
	i, ok := idx.(int64)
	if !ok {
		return 0, rtErr(at, "list index must be an int, got %s", TypeName(idx))
	}
	n := int64(len(l.Items))
	if i < 0 {
		i += n
	}
	if i < 0 || i >= n {
		return 0, rtErr(at, "index %d is out of range for a list of length %d", idx, n)
	}
	return int(i), nil
}

func index(x, idx Value, at token.Pos) (Value, error) {
	if err := checkNotError(x, at); err != nil {
		return nil, err
	}
	switch o := x.(type) {
	case *List:
		i, err := listIndex(o, idx, at)
		if err != nil {
			return nil, err
		}
		return o.Items[i], nil
	case *Map:
		v, ok := o.Get(normKey(idx))
		if !ok {
			return nil, rtErr(at, "key %s is not in the map (use m.get(key) to get nil instead)", Repr(idx))
		}
		return v, nil
	case string:
		i, ok := idx.(int64)
		if !ok {
			return nil, rtErr(at, "str index must be an int, got %s", TypeName(idx))
		}
		runes := []rune(o)
		n := int64(len(runes))
		if i < 0 {
			i += n
		}
		if i < 0 || i >= n {
			return nil, rtErr(at, "index %d is out of range for a str of length %d", idx, n)
		}
		return string(runes[i]), nil
	}
	return nil, rtErr(at, "can't index %s", aType(x))
}

func iterate(v Value, at token.Pos) ([]Value, error) {
	switch o := v.(type) {
	case *List:
		return append([]Value(nil), o.Items...), nil
	case *Map:
		return o.Keys(), nil
	case string:
		var out []Value
		for _, r := range o {
			out = append(out, string(r))
		}
		return out, nil
	}
	if err := checkNotError(v, at); err != nil {
		return nil, err
	}
	return nil, rtErr(at, "can't loop over %s", aType(v))
}
