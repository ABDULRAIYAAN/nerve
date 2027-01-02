package lexer

import (
	"strings"
	"testing"

	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

func kinds(t *testing.T, src string) string {
	t.Helper()
	toks, err := Lex(src)
	if err != nil {
		t.Fatalf("lex error: %v", err)
	}
	var parts []string
	for _, tk := range toks {
		parts = append(parts, tk.Kind.String())
	}
	return strings.Join(parts, " ")
}

func TestIndentation(t *testing.T) {
	src := "if x:\n    y = 1\n    if z:\n        w\nv\n"
	got := kinds(t, src)
	want := "if name : newline indent name = integer newline if name : newline indent name newline dedent dedent name newline end of file"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBlankLinesAndComments(t *testing.T) {
	src := "a = 1\n\n   # just a comment\n\nb = 2 # trailing\n"
	got := kinds(t, src)
	want := "name = integer newline name = integer newline end of file"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestNewlinesInsideBrackets(t *testing.T) {
	got := kinds(t, "xs = [\n    1,\n    2,\n]\n")
	want := "name = [ integer , integer , ] newline end of file"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestOperatorsAndKeywords(t *testing.T) {
	got := kinds(t, "def f() -> int needs Fs fails NotFound: return a ?? b?")
	want := "def name ( ) -> name needs name fails name : return name ?? name ? newline end of file"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestStrings(t *testing.T) {
	toks, err := Lex(`"a\tb\n\"q\" \{x}"`)
	if err != nil {
		t.Fatal(err)
	}
	if toks[0].Kind != token.String || toks[0].Text != "a\tb\n\"q\" "+string(Literal)+"{x}" {
		t.Errorf("got %q", toks[0].Text)
	}
}

func TestNumbers(t *testing.T) {
	toks, err := Lex("1_000 3.25 7")
	if err != nil {
		t.Fatal(err)
	}
	if toks[0].Text != "1000" || toks[1].Kind != token.Float || toks[2].Text != "7" {
		t.Errorf("got %v", toks)
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"x = \"open":          "never closed",
		"x = 'hi'":            "text goes in double quotes",
		"if a:\n    b\n  c\n": "indentation doesn't match",
		"x = 1 $ 2":           "unexpected character",
		"x = 12abc":           "right after a number",
		`x = "bad \q escape"`: "unknown escape",
	}
	for src, want := range cases {
		_, err := Lex(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Lex(%q) = %v, want error containing %q", src, err, want)
		}
	}
}

func TestErrorPositions(t *testing.T) {
	for _, c := range []struct{ src, at, want string }{
		{"\xff\xfex\x00=\x001\x00", "1:1", "saved as UTF-16"},
		{"x = 1\ny = \"caf\xe9\"\n", "2:9", "isn't UTF-8"},
		{"x = \"abc\\\ny = 1\n", "1:5", "never closed"},
		{"x = \"ab\\q\"\n", "1:8", "unknown escape \\q"},
		{"if a:\n\t\tb\n\tc\n", "3:2", "indentation doesn't match"},
	} {
		_, err := Lex(c.src)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "at "+c.at+":") {
			t.Errorf("Lex(%q) = %v, want %q at %s", c.src, err, c.want, c.at)
		}
	}
}

func TestByteOrderMark(t *testing.T) {
	toks, err := Lex("\uFEFFx = 1\n")
	if err != nil {
		t.Fatal(err)
	}
	if toks[0].Text != "x" || toks[0].Pos.Col != 1 {
		t.Errorf("first token is %v at %s", toks[0], toks[0].Pos)
	}
}

func TestPlainText(t *testing.T) {
	// Any character can be in a string, also the one that marks literal braces.
	toks, err := Lex(`"\{a} ` + string(Literal) + `{b}"`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := PlainText(toks[0].Text), "{a} "+string(Literal)+"{b}"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
