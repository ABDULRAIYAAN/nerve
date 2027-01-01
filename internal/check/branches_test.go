package check

import (
	"strings"
	"testing"
)

func TestBranchesGood(t *testing.T) {
	good := `
def load(name: str) -> str needs Fs:
    return Fs.read_text(name) ?? ""

def both() -> list needs Fs fails NotFound, IoError:
    parallel:
        a = Fs.read_text("a")?
        b = load("b")
    return [a, b]

def quick() -> str needs Fs, Clock fails TooSlow:
    race:
        return load("a")
        do:
            Clock.sleep(10)
            fail TooSlow("a")

def race_sets_one_name() needs Fs:
    race:
        text = load("a")
        text = load("b")
        do:
            text = ""
            print(text)
    return text

def count(names: list) -> int needs Fs:
    total = 0
    parallel:
        total += len(load("a"))
        total += len(load("b"))
        for n in names:
            if n == "": continue
            if n == "stop": break
            total += len(load(n))
    return total

def names_inside_functions_are_their_own():
    parallel:
        a = [1, 2].map(lambda x: x + 1)
        x = 5
        b = [3].map(lambda a: a * 2)
        do:
            def f(b):
                a = b
                return a
            c = f(2)
    return [a, b, c, x]

test "orders" for n in ints(0, 9):
    provide MemFs, FixedClock(0):
        parallel:
            Fs.write_text("a", "{n}") ?? nil
            provide FixedClock(5):
                Clock.sleep(n)
        assert load("a") == "{n}"
`
	if got := problems(t, good); got != "" {
		t.Errorf("unexpected problems:\n%s", got)
	}
}

func TestBranchesBad(t *testing.T) {
	cases := map[string]string{
		// needs and fails work the same inside a branch
		"def f():\n    parallel:\n        Fs.exists(\"a\")\n":                                 "f() uses Fs, but its signature doesn't say so",
		"def f():\n    race:\n        do:\n            Clock.sleep(1)\n":                      "f() uses Clock, but its signature doesn't say so",
		"test \"t\":\n    parallel:\n        Clock.sleep(1)\n":                                "this test uses Clock, but no layer for it is provided",
		"def f() needs Fs:\n    parallel:\n        a = Fs.read_text(\"a\")\n":                 "Fs.read_text() can fail with NotFound, IoError",
		"def f() needs Fs:\n    parallel:\n        a = Fs.read_text(\"a\")?\n":                "the ? passes NotFound, IoError up, so f() must list them",
		"def f():\n    race:\n        fail TooSlow\n":                                         "f() fails with TooSlow here, but its signature doesn't list it",
		"def f() needs Fs:\n    race:\n        return Fs.read_text(\"a\")\n":                  "returning this call passes NotFound, IoError up",
		"parallel:\n    print(nope)\n":                                                        "'nope' is not defined",
		"race:\n    return 1\n":                                                               "'return' is only allowed inside a function",
		"for i in [1]:\n    parallel:\n        break\n":                                       "'break' can't jump out of a branch of parallel",
		"while true:\n    race:\n        if true: continue\n":                                 "'continue' can't jump out of a branch of race",
		"parallel:\n    import config\n":                                                      "imports must be at the top level",
		"parallel:\n    struct P:\n        x: int\n":                                          "structs must be declared at the top level",
		"def f():\n    parallel:\n        a = 1\n        a = 2\n":                             "two branches of this parallel change 'a'",
		"def f():\n    a = 0\n    parallel:\n        a += 1\n        a = 2\n":                 "two branches of this parallel change 'a'",
		"parallel:\n    for i in [1]: print(i)\n    for i in [2]: print(i)\n":                 "'i'",
		"def f():\n    parallel:\n        a = 1\n        print(a)\n":                          "this branch reads 'a' while another branch",
		"def f():\n    a = 0\n    parallel:\n        print(\"{a}\")\n        a += 1\n":        "this branch reads 'a' while another branch",
		"def f():\n    parallel:\n        a = 1\n        b = [1].map(lambda x: x + a)\n":      "this branch reads 'a' while another branch",
		"def f():\n    parallel:\n        a = 1\n        race:\n            print(a)\n":       "this branch reads 'a' while another branch",
		"match 1:\n    case n:\n        parallel:\n            n = 2\n            n = 3\n":    "two branches of this parallel change 'n'",
		"parallel:\n    match 1:\n        case n: pass\n    match 2:\n        case n: pass\n": "two branches of this parallel change 'n'",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

// Each variable is reported once, on the line to change.
func TestSharedVariableIsReportedOnce(t *testing.T) {
	got := problems(t, "def f():\n    parallel:\n        a = 1\n        a = 2\n        a = 3\n        print(a, a)\n")
	if n := strings.Count(got, "'a'"); n != 1 {
		t.Errorf("want one problem, got:\n%s", got)
	}
}
