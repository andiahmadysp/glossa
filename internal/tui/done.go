package tui

import (
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
)

// done says what was just written and where, and what can be done with it. A file is the point
// of the work, so it gets a screen and not a line that is gone a moment later.
type done struct {
	title, subject string
	details        string
	warnings       []string
	path           string
	openable       bool
	cursor         int
}

func revealLabel() string {
	if runtime.GOOS == "darwin" {
		return "Show in Finder"
	}
	return "Show in its folder"
}

func (d *done) actions() []action {
	var out []action
	if d.openable {
		out = append(out, action{label: "Open it", do: func(m *Model) tea.Cmd {
			if err := app.Open(d.path); err != nil {
				return m.fail(err)
			}
			return m.say("Opened in your reading app")
		}})
	}
	return append(out,
		action{label: revealLabel(), do: func(m *Model) tea.Cmd {
			if err := app.Reveal(d.path); err != nil {
				return m.fail(err)
			}
			return nil
		}},
		action{label: "Done", do: func(m *Model) tea.Cmd { return m.pop() }})
}

func (d *done) update(m *Model, msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	actions := d.actions()
	switch key.String() {
	case "up", "k":
		d.cursor = max(0, d.cursor-1)
	case "down", "j":
		d.cursor = min(len(actions)-1, d.cursor+1)
	case "enter":
		return actions[d.cursor].do(m)
	case "esc", "left", "q":
		return m.pop()
	}
	return nil
}

func (d *done) hints(*Model) []hint {
	return []hint{{"enter", "choose"}, {"esc", "back"}}
}

func (d *done) view(_ *Model, width, height int) string {
	width = min(width, 80)
	out := []string{bold.Render(fit(d.title, width)), fit(d.subject, width), ""}
	var about []string
	about = append(about, wrap(d.details, width)...)
	for _, l := range wrap(short(d.path), width) {
		about = append(about, dim.Render(l))
	}
	for _, w := range d.warnings {
		for _, l := range wrap(w, width) {
			about = append(about, warn.Render(l))
		}
	}
	var list []string
	for i, a := range d.actions() {
		list = append(list, row(i == d.cursor, a.label))
	}
	// in a low window the choices stay and the details give way
	if room := height - len(out) - len(list) - 1; room < len(about) {
		about = about[:max(0, room)]
	}
	if len(about) > 0 {
		out = append(append(out, about...), "")
	}
	return strings.Join(append(out, list...), "\n")
}
