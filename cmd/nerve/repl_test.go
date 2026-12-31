package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRepl(t *testing.T) {
	input := `1 + 2
x = 10
x * 2
def double(n):
    return n * 2

double(x)
print("hi {x}")
nope
y = parse_int("5")
try parse_int("five")
struct P:
    a: int

P(3)
:reset
x
`
	var out bytes.Buffer
	repl(strings.NewReader(input), &out, false)
	got := out.String()
	for _, want := range []string{
		"3\n", "20\n", "hi 10\n",
		"'nope' is not defined",
		"parse_int() can fail with Malformed",
		"<error Malformed", "P(a=3)", "forgot everything",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in output:\n%s", want, got)
		}
	}
	if strings.Count(got, "'x' is not defined") != 1 {
		t.Errorf("after :reset, x should be undefined exactly once:\n%s", got)
	}
}
