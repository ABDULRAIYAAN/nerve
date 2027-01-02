// Package parser builds a Nerve syntax tree from tokens.
//
// It is a hand-written recursive descent parser. Expressions use precedence
// climbing, from lowest to highest:
//
//	or   and   not   == != < <= > >= in   ??   + -   * / %   unary -   call/index/attr/?
//
// `??` binds tighter than comparisons, so `f() ?? 0 == 0` means `(f() ?? 0) == 0`.
package parser

import (
	"math"
	"strconv"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/ast"
	"github.com/ABDULRAIYAAN/nerve/internal/diag"
	"github.com/ABDULRAIYAAN/nerve/internal/lexer"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// maxNesting is how many blocks, brackets and signs can be inside each other,
// and maxLength how many operators, calls and fields one after the other. Real
// code stays far below. Without a limit, a strange file could use up the stack
// here or in any later stage, and that would stop Nerve itself.
const (
	maxNesting = 200
	maxLength  = 2000
)

type parser struct {
	toks   []token.Token
	i      int
	nested int // how deep this place is
	height int // how deep the tree of the last expression is
}

// Parse lexes and parses a whole program.
func Parse(src string) (*ast.Program, error) { return ParseFile("", src) }

// ParseFile is Parse for the contents of a file, whose path goes in every
// position, so an error in an imported file shows that file.
func ParseFile(file, src string) (*ast.Program, error) {
	toks, err := lexer.LexFile(file, src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	return p.program()
}

// ParseExpr parses a single expression.
func ParseExpr(src string) (ast.Expr, error) {
	toks, err := lexer.Lex(src)
	if err != nil {
		return nil, err
	}
	return (&parser{toks: toks}).onlyExpr()
}

// onlyExpr parses an expression with nothing after it.
func (p *parser) onlyExpr() (ast.Expr, error) {
	e, err := p.expr()
	if err != nil {
		return nil, err
	}
	for p.at(token.Newline) {
		p.next()
	}
	if !p.at(token.EOF) {
		return nil, p.errHere("unexpected %s after the expression", describe(p.peek()))
	}
	return e, nil
}

// ---------- helpers ----------

func (p *parser) peek() token.Token { return p.toks[p.i] }

func (p *parser) peekAt(off int) token.Token {
	if p.i+off < len(p.toks) {
		return p.toks[p.i+off]
	}
	return p.toks[len(p.toks)-1]
}

func (p *parser) at(k token.Kind) bool { return p.toks[p.i].Kind == k }

func (p *parser) next() token.Token {
	t := p.toks[p.i]
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *parser) accept(k token.Kind) bool {
	if p.at(k) {
		p.next()
		return true
	}
	return false
}

func (p *parser) expect(k token.Kind, context string) (token.Token, error) {
	if p.at(k) {
		return p.next(), nil
	}
	return token.Token{}, p.errHere("expected '%s' %s, found %s", k, context, describe(p.peek()))
}

func (p *parser) errHere(format string, args ...any) error {
	return diag.New("syntax error", p.peek().Pos, format, args...)
}

// nest counts one level deeper. The caller leaves it with `defer p.leave()`.
func (p *parser) nest() error {
	p.nested++
	if p.nested > maxNesting {
		return p.errHere("this is nested too deeply (more than %d levels). Give the inner part a name, or move it to a function", maxNesting)
	}
	return nil
}

func (p *parser) leave() { p.nested-- }

// join is called after the right side of an operator at pos was parsed. The
// left side's tree is left deep.
func (p *parser) join(left int, pos token.Pos) error {
	p.height = max(left, p.height) + 1
	if p.height > maxLength {
		return diag.New("syntax error", pos, "this expression is too long (more than %d parts). Split it into smaller ones, or use a loop", maxLength)
	}
	return nil
}

// short cuts a long piece of source for use in a message.
func short(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "..."
	}
	return s
}

func describe(t token.Token) string {
	t.Text = short(t.Text)
	switch t.Kind {
	case token.String:
		t.Text = lexer.PlainText(t.Text)
	case token.Newline:
		return "end of line"
	case token.Indent:
		return "extra indentation"
	case token.Dedent:
		return "end of block"
	}
	return t.String()
}

// ---------- statements ----------

func (p *parser) program() (*ast.Program, error) {
	prog := &ast.Program{}
	for !p.at(token.EOF) {
		if p.accept(token.Newline) {
			continue
		}
		s, err := p.stmt()
		if err != nil {
			return nil, err
		}
		prog.Stmts = append(prog.Stmts, s)
	}
	return prog, nil
}

func (p *parser) stmt() (ast.Stmt, error) {
	if err := p.nest(); err != nil {
		return nil, err
	}
	defer p.leave()
	switch p.peek().Kind {
	case token.Indent:
		return nil, p.errHere("unexpected indentation. Only the lines of a block are indented, and a block starts after a line that ends with ':'")
	case token.Def:
		return p.defStmt()
	case token.If:
		return p.ifStmt()
	case token.While:
		return p.whileStmt()
	case token.For:
		return p.forStmt()
	case token.Test:
		return p.testStmt()
	case token.Provide:
		return p.provideStmt()
	case token.Race, token.Parallel:
		return p.forkStmt()
	case token.Do:
		return nil, p.errHere("'do' groups the steps of one branch, so it must be directly inside a `race:` or `parallel:` block")
	case token.Service:
		return p.serviceStmt()
	case token.Layer:
		return p.layerStmt()
	case token.Struct:
		return p.structStmt()
	case token.Match:
		return p.matchStmt()
	case token.Case:
		return nil, p.errHere("'case' must be inside a `match value:` block")
	case token.Import, token.From:
		s, err := p.importStmt()
		if err != nil {
			return nil, err
		}
		if err := p.endOfStatement(); err != nil {
			return nil, err
		}
		return s, nil
	}
	s, err := p.simpleStmt()
	if err != nil {
		return nil, err
	}
	if err := p.endOfStatement(); err != nil {
		return nil, err
	}
	return s, nil
}

func (p *parser) endOfStatement() error {
	if p.accept(token.Newline) || p.at(token.EOF) || p.at(token.Dedent) {
		return nil
	}
	return p.errHere("expected end of line, found %s", describe(p.peek()))
}

func (p *parser) simpleStmt() (ast.Stmt, error) {
	t := p.peek()
	switch t.Kind {
	case token.Return:
		p.next()
		if p.at(token.Newline) || p.at(token.EOF) || p.at(token.Dedent) {
			return &ast.Return{At: t.Pos}, nil
		}
		v, err := p.expr()
		if err != nil {
			return nil, err
		}
		return &ast.Return{At: t.Pos, Value: v}, nil
	case token.Break:
		p.next()
		return &ast.Break{At: t.Pos}, nil
	case token.Continue:
		p.next()
		return &ast.Continue{At: t.Pos}, nil
	case token.Pass:
		p.next()
		return &ast.Pass{At: t.Pos}, nil
	case token.Assert:
		p.next()
		cond, err := p.expr()
		if err != nil {
			return nil, err
		}
		var msg ast.Expr
		if p.accept(token.Comma) {
			if msg, err = p.expr(); err != nil {
				return nil, err
			}
		}
		return &ast.Assert{At: t.Pos, Cond: cond, Msg: msg}, nil
	case token.Fail:
		p.next()
		name, err := p.expect(token.Name, "after 'fail' (the error's name, like NotFound)")
		if err != nil {
			return nil, err
		}
		f := &ast.Fail{At: t.Pos, Name: name.Text}
		if p.accept(token.LParen) {
			if !p.at(token.RParen) {
				if f.Msg, err = p.expr(); err != nil {
					return nil, err
				}
			}
			if _, err := p.expect(token.RParen, "to close the error message"); err != nil {
				return nil, err
			}
		}
		return f, nil
	case token.Elif, token.Else:
		return nil, p.errHere("'%s' without a matching 'if' above it", t.Kind)
	}

	x, err := p.expr()
	if err != nil {
		return nil, err
	}
	switch p.peek().Kind {
	case token.Assign, token.PlusEq, token.MinusEq, token.StarEq, token.SlashEq:
		op := p.next()
		switch x.(type) {
		case *ast.Ident, *ast.Index, *ast.Attr:
		default:
			return nil, diag.New("syntax error", op.Pos, "can't assign to this; the left side of '%s' must be a name, an index like xs[0] or a field like p.x", op.Kind)
		}
		v, err := p.expr()
		if err != nil {
			return nil, err
		}
		return &ast.Assign{At: op.Pos, Target: x, Op: op.Kind, Value: v}, nil
	}
	return &ast.ExprStmt{X: x}, nil
}

// block parses ':' followed by either an indented block or a single simple
// statement on the same line (`if x: return 1`).
func (p *parser) block(context string) ([]ast.Stmt, error) {
	if _, err := p.expect(token.Colon, context); err != nil {
		return nil, err
	}
	if !p.at(token.Newline) {
		s, err := p.simpleStmt()
		if err != nil {
			return nil, err
		}
		if err := p.endOfStatement(); err != nil {
			return nil, err
		}
		return []ast.Stmt{s}, nil
	}
	p.next() // newline
	if !p.at(token.Indent) {
		return nil, p.errHere("expected an indented block %s", context)
	}
	p.next()
	var body []ast.Stmt
	for !p.at(token.Dedent) && !p.at(token.EOF) {
		if p.accept(token.Newline) {
			continue
		}
		s, err := p.stmt()
		if err != nil {
			return nil, err
		}
		body = append(body, s)
	}
	p.accept(token.Dedent)
	return body, nil
}

func (p *parser) defStmt() (ast.Stmt, error) {
	d, err := p.defSignature()
	if err != nil {
		return nil, err
	}
	if d.Body, err = p.block("after the function signature"); err != nil {
		return nil, err
	}
	return d, nil
}

// defSignature parses `def name(params) -> T needs ... fails ...` without the body.
func (p *parser) defSignature() (*ast.Def, error) {
	at := p.next().Pos
	name, err := p.expect(token.Name, "after 'def' (the function's name)")
	if err != nil {
		return nil, err
	}
	d := &ast.Def{At: at, Name: name.Text}
	if _, err := p.expect(token.LParen, "after the function name"); err != nil {
		return nil, err
	}
	if d.Params, err = p.params(); err != nil {
		return nil, err
	}
	if p.accept(token.Arrow) {
		if d.Ret, err = p.typeRef(); err != nil {
			return nil, err
		}
	}
	for p.at(token.Needs) || p.at(token.Fails) {
		kw := p.next()
		list, err := p.nameList(kw.Kind)
		if err != nil {
			return nil, err
		}
		if kw.Kind == token.Needs {
			d.Needs = append(d.Needs, list...)
		} else {
			d.Fails = append(d.Fails, list...)
		}
	}
	return d, nil
}

// params parses a parameter list after '(' up to and including ')'.
func (p *parser) params() ([]ast.Param, error) {
	var out []ast.Param
	for !p.at(token.RParen) {
		pn, err := p.expect(token.Name, "for a parameter name")
		if err != nil {
			return nil, err
		}
		param := ast.Param{At: pn.Pos, Name: pn.Text}
		if p.accept(token.Colon) {
			if param.Type, err = p.typeRef(); err != nil {
				return nil, err
			}
		}
		for _, prev := range out {
			if prev.Name == param.Name {
				return nil, diag.New("syntax error", pn.Pos, "parameter '%s' is listed twice", pn.Text)
			}
		}
		out = append(out, param)
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.RParen, "to close the parameter list"); err != nil {
		return nil, err
	}
	return out, nil
}

func (p *parser) serviceStmt() (ast.Stmt, error) {
	at := p.next().Pos
	name, err := p.expect(token.Name, "after 'service' (the service's name)")
	if err != nil {
		return nil, err
	}
	s := &ast.Service{At: at, Name: name.Text}
	if _, err := p.expect(token.Colon, "after the service name"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Newline, "after the service name (put each operation on its own line below)"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Indent, "for the service's operations"); err != nil {
		return nil, err
	}
	for !p.at(token.Dedent) && !p.at(token.EOF) {
		if p.accept(token.Newline) || p.accept(token.Pass) {
			continue
		}
		if !p.at(token.Def) {
			return nil, p.errHere("a service only lists operations, like `def send(to: str) fails Bounced`")
		}
		d, err := p.defSignature()
		if err != nil {
			return nil, err
		}
		if p.at(token.Colon) {
			return nil, p.errHere("service operations have no body; write the code in a layer: `layer Fake%s for %s:`", s.Name, s.Name)
		}
		if len(d.Needs) > 0 {
			return nil, diag.New("syntax error", d.At, "a service operation can't have `needs`; a layer says what it needs: `layer Real%s for %s needs Fs:`", s.Name, s.Name)
		}
		for _, m := range s.Methods {
			if m.Name == d.Name {
				return nil, diag.New("syntax error", d.At, "operation '%s' is listed twice", d.Name)
			}
		}
		s.Methods = append(s.Methods, d)
		if err := p.endOfStatement(); err != nil {
			return nil, err
		}
	}
	p.accept(token.Dedent)
	return s, nil
}

func (p *parser) layerStmt() (ast.Stmt, error) {
	at := p.next().Pos
	name, err := p.expect(token.Name, "after 'layer' (the layer's name)")
	if err != nil {
		return nil, err
	}
	l := &ast.Layer{At: at, Name: name.Text}
	if p.accept(token.LParen) {
		if l.Params, err = p.params(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(token.For, "after the layer name, like `layer FakeMailer for Mailer:`"); err != nil {
		return nil, err
	}
	svc, err := p.expect(token.Name, "after 'for' (the service this layer implements)")
	if err != nil {
		return nil, err
	}
	l.Service = svc.Text
	if p.accept(token.Needs) {
		if l.Needs, err = p.nameList(token.Needs); err != nil {
			return nil, err
		}
	}
	if l.Body, err = p.block("after the layer line"); err != nil {
		return nil, err
	}
	return l, nil
}

func (p *parser) importStmt() (ast.Stmt, error) {
	kw := p.next()
	name, err := p.expect(token.Name, "for the module's name (a file name without .nrv)")
	if err != nil {
		return nil, err
	}
	im := &ast.Import{At: kw.Pos, Module: name.Text}
	if kw.Kind == token.Import {
		return im, nil
	}
	if _, err := p.expect(token.Import, "after the module name, like `from config import page_size`"); err != nil {
		return nil, err
	}
	for {
		n, err := p.expect(token.Name, "for a name to import")
		if err != nil {
			return nil, err
		}
		im.Names = append(im.Names, n.Text)
		im.NameAt = append(im.NameAt, n.Pos)
		if !p.accept(token.Comma) {
			return im, nil
		}
	}
}

func (p *parser) structStmt() (ast.Stmt, error) {
	at := p.next().Pos
	name, err := p.expect(token.Name, "after 'struct' (the struct's name)")
	if err != nil {
		return nil, err
	}
	st := &ast.Struct{At: at, Name: name.Text}
	if _, err := p.expect(token.Colon, "after the struct name"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Newline, "after the struct name (put each field on its own line below)"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Indent, "for the struct's fields, like `name: str`"); err != nil {
		return nil, err
	}
	for !p.at(token.Dedent) && !p.at(token.EOF) {
		if p.accept(token.Newline) || p.accept(token.Pass) {
			continue
		}
		fn, err := p.expect(token.Name, "for a field name, like `name: str`")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.Colon, "after the field name (then its type, like `age: int`)"); err != nil {
			return nil, err
		}
		f := ast.Field{At: fn.Pos, Name: fn.Text}
		if f.Type, err = p.typeRef(); err != nil {
			return nil, err
		}
		if p.accept(token.Assign) {
			if f.Default, err = p.expr(); err != nil {
				return nil, err
			}
		} else {
			for _, prev := range st.Fields {
				if prev.Default != nil {
					return nil, diag.New("syntax error", fn.Pos, "field '%s' has no default, so it must come before fields that have one", fn.Text)
				}
			}
		}
		for _, prev := range st.Fields {
			if prev.Name == f.Name {
				return nil, diag.New("syntax error", fn.Pos, "field '%s' is listed twice", f.Name)
			}
		}
		st.Fields = append(st.Fields, f)
		if err := p.endOfStatement(); err != nil {
			return nil, err
		}
	}
	p.accept(token.Dedent)
	if len(st.Fields) == 0 {
		return nil, diag.New("syntax error", at, "struct %s has no fields", st.Name)
	}
	return st, nil
}

func (p *parser) matchStmt() (ast.Stmt, error) {
	at := p.next().Pos
	subj, err := p.expr()
	if err != nil {
		return nil, err
	}
	m := &ast.Match{At: at, Subject: subj}
	if _, err := p.expect(token.Colon, "after the value to match"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Newline, "after `match ...:` (put each case on its own line below)"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Indent, "for the cases, like `case 0:`"); err != nil {
		return nil, err
	}
	for !p.at(token.Dedent) && !p.at(token.EOF) {
		if p.accept(token.Newline) {
			continue
		}
		ct, err := p.expect(token.Case, "inside match (each branch starts with `case`)")
		if err != nil {
			return nil, err
		}
		pat, err := p.pattern()
		if err != nil {
			return nil, err
		}
		mc := ast.MatchCase{At: ct.Pos, Pat: pat}
		if p.accept(token.If) {
			if mc.Guard, err = p.expr(); err != nil {
				return nil, err
			}
		}
		if mc.Body, err = p.block("after the case pattern"); err != nil {
			return nil, err
		}
		m.Cases = append(m.Cases, mc)
	}
	p.accept(token.Dedent)
	if len(m.Cases) == 0 {
		return nil, diag.New("syntax error", at, "match needs at least one case")
	}
	return m, nil
}

func (p *parser) pattern() (ast.Pattern, error) {
	first, err := p.singlePattern()
	if err != nil {
		return nil, err
	}
	if !p.at(token.Pipe) {
		return first, nil
	}
	or := &ast.PatOr{At: first.Pos(), Alts: []ast.Pattern{first}}
	for p.accept(token.Pipe) {
		alt, err := p.singlePattern()
		if err != nil {
			return nil, err
		}
		if _, ok := alt.(*ast.PatBind); ok {
			return nil, diag.New("syntax error", alt.Pos(), "a name that captures a value can't be one of several | choices")
		}
		or.Alts = append(or.Alts, alt)
	}
	if _, ok := first.(*ast.PatBind); ok {
		return nil, diag.New("syntax error", first.Pos(), "a name that captures a value can't be one of several | choices")
	}
	return or, nil
}

func isCapitalized(s string) bool { return s != "" && s[0] >= 'A' && s[0] <= 'Z' }

// isPlainValue reports whether e is a literal number, bool or nil, maybe negated.
func isPlainValue(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.IntLit, *ast.FloatLit, *ast.BoolLit, *ast.NilLit:
		return true
	case *ast.Unary:
		switch x.X.(type) {
		case *ast.IntLit, *ast.FloatLit:
			return x.Op == token.Minus
		}
	}
	return false
}

func (p *parser) singlePattern() (ast.Pattern, error) {
	if err := p.nest(); err != nil {
		return nil, err
	}
	defer p.leave()
	t := p.peek()
	switch t.Kind {
	case token.Name:
		p.next()
		if t.Text == "_" {
			return &ast.PatWild{At: t.Pos}, nil
		}
		if !isCapitalized(t.Text) {
			return &ast.PatBind{At: t.Pos, Name: t.Text}, nil
		}
		if !p.accept(token.LParen) {
			return &ast.PatName{At: t.Pos, Name: t.Text}, nil
		}
		sp := &ast.PatStruct{At: t.Pos, Name: t.Text}
		for !p.at(token.RParen) {
			if p.at(token.Name) && p.peekAt(1).Kind == token.Assign {
				n := p.next()
				p.next()
				sub, err := p.pattern()
				if err != nil {
					return nil, err
				}
				sp.Kw = append(sp.Kw, ast.KwPat{At: n.Pos, Name: n.Text, Pat: sub})
			} else {
				if len(sp.Kw) > 0 {
					return nil, p.errHere("unnamed patterns must come before named ones")
				}
				sub, err := p.pattern()
				if err != nil {
					return nil, err
				}
				sp.Pos_ = append(sp.Pos_, sub)
			}
			if !p.accept(token.Comma) {
				break
			}
		}
		if _, err := p.expect(token.RParen, "to close the pattern"); err != nil {
			return nil, err
		}
		return sp, nil
	case token.Int, token.Float, token.True, token.False, token.Nil, token.Minus:
		e, err := p.unary()
		if err != nil {
			return nil, err
		}
		if !isPlainValue(e) {
			return nil, diag.New("syntax error", t.Pos, "a case pattern must be a plain value like 0, -1 or \"x\". To compare with something worked out, use a guard: `case x if x == ...:`")
		}
		return &ast.PatLit{At: t.Pos, Value: e}, nil
	case token.String:
		p.next()
		e, err := p.stringLit(t)
		if err != nil {
			return nil, err
		}
		if s, ok := e.(*ast.StrLit); ok {
			for _, part := range s.Parts {
				if part.Expr != nil {
					return nil, diag.New("syntax error", t.Pos, "a case pattern can't use {interpolation}")
				}
			}
		}
		return &ast.PatLit{At: t.Pos, Value: e}, nil
	}
	return nil, p.errHere("expected a pattern (a value like 0 or \"x\", a name, _, or a struct like User(name=\"Ada\")), found %s", describe(t))
}

func (p *parser) nameList(after token.Kind) ([]string, error) {
	var out []string
	for {
		n, err := p.expect(token.Name, "after '"+after.String()+"'")
		if err != nil {
			return nil, err
		}
		out = append(out, n.Text)
		if !p.accept(token.Comma) {
			return out, nil
		}
	}
}

func (p *parser) typeRef() (*ast.TypeRef, error) {
	if err := p.nest(); err != nil {
		return nil, err
	}
	defer p.leave()
	var n token.Token
	var err error
	if p.at(token.Nil) { // allow `-> nil`
		n = p.next()
		n.Text = "nil"
	} else if n, err = p.expect(token.Name, "for a type"); err != nil {
		return nil, err
	}
	t := &ast.TypeRef{At: n.Pos, Name: n.Text}
	if p.accept(token.LBracket) {
		for {
			a, err := p.typeRef()
			if err != nil {
				return nil, err
			}
			t.Args = append(t.Args, a)
			if !p.accept(token.Comma) {
				break
			}
		}
		if _, err := p.expect(token.RBracket, "to close the type"); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (p *parser) ifStmt() (ast.Stmt, error) {
	at := p.next().Pos
	cond, err := p.expr()
	if err != nil {
		return nil, err
	}
	s := &ast.If{At: at, Cond: cond}
	if s.Then, err = p.block("after the if condition"); err != nil {
		return nil, err
	}
	for p.at(token.Elif) {
		p.next()
		c, err := p.expr()
		if err != nil {
			return nil, err
		}
		body, err := p.block("after the elif condition")
		if err != nil {
			return nil, err
		}
		s.Elifs = append(s.Elifs, ast.Elif{Cond: c, Body: body})
	}
	if p.accept(token.Else) {
		if s.Else, err = p.block("after 'else'"); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (p *parser) whileStmt() (ast.Stmt, error) {
	at := p.next().Pos
	cond, err := p.expr()
	if err != nil {
		return nil, err
	}
	body, err := p.block("after the while condition")
	if err != nil {
		return nil, err
	}
	return &ast.While{At: at, Cond: cond, Body: body}, nil
}

func (p *parser) forStmt() (ast.Stmt, error) {
	at := p.next().Pos
	v, err := p.expect(token.Name, "after 'for' (the loop variable)")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(token.In, "after the loop variable"); err != nil {
		return nil, err
	}
	iter, err := p.expr()
	if err != nil {
		return nil, err
	}
	body, err := p.block("after the for loop header")
	if err != nil {
		return nil, err
	}
	return &ast.For{At: at, Var: v.Text, Iter: iter, Body: body}, nil
}

func (p *parser) testStmt() (ast.Stmt, error) {
	at := p.next().Pos
	name, err := p.expect(token.String, "after 'test' (the test's name in quotes)")
	if err != nil {
		return nil, err
	}
	t := &ast.Test{At: at, Name: lexer.PlainText(name.Text)}
	if p.accept(token.For) {
		for {
			n, err := p.expect(token.Name, "for an input name, like `for x in ints(0, 100)`")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(token.In, "after the input name"); err != nil {
				return nil, err
			}
			gen, err := p.additive()
			if err != nil {
				return nil, err
			}
			for _, b := range t.Binders {
				if b.Name == n.Text {
					return nil, diag.New("syntax error", n.Pos, "input '%s' is listed twice", n.Text)
				}
			}
			t.Binders = append(t.Binders, ast.Binder{At: n.Pos, Name: n.Text, Gen: gen})
			if !p.accept(token.Comma) {
				break
			}
		}
	}
	if t.Body, err = p.block("after the test name"); err != nil {
		return nil, err
	}
	return t, nil
}

func (p *parser) provideStmt() (ast.Stmt, error) {
	at := p.next().Pos
	s := &ast.Provide{At: at}
	for {
		l, err := p.postfix()
		if err != nil {
			return nil, err
		}
		switch x := l.(type) {
		case *ast.Ident:
		case *ast.Call:
			if _, ok := x.Fn.(*ast.Ident); !ok {
				return nil, diag.New("syntax error", l.Pos(), "provide takes layer names like MemFs or FixedClock(1000)")
			}
		default:
			return nil, diag.New("syntax error", l.Pos(), "provide takes layer names like MemFs or FixedClock(1000)")
		}
		s.Layers = append(s.Layers, l)
		name := ""
		if p.accept(token.As) {
			n, err := p.expect(token.Name, "after 'as' (a name for this layer)")
			if err != nil {
				return nil, err
			}
			name = n.Text
		}
		s.Names = append(s.Names, name)
		if !p.accept(token.Comma) {
			break
		}
	}
	var err error
	if s.Body, err = p.block("after the provided layers"); err != nil {
		return nil, err
	}
	return s, nil
}

// forkStmt parses a race or parallel block. Each statement in it is a branch;
// `do:` makes one branch out of several statements.
func (p *parser) forkStmt() (ast.Stmt, error) {
	kw := p.next()
	s := &ast.Fork{At: kw.Pos, Race: kw.Kind == token.Race}
	if _, err := p.expect(token.Colon, "after '"+s.Word()+"'"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Newline, "after `"+s.Word()+":` (put each branch on its own line below)"); err != nil {
		return nil, err
	}
	if _, err := p.expect(token.Indent, "for the branches of "+s.Word()); err != nil {
		return nil, err
	}
	for !p.at(token.Dedent) && !p.at(token.EOF) {
		if p.accept(token.Newline) {
			continue
		}
		b := ast.Branch{At: p.peek().Pos}
		if p.accept(token.Do) {
			body, err := p.block("after 'do'")
			if err != nil {
				return nil, err
			}
			b.Body = body
		} else {
			st, err := p.stmt()
			if err != nil {
				return nil, err
			}
			b.Body = []ast.Stmt{st}
		}
		s.Branches = append(s.Branches, b)
	}
	p.accept(token.Dedent)
	return s, nil
}

// ---------- expressions ----------

func (p *parser) expr() (ast.Expr, error) {
	if err := p.nest(); err != nil {
		return nil, err
	}
	defer p.leave()
	if p.at(token.Lambda) {
		return p.lambda()
	}
	return p.or()
}

// lambda parses `lambda a, b: expr`.
func (p *parser) lambda() (ast.Expr, error) {
	at := p.next().Pos
	d := &ast.Def{At: at, Name: "lambda"}
	for !p.at(token.Colon) {
		n, err := p.expect(token.Name, "for a lambda parameter")
		if err != nil {
			return nil, err
		}
		for _, prev := range d.Params {
			if prev.Name == n.Text {
				return nil, diag.New("syntax error", n.Pos, "parameter '%s' is listed twice", n.Text)
			}
		}
		d.Params = append(d.Params, ast.Param{At: n.Pos, Name: n.Text})
		if !p.accept(token.Comma) {
			break
		}
	}
	if _, err := p.expect(token.Colon, "after the lambda's parameters"); err != nil {
		return nil, err
	}
	body, err := p.expr()
	if err != nil {
		return nil, err
	}
	d.Body = []ast.Stmt{&ast.Return{At: body.Pos(), Value: body}}
	return &ast.Lambda{At: at, Def: d}, nil
}

func (p *parser) coalesce() (ast.Expr, error) {
	l, err := p.additive()
	if err != nil {
		return nil, err
	}
	for p.at(token.Coalesce) {
		left := p.height
		op := p.next()
		r, err := p.additive()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		l = &ast.Coalesce{At: op.Pos, L: l, R: r}
	}
	return l, nil
}

func (p *parser) or() (ast.Expr, error) {
	l, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.at(token.Or) {
		left := p.height
		op := p.next()
		r, err := p.and()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		l = &ast.Logical{At: op.Pos, Op: token.Or, L: l, R: r}
	}
	return l, nil
}

func (p *parser) and() (ast.Expr, error) {
	l, err := p.not()
	if err != nil {
		return nil, err
	}
	for p.at(token.And) {
		left := p.height
		op := p.next()
		r, err := p.not()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		l = &ast.Logical{At: op.Pos, Op: token.And, L: l, R: r}
	}
	return l, nil
}

func (p *parser) not() (ast.Expr, error) {
	if p.at(token.Not) {
		if err := p.nest(); err != nil {
			return nil, err
		}
		defer p.leave()
		op := p.next()
		x, err := p.not()
		if err != nil {
			return nil, err
		}
		return &ast.Unary{At: op.Pos, Op: token.Not, X: x}, nil
	}
	return p.comparison()
}

func (p *parser) comparison() (ast.Expr, error) {
	l, err := p.coalesce()
	if err != nil {
		return nil, err
	}
	for {
		k := p.peek().Kind
		isNotIn := k == token.Not && p.peekAt(1).Kind == token.In
		switch k {
		case token.Eq, token.NotEq, token.Lt, token.LtEq, token.Gt, token.GtEq, token.In:
		default:
			if !isNotIn {
				return l, nil
			}
		}
		left := p.height
		op := p.next()
		if isNotIn {
			p.next() // in
		}
		r, err := p.coalesce()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		if isNotIn {
			l = &ast.Unary{At: op.Pos, Op: token.Not, X: &ast.Binary{At: op.Pos, Op: token.In, L: l, R: r}}
		} else {
			l = &ast.Binary{At: op.Pos, Op: op.Kind, L: l, R: r}
		}
	}
}

func (p *parser) additive() (ast.Expr, error) {
	l, err := p.multiplicative()
	if err != nil {
		return nil, err
	}
	for p.at(token.Plus) || p.at(token.Minus) {
		left := p.height
		op := p.next()
		r, err := p.multiplicative()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		l = &ast.Binary{At: op.Pos, Op: op.Kind, L: l, R: r}
	}
	return l, nil
}

func (p *parser) multiplicative() (ast.Expr, error) {
	l, err := p.unary()
	if err != nil {
		return nil, err
	}
	for p.at(token.Star) || p.at(token.Slash) || p.at(token.Percent) {
		left := p.height
		op := p.next()
		r, err := p.unary()
		if err != nil {
			return nil, err
		}
		if err := p.join(left, op.Pos); err != nil {
			return nil, err
		}
		l = &ast.Binary{At: op.Pos, Op: op.Kind, L: l, R: r}
	}
	return l, nil
}

// callPos is where a call's errors should point: the function's name.
func callPos(fn ast.Expr) token.Pos {
	if a, ok := fn.(*ast.Attr); ok {
		return a.At
	}
	return fn.Pos()
}

func (p *parser) unary() (ast.Expr, error) {
	if p.at(token.TryKw) || p.at(token.Minus) {
		if err := p.nest(); err != nil {
			return nil, err
		}
		defer p.leave()
	}
	if p.at(token.TryKw) {
		op := p.next()
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &ast.Capture{At: op.Pos, X: x}, nil
	}
	if p.at(token.Minus) {
		op := p.next()
		if n := p.peek(); n.Kind == token.Int && n.Text == "9223372036854775808" && !startsPostfix(p.peekAt(1).Kind) {
			p.next() // the smallest int, which has no positive twin
			p.height = 1
			return &ast.IntLit{At: op.Pos, Value: math.MinInt64}, nil
		}
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &ast.Unary{At: op.Pos, Op: token.Minus, X: x}, nil
	}
	return p.postfix()
}

func startsPostfix(k token.Kind) bool {
	return k == token.LParen || k == token.LBracket || k == token.Dot || k == token.Question
}

func (p *parser) postfix() (ast.Expr, error) {
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for {
		// The tree grows by one level for each (), [], . and ?, and is at
		// least as deep as what is inside the brackets.
		left, inside, at := p.height, 0, p.peek().Pos
		if !startsPostfix(p.peek().Kind) {
			return x, nil
		}
		switch p.peek().Kind {
		case token.LParen:
			p.next()
			call := &ast.Call{At: callPos(x), Fn: x}
			for !p.at(token.RParen) {
				if p.at(token.Name) && p.peekAt(1).Kind == token.Assign {
					n := p.next()
					p.next() // =
					v, err := p.expr()
					if err != nil {
						return nil, err
					}
					for _, k := range call.Kwargs {
						if k.Name == n.Text {
							return nil, diag.New("syntax error", n.Pos, "'%s' is given twice", n.Text)
						}
					}
					call.Kwargs = append(call.Kwargs, ast.KwArg{At: n.Pos, Name: n.Text, Value: v})
					inside = max(inside, p.height)
				} else {
					if len(call.Kwargs) > 0 {
						return nil, p.errHere("unnamed arguments must come before named ones like name=value")
					}
					a, err := p.expr()
					if err != nil {
						return nil, err
					}
					call.Args = append(call.Args, a)
					inside = max(inside, p.height)
				}
				if !p.accept(token.Comma) {
					break
				}
			}
			if _, err := p.expect(token.RParen, "to close the call"); err != nil {
				return nil, err
			}
			x = call
		case token.LBracket:
			p.next()
			idx, err := p.expr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(token.RBracket, "to close the index"); err != nil {
				return nil, err
			}
			x = &ast.Index{At: at, X: x, Idx: idx}
			inside = p.height
		case token.Dot:
			p.next()
			n, err := p.expect(token.Name, "after '.'")
			if err != nil {
				return nil, err
			}
			x = &ast.Attr{At: n.Pos, X: x, Name: n.Text}
		case token.Question:
			p.next()
			x = &ast.Try{At: at, X: x}
		}
		p.height = inside
		if err := p.join(left, at); err != nil {
			return nil, err
		}
	}
}

func (p *parser) primary() (ast.Expr, error) {
	t := p.peek()
	p.height = 1
	switch t.Kind {
	case token.Name:
		p.next()
		return &ast.Ident{At: t.Pos, Name: t.Text}, nil
	case token.Int:
		p.next()
		v, err := strconv.ParseInt(t.Text, 10, 64)
		if err != nil {
			return nil, diag.New("syntax error", t.Pos, "the number %s is too big for an int", short(t.Text))
		}
		return &ast.IntLit{At: t.Pos, Value: v}, nil
	case token.Float:
		p.next()
		v, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			return nil, diag.New("syntax error", t.Pos, "the number %s is too big for a float", short(t.Text))
		}
		return &ast.FloatLit{At: t.Pos, Value: v}, nil
	case token.String:
		p.next()
		return p.stringLit(t)
	case token.True, token.False:
		p.next()
		return &ast.BoolLit{At: t.Pos, Value: t.Kind == token.True}, nil
	case token.Nil:
		p.next()
		return &ast.NilLit{At: t.Pos}, nil
	case token.LParen:
		p.next()
		x, err := p.expr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(token.RParen, "to close the parenthesis"); err != nil {
			return nil, err
		}
		return x, nil
	case token.LBracket:
		p.next()
		l := &ast.ListLit{At: t.Pos}
		inside := 0
		for !p.at(token.RBracket) {
			item, err := p.expr()
			if err != nil {
				return nil, err
			}
			l.Items = append(l.Items, item)
			inside = max(inside, p.height)
			if !p.accept(token.Comma) {
				break
			}
		}
		if _, err := p.expect(token.RBracket, "to close the list"); err != nil {
			return nil, err
		}
		p.height = inside + 1
		return l, nil
	case token.LBrace:
		p.next()
		m := &ast.MapLit{At: t.Pos}
		inside := 0
		for !p.at(token.RBrace) {
			k, err := p.expr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(token.Colon, "between a map key and its value"); err != nil {
				return nil, err
			}
			inside = max(inside, p.height)
			v, err := p.expr()
			if err != nil {
				return nil, err
			}
			m.Entries = append(m.Entries, ast.MapEntry{Key: k, Value: v})
			inside = max(inside, p.height)
			if !p.accept(token.Comma) {
				break
			}
		}
		if _, err := p.expect(token.RBrace, "to close the map"); err != nil {
			return nil, err
		}
		p.height = inside + 1
		return m, nil
	}
	return nil, p.errHere("expected an expression, found %s", describe(t))
}

// stringLit splits "hi {name}!" into text and expression parts.
func (p *parser) stringLit(t token.Token) (ast.Expr, error) {
	s := &ast.StrLit{At: t.Pos}
	inside := 0
	runes := []rune(t.Text)
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			s.Parts = append(s.Parts, ast.StrPart{Text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == lexer.Literal {
			i++
			text.WriteRune(runes[i])
			continue
		}
		if r != '{' {
			text.WriteRune(r)
			continue
		}
		j := closing(runes, i)
		if j >= len(runes) {
			return nil, diag.New("syntax error", t.Pos, "'{' in this string is never closed. Inside {} you can't use quotes, so give that value a name on the line above. For a plain brace write \\{")
		}
		inner := strings.TrimSpace(written(runes[i+1 : j]))
		if inner == "" {
			return nil, diag.New("syntax error", t.Pos, "empty {} in string; write \\{ for a literal brace")
		}
		e, err := p.inline(inner)
		if err != nil {
			if de, ok := err.(*diag.Error); ok {
				return nil, diag.New("syntax error", t.Pos, "inside {%s} in this string: %s", short(inner), de.Msg)
			}
			return nil, err
		}
		inside = max(inside, p.height)
		shiftPos(e, t.Pos)
		flush()
		s.Parts = append(s.Parts, ast.StrPart{Expr: e})
		i = j
	}
	flush()
	p.height = inside + 1
	return s, nil
}

// closing finds the } that belongs to the { at i, or returns len(text). The
// code between them can have strings, and brackets in those don't count.
func closing(text []rune, i int) int {
	depth, inString := 1, false
	for j := i + 1; j < len(text); j++ {
		switch r := text[j]; {
		case r == lexer.Literal || r == '\\' && inString:
			j++ // the next one stands for itself
		case r == '"':
			inString = !inString
		case r == '{' && !inString:
			depth++
		case r == '}' && !inString:
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return len(text)
}

// inline parses the code of an interpolation.
func (p *parser) inline(src string) (ast.Expr, error) {
	toks, err := lexer.LexInline(src)
	if err != nil {
		return nil, err
	}
	in := &parser{toks: toks, nested: p.nested}
	e, err := in.onlyExpr()
	p.height = in.height
	return e, err
}

// written is the code inside an interpolation as it was typed: a \{ in it
// belongs to a string inside that code.
func written(code []rune) string {
	var b strings.Builder
	for i := 0; i < len(code); i++ {
		if code[i] == lexer.Literal {
			i++
			if code[i] == '{' {
				b.WriteByte('\\')
			}
		}
		b.WriteRune(code[i])
	}
	return b.String()
}

// shiftPos points every node of an interpolated expression at its string, so
// runtime errors inside "{...}" show the right line.
func shiftPos(e ast.Expr, at token.Pos) {
	switch x := e.(type) {
	case *ast.Ident:
		x.At = at
	case *ast.IntLit:
		x.At = at
	case *ast.FloatLit:
		x.At = at
	case *ast.StrLit:
		x.At = at
		for _, part := range x.Parts {
			if part.Expr != nil {
				shiftPos(part.Expr, at)
			}
		}
	case *ast.BoolLit:
		x.At = at
	case *ast.NilLit:
		x.At = at
	case *ast.ListLit:
		x.At = at
		for _, it := range x.Items {
			shiftPos(it, at)
		}
	case *ast.MapLit:
		x.At = at
		for _, en := range x.Entries {
			shiftPos(en.Key, at)
			shiftPos(en.Value, at)
		}
	case *ast.Unary:
		x.At = at
		shiftPos(x.X, at)
	case *ast.Binary:
		x.At = at
		shiftPos(x.L, at)
		shiftPos(x.R, at)
	case *ast.Logical:
		x.At = at
		shiftPos(x.L, at)
		shiftPos(x.R, at)
	case *ast.Coalesce:
		x.At = at
		shiftPos(x.L, at)
		shiftPos(x.R, at)
	case *ast.Call:
		x.At = at
		shiftPos(x.Fn, at)
		for _, a := range x.Args {
			shiftPos(a, at)
		}
		for i := range x.Kwargs {
			x.Kwargs[i].At = at
			shiftPos(x.Kwargs[i].Value, at)
		}
	case *ast.Index:
		x.At = at
		shiftPos(x.X, at)
		shiftPos(x.Idx, at)
	case *ast.Attr:
		x.At = at
		shiftPos(x.X, at)
	case *ast.Try:
		x.At = at
		shiftPos(x.X, at)
	case *ast.Capture:
		x.At = at
		shiftPos(x.X, at)
	case *ast.Lambda:
		x.At = at
		x.Def.At = at
		if r, ok := x.Def.Body[0].(*ast.Return); ok {
			r.At = at
			shiftPos(r.Value, at)
		}
	}
}
