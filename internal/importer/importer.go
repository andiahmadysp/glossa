// Package importer reads an EPUB or TXT file into a flat list of blocks.
//
// EPUB reading order comes from the OPF spine; the table of contents is only advisory.
// TXT handles one-paragraph-per-line and hard-wrapped files and strips Project Gutenberg boilerplate.
package importer

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// Span is a range of runes, [start, end).
type Span [2]int

// Block is a paragraph ("p"), a heading ("h") or a scene break ("br").
// Line breaks inside a paragraph are kept as "\n". Em lists the italic ranges of X.
type Block struct {
	T     string
	X     string
	Level int
	Src   string
	Em    []Span
	Loc   *Loc // where the block sits in an EPUB, nil otherwise
}

// Range is a character's place in its source document, in bytes. Start is -1 when it has none.
type Range struct {
	Start, End int
	Link       bool // inside an <a>, where another link cannot go
}

// Element is a tag around a block. End is past its closing tag, 0 when it is never closed.
type Element struct {
	Tag        string
	Start, End int
}

// Loc says where a block came from.
type Loc struct {
	Doc   string     // path of the document inside the EPUB
	Runes []Range    // one per character of X
	Chain []*Element // the open elements, outermost first
}

// Info is the publishing metadata of a source file.
type Info struct {
	Publisher   string   `json:"publisher,omitempty"`
	Description string   `json:"description,omitempty"`
	Date        string   `json:"date,omitempty"`
	Rights      string   `json:"rights,omitempty"`
	ISBN        string   `json:"isbn,omitempty"`
	Subjects    []string `json:"subjects,omitempty"`
	Series      string   `json:"series,omitempty"`
	SeriesIndex string   `json:"series_index,omitempty"`
}

// Boundary is a manual section start from overrides.json.
type Boundary struct {
	Anchor      string `json:"anchor"`
	Label       string `json:"label,omitempty"`
	KeepHeading bool   `json:"keep_heading,omitempty"`
}

// Overrides are optional manual fixes kept next to a book.
type Overrides struct {
	KeepFiles  []string   `json:"keep_files,omitempty"`
	SkipFiles  []string   `json:"skip_files,omitempty"`
	Boundaries []Boundary `json:"boundaries,omitempty"`
}

// Skipped names a file left out of the import and why.
type Skipped [2]string

// Book is the raw content of an imported file.
type Book struct {
	Title    string
	Author   string
	Blocks   []Block
	Skipped  []Skipped
	Cover    []byte
	CoverExt string // "jpg", "png", "gif", "webp" or "svg"
	CoverID  string // id of the cover in the package file of an EPUB
	Info     Info
	Contents []Chapter // table of contents, in reading order
}

// Load reads an .epub, .txt, .text or .md file.
func Load(path string, o Overrides) (Book, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".epub":
		return LoadEPUB(path, o)
	case ".txt", ".text", ".md":
		return LoadTXT(path)
	default:
		return Book{}, fmt.Errorf("unsupported file type %q. Use .epub or .txt", ext)
	}
}

// Markers used while text is being collected. All are private use code points.
const (
	emOpen    = '\ue000'
	emClose   = '\ue001'
	breakMark = '\ue002' // a <br>; source newlines are ordinary spaces
)

// normalize collapses whitespace, keeps line breaks when asked, and turns italic markers into spans.
func normalize(raw string, keepBreaks bool) (string, []Span) {
	s, spans, _ := normalizeRunes([]rune(raw), keepBreaks)
	return s, spans
}

// normalizeRunes is normalize that also says which input character each output character
// came from, -1 for the spaces and line breaks it writes itself.
func normalizeRunes(raw []rune, keepBreaks bool) (string, []Span, []int) {
	var out []rune
	var index []int
	var spans []Span
	depth, start := 0, -1
	space, br := false, false
	closeSpan := func() {
		if start >= 0 && len(out) > start {
			if n := len(spans); n > 0 && spans[n-1][1] >= start-1 {
				spans[n-1][1] = len(out)
			} else {
				spans = append(spans, Span{start, len(out)})
			}
		}
		start = -1
	}
	for i, r := range raw {
		switch {
		case r == emOpen:
			depth++
		case r == emClose:
			if depth > 0 {
				depth--
				if depth == 0 {
					closeSpan()
				}
			}
		case unicode.IsSpace(r) || r == breakMark:
			if r == breakMark && keepBreaks {
				br = true
			} else {
				space = true
			}
		case unicode.IsControl(r):
		default:
			if len(out) > 0 && br {
				out, index = append(out, '\n'), append(index, -1)
			} else if len(out) > 0 && space {
				out, index = append(out, ' '), append(index, -1)
			}
			space, br = false, false
			if depth > 0 && start < 0 {
				start = len(out)
			}
			out, index = append(out, r), append(index, i)
		}
	}
	closeSpan()
	return string(out), spans, index
}
