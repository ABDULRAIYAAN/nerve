// Package runner runs a Nerve source text and returns everything it printed
// as plain text. The browser playground uses it.
package runner

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/format"
	"github.com/ABDULRAIYAAN/nerve/internal/interp"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
	"github.com/ABDULRAIYAAN/nerve/internal/types"
)

// MaxSteps is how much work one playground run may do.
const MaxSteps = 5_000_000

// MaxMemory is how many bytes of text and lists one playground run may make.
const MaxMemory = 512 << 20

// MaxOutput is how many bytes of output the page shows.
const MaxOutput = 1 << 20

// screen keeps what a program prints, up to MaxOutput.
type screen struct {
	text bytes.Buffer
	full bool
}

func (s *screen) Write(p []byte) (int, error) {
	if s.full {
		return len(p), nil
	}
	if room := MaxOutput - s.text.Len(); len(p) > room {
		s.text.Write(bytes.ToValidUTF8(p[:room], nil))
		s.full = true
		return len(p), nil
	}
	return s.text.Write(p)
}

func (s *screen) String() string {
	if s.full {
		return s.text.String() + "\n... the rest isn't shown, this is the first 1 MB\n"
	}
	return s.text.String()
}

// MaxNesting keeps a run well inside the browser's call stack. Node stops
// somewhere after 2,400.
const MaxNesting = 500

// Result is what a run produced.
type Result struct {
	Output string
	OK     bool
}

// Run does "run", "test", "check" or "fmt" on src, with a sandboxed file
// system. For "fmt", Output is the formatted source.
func Run(src, mode string, seed int64) Result {
	const file = "main.nrv"
	var out bytes.Buffer
	if mode == "fmt" {
		formatted, err := format.Source(src)
		if err != nil {
			return Result{Output: diag.Render(file, src, err)}
		}
		return Result{Output: formatted, OK: true}
	}
	prog, err := parser.Parse(src)
	if err != nil {
		return Result{Output: diag.Render(file, src, err)}
	}
	errs := check.Check(prog)
	if len(errs) == 0 {
		errs = types.Check(prog)
	}
	if len(errs) > 0 {
		for _, e := range errs {
			out.WriteString(diag.Render(file, src, e))
		}
		fmt.Fprintf(&out, "%d problem%s found\n", len(errs), plural(len(errs)))
		return Result{Output: out.String()}
	}
	printed := &screen{}
	in := interp.NewVM(printed)
	in.MaxSteps, in.MaxMemory, in.MaxNesting = MaxSteps, MaxMemory, MaxNesting
	in.ProvideSandbox()
	switch mode {
	case "check":
		return Result{Output: "no problems found\n", OK: true}
	case "test":
		in.Seed = seed
		return runTests(in, prog, src, file, &out)
	}
	if err := in.Run(prog); err != nil {
		if a, ok := err.(*interp.AssertError); ok {
			err = diag.New("assertion failed", a.At, "%s", a.Msg)
		}
		return Result{Output: printed.String() + diag.Render(file, src, err)}
	}
	return Result{Output: printed.String(), OK: true}
}

func runTests(in *interp.Interp, prog *ast.Program, src, file string, out *bytes.Buffer) Result {
	start := time.Now()
	printed := &screen{}
	in.Out = printed
	results, err := in.RunTests(prog, "")
	if err != nil {
		out.WriteString(diag.Render(file, src, err))
		return Result{Output: out.String()}
	}
	if len(results) == 0 {
		out.WriteString("no tests in this file. Add one like:\n\ntest \"it adds\":\n    assert 1 + 1 == 2\n")
		return Result{Output: out.String(), OK: true}
	}
	passed, failed := 0, 0
	for _, r := range results {
		if r.Passed {
			passed++
			extra := ""
			if r.Cases > 1 {
				extra = fmt.Sprintf(" (%d inputs)", r.Cases)
			}
			if r.Orders > 1 {
				extra = fmt.Sprintf(" (%d orders)", r.Orders)
			}
			fmt.Fprintf(out, "PASS  %s%s\n", r.Name, extra)
			continue
		}
		failed++
		fmt.Fprintf(out, "FAIL  %s\n", r.Name)
		inner := r.Err
		if pf, ok := r.Err.(*interp.PropertyFailure); ok {
			fmt.Fprintf(out, "      failed on input %d of %d\n", pf.Case, pf.Cases)
			if pf.Shrinks > 0 {
				fmt.Fprintf(out, "      smallest failing input: %s\n", pf.Input)
				fmt.Fprintf(out, "      (shrunk from %s in %d step%s)\n", pf.Original, pf.Shrinks, plural(pf.Shrinks))
			} else {
				fmt.Fprintf(out, "      failing input: %s\n", pf.Input)
			}
			writeTurns(out, pf.Turns)
			inner = pf.Err
		}
		if of, ok := r.Err.(*interp.OrderFailure); ok {
			fmt.Fprintf(out, "      failed in order %d of %d\n", of.Order, of.Orders)
			writeTurns(out, of.Turns)
			inner = of.Err
		}
		for _, line := range strings.Split(strings.TrimRight(diag.Render(file, src, inner), "\n"), "\n") {
			out.WriteString("      " + line + "\n")
		}
	}
	if text := printed.String(); text != "" {
		out.WriteString("\nprinted by the tests:\n")
		out.WriteString(text)
	}
	fmt.Fprintf(out, "\n%d passed, %d failed in %s\n", passed, failed, time.Since(start).Round(time.Microsecond))
	return Result{Output: out.String(), OK: failed == 0}
}

// writeTurns shows what the branches of a race or parallel block did last.
func writeTurns(out *bytes.Buffer, turns []interp.Turn) {
	if len(turns) == 0 {
		return
	}
	out.WriteString("      what happened, in order:\n")
	for _, line := range interp.TurnLines(turns) {
		out.WriteString("        " + line + "\n")
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
