package importer

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/andiahmadysp/glossa/internal/text"
)

var (
	gutStart  = regexp.MustCompile(`(?i)^\*\*\*\s*START OF (?:THE|THIS) PROJECT GUTENBERG.*$`)
	gutEnd    = regexp.MustCompile(`(?i)^\*\*\*\s*END OF (?:THE|THIS) PROJECT GUTENBERG.*$`)
	junkParen = regexp.MustCompile(`(?i)z-?lib|1lib|libgen|library|anna|archive|pdf|epub|mobi`)
	parenRe   = regexp.MustCompile(`\(([^)]*)\)`)
	italicRe  = regexp.MustCompile(`(^|[^\p{L}\p{N}_])_([^_\s](?:[^_]*[^_\s])?)_($|[^\p{L}\p{N}_])`) // Gutenberg _italics_
	gutField  = regexp.MustCompile(`^(Title|Author):\s*(.*)$`)
)

func guessTitleAuthor(file string) (string, string) {
	base := filepath.Base(file)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	title := strings.Trim(parenRe.ReplaceAllString(stem, ""), " -_.")
	author := ""
	for _, m := range parenRe.FindAllStringSubmatch(stem, -1) {
		if !junkParen.MatchString(m[1]) {
			author = strings.TrimSpace(m[1])
			break
		}
	}
	if title == "" {
		title = stem
	}
	return title, author
}

// gutenbergHeader reads the title and author that precede the start marker. A long value
// continues on indented lines.
func gutenbergHeader(lines []string) (title, author string) {
	var into *string
	for _, l := range lines {
		if m := gutField.FindStringSubmatch(strings.TrimRight(l, " \t")); m != nil {
			if into = &title; m[1] == "Author" {
				into = &author
			}
			*into = m[2]
			continue
		}
		if into != nil && (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && strings.TrimSpace(l) != "" {
			*into += " " + strings.TrimSpace(l)
		} else {
			into = nil
		}
	}
	return text.Collapse(title), text.Collapse(author)
}

// LoadTXT reads a plain text book.
func LoadTXT(file string) (Book, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Book{}, err
	}
	raw := strings.TrimPrefix(Decode(data), "\ufeff")
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(raw, "\n")
	start, end := -1, -1
	for i, l := range lines {
		s := strings.TrimSpace(l)
		if start < 0 && gutStart.MatchString(s) {
			start = i
		}
		if end < 0 && gutEnd.MatchString(s) {
			end = i
		}
	}
	title, author := guessTitleAuthor(file)
	if start >= 0 {
		t, a := gutenbergHeader(lines[:start])
		if t != "" {
			title = t
		}
		if a != "" {
			author = a
		}
		if end > start {
			lines = lines[start+1 : end]
		} else {
			lines = lines[start+1:]
		}
	}
	var nonempty []string
	var lens []int
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			nonempty = append(nonempty, s)
			lens = append(lens, utf8.RuneCountInString(s))
		}
	}
	blankRatio := 1 - float64(len(nonempty))/float64(max(1, len(lines)))
	slices.Sort(lens)
	medianLen := 0
	if len(lens) > 0 {
		medianLen = lens[len(lens)/2]
	}
	var paragraphs []string
	if blankRatio < 0.02 { // no blank lines: one paragraph per line
		paragraphs = nonempty
	} else {
		var group []string
		for _, l := range append(lines, "") {
			if s := strings.TrimSpace(l); s != "" {
				group = append(group, s)
			} else if len(group) > 0 {
				if len(group) == 1 || medianLen > 150 {
					paragraphs = append(paragraphs, group...)
				} else {
					paragraphs = append(paragraphs, unwrap(group))
				}
				group = nil
			}
		}
	}
	var blocks []Block
	for _, p := range paragraphs {
		p = text.Collapse(p)
		if sceneRe.MatchString(p) {
			blocks = append(blocks, Block{T: "br"})
		} else {
			const marked = "${1}\ue000${2}\ue001${3}"
			// twice: two italic words in a row share the space between them
			x, em := normalize(italicRe.ReplaceAllString(italicRe.ReplaceAllString(p, marked), marked), false)
			blocks = append(blocks, Block{T: "p", X: x, Em: em})
		}
	}
	return Book{Title: title, Author: author, Blocks: blocks}, nil
}

// unwrap joins hard wrapped lines, repairing words split with a hyphen.
func unwrap(group []string) string {
	out := group[0]
	for _, line := range group[1:] {
		first, _ := utf8.DecodeRuneInString(line)
		if strings.HasSuffix(out, "-") && unicode.IsLower(first) {
			out = strings.TrimSuffix(out, "-") + line
		} else {
			out += " " + line
		}
	}
	return out
}
