package runner

import (
	"strings"
	"testing"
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

func TestFormatMode(t *testing.T) {
	r := Run("x=1+2\n", "fmt", 1)
	if !r.OK || r.Output != "x = 1 + 2\n" {
		t.Errorf("got %+v", r)
	}
	if r := Run("if x\n", "fmt", 1); r.OK {
		t.Errorf("broken code should not format: %+v", r)
	}
}
