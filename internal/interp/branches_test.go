package interp

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/check"
)

// web is a service that answers after a while, for the programs below.
const web = `
service Web:
    def get(url: str) -> str fails Offline
layer Slow(delays: map) for Web needs Clock:
    def get(url) -> str fails Offline:
        if url not in delays:
            fail Offline("no {url}")
        Clock.sleep(delays[url])
        return "<{url}>"
def both(a, b) needs Web fails Offline:
    parallel:
        x = Web.get(a)?
        y = Web.get(b)?
    return [x, y]
def first(a, b) needs Web fails Offline:
    race:
        return Web.get(a)
        return Web.get(b)
def within(url, ms) needs Web, Clock fails Offline, TooSlow:
    race:
        return Web.get(url)
        do:
            Clock.sleep(ms)
            fail TooSlow("{url} took over {ms} ms")
def told(x):
    if is_error(x):
        return "{x.name}: {x.message}"
    return x
`

func TestBranches(t *testing.T) {
	on := web + "provide FixedClock(0), Slow({\"a\": 30, \"b\": 20, \"c\": 5}):\n    "
	cases := map[string]struct{ src, want string }{
		"parallel waits for the slowest": {on + `print(both("a", "b") ?? 0, Clock.now())`, "[\"<a>\", \"<b>\"] 30\n"},
		"race takes the fastest":         {on + `print(first("a", "b") ?? 0, Clock.now())`, "<b> 20\n"},
		"timeout runs out":               {on + `print(told(try within("a", 10)), Clock.now())`, "TooSlow: a took over 10 ms 10\n"},
		"timeout not needed":             {on + `print(told(try within("c", 10)), Clock.now())`, "<c> 5\n"},
		"an error ends parallel at once": {on + `print(told(try both("a", "zz")), Clock.now())`, "Offline: no zz 0\n"},
		"an error decides a race":        {on + `print(told(try first("a", "zz")), Clock.now())`, "Offline: no zz 0\n"},
		"time adds up across blocks":     {on + "both(\"a\", \"b\") ?? 0\n    both(\"c\", \"c\") ?? 0\n    print(Clock.now())", "35\n"},
		"nested blocks":                  {on + "race:\n        parallel:\n            Web.get(\"a\") ?? 0\n            Web.get(\"b\") ?? 0\n        print(first(\"b\", \"c\") ?? 0)\n    print(Clock.now())", "<c>\n5\n"},
		"sleeping zero":                  {on + "race:\n        Clock.sleep(0)\n        Clock.sleep(1)\n    print(Clock.now())", "0\n"},
		"a clock of its own":             {on + "parallel:\n        provide FixedClock(1000):\n            Clock.sleep(50)\n            print(Clock.now())\n        do:\n            Clock.sleep(7)\n            print(Clock.now())\n    print(Clock.now())", "7\n1050\n7\n"},
		"branches take turns at services": {on + `parallel:
        for i in range(3):
            print("a", Clock.now())
        for k in range(3):
            print("b", Clock.now())`, "a 0\nb 0\na 0\nb 0\na 0\nb 0\n"},
		"no turns without services": {"parallel:\n    for i in range(3): print(\"a\")\n    for k in range(2): print(\"b\")", "a\na\na\nb\nb\n"},
		"adding up is safe": {on + `total = 0
    parallel:
        total += len(Web.get("a") ?? "")
        total += len(Web.get("b") ?? "")
        total += len(Web.get("c") ?? "")
    print(total)`, "9\n"},
		"a loser doesn't make its call": {`service Log:
    def add(x)
layer Keep for Log:
    got = []
    def add(x):
        got.push(x)
provide FixedClock(0), Keep as log:
    race:
        do:
            Clock.sleep(5)
            Log.add("five")
        do:
            Clock.sleep(9)
            Log.add("nine")
    Clock.sleep(100)
    print(log.got)`, "[\"five\"]\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			prog := mustParse(t, c.src)
			if errs := check.Check(prog); len(errs) > 0 {
				t.Fatalf("the checker rejects it: %v", errs[0])
			}
			o := job{prog: prog}.both(t)
			if o.err != nil || o.out != c.want {
				t.Errorf("got  %q (error: %v)\nwant %q", o.out, o.err, c.want)
			}
		})
	}
}

