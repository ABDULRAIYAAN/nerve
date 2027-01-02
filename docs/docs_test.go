package docs

import (
	"encoding/base64"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ABDULRAIYAAN/nerve/internal/check"
	"github.com/ABDULRAIYAAN/nerve/internal/services"
	nerve "github.com/ABDULRAIYAAN/nerve/internal/token"
)

func load(t *testing.T) map[string]*Page {
	t.Helper()
	pages, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*Page{}
	for _, p := range pages {
		out[p.Name] = p
	}
	return out
}

// section returns the text below a heading, up to the next heading of the
// same level or higher. ok is false if there is no such heading.
func (p *Page) section(level int, title string) (sub *Page, text string, ok bool) {
	sub = &Page{Name: p.Name}
	for _, b := range p.Blocks {
		if b.Kind == Heading && b.Level <= level {
			if ok {
				break
			}
			ok = b.Level == level && plainText(b.Text) == title
			continue
		}
		if ok {
			sub.Blocks = append(sub.Blocks, b)
			text += b.Text + strings.Join(b.Items, "\n") + b.Code + "\n"
			for _, row := range b.Rows {
				text += strings.Join(row, " | ") + "\n"
			}
		}
	}
	return sub, text, ok
}

func TestEveryBuiltinIsDocumented(t *testing.T) {
	p := load(t)["builtins"]
	for _, name := range check.Builtins {
		_, text, ok := p.section(3, name)
		if !ok {
			t.Errorf("builtins.md has no ### %s", name)
		}
		for _, f := range services.BuiltinFails[name] {
			if !strings.Contains(text, f) {
				t.Errorf("builtins.md doesn't say that %s can fail with %s", name, f)
			}
		}
	}
}

// methodNames reads the names of the built-in methods from the code that
// implements them: every `case "name":` in strMethod, listMethod and mapMethod.
func methodNames(t *testing.T) map[string][]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../internal/interp/methods.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, d := range file.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || (fn.Name.Name != "strMethod" && fn.Name.Name != "listMethod" && fn.Name.Name != "mapMethod") {
			continue
		}
		for _, s := range fn.Body.List {
			sw, ok := s.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, c := range sw.Body.List {
				for _, e := range c.(*ast.CaseClause).List {
					name, err := strconv.Unquote(e.(*ast.BasicLit).Value)
					if err != nil {
						t.Fatal(err)
					}
					out[fn.Name.Name] = append(out[fn.Name.Name], name)
				}
			}
		}
	}
	return out
}

func TestEveryMethodIsDocumented(t *testing.T) {
	p := load(t)["methods"]
	names := methodNames(t)
	for fn, title := range map[string]string{"strMethod": "Text", "listMethod": "Lists", "mapMethod": "Maps"} {
		if len(names[fn]) < 5 {
			t.Fatalf("found only %v in %s", names[fn], fn)
		}
		part, _, ok := p.section(2, title)
		if !ok {
			t.Errorf("methods.md has no ## %s", title)
			continue
		}
		for _, name := range names[fn] {
			if _, _, ok := part.section(3, name); !ok {
				t.Errorf("methods.md has no ### %s below ## %s", name, title)
			}
		}
	}
}

func TestEveryServiceIsDocumented(t *testing.T) {
	p := load(t)["builtin-services"]
	for name, svc := range services.All {
		part, _, ok := p.section(2, name)
		if !ok {
			t.Errorf("builtin-services.md has no ## %s", name)
			continue
		}
		for _, m := range svc.Methods {
			_, text, ok := part.section(3, name+"."+m.Name)
			if !ok {
				t.Errorf("builtin-services.md has no ### %s.%s", name, m.Name)
			}
			for _, f := range m.Fails {
				if !strings.Contains(text, f) {
					t.Errorf("builtin-services.md doesn't say that %s.%s can fail with %s", name, m.Name, f)
				}
			}
		}
		for _, l := range svc.Layers {
			if _, _, ok := part.section(3, l); !ok {
				t.Errorf("builtin-services.md has no ### %s", l)
			}
		}
	}
}

