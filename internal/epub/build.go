// Package epub writes the annotated EPUB 3, made for Apple Books, from a book folder.
//
// When the folder keeps its source EPUB, the annotations are written into a copy of it, so the
// cover, pictures, styles and metadata stay as the publisher made them. Without one (a TXT
// source) a clean book is built from the text.
//
// The original text stays clean: glossed words are dotted underlined and open a popup (English
// first, then the reader's language), a degree sign after a hard sentence opens a plain
// paraphrase, names open a reminder of who they are, and sections end with a short recap.
package epub

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"errors"
	"fmt"
	"hash/crc32"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/prompt"
	"github.com/andiahmadysp/glossa/internal/text"
)

const css = `html { -webkit-text-size-adjust: 100%; }
body { margin: 0; padding: 0; line-height: 1.55; orphans: 2; widows: 2; }
p { margin: 0; text-indent: 1.4em; }
h1 + p, h2 + p, p.scene + p, section.before + p { text-indent: 0; }
h1 { font-size: 1em; font-weight: normal; letter-spacing: .3em; text-align: center;
     margin: 3.2em 0 2.4em; page-break-before: always; break-before: page; }
h2 { font-size: 1em; font-weight: 600; text-align: center; margin: 2em 0 1em; }
h2 + h2 { margin-top: -.4em; }
p.scene { text-align: center; text-indent: 0; margin: 1.4em 0; opacity: .6; letter-spacing: .4em; }
.title { text-align: center; margin-top: 28%; }
.title h1 { font-size: 1.5em; letter-spacing: .08em; margin: 0 0 .8em; page-break-before: avoid; break-before: avoid; }
.title p { text-indent: 0; margin: .4em 0; }
.title .sub { font-size: .8em; opacity: .65; letter-spacing: .12em; text-transform: uppercase; margin-top: 2.2em; }
a.g { color: inherit; text-decoration: none; border-bottom: 1px dotted rgba(128,128,128,.9); }
a.n { color: inherit; text-decoration: none; border-bottom: 1px solid rgba(128,128,128,.3); }
a.s { color: inherit; text-decoration: none; opacity: .6; padding: 0 .35em; font-size: .85em; }
section.recap { margin-top: 2.6em; padding-top: 1.2em; border-top: 1px solid rgba(128,128,128,.35); }
section.recap.before { margin: 0 0 2.6em; padding: 0 0 1.2em; border-top: none; border-bottom: 1px solid rgba(128,128,128,.35); }
section.recap p.label, section.words p.label { text-indent: 0; text-align: center; font-size: .72em; letter-spacing: .25em; text-transform: uppercase; opacity: .55; margin-bottom: .9em; }
section.recap p { text-indent: 0; font-size: .93em; opacity: .88; }
section.words { margin-top: 2em; }
section.words p, section.vocabulary p { text-indent: 0; font-size: .9em; margin: .2em 0; }
p.tap { text-indent: 0; text-align: center; margin: 2em 0 0; font-size: .8em; }
p.tap a { color: inherit; opacity: .6; }
aside { display: none; }
aside p { text-indent: 0; margin: .15em 0; }
aside p.w { font-weight: 600; }
aside p.x { opacity: .7; }
section.about p { text-indent: 0; margin: 0 0 1em; font-size: .9em; }
.cover { text-align: center; margin: 0; padding: 0; }
.cover img { max-width: 100%; max-height: 100vh; }
`

// Placement of recaps and word lists.
const (
	RecapsAfter  = "after"
	RecapsBefore = "before"
	RecapsTap    = "tap" // behind a "Recap" link at the end of each section
	Off          = "off"
	ListSection  = "section"
	ListEnd      = "end"

	LayoutOriginal = "original" // annotate a copy of the source EPUB
	LayoutClean    = "clean"    // build a new book from the text
	RepeatsAll     = "all"      // underline a word every time it appears
	RepeatsFirst   = "first"    // only the first time in each section

	MeaningsEnglish     = "english"     // popups in English only
	MeaningsTranslation = "translation" // popups in the reader's language only
	UnderlineFaint      = "faint"
	UnderlineNone       = "none" // words and names still open on tap
)

