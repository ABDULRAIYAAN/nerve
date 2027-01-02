// Package lexer turns Nerve source code into tokens.
//
// Nerve uses Python-style indentation: the lexer tracks the indentation of each
// line and emits Indent and Dedent tokens when a block starts or ends. Newlines
// inside (), [] and {} are ignored, so long expressions can span lines.
package lexer

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// TabWidth is how many columns a tab counts for when measuring indentation.
const TabWidth = 4

// Literal comes before a character of a string token that stands for itself.
// An escaped \{ becomes Literal and {, so the parser can tell it apart from a
// { that starts an interpolation like "hi {name}". Literal itself is written
// twice.
const Literal = '\uE000'

// PlainText is the text of a string token that can't have interpolation.
func PlainText(s string) string {
	if !strings.ContainsRune(s, Literal) {
		return s
	}
	var b strings.Builder
	literal := false
	for _, r := range s {
		if r == Literal && !literal {
			literal = true
			continue
		}
		literal = false
		b.WriteRune(r)
	}
	return b.String()
}

// WithoutBOM removes the invisible mark some Windows editors put at the start
// of a file.
func WithoutBOM(src string) string { return strings.TrimPrefix(src, "\uFEFF") }

type lexer struct {
	file   string
	src    []rune
	i      int
	line   int
	col    int
	inline bool  // inside {} in a string, where there are no comments
	depth  int   // nesting of (), [], {}
	indent []int // indentation stack, always starts with 0
	toks   []token.Token
}

// Lex returns every token in src, ending with EOF, or the first syntax error.
func Lex(src string) ([]token.Token, error) { return LexFile("", src) }

// LexFile is Lex for the contents of a file, whose path goes in every position.
func LexFile(file, src string) ([]token.Token, error) {
	return lex(&lexer{file: file}, WithoutBOM(src))
}

// LexInline is Lex for the code inside {} in a string.
func LexInline(src string) ([]token.Token, error) { return lex(&lexer{inline: true}, src) }

func lex(l *lexer, src string) ([]token.Token, error) {
	l.line, l.col, l.indent = 1, 1, []int{0}
	if err := checkUTF8(l.file, src); err != nil {
		return nil, err
	}
	l.src = []rune(src)
	if err := l.run(); err != nil {
		return nil, err
	}
	return l.toks, nil
}

// checkUTF8 finds the first place in src that isn't UTF-8 text, so a file in
// another encoding gives a clear error instead of strange characters.
func checkUTF8(file, src string) error {
	if utf8.ValidString(src) {
		return nil
	}
	p := token.Pos{Line: 1, Col: 1, File: file}
	if strings.HasPrefix(src, "\xff\xfe") || strings.HasPrefix(src, "\xfe\xff") {
		return diag.New("syntax error", p, "this file is saved as UTF-16. Save it as UTF-8 in your editor")
	}
	for len(src) > 0 {
		r, size := utf8.DecodeRuneInString(src)
		if r == utf8.RuneError && size == 1 {
			break
		}
		if r == '\n' {
			p.Line++
			p.Col = 1
		} else {
			p.Col++
		}
		src = src[size:]
	}
	return diag.New("syntax error", p, "this character isn't UTF-8. Save the file as UTF-8 in your editor")
}

func (l *lexer) pos() token.Pos { return token.Pos{Line: l.line, Col: l.col, File: l.file} }

func (l *lexer) peek(off int) rune {
	if l.i+off < len(l.src) {
		return l.src[l.i+off]
	}
	return 0
}

func (l *lexer) advance() rune {
	r := l.src[l.i]
	l.i++
	if r == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return r
}

func (l *lexer) emit(k token.Kind, text string, p token.Pos) {
	l.toks = append(l.toks, token.Token{Kind: k, Text: text, Pos: p, End: l.pos()})
}

func (l *lexer) lastKind() token.Kind {
	if len(l.toks) == 0 {
		return token.Newline
	}
	return l.toks[len(l.toks)-1].Kind
}

// endLine emits a Newline unless the previous token already ended a line.
func (l *lexer) endLine(p token.Pos) {
	switch l.lastKind() {
	case token.Newline, token.Indent, token.Dedent:
		return
	}
	l.emit(token.Newline, "", p)
}

func (l *lexer) run() error {
	atLineStart := true
	for {
		if atLineStart && l.depth == 0 {
			if err := l.handleIndent(); err != nil {
				return err
			}
			atLineStart = false
		}
		if l.i >= len(l.src) {
			break
		}
		r := l.peek(0)
		switch {
		case r == '\n':
			p := l.pos()
			l.advance()
			if l.depth == 0 {
				l.endLine(p)
				atLineStart = true
			}
		case r == ' ' || r == '\t' || r == '\r':
			l.advance()
		case r == '#':
			if l.inline {
				return diag.New("syntax error", l.pos(), "there can't be a comment here")
			}
			for l.i < len(l.src) && l.peek(0) != '\n' {
				l.advance()
			}
		case isLetter(r):
			l.lexName()
		case isDigit(r):
			if err := l.lexNumber(); err != nil {
				return err
			}
		case r == '"':
			if err := l.lexString(); err != nil {
				return err
			}
		default:
			if err := l.lexOperator(); err != nil {
				return err
			}
		}
	}
	p := l.pos()
	l.endLine(p)
	for len(l.indent) > 1 {
		l.indent = l.indent[:len(l.indent)-1]
		l.emit(token.Dedent, "", p)
	}
	l.emit(token.EOF, "", p)
	return nil
}

