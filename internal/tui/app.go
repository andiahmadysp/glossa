// Package tui is the terminal screens.
package tui

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
)

// screen is one page of the interface.
type screen interface {
	update(m *Model, msg tea.Msg) tea.Cmd
	view(m *Model, width, height int) string
	hints(m *Model) []hint
}

// focuser is told when it becomes the visible screen again.
type focuser interface{ focus(m *Model) tea.Cmd }

// typer is a screen with a text field, where letters must not act as shortcuts.
type typer interface{ typing() bool }

type confirm struct {
	question string
	yes      func(m *Model) tea.Cmd
}

// Model is the whole interface.
type Model struct {
	app    app.App
	width  int
	height int
	stack  []screen
	job    *job
	news   news
	inline bool // `glossa run`: draw in the scrollback and quit when finished

	note    string
	noteBad bool
	noteAt  int // counts notes, so an old timer does not clear a new one
	ask     *confirm
	help    bool
	quit    bool
	start   []tea.Cmd
}

type noteExpired int

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func newModel(a app.App) *Model { return &Model{app: a, width: 80, height: 24} }

// Init starts the first commands.
func (m *Model) Init() tea.Cmd { return tea.Batch(m.start...) }

func (m *Model) top() screen { return m.stack[len(m.stack)-1] }

func (m *Model) focusTop() tea.Cmd {
	if f, ok := m.top().(focuser); ok {
		return f.focus(m)
	}
	return nil
}

func (m *Model) push(s screen) tea.Cmd {
	m.stack = append(m.stack, s)
	m.note = ""
	return m.focusTop()
}

func (m *Model) replace(s screen) tea.Cmd {
	m.stack[len(m.stack)-1] = s
	m.note = ""
	return m.focusTop()
}

func (m *Model) pop() tea.Cmd {
	if len(m.stack) <= 1 {
		return m.leave()
	}
	m.stack = m.stack[:len(m.stack)-1]
	m.note = ""
	return m.focusTop()
}

// say shows a short message above the key hints.
func (m *Model) say(s string) tea.Cmd {
	m.note, m.noteBad = s, false
	m.noteAt++
	at := m.noteAt
	return tea.Tick(8*time.Second, func(time.Time) tea.Msg { return noteExpired(at) })
}

// fail shows an error until the next action.
func (m *Model) fail(err error) tea.Cmd {
	m.note, m.noteBad = err.Error(), true
	m.noteAt++
	return nil
}

func (m *Model) confirm(question string, yes func(m *Model) tea.Cmd) {
	m.ask = &confirm{question, yes}
}

func (m *Model) running() bool { return m.job != nil && !m.job.ended }

// busy reports whether a run is working on this book.
func (m *Model) busy(b *book.Book) bool {
	return m.running() && filepath.Clean(m.job.book.Root) == filepath.Clean(b.Root)
}

// leave quits, asking first when a run would be lost.
func (m *Model) leave() tea.Cmd {
	if !m.running() {
		m.quit = true
		return tea.Quit
	}
	m.confirm("A run is in progress. Finished sections are saved. Stop it and quit?", func(m *Model) tea.Cmd {
		m.job.run.Stop()
		m.job.quitting = true
		return m.say("Stopping")
	})
	return nil
}

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case noteExpired:
		if int(msg) == m.noteAt && !m.noteBad {
			m.note = ""
		}
		return m, nil
	case tickMsg:
		if m.running() {
			m.job.beat++
			return m, tick()
		}
		return m, nil
	case eventMsg:
		return m, m.handleEvent(msg)
	case latestMsg:
		m.news.looking, m.news.err = false, msg.err
		if msg.tag != "" {
			m.news.latest = msg.tag
		}
		return m, nil
	case installedMsg:
		m.news.installing, m.news.err = false, msg.err
		if msg.err == nil {
			m.news.installed = msg.tag
		}
		return m, nil
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	return m, m.top().update(m, msg)
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "ctrl+c" {
		if m.ask != nil { // a second ctrl+c means yes
			yes := m.ask.yes
			m.ask = nil
			return yes(m)
		}
		return m.leave()
	}
	if m.ask != nil {
		ask := m.ask
		m.ask = nil
		if key == "y" || key == "Y" {
			return ask.yes(m)
		}
		return nil
	}
	if m.help {
		m.help = false
		return nil
	}
	if m.noteBad {
		m.note, m.noteBad = "", false
	}
	typing := false
	if t, ok := m.top().(typer); ok {
		typing = t.typing()
	}
	if !typing && !m.inline {
		switch key {
		case "?":
			m.help = true
			return nil
		case "/":
			return m.push(newPalette(m))
		}
	}
	return m.top().update(m, msg)
}

