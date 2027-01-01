package app

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/testbook"
)

func unzip(t *testing.T, path string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(data)
	}
	return files
}

// annotated imports a published book and gives it one word and one recap.
func annotated(t *testing.T, a App, path string) *book.Book {
	t.Helper()
	d, err := a.Prepare(AddOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := a.Save(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SaveGlossary(book.Glossary{Words: []book.Word{{Key: "lintel", Forms: []string{"lintel"}, Pos: "n.", En: "beam over a door", Tr: "ambang"}}}); err != nil {
		t.Fatal(err)
	}
	st, _ := b.State()
	st.Entry("s001").Status = book.Done
	if err := b.SaveState(st); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveRecap("s001", "Mira melihat ambang pintu."); err != nil {
		t.Fatal(err)
	}
	return b
}

// The built book must still be the reader's book: cover, pictures, styles and metadata.
func TestBuildKeepsCoverPicturesAndMetadata(t *testing.T) {
	a := testApp(t)
	source := testbook.Published(t)
	b := annotated(t, a, source)
	st, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	before, after := unzip(t, source), unzip(t, st.Path)
	for _, name := range []string{"OPS/Images/front.jpg", "OPS/Images/figure.png"} {
		if after[name] != before[name] {
			t.Errorf("%s was lost or changed", name)
		}
	}
	// the one change to a style sheet: a declaration EPUB 3 forbids and that says nothing
	if want := strings.Replace(before["OPS/Styles/book.css"], "direction: ltr;", "", 1); after["OPS/Styles/book.css"] != want {
		t.Errorf("style sheet changed: %q", after["OPS/Styles/book.css"])
	}
	opf := after["OPS/book.opf"]
	for _, want := range []string{"Small Press", "Doors &amp; beams.", "Architecture", "2001-02-03", "9780000000002", "Ada Wall", "calibre:series",
		`href="Images/front.jpg" media-type="image/jpeg" properties="cover-image"`, `version="3.0"`} {
		if !strings.Contains(opf, want) {
			t.Errorf("package file lost %q:\n%s", want, opf)
		}
	}
	ch := after["OPS/Text/ch1.xhtml"]
	for _, want := range []string{`src="../Images/figure.png"`, `../Styles/book.css`, "Mira melihat ambang pintu.", `epub:type="noteref"`} {
		if !strings.Contains(ch, want) {
			t.Errorf("chapter lost %q:\n%s", want, ch)
		}
	}
}

var additions = []*regexp.Regexp{
	regexp.MustCompile(`(?s)<aside epub:type="footnote"[^>]*class="glossa-note">.*?</aside>\n?`),
	regexp.MustCompile(`(?s)<section class="glossa-[^"]*"[^>]*>.*?</section>`),
	regexp.MustCompile(`<a class="glossa-s"[^>]*>°</a>`),
	regexp.MustCompile(`<link rel="stylesheet" type="text/css" href="[^"]*glossa\.css"/>`),
}

// strip takes the additions out of an annotated document.
func strip(doc string) string {
	// word links close with a plain </a>, so find each one by its opening tag
	open := regexp.MustCompile(`<a class="glossa-[wn]"[^>]*>`)
	for {
		at := open.FindStringIndex(doc)
		if at == nil {
			break
		}
		end := at[1] + strings.Index(doc[at[1]:], "</a>")
		doc = doc[:at[0]] + doc[at[1]:end] + doc[end+len("</a>"):]
	}
	for _, re := range additions {
		doc = re.ReplaceAllString(doc, "")
	}
	return strings.Replace(doc, ` xmlns:epub="http://www.idpf.org/2007/ops"`, "", 1)
}

// wellFormed parses a document and reports a link inside a link, which XHTML forbids.
func wellFormed(t *testing.T, name, doc string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(doc))
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("%s is not well formed: %v\n%s", name, err, doc)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if e.Name.Local == "a" {
				if depth++; depth > 1 {
					t.Fatalf("%s has a link inside a link:\n%s", name, doc)
				}
			}
		case xml.EndElement:
			if e.Name.Local == "a" {
				depth--
			}
		}
	}
}

