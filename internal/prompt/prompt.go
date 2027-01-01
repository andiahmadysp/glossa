// Package prompt builds the work packet for one section and the JSON schema of the reply.
package prompt

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/text"
)

//go:embed data/style.*.md
var styles embed.FS

// GlossVersion is bumped when the glossing rules change, so `glossa gloss` revisits older sections.
const GlossVersion = 3

// System is the system prompt for engines that accept one.
const System = "You annotate book sections for a reader. You reply with one JSON object and nothing else."

// Language is a reader language glossa knows by name.
type Language struct{ Code, Name, Native string }

// Languages offered in the setup screen. Any other code works too.
var Languages = []Language{
	{"id", "Indonesian", "Bahasa Indonesia"}, {"en", "English", "English"}, {"es", "Spanish", "Español"},
	{"fr", "French", "Français"}, {"de", "German", "Deutsch"}, {"pt", "Portuguese", "Português"},
	{"it", "Italian", "Italiano"}, {"nl", "Dutch", "Nederlands"}, {"tr", "Turkish", "Türkçe"},
	{"ru", "Russian", "Русский"}, {"ar", "Arabic", "العربية"}, {"hi", "Hindi", "हिन्दी"},
	{"ms", "Malay", "Bahasa Melayu"}, {"vi", "Vietnamese", "Tiếng Việt"}, {"th", "Thai", "ไทย"},
	{"ja", "Japanese", "日本語"}, {"ko", "Korean", "한국어"}, {"zh", "Chinese", "中文"},
}

// LangName returns the English name of a language code.
func LangName(code string) string {
	for _, l := range Languages {
		if l.Code == code {
			return l.Name
		}
	}
	return code
}

// Options are the reader's choices that change what is asked for.
type Options struct {
	Lang      string
	Sentences bool            // paraphrase hard sentences
	IPA       bool            // pronunciation for each word
	GlossOnly bool            // words and sentences only: no recap and no names
	NoRecap   bool            // the reader has recaps off but still wants names
	Known     map[string]bool // words never to gloss, lowercase
	Library   string          // library folder, for a custom style guide
}

// Recap reports whether a recap is asked for.
func (o Options) Recap() bool { return !o.GlossOnly && !o.NoRecap }

// Translate reports whether word entries carry a translation.
func (o Options) Translate() bool { return o.Lang != "en" }

// Style returns the style guide: <book>/style.md, then <library>/style.<lang>.md, then the built in one.
func Style(b *book.Book, o Options) string {
	paths := []string{}
	if b != nil {
		paths = append(paths, filepath.Join(b.Root, "style.md"))
	}
	if o.Library != "" {
		paths = append(paths, filepath.Join(o.Library, "style."+o.Lang+".md"))
	}
	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(data)) != "" {
			return string(data)
		}
	}
	data, err := styles.ReadFile("data/style." + o.Lang + ".md")
	if err != nil {
		data, _ = styles.ReadFile("data/style.generic.md")
	}
	return string(data)
}

// RecapTarget is the recap length in words for a section.
func RecapTarget(words int) int {
	return max(80, min(220, int(math.RoundToEven(float64(words)*0.045))))
}

// obj is a JSON object with a fixed key order. Models tend to write fields in schema order.
type obj []any // key, value, key, value

