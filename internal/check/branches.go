package check

import (
	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// fork checks a race or parallel block. A branch may do what the code around
// the block may do: the same services, the same errors passed up.
func (c *checker) fork(s *ast.Fork, sc *scope) {
	inner := *sc
	inner.inLoop, inner.topLevel, inner.branchOf = false, false, s.Word()
	for _, b := range s.Branches {
		c.stmts(b.Body, &inner)
	}
	if !s.Race {
		c.sharedVars(s)
	}
}

// usedVars is what one branch does with the variables it shares with the
// other branches, and where it does it first.
type usedVars struct {
	sets    map[string]token.Pos // x = ...
	updates map[string]token.Pos // x += ...
	reads   map[string]token.Pos
	order   []string // names in sets and updates, in source order
}

func branchVars(body []ast.Stmt) usedVars {
	u := usedVars{map[string]token.Pos{}, map[string]token.Pos{}, map[string]token.Pos{}, nil}
	first := func(m map[string]token.Pos, name string, at token.Pos) {
		if _, ok := m[name]; !ok {
			m[name] = at
		}
	}
	// Inside a function, its parameters and own variables are not shared.
	own := []map[string]bool{}
	read := func(id *ast.Ident) {
		for _, names := range own {
			if names[id.Name] {
				return
			}
		}
		first(u.reads, id.Name, id.At)
	}
	var def func(d *ast.Def)
	def = func(d *ast.Def) {
		names := map[string]bool{}
		for _, p := range d.Params {
			names[p.Name] = true
		}
		mine := ast.Names{Set: func(name string, _ token.Pos, _ bool) { names[name] = true }}
		mine.Walk(d.Body)
		own = append(own, names)
		inside := ast.Names{Read: read, Def: def}
		inside.Walk(d.Body)
		own = own[:len(own)-1]
	}
	n := ast.Names{Read: read, Def: def, Set: func(name string, at token.Pos, update bool) {
		u.order = append(u.order, name)
		if update {
			first(u.updates, name, at)
		} else {
			first(u.sets, name, at)
		}
	}}
	n.Walk(body)
	return u
}

// sharedVars reports a variable that one branch of a parallel block sets while
// another one sets or reads it. What the program does would then depend on
// which branch gets there first. Several branches may all use `+=` on the
// same variable, because every += counts whatever the order.
func (c *checker) sharedVars(s *ast.Fork) {
	used := make([]usedVars, len(s.Branches))
	for i, b := range s.Branches {
		used[i] = branchVars(b.Body)
	}
	done := map[string]bool{}
	for j, b := range used {
		for _, a := range used[:j] {
			for _, name := range append(append([]string{}, a.order...), b.order...) {
				if done[name] {
					continue
				}
				_, aSets := a.sets[name]
				_, aUpdates := a.updates[name]
				_, aReads := a.reads[name]
				_, bReads := b.reads[name]
				bSet, bSets := b.sets[name]
				bUpdate, bUpdates := b.updates[name]
				aChanges, bChanges := aSets || aUpdates, bSets || bUpdates
				switch {
				case aChanges && bReads:
					c.readsShared(name, b.reads[name])
				case bChanges && aReads:
					c.readsShared(name, a.reads[name])
				case aChanges && bChanges && (aSets || bSets):
					at := bSet
					if !bSets {
						at = bUpdate
					}
					c.errorf(at, "two branches of this parallel change '%s', so its value depends on which one is last. Use a different name in each branch", name)
				default:
					continue
				}
				done[name] = true
			}
		}
	}
}

func (c *checker) readsShared(name string, at token.Pos) {
	c.errorf(at, "this branch reads '%s' while another branch of the same parallel changes it, so it may see the old value. Move this below the block, or put both steps in one branch with `do:`", name)
}
