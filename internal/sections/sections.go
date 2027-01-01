// Package sections turns a flat block list into sections: chapters, or size-based parts when
// there are none. Order of preference:
//  1. manual boundaries from overrides.json
//  2. the table of contents of the book, at the level that gives chapter sized pieces
//  3. the largest group of headings whose gaps look like real chapters (numbered groups must
//     count up by one, which discards a table of contents repeating the same headings)
//  4. one chapter per document, when documents open with a title
//  5. size-based chunks at scene breaks and paragraph boundaries
//  6. oversized sections are split and tiny ones merged
package sections

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/text"
)

const numberWordList = "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty"

var numberWords = func() map[string]int {
	m := map[string]int{}
	for i, w := range strings.Fields(numberWordList) {
		m[w] = i
	}
	return m
}()

var (
	kwRe = regexp.MustCompile(`(?i)^(chapter|ch\.?|part|book|section|letter|canto|act|scene)\s+([ivxlcdm]+|\d+|` +
		strings.ReplaceAll(numberWordList, " ", "|") + `)\b(.*)$`)
	specialRe = regexp.MustCompile(`(?i)^(prologue|epilogue|preface|introduction|foreword|afterword|conclusion|interlude|appendix)\b`)
	backRe    = regexp.MustCompile(`(?i)acknowledg|about the author|also by|copyright|bibliograph|^notes?$|^index$|^glossary$|^permissions|` +
		`^tentang penulis|^ucapan terima kasih|^daftar pustaka$|^indeks$|^glosarium$|^catatan([- ](catatan|kaki))?$|` +
		`^bacaan lebih lanjut$|^segera terbit$`)
	romanRe    = regexp.MustCompile(`^[IVXLCDM]{1,7}\.?$`)
	numRe      = regexp.MustCompile(`^\d{1,3}\.?$`)
	numTitleRe = regexp.MustCompile(`^(\d{1,3})[.)]\s+\S`)
)

var romanValues = map[rune]int{'i': 1, 'v': 5, 'x': 10, 'l': 50, 'c': 100, 'd': 500, 'm': 1000}

func romanToInt(s string) (int, bool) {
	r := []rune(strings.ToLower(s))
	if len(r) == 0 {
		return 0, false
	}
	total := 0
	for i, c := range r {
		v, ok := romanValues[c]
		if !ok {
			return 0, false
		}
		if i+1 < len(r) && romanValues[r[i+1]] > v {
			total -= v
		} else {
			total += v
		}
	}
	return total, true
}

// Heading classifies a line that looks like a chapter heading. Number is -1 when unnumbered.
type Heading struct {
	Kind   string
	Number int
}

// HeadingInfo returns the heading group of a line, or false.
func HeadingInfo(line string) (Heading, bool) {
	t := strings.TrimSpace(line)
	words := len(strings.Fields(t))
	if t == "" || words > 12 || len([]rune(t)) > 90 {
		return Heading{}, false
	}
	if m := kwRe.FindStringSubmatch(t); m != nil {
		kw := strings.TrimRight(strings.ToLower(m[1]), ".")
		num := strings.ToLower(m[2])
		val, ok := 0, false
		if n, err := strconv.Atoi(num); err == nil {
			val, ok = n, true
		} else if n, found := numberWords[num]; found {
			val, ok = n, true
		} else {
			val, ok = romanToInt(num)
		}
		if ok {
			return Heading{"kw:" + kw, val}, true
		}
	}
	if specialRe.MatchString(t) && words <= 6 {
		return Heading{"special", -1}, true
	}
	if romanRe.MatchString(t) {
		if v, ok := romanToInt(strings.TrimRight(t, ".")); ok {
			return Heading{"roman", v}, true
		}
	}
	if numRe.MatchString(t) {
		v, _ := strconv.Atoi(strings.TrimRight(t, "."))
		return Heading{"num", v}, true
	}
	if m := numTitleRe.FindStringSubmatch(t); m != nil && !strings.HasSuffix(t, ".") {
		v, _ := strconv.Atoi(m[1])
		return Heading{"numtitle", v}, true
	}
	letters, upper := 0, 0
	for _, c := range t {
		if unicode.IsLetter(c) {
			letters++
			if unicode.IsUpper(c) {
				upper++
			}
		}
	}
	if words >= 2 && words <= 8 && letters > 0 && float64(upper)/float64(letters) > 0.9 &&
		!strings.ContainsRune(".,;:", rune(t[len(t)-1])) {
		return Heading{"caps", -1}, true
	}
	return Heading{}, false
}

