package bytecode

import (
	"fmt"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Disassemble writes a program's code as text, one instruction per line, with
// the source line each group of instructions comes from.
func Disassemble(prog *ast.Program) string {
	p := Compile(prog)
	d := &disasm{globals: p.Globals}
	d.fn(p.Top)
	for _, s := range prog.Stmts {
		if t, ok := s.(*ast.Test); ok {
			for _, g := range p.Tests[t].Gens {
				d.fn(g)
			}
			d.fn(p.Tests[t].Body)
		}
	}
	return d.b.String()
}

type disasm struct {
	b       strings.Builder
	globals []string
}

func (d *disasm) fn(f *Fn) {
	if d.b.Len() > 0 {
		d.b.WriteByte('\n')
	}
	name := f.Name
	if f.Kind == Function {
		params := make([]string, len(f.Def.Params))
		for i, p := range f.Def.Params {
			params[i] = p.Name
		}
		name = f.Name + "(" + strings.Join(params, ", ") + ")"
	}
	fmt.Fprintf(&d.b, "%s\n", name)
	line := 0
	for i, ins := range f.Code {
		mark := "    "
		if f.Pos[i].Line != line && f.Pos[i].Line > 0 {
			line = f.Pos[i].Line
			mark = fmt.Sprintf("%4d", line)
		}
		text := fmt.Sprintf("%s  %4d  %-14s %s", mark, i, ins.Op, d.detail(f, ins))
		d.b.WriteString(strings.TrimRight(text, " ") + "\n")
	}
	for _, decl := range f.Decls {
		switch x := decl.(type) {
		case *StructDecl:
			for _, def := range x.Defaults {
				if def != nil {
					d.fn(def)
				}
			}
		case *LayerDecl:
			d.fn(x.Body)
		}
	}
	for _, fork := range f.Forks {
		for _, b := range fork.Branches {
			d.fn(b)
		}
	}
	for _, inner := range f.Fns {
		d.fn(inner)
	}
}

// detail explains an instruction's operands.
func (d *disasm) detail(f *Fn, ins Instr) string {
	a, b := int(ins.A), int(ins.B)
	quoted := func(v any) string {
		if s, ok := v.(string); ok {
			return fmt.Sprintf("%q", s)
		}
		return fmt.Sprint(v)
	}
	target := func(to int) string { return fmt.Sprintf("-> %d", to) }
	switch ins.Op {
	case Const:
		return quoted(f.Consts[a])
	case Pick, Put, List, Concat, Call, CallMethod, Field:
		return fmt.Sprint(a)
	case Local, SetLocal, Unset:
		return d.slot(f, a)
	case Cell, SetCell:
		return f.Cells[a].Name
	case Free, SetFree:
		return fmt.Sprintf("#%d", a)
	case Global, SetGlobal:
		return d.globals[a]
	case Attr, SetAttr, Method:
		return "." + f.Consts[a].(string)
	case Fail, ProvideLayer, ProvideNamed:
		return f.Consts[a].(string)
	case Jump, And, Or, Coalesce, Next, AssertTrue, PatBind, PatNil:
		return target(a)
	case JumpIfFalse:
		return target(a) + "  (" + Conds[b] + ")"
	case AssertCmp:
		return fmt.Sprintf("%s %s", token.Kind(b), target(a))
	case PatLit, PatName:
		return quoted(f.Consts[b]) + " else " + target(a)
	case PatStruct:
		return f.Structs[b].Name + " else " + target(a)
	case IfUnset:
		return d.slot(f, b) + " " + target(a)
	case RangeIter:
		return fmt.Sprintf("%d %s", a, target(b))
	case CallKw:
		return fmt.Sprintf("%d, %s", a, strings.Join(f.Kwargs[b], ", "))
	case Closure:
		return f.Fns[a].Name
	case Fork:
		return fmt.Sprintf("%s %d %s", f.Forks[b].Stmt.Word(), len(f.Forks[b].Branches), target(a))
	case Struct:
		return f.Decls[a].(*StructDecl).Decl.Name
	case Layer:
		return f.Decls[a].(*LayerDecl).Decl.Name
	case Service:
		return f.Decls[a].(*ast.Service).Name
	case Import:
		return f.Decls[a].(*ast.Import).Module
	case ImportName:
		return f.Decls[a].(*ast.Import).Names[b]
	case Raise:
		return f.Consts[a].(string)
	}
	return ""
}

// slot names a local variable. Slots without a name hold temporary values.
func (d *disasm) slot(f *Fn, i int) string {
	if i < len(f.SlotNames) {
		return f.SlotNames[i]
	}
	return fmt.Sprintf("temp%d", i-len(f.SlotNames))
}
