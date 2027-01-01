package loader

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/interp"
)

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadRunAndCheck(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"main.nrv":   "import util\nfrom shapes import Sq, area\nprint(util.double(area(Sq(3))))\n",
		"util.nrv":   "def double(n: int) -> int:\n    return n * 2\n",
		"shapes.nrv": "import util\nstruct Sq:\n    side: int\ndef area(s: Sq) -> int:\n    return s.side * s.side\n",
	})
	pr, p := Load(filepath.Join(dir, "main.nrv"))
	if p != nil {
		t.Fatal(p.Err)
	}
	if strings.Join(pr.Order, ",") != "util,shapes" {
		t.Errorf("order = %v", pr.Order)
	}
	mods := pr.Programs()
	for _, f := range append([]*File{pr.Main}, pr.Modules["util"], pr.Modules["shapes"]) {
		if errs := check.CheckModules(f.Prog, mods); len(errs) > 0 {
			t.Fatalf("%s: %v", f.Name, errs[0])
		}
	}
	var out bytes.Buffer
	in := interp.New(&out)
	in.Modules = mods
	if err := in.Run(pr.Main.Prog); err != nil {
		t.Fatal(err)
	}
	if out.String() != "18\n" {
		t.Errorf("got %q", out.String())
	}
}

func TestImportErrors(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"a.nrv":    "import b\n",
		"b.nrv":    "import c\n",
		"c.nrv":    "import b\n",
		"miss.nrv": "import ghost\n",
	})
	cases := map[string]string{
		"a.nrv":    "go round in a loop: a -> b -> c -> b",
		"miss.nrv": "can't find ghost.nrv",
	}
	for file, want := range cases {
		_, p := Load(filepath.Join(dir, file))
		if p == nil || !strings.Contains(p.Err.Error(), want) {
			t.Errorf("%s: got %v, want %q", file, p, want)
		}
	}
}

func TestCrossFileChecks(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"lib.nrv":  "def f() needs Fs:\n    return Fs.exists(\"x\")\ndef g() fails Oops:\n    fail Oops\n",
		"main.nrv": "import lib\nfrom lib import gg\ndef h():\n    return lib.f()\nx = lib.g()\nprint(lib.zzz)\n",
	})
	pr, p := Load(filepath.Join(dir, "main.nrv"))
	if p != nil {
		t.Fatal(p.Err)
	}
	var msgs []string
	for _, e := range check.CheckModules(pr.Main.Prog, pr.Programs()) {
		msgs = append(msgs, e.Msg)
	}
	got := strings.Join(msgs, "\n")
	for _, want := range []string{"lib has no 'gg' to import. Did you mean 'g'?", "h() calls lib.f(), which needs Fs", "lib.g() can fail with Oops", "lib has no 'zzz'"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
