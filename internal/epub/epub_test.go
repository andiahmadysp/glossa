package epub

import (
	"archive/zip"
	"encoding/base64"
	"encoding/xml"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/importer"
)

func sample(t *testing.T) *book.Book {
	t.Helper()
	b := book.Open(filepath.Join(t.TempDir(), "b"))
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.Init())
	must(b.SaveMeta(book.Meta{Title: `A <"Quiet"> Book: One/Two`, Author: "J & R", Slug: "quiet", Lang: "id"}))
	must(b.SaveSections([]book.Section{
		{ID: "s001", Label: "One", Blocks: []book.Block{{"p", "Mira saw the lintel.\nShe said a drawing-room \x01 was <near>."}, {"br", ""}, {"p", "Mira left."}},
			Em: map[string][]importer.Span{"0": {{13, 19}}}},
		{ID: "s002", Label: "Two", Blocks: []book.Block{{"h", "Later"}, {"p", "Tomas met Mira by the lintel."}}},
	}, book.Report{}))
	must(b.SaveGlossary(book.Glossary{
		Words: []book.Word{{Key: "lintel", Forms: []string{"lintel"}, Pos: "n.", En: "beam over a door", Tr: "ambang", Level: 3, IPA: "/ˈlɪntəl/"},
			{Key: "drawing-room", Forms: []string{"drawing-room"}, Pos: "n.", En: "room for guests", Tr: "ruang tamu", Level: 1},
			{Key: "drawing room", Forms: []string{"drawing room"}, Pos: "n.", En: "same", Tr: "x"}},
		Sentences: []book.Sentence{{Section: "s001", Quote: "Mira saw the lintel.", Plain: "Mira looked up.", Tr: "Mira melihat."}},
	}))
	must(b.SaveNotes("## Names\n- Mira: Tokoh utama.\n- Tomas: Teman Mira.\n"))
	must(b.SaveNames([]book.Name{{Name: "Mira", Note: "Tokoh utama.", Section: "s001"}, {Name: "Tomas", Note: "Teman Mira.", Section: "s002"}}))
	must(b.SaveState(book.State{Sections: map[string]*book.SectionState{"s001": {Status: book.Done}}}))
	must(b.SaveRecap("s001", "Mira melihat ambang pintu."))
	must(b.SaveCover([]byte("img"), "jpg"))
	return b
}

// open reads a built file and checks that every document in it is well formed XML.
func open(t *testing.T, path string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if first := z.File[0]; first.Name != "mimetype" || first.Method != zip.Store || len(first.Extra) != 0 {
		t.Fatalf("mimetype entry: %+v", first.FileHeader)
	}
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
		if strings.HasSuffix(f.Name, ".xhtml") || strings.HasSuffix(f.Name, ".opf") {
			d := xml.NewDecoder(strings.NewReader(string(data)))
			for {
				if _, err := d.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s is not well formed: %v\n%s", f.Name, err, data)
				}
			}
		}
	}
	return files
}

func has(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("missing %q in:\n%s", w, s)
		}
	}
}

func lacks(t *testing.T, s string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(s, w) {
			t.Errorf("unexpected %q in:\n%s", w, s)
		}
	}
}

