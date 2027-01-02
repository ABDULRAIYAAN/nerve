package lexer_test

import (
	"strings"
	"testing"
	"unicode"

	"github.com/ABDULRAIYAAN/nerve/internal/fuzzing"
	"github.com/ABDULRAIYAAN/nerve/internal/lexer"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// FuzzLex gives the lexer anything at all. It must return tokens or an error
// that points at a real place, and the tokens must cover the whole text:
// between two of them there can only be spaces and comments.
func FuzzLex(f *testing.F) {
	for _, s := range append(fuzzing.Programs(), fuzzing.Tricky()...) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		toks, err := lexer.Lex(src)
		if err != nil {
			if bad := fuzzing.CheckError(src, err); bad != nil {
				t.Fatalf("%q: %v", src, bad)
			}
			return
		}
		checkTokens(t, src, toks)
	})
}

func checkTokens(t *testing.T, src string, toks []token.Token) {
	t.Helper()
	if len(toks) == 0 || toks[len(toks)-1].Kind != token.EOF {
		t.Fatalf("%q: the last token isn't the end of the file", src)
	}
	var lines [][]rune
	for _, l := range strings.Split(strings.TrimPrefix(src, "\ufeff"), "\n") {
		lines = append(lines, []rune(l))
	}
	depth := 0
	at := token.Pos{Line: 1, Col: 1}
	for _, tk := range toks {
		if err := fuzzing.CheckPos(src, tk.Pos); err != nil {
			t.Fatalf("%q: %s token: %v", src, tk, err)
		}
		switch tk.Kind {
		case token.Indent:
			depth++
			continue
		case token.Dedent:
			if depth--; depth < 0 {
				t.Fatalf("%q: a block ends that never started", src)
			}
			continue
		case token.Newline:
			continue
		}
		for at.Line < tk.Pos.Line {
			checkSkipped(t, src, lines[at.Line-1][at.Col-1:])
			at = token.Pos{Line: at.Line + 1, Col: 1}
		}
		if at.Line > tk.Pos.Line || at.Col > tk.Pos.Col {
			t.Fatalf("%q: %s token at %s starts before the last one ended, at %s", src, tk, tk.Pos, at)
		}
		checkSkipped(t, src, lines[at.Line-1][at.Col-1:tk.Pos.Col-1])
		at = tk.End
	}
	if depth != 0 {
		t.Fatalf("%q: %d blocks never end", src, depth)
	}
}

// checkSkipped fails if text the lexer left out is more than spaces and a comment.
func checkSkipped(t *testing.T, src string, text []rune) {
	t.Helper()
	for _, r := range text {
		if r == '#' {
			return
		}
		if !unicode.IsSpace(r) {
			t.Fatalf("%q: the lexer skipped %q", src, string(text))
		}
	}
}
