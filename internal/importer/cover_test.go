package importer

import (
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/testbook"
)

// epubWith builds a small EPUB from the parts of its package file.
func epubWith(t *testing.T, meta, manifest, guide string, extra ...[2]string) string {
	t.Helper()
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0">` +
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>T</dc:title>` + meta + `</metadata>` +
		`<manifest><item id="c" href="c.xhtml" media-type="application/xhtml+xml"/>` + manifest + `</manifest>` +
		`<spine><itemref idref="c"/></spine><guide>` + guide + `</guide></package>`
	entries := append([][2]string{
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
			`<rootfiles><rootfile full-path="O/b.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"O/b.opf", opf}}, extra...)
	return testbook.Zip(t, entries...)
}

// Books declare their cover in many ways, and each one must be found.
func TestFindsTheCover(t *testing.T) {
	image := func(id, href string) string {
		return `<item id="` + id + `" href="` + href + `" media-type="image/jpeg"/>`
	}
	text := [2]string{"O/c.xhtml", "<html><body><p>" + testbook.Words(40) + "</p></body></html>"}
	spaced := [2]string{"O/img/a b.jpg", "picture"}
	cases := map[string]string{
		"EPUB 3 property": epubWith(t, "", `<item id="x" href="img/a%20b.jpg" media-type="image/jpeg" properties="cover-image"/>`, "", text, spaced),
		"meta by id":      epubWith(t, `<meta name="cover" content="x"/>`, image("x", "img/a%20b.jpg"), "", text, spaced),
		"meta by path":    epubWith(t, `<meta name="cover" content="img/a b.jpg"/>`, image("x", "img/a%20b.jpg"), "", text, spaced),
		"guide to image":  epubWith(t, "", image("x", "img/a%20b.jpg"), `<reference type="cover" href="img/a%20b.jpg"/>`, text, spaced),
		"guide to svg page": epubWith(t, "", image("x", "img/a%20b.jpg")+`<item id="w" href="w.xhtml" media-type="application/xhtml+xml"/>`,
			`<reference type="cover" href="w.xhtml#top"/>`, text, spaced,
			[2]string{"O/w.xhtml", `<html><head><title>Cover</title></head><body><svg><image xlink:href="img/a%20b.jpg"/></svg></body></html>`}),
		"first page is a picture": epubWith(t, "", image("x", "img/a%20b.jpg"), "",
			[2]string{"O/c.xhtml", `<html><body><div><img src="img/a%20b.jpg"/></div></body></html>`}, spaced),
		"named cover": epubWith(t, "", image("my-cover-1", "img/a%20b.jpg"), "", text, spaced),
	}
	// converted books open their first page with the cover and run straight on into text
	big := [2]string{"O/img/a b.jpg", strings.Repeat("picture", 3000)}
	b, err := LoadEPUB(epubWith(t, "", image("fig1", "img/a%20b.jpg"), "",
		[2]string{"O/c.xhtml", `<html><body><p><img src="img/a%20b.jpg"/></p><p>` + testbook.Words(40) + `</p></body></html>`}, big), Overrides{})
	if err != nil || string(b.Cover) != big[1] {
		t.Errorf("opening picture not taken: %v %d bytes", err, len(b.Cover))
	}
	for name, path := range cases {
		b, err := LoadEPUB(path, Overrides{})
		if err != nil {
			t.Fatal(name, err)
		}
		if string(b.Cover) != "picture" || b.CoverExt != "jpg" {
			t.Errorf("%s: cover %q", name, b.Cover)
		}
	}
	// a picture that is only an illustration is not a cover
	b, err = LoadEPUB(epubWith(t, "", image("fig1", "img/a%20b.jpg"), "",
		[2]string{"O/c.xhtml", `<html><body><img src="img/a%20b.jpg"/><p>` + testbook.Words(40) + `</p></body></html>`}, spaced), Overrides{})
	if err != nil || b.Cover != nil {
		t.Errorf("took an illustration for the cover: %v %q", err, b.Cover)
	}
}

func TestReadsPublishingMetadata(t *testing.T) {
	path := epubWith(t, `<dc:publisher>P</dc:publisher><dc:description>&lt;p&gt;Two  &amp;amp; more&lt;/p&gt;</dc:description>`+
		`<dc:identifier>urn:isbn:978-0-00-000000-2</dc:identifier><dc:subject>A</dc:subject><dc:subject>B</dc:subject>`+
		`<meta property="belongs-to-collection" id="s">Set</meta><meta refines="#s" property="group-position">3</meta>`, "", "",
		[2]string{"O/c.xhtml", "<html><body><p>text</p></body></html>"})
	b, err := LoadEPUB(path, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	i := b.Info
	if i.Publisher != "P" || i.Description != "Two & more" || i.ISBN != "9780000000002" || strings.Join(i.Subjects, ",") != "A,B" ||
		i.Series != "Set" || i.SeriesIndex != "3" {
		t.Errorf("%+v", i)
	}
}

func TestEncryption(t *testing.T) {
	encrypted := func(algorithm string) string {
		return epubWith(t, "", "", "", [2]string{"O/c.xhtml", "<html><body><p>text</p></body></html>"},
			[2]string{"META-INF/encryption.xml", `<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">` +
				`<enc:EncryptedData><enc:EncryptionMethod Algorithm="` + algorithm + `"/></enc:EncryptedData></encryption>`})
	}
	if _, err := LoadEPUB(encrypted("http://www.idpf.org/2008/embedding"), Overrides{}); err != nil {
		t.Errorf("scrambled fonts are not DRM: %v", err)
	}
	if _, err := LoadEPUB(encrypted("http://www.w3.org/2001/04/xmlenc#aes256-cbc"), Overrides{}); err == nil || !strings.Contains(err.Error(), "DRM") {
		t.Errorf("opened an encrypted book: %v", err)
	}
}

// Every character of a block must point at its own bytes in the document.
func TestPositionsPointAtTheText(t *testing.T) {
	doc := "<html><body>\r\n<p>One &amp; two&#8217;s\r\n three <a href=\"#\">linked</a><sup>1</sup> end.</p></body></html>"
	blocks := htmlToBlocks(doc, false)
	if len(blocks) != 1 || blocks[0].X != "One & two’s three linked end." {
		t.Fatalf("%+v", blocks)
	}
	x, at := []rune(blocks[0].X), blocks[0].Loc.Runes
	if len(x) != len(at) {
		t.Fatalf("%d characters, %d positions", len(x), len(at))
	}
	want := map[rune]string{'&': "&amp;", '’': "&#8217;"}
	for i, r := range x {
		if at[i].Start < 0 {
			if r != ' ' {
				t.Errorf("%q has no position", r)
			}
			continue
		}
		got := doc[at[i].Start:at[i].End]
		if w := want[r]; w != "" && got != w || w == "" && got != string(r) {
			t.Errorf("%q points at %q", r, got)
		}
	}
	if !at[strings.Index(blocks[0].X, "three")+6].Link || at[0].Link {
		t.Error("link not noticed")
	}
}
