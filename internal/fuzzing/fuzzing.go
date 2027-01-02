// Package fuzzing holds what the fuzz tests share: programs to start from, a
// way to build programs out of whole words, and the checks on positions.
package fuzzing

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Programs returns the source of every .nrv file in the repo.
func Programs() []string {
	_, here, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(here), "..", "..")
	var out []string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".nrv") {
			if b, err := os.ReadFile(path); err == nil {
				out = append(out, string(b))
			}
		}
		return nil
	})
	return out
}

// Tricky returns short sources that are easy to get wrong: odd line endings,
// text cut off half way, strange characters and deep nesting.
func Tricky() []string {
	return []string{
		"", "\n", "\r", "\t", "#", "\"", "\\", "\x00", "\xff", "\ufeff", "\ue000",
		"x = 1", "x = 1\r\ny = 2\r\n", "x = 1\ry = 2", "\tx", "  x\n y",
		"\"a\\", "\"a\\\n\"", "\"{", "\"{}\"", "\"{\\\"{1}\\\"}\"", "\"\\{\"", "\"\ue000\"",
		"1_", "1__0", "1.", "1.5.2", "1e5", "99999999999999999999", "-9223372036854775808",
		"if x: y = 1 # c", "if x:\n\t# c\n\ty\n# d\n", "(\n  # c\n1)", "x = [1,\n\n\n2]",
		"((((((((((((((((1))))))))))))))))", "a not in b", "not not a", "- - 1", "a--b",
		"lambda: lambda x, y: x", "try try f()??", "case case", "f(a=1, b = -2)", "x = {\"a\": -1}",
	}
}

var words = []string{
	"def", "return", "if", "elif", "else", "while", "for", "in", "break", "continue", "pass",
	"true", "false", "nil", "and", "or", "not", "test", "assert", "needs", "fails", "fail", "try",
	"lambda", "service", "layer", "as", "struct", "match", "case", "import", "from", "provide",
	"race", "parallel", "do",
	"+", "-", "*", "/", "%", "=", "+=", "-=", "*=", "/=", "==", "!=", "<", "<=", ">", ">=",
	"->", "?", "??", "(", ")", "[", "]", "{", "}", ",", "|", ":", ".",
	"x", "y", "xs", "f", "g", "print", "len", "User", "NotFound", "Fs", "Clock", "MemFs",
	"FixedClock", "int", "str", "list", "_", "0", "1", "25", "1_000", "2.5",
	"\"\"", "\"a\"", "\"{x}\"", "\"{f(x)?} b\"", "\"\\{\\n\"", "# note",
	"def f(x):", "if x:", "else:", "match x:", "case _:", "parallel:", "race:", "do:", "test \"t\":",
	"provide MemFs:", "struct User:", "service Web:", "layer W for Web:", "x: int", "print(x)",
}

// Program turns bytes into a program made of whole words, so the fuzzer gets
// past the lexer much more often than with random letters. The high values
// start a new line, indented by up to five levels.
func Program(data []byte) string {
	var b strings.Builder
	space := false
	for _, c := range data {
		if n := int(c) - (256 - 48); n >= 0 {
			b.WriteString("\n" + strings.Repeat("    ", n%6))
			space = false
			continue
		}
		if space {
			b.WriteByte(' ')
		}
		b.WriteString(words[int(c)%len(words)])
		space = true
	}
	return b.String()
}

var word = regexp.MustCompile(`"(\\.|[^"\\\n])*"|#[^\n]*|\w+|\n *|[^\w\s]+`)

// Edit changes a few words of a program. Every four bytes of data make one
// change, usually to something of the same sort: a name for another name, an
// operator for another operator, or a line copied to another place. The result
// is often still a valid program, or nearly, which is where mistakes hide.
func Edit(src string, data []byte) string {
	for ; len(data) >= 4; data = data[4:] {
		all := word.FindAllStringIndex(src, -1)
		if len(all) == 0 {
			return src
		}
		at := all[(int(data[0])<<8|int(data[1]))%len(all)]
		old := src[at[0]:at[1]]
		other := words[int(data[3])%len(words)]
		switch data[2] % 10 {
		case 0, 1, 2, 3, 4:
			var like []string
			for _, w := range all {
				if t := src[w[0]:w[1]]; sortOf(t) == sortOf(old) && t != old {
					like = append(like, t)
				}
			}
			if len(like) > 0 {
				other = like[(int(data[2]/10)<<8|int(data[3]))%len(like)]
			}
			src = src[:at[0]] + other + src[at[1]:]
		case 5:
			src = src[:at[0]] + other + src[at[1]:]
		case 6:
			src = src[:at[0]] + other + " " + src[at[0]:]
		case 7:
			src = src[:at[0]] + src[at[1]:]
		default:
			lines := strings.Split(src, "\n")
			from := strings.TrimLeft(lines[(int(data[2]/10)<<8|int(data[3]))%len(lines)], " ")
			to := lines[strings.Count(src[:at[0]], "\n")]
			indent := to[:len(to)-len(strings.TrimLeft(to, " "))]
			i := strings.LastIndexByte(src[:at[0]], '\n') + 1
			src = src[:i] + indent + from + "\n" + src[i:]
		}
	}
	return src
}

// sortOf groups words that can stand in the same places.
func sortOf(w string) byte {
	switch c := w[0]; {
	case c == '"' || c == '#' || c == '\n':
		return c
	case c >= '0' && c <= '9':
		return '0'
	case strings.ContainsRune("+-*/%=<>!?", rune(c)):
		return '+'
	case token.Keywords[w] != 0:
		return 'k'
	case c >= 'A' && c <= 'Z':
		return 'A'
	case c == '_' || c >= 'a' && c <= 'z':
		return 'a'
	}
	return '.'
}

// CheckError reports what is wrong with an error about src: it must say
// something and point at a place that exists.
func CheckError(src string, err error) error {
	e, ok := err.(*diag.Error)
	if !ok {
		return fmt.Errorf("error without a position: %v", err)
	}
	if e.Msg == "" {
		return fmt.Errorf("error without a message at %s", e.Pos)
	}
	if strings.Contains(e.Msg, "%!") {
		return fmt.Errorf("badly formatted message: %s", e.Msg)
	}
	if err := CheckPos(src, e.Pos); err != nil {
		return fmt.Errorf("%v: %s", err, e.Msg)
	}
	return nil
}

// CheckPos reports an error if p isn't a place in src. Just after the end of
// a line, where something is missing, counts as a place.
func CheckPos(src string, p token.Pos) error {
	lines := strings.Split(strings.TrimPrefix(src, "\uFEFF"), "\n")
	if p.Line < 1 || p.Line > len(lines) {
		return fmt.Errorf("line %d doesn't exist, the source has %d", p.Line, len(lines))
	}
	if width := len([]rune(lines[p.Line-1])); p.Col < 1 || p.Col > width+1 {
		return fmt.Errorf("line %d has no column %d", p.Line, p.Col)
	}
	return nil
}