// awkward is an EPUB 3 with markup that has broken annotators before.
func awkward(t *testing.T) (string, map[string]string) {
	t.Helper()
	page := func(body string) string {
		return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\r\n<!DOCTYPE html>\r\n" +
			`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>t</title></head><body>` + body + "</body></html>\r\n"
	}
	docs := map[string]string{
		"OPS/one.xhtml": page("\r\n<div class=\"book\">\r\n<h1>Chapter 1</h1>\r\n" +
			`<p><span class="drop">T</span>he lintel &amp; frame by the <a href="#n">old lintel door</a> held. ` + testbook.Words(100) + "</p>\r\n" +
			`<blockquote><p>A quoted lintel. ` + testbook.Words(40) + `</p></blockquote>` +
			`<ul><li>The last lintel of part one. ` + testbook.Words(40) + "</li></ul>\r\n" +
			`<h1>Chapter 2</h1><p>Second begins&#8212;in a drawing<em>-</em>room.<br/>Another lintel` + "\r\n" + `line. ` + testbook.Words(150) + `</p>` +
			`Loose lintel text in the division. ` + testbook.Words(40) + "\r\n</div>"),
		"OPS/two.xhtml": page(`<h1>Chapter 3</h1><p>The end of the lintel. ` + testbook.Words(200) + `</p>`),
	}
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="u">` +
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="u">x</dc:identifier><dc:title>Awkward</dc:title><dc:language>en</dc:language></metadata>` +
		`<manifest><item id="a" href="one.xhtml" media-type="application/xhtml+xml"/><item id="b" href="two.xhtml" media-type="application/xhtml+xml"/></manifest>` +
		`<spine><itemref idref="a"/><itemref idref="b"/></spine></package>`
	path := testbook.Zip(t, [2]string{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
		`<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		[2]string{"OPS/book.opf", opf}, [2]string{"OPS/one.xhtml", docs["OPS/one.xhtml"]}, [2]string{"OPS/two.xhtml", docs["OPS/two.xhtml"]})
	return path, docs
}

// Annotating must only add: taking the additions out gives back the file, byte for byte.
func TestAnnotatingOnlyAdds(t *testing.T) {
	a := testApp(t)
	path, docs := awkward(t)
	b := annotated(t, a, path)
	g, _ := b.Glossary()
	g.Words = append(g.Words, book.Word{Key: "drawing-room", Forms: []string{"drawing-room"}, Pos: "n.", En: "a room", Tr: "ruang"},
		book.Word{Key: "quoted", Forms: []string{"quoted"}, Pos: "adj.", En: "cited", Tr: "dikutip"})
	g.Sentences = []book.Sentence{{Section: "s001", Quote: "A quoted lintel.", Plain: "A beam someone mentioned."}}
	if err := b.SaveGlossary(g); err != nil {
		t.Fatal(err)
	}
	st, _ := b.State()
	st.Entry("s002").Status = book.Done
	_ = b.SaveState(st)
	_ = b.SaveRecap("s002", "Rekap dua.")
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	if built.Sections != 3 || built.Recaps != 2 || built.Sentences != 1 || built.Unplaced != 0 {
		t.Fatalf("%+v", built)
	}
	files := unzip(t, built.Path)
	for name, original := range docs {
		wellFormed(t, name, files[name])
		if got := strip(files[name]); got != original {
			t.Errorf("%s changed beyond the additions:\n%q\nwant\n%q", name, got, original)
		}
	}
	one := files["OPS/one.xhtml"]
	// the recap of the first chapter follows its list, not inside it, and precedes chapter 2
	list, recap, next := strings.Index(one, "</ul>"), strings.Index(one, "Mira melihat"), strings.Index(one, "<h1>Chapter 2")
	if !(list < recap && recap < next) {
		t.Errorf("first recap at %d, list ends %d, next chapter %d", recap, list, next)
	}
	// text that sits straight in the div is followed by its recap inside that div
	if i, j := strings.Index(one, "Loose "), strings.Index(one, "Rekap dua."); !(i < j && j < strings.LastIndex(one, "</div>")) {
		t.Errorf("second recap misplaced:\n%s", one)
	}
	// a word split by a tag is linked on both sides, with one popup
	if n := strings.Count(one, `href="#glossa-g2"`); n != 3 {
		t.Errorf("drawing-room has %d links", n)
	}
	if n := strings.Count(one, `id="glossa-g2"`); n != 1 {
		t.Errorf("drawing-room has %d popups", n)
	}
}

func TestRepeatsAndCleanLayout(t *testing.T) {
	a := testApp(t)
	path, _ := awkward(t)
	b := annotated(t, a, path)
	count := func(repeats string) int {
		a.Config.Repeats = repeats
		built, err := a.Build(b, "")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(unzip(t, built.Path)["OPS/one.xhtml"], `href="#glossa-g1"`)
	}
	if all, first := count("all"), count("first"); all <= first || first != 2 {
		t.Errorf("all %d, first %d (two sections share the document)", all, first)
	}
	a.Config.Layout = "clean"
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, built.Path)
	if built.Layout != "clean" || files["OEBPS/s001.xhtml"] == "" || !strings.HasPrefix(files["OEBPS/cover.png"], "\x89PNG") ||
		!strings.Contains(files["OEBPS/content.opf"], `properties="cover-image"`) {
		t.Errorf("clean build without a drawn cover: %v", built)
	}
}

// The reading choices also apply when the notes go into a copy of the original.
func TestReadingChoicesInTheOriginal(t *testing.T) {
	a := testApp(t)
	path, _ := awkward(t)
	b := annotated(t, a, path)
	st, _ := b.State()
	st.Entry("s002").Status = book.Done
	if err := b.SaveState(st); err != nil {
		t.Fatal(err)
	}
	if err := b.SaveRecap("s002", "Rekap dua."); err != nil {
		t.Fatal(err)
	}
	a.Config.Recaps, a.Config.Underline = "tap", "none"
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, built.Path)
	one, page := files["OPS/one.xhtml"], files["OPS/glossa-recap-s001.xhtml"]
	wellFormed(t, "one", one)
	wellFormed(t, "recap", page)
	for _, want := range []string{`<a href="glossa-recap-s001.xhtml">Recap ›</a>`, `id="glossa-back-s001"`} {
		if strings.Count(one, want) != 1 {
			t.Errorf("want one %q:\n%s", want, one)
		}
	}
	for _, want := range []string{"Mira melihat", `href="one.xhtml#glossa-back-s001"`, `href="glossa.css"`} {
		if !strings.Contains(page, want) {
			t.Errorf("recap page lacks %q:\n%s", want, page)
		}
	}
	// outside the reading order and newest first, so turning the page never gives away later events
	if want := `<itemref idref="glossa-recap-s002" linear="no"/><itemref idref="glossa-recap-s001" linear="no"/>`; !strings.Contains(files["OPS/book.opf"], want) {
		t.Errorf("reading order:\n%s", files["OPS/book.opf"])
	}
	if built.Recaps != 2 || strings.Contains(one, `<section class="glossa-recap`) || strings.Contains(one, "Mira melihat") {
		t.Errorf("the recap must only open on tap: %+v", built)
	}
	if !strings.Contains(files["OPS/glossa.css"], "a.glossa-w, a.glossa-n { border-bottom: none; }") {
		t.Error("underlines not hidden")
	}

	a.Config.Words = "off"
	built, err = a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	if built.Words != 0 || strings.Contains(unzip(t, built.Path)["OPS/one.xhtml"], `class="glossa-w"`) {
		t.Errorf("words are off: %+v", built)
	}
	if _, n, err := a.Anki(b, ""); err != nil || n != 1 {
		t.Error("cards must not depend on underlines:", n, err)
	}
}

// An EPUB 2 file becomes EPUB 3 without losing what its metadata said.
func TestUpgradeFromEPUB2(t *testing.T) {
	a := testApp(t)
	b := annotated(t, a, testbook.Published(t))
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, built.Path)
	opf, ch, nav := files["OPS/book.opf"], files["OPS/Text/ch1.xhtml"], files["OPS/glossa-nav.xhtml"]
	for _, want := range []string{`property="role" scheme="marc:relators">aut`, `property="file-as">Wall, Ada`, `dcterms:modified`,
		`href="glossa-nav.xhtml" media-type="application/xhtml+xml" properties="nav"`, `<meta name="cover" content="front"/>`} {
		if !strings.Contains(opf, want) {
			t.Errorf("package file misses %q:\n%s", want, opf)
		}
	}
	if strings.Contains(opf, "opf:role") || strings.Contains(opf, "opf:event") {
		t.Errorf("EPUB 2 attributes left:\n%s", opf)
	}
	if !strings.Contains(ch, "<!DOCTYPE html>") || strings.Contains(ch, "&nbsp;") || !strings.Contains(ch, "Mira\u00a0saw") {
		t.Errorf("chapter not upgraded:\n%s", ch)
	}
	if !strings.Contains(nav, `href="Text/ch2.xhtml">Chapter 2`) {
		t.Errorf("table of contents:\n%s", nav)
	}
	// a page outside the reading order has to be reachable by a link
	if !strings.Contains(nav, `<a epub:type="cover" href="Text/wrap.xhtml">`) {
		t.Errorf("no landmark to the cover page:\n%s", nav)
	}
	for _, left := range []string{"<dc:rights", "<dc:source", "page-map"} {
		if strings.Contains(opf, left) {
			t.Errorf("%q is not allowed in EPUB 3:\n%s", left, opf)
		}
	}
	if css := files["OPS/Styles/book.css"]; strings.Contains(css, "ltr") || !strings.Contains(css, "direction: rtl") ||
		!strings.Contains(css, "text-indent: 2em") {
		t.Errorf("style sheet: %q", css)
	}
	if !strings.Contains(opf, `id="wrap" href="Text/wrap.xhtml" media-type="application/xhtml+xml" properties="switch"`) {
		t.Errorf("switch not declared:\n%s", opf)
	}
	if strings.Contains(ch, "value=") {
		t.Errorf("meta value left:\n%s", ch)
	}
	for name, doc := range files {
		if strings.HasSuffix(name, ".xhtml") || strings.HasSuffix(name, ".opf") {
			wellFormed(t, name, doc)
		}
	}
}

