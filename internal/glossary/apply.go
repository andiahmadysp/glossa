package glossary

import (
	"slices"
	"strings"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/prompt"
)

// Outcome is what applying a reply did.
type Outcome struct {
	Status     string
	Issues     []Issue
	Added      Added
	RecapWords int
}

// Usage is recorded with a section so later runs can estimate time.
type Usage struct {
	Seconds, TokensIn, TokensOut int
	Model                        string
}

// Apply writes a reply into the book. It reads and writes several files, so call it from one
// goroutine at a time for a given book.
func Apply(b *book.Book, id string, r Reply, o prompt.Options, u Usage) (Outcome, error) {
	var out Outcome
	sections, err := b.Sections()
	if err != nil {
		return out, err
	}
	sec, _, err := book.Find(sections, id)
	if err != nil {
		return out, err
	}
	g, err := b.Glossary()
	if err != nil {
		return out, err
	}
	st, err := b.State()
	if err != nil {
		return out, err
	}
	entry := st.Entry(id)

	if o.Recap() {
		out.Issues = Check(r.Recap, sec.Words, o.Lang)
		out.RecapWords = len(strings.Fields(r.Recap))
		if err := b.SaveRecap(id, r.Recap); err != nil {
			return out, err
		}
	}
	out.Added = Merge(&g, sec, r, o.Translate())
	if err := b.SaveGlossary(g); err != nil {
		return out, err
	}
	if len(r.Names) > 0 {
		if out.Added.Names, err = addNames(b, sections, id, r.Names); err != nil {
			return out, err
		}
	}

	if !o.GlossOnly {
		entry.Status = book.Done
		if Failed(out.Issues) {
			entry.Status = book.Flagged
		}
		entry.Issues = nil
		for _, i := range out.Issues {
			entry.Issues = append(entry.Issues, i.String())
		}
		entry.Updated = book.Now()
		entry.Gist = r.Gist
		entry.Seconds, entry.TokensIn, entry.TokensOut, entry.Model = u.Seconds, u.TokensIn, u.TokensOut, u.Model
	}
	if o.GlossOnly && st.Status(id) == book.Pending { // recaps are off: words were all there was to do
		entry.Status, entry.Updated = book.Done, book.Now()
		entry.Seconds, entry.TokensIn, entry.TokensOut, entry.Model = u.Seconds, u.TokensIn, u.TokensOut, u.Model
	}
	entry.Gloss = prompt.GlossVersion
	out.Status = st.Status(id)
	return out, b.SaveState(st)
}

// addNames records names that are not in the notes yet, in notes.md and names.json. Sections can
// finish out of order, so a name already recorded for a later section moves to this one, with the
// note written from here: that note cannot give away what happens in between.
func addNames(b *book.Book, sections []book.Section, id string, found []book.Name) (int, error) {
	names, err := b.RecordedNames()
	if err != nil {
		return 0, err
	}
	at := map[string]int{}
	for i, s := range sections {
		at[s.ID] = i
	}
	notes := b.Notes()
	listed := listedNames(notes)
	added, changed := 0, false
	for _, n := range found {
		n.Name = strings.Join(strings.Fields(n.Name), " ")
		n.Note = strings.Join(strings.Fields(n.Note), " ")
		if n.Name == "" || bareTitle(n.Name) {
			continue
		}
		if i := slices.IndexFunc(names, func(old book.Name) bool { return strings.EqualFold(old.Name, n.Name) }); i >= 0 {
			old := &names[i]
			if at[id] < at[old.Section] {
				// a line the reader has edited no longer matches, and is left alone
				if n.Note != "" {
					notes = strings.Replace(notes, nameLine(*old)+"\n", nameLine(book.Name{Name: old.Name, Note: n.Note})+"\n", 1)
					old.Note = n.Note
				}
				old.Section, changed = id, true
			}
			continue
		}
		if listed[strings.ToLower(book.MatchName(n.Name))] {
			continue
		}
		line := nameLine(n)
		if strings.Contains(notes, "\n## Terms") {
			notes = strings.Replace(notes, "\n## Terms", line+"\n\n## Terms", 1)
		} else {
			notes += "\n" + line + "\n"
		}
		listed[strings.ToLower(book.MatchName(n.Name))] = true
		n.Section = id
		names = append(names, n)
		added++
	}
	if added == 0 && !changed {
		return 0, nil
	}
	if err := b.SaveNotes(notes); err != nil {
		return 0, err
	}
	return added, b.SaveNames(names)
}

// listedNames are the names the notes already have a line for, in any section of the file.
func listedNames(notes string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(notes, "\n") {
		if item, ok := strings.CutPrefix(line, "- "); ok {
			name, _, _ := strings.Cut(item, ": ")
			out[strings.ToLower(book.MatchName(name))] = true
		}
	}
	return out
}

var titles = map[string]bool{"master": true, "mistress": true, "lieutenant": true, "captain": true, "sergeant": true,
	"colonel": true, "general": true, "major": true, "doctor": true, "sir": true, "madam": true, "lady": true, "lord": true,
	"mother": true, "father": true, "uncle": true, "aunt": true, "brother": true, "sister": true, "boy": true, "girl": true,
	"man": true, "woman": true, "king": true, "queen": true, "prince": true, "princess": true}

// bareTitle is a rank or relation written as an ordinary word, which would be marked all over
// the book. Capitalised, "the Captain" can be what a character is called.
func bareTitle(name string) bool {
	word := book.MatchName(name)
	if article, rest, ok := strings.Cut(word, " "); ok && strings.EqualFold(article, "the") {
		word = rest
	}
	return titles[word]
}

func nameLine(n book.Name) string {
	if n.Note == "" {
		return "- " + n.Name
	}
	return "- " + n.Name + ": " + n.Note
}
