package bytecode

import "fmt"

// StackEffect is how many values an instruction adds to the stack (negative
// if it removes some). For a conditional jump it depends on whether the jump
// is taken. CallKw also pops its named arguments, which only Fn.Kwargs knows.
func StackEffect(ins Instr, jumped bool) int {
	a, b := int(ins.A), int(ins.B)
	pick := func(taken, not int) int {
		if jumped {
			return taken
		}
		return not
	}
	switch ins.Op {
	case Const, Nil, Pick, Local, Cell, Free, Global, Map, Closure, ProvideBegin,
		Struct, Service, Layer, Import, ImportName, Method:
		return 1
	case Pop, Put, SetLocal, SetCell, SetFree, SetGlobal, Discard, JumpIfFalse, Return, AssertFail, ProvideEnter,
		PatLit, PatNil, PatName, PatStruct,
		Add, Sub, Mul, Div, Mod, Eq, NotEq, Lt, LtEq, Gt, GtEq, In, Index:
		return -1
	case MapSet, SetAttr:
		return -2
	case SetIndex:
		return -3
	case List, Concat:
		return 1 - a
	case Call, CallKw:
		return -a
	case CallMethod:
		return -a - 1
	case And, Or, Coalesce:
		return pick(0, -1)
	case RangeIter:
		return pick(-a, 0)
	case Next:
		return pick(-1, 1)
	case Fail:
		return 1 - b
	case AssertCmp:
		return pick(-2, -1)
	case AssertTrue:
		return pick(-1, 0)
	case ProvideLayer:
		return -b
	case ProvideNamed:
		return 1 - b
	case PatBind:
		return pick(-1, 0)
	case Fork:
		return pick(0, 1)
	}
	return 0
}

// JumpTarget returns where an instruction may jump, and whether it can also
// carry on to the next one.
func JumpTarget(ins Instr) (target int, jumps, falls bool) {
	switch ins.Op {
	case Jump:
		return int(ins.A), true, false
	case JumpIfFalse, And, Or, Coalesce, Next, AssertCmp, AssertTrue, PatBind, PatLit, PatNil, PatName, PatStruct, IfUnset, Fork:
		return int(ins.A), true, true
	case RangeIter:
		return int(ins.B), true, true
	case Return, End, AssertFail, Raise:
		return 0, false, false
	}
	return 0, false, true
}

// Verify follows every path through the code and checks that the stack always
// has the same height at the same instruction, never goes below empty, and
// never goes above MaxStack. The VM relies on all three, so the tests run
// this on everything they compile.
func Verify(f *Fn) error {
	height := make([]int, len(f.Code))
	for i := range height {
		height[i] = -1
	}
	var bad error
	var work []int
	visit := func(from, to, h int) {
		switch {
		case bad != nil:
		case to < 0 || to >= len(f.Code):
			bad = fmt.Errorf("%s: instruction %d goes to %d, outside the code", f.Name, from, to)
		case h < 0 || h > f.MaxStack:
			bad = fmt.Errorf("%s: stack height %d after instruction %d (%s), want 0 to %d", f.Name, h, from, f.Code[from].Op, f.MaxStack)
		case height[to] == -1:
			height[to] = h
			work = append(work, to)
		case height[to] != h:
			bad = fmt.Errorf("%s: instruction %d is reached with %d and with %d values on the stack", f.Name, to, height[to], h)
		}
	}
	visit(0, 0, 0)
	for len(work) > 0 && bad == nil {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		ins := f.Code[i]
		kw := 0
		if ins.Op == CallKw {
			kw = len(f.Kwargs[ins.B])
		}
		target, jumps, falls := JumpTarget(ins)
		if jumps {
			visit(i, target, height[i]+StackEffect(ins, true)-kw)
		}
		if falls {
			visit(i, i+1, height[i]+StackEffect(ins, false)-kw)
		}
	}
	for _, inner := range f.Fns {
		if bad == nil {
			bad = Verify(inner)
		}
	}
	for _, fork := range f.Forks {
		for _, b := range fork.Branches {
			if bad == nil {
				bad = Verify(b)
			}
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *LayerDecl:
			if bad == nil {
				bad = Verify(d.Body)
			}
		case *StructDecl:
			for _, def := range d.Defaults {
				if def != nil && bad == nil {
					bad = Verify(def)
				}
			}
		}
	}
	return bad
}

// VerifyProgram runs Verify on all the code of a program.
func VerifyProgram(p *Program) error {
	if err := Verify(p.Top); err != nil {
		return err
	}
	for _, t := range p.Tests {
		for _, f := range append([]*Fn{t.Body}, t.Gens...) {
			if err := Verify(f); err != nil {
				return err
			}
		}
	}
	return nil
}
