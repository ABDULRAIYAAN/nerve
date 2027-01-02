package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/version"
)

func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	file := func(name, src string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := file("good.nrv", "x = 1\ntest \"t\":\n    assert x == 1\n")
	bad := file("bad.nrv", "print(nope)\n")
	red := file("red.nrv", "test \"t\":\n    assert 1 == 2\n")
	messy := file("messy.nrv", "x=1\n")
	gone := filepath.Join(dir, "gone.nrv")

	for _, c := range []struct {
		want int
		args []string
	}{
		{0, []string{"run", good}},
		{0, []string{good, "--engine", "tree"}},
		{0, []string{"test", good}},
		{0, []string{"check", good}},
		{0, []string{"fmt", "--check", good}},
		{0, []string{"bytecode", good}},
		{0, []string{"version"}},
		{1, []string{"run", bad}},
		{1, []string{"check", dir}},
		{1, []string{"test", bad}},
		{1, []string{"test", red}},
		{1, []string{"fmt", "--check", messy}},
		{2, []string{"run", gone}},
		{2, []string{"run"}},
		{2, []string{"test", gone}},
		{2, []string{"test", good, "--seed", "x"}},
		{2, []string{"check", gone}},
		{2, []string{"fmt", gone}},
		{2, []string{"bytecode", gone}},
		{2, []string{"run", good, "--engine", "steam"}},
		{2, []string{"dance"}},
		{0, []string{"test", good, red, "-k", "t", "--seed=1", "--help"}},
		{0, []string{"check", good, good}},
		{0, []string{"test", good, "-k", "t", "--seed=1", "--cases", "3", "--engine=tree"}},
		{1, []string{"test", good, red}},
		{1, []string{"test", red, good}},
		{1, []string{"check", good, bad}},
		{1, []string{"fmt", "--check", good, messy}},
		{2, []string{"check", good, gone}},
		{2, []string{"run", good, good}},
		{2, []string{"run", dir}},
		{2, []string{"bytecode", dir}},
		{2, []string{"test", good, "-k"}},
		{2, []string{"test", good, "-k", "no such test"}},
		{2, []string{"test", good, "--sed", "7"}},
		{2, []string{"test", good, "--cases", "0"}},
		{2, []string{"fmt", "--chek", messy}},
		{2, []string{"fmt", "--check=yes", messy}},
		{2, []string{"check", good, "--check"}},
	} {
		if got := run(c.args); got != c.want {
			t.Errorf("nerve %v: exit code %d, want %d", c.args, got, c.want)
		}
	}
}

func TestChangelogHasThisVersion(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^## (\S+)`).FindStringSubmatch(string(b))
	if m == nil || m[1] != version.Version {
		t.Errorf("CHANGELOG.md starts with %v, but this is version %s", m, version.Version)
	}
}