// Options say what goes into the file.
type Options struct {
	Recaps    string // "after" (default), "before", "tap" or "off"
	Names     bool   // popups on names
	Sentences bool   // paraphrase markers
	WordList  string // "off" (default), "section" or "end"
	IPA       bool
	Layout    string // "original" (default) or "clean"
	Repeats   string // "all" (default) or "first"
	MinLevel  int    // leave out words rated easier than this; unrated words stay
	Known     map[string]bool
	NoWords   bool   // no word popups at all
	Meanings  string // "both" (default), "english" or "translation"
	Underline string // "dotted" (default), "faint" or "none"
	Out       string // output path; default is out/<Title>.epub in the book folder
	Now       time.Time
}

// Stats describe a built file.
type Stats struct {
	Path     string
	Layout   string // what was written: LayoutOriginal or LayoutClean
	Unplaced int    // paragraphs not found in the source file, which carry no marks
	Sections int
	Recaps   int
	// MissingRecaps counts the sections that should have had one.
	MissingRecaps int
	Words         int // distinct words marked
	Sentences     int
	Names         int
}

type file struct{ name, body string }

func xhtml(title, body string) string {
	return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<!DOCTYPE html>\n" +
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="en" xml:lang="en">` + "\n" +
		`<head><meta charset="utf-8"/><title>` + esc(title) + `</title>` +
		`<link rel="stylesheet" type="text/css" href="style.css"/></head>` + "\n" +
		"<body>\n" + body + "\n</body>\n</html>\n"
}

// uuid5 returns the name based UUID of name in the URL namespace.
func uuid5(name string) string {
	h := sha1.New()
	h.Write([]byte{0x6b, 0xa7, 0xb8, 0x11, 0x9d, 0xad, 0x11, 0xd1, 0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8})
	h.Write([]byte(name))
	u := h.Sum(nil)[:16]
	u[6] = u[6]&0x0f | 0x50
	u[8] = u[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:])
}

// FileName is the name of the built file for a title.
func FileName(title string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/:\*?"<>|`, r) || r < 0x20 {
			return '-'
		}
		return r
	}, title)
	for len(name) > 180 {
		r := []rune(name)
		name = string(r[:len(r)-1])
	}
	if strings.Trim(name, ". -") == "" {
		name = "book"
	}
	return name + ".epub"
}

// Marked filters the glossary to the words that should be underlined.
func Marked(words []book.Word, o Options) []book.Word {
	var out []book.Word
	if o.NoWords {
		return out
	}
	for _, w := range words {
		if !text.GlossWorthy(w.Key, w.Forms) {
			continue
		}
		if w.Level > 0 && w.Level < o.MinLevel {
			continue
		}
		known := o.Known[strings.ToLower(w.Key)]
		for _, f := range w.Forms {
			known = known || o.Known[strings.ToLower(f)]
		}
		if !known {
			out = append(out, w)
		}
	}
	return out
}

// classes of the popups, which differ between the two layouts so a source file's own style
// sheet cannot restyle what is added to it.
type classes struct{ note, head, extra, recap, tap, label, words string }

var (
	cleanClasses    = classes{head: "w", extra: "x", recap: "recap", tap: "tap", label: "label", words: "words"}
	originalClasses = classes{note: ` class="glossa-note"`, head: "glossa-head", extra: "glossa-tr",
		recap: "glossa-recap", tap: "glossa-tap", label: "glossa-label", words: "glossa-words"}
)

func inLang(lang string) string { return ` lang="` + attr(lang) + `" xml:lang="` + attr(lang) + `"` }

func footnote(c classes, id, head, body string) string {
	return `<aside epub:type="footnote" id="` + id + `"` + c.note + `><p class="` + c.head + `">` + head + `</p>` + body + `</aside>`
}

