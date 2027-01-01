package bytecode

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

func compile(t *testing.T, src string) *Program {
	t.Helper()
	prog, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	p := Compile(prog)
	if err := VerifyProgram(p); err != nil {
		t.Fatalf("%v\n%s", err, Disassemble(prog))
	}
	return p
}

func ops(f *Fn) string {
	var out []string
	for _, ins := range f.Code {
		out = append(out, ins.Op.String())
	}
	return strings.Join(out, ", ")
}

func TestExpressionsBecomeStackCode(t *testing.T) {
	cases := map[string]string{
		"print(1 + 2 * 3)": "global, const, const, const, mul, add, call, discard, end",
		"x = -5":           "const, set global, end",
		"x += 1":           "global, const, add, set global, end",
		"x += y":           "global, global, swap, add, set global, end",
		"a = b ?? 1":       "global, coalesce, const, set global, end",
		"a = b and c":      "global, and, global, and right, set global, end",
		"s = \"n={n}!\"":   "const, global, show, const, concat, set global, end",
		"xs[0] += 1":       "const, global, const, pick, pick, index, pick, add, put, set index, end",
		"xs.push(1)":       "global, method, const, call method, discard, end",
	}
	for src, want := range cases {
		if got := ops(compile(t, src+"\n").Top); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", src, got, want)
		}
	}
}

func TestVariablesGetTheRightHome(t *testing.T) {
	p := compile(t, `
def make(start, step):
    count = start
    unused = 1
    def next():
        was = count
        return was + step
    return next
`)
	f := p.Top.Fns[0]
	var cells []string
	for _, c := range f.Cells {
		cells = append(cells, c.Name)
	}
	if got := strings.Join(cells, ","); got != "step,count" {
		t.Errorf("cells of make: %s", got)
	}
	// start, step, unused, next
	if f.Locals != 4 {
		t.Errorf("make has %d slots, want 4", f.Locals)
	}
	inner := f.Fns[0]
	if got := ops(inner); got != "free, set local, local, free, add, return, end" {
		t.Errorf("next: %s", got)
	}
	if len(inner.Captures) != 2 || inner.Captures[0].Kind != RefCell {
		t.Errorf("next captures %+v", inner.Captures)
	}
	// step is a parameter, so it is always set. count might not be, and
	// then the name would mean a top-level variable.
	if inner.Code[0].B == 0 || inner.Code[3].B != 0 {
		t.Errorf("fallbacks: count=%d step=%d", inner.Code[0].B, inner.Code[3].B)
	}
}

// A branch uses the variables of the function it is in, so those need cells.
// Variables no branch touches stay on the stack.
func TestBranchesShareVariables(t *testing.T) {
	p := compile(t, `
def f(a, b):
    c = b
    parallel:
        a += 1
        do:
            d = a
            race:
                e = d
    return c
`)
	f := p.Top.Fns[0]
	var cells []string
	for _, c := range f.Cells {
		cells = append(cells, c.Name)
	}
	if got := strings.Join(cells, ","); got != "a,d,e" || f.Locals != 3 {
		t.Errorf("cells %s, %d slots", got, f.Locals)
	}
	if got := ops(f); got != "local, set local, fork, return, local, return, end" {
		t.Errorf("f: %s", got)
	}
	branches := f.Forks[0].Branches
	if got := ops(branches[0]); got != "free, const, add, set free, end" {
		t.Errorf("branch 1: %s", got)
	}
	if got := ops(branches[1].Forks[0].Branches[0]); got != "free, set free, end" {
		t.Errorf("inner branch: %s", got)
	}
	top := compile(t, "parallel:\n    x = y\n").Top.Forks[0].Branches[0]
	if got := ops(top); got != "global, set global, end" {
		t.Errorf("top-level branch: %s", got)
	}
}

func TestReadBeforeAssignFallsBackOutside(t *testing.T) {
	p := compile(t, "x = 1\ndef f():\n    print(x)\n    x = 2\n")
	f := p.Top.Fns[0]
	if len(f.Chains) != 1 || f.Chains[0][0].Kind != RefGlobal {
		t.Errorf("chains = %+v", f.Chains)
	}
}

func TestVerifyCatchesBadCode(t *testing.T) {
	bad := []*Fn{
		{Name: "falls off", MaxStack: 1, Code: []Instr{{Op: Nil}}},
		{Name: "pops nothing", MaxStack: 1, Code: []Instr{{Op: Pop}, {Op: End}}},
		{Name: "too high", MaxStack: 0, Code: []Instr{{Op: Nil}, {Op: End}}},
		{Name: "two heights", MaxStack: 3, Code: []Instr{{Op: Nil}, {Op: JumpIfFalse, A: 3}, {Op: Nil}, {Op: End}}},
		{Name: "jumps out", MaxStack: 1, Code: []Instr{{Op: Jump, A: 9}}},
	}
	for _, f := range bad {
		if Verify(f) == nil {
			t.Errorf("%s: Verify found nothing wrong", f.Name)
		}
	}
}

// Every program in the repo must compile to code that passes Verify.
func TestRepoProgramsVerify(t *testing.T) {
	count := 0
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".nrv") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if prog, err := parser.Parse(string(src)); err == nil {
			count++
			if err := VerifyProgram(Compile(prog)); err != nil {
				t.Errorf("%s: %v", path, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count < 10 {
		t.Errorf("only found %d programs", count)
	}
}

func TestDisassemble(t *testing.T) {
	prog, err := parser.Parse("def add(a, b):\n    return a + b\n\nprint(add(1, 2))\n")
	if err != nil {
		t.Fatal(err)
	}
	want := `top level
   1     0  closure        add
         1  set global     add
   4     2  global         print
         3  global         add
         4  const          1
         5  const          2
         6  call           2
         7  call           1
         8  discard
         9  end

add(a, b)
   2     0  local          a
         1  local          b
         2  add
         3  return
   1     4  end
`
	if got := Disassemble(prog); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
