package importer

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/andiahmadysp/glossa/internal/testbook"
)

func texts(blocks []Block) []string {
	var out []string
	for _, b := range blocks {
		out = append(out, b.T+":"+b.X)
	}
	return out
}

func TestHTMLBlocks(t *testing.T) {
	got := htmlToBlocks(`<html><head><title/><style/><script/></head><body>
		<h2 class="x">One</h2>
		<p>It was <em>very</em> <i>dark</i>, <cite>they</cite> said.</p>
		<p>Roses are red,<br/>violets are blue.</p>
		<p>Seen once<sup><a href="#n1">1</a></sup> and again<a epub:type="noteref" href="#n2">[2]</a>; the 2<sup>nd</sup> time.</p>
		<hr/><div class="chapter-title">Two</div><p>* * *</p><nav><p>skip me</p></nav><p>A &amp; B</p></body></html>`, false)
	want := []string{"h:One", "p:It was very dark, they said.", "p:Roses are red,\nviolets are blue.",
		"p:Seen once and again; the 2nd time.", "br:", "h:Two", "br:", "p:A & B"}
	if !reflect.DeepEqual(texts(got), want) {
		t.Fatalf("blocks:\n%q\nwant:\n%q", texts(got), want)
	}
	x := []rune(got[1].X)
	var italic []string
	for _, s := range got[1].Em {
		italic = append(italic, string(x[s[0]:s[1]]))
	}
	if !reflect.DeepEqual(italic, []string{"very dark", "they"}) && !reflect.DeepEqual(italic, []string{"very", "dark", "they"}) {
		t.Fatalf("italic ranges: %q", italic)
	}
}

func TestBoilerplateIsLeftOut(t *testing.T) {
	got := htmlToBlocks(`<body><section class="pg-boilerplate pgheader" id="pg-header"><div><p>The Project Gutenberg eBook</p></div></section>
		<p>Story.</p><section class="pg-boilerplate pgfooter" id="pg-footer"><p>License</p></section></body>`, false)
	if !reflect.DeepEqual(texts(got), []string{"p:Story."}) {
		t.Fatalf("%q", texts(got))
	}
}

