// Package docs builds Nerve's documentation site from the Markdown files in
// docs/pages. The pages use a small part of Markdown, so they can also be read
// on GitHub. Every code sample in them is run by the tests in this package.
package docs

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strings"
)

//go:embed pages/*.md assets/*
var files embed.FS

// Group is a heading in the list of pages, and the pages under it.
type Group struct {
	Title string
	Pages []string // file names in docs/pages, without .md
}

// Nav is every page, in reading order.
var Nav = []Group{
	{"Start", []string{"index", "start"}},
	{"Guide", []string{"basics", "structs", "services", "errors", "tests", "branches", "modules"}},
	{"Reference", []string{"builtins", "methods", "builtin-services", "cli", "syntax", "messages"}},
}

// Page is one parsed page.
type Page struct {
	Name   string
	Title  string
	Blocks []Block
}

// Load parses every page in Nav.
func Load() ([]*Page, error) {
	var pages []*Page
	for _, g := range Nav {
		for _, name := range g.Pages {
			b, err := files.ReadFile("pages/" + name + ".md")
			if err != nil {
				return nil, err
			}
			p, err := parsePage(name, string(b))
			if err != nil {
				return nil, fmt.Errorf("docs/pages/%s.md:%w", name, err)
			}
			pages = append(pages, p)
		}
	}
	return pages, nil
}

// Build writes the site into dir. playground is the address of the browser
// playground seen from there, such as "../"; if it is empty, samples have no
// link to open them in it.
func Build(dir, playground string) error {
	pages, err := Load()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	layout, err := template.ParseFS(files, "assets/page.html")
	if err != nil {
		return err
	}
	for i, p := range pages {
		v := view{Page: p, Playground: playground, Groups: groups(pages, p)}
		v.Body = template.HTML(newRenderer(p, playground).page())
		v.Summary = plainText(firstPara(p))
		for _, b := range p.Blocks {
			if b.Kind == Heading && b.Level > 1 {
				v.Contents = append(v.Contents, link{Title: plainText(b.Text), Href: "#" + b.ID, Sub: b.Level > 2})
			}
		}
		if i > 0 {
			v.Prev = &link{Title: pages[i-1].Title, Href: pages[i-1].Name + ".html"}
		}
		if i+1 < len(pages) {
			v.Next = &link{Title: pages[i+1].Title, Href: pages[i+1].Name + ".html"}
		}
		var out strings.Builder
		if err := layout.Execute(&out, v); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, p.Name+".html"), []byte(out.String()), 0o644); err != nil {
			return err
		}
	}
	return writeAssets(dir, pages)
}

// view is what assets/page.html shows.
type view struct {
	*Page
	Summary    string
	Body       template.HTML
	Groups     []navGroup
	Contents   []link
	Prev, Next *link
	Playground string
}

type navGroup struct {
	Title string
	Links []link
}

type link struct {
	Title, Href string
	Here        bool // the page being shown
	Sub         bool // a heading below another one
}

func groups(pages []*Page, here *Page) []navGroup {
	titles := map[string]string{}
	for _, p := range pages {
		titles[p.Name] = p.Title
	}
	var out []navGroup
	for _, g := range Nav {
		ng := navGroup{Title: g.Title}
		for _, name := range g.Pages {
			ng.Links = append(ng.Links, link{Title: titles[name], Href: name + ".html", Here: name == here.Name})
		}
		out = append(out, ng)
	}
	return out
}

// entry is one thing the search box can find.
type entry struct {
	Title string `json:"t"`
	Page  string `json:"p"`
	Href  string `json:"h"`
	Words string `json:"w"` // the text right below the heading
}

func searchIndex(pages []*Page) []entry {
	var out []entry
	for _, p := range pages {
		out = append(out, entry{Title: p.Title, Page: p.Title, Href: p.Name + ".html", Words: plainText(firstPara(p))})
		for i, b := range p.Blocks {
			if b.Kind != Heading || b.Level == 1 {
				continue
			}
			e := entry{Title: plainText(b.Text), Page: p.Title, Href: p.Name + ".html#" + b.ID}
			if i+1 < len(p.Blocks) && p.Blocks[i+1].Kind == Para {
				e.Words = plainText(p.Blocks[i+1].Text)
			}
			out = append(out, e)
		}
	}
	return out
}

func firstPara(p *Page) string {
	for _, b := range p.Blocks {
		if b.Kind == Para {
			return b.Text
		}
	}
	return ""
}

func writeAssets(dir string, pages []*Page) error {
	index, err := json.Marshal(searchIndex(pages))
	if err != nil {
		return err
	}
	for _, name := range []string{"style.css", "docs.js", "text.woff2", "mono.woff2", "FONTS-LICENSE.txt"} {
		b, err := files.ReadFile("assets/" + name)
		if err != nil {
			return err
		}
		if name == "docs.js" {
			b = []byte(strings.Replace(string(b), "/*INDEX*/[]", string(index), 1))
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
