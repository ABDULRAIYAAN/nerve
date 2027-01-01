// Package ast defines the syntax tree that the Nerve parser builds.
package ast

import "github.com/ABDULRAIYAAN/nerve/internal/token"

// Node is anything in the tree. Every node knows where it starts in the source.
type Node interface {
	Pos() token.Pos
}

// Expr is a node that produces a value.
type Expr interface {
	Node
	exprNode()
}

// Stmt is a node that does something.
type Stmt interface {
	Node
	stmtNode()
}

// Program is a whole source file.
type Program struct {
	Stmts []Stmt
}

// ---------- Types (parsed now, checked in a later stage) ----------

// TypeRef is a written type such as int, str or list[int].
type TypeRef struct {
	At   token.Pos
	Name string
	Args []*TypeRef
}

func (t *TypeRef) String() string {
	if t == nil {
		return ""
	}
	s := t.Name
	if len(t.Args) > 0 {
		s += "["
		for i, a := range t.Args {
			if i > 0 {
				s += ", "
			}
			s += a.String()
		}
		s += "]"
	}
	return s
}

// ---------- Expressions ----------

type Ident struct {
	At   token.Pos
	Name string
}

type IntLit struct {
	At    token.Pos
	Value int64
}

type FloatLit struct {
	At    token.Pos
	Value float64
}

// StrLit is a string. Parts holds literal text and interpolated expressions
// in order: "hi {name}!" becomes ["hi ", Ident(name), "!"].
type StrLit struct {
	At    token.Pos
	Parts []StrPart
}

// StrPart is either literal text or an expression inside {}.
type StrPart struct {
	Text string
	Expr Expr // nil for plain text
}

type BoolLit struct {
	At    token.Pos
	Value bool
}

type NilLit struct {
	At token.Pos
}

type ListLit struct {
	At    token.Pos
	Items []Expr
}

type MapEntry struct {
	Key   Expr
	Value Expr
}

type MapLit struct {
	At      token.Pos
	Entries []MapEntry
}

type Unary struct {
	At token.Pos
	Op token.Kind // Minus, Not
	X  Expr
}

type Binary struct {
	At token.Pos
	Op token.Kind
	L  Expr
	R  Expr
}

// Logical is `and` / `or`, which only evaluate the right side when needed.
type Logical struct {
	At token.Pos
	Op token.Kind
	L  Expr
	R  Expr
}

// Coalesce is `a ?? b`: a, unless a is nil (or later, an error), then b.
type Coalesce struct {
	At token.Pos
	L  Expr
	R  Expr
}

type Call struct {
	At     token.Pos
	Fn     Expr
	Args   []Expr
	Kwargs []KwArg // named arguments like User(name="Ada")
}

// KwArg is a named argument in a call.
type KwArg struct {
	At    token.Pos
	Name  string
	Value Expr
}

type Index struct {
	At  token.Pos
	X   Expr
	Idx Expr
}

type Attr struct {
	At   token.Pos
	X    Expr
	Name string
}

func (e *Ident) Pos() token.Pos    { return e.At }
func (e *IntLit) Pos() token.Pos   { return e.At }
func (e *FloatLit) Pos() token.Pos { return e.At }
func (e *StrLit) Pos() token.Pos   { return e.At }
func (e *BoolLit) Pos() token.Pos  { return e.At }
func (e *NilLit) Pos() token.Pos   { return e.At }
func (e *ListLit) Pos() token.Pos  { return e.At }
func (e *MapLit) Pos() token.Pos   { return e.At }
func (e *Unary) Pos() token.Pos    { return e.At }
func (e *Binary) Pos() token.Pos   { return e.At }
func (e *Logical) Pos() token.Pos  { return e.At }
func (e *Coalesce) Pos() token.Pos { return e.At }
func (e *Call) Pos() token.Pos     { return e.At }
func (e *Index) Pos() token.Pos    { return e.At }
func (e *Attr) Pos() token.Pos     { return e.At }

func (*Ident) exprNode()    {}
func (*IntLit) exprNode()   {}
func (*FloatLit) exprNode() {}
func (*StrLit) exprNode()   {}
func (*BoolLit) exprNode()  {}
func (*NilLit) exprNode()   {}
func (*ListLit) exprNode()  {}
func (*MapLit) exprNode()   {}
func (*Unary) exprNode()    {}
func (*Binary) exprNode()   {}
func (*Logical) exprNode()  {}
func (*Coalesce) exprNode() {}
func (*Call) exprNode()     {}
func (*Index) exprNode()    {}
func (*Attr) exprNode()     {}

// ---------- Statements ----------

type ExprStmt struct {
	X Expr
}

