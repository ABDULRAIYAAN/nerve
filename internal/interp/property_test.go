package interp

import (
	"bytes"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

func propResults(t *testing.T, src string, seed int64) []TestResult {
	t.Helper()
	prog, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	in := New(&bytes.Buffer{})
	in.Seed = seed
	res, err := in.RunTests(prog, "")
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPropertyPasses(t *testing.T) {
	res := propResults(t, `
test "sorted keeps the length" for xs in lists(ints(-5, 5), 20):
    assert len(sorted(xs)) == len(xs)
test "bools and strs" for b in bools(), s in strs(8), c in one_of(["x", "y"]):
    assert b == true or b == false
    assert len(s) <= 8
    assert c in ["x", "y"]
test "floats stay in range" for f in floats(1, 2):
    assert f >= 1 and f <= 2
`, 1)
	for _, r := range res {
		if !r.Passed {
			t.Errorf("%s: %v", r.Name, r.Err)
		}
		if r.Cases != DefaultCases {
			t.Errorf("%s: ran %d cases", r.Name, r.Cases)
		}
	}
}

func TestPropertyShrinksToSmallestInput(t *testing.T) {
	src := `
def page_count(rows: int) -> int:
    return rows / 25
test "all rows fit" for rows in ints(0, 1000):
    assert page_count(rows) * 25 >= rows
`
	for seed := int64(0); seed < 20; seed++ {
		res := propResults(t, src, seed)
		pf, ok := res[0].Err.(*PropertyFailure)
		if !ok {
			t.Fatalf("seed %d: expected a property failure, got %v", seed, res[0].Err)
		}
		if pf.Input != "rows = 1" {
			t.Errorf("seed %d: shrunk to %q, want rows = 1", seed, pf.Input)
		}
	}
}

func TestPropertyShrinksLists(t *testing.T) {
	src := `
test "no list has a 7" for xs in lists(ints(0, 9), 30):
    assert 7 not in xs
`
	res := propResults(t, src, 3)
	pf, ok := res[0].Err.(*PropertyFailure)
	if !ok {
		t.Fatalf("expected a property failure, got %v", res[0].Err)
	}
	if pf.Input != "xs = [7]" {
		t.Errorf("shrunk to %q, want xs = [7]", pf.Input)
	}
}

func TestPropertySameSeedSameResult(t *testing.T) {
	src := `
test "small" for n in ints(0, 1000000):
    assert n < 900000
`
	a := propResults(t, src, 99)[0].Err.(*PropertyFailure)
	b := propResults(t, src, 99)[0].Err.(*PropertyFailure)
	if a.Original != b.Original || a.Case != b.Case {
		t.Errorf("same seed gave different runs: %q vs %q", a.Original, b.Original)
	}
}

func TestPropertyNeedsAGenerator(t *testing.T) {
	res := propResults(t, "test \"x\" for n in 5:\n    pass\n", 1)
	if res[0].Passed || !strings.Contains(res[0].Err.Error(), "needs a generator") {
		t.Errorf("got %v", res[0].Err)
	}
}

func TestLambdas(t *testing.T) {
	got, err := runSrc(t, `
xs = [1, 2, 3, 4]
print(xs.map(lambda x: x * 10))
print(xs.filter(lambda x: x > 2))
add = lambda a, b: a + b
print(add(1, 2))
def above(n):
    return lambda x: x > n
print(xs.filter(above(1)))
`)
	if err != nil {
		t.Fatal(err)
	}
	want := "[10, 20, 30, 40]\n[3, 4]\n3\n[2, 3, 4]\n"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