// gloss is a popup's explanation: in English, in the reader's language, or both.
func gloss(c classes, en, tr, lang string, o Options) string {
	switch {
	case tr == "" || lang == "en" || o.Meanings == MeaningsEnglish:
		return `<p>` + esc(en) + `</p>`
	case o.Meanings == MeaningsTranslation:
		return `<p` + inLang(lang) + `>` + esc(tr) + `</p>`
	}
	return `<p>` + esc(en) + `</p><p class="` + c.extra + `"` + inLang(lang) + `>` + esc(tr) + `</p>`
}

func wordAside(c classes, id string, w book.Word, lang string, o Options) string {
	head := esc(w.Key) + " <i>" + esc(w.Pos) + "</i>"
	if o.IPA && w.IPA != "" {
		head += " /" + esc(strings.Trim(w.IPA, "/[] ")) + "/"
	}
	return footnote(c, id, head, gloss(c, w.En, w.Tr, lang, o))
}

func nameAside(c classes, id string, n book.Name, lang string) string {
	return footnote(c, id, esc(n.Name), `<p class="`+c.extra+`"`+inLang(lang)+`>`+esc(n.Note)+`</p>`)
}

func sentenceAside(c classes, id string, sent book.Sentence, lang string, o Options) string {
	head := "In plain English"
	if o.Meanings == MeaningsTranslation && sent.Tr != "" && lang != "en" {
		head = "In " + prompt.LangName(lang)
	}
	return footnote(c, id, head, gloss(c, sent.Plain, sent.Tr, lang, o))
}

func wordLine(w book.Word, lang string, o Options) string {
	meaning := w.Tr
	if meaning == "" || lang == "en" || o.Meanings == MeaningsEnglish {
		meaning = w.En
	}
	return `<p><b>` + esc(w.Key) + `</b> ` + esc(meaning) + `</p>`
}

func wordSection(c classes, keys []string, byKey map[string]book.Word, lang string, o Options) string {
	var list strings.Builder
	for _, k := range keys {
		list.WriteString(wordLine(byKey[k], lang, o))
	}
	return `<section class="` + c.words + `"><p class="` + c.label + `">Words</p>` + list.String() + `</section>`
}

func paragraphs(s, attrs string) string {
	var out strings.Builder
	for _, p := range strings.Split(s, "\n\n") {
		if strings.TrimSpace(p) != "" {
			out.WriteString(`<p` + attrs + `>` + esc(p) + `</p>`)
		}
	}
	return out.String()
}

func recapBlock(c classes, before bool, recap, lang string) string {
	class, title := c.recap, "Recap"
	if before {
		class, title = c.recap+" before", "Previously"
	}
	return `<section class="` + class + `"` + inLang(lang) + `><p class="` + c.label + `">` + title + `</p>` + paragraphs(recap, "") + `</section>`
}

// href writes a relative path the way a link holds it: file names may have spaces in them.
func href(name string) string { return (&url.URL{Path: name}).String() }

// recapLink ends a section whose recap is kept out of sight until asked for.
func recapLink(c classes, id, page string) string {
	return `<p class="` + c.tap + `" id="` + id + `"><a href="` + attr(href(page)) + `">Recap ›</a></p>`
}

// recapPage is what the link opens: an ordinary page, so that a long recap can be paged through in
// any reading app, with the way back to the section it belongs to.
func recapPage(c classes, recap, lang, label, page, id string) string {
	back := `<p class="` + c.tap + `"><a href="` + attr(href(page)+"#"+id) + `">‹ Back to ` + esc(label) + `</a></p>`
	return back + recapBlock(c, false, recap, lang) + back
}

// underlines restyles the links on words and names, whose classes differ per layout.
func underlines(o Options, word, name string) string {
	switch o.Underline {
	case UnderlineFaint:
		return "a." + word + " { border-bottom-color: rgba(128,128,128,.4); }\na." + name + " { border-bottom-color: rgba(128,128,128,.18); }\n"
	case UnderlineNone:
		return "a." + word + ", a." + name + " { border-bottom: none; }\n"
	}
	return ""
}

