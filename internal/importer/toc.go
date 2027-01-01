package importer

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/andiahmadysp/glossa/internal/text"
)

// Chapter is an entry of the table of contents and the block it starts at.
type Chapter struct {
	Label string
	Depth int // 1 is the top level
	Block int
}

// link is a table of contents entry before it is placed in the text.
type link struct {
	label, doc, fragment string
	depth                int
}

func linkTo(from, href, label string, depth int) link {
	_, fragment, _ := strings.Cut(href, "#")
	if u, err := url.PathUnescape(fragment); err == nil {
		fragment = u
	}
	return link{label: text.Collapse(text.Clean(label)), doc: Resolve(from, href), fragment: fragment, depth: depth}
}

// contents reads the navigation document, or the NCX of an EPUB 2. The one with more entries
// wins, since some books carry an almost empty one next to a full one.
func (a *archive) contents() []link {
	var nav, ncx []link
	for _, it := range a.pkg.Manifest {
		full := Resolve(a.root, it.Href)
		switch {
		case strings.Contains(" "+it.Properties+" ", " nav "):
			if data, err := readEntry(a.files, full); err == nil {
				nav = navLinks(full, Decode(data))
			}
		case it.MediaType == "application/x-dtbncx+xml":
			if data, err := readEntry(a.files, full); err == nil {
				ncx = ncxLinks(full, data)
			}
		}
	}
	if len(ncx) > len(nav) {
		return ncx
	}
	return nav
}

type navPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Points []navPoint `xml:"navPoint"`
}

func ncxLinks(from string, data []byte) []link {
	var ncx struct {
		Points []navPoint `xml:"navMap>navPoint"`
	}
	if decodeXML(data, &ncx) != nil {
		return nil
	}
	var out []link
	var walk func([]navPoint, int)
	walk = func(points []navPoint, depth int) {
		for _, p := range points {
			out = append(out, linkTo(from, p.Content.Src, p.Label, depth))
			walk(p.Points, depth+1)
		}
	}
	walk(ncx.Points, 1)
	return out
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func textOf(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
}

func navLinks(from, markup string) []link {
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		return nil
	}
	var toc *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if toc == nil && n.Type == html.ElementNode && n.Data == "nav" &&
			slices.Contains(strings.Fields(attr(n, "epub:type")), "toc") {
			toc = n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			find(c)
		}
	}
	find(doc)
	if toc == nil {
		return nil
	}
	var out []link
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "ol":
				depth++
			case "a":
				if href := attr(n, "href"); href != "" {
					out = append(out, linkTo(from, href, textOf(n), max(1, depth)))
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth)
		}
	}
	walk(toc, 0)
	return out
}

// span is where the blocks of one document sit in the book.
type span struct{ first, end int }

// place turns links into block positions. A link to a document that was left out is dropped.
func place(links []link, blocks []Block, docs map[string]string, spans map[string]span) []Chapter {
	var out []Chapter
	for _, l := range links {
		at, read := spans[l.doc]
		if !read || l.label == "" {
			continue
		}
		index := at.first
		if l.fragment != "" {
			id := regexp.MustCompile(`\s(?:id|name)\s*=\s*["']` + regexp.QuoteMeta(l.fragment) + `["']`)
			if m := id.FindStringIndex(docs[l.doc]); m != nil {
				for index < at.end && !after(blocks[index], m[0]) {
					index++
				}
			}
		}
		if index < len(blocks) {
			out = append(out, Chapter{Label: l.label, Depth: l.depth, Block: index})
		}
	}
	slices.SortStableFunc(out, func(a, b Chapter) int { return a.Block - b.Block })
	return out
}

// after reports whether the block has text past the byte offset of its document.
func after(b Block, offset int) bool {
	if b.Loc == nil {
		return false
	}
	for _, r := range slices.Backward(b.Loc.Runes) {
		if r.Start >= 0 {
			return r.End > offset
		}
	}
	return false
}