func TestBuild(t *testing.T) {
	b := sample(t)
	st, err := Build(b, Options{Names: true, Sentences: true, Now: time.Unix(0, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(st.Path); got != "A --Quiet-- Book- One-Two.epub" {
		t.Error("file name:", got)
	}
	if st.Sections != 2 || st.Recaps != 1 || st.Words != 2 || st.Sentences != 1 || st.Names != 2 {
		t.Fatalf("%+v", st)
	}
	files := open(t, st.Path)
	one, two := files["OEBPS/s001.xhtml"], files["OEBPS/s002.xhtml"]
	has(t, one, `<a class="g" epub:type="noteref" href="#g1"><em>lintel</em></a>`, "<br/>She said", "&lt;near&gt;",
		`<a class="g" epub:type="noteref" href="#g2">drawing-room</a>`, `href="#s-s001-1">°</a>`, `<a class="n" epub:type="noteref" href="#n1">Mira</a> saw`,
		`<p class="label">Recap</p>`, "Tokoh utama.")
	if strings.Count(one, `class="n"`) != 1 {
		t.Error("a name is marked once per section")
	}
	lacks(t, one, "Teman Mira", "\x01", "ˈlɪntəl")
	has(t, two, "<h2>Later</h2>", "Teman Mira", `href="#n2">Tomas</a>`)
	lacks(t, two, `class="recap"`)
	has(t, files["OEBPS/content.opf"], "J &amp; R", `properties="cover-image"`, "1970-01-01T00:00:00Z", "urn:uuid:")
	if files["OEBPS/cover.jpg"] != "img" {
		t.Error("cover not packed")
	}
}

func TestBuildOptions(t *testing.T) {
	b := sample(t)
	out := filepath.Join(t.TempDir(), "o.epub")
	st, err := Build(b, Options{Recaps: RecapsBefore, WordList: ListEnd, IPA: true, MinLevel: 2, Out: out})
	if err != nil {
		t.Fatal(err)
	}
	files := open(t, out)
	one, two := files["OEBPS/s001.xhtml"], files["OEBPS/s002.xhtml"]
	has(t, one, "/ˈlɪntəl/")
	lacks(t, one, `class="recap`, `class="n"`, "°", "ruang tamu") // level 1 word left out
	has(t, two, `class="recap before"`, "Previously", "Mira melihat ambang pintu.")
	has(t, files["OEBPS/words.xhtml"], "<b>lintel</b> ambang")
	if st.Names != 0 || st.Sentences != 0 {
		t.Fatalf("%+v", st)
	}

	if _, err := Build(b, Options{Known: map[string]bool{"lintel": true}, Recaps: Off, WordList: ListSection, Out: out}); err != nil {
		t.Fatal(err)
	}
	one = open(t, out)["OEBPS/s001.xhtml"]
	lacks(t, one, "beam over a door", `class="recap`)
	has(t, one, `<section class="words">`, "ruang tamu")
}

func TestReadingChoices(t *testing.T) {
	b := sample(t)
	out := filepath.Join(t.TempDir(), "o.epub")
	build := func(o Options) (Stats, map[string]string) {
		o.Out = out
		st, err := Build(b, o)
		if err != nil {
			t.Fatal(err)
		}
		return st, open(t, out)
	}

	st, files := build(Options{NoWords: true, Names: true, WordList: ListEnd})
	lacks(t, files["OEBPS/s001.xhtml"], `class="g"`, "beam over a door")
	has(t, files["OEBPS/s001.xhtml"], `class="n"`)
	lacks(t, files["OEBPS/about.xhtml"], "underlined word")
	if st.Words != 0 || files["OEBPS/words.xhtml"] != "" {
		t.Errorf("words are off: %+v", st)
	}

	_, files = build(Options{Sentences: true, Meanings: MeaningsEnglish})
	has(t, files["OEBPS/s001.xhtml"], "beam over a door", "Mira looked up.")
	lacks(t, files["OEBPS/s001.xhtml"], "<p class=\"x\"", "Mira melihat.</p></aside>")

	_, files = build(Options{Sentences: true, Meanings: MeaningsTranslation, WordList: ListEnd})
	has(t, files["OEBPS/s001.xhtml"], "ambang", "Mira melihat.", "In Indonesian")
	lacks(t, files["OEBPS/s001.xhtml"], "beam over a door", "Mira looked up.")
	has(t, files["OEBPS/words.xhtml"], "<b>lintel</b> ambang")

	_, files = build(Options{Names: true})
	lacks(t, files["OEBPS/style.css"], "border-bottom: none")
	_, files = build(Options{Names: true, Underline: UnderlineNone})
	has(t, files["OEBPS/style.css"], "a.g, a.n { border-bottom: none; }")
	has(t, files["OEBPS/s001.xhtml"], `class="g"`, `class="n"`)
	has(t, files["OEBPS/about.xhtml"], "Nothing is underlined")
	_, files = build(Options{Underline: UnderlineFaint})
	has(t, files["OEBPS/style.css"], "a.g { border-bottom-color:")

	// behind a link, on an ordinary page: a popup that long cannot be scrolled everywhere
	st, files = build(Options{Recaps: RecapsTap})
	one, page := files["OEBPS/s001.xhtml"], files["OEBPS/recap-s001.xhtml"]
	has(t, one, `<p class="tap" id="back-s001"><a href="recap-s001.xhtml">Recap ›</a></p>`)
	lacks(t, one, `class="recap`, "Mira melihat ambang pintu.")
	has(t, page, "Mira melihat ambang pintu.", `<a href="s001.xhtml#back-s001">‹ Back to One</a>`)
	lacks(t, page, "noteref", "footnote")
	has(t, files["OEBPS/content.opf"], `<itemref idref="about"/><itemref idref="recap-s001" linear="no"/></spine>`, `href="recap-s001.xhtml"`)
	lacks(t, files["OEBPS/s002.xhtml"], "recap-s002") // no recap yet, so nothing to open
	has(t, files["OEBPS/about.xhtml"], "Recap")
	if st.Recaps != 1 || files["OEBPS/recap-s002.xhtml"] != "" {
		t.Errorf("%+v", st)
	}
}

// A package file may name its namespaces as it likes; what is added must still be valid.
func TestRewriteWithOtherPrefixes(t *testing.T) {
	const opf = `<?xml version="1.0"?><o:package xmlns:o="http://www.idpf.org/2007/opf" version="2.0">` +
		`<o:metadata xmlns:d="http://purl.org/dc/elements/1.1/"><d:title>Old</d:title></o:metadata>` +
		`<o:manifest><o:item id="a" href="a.xhtml" media-type="application/xhtml+xml"/></o:manifest><o:spine><o:itemref idref="a"/></o:spine></o:package>`
	files := map[string]string{"META-INF/container.xml": `<container><rootfiles><rootfile full-path="b.opf"/></rootfiles></container>`, "b.opf": opf}
	pkg, err := openPackage(func(name string) (string, error) { return files[name], nil })
	if err != nil {
		t.Fatal(err)
	}
	got := pkg.rewrite(change{title: "New", author: "A", setAuthor: true, spine: []string{"x"},
		add: []item{{id: "x", href: "x.xhtml", mime: "application/xhtml+xml"}}})
	d := xml.NewDecoder(strings.NewReader(got))
	dc := map[string]int{}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err, got)
		}
		if e, ok := tok.(xml.StartElement); ok {
			if e.Name.Space == "d" || e.Name.Space == "dc" {
				t.Fatalf("undeclared prefix %s on %s:\n%s", e.Name.Space, e.Name.Local, got)
			}
			if e.Name.Space == "http://purl.org/dc/elements/1.1/" {
				dc[e.Name.Local]++
			}
		}
	}
	if dc["title"] != 1 || dc["creator"] != 1 || dc["language"] != 1 || !strings.Contains(got, ">New</d:title>") ||
		!strings.Contains(got, `<o:item id="x"`) || !strings.Contains(got, `<o:itemref idref="x"/>`) {
		t.Errorf("%v\n%s", dc, got)
	}
}

