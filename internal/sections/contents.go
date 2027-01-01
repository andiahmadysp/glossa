package sections

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/text"
)

var frontRe = regexp.MustCompile(`(?i)^(cover|sampul|title( page)?|halaman judul|half ?title|copyright.*|hak cipta|` +
	`(table of )?contents|daftar isi|dedication|persembahan|also by.*)$`)

type contentsPlan struct {
	list    []raw
	lead    []importer.Block
	typical int // size of the piece the middle word of the book sits in
	dropped int
}

// typical is the median size weighted by words. A plain median would be pulled down by the many
// short appendices of a book whose text sits in a few very long parts.
func typical(sizes []int) int {
	sorted := slices.Sorted(slices.Values(sizes))
	total := 0
	for _, s := range sorted {
		total += s
	}
	seen := 0
	for _, s := range sorted {
		if seen += s; seen*2 >= total {
			return s
		}
	}
	return 0
}

// fromContents cuts the book where its table of contents says, at the level whose pieces are
// closest to the wanted size. It reports false when the table does not describe the book: fewer
// than three places, a long stretch before the first, or one piece holding most of the text.
func fromContents(blocks []importer.Block, contents []importer.Chapter, target int) (contentsPlan, bool) {
	deepest := 0
	for _, c := range contents {
		deepest = max(deepest, c.Depth)
	}
	total := totalWords(blocks)
	var best contentsPlan
	score := math.Inf(1)
	for depth := 1; depth <= deepest; depth++ {
		var marks []importer.Chapter
		for _, c := range contents {
			if c.Depth > depth {
				continue
			}
			// of entries starting at the same place, such as a part and its first chapter,
			// the last is the most specific
			if n := len(marks); n > 0 && marks[n-1].Block == c.Block {
				marks[n-1] = c
				continue
			}
			marks = append(marks, c)
		}
		if len(marks) < 3 || totalWords(blocks[:marks[0].Block])*5 > total {
			continue
		}
		plan := contentsPlan{lead: blocks[:marks[0].Block]}
		var sizes []int
		var intro []importer.Block // the few lines that open a chapter, before its first part
		longest := 0
		for i, m := range marks {
			end := len(blocks)
			if i+1 < len(marks) {
				end = marks[i+1].Block
			}
			piece := blocks[m.Block:end]
			words := totalWords(piece)
			if frontRe.MatchString(entryKey(m.Label)) && words < 1500 {
				plan.dropped += words
				continue
			}
			if piece = afterTitle(piece, m.Label); totalWords(piece) == 0 {
				continue
			}
			if totalWords(piece) < minWords && i+1 < len(marks) && marks[i+1].Depth > m.Depth {
				intro = piece
				continue
			}
			if intro != nil {
				piece, intro = slices.Concat(intro, []importer.Block{{T: "br"}}, piece), nil
			}
			plan.list = append(plan.list, raw{strings.TrimRight(m.Label, "."), "chapter", piece})
			sizes = append(sizes, totalWords(piece))
			longest = max(longest, words)
		}
		if intro != nil && len(plan.list) > 0 { // nothing came after it to join
			last := &plan.list[len(plan.list)-1]
			last.blocks = slices.Concat(last.blocks, []importer.Block{{T: "br"}}, intro)
		}
		if len(sizes) < 3 || longest*5 > total*2 {
			continue
		}
		plan.typical = typical(sizes)
		if s := math.Abs(math.Log(float64(plan.typical) / float64(target))); s < score {
			best, score = plan, s
		}
	}
	if math.IsInf(score, 1) {
		return best, false
	}
	// books of short entries, such as collections of tips, are read several at a time
	if best.typical < target/8 {
		best.list, best.typical = group(best.list, target), target
	}
	return best, true
}

// afterTitle leaves out the lines that only repeat the name of the chapter.
func afterTitle(piece []importer.Block, label string) []importer.Block {
	key := entryKey(label)
	for len(piece) > 0 {
		b := piece[0]
		line := entryKey(b.X)
		repeats := line == key ||
			b.T == "h" && line != "" && text.CountWords(b.X) <= 12 && (strings.Contains(key, line) || strings.Contains(line, key))
		if b.T != "br" && !repeats {
			break
		}
		piece = piece[1:]
	}
	return piece
}

// group joins neighbouring pieces until they reach about the wanted size.
func group(list []raw, target int) []raw {
	var out []raw
	var first string
	count, words := 0, 0
	for _, s := range list {
		w := totalWords(s.blocks)
		if count > 0 && words+w <= target {
			last := &out[len(out)-1]
			last.blocks = slices.Concat(last.blocks, []importer.Block{{T: "br"}, {T: "h", X: s.label, Level: 3}}, s.blocks)
			count, words = count+1, words+w
			last.label = fmt.Sprintf("%s (+%d more)", first, count-1)
			continue
		}
		out = append(out, s)
		first, count, words = s.label, 1, w
	}
	return out
}
