package check

import (
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

func problems(t *testing.T, src string) string {
	t.Helper()
	prog, err := parser.Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	var out []string
	for _, e := range Check(prog) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

func TestGoodProgramHasNoProblems(t *testing.T) {
	src := `
def read(p: str) -> str needs Fs fails NotFound, IoError:
    return Fs.read_text(p)?

def size() -> int needs Fs:
    return parse_int(read("x") ?? "") ?? 1

def now_plus(n: int) -> int needs Clock:
    return Clock.now() + n

test "size":
    provide MemFs:
        assert size() == 1

test "clock":
    provide FixedClock(10):
        assert now_plus(1) == 11

def first(a: str, b: str) -> int fails Malformed:
    return parse_int(a) ?? parse_int(b)

x = size()
r = try read("y")
y = parse_int("a") ?? parse_int("b") ?? 0
z = (parse_int("a") ?? parse_int("3"))?
e = try (parse_int("a") ?? parse_int("b"))
`
	if got := problems(t, src); got != "" {
		t.Errorf("unexpected problems:\n%s", got)
	}
}

func TestNeeds(t *testing.T) {
	cases := map[string]string{
		"def f():\n    Fs.exists(\"x\")\n":                                  "f() uses Fs, but its signature doesn't say so",
		"def g() needs Clock:\n    return Clock.now()\ndef f():\n    g()\n": "f() calls g(), which needs Clock",
		"def f() needs Disk:\n    pass\n":                                   "'Disk', which isn't a service",
		"test \"t\":\n    Fs.exists(\"x\")\n":                               "this test uses Fs, but no layer for it is provided",
		"def g() needs Fs:\n    pass\ntest \"t\":\n    g()\n":               "g() needs Fs, but this test doesn't provide it",
		"def f() needs Fs:\n    Fs.rm(\"x\")\n":                             "Fs has no operation 'rm'",
		"test \"t\":\n    provide FixedClock:\n        pass\n":              "FixedClock needs 1 argument",
		"test \"t\":\n    provide Disk:\n        pass\n":                    "'Disk' isn't a layer",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

func TestFails(t *testing.T) {
	cases := map[string]string{
		"x = parse_int(\"1\")\n":                                             "parse_int() can fail with Malformed",
		"def f() -> int:\n    return parse_int(\"1\")?\n":                    "the ? passes Malformed up, so f() must list it",
		"def f() -> int:\n    return parse_int(\"1\")\n":                     "returning this call passes Malformed up",
		"x = parse_int(\"1\") ?? parse_int(\"2\")\n":                         "parse_int() can fail with Malformed",
		"def f() -> int:\n    return parse_int(\"a\") ?? parse_int(\"b\")\n": "returning this call passes Malformed up",
		"def f():\n    fail Nope\n":                                          "f() fails with Nope here, but its signature doesn't list it",
		"def g() fails A:\n    fail A\ndef f():\n    g()\n":                  "g() can fail with A",
		"def f() needs Fs:\n    s = Fs.read_text(\"x\")\n":                   "Fs.read_text() can fail with NotFound, IoError",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

func TestNamesAndPlacement(t *testing.T) {
	cases := map[string]string{
		"page_size = 1\nprint(pagesize)\n": "Did you mean 'page_size'?",
		"x = True\n":                       "Did you mean 'true'?",
		"print(None)\n":                    "Did you mean 'nil'?",
		"break\n":                          "'break' is only allowed inside a loop",
		"return 1\n":                       "'return' is only allowed inside a function",
		"def f():\n    test \"x\":\n        pass\n": "tests must be at the top level",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

func TestPropertyAndLambdaChecks(t *testing.T) {
	good := `
def needs_fs() needs Fs:
    xs = ["a"].map(lambda p: Fs.exists(p))
test "p" for n in ints(0, 9):
    f = lambda x: x + n
    assert f(1) == n + 1
`
	if got := problems(t, good); got != "" {
		t.Errorf("unexpected problems:\n%s", got)
	}
	cases := map[string]string{
		"f = lambda x: parse_int(x)?\n":                           "a lambda can't pass Malformed up",
		"def f():\n    g = lambda: Clock.now()\n":                 "uses Clock, but its signature doesn't say so",
		"test \"t\" for n in ints(0, 9):\n    Fs.exists(\"x\")\n": "this test uses Fs",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

const mailerSvc = `
service Mailer:
    def send(to: str) fails Bounced
`

func TestUserServicesGood(t *testing.T) {
	src := mailerSvc + `
layer FakeMailer for Mailer:
    sent = []
    def send(to) fails Bounced:
        sent.push(to)

layer DiskMailer(path: str) for Mailer needs Fs:
    def send(to):
        Fs.append_text(path, to) ?? nil

def notify(to: str) needs Mailer:
    Mailer.send(to) ?? nil

test "fake":
    provide FakeMailer as m:
        notify("a@b")
        assert len(m.sent) == 1

test "disk":
    provide MemFs, DiskMailer("out.txt"):
        notify("a@b")

provide MemFs, DiskMailer("out.txt"):
    notify("x@y")
`
	if got := problems(t, src); got != "" {
		t.Errorf("unexpected problems:\n%s", got)
	}
}

func TestUserServicesBad(t *testing.T) {
	cases := map[string]string{
		mailerSvc + "layer L for Mailer:\n    pass\n":                                                                           "doesn't implement Mailer.send",
		mailerSvc + "layer L for Mailer:\n    def send(a, b):\n        pass\n":                                                  "takes 1 parameter in the service, but 2 here",
		mailerSvc + "layer L for Mailer:\n    def send(a) fails Boom:\n        fail Boom\n":                                     "Mailer.send doesn't list it",
		mailerSvc + "layer L for Mailer:\n    def send(a):\n        Clock.now()\n":                                              "send() uses Clock",
		mailerSvc + "layer L for Mailer needs Fs:\n    def send(a):\n        pass\ntest \"t\":\n    provide L:\n        pass\n": "L needs Fs, but nothing provides Fs here",
		mailerSvc + "def f():\n    Mailer.send(\"a\") ?? nil\n":                                                                 "f() uses Mailer",
		mailerSvc + "Mailer.send(\"a\") ?? nil\n":                                                                               "Mailer isn't provided here",
		mailerSvc + "layer L for Mailer:\n    def send(a):\n        pass\nx = Mailer.send(\"a\")\n":                             "can fail with Bounced",
		"layer L for Nope:\n    pass\n":                                                                                         "no service with that name",
		"layer L for Fs:\n    pass\n":                                                                                           "Fs is a built-in service",
		"service Fs:\n    def x()\n":                                                                                            "built-in service; pick another name",
		"test \"t\":\n    provide MemFs as fs:\n        pass\n":                                                                 "only your own layers can be named",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
}

func TestStructChecks(t *testing.T) {
	base := "struct U:\n    name: str\n    age: int = 0\n"
	cases := map[string]string{
		base + "U(nam=\"a\")\n":   "U has no field 'nam'",
		base + "U()\n":            "U needs a value for 'name'",
		base + "U(\"a\", 1, 2)\n": "takes at most 2 values",
		base + "match 1:\n    case U(nme=n):\n        pass\n": "U has no field 'nme'",
		"match 1:\n    case Shape(x):\n        pass\n":        "'Shape' isn't a struct",
		"def f(a, b):\n    pass\nf(1)\n":                      "f() takes 2 arguments but got 1",
		"def f(a, b):\n    pass\nf(a=1, c=2)\n":               "f() has no parameter 'c'",
		"print(len(x=1))\n":                                   "len() doesn't take named arguments",
		"def f():\n    struct S:\n        x: int\n":           "structs must be declared at the top level",
	}
	for src, want := range cases {
		if got := problems(t, src); !strings.Contains(got, want) {
			t.Errorf("for:\n%s\ngot:  %q\nwant: %q", src, got, want)
		}
	}
	good := base + `
def f(g):
    return g(1, 2, 3)
u = U("a", age=3)
match u:
    case U(name=n, age=a) if a > 1:
        print(n)
    case _:
        pass
`
	if got := problems(t, good); got != "" {
		t.Errorf("unexpected problems:\n%s", got)
	}
}

func TestImportsWithoutFiles(t *testing.T) {
	if got := problems(t, "import config\n"); !strings.Contains(got, "imports only work in files run with") {
		t.Errorf("got %q", got)
	}
}
