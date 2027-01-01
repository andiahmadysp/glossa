package importer

import (
	"reflect"
	"strings"
	"testing"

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
