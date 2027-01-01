package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
)

// filePrompt asks for one file and does something with it.
type filePrompt struct {
	title, help string
	path        input
	use         func(m *Model, path string) (done string, err error)
}

func newFilePrompt(title, help string, use func(*Model, string) (string, error)) *filePrompt {
	return &filePrompt{title: title, help: help, path: newInput("", "Drop a file here or type its path"), use: use}
}

func (f *filePrompt) typing() bool { return true }

func (f *filePrompt) hints(*Model) []hint { return []hint{{"enter", "use file"}, {"esc", "back"}} }

func (f *filePrompt) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		f.path = newInput(app.CleanPath(msg.Content), f.path.placeholder)
		return f.submit(m)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			return f.submit(m)
		case "esc":
			return m.pop()
		default:
			f.path.key(msg)
		}
	}
	return nil
}

func (f *filePrompt) submit(m *Model) tea.Cmd {
	path := strings.TrimSpace(f.path.String())
	if path == "" {
		return nil
	}
	done, err := f.use(m, path)
	if err != nil {
		return m.fail(err)
	}
	back := m.pop() // leaving clears the note, so it goes first
	return tea.Batch(back, m.say(done))
}

func (f *filePrompt) view(_ *Model, width, _ int) string {
	out := []string{bold.Render(f.title), "", f.path.view(width), ""}
	for _, l := range wrap(f.help, min(width, 70)) {
		out = append(out, dim.Render(l))
	}
	return strings.Join(out, "\n")
}
