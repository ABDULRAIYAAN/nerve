package interp

import (
	"fmt"
	"math"
	"math/rand"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Gen describes how to make random inputs for a property test, and how to
// make a failing input smaller. Gens come from ints(), strs(), lists() and so on.
type Gen struct {
	Kind    string // "int", "float", "bool", "str", "list", "one_of"
	Lo, Hi  int64
	FLo     float64
	FHi     float64
	Max     int
	Elem    *Gen
	Choices []Value
}

// DefaultCases is how many inputs a property test tries.
const DefaultCases = 100

const maxShrinkSteps = 2000

func genBuiltins(def func(string, func(in *Interp, at token.Pos, args []Value) (Value, error))) {
	intArg := func(name string, at token.Pos, v Value) (int64, error) {
		n, ok := v.(int64)
		if !ok {
			return 0, rtErr(at, "%s() needs ints, got %s", name, TypeName(v))
		}
		return n, nil
	}
	def("ints", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("ints", at, args, 2); err != nil {
			return nil, err
		}
		lo, err := intArg("ints", at, args[0])
		if err != nil {
			return nil, err
		}
		hi, err := intArg("ints", at, args[1])
		if err != nil {
			return nil, err
		}
		if hi < lo {
			return nil, rtErr(at, "ints(%d, %d): the second number must not be smaller than the first", lo, hi)
		}
		return &Gen{Kind: "int", Lo: lo, Hi: hi}, nil
	})
	def("floats", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("floats", at, args, 2); err != nil {
			return nil, err
		}
		var f [2]float64
		for i, a := range args {
			switch x := a.(type) {
			case int64:
				f[i] = float64(x)
			case float64:
				f[i] = x
			default:
				return nil, rtErr(at, "floats() needs numbers, got %s", TypeName(a))
			}
		}
		if f[1] < f[0] {
			return nil, rtErr(at, "floats(): the second number must not be smaller than the first")
		}
		return &Gen{Kind: "float", FLo: f[0], FHi: f[1]}, nil
	})
	def("bools", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("bools", at, args, 0); err != nil {
			return nil, err
		}
		return &Gen{Kind: "bool"}, nil
	})
	def("strs", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("strs", at, args, 1); err != nil {
			return nil, err
		}
		n, err := intArg("strs", at, args[0])
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 10000 {
			return nil, rtErr(at, "strs() max length must be from 0 to 10000")
		}
		return &Gen{Kind: "str", Max: int(n)}, nil
	})
	def("lists", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("lists", at, args, 2); err != nil {
			return nil, err
		}
		elem, ok := args[0].(*Gen)
		if !ok {
			return nil, rtErr(at, "lists() needs a generator first, like lists(ints(0, 9), 20)")
		}
		n, err := intArg("lists", at, args[1])
		if err != nil {
			return nil, err
		}
		if n < 0 || n > 10000 {
			return nil, rtErr(at, "lists() max length must be from 0 to 10000")
		}
		return &Gen{Kind: "list", Elem: elem, Max: int(n)}, nil
	})
	def("one_of", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("one_of", at, args, 1); err != nil {
			return nil, err
		}
		l, ok := args[0].(*List)
		if !ok || len(l.Items) == 0 {
			return nil, rtErr(at, "one_of() needs a list with at least one item")
		}
		return &Gen{Kind: "one_of", Choices: append([]Value(nil), l.Items...)}, nil
	})
}

const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 _-.,!?"

// generate makes one random value. Now and then it picks an edge case on
// purpose (the smallest or largest value, zero, an empty list), because
// that is where bugs usually live.
func (g *Gen) generate(r *rand.Rand) Value {
	edge := r.Intn(8) == 0
	switch g.Kind {
	case "int":
		if edge {
			opts := []int64{g.Lo, g.Hi}
			if g.Lo <= 0 && 0 <= g.Hi {
				opts = append(opts, 0)
			}
			return opts[r.Intn(len(opts))]
		}
		span := uint64(g.Hi - g.Lo)
		if span == math.MaxUint64 {
			return int64(r.Uint64())
		}
		return g.Lo + int64(r.Uint64()%(span+1))
	case "float":
		if edge {
			return g.FLo
		}
		return g.FLo + r.Float64()*(g.FHi-g.FLo)
	case "bool":
		return r.Intn(2) == 0
	case "str":
		n := 0
		if !edge && g.Max > 0 {
			n = r.Intn(g.Max + 1)
		}
		b := make([]byte, n)
		for i := range b {
			b[i] = letters[r.Intn(len(letters))]
		}
		return string(b)
	case "list":
		n := 0
		if !edge && g.Max > 0 {
			n = r.Intn(g.Max + 1)
		}
		items := make([]Value, n)
		for i := range items {
			items[i] = g.Elem.generate(r)
		}
		return &List{Items: items}
	case "one_of":
		return g.Choices[r.Intn(len(g.Choices))]
	}
	return Nil{}
}