// What a program prints when the turns are mixed depends on the seed and on
// nothing else.
func TestTurnsFollowTheSeed(t *testing.T) {
	src := `
provide FixedClock(0):
    log = []
    parallel:
        for i in range(4): log.push("a{Clock.now()}")
        for k in range(4): log.push("b{Clock.now()}")
        for m in range(4): log.push("c{Clock.now()}")
    print(log)
`
	seen := map[string]bool{}
	for seed := int64(1); seed <= 30; seed++ {
		first := job{prog: mustParse(t, src), order: seed}.both(t)
		again := job{prog: mustParse(t, src), order: seed}.both(t)
		if first.String() != again.String() {
			t.Fatalf("seed %d gave two different results:\n%s\n%s", seed, first, again)
		}
		seen[first.out] = true
	}
	if len(seen) < 25 {
		t.Errorf("30 seeds gave only %d different orders", len(seen))
	}
}

// orderResults runs the tests of a program on both engines.
func orderResults(t *testing.T, src string, seed int64) []TestResult {
	t.Helper()
	prog := mustParse(t, src)
	if errs := check.Check(prog); len(errs) > 0 {
		t.Fatalf("the checker rejects it: %v", errs[0])
	}
	o := job{prog: prog, tests: true, seed: seed}.both(t)
	if o.err != nil {
		t.Fatal(o.err)
	}
	return o.results
}

func TestTestsTryManyOrders(t *testing.T) {
	src := `
log = []
def visit(name: str) needs Clock:
    Clock.now()
    log.push(name)
test "in any order":
    provide FixedClock(0):
        parallel:
            visit("a")
            visit("b")
    assert sorted(log) == ["a", "b"]
test "only as written":
    provide FixedClock(0):
        parallel:
            visit("a")
            visit("b")
    assert log == ["a", "b"]
test "no branches":
    log.push("c")
    assert log == ["c"]
test "waits for real":
    provide SystemClock:
        parallel:
            Clock.sleep(1)
            Clock.sleep(2)
`
	r := orderResults(t, src, 3)
	if !r[0].Passed || r[0].Orders != DefaultCases {
		t.Errorf("in any order: %+v", r[0])
	}
	of, ok := r[1].Err.(*OrderFailure)
	if !ok || of.Order < 2 || len(of.Turns) != 2 {
		t.Fatalf("only as written: %+v", r[1].Err)
	}
	if got := strings.Join(TurnLines(of.Turns), "\n"); got != "the branch on line 16 calls Clock.now (line 4)\nthe branch on line 15 calls Clock.now (line 4)" {
		t.Errorf("turns:\n%s", got)
	}
	if !r[2].Passed || r[2].Orders != 1 {
		t.Errorf("no branches: %+v", r[2])
	}
	if !r[3].Passed || r[3].Orders != 1 {
		t.Errorf("waits for real: %+v", r[3])
	}
	// The same seed finds the same order.
	for i := 0; i < 5; i++ {
		if again := orderResults(t, src, 3)[1].Err.(*OrderFailure); again.Order != of.Order {
			t.Errorf("seed 3 failed in order %d, then in order %d", of.Order, again.Order)
		}
	}
}

// A lost update: both branches read before either writes.
func TestOrdersFindLostUpdates(t *testing.T) {
	src := `
service Bank:
    def balance() -> int
    def set_balance(n: int)
layer Account(start: int) for Bank:
    box = [start]
    def balance() -> int:
        return box[0]
    def set_balance(n):
        box[0] = n
def withdraw(n: int) needs Bank:
    if Bank.balance() >= n:
        Bank.set_balance(Bank.balance() - n)
test "never below zero" for n in ints(1, 200):
    provide Account(100):
        parallel:
            withdraw(n)
            withdraw(n)
        assert Bank.balance() >= 0
`
	for seed := int64(0); seed < 10; seed++ {
		pf, ok := orderResults(t, src, seed)[0].Err.(*PropertyFailure)
		if !ok {
			t.Fatalf("seed %d: the bug wasn't found", seed)
		}
		if pf.Input != "n = 51" || len(pf.Turns) == 0 {
			t.Errorf("seed %d: smallest input %s, turns %v", seed, pf.Input, pf.Turns)
		}
	}
}

