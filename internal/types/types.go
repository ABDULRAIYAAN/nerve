// Package types finds type mistakes before a Nerve program runs.
//
// Nerve is dynamically typed, but much of a program's types are plain to see:
// literals, annotated parameters, declared return types and struct fields. This
// checker follows those and reports only what it is sure of. Whenever a type
// can't be known for certain it becomes "unknown", and unknown never causes an
// error, so a correct program is never rejected.
package types

import (
	"sort"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Kind is the outer shape of a type.
type Kind int

const (
	Unknown Kind = iota
	Int
	Float
	Str
	Bool
	Nil
	List
	Map
	Func
	Struct
	Gen
)

// T is a type. Elem is the item type of a list (nil when unknown); Name is a
// struct's name.
type T struct {
	Kind Kind
	Elem *T
	Name string
}

var (
	unknown = &T{Kind: Unknown}
	tInt    = &T{Kind: Int}
	tFloat  = &T{Kind: Float}
	tStr    = &T{Kind: Str}
	tBool   = &T{Kind: Bool}
	tNil    = &T{Kind: Nil}
	tMap    = &T{Kind: Map}
	tFunc   = &T{Kind: Func}
	tGen    = &T{Kind: Gen}
)

func listOf(elem *T) *T {
	if elem == nil || elem.Kind == Unknown {
		return &T{Kind: List}
	}
	return &T{Kind: List, Elem: elem}
}

func (t *T) String() string {
	switch t.Kind {
	case Int:
		return "int"
	case Float:
		return "float"
	case Str:
		return "str"
	case Bool:
		return "bool"
	case Nil:
		return "nil"
	case List:
		if t.Elem != nil {
			return "list[" + t.Elem.String() + "]"
		}
		return "list"
	case Map:
		return "map"
	case Func:
		return "function"
	case Struct:
		return t.Name
	case Gen:
		return "generator"
	}
	return "unknown"
}

func known(t *T) bool   { return t != nil && t.Kind != Unknown }
func numeric(t *T) bool { return t.Kind == Int || t.Kind == Float }

// same reports whether two known types are the same.
func same(a, b *T) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case Struct:
		return a.Name == b.Name
	case List:
		if a.Elem == nil || b.Elem == nil {
			return a.Elem == nil && b.Elem == nil
		}
		return same(a.Elem, b.Elem)
	}
	return true
}

// assignable reports whether a value of type got may go where want is expected.
// Anything unknown is allowed.
func assignable(want, got *T) bool {
	if !known(want) || !known(got) {
		return true
	}
	if want.Kind == Float && got.Kind == Int {
		return true
	}
	if want.Kind != got.Kind {
		return false
	}
	switch want.Kind {
	case Struct:
		return want.Name == got.Name
	case List:
		if want.Elem == nil || got.Elem == nil {
			return true
		}
		return assignable(want.Elem, got.Elem)
	}
	return true
}

// merge is the type of a variable assigned both a and b: the common type, or unknown.
func merge(a, b *T) *T {
	if a == nil {
		return b
	}
	if !known(a) || !known(b) {
		return unknown
	}
	if same(a, b) {
		return a
	}
	if numeric(a) && numeric(b) {
		return tFloat
	}
	if a.Kind == List && b.Kind == List {
		return &T{Kind: List}
	}
	return unknown
}

// ---------- the checker ----------

type checker struct {
	defs    map[string]*ast.Def
	structs map[string]*ast.Struct
	svcs    map[string]*ast.Service
	shadow  map[string]bool // def names that are also variables somewhere
	globals map[string]*T
	errs    []*diag.Error
	report  bool // false during the first pass, which only learns variable types
}

// scope is one function body (or the top level) being checked.
type scope struct {
	fn   *ast.Def
	vars map[string]*T
}

// Check returns every type mistake it is sure of, in source order.
func Check(prog *ast.Program) []*diag.Error { return CheckModules(prog, nil) }

