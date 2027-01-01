package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/prompt"
)

type preparedMsg struct {
	for_  *add
	draft *app.Draft
	err   error
}

type recentMsg struct {
	for_  *add
	files []string
}

// add imports a book: pick a file, look at how it splits, then save it.
type add struct {
	path    input
	title   *input // set while the title is being edited
	options app.AddOptions
	draft   *app.Draft
	loading bool
	scroll  int
	recent  []string // books in the download folder, offered while no path is typed
	pick    int
}

func newAdd(path string) *add {
	return &add{path: newInput(path, "Drop a file here or type its path"), options: app.AddOptions{Path: path}}
}

func (a *add) focus(m *Model) tea.Cmd {
	if a.draft == nil && !a.loading && a.options.Path != "" {
		return a.prepare(m)
	}
	if a.choosing() {
		// off the screen's own thread: the system may stop to ask for permission
		return func() tea.Msg { return recentMsg{a, app.Downloads(8)} }
	}
	return nil
}

// choosing reports that the list of downloads is what the arrow keys move in.
func (a *add) choosing() bool { return a.draft == nil && !a.loading && a.path.String() == "" }

func (a *add) typing() bool { return a.draft == nil || a.title != nil }

func (a *add) prepare(m *Model) tea.Cmd {
	a.loading = true
	o, ap := a.options, m.app
	return func() tea.Msg {
		d, err := ap.Prepare(o)
		return preparedMsg{a, d, err}
	}
}

func (a *add) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case recentMsg:
		if msg.for_ == a {
			a.recent, a.pick = msg.files, 0
		}
	case preparedMsg:
		if msg.for_ != a {
			return nil
		}
		a.loading = false
		if msg.err != nil {
			a.draft = nil
			return m.fail(msg.err)
		}
		a.draft, a.scroll = msg.draft, 0
	case tea.PasteMsg:
		switch {
		case a.title != nil:
			a.title.insert(msg.Content)
		case a.draft == nil:
			a.path = newInput(app.CleanPath(msg.Content), a.path.placeholder)
			return a.submit(m)
		}
	case tea.KeyPressMsg:
		key := msg.String()
		switch {
		case a.loading:
			if key == "esc" {
				return m.pop()
			}
		case a.title != nil:
			switch key {
			case "enter":
				if t := strings.TrimSpace(a.title.String()); t != "" {
					a.options.Title = t
				}
				a.title = nil
				return a.prepare(m)
			case "esc":
				a.title = nil
			default:
				a.title.key(msg)
			}
		case a.draft == nil:
			listed := a.choosing() && len(a.recent) > 0
			switch {
			case listed && key == "up":
				a.pick = max(0, a.pick-1)
			case listed && key == "down":
				a.pick = min(len(a.recent)-1, a.pick+1)
			case listed && key == "enter":
				a.path = newInput(a.recent[a.pick], a.path.placeholder)
				return a.submit(m)
			case key == "enter":
				return a.submit(m)
			case key == "esc":
				return m.pop()
			default:
				a.path.key(msg)
			}
		default:
			return a.preview(m, key)
		}
	}
	return nil
}

func (a *add) submit(m *Model) tea.Cmd {
	path := strings.TrimSpace(a.path.String())
	if path == "" {
		return nil
	}
	a.options = app.AddOptions{Path: path}
	return a.prepare(m)
}

func (a *add) preview(m *Model, key string) tea.Cmd {
	switch key {
	case "up", "k":
		a.scroll = max(0, a.scroll-1)
	case "down", "j":
		a.scroll = min(max(0, len(a.draft.Sections)-1), a.scroll+1)
	case "pgdown":
		a.scroll = min(max(0, len(a.draft.Sections)-1), a.scroll+10)
	case "pgup":
		a.scroll = max(0, a.scroll-10)
	case "t":
		in := newInput(a.draft.Title, "Title")
		a.title = &in
	case "l":
		return m.push(newPicker("Help in which language?", languageChoices(), a.draft.Lang, func(m *Model, v string) tea.Cmd {
			a.options.Lang = v
			return tea.Batch(m.pop(), a.prepare(m))
		}))
	case "enter":
		if n := a.draft.Drops; n > 0 {
			m.confirm(fmt.Sprintf("Replace the book and drop the finished work of %s? To keep both, say no and rename with t.",
				plural(n, "section")), a.save)
			return nil
		}
		return a.save(m)
	case "esc", "q":
		a.draft = nil
		a.path = newInput(a.options.Path, a.path.placeholder)
	}
	return nil
}

