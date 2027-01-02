package interp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/check"
)

// runSrc runs a program on both engines, which must agree.
func runSrc(t *testing.T, src string) (string, error) {
	t.Helper()
	o := job{prog: mustParse(t, src)}.both(t)
	return o.out, o.err
}

func TestPrograms(t *testing.T) {
	cases := []struct{ src, want string }{
		{`print(1 + 2 * 3, 7 / 2, 7.0 / 2, 7 % 3, -2)`, "7 3 3.5 1 -2\n"},
		{`print("a" + "b", "ab" * 3, len("héllo"))`, "ab ababab 5\n"},
		{"x = 5\nx += 2\nx *= 3\nprint(x)", "21\n"},
		{`print([1, 2] + [3], {"a": 1}, nil, true, 2.0)`, "[1, 2, 3] {\"a\": 1} nil true 2.0\n"},
		{"xs = [3, 1, 2]\nxs.sort()\nxs.push(9)\nprint(xs, xs[-1], xs.pop(), len(xs))", "[1, 2, 3] 9 9 3\n"},
		{"def f(n):\n    if n < 2: return n\n    return f(n-1) + f(n-2)\nprint(f(15))", "610\n"},
		{"t = 0\nfor i in range(1, 11):\n    if i % 2 == 0: continue\n    if i > 7: break\n    t += i\nprint(t)", "16\n"},
		{"i = 0\nwhile true:\n    i += 1\n    if i == 4: break\nprint(i)", "4\n"},
		{"m = {\"a\": 1}\nm[\"b\"] = 2\nfor k in m: print(k, m[k])\nprint(m.get(\"z\"), m.get(\"z\", 0), \"a\" in m)", "a 1\nb 2\nnil 0 true\n"},
		{`print("x={1+1} \{")`, "x=2 {\n"},
		{"def make(n):\n    def add(x):\n        return x + n\n    return add\nprint(make(10)(5))", "15\n"},
		{`print("a,b,,c".split(","), " pad ".strip(), "Hi".upper(), "abc".slice(1))`, "[\"a\", \"b\", \"\", \"c\"] pad HI bc\n"},
		{"def sq(x):\n    return x * x\nprint([1,2,3].map(sq), sum([1,2,3]), max([4, 9, 2]), sorted([3,1]))", "[1, 4, 9] 6 9 [1, 3]\n"},
		{`print(parse_int("42") ?? 0, parse_int("nope") ?? -1, 1 == 1.0)`, "42 -1 true\n"},
		{"n = [0]\ndef next():\n    n[0] += 1\n    return n[0]\nxs = [0, 0, 0]\nxs[next()] += 5\nprint(xs, n)", "[0, 5, 0] [1]\n"},
		{"struct P:\n    x: int\nn = [0]\np = P(1)\ndef get():\n    n[0] += 1\n    return p\nget().x += 4\nprint(p, n)", "P(x=5) [1]\n"},
		{"print(int(2.9), int(-2.9), int(true), int(-9223372036854775807.0 - 1))", "2 -2 1 -9223372036854775808\n"},
		{"print(not (1 in [1,2]), 3 not in [1, 2], \"ell\" in \"hello\")", "false true true\n"},
	}
	for _, c := range cases {
		got, err := runSrc(t, c.src)
		if err != nil {
			t.Errorf("%s\nerror: %v", c.src, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s\ngot  %q\nwant %q", c.src, got, c.want)
		}
	}
}

func TestRuntimeErrors(t *testing.T) {
	cases := map[string]string{
		"print(1 / 0)":                            "division by zero",
		"print([1][3])":                           "out of range",
		"print({}[\"k\"])":                        "is not in the map",
		"print(9223372036854775807 + 1)":          "integer overflow",
		"if 1: print(1)":                          "must be true or false",
		"def f(a: int):\n    pass\nf(\"x\")":      "expects a to be int",
		"def f() -> int:\n    return \"x\"\nf()":  "should return int",
		"def f(): return f()\nf()":                "too much recursion",
		"print(nope)":                             "'nope' is not defined",
		"Fs = 1":                                  "built-in service name",
		"def f(a):\n    pass\nf()":                "takes 1 argument but got 0",
		"print(int(9223372036854775807.0))":       "can't turn 9.223372036854776e+18 into an int",
		"def f(x):\n    return x()\nf(5)":         "an int can't be called like a function",
		"def f(x):\n    for i in x: pass\nf(nil)": "can't loop over nil",
	}
	for src, want := range cases {
		_, err := runSrc(t, src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\ngot %v, want error containing %q", src, err, want)
		}
	}
}

func TestErrorsFlowThroughQuestionMark(t *testing.T) {
	src := `
def inner(x) fails Bad:
    if x < 0: fail Bad("negative {x}")
    return x * 2

def outer(x) fails Bad:
    return inner(x)? + 1

print(outer(5) ?? 0)
print(outer(-1) ?? 0)
r = try outer(-3)
print(r.name, r.message)
`
	got, err := runSrc(t, src)
	if err != nil {
		t.Fatal(err)
	}
	if got != "11\n0\nBad negative -3\n" {
		t.Errorf("got %q", got)
	}
}

func TestUnhandledErrorAtTop(t *testing.T) {
	_, err := runSrc(t, "x = parse_int(\"no\")?\n")
	if err == nil || !strings.Contains(err.Error(), "Malformed") {
		t.Errorf("got %v", err)
	}
}

func runTests(t *testing.T, src string) []TestResult { return propResults(t, src, 0) }

func TestServicesAndLayers(t *testing.T) {
	src := `
def save(name, text) needs Fs:
    Fs.write_text(name, text) ?? nil

def load(name) -> str needs Fs:
    return Fs.read_text(name) ?? "missing"

test "memfs starts empty and keeps writes inside the block":
    provide MemFs:
        assert load("a.txt") == "missing"
        save("a.txt", "hi")
        assert load("a.txt") == "hi"
        assert Fs.exists("a.txt")
    provide MemFs:
        assert load("a.txt") == "missing"

test "fixed clock and seeded random are repeatable":
    provide FixedClock(1000), SeededRandom(7):
        assert Clock.now() == 1000
        Clock.sleep(250)
        assert Clock.now() == 1250
        a = Random.int(1, 100)
        provide SeededRandom(7):
            assert Random.int(1, 100) == a

test "fake env":
    provide FakeEnv({"HOME": "/home/ada"}):
        assert Env.get("HOME") == "/home/ada"
        assert Env.get("NOPE") == nil

test "no layer means a clear error":
    Clock.now()

test "a failing assert shows both sides":
    assert 1 + 1 == 3
`
	res := runTests(t, src)
	want := []bool{true, true, true, false, false}
	if len(res) != len(want) {
		t.Fatalf("got %d results", len(res))
	}
	for i, r := range res {
		if r.Passed != want[i] {
			t.Errorf("test %q passed=%v want %v (%v)", r.Name, r.Passed, want[i], r.Err)
		}
	}
	if !strings.Contains(res[3].Err.Error(), "Clock isn't provided here") {
		t.Errorf("got %v", res[3].Err)
	}
	if !strings.Contains(res[4].Err.Error(), "2 == 3 is false") {
		t.Errorf("got %v", res[4].Err)
	}
}

// A fake that behaves differently from the real thing hides bugs, so the same
// calls must go the same way in memory and on the disk.
func TestMemFsActsLikeTheDisk(t *testing.T) {
	calls := `
    def name(r) -> str:
        if is_error(r): return r.name
        return "{r}"
    print(name(try Fs.write_text("DIR/notes/a.txt", "one")), name(try Fs.append_text("DIR/notes/a.txt", "two")))
    for p in ["DIR/notes/a.txt", "DIR/notes", "DIR/notes/", "DIR/none", "DIR/note", "."]:
        print(p, Fs.exists(p), name(try Fs.read_text(p)), name(try Fs.list(p)).contains("a.txt"))
    for p in ["DIR/notes", "DIR/none", "DIR/notes/a.txt", "DIR/notes/a.txt"]:
        print(p, name(try Fs.delete(p)))
    print(name(try Fs.write_text("DIR/notes", "x")), name(try Fs.append_text(".", "x")))
`
	// On the disk a folder stays when it is empty, so keep a file in it.
	dir := filepath.ToSlash(t.TempDir())
	if err := os.Mkdir(dir+"/notes", 0o755); err != nil {
		t.Fatal(err)
	}
	keep := "    Fs.write_text(\"DIR/notes/keep.txt\", \"\") ?? nil"
	outputs := map[string]string{}
	for _, layer := range []string{"RealFs", "MemFs"} {
		src := strings.ReplaceAll("provide "+layer+":\n"+keep+calls, "DIR", dir)
		out, err := runSrc(t, src)
		if err != nil {
			t.Fatalf("%s: %v", layer, err)
		}
		outputs[layer] = out
	}
	if outputs["RealFs"] != outputs["MemFs"] {
		t.Errorf("on the disk:\n%s\nin memory:\n%s", outputs["RealFs"], outputs["MemFs"])
	}
	if !strings.Contains(outputs["MemFs"], "/notes true IoError true") {
		t.Errorf("folders are missing in:\n%s", outputs["MemFs"])
	}
}

func TestBuiltinListMatchesChecker(t *testing.T) {
	got := map[string]bool{}
	for name := range builtins() {
		got[name] = true
	}
	for _, name := range check.Builtins {
		if !got[name] {
			t.Errorf("checker knows %q but the interpreter doesn't define it", name)
		}
		delete(got, name)
	}
	for name := range got {
		t.Errorf("interpreter defines %q but check.Builtins doesn't list it", name)
	}
}

func TestUserServicesRun(t *testing.T) {
	src := `
service Counter:
    def bump() -> int
    def total() -> int

layer MemCounter(start: int) for Counter:
    box = {"n": start}
    def bump() -> int:
        box["n"] = box["n"] + 1
        return box["n"]
    def total() -> int:
        return box["n"]

def bump_twice() -> int needs Counter:
    Counter.bump()
    return Counter.bump()

test "each provide gets a fresh layer":
    provide MemCounter(10) as c:
        assert bump_twice() == 12
        assert c.box["n"] == 12
    provide MemCounter(0):
        assert Counter.total() == 0

test "inner provide wins, outer comes back":
    provide MemCounter(1):
        provide MemCounter(100):
            assert Counter.total() == 100
        assert Counter.total() == 1

test "missing layer":
    Counter.total()
`
	res := runTests(t, src)
	want := []bool{true, true, false}
	for i, r := range res {
		if r.Passed != want[i] {
			t.Errorf("%q passed=%v want %v (%v)", r.Name, r.Passed, want[i], r.Err)
		}
	}
	if !strings.Contains(res[2].Err.Error(), "Counter isn't provided here") {
		t.Errorf("got %v", res[2].Err)
	}
}

func TestStructsAndMatch(t *testing.T) {
	got, err := runSrc(t, `
struct P:
    x: int
    y: int = 5
    tags: list = []

a = P(1)
b = P(x=1, y=5)
print(a, a == b, a.y)
a.y += 1
a.tags.push("t")
print(a.y, P(2).tags)

def kind(v):
    match v:
        case P(x=0):
            return "x zero"
        case P(x, y) if x > y:
            return "x big {x}"
        case P():
            return "a P"
        case 1 | 2:
            return "one or two"
        case -1:
            return "minus one"
        case "s":
            return "s"
        case Oops:
            return "oops"
        case n:
            return "other {n}"
    return "nothing"

def boom() fails Oops:
    fail Oops

for v in [P(0), P(9, 1), P(1), 2, -1, "s", 7]:
    print(kind(v))
print(kind(try boom()))

def area(w, h):
    return w * h
print(area(h=2, w=3))
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `P(x=1, y=5, tags=[]) true 5
6 []
x zero
x big 9
a P
one or two
minus one
s
other 7
oops
6
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestStructErrors(t *testing.T) {
	cases := map[string]string{
		"struct P:\n    x: int\nP(\"a\")":              "field 'x' should be int",
		"struct P:\n    x: int\np = P(1)\np.x = \"a\"": "field 'x' should be int",
		"struct P:\n    x: int\nprint(P(1).z)":         "P has no field 'z'",
		"struct P:\n    x: int\nP()":                   "P needs a value for 'x'",
		"def f(a: P):\n    pass\nf(1)":                 "expects a to be P",
	}
	for src, want := range cases {
		_, err := runSrc(t, src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\ngot %v, want %q", src, err, want)
		}
	}
}
