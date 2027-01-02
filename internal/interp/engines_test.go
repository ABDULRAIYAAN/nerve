package interp

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/bytecode"
	"github.com/ABDULRAIYAAN/nerve/internal/loader"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

// The tree-walker says what a program means, and the VM must agree with it on
// everything a user can see: output, errors and where they point, test
// results, and the steps counted for the playground's limit.

// outcome is everything one run produced.
type outcome struct {
	out     string
	err     error
	results []TestResult
	steps   int
	turns   []Turn // the last ones
}

func (o outcome) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "output:\n%serror: %s\nsteps: %d\nturns: %v\n", o.out, errText(o.err), o.steps, o.turns)
	for _, r := range o.results {
		fmt.Fprintf(&b, "test %q passed=%v cases=%d orders=%d err=%s\n", r.Name, r.Passed, r.Cases, r.Orders, errText(r.Err))
	}
	return b.String()
}

// errText is the whole error, positions included.
func errText(err error) string {
	switch e := err.(type) {
	case nil:
		return "none"
	case *AssertError:
		return fmt.Sprintf("%s at %s", e.Error(), e.At)
	case *PropertyFailure:
		return fmt.Sprintf("case %d/%d seed %d: %s, from %s in %d, turns %v: %s", e.Case, e.Cases, e.Seed, e.Input, e.Original, e.Shrinks, e.Turns, errText(e.Err))
	case *OrderFailure:
		return fmt.Sprintf("order %d/%d seed %d, turns %v: %s", e.Order, e.Orders, e.Seed, e.Turns, errText(e.Err))
	}
	return err.Error()
}

// job is a program to run on an engine.
type job struct {
	prog     *ast.Program
	mods     map[string]*ast.Program
	tests    bool // run its tests instead of the program
	seed     int64
	cases    int
	maxSteps int
	order    int64 // when not 0, mixes the turns of branches
}

const manySteps = 50_000_000 // counts steps without getting in the way

func (j job) on(in *Interp, out *bytes.Buffer) outcome {
	in.Modules, in.Seed, in.Cases, in.MaxSteps = j.mods, j.seed, j.cases, j.maxSteps
	if in.MaxSteps == 0 {
		in.MaxSteps = manySteps
	}
	var o outcome
	if j.tests {
		o.results, o.err = in.RunTests(j.prog, "")
	} else {
		in.ProvideReal()
		in.order = order{mix: j.order != 0, seed: j.order, keep: true}
		o.err = in.Run(j.prog)
	}
	o.out, o.steps, o.turns = out.String(), in.steps, in.order.turns
	return o
}

// both runs a job on both engines, fails the test if they differ, and
// returns what they agreed on.
func (j job) both(t *testing.T) outcome {
	t.Helper()
	progs := []*ast.Program{j.prog}
	for _, m := range j.mods {
		progs = append(progs, m)
	}
	for _, p := range progs {
		if err := bytecode.VerifyProgram(bytecode.Compile(p)); err != nil {
			t.Fatal(err)
		}
	}
	var treeOut, vmOut bytes.Buffer
	tree := j.on(New(&treeOut), &treeOut)
	in := NewVM(&vmOut)
	vm := j.on(in, &vmOut)
	if tree.String() != vm.String() {
		t.Fatalf("the engines disagree\n--- tree-walker\n%s\n--- vm\n%s", tree, vm)
	}
	if len(in.vm.frames) != 0 || in.vm.sp != 0 {
		t.Fatalf("the vm left %d frames and %d values behind", len(in.vm.frames), in.vm.sp)
	}
	return tree
}

func mustParse(t testing.TB, src string) *ast.Program {
	t.Helper()
	prog, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, src)
	}
	return prog
}

