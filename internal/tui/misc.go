package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
)

// newPalette lists every place in the interface, searchable.
func newPalette(m *Model) *picker {
	commands := []choice{
		{value: "books", label: "Your books"},
		{value: "add", label: "Add a book", note: "from an EPUB or TXT file"},
		{value: "settings", label: "Settings", note: "language, engine, what goes into the EPUB"},
		{value: "known", label: "Known words", note: "words never to mark"},
		{value: "doctor", label: "Check my tools", note: "is everything ready"},
		{value: "setup", label: "Run setup again"},
		{value: "update", label: "Update glossa", note: "look for a newer version"},
		{value: "quit", label: "Quit"},
	}
	if m.job != nil {
		commands = slices.Insert(commands, len(commands)-1, choice{value: "run", label: "Watch the run", note: "the sections being processed"})
	}
	return newPicker("Go to", commands, "books", func(m *Model, v string) tea.Cmd {
		m.stack = m.stack[:len(m.stack)-1] // close the palette
		switch v {
		case "quit":
			return m.leave()
		case "books":
			m.stack = m.stack[:1]
			return m.focusTop()
		case "add":
			return m.push(newAdd(""))
		case "settings":
			return m.push(&settings{})
		case "known":
			return m.push(&knownScreen{})
		case "doctor":
			return m.push(&doctor{})
		case "setup":
			return m.push(newSetup(m))
		case "update":
			return m.push(&updateScreen{})
		case "run":
			return m.push(&runScreen{})
		}
		return nil
	})
}

// knownScreen lists the words the reader knows.
type knownScreen struct {
	words  []string
	cursor int
	adding *input
}

func (k *knownScreen) typing() bool { return k.adding != nil }

func (k *knownScreen) focus(m *Model) tea.Cmd {
	k.words = nil
	for w := range m.app.Library().Known() {
		k.words = append(k.words, w)
	}
	slices.Sort(k.words)
	k.cursor = max(0, min(k.cursor, len(k.words)-1))
	return nil
}

func (k *knownScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	if paste, ok := msg.(tea.PasteMsg); ok && k.adding != nil {
		k.adding.insert(paste.Content)
		return nil
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if k.adding != nil {
		switch key.String() {
		case "esc":
			k.adding = nil
		case "enter":
			n, err := m.app.Library().SetKnown(true, strings.Fields(k.adding.String())...)
			k.adding = nil
			if err != nil {
				return m.fail(err)
			}
			k.focus(m)
			return m.say("Added " + plural(n, "word"))
		default:
			k.adding.key(key)
		}
		return nil
	}
	switch key.String() {
	case "up":
		k.cursor = max(0, k.cursor-1)
	case "down":
		k.cursor = min(max(0, len(k.words)-1), k.cursor+1)
	case "a":
		in := newInput("", "Words, separated by spaces")
		k.adding = &in
	case "d":
		if k.cursor < len(k.words) {
			word := k.words[k.cursor]
			if _, err := m.app.Library().SetKnown(false, word); err != nil {
				return m.fail(err)
			}
			k.focus(m)
			return m.say(fmt.Sprintf("%q will be marked again", word))
		}
	case "esc", "q":
		return m.pop()
	}
	return nil
}

func (k *knownScreen) hints(*Model) []hint {
	if k.adding != nil {
		return []hint{{"enter", "add"}, {"esc", "cancel"}}
	}
	return []hint{{"a", "add"}, {"d", "remove"}, {"esc", "back"}}
}

func (k *knownScreen) view(_ *Model, width, height int) string {
	out := []string{bold.Render("Known words"), ""}
	if k.adding != nil {
		out = append(out, k.adding.view(width), "")
	}
	if len(k.words) == 0 {
		return strings.Join(append(out, wrap("None yet. These are words glossa will not mark. Add some here, or press k "+
			"on a word while reading results.", min(width, 64))...), "\n")
	}
	start, end := window(len(k.words), k.cursor, height-len(out))
	for i := start; i < end; i++ {
		out = append(out, row(i == k.cursor, fit(k.words[i], width-2)))
	}
	return strings.Join(out, "\n")
}

type testedMsg struct {
	for_   *doctor
	detail string
	err    error
}

// doctor shows what is installed and whether the chosen engine answers.
type doctor struct {
	checks  []app.Check
	testing bool
	result  string
	failed  bool
}

func (d *doctor) focus(m *Model) tea.Cmd {
	d.checks = m.app.Doctor()
	return nil
}

func (d *doctor) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case testedMsg:
		if msg.for_ == d {
			d.testing, d.result, d.failed = false, msg.detail, msg.err != nil
			if msg.err != nil {
				d.result = msg.err.Error()
			}
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "t":
			if !d.testing {
				d.testing, d.result = true, ""
				a := m.app
				return func() tea.Msg {
					res, err := a.TestEngine(context.Background())
					return testedMsg{d, fmt.Sprintf("%s answered, %s tokens", a.Config.Engine, number(res.TokensIn+res.TokensOut)), err}
				}
			}
		case "esc", "q":
			return m.pop()
		}
	}
	return nil
}

func (d *doctor) hints(*Model) []hint {
	return []hint{{"t", "test the engine with one small call"}, {"esc", "back"}}
}

func (d *doctor) view(_ *Model, width, _ int) string {
	out := []string{bold.Render("Your tools"), ""}
	for _, c := range d.checks {
		detail := short(c.Detail)
		switch {
		case c.OK:
		case c.Required:
			detail = warn.Render(detail)
		default:
			detail = dim.Render(detail)
		}
		out = append(out, fit(pad(c.Name, 13)+detail, width))
	}
	switch {
	case d.testing:
		out = append(out, "", "Asking the engine")
	case d.result != "":
		style := dim
		if d.failed {
			style = bad
		}
		out = append(out, "")
		for _, l := range wrap(d.result, width) {
			out = append(out, style.Render(l))
		}
	}
	return strings.Join(out, "\n")
}
