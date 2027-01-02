package docs

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/format"
	"github.com/ABDULRAIYAAN/nerve/internal/lexer"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// go test ./docs -update writes what the commands really print into the pages.
// Read the changes before you commit them.
var update = flag.Bool("update", false, "rewrite the outputs in docs/pages")

// buildNerve builds the real command, so the docs are checked against exactly
// what a reader runs.
func buildNerve(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "nerve.exe")
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/nerve").CombinedOutput(); err != nil {
		t.Fatalf("building nerve: %v\n%s", err, out)
	}
	return bin
}

// shell runs nerve commands in one folder.
type shell struct {
	bin, dir string
}

func (s shell) run(stdin string, args ...string) (string, error) {
	cmd := exec.Command(s.bin, args...)
	cmd.Dir, cmd.Stdin = s.dir, strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

func copyFolder(t *testing.T, dir string) string {
	to := t.TempDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err == nil {
			err = os.WriteFile(filepath.Join(to, e.Name()), b, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return to
}

// words splits a command line, keeping "quoted words" together.
func words(line string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`"([^"]*)"|\S+`).FindAllStringSubmatch(line, -1) {
		if strings.HasPrefix(m[0], `"`) {
			out = append(out, m[1])
		} else {
			out = append(out, m[0])
		}
	}
	return out
}

// How long a test took is different every time, so it isn't compared.
var took = regexp.MustCompile(`(?m)^(\s*PASS .* |\d+ passed.* in )\d+(\.\d+)?(µs|ms|s)$`)

func noTimes(out string) string { return took.ReplaceAllString(out, "${1}TIME") }

func TestSamples(t *testing.T) {
	bin := buildNerve(t)
	pages, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, p := range pages {
		sh := shell{bin, t.TempDir()}
		outputs := map[int]string{}    // for -update: by line
		messy := map[string]bool{}     // files that a `nerve fmt` on the page tidies up
		formatted := map[string]bool{} // the ones it has tidied up so far
		for _, b := range p.Blocks {
			if w := words(b.Command()); len(w) == 3 && w[1] == "fmt" {
				messy[w[2]] = true
			}
		}
		fail := func(b Block, format string, args ...any) {
			t.Errorf("docs/pages/%s.md:%d: %s", p.Name, b.Line, fmt.Sprintf(format, args...))
		}
		for i, b := range p.Blocks {
			if b.Kind != Code {
				continue
			}
			count++
			for _, line := range strings.Split(b.Code, "\n") {
				if b.Command() == "" && len([]rune(line)) > 76 {
					fail(b, "this line doesn't fit on the page: %s", line)
				}
			}
			switch {
			case b.IsProgram():
				path := filepath.Join(sh.dir, b.File())
				if now, _ := os.ReadFile(path); formatted[b.File()] && string(now) != b.Code {
					fail(b, "nerve fmt left this in the file:\n%s", now)
				}
				if err := os.WriteFile(path, []byte(b.Code), 0o644); err != nil {
					t.Fatal(err)
				}
				shown := i+1 < len(p.Blocks) && p.Blocks[i+1].Command() != ""
				tidy, err := format.Source(b.Code)
				if err != nil && !shown {
					fail(b, "%v", err)
				}
				if err == nil && tidy != b.Code && !messy[b.File()] {
					fail(b, "not in the standard style. nerve fmt makes it:\n%s", tidy)
				}
				if !shown {
					// Nothing is shown, so it must just work.
					for _, cmd := range []string{"run", "test"} {
						if out, err := sh.run("", cmd, b.File()); err != nil {
							fail(b, "nerve %s %s:\n%s", cmd, b.File(), out)
						}
					}
				}

			case b.IsValues():
				src, want := valuesProgram(b.Code)
				if len(want) == 0 {
					fail(b, "no line has a value, like `1 + 2  # 3`")
				}
				if tidy, err := format.Source(b.Code); err != nil || tidy != b.Code {
					fail(b, "not in the standard style: %v\n%s", err, tidy)
				}
				if err := os.WriteFile(filepath.Join(sh.dir, "values.nrv"), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
				out, err := sh.run("", "run", "values.nrv")
				if got := strings.TrimRight(out, "\n"); err != nil || got != strings.Join(want, "\n") {
					fail(b, "got:\n%s\nthe page says:\n%s", got, strings.Join(want, "\n"))
				}

			case b.Command() != "":
				args := words(b.Command())[1:]
				other := shell{bin, copyFolder(t, sh.dir)}
				got, _ := sh.run("", args...)
				outputs[b.Line] = got
				if args[0] == "fmt" {
					formatted[args[len(args)-1]] = true
				}
				if noTimes(got) != noTimes(b.Code) && !*update {
					fail(b, "%s printed:\n%s\nthe page says:\n%s", b.Command(), got, b.Code)
				}
				if args[0] == "run" || args[0] == "test" {
					// In a copy of the folder as it was, because programs write files.
					if tree, _ := other.run("", append(args, "--engine", "tree")...); noTimes(tree) != noTimes(got) {
						fail(b, "the tree-walker printed something else:\n%s", tree)
					}
				}

			case b.Info == "text prompt":
				in, want := session(b.Code)
				got, _ := sh.run(in, "repl")
				if got != want {
					fail(b, "the prompt printed:\n%s\nthe page says:\n%s", got, want)
				}

			case b.Info == "sh":
				// Installing can't be tested here, but nerve commands must exist.
				for _, line := range strings.Split(b.Code, "\n") {
					if w := words(line); len(w) > 1 && w[0] == "nerve" {
						if out, _ := sh.run("", w[1:]...); strings.Contains(out, "unknown command") {
							fail(b, "%s", out)
						}
					}
				}

			default:
				fail(b, "a sample must say what it is, like ```python name.nrv, ```python values or ```text nerve run name.nrv")
			}
		}
		if *update {
			writeOutputs(t, p, outputs)
		}
	}
	t.Logf("%d samples on %d pages", count, len(pages))
}

// session splits a prompt session into what was typed and what was printed.
func session(code string) (typed, printed string) {
	for _, line := range strings.SplitAfter(code, "\n") {
		if text, ok := strings.CutPrefix(line, ">>> "); ok {
			typed += text
		} else if strings.HasPrefix(line, "...") {
			typed += strings.TrimPrefix(strings.TrimPrefix(line, "..."), " ")
		} else {
			printed += line
		}
	}
	return typed, printed
}

// valuesProgram turns a `python values` sample into a program that prints
// every value, and lists what it should print.
func valuesProgram(code string) (src string, want []string) {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(code, "\n"), "\n") {
		expr, value := splitComment(line)
		if expr == "" || value == "" {
			b.WriteString(line + "\n")
			continue
		}
		fmt.Fprintf(&b, "print(repr(%s))\n", expr)
		want = append(want, value)
	}
	return b.String(), want
}

// splitComment splits a line of Nerve code into the code and the comment
// after it, without the #.
func splitComment(line string) (code, comment string) {
	toks, err := lexer.Lex(line)
	if err != nil {
		return line, ""
	}
	end := 0
	for _, t := range toks {
		if t.Text != "" || t.Kind == token.String {
			end = t.End.Col - 1
		}
	}
	runes := []rune(line)
	_, comment, _ = strings.Cut(string(runes[end:]), "#")
	return string(runes[:end]), strings.TrimSpace(comment)
}

func writeOutputs(t *testing.T, p *Page, outputs map[int]string) {
	path := filepath.Join("pages", p.Name+".md")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.SplitAfter(string(b), "\n")
	var out strings.Builder
	for i := 0; i < len(old); i++ {
		out.WriteString(old[i])
		got, ok := outputs[i+1]
		if !ok {
			continue
		}
		start := i + 1
		for i++; old[i] != "```\n"; i++ {
		}
		if was := strings.Join(old[start:i], ""); noTimes(was) == noTimes(got) {
			got = was
		}
		out.WriteString(got + old[i])
	}
	if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
