package interp

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/bytecode"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Value is any Nerve value. Plain values use Go types directly:
//
//	int -> int64, float -> float64, str -> string, bool -> bool, nil -> Nil{}
type Value any

// Nil is Nerve's nil.
type Nil struct{}

// List is a growable list. Lists are shared by reference, like in Python.
type List struct {
	Items []Value
}

// Map keeps keys in the order they were first inserted.
type Map struct {
	keys  []Value
	index map[Value]int
	vals  []Value
}

func NewMap() *Map { return &Map{index: map[Value]int{}} }

func (m *Map) Len() int { return len(m.keys) }

func (m *Map) Get(k Value) (Value, bool) {
	i, ok := m.index[k]
	if !ok {
		return nil, false
	}
	return m.vals[i], true
}

func (m *Map) Set(k, v Value) {
	if i, ok := m.index[k]; ok {
		m.vals[i] = v
		return
	}
	m.index[k] = len(m.keys)
	m.keys = append(m.keys, k)
	m.vals = append(m.vals, v)
}

func (m *Map) Delete(k Value) bool {
	i, ok := m.index[k]
	if !ok {
		return false
	}
	delete(m.index, k)
	m.keys = append(m.keys[:i], m.keys[i+1:]...)
	m.vals = append(m.vals[:i], m.vals[i+1:]...)
	for j := i; j < len(m.keys); j++ {
		m.index[m.keys[j]] = j
	}
	return true
}

func (m *Map) copy() *Map {
	index := make(map[Value]int, len(m.index))
	for k, i := range m.index {
		index[k] = i
	}
	return &Map{keys: m.Keys(), index: index, vals: m.Values()}
}

func (m *Map) Keys() []Value { return append([]Value(nil), m.keys...) }

func (m *Map) Values() []Value { return append([]Value(nil), m.vals...) }

// Function is a user-defined function with the scope it was defined in.
type Function struct {
	Def *ast.Def
	Env *Env

	// For the VM: the compiled code, the file it belongs to, and the
	// variables of the functions around it that it uses.
	code *bytecode.Fn
	unit *unit
	free []*Cell
}

// Builtin is a function written in Go.
type Builtin struct {
	Name string
	Fn   func(in *Interp, at token.Pos, args []Value) (Value, error)
}

// ErrorValue is a Nerve error, made by `fail Name("message")` or a failing
// built-in. It travels as a value until `?` passes it up or `??` replaces it.
type ErrorValue struct {
	Name string
	Msg  string
	At   token.Pos
}

func (e *ErrorValue) String() string {
	if e.Msg == "" {
		return e.Name
	}
	return e.Name + ": " + e.Msg
}

// ServiceRef is the value of a service name like Fs, used as Fs.read_text(...).
type ServiceRef struct {
	Name string
}

// LayerRef is the value of a layer name like MemFs or FixedClock, used in provide.
type LayerRef struct {
	Name string
}

// LayerCall is a layer with arguments, like FixedClock(1000).
type LayerCall struct {
	Name string
	Args []Value
}

// BoundMethod is a method looked up on a value, like xs.push.
type BoundMethod struct {
	Recv Value
	Name string
	Fn   func(in *Interp, at token.Pos, args []Value) (Value, error)
}

// TypeName is the name Nerve uses for the type of a value.
func TypeName(v Value) string {
	switch x := v.(type) {
	case int64:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case bool:
		return "bool"
	case Nil, nil:
		return "nil"
	case *List:
		return "list"
	case *Map:
		return "map"
	case *Function, *Builtin, *BoundMethod:
		return "function"
	case *ErrorValue:
		return "error"
	case *ServiceRef:
		return "service"
	case *LayerRef, *LayerCall:
		return "layer"
	case *Gen:
		return "generator"
	case *LayerInstance:
		return "layer"
	case *StructVal:
		return x.Type.Decl.Name
	case *StructType:
		return "struct"
	case *Module:
		return "module"
	}
	return fmt.Sprintf("%T", v)
}

