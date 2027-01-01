package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/book"
	"github.com/andiahmadysp/glossa/internal/glossary"
	"github.com/andiahmadysp/glossa/internal/text"
)

// review shows the recap and words of each section, and lets the reader correct them.
type review struct {
	book     *book.Book
	title    string
	sections []book.Section
	state    book.State
	gloss    book.Glossary
	known    map[string]bool
	at       int
	cursor   int
	recap    string
	words    []book.Word // in the current section, in order of appearance
	edit     *input
	editing  int // 0 meaning, 1 translation
	lang     string
	started  bool
}

func (r *review) typing() bool { return r.edit != nil }

func (r *review) focus(m *Model) tea.Cmd {
	sum, err := r.book.Summary()
	if err != nil {
		return m.fail(err)
	}
	r.title, r.sections, r.state, r.lang = sum.Meta.Title, sum.Sections, sum.State, sum.Meta.Lang
	if r.gloss, err = r.book.Glossary(); err != nil {
		return m.fail(err)
	}
	r.known = m.app.Library().Known()
	if !r.started { // open at the first processed section
		r.started = true
		for i, s := range r.sections {
			if r.state.Status(s.ID) != book.Pending {
				r.at = i
				break
			}
		}
	}
	r.load()
	return nil
}

func (r *review) load() {
	if len(r.sections) == 0 {
		return
	}
	r.at = min(r.at, len(r.sections)-1)
	sec := r.sections[r.at]
	r.recap = r.book.Recap(sec.ID)
	forms := map[string]string{}
	byKey := map[string]book.Word{}
	for _, w := range r.gloss.Words {
		byKey[w.Key] = w
		for _, f := range w.Forms {
			forms[text.Lower(f)] = w.Key
		}
	}
	r.words = nil
	seen := map[string]bool{}
	for _, found := range glossary.NewMatcher(forms).Find([]rune(sec.Text())) {
		if !seen[found.Key] {
			seen[found.Key] = true
			r.words = append(r.words, byKey[found.Key])
		}
	}
	r.cursor = max(0, min(r.cursor, len(r.words)-1))
}

// change saves a new version of the glossary.
func (r *review) change(m *Model, edit func(g *book.Glossary)) tea.Cmd {
	unlock, err := r.book.Lock()
	if err != nil {
		return m.fail(err)
	}
	defer unlock()
	g, err := r.book.Glossary()
	if err != nil {
		return m.fail(err)
	}
	edit(&g)
	if err := r.book.SaveGlossary(g); err != nil {
		return m.fail(err)
	}
	r.gloss = g
	r.load()
	return nil
}

