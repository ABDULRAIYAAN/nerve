package interp

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

func sortStrings(s []string) { sort.Strings(s) }

func want(name string, at token.Pos, args []Value, n int) error {
	if len(args) != n {
		return rtErr(at, "%s() takes %d argument%s but got %d", name, n, plural(n), len(args))
	}
	return nil
}

func builtins() map[string]*Builtin {
	b := map[string]*Builtin{}
	def := func(name string, fn func(in *Interp, at token.Pos, args []Value) (Value, error)) {
		b[name] = &Builtin{Name: name, Fn: fn}
	}

	def("print", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		parts := make([]string, len(args))
		for i, a := range args {
			if err := checkNotError(a, at); err != nil {
				return nil, err
			}
			parts[i] = Show(a)
			if err := in.room(at, len(parts[i])); err != nil {
				return nil, err
			}
		}
		fmt.Fprintln(in.Out, strings.Join(parts, " "))
		return Nil{}, nil
	})

	def("len", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("len", at, args, 1); err != nil {
			return nil, err
		}
		switch x := args[0].(type) {
		case string:
			return int64(len([]rune(x))), nil
		case *List:
			return int64(len(x.Items)), nil
		case *Map:
			return int64(x.Len()), nil
		}
		return nil, rtErr(at, "len() needs a str, list or map, got %s", TypeName(args[0]))
	})

	def("str", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("str", at, args, 1); err != nil {
			return nil, err
		}
		return Show(args[0]), nil
	})

	def("repr", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("repr", at, args, 1); err != nil {
			return nil, err
		}
		return Repr(args[0]), nil
	})

	def("type", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("type", at, args, 1); err != nil {
			return nil, err
		}
		return TypeName(args[0]), nil
	})

	def("int", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("int", at, args, 1); err != nil {
			return nil, err
		}
		switch x := args[0].(type) {
		case int64:
			return x, nil
		case float64:
			// 1<<63 is the first float above the largest int.
			if math.IsNaN(x) || x >= 1<<63 || x < math.MinInt64 {
				return nil, rtErr(at, "can't turn %s into an int", Show(x))
			}
			return int64(x), nil
		case bool:
			if x {
				return int64(1), nil
			}
			return int64(0), nil
		case string:
			return nil, rtErr(at, "int() doesn't read text; use parse_int(%s) ?? fallback", Repr(x))
		}
		return nil, rtErr(at, "can't turn %s into an int", aType(args[0]))
	})

	def("float", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("float", at, args, 1); err != nil {
			return nil, err
		}
		switch x := args[0].(type) {
		case int64:
			return float64(x), nil
		case float64:
			return x, nil
		case string:
			return nil, rtErr(at, "float() doesn't read text; use parse_float(%s) ?? fallback", Repr(x))
		}
		return nil, rtErr(at, "can't turn %s into a float", aType(args[0]))
	})

	def("parse_int", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("parse_int", at, args, 1); err != nil {
			return nil, err
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, rtErr(at, "parse_int() needs a str, got %s", TypeName(args[0]))
		}
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return &ErrorValue{Name: "Malformed", Msg: fmt.Sprintf("%q is not a whole number", s), At: at}, nil
		}
		return n, nil
	})

	def("parse_float", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("parse_float", at, args, 1); err != nil {
			return nil, err
		}
		s, ok := args[0].(string)
		if !ok {
			return nil, rtErr(at, "parse_float() needs a str, got %s", TypeName(args[0]))
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return &ErrorValue{Name: "Malformed", Msg: fmt.Sprintf("%q is not a number", s), At: at}, nil
		}
		return f, nil
	})

	def("range", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		_, _, count, err := rangeArgs(at, args)
		if err == nil {
			err = in.fits(at, int(count)*itemSize)
		}
		if err != nil {
			return nil, err
		}
		items, err := rangeItems(at, args)
		return &List{Items: items}, err
	})

	def("abs", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("abs", at, args, 1); err != nil {
			return nil, err
		}
		switch x := args[0].(type) {
		case int64:
			if x == math.MinInt64 {
				return nil, rtErr(at, "integer overflow")
			}
			if x < 0 {
				return -x, nil
			}
			return x, nil
		case float64:
			return math.Abs(x), nil
		}
		return nil, rtErr(at, "abs() needs a number, got %s", TypeName(args[0]))
	})

	minmax := func(name string, wantLess bool) {
		def(name, func(in *Interp, at token.Pos, args []Value) (Value, error) {
			items := args
			if len(args) == 1 {
				l, ok := args[0].(*List)
				if !ok {
					return nil, rtErr(at, "%s() needs a list or several values", name)
				}
				items = l.Items
			}
			if len(items) == 0 {
				return nil, rtErr(at, "%s() of nothing", name)
			}
			best := items[0]
			for _, it := range items[1:] {
				c, ok := compare(it, best)
				if !ok {
					return nil, rtErr(at, "%s() can't compare %s with %s", name, TypeName(it), TypeName(best))
				}
				if (wantLess && c < 0) || (!wantLess && c > 0) {
					best = it
				}
			}
			return best, nil
		})
	}
	minmax("min", true)
	minmax("max", false)

	def("sum", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("sum", at, args, 1); err != nil {
			return nil, err
		}
		l, ok := args[0].(*List)
		if !ok {
			return nil, rtErr(at, "sum() needs a list, got %s", TypeName(args[0]))
		}
		var total Value = int64(0)
		for _, it := range l.Items {
			var err error
			if total, err = in.binary(token.Plus, total, it, at); err != nil {
				return nil, err
			}
		}
		return total, nil
	})

	def("sorted", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("sorted", at, args, 1); err != nil {
			return nil, err
		}
		l, ok := args[0].(*List)
		if !ok {
			return nil, rtErr(at, "sorted() needs a list, got %s", TypeName(args[0]))
		}
		items := append([]Value(nil), l.Items...)
		if !sortValues(items) {
			return nil, rtErr(at, "sorted() can't compare these items")
		}
		return &List{Items: items}, nil
	})

	def("is_error", func(in *Interp, at token.Pos, args []Value) (Value, error) {
		if err := want("is_error", at, args, 1); err != nil {
			return nil, err
		}
		_, ok := args[0].(*ErrorValue)
		return ok, nil
	})

	genBuiltins(def)
	return b
}

