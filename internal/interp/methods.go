package interp

import (
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

type methodFn = func(in *Interp, at token.Pos, args []Value) (Value, error)

// method returns the built-in method `name` on value v, or nil.
func method(v Value, name string) methodFn {
	switch x := v.(type) {
	case string:
		return strMethod(x, name)
	case *List:
		return listMethod(x, name)
	case *Map:
		return mapMethod(x, name)
	}
	return nil
}

func argStr(name string, at token.Pos, args []Value, i int) (string, error) {
	s, ok := args[i].(string)
	if !ok {
		return "", rtErr(at, "%s() needs a str, got %s", name, TypeName(args[i]))
	}
	return s, nil
}

func strMethod(s string, name string) methodFn {
	one := func(f func(string) Value) methodFn {
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			return f(s), nil
		}
	}
	withStr := func(f func(a string) Value) methodFn {
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			a, err := argStr(name, at, args, 0)
			if err != nil {
				return nil, err
			}
			return f(a), nil
		}
	}
	switch name {
	case "upper":
		return one(func(s string) Value { return strings.ToUpper(s) })
	case "lower":
		return one(func(s string) Value { return strings.ToLower(s) })
	case "strip":
		return one(func(s string) Value { return strings.TrimSpace(s) })
	case "lines":
		return one(func(s string) Value {
			parts := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
			if len(parts) > 0 && parts[len(parts)-1] == "" {
				parts = parts[:len(parts)-1]
			}
			return strList(parts)
		})
	case "is_empty":
		return one(func(s string) Value { return s == "" })
	case "contains":
		return withStr(func(a string) Value { return strings.Contains(s, a) })
	case "starts_with":
		return withStr(func(a string) Value { return strings.HasPrefix(s, a) })
	case "ends_with":
		return withStr(func(a string) Value { return strings.HasSuffix(s, a) })
	case "find":
		return withStr(func(a string) Value {
			i := strings.Index(s, a)
			if i < 0 {
				return int64(-1)
			}
			return int64(len([]rune(s[:i])))
		})
	case "split":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if len(args) == 0 {
				return strList(strings.Fields(s)), nil
			}
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			sep, err := argStr(name, at, args, 0)
			if err != nil {
				return nil, err
			}
			if sep == "" {
				return nil, rtErr(at, "split() separator can't be empty")
			}
			return strList(strings.Split(s, sep)), nil
		}
	case "replace":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 2); err != nil {
				return nil, err
			}
			a, err := argStr(name, at, args, 0)
			if err != nil {
				return nil, err
			}
			b, err := argStr(name, at, args, 1)
			if err != nil {
				return nil, err
			}
			if len(b) > len(a) {
				if err := in.fitsMany(at, strings.Count(s, a), len(b), len(s)); err != nil {
					return nil, err
				}
			}
			return strings.ReplaceAll(s, a, b), nil
		}
	case "slice":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			runes := []rune(s)
			lo, hi, err := sliceBounds(name, at, args, len(runes))
			if err != nil {
				return nil, err
			}
			return string(runes[lo:hi]), nil
		}
	}
	return nil
}

func strList(parts []string) *List {
	items := make([]Value, len(parts))
	for i, p := range parts {
		items[i] = p
	}
	return &List{Items: items}
}

// sliceBounds reads (start) or (start, end) with Python-style negative indices.
func sliceBounds(name string, at token.Pos, args []Value, n int) (int, int, error) {
	if len(args) < 1 || len(args) > 2 {
		return 0, 0, rtErr(at, "%s() takes 1 or 2 arguments, got %d", name, len(args))
	}
	idx := func(v Value) (int, error) {
		i, ok := v.(int64)
		if !ok {
			return 0, rtErr(at, "%s() needs int positions, got %s", name, TypeName(v))
		}
		if i < 0 {
			i += int64(n)
		}
		if i < 0 {
			i = 0
		}
		if i > int64(n) {
			i = int64(n)
		}
		return int(i), nil
	}
	lo, err := idx(args[0])
	if err != nil {
		return 0, 0, err
	}
	hi := n
	if len(args) == 2 {
		if hi, err = idx(args[1]); err != nil {
			return 0, 0, err
		}
	}
	if hi < lo {
		hi = lo
	}
	return lo, hi, nil
}

