package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/update"
)

// news is what is known about newer releases.
type news struct {
	latest, installed   string
	looking, installing bool
	err                 error
}

type latestMsg struct {
	tag string
	err error
}

type installedMsg struct {
	tag string
	err error
}

// plain writes a version without its leading v.
func plain(version string) string { return strings.TrimPrefix(version, "v") }

// updatable reports whether a newer release is known and not yet installed.
func (m *Model) updatable() bool {
	return m.news.installed == "" && update.Newer(m.news.latest, m.app.Version)
}

// lookForUpdate asks quietly, at most once a day, when the interface opens.
func (m *Model) lookForUpdate() tea.Cmd {
	if !update.Released(m.app.Version) || !update.Allowed(m.app.Config.UpdateCheck) {
		return nil
	}
	cache := m.app.UpdateCache()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return latestMsg{tag: update.GitHub.Check(ctx, cache, time.Now())}
	}
}

// updateScreen looks for a newer release and installs it.
type updateScreen struct{}

// focus asks again: opening this screen is asking, whatever the daily check said.
func (s *updateScreen) focus(m *Model) tea.Cmd {
	if !update.Released(m.app.Version) || m.news.installing || m.news.installed != "" {
		return nil
	}
	m.news.looking, m.news.err = true, nil
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		tag, err := update.GitHub.Latest(ctx)
		return latestMsg{tag, err}
	}
}

func (s *updateScreen) ready(m *Model) bool {
	return m.updatable() && !m.news.installing && !m.news.looking
}

func (s *updateScreen) update(m *Model, msg tea.Msg) tea.Cmd {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch key.String() {
	case "enter":
		if !s.ready(m) {
			return nil
		}
		m.news.installing, m.news.err = true, nil
		tag := m.news.latest
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			return installedMsg{tag, update.GitHub.Install(ctx, tag)}
		}
	case "esc", "left", "q":
		return m.pop()
	}
	return nil
}

func (s *updateScreen) hints(m *Model) []hint {
	if s.ready(m) {
		return []hint{{"enter", "update"}, {"esc", "back"}}
	}
	return []hint{{"esc", "back"}}
}

func (s *updateScreen) view(m *Model, width, _ int) string {
	width = min(width, 72)
	out := []string{bold.Render("Update glossa"), ""}
	say := func(style func(...string) string, text string) {
		for _, line := range wrap(text, width) {
			out = append(out, style(line))
		}
	}
	n := m.news
	if !update.Released(m.app.Version) {
		say(dim.Render, "This glossa was built from source. Update it with git pull and go build.")
		return strings.Join(out, "\n")
	}
	say(dim.Render, "You have "+plain(m.app.Version)+".")
	out = append(out, "")
	switch {
	case n.installed != "":
		say(accent.Render, "Updated to "+plain(n.installed)+". Quit and start glossa again to use it.")
	case n.installing:
		say(accent.Render, "Downloading "+plain(n.latest)+"...")
	case n.looking:
		say(dim.Render, "Looking for a newer version...")
	default:
		if n.err != nil {
			say(bad.Render, n.err.Error())
			out = append(out, "")
		}
		switch {
		case m.updatable():
			say(accent.Render, "glossa "+plain(n.latest)+" is out. Press enter to update.")
		case n.err == nil:
			say(dim.Render, "This is the newest version.")
		}
	}
	return strings.Join(out, "\n")
}
