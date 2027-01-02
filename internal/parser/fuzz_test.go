package parser_test

import (
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/fuzzing"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
)

// FuzzParse gives the parser anything at all. It must return a program or an
// error that points at a real place.
func FuzzParse(f *testing.F) {
	for _, s := range append(fuzzing.Programs(), fuzzing.Tricky()...) {
		f.Add(s)
	}
	f.Fuzz(checkParse)
}

// FuzzParseWords does the same with programs made of whole words.
func FuzzParseWords(f *testing.F) {
	f.Add([]byte{0})
	f.Add([]byte("a few bytes to start from"))
	f.Fuzz(func(t *testing.T, data []byte) { checkParse(t, fuzzing.Program(data)) })
}

func checkParse(t *testing.T, src string) {
	prog, err := parser.Parse(src)
	if err != nil {
		if bad := fuzzing.CheckError(src, err); bad != nil {
			t.Fatalf("%q: %v", src, bad)
		}
		return
	}
	if prog == nil {
		t.Fatalf("%q: no program and no error", src)
	}
}
