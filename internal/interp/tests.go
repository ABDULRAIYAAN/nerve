package interp

import (
	"io"
	"strings"
	"time"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
)

// TestResult is the outcome of one `test "name":` block.
type TestResult struct {
	Name     string
	Passed   bool
	Err      error
	Duration time.Duration
}

// RunTests runs the file's top-level code (so its functions exist), then runs
// every test block whose name contains filter.
//
// Tests start with no services provided. A test that touches Fs, Clock,
// Random or Env must say which layer to use with `provide`, so tests never
// read your real disk or depend on the real time by accident.
func (in *Interp) RunTests(prog *ast.Program, filter string) ([]TestResult, error) {
	// Run the file's top-level code quietly so its functions exist, but keep
	// its print output out of the test report.
	out := in.Out
	in.Out = io.Discard
	in.ProvideReal()
	err := in.Run(prog)
	in.Out = out
	if err != nil {
		return nil, err
	}
	in.ClearProviders()

	var results []TestResult
	for _, s := range prog.Stmts {
		t, ok := s.(*ast.Test)
		if !ok || !strings.Contains(t.Name, filter) {
			continue
		}
		start := time.Now()
		env := NewEnv(in.Globals)
		in.depth = 0
		c, v, err := in.execBlock(t.Body, env)
		if err == nil && c == ctrlReturn {
			if ev, ok := v.(*ErrorValue); ok {
				err = diag.New("test failed", ev.At, "failed with %s", ev.String())
			}
		}
		if a, ok := err.(*AssertError); ok {
			err = diag.New("assertion failed", a.At, "%s", a.Msg)
		}
		err = Unhandled(err)
		results = append(results, TestResult{Name: t.Name, Passed: err == nil, Err: err, Duration: time.Since(start)})
	}
	return results, nil
}