func listMethod(l *List, name string) methodFn {
	switch name {
	case "push":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) { return l.push(at, args) }
	case "pop":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) { return l.pop(at, args) }
	case "insert":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 2); err != nil {
				return nil, err
			}
			i, ok := args[0].(int64)
			if !ok || i < 0 || i > int64(len(l.Items)) {
				return nil, rtErr(at, "insert() position must be an int from 0 to %d", len(l.Items))
			}
			l.Items = append(l.Items, nil)
			copy(l.Items[i+1:], l.Items[i:])
			l.Items[i] = args[1]
			return Nil{}, nil
		}
	case "remove_at":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			i, err := listIndex(l, args[0], at)
			if err != nil {
				return nil, err
			}
			v := l.Items[i]
			l.Items = append(l.Items[:i], l.Items[i+1:]...)
			return v, nil
		}
	case "contains":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) { return l.contains(at, args) }
	case "index_of":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			for i, it := range l.Items {
				if Equal(it, args[0]) {
					return int64(i), nil
				}
			}
			return int64(-1), nil
		}
	case "join":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			sep, err := argStr(name, at, args, 0)
			if err != nil {
				return nil, err
			}
			parts, size := make([]string, len(l.Items)), 0
			for i, it := range l.Items {
				parts[i] = Show(it)
				size += len(parts[i])
			}
			if err := in.fitsMany(at, len(parts), len(sep), size); err != nil {
				return nil, err
			}
			return strings.Join(parts, sep), nil
		}
	case "reverse":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			for i, j := 0, len(l.Items)-1; i < j; i, j = i+1, j-1 {
				l.Items[i], l.Items[j] = l.Items[j], l.Items[i]
			}
			return Nil{}, nil
		}
	case "sort":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			if !sortValues(l.Items) {
				return nil, rtErr(at, "sort() can't compare these items")
			}
			return Nil{}, nil
		}
	case "slice":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			lo, hi, err := sliceBounds(name, at, args, len(l.Items))
			if err != nil {
				return nil, err
			}
			return &List{Items: append([]Value(nil), l.Items[lo:hi]...)}, nil
		}
	case "copy":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			return &List{Items: append([]Value(nil), l.Items...)}, nil
		}
	case "map", "filter", "each":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			out := &List{}
			for _, it := range append([]Value(nil), l.Items...) {
				r, err := in.CallValue(args[0], []Value{it}, at)
				if err != nil {
					return nil, err
				}
				switch name {
				case "map":
					out.Items = append(out.Items, r)
				case "filter":
					b, ok := r.(bool)
					if !ok {
						return nil, rtErr(at, "filter() function must return true or false, got %s", TypeName(r))
					}
					if b {
						out.Items = append(out.Items, it)
					}
				}
			}
			if name == "each" {
				return Nil{}, nil
			}
			return out, nil
		}
	}
	return nil
}

func mapMethod(m *Map, name string) methodFn {
	switch name {
	case "get":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) { return m.get(at, args) }
	case "contains":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) { return m.contains(at, args) }
	case "remove":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 1); err != nil {
				return nil, err
			}
			v, ok := m.Get(normKey(args[0]))
			if !ok {
				return Nil{}, nil
			}
			m.Delete(normKey(args[0]))
			return v, nil
		}
	case "keys":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			return &List{Items: m.Keys()}, nil
		}
	case "values":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			return &List{Items: m.Values()}, nil
		}
	case "items":
		return func(in *Interp, at token.Pos, args []Value) (Value, error) {
			if err := want(name, at, args, 0); err != nil {
				return nil, err
			}
			out := &List{}
			for i, k := range m.keys {
				out.Items = append(out.Items, &List{Items: []Value{k, m.vals[i]}})
			}
			return out, nil
		}
	}
	return nil
}

// The methods below are the ones programs call most. They are plain Go
// methods so the VM can call them directly (see fastMethods in vm.go).

func (l *List) push(at token.Pos, args []Value) (Value, error) {
	if err := want("push", at, args, 1); err != nil {
		return nil, err
	}
	if err := checkNotError(args[0], at); err != nil {
		return nil, err
	}
	l.Items = append(l.Items, args[0])
	return Nil{}, nil
}

func (l *List) pop(at token.Pos, args []Value) (Value, error) {
	if err := want("pop", at, args, 0); err != nil {
		return nil, err
	}
	if len(l.Items) == 0 {
		return nil, rtErr(at, "pop() from an empty list")
	}
	v := l.Items[len(l.Items)-1]
	l.Items = l.Items[:len(l.Items)-1]
	return v, nil
}

func (l *List) contains(at token.Pos, args []Value) (Value, error) {
	if err := want("contains", at, args, 1); err != nil {
		return nil, err
	}
	for _, it := range l.Items {
		if Equal(it, args[0]) {
			return true, nil
		}
	}
	return false, nil
}

func (m *Map) get(at token.Pos, args []Value) (Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, rtErr(at, "get() takes a key and an optional default")
	}
	if v, ok := m.Get(normKey(args[0])); ok {
		return v, nil
	}
	if len(args) == 2 {
		return args[1], nil
	}
	return Nil{}, nil
}

func (m *Map) contains(at token.Pos, args []Value) (Value, error) {
	if err := want("contains", at, args, 1); err != nil {
		return nil, err
	}
	_, ok := m.Get(normKey(args[0]))
	return ok, nil
}
