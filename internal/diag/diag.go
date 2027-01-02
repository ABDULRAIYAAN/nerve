// Package diag formats Nerve errors so they point at the exact line and column.
package diag

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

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
		line, col := excerpt(lines[e.Pos.Line-1], e.Pos.Col-1)
		num := fmt.Sprintf("%d", e.Pos.Line)
		pad := strings.Repeat(" ", len(num))
		fmt.Fprintf(&b, " %s |\n", pad)
		fmt.Fprintf(&b, " %s | %s\n", num, string(line))
		// keep tabs so the caret lines up with the source line
		var caret strings.Builder
		for _, r := range line[:col] {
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

// Longer lines than maxLine are cut to what is around the error.
const (
	maxLine = 200
	around  = 60
)

// excerpt returns the part of a source line to show, and where the character
// at col is in it. Characters a terminal would act on become visible marks.
func excerpt(text string, col int) ([]rune, int) {
	line := []rune(strings.TrimRight(strings.TrimPrefix(text, "\uFEFF"), "\r"))
	for i, r := range line {
		if unicode.IsControl(r) && r != '\t' {
			line[i] = utf8.RuneError
		}
	}
	col = max(0, min(col, len(line)))
	if len(line) <= maxLine {
		return line, col
	}
	from, to := max(0, col-around), min(len(line), col+around)
	part := append([]rune(nil), line[from:to]...)
	col -= from
	if from > 0 {
		part = append([]rune("..."), part...)
		col += 3
	}
	if to < len(line) {
		part = append(part, []rune("...")...)
	}
	return part, col
}
