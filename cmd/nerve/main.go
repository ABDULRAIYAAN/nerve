// Command nerve runs, checks and tests Nerve programs.
//
//	nerve run file.nrv       check a program, then run it
//	nerve test [path] [-k x] run the test blocks in a file or folder
//	nerve check [path]       only check, don't run
//	nerve fmt [path]         rewrite files in the standard style
//	nerve bytecode file.nrv  show the instructions a program compiles to
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/bytecode"
	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/format"
	"github.com/ABDULRAIYAAN/nerve/internal/interp"
	"github.com/ABDULRAIYAAN/nerve/internal/loader"
	"github.com/ABDULRAIYAAN/nerve/internal/types"
)

const version = "0.1.0"

const usage = `Nerve %s: a language where every function says what it touches.

Usage:
  nerve run <file.nrv>              check a program, then run it
  nerve test [file or folder] [-k name] [--seed n] [--cases n]
                                    run test blocks (default: this folder)
  nerve check [file or folder]      find mistakes without running anything
  nerve fmt [--check] [file or folder]
                                    rewrite files in the standard style (--check: only list them)
  nerve bytecode <file.nrv>         show the instructions a program compiles to
  nerve                             start the interactive prompt (also: nerve repl)
  nerve version                     print the version

run and test take --engine vm (the default, compiles to bytecode) or
--engine tree (walks the syntax tree: slower, same results).

test repeats a test with generated inputs, or with race or parallel blocks,
100 times. --cases changes how many, --seed repeats a run exactly.
`

var color = isTerminal()

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		if stdinIsTerminal() {
			repl(os.Stdin, os.Stdout, true)
			return 0
		}
		fmt.Printf(usage, version)
		return 0
	}
	engine, args, err := takeEngine(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nerve:", err)
		return 2
	}
	switch args[0] {
	case "repl":
		repl(os.Stdin, os.Stdout, stdinIsTerminal())
		return 0
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "nerve run: which file? e.g. nerve run hello.nrv")
			return 2
		}
		return cmdRun(args[1], engine)
	case "test":
		return cmdTest(args[1:], engine)
	case "check":
		path := "."
		if len(args) > 1 {
			path = args[1]
		}
		return cmdCheck(path)
	case "fmt":
		return cmdFmt(args[1:])
	case "bytecode":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "nerve bytecode: which file? e.g. nerve bytecode hello.nrv")
			return 2
		}
		return cmdBytecode(args[1])
	case "version", "--version", "-v":
		fmt.Println("nerve", version)
		return 0
	case "help", "--help", "-h":
		fmt.Printf(usage, version)
		return 0
	}
	if strings.HasSuffix(args[0], ".nrv") {
		return cmdRun(args[0], engine)
	}
	fmt.Fprintf(os.Stderr, "nerve: unknown command %q\n\n", args[0])
	fmt.Printf(usage, version)
	return 2
}

// takeEngine finds `--engine name` in the arguments and returns a function
// that makes an interpreter of that kind, and the arguments without it.
func takeEngine(args []string) (func(io.Writer) *interp.Interp, []string, error) {
	engine := interp.NewVM
	rest := []string{args[0]}
	for i := 1; i < len(args); i++ {
		if args[i] != "--engine" || (args[0] != "run" && args[0] != "test" && !strings.HasSuffix(args[0], ".nrv")) {
			rest = append(rest, args[i])
			continue
		}
		i++
		name := ""
		if i < len(args) {
			name = args[i]
		}
		switch name {
		case "vm":
			engine = interp.NewVM
		case "tree":
			engine = interp.New
		default:
			return nil, nil, fmt.Errorf("--engine needs vm or tree, not %q", name)
		}
	}
	return engine, rest, nil
}