// handleIndent measures the indentation of the next non-blank line and emits
// Indent or Dedent tokens. Blank lines and comment-only lines are skipped.
func (l *lexer) handleIndent() error {
	for {
		width := 0
		for l.i < len(l.src) {
			r := l.peek(0)
			if r == ' ' {
				width++
			} else if r == '\t' {
				width += TabWidth
			} else if r == '\r' {
				// ignore
			} else {
				break
			}
			l.advance()
		}
		if l.i >= len(l.src) {
			return nil
		}
		r := l.peek(0)
		if r == '\n' { // blank line
			l.advance()
			continue
		}
		if r == '#' && !l.inline { // comment-only line
			for l.i < len(l.src) && l.peek(0) != '\n' {
				l.advance()
			}
			if l.i < len(l.src) {
				l.advance()
			}
			continue
		}
		top := l.indent[len(l.indent)-1]
		p := l.pos()
		switch {
		case width > top:
			l.indent = append(l.indent, width)
			l.emit(token.Indent, "", p)
		case width < top:
			for width < l.indent[len(l.indent)-1] {
				l.indent = l.indent[:len(l.indent)-1]
				l.emit(token.Dedent, "", p)
			}
			if width != l.indent[len(l.indent)-1] {
				return diag.New("syntax error", p, "this line's indentation doesn't match any outer block")
			}
		}
		return nil
	}
}

func (l *lexer) lexName() {
	p := l.pos()
	var b strings.Builder
	for l.i < len(l.src) && (isLetter(l.peek(0)) || isDigit(l.peek(0))) {
		b.WriteRune(l.advance())
	}
	s := b.String()
	if k, ok := token.Keywords[s]; ok {
		l.emit(k, s, p)
		return
	}
	l.emit(token.Name, s, p)
}

func (l *lexer) lexNumber() error {
	p := l.pos()
	var b strings.Builder
	isFloat := false
	for l.i < len(l.src) {
		r := l.peek(0)
		if isDigit(r) || r == '_' {
			if r != '_' {
				b.WriteRune(r)
			}
			l.advance()
			continue
		}
		if r == '.' && !isFloat && isDigit(l.peek(1)) {
			isFloat = true
			b.WriteRune(l.advance())
			continue
		}
		break
	}
	if isLetter(l.peek(0)) {
		return diag.New("syntax error", l.pos(), "unexpected letter %q right after a number", l.peek(0))
	}
	if isFloat {
		l.emit(token.Float, b.String(), p)
	} else {
		l.emit(token.Int, b.String(), p)
	}
	return nil
}

func (l *lexer) lexString() error {
	p := l.pos()
	l.advance() // opening quote
	var b strings.Builder
	for {
		if l.i >= len(l.src) || l.peek(0) == '\n' {
			return diag.New("syntax error", p, "this string is never closed (missing \")")
		}
		r := l.advance()
		if r == '"' {
			break
		}
		if r == '\\' {
			if l.i >= len(l.src) || l.peek(0) == '\n' {
				return diag.New("syntax error", p, "this string is never closed (missing \")")
			}
			at := token.Pos{Line: l.line, Col: l.col - 1, File: l.file}
			esc := l.advance()
			switch esc {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case 'r':
				b.WriteRune('\r')
			case '\\':
				b.WriteRune('\\')
			case '"':
				b.WriteRune('"')
			case '0':
				b.WriteRune(0)
			case '{':
				b.WriteRune(Literal)
				b.WriteRune('{')
			default:
				return diag.New("syntax error", at, "unknown escape \\%s in string (for a backslash, write \\\\)", printable(esc))
			}
			continue
		}
		if r == Literal {
			b.WriteRune(Literal)
		}
		b.WriteRune(r)
	}
	l.emit(token.String, b.String(), p)
	return nil
}

var twoChar = map[string]token.Kind{
	"==": token.Eq, "!=": token.NotEq, "<=": token.LtEq, ">=": token.GtEq,
	"->": token.Arrow, "??": token.Coalesce,
	"+=": token.PlusEq, "-=": token.MinusEq, "*=": token.StarEq, "/=": token.SlashEq,
}

var oneChar = map[rune]token.Kind{
	'+': token.Plus, '-': token.Minus, '*': token.Star, '/': token.Slash, '%': token.Percent,
	'=': token.Assign, '<': token.Lt, '>': token.Gt, '?': token.Question,
	'(': token.LParen, ')': token.RParen, '[': token.LBracket, ']': token.RBracket,
	'{': token.LBrace, '}': token.RBrace, ',': token.Comma, ':': token.Colon, '.': token.Dot, '|': token.Pipe,
}

// printable is r as it is, or as an escape like \x00 if it can't be seen.
func printable(r rune) string {
	if unicode.IsPrint(r) {
		return string(r)
	}
	return strings.Trim(strconv.QuoteRune(r), "'")
}

func (l *lexer) lexOperator() error {
	p := l.pos()
	r := l.peek(0)
	two := string(r) + string(l.peek(1))
	if k, ok := twoChar[two]; ok {
		l.advance()
		l.advance()
		l.emit(k, two, p)
		return nil
	}
	k, ok := oneChar[r]
	if r == '\'' {
		return diag.New("syntax error", p, "text goes in double quotes, like \"hi\"")
	}
	if !ok {
		return diag.New("syntax error", p, "unexpected character %q", r)
	}
	switch k {
	case token.LParen, token.LBracket, token.LBrace:
		l.depth++
	case token.RParen, token.RBracket, token.RBrace:
		if l.depth > 0 {
			l.depth--
		}
	}
	l.advance()
	l.emit(k, string(r), p)
	return nil
}

func isLetter(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