// rangeItems returns the numbers of a range().
func rangeItems(at token.Pos, args []Value) ([]Value, error) {
	start, step, count, err := rangeArgs(at, args)
	if err != nil {
		return nil, err
	}
	items := make([]Value, 0, count)
	for i := int64(0); i < count; i++ {
		items = append(items, start+i*step)
	}
	return items, nil
}

// rangeArgs reads the arguments of range() as a first number, a step and how
// many numbers to make.
func rangeArgs(at token.Pos, args []Value) (start, step, count int64, err error) {
	var stop int64
	step = 1
	ints := make([]int64, len(args))
	for i, a := range args {
		n, ok := a.(int64)
		if !ok {
			return 0, 0, 0, rtErr(at, "range() needs ints, got %s", TypeName(a))
		}
		ints[i] = n
	}
	switch len(ints) {
	case 1:
		stop = ints[0]
	case 2:
		start, stop = ints[0], ints[1]
	case 3:
		start, stop, step = ints[0], ints[1], ints[2]
	default:
		return 0, 0, 0, rtErr(at, "range() takes 1 to 3 arguments, got %d", len(args))
	}
	if step == 0 {
		return 0, 0, 0, rtErr(at, "range() step can't be 0")
	}
	// Count in unsigned numbers, so the gap between two far apart ints fits.
	var gap, size uint64
	if step > 0 && stop > start {
		gap, size = uint64(stop)-uint64(start), uint64(step)
	} else if step < 0 && stop < start {
		gap, size = uint64(start)-uint64(stop), -uint64(step)
	}
	if gap == 0 {
		return start, step, 0, nil
	}
	n := (gap-1)/size + 1
	if n > 50_000_000 {
		return 0, 0, 0, rtErr(at, "range() would make %d items, which is too many", n)
	}
	return start, step, int64(n), nil
}
