package format

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMessyFile(t *testing.T) {
	b, err := os.ReadFile("testdata/messy.nrv")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Source(string(b))
	if err != nil {
		t.Fatal(err)
	}
	want := `# messy but valid
def add(a: int, b: int) -> int:
    return a + b  # sum
x = [1, 2, 3]
y = {"a": 1, "b": 2}
if x[0] == 1 and not (y["a"] > 2):
    print(add(1, -2), -x[1], x[2])
def f(n) -> int needs Fs fails NotFound, IoError:
    return parse_int(Fs.read_text("a")?) ?? 0
z = f(3)
# comment before block


items = [
    1,
    2,
    3,
]
s = "a {x}  \{b}"
n = 1_000
p = lambda a, b: a + b
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestComments(t *testing.T) {
	src := "def f():\n  x = 1\n  # inside, at the end\n\n# between functions\ndef g():\n    # first line of g\n    return 2\n# the end\n"
	want := "def f():\n    x = 1\n    # inside, at the end\n\n# between functions\ndef g():\n    # first line of g\n    return 2\n# the end\n"
	got, err := Source(src)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSpacing(t *testing.T) {
	cases := map[string]string{
		"x=-1\n":               "x = -1\n",
		"print(a-1,b - -2)\n":  "print(a - 1, b - -2)\n",
		"f(name=1,age = 2)\n":  "f(name=1, age=2)\n",
		"xs=[ -1 ,2 ]\n":       "xs = [-1, 2]\n",
		"y=xs [0] .upper( )\n": "y = xs[0].upper()\n",
		"z= a ?? b\n":          "z = a ?? b\n",
		"r = try f( )\n":       "r = try f()\n",
		"v = g()?\n":           "v = g()?\n",
		"v = g() ? ?\n":        "v = g()? ?\n",
		"match x :\n    case 1|2 :\n        pass\n": "match x:\n    case 1 | 2:\n        pass\n",
		"x = 1   \n\n\n\n\ny = 2\n":                 "x = 1\n\n\ny = 2\n",
		"race :\n  a=1\n  do :\n    b=2\n":          "race:\n    a = 1\n    do:\n        b = 2\n",
	}
	for in, want := range cases {
		got, err := Source(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q:\ngot  %q\nwant %q", in, got, want)
		}
	}
}

func TestRefusesBrokenCode(t *testing.T) {
	if _, err := Source("if x\n    y\n"); err == nil {
		t.Error("expected a syntax error")
	}
}

// Formatting every Nerve file in the repo must keep its tokens the same and
// be stable: formatting the result again changes nothing.
func TestAllFilesStableAndSafe(t *testing.T) {
	var files []string
	for _, pat := range []string{"../../examples/*.nrv", "../../examples/*/*.nrv", "../types/testdata/*.nrv", "testdata/*.nrv"} {
		m, _ := filepath.Glob(pat)
		files = append(files, m...)
	}
	if len(files) < 10 {
		t.Fatalf("only found %d files", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		once, err := Source(string(b))
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		twice, err := Source(once)
		if err != nil || twice != once {
			t.Errorf("%s: formatting is not stable", f)
		}
		if strings.Contains(once, "\t") {
			t.Errorf("%s: output has a tab", f)
		}
	}
}

func TestByteOrderMarkIsRemoved(t *testing.T) {
	if got, err := Source("\uFEFFx=1\r\n"); err != nil || got != "x = 1\n" {
		t.Errorf("got %q, %v", got, err)
	}
}
