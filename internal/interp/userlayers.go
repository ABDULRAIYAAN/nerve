package interp

import (
	"sort"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// userLayer is a running instance of a `layer ... for ...:` block. Each
// `provide` makes a fresh instance, so its variables start over every time.
type userLayer struct {
	decl *ast.Layer
	env  *Env
}

// LayerInstance is a layer named with `provide FakeMailer as mail:`, so a test
// can read its variables (mail.sent) and call its methods.
type LayerInstance struct {
	layer *userLayer
}

func (l *LayerInstance) field(name string, at token.Pos) (Value, error) {
	if v, ok := l.layer.env.vars[name]; ok {
		return v, nil
	}
	return nil, rtErr(at, "layer %s has no variable or method '%s'", l.layer.decl.Name, name)
}

func (l *userLayer) Call(in *Interp, method string, at token.Pos, args []Value) (Value, error) {
	fn, ok := l.env.vars[method].(*Function)
	if !ok {
		return nil, rtErr(at, "layer %s doesn't implement %s.%s", l.decl.Name, l.decl.Service, method)
	}
	return in.callFunction(fn, args, at)
}

func (in *Interp) newUserLayer(decl *ast.Layer, args []Value, at token.Pos) (ServiceImpl, error) {
	if len(args) != len(decl.Params) {
		return nil, rtErr(at, "%s takes %d argument%s but got %d", decl.Name, len(decl.Params), plural(len(decl.Params)), len(args))
	}
	svc, ok := in.userServices[decl.Service]
	if !ok {
		return nil, rtErr(decl.At, "layer %s is for %s, but no service %s is declared", decl.Name, decl.Service, decl.Service)
	}
	env := NewEnv(in.Globals)
	for i, p := range decl.Params {
		if err := checkType(p.Type, args[i]); err != nil {
			return nil, rtErr(at, "%s expects %s to be %s, but got %s %s", decl.Name, p.Name, p.Type, TypeName(args[i]), Repr(args[i]))
		}
		env.Set(p.Name, args[i])
	}
	if _, _, err := in.execBlock(decl.Body, env); err != nil {
		return nil, err
	}
	for _, m := range svc.Methods {
		if _, ok := env.vars[m.Name].(*Function); !ok {
			return nil, rtErr(decl.At, "layer %s doesn't implement %s.%s", decl.Name, decl.Service, m.Name)
		}
	}
	return &userLayer{decl: decl, env: env}, nil
}

func (in *Interp) userServiceMethod(svcName, name string, at token.Pos) (Value, error) {
	svc := in.userServices[svcName]
	var m *ast.Def
	for _, d := range svc.Methods {
		if d.Name == name {
			m = d
		}
	}
	if m == nil {
		var names []string
		for _, d := range svc.Methods {
			names = append(names, d.Name)
		}
		sort.Strings(names)
		return nil, rtErr(at, "%s has no operation '%s' (it has: %s)", svcName, name, strings.Join(names, ", "))
	}
	return &BoundMethod{Recv: &ServiceRef{Name: svcName}, Name: svcName + "." + name, Fn: func(in *Interp, at token.Pos, args []Value) (Value, error) {
		impl := in.lookupService(svcName)
		if impl == nil {
			return nil, rtErr(at, "%s isn't provided here. Wrap this code in `provide %s:`", svcName, in.layerHint(svcName))
		}
		if len(args) != len(m.Params) {
			return nil, rtErr(at, "%s.%s takes %d argument%s but got %d", svcName, name, len(m.Params), plural(len(m.Params)), len(args))
		}
		for i, p := range m.Params {
			if err := checkType(p.Type, args[i]); err != nil {
				return nil, rtErr(at, "%s.%s expects %s to be %s, but got %s %s", svcName, name, p.Name, p.Type, TypeName(args[i]), Repr(args[i]))
			}
		}
		return impl.Call(in, name, at, args)
	}}, nil
}

// layerHint names a layer for a user service, for error messages.
func (in *Interp) layerHint(svcName string) string {
	var names []string
	for n, l := range in.userLayers {
		if l.Service == svcName {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return "<a layer for " + svcName + ">"
	}
	sort.Strings(names)
	return names[0]
}