// load reads a file and everything it imports, checks them all and prints
// any problems.
func load(path string) (*loader.Project, bool) {
	pr, p := loader.Load(path)
	if p != nil {
		if p.File != nil {
			printErr(p.Path, p.File.Src, p.Err)
		} else {
			fmt.Fprintln(os.Stderr, "nerve:", p.Err)
		}
		return nil, false
	}
	mods := pr.Programs()
	files := []*loader.File{}
	for _, name := range pr.Order {
		files = append(files, pr.Modules[name])
	}
	files = append(files, pr.Main)
	total := 0
	for _, f := range files {
		errs := check.CheckModules(f.Prog, mods)
		if len(errs) == 0 {
			errs = types.CheckModules(f.Prog, mods)
		}
		for _, e := range errs {
			printErr(f.Path, f.Src, e)
		}
		total += len(errs)
	}
	if total > 0 {
		fmt.Fprintf(os.Stderr, "%d problem%s found in %s\n", total, plural(total), path)
		return nil, false
	}
	return pr, true
}

// missing says so, and returns true, if there is no file at path. That is a
// wrong command, not a mistake in a program.
func missing(cmd, path string) bool {
	_, err := os.Stat(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nerve %s: there is no file %s\n", cmd, path)
	}
	return err != nil
}

func cmdRun(path string, engine func(io.Writer) *interp.Interp) int {
	if missing("run", path) {
		return 2
	}
	pr, ok := load(path)
	if !ok {
		return 1
	}
	in := engine(os.Stdout)
	in.Modules = pr.Programs()
	in.ProvideReal()
	if err := in.Run(pr.Main.Prog); err != nil {
		if a, ok := err.(*interp.AssertError); ok {
			err = diag.New("assertion failed", a.At, "%s", a.Msg)
		}
		file, src := pr.Locate(err)
		printErr(file, src, err)
		return 1
	}
	return 0
}

func cmdBytecode(path string) int {
	if missing("bytecode", path) {
		return 2
	}
	pr, ok := load(path)
	if !ok {
		return 1
	}
	fmt.Print(bytecode.Disassemble(pr.Main.Prog))
	return 0
}

func cmdCheck(path string) int {
	files, err := nrvFiles(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nerve check:", err)
		return 2
	}
	bad := 0
	for _, f := range files {
		if _, ok := load(f); !ok {
			bad++
		}
	}
	if bad > 0 {
		return 1
	}
	fmt.Printf("%s %d file%s, no problems\n", paint("32", "ok"), len(files), plural(len(files)))
	return 0
}

