// Command nerve runs, checks and tests Nerve programs.
//
//	nerve run file.nrv       check a program, then run it
//	nerve test [path] [-k x] run the test blocks in a file or folder
//	nerve check [path]       only check, don't run
//	nerve fmt [path]         rewrite files in the standard style
//	nerve bytecode file.nrv  show the instructions a program compiles to
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	"github.com/ABDULRAIYAAN/nerve/internal/version"
)

const usage = `Nerve %s: a language where every function says what it touches.

Usage:
  nerve run <file.nrv>              check a program, then run it
  nerve test [files or folders] [-k name] [--seed n] [--cases n]
                                    run test blocks (default: this folder)
  nerve check [files or folders]    find mistakes without running anything
  nerve fmt [--check] [files or folders]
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
		fmt.Printf(usage, version.Version)
		return 0
	}
	cmd, rest := args[0], args[1:]
	if strings.HasSuffix(cmd, ".nrv") {
		cmd, rest = "run", args // nerve file.nrv is short for nerve run file.nrv
	}
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println("nerve", version.Version)
		return 0
	case "help", "--help", "-h":
		fmt.Printf(usage, version.Version)
		return 0
	}
	takes, ok := commands[cmd]
	if !ok {
		fmt.Fprintf(os.Stderr, "nerve: unknown command %q\n\n", cmd)
		fmt.Printf(usage, version.Version)
		return 2
	}
	paths, opts, err := options(rest, takes)
	if err == errHelp {
		fmt.Printf(usage, version.Version)
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "nerve %s: %v\n", cmd, err)
		return 2
	}
	engine, ok := engines[opts["--engine"]]
	if !ok {
		fmt.Fprintf(os.Stderr, "nerve %s: --engine needs vm or tree, not %q\n", cmd, opts["--engine"])
		return 2
	}
	switch cmd {
	case "repl":
		repl(os.Stdin, os.Stdout, stdinIsTerminal())
		return 0
	case "run", "bytecode":
		if !oneFile(cmd, paths) {
			return 2
		}
		if cmd == "run" {
			return cmdRun(paths[0], engine)
		}
		return cmdBytecode(paths[0])
	}
	files, err := nrvFiles(paths)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nerve %s: %v\n", cmd, err)
		return 2
	}
	switch cmd {
	case "check":
		return cmdCheck(files)
	case "fmt":
		_, checkOnly := opts["--check"]
		return cmdFmt(files, checkOnly)
	}
	return cmdTest(files, opts, engine)
}

// commands lists the options of each command, and whether a value follows.
var commands = map[string]map[string]bool{
	"run":      {"--engine": true},
	"test":     {"-k": true, "--seed": true, "--cases": true, "--engine": true},
	"check":    {},
	"fmt":      {"--check": false},
	"bytecode": {},
	"repl":     {},
}

var engines = map[string]func(io.Writer) *interp.Interp{"": interp.NewVM, "vm": interp.NewVM, "tree": interp.New}

var errHelp = errors.New("help")

// options splits what follows a command into paths and options. A value can
// be the next argument or come after a =, as in --seed=7.
func options(args []string, takes map[string]bool) (paths []string, opts map[string]string, err error) {
	opts = map[string]string{}
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			paths = append(paths, args[i])
			continue
		}
		name, value, hasValue := strings.Cut(args[i], "=")
		if name == "--help" || name == "-h" {
			return nil, nil, errHelp
		}
		needsValue, ok := takes[name]
		switch {
		case !ok && len(takes) == 0:
			return nil, nil, fmt.Errorf("there is no option %s, this command has none", name)
		case !ok:
			var names []string
			for n := range takes {
				names = append(names, n)
			}
			sort.Strings(names)
			return nil, nil, fmt.Errorf("there is no option %s. This command has: %s", name, strings.Join(names, ", "))
		case !needsValue && hasValue:
			return nil, nil, fmt.Errorf("%s doesn't take a value", name)
		case needsValue && !hasValue:
			if i++; i == len(args) {
				return nil, nil, fmt.Errorf("%s needs a value after it", name)
			}
			value = args[i]
		}
		opts[name] = value
	}
	return paths, opts, nil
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

// oneFile reports whether paths is one file that exists, and explains it if
// not. That is a wrong command, not a mistake in a program.
func oneFile(cmd string, paths []string) bool {
	problem := ""
	switch {
	case len(paths) == 0:
		problem = fmt.Sprintf("which file? e.g. nerve %s hello.nrv", cmd)
	case len(paths) > 1:
		problem = fmt.Sprintf("this takes one file, not %d", len(paths))
	default:
		if info, err := os.Stat(paths[0]); err != nil {
			problem = "there is no file " + paths[0]
		} else if info.IsDir() {
			problem = paths[0] + " is a folder, and this takes one file"
		}
	}
	if problem != "" {
		fmt.Fprintf(os.Stderr, "nerve %s: %s\n", cmd, problem)
	}
	return problem == ""
}

func cmdRun(path string, engine func(io.Writer) *interp.Interp) int {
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
	pr, ok := load(path)
	if !ok {
		return 1
	}
	fmt.Print(bytecode.Disassemble(pr.Main.Prog))
	return 0
}

func cmdCheck(files []string) int {
	if len(files) == 0 {
		fmt.Println("no .nrv files found")
		return 0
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

func cmdTest(files []string, opts map[string]string, engine func(io.Writer) *interp.Interp) int {
	filter := opts["-k"]
	seed, cases := time.Now().UnixNano()%1_000_000, 0
	var err error
	if v, ok := opts["--seed"]; ok {
		if seed, err = strconv.ParseInt(v, 10, 64); err != nil {
			fmt.Fprintf(os.Stderr, "nerve test: --seed needs a whole number, not %q\n", v)
			return 2
		}
	}
	if v, ok := opts["--cases"]; ok {
		if cases, err = strconv.Atoi(v); err != nil || cases < 1 {
			fmt.Fprintf(os.Stderr, "nerve test: --cases needs a whole number above 0, not %q\n", v)
			return 2
		}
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
		if filter != "" {
			fmt.Fprintf(os.Stderr, "nerve test: no test has %q in its name\n", filter)
			return 2
		}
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

func cmdFmt(files []string, checkOnly bool) int {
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

// nrvFiles lists the files to work on: the given ones, and every .nrv file in
// the given folders. Without paths that is the current folder.
func nrvFiles(paths []string) ([]string, error) {
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var files []string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("there is no file or folder %s", path)
		}
		if !info.IsDir() {
			files = append(files, filepath.Clean(path))
			continue
		}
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
		if err != nil {
			return nil, err
		}
	}
	// A file can be listed and be in a listed folder too.
	sort.Strings(files)
	return slices.Compact(files), nil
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
