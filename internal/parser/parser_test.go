package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

func TestDefSignature(t *testing.T) {
	prog, err := Parse("def load(path: str, n: list[int]) -> str needs Fs, Clock fails NotFound:\n    return path\n")
	if err != nil {
		t.Fatal(err)
	}
	d := prog.Stmts[0].(*ast.Def)
	if d.Name != "load" || len(d.Params) != 2 || d.Params[1].Type.String() != "list[int]" || d.Ret.Name != "str" {
		t.Errorf("bad def: %+v", d)
	}
	if strings.Join(d.Needs, ",") != "Fs,Clock" || strings.Join(d.Fails, ",") != "NotFound" {
		t.Errorf("needs=%v fails=%v", d.Needs, d.Fails)
	}
}

func TestPrecedence(t *testing.T) {
	// ?? binds tighter than ==, and * tighter than +
	e, err := ParseExpr("f() ?? 1 + 2 * 3 == 7 and not x")
	if err != nil {
		t.Fatal(err)
	}
	and := e.(*ast.Logical)
	eq := and.L.(*ast.Binary)
	if eq.Op != token.Eq {
		t.Fatalf("top of left side should be ==, got %v", eq.Op)
	}
	co := eq.L.(*ast.Coalesce)
	plus := co.R.(*ast.Binary)
	if plus.Op != token.Plus || plus.R.(*ast.Binary).Op != token.Star {
		t.Errorf("bad arithmetic tree")
	}
	if _, ok := and.R.(*ast.Unary); !ok {
		t.Errorf("right side should be not")
	}
}

func TestInterpolation(t *testing.T) {
	e, err := ParseExpr(`"hi {name}, you have {len(xs) + 1} \{literal}"`)
	if err != nil {
		t.Fatal(err)
	}
	s := e.(*ast.StrLit)
	if len(s.Parts) != 5 || s.Parts[0].Text != "hi " || s.Parts[1].Expr == nil || s.Parts[4].Text != " {literal}" {
		t.Errorf("bad parts: %+v", s.Parts)
	}
}

func TestBlocks(t *testing.T) {
	src := `
if a: b = 1
elif c:
    d = 2
else:
    e = 3
for x in xs:
    if x: continue
test "name":
    provide MemFs, FixedClock(5):
        assert x == 1, "msg"
`
	prog, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.Stmts) != 3 {
		t.Fatalf("got %d statements", len(prog.Stmts))
	}
	p := prog.Stmts[2].(*ast.Test).Body[0].(*ast.Provide)
	if len(p.Layers) != 2 {
		t.Errorf("want 2 layers")
	}
}

func TestForks(t *testing.T) {
	prog, err := Parse("parallel:\n    a = 1\n    do:\n        b = 2\n        c = 3\n\n    race:\n        pass\n    do: pass\nd = 4\n")
	if err != nil {
		t.Fatal(err)
	}
	f := prog.Stmts[0].(*ast.Fork)
	var got []int
	for _, b := range f.Branches {
		got = append(got, len(b.Body), b.At.Line)
	}
	if fmt.Sprint(got) != "[1 2 2 3 1 7 1 9]" || f.Race || len(prog.Stmts) != 2 {
		t.Errorf("branches (length, line): %v, race: %v, %d statements", got, f.Race, len(prog.Stmts))
	}
	if inner := f.Branches[2].Body[0].(*ast.Fork); !inner.Race {
		t.Error("the inner block should be a race")
	}
}

func TestSyntaxErrors(t *testing.T) {
	cases := map[string]string{
		"if x\n    y\n":                       "expected ':'",
		"def f(:\n    y\n":                    "parameter name",
		"1 = x\n":                             "can't assign",
		"else:\n    x\n":                      "without a matching 'if'",
		"x = (1 + 2\n":                        "to close the parenthesis",
		"def f(a, a):\n    x\n":               "listed twice",
		"x = \"{}\"\n":                        "empty {}",
		"x = \"{m[\"a\"]}\"\n":                "Inside {} you can't use quotes",
		"provide 3:\n    x\n":                 "layer names",
		"match x:\n    case -n:\n        y\n": "must be a plain value",
		"parallel x:\n    y\n":                "expected ':' after 'parallel'",
		"race: x\n":                           "put each branch on its own line",
		"race:\nx\n":                          "for the branches of race",
		"do:\n    x\n":                        "must be directly inside a `race:` or `parallel:` block",
		"race:\n    if a:\n        do:\n            x\n": "must be directly inside",
	}
	for src, want := range cases {
		_, err := Parse(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Parse(%q) = %v, want error containing %q", src, err, want)
		}
	}
}
