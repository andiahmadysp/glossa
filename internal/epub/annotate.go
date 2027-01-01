package epub

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/importer"
)

// addedCSS styles only what is added. The book's own style sheets are left alone.
const addedCSS = `a.glossa-w { color: inherit; text-decoration: none; border-bottom: 1px dotted rgba(128,128,128,.9); }
a.glossa-n { color: inherit; text-decoration: none; border-bottom: 1px solid rgba(128,128,128,.3); }
a.glossa-s { color: inherit; text-decoration: none; opacity: .6; padding: 0 .35em; font-size: .85em; }
aside.glossa-note { display: none; }
aside.glossa-note p { text-indent: 0; margin: .15em 0; text-align: left; }
aside.glossa-note p.glossa-head { font-weight: 600; }
aside.glossa-note p.glossa-tr { opacity: .7; }
section.glossa-recap { margin: 2.6em 0 0; padding-top: 1.2em; border-top: 1px solid rgba(128,128,128,.35); }
section.glossa-recap.before { margin: 0 0 2.6em; padding: 0 0 1.2em; border-top: none; border-bottom: 1px solid rgba(128,128,128,.35); }
section.glossa-recap p { text-indent: 0; font-size: .93em; opacity: .88; text-align: left; margin: .4em 0; }
section.glossa-words { margin-top: 2em; }
section.glossa-words p { text-indent: 0; font-size: .9em; margin: .2em 0; text-align: left; }
p.glossa-tap { text-indent: 0; text-align: center; margin: 2em 0 0; font-size: .8em; }
p.glossa-tap a { color: inherit; opacity: .6; }
section p.glossa-label { text-align: center; font-size: .72em; letter-spacing: .25em; text-transform: uppercase; opacity: .55; margin-bottom: .9em; }
`

const maxDocument = 64 << 20

var linkClass = map[string]string{"g": "glossa-w", "n": "glossa-n", "s": "glossa-s"}

// edit replaces doc[from:to]; from == to inserts.
type edit struct {
	from, to int
	text     string
}

// apply makes the edits. Insertions at one place keep the order they were given in.
func apply(doc string, edits []edit) string {
	slices.SortStableFunc(edits, func(a, b edit) int { return a.from - b.from })
	var out strings.Builder
	at := 0
	for _, e := range edits {
		if e.from < at || e.to > len(doc) {
			continue
		}
		out.WriteString(doc[at:e.from])
		out.WriteString(e.text)
		at = e.to
	}
	out.WriteString(doc[at:])
	return out.String()
}

// align finds the blocks of the sections in the source file. Both are in reading order, and the
// source also holds what the import left out. It returns how many paragraphs were not found.
func align(sections []book.Section, source []importer.Block) ([][]*importer.Block, int) {
	// short lines such as "Yes." repeat, so they are only looked for close by
	const short, near = 40, 80
	key := func(kind, s string) string { return kind + strings.Join(strings.Fields(s), "") }
	keys := make([]string, len(source))
	for i, b := range source {
		keys[i] = key(b.T, b.X)
	}
	out := make([][]*importer.Block, len(sections))
	next, missing := 0, 0
	for i, s := range sections {
		out[i] = make([]*importer.Block, len(s.Blocks))
		for j, b := range s.Blocks {
			if b[0] != "p" && b[0] != "h" {
				continue
			}
			want, last := key(b[0], b[1]), len(source)
			if utf8.RuneCountInString(want) < short {
				last = min(last, next+near)
			}
			for k := next; k < last; k++ {
				if keys[k] == want && source[k].Loc != nil {
					out[i][j], next = &source[k], k+1
					break
				}
			}
			if out[i][j] == nil && b[0] == "p" {
				missing++
			}
		}
	}
	return out, missing
}

// Match counts how many paragraphs of the sections are found in a source file.
func Match(sections []book.Section, source []importer.Block) (found, total int) {
	for _, s := range sections {
		for _, b := range s.Blocks {
			if b[0] == "p" {
				total++
			}
		}
	}
	_, missing := align(sections, source)
	return total - missing, total
}

// holds are the tags a recap can be put in.
var holds = map[string]bool{"body": true, "div": true, "section": true, "article": true, "main": true}

// after is the first place past a block where a <section> is allowed.
func after(loc *importer.Loc) int {
	at := 0
	for _, r := range loc.Runes {
		at = max(at, r.End)
	}
	for i := len(loc.Chain) - 1; i >= 0; i-- {
		if e := loc.Chain[i]; holds[e.Tag] || e.End == 0 {
			break
		} else {
			at = e.End
		}
	}
	return at
}