// CheckModules is Check for a program that imports modules. Names brought in
// with `from m import a` are checked like the file's own; `m.a` calls through
// `import m` are not followed.
func CheckModules(prog *ast.Program, mods map[string]*ast.Program) []*diag.Error {
	c := &checker{defs: map[string]*ast.Def{}, structs: map[string]*ast.Struct{}, svcs: map[string]*ast.Service{}, shadow: map[string]bool{}}
	for _, s := range prog.Stmts {
		im, ok := s.(*ast.Import)
		if !ok || mods[im.Module] == nil {
			continue
		}
		if im.Names == nil {
			c.shadow[im.Module] = true
			continue
		}
		for _, name := range im.Names {
			for _, ms := range mods[im.Module].Stmts {
				switch m := ms.(type) {
				case *ast.Def:
					if m.Name == name {
						c.defs[name] = m
					}
				case *ast.Struct:
					if m.Name == name {
						c.structs[name] = m
					}
				case *ast.Service:
					if m.Name == name {
						c.svcs[name] = m
					}
				}
			}
		}
	}
	c.collect(prog.Stmts)
	for name := range c.defs {
		if c.shadow[name] {
			delete(c.defs, name)
		}
	}
	// Top-level variables: learn them first, then check with what was learned.
	c.globals = c.learn(nil, prog.Stmts, nil)
	c.report = true
	c.block(&scope{vars: c.globals}, prog.Stmts)

	sort.SliceStable(c.errs, func(i, j int) bool {
		a, b := c.errs[i].Pos, c.errs[j].Pos
		return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
	})
	// One mistake is reported once, even if two checks reach it.
	var out []*diag.Error
	seen := map[string]bool{}
	for _, e := range c.errs {
		key := e.Pos.String() + e.Msg
		if !seen[key] {
			seen[key] = true
			out = append(out, e)
		}
	}
	return out
}

func (c *checker) errorf(at token.Pos, format string, args ...any) {
	if c.report {
		c.errs = append(c.errs, diag.New("type error", at, format, args...))
	}
}

func (c *checker) collect(stmts []ast.Stmt) {
	var walk func([]ast.Stmt)
	walk = func(stmts []ast.Stmt) {
		for _, s := range stmts {
			switch s := s.(type) {
			case *ast.Def:
				if _, dup := c.defs[s.Name]; dup {
					c.shadow[s.Name] = true
				}
				c.defs[s.Name] = s
				for _, p := range s.Params {
					c.shadow[p.Name] = true
				}
				walk(s.Body)
			case *ast.Struct:
				c.structs[s.Name] = s
			case *ast.Service:
				c.svcs[s.Name] = s
			case *ast.Assign:
				if id, ok := s.Target.(*ast.Ident); ok {
					c.shadow[id.Name] = true
				}
			case *ast.For:
				c.shadow[s.Var] = true
				walk(s.Body)
			case *ast.If:
				walk(s.Then)
				for _, e := range s.Elifs {
					walk(e.Body)
				}
				walk(s.Else)
			case *ast.While:
				walk(s.Body)
			case *ast.Test:
				for _, b := range s.Binders {
					c.shadow[b.Name] = true
				}
				walk(s.Body)
			case *ast.Provide:
				for _, n := range s.Names {
					c.shadow[n] = true
				}
				walk(s.Body)
			case *ast.Layer:
				for _, inner := range s.Body {
					if d, ok := inner.(*ast.Def); ok {
						c.shadow[d.Name] = true // layer methods aren't called by name
						walk(d.Body)
					}
				}
			case *ast.Match:
				for _, mc := range s.Cases {
					walk(mc.Body)
				}
			case *ast.Fork:
				for _, b := range s.Branches {
					walk(b.Body)
				}
			}
		}
	}
	walk(stmts)
}

// typeOf turns a written type into a T.
func (c *checker) typeOf(t *ast.TypeRef) *T {
	if t == nil {
		return unknown
	}
	switch t.Name {
	case "int":
		return tInt
	case "float":
		return tFloat
	case "str":
		return tStr
	case "bool":
		return tBool
	case "nil":
		return tNil
	case "map":
		return tMap
	case "function":
		return tFunc
	case "list":
		if len(t.Args) == 1 {
			return listOf(c.typeOf(t.Args[0]))
		}
		return &T{Kind: List}
	}
	if _, ok := c.structs[t.Name]; ok {
		return &T{Kind: Struct, Name: t.Name}
	}
	return unknown
}

