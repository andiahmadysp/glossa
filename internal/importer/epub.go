package importer

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/andiahmadysp/glossa/internal/text"
)

var skipFileRe = regexp.MustCompile(`(?i)(^|[^a-z])(cover|titlepage|title[-_ ]?page|halftitle|copyright|toc|contents|nav|colophon|imprint|` +
	`dedication|also[-_ ]?by|about[-_ ]?the[-_ ]?author|acknowledg\w*|praise|newsletter|ad[-_ ]?card|` +
	`endnotes?|footnotes?|bibliograph\w*|permissions|logo)([^a-z]|$)`)

// matterRe matches a whole table of contents label that names front or back matter.
var matterRe = regexp.MustCompile(`(?i)^(cover|(half ?)?title( page)?|copyright.*|(table of )?contents|dedication|also by.*|` +
	`about the (authors?|publisher)|acknowledge?ments?|praise.*|newsletter.*|colophon|imprint|(end|foot)?notes|bibliography|` +
	`permissions( acknowledg\w*)?|sampul|halaman judul|daftar isi|hak cipta|persembahan|tentang penulis|daftar pustaka|` +
	`ucapan terima kasih)$`)

const (
	maxEntry = 64 << 20  // largest single file read from an EPUB
	maxText  = 200 << 20 // largest total of the text files
)

// fontObfuscation are the encryption.xml methods that only scramble fonts. Any other is DRM.
var fontObfuscation = map[string]bool{"http://www.idpf.org/2008/embedding": true, "http://ns.adobe.com/pdf/enc#RC": true}

type container struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type opfItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	MediaType  string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type opfMeta struct {
	ID       string `xml:"id,attr"`
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	Refines  string `xml:"refines,attr"`
	Value    string `xml:",chardata"`
}

type opfPackage struct {
	Titles      []string  `xml:"metadata>title"`
	Creators    []string  `xml:"metadata>creator"`
	Publishers  []string  `xml:"metadata>publisher"`
	Description []string  `xml:"metadata>description"`
	Dates       []string  `xml:"metadata>date"`
	Rights      []string  `xml:"metadata>rights"`
	Subjects    []string  `xml:"metadata>subject"`
	Identifiers []string  `xml:"metadata>identifier"`
	Manifest    []opfItem `xml:"manifest>item"`
	Meta        []opfMeta `xml:"metadata>meta"`
	Guide       []struct {
		Type string `xml:"type,attr"`
		Href string `xml:"href,attr"`
	} `xml:"guide>reference"`
	Spine []struct {
		IDRef  string `xml:"idref,attr"`
		Linear string `xml:"linear,attr"`
	} `xml:"spine>itemref"`
}

func readEntry(files map[string]*zip.File, name string) ([]byte, error) {
	f, ok := files[name]
	if !ok {
		return nil, fmt.Errorf("missing %s inside the EPUB", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxEntry+1))
	if err == nil && len(data) > maxEntry {
		err = fmt.Errorf("%s is larger than %d MB", name, maxEntry>>20)
	}
	return data, err
}

var declaredRe = regexp.MustCompile(`(<\?xml[^>]*?encoding=)["'][^"']*["']`)

// Decode reads UTF-8, UTF-16 with a byte order mark and, for old files that are neither,
// Windows-1252. An XML declaration is changed to say what the text now is.
func Decode(data []byte) string {
	var out string
	switch {
	case len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff):
		low := 0
		if data[0] == 0xfe {
			low = 1
		}
		units := make([]uint16, 0, len(data)/2)
		for i := 2; i+1 < len(data); i += 2 {
			units = append(units, uint16(data[i+low])|uint16(data[i+1-low])<<8)
		}
		out = string(utf16.Decode(units))
	case utf8.Valid(data):
		return string(data)
	case damagedUTF8(data):
		return strings.ToValidUTF8(string(data), "\ufffd")
	default:
		latin, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return strings.ToValidUTF8(string(data), "\ufffd")
		}
		out = string(latin)
	}
	return declaredRe.ReplaceAllString(out, `${1}"UTF-8"`)
}

// damagedUTF8 reports more good multibyte letters than bad bytes: UTF-8 with a few broken
// spots, which reading as another encoding would spoil throughout.
func damagedUTF8(data []byte) bool {
	good, bad := 0, 0
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		switch {
		case r == utf8.RuneError && size == 1:
			bad++
		case size > 1:
			good++
		}
		data = data[size:]
	}
	return good > bad
}

func decodeXML(data []byte, v any) error {
	d := xml.NewDecoder(strings.NewReader(Decode(data)))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d.Decode(v)
}

// Resolve turns a link written in the document or package file at from into a path inside the EPUB.
func Resolve(from, href string) string {
	href, _, _ = strings.Cut(href, "#")
	if u, err := url.PathUnescape(href); err == nil {
		href = u
	}
	return path.Join(path.Dir(from), href)
}

// archive is an EPUB opened for reading.
type archive struct {
	files map[string]*zip.File
	root  string // path of the package file
	pkg   opfPackage
	close func() error
}

func openArchive(file string) (*archive, error) {
	z, closer, err := openZip(file)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s as an EPUB: %w", filepath.Base(file), err)
	}
	a := &archive{files: map[string]*zip.File{}, close: closer}
	for _, f := range z.File {
		a.files[f.Name] = f
	}
	if err := a.read(); err != nil {
		closer()
		return nil, err
	}
	return a, nil
}

