package interp

import (
	"bytes"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
)

// TestResult is the outcome of one `test "name":` block.
type TestResult struct {
	Name     string
	Passed   bool
	Err      error
	Duration time.Duration
	Cases    int // inputs tried (1 for an ordinary test)
	Orders   int // orders tried for the branches of race and parallel blocks (1 if it has none)
}

// RunTests runs the file's top-level code (so its functions exist), then runs
// every test block whose name contains filter. The top-level code gets the
// services that were provided before, or else the real ones, as in a run.
//
// Tests start with no services provided. A test that touches Fs, Clock,
// Random or Env must say which layer to use with `provide`, so tests never
// read your real disk or depend on the real time by accident.
func (in *Interp) RunTests(prog *ast.Program, filter string) ([]TestResult, error) {
	// Run the file's top-level code quietly so its functions exist, but keep
	// its print output out of the test report.
	out := in.Out
	in.Out = io.Discard
	if in.providers == nil {
		in.ProvideReal()
	}
	err := in.Run(prog)
	in.Out = out
	if err != nil {
		return nil, err
	}
	in.ClearProviders()
	in.start = in.takeSnapshot()

	var results []TestResult
	for _, s := range prog.Stmts {
		t, ok := s.(*ast.Test)
		if !ok || !strings.Contains(t.Name, filter) {
			continue
		}
		start := time.Now()
		var err error
		cases, orders := 1, 1
		if len(t.Binders) > 0 {
			err = in.runProperty(t)
			cases = in.cases()
		} else {
			orders, err = in.runOrders(t)
		}
		results = append(results, TestResult{Name: t.Name, Passed: err == nil, Err: err, Duration: time.Since(start), Cases: cases, Orders: orders})
	}
	return results, nil
}

// cases is how often a test runs when one run doesn't say enough.
func (in *Interp) cases() int {
	if in.Cases > 0 {
		return in.Cases
	}
	return DefaultCases
}

// OrderFailure is a failure of a test with race or parallel blocks. It says
// in which order the branches took turns when it failed.
type OrderFailure struct {
	Order  int // which run failed; 1 is the order the branches are written in
	Orders int
	Seed   int64
	Turns  []Turn // the last turns before it failed
	Err    error
}

func (o *OrderFailure) Error() string {
	return fmt.Sprintf("failed in order %d: %v", o.Order, o.Err)
}

// TurnLines explains turns, one line of text for each.
func TurnLines(turns []Turn) []string {
	var out []string
	for _, t := range turns {
		line := fmt.Sprintf("the branch on line %d calls %s", t.Branch.Line, t.Call)
		if t.At.File != t.Branch.File {
			line += fmt.Sprintf(" (line %d of %s)", t.At.Line, path.Base(filepath.ToSlash(t.At.File)))
		} else if t.At.Line != t.Branch.Line {
			line += fmt.Sprintf(" (line %d)", t.At.Line)
		}
		out = append(out, line)
	}
	return out
}

// runOrders runs an ordinary test, and returns how many orders it tried. If
// the test has branches that could have taken turns differently, it runs again
// with the turns mixed by the seed, to find mistakes that only show up in
// some orders. What the repeats print is only shown when they fail.
//
// A test that used the real disk or waited for the real clock runs once: a
// second run might find files from the first, and would take as long again.
func (in *Interp) runOrders(t *ast.Test) (int, error) {
	out, orders := in.Out, in.cases()
	defer func() { in.Out = out }()
	for n := 1; ; n++ {
		var printed bytes.Buffer
		if n > 1 {
			in.Out = &printed
		}
		err := in.runOnce(t, nil, n)
		if err != nil && in.order.choices {
			out.Write(printed.Bytes())
			err = &OrderFailure{Order: n, Orders: orders, Seed: in.Seed, Turns: in.order.turns, Err: err}
		}
		if err != nil || n == orders || !in.order.choices || in.order.slept || in.order.disk {
			return n, err
		}
	}
}