func blockWords(b importer.Block) int {
	if b.T == "p" || b.T == "h" {
		return text.CountWords(b.X)
	}
	return 0
}

func totalWords(blocks []importer.Block) int {
	n := 0
	for _, b := range blocks {
		n += blockWords(b)
	}
	return n
}

type candidate struct{ index, number int }

type groupKey struct {
	kind  string
	level int // HTML heading level when kind is "h"
}

// runs splits numbered candidates where each value is the previous one plus 1, or plus 2 for one missing.
func runs(items []candidate) [][]candidate {
	var out [][]candidate
	var cur []candidate
	for _, it := range items {
		if len(cur) > 0 && it.number >= 0 && cur[len(cur)-1].number >= 0 {
			d := it.number - cur[len(cur)-1].number
			if d == 1 || d == 2 {
				cur = append(cur, it)
				continue
			}
		}
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur = []candidate{it}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func median(v []int) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	if n := len(s); n%2 == 0 {
		return float64(s[n/2-1]+s[n/2]) / 2
	}
	return float64(s[len(s)/2])
}

func findHeadingGroup(blocks []importer.Block) (groupKey, []int, bool) {
	const minGap, maxGap = 60, 25000
	groups := map[groupKey][]candidate{}
	var order []groupKey
	add := func(k groupKey, c candidate) {
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], c)
	}
	for i, b := range blocks {
		switch b.T {
		case "h":
			add(groupKey{"h", b.Level}, candidate{i, -1})
		case "p":
			if h, ok := HeadingInfo(b.X); ok {
				add(groupKey{kind: h.Kind}, candidate{i, h.Number})
			}
		}
	}
	var bestKey groupKey
	var bestIdx []int
	var best []int // score: strong kind, count, is html, first index
	for _, key := range order {
		items := groups[key]
		kind, _, _ := strings.Cut(key.kind, ":")
		strong := 0
		switch kind {
		case "kw", "roman", "num", "numtitle", "h":
			strong = 1
		}
		list := [][]candidate{items}
		if items[0].number >= 0 {
			list = runs(items)
		}
		for _, run := range list {
			if len(run) < 3 {
				continue
			}
			idx := make([]int, len(run))
			for i, c := range run {
				idx[i] = c.index
			}
			gaps := make([]int, len(idx))
			for n, i := range idx {
				j := len(blocks)
				if n+1 < len(idx) {
					j = idx[n+1]
				}
				gaps[n] = totalWords(blocks[i+1 : j])
			}
			if m := median(gaps); m < minGap || m > maxGap {
				continue
			}
			isHTML := 0
			if key.kind == "h" {
				isHTML = 1
			}
			score := []int{strong, len(idx), isHTML, idx[0]}
			if best == nil || slices.Compare(score, best) > 0 {
				best, bestKey, bestIdx = score, key, idx
			}
		}
	}
	return bestKey, bestIdx, best != nil
}

