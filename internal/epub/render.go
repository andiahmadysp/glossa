package epub

import (
	"fmt"
	"slices"
	"strings"

	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/importer"
)

// esc escapes text content and drops characters XML does not allow.
func esc(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r < 0x20 && r != '\t' && r != '\n' && r != '\r', r == 0xfffe, r == 0xffff:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func attr(s string) string { return strings.ReplaceAll(esc(s), `"`, "&quot;") }

type link struct {
	start, end  int
	class, href string
}

// paragraph is one block being rendered.
type paragraph struct {
	runes  []rune
	italic []bool
}

func newParagraph(s string, em []importer.Span) paragraph {
	p := paragraph{runes: []rune(s)}
	p.italic = make([]bool, len(p.runes))
	for _, span := range em {
		for i := max(0, span[0]); i < min(span[1], len(p.runes)); i++ {
			p.italic[i] = true
		}
	}
	return p
}

// text writes runes [from, to) with italics and line breaks.
func (p paragraph) text(b *strings.Builder, from, to int) {
	for i := from; i < to; {
		if p.runes[i] == '\n' {
			b.WriteString("<br/>")
			i++
			continue
		}
		j := i + 1
		for j < to && p.runes[j] != '\n' && p.italic[j] == p.italic[i] {
			j++
		}
		s := esc(string(p.runes[i:j]))
		if p.italic[i] {
			s = "<em>" + s + "</em>"
		}
		b.WriteString(s)
		i = j
	}
}

// segment is a stretch of a paragraph, or a sentence marker when marker is not empty.
type segment struct {
	start, end int
	marker     string
}

type sentenceRef struct {
	quote, id string
	done      bool
}

// split places a marker after the first occurrence of each sentence that has not been placed yet.
func split(p paragraph, sentences []*sentenceRef) []segment {
	segs := []segment{{start: 0, end: len(p.runes)}}
	for _, s := range sentences {
		if s.done || s.quote == "" {
			continue
		}
		for i, seg := range segs {
			if seg.marker != "" {
				continue
			}
			part := string(p.runes[seg.start:seg.end])
			at := strings.Index(part, s.quote)
			if at < 0 {
				continue
			}
			from := seg.start + len([]rune(part[:at]))
			to := from + len([]rune(s.quote))
			segs = slices.Replace(segs, i, i+1,
				segment{start: seg.start, end: from}, segment{start: from, end: to},
				segment{marker: s.id}, segment{start: to, end: seg.end})
			s.done = true
			break
		}
	}
	return segs
}

// marks is everything a section can underline.
type marks struct {
	words   *glossary.Matcher
	names   *glossary.Matcher
	wordIDs map[string]string
	nameIDs map[string]string

	used      map[string]bool
	usedNames map[string]bool // each name is marked at its first occurrence only
	firstOnly bool            // each word too
}

func (m *marks) links(runes []rune, offset int) []link {
	var out []link
	for _, w := range m.words.Find(runes) {
		if m.firstOnly && m.used[w.Key] {
			continue
		}
		m.used[w.Key] = true
		out = append(out, link{offset + w.Start, offset + w.End, "g", m.wordIDs[w.Key]})
	}
	if m.names == nil {
		return out
	}
	words := len(out)
	for _, n := range m.names.Find(runes) {
		if m.usedNames[n.Key] {
			continue
		}
		start, end := offset+n.Start, offset+n.End
		overlaps := slices.ContainsFunc(out[:words], func(l link) bool { return start < l.end && l.start < end })
		if !overlaps {
			m.usedNames[n.Key] = true
			out = append(out, link{start, end, "n", m.nameIDs[n.Key]})
		}
	}
	slices.SortFunc(out, func(a, b link) int { return a.start - b.start })
	return out
}

// note is one thing to add to a paragraph: a link over the runes [start, end), or, when class
// is "s", a sentence marker at start.
type note = link

// find lists the notes of a paragraph in reading order.
func (m *marks) find(p paragraph, sentences []*sentenceRef) []note {
	var out []note
	at := 0
	for _, seg := range split(p, sentences) {
		if seg.marker != "" {
			out = append(out, note{at, at, "s", seg.marker})
			continue
		}
		out = append(out, m.links(p.runes[seg.start:seg.end], seg.start)...)
		at = seg.end
	}
	return out
}

func (m *marks) render(s string, em []importer.Span, sentences []*sentenceRef) string {
	p := newParagraph(s, em)
	var b strings.Builder
	at := 0
	for _, n := range m.find(p, sentences) {
		p.text(&b, at, n.start)
		fmt.Fprintf(&b, `<a class="%s" epub:type="noteref" href="#%s">`, n.class, n.href)
		if n.class == "s" {
			b.WriteString("°")
		} else {
			p.text(&b, n.start, n.end)
		}
		b.WriteString("</a>")
		at = n.end
	}
	p.text(&b, at, len(p.runes))
	return b.String()
}
