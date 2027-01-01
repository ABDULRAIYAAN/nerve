package interp

import (
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
)

// runModules runs main on both engines, with the other files importable by name.
func runModules(t *testing.T, main string, files map[string]string) (string, error) {
	t.Helper()
	mods := map[string]*ast.Program{}
	for name, src := range files {
		mods[name] = mustParse(t, src)
	}
	o := job{prog: mustParse(t, main), mods: mods}.both(t)
	return o.out, o.err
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