// On the real clock, waits overlap too.
func TestRealSleepsOverlap(t *testing.T) {
	src := "parallel:\n    Clock.sleep(60)\n    Clock.sleep(60)\n    Clock.sleep(60)\nrace:\n    Clock.sleep(5000)\n    Clock.sleep(20)\n"
	for _, in := range []*Interp{New(&bytes.Buffer{}), NewVM(&bytes.Buffer{})} {
		in.ProvideReal()
		start := time.Now()
		if err := in.Run(mustParse(t, src)); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took < 80*time.Millisecond || took > 2*time.Second {
			t.Errorf("took %s, want about 80 ms", took)
		}
	}
}

// A branch that keeps calling services must not keep one asleep on the real
// clock from waking up.
func TestBusyBranchLetsSleepersWake(t *testing.T) {
	src := "done = []\nparallel:\n    do:\n        Clock.sleep(10)\n        done.push(1)\n    while len(done) == 0:\n        Clock.now()\n"
	job{prog: mustParse(t, src), maxSteps: 2_000_000_000}.bothIgnoringSteps(t)
}

func (j job) bothIgnoringSteps(t *testing.T) {
	t.Helper()
	for _, in := range []*Interp{New(&bytes.Buffer{}), NewVM(&bytes.Buffer{})} {
		if o := j.on(in, &bytes.Buffer{}); o.err != nil {
			t.Error(o.err)
		}
	}
}

// Every goroutine a block starts has ended when the block has.
func TestBranchesLeaveNothingBehind(t *testing.T) {
	src := web + `
provide FixedClock(0), Slow({"a": 30, "b": 20}):
    for i in range(50):
        first("a", "b") ?? 0
        r = try both("a", "zz")
        race:
            parallel:
                first("a", "b") ?? 0
                Clock.sleep(1000)
            pass
`
	before := runtime.NumGoroutine()
	for seed := int64(0); seed < 5; seed++ {
		if o := (job{prog: mustParse(t, src), order: seed}).both(t); o.err != nil {
			t.Fatal(o.err)
		}
	}
	// The last goroutine hands its turn over just before it returns.
	for i := 0; runtime.NumGoroutine() > before && i < 100; i++ {
		time.Sleep(time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		t.Errorf("%d goroutines before, %d after", before, n)
	}
}

// Only branches that are running at the same time count for the limit.
func TestManyBranchesOneAfterAnother(t *testing.T) {
	src := "n = 0\nparallel:\n    for i in range(11000):\n        race:\n            n += 1\n            n += 1\nprint(n)"
	if o := (job{prog: mustParse(t, src)}).both(t); o.err != nil || o.out != "11000\n" {
		t.Errorf("got %q, %v", o.out, o.err)
	}
	src = "def f(n):\n    parallel:\n        f(n + 1)\n        f(n + 1)\nf(0)"
	if o := (job{prog: mustParse(t, src)}).both(t); o.err == nil || !strings.Contains(o.err.Error(), "too many branches at once") {
		t.Errorf("got %v", o.err)
	}
}

func TestEveryRunOfATestStartsTheSame(t *testing.T) {
	src := `
struct Box:
    n: int = 0
xs = [1]
m = {"a": [1]}
box = Box()
def counter():
    hidden = [0]
    def next() -> int:
        hidden[0] += 1
        return hidden[0]
    return next
tick = counter()
push = xs.push
def mess():
    push(2)
    m["a"].push(2)
    m["b"] = len(m)
    box.n += 1
    return [xs, m, box.n, tick()]
test "first":
    assert mess() == [[1, 2], {"a": [1, 2], "b": 1}, 1, 1]
test "second":
    assert mess() == [[1, 2], {"a": [1, 2], "b": 1}, 1, 1]
test "inputs" for n in ints(0, 5):
    assert mess() == [[1, 2], {"a": [1, 2], "b": 1}, 1, 1]
test "orders":
    parallel:
        a = 1
        b = 2
    assert mess() == [[1, 2], {"a": [1, 2], "b": 1}, 1, 1]
`
	for _, r := range orderResults(t, src, 1) {
		if !r.Passed {
			t.Errorf("%s: %v", r.Name, r.Err)
		}
	}
}
