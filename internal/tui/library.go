package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/andiahmadysp/glossa/internal/app"
	"github.com/andiahmadysp/glossa/internal/book"
)

// library lists the books.
type library struct {
	books  []book.Summary
	errs   []error
	cursor int
}

func (l *library) focus(m *Model) tea.Cmd {
	l.books, l.errs = m.app.Library().Summaries()
	l.cursor = min(l.cursor, max(0, len(l.books)-1))
	return nil
}

func isBookFile(path string) bool {
	return slices.Contains([]string{".epub", ".txt", ".text", ".md"}, strings.ToLower(filepath.Ext(path)))
}

func (l *library) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.PasteMsg: // a file dragged onto the window
		if path := app.CleanPath(msg.Content); isBookFile(path) {
			return m.push(newAdd(path))
		}
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up", "k":
			l.cursor = max(0, l.cursor-1)
		case "down", "j":
			l.cursor = min(max(0, len(l.books)-1), l.cursor+1)
		case "home":
			l.cursor = 0
		case "end":
			l.cursor = max(0, len(l.books)-1)
		case "enter", "right":
			if len(l.books) == 0 {
				return m.push(newAdd(""))
			}
			b := l.books[l.cursor].Book
			if m.busy(b) {
				return m.push(&runScreen{})
			}
			return m.push(&bookScreen{book: b})
		case "a":
			return m.push(newAdd(""))
		case "s":
			return m.push(&settings{})
		case "u":
			if m.updatable() {
				return m.push(&updateScreen{})
			}
		case "q", "esc":
			return m.leave()
		}
	}
	return nil
}

func (l *library) hints(m *Model) []hint {
	list := []hint{{"enter", "open"}, {"a", "add a book"}, {"s", "settings"}, {"/", "commands"}, {"?", "keys"}, {"q", "quit"}}
	if len(l.books) == 0 {
		list = []hint{{"a", "add a book"}, {"s", "settings"}, {"?", "keys"}, {"q", "quit"}}
	}
	if m.updatable() {
		list = slices.Insert(list, len(list)-2, hint{"u", "update"})
	}
	return list
}

func cellsOf(s book.Summary) []cell {
	out := make([]cell, len(s.Sections))
	for i, sec := range s.Sections {
		switch s.State.Status(sec.ID) {
		case book.Done:
			out[i] = doneCell
		case book.Flagged:
			out[i] = flaggedCell
		}
	}
	return out
}

func (l *library) view(m *Model, width, height int) string {
	out := []string{bold.Render("Your books"), ""}
	if len(l.books) == 0 {
		out = []string{bold.Render("No books yet"), ""}
		out = append(out, wrap("Drop an EPUB or TXT file on this window, or press a to type its path.", min(width, 64))...)
	}
	longest := 0
	for _, s := range l.books {
		longest = max(longest, lipgloss.Width(s.Meta.Title))
	}
	titleWidth := max(12, min(longest, width*2/5))
	const statusWidth = 16
	edgeWidth := max(0, width-titleWidth-statusWidth-6)
	var notice []string
	if m.updatable() {
		notice = []string{""}
		for _, line := range wrap("glossa "+plain(m.news.latest)+" is out. Press u to update.", width) {
			notice = append(notice, dim.Render(line))
		}
	}
	start, end := window(len(l.books), l.cursor, height-len(out)-len(l.errs)-len(notice))
	for i := start; i < end; i++ {
		s := l.books[i]
		p := s.Progress()
		cells := cellsOf(s)
		status := "done"
		switch {
		case m.busy(s.Book):
			status = accent.Render("processing")
			cells = m.job.cells
		case p.Pending == p.Total:
			status = "not started"
		case p.Pending > 0:
			status = fmt.Sprintf("%d of %d", p.Done+p.Flagged, p.Total)
		case p.Flagged > 0:
			status = warn.Render(fmt.Sprintf("%d to check", p.Flagged))
		}
		if status == "done" {
			status = dim.Render(status)
		}
		pulse := m.job != nil && m.job.beat%2 == 1
		strip := edge(cells, edgeWidth, pulse)
		strip += strings.Repeat(" ", max(0, edgeWidth-lipgloss.Width(strip)))
		out = append(out, row(i == l.cursor, pad(s.Meta.Title, titleWidth)+"  "+strip+"  "+status))
	}
	for _, err := range l.errs {
		out = append(out, bad.Render(fit("cannot read "+err.Error(), width)))
	}
	return strings.Join(append(out, notice...), "\n")
}
