package interp

// snapshot remembers what is in every list, map and struct that the top level
// of the program can reach. Tests run many times, so each run puts the
// contents back first: a test that pushes to a top-level list finds it as the
// file left it, not as the last run did. Variables need no copy, because a
// test can't assign to one outside itself.
type snapshot struct {
	lists   map[*List][]Value
	maps    map[*Map]*Map
	structs map[*StructVal][]Value
}

func (in *Interp) takeSnapshot() *snapshot {
	s := &snapshot{lists: map[*List][]Value{}, maps: map[*Map]*Map{}, structs: map[*StructVal][]Value{}}
	envs := map[*Env]bool{}
	funcs := map[*Function]bool{}
	todo := []Value{}
	env := func(e *Env) {
		for ; e != nil && !envs[e]; e = e.parent {
			envs[e] = true
			for _, v := range e.vars {
				todo = append(todo, v)
			}
			for _, c := range e.cells {
				todo = append(todo, c.v)
			}
		}
	}
	env(in.Globals)
	for _, m := range in.loaded {
		env(m.Env)
	}
	for len(todo) > 0 {
		v := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch x := v.(type) {
		case *List:
			if _, seen := s.lists[x]; !seen {
				s.lists[x] = append([]Value(nil), x.Items...)
				todo = append(todo, x.Items...)
			}
		case *Map:
			if _, seen := s.maps[x]; !seen {
				s.maps[x] = x.copy()
				todo = append(todo, x.vals...)
			}
		case *StructVal:
			if _, seen := s.structs[x]; !seen {
				s.structs[x] = append([]Value(nil), x.Vals...)
				todo = append(todo, x.Vals...)
			}
		case *Function:
			if !funcs[x] {
				funcs[x] = true
				env(x.Env)
				for _, c := range x.free {
					todo = append(todo, c.v)
				}
			}
		case *BoundMethod:
			todo = append(todo, x.Recv)
		case *LayerInstance:
			env(x.layer.env)
		case *LayerCall:
			todo = append(todo, x.Args...)
		case *Gen:
			todo = append(todo, x.Choices...)
			if x.Elem != nil {
				todo = append(todo, x.Elem)
			}
		}
	}
	return s
}

func (s *snapshot) restore() {
	if s == nil {
		return
	}
	for l, items := range s.lists {
		l.Items = append([]Value(nil), items...)
	}
	for m, old := range s.maps {
		*m = *old.copy()
	}
	for sv, vals := range s.structs {
		copy(sv.Vals, vals)
	}
}