func (a *add) save(m *Model) tea.Cmd {
	b, kept, err := m.app.Save(a.draft)
	if err != nil {
		return m.fail(err)
	}
	cmd := m.replace(&bookScreen{book: b})
	if kept > 0 {
		return tea.Batch(cmd, m.say("Kept the finished work of "+plural(kept, "section")))
	}
	return cmd
}

func (a *add) hints(*Model) []hint {
	switch {
	case a.title != nil:
		return []hint{{"enter", "save title"}, {"esc", "cancel"}}
	case a.choosing() && len(a.recent) > 0:
		return []hint{{"↑↓", "choose"}, {"enter", "read file"}, {"esc", "back"}}
	case a.draft == nil:
		return []hint{{"enter", "read file"}, {"esc", "back"}}
	}
	return []hint{{"enter", "add book"}, {"t", "edit title"}, {"l", "change language"}, {"↑↓", "look through sections"}, {"esc", "other file"}}
}

func (a *add) view(m *Model, width, height int) string {
	out := []string{bold.Render("Add a book"), ""}
	if a.loading {
		return strings.Join(append(out, "Reading the file"), "\n")
	}
	if a.draft == nil {
		out = append(out, a.path.view(width), "")
		for _, l := range wrap("EPUB or TXT, without DRM. glossa reads the file on this computer. The text of each section is "+
			"sent to your AI tool's provider when you process it.", min(width, 70)) {
			out = append(out, dim.Render(l))
		}
		if a.choosing() && len(a.recent) > 0 && height-len(out) > 3 {
			out = append(out, "", bold.Render(fit("Newest in Downloads", width)))
			start, end := window(len(a.recent), a.pick, height-len(out))
			for i := start; i < end; i++ {
				out = append(out, row(i == a.pick, fit(filepath.Base(a.recent[i]), width-2)))
			}
		}
		return strings.Join(out, "\n")
	}
	d := a.draft
	title := bold.Render(d.Title)
	if d.Author != "" {
		title += ", by " + d.Author
	}
	if a.title != nil {
		title = a.title.view(width)
	}
	out = append(out, fit(title, width),
		fit(fmt.Sprintf("%s, %s words, split by %s", plural(len(d.Sections), "section"), number(d.Words), d.Report.Method), width),
		fit("Help in "+prompt.LangName(d.Lang), width))
	if d.Report.DroppedWords > 0 {
		out = append(out, dim.Render(fit(fmt.Sprintf("Left out %s words of front and back matter", number(d.Report.DroppedWords)), width)))
	}
	odd := 0
	for _, s := range d.Sections {
		if s.Words > 6000 || s.Words < 120 {
			odd++
		}
	}
	if odd > 0 {
		out = append(out, warn.Render(fit(fmt.Sprintf("%s an unusual size. Check the list before adding", plural(odd, "section")+" with"), width)))
	}
	if d.Existing {
		for _, l := range wrap("Already in your library. Adding it again keeps finished sections that did not change.", width) {
			out = append(out, warn.Render(l))
		}
	}
	out = append(out, "")
	start, end := window(len(d.Sections), a.scroll, height-len(out))
	for _, s := range d.Sections[start:end] {
		out = append(out, between(dim.Render(pad(s.ID, 6))+s.Label, dim.Render(number(s.Words)), min(width, 72)))
	}
	return strings.Join(out, "\n")
}
