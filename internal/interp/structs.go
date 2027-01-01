package interp

import (
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// StructType is the value of a struct's name. Calling it builds a StructVal.
type StructType struct {
	Decl *ast.Struct
	Env  *Env // the file's top-level scope, where field defaults are worked out
}

// StructVal is one value of a struct. Like lists, structs are shared by
// reference: changing a field changes it everywhere the value is used.
type StructVal struct {
	Type *StructType
	Vals []Value // in field order
}

func (t *StructType) fieldIndex(name string) int {
	for i, f := range t.Decl.Fields {
		if f.Name == name {
			return i
		}
	}
	return -1
}

func (t *StructType) fieldNames() string {
	names := make([]string, len(t.Decl.Fields))
	for i, f := range t.Decl.Fields {
		names[i] = f.Name
	}
	return strings.Join(names, ", ")
}

// construct builds a struct value from positional and named arguments.
func (in *Interp) construct(t *StructType, args []Value, kw map[string]Value, kwOrder []string, at token.Pos) (Value, error) {
	d := t.Decl
	if len(args) > len(d.Fields) {
		return nil, rtErr(at, "%s has %d field%s but got %d values", d.Name, len(d.Fields), plural(len(d.Fields)), len(args))
	}
	vals := make([]Value, len(d.Fields))
	set := make([]bool, len(d.Fields))
	for i, a := range args {
		vals[i], set[i] = a, true
	}
	for _, name := range kwOrder {
		i := t.fieldIndex(name)
		if i < 0 {
			return nil, rtErr(at, "%s has no field '%s' (its fields are: %s)", d.Name, name, t.fieldNames())
		}
		if set[i] {
			return nil, rtErr(at, "%s's field '%s' is given twice", d.Name, name)
		}
		vals[i], set[i] = kw[name], true
	}
	for i, f := range d.Fields {
		if !set[i] {
			if f.Default == nil {
				return nil, rtErr(at, "%s needs a value for '%s'", d.Name, f.Name)
			}
			// Defaults are worked out fresh for every value, so a default
			// list is never shared between two structs.
			v, err := in.eval(f.Default, t.Env)
			if err != nil {
				return nil, err
			}
			vals[i] = v
		}
		if err := checkNotError(vals[i], at); err != nil {
			return nil, err
		}
		if err := checkType(f.Type, vals[i]); err != nil {
			return nil, rtErr(at, "%s's field '%s' should be %s, but got %s %s", d.Name, f.Name, f.Type, TypeName(vals[i]), Repr(vals[i]))
		}
	}
	return &StructVal{Type: t, Vals: vals}, nil
}

func (s *StructVal) get(name string, at token.Pos) (Value, error) {
	i := s.Type.fieldIndex(name)
	if i < 0 {
		return nil, rtErr(at, "%s has no field '%s' (its fields are: %s)", s.Type.Decl.Name, name, s.Type.fieldNames())
	}
	return s.Vals[i], nil
}

func (s *StructVal) set(name string, v Value, at token.Pos) error {
	i := s.Type.fieldIndex(name)
	if i < 0 {
		return rtErr(at, "%s has no field '%s' (its fields are: %s)", s.Type.Decl.Name, name, s.Type.fieldNames())
	}
	f := s.Type.Decl.Fields[i]
	if err := checkType(f.Type, v); err != nil {
		return rtErr(at, "%s's field '%s' should be %s, but got %s %s", s.Type.Decl.Name, f.Name, f.Type, TypeName(v), Repr(v))
	}
	s.Vals[i] = v
	return nil
}

// ---------- match ----------

func (in *Interp) execMatch(m *ast.Match, env *Env) (ctrl, Value, error) {
	v, err := in.eval(m.Subject, env)
	if err != nil {
		return ctrlNone, nil, err
	}
	for _, c := range m.Cases {
		binds := map[string]Value{}
		ok, err := in.matchPattern(c.Pat, v, binds)
		if err != nil {
			return ctrlNone, nil, err
		}
		if !ok {
			continue
		}
		for name, b := range binds {
			env.Set(name, b)
		}
		if c.Guard != nil {
			ok, err := in.cond(c.Guard, env, "case guard")
			if err != nil {
				return ctrlNone, nil, err
			}
			if !ok {
				continue
			}
		}
		return in.execBlock(c.Body, env)
	}
	return ctrlNone, nil, nil
}

func (in *Interp) matchPattern(p ast.Pattern, v Value, binds map[string]Value) (bool, error) {
	switch p := p.(type) {
	case *ast.PatWild:
		return true, nil
	case *ast.PatBind:
		if _, isErr := v.(*ErrorValue); isErr {
			return false, nil
		}
		binds[p.Name] = v
		return true, nil
	case *ast.PatLit:
		lit, err := in.eval(p.Value, in.Globals)
		if err != nil {
			return false, err
		}
		if _, isErr := v.(*ErrorValue); isErr {
			return false, nil
		}
		return Equal(lit, v), nil
	case *ast.PatName:
		switch x := v.(type) {
		case *ErrorValue:
			return x.Name == p.Name, nil
		case *StructVal:
			return x.Type.Decl.Name == p.Name, nil
		}
		return false, nil
	case *ast.PatStruct:
		sv, ok := v.(*StructVal)
		if !ok || sv.Type.Decl.Name != p.Name {
			return false, nil
		}
		if len(p.Pos_) > len(sv.Vals) {
			return false, rtErr(p.At, "%s has %d field%s but the pattern lists %d", p.Name, len(sv.Vals), plural(len(sv.Vals)), len(p.Pos_))
		}
		for i, sub := range p.Pos_ {
			ok, err := in.matchPattern(sub, sv.Vals[i], binds)
			if err != nil || !ok {
				return ok, err
			}
		}
		for _, kp := range p.Kw {
			fv, err := sv.get(kp.Name, kp.At)
			if err != nil {
				return false, err
			}
			ok, err := in.matchPattern(kp.Pat, fv, binds)
			if err != nil || !ok {
				return ok, err
			}
		}
		return true, nil
	case *ast.PatOr:
		for _, alt := range p.Alts {
			ok, err := in.matchPattern(alt, v, binds)
			if err != nil {
				return false, err
			}
			if ok {
				return true, nil
			}
		}
		return false, nil
	}
	return false, rtErr(p.Pos(), "unknown pattern")
}
