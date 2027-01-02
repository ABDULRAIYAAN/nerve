package docs

import (
	"encoding/base64"
	"fmt"
	"html"
	"strings"
)

// Code samples say what they are after the opening ```:
//
//	python greet.nrv        a program, saved as greet.nrv
//	python values           lines like `1 + 2  # 3`: an expression and its value
//	text nerve run greet.nrv
//	                        what that command prints
//	text prompt             a session at the interactive prompt
//	sh                      commands for your terminal
//
// They say "python" because GitHub has no colours for Nerve, and Python's fit.

// IsProgram reports whether a code block holds a whole .nrv file.
func (b Block) IsProgram() bool {
	return b.Kind == Code && strings.HasSuffix(b.Info, ".nrv") && b.File() != ""
}

// File is the file name of a program.
func (b Block) File() string {
	name, ok := strings.CutPrefix(b.Info, "python ")
	if !ok || name == "values" {
		return ""
	}
	return name
}

// IsValues reports whether a code block is a list of expressions and values.
func (b Block) IsValues() bool { return b.Kind == Code && b.Info == "python values" }

// Command is the command whose output a code block shows, or "".
func (b Block) Command() string {
	if cmd, ok := strings.CutPrefix(b.Info, "text "); ok && b.Kind == Code && strings.HasPrefix(cmd, "nerve ") {
		return cmd
	}
	return ""
}

type renderer struct {
	pg         *Page
	names      *names
	playground string
	b          strings.Builder
}

func newRenderer(p *Page, playground string) *renderer {
	var samples []string
	for _, b := range p.Blocks {
		if b.Kind == Code && strings.HasPrefix(b.Info, "python") {
			samples = append(samples, b.Code)
		}
	}
	return &renderer{pg: p, names: newNames(samples), playground: playground}
}

func (r *renderer) page() string {
	blocks := r.pg.Blocks
	for i := 0; i < len(blocks); i++ {
		b := blocks[i]
		switch b.Kind {
		case Heading:
			if b.Level == 1 {
				fmt.Fprintf(&r.b, "<h1>%s</h1>\n", r.inline(b.Text))
				continue
			}
			fmt.Fprintf(&r.b, "<h%d id=\"%s\"><a href=\"#%s\">%s</a></h%d>\n", b.Level, b.ID, b.ID, r.inline(b.Text), b.Level)
		case Para:
			fmt.Fprintf(&r.b, "<p>%s</p>\n", r.inline(b.Text))
		case List:
			tag := "ul"
			if b.Ordered {
				tag = "ol"
			}
			fmt.Fprintf(&r.b, "<%s>\n", tag)
			for _, it := range b.Items {
				fmt.Fprintf(&r.b, "<li>%s</li>\n", r.inline(it))
			}
			fmt.Fprintf(&r.b, "</%s>\n", tag)
		case Table:
			r.table(b)
		case Code:
			// A program and the output shown right after it are one figure.
			r.b.WriteString("<figure>\n")
			r.code(b)
			for i+1 < len(blocks) && blocks[i+1].Command() != "" && (b.IsProgram() || b.Command() != "") {
				i++
				r.code(blocks[i])
			}
			r.b.WriteString("</figure>\n")
		}
	}
	return r.b.String()
}

func (r *renderer) table(b Block) {
	// The wrapper scrolls sideways on a phone, and the page doesn't.
	r.b.WriteString("<div class=\"table\" tabindex=\"0\"><table>\n")
	for i, row := range b.Rows {
		tag := "td"
		if i == 0 {
			tag = "th"
		}
		r.b.WriteString("<tr>")
		for _, cell := range row {
			fmt.Fprintf(&r.b, "<%s>%s</%s>", tag, r.inline(cell), tag)
		}
		r.b.WriteString("</tr>\n")
	}
	r.b.WriteString("</table></div>\n")
}

func (r *renderer) code(b Block) {
	code := strings.TrimRight(b.Code, "\n")
	switch {
	case b.Command() != "":
		fmt.Fprintf(&r.b, "<p class=\"cmd\">%s</p>\n<pre class=\"out\" tabindex=\"0\">%s</pre>\n", html.EscapeString(b.Command()), output(code))
	case b.IsProgram():
		src := b.Code
		fmt.Fprintf(&r.b, "<p class=\"file\"><span>%s</span>", html.EscapeString(b.File()))
		if r.playground != "" && !strings.Contains("\n"+src, "\nimport ") && !strings.Contains("\n"+src, "\nfrom ") {
			fmt.Fprintf(&r.b, "<a href=\"%sindex.html#code=%s\">open in playground</a>", r.playground, base64.RawURLEncoding.EncodeToString([]byte(src)))
		}
		fmt.Fprintf(&r.b, "</p>\n<pre class=\"nrv\" tabindex=\"0\">%s</pre>\n", r.names.highlight(code))
	case b.IsValues():
		fmt.Fprintf(&r.b, "<pre class=\"nrv\" tabindex=\"0\">%s</pre>\n", r.names.highlight(code))
	default:
		fmt.Fprintf(&r.b, "<pre tabindex=\"0\">%s</pre>\n", html.EscapeString(code))
	}
}

// output marks the lines of a command's output that say something is wrong.
func output(text string) string {
	lines := strings.Split(html.EscapeString(text), "\n")
	for i, l := range lines {
		trimmed := strings.TrimLeft(l, " ")
		bar, caret := strings.Index(l, "|"), strings.LastIndex(l, "^")
		switch {
		case strings.HasPrefix(trimmed, "FAIL "), isProblem(trimmed):
			lines[i] = wrap("e", l)
		case bar >= 0 && caret > bar && strings.Trim(l, " |^") == "":
			lines[i] = l[:caret] + wrap("e", "^")
		}
	}
	return strings.Join(lines, "\n")
}

func isProblem(line string) bool {
	for _, kind := range []string{"syntax", "check", "type", "runtime", "import", "unhandled"} {
		if strings.HasPrefix(line, kind+" error: ") {
			return true
		}
	}
	return strings.HasPrefix(line, "assertion failed: ")
}

func (r *renderer) inline(text string) string {
	var b strings.Builder
	for _, s := range inline(text) {
		switch s.kind {
		case 't':
			b.WriteString(html.EscapeString(s.text))
		case 'c':
			b.WriteString("<code>" + r.names.inline(s.text) + "</code>")
		case 'b':
			b.WriteString("<strong>" + r.inline(s.text) + "</strong>")
		case 'a':
			b.WriteString(`<a href="` + html.EscapeString(pageLink(s.href)) + `">` + r.inline(s.text) + "</a>")
		}
	}
	return b.String()
}

// pageLink turns a link that works on GitHub into one that works on the site.
func pageLink(href string) string {
	if strings.Contains(href, "://") {
		return href
	}
	page, anchor, _ := strings.Cut(href, "#")
	page = strings.Replace(page, ".md", ".html", 1)
	if anchor != "" {
		anchor = "#" + anchor
	}
	return page + anchor
}