func TestEnginesAgreeOnExamples(t *testing.T) {
	count := 0
	for _, dir := range []string{"../../examples", "../../bench", "../types/testdata"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, ".nrv") {
				return err
			}
			pr, p := loader.Load(path)
			if p != nil {
				t.Fatal(p.Err)
			}
			count++
			t.Run(filepath.Base(path), func(t *testing.T) {
				job{prog: pr.Main.Prog, mods: pr.Programs()}.both(t)
				for seed := int64(1); seed <= 5; seed++ {
					o := job{prog: pr.Main.Prog, mods: pr.Programs(), tests: true, seed: seed}.both(t)
					if dir == "../types/testdata" {
						continue
					}
					if o.err != nil {
						t.Error(o.err)
					}
					for _, r := range o.results {
						if !r.Passed {
							t.Errorf("%s: %v", r.Name, r.Err)
						}
					}
				}
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if count < 12 {
		t.Errorf("only found %d programs", count)
	}
}

// Small programs aimed at the places where the engines work differently
// inside: where variables live, what is on the stack, and how code is left.
var trickyPrograms = map[string]string{
	"contains itself":       "struct P:\n    a: any\nxs = [1]\nxs.push(xs)\nm = {\"m\": xs}\nm[\"me\"] = m\np = P(nil)\np.a = [p, p, p]\nprint(xs, m, p, [xs, xs])",
	"equals itself":         "def make():\n    xs = [1]\n    xs.push(xs)\n    return [xs, xs]\nprint(make() == make(), make() == [1], make() != make())\nprint(make() < make())",
	"deep and equal":        "a = []\nb = []\nc = [1]\nfor i in range(200000):\n    a = [a]\n    b = [b]\n    c = [c]\nprint(a == b, a == c)",
	"smallest int":          "x = -9223372036854775808\nprint(x, x + 1, [-9223372036854775808])\nmatch x:\n    case -9223372036854775808: print(\"smallest\")\nprint(-x)",
	"text that is too long": "s = \"a\" * 10000000\nprint(len(s))\ns * 10000000",
	"replace too much":      "s = \"a\" * 10000000\nprint(s.replace(\"a\", \"b\") == \"b\" * 10000000)\ns.replace(\"a\", s)",
	"join too much":         "s = \"a\" * 10000000\nprint(len([\"\"].join(s)), [\"a\", 2].join(\"-\"))\nrange(1000).join(s)",
	"layer starts itself":   "service S:\n    def go()\nlayer L for S:\n    provide L:\n        x = 1\n    def go():\n        pass\nprovide L:\n    pass",
	"layer through a call":  "service S:\n    def go()\ndef f():\n    provide L:\n        return 1\nlayer L for S:\n    x = f()\n    def go():\n        pass\nprovide L:\n    pass",
	"read before assign":    "x = 1\ndef f():\n    print(x)\n    x = 2\n    print(x)\nf()\nprint(x)",
	"maybe assigned":        "x = \"out\"\ndef f(b):\n    if b:\n        x = \"in\"\n    return x\nprint(f(true), f(false))",
	"never assigned":        "def f(b):\n    if b:\n        y = 1\n    return y\nprint(f(true))\nprint(f(false))",
	"captured, never set":   "def f():\n    def g():\n        return y\n    if false: y = 1\n    return g()\nf()",
	"cell, never set":       "def f():\n    if false: y = 1\n    g = lambda: y\n    print(y)\nf()",
	"reserved service":      "service Fs:\n    def go()",
	"reserved layer":        "service S:\n    def go()\nlayer MemFs for S:\n    def go():\n        pass",
	"map parameter":         "def f(m: map) -> map:\n    return m\nprint(f({1: 2}))\nf([])",
	"import nothing":        "import ghost",
	"closures share":        "def make():\n    n = 0\n    def get():\n        return n\n    n = 5\n    return get\nprint(make()())",
	"closure before assign": "n = \"top\"\ndef make():\n    def get():\n        return n\n    a = get()\n    n = 5\n    return [a, get()]\nprint(make())",
	"inner assign is local": "def make():\n    n = 1\n    def set():\n        n = 2\n        return n\n    return [set(), n]\nprint(make())",
	"three levels":          "def a(x):\n    y = x + 1\n    def b():\n        z = y * 2\n        return lambda q: [x, y, z, q]\n    return b()\nprint(a(1)(9))",
	"captured param":        "def f(x):\n    g = lambda: x\n    x += 1\n    return g()\nprint(f(1))",
	"loop variable":         "def f():\n    fs = []\n    for i in range(3):\n        fs.push(lambda: i)\n    return fs.map(lambda g: g())\nprint(f())",
	"recursive inner":       "def f(n):\n    def fact(k):\n        if k < 2: return 1\n        return k * fact(k - 1)\n    return fact(n)\nprint(f(10))",
	"return in loop":        "def f(xs):\n    for a in xs:\n        for b in xs:\n            if a + b == 5: return [a, b]\n    return nil\nprint(f([1, 2, 3]), f([9]))",
	"break in provide":      "service S:\n    def n() -> int\nlayer L(v: int) for S:\n    def n() -> int:\n        return v\nprovide L(1):\n    for i in range(5):\n        provide L(2):\n            if i == 1: continue\n            if i == 3: break\n            print(i, S.n())\n        print(S.n())\n    print(S.n())",
	"return in provide":     "service S:\n    def n() -> int\nlayer L(v: int) for S:\n    def n() -> int:\n        return v\ndef f():\n    provide L(2):\n        return S.n()\nprovide L(1):\n    print(f(), S.n())",
	"error in provide":      "def f():\n    provide FixedClock(5):\n        a = parse_int(\"x\")?\n        print(a)\nprovide FixedClock(1):\n    print(try f(), Clock.now())",
	"layer changes list":    "service S:\n    def add(x)\nlayer L for S:\n    seen = []\n    n = 1\n    def add(x):\n        seen.push([x, n])\nprovide L as l:\n    S.add(1)\n    S.add(2)\n    l.seen.push(3)\n    print(l.seen, l.n)\n    print(l.nope)",
	"try in layer body":     "service S:\n    def n()\nlayer L for S:\n    v = parse_int(\"x\")?\n    def n():\n        return v\ndef f():\n    provide L:\n        return S.n()\nprint(try f())",
	"try in field default":  "struct P:\n    n: int = parse_int(\"x\")?\ndef f():\n    return P()\nprint(try f())\nP()",
	"fresh defaults":        "struct P:\n    xs: list = [1]\na = P()\na.xs.push(2)\nprint(a, P())",
	"compound order":        "log = []\ndef v(x):\n    log.push(x)\n    return x\nxs = [1, 2]\nm = {\"a\": 1}\nxs[v(0)] += v(10)\nm[\"a\"] *= v(3)\nprint(xs, m, log)",
	"compound undefined":    "def f():\n    q += 1\nf()",
	"strings mid-change":    "xs = [1, 2]\nprint(\"{xs} {xs.pop()} {xs}\")",
	"match partial":         "struct P:\n    a: any\n    b: any\na = \"kept\"\nb = \"kept\"\nmatch P(1, 2):\n    case P(a, 9):\n        print(\"no\")\n    case P(7, b) | P(a, 2):\n        print(\"or\")\nprint(a, b)",
	"match nested":          "struct P:\n    a: any\n    b: any\ndef f(v):\n    match v:\n        case P(P(x, _), b=y) if x > y: return [\"gt\", x, y]\n        case P(P(1 | 2, x), 3): return [\"small\", x]\n        case P(a=nil, b=false): return \"nil\"\n        case \"s\" | -1 | 2.5: return \"lit\"\n        case x: return x\n    return \"none\"\nfor v in [P(P(5, 0), 1), P(P(2, \"k\"), 3), P(nil, false), \"s\", -1, 2.5, 7, P(0, 0)]: print(f(v))\nprint(f(try parse_int(\"x\")))",
	"match in loop":         "for i in range(6):\n    match i % 3:\n        case 0: continue\n        case 1 if i > 3: break\n        case n: print(i, n)\nprint(i)",
	"match too many":        "struct P:\n    a: int\nmatch P(1):\n    case P(a, b): print(a)",
	"match no field":        "struct P:\n    a: int\nmatch P(1):\n    case P(zz=_): print(1)",
	"guard not bool":        "match 1:\n    case n if n: print(n)",
	"range is renamed":      "def range(n):\n    return [n, n]\nfor i in range(4): print(i)",
	"range shadowed":        "def f(range):\n    for i in range(2): print(i)\nf(lambda n: \"ab\")",
	"range errors":          "for i in range(1, 2, 0): print(i)",
	"range needs ints":      "for i in range(\"3\"): print(i)",
	"range steps":           "for i in range(10, 0, -3): print(i)\nfor i in range(0, 10, 4): print(i)\nfor i in range(5, 5): print(i)",
	"range edges":           "for i in range(9223372036854775805, 9223372036854775807): print(i)\nprint(range(-9223372036854775807, 9223372036854775807))",
	"loop over change":      "xs = [1, 2, 3]\nfor x in xs:\n    xs.push(x * 10)\nprint(xs)",
	"loop over map and str": "for k in {\"a\": 1, 2: 3}: print(k)\nfor c in \"héy\": print(c)\nfor z in 5: print(z)",
	"and or":                "def t(x):\n    print(\"saw\", x)\n    return x\nprint(t(false) and t(true), t(true) or t(false), t(true) and t(true))\nprint(t(true) and t(1))",
	"and left":              "print(1 and true)",
	"or right":              "print(false or nil)",
	"coalesce":              "print(nil ?? 1, false ?? 1, parse_int(\"x\") ?? nil ?? 3)",
	"named args":            "def f(a, b, c):\n    return [a, b, c]\nprint(f(1, c=3, b=2), f(c=1, b=2, a=3))\nf(1, a=2, b=3)",
	"named args missing":    "def f(a, b):\n    return a\nf(a=1)",
	"named args on builtin": "print(len(x=1))",
	"named args unknown":    "def f(a):\n    return a\nf(z=1)",
	"call an error":         "parse_int(\"x\")(1)",
	"call an int":           "x = 5\nx(1)",
	"bad attr before args":  "def boom():\n    print(\"ran\")\n    return 1\nx = 5\nx.push(boom())",
	"list field push":       "struct P:\n    push: any\np = P([1])\nprint(p.push[0])\np.push(2)",
	"push an error":         "xs = []\nxs.push(parse_int(\"x\"))",
	"pop empty":             "xs = []\nxs.pop()",
	"fast methods":          "xs = [1, 2.0]\nprint(xs.contains(2), xs.pop(), xs.contains(2), {1: \"a\"}.get(1.0), {}.get(1), {}.get(1, 2), {1: 2}.contains(1), \"abc\".contains(\"b\"))\nxs.push()",
	"method values":         "xs = []\nadd = xs.push\nadd(1)\nadd(2)\nprint(xs, add)",
	"map with errors":       "print([\"1\", \"x\"].map(parse_int).map(is_error), [\"1\", \"x\"].map(lambda s: parse_int(s)?))",
	"error escapes each":    "def f(x):\n    return 1 / x\n[1, 0].each(f)",
	"deep recursion":        "def f(n):\n    return f(n + 1)\nf(0)",
	"deep through map":      "def f(n):\n    return [n + 1].map(f)[0]\nf(0)",
	"default of itself":     "struct P:\n    x: any = P()\nP()",
	"deep with names":       "def f(n, m):\n    if n == 0: return m\n    return f(m=m + 1, n=n - 1)\nprint(f(5000, 0))\nf(m=1, n=\"x\")",
	"deep but fine":         "def f(n):\n    if n == 0: return 0\n    return 1 + f(n - 1)\nprint(f(9000))",
	"type errors":           "def f(a: int) -> str:\n    return a\nprint(f(1))",
	"param types":           "def f(a: list[int], b: float):\n    return b\nprint(f([1], 2))\nf([\"a\"], 1)",
	"return nothing":        "def f() -> int:\n    pass\nf()",
	"map keys":              "m = {1: \"a\", 1.0: \"b\", nil: \"c\"}\nprint(m, m[1])\nprint({[1]: 2})",
	"set bad key":           "m = {}\nm[[1]] = 2",
	"set on str":            "s = \"abc\"\ns[0] = \"x\"",
	"set field on int":      "x = 1\nx.y = 2",
	"field type":            "struct P:\n    a: int\np = P(1)\np.a += 1.5",
	"negate":                "print(-(1), -2.5, not true, -0.0, 0.0)\nprint(-\"x\")",
	"not an int":            "print(not 1)",
	"negate an error":       "print(-parse_int(\"x\"))",
	"overflows":             "a = 9223372036854775807\nprint(a - 1, a / 2, a % 10, -a - 1)\nprint(a * 2)",
	"min times minus one":   "a = -9223372036854775807 - 1\nprint(a / 1, a % -1)\nprint(a * -1)",
	"divide signs":          "print(-7 / 2, 7 / -2, -7 % 3, 7 % -3, 7.5 % 2)\nprint(1 % 0)",
	"assert both":           "assert [1] == [2], \"lists {1 + 1}\"",
	"assert only message":   "assert false, \"given\"",
	"assert not bool":       "assert 5",
	"assert in":             "assert 1 in [1]\nassert 3 in [1, 2]",
	"assert incomparable":   "assert 1 < \"a\"",
	"statement error":       "parse_int(\"x\")",
	"fail at top":           "print(1)\nfail Oops(\"top {1}\")",
	"return at top":         "print(1)\nreturn 5\nprint(2)",
	"reserved names":        "MemFs = print(\"first\")",
	"unknown layer":         "provide Nope:\n    pass",
	"two layers":            "provide MemFs, MemFs:\n    pass",
	"layer arg type":        "provide FixedClock(\"x\"):\n    pass",
	"service missing":       "service S:\n    def go(x: int)\nS.go(1)",
	"service arg type":      "service S:\n    def go(x: int)\nlayer L for S:\n    def go(x):\n        return x\nprovide L:\n    print(S.go(2))\n    S.go(\"a\")",
	"no such operation":     "service S:\n    def go(x: int)\nS.stop()",
	"layer misses method":   "service S:\n    def go(x: int)\nlayer L for S:\n    x = 1\nprovide L:\n    pass",
	"top level functions":   "def a():\n    return b()\ndef b():\n    return \"b1\"\nprint(a())\ndef b():\n    return \"b2\"\nprint(a())",
	"builtin replaced":      "len = lambda x: \"mine\"\ndef f():\n    return len([1])\nprint(f())",
	"assert in function":    "def f():\n    assert 1 == 2\nf()",

	// Branches share the variables around them, which the VM keeps in a
	// different place than other variables.
	"branch sets variables":   "def f(a):\n    b = 1\n    parallel:\n        a = 10\n        b += 1\n        c = a\n    return [a, b, c]\nprint(f(5))",
	"branch at top level":     "x = 1\nparallel:\n    x = 2\n    y = 3\nprint(x, y)",
	"branch never set":        "def f():\n    race:\n        pass\n        y = 1\n    return y\ny = \"out\"\nprint(f())",
	"branch not defined":      "def f():\n    parallel:\n        print(zz)\nf()",
	"branch in branch":        "def f(a):\n    parallel:\n        do:\n            race:\n                a += 1\n                a += 10\n        b = a\n    return [a, b]\nprint(f(1))",
	"branch captures":         "def f(n):\n    fs = []\n    parallel:\n        fs.push(lambda: n)\n        do:\n            def g():\n                return n * 2\n            fs.push(g)\n    n = 5\n    return fs.map(lambda h: h())\nprint(f(1))",
	"branch in closure":       "def f(n):\n    def g(k):\n        parallel:\n            a = n + k\n            b = n * k\n        return [a, b]\n    return g(3)\nprint(f(4))",
	"branch in loop":          "def f():\n    out = []\n    for i in range(4):\n        parallel:\n            out.push(i)\n            out.push(i * 10)\n        if i == 2: break\n    return out\nprint(f())",
	"loop in branch":          "def f():\n    t = 0\n    parallel:\n        for i in range(5):\n            if i == 3: break\n            t += i\n        for k in [1, 2]:\n            if k == 1: continue\n            t += k * 100\n    return [t, i, k]\nprint(f())",
	"break out of branch":     "for i in range(2):\n    parallel:\n        break\n        print(i)",
	"return from branch":      "def f():\n    parallel:\n        return 1\n        print(\"never\")\n    return 2\nprint(f())",
	"return nothing branch":   "def f():\n    race:\n        return\n    return 2\nprint(f())",
	"return type of branch":   "def f() -> int:\n    race:\n        return \"x\"\nf()",
	"return from test level":  "race:\n    return 1\nprint(\"never\")",
	"fail in branch":          "def f(x):\n    parallel:\n        x += 1\n        fail Bad(\"{x}\")\n    return x\nprint(f(1) ?? \"failed\")\nf(1)",
	"try in branch":           "def f():\n    parallel:\n        a = parse_int(\"1\")?\n        b = parse_int(\"z\")?\n    return a + b\nr = try f()\nprint(r.name)",
	"unhandled in branch":     "race:\n    parse_int(\"x\")",
	"crash in branch":         "def f(x):\n    parallel:\n        print(1)\n        print(1 / x)\n        print(3)\nf(0)",
	"assert in branch":        "parallel:\n    assert 1 == 2, \"no\"",
	"match in branch":         "struct P:\n    a: any\n    b: any\ndef f(p):\n    parallel:\n        match p:\n            case P(x, 2) | P(2, x): x += 1\n        match p:\n            case P(a=y) if y > 0: z = y\n    return [x, y, z]\nprint(f(P(1, 2)), f(P(2, 1)))",
	"provide in branch":       "service S:\n    def n() -> int\nlayer L(v) for S:\n    got = []\n    def n() -> int:\n        got.push(v)\n        return v\ndef f():\n    provide L(1):\n        parallel:\n            provide L(2) as l:\n                a = S.n() + S.n()\n            b = S.n()\n        c = S.n()\n    return [a, b, c, l.got]\nprint(f())",
	"provide left by branch":  "service S:\n    def n() -> int\nlayer L(v) for S:\n    def n() -> int:\n        return v\ndef f():\n    race:\n        provide L(2):\n            return S.n()\n        provide L(3):\n            return S.n()\nprovide L(1):\n    print(f(), S.n())",
	"operands across turns":   "provide FixedClock(0):\n    a = 1\n    parallel:\n        do:\n            b = [a, Clock.now(), a]\n            a += 1 + Clock.now()\n            s = \"{a} {Clock.now()} {a}\"\n        for i in range(5):\n            Clock.now()\n            a = a * 2\n    print(a, b, s)",
	"turns in map":            "provide FixedClock(0):\n    log = []\n    parallel:\n        [1, 2, 3].each(lambda x: log.push([x, Clock.now()]))\n        [4, 5, 6].map(lambda x: log.push([x, Clock.now()]))\n    print(log)",
	"cancelled in map":        "provide FixedClock(0):\n    log = []\n    race:\n        [30, 30, 30].each(lambda x: log.push([x, Clock.sleep(x)]))\n        Clock.sleep(70)\n    print(log, Clock.now())",
	"cancelled deep":          "def f(n):\n    if n == 0:\n        Clock.sleep(100)\n        print(\"never\")\n        return 0\n    return 1 + f(n - 1)\nprovide FixedClock(0):\n    race:\n        f(50)\n        parallel:\n            f(3)\n            f(4)\n        Clock.sleep(5)\n    print(Clock.now())",
	"branches of branches":    "def f(n):\n    if n == 0: return 1\n    parallel:\n        a = f(n - 1)\n        b = f(n - 1)\n    return a + b + Clock.now() - Clock.now()\nprovide FixedClock(0):\n    print(f(7))",
	"too many branches":       "def f():\n    parallel:\n        f()\n        f()\nf()",
	"deep branches":           "def f(n):\n    parallel:\n        f(n + 1)\nf(0)",
	"empty pass branch":       "parallel:\n    pass\nprint(\"ok\")",
	"layer state in branches": "service S:\n    def next() -> int\nlayer L for S:\n    box = [0]\n    def next() -> int:\n        box[0] += 1\n        return box[0]\nprovide L:\n    parallel:\n        a = [S.next(), S.next()]\n        b = [S.next(), S.next()]\n    print(a, b)",
}

func TestEnginesAgreeOnTrickyPrograms(t *testing.T) {
	for name, src := range trickyPrograms {
		t.Run(name, func(t *testing.T) {
			job{prog: mustParse(t, src)}.both(t)
			if strings.Contains(src, "race:") || strings.Contains(src, "parallel:") {
				seeds := int64(20)
				if strings.Contains(name, "too many") || strings.Contains(name, "deep") {
					seeds = 1 // these start thousands of branches
				}
				for seed := int64(1); seed <= seeds; seed++ {
					job{prog: mustParse(t, src), order: seed}.both(t)
				}
			}
		})
	}
}

func TestEnginesAgreeOnModules(t *testing.T) {
	files := map[string]string{
		"a": "print(\"loading a\")\nn = 1\ndef bump():\n    return n + 1\nstruct P:\n    v: int = n\n",
		"b": "import a\nn = a.n + 10\ndef both():\n    return [n, a.bump()]\n",
		"c": "import d\n",
		"d": "import c\n",
		"e": "fail Oops(\"in e\")\n",
		"f": "x = 1 / 0\n",
	}
	for _, main := range []string{
		"import a\nimport b\nfrom b import both, n\nprint(both(), n, a.P(), a)\nn = 7\nprint(b.n, both())",
		"from a import nope",
		"import a\na.nope()",
		"import c",
		"import e",
		"import f",
	} {
		runModules(t, main, files)
	}
}

// EvalTop is what the REPL uses: names from earlier snippets stay known, and
// functions see later changes to them.
func TestEnginesAgreeOnSnippets(t *testing.T) {
	snippets := []string{
		"x = 1", "def f():\n    return x + y", "f()", "y = 2", "f()", "x = 10", "f()",
		"lambda: x", "try parse_int(\"q\")", "parse_int(\"q\")?", "1 / 0", "f()", "[x, y].map(lambda n: n + x)",
	}
	run := func(in *Interp) string {
		var log strings.Builder
		for _, src := range snippets {
			prog := mustParse(t, src)
			if e, ok := prog.Stmts[0].(*ast.ExprStmt); ok {
				v, err := in.EvalTop(e.X)
				fmt.Fprintf(&log, "%s => %s, %s\n", src, Repr(v), errText(err))
			} else {
				fmt.Fprintf(&log, "%s => %s\n", src, errText(in.Run(prog)))
			}
		}
		return log.String()
	}
	tree, vm := run(New(&bytes.Buffer{})), run(NewVM(&bytes.Buffer{}))
	if tree != vm {
		t.Errorf("the engines disagree\n--- tree-walker\n%s\n--- vm\n%s", tree, vm)
	}
	if !strings.Contains(tree, "f() => 3, none") || !strings.Contains(tree, "f() => 12, none") {
		t.Errorf("unexpected results:\n%s", tree)
	}
}

func TestEnginesAgreeOnTests(t *testing.T) {
	src := `
n = 1
def half(x: int) -> int:
    return x / 2
test "changes stay in the test":
    n = 50
    assert n == 50
test "and the next one starts over":
    assert n == 1
test "a test can return early":
    return
    assert false
test "a failing one":
    fail Oops("no")
test "an error passed up":
    x = parse_int("z")?
test "no services":
    print(Clock.now())
test "closures over inputs" for a in ints(0, 50), b in ints(0, 50):
    sum = lambda: a + b
    a += 1
    assert sum() == a + b
test "halving loses odd numbers" for x in ints(-1000, 1000), s in strs(4):
    assert half(x) * 2 == x, "x is {x}"
test "bad generator" for x in range(3):
    pass
test "broken generator" for x in ints(3, 1):
    pass
seen = []
def note(x) needs Clock:
    Clock.sleep(1)
    seen.push(x)
test "order matters":
    provide FixedClock(0):
        parallel:
            note(1)
            note(2)
        print("seen", seen)
        assert seen == [1, 2]
test "order doesn't matter":
    provide FixedClock(0):
        parallel:
            note(1)
            note(2)
        assert sorted(seen) == [1, 2]
test "order and inputs" for x in ints(0, 9):
    provide FixedClock(0):
        race:
            Clock.sleep(x)
            do:
                Clock.sleep(5)
                fail Slow("{x}")
`
	for seed := int64(0); seed < 10; seed++ {
		job{prog: mustParse(t, src), tests: true, seed: seed, cases: 60}.both(t)
	}
}

func TestEnginesStopAtTheSameStep(t *testing.T) {
	src := "def f(n):\n    if n == 0: return 0\n    return f(n - 1)\nwhile true:\n    for i in range(3):\n        f(i)\n"
	for max := 1; max < 40; max++ {
		o := job{prog: mustParse(t, src), maxSteps: max}.both(t)
		if o.err == nil || !strings.Contains(o.err.Error(), "stopped after") {
			t.Fatalf("max %d: %v", max, o.err)
		}
	}
}

// ---------- random programs ----------

// progGen writes random programs. Names come from a small pool used at every
// level, so functions shadow, capture and read each other's variables all the
// time. Most expressions have sensible types, so programs get far, but a few
// are wrong on purpose to compare errors too.
type progGen struct {
	r     *rand.Rand
	b     strings.Builder
	depth int // nesting of blocks
	loops int
	inDef int
}

func (g *progGen) pick(options ...string) string { return options[g.r.Intn(len(options))] }

func (g *progGen) chance(percent int) bool { return g.r.Intn(100) < percent }

func (g *progGen) line(format string, args ...any) {
	g.b.WriteString(strings.Repeat("    ", g.depth))
	fmt.Fprintf(&g.b, format, args...)
	g.b.WriteByte('\n')
}

func (g *progGen) intVar() string { return g.pick("a", "b", "c", "d") }

func (g *progGen) intExpr(n int) string {
	if g.chance(1) {
		return g.pick("\"oops\"", "nil", "xs", "ghost", "parse_int(\"bad\")", "true")
	}
	if n <= 0 || g.chance(30) {
		if g.chance(40) {
			return fmt.Sprint(g.r.Intn(12) - 2)
		}
		return g.intVar()
	}
	n--
	switch g.r.Intn(13) {
	case 0, 1, 2:
		return fmt.Sprintf("%s %s %s", g.intExpr(n), g.pick("+", "-"), g.intExpr(n))
	case 3:
		return fmt.Sprintf("(%s * %s) %% 97", g.intExpr(n), g.intExpr(n))
	case 4:
		return fmt.Sprintf("(%s) / %d", g.intExpr(n), g.r.Intn(5))
	case 5:
		return fmt.Sprintf("(%s ?? %s)", g.pick("parse_int(s)", "m.get(\"k\")", "f1("+g.intExpr(n)+", 1)", "nil", "try f2(1)"), g.intExpr(n))
	case 6:
		return "len(" + g.pick("xs", "s", "m", g.listExpr(n)) + ")"
	case 7:
		return fmt.Sprintf("(%s(%s, %s) ?? %s)", g.pick("f1", "h"), g.intExpr(n), g.intExpr(n), g.intExpr(n))
	case 8:
		return fmt.Sprintf("(f2(%s) ?? 0)", g.intExpr(n))
	case 9:
		return fmt.Sprintf("sum(%s)", g.listExpr(n))
	case 10:
		return fmt.Sprintf("(lambda %s: %s)(%s)", g.pick("a", "b", "z"), g.intExpr(n), g.intExpr(n))
	case 11:
		return g.pick("p.x", "p.y", "S.next()", "-a", "-(b)")
	default:
		return fmt.Sprintf("(%s)", g.intExpr(n))
	}
}

func (g *progGen) boolExpr(n int) string {
	if g.chance(1) {
		return g.intVar()
	}
	switch g.r.Intn(8) {
	case 0:
		return fmt.Sprintf("(%s and %s)", g.boolExpr(n-1), g.boolExpr(n-1))
	case 1:
		return fmt.Sprintf("(%s or %s)", g.boolExpr(n-1), g.boolExpr(n-1))
	case 2:
		return fmt.Sprintf("not (%s)", g.boolExpr(n-1))
	case 3:
		return fmt.Sprintf("%s in %s", g.intVar(), g.listExpr(n-1))
	case 4:
		return g.pick("is_error(try f2(a))", "s == \"\"", "xs.contains(b)", "p == P(a)", "xs == [a]")
	default:
		return fmt.Sprintf("%s %s %s", g.intExpr(n-1), g.pick("<", "<=", ">", ">=", "==", "!="), g.intExpr(n-1))
	}
}

func (g *progGen) listExpr(n int) string {
	if n <= 0 || g.chance(40) {
		return "xs"
	}
	switch g.r.Intn(5) {
	case 0:
		return fmt.Sprintf("[%s, %s]", g.intExpr(n-1), g.intExpr(n-1))
	case 1:
		return fmt.Sprintf("xs.map(lambda %s: %s)", g.pick("a", "q"), g.intExpr(n-1))
	case 2:
		return fmt.Sprintf("xs.filter(lambda %s: %s)", g.pick("b", "q"), g.boolExpr(n-1))
	case 3:
		return fmt.Sprintf("range(%d)", g.r.Intn(4))
	default:
		return "xs.slice(0, 3)"
	}
}

func (g *progGen) block(n int) {
	g.depth++
	for i := 1 + g.r.Intn(3); i > 0; i-- {
		g.stmt(n - 1)
	}
	g.depth--
}

func (g *progGen) stmt(n int) {
	kind := g.r.Intn(25)
	if n <= 0 {
		kind = g.r.Intn(9)
	}
	switch kind {
	case 0, 1, 2:
		g.line("%s %s %s", g.intVar(), g.pick("=", "=", "+=", "-="), g.intExpr(2))
	case 3:
		g.line("print(%s, \"{%s} {xs}\", s)", g.intExpr(2), g.pick("a", "b", "p", "m", "a + 1"))
	case 4:
		g.line("%s", g.pick("xs.push("+g.intExpr(1)+")", "xs = xs.slice(0, 4) + ["+g.intExpr(1)+"]", "xs = "+g.listExpr(1)+".slice(0, 5)"))
	case 5:
		g.line("%s", g.pick("s = \"{a}-{b}\"", "s = \"{c}\"", "s = s.slice(0, 5) + \"x\"", "m[\"k\"] = "+g.intExpr(1), "m[a % 3] = b"))
	case 6:
		g.line("%s", g.pick("p.x = "+g.intExpr(1), "p.y += "+g.intExpr(1), "p = P("+g.intExpr(1)+")", "p = P(y=a, x=b)"))
	case 7:
		if g.loops > 0 && g.chance(50) {
			g.line("if %s: %s", g.boolExpr(1), g.pick("break", "continue"))
		} else if g.inDef > 0 {
			g.line("if %s: %s", g.boolExpr(1), g.pick("return "+g.intExpr(2), "return", "fail Bad(\"{a}\")", "return f2(a)?"))
		} else {
			g.line("assert %s", g.pick("1 == 1", "a == a", "true", "is_error(nil) == false"))
		}
	case 8:
		g.line("if len(xs) > 0: xs[%s] %s %s", g.pick("0", "-1", "a % len(xs)"), g.pick("=", "+="), g.intExpr(1))
	case 9, 10:
		g.line("if %s:", g.boolExpr(2))
		g.block(n)
		if g.chance(40) {
			g.line("elif %s:", g.boolExpr(1))
			g.block(n)
		}
		if g.chance(50) {
			g.line("else:")
			g.block(n)
		}
	case 11, 12:
		g.line("for %s in %s:", g.intVar(), g.pick("range(3)", "range(a, b)", "xs", g.listExpr(2), "range(4, 0, -2)"))
		g.loops++
		g.block(n)
		g.loops--
	case 13:
		v := g.intVar()
		g.line("%s = 0", v)
		g.line("while %s < %d:", v, 1+g.r.Intn(4))
		g.loops++
		g.depth++
		g.line("%s += 1", v)
		g.depth--
		g.block(n)
		g.loops--
	case 14, 15, 16:
		// A new function, often inside another one.
		name := g.pick("f1", "h")
		g.line("def %s(%s):", name, g.pick("a, b", "b, z", "c, d", "x, y"))
		loops := g.loops
		g.loops = 0
		g.inDef++
		g.block(n)
		g.depth++
		g.line("return %s", g.pick(g.intExpr(2), g.intVar()))
		g.depth--
		g.inDef--
		g.loops = loops
	case 17, 18:
		g.line("match %s:", g.pick("a", "p", "b % 3", "try f2(a)", "xs", "try h(a, b)"))
		g.depth++
		for i := 1 + g.r.Intn(3); i > 0; i-- {
			g.line("case %s%s:", g.pick("0", "1 | 2", "P(0, c)", "P(x=a, y=_)", "P(1 | 2, b)", "P(a, 1) | P(1, b)", "Bad", "n", "P", "nil"), g.pick("", "", " if "+g.boolExpr(1)))
			g.block(n)
		}
		if g.chance(50) {
			g.line("case _:")
			g.block(n)
		}
		g.depth--
	case 19, 20:
		g.line("provide %s:", g.pick("L(a)", "L("+g.intExpr(1)+") as lay", "MemFs, L(7)"))
		g.block(n)
	case 21:
		g.line("g = lambda: %s", g.intExpr(2))
		g.line("print(g())")
	case 22, 23, 24:
		g.line("%s:", g.pick("parallel", "parallel", "race"))
		g.depth++
		loops := g.loops
		g.loops = 0
		for i := 1 + g.r.Intn(3); i > 0; i-- {
			if g.chance(60) {
				g.line("do:")
				if g.chance(50) {
					g.depth++
					g.line("%s", g.pick("Clock.sleep("+fmt.Sprint(g.r.Intn(4))+")", "a = S.next()", "print(Clock.now())"))
					g.depth--
				}
				g.block(n)
			} else {
				g.stmt(n - 1)
			}
		}
		g.loops = loops
		g.depth--
	}
}

func (g *progGen) program() string {
	g.b.WriteString(`struct P:
    x: int
    y: int = 3
service S:
    def next() -> int
layer L(start) for S:
    box = [start]
    def next() -> int:
        box[0] += 1
        return box[0]
def f1(a, b):
    return a - b
def f2(x: int) -> int fails Bad:
    if x % 2 == 0: fail Bad("even {x}")
    return x
def h(a, b):
    c = a
    return c + d + b
a = 1
b = 2
c = 3
d = 4
s = "s"
xs = [1, 2, 3]
m = {"k": 5}
p = P(1)
provide L(10), FixedClock(0):
`)
	g.depth = 1
	for i := 3 + g.r.Intn(6); i > 0; i-- {
		g.stmt(3)
	}
	g.line("print(a, b, c, d, s, xs, m, p)")
	return g.b.String()
}

func TestEnginesAgreeOnRandomPrograms(t *testing.T) {
	programs := 4000
	if testing.Short() {
		programs = 300
	}
	finished := 0
	for seed := 0; seed < programs; seed++ {
		g := &progGen{r: rand.New(rand.NewSource(int64(seed)))}
		src := g.program()
		prog, err := parser.Parse(src)
		if err != nil {
			t.Fatalf("seed %d: the generator wrote a bad program: %v\n%s", seed, err, src)
		}
		ok := t.Run("", func(t *testing.T) {
			if o := (job{prog: prog, maxSteps: 3000, order: int64(seed % 5)}).both(t); o.err == nil {
				finished++
			}
		})
		if !ok {
			t.Fatalf("seed %d:\n%s", seed, src)
		}
	}
	// If nearly all programs stopped early, they wouldn't be testing much.
	if finished < programs/4 {
		t.Errorf("only %d of %d programs ran to the end", finished, programs)
	}
	t.Logf("%d of %d programs ran to the end, the rest stopped with the same error on both engines", finished, programs)
}

func TestLoopsOverRangeUseNoMemory(t *testing.T) {
	for _, engine := range []func(io.Writer) *Interp{New, NewVM} {
		in := engine(io.Discard)
		in.MaxMemory = 1000
		if err := in.Run(mustParse(t, "for i in range(100000):\n    pass\n")); err != nil || in.made != 0 {
			t.Errorf("%v, counted %d bytes", err, in.made)
		}
	}
}

// Every way to make big values must stop at the same place on both engines.
func TestEnginesStopAtTheSameMemory(t *testing.T) {
	for _, grow := range []string{
		"s = s + s", "s += s", "s = \"{s} {s}\"", "s = s * 3", "s = [s, s].join(s)", "s = s.replace(\"a\", \"aaa\")",
		"s = s.upper() + \"a\"", "xs = xs + xs", "xs = xs + xs.slice(0)", "xs = range(len(xs) * 2)", "print(s + s)",
		"xs.push(s.lower())", "xs = xs.map(lambda x: s)",
	} {
		src := "s = \"a\"\nxs = [1]\nwhile true:\n    " + grow + "\n"
		var got []string
		for _, engine := range []func(io.Writer) *Interp{New, NewVM} {
			in := engine(io.Discard)
			in.MaxMemory = 1 << 20
			err := in.Run(mustParse(t, src))
			got = append(got, fmt.Sprint(errText(err), in.made))
		}
		if got[0] != got[1] || !strings.Contains(got[0], "stopped after making 1 MB") {
			t.Errorf("%s:\ntree-walker: %s\nvm:          %s", grow, got[0], got[1])
		}
	}
}
