// Package book is the on-disk library: one folder per book, plain JSON and Markdown.
//
//	<book>/
//	  meta.json        title, author, target language
//	  sections.json    {"sections": [...], "report": {...}}
//	  state.json       per section status and the running "story so far"
//	  glossary.json    {"words": [...], "sentences": [...]}
//	  notes.md         names and terms that keep every session consistent
//	  names.json       names with the section that introduced them
//	  recaps/sNNN.md   one recap per section
//	  overrides.json   optional manual fixes for import
//	  out/             built EPUBs
//
// The layout is compatible with glossa 0.2 (Python).
package book

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/andiahmadysp/glossa/internal/importer"
	"github.com/andiahmadysp/glossa/internal/text"
)

// Block is stored as ["p", "text"].
type Block [2]string

// Section is one unit of work and one chapter of the output.
type Section struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Kind   string  `json:"kind"`
	Words  int     `json:"words"`
	Anchor string  `json:"anchor"`
	Blocks []Block `json:"blocks"`
	// Em holds the italic rune ranges of a block, keyed by block index.
	Em map[string][]importer.Span `json:"em,omitempty"`
}

// Text is the section as the model sees it.
func (s Section) Text() string {
	out := make([]string, 0, len(s.Blocks))
	for _, b := range s.Blocks {
		switch b[0] {
		case "p":
			out = append(out, b[1])
		case "h":
			out = append(out, "## "+b[1])
		default:
			out = append(out, "* * *")
		}
	}
	return strings.Join(out, "\n\n")
}

// Report says how a file was split.
type Report struct {
	Method       string             `json:"method"`
	DroppedWords int                `json:"dropped_words"`
	Notes        []string           `json:"notes"`
	Skipped      []importer.Skipped `json:"skipped"`
}

// DefaultCredit is the line a book is added with.
const DefaultCredit = "Recaps and annotations: AI-assisted."

// Meta is meta.json. Unknown keys are kept when the file is rewritten.
type Meta struct {
	Title       string `json:"title"`
	Author      string `json:"author"`
	Slug        string `json:"slug"`
	Lang        string `json:"lang"`
	Source      string `json:"source,omitempty"`
	TargetWords int    `json:"target_words,omitempty"`
	Created     string `json:"created,omitempty"`
	Credit      string `json:"credit,omitempty"`
	Engine      string `json:"engine,omitempty"`
	// AuthorSet says the author was typed by hand and replaces the one in the source file.
	AuthorSet bool           `json:"author_set,omitempty"`
	Info      *importer.Info `json:"info,omitempty"`
	// CoverSet says the cover was chosen by hand, so the source file no longer replaces it.
	CoverSet bool `json:"cover_set,omitempty"`

	extra map[string]json.RawMessage
}

// UnmarshalJSON keeps keys this version does not know about.
func (m *Meta) UnmarshalJSON(data []byte) error {
	type plain Meta
	if err := json.Unmarshal(data, (*plain)(m)); err != nil {
		return err
	}
	m.extra = map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &m.extra); err != nil {
		return err
	}
	for _, k := range []string{"title", "author", "slug", "lang", "source", "target_words", "created", "credit", "engine", "author_set", "info", "cover_set"} {
		delete(m.extra, k)
	}
	return nil
}

// MarshalJSON writes the known keys followed by any unknown ones.
func (m Meta) MarshalJSON() ([]byte, error) {
	type plain Meta
	known, err := json.Marshal(plain(m))
	if err != nil || len(m.extra) == 0 {
		return known, err
	}
	rest, err := json.Marshal(m.extra)
	if err != nil {
		return nil, err
	}
	return append(append(known[:len(known)-1], ','), rest[1:]...), nil
}

// Status values of a section.
const (
	Pending = "pending"
	Done    = "done"
	Flagged = "flagged"
)

