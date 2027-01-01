package importer

import (
	"path"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/andiahmadysp/glossa/internal/text"
)

var (
	isbnRe = regexp.MustCompile(`(?i)^(?:urn:isbn:|isbn[: ]*)?((?:97[89][- ]?)?\d{1,5}[- ]?\d+[- ]?\d+[- ]?[\dX])$`)
	tagRe  = regexp.MustCompile(`<[^>]*>`)
)

// info collects the publishing metadata of the package file.
func info(pkg opfPackage) Info {
	first := func(values []string) string {
		for _, v := range values {
			if v = strings.TrimSpace(text.Clean(v)); v != "" {
				return v
			}
		}
		return ""
	}
	out := Info{Publisher: first(pkg.Publishers), Date: first(pkg.Dates), Rights: first(pkg.Rights)}
	// descriptions are often HTML written into one element
	out.Description = strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(first(pkg.Description), " ")))
	out.Description = text.Collapse(out.Description)
	for _, s := range pkg.Subjects {
		if s = strings.TrimSpace(text.Clean(s)); s != "" {
			out.Subjects = append(out.Subjects, s)
		}
	}
	for _, id := range pkg.Identifiers {
		digits := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(id))
		if m := isbnRe.FindStringSubmatch(digits); m != nil && (len(m[1]) == 10 || len(m[1]) == 13) {
			out.ISBN = m[1]
			break
		}
	}
	collection := ""
	for _, m := range pkg.Meta {
		switch {
		case m.Name == "calibre:series":
			out.Series = text.Clean(m.Content)
		case m.Name == "calibre:series_index":
			out.SeriesIndex = text.Clean(m.Content)
		case m.Property == "belongs-to-collection" && out.Series == "":
			out.Series, collection = strings.TrimSpace(text.Clean(m.Value)), "#"+m.ID
		}
	}
	for _, m := range pkg.Meta {
		if collection != "" && m.Refines == collection && m.Property == "group-position" {
			out.SeriesIndex = strings.TrimSpace(text.Clean(m.Value))
		}
	}
	return out
}

var imageExt = map[string]string{"image/jpeg": "jpg", "image/jpg": "jpg", "image/png": "png", "image/gif": "gif",
	"image/webp": "webp", "image/svg+xml": "svg"}

// Cover is the cover image of an EPUB.
type Cover struct{ ID, Path, Ext string }

// firstImage returns the first picture a page shows, how many words come before it and how many
// the page has.
func firstImage(doc string) (src string, before, words int) {
	z := html.NewTokenizer(strings.NewReader(doc))
	skip := 0
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return src, before, words
		case html.TextToken:
			if skip == 0 {
				words += len(strings.Fields(string(z.Text())))
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			tag := string(name)
			if (tag == "head" || tag == "style" || tag == "script") && tt == html.StartTagToken {
				skip++
			}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				if src == "" && (tag == "img" && string(k) == "src" || tag == "image" && (string(k) == "href" || string(k) == "xlink:href")) {
					src, before = string(v), words
				}
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if tag := string(name); (tag == "head" || tag == "style" || tag == "script") && skip > 0 {
				skip--
			}
		}
	}
}

// cover finds the cover image the way calibre does: the EPUB 3 property, the EPUB 2 meta, the
// guide, a first page holding nothing but a picture, an image named "cover", and last a large
// picture that opens the first page, as converted books have it.
func (a *archive) cover() (Cover, bool) {
	byID, byPath := map[string]Cover{}, map[string]Cover{}
	var images []Cover
	property := ""
	for _, it := range a.pkg.Manifest {
		if ext := imageExt[it.MediaType]; ext != "" {
			c := Cover{it.ID, Resolve(a.root, it.Href), ext}
			if _, ok := a.files[c.Path]; !ok {
				continue
			}
			byID[c.ID], byPath[c.Path] = c, c
			images = append(images, c)
			if strings.Contains(" "+it.Properties+" ", " cover-image ") && property == "" {
				property = c.ID
			}
		}
	}
	if c, ok := byID[property]; ok {
		return c, true
	}
	for _, m := range a.pkg.Meta {
		if m.Name != "cover" {
			continue
		}
		if c, ok := byID[m.Content]; ok {
			return c, true
		}
		if c, ok := byPath[Resolve(a.root, m.Content)]; ok {
			return c, true
		}
	}
	// onPage looks for the picture a page shows
	onPage := func(page string, maxWords int) (Cover, bool) {
		data, err := readEntry(a.files, page)
		if err != nil {
			return Cover{}, false
		}
		src, _, words := firstImage(Decode(data))
		if src == "" || words > maxWords {
			return Cover{}, false
		}
		c, ok := byPath[Resolve(page, src)]
		return c, ok
	}
	for _, ref := range a.pkg.Guide {
		if !strings.Contains(strings.ToLower(ref.Type), "cover") {
			continue
		}
		target := Resolve(a.root, ref.Href)
		if c, ok := byPath[target]; ok {
			return c, true
		}
		if c, ok := onPage(target, 60); ok {
			return c, true
		}
	}
	first := "" // the first page of the book
	for _, it := range a.pkg.Manifest {
		if len(a.pkg.Spine) > 0 && it.ID == a.pkg.Spine[0].IDRef {
			first = Resolve(a.root, it.Href)
		}
	}
	if c, ok := onPage(first, 12); ok {
		return c, true
	}
	for _, c := range images {
		if strings.Contains(strings.ToLower(c.ID), "cover") || strings.Contains(strings.ToLower(path.Base(c.Path)), "cover") {
			return c, true
		}
	}
	if data, err := readEntry(a.files, first); err == nil {
		src, before, _ := firstImage(Decode(data))
		// small pictures are logos and ornaments
		if c, ok := byPath[Resolve(first, src)]; ok && src != "" && before == 0 && a.files[c.Path].UncompressedSize64 >= 10<<10 {
			return c, true
		}
	}
	return Cover{}, false
}
