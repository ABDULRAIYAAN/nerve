package format

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/fuzzing"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

// FuzzSource formats anything that parses. Formatting must work, keep every
// comment, and change nothing the second time.
func FuzzSource(f *testing.F) {
	for _, s := range append(fuzzing.Programs(), fuzzing.Tricky()...) {
		f.Add(s)
	}
	f.Fuzz(checkFormat)
}

// FuzzSourceWords does the same with programs made of whole words.
func FuzzSourceWords(f *testing.F) {
	f.Add([]byte{0})
	f.Add([]byte("a few bytes to start from"))
	f.Fuzz(func(t *testing.T, data []byte) { checkFormat(t, fuzzing.Program(data)) })
}

func checkFormat(t *testing.T, src string) {
	if _, err := parser.Parse(src); err != nil {
		return
	}
	once, err := Source(src)
	if err != nil {
		t.Fatalf("%q parses, but can't be formatted: %v", src, err)
	}
	twice, err := Source(once)
	if err != nil {
		t.Fatalf("%q was formatted to %q, which can't be formatted again: %v", src, once, err)
	}
	if once != twice {
		t.Fatalf("formatting isn't stable:\nsource %q\nonce   %q\ntwice  %q", src, once, twice)
	}
	if a, b := comments(src), comments(once); a != b {
		t.Fatalf("formatting changed the comments:\nsource %q\nresult %q", src, once)
	}
}

var stringOrComment = regexp.MustCompile(`"(\\.|[^"\\])*"|#[^\n]*`)

// comments returns every comment in src, without the spaces at their ends.
func comments(src string) string {
	var out []string
	for _, m := range stringOrComment.FindAllString(src, -1) {
		if m[0] == '#' {
			out = append(out, strings.TrimSpace(m))
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}
