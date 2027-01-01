package types

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

func typeErrors(t *testing.T, src string) []string {
	t.Helper()
	prog, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if errs := check.Check(prog); len(errs) > 0 {
		t.Fatalf("check found problems first: %v", errs[0])
	}
	var out []string
	for _, e := range Check(prog) {
		out = append(out, e.Msg)
	}
	return out
}

// Valid code must never be reported: that is the checker's first rule.
func TestNoFalsePositives(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.nrv")
	files = append(files, "testdata/valid.nrv")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if errs := typeErrors(t, string(b)); len(errs) > 0 {
			t.Errorf("%s: valid code was reported:\n%s", f, strings.Join(errs, "\n"))
		}
	}
}

func TestFindsMistakes(t *testing.T) {
	b, err := os.ReadFile("testdata/mistakes.nrv")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(typeErrors(t, string(b)), "\n")
	for _, want := range []string{
		"User has no field 'nam'",
		"label() should return str, but this is int",
		"add() expects b to be int, but this is str",
		"can't use '+' on str and int",
		"User's field 'name' is str, but this is int",
		"User's field 'age' is int, but this is str",
		"the if condition must be true or false, but this is int",
		"can't compare int with str",
		"total() expects xs to be list[int], but this is list[str]",
		"can't loop over int",
		"nothing() should return int, but this return gives back nothing",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if n := len(strings.Split(got, "\n")); n != 11 {
		t.Errorf("want exactly 11 problems, got %d:\n%s", n, got)
	}
}

func TestSmallCases(t *testing.T) {
	cases := map[string]string{
		"x = [1, 2]\nprint(x[\"a\"])\n":                         "a list index must be an int",
		"print(5[0])\n":                                         "can't index int",
		"print(not 3)\n":                                        "'not' needs true or false",
		"print(1 and true)\n":                                   "'and' needs true or false",
		"print(\"a\" in 3)\n":                                   "'in' needs a list, map or str",
		"print(-\"a\")\n":                                       "can't negate str",
		"struct S:\n    n: int = \"x\"\n":                       "its default is str",
		"def f(a: str):\n    pass\nf(a=1)\n":                    "f() expects a to be str, but this is int",
		"def f() -> str needs Clock:\n    return Clock.now()\n": "should return str, but this is int",
		"service S:\n    def n() -> int\ndef f() -> str needs S:\n    return S.n()\n": "should return str, but this is int",
		"test \"t\" for n in ints(0, 9):\n    assert n + \"a\" == \"\"\n":             "can't use '+' on int and str",
		"def f():\n    parallel:\n        a = 1\n        b = 2 + \"x\"\n":             "can't use '+' on int and str",
		"def f() -> str:\n    race:\n        return 5\nf()\n":                         "f() should return str, but this is int",
		"parallel:\n    a = 1\n    b = 2\nprint(a + \"x\")\n":                         "can't use '+' on int and str",
	}
	for src, want := range cases {
		got := strings.Join(typeErrors(t, src), "\n")
		if !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}