// openZip opens an EPUB file, or an unpacked EPUB folder.
func openZip(file string) (*zip.Reader, func() error, error) {
	if !IsFolder(file) {
		z, err := zip.OpenReader(file)
		if err != nil {
			return nil, nil, err
		}
		return &z.Reader, z.Close, nil
	}
	data, err := Pack(file)
	if err != nil {
		return nil, nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	return z, func() error { return nil }, err
}

// protected reports whether the files are encrypted beyond scrambled fonts.
func (a *archive) protected() bool {
	// rights.xml is Adobe DRM, sinf.xml is Apple's
	for _, name := range []string{"META-INF/rights.xml", "META-INF/sinf.xml"} {
		if _, drm := a.files[name]; drm {
			return true
		}
	}
	data, err := readEntry(a.files, "META-INF/encryption.xml")
	if err != nil {
		return false
	}
	var enc struct {
		Data []struct {
			Method struct {
				Algorithm string `xml:"Algorithm,attr"`
			} `xml:"EncryptionMethod"`
		} `xml:"EncryptedData"`
	}
	if decodeXML(data, &enc) != nil {
		return true
	}
	for _, d := range enc.Data {
		if !fontObfuscation[d.Method.Algorithm] {
			return true
		}
	}
	return false
}

func (a *archive) read() error {
	if a.protected() {
		return errors.New("this EPUB is DRM protected. glossa only reads DRM-free books")
	}
	data, err := readEntry(a.files, "META-INF/container.xml")
	if err != nil {
		return err
	}
	var c container
	if err := decodeXML(data, &c); err != nil || len(c.Rootfiles) == 0 {
		return errors.New("the EPUB has no readable package file")
	}
	a.root = c.Rootfiles[0].FullPath
	if data, err = readEntry(a.files, a.root); err != nil {
		return err
	}
	if err := decodeXML(data, &a.pkg); err != nil {
		return fmt.Errorf("the EPUB package file is damaged: %w", err)
	}
	return nil
}

// LoadEPUB reads the spine documents of an EPUB, without front and back matter.
func LoadEPUB(file string, o Overrides) (Book, error) {
	book, _, err := read(file, o, false)
	return book, err
}

// Locate reads everything in an EPUB, to find where the text of a book sits in it: whatever an
// import left out is there too, so sections made by other rules still match. It also returns
// the documents by path inside the EPUB; the positions in each block's Loc are byte offsets
// into them.
func Locate(file string) (Book, map[string]string, error) { return read(file, Overrides{}, true) }

func read(file string, o Overrides, all bool) (Book, map[string]string, error) {
	a, err := openArchive(file)
	if err != nil {
		return Book{}, nil, err
	}
	defer a.close()
	pkg := a.pkg
	book := Book{}
	if len(pkg.Titles) > 0 {
		book.Title = strings.TrimSpace(pkg.Titles[0])
	}
	if len(pkg.Creators) > 0 {
		book.Author = strings.TrimSpace(pkg.Creators[0])
	}
	book.Info = info(pkg)
	manifest := map[string]opfItem{}
	for _, it := range pkg.Manifest {
		manifest[it.ID] = it
	}
	contains := func(list []string, name string) bool {
		for _, k := range list {
			if strings.Contains(name, k) {
				return true
			}
		}
		return false
	}
	if c, ok := a.cover(); ok {
		if data, err := readEntry(a.files, c.Path); err == nil {
			book.Cover, book.CoverExt, book.CoverID = data, c.Ext, c.ID
		}
	}
	// a file the table of contents lists as a chapter is one, whatever its name looks like:
	// a chapter about permissions is not the permissions page
	links := a.contents()
	chapter := map[string]bool{}
	for _, l := range links {
		if !matterRe.MatchString(l.label) {
			chapter[l.doc] = true
		}
	}
	docs := map[string]string{}
	spans := map[string]span{}
	total := 0
	for _, ref := range pkg.Spine {
		item, ok := manifest[ref.IDRef]
		if !ok {
			continue
		}
		full := Resolve(a.root, item.Href)
		name := text.Clean(path.Base(full))
		if ref.Linear == "no" && !all {
			book.Skipped = append(book.Skipped, Skipped{name, "non-linear"})
			continue
		}
		if item.MediaType != "application/xhtml+xml" && item.MediaType != "text/html" {
			continue
		}
		if strings.Contains(" "+item.Properties+" ", " nav ") {
			book.Skipped = append(book.Skipped, Skipped{name, "navigation"})
			continue
		}
		byName := skipFileRe.MatchString(name) && !chapter[full]
		if !all && !contains(o.KeepFiles, name) && (contains(o.SkipFiles, name) || byName) {
			book.Skipped = append(book.Skipped, Skipped{name, "front or back matter by name"})
			continue
		}
		data, err := readEntry(a.files, full)
		if err != nil {
			return Book{}, nil, err
		}
		if total += len(data); total > maxText {
			return Book{}, nil, fmt.Errorf("the EPUB unpacks to more than %d MB of text", maxText>>20)
		}
		docs[full] = Decode(data)
		first := len(book.Blocks)
		for _, b := range htmlToBlocks(docs[full], all) {
			b.Src = name
			if b.Loc != nil {
				b.Loc.Doc = full
			}
			book.Blocks = append(book.Blocks, b)
		}
		spans[full] = span{first, len(book.Blocks)}
	}
	book.Contents = place(links, book.Blocks, docs, spans)
	return book, docs, nil
}