func TestEPUB(t *testing.T) {
	path := testbook.EPUB(t, "A Title", "An Author", []byte("jpeg"),
		testbook.Doc{Name: "cover.xhtml", Body: "<p>cover</p>"},
		testbook.Chapter(1, 100),
		testbook.Doc{Name: "n.xhtml", Body: "<p>note</p>", NonLinear: true},
		testbook.Chapter(2, 100))
	b, err := Load(path, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "A Title" || b.Author != "An Author" || string(b.Cover) != "jpeg" || b.CoverExt != "jpg" {
		t.Fatalf("%q %q %q %q", b.Title, b.Author, b.Cover, b.CoverExt)
	}
	if len(b.Blocks) != 6 || len(b.Skipped) != 2 {
		t.Fatalf("blocks %d skipped %v", len(b.Blocks), b.Skipped)
	}
	kept, err := Load(path, Overrides{KeepFiles: []string{"cover"}, SkipFiles: []string{"ch2"}})
	if err != nil || len(kept.Blocks) != 4 {
		t.Fatalf("overrides: %d blocks, %v", len(kept.Blocks), err)
	}
}

func TestEPUBErrors(t *testing.T) {
	if _, err := Load(testbook.File(t, "x.epub", "not a zip"), Overrides{}); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := Load(testbook.File(t, "x.pdf", "x"), Overrides{}); err == nil || !strings.Contains(err.Error(), ".epub or .txt") {
		t.Fatal(err)
	}
}

func TestTXTUnwrapAndGutenberg(t *testing.T) {
	src := "junk\n*** START OF THE PROJECT GUTENBERG EBOOK X ***\n\nA hard wrapped para-\ngraph that _goes_ on\nfor three lines.\n\n" +
		"snake_case_name stays.\n\n*  *  *\n\nLast one.\n*** END OF THE PROJECT GUTENBERG EBOOK X ***\nlicense\n"
	b, err := Load(testbook.File(t, "My Book (Jane Roe) (z-lib.org).txt", src), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"p:A hard wrapped paragraph that goes on for three lines.", "p:snake_case_name stays.", "br:", "p:Last one."}
	if !reflect.DeepEqual(texts(b.Blocks), want) {
		t.Fatalf("%q", texts(b.Blocks))
	}
	if b.Title != "My Book" || b.Author != "Jane Roe" || len(b.Blocks[0].Em) != 1 {
		t.Fatalf("%q %q %v", b.Title, b.Author, b.Blocks[0].Em)
	}
}

func TestAdjacentItalicsInText(t *testing.T) {
	b, err := LoadTXT(testbook.File(t, "b.txt", "He said _no_ _never_ _again_ to them.\n"))
	if err != nil {
		t.Fatal(err)
	}
	p := b.Blocks[0]
	if p.X != "He said no never again to them." {
		t.Fatalf("%q", p.X)
	}
	runes := []rune(p.X)
	var got []string
	for _, s := range p.Em {
		got = append(got, string(runes[s[0]:s[1]]))
	}
	if strings.Join(got, "|") != "no|never|again" && strings.Join(got, "|") != "no never again" {
		t.Fatalf("%q", got)
	}
}

func TestGutenbergHeader(t *testing.T) {
	path := testbook.File(t, "pg84.txt", "The Project Gutenberg eBook of Frankenstein\n\n"+
		"Title: Frankenstein; or, The Modern Prometheus\n\nAuthor: Mary Wollstonecraft Shelley\n\n"+
		"*** START OF THE PROJECT GUTENBERG EBOOK FRANKENSTEIN ***\n\nTitle: not this one\n\nYou will rejoice.\n\n"+
		"*** END OF THE PROJECT GUTENBERG EBOOK FRANKENSTEIN ***\n")
	b, err := LoadTXT(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Frankenstein; or, The Modern Prometheus" || b.Author != "Mary Wollstonecraft Shelley" {
		t.Fatalf("%q by %q", b.Title, b.Author)
	}
}

func TestOldEncodings(t *testing.T) {
	const line = "Le café “déjà vu” — naïve."
	cp1252 := "Le caf\xe9 \x93d\xe9j\xe0 vu\x94 \x97 na\xefve.\n"
	utf16le := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(line + "\n")) {
		utf16le = append(utf16le, byte(u), byte(u>>8))
	}
	for name, content := range map[string]string{"cp1252": cp1252, "utf16": string(utf16le), "utf8": line + "\n"} {
		b, err := LoadTXT(testbook.File(t, name+".txt", content))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(texts(b.Blocks), []string{"p:" + line}) {
			t.Errorf("%s: %q", name, texts(b.Blocks))
		}
	}
	// one broken byte in a UTF-8 file must not turn the rest of it into mojibake
	b, err := LoadTXT(testbook.File(t, "broken.txt", "Café déjà \xff vu.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(texts(b.Blocks), []string{"p:Café déjà \ufffd vu."}) {
		t.Errorf("broken: %q", texts(b.Blocks))
	}
	got := Decode([]byte("<?xml version=\"1.0\" encoding=\"windows-1252\"?><p>caf\xe9</p>"))
	if got != `<?xml version="1.0" encoding="UTF-8"?><p>café</p>` {
		t.Errorf("xml: %q", got)
	}
}

func TestWordsBehindNoteLinksAreKept(t *testing.T) {
	got := htmlToBlocks(`<body><p>I will <a epub:type="noteref" href="#g1">brag</a> as <a epub:type="noteref" href="#g2"><em>lustily</em></a>.`+
		`<a epub:type="noteref" href="#s1">°</a> Then<a epub:type="noteref" href="#n1">iv</a> he<a epub:type="noteref" href="#n2">[a]</a> left<a epub:type="noteref" href="#n3">12</a>.</p></body>`, false)
	if !reflect.DeepEqual(texts(got), []string{"p:I will brag as lustily. Then he left."}) {
		t.Fatalf("%q", texts(got))
	}
}