func TestAboutWithoutRecaps(t *testing.T) {
	b := sample(t)
	for _, id := range []string{"s001", "s002"} {
		_ = os.Remove(b.RecapPath(id))
	}
	out := filepath.Join(t.TempDir(), "o.epub")
	for _, mode := range []string{RecapsAfter, RecapsBefore, RecapsTap} {
		if _, err := Build(b, Options{Recaps: mode, NoWords: true, Out: out}); err != nil {
			t.Fatal(err)
		}
		about := open(t, out)["OEBPS/about.xhtml"]
		lacks(t, about, "ecap", "Each section", "<p></p>")
	}
}

func TestCleanHeadings(t *testing.T) {
	b := book.Open(filepath.Join(t.TempDir(), "b"))
	para := func(s string) book.Block { return book.Block{"p", s} }
	for _, err := range []error{
		b.Init(),
		b.SaveMeta(book.Meta{Title: "T", Slug: "t", Lang: "id"}),
		b.SaveSections([]book.Section{
			{ID: "s001", Label: "ONE (1/2)", Kind: "split", Blocks: []book.Block{para("ONE"), para("It rained.")}},
			{ID: "s002", Label: "ONE (2/2)", Kind: "split", Blocks: []book.Block{para("It stopped.")}},
			{ID: "s003", Label: "Part 3", Kind: "chunk", Blocks: []book.Block{para("WITH THE SAMANAS"), para("“NO”"), para("HE LEFT."), para("He walked.")}},
			{ID: "s004", Label: "Two", Kind: "chapter", Blocks: []book.Block{para("Morning came.")}},
		}, book.Report{}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "o.epub")
	if _, err := Build(b, Options{Layout: LayoutClean, Recaps: Off, Out: out}); err != nil {
		t.Fatal(err)
	}
	files := open(t, out)
	first := files["OEBPS/s001.xhtml"]
	has(t, first, "<h1>ONE</h1>")
	lacks(t, first, "<p>ONE</p>", "<h2>ONE</h2>", "(1/2)</h1>")
	lacks(t, files["OEBPS/s002.xhtml"], "<h1>")
	lacks(t, files["OEBPS/s003.xhtml"], "<h1>")
	has(t, files["OEBPS/s003.xhtml"], "<h2>WITH THE SAMANAS</h2>", "<p>“NO”</p>", "<p>HE LEFT.</p>")
	has(t, files["OEBPS/s004.xhtml"], "<h1>Two</h1>")
	nav := files["OEBPS/nav.xhtml"]
	has(t, nav, `<a href="s001.xhtml">ONE</a>`, `<a href="s003.xhtml">Part 3</a>`, `<a href="s004.xhtml">Two</a>`)
	lacks(t, nav, `href="s002.xhtml"`)
}

func TestWebPCoverBecomesJPEG(t *testing.T) {
	const webp = "UklGRjoAAABXRUJQVlA4IC4AAACwAQCdASoEAAYAAUAmJaACdLoABDAAAP7x3I/4DdfFtMv/vYL/3YL/3YL/WwAA"
	data, err := base64.StdEncoding.DecodeString(webp)
	if err != nil {
		t.Fatal(err)
	}
	b := sample(t)
	if err := b.SaveCover(data, "webp"); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "o.epub")
	if _, err := Build(b, Options{Layout: LayoutClean, Out: out}); err != nil {
		t.Fatal(err)
	}
	files := open(t, out)
	if _, err := jpeg.Decode(strings.NewReader(files["OEBPS/cover.jpg"])); err != nil {
		t.Fatal(err)
	}
	has(t, files["OEBPS/content.opf"], `href="cover.jpg" media-type="image/jpeg" properties="cover-image"`)
}
