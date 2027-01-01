package epub

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/importer"
)

// The package file of a source EPUB is edited in place rather than rewritten, so nothing in it
// is lost. This file finds the spots to edit.

const dcSpace = "http://purl.org/dc/elements/1.1/"

// added elements declare their namespace: the file may know it under another prefix, or not at all
const dcDeclared = ` xmlns:dc="` + dcSpace + `">`

type element struct {
	name, parent, space     string
	attrs                   []xml.Attr
	start, open, close, end int // "<" and end of the start tag, "<" and end of the end tag
	text                    string
}

func (e *element) attr(name string) string {
	for _, a := range e.attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (e *element) has(property string) bool {
	return strings.Contains(" "+e.attr("properties")+" ", " "+property+" ")
}

func elements(doc string) ([]*element, error) {
	d := xml.NewDecoder(strings.NewReader(doc))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var out, stack []*element
	for {
		at := int(d.InputOffset())
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			e := &element{name: t.Name.Local, space: t.Name.Space, attrs: t.Attr, start: at, open: int(d.InputOffset())}
			if len(stack) > 0 {
				e.parent = stack[len(stack)-1].name
			}
			out, stack = append(out, e), append(stack, e)
		case xml.EndElement:
			if len(stack) > 0 {
				e := stack[len(stack)-1]
				e.close, e.end = max(at, e.open), max(int(d.InputOffset()), e.open)
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		}
	}
}

// setAttr returns the start tag with an attribute set.
func setAttr(tag, name, value string) string {
	set := ` ` + name + `="` + attr(value) + `"`
	re := regexp.MustCompile(`\s` + regexp.QuoteMeta(name) + `\s*=\s*("[^"]*"|'[^']*')`)
	if re.MatchString(tag) {
		return re.ReplaceAllLiteralString(tag, set)
	}
	end := len(tag) - 1
	if strings.HasSuffix(tag, "/>") {
		end--
	}
	return strings.TrimRight(tag[:end], " \t\r\n") + set + tag[end:]
}

var pageMapRe = regexp.MustCompile(`\spage-map\s*=\s*("[^"]*"|'[^']*')`)

// attributes EPUB 3 no longer allows on metadata
var opfAttrRe = regexp.MustCompile(`\s(opf|xsi):[\w-]+\s*=\s*("[^"]*"|'[^']*')`)

type opfFile struct {
	file   string // path inside the EPUB
	doc    string
	all    []*element
	prefix string // namespace prefix of the package elements, such as "opf:"
	old    bool   // EPUB 2
}

func openPackage(read func(string) (string, error)) (*opfFile, error) {
	data, err := read("META-INF/container.xml")
	if err != nil {
		return nil, err
	}
	all, err := elements(data)
	if err != nil {
		return nil, fmt.Errorf("the EPUB has no readable package file: %w", err)
	}
	p := &opfFile{}
	for _, e := range all {
		if e.name == "rootfile" && p.file == "" {
			p.file = e.attr("full-path")
		}
	}
	if p.file == "" {
		return nil, errors.New("the EPUB has no readable package file")
	}
	if p.doc, err = read(p.file); err != nil {
		return nil, err
	}
	if p.all, err = elements(p.doc); err != nil {
		return nil, fmt.Errorf("the EPUB package file is damaged: %w", err)
	}
	root := p.first("package")
	if root == nil || p.first("metadata") == nil || p.first("manifest") == nil || p.first("spine") == nil {
		return nil, errors.New("the EPUB package file is incomplete")
	}
	p.old = !strings.HasPrefix(root.attr("version"), "3")
	tag := p.doc[root.start:root.open]
	if name, _, ok := strings.Cut(tag[1:], "package"); ok {
		p.prefix = name
	}
	for _, e := range p.items() {
		if strings.HasPrefix(e.attr("id"), "glossa-") {
			return nil, errors.New("this EPUB was already made by glossa. Attach the original one")
		}
	}
	return p, nil
}

func (p *opfFile) first(name string) *element {
	for _, e := range p.all {
		if e.name == name {
			return e
		}
	}
	return nil
}

func (p *opfFile) items() []*element {
	var out []*element
	for _, e := range p.all {
		if e.name == "item" && e.parent == "manifest" {
			out = append(out, e)
		}
	}
	return out
}

// item is the path of the manifest item with this id, "" when there is none.
func (p *opfFile) item(id string) string {
	for _, e := range p.items() {
		if id != "" && e.attr("id") == id {
			return importer.Resolve(p.file, e.attr("href"))
		}
	}
	return ""
}

// path is where a file next to the package file sits.
func (p *opfFile) path(name string) string { return path.Join(path.Dir(p.file), name) }

// styles are the paths of the book's style sheets.
func (p *opfFile) styles() []string {
	var out []string
	for _, e := range p.items() {
		if e.attr("media-type") == "text/css" {
			out = append(out, importer.Resolve(p.file, e.attr("href")))
		}
	}
	return out
}

// documents are the paths of the book's pages.
func (p *opfFile) documents() []string {
	var out []string
	for _, e := range p.items() {
		if t := e.attr("media-type"); t == "application/xhtml+xml" || t == "text/html" {
			out = append(out, importer.Resolve(p.file, e.attr("href")))
		}
	}
	return out
}

// relative is the link from the document at from to the file at to, both paths in the EPUB.
func relative(from, to string) string {
	a := strings.Split(path.Dir(from), "/")
	if a[0] == "." {
		a = nil
	}
	b := strings.Split(to, "/")
	for len(a) > 0 && len(b) > 1 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	return strings.Repeat("../", len(a)) + strings.Join(b, "/")
}

type navPoint struct {
	Label   string `xml:"navLabel>text"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Points []navPoint `xml:"navPoint"`
}

func navList(points []navPoint) string {
	var b strings.Builder
	b.WriteString("<ol>")
	for _, p := range points {
		label := strings.TrimSpace(p.Label)
		if label == "" {
			label = "Section"
		}
		b.WriteString(`<li><a href="` + attr(p.Content.Src) + `">` + esc(label) + `</a>`)
		if len(p.Points) > 0 {
			b.WriteString(navList(p.Points))
		}
		b.WriteString("</li>")
	}
	return b.String() + "</ol>"
}

// landmarks links the pages outside the reading order, which EPUB 3 wants to be reachable. It is
// hidden: reading apps have their own cover button.
func (p *opfFile) landmarks(from string) string {
	var links strings.Builder
	cover := "" // the page the EPUB 2 guide calls the cover
	for _, e := range p.all {
		if e.name == "reference" && e.attr("type") == "cover" {
			cover = importer.Resolve(p.file, e.attr("href"))
		}
	}
	for _, e := range p.all {
		if e.name != "itemref" || e.attr("linear") != "no" {
			continue
		}
		target := p.item(e.attr("idref"))
		if target == "" {
			continue
		}
		kind, label := "backmatter", "Notes"
		if target == cover || strings.Contains(strings.ToLower(e.attr("idref")+path.Base(target)), "cover") {
			kind, label = "cover", "Cover"
		}
		links.WriteString(`<li><a epub:type="` + kind + `" href="` + attr(relative(from, target)) + `">` + label + `</a></li>`)
	}
	if links.Len() == 0 {
		return ""
	}
	return `<nav epub:type="landmarks" hidden="hidden"><h2>Guide</h2><ol>` + links.String() + `</ol></nav>`
}

// navigation makes the EPUB 3 table of contents from the EPUB 2 one, or from the sections.
func (p *opfFile) navigation(read func(string) (string, error), sections []book.Section) (item, string, error) {
	var points []navPoint
	dir := p.file // links in the list are relative to the file they come from
	for _, e := range p.items() {
		if e.attr("media-type") != "application/x-dtbncx+xml" {
			continue
		}
		name := importer.Resolve(p.file, e.attr("href"))
		data, err := read(name)
		if err != nil {
			break
		}
		var ncx struct {
			Points []navPoint `xml:"navMap>navPoint"`
		}
		d := xml.NewDecoder(strings.NewReader(data))
		d.Strict, d.Entity = false, xml.HTMLEntity
		d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		if d.Decode(&ncx) == nil && len(ncx.Points) > 0 {
			points, dir = ncx.Points, name
		}
	}
	if points == nil {
		for _, e := range p.items() {
			if t := e.attr("media-type"); t == "application/xhtml+xml" && len(points) == 0 {
				n := navPoint{Label: "Begin reading"}
				if len(sections) > 0 {
					n.Label = sections[0].Label
				}
				n.Content.Src = e.attr("href")
				points = append(points, n)
			}
		}
	}
	// it sits beside the list it was made from, so the same links work
	name := path.Join(path.Dir(dir), "glossa-nav.xhtml")
	doc := `<?xml version="1.0" encoding="utf-8"?>` + "\n<!DOCTYPE html>\n" +
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">` +
		`<head><meta charset="utf-8"/><title>Contents</title></head><body><nav epub:type="toc"><h1>Contents</h1>` +
		navList(points) + `</nav>` + p.landmarks(name) + `</body></html>` + "\n"
	it := item{id: "glossa-nav", href: relative(p.file, name), mime: "application/xhtml+xml", properties: "nav"}
	return it, doc, nil
}

type item struct{ id, href, mime, properties string }

// change is what an annotated copy alters in the package file.
type change struct {
	title, author string
	setAuthor     bool
	coverID       string
	add           []item
	spine         []string
	aside         []string        // appended to the spine outside the reading order
	svg           map[string]bool // documents holding inline SVG, which EPUB 3 must be told
	switched      map[string]bool // and the ones holding epub:switch
	modified      time.Time
}

// rewrite returns the package file with the changes made.
func (p *opfFile) rewrite(c change) string {
	var edits []edit
	insert := func(at int, s string) { edits = append(edits, edit{at, at, s}) }
	retag := func(e *element, tag string) { edits = append(edits, edit{e.start, e.open, tag}) }
	metadata, manifest, spine, root := p.first("metadata"), p.first("manifest"), p.first("spine"), p.first("package")
	tag := func(e *element) string { return p.doc[e.start:e.open] }

	if p.old {
		retag(root, setAttr(tag(root), "version", "3.0"))
		// an Adobe extension and an element that EPUB 3 dropped
		retag(spine, pageMapRe.ReplaceAllLiteralString(tag(spine), ""))
		if tours := p.first("tours"); tours != nil {
			edits = append(edits, edit{tours.start, tours.end, ""})
		}
	}
	var meta strings.Builder // lines added to the metadata
	seen := map[string]int{}
	for n, e := range p.all {
		if e.parent != "metadata" && e.parent != "dc-metadata" {
			continue
		}
		if e.space != dcSpace && !strings.HasPrefix(tag(e), "<dc:") {
			if e.name == "meta" && e.attr("property") == "dcterms:modified" {
				edits = append(edits, edit{e.start, e.end, ""})
			}
			continue
		}
		// empty fields were fine in EPUB 2
		if p.old && strings.TrimSpace(e.text) == "" && e.name != "title" && e.name != "identifier" {
			edits = append(edits, edit{e.start, e.end, ""})
			continue
		}
		seen[e.name]++
		switch {
		case e.name == "title" && seen[e.name] == 1 && c.title != "" && strings.TrimSpace(e.text) != c.title && e.close > e.open:
			edits = append(edits, edit{e.open, e.close, esc(c.title)})
		case e.name == "creator" && seen[e.name] == 1 && c.setAuthor && e.close > e.open:
			edits = append(edits, edit{e.open, e.close, esc(c.author)})
		}
		if !p.old {
			continue
		}
		if e.name == "date" && seen[e.name] > 1 { // EPUB 3 allows one
			edits = append(edits, edit{e.start, e.end, ""})
			continue
		}
		if !opfAttrRe.MatchString(tag(e)) {
			continue
		}
		fixed := opfAttrRe.ReplaceAllString(tag(e), "")
		var refines []string
		if role := e.attr("role"); role != "" {
			refines = append(refines, `property="role" scheme="marc:relators">`+esc(role))
		}
		if as := e.attr("file-as"); as != "" {
			refines = append(refines, `property="file-as">`+esc(as))
		}
		if len(refines) > 0 {
			id := e.attr("id")
			if id == "" {
				id = fmt.Sprintf("glossa-m%d", n)
				fixed = setAttr(fixed, "id", id)
			}
			for _, r := range refines {
				meta.WriteString("<" + p.prefix + `meta refines="#` + attr(id) + `" ` + r + "</" + p.prefix + "meta>")
			}
		}
		retag(e, fixed)
	}
	if c.setAuthor && seen["creator"] == 0 && c.author != "" {
		meta.WriteString(`<dc:creator` + dcDeclared + esc(c.author) + `</dc:creator>`)
	}
	if seen["language"] == 0 {
		meta.WriteString(`<dc:language` + dcDeclared + `en</dc:language>`)
	}
	meta.WriteString("<" + p.prefix + `meta property="dcterms:modified">` + c.modified.UTC().Format("2006-01-02T15:04:05Z") + "</" + p.prefix + "meta>")

	hasCover, hasNav, replaced := false, false, false
	for _, it := range c.add {
		replaced = replaced || it.properties == "cover-image"
	}
	var cover *element
	for _, e := range p.items() {
		hasCover = hasCover || e.has("cover-image") || replaced
		hasNav = hasNav || e.has("nav")
		if c.coverID != "" && e.attr("id") == c.coverID {
			cover = e
		}
	}
	for _, e := range p.items() {
		properties := e.attr("properties")
		if e == cover && !hasCover {
			properties += " cover-image"
		}
		if replaced {
			properties = strings.ReplaceAll(properties, "cover-image", "")
		}
		name := importer.Resolve(p.file, e.attr("href"))
		if c.svg[name] && !e.has("svg") {
			properties += " svg"
		}
		if c.switched[name] && !e.has("switch") {
			properties += " switch"
		}
		fixed := tag(e)
		if properties = strings.TrimSpace(properties); properties != e.attr("properties") {
			fixed = setAttr(fixed, "properties", properties)
		}
		if p.old && e.attr("media-type") == "text/html" {
			fixed = setAttr(fixed, "media-type", "application/xhtml+xml")
		}
		if fixed != tag(e) {
			retag(e, fixed)
		}
	}
	// older reading apps look for the cover here
	named := false
	for _, e := range p.all {
		if e.name == "meta" && e.attr("name") == "cover" {
			named = true
			if replaced {
				retag(e, setAttr(tag(e), "content", c.coverID))
			}
		}
	}
	if (cover != nil || replaced) && !named {
		meta.WriteString("<" + p.prefix + `meta name="cover" content="` + attr(c.coverID) + `"/>`)
	}
	insert(metadata.close, meta.String())

	var items strings.Builder
	for _, it := range c.add {
		if it.properties == "nav" && hasNav {
			continue
		}
		items.WriteString("<" + p.prefix + `item id="` + it.id + `" href="` + attr(it.href) + `" media-type="` + it.mime + `"`)
		if it.properties != "" {
			items.WriteString(` properties="` + it.properties + `"`)
		}
		items.WriteString("/>")
	}
	insert(manifest.close, items.String())
	var refs strings.Builder
	for _, id := range c.spine {
		refs.WriteString("<" + p.prefix + `itemref idref="` + id + `"/>`)
	}
	for _, id := range c.aside {
		refs.WriteString("<" + p.prefix + `itemref idref="` + id + `" linear="no"/>`)
	}
	insert(spine.close, refs.String())
	return apply(p.doc, edits)
}

var (
	doctypeRe = regexp.MustCompile(`(?is)<!DOCTYPE[^>\[]*(\[[^\]]*\])?[^>]*>`)
	namedRe   = regexp.MustCompile(`&[A-Za-z][A-Za-z0-9]*;`)
	// markup that was harmless in EPUB 2 and is an error in EPUB 3
	metaRe    = regexp.MustCompile(`(?i)<meta\b[^>]*?(/>|>(\s*</meta>)?)`)
	styleRe   = regexp.MustCompile(`(?i)\shttp-equiv\s*=\s*["']content-(style|script)-type["']`)
	valueRe   = regexp.MustCompile(`(?i)\svalue\s*=\s*("[^"]*"|'[^']*')`)
	contentRe = regexp.MustCompile(`(?i)\scontent\s*=`)
	tagRe     = regexp.MustCompile(`<[A-Za-z][^<>]*>`)
	officeRe  = regexp.MustCompile(`\s(o|v|w|m):[\w-]+\s*=\s*("[^"]*"|'[^']*')`)
	switchRe  = regexp.MustCompile(`<(epub|ops):switch[\s>]`)
	ltrRe     = regexp.MustCompile(`(?i)([{;]\s*)direction\s*:\s*ltr\s*(!important\s*)?;?`)
	// attributes of tables and pictures that say nothing and are errors now
	tableRe = regexp.MustCompile(`(?i)<(table|img)\b[^>]*>`)
	deadRe  = regexp.MustCompile(`(?i)\s(summary\s*=\s*("[^"]*"|'[^']*')|border\s*=\s*("0"|'0'))`)
)

// modernize turns an XHTML 1.1 page into what EPUB 3 accepts. Without its old DOCTYPE the
// named characters such as &nbsp; are undefined, so they are written out.
func modernize(doc string) string {
	doc = doctypeRe.ReplaceAllLiteralString(doc, "<!DOCTYPE html>")
	doc = metaRe.ReplaceAllStringFunc(doc, func(tag string) string {
		// a meta with a value and no content, as some DRM tools left, says nothing in EPUB 3
		if styleRe.MatchString(tag) || valueRe.MatchString(tag) && !contentRe.MatchString(tag) {
			return ""
		}
		return valueRe.ReplaceAllLiteralString(tag, "")
	})
	// only inside the tag: a book about HTML writes the same words as text
	doc = tableRe.ReplaceAllStringFunc(doc, func(tag string) string { return deadRe.ReplaceAllLiteralString(tag, "") })
	// pages saved by Word: their namespaced attributes stop the EPUB 3 checker
	if strings.Contains(doc, "urn:schemas-microsoft-com") {
		doc = tagRe.ReplaceAllStringFunc(doc, func(tag string) string { return officeRe.ReplaceAllLiteralString(tag, "") })
	}
	return namedRe.ReplaceAllStringFunc(doc, func(ref string) string {
		switch ref {
		case "&amp;", "&lt;", "&gt;", "&quot;", "&apos;":
			return ref
		}
		return html.UnescapeString(ref)
	})
}