// plan is everything both layouts need from the book folder.
type plan struct {
	b        *book.Book
	o        Options
	meta     book.Meta
	sections []book.Section
	lang     string

	byKey    map[string]book.Word
	ids      map[string]string // word key to popup id
	matcher  *glossary.Matcher
	names    []book.Name
	nameIDs  map[string]string
	position map[string]int // section id to its place
	all      []book.Sentence
	state    book.State

	taps      []tapped // recaps behind a link, in the original layout
	everUsed  map[string]bool
	namesSeen map[string]bool
	stats     Stats
}

func load(b *book.Book, o Options) (*plan, error) {
	sum, err := b.Summary()
	if err != nil {
		return nil, err
	}
	if len(sum.Sections) == 0 {
		return nil, errors.New("this book has no sections")
	}
	g, err := b.Glossary()
	if err != nil {
		return nil, err
	}
	p := &plan{b: b, o: o, meta: sum.Meta, sections: sum.Sections, lang: sum.Meta.Lang, state: sum.State, all: g.Sentences,
		byKey: map[string]book.Word{}, ids: map[string]string{}, nameIDs: map[string]string{}, position: map[string]int{},
		everUsed: map[string]bool{}, namesSeen: map[string]bool{}}

	forms := map[string]string{}
	var keys []string
	for _, w := range Marked(g.Words, o) {
		for _, f := range w.Forms {
			forms[text.Lower(f)] = w.Key
		}
		if _, ok := p.byKey[w.Key]; !ok {
			keys = append(keys, w.Key)
		}
		p.byKey[w.Key] = w
	}
	// numbered ids: two keys such as "drawing-room" and "drawing room" must not collide
	for i, k := range keys {
		p.ids[k] = "g" + strconv.Itoa(i+1)
	}
	p.matcher = glossary.NewMatcher(forms)

	for i, s := range p.sections {
		p.position[s.ID] = i
	}
	if o.Names {
		all, err := b.Names()
		if err != nil {
			return nil, err
		}
		for _, n := range all {
			match := book.MatchName(n.Name)
			_, known := p.position[n.Section]
			if known && n.Note != "" && len([]rune(match)) > 1 &&
				!strings.EqualFold(match, p.meta.Title) && !strings.EqualFold(match, p.meta.Author) {
				p.names = append(p.names, n)
			}
		}
	}
	for i, n := range p.names {
		p.nameIDs[n.Name] = "n" + strconv.Itoa(i+1)
	}
	return p, nil
}

func (p *plan) recapOf(id string) string {
	if s := p.state.Status(id); s != book.Done && s != book.Flagged {
		return ""
	}
	return p.b.Recap(id)
}

// marksFor gathers what section i underlines: its words and names, and its hard sentences.
func (p *plan) marksFor(i int) (*marks, []*sentenceRef, []book.Sentence) {
	m := &marks{words: p.matcher, wordIDs: p.ids, used: map[string]bool{}, usedNames: map[string]bool{},
		nameIDs: p.nameIDs, firstOnly: p.o.Repeats == RepeatsFirst}
	if len(p.names) > 0 {
		visible := map[string]string{}
		for _, n := range p.names {
			if p.position[n.Section] <= i { // nothing from later sections: no spoilers
				visible[book.MatchName(n.Name)] = n.Name
			}
		}
		m.names = glossary.NewExactMatcher(visible)
	}
	var refs []*sentenceRef
	var shown []book.Sentence
	if p.o.Sentences {
		id := p.sections[i].ID
		for _, s := range p.all {
			if s.Section == id && s.Plain != "" {
				refs = append(refs, &sentenceRef{quote: s.Quote, id: fmt.Sprintf("s-%s-%d", id, len(refs)+1)})
				shown = append(shown, s)
			}
		}
	}
	return m, refs, shown
}

