// Package testbook makes small synthetic books for tests.
package testbook

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Doc is one spine document.
type Doc struct {
	Name      string
	Body      string
	NonLinear bool
}

// Words returns n filler words ending in a full stop.
func Words(n int) string { return strings.TrimSpace(strings.Repeat("word ", n-1)) + " end." }

// Chapter is a document with an h1 heading and a few paragraphs.
func Chapter(n, words int) Doc {
	return Doc{Name: fmt.Sprintf("ch%d.xhtml", n),
		Body: fmt.Sprintf("<h1>Chapter %d</h1><p>Paragraph %d begins here. %s</p><p>%s</p>", n, n, Words(words/2), Words(words/2))}
}

// EPUB writes an EPUB with the given documents and returns its path.
func EPUB(t testing.TB, title, author string, cover []byte, docs ...Doc) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "book.epub")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(body))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">`+
		`<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	manifest, spine := "", ""
	for i, d := range docs {
		manifest += fmt.Sprintf(`<item id="d%d" href="%s" media-type="application/xhtml+xml"/>`, i, d.Name)
		linear := ""
		if d.NonLinear {
			linear = ` linear="no"`
		}
		spine += fmt.Sprintf(`<itemref idref="d%d"%s/>`, i, linear)
		add("OPS/"+d.Name, `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title/></head><body>`+d.Body+`</body></html>`)
	}
	if cover != nil {
		manifest += `<item id="img" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>`
		add("OPS/cover.jpg", string(cover))
	}
	add("OPS/book.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0">`+
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>`+title+`</dc:title><dc:creator>`+author+`</dc:creator></metadata>`+
		`<manifest>`+manifest+`</manifest><spine>`+spine+`</spine></package>`)
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// File writes content to a file with the given name in a temporary folder.
func File(t testing.TB, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Zip writes the given name and content pairs as an EPUB, mimetype first, and returns its path.
func Zip(t testing.TB, entries ...[2]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "book.epub")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for _, e := range append([][2]string{{"mimetype", "application/epub+zip"}}, entries...) {
		w, err := z.Create(e[0])
		if err == nil {
			_, err = w.Write([]byte(e[1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

const container = `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
	`<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

// Published is an EPUB 2 shaped like a bought book: a cover named only by the guide, a picture
// inside a chapter, a style sheet, named entities and full publishing metadata. It also has what
// old tools leave behind and EPUB 3 refuses: empty fields, a page map and meta values.
func Published(t testing.TB) string {
	t.Helper()
	page := func(title, body string) string {
		return `<?xml version="1.0" encoding="utf-8"?>` + "\n" +
			`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.1//EN" "http://www.w3.org/TR/xhtml11/DTD/xhtml11.dtd">` + "\n" +
			`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + title + `</title>` +
			`<meta name="Adept.resource" value="urn:uuid:1"/>` +
			`<link rel="stylesheet" type="text/css" href="../Styles/book.css"/></head><body>` + body + `</body></html>`
	}
	chapter := func(n int) string {
		return page(fmt.Sprintf("Chapter %d", n), fmt.Sprintf(
			`<div class="chapter"><h1>Chapter %d</h1><p>Mira&nbsp;saw the <em>old</em> lintel&#8217;s edge. %s</p>`+
				`<p><img src="../Images/figure.png" alt="a door"/></p>`+
				`<p>The <span class="drop">l</span>intel held. <a href="#x">A lintel link</a> stayed.</p><p id="x">%s</p></div>`,
			n, Words(200), Words(200)))
	}
	manifest := `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>` +
		`<item id="css" href="Styles/book.css" media-type="text/css"/>` +
		`<item id="wrap" href="Text/wrap.xhtml" media-type="application/xhtml+xml"/>` +
		`<item id="front" href="Images/front.jpg" media-type="image/jpeg"/>` +
		`<item id="fig" href="Images/figure.png" media-type="image/png"/>`
	spine, points := `<itemref idref="wrap" linear="no"/>`, ""
	entries := [][2]string{{"META-INF/container.xml", container},
		{"OPS/Styles/book.css", "p { direction: ltr; text-indent: 2em; }\nq { direction: rtl; }"},
		{"OPS/Images/front.jpg", "front-jpeg-bytes"},
		{"OPS/Images/figure.png", "figure-png-bytes"},
		{"OPS/Text/wrap.xhtml", page("Cover", `<div xmlns:epub="http://www.idpf.org/2007/ops"><epub:switch id="s"><epub:default>`+
			`<img src="../Images/front.jpg" alt="cover"/></epub:default></epub:switch></div>`)},
	}
	for n := 1; n <= 3; n++ {
		manifest += fmt.Sprintf(`<item id="c%d" href="Text/ch%d.xhtml" media-type="application/xhtml+xml"/>`, n, n)
		spine += fmt.Sprintf(`<itemref idref="c%d"/>`, n)
		points += fmt.Sprintf(`<navPoint id="p%d" playOrder="%d"><navLabel><text>Chapter %d</text></navLabel><content src="Text/ch%d.xhtml"/></navPoint>`, n, n, n, n)
		entries = append(entries, [2]string{fmt.Sprintf("OPS/Text/ch%d.xhtml", n), chapter(n)})
	}
	opf := `<?xml version="1.0" encoding="utf-8"?>` +
		`<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="uid">` +
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:opf="http://www.idpf.org/2007/opf">` +
		`<dc:title>Lintels</dc:title><dc:creator opf:role="aut" opf:file-as="Wall, Ada">Ada Wall</dc:creator>` +
		`<dc:publisher>Small Press</dc:publisher><dc:description>Doors &amp; beams.</dc:description>` +
		`<dc:rights/><dc:source> </dc:source>` +
		`<dc:subject>Architecture</dc:subject><dc:date opf:event="publication">2001-02-03</dc:date>` +
		`<dc:identifier id="uid" opf:scheme="ISBN">9780000000002</dc:identifier><dc:language>en</dc:language>` +
		`<meta name="calibre:series" content="Openings"/><meta name="calibre:series_index" content="2"/>` +
		`</metadata><manifest>` + manifest + `</manifest><spine toc="ncx" page-map="map">` + spine + `</spine>` +
		`<guide><reference type="cover" title="Cover" href="Text/wrap.xhtml"/></guide></package>`
	ncx := `<?xml version="1.0" encoding="utf-8"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">` +
		`<head><meta name="dtb:uid" content="9780000000002"/></head><docTitle><text>Lintels</text></docTitle>` +
		`<navMap>` + points + `</navMap></ncx>`
	return Zip(t, append(entries, [2]string{"OPS/book.opf", opf}, [2]string{"OPS/toc.ncx", ncx})...)
}