func TestEveryKeywordIsDocumented(t *testing.T) {
	_, text, _ := load(t)["syntax"].section(2, "Keywords")
	for word := range nerve.Keywords {
		if !strings.Contains(text, "`"+word+"`") {
			t.Errorf("syntax.md doesn't list the keyword %s", word)
		}
	}
}

func TestEveryCommandIsDocumented(t *testing.T) {
	help, err := shell{buildNerve(t), t.TempDir()}.run("", "help")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("pages/cli.md")
	if err != nil {
		t.Fatal(err)
	}
	page := string(src)
	commands := regexp.MustCompile(`(?m)^  nerve ([a-z]+)`).FindAllStringSubmatch(help, -1)
	if len(commands) < 6 {
		t.Fatalf("found only %v in:\n%s", commands, help)
	}
	for _, m := range commands {
		if !strings.Contains(page, "\n## nerve "+m[1]+"\n") {
			t.Errorf("cli.md has no ## nerve %s", m[1])
		}
	}
	for _, flag := range regexp.MustCompile(`--[a-z]+|\[-k`).FindAllString(help, -1) {
		if flag = strings.Trim(flag, "["); !strings.Contains(page, "`"+flag) {
			t.Errorf("cli.md doesn't explain %s", flag)
		}
	}
}

func TestLinks(t *testing.T) {
	pages := load(t)
	var texts func(b Block) []string
	texts = func(b Block) []string {
		out := append([]string{b.Text}, b.Items...)
		for _, row := range b.Rows {
			out = append(out, row...)
		}
		return out
	}
	for name, p := range pages {
		for _, b := range p.Blocks {
			for _, text := range texts(b) {
				for _, s := range inline(text) {
					if s.kind != 'a' || strings.Contains(s.href, "://") {
						continue
					}
					file, anchor, _ := strings.Cut(s.href, "#")
					to := pages[strings.TrimSuffix(file, ".md")]
					if file == "" {
						to = p
					}
					if to == nil {
						t.Errorf("%s.md:%d: no page %s", name, b.Line, s.href)
						continue
					}
					found := anchor == ""
					for _, h := range to.Blocks {
						found = found || h.Kind == Heading && h.ID == anchor
					}
					if !found {
						t.Errorf("%s.md:%d: %s has no heading for %s", name, b.Line, to.Name, s.href)
					}
				}
			}
		}
	}
}

func TestReadmeLinks(t *testing.T) {
	for _, b := range readme(t).Blocks {
		for _, text := range append([]string{b.Text}, b.Items...) {
			for _, s := range inline(strings.ReplaceAll(text, "**", "")) {
				if s.kind != 'a' || strings.Contains(s.href, "://") {
					continue
				}
				if _, err := os.Stat(filepath.Join("..", s.href)); err != nil {
					t.Errorf("README.md:%d: %v", b.Line, err)
				}
			}
		}
	}
}

func TestBuild(t *testing.T) {
	dir := t.TempDir()
	if err := Build(dir, "../"); err != nil {
		t.Fatal(err)
	}
	sources, _ := filepath.Glob("pages/*.md")
	pages := load(t)
	if len(sources) != len(pages) {
		t.Errorf("%d files in docs/pages, but Nav lists %d", len(sources), len(pages))
	}
	opened := regexp.MustCompile(`href="\.\./index\.html#code=([^"]*)"`)
	markup := regexp.MustCompile(`<pre.*?</pre>|(?s:<style.*?</style>)|<[^>]*>`)
	samples := 0
	for name := range pages {
		b, err := os.ReadFile(filepath.Join(dir, name+".html"))
		if err != nil {
			t.Error(err)
			continue
		}
		html := string(b)
		for _, m := range opened.FindAllStringSubmatch(html, -1) {
			src, err := base64.RawURLEncoding.DecodeString(m[1])
			if err != nil || !utf8.Valid(src) || len(src) == 0 {
				t.Errorf("%s: a playground link doesn't hold a program: %v", name, err)
			}
			samples++
		}
		text := markup.ReplaceAllString(regexp.MustCompile(`(?s)<pre.*?</pre>|<code>.*?</code>`).ReplaceAllString(html, ""), "")
		for _, left := range []string{"**", "](", "`"} {
			if strings.Contains(text, left) {
				t.Errorf("%s: %q is left over from the Markdown", name, left)
			}
		}
	}
	if samples == 0 {
		t.Error("no sample can be opened in the playground")
	}
	js, _ := os.ReadFile(filepath.Join(dir, "docs.js"))
	if !strings.Contains(string(js), `{"t":"parse_int",`) {
		t.Error("the search box can't find parse_int")
	}
}

