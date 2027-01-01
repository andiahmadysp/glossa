package importer

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/andiahmadysp/glossa/internal/testbook"
)

func xhtml(body string) string {
	return `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>t</title></head><body>` + body + `</body></html>`
}

// manual is a book whose chapter files have names that look like back matter, with both an NCX
// and a navigation document, the second with more entries.
func manual(extra ...[2]string) [][2]string {
	item := func(id, href, more string) string {
		return `<item id="` + id + `" href="` + href + `" media-type="application/xhtml+xml"` + more + `/>`
	}
	opf := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0">` +
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Manual</dc:title></metadata><manifest>` +
		item("nav", "nav.xhtml", ` properties="nav"`) + item("c", "copyright.xhtml", "") +
		item("a", "01-users.xhtml", "") + item("b", "02-permissions.xhtml", "") +
		`<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>` +
		`</manifest><spine toc="ncx"><itemref idref="c"/><itemref idref="a"/><itemref idref="b"/></spine></package>`
	nav := xhtml(`<nav epub:type="toc"><ol>` +
		`<li><a href="copyright.xhtml">Copyright</a></li>` +
		`<li><a href="01-users.xhtml">Users</a><ol><li><a href="01-users.xhtml#roles">Roles  and&#160;groups</a></li></ol></li>` +
		`<li><a href="02-permissions.xhtml">Permissions in practice</a></li></ol></nav>`)
	ncx := `<?xml version="1.0"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap><navPoint>` +
		`<navLabel><text>Start</text></navLabel><content src="copyright.xhtml"/></navPoint></navMap></ncx>`
	return append([][2]string{
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
			`<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"OPS/book.opf", opf}, {"OPS/nav.xhtml", nav}, {"OPS/toc.ncx", ncx},
		{"OPS/copyright.xhtml", xhtml(`<p>All rights reserved.</p>`)},
		{"OPS/01-users.xhtml", xhtml(`<h1>Users</h1><p>A user signs in.</p><h2 id="roles">Roles</h2><p>A role groups rights.</p>`)},
		{"OPS/02-permissions.xhtml", xhtml(`<h1>Permissions</h1><p>Each route asks for one.</p>`)},
	}, extra...)
}

func TestContentsPlacedInTheText(t *testing.T) {
	b, err := LoadEPUB(testbook.Zip(t, manual()...), Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range b.Contents {
		got = append(got, c.Label+"="+b.Blocks[c.Block].X)
	}
	// the copyright page is left out, so its entry is too; the chapter about permissions stays
	want := []string{"Users=Users", "Roles and groups=Roles", "Permissions in practice=Permissions"}
	if !slices.Equal(got, want) {
		t.Errorf("contents = %q", got)
	}
	if b.Contents[1].Depth != 2 {
		t.Errorf("depth = %d", b.Contents[1].Depth)
	}
	if len(b.Skipped) != 1 || b.Skipped[0][0] != "copyright.xhtml" {
		t.Errorf("skipped = %q", b.Skipped)
	}
}

// unpack lays an EPUB out as a folder, the way Apple Books keeps one.
func unpack(t *testing.T, entries [][2]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Manual.epub")
	for _, e := range entries {
		file := filepath.Join(dir, filepath.FromSlash(e[0]))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(e[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFolderEPUB(t *testing.T) {
	dir := unpack(t, manual(
		[2]string{"iTunesMetadata.plist", "owner@example.com"},
		[2]string{"META-INF/calibre_bookmarks.txt", "where the owner stopped"},
		[2]string{".DS_Store", "x"},
	))
	secret := testbook.File(t, "secret.txt", "outside the book")
	if err := os.Symlink(secret, filepath.Join(dir, "OPS", "leak.txt")); err != nil {
		t.Log("no symbolic links here:", err)
	}
	b, err := LoadEPUB(dir, Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "Manual" || len(b.Blocks) == 0 {
		t.Fatalf("%q, %d blocks", b.Title, len(b.Blocks))
	}
	data, err := Pack(dir)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{"owner@example.com", "where the owner stopped", "outside the book"} {
			if strings.Contains(string(content), private) {
				t.Errorf("%s carries %q", f.Name, private)
			}
		}
	}
	if names[0] != "mimetype" || z.File[0].Method != zip.Store || slices.Contains(names, ".DS_Store") {
		t.Errorf("entries = %q", names)
	}
}

func TestAppleDRMRefused(t *testing.T) {
	dir := unpack(t, manual([2]string{"META-INF/sinf.xml", "<fairplay/>"}))
	if _, err := LoadEPUB(dir, Overrides{}); err == nil || !strings.Contains(err.Error(), "DRM") {
		t.Errorf("err = %v", err)
	}
}
