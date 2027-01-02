package docs

import (
	"fmt"
	"strings"
	"unicode"
)

// BlockKind is what a block of a page is.
type BlockKind int

const (
	Heading BlockKind = iota
	Para
	List
	Table
	Code
)

// Block is a heading, paragraph, list, table or code sample.
type Block struct {
	Kind    BlockKind
	Line    int    // where it starts in the .md file
	Level   int    // heading: 1 to 3
	ID      string // heading: its anchor, the same one GitHub makes
	Text    string // heading and paragraph
	Ordered bool   // list: 1. 2. 3.
	Items   []string
	Rows    [][]string // table: the first row is the header
	Info    string     // code: what follows the opening ```
	Code    string
}

// parsePage reads the part of Markdown that the pages use. Anything else is
// an error, so a typing mistake doesn't end up on the site.
func parsePage(name, src string) (*Page, error) {
	p := &Page{Name: name}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	ids := map[string]int{}
	for i := 0; i < len(lines); {
		line, b := lines[i], Block{Line: i + 1}
		switch {
		case strings.TrimSpace(line) == "":
			i++
			continue

		case strings.HasPrefix(line, "```"):
			b.Kind, b.Info = Code, strings.TrimSpace(line[3:])
			start := i + 1
			for i++; i < len(lines) && lines[i] != "```"; i++ {
			}
			if i == len(lines) {
				return nil, fmt.Errorf("%d: this ``` is never closed", b.Line)
			}
			b.Code = strings.Join(lines[start:i], "\n") + "\n"
			i++

		case strings.HasPrefix(line, "#"):
			b.Kind = Heading
			b.Level = len(line) - len(strings.TrimLeft(line, "#"))
			b.Text = strings.TrimSpace(line[b.Level:])
			if b.Level > 3 || b.Text == "" {
				return nil, fmt.Errorf("%d: headings are #, ## or ### and some text", b.Line)
			}
			if (b.Level == 1) != (len(p.Blocks) == 0) {
				return nil, fmt.Errorf("%d: a page starts with one # heading, and has no others", b.Line)
			}
			if b.Level == 1 {
				p.Title = plainText(b.Text)
			}
			b.ID = slug(plainText(b.Text))
			if n := ids[b.ID]; n > 0 {
				ids[b.ID]++
				b.ID = fmt.Sprintf("%s-%d", b.ID, n)
			} else {
				ids[b.ID] = 1
			}
			i++

		case strings.HasPrefix(line, "|"):
			b.Kind = Table
			for ; i < len(lines) && strings.HasPrefix(lines[i], "|"); i++ {
				row := tableRow(lines[i])
				if len(b.Rows) > 0 && len(row) != len(b.Rows[0]) {
					return nil, fmt.Errorf("%d: this row has %d cells, but the table has %d columns", i+1, len(row), len(b.Rows[0]))
				}
				if i+1 == b.Line+1 { // the |---|---| line
					if strings.Trim(strings.Join(row, ""), "-: ") != "" {
						return nil, fmt.Errorf("%d: the second line of a table must be |---|---|", i+1)
					}
					continue
				}
				b.Rows = append(b.Rows, row)
			}

		case isItem(line):
			b.Kind, b.Ordered = List, !strings.HasPrefix(line, "- ")
			for ; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
				if isItem(lines[i]) {
					b.Items = append(b.Items, lines[i][strings.Index(lines[i], " ")+1:])
				} else {
					b.Items[len(b.Items)-1] += " " + strings.TrimSpace(lines[i])
				}
			}

		default:
			if strings.ContainsAny(line[:1], "<> \t*+=") && !strings.HasPrefix(line, "**") {
				return nil, fmt.Errorf("%d: the docs don't use this kind of Markdown: %s", b.Line, line)
			}
			b.Kind = Para
			var text []string
			for ; i < len(lines) && strings.TrimSpace(lines[i]) != "" && !strings.HasPrefix(lines[i], "```"); i++ {
				text = append(text, strings.TrimSpace(lines[i]))
			}
			b.Text = strings.Join(text, " ")
		}
		if len(p.Blocks) == 0 && b.Kind != Heading {
			return nil, fmt.Errorf("%d: a page starts with one # heading, and has no others", b.Line)
		}
		p.Blocks = append(p.Blocks, b)
	}
	if len(p.Blocks) == 0 {
		return nil, fmt.Errorf("1: the page is empty")
	}
	return p, nil
}

// isItem reports whether a line starts a list item: "- text" or "1. text".
func isItem(line string) bool {
	if strings.HasPrefix(line, "- ") {
		return true
	}
	digits := len(line) - len(strings.TrimLeft(line, "0123456789"))
	return digits > 0 && strings.HasPrefix(line[digits:], ". ")
}

// tableRow splits "| a | b |" into cells. \| is a plain | inside a cell.
func tableRow(line string) []string {
	line = strings.ReplaceAll(line, `\|`, "\x00")
	cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
	for i, c := range cells {
		cells[i] = strings.TrimSpace(strings.ReplaceAll(c, "\x00", "|"))
	}
	return cells
}

// slug makes the anchor of a heading the way GitHub does.
func slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// span is a piece of text inside a paragraph, heading, item or cell.
type span struct {
	kind byte // 't' text, 'c' code, 'b' bold, 'a' link
	text string
	href string
}

// inline splits text into plain text, `code`, **bold** and [links](page.md).
func inline(text string) []span {
	var out []span
	plain := ""
	flush := func() {
		if plain != "" {
			out = append(out, span{kind: 't', text: plain})
			plain = ""
		}
	}
	for text != "" {
		if text[0] == '`' {
			// ``a ` b`` can hold a backtick, as in Markdown.
			tick := text[:len(text)-len(strings.TrimLeft(text, "`"))]
			if end := strings.Index(text[len(tick):], tick); end > 0 {
				flush()
				code := text[len(tick) : len(tick)+end]
				if len(tick) > 1 {
					code = strings.TrimSpace(code)
				}
				out = append(out, span{kind: 'c', text: code})
				text = text[2*len(tick)+end:]
				continue
			}
		}
		if strings.HasPrefix(text, "**") {
			if end := strings.Index(text[2:], "**"); end > 0 {
				flush()
				out = append(out, span{kind: 'b', text: text[2 : 2+end]})
				text = text[4+end:]
				continue
			}
		}
		if text[0] == '[' {
			if mid := strings.Index(text, "]("); mid > 0 {
				if end := strings.Index(text[mid:], ")"); end > 0 {
					flush()
					out = append(out, span{kind: 'a', text: text[1:mid], href: text[mid+2 : mid+end]})
					text = text[mid+end+1:]
					continue
				}
			}
		}
		plain += text[:1]
		text = text[1:]
	}
	flush()
	return out
}

// plainText is text without its markup, for titles and the search box.
func plainText(text string) string {
	var b strings.Builder
	for _, s := range inline(text) {
		switch s.kind {
		case 'a', 'b':
			b.WriteString(plainText(s.text))
		default:
			b.WriteString(s.text)
		}
	}
	return b.String()
}