// learn makes a first pass over a body to find each variable's type. A
// variable given two different types becomes unknown, so the real check never
// trusts a guess that a later line breaks.
func (c *checker) learn(fn *ast.Def, body []ast.Stmt, outer map[string]*T) map[string]*T {
	vars := map[string]*T{}
	for k, v := range outer {
		vars[k] = v
	}
	if fn != nil {
		for _, p := range fn.Params {
			vars[p.Name] = c.typeOf(p.Type)
		}
	}
	learned := map[string]*T{}
	sc := &scope{fn: fn, vars: vars}
	set := func(name string, t *T) {
		if fn != nil && isParam(fn, name) {
			if !assignable(vars[name], t) {
				learned[name] = unknown
			}
			return
		}
		if prev, ok := learned[name]; ok {
			learned[name] = merge(prev, t)
		} else {
			learned[name] = t
		}
		vars[name] = learned[name]
	}
	var walk func([]ast.Stmt)
	walk = func(stmts []ast.Stmt) {
		for _, s := range stmts {
			switch s := s.(type) {
			case *ast.Assign:
				if id, ok := s.Target.(*ast.Ident); ok {
					t := c.expr(sc, s.Value)
					if s.Op != token.Assign {
						t = c.arith(plainOp(s.Op), orUnknown(vars[id.Name]), t)
						if t == nil {
							t = unknown
						}
					}
					set(id.Name, t)
				}
			case *ast.For:
				set(s.Var, elemOf(c.expr(sc, s.Iter)))
				walk(s.Body)
			case *ast.If:
				walk(s.Then)
				for _, e := range s.Elifs {
					walk(e.Body)
				}
				walk(s.Else)
			case *ast.While:
				walk(s.Body)
			case *ast.Provide:
				for _, n := range s.Names {
					if n != "" {
						set(n, unknown)
					}
				}
				walk(s.Body)
			case *ast.Match:
				for _, mc := range s.Cases {
					for _, n := range patternNames(mc.Pat) {
						set(n, unknown)
					}
					walk(mc.Body)
				}
			case *ast.Fork:
				for _, b := range s.Branches {
					walk(b.Body)
				}
			}
		}
	}
	// Twice, so a variable used in a loop before a later line changes it is seen.
	walk(body)
	walk(body)
	out := map[string]*T{}
	for k, v := range outer {
		out[k] = v
	}
	if fn != nil {
		for _, p := range fn.Params {
			out[p.Name] = c.typeOf(p.Type)
			if t, ok := learned[p.Name]; ok && !known(t) {
				out[p.Name] = unknown
			}
		}
	}
	for k, v := range learned {
		if fn == nil || !isParam(fn, k) {
			out[k] = v
		}
	}
	return out
}

func isParam(fn *ast.Def, name string) bool {
	for _, p := range fn.Params {
		if p.Name == name {
			return true
		}
	}
	return false
}

func patternNames(p ast.Pattern) []string {
	switch p := p.(type) {
	case *ast.PatBind:
		return []string{p.Name}
	case *ast.PatStruct:
		var out []string
		for _, s := range p.Pos_ {
			out = append(out, patternNames(s)...)
		}
		for _, k := range p.Kw {
			out = append(out, patternNames(k.Pat)...)
		}
		return out
	case *ast.PatOr:
		var out []string
		for _, a := range p.Alts {
			out = append(out, patternNames(a)...)
		}
		return out
	}
	return nil
}

func elemOf(t *T) *T {
	switch t.Kind {
	case List:
		if t.Elem != nil {
			return t.Elem
		}
	case Str:
		return tStr
	}
	return unknown
}

// ---------- statements ----------

func (c *checker) block(sc *scope, stmts []ast.Stmt) {
	for _, s := range stmts {
		c.stmt(sc, s)
	}
}