func TestAttachAndCover(t *testing.T) {
	a := testApp(t)
	source := testbook.Published(t)
	b := annotated(t, a, source)
	// a book added by an older version: no copy of the source, no cover
	for _, name := range []string{"source.epub", "cover.jpg"} {
		if err := os.Remove(filepath.Join(b.Root, name)); err != nil {
			t.Fatal(err)
		}
	}
	meta, _ := b.Meta()
	if !NeedsSource(b, meta) {
		t.Fatal("does not ask for the source")
	}
	if _, err := a.Attach(b, testbook.EPUB(t, "Other", "X", nil, testbook.Chapter(1, 300))); err == nil || !strings.Contains(err.Error(), "same text") {
		t.Fatalf("attached another book: %v", err)
	}
	found, err := a.Attach(b, source)
	if err != nil || found.Found != found.Total || !found.Cover {
		t.Fatal(found, err)
	}

	picture := testbook.File(t, "mine.jpg", "\xff\xd8\xff\xe0 mine")
	if err := a.SetCover(b, testbook.File(t, "not.jpg", "<html>")); err == nil {
		t.Fatal("took a page as a picture")
	}
	if err := a.SetCover(b, picture); err != nil {
		t.Fatal(err)
	}
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := unzip(t, built.Path)["OPS/Images/front.jpg"]; got != "\xff\xd8\xff\xe0 mine" {
		t.Errorf("cover not replaced: %q", got)
	}

	// importing or attaching the file again must not undo the choice
	for name, again := range map[string]func() error{
		"add": func() error {
			d, err := a.Prepare(AddOptions{Path: source})
			if err == nil {
				_, _, err = a.Save(d)
			}
			return err
		},
		"attach": func() error { _, err := a.Attach(b, source); return err },
	} {
		if err := again(); err != nil {
			t.Fatal(name, err)
		}
		if data, _ := b.Cover(); string(data) != "\xff\xd8\xff\xe0 mine" {
			t.Errorf("%s replaced the chosen cover with %q", name, data)
		}
	}

	// another format gets its own entry, and the property moves to it
	if err := a.SetCover(b, testbook.File(t, "mine.png", "\x89PNG\r\n\x1a\n mine")); err != nil {
		t.Fatal(err)
	}
	if built, err = a.Build(b, ""); err != nil {
		t.Fatal(err)
	}
	opf := unzip(t, built.Path)["OPS/book.opf"]
	if strings.Count(opf, "cover-image") != 1 || !strings.Contains(opf, `href="glossa-cover.png" media-type="image/png" properties="cover-image"`) ||
		!strings.Contains(opf, `<meta name="cover" content="glossa-cover"/>`) {
		t.Errorf("new cover not declared:\n%s", opf)
	}
}