// shrink lists smaller versions of v, most aggressive first.
func (g *Gen) shrink(v Value) []Value {
	switch g.Kind {
	case "int":
		x := v.(int64)
		target := int64(0)
		if target < g.Lo {
			target = g.Lo
		}
		if target > g.Hi {
			target = g.Hi
		}
		if x == target {
			return nil
		}
		// Like QuickCheck: try x minus the whole gap, then half of it, a
		// quarter, and so on down to one step. This escapes spots where a
		// single halving step lands on an input that passes.
		var out []Value
		for d := x - target; d != 0; d /= 2 {
			out = append(out, x-d)
		}
		return out
	case "float":
		x := v.(float64)
		target := math.Max(g.FLo, math.Min(0, g.FHi))
		if x == target {
			return nil
		}
		out := []Value{target}
		if t := math.Trunc(x); t != x && t >= g.FLo && t <= g.FHi {
			out = append(out, t)
		}
		if h := target + (x-target)/2; h != x {
			out = append(out, h)
		}
		return out
	case "bool":
		if v.(bool) {
			return []Value{false}
		}
		return nil
	case "str":
		s := v.(string)
		if s == "" {
			return nil
		}
		out := []Value{"", s[:len(s)/2]}
		for i := 0; i < len(s) && i < 32; i++ {
			out = append(out, s[:i]+s[i+1:])
		}
		for i := 0; i < len(s) && i < 32; i++ {
			if s[i] != 'a' {
				out = append(out, s[:i]+"a"+s[i+1:])
			}
		}
		return out
	case "list":
		items := v.(*List).Items
		if len(items) == 0 {
			return nil
		}
		mk := func(xs []Value) Value { return &List{Items: xs} }
		out := []Value{mk(nil)}
		if len(items) > 1 {
			out = append(out, mk(append([]Value(nil), items[:len(items)/2]...)))
			out = append(out, mk(append([]Value(nil), items[len(items)/2:]...)))
		}
		for i := 0; i < len(items) && i < 32; i++ {
			rest := append(append([]Value(nil), items[:i]...), items[i+1:]...)
			out = append(out, mk(rest))
		}
		for i := 0; i < len(items) && i < 32; i++ {
			for _, smaller := range g.Elem.shrink(items[i]) {
				cp := append([]Value(nil), items...)
				cp[i] = smaller
				out = append(out, mk(cp))
			}
		}
		return out
	case "one_of":
		for i, c := range g.Choices {
			if Equal(c, v) {
				return append([]Value(nil), g.Choices[:i]...)
			}
		}
	}
	return nil
}

// PropertyFailure explains a failed property test: the smallest input that
// still fails, and how to replay it.
type PropertyFailure struct {
	Case     int
	Cases    int
	Seed     int64
	Input    string
	Original string
	Shrinks  int
	Turns    []Turn // the last turns of race and parallel branches, if it has any
	Err      error  // the failure when run with the smallest input
}

func (p *PropertyFailure) Error() string {
	return fmt.Sprintf("failed with %s: %v", p.Input, p.Err)
}

func describeInputs(t *ast.Test, vals []Value) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = t.Binders[i].Name + " = " + Repr(v)
	}
	return strings.Join(parts, ", ")
}

// runOnce runs a test body with the given inputs, starting from no services
// and with top-level values as the file left them. n says how branches take
// turns: in the order they are written for 1, mixed by the seed for the rest.
func (in *Interp) runOnce(t *ast.Test, vals []Value, n int) error {
	in.providers = nil
	in.depth = 0
	in.order = order{mix: n > 1, seed: in.Seed + int64(n), keep: true}
	in.start.restore()
	v, err := in.runTestBody(t, vals)
	if err == nil {
		if ev, ok := v.(*ErrorValue); ok {
			err = diag.New("test failed", ev.At, "failed with %s", ev.String())
		}
	}
	if a, ok := err.(*AssertError); ok {
		err = diag.New("assertion failed", a.At, "%s", a.Msg)
	}
	return Unhandled(err)
}

// runTestBody runs the code of a test. The value is what a `return` or
// `fail` in the test gave, or nil.
func (in *Interp) runTestBody(t *ast.Test, vals []Value) (Value, error) {
	if in.vm != nil {
		v, _, err := in.vmRun(in.vm.tests, in.vm.tests.prog.Tests[t].Body, vals)
		return v, err
	}
	env := NewEnv(in.Globals)
	for i, b := range t.Binders {
		env.Set(b.Name, vals[i])
	}
	_, v, err := in.execBlock(t.Body, env)
	return v, err
}

// evalGen works out the generator of a property test's binder i.
func (in *Interp) evalGen(t *ast.Test, i int) (Value, error) {
	if in.vm != nil {
		v, _, err := in.vmRun(in.vm.tests, in.vm.tests.prog.Tests[t].Gens[i], nil)
		return v, err
	}
	return in.eval(t.Binders[i].Gen, NewEnv(in.Globals))
}

func (in *Interp) runProperty(t *ast.Test) error {
	gens := make([]*Gen, len(t.Binders))
	for i, b := range t.Binders {
		v, err := in.evalGen(t, i)
		if err != nil {
			return err
		}
		g, ok := v.(*Gen)
		if !ok {
			return rtErr(b.Gen.Pos(), "'%s' needs a generator like ints(0, 100), strs(10) or lists(ints(0, 9), 20), got %s", b.Name, TypeName(v))
		}
		gens[i] = g
	}
	cases := in.cases()
	r := rand.New(rand.NewSource(in.Seed))
	for n := 1; n <= cases; n++ {
		vals := make([]Value, len(gens))
		for i, g := range gens {
			vals[i] = g.generate(r)
		}
		err := in.runOnce(t, vals, n)
		if err == nil {
			continue
		}
		original, turns := describeInputs(t, vals), in.order.turns
		steps := 0
		for changed := true; changed && steps < maxShrinkSteps; {
			changed = false
			for i, g := range gens {
				for _, cand := range g.shrink(vals[i]) {
					trial := append([]Value(nil), vals...)
					trial[i] = cand
					if e := in.runOnce(t, trial, n); e != nil {
						vals, err, turns, changed = trial, e, in.order.turns, true
						steps++
						break
					}
				}
			}
		}
		return &PropertyFailure{Case: n, Cases: cases, Seed: in.Seed, Input: describeInputs(t, vals), Original: original, Shrinks: steps, Turns: turns, Err: err}
	}
	return nil
}