// MarshalJSON writes the pairs in order.
func (o obj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i := 0; i+1 < len(o); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(o[i])
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(o[i+1])
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

var str = obj{"type", "string"}

// object describes an object whose listed fields are all required.
func object(fields obj) obj {
	var required []any
	for i := 0; i < len(fields); i += 2 {
		required = append(required, fields[i])
	}
	return obj{"type", "object", "properties", fields, "required", required, "additionalProperties", false}
}

func list(item obj) obj { return obj{"type", "array", "items", item} }

// Schema is the JSON Schema of the reply.
func Schema(o Options) string {
	word := obj{"key", str, "forms", list(str), "pos", str, "en", str}
	if o.Translate() {
		word = append(word, "tr", str)
	}
	word = append(word, "level", obj{"type", "integer", "enum", []int{1, 2, 3}})
	if o.IPA {
		word = append(word, "ipa", str)
	}
	var props obj
	if o.Recap() {
		props = append(props, "recap", str)
	}
	if !o.GlossOnly {
		props = append(props, "gist", str)
	}
	props = append(props, "words", list(object(word)))
	if o.Sentences {
		sentence := obj{"quote", str, "plain", str}
		if o.Translate() {
			sentence = append(sentence, "tr", str)
		}
		props = append(props, "sentences", list(object(sentence)))
	}
	if !o.GlossOnly {
		props = append(props, "names", list(object(obj{"name", str, "note", str})))
	}
	data, _ := json.Marshal(object(props))
	return string(data)
}

// example is the reply shape written into the prompt, for engines without schema support.
func example(o Options) string {
	var lines []string
	if o.Recap() {
		lines = append(lines, `  "recap": "one paragraph, plain text"`)
	}
	if !o.GlossOnly {
		lines = append(lines, `  "gist": "one English sentence, 30 words at most: what this section adds to the book"`)
	}
	tr, ipa := "", ""
	if o.Translate() {
		tr = `, "tr": "translation"`
	}
	if o.IPA {
		ipa = `, "ipa": "pronunciation"`
	}
	lines = append(lines, `  "words": [{"key": "lemma", "forms": ["lemma", "inflections"], "pos": "n.", "en": "simple English definition"`+tr+`, "level": 2`+ipa+`}]`)
	if o.Sentences {
		str := ""
		if o.Translate() {
			str = `, "tr": "gist in the reader's language"`
		}
		lines = append(lines, `  "sentences": [{"quote": "exact text from this section", "plain": "simple English paraphrase"`+str+`}]`)
	}
	if !o.GlossOnly {
		lines = append(lines, `  "names": [{"name": "as in the source", "note": "who or what it is, as known so far"}]`)
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n}"
}

func fieldRules(o Options) string {
	r := []string{`"level": 1 a B2 reader would stop, 2 a C1 reader would stop, 3 rare or archaic even for fluent readers.`}
	if !o.Translate() {
		r = append(r, "The reader's language is English: give no translations.")
	}
	if o.IPA {
		r = append(r, `"ipa": pronunciation of the key in IPA.`)
	}
	if !o.Sentences {
		r = append(r, "Do not paraphrase sentences.")
	}
	if !o.GlossOnly {
		r = append(r, `"names": the proper names of people and places, and terms the book itself coins or defines, that are new `+
			`in this section. Never an ordinary word or a title on its own (master, captain, mother). "note": one short line in `+
			LangName(o.Lang)+`, only what the book has said up to this section, never what happens later.`)
	}
	return "Field rules:\n- " + strings.Join(r, "\n- ")
}

// occurring returns the sorted glossary keys and known words that appear in the section.
func occurring(lowered string, g book.Glossary, known map[string]bool) (glossed, knownHere []string) {
	for _, w := range g.Words {
		for _, f := range w.Forms {
			if text.ContainsWord(lowered, text.Lower(f)) {
				glossed = append(glossed, w.Key)
				break
			}
		}
	}
	for w := range known {
		if text.ContainsWord(lowered, w) {
			knownHere = append(knownHere, w)
		}
	}
	slices.Sort(glossed)
	slices.Sort(knownHere)
	return glossed, knownHere
}

// laterNames are those first noted after section i, whose notes could give the story away.
func laterNames(in Input, i int) map[string]bool {
	at := map[string]int{}
	for j, s := range in.Sections {
		at[s.ID] = j
	}
	later := map[string]bool{}
	names, _ := in.Book.Names() // unreadable names only mean nothing is held back
	for _, n := range names {
		if at[n.Section] > i {
			later[n.Name] = true
		}
	}
	return later
}

// filterNotes keeps only the names that occur in the section; the rest of the notes stay.
func filterNotes(notes, section string, later map[string]bool) string {
	var out []string
	inNames := false
	for _, line := range strings.Split(notes, "\n") {
		if strings.HasPrefix(line, "## ") {
			inNames = strings.TrimSpace(line[3:]) == "Names"
		} else if inNames && strings.HasPrefix(line, "- ") {
			name, _, _ := strings.Cut(line[2:], ": ")
			if !strings.Contains(section, book.MatchName(name)) || later[strings.TrimSpace(name)] {
				continue
			}
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// Story is what happened before section index i, and the full recaps just before it.
func Story(b *book.Book, sections []book.Section, st book.State, i int) (story, recaps string) {
	var gists []string
	for _, s := range sections[:i] {
		if e := st.Sections[s.ID]; e != nil && e.Gist != "" && e.Status != book.Pending {
			gists = append(gists, fmt.Sprintf("[%s] %s", s.Label, e.Gist))
		}
	}
	if len(gists) > 60 {
		gists = append(gists[:10:10], gists[len(gists)-45:]...)
	}
	story = strings.Join(gists, "\n")
	if story == "" && i > 0 && st.StorySoFar != "" {
		// Old books have one running summary. Use it only when it cannot contain later events.
		later := slices.ContainsFunc(sections[i:], func(s book.Section) bool { return st.Status(s.ID) != book.Pending })
		if !later {
			story = st.StorySoFar
		}
	}
	var prev []string
	for j := i - 1; j >= 0 && len(prev) < 2; j-- {
		if r := b.Recap(sections[j].ID); r != "" {
			prev = append(prev, fmt.Sprintf("[%s] %s", sections[j].Label, r))
		}
	}
	slices.Reverse(prev)
	return story, strings.Join(prev, "\n\n")
}

// tail is the last part of the previous section, so the thread is not lost when it is still in progress.
func tail(s book.Section, words int) string {
	f := strings.Fields(s.Text())
	if len(f) > words {
		f = f[len(f)-words:]
	}
	return strings.Join(f, " ")
}

// Input is the part of a book the packet is built from.
type Input struct {
	Book     *book.Book
	Meta     book.Meta
	Sections []book.Section
	State    book.State
	Glossary book.Glossary
	Notes    string
}

// Read loads everything a packet needs.
func Read(b *book.Book) (Input, error) {
	in := Input{Book: b, Notes: b.Notes()}
	var err error
	if in.Meta, err = b.Meta(); err != nil {
		return in, err
	}
	if in.Sections, err = b.Sections(); err != nil {
		return in, err
	}
	if in.State, err = b.State(); err != nil {
		return in, err
	}
	in.Glossary, err = b.Glossary()
	return in, err
}

func orNone(s, none string) string {
	if s == "" {
		return none
	}
	return s
}

// Build writes the packet for section index i.
func Build(in Input, i int, o Options) string {
	sec := in.Sections[i]
	body := sec.Text()
	glossed, known := occurring(text.Lower(body), in.Glossary, o.Known)
	lang := LangName(o.Lang)
	author := in.Meta.Author
	if author == "" {
		author = "unknown author"
	}
	var parts []string
	if o.GlossOnly {
		rules := Style(in.Book, o)
		if at := strings.Index(rules, "## Glossary style"); at >= 0 {
			rules, _, _ = strings.Cut(rules[at:], "## Reference passages")
		}
		parts = []string{
			fmt.Sprintf("You are glossing one section of the book %q for a reader of the English original whose "+
				"language is %s. Go through the whole section carefully, sentence by sentence.", in.Meta.Title, lang),
			strings.TrimSpace(rules),
		}
	} else {
		story, recaps := Story(in.Book, in.Sections, in.State, i)
		parts = []string{
			fmt.Sprintf("You are preparing one section of the book %q by %s for a reader who is reading the "+
				"English original and wants quiet help in %s.", in.Meta.Title, author, lang),
			"Follow the style guide exactly.",
			"# Style guide\n" + Style(in.Book, o),
			"# Book notes (names and terms to keep consistent)\n" + orNone(filterNotes(in.Notes, body, laterNames(in, i)), "(none yet)"),
			"# Story so far (before this section)\n" + orNone(story, "(this is the beginning)"),
			"# Previous recaps\n" + orNone(recaps, "(none)"),
		}
		if i > 0 {
			parts = append(parts, "# How the previous section ended (context only, do not recap or gloss it)\n"+tail(in.Sections[i-1], 120))
		}
	}
	parts = append(parts, "# Already glossed words (do not repeat)\n"+orNone(strings.Join(glossed, ", "), "(none yet)"))
	if len(known) > 0 {
		parts = append(parts, "# Words the reader already knows (do not gloss)\n"+strings.Join(known, ", "))
	}
	parts = append(parts, fmt.Sprintf("# This section: %s  (%d words)\n\n%s", sec.Label, sec.Words, body))
	task := "# Your task\n"
	switch {
	case o.Recap():
		task += fmt.Sprintf("Write the recap in %s, about %d words. Also return glossary entries and any new names. ",
			lang, RecapTarget(sec.Words))
	case !o.GlossOnly:
		task += "The reader has recaps off, so write no recap. Return the gist, glossary entries and any new names. "
	}
	task += "Reply with ONLY one JSON object, no markdown fence, no commentary, shaped like:\n" + example(o) + "\n\n" + fieldRules(o)
	parts = append(parts, task)
	return strings.Join(parts, "\n\n") + "\n"
}