func splitBlocks(blocks []importer.Block, target int) [][]importer.Block {
	total := totalWords(blocks)
	k := max(2, int(math.RoundToEven(float64(total)/float64(target))))
	cum := make([]int, len(blocks))
	running := 0
	for i, b := range blocks {
		cum[i] = running
		running += blockWords(b)
	}
	var cuts []int
	for j := 1; j < k; j++ {
		ideal := float64(total) * float64(j) / float64(k)
		window := float64(target) * 0.25
		lo := 1
		if len(cuts) > 0 {
			lo = cuts[len(cuts)-1] + 1
		}
		dist := func(i int) float64 { return math.Abs(float64(cum[i]) - ideal) }
		var cands []int
		for i := lo; i < len(blocks); i++ {
			if dist(i) <= window {
				cands = append(cands, i)
			}
		}
		if len(cands) == 0 {
			if lo >= len(blocks) {
				continue
			}
			near := lo
			for i := lo + 1; i < len(blocks); i++ {
				if dist(i) < dist(near) {
					near = i
				}
			}
			cands = []int{near}
		}
		rank := func(i int) int {
			if blocks[i-1].T == "br" || blocks[i].T == "h" {
				return 0
			}
			return 1
		}
		pick := cands[0]
		for _, i := range cands[1:] {
			if rank(i) < rank(pick) || (rank(i) == rank(pick) && dist(i) < dist(pick)) {
				pick = i
			}
		}
		cuts = append(cuts, pick)
	}
	var parts [][]importer.Block
	last := 0
	for _, c := range cuts {
		parts = append(parts, blocks[last:c])
		last = c
	}
	parts = append(parts, blocks[last:])
	return slices.DeleteFunc(parts, func(p []importer.Block) bool { return totalWords(p) == 0 })
}

func trim(b []importer.Block) []importer.Block {
	for len(b) > 0 && b[0].T == "br" {
		b = b[1:]
	}
	for len(b) > 0 && b[len(b)-1].T == "br" {
		b = b[:len(b)-1]
	}
	return b
}

type raw struct {
	label, kind string
	blocks      []importer.Block
}

var (
	listLabelRe = regexp.MustCompile(`(?i)^(table of )?contents\.?$|^(list of )?illustrations\.?$`)
	bylineRe    = regexp.MustCompile(`^(by|BY|By)\s+\p{Lu}`)
)

func entryKey(s string) string {
	return strings.TrimRight(strings.ToLower(text.Collapse(s)), " .:")
}