func (c *checker) stmt(sc *scope, s ast.Stmt) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		c.expr(sc, s.X)
	case *ast.Assign:
		v := c.expr(sc, s.Value)
		switch t := s.Target.(type) {
		case *ast.Ident:
			if s.Op != token.Assign {
				c.arithAt(s.At, s.Op, sc.vars[t.Name], v)
			}
		case *ast.Attr:
			obj := c.expr(sc, t.X)
			if ft := c.field(obj, t); ft != nil && s.Op == token.Assign && !assignable(ft, v) {
				c.errorf(t.At, "%s's field '%s' is %s, but this is %s", obj.Name, t.Name, ft, v)
			}
		case *ast.Index:
			c.expr(sc, t)
		}
	case *ast.If:
		c.cond(sc, s.Cond, "if")
		c.block(sc, s.Then)
		for _, e := range s.Elifs {
			c.cond(sc, e.Cond, "elif")
			c.block(sc, e.Body)
		}
		c.block(sc, s.Else)
	case *ast.While:
		c.cond(sc, s.Cond, "while")
		c.block(sc, s.Body)
	case *ast.For:
		it := c.expr(sc, s.Iter)
		if known(it) && it.Kind != List && it.Kind != Map && it.Kind != Str {
			c.errorf(s.Iter.Pos(), "can't loop over %s; a for loop needs a list, map or str", it)
		}
		c.block(sc, s.Body)
	case *ast.Return:
		if sc.fn == nil || sc.fn.Name == "lambda" {
			if s.Value != nil {
				c.expr(sc, s.Value)
			}
			return
		}
		want := c.typeOf(sc.fn.Ret)
		if s.Value == nil {
			if known(want) && want.Kind != Nil {
				c.errorf(s.At, "%s() should return %s, but this return gives back nothing", sc.fn.Name, want)
			}
			return
		}
		got := c.expr(sc, s.Value)
		if !assignable(want, got) {
			c.errorf(s.Value.Pos(), "%s() should return %s, but this is %s", sc.fn.Name, want, got)
		}
	case *ast.Assert:
		c.cond(sc, s.Cond, "assert")
		if s.Msg != nil {
			c.expr(sc, s.Msg)
		}
	case *ast.Fail:
		if s.Msg != nil {
			c.expr(sc, s.Msg)
		}
	case *ast.Def:
		vars := c.learn(s, s.Body, sc.vars)
		c.block(&scope{fn: s, vars: vars}, s.Body)
	case *ast.Test:
		vars := map[string]*T{}
		for k, v := range c.globals {
			vars[k] = v
		}
		for _, b := range s.Binders {
			c.expr(sc, b.Gen)
			vars[b.Name] = genElem(b.Gen)
		}
		vars = c.learn(nil, s.Body, vars)
		c.block(&scope{vars: vars}, s.Body)
	case *ast.Provide:
		for _, l := range s.Layers {
			if call, ok := l.(*ast.Call); ok {
				for _, a := range call.Args {
					c.expr(sc, a)
				}
			}
		}
		c.block(sc, s.Body)
	case *ast.Fork:
		for _, b := range s.Branches {
			c.block(sc, b.Body)
		}
	case *ast.Layer:
		outer := map[string]*T{}
		for k, v := range c.globals {
			outer[k] = v
		}
		for _, p := range s.Params {
			outer[p.Name] = c.typeOf(p.Type)
		}
		lvars := c.learn(nil, s.Body, outer)
		for _, inner := range s.Body {
			if d, ok := inner.(*ast.Def); ok {
				vars := c.learn(d, d.Body, lvars)
				c.block(&scope{fn: d, vars: vars}, d.Body)
			} else {
				c.stmt(&scope{vars: lvars}, inner)
			}
		}
	case *ast.Struct:
		for _, f := range s.Fields {
			if f.Default == nil {
				continue
			}
			got := c.expr(&scope{vars: c.globals}, f.Default)
			if want := c.typeOf(f.Type); !assignable(want, got) {
				c.errorf(f.Default.Pos(), "field '%s' is %s, but its default is %s", f.Name, want, got)
			}
		}
	case *ast.Match:
		c.expr(sc, s.Subject)
		for _, mc := range s.Cases {
			if mc.Guard != nil {
				c.cond(sc, mc.Guard, "case guard")
			}
			c.block(sc, mc.Body)
		}
	}
}