// before is the last place ahead of a block where a <section> is allowed.
func before(loc *importer.Loc) int {
	at := 0
	for _, r := range loc.Runes {
		if r.Start >= 0 {
			at = r.Start
			break
		}
	}
	for i := len(loc.Chain) - 1; i >= 0 && !holds[loc.Chain[i].Tag]; i-- {
		at = loc.Chain[i].Start
	}
	return at
}

// pieces are the byte ranges that runes [from, to) of a block cover, one for each stretch of
// text between tags. A stretch inside a link is left out: links do not nest.
func pieces(doc string, loc *importer.Loc, from, to int) [][2]int {
	var out [][2]int
	linked := false
	for _, r := range loc.Runes[from:min(to, len(loc.Runes))] {
		if r.Start < 0 {
			continue
		}
		linked = linked || r.Link
		if n := len(out); n > 0 && r.Start >= out[n-1][1] && !strings.Contains(doc[out[n-1][1]:r.Start], "<") {
			out[n-1][1] = r.End
		} else if n == 0 || r.Start >= out[n-1][1] {
			out = append(out, [2]int{r.Start, r.End})
		}
	}
	if linked {
		return nil
	}
	return out
}

// markerAt is where the sentence marker after rune index at goes, or -1.
func markerAt(doc string, loc *importer.Loc, at int) int {
	for i := min(at, len(loc.Runes)) - 1; i >= 0; i-- {
		r := loc.Runes[i]
		if r.Start < 0 {
			continue
		}
		if !r.Link {
			return r.End
		}
		if end := strings.Index(doc[r.End:], "</a>"); end >= 0 {
			return r.End + end + len("</a>")
		}
		return -1
	}
	return -1
}

// page is what one document of the source file gets.
type page struct {
	edits  []edit
	asides []string
	seen   map[string]bool // popup ids already written
}

func (p *plan) annotate() ([]byte, error) {
	source, docs, err := importer.Locate(p.b.SourcePath())
	if err != nil {
		return nil, err
	}
	matched, missing := align(p.sections, source.Blocks)
	p.stats.Unplaced = missing

	keys, names := map[string]string{}, map[string]book.Name{}
	for k, id := range p.ids {
		keys[id] = k
	}
	for _, n := range p.names {
		names[p.nameIDs[n.Name]] = n
	}
	pages := map[string]*page{}
	at := func(doc string) *page {
		if pages[doc] == nil {
			pages[doc] = &page{seen: map[string]bool{}}
		}
		return pages[doc]
	}
	add := func(doc string, where int, s string) {
		pg := at(doc)
		pg.edits = append(pg.edits, edit{where, where, s})
	}
	c := originalClasses
	placed := 0

	for i, sec := range p.sections {
		m, refs, shown := p.marksFor(i)
		var first, last *importer.Block
		for _, b := range matched[i] {
			if b == nil {
				continue
			}
			if first == nil && b.T == "p" {
				first = b
			}
			last = b
		}
		if p.o.Recaps == RecapsBefore && i > 0 && first != nil {
			if prev := p.recapOf(p.sections[i-1].ID); prev != "" {
				add(first.Loc.Doc, before(first.Loc), recapBlock(c, true, prev, p.lang))
				p.stats.Recaps++
			}
		}
		for _, b := range matched[i] {
			if b == nil || b.T != "p" {
				continue
			}
			placed++
			name := b.Loc.Doc
			doc, runes := docs[name], []rune(b.X)
			for _, n := range m.find(newParagraph(b.X, nil), refs) {
				id := "glossa-" + n.href
				open := `<a class="` + linkClass[n.class] + `" epub:type="noteref" href="#` + id + `">`
				var popup string
				if n.class == "s" {
					where := markerAt(doc, b.Loc, n.start)
					if where < 0 {
						continue
					}
					add(name, where, open+"°</a>")
					j := slices.IndexFunc(refs, func(r *sentenceRef) bool { return r.id == n.href })
					popup = sentenceAside(c, id, shown[j], p.lang, p.o)
					p.stats.Sentences++
				} else {
					found := pieces(doc, b.Loc, n.start, min(n.end, len(runes)))
					if len(found) == 0 {
						continue
					}
					for _, r := range found {
						add(name, r[0], open)
						add(name, r[1], "</a>")
					}
					if n.class == "g" {
						popup = wordAside(c, id, p.byKey[keys[n.href]], p.lang, p.o)
					} else {
						popup = nameAside(c, id, names[n.href], p.lang)
						p.namesSeen[names[n.href].Name] = true
					}
				}
				if pg := at(name); !pg.seen[id] {
					pg.seen[id] = true
					pg.asides = append(pg.asides, popup)
				}
			}
		}
		used := p.used(m)
		if last == nil {
			continue
		}
		end := after(last.Loc)
		switch recap := p.recapOf(sec.ID); {
		case recap == "":
		case p.o.Recaps == RecapsAfter:
			add(last.Loc.Doc, end, recapBlock(c, false, recap, p.lang))
			p.stats.Recaps++
		case p.o.Recaps == RecapsTap:
			add(last.Loc.Doc, end, recapLink(c, "glossa-back-"+sec.ID, recapName(sec.ID)+".xhtml"))
			p.taps = append(p.taps, tapped{sec.ID, sec.Label, last.Loc.Doc, recap})
			p.stats.Recaps++
		}
		if p.o.WordList == ListSection && len(used) > 0 {
			add(last.Loc.Doc, end, wordSection(c, used, p.byKey, p.lang, p.o))
		}
	}
	if placed == 0 {
		return nil, fmt.Errorf("none of the text was found in source.epub. Attach the right file again, or build with --clean")
	}
	p.stats.Sections, p.stats.Words, p.stats.Names = len(p.sections), len(p.everUsed), len(p.namesSeen)
	return p.repack(docs, pages, source)
}

