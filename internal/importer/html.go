package importer

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

var (
	sceneRe        = regexp.MustCompile(`^(?:[*•·~=_\-–—#]\s*){3,}$|^#$`)
	headingClassRe = regexp.MustCompile(`(?i)chapter|title|heading|part|subtitle`)
	// Project Gutenberg marks its own header and license, which are not part of the book.
	boilerplateRe = regexp.MustCompile(`(^|\s)(pg-boilerplate|pgheader|pg-header|pg-footer)(\s|$)`)
)

var blockTags = map[string]bool{"p": true, "div": true, "li": true, "blockquote": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "tr": true, "section": true, "article": true,
	"figcaption": true, "dd": true, "dt": true, "pre": true}
var headingTags = map[string]int{"h1": 1, "h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}
var voidTags = map[string]bool{"br": true, "hr": true, "img": true, "meta": true, "link": true, "input": true,
	"col": true, "area": true, "base": true, "wbr": true}
var skipTags = map[string]bool{"script": true, "style": true, "head": true, "title": true, "svg": true, "nav": true}

// rawTags are read by the tokenizer as raw text, which would swallow the rest of a document
// after a self-closed tag such as <title/>.
var rawTags = map[string]bool{"script": true, "style": true, "title": true, "textarea": true, "iframe": true,
	"noembed": true, "noframes": true, "noscript": true, "plaintext": true, "xmp": true}

type frame struct {
	class string
	el    *Element
}

type extractor struct {
	blocks   []Block
	buf      []rune
	at       []Range // where each rune of buf sits in the document
	stack    []frame
	skip     int
	em       int
	links    int // open <a> elements
	mark     int // buffer length where a possible footnote reference began, or -1
	noteLink bool

	tokStart, tokEnd int // byte range of the current token
}

var synthetic = Range{Start: -1, End: -1}

func (e *extractor) write(r rune, at Range) {
	at.Link = e.links > 0
	e.buf = append(e.buf, r)
	e.at = append(e.at, at)
}

// push adds a block made from buf, remembering where every rune and the block itself came from.
func (e *extractor) push(b Block, index []int, at []Range) {
	loc := &Loc{Chain: make([]*Element, len(e.stack)), Runes: make([]Range, len(index))}
	for i, f := range e.stack {
		loc.Chain[i] = f.el
	}
	for i, n := range index {
		if n < 0 {
			loc.Runes[i] = synthetic
		} else {
			loc.Runes[i] = at[n]
		}
	}
	b.Loc = loc
	e.blocks = append(e.blocks, b)
}

// dropNote removes the text of a footnote reference such as <sup>1</sup>. A note link may
// also be a word that explains itself, as in annotated editions, and that word stays.
func (e *extractor) dropNote(link bool) {
	if e.mark < 0 {
		return
	}
	from := min(e.mark, len(e.buf))
	e.mark = -1
	mark := string(e.buf[from:])
	if link && (!wordRe.MatchString(mark) || romanRe.MatchString(mark)) || noteMarkRe.MatchString(mark) {
		e.buf, e.at = e.buf[:from], e.at[:from]
	}
}

var emTags = map[string]bool{"em": true, "i": true, "cite": true}
var (
	noteMarkRe = regexp.MustCompile(`^\s*[\[\(]?(?:\d{1,3}|[*†‡§])[\]\)]?\s*$`)
	wordRe     = regexp.MustCompile(`\p{L}{2,}`)
	romanRe    = regexp.MustCompile(`^[^\p{L}]*(?:[ivx]+|[IVX]+)[^\p{L}]*$`)
)

func (e *extractor) flush() {
	raw, at := e.buf, e.at
	e.buf, e.at = nil, nil
	// italics that stay open across blocks continue in the next one
	for i := 0; i < e.em; i++ {
		e.write(emOpen, synthetic)
	}
	s, spans, index := normalizeRunes(raw, false)
	if s == "" {
		return
	}
	tag, cls := "p", ""
	for i := len(e.stack) - 1; i >= 0; i-- {
		if blockTags[e.stack[i].el.Tag] {
			tag, cls = e.stack[i].el.Tag, e.stack[i].class
			break
		}
	}
	switch {
	case headingTags[tag] > 0:
		e.push(Block{T: "h", Level: headingTags[tag], X: s}, index, at)
	case cls != "" && headingClassRe.MatchString(cls) && len(strings.Fields(s)) <= 12:
		e.push(Block{T: "h", Level: 2, X: s}, index, at)
	case sceneRe.MatchString(s):
		e.push(Block{T: "br"}, nil, nil)
	default:
		s, spans, index = normalizeRunes(raw, true)
		e.push(Block{T: "p", X: s, Em: spans}, index, at)
	}
}

func (e *extractor) start(tag, class string) {
	if skipTags[tag] {
		e.skip++
		return
	}
	if e.skip > 0 {
		return
	}
	switch {
	case tag == "br":
		e.write(breakMark, synthetic)
		return
	case tag == "hr":
		e.flush()
		e.blocks = append(e.blocks, Block{T: "br"})
		return
	case voidTags[tag]:
		return
	}
	if blockTags[tag] {
		e.flush()
	}
	if emTags[tag] {
		e.em++
		e.write(emOpen, synthetic)
	}
	if tag == "a" {
		e.links++
	}
	e.stack = append(e.stack, frame{class: class, el: &Element{Tag: tag, Start: e.tokStart}})
}

// noteStart and noteEnd bracket <sup> and footnote links.
func (e *extractor) noteStart() {
	if e.skip == 0 && e.mark < 0 {
		e.mark = len(e.buf)
	}
}

func (e *extractor) end(tag string) {
	if skipTags[tag] {
		e.skip = max(0, e.skip-1)
		return
	}
	if e.skip > 0 || voidTags[tag] {
		return
	}
	if emTags[tag] && e.em > 0 {
		e.em--
		e.write(emClose, synthetic)
	}
	if blockTags[tag] {
		e.flush()
	}
	if tag == "a" && e.links > 0 {
		e.links--
	}
	for i := len(e.stack) - 1; i >= 0; i-- {
		if e.stack[i].el.Tag == tag {
			e.stack[i].el.End = e.tokEnd
			for _, unclosed := range e.stack[i+1:] {
				unclosed.el.End = e.tokStart
			}
			e.stack = e.stack[:i]
			break
		}
	}
}

// htmlToBlocks splits one XHTML document into blocks. With all, Project Gutenberg's header and
// license are kept.
func htmlToBlocks(markup string, all bool) []Block {
	e := &extractor{mark: -1}
	z := html.NewTokenizer(strings.NewReader(markup))
	boiler, depth := "", 0 // element being left out, and how often its tag is nested
	for {
		tt := z.Next()
		e.tokStart, e.tokEnd = e.tokEnd, e.tokEnd+len(z.Raw())
		if boiler != "" && tt != html.ErrorToken {
			if name, _ := z.TagName(); string(name) == boiler {
				switch tt {
				case html.StartTagToken:
					depth++
				case html.EndTagToken:
					if depth--; depth == 0 {
						boiler = ""
					}
				}
			}
			continue
		}
		switch tt {
		case html.ErrorToken:
			e.flush()
			return e.blocks
		case html.TextToken:
			if e.skip == 0 {
				runes, at := decode(z.Raw(), e.tokStart)
				// Text rewrites the buffer behind Raw, so it is read second
				if text := string(z.Text()); text != string(runes) {
					runes = []rune(text)
					at = slices.Repeat([]Range{synthetic}, len(runes))
				}
				for i, r := range runes {
					e.write(r, at[i])
				}
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			tag := string(name)
			class, kind, id := "", "", ""
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				switch string(k) {
				case "class":
					class = string(v)
				case "epub:type", "role":
					kind = string(v)
				case "id":
					id = string(v)
				}
			}
			if tt == html.StartTagToken && !all && (boilerplateRe.MatchString(class) || id == "pg-header" || id == "pg-footer") {
				e.flush()
				boiler, depth = tag, 1
				continue
			}
			if tt == html.StartTagToken && (tag == "sup" || tag == "a" && strings.Contains(kind, "noteref")) {
				e.noteStart()
				if tag == "a" {
					e.noteLink = true
				}
			}
			e.start(tag, class)
			if tt == html.SelfClosingTagToken {
				if rawTags[tag] {
					z.NextIsNotRawText()
				}
				e.end(tag)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch tag := string(name); {
			case tag == "a" && e.noteLink:
				e.noteLink = false
				e.dropNote(true)
			case tag == "sup":
				e.dropNote(false)
			}
			e.end(string(name))
		}
	}
}

// entityLen is the length of the character reference that starts s, or 0.
func entityLen(s []byte) int {
	for i := 1; i < len(s) && i < 40; i++ {
		switch c := s[i]; {
		case c == ';':
			return i + 1
		case c != '#' && (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z'):
			return 0
		}
	}
	return 0
}

// decode lines up the characters of a text token with their bytes in the document.
func decode(raw []byte, base int) ([]rune, []Range) {
	var runes []rune
	var at []Range
	for i := 0; i < len(raw); {
		n, out := 1, ""
		switch {
		case raw[i] == '\r':
			if i+1 < len(raw) && raw[i+1] == '\n' {
				n = 2
			}
			out = "\n"
		case raw[i] == '&':
			out = "&"
			if size := entityLen(raw[i:]); size > 0 {
				ref := string(raw[i : i+size])
				if u := html.UnescapeString(ref); u != ref {
					out, n = u, size
				}
			}
		default:
			r, size := utf8.DecodeRune(raw[i:])
			out, n = string(r), size
		}
		for _, r := range out {
			runes = append(runes, r)
			at = append(at, Range{Start: base + i, End: base + i + n})
		}
		i += n
	}
	return runes, at
}
