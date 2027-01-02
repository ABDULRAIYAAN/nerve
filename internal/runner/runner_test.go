package runner

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRunModes(t *testing.T) {
	src := "def add(a, b):\n    return a + b\nprint(add(2, 3))\ntest \"adds\":\n    assert add(1, 1) == 2\n"
	if r := Run(src, "run", 1); !r.OK || r.Output != "5\n" {
		t.Errorf("run: %+v", r)
	}
	if r := Run(src, "test", 1); !r.OK || !strings.Contains(r.Output, "PASS  adds") {
		t.Errorf("test: %+v", r)
	}
	if r := Run(src, "check", 1); !r.OK {
		t.Errorf("check: %+v", r)
	}
	if r := Run("print(nope)\n", "run", 1); r.OK || !strings.Contains(r.Output, "'nope' is not defined") {
		t.Errorf("bad name: %+v", r)
	}
}

func TestSandbox(t *testing.T) {
	// The playground's file system is in memory, and endless loops stop.
	r := Run("Fs.write_text(\"a.txt\", \"hi\") ?? nil\nprint(Fs.read_text(\"a.txt\") ?? \"\")\nprint(Fs.exists(\"/etc/passwd\"))\n", "run", 1)
	if r.Output != "hi\nfalse\n" {
		t.Errorf("got %q", r.Output)
	}
	r = Run("while true:\n    pass\n", "run", 1)
	if r.OK || !strings.Contains(r.Output, "loop that never ends") {
		t.Errorf("got %q", r.Output)
	}
}

func TestMemoryIsLimited(t *testing.T) {
	r := Run("s = \"abcdefgh\"\nwhile true:\n    s = s + s\n", "run", 1)
	if r.OK || !strings.Contains(r.Output, "stopped after making 512 MB") {
		t.Errorf("got %q", r.Output)
	}
}

func TestOutputIsLimited(t *testing.T) {
	for _, mode := range []string{"run", "test"} {
		r := Run("def f():\n    while true:\n        print(\"hé \" * 10000)\ntest \"t\":\n    f()\nif "+fmt.Sprint(mode == "run")+":\n    f()\n", mode, 1)
		if r.OK || len(r.Output) > MaxOutput+2000 || !strings.Contains(r.Output, "the rest isn't shown") || !strings.Contains(r.Output, "stopped after") || !utf8.ValidString(r.Output) {
			t.Errorf("%s: %d bytes, ending in %q", mode, len(r.Output), r.Output[max(0, len(r.Output)-300):])
		}
	}
}

func TestDeepRecursionIsAnError(t *testing.T) {
	// Each of these would overflow a browser's call stack without a limit.
	for name, src := range map[string]string{
		"through map":   "def f(n):\n    return [n].map(f)\nf(0)\n",
		"in defaults":   "struct P:\n    x: any = P()\nP()\n",
		"through layer": "service S:\n    def go(f)\nlayer L for S:\n    def go(f):\n        return f(f)\ndef again(f) needs S:\n    return S.go(f)\nprovide L:\n    again(again)\n",
	} {
		r := Run(src, "run", 1)
		if r.OK || !strings.Contains(r.Output, "too much recursion") {
			t.Errorf("%s: got %q", name, r.Output)
		}
	}
	// Calls between functions don't count, with named arguments or without.
	if r := Run("def f(n):\n    if n == 0: return 0\n    return 1 + f(n=n - 1)\nprint(f(9000))\n", "run", 1); r.Output != "9000\n" {
		t.Errorf("named arguments: got %q", r.Output)
	}
}

func TestBranches(t *testing.T) {
	src := `def add() needs Fs:
    n = parse_int(Fs.read_text("n") ?? "0") ?? 0
    Fs.write_text("n", "{n + 1}") ?? nil
test "adds twice":
    provide MemFs:
        parallel:
            add()
            add()
        assert (Fs.read_text("n") ?? "") == "2"
test "fine":
    provide FixedClock(0):
        race:
            Clock.sleep(10)
            Clock.sleep(20)
        assert Clock.now() == 10
`
	r := Run(src, "test", 1)
	for _, want := range []string{"failed in order 1 of 100", "the branch on line 7 calls Fs.read_text (line 2)", "PASS  fine (100 orders)"} {
		if !strings.Contains(r.Output, want) {
			t.Errorf("no %q in:\n%s", want, r.Output)
		}
	}
	// Endless blocks stop too.
	for _, src := range []string{"while true:\n    parallel:\n        pass\n", "def f():\n    parallel:\n        f()\n        f()\nf()\n"} {
		if r := Run(src, "run", 1); r.OK {
			t.Errorf("%q should have stopped", src)
		}
	}
}

func TestFormatMode(t *testing.T) {
	r := Run("x=1+2\n", "fmt", 1)
	if !r.OK || r.Output != "x = 1 + 2\n" {
		t.Errorf("got %+v", r)
	}
	if r := Run("if x\n", "fmt", 1); r.OK {
		t.Errorf("broken code should not format: %+v", r)
	}
}

func TestTestsUseTheSandboxToo(t *testing.T) {
	home, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(home)
	src := "Fs.write_text(\"a.txt\", \"hi\") ?? nil\nassert Fs.exists(\"a.txt\")\ntest \"t\":\n    assert true\n"
	if r := Run(src, "test", 1); !r.OK {
		t.Errorf("got %q", r.Output)
	}
	if _, err := os.Stat("a.txt"); err == nil {
		t.Error("the playground wrote to the real disk")
	}
}