// Assign is `target = value` or a compound form like `target += value`.
// Target is an Ident, Index or Attr.
type Assign struct {
	At     token.Pos
	Target Expr
	Op     token.Kind // Assign, PlusEq, MinusEq, StarEq, SlashEq
	Value  Expr
}

type Elif struct {
	Cond Expr
	Body []Stmt
}

type If struct {
	At    token.Pos
	Cond  Expr
	Then  []Stmt
	Elifs []Elif
	Else  []Stmt
}

type While struct {
	At   token.Pos
	Cond Expr
	Body []Stmt
}

type For struct {
	At   token.Pos
	Var  string
	Iter Expr
	Body []Stmt
}

type Return struct {
	At    token.Pos
	Value Expr // nil for a bare return
}

type Break struct{ At token.Pos }
type Continue struct{ At token.Pos }
type Pass struct{ At token.Pos }

type Param struct {
	At   token.Pos
	Name string
	Type *TypeRef // nil if not written
}

// Def is a function definition:
//
//	def name(a: int, b: int) -> int needs Fs, Clock fails NotFound:
type Def struct {
	At     token.Pos
	Name   string
	Params []Param
	Ret    *TypeRef // nil if not written
	Needs  []string // services this function uses (checked in a later stage)
	Fails  []string // errors this function can fail with (checked in a later stage)
	Body   []Stmt
}

// Test is a `test "name":` block, run by `nerve test`.
//
// A property test has binders and runs many times with generated inputs:
//
//	test "sorting keeps the length" for xs in lists(ints(0, 9), 20):
type Test struct {
	At      token.Pos
	Name    string
	Binders []Binder // empty for an ordinary test
	Body    []Stmt
}

// Binder is `name in generator` in a property test.
type Binder struct {
	At   token.Pos
	Name string
	Gen  Expr
}

// Assert is `assert cond` or `assert cond, "message"`.
type Assert struct {
	At   token.Pos
	Cond Expr
	Msg  Expr // nil if not given
}

// Provide swaps in implementations of services for the code inside it:
//
//	provide MemFs, FixedClock(1000):
//	    ...
type Provide struct {
	At     token.Pos
	Layers []Expr   // each an Ident or a Call like FixedClock(1000)
	Names  []string // `provide FakeMailer as mail:` names the layer; "" if not named
	Body   []Stmt
}

// Fork runs several pieces of code, called branches, at the same time. With
// `parallel` it waits for all of them; with `race` the first to finish wins
// and the others are cancelled.
//
//	parallel:
//	    a = load("a.txt")?
//	    b = load("b.txt")?
type Fork struct {
	At       token.Pos
	Race     bool
	Branches []Branch
}

// Branch is one statement in a race or parallel block, or the several
// statements inside a `do:`.
type Branch struct {
	At   token.Pos
	Body []Stmt
}

// Word is the keyword the block starts with.
func (s *Fork) Word() string {
	if s.Race {
		return "race"
	}
	return "parallel"
}

// Fail stops the current function with an error: `fail NotFound("no such user")`.
type Fail struct {
	At   token.Pos
	Name string
	Msg  Expr // nil if no message
}

func (s *Provide) Pos() token.Pos { return s.At }
func (s *Fork) Pos() token.Pos    { return s.At }
func (s *Fail) Pos() token.Pos    { return s.At }
func (*Provide) stmtNode()        {}
func (*Fork) stmtNode()           {}
func (*Fail) stmtNode()           {}

// Try is `expr?`: if expr is an error, return it from the current function.
type Try struct {
	At token.Pos
	X  Expr
}

func (e *Try) Pos() token.Pos { return e.At }
func (*Try) exprNode()        {}

// Capture is `try expr`: the value, or the error itself if expr failed, so
// code can look at it: `r = try load(p)` then `if is_error(r): print(r.name)`.
type Capture struct {
	At token.Pos
	X  Expr
}

func (e *Capture) Pos() token.Pos { return e.At }
func (*Capture) exprNode()        {}

// Lambda is `lambda x, y: x + y`. The parser turns it into a one-line Def so
// the interpreter can treat it like any other function.
type Lambda struct {
	At  token.Pos
	Def *Def
}

func (e *Lambda) Pos() token.Pos { return e.At }
func (*Lambda) exprNode()        {}

func (s *ExprStmt) Pos() token.Pos { return s.X.Pos() }
func (s *Assign) Pos() token.Pos   { return s.At }
func (s *If) Pos() token.Pos       { return s.At }
func (s *While) Pos() token.Pos    { return s.At }
func (s *For) Pos() token.Pos      { return s.At }
func (s *Return) Pos() token.Pos   { return s.At }
func (s *Break) Pos() token.Pos    { return s.At }
func (s *Continue) Pos() token.Pos { return s.At }
func (s *Pass) Pos() token.Pos     { return s.At }
func (s *Def) Pos() token.Pos      { return s.At }
func (s *Test) Pos() token.Pos     { return s.At }
func (s *Assert) Pos() token.Pos   { return s.At }

