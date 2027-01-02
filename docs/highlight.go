package docs

import (
	"html"
	"strings"

	"github.com/ABDULRAIYAAN/nerve/internal/lexer"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	"github.com/ABDULRAIYAAN/nerve/internal/token"
)

// The colours in the docs follow Nerve's main idea. Only two things in a
// program stand out: what it touches (services and layers) and how it can
// fail (errors). Everything else stays plain.
//
//	s  a service or layer, and the words needs, provide, service, layer
//	e  an error, and fails, fail, try, ? and ??
//	k  any other keyword
//	t  text in quotes
//	c  a comment

// names are the services, layers and errors that a page's samples declare.
type names struct {
	services, errors map[string]bool
}

func newNames(samples []string) *names {
	n := &names{services: map[string]bool{}, errors: map[string]bool{}}
	add := func(list []string) {
		for _, e := range list {
			n.errors[e] = true
		}
	}
	for name, s := range services.All {
		n.services[name] = true
		for _, m := range s.Methods {
			add(m.Fails)
		}
	}
	for name := range services.Layers {
		n.services[name] = true
	}
	for _, fails := range services.BuiltinFails {
		add(fails)
	}
	for _, src := range samples {
		n.learn(src)
	}
	return n
}

// learn finds the names after `service`, `layer`, `fail` and `fails` in src.
func (n *names) learn(src string) {
	toks, err := lexer.Lex(src)
	if err != nil {
		return
	}
	for i, t := range toks {
		switch t.Kind {
		case token.Service, token.Layer:
			n.services[toks[i+1].Text] = true
		case token.Fail, token.Fails:
			for j := i + 1; j < len(toks) && toks[j].Kind == token.Name; j += 2 {
				n.errors[toks[j].Text] = true
				if toks[j+1].Kind != token.Comma {
					break
				}
			}
		}
	}
}

func (n *names) class(t token.Token) string {
	switch t.Kind {
	case token.Needs, token.Provide, token.Service, token.Layer:
		return "s"
	case token.Fails, token.Fail, token.TryKw, token.Question, token.Coalesce:
		return "e"
	case token.String:
		return "t"
	case token.Name:
		if n.services[t.Text] {
			return "s"
		}
		if n.errors[t.Text] {
			return "e"
		}
		return ""
	}
	if _, ok := token.Keywords[t.Text]; ok {
		return "k"
	}
	return ""
}

// inline is highlight for code in the middle of a sentence, which only marks
// services and errors.
func (n *names) inline(src string) string {
	out := n.highlight(src)
	for _, class := range []string{"k", "t", "c"} {
		for start := `<span class="` + class + `">`; strings.Contains(out, start); {
			before, rest, _ := strings.Cut(out, start)
			text, after, _ := strings.Cut(rest, "</span>")
			out = before + text + after
		}
	}
	return out
}

// highlight turns Nerve code into HTML. Code with a syntax error that stops
// the lexer comes out without colours.
func (n *names) highlight(src string) string {
	toks, err := lexer.Lex(src)
	if err != nil {
		return html.EscapeString(src)
	}
	byLine := map[int][]token.Token{}
	for _, t := range toks {
		if t.Text != "" || t.Kind == token.String {
			byLine[t.Pos.Line] = append(byLine[t.Pos.Line], t)
		}
	}
	var b strings.Builder
	for i, line := range strings.Split(src, "\n") {
		if i > 0 {
			b.WriteByte('\n')
		}
		runes, at := []rune(line), 0
		for _, t := range byLine[i+1] {
			from, to := t.Pos.Col-1, t.End.Col-1
			b.WriteString(html.EscapeString(string(runes[at:from])))
			n.token(&b, t, string(runes[from:to]))
			at = to
		}
		rest := string(runes[at:])
		if strings.Contains(rest, "#") {
			space := rest[:strings.Index(rest, "#")]
			rest = space + wrap("c", html.EscapeString(rest[len(space):]))
		}
		b.WriteString(rest)
	}
	return b.String()
}

func (n *names) token(b *strings.Builder, t token.Token, text string) {
	if t.Kind != token.String {
		b.WriteString(wrap(n.class(t), html.EscapeString(text)))
		return
	}
	// The {expressions} in a string are code again.
	plain := func(s string) {
		if s != "" {
			b.WriteString(wrap("t", html.EscapeString(s)))
		}
	}
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' {
			i++
			continue
		}
		if text[i] != '{' {
			continue
		}
		end := closing(text, i)
		plain(text[start : i+1])
		b.WriteString(n.highlight(text[i+1 : end]))
		start, i = end, end
	}
	plain(text[start:])
}

// closing finds the } that matches the { at i.
func closing(text string, i int) int {
	depth := 0
	for j := i; j < len(text); j++ {
		switch text[j] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return j
			}
		}
	}
	return len(text)
}

func wrap(class, text string) string {
	if class == "" || text == "" {
		return text
	}
	return `<span class="` + class + `">` + text + `</span>`
}
