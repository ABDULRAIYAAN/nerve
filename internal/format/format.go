// Package format rewrites Nerve source in one standard style, like gofmt.
//
// It works line by line from the tokens, so comments and blank lines stay
// where they were. It fixes indentation (4 spaces a level), spacing around
// operators and commas, and trailing spaces, and keeps at most two blank lines
// in a row. Before returning, it checks that the new text lexes to exactly
// the same tokens as the old, so formatting can never change what code means.
package format

import (
	"fmt"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/lexer"
	"github.com/ABDULRAIYAAN/nerve/internal/parser"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// Source formats src. It returns an error, and changes nothing, if src has a
// syntax error.
func Source(src string) (string, error) {
	src = lexer.WithoutBOM(src)
	if _, err := parser.Parse(src); err != nil {
		return "", err
	}
	toks, err := lexer.Lex(src)
	if err != nil {
		return "", err
	}
	out := render(src, toks)
	if err := sameTokens(src, out); err != nil {
		return "", err
	}
	return out, nil
}

// render builds the formatted text.
func render(src string, toks []token.Token) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")

	// Group the real tokens by line, and note the block depth and bracket
	// depth at the start of each line.
	byLine := map[int][]token.Token{}
	depthAt := map[int]int{}   // block depth of the statement on this line
	bracketAt := map[int]int{} // open brackets at the start of this line
	depth, brackets := 0, 0
	for _, t := range toks {
		switch t.Kind {
		case token.Indent:
			depth++
			continue
		case token.Dedent:
			depth--
			continue
		case token.Newline, token.EOF:
			continue
		}
		if _, seen := byLine[t.Pos.Line]; !seen {
			depthAt[t.Pos.Line] = depth
			bracketAt[t.Pos.Line] = brackets
		}
		byLine[t.Pos.Line] = append(byLine[t.Pos.Line], t)
		switch t.Kind {
		case token.LParen, token.LBracket, token.LBrace:
			brackets++
		case token.RParen, token.RBracket, token.RBrace:
			if brackets > 0 {
				brackets--
			}
		}
	}

	var b strings.Builder
	blank := 0
	lastDepth, lastLine := 0, 0
	started := false
	for i, raw := range lines {
		n := i + 1
		ts := byLine[n]
		code := strings.TrimRight(raw, " \t\r")
		if len(ts) == 0 {
			trimmed := strings.TrimSpace(code)
			if trimmed == "" {
				blank++
				continue
			}
			// A comment on its own line goes with whichever neighbouring
			// line it was indented like: usually the code below it.
			if started {
				writeBlanks(&b, blank)
			}
			blank = 0
			d := commentDepth(lines, n, byLine, depthAt, lastDepth, lastLine)
			b.WriteString(strings.Repeat("    ", d) + trimmed + "\n")
			started = true
			continue
		}
		if started {
			writeBlanks(&b, blank)
		}
		blank = 0
		started = true
		indent := depthAt[n] + bracketAt[n]
		if closesFirst(ts[0].Kind) && indent > depthAt[n] {
			indent--
		}
		lastDepth, lastLine = depthAt[n], n
		b.WriteString(strings.Repeat("    ", indent))
		b.WriteString(joinTokens(lines, ts, bracketAt[n]))
		if c := trailingComment(code, ts[len(ts)-1]); c != "" {
			b.WriteString("  " + c)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func writeBlanks(b *strings.Builder, n int) {
	if n > 2 {
		n = 2
	}
	for ; n > 0; n-- {
		b.WriteString("\n")
	}
}

// commentDepth picks the block depth for a comment on line n.
func commentDepth(lines []string, n int, byLine map[int][]token.Token, depthAt map[int]int, prevDepth, prevLine int) int {
	next, nextLine := -1, 0
	for m := n + 1; m <= len(lines); m++ {
		if len(byLine[m]) > 0 {
			next, nextLine = depthAt[m], m
			break
		}
	}
	c := leadingWidth(lines[n-1])
	if next < 0 {
		if prevLine == 0 {
			return 0
		}
		if c >= leadingWidth(lines[prevLine-1]) {
			return prevDepth
		}
		return 0
	}
	if prevLine == 0 {
		return next
	}
	pc, nc := leadingWidth(lines[prevLine-1]), leadingWidth(lines[nextLine-1])
	switch {
	case c == nc:
		return next
	case c == pc:
		return prevDepth
	case c > pc && c > nc:
		return max(prevDepth, next)
	case c < pc && c < nc:
		return min(prevDepth, next)
	}
	// between the two: the nearer one
	if abs(c-nc) <= abs(c-pc) {
		return next
	}
	return prevDepth
}

func leadingWidth(line string) int {
	w := 0
	for _, r := range line {
		switch r {
		case ' ':
			w++
		case '\t':
			w += lexer.TabWidth
		default:
			return w
		}
	}
	return w
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func closesFirst(k token.Kind) bool {
	return k == token.RParen || k == token.RBracket || k == token.RBrace
}

// trailingComment returns a `# ...` comment after the line's last token.
func trailingComment(code string, last token.Token) string {
	runes := []rune(code)
	start := last.End.Col - 1
	if start > len(runes) {
		return ""
	}
	rest := strings.TrimSpace(string(runes[start:]))
	if strings.HasPrefix(rest, "#") {
		return rest
	}
	return ""
}

// rawText is the token exactly as written, so strings keep their escapes
// and numbers keep their underscores.
func rawText(lines []string, t token.Token) string {
	runes := []rune(lines[t.Pos.Line-1])
	if t.Pos.Col-1 < 0 || t.End.Col-1 > len(runes) || t.End.Col < t.Pos.Col {
		return t.Text
	}
	return string(runes[t.Pos.Col-1 : t.End.Col-1])
}

var spacedKeywords = map[token.Kind]bool{
	token.If: true, token.Elif: true, token.While: true, token.For: true, token.In: true,
	token.Return: true, token.And: true, token.Or: true, token.Not: true, token.Assert: true,
	token.Needs: true, token.Fails: true, token.Fail: true, token.TryKw: true, token.Provide: true,
	token.Match: true, token.Case: true, token.Import: true, token.From: true, token.As: true,
	token.Def: true, token.Struct: true, token.Service: true, token.Layer: true, token.Test: true,
	token.Lambda: true, token.Else: true,
}

func isOperator(k token.Kind) bool {
	switch k {
	case token.Plus, token.Minus, token.Star, token.Slash, token.Percent, token.Assign,
		token.PlusEq, token.MinusEq, token.StarEq, token.SlashEq, token.Eq, token.NotEq,
		token.Lt, token.LtEq, token.Gt, token.GtEq, token.Arrow, token.Coalesce, token.Pipe:
		return true
	}
	return false
}

// valueEnd reports whether a token can end a value, so a following ( or [
// is a call or an index rather than the start of something new.
func valueEnd(k token.Kind) bool {
	switch k {
	case token.Name, token.String, token.Int, token.Float, token.RParen, token.RBracket,
		token.RBrace, token.True, token.False, token.Nil, token.Question:
		return true
	}
	return false
}

// joinTokens writes one line's tokens with standard spacing.
func joinTokens(lines []string, ts []token.Token, startBrackets int) string {
	var b strings.Builder
	depth := startBrackets
	unary := false // the previous token was a unary minus
	for i, t := range ts {
		text := rawText(lines, t)
		if i > 0 {
			p := ts[i-1]
			if space(p, t, depth, unary) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(text)
		unary = t.Kind == token.Minus && (i == 0 || isUnaryContext(ts[i-1], depth))
		switch t.Kind {
		case token.LParen, token.LBracket, token.LBrace:
			depth++
		case token.RParen, token.RBracket, token.RBrace:
			if depth > 0 {
				depth--
			}
		}
	}
	return b.String()
}

// isUnaryContext reports whether a minus after p is a negative sign.
func isUnaryContext(p token.Token, depth int) bool {
	if isOperator(p.Kind) {
		return true
	}
	switch p.Kind {
	case token.LParen, token.LBracket, token.LBrace, token.Comma, token.Colon:
		return true
	}
	return spacedKeywords[p.Kind]
}

func space(p, t token.Token, depth int, unary bool) bool {
	if unary {
		return false
	}
	// named arguments: f(name=value)
	if depth > 0 && (t.Kind == token.Assign || p.Kind == token.Assign) {
		return false
	}
	if p.Kind == token.Question && t.Kind == token.Question {
		return true // together they would be the operator ??
	}
	switch t.Kind {
	case token.RParen, token.RBracket, token.RBrace, token.Comma, token.Dot, token.Question:
		return false
	case token.Colon:
		return false
	}
	switch p.Kind {
	case token.LParen, token.LBracket, token.LBrace, token.Dot:
		return false
	case token.Comma, token.Colon:
		return true
	}
	switch t.Kind {
	case token.LParen, token.LBracket:
		return !valueEnd(p.Kind)
	}
	return true
}

// sameTokens checks that two texts lex to the same tokens, with the same
// block structure.
func sameTokens(a, b string) error {
	ta, err := lexer.Lex(a)
	if err != nil {
		return err
	}
	tb, err := lexer.Lex(b)
	if err != nil {
		return fmt.Errorf("formatting broke the code (%v); the file was left unchanged", err)
	}
	if len(ta) != len(tb) {
		return fmt.Errorf("formatting would change this file's meaning; it was left unchanged")
	}
	for i := range ta {
		if ta[i].Kind != tb[i].Kind || ta[i].Text != tb[i].Text {
			return fmt.Errorf("formatting would change this file's meaning near line %d; it was left unchanged", ta[i].Pos.Line)
		}
	}
	return nil
}