func (r *review) update(m *Model, msg tea.Msg) tea.Cmd {
	if paste, ok := msg.(tea.PasteMsg); ok && r.edit != nil {
		r.edit.insert(paste.Content)
		return nil
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok || len(r.sections) == 0 {
		if ok && (key.String() == "esc" || key.String() == "q") {
			return m.pop()
		}
		return nil
	}
	k := key.String()
	var word book.Word
	has := r.cursor < len(r.words)
	if has {
		word = r.words[r.cursor]
	}
	if r.edit != nil {
		switch k {
		case "esc":
			r.edit = nil
		case "enter":
			value := strings.TrimSpace(r.edit.String())
			field := r.editing
			r.edit = nil
			if value != "" {
				if err := r.change(m, func(g *book.Glossary) {
					for i := range g.Words {
						if g.Words[i].Key == word.Key {
							if field == 0 {
								g.Words[i].En = value
							} else {
								g.Words[i].Tr = value
							}
						}
					}
				}); err != nil {
					return err
				}
			}
			if field == 0 && r.lang != "en" {
				r.editing = 1
				in := newInput(word.Tr, "Translation")
				r.edit = &in
			}
		default:
			r.edit.key(key)
		}
		return nil
	}
	sec := r.sections[r.at]
	switch k {
	case "left", "h":
		r.at, r.cursor = max(0, r.at-1), 0
		r.load()
	case "right", "l":
		r.at, r.cursor = min(len(r.sections)-1, r.at+1), 0
		r.load()
	case "up":
		r.cursor = max(0, r.cursor-1)
	case "down", "j":
		r.cursor = min(max(0, len(r.words)-1), r.cursor+1)
	case "k":
		if !has {
			return nil
		}
		key := strings.ToLower(word.Key)
		known := !r.known[key]
		if _, err := m.app.Library().SetKnown(known, key); err != nil {
			return m.fail(err)
		}
		r.known = m.app.Library().Known()
		if known {
			r.cursor = min(len(r.words)-1, r.cursor+1)
			return m.say(fmt.Sprintf("%q will not be marked in any book. Build again to apply", word.Key))
		}
		return m.say(fmt.Sprintf("%q will be marked again", word.Key))
	case "e", "d", "r":
		if m.busy(r.book) {
			return m.say("Editing is off while this book is being processed")
		}
		switch {
		case k == "e" && has:
			r.editing = 0
			in := newInput(word.En, "Meaning in simple English")
			r.edit = &in
		case k == "d" && has:
			m.confirm(fmt.Sprintf("Remove %q from this book?", word.Key), func(m *Model) tea.Cmd {
				return r.change(m, func(g *book.Glossary) {
					g.Words = slices.DeleteFunc(g.Words, func(w book.Word) bool { return w.Key == word.Key })
				})
			})
		case k == "r" && r.state.Status(sec.ID) != book.Pending:
			m.confirm(fmt.Sprintf("Redo %s? Its recap is deleted and written again on the next run.", sec.Label), func(m *Model) tea.Cmd {
				if err := m.app.Redo(r.book, []string{sec.ID}); err != nil {
					return m.fail(err)
				}
				return tea.Batch(r.focus(m), m.say(sec.ID+" is waiting to be processed again"))
			})
		}
	case "esc", "q":
		return m.pop()
	}
	return nil
}

func (r *review) hints(*Model) []hint {
	if r.edit != nil {
		return []hint{{"enter", "save"}, {"esc", "cancel"}}
	}
	return []hint{{"←→", "section"}, {"↑↓", "word"}, {"k", "I know it"}, {"e", "edit"}, {"d", "delete"}, {"r", "redo section"}, {"esc", "back"}}
}

func (r *review) view(_ *Model, width, height int) string {
	width = min(width, 78)
	if len(r.sections) == 0 {
		return dim.Render("This book has no sections.")
	}
	sec := r.sections[r.at]
	out := []string{
		between(bold.Render(fit(sec.Label, width-16)), dim.Render(fmt.Sprintf("%d of %d", r.at+1, len(r.sections))), width),
		dim.Render(fit(r.title, width)), ""}
	status := r.state.Status(sec.ID)
	switch {
	case status == book.Pending:
		out = append(out, dim.Render("Not processed yet."))
	case r.recap == "":
		out = append(out, dim.Render("No recap. Recaps were off when this section was processed."))
	default:
		lines := wrap(r.recap, width)
		if limit := max(4, height/2); len(lines) > limit {
			lines = append(lines[:limit-1], dim.Render("…"))
		}
		out = append(out, lines...)
	}
	if status == book.Flagged {
		if e := r.state.Sections[sec.ID]; e != nil {
			out = append(out, warn.Render(fit(issues(e.Issues), width)))
		}
	}
	out = append(out, "")
	if len(r.words) == 0 {
		return strings.Join(append(out, dim.Render("No words marked in this section.")), "\n")
	}
	var detail []string
	if r.cursor < len(r.words) {
		w := r.words[r.cursor]
		meaning, translation := w.En, w.Tr
		if r.edit != nil && r.editing == 0 {
			meaning = r.edit.view(width - 10)
		}
		if r.edit != nil && r.editing == 1 {
			translation = r.edit.view(width - 10)
		}
		detail = []string{"", bold.Render(w.Key) + " " + dim.Render(w.Pos), fit(meaning, width)}
		if r.lang != "en" {
			detail = append(detail, fit(translation, width))
		}
	}
	start, end := window(len(r.words), r.cursor, height-len(out)-len(detail))
	for i := start; i < end; i++ {
		w := r.words[i]
		meaning := w.Tr
		if meaning == "" {
			meaning = w.En
		}
		line := pad(w.Key, 20) + "  " + dim.Render(meaning)
		if r.known[strings.ToLower(w.Key)] {
			line = dim.Render(pad(w.Key, 20) + "  known, not marked")
		}
		out = append(out, row(i == r.cursor, fit(line, width-2)))
	}
	return strings.Join(append(out, detail...), "\n")
}
