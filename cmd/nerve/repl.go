package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/interp"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
	"github.com/ABDULRAIYAAN/nerve/internal/types"
)

// repl reads Nerve code line by line and runs it. A line ending in ':' starts
// a block; an empty line ends it. A bare expression prints its value.
//
// Every snippet is checked together with the code typed before it, so names
// and functions from earlier lines are known, but only the new snippet runs.
func repl(in io.Reader, out io.Writer, prompt bool) {
	sc := bufio.NewScanner(in)
	vm := interp.NewVM(out)
	vm.ProvideReal()
	history := ""
	if prompt {
		fmt.Fprintf(out, "Nerve %s. Type code to run it, :help for help, :quit to leave.\n", version)
	}
	for {
		if prompt {
			fmt.Fprint(out, ">>> ")
		}
		if !sc.Scan() {
			if prompt {
				fmt.Fprintln(out)
			}
			return
		}
		line := sc.Text()
		switch strings.TrimSpace(line) {
		case "":
			continue
		case ":quit", ":q", "exit", "quit":
			return
		case ":help":
			fmt.Fprintln(out, "Type Nerve code. End a line with ':' to start a block, then an empty line to finish it.")
			fmt.Fprintln(out, "The real file system, clock, randomness and environment are provided, like in `nerve run`.")
			fmt.Fprintln(out, ":reset forgets everything, :quit leaves.")
			continue
		case ":reset":
			vm = interp.NewVM(out)
			vm.ProvideReal()
			history = ""
			fmt.Fprintln(out, "forgot everything")
			continue
		}
		snippet := line + "\n"
		if strings.HasSuffix(strings.TrimSpace(line), ":") {
			for {
				if prompt {
					fmt.Fprint(out, "... ")
				}
				if !sc.Scan() {
					break
				}
				next := sc.Text()
				if strings.TrimSpace(next) == "" {
					break
				}
				snippet += next + "\n"
			}
		}
		history = runSnippet(vm, history, snippet, out)
	}
}

// runSnippet checks and runs one snippet, and returns the new history.
func runSnippet(vm *interp.Interp, history, snippet string, out io.Writer) string {
	prog, err := parser.Parse(snippet)
	if err != nil {
		fmt.Fprint(out, diag.Render("<repl>", snippet, err))
		return history
	}
	full := history + snippet
	fullProg, err := parser.Parse(full)
	if err != nil {
		fmt.Fprint(out, diag.Render("<repl>", snippet, err))
		return history
	}
	offset := strings.Count(history, "\n")
	bad := false
	problems := check.Check(fullProg)
	if len(problems) == 0 {
		problems = types.Check(fullProg)
	}
	for _, e := range problems {
		if e.Pos.Line <= offset {
			continue // already reported when that line was typed
		}
		e.Pos.Line -= offset
		fmt.Fprint(out, diag.Render("<repl>", snippet, e))
		bad = true
	}
	if bad {
		return history
	}
	// A single bare expression prints its value, like Python.
	if len(prog.Stmts) == 1 {
		if es, ok := prog.Stmts[0].(*ast.ExprStmt); ok {
			if _, isCall := es.X.(*ast.Call); !isCall || !isPrint(es.X) {
				v, err := vm.EvalTop(es.X)
				if err != nil {
					fmt.Fprint(out, diag.Render("<repl>", snippet, err))
					return history
				}
				if _, isNil := v.(interp.Nil); !isNil {
					fmt.Fprintln(out, interp.Repr(v))
				}
				return full
			}
		}
	}
	if err := vm.Run(prog); err != nil {
		if a, ok := err.(*interp.AssertError); ok {
			err = diag.New("assertion failed", a.At, "%s", a.Msg)
		}
		fmt.Fprint(out, diag.Render("<repl>", snippet, err))
	}
	return full
}

func isPrint(e ast.Expr) bool {
	c, ok := e.(*ast.Call)
	if !ok {
		return false
	}
	id, ok := c.Fn.(*ast.Ident)
	return ok && id.Name == "print"
}
