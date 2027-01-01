package sections

import (
	"regexp"
	"slices"
	"strings"

	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/text"
)

var legalRe = regexp.MustCompile(`(?i)all rights reserved|hak cipta dilindungi|\bisbn\b`)

// titleOf returns the first line of a document when it reads like a title.
func titleOf(doc []importer.Block) string {
	for _, b := range doc {
		if b.T == "br" {
			continue
		}
		line := text.Collapse(strings.ReplaceAll(b.X, "\n", " "))
		if line == "" || text.CountWords(line) > 10 || len([]rune(line)) > 80 || strings.ContainsAny(line[len(line)-1:], `.,;:"`) {
			return ""
		}
		return line
	}
	return ""
}

// fromFiles takes every document that opens with a title as a chapter, for books with neither a
// usable table of contents nor headings. It reports false when the documents are not chapters.
func fromFiles(blocks []importer.Block, target int) (contentsPlan, bool) {
	var plan contentsPlan
	total := totalWords(blocks)
	titles := map[string]bool{}
	for start := 0; start < len(blocks); {
		end := start + 1
		for end < len(blocks) && (blocks[end].Src == blocks[start].Src || blocks[end].Src == "") {
			end++
		}
		doc := blocks[start:end]
		start = end
		words := totalWords(doc)
		if words < 600 && slices.ContainsFunc(doc, func(b importer.Block) bool { return legalRe.MatchString(b.X) }) {
			plan.dropped += words
			continue
		}
		title := titleOf(doc)
		switch {
		case title != "" && frontRe.MatchString(entryKey(title)) && words < 1500:
			plan.dropped += words
		case title != "":
			titles[entryKey(title)] = true
			plan.list = append(plan.list, raw{strings.TrimRight(title, "."), "chapter", afterTitle(doc, title)})
		case len(plan.list) > 0: // a chapter that runs on into the next file
			last := &plan.list[len(plan.list)-1]
			last.blocks = slices.Concat(last.blocks, doc)
		default:
			plan.lead = slices.Concat(plan.lead, doc)
		}
	}
	plan.list = slices.DeleteFunc(plan.list, func(s raw) bool { return totalWords(s.blocks) == 0 })
	var sizes []int
	longest := 0
	for _, s := range plan.list {
		sizes = append(sizes, totalWords(s.blocks))
		longest = max(longest, totalWords(s.blocks))
	}
	// the same line on every file is a running head, not a title
	if len(sizes) < 3 || len(titles)*5 < len(sizes)*4 || totalWords(plan.lead)*5 > total || longest*5 > total*2 {
		return plan, false
	}
	plan.typical = typical(sizes)
	return plan, plan.typical >= target/8 && plan.typical <= 2*target
}