// genElem is the type of the values a property-test generator makes.
func genElem(e ast.Expr) *T {
	call, ok := e.(*ast.Call)
	if !ok {
		return unknown
	}
	id, ok := call.Fn.(*ast.Ident)
	if !ok {
		return unknown
	}
	switch id.Name {
	case "ints":
		return tInt
	case "floats":
		return tFloat
	case "bools":
		return tBool
	case "strs":
		return tStr
	case "lists":
		if len(call.Args) > 0 {
			return listOf(genElem(call.Args[0]))
		}
		return &T{Kind: List}
	}
	return unknown
}

func (c *checker) cond(sc *scope, e ast.Expr, what string) {
	t := c.expr(sc, e)
	if known(t) && t.Kind != Bool {
		c.errorf(e.Pos(), "the %s condition must be true or false, but this is %s", what, t)
	}
}

// ---------- expressions ----------

func (c *checker) expr(sc *scope, e ast.Expr) *T {
	switch e := e.(type) {
	case *ast.IntLit:
		return tInt
	case *ast.FloatLit:
		return tFloat
	case *ast.StrLit:
		for _, p := range e.Parts {
			if p.Expr != nil {
				c.expr(sc, p.Expr)
			}
		}
		return tStr
	case *ast.BoolLit:
		return tBool
	case *ast.NilLit:
		return tNil
	case *ast.Ident:
		if t, ok := sc.vars[e.Name]; ok {
			return orUnknown(t)
		}
		if _, ok := c.defs[e.Name]; ok {
			return tFunc
		}
		return unknown
	case *ast.ListLit:
		var elem *T
		for _, it := range e.Items {
			t := c.expr(sc, it)
			if elem == nil {
				elem = t
			} else if !same(elem, t) || !known(t) {
				elem = unknown
			}
		}
		return listOf(elem)
	case *ast.MapLit:
		for _, en := range e.Entries {
			c.expr(sc, en.Key)
			c.expr(sc, en.Value)
		}
		return tMap
	case *ast.Unary:
		x := c.expr(sc, e.X)
		if e.Op == token.Not {
			if known(x) && x.Kind != Bool {
				c.errorf(e.X.Pos(), "'not' needs true or false, but this is %s", x)
			}
			return tBool
		}
		if known(x) && !numeric(x) {
			c.errorf(e.At, "can't negate %s", x)
			return unknown
		}
		return x
	case *ast.Binary:
		l, r := c.expr(sc, e.L), c.expr(sc, e.R)
		return c.binary(e, l, r)
	case *ast.Logical:
		for _, side := range []ast.Expr{e.L, e.R} {
			if t := c.expr(sc, side); known(t) && t.Kind != Bool {
				c.errorf(side.Pos(), "'%s' needs true or false on both sides, but this is %s", e.Op, t)
			}
		}
		return tBool
	case *ast.Coalesce:
		l, r := c.expr(sc, e.L), c.expr(sc, e.R)
		if known(l) && known(r) && same(l, r) {
			return l
		}
		if known(l) && known(r) && numeric(l) && numeric(r) {
			return tFloat
		}
		return unknown
	case *ast.Try:
		return c.expr(sc, e.X)
	case *ast.Capture:
		c.expr(sc, e.X)
		return unknown
	case *ast.Lambda:
		vars := c.learn(e.Def, e.Def.Body, sc.vars)
		c.block(&scope{fn: e.Def, vars: vars}, e.Def.Body)
		return tFunc
	case *ast.Index:
		x, i := c.expr(sc, e.X), c.expr(sc, e.Idx)
		switch x.Kind {
		case List:
			if known(i) && i.Kind != Int {
				c.errorf(e.Idx.Pos(), "a list index must be an int, but this is %s", i)
			}
			if x.Elem != nil {
				return x.Elem
			}
		case Str:
			if known(i) && i.Kind != Int {
				c.errorf(e.Idx.Pos(), "a str index must be an int, but this is %s", i)
			}
			return tStr
		case Int, Float, Bool, Nil, Func, Struct:
			c.errorf(e.At, "can't index %s with [...]", x)
		}
		return unknown
	case *ast.Attr:
		x := c.expr(sc, e.X)
		if ft := c.field(x, e); ft != nil {
			return ft
		}
		return unknown
	case *ast.Call:
		return c.call(sc, e)
	}
	return unknown
}

