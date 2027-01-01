package ast

import "github.com/ABDULRAIYAAN/nerve/internal/token"

// Names finds out which names a piece of code uses. Walk calls the functions
// that are set, in source order. It doesn't go into functions defined in the
// code, because those have their own variables; Def gets those instead.
type Names struct {
	Read func(id *Ident)
	// Set is called for everything that makes or changes a variable. update
	// is true for `x += 1` and friends, which read x too.
	Set func(name string, at token.Pos, update bool)
	Def func(d *Def)
	// Fork is called for race and parallel blocks. When it is nil their
	// branches are walked like any other block.
	Fork func(f *Fork)
}

func (n *Names) Walk(stmts []Stmt) {
	for _, s := range stmts {
		n.stmt(s)
	}
}

func (n *Names) set(name string, at token.Pos, update bool) {
	if n.Set != nil && name != "" {
		n.Set(name, at, update)
	}
}

func (n *Names) def(d *Def) {
	if n.Def != nil {
		n.Def(d)
	}
}

func (n *Names) stmt(s Stmt) {
	switch s := s.(type) {
	case *ExprStmt:
		n.Expr(s.X)
	case *Assign:
		n.Expr(s.Value)
		if id, ok := s.Target.(*Ident); ok {
			n.set(id.Name, id.At, s.Op != token.Assign)
		} else {
			n.Expr(s.Target)
		}
	case *If:
		n.Expr(s.Cond)
		n.Walk(s.Then)
		for _, el := range s.Elifs {
			n.Expr(el.Cond)
			n.Walk(el.Body)
		}
		n.Walk(s.Else)
	case *While:
		n.Expr(s.Cond)
		n.Walk(s.Body)
	case *For:
		n.Expr(s.Iter)
		n.set(s.Var, s.At, false)
		n.Walk(s.Body)
	case *Return:
		n.Expr(s.Value)
	case *Assert:
		n.Expr(s.Cond)
		n.Expr(s.Msg)
	case *Fail:
		n.Expr(s.Msg)
	case *Def:
		n.def(s)
		n.set(s.Name, s.At, false)
	case *Struct:
		n.set(s.Name, s.At, false)
	case *Service:
		n.set(s.Name, s.At, false)
	case *Layer:
		n.set(s.Name, s.At, false)
	case *Import:
		if s.Names == nil {
			n.set(s.Module, s.At, false)
		}
		for i, name := range s.Names {
			n.set(name, s.NameAt[i], false)
		}
	case *Match:
		n.Expr(s.Subject)
		for _, mc := range s.Cases {
			n.pattern(mc.Pat)
			n.Expr(mc.Guard)
			n.Walk(mc.Body)
		}
	case *Provide:
		for _, l := range s.Layers {
			n.Expr(l)
		}
		for _, name := range s.Names {
			n.set(name, s.At, false)
		}
		n.Walk(s.Body)
	case *Fork:
		if n.Fork != nil {
			n.Fork(s)
			return
		}
		for _, b := range s.Branches {
			n.Walk(b.Body)
		}
	}
}

func (n *Names) pattern(p Pattern) {
	switch p := p.(type) {
	case *PatBind:
		n.set(p.Name, p.At, false)
	case *PatOr:
		for _, alt := range p.Alts {
			n.pattern(alt)
		}
	case *PatStruct:
		for _, sub := range p.Pos_ {
			n.pattern(sub)
		}
		for _, k := range p.Kw {
			n.pattern(k.Pat)
		}
	}
}

// Expr is Walk for one expression. A nil expression is fine.
func (n *Names) Expr(e Expr) {
	switch e := e.(type) {
	case *Ident:
		if n.Read != nil {
			n.Read(e)
		}
	case *StrLit:
		for _, p := range e.Parts {
			n.Expr(p.Expr)
		}
	case *ListLit:
		for _, it := range e.Items {
			n.Expr(it)
		}
	case *MapLit:
		for _, en := range e.Entries {
			n.Expr(en.Key)
			n.Expr(en.Value)
		}
	case *Unary:
		n.Expr(e.X)
	case *Binary:
		n.Expr(e.L)
		n.Expr(e.R)
	case *Logical:
		n.Expr(e.L)
		n.Expr(e.R)
	case *Coalesce:
		n.Expr(e.L)
		n.Expr(e.R)
	case *Call:
		n.Expr(e.Fn)
		for _, a := range e.Args {
			n.Expr(a)
		}
		for _, k := range e.Kwargs {
			n.Expr(k.Value)
		}
	case *Index:
		n.Expr(e.X)
		n.Expr(e.Idx)
	case *Attr:
		n.Expr(e.X)
	case *Try:
		n.Expr(e.X)
	case *Capture:
		n.Expr(e.X)
	case *Lambda:
		n.def(e.Def)
	}
}