// The pages use plain punctuation, and nothing a phone can't show.
func TestStyle(t *testing.T) {
	sources, _ := filepath.Glob("pages/*.md")
	assets, _ := filepath.Glob("assets/*.[hcj]*")
	for _, path := range append(append(sources, assets...), "../README.md", "../CHANGELOG.md") {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			for _, r := range line {
				if r == '\u2014' || r == '\u2013' || r >= 0x2190 {
					t.Errorf("%s:%d: %q: use plain words and punctuation", path, i+1, r)
				}
			}
		}
	}
}

func TestMarkdown(t *testing.T) {
	p, err := parsePage("x", "# One `two`\n\nText with **bold `code`** and [a link](x.md#a_b).\nMore.\n\n- a\n  b\n- c\n\n| A | B |\n|---|---|\n| `x \\| y` | 2 |\n\n## Say `hi()`!\n\n## Say hi\n\n```sh\nls\n```\n")
	if err != nil {
		t.Fatal(err)
	}
	got := newRenderer(p, "").page()
	want := `<h1>One <code>two</code></h1>
<p>Text with <strong>bold <code>code</code></strong> and <a href="x.html#a_b">a link</a>. More.</p>
<ul>
<li>a b</li>
<li>c</li>
</ul>
<div class="table" tabindex="0"><table>
<tr><th>A</th><th>B</th></tr>
<tr><td><code>x | y</code></td><td>2</td></tr>
</table></div>
<h2 id="say-hi"><a href="#say-hi">Say <code>hi()</code>!</a></h2>
<h2 id="say-hi-1"><a href="#say-hi-1">Say hi</a></h2>
<figure>
<pre tabindex="0">ls</pre>
</figure>
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	for src, want := range map[string]string{
		"text\n":                               "1: a page starts with one # heading",
		"# A\n\n# B\n":                         "3: a page starts with one # heading",
		"# A\n\n```sh\nls\n":                   "3: this ``` is never closed",
		"# A\n\n<b>hi</b>\n":                   "3: the docs don't use",
		"# A\n\n| a | b |\n|---|---|\n| c |\n": "5: this row has 1 cells",
	} {
		if _, err := parsePage("x", src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", src, err, want)
		}
	}
}

func TestHighlight(t *testing.T) {
	src := "def f(p: str) -> int needs Fs fails Gone:\n    x = g(\"a {p + \"}\") ?? 1  # < 2\n"
	src = strings.Replace(src, `{p + "}`, `{p}`, 1)
	n := newNames([]string{src})
	want := `<span class="k">def</span> f(p: str) -&gt; int <span class="s">needs</span> <span class="s">Fs</span> <span class="e">fails</span> <span class="e">Gone</span>:
    x = g(<span class="t">&#34;a {</span>p<span class="t">}&#34;</span>) <span class="e">??</span> 1  <span class="c"># &lt; 2</span>
`
	if got := n.highlight(src); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// Code that stops the lexer is shown as it is.
	if got := n.highlight(`x = "<`); got != `x = &#34;&lt;` {
		t.Errorf("got %s", got)
	}
}

func TestValues(t *testing.T) {
	src, want := valuesProgram("xs = [1]\nxs.push(2)\nxs  # [1, 2]\n\"# no\"  # \"# no\"\n")
	if src != "xs = [1]\nxs.push(2)\nprint(repr(xs))\nprint(repr(\"# no\"))\n" || strings.Join(want, ";") != `[1, 2];"# no"` {
		t.Errorf("got %q and %q", src, want)
	}
}