// SectionState is the progress of one section.
type SectionState struct {
	Status    string   `json:"status,omitempty"`
	Updated   string   `json:"updated,omitempty"`
	Issues    []string `json:"issues,omitempty"`
	Gloss     int      `json:"gloss,omitempty"`
	Seconds   int      `json:"secs,omitempty"`
	TokensIn  int      `json:"tokens_in,omitempty"`
	TokensOut int      `json:"tokens_out,omitempty"`
	Model     string   `json:"model,omitempty"`
	// Gist is one sentence about the section. The story so far is the gists before it, so
	// sections can be processed in any order.
	Gist string `json:"gist,omitempty"`
}

// State is state.json. StorySoFar is only written by glossa 0.2 and read for old books.
type State struct {
	Sections   map[string]*SectionState `json:"sections"`
	StorySoFar string                   `json:"story_so_far"`
}

// Status of a section, "pending" when nothing is recorded.
func (s State) Status(id string) string {
	if e := s.Sections[id]; e != nil && e.Status != "" {
		return e.Status
	}
	return Pending
}

// Entry returns the record for a section, creating it if needed.
func (s *State) Entry(id string) *SectionState {
	if s.Sections == nil {
		s.Sections = map[string]*SectionState{}
	}
	e := s.Sections[id]
	if e == nil {
		e = &SectionState{}
		s.Sections[id] = e
	}
	return e
}

// Word is a glossary entry. Level 1 to 3 says how hard it is; 0 means unrated.
type Word struct {
	Key   string   `json:"key"`
	Forms []string `json:"forms"`
	Pos   string   `json:"pos"`
	En    string   `json:"en"`
	Tr    string   `json:"tr"`
	Level int      `json:"level,omitempty"`
	IPA   string   `json:"ipa,omitempty"`
}

// Sentence is a plain paraphrase of a hard sentence.
type Sentence struct {
	Section string `json:"section"`
	Quote   string `json:"quote"`
	Plain   string `json:"plain"`
	Tr      string `json:"tr"`
}

// Glossary is glossary.json.
type Glossary struct {
	Words     []Word     `json:"words"`
	Sentences []Sentence `json:"sentences"`
}

// Name is a person, place or term and the section that introduced it.
type Name struct {
	Name    string `json:"name"`
	Note    string `json:"note"`
	Section string `json:"section"`
}

const notesTemplate = `# Book notes

Names, terms, and decisions that every recap must follow. Edit freely.

## Names

## Terms

## Forms of address / register
`

// Now is the timestamp format used in the library.
func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// Book is a book folder.
type Book struct{ Root string }

// Open returns the book at root without reading it.
func Open(root string) *Book { return &Book{Root: root} }

// Folder is the folder name.
func (b *Book) Folder() string { return filepath.Base(b.Root) }

func (b *Book) path(name string) string { return filepath.Join(b.Root, name) }

var coverExts = []string{"jpg", "png", "gif", "webp", "svg"}

// SourcePath is the copy of the EPUB the book was made from. Builds annotate it in place.
func (b *Book) SourcePath() string { return b.path("source.epub") }

// HasSource reports whether that copy is there.
func (b *Book) HasSource() bool {
	info, err := os.Stat(b.SourcePath())
	return err == nil && !info.IsDir()
}

// SaveSource keeps a copy of the source file, so the original may be moved or deleted.
func (b *Book) SaveSource(file string) error {
	data, err := importer.FileBytes(file) // an unpacked EPUB is kept as one file
	if err != nil {
		return err
	}
	return text.AtomicWrite(b.SourcePath(), data)
}

// Cover returns the cover image and its extension, or nil.
func (b *Book) Cover() ([]byte, string) {
	for _, ext := range coverExts {
		if data, err := os.ReadFile(b.path("cover." + ext)); err == nil {
			return data, ext
		}
	}
	return nil, ""
}