// aType is TypeName with its article, for messages: "an int", "a str", "nil".
func aType(v Value) string {
	name := TypeName(v)
	switch {
	case name == "nil":
		return name
	case strings.ContainsAny(name[:1], "aeiouAEIO"):
		return "an " + name
	}
	return "a " + name
}

// Show turns a value into text for print and string interpolation.
func Show(v Value) string { return show(v, false, nil) }

// Repr is like Show but puts quotes around strings.
func Repr(v Value) string { return show(v, true, nil) }

// inside is a list, map or struct being shown, and the one around it.
type inside struct {
	v     Value
	outer *inside
	depth int
}

func (in *inside) enter(v Value) *inside {
	if in == nil {
		return &inside{v: v, depth: 1}
	}
	return &inside{v: v, outer: in, depth: in.depth + 1}
}

func (in *inside) has(v Value) bool {
	for ; in != nil; in = in.outer {
		if in.v == v {
			return true
		}
	}
	return false
}

// show writes a value that is inside other ones. A list can contain itself,
// so a value that is already being shown becomes "...".
func show(v Value, quote bool, outer *inside) string {
	if outer != nil && outer.depth > 20 {
		return "..."
	}
	switch x := v.(type) {
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		if math.IsInf(x, 1) {
			return "inf"
		}
		if math.IsInf(x, -1) {
			return "-inf"
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatFloat(x, 'f', 1, 64)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		if quote {
			return strconv.Quote(x)
		}
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case Nil, nil:
		return "nil"
	case *List:
		if outer.has(x) {
			return "[...]"
		}
		in, parts := outer.enter(x), make([]string, len(x.Items))
		for i, it := range x.Items {
			parts[i] = show(it, true, in)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *Map:
		if outer.has(x) {
			return "{...}"
		}
		in, parts := outer.enter(x), make([]string, len(x.keys))
		for i, k := range x.keys {
			parts[i] = show(k, true, in) + ": " + show(x.vals[i], true, in)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case *Function:
		return "<function " + x.Def.Name + ">"
	case *Builtin:
		return "<builtin " + x.Name + ">"
	case *BoundMethod:
		return "<method " + x.Name + ">"
	case *ErrorValue:
		return "<error " + x.String() + ">"
	case *ServiceRef:
		return "<service " + x.Name + ">"
	case *LayerRef:
		return "<layer " + x.Name + ">"
	case *LayerCall:
		return "<layer " + x.Name + ">"
	case *Gen:
		return "<generator " + x.Kind + ">"
	case *LayerInstance:
		return "<layer " + x.layer.decl.Name + ">"
	case *Module:
		return "<module " + x.Name + ">"
	case *StructType:
		return "<struct " + x.Decl.Name + ">"
	case *StructVal:
		if outer.has(x) {
			return x.Type.Decl.Name + "(...)"
		}
		in, parts := outer.enter(x), make([]string, len(x.Vals))
		for i, f := range x.Type.Decl.Fields {
			parts[i] = f.Name + "=" + show(x.Vals[i], true, in)
		}
		return x.Type.Decl.Name + "(" + strings.Join(parts, ", ") + ")"
	}
	return fmt.Sprintf("%v", v)
}

// Equal compares two values deeply. Ints and floats compare by value.
func Equal(a, b Value) bool {
	switch a.(type) {
	case *List, *Map, *StructVal:
		return equalDeep(a, b)
	}
	return equalOutside(a, b, nil)
}

func equalDeep(a, b Value) bool {
	// Pairs of lists, maps and structs wait in a list instead of using a call
	// for each level, so very deep values can't use up Go's stack.
	var todo []pair
	if !equalOutside(a, b, &todo) {
		return false
	}
	var seen map[pair]bool
	for n := 0; len(todo) > 0; n++ {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		// A list can contain itself, and then the same pair comes back for
		// ever. Most values are small, so only start looking after a while.
		if n > 1000 {
			if seen == nil {
				seen = map[pair]bool{}
			}
			if seen[p] {
				continue
			}
			seen[p] = true
		}
		if !equalItems(p, &todo) {
			return false
		}
	}
	return true
}

type pair struct{ a, b Value }

// equalOutside compares plain values completely, and lists, maps and structs
// only by type and size. Their items are left for later in todo.
func equalOutside(a, b Value, todo *[]pair) bool {
	switch x := a.(type) {
	case int64:
		switch y := b.(type) {
		case int64:
			return x == y
		case float64:
			return float64(x) == y
		}
		return false
	case float64:
		switch y := b.(type) {
		case int64:
			return x == float64(y)
		case float64:
			return x == y
		}
		return false
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case Nil, nil:
		switch b.(type) {
		case Nil, nil:
			return true
		}
		return false
	case *List:
		if y, ok := b.(*List); !ok || len(x.Items) != len(y.Items) {
			return false
		}
	case *Map:
		if y, ok := b.(*Map); !ok || x.Len() != y.Len() {
			return false
		}
	case *StructVal:
		if y, ok := b.(*StructVal); !ok || x.Type != y.Type {
			return false
		}
	case *ErrorValue:
		y, ok := b.(*ErrorValue)
		return ok && x.Name == y.Name && x.Msg == y.Msg
	default:
		return a == b
	}
	*todo = append(*todo, pair{a, b})
	return true
}

// equalItems compares what is in two lists, maps or structs of the same type
// and size.
func equalItems(p pair, todo *[]pair) bool {
	switch x := p.a.(type) {
	case *List:
		y := p.b.(*List)
		for i := range x.Items {
			if !equalOutside(x.Items[i], y.Items[i], todo) {
				return false
			}
		}
	case *Map:
		y := p.b.(*Map)
		for i, k := range x.keys {
			v, ok := y.Get(k)
			if !ok || !equalOutside(x.vals[i], v, todo) {
				return false
			}
		}
	case *StructVal:
		y := p.b.(*StructVal)
		for i := range x.Vals {
			if !equalOutside(x.Vals[i], y.Vals[i], todo) {
				return false
			}
		}
	}
	return true
}

// hashable reports whether v can be a map key.
func hashable(v Value) bool {
	switch v.(type) {
	case int64, float64, string, bool, Nil:
		return true
	}
	return false
}

// normKey makes 1 and 1.0 the same map key.
func normKey(v Value) Value {
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return int64(f)
	}
	if v == nil {
		return Nil{}
	}
	return v
}

// compare orders two values of the same kind; ok is false when they can't be ordered.
func compare(a, b Value) (int, bool) { return compareAt(a, b, 0) }

// maxCompare is how deep lists in lists can be ordered. A list that contains
// itself has no end.
const maxCompare = 10_000

func compareAt(a, b Value, depth int) (int, bool) {
	if depth > maxCompare {
		return 0, false
	}
	switch x := a.(type) {
	case int64:
		switch y := b.(type) {
		case int64:
			return cmp3(x < y, x > y), true
		case float64:
			return cmp3(float64(x) < y, float64(x) > y), true
		}
	case float64:
		switch y := b.(type) {
		case int64:
			return cmp3(x < float64(y), x > float64(y)), true
		case float64:
			return cmp3(x < y, x > y), true
		}
	case string:
		if y, ok := b.(string); ok {
			return strings.Compare(x, y), true
		}
	case bool:
		if y, ok := b.(bool); ok {
			return cmp3(!x && y, x && !y), true
		}
	case *List:
		if y, ok := b.(*List); ok {
			for i := 0; i < len(x.Items) && i < len(y.Items); i++ {
				c, ok := compareAt(x.Items[i], y.Items[i], depth+1)
				if !ok {
					return 0, false
				}
				if c != 0 {
					return c, true
				}
			}
			return cmp3(len(x.Items) < len(y.Items), len(x.Items) > len(y.Items)), true
		}
	}
	return 0, false
}

func cmp3(less, greater bool) int {
	if less {
		return -1
	}
	if greater {
		return 1
	}
	return 0
}

func sortValues(items []Value) bool {
	ok := true
	sort.SliceStable(items, func(i, j int) bool {
		c, good := compare(items[i], items[j])
		if !good {
			ok = false
		}
		return c < 0
	})
	return ok
}