// field returns the type of a struct field, reporting a field that doesn't exist.
func (c *checker) field(x *T, e *ast.Attr) *T {
	if x.Kind != Struct {
		return nil
	}
	st := c.structs[x.Name]
	for _, f := range st.Fields {
		if f.Name == e.Name {
			return c.typeOf(f.Type)
		}
	}
	names := make([]string, len(st.Fields))
	for i, f := range st.Fields {
		names[i] = f.Name
	}
	c.errorf(e.At, "%s has no field '%s' (its fields are: %s)", x.Name, e.Name, strings.Join(names, ", "))
	return unknown
}

func (c *checker) binary(e *ast.Binary, l, r *T) *T {
	switch e.Op {
	case token.Eq, token.NotEq:
		return tBool
	case token.Lt, token.LtEq, token.Gt, token.GtEq:
		if known(l) && known(r) {
			ok := (numeric(l) && numeric(r)) || (l.Kind == r.Kind && (l.Kind == Str || l.Kind == Bool || l.Kind == List))
			if !ok {
				c.errorf(e.At, "can't compare %s with %s using '%s'", l, r, e.Op)
			}
		}
		return tBool
	case token.In:
		if known(r) {
			switch r.Kind {
			case List, Map:
			case Str:
				if known(l) && l.Kind != Str {
					c.errorf(e.At, "'in' on a str needs a str on the left, but this is %s", l)
				}
			default:
				c.errorf(e.At, "'in' needs a list, map or str on the right, but this is %s", r)
			}
		}
		return tBool
	}
	return c.arithAt(e.At, e.Op, l, r)
}

func plainOp(op token.Kind) token.Kind {
	switch op {
	case token.PlusEq:
		return token.Plus
	case token.MinusEq:
		return token.Minus
	case token.StarEq:
		return token.Star
	case token.SlashEq:
		return token.Slash
	}
	return op
}

func orUnknown(t *T) *T {
	if t == nil {
		return unknown
	}
	return t
}

func (c *checker) arithAt(at token.Pos, op token.Kind, l, r *T) *T {
	op = plainOp(op)
	l, r = orUnknown(l), orUnknown(r)
	t := c.arith(op, l, r)
	if t == nil {
		c.errorf(at, "can't use '%s' on %s and %s%s", op, l, r, hint(op, l, r))
		return unknown
	}
	return t
}

// arith is the result of an arithmetic operator, unknown when it can't be
// known, or nil when the operator can't work on these types at all.
func (c *checker) arith(op token.Kind, l, r *T) *T {
	if !known(l) || !known(r) {
		return unknown
	}
	if numeric(l) && numeric(r) {
		if l.Kind == Float || r.Kind == Float {
			return tFloat
		}
		return tInt
	}
	switch {
	case op == token.Plus && l.Kind == Str && r.Kind == Str:
		return tStr
	case op == token.Star && l.Kind == Str && r.Kind == Int:
		return tStr
	case op == token.Plus && l.Kind == List && r.Kind == List:
		return merge(l, r)
	}
	return nil
}

func hint(op token.Kind, l, r *T) string {
	if op == token.Plus && (l.Kind == Str || r.Kind == Str) {
		return `. To join text and a value, use "{value}" inside the string, or str(value)`
	}
	return ""
}