var (
	htmlTagRe = regexp.MustCompile(`<html\b[^>]*>`)
	headRe    = regexp.MustCompile(`<head\s*/>`)
)

// tapped is a recap that gets a page of its own, next to the document that links to it.
type tapped struct{ section, label, doc, recap string }

func recapName(section string) string { return "glossa-recap-" + section }

// decorate adds to an annotated document what its notes need: the epub namespace, the style
// sheet and the popups.
func decorate(doc, css string, asides []string) string {
	if tag := htmlTagRe.FindString(doc); tag != "" && !strings.Contains(tag, "xmlns:epub") {
		doc = strings.Replace(doc, tag, setAttr(tag, "xmlns:epub", "http://www.idpf.org/2007/ops"), 1)
	}
	link := `<link rel="stylesheet" type="text/css" href="` + attr(css) + `"/>`
	if i := strings.Index(doc, "</head>"); i >= 0 {
		doc = doc[:i] + link + doc[i:]
	} else {
		doc = headRe.ReplaceAllLiteralString(doc, "<head><title></title>"+link+"</head>")
	}
	if len(asides) == 0 {
		return doc
	}
	i := strings.LastIndex(doc, "</body>")
	if i < 0 {
		i = strings.LastIndex(doc, "</html>")
	}
	if i < 0 {
		i = len(doc)
	}
	return doc[:i] + strings.Join(asides, "\n") + doc[i:]
}

