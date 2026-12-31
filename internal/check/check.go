// Package check finds mistakes before a Nerve program runs.
//
// It checks three things:
//
//  1. needs: a function that touches a service (Fs, Clock, Random, Env), or
//     calls a function that does, must say so with `needs` in its signature.
//     Tests must `provide` a layer for every service they touch.
//  2. fails: a call that can fail must be handled with `?` (pass the error up)
//     or `??` (use a fallback), and `?` and `fail` may only pass up errors the
//     function lists with `fails`.
//  3. names: every name must be defined somewhere, and break, continue and
//     return must be in the right place.
package check

import (
	"sort"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Builtins are names the interpreter defines (kept in sync by a test).
var Builtins = []string{
	"print", "len", "str", "repr", "type", "int", "float", "parse_int", "parse_float",
	"range", "abs", "min", "max", "sum", "sorted", "is_error",
	"ints", "floats", "bools", "strs", "lists", "one_of",
}

type checker struct {
	defs   map[string]*ast.Def
	names  map[string]bool
	svcs   map[string]*svcInfo   // built-in and user services
	layers map[string]*layerInfo // built-in and user layers
	errs   []*diag.Error
}

type svcInfo struct {
	methods map[string]methodInfo
	layers  []string
	user    *ast.Service
}

type methodInfo struct {
	arity int // -1 means any number
	fails []string
}

type layerInfo struct {
	service string
	arity   int
	needs   []string
	user    *ast.Layer
}

// scope is what the code being checked is allowed to do.
type scope struct {
	fn       *ast.Def        // nil at the top level or in a test
	inTest   bool            // inside a test block
	allowed  map[string]bool // services this code may touch
	inLoop   bool
	topLevel bool
}

// Check returns every problem found in prog, in source order.
func Check(prog *ast.Program) []*diag.Error {
	c := &checker{defs: map[string]*ast.Def{}, names: map[string]bool{}, svcs: map[string]*svcInfo{}, layers: map[string]*layerInfo{}}
	for _, b := range Builtins {
		c.names[b] = true
	}
	for n, svc := range services.All {
		info := &svcInfo{methods: map[string]methodInfo{}, layers: svc.Layers}
		for mn, m := range svc.Methods {
			info.methods[mn] = methodInfo{arity: m.Arity, fails: m.Fails}
		}
		c.svcs[n] = info
		c.names[n] = true
	}
	for n, l := range services.Layers {
		c.layers[n] = &layerInfo{service: l.Service, arity: l.Arity}
		c.names[n] = true
	}
	c.collect(prog.Stmts)
	c.collectServices(prog.Stmts)

	// The top level of a program may use every built-in service; `nerve run`
	// provides the real ones. User services must be provided explicitly.
	all := map[string]bool{}
	for n := range services.All {
		all[n] = true
	}
	c.stmts(prog.Stmts, &scope{allowed: all, topLevel: true})

	sort.SliceStable(c.errs, func(i, j int) bool {
		a, b := c.errs[i].Pos, c.errs[j].Pos
		return a.Line < b.Line || (a.Line == b.Line && a.Col < b.Col)
	})
	return c.errs
}

func (c *checker) errorf(at token.Pos, format string, args ...any) {
	c.errs = append(c.errs, diag.New("check error", at, format, args...))
}

// collectServices registers the file's own services and layers.
func (c *checker) collectServices(stmts []ast.Stmt) {
	for _, s := range stmts {
		if sv, ok := s.(*ast.Service); ok {
			if _, builtin := services.All[sv.Name]; builtin {
				c.errorf(sv.At, "%s is a built-in service; pick another name", sv.Name)
				continue
			}
			if _, dup := c.svcs[sv.Name]; dup {
				c.errorf(sv.At, "service %s is declared twice", sv.Name)
				continue
			}
			info := &svcInfo{methods: map[string]methodInfo{}, user: sv}
			for _, m := range sv.Methods {
				info.methods[m.Name] = methodInfo{arity: len(m.Params), fails: m.Fails}
			}
			c.svcs[sv.Name] = info
			c.names[sv.Name] = true
		}
	}
	for _, s := range stmts {
		if l, ok := s.(*ast.Layer); ok {
			if _, builtin := services.Layers[l.Name]; builtin {
				c.errorf(l.At, "%s is a built-in layer; pick another name", l.Name)
				continue
			}
			if _, dup := c.layers[l.Name]; dup {
				c.errorf(l.At, "layer %s is declared twice", l.Name)
				continue
			}
			c.layers[l.Name] = &layerInfo{service: l.Service, arity: len(l.Params), needs: l.Needs, user: l}
			c.names[l.Name] = true
			if info, ok := c.svcs[l.Service]; ok {
				info.layers = append(info.layers, l.Name)
			}
		}
	}
}

// collect finds every function and every name that is ever assigned.
func (c *checker) collect(stmts []ast.Stmt) {
	for _, s := range stmts {
		switch s := s.(type) {
		case *ast.Def:
			c.defs[s.Name] = s
			c.names[s.Name] = true
			for _, p := range s.Params {
				c.names[p.Name] = true
			}
			c.collect(s.Body)
		case *ast.Assign:
			if id, ok := s.Target.(*ast.Ident); ok {
				c.names[id.Name] = true
			}
		case *ast.For:
			c.names[s.Var] = true
			c.collect(s.Body)
		case *ast.If:
			c.collect(s.Then)
			for _, e := range s.Elifs {
				c.collect(e.Body)
			}
			c.collect(s.Else)
		case *ast.While:
			c.collect(s.Body)
		case *ast.Test:
			for _, b := range s.Binders {
				c.names[b.Name] = true
			}
			c.collect(s.Body)
		case *ast.Provide:
			for _, n := range s.Names {
				if n != "" {
					c.names[n] = true
				}
			}
			c.collect(s.Body)
		case *ast.Layer:
			for _, p := range s.Params {
				c.names[p.Name] = true
			}
			for _, inner := range s.Body {
				switch x := inner.(type) {
				case *ast.Def:
					c.names[x.Name] = true
					for _, p := range x.Params {
						c.names[p.Name] = true
					}
					c.collect(x.Body)
				case *ast.Assign:
					if id, ok := x.Target.(*ast.Ident); ok {
						c.names[id.Name] = true
					}
				}
			}
		case *ast.Service:
			for _, m := range s.Methods {
				for _, p := range m.Params {
					c.names[p.Name] = true
				}
			}
		}
	}
}

func (c *checker) stmts(stmts []ast.Stmt, sc *scope) {
	for _, s := range stmts {
		c.stmt(s, sc)
	}
}

func (c *checker) stmt(s ast.Stmt, sc *scope) {
	switch s := s.(type) {
	case *ast.ExprStmt:
		c.expr(s.X, sc, false)
	case *ast.Assign:
		c.expr(s.Target, sc, false)
		c.expr(s.Value, sc, false)
	case *ast.If:
		c.expr(s.Cond, sc, false)
		c.stmts(s.Then, sc)
		for _, e := range s.Elifs {
			c.expr(e.Cond, sc, false)
			c.stmts(e.Body, sc)
		}
		c.stmts(s.Else, sc)
	case *ast.While:
		c.expr(s.Cond, sc, false)
		inner := *sc
		inner.inLoop = true
		c.stmts(s.Body, &inner)
	case *ast.For:
		c.expr(s.Iter, sc, false)
		inner := *sc
		inner.inLoop = true
		c.stmts(s.Body, &inner)
	case *ast.Return:
		if sc.fn == nil {
			c.errorf(s.At, "'return' is only allowed inside a function")
		}
		if s.Value != nil {
			c.expr(s.Value, sc, true)
		}
	case *ast.Break:
		if !sc.inLoop {
			c.errorf(s.At, "'break' is only allowed inside a loop")
		}
	case *ast.Continue:
		if !sc.inLoop {
			c.errorf(s.At, "'continue' is only allowed inside a loop")
		}
	case *ast.Assert:
		c.expr(s.Cond, sc, false)
		if s.Msg != nil {
			c.expr(s.Msg, sc, false)
		}
	case *ast.Fail:
		if s.Msg != nil {
			c.expr(s.Msg, sc, false)
		}
		if sc.fn != nil && !contains(sc.fn.Fails, s.Name) {
			c.errorf(s.At, "%s() fails with %s here, but its signature doesn't list it. Add `fails %s` after the parameters",
				sc.fn.Name, s.Name, s.Name)
		}
	case *ast.Def:
		c.def(s, sc)
	case *ast.Test:
		if !sc.topLevel {
			c.errorf(s.At, "tests must be at the top level of a file, not inside other code")
		}
		ts := &scope{inTest: true, allowed: map[string]bool{}}
		for _, b := range s.Binders {
			c.expr(b.Gen, ts, false)
		}
		c.stmts(s.Body, ts)
	case *ast.Provide:
		inner := *sc
		inner.allowed = copySet(sc.allowed)
		type needCheck struct {
			at    token.Pos
			layer string
			needs []string
		}
		var checks []needCheck
		for _, l := range s.Layers {
			name := layerName(l)
			info, ok := c.layers[name]
			if !ok {
				c.errorf(l.Pos(), "'%s' isn't a layer. Layers are: %s", name, strings.Join(sortedKeys(c.layers), ", "))
				continue
			}
			if len(info.needs) > 0 {
				checks = append(checks, needCheck{l.Pos(), name, info.needs})
			}
			if i := indexOf(s.Layers, l); i < len(s.Names) && s.Names[i] != "" && info.user == nil {
				c.errorf(l.Pos(), "only your own layers can be named with `as`; %s is built in and has nothing to look at", name)
			}
			if call, ok := l.(*ast.Call); ok {
				for _, a := range call.Args {
					c.expr(a, sc, false)
				}
				if len(call.Args) != info.arity {
					c.errorf(l.Pos(), "%s takes %d argument%s", name, info.arity, plural(info.arity))
				}
			} else if info.arity > 0 {
				c.errorf(l.Pos(), "%s needs %d argument%s, like %s", name, info.arity, plural(info.arity), layerExample(name))
			}
			inner.allowed[info.service] = true
		}
		// A layer's own needs must be met by the code around the provide,
		// or by another layer in the same provide.
		for _, ch := range checks {
			for _, n := range ch.needs {
				if !inner.allowed[n] {
					c.errorf(ch.at, "%s needs %s, but nothing provides %s here. Add a layer for it to this provide, like `provide %s, %s:`",
						ch.layer, n, n, c.exampleLayer(n), ch.layer)
				}
			}
		}
		c.stmts(s.Body, &inner)
	case *ast.Service:
		if !sc.topLevel {
			c.errorf(s.At, "services must be declared at the top level of a file")
		}
	case *ast.Layer:
		if !sc.topLevel {
			c.errorf(s.At, "layers must be declared at the top level of a file")
		}
		c.layer(s)
	case *ast.Pass:
	}
}

func (c *checker) layer(l *ast.Layer) {
	svc, ok := c.svcs[l.Service]
	if !ok {
		c.errorf(l.At, "layer %s is for '%s', but there's no service with that name. Declare it with `service %s:`", l.Name, l.Service, l.Service)
		return
	}
	if svc.user == nil {
		c.errorf(l.At, "%s is a built-in service; you can only write layers for your own services (use %s)", l.Service, strings.Join(svc.layers, " or "))
		return
	}
	allowed := map[string]bool{}
	for _, n := range l.Needs {
		if _, ok := c.svcs[n]; !ok {
			c.errorf(l.At, "layer %s needs '%s', which isn't a service", l.Name, n)
			continue
		}
		if n == l.Service {
			c.errorf(l.At, "layer %s can't need the service it implements", l.Name)
			continue
		}
		allowed[n] = true
	}
	impl := map[string]*ast.Def{}
	for _, st := range l.Body {
		switch x := st.(type) {
		case *ast.Def:
			impl[x.Name] = x
			if len(x.Needs) > 0 {
				c.errorf(x.At, "a layer's methods share the layer's needs; put `needs %s` on the layer line instead", strings.Join(x.Needs, ", "))
			}
			c.stmts(x.Body, &scope{fn: x, allowed: allowed})
		case *ast.Assign, *ast.ExprStmt, *ast.Pass:
			c.stmt(st, &scope{allowed: allowed})
		default:
			c.errorf(st.Pos(), "a layer body holds only variables and `def` methods")
		}
	}
	for _, m := range svc.user.Methods {
		d, ok := impl[m.Name]
		if !ok {
			c.errorf(l.At, "layer %s doesn't implement %s.%s. Add `def %s(...)` to it", l.Name, l.Service, m.Name, m.Name)
			continue
		}
		if len(d.Params) != len(m.Params) {
			c.errorf(d.At, "%s.%s takes %d parameter%s in the service, but %d here", l.Service, m.Name, len(m.Params), plural(len(m.Params)), len(d.Params))
		}
		for _, f := range d.Fails {
			if !contains(m.Fails, f) {
				c.errorf(d.At, "%s can fail with %s here, but %s.%s doesn't list it. Add `fails %s` to the service's %s", d.Name, f, l.Service, m.Name, f, m.Name)
			}
		}
	}
}

// exampleLayer suggests a layer that provides svc.
func (c *checker) exampleLayer(svc string) string {
	info, ok := c.svcs[svc]
	if !ok || len(info.layers) == 0 {
		return "<a layer for " + svc + ">"
	}
	if info.user == nil {
		return layerExample(info.layers[len(info.layers)-1])
	}
	return info.layers[0]
}

func (c *checker) def(d *ast.Def, outer *scope) {
	allowed := map[string]bool{}
	for _, n := range d.Needs {
		if _, ok := c.svcs[n]; !ok {
			c.errorf(d.At, "%s() needs '%s', which isn't a service. Services are: %s", d.Name, n, strings.Join(sortedKeys(c.svcs), ", "))
			continue
		}
		allowed[n] = true
	}
	c.stmts(d.Body, &scope{fn: d, allowed: allowed})
}

// expr checks an expression. returned is true when the value is being
// returned from the function, which passes any error up like `?` does.
func (c *checker) expr(e ast.Expr, sc *scope, returned bool) {
	switch e := e.(type) {
	case *ast.Ident:
		c.ident(e, sc)
	case *ast.StrLit:
		for _, p := range e.Parts {
			if p.Expr != nil {
				c.expr(p.Expr, sc, false)
			}
		}
	case *ast.ListLit:
		for _, it := range e.Items {
			c.expr(it, sc, false)
		}
	case *ast.MapLit:
		for _, en := range e.Entries {
			c.expr(en.Key, sc, false)
			c.expr(en.Value, sc, false)
		}
	case *ast.Unary:
		c.expr(e.X, sc, false)
	case *ast.Binary:
		c.expr(e.L, sc, false)
		c.expr(e.R, sc, false)
	case *ast.Logical:
		c.expr(e.L, sc, false)
		c.expr(e.R, sc, false)
	case *ast.Coalesce:
		c.handled(e.L, sc, "??")
		c.expr(e.R, sc, false)
	case *ast.Try:
		c.handled(e.X, sc, "?")
	case *ast.Capture:
		c.handled(e.X, sc, "try")
	case *ast.Lambda:
		// A lambda may use the services of the code it is written in, but it
		// can't pass errors up with ?, because it has no `fails` list.
		for _, p := range e.Def.Params {
			c.names[p.Name] = true
		}
		inner := &scope{fn: e.Def, allowed: sc.allowed, inTest: sc.inTest}
		c.stmts(e.Def.Body, inner)
	case *ast.Index:
		c.expr(e.X, sc, false)
		c.expr(e.Idx, sc, false)
	case *ast.Attr:
		c.expr(e.X, sc, false)
		if id, ok := e.X.(*ast.Ident); ok {
			if svc, ok := c.svcs[id.Name]; ok {
				if _, ok := svc.methods[e.Name]; !ok {
					c.errorf(e.At, "%s has no operation '%s'. It has: %s", id.Name, e.Name, strings.Join(sortedKeys(svc.methods), ", "))
				}
			}
		}
	case *ast.Call:
		if returned {
			c.call(e, sc, "return")
			c.passUp(e, sc, "return")
		} else {
			c.call(e, sc, "")
		}
	}
}

// handled checks x where its error is dealt with by "?" or "??".
func (c *checker) handled(x ast.Expr, sc *scope, how string) {
	call, ok := x.(*ast.Call)
	if !ok {
		c.expr(x, sc, false)
		return
	}
	c.call(call, sc, how)
	if how == "?" {
		c.passUp(call, sc, "?")
	}
}

// passUp checks that the errors a call can fail with are listed by the
// function that passes them up (with ? or return).
func (c *checker) passUp(call *ast.Call, sc *scope, how string) {
	fails := c.callFails(call)
	if len(fails) == 0 || sc.fn == nil {
		return // top-level code and tests may pass anything up: it just stops them
	}
	var missing []string
	for _, f := range fails {
		if !contains(sc.fn.Fails, f) {
			missing = append(missing, f)
		}
	}
	if len(missing) > 0 && sc.fn.Name == "lambda" {
		c.errorf(call.At, "a lambda can't pass %s up because it has no `fails` list. Use ?? inside the lambda, or write a def with `fails %s`",
			strings.Join(missing, ", "), strings.Join(missing, ", "))
		return
	}
	if len(missing) > 0 {
		what := "the ?"
		if how == "return" {
			what = "returning this call"
		}
		c.errorf(call.At, "%s passes %s up, so %s() must list %s. Add `fails %s` after the parameters (or use ?? to handle it here)",
			what, strings.Join(missing, ", "), sc.fn.Name, them(missing), strings.Join(missing, ", "))
	}
}

func (c *checker) call(e *ast.Call, sc *scope, how string) {
	c.expr(e.Fn, sc, false)
	checksError := false
	if id, ok := e.Fn.(*ast.Ident); ok && id.Name == "is_error" {
		checksError = true
	}
	for _, a := range e.Args {
		if inner, ok := a.(*ast.Call); ok && checksError {
			c.call(inner, sc, "is_error")
			continue
		}
		c.expr(a, sc, false)
	}
	if how != "" {
		return
	}
	fails := c.callFails(e)
	if len(fails) > 0 {
		c.errorf(e.At, "%s can fail with %s. Handle it: add ? to pass the error up, ?? to use a fallback, or try to look at the error",
			c.callName(e), strings.Join(fails, ", "))
	}
}

// callFails lists the errors a call can fail with, if Nerve can tell.
func (c *checker) callFails(e *ast.Call) []string {
	switch fn := e.Fn.(type) {
	case *ast.Ident:
		if d, ok := c.defs[fn.Name]; ok {
			return d.Fails
		}
		return services.BuiltinFails[fn.Name]
	case *ast.Attr:
		if id, ok := fn.X.(*ast.Ident); ok {
			if svc, ok := c.svcs[id.Name]; ok {
				return svc.methods[fn.Name].fails
			}
		}
	}
	return nil
}

func (c *checker) callName(e *ast.Call) string {
	switch fn := e.Fn.(type) {
	case *ast.Ident:
		return fn.Name + "()"
	case *ast.Attr:
		if id, ok := fn.X.(*ast.Ident); ok {
			return id.Name + "." + fn.Name + "()"
		}
		return fn.Name + "()"
	}
	return "this call"
}

// ident checks that a name exists, and that services and functions which use
// services are only touched where they are allowed.
func (c *checker) ident(e *ast.Ident, sc *scope) {
	if !c.names[e.Name] {
		msg := "'" + e.Name + "' is not defined"
		if s := c.suggest(e.Name); s != "" {
			msg += ". Did you mean '" + s + "'?"
		}
		c.errorf(e.At, "%s", msg)
		return
	}
	if _, ok := c.svcs[e.Name]; ok {
		c.requireService(e.Name, e.At, sc, e.Name)
		return
	}
	if d, ok := c.defs[e.Name]; ok && d != sc.fn {
		for _, n := range d.Needs {
			c.requireService(n, e.At, sc, e.Name+"()")
		}
	}
}

func (c *checker) requireService(svc string, at token.Pos, sc *scope, via string) {
	if sc.allowed[svc] {
		return
	}
	info := c.svcs[svc]
	example := c.exampleLayer(svc)
	switch {
	case sc.inTest:
		if via == svc {
			c.errorf(at, "this test uses %s, but no layer for it is provided. Wrap the code in `provide %s:` (layers for %s: %s)",
				svc, example, svc, strings.Join(info.layers, ", "))
		} else {
			c.errorf(at, "%s needs %s, but this test doesn't provide it. Wrap the code in `provide %s:`",
				via, svc, example)
		}
	case sc.fn == nil && info.user != nil:
		c.errorf(at, "%s isn't provided here. Wrap the code in `provide %s:`", svc, example)
	case sc.fn != nil:
		if via == svc {
			c.errorf(at, "%s() uses %s, but its signature doesn't say so. Add `needs %s` after the parameters",
				sc.fn.Name, svc, svc)
		} else {
			c.errorf(at, "%s() calls %s, which needs %s, so %s() must say so too. Add `needs %s` after the parameters",
				sc.fn.Name, via, svc, sc.fn.Name, svc)
		}
	}
}

func layerExample(name string) string {
	switch name {
	case "FixedClock":
		return "FixedClock(0)"
	case "SeededRandom":
		return "SeededRandom(1)"
	case "FakeEnv":
		return "FakeEnv({})"
	}
	return name
}

func layerName(l ast.Expr) string {
	switch x := l.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.Call:
		if id, ok := x.Fn.(*ast.Ident); ok {
			return id.Name
		}
	}
	return "?"
}

// suggest finds a defined name close to a misspelled one.
func (c *checker) suggest(name string) string {
	best, bestD := "", 3
	for n := range c.names {
		d := distance(strings.ToLower(n), strings.ToLower(name))
		if d < bestD || (d == bestD && best != "" && n < best) {
			best, bestD = n, d
		}
	}
	if bestD > len(name)/2 {
		return ""
	}
	return best
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func indexOf(list []ast.Expr, e ast.Expr) int {
	for i, x := range list {
		if x == e {
			return i
		}
	}
	return len(list)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func copySet(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func them(list []string) string {
	if len(list) == 1 {
		return "it"
	}
	return "them"
}