func cmdTest(args []string, engine func(io.Writer) *interp.Interp) int {
	path, filter := ".", ""
	seed, cases := time.Now().UnixNano()%1_000_000, 0
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-k" && i+1 < len(args):
			filter = args[i+1]
			i++
		case args[i] == "--seed" && i+1 < len(args):
			n, err := strconv.ParseInt(args[i+1], 10, 64)
			if err != nil {
				fmt.Fprintln(os.Stderr, "nerve test: --seed needs a number")
				return 2
			}
			seed = n
			i++
		case args[i] == "--cases" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				fmt.Fprintln(os.Stderr, "nerve test: --cases needs a positive number")
				return 2
			}
			cases = n
			i++
		default:
			path = args[i]
		}
	}
	files, err := nrvFiles(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nerve test:", err)
		return 2
	}
	start := time.Now()
	passed, failed, broken := 0, 0, 0
	for _, f := range files {
		pr, ok := load(f)
		if !ok {
			broken++
			continue
		}
		hasTests := false
		for _, s := range pr.Main.Prog.Stmts {
			if _, ok := s.(*ast.Test); ok {
				hasTests = true
				break
			}
		}
		if !hasTests {
			continue
		}
		in := engine(os.Stdout)
		in.Modules = pr.Programs()
		in.Seed, in.Cases = seed, cases
		results, err := in.RunTests(pr.Main.Prog, filter)
		if err != nil {
			file, src := pr.Locate(err)
			printErr(file, src, err)
			broken++
			continue
		}
		if len(results) == 0 {
			continue
		}
		fmt.Println(paint("1", f))
		for _, r := range results {
			if r.Passed {
				passed++
				extra := ""
				if r.Cases > 1 {
					extra = fmt.Sprintf("%d inputs, ", r.Cases)
				}
				if r.Orders > 1 {
					extra = fmt.Sprintf("%d orders, ", r.Orders)
				}
				fmt.Printf("  %s  %s %s\n", paint("32", "PASS"), r.Name, paint("2", extra+fmtDur(r.Duration)))
				continue
			}
			failed++
			fmt.Printf("  %s  %s\n", paint("31", "FAIL"), r.Name)
			inner := r.Err
			if pf, ok := r.Err.(*interp.PropertyFailure); ok {
				fmt.Printf("        failed on input %d of %d\n", pf.Case, pf.Cases)
				if pf.Shrinks > 0 {
					fmt.Printf("        smallest failing input: %s\n", paint("1", pf.Input))
					fmt.Printf("        %s\n", paint("2", fmt.Sprintf("(shrunk from %s in %d step%s)", pf.Original, pf.Shrinks, plural(pf.Shrinks))))
				} else {
					fmt.Printf("        failing input: %s\n", paint("1", pf.Input))
				}
				fmt.Printf("        replay: nerve test %s -k %q --seed %d\n", f, r.Name, pf.Seed)
				printTurns(pf.Turns)
				inner = pf.Err
			}
			if of, ok := r.Err.(*interp.OrderFailure); ok {
				fmt.Printf("        failed in order %d of %d\n", of.Order, of.Orders)
				fmt.Printf("        replay: nerve test %s -k %q --seed %d\n", f, r.Name, of.Seed)
				printTurns(of.Turns)
				inner = of.Err
			}
			file, src := pr.Locate(inner)
			for _, line := range strings.Split(strings.TrimRight(diag.Render(file, src, inner), "\n"), "\n") {
				fmt.Println("        " + line)
			}
		}
	}
	summary := fmt.Sprintf("%d passed, %d failed", passed, failed)
	if broken > 0 {
		summary += fmt.Sprintf(", %d file%s didn't load", broken, plural(broken))
	}
	summary += " " + paint("2", "in "+fmtDur(time.Since(start)))
	if passed+failed+broken == 0 {
		fmt.Println("no tests found")
		return 0
	}
	if failed > 0 || broken > 0 {
		fmt.Println(paint("31", summary))
		return 1
	}
	fmt.Println(paint("32", summary))
	return 0
}

// printTurns shows what the branches of a race or parallel block did last.
func printTurns(turns []interp.Turn) {
	if len(turns) == 0 {
		return
	}
	fmt.Println("        what happened, in order:")
	for _, line := range interp.TurnLines(turns) {
		fmt.Println(paint("2", "          "+line))
	}
}

func cmdFmt(args []string) int {
	path, checkOnly := ".", false
	for _, a := range args {
		if a == "--check" {
			checkOnly = true
		} else {
			path = a
		}
	}
	files, err := nrvFiles(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "nerve fmt:", err)
		return 2
	}
	changed, failed := 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "nerve fmt:", err)
			failed++
			continue
		}
		out, err := format.Source(string(b))
		if err != nil {
			printErr(f, string(b), err)
			failed++
			continue
		}
		if out == string(b) {
			continue
		}
		changed++
		if checkOnly {
			fmt.Println(f)
			continue
		}
		info, _ := os.Stat(f)
		if err := os.WriteFile(f, []byte(out), info.Mode().Perm()); err != nil {
			fmt.Fprintln(os.Stderr, "nerve fmt:", err)
			failed++
			continue
		}
		fmt.Println("formatted", f)
	}
	if failed > 0 || (checkOnly && changed > 0) {
		return 1
	}
	return 0
}

func nrvFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("there is no file or folder %s", path)
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	var files []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != path && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".nrv") {
			files = append(files, p)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func printErr(path, src string, err error) {
	out := diag.Render(path, src, err)
	if color {
		if i := strings.Index(out, ":"); i > 0 {
			out = paint("1;31", out[:i]) + out[i:]
		}
	}
	fmt.Fprint(os.Stderr, out)
}

func paint(code, s string) string {
	if !color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		return fmt.Sprintf("%dµs", d.Microseconds())
	case d < time.Second:
		return fmt.Sprintf("%.1fms", float64(d.Microseconds())/1000)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func isTerminal() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
