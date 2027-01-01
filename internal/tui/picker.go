package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/andiahmadysp/glossa/internal/prompt"
)

type choice struct {
	value, label, note string
	off                bool // shown but not selectable
}

// chooser is a searchable list of choices. It is used on its own and inside the setup steps.
type chooser struct {
	choices []choice
	filter  input
	cursor  int
}

func newChooser(choices []choice, current string) chooser {
	c := chooser{choices: choices}
	for i, o := range choices {
		if o.value == current {
			c.cursor = i
		}
	}
	return c
}

func (c *chooser) shown() []choice {
	q := strings.ToLower(c.filter.String())
	if q == "" {
		return c.choices
	}
	var out []choice
	for _, o := range c.choices {
		if strings.Contains(strings.ToLower(o.label+" "+o.note+" "+o.value), q) {
			out = append(out, o)
		}
	}
	return out
}

// key moves or filters. It returns the chosen value when enter is pressed on one.
func (c *chooser) key(msg tea.KeyPressMsg, search bool) (string, bool) {
	list := c.shown()
	switch msg.String() {
	case "up":
		c.cursor = max(0, c.cursor-1)
	case "down":
		c.cursor = min(max(0, len(list)-1), c.cursor+1)
	case "enter":
		if c.cursor < len(list) && !list[c.cursor].off {
			return list[c.cursor].value, true
		}
	default:
		if search && c.filter.key(msg) {
			c.cursor = 0
		}
	}
	return "", false
}

func (c *chooser) selected() (choice, bool) {
	list := c.shown()
	if c.cursor < len(list) {
		return list[c.cursor], true
	}
	return choice{}, false
}

func (c *chooser) view(width, height int) []string {
	var out []string
	if q := c.filter.String(); q != "" {
		out = append(out, dim.Render("search ")+c.filter.view(width-8), "")
	}
	list := c.shown()
	if len(list) == 0 {
		return append(out, dim.Render("Nothing matches. Press backspace to widen the search."))
	}
	longest := 0
	for _, o := range list {
		longest = max(longest, lipgloss.Width(o.label))
	}
	longest = min(longest, width-4)
	start, end := window(len(list), c.cursor, height-len(out))
	for i := start; i < end; i++ {
		o := list[i]
		label := pad(o.label, longest)
		if o.off {
			label = dim.Render(label)
		}
		line := label
		if o.note != "" {
			line += "  " + dim.Render(o.note)
		}
		out = append(out, row(i == c.cursor, fit(line, width-2)))
	}
	return out
}

// picker is a chooser on its own screen.
type picker struct {
	title string
	list  chooser
	pick  func(m *Model, value string) tea.Cmd
}

func newPicker(title string, choices []choice, current string, pick func(*Model, string) tea.Cmd) *picker {
	return &picker{title: title, list: newChooser(choices, current), pick: pick}
}

func (p *picker) typing() bool { return true }

func (p *picker) update(m *Model, msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "esc" {
			return m.pop()
		}
		if v, ok := p.list.key(key, true); ok {
			return p.pick(m, v)
		}
	}
	return nil
}

func (p *picker) hints(*Model) []hint {
	return []hint{{"enter", "choose"}, {"type", "to search"}, {"esc", "back"}}
}

func (p *picker) view(_ *Model, width, height int) string {
	out := []string{bold.Render(fit(p.title, width)), ""}
	return strings.Join(append(out, p.list.view(width, height-2)...), "\n")
}

func languageChoices() []choice {
	var out []choice
	for _, l := range prompt.Languages {
		out = append(out, choice{value: l.Code, label: l.Name, note: l.Native})
	}
	return out
}