// View draws the screen.
func (m *Model) View() tea.View {
	if m.quit && !m.inline {
		return tea.NewView("")
	}
	width := max(20, m.width-2*margin)
	var foot []string
	switch {
	case m.ask != nil:
		foot = append(wrap(m.ask.question, width), hints([]hint{{"y", "yes"}, {"n", "no"}}, width))
	default:
		if m.note != "" {
			text := wrap(m.note, width)
			for _, l := range text {
				if m.noteBad {
					l = bad.Render(l)
				}
				foot = append(foot, l)
			}
			foot = append(foot, "") // apart from the keys, so that it is read
		}
		if !m.quit {
			foot = append(foot, hints(m.top().hints(m), width))
		}
	}
	height := max(3, m.height-len(foot)-3)
	var body string
	if m.help {
		body = m.helpText(width)
	} else {
		body = m.top().view(m, width, height)
	}
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	all := append([]string{""}, lines...)
	all = append(all, "")
	all = append(all, foot...)
	left := strings.Repeat(" ", margin)
	for i, l := range all {
		if l != "" {
			all[i] = left + fit(l, max(1, m.width-margin))
		}
	}
	v := tea.NewView(strings.Join(all, "\n"))
	v.AltScreen = !m.inline
	v.WindowTitle = "glossa"
	return v
}

func (m *Model) helpText(width int) string {
	var b strings.Builder
	b.WriteString(bold.Render("Keys") + "\n\n")
	list := append(m.top().hints(m), hint{"/", "all commands"}, hint{"?", "this help"}, hint{"ctrl+c", "quit"})
	seen := map[string]bool{}
	for _, h := range list {
		if !seen[h.key] {
			seen[h.key] = true
			b.WriteString(pad(h.key, 12) + dim.Render(h.does) + "\n")
		}
	}
	b.WriteString("\n" + dim.Render(fit("Press any key to go back.", width)))
	return b.String()
}

func program(ctx context.Context, m *Model) error {
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	if m.running() {
		m.job.run.Stop()
	}
	if m.job != nil { // let the run release its lock
		for range m.job.run.Events {
		}
	}
	return err
}

// Where the interface opens.
const (
	AtHome = iota
	AtSetup
	AtReview
)

// Run opens the interface.
func Run(ctx context.Context, a app.App, at int, b *book.Book, firstRun bool) error {
	m := newModel(a)
	m.stack = []screen{&library{}}
	m.start = append(m.start, m.focusTop(), m.lookForUpdate())
	switch {
	case at == AtSetup || firstRun:
		m.start = append(m.start, m.push(newSetup(m)))
	case at == AtReview && b != nil:
		m.start = append(m.start, m.push(&bookScreen{book: b}), m.push(&review{book: b}))
	}
	return program(ctx, m)
}

// RunSections processes sections with the live view, drawn in the scrollback.
func RunSections(ctx context.Context, a app.App, b *book.Book, ids []string, f app.RunFlags) (*Result, error) {
	m := newModel(a)
	m.inline = true
	m.stack = []screen{&runScreen{}}
	cmd, err := m.begin(b, ids, f)
	if err != nil {
		return nil, err
	}
	m.start = []tea.Cmd{cmd}
	if err := program(ctx, m); err != nil {
		return nil, err
	}
	return &Result{Summary: m.job.summary}, nil
}
