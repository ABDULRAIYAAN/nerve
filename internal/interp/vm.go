package interp

import (
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/bytecode"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// machine is the state of the bytecode VM: one stack of values shared by all
// running functions, and one frame per function call.
//
// A call to add(1, 2) uses the stack like this, growing to the right:
//
//	... | add | 1 | 2 | other variables | values being worked on
//	           ^ base
//
// The arguments are already where the function wants its first variables, so
// nothing is copied. Returning puts the result where `add` was.
type machine struct {
	stack  []Value
	sp     int // the first unused stack slot, kept up to date around calls into Go
	frames []frame
	tests  *unit // the file whose tests are running
	nested int   // how many loops are running inside each other
}

// unit is a compiled file linked to its top-level variables.
type unit struct {
	prog    *bytecode.Program
	env     *Env
	globals []*Cell // for each name in prog.Globals
}

// frame is one running piece of code.
type frame struct {
	f         *Function
	cells     []Cell // variables that inner functions use
	ip        int    // the next instruction
	base      int    // where its variables start
	ret       int    // where its result goes
	depth     int    // in.depth from before the call
	providers *providerFrame
}

// iterator walks over a snapshot of a list, or counts for range().
type iterator struct {
	items []Value
	next  int64
	step  int64
	left  int64 // numbers left to count, when items is nil
}

func (in *Interp) link(p *bytecode.Program, env *Env) *unit {
	u := &unit{prog: p, env: env, globals: make([]*Cell, len(p.Globals))}
	for i, name := range p.Globals {
		u.globals[i] = env.cell(name)
	}
	return u
}

func (in *Interp) vmRunTop(prog *ast.Program, env *Env) (Value, error) {
	u := in.link(bytecode.Compile(prog), env)
	if env == in.Globals {
		in.vm.tests = u
	}
	v, _, err := in.vmRun(u, u.prog.Top, nil)
	return v, err
}

func (in *Interp) vmEvalTop(e ast.Expr) (Value, error) {
	u := in.link(bytecode.CompileExpr(e), in.Globals)
	v, _, err := in.vmRun(u, u.prog.Top, nil)
	return v, err
}

func (in *Interp) vmStartLayer(d *layerDecl, args []Value) (*Env, error) {
	_, cells, err := in.vmRun(d.unit, d.code.Body, args)
	if err != nil {
		return nil, err
	}
	env := &Env{cells: map[string]*Cell{}, parent: d.env}
	for i, c := range d.code.Body.Cells {
		env.cells[c.Name] = &cells[i]
	}
	return env, nil
}

// vmRun runs code that isn't a function: a file, a test, a layer's body or a
// single expression. The value is nil if the code ended without returning.
func (in *Interp) vmRun(u *unit, code *bytecode.Fn, args []Value) (Value, []Cell, error) {
	return in.vmEnter(&Function{code: code, unit: u}, args)
}

// vmCall runs a function called from Go code, such as the one given to
// xs.map(). The arguments have been checked already.
func (in *Interp) vmCall(f *Function, args []Value) (Value, error) {
	v, _, err := in.vmEnter(f, args)
	return v, err
}

func (in *Interp) vmEnter(f *Function, args []Value) (Value, []Cell, error) {
	m := in.vm
	base := m.sp
	m.grow(base + len(args))
	copy(m.stack[base:], args)
	in.pushFrame(f, base, base)
	m.nested++
	v, cells, err := in.loop()
	m.nested--
	return v, cells, err
}

func (in *Interp) checkNesting(at token.Pos) error {
	if in.MaxNesting > 0 && in.vm != nil && in.vm.nested >= in.MaxNesting {
		return rtErr(at, "too much recursion through calls like map() or a layer's methods (more than %d deep)", in.MaxNesting)
	}
	return nil
}

func (m *machine) grow(size int) {
	if size <= len(m.stack) {
		return
	}
	bigger := make([]Value, size*2+256)
	copy(bigger, m.stack)
	m.stack = bigger
}

// pushFrame gets everything ready for loop to run f. Its arguments are on the stack
// from base on.
func (in *Interp) pushFrame(f *Function, base, ret int) {
	m, code := in.vm, f.code
	m.grow(base + code.Locals + code.MaxStack)
	for i := base + code.Params; i < base+code.Locals; i++ {
		m.stack[i] = nil // not set yet
	}
	fr := frame{f: f, base: base, ret: ret, depth: in.depth, providers: in.providers}
	if len(code.Cells) > 0 {
		fr.cells = make([]Cell, len(code.Cells))
		for i, c := range code.Cells {
			if c.Param >= 0 {
				fr.cells[i].v = m.stack[base+c.Param]
			}
		}
	}
	if code.Kind == bytecode.Function {
		in.depth++
	}
	m.frames = append(m.frames, fr)
	m.sp = base + code.Locals
}

// outside finds a variable that the current function hasn't set (yet) in the
// scopes around it.
func (fr *frame) outside(chain int32, at token.Pos) (Value, error) {
	refs := fr.f.code.Chains[chain-1]
	for _, r := range refs {
		var v Value
		switch r.Kind {
		case bytecode.RefFree:
			v = fr.f.free[r.Index].v
		case bytecode.RefGlobal:
			v = fr.f.unit.globals[r.Index].v
		}
		if v != nil {
			return v, nil
		}
	}
	last := refs[len(refs)-1] // always the top level
	return nil, undefined(fr.f.unit.prog.Globals[last.Index], at)
}

func undefined(name string, at token.Pos) error {
	return rtErr(at, "'%s' is not defined", name)
}

// operators maps an instruction to the operator it runs, for the cases the
// fast paths in loop don't handle.
var operators = [...]token.Kind{
	bytecode.Add: token.Plus, bytecode.Sub: token.Minus, bytecode.Mul: token.Star, bytecode.Div: token.Slash, bytecode.Mod: token.Percent,
	bytecode.Eq: token.Eq, bytecode.NotEq: token.NotEq, bytecode.Lt: token.Lt, bytecode.LtEq: token.LtEq,
	bytecode.Gt: token.Gt, bytecode.GtEq: token.GtEq, bytecode.In: token.In,
}

// loop runs the frame on top until it returns. Calls between Nerve functions
// stay inside one loop; only calls that go through Go code start another.
//
// The outer loop runs once per switch to another frame, the inner one once
// per instruction. Keeping what belongs to the frame out of the inner loop
// matters for speed: Go saves every variable that changes in a loop to memory
// on each turn. Each instruction either ends with `continue`, or falls out of
// the switch with err or result set, which leaves the frame.
//
// Calling Go code can run more Nerve code, which may move m.stack and
// m.frames to bigger arrays. fr is then an old copy, which is fine for
// reading; anything that changes in a frame is written through m.top().
func (in *Interp) loop() (Value, []Cell, error) {
	m := in.vm
	entry := len(m.frames) - 1
frames:
	for {
		fr := &m.frames[len(m.frames)-1]
		fn, base, stack := fr.f.code, fr.base, m.stack
		code, consts, globals := fn.Code, fn.Consts, fr.f.unit.globals
		sp, ip := m.sp, fr.ip

		for {
			var result Value
			var err error
			ins := &code[ip]
			ip++
			switch ins.Op {
			case bytecode.Const:
				stack[sp] = consts[ins.A]
				sp++
				continue
			case bytecode.Nil:
				stack[sp] = Nil{}
				sp++
				continue
			case bytecode.Pop:
				sp--
				continue
			case bytecode.Swap:
				stack[sp-1], stack[sp-2] = stack[sp-2], stack[sp-1]
				continue
			case bytecode.Pick:
				stack[sp] = stack[sp-1-int(ins.A)]
				sp++
				continue
			case bytecode.Put:
				sp--
				stack[sp-1-int(ins.A)] = stack[sp]
				continue

			// ---------- variables ----------

			case bytecode.Local:
				v := stack[base+int(ins.A)]
				if v == nil {
					if v, err = fr.outside(ins.B, fn.Pos[ip-1]); err != nil {
						break
					}
				}
				stack[sp] = v
				sp++
				continue
			case bytecode.Cell:
				v := fr.cells[ins.A].v
				if v == nil {
					if v, err = fr.outside(ins.B, fn.Pos[ip-1]); err != nil {
						break
					}
				}
				stack[sp] = v
				sp++
				continue
			case bytecode.Free:
				v := fr.f.free[ins.A].v
				if v == nil {
					if v, err = fr.outside(ins.B, fn.Pos[ip-1]); err != nil {
						break
					}
				}
				stack[sp] = v
				sp++
				continue
			case bytecode.Global:
				v := globals[ins.A].v
				if v == nil {
					err = undefined(fr.f.unit.prog.Globals[ins.A], fn.Pos[ip-1])
					break
				}
				stack[sp] = v
				sp++
				continue
			case bytecode.SetLocal:
				sp--
				stack[base+int(ins.A)] = stack[sp]
				continue
			case bytecode.SetCell:
				sp--
				fr.cells[ins.A].v = stack[sp]
				continue
			case bytecode.SetFree:
				sp--
				fr.f.free[ins.A].v = stack[sp]
				continue
			case bytecode.SetGlobal:
				sp--
				globals[ins.A].v = stack[sp]
				continue

			// ---------- operators ----------

			case bytecode.Add, bytecode.Sub, bytecode.Mul, bytecode.Div, bytecode.Mod,
				bytecode.Eq, bytecode.NotEq, bytecode.Lt, bytecode.LtEq, bytecode.Gt, bytecode.GtEq, bytecode.In:
				l, r := stack[sp-2], stack[sp-1]
				if a, ok := l.(int64); ok {
					if b, ok := r.(int64); ok {
						if v := intFast(ins.Op, a, b); v != nil {
							sp--
							stack[sp-1] = v
							continue
						}
					}
				}
				var v Value
				if v, err = in.binary(operators[ins.Op], l, r, fn.Pos[ip-1]); err != nil {
					break
				}
				sp--
				stack[sp-1] = v
				continue
			case bytecode.Neg:
				if stack[sp-1], err = negate(stack[sp-1], fn.Pos[ip-1], fn.Extra[ins.B]); err != nil {
					break
				}
				continue
			case bytecode.Not:
				if stack[sp-1], err = not(stack[sp-1], fn.Pos[ip-1], fn.Extra[ins.B]); err != nil {
					break
				}
				continue

			// ---------- building values ----------

			case bytecode.List:
				items := make([]Value, ins.A)
				sp -= len(items)
				copy(items, stack[sp:])
				stack[sp] = &List{Items: items}
				sp++
				continue
			case bytecode.Map:
				stack[sp] = NewMap()
				sp++
				continue
			case bytecode.MapKey:
				if stack[sp-1], err = mapKey(stack[sp-1], fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.MapSet:
				sp -= 2
				stack[sp-1].(*Map).Set(stack[sp], stack[sp+1])
				continue
			case bytecode.Show:
				if _, ok := stack[sp-1].(string); !ok {
					stack[sp-1] = Show(stack[sp-1])
				}
				continue
			case bytecode.Concat:
				sp -= int(ins.A)
				parts := stack[sp : sp+int(ins.A)]
				if err = in.room(fn.Pos[ip-1], textLen(parts)); err != nil {
					break
				}
				stack[sp] = concat(parts)
				sp++
				continue

			// ---------- parts of values ----------

			case bytecode.Index:
				var v Value
				if v, err = index(stack[sp-2], stack[sp-1], fn.Pos[ip-1]); err != nil {
					break
				}
				sp--
				stack[sp-1] = v
				continue
			case bytecode.SetIndex:
				sp -= 3
				if err = setIndex(stack[sp+1], stack[sp+2], stack[sp], fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.Attr:
				if stack[sp-1], err = in.attr(stack[sp-1], consts[ins.A].(string), fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.SetAttr:
				sp -= 2
				if err = setAttr(stack[sp+1], consts[ins.A].(string), stack[sp], fn.Pos[ip-1]); err != nil {
					break
				}
				continue

			// ---------- flow ----------

			case bytecode.Jump:
				ip = int(ins.A)
				continue
			case bytecode.JumpIfFalse:
				sp--
				ok, isBool := stack[sp].(bool)
				if !isBool {
					err = notCond(stack[sp], bytecode.Conds[ins.B], fn.Pos[ip-1])
					break
				}
				if !ok {
					ip = int(ins.A)
				}
				continue
			case bytecode.And, bytecode.Or:
				op := token.And
				if ins.Op == bytecode.Or {
					op = token.Or
				}
				left, isBool := stack[sp-1].(bool)
				if !isBool {
					err = notLogical(stack[sp-1], op, "left", fn.Pos[ip-1])
					break
				}
				if left == (op == token.Or) {
					ip = int(ins.A) // the left side decides
				} else {
					sp--
				}
				continue
			case bytecode.AndRight, bytecode.OrRight:
				if _, isBool := stack[sp-1].(bool); !isBool {
					op := token.And
					if ins.Op == bytecode.OrRight {
						op = token.Or
					}
					err = notLogical(stack[sp-1], op, "right", fn.Pos[ip-1])
					break
				}
				continue
			case bytecode.Coalesce:
				switch stack[sp-1].(type) {
				case *ErrorValue, Nil, nil:
					sp--
				default:
					ip = int(ins.A)
				}
				continue
			case bytecode.Step:
				if err = in.step(fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.Iter:
				var items []Value
				if items, err = iterate(stack[sp-1], fn.Pos[ip-1]); err != nil {
					break
				}
				stack[sp-1] = &iterator{items: items}
				continue
			case bytecode.RangeIter:
				argc := int(ins.A)
				if b, ok := stack[sp-argc-1].(*Builtin); !ok || b.Name != "range" {
					continue // the name means something else here; call it normally
				}
				it := &iterator{}
				if it.next, it.step, it.left, err = rangeArgs(fn.Pos[ip-1], stack[sp-argc:sp]); err != nil {
					break
				}
				sp -= argc
				stack[sp-1] = it
				ip = int(ins.B)
				continue
			case bytecode.Next:
				it := stack[sp-1].(*iterator)
				if len(it.items) == 0 && it.left == 0 {
					sp--
					ip = int(ins.A)
					continue
				}
				if err = in.step(fn.Pos[ip-1]); err != nil {
					break
				}
				if it.left > 0 {
					stack[sp] = it.next
					it.next += it.step
					it.left--
				} else {
					stack[sp] = it.items[0]
					it.items = it.items[1:]
				}
				sp++
				continue

			// ---------- functions ----------

			case bytecode.Closure:
				inner := fn.Fns[ins.A]
				stack[sp] = fr.closure(inner)
				sp++
				continue
			case bytecode.Method:
				// Leaves two values: what to call, and what to call it on. For
				// most methods the first already knows, and the second is unused.
				x := stack[sp-1]
				if f := fastMethod(ins.B, x); f != nil {
					stack[sp-1] = f
					stack[sp] = x
				} else if stack[sp-1], err = in.attr(x, consts[ins.A].(string), fn.Pos[ip-1]); err != nil {
					break
				} else {
					stack[sp] = nil
				}
				sp++
				continue
			case bytecode.Call, bytecode.CallMethod:
				argc := int(ins.A)
				args := stack[sp-argc : sp : sp]
				ret := sp - argc - 1
				if ins.Op == bytecode.CallMethod {
					ret--
				}
				var v Value
				switch f := stack[ret].(type) {
				case *Function:
					if err = in.checkCall(f, args, fn.Pos[ip-1]); err != nil {
						break
					}
					m.top().ip = ip
					in.pushFrame(f, sp-argc, ret)
					continue frames
				case *fastCall:
					v, err = f.fn(stack[ret+1], fn.Pos[ip-1], args)
				default:
					m.sp = sp
					v, err = in.CallValue(stack[ret], args, fn.Pos[ip-1])
				}
				if err != nil {
					break
				}
				m.stack[ret] = v
				sp = ret + 1
				if len(m.stack) != len(stack) {
					m.resume(ip, sp)
					continue frames
				}
				continue
			case bytecode.CallKw:
				names := fn.Kwargs[ins.B]
				first := sp - len(names)
				ret := first - int(ins.A) - 1
				kw := make(map[string]Value, len(names))
				for i, name := range names {
					kw[name] = stack[first+i]
				}
				if f, ok := stack[ret].(*Function); ok {
					// Every parameter gets one argument, so they fit where
					// the arguments are now.
					var args []Value
					if args, err = f.bindNamed(stack[ret+1:first], kw, names, fn.Pos[ip-1]); err != nil {
						break
					}
					if err = in.checkCall(f, args, fn.Pos[ip-1]); err != nil {
						break
					}
					copy(stack[ret+1:], args)
					m.top().ip = ip
					in.pushFrame(f, ret+1, ret)
					continue frames
				}
				m.sp = sp
				var v Value
				if v, err = in.callNamed(stack[ret], stack[ret+1:first:first], kw, names, fn.Pos[ip-1]); err != nil {
					break
				}
				m.stack[ret] = v
				m.resume(ip, ret+1)
				continue frames
			case bytecode.Return:
				sp--
				result = stack[sp]
			case bytecode.End:
				result = nil
			case bytecode.Discard:
				sp--
				if err = checkNotError(stack[sp], fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.Try:
				if ev, ok := stack[sp-1].(*ErrorValue); ok {
					err = &propagate{err: ev}
					break
				}
				continue
			case bytecode.Fail:
				e := &ErrorValue{Name: consts[ins.A].(string), At: fn.Pos[ip-1]}
				if ins.B == 1 {
					sp--
					e.Msg = Show(stack[sp])
				}
				stack[sp] = e
				sp++
				continue

			// ---------- asserts ----------

			case bytecode.AssertCmp:
				l, r := stack[sp-2], stack[sp-1]
				var v Value
				if v, err = in.binary(token.Kind(ins.B), l, r, fn.Pos[ip-1]); err != nil {
					break
				}
				if v == true {
					sp -= 2
					ip = int(ins.A)
					continue
				}
				sp--
				stack[sp-1] = Repr(l) + " " + token.Kind(ins.B).String() + " " + Repr(r) + " is false"
				continue
			case bytecode.AssertTrue:
				ok, isBool := stack[sp-1].(bool)
				if !isBool {
					err = rtErr(fn.Pos[ip-1], "assert needs true or false, but got %s %s", TypeName(stack[sp-1]), Repr(stack[sp-1]))
					break
				}
				if ok {
					sp--
					ip = int(ins.A)
					continue
				}
				stack[sp-1] = "the condition is false"
				continue
			case bytecode.AssertFail:
				msg := Show(stack[sp-1])
				if ins.A == bytecode.AssertBoth {
					msg += " (" + stack[sp-2].(string) + ")"
				}
				err = &AssertError{At: fn.Pos[ip-1], Msg: msg}

			// ---------- services ----------

			case bytecode.ProvideBegin:
				stack[sp] = &providerFrame{impls: map[string]ServiceImpl{}, parent: in.providers}
				sp++
				continue
			case bytecode.ProvideLayer, bytecode.ProvideNamed:
				first := sp - int(ins.B)
				args := append([]Value(nil), stack[first:sp]...)
				m.sp = sp
				var layer Value
				named := ins.Op == bytecode.ProvideNamed
				if layer, err = in.addLayer(stack[first-1].(*providerFrame), consts[ins.A].(string), args, named, fn.Pos[ip-1]); err != nil {
					break
				}
				sp = first
				if named {
					m.stack[sp] = layer
					sp++
				}
				m.resume(ip, sp)
				continue frames
			case bytecode.ProvideEnter:
				sp--
				in.providers = stack[sp].(*providerFrame)
				continue
			case bytecode.ProvideExit:
				in.providers = in.providers.parent
				continue

			case bytecode.Fork:
				// Each branch has a machine of its own, so this one's stack
				// stays as it is.
				m.sp = sp
				var v Value
				if v, err = in.vmFork(fr, &fn.Forks[ins.B]); err != nil {
					break
				}
				if v == nil {
					ip = int(ins.A)
					continue
				}
				stack[sp] = v
				sp++
				continue

			// ---------- patterns ----------

			case bytecode.PatBind:
				if _, isErr := stack[sp-1].(*ErrorValue); isErr {
					sp--
					ip = int(ins.A)
				}
				continue
			case bytecode.PatLit:
				sp--
				if !Equal(consts[ins.B], stack[sp]) {
					ip = int(ins.A)
				}
				continue
			case bytecode.PatNil:
				sp--
				if !Equal(Nil{}, stack[sp]) {
					ip = int(ins.A)
				}
				continue
			case bytecode.PatName:
				sp--
				if !hasName(stack[sp], consts[ins.B].(string)) {
					ip = int(ins.A)
				}
				continue
			case bytecode.PatStruct:
				sp--
				p := &fn.Structs[ins.B]
				sv, ok := stack[sp].(*StructVal)
				if !ok || sv.Type.Decl.Name != p.Name {
					ip = int(ins.A)
					continue
				}
				if err = sv.fitsPattern(p.Fields, fn.Pos[ip-1]); err != nil {
					break
				}
				continue
			case bytecode.Field:
				stack[sp-1] = stack[sp-1].(*StructVal).Vals[ins.A]
				continue
			case bytecode.Unset:
				stack[base+int(ins.A)] = nil
				continue
			case bytecode.IfUnset:
				if stack[base+int(ins.B)] == nil {
					ip = int(ins.A)
				}
				continue

			// ---------- declarations ----------

			case bytecode.Struct:
				d := fn.Decls[ins.A].(*bytecode.StructDecl)
				stack[sp] = &StructType{Decl: d.Decl, Env: fr.f.unit.env, code: d, unit: fr.f.unit}
				sp++
				continue
			case bytecode.Service:
				if stack[sp], err = in.declareService(fn.Decls[ins.A].(*ast.Service)); err != nil {
					break
				}
				sp++
				continue
			case bytecode.Layer:
				d := fn.Decls[ins.A].(*bytecode.LayerDecl)
				if stack[sp], err = in.declareLayer(&layerDecl{ast: d.Decl, env: fr.f.unit.env, code: d, unit: fr.f.unit}); err != nil {
					break
				}
				sp++
				continue
			case bytecode.Import:
				m.sp = sp
				var mod *Module
				if mod, err = in.loadModule(fn.Decls[ins.A].(*ast.Import).Module, fn.Pos[ip-1]); err != nil {
					break
				}
				m.stack[sp] = mod
				m.resume(ip, sp+1)
				continue frames
			case bytecode.ImportName:
				im := fn.Decls[ins.A].(*ast.Import)
				if stack[sp], err = stack[sp-1].(*Module).member(im.Names[ins.B], fn.Pos[ip-1]); err != nil {
					break
				}
				sp++
				continue

			case bytecode.Raise:
				err = rtErr(fn.Pos[ip-1], "%s", consts[ins.A])
			}

			// Leave the frame: with err if there is one, otherwise with result.
			isFunction := fn.Kind == bytecode.Function
			if p, ok := err.(*propagate); ok && isFunction {
				result, err = p.err, nil // `?` makes the function return the error
			}
			if err == nil && isFunction {
				if result == nil {
					result = Nil{}
				}
				if !hasType(fn.RetType, result) {
					err = checkReturn(fn.Def, result)
				}
			}
			if err != nil {
				// Drop every frame this loop started, and what they changed.
				first := &m.frames[entry]
				in.depth, in.providers, m.sp = first.depth, first.providers, first.ret
				m.frames = m.frames[:entry]
				return nil, nil, err
			}
			in.depth, in.providers = fr.depth, fr.providers
			cells, ret := fr.cells, fr.ret
			m.frames = m.frames[:len(m.frames)-1]
			if len(m.frames) == entry {
				m.sp = ret
				return result, cells, nil
			}
			stack[ret] = result
			m.sp = ret + 1
			continue frames
		}
	}
}

// closure makes a function value of code defined inside fr's code, giving it
// the variables it uses.
func (fr *frame) closure(code *bytecode.Fn) *Function {
	f := &Function{Def: code.Def, Env: fr.f.unit.env, code: code, unit: fr.f.unit}
	if len(code.Captures) > 0 {
		f.free = make([]*Cell, len(code.Captures))
		for i, r := range code.Captures {
			if r.Kind == bytecode.RefCell {
				f.free[i] = &fr.cells[r.Index]
			} else {
				f.free[i] = fr.f.free[r.Index]
			}
		}
	}
	return f
}

// vmFork runs a race or parallel block. A branch is code of its own that
// captures the variables around it, like an inner function does.
func (in *Interp) vmFork(fr *frame, code *bytecode.ForkCode) (Value, error) {
	return in.fork(code.Stmt, func(i int) (Value, error) {
		v, _, err := in.vmEnter(fr.closure(code.Branches[i]), nil)
		return v, err
	})
}

// top is the frame that is running.
func (m *machine) top() *frame { return &m.frames[len(m.frames)-1] }

// resume saves where the running frame is, for when Go code it called may
// have moved the stack or the frames to a bigger array.
func (m *machine) resume(ip, sp int) { m.top().ip, m.sp = ip, sp }

// intFast runs an operator on two ints. It returns nil when the result needs
// the slow path: an overflow, a division by zero or an unusual operator.
func intFast(op bytecode.Op, a, b int64) Value {
	switch op {
	case bytecode.Add:
		if c := a + b; (c > a) == (b > 0) {
			return c
		}
	case bytecode.Sub:
		if c := a - b; (c < a) == (b > 0) {
			return c
		}
	case bytecode.Mul:
		// Two numbers this small can't overflow.
		if int64(int32(a)) == a && int64(int32(b)) == b {
			return a * b
		}
	case bytecode.Div:
		if b > 0 {
			return a / b
		}
	case bytecode.Mod:
		if b > 0 {
			return a % b
		}
	case bytecode.Eq:
		return a == b
	case bytecode.NotEq:
		return a != b
	case bytecode.Lt:
		return a < b
	case bytecode.LtEq:
		return a <= b
	case bytecode.Gt:
		return a > b
	case bytecode.GtEq:
		return a >= b
	}
	return nil
}

// hasType is a quick check for the common types. When it says false, the
// full check decides.
func hasType(t bytecode.TypeCode, v Value) bool {
	ok := false
	switch t {
	case bytecode.TypeAny:
		ok = true
	case bytecode.TypeInt:
		_, ok = v.(int64)
	case bytecode.TypeFloat:
		if _, ok = v.(float64); !ok {
			_, ok = v.(int64)
		}
	case bytecode.TypeStr:
		_, ok = v.(string)
	case bytecode.TypeBool:
		_, ok = v.(bool)
	case bytecode.TypeList:
		_, ok = v.(*List)
	case bytecode.TypeMap:
		_, ok = v.(*Map)
	}
	return ok
}

func textLen(parts []Value) int {
	size := 0
	for _, p := range parts {
		size += len(p.(string))
	}
	return size
}

func concat(parts []Value) Value {
	var b strings.Builder
	b.Grow(textLen(parts))
	for _, p := range parts {
		b.WriteString(p.(string))
	}
	return b.String()
}

// fastCall is a built-in method the VM calls directly. The usual way makes a
// new function value each time the method is looked up, which is slow for
// something like xs.push(x) in a loop.
type fastCall struct {
	fn func(recv Value, at token.Pos, args []Value) (Value, error)
}

var listFast, mapFast [len(bytecode.Methods)]*fastCall

func init() {
	onList := map[string]func(*List, token.Pos, []Value) (Value, error){
		"push": (*List).push, "pop": (*List).pop, "contains": (*List).contains,
	}
	onMap := map[string]func(*Map, token.Pos, []Value) (Value, error){
		"get": (*Map).get, "contains": (*Map).contains,
	}
	for i, name := range bytecode.Methods {
		if f := onList[name]; f != nil {
			listFast[i] = &fastCall{func(x Value, at token.Pos, args []Value) (Value, error) { return f(x.(*List), at, args) }}
		}
		if f := onMap[name]; f != nil {
			mapFast[i] = &fastCall{func(x Value, at token.Pos, args []Value) (Value, error) { return f(x.(*Map), at, args) }}
		}
	}
}

func fastMethod(i int32, x Value) *fastCall {
	if i == 0 {
		return nil
	}
	switch x.(type) {
	case *List:
		return listFast[i]
	case *Map:
		return mapFast[i]
	}
	return nil
}
