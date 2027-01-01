package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/config"
)

// settings lists every setting with its value, grouped by subject.
type settings struct {
	reading bool // only what changes how a book reads, opened from a book
	cursor  int
	search  input
	edit    *input
}

func (s *settings) typing() bool { return true }

func (s *settings) shown() []config.Setting {
	q := strings.ToLower(s.search.String())
	var out []config.Setting
	for _, st := range config.Settings {
		if s.reading && (st.Group != "Reading" || st.Key == "language") { // a book keeps its own language
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(st.Label+" "+st.Group+" "+st.Key+" "+st.Help), q) {
			out = append(out, st)
		}
	}
	return out
}

// set applies and saves one value.
func (m *Model) set(s config.Setting, value string) tea.Cmd {
	c := m.app.Config
	if err := s.Set(&c, value); err != nil {
		return m.fail(err)
	}
	if s.Key == "engine" && c.Engine != m.app.Config.Engine {
		c.Model = "" // a model name belongs to one engine
	}
	if err := config.Save(c); err != nil {
		return m.fail(err)
	}
	m.app.Config = c
	return nil
}

func step(key string) int {
	switch key {
	case "section_size":
		return 200
	case "timeout":
		return 60
	case "stop_at":
		return 5
	}
	return 1
}

// turn moves a value one step left or right.
func (m *Model) turn(s config.Setting, by int) tea.Cmd {
	c := m.app.Config
	switch s.Kind {
	case config.Bool:
		if s.Get(c) == "on" {
			return m.set(s, "off")
		}
		return m.set(s, "on")
	case config.Int:
		n, _ := strconv.Atoi(s.Get(c))
		return m.set(s, strconv.Itoa(min(s.Max, max(s.Min, n+by*step(s.Key)))))
	}
	if s.Options == nil {
		return nil
	}
	options := s.Options(c)
	at := 0
	for i, o := range options {
		if o.Value == s.Get(c) {
			at = i
		}
	}
	return m.set(s, options[(at+by+len(options))%len(options)].Value)
}

func (s *settings) open(m *Model, st config.Setting) tea.Cmd {
	c := m.app.Config
	switch st.Kind {
	case config.Bool:
		return m.turn(st, 1)
	case config.Choice:
		var choices []choice
		for _, o := range st.Options(c) {
			choices = append(choices, choice{value: o.Value, label: o.Label, note: o.Note})
		}
		return m.push(newPicker(st.Label, choices, st.Get(c), func(m *Model, v string) tea.Cmd {
			return tea.Batch(m.pop(), m.set(st, v))
		}))
	}
	if st.Kind == config.String && st.Options != nil {
		var choices []choice
		for _, o := range st.Options(c) {
			choices = append(choices, choice{value: o.Value, label: o.Label, note: o.Note})
		}
		const other = "\x00other"
		choices = append(choices, choice{value: other, label: "Type another name"})
		return m.push(newPicker(st.Label, choices, st.Get(c), func(m *Model, v string) tea.Cmd {
			if v == other {
				in := newInput(st.Get(m.app.Config), st.Label)
				s.edit = &in
				return m.pop()
			}
			return tea.Batch(m.pop(), m.set(st, v))
		}))
	}
	in := newInput(st.Get(c), "Empty for the default")
	s.edit = &in
	return nil
}

func (s *settings) update(m *Model, msg tea.Msg) tea.Cmd {
	list := s.shown()
	var current config.Setting
	if s.cursor < len(list) {
		current = list[s.cursor]
	}
	if paste, ok := msg.(tea.PasteMsg); ok && s.edit != nil {
		s.edit.insert(paste.Content)
		return nil
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if s.edit != nil {
		switch key.String() {
		case "enter":
			v := strings.TrimSpace(s.edit.String())
			s.edit = nil
			return m.set(current, v)
		case "esc":
			s.edit = nil
		default:
			s.edit.key(key)
		}
		return nil
	}
	switch key.String() {
	case "up":
		s.cursor = max(0, s.cursor-1)
	case "down":
		s.cursor = min(max(0, len(list)-1), s.cursor+1)
	case "left":
		if current.Key != "" {
			return m.turn(current, -1)
		}
	case "right":
		if current.Key != "" {
			return m.turn(current, 1)
		}
	case "enter", "space":
		if current.Key != "" {
			return s.open(m, current)
		}
	case "esc":
		if s.search.String() != "" {
			s.search, s.cursor = input{}, 0
			return nil
		}
		return m.pop()
	default:
		if s.search.key(key) {
			s.cursor = 0
		}
	}
	return nil
}

func (s *settings) hints(*Model) []hint {
	if s.edit != nil {
		return []hint{{"enter", "save"}, {"esc", "cancel"}}
	}
	return []hint{{"↑↓", "move"}, {"←→", "change"}, {"enter", "choose"}, {"type", "to search"}, {"esc", "back"}}
}

func (s *settings) view(m *Model, width, height int) string {
	width = min(width, 72)
	title := []string{bold.Render("Settings")}
	if s.reading {
		title = []string{bold.Render("Reading options"), dim.Render(fit("For all books. They show the next time you build.", width))}
	}
	head := append(title, "")
	if q := s.search.String(); q != "" {
		head = append(title, dim.Render("search ")+s.search.view(width-8), "")
	}
	list := s.shown()
	if len(list) == 0 {
		return strings.Join(append(head, dim.Render("No setting matches. Press esc to clear the search.")), "\n")
	}
	var rows []string
	at, group := 0, ""
	for i, st := range list {
		if st.Group != group {
			if group != "" {
				rows = append(rows, "")
			}
			group = st.Group
			rows = append(rows, bold.Render(group))
		}
		value := st.Show(m.app.Config)
		if st.Kind == config.String {
			value = fit(value, width/2)
		}
		selected := i == s.cursor
		switch {
		case selected && s.edit != nil:
			value = s.edit.view(width / 2)
		case selected:
			value = accent.Render(value)
		default:
			value = dim.Render(value)
		}
		if selected {
			at = len(rows)
		}
		rows = append(rows, row(selected, between(st.Label, value, width-2)))
	}
	var help []string
	if s.cursor < len(list) {
		help = append([]string{""}, wrap(list[s.cursor].Help, width)...)
		for i := 1; i < len(help); i++ {
			help[i] = dim.Render(help[i])
		}
	}
	start, end := window(len(rows), at, height-len(head)-len(help))
	for end > start+1 && end < len(rows) && (rows[end-1] == "" || !strings.HasPrefix(rows[end-1], "  ") && !strings.Contains(rows[end-1], "›")) {
		end-- // do not end on a group name with nothing under it
	}
	out := append(head, rows[start:end]...)
	return strings.Join(append(out, help...), "\n")
}