// SaveCover stores the cover image, replacing one of another format.
func (b *Book) SaveCover(data []byte, ext string) error {
	if len(data) == 0 {
		return nil
	}
	for _, other := range coverExts {
		if other != ext {
			if err := os.Remove(b.path("cover." + other)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return text.AtomicWrite(b.path("cover."+ext), data)
}

// OutDir holds built files.
func (b *Book) OutDir() string { return b.path("out") }

// OverridesPath is the manual import fixes file.
func (b *Book) OverridesPath() string { return b.path("overrides.json") }

// RecapPath of a section.
func (b *Book) RecapPath(id string) string { return filepath.Join(b.Root, "recaps", id+".md") }

// Exists reports whether the folder holds an imported book.
func (b *Book) Exists() bool {
	_, a := os.Stat(b.path("meta.json"))
	_, s := os.Stat(b.path("sections.json"))
	return a == nil && s == nil
}

// Meta reads meta.json.
func (b *Book) Meta() (Meta, error) {
	var m Meta
	err := text.ReadJSON(b.path("meta.json"), &m)
	if m.Lang == "" {
		m.Lang = "id"
	}
	return m, err
}

// SaveMeta writes meta.json.
func (b *Book) SaveMeta(m Meta) error { return text.WriteJSON(b.path("meta.json"), m) }

type sectionsFile struct {
	Sections []Section `json:"sections"`
	Report   Report    `json:"report"`
}

// Sections reads sections.json.
func (b *Book) Sections() ([]Section, error) {
	var f sectionsFile
	err := text.ReadJSON(b.path("sections.json"), &f)
	return f.Sections, err
}

// SaveSections writes sections.json.
func (b *Book) SaveSections(s []Section, r Report) error {
	return text.WriteJSON(b.path("sections.json"), sectionsFile{s, r})
}

// State reads state.json.
func (b *Book) State() (State, error) {
	s := State{}
	err := text.ReadJSON(b.path("state.json"), &s)
	if s.Sections == nil {
		s.Sections = map[string]*SectionState{}
	}
	return s, err
}

// SaveState writes state.json.
func (b *Book) SaveState(s State) error { return text.WriteJSON(b.path("state.json"), s) }

// Glossary reads glossary.json.
func (b *Book) Glossary() (Glossary, error) {
	var g Glossary
	err := text.ReadJSON(b.path("glossary.json"), &g)
	return g, err
}

// SaveGlossary writes glossary.json.
func (b *Book) SaveGlossary(g Glossary) error {
	if g.Words == nil {
		g.Words = []Word{}
	}
	if g.Sentences == nil {
		g.Sentences = []Sentence{}
	}
	return text.WriteJSON(b.path("glossary.json"), g)
}

// Notes reads notes.md.
func (b *Book) Notes() string {
	data, _ := os.ReadFile(b.path("notes.md"))
	return string(data)
}

// SaveNotes writes notes.md.
func (b *Book) SaveNotes(s string) error { return text.AtomicWrite(b.path("notes.md"), []byte(s)) }

// Recap of a section, empty when there is none.
func (b *Book) Recap(id string) string {
	data, _ := os.ReadFile(b.RecapPath(id))
	return strings.TrimSpace(string(data))
}

// SaveRecap writes the recap of a section.
func (b *Book) SaveRecap(id, recap string) error {
	return text.AtomicWrite(b.RecapPath(id), []byte(recap+"\n"))
}

// Names is what notes.md lists under "## Names", each with the first section whose reader may see
// it. notes.md is the truth, so editing or deleting a line works. names.json remembers the
// section a note was written at; a name without one gets the first section that mentions it.
func (b *Book) Names() ([]Name, error) {
	var recorded []Name
	if err := text.ReadJSON(b.path("names.json"), &recorded); err != nil {
		return nil, err
	}
	at := map[string]string{}
	for _, n := range recorded {
		at[strings.ToLower(n.Name)] = n.Section
	}
	sections, err := b.Sections()
	if err != nil {
		return nil, err
	}
	var texts []string
	var names []Name
	for _, n := range NotesNames(b.Notes()) {
		if n.Section = at[strings.ToLower(n.Name)]; n.Section == "" {
			if texts == nil {
				for _, s := range sections {
					texts = append(texts, s.Text())
				}
			}
			i := slices.IndexFunc(texts, func(t string) bool { return text.ContainsWord(t, MatchName(n.Name)) })
			if i < 0 {
				continue
			}
			n.Section = sections[i].ID
		}
		names = append(names, n)
	}
	return names, nil
}

// RecordedNames is names.json as written, for updating it.
func (b *Book) RecordedNames() ([]Name, error) {
	var names []Name
	return names, text.ReadJSON(b.path("names.json"), &names)
}

// SaveNames writes names.json.
func (b *Book) SaveNames(n []Name) error { return text.WriteJSON(b.path("names.json"), n) }

// NotesNames reads the "- name: note" lines under "## Names".
func NotesNames(notes string) []Name {
	var out []Name
	in := false
	for _, line := range strings.Split(notes, "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(line[3:]) == "Names"
			continue
		}
		if in && strings.HasPrefix(line, "- ") {
			name, note, _ := strings.Cut(line[2:], ": ")
			if name = strings.TrimSpace(name); name != "" {
				out = append(out, Name{Name: name, Note: strings.TrimSpace(note)})
			}
		}
	}
	return out
}

// MatchName is the part of a name to look for in the text: "Baba (Amir's father)" gives "Baba".
func MatchName(name string) string {
	head, _, _ := strings.Cut(name, " (")
	return strings.TrimSpace(head)
}

// Init creates the files a new book needs, keeping any that exist.
func (b *Book) Init() error {
	if err := os.MkdirAll(b.path("recaps"), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(b.path("glossary.json")); errors.Is(err, fs.ErrNotExist) {
		if err := b.SaveGlossary(Glossary{}); err != nil {
			return err
		}
	}
	if _, err := os.Stat(b.path("notes.md")); errors.Is(err, fs.ErrNotExist) {
		if err := b.SaveNotes(notesTemplate); err != nil {
			return err
		}
	}
	if _, err := os.Stat(b.path("state.json")); errors.Is(err, fs.ErrNotExist) {
		if err := b.SaveState(State{Sections: map[string]*SectionState{}}); err != nil {
			return err
		}
	}
	return nil
}

// Progress counts sections by status.
type Progress struct{ Total, Done, Flagged, Pending int }

// Summary is what lists need to know about a book.
type Summary struct {
	Book     *Book
	Meta     Meta
	Sections []Section
	State    State
	Words    int
}

// Summary reads the book once.
func (b *Book) Summary() (Summary, error) {
	s := Summary{Book: b}
	var err error
	if s.Meta, err = b.Meta(); err != nil {
		return s, err
	}
	if s.Sections, err = b.Sections(); err != nil {
		return s, err
	}
	if s.State, err = b.State(); err != nil {
		return s, err
	}
	for _, sec := range s.Sections {
		s.Words += sec.Words
	}
	return s, nil
}

// Progress of the book.
func (s Summary) Progress() Progress {
	p := Progress{Total: len(s.Sections)}
	for _, sec := range s.Sections {
		switch s.State.Status(sec.ID) {
		case Done:
			p.Done++
		case Flagged:
			p.Flagged++
		default:
			p.Pending++
		}
	}
	return p
}

// Next is the first pending section.
func (s Summary) Next() (Section, bool) {
	for _, sec := range s.Sections {
		if s.State.Status(sec.ID) == Pending {
			return sec, true
		}
	}
	return Section{}, false
}

// Find returns the section with the given id.
func Find(sections []Section, id string) (Section, int, error) {
	for i, s := range sections {
		if s.ID == id {
			return s, i, nil
		}
	}
	return Section{}, -1, fmt.Errorf("no section %q", id)
}
