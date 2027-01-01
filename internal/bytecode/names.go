package bytecode

import (
	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// This file answers two questions about a function's body before compiling it:
// which names does it assign, and which variables are used by code that runs
// somewhere else (an inner function, or a branch of race or parallel)?

// assigned lists the variables a body makes, in order, each once. Branches of
// race and parallel share the variables of the function they are in, so what
// they assign counts too. Inner functions have their own variables.
func assigned(body []ast.Stmt) []string {
	var out []string
	seen := map[string]bool{}
	n := ast.Names{Set: func(name string, _ token.Pos, _ bool) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}}
	n.Walk(body)
	return out
}

// shared adds to out every name that functions inside body read and that may
// come from outside them, and every name that a branch uses.
func (c *compiler) shared(body []ast.Stmt, out map[string]bool) {
	def := func(d *ast.Def) {
		for name := range c.outerRefs(d) {
			out[name] = true
		}
	}
	branch := ast.Names{
		Read: func(id *ast.Ident) { out[id.Name] = true },
		Set:  func(name string, _ token.Pos, _ bool) { out[name] = true },
		Def:  def,
	}
	n := ast.Names{Def: def, Fork: func(f *ast.Fork) {
		for _, b := range f.Branches {
			branch.Walk(b.Body)
		}
	}}
	n.Walk(body)
}

// outerRefs is the set of names a function reads, or functions inside it
// read, that aren't its parameters.
func (c *compiler) outerRefs(d *ast.Def) map[string]bool {
	if refs, ok := c.refs[d]; ok {
		return refs
	}
	refs := map[string]bool{}
	c.refs[d] = refs
	n := ast.Names{
		Read: func(id *ast.Ident) { refs[id.Name] = true },
		Set: func(name string, _ token.Pos, update bool) {
			if update { // `x = 1` doesn't read x, but `x += 1` does
				refs[name] = true
			}
		},
		Def: func(inner *ast.Def) {
			for name := range c.outerRefs(inner) {
				refs[name] = true
			}
		},
	}
	n.Walk(d.Body)
	for _, p := range d.Params {
		delete(refs, p.Name)
	}
	return refs
}
