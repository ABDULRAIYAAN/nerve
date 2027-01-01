// Package token defines the tokens produced by the Nerve lexer.
package token

import "fmt"

// Kind is the type of a token.
type Kind int

const (
	EOF Kind = iota
	Illegal

	// Layout
	Newline
	Indent
	Dedent

	// Literals and names
	Name
	Int
	Float
	String

	// Operators
	Plus     // +
	Minus    // -
	Star     // *
	Slash    // /
	Percent  // %
	Assign   // =
	PlusEq   // +=
	MinusEq  // -=
	StarEq   // *=
	SlashEq  // /=
	Eq       // ==
	NotEq    // !=
	Lt       // <
	LtEq     // <=
	Gt       // >
	GtEq     // >=
	Arrow    // ->
	Question // ?
	Coalesce // ??

	// Delimiters
	LParen   // (
	RParen   // )
	LBracket // [
	RBracket // ]
	LBrace   // {
	RBrace   // }
	Comma    // ,
	Pipe     // |
	Colon    // :
	Dot      // .

	// Keywords
	keywordStart
	Def
	Return
	If
	Elif
	Else
	While
	For
	In
	Break
	Continue
	Pass
	True
	False
	Nil
	And
	Or
	Not
	Test
	Assert
	Needs
	Fails
	Fail
	TryKw
	Lambda
	Service
	Layer
	As
	Struct
	Match
	Case
	Import
	From
	Provide
	Race
	Parallel
	Do
	keywordEnd
)

var names = map[Kind]string{
	EOF: "end of file", Illegal: "illegal", Newline: "newline", Indent: "indent", Dedent: "dedent",
	Name: "name", Int: "integer", Float: "float", String: "string",
	Plus: "+", Minus: "-", Star: "*", Slash: "/", Percent: "%", Assign: "=",
	PlusEq: "+=", MinusEq: "-=", StarEq: "*=", SlashEq: "/=",
	Eq: "==", NotEq: "!=", Lt: "<", LtEq: "<=", Gt: ">", GtEq: ">=",
	Arrow: "->", Question: "?", Coalesce: "??",
	LParen: "(", RParen: ")", LBracket: "[", RBracket: "]", LBrace: "{", RBrace: "}",
	Comma: ",", Pipe: "|", Colon: ":", Dot: ".",
	Def: "def", Return: "return", If: "if", Elif: "elif", Else: "else", While: "while",
	For: "for", In: "in", Break: "break", Continue: "continue", Pass: "pass",
	True: "true", False: "false", Nil: "nil", And: "and", Or: "or", Not: "not",
	Test: "test", Assert: "assert", Needs: "needs", Fails: "fails", Fail: "fail", TryKw: "try", Lambda: "lambda", Service: "service", Layer: "layer", As: "as", Struct: "struct", Match: "match", Case: "case", Import: "import", From: "from", Provide: "provide",
	Race: "race", Parallel: "parallel", Do: "do",
}

func (k Kind) String() string {
	if s, ok := names[k]; ok {
		return s
	}
	return fmt.Sprintf("token(%d)", int(k))
}

// Keywords maps keyword spellings to their kinds.
var Keywords = map[string]Kind{}

func init() {
	for k := keywordStart + 1; k < keywordEnd; k++ {
		Keywords[names[k]] = k
	}
}

// Pos is a position in a source file (1-based line and column). File is the
// path of the file, or empty when the source didn't come from one.
type Pos struct {
	Line int
	Col  int
	File string
}

func (p Pos) String() string { return fmt.Sprintf("%d:%d", p.Line, p.Col) }

// Token is a single lexical token.
type Token struct {
	Kind Kind
	Text string // the raw text (for names and numbers) or decoded value (for strings)
	Pos  Pos
	End  Pos // just after the token's last character (same line)
}

func (t Token) String() string {
	switch t.Kind {
	case Name, Int, Float:
		return fmt.Sprintf("%s %q", t.Kind, t.Text)
	case String:
		return fmt.Sprintf("string %q", t.Text)
	}
	return fmt.Sprintf("'%s'", t.Kind)
}