// used lists the word keys a section marked, sorted, and remembers them for the end list.
func (p *plan) used(m *marks) []string {
	out := make([]string, 0, len(m.used))
	for k := range m.used {
		out = append(out, k)
		p.everUsed[k] = true
	}
	slices.Sort(out)
	return out
}

// listed returns the words for the list at the end of the book, nil when there is none.
func (p *plan) listed() []string {
	if p.o.WordList != ListEnd || len(p.everUsed) == 0 {
		return nil
	}
	var out []string
	for k := range p.everUsed {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

// about is the text of the page that says how to read the edition.
func (p *plan) about() string {
	var how []string
	hidden := p.o.Underline == UnderlineNone
	switch {
	case p.stats.Words > 0 && hidden:
		how = append(how, "Tap a hard word for its meaning. Nothing is underlined.")
	case p.stats.Words > 0:
		how = append(how, "Tap an underlined word for its meaning.")
	}
	if p.stats.Sentences > 0 {
		how = append(how, "The small ° after a sentence opens a paraphrase.")
	}
	switch {
	case p.stats.Names > 0 && hidden:
		how = append(how, "Tap a name to be reminded who it is.")
	case p.stats.Names > 0:
		how = append(how, "A faint line under a name reminds you who it is.")
	}
	recaps := p.o.Recaps
	if p.stats.Recaps == 0 {
		recaps = Off // say nothing about what the book does not have
	}
	switch recaps {
	case RecapsBefore:
		how = append(how, "Each section starts with what happened just before.")
	case RecapsAfter:
		how = append(how, "Each section ends with a short recap.")
	case RecapsTap:
		how = append(how, "Tap Recap at the end of a section for what happened in it.")
	}
	credit := p.meta.Credit
	if credit == "" || credit == book.DefaultCredit {
		credit = book.DefaultCredit
		if p.stats.Recaps == 0 {
			credit = "Annotations: AI-assisted."
		}
	}
	text := `<h1>About this edition</h1>`
	if len(how) > 0 {
		text += `<p>` + strings.Join(how, " ") + `</p>`
	}
	return text + `<p>` + esc(credit) + `</p>`
}

var partRe = regexp.MustCompile(` \((\d+)/\d+\)$`)

// heading names a section in the contents, empty for none, and says whether its page prints
// that name. The parts of a long chapter are one chapter to the reader, and "Part 3" of a book
// without chapters is only a place to stop.
func heading(sec book.Section, last *string) (entry string, printed bool) {
	switch sec.Kind {
	case "chunk":
		*last = ""
		return sec.Label, false
	case "split":
		m := partRe.FindStringSubmatch(sec.Label)
		if m == nil {
			break
		}
		name := strings.TrimSuffix(sec.Label, m[0])
		if m[1] != "1" && name == *last {
			return "", false
		}
		*last = name
		return name, true
	}
	*last = sec.Label
	return sec.Label, true
}

// titleLine reports a paragraph that reads as a heading: a short line in capitals, which is how
// plain text, and books imported by an older glossa, write their chapter titles.
func titleLine(s string) bool {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 60 || len(strings.Fields(s)) > 9 {
		return false
	}
	capitals := 0
	for _, r := range s {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			capitals++
		}
	}
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	return capitals > 1 && !strings.ContainsRune(`"“‘'—–-`, first) && !strings.ContainsRune(`.!?,;:"”’'`, last)
}

// Build writes the EPUB and reports what went into it.
func Build(b *book.Book, o Options) (Stats, error) {
	if o.Recaps == "" {
		o.Recaps = RecapsAfter
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	p, err := load(b, o)
	if err != nil {
		return Stats{}, err
	}
	var data []byte
	if o.Layout != LayoutClean && b.HasSource() {
		p.stats.Layout = LayoutOriginal
		data, err = p.annotate()
	} else {
		p.stats.Layout = LayoutClean
		data, err = p.rebuild()
	}
	if err != nil {
		return p.stats, err
	}
	if o.Recaps != Off {
		wanted := p.stats.Sections
		if o.Recaps == RecapsBefore {
			wanted-- // the last one would open a section that does not exist
		}
		p.stats.MissingRecaps = max(0, wanted-p.stats.Recaps)
	}
	p.stats.Path = o.Out
	if p.stats.Path == "" {
		p.stats.Path = filepath.Join(b.OutDir(), FileName(p.meta.Title))
	}
	if err := os.MkdirAll(filepath.Dir(p.stats.Path), 0o755); err != nil {
		return p.stats, err
	}
	return p.stats, text.AtomicWrite(p.stats.Path, data)
}

// rebuild writes a new book from the imported text.
func (p *plan) rebuild() ([]byte, error) {
	b, o, meta, sections, lang := p.b, p.o, p.meta, p.sections, p.lang
	c := cleanClasses

	var files []file
	title := `<section class="title" epub:type="titlepage"><h1>` + esc(meta.Title) + `</h1><p>` + esc(meta.Author) +
		`</p><p class="sub">Annotated edition</p></section>`
	files = append(files, file{"title.xhtml", xhtml(meta.Title, title)})

	var taps []file // recap pages, outside the reading order
	var toc strings.Builder
	chapter := ""
	for i, sec := range sections {
		m, refs, shown := p.marksFor(i)
		entry, titled := heading(sec, &chapter)
		if entry != "" {
			toc.WriteString(`<li><a href="` + sec.ID + `.xhtml">` + esc(entry) + `</a></li>`)
		}
		var parts []string
		blocks, skipped := sec.Blocks, 0
		if titled {
			title := esc(entry)
			// the text often opens with its own title: that line is the heading, not a second one
			if len(blocks) > 0 && blocks[0][0] != "br" && strings.EqualFold(text.Collapse(blocks[0][1]), entry) {
				title = m.render(blocks[0][1], sec.Em["0"], refs)
				blocks, skipped = blocks[1:], 1
			}
			parts = append(parts, "<h1>"+title+"</h1>")
		}
		recap := p.recapOf(sec.ID)
		if o.Recaps == RecapsBefore && i > 0 {
			if prev := p.recapOf(sections[i-1].ID); prev != "" {
				parts = append(parts, recapBlock(c, true, prev, lang))
				p.stats.Recaps++
			}
		}
		for n, block := range blocks {
			switch block[0] {
			case "p":
				tag := "p"
				if titleLine(block[1]) {
					tag = "h2"
				}
				parts = append(parts, "<"+tag+">"+m.render(block[1], sec.Em[strconv.Itoa(n+skipped)], refs)+"</"+tag+">")
			case "h":
				parts = append(parts, "<h2>"+esc(block[1])+"</h2>")
			default:
				parts = append(parts, `<p class="scene">* * *</p>`)
			}
		}
		switch {
		case recap == "":
		case o.Recaps == RecapsAfter:
			parts = append(parts, recapBlock(c, false, recap, lang))
			p.stats.Recaps++
		case o.Recaps == RecapsTap:
			name := "recap-" + sec.ID
			parts = append(parts, recapLink(c, "back-"+sec.ID, name+".xhtml"))
			taps = append(taps, file{name, xhtml(meta.Title+", Recap",
				recapPage(c, recap, lang, sec.Label, sec.ID+".xhtml", "back-"+sec.ID))})
			p.stats.Recaps++
		}
		used := p.used(m)
		if o.WordList == ListSection && len(used) > 0 {
			parts = append(parts, wordSection(c, used, p.byKey, lang, o))
		}
		for _, k := range used {
			parts = append(parts, wordAside(c, p.ids[k], p.byKey[k], lang, o))
		}
		for _, n := range p.names {
			if m.usedNames[n.Name] {
				p.namesSeen[n.Name] = true
				parts = append(parts, nameAside(c, p.nameIDs[n.Name], n, lang))
			}
		}
		for j, ref := range refs {
			if !ref.done {
				continue
			}
			p.stats.Sentences++
			parts = append(parts, sentenceAside(c, ref.id, shown[j], lang, o))
		}
		files = append(files, file{sec.ID + ".xhtml",
			xhtml(meta.Title+", "+sec.Label, `<section epub:type="chapter">`+strings.Join(parts, "\n")+`</section>`)})
	}
	p.stats.Sections, p.stats.Words, p.stats.Names = len(sections), len(p.everUsed), len(p.namesSeen)

	listed := p.listed()
	if listed != nil {
		var list strings.Builder
		for _, k := range listed {
			list.WriteString(wordLine(p.byKey[k], lang, o))
		}
		files = append(files, file{"words.xhtml", xhtml("Words", `<section class="vocabulary"><h1>Words</h1>`+list.String()+`</section>`)})
	}
	files = append(files, file{"about.xhtml", xhtml("About this edition", `<section class="about">`+p.about()+`</section>`)})

	extra := ""
	if listed != nil {
		extra = `<li><a href="words.xhtml">Words</a></li>`
	}
	nav := "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<!DOCTYPE html>\n" +
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" lang="en" xml:lang="en">` +
		`<head><meta charset="utf-8"/><title>Contents</title></head><body>` +
		`<nav epub:type="toc" id="toc"><h1>Contents</h1><ol><li><a href="title.xhtml">` + esc(meta.Title) + `</a></li>` +
		toc.String() + extra + `<li><a href="about.xhtml">About this edition</a></li></ol></nav>` +
		`<nav epub:type="landmarks" hidden="hidden"><ol>` +
		`<li><a epub:type="cover" href="cover.xhtml">Cover</a></li>` +
		`<li><a epub:type="titlepage" href="title.xhtml">Title</a></li>` +
		`<li><a epub:type="bodymatter" href="` + sections[0].ID + `.xhtml">Begin reading</a></li></ol></nav></body></html>` + "\n"
	files = append(files, file{"nav.xhtml", nav}, file{"style.css", css + underlines(o, "g", "n")})

	slug := meta.Slug
	if slug == "" {
		slug = meta.Title
	}
	cover, ext := b.Cover()
	if cover == nil {
		var err error
		if cover, err = drawCover(meta.Title, meta.Author); err != nil {
			return nil, err
		}
		ext = "png"
	}
	cover, ext, err := portable(cover, ext)
	if err != nil {
		return nil, err
	}
	files = append(files, file{"cover." + ext, string(cover)}, file{"cover.xhtml", xhtml(meta.Title,
		`<section class="cover" epub:type="cover"><img src="cover.`+ext+`" alt="Cover of `+attr(meta.Title)+`"/></section>`)})
	manifest := []string{`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`,
		`<item id="css" href="style.css" media-type="text/css"/>`,
		`<item id="cover-image" href="cover.` + ext + `" media-type="` + mimeOf(ext) + `" properties="cover-image"/>`,
		`<item id="cover" href="cover.xhtml" media-type="application/xhtml+xml"/>`,
		`<item id="title" href="title.xhtml" media-type="application/xhtml+xml"/>`}
	spine := []string{`<itemref idref="cover"/>`, `<itemref idref="title"/>`}
	for _, s := range sections {
		manifest = append(manifest, `<item id="`+s.ID+`" href="`+s.ID+`.xhtml" media-type="application/xhtml+xml"/>`)
		spine = append(spine, `<itemref idref="`+s.ID+`"/>`)
	}
	if listed != nil {
		manifest = append(manifest, `<item id="words" href="words.xhtml" media-type="application/xhtml+xml"/>`)
		spine = append(spine, `<itemref idref="words"/>`)
	}
	manifest = append(manifest, `<item id="about" href="about.xhtml" media-type="application/xhtml+xml"/>`)
	spine = append(spine, `<itemref idref="about"/>`)
	// newest first, so turning the page from a recap only goes back in the story
	for i := len(taps) - 1; i >= 0; i-- {
		t := taps[i]
		files = append(files, file{t.name + ".xhtml", t.body})
		manifest = append(manifest, `<item id="`+t.name+`" href="`+t.name+`.xhtml" media-type="application/xhtml+xml"/>`)
		spine = append(spine, `<itemref idref="`+t.name+`" linear="no"/>`)
	}
	creator := ""
	if meta.Author != "" {
		creator = `<dc:creator>` + esc(meta.Author) + `</dc:creator>`
	}
	opf := "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" +
		`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid" xml:lang="en">` +
		`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` +
		`<dc:identifier id="uid">urn:uuid:` + uuid5("glossa:"+slug) + `</dc:identifier><dc:title>` + esc(meta.Title) + `</dc:title>` + creator +
		`<dc:language>en</dc:language>` + publishing(meta.Info) +
		`<meta property="dcterms:modified">` + o.Now.UTC().Format("2006-01-02T15:04:05Z") + `</meta>` +
		`<meta name="cover" content="cover-image"/></metadata>` +
		`<manifest>` + strings.Join(manifest, "") + `</manifest><spine>` + strings.Join(spine, "") + `</spine>` +
		`<guide><reference type="cover" title="Cover" href="cover.xhtml"/></guide></package>` + "\n"
	const container = "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" +
		`<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">` +
		`<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>` + "\n"

	return pack(append([]file{{"META-INF/container.xml", container}, {"OEBPS/content.opf", opf}}, prefixed(files)...))
}

func mimeOf(ext string) string {
	switch ext {
	case "jpg":
		return "image/jpeg"
	case "svg":
		return "image/svg+xml"
	}
	return "image/" + ext
}

var dateRe = regexp.MustCompile(`^\d{4}(-\d\d(-\d\d(T[0-9:.+\-Z]+)?)?)?$`)

// publishing writes the metadata carried over from the source file.
func publishing(info *importer.Info) string {
	if info == nil {
		return ""
	}
	var b strings.Builder
	add := func(tag, value string) {
		if value != "" {
			b.WriteString(`<dc:` + tag + `>` + esc(value) + `</dc:` + tag + `>`)
		}
	}
	add("publisher", info.Publisher)
	add("description", info.Description)
	add("rights", info.Rights)
	if dateRe.MatchString(info.Date) {
		add("date", info.Date)
	}
	for _, s := range info.Subjects {
		add("subject", s)
	}
	if info.ISBN != "" {
		add("identifier", "urn:isbn:"+info.ISBN)
	}
	if info.Series != "" {
		b.WriteString(`<meta property="belongs-to-collection" id="series">` + esc(info.Series) + `</meta>` +
			`<meta refines="#series" property="collection-type">series</meta>` +
			`<meta name="calibre:series" content="` + attr(info.Series) + `"/>`)
		if info.SeriesIndex != "" {
			b.WriteString(`<meta refines="#series" property="group-position">` + esc(info.SeriesIndex) + `</meta>` +
				`<meta name="calibre:series_index" content="` + attr(info.SeriesIndex) + `"/>`)
		}
	}
	return b.String()
}

func prefixed(files []file) []file {
	for i := range files {
		files[i].name = "OEBPS/" + files[i].name
	}
	return files
}

// writeMimetype adds the entry that must come first, stored and without extra fields.
func writeMimetype(z *zip.Writer) error {
	const mimetype = "application/epub+zip"
	w, err := z.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store,
		CRC32: crc32.ChecksumIEEE([]byte(mimetype)), CompressedSize64: uint64(len(mimetype)), UncompressedSize64: uint64(len(mimetype))})
	if err == nil {
		_, err = w.Write([]byte(mimetype))
	}
	return err
}

// pack zips the files. The mimetype entry comes first, stored, without extra fields.
func pack(files []file) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	if err := writeMimetype(z); err != nil {
		return nil, err
	}
	for _, f := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