// repack copies the source file, writing the changed documents and the pages that are added.
func (p *plan) repack(docs map[string]string, pages map[string]*page, source importer.Book) ([]byte, error) {
	z, err := zip.OpenReader(p.b.SourcePath())
	if err != nil {
		return nil, err
	}
	defer z.Close()
	files := map[string]*zip.File{}
	for _, f := range z.File {
		files[f.Name] = f
	}
	unpacked := 0 // documents outside the reading order are bounded like the others
	read := func(name string) (string, error) {
		if doc, ok := docs[name]; ok {
			return doc, nil
		}
		f, ok := files[name]
		if !ok {
			return "", fmt.Errorf("missing %s inside the EPUB", name)
		}
		r, err := f.Open()
		if err != nil {
			return "", err
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, maxDocument+1))
		if err == nil {
			if unpacked += len(data); len(data) > maxDocument || unpacked > 4*maxDocument {
				err = fmt.Errorf("%s makes the EPUB too large to convert", name)
			}
		}
		return importer.Decode(data), err
	}
	pkg, err := openPackage(read)
	if err != nil {
		return nil, err
	}

	changed := map[string]string{}
	for name, pg := range pages {
		changed[name] = decorate(apply(docs[name], pg.edits), relative(name, pkg.path("glossa.css")), pg.asides)
	}
	extra := []file{{pkg.path("glossa.css"), addedCSS + underlines(p.o, "glossa-w", "glossa-n")}}
	added := []item{{id: "glossa-css", href: "glossa.css", mime: "text/css"}}
	var spine, aside []string // read in order, and reached only by a link
	addPage := func(id, full, title, body string) {
		doc := decorate(xhtml(title, body), href(relative(full, pkg.path("glossa.css"))), nil)
		doc = strings.Replace(doc, `<link rel="stylesheet" type="text/css" href="style.css"/>`, "", 1)
		extra = append(extra, file{full, doc})
		added = append(added, item{id: id, href: href(relative(pkg.file, full)), mime: "application/xhtml+xml"})
	}
	if listed := p.listed(); listed != nil {
		addPage("glossa-words", pkg.path("glossa-words.xhtml"), "Words", wordSection(originalClasses, listed, p.byKey, p.lang, p.o))
		spine = append(spine, "glossa-words")
	}
	addPage("glossa-about", pkg.path("glossa-about.xhtml"), "About this edition", `<section>`+p.about()+`</section>`)
	spine = append(spine, "glossa-about")
	// newest first, so turning the page from a recap only goes back in the story
	for i := len(p.taps) - 1; i >= 0; i-- {
		t := p.taps[i]
		name := recapName(t.section)
		addPage(name, path.Join(path.Dir(t.doc), name+".xhtml"), p.meta.Title+", Recap",
			recapPage(originalClasses, t.recap, p.lang, t.label, path.Base(t.doc), "glossa-back-"+t.section))
		aside = append(aside, name)
	}

	// an EPUB 2 file becomes EPUB 3, which popups need
	if pkg.old {
		nav, content, err := pkg.navigation(read, p.sections)
		if err != nil {
			return nil, err
		}
		extra = append(extra, file{pkg.path("glossa-nav.xhtml"), content})
		added = append(added, nav)
	}
	svg, switched := map[string]bool{}, map[string]bool{}
	for _, name := range pkg.documents() {
		doc, ok := changed[name]
		if !ok {
			if !pkg.old {
				continue
			}
			if doc, err = read(name); err != nil {
				continue // a manifest that names a missing file is the source's problem
			}
		}
		if pkg.old {
			doc = modernize(doc)
			changed[name] = doc
			svg[name] = strings.Contains(doc, "<svg")
			switched[name] = switchRe.MatchString(doc)
		}
	}
	if pkg.old {
		// EPUB 3 forbids the property; left to right is what it says anyway
		for _, name := range pkg.styles() {
			if css, err := read(name); err == nil && ltrRe.MatchString(css) {
				changed[name] = ltrRe.ReplaceAllString(css, "$1")
			}
		}
	}
	coverID := source.CoverID
	data, ext := p.b.Cover()
	if data == nil && source.Cover == nil {
		// a book without a picture of its own gets a drawn one, so the shelf is not blank
		if data, err = drawCover(p.meta.Title, p.meta.Author); err != nil {
			return nil, err
		}
		ext = "png"
	}
	if data != nil && !bytes.Equal(data, source.Cover) {
		// set by hand: overwrite the file so the cover page shows it too, or add one
		if data, ext, err = portable(data, ext); err != nil {
			return nil, err
		}
		if name := pkg.item(coverID); name != "" && ext == source.CoverExt {
			changed[name] = string(data)
		} else {
			coverID = "glossa-cover"
			extra = append(extra, file{pkg.path("glossa-cover." + ext), string(data)})
			added = append(added, item{id: coverID, href: "glossa-cover." + ext, mime: mimeOf(ext), properties: "cover-image"})
		}
	}
	changed[pkg.file] = pkg.rewrite(change{title: p.meta.Title, author: p.meta.Author, setAuthor: p.meta.AuthorSet,
		coverID: coverID, add: added, spine: spine, aside: aside, svg: svg, switched: switched, modified: p.o.Now})

	var buf bytes.Buffer
	out := zip.NewWriter(&buf)
	if err := writeMimetype(out); err != nil {
		return nil, err
	}
	write := func(name, body string) error {
		w, err := out.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, body)
		return err
	}
	for _, f := range z.File {
		if f.Name == "mimetype" {
			continue
		}
		if body, ok := changed[f.Name]; ok {
			err = write(f.Name, body)
		} else {
			err = out.Copy(f)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, f := range extra {
		if err := write(f.name, f.body); err != nil {
			return nil, err
		}
	}
	if err := out.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
