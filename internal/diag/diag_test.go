package diag

import (
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

func TestRender(t *testing.T) {
	long := strings.Repeat("a", 500) + "!" + strings.Repeat("b", 500)
	cases := []struct {
		name, src string
		line, col int
		want      string
	}{
		{"middle", "one\ntwo words\n", 2, 5, " 2 | two words\n   |     ^\n"},
		{"end of line", "ab", 1, 3, " 1 | ab\n   |   ^\n"},
		{"tab", "\tx y", 1, 4, " 1 | \tx y\n   | \t  ^\n"},
		{"windows", "ab\r\ncd\r\n", 1, 2, " 1 | ab\n   |  ^\n"},
		{"byte order mark", "\uFEFFab", 1, 2, " 1 | ab\n   |  ^\n"},
		{"terminal codes", "a\x1b[2Jb", 1, 2, " 1 | a\uFFFD[2Jb\n   |  ^\n"},
		{"long line", long, 1, 501, " 1 | ..." + strings.Repeat("a", 60) + "!" + strings.Repeat("b", 59) + "...\n   | " + strings.Repeat(" ", 63) + "^\n"},
		{"long line, start", long, 1, 2, " 1 | " + strings.Repeat("a", 61) + "...\n   |  ^\n"},
		{"bad column", "ab", 1, -3, " 1 | ab\n   | ^\n"},
	}
	for _, c := range cases {
		got := Render("f.nrv", c.src, New("syntax error", token.Pos{Line: c.line, Col: c.col}, "oops"))
		if !strings.HasPrefix(got, "syntax error: oops\n  --> f.nrv:") || !strings.HasSuffix(got, "   |\n"+c.want) {
			t.Errorf("%s:\ngot\n%s\nwant the end to be\n%s", c.name, got, c.want)
		}
	}
	if got := Render("f.nrv", "ab", New("syntax error", token.Pos{Line: 9, Col: 1}, "oops")); strings.Contains(got, "|") {
		t.Errorf("a line that doesn't exist: got\n%s", got)
	}
}