func (*ExprStmt) stmtNode() {}
func (*Assign) stmtNode()   {}
func (*If) stmtNode()       {}
func (*While) stmtNode()    {}
func (*For) stmtNode()      {}
func (*Return) stmtNode()   {}
func (*Break) stmtNode()    {}
func (*Continue) stmtNode() {}
func (*Pass) stmtNode()     {}
func (*Def) stmtNode()      {}
func (*Test) stmtNode()     {}
func (*Assert) stmtNode()   {}

// Service declares a service of your own: a set of operations, without code.
//
//	service Mailer:
//	    def send(to: str, text: str) fails Bounced
type Service struct {
	At      token.Pos
	Name    string
	Methods []*Def // signatures only, Body is nil
}

// Layer implements a service. Its body can hold variables (state that lives
// as long as one `provide`) and the service's methods.
//
//	layer FakeMailer for Mailer:
//	    sent = []
//	    def send(to, text):
//	        sent.push(to)
type Layer struct {
	At      token.Pos
	Name    string
	Params  []Param // for layers used like FixedUsers({...})
	Service string
	Needs   []string // services the layer's methods may use
	Body    []Stmt
}

func (s *Service) Pos() token.Pos { return s.At }
func (s *Layer) Pos() token.Pos   { return s.At }
func (*Service) stmtNode()        {}
func (*Layer) stmtNode()          {}

// Struct declares a record type with named, typed fields:
//
//	struct User:
//	    name: str
//	    age: int = 0
type Struct struct {
	At     token.Pos
	Name   string
	Fields []Field
}

// Field is one field of a struct. Default is nil when the field is required.
type Field struct {
	At      token.Pos
	Name    string
	Type    *TypeRef
	Default Expr
}

// Match runs the first case whose pattern fits the value:
//
//	match try load(path):
//	    case NotFound: ...
//	    case User(age=a) if a >= 18: ...
//	    case _: ...
type Match struct {
	At      token.Pos
	Subject Expr
	Cases   []MatchCase
}

type MatchCase struct {
	At    token.Pos
	Pat   Pattern
	Guard Expr // nil if there's no `if`
	Body  []Stmt
}

func (s *Struct) Pos() token.Pos { return s.At }
func (s *Match) Pos() token.Pos  { return s.At }
func (*Struct) stmtNode()        {}
func (*Match) stmtNode()         {}

// Pattern is what a `case` matches against.
type Pattern interface {
	Node
	patNode()
}

// PatWild is `_`: matches anything, errors included.
type PatWild struct{ At token.Pos }

// PatBind is a lowercase name: matches any value that isn't an error and binds it.
type PatBind struct {
	At   token.Pos
	Name string
}

// PatLit is a literal: 0, -1, 2.5, "text", true, false, nil.
type PatLit struct {
	At    token.Pos
	Value Expr
}

// PatName is a capitalized name: an error with that name (NotFound), or any
// value of a struct with that name (User).
type PatName struct {
	At   token.Pos
	Name string
}

// PatStruct is User(p1, p2) or User(name="Ada", age=a).
type PatStruct struct {
	At   token.Pos
	Name string
	Pos_ []Pattern
	Kw   []KwPat
}

type KwPat struct {
	At   token.Pos
	Name string
	Pat  Pattern
}

// PatOr is p1 | p2 | p3.
type PatOr struct {
	At   token.Pos
	Alts []Pattern
}

func (p *PatWild) Pos() token.Pos   { return p.At }
func (p *PatBind) Pos() token.Pos   { return p.At }
func (p *PatLit) Pos() token.Pos    { return p.At }
func (p *PatName) Pos() token.Pos   { return p.At }
func (p *PatStruct) Pos() token.Pos { return p.At }
func (p *PatOr) Pos() token.Pos     { return p.At }
func (*PatWild) patNode()           {}
func (*PatBind) patNode()           {}
func (*PatLit) patNode()            {}
func (*PatName) patNode()           {}
func (*PatStruct) patNode()         {}
func (*PatOr) patNode()             {}

// Import brings in another .nrv file from the same folder:
//
//	import config                    # use it as config.page_size()
//	from mailer import Mailer, send  # bring names in directly
type Import struct {
	At     token.Pos
	Module string
	Names  []string // nil for `import m`
	NameAt []token.Pos
}

func (s *Import) Pos() token.Pos { return s.At }
func (*Import) stmtNode()        {}
