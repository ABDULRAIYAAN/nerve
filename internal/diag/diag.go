// Package diag formats Nerve errors so they point at the exact line and column.
package diag

import (
	"fmt"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Error is a located error from any stage of Nerve (lexing, parsing, running).
type Error struct {
	Kind string // "syntax error", "runtime error", "assertion failed", ...
	Msg  string
	Pos  token.Pos
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s at %s: %s", e.Kind, e.Pos, e.Msg)
}

// New makes a located error.
func New(kind string, pos token.Pos, format string, args ...any) *Error {
	return &Error{Kind: kind, Msg: fmt.Sprintf(format, args...), Pos: pos}
}

// Render prints an error with the offending source line and a caret under the column.
//
//	syntax error: expected ':' after if condition
//	  --> main.nrv:3:9
//	   |
//	 3 | if x > 1
//	   |         ^
func Render(file string, src string, err error) string {
	e, ok := err.(*Error)
	if !ok {
		return "error: " + err.Error()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", e.Kind, e.Msg)
	fmt.Fprintf(&b, "  --> %s:%d:%d\n", file, e.Pos.Line, e.Pos.Col)
	lines := strings.Split(src, "\n")
	if e.Pos.Line >= 1 && e.Pos.Line <= len(lines) {
		line := strings.TrimRight(lines[e.Pos.Line-1], "\r")
		num := fmt.Sprintf("%d", e.Pos.Line)
		pad := strings.Repeat(" ", len(num))
		fmt.Fprintf(&b, " %s |\n", pad)
		fmt.Fprintf(&b, " %s | %s\n", num, line)
		col := e.Pos.Col
		if col < 1 {
			col = 1
		}
		// keep tabs so the caret lines up with the source line
		prefix := []rune(line)
		if col-1 < len(prefix) {
			prefix = prefix[:col-1]
		}
		var caret strings.Builder
		for _, r := range prefix {
			if r == '\t' {
				caret.WriteRune('\t')
			} else {
				caret.WriteRune(' ')
			}
		}
		fmt.Fprintf(&b, " %s | %s^\n", pad, caret.String())
	}
	return b.String()
}