func (c *checker) call(sc *scope, e *ast.Call) *T {
	args := make([]*T, len(e.Args))
	for i, a := range e.Args {
		args[i] = c.expr(sc, a)
	}
	kw := map[string]*T{}
	for _, k := range e.Kwargs {
		kw[k.Name] = c.expr(sc, k.Value)
	}
	switch fn := e.Fn.(type) {
	case *ast.Ident:
		if _, isVar := sc.vars[fn.Name]; isVar {
			return unknown
		}
		if d, ok := c.defs[fn.Name]; ok {
			for i, p := range d.Params {
				var got *T
				var at token.Pos
				if i < len(args) {
					got, at = args[i], e.Args[i].Pos()
				} else if t, ok := kw[p.Name]; ok {
					got, at = t, kwPos(e, p.Name)
				} else {
					continue
				}
				if want := c.typeOf(p.Type); !assignable(want, got) {
					c.errorf(at, "%s() expects %s to be %s, but this is %s", d.Name, p.Name, want, got)
				}
			}
			return c.typeOf(d.Ret)
		}
		if st, ok := c.structs[fn.Name]; ok {
			for i, f := range st.Fields {
				var got *T
				var at token.Pos
				if i < len(args) {
					got, at = args[i], e.Args[i].Pos()
				} else if t, ok := kw[f.Name]; ok {
					got, at = t, kwPos(e, f.Name)
				} else {
					continue
				}
				if want := c.typeOf(f.Type); !assignable(want, got) {
					c.errorf(at, "%s's field '%s' is %s, but this is %s", st.Name, f.Name, want, got)
				}
			}
			return &T{Kind: Struct, Name: st.Name}
		}
		return builtin(fn.Name, args)
	case *ast.Attr:
		if id, ok := fn.X.(*ast.Ident); ok {
			if _, isVar := sc.vars[id.Name]; !isVar {
				if t := c.serviceCall(id.Name, fn.Name); t != nil {
					return t
				}
			}
		}
		recv := c.expr(sc, fn.X)
		return method(recv, fn.Name)
	default:
		c.expr(sc, e.Fn)
	}
	return unknown
}

func kwPos(e *ast.Call, name string) token.Pos {
	for _, k := range e.Kwargs {
		if k.Name == name {
			return k.Value.Pos()
		}
	}
	return e.At
}

func (c *checker) serviceCall(svc, op string) *T {
	if s, ok := c.svcs[svc]; ok {
		for _, m := range s.Methods {
			if m.Name == op {
				return c.typeOf(m.Ret)
			}
		}
		return unknown
	}
	if _, ok := services.All[svc]; !ok {
		return nil
	}
	switch svc + "." + op {
	case "Fs.read_text":
		return tStr
	case "Fs.exists":
		return tBool
	case "Fs.list":
		return listOf(tStr)
	case "Clock.now", "Random.int":
		return tInt
	case "Random.float":
		return tFloat
	}
	return unknown
}

func builtin(name string, args []*T) *T {
	switch name {
	case "len", "int", "parse_int":
		return tInt
	case "str", "repr", "type":
		return tStr
	case "float", "parse_float":
		return tFloat
	case "is_error":
		return tBool
	case "range":
		return listOf(tInt)
	case "print":
		return tNil
	case "abs":
		if len(args) == 1 && numeric(args[0]) {
			return args[0]
		}
	case "sorted":
		if len(args) == 1 && args[0].Kind == List {
			return args[0]
		}
	case "ints", "floats", "bools", "strs", "lists", "one_of":
		return tGen
	}
	return unknown
}

func method(recv *T, name string) *T {
	switch recv.Kind {
	case Str:
		switch name {
		case "upper", "lower", "strip", "replace", "slice":
			return tStr
		case "split", "lines":
			return listOf(tStr)
		case "contains", "starts_with", "ends_with", "is_empty":
			return tBool
		case "find":
			return tInt
		}
	case List:
		switch name {
		case "join":
			return tStr
		case "contains":
			return tBool
		case "index_of":
			return tInt
		case "pop", "remove_at":
			if recv.Elem != nil {
				return recv.Elem
			}
		case "slice", "copy", "filter":
			return recv
		case "map":
			return &T{Kind: List}
		case "push", "insert", "reverse", "sort", "each":
			return tNil
		}
	case Map:
		switch name {
		case "keys", "values", "items":
			return &T{Kind: List}
		case "contains":
			return tBool
		}
	}
	return unknown
}
