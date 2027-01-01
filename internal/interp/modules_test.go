package interp

import (
	"bytes"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

// runModules runs main with the other files importable by name.
func runModules(t *testing.T, main string, files map[string]string) (string, error) {
	t.Helper()
	parse := func(src string) *ast.Program {
		prog, err := parser.Parse(src)
		if err != nil {
			t.Fatalf("parse: %v\n%s", err, src)
		}
		return prog
	}
	mods := map[string]*ast.Program{}
	for name, src := range files {
		mods[name] = parse(src)
	}
	var out bytes.Buffer
	in := New(&out)
	in.Modules = mods
	in.ProvideReal()
	err := in.Run(parse(main))
	return out.String(), err
}

// Code in a module always sees its own file's names, also when another file
// builds its structs or provides its layers.
func TestModuleCodeSeesItsOwnNames(t *testing.T) {
	shop := `
BASE = 5
def wrap(text):
    return "<{text}>"

struct Item:
    name: str
    qty: int = BASE

service Out:
    def put(text: str) -> str

layer Fancy for Out:
    prefix = wrap("shop")
    def put(text) -> str:
        return prefix + wrap(text)
`
	got, err := runModules(t, `
import shop
from shop import Out, Fancy
BASE = 99
print(shop.Item("pen").qty)
provide Fancy:
    print(Out.put("x"))
`, map[string]string{"shop": shop})
	if err != nil {
		t.Fatal(err)
	}
	if want := "5\n<shop><x>\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