// dropContents removes tables of contents, which would otherwise be sent to the model and read
// as part of a chapter: runs of three or more lines that repeat the labels of sections, list
// pages, and title page headings.
func dropContents(list []raw, report *book.Report) []raw {
	labels := map[string]bool{}
	for _, s := range list {
		if s.kind == "chapter" {
			labels[entryKey(s.label)] = true
		}
	}
	var out []raw
	for _, s := range list {
		var unknown string // a contents entry that no section carries: the name of this one
		start, last, hits := -1, -1, 0
		cut := func() {
			if hits >= 3 {
				for _, b := range s.blocks[start : last+1] {
					report.DroppedWords += blockWords(b)
					if k := entryKey(b.X); unknown == "" && b.T != "br" && !labels[k] {
						unknown = b.X
					}
				}
				s.blocks = slices.Delete(slices.Clone(s.blocks), start, last+1)
			}
			start, last, hits = -1, -1, 0
		}
		for i := 0; i < len(s.blocks); i++ {
			b := s.blocks[i]
			short := b.T != "br" && text.CountWords(b.X) <= 12
			switch {
			case short && labels[entryKey(b.X)] && entryKey(b.X) != entryKey(s.label):
				if start < 0 {
					// one unmatched entry right before the first match belongs to the list too
					start = i
					if i > 0 && s.blocks[i-1].T == "p" && text.CountWords(s.blocks[i-1].X) <= 6 &&
						!strings.ContainsAny(s.blocks[i-1].X, ".,!?\"”") {
						start = i - 1
					}
				}
				last, hits = i, hits+1
			case start >= 0 && short && i-last <= 2:
			case start >= 0:
				n := len(s.blocks)
				cut()
				i -= n - len(s.blocks)
			}
		}
		cut()
		s.blocks = trim(s.blocks)
		listing := listLabelRe.MatchString(s.label)
		if listing || bylineRe.MatchString(s.label) {
			var sizes []int
			for _, b := range s.blocks {
				if b.T != "br" {
					sizes = append(sizes, blockWords(b))
				}
			}
			if totalWords(s.blocks) < 300 || listing && median(sizes) <= 8 {
				report.DroppedWords += totalWords(s.blocks)
				report.Notes = append(report.Notes, "dropped front matter: "+s.label)
				continue
			}
			if unknown != "" {
				s.label = unknown
			} else {
				s.label = "Opening"
			}
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return list
	}
	return out
}

var chapterInRe = regexp.MustCompile(`(?i)\b(chapter|letter)\s+([ivxlc]+|\d+)\b.*$`)

// numberedOnly handles HTML headings where most name a chapter but some are picture captions:
// only the chapter headings start sections, and their label starts at the word "Chapter".
func numberedOnly(blocks []importer.Block, idx []int) ([]int, map[int]string) {
	labels := map[int]string{}
	var keep []int
	for _, i := range idx {
		t := strings.TrimSpace(blocks[i].X)
		switch m := chapterInRe.FindString(t); {
		case m != "":
			labels[i] = m
			keep = append(keep, i)
		case specialRe.MatchString(t):
			keep = append(keep, i)
		}
	}
	if len(labels)*10 < len(idx)*6 {
		return idx, nil
	}
	return keep, labels
}

// minWords is the size under which a piece joins its neighbour.
const minWords = 120

// Options for splitting. Zero values use the defaults.
type Options struct {
	Target     int // preferred words per section
	Boundaries []importer.Boundary
	Contents   []importer.Chapter
}

// Detect splits blocks into sections and reports how.
func Detect(blocks []importer.Block, o Options) ([]book.Section, book.Report, error) {
	target := o.Target
	if target <= 0 {
		target = 3000
	}
	maxWords := int(float64(target) * 1.7)
	report := book.Report{Notes: []string{}, Skipped: []importer.Skipped{}}
	var list []raw
	var lead []importer.Block
	key, idx, headed := findHeadingGroup(blocks)
	// headings that begin only deep into the book belong to one part of it
	headed = headed && totalWords(blocks[:idx[0]])*4 <= totalWords(blocks)
	toc, listed := fromContents(blocks, o.Contents, target)
	files, filed := fromFiles(blocks, target)

	if len(o.Boundaries) > 0 {
		type mark struct {
			index int
			label string
			keep  bool
		}
		var marks []mark
		for _, bd := range o.Boundaries {
			idx := slices.IndexFunc(blocks, func(b importer.Block) bool {
				return strings.HasPrefix(strings.ReplaceAll(b.X, "\n", " "), bd.Anchor)
			})
			if idx < 0 || bd.Anchor == "" {
				return nil, report, fmt.Errorf("overrides.json: anchor not found: %q", text.Prefix(bd.Anchor, 50))
			}
			label := bd.Label
			if label == "" {
				label = text.Prefix(bd.Anchor, 40)
			}
			marks = append(marks, mark{idx, label, bd.KeepHeading})
		}
		slices.SortStableFunc(marks, func(a, b mark) int { return a.index - b.index })
		report.Method = "manual boundaries"
		for n, m := range marks {
			end := len(blocks)
			if n+1 < len(marks) {
				end = marks[n+1].index
			}
			start := m.index
			if !m.keep {
				start++
			}
			list = append(list, raw{m.label, "chapter", blocks[min(start, end):end]})
		}
		lead = blocks[:marks[0].index]
	} else if listed && (!headed || toc.typical <= 2*target) {
		// a table of contents of parts only is coarser than the chapter headings
		report.Method = "table of contents"
		list, lead = toc.list, toc.lead
		report.DroppedWords += toc.dropped
	} else if headed {
		name := key.kind
		if key.kind == "h" {
			name = fmt.Sprintf("html h%d", key.level)
		}
		report.Method = fmt.Sprintf("headings (%s)", name)
		var chapterLabels map[int]string
		if key.kind == "h" {
			idx, chapterLabels = numberedOnly(blocks, idx)
		}
		for n, i := range idx {
			end := len(blocks)
			if n+1 < len(idx) {
				end = idx[n+1]
			}
			label := chapterLabels[i]
			if label == "" {
				label = blocks[i].X
			}
			label = strings.TrimRight(strings.TrimSpace(label), ".")
			list = append(list, raw{label, "chapter", blocks[i+1 : end]})
		}
		lead = blocks[:idx[0]]
	} else if filed {
		report.Method = "one chapter per file"
		list, lead = files.list, files.lead
		report.DroppedWords += files.dropped
	} else {
		report.Method = "size-based (no chapter headings found)"
		list = append(list, raw{"Part", "chunk", blocks})
	}

	if n := totalWords(lead); n >= 300 {
		list = append([]raw{{"Opening", "front", lead}}, list...)
	} else {
		report.DroppedWords += n
	}
	for len(list) > 0 && list[len(list)-1].kind == "chapter" && backRe.MatchString(list[len(list)-1].label) {
		last := list[len(list)-1]
		report.DroppedWords += totalWords(last.blocks)
		report.Notes = append(report.Notes, "dropped back matter: "+last.label)
		list = list[:len(list)-1]
	}

	if len(o.Boundaries) == 0 {
		list = dropContents(list, &report)
	}

	var split []raw
	for _, s := range list {
		s.blocks = trim(s.blocks)
		if totalWords(s.blocks) <= maxWords {
			split = append(split, s)
			continue
		}
		parts := splitBlocks(s.blocks, target)
		for n, part := range parts {
			label, kind := fmt.Sprintf("%s (%d/%d)", s.label, n+1, len(parts)), "split"
			if s.kind == "chunk" {
				label, kind = fmt.Sprintf("Part %d", n+1), "chunk"
			}
			split = append(split, raw{label, kind, trim(part)})
		}
	}

	var merged []raw
	join := func(a, b []importer.Block) []importer.Block {
		return append(append(slices.Clone(a), importer.Block{T: "br"}), b...)
	}
	for _, s := range split {
		w := totalWords(s.blocks)
		if len(merged) > 0 && w < minWords && s.kind != "front" {
			merged[len(merged)-1].blocks = join(merged[len(merged)-1].blocks, s.blocks)
			report.Notes = append(report.Notes, fmt.Sprintf("merged tiny section %q (%d words) into previous", s.label, w))
		} else {
			merged = append(merged, s)
		}
	}
	if len(merged) >= 2 && totalWords(merged[0].blocks) < minWords {
		// the tiny one joins the chapter after it, which keeps its name
		merged[1].blocks = join(merged[0].blocks, merged[1].blocks)
		merged = merged[1:]
	}

	var out []book.Section
	for n, s := range merged {
		bl := trim(s.blocks)
		first := ""
		for _, b := range bl {
			if b.T == "p" {
				first = strings.ReplaceAll(b.X, "\n", " ")
				break
			}
		}
		sec := book.Section{
			ID: fmt.Sprintf("s%03d", n+1), Label: s.label, Kind: s.kind, Words: totalWords(bl),
			Anchor: text.SHA1Hex(text.Prefix(first, 200))[:12], Blocks: make([]book.Block, len(bl)),
		}
		for i, b := range bl {
			sec.Blocks[i] = book.Block{b.T, b.X}
			if len(b.Em) > 0 {
				if sec.Em == nil {
					sec.Em = map[string][]importer.Span{}
				}
				sec.Em[strconv.Itoa(i)] = b.Em
			}
		}
		out = append(out, sec)
	}
	if len(out) == 0 {
		return nil, report, errors.New("no sections found")
	}
	return out, report, nil
}