func TestBookWithoutPicturesGetsADrawnCover(t *testing.T) {
	a := testApp(t)
	b := annotated(t, a, testbook.EPUB(t, "Plain", "Ada Wall", nil, testbook.Chapter(1, 300), testbook.Chapter(2, 300), testbook.Chapter(3, 300)))
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, built.Path)
	if !strings.HasPrefix(files["OPS/glossa-cover.png"], "\x89PNG") || !strings.Contains(files["OPS/book.opf"], `properties="cover-image"`) {
		t.Errorf("no cover:\n%s", files["OPS/book.opf"])
	}
}

// Real books have spaces in file and folder names; the links to and from a recap page must survive.
func TestRecapPageBesideASpacedName(t *testing.T) {
	a := testApp(t)
	page := `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>t</title></head><body>` +
		`<h1>Chapter 1</h1><p>The old lintel held. ` + testbook.Words(200) + `</p></body></html>`
	path := testbook.Zip(t, [2]string{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
		`<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		[2]string{"OPS/book.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="u">` +
			`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="u">x</dc:identifier><dc:title>Spaced</dc:title><dc:language>en</dc:language></metadata>` +
			`<manifest><item id="a" href="Main%20Text/ch%20one.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="a"/></spine></package>`},
		[2]string{"OPS/Main Text/ch one.xhtml", page})
	b := annotated(t, a, path)
	a.Config.Recaps = "tap"
	built, err := a.Build(b, "")
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, built.Path)
	for name, want := range map[string]string{
		"OPS/Main Text/ch one.xhtml":            `<a href="glossa-recap-s001.xhtml">`,
		"OPS/Main Text/glossa-recap-s001.xhtml": `href="ch%20one.xhtml#glossa-back-s001"`,
		"OPS/book.opf":                          `href="Main%20Text/glossa-recap-s001.xhtml"`,
	} {
		if !strings.Contains(files[name], want) {
			t.Errorf("%s lacks %q:\n%s", name, want, files[name])
		}
	}
}
