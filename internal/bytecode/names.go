package bytecode

import (
	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// This file answers two questions about a function's body before compiling it:
// which names does it assign, and which names do the functions inside it use?

// assigned lists the variables a body makes, in order, each once. It doesn't
// look inside inner functions, which have their own variables.
func assigned(body []ast.Stmt) []string {
	var out []string
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	var pattern func(p ast.Pattern)
	pattern = func(p ast.Pattern) {
		switch p := p.(type) {
		case *ast.PatBind:
			add(p.Name)
		case *ast.PatOr:
			for _, alt := range p.Alts {
				pattern(alt)
			}
		case *ast.PatStruct:
			for _, sub := range p.Pos_ {
				pattern(sub)
			}
			for _, k := range p.Kw {
				pattern(k.Pat)
			}
		}
	}
	var block func(stmts []ast.Stmt)
	block = func(stmts []ast.Stmt) {
		for _, s := range stmts {
			switch s := s.(type) {
			case *ast.Assign:
				if id, ok := s.Target.(*ast.Ident); ok {
					add(id.Name)
				}
			case *ast.If:
				block(s.Then)
				for _, el := range s.Elifs {
					block(el.Body)
				}
				block(s.Else)
			case *ast.While:
				block(s.Body)
			case *ast.For:
				add(s.Var)
				block(s.Body)
			case *ast.Def:
				add(s.Name)
			case *ast.Struct:
				add(s.Name)
			case *ast.Service:
				add(s.Name)
			case *ast.Layer:
				add(s.Name)
			case *ast.Import:
				if s.Names == nil {
					add(s.Module)
				}
				for _, n := range s.Names {
					add(n)
				}
			case *ast.Match:
				for _, mc := range s.Cases {
					pattern(mc.Pat)
					block(mc.Body)
				}
			case *ast.Provide:
				for _, n := range s.Names {
					add(n)
				}
				block(s.Body)
			}
		}
	}
	block(body)
	return out
}

// innerRefs adds to out every name that functions inside body read and that
// may come from outside them.
func (c *compiler) innerRefs(body []ast.Stmt, out map[string]bool) {
	c.walk(body, func(string) {}, func(d *ast.Def) {
		for name := range c.outerRefs(d) {
			out[name] = true
		}
	})
}

// outerRefs is the set of names a function reads, or functions inside it
// read, that aren't its parameters.
func (c *compiler) outerRefs(d *ast.Def) map[string]bool {
	if refs, ok := c.refs[d]; ok {
		return refs
	}
	refs := map[string]bool{}
	c.refs[d] = refs
	c.walk(d.Body, func(name string) { refs[name] = true }, func(inner *ast.Def) {
		for name := range c.outerRefs(inner) {
			refs[name] = true
		}
	})
	for _, p := range d.Params {
		delete(refs, p.Name)
	}
	return refs
}

// walk calls name for every name read in the statements, and def for every
// function defined in them, without going into the functions.
func (c *compiler) walk(stmts []ast.Stmt, name func(string), def func(*ast.Def)) {
	var expr func(e ast.Expr)
	exprs := func(es []ast.Expr) {
		for _, e := range es {
			expr(e)
		}
	}
	expr = func(e ast.Expr) {
		switch e := e.(type) {
		case *ast.Ident:
			name(e.Name)
		case *ast.StrLit:
			for _, p := range e.Parts {
				if p.Expr != nil {
					expr(p.Expr)
				}
			}
		case *ast.ListLit:
			exprs(e.Items)
		case *ast.MapLit:
			for _, en := range e.Entries {
				expr(en.Key)
				expr(en.Value)
			}
		case *ast.Unary:
			expr(e.X)
		case *ast.Binary:
			expr(e.L)
			expr(e.R)
		case *ast.Logical:
			expr(e.L)
			expr(e.R)
		case *ast.Coalesce:
			expr(e.L)
			expr(e.R)
		case *ast.Call:
			expr(e.Fn)
			exprs(e.Args)
			for _, k := range e.Kwargs {
				expr(k.Value)
			}
		case *ast.Index:
			expr(e.X)
			expr(e.Idx)
		case *ast.Attr:
			expr(e.X)
		case *ast.Try:
			expr(e.X)
		case *ast.Capture:
			expr(e.X)
		case *ast.Lambda:
			def(e.Def)
		}
	}
	var block func(stmts []ast.Stmt)
	block = func(stmts []ast.Stmt) {
		for _, s := range stmts {
			switch s := s.(type) {
			case *ast.ExprStmt:
				expr(s.X)
			case *ast.Assign:
				expr(s.Value)
				if _, plain := s.Target.(*ast.Ident); !plain || s.Op != token.Assign {
					expr(s.Target) // `x = 1` doesn't read x, but `x += 1` does
				}
			case *ast.If:
				expr(s.Cond)
				block(s.Then)
				for _, el := range s.Elifs {
					expr(el.Cond)
					block(el.Body)
				}
				block(s.Else)
			case *ast.While:
				expr(s.Cond)
				block(s.Body)
			case *ast.For:
				expr(s.Iter)
				block(s.Body)
			case *ast.Return:
				if s.Value != nil {
					expr(s.Value)
				}
			case *ast.Def:
				def(s)
			case *ast.Assert:
				expr(s.Cond)
				if s.Msg != nil {
					expr(s.Msg)
				}
			case *ast.Fail:
				if s.Msg != nil {
					expr(s.Msg)
				}
			case *ast.Provide:
				exprs(s.Layers)
				block(s.Body)
			case *ast.Match:
				expr(s.Subject)
				for _, mc := range s.Cases {
					if mc.Guard != nil {
						expr(mc.Guard)
					}
					block(mc.Body)
				}
			}
		}
	}
	block(stmts)
}
